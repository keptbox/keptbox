import Flutter
import UIKit
import UserNotifications
import workmanager_apple

/// The one task iOS runs for backups (Info.plist, BGTaskSchedulerPermittedIdentifiers; ADR 0088).
let backupTask = "app.keptbox.keptbox.backup"

@main
@objc class AppDelegate: FlutterAppDelegate, FlutterImplicitEngineDelegate {
  private var platform: PlatformChannel?

  override func application(
    _ application: UIApplication,
    didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]?
  ) -> Bool {
    // The backup in the background runs in an engine of its own, which needs the plugins too.
    WorkmanagerPlugin.setPluginRegistrantCallback { registry in
      GeneratedPluginRegistrant.register(with: registry)
    }
    UNUserNotificationCenter.current().delegate = self // a warning shows while KeptBox is open too, and a tap opens its page
    // iOS hands a task only to a launch that registered for it before this returns.
    WorkmanagerPlugin.registerBGProcessingTask(withIdentifier: backupTask)
    WorkmanagerPlugin.registerLaunchHandlers()
    return super.application(application, didFinishLaunchingWithOptions: launchOptions)
  }

  func didInitializeImplicitFlutterEngine(_ engineBridge: FlutterImplicitEngineBridge) {
    GeneratedPluginRegistrant.register(with: engineBridge.pluginRegistry)
    if let registrar = engineBridge.pluginRegistry.registrar(forPlugin: "KeptBoxPlatform") {
      platform = PlatformChannel(messenger: registrar.messenger())
    }
  }
}
