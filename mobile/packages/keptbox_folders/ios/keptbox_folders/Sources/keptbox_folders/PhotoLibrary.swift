import Flutter
import ImageIO
import KeptboxFoldersCore
import Photos
import UIKit
import UniformTypeIdentifiers

/// The iPhone's photos as KeptBox shows and keeps them (Android: PhoneLibrary.kt, FoldersPlugin.java). A photo here can be
/// several files: as it was taken and as it was edited, a picture and the film of a Live Photo. KeptBox keeps one: what the
/// person sees, with the film in it. Its name, length and bytes are always told of that one, so that "backed up", which is
/// what people delete by, is told by the same thing everywhere (ADR 0088).
///
/// One for the whole app: it is asked through this plugin, also in the background, and through the app's own channel.
public final class PhotoLibrary {
    public static let shared = PhotoLibrary()

    private let work = DispatchQueue(label: "app.keptbox.photos", qos: .userInitiated, attributes: .concurrent)
    private let few = DispatchSemaphore(value: 3) // pictures and files at once
    private let lock = NSLock()
    private var known: [String: (changed: Date?, kept: Kept)] = [:] // asking a photo for its files takes a while, and a list asks for all
    private lazy var place = FileManager.default.temporaryDirectory.appendingPathComponent("kept-photos", isDirectory: true)

    private struct Kept {
        let name: String, mime: String
        let size: Int64 // 0: iOS does not say
        let file: PHAssetResource
        let film: PHAssetResource?
        let kind: FilmInPhoto.Kind?
        let whole: Bool // false: there is more to it, which KeptBox does not get
    }

    /// The answer to a call, or false when it is not one about photos.
    public func answer(_ call: FlutterMethodCall, _ result: @escaping FlutterResult) -> Bool {
        let a = call.arguments as? [String: Any] ?? [:]
        func later(_ job: @escaping () throws -> Any?) {
            work.async {
                let answer: Any?
                do { answer = try job() } catch { answer = FlutterError(code: "media", message: "\(error.localizedDescription)", details: nil) }
                DispatchQueue.main.async { result(answer) }
            }
        }
        let id = a["id"] as? String ?? ""
        let ids = a["ids"] as? [String] ?? []
        switch call.method {
        case "mediaAccess", "canReadPhotos": result(mayRead)
        case "mediaPage":
            later { [self] in
                page(video: a["video"] as? Bool ?? false, album: a["album"] as? String, before: (a["before"] as? NSNumber)?.int64Value,
                     last: a["last"] as? String, limit: min(max((a["limit"] as? NSNumber)?.intValue ?? 1, 1), 500), only: a["ids"] as? [String])
            }
        case "mediaFolders": later { [self] in folders() }
        case "mediaFolderCounts": later { [self] in counts(a["changes"] as? [[Any]] ?? []) }
        case "mediaPresent": later { [self] in sizes(ids) }
        case "mediaTouched": // anything written to it changes the date, a heart too
            later { [self] in Dictionary(assets(ids).map { ($0.localIdentifier, "\($0.modificationDate?.timeIntervalSince1970 ?? 0)") }, uniquingKeysWith: { a, _ in a }) }
        case "photoSizes": later { [self] in sizes(ids).filter { $0.value > 0 } } // one left out is not known
        case "mediaDetails": later { [self] in assets([id]).first.map(details) ?? [:] }
        case "mediaThumb": later { [self] in one { assets([id]).first.flatMap { picture($0, whole: (a["whole"] as? NSNumber)?.intValue) }.map { FlutterStandardTypedData(bytes: $0) } } }
        case "mediaSynced": later { [self] in (assets([id.isEmpty ? a["asset"] as? String ?? "" : id]).first.flatMap(kept)?.size ?? 0) > 0 }
        case "mediaDated": result(true) // it was given its date as it was put there
        case "findPhoto":
            let name = a["name"] as? String ?? "", size = (a["size"] as? NSNumber)?.int64Value ?? -1
            later { [self] in find([(name, size)])["\(name)|\(size)"] }
        case "findPhotos":
            let names = a["names"] as? [String] ?? [], sizes = (a["sizes"] as? [NSNumber] ?? []).map { $0.int64Value }
            later { [self] in names.count == sizes.count ? find(Array(zip(names, sizes))) : [:] }
        case "photoFile": later { [self] in try one { try assets([id]).first.flatMap { try file($0, whole: a["whole"] as? Bool ?? false)?.path } } }
        case "savePhoto":
            let path = a["path"] as? String ?? "", name = a["name"] as? String ?? "", video = a["video"] as? Bool ?? false
            let taken = (a["taken"] as? NSNumber).map { Date(timeIntervalSince1970: $0.doubleValue / 1000) }
            later { [self] in try one { try add(URL(fileURLWithPath: path), name: name, video: video, taken: taken) } }
        case "forgetPhotoFiles":
            later { [self] in try? FileManager.default.removeItem(at: place); return nil }
        case "photoNews":
            let key = a["key"] as? String ?? "", albums = (a["albums"] as? [String]).map(Set.init)
            later { PhotoNews.news(key: key, albums: albums, whole: a["whole"] as? Bool ?? false, week: a["week"] as? Bool ?? false) }
        case "photosLooked":
            PhotoNews.looked(a["mark"] as? String ?? "", key: a["key"] as? String ?? "", whole: a["whole"] as? Bool ?? false)
            result(nil)
        case "photosChanged":
            let key = a["key"] as? String ?? "", albums = (a["albums"] as? [String]).map(Set.init)
            later { PhotoNews.changed(key: key, albums: albums) }
        case "runStarts": later { PhotoNews.begins(); return nil }
        case "disarm": // signed out, or no backup any more
            PhotoNews.forget()
            result(nil)
        case "photoPath": result(nil) // iOS gives no path to a photo of the library
        default: return false
        }
        return true
    }

