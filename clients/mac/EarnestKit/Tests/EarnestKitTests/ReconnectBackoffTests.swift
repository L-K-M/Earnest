import Foundation
import Testing
@testable import EarnestKit

@Suite struct ReconnectBackoffTests {
    @Test func delaysGrowExponentiallyUntilTheCap() {
        var backoff = ReconnectBackoff(base: .seconds(1), factor: 2, cap: .seconds(8), jitter: { _ in 0 })
        #expect(backoff.next().totalSeconds == 1)
        #expect(backoff.next().totalSeconds == 2)
        #expect(backoff.next().totalSeconds == 4)
        #expect(backoff.next().totalSeconds == 8)
        #expect(backoff.next().totalSeconds == 8, "The cap bounds every later delay")
        #expect(backoff.currentAttempt == 5)
    }

    @Test func resetStartsAgainFromTheBase() {
        var backoff = ReconnectBackoff(base: .seconds(3), factor: 2, cap: .seconds(60), jitter: { _ in 0 })
        #expect(backoff.next().totalSeconds == 3)
        #expect(backoff.next().totalSeconds == 6)
        backoff.reset()
        #expect(backoff.currentAttempt == 0)
        #expect(backoff.next().totalSeconds == 3)
    }

    @Test func jitterStaysWithinSpreadAndNeverExceedsTheCap() {
        var up = ReconnectBackoff(base: .seconds(10), factor: 2, cap: .seconds(60), jitter: { _ in 0.25 })
        #expect(up.next().totalSeconds == 12.5)
        var down = ReconnectBackoff(base: .seconds(10), factor: 2, cap: .seconds(60), jitter: { _ in -0.25 })
        #expect(down.next().totalSeconds == 7.5)
        var capped = ReconnectBackoff(base: .seconds(30), factor: 2, cap: .seconds(60), jitter: { _ in 0.25 })
        #expect(capped.next().totalSeconds == 37.5)
        #expect(capped.next().totalSeconds == 60, "Positive jitter past the cap is clamped to the cap")
    }

    @Test func aHealthyStreamIsAHintOrALongOpenConnection() {
        var backoff = ReconnectBackoff(base: .seconds(1), cap: .seconds(60), healthyStream: .seconds(30))
        _ = backoff.next()
        _ = backoff.next()
        let started = Date()
        #expect(backoff.wasHealthy(started: started, deliveredHint: true, now: started))
        #expect(backoff.wasHealthy(started: started, deliveredHint: false, now: started.addingTimeInterval(30)))
        #expect(!backoff.wasHealthy(started: started, deliveredHint: false, now: started.addingTimeInterval(29)))
        backoff.reset()
        #expect(backoff.currentAttempt == 0)
    }
}
