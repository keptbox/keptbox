import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math';

import 'package:connectivity_plus/connectivity_plus.dart';
import 'package:cryptography/cryptography.dart';
import 'package:flutter/foundation.dart';
import 'package:http/http.dart' as http;
import 'package:http/io_client.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'api.dart';
import 'proven_line.dart';

const _homeKey = 'connection-home', _remoteKey = 'connection-remote', _proofKey = 'connection-proof-key', _orderKey = 'connection-order';

/// Which address goes first when both answer. [auto]: home on Wi-Fi, and on mobile data the home
/// address is not even tried, since it cannot be there.
enum Order { auto, home, remote }

/// The host of an address. An IPv4 one written as IPv6, ::ffff:192.168.1.5, is the same address.
String _hostOf(String address) {
  final host = (Uri.tryParse(Api.normalize(address))?.host ?? '').toLowerCase();
  final ip = host.contains(':') ? InternetAddress.tryParse(host)?.rawAddress : null;
  final mapped = ip != null && ip.length == 16 && ip.take(10).every((b) => b == 0) && ip[10] == 0xff && ip[11] == 0xff;
  return mapped ? ip.skip(12).join('.') : host;
}

/// Whether an address can only be inside a home network: private IPv4 ranges, names that exist only
/// on a LAN, and local IPv6. A Tailscale address (100.64/10, *.ts.net) works from anywhere, so it is not.
bool isHomeAddress(String address) {
  final host = _hostOf(address);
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
  final host = _hostOf(address);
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
  Connection(this.api, {required this.remote, this.home, String? proofKey, this.order = Order.auto, http.Client? client, Future<bool> Function()? onLocalNetwork})
      : _http = client ?? IOClient(HttpClient()..connectionTimeout = _patient),
        _onLocal = onLocalNetwork ?? _onLocalNetwork {
    this.proofKey = proofKey;
  }

  final Api api;
  final http.Client _http;
  final Future<bool> Function() _onLocal;

  /// Which one goes first, kept across restarts. A tap ([chosen]) overrides it until the app reopens.
  Order order;
  String remote;
  String? home;

  /// What proves that an address anyone can have is the server's: learned over the signed-in connection.
  String? get proofKey => api.proofKey;
  set proofKey(String? key) => lineProof = api.proofKey = key;

  /// A tap on the address: it holds until the app is next opened, or comes back after a while. Null is home first.
  bool? chosen;

  /// Home was chosen but did not answer, so the other one is in use.
  bool homeDown = false;

  /// How long an address may take to answer; and how long when there is nothing better to do than wait: a tunnel only just up, a
  /// server slow to wake.
  static const _usual = Duration(milliseconds: 1500), _patient = Duration(seconds: 6);

  /// Neither address answers. Whoever looks at the app should be told.
  bool unreachable = false;

  bool atHome = false;

  /// One more each time the server is reached another way than before, or again. What is on screen was asked the old way.
  int ways = 0;

  /// Nothing was heard of the server yet, or Tailscale is on its way up: too soon to call it offline.
  bool connecting = false;
  Timer? _expected;

  /// A tunnel was asked for and takes a moment: until it is up, or [most], this is connecting and not offline. That the server is
  /// away may be known only a moment later.
  void expect([Duration most = const Duration(seconds: 12)]) {
    _expected?.cancel();
    _expected = Timer(most, () {
      _expected = null;
      if (!connecting) return;
      connecting = false;
      notifyListeners();
    });
    if (!unreachable) return;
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
      await c.apply(within: _patient);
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

  /// The addresses it is asked at, home first. [signedIn] is where the sign-in went, for before any was saved.
  static Future<List<String>> addresses(Future<String?> Function() signedIn) async {
    final p = await SharedPreferences.getInstance();
    final remote = p.getString(_remoteKey) ?? await signedIn(), home = p.getString(_homeKey);
    return {if (home != null) Api.normalize(home), if (remote != null) Api.normalize(remote)}.toList();
  }

  /// Whether nothing on the internet leads to the server: away from home only a tunnel does. Asks no one.
  static Future<bool> onlyThroughTailscale(Api api) async {
    final remote = (await SharedPreferences.getInstance()).getString(_remoteKey) ?? api.base;
    return isHomeAddress(remote) || isTailscaleAddress(remote);
  }

  /// Someone signs in, at an address they typed: what proves the server is learned again.
  static Future<void> forgetProof() async {
    lineProof = null;
    await (await SharedPreferences.getInstance()).remove(_proofKey);
  }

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

  // The answer, or null: none within the time. The question is let go then, or it would hold a connection open for minutes.
  Future<http.Response?> _get(String address, String path, Duration within) async {
    final over = Completer<void>();
    try {
      final asked = _http.send(http.AbortableRequest('GET', Uri.parse('${Api.normalize(address)}/api/v1$path'), abortTrigger: over.future)).then(http.Response.fromStream);
      return await asked.timeout(within, onTimeout: () {
        asked.ignore();
        over.complete();
        throw TimeoutException(null);
      });
    } on Exception {
      return null;
    }
  }

  /// Sends no token: only asks whether something answers.
  Future<bool> reaches(String address, {Duration within = _usual}) async {
    final res = await _get(address, '/health', within);
    // 503 is a server that answers and says its disk is away: reached all the same. A Wi-Fi with a sign-in page
    // answers anything with that page, often as a 200: the words have to be the server's own.
    if (res == null || res.statusCode != 200 && res.statusCode != 503) return false;
    try {
      final said = jsonDecode(res.body);
      return said is Map && said['status'] is String;
    } on FormatException {
      return false;
    }
  }

  /// Whether the address is this server. Nothing secret goes out, and an old answer is no use: the
  /// question is new every time.
  Future<bool> proves(String address, {Duration within = _usual}) async {
    final key = proofKey;
    if (key == null) return false;
    final random = Random.secure();
    final nonce = base64Url.encode(List.generate(24, (_) => random.nextInt(256))).replaceAll('=', '');
    final res = await _get(address, '/server/proof?nonce=$nonce', within);
    if (res == null || res.statusCode != 200) return false;
    try {
      final said = jsonDecode(res.body);
      return said is Map && said['proof'] == await proofOf(key, nonce);
    } on FormatException {
      return false;
    }
  }

  /// What answers at a home address may be another network's: with a key known, it has to prove itself,
  /// whoever chose it and whether or not it is the only address. Without one, as before the first sign-in has
  /// learned it, it can only be asked whether it answers.
  Future<bool> _home(String address, Duration within, {required bool trusted}) =>
      proofKey == null && trusted || address.startsWith('https://') ? reaches(address, within: within) : proves(address, within: within);

  /// What the two addresses say. A yes of the one that goes first is enough, and the other's silence holds nothing up. A yes of the
  /// other one leaves the first [_usual] from the beginning. Waited for both, each time the app was opened at home took as long as
  /// the silence of the address outside, longer than Tailscale is waited with, and that was turned on at home for nothing.
  static Future<(bool, bool)> _first(Future<bool> preferred, Future<bool> other) {
    final said = Completer<(bool, bool)>();
    bool? first, second;
    var late = false;
    void look() {
      if (said.isCompleted) return;
      if (first ?? false) return said.complete((true, second ?? false));
      if (second != null && (first != null || second! && late)) said.complete((first ?? false, second!));
    }

    final grace = Timer(_usual, () {
      late = true;
      look();
    });
    preferred.then((ok) {
      first = ok;
      look();
    });
    other.then((ok) {
      second = ok;
      look();
    });
    return said.future.whenComplete(grace.cancel);
  }

  /// The app is on screen again after [away]. The person chose an address for where they were then.
  Future<void> cameBack(Duration away) {
    if (away > const Duration(minutes: 1)) chosen = null;
    return apply();
  }

  /// Home first, the other one if that does not answer, whichever way round. Both are asked at once,
  /// so that nobody away from home waits for it to time out. Call it when the app comes back: the
  /// phone may have left the house, or come home.
  ///
  /// [within] is how long an address may take. Several may run at once: a yes always counts, also one that comes late.
  Future<void> apply({Duration? within}) async {
    final asked = ++_asked;
    final h = home, r = remote, k = proofKey;
    unawaited(tellPlayers([Api.normalize(r), if (h != null) Api.normalize(h)]));
    final local = await _onLocal();
    final preferHome = chosen ?? (order == Order.home || (order == Order.auto && local));
    // On mobile data a home address cannot answer, and asking only makes everyone wait for the timeout.
    // Unless it is the only one there is: a VPN may reach it.
    final askHome = h != null && (local || preferHome || h == remote);
    final mustProve = proofKey != null && needsProof(remote); // Tailscale's too: with it off, they are anyone's
    final most = within ?? (unreachable && !connecting ? _patient : _usual); // a server that is slow to wake is not away
    final homeSays = !askHome ? Future.value(false) : _home(h, most, trusted: chosen == true || h == remote);
    final remoteSays = h == remote ? Future.value(false) : (mustProve ? proves(remote, within: most) : reaches(remote, within: most));
    final (first, second) = await (preferHome ? _first(homeSays, remoteSays) : _first(remoteSays, homeSays));
    final homeOk = preferHome ? first : second, remoteOk = preferHome ? second : first, ok = homeOk || remoteOk;
    // Another address was typed meanwhile: these answers say nothing of it, and its own question follows. The sign-in must not go there on them.
    if (r != remote || h != home || k != proofKey) return;
    // A no is old once a yes was heard since it was asked: the question went out before the tunnel was up. A yes is news, unless a
    // later question had its yes already.
    if (ok ? asked < _yes && !unreachable : asked <= _yesUpTo) return;
    if (ok) {
      _yes = asked;
      _yesUpTo = _asked;
    }
    final wasAway = unreachable, before = api.base;
    if (ok && !_heardYet.isCompleted) _heardYet.complete();
    atHome = preferHome ? homeOk : homeOk && !remoteOk;
    homeDown = chosen == true && !homeOk;
    unreachable = !ok;
    if (ok) {
      _expected?.cancel();
      _expected = null;
    }
    connecting = !ok && _expected != null;
    api.base = atHome ? Api.normalize(h!) : Api.normalize(remote);
    // Nothing goes to an address that may be anyone's, not even the question whether the sign-in holds.
    api.stranger = unreachable && mustProve;
    api.atHome = atHome || (h == remote && isHomeAddress(remote)); // signed in at home, the only address
    if (ok && (wasAway || _tunnel || api.base != before)) {
      _tunnel = false;
      ways++;
      api.newWay();
    } else if (!ok && !wasAway && api.stranger) {
      api.newWay(); // nothing on its way will be answered: the pages hear it now, and show what is on the phone
    }
    notifyListeners();
  }

  /// Whether the server answers now: asked, and if not once more with more time.
  Future<bool> answers() async {
    await apply();
    if (unreachable) await apply();
    return !unreachable;
  }

  bool _newLine = false, _tunnel = false;
  int _asked = 0, _yes = 0, _yesUpTo = 0, _tries = 0;
  Completer<void> _heardYet = Completer();

  /// A tunnel came up or went down, or the phone is on another network: it is asked again at once, and a few times, since what is
  /// only just up may not carry anything yet. Without this the app stayed offline until its next try. One question does not wait
  /// for the one before: a second later the next goes out, and the first yes of any of them counts. Another word of this kind
  /// meanwhile begins the count anew.
  Future<void> newLine({Future<void> Function(Duration) wait = Future.delayed}) async {
    _tunnel = true;
    _tries = 0;
    if (_newLine) return;
    _newLine = true;
    final heard = _heardYet = Completer(), asked = <Future<void>>[];
    try {
      for (; _tries < 8; _tries++) {
        final ask = apply(within: _patient), moment = Completer<void>(), second = Timer(const Duration(seconds: 1), moment.complete);
        asked.add(ask);
        await Future.any([ask, moment.future, heard.future]);
        second.cancel();
        if (!heard.isCompleted && !moment.isCompleted && _tries < 7) await Future.any([wait(const Duration(seconds: 1)), heard.future]);
        if (heard.isCompleted) return;
      }
      await Future.any([Future.wait(asked), heard.future]);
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
