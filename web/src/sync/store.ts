// Snapshot persistence for the sync engine. The cursor, outbox, positions and
// gone set are small and saved whole as one meta record; entries, states,
// objects and raw bootstrap items are saved one record each, so a reading
// action writes the few records it changed instead of the whole account. One
// save is one transaction, so a crash never tears it.
// bigint survives structured clone, keeping 64-bit identities exact.

import { objectRecordKey, stateRecordKey, type CacheDelta, type ClientSnapshot, type OutboxEntry, type RecordChanges } from "./client.js";
import type { JsonValue } from "./json.js";
import type { Entry, Position, Revision, State, SyncObject } from "./types.js";

// SnapshotDelta is one save: the cache's changes plus the runtime-owned parts.
// After a reset, put holds every record and the store first drops the rest.
export interface SnapshotDelta extends CacheDelta {
  raw: RecordChanges<[string, JsonValue], string>;
  bootstrapped: boolean;
  version: number;
}

export interface SyncStore {
  load(): Promise<ClientSnapshot | null>;
  // save replaces everything the store holds with snapshot.
  save(snapshot: ClientSnapshot): Promise<void>;
  // saveDelta writes only what changed, atomically. A store without it is
  // given full snapshots instead.
  saveDelta?(delta: SnapshotDelta): Promise<void>;
  // dropRawEntries deletes the raw bootstrap copies of entries that earlier
  // versions stored beside the decoded ones. Nothing reads them.
  dropRawEntries?(): Promise<void>;
  // loadVersion returns the version of the persisted snapshot, or null when
  // the store has no version record (including a pre-version snapshot). The
  // version also travels in a small record of its own, so a reader can check
  // freshness without reading the cache.
  loadVersion(): Promise<number | null>;
}

// StoredMeta is the meta record. goneEntries and bootstrapped stay undefined
// for snapshots written before they existed, which forces a fresh bootstrap.
interface StoredMeta {
  cursor: Revision;
  goneEntries?: bigint[];
  positions: Position[];
  pending: OutboxEntry[];
  bootstrapped?: boolean;
  version?: number;
}

const deep = <T>(v: T): T => (typeof structuredClone === "function" ? structuredClone(v) : v);

// Raw bootstrap items are keyed "<kind>:<id>".
export const rawEntryPrefix = "entry:";

const versionKey = (device: string) => `${device}:version`;
const metaKey = (device: string) => `${device}:meta`;

// fullDelta turns a snapshot into a save that replaces everything.
function fullDelta(snapshot: ClientSnapshot): { delta: SnapshotDelta; meta: StoredMeta } {
  const meta: StoredMeta = {
    cursor: snapshot.cursor,
    goneEntries: snapshot.goneEntries,
    positions: snapshot.positions,
    pending: snapshot.pending,
    bootstrapped: snapshot.bootstrapped,
    version: snapshot.version,
  };
  const delta: SnapshotDelta = {
    reset: true,
    meta: { v: 1, cursor: snapshot.cursor, goneEntries: snapshot.goneEntries ?? [], positions: snapshot.positions, pending: snapshot.pending },
    entries: { put: snapshot.entries, remove: [] },
    states: { put: snapshot.states, remove: [] },
    objects: { put: snapshot.objects, remove: [] },
    raw: { put: snapshot.rawItems ?? [], remove: [] },
    bootstrapped: snapshot.bootstrapped === true,
    version: snapshot.version ?? 0,
  };
  return { delta, meta };
}

function deltaMeta(delta: SnapshotDelta): StoredMeta {
  return {
    cursor: delta.meta.cursor,
    goneEntries: delta.meta.goneEntries,
    positions: delta.meta.positions,
    pending: delta.meta.pending,
    bootstrapped: delta.bootstrapped,
    version: delta.version,
  };
}

function assemble(meta: StoredMeta, entries: Entry[], states: State[], objects: SyncObject[], raw: [string, JsonValue][]): ClientSnapshot {
  return {
    v: 1,
    cursor: meta.cursor,
    entries,
    states,
    goneEntries: meta.goneEntries,
    objects,
    positions: meta.positions,
    pending: meta.pending,
    bootstrapped: meta.bootstrapped,
    rawItems: raw,
    version: meta.version,
  };
}

export class MemorySyncStore implements SyncStore {
  private meta: StoredMeta | null = null;
  private entries = new Map<string, Entry>();
  private states = new Map<string, State>();
  private objects = new Map<string, SyncObject>();
  private raw = new Map<string, JsonValue>();

