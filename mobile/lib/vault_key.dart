import 'dart:convert';

import 'package:cryptography/cryptography.dart';
import 'package:flutter/services.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'folder_backup.dart' show dropperKey;
import 'i18n.dart';
import 'phone_question.dart';
import 'phone_words.dart';
import 'share_in.dart' show platform;
import 'vault.dart' show Dropper;

/// What this phone drops into a locked vault with, in the phone's keystore like the session: its
/// signing key, and the drop box as worked out while the vault was open here (docs/adr/0029).
class DropperStore {
  DropperStore(this.rootId, [FlutterSecureStorage? storage]) : _storage = storage ?? const FlutterSecureStorage();
  final String rootId;
  final FlutterSecureStorage _storage;

  Future<Dropper?> load() async {
    try {
      final saved = await _storage.read(key: dropperKey(rootId));
      return saved == null ? null : Dropper.fromJson(jsonDecode(saved));
    } on PlatformException {
      return null; // the keystore lost it: the vault can be asked again while it is open
    } on FormatException {
      return null;
    }
  }

  Future<void> save(Dropper d) => _storage.write(key: dropperKey(rootId), value: jsonEncode(d));
  Future<void> forget() => _storage.delete(key: dropperKey(rootId));
}

/// The vault key behind the fingerprint: VaultLock.kt encrypts it with a key in the phone's
/// keystore, which only works after the system prompt. What is stored here is that ciphertext,
/// useless without a fingerprint, so an ordinary setting can hold it.
class VaultKeyStore {
  VaultKeyStore(this.account);
  final String account;

  String get _name => 'vault-finger-$account';

  // Only a fingerprint opens it (review F4); the way out is the vault password, said so (K710).
  Map<String, String> get _texts => {'title': t('Open the vault'), 'subtitle': phoneWords.askFinger, 'cancel': t('Use the vault password')};

  Future<bool> available() async {
    try {
      return await platform.invokeMethod<bool>('lockAvailable') ?? false;
    } on MissingPluginException {
      return false;
    }
  }

  Future<bool> has() async => (await SharedPreferences.getInstance()).containsKey(_name);

  /// Which vault a header is of: the key sealed for the recovery key is made anew with a new vault, and the
  /// server cannot make one. It also changes with a new recovery key, which [renew] follows on this phone;
  /// made on another device, the password is asked once here.
  static Future<String> _of(Map<String, dynamic> header) async => base64.encode((await Sha256().hash(utf8.encode('${header['by_recovery']}'))).bytes);

  /// Whether the key kept here is for the vault of this header; null where an older version did not note it.
  Future<bool?> isFor(Map<String, dynamic> header) async {
    final saved = (await SharedPreferences.getInstance()).getString(_name);
    if (saved == null) return false;
    final of = (jsonDecode(saved) as Map)['of'];
    return of == null ? null : of == await _of(header);
  }

  /// The vault is open and the key kept here is its key: noted as such.
  Future<void> renew(Map<String, dynamic> header) async {
    final p = await SharedPreferences.getInstance();
    final saved = p.getString(_name);
    if (saved == null) return;
    await p.setString(_name, jsonEncode({...jsonDecode(saved) as Map<String, dynamic>, 'of': await _of(header)}));
  }

  /// Returns false if the phone cannot, or the person went back. [why] hears what the phone had against it.
  Future<bool> save(Uint8List key, Map<String, dynamic> header, {void Function(String word)? why}) async {
    try {
      final got = await askPhone<Map<dynamic, dynamic>>('lockSeal', {'key': key, ..._texts}, quiet: why == null ? null : () => why('unread'));
      if (got == null) return false;
      await (await SharedPreferences.getInstance()).setString(_name, jsonEncode({'iv': base64.encode(got['iv']), 'sealed': base64.encode(got['sealed']), 'of': await _of(header)}));
      return true;
    } on PlatformException catch (e) {
      if (!overtaken(e)) why?.call(e.message ?? '');
      return false;
    }
  }

  /// Null if the person went back, or if it no longer works: then the password opens the vault. [why] hears why the finger
  /// was not read, in the words of VaultLock.kt: said to nobody, the question was gone and nothing told what to do. It may
  /// also be called while the phone still owes an answer ([askPhone]).
  Future<Uint8List?> read({void Function(String word)? why}) async {
    final p = await SharedPreferences.getInstance();
    final saved = p.getString(_name);
    if (saved == null) return null;
    final j = jsonDecode(saved);
    try {
      return await askPhone<Uint8List>('lockOpen', {'iv': base64.decode(j['iv']), 'sealed': base64.decode(j['sealed']), ..._texts}, quiet: why == null ? null : () => why('unread'));
    } on PlatformException catch (e) {
      if (e.message == 'gone') await p.remove(_name); // a fingerprint was added to the phone
      why?.call(e.message ?? '');
      return null;
    }
  }

  Future<void> forget() async {
    await (await SharedPreferences.getInstance()).remove(_name);
    try {
      await platform.invokeMethod('lockForget');
    } on PlatformException {
      // Gone already.
    } on MissingPluginException {
      // Not on a phone.
    }
  }
}
