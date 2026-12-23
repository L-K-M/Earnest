import Foundation

/// Ordered shortcuts belong to this Mac. A restored server can reuse IDs, so
/// bind the preference to the same identity and generation as the offline data.
struct SidebarPins {
    private let defaults: UserDefaults
    private var key: String?
    private(set) var items: [ListScope] = []

    init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
    }

    var available: Bool { key != nil }

    mutating func bind(identity: AccountIdentity?, generation: String?) {
        guard let identity, let generation, !generation.isEmpty else {
            key = nil
            items = []
            return
        }
        let next = "sidebar.pins.\(identity.cacheKey)\n\(generation)"
        guard key != next else { return }
        key = next
        var seen = Set<ListScope>()
        items = (defaults.stringArray(forKey: next) ?? []).compactMap(ListScope.init(stored:))
            .filter { seen.insert($0).inserted }
    }

    mutating func toggle(_ scope: ListScope) {
        guard let key else { return }
        if let index = items.firstIndex(of: scope) {
            items.remove(at: index)
        } else {
            items.append(scope)
        }
        defaults.set(items.map(\.stored), forKey: key)
    }
}
