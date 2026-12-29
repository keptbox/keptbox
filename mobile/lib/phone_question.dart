import 'dart:async';

import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';

import 'phone.dart' show onIOS;
import 'share_in.dart' show platform;

/// The phone's own question for the finger or the PIN (VaultLock.kt).
///
/// It can go away without a word: the phone's interface closed it, or it never came up. Then there is no answer, and a button
/// that waits for one stays off until the app is closed (the owner, 2026-12-29). [quiet] is called when the app has been in
/// front for a while without an answer: whoever asked says so and lets the person ask again. An answer that comes after all
/// still counts, until another question was asked: the one before then ends with [overtaken].
Future<T?> askPhone<T>(String method, Map<String, Object?> args, {void Function()? quiet}) async {
  final watch = quiet == null || onIOS ? null : _Watch(quiet);
  try {
    return await platform.invokeMethod<T>(method, args);
  } finally {
    watch?.end();
  }
}

/// How long the app is in front without an answer before it counts as gone. An answer comes with the question's end. To come up
/// it has twice as long.
Duration questionPatience = const Duration(seconds: 2);

/// Whether this one ended because another was asked in its place.
bool overtaken(PlatformException e) => e.message == 'overtaken';

class _Watch with WidgetsBindingObserver {
  _Watch(this.quiet) {
    WidgetsBinding.instance.addObserver(this);
    if (WidgetsBinding.instance.lifecycleState case null || AppLifecycleState.resumed) _timer = Timer(questionPatience * 2, quiet);
  }
  final void Function() quiet;
  Timer? _timer;

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    // The question is in front of the app: with it gone the app is in front again.
    _timer?.cancel();
    if (state == AppLifecycleState.resumed) _timer = Timer(questionPatience, quiet);
  }

  void end() {
    _timer?.cancel();
    WidgetsBinding.instance.removeObserver(this);
  }
}
