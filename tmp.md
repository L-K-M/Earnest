# Earnest project review

Review date: 2026-12-02. Baseline: `9aa23dc93cafa1a5423ae4cf1b3dafdbbde0f9a9`
(`origin/main` when the review started).

This is a product and engineering review, not a claim that every historical
backlog item is still open. Earlier review documents were used as leads and
rechecked against this baseline. Several old findings are already fixed,
including Android Activity empty/error states and unsubscribe confirmation.

## Overall assessment

Earnest is unusually coherent for a self-hosted reader. The server, web,
macOS and Android clients share explicit sync semantics; article rendering is
isolated; publisher media is proxied; reading actions are reversible; and the
test suites cover difficult boundaries. The visual direction already works:
warm paper, restrained color, serif reading typography, useful density and
distinct native compositions. The front page is the strongest product idea.

The next gains are mostly precision work rather than a rewrite: predictable
image layout, faster first paint, bounded history/cache surfaces, clearer
expired-session recovery, better narrow-window reading, and a few missing
conveniences that remove small daily frictions.

## Verification performed

- Read the architecture, deployment, sync, web, macOS and Android design
  documents, prior review findings and the relevant production/test code.
- Ran the complete Go race suite without a database: all packages passed;
  database-backed tests skipped. A separate Postgres 18.6/pgvector run was
  started so those tests would execute rather than skip.
- Ran the web suite: 62 files and 802 tests passed. TypeScript production
  build passed. The initial JavaScript bundle is about 440 kB (137 kB gzip),
  with settings, feeds, rules and onboarding split into lazy chunks.
- Built the macOS Debug app successfully with Apple Development signing.
  EarnestKit passed 153 Swift tests.
- Started the Android unit/lint/assembly gate; its result is recorded in the
  execution addendum below.
- Ran a disposable populated server with four local fixture feeds and real
  sanitized article HTML. Inspected the web sign-in, front page, reader, all
  articles, feeds, settings, search and rules screens in Chromium at 1440px,
  800px and 390px widths.
- Delayed thumbnail responses in the browser and measured layout shift.
- Used read-only LongCat 2.5 reviews for web, macOS and Android. All three
  hit provider rate limits. Free DeepSeek fallbacks were started for the
  native clients. Their outcome is recorded below; missing reports are not
  treated as approval.

Local browser screenshots occasionally painted the right half of a
cross-origin iframe black while DOM measurements still reported the correct
390px document and frame widths. Disabling animations and capturing the iframe
directly painted correctly. This was treated as a headless Chromium capture
artifact, not reported as a product defect.

## Priority summary

| ID | Priority | Finding | Recommended disposition |
| --- | --- | --- | --- |
| B0 | Important | Mac sync repeatedly decodes the whole snapshot for each change page | Implement |
| B1 | Important | Front-page images shift the layout when they load | Implement |
| B2 | Minor | URL-less entries expose dead original-link actions | Implement |
| B3 | Minor | Android article cache grows without bound | Implement |
| B4 | Moderate | Web Activity and Notifications load and render all history | Implement in stages |
| B5 | Moderate | Front-page polling rebuilds a full publication window every 30 seconds | Measure, then optimize |
| B6 | Moderate | Every authenticated request rewrites the session row | Implement carefully |
| B7 | Moderate | Narrow desktop windows squeeze the reader | Implement responsive reading mode |
| B8 | Moderate | Mac list refresh pages the entire river on each refresh | Measure, then paginate/virtualize |
| B9 | Moderate | Expired web sessions become scattered request errors | Implement session-expiry recovery |
| B10 | Minor | Signed content URLs are discarded on every reader unmount | Implement expiry-aware reuse |
| B11 | Minor | Android fetches raw and signed content sequentially | Preserve offline caching while removing latency |
| B12 | Minor | Mac clean SSE closes reconnect on a fixed three-second loop | Add bounded backoff |
| B13 | Minor | Search results do not highlight matches | Implement |
| B14 | Minor | Widget can surface Done/read entries under a Front page label | Define and implement widget contract |
| B15 | Minor | Web reading settings lack text-size control | Design shared setting first |
| B16 | Minor | Onboarding can trap the user during feed measurement | Improve progress and escape hatch |

