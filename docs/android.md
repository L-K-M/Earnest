# Android client

## Build and install

Install JDK 21 and the Android SDK, including platform `android-37.0`, build
tools `36.1.0` and platform tools. Set `ANDROID_HOME` to the SDK directory.
From the repository root:

```sh
scripts/build.sh android --install
```

This stages `dist/earnest-debug.apk` and installs it to a connected device using
`adb install -r`. The script finds `adb` in the detected SDK's `platform-tools`
directory or on `PATH`. With no connected device, installation is skipped and
the APK remains in `dist/`. Enable USB debugging and authorize this computer
on the phone. If multiple devices are connected, select one with
`ANDROID_SERIAL=<serial> scripts/build.sh android --install` (find its serial
with `adb devices`). An unavailable selected device or a failed install makes
the command fail.

Run `scripts/build.sh --install` to build and install both native apps where
supported, including `/Applications/Earnest.app` on macOS. Use
`scripts/build.sh mac --install` to install only the Mac app.

To run the Android tests and lint before building and installing manually:

```sh
cd clients/android
./gradlew :core:test :app:testDebugUnitTest :app:assembleDebug lint
adb install -r app/build/outputs/apk/debug/app-debug.apk
```

The debug APK is signed with the local debug key. The phone needs Android 10
(API 29) or later. USB debugging must be enabled for `adb install`; otherwise
transfer the APK to the phone and install it there.

## Release packages

From an exact source tag, `scripts/package-client.sh android <tag>` builds and
verifies an APK using your persistent release key and a tag-derived version.
Missing signing inputs fail rather than using the debug key. See
[three-platform releases](releases.md) for credentials, receipts and acceptance.
The disposable APK built by `scripts/android-release-test.sh` is a fixture,
not a distribution package. Before replacing a debug installation signed by a
different key, sync every pending action; uninstalling deletes its local outbox.

## Connect

The phone must reach your Earnest server, for example over your private
tailnet. Configure HTTPS on your reverse proxy and use the externally
reachable app origin. The article content origin is a separate origin; see
[Web reader](web.md) for its server configuration.

Open the app, enter the HTTPS origin and start device sign in. The app shows
an eight-character code and polls the server at the interval the server
returned, honouring `slow_down` by waiting longer. Enter the code at the
server's `/device` page in a browser where you are signed in, then approve.
The app verifies the token with `/v1/me` before attaching any cached state,
then stores the token encrypted with the Android Keystore. Snapshot, outbox,
content, briefs and session preferences are isolated by HTTPS server origin,
user ID and human principal ID. Returning to that account restores its own
pending actions. Signing in again clears the displayed state before attaching
the verified account.

Notification permission is requested only after a successful sign-in, when
push registration starts, or from Enable notifications in the top-bar menu. The
connect screen never asks for it. Queued actions are sent a few seconds after
the last one; offline, the durable queue waits for the periodic sync.

The old unscoped `earnest.db` and `session` preferences are retained on upgrade,
but never attached to a new login or replayed into another account. Their
ownership cannot be established safely. Preserve those files if pending
actions need manual recovery; the app reports a retained legacy cache. No Room
schema changes or destructive migrations are used.

### Testing against a local server

Release builds trust only system certificate authorities. Debug builds also
trust certificates you install yourself (`res/xml/network_security_config.xml`),
so you can test against a local server behind a reverse proxy with a
self-signed certificate. In the emulator the host is `10.0.2.2`: issue the
proxy's certificate for that address, set `EARNEST_BASE_URL` and
`EARNEST_CONTENT_ORIGIN` to the proxy's `https://10.0.2.2:<port>` origins, and
install your CA certificate in the emulator under Settings > Security >
Encryption & credentials > Install a certificate > CA certificate. Cleartext
HTTP stays disabled in every build.

## Navigation and reading layouts

The bottom bar becomes a side rail in wide or short windows. It starts with
Front page, Articles, Saved and Feeds. Saved opens on Kept and switches
between Kept, Later and Done.

Open **Folders and feeds** at the top left to browse your folders. Tap a
folder to read its articles, or expand its arrow to choose a single feed.
Empty folders stay visible. **No folder** includes feeds whose folder was removed.

