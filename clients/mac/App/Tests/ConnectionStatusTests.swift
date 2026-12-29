import Foundation
import XCTest
import EarnestKit
@testable import Earnest

/// The connection note carries a typed status so the front-page masthead and
/// the sidebar foot label it honestly (R40).
@MainActor final class ConnectionStatusTests: XCTestCase {
    private func makeModel() -> AppModel {
        let model = AppModel(api: nil, engine: SyncEngine(store: MemorySyncStore()), principalID: 7)
        model.loggedIn = true
        return model
    }

    func testAConnectionFailureIsTypedOffline() {
        let model = makeModel()
        defer { model.signOut() }
        model.report(URLError(.notConnectedToInternet))
        XCTAssertEqual(model.connectionStatus, .offline)
        XCTAssertNotNil(model.connectionNote)
    }

    func testClearingTheNoteResetsTheStatusToOk() {
        let model = makeModel()
        defer { model.signOut() }
        model.setConnectionNote("Live updates interrupted; retrying.", .retrying)
        XCTAssertEqual(model.connectionStatus, .retrying)
        model.setConnectionNote(nil)
        XCTAssertEqual(model.connectionStatus, .ok)
        XCTAssertNil(model.connectionNote)
    }

    func testTheMastheadOnlyClaimsOfflineForARealOutage() {
        XCTAssertNil(FrontPageView.mastheadSuffix(.ok))
        XCTAssertNil(FrontPageView.mastheadSuffix(.degraded))
        XCTAssertEqual(FrontPageView.mastheadSuffix(.offline), " · Offline")
        XCTAssertEqual(FrontPageView.mastheadSuffix(.retrying), " · Live updates interrupted")
    }

    /// A stale counts failure used to hide behind "Updated just now"; now it
    /// leads the sidebar foot.
    func testCountsErrorLeadsTheStatusLine() {
        let model = makeModel()
        defer { model.signOut() }
        model.lastSyncedAt = Date()
        model.unreadCountsError = "Counts could not be refreshed."
        let line = model.syncStatusLine(now: Date())
        XCTAssertEqual(line, "Counts could not be refreshed.")
    }

    func testStatusLineJoinsNoteAndWaitingChanges() {
        let model = makeModel()
        defer { model.signOut() }
        model.lastSyncedAt = Date()
        model.pendingOps = 2
        model.setConnectionNote("Live updates interrupted; retrying.", .retrying)
        XCTAssertEqual(model.syncStatusLine(now: Date()),
                       "Live updates interrupted; retrying. 2 changes waiting to sync.")
    }

    func testStatusLineFallsBackToTheLastSyncedTime() {
        let model = makeModel()
        defer { model.signOut() }
        model.lastSyncedAt = Date()
        XCTAssertEqual(model.syncStatusLine(now: Date()), "Updated just now")
        model.lastSyncedAt = Date().addingTimeInterval(-3600)
        XCTAssertTrue(model.syncStatusLine(now: Date()).hasPrefix("Updated "))
        XCTAssertFalse(model.syncStatusLine(now: Date()).contains("just now"))
    }
}