## Confirmed bugs and correctness issues

### B0: Mac sync repeatedly decodes the whole snapshot for each change page

Evidence: `SyncCoordinator.pull()` at
`clients/mac/EarnestKit/Sources/EarnestKit/SyncCoordinator.swift:95-108` calls
`engine.snapshot()` at the top of every page merely to obtain the cursor.
`SyncEngine.snapshot()` loads through `Cache.load()`, which decodes the entire
`SyncSnapshot` after every applied page. A two-second runtime sample of the
Debug app spent 578/578 main-thread samples in this path, predominantly in
`JSONDecoder` and `SyncEntry` date parsing. The process used about 98% of one
core before it was stopped.

Impact: synchronization does unnecessary main-actor work proportional to the
number of change pages times the size of the whole library. Large accounts can
freeze the UI and waste battery during catch-up or reconnect.

Implementation: carry the last successfully applied cursor in the pull loop
instead of reloading the snapshot for every request. Keep `engine.apply` as
the authority that validates contiguation and generation, and reload after
errors/recovery. Add a counting-store regression showing that adding a change
page does not add another full snapshot read. Then measure whether `apply`
itself needs a scoped snapshot session for further improvement.

### B1: Front-page images shift the layout when they load

Evidence: `web/src/FrontPage.tsx:18` renders an image with no intrinsic
dimensions or reserved box. `web/src/front-layout.css:14` uses `height: auto`
and only a maximum height. With thumbnail responses delayed by 1.2 seconds,
the story below moved from y=347.56 to y=320.06 and the page recorded a
0.116 layout-shift score.

Impact: headlines and excerpts jump during ordinary slow-network use. It feels
less polished than the rest of the reader and can move a link under the pointer.
Follow-up measurement separated two causes: images initially had no reserved
box, and the conditional "Updating..." line disappeared when the request
completed, moving the whole paper by 27.5px. Both need stable space; reserving
only the image does not remove the masthead shift.

Implementation: reserve a stable aspect-ratio box for lead and secondary
images, retain `object-fit: contain` so artwork is not cropped, and preserve
the existing broken-image removal. Add a CSS/component regression for reserved
space and inspect portrait, square and wide artwork.

### B2: URL-less entries expose dead original-link actions

Evidence: the reader always renders Open original and a linked title at
`web/src/ArticleReader.tsx:99` and `:106`. The list keyboard shortcut and
context menu call `window.open(entry.url)` at `web/src/River.tsx:274` and
`:308`; the command palette does the same at `web/src/App.tsx:567`. The server
can store an empty URL for a valid feed entry.

Impact: an empty tab, a link to the current app, or a command that appears to
do nothing. The Mac and Android clients already treat an original URL as
optional, so this is a web parity gap.

Implementation: centralize safe original-link validation, omit/disable original
actions when unavailable, keep the article title as plain text in that case,
and cover reader, keyboard, context menu and palette behavior.

### B3: Android article cache grows without bound

Evidence: `AppViewModel.openEntry` saves every fetched article at
`clients/android/app/src/main/java/ch/lkmc/earnest/AppViewModel.kt:2149-2164`.
`ContentDao` at `clients/android/app/src/main/java/ch/lkmc/earnest/db/Daos.kt:53`
only reads, inserts and deletes one explicit ID; no production caller deletes
old rows. The Mac cache already keeps the 200 most recently opened articles.

Impact: a long-lived phone accumulates every article ever opened, consuming
storage and making cache maintenance unpredictable.

Implementation: add a per-identity LRU cap consistent with the Mac client,
update recency on cache reads, prune in the same transaction as a save, and
test eviction order, generation/account isolation and retained unread state.

### B9: Expired web sessions become scattered request errors

Evidence: `web/src/request.ts:18-35` throws a status-bearing `RequestError` but
has no 401 policy. `App.tsx:219` handles expiry only during the initial `/me`
restore. The service worker can purge cached data on a 401, but the open app
does not consistently return to sign-in.

Impact: after a day away, the user can see failed lists, failed actions and a
partially populated shell instead of one clear sign-in prompt. Pending offline
intent must not be discarded.

