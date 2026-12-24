import CryptoKit
import Foundation

/// What goes wrong, in words for people; the plugin hands the text to Dart.
public struct FolderError: Error, CustomStringConvertible {
    public let code: String
    public let description: String
    init(_ code: String, _ description: String) {
        self.code = code
        self.description = description
    }
    static let stopped = FolderError("stopped", "stopped")
}

/// Folders the person chose in Files, the iOS side of keptbox_folders (K1795). A folder is kept as a bookmark
/// under a name of our own ("ios-folder:<uuid>"), so it is found again after a restart and after it moved, and
/// a stale bookmark is renewed in place without Dart knowing. Files are named by their path below the folder,
/// which is both their id and their path. Nothing here uses UIKit: the tests run it on the Mac.
public final class FolderStore {
    public static let prefix = "ios-folder:"
    private let defaults: UserDefaults
    private let temp: URL
    private let lock = NSLock()
    private var opened: [String: (handle: FileHandle, root: URL, scoped: Bool)] = [:]
    private var seen: [String: Int] = [:]
    private var stops: Set<String> = []

    public init(defaults: UserDefaults = .standard, temp: URL = FileManager.default.temporaryDirectory) {
        self.defaults = defaults
        self.temp = temp
    }

    private func key(_ uri: String) -> String { "keptbox.folders." + uri }

    // MARK: folders

    /// Keeps a folder the person picked. The URL must be readable now (inside the picker's grant).
    public func add(_ url: URL) throws -> (uri: String, name: String) {
        let scoped = url.startAccessingSecurityScopedResource()
        defer { if scoped { url.stopAccessingSecurityScopedResource() } }
        let mark = try url.bookmarkData(options: [], includingResourceValuesForKeys: nil, relativeTo: nil)
        let uri = Self.prefix + UUID().uuidString
        defaults.set(mark, forKey: key(uri))
        return (uri, url.lastPathComponent)
    }

    /// Lets the folder go: its bookmark is removed, nothing on the disk is touched.
    public func forget(_ uri: String) {
        defaults.removeObject(forKey: key(uri))
    }

    /// The folder's place now. Throws when it was never kept or cannot be found any more.
    func root(_ uri: String) throws -> URL {
        guard uri.hasPrefix(Self.prefix), let mark = defaults.data(forKey: key(uri)) else {
            throw FolderError("folders", "This folder is not known on this phone. Choose it again.")
        }
        var stale = false
        let url: URL
        do {
            url = try URL(resolvingBookmarkData: mark, options: [], relativeTo: nil, bookmarkDataIsStale: &stale)
        } catch {
            throw FolderError("folders", "This folder cannot be found any more. Choose it again.")
        }
        if stale, let fresh = try? withAccess(url, { try $0.bookmarkData(options: [], includingResourceValuesForKeys: nil, relativeTo: nil) }) {
            defaults.set(fresh, forKey: key(uri))
        }
        return url
    }

    private func withAccess<T>(_ url: URL, _ body: (URL) throws -> T) rethrows -> T {
        let scoped = url.startAccessingSecurityScopedResource()
        defer { if scoped { url.stopAccessingSecurityScopedResource() } }
        return try body(url)
    }

    /// The file [id] below [root], never anything outside it: no absolute paths, no "..", no links.
    func file(_ root: URL, _ id: String) throws -> URL {
        let parts = id.split(separator: "/", omittingEmptySubsequences: false)
        if id.isEmpty || id.hasPrefix("/") || parts.contains(where: { $0.isEmpty || $0 == "." || $0 == ".." }) {
            throw FolderError("folders", "Not a file of this folder.")
        }
        var url = root
        for p in parts { url.appendPathComponent(String(p), isDirectory: false) }
        // The parts were checked above, so this cannot leave the folder; said again in case that check changes.
        // (Not standardizedFileURL: it drops /private from paths that exist only, and a missing file then
        // looked outside.)
        let base = root.path
        guard url.path.hasPrefix(base.hasSuffix("/") ? base : base + "/") else {
            throw FolderError("folders", "Not a file of this folder.")
        }
        // A link inside the folder could lead anywhere: not followed, as listing does not show it.
        var at = root
        for p in parts {
            at.appendPathComponent(String(p))
            if (try? at.resourceValues(forKeys: [.isSymbolicLinkKey]))?.isSymbolicLink == true {
                throw FolderError("folders", "Not a file of this folder.")
            }
        }
        return url
    }

    // MARK: listing

    /// How many files a listing going on has seen; -1 when none is going on.
    public func listed(_ uri: String) -> Int {
        lock.lock()
        defer { lock.unlock() }
        return seen[uri] ?? -1
    }

    /// Ends a listing going on, in the middle of a big folder too.
    public func stopListing(_ uri: String) {
        lock.lock()
        defer { lock.unlock() }
        if seen[uri] != nil { stops.insert(uri) }
    }

    private func stopped(_ uri: String) -> Bool {
        lock.lock()
        defer { lock.unlock() }
        return stops.contains(uri)
    }