    private func sizes(_ ids: [String]) -> [String: Int64] {
        Dictionary(assets(ids).map { ($0.localIdentifier, kept($0)?.size ?? 0) }, uniquingKeysWith: { a, _ in a })
    }

    private func one<T>(_ job: () throws -> T) rethrows -> T {
        few.wait()
        defer { few.signal() }
        return try job()
    }

    private var mayRead: Bool {
        let s = PHPhotoLibrary.authorizationStatus(for: .readWrite)
        return s == .authorized || s == .limited
    }

    // MARK: which photos

    private func newest(_ more: NSPredicate? = nil) -> PHFetchOptions {
        let o = PHFetchOptions()
        o.sortDescriptors = [NSSortDescriptor(key: "creationDate", ascending: false)]
        let kinds = NSPredicate(format: "mediaType == %d || mediaType == %d", PHAssetMediaType.image.rawValue, PHAssetMediaType.video.rawValue)
        o.predicate = more.map { NSCompoundPredicate(andPredicateWithSubpredicates: [kinds, $0]) } ?? kinds
        return o // hidden ones stay out: the person hid them
    }

    private func assets(_ ids: [String]) -> [PHAsset] {
        guard mayRead, !ids.isEmpty else { return [] }
        var out: [PHAsset] = []
        for from in stride(from: 0, to: ids.count, by: 500) {
            PHAsset.fetchAssets(withLocalIdentifiers: Array(ids[from..<min(from + 500, ids.count)]), options: nil)
                .enumerateObjects { a, _, _ in if a.mediaType == .image || a.mediaType == .video { out.append(a) } }
        }
        return out
    }