Implementation: define one 401 recovery path that preserves the outbox,
clears only session-scoped UI state, explains that local changes are kept, and
returns to the intended URL after sign-in. Test initial restore, foreground
expiry, a failed mutation, offline recovery and account switching.

### B14: The Android widget can show Finished articles under a Front page label

Evidence: `clients/android/app/src/main/java/ch/lkmc/earnest/EarnestWidget.kt:145`
takes the five highest-sequence non-deleted snapshot entries. It does not
consult reading state, shelves, mutes or the server-selected front page. Its
visible title is nevertheless "Front page" (`:77`).

Impact: Done articles can headline the widget, and the widget can disagree with
the product's flagship surface. The current docs call it newest headlines,
which makes the label misleading even if the selection is intentional.

Implementation: choose one contract. Prefer caching the server's current front
page and showing its lead headlines; otherwise rename the widget to Latest and
define whether read/Done items are excluded. Do not silently invent new river
eligibility rules in the widget.

## Performance and scalability

### B4: Web Activity and Notifications load and render all history

Evidence: `web/src/agents/Surfaces.tsx:16-26` follows every 1000-row Activity
page, `:137` does the same for Notifications, and `:87` rebuilds an agent's
array for every row, making grouping quadratic. TodayAgents and SessionChanges
also page all agent changes (`:94-104`).

Impact: opening a secondary screen can issue many requests, allocate a large
history and block the main thread. The reading surface pays for agent-change
history even when the user never expands "While you were out".

Implementation: use infinite scrolling or a bounded recent window with explicit
Load more; group in one pass with `Map` mutation; fetch full agent history only
when its panel is expanded. Add large-history tests and a browser profiling
pass with thousands of rows.

### B5: Front-page polling rebuilds a full publication window every 30 seconds

Evidence: `web/src/FrontPage.tsx:146` polls every 30 seconds. The server query
at `internal/store/front_page.go:18` loads every eligible candidate in the
window, including content hashes. `internal/service/front_page.go:134` ranks
the complete set, then hydrates every member of each selected cluster and
loads excerpt/summary/image data at `:182`. A weekly view can cover many
thousands of items across a large subscription list.

Impact: a background tab can cause sustained database work, allocation and
summary-cache lookups. The publication-window index helps, but it does not
bound rows scanned or bytes returned.

Implementation: first capture query plans and timings for realistic 7-day and
30-day datasets. Then consider a compact candidate projection, a bounded
coverage representation, explicit refresh on focus instead of blind polling,
and server-side ETag/revision short-circuiting. Preserve the documented rule
that ranking considers the complete eligible window; arbitrary truncation
before ranking would change product behavior.

### B6: Every authenticated request rewrites the session row

Evidence: `internal/service/session.go:95-98` performs an unconditional
`UPDATE sessions` on every resolution, including ordinary API requests and SSE
heartbeats.

Impact: read-heavy clients generate avoidable WAL, row versions, lock traffic
and autovacuum work. The effect is small for one user but scales with open
tabs and devices.

Implementation: refresh only when the stored idle expiry is close enough to
the new target that the difference is immaterial, or batch/throttle refresh.
Preserve idle and absolute expiry semantics, revoked-session rejection and
CSRF behavior. Add clock-controlled tests around the threshold and absolute
limit.

### B7: Narrow desktop windows squeeze the reader

Evidence: `web/src/style.css:246` keeps list and reader side by side above
759px. At an 800px viewport the measured list was 432px and the reader 368px.
The sidebar drawer breakpoint at 1099px does not change that split.

Impact: article text becomes a narrow stripe even though the window has enough
room for a comfortable single reading pane. Toolbar actions also crowd the
reader.

Implementation: introduce an intermediate reading layout that overlays or
temporarily hides the list when the reader is open, with a clear way back.
Preserve the desktop split for genuinely wide windows and the existing phone
behavior. Verify 760, 800, 900, 1024 and 1100px, including Back and focus.

### B8: Mac list refresh pages the entire river on each refresh

Evidence: `clients/mac/App/Sources/WindowModel.swift:430-452` follows every
cursor and appends the complete result before publishing the list. The AppKit
table itself is not virtualized.

