import Flutter
import UIKit

/// What comes from outside goes to the app's own channel: the way back from a sign-in in the browser, and what was
/// chosen from the menu of the app's icon.
class SceneDelegate: FlutterSceneDelegate {
  override func scene(_ scene: UIScene, willConnectTo session: UISceneSession, options: UIScene.ConnectionOptions) {
    options.urlContexts.first.map { PlatformChannel.came($0.url) }
    options.shortcutItem.map(PlatformChannel.chosen)
    super.scene(scene, willConnectTo: session, options: options)
  }

  override func scene(_ scene: UIScene, openURLContexts contexts: Set<UIOpenURLContext>) {
    contexts.first.map { PlatformChannel.came($0.url) }
    super.scene(scene, openURLContexts: contexts)
  }

  override func windowScene(_ scene: UIWindowScene, performActionFor item: UIApplicationShortcutItem, completionHandler done: @escaping (Bool) -> Void) {
    PlatformChannel.chosen(item)
    done(true)
  }
}
