# Earnest engineering and product backlog

Consolidated on 2026-12-02 from the full project review in
[`tmp.md`](tmp.md). Baseline: `9aa23dc93cafa1a5423ae4cf1b3dafdbbde0f9a9`.
The earlier review records under `docs/plans/` remain historical evidence; this
document is the forward-looking, shovel-ready list.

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
| Mac sync repeatedly decoded the full snapshot for each change page | PR #237 carries the applied cursor through the pull loop; a counting-store regression and all 154 EarnestKit tests pass. |
| Front-page images and refresh status shifted the paper | PR #239 reserves image frames and status space; delayed-image browser measurement reduced total CLS from 0.116 to 0.0044, with the remainder in the sidebar sync label. |
| URL-less web entries exposed dead original-link actions | Merged in #234 by concurrent work: original URLs are validated and unavailable Open original, Copy link and Share actions are removed across reader, list, menu and palette. This review's duplicate PR #244 was closed without merging. |
| Android offline article cache grew without bound | PR #245 adds a per-account 200-item LRU, transactional recency updates, a 2-to-3 migration and cache/upgrade regressions. |

## Priority map

| Priority | Work |
| --- | --- |
| P1 | R1, R2, R3, R4, R5, R6 |
| P2 | R7, R8, R9, R10, R11, R12, R13, R14 |
| P3 | R15 through R22 |
| Delight | R23 through R29 |
| Design quality | R30 through R32 |

## Correctness and performance

### R1: Bound web Activity and Notifications history

`web/src/agents/Surfaces.tsx:16-26` and `:137` follow every 1000-row page.
Grouping at `:87` copies an agent's array for every row, making it quadratic.
TodayAgents and SessionChanges also page all agent changes.

Use infinite scrolling or a bounded recent window with explicit Load more.
Group in one pass. Fetch full agent history only when its panel is expanded.
Acceptance: thousands of rows do not trigger unbounded initial requests or a
main-thread grouping spike; filters and revert/cancel behavior stay intact.

### R2: Measure and reduce front-page polling cost

The web polls every 30 seconds (`web/src/FrontPage.tsx`). The server loads all
eligible candidates and content hashes (`internal/store/front_page.go`), ranks
the complete window, then hydrates selected coverage and summary/image data
(`internal/service/front_page.go`). Weekly views can cover thousands of items.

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

### R5: Bound Mac list refresh and row work

`clients/mac/App/Sources/WindowModel.swift:430-452` follows every cursor and
publishes the complete result. The AppKit table is not virtualized. Large All
articles or feed histories can cause repeated downloads, sorting and row-height
work on the main actor.

Measure with a large account, then add bounded initial pages plus Load older or
a virtualized list. Keep selection and the open article anchored across append.

### R6: Recover expired web sessions in one place

`web/src/request.ts` throws status-bearing errors without a 401 policy. Expiry
is handled only during the initial `/v1/me` restore, so a user returning after a
day can see scattered failures instead of sign-in.

Define one 401 recovery path that preserves the offline outbox, clears only
session-scoped UI state, explains that local changes are kept and returns to
the intended URL after sign-in. Test initial restore, foreground expiry, failed
mutations, offline recovery and account switching.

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

### R13: Make onboarding measurement non-blocking

`web/src/Onboarding.tsx` disables Continue through up to eight 2.5-second polls.
Show which feeds remain, allow continuing without the optional recommendation
and keep the firehose advice available later in Manage feeds.

### R14: Filter Manage feeds

Add a filter for title, URL, folder and failing health while preserving compact
rows and folder organization. This is a small, high-frequency productivity win.

## Native parity and reader features

### R15: Expose labels in article actions

The API supports native labels, but web reader/list actions do not expose
membership. Add a label submenu or popover with clear selected states,
optimistic feedback and Undo. Keep labels shared with rules and import.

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

## Explicit deferrals and non-findings

- Android's HTTPS-only origin check is not a general plain-HTTP support bug:
  the API requires HTTPS and the network security config forbids cleartext. A
  split HTTPS-app/HTTP-content deployment needs an explicit security decision.
- Black right-half screenshots in some headless Chromium iframe captures were
  not reproducible in DOM geometry or direct iframe captures.
- Complete-window front-page ranking and atomic range marks are intentional.
- Agent-triggered paid summaries remain a policy question. Removing a capability
  or adding a scope needs an owner decision.
- Existing redirect-alias duplicates are not automatically merged. Cleanup
  needs a separate data-safety review.
- Real-provider LLM calls, production restore/update, physical Android devices,
  TalkBack, VoiceOver and Instruments traces were not performed.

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