Impact: a large All articles or feed history means repeated full downloads,
sorting and row-height work on the main actor. This is a plausible source of
stutter for power users, though no Instruments trace was captured.

Implementation: measure with a large account first. Prefer bounded initial pages
plus Load older, or an `NSTableView`/SwiftUI virtualized list backed by stable
IDs. Keep selection and the open article anchored across page append.

### B10: Signed content URLs are discarded on every reader unmount

Evidence: `web/src/ArticleReader.tsx:39` sets `gcTime: 0` on the signed URL
query. Reopening the same article always requests a new URL, even when the
previous one would still be valid.

Impact: an avoidable request on every article open and revisit.

Implementation: cache the signed URL until shortly before `expires_at`, keyed
by entry and image mode. Do not cache past expiry or across accounts. Preserve
typography changes and the offline fallback.

### B11: Android fetches raw and signed content sequentially

Evidence: `AppViewModel.openEntry` calls `api.content` at `:2153`, awaits and
saves it, then calls `api.contentUrl` at `:2166`.

Impact: first open waits for two round trips even when the signed content path
works. This is not safe to "fix" by dropping the raw request: that request also
populates the offline copy.

Implementation: separate live display from offline-cache warming. Display the
signed URL as soon as it is available, warm raw content asynchronously, and
keep a deterministic fallback when either path fails. Test cancellation,
account switching, 401 handling and offline-cache completeness.

### B12: Mac clean SSE closes reconnect on a fixed three-second loop

Evidence:
`clients/mac/EarnestKit/Sources/EarnestKit/SyncCoordinator.swift:149-158`
reconnects after every clean close or transient failure with a fixed
three-second delay.

Impact: an immediately closing proxy or flaky tailnet path causes a perpetual
request loop and unnecessary battery/network use. The previous clean-EOF bug
is fixed; the remaining issue is retry policy.

Implementation: use bounded exponential backoff with jitter for repeated clean
closes/transient failures, reset after a healthy stream, and keep 401/403 as
terminal. Inject sleep/clock for deterministic tests.

### B13: Search results do not highlight matches

Evidence: `web/src/agents/Surfaces.tsx` and
`web/src/search/Search.tsx` render snippets as plain text; the server's snippet
markers are empty. A search for "internet" returns relevant text but no visual
indication of why it matched.

Impact: scanning results is slower, especially with long snippets or multiple
query terms.

Implementation: return structured match offsets or render safe text segments
with `<mark>` on the client. Never inject HTML. Define behavior for phrases,
multiple terms, Unicode case folding, regex characters and agent notes.

## Layout, accessibility and visual polish

### B17: Front-page image treatment needs a stable art direction

The current lead image is contained rather than cropped, which respects
publisher artwork, but mixed portrait/square/wide images produce different
visual weights. Reserve consistent lead and secondary frames, use a quiet
neutral matte, and keep the existing broken-image fallback. Avoid cropping
faces, charts or editorial art.

### B18: The narrow reader needs a deliberate single-pane presentation

At 800px the current split is mechanically correct but poor reading design.
The intermediate layout should feel intentional: article fills the workspace,
a compact Back control remains visible, and returning restores list scroll and
selection. This is more valuable than merely shrinking controls.

### B19: Settings copy still describes the pre-front-page mental model

The Reading mode selector says "A river that ends" and "A river with unread
counts", while the primary destination is now Front page. Retention copy is
technically about river lists, but the hierarchy makes it sound as if it
controls the paper. Update labels and help text to distinguish Front page
windows from optional river lists without changing stored enum values.

### B20: Native destructive/confirm flows should match each platform

The web still uses `window.confirm` for feed deletion, credential clearing and
some account actions, while the Mac and Android use native alerts. A styled web
confirmation with a clear destructive action would improve trust and match the
rest of the interface. Preserve keyboard focus, Escape behavior and safe
defaults.

### B21: Accessibility gaps worth a focused audit

The app has good foundations: skip link, focus-visible styles, semantic menus,
keyboard navigation, reduced-motion handling and native accessibility labels.
The remaining high-value checks are dynamic front-page updates, virtualized
list announcements, toolbar overflow at large text, context-menu focus return,
Mac WebView accessibility, and Android TalkBack through inline article swipes.
No blanket accessibility claim is made by this review.

