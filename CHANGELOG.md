# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- Send articles from the web reader to Karakeep or Hister, with encrypted
  server-side tokens, a default Karakeep list and a default Hister label in
  Settings. See `docs/article-integrations.md`.
- Web folder context menus offer Rename folder, Add feed and New subfolder.
- Press `u` to mark the open or selected web article unread and `c` to close
  the reader. With single-key shortcuts on, the toolbar uses its spare room to
  show `j` and `k` for the next or previous article in a list and `?` for
  every shortcut.
- The Android reader finds text in an article with match counts and
  steps, zooms its text from 80% to 200% with a device-local setting,
  and says so when it shows a cached copy of an article.
- The Android Feeds screen imports and exports OPML subscriptions. The
  import reports each outline's outcome and the export writes the
  account's subscriptions to a picked file.
- The Android Feeds screen groups subscriptions by folder and shows a
  failing feed's fetch error with the time of its last attempt.
- Android row and reader actions undo: Later, Done, Keep, Unkeep and Mark
  unread name themselves in an undo snackbar that writes back the
  registers they changed and leaves alone one changed since, and a
  cadence change offers the same: its undo leaves alone one a later
  change replaced. Mark unread returns a read article to unread
  and clears Done with it; scrolling never reverses it, only opening the
  article reads it again. The reader header gained Copy link and Share
  for the entry URL.
- Swiping sideways on an open article in the Android app moves to the next
  or previous article of the list it was opened from, in the reader and in
  Read in feed.
- Context menus in the web client. Right-click, long-press or press
  Shift+F10 on Today, a folder or a feed for "Mark all as read", a
  refresh and its settings, or on an article for its reading actions and
  "Mark read up to here". Shift with a right click keeps the browser's
  menu.
- The Earnest logo in the web client's sidebar goes to Today.
- The Android app shows feed icons and article thumbnails in article rows
  and feed icons in Feeds, loaded with the account's token and kept per
  account.
- The Mac app shows feed icons and article thumbnails in article rows and
  feed icons in Feeds, loaded with the account's token and kept per
  account. Article titles in the list now wrap to two lines as their row
  height assumes.
- The web article list shows each feed's icon and a thumbnail of the
  article's image. Earnest downloads and shrinks them when feeds and
  articles arrive and serves its own copies, so lists never contact
  publishers. Entries carry `thumbnail_url` and subscriptions `icon_url`,
  served by `GET /v1/entries/{id}/thumbnail` and
  `GET /v1/subscriptions/{id}/icon`.
- The web sidebar's feed list shows feed icons too. A thumbnail is
  fetched again when a publisher swaps an article's image without
  changing its text. Storing an icon or thumbnail now raises the
  subscription's or entry's revision with `subscription.updated` or
  `entry.updated`, and bootstrap carries `icon_url` and
  `thumbnail_url`, so sync clients pick them up.
- Import starred articles into Kept from another reader's Google Reader
  JSON export (FreshRSS, Inoreader, Google Takeout), with its labels, in
  Manage feeds, with `earnest entries import` or `POST /v1/kept:import`.
  Imported articles stay out of the river, never override articles or
  labels you removed, and are adopted by the feed's next fetch instead of
  duplicated. Upload limits are documented as 413 responses.
- The native API (`/v1`, OpenAPI, SSE hints), the Google Reader subset
  for NetNewsWire and Capy Reader, and `earnest serve` wiring it all.
- The agent surface: tokens bound to an audience, annotations and
  briefs, notifications with budgets and at-most-once delivery, the
  activity log with revert, triage, webhooks, the MCP server,
  `/llms.txt`, an agent skill and the `earnest` CLI. See
  `docs/agents.md`.
- Search, saved searches, mutes and deterministic rules with a dry run
  (`docs/rules.md`).
- The web client: a river that ends, unread mode, cadences, editions,
  keyboard triage, reader view in a sandboxed origin, offline reading,
  Web Push, and screens for agents, rules, search and settings.
- The optional LLM pipeline, off until configured: embeddings, story
  clustering, hybrid search, a classifier, watch rules, summaries with
  verified passages, editions, compiled rules and ask my feeds, all
  within hard monthly budgets (`docs/pipeline.md`).
- Mac and Android clients that run the shared sync vectors.
- Server foundation: the executable sync model with 35 shared test
  vectors (`docs/sync.md`), the full Postgres schema and migrations,
  users, sessions, app and agent tokens and the device flow, the
  outbound client with SSRF controls, feed parsing and OPML, the HTML
  sanitiser and full-text extraction, the fetcher, the service core for
  feeds, entries, state and sync, notification transports, metrics and
  backups. `docs/architecture.md` describes the layout.
- Decisions on licence, code reuse, the agent model and the round 9 sync
  and security gaps, in `docs/research/decisions.md`.
- Preliminary research: competitor survey, feature set, UX, tech stack
  (Go + Postgres/pgvector, provisional), API shape, LLM threat model and a
  staged build sequence — see `docs/research/` (#1, merged from
  BigBoyDevBox/Earnest).
