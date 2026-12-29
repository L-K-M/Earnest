import Foundation
import XCTest
import EarnestKit
@testable import Earnest

/// Reading one feed or one folder from the sidebar, as the web and Android
/// clients can.
@MainActor final class FeedListTests: XCTestCase {
    private func entryJSON(_ id: Int64, subscription: Int64, _ title: String) -> String {
        """
        {"id":\(id),"subscription_id":\(subscription),"feed_id":\(subscription + 100),"seq":\(id),"title":"\(title)","url":"https://publisher.test/\(id)","author":"Ada","first_seen_at":"2026-11-04T08:00:00Z","rev":1,"deleted":false,"state":{"principal":7,"entry_id":\(id),"state_rev":0,"seen":{"value":"unseen","rev":0,"occurred_at":"2026-11-04T08:00:00Z","actor":0,"source":""},"shelf":{"value":"none","rev":0,"occurred_at":"2026-11-04T08:00:00Z","actor":0,"source":""},"kept":{"value":false,"rev":0,"occurred_at":"2026-11-04T08:00:00Z","actor":0,"source":""}}}
        """
    }

    private func feed(_ id: Int64, _ title: String, folder: Int64 = 0) -> FeedInfo {
        FeedInfo(.object(["id": .integer(id), "title": .string(title), "url": .string("https://feed.test/\(id)"),
                          "folder_id": .integer(folder)]))!
    }

    private func makeModel(_ replies: [ContentHTTP.Reply]) throws -> (AppModel, WindowModel, URLSession) {
        let session = ContentHTTP.install(replies)
        let api = try EarnestAPI(baseURL: URL(string: "https://api.test")!, tokenStore: ContentTokens(), session: session)
        let engine = SyncEngine(store: MemorySyncStore())
        try engine.bootstrap(Cursor(generation: "g", rev: 1))
        try engine.mergeBootstrap(kind: "folders", items: [
            .object(["id": .integer(3), "name": .string("Apple"), "rev": .integer(1), "deleted": .bool(false)]),
            .object(["id": .integer(4), "name": .string("Podcasts"), "parent_id": .integer(3), "rev": .integer(1), "deleted": .bool(false)]),
        ])
        let model = AppModel(api: api, engine: engine, principalID: 7)
        model.loggedIn = true
        model.feeds = [feed(5, "Daring Fireball", folder: 3), feed(6, "Six Colors", folder: 3), feed(7, "xkcd")]
        model.rebuildPresentation()
        return (model, WindowModel(app: model, section: .allArticles), session)
    }

    func testAFeedListsOnlyItsOwnArticles() async throws {
        let (model, window, session) = try makeModel([
            .init(path: "/v1/entries", body: #"{"entries":[\#(entryJSON(43, subscription: 5, "Fireball newest")),\#(entryJSON(41, subscription: 5, "Fireball older"))]}"#,
                  query: "view=all&subscription_id=5&unread_only=false&limit=200&direction=backward"),
        ])
        defer { model.signOut(); session.invalidateAndCancel() }
        window.restoreScope(.feed(5))
        await window.refreshEntries()
        model.rebuildPresentation()
        XCTAssertNil(model.error)
        XCTAssertEqual(window.rows.map(\.id), [43, 41])
        XCTAssertEqual(window.listTitle, "Daring Fireball")
        ContentHTTP.assertFinished()
    }

    func testAFolderListsTheFeedsFiledInIt() async throws {
        let (model, window, session) = try makeModel([
            .init(path: "/v1/entries", body: #"{"entries":[\#(entryJSON(44, subscription: 6, "Six Colors")),\#(entryJSON(43, subscription: 5, "Fireball"))]}"#,
                  query: "view=all&folder_id=3&unread_only=false&limit=200&direction=backward"),
        ])
        defer { model.signOut(); session.invalidateAndCancel() }
        window.restoreScope(.folder(3))
        await window.refreshEntries()
        model.rebuildPresentation()
        XCTAssertEqual(window.rows.map(\.id), [44, 43])
        XCTAssertEqual(window.listTitle, "Apple")
        ContentHTTP.assertFinished()
    }