  load(): Promise<ClientSnapshot | null> {
    if (this.meta === null) return Promise.resolve(null);
    return Promise.resolve(
      deep(assemble(this.meta, [...this.entries.values()], [...this.states.values()], [...this.objects.values()], [...this.raw.entries()])),
    );
  }

  save(snapshot: ClientSnapshot): Promise<void> {
    const { delta, meta } = fullDelta(snapshot);
    this.apply(delta, meta);
    return Promise.resolve();
  }

  saveDelta(delta: SnapshotDelta): Promise<void> {
    this.apply(delta, deltaMeta(delta));
    return Promise.resolve();
  }

  dropRawEntries(): Promise<void> {
    for (const key of [...this.raw.keys()]) if (key.startsWith(rawEntryPrefix)) this.raw.delete(key);
    return Promise.resolve();
  }

  loadVersion(): Promise<number | null> {
    return Promise.resolve(this.meta?.version ?? null);
  }

  private apply(delta: SnapshotDelta, meta: StoredMeta): void {
    const copy = deep(delta);
    if (copy.reset) {
      this.entries.clear();
      this.states.clear();
      this.objects.clear();
      this.raw.clear();
    }
    for (const e of copy.entries.put) this.entries.set(String(e.id), e);
    for (const id of copy.entries.remove) this.entries.delete(String(id));
    for (const s of copy.states.put) this.states.set(stateRecordKey(s), s);
    for (const key of copy.states.remove) this.states.delete(key);
    for (const o of copy.objects.put) this.objects.set(objectRecordKey(o), o);
    for (const key of copy.objects.remove) this.objects.delete(key);
    for (const [key, value] of copy.raw.put) this.raw.set(key, value);
    for (const key of copy.raw.remove) this.raw.delete(key);
    this.meta = deep(meta);
  }
}

// idbOpen opens the database, upgrading it if needed. An open connection of
// an older version in another tab blocks the upgrade until that tab closes
// it; rather than wait without a word, the open fails with what to do, and a
// later retry opens again. The given-up request stays queued and still
// succeeds once the older tab closes; nothing uses that connection, so it is
// closed at once. Connections close themselves when a newer version needs to
// upgrade, so this version never blocks the next one.
function idbOpen(name: string, version: number, upgrade: (db: IDBDatabase) => void, closed: () => void): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    let abandoned = false;
    const req = indexedDB.open(name, version);
    req.onupgradeneeded = () => upgrade(req.result);
    req.onsuccess = () => {
      const db = req.result;
      if (abandoned) {
        db.close();
        return;
      }
      db.onversionchange = () => {
        db.close();
        closed();
      };
      resolve(db);
    };
    req.onerror = () => reject(storageError(req.error, "indexedDB open failed", "Browser storage could not be opened."));
    req.onblocked = () => {
      abandoned = true;
      reject(new Error("Another Earnest tab is still running an older version. Reload or close it to finish updating this browser's copy of your reading state."));
    };
  });
}

function idbRequest<T>(req: IDBRequest<T>): Promise<T> {
  return new Promise((resolve, reject) => {
    req.onsuccess = () => resolve(req.result);
    req.onerror = () => reject(storageError(req.error, "indexedDB request failed", "Browser storage failed for an unknown reason."));
  });
}

function idbDone(tx: IDBTransaction): Promise<void> {
  return new Promise<void>((resolve, reject) => {
    tx.oncomplete = () => resolve();
    tx.onerror = () => reject(storageError(tx.error, "IndexedDB transaction failed", "Browser storage could not save the change."));
    tx.onabort = () => reject(storageError(tx.error, "IndexedDB transaction aborted", "Browser storage stopped before saving the change."));
  });
}

// StorageError keeps the technical message for logs and tests; readerMessage
// is the plain sentence shown in its place when a reader meets the failure.
export class StorageError extends Error {
  constructor(
    message: string,
    readonly readerMessage: string,
  ) {
    super(message);
    this.name = "StorageError";
  }
}

function storageError(cause: unknown, fallback: string, readerMessage: string): StorageError {
  const technical = cause !== null && typeof cause === "object" && "message" in cause && typeof cause.message === "string" && cause.message ? cause.message : fallback;
  return new StorageError(technical, readerMessage);
}

// Keep the original schema so a previous client can reopen the database.
// Device- and kind-scoped key ranges hold the normalized records.
type RecordKind = "entries" | "states" | "objects" | "raw";

export class IdbSyncStore implements SyncStore {
  private db: Promise<IDBDatabase> | null = null;
  constructor(
    private readonly dbName: string,
    private readonly device: string,
  ) {}