- Deployment scaffold: `earnest` Go binary (healthcheck + build version only),
  multi-stage `Dockerfile`, `compose.yaml` (Postgres 18 + pgvector),
  `update.sh`, `Makefile`, `scripts/build.sh`, `scripts/release.sh`
  (tag-only), CI, image verification and automated PR review.
- The Mac sidebar lists your subscriptions in their folders, with icons
  and, in unread-count mode, counts. Select a feed or a folder to read only
  its articles, as on the web and Android; the palette opens them by name.

### Changed

- The front page loads its entries, excerpts and feature images in batches
  instead of one query per story, so a refresh costs a handful of queries
  rather than several per story.
- The Android app stores its offline cache one article, state and feed
  object per row and saves only the rows an action changed. Marking an
  article read used to rewrite the whole cache, over 20 MB on a large
  account. The first launch after the update converts the existing
  cache once, keeping unsent actions.

### Fixed

- Opening an article from search, Ask, notifications, citations or
  "More like this" marks it read, matching the river, the front page and the
  native apps. Browsing a list still never marks anything read.
- The Mac front page's feature image fills its frame instead of letterboxing
  inside it, matching the web client's newspaper crop.
- The Android home-screen widget renders instead of saying it can't show
  content.
- When the Android app cannot restore its account cache, it says so
  instead of reporting that sign-in is still in progress, and the error
  banner's Refresh, like any refresh, retries the restore.
- Android article text follows the system font size, Back closes the drawer
  instead of the app, healthy feeds no longer report a failed fetch, and
  Articles on a wide screen opens with the reader pane beside the list.
- `feed.failing` webhooks fire once when a subscribed feed turns failing.
  After the feed recovers, the next failure queues a new delivery even if
  the previous one is still pending.
- Webhook signatures, and secrets in feed URLs such as `?token=`, no longer
  travel over plain HTTP to hosts outside `EARNEST_OUTBOUND_ALLOW_PRIVATE`.
  On upgrade, such feeds stop refreshing, and such webhooks are disabled
  after five failed deliveries, which discards their pending ones. Use
  HTTPS, or list the exact `host:port` and restart.
- Settings refuse an integration or ntfy token, or a webhook, for a plain
  HTTP host that couldn't receive it, instead of failing when it is used.
- A redirect, discovered feed link or stored redirect to a look-alike
  international domain, such as `wİki.test` for `wiki.test`, no longer
  receives the original site's password, headers or token. Two Unicode
  spellings of one domain now need their own credentials.
- Feed discovery on an international domain, such as `wİki.test`, finds
  that site's feeds instead of those of a look-alike such as `wiki.test`.
- A request the client abandons, for example by navigating away, no longer
  logs "API operation failed" as an error; it logs at debug.
- Credentials work over plain HTTP again for loopback and for exact hosts
  in `EARNEST_OUTBOUND_ALLOW_PRIVATE`, such as `hister:8080`. Other HTTP
  destinations still need HTTPS, and an LLM provider with a blocked key
  disables its features instead of stopping the server.
- Android can take an article out of Later. Later now toggles in the
  reader bar, and the reader and row menus offer "Remove from Later", with
  Undo. Before, once the undo notice expired the only way out was Done.
- Android's Read in feed shows expanded articles in full, without pages,
  returns to about your place in them after folding and rotation, and offers
  Reload article if the renderer stops.
- Rotating an Android device, or Android restoring the app, no longer marks
  the open article read again, so an article you marked unread stays unread
  until you open it. A link or notification no longer reopens its article
  after a rotation either, and tapping the same link again now opens it
  again.
- Mark unread holds while an article is still opening, on Android, Mac and
  the web. On the Mac it also holds through Load Images and retries, until
  you open the article again.
- Scrolling an Android list no longer marks articles read, so scrolling
  down and back up keeps their unread dots. As on the web, only opening an
  article, in the reader or by expanding it in Read in feed, marks it read.
- Atom entries that carry only an update date use it as their first
  publication date. An old backlog stays out of Today and daily volume,
  and later edits keep the date first recorded.
- New entries fetched together receive sequences in publisher-date order,
  so newest-first lists no longer reverse a newest-first feed batch.
- Reading actions on the web no longer freeze a large account. Every save
  rewrote the whole local copy of the account in IndexedDB: with 210,000
  articles, pressing a key such as Later blocked the page for about three
  seconds. Saves now write only the records that changed, and the existing
  copy moves to the new layout on first load with queued actions kept.
- The web reader hides the iframe's blank document between articles, and
  article error pages use the reading theme rather than a white background.
- Web article titles open the original article in a new tab.
- Article images whose `srcset` URLs contain commas, as on Hackaday, load
  instead of leaving a blank gap and then a broken image. Articles already
  stored with a damaged list show their regular image.
- Article rows on the web, Mac and Android keep their height when an article
  is read. Each row reserves the lines its semibold unread title needs, so
  the narrower read title no longer shortens the row and moves the rows
  below it. On the web the unread dot hangs in the row's left margin, as on
  the Mac, so a title no longer moves sideways when it is read.
