// SyncClient is the pure client-side sync engine, mirroring
// internal/syncmodel's Client with the additions a durable runtime needs:
// immutable in-flight groups retained across errors, generation-aware
// acknowledgement, and expiry reporting. It performs no I/O and reads no
// clock; the runtime drives it and persists every transition.

import type { JsonValue } from "./json.js";
import { ZERO_TIME } from "./time.js";
import {
  clonePending,
  cloneState,
  errGeneration,
  errInvalid,
  initialState,
  MAX_QUEUE_AGE_MS,
  pendingOperation,
  stateRegister,
  type Change,
  type Entry,
  type ObjectKind,
  type OperationKind,
  type Pending,
  type Position,
  type RangeResult,
  type RangeWrite,
  type RegisterName,
  type Result,
  type Revision,
  type State,
  type SyncObject,
  type Value,
  type Write,
  DONE,
  SEEN,
  SEEN_VALUE,
  SHELF,
  UNSEEN,
  validValue,
} from "./types.js";

const stateKey = (principal: bigint, entry: bigint) => `${principal}:${entry}`;
const objectKey = (kind: ObjectKind, id: bigint) => `${kind}:${id}`;
const positionKey = (principal: bigint, view: string) => `${principal}:${view}`;
const maxFlushWrites = 1000;

// restore puts journalled values back into a map: undefined means the record
// did not exist.
function restore<K, V>(map: Map<K, V>, journalled: Map<K, V | undefined>): void {
  for (const [key, value] of journalled) {
    if (value === undefined) map.delete(key);
    else map.set(key, value);
  }
}

// changed lists the journalled records' current values to write and the
// ones that no longer exist to delete.
function changed<K, V>(journalled: Map<K, unknown>, current: Map<K, V>): RecordChanges<V, K> {
  const out: RecordChanges<V, K> = { put: [], remove: [] };
  for (const key of journalled.keys()) {
    const value = current.get(key);
    if (value === undefined) out.remove.push(key);
    else out.put.push(value);
  }
  return out;
}

// OutboxEntry is one persisted outbox slot. In-flight entries are frozen: the
// exact submitted payload is retained for retries and never coalesced into.
export interface OutboxEntry {
  item: Pending;
  inflight: boolean;
}

export interface ClientSnapshot {
  v: 1;
  cursor: Revision;
  entries: Entry[];
  states: State[];
  // Unversioned gone acknowledgements hide entries until a newer backfill.
  goneEntries?: bigint[];
  objects: SyncObject[];
  positions: Position[];
  pending: OutboxEntry[];
  // bootstrapped is owned by the runtime: true only after every bootstrap
  // page merged. The engine ignores it; a snapshot missing the flag is
  // treated as needing a fresh bootstrap.
  bootstrapped?: boolean;
  // rawItems is also runtime-owned: richer bootstrap projections
  // (subscription titles, feed URLs, label definitions) the UI reads via
  // resource(). The engine ignores it.
  rawItems?: [string, JsonValue][];
  // version is the runtime's monotonic write counter. The engine ignores it;
  // the store keeps the same number in a small record so a tab can tell
  // whether its in-memory snapshot is current without reading the whole
  // document.
  version?: number;
}

// SnapshotMeta is the small part of a snapshot, rewritten on every save. The
// cached records (entries, states, objects) are saved per record instead.
export interface SnapshotMeta {
  v: 1;
  cursor: Revision;
  goneEntries: bigint[];
  positions: Position[];
  pending: OutboxEntry[];
}

// RecordChanges lists the records of one kind to write and to delete.
export interface RecordChanges<T, K> {
  put: T[];
  remove: K[];
}

// CacheDelta is what changed since the last checkpoint. After a reset (a
// bootstrap replaced the cache) put holds every record and the store first
// drops the ones it had.
export interface CacheDelta {
  reset: boolean;
  meta: SnapshotMeta;
  entries: RecordChanges<Entry, bigint>;
  states: RecordChanges<State, string>;
  objects: RecordChanges<SyncObject, string>;
}

// Journal remembers, for every record changed since the last checkpoint, the
// value it replaced (undefined: there was none), plus copies of the small
// parts. The store writes only journalled records, and rollback puts the old
// values back. Cached records are replaced, never mutated in place, so a
// journalled value stays as it was.
interface Journal {
  // The whole cache as it was, once a bootstrap replaced it.
  replaced: { entries: Map<bigint, Entry>; states: Map<string, State>; objects: Map<string, SyncObject> } | null;
  entries: Map<bigint, Entry | undefined>;
  states: Map<string, State | undefined>;
  objects: Map<string, SyncObject | undefined>;
  cursor: Revision;
  goneEntries: Set<bigint>;
  positions: Map<string, Position>;
  pending: OutboxEntry[];
}

