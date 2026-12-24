import CryptoKit
import Flutter
import keptbox_folders
import UIKit

/// The app's own channel, "keptbox/platform" (Android: MainActivity). What iOS has no such thing for (the list of apps to share
/// with, a shortcut to one folder, a maker's battery page) answers "not implemented", which the app takes as "not on this phone" (K1801).
final class PlatformChannel {
  private let channel: FlutterMethodChannel
  private var working: UIBackgroundTaskIdentifier = .invalid
  private var holders: Set<String> = [] // transfers, the backup: the time goes on while any of them asks
  private let saved = SavedPlaces()
  private let lock = PhoneLock()
  private let cover = Cover()
  private let reading = SharedReading()
  // What came from outside, until the app asks for it: it may have started the app.
  private static weak var now: PlatformChannel?
  private static var link: String?
  private static var todo: String?
  private let work = DispatchQueue(label: "app.keptbox.platform", qos: .userInitiated, attributes: .concurrent)

  init(messenger: FlutterBinaryMessenger) {
    channel = FlutterMethodChannel(name: "keptbox/platform", binaryMessenger: messenger)
    channel.setMethodCallHandler { [weak self] call, result in
      guard let self else { return result(FlutterMethodNotImplemented) }
      self.answer(call, result)
    }
    Self.now = self
    NotificationCenter.default.addObserver(forName: UIApplication.didBecomeActiveNotification, object: nil, queue: .main) { _ in
      if SharedIn.common?.waits == true { Self.sharedCame() }
    }
  }

  /// Something was shared from another app (Share/). The app may not have been opened by it: seen at every return as well.
  private static func sharedCame() { now?.channel.invokeMethod("shared", arguments: nil) }

