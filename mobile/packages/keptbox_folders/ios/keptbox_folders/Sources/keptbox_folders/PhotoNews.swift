import Foundation
import Photos

/// What changed among the iPhone's photos since a look (ADR 0089; Android: PhotoNews.java). From iOS 16 the library keeps a
/// list of its changes, and a token says how far one has read it. That token, written down, is the mark. Before iOS 16,
/// or when only some photos are shown to the app, nothing can be said and all are looked at.
enum PhotoNews {
    private static let most = 2000 // changed at once: a look through all is as good
    private static let week: TimeInterval = 7 * 24 * 60 * 60
    private static let noticed = "photos-noticed", done = "photos-done", doneFor = "photos-done-for", wholeAt = "photos-whole-at"
    private static var kept: UserDefaults { .standard }

    static func mark() -> String? {
        guard #available(iOS 16, *), PHPhotoLibrary.authorizationStatus(for: .readWrite) == .authorized else { return nil }
        let token = PHPhotoLibrary.shared().currentChangeToken
        return (try? NSKeyedArchiver.archivedData(withRootObject: token, requiringSecureCoding: true))?.base64EncodedString()
    }

    /// The photos and films changed after [mark]; nil when that cannot be told: too long ago, too many, or an album that is
    /// backed up has other photos in it than before, which is no change of a photo.
    private static func since(_ mark: String?, albums: Set<String>?) -> [String]? {
        guard #available(iOS 16, *), PHPhotoLibrary.authorizationStatus(for: .readWrite) == .authorized,
              let data = mark.flatMap({ Data(base64Encoded: $0) }),
              let token = try? NSKeyedUnarchiver.unarchivedObject(ofClass: PHPersistentChangeToken.self, from: data),
              let changes = try? PHPhotoLibrary.shared().fetchPersistentChanges(since: token) else { return nil }
        var out: Set<String> = []
        for change in changes {
            guard let photos = try? change.changeDetails(for: .asset), let lists = try? change.changeDetails(for: .assetCollection) else { return nil }
            out.formUnion(photos.insertedLocalIdentifiers)
            out.formUnion(photos.updatedLocalIdentifiers)
            if let albums, !lists.updatedLocalIdentifiers.isDisjoint(with: albums) || !lists.insertedLocalIdentifiers.isDisjoint(with: albums) { return nil }
            if out.count > most { return nil }
        }
        return Array(out)
    }

    /// For a run: the mark of now, and what came after the last look that left nothing.
    static func news(key: String, albums: Set<String>?, whole: Bool, week due: Bool) -> [String: Any] {
        guard let now = mark() else { return [:] } // before the look: what comes meanwhile is for the next one
        let late = due && Date().timeIntervalSince1970 - kept.double(forKey: wholeAt) >= week
        if late { kept.set(Date().timeIntervalSince1970, forKey: wholeAt) } // that run, and not every one until nothing is left
        guard !whole, !late, key == kept.string(forKey: doneFor), let ids = since(kept.string(forKey: done), albums: albums) else { return ["mark": now] }
        return ["mark": now, "changed": ids.isEmpty ? [:] : ["*": ids]]
    }

    static func looked(_ mark: String, key: String, whole: Bool) {
        kept.set(mark, forKey: done)
        kept.set(key, forKey: doneFor)
        if whole { kept.set(Date().timeIntervalSince1970, forKey: wholeAt) }
    }

    /// A run begins, and sees all there is until now.
    static func begins() { kept.set(mark(), forKey: noticed) }

    /// For opening the app: whether something changed since a run last began, or what is chosen is not what was looked at.
    static func changed(key: String, albums: Set<String>?) -> Bool? {
        guard let now = mark() else { return nil }
        guard key == kept.string(forKey: doneFor), let ids = since(kept.string(forKey: noticed), albums: albums) else { return true }
        if ids.isEmpty { kept.set(now, forKey: noticed) }
        return !ids.isEmpty
    }

    static func forget() { [noticed, done, doneFor, wholeAt].forEach(kept.removeObject) }
}
