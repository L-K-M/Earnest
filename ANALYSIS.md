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

#416 was closed in favour of #413, which registers the same single listener and also stops the list from sorting and grouping its rows on every scroll frame.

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
Draft #359: moves the sidebar resize control inside the navigation landmark.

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
Draft #310: turns the Activity Action filter into a select, hides Release when nothing is held, caps history paging at three pages and groups rows in one pass.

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
Draft #408: fetches one bounded page at a time and adds Load Older/Load More, keeping selection and the open article anchored.

### R7: Reuse signed content URLs until expiry

`web/src/ArticleReader.tsx` sets `gcTime: 0` on the signed URL query, so every
reader unmount discards a still-valid capability. Cache until shortly before
`expires_at`, keyed by entry and image mode. Never reuse across accounts or
past expiry; preserve typography changes and offline fallback.
Draft #345: caches the signed content URL for 30 minutes keyed by account and hides the dead offline error banner.

### R8: Remove Android's sequential content round trips

`AppViewModel.openEntry` fetches and saves raw content before requesting the
signed URL. Display can wait for two round trips. Do not simply drop the raw
request: it populates the offline copy.

Display the signed URL as soon as available, warm raw content asynchronously
and keep deterministic fallback. Test cancellation, account switching, 401s and
offline-cache completeness.
Draft #318: asks for the signed URL first, warms the offline copy asynchronously and signs out on a content 401.

### R9: Add bounded backoff to Mac SSE reconnects

`SyncCoordinator.runEvents` reconnects after every clean close or transient
failure with a fixed three-second delay. A closing proxy can cause a perpetual
request loop. Use bounded exponential backoff with jitter, reset after a
healthy stream and keep 401/403 terminal. Inject sleep/clock for tests.
Draft #311: adds capped exponential backoff with jitter to both Mac event loops and resets it after a healthy stream.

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
Draft #366: renames the widget Latest, shows newest unread non-Done headlines from effective state and redraws on sign-out or expiry.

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
Draft #319: lets Continue proceed while volume checks run and stops re-offering onboarding after an OPML import.

### R14: Filter Manage feeds

Add a filter for title, URL, folder and failing health while preserving compact
rows and folder organization. This is a small, high-frequency productivity win.
Draft #334: adds a failing-only filter and puts Starred articles in the card pattern; title, URL and folder filtering remain open.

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
Draft #356: adds a shared styled confirm dialog and uses it in Manage feeds and label settings.
Draft #363: extends the styled dialog to account, AI settings, search and the app shell; it builds on #356.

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
Draft #307: rejects only real DTD directives in the prolog, not doctype text inside article CDATA; the wrong-method 405 part remains open.

### R40: Publish typed Mac connection status

The front-page masthead shows "Offline" whenever `AppModel.connectionNote`
is non-nil (`FrontPageView.swift`), but that string also means "Live updates
interrupted; retrying", queued operations expired, and still syncing. In
unread-count mode, `SyncStatusView` appends `unreadCountsError` only when no
other status text exists, so stale badges hide behind "Updated just now".
Publish a typed state (offline, retrying, degraded, ok) plus a counts error,
and give the counts error priority in the sidebar foot. Test both surfaces
with a failing counts request and a transient event-stream close.
Draft #352: publishes a typed connection state so the masthead says Offline only when offline and the sidebar foot shows counts errors first.

### R41: Reserve space under the Mac reader capsule

The blocked-images and offline-copy capsule overlays the bottom of the
article (`Reader.swift`) without inseting the web view's scroll content, so
the last lines can stay hidden behind it with no way to scroll above. Add a
safe-area-aware bottom content inset while the capsule is visible, and test
the deepest visible line with and without the capsule.
Draft #391: moves the reader capsule into a bottom safe-area inset so it no longer covers the last lines.

### R42: Distinguish Mac library loading from empty

`MainWindow` chooses "No Articles" and the shelf empty states from
`rows.isEmpty`, and the Feeds screen shows "No Subscriptions" from
`feeds.isEmpty`, with no loading branch. A cold launch or slow connection
flashes a definitive empty state before requests settle. Track first-load
state per surface, show skeletons or progress, then swap to the empty state.
Test cold launch, offline relaunch and a slow first response.
Draft #387: shows Loading until each window list, Feeds and Activity finish their first load.

### R43: Serialise Mac cadence writes and reconcile cancellation

`AppModel.setCadence` mutates the feed immediately and registers undo;
the named task can be cancelled by sign-out, server change or a competing
`feeds` task without restoring the optimistic value. Rapid edits can leave
the list and undo stack describing a value that was never sent. Serialize
cadence writes (or record pending intent and reconcile on cancel) and make
undo operate on the confirmed value. Reproduce rapid cadence edits and a
cancel between them.
Draft #406: keys cadence writes per feed, restores the previous value on cancel or failure and registers undo on the confirmed value.

### R44: Cancel Mac AI discovery and model checks

Provider discovery and billable model-check requests are untracked Tasks;
`reset()` cancels only load/save. Closing the catalogue, switching provider
or signing out leaves them running. Track those tasks and cancel them in
`reset()` and on disappear, and assert no request continues after dismissal.
Draft #395: tracks discovery and model-check tasks and cancels them on close, edit, reload and sign-out.

### R45: Verify Mac last-window and wake behaviour

Docs promise Earnest stays running for background sync, but no
`NSApplicationDelegate` overrides
`applicationShouldTerminateAfterLastWindowClosed`, and no wake/foreground
observer exists. Verify on a real Mac; if the last window quits the app, keep
it alive until sync stops, and add an explicit observer for wake catch-up.
Draft #398: adds an application delegate that stays running after the last window closes and a wake observer that triggers sync.

### R46: Bound Mac image cache cost and decode size

`MediaStore` uses an `NSCache` with no cost or count limit and retains full
`NSImage`s; feature images can be 1200 px while the front page shows them at
about 200 pt. Downsample to display scale, assign cache cost, and set
count/byte limits. Measure peak memory with a large image-heavy front page.
Draft #392: caps the image cache at 256 images and 64 MB and downsamples stored images to 640 px on the long edge.

## Delightful additions

### R23: Morning paper colophon

At the end of the Front page, optionally show source count, reading time, top
authors and articles opened. Keep it local and private, without streaks or
guilt. Start from the top is more useful than resetting reading state.
Draft #332: adds an end-of-paper colophon with story and source counts and a local hide switch; reading time and top authors are deferred.

### R24: Coverage paths

For multi-source stories, show a small source-diversity path or sequence.
Let readers move through coverage without losing their place. Preserve the
difference between feed count and independent reporting.

### R25: Make quiet refresh feel intentional

The front page already preserves visit order. Show a subtle new-story count
and one Apply action rather than a spinner or intrusive banner. Keep keyboard
and screen-reader access.
Draft #369: shows how many waiting stories are new behind the single Refresh offer; it builds on #364.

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
Draft #401: calls the optional views river lists in Settings and onboarding without changing stored values.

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
Draft #346: skips one undecodable cached entry row and forces the next sync through the normal bootstrap path.

### C4: Sign out on an Android 401 instead of showing stale content

`AppViewModel.openEntry` treats every failure alike and falls back to cached
HTML, so a revoked token silently serves old articles. Extend the bounded
round-trip work in R8 to distinguish unauthorized `ApiException`s and route
them through the existing expiry path.
Draft #318: distinguishes unauthorized content replies from other failures and routes them through sign-out.

### C5: Bound the outbound host limiter

The outbound host-limiter map (`internal/outbound/outbound.go`) never evicts
idle hosts. Evict hosts that are not in use; this is a small, isolated change.
The image-proxy `Referrer-Policy` half of this item merged in #246.
Draft #338: evicts idle host limiters after their spacing deadline while keeping waiters spaced.
Draft #373: canonicalises the limiter host key so spelling variants share one spacing window.

### C6: Correct the stale web-frame paragraph

`docs/web.md` still says the article frame runs no keyboard-forwarding script
and gains no script permissions, contradicting `frameScript`, its hash-admitted
CSP and the recorded decision. Update the paragraph. PR #271 (open) does.

### C7: Hide the notifications release action when it cannot apply

Notifications renders "Release current notifications" unconditionally, even
with no held items and no withheld generation. Disable or hide it until a
release is meaningful, and say what generation it releases.
Draft #310: hides Release current notifications when no held or withheld notification can use it.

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
Draft #319: stops re-offering onboarding after an OPML import.

### C11: Give Mac a real "while you were out" window

The Mac client fixes agent changes to `now - 24h` and stores no per-identity
last-seen time. Align it with the web's last-visit window or make the horizon
visible in the UI.
Draft #407: stores a per-identity last visit on Mac; a visit ends after 30 minutes without the app being active.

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
Draft #328: lets a clean typography draft follow external settings changes while a dirty draft keeps the reader's edits.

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
Draft #309: ignores held-key repeats for discrete actions while movement keys still repeat.

### C21: Expose virtualized row positions

River rows render `role="listitem"` without `aria-posinset` or
`aria-setsize`, so screen-reader users cannot tell where a rendered row sits
in the full result set. Add both from the paged count (known loaded size plus
honest unknown total language), and keep the list label meaningful.
Draft #320: names the list after its view heading, adds aria-posinset and gives aria-setsize only when the loaded list is complete.

### C22: Avoid front-page section id collisions

Section ids and `aria-labelledby` values are built by slugifying the server
section name alone. Two distinct names that sanitize alike produce duplicate
ids. Prefix the index as well as the slug; add a unit test with colliding
names.
Draft #321: prefixes front-page section ids and aria-labelledby values with the section index.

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
Draft #310: makes the Action filter a select of the action names the server writes.

### D4: SendActions refetches integrations for every article

`SendActions` mounts per article and reads `useQuery(['integrations'])` with
`staleTime: 0` (`web/src/integrations/Integrations.tsx`), so every article open
issues a fresh `GET /v1/integrations`. A 30 s `staleTime` removes the request.
Draft #305: sets a 30-second stale time on the integrations query.

### D5: The web front page has no j/k navigation

