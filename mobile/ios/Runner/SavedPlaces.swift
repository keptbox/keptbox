import QuickLookThumbnailing
import UIKit
import UniformTypeIdentifiers

/// Files the person saved on this phone, and where. Two kinds of place, both kept by the app as a text:
///
/// - "kept-saved:NAME": in the app's folder in Files (On My iPhone → KeptBox). Without the way to it: iOS moves the app's
///   folders with every update.
/// - "kept-mark:MARK|WAY": in a folder the person chose. MARK is what iOS gives to come back to it, WAY goes on from there.
final class SavedPlaces: NSObject, UIDocumentPickerDelegate {
  struct Lost: Error {}
  private let files = FileManager.default
  private let own = "kept-saved:", marked = "kept-mark:"
  private let making = NSLock() // two files saved at once never take the same name
  private var picked: ((String?) -> Void)?

  private var documents: URL { files.urls(for: .documentDirectory, in: .userDomainMask)[0] }

  /// Calls [use] with the file or folder of a place, which can be read and written meanwhile.
  private func with<T>(_ at: String, _ use: (URL) throws -> T) throws -> T {
    if at.hasPrefix(own) {
      let name = String(at.dropFirst(own.count))
      guard name == Self.plain(name) else { throw Lost() }
      return try use(documents.appendingPathComponent(name))
    }
    guard at.hasPrefix(marked) else { throw Lost() }
    let parts = at.dropFirst(marked.count).split(separator: "|", maxSplits: 1, omittingEmptySubsequences: false)
    guard parts.count == 2, let mark = Data(base64Encoded: String(parts[0])) else { throw Lost() }
    let way = parts[1].split(separator: "/").map(String.init)
    guard way.allSatisfy({ $0 == Self.plain($0) }) else { throw Lost() }
    var stale = false
    let folder = try URL(resolvingBookmarkData: mark, bookmarkDataIsStale: &stale)
    let let_in = folder.startAccessingSecurityScopedResource()
    defer { if let_in { folder.stopAccessingSecurityScopedResource() } }
    return try use(way.reduce(folder) { $0.appendingPathComponent($1) })
  }

  /// A name that stays in its folder.
  static func plain(_ name: String) -> String {
    let n = name.replacingOccurrences(of: "/", with: "_").replacingOccurrences(of: ":", with: "_").replacingOccurrences(of: "\0", with: "")
    return n.isEmpty || n == "." || n == ".." ? "_" : n
  }

  /// [name] in [folder], or with a number after it when that is taken.
  private func free(_ name: String, in folder: URL) -> String {
    let n = Self.plain(name) as NSString
    var now = n as String, i = 1
    while files.fileExists(atPath: folder.appendingPathComponent(now).path) {
      i += 1
      now = n.pathExtension.isEmpty ? "\(n) (\(i))" : "\(n.deletingPathExtension) (\(i)).\(n.pathExtension)"
    }
    return now
  }

  /// Into the app's folder in Files.
  func save(_ from: URL, as name: String) throws -> String {
    making.lock()
    defer { making.unlock() }
    let now = free(name, in: documents)
    try files.copyItem(at: from, to: documents.appendingPathComponent(now))
    return own + now
  }

  // MARK: a folder the person chose

  func pickFolder(_ done: @escaping (String?) -> Void) {
    picked?(nil) // an earlier one that never came back
    picked = nil
    guard let top = Outside.top else { return done(nil) }
    picked = done
    let picker = UIDocumentPickerViewController(forOpeningContentTypes: [.folder])
    picker.delegate = self
    picker.directoryURL = documents // by itself it begins at what was used last, where there is nothing to choose
    top.present(picker, animated: true)
  }

  func documentPicker(_ controller: UIDocumentPickerViewController, didPickDocumentsAt urls: [URL]) {
    let done = picked
    picked = nil
    done?(urls.first.flatMap { try? place(of: $0) })
  }

  func documentPickerWasCancelled(_ controller: UIDocumentPickerViewController) {
    let done = picked
    picked = nil
    done?(nil)
  }