Tap the pin beside a folder or feed to add it after Feeds in the main
navigation. Tap the filled pin to remove the shortcut. You can also pin a
folder from its heading in Feeds or choose **Pin to navigation** from a feed’s
options. Pins keep their order for this account on this device. Scroll the
bar or rail to reach more pins. Pinning leaves your folders and feeds in place.
After a server database restore, pin your shortcuts again.

The drawer also contains Kept, Later, Done and Activity, with Settings pinned
below them. Focused search, settings and
phone-reader screens hide the main navigation. Back from search restores the
previous destination and its folder/feed selection. Your folder selection
survives recreation and resets when you switch accounts. Feeds remains the
subscription-management screen; its folder headings and feed names also open
article lists.

On a narrow screen, Articles and the saved shelves offer **Headlines** and
**Read in feed**. Read in feed is the default: tap a headline to expand its
article in the same scrolling list. Only the article you expand loads reader
content and reader images, and only one article is expanded at a time. Opening
another article keeps its headline in place instead of carrying over the previous
article's scroll offset. Collapse or Back returns you to the expanded headline
when you are inside its body. The expanded article shows in full: keep scrolling
the list to read it and to continue to the next headline. Folding, rotating and
an app restore return you to about the same place in it. **Open reader** opens
the dedicated reading tools.
The layout choice is remembered on your device. Wide screens keep the existing
side-by-side list and reader; Front page and Feeds take the whole width
there. Pull a list down to refresh it (under a large title, once that is
expanded), or use Refresh in the top bar (on the front page, beside its date).
In Articles, **Unread only** filters the current
feed, folder or all articles. It starts with your account’s **Show only unread**
setting. The open article stays visible until you collapse it or open another.

Swipe sideways on an open article to move between articles: left for the next,
right for the previous. This works in the reader and on the expanded article in
Read in feed, where it expands the neighbour. The order is that of the list you
opened the article from (a folder, feed, shelf, the front page or search
results), as it was when you opened it, so reading under **Unread only** does
not remove the article behind you. An article opened from a link, notification,
widget or agent notice has no list to move through. Moving to an article opens
it, so it is marked read once it loads; the article you leave keeps the state
you gave it. Back returns to the list, however many articles you moved through.
A code block or table that can scroll sideways keeps the drag; once it is at
its edge, a new swipe changes article. With TalkBack, use the headline's
**Next article** and **Previous article** actions.
TalkBack 16.0 cannot step through paragraphs in an expanded article: moving
to the next one scrolls the feed on and loses focus. To read that way, choose
**Open reader** from the headline's **Article actions** menu.

Article rows share consistent gutters and keep their source, time, headline
and read indicator together. Use the article's overflow menu for Keep, Unkeep,
Later, Remove from Later, Done and Mark unread. The front page emphasizes its lead story and uses
quieter secondary stories, with a date/window header that scrolls away with
the stories. See [Android design](android-design.md) for the visual system.

## Reading offline

The app caches the sync snapshot (entries, subscriptions and state) in Room
and caches article content when you open it. Each article, state and feed
object has its own row, and the cursor, positions and unsent actions share one
small row, so an action saves only the rows it changed instead of the whole
account. Reads page through the rows and read the small row, and any single
row too large to read at once, in bounded chunks, so neither a large account
nor one oversized article exceeds Android's SQLite cursor window. The first
launch after upgrading from a version that kept the whole snapshot in one row
converts it once, keeping unsent actions and without clearing app data.
If the cache still cannot be restored, for example after a storage error,
the app says so instead of reporting that sign-in is in progress. Its error
banner offers Refresh on every screen, including Settings and Search, which
retries the restore; so does the automatic refresh every few minutes while
the app is open.