    func testInitialListFetchesOnePageAndLoadMoreAppendsTheNext() async throws {
        let firstPage = #"{"entries":[\#(entryJSON(46, subscription: 5, "Newest")),\#(entryJSON(45, subscription: 5, "Older"))],"next_cursor":"c1"}"#
        let secondPage = #"{"entries":[\#(entryJSON(44, subscription: 5, "Oldest")),\#(entryJSON(43, subscription: 5, "Last"))],"next_cursor":null}"#
        let (model, window, session) = try makeModel([
            .init(path: "/v1/entries", body: firstPage,
                  query: "view=all&unread_only=false&limit=200&direction=backward"),
            .init(path: "/v1/entries", body: secondPage,
                  query: "view=all&unread_only=false&limit=200&direction=backward&cursor=c1"),
            .init(path: "/v1/entries", body: firstPage,
                  query: "view=all&unread_only=false&limit=200&direction=backward"),
            .init(path: "/v1/entries", body: secondPage,
                  query: "view=all&unread_only=false&limit=200&direction=backward&cursor=c1"),
        ])
        defer { model.signOut(); session.invalidateAndCancel() }

        await window.refreshEntries()
        model.rebuildPresentation()
        XCTAssertEqual(window.rows.map(\.id), [46, 45], "The first visit fetches one bounded page")
        XCTAssertTrue(window.hasMoreEntries)
        XCTAssertEqual(window.nextPageCursor, "c1")

        await window.loadMoreEntries()
        model.rebuildPresentation()
        XCTAssertEqual(window.rows.map(\.id), [46, 45, 44, 43], "Load More appends the next page")
        XCTAssertFalse(window.hasMoreEntries)
        XCTAssertNil(window.nextPageCursor)

        await window.refreshEntries()
        model.rebuildPresentation()
        XCTAssertEqual(window.rows.map(\.id), [46, 45, 44, 43],
                       "Refresh keeps the two pages the reader had loaded")
        ContentHTTP.assertFinished()
    }

    /// Articles another list already loaded stay out of a feed's list until
    /// its own fetch arrives, and leaving the feed brings them back.
    func testRowsFollowTheScopeAndAllArticlesLeavesIt() async throws {
        let (model, window, session) = try makeModel([
            .init(path: "/v1/entries", body: #"{"entries":[\#(entryJSON(45, subscription: 7, "xkcd")),\#(entryJSON(43, subscription: 5, "Fireball"))]}"#,
                  query: "view=all&unread_only=false&limit=200&direction=backward"),
        ])
        defer { model.signOut(); session.invalidateAndCancel() }
        await window.refreshEntries()
        model.rebuildPresentation()
        XCTAssertEqual(window.rows.map(\.id), [45, 43])
        window.go(to: .feed(7))
        XCTAssertEqual(window.listScope, .feed(7))
        XCTAssertEqual(window.rows.map(\.id), [45], "a feed's list shows only that feed at once")
        window.go(to: .later)
        XCTAssertNil(window.listScope, "another place leaves the feed")
        window.go(to: .feed(5))
        XCTAssertEqual(window.section, .allArticles)
        XCTAssertEqual(window.listScope, .feed(5))
        window.go(to: .allArticles)
        XCTAssertNil(window.listScope)
        XCTAssertEqual(window.section, .allArticles)
        ContentHTTP.assertFinished()
    }

    func testTheTreeNestsFoldersAndKeepsEveryFeedReachable() {
        let folders = [
            FolderInfo(id: 3, name: "Apple"),
            FolderInfo(id: 4, name: "podcasts", parentID: 3),
            FolderInfo(id: 8, name: "Orphan", parentID: 99),
            FolderInfo(id: 9, name: "Loop A", parentID: 10),
            FolderInfo(id: 10, name: "Loop B", parentID: 9),
        ]
        let feeds = [
            feed(5, "six Colors", folder: 3), feed(6, "Daring Fireball", folder: 3),
            feed(7, "ATP", folder: 4), feed(11, "Gone folder", folder: 42), feed(12, "xkcd"),
        ]
        let tree = FeedTree.build(feeds: feeds, folders: folders)
        XCTAssertEqual(tree.folders.map(\.info.name), ["Apple", "Loop A", "Loop B", "Orphan"],
                       "top-level folders sort by name; a missing parent or a cycle puts a folder at the top")
        let apple = tree.folders[0]
        XCTAssertEqual(apple.feeds.map(\.title), ["Daring Fireball", "six Colors"])
        XCTAssertEqual(apple.folders.map(\.info.name), ["podcasts"])
        XCTAssertEqual(apple.folders[0].feeds.map(\.title), ["ATP"])
        XCTAssertEqual(tree.feeds.map(\.title), ["Gone folder", "xkcd"], "a feed in a missing folder shows unfiled")
    }

