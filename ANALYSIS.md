# Earnest engineering and product backlog

Consolidated on 2026-12-02 from concurrent full project reviews against
baseline `9aa23dc93cafa1a5423ae4cf1b3dafdbbde0f9a9` (Codex and several
agents, including passes that ran the web client live at several window sizes
audited the rendered DOM with axe-core, reviewed the macOS client and
load-tested a seeded 210,000-entry account). The
earlier review records under `docs/plans/` remain historical evidence; this
document is the forward-looking, shovel-ready list. Duplicate findings from
the passes are folded together under one entry.

## Historical review record

The 2026-11-06 analysis is historical, not the current implementation backlog.
Its 134 headings have been checked against baseline `f8adbdb`:

- [Review continuation and remaining coverage](docs/plans/2026-11-11-review/README.md)
- [First review and improvement plan](docs/plans/2026-11-10-review/README.md)
- [Verified findings, fixes and coverage gaps](docs/plans/2026-11-10-review/findings.md)
- [Reconciled assessments of all 134 items](docs/plans/2026-11-10-review/backlog.md)
- [Original analysis, preserved unchanged](docs/plans/2026-11-10-review/original-analysis.md)

Open assessments include product ideas and unverified claims. They are not
all confirmed defects or instructions to add features.

Earnest already has a strong foundation: coherent sync semantics, isolated
article rendering, proxied publisher media, reversible reading actions, a
distinctive front page and broad automated coverage. The work below improves
precision, performance and daily convenience without replacing that foundation.

## Implemented in this review

Merge status is tracked in the linked PRs. These entries are removed from the
remaining backlog because the implementation and local verification are done.

| Item | Result |
| --- | --- |
| Mac sync repeatedly decoded the full snapshot for each change page | Merged in #237: the pull loop carries the applied cursor; a counting-store regression and all 154 EarnestKit tests pass. GLM review completed with zero actionable suggestions. |
| Front-page images and refresh status shifted the paper | Merged in #239: image frames and status space are stable; delayed-image browser measurement reduced total CLS from 0.116 to 0.0044, with the remainder in the sidebar sync label. The first GLM round's minor test-wait suggestion was fixed, and the second round found no actionable issues. |
| URL-less web entries exposed dead original-link actions | Merged in #234 by concurrent work: original URLs are validated and unavailable Open original, Copy link and Share actions are removed across reader, list, menu and palette. This review's duplicate PR #244 was closed without merging. |
| Android offline article cache grew without bound | PR #245 adds a per-account 200-item LRU, transactional recency updates, a 2-to-3 migration and cache/upgrade regressions. The first GLM round's minor migration-assertion suggestion is fixed. Second-round CI is fully green; its GLM review remained queued for about an hour at handoff. |
| Single-key web actions fell back to the first row with no selection | PR #232: `e/s/f/m/o/v` now wait for a selected row; `j`/`k` still start from a list end. Red/green regression plus reviewer-requested `j`/`k` coverage. |
| Today's agent changes were fetched back to the epoch on a first visit | PR #236: the window falls back to one day, the stored visit is monotonic and refreshed on a heartbeat and hide, and future or corrupt values fall back. |
| Clearing a numeric setting saved NaN as null | PR #238: River retention and Measure keep their previous finite value when cleared; typing a replacement still works. |
| One entry omitted its cached blurb | PR #242: `GET /v1/entries/{id}` attaches the current content-hash Summaries blurb, matching list responses; a Postgres-backed regression failed before the fix. |
| Opening an article outside a list did not mark it read | PR #235: search, Ask, notifications, citations and "More like this" now write the same passive read mark as the river and front page, with regression tests for the search, notification, already-seen and reader-open paths. |
| The front page read three queries per story | PR #253: entries, representative excerpts and feature images load in batches, and summary coverage uses one visibility query plus one content query. |
| The Mac front page image letterboxed | PR #262: the feature image covers and clips its frame, matching the web newspaper crop. |
| Web materials, segmented front windows, sign-in composition, file inputs, search guidance, palette depth | Merged in #250: 806 web tests plus typecheck, lint, build and generated-client checks; screenshots at four widths with no horizontal overflow; GLM review returned zero actionable suggestions. |
| Ask repeated submissions spent daily budget and cleared newer drafts | Merged in #268: a ref-based in-flight guard blocks repeats, the draft clears only when unchanged, and focused Pipeline regressions pass; GLM review returned zero actionable suggestions. |
| Reader progress edge, translucent toolbar, deeper selected row | Merged in #256: scroll-driven scaleX with content-size observers, forced-colour fallbacks and a regression for height changes without scrolling; two minor-only review rounds. |
| Stale signed-content 401 ended the Mac API session | Merged in #266: the reader falls back to authenticated content instead of signing out; ContentLoadingTests (34) and CI pass, GLM review returned zero actionable suggestions. |
| Light-theme green failed AA and mobile had no `h1` | PR #240: the light green becomes `#2f7a74` (5.05:1 on white) and the mobile top-bar title becomes the page `h1`. Axe-core audit and a CSS regression. |
| The palette could not move within a list | PR #254: "Jump to oldest unread article" and "Open a random unread article" act on the loaded river rows and disable when none are unread. |
| Manage feeds had no filter | PR #260: a quick filter over feed name, URL and folder, with an honest no-match message. |
| Image proxy responses omitted `Referrer-Policy` | Merged in #246: every proxy response sends `no-referrer`, matching `/v1/` and `/content/`. GLM's one major comment was refuted with the outbound-request evidence; all checks pass. |
| Every authenticated request rewrote the session row | Merged in #252: `ResolveSession` reads first and only extends the idle expiry when it was last written more than a minute ago, or the session is already at its absolute limit. Sliding expiry, remembered sessions and the absolute cap are covered by clock-controlled regressions. |
| Search snippets did not mark their matches | Merged in #275: query terms are highlighted with `<mark>`, deduplicated and sorted longest-first, bounded and escaped. Regression tests cover the marked term, the unchanged text, the shared-prefix case and a one-character query. |

## Implemented from the 2026-12-29 web client engine pass

A review of the web client engine against baseline `85c7b450` covered
`web/src/sync`, the IndexedDB store, the service worker, start-up, memory,
background updates, two tabs, bad networks, expired sessions and generation
rotation. The results below are removed from the remaining backlog; merge
status is tracked in each PR. Measurements used Node and fake-indexeddb
micro-benchmarks of the exact code paths (synthetic entries shaped like
`store.PageEntries` projections), not a live browser.

| Item | Result |
| --- | --- |
| Raw bootstrap entry projections were cached and persisted but never read | PR #304 stops `setRaw` for entries in `runtime.ts` `mergeItem`; subscription, folder and label-definition raws remain. No consumer reads entry raws and change pages never update them, so stored copies also went stale; the store format is unchanged and older clients are unaffected. At 100k entries, measured heap fell from 527 to 27 MiB, IndexedDB full save from 35.0 to 16.2 s and load from 791 to 389 ms. Red/green regression, full web suite, typecheck, lint and CI pass. |
| `SyncClient.state()` scanned the whole outbox on every read (C1) | PR #306 indexes pending writes by `(principal, entry)` while preserving pending order and separate ranges. 5,000 reads against a 20k outbox fell from 1,162 to 31 ms. Characterization and regression tests, full web gates and CI pass. |
| Every leader persist made a follower reload the entire cache | PR #322 coalesces cross-tab sync notices with a trailing debounce and in-flight skip, and stops broadcasting intermediate bootstrap flushes. Reloads inside `mutate()` before applying a change remain immediate for correctness. Measured follower reloads per five-action burst fell from 15 to at most 2, bootstrap broadcasts from 10 to 1, and idle polls became free. Tests, gates and CI pass. |
| Generation rotation left stale front, entry and content queries (C17) | PR #339 resets `front`, `entry` and `content` with `position` and `river`, and closes a front-page reader as the river path does, so the front screen no longer adopts old coverage and writes it back to local storage. Regression test, gates and CI pass. |
| Expired web sessions had no single 401 path (R6) | `request.ts` threw a 401 with no policy and only the initial `/v1/me` restore handled expiry, leaving scattered errors and a sync retrying forever. PR #360 (closed) added a registered 401 handler excluding `/v1/session/login`, kept the IndexedDB outbox untouched, explained that saved reading actions are kept and returned to the intended URL after sign-in. It was closed in favour of #380, which handles the same case with fewer side effects: only Earnest's own 401 ends the session, offline copies stay, and a test runs the real request layer from the answer to the sign-in form. |
| The reader showed a stale content error while offline (D2) | The content query is `enabled: online` with `gcTime: 0`, so a failed fetch kept its error after going offline and rendered an error banner whose "Try again" could not work. PR #376 suppressed the banner while offline and was closed in favour of #345, which contains the same repair with its own test. |
| Front-page passive reads were not queued until sync was ready (C16) | Already fixed on main: `web/src/App.tsx` queues `markOpened` through `pendingOpened` and flushes it when `sync.ready`, and `River.tsx` retries pending writes on a 600 ms loop. |

## In flight from the 2026-12-01 Codex pass

The remaining branches were cut from the same baseline and passed their local
gates; CI and GLM review were still running when this section was written.
Move each row up to "Implemented in this review" only after its PR merges.

