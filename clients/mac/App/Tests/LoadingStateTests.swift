import Foundation
import XCTest
import EarnestKit
@testable import Earnest

/// A surface's first load must show progress, not a definitive empty state,
/// until a fetch or a cache restore has settled (R42).
@MainActor final class LoadingStateTests: XCTestCase {
    private func entryJSON(_ id: Int64) -> String {
        """
        {"id":\(id),"subscription_id":1,"feed_id":2,"seq":\(id),"title":"Article \(id)","url":"https://publisher.test/\(id)","author":"Ada","first_seen_at":"2026-11-04T08:00:00Z","rev":1,"deleted":false,"state":{"principal":7,"entry_id":\(id),"state_rev":0,"seen":{"value":"unseen","rev":0,"occurred_at":"2026-11-04T08:00:00Z","actor":0,"source":""},"shelf":{"value":"none","rev":0,"occurred_at":"2026-11-04T08:00:00Z","actor":0,"source":""},"kept":{"value":false,"rev":0,"occurred_at":"2026-11-04T08:00:00Z","actor":0,"source":""}}}
        """
    }

    private func makeModel(api: EarnestAPI? = nil) throws -> AppModel {
        let engine = SyncEngine(store: MemorySyncStore())
        try engine.bootstrap(Cursor(generation: "g", rev: 1))
        try engine.mergeBootstrap(kind: "subscriptions", items: [.object([
            "id": .integer(1), "title": .string("Feed"), "cadence": .string("now"),
            "initial_since": .null, "initial_through_seq": .integer(0),
        ])])
        try engine.finishBootstrap()
        let model = AppModel(api: api, engine: engine, principalID: 7)
        model.loggedIn = true
        return model
    }

    func testColdWindowIsLoadingUntilTheFirstListLoadSettles() async throws {
        let session = ContentHTTP.install([
            .init(path: "/v1/entries", body: #"{"entries":[\#(entryJSON(1))],"next_cursor":null}"#),
        ])
        defer { session.invalidateAndCancel() }
        let api = try EarnestAPI(baseURL: URL(string: "https://api.test")!, tokenStore: ContentTokens(), session: session)
        let model = try makeModel(api: api)
        defer { model.signOut() }
        let window = WindowModel(app: model, section: .allArticles)
        XCTAssertTrue(window.rows.isEmpty)
        XCTAssertFalse(window.listLoaded, "Before the first fetch the list is loading, not empty")
        await window.refreshEntries()
        model.rebuildPresentation()
        XCTAssertTrue(window.listLoaded)
        XCTAssertEqual(window.rows.map(\.id), [1])
        ContentHTTP.assertFinished()
    }

    func testCacheRestoreSettlesTheListImmediately() throws {
        let model = try makeModel()
        defer { model.signOut() }
        let window = WindowModel(app: model, section: .allArticles)
        XCTAssertFalse(window.listLoaded)
        window.restoreCachedEntries([try JSONDecoder().decode(APIEntry.self, from: Data(entryJSON(7).utf8))])
        model.rebuildPresentation()
        XCTAssertTrue(window.listLoaded)
        XCTAssertEqual(window.rows.map(\.id), [7])
    }

    func testFeedsAndActivityStartLoadingAndSettleAfterTheirFirstFetch() async throws {
        let session = ContentHTTP.install([
            .init(path: "/v1/subscriptions", body: #"[{"id":1,"feed_id":2,"title":"Feed","url":"https://feed.test/rss","site_url":"https://feed.test","cadence":"now","private":false,"deleted":false,"folder_id":0,"initial_through_seq":0,"initial_fetch_pending":false,"extract":"none","rev":1,"muted":false,"health":{"next_fetch_at":"2026-11-05T00:00:00Z","consecutive_failures":0,"http_status":200,"posts_per_day":0,"firehose":false}}]"#),
            .init(path: "/v1/activity", body: #"{"activities":[]}"#),
        ])
        defer { session.invalidateAndCancel() }
        let api = try EarnestAPI(baseURL: URL(string: "https://api.test")!, tokenStore: ContentTokens(), session: session)
        let model = try makeModel(api: api)
        defer { model.signOut() }
        XCTAssertFalse(model.feedsLoaded)
        XCTAssertFalse(model.activityLoaded)
        await model.refreshFeeds()
        XCTAssertTrue(model.feedsLoaded)
        XCTAssertEqual(model.feeds.map(\.title), ["Feed"])
        await model.refreshActivity()
        XCTAssertTrue(model.activityLoaded)
        XCTAssertTrue(model.activityGroups.isEmpty)
        ContentHTTP.assertFinished()
    }
}
