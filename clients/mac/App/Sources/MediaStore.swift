import AppKit
import Foundation
import ImageIO
import EarnestKit

/// Thumbnails and feed icons for one account. Hits and misses are remembered
/// in memory for the life of the store, keyed by identity and path so one
/// account's images never reach another's rows; misses are memory-only so a
/// 404 does not retry every time a row scrolls past. Paths carrying `?v=`
/// also persist in the identity's cache, which is safe because the server
/// never changes the content behind a version.
@MainActor final class MediaStore {
    private let memory = NSCache<NSString, NSImage>()
    /// Enough decoded images for the visible rows and icons; byte cost and
    /// count both keep a long reading session from growing without bound.
    static let defaultMemoryCountLimit = 256
    static let defaultMemoryByteLimit = 64 * 1024 * 1024
    /// Longest edge kept on decode: Retina clarity for the 200 pt feature
    /// image without retaining a full 1200 px bitmap per story.
    static let maxPixelSize = 640
    private var misses: Set<String> = []
    /// When a load last failed; it is not retried for `retryDelay`, so a
    /// broken image does not cost a request every time its row scrolls past.
    private var failures: [String: Date] = [:]
    private static let retryDelay: TimeInterval = 60
    private var loads: [String: Task<Lookup, Never>] = [:]

    /// A load's outcome. Only `absent`, the server's answer that nothing is
    /// stored, is remembered; a failed load is retried on the next ask.
    private enum Lookup {
        case found(NSImage)
        case absent
        case failed
    }
    private let identity: String
    private let api: EarnestAPI?
    private let cache: Cache?

    init(identity: String = "", api: EarnestAPI? = nil, cache: Cache? = nil,
         memoryCountLimit: Int = MediaStore.defaultMemoryCountLimit,
         memoryByteLimit: Int = MediaStore.defaultMemoryByteLimit) {
        self.identity = identity
        self.api = api
        self.cache = cache
        memory.countLimit = memoryCountLimit
        memory.totalCostLimit = memoryByteLimit
    }

    /// The cache's configured bounds, for tests and diagnostics.
    var memoryLimits: (count: Int, bytes: Int) {
        (memory.countLimit, memory.totalCostLimit)
    }

    /// Decoded bitmap footprint attributed to one cached image. NSImage may
    /// keep a compressed or shared representation, so count pixels. A plain
    /// RGBA estimate is enough for eviction and independent of encoder format.
    static func decodedByteCost(of image: NSImage) -> Int {
        let rep = image.representations.first
        let width = rep?.pixelsWide ?? Int(image.size.width)
        let height = rep?.pixelsHigh ?? Int(image.size.height)
        return max(width * height, 1) * 4
    }

    /// Decode from the encoded bytes straight to a bounded bitmap. ImageIO
    /// reads the header first and never keeps the full source resolution in
    /// the returned image, unlike NSImage(data:).
    nonisolated static func downsampledImage(from data: Data, maxPixelSize: Int = MediaStore.maxPixelSize) -> NSImage? {
        let sourceOptions: [CFString: Any] = [kCGImageSourceShouldCache: false]
        guard let source = CGImageSourceCreateWithData(data as CFData, sourceOptions as CFDictionary) else { return nil }
        let thumbnailOptions: [CFString: Any] = [
            kCGImageSourceCreateThumbnailFromImageAlways: true,
            kCGImageSourceCreateThumbnailWithTransform: true,
            kCGImageSourceShouldCacheImmediately: true,
            kCGImageSourceThumbnailMaxPixelSize: maxPixelSize,
        ]
        guard let cgImage = CGImageSourceCreateThumbnailAtIndex(source, 0, thumbnailOptions as CFDictionary) else { return nil }
        return NSImage(cgImage: cgImage, size: NSSize(width: cgImage.width, height: cgImage.height))
    }

    /// The image at a server media path, or nil when there is none or it
    /// cannot be loaded. Concurrent asks for one path share a single load.
    func image(for path: String) async -> NSImage? {
        let key = "\(identity)\n\(path)"
        if let image = memory.object(forKey: key as NSString) { return image }
        if misses.contains(key) { return nil }
        if let failed = failures[key], Date().timeIntervalSince(failed) < Self.retryDelay { return nil }
        guard api != nil else { return nil }
        let load = loads[key] ?? startLoad(key: key, path: path)
        switch await load.value {
        case .found(let image):
            failures[key] = nil
            memory.setObject(image, forKey: key as NSString, cost: Self.decodedByteCost(of: image))
            return image
        case .absent:
            misses.insert(key)
            return nil
        case .failed:
            failures[key] = Date()
            return nil
        }
    }

    /// The image already in memory, without loading: a recycled row shows
    /// it at once instead of flashing an empty slot.
    func cachedImage(for path: String) -> NSImage? {
        memory.object(forKey: "\(identity)\n\(path)" as NSString)
    }

    private func startLoad(key: String, path: String) -> Task<Lookup, Never> {
        let task: Task<Lookup, Never> = Task { [weak self] in
            defer { self?.loads[key] = nil }
            guard let self, let api = self.api else { return .failed }
            let versioned = path.contains("?v=")
            // SQLite reads and writes run off the main actor so scrolling a
            // list of new images does not wait on the database.
            let cache = self.cache
            if versioned {
                let cached: NSImage? = await Task.detached(priority: .utility) {
                    guard let data = try? cache?.media(path: path) else { return nil }
                    return Self.downsampledImage(from: data)
                }.value
                if let cached { return .found(cached) }
            }
            let fetched: Data?
            do { fetched = try await api.media(path: path) } catch { return .failed }
            guard let data = fetched else { return .absent }
            let decoded = await Task.detached(priority: .utility) { Self.downsampledImage(from: data) }.value
            guard let image = decoded else { return .failed }
            if versioned { Task.detached(priority: .utility) { try? cache?.saveMedia(path: path, data: data) } }
            return .found(image)
        }
        loads[key] = task
        return task
    }
}
