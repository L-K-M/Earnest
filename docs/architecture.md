# Architecture

How Earnest is built. The plan and its reasons are in [research/](research/README.md); [decisions.md](research/decisions.md) overrides the research. Where this file and the research differ, this file describes what the code does.

## Shape

```
 Web (React, embedded) ─┐
 Mac, Android ──────────┤ /v1 REST + SSE ─┐
 Agents (REST, CLI) ────┤                 │
 Agents (MCP) ──────────┼─ /mcp ──────────┤
 Capy, NetNewsWire ─────┴─ /api/greader ──┤
                                          ▼
                     internal/service  (every rule, scope and budget)
                      │        │          │            │
               internal/store  │   internal/outbound   internal/push
                (Postgres)     │    (all egress)        (ntfy, ...)
                               ▼
            internal/fetcher ─► internal/feed ─► internal/sanitize
              (schedule, ingest)  (parse, identity)  (HTML subset)
```

Each layer talks only to the layer below it. HTTP handlers, the Google Reader adapter, MCP and the CLI call `internal/service`; none touches `internal/store` or `internal/outbound` directly, and none implements its own rules. Scopes, budgets and the conflict policy live in the service layer, so a new surface can't bypass them.

## Packages

| Package | Owns |
| --- | --- |
| `cmd/earnest` | Binary entry point and subcommands: `serve`, `healthcheck`, `migrate`, `user`, `token`, plus the API client CLI |
| `internal/config` | Environment configuration, validated at start |
| `internal/syncmodel` | Pure state model: registers, conflict policy, clocks, range records, bootstrap merge, generations. No I/O. The service calls it, so the server and the model can't disagree |
| `internal/store` | Postgres access, embedded migrations, counters and locking. Only `internal/service` imports it |
| `internal/service` | Domain operations, authorisation by principal and scope, change log, activity log |
| `internal/outbound` | The one HTTP client for egress: SSRF checks at dial time, redirects, per-host limits, credential scoping |
| `internal/hostname` | Host name folding for credential scoping and feed discovery: folds ASCII case only. No I/O, so the CLI and every layer may use it |
| `internal/feed` | RSS, Atom and JSON Feed parsing into Earnest's types, entry identity, URL cleaning, autodiscovery, OPML |
| `internal/sanitize` | The stored HTML subset, versioned |
| `internal/extract` | Full-text extraction from fetched pages |
| `internal/media` | Decodes publisher images and re-encodes feed icons and article thumbnails; picks thumbnail and icon candidates from HTML |
| `internal/fetcher` | Scheduling, polite fetching, ingest, feed health |
| `internal/api` | `/v1` handlers, OpenAPI, SSE |
| `internal/compat/greader` | Google Reader subset |
| `internal/mcp` | MCP server, stateless Streamable HTTP |
| `internal/push` | Notification transports behind one interface |
| `internal/llm` | Provider layer and the internal pipeline |
| `internal/web` | Serves the embedded web client and the sandboxed content origin |
| `internal/httpgzip` | Gzip for JSON reads from the native API, OpenAPI and Google Reader; Accept-Encoding parsing shared with the web bundle |
| `web/` | React client |
| `clients/mac`, `clients/android` | Native clients |
| `testdata/vectors` | Language-neutral sync test vectors, run by the server and every client |

## Conventions

- **IDs** are 64-bit integers, serialised as JSON numbers. Entry IDs map to Google Reader item IDs without a lookup table.
- **Ordering** uses `entries.seq`, assigned at ingest. Within one fetched
  batch, publisher dates put older entries before newer ones before sequence
  allocation. Existing sequences and cross-batch cursor boundaries never change.
- **Time** is UTC `timestamptz` in the database and RFC 3339 in JSON.
- **Errors** over HTTP are `application/problem+json` (RFC 9457).
- **Mutations** take a client-generated `op_id`, deduplicated per principal.
- **Lock order** (see `store.LockCore`): every mutation transaction takes the
  `seq_counter` row lock first, then `rev_counters` rows in ascending user ID
  order, then all other row locks. Because the first lock serialises all
  domain mutations, later row locks cannot deadlock against another mutation.
  Transactions that allocate no revisions (job queues, feed leases, spend
  months) lock only their own resources and never take the seq lock; read
  paths (`/v1/changes`, bootstrap) take no locks and use repeatable-read
  snapshots.
- **Agent text** is plain text everywhere.
- **Logs** use `log/slog`. Tokens, passwords and feed credentials never reach a log.
- **Tests** that need Postgres read `EARNEST_TEST_DATABASE_URL` and skip without it. CI provides one.

## Front page

`GET /v1/front-page?period=daily|weekly` selects across the complete eligible
publication-time window before loading article details. It counts distinct feeds
per existing story cluster and selects separate shared and single-source sections.
Reading state accompanies the articles but does not influence selection.

The response includes a revision independent of reading state and request time.
Clients hold their displayed selection until refresh, except that an empty
selection takes newer coverage at once, and cache each period per account. Summary jobs use the governed Edition provider and exact source-version
fingerprints; cached claims are returned only while those sources remain eligible
and consented. Feature images are stored, uncropped derivatives served by the
same authorization boundary as thumbnails.
