import XCTest

@testable import Runner

/// What other apps share (SharedIn): whole or not at all, in order, and nothing outside its folder.
class RunnerTests: XCTestCase {
  private var home: URL!
  private var disk: FileManager { .default }

  override func setUpWithError() throws {
    home = disk.temporaryDirectory.appendingPathComponent(UUID().uuidString, isDirectory: true)
    try disk.createDirectory(at: home, withIntermediateDirectories: true)
  }

  override func tearDown() { try? disk.removeItem(at: home) }

  private func file(_ name: String, _ text: String) throws -> URL {
    let folder = home.appendingPathComponent(UUID().uuidString, isDirectory: true)
    try disk.createDirectory(at: folder, withIntermediateDirectories: true)
    let url = folder.appendingPathComponent(name)
    try Data(text.utf8).write(to: url)
    return url
  }

  func testAShareIsTakenOnceItIsWholeAndInItsOrder() throws {
    let box = SharedIn(place: home.appendingPathComponent("in")), mine = home.appendingPathComponent("mine")
    let coming = try box.coming()
    try coming.add(file("same.jpg", "second"), at: 1)
    try coming.add(file("same.jpg", "first"), at: 0)
    coming.couldNotRead()
    XCTAssertFalse(box.waits)
    XCTAssertEqual(box.take(into: mine).files, [])
    try coming.ready()
    XCTAssertTrue(box.waits)

    let got = box.take(into: mine)
    XCTAssertEqual(got.refused, 1)
    XCTAssertEqual(got.files.map { $0.url.lastPathComponent }, ["same.jpg", "same.jpg"])
    XCTAssertEqual(try got.files.map { try String(contentsOf: $0.url, encoding: .utf8) }, ["first", "second"])
    XCTAssertEqual(got.files.map(\.size), [5, 6])
    XCTAssertFalse(box.waits)
    XCTAssertEqual(box.take(into: mine).files, [])
  }

  func testAFolderOrALinkIsNotAFile() throws {
    let coming = try SharedIn(place: home.appendingPathComponent("in")).coming()
    let secret = try file("a.txt", "a"), link = home.appendingPathComponent("link")
    try disk.createSymbolicLink(at: link, withDestinationURL: secret)
    XCTAssertThrowsError(try coming.add(secret.deletingLastPathComponent(), at: 0))
    XCTAssertThrowsError(try coming.add(link, at: 1))
    XCTAssertTrue(disk.fileExists(atPath: secret.path))
  }

  func testAShareCalledOffLeavesNothing() throws {
    let box = SharedIn(place: home.appendingPathComponent("in"))
    let coming = try box.coming()
    try coming.add(file("a.txt", "a"), at: 0)
    coming.drop()
    XCTAssertEqual(try disk.contentsOfDirectory(atPath: box.place.path), [])
  }

  func testHalfASharePutThereLongAgoGoes() throws {
    let box = SharedIn(place: home.appendingPathComponent("in"))
    try box.coming().add(file("new.txt", "a"), at: 0)
    let old = box.place.appendingPathComponent(".old")
    try disk.createDirectory(at: old, withIntermediateDirectories: true)
    try disk.setAttributes([.creationDate: Date().addingTimeInterval(-90_000)], ofItemAtPath: old.path)
    XCTAssertFalse(box.waits)
    XCTAssertFalse(disk.fileExists(atPath: old.path))
    XCTAssertEqual(try disk.contentsOfDirectory(atPath: box.place.path).count, 1)
  }

  func testOnlyWhatWasSharedIsReadAndRemoved() throws {
    let place = home.appendingPathComponent("mine"), reading = SharedReading()
    try disk.createDirectory(at: place, withIntermediateDirectories: true)
    let mine = place.appendingPathComponent("a b.txt"), other = home.appendingPathComponent("other.txt")
    try Data("hello world".utf8).write(to: mine)
    try Data("secret".utf8).write(to: other)

    let got = try reading.open(mine.absoluteString, in: place), key = got["key"] as! Int
    XCTAssertEqual(got["size"] as? Int64, 11)
    XCTAssertEqual(try reading.read(key, at: 6, 100), Data("world".utf8))
    XCTAssertEqual(try reading.read(key, at: 11, 100), Data())
    reading.close(key)
    XCTAssertThrowsError(try reading.read(key, at: 0, 1))

    for way in [other.absoluteString, place.absoluteString + "../other.txt", place.absoluteString + "/%2e%2e/other.txt", "https://example.org/a"] {
      XCTAssertThrowsError(try reading.open(way, in: place), way)
      reading.remove(way, in: place)
    }
    XCTAssertTrue(disk.fileExists(atPath: other.path))
    reading.remove(mine.absoluteString, in: place)
    XCTAssertFalse(disk.fileExists(atPath: mine.path))
  }
}
