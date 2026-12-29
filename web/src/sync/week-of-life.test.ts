// A week of real life for the sync clients. Three devices run the real
// SyncClient, persisted through the real IdbSyncStore over fake-indexeddb,
// against the in-memory server Model that the shared vectors pin to the Go
// server. Seeded random sequences include offline stretches, lost answers, a
// page closed in the middle of sending, clocks an hour off, a cursor older than
// the retained log and a generation change. At the end every device syncs once
// more and must show exactly what the server has, with an empty outbox. The
// failing seed is printed so a failure can be shrunk and replayed.

import "fake-indexeddb/auto";
import { describe, expect, it } from "vitest";
import { SyncClient } from "./client.js";
import { defaultStore, type SyncStore } from "./store.js";
import { Model } from "./model.js";
import {
  emptyEntry,
  SyncError,
  type Context,
  type RangeWrite,
  type RegisterName,
  type Revision,
  type Value,
  type Write,
} from "./types.js";

// mulberry32: small deterministic PRNG.
function rng(seed: number): () => number {
  let a = seed >>> 0;
  return () => {
    a |= 0;
    a = (a + 0x6d2b79f5) | 0;
    let t = Math.imul(a ^ (a >>> 15), 1 | a);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

const HOUR = 3600_000;
const DAY = 24 * HOUR;

interface Device {
  name: string;
  store: SyncStore;
  client: SyncClient;
  offlineUntil: number;
}

const REGISTERS: [RegisterName, Value[]][] = [
  ["seen", ["seen", "unseen"]],
  ["shelf", ["none", "later", "done"]],
  ["kept", ["true", "false"]],
];

async function persist(store: SyncStore, client: SyncClient, full = false): Promise<void> {
  // Same wrapping ReaderSync.persist applies around client.delta().
  const version = (await store.loadVersion()) ?? 0;
  if (store.saveDelta) {
    await store.saveDelta({ ...client.delta(full), raw: { put: [], remove: [] }, bootstrapped: true, version: version + 1 });
  } else {
    const snap = client.toSnapshot();
    snap.bootstrapped = true;
    snap.rawItems = [];
    snap.version = version + 1;
    await store.save(snap);
  }
  client.checkpoint();
}

async function reload(store: SyncStore, fallback: Revision): Promise<SyncClient> {
  const snap = await store.load();
  return snap ? SyncClient.fromSnapshot(snap) : new SyncClient(fallback);
}

async function weekOfLife(seed: number): Promise<void> {
  const rand = rng(seed);
  const pick = <T>(arr: readonly T[]): T => arr[Math.floor(rand() * arr.length)];
  let now = Date.parse("2026-11-02T12:00:00Z");
  let server = new Model("g1");
  const ctx = (): Context => ({ actor: 1n, token: "human", receipt: now });

  const entryIds: bigint[] = [];
  const ingest = (): void => {
    const id = BigInt(entryIds.length + 1);
    server.ingest({ ...emptyEntry(), id, subscriptionId: 1n }, now);
    entryIds.push(id);
  };
  for (let i = 0; i < 12; i++) {
    ingest();
    now += HOUR;
  }

  const rebootstrap = (d: Device): void => {
    d.client.beginBootstrap(server.cursor());
    const res = server.resources();
    for (const e of res.entries) d.client.mergeEntry(e);
    for (const st of res.states) d.client.mergeState(st);
    for (const o of res.objects) d.client.mergeObject(o);
    for (const p of res.positions) d.client.mergePosition(p);
  };

  const pull = (d: Device): void => {
    for (;;) {
      let page;
      try {
        page = server.changes(d.client.getCursor(), 1000);
      } catch (err) {
        if (err instanceof SyncError && (err.code === "cursor_gone" || err.code === "generation")) {
          rebootstrap(d);
          continue;
        }
        throw err;
      }
      d.client.applyPage(page.changes, page.next);
      if (page.changes.length < 1000) return;
    }
  };

  // flush submits outbox groups through the server and acknowledges them.
  // With loseAnswer the server commits but the response never arrives, so the
  // operation stays queued and its retry replays through op_id deduplication.
  const flush = (d: Device, loseAnswer = false): void => {
    for (;;) {
      const req = d.client.beginFlush();
      if (req === null) return;
      try {
        if (req.kind === "range") {
          const result = server.through(ctx(), req.range);
          if (loseAnswer) return;
          d.client.acknowledgeRange(req.requestGeneration, req.range.write.opId, result);
        } else {
          const results = server.batch(ctx(), req.writes);
          if (loseAnswer) return;
          const outcome = d.client.acknowledge(req.requestGeneration, results);
          if (!outcome.applied) return; // superseded generation: replays after re-bootstrap
        }
      } catch (err) {
        if (err instanceof SyncError && err.code === "generation") {
          rebootstrap(d);
          continue;
        }
        throw err;
      }
    }
  };

  let opCounter = 0;
  const queueWrite = (d: Device): void => {
    const [register, values] = pick(REGISTERS);
    const skew = pick([0, 0, 0, 0, HOUR, -HOUR, 2 * HOUR, -2 * HOUR, DAY, -DAY]);
    const w: Write = {
      opId: `s${seed}-op${opCounter++}`,
      principal: 1n,
      entryId: pick(entryIds),
      register,
      value: pick(values),
      base: { generation: d.client.getCursor().generation, rev: 0n },
      occurredAt: now + skew,
      kind: rand() < 0.8 ? "explicit" : "passive",
    };
    d.client.queue(w);
  };

  const devices: Device[] = [];
  for (let i = 0; i < 3; i++) {
    const store = defaultStore(`week-${seed}-dev${i}`, `dev${i}`);
    const client = new SyncClient(server.cursor());
    const d: Device = { name: `dev${i}`, store, client, offlineUntil: 0 };
    rebootstrap(d);
    pull(d);
    devices.push(d);
    await persist(store, client, true);
  }

  let rotated = false;
  let floor = 0n;
  for (let step = 0; step < 240; step++) {
    now += Math.floor(rand() * 36) * HOUR;
    const d = pick(devices);
    const online = step >= d.offlineUntil;
    const roll = rand();
    try {
      if (roll < 0.30) {
        queueWrite(d);
      } else if (roll < 0.38) {
        const w: Write = {
          opId: `s${seed}-range${opCounter++}`,
          principal: 1n,
          entryId: 1n,
          register: "seen",
          value: "seen",
          base: { generation: d.client.getCursor().generation, rev: 0n },
          occurredAt: now + (rand() < 0.3 ? HOUR : 0),
          kind: rand() < 0.5 ? "explicit" : "passive",
        };
        const highest = server.highestSeq();
        const throughSeq = rand() < 0.7 ? highest : BigInt(Math.floor(rand() * (Number(highest) + 1)));
        const r: RangeWrite = { write: w, scope: { kind: "all", ids: [] }, throughSeq };
        d.client.queueRange(r);
      } else if (roll < 0.44) {
        // Another device moves its reading position; it arrives as an event.
        const seq = BigInt(Math.floor(rand() * (Number(server.highestSeq()) + 1)));
        server.putPosition({ principal: 1n, view: "river", seq, rev: 0n });
      } else if (roll < 0.52) {
        ingest(); // a feed arrival
      } else if (roll < 0.62) {
        // A committed write from another client, straight on the server.
        const [register, values] = pick(REGISTERS);
        server.batch(ctx(), [{
          opId: `s${seed}-srv${opCounter++}`,
          principal: 1n,
          entryId: pick(entryIds),
          register,
          value: pick(values),
          base: { generation: server.getGeneration(), rev: 0n },
          occurredAt: now,
          kind: "explicit",
        }]);
      } else if (roll < 0.72) {
        if (online) {
          pull(d);
          await persist(d.store, d.client);
        }
      } else if (roll < 0.82) {
        if (online) {
          flush(d);
          await persist(d.store, d.client);
        }
      } else if (roll < 0.86) {
        if (online) {
          flush(d, true); // answer lost after the server took the write
          await persist(d.store, d.client);
        }
      } else if (roll < 0.90) {
        // Page closed in the middle of sending: one group submitted, response
        // lost, state persisted, device reloaded from its store.
        if (online && d.client.outbox().length > 0) {
          const req = d.client.beginFlush();
          if (req !== null) {
            try {
              if (req.kind === "range") server.through(ctx(), req.range);
              else server.batch(ctx(), req.writes);
            } catch (err) {
              // The answer never reached the page: a generation rejection
              // behaves like any other lost response until the next bootstrap.
              if (!(err instanceof SyncError && err.code === "generation")) throw err;
            }
          }
          await persist(d.store, d.client);
          d.client = await reload(d.store, server.cursor());
        }
      } else if (roll < 0.94) {
        // Offline stretch: queue intent now, sync later.
        d.offlineUntil = step + 1 + Math.floor(rand() * 12);
        for (let k = 0; k < 1 + Math.floor(rand() * 3); k++) queueWrite(d);
      } else if (roll < 0.97 && server.cursor().rev > floor) {
        // Log retention prunes old events; a stale cursor then needs a
        // re-bootstrap on the next pull.
        const rev = server.cursor().rev;
        floor = floor + BigInt(Math.floor(rand() * Number(rev - floor)));
        server.retainAfter(floor);
      } else if (!rotated) {
        // Generation change (server restore): old cursors and old-generation
        // responses become invalid.
        rotated = true;
        server = Model.restore(server.clone(), "g2");
      }
    } catch (err) {
      throw new Error(`seed ${seed} step ${step} (device ${d.name}, roll ${roll.toFixed(2)}): ${err instanceof Error ? err.message : String(err)}`, { cause: err });
    }
  }

  // Drain every outbox first: later flushes would invalidate an earlier
  // device's verification. Then check each device against the settled server.
  for (const d of devices) {
    d.client = await reload(d.store, server.cursor());
    pull(d);
    flush(d);
  }
  for (const d of devices) {
    pull(d);
    await persist(d.store, d.client);
    const label = `seed ${seed} ${d.name}`;
    expect(d.client.outbox(), `${label}: outbox not empty`).toEqual([]);
    expect(d.client.getCursor(), `${label}: cursor`).toEqual(server.cursor());
    for (const id of entryIds) {
      expect(d.client.state(1n, id), `${label}: state of entry ${id}`).toEqual(server.state(1n, id));
    }
    expect(d.client.position(1n, "river"), `${label}: river position`).toEqual(server.position(1n, "river"));
    const serverEntries = server.resources().entries;
    expect(
      new Set(d.client.entriesAll().map((e) => e.id)),
      `${label}: entry ids`,
    ).toEqual(new Set(serverEntries.map((e) => e.id)));
    for (const e of serverEntries) {
      expect(d.client.entry(e.id), `${label}: entry ${e.id}`).toEqual(server.entry(e.id));
    }
  }
}

describe("week of real life", () => {
  for (const seed of [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16]) {
    it(`seed ${seed}: devices agree with the server after a week`, async () => {
      await weekOfLife(seed);
    });
  }
});
