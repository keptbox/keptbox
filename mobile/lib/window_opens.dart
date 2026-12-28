import 'dart:async';

import 'package:flutter/widgets.dart';

/// Comes once somebody opens the app; at once if it is open. True: it had to wait.
///
/// Android starts the whole app with nobody there too (2026-12-27). The music's service belongs to it, and whoever binds to that
/// service starts it: the phone's Bluetooth does, each time it comes on, and every backup in the background did until our copy of the
/// music plugin (third_party/audio_service). With no window it was never told that it is not on screen: it signed in, and began a
/// backup of its own, also right after the person had pressed Stop. Whoever opened it later found it begun by half, under the
/// plain name of any phone, as the phone's own comes from the window.
///
/// Opened, it is not in front in the same moment: that is waited for, but not for long, as a question of Android's may lie over it.
Future<bool> windowOpens({Duration front = const Duration(milliseconds: 500)}) async {
  if (WidgetsBinding.instance.lifecycleState == AppLifecycleState.resumed) return false;
  final watch = _Watch();
  try {
    await watch.window.future;
    await watch.front.future.timeout(front, onTimeout: () {});
  } finally {
    WidgetsBinding.instance.removeObserver(watch);
  }
  return true;
}

class _Watch with WidgetsBindingObserver {
  _Watch() {
    WidgetsBinding.instance.addObserver(this);
    if (WidgetsBinding.instance.lifecycleState case final now?) didChangeAppLifecycleState(now);
  }

  final window = Completer<void>(), front = Completer<void>();

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state != AppLifecycleState.detached && !window.isCompleted) window.complete();
    if (state == AppLifecycleState.resumed && !front.isCompleted) front.complete();
  }
}
