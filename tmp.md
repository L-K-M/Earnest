# Earnest review, 2026-12-01 (stingray)

Baseline: `origin/main` at `9aa23dc9`. Method: read the implementation in a
clean worktree at that commit, run the web client against a scratch server with
six real feeds, inspect the live layout at 1440 px, 900 px, 760 px and a narrow
window, and dispatch one read-only LongCat review of the macOS client. A
concurrent review in this shared worktree left a thorough note; its claims were
re-checked against `origin/main` where they are listed below, and its wording is
not copied.

The repository already carries a large, honest review history. This review does
not replace it. Read these first:

- `docs/plans/2026-11-10-review/backlog.md`: 134 historical items, 92 still open.
- `docs/plans/2026-11-10-review/findings.md`: verified fixes and deferrals.
- `docs/plans/2026-11-11-review/findings.md`: the continuation batch.

Items marked **verified** were traced in the code at the baseline or observed in
the running app. Items marked **candidate** are code-reading claims I did not
independently reproduce. Nothing here is an instruction to implement; the
prioritized list at the end is the shovel-ready subset.

## Summary

The product is unusually complete: a real sync model with test vectors, a
governed agent surface, three clients, a sandboxed article frame and a broad
settings surface. The remaining work is polish, small correctness fixes and a
handful of delightful features, not architectural change.

The strongest themes:

1. **Small correctness edges are still open.** A single-entry fetch drops the
   blurb that list fetches return, both settings number fields can save `NaN`,
   and the reader offers "Open original" for entries with no URL.
2. **A few hot paths write or scan more than they need to.** Every authenticated
   request rewrites the session row, `SyncClient.state` scans the whole pending
   outbox per visible row, and the outbound host-limiter map never evicts.
3. **The web layout is good at 1440 px and squeezed between 760 px and 1099 px.**
   The reader stays beside the list down to 759 px, so a laptop gets a narrow
   column.
4. **The command palette, search results and session end are the best places
   for delight.** They already have the infrastructure; the additions are small.

## Correctness

**C1. A single-entry fetch omits its blurb. Verified by code.**

`internal/service/entries.go` attaches blurbs in the list path and in
`getByIDs`, but `Service.Entry` (the `GET /v1/entries/{id}` handler) attaches
only thumbnails. A notification or deep link that opens an article directly
returns `blurb: null` even when a current blurb exists for that content hash.

**C2. Clearing a settings number field saves `NaN`. Verified by code.**

`web/src/Settings.tsx` reads `e.target.valueAsNumber` for both
`today_decay_days` and `measure` with no finite check. An empty number input
yields `NaN`, which JSON-serialises to `null`; the server rejects it. The
onboarding screen already guards the same field with `Number.isFinite`, so the
settings form is the odd one out.

**C3. "Open original" is offered for entries with no URL. Verified by code.**

The reader toolbar anchor (`web/src/ArticleReader.tsx:99`), the article title
link (`ArticleReader.tsx:106`), the row context menu (`web/src/River.tsx:274`),
the `v` shortcut (`River.tsx:308`), the copy-link action and the palette
command (`web/src/App.tsx:567`) all use `entry.url` unconditionally. The store
coalesces a missing URL to `''`, so these open a blank tab or a dead link. The
fix is to treat an empty URL as "no original" in all six places.

**C4. The reader refetches its signed content URL on every open. Verified by
code; not measured.**

`web/src/ArticleReader.tsx` sets `gcTime: 0` on the content query, so the signed
URL is discarded on unmount and fetched again on the next open. Signed URLs have
a lifetime, so an expiry-checked cache would remove a request per article open.

**C5. An expired session surfaces as scattered request errors. Verified by
code.**

`web/src/request.ts` throws `RequestError(status)` with no 401 handling. The app
handles 401 in login and logout, but a background query or mutation that starts
after the session ends shows a generic failure banner rather than returning to
the sign-in screen. The service worker's 401 purge does not navigate either.

**C6. `lastVisit` is only written on `pagehide`. Verified by code.**