    func testPinCommandOnlyTargetsTheVisibleSource() throws {
        let (model, window, session) = try makeModel([])
        defer { model.signOut(); session.invalidateAndCancel() }
        window.restoreScope(.folder(3))
        XCTAssertEqual(window.pinTarget, .folder(3))
        window.search.query = "garden"
        window.submitSearch()
        XCTAssertEqual(window.section, .search)
        XCTAssertNil(window.pinTarget)
        window.endSearch()
        XCTAssertEqual(window.pinTarget, .folder(3))
        window.go(to: .feeds)
        window.selectedFeedID = 5
        XCTAssertEqual(window.pinTarget, .feed(5))
        model.feeds.removeAll { $0.id == 5 }
        XCTAssertNil(window.pinTarget)
        window.go(to: .frontPage)
        XCTAssertNil(window.pinTarget)
    }

    func testPinsPersistInOrderForOnlyThisAccountAndGeneration() throws {
        let suite = UUID().uuidString
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let server = URL(string: "https://api.test")!
        let first = try AccountIdentity(server: server, userID: 1, principalID: 7)
        let other = try AccountIdentity(server: server, userID: 2, principalID: 8)
        var pins = SidebarPins(defaults: defaults)
        pins.bind(identity: first, generation: "g")
        pins.toggle(.folder(4))
        pins.toggle(.feed(4))
        pins = SidebarPins(defaults: defaults)
        pins.bind(identity: first, generation: "g")
        XCTAssertEqual(pins.items, [.folder(4), .feed(4)])
        pins.bind(identity: nil, generation: nil)
        XCTAssertFalse(pins.available)
        XCTAssertTrue(pins.items.isEmpty)
        pins.bind(identity: other, generation: "g")
        XCTAssertTrue(pins.items.isEmpty)
        pins.bind(identity: first, generation: "restored")
        XCTAssertTrue(pins.items.isEmpty)
        pins.bind(identity: first, generation: "g")
        pins.toggle(.folder(4))
        XCTAssertEqual(pins.items, [.feed(4)])
    }

    func testPinsResolveNestedSourcesWithLiveTitlesAndSkipRemovedItems() {
        let folders = [FolderInfo(id: 3, name: "Apple"), FolderInfo(id: 4, name: "Podcasts", parentID: 3)]
        let tree = FeedTree.build(feeds: [feed(4, "Renamed", folder: 4)], folders: folders)
        let nodes = SubscriptionNode.nodes(tree)
        let shortcuts = SubscriptionNode.shortcuts([.feed(4), .folder(99), .feed(7), .folder(4)], in: nodes)
        XCTAssertEqual(shortcuts.map(\.scope), [.feed(4), .folder(4)])
        guard case .feed(let subscription) = shortcuts.first?.kind else { return XCTFail("Missing feed shortcut") }
        XCTAssertEqual(subscription.displayTitle, "Renamed")
        XCTAssertEqual(nodes.first?.children?.first?.children?.first?.scope, .feed(4))
    }

    func testScopesSurviveAsSceneStorage() {
        XCTAssertEqual(ListScope(stored: ListScope.feed(12).stored), .feed(12))
        XCTAssertEqual(ListScope(stored: ListScope.folder(3).stored), .folder(3))
        XCTAssertNil(ListScope(stored: ""))
        XCTAssertNil(ListScope(stored: "feed:0"))
        XCTAssertNil(ListScope(stored: "label:4"))
    }

    func testThePaletteOpensFeedsAndFolders() throws {
        let (model, window, session) = try makeModel([])
        defer { model.signOut(); session.invalidateAndCancel() }
        let commands = window.paletteCommands()
        let fireball = try XCTUnwrap(commands.first { $0.title == "Feed: Daring Fireball" })
        XCTAssertTrue(commands.contains { $0.title == "Folder: Podcasts" })
        fireball.action()
        XCTAssertEqual(window.listScope, .feed(5))
    }
}