    /// The albums, as photo_manager names them for the backup: all photos first, then one's own, then those iOS makes.
    private func albums() -> [PHAssetCollection] {
        guard mayRead else { return [] }
        var all: [PHAssetCollection] = [], own: [PHAssetCollection] = [], made: [PHAssetCollection] = []
        PHAssetCollection.fetchAssetCollections(with: .smartAlbum, subtype: .any, options: nil).enumerateObjects { c, _, _ in
            switch c.assetCollectionSubtype {
            case .smartAlbumUserLibrary: all.append(c)
            case .smartAlbumAllHidden, .smartAlbumRecentlyAdded, .smartAlbumUnableToUpload: break
            // iOS's own lists, such as what was saved lately, have numbers Apple gives no name.
            default: if c.assetCollectionSubtype.rawValue < 1000 { made.append(c) }
            }
        }
        PHAssetCollection.fetchAssetCollections(with: .album, subtype: .any, options: nil).enumerateObjects { c, _, _ in own.append(c) }
        return all + own + made
    }

    private func everything() -> String { albums().first { $0.assetCollectionSubtype == .smartAlbumUserLibrary }?.localIdentifier ?? "" }

    private func time(_ a: PHAsset) -> Int64 { a.creationDate.map { Int64(($0.timeIntervalSince1970 * 1000).rounded(.down)) } ?? 0 }

    /// [only]: those of the album that are among these.
    private func page(video: Bool, album: String?, before: Int64?, last: String?, limit: Int, only: [String]?) -> [[Any]] {
        guard mayRead else { return [] }
        var kind = NSPredicate(format: "mediaType == %d", (video ? PHAssetMediaType.video : .image).rawValue)
        if let only { kind = NSCompoundPredicate(andPredicateWithSubpredicates: [kind, NSPredicate(format: "localIdentifier IN %@", only)]) }
        let all: PHFetchResult<PHAsset>
        if let album {
            guard let c = PHAssetCollection.fetchAssetCollections(withLocalIdentifiers: [album], options: nil).firstObject else { return [] }
            all = PHAsset.fetchAssets(in: c, options: newest(kind))
        } else {
            all = PHAsset.fetchAssets(with: newest(kind))
        }
        // Where the page before ended: the list is by time, so it is found by halves. Those of one moment go by their id,
        // which iOS does not sort by.
        var from = 0
        if let before {
            var high = all.count
            while from < high {
                let mid = (from + high) / 2
                if time(all.object(at: mid)) > before { from = mid + 1 } else { high = mid }
            }
        }
        var rows: [(date: Int64, asset: PHAsset)] = []
        while from < all.count {
            let a = all.object(at: from), t = time(a)
            if rows.count >= limit, t != rows.last?.date { break }
            from += 1
            if let before, let last, t == before, a.localIdentifier >= last { continue }
            rows.append((t, a))
        }
        rows.sort { $0.date != $1.date ? $0.date > $1.date : $0.asset.localIdentifier > $1.asset.localIdentifier }
        let bucket = album ?? everything()
        return rows.prefix(limit).map { t, a in
            let k = kept(a)
            return [a.localIdentifier, k?.name ?? "", k?.size ?? 0, t, k?.mime ?? "", bucket,
                    Int64(a.modificationDate?.timeIntervalSince1970 ?? 0), video ? Int64(a.duration * 1000) : 0]
        }
    }

    private func folders() -> [[Any]] {
        albums().compactMap { c in
            let inside = PHAsset.fetchAssets(in: c, options: newest())
            guard inside.count > 0 else { return nil }
            let covers = (0..<min(4, inside.count)).map { inside.object(at: $0) }.map { [$0.localIdentifier, $0.mediaType == .video] as [Any] }
            return [c.localIdentifier, c.localizedTitle ?? "", inside.count, covers, c.assetCollectionType == .smartAlbum]
        }
    }