`web/src/App.tsx` saves `earnest.lastVisit` only from a `pagehide` listener. A
killed tab leaves a stale timestamp, which the agent-changes `since` uses.

**C7. Wrong-method requests return 404 instead of 405. Candidate, protocol
polish.** `internal/api/api.go` mounts a `/v1/` catch-all that answers 404 for
every unknown path, including a known path with the wrong method.

**C8. A literal `<!DOCTYPE` in article text rejects a feed. Candidate from the
backlog.** `internal/feed/charset.go` scans the whole document for `<!DOCTYPE`
and `<!ENTITY`; real prolog DTD attacks are the target, but a literal in content
is rejected too.

## Performance

**P1. `SyncClient.state` scans the whole pending outbox per visible row.
Verified by code.**

`web/src/sync/client.ts:449` loops over `this.pending` for every call, and the
river calls `actions.state(entry)` once per rendered row (`web/src/River.tsx`)
plus again for the unread count. With a large backlog of queued writes this is
O(rows x pending). A per-entry index of pending operations would make it O(1).

**P2. Every authenticated request rewrites the session row. Verified by code.**

`internal/service/session.go` `ResolveSession` issues an `UPDATE` that refreshes
`expires_at` on every call, including GETs and SSE heartbeats. A last-write
threshold, as the token path already uses (`internal/service/token.go`), would
turn most reads into reads. The throttle must preserve sliding expiry: a session
used after a long gap still has to extend, so the condition has to be based on
the last write, not on the remaining life alone.

**P3. The outbound host-limiter map never evicts. Verified by code.**

`internal/outbound/outbound.go` `acquire` inserts one limiter per host into
`c.hosts` and nothing ever deletes an entry. At 1,000 feeds across many hosts
this grows for the process lifetime. Safe eviction must not drop an active
limiter.

**P4. Android's opened-article cache and agent-change history are unbounded.
Candidate from the backlog.** `AppViewModel.openEntry` stores every opened
article's HTML with no eviction, and `SessionCache` stores the full agent-change
history as one JSON string.

**P5. Mac and Android Activity screens page the entire history. Candidate from
the backlog.** `clients/mac/EarnestKit/Sources/EarnestKit/API.swift` and the
Android equivalent loop until the history is exhausted on every refresh.

**P6. The JSON Feed parser buffers every item before decoding. Candidate from
the backlog.** `internal/feed/jsonfeed.go` accumulates every raw item and decodes
them in a second pass.

**P7. Gemini Embed sends one request per input text. Candidate from the
backlog.** `internal/llm/gemini.go` loops over `req.Texts`; the batch endpoint
is unused.

**P8. `semantic_queries` grows without bound per unique search. Candidate from
the backlog.** `internal/service/semantic.go` caches every distinct description
forever; no TTL or LRU.

**P9. Ask loads full source text per fused candidate. Candidate from the
backlog.** `internal/service/ask.go` issues one content query per fused
candidate in a loop.

**P10. `pipelinePending` sweeps the entries table per pass. Candidate from the
backlog.** `internal/store/embed_pipeline.go` runs a NOT EXISTS-filtered scan
with a LATERAL contents lookup per entry; there is no pending-work table.

**P11. Android builds a fresh OkHttpClient per API instance. Candidate from the
backlog.** Each `EarnestApi` construction creates a new connection pool.

**P12. Android recomputes river membership and re-parses raw JSON on the UI
thread. Candidate from the backlog.** `River.fields()` parses each
subscription/mute JSON on every `contains()` check.

**P13. The image proxy buffers whole images. Accepted, but the response omits
`Referrer-Policy`.** `internal/imageproxy/imageproxy.go` sets `Cache-Control`,
`ETag` and `Content-Type` but no `Referrer-Policy`, unlike `/content/` and
`/v1/`. Buffering is deliberate for hashing and caching; the missing header is a
one-line defense-in-depth fix.

## Web accessibility

**W1. Light theme green fails AA contrast. Verified by computation.**