- Feed cache lifetimes now follow observed posting cadence instead of allowing
  a publisher's long `max-age` to stall busy feeds for days. Cadence survives
  unchanged responses and restarts; cache hints are capped at twice the
  posting interval, with a configurable 48-hour ceiling and a one-hour
  fallback. Error backoff and explicit retry delays remain separate.

- Full-text search and Ask my feeds look up matches in the search index
  instead of testing every article in the account: a selective search of
  210,000 articles drops from about a second to a few milliseconds.
- A feed's malformed icon or thumbnail metadata no longer drops the
  entries it arrives with. The Android media loader shares one HTTP
  client across a list's image loads, refuses oversized bodies before
  caching them, and no longer recomposes every image on each state
  change.
- "Mark all as read" and "Mark the rest read" on Today in the web client
  leave muted feeds alone, as the Today list already does. Subscriptions
  in the API now carry `muted`, which the sync feed already reported.
- In a web list, `j` or the down arrow on the last loaded article loads the
  next page and moves into it, also from an open article, instead of
  stopping until you click "More articles".
- The web article list keeps its place while it is open. When the offline
  worker first takes over the tab, or the tab regains focus, every query
  is read again; the list no longer blanks and restarts from a saved
  position it had itself just advanced past the open article.
- The web article frame binds its page's messages to the load that
  asked for them with a per-load token, ignores keys typed into a form
  control inside an article, and starts every article unsized instead
  of keeping the previous one's height.
- Android article rows show when the article was published, falling back to
  when Earnest first saw it, like the reader and the other clients. Rows of
  an imported backlog no longer all say "now".
- The Android app remembers its section and open Settings screen across
  rotation and process death, like the open article already did, so the
  reader no longer reopens on Today after a configuration change.
- The web reader scrolls an article in one place. The article frame now
  takes the article's height instead of the pane's, so Space, Page Down
  and the arrow keys move through the whole article, also after a click
  inside it.
- Manage feeds says "about 1 post a day" rather than "1 posts a day", and
  web Settings and onboarding call the Today decay "Days Today feeds stay in
  the river" instead of "River retention in days", which read like deleting
  articles.
- Titles that a feed escaped twice, such as The Verge's
  "Pomera&#8217;s", now show the character instead of the reference.
  Earnest's identity for items without a GUID or link is unchanged, so
  no article is stored twice.
- A feed that lists two items under one identity, such as a WordPress
  comments feed, no longer stops `earnest serve`: comments on one post
  keep distinct identities, a repeated item is stored once, and data the
  server refuses is recorded as that feed's failure.
- A Front page that shows no stories, as on first run before the first
  fetches finish, takes new coverage as it arrives on the web, Mac and
  Android instead of waiting behind "New coverage available".
- The Android front page no longer flashes "Agent changes could not be
  refreshed" for a few seconds when the app starts or a background sync
  lands during a refresh. The warning now waits for the refresh to
  finish and appears only if it fails, for example while the server is
  unreachable.
- RSS authors written as `staff@example.com (Jane Doe)` or
  `Jane Doe <jane@example.com>` show as Jane Doe in lists and the reader.

### Changed

- JSON reads from the API, the OpenAPI document and Google Reader are
  gzip-compressed for clients that accept it. Sync pages, article lists and
  subscription lists shrink about 8 to 30 times.
- The Android app is redesigned in Material 3 Expressive: collapsing serif
  titles, a Saved destination for Kept, Later and Done, reader actions in
  thumb reach, pull to refresh, grouped Feeds with a pace menu, and rebuilt
  drawer, Search, Settings, Connect and widget. See `docs/android-design.md`.
- The web, Android and Mac clients take their colours from the app icon:
  each place has its own tone (orange Today, blue Edition, amber Later,
  plum Kept, green Done), unread dots are orange, selection is a warm
  cream, feed marks use the icon's colours, and the sign-in screens carry
  a ribbon of them. Android no longer shows Material's stock lavender.
  Article text stays neutral and e-ink stays black and white. See
  `media-sources/README.md`.
- The web client gives every view a URL: lists, open articles, searches,
  rules, notifications, feed management and settings survive refresh,
  Back and Forward, and can be bookmarked. Rows are links, `j`/`k` open
  the next article while reading, deliberate actions offer an undo
  (`z`), and narrow screens get a drawer and a single-pane reader.
  Fingerprinted web assets are served precompressed (Brotli or gzip).
- The Mac client now requires macOS 26 and follows Mac conventions:
  Settings in its own window, toolbar search with saved searches in the
  sidebar, a full menu bar, undoable reading actions, context menus,
  OPML import and export, find and zoom in the reader, and a clearer
  sign-in. See `docs/mac.md`.
- Research, round 9 review: step 0 now requires self-hosted ntfy and an
  allowlist enforced outside the agent; two factual errors fixed; sync
  and security gaps recorded as open in `api.md` and `llm.md` (#2).