Lists work without a connection; the reader falls back to the cached content
when the signed content URL cannot be fetched. Swipe a collapsed row left a
short distance for Later, or a long distance for Done (the expanded article's
swipe changes article; use its menu there); the label appears during the
gesture and an undo action is offered
in a snackbar that names the action and auto-dismisses. The swipe background
is hidden until the row moves. Each article's overflow menu also offers
Keep, Unkeep and, once read, Mark unread. Mark unread returns the article to unread and clears Done with
it, as the server does; its undo restores both registers. Undo writes back
the registers an action changed and leaves alone one another writer has
changed since. An article is marked read only when you open it, in the
reader or by expanding it in Read in feed. Scrolling a list and background
refreshes never mark an article read, expanding or collapsing one article
never marks the rows around it, and an article you mark unread stays unread
until you open it again or undo the change. An article that cannot load when
you open it stays unread. Rotating the device, or Android restoring the app,
reloads the open article without marking it read again.
Today keeps
its session membership stable: marking an article read does not remove its
row. Later and Done remove rows
immediately; refresh starts a new membership from the current effective
state. Cached subscription cadences are restored before a network request,
so Today and Edition also work on an offline cold launch.

With **Show only unread** enabled in Settings, admitted articles also stay
through background refreshes and sync, including articles you mark Done or
Later. Choosing a parent list or successfully pressing Refresh reapplies
eligibility. Opening and closing an article, rotating the device and foreground
polling do not start another visit. Saved shelves and search remain unfiltered.
The preference defaults to off and syncs with your account.

List rows show the feed's icon next to the source line and the article's
thumbnail at the end of the row, and Feeds rows show the icon before the
feed name. Earnest stored those copies when the feed and the article
arrived, so showing them never contacts a publisher. The app keeps its own
copies per account in its cache directory, plus a small set in memory.

Today and Edition share the server's river membership rule. Subscription import
boundaries, subscription muting, case-insensitive author and title-keyword mutes,
seen/shelf state and first-seen decay all apply. Now never decays, Today uses the
reader setting (two days by default), and Edition uses seven days. Today excludes
week-cadence feeds, which appear in Edition. Both lists retain their session
membership through passive seen updates until refresh, while Later and Done
remove rows immediately.

Online sync fetches `/v1/mutes` and `/v1/settings` because bootstrap omits them,
then replays mute and settings changes by revision. These inputs persist inside
the identity-scoped snapshot for cold offline launches. Connect online once
after upgrading to populate previously uncached inputs.

Today shows the newest brief from each agent at the top with the agent's name.
It also lists agent changes to unseen articles under "While you were out" and
again at session end for changes made during the session. Each change names
the agent, article and action, and offers Revert only when the server permits
it. Failure to refresh this list is reported. The last successful list remains
available offline. Background sync caches the same notices; an interrupted or
failed refresh leaves a visible warning on the next offline launch.

The reader shows the feed title and the published date (falling back to
first seen) under the article title. Its bottom bar has Keep, Later, Done and
Open original; Keep and Later toggle, so tapping Later again takes the
article out of Later; in a short window these move into Reader options, and the
feed and date share one line under the title.
Open original opens the URL in the browser.
Reader options contains Share, Copy link, Open original, Mark unread for a
read article, and Smaller and Larger text, a device-local zoom from 80% to
200% that persists and multiplies the system font size. When the reader fills
the window, it also holds the app's options: Theme, Settings, Sign out and,
while permission is missing, Enable notifications. Copy link places the URL on
the clipboard; Share opens the system share sheet. The header's search icon opens Find in article, with match counts
and next/previous steps. When the
cached copy is shown instead of the live article, the header says so.
It loads the signed content URL in a WebView with JavaScript, file access
and content access disabled, and allows only
that origin; other links open in the browser. Articles you open from your lists
load images through the image proxy. Articles an agent surfaced (a
notification, a deep link or an agent-change notice) request `mode=click`, so
automatic image loading cannot reveal an agent's article selection. On a main-frame network or
HTTP failure, the reader loads the cached HTML once through the local asset
origin. Subresource failures do not replace the article, and local fallback
content cannot load network resources. Agent text is shown as plain text,
never as HTML.

Notifications and deep links resolve missing metadata through `/v1/entries/{id}`;
selection follows the current snapshot as cold-launch loading and sync complete.
Each opens its article once: rotating the device or Android restoring the app
does not open it again, but tapping the link or notification again does.
Incremental entry events are hydrated before their page and cursor are committed.
A metadata 404 is retained as a tombstone; other failures leave the cursor for
retry.