    /// Every file below the folder, however deep: id (= path), path with "/", size, mtime in milliseconds.
    /// Links are left out, as are files of iCloud not yet on the phone (older iOS names them
    /// ".name.icloud"): those are asked for, so that the next run has them.
    public func list(_ uri: String) throws -> [[String: Any]] {
        let root = try root(uri)
        lock.lock()
        seen[uri] = 0
        stops.remove(uri)
        lock.unlock()
        defer {
            lock.lock()
            seen[uri] = nil
            stops.remove(uri)
            lock.unlock()
        }
        return try withAccess(root) { root in
            let keys: [URLResourceKey] = [.isRegularFileKey, .isSymbolicLinkKey, .fileSizeKey, .contentModificationDateKey]
            var failed: Error?
            guard let walk = FileManager.default.enumerator(at: root, includingPropertiesForKeys: keys, options: [], errorHandler: { _, e in
                failed = e
                return true // the rest is still listed
            }) else { throw FolderError("folders", "This folder cannot be read.") }
            let base = root.resolvingSymlinksInPath().pathComponents.count // the walk does not follow links below
            var out: [[String: Any]] = []
            var rows = 0
            for case let url as URL in walk {
                rows += 1
                if rows & 255 == 0, stopped(uri) { throw FolderError.stopped }
                let v = try? url.resourceValues(forKeys: Set(keys))
                if v?.isSymbolicLink == true || v?.isRegularFile != true { continue }
                let name = url.lastPathComponent
                if name.hasPrefix("."), name.hasSuffix(".icloud") {
                    try? FileManager.default.startDownloadingUbiquitousItem(at: url)
                    continue
                }
                let path = url.resolvingSymlinksInPath().pathComponents.dropFirst(base).joined(separator: "/")
                let mtime = Int64(((v?.contentModificationDate ?? Date(timeIntervalSince1970: 0)).timeIntervalSince1970 * 1000).rounded())
                out.append(["id": path, "path": path, "size": Int64(v?.fileSize ?? 0), "mtime": mtime])
                lock.lock()
                seen[uri, default: 0] += 1
                lock.unlock()
            }
            if stopped(uri) { throw FolderError.stopped }
            if out.isEmpty, let failed { throw FolderError("folders", "This folder cannot be read: \(failed.localizedDescription)") }
            return out
        }
    }

    // MARK: reading

    /// Reads through the file system's coordinator, which brings a file of iCloud down first.
    private func coordinated<T>(_ url: URL, writing: Bool = false, _ body: (URL) throws -> T) throws -> T {
        var outer: NSError?
        var result: Result<T, Error> = .failure(FolderError("folders", "This file cannot be read."))
        let c = NSFileCoordinator()
        if writing {
            c.coordinate(writingItemAt: url, options: .forDeleting, error: &outer) { at in result = Result { try body(at) } }
        } else {
            c.coordinate(readingItemAt: url, options: [], error: &outer) { at in result = Result { try body(at) } }
        }
        if let outer { throw FolderError("folders", outer.localizedDescription) }
        return try result.get()
    }

    /// Opens a file for reading in parts: a key for [read] and its size.
    public func open(_ uri: String, _ id: String) throws -> (key: String, size: Int64) {
        let root = try root(uri)
        let scoped = root.startAccessingSecurityScopedResource()
        do {
            let url = try file(root, id)
            let handle = try coordinated(url) { try FileHandle(forReadingFrom: $0) }
            let size = Int64(try handle.seekToEnd())
            let key = UUID().uuidString
            lock.lock()
            opened[key] = (handle, root, scoped)
            lock.unlock()
            return (key, size)
        } catch {
            if scoped { root.stopAccessingSecurityScopedResource() }
            throw error
        }
    }

    /// Up to [count] bytes from [offset]; fewer only at the end.
    public func read(_ key: String, _ offset: Int64, _ count: Int) throws -> Data {
        lock.lock()
        let o = opened[key]
        lock.unlock()
        guard let o else { throw FolderError("folders", "not open") }
        try o.handle.seek(toOffset: UInt64(offset))
        var out = Data()
        while out.count < count, let part = try o.handle.read(upToCount: count - out.count), !part.isEmpty {
            out.append(part)
        }
        return out
    }

    public func close(_ key: String) {
        lock.lock()
        let o = opened.removeValue(forKey: key)
        lock.unlock()
        guard let o else { return }
        try? o.handle.close()
        if o.scoped { o.root.stopAccessingSecurityScopedResource() }
    }

    /// The SHA-256 of a file as it is now, in hex.
    public func sha256(_ uri: String, _ id: String) throws -> String {
        let root = try root(uri)
        return try withAccess(root) { root in
            try coordinated(try file(root, id)) { url in
                let h = try FileHandle(forReadingFrom: url)
                defer { try? h.close() }
                var digest = SHA256()
                while let part = try h.read(upToCount: 1 << 20), !part.isEmpty { digest.update(data: part) }
                return digest.finalize().map { String(format: "%02x", $0) }.joined()
            }
        }
    }

    /// The file's address on the phone.
    public func documentURL(_ uri: String, _ id: String) throws -> String {
        try file(try root(uri), id).absoluteString
    }

    // MARK: deleting

    /// Whether files of this folder can be deleted. Files grants writing with the folder, so there is no
    /// second question as on Android; the app asks the person before it deletes anything.
    public func canDelete(_ uri: String) -> Bool {
        guard let root = try? root(uri) else { return false }
        return withAccess(root) { FileManager.default.isWritableFile(atPath: $0.path) }
    }

    /// Deletes one file of the folder for good (as Android's folders do): false when it was not there.
    public func delete(_ uri: String, _ id: String) throws -> Bool {
        let root = try root(uri)
        return try withAccess(root) { root in
            let url = try file(root, id)
            var dir: ObjCBool = false
            guard FileManager.default.fileExists(atPath: url.path, isDirectory: &dir) else { return false }
            if dir.boolValue { throw FolderError("folders", "Not a file of this folder.") }
            try coordinated(url, writing: true) { try FileManager.default.removeItem(at: $0) }
            return true
        }
    }
}

/// How hot the phone is, as the app counts it: 0 fine, 1 too hot for what starts by itself, 2 too hot for
/// anything. iOS says no temperature, only its own state.
public func heatLevel(_ state: ProcessInfo.ThermalState) -> Int {
    switch state {
    case .serious: return 1
    case .critical: return 2
    default: return 0
    }
}