### B22: macOS visual polish should stay restrained

The native app already has the right materials and three-column structure.
Useful next touches are calmer sync-state transitions, consistent relative
timestamps, a more informative front-page masthead, and clearer selected-row
separation in dark mode. Avoid adding decorative gradients, excessive
transparency or gratuitous animation to a reading application.

## Missing features and daily conveniences

### F1: Shared reading text size

Web typography controls theme, measure and font but not size. Android has local
text zoom and Mac has window zoom, but there is no synced reading-size setting.
Add a bounded scale to the shared settings schema, preserve per-feed
overrides, apply it to both the header and content frame, and test 200% text on
all clients. This is a schema change and should be designed once, not added as
three incompatible local settings.

### F2: Focus mode

Offer a reversible focus mode that hides the sidebar/list chrome while reading
and restores the previous layout on Escape. Keep Back, article actions and a
visible way out. On Mac, use the existing independent-window model rather than
opening a special window. Respect reduced motion and preserve reading position.

### F3: Better catch-up commands

The command palette is a strong foundation. Add clearly named commands such as
"Open oldest unread", "Open a random unread article" and "Jump to next feed with
unread articles". Define deterministic behavior for empty lists, filtered
views and pagination. These are more useful than adding more toolbar buttons.

### F4: Per-feed controls at the point of reading

The reader already has per-feed typography. A compact feed menu could expose
cadence, mute, refresh and open feed settings without a trip to Manage feeds.
Keep destructive actions behind confirmation and show current state.

### F5: Explicit labels in article actions

The API supports native labels, but the web reader/list actions do not expose
label membership. Add a label submenu or popover with clear selected states,
optimistic feedback and Undo. Coordinate with the rule editor so labels remain
one shared concept.

### F6: Mark-through parity on native clients

The web has Mark the rest read and Mark read up to here. Mac and Android do
not expose equivalent range actions. Add them with an exact scope preview and
confirmation. Preserve the rule that later arrivals stay unread.

### F7: Reading-time estimate and progress

Show an estimated reading time only when its basis is explicit. Prefer a
server-computed sanitized word count or a clearly labelled estimate over a
misleading excerpt-based number. A subtle progress indicator can help long
articles, but it must not add another scrolling container.

### F8: Better onboarding progress and recovery

`web/src/Onboarding.tsx:127` disables Continue while feed volume is measured,
with up to eight 2.5-second polls. Show which feeds are still being checked,
allow continuing without the optional cadence recommendation, and never make
a slow feed block setup. Keep the firehose recommendation available later in
Manage feeds.

### F9: Feed management filter

With many subscriptions, Manage feeds needs a filter for title, URL, folder and
failing health. Preserve the existing compact rows and folder organization.
This is a small, high-frequency productivity feature.

### F10: A real notification center on macOS

Mac has Activity but no Notifications surface equivalent to the web. Add a
focused view for held, delivered, failed and withheld notifications, including
Cancel for held items and the post-restore release action. Reuse the existing
service semantics rather than creating a separate delivery model.

## Novel and delightful ideas

### N1: A morning paper colophon

At the end of the Front page, add an optional quiet colophon: number of sources,
reading time, top authors and how many stories were opened. Keep it local and
private, with no streaks or guilt mechanics. A "Start from the top" action is
more useful than a reset that erases reading state.

### N2: Coverage paths

When a story has several sources, show a small source-diversity path or
sequence instead of only an expandable list. Let the reader move through
coverage without losing their place. Preserve the distinction between feed
count and independent reporting.

### N3: Quiet refresh

The front page already avoids reordering during a visit. Make that feel
intentional with a subtle "3 new stories" badge and a single Apply action,
rather than a spinner or an intrusive banner. Keep keyboard access and screen
reader announcements.

### N4: Reading queue as a time budget

Let the user choose "I have 10 minutes" and assemble a queue from unread
articles using estimated reading time. This should be a transient view, not a
new persistent shelf or an algorithmic ranking black box.