## Search and saved views

Use the top-bar Search action to search stored articles and separately labelled
agent notes. Full-text search works without models. When embeddings are enabled,
you can choose Hybrid, which can make an embedding call. Feed, folder and page-size
filters are available. More search results and Save as new keep the submitted
query and filters even while you edit the next query.

Search opens with the keyboard up while the query is empty, and keeps the
app's options in its top bar. Save a query as a
named view, open it from the Saved searches row, rename it or delete
its definition without removing articles. Mutations report errors rather than
claiming offline success. Search is online-only; its transient results and drafts
are cleared when you change accounts or sign out, and invalidated after a server
restore. A failed AI availability check still leaves full-text search available.
Opening an agent-note result uses click-to-load images like other agent-surfaced
articles. Notes and snippets remain plain text.

## Feeds and activity

Feeds subscribes by URL from its floating button, changes a subscription's
cadence (Now, Today, This week) and unsubscribes. Each row shows its current
cadence as a menu that explains the three. Unsubscribe is in the feed's
overflow menu
and asks for confirmation. A saved
cadence change offers an undo snackbar that restores the previous cadence.
Feeds groups subscriptions by folder and shows a failing feed's fetch error
with the time of its last attempt. Import OPML brings in a subscription
export from another reader and reports each outline's outcome; Export OPML
writes the account's subscriptions to a file.
Activity says when it is loading or could not load, and Refresh fetches it
again. It groups agent changes by principal, shows a readable description with the
article title where there is one, and offers Revert where the server reports
that the action can still be undone.

## Themes and the widget

Theme in the top-bar overflow menu, and App appearance in Settings, offer
System, Light, Dark, True black and E-ink; the choice is remembered on the
device. The launch background and the home-screen widget follow the device's
day or night mode. The widget shows the newest five headlines and no unread
count, opens the entry when a headline is tapped and the app otherwise.

## Notifications and UnifiedPush

Notification channels are per category: new content, digests and briefs are
`IMPORTANCE_LOW`; only Now alerts use the higher alert channel. A notification
shows only the title and body the server generated and opens the stored entry
inside the app. Agent text is never requested or displayed.

The app registers through UnifiedPush, so it needs a distributor such as the
ntfy Android app. Run an ntfy server you control, configure the distributor to
use it, and select it in Earnest. On registration the app sends the endpoint
and its `p256dh` and auth keys to `/v1/devices`. The server requires an HTTPS
endpoint it can reach; private IP literals are rejected. Notification
permission must be granted on Android 13+; the app asks after sign-in, when
push registration starts, or from Enable notifications in the top-bar menu.
That menu item appears only while permission is missing.

## Verification

`:core:test` runs the shared sync vectors and the OpenAPI contract test;
`:app:testDebugUnitTest` covers snapshot replacement failure, per-row saves
that write only what changed, deleted rows, an article too large for a
cursor window, a store behind another writer, the widget reading the rows,
conversion of oversized single-row snapshots and of a version 3 database,
cold reopen with unsent actions and multibyte text, transactional reads, concurrent foreground/background writes, account isolation,
offline cadence restoration, Today session membership, scrolling and rotation without read marks, links and
notifications that open once, missing notification metadata,
agent-change retrieval, WebView error fallback, deep-link parsing, brief labels,
widget headline selection, theme persistence, notification channels and server
notification text, notification permission timing, cadence selection, swipe
thresholds and action messages, undo restoration and its changed-since
guard, mark unread clearing Done and lasting until the article is reopened, share
and clipboard intents, activity descriptions, reader date and original
URL, outbox flush debounce, state restoration of the section and settings,
and the find listener's per-article re-registration. Compose UI tests on
Robolectric also cover aligned read/unread headlines, article actions,
inline reading versus reader navigation, layout persistence, account-scoped
folder restoration, folder/feed selection and the compact reader tools. The LLM services tests cover the load/save
lifecycle, 409 conflict preservation, frozen retry bodies, typed-key draft
clearing on success, reload, sign-out and identity change, the key-move
safeguard and the ban on persisting keys in the snapshot or preferences.
Core repository tests exercise real wire payloads, batch boundaries, in-flight
retries, entry hydration and sibling subscription projections. Room regressions
use Robolectric's native SQLite mode on Apple silicon because legacy SQLite
has no compatible binary. Other hosts retain legacy mode because native SQLite
stalled on the shared CI host. There is no emulator in CI, so it does not
exercise device-flow approval, widget rendering or WebView reading on
Android; `docs/android-design.md` records the manual emulator checks.
UnifiedPush delivery has not been verified on a device.

