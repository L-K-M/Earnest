# web/src/sync: client sync engine

TypeScript port of the sync protocol in `docs/sync.md` and the executable
model in `internal/syncmodel`. Everything here is owned by the sync layer;
network access is injected through the shared request seam.

## Pieces

- `json.ts`: lossless JSON codec. Integer literals decode to `bigint`,
  fractions/exponents to `number`. All protocol IDs and revisions are
  `bigint`; nothing in this layer passes through unsafe `number`s.
- `time.ts`: RFC3339 wall times (epoch ms internally, `formatTime`/`parseTime`).
- `types.ts`: protocol types: `Revision {generation, rev}`, registers
  (`seen`/`shelf`/`kept`), values, `Write`, `RangeWrite`, `Change`, `State`,
  `Entry`, `SyncObject`, `Position`, `Result`, `SyncError` codes.
- `wire.ts`: strict encode/decode between those types and JSON trees
  (every accessor rejects malformed payloads).
- `client.ts`: `SyncClient`: the pure engine. No I/O, no clock reads.
  Cursor/change replay, atomic contiguous pages, higher-revision merges
  (entries/objects whole; states per register), outbox coalescing with
  immutable in-flight groups, generation-aware acknowledgement, pending
  overlay indexed by entry (a long offline outbox cannot turn every state
  read into a full scan), 30-day intent expiry, snapshots.
- `model.ts`: `Model`: in-memory port of the server's `internal/syncmodel`,
  used by tests to simulate every server-only vector step.
- `store.ts`: `SyncStore`: `IdbSyncStore` and `MemorySyncStore`. The cursor,
  outbox, positions and gone set form one small meta record; entries,
  states, objects and raw bootstrap items are one record each. A save writes
  the meta record and only the records `SyncClient` journalled since its
  last checkpoint, in one transaction. The database stays at version 1 and
  converts the whole-cache record on first load. The same transaction keeps
  a compact snapshot in the old format with the latest outbox, including
  in-flight actions. An older client can reopen it and rebuild its cache
  from the server. A newer client picks up later writes from an older tab
  on the next load under the shared Web Lock.
- `client.ts` journals each changed record with the value it replaced:
  `delta()` lists what to save, `checkpoint()` accepts it once durable and
  `rollback()` restores it after a failed save, without copying the cache.
- `runtime.ts`: `ReaderSync`: the browser orchestrator (below).
- `harness.ts` + `vectors.test.ts`: drift gate: all shared files in
  `testdata/vectors` replayed through `SyncClient`; unregistered files and
  unknown ops fail the suite.
- `engine.test.ts`, `runtime.test.ts`: unit/integration coverage,
  including generation-aware acknowledgements and range tombstones.

## Parent integration

```ts
import { ReaderSync } from "./sync/runtime.js";
import { requestText } from "./request";

const sync = new ReaderSync({ request: async <T>(path: string, options?: RequestInit) => await requestText(path, options) as T, principal: /* principal ID as bigint */ });
await sync.start();                          // loads IndexedDB, bootstraps once, leads the poll loop
const unsub = sync.subscribe((status) => { /* cursor, outboxSize, leader, bootstrapped, lastError */ });
```

Reads (synchronous, served from cache + pending overlay):

- `sync.state(principal, entryId) -> State`: effective registers.
- `sync.hasEntry(entryId)`, `sync.resource(kind, id)`: `resource` exposes
  the richer bootstrap projections (subscription title/url, folder name,
  label definitions) keyed `"subscription" | "folder" | "label" | "labeldef"`.
  Entry projections are not cached raw: the decoded entries in the engine
  are the cache, and a raw copy per entry would double the heap and the
  IndexedDB write volume on large accounts for no reader. Copies that an
  earlier version stored are dropped at the next start.
- `sync.cursor()`, `sync.status()`.

Writes (durable before return; queued intent survives reloads):

- `await sync.queue(entryId, "seen" | "shelf" | "kept", value, kind?)` , 
  coalesces per principal/entry/register; returns the queued `Write`.
- `await sync.queueRange(scope, {throughSeq}, kind?)`
 : first-class ordered range intents (`/v1/state:through`).
- `await sync.observe(entry, state)`: adopt locally-observed rows from
  history pages before computing the register base.
- `await sync.stop()` on teardown.

Hooks in `ReaderSyncOptions`: `store`, `locks`, `channel`,
`openEvents` (SSE hint source; invoking `onHint` triggers a pull: hints
carry cursors, never payloads), `now`, `newOpId`, `pageLimit`,
`bootstrapLimit`, `onDropped` (gone/expired operations for user
visibility), `onError`, `device` (storage/lock namespace per device).

## Behavior contract

- Bootstrap captures `/v1/bootstrap` **before** paging; all seven kinds
  page to completion; `bootstrapped` persists so an interrupted pass
  restarts instead of trusting a partial cache. Commits landing during
  bootstrap replay through `/v1/changes` afterwards.
- Change pages apply atomically and only when contiguous at the cursor;
  gaps, partial pages or another generation trigger a re-bootstrap, as
  does HTTP 410 anywhere.
- Outbox: one pending intent per principal/entry/register keeping the
  oldest base revision and newest op id/time; generated `shelf:none`
  `/clear-done` intents persist as their own register slot. An in-flight
  group is frozen: a newer same-register intent queues behind it, never
  rewrites it: and the exact persisted payload is retried after errors.
- Acknowledgements bind to `requestGeneration`: a response from a
  superseded generation is ignored wholesale (no merge, no removal), and
  only the named op ids are ever cleared.
- Cross-tab: every reload→mutate→persist runs inside a Web Lock
  (`navigator.locks` when present); a second lock elects one leader that
  polls/flushes while followers share the snapshot; `BroadcastChannel` wakes
  peers on change. Notices are coalesced on a short trailing debounce and
  bootstrap flushes stay silent until completion, so a burst of leader
  persists costs a follower one cache reload instead of one per message;
  reloads inside `mutate()` stay immediate, so a tab's own writes never read
  stale state.
- `/v1/events` is a hint channel only; payloads always come from
  `/v1/changes`.
