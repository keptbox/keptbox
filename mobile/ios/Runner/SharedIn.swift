import Foundation

/// Files other apps share to KeptBox, on their way in: the share part (Share/) puts them into a folder both can reach, a
/// folder to each share, and the app takes them from there. The folder gets its name only once all is in it, so half a
/// share is never taken. In the app and in the share part alike.
struct SharedIn {
  let place: URL

  struct File: Equatable {
    let url: URL
    let size: Int64
    let changed: Date?
  }

  /// nil when KeptBox was signed without the common folder. Who signs it anew (AltStore, SideStore) gives the group a name of
  /// its own and writes it into Info.plist.
  static var common: SharedIn? {
    let names = (Bundle.main.object(forInfoDictionaryKey: "ALTAppGroups") as? [String] ?? []) + ["group.app.keptbox.keptbox"]
    return names.lazy.compactMap { FileManager.default.containerURL(forSecurityApplicationGroupIdentifier: $0) }.first
      .map { SharedIn(place: $0.appendingPathComponent("shared-in", isDirectory: true)) }
  }

  /// One share being put in.
  final class Coming {
    private let place: URL, folder: URL
    private var count = 0
    private var refused = 0
    private let lock = NSLock()

    fileprivate init(_ place: URL) throws {
      self.place = place
      folder = place.appendingPathComponent(".\(UUID().uuidString)", isDirectory: true)
      try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
      var at = place, how = URLResourceValues()
      how.isExcludedFromBackup = true
      try? at.setResourceValues(how)
    }

    /// Takes the file itself where it may (what iOS made for us), without a second copy of a long film. Folders are refused.
    func add(_ file: URL, at index: Int) throws {
      guard try FileManager.default.attributesOfItem(atPath: file.path)[.type] as? FileAttributeType == .typeRegular else { throw CocoaError(.fileReadUnsupportedScheme) }
      let own = folder.appendingPathComponent(String(format: "%05d", index), isDirectory: true)
      try FileManager.default.createDirectory(at: own, withIntermediateDirectories: true)
      let name = file.lastPathComponent
      let to = own.appendingPathComponent(name.isEmpty || name == "/" || name == ".." ? "file" : name)
      do { try FileManager.default.moveItem(at: file, to: to) } catch { try FileManager.default.copyItem(at: file, to: to) }
      lock.lock(); count += 1; lock.unlock()
    }

    func couldNotRead() { lock.lock(); refused += 1; lock.unlock() }

    /// From now on the app sees it.
    func ready() throws {
      try Data("\(refused)".utf8).write(to: folder.appendingPathComponent("refused"))
      let when = String(format: "%013.0f", Date().timeIntervalSince1970 * 1000)
      try FileManager.default.moveItem(at: folder, to: place.appendingPathComponent("\(when)-\(UUID().uuidString)", isDirectory: true))
    }

    func drop() { try? FileManager.default.removeItem(at: folder) }
  }

  func coming() throws -> Coming { try Coming(place) }

  private func ready() -> [URL] {
    let all = (try? FileManager.default.contentsOfDirectory(at: place, includingPropertiesForKeys: [.creationDateKey])) ?? []
    for half in all where half.lastPathComponent.hasPrefix(".") {
      // Left by a share part that iOS ended. A day: a film from iCloud may take long to come.
      if let made = try? half.resourceValues(forKeys: [.creationDateKey]).creationDate, made < Date().addingTimeInterval(-86_400) { try? FileManager.default.removeItem(at: half) }
    }
    return all.filter { !$0.lastPathComponent.hasPrefix(".") }.sorted { $0.lastPathComponent < $1.lastPathComponent }
  }

  var waits: Bool { !ready().isEmpty }

  /// What came, moved into the app's own folder [mine], from where nothing but the app takes it.
  func take(into mine: URL) -> (files: [File], refused: Int) {
    var files: [File] = [], refused = 0
    let disk = FileManager.default
    for share in ready() {
      let to = mine.appendingPathComponent(share.lastPathComponent, isDirectory: true)
      do {
        try disk.createDirectory(at: mine, withIntermediateDirectories: true)
        try disk.moveItem(at: share, to: to)
      } catch { continue } // stays, and is offered at the next start
      refused += (try? String(contentsOf: to.appendingPathComponent("refused"), encoding: .utf8)).flatMap { Int($0) } ?? 0
      let each = ((try? disk.contentsOfDirectory(at: to, includingPropertiesForKeys: [.isDirectoryKey])) ?? []).sorted { $0.lastPathComponent < $1.lastPathComponent }
      for own in each {
        guard (try? own.resourceValues(forKeys: [.isDirectoryKey]).isDirectory) == true,
              let name = try? disk.contentsOfDirectory(atPath: own.path).first else { continue }
        // Named from [mine] on: iOS lists the same place under another name (/private/var).
        let file = to.appendingPathComponent(own.lastPathComponent, isDirectory: true).appendingPathComponent(name)
        guard let facts = try? disk.attributesOfItem(atPath: file.path), facts[.type] as? FileAttributeType == .typeRegular else { continue }
        files.append(File(url: file, size: (facts[.size] as? NSNumber)?.int64Value ?? 0, changed: facts[.modificationDate] as? Date))
      }
    }
    return (files, refused)
  }
}