## Reader preferences and exact counts

Open Settings from the top-bar overflow, the drawer or the reader's options.
Per-feed typography lists the feeds that have their own; Choose a feed adds
one by name or by feed ID. The screen edits a local draft over
the account's synced reader preferences. Wait for a synced baseline or load it
before editing; assumed defaults cannot be saved. Save publishes explicitly. Load
fetches the server's preferences with GET only, without a PUT, and preserves an
edited draft. Reload explicitly discards the draft and loads the newest known
settings. If a newer account revision is known, your draft is kept; reload
explicitly before saving instead of overwriting it. An ambiguous save failure freezes the exact body
and operation ID, so Retry resends them unchanged; editing the draft or losing
the account or server scope ends the frozen request. Errors are reported
honestly. Private drafts and transient results clear on account change,
sign-out or restore.

Settings cover the reading mode, Today decay days (1-365), single-key shortcuts
(shared with web and Mac), article theme, font and measure (62-72), and
per-feed typography overrides keyed by feed ID with inherit and reset. The
device-local chrome theme stays separate from these synced article appearance
settings.

Exact unread totals are requested and shown only in unread-count mode,
labelled with the last-synced time. Fetch failures retain the last successful
totals. When none are cached, counts are unavailable, not zero. Cached reading typography respects the safe enums and the existing
image and origin restrictions.

Settings can also bring starred articles from another reader into Kept. Pick a
Google Reader JSON export, for example from FreshRSS or Inoreader, and Earnest
keeps the articles you starred there. Articles already in Earnest, and articles
you removed from Kept, are left alone. Articles whose feed you do not follow
are skipped unless you ask Earnest to subscribe to those feeds first, and the
report names what was added, what was already there, what was left out and
what could not be imported.

## AI settings

Settings has dedicated Reading & appearance, AI, and Import & export sections.
Each section loads when opened. Navigation protects unsaved edits; AI has
explicit Save and Discard actions. A provider folds to its name and key
status; select it to edit it. A provider with a problem stays open.

AI configuration applies to the whole server. Add Venice, OpenAI, Anthropic,
Gemini, or a custom OpenAI-compatible provider, then choose default text and
embedding models. Opening a provider picker fetches its searchable catalogue.
Manual model IDs remain available when discovery fails or is unsupported.
Published prices fill automatically; missing applicable prices require an
explicit amount or “This model is free”. Pricing belongs to the provider and
model ID. Existing shared prices remain legacy fallbacks.

Choose each feature separately. Selecting a default never enables a feature;
existing custom routes stay unchanged. Advanced offers per-feature overrides,
provider protocol, timeouts, and token compatibility. Venice Qwen3 models can
use their published 4096 native dimensions with provider resizing to 1024,
without granting permission for local truncation. Check model sends fixed
sample text and may incur usage charges; Save never sends inference requests.

Keys stay masked in memory until Save and are encrypted on the server. A blank
field keeps the stored key, while an explicit control removes it. Changing a
saved credential's destination requires a replacement key or removal. Drafts,
keys, catalogue results, and checks are not persisted to preferences or Room,
and account changes invalidate pending results.

Saving uses the loaded revision and an operation ID. A retry after an ambiguous
failure reuses the identical request. Conflicts keep the draft and offer Reload;
edits are replaced only after that reload succeeds. Local model servers still
require server-side `EARNEST_OUTBOUND_ALLOW_PRIVATE` allowlisting.

For a narrow-layout check, open AI, choose a default, browse a provider, and use
manual entry. With the keyboard open, scroll through price and dimension fields
to the selection actions. Navigation and failed saves must preserve the draft.