  /// Where what was shared lies until it is on the server; the app empties it at its start (removeLeftovers).
  private static var sharedPlace: URL? {
    FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask).first?.appendingPathComponent("shared-in", isDirectory: true)
  }

  /// Back from the server's sign-in page in the browser, or from sharing in another app.
  static func came(_ url: URL) {
    guard url.scheme == "keptbox" else { return }
    guard url.host != "shared" else { return sharedCame() }
    link = url.absoluteString
    now?.channel.invokeMethod("signInLink", arguments: nil)
  }

  /// From a long press on the app's icon.
  static func chosen(_ item: UIApplicationShortcutItem) {
    guard actions.contains(where: { $0.what == item.type }) else { return }
    todo = item.type
    now?.channel.invokeMethod("openNode", arguments: nil)
  }

  private static let actions = [(what: "upload", icon: "square.and.arrow.up"), (what: "search", icon: "magnifyingglass"), (what: "text", icon: "doc.badge.plus")]

  private func answer(_ call: FlutterMethodCall, _ result: @escaping FlutterResult) {
    let a = call.arguments as? [String: Any] ?? [:]
    func text(_ name: String) -> String { a[name] as? String ?? "" }
    func bytes(_ name: String) -> Data { (a[name] as? FlutterStandardTypedData)?.data ?? Data() }
    /// Off the main thread; an error is told as Android tells it.
    func later(_ code: String, _ job: @escaping () throws -> Any?) {
      work.async {
        let answer: Any?
        do { answer = try job() } catch { answer = FlutterError(code: code, message: "\(type(of: error))", details: nil) }
        DispatchQueue.main.async { result(answer) }
      }
    }
    func opened(_ data: Result<Data?, PhoneLock.Failure>) {
      switch data {
      case .success(let d): result(d.map { FlutterStandardTypedData(bytes: $0) })
      case .failure(let f): result(FlutterError(code: "lock", message: f.rawValue, details: nil))
      }
    }
    func sealed(_ made: Result<(iv: Data, sealed: Data)?, PhoneLock.Failure>) {
      switch made {
      case .success(let s): result(s.map { ["iv": FlutterStandardTypedData(bytes: $0.iv), "sealed": FlutterStandardTypedData(bytes: $0.sealed)] })
      case .failure(let f): result(FlutterError(code: "lock", message: f.rawValue, details: nil))
      }
    }

    switch call.method {
    case "keepWorking":
      keepWorking(a["on"] as? Bool ?? false, for: a["for"] as? String ?? "transfers")
      result(nil)
    case "openSettings", "openLockSettings":
      // KeptBox's own page in Settings, the only one iOS lets an app open: Background App Refresh, Photos, Face ID.
      if let url = URL(string: UIApplication.openSettingsURLString) { UIApplication.shared.open(url) }
      result(nil)
    case "openBrowser":
      guard let address = call.arguments as? String, let url = URL(string: address),
            let scheme = url.scheme?.lowercased(), scheme == "https" || scheme == "http",
            let host = url.host, !host.isEmpty else { return result(false) }
      UIApplication.shared.open(url, options: [:]) { result($0) }
    case "takeSignInLink":
      result(Self.link)
      Self.link = nil
    case "takeOpenNode":
      result(Self.todo.map { ["do": $0] })
      Self.todo = nil
    case "launcherActions":
      UIApplication.shared.shortcutItems = Self.actions.compactMap { act in
        (a[act.what] as? String).map { UIApplicationShortcutItem(type: act.what, localizedTitle: $0, localizedSubtitle: nil, icon: UIApplicationShortcutIcon(systemImageName: act.icon)) }
      }
      result(nil)
    case "deviceName":
      result("KeptBox iOS (\(Self.model); iOS \(UIDevice.current.systemVersion))")
    case "keepAwake":
      UIApplication.shared.isIdleTimerDisabled = call.arguments as? Bool ?? false
      result(nil)
    case "secureScreen":
      cover.secret = call.arguments as? Bool ?? false
      result(nil)
    case "hideInRecents":
      cover.locked = call.arguments as? Bool ?? false
      result(nil)
    case "keepOutOfBackup":
      var place = URL(fileURLWithPath: call.arguments as? String ?? "", isDirectory: true)
      var how = URLResourceValues()
      how.isExcludedFromBackup = true
      do {
        try place.setResourceValues(how)
        place.removeAllCachedResourceValues()
        result(try place.resourceValues(forKeys: [.isExcludedFromBackupKey]).isExcludedFromBackup)
      } catch { result(FlutterError(code: "backup", message: "\(type(of: error))", details: nil)) }
    case "sha256File":
      later("sha") { try sha256(of: URL(fileURLWithPath: text("path"))) }

    case "vaultSeal", "vaultOpen":
      func number(_ name: String) -> Int64? { (a[name] as? NSNumber)?.int64Value }
      let seal = call.method == "vaultSeal", key = bytes("key"), id = bytes("id"), size = number("size") ?? 0
      later("vault") {
        if seal {
          try PhoneCipher.seal(from: text("from"), to: text("to"), key: key, id: id, size: size, padded: number("padded") ?? size)
        } else {
          try PhoneCipher.open(from: text("from"), to: text("to"), key: key, id: id, size: size, skip: number("skip") ?? 0)
        }
        return nil
      }

    // Files on this phone.
    case "saveToDownloads":
      later("save") { [saved] in try saved.save(URL(fileURLWithPath: text("path")), as: text("name")) }
    case "savedFile":
      later("save") { [saved] in saved.readable(text("at"))?.path.precomposedStringWithCanonicalMapping }
    case "openSaved":
      work.async { [saved] in
        let file = saved.readable(text("at"))
        DispatchQueue.main.async { result(file.map { Outside.show($0) } ?? false) }
      }
    case "deleteSaved":
      later("save") { [saved] in saved.delete(text("at")); return nil }
    case "savedThumbnail":
      saved.thumbnail(text("at")) { small in result(small.map { FlutterStandardTypedData(bytes: $0) }) }
    case "copySavedForShare":
      later("save") { [saved] in try saved.copy(text("at"), to: URL(fileURLWithPath: text("path")), size: (a["size"] as? NSNumber)?.int64Value ?? -1) }
    case "pickSaveTarget":
      saved.pickFolder { [saved] folder in
        result(folder.flatMap { try? saved.place(for: text("name"), in: $0) })
      }
    case "pickSaveFolder":
      saved.pickFolder { result($0) }
    case "copyToTarget":
      later("save") { [saved] in try saved.write(URL(fileURLWithPath: text("path")), to: text("target")); return nil }
    case "makeFolderIn":
      later("save") { [saved] in try saved.makeFolder(text("name"), in: text("folder")) }
    case "copyInto":
      later("save") { [saved] in
        let at = try saved.place(for: text("name"), in: text("folder"))
        try saved.write(URL(fileURLWithPath: text("path")), to: at)
        return at
      }
    case "saveAs":
      Outside.export([URL(fileURLWithPath: text("path"))], names: [text("name")]) { result($0) }
    case "saveAllTo":
      let files = a["files"] as? [[String: Any]] ?? []
      Outside.export(files.map { URL(fileURLWithPath: $0["path"] as? String ?? "") }, names: files.map { $0["name"] as? String ?? "" }) { result($0) }
    #if targetEnvironment(simulator)
    case "placeForTest":
      result(try? saved.place(of: URL(fileURLWithPath: text("path"))))
    #endif

    // Shared from other apps (share_in.dart).
    case "takeShared":
      later("shared") {
        guard let place = Self.sharedPlace, let got = SharedIn.common?.take(into: place) else { return nil }
        return ["text": false, "refused": got.refused, "files": got.files.map { f in
          ["uri": f.url.absoluteString, "name": f.url.lastPathComponent, "size": f.size, "mtime": f.changed.map { Int64($0.timeIntervalSince1970 * 1000) } as Any]
        }]
      }
    case "sharedOpen":
      later("unreadable") { [reading] in try reading.open(text("uri"), in: Self.sharedPlace) }
    case "sharedRead":
      let key = a["key"] as? Int ?? 0, offset = (a["offset"] as? NSNumber)?.uint64Value ?? 0, count = a["count"] as? Int ?? 0
      later("unreadable") { [reading] in FlutterStandardTypedData(bytes: try reading.read(key, at: offset, count)) }
    case "sharedClose":
      reading.close(a["key"] as? Int ?? 0)
      result(nil)
    case "sharedDone":
      later("unreadable") { [reading] in reading.remove(text("uri"), in: Self.sharedPlace); return nil }

    // Other apps.
    case "openFile":
      result(Outside.show(URL(fileURLWithPath: text("path"))))
    case "shareFiles":
      work.async { [saved] in
        let items = (a["items"] as? [String] ?? []).compactMap { saved.shareable($0) }
        DispatchQueue.main.async {
          items.isEmpty ? result(FlutterError(code: "share", message: "Could not open app", details: nil)) : Outside.share(items) { result(nil) }
        }
      }
    case "printFile":
      Outside.printFile(URL(fileURLWithPath: text("path")), name: text("name")) { result($0) }

    // Pictures.
    case "toJpeg":
      let png = bytes("png")
      later("picture") { UIImage(data: png)?.jpegData(compressionQuality: 0.82).map { FlutterStandardTypedData(bytes: $0) } }
    case "videoFrame":
      Frames.take(from: URL(string: text("url")), headers: a["headers"] as? [String: String]) { f in result(f.map { FlutterStandardTypedData(bytes: $0) }) }
    case "videoFrameFile":
      Frames.take(from: URL(fileURLWithPath: text("path")), headers: nil) { f in result(f.map { FlutterStandardTypedData(bytes: $0) }) }
    case "hasVideo":
      let url = (a["path"] as? String).map { URL(fileURLWithPath: $0) } ?? URL(string: text("url"))
      Frames.hasVideo(url, headers: a["headers"] as? [String: String]) { result($0) }

    // The phone's lock.
    case "askIdentity": lock.confirm(text("subtitle")) { result($0) }
    case "hasScreenLock": result(lock.hasScreenLock)
    case "lockAvailable": result(lock.hasFinger)
    case "lockSeal": lock.seal(bytes("key"), .finger, why: text("subtitle"), other: text("cancel"), done: sealed)
    case "lockOpen": lock.open(bytes("iv"), bytes("sealed"), .finger, why: text("subtitle"), other: text("cancel"), done: opened)
    case "lockForget":
      lock.forget(.finger)
      result(nil)
    case "lockedSeal": lock.seal(bytes("key"), .anyLock, why: text("subtitle"), other: nil, done: sealed)
    case "lockedOpen": lock.open(bytes("iv"), bytes("sealed"), .anyLock, why: text("subtitle"), other: nil, passed: a["passed"] as? Bool ?? false, done: opened)
    default:
      if !PhotoLibrary.shared.answer(call, result) { result(FlutterMethodNotImplemented) }
    }
  }

  /// "iPhone17,3": iOS does not say the name one buys it by.
  private static let model: String = {
    if let simulated = ProcessInfo.processInfo.environment["SIMULATOR_MODEL_IDENTIFIER"] { return simulated }
    var info = utsname()
    uname(&info)
    return withUnsafeBytes(of: &info.machine) { String(decoding: $0.prefix { $0 != 0 }, as: UTF8.self) }
  }()

  /// While transfers go, leaving the app gives them the time iOS allows (about half a minute) to finish
  /// the part in hand; an upload cut there goes on from where it was the next time (Android: a service).
  private func keepWorking(_ on: Bool, for holder: String) {
    if on { holders.insert(holder) } else { holders.remove(holder) }
    if !holders.isEmpty, working == .invalid {
      working = UIApplication.shared.beginBackgroundTask(withName: "KeptBox transfers") { [weak self] in
        self?.holders.removeAll()
        self?.stop()
      }
    } else if holders.isEmpty {
      stop()
    }
  }

  private func stop() {
    guard working != .invalid else { return }
    UIApplication.shared.endBackgroundTask(working)
    working = .invalid
  }
}

