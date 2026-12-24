import XCTest

@testable import KeptboxFoldersCore

final class FilmInPhotoTests: XCTestCase {
    private var dir: URL!

    override func setUpWithError() throws {
        dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
    }

    override func tearDownWithError() throws { try FileManager.default.removeItem(at: dir) }

    private func file(_ name: String, _ bytes: [UInt8]) throws -> URL {
        let f = dir.appendingPathComponent(name)
        try Data(bytes).write(to: f)
        return f
    }

    private func box(_ kind: String, _ n: Int, says: UInt32? = nil) -> [UInt8] {
        withUnsafeBytes(of: (says ?? UInt32(n + 8)).bigEndian, Array.init) + Array(kind.utf8) + [UInt8](repeating: 7, count: n)
    }

    private var film: [UInt8] { box("ftyp", 12) + [UInt8](repeating: 3, count: 3 << 20) }

    func testAHeicGetsABoxAndStaysThePictureItWas() throws {
        let picture = box("ftyp", 16) + box("meta", 100) + box("mdat", 5000)
        let photo = try file("a.heic", picture), f = try file("a.mov", film)
        XCTAssertTrue(try FilmInPhoto.join(.heic, film: f, into: photo))
        let got = Array(try Data(contentsOf: photo))
        XCTAssertEqual(Array(got[0..<picture.count]), picture)
        XCTAssertEqual(Array(got[picture.count + 4..<picture.count + 8]), Array("mpvd".utf8))
        XCTAssertEqual(Array(got[(picture.count + 8)...]), film)
        XCTAssertEqual(Int64(got.count), Int64(picture.count) + FilmInPhoto.added(.heic, film: Int64(film.count)))
    }

    func testAJpegGetsSamsungsList() throws {
        let picture: [UInt8] = [0xff, 0xd8] + [UInt8](repeating: 9, count: 900) + [0xff, 0xd9]
        let photo = try file("a.jpg", picture), f = try file("a.mov", film)
        XCTAssertTrue(try FilmInPhoto.join(.jpeg, film: f, into: photo))
        let got = Array(try Data(contentsOf: photo))
        XCTAssertEqual(Array(got[0..<picture.count]), picture)
        XCTAssertEqual(Array(got.suffix(4)), Array("SEFT".utf8))
        XCTAssertEqual(Array(got[picture.count + 24..<picture.count + 24 + film.count]), film)
        XCTAssertEqual(Int64(got.count), Int64(picture.count) + FilmInPhoto.added(.jpeg, film: Int64(film.count)))
    }

    func testTheFilmComesOutAgainAndBothAreWhatTheyWere() throws {
        let f = try file("a.mov", film)
        let heic: [UInt8] = box("ftyp", 16) + box("meta", 100) + box("mdat", 5000)
        let jpeg: [UInt8] = [0xff, 0xd8] + [UInt8](repeating: 9, count: 900) + [0xff, 0xd9]
        let kinds: [(FilmInPhoto.Kind, [UInt8])] = [(.heic, heic), (.jpeg, jpeg)]
        for (kind, picture) in kinds {
            let photo = try file("p", picture), out = dir.appendingPathComponent("out.mov")
            XCTAssertTrue(try FilmInPhoto.join(kind, film: f, into: photo))
            XCTAssertTrue(try FilmInPhoto.split(photo, film: out))
            XCTAssertEqual(Array(try Data(contentsOf: photo)), picture)
            XCTAssertEqual(Array(try Data(contentsOf: out)), film)
            let none = dir.appendingPathComponent("none.mov")
            XCTAssertFalse(try FilmInPhoto.split(photo, film: none))
            XCTAssertFalse(FileManager.default.fileExists(atPath: none.path))
        }
    }

    func testAPhotoWithNoFilmOfOursIsNotTakenApart() throws {
        let jpeg: [UInt8] = [0xff, 0xd8] + [UInt8](repeating: 9, count: 900)
        let f = try file("a.mov", film)
        let whole = try file("w.jpg", jpeg)
        XCTAssertTrue(try FilmInPhoto.join(.jpeg, film: f, into: whole))
        let joined = Array(try Data(contentsOf: whole))
        var two = joined // Samsung's own list, with something else in it too
        two[two.count - 20] = 2
        let heic = box("ftyp", 16) + box("mdat", 5000)
        let film = box("mpvd", 900)
        let cases: [String: [UInt8]] = [
            "plain.jpg": jpeg, "two.jpg": two, "cut.jpg": Array(joined.dropLast(3)), "tail.jpg": Array(joined.suffix(32)),
            "plain.heic": heic, "last.heic": heic + box("free", 900), "tiny.heic": heic + box("mpvd", 9), "more.heic": heic + film + box("free", 9),
            "only.heic": film, "short.heic": heic + box("mpvd", 900, says: 90000), "empty": [], "png": [0x89, 0x50, 0x4e, 0x47],
        ]
        for (n, bytes) in cases {
            let photo = try file(n, bytes), out = dir.appendingPathComponent("out.mov")
            XCTAssertFalse(try FilmInPhoto.split(photo, film: out), n)
            XCTAssertEqual(Array(try Data(contentsOf: photo)), bytes, n)
            XCTAssertFalse(FileManager.default.fileExists(atPath: out.path), n)
        }
    }

    func testWhatCannotTakeAFilmStaysAsItWas() throws {
        let f = try file("a.mov", film), small = try file("b.mov", [1, 2, 3])
        let open = box("ftyp", 16) + box("mdat", 500, says: 0) // to the end of the file: a box behind it is in it
        let short = box("ftyp", 16) + box("mdat", 500, says: 9000)
        for (n, kind, bytes, from) in [
            ("open", FilmInPhoto.Kind.heic, open, f), ("short", .heic, short, f), ("png", .heic, [0x89, 0x50, 0x4e, 0x47] + open, f),
            ("nojpeg", .jpeg, open, f), ("nofilm", .heic, box("ftyp", 16), small),
        ] {
            let photo = try file(n, bytes)
            XCTAssertFalse(try FilmInPhoto.join(kind, film: from, into: photo), n)
            XCTAssertEqual(Array(try Data(contentsOf: photo)), bytes, n)
        }
    }

    func testAnEditedPhotoKeepsItsName() {
        XCTAssertEqual(keptName("IMG_0001.HEIC", now: "jpeg"), "IMG_0001.JPG")
        XCTAssertEqual(keptName("tatil.heic", now: "jpeg"), "tatil.jpg")
        XCTAssertEqual(keptName("IMG_0001.JPG", now: "jpeg"), "IMG_0001.JPG")
        XCTAssertEqual(keptName("IMG_0001.HEIC", now: "heic"), "IMG_0001.HEIC")
        XCTAssertEqual(keptName("IMG_0001.HEIC", now: nil), "IMG_0001.HEIC")
        XCTAssertEqual(keptName("adsız", now: "jpeg"), "adsız")
    }
}