    /// Only of the photos whose state changed: by how much the backed up and the waiting ones of each album changed.
    private func counts(_ changes: [[Any]]) -> [String: [Int]] {
        var of: [String: (backedUp: Int, uploading: Int)] = [:]
        let here = Dictionary(assets(changes.compactMap { $0.first as? String }).map { ($0.localIdentifier, $0) }, uniquingKeysWith: { a, _ in a })
        for c in changes where c.count == 5 {
            guard let id = c[0] as? String, let asset = here[id] else { continue }
            var up = 0, waits = 0
            for (at, delta) in [(1, -1), (3, 1)] {
                let receipt = (c[at] as? NSNumber)?.int64Value
                if let receipt, receipt < 0 || receipt == kept(asset)?.size { up += delta } else if c[at + 1] as? Bool == true { waits += delta }
            }
            if up != 0 || waits != 0 { of[id] = (up, waits) }
        }
        guard !of.isEmpty else { return [:] }
        var out: [String: [Int]] = [:]
        for c in albums() {
            var sum = [0, 0]
            func add(_ id: String) {
                guard let d = of[id] else { return }
                sum[0] += d.backedUp
                sum[1] += d.uploading
            }
            let some = of.count <= 500 ? newest(NSPredicate(format: "localIdentifier IN %@", Array(of.keys))) : newest()
            PHAsset.fetchAssets(in: c, options: some).enumerateObjects { a, _, _ in add(a.localIdentifier) }
            if sum != [0, 0] { out[c.localIdentifier] = sum }
        }
        return out
    }

    /// The photos of these names and lengths, in one look: "name|size" → its identifier.
    private func find(_ wanted: [(String, Int64)]) -> [String: String] {
        var out: [String: String] = [:]
        guard mayRead, !wanted.isEmpty else { return out }
        let want = Set(wanted.map { "\($0.0)|\($0.1)" })
        PHAsset.fetchAssets(with: newest()).enumerateObjects { [self] asset, _, stop in
            guard let k = kept(asset) else { return }
            let key = "\(k.name)|\(k.size)"
            if want.contains(key), out[key] == nil { out[key] = asset.localIdentifier }
            if out.count == want.count { stop.pointee = true }
        }
        return out
    }

    // MARK: what KeptBox keeps of one

    private func kept(_ asset: PHAsset) -> Kept? {
        lock.lock()
        let had = known[asset.localIdentifier]
        lock.unlock()
        if let had, had.changed == asset.modificationDate { return had.kept }
        let all = PHAssetResource.assetResources(for: asset)
        func first(_ kinds: PHAssetResourceType...) -> PHAssetResource? { kinds.lazy.compactMap { k in all.first { $0.type == k } }.first }
        let video = asset.mediaType == .video
        guard let taken = video ? first(.video, .fullSizeVideo) : first(.photo, .fullSizePhoto),
              let now = video ? first(.fullSizeVideo, .video) : first(.fullSizePhoto, .photo) else { return nil }
        let type = UTType(now.uniformTypeIdentifier)
        let kind: FilmInPhoto.Kind? = type?.conforms(to: .jpeg) == true ? .jpeg : type?.conforms(to: .heic) == true ? .heic : nil
        let film = video ? nil : now.type == .fullSizePhoto ? first(.fullSizePairedVideo, .pairedVideo) : first(.pairedVideo)
        var size = length(now), joins = false
        if let film, let kind, size > 0 {
            let long = length(film)
            joins = long >= 256
            if joins { size += FilmInPhoto.added(kind, film: long) }
        }
        let k = Kept(
            name: now === taken ? taken.originalFilename : keptName(taken.originalFilename, now: type?.preferredFilenameExtension),
            mime: type?.preferredMIMEType ?? "", size: size, file: now, film: joins ? film : nil, kind: kind,
            // The raw picture beside a JPEG, and the others of a burst, would go with it and be nowhere.
            whole: first(.alternatePhoto) == nil && (film == nil || joins) && !(asset.representsBurst && others(asset)))
        lock.lock()
        known[asset.localIdentifier] = (asset.modificationDate, k)
        lock.unlock()
        return k
    }

    private func others(_ asset: PHAsset) -> Bool {
        guard let burst = asset.burstIdentifier else { return false }
        let o = PHFetchOptions()
        o.includeAllBurstAssets = true
        return PHAsset.fetchAssets(withBurstIdentifier: burst, options: o).count > 1
    }

