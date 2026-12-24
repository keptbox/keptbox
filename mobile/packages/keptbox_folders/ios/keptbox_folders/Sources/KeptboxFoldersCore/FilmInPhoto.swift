import Foundation

/// A Live Photo is two files on an iPhone, a picture and a short film. In KeptBox it is one, as other phones write a
/// motion photo and as the server finds it (drive/motion.go, ADR 0066): the picture as it is, byte for byte, and the
/// film behind it, in a box of its own in a HEIC, in the list Samsung keeps at the end in a JPEG. Any program still
/// opens it as the picture. The same two files always give the same bytes: that is what "backed up" is told by.
public enum FilmInPhoto {
    public enum Kind { case heic, jpeg }

    private static let name = Data("MotionPhoto_Data".utf8)
    private static let mark = Data([0, 0, 0x30, 0x0a]) // Samsung's number for a film

    /// How much longer the photo gets with a film of this length in it.
    public static func added(_ kind: Kind, film: Int64) -> Int64 {
        switch kind {
        case .heic: return film + 8
        case .jpeg: return film + 8 + Int64(name.count) + 24 + 8
        }
    }

    /// Puts the film behind the picture that is at [photo]. False, and the picture as it was, when that would not give
    /// a file the film is found in again: not the kind it is said to be, or a last box without a length.
    public static func join(_ kind: Kind, film: URL, into photo: URL) throws -> Bool {
        let size = try length(photo), long = try length(film)
        let to = try FileHandle(forUpdating: photo)
        defer { try? to.close() }
        guard long >= 256, long < Int64(UInt32.max) - 64, try takes(kind, to, size) else { return false }
        try to.seekToEnd()
        switch kind {
        case .heic:
            try write(to, big(UInt32(long + 8)), Data("mpvd".utf8))
            try copy(film, to: to)
        case .jpeg:
            let block = UInt32(long) + 8 + UInt32(name.count)
            try write(to, mark, little(UInt32(name.count)), name)
            try copy(film, to: to)
            try write(to, samsung(block))
        }
        guard try length(photo) == size + added(kind, film: long) else {
            throw CocoaError(.fileWriteUnknown)
        }
        return true
    }

    /// Takes the film [join] put into the photo at [photo] out again, into [film]: both are then what they were, byte for
    /// byte. False, with nothing changed and no film written, when it has none that [join] would have put there so.
    public static func split(_ photo: URL, film: URL) throws -> Bool {
        let size = try length(photo)
        let f = try FileHandle(forUpdating: photo)
        defer { try? f.close() }
        let head = try read(f, 0, 2)
        let end: Int64 // of the picture
        let from: Int64, long: Int64 // of the film
        if head == [0xff, 0xd8] {
            let extra = added(.jpeg, film: 0), tail = Int64(32), before = Int64(8 + name.count)
            guard size > extra + 256 else { return false }
            let list = try read(f, size - tail, Int(tail))
            guard list.count == Int(tail) else { return false }
            let block = list[16..<20].reversed().reduce(UInt32(0)) { $0 << 8 | UInt32($1) }
            guard Data(list) == samsung(block), Int64(block) - before >= 256, size - tail - Int64(block) > 2 else { return false }
            end = size - tail - Int64(block)
            guard Data(try read(f, end, Int(before))) == mark + little(UInt32(name.count)) + name else { return false }
            from = end + before
            long = Int64(block) - before
        } else {
            guard let last = try boxes(f, size), last.at > 0, last.kind == Array("mpvd".utf8), last.long - 8 >= 256, last.long < Int64(UInt32.max), last.head == 8 else { return false }
            end = last.at
            from = end + 8
            long = last.long - 8
        }
        guard FileManager.default.createFile(atPath: film.path, contents: nil) else { throw CocoaError(.fileWriteUnknown) }
        do {
            let to = try FileHandle(forWritingTo: film)
            defer { try? to.close() }
            try f.seek(toOffset: UInt64(from))
            var left = long
            while left > 0 {
                guard let part = try f.read(upToCount: Int(min(left, 1 << 20))), !part.isEmpty else { throw CocoaError(.fileReadCorruptFile) }
                try to.write(contentsOf: part)
                left -= Int64(part.count)
            }
            try f.truncate(atOffset: UInt64(end))
        } catch {
            try? FileManager.default.removeItem(at: film)
            throw error
        }
        return true
    }

    private static func samsung(_ block: UInt32) -> Data {
        Data("SEFH".utf8) + little(106) + little(1) + mark + little(block) + little(block) + little(24) + Data("SEFT".utf8)
    }

    private static func read(_ f: FileHandle, _ at: Int64, _ n: Int) throws -> [UInt8] {
        try f.seek(toOffset: UInt64(at))
        return Array(try f.read(upToCount: n) ?? Data())
    }

    private static func takes(_ kind: Kind, _ f: FileHandle, _ size: Int64) throws -> Bool {
        if kind == .jpeg { return try read(f, 0, 2) == [0xff, 0xd8] }
        return try boxes(f, size) != nil
    }

    /// The last box, when the file is boxes to its very end: one behind them is found only if each says how long it is.
    private static func boxes(_ f: FileHandle, _ size: Int64) throws -> (at: Int64, long: Int64, head: Int, kind: [UInt8])? {
        var at: Int64 = 0
        var last: (at: Int64, long: Int64, head: Int, kind: [UInt8])?
        for n in 0..<64 {
            if at == size { return last }
            let b = try read(f, at, 16)
            guard b.count >= 8, n > 0 || Array(b[4..<8]) == Array("ftyp".utf8) else { return nil }
            var long = b[0..<4].reduce(Int64(0)) { $0 << 8 | Int64($1) }, head = 8
            if long == 1, b.count == 16 { (long, head) = (b[8..<16].reduce(Int64(0)) { $0 << 8 | Int64($1) }, 16) }
            guard long >= 8, long <= size - at else { return nil }
            last = (at, long, head, Array(b[4..<8]))
            at += long
        }
        return nil
    }

    private static func length(_ file: URL) throws -> Int64 {
        (try FileManager.default.attributesOfItem(atPath: file.path)[.size] as? NSNumber)?.int64Value ?? 0
    }

    private static func copy(_ from: URL, to: FileHandle) throws {
        let f = try FileHandle(forReadingFrom: from)
        defer { try? f.close() }
        while let part = try f.read(upToCount: 1 << 20), !part.isEmpty { try to.write(contentsOf: part) }
    }

    private static func write(_ to: FileHandle, _ parts: Data...) throws { try to.write(contentsOf: parts.reduce(Data(), +)) }

    private static func big(_ n: UInt32) -> Data { withUnsafeBytes(of: n.bigEndian) { Data($0) } }
    private static func little(_ n: UInt32) -> Data { withUnsafeBytes(of: n.littleEndian) { Data($0) } }
}

/// What a photo is called in KeptBox. An edited one is another file on an iPhone, "FullSizeRender.jpeg" for all of
/// them: it keeps the photo's own name, with the ending of what it is now.
public func keptName(_ original: String, now: String?) -> String {
    let own = original as NSString
    guard let now, !now.isEmpty, !own.pathExtension.isEmpty else { return original }
    func plain(_ e: String) -> String { e.lowercased() == "jpeg" ? "jpg" : e.lowercased() }
    if plain(own.pathExtension) == plain(now) { return original }
    let ending = own.pathExtension == own.pathExtension.uppercased() ? plain(now).uppercased() : plain(now)
    return own.deletingPathExtension + "." + ending
}
