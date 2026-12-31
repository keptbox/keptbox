import 'dart:convert';

import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'api.dart';
import 'connection.dart';
import 'proven_line.dart';
import 'i18n.dart';

/// The server address and token, in the phone's keystore. Never the password.
class Session {
  Session([FlutterSecureStorage? storage]) : _storage = storage ?? const FlutterSecureStorage();
  final FlutterSecureStorage _storage;

  Future<Api?> restore() async {
    final server = await _storage.read(key: 'server');
    final token = await _storage.read(key: 'token');
    return server == null || token == null ? null : Api(server, token: token);
  }

  Future<void> save(Api api) async {
    await _storage.write(key: 'server', value: api.base);
    await _storage.write(key: 'token', value: api.token);
  }

  Future<void> clear() async {
    await _storage.delete(key: 'token');
  }
}

/// Where the server is, for Android's side, which asks whether it answers before it wakes the app. None: not known.
Future<List<String>> serverAddresses([FlutterSecureStorage? storage]) async {
  try {
    return await Connection.addresses(() => (storage ?? const FlutterSecureStorage()).read(key: 'server'));
  } on Exception {
    return const [];
  }
}

const _meKey = 'me-remembered';

/// Whose the things on this phone are, also after the token has ended (useAccount).
const accountRootKey = 'account-root';

Future<void> rememberMe(Me me) async {
  final p = await SharedPreferences.getInstance();
  await p.setString(_meKey, jsonEncode(me));
  if (me.rootId.isNotEmpty) await p.setString(accountRootKey, me.rootId);
}

Future<void> forgetMe() async => (await SharedPreferences.getInstance()).remove(_meKey);

Future<Me?> rememberedMe() async {
  final saved = (await SharedPreferences.getInstance()).getString(_meKey);
  if (saved == null) return null;
  try {
    return Me.fromJson(jsonDecode(saved));
  } on Object {
    return null; // written by something older: the same as nothing
  }
}

/// Whether the server says of this sign-in that it is another account's than the one remembered. It never should: a sign-in belongs to
/// one account, and its name cannot be changed.
Future<bool> answersForAnother(Me found) async {
  final known = await rememberedMe();
  return known != null && (known.rootId != found.rootId || known.username != found.username);
}

/// How the app opens with what was saved.
class Opening {
  Opening({this.api, this.me, this.connection, this.problem});
  final Api? api;
  final Me? me;
  final Connection? connection;
  final String? problem; // signed in, and nothing can be shown: the disk of the server is away
}

/// A server out of reach says nothing about the sign-in: only the server itself can end that. And it
/// is no reason to keep anyone out of the app, whose kept files and last lists are on the phone. Only
/// the very first time, with nothing remembered, is there nothing to open into.
///
/// [onKnown] gets what is remembered at once, before the server is asked: the app is on screen then, not a ring that turns.
/// [still]: whether nobody signed in or out since. A late answer is about somebody who may be gone: nothing is written down of
/// it then, nor forgotten.
Future<Opening> openSession(Session session, {void Function(bool)? onSession, void Function(Opening)? onKnown, bool Function()? still}) async {
  bool over() => !(still?.call() ?? true);
  final saved = await session.restore();
  onSession?.call(saved != null);
  if (saved == null) return Opening();
  final way = await Connection.saved(saved);
  if (await rememberedMe() case final known?) onKnown?.call(Opening(api: saved, me: known, connection: way));
  await way.apply();
  try {
    // Out of reach it says no more than why: not worth the minutes a dead line can take.
    final found = way.unreachable ? await saved.me().timeout(const Duration(seconds: 2)) : await saved.me();
    final another = await answersForAnother(found);
    if (over()) return Opening();
    if (another) {
      // Not whose phone this is. What is here (what was sent, what is still to go) stays that person's, and nothing of it goes to
      // the other: who it is to be from here on is said at the sign-in, which clears it for someone else ([useAccount]).
      if (_anyone(saved, way)) return await _away(saved, way, null);
      await session.clear();
      onSession?.call(false);
      await forgetMe();
      return Opening();
    }
    await rememberMe(found);
    await way.learnProofKey();
    return Opening(api: saved, me: found, connection: way);
  } on ApiError catch (e) {
    if (over()) return Opening();
    // Only KeptBox's own 401 ends it: one from a proxy or another program at the address is no answer
    // from the server (the owner, 2026-12-12).
    // And only from an address that is surely the server: at a home address with no proof anything may answer
    // so, and the sign-in shown next would hand it the password.
    if (e.status == 401 && e.code == 'unauthenticated' && !_anyone(saved, way)) {
      await session.clear();
      onSession?.call(false);
      await forgetMe();
      return Opening();
    }
    return _away(saved, way, e.status == 503 ? e.message : null);
  } on Exception {
    // A network too slow to answer, a Wi-Fi's sign-in page where the server should be: out of reach, as
    // any. Before, this left the app at its sign-in, which looked like being signed out.
    return _away(saved, way, null);
  }
}

/// Whether anyone may have answered: at an address of a home network or of Tailscale, with nothing learned yet that proves the server.
bool _anyone(Api saved, Connection way) => way.proofKey == null && (saved.atHome || needsProof(saved.base));

/// Out of reach: what is remembered opens, offline; a disk away ([diskAway], the server's words) or nothing
/// remembered says so.
Future<Opening> _away(Api saved, Connection way, String? diskAway) async {
  final known = diskAway != null ? null : await rememberedMe();
  if (known != null) {
    way.markUnreachable();
    return Opening(api: saved, me: known, connection: way);
  }
  return Opening(problem: diskAway ?? t('Your server cannot be reached, at home or from outside.'));
}
