import 'dart:async';

import 'share_in.dart' show platform;

/// The screen stays on for as long as somebody wants it: a film that plays, a slideshow, the backup at night. Nobody touches the
/// phone meanwhile, and it would turn its screen off in the middle. Each lets go by itself; the phone sleeps as always after the last.
abstract final class KeepAwake {
  static final _who = <Object>{};

  static void hold(Object who, bool on) {
    final was = _who.isNotEmpty;
    on ? _who.add(who) : _who.remove(who);
    if (_who.isNotEmpty == was) return;
    unawaited(platform.invokeMethod<void>('keepAwake', _who.isNotEmpty).catchError((_) {}));
  }
}
