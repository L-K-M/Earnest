import AppKit
import Foundation
import XCTest
import EarnestKit
@testable import Earnest

/// Mac conventions layered over the shared models: the open article staying
/// put, undo of reading actions, navigation, and input parsing.
@MainActor final class MacBehaviorTests: XCTestCase {
    private func entry(_ id: Int64) throws -> APIEntry {
        let json = """
        {"id":\(id),"subscription_id":1,"feed_id":2,"seq":\(id),"title":"Article \(id)","url":"https://publisher.test/\(id)","author":"Ada","first_seen_at":"2026-11-04T08:00:00Z","rev":1,"deleted":false,"state":{"principal":7,"entry_id":\(id),"state_rev":0,"seen":{"value":"unseen","rev":0,"occurred_at":"","actor":0,"source":""},"shelf":{"value":"none","rev":0,"occurred_at":"","actor":0,"source":""},"kept":{"value":false,"rev":0,"occurred_at":"","actor":0,"source":""}}}
        """
        return try JSONDecoder().decode(APIEntry.self, from: Data(json.utf8))
    }

    private func makeModel(api: EarnestAPI? = nil) throws -> AppModel {
        let engine = SyncEngine(store: MemorySyncStore())
        try engine.bootstrap(Cursor(generation: "g", rev: 1))
        try engine.mergeEntries([try entry(41), try entry(42), try entry(43)], generation: "g")
        try engine.mergeBootstrap(kind: "subscriptions", items: [.object([
            "id": .integer(1), "title": .string("Feed"), "cadence": .string("now"),
            "initial_since": .null, "initial_through_seq": .integer(0),
        ])])
        try engine.finishBootstrap()
        let model = AppModel(api: api, engine: engine, principalID: 7)
        model.loggedIn = true
        return model
    }

    private func feedJSON(cadence: String) -> String {
        #"{"id":1,"feed_id":2,"title":"Feed","url":"https://feed.test/rss","site_url":"https://feed.test","cadence":"\#(cadence)","extract":"","rev":1,"private":false,"deleted":false,"folder_id":0,"muted":false,"initial_fetch_pending":false,"initial_through_seq":0,"health":{"next_fetch_at":"2026-11-05T00:00:00Z","consecutive_failures":0,"http_status":200,"posts_per_day":0,"firehose":false}}"#
    }

    private func subscriptionPatch(cadence: String, onBody: @escaping (String?) -> Void) -> ContentHTTP.Reply {
        .init(path: "/v1/subscriptions/1", body: feedJSON(cadence: cadence), method: "PATCH", checkBody: { data in
            let object = try? JSONDecoder().decode(APIValue.self, from: data)
            onBody(object?["cadence"]?.stringValue)
        })
    }

    private func waitUntil(_ condition: () -> Bool) async throws {
        let deadline = Date().addingTimeInterval(5)
        while !condition() && Date() < deadline {
            try await Task.sleep(for: .milliseconds(10))
        }
    }

    func testRapidCadenceEditsSendOnlyTheLatestEditAndReportConfirmedValues() async throws {
        let lock = NSLock()
        var sent: [String] = []
        let session = ContentHTTP.install([
            .init(path: "/v1/subscriptions", body: "[\(feedJSON(cadence: "today"))]"),
            subscriptionPatch(cadence: "week") { cadence in lock.withLock { sent.append(cadence ?? "") } },
            .init(path: "/v1/subscriptions", body: "[\(feedJSON(cadence: "week"))]"),
        ])
        defer { session.invalidateAndCancel() }
        let api = try EarnestAPI(baseURL: URL(string: "https://api.test")!, tokenStore: ContentTokens(), session: session)
        let model = try makeModel(api: api)
        defer { model.signOut() }
        await model.refreshFeeds()
        XCTAssertEqual(model.feeds.first?.cadence, "today")

        XCTAssertEqual(model.setCadence(1, "now"), "today")
        XCTAssertEqual(model.setCadence(1, "week"), "today",
                       "The second edit still sees the confirmed value, not the unsent one")
        try await waitUntil { model.feeds.first?.cadence == "week" && lock.withLock { !sent.isEmpty } }
        XCTAssertEqual(lock.withLock { sent }, ["week"], "Only the latest rapid edit reaches the server")
        XCTAssertNil(model.error)
        ContentHTTP.assertFinished()
    }

