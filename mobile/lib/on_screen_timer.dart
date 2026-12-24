import 'dart:async';

import 'package:flutter/widgets.dart';

/// A timer for what only matters while somebody looks. The app lives on behind the screen for a transfer, for music or for
/// the notice of new photos, and an ordinary timer then goes on waking the phone, asking the server among other things.
///
/// Behind the screen a periodic one rests, or comes every [away] where something does wait for it; back on screen it comes
/// at once if it missed its time. A single one whose time came behind the screen comes when the app is back.
class OnScreenTimer with WidgetsBindingObserver implements Timer {
  OnScreenTimer(Duration after, void Function() then) : this._(after, null, false, (_) => then());
  OnScreenTimer.periodic(Duration every, void Function(Timer) then, {Duration? away}) : this._(every, away, true, then);

  OnScreenTimer._(this._every, this._away, this._again, this._then) {
    WidgetsBinding.instance.addObserver(this);
    _hidden = _behind(WidgetsBinding.instance.lifecycleState);
    _arm();
  }

  final Duration _every;
  final Duration? _away;
  final bool _again;
  final void Function(Timer) _then;
  Timer? _timer;
  late bool _hidden;
  bool _missed = false, _active = true;
  int _tick = 0;

  // Only seen in part, as beside another app, is still on screen.
  static bool _behind(AppLifecycleState? s) => s == AppLifecycleState.hidden || s == AppLifecycleState.paused || s == AppLifecycleState.detached;

  void _arm() {
    _timer?.cancel();
    if (_again && _hidden && _away == null) {
      _missed = true;
      return;
    }
    _timer = Timer(_again && _hidden ? _away! : _every, _due);
  }

  void _due() {
    if (_hidden && !_again) {
      _missed = true;
      return;
    }
    if (_again) {
      _arm();
    } else {
      cancel();
    }
    _tick++;
    _then(this);
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    final hidden = _behind(state);
    if (!_active || hidden == _hidden) return;
    _hidden = hidden;
    if (!hidden && (_missed || _again)) {
      _missed = false;
      _timer?.cancel();
      _due();
    } else if (_again) {
      _arm();
    }
  }

  @override
  void cancel() {
    if (!_active) return;
    _active = false;
    _timer?.cancel();
    WidgetsBinding.instance.removeObserver(this);
  }

  @override
  bool get isActive => _active;
  @override
  int get tick => _tick;
}
