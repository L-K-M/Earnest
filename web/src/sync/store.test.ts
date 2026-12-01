// IdbSyncStore over fake-indexeddb: per-record saves, resets, device
// isolation, the move from the single-record layout and atomic failure.

import "fake-indexeddb/auto";
import { describe, expect, it, vi } from "vitest";
import type { ClientSnapshot } from "./client.js";
import { IdbSyncStore, type SnapshotDelta } from "./store.js";
import { emptyEntry, initialState, type Entry, type SyncObject } from "./types.js";

let databases = 0;
const freshName = () => `earnest-sync-test-${databases++}`;

const entry = (id: bigint): Entry => ({ ...emptyEntry(), id, subscriptionId: 1n, seq: id, rev: 1n });
const subscription = (id: bigint, name: string): SyncObject => ({ kind: "subscription", id, principal: 0n, entryId: 0n, folderId: 0n, name, rev: 1n, deleted: false });

function snapshot(ids: bigint[], version: number): ClientSnapshot {
  return {
    v: 1,
    cursor: { generation: "g1", rev: 7n },
    entries: ids.map(entry),
    states: ids.map((id) => initialState(1n, id)),
    goneEntries: [],
    objects: [subscription(1n, "Feed")],
    positions: [],
    pending: [{ item: { kind: "write", write: { opId: "queued", principal: 1n, entryId: ids[0], register: "seen", value: "seen", base: { generation: "g1", rev: 0n }, occurredAt: 1, kind: "explicit" } }, inflight: false }],
    bootstrapped: true,
    rawItems: ids.map((id) => [`entry:${id}`, { id: Number(id) }]),
    version,
  };
}

// normalize orders a snapshot's records so two snapshots compare by content.
function normalize(s: ClientSnapshot | null) {
  if (s === null) return null;
  const byString = <T,>(items: T[], key: (item: T) => string) => [...items].sort((a, b) => key(a).localeCompare(key(b)));
  return {
    ...s,
    entries: byString(s.entries, (e) => String(e.id)),
    states: byString(s.states, (st) => `${st.principal}:${st.entryId}`),
    objects: byString(s.objects, (o) => `${o.kind}:${o.id}`),
    rawItems: byString(s.rawItems ?? [], ([key]) => key),
  };
}

function delta(base: ClientSnapshot, change: Partial<SnapshotDelta>): SnapshotDelta {
  return {
    reset: false,
    meta: { v: 1, cursor: base.cursor, goneEntries: base.goneEntries ?? [], positions: base.positions, pending: base.pending },
    entries: { put: [], remove: [] },
    states: { put: [], remove: [] },
    objects: { put: [], remove: [] },
    raw: { put: [], remove: [] },
    bootstrapped: true,
    version: (base.version ?? 0) + 1,
    ...change,
  };
}