The Mac client moves through front-page stories with `j` and `k`
(`canBrowse` includes `.frontPage`); the web client supports only Tab and
Enter. A roving selection with `j`/`k`/arrows and Enter to open would match
the native apps and the river. PR #372 moves through stories with `j`, `k`
and `o`; the earlier attempt (#412) was closed in favour of it. Still to do
after that lands: `e`, `s`, `f`, `m` and `v` for the selected story without
opening it (respecting the single-key-shortcut setting and ignoring key
repeat), and the `j`/`k` hint in the reader toolbar on the front page.
Draft #372: adds j, k and o story movement with focus following selection and opens in place while reading.

### D6: The reader toolbar can show a scrollbar track

`.reader-toolbar` sets `scrollbar-width: none` but no `::-webkit-scrollbar`
rule, so Chrome and Safari draw a track over the toolbar on a narrow pane.
Draft #396: hides the reader toolbar scrollbar track in Chromium and WebKit.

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
Draft #368: adds the river tide line at the last visit with an Earlier label.

### D9: Offer a random article from the Kept shelf

At the session end, a "One from your Kept shelf" action opens a random kept
article as a deliberate reread. The web session-end card already has the
entries and the open path; the pick needs one bounded `view=kept` page. Keep it
opt-in and quiet, not a prompt or a notification.
Draft #342: offers one from the Kept shelf at the end of a list when something is kept, using the local copy offline.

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
Draft #382: adds newest-first activity ordering with before_id paging and CLI --newest; the default stays ascending and clients still need to opt in.

### O4: Index the embedding cache lookup

The embedding cache lookup `WHERE model=$1 AND input_hash=$2`
(`internal/store/embed_pipeline.go`) has no index: migrations declare only
the `(entry_id, model)` primary key and the HNSW index, so every pending
entry scans the embeddings table. Add an index on
`(model, input_hash, entry_id)` and check the plan on a large table.
Draft #355: adds migration 0017 with an index on embeddings (model, input_hash, entry_id) and a plan test.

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
Draft #336: makes state:batch set-based while preserving resolution order and adds a parity test.
Draft #377: sweeps retention in bounded set-based passes with a limit and batching.

### O6: Stop buffering whole responses in GReader and rule dry-runs *(rule dry-run unverified)*

Google Reader `stream/contents` accepted 10,000 ids and accumulated every full
body before encoding (`internal/compat/greader/streams.go`); PR #383 (in
flight) streams 200-id batches behind a cheap upfront validation, with
`ContentBodies` loading only one batch of bodies at a time. A rule dry-run
still loads every body of the week into memory (`internal/service/rules.go`);
bound or stream it.
Draft #383: streams gReader stream/items/contents in 200-id batches with upfront validation.
Draft #344: streams rule entries through a callback so one body is resident at a time.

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
Draft #333: re-verifies the entry content version inside the rule apply transaction and re-prepares on mismatch.

### O8: Keep a stored publication date when a feed stops sending dates

When an existing entry's content changes and the feed no longer sends any
date, the update writes a null `published_at` over the stored one, so the
article falls back to `first_seen_at`. PR #251 keeps the first date for
entries dated by `<updated>`; extending that to "no date at all" changes
behavior for every feed and was left out of that PR. Raised by its review.
PR #327 (in flight) now keeps the stored date when a feed drops it; whether a
wholesale date rewrite on unchanged articles should be ignored is F7.
Draft #327: keeps the stored publication date when a feed drops its date, falling back to first_seen_at only for new entries.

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
Draft #347: binds queued reading actions to their account on the calling thread and executes them in call order.
Draft #366: redraws the widget on sign-out and session expiry so private headlines disappear.
Draft #381: marks articles read only after their content loads, including Read in feed and re-tap.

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
Draft #314: adds the source feed icon or letter mark and name to each search result from the existing subscription id.

### O12: Reading-flow shortcuts

- Space at the end of an article opens the next one.
- `n` for the next unread article; `Shift+J`/`Shift+K` for the next or
  previous feed (R19 covers the palette commands).
- A real "mark read" key: `m` only marks unread today.

Check each against the existing shortcut map and the C20 repeat rule.
Draft #388: opens the next article with Space at the end and n for the next unread, with held repeats ignored.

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
Draft #397: adds an OPML drop zone, export help, a site-address subscribe form and a primary Start reading action.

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
Draft #364: sets a weekday dateline, combines Updated and the single Refresh control and drops the redundant excerpt attribution; narrowing the phone masthead remains open.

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
Draft #334: puts Starred articles in the card pattern; the other polish items remain open.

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
Draft #365: adds created_at and caps cached semantic queries per user and model at 256.
- **Ask loads full source text per fused candidate.** `internal/service/ask.go`
  issues one content query per candidate in a loop.
Draft #394: loads Ask source content in batches through the summary content map.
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
Draft #351: rewrites entry state filters as anti-joins so the planner walks the sequence index to the page limit.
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

## Review of 29 December 2026

### Decisions for the owner

- **Address-opened articles are never marked read (B7).** Today: opening an article from a list, the front page, search, a notification or the palette writes a passive read mark, but opening /articles/{id} or /front/articles/{id} by address (reload, bookmark, shared link, Back/Forward) shows the reader and writes nothing; the reader toolbar only offers Mark unread.
  - Choices: A, mark read whenever the reader displays an article; B, mark read only on a fresh navigation and never on reload or Back/Forward; C, never mark from an address but make the toolbar state-aware with Mark read.
  - Costs: A also clears a deliberate unread mark on reload and can mark session-restored tabs; B protects deliberate unread marks and reload but session-restored tabs may still count as fresh navigations; C never writes without a deliberate open or press but articles read through a shared link keep counting as unread. A combination of B and C's state-aware button limits surprise writes while removing the dead end.
- **Done-shelf articles leave the shelf when their text is reclaimed (F3 of the sync notes).** Today: retention protects Kept and Later entries only; an older Done entry can be tombstoned, after which every view including Done hides it while its state row remains, so it never returns to unread and writes to it answer gone.
  - Choices: accept that Done is a reading list whose bodies can expire, or protect shelf=done from retention like Later.
  - Costs: accepting is simpler and reclaims disk, but old Done items disappear and cannot be reopened; protecting Done keeps every Done body until the article is un-done, increasing storage for heavy readers.
- **/metrics is reachable without sign-in.** Today: the main HTTP port serves /metrics without authentication; it exposes fetch counters and no user data, and a tailnet-only deployment limits exposure.
  - Choices: leave it open, require authentication for /metrics, or bind metrics only to loopback or a separate listener.
  - Costs: leaving it is simplest but any peer that can reach the port sees fetch counters; requiring auth breaks unauthenticated scrapers unless they carry credentials; a separate listener needs a proxy or second port and deployment changes.
- **Past editions are stored but unreachable (D12).** Today: editions are stored as JSONB snapshots and no retention sweep prunes them, while the API mounts only POST /v1/editions and GET /v1/editions/latest; service code can read one edition by id but no route exposes it.
  - Choices: add bounded list and detail routes with a history view and a retention policy, or stop retaining old editions and remove stored snapshots.
  - Costs: routes require OpenAPI and web type regeneration plus a retention decision and UI; dropping past editions is smaller but removes history and needs a data cleanup migration.
- **Entries whose publisher changes the guid appear twice (F6 of the feeds report).** Today: identity follows the feed GUID; a one-time GUID change duplicated all 10 articles in the simulated feed (10 became 20), and changing the GUID every fetch produced 50 entries with 40 duplicates after five fetches.
  - Choices: keep the current identity rule, adopt an existing entry when the feed has the same link and title and the old GUID is absent from the current document, or adopt only with an additional content-similarity signal.
  - Costs: keeping the rule duplicates every article on a GUID change; adoption is a small in-place identity update but link plus title can conflate two real articles that reuse the same address and headline; a similarity signal reduces false merges but misses some legitimate changes and needs more work.
- **A re-sent archive rewrites publication dates (F7).** Today: the publisher date wins, so re-sending the whole archive with new dates left 10 entries with no duplicates but rewrote published_at on 10 of 10 unchanged articles; the draft #327 only stops a dropped date from becoming null.
  - Choices: keep the publisher date on every fetch, or keep the stored date when the article content is unchanged and the feed resends the archive.
  - Costs: keeping the publisher date follows genuine corrections but rewrites reading history whenever a feed rebuilds its archive; keeping the stored date preserves history but ignores real date corrections and needs a documented rule and migration-free regression tests.
- **A range mark carries one large event with every result.** Today: marking 50,000 articles with a range produced one state.range event of 21.9 MB raw JSON (473 KB stored) while holding the core lock for 1.41 s; 10,000 members produced 76 KB stored and about 1.5 MB raw, and every client downloads and applies the whole result list.
  - Choices: keep the documented event shape, add a compact range result behind a capability flag while older clients keep receiving results, or bound change-page bytes.
  - Costs: keeping it is simple and vector-compatible but costly at large accounts; a compact event needs a protocol version, new shared vectors and updates in all clients; a byte bound needs server paging and client handling, and may still send large payloads.
- **Bootstrap window does not follow a longer retention setting (F6 of the sync notes).** Today: bootstrap defaults to 90 days for entries and state while a user can set retention_days higher; a fresh client may receive live entries older than 90 days without their state and show them as unread until changes deliver it. This was not reproduced end to end.
  - Choices: document that clients must pass a since covering their retention, clamp the server default to the user's retention_days, or always bootstrap the full retained window.
  - Costs: documentation only is cheapest but leaves a sharp edge for long retention; clamping adds bootstrap size only for accounts that chose long retention; a full bootstrap is simplest but grows initial transfer for everyone.
- **Saved searches do not follow the documented revision and tombstone contract.** Today: docs/schema.md describes saved_searches with a revision and tombstone, but the migration gives it rev defaulting to 0 and deleted_at, the service inserts without a revision, rename updates only the name and delete is a hard DELETE; the same docs list 40 tables while a fresh schema has 52.
  - Choices: bring saved-search mutations into the common op_id, revision and tombstone contract, or correct the docs to the actual behaviour and add contract tests for the promises that remain.
  - Costs: joining the common contract adds revisions and change events and may need client sync handling; correcting docs is small but leaves saved searches outside replay and leaves the documented promise tests unwritten.
- **Read stories stay on the front page all day (G7).** Today: the front-page selection ignores reading state by recorded decision, so after the eight single-source stories are read the page keeps showing them with a green Read until something new is published; the rest of the day is only in All articles.
  - Choices: keep the rule, move read stories below unread ones within the same selection, or exclude read stories from the front page.
  - Costs: keeping it honours the selection rule but makes the paper stale after the first read; ordering unread first keeps the same stories and respects selection but changes layout; excluding read stories gives a fresher page but changes the product contract and can leave an empty paper.