// Record keys, shared with the store so both name records alike.
export const stateRecordKey = (s: State): string => stateKey(s.principal, s.entryId);
export const objectRecordKey = (o: SyncObject): string => objectKey(o.kind, o.id);

// FlushRequest is the next outbox group to submit. Register writes go as one
// atomic batch; a range goes individually. requestGeneration binds the
// response to the generation it was sent under, so a late response from a
// superseded generation can be rejected.
export type FlushRequest = { kind: "batch"; writes: Write[]; requestGeneration: string } | { kind: "range"; range: RangeWrite; requestGeneration: string };

export interface DroppedOperation {
  opId: string;
  status: "gone" | "expired";
}

export interface AckOutcome {
  // False when the acknowledgement belonged to a superseded generation and
  // was ignored entirely: no state merged, no outbox entry removed.
  applied: boolean;
  dropped: DroppedOperation[];
}

export class SyncClient {
  private cursor: Revision;
  private entries = new Map<bigint, Entry>();
  private states = new Map<string, State>();
  private goneEntries = new Set<bigint>();
  private objects = new Map<string, SyncObject>();
  private positions = new Map<string, Position>();
  private pending: OutboxEntry[] = [];
  private journal: Journal;
  // Index over pending, rebuilt lazily after structural changes: write
  // indices by principal:entry in pending order, range indices in pending
  // order, and the op id set. state() and queueWrite() read through it, so a
  // long offline outbox cannot turn every state read into a full scan.
  private indexDirty = true;
  private pendingByEntry = new Map<string, number[]>();
  private pendingRanges: number[] = [];
  private pendingOpIds = new Set<string>();

  constructor(cursor: Revision) {
    this.cursor = { ...cursor };
    this.journal = this.freshJournal();
  }

  static fromSnapshot(s: ClientSnapshot): SyncClient {
    const c = new SyncClient(s.cursor);
    for (const e of s.entries) c.entries.set(e.id, { ...e });
    c.goneEntries = new Set(s.goneEntries ?? []);
    for (const st of s.states) c.states.set(stateKey(st.principal, st.entryId), cloneState(st));
    for (const o of s.objects) c.objects.set(objectKey(o.kind, o.id), { ...o });
    for (const p of s.positions) c.positions.set(positionKey(p.principal, p.view), { ...p });
    c.pending = s.pending.map((e) => ({ item: clonePending(e.item), inflight: e.inflight }));
    c.indexDirty = true;
    c.checkpoint();
    return c;
  }

  // ensureIndex rebuilds the pending index after any structural change.
  // Mutations only mark it dirty, so a batch of acknowledgements pays one
  // rebuild on the next read instead of one per removed operation.
  private ensureIndex(): void {
    if (!this.indexDirty) return;
    this.pendingByEntry = new Map();
    this.pendingRanges = [];
    this.pendingOpIds = new Set();
    for (let i = 0; i < this.pending.length; i++) {
      const item = this.pending[i].item;
      this.pendingOpIds.add(pendingOperation(item).opId);
      if (item.kind === "range") {
        this.pendingRanges.push(i);
        continue;
      }
      const key = stateKey(item.write.principal, item.write.entryId);
      const list = this.pendingByEntry.get(key);
      if (list === undefined) this.pendingByEntry.set(key, [i]);
      else list.push(i);
    }
    this.indexDirty = false;
  }

  private freshJournal(): Journal {
    return {
      replaced: null,
      entries: new Map(),
      states: new Map(),
      objects: new Map(),
      cursor: { ...this.cursor },
      goneEntries: new Set(this.goneEntries),
      positions: new Map(this.positions),
      pending: this.pending.map((e) => ({ item: clonePending(e.item), inflight: e.inflight })),
    };
  }

  // checkpoint accepts every change so far as durable: the next delta and
  // the next rollback start from here. It accepts the whole journal, not
  // only the records of the delta that was saved, so nothing may change the
  // client between delta() and checkpoint(). ReaderSync guarantees this by
  // running every change, the save and the checkpoint inside one hold of its
  // lock (ReaderSync.mutate).
  checkpoint(): void {
    this.journal = this.freshJournal();
  }