func sha256(of file: URL) throws -> String {
  let from = try FileHandle(forReadingFrom: file)
  defer { try? from.close() }
  var hash = SHA256()
  while try autoreleasepool(invoking: {
    guard let part = try from.read(upToCount: 1 << 20), !part.isEmpty else { return false }
    hash.update(data: part)
    return true
  }) {}
  return hash.finalize().map { String(format: "%02x", $0) }.joined()
}

/// Covers the window while the app is not the front one: iOS keeps a picture of it for the list of recent apps. Screenshots cannot
/// be forbidden on iOS.
final class Cover {
  var secret = false // a page that shows secrets is open
  var locked = false // the app's lock is on
  private var view: UIView?

  init() {
    let hear = NotificationCenter.default
    for (name, on) in [(UIApplication.willResignActiveNotification, true), (UIScene.willDeactivateNotification, true),
                       (UIApplication.didBecomeActiveNotification, false), (UIScene.didActivateNotification, false)] {
      hear.addObserver(forName: name, object: nil, queue: .main) { [weak self] _ in self?.show(on) }
    }
  }

  private func show(_ on: Bool) {
    view?.removeFromSuperview()
    view = nil
    guard on, secret || locked, let window = Outside.window else { return }
    let over = UIView(frame: window.bounds)
    over.backgroundColor = .systemBackground
    over.autoresizingMask = [.flexibleWidth, .flexibleHeight]
    window.addSubview(over)
    view = over
  }
}

