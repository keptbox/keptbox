import 'dart:convert';
import 'dart:math';

import 'package:cryptography/cryptography.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';

import 'api.dart';

const _pendingKey = 'app-login-pending';

// Kept as the sign-in itself is: a backup of an iPhone has the preferences in it, and there any app may take our address.
const _kept = FlutterSecureStorage();

String _randomText(int bytes) {
  final r = Random.secure();
  return base64Url.encode(List.generate(bytes, (_) => r.nextInt(256))).replaceAll('=', '');
}

/// The address of the server's sign-in page, for a sign-in that is kept to be finished later.
/// It survives the app being closed while the browser is open. The secret never leaves the phone.
Future<String> startAppLogin(String server) async {
  final base = Api.normalize(server), verifier = _randomText(48), state = _randomText(24);
  final hash = await Sha256().hash(utf8.encode(verifier));
  final challenge = base64Url.encode(hash.bytes).replaceAll('=', '');
  await _kept.write(key: _pendingKey, value: jsonEncode({'server': base, 'verifier': verifier, 'state': state}));
  return '$base/app-login?challenge=$challenge&state=$state';
}

/// Finishes it with the link that came back. Null if the link is not for the sign-in started
/// here: another app can send this link too, and then nothing happens.
Future<(Api, Me)?> finishAppLogin(String link, {Api Function(String server)? makeApi}) async {
  final saved = await _kept.read(key: _pendingKey);
  if (saved == null) return null;
  final uri = Uri.tryParse(link), pending = jsonDecode(saved);
  final code = uri?.queryParameters['code'];
  if (code == null || uri?.scheme != 'keptbox' || uri?.queryParameters['state'] != pending['state']) return null;
  await _kept.delete(key: _pendingKey);
  final api = (makeApi ?? Api.new)(pending['server']);
  return (api, await api.appToken(code, pending['verifier']));
}
