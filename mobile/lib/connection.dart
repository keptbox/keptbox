import 'dart:async';
import 'dart:convert';
import 'dart:math';

import 'package:connectivity_plus/connectivity_plus.dart';
import 'package:cryptography/cryptography.dart';
import 'package:flutter/foundation.dart';
import 'package:http/http.dart' as http;
import 'package:shared_preferences/shared_preferences.dart';

import 'api.dart';

const _homeKey = 'connection-home', _remoteKey = 'connection-remote', _proofKey = 'connection-proof-key', _orderKey = 'connection-order';

/// Which address goes first when both answer. [auto]: home on Wi-Fi, and on mobile data the home
/// address is not even tried, since it cannot be there.
enum Order { auto, home, remote }

/// Whether an address can only be inside a home network: private IPv4 ranges, names that exist only
/// on a LAN, and local IPv6. A Tailscale address (100.64/10, *.ts.net) works from anywhere, so it is not.
bool isHomeAddress(String address) {
  final host = (Uri.tryParse(Api.normalize(address))?.host ?? '').toLowerCase();
  if (host.isEmpty) return false;
  if (host == 'localhost' || host.endsWith('.local') || host.endsWith('.lan') || host.endsWith('.home.arpa')) return true;
  if (host.contains(':')) return host == '::1' || host.startsWith('fc') || host.startsWith('fd') || host.startsWith('fe80');
  final parts = host.split('.').map(int.tryParse).toList();
  if (parts.length != 4 || parts.contains(null)) return !host.contains('.'); // "nas" is a name only a LAN knows
  final a = parts[0]!, b = parts[1]!;
  return a == 10 || a == 127 || (a == 192 && b == 168) || (a == 172 && b >= 16 && b <= 31) || (a == 169 && b == 254);
}

/// An address inside Tailscale's network: 100.64/10, its IPv6 range, and the names it gives.
bool isTailscaleAddress(String address) {
  final host = (Uri.tryParse(Api.normalize(address))?.host ?? '').toLowerCase();
  if (host.endsWith('.ts.net') || host.startsWith('fd7a:115c:a1e0:')) return true;
  final parts = host.split('.').map(int.tryParse).toList();
  return parts.length == 4 && !parts.contains(null) && parts[0] == 100 && parts[1]! >= 64 && parts[1]! <= 127;
}

/// Wi-Fi or a cable. If the phone cannot say, it is taken as yes: trying home costs at most a moment.
Future<bool> _onLocalNetwork() async {
  try {
    final kinds = await Connectivity().checkConnectivity();
    return kinds.contains(ConnectivityResult.wifi) || kinds.contains(ConnectivityResult.ethernet) || !kinds.contains(ConnectivityResult.mobile);
  } catch (_) {
    return true; // no plugin (a test, a background isolate before it is ready): assume Wi-Fi
  }
}

/// The same server, reached two ways: over the home network, which is fast, or from anywhere.
/// Home goes first, but only an address that proves it is this server gets the session: a plain
/// address like 192.168.1.5 exists on every network, and the token must not go to whatever answers
/// there on someone else's Wi-Fi (ADR 0026).
class Connection extends ChangeNotifier {
  Connection(this.api, {required this.remote, this.home, this.proofKey, this.order = Order.auto, http.Client? client, Future<bool> Function()? onLocalNetwork})
      : _http = client ?? http.Client(),
        _onLocal = onLocalNetwork ?? _onLocalNetwork;

  final Api api;
  final http.Client _http;
  final Future<bool> Function() _onLocal;

  /// Which one goes first, kept across restarts. A tap ([chosen]) overrides it until the app reopens.
  Order order;
  String remote;
  String? home;

  /// What proves the home address: learned over the signed-in connection.
  String? proofKey;

  /// A tap on the address: it holds until the app is next opened, or comes back after a while. Null is home first.
  bool? chosen;

  /// Home was chosen but did not answer, so the other one is in use.
  bool homeDown = false;

  static const _usual = Duration(milliseconds: 1500);
  Duration _answerWithin = _usual;

  /// Neither address answers. Whoever looks at the app should be told.
  bool unreachable = false;

  bool atHome = false;

  /// Nothing was heard of the server yet, or Tailscale is on its way up: too soon to call it offline.
  bool connecting = false;
  Timer? _expected;

  /// A tunnel was asked for and takes a moment: until it is up, or [most], this is connecting and not offline.
  void expect([Duration most = const Duration(seconds: 12)]) {
    if (!unreachable) return;
    _expected?.cancel();
    _expected = Timer(most, () {
      _expected = null;
      connecting = false;
      notifyListeners();
    });
    connecting = true;
    notifyListeners();
  }

