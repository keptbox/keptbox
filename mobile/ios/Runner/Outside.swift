import AVFoundation
import Flutter
import QuickLook
import UIKit

/// What goes to iOS's own windows: a file shown, shared, printed, or put somewhere by the person.
enum Outside {
  static var window: UIWindow? {
    let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
    let windows = scenes.flatMap(\.windows)
    return windows.first(where: \.isKeyWindow) ?? windows.first
  }

  static var top: UIViewController? {
    var at = window?.rootViewController
    while let next = at?.presentedViewController, !next.isBeingDismissed { at = next }
    return at
  }

  private static var held: AnyObject? // iOS holds its delegates only weakly

  /// Shows the file with iOS's own viewer, from which it can go on to any app. False when iOS cannot show it.
  static func show(_ file: URL) -> Bool {
    guard FileManager.default.isReadableFile(atPath: file.path), let top else { return false }
    guard QLPreviewController.canPreview(file as NSURL) else {
      share([file]) {}
      return true
    }
    let one = OneFile(file)
    held = one
    let page = QLPreviewController()
    page.dataSource = one
    top.present(page, animated: true)
    return true
  }

  /// Done once its window is open: which app it went to, if any, is not told.
  static func share(_ files: [URL], _ done: @escaping () -> Void) {
    guard let top else { return done() }
    let sheet = UIActivityViewController(activityItems: files, applicationActivities: nil)
    sheet.popoverPresentationController?.sourceView = top.view // an iPad shows it beside something
    sheet.popoverPresentationController?.sourceRect = CGRect(x: top.view.bounds.midX, y: top.view.bounds.midY, width: 0, height: 0)
    sheet.popoverPresentationController?.permittedArrowDirections = []
    top.present(sheet, animated: true, completion: done)
  }

  static func printFile(_ file: URL, name: String, _ done: @escaping (Any?) -> Void) {
    guard UIPrintInteractionController.canPrint(file) else {
      return done(FlutterError(code: "print", message: "Could not print", details: nil))
    }
    let info = UIPrintInfo.printInfo()
    info.jobName = name
    let printing = UIPrintInteractionController.shared
    printing.printInfo = info
    printing.printingItem = file
    printing.present(animated: true)
    done(nil)
  }

  /// The person puts copies where they like. True once they are there, false if they went back.
  static func export(_ files: [URL], names: [String], _ done: @escaping (Bool) -> Void) {
    let place = FileManager.default.temporaryDirectory.appendingPathComponent("export/\(UUID().uuidString)", isDirectory: true)
    var named: [URL] = []
    do {
      for (i, file) in files.enumerated() { // under the name it is to have; each in a folder of its own, for two of one name
        let folder = place.appendingPathComponent("\(i)", isDirectory: true)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        let to = folder.appendingPathComponent(SavedPlaces.plain(names[i]))
        try FileManager.default.copyItem(at: file, to: to)
        named.append(to)
      }
    } catch {
      try? FileManager.default.removeItem(at: place)
      return done(false)
    }
    guard let top, !named.isEmpty else { return done(false) }
    let wait = Export { ok in
      held = nil
      try? FileManager.default.removeItem(at: place)
      done(ok)
    }
    held = wait
    let picker = UIDocumentPickerViewController(forExporting: named, asCopy: true)
    picker.delegate = wait
    top.present(picker, animated: true)
  }

  private final class OneFile: NSObject, QLPreviewControllerDataSource {
    let file: URL
    init(_ file: URL) { self.file = file }
    func numberOfPreviewItems(in controller: QLPreviewController) -> Int { 1 }
    func previewController(_ controller: QLPreviewController, previewItemAt index: Int) -> QLPreviewItem { file as NSURL }
  }

  private final class Export: NSObject, UIDocumentPickerDelegate {
    let done: (Bool) -> Void
    init(_ done: @escaping (Bool) -> Void) { self.done = done }
    func documentPicker(_ controller: UIDocumentPickerViewController, didPickDocumentsAt urls: [URL]) { done(!urls.isEmpty) }
    func documentPickerWasCancelled(_ controller: UIDocumentPickerViewController) { done(false) }
  }
}

/// A picture out of a video, for its small picture.
enum Frames {
  private static func asset(_ url: URL, _ headers: [String: String]?) -> AVURLAsset {
    AVURLAsset(url: url, options: headers.map { ["AVURLAssetHTTPHeaderFieldsKey": $0] })
  }

  static func take(from url: URL?, headers: [String: String]?, _ done: @escaping (Data?) -> Void) {
    guard let url else { return done(nil) }
    let frames = AVAssetImageGenerator(asset: asset(url, headers))
    frames.appliesPreferredTrackTransform = true
    frames.maximumSize = CGSize(width: 1024, height: 1024)
    // One second in, or what there is: many videos begin black.
    frames.requestedTimeToleranceBefore = .positiveInfinity
    frames.requestedTimeToleranceAfter = .positiveInfinity
    frames.generateCGImagesAsynchronously(forTimes: [NSValue(time: CMTime(seconds: 1, preferredTimescale: 600))]) { _, image, _, _, _ in
      let jpeg = image.flatMap { UIImage(cgImage: $0).jpegData(compressionQuality: 0.82) }
      DispatchQueue.main.async {
        _ = frames // held until it is done
        done(jpeg)
      }
    }
  }

  static func hasVideo(_ url: URL?, headers: [String: String]?, _ done: @escaping (Bool) -> Void) {
    guard let url else { return done(false) }
    let film = asset(url, headers)
    film.loadValuesAsynchronously(forKeys: ["tracks"]) {
      let has = film.statusOfValue(forKey: "tracks", error: nil) == .loaded && !film.tracks(withMediaType: .video).isEmpty
      DispatchQueue.main.async { done(has) }
    }
  }
}