### N5: Publisher-aware article themes

Per-feed typography is already present. A small gallery of tasteful reading
presets could make it discoverable: Newsprint, Screen, Paper and E-ink. Keep
contrast and measure constraints, and preview changes before saving.

### N6: Shareable source collections

Export a folder or front-page selection as an OPML subset or a readable HTML
digest. Keep private-feed credentials out, require explicit confirmation, and
make the output match Earnest's visual quality.

### N7: Local reading history timeline

An optional, device-local "Previously read" timeline grouped by day could make
the archive useful without turning Done into a dumping ground. Provide clear
retention controls and never sync private history as a surprise.

## Explicit deferrals and non-findings

- The Android HTTPS-only origin check is not a general plain-HTTP support bug:
  `EarnestApi` requires an HTTPS server origin and the Android network security
  config forbids cleartext. A split deployment with an HTTPS app origin and an
  HTTP content origin would still fail in the reader, but enabling that safely
  needs an explicit product/security decision, not a blanket cleartext change.
- The black right half in some headless phone screenshots was not reproducible
  in DOM geometry or a direct iframe capture and is not treated as a web bug.
- The server's full-window front-page ranking is intentional. Do not optimize
  it by silently ranking only the newest N entries.
- The atomic range-mark design is intentional. Do not split large operations
  into non-atomic chunks merely to reduce lock time.
- Agent-triggered paid summaries remain a policy question, not an authorized
  fix. Removing an existing capability or adding a new scope needs an owner
  decision.
- Existing duplicates from redirect aliases are not automatically merged.
  Any cleanup migration needs a separate data-safety review.
- Real-provider LLM calls, production restore/update, physical Android devices,
  TalkBack, VoiceOver and Instruments performance traces were not performed.

## Suggested implementation order

1. B0 Mac sync snapshot reads.
2. B1 image layout stability.
2. B2 URL-less original actions.
3. B3 bounded Android article cache.
4. B10 signed-URL reuse.
5. B13 search match highlighting.
6. B9 expired-session recovery.
7. B7 intermediate responsive reader.
8. B6 session-write throttling after expiry tests establish semantics.
9. B4 bounded Activity/Notifications, followed by B5/B8 measurement work.
10. F1, F2 and the native parity features after the correctness/performance
    work is stable.

Each implementation should land as its own focused branch and PR, with a
regression test for defects, relevant platform checks, actual review feedback
and a merge only after the repository's stopping criteria are met.

## Execution addendum

- LongCat returned HTTP 429 for all three review jobs. The free DeepSeek
  fallbacks produced no report after more than nine minutes and were stopped.
  No helper report is claimed; the native findings above come from direct
  source review, tests and the runtime sample.
- The macOS Debug app built successfully and EarnestKit passed 153 tests.
  GUI inspection was unavailable because the shared desktop lock was held by
  another agent. The app was launched only for the bounded runtime sample and
  then stopped.
- The first Android gate failed before compilation because `ANDROID_HOME` was
  unset. It was rerun in the isolated worktree with the installed SDK path.
- The first combined Postgres-backed Go run was invalidated by test/build
  interference in the shared checkout: web assets were being staged while Go
  compiled, and the service package hit its ten-minute timeout while creating
  a migrated test template under heavy concurrent native builds. The scratch
  database was subsequently tuned for disposable-test durability and the
  service/store suites were rerun in isolation. These failures are not
  reported as product passes.
- The isolated service/store rerun passed: `internal/service` in 223 seconds
  and `internal/store` in 11 seconds with the race detector. The complete
  Android core/app unit tests, debug assembly and lint also passed in 7m15s.
- A later complete Postgres-backed `go test -race -count=1 ./...` run passed,
  as did gofmt, `go vet`, backup tests and all 44 Python build/packaging tests.
- Implementation started after this document: B0 is PR #237, B1 is PR #239 and
  B3 is PR #245. B2 was implemented independently in this review as PR #244,
  then closed without merging because equivalent work landed concurrently in
  #234. The B1 browser recheck measured zero movement of
  the story's top coordinate and reduced total page CLS to 0.0044; the small
  remainder comes from the existing sidebar sync label changing width.