  // rollback restores the state at the last checkpoint.
  rollback(): void {
    const j = this.journal;
    if (j.replaced !== null) {
      this.entries = j.replaced.entries;
      this.states = j.replaced.states;
      this.objects = j.replaced.objects;
    } else {
      restore(this.entries, j.entries);
      restore(this.states, j.states);
      restore(this.objects, j.objects);
    }
    this.goneEntries = j.goneEntries;
    this.cursor = j.cursor;
    this.positions = j.positions;
    this.pending = j.pending;
    this.indexDirty = true;
    this.checkpoint();
  }

  // delta lists the records changed since the last checkpoint with the
  // current small parts, for a store to save; every record, as a reset, after
  // a bootstrap or when everything is asked for. It does not checkpoint: call
  // checkpoint once the save is durable, or rollback when it failed.
  delta(everything = false): CacheDelta {
    const j = this.journal;
    const meta: SnapshotMeta = {
      v: 1,
      cursor: { ...this.cursor },
      goneEntries: [...this.goneEntries],
      positions: [...this.positions.values()].map((p) => ({ ...p })),
      pending: this.pending.map((e) => ({ item: clonePending(e.item), inflight: e.inflight })),
    };
    if (j.replaced !== null || everything) {
      return {
        reset: true,
        meta,
        entries: { put: [...this.entries.values()], remove: [] },
        states: { put: [...this.states.values()], remove: [] },
        objects: { put: [...this.objects.values()], remove: [] },
      };
    }
    return { reset: false, meta, entries: changed(j.entries, this.entries), states: changed(j.states, this.states), objects: changed(j.objects, this.objects) };
  }

  // The record writers journal the value a record replaces, the first time
  // it changes after a checkpoint.
  private putEntry(e: Entry): void {
    if (!this.journal.entries.has(e.id)) this.journal.entries.set(e.id, this.entries.get(e.id));
    this.entries.set(e.id, e);
  }
  private putState(key: string, s: State): void {
    if (!this.journal.states.has(key)) this.journal.states.set(key, this.states.get(key));
    this.states.set(key, s);
  }
  private removeState(key: string): void {
    if (!this.journal.states.has(key)) this.journal.states.set(key, this.states.get(key));
    this.states.delete(key);
  }
  private putObject(key: string, o: SyncObject): void {
    if (!this.journal.objects.has(key)) this.journal.objects.set(key, this.objects.get(key));
    this.objects.set(key, o);
  }

  toSnapshot(): ClientSnapshot {
    return {
      v: 1,
      cursor: { ...this.cursor },
      entries: [...this.entries.values()].map((e) => ({ ...e })),
      states: [...this.states.values()].map(cloneState),
      goneEntries: [...this.goneEntries],
      objects: [...this.objects.values()].map((o) => ({ ...o })),
      positions: [...this.positions.values()].map((p) => ({ ...p })),
      pending: this.pending.map((e) => ({ item: clonePending(e.item), inflight: e.inflight })),
    };
  }

  getCursor(): Revision {
    return { ...this.cursor };
  }

  entry(id: bigint): Entry | undefined {
    return this.entries.get(id);
  }
  object(kind: ObjectKind, id: bigint): SyncObject | undefined {
    return this.objects.get(objectKey(kind, id));
  }
  position(principal: bigint, view: string): Position | undefined {
    return this.positions.get(positionKey(principal, view));
  }
  entriesAll(): Entry[] {
    return [...this.entries.values()];
  }

  // beginBootstrap is called with the cursor read BEFORE paging resources. It
  // replaces the cache but retains local intent. Old-generation intent is
  // made stale rather than rebased onto a revision that would force it to
  // win. In-flight groups are requeued unchanged so their deduplicated
  // resubmission carries the new-generation base.
  beginBootstrap(cursor: Revision): void {
    const generationChanged = cursor.generation !== this.cursor.generation;
    if (generationChanged) {
      for (const e of this.pending) {
        const w = pendingOperation(e.item);
        w.base = { generation: cursor.generation, rev: 0n };
      }
    }
    // Receipt is uncertain after a transport failure. Same-generation
    // bootstrap must retain the submitted payload for deduplicated retry.
    if (generationChanged) for (const e of this.pending) e.inflight = false;
    this.cursor = { ...cursor };
    const j = this.journal;
    if (j.replaced === null) {
      // Changes since the checkpoint go back into the old maps first, so
      // they hold exactly what a rollback restores. Keeping them means a
      // re-bootstrap holds the old and the new cache in memory until the
      // next checkpoint.
      restore(this.entries, j.entries);
      restore(this.states, j.states);
      restore(this.objects, j.objects);
      j.replaced = { entries: this.entries, states: this.states, objects: this.objects };
      j.entries.clear();
      j.states.clear();
      j.objects.clear();
    }
    this.entries = new Map();
    this.states = new Map();
    this.goneEntries = new Set();
    this.objects = new Map();
    this.positions = new Map();
  }

