import XCTest

@testable import KeptboxFoldersCore

/// That it is the same format as the Dart one is checked in the app, before the first file goes through it.
final class VaultCipherTests: XCTestCase {
    private var dir: URL!

    override func setUpWithError() throws {
        dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
    }

    override func tearDownWithError() throws { try FileManager.default.removeItem(at: dir) }

    func testWhatIsSealedOpensAndNothingThatWasChangedDoes() throws {
        let key = Data(repeating: 5, count: 32), id = Data(repeating: 9, count: 16), head = Data("header".utf8)
        let a = dir.appendingPathComponent("a"), b = dir.appendingPathComponent("b"), c = dir.appendingPathComponent("c")
        for (size, padded) in [(0, 0), (1, 1), (1 << 20, 1 << 20), ((1 << 20) + 1, (1 << 20) + 700), (3_000_000, 3_200_000), (900_000, 1_100_000)] {
            let plain = Data((0..<size).map { UInt8(truncatingIfNeeded: $0 &* 31) })
            try plain.write(to: a)
            try head.write(to: b)
            try VaultCipher.seal(from: a.path, to: b.path, key: key, id: id, size: Int64(size), padded: Int64(padded))
            var sealed = try Data(contentsOf: b)
            XCTAssertEqual(sealed.count, head.count + padded + 16 * max(1, (padded + (1 << 20) - 1) >> 20))
            func open(_ k: Data = key, _ i: Data = id) throws {
                try VaultCipher.open(from: b.path, to: c.path, key: k, id: i, size: Int64(padded), skip: Int64(head.count))
            }
            try open()
            XCTAssertTrue(try Data(contentsOf: c) == plain + Data(count: padded - size), "\(size)")
            XCTAssertThrowsError(try open(Data(repeating: 6, count: 32)))
            XCTAssertThrowsError(try open(key, Data(repeating: 8, count: 16)))
            sealed[sealed.count - 1] ^= 1
            try sealed.write(to: b)
            XCTAssertThrowsError(try open())
            try sealed.dropLast(5).write(to: b)
            XCTAssertThrowsError(try open())
        }
    }
}
