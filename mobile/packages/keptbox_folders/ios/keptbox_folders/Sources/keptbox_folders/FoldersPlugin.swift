import Flutter
import KeptboxFoldersCore
import Photos
import UIKit
import UniformTypeIdentifiers

/// keptbox_folders on iOS (K1795): folders chosen in Files, the photo library through PhotoKit, charging and
/// heat. What iOS has no counterpart for (alarms on the minute, a service that stays, Android's notification
/// pages, other apps' folders) answers "not implemented", which the Dart side turns into "not here".
public class FoldersPlugin: NSObject, FlutterPlugin, UIDocumentPickerDelegate {
    private let store = FolderStore()
    private let work = DispatchQueue(label: "app.keptbox.folders", qos: .userInitiated, attributes: .concurrent)
    private var picking: FlutterResult?

    public static func register(with registrar: FlutterPluginRegistrar) {
        let channel = FlutterMethodChannel(name: "keptbox/folders", binaryMessenger: registrar.messenger())
        registrar.addMethodCallDelegate(FoldersPlugin(), channel: channel)
    }

    /// Off the main thread, and nothing that goes wrong there may end the app.
    private func off(_ result: @escaping FlutterResult, _ body: @escaping () throws -> Any?) {
        work.async {
            let answer: Any?
            do {
                answer = try body()
            } catch let e as FolderError {
                answer = FlutterError(code: e.code, message: e.description, details: nil)
            } catch {
                answer = FlutterError(code: "folders", message: "\(error.localizedDescription)", details: nil)
            }
            DispatchQueue.main.async { result(answer) }
        }
    }

    public func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
        if PhotoLibrary.shared.answer(call, result) { return }
        let a = call.arguments as? [String: Any] ?? [:]
        let uri = a["uri"] as? String ?? ""
        let id = a["id"] as? String ?? ""
        switch call.method {
        case "pick":
            pick(result)
        case "list":
            off(result) { try self.store.list(uri) }
        case "listed":
            result(store.listed(uri))
        case "stopListing":
            store.stopListing(uri)
            result(nil)
        case "open":
            off(result) {
                let o = try self.store.open(uri, id)
                return ["key": o.key, "size": o.size]
            }
        case "read":
            let key = a["key"] as? String ?? ""
            let offset = (a["offset"] as? NSNumber)?.int64Value ?? 0
            let count = (a["count"] as? NSNumber)?.intValue ?? 0
            off(result) { FlutterStandardTypedData(bytes: try self.store.read(key, offset, count)) }
        case "close":
            store.close(a["key"] as? String ?? "")
            result(nil)
        case "sha256":
            off(result) { try self.store.sha256(uri, id) }
        case "documentUri":
            off(result) { try self.store.documentURL(uri, id) }
        case "canDelete", "allowDelete":
            // Files gave writing with the folder: there is nothing more to ask iOS for.
            off(result) { self.store.canDelete(uri) }
        case "delete":
            off(result) { try self.store.delete(uri, id) }
        case "forget":
            store.forget(uri)
            result(nil)
        case "isCharging":
            result(charging() ?? true) // when it cannot tell, nothing is held back for it
        case "heat":
            result(["level": heatLevel(ProcessInfo.processInfo.thermalState), "celsius": 0])
        case "phoneState":
            result(phoneState())
        #if DEBUG
        case "keepForTest":
            // Only in debug builds: a folder of the app's own, kept as if chosen in Files, so that the
            // integration test can go through the channel without the picker.
            guard let path = a["path"] as? String, !path.isEmpty else {
                return result(FlutterError(code: "folders", message: "keepForTest wants the path of a folder of the app's own", details: nil))
            }
            off(result) {
                let kept = try self.store.add(URL(fileURLWithPath: path, isDirectory: true))
                return ["uri": kept.uri, "name": kept.name]
            }
        #endif
        default:
            // tidyChannels, arm, hideReadyNotification, askExactAlarms: Android's alone.
            result(FlutterMethodNotImplemented)
        }
    }

    // MARK: choosing a folder in Files

    private func top() -> UIViewController? {
        let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
        let window = scenes.flatMap { $0.windows }.first { $0.isKeyWindow } ?? scenes.first?.windows.first
        var vc = window?.rootViewController
        while let shown = vc?.presentedViewController { vc = shown }
        return vc
    }

    private func pick(_ result: @escaping FlutterResult) {
        guard picking == nil else {
            result(FlutterError(code: "folders", message: "A folder is being chosen already.", details: nil))
            return
        }
        guard let vc = top() else {
            result(FlutterError(code: "folders", message: "no screen to ask on", details: nil))
            return
        }
        let picker = UIDocumentPickerViewController(forOpeningContentTypes: [.folder])
        picker.delegate = self
        picker.allowsMultipleSelection = false
        picking = result
        vc.present(picker, animated: true)
    }

    public func documentPicker(_ controller: UIDocumentPickerViewController, didPickDocumentsAt urls: [URL]) {
        guard let result = picking else { return }
        picking = nil
        guard let url = urls.first else { return result(nil) }
        do {
            let kept = try store.add(url)
            result(["uri": kept.uri, "name": kept.name])
        } catch {
            result(FlutterError(code: "folders", message: error.localizedDescription, details: nil))
        }
    }

    public func documentPickerWasCancelled(_ controller: UIDocumentPickerViewController) {
        picking?(nil)
        picking = nil
    }

    // MARK: the phone

    private func charging() -> Bool? {
        let d = UIDevice.current
        d.isBatteryMonitoringEnabled = true
        switch d.batteryState {
        case .charging, .full: return true
        case .unplugged: return false
        default: return nil
        }
    }

    private func phoneState() -> [String: Any] {
        let d = UIDevice.current
        d.isBatteryMonitoringEnabled = true
        var s: [String: Any] = [
            "system": "iOS \(d.systemVersion)",
            "maker": "Apple",
            "model": d.model,
            "battery": d.batteryLevel < 0 ? -1 : Int((d.batteryLevel * 100).rounded()),
            "heat": heatLevel(ProcessInfo.processInfo.thermalState),
            "lowPower": ProcessInfo.processInfo.isLowPowerModeEnabled,
            "backgroundRefresh": UIApplication.shared.backgroundRefreshStatus == .available,
        ]
        if let c = charging() { s["plugged"] = c }
        s["photos"] = photosAccess()
        return s
    }

    // MARK: the photo library

    /// What the person allowed of the library, for the log.
    private func photosAccess() -> String {
        switch PHPhotoLibrary.authorizationStatus(for: .readWrite) {
        case .authorized: return "all"
        case .limited: return "chosen"
        case .denied: return "denied"
        case .restricted: return "restricted"
        case .notDetermined: return "not asked"
        @unknown default: return "unknown"
        }
    }
}
