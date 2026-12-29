import Foundation

/// Bounded exponential backoff with jitter for reconnecting an interrupted
/// event stream. A proxy or server that closes every connection immediately
/// must not turn the reconnect loop into a request-per-second storm, so each
/// failed or instantly-closing attempt waits longer, up to `cap`. Only a
/// stream that stayed open for `healthyStream` was healthy; a server that
/// sends its initial hint and then closes at once is not, because every
/// connection starts with a hint. The next delay after a healthy stream
/// resets to `base`.
public struct ReconnectBackoff: Sendable {
    public let base: Duration
    public let factor: Double
    public let cap: Duration
    /// How long a stream must stay open to count as healthy.
    public let healthyStream: Duration
    /// Returns a multiplier in [-spread, +spread] for one raw delay.
    private let jitter: @Sendable (Duration) -> Double
    private let spread: Double
    private var attempt: Int

    public init(base: Duration = .seconds(1), factor: Double = 2, cap: Duration = .seconds(60),
                healthyStream: Duration = .seconds(30), spread: Double = 0.25,
                jitter: @escaping @Sendable (Duration) -> Double = { _ in Double.random(in: -0.25...0.25) }) {
        self.base = base
        self.factor = factor
        self.cap = cap
        self.healthyStream = healthyStream
        self.jitter = jitter
        self.spread = spread
        self.attempt = 0
    }

    /// The current failure count; zero right after a reset.
    public var currentAttempt: Int { attempt }

    /// The delay before the next reconnect, then advances the attempt.
    public mutating func next() -> Duration {
        let raw = min(cap, base * pow(factor, Double(attempt)))
        attempt += 1
        let multiplier = 1 + max(-spread, min(spread, jitter(raw)))
        return min(cap, max(.zero, raw * multiplier))
    }

    /// A healthy stream: the next failure starts again from `base`.
    public mutating func reset() { attempt = 0 }

    /// Whether a stream that opened at `started` was healthy, given the time
    /// now. Only the time it stayed open counts.
    public func wasHealthy(started: Date, now: Date) -> Bool {
        now.timeIntervalSince(started) >= healthyStream.totalSeconds
    }
}

extension Duration {
    /// The duration in seconds as a Double, for comparisons with `Date` intervals.
    public var totalSeconds: Double {
        let (s, attoseconds) = components
        return Double(s) + Double(attoseconds) / 1_000_000_000_000_000_000
    }
}