  mergeEntry(e: Entry): void {
    const old = this.entries.get(e.id);
    if (old === undefined || (e.rev > old.rev && (!old.deleted || this.goneEntries.has(e.id)))) {
      this.putEntry({ ...e });
      this.goneEntries.delete(e.id);
    }
  }

  // mergeStateRegisters merges into old in place; callers pass a copy.
  private static mergeStateRegisters(old: State, next: State): State {
    if (next.seen.rev > old.seen.rev) old.seen = next.seen;
    if (next.shelf.rev > old.shelf.rev) old.shelf = next.shelf;
    if (next.kept.rev > old.kept.rev) old.kept = next.kept;
    if (next.stateRev > old.stateRev) old.stateRev = next.stateRev;
    return old;
  }

  private serverState(principal: bigint, entry: bigint): State {
    return this.states.get(stateKey(principal, entry)) ?? initialState(principal, entry);
  }

  mergeState(s: State): void {
    const key = stateKey(s.principal, s.entryId);
    this.putState(key, SyncClient.mergeStateRegisters(cloneState(this.serverState(s.principal, s.entryId)), cloneState(s)));
  }

  mergeObject(o: SyncObject): void {
    const key = objectKey(o.kind, o.id);
    const old = this.objects.get(key);
    if (old === undefined || o.rev > old.rev) this.putObject(key, { ...o });
  }

  mergePosition(p: Position): void {
    const key = positionKey(p.principal, p.view);
    const old = this.positions.get(key);
    if (old === undefined || p.rev > old.rev) this.positions.set(key, { ...p });
  }

  // applyPage is atomic, including its cursor. Persist cache and cursor
  // together. Replaying the same page is safe; a gap or a partial page is
  // rejected.
  applyPage(changes: Change[], next: Revision): void {
    if (next.generation !== this.cursor.generation) throw errGeneration();
    let expected = this.cursor.rev;
    for (const change of changes) {
      if (change.rev <= expected) continue;
      if (change.rev !== expected + 1n) throw errInvalid("non-contiguous change page");
      expected = change.rev;
    }
    if (next.rev !== expected) throw errInvalid("partial page with final cursor");
    for (const change of changes) {
      if (change.rev <= this.cursor.rev) continue;
      if (change.entry !== undefined) this.mergeEntry(change.entry);
      if (change.object !== undefined) this.mergeObject(change.object);
      if (change.position !== undefined) this.mergePosition(change.position);
      const results = change.range !== undefined ? change.range.results : (change.results ?? []);
      for (const r of results) {
        const e = this.entries.get(r.state.entryId);
        if (e === undefined || e.deleted) continue;
        this.mergeState(r.state);
      }
    }
    this.cursor = { ...next };
  }

  private hasOpId(id: string): boolean {
    this.ensureIndex();
    return this.pendingOpIds.has(id);
  }

  // queue coalesces register intent per principal, entry and register,
  // keeping the oldest observed base and the newest action. Clearing Done is
  // retained as a separate shelf intent so a subsequent coalesced seen action
  // cannot resurrect Done. In-flight entries are immutable: a same-register
  // action while one is in flight appends a new operation instead.
  queue(w: Write): void {
    if (
      w.opId === "" || w.opId.endsWith("/clear-done") ||
      w.principal <= 0n ||
      w.entryId <= 0n ||
      w.occurredAt === ZERO_TIME ||
      !validValue(w.register, w.value) ||
      w.base.generation !== this.cursor.generation ||
      (w.kind !== "explicit" && w.kind !== "passive")
    ) {
      throw errInvalid();
    }
    const clearDone = w.register === SEEN && w.value === UNSEEN && this.state(w.principal, w.entryId).shelf.value === DONE;
    if (this.hasOpId(w.opId) || (clearDone && this.hasOpId(`${w.opId}/clear-done`))) throw errInvalid();
    if (clearDone) {
      const shelf = { ...w, base: { ...w.base } };
      shelf.opId = `${w.opId}/clear-done`;
      shelf.register = SHELF;
      shelf.value = "none";
      shelf.base.rev = this.serverState(w.principal, w.entryId).shelf.rev;
      this.queueWrite(shelf);
    }
    this.queueWrite({ ...w, base: { ...w.base } });
  }