  /// What was saved, with nothing asked yet: the app opens with it at once. Until [apply] has heard from the server
  /// nothing goes anywhere, as nobody knows yet who is at the address.
  static Future<Connection> saved(Api api) async {
    final c = await _saved(api);
    c.unreachable = c.connecting = true;
    api.stranger = true;
    return c;
  }

  /// [patient]: nobody waits for it, as in a backup in the background. A line that is busy, or comes back just
  /// now, is asked a few times before it counts as away.
  static Future<Connection> load(Api api, {bool patient = false, Future<void> Function(Duration) wait = Future.delayed}) async {
    final c = await _saved(api);
    await c.apply();
    for (final seconds in patient ? const [2, 5, 10] : const <int>[]) {
      if (!c.unreachable) break;
      await wait(Duration(seconds: seconds));
      c._answerWithin = const Duration(seconds: 6);
      await c.apply();
    }
    return c;
  }

  static Future<Connection> _saved(Api api) async {
    final p = await SharedPreferences.getInstance();
    var remote = p.getString(_remoteKey) ?? api.base, home = p.getString(_homeKey);
    // Signed in at a home address: that is the home one. Until the server says its public address,
    // the same one stands in as remote, so nothing changes for whoever never leaves the house.
    if (home == null && isHomeAddress(remote)) home = remote;
    final order = Order.values.asNameMap()[p.getString(_orderKey)] ?? Order.auto;
    return Connection(api, remote: remote, home: home, proofKey: p.getString(_proofKey), order: order);
  }

  /// Whether nothing on the internet leads to the server: away from home only a tunnel does. Asks no one.
  static Future<bool> onlyThroughTailscale(Api api) async {
    final remote = (await SharedPreferences.getInstance()).getString(_remoteKey) ?? api.base;
    return isHomeAddress(remote) || isTailscaleAddress(remote);
  }

  /// Someone signs in, at an address they typed: what proves the server is learned again.
  static Future<void> forgetProof() async => (await SharedPreferences.getInstance()).remove(_proofKey);

  Future<void> _save() async {
    final p = await SharedPreferences.getInstance();
    await p.setString(_remoteKey, remote);
    await (home == null ? p.remove(_homeKey) : p.setString(_homeKey, home!));
    await (proofKey == null ? p.remove(_proofKey) : p.setString(_proofKey, proofKey!));
    await p.setString(_orderKey, order.name);
  }

  /// Gets the key once, over the connection that is signed in. An older server has none, and then
  /// the person can still go home by hand.
  ///
  /// The server's public address comes with it: if the only address known is a home one, it becomes
  /// the remote one. Asked again while that is so, since the owner may set it up later.
  Future<void> learnProofKey() async {
    final remoteIsHome = isHomeAddress(remote);
    if (proofKey != null && !remoteIsHome) return;
    final (String, String) got;
    try {
      got = await api.homeProofKey();
    } on ApiError {
      return;
    }
    proofKey = got.$1;
    final public = got.$2;
    if (remoteIsHome && public.isNotEmpty && !isHomeAddress(public)) {
      home ??= remote;
      remote = Api.normalize(public);
    }
    await _save();
    await apply();
  }

  /// Sends no token: only asks whether something answers.
  Future<bool> reaches(String address) async {
    try {
      final res = await _http.get(Uri.parse('${Api.normalize(address)}/api/v1/health')).timeout(_answerWithin);
      // 503 is a server that answers and says its disk is away: reached all the same. A Wi-Fi with a sign-in page
      // answers anything with that page, often as a 200: the words have to be the server's own.
      if (res.statusCode != 200 && res.statusCode != 503) return false;
      final said = jsonDecode(res.body);
      return said is Map && said['status'] is String;
    } on Exception {
      return false;
    }
  }

  /// Whether the address is this server. Nothing secret goes out, and an old answer is no use: the
  /// question is new every time.
  Future<bool> proves(String address) async {
    final key = proofKey;
    if (key == null) return false;
    final random = Random.secure();
    final nonce = base64Url.encode(List.generate(24, (_) => random.nextInt(256))).replaceAll('=', '');
    try {
      final res = await _http.get(Uri.parse('${Api.normalize(address)}/api/v1/server/proof?nonce=$nonce')).timeout(_answerWithin);
      if (res.statusCode != 200) return false;
      return jsonDecode(res.body)['proof'] == await proofOf(key, nonce);
    } on Exception {
      return false;
    }
  }