describe("IdbSyncStore", () => {
  it("saves records one by one and keeps devices apart", async () => {
    const name = freshName();
    // "principal:1" is a prefix of "principal:10": their key ranges must not overlap.
    const one = new IdbSyncStore(name, "principal:1");
    const ten = new IdbSyncStore(name, "principal:10");
    const first = snapshot([1n, 2n], 3);
    const other = snapshot([5n], 9);
    await one.save(first);
    await ten.save(other);
    expect(normalize(await one.load())).toEqual(normalize(first));
    expect(normalize(await ten.load())).toEqual(normalize(other));
    expect(await one.loadVersion()).toBe(3);

    await one.saveDelta(delta(first, {
      entries: { put: [{ ...entry(3n), rev: 2n }], remove: [1n] },
      states: { put: [{ ...initialState(1n, 2n), stateRev: 4n }], remove: ["1:1"] },
      objects: { put: [], remove: ["subscription:1"] },
      raw: { put: [["entry:3", { id: 3 }]], remove: ["entry:1"] },
      version: 4,
    }));
    const after = await one.load();
    expect(after?.entries.map((e) => e.id).sort()).toEqual([2n, 3n]);
    expect(after?.states.find((s) => s.entryId === 2n)?.stateRev).toBe(4n);
    expect(after?.states.some((s) => s.entryId === 1n)).toBe(false);
    expect(after?.objects).toEqual([]);
    expect(after?.rawItems?.map(([key]) => key).sort()).toEqual(["entry:2", "entry:3"]);
    expect(after?.pending).toHaveLength(1);
    expect(await one.loadVersion()).toBe(4);
    expect(normalize(await ten.load())).toEqual(normalize(other));
  });

  it("drops every record of the device on a reset", async () => {
    const name = freshName();
    const store = new IdbSyncStore(name, "principal:1");
    const neighbour = new IdbSyncStore(name, "principal:2");
    const before = snapshot([1n, 2n, 3n], 1);
    await store.save(before);
    await neighbour.save(snapshot([4n], 1));
    await store.saveDelta(delta(before, { reset: true, entries: { put: [entry(8n)], remove: [] }, raw: { put: [["entry:8", {}]], remove: [] } }));
    const after = await store.load();
    expect(after?.entries.map((e) => e.id)).toEqual([8n]);
    expect(after?.states).toEqual([]);
    expect(after?.objects).toEqual([]);
    expect(after?.rawItems).toEqual([["entry:8", {}]]);
    expect((await neighbour.load())?.entries.map((e) => e.id)).toEqual([4n]);
  });

  it("moves a single-record snapshot into records once, keeping queued intent", async () => {
    const name = freshName();
    const legacy = snapshot([1n, 2n], 5);
    // Database version 1: one store, the whole snapshot under the device key.
    await new Promise<void>((resolve, reject) => {
      const open = indexedDB.open(name, 1);
      open.onupgradeneeded = () => open.result.createObjectStore("sync");
      open.onerror = () => reject(open.error);
      open.onsuccess = () => {
        const tx = open.result.transaction("sync", "readwrite");
        tx.objectStore("sync").put(legacy, "principal:1");
        tx.objectStore("sync").put(5, "principal:1:version");
        tx.oncomplete = () => {
          open.result.close();
          resolve();
        };
      };
    });
    const migrated = await new IdbSyncStore(name, "principal:1").load();
    expect(normalize(migrated)).toEqual(normalize(legacy));
    // A new instance reads the records, not the old document.
    const reread = new IdbSyncStore(name, "principal:1");
    expect(normalize(await reread.load())).toEqual(normalize(legacy));
    expect(await reread.loadVersion()).toBe(5);
    const leftover = await new Promise((resolve, reject) => {
      const open = indexedDB.open(name);
      open.onerror = () => reject(open.error);
      open.onsuccess = () => {
        const get = open.result.transaction("sync").objectStore("sync").get("principal:1");
        get.onsuccess = () => {
          open.result.close();
          resolve(get.result);
        };
      };
    });
    expect(leftover).toBeUndefined();
  });

  it("commits nothing when one record cannot be stored", async () => {
    const store = new IdbSyncStore(freshName(), "principal:1");
    const saved = snapshot([1n], 1);
    await store.save(saved);
    const broken = { ...entry(2n), title: (() => "not cloneable") as unknown as string };
    await expect(store.saveDelta(delta(saved, { entries: { put: [entry(3n), broken], remove: [1n] }, version: 2 }))).rejects.toThrow();
    expect(normalize(await store.load())).toEqual(normalize(saved));
    expect(await store.loadVersion()).toBe(1);
  });

  it("asks for the older tab to close when it blocks the upgrade, then upgrades", async () => {
    const name = freshName();
    const older = await new Promise<IDBDatabase>((resolve, reject) => {
      const open = indexedDB.open(name, 1);
      open.onupgradeneeded = () => open.result.createObjectStore("sync");
      open.onerror = () => reject(open.error);
      open.onsuccess = () => resolve(open.result);
    });
    // The older tab's connection never closes on its own.
    const store = new IdbSyncStore(name, "principal:1");
    await expect(store.load()).rejects.toThrow("Reload or close it");
    older.close();
    expect(await store.load()).toBeNull();
    await store.save(snapshot([1n], 1));
    expect((await store.load())?.entries).toHaveLength(1);
  });

  it("closes the connection a given-up open gets once the older tab lets go", async () => {
    const name = freshName();
    const older = await new Promise<IDBDatabase>((resolve, reject) => {
      const open = indexedDB.open(name, 1);
      open.onupgradeneeded = () => open.result.createObjectStore("sync");
      open.onerror = () => reject(open.error);
      open.onsuccess = () => resolve(open.result);
    });
    const store = new IdbSyncStore(name, "principal:1");
    await expect(store.load()).rejects.toThrow("Reload or close it");
    const close = vi.spyOn(Object.getPrototypeOf(older) as IDBDatabase, "close");
    try {
      older.close();
      expect(await store.load()).toBeNull();
      // The older tab's own close, then the blocked open's late connection.
      expect(close).toHaveBeenCalledTimes(2);
    } finally {
      close.mockRestore();
    }
  });

  it("lets a newer version take over its connection", async () => {
    const name = freshName();
    const store = new IdbSyncStore(name, "principal:1");
    await store.save(snapshot([1n], 1));
    const newer = await new Promise<IDBDatabase>((resolve, reject) => {
      const open = indexedDB.open(name, 3);
      open.onblocked = () => reject(new Error("this version blocked a newer one"));
      open.onerror = () => reject(open.error);
      open.onsuccess = () => resolve(open.result);
    });
    newer.close();
  });
});