  private queueWrite(w: Write): void {
    this.ensureIndex();
    const indices = this.pendingByEntry.get(stateKey(w.principal, w.entryId));
    if (indices !== undefined) {
      for (const i of indices) {
        const e = this.pending[i];
        if (e.inflight || e.item.kind !== "write") continue;
        const previous = e.item.write;
        if (previous.register === w.register) {
          w.base = { ...previous.base };
          this.pending.splice(i, 1);
          break;
        }
      }
    }
    this.pending.push({ item: { kind: "write", write: w }, inflight: false });
    this.indexDirty = true;
  }

  // queueRange retains receipt-resolved boundaries, original clocks and
  // scope. It cannot expand to cached entries: uncached entries also belong
  // to a range.
  queueRange(r: RangeWrite): void {
    const w = r.write;
    if (
      w.opId === "" ||
      w.principal <= 0n ||
      w.base.generation !== this.cursor.generation ||
      w.occurredAt === ZERO_TIME ||
      w.register !== SEEN ||
      w.value !== SEEN_VALUE ||
      (w.kind !== "explicit" && w.kind !== "passive")
    ) {
      throw errInvalid();
    }
    switch (r.scope.kind) {
      case "all":
        if (r.scope.ids.length !== 0) throw errInvalid();
        break;
      case "subscriptions":
        if (r.scope.ids.length === 0) throw errInvalid();
        break;
      case "folder":
        if (r.scope.ids.length !== 1) throw errInvalid();
        break;
      default:
        throw errInvalid();
    }
    for (const id of r.scope.ids) {
      if (id <= 0n) throw errInvalid();
    }
    if (this.hasOpId(w.opId)) throw errInvalid();
    this.pending.push({
      item: { kind: "range", range: { write: { ...w, base: { ...w.base } }, scope: { kind: r.scope.kind, ids: [...r.scope.ids] }, throughSeq: r.throughSeq } },
      inflight: false,
    });
    this.indexDirty = true;
  }

  // outbox returns a deep copy of every pending item, queued and in-flight.
  outbox(): Pending[] {
    return this.pending.map((e) => clonePending(e.item));
  }

  // beginFlush freezes the next outbox group for submission: all consecutive
  // queued writes at the head form one atomic batch; a range is submitted
  // alone. Only one group may be in flight at a time so a failed submission
  // retries the exact persisted payload.
  beginFlush(): FlushRequest | null {
    if (this.pending.length === 0) return null;
    const first = this.pending[0];
    if (first.item.kind === "range") {
      first.inflight = true;
      const clone = clonePending(first.item);
      if (clone.kind !== "range") throw errInvalid();
      return { kind: "range", range: clone.range, requestGeneration: this.cursor.generation };
    }
    const writes: Write[] = [];
    const retrying = first.inflight;
    const targets = new Set<string>();
    for (const e of this.pending) {
      if (e.item.kind !== "write") break;
      if (writes.length >= maxFlushWrites) break;
      if (e.inflight !== retrying) break;
      const target = `${e.item.write.principal}:${e.item.write.entryId}:${e.item.write.register}`;
      if (targets.has(target)) break;
      targets.add(target);
      e.inflight = true;
      writes.push({ ...e.item.write, base: { ...e.item.write.base } });
    }
    return { kind: "batch", writes, requestGeneration: this.cursor.generation };
  }

  // A failed response cannot tell us whether the server committed. Keep
  // submitted slots immutable until acknowledgement or generation rotation.
  flushFailed(): void {
    // beginFlush returns this frozen group again on the next attempt.
  }

  private removeOpId(opId: string): void {
    this.pending = this.pending.filter((e) => pendingOperation(e.item).opId !== opId);
    this.indexDirty = true;
  }

  // acknowledge applies a batch response captured under requestGeneration.
  // A response from a superseded generation is ignored wholesale. Each
  // acknowledgement removes only its own operation ID, so a late response
  // cannot erase a newer replacement.
  acknowledge(requestGeneration: string, results: Result[]): AckOutcome {
    if (requestGeneration !== this.cursor.generation) return { applied: false, dropped: [] };
    const dropped: DroppedOperation[] = [];
    for (const r of results) {
      this.mergeState(r.state);
      if (r.status === "gone") {
        const e = this.entries.get(r.state.entryId);
        if (e !== undefined && !e.deleted) {
          this.goneEntries.add(e.id);
          this.putEntry({ ...e, deleted: true });
        }
        dropped.push({ opId: r.opId, status: r.status });
      }
      if (r.status === "expired") dropped.push({ opId: r.opId, status: r.status });
      this.removeOpId(r.opId);
    }
    return { applied: true, dropped };
  }