`web/src/style.css` sets `--green: #428e87` at the baseline. `.front-read` uses
it for the small "Read" label. On the white card the ratio is 3.85:1, below the
4.5:1 AA threshold for 13 px text. `#2f7a74` gives 5.05:1 on white and 4.67:1 on
the paper background, and stays in the same family. A concurrent branch already
carries this fix; it is listed here so the record is complete.

**W2. Mobile layout has no level-one heading. Verified by code.**

The only `h1` is the brand lockup in `web/src/Brand.tsx`. Below 1099 px the
sidebar moves into a closed `dialog`, so the `h1` leaves the accessibility tree.
The top bar's title is a `p` (`web/src/App.tsx:698`). Changing the top bar title
to an `h1` gives the mobile layout a heading without affecting desktop. A
concurrent branch carries this fix too.

**W3. Sidebar resize handle is outside every landmark. Candidate from the
concurrent notes.** `.navigation-pane` is a plain `div` containing the `nav` and
the focusable `ResizeHandle`; the handle is not inside a landmark.

## Missing features

**F1. Command palette reading commands.** "Jump to oldest unread", "open a
random unread article" and "one from your Kept shelf" are absent. The palette
already has fuzzy search, groups and key hints, so these are small additions
with a large delight-to-effort ratio.

**F2. Assign labels to an article from the web client.** The API exists
(`PUT/DELETE /v1/labels/{id}/entries/{entry_id}`) but no web screen calls it;
labels arrive only from rules, agents or import.

**F3. Search snippets do not mark their matches.** The server builds snippets
with `StartSel=""/StopSel=""` (`internal/service/search.go`) and the client
renders them as plain text (`web/src/search/Search.tsx`). Client-side term
highlighting would make results scannable.

**F4. Reading time on river rows.** No content-length field in the API schema
and no formatter; the research sketch's "twenty minutes" box is absent.

**F5. Enclosures are parsed but never shown.** Podcast and audio enclosures are
stored but no client renders them. A reader audio player would be a genuinely
novel addition for an RSS reader.

**F6. Only the latest edition is reachable.** `service.editionByID` exists but
the API exposes no list route, so past weekly editions are unreachable.

**F7. Agent briefs live inside the Today river.** Briefs are `<details>` rows
nested in the list rather than a surface of their own.

**F8. Bulk triage on native clients.** The web has "mark the rest read"; Mac and
Android do not.

**F9. Verified citations cannot highlight in the article frame.** The summary
panel says highlighting is unavailable; the frame protocol carries only height
and keys.

**F10. Focus mode and text-to-speech.** Share shipped; focus mode and TTS are
still absent.

**F11. Manage feeds has no filter.** `web/src/FeedSettings.tsx` maps every
subscription grouped only by folder, with no filter input; the mutes list has
one, the subscription list does not.

**F12. The dyslexia-friendly choice has no preview.** `web/src/Settings.tsx`
offers a plain select with no specimen; the article reader applies typography
only after saving. The chosen face is Verdana with extra letter and word
spacing, not a dedicated dyslexia typeface.

**F13. The session end has no reset and no real reading count.** It reports
seen/Done/Later/Keep action counts but no count of articles actually opened, and
no "start again from the top".

**F14. Unread counts cover feeds but not folders or labels.** The sidebar sums a
folder total client-side; label rows carry no count.

**F15. River mode shows no per-feed unread signal.** Counts are requested only
in unread-count mode.

**F16. The reader has no font-size control.** The Typography fieldset offers
theme, measure and font only; the schema has no font-size field.

**F17. Android Edition is a flat list.** No per-feed grouping, unlike the web.

## Visual and layout

**L1. The reader pane is squeezed between 760 px and 1099 px. Verified live.**

At 1440 px the reader is about 863 px wide; at 900 px it is about 534 px; at
760 px it is about 394 px, because the two-column `.panes` grid persists down to
759 px. The 1099 px drawer only hides the sidebar; it does not give the reader
the full width earlier. This is the layout issue most likely to be noticed on a
laptop.