    private func length(_ r: PHAssetResource) -> Int64 {
        let sized = NSSelectorFromString("fileSize") // not in Apple's headers: asked before use, or KVC would end the app
        return r.responds(to: sized) ? (r.value(forKey: "fileSize") as? NSNumber)?.int64Value ?? 0 : 0
    }

    /// The file KeptBox keeps, written out for reading; nil when it is gone. [whole]: only if nothing of the photo is
    /// missing in it, which is what is asked before the phone's own is deleted.
    private func file(_ asset: PHAsset, whole: Bool) throws -> URL? {
        guard let k = kept(asset), k.whole || !whole else { return nil }
        let dir = place.appendingPathComponent(UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        do {
            let safe = k.name.replacingOccurrences(of: "/", with: "_")
            let out = dir.appendingPathComponent(safe.isEmpty ? "photo" : safe)
            try write(k.file, to: out)
            if let film = k.film, let kind = k.kind {
                let beside = dir.appendingPathComponent("film-\(UUID().uuidString)")
                try write(film, to: beside)
                let joined = try FilmInPhoto.join(kind, film: beside, into: out)
                try FileManager.default.removeItem(at: beside)
                if !joined, whole {
                    try FileManager.default.removeItem(at: dir)
                    return nil
                }
            }
            return out
        } catch {
            try? FileManager.default.removeItem(at: dir)
            throw error
        }
    }

    /// Puts a file of KeptBox into the library, and answers which photo it is there. One with a Live Photo's film in it is
    /// a Live Photo again, of the same two files: read back, it is the same file. A film iOS does not take for one stays
    /// where it is, inside the picture.
    private func add(_ from: URL, name: String, video: Bool, taken: Date?) throws -> String {
        let dir = place.appendingPathComponent(UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        func put(_ picture: URL, _ film: URL?) throws -> String {
            var id = ""
            try PHPhotoLibrary.shared().performChangesAndWait {
                let new = PHAssetCreationRequest.forAsset()
                let o = PHAssetResourceCreationOptions()
                o.originalFilename = name
                new.addResource(with: video ? .video : .photo, fileURL: picture, options: o)
                if let film {
                    let beside = PHAssetResourceCreationOptions()
                    beside.originalFilename = (name as NSString).deletingPathExtension + ".MOV"
                    new.addResource(with: .pairedVideo, fileURL: film, options: beside)
                }
                if let taken { new.creationDate = taken }
                id = new.placeholderForCreatedAsset?.localIdentifier ?? ""
            }
            guard !id.isEmpty else { throw CocoaError(.fileWriteUnknown) }
            return id
        }
        if !video {
            // Without the ending in its name iOS does not take a picture beside a film.
            let ending = (name as NSString).pathExtension
            let picture = dir.appendingPathComponent(ending.isEmpty ? "photo" : "photo." + ending), film = dir.appendingPathComponent("film.mov")
            try FileManager.default.copyItem(at: from, to: picture)
            if try FilmInPhoto.split(picture, film: film), let id = try? put(picture, film) { return id }
        }
        return try put(from, nil)
    }

    private func write(_ r: PHAssetResource, to: URL) throws {
        let o = PHAssetResourceRequestOptions()
        o.isNetworkAccessAllowed = true // the phone may keep only a small one, and the photo itself in iCloud
        let done = DispatchSemaphore(value: 0)
        var wrong: Error?
        PHAssetResourceManager.default().writeData(for: r, toFile: to, options: o) { e in
            wrong = e
            done.signal()
        }
        done.wait()
        if let wrong { throw wrong }
    }

    private func picture(_ asset: PHAsset, whole: Int?) -> Data? {
        let o = PHImageRequestOptions()
        o.isSynchronous = true
        o.isNetworkAccessAllowed = true
        o.deliveryMode = .highQualityFormat
        o.resizeMode = whole == nil ? .fast : .exact
        let edge = whole ?? 320
        var out: UIImage?
        PHImageManager.default().requestImage(for: asset, targetSize: CGSize(width: edge, height: edge), contentMode: whole == nil ? .aspectFill : .aspectFit, options: o) { i, _ in out = i }
        return out?.jpegData(compressionQuality: whole == nil ? 0.88 : 0.8)
    }

    // MARK: what is said about one

    private func details(_ asset: PHAsset) -> [String: Any] {
        var out: [String: Any] = [:]
        if let d = asset.creationDate {
            out["taken_at"] = time(asset) + Int64(TimeZone.current.secondsFromGMT(for: d)) * 1000
        }
        if asset.pixelWidth > 0, asset.pixelHeight > 0 {
            out["width"] = asset.pixelWidth
            out["height"] = asset.pixelHeight
        }
        if asset.mediaType == .video, asset.duration > 0 { out["duration_ms"] = Int(asset.duration * 1000) }
        if let c = asset.location?.coordinate, abs(c.latitude) <= 90, abs(c.longitude) <= 180, c.latitude != 0 || c.longitude != 0 {
            out["lat"] = c.latitude
            out["lon"] = c.longitude
        }
        out["folder"] = PHAssetCollection.fetchAssetCollectionsContaining(asset, with: .album, options: nil).firstObject?.localizedTitle
            ?? albums().first { $0.assetCollectionSubtype == .smartAlbumUserLibrary }?.localizedTitle
        if asset.mediaType == .image { exif(asset, &out) }
        return out
    }

    private func exif(_ asset: PHAsset, _ out: inout [String: Any]) {
        let o = PHImageRequestOptions()
        o.isSynchronous = true // without the network: what is only in iCloud says what the library knows
        var data: Data?
        PHImageManager.default().requestImageDataAndOrientation(for: asset, options: o) { d, _, _, _ in data = d }
        guard let data, let source = CGImageSourceCreateWithData(data as CFData, nil),
              let all = CGImageSourceCopyPropertiesAtIndex(source, 0, nil) as? [CFString: Any] else { return }
        let tiff = all[kCGImagePropertyTIFFDictionary] as? [CFString: Any] ?? [:]
        let exif = all[kCGImagePropertyExifDictionary] as? [CFString: Any] ?? [:]
        func word(_ v: Any?) -> String? {
            guard let s = v as? String else { return nil }
            let plain = String(String.UnicodeScalarView(s.unicodeScalars.filter { $0.properties.generalCategory != .control && $0.properties.generalCategory != .format }))
            let t = String(plain.trimmingCharacters(in: .whitespaces).prefix(64))
            return t.isEmpty ? nil : t
        }
        func number(_ v: Any?) -> Double? { (v as? NSNumber)?.doubleValue }
        out["make"] = word(tiff[kCGImagePropertyTIFFMake])
        out["model"] = word(tiff[kCGImagePropertyTIFFModel])
        out["lens"] = word(exif[kCGImagePropertyExifLensModel])
        let iso = number((exif[kCGImagePropertyExifISOSpeedRatings] as? [Any])?.first)
        for (key, v) in [("iso", iso), ("focal_length_35mm", number(exif[kCGImagePropertyExifFocalLenIn35mmFilm]))] {
            if let v, v > 0, v < 1e7 { out[key] = Int(v) }
        }
        for (key, name) in [("f_number", kCGImagePropertyExifFNumber), ("exposure_time", kCGImagePropertyExifExposureTime), ("focal_length", kCGImagePropertyExifFocalLength)] {
            if let v = number(exif[name]), v.isFinite, v > 0 { out[key] = v }
        }
        if let clock = exif[kCGImagePropertyExifDateTimeOriginal] as? String {
            let f = DateFormatter() // the camera's clock as written, like the server
            f.locale = Locale(identifier: "en_US_POSIX")
            f.timeZone = TimeZone(identifier: "UTC")
            f.dateFormat = "yyyy:MM:dd HH:mm:ss"
            if let d = f.date(from: clock), d.timeIntervalSince1970 > -2_208_988_800 { out["taken_at"] = Int64(d.timeIntervalSince1970 * 1000) }
        }
    }
}