  // acknowledgeRange adopts resolved states and removes this exact queued
  // range, under the same generation guard.
  acknowledgeRange(requestGeneration: string, opId: string, r: RangeResult): AckOutcome {
    if (requestGeneration !== this.cursor.generation) return { applied: false, dropped: [] };
    for (const result of r.results) {
      this.mergeState(result.state);
      if (result.status === "gone") {
        const entry = this.entries.get(result.state.entryId);
        if (entry !== undefined && !entry.deleted) {
          this.goneEntries.add(entry.id);
          this.putEntry({ ...entry, deleted: true });
        }
        // Gone applies to the entry, not just the acknowledging principal.
        for (const [key, state] of this.states) {
          if (state.entryId === result.state.entryId) this.removeState(key);
        }
      }
    }
    this.removeOpId(opId);
    const dropped: DroppedOperation[] = [];
    if (r.status === "expired" || r.status === "gone") dropped.push({ opId, status: r.status });
    return { applied: true, dropped };
  }

  // expireQueue drops queued (never in-flight) intent older than the maximum
  // queue age and reports it. Submitting such intent would only earn an
  // expired status anyway; the caller reports the drop to the user.
  expireQueue(now: number): DroppedOperation[] {
    const dropped: DroppedOperation[] = [];
    this.pending = this.pending.filter((e) => {
      if (e.inflight) return true;
      if (now - pendingOperation(e.item).occurredAt > MAX_QUEUE_AGE_MS) {
        dropped.push({ opId: pendingOperation(e.item).opId, status: "expired" });
        return false;
      }
      return true;
    });
    this.indexDirty = true;
    return dropped;
  }

  private rangeContains(r: RangeWrite, e: Entry): boolean {
    if (e.seq > r.throughSeq) return false;
    switch (r.scope.kind) {
      case "all":
        return true;
      case "subscriptions":
        return r.scope.ids.includes(e.subscriptionId);
      case "folder": {
        const o = this.objects.get(objectKey("subscription", e.subscriptionId));
        return o !== undefined && !o.deleted && o.folderId === r.scope.ids[0];
      }
    }
  }

  // state is server state plus the pending overlay. Writes are read through
  // the per-entry index and merged with the range indices in pending order,
  // so the cost is the entry's own intent plus the ranges, not the outbox.
  state(principal: bigint, entry: bigint): State {
    const s = cloneState(this.serverState(principal, entry));
    const e = this.entries.get(entry);
    if (e === undefined || e.deleted) return s;
    this.ensureIndex();
    const writes = this.pendingByEntry.get(stateKey(principal, entry)) ?? [];
    const ranges = this.pendingRanges;
    if (writes.length === 0 && ranges.length === 0) return s;
    let wi = 0;
    let ri = 0;
    while (wi < writes.length || ri < ranges.length) {
      const wIdx = wi < writes.length ? writes[wi] : -1;
      const rIdx = ri < ranges.length ? ranges[ri] : -1;
      if (rIdx !== -1 && (wIdx === -1 || rIdx < wIdx)) {
        const item = this.pending[rIdx].item;
        if (item.kind === "range" && item.range.write.principal === principal && this.rangeContains(item.range, e)) s.seen.value = SEEN_VALUE;
        ri++;
        continue;
      }
      const item = this.pending[wIdx].item;
      if (item.kind === "write") {
        const w = item.write;
        switch (w.register) {
          case SEEN:
            s.seen.value = w.value;
            if (w.value === UNSEEN && s.shelf.value === DONE) s.shelf.value = "none";
            break;
          case SHELF:
            s.shelf.value = w.value;
            break;
          default:
            s.kept.value = w.value;
        }
      }
      wi++;
    }
    return s;
  }

  // registerBase returns the base revision a fresh intent should carry for
  // one register: the last server revision the cache observed for it.
  registerBase(principal: bigint, entry: bigint, register: RegisterName): Revision {
    return { generation: this.cursor.generation, rev: stateRegister(this.serverState(principal, entry), register).rev };
  }
}

export type { OperationKind, RegisterName, Value };