  private open(): Promise<IDBDatabase> {
    // A failed or closed connection is forgotten, so the next call reopens.
    this.db ??= idbOpen(this.dbName, 1, (db) => {
      db.createObjectStore("sync");
    }, () => {
      this.db = null;
    }).catch((err: unknown) => {
      this.db = null;
      throw err;
    });
    return this.db;
  }

  private key(kind: RecordKind, record: string): string {
    return `${this.device}\u0000${kind}\u0000${record}`;
  }

  private range(kind?: RecordKind): IDBKeyRange {
    const prefix = kind === undefined ? this.device : `${this.device}\u0000${kind}`;
    return IDBKeyRange.bound(`${prefix}\u0000`, `${prefix}\u0001`, false, true);
  }

  async load(): Promise<ClientSnapshot | null> {
    const db = await this.open();
    const sync = db.transaction("sync", "readonly").objectStore("sync");
    const [meta, legacy, entries, states, objects, raw] = await Promise.all([
      idbRequest(sync.get(metaKey(this.device))) as Promise<StoredMeta | undefined>,
      idbRequest(sync.get(this.device)) as Promise<ClientSnapshot | undefined>,
      idbRequest(sync.getAll(this.range("entries"))) as Promise<Entry[]>,
      idbRequest(sync.getAll(this.range("states"))) as Promise<State[]>,
      idbRequest(sync.getAll(this.range("objects"))) as Promise<SyncObject[]>,
      idbRequest(sync.getAll(this.range("raw"))) as Promise<[string, JsonValue][]>,
    ]);
    // A previous client shares the version counter and device lock. Use
    // its full snapshot when it wrote after the normalized cache.
    if (meta !== undefined && meta.version === legacy?.version) return assemble(meta, entries, states, objects, raw);
    if (legacy === undefined) return null;
    await this.save(legacy);
    return legacy;
  }

  async loadVersion(): Promise<number | null> {
    const db = await this.open();
    const tx = db.transaction("sync", "readonly");
    const got = await idbRequest(tx.objectStore("sync").get(versionKey(this.device)));
    return got === undefined ? null : Number(got);
  }

  save(snapshot: ClientSnapshot): Promise<void> {
    const { delta, meta } = fullDelta(snapshot);
    return this.write(delta, meta, snapshot.version ?? null);
  }

  saveDelta(delta: SnapshotDelta): Promise<void> {
    return this.write(delta, deltaMeta(delta), delta.version);
  }

  async dropRawEntries(): Promise<void> {
    const db = await this.open();
    const tx = db.transaction("sync", "readwrite");
    const done = idbDone(tx);
    // One range is one request, however many articles the account has. ";"
    // is the character after ":", so the range ends behind the last entry.
    tx.objectStore("sync").delete(IDBKeyRange.bound(this.key("raw", rawEntryPrefix), this.key("raw", "entry;"), false, true));
    await done;
  }

  private async write(delta: SnapshotDelta, meta: StoredMeta, version: number | null): Promise<void> {
    const db = await this.open();
    const tx = db.transaction("sync", "readwrite");
    const done = idbDone(tx);
    try {
      const sync = tx.objectStore("sync");
      if (delta.reset) sync.delete(this.range());
      for (const e of delta.entries.put) sync.put(e, this.key("entries", String(e.id)));
      for (const id of delta.entries.remove) sync.delete(this.key("entries", String(id)));
      for (const s of delta.states.put) sync.put(s, this.key("states", stateRecordKey(s)));
      for (const key of delta.states.remove) sync.delete(this.key("states", key));
      for (const o of delta.objects.put) sync.put(o, this.key("objects", objectRecordKey(o)));
      for (const key of delta.objects.remove) sync.delete(this.key("objects", key));
      for (const pair of delta.raw.put) sync.put(pair, this.key("raw", pair[0]));
      for (const key of delta.raw.remove) sync.delete(this.key("raw", key));
      sync.put(meta, metaKey(this.device));
      if (version === null) sync.delete(versionKey(this.device));
      else sync.put(version, versionKey(this.device));
      // An older client rebuilds its cache from the server. It can recover
      // the latest queued and in-flight actions from this atomic snapshot.
      sync.put(assemble({ ...meta, bootstrapped: false }, [], [], [], []), this.device);
    } catch (err) {
      // A record that cannot be cloned throws here; abort so nothing commits.
      tx.abort();
      await done.catch(() => undefined);
      throw storageError(err, "IndexedDB transaction failed", "Browser storage could not save the change.");
    }
    await done;
  }
}

export function defaultStore(dbName: string, device: string): SyncStore {
  if (typeof indexedDB !== "undefined") return new IdbSyncStore(dbName, device);
  return new MemorySyncStore();
}