  func place(of folder: URL) throws -> String {
    let let_in = folder.startAccessingSecurityScopedResource()
    defer { if let_in { folder.stopAccessingSecurityScopedResource() } }
    return marked + (try folder.bookmarkData()).base64EncodedString() + "|"
  }

  private func inside(_ folder: String, _ name: String) -> String { folder.hasSuffix("|") ? folder + name : folder + "/" + name }

  /// A place for a file that is to come: its name is taken at once, by an empty file.
  func place(for name: String, in folder: String) throws -> String {
    making.lock()
    defer { making.unlock() }
    return try with(folder) { at in
      let now = free(name, in: at)
      guard files.createFile(atPath: at.appendingPathComponent(now).path, contents: nil) else { throw Lost() }
      return inside(folder, now)
    }
  }

  func makeFolder(_ name: String, in folder: String) throws -> String {
    making.lock()
    defer { making.unlock() }
    return try with(folder) { at in
      let now = free(name, in: at)
      try files.createDirectory(at: at.appendingPathComponent(now), withIntermediateDirectories: false)
      return inside(folder, now)
    }
  }

  /// All of it or nothing: beside its place first, then into it.
  func write(_ from: URL, to at: String) throws {
    try with(at) { to in
      let part = to.deletingLastPathComponent().appendingPathComponent(".\(UUID().uuidString).part")
      do {
        try files.copyItem(at: from, to: part)
        _ = try files.replaceItemAt(to, withItemAt: part)
      } catch {
        try? files.removeItem(at: part)
        if let made = try? files.attributesOfItem(atPath: to.path)[.size] as? Int, made == 0 { try? files.removeItem(at: to) }
        throw error
      }
    }
  }

  // MARK: what was saved, again

  /// Where the app can read it: itself in the app's folder, or a copy of one elsewhere. Nil when it is gone.
  func readable(_ at: String) -> URL? {
    try? with(at) { file in
      var folder: ObjCBool = false
      guard files.fileExists(atPath: file.path, isDirectory: &folder), !folder.boolValue else { throw Lost() }
      if at.hasPrefix(own) { return file }
      let to = files.temporaryDirectory.appendingPathComponent("saved/\(UUID().uuidString)", isDirectory: true)
      try files.createDirectory(at: to, withIntermediateDirectories: true)
      let copy = to.appendingPathComponent(file.lastPathComponent)
      try files.copyItem(at: file, to: copy)
      return copy
    }
  }

  /// A file to share: one of the app's own by its path, or one saved.
  func shareable(_ item: String) -> URL? {
    if item.hasPrefix(own) || item.hasPrefix(marked) { return readable(item) }
    return files.isReadableFile(atPath: item) ? URL(fileURLWithPath: item) : nil
  }

  func delete(_ at: String) {
    try? with(at) { file in
      var folder: ObjCBool = false
      guard files.fileExists(atPath: file.path, isDirectory: &folder), !folder.boolValue else { return }
      try files.removeItem(at: file)
    }
  }

  /// Copies it, and answers its SHA-256. One of another size is another file.
  func copy(_ at: String, to: URL, size: Int64) throws -> String {
    try with(at) { file in
      guard let n = try files.attributesOfItem(atPath: file.path)[.size] as? NSNumber, n.int64Value == size else { throw Lost() }
      try? files.removeItem(at: to)
      try files.copyItem(at: file, to: to)
    }
    return try sha256(of: to)
  }

  func thumbnail(_ at: String, _ done: @escaping (Data?) -> Void) {
    DispatchQueue.global(qos: .utility).async { [self] in
      guard let file = readable(at) else { return DispatchQueue.main.async { done(nil) } }
      let ask = QLThumbnailGenerator.Request(fileAt: file, size: CGSize(width: 256, height: 256), scale: 1, representationTypes: .thumbnail)
      QLThumbnailGenerator.shared.generateBestRepresentation(for: ask) { [files, own] made, _ in
        let jpeg = made?.uiImage.jpegData(compressionQuality: 0.82)
        if !at.hasPrefix(own) { try? files.removeItem(at: file.deletingLastPathComponent()) }
        DispatchQueue.main.async { done(jpeg) }
      }
    }
  }
}