- **The article covers the list in narrower windows (#414).** Today: from 760 px on, the list and the article always share the window, and at 1024 px the article column is 592 px wide before margins. #414 gives the article the whole workspace while reading when its column would be narrower than 600 px; with default panes that is the case from 760 to 1031 px and from 1100 to 1279 px. Back returns to the same row and scroll position.
  - Choices: take the draft, choose a lower limit, or keep both panes at every width from 760 px.
  - Costs: the draft gives long articles a comfortable measure, but the list is out of sight while reading, for example on a tablet in landscape; a lower limit affects fewer windows and leaves narrow columns in the rest; keeping both panes changes nothing.
- **Attachments play inside the reader (#415).** Today: podcast audio, video and files that a feed attaches are stored but never shown. #415 shows them under the article header with players that load nothing until pressed, and adds the optional field `enclosures` to the API.
  - Choices: take the draft, show only links without players, or keep attachments hidden.
  - Costs: pressing play contacts the publisher's server directly, unlike pictures, which go through the proxy; links do the same in a new tab; hiding them keeps the reader fully private but leaves podcast feeds without their episodes.

### Drafts of this review

These drafts came into `main` together, through the branch
`review/all-drafts-2026-12`. The text below describes them as they were during
the review.

| Number | What a reader or operator notices | Needs first |
| --- | --- | --- |
| #304 | Large accounts keep much less memory and sync faster: bootstrap stops storing raw entry copies that nothing reads. |  |
| #305 | Opening articles no longer refetches integrations settings each time. |  |
| #306 | Reading actions stay responsive beside a large offline outbox by indexing pending writes. |  |
| #307 | Feeds that put a full HTML page inside CDATA no longer fail on a doctype inside the article text; UTF-16 feeds with a real DTD, which passed the check before, are refused. |  |
| #309 | Holding a reading key no longer toggles shelves, Keep or Mark unread repeatedly; j and k still repeat. |  |
| #310 | Activity gains a real Action select, history paging is capped and the empty Notifications screen hides Release. |  |
| #311 | Mac event-stream reconnects back off with jitter instead of retrying every few seconds forever. |  |
| #312 | Agent-facing REST, MCP and CLI errors name the missing scope or next step instead of leaking wrappers. |  |
| #313 | Feed dates using common named zones such as CET or JST parse the same on every host. |  |
| #314 | Search results show their source feed icon or letter mark and name. |  |
| #316 | An oversized backup retention value can no longer delete every backup dump. |  |
| #318 | Android asks for the signed content URL first, warms the offline copy in the background and signs out on a 401. |  |
| #319 | Onboarding Continue is not blocked by volume checks, and onboarding is not offered again after an import. |  |
| #320 | The virtualized article list has a name and row positions for screen readers. |  |
| #321 | Front-page section ids and labels no longer collide when two section names slug alike. |  |
| #322 | A follower tab reloads once after a burst of changes instead of reloading on every leader write. |  |
| #324 | Restore rotates the restored Compose database and stops the backup writer while restoring. |  |
| #326 | Device login rows and names are bounded, expired codes are pruned and polling is rate-limited. |  |
| #327 | An edited feed that drops its date keeps the stored publication date. |  |
| #328 | The reader typography popover follows settings changed elsewhere while clean and keeps local edits while dirty. |  |
| #329 | Retrying a revert with a new operation id replays the completed revert instead of failing. |  |
| #330 | Front-page stories no longer paint a card shadow on hover. |  |
| #331 | Operator docs describe real pipeline pacing, a valid notify example, Mac CI jobs and endpoint copy. |  |
| #332 | The front page ends with a quiet colophon counting stories and sources, with a local hide switch. |  |
| #333 | A rule action rechecks the entry content version and cannot apply a verdict to changed content. |  |
| #334 | Manage feeds gains a failing-only filter and Starred articles use the card pattern. |  |
| #335 | The CLI gains position for its own reading place, fixes unkeep dispatch and prints no activity for an empty log. |  |
| #336 | A large state:batch write holds the global lock for a fraction of the time with identical results. |  |
| #338 | Idle outbound host limiters are evicted, so the host map stops growing for the process lifetime. |  |
| #339 | Generation rotation also clears front, entry and content queries and closes a front-page reader. |  |
| #342 | The end of a list offers one quiet article from the Kept shelf when something is kept. |  |
| #343 | Autodiscovery recognizes XHTML pages served as text/xml and two bounded candidates below the page path. |  |
| #344 | Rule jobs and dry runs stream entries instead of loading every matching body into memory. |  |
| #345 | The reader reuses the signed content URL for 30 minutes per account and hides the dead offline error banner. |  |
| #346 | One undecodable cached Mac entry row is skipped instead of wiping the whole offline cache. |  |
| #347 | Android reading actions capture their account on the calling thread and run in call order. |  |
| #349 | Content-origin article and notice pages can be framed only by the app origin. |  |
| #350 | A change page that repeats a new revision is rejected atomically instead of applying it twice. |  |
| #351 | River page queries use state anti-joins so a 200k-entry account walks the sequence index to the limit. |  |
| #352 | The Mac masthead says Offline only when offline, and the sidebar foot shows counts errors first. |  |
| #353 | JSON Feed documents with a bare version "1" are accepted instead of rejected. |  |
| #354 | A text-only front-page lead hugs its content instead of leaving a tall empty box. |  |
| #355 | Embedding cache lookups use a new (model, input_hash, entry_id) index instead of scanning the table. |  |
| #356 | Feeds and label confirmations use a styled dialog with Escape and focus return instead of browser confirms. |  |
| #357 | The agent skill describes the working MCP search tool instead of calling it unavailable. |  |
| #358 | Feed health stores one plain-language sentence per error class for every client. |  |
| #359 | The focusable sidebar resize separator sits inside the navigation landmark. |  |
| #361 | A shared sync vector pins two devices offline for a week with skew, replay and Done clearing. |  |
| #362 | Printing the front page prints the paper instead of a blank sheet. |  |
| #363 | Account, AI settings, search and app-shell confirmations also use the styled dialog; it builds on #356. | #356 |
| #364 | The masthead gets a weekday dateline, one Updated/Refresh control and no repeated excerpt attribution. |  |
| #365 | Cached semantic query vectors gain created_at and are capped per user and model; adds migration 0018. |  |
| #366 | The Android widget is called Latest, shows newest unread non-Done headlines and clears them on sign-out. |  |
| #367 | Empty, waiting, offline and error copy is plainer, with storage details kept out of reader messages. |  |
| #368 | The river shows one quiet Earlier rule between articles that arrived before and after the last visit. |  |
| #369 | The refresh offer says how many waiting stories are new; it builds on #364. | #364 |
| #370 | Tombstoned or gone entries discard cached state and late acknowledgements cannot recreate it. |  |
| #371 | Atom or media feeds with only media:description show that text as the article body. |  |
| #372 | The web front page moves through stories with j, k and o and opens in place while reading. |  |
| #373 | Outbound limiter host keys fold final dots, IPv6 spellings and IDNA variants into one spacing window. |  |
| #374 | A migration folder with two files sharing a number fails at startup with a dedicated regression test. |  |
| #375 | Feed dates with non-English weekday names such as Fr or Mo parse instead of becoming nil. |  |
| #377 | Retention sweeps entries in bounded set-based passes instead of one long core-locked transaction. |  |
| #378 | A concurrent mutation test and documented lock order pin gapless sequences and change logs under load. |  |
| #379 | One-line front-page headline links get a 24px target, rising to 44px on touch. |  |
| #380 | A tab whose session ended returns to sign-in once, keeping offline copies and the intended address. |  |
| #381 | Android marks articles read only after their content loads, including Read in feed and re-tap. |  |
| #382 | The activity API gains newest-first ordering and before_id paging, with CLI --newest; default stays ascending. |  |
| #383 | gReader stream/items/contents streams 200-id batches and rejects bad ids before writing a body. |  |
| #384 | A public IPv6 network counts as one client in sign-in, device and polling limits, while private IPv6 stays per address. |  |
| #385 | earnest help, --help and -h print the command help and exit zero instead of an error. |  |
| #386 | Embedding failures no longer block later articles, and articles wait through a provider outage instead of giving up. |  |
| #387 | Mac lists, Feeds and Activity show Loading until their first answer instead of an empty state. |  |
| #388 | Space at an article's end opens the next article and n opens the next unread; held repeats are ignored. |  |
| #389 | A seeded three-device week-of-life sync scenario test covers offline stretches, lost acks and rotation. |  |
| #390 | CLI docs name the three mutations that do not replay on retry and say what each retry does. |  |
| #391 | The Mac reader capsule reserves bottom space instead of covering the last lines of an article. |  |
| #392 | The Mac image cache is capped at 256 images and 64 MB and downsamples images to 640 px. |  |
| #393 | Unknown EARNEST_ configuration names warn at startup without logging values. |  |
| #394 | Ask loads source content for candidates in batches instead of one query per candidate. |  |
| #395 | Mac model discovery and model-check tasks are cancelled when the sheet closes or the session resets. |  |
| #396 | The reader toolbar hides its scrollbar track in Chromium and WebKit. |  |
| #397 | Onboarding step one becomes a drop zone with export help, a site-address form and a clearer primary action. |  |
| #398 | The Mac app stays running after its last window closes and schedules sync after wake. |  |
| #399 | Two web tests stop racing real time while keeping their checked windows. |  |
| #400 | A front page with no feeds offers import and subscribe instead of blaming the time window. |  |
| #401 | Settings and onboarding call the optional views river lists without changing stored values. |  |
| #402 | Coverage links, Manage feeds links, checkbox labels and empty-state links reach a 24px target. |  |
| #403 | Hostile sanitizer seeds and tree invariants run as fuzz seeds and normal tests. |  |
| #404 | Credential validation matches dial-time policy, denied probes report policy and expired sessions are pruned. |  |
| #405 | The reader remembers the place per article across close, reload and reflow using text anchors. |  |
| #406 | Mac cadence writes are serialized per feed, roll back on cancel and keep undo on the confirmed value. |  |
| #407 | Mac records a per-identity last visit for agent changes; a visit ends after 30 minutes without app activity. |  |
| #408 | Mac article lists fetch bounded pages and append with Load Older or Load More instead of loading every entry; All articles starts with 200. |  |
| #409 | Article sanitizing keeps ruby annotations, in-page footnote links and narrow nested lists. |  |
| #411 | Generated tests require and verify an explicit rights decision for every REST route and MCP tool. |  |
| #413 | Lists with thousands of loaded rows keep scrolling smoothly while a key is held: frames over 50 ms fell from 119 to 2 with 2,000 rows and a CPU slowed four times. A late search result no longer opens over a page the reader moved to. |  |
| #414 | Below a 600 px article column the article uses the whole workspace while reading, and Back restores the list. | Owner decision |
| #415 | Audio, video and files attached by a feed appear under the article header; the API gains an optional `enclosures` field. | Owner decision |
| #417 | The push timeout test no longer depends on how fast the machine is. |  |

Closed drafts:

- #308: contained in #345, which also keeps the account in the cache key.
- #315: stricter JSON Feed envelope parsing would refuse feeds that work today, such as outputs with comments appended after the object.
- #317: contained in #355, which adds the same index with entry_id and moves the lookup test.
- #323: stricter JSON Feed version matching would refuse feeds that work today, such as a version address with a trailing slash or a later 1.x.
- #325: the same repair as #328, which routes reset and save through one check.
- #337: the same repair as #320, which names the list by its visible heading and leaves the set size out while more pages can load.
- #340: the same repair as #309.
- #341: replaced by #338; its wait was computed before the gate, so waiters could lose the per-host spacing.
- #348: contained in #377, which also makes discovery faster and keeps the chunk test.
- #360: the same repair as #380, which only treats Earnest's own 401 as session end and keeps offline copies.
- #376: contained in #345, which hides the stale offline error banner with its own test.
- #410: superseded by #411, the same tests cut from main.
- #412: the same movement as #372, which also works while an article is open; acting on the selected story without opening it is still to do (see D5).
- #416: contained in #413, which registers the same single key listener.

### How the drafts fit together

All 100 open drafts were merged into one local tree on `d8cc92ad`. There pass: all Go tests against Postgres 18, `gofmt` and `go vet`; type check, lint, 1,055 web tests, the web build and the check of the generated API types; the 18 script tests; the 165 tests of EarnestKit; the Android unit tests of core and app (628 in the app). The Mac app's own tests ran only on GitHub, draft by draft. Six drafts had tests that failed only beside other drafts (#339, #373, #380, #399, #403, #411); those tests are repaired in the drafts.

- **Order.** Server first, then web, Mac, Android and documents. #355 (migration 0017) before #365 (migration 0018), or renumber #355 above 0018: a database that has applied 0018 refuses 0017. #364 before #369. #356 is contained in #363. The security drafts merge cleanly in the order #404, #373, #326, #349, #384, #403, #411.
- **#408 with #387 (git says nothing).** The merge leaves #408's list with the Load More footer unused. It belongs into both branches of `MainWindow.swift` that show a filled list.
- **#352 with #387 and #311** (`AppModel.swift`). `endSession` keeps `feedsLoaded = false` and `activityLoaded = false` and calls `setConnectionNote(nil)`; a plain `connectionNote = nil` leaves the old status standing. The reconnect of the event stream keeps `setConnectionNote(..., .retrying)` and #311's growing pause.
- **#407 with #352, #398 and #406.** The observers for waking and for activation both stay, and so do both hooks of the test server.
- **#318, #347, #366 and #381** (`AppViewModel.kt`). The constructor keeps both new parameters, `actionDispatcher` and `widgetRefresh`.
- **#332, #364, #367, #369, #372 and #400** (`FrontPage.tsx`). The page takes `font`, `shortcuts` and `reading`. #369's number of new stories stands in the line beside #364's single Refresh button. The empty page of #400 takes the wording of #367.
- **#345, #388, #405 and #409** (article frame). A frame message carries `repeat`, `shift`, `anchor` and `restored`. The click handler for footnotes, the rule for Space at the end and the reading place all stay.
- **#309 with #413** (`River.tsx`). The guard against held keys goes into the function that the single key listener calls.
- **#326 with #404** (`cmd/earnest/serve.go`). `pruneRetention` deletes expired device codes and expired sessions.
- **Tests.** Most other conflicts are tests that two drafts add at the same place; keep both.

### New findings

#### Reading

##### N1: List end requires the More articles button on touch
Where: web/src/River.tsx, River render and list pagination.
What happens: River loads older pages only from the More articles button or from j/ArrowDown on the last row. A touch reader at the end of a long list has to scroll back to a button after every page.
How it was seen: Live phone session at 390x844 and code reading of the pagination path.
Proposal: Observe the More articles row with an intersection observer and load the next page when it comes into view; keep the button as a retry after a failed page.
Size: S

##### N2: No visible next or previous article control
Where: web/src/ArticleReader.tsx, Reader toolbar; web/src/App.tsx, keyboard article movement.
What happens: j and k move between articles only by keyboard. The toolbar has no next or previous control and the web reader has no swipe, so a phone reader goes back to the list for every article.
How it was seen: Live phone and narrow-window session; toolbar inspection.
Proposal: Add Previous and Next controls at the end of the article and in the toolbar where key hints are hidden, acting like k and j.
Size: M

##### N3: Touch toolbar hides the words for reading actions (extends R4)
Where: web/src/style.css, .tool .label rule; web/src/ArticleReader.tsx, Reader toolbar.
What happens: On touch widths the Done, Later, Keep and Mark unread buttons become icons without visible labels. Their names remain in titles and the accessibility tree, but the icons alone are not self-explanatory.
How it was seen: Live phone session at 390x844 and CSS inspection.
Proposal: Keep a small word under each of the four reading actions on coarse pointers or use text buttons there.
Size: S

##### N4: Palette lists every feed before article actions
Where: web/src/App.tsx, commands array.
What happens: The command palette emits every feed, folder, label and saved search before Mark Done, Later, Keep and Mark unread. With hundreds of feeds the article actions sink below hundreds of rows.
How it was seen: Code reading with the 300-feed account shape used by the review.
Proposal: Put Article and Go to commands first, then feeds, folders and labels, or cap feed matches to what matches the query.
Size: S

##### N5: Summary and related-article actions use generic buttons
Where: web/src/pipeline/Pipeline.tsx, Summary; web/src/search/Search.tsx, MoreLikeThis.
What happens: With a model enabled, the Summary toggle, its passage buttons and More like this render as generic bordered buttons inside the reader rather than the reader's quiet tool or link styling.
How it was seen: Code reading and live session with a configured model.
Proposal: Use the shared quiet or secondary button classes and keep passage actions visually distinct from primary actions.
Size: S

##### N6: Remember me is unchecked on every sign-in
Where: web/src/Login.tsx, Login form.
What happens: The Remember me checkbox is never initialised from a stored choice, so a reader who wants a longer session must tick it after every expiry.
How it was seen: Code reading and live sign-in form.
Proposal: Store the choice in localStorage per browser and pre-tick it on the next sign-in, keeping a sentence that it should stay off on shared computers.
Size: S

##### N7: Tools fall below the feed list with many feeds
Where: web/src/Sidebar.tsx, Sidebar sidebar-body and Tools group.
What happens: Rules, Activity and Notifications follow every feed in the scrollable sidebar body. With a dozen or more feeds those tools need a scroll, and Manage feeds and Settings stay pinned in the foot.
How it was seen: Live session with twelve feeds and code reading.
Proposal: Move Rules, Activity and Notifications into the sidebar foot, or let only the feed tree scroll.
Size: S

##### N8: Agent changes poll every 30 seconds even with no agents
Where: web/src/agents/Surfaces.tsx, SessionChanges.
What happens: SessionChanges sets a 30-second refetch interval unconditionally. It appears at the end of the river and on the front page, so the front page adds another 30-second poll beside its own front-page refresh even when the account has no agents.
How it was seen: Code reading and live network observation.
Proposal: Poll only while the account has agents or after a brief has been shown.
Size: S

##### N9: Per-feed mute exists in the model but cannot be changed
Where: internal/service/subscriptions.go, UpdateSubscriptionOptions and UpdateSubscription; web/src/FeedSettings.tsx, SubscriptionRow.
What happens: Subscription.Muted is carried by the API and honours filtering in the river and front page, but no service path or UI control sets it. Changing cadence to This week is the only way to quiet a loud feed, and the front page ignores cadence.
How it was seen: Code reading of the subscription schema, service patch and UI.
Proposal: Add muted to the subscription patch contract with a Mute/Unmute control in the feed menu, and tests for river and front-page filtering.
Size: M

##### N10: Long articles lose their reading place on close, reload and typography change
Where: web/src/ArticleReader.tsx, Reader and ArticleFrame; web/src/ArticleFrame.tsx, frame messages.
What happens: Closing and reopening, reloading, moving with j and k, or changing typography resets the article to the top. In a measured 12,762-word article a 16,847 px place returned to 0 after close, reload and another article; changing measure from 66 to 72 reset 32,915 px to 0.
How it was seen: Live measurements on the running app with an invented long article at 1440x900 and 390x844.
Proposal: Draft #405 stores a per-account article place and a text anchor, restores it after the frame reports its height and keeps the words anchored across reflow.
Size: M

##### N11: ReadingProgress rebuilds its ResizeObserver on every mutation
Where: web/src/ArticleReader.tsx, ReadingProgress.
What happens: A subtree MutationObserver calls a function that disconnects the ResizeObserver and creates a new one over the scroller and all direct children on every DOM mutation. Direct children already resize when nested content grows, so the work looks avoidable.
How it was seen: Code reading of ReadingProgress.
Proposal: Observe the needed nodes once or debounce the rebuild, and measure scroll and reading progress while images and summaries settle before changing it.
Size: S

##### N12: Activity heading hierarchy and filter label collide
Where: web/src/agents/Surfaces.tsx, ActivityScreen.
What happens: The Agents section is an h3 followed immediately by a filter labelled Agent, so the heading and field name read as the same thing and the page skips a level.
How it was seen: Code reading and live Activity screen audit.
Proposal: Give the page a consistent heading hierarchy and name the filter Agent filter or similar.
Size: S

##### N13: Bare host names are refused by both add-feed forms
Where: web/src/feeds.ts, normalizeFeedURLInput; web/src/Onboarding.tsx and web/src/FeedSettings.tsx callers.
What happens: The shared validator requires a complete http or https URL. Typing example.com fails with a request for the full URL, and a test pins that refusal.
How it was seen: Live form test and code reading.
Proposal: When the input has no scheme, try https:// plus the input before rejecting, in the shared helper, with tests for bare hosts and invalid input.
Size: S

##### N14: River lists on narrow screens have no level-one heading and an empty top bar
Where: web/src/App.tsx, topbarTitle and topbar render.
What happens: A river that is not reading renders an empty topbar spacer and the visible view name stays in an h2, while compact reading hides the top bar. At 390px and at 1024px the top bar can be visually empty and the page has no h1.
How it was seen: Accessibility audit at 390x844 and 1024x768 and code reading.
Proposal: Show the view title in the top bar on narrow layouts or add a visible or screen-reader h1 naming the current list.
Size: S

##### N15: Repeated controls have names without their item context
Where: web/src/FeedSettings.tsx, FolderSection, MuteSection, SubscriptionRow; web/src/agents/Surfaces.tsx, ActivityRows; web/src/llm/LLMSettings.tsx, provider, model and task controls.
What happens: Rename, Delete, Remove, Site, Refresh now, Unsubscribe, Revert, Cancel, Edit and Browse models repeat with generic accessible names. Adjacent text names the row but is not part of the button name, so a screen-reader user cannot tell which item a control acts on.
How it was seen: Second accessibility audit pass over the accessibility tree; names exist but lack context.
Proposal: Include the item name in each repeated control's accessible name, for example Delete folder X, and update exact-name test queries with the labels.
Size: M

##### N16: Several pointer targets are below 24px
Where: web/src/front-layout.css, .front-headline a; web/src/style.css, coverage links, feed links, wrapped checkbox labels and empty-state links.
What happens: A one-line front-page headline link was 20px tall and several links and wrapped labels in Manage feeds, coverage lists and empty states were 16 to 23px high. The sidebar resize handle is 8px wide and was left unchanged because widening it would overlap adjacent pane rows.
How it was seen: Chromium measurements at 390x844 before and after the tap-target drafts.
Proposal: Give one-line headlines a 24px minimum and 44px on coarse pointers, extend #402's targets to the remaining links and labels, and keep the resize handle keyboard-accessible.
Size: S

##### N17: Empty, waiting and error lines use machine phrasing
Where: web/src/copy.ts, web/src/syncBridge.ts, web/src/feeds.ts, web/src/App.tsx, web/src/FrontPage.tsx and other reader text.
What happens: Several reader-facing lines say action(s), expose operation ids or storage terms, use Something went wrong, or say an operator where the reader runs their own server. Some technical sync messages reach a reader directly while useful unknown feed error classes must stay visible.
How it was seen: Voice inventory over web/src strings and live error paths.
Proposal: Draft #367 replaces the affected lines with plain reader copy, keeps unknown error classes in brackets and keeps storage details in logs while showing a readable sentence.
Size: S

##### N18: Web content URL endpoint returns no expiry
Where: internal/web/content.go, Content.URLHandler.
What happens: The web content URL response contains only the url, while the native content-url route also returns expires_at. The reader draft therefore caches for a fixed 30 minutes instead of the real ticket lifetime.
How it was seen: Code reading of URLHandler and the reader content query.
Proposal: Return expires_at from the same signer ticket in URLHandler, add a handler test and use it to bound the reader cache.
Size: S

##### N19: Generation rotation leaves other query caches on old data (extends C17)
Where: web/src/App.tsx, refreshResources generation reset and query callers.
What happens: Resetting front, entry and content still leaves other query keys holding pre-rotation data until their next refetch; unread counts can stay old for up to 30 seconds, and screens such as activity, notifications, search, similar articles, latest edition, integrations, tokens, webhooks, devices and agents render old rows first.
How it was seen: A test rendered the signed-in app, seeded 23 query keys, rotated the generation and listed keys that still held the old object.
Proposal: Clear the query cache while the session shows Refreshing reading copies, as sign-out does, instead of naming keys, or include every generation-scoped key in the reset.
Size: S

##### N63: Queueing thousands of writes offline becomes slow after #306
Where: web/src/sync/store.ts, the index of pending writes.
What happens: #306 makes reading state fast beside a large outbox, but every queued write rebuilds the whole index, so queueing grows with the square of its length.
How it was seen: Micro-benchmark with fake-indexeddb: 20,000 writes queued one by one took 3.6 s before and 33.8 s after. A few hundred, as in a day offline, show no difference.
Proposal: Add the new write to the index in place and rebuild it only when writes are acknowledged or merged, with the random model comparison of #306 as the test.
Size: S

#### Front page

##### N20: Printing the front page produces a blank sheet
Where: web/src/style.css, print media block; web/src/App.tsx, front route.
What happens: The print block hides .list-pane, but the front page lives inside that pane and front-layout.css hides the reader pane when no article is open. Print emulation leaves only the skip link and a blank page.
How it was seen: Print emulation on /front at 1440x900, and later ten PDFs in light, dark, black and e-ink themes on A4 and Letter.
Proposal: Draft #362 shows the list pane for a front page with no open article, prints one story column and hides interactive chrome, with stories and section headings kept together.
Size: S

##### N21: Front-page story hover paints a card shadow
Where: web/src/style.css, .front-story:hover rule; web/src/front-layout.css imported later.
What happens: The old card hover rule still sets a border, shadow and translate on stories that front-layout.css has made borderless and transparent, so hovering floats a shadow box around a newspaper column.
How it was seen: Real-mouse hover in headless Chromium with computed box-shadow and translate.
Proposal: Draft #330 removes the dead hover rule; the headline underline already gives hover feedback.
Size: S

##### N22: A text-only lead story leaves a measured hole in the grid
Where: web/src/front-layout.css, .front-story.lead.
What happens: At the wide breakpoint the lead spans two rows regardless of content. With a text-only lead at 1440x900 the measured box was 600px tall, content ended at 249px and the next row began at 969px, leaving a 351px blank area.
How it was seen: Geometry probes at 1440 and 2560 with and without a lead picture.
Proposal: Draft #354 spans two rows only when the lead has a picture and aligns boxes to the start; a future pictures setting must omit the image element rather than hide it.
Size: S

##### N23: Two stylesheets compete for the front page
Where: web/src/style.css and web/src/front-layout.css, .front, .front-masthead, .front-stories, .front-story and .front-image rules.
What happens: Both files style the front page with different breakpoints and visual models. front-layout.css wins ties because it is imported later, while dead declarations in style.css still apply where it is silent, including the hover shadow and breakpoints that differ from the written media queries.
How it was seen: Computed-style probes at five widths and cascade reading.
Proposal: Consolidate the front-page rules into one stylesheet while keeping the style.test.ts invariants, and compare computed styles at 390, 768, 1024, 1440 and 2560 in four themes and print.
Size: M

##### N24: A zero-subscription account sees a misleading empty paper
Where: web/src/FrontPage.tsx, FrontPage empty state; subscription query in App.tsx.
What happens: With no subscriptions the front page says No stories in this window and blames the past 24 hours, rather than explaining that there are no feeds and offering import or subscribe.
How it was seen: Live front page with an account whose feeds were all removed.
Proposal: Draft #400 checks the loaded subscription list and shows No feeds, no news with links to import OPML and subscribe by address.
Size: S

##### N25: Lead picture pushes the lead headline below the first screen
Where: web/src/FrontPage.tsx, FrontImage before the story body; web/src/front-layout.css, lead image aspect ratio.
What happens: The masthead and a two-column 16:10 lead picture put the lead headline near y=840 at 1440x900, and no headline is visible on opening at 1024x768 or 390x844. A text-only lead still occupied two rows before draft #354. Draft #354 fixes the empty box but does not change picture order or size.
How it was seen: Live geometry at 1440x900, 1024x768 and 390x844 with and without a lead picture.
Proposal: Put the headline and byline before the lead picture, or place the picture beside the text from the wide breakpoint, and let a lead without a picture take one row.
Size: M

##### N26: Section headings and story headlines share the h3 level
Where: web/src/FrontPage.tsx, section headings and story headline elements.
What happens: Both section names and individual story headlines render as h3. A screen-reader heading list has no level between the page title and a story, and cannot distinguish a section from an article.
How it was seen: Headings audit of the rendered front page.
Proposal: Use one h2 per section with h3 story headlines, or keep sections as labelled regions without a heading level.
Size: S

##### N27: Front-page excerpt lines exceed 75 characters at wide widths
Where: web/src/front-layout.css, .front-claim and .front-excerpt max-width: 65ch.
What happens: With a 52-story synthetic page the checker found two excerpt lines of 83 and 86 characters at widths of 768px and above. The 65ch limit in the serif face allows more characters than the target measure.
How it was seen: Stress script with 52 invented stories at 390, 768, 1024, 1440 and 2560 widths.
Proposal: Reduce the excerpt measure or derive it from the active font so lines stay at or below about 75 characters, then re-measure live at the five widths.
Size: S

#### Mac

No new findings beyond the drafts above.

#### Android

##### N28: API-backed Android actions still resolve the account inside IO
Where: clients/android/app/src/main/java/ch/lkmc/earnest/AppViewModel.kt, subscribe, unsubscribe, setCadence and revert.
What happens: The local queue path now captures its account on the calling thread, but these API-backed actions still call activeAccount inside a Dispatchers.IO coroutine. A delayed request after sign-out could go to the next account, though it is a network call rather than local engine corruption.
How it was seen: Code reading of AppViewModel after the queue fix.
Proposal: Capture account and session on the calling thread and run the request for that captured account, with dispatcher-injected tests like the queue regression.
Size: M

#### Server

##### N29: River page queries scan millions of rows on large accounts
Where: internal/service/entries.go, entryPageQuery.
What happens: On a synthetic account with 200,000 entries and 300 feeds, a default river page of 50 rows took 808ms to 5.36s warm. The LEFT JOIN and COALESCE state filter made the planner estimate one row and hash-join all entries. Forward paging was 23 to 42ms.
How it was seen: Measured through the real service on Postgres 18 with 200,000 entries and 688MB of data; plan analysis with EXPLAIN ANALYZE.
Proposal: Draft #351 rewrites state conditions as EXISTS and NOT EXISTS anti-joins so the planner walks the sequence index and stops at the limit, measured at 8 to 20ms.
Size: M

##### N30: Duplicate sync page revisions are applied twice
Where: internal/syncmodel/client.go, ApplyPage; web/src/sync/client.ts, applyPage.
What happens: Page validation skips a revision already seen as a replay, but for two copies of the same new revision expected advances only once and the second copy is skipped in validation while both are applied because the cursor advances only at the end.
How it was seen: Atomicity regression test failed before the fix; code reading.
Proposal: Draft #350 rejects a change page that repeats a new revision before applying anything, while still accepting a genuinely replayed page.
Size: S

##### N31: Deleted entries keep or recreate cached state
Where: internal/syncmodel/client.go, MergeEntry and Acknowledge; web/src/sync client deletion path.
What happens: A tombstoned or gone entry can leave cached state rows behind, and a late non-Gone acknowledgement can recreate state for a deleted or unknown entry. Ranges already clear gone state for every principal, while single acknowledgements and page merges differ.
How it was seen: New sync model tests failed before the fix; code reading.
Proposal: Draft #370 discards state for all principals when an entry is tombstoned or gone and rejects state acknowledgements for deleted or unknown entries unless the result is gone.
Size: S

##### N32: Served agent guide still says search and reader CLI are unavailable
Where: internal/mcp/llms.go, llmsText.
What happens: GET /llms.txt says MCP search reports unavailable pending a service-layer operation and that no reader CLI exists, while MCP search returns hits and the CLI reader commands work.
How it was seen: Live GET /llms.txt compared with live MCP search and CLI commands.
Proposal: Update the guide and add a test that its claims match the served tools and CLI help.
Size: S

##### N33: Saved-searches CLI accepts zero while its error names 1 to 200
Where: internal/cli/saved_searches.go, add command.
What happens: The command accepts --limit 0 because validation checks below zero, while its usage error says the range is 1 to 200.
How it was seen: Code reading and CLI validation check.
Proposal: Either reject zero with the stated message or change the documented range and error text to match search's actual limit.
Size: S

##### N34: Outbound host spacing serializes article pictures behind feeds
Where: internal/outbound/outbound.go, Client.acquire and Config.Spacing.
What happens: One host limiter allows one request every two seconds for every purpose on a host, including images, favicons, feeds and extraction. First view of one 2.7 KB local image took 4.2 to 5.9 seconds, while a second view took 0.3 to 0.5ms; eight pictures from one host would fill in over about 16 seconds.
How it was seen: Live image proxy timings and code reading of acquire.
Proposal: Give image and favicon purposes their own per-host lane of four requests 250ms apart while feeds and other purposes keep the polite lane; keep dial-time checks and add a fake-clock test that an image does not wait behind a feed.
Size: M

#### Feeds

##### N35: Article content drops ruby text, breaks footnote links and overflows narrow nested lists
Where: internal/sanitize/sanitize.go, sanitizeOnce and sanitizeAttrs; internal/web content template.
What happens: Sanitizing 26 invented publisher articles unwrapped ruby, rt and rp so readings ran inline, dropped target ids and treated href=#fn2 as an external publisher link with target=_blank, and default list indentation made the deepest nested list overflow a 195px viewport by 77px at 200% text. MathML, audio, video and iframes are also dropped with their content by the security allowlist.
How it was seen: 26 invented publisher articles parsed, sanitized and rendered at 1440x900 and 390x844; 200% text measurement.
Proposal: Draft #409 allows ruby, rt and rp, keeps bounded safe in-page anchor targets and fragments, and tightens nested list padding; keep active elements disallowed.
Size: M

#### AI features

##### N36: One embedding failure blocks later articles and provider outages make articles give up
Where: internal/service/embed_pipeline.go, RunPipeline; internal/service/classifier_retry.go, deferPipelineEntry; internal/store/embed_pipeline.go, EmbedPending.
What happens: An embedding error returned from RunPipeline before later entries in the batch were processed, so one bad article blocked every later embedding and classification and was retried on every pass. Classification also counted every provider error toward its limit of three, so a provider down for a few minutes left all articles of that time deferred until content changed.
How it was seen: Fake provider matrix covering 13 behaviours across summaries, classification, embeddings, rules, watches, editions and Ask; regression test failed before the fix.
Proposal: Draft #386 defers embedding failures per entry with the shared backoff, continues the batch, and retries network, rate-limit and server faults at growing delays so articles wait through an outage; only faults of the article count toward the cap.
Size: M

##### N37: Provider Retry-After is ignored and editions stop after three automatic attempts
Where: internal/llm client requests and internal/service/edition_jobs.go, edition retry scheduling.
What happens: The bad-provider matrix found Retry-After has no effect on retry timing, and editions attempt at most three times automatically, so a provider that recovers on the fourth consecutive call is never reached and the edition ends failed while keeping the original list.
How it was seen: 91-pair fake provider matrix with 429 with and without Retry-After and 500 three times before recovery.
Proposal: Use Retry-After when present for the retry delay, and allow more recovery attempts for transient edition failures while keeping the per-article cap and preserving the original list.
Size: S

##### N38: A failed watch confirmation is stored uncertain and never retried
Where: internal/store/embed_pipeline.go, WatchCheckReserve; internal/service/watch.go, watch check handling.
What happens: A provider error or timeout during watch confirmation stores an uncertain attempt as unmatched, and later checks return no match without another provider call until the article content changes, so a transient error loses that notification.
How it was seen: Bad-provider matrix for watch with timeout, 429, 500, cut JSON and schema errors.
Proposal: Retry uncertain watch checks with backoff and an attempt cap, or make the behaviour an explicit owner decision and document the lost notification risk.
Size: S

##### N39: Pipeline status does not show current spend
Where: internal/service/embed_pipeline.go, PipelineStatus; web/src pipeline settings and status callers.
What happens: GET /v1/pipeline reports enabled, disabled and paused only. It does not show the current month's spent and limit for each task's provider, so a reader sees tasks pause without seeing how close the budget was.
How it was seen: Code reading and API response inspection.
Proposal: Add spent and limit per provider to the pipeline response with OpenAPI and web type regeneration, and show a quiet budget line in pipeline settings.
Size: M

##### N40: A failed Ask retrieval still consumes a daily attempt
Where: internal/service/ask.go, Ask.
What happens: Ask reserves the daily attempt before retrieval, so an error during retrieval still uses one question from the daily limit. The behaviour is defensible against abuse but is not documented.
How it was seen: Code reading of Ask budget reservation.
Proposal: Document that failed retrievals consume an attempt, or release the reservation when retrieval fails before any provider call and keep the cap for provider errors.
Size: S

#### Security

##### N41: Device endpoints allow unbounded rows, names and poll attempts
Where: internal/service/device.go, StartDeviceAuth and PollDevice; internal/store retention sweep.
What happens: POST /v1/devices/start accepts an unbounded client_name and inserts rows that are never deleted; three requests with a 1,000,000-byte name stored 3MB. POST /v1/devices/poll had no per-client limit and could issue unbounded lookups for random codes. Starts are limited at 10 per 15 minutes per client key, but client keys are effectively unlimited with IPv6.
How it was seen: Live requests against a running instance, psql row sizes and rate-limit checks; 597 polls returned 400 then 429 after the fix.
Proposal: Draft #326 caps client_name at 200 bytes, prunes expired device codes in the retention sweep with a 24-hour margin and limits polls to 600 per 15 minutes per client key.
Size: M

##### N42: Content-origin pages can be framed by any site
Where: internal/web/content.go, article and notice CSP headers.
What happens: Article and notice pages set a strict CSP but no frame-ancestors directive. Capability URLs and notice pages can then be embedded by a third-party page.
How it was seen: Header inspection and hostile framing review.
Proposal: Draft #349 adds frame-ancestors for the validated app origin to article and notice pages.
Size: S

##### N43: Public IPv6 addresses get separate rate-limit buckets
Where: internal/api/identity.go, device handlers and shared client IP key; login and device throttles.
What happens: The login, device approval and poll limits count attempts per client address. A site with a public IPv6 /64 has 2^64 addresses available, so an attacker can use a fresh bucket for every attempt.
How it was seen: Code reading and security test design.
Proposal: Draft #384 counts a public IPv6 address as its /64 for login, device approval and polling, while keeping private IPv6 addresses per address so a tailnet device typo does not lock out the household.
Size: S

##### N44: Three small hardening inconsistencies
Where: internal/service/credential_transport.go and internal/outbound/outbound.go, credential validation; internal/fetcher/fetcher.go, ProbeError and error class; internal/service/retention.go, session cleanup.
What happens: Webhook and feed credential creation accepts loopback HTTP destinations that dial policy then refuses, probe failures for denied addresses report the network class instead of policy, and expired session rows are never pruned.
How it was seen: Code reading and fake transport tests.
Proposal: Draft #404 makes credential validation agree with dial policy, uses the persisted policy class for probes, and deletes expired sessions in the retention sweep.
Size: S

##### N45: Authenticated endpoints have no global rate limit
Where: internal/api server middleware and per-handler limits.
What happens: Beyond login and device endpoints there is no general API rate limit, so any holder of a token can hammer authenticated endpoints. Tailnet-first deployment limits exposure, and the behaviour is not documented as an assumption.
How it was seen: Security review of middleware and handler limits.
Proposal: Document the tailnet assumption in docs/operations.md, or add a per-token bucket for expensive endpoints such as search, content and Ask.
Size: M

#### Operations

##### N46: Oversized backup retention can delete every dump
Where: scripts/backup.sh, backup retention pruning.
What happens: The script accepts any non-empty digit string as BACKUP_KEEP and then evaluates shell arithmetic for the prune threshold. A value of 2^64 wraps to 1 and tail -n +1 selects every dump for deletion; a fake pg_dump with two fixture dumps exited 0 and left no dumps.
How it was seen: Fake pg_dump regression test with fixture dumps on the local shell.
Proposal: Draft #316 replaces shell arithmetic with an overflow-safe decimal comparison in awk and keeps the invalid-input and retention tests.
Size: S

##### N47: Restore can rotate the wrong database and does not stop the backup writer
Where: scripts/restore.sh, restore and generation rotate steps; docs/operations.md.
What happens: Restore targets Compose Postgres, then runs rotation inside a container that inherits EARNEST_DATABASE_URL, which may point at an external database. It also stops only earnest, so the Compose backup service can dump while pg_restore replaces the database.
How it was seen: Fake docker tests and a real custom-format dump and restore into a second synthetic database with identical schema and data across 52 tables.
Proposal: Draft #324 passes an explicit Compose-Postgres DSN without putting the password on the command line, stops backup before restore, restarts it only on success and keeps earnest stopped.
Size: M

##### N48: Operator documentation disagrees with current behaviour
Where: docs/pipeline.md, docs/cli.md, CICD.md and docs/operations.md.
What happens: Pipeline docs say a worker checks every second and starts only when enabled while idle passes back off to 30 seconds and a disabled worker is a no-op; the notify example omits the required --entry; Mac CI wording conflates the Linux kit job with the macOS app job; operations copy calls an entry URL an entry.
How it was seen: Code and workflow reading plus literal CLI runs.
Proposal: Draft #331 corrects pipeline pacing, the notify example, the Mac CI job distinction and endpoint copy; docs/operations.md also gains the restore procedure from #324.
Size: S

##### N49: Unknown EARNEST_ configuration variables are silently ignored
Where: cmd/earnest configuration loading and internal configuration parser.
What happens: A misspelled EARNEST_ variable such as EARNEST_RETENTION_DAY or EARNEST_LLM_TASK_SUMRY_PROVIDER is ignored at startup with no warning, while defaults or existing values continue to apply.
How it was seen: Starting serve with misspelled variables and comparing logs and effective configuration.
Proposal: Draft #393 logs sorted unknown EARNEST_ names without values and lists valid tasks and settings while leaving invalid known values fatal.
Size: S

##### N50: CLI documentation promises replay for mutations that do not replay
Where: docs/cli.md, retry and operation id section.
What happens: The document says every mutation generates an op_id and a retry replays the first result, naming only OPML import as an exception. Repeated saved-searches add returns 409, remove returns 404 and rename returns 0; kept import returns created, unchanged, unchanged on repeats.
How it was seen: Literal CLI repeats against a synthetic server.
Proposal: Draft #390 names OPML import, kept import and saved-search mutations as exceptions and describes each retry outcome.
Size: S

##### N51: earnest help exits with an error and a bare command list
Where: cmd/earnest command dispatch for help, --help and -h; internal/cli help text.
What happens: all three help spellings exit 2 with the server usage list, even though the client part of the binary has full help text; only an unknown command or no arguments should take that path.
How it was seen: Binary regression test observed exit 2 before the fix.
Proposal: Draft #385 prints the client help followed by the server commands and exit 0, keeping the existing default path for unknown commands.
Size: S

##### N52: Architecture document overstates dependency boundaries
Where: docs/architecture.md, package dependency rules; cmd/earnest and internal/fetcher, internal/llm, internal/push, internal/imageproxy.
What happens: The document says only internal/service imports internal/store and surfaces never touch internal/outbound directly. Production code has cmd/earnest importing store for maintenance commands and fetcher, llm, push and imageproxy importing outbound.
How it was seen: Import reading across packages and documentation comparison.
Proposal: The owner should decide whether the layering rule or the documentation changes; do not weaken the rule silently while editing docs.
Size: M

##### N53: Alpine version differs between image metadata and Dockerfile
Where: AGENTS.md and Dockerfile org.opencontainers.image.base.name label and final FROM.
What happens: Repository guidance and the image label name Alpine 3.24 while the final stage uses alpine:3.25.
How it was seen: File comparison during the documentation audit.
Proposal: Confirm the intended base image and update both metadata and documentation together.
Size: S

##### N54: Schema documentation lists 40 tables for a 52-table database
Where: docs/schema.md; internal/service saved-search mutations; docs/sync.md promise tests.
What happens: A fresh database has 52 tables while docs/schema.md documents 40; undocumented tables include activity_reverts, ask_daily_usage, classifier_results, cluster_dones, editions, front_page_summaries, llm_spend_reservations, notification_mutes, semantic_queries, triage_handles, watch_checks and watch_rules. The document also promises revision and tombstone for saved searches that the service does not keep, and the always, never and exactly once promises lack tests.
How it was seen: information_schema query on a fresh synthetic database and comparison with the documentation and service code.
Proposal: Add the missing tables, align the saved-search contract or the docs, and add contract tests for the promises that remain; the saved-search choice is in the owner decisions above.
Size: M

#### Tests

##### N55: Two web tests race real time
Where: web/src/main-review.test.tsx, coalesced resource refresh test; web/src/SettingsDraftNavigation.test.tsx, OPML import guard release test.
What happens: One test sleeps 500ms of real time and expects a 1.5s window still open; the other asserts between an import call and the React update that releases its guard. Both fail intermittently on slow CI hosts without a code change.
How it was seen: Intermittent CI failures and focused test runs.
Proposal: Draft #399 replaces the real sleeps and immediate assertions with deterministic timer and wait-for-update patterns while keeping each test able to fail when its guard is removed.
Size: S

##### N56: Duplicate migration numbers are rejected but untested
Where: internal/store/migrate.go, Migrate and migration file parsing.
What happens: Two migration files with the same number already fail at startup before any SQL runs, but no regression pins that behaviour, so a future refactor could silently skip one.
How it was seen: Code reading and manual duplicate-number check.
Proposal: Draft #374 adds a test that duplicate numbers fail parsing with an empty ledger.
Size: S

##### N57: No shared vector covers two devices offline for a week
Where: testdata/vectors and the Go, Swift, Kotlin and TypeScript sync runners.
What happens: Shared vectors cover many conflict cases but not two devices offline for a week with skewed clocks, repeated op_ids and Done clearing together, so cross-client drift in the combined lifecycle could go unnoticed.
How it was seen: Coverage review of the shared vectors and runners.
Proposal: Draft #361 adds vector 40 registered in all five drift gates.
Size: M

##### N58: No concurrent mutation test and lock order is undocumented
Where: internal/service sync concurrency tests; internal/store/core_queries.go and docs/architecture.md lock order.
What happens: The pure sync model cannot prove database locking. There is no test with concurrent connections checking gapless sequences and logs, and the LockCore ordering is only reviewed rather than written down.
How it was seen: Sync review of locking and test coverage.
Proposal: Draft #378 adds a real Postgres concurrent mutation test with eight goroutines and documents the lock order in code and architecture docs.
Size: M

##### N59: No seeded three-device week-of-life synchronisation scenario
Where: web/src/sync sync tests.
What happens: Client sync tests cover units and vectors but not a long seeded run of three devices through the real SyncClient and IndexedDB store with offline stretches, lost acknowledgements, closed pages and generation rotation.
How it was seen: Test coverage review in the sync pass.
Proposal: Draft #389 adds a 240-step seeded scenario across 16 seeds with three devices draining before verification.
Size: M

##### N60: Hostile sanitizer seeds lack tree invariants in fuzzing
Where: internal/sanitize sanitize tests and fuzz seeds.
What happens: Sanitizer tests cover fixed cases but not a broad hostile corpus checked for parse-and-render tree equality, allowlisted elements and attributes and idempotence as normal tests and fuzz seeds.
How it was seen: Security review of sanitizer tests.
Proposal: Draft #403 adds 400 hostile snippets as fuzz seeds and invariant assertions.
Size: S

##### N61: No generated rights table for REST routes and MCP tools
Where: internal/api router tests and internal/mcp server tests.
What happens: Route and tool permissions are tested in places, but no generated test requires an explicit rights decision for every REST operation and MCP tool and exercises anonymous, session, token, scope, expiry, foreign-user and compatibility credentials against each.
How it was seen: Security review of route and tool authorisation coverage.
Proposal: Draft #411 generates the rights tests from the router's OpenAPI output and tools/list so a new route or tool without a decision fails.
Size: M

##### N62: Web generated-type check uses a fixed shared temporary path
Where: web/package.json, check-generated script.
What happens: The check writes its generated output to a fixed temporary path outside the repository. Concurrent runs on one host can overwrite or compare each other's output and give a false pass or fail.
How it was seen: Code reading of package scripts during the documentation review.
Proposal: Use a per-invocation temporary file or directory and remove it after comparison.
Size: S

#### From the second reading of the drafts

##### N64: A cached article address outlives a change of the server's key (extends N18)
Where: web/src/ArticleReader.tsx, content query of draft #345; internal/web/content.go, expired notice.
What happens: With #345 the reader reuses an article's address for up to 30 minutes. After a server restart with another secret key that address answers 410, and closing and opening the article, as the notice advises, uses the same address again. Reloading the page ends it. Without the draft every opening asks for a new address and recovers at once.
How it was seen: Built app in headless Chromium, server restarted with another key while an address was cached: two further openings requested no new address and showed the notice again.
Proposal: Let the notice page post one message to the app, as it already does for its height, and let the reader drop the cached address and ask again when it arrives.
Size: S

##### N65: A rule starts over without a limit while its article keeps changing
Where: internal/service/rule_execution.go, applyRule.
What happens: When the rule or, with draft #333, the article changes between a verdict and its action, applyRule loads again, asks the model again and retries, with no limit on the rounds. An article that changed on every try would cost one model call per round.
How it was seen: Code reading; the loop for a changed rule is the same before the draft.
Proposal: Stop after a few rounds and leave the article to the next run of the rule job.
Size: S

##### N66: A description that is used every day still loses its cached vector
Where: internal/store/embed_pipeline.go, SemanticQueryGet and SemanticQueryPut.
What happens: Draft #365 keeps the 256 descriptions saved last. A hit does not refresh the time, so a watch or search used daily is removed after 256 newer descriptions and embedded once more.
How it was seen: Code reading of both functions on the draft.
Proposal: Refresh created_at on a hit when it is older than a day, or call the rule "saved last" instead of "least recently used".
Size: S

##### N67: A section page finds the site's feed before its own
Where: internal/feed/discover.go, order of the guessed addresses.
What happens: For a page below the root that declares no feed, draft #343 tries /feed, /rss, /atom.xml, /index.xml and /feed.json at the root first and the page's own directory last. A blog at /blog/ on a site that also has /feed gets the site's feed.
How it was seen: Probe of ten page shapes against a local test server.
Proposal: Try the two addresses in the page's own directory before the five at the root.
Size: S

##### N68: Lists are slow after a large import until statistics exist
Where: internal/service and internal/store, import and restore paths; docs/operations.md.
What happens: Right after 200,000 articles were added, every plain page took about 100 ms and the river 190 to 200 ms, with and without the drafts, until Postgres had gathered statistics. Afterwards the same pages take 1 to 2 ms with draft #351.
How it was seen: Timing on a synthetic account before and after ANALYZE.
Proposal: Run ANALYZE for the entry tables after an import that adds many rows, and add it to the restore steps.
Size: S

### Ideas

##### I1: Name the matching predicate branch in rule dry runs
Where: internal/service/rules.go, DryRunRule and its API response.
What happens today: POST /v1/rules:dry-run returns sample entry ids and a total only, so a hand-written or compiled rule cannot show which keyword or feed branch matched a sample.
How it was seen: Pipeline review of rule execution and the dry-run response.
Proposal: Return the matching branch or term for each sample in an additive API field and show it in the rule editor dry run.
Size: M

##### I2: One verified restore checklist
Where: docs/operations.md, restore procedure.
What happens today: Restore knowledge is split across backup, external database, rotation and notification pages; the Docker Compose restore path has not been run end to end as one checklist.
How it was seen: Documentation and operations review.
Proposal: After a disposable stack run, publish one checklist covering secret retention, external database handling, writer quiescing, generation rotation and notification release.
Size: S

##### I3: Spread front-page representatives across the day
Where: internal/service/front_page.go, selection of one story per feed.
What happens today: The front page takes one story per feed in rounds, newest first, so a reader looking in the evening may see only feeds that published in the morning and six or more slots on what they read at lunch.
How it was seen: Live front page with twelve feeds and code reading of the selection rule.
Proposal: Within the eight-story rule, pick one representative per feed spread across the window, such as morning, midday and evening, rather than always the newest story.
Size: M

##### I4: Adversarial prompt-injection corpus with a fake model
Where: internal/pipeline and internal/service prompt tests.
What happens today: The pipeline has schema-strict output, no tool field and closed classifier labels, but no corpus drives hostile titles, alt text, feed names and label names through a fake model that obeys injected instructions.
How it was seen: Recorded as not reached in the pipeline review.
Proposal: Add about 30 synthetic articles in six languages with attacks in titles, alt text, feed and label names, and assert that no stored output escapes schema, grounding or label rules.
Size: M

##### I5: Measure clustering quality on labelled headlines
Where: internal/service/cluster.go and its evaluation tests.
What happens today: Clustering thresholds are documented and tested by examples but not measured on a labelled corpus with false joins weighted more heavily than missed joins, in several languages and with and without embeddings.
How it was seen: Recorded as not reached in the pipeline review.
Proposal: Build 400 labelled headlines with truth pairs, weight false joins five times, compare deterministic and vector modes and only then tune thresholds.
Size: M

##### I6: Race-test the LLM money ledger
Where: internal/llm/budget.go, Reserve and Reconcile; internal/store/llm_spend.go, reserve, settle and expiry.
What happens today: Spend reservation locks and expiry are tested singly but not with concurrent workers, a crash between reserve and settle, a UTC month change mid-call or a clock moved backwards.
How it was seen: Recorded as not reached in the pipeline review.
Proposal: Run eight concurrent workers against a nearly full limit with real Postgres and the race detector, inject a crash and month rollover, and assert spent never exceeds the limit and every reservation settles or expires.
Size: M

#### Fourteen further ideas from the delight pass

- **I7: Drop cap on the lead story** (S). Where: front page lead excerpt. Proposal: a large initial capital on the lead excerpt only, with a Reading settings switch, default on; CSS only, no server data.
- **I8: A dateline above the article headline** (S). Where: web/src/ArticleReader.tsx, Reader header. Proposal: move the existing date into a small-caps weekday dateline above the headline and keep feed, author and chips in the meta line; JSX and CSS only.
- **I9: An index of the edition** (S). Where: web/src/FrontPage.tsx, masthead. Proposal: under the masthead list the edition sections as jump links when there are two or more, using existing section names and ids.
- **I10: Back to where you stopped** (S). Where: web/src/River.tsx and the positions API. Proposal: when a saved position sits below the newest loaded rows, show a quiet Back to where you stopped link that jumps to it without changing the newest-first default.
- **I11: A corrections line** (M). Where: entry metadata and web/src/ArticleReader.tsx. Proposal: when a publisher changes a title after first fetch, show one quiet line saying the publisher updated the article after it arrived; needs title-change tracking.
- **I12: Date rules in the river** (M). Where: web/src/River.tsx, virtualized rows. Proposal: put quiet hairline headers labelled Today, Yesterday, weekday or Earlier between calendar days, with a Reading settings switch and the same freeze discipline as the tide line.
- **I13: The weekend reading section** (M). Where: front-page selection and web/src/FrontPage.tsx. Proposal: on Saturday and Sunday add a Weekend reading section of the week's longest pieces, with a settings switch and an honest empty line; needs article length at selection time.
- **I14: Yesterday's edition** (L). Where: editions storage, API and web front page. Proposal: near the colophon link to the previous day's front page exactly as it was set; needs stored editions, a read route and a client view.
- **I15: The evening edition** (M). Where: front-page window API and web tabs. Proposal: add an Evening window beside Today and This week covering since the morning, with its own tab and no unasked display.
- **I16: Name quiet hours on a held notification** (S). Where: web/src/agents/Surfaces.tsx, Notifications detail. Proposal: a held notification says why it waits, for example Held for quiet hours, arrives 07:00, using the existing account quiet hours; no scheduling change.
- **I17: The morning delivery** (L). Where: notification scheduling and settings. Proposal: an opt-in daily notification at a chosen hour saying this morning's edition is ready with a link to the front page; off by default and paired with quiet hours.
- **I18: Notes in the margin** (L). Where: kept articles, server storage and sync, web reader and Kept view. Proposal: let the reader attach a short private note to a kept article and show it in the Kept view; needs a field or table and its own sync story.
- **I19: A morning line** (S). Where: under the front-page dateline. Proposal: count locally from the synced copy how many articles arrived since the last visit and show one quiet line such as 64 new articles since last night, with no server change and nothing stored beyond the existing visit marker.
- **I20: End of the paper** (S). Where: end of the front-page story list. Proposal: when every story on the page has been read and nothing new has arrived, close the last story with a quiet line that this is today's paper and All articles has the rest.

### Measured

| Measurement | Result | How measured |
| --- | --- | --- |
| River page (LIMIT 50) on 200k entries, 300 feeds | 808ms to 5.36s before; 8 to 20ms after anti-join; forward paging 23 to 42ms | Real Go service on Postgres 18 and pgvector with 200,000 synthetic entries, 300 feeds and a 688MB database; EXPLAIN (ANALYZE, BUFFERS), warm best-of-3. |
| Embedding cache lookup on 100k embeddings | 1313ms before; 0.066ms with the index | EXPLAIN (ANALYZE, BUFFERS) of the exact store query on the same synthetic database. |
| Retention sweep | 8,024 candidates took 5.7s in one core-locked transaction; 200k database extrapolated to about 130s; a 40,000-entry test with 25,714 qualifying took 10.49s in one transaction before and 1.50s across 26 chunks after, longest chunk 90ms and shortest 42ms | Service tests against Postgres; 40k test with every fourth entry Kept and every seventh on Later. |
| state:batch with 10,000 writes | 2.35 to 3.51s holding the global lock before; 0.24 to 0.32s after; a concurrent one-write batch waited 3.2s before | Real Postgres service benchmark; also a 14-batch parity comparison of stored state, op_ids and change events. |
| Other database queries | front page daily or weekly 2.5 to 13ms; counts 46 to 107ms; broad full-text search 347 to 584ms, narrow 13 to 45ms; idle pipeline pending pass about 400ms against 4ms when interleaved | Real service and EXPLAIN timings on the 200k synthetic account. |
| Range mark event size | 10,000 members: 228ms, one event, 76KB stored, about 1.5MB raw; 50,000 members: 1.41s under the core lock, 21.9MB raw and 473KB stored | Service tests on Postgres against the real state.through path. |
| Web sync cache at 100k synthetic entries | Heap 527 MiB with raw entry items and 27 MiB without; IndexedDB full save 34.997s to 16.221s; load 791ms to 389ms | Node with fake-indexeddb on synthetic entries shaped like store.PageEntries projections, not a real browser. |
| Raw entry copies at 2,000 entries | 2,001 raw items and 343,663 bytes beside 270,680 bytes of decoded entries (127% more) before; 1 raw item and 91 bytes after | Fake-indexeddb runtime benchmark and stored snapshot inspection. |
| Outbox state reads and queueing | 5,000 reads beside 20,000 queued writes: 1,079ms before, 9ms after; queueing 20,000 writes one by one: 3.6s before, 33.8s after | Random 4,000-step model comparison plus micro-benchmarks; queueing becomes quadratic because the index rebuilds. |
| Cross-tab sync notices | Thirty actions rebuilt the follower 63 times before and once after; the other tab sees a change about 7ms before and 253ms after; five idle polls caused 5 rebuilds before and 0 after | Two runtime instances over one store with linked channels and a lock set, in Node. |
| Generation rotation query reset | Before: 18 query keys kept old data; after the draft clears front, entry and content, about fifteen other keys still hold old-generation data until refetched | Rendered app with 23 seeded query keys, rotating the generation and listing keys afterwards. |
| Reader frame and reading place | A 12,762-word invented article measured 34,450px tall at 1440x900 and 66,231px at 390x844; close, reload and another article reset scrollTop 16,847 to 0; typography 66 to 72 reset 32,915 to 0 | Live Chromium against the running app, measuring pixels and the words at the top of the viewport. |
| Live list scrolling | At about 24 loaded rows: frame delta median 16.6ms, p95 20.5ms, maximum 22.5ms | Live Chromium frame timing on the running app. |
| Front-page geometry | Masthead 277 to 278px at 1440x900, first story at y=345; at 1024x768 masthead 265px plus 48px top bar and first story y=379; at 390x844 about 285px of chrome and first story near y=604; a text lead box was 600px with content ending at 249px and next row at 969px; repaired masthead at 390px was 235px with first story y=349 | Live Chromium geometry probes on invented feeds at 1440, 1024 and 390; later on the masthead draft. |
| Front-page stress set | 52 stories across 5 widths: 0 horizontal overflow, 0 text overlaps, 2 excerpt lines of 83 and 86 characters at 768px and wider; delayed images caused no later shift and one initial CLS entry of 0.0075 at 40ms | Scripted Chromium stress run with synthetic images of several ratios and delayed loading. |
| Front-page print | Before: blank page under print emulation; after: 10 PDFs across four themes on A4 and Letter, 3 pages each, no split story and white paper | Headless Chromium print emulation and PDF inspection. |
| Image proxy first view | One 2.7KB local PNG first view took 4.2s, 5.9s, 5.9s and 5.9s on four articles; second view took 0.3 to 0.5ms; outbound host spacing is 2s by default | Live server timing and code reading of the per-host limiter. |
| Mark all and expired session | Mark all over 563 articles: 42ms, 238KB response, one 264,110-character change event and one 264,127-character op_ids row (469 bytes per article twice). A revoked session under an open tab showed 2 dead banners and 5 responses with 401 in 40s. Holding s with 8 repeats toggled Later 9 times. | Live server and Chromium session with twelve invented feeds. |
| Feeds life of a feed | GUID changed once: 10 to 20 entries, 10 duplicates, 2 requests; changed every fetch: 50 entries, 40 duplicates after 5 requests; archive re-sent with new dates: 10 entries and published_at rewritten 10/10; shortened to 3: 10 kept; 301 move: no duplicate and permanent_redirect recorded; 410, HTML for a day and HTTP 500 then ok: entry preserved; 41 synthetic publisher feeds parsed | Real service on Postgres with httptest feed servers and hand-written synthetic feeds. |
| Device endpoints | Three starts with a 1,000,000-byte client_name stored 3MB; poll limit returned 400 for 597 attempts then 429; outbound limiter collapsed 8 host spellings to 3 canonical keys; 2,000 fresh image hosts peaked at 2,000 tracked entries and drained to 0; two waiters at 400ms spacing started at 554ms and 956ms | Live requests against a running instance, fake-transport and race tests. |
| Bad-provider matrix | 13 provider behaviours across 7 surfaces, 91 pairs; a 40s response against a 250ms client timeout; 500 three times then success: summaries, rules and Ask recovered on the fourth call, classification and embeddings stopped after 3 attempts, editions ended failed after 3 attempts; changing price fields did not change configured charges | Fake provider server on loopback with a fresh real database per pair. |
| Android action ordering | Before the fix, 9 of 40 markSeen then markUnread pairs reordered and the explicit mark unread was lost | Robolectric JVM test of AppViewModel. |
| Mac list and media limits | A 210,000-entry account issued about 4,200 pages at 50 per page before; the draft requests the 200 maximum and loads more on demand; media cache capped at 256 images and 64MB with 640px longest edge | Code path measurement and scripted HTTP tests; visual sharpness and real sleep/wake were not checked on a Mac. |
| Accessibility measurements | One-line headline link 20px tall before, 24px after and 44px on coarse pointers; several links were 16 to 23px; 200% text and 200% zoom produced no horizontal overflow on front, articles, reader and settings; the sidebar resize handle is 8px wide | Chromium at 390x844, 1024x768 and 1440x900, root font size 32px and 720x450 zoom. |
| Backup and restore checks | BACKUP_KEEP of 2^64 wrapped to 1 and left 0 of 3 dumps; a real custom-format dump restored into a second synthetic database with identical schema and sorted data across all 52 public tables and a changed generation | Fake pg_dump and fake docker tests plus one real dump and restore on the local test database. |
| Runtime API and documentation checks | 57 GET calls, 6 bootstrap variants, 33 write and error calls: zero differences in status, fields or bodies; 116 source operations matched 116 documented operations; all 52 .env.example names accepted; all 19 Compose interpolation names present in .env.example; 19 relative links checked with no missing target; schema had 52 tables against 40 documented | Synthetic server comparison with api/openapi.json and the live served document, binary runs with environment variants, and repository link and schema queries. |
