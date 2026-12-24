import CryptoKit
import Foundation
import XCTest

@testable import KeptboxFoldersCore

/// A folder chosen on iOS, as the app reads it: what is listed, read and deleted, and that nothing outside
/// the folder can be reached through it.
final class FolderStoreTests: XCTestCase {
    var dir: URL!
    var folder: URL!
    var outside: URL!
    var suite: String!
    var store: FolderStore!

    override func setUpWithError() throws {
        dir = FileManager.default.temporaryDirectory.appendingPathComponent("kf-\(UUID().uuidString)")
        folder = dir.appendingPathComponent("Chosen")
        outside = dir.appendingPathComponent("secret.txt")
        try FileManager.default.createDirectory(at: folder.appendingPathComponent("Sub/Deeper"), withIntermediateDirectories: true)
        try Data("abc".utf8).write(to: folder.appendingPathComponent("a.txt"))
        try Data(repeating: 7, count: 5000).write(to: folder.appendingPathComponent("Sub/b.bin"))
        try Data("deep".utf8).write(to: folder.appendingPathComponent("Sub/Deeper/c d.jpg"))
        try Data("keep me".utf8).write(to: outside)
        suite = "kf-test-\(UUID().uuidString)"
        store = FolderStore(defaults: UserDefaults(suiteName: suite)!)
    }

    override func tearDownWithError() throws {
        UserDefaults().removePersistentDomain(forName: suite)
        try? FileManager.default.removeItem(at: dir)
    }

    func paths(_ list: [[String: Any]]) -> [String] { list.map { $0["path"] as! String }.sorted() }

    func testListsEveryFileBelowWithSizeAndTime() throws {
        let when = Date(timeIntervalSince1970: 1_700_000_000.25)
        try FileManager.default.setAttributes([.modificationDate: when], ofItemAtPath: folder.appendingPathComponent("a.txt").path)
        let kept = try store.add(folder)
        XCTAssertEqual(kept.name, "Chosen")
        XCTAssertTrue(kept.uri.hasPrefix("ios-folder:"))
        let list = try store.list(kept.uri)
        XCTAssertEqual(paths(list), ["Sub/Deeper/c d.jpg", "Sub/b.bin", "a.txt"])
        let a = list.first { $0["path"] as? String == "a.txt" }!
        XCTAssertEqual(a["id"] as? String, "a.txt")
        XCTAssertEqual(a["size"] as? Int64, 3)
        XCTAssertEqual(a["mtime"] as? Int64, 1_700_000_000_250)
        XCTAssertEqual(list.first { $0["path"] as? String == "Sub/b.bin" }?["size"] as? Int64, 5000)
        XCTAssertEqual(store.listed(kept.uri), -1, "no listing going on after it ended")
    }

    func testLeavesOutLinksAndFilesNotYetOnThePhone() throws {
        try FileManager.default.createSymbolicLink(at: folder.appendingPathComponent("link.txt"), withDestinationURL: outside)
        try FileManager.default.createSymbolicLink(at: folder.appendingPathComponent("linkdir"), withDestinationURL: dir)
        try Data("x".utf8).write(to: folder.appendingPathComponent(".photo.jpg.icloud"))
        let kept = try store.add(folder)
        XCTAssertEqual(paths(try store.list(kept.uri)), ["Sub/Deeper/c d.jpg", "Sub/b.bin", "a.txt"])
    }

    func testAnEmptyFolderIsEmptyNotAnError() throws {
        let empty = dir.appendingPathComponent("Empty")
        try FileManager.default.createDirectory(at: empty, withIntermediateDirectories: true)
        XCTAssertEqual(try store.list(try store.add(empty).uri).count, 0)
    }

    func testFindsTheFolderAfterItMoved() throws {
        let kept = try store.add(folder)
        try FileManager.default.moveItem(at: folder, to: dir.appendingPathComponent("Renamed"))
        XCTAssertEqual(paths(try store.list(kept.uri)), ["Sub/Deeper/c d.jpg", "Sub/b.bin", "a.txt"])
    }

    func testUnknownAndForgottenFoldersAreRefused() throws {
        XCTAssertThrowsError(try store.list("ios-folder:nothing"))
        XCTAssertThrowsError(try store.list("content://com.android.externalstorage.documents/tree/x"))
        let kept = try store.add(folder)
        store.forget(kept.uri)
        XCTAssertThrowsError(try store.list(kept.uri))
        XCTAssertFalse(store.canDelete(kept.uri))
        XCTAssertTrue(FileManager.default.fileExists(atPath: folder.appendingPathComponent("a.txt").path), "forgetting touches no file")
    }

