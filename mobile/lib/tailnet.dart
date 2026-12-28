import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'i18n.dart';

const _enabled = 'connection-tailscale';
const _earlier = ['connection-unknown-wifi', 'connection-home-ssids', 'connection-tailscale-ours'];
const _channel = MethodChannel('keptbox/tailnet');
final _changes = ValueNotifier(0);

Future<T?> _call<T>(String method, [Object? arguments]) async {
  try {
    return await _channel.invokeMethod<T>(method, arguments);
  } on Exception {
    return null;
  }
}

/// Asks the Tailscale app to connect when the server is out of reach: at once on mobile data, which is never home, and
/// on Wi-Fi when the server does not answer within a moment. It never turns it off: that is the person's (the owner, 2026-12-22). It
/// did, at home; but a tunnel may lead into the home network, and then a café looked like home, and an upload ended. It does not go
/// by the name of the Wi-Fi: Android tells that only to an app that may know where the phone is, and only with location
/// on, and with location off every Wi-Fi looked like a strange one, the one at home too.
class Tailnet with WidgetsBindingObserver {
  Tailnet(this.onSent, this.reaches, {this.needed = _no, this.onLine, DateTime Function()? clock}) : _clock = clock ?? DateTime.now {
    WidgetsBinding.instance.addObserver(this);
    _changes.addListener(check);
    _channel.setMethodCallHandler((call) async {
      if (call.method == 'changed') check();
    });
  }

  static Future<bool> _no() async => false;

  final VoidCallback onSent;

  /// Tailscale came up or went down: what could not be reached may be reached now.
  final VoidCallback? onLine;

  /// Whether the server answers as things are, at its home address or from outside.
  final Future<bool> Function() reaches;

  /// Whether nothing but Tailscale leads to the server away from home.
  final Future<bool> Function() needed;

  final DateTime Function() _clock;
  bool _signedIn = false;
  DateTime? _sentAt;
  Timer? _retry;

  /// The least time between two sends: networks that take turns must not bring Tailscale's consent again
  /// and again.
  static const gap = Duration(seconds: 30);

  /// Until it is asked once more: Wi-Fi that is only just coming up does not carry anything yet.
  static const again = Duration(milliseconds: 500);

  /// How long a server at home, and one on the internet, may take to answer. At home it takes a few milliseconds.
  static const nearby = Duration(seconds: 1), faraway = Duration(seconds: 3);
  bool _up = false, _worked = false; // it is up now; it was, since it was last asked for
  bool _disposed = false;
  int? _attempted, _answered, _asking; // networks: where it was sent, where the server answers, where it is being asked
  int _revision = 0;