**L2. The sidebar cannot collapse on desktop.** Fixed at 15.5 rem with no
control; only below 1099 px does it become a drawer.

**L3. Feed health timestamps are absolute and timezone-dependent.** The river
uses relative ages; the feed health line uses `toLocaleString`.

**L4. Watch rules print raw ISO timestamps.** `web/src/rules/Rules.tsx` renders
`last_match_at` as RFC 3339.

**L5. Destructive actions use native `window.confirm`.** Folder delete,
unsubscribe and clear-credentials in the web client use the browser dialog
rather than the styled dialog.

**L6. Android empty and swipe states are rough.** Untitled rows render blank and
the swipe snaps back without animation.

**L7. The Android Activity screen is blank on empty or error.** The model
swallows failures with `getOrNull()`.

**L8. The reader toolbar collapses to icon-only buttons at 900 px.** Verified
live: Back, Done, Mark unread, Open original, Copy link, Share and Typography
lose their text labels. The labels are useful; a breakpoint that keeps the most
important ones would read better.

## Aesthetics and the high-value macOS app

The Mac client is already native in the right ways: SwiftUI sidebar, per-window
state, a palette, a real reader, Share and Find. The gap to "high-value macOS
app" is not structure, it is a set of native finishes and a few signature
delights:

**A1. Native window and sidebar finish.** The sidebar uses `.listStyle(.sidebar)`
and the window has a navigation title, subtitle and toolbar, but there is no
vibrancy control, no unified title-and-toolbar appearance and no window
background material. A subtle material and a toolbar that carries the page title
and sync status would lift the whole app. Design task, not a defect.

**A2. A macOS widget.** The Android app has a home-screen widget; macOS has no
Notification Center widget for today's headlines. It would reuse the front-page
API and is the kind of feature that makes a reader feel established.

**A3. Reader focus mode.** Dim the chrome and center the column, with the
article's own theme. The web reader has the typography and theme machinery
already; the Mac reader is the place this would feel most at home.

**A4. Native sharing and Quick Note.** The Mac reader has Share; a Share menu
extension or a "Save to Earnest" action would connect the reader to the rest of
the Mac. Scope and privacy need care.

**A5. Empty states as design objects.** The web already has witty empty copy and
`ContentUnavailableView` appears in the Mac feeds list. The Mac and Android
empty states are otherwise plain; a consistent illustration and one clear action
would make the apps feel finished.

**A6. Motion with restraint.** The web has a mobile page-turn flourish; the Mac
reader could use a similarly quiet transition when opening an article. Keep it
under 200 ms and respect reduced motion.

**A7. The dyslexia face is Verdana.** Both the web content origin
(`internal/web/content.go`) and `ReaderStyle.swift` use Verdana/Arial with
letter and word spacing. That is a reasonable low-risk choice, but it is not a
dedicated dyslexia typeface; a bundled open-licensed face would be a genuine
improvement.

**A8. The Mac sidebar foot is a good pattern.** `SyncStatusView` shows transfer,
pending and last-synced state with a 30 s timeline. The web sidebar foot says
only "Reading actions synced"; it could show the same richness.

## Novel, cool and quirky ideas

**N1. "Inbox zero" for a feed, with a name.** When a view reaches its end, show
a caught-up state that names the feeds that published during the session and the
time it took. The quirky part is the colophon.

**N2. A reading streak that is not a guilt trip.** The session end could show a
quiet streak count and a "read on" note, never a red badge.

**N3. "One from your Kept shelf".** At the session end, offer a random kept
article as a deliberate reread. Pure delight, tiny code.

**N4. A "surprise me" random unread article.** The palette command from F1,
framed as a way to rediscover an old subscription.

**N5. Reading-time budget.** The research sketch's "twenty minutes" box: a
session goal that stops with a plain statement, not a notification.

**N6. Podcast enclosures with a native audio player.** F5 with a player in the
reader and, on Mac, Now Playing integration.