    func testReadsInParts() throws {
        let kept = try store.add(folder)
        let o = try store.open(kept.uri, "Sub/b.bin")
        XCTAssertEqual(o.size, 5000)
        XCTAssertEqual(try store.read(o.key, 0, 4096).count, 4096)
        XCTAssertEqual(try store.read(o.key, 4096, 4096).count, 904, "fewer only at the end")
        XCTAssertEqual(try store.read(o.key, 5000, 10).count, 0)
        let c = try store.open(kept.uri, "Sub/Deeper/c d.jpg")
        XCTAssertEqual(String(data: try store.read(c.key, 1, 10), encoding: .utf8), "eep")
        store.close(o.key)
        store.close(c.key)
        XCTAssertThrowsError(try store.read(o.key, 0, 1), "closed")
    }

    func testSha256IsTheFilesAsItIsNow() throws {
        let kept = try store.add(folder)
        XCTAssertEqual(try store.sha256(kept.uri, "a.txt"), "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad")
        try Data(repeating: 1, count: 3 << 20).write(to: folder.appendingPathComponent("a.txt"))
        let want = SHA256.hash(data: Data(repeating: 1, count: 3 << 20)).map { String(format: "%02x", $0) }.joined()
        XCTAssertEqual(try store.sha256(kept.uri, "a.txt"), want)
    }

    func testNothingOutsideTheFolderCanBeReached() throws {
        try FileManager.default.createSymbolicLink(at: folder.appendingPathComponent("link.txt"), withDestinationURL: outside)
        try FileManager.default.createSymbolicLink(at: folder.appendingPathComponent("linkdir"), withDestinationURL: dir)
        let kept = try store.add(folder)
        for bad in ["../secret.txt", "Sub/../../secret.txt", "/etc/hosts", outside.path, "", ".", "Sub//b.bin", "Sub/./b.bin", "link.txt", "linkdir/secret.txt", "Sub/../a.txt"] {
            XCTAssertThrowsError(try store.open(kept.uri, bad), bad)
            XCTAssertThrowsError(try store.sha256(kept.uri, bad), bad)
            XCTAssertThrowsError(try store.delete(kept.uri, bad), bad)
            XCTAssertThrowsError(try store.documentURL(kept.uri, bad), bad)
        }
        XCTAssertEqual(String(data: try Data(contentsOf: outside), encoding: .utf8), "keep me")
        XCTAssertTrue(FileManager.default.fileExists(atPath: folder.appendingPathComponent("link.txt").path))
    }

    func testDeletesOneFileOnly() throws {
        let kept = try store.add(folder)
        XCTAssertTrue(store.canDelete(kept.uri))
        XCTAssertTrue(try store.delete(kept.uri, "Sub/b.bin"))
        XCTAssertFalse(FileManager.default.fileExists(atPath: folder.appendingPathComponent("Sub/b.bin").path))
        XCTAssertFalse(try store.delete(kept.uri, "Sub/b.bin"), "not there any more")
        XCTAssertThrowsError(try store.delete(kept.uri, "Sub/Deeper"), "a folder is never deleted")
        XCTAssertTrue(FileManager.default.fileExists(atPath: folder.appendingPathComponent("Sub/Deeper/c d.jpg").path))
        XCTAssertEqual(paths(try store.list(kept.uri)), ["Sub/Deeper/c d.jpg", "a.txt"])
    }

    func testStopEndsABigListingInTheMiddle() throws {
        let big = dir.appendingPathComponent("Big")
        try FileManager.default.createDirectory(at: big, withIntermediateDirectories: true)
        for i in 0..<3000 { FileManager.default.createFile(atPath: big.appendingPathComponent("f\(i)").path, contents: nil) }
        let kept = try store.add(big)
        let done = expectation(description: "listing ended")
        var outcome: Result<[[String: Any]], Error>?
        DispatchQueue.global().async {
            outcome = Result { try self.store.list(kept.uri) }
            done.fulfill()
        }
        while store.listed(kept.uri) < 0, outcome == nil { usleep(100) }
        store.stopListing(kept.uri)
        wait(for: [done], timeout: 30)
        XCTAssertThrowsError(try outcome!.get()) { XCTAssertEqual(($0 as? FolderError)?.code, "stopped") }
        XCTAssertEqual(store.listed(kept.uri), -1)
        XCTAssertEqual(try store.list(kept.uri).count, 3000, "a stop is for that listing only")
    }

    func testHeat() {
        XCTAssertEqual(heatLevel(.nominal), 0)
        XCTAssertEqual(heatLevel(.fair), 0)
        XCTAssertEqual(heatLevel(.serious), 1)
        XCTAssertEqual(heatLevel(.critical), 2)
    }
}