  void signedIn(bool value) {
    if (_disposed || _signedIn == value) return;
    _signedIn = value;
    if (!value) _attempted = null;
    check();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed) _answered = null;
    // Left, and not only covered by the panel of quick settings, where one may just have turned it off. The next time the app is
    // opened it may ask again: a phone keeps its mobile network for days, and once for each network was once for all of them.
    if (state == AppLifecycleState.paused && _worked) {
      _worked = false;
      _attempted = null;
    }
    check();
  }

  void dispose() {
    if (_disposed) return;
    _retry?.cancel();
    WidgetsBinding.instance.removeObserver(this);
    _changes.removeListener(check);
    _channel.setMethodCallHandler(null);
    signedIn(false);
    _disposed = true;
  }

  bool get _active => _signedIn && WidgetsBinding.instance.lifecycleState == AppLifecycleState.resumed;

  // Asked twice, as Wi-Fi that is only just coming up does not carry anything yet, and not longer than [limit].
  Future<bool> _asked(Future<bool> Function() ask, Duration limit) {
    var over = false;
    Future<bool> twice() async {
      if (await ask()) return true;
      await Future<void>.delayed(again);
      return !over && _active && await ask();
    }

    return twice().timeout(limit, onTimeout: () {
      over = true;
      return false;
    });
  }

  Future<void> check() async {
    final revision = ++_revision;
    if (!_active) {
      await _call<void>('stop');
      return;
    }
    final prefs = await SharedPreferences.getInstance();
    if (revision != _revision) return;
    for (final key in _earlier) {
      if (prefs.containsKey(key)) prefs.remove(key);
    }
    if (!(prefs.getBool(_enabled) ?? false)) {
      _attempted = _answered = null; // turned on again, it tries again
      await _call<void>('stop');
      return;
    }
    await _call<void>('watch');
    if (revision != _revision) return;
    final network = await _call<Map>('network');
    if (revision != _revision || network == null) return;
    final id = network['id'];
    if (id is! int) return;
    if (network['vpn'] == true) {
      _worked = true;
      _sentAt = null; // it came: the wait between two sends is for one that does not
      if (!_up) {
        _up = true;
        onLine?.call();
      }
      return;
    }
    if (network['vpn'] != false) return;
    if (_up) {
      _up = false;
      onLine?.call();
    }
    if (id == _attempted || id == _answered || id == _asking) return;
    // A mobile network may keep its handle while home Wi-Fi takes over.
    _attempted = null;
    final available = await _call<bool>('available');
    if (revision != _revision) return;
    if (available == false) {
      prefs.setBool(_enabled, false);
      await _call<void>('stop');
      return;
    }
    _asking = id;
    final only = await needed(), mobile = network['mobile'] == true && network['wifi'] != true;
    final answered = !(only && mobile) && await _asked(reaches, only ? nearby : faraway);
    if (_asking == id) _asking = null;
    if (!_active || !(prefs.getBool(_enabled) ?? false)) return;
    final now = await _call<Map>('network');
    if (now == null || now['id'] != id || now['vpn'] != false || !_active) return; // another network by now, which has its own turn
    if (answered) {
      _answered = id;
      return;
    }
    final since = _sentAt == null ? null : _clock().difference(_sentAt!);
    if (since != null && since < gap) {
      _retry?.cancel();
      _retry = Timer(gap - since, check);
      return;
    }
    // Keep the handle across consent dialogs, VPN changes and repeated callbacks.
    _attempted = id;
    final sent = await _call<bool>('connect', now) == true;
    if (!sent) {
      if (_attempted == id) _attempted = null; // nothing went out: the next event may try again
      return;
    }
    _sentAt = _clock();
    if (_active) onSent();
  }
}

class TailnetSettings extends StatefulWidget {
  const TailnetSettings({super.key});
  @override
  State<TailnetSettings> createState() => _TailnetSettingsState();
}

class _TailnetSettingsState extends State<TailnetSettings> with WidgetsBindingObserver {
  SharedPreferences? prefs;
  bool available = false;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    _load();
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed) _load();
  }

  Future<void> _load() async {
    final p = await SharedPreferences.getInstance();
    final found = await _call<bool>('available');
    if (!mounted) return;
    if (found == false && p.getBool(_enabled) == true) _toggle(p, false);
    setState(() {
      prefs = p;
      available = found == true;
    });
  }

  void _changed() {
    if (mounted) setState(() {});
    _changes.value++;
  }

  void _toggle(SharedPreferences p, bool value) {
    p.setBool(_enabled, value);
    _changed();
  }

  @override
  Widget build(BuildContext context) {
    final p = prefs;
    if (p == null) return const SizedBox.shrink();
    final enabled = available && (p.getBool(_enabled) ?? false);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        const Divider(),
        SwitchListTile(
          contentPadding: EdgeInsets.zero,
          title: Text(t('Turn on Tailscale when needed')),
          subtitle: Text(
            available
                ? t('Connects when you open KeptBox away from home. You turn it off yourself.')
                : t('Install or update Tailscale first.'),
          ),
          value: enabled,
          onChanged: available ? (value) => _toggle(p, value) : null,
        ),
      ],
    );
  }
}