/// The shared files being uploaded, read a part at a time.
final class SharedReading {
  private var open: [Int: FileHandle] = [:]
  private var next = 1
  private let lock = NSLock()

  /// Only what lies in [place]: the address comes back from the app, and names one file.
  private func file(_ uri: String, in place: URL?) throws -> URL {
    guard let place, let url = URL(string: uri), url.isFileURL,
          url.standardizedFileURL.path.hasPrefix(place.standardizedFileURL.path + "/") else { throw CocoaError(.fileReadNoPermission) }
    return url
  }

  func open(_ uri: String, in place: URL?) throws -> [String: Any] {
    let handle = try FileHandle(forReadingFrom: file(uri, in: place))
    let size = try handle.seekToEnd()
    lock.lock()
    defer { lock.unlock() }
    let key = next
    next += 1
    open[key] = handle
    return ["key": key, "size": Int64(size)]
  }

  func read(_ key: Int, at offset: UInt64, _ count: Int) throws -> Data {
    lock.lock()
    defer { lock.unlock() }
    guard let handle = open[key] else { throw CocoaError(.fileReadNoSuchFile) }
    try handle.seek(toOffset: offset)
    return try handle.read(upToCount: count) ?? Data()
  }

  func close(_ key: Int) {
    lock.lock()
    defer { lock.unlock() }
    try? open.removeValue(forKey: key)?.close()
  }

  func remove(_ uri: String, in place: URL?) {
    if let url = try? file(uri, in: place) { try? FileManager.default.removeItem(at: url) }
  }
}