**N7. A "briefing" surface for agents.** The agent's morning brief as its own
panel with a reproducible prompt and a dry run, instead of a row in the river.

**N8. Per-feed "quiet hours".** A feed that posts constantly could be silenced
for a window without unsubscribing. Real product idea, needs a policy decision.

**N9. A "reply to this article" draft.** For newsletters, a mailto draft or a
saved note. Scope and privacy need care.

**N10. Print and export.** A "Save as PDF" or clean print of an article, and an
OPML export of a folder, are small and useful.

## Prioritized, shovel-ready list

Ordered by value divided by risk and effort. Each is small enough for a focused
PR and a fast review. Items marked "concurrent" have a branch or PR from another
agent in this shared task; I did not start them.

| # | Area | Change | Effort | Risk | Notes |
| --- | --- | --- | --- | --- | --- |
| 1 | Backend | Add `Referrer-Policy` to the image proxy | trivial | trivial | P13/G3; merged in #246 |
| 2 | Backend | Throttle session expiry writes | medium | medium | P2; merged in #252 |
| 3 | Web | Highlight search snippet terms | small | low | F3; merged in #275 |
| 4 | Web | Guard settings number fields against `NaN` | trivial | low | C2 |
| 5 | Web | Give the mobile top bar an `h1` | trivial | trivial | W2; concurrent |
| 6 | Web | Fix `--green` light contrast | trivial | trivial | W1; concurrent |
| 7 | Backend | Attach blurbs in `Service.Entry` | trivial | low | C1; concurrent |
| 8 | Web | Treat an empty article URL as "no original" | small | low | C3; concurrent |
| 9 | Web | Require a selected row for single-key actions | small | low | B6-6; concurrent |
| 10 | Web | Palette: jump to oldest unread | small | low | F1, N4 |
| 11 | Web | Palette: open a random unread article | small | low | F1, N4 |
| 12 | Web | Session end: one from your Kept shelf | small | low | N3 |
| 13 | Web | Manage feeds quick filter | small | low | F11 |
| 14 | Web | Dyslexia font preview | small | low | F12 |
| 15 | Web | Relative feed-health timestamps | small | low | L3; concurrent |
| 16 | Web | Collapse the desktop sidebar | medium | low | L2 |
| 17 | Web | Reader pane full width below 1099 px | medium | low | L1 |
| 18 | Web | Styled confirm dialogs | medium | low | L5 |
| 19 | Web | Assign labels to an article | medium | medium | F2 |
| 20 | Backend | Bound the outbound host limiter | medium | medium | P3 |
| 21 | Web | Cache the signed content URL by expiry | medium | medium | C4 |
| 22 | Web | Return the reader to sign-in on a 401 | medium | medium | C5 |
| 23 | Web | Persist `lastVisit` periodically | trivial | low | C6 |

## Deferred, or needing a product decision

- Agent summary authorization and spending policy (backlog S1-2, S10-2).
- Bounded summary excerpts with citation and cache versioning (S10-2).
- Large atomic range performance (S3-1); measure before redesigning.
- Focus mode, text-to-speech and per-feed quiet hours: good ideas, but each
  needs a design decision before implementation.
- Native bulk triage and rules/Ask surfaces: larger native work, better as its
  own task.
- A dedicated dyslexia typeface: licensing and bundling decision.

## Validation gaps

- The live web audit covers the default light theme at 1440 px, 900 px, 760 px
  and a narrow 574 px window. It does not cover the Mac and Android clients at
  runtime, screen readers, or physical devices. Safari's minimum window width
  prevented a true 390 px capture.
- The performance items are code-reading claims. I did not run a load test or a
  query-plan benchmark.
- The scratch server used a disposable database and six public feeds. No real
  user data, no LLM pipeline and no push delivery were exercised.
- One read-only LongCat review of the macOS client completed. It confirmed the
  unbounded all-articles fetch and per-window refetch (P5/R5) and found no
  defect beyond the recorded backlog; it cleared the reader sandbox, settings
  models, API transport, sync merge and login paths.