| Item | Branch | Local verification |
| --- | --- | --- |
| Mac find state resets between articles and accounts; entry identity reload (PR #265) | `codex/mac-reader-reset` | ReaderTests plus full app suite, 243 tests locally; all checks green except the Mac `app` job, which stayed queued on the `xcode-27` runner behind a repository-wide Actions backlog. GLM review returned zero actionable suggestions. |

## In flight from the 2026-12-01 Opus pass

These PRs were cut from `origin/main` during the pass and left open for the
owner to merge. Each has a regression test that failed before its fix. Move a
row up to "Implemented in this review" only after its PR merges.

| Item | PR | Branch | Verification and review |
| --- | --- | --- | --- |
| Atom entries without `<published>` are dated by `<updated>`; the first stored date survives edits, and the posting cadence reads it | #251 | `opus/atom-updated-date` | Postgres-backed regressions, including the cadence after an edit. Round 1: the cadence finding fixed, four findings declined with reasons in the commit. Round 2: no findings. |
| RSS `email (Name)` authors show the name | #248 | `opus/rss-author-names` | Parser tests. No findings. |
| An empty front page adopts new coverage at once (web, Mac, Android) | #259 | `opus/front-page-empty-adopts` | Web, Mac and Android regressions. No findings; all checks green. |
| Search and Ask use the `entries_search` GIN index | #249 | `opus/search-gin-index` | One-word search on 210k entries: 1,099 ms to 0.8-3 ms. Plan tests with `enable_seqscan=off`, a language-semantics test and a guard that every configuration `entry_search_config` names is covered. Two minor-only rounds. |
| The web sync store saves only the IndexedDB records that changed | #267 | `opus/web-sync-incremental-store` | On 210k entries a reading action went from about 3 s of long tasks to none, and the first sync blocks 1.7 s instead of 9.6 s. Store tests on fake-indexeddb, a store-equals-live invariant and rollback tests. Round 1: a blocked-open connection leak fixed, the checkpoint contract documented, a post-410 rollback test added. Round 2: no actionable findings; its one comment assumed a rollback leaves the client journal open, but `rollback()` ends with a checkpoint. |
| gzip for JSON API responses (`/v1/`, `/openapi.json`, GReader) | #255 | `opus/gzip-api-json` | 68 KB entry page to 6 KB, 398 KB bootstrap page to 51 KB, 156 KB subscriptions to 5.5 KB. GET only; SSE untouched. No findings. |
| `j` and ArrowDown load the next page at the end of the river | #261 | `opus/river-j-loads-more` | Pagination tests. Round 1: a selection that moves while the page loads now cancels the move. Round 2: no findings. |
| Android Later toggles off again | #264 | `opus/android-later-toggle` | Robolectric tests. No actionable findings; a false "does not compile" claim was answered on the PR. |
| Client disconnects log at debug, not as 500 errors | #270 | `opus/quiet-client-disconnects` | API test. No findings. |
| "1 post a day", the Today decay label and the stale web-frame paragraph (C6) | #271 | `opus/web-copy-fixes` | Web tests. No findings. |
| `feed.failing` webhooks fire when a feed turns failing | #263 | `opus/feed-failing-webhook` | Postgres-backed regression: once per failing streak, again after a recovery. Two minor-only rounds; `docs/agents.md` now covers a new feed's failed first fetch. |
| The Mac sidebar lists feeds and folders, and reads one of them | #269 | `opus/mac-sidebar-feeds` | FeedListTests, the app (246) and EarnestKit (154) suites, screenshots of the running app. No findings; Mac CI green. |
| Android rows date articles by publication | #272 | `opus/android-row-dates` | Robolectric test. No findings. |

Leftovers to pick up once these merge:

- #249: `TestSearchPrefilterCoversEveryLanguage` reads configuration literals
  with `[a-z_.]+`; widen it to any quoted name (`[^']+`) so a configuration
  name with digits or capitals cannot slip past.
- #263: give `TestRecordFetchAnnouncesAFeedTurningFailing` a webhook for
  another event as a negative control. The fan-out test in
  `webhook_jobs_test.go` covers subscription scoping, not the event filter
  on this path.
- #267: per-record puts make the first sync of a 210k-entry account slower
  in wall-clock time (15 s to 24 s) while blocking far less. Writing records
  in chunks of about 500 would recover most of it, if that matters. A
  2026-12-29 Node + fake-indexeddb measurement at 100k synthetic entries
  still took 16.2 s for a full save after raw entry copies were removed;
  confirm in real Chrome before bucketing records.
- #251: see O8.

Implementation note: in a macOS sidebar `List`, `DisclosureGroup(isExpanded:)`
state was overwritten as rows loaded, closing different folders on each
launch wherever the state lived (scene storage, the sidebar or the row).
PR #269 uses `OutlineGroup`, which leaves expansion to the outline view;
folders start collapsed.

## In flight from the 2026-12-29 feeds pass

These draft PRs were cut from `origin/main` during the pass and left open for
the owner to merge. Each adds a regression test that failed before its fix.
All eight passed `go`, `web`, `image` and `compose` CI on their latest commit;
the GLM review job is skipped for drafts, so no reviewer findings were posted.
Move a row up to "Implemented in this review" only after its PR merges.

| Item | PR | Branch | Verification |
| --- | --- | --- | --- |
| Reject only real DTD directives, not `<!DOCTYPE` text inside article CDATA (half of R35) | #307 | `mistral-large-4-feeds/dtd-prolog-only` | Parser fixture `rss2_cdata_doctype` plus DTD rejection tests. |
| Parse common named time zones host-independently (CET, JST, EET, ...) | #313 | `mistral-large-4-feeds/named-timezones` | Named-zone date tests run on a UTC host; previously host-dependent. |
| Keep the stored publication date when a feed stops sending one (O8) | #327 | `mistral-large-4-feeds/keep-stored-published-date` | `RecordFetch` regression: an edit that drops the date keeps `published_at` and falls back to `first_seen_at` only for new entries. |
| Discover XHTML pages served as `text/xml` and up to two below-the-page-path candidates | #343 | `mistral-large-4-feeds/autodiscovery-below-path-and-xhtml` | Autodiscovery tests for declared links, root paths and the bounded below-path candidates. |
| Accept JSON Feed with a bare version `"1"` | #353 | `mistral-large-4-feeds/jsonfeed-version-1` | JSON Feed parser fixture test. |
| Store one plain-language sentence as the feed health error message | #358 | `mistral-large-4-feeds/feed-health-error-words` | Per-error-class ingest tests; `error_class` unchanged and the private-feed replacement preserved. |
| Use `media:description` as the body when an Atom entry has no content or summary | #371 | `mistral-large-4-feeds/atom-media-description-body` | Fixture `atom_media_description`, including `media:group`. |
| Tolerate non-English weekday names in feed dates | #375 | `mistral-large-4-feeds/localized-weekday-dates` | Fixture `rss2_de_weekday` and date-layout tests. |

## In flight from the 2026-12-29 agents pass

These draft PRs were cut from `origin/main` during the pass and left open for
the owner to merge. Each adds a regression test that failed before its fix.
All six passed `go`, `web`, `image` and `compose` CI on their latest commit,
and the newest-first activity PR also passed `android` and `kit`; the GLM
review job is skipped for drafts, so no reviewer findings were posted.
Rebuilt binaries for #312, #335, #382 and #383 were verified live against
disposable Postgres databases and twelve invented feeds (360 entries). Move a
row up to "Implemented in this review" only after its PR merges.

| Item | PR | Branch | Verification |
| --- | --- | --- | --- |
| Agent-facing errors leaked `transaction:` wrappers and bare sentinels instead of naming the next step | #312 | `mistral-large-4-agents/agent-error-details` | Service `PublicDetail` table, scope-message and stale-generation/handle tests, an MCP clean tool-error test and an API problem-detail test. Live: a missing-scope CLI call says `scope feeds:write is human-only ...`, an unknown revert handle says `unknown revert handle`, and an MCP call with a bad generation says to fetch a fresh generation and retry with the same operation id. |
| `revert` was not idempotent per handle when retried with a fresh `op_id` | #329 | `mistral-large-4-agents/revert-idempotent-handle` | DB-backed `revert_is_idempotent_per_handle` subtest: a retry with a new op id replays the revert and records it, while another principal, expiry and a stale generation still refuse. |
| The CLI could not advance its own read position; `unkeep` was unreachable; empty activity printed a bare header | #335 | `mistral-large-4-agents/cli-position-command` | `position_test.go` covers GET river, PUT briefing with `seq` and `op_id`, invalid view/seq and `no activity`. Live rebuilt binary: `position`, `position --view briefing 123`, `briefing` advances to seq 50 after the position moves, `unkeep` dispatches and clears kept, docs updated. |
| `/v1/activity` was oldest-first only, hiding the newest revertible rows beyond a 100-row page (O3) | #382 | `mistral-large-4-agents/activity-newest-first` | `TestListActivityDescending` plus a CLI query test; OpenAPI and web types regenerated. Live: `order=desc` and `before_id` page newest-first, `after_id` with `desc` is 400, CLI `activity --newest --before-id` works, and the default stays ascending. |
| gReader `stream/items/contents` buffered up to 10,000 full bodies in memory (O6) | #383 | `mistral-large-4-agents/greader-contents-stream` | `TestContentsStreamsInBatches` (450 real plus 10 unknown ids, flushed per batch, valid JSON, bad id 400 before bytes) and `TestContentBodies`. Live: 360 ids come back `Transfer-Encoding: chunked` with the present entries, unknown ids omitted, and `i=zzz` gets 400 with no streamed JSON. |
| Agent skill still said MCP `search` was unavailable | #357 | `mistral-large-4-agents/skill-search-row` | Docs-only; MCP `search` verified live over JSON-RPC returning entry and author-labelled note hits marked untrusted; `docs/agents.md` was already correct. |

## In flight from the 2026-12-29 reading pass

These draft PRs were cut from `origin/main` during the pass and left open for
the owner to merge. All three passed `go`, `web`, `image` and `compose` CI on
their latest commit; the enclosures PR also passed `android` and `kit`. The GLM
review job is skipped for drafts, so no reviewer findings were posted. Move a
row up to "Implemented in this review" only after its PR merges.

| Item | PR | Branch | Verification |
| --- | --- | --- | --- |
| Narrow desktop windows cramped the article beside the list (R4) | #414 | `swe-2-1/intermediate-reading` | Default panes give reading the full workspace below a 600 px reader column (760-1279 px windows), keeping the list mounted and inert so Back restores selection and scroll, and split side by side at 1280 px. Pane-width and app layout tests cover 1024, 1100, 1279 and 1280 px; typecheck, lint and production build pass. Browser measurements and screenshots at 1440, 1280, 1024 and 390 px in light and dark, including Back restoring list scroll and selection. Dragging across the threshold and physical touch were not checked. |
| Feed enclosures were stored but never exposed or shown (C12) | #415 | `swe-2-1/reader-enclosures` | Additive `enclosures` field on entry API responses with regenerated schema and web types; Mac and Android wire models carry it for contract checks. The web reader shows audio/video inline with `preload="none"`, decoded file-name labels shortened to 60 characters, open links and byte sizes; unsafe URLs and picture enclosures are omitted. Service, API and web tests with Postgres, Android OpenAPI contract, 154 EarnestKit tests, typecheck, lint, production build and screenshots of an earlier build at 1440, 1024 and 390 px light and dark. The final label and picture filtering are covered by component tests, not fresh screenshots. Real playback and native UI rendering were not checked. |
| The river rebound its window keydown listener on list changes (C2) | #416 | `swe-2-1/river-keyboard-stable` | One listener per mounted river reads the latest entries, selection, shortcut setting and callbacks through a ref updated before paint. Regression checks window add/remove counts across a list controls rerender; River tests, typecheck, lint and build pass. |

## Priority map

| Priority | Work |
| --- | --- |
| P1 | R1, R2, R3, R4, R5 |
| P2 | R7, R8, R9, R10, R11, R12, R13, R14 |
| P3 | R15 through R22, R33, R34, R35 |
| Delight | R23 through R29, R36 through R38 |
| Design quality | R30 through R32, R39 |
| 2026-12-01 pass | D1, D3 through D15 |

The 2026-12-01 Codex visual and native pass adds C18-C22 and R40-R46:
P2 adds R40, R42, R43, R44, R45, C18, C19 and C20; P3 adds R41, R46, C21
and C22.

The 2026-12-01 Opus pass adds O1-O20; its P1 fixes are the open PRs above.
P2 adds O1-O5, O9, O10, O11 and O16; P3 adds O6-O8 and O12-O15; design
quality adds O17-O19; delight adds O20.

The 2026-12-29 web client engine pass adds W1-W3; P3 adds W1-W3.

The 2026-12-29 feeds pass adds F1-F7; P3 adds F1-F5, while F6 and F7 need an
owner decision.

The 2026-12-29 agents pass adds A1; P3 adds A1.

## Web accessibility

Three concrete gaps at the baseline, all cheap:

- **Light-theme green fails AA.** `--green: #428e87` on the white front-page
  card is 3.85:1 for the small "Read" label, below the 4.5:1 AA threshold.
  `#2f7a74` gives 5.05:1 on white and 4.67:1 on the paper background. Dark,
  black and e-ink themes pass.
- **The mobile layout has no level-one heading.** The only `h1` is the brand
  lockup; below 1099 px the sidebar becomes a dialog and the `h1` leaves the
  accessibility tree, while the top bar title is a `p`. Make the top bar title
  an `h1` on the narrow layout.
- **The sidebar resize handle is outside every landmark.** It is focusable and
  labelled but sits in a plain `div` beside the `nav`, so automated audits report
  content outside landmarks.

## Correctness and performance

### R1: Bound web Activity and Notifications history

`web/src/agents/Surfaces.tsx:16-26` and `:137` follow every 1000-row page.
Grouping at `:87` copies an agent's array for every row, making it quadratic.
TodayAgents and SessionChanges also page all agent changes.

Use infinite scrolling or a bounded recent window with explicit Load more.
Group in one pass. Fetch full agent history only when its panel is expanded.
Acceptance: thousands of rows do not trigger unbounded initial requests or a
main-thread grouping spike; filters and revert/cancel behavior stay intact.
An in-flight pass covers the activity action filter and history bounds; after
it lands, check whether notifications still need paging and whether the UI
explains retention honestly.

### R2: Measure and reduce front-page polling cost

The web polls every 30 seconds (`web/src/FrontPage.tsx`). The server loads all
eligible candidates and content hashes (`internal/store/front_page.go`), ranks
the complete window, then hydrates selected coverage and summary/image data
(`internal/service/front_page.go`). Weekly views can cover thousands of items.
PR #253 batched the per-story hydration; what remains is the complete-window
candidate scan, ranking and polling cost below.

Capture query plans and timings for realistic 7-day and 30-day datasets first.
Consider a compact candidate projection, bounded coverage representation,
focus-driven refresh and ETag/revision short-circuiting. Do not rank only the
newest N entries: complete-window ranking is the product contract.

### R3: Stop rewriting the session row on every request

`internal/service/session.go:95-98` performs an unconditional session update on
every resolution, including API requests and SSE heartbeats. This creates
avoidable WAL, row versions, lock traffic and autovacuum work.

Refresh only when the stored expiry is close enough to the target that the
difference is immaterial. Preserve idle and absolute limits, revocation and
CSRF semantics. Add clock-controlled threshold and absolute-limit tests.

### R4: Give narrow desktop windows a real reading layout

Above 759px the web keeps list and reader side by side. At 800px the measured
reader is only 368px wide. Introduce an intermediate layout that gives an open
article the workspace while retaining a clear Back control and restoring list
scroll/selection on return. Verify 760, 800, 900, 1024 and 1100px.
At 900px the reader toolbar also collapses to icon-only buttons; keep the most
important labels or make the compromise explicit.

### R5: Bound Mac list refresh and row work

`clients/mac/App/Sources/WindowModel.swift:430-452` follows every cursor and
publishes the complete result. The AppKit table is not virtualized. Large All
articles or feed histories can cause repeated downloads, sorting and row-height
work on the main actor.

Measure with a large account, then add bounded initial pages plus Load older or
a virtualized list. Keep selection and the open article anchored across append.

On a seeded 210,000-entry account, opening All articles issued about 2,100
requests for every row, and each later visit refetches everything since the
last refresh. The per-feed and per-folder lists in PR #269 reuse the same
loop, so bound them together.

### R7: Reuse signed content URLs until expiry

`web/src/ArticleReader.tsx` sets `gcTime: 0` on the signed URL query, so every
reader unmount discards a still-valid capability. Cache until shortly before
`expires_at`, keyed by entry and image mode. Never reuse across accounts or
past expiry; preserve typography changes and offline fallback.

### R8: Remove Android's sequential content round trips

`AppViewModel.openEntry` fetches and saves raw content before requesting the
signed URL. Display can wait for two round trips. Do not simply drop the raw
request: it populates the offline copy.

Display the signed URL as soon as available, warm raw content asynchronously
and keep deterministic fallback. Test cancellation, account switching, 401s and
offline-cache completeness.

### R9: Add bounded backoff to Mac SSE reconnects

`SyncCoordinator.runEvents` reconnects after every clean close or transient
failure with a fixed three-second delay. A closing proxy can cause a perpetual
request loop. Use bounded exponential backoff with jitter, reset after a
healthy stream and keep 401/403 terminal. Inject sleep/clock for tests.

### R10: Highlight search matches safely

Search snippets render as plain text and server snippet markers are empty.
Return structured match offsets or render safe text segments with `<mark>`.
Never inject HTML. Define behavior for phrases, multiple terms, Unicode case
folding, regex characters and agent notes.

### R11: Define the Android widget contract

The widget is labelled Front page but selects the five highest-sequence
non-deleted entries without reading state, shelves, mutes or server ranking.
Done items can appear. Prefer caching and showing the server's front page;
otherwise rename it Latest and define whether read/Done items are excluded.

### R12: Add a shared reading text-size setting

Web typography controls theme, measure and font but not size. Android has local
zoom and Mac has window zoom; there is no synced reading size. Design one
bounded scale in the shared settings schema, preserve per-feed overrides and
apply it to header and content. Test 200% text on every client.
The font choice needs a live preview too, and the current dyslexia option is
Verdana with extra letter and word spacing rather than a dedicated face.

### R13: Make onboarding measurement non-blocking

`web/src/Onboarding.tsx` disables Continue through up to eight 2.5-second polls.
Show which feeds remain, allow continuing without the optional recommendation
and keep the firehose advice available later in Manage feeds.

### R14: Filter Manage feeds

Add a filter for title, URL, folder and failing health while preserving compact
rows and folder organization. This is a small, high-frequency productivity win.

## Native parity and reader features

### R15: Expose labels in article actions

The API supports label definitions and membership (`/v1/labels`), but web
reader/list actions do not expose membership and there is no public batch
lookup for selected states, even though the service has `EntryLabelNames`
internally. Add a label submenu or popover with clear selected states,
optimistic feedback and Undo, backed by an additive batch lookup or safe
projection. Labels are not in the offline reading-state outbox, so this should
start online-only and fail visibly instead of queuing silently. Keep labels
shared with rules and import.

### R16: Add mark-through actions to Mac and Android

The web has Mark the rest read and Mark read up to here. Add equivalent native
range actions with an exact scope preview and confirmation. Later arrivals must
stay unread.

### R17: Build a macOS notification center

Mac has Activity but no Notifications surface. Add held, delivered, failed and
withheld states, Cancel for held items and post-restore release. Reuse service
semantics rather than creating a second delivery model.

### R18: Add focus mode

Hide sidebar/list chrome while reading and restore the previous layout on
Escape. Keep Back, article actions and a visible way out. On Mac use the
existing independent-window model. Respect reduced motion and reading position.

### R19: Expand catch-up commands

Add Open oldest unread, Open a random unread article and Jump to next feed with
unread articles to the command palette. Define deterministic empty-list,
filtered-view and pagination behavior.

### R20: Put per-feed controls at the point of reading

Extend the existing per-feed typography popover or add a compact feed menu for
cadence, mute, refresh and feed settings. Confirm destructive actions and show
current state.

### R21: Show honest reading time and progress

Prefer a server-computed sanitized word count or a clearly labelled estimate
over an excerpt-based number. A subtle progress indicator must not introduce
another scrolling container.

### R22: Replace browser confirms with styled web dialogs

Feed deletion, credential clearing and some account actions still use
`window.confirm`. Use a styled destructive confirmation with safe defaults,
Escape behavior and focus restoration, matching the rest of the interface.

### R33: Unread counts for folders and labels

Counts are requested only in unread-count mode and return per-feed totals. The
sidebar sums a folder total client-side, but label rows carry no count and
river mode shows no per-feed signal. Extend the counts query to folders and
labels and decide whether river mode shows a compact per-feed unread dot.

### R34: Group Android Edition by feed

The web groups Edition by subscription for deterministic order; Android still
renders a flat sequence-sorted list. Reuse the same grouping and show the feed
icon or letter mark, matching the web and Mac readers.

### R35: Protocol and parser hardening

Wrong-method requests return 404 instead of 405, and the feed charset scanner
rejects a literal `<!DOCTYPE` or `<!ENTITY` anywhere in a document, including
article text. PR #307 (in flight) narrows the scan to real DTD directives in
the prolog. Keep the XML attack rejection and answer known paths with 405 when
the method is wrong.

### R40: Publish typed Mac connection status

The front-page masthead shows "Offline" whenever `AppModel.connectionNote`
is non-nil (`FrontPageView.swift`), but that string also means "Live updates
interrupted; retrying", queued operations expired, and still syncing. In
unread-count mode, `SyncStatusView` appends `unreadCountsError` only when no
other status text exists, so stale badges hide behind "Updated just now".
Publish a typed state (offline, retrying, degraded, ok) plus a counts error,
and give the counts error priority in the sidebar foot. Test both surfaces
with a failing counts request and a transient event-stream close.

### R41: Reserve space under the Mac reader capsule

The blocked-images and offline-copy capsule overlays the bottom of the
article (`Reader.swift`) without inseting the web view's scroll content, so
the last lines can stay hidden behind it with no way to scroll above. Add a
safe-area-aware bottom content inset while the capsule is visible, and test
the deepest visible line with and without the capsule.

### R42: Distinguish Mac library loading from empty

`MainWindow` chooses "No Articles" and the shelf empty states from
`rows.isEmpty`, and the Feeds screen shows "No Subscriptions" from
`feeds.isEmpty`, with no loading branch. A cold launch or slow connection
flashes a definitive empty state before requests settle. Track first-load
state per surface, show skeletons or progress, then swap to the empty state.
Test cold launch, offline relaunch and a slow first response.

### R43: Serialise Mac cadence writes and reconcile cancellation

`AppModel.setCadence` mutates the feed immediately and registers undo;
the named task can be cancelled by sign-out, server change or a competing
`feeds` task without restoring the optimistic value. Rapid edits can leave
the list and undo stack describing a value that was never sent. Serialize
cadence writes (or record pending intent and reconcile on cancel) and make
undo operate on the confirmed value. Reproduce rapid cadence edits and a
cancel between them.

### R44: Cancel Mac AI discovery and model checks

Provider discovery and billable model-check requests are untracked Tasks;
`reset()` cancels only load/save. Closing the catalogue, switching provider
or signing out leaves them running. Track those tasks and cancel them in
`reset()` and on disappear, and assert no request continues after dismissal.

### R45: Verify Mac last-window and wake behaviour

Docs promise Earnest stays running for background sync, but no
`NSApplicationDelegate` overrides
`applicationShouldTerminateAfterLastWindowClosed`, and no wake/foreground
observer exists. Verify on a real Mac; if the last window quits the app, keep
it alive until sync stops, and add an explicit observer for wake catch-up.

### R46: Bound Mac image cache cost and decode size

`MediaStore` uses an `NSCache` with no cost or count limit and retains full
`NSImage`s; feature images can be 1200 px while the front page shows them at
about 200 pt. Downsample to display scale, assign cache cost, and set
count/byte limits. Measure peak memory with a large image-heavy front page.

## Delightful additions

### R23: Morning paper colophon

At the end of the Front page, optionally show source count, reading time, top
authors and articles opened. Keep it local and private, without streaks or
guilt. Start from the top is more useful than resetting reading state.

### R24: Coverage paths

For multi-source stories, show a small source-diversity path or sequence.
Let readers move through coverage without losing their place. Preserve the
difference between feed count and independent reporting.

### R25: Make quiet refresh feel intentional

The front page already preserves visit order. Show a subtle new-story count
and one Apply action rather than a spinner or intrusive banner. Keep keyboard
and screen-reader access.

### R26: Reading queue by time budget

Let the user choose I have 10 minutes and assemble a transient queue from
unread articles using honest reading-time estimates. Do not add another
persistent shelf or an opaque ranking system.

### R27: Publisher-aware reading presets

Offer a small gallery such as Newsprint, Screen, Paper and E-ink. Keep contrast
and measure constraints and preview changes before saving.

### R28: Shareable source collections

Export a folder or front-page selection as an OPML subset or readable HTML
digest. Require explicit confirmation, omit private-feed credentials and match
Earnest's visual quality.

### R29: Optional local reading-history timeline

A device-local Previously read view grouped by day could make the archive
useful without turning Done into a dumping ground. Provide clear retention and
never sync private history as a surprise.

### R36: Give agent briefs their own surface

Briefs are `<details>` rows nested in the Today river. Promote them to a panel
with the prompt, the source-version fingerprint and a dry run, so an agent's
morning brief is reproducible rather than a row among articles.

### R37: Per-feed quiet hours

A feed that posts constantly could be silenced for a window without
unsubscribing. This needs a policy decision about what quiet means for counts,
retention and agent briefs before it is built.

### R38: Reply-to-article drafts

For newsletters, a mailto draft or a saved note would connect reading to
writing. Scope and privacy need care: never send publisher addresses or stored
article text to a third party without an explicit action.

## Design quality

### R30: Update pre-front-page settings copy

Reading mode still says A river that ends and A river with unread counts, while
Front page is primary. Distinguish Front page windows from optional river lists
without changing stored enum values.

### R31: Run a focused accessibility audit

Check dynamic front-page announcements, virtualized-list speech, toolbar
overflow at large text, context-menu focus return, Mac WebView accessibility and
Android TalkBack through inline swipes. Preserve the existing skip link,
focus-visible styles, reduced-motion handling and native labels.

### R32: Keep macOS polish restrained

Useful touches: calmer sync-state transitions, consistent relative timestamps,
a more informative masthead and clearer selected rows in dark mode. Avoid
decorative gradients, excess transparency and gratuitous motion in a reader.
The visual pass (PR #250) removed the wide rainbow stripes from the sign-in
card and sidebar and uses blur-only translucency on floating surfaces behind
a support check with solid forced-colour fallbacks; keep it at that level.

### R39: Make the web sidebar sync foot as informative as the Mac one

The Mac sidebar foot shows transfer, pending changes and a relative last-synced
time on a 30-second timeline. The web foot says only "Reading actions synced".
Bring the same richness to the web, including the offline note and the number of
waiting actions.

## Additional findings from the concurrent Codex pass

These were not already covered above. Entries that duplicate R1-R39 are folded
there rather than repeated.

### C2: Stop re-binding River's keyboard listener every render

`orderEntries` returns a fresh array on every render and `entries` is in the
window keydown effect's dependency array, so the listener detaches and
reattaches constantly. Use refs like the command palette does.

### C3: Skip one corrupt cached row on Mac offline restore

`clients/mac/App/Sources/AppModel.swift` maps every cached entry with
`try cachedEntry(...)`; one undecodable row throws and clears the entire
cache. Resource rows already use `compactMap`; do the same here and keep the
restorable rows.

### C4: Sign out on an Android 401 instead of showing stale content

`AppViewModel.openEntry` treats every failure alike and falls back to cached
HTML, so a revoked token silently serves old articles. Extend the bounded
round-trip work in R8 to distinguish unauthorized `ApiException`s and route
them through the existing expiry path.

### C5: Bound the outbound host limiter

The outbound host-limiter map (`internal/outbound/outbound.go`) never evicts
idle hosts. Evict hosts that are not in use; this is a small, isolated change.
The image-proxy `Referrer-Policy` half of this item merged in #246.

### C6: Correct the stale web-frame paragraph

`docs/web.md` still says the article frame runs no keyboard-forwarding script
and gains no script permissions, contradicting `frameScript`, its hash-admitted
CSP and the recorded decision. Update the paragraph. PR #271 (open) does.

### C7: Hide the notifications release action when it cannot apply

Notifications renders "Release current notifications" unconditionally, even
with no held items and no withheld generation. Disable or hide it until a
release is meaningful, and say what generation it releases.

### C8: Fix the mark-rest shortcut hint

The command palette advertises `Ctrl+K, Enter` for "Mark the rest read", but
`Ctrl+K` only opens the palette. Drop the hint or describe the command without
a fake direct shortcut.

### C9: Make passive reading legible

Opening an article marks it read with no feedback, and the session-end count
mixes passive opens with explicit Done/Later/Keep choices. Add a quiet
"opening marks articles read" hint and report opened articles separately from
explicit choices.

### C10: Do not offer onboarding again after an import

`firstRun` still ORs `onboardingStarted`, which any click sets, so leaving and
returning after importing OPML can show step 1 again. Fold this into R13.

### C11: Give Mac a real "while you were out" window

The Mac client fixes agent changes to `now - 24h` and stores no per-identity
last-seen time. Align it with the web's last-visit window or make the horizon
visible in the UI.

### C12: Surface enclosures in the reader

Podcast enclosures are parsed and stored but never shown. Even a simple play or
download link would make podcast feeds usable.

### C13: Highlight verified citations in the article frame

Summaries carry verified passages, and the frame already has a
nonce-authenticated message channel, but nothing highlights the cited text in
the article. This belongs with the provenance/marginalia work in R23.

### C14: Multi-select bulk triage

Range marking exists, but there is no way to select many arbitrary rows and
apply Done/Later/Keep/unread. Add selection mode to river lists and reuse the
existing batch write path.

### C15: Android gesture hints and Load Images parity

Add first-run hints for swipe-to-turn and long-press actions, and the
per-article Load Images control the Mac reader already has.

The following web correctness items came from the Codex visual and native
pass at the same baseline. They are numbered as a continuation of the C list
so the priority map stays stable.

### C18: Keep the reader typography popover in step with settings changes

`ArticleReader` initialises its override draft once and is keyed only by
article id. A settings change from another tab (or a feed override saved
elsewhere) updates the article surface but leaves the popover showing old
values, and saving silently reverts the newer choice. Track the settings
baseline and dirty state as `Settings.tsx` does, or rebuild the draft when the
popover opens. Test external change, local edit and save precedence.

### C19: Do not navigate from a search result after leaving Search

`Search` fetches the selected entry without cancellation or an unmount check,
and the app resolves the destination when the response arrives. Clicking a
result and quickly navigating elsewhere can open an article over the new
route. Abort on unmount and validate the source route (or request token)
before calling `onOpen`.

### C20: Ignore key repeat for discrete shortcuts

The river and app keyboard handlers do not check `event.repeat`. Holding
`e`, `s`, `f`, `u` or `z` repeats mutations before state and UI settle, while
j/k benefit from repeat. Ignore repeats except for movement keys, and add a
regression that dispatches repeated keydown events.

### C21: Expose virtualized row positions

River rows render `role="listitem"` without `aria-posinset` or
`aria-setsize`, so screen-reader users cannot tell where a rendered row sits
in the full result set. Add both from the paged count (known loaded size plus
honest unknown total language), and keep the list label meaningful.

### C22: Avoid front-page section id collisions

Section ids and `aria-labelledby` values are built by slugifying the server
section name alone. Two distinct names that sanitize alike produce duplicate
ids. Prefix the index as well as the slug; add a unit test with colliding
names.

## Additional findings from the 2026-12-01 pass

A fourth read of the web client, the Go server and both native clients at the
same baseline. Entries that duplicate R1-R39 or the C entries above are folded
there rather than repeated.

### D1: Clearing a custom feed title does nothing

`SubscriptionRow` saves `{title: title.trim()}` and reports success
(`web/src/FeedSettings.tsx`), but the service ignores an empty title
(`internal/service/subscriptions.go`). Clearing the field is the natural way to
return to the feed's own title, so the UI promises something the server does
not do. Fixing it needs a deliberate clear signal in the patch contract, a
service rule, an API schema change and a regression test.

### D3: Activity's Action filter is free text

`web/src/agents/Surfaces.tsx` filters activity by an action name in a text
input. The API expects an exact action such as `state.updated`; a typo silently
reports no matches. Use a select of the action names the server writes.

### D4: SendActions refetches integrations for every article

`SendActions` mounts per article and reads `useQuery(['integrations'])` with
`staleTime: 0` (`web/src/integrations/Integrations.tsx`), so every article open
issues a fresh `GET /v1/integrations`. A 30 s `staleTime` removes the request.

### D5: The web front page has no j/k navigation

The Mac client moves through front-page stories with `j` and `k`
(`canBrowse` includes `.frontPage`); the web client supports only Tab and
Enter. A roving selection with `j`/`k`/arrows and Enter to open would match
the native apps and the river. PR #372 moves through stories with `j`, `k`
and `o`; the earlier attempt (#412) was closed in favour of it. Still to do
after that lands: `e`, `s`, `f`, `m` and `v` for the selected story without
opening it (respecting the single-key-shortcut setting and ignoring key
repeat), and the `j`/`k` hint in the reader toolbar on the front page.

### D6: The reader toolbar can show a scrollbar track

`.reader-toolbar` sets `scrollbar-width: none` but no `::-webkit-scrollbar`
rule, so Chrome and Safari draw a track over the toolbar on a narrow pane.

### D7: Memoize the web river's derived list

`web/src/River.tsx` re-derives `loaded` with `flatMap` on every render,
re-sorts it with `orderEntries`, and scans the subscription array once per
visible row. It also rebuilds group maps, cluster info, unread counts and row
visibility sets, and updates `admitted` state during render (around line 105).
Move admission reconciliation into an effect and memoize the pure derivations,
with behavior coverage for unread admission and cluster representation. The
list re-renders on every scroll frame and selection change. This complements
C2 (the keyboard listener).

### D8: More quiet delights

- A river "tide line" at the oldest article that arrived since the last visit.
- A "where I left off" ribbon in the reader at the stored resume position.
- A typographic drop cap for the first paragraph, optional per feed.
- A small agent mark on rows an agent changed, so a returned list explains
  itself.
- A keyboard-driven speed-read mode with the original one key away.
- Empty states as design objects: a consistent illustration and one clear
  action on the Mac and Android, matching the web's empty copy.

### D9: Offer a random article from the Kept shelf

At the session end, a "One from your Kept shelf" action opens a random kept
article as a deliberate reread. The web session-end card already has the
entries and the open path; the pick needs one bounded `view=kept` page. Keep it
opt-in and quiet, not a prompt or a notification.

### D10: Build a macOS Notification Center widget

The Android app has a home-screen widget (R11) and the Mac client has none. A
Notification Center widget for today's headlines would reuse the front-page API
and make the reader feel established on the platform. Define its refresh budget
and its behavior when the account is offline.

### D11: Add native Share-sheet and Quick Note actions

The Mac reader has Share, but there is no Share-menu entry or Quick Note action
to send an article to another app. Scope and privacy need care: never send
publisher addresses or stored article text to a third party without an explicit
action.

### D12: Keep past editions reachable

`service.editionByID` can read one edition by id, but the API exposes only
`POST /v1/editions` and `GET /v1/editions/latest`, so past weekly editions are
unreachable. Add a list route and a sidebar or front-page history, or drop the
stored editions that the product does not intend to keep.

### D13: Let the desktop sidebar collapse

The sidebar is fixed at 15.5 rem with no control; only below 1099 px does it
become a drawer. A collapse toggle with a remembered width would give the reader
the same focus mode as R18 without hiding the navigation entirely.

### D14: Finish the Android empty rows and swipe motion

Untitled rows render blank, and the swipe snaps back without animation. Add the
same "(untitled)" fallback the web and Mac use and animate the release. Recheck
the redesign doc's claim that this is already handled.

### D15: Give the Android Activity screen an empty and error state

Activity renders only grouped rows and swallows failures, so an empty or failed
load is a blank list. Add the shared empty and error components and a retry, as
the other screens already do.

## Additional findings from the 2026-12-01 Opus pass

An Opus 5.5 pass at the same baseline. It imported 26 real public feeds
(news, link blogs, Atom-only blogs, a JSON Feed, YouTube, a podcast,
Mastodon) and seeded a synthetic account with 300 feeds, 10 folders and
210,000 entries over 90 days, then drove the web client headless and the Mac
app (separate bundle ID) and timed the API. Entries that duplicate the R, C
and D entries above are folded there. Items marked *(unverified)* came from
helper reviews of the code and were not reproduced.

Measured on the 210k-entry account (Postgres 18 in Docker on Apple silicon,
warm, before the PRs above):

| Endpoint or action | Time | Size |
| --- | --- | --- |
| `/v1/entries?view=all` (100 rows) | 22 ms | 68 KB |
| `… &unread_only=true` | 105 ms | 67 KB |
| `/v1/entries?view=river` | 387 ms | 67 KB |
| `/v1/entries:counts` | 238 ms | 633 B |
| `/v1/front-page?period=weekly` | 134 ms | 15 KB |
| `/v1/subscriptions` (300 feeds) | 36 ms | 156 KB |
| `/v1/search?q=golang` | 2,116 ms (5,606 ms cold) | 20 KB |
| Web first sign-in (bootstrap) | 16 s, 80 MB transferred, 342 MB heap | |
| Web reading action (Later) | about 3 s of main-thread long tasks | |

Idle web traffic is one `/v1/changes` poll about every 15 s plus SSE, which is
fine.

### O1: Extract the full article on demand

`feeds.extraction_mode` defaults to `on_demand` and Feed settings offers it
(as does `subscriptions.full_text_mode`), but the extraction work query in
`internal/service/fetch.go` selects only `always`, and no endpoint extracts
one article when asked.
Partial feeds such as Engadget, which sends one teaser sentence, never show
more unless the user finds the per-feed `always` setting.

Add `POST /v1/entries/{id}/extract` for human principals only: fetch the
entry's own link through `outbound` (purpose Extract), run
`extract.Extract`, store the result as `source='extracted'` and return it.
Add a "Full article" reader action (shortcut `x`) on web, Mac and Android,
and optionally offer "always do this for this feed" after the third use.
Acceptance: an excerpt-only entry shows extracted text after one action,
agents cannot trigger fetches, and SSRF rules match the fetcher's.

### O2: Keep a new subscription's backlog from burying today

Lists order by ingest `seq`. On import or a new subscription, the whole
backlog of the last-fetched feed gets the highest sequences: after importing
26 feeds, All articles opened on 60 Kottke posts and then podcast episodes
from February to May, above that day's news. This is by design (sequences
never move, so nothing new is missed), but the first impression is poor and
it recurs with every subscription. Options: a "Sort by date published" list
option, or keeping a first fetch's items older than N days out of All
articles until opened through their feed. Needs a product decision.

### O3: Show the newest Android Activity first

The Activity screen asks `/v1/activity?limit=100&grouped=true` once
(`AppViewModel.activity`, collected in `EarnestApp.kt`). The service orders
ascending by id with `after_id` paging (`internal/service/activity.go`), so
with more than 100 changes in the window Android shows the oldest and hides
the newest, which are the ones that can still be reverted. PR #382 (in flight)
adds `order=desc` with `before_id` paging and CLI `--newest`/`--before-id`;
Android's Activity screen still sends the default ascending query and needs to
opt into `order=desc` or page on demand. This is separate from the agent-change
caches that page to exhaustion (see "Native Activity history paging" below).

### O4: Index the embedding cache lookup

The embedding cache lookup `WHERE model=$1 AND input_hash=$2`
(`internal/store/embed_pipeline.go`) has no index: migrations declare only
the `(entry_id, model)` primary key and the HNSW index, so every pending
entry scans the embeddings table. Add an index on
`(model, input_hash, entry_id)` and check the plan on a large table.

### O5: Shorten core-lock hold times *(unverified)*

- `/v1/state:batch` accepts 10,000 writes and runs about seven statements per
  write while holding `LockCore` (`internal/service/state.go`). Ingest of a
  large feed does per-item and per-subscriber round trips under the same lock
  (`internal/service/fetch.go`). Either one stalls every other mutation.
  Prefer set-based statements.
- A retention sweep tombstones every qualifying entry in one core-locked
  transaction with no `LIMIT` (`internal/service/retention.go`,
  `internal/store/sync_queries.go`). The first sweep after an import or
  downtime could hold the lock for 200k entries. Sweep in bounded batches.

Measure lock wait under a concurrent 10,000-write batch and a large first
fetch before redesigning.

### O6: Stop buffering whole responses in GReader and rule dry-runs *(rule dry-run unverified)*

Google Reader `stream/contents` accepted 10,000 ids and accumulated every full
body before encoding (`internal/compat/greader/streams.go`); PR #383 (in
flight) streams 200-id batches behind a cheap upfront validation, with
`ContentBodies` loading only one batch of bodies at a time. A rule dry-run
still loads every body of the week into memory (`internal/service/rules.go`);
bound or stream it.

### O7: Content freshness gaps *(unverified)*

- Markup-only article edits are not stored: the content hash covers title and
  visible text only (`internal/feed/identity.go`), so a fixed link or image
  URL never reaches readers.
- Summaries and blurbs check freshness by content hash only, not by source
  (feed or extracted) or sanitizer version (`internal/service/summary.go`).
- Rule actions re-read the rule under the lock but not the entry's content
  hash, so a model verdict on version A can act on version B
  (`internal/service/rule_execution.go`).
- Hybrid search caps lexical and semantic candidates at 200 each and pages
  after fusing, so deeper pages come back empty
  (`internal/service/semantic.go`).

Each needs a reproduction first.

### O8: Keep a stored publication date when a feed stops sending dates

When an existing entry's content changes and the feed no longer sends any
date, the update writes a null `published_at` over the stored one, so the
article falls back to `first_seen_at`. PR #251 keeps the first date for
entries dated by `<updated>`; extending that to "no date at all" changes
behavior for every feed and was left out of that PR. Raised by its review.
PR #327 (in flight) now keeps the stored date when a feed drops it; whether a
wholesale date rewrite on unchanged articles should be ignored is F7.

### O9: Android correctness items to reproduce *(unverified)*

- Queued mutations launched on `Dispatchers.IO` resolve the account inside
  the coroutine (`AppViewModel.kt`), so a delayed write after sign-out could
  target the next account.
- Sign-out never refreshes the Glance widget: private headlines stay up to
  about 30 minutes, and a tap deep-links an old id. Related to R11.
- A `RoomSyncStore.load()` decode failure returns before `refresh()`, so a
  corrupt snapshot leaves the app unable to bootstrap until its data is
  cleared.
- Read in feed marks an article seen when it expands, even if its content
  fails to load offline (`EntryList.kt`).
- A delayed redundant seen write can override an explicit Mark unread
  (`EarnestApp.kt`).
- The device-login poll state lives in `remember`, so rotation loses the
  displayed code (`LoginScreen.kt`).

### O10: Persist Mac and Android sync state per record

Both native clients save the whole sync mirror as one blob per write, as the
web did before PR #267: the Mac upserts one `snapshots` BLOB
(`clients/mac/App/Sources/Cache.swift`) after each operation
(`EarnestKit/Sync.swift`), and Android rewrites one `sync_snapshot` JSON row
per flush (`db/Daos.kt`), already reading it in chunks because it outgrows a
cursor window. *(Unverified: O(N²) bootstrap merges in `SyncEngine.kt`.)*
On the web this cost about 3 s of frozen UI per reading action at 210k
entries. Store entries, states and objects as rows keyed by record, write
only changed rows plus a small meta row in one transaction, and migrate the
existing blob without losing queued intent. Measure a reading action on a
large account before and after.

### O11: Make search results scannable

Match highlighting (R10) merged in #275, but results still show only a title
and a snippet, with no source, date or favicon. Show the row meta line used
in lists, consider search-as-you-type with a debounce, and drop the "Results
per page: Server default" select.

### O12: Reading-flow shortcuts

- Space at the end of an article opens the next one.
- `n` for the next unread article; `Shift+J`/`Shift+K` for the next or
  previous feed (R19 covers the palette commands).
- A real "mark read" key: `m` only marks unread today.

Check each against the existing shortcut map and the C20 repeat rule.

### O13: A focused device-approval screen

`/device?user_code=` opens the whole Settings > Account page, with the agent
token form above the code field. A dedicated "Approve 'Earnest for Mac' on
<server>?" view with the client name, platform, time requested and
Approve/Deny buttons would be clearer and harder to phish with.

### O14: Manage feeds at scale

Manage feeds is one long page of forms: Subscribe, OPML, Starred import,
Folders, then the subscription list at the bottom. With 300 feeds the list
used most is the hardest to reach. Put the subscription list first, with the
filter (PR #260), unread and volume columns, failing feeds pinned at the top,
and multi-select for move, cadence and unsubscribe; move Subscribe and import
into a compact Add menu.

### O15: Make the onboarding import step friendlier

Step 1 is a bare file input. Add a drop zone, short export instructions for
common readers and "Or paste a site address" so a user without OPML can
start; make the final "Start reading" the primary button. Complements R13
and C10.

### O16: Lexical story clustering without an LLM

Without embeddings the same story from two outlets ("Michael Caine dies at
93" from NYT and NPR) shows twice on the front page, and "One per story" does
nothing. A cheap lexical pass would cover most duplicates: normalized-title
shingle Jaccard above about 0.6 within 36 hours, or the same canonical
outbound link. Feed the existing cluster tables and keep the semantic pass
authoritative when it is enabled.

### O17: Mac front-page layout

PR #262 fixed the letterboxed feature image. Still open: grid cards mix image
sizes and do not top-align, which leaves ragged gaps, and headlines use the
system font while the web uses a serif masthead. Use a full-bleed 16:9 lead
image and a uniform 3:2 image well in the grid, top-align cards, set the
masthead and headlines in New York (`.fontDesign(.serif)`), add small-caps
section labels with hairline rules, and hide disabled toolbar actions when no
article is open. Keep within R32's restraint.

### O18: One masthead line on the web front page

The masthead shows a dateline and "Updated …" a minute apart, with two
Refresh buttons (`web/src/FrontPage.tsx`: the masthead button and the "New
coverage available" one). Use a newspaper dateline ("Tuesday, December 1,
2026"), one "Updated 8:35 PM · Refresh" line, and highlight that single
Refresh when new coverage waits. "Excerpt from <source>" repeats the byline
under every excerpt, and a lead story with "No summary or excerpt is
available." should not take the lead slot. On a 390 px phone the top bar
and masthead both say "Front page" and the masthead block takes about 300 px
before the first story; collapse it on narrow widths.

### O19: Manage feeds, Settings and keyboard help polish

- "Starred articles" sits outside the card pattern the other sections use.
- Folder rows put Rename and Delete right after the name instead of
  right-aligned.
- Subscribe, Add folder and Start reading are secondary buttons where they are
  the page's main action.
- "Measure (characters)" is a bare number; a slider with a live preview
  paragraph would teach what it does.
- Keyboard help renders multi-key shortcuts as one keycap ("g then t, e, l,
  k, d") and wraps the description to three lines. Render separate keycaps,
  widen the description column and group shortcuts by task.
- Mac sign-in: "Sign In" and "Use a Different Server" look identical; make
  Sign In the default prominent button.

### O20: Delightful ideas from the Opus pass

- **Linked-from threads.** Link blogs (Daring Fireball, Six Colors, Kottke)
  mostly point elsewhere. When an article you subscribe to is linked by a blog
  you also read, show "Linked by Daring Fireball" on it, and "Also covered in
  your feeds" on the link post. Outbound URLs are already in the content.
- **Morning edition to e-ink.** Send today's front page as an EPUB or a
  printable single page (print CSS) for a Kindle, Boox or reMarkable, building
  on the e-ink theme.
- **Minutes, not counts.** In unread-count mode, offer "about 40 min of
  reading" per feed and folder from stored text length instead of numbers.
  Pairs with R21 and R26.
- **Feed vital signs.** A 30-day posting sparkline and "last post 3 weeks ago"
  on each subscription, making dormant feeds and firehoses obvious.
- **Quiet arrival.** A soft dot on the sidebar's Front page item (and the Mac
  Dock icon) when the next edition is ready, never a number. Extends R25.
- **Mac platform niceties.** An optional Dock badge in unread-count mode, a
  Share extension with "Subscribe in Earnest" and "Read later in Earnest",
  Spotlight indexing of Kept articles and Handoff of the open article between
  Mac and web. Complements D10 and D11.
- **Saved-search alerts without an LLM.** Let a saved search notify through
  ntfy when a new match arrives, with the budget rules agents use.

## Additional findings from the 2026-12-29 web client engine pass

The web client engine review at baseline `85c7b450` measured the sync runtime
and IndexedDB store in Node with fake-indexeddb on synthetic entries shaped
like `store.PageEntries` projections:

| Measurement | 1,000 | 20,000 | 100,000 |
| --- | --- | --- | --- |
| Merge CPU (parse, decode, merge, raw) | 6 ms | 129 ms | 632 ms |
| Heap delta with raw entry items | +13 MiB | +95 MiB | +527 MiB |
| Heap delta without raw entry items | | | +27 MiB |
| IndexedDB full save with raw items | 53 ms | 2,588 ms | 34,997 ms |
| IndexedDB full save without raw items | | | 16,221 ms |
| IndexedDB load with raw items | 7 ms | 111 ms | 791 ms |
| IndexedDB load without raw items | | | 389 ms |

fake-indexeddb runs in memory and is slower than real Chrome IndexedDB. The
relative splits should carry over; absolute timings need a real-browser check.
Other measurements: `parseJson` on a realistic 1,000-entry page (430 KB) took
4.2 ms; `SyncClient.state()` per read cost 0.006 ms with a 500-item outbox and
0.049 ms with 5,000; `outbox()` deep copy (used by `status()`) took 0.02 ms at
500 and 0.18 ms at 5,000 pending.

### W1: Stop `SyncClient.status()` deep-copying the outbox on every notify

`web/src/sync/runtime.ts` `status()` computes `outboxSize` via
`this.client.outbox().length`, and `outbox()` clone-copies every pending item.
`status()` runs on every notify (each mutate and kick settle), costing 0.18 ms
at 5,000 pending for a number only. Add a `pendingCount()` accessor that returns
the length without copying and use it in `status()`. Test that `status()` and
`outbox()` report the same count while queued writes remain unchanged.

### W2: Back off follower-tab leadership retries

`web/src/sync/runtime.ts` `acquireLead()` schedules a 1,500 ms retry whenever
the poll lock is held. Every non-leader tab wakes about 40 times a minute all
day, a needless battery cost. Add exponential backoff with jitter on repeated
lock misses (reset when leadership is acquired) or hand leadership over through
the BroadcastChannel, and test the retry schedule with a fake clock.

### W3: Do not drop `kick()` hints that arrive while busy

When `kick()` is called while a run is busy it returns and loses the hint. A
change hint landing mid-step then waits up to the 60 s poll for the next sync
pass. Record a pending re-kick while busy and run once more after the current
pass if a hint arrived, with a test covering coalesced hints during a busy step
and one arriving while idle.

## Additional findings from the 2026-12-29 feeds pass

This pass ran 41 hand-written synthetic publisher feeds through feed parsing
and sanitization, then drove the real service on a test Postgres database with
`httptest` feed servers to measure the life of a feed over a simulated year.
The publisher set covered WordPress, Ghost, Substack, Medium, Blogger, Tumblr,
Squarespace, Hugo, Jekyll, Drupal, Discourse, YouTube, Reddit, Mastodon,
Bluesky, GitHub releases and commits, GitLab, a podcast with chapters, a
headline-only newspaper, arXiv, Hacker News, a changelog without dates, Atom
XHTML, RSS 1.0, JSON Feed 1.1, German ISO-8859-1, Japanese, Arabic, relative
URLs, srcset, tracking parameters, duplicate items, rotating GUIDs, `xml:base`,
bad dates, future dates, enclosure images and Media RSS. Two defects shared by
several publishers were repaired in the in-flight PRs above: empty Atom bodies
when only `media:description` is present (#371) and nil dates when the weekday
is localized (#375); DTD-like text in CDATA was also repaired in #307.

Life-of-feed measurements against the real service (entries after each phase):

| Scenario | Entries | Result |
| --- | --- | --- |
| GUID changed once, same links and titles | 10 to 20 | 10 duplicates, 2 requests |
| GUID changed every fetch, 5 fetches | 50 | 40 duplicates, 5 requests |
| Whole archive re-sent with new dates | 10 | no duplicates, `published_at` rewritten on 10/10 |
| Feed shortened to 3 entries | 10 kept | no loss, 2 requests |
| Republished with small edits | 10 | no duplicates, content-hash update |
| Moved with 301 | 1 | `permanent_redirect` recorded, no duplicates |
| Moved with 302 | 1 | no `permanent_redirect`, no duplicates |
| HTTP 410 for a fetch, then ok | 1 preserved | no loss |
| HTML page for a day, then feed again | 1 preserved | no loss |
| HTTP 500 for a fetch, then ok | 1 preserved | no loss |

HTTPS upgrade and TLS certificate expiry still need a TLS test server with a
controllable certificate; the 301-move and network-class failures cover the
same no-loss and no-duplicate path. The pass also checked conditional
requests/304, Retry-After and Cache-Control scheduling, per-host spacing, SSRF
dial-time checks, deep-nesting bounds, legacy identity adoption, charset
decoding, the sanitizer allowlist/srcset/URL policy and the YouTube/Reddit
discovery mappings and found them sound.

### F1: Strip tracking parameters from links inside article bodies

The parser cleans item and GUID URLs of tracking parameters, but the sanitizer
does not strip `fbclid` or `utm_*` from in-body `href`s. Changing sanitizer
output alters stored content, so decide the rule and cache-version impact
first. Acceptance: sanitization removes tracking parameters from body links
while preserving relative URLs, fragments and signed URLs, with tests for
`fbclid` and `utm_*`.

### F2: Keep a useful link when the sanitizer drops an embed

The sanitizer intentionally drops `iframe` and video embeds for safety, so a
WordPress embed post keeps only its caption text. Preserve a safe fallback such
as a link to the embed source or an enclosure, using the existing URL policy.
Test an embed-only post and confirm the fallback does not bypass sanitization.

### F3: Show all authors in multi-author feeds

An arXiv feed entry renders only the first author in the author field. Preserve
all authors or render a combined byline, with tests for feeds that send
multiple authors and for entries that send only one.

### F4: Promote Mastodon `media:content` images to the item image

A Mastodon entry carries its image as `media:content` inside the body, but the
item image stays empty. Promote it when the entry has no other image while
keeping the in-body image, and add a fixture test.

### F5: Do not strip literal markup-like plain text in descriptions

The `looksLikeHTML` heuristic treats a plain-text description containing a
literal `<!DOCTYPE` or tag-like text as HTML and loses the text. Narrow the
heuristic to actual markup and add plain-text fixtures for doctype-like and
tag-like descriptions.

### F6: Adopt an entry when a publisher changes its GUID (owner decision)

Measured cost of doing nothing: a one-time GUID change duplicates every
article in the feed (10/10 above), and rotating the GUID every fetch duplicates
10 per fetch (50 entries after 5 fetches). Proposed rule: on a fetch, when a
new identity is absent but the feed contains an existing entry with the same
URL and title and that entry's stored GUID is absent from the current document
(the publisher replaced it), adopt it by updating `identity_hash` in place
using the existing legacy-identity mechanism, keeping `first_seen` and `seq`.

This needs an owner decision rather than a silent build: the identity rule is
frozen, and URL plus title alone can conflate two genuinely different articles
that reuse the same link and title (for example a recurring "Week in review").
Acceptance if adopted: a regression proves two different articles with
different content or title are never merged, and an unchanged article keeps
its `first_seen` and `seq`.

### F7: Decide whether re-sent archive dates may rewrite published_at (owner decision)

Re-sending the whole archive with new dates leaves 10 entries with no
duplicates but rewrites `published_at` on 10/10 unchanged articles. The current
rule is that the publisher date wins; PR #327 only stops the date being nulled
when a feed drops it. Decide whether an unchanged article should keep its
stored date when the feed rewrites dates wholesale. Acceptance: a documented
policy and regressions for a changed date on unchanged content, a dropped
date, and a new entry with a new date.

## Additional findings from the 2026-12-29 agents pass

This pass reviewed the MCP server, CLI, `cmd/earnest`, Google Reader adapter,
triage/undo and activity logs against baseline `85c7b450`, driving a local
server with app, agent-api and agent-mcp tokens, twelve invented feeds and a
compatibility password. The six findings above are in flight; one backlog item
remains:

### A1: Populate `newestItemTimestampUsec` in gReader unread-count

`stream/items/unread-count` hardcodes `newestItemTimestampUsec: "0"` for
every subscription and tag. Real Google Reader clients may use it to order
unread feeds. Compute the maximum unread entry time in the same grouped query
and add a regression with mixed read and unread entries. Low value; costs one
aggregate per call.

The pass also checked and found sound: MCP audience separation (an api-audience
token on `/mcp` gets 401 with a clear detail, no auth gets 401 with
`WWW-Authenticate`, the origin allowlist is enforced); `advance_position` and
`annotate` replay with the same `operation_id`; `get_briefing` returns
`generation`/`through_seq`/`has_more`, groups by cadence and marks stored text
untrusted; the notify budget queues 3 sends and returns 429 with the budget
object and CLI suffix on the 4th; triage and revert restore before-values and a human edit between them
blocks the revert with 409; activity rows show `next_action`
revert/cancel/nothing with reasons; `changes` head plus `--cursor` resume
works; gReader ClientLogin, CSRF token checks, list ETags, id filters,
contents, edit-tag, mark-all-as-read timestamp validation, unread-count and
405/404 handling match `docs/greader.md`; token creation refuses human-only
scopes for agents (the message now names the scope in #312); `whoami` masks
the token.

## Additional performance candidates

Code-reading claims from the review backlog that are not covered by the
numbered entries above.
Each needs a measurement (query plan, timing or a large-account trace) before
it is redesigned.

- **Native Activity history paging.** Mac and Android loop until the activity
  history is exhausted on every refresh. Bound the initial window and page on
  demand, as R1 proposes for the web.
  These are the agent-change caches; Android's Activity screen instead
  stops at the oldest 100 changes (O3).
- **JSON Feed parsing buffers every item.** `internal/feed/jsonfeed.go`
  accumulates all raw items before decoding; stream them instead.
- **Gemini embeddings are one request per text.** `internal/llm/gemini.go` does
  not use the batch endpoint.
- **`semantic_queries` grows forever.** `internal/service/semantic.go` caches
  every distinct search description with no TTL or LRU.
- **Ask loads full source text per fused candidate.** `internal/service/ask.go`
  issues one content query per candidate in a loop.
- **`pipelinePending` sweeps entries per pass.** `internal/store/embed_pipeline.go`
  has no pending-work table or processed-seq watermark.
- **The front-page candidate mute scan cannot use an index.**
  `internal/store/front_page.go` matches keyword mutes with
  `position(lower(m.value) in lower(e.title))` over the whole window; a
  firehose-heavy account pays for it on every refresh.
- **The web sync snapshot is one IndexedDB record.** Measured at 210k
  entries: about 3 s of main-thread long tasks per reading action
  (`web/src/sync/store.ts`). PR #267 (open) splits it into per-record
  stores and PR #304 (open) stops persisting unused raw entry copies; the Mac
  and Android equivalents are O10. At 100k synthetic entries a full save still
  took 16.2 s without raw copies in fake-indexeddb; measure in real Chrome
  before bucketing records.
- **Android builds an OkHttpClient per API instance.** Share one client and
  connection pool.
- **Android re-parses subscription and mute JSON on the UI thread.**
  `River.fields()` parses raw JSON on every membership check.
- **The river page query orders by global sequence.** `entryPageQuery` ends
  with `ORDER BY e.seq DESC LIMIT n` after subscription, state and mute
  filters; migrations provide per-feed `(feed_id, seq DESC)` indexes but no
  global non-deleted sequence index. Measure at 200k entries before adding an
  index, including unread-only and decayed Today filters.
- **Offline warming repeats on refetches.** The service worker fetches up to
  ten article bodies for every `/v1/entries` response, including filter
  switches and background refetches. Warm only newly seen ids or use a
  cache-first strategy; measure duplicate fetch rate first.
- **A large account's first web sign-in.** At 210k entries it downloaded
  168 `bootstrap/state` pages (56.6 MB) and 57 `bootstrap/entries` pages
  (23 MB) in 16 s, with a 342 MB JS heap. PR #255's gzip cuts the transfer
  about tenfold; see the #267 leftover above for the wall-clock cost.
- **`/v1/entries:counts` scans every retained entry.** Unread is the
  absence of a state row, so the partial unread index cannot help
  (`internal/service/entries.go`). 238 ms warm at 210k entries; acceptable
  today.
- **Android reader and list work on the main thread** *(unverified)*. Each
  article swipe destroys and recreates the WebView and rebuilds the offline
  HTML during composition (`ReaderPane.kt`, `Reader.kt`); images decode at
  full resolution (up to 1,200 px) for 80-208 dp slots with an 8 MB bitmap
  cache (`MediaCache.kt`); the root collects one monolithic `UiState` and
  sorts and filters lists during composition (`EarnestApp.kt`,
  `EntryList.kt`).

## Explicit deferrals and non-findings

- Android's HTTPS-only origin check is not a general plain-HTTP support bug:
  the API requires HTTPS and the network security config forbids cleartext. A
  split HTTPS-app/HTTP-content deployment needs an explicit security decision.
- Black right-half screenshots in some headless Chromium iframe captures were
  not reproducible in DOM geometry or direct iframe captures.
- Complete-window front-page ranking and atomic range marks are intentional.
- Agent-triggered paid summaries remain a policy question. Removing a capability
  or adding a scope needs an owner decision.
- Summary input is not bounded like other pipeline tasks. A fix needs an
  explicit excerpt policy, accurate user-facing notice and cache-version
  coverage, not a quick truncation.
- The web frame keeps `allow-popups-to-escape-sandbox` so publisher links open
  with their normal origin and storage. Removing it reduces the escape surface
  but can break sites that expect cookies; changing it needs a compatibility
  decision.
- Existing redirect-alias duplicates are not automatically merged. Cleanup
  needs a separate data-safety review.
- Real-provider LLM calls, production restore/update, physical Android devices,
  TalkBack, VoiceOver and Instruments traces were not performed.
- Future-dated feed items keep their date (`internal/feed/date.go` says so).
  PR #251's review asked for a plausibility bound on publication dates; that
  needs a product decision covering `<published>` and `<updated>` alike.
- The web client cache keeps entries, states and tombstones (`goneEntries`)
  for the life of a generation. Client-side pruning would change resurrection
  semantics (`mergeEntry` revives only through `goneEntries`), so it waits for
  a server tombstone-expiry contract.
- MCP `initialize` answers protocol version `2025-11-25` when a client offers
  `2026-07-28` (SDK v1.9.1 supports both and tools work), so the version
  wording in `docs/agents.md` stands.
- CLI `briefing` defaults to the `today` (river) position while MCP
  `get_briefing` defaults to view `briefing`; both are documented per surface
  and unifying them would change behaviour.
- `stream/items/ids` still accumulates up to 10,000 refs before encoding (about
  16 bytes each); bodies stream in #383 and the small ref slice was left alone.
- `list_entries`' `next_seq` is the last row's seq when paging forward and the
  first page's lowest seq when paging backward; correct and described in the
  schema, but an explicit example would help. `saved-searches show` rejects
  `--limit` although search supports it, which `docs/cli.md` does not promise.

## Verification baseline

- Full Go race suite passed without a database; database-backed tests skipped.
  A complete isolated Postgres 18.6/pgvector-backed rerun then passed every
  package. Gofmt, `go vet`, backup tests and all 44 Python build/packaging
  tests also passed.
- Web baseline: 802 tests passed. Post-fix branches: 804 and 810 tests passed,
  plus typecheck, lint, build and generated-client checks.
- macOS Debug app built with Apple Development signing. EarnestKit passed 153
  baseline tests and 154 after the sync fix.
- Android core/app unit tests, debug assembly and lint passed on the baseline.
- Browser checks used a populated four-feed disposable server at 1440, 800 and
  390px. Delayed-image layout shift and the Mac sync CPU path were measured.
- LongCat reviews returned HTTP 429; free DeepSeek fallbacks produced no report
  and were stopped. No independent helper approval is claimed.
- The concurrent Codex pass ran `make lint`, web typecheck/lint and focused
  suites on each change, plus Postgres-backed Go regressions against an
  isolated Postgres 18 + pgvector container. Full `make check`, native
  Xcode/Gradle builds, real providers and production deployment remain
  unverified by that pass.
- The third pass opened PRs #246 (image proxy `Referrer-Policy`, C5), #252
  (session expiry throttle, R3) and #258 (search snippet highlighting, R10),
  all now merged. #246's one GLM major comment was refuted with
  outbound-request evidence. #252 and its successor #275 went through review
  rounds that added the remembered-session and absolute-cap regressions, the
  SQL/Go invariant comment, the longest-first and bounded highlight regex,
  and the one-character query case. The `web/search-snippet-highlight`
  branches did not trigger `pull_request` CI on synchronize in the shared
  queue; the change was rebased onto current main as #275, which triggered CI
  normally.
- The third pass's read-only LongCat review of the macOS client completed. It
  confirmed the unbounded all-articles fetch and per-window refetch (R5) and
  found no defect beyond the recorded backlog; it specifically cleared the
  reader sandbox, settings models, API transport, sync merge and login paths.
- The 2026-12-01 stingray pass ran the web client against a disposable Postgres
  and six public feeds, then audited the rendered DOM with axe-core at 1440 px
  and 390 px and measured computed styles. It reproduced the light-theme
  contrast failure and the missing mobile `h1` (both fixed in PR #240) and
  confirmed the resize-handle landmark gap. Its duplicate PRs for the
  empty-URL fix (#247, superseded by #234), the single-entry blurb (#241,
  superseded by #242), the NaN retention guard (#243, superseded by #238) and
  search highlighting (#257, superseded by #258) were closed without merging.
- The Codex visual and native pass ran the full Go suite and an 806-test web
  gate, drove a local stack against isolated Postgres 18/pgvector with four
  public feeds, screenshotted login, front page, reader, settings, feeds,
  search, palette and phone widths, and had a vision model review the
  composition before and after the material pass. Layout was re-measured at
  1440, 1280, 1024 and 390 px with no horizontal overflow. Native changes
  passed ReaderTests and the full 243-test app suite (PR #265) and
  ContentLoadingTests (34 tests, PR #266); Xcode builds used
  `-skipPackagePluginValidation` because unsigned plugin validation fails on
  this host. Android and real-Mac runtime behaviour remain unverified by this
  pass.
- The Opus pass ran the server against Postgres 18 + pgvector with 26 real
  public feeds and a seeded 210,000-entry account, drove the web client
  headless (Chromium through Playwright, CPU profiles and long-task
  observers) at 1440 and 390 px, and ran the Mac app under a separate
  bundle ID, captured with Peekaboo. Its PRs passed the Go race suite with
  Postgres, the web suite (805-816 tests), the Mac app (246) and EarnestKit
  (154) suites or the Android gate, as each change needed. StepFun and
  DeepSeek helper reviews supplied the items marked *(unverified)*; LongCat
  returned HTTP 429 during the review phase, and the DeepSeek ingest slice
  produced no report. Physical Android devices were not used.
- The 2026-12-29 web client engine pass reviewed `web/src/sync`, the IndexedDB
  store, service worker, startup, memory, two-tab, offline, session-expiry and
  generation-rotation paths and ran Node + fake-indexeddb micro-benchmarks at
  1k, 20k and 100k synthetic entries. It found the server-side sync model and
  store consistent with `docs/sync.md` on the paths read. Its PRs (#304, #306,
  #322, #339, #360 and #376) each ran the full web suite, typecheck and lint;
  CI was green on all six. #360 and #376 were closed in favour of #380 and
  #345. A real-browser run at 100k entries was not performed (`earnest-app`
  seeds only about 2k articles), so absolute IndexedDB timings, first paint,
  time-to-reading, longest pause and hour-long memory in Chrome remain
  unverified. No screenshots were needed: none of the changes alters visible
  layout (D2 only suppresses an offline error banner).
- The 2026-12-29 feeds pass ran 41 hand-written synthetic publisher feeds
  through feed parsing and sanitization and the life-of-feed scenarios through
  the real service on a test Postgres database with `httptest` servers. Its
  eight draft PRs passed `go`, `web`, `image` and `compose` CI plus focused
  package tests, gofmt and go vet. Full local CI, per-feed browser rendering
  (the feed table came from the parsed and sanitized fields, not per-feed
  screenshots) and HTTPS/TLS certificate expiry scenarios (which need a
  controllable TLS test server) were not checked.
- The 2026-12-29 agents pass reviewed the MCP server, CLI, `cmd/earnest`,
  Google Reader adapter, triage/undo and activity logs against baseline
  `85c7b450`. Live checks drove rebuilt branch binaries against disposable
  Postgres databases and twelve invented feeds (360 entries, served locally):
  clean CLI scope/revert-handle/MCP errors, `position`/`unkeep` and the
  `briefing` advance, activity `order=desc`/`before_id` paging, and a 360-id
  gReader contents request returning chunked JSON with unknown ids omitted and
  a pre-body 400 on malformed ids. Branch tests (service, api, cli, mcp,
  greader, cmd), `go vet ./...`, `gofmt -l cmd internal` and CI `go`, `web`,
  `image` and `compose` passed; #382 also passed `android` and `kit`. GLM
  review was skipped for drafts, so no reviewer findings were posted. Not
  checked: Mac/Android clients, a real 10,000-id gReader request against a
  200k-entry database, and the rule dry-run half of O6.