    func testFailedRapidEditsRestoreTheConfirmedCadence() async throws {
        let session = ContentHTTP.install([
            .init(path: "/v1/subscriptions", body: "[\(feedJSON(cadence: "today"))]"),
            .init(path: "/v1/subscriptions/1", status: 500,
                  body: #"{"type":"about:blank","title":"Server","status":500}"#, method: "PATCH"),
        ])
        defer { session.invalidateAndCancel() }
        let api = try EarnestAPI(baseURL: URL(string: "https://api.test")!, tokenStore: ContentTokens(), session: session)
        let model = try makeModel(api: api)
        defer { model.signOut() }
        await model.refreshFeeds()
        model.setCadence(1, "now")
        model.setCadence(1, "week")
        try await waitUntil { model.error != nil }
        XCTAssertEqual(model.feeds.first?.cadence, "today")
        ContentHTTP.assertFinished()
    }

    func testPendingEditFailsAfterAnEarlierEditWasConfirmed() async throws {
        let started = DispatchSemaphore(value: 0)
        let firstResponse = DispatchSemaphore(value: 0)
        let session = ContentHTTP.install([
            .init(path: "/v1/subscriptions", body: "[\(feedJSON(cadence: "today"))]"),
            .init(path: "/v1/subscriptions/1", body: feedJSON(cadence: "now"), method: "PATCH",
                  beforeResponse: { started.signal(); _ = firstResponse.wait(timeout: .now() + 5) }),
            .init(path: "/v1/subscriptions", body: "[\(feedJSON(cadence: "now"))]"),
            .init(path: "/v1/subscriptions/1", status: 500,
                  body: #"{"type":"about:blank","title":"Server","status":500}"#, method: "PATCH"),
        ])
        defer { session.invalidateAndCancel() }
        let api = try EarnestAPI(baseURL: URL(string: "https://api.test")!, tokenStore: ContentTokens(), session: session)
        let model = try makeModel(api: api)
        defer { model.signOut() }
        await model.refreshFeeds()
        model.setCadence(1, "now")
        try await waitUntil { started.wait(timeout: .now()) == .success }
        model.setCadence(1, "week")
        XCTAssertEqual(model.feeds.first?.cadence, "week")
        firstResponse.signal()
        try await waitUntil { model.error != nil }
        XCTAssertNotNil(model.error)
        XCTAssertEqual(model.feeds.first?.cadence, "now")
        ContentHTTP.assertFinished()
    }

    func testCancellingACadenceEditBeforeSendingRestoresTheOldValue() async throws {
        let session = ContentHTTP.install([
            .init(path: "/v1/subscriptions/1", status: 500,
                  body: #"{"type":"about:blank","title":"Server","status":500}"#, method: "DELETE"),
            .init(path: "/v1/subscriptions", status: 500,
                  body: #"{"type":"about:blank","title":"Server","status":500}"#),
        ])
        defer { session.invalidateAndCancel() }
        let api = try EarnestAPI(baseURL: URL(string: "https://api.test")!, tokenStore: ContentTokens(), session: session)
        let model = try makeModel(api: api)
        defer { model.signOut() }
        model.feeds = [FeedInfo(.object([
            "id": .integer(1), "title": .string("Feed"), "url": .string("https://feed.test/rss"),
            "cadence": .string("today"),
        ]))!]

        model.setCadence(1, "now")
        model.unsubscribe(1)
        try await waitUntil { model.error != nil }
        XCTAssertEqual(model.feeds.first?.cadence, "today",
                       "A cadence write cancelled before sending is rolled back")
        ContentHTTP.assertFinished()
    }

    func testUndoOfARapidCadenceEditReturnsToTheConfirmedValue() async throws {
        let lock = NSLock()
        var sent: [String] = []
        let session = ContentHTTP.install([
            .init(path: "/v1/subscriptions", body: "[\(feedJSON(cadence: "today"))]"),
            subscriptionPatch(cadence: "week") { cadence in lock.withLock { sent.append(cadence ?? "") } },
            .init(path: "/v1/subscriptions", body: "[\(feedJSON(cadence: "week"))]"),
            subscriptionPatch(cadence: "today") { cadence in lock.withLock { sent.append(cadence ?? "") } },
            .init(path: "/v1/subscriptions", body: "[\(feedJSON(cadence: "today"))]"),
        ])
        defer { session.invalidateAndCancel() }
        let api = try EarnestAPI(baseURL: URL(string: "https://api.test")!, tokenStore: ContentTokens(), session: session)
        let model = try makeModel(api: api)
        defer { model.signOut() }
        await model.refreshFeeds()
        let window = WindowModel(app: model, section: .feeds)
        let undo = UndoManager()
        undo.groupsByEvent = false
        window.undoManager = undo

        undo.beginUndoGrouping()
        window.setCadence(try XCTUnwrap(model.feeds.first), "now")
        undo.endUndoGrouping()
        undo.beginUndoGrouping()
        window.setCadence(try XCTUnwrap(model.feeds.first), "week")
        undo.endUndoGrouping()
        try await waitUntil { model.feeds.first?.cadence == "week" && lock.withLock { sent.count == 1 } }

        undo.undo()
        try await waitUntil { model.feeds.first?.cadence == "today" && lock.withLock { sent.count == 2 } }
        XCTAssertEqual(lock.withLock { sent }, ["week", "today"],
                       "Undo skips the unsent optimistic value and returns to the confirmed one")
    }

    private func parseISO(_ text: String?) -> Date? {
        guard let text else { return nil }
        let plain = ISO8601DateFormatter()
        if let date = plain.date(from: text) { return date }
        let fractional = ISO8601DateFormatter()
        fractional.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return fractional.date(from: text)
    }

    func testLastVisitFallsBackAndRecordsMonotonically() {
        let suite = "Earnest.MacBehaviorTests.LastVisit.\(UUID())"
        let defaults = UserDefaults(suiteName: suite)!
        defer { defaults.removePersistentDomain(forName: suite) }
        let store = LastVisitStore(defaults: defaults)
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        let fallback = now.addingTimeInterval(-LastVisitStore.fallback)

        XCTAssertEqual(store.since(identity: "first", now: now).timeIntervalSince1970,
                       fallback.timeIntervalSince1970, accuracy: 0.001)
        defaults.set("not a date", forKey: "earnest.lastVisit.corrupt")
        XCTAssertEqual(store.since(identity: "corrupt", now: now).timeIntervalSince1970,
                       fallback.timeIntervalSince1970, accuracy: 0.001)
        defaults.set(now.addingTimeInterval(3600), forKey: "earnest.lastVisit.future")
        XCTAssertEqual(store.since(identity: "future", now: now).timeIntervalSince1970,
                       fallback.timeIntervalSince1970, accuracy: 0.001)
        let past = now.addingTimeInterval(-7200)
        defaults.set(past, forKey: "earnest.lastVisit.past")
        XCTAssertEqual(store.since(identity: "past", now: now).timeIntervalSince1970,
                       past.timeIntervalSince1970, accuracy: 0.001)

        store.record(identity: "mono", now: now)
        XCTAssertEqual(store.stored(identity: "mono")?.timeIntervalSince1970 ?? 0,
                       now.timeIntervalSince1970, accuracy: 0.001)
        store.record(identity: "mono", now: now.addingTimeInterval(60))
        XCTAssertEqual(store.stored(identity: "mono")?.timeIntervalSince1970 ?? 0,
                       now.addingTimeInterval(60).timeIntervalSince1970, accuracy: 0.001)
        store.record(identity: "mono", now: now.addingTimeInterval(30))
        XCTAssertEqual(store.stored(identity: "mono")?.timeIntervalSince1970 ?? 0,
                       now.addingTimeInterval(60).timeIntervalSince1970, accuracy: 0.001,
                       "A heartbeat shortly behind a stored time does not move it backwards")
        store.record(identity: "mono", now: now.addingTimeInterval(120))
        XCTAssertEqual(store.stored(identity: "mono")?.timeIntervalSince1970 ?? 0,
                       now.addingTimeInterval(120).timeIntervalSince1970, accuracy: 0.001)
    }

    func testVisitWindowKeepsBriefAbsenceAndStartsNewAfterThirtyMinutes() {
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        let current = now.addingTimeInterval(-3 * 60 * 60)
        XCTAssertEqual(LastVisitStore.visitWindow(stored: now.addingTimeInterval(-5 * 60), now: now, current: current),
                       current, "Five minutes away keeps the current window")
        let left = now.addingTimeInterval(-2 * 60 * 60)
        XCTAssertEqual(LastVisitStore.visitWindow(stored: left, now: now, current: current),
                       left, "Two hours away starts a new visit at the time of leaving")
        let fallback = now.addingTimeInterval(-24 * 60 * 60)
        XCTAssertEqual(LastVisitStore.visitWindow(stored: nil, now: now, current: current), fallback)
        XCTAssertEqual(LastVisitStore.visitWindow(stored: now.addingTimeInterval(600), now: now, current: current),
                       fallback, "A future stored value falls back to 24 hours")
    }

    func testRefreshAgentChangesKeepsTheSessionWindowAcrossFetchesAndHeartbeats() async throws {
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        addTeardownBlock { try FileManager.default.removeItem(at: directory) }
        let suite = "Earnest.MacBehaviorTests.LastVisitModel.\(UUID())"
        let defaults = UserDefaults(suiteName: suite)!
        defer { defaults.removePersistentDomain(forName: suite) }
        let identity = try AccountIdentity(server: URL(string: "https://api.test")!, userID: 1, principalID: 7)
        let cache = try Cache(identity: identity, directory: directory)
        let engine = SyncEngine(store: cache)
        try engine.bootstrap(Cursor(generation: "g", rev: 1))
        try engine.finishBootstrap()
        let oldVisit = Date().addingTimeInterval(-3 * 60 * 60)
        let visitStore = LastVisitStore(defaults: defaults)
        visitStore.record(identity: identity.cacheKey, now: oldVisit)

        let lock = NSLock()
        var queries: [String?] = []
        let session = ContentHTTP.install([
            .init(path: "/v1/me", body: #"{"user_id":1,"principal_id":7,"kind":"human","scopes":[]}"#),
            .init(path: "/v1/activity/agent-changes", body: "[]", checkQuery: { query in
                lock.withLock { queries.append(query) }
            }),
            .init(path: "/v1/activity/agent-changes", body: "[]", checkQuery: { query in
                lock.withLock { queries.append(query) }
            }),
        ])
        defer { session.invalidateAndCancel() }
        let api = try EarnestAPI(baseURL: URL(string: "https://api.test")!, tokenStore: ContentTokens(), session: session)
        let model = AppModel(api: api, serverURL: identity.server, tokens: ContentTokens(),
                             identities: IdentityStore(defaults: defaults), cacheDirectory: directory, defaults: defaults)
        defer { model.signOut() }
        model.loggedIn = true
        let online = try await model.establishSession()
        XCTAssertTrue(online)
        model.beginVisit(now: Date())
        XCTAssertEqual(model.visitSince?.timeIntervalSince1970 ?? 0, oldVisit.timeIntervalSince1970, accuracy: 1)
        let storedAfterStart = try XCTUnwrap(visitStore.stored(identity: identity.cacheKey))
        XCTAssertGreaterThan(storedAfterStart.timeIntervalSince(oldVisit), 3000,
                             "Starting a visit records the new heartbeat")

        await model.refreshAgentChanges()
        model.recordVisit(now: Date().addingTimeInterval(60))
        await model.refreshAgentChanges()

        XCTAssertNil(model.error)
        XCTAssertEqual(queries.count, 2)
        for query in queries {
            let since = URLComponents(string: "?" + (query ?? ""))?.queryItems?.first { $0.name == "since" }?.value
            let parsed = try XCTUnwrap(parseISO(since))
            XCTAssertEqual(parsed.timeIntervalSince1970, oldVisit.timeIntervalSince1970, accuracy: 1,
                           "Both fetches keep the window fixed at session start, even after a heartbeat")
        }
        ContentHTTP.assertFinished()
    }

    /// Opening an article marks it seen without pulling it out of the list.
    private func markSeen(_ id: Int64, in model: AppModel) throws {
        try model.engine?.queue(Write(opID: "seen-\(id)", principal: 7, entryID: id, register: .seen,
                                      value: .text("seen"), base: Cursor(generation: "g", rev: 0),
                                      occurredAt: Date(), kind: .passive))
        model.rebuildPresentation()
    }

    func testClosingTheLastWindowKeepsTheAppRunning() {
        let delegate = AppDelegate()
        XCTAssertFalse(delegate.applicationShouldTerminateAfterLastWindowClosed(NSApplication.shared))
    }

    func testWakeFromSleepSchedulesASync() async throws {
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        addTeardownBlock { try FileManager.default.removeItem(at: directory) }
        let suite = "Earnest.MacBehaviorTests.Wake.\(UUID())"
        let defaults = UserDefaults(suiteName: suite)!
        defer { defaults.removePersistentDomain(forName: suite) }
        let identity = try AccountIdentity(server: URL(string: "https://api.test")!, userID: 1, principalID: 7)
        let cache = try Cache(identity: identity, directory: directory)
        let engine = SyncEngine(store: cache)
        try engine.bootstrap(Cursor(generation: "g", rev: 1))
        try engine.finishBootstrap()
        let session = ContentHTTP.install([
            .init(path: "/v1/me", body: #"{"user_id":1,"principal_id":7,"kind":"human","scopes":[]}"#),
            .init(path: "/v1/me", body: #"{"user_id":1,"principal_id":7,"kind":"human","scopes":[]}"#),
            .init(path: "/v1/mutes", body: "[]"),
            .init(path: "/v1/settings", body: #"{"reading_mode":"river","today_decay_days":2,"single_key_shortcuts":true,"theme":"system","measure":68,"font":"serif","feed_overrides":{},"rev":0}"#),
            .init(path: "/v1/changes", body: #"{"changes":[],"next":{"generation":"g","rev":1},"next_cursor":"g:1"}"#),
            .init(path: "/v1/changes", body: #"{"changes":[],"next":{"generation":"g","rev":1},"next_cursor":"g:1"}"#),
            .init(path: "/v1/tokens", body: "[]"),
        ])
        let api = try EarnestAPI(baseURL: identity.server, tokenStore: ContentTokens(), session: session)
        let model = AppModel(api: api, serverURL: identity.server, tokens: ContentTokens(),
                             identities: IdentityStore(defaults: defaults), cacheDirectory: directory)
        defer { model.signOut(); session.invalidateAndCancel() }
        model.loggedIn = true
        let online = try await model.establishSession()
        XCTAssertTrue(online)

        NSWorkspace.shared.notificationCenter.post(name: NSWorkspace.didWakeNotification, object: nil)
        let deadline = Date().addingTimeInterval(5)
        while model.lastSyncedAt == nil && Date() < deadline {
            try await Task.sleep(for: .milliseconds(10))
        }
        XCTAssertNotNil(model.lastSyncedAt, "a wake notification starts a sync")
        ContentHTTP.assertFinished()
    }

    func testOpeningAnArticleMarksItSeenAndKeepsItInAllArticles() throws {
        let model = try makeModel()
        defer { model.signOut() }
        let window = WindowModel(app: model, section: .allArticles)
        window.selected = 42
        try markSeen(42, in: model)
        XCTAssertEqual(window.rows.map(\.id), [43, 42, 41], "All articles keeps a read article")
        XCTAssertEqual(window.rows.first { $0.id == 42 }?.unread, false)

        window.move(1)
        XCTAssertEqual(window.selected, 41)
        XCTAssertEqual(window.rows.map(\.id), [43, 42, 41], "Moving on does not remove the list")
    }

    func testRefreshKeepsTheOpenArticleSoItsCommandsStayAvailable() throws {
        let model = try makeModel()
        defer { model.signOut() }
        let window = WindowModel(app: model, section: .allArticles)
        window.selected = 42
        try markSeen(42, in: model)
        XCTAssertTrue(window.canActOnEntry)
        // A refresh that no longer lists the open article must not drop it.
        window.restoreCachedEntries([try entry(41), try entry(43)])
        model.rebuildPresentation()
        XCTAssertEqual(window.entries.map(\.id), [43, 42, 41])
        XCTAssertEqual(window.rows.map(\.id), [43, 42, 41])
        XCTAssertTrue(window.canActOnEntry, "Done, Later and Keep still act on the article being read")
        window.command(.keep)
        XCTAssertEqual(try model.engine?.state(principal: 7, entryID: 42).kept.value, .flag(true))
        XCTAssertEqual(window.selected, 42)
    }

    func testAFailedArticleSaysSoInsteadOfLoadingForever() async throws {
        let session = ContentHTTP.install([
            .init(path: "/v1/entries/42/content-url", status: 500,
                  body: #"{"type":"about:blank","title":"Server","status":500}"#, mode: "proxied"),
            .init(path: "/v1/entries/42/content", status: 500,
                  body: #"{"type":"about:blank","title":"Server","status":500}"#),
        ])
        defer { session.invalidateAndCancel() }
        let api = try EarnestAPI(baseURL: URL(string: "https://api.test")!, tokenStore: ContentTokens(), session: session)
        let model = try makeModel(api: api)
        defer { model.signOut() }
        let window = WindowModel(app: model, section: .allArticles)
        window.selectFromList(42)
        let deadline = Date().addingTimeInterval(5)
        while window.readerFailure == nil && Date() < deadline { try await Task.sleep(for: .milliseconds(10)) }
        XCTAssertNotNil(window.readerFailure, "The reader explains the failure")
        XCTAssertTrue(window.html.isEmpty)
        model.error = nil
        ContentHTTP.assertFinished()
    }

    func testADeferredLinkOpensWithImagesBlocked() throws {
        let model = try makeModel()
        defer { model.signOut() }
        let window = WindowModel(app: model, section: .allArticles)
        window.go(to: .kept)
        // A link that waited for sign-in, as a reconnect hands it back.
        window.deferDeepLink(43)
        model.rebuildPresentation()
        XCTAssertEqual(window.section, .frontPage)
        XCTAssertEqual(window.selected, 43)
        XCTAssertEqual(window.imageMode, .click, "External links never load images automatically")
        XCTAssertNil(window.pendingDeepLink)
    }

    func testUndoLeavesRegistersTheActionDidNotChange() throws {
        let model = try makeModel()
        defer { model.signOut() }
        let engine = try XCTUnwrap(model.engine)
        let window = WindowModel(app: model, section: .allArticles)
        let undo = UndoManager()
        undo.groupsByEvent = false
        window.undoManager = undo
        window.selected = 42
        undo.beginUndoGrouping()
        window.command(.done)
        undo.endUndoGrouping()
        // Kept on another device after the Mac's Done.
        try engine.queue(Write(opID: "web-keep", principal: 7, entryID: 42, register: .kept, value: .flag(true),
                               base: Cursor(generation: "g", rev: 0), occurredAt: Date()))
        undo.undo()
        let state = try engine.state(principal: 7, entryID: 42)
        XCTAssertEqual(state.shelf.value, .text("none"), "Undo reverses the Done")
        XCTAssertEqual(state.kept.value, .flag(true), "Undo leaves the other device's Keep alone")
    }

    func testActivityArticlesKeepImagesBlockedWhenMovedTo() throws {
        let model = try makeModel()
        defer { model.signOut() }
        let window = WindowModel(app: model, section: .allArticles)
        window.go(to: .activity)
        window.selectFromList(42)
        XCTAssertEqual(window.imageMode, .click, "Agent-surfaced articles never load images automatically")
    }

    func testSignOutClearsAPendingConfirmation() throws {
        let model = try makeModel()
        model.confirmingSignOut = true
        model.signOut()
        XCTAssertFalse(model.confirmingSignOut)
    }

    func testSignOutForgetsTheSubscriptionDraft() throws {
        let model = try makeModel()
        let window = WindowModel(app: model, section: .allArticles)
        window.subscribeURL = "https://private.example/feed"
        window.subscribeCadence = "week"
        model.signOut()
        XCTAssertEqual(window.subscribeURL, "")
        XCTAssertEqual(window.subscribeCadence, "today")
    }

    func testDoneOnAllArticlesKeepsTheRowAndUndoReversesIt() throws {
        let model = try makeModel()
        defer { model.signOut() }
        let window = WindowModel(app: model, section: .allArticles)
        let undo = UndoManager()
        undo.groupsByEvent = false
        window.undoManager = undo
        window.selected = 42
        try markSeen(42, in: model)

        undo.beginUndoGrouping()
        window.command(.done)
        undo.endUndoGrouping()
        XCTAssertEqual(window.rows.map(\.id), [43, 42, 41], "All articles keeps a Done article")
        XCTAssertEqual(window.selected, 42, "Done does not move on in All articles")
        XCTAssertEqual(undo.undoActionName, "Move to Done")
        XCTAssertEqual(model.sessionActions.done, 1)

        undo.undo()
        XCTAssertEqual(try model.engine?.state(principal: 7, entryID: 42).shelf.value, .text("none"))
        XCTAssertTrue(window.rows.map(\.id).contains(42))
        XCTAssertEqual(window.selected, 42)
        XCTAssertEqual(model.sessionActions.done, 0)
        XCTAssertEqual(undo.redoActionName, "Move to Done")

        undo.redo()
        XCTAssertEqual(try model.engine?.state(principal: 7, entryID: 42).shelf.value, .text("done"))
        XCTAssertEqual(model.sessionActions.done, 1)
    }

    func testUndoAfterARefreshStillReversesTheAction() throws {
        let model = try makeModel()
        defer { model.signOut() }
        let window = WindowModel(app: model, section: .allArticles)
        let undo = UndoManager()
        undo.groupsByEvent = false
        window.undoManager = undo
        window.selected = 42
        try markSeen(42, in: model)
        undo.beginUndoGrouping()
        window.command(.done)
        undo.endUndoGrouping()
        // A sync refreshed the list without the done article.
        window.restoreCachedEntries([try entry(41), try entry(43)])
        model.rebuildPresentation()

        undo.undo()
        XCTAssertEqual(window.selected, 42, "Undo reselects the article even after a refresh")
        XCTAssertEqual(window.rows.map(\.id), [43, 42, 41])
        XCTAssertTrue(window.canActOnEntry)
    }

    func testUndoUnreadRestoresDoneThatTheServerRuleCleared() throws {
        let model = try makeModel()
        defer { model.signOut() }
        let engine = try XCTUnwrap(model.engine)
        var done = State(principal: 7, entryID: 42)
        done.seen = Stamp(value: .text("seen"), rev: 2)
        done.shelf = Stamp(value: .text("done"), rev: 2)
        try engine.mergeBootstrap([done])
        let window = WindowModel(app: model, section: .allArticles)
        window.section = .done
        let undo = UndoManager()
        undo.groupsByEvent = false
        window.undoManager = undo
        model.rebuildPresentation()
        window.selected = 42

        undo.beginUndoGrouping()
        window.command(.unread)
        undo.endUndoGrouping()
        // The server clears Done when an article is marked unread; emulate it.
        try engine.queue(Write(opID: "rule", principal: 7, entryID: 42, register: .shelf, value: .text("none"),
                               base: Cursor(generation: "g", rev: 2), occurredAt: Date()))
        undo.undo()
        let state = try engine.state(principal: 7, entryID: 42)
        XCTAssertEqual(state.seen.value, .text("seen"))
        XCTAssertEqual(state.shelf.value, .text("done"))
    }

    func testLaterTogglesLikeTheWebKey() throws {
        let model = try makeModel()
        defer { model.signOut() }
        let window = WindowModel(app: model, section: .allArticles)
        window.section = .later
        window.entries = [try entry(42)]
        window.selected = 42
        XCTAssertFalse(window.selectedIsLater)
        window.command(.later)
        XCTAssertTrue(window.selectedIsLater)
        XCTAssertEqual(window.rows.map(\.id), [42])
        window.command(.later)
        XCTAssertEqual(try model.engine?.state(principal: 7, entryID: 42).shelf.value, .text("none"))
        XCTAssertTrue(window.rows.isEmpty)
        XCTAssertEqual(model.sessionActions.later, 1, "Removing from Later is not counted as a new Later")
    }

    func testContextMenuActsOnItsRowWithoutMovingTheSelection() throws {
        let model = try makeModel()
        defer { model.signOut() }
        let window = WindowModel(app: model, section: .allArticles)
        window.selected = 41
        window.command(.keep, entryID: 43)
        XCTAssertEqual(try model.engine?.state(principal: 7, entryID: 43).kept.value, .flag(true))
        XCTAssertEqual(window.selected, 41)
        XCTAssertEqual(window.rows.first { $0.id == 43 }?.kept, true)
    }

    func testGoClosesTheReaderAndSearchReturnsWhereItStarted() throws {
        let model = try makeModel()
        defer { model.signOut() }
        let window = WindowModel(app: model, section: .allArticles)
        window.go(to: .later)
        window.selected = 42
        window.search.query = "garden"
        window.submitSearch()
        XCTAssertEqual(window.section, .search)
        XCTAssertNil(window.selected, "Search results start without an open article")
        window.endSearch()
        XCTAssertEqual(window.section, .later)
        XCTAssertEqual(window.search.query, "")
        window.selected = 41
        window.go(to: .kept)
        XCTAssertNil(window.selected)
        XCTAssertEqual(window.section, .kept)
    }

    func testPaletteListsEveryPlaceAndAccountCommand() throws {
        let model = try makeModel()
        defer { model.signOut() }
        let titles = Set(WindowModel(app: model, section: .allArticles).paletteCommands().map(\.title))
        for place in Section.places { XCTAssertTrue(titles.contains("Go to \(place.title)"), place.title) }
        for title in ["Search Articles", "Settings…", "Sign Out…", "New Subscription…", "Open in Browser", "Move to Done"] {
            XCTAssertTrue(titles.contains(title), title)
        }
    }

    func testServerAddressesGainTheExpectedScheme() {
        XCTAssertEqual(ServerAddress.normalize("earnest.example.com"), "https://earnest.example.com")
        XCTAssertEqual(ServerAddress.normalize(" earnest.example.com/ "), "https://earnest.example.com")
        XCTAssertEqual(ServerAddress.normalize("localhost:8080"), "http://localhost:8080")
        XCTAssertEqual(ServerAddress.normalize("nas:8080"), "http://nas:8080")
        XCTAssertEqual(ServerAddress.normalize("192.168.1.20:8080"), "http://192.168.1.20:8080")
        XCTAssertEqual(ServerAddress.normalize("reader.local"), "http://reader.local")
        XCTAssertEqual(ServerAddress.normalize("http://earnest.example.com"), "http://earnest.example.com")
        XCTAssertNil(ServerAddress.normalize(""))
        XCTAssertNil(ServerAddress.normalize("ftp://earnest.example.com"))
        XCTAssertNil(ServerAddress.normalize("user:secret@nas.local"), "Credentials never go in the address")
        XCTAssertNil(ServerAddress.normalize("https://user:secret@earnest.example.com"))
    }

    func testFeedLinksUnwrapToHTTP() throws {
        XCTAssertEqual(FeedLink.subscriptionURL(try XCTUnwrap(URL(string: "feed://example.com/rss.xml"))), "http://example.com/rss.xml")
        XCTAssertEqual(FeedLink.subscriptionURL(try XCTUnwrap(URL(string: "feed:https://example.com/atom"))), "https://example.com/atom")
        XCTAssertNil(FeedLink.subscriptionURL(try XCTUnwrap(URL(string: "feed:javascript:alert(1)"))))
        XCTAssertNil(FeedLink.subscriptionURL(try XCTUnwrap(URL(string: "earnest://entry/3"))))
        XCTAssertNil(FeedLink.subscriptionURL(try XCTUnwrap(URL(string: "feed://user:secret@example.com/rss"))))
    }

    func testOnlyHTTPAddressesWithAHostAreWebLinks() {
        XCTAssertEqual(WebLink.url("https://example.com/a"), URL(string: "https://example.com/a"))
        XCTAssertEqual(WebLink.url("HTTP://example.com"), URL(string: "HTTP://example.com"))
        XCTAssertNil(WebLink.url("http://"), "A scheme without a host is not a link")
        XCTAssertNil(WebLink.url("https:///path"))
        XCTAssertNil(WebLink.url("javascript:alert(1)"))
        XCTAssertNil(WebLink.url("file:///etc/hosts"))
        XCTAssertNil(WebLink.url(""))
    }

    func testImportReportStatesFailuresPlainly() {
        XCTAssertEqual(AppModel.opmlLimit, 8 << 20, "The server and transport accept 8 MiB")
        let clean = AppModel.report(for: OPMLImportSummary(subscribed: 3, folders: 1, deferred: 0, failures: [],
                                                           subscriptionIDs: [4, 5, 1]),
                                    name: "subs.opml", followed: [1, 2])
        XCTAssertEqual(clean.title, "Imported “subs.opml”")
        XCTAssertEqual(clean.detail, "2 new subscriptions. 1 feed you already follow. 1 folder.")
        let failed = AppModel.report(for: OPMLImportSummary(subscribed: 0, folders: 0, deferred: 1, failures: ["bad URL"]), name: "x.opml")
        XCTAssertEqual(failed.title, "Imported “x.opml” with problems")
        XCTAssertTrue(failed.detail.contains("No new subscriptions."))
        XCTAssertTrue(failed.detail.contains("1 feed will be checked shortly."))
        XCTAssertTrue(failed.detail.contains("1 entry could not be imported:\nbad URL"))
    }

    func testIntegerFieldsCommitClampedValuesAndKeepIncompleteText() {
        XCTAssertEqual(IntegerField.parse("400", in: 1...365), 365)
        XCTAssertEqual(IntegerField.parse("0", in: 1...365), 1)
        XCTAssertEqual(IntegerField.parse(" 36 ", in: 1...365), 36)
        XCTAssertEqual(IntegerField.parse("6", in: 62...72), 62, "Only a committed 6 clamps; typing keeps the text")
        XCTAssertNil(IntegerField.parse("", in: 1...365), "Empty text keeps the current value")
        XCTAssertNil(IntegerField.parse("abc", in: 1...365))
        XCTAssertEqual(IntegerField.clamp(80, to: 62...72), 72)
    }

    func testIntegerFieldKeepsAStepperChangeMadeWhileFocused() {
        var editing = IntegerEditing(value: 68)
        // The stepper moves the value while the field has focus.
        editing.valueChanged(to: 69, focused: true)
        var value: Int64 = 69
        editing.commit(&value, in: 62...72)
        XCTAssertEqual(value, 69, "An untouched field does not write its old text back")
        XCTAssertEqual(editing.text, "69")
        editing.typed("7")
        editing.valueChanged(to: 70, focused: true)
        XCTAssertEqual(editing.text, "7", "Typing in progress is not replaced")
        editing.commit(&value, in: 62...72)
        XCTAssertEqual(value, 62, "A committed 7 clamps to the range")
    }

    func testAStaleListFocusRequestDoesNotStealTheNextSearch() throws {
        let model = try makeModel()
        defer { model.signOut() }
        let window = WindowModel(app: model, section: .allArticles)
        window.go(to: .later)
        window.search.query = "garden"
        window.submitSearch()
        window.endSearch()
        // Later has no list to take the request; then a new search starts.
        window.search.query = "frost"
        window.submitSearch()
        XCTAssertFalse(window.takeListFocusRequest(), "The search field keeps the keyboard")
    }

    func testArticleRowsCarryMarkersAndLinks() throws {
        let model = try makeModel()
        defer { model.signOut() }
        let window = WindowModel(app: model, section: .allArticles)
        window.command(.keep, entryID: 41)
        let row = try XCTUnwrap(window.rows.first { $0.id == 41 })
        XCTAssertTrue(row.kept)
        XCTAssertFalse(row.later)
        XCTAssertEqual(row.url, URL(string: "https://publisher.test/41"))
        XCTAssertGreaterThan(EntryCell.height(for: row, width: 300), 30)
        let long = EntryRow(id: 1, title: String(repeating: "A long title ", count: 20), subtitle: "Feed", unread: true)
        XCTAssertGreaterThan(EntryCell.height(for: long, width: 300), EntryCell.height(for: row, width: 300),
                            "Long titles wrap to a second line")
        XCTAssertEqual(EntryCell.height(for: long, width: 300), EntryCell.height(for: long, width: 200),
                       "Titles stop at two lines")
    }

    /// The semibold unread title is wider than the read one, so at some widths
    /// it wraps to a second line the read title does not need. Reading must
    /// not shrink the row under the pointer.
    func testReadingAnArticleKeepsItsRowHeight() {
        let titles = ["Developers Continue to Optimize iPhone Apps for the Duo",
                      "Irish Goodbye / French Leave / Leave the English Way",
                      "Apple Announces New Accessibility Features Coming Later This Year"]
        for title in titles {
            let unread = EntryRow(id: 1, title: title, subtitle: "Daring Fireball", unread: true)
            let read = EntryRow(id: 1, title: title, subtitle: "Daring Fireball", unread: false)
            for width in stride(from: CGFloat(200), through: 600, by: 2) {
                XCTAssertEqual(EntryCell.height(for: unread, width: width), EntryCell.height(for: read, width: width),
                               "\(title) at \(width) points")
            }
        }
    }
}