  /// What answers at a home address may be another network's: with a key known, it has to prove itself,
  /// whoever chose it and whether or not it is the only address. Without one, as before the first sign-in has
  /// learned it, it can only be asked whether it answers.
  Future<bool> _home(String address, {required bool trusted}) => proofKey == null && trusted ? reaches(address) : proves(address);

  /// The app is on screen again after [away]. The person chose an address for where they were then.
  Future<void> cameBack(Duration away) {
    if (away > const Duration(minutes: 1)) chosen = null;
    return apply();
  }

  /// Home first, the other one if that does not answer, whichever way round. Both are asked at once,
  /// so that nobody away from home waits for it to time out. Call it when the app comes back: the
  /// phone may have left the house, or come home.
  Future<void> apply() async {
    final asked = ++_asked;
    final h = home;
    final local = await _onLocal();
    final preferHome = chosen ?? (order == Order.home || (order == Order.auto && local));
    // On mobile data a home address cannot answer, and asking only makes everyone wait for the timeout.
    // Unless it is the only one there is: a VPN may reach it.
    final askHome = h != null && (local || preferHome || h == remote);
    final onlyHome = proofKey != null && isHomeAddress(remote);
    if (unreachable && !connecting && !_newLine) _answerWithin = const Duration(seconds: 6); // a server that is slow to wake is not away
    final answers = await Future.wait([
      !askHome ? Future.value(false) : _home(h, trusted: chosen == true || h == remote),
      h == remote ? Future.value(false) : (onlyHome ? proves(remote) : reaches(remote)),
    ]);
    _answerWithin = _usual; // not what it was before: two may run at once
    // One that began before a tunnel was up can end after the one that got through: its no is old.
    if (asked < _heard) return;
    _heard = asked;
    final homeOk = answers[0], remoteOk = answers[1];
    atHome = preferHome ? homeOk : homeOk && !remoteOk;
    homeDown = chosen == true && !homeOk;
    unreachable = !homeOk && !remoteOk;
    if (!unreachable) {
      _expected?.cancel();
      _expected = null;
    }
    if (_expected == null) connecting = false;
    api.base = atHome ? Api.normalize(h!) : Api.normalize(remote);
    // Nothing goes to an address that may be anyone's, not even the question whether the sign-in holds.
    api.stranger = unreachable && onlyHome;
    api.atHome = atHome || (h == remote && isHomeAddress(remote)); // signed in at home, the only address
    notifyListeners();
  }

  /// Whether the server answers now: asked, and if not once more with more time.
  Future<bool> answers() async {
    await apply();
    if (unreachable) await apply();
    return !unreachable;
  }

  bool _newLine = false;
  int _asked = 0, _heard = 0;

  /// A tunnel came up or went down: it is asked again at once, and a few times, since what is only just up may not
  /// carry anything yet. Without this the app stayed offline until its next try, up to 15 seconds.
  Future<void> newLine({Future<void> Function(Duration) wait = Future.delayed}) async {
    if (_newLine) return;
    _newLine = true;
    try {
      for (var i = 0; i < 8; i++) {
        if (i > 0) await wait(const Duration(seconds: 1));
        await apply();
        if (!unreachable) return;
      }
    } finally {
      _newLine = false;
    }
  }

  /// The address answers, but the server behind it did not: it is the same to whoever uses the app.
  void markUnreachable() {
    unreachable = true;
    notifyListeners();
  }

  Future<void> choose({required bool home}) async {
    chosen = home;
    await apply();
  }

  Future<void> setOrder(Order o) async {
    order = o;
    chosen = null;
    await _save();
    await apply();
  }

  /// A home address typed where the remote one goes is moved to its place, if that is free.
  Future<void> setAddresses({String? remote, String? home}) async {
    if (remote != null && remote.trim().isNotEmpty && isHomeAddress(remote) && (home == null || home.trim().isEmpty)) {
      home = remote;
      remote = null;
    }
    if (remote != null && remote.trim().isNotEmpty) this.remote = Api.normalize(remote);
    if (home != null) this.home = home.trim().isEmpty ? null : Api.normalize(home);
    if (this.home == null) chosen = null;
    await _save();
    await apply();
  }
}

/// The signature an address must give: see ADR 0026 and the server's identity.go.
Future<String> proofOf(String hexKey, String nonce) async {
  final key = [for (var i = 0; i + 1 < hexKey.length; i += 2) int.parse(hexKey.substring(i, i + 2), radix: 16)];
  final mac = await Hmac.sha256().calculateMac(utf8.encode('keptbox-home:$nonce'), secretKey: SecretKey(key));
  return mac.bytes.map((b) => b.toRadixString(16).padLeft(2, '0')).join();
}
