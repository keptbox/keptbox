import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:isolate';
import 'dart:math';
import 'dart:typed_data';

import 'package:cryptography/cryptography.dart';
import 'package:flutter/foundation.dart' show visibleForTesting;
import 'package:shared_preferences/shared_preferences.dart';
import 'package:unorm_dart/unorm_dart.dart' as unorm;

import 'api.dart';
import 'data_limit.dart' show FileNetwork;
import 'i18n.dart';
import 'network_wait.dart' show unreachable;
import 'pool.dart' show eachAtOnce;

// The vault, in the format of web/src/lib/vault/crypto.ts (docs/adr/0017-vault.md). Files
// from one must open in the other: test/vault_test.dart proves it with files the web's
// own code made, and tool/vault_web.mjs has the web's code open what this code made.
//
// All of it runs in plain Dart on purpose, so what the tests run is what the phone runs.

const chunkSize = 1 << 20, _tag = 16, _idBytes = 16;
const headerBytes = 4 + _idBytes + 12 + 32 + _tag;
const vaultFolder = 'KeptBox Vault';
final _magic = ascii.encode('KBV1');
final _gcm = AesGcm.with256bits();
final _random = Random.secure();

class VaultError implements Exception {
  VaultError(this.message);
  final String message;
  @override
  String toString() => message;
}

Uint8List _randomBytes(int n) => Uint8List.fromList(List.generate(n, (_) => _random.nextInt(256)));

Future<Uint8List> _seal(List<int> key, List<int> plain, String label) async {
  final nonce = _randomBytes(12);
  final box = await _gcm.encrypt(plain, secretKey: SecretKey(key), nonce: nonce, aad: utf8.encode(label));
  return Uint8List.fromList([...nonce, ...box.cipherText, ...box.mac.bytes]);
}

Future<Uint8List> _open(List<int> key, List<int> sealed, String label) async {
  if (sealed.length < 12 + _tag) throw VaultError('too short');
  final end = sealed.length - _tag;
  final box = SecretBox(sealed.sublist(12, end), nonce: sealed.sublist(0, 12), mac: Mac(sealed.sublist(end)));
  return _decrypt(box, SecretKey(key), utf8.encode(label));
}

Future<Uint8List> _decrypt(SecretBox box, SecretKey key, List<int> aad) async {
  try {
    return Uint8List.fromList(await _gcm.decrypt(box, secretKey: key, aad: aad));
  } on SecretBoxAuthenticationError {
    throw VaultError('wrong key, or the data was changed');
  }
}

Future<List<int>> _derive(List<int> raw, String purpose) async {
  final key = await Hkdf(hmac: Hmac.sha256(), outputLength: 32).deriveKey(secretKey: SecretKey(raw), nonce: List.filled(32, 0), info: utf8.encode(purpose));
  return key.extractBytes();
}

// --- The vault key and its header --------------------------------------------

/// The server stores the header, so a malicious one could lower the Argon2 settings.
/// Same limits as headerIsSafe in the web app.
bool headerIsSafe(Map<String, dynamic> h) {
  final kdf = h['kdf'];
  if (kdf is! Map) return false;
  final m = kdf['m'], t = kdf['t'], p = kdf['p'];
  if (m is! int || t is! int || p is! int) return false;
  return h['version'] == 1 && m >= 65536 && m <= 1 << 21 && t >= 3 && t <= 64 && p >= 1 && p <= 16;
}

const _alphabet = '0123456789ABCDEFGHJKMNPQRSTVWXYZ';

/// The same as defaultKdf in the web app: a vault made on either opens on the other.
const defaultKdf = {'m': 65536, 't': 3, 'p': 1};

/// 32 bytes as 52 letters and digits in groups of four, for writing down.
String encodeRecovery(List<int> key) {
  var bits = 0, value = 0;
  final out = StringBuffer();
  for (final byte in key) {
    value = (value << 8) | byte;
    bits += 8;
    while (bits >= 5) {
      out.write(_alphabet[(value >> (bits - 5)) & 31]);
      bits -= 5;
    }
    value &= (1 << bits) - 1;
  }
  if (bits > 0) out.write(_alphabet[(value << (5 - bits)) & 31]);
  final text = out.toString();
  return [for (var i = 0; i < text.length; i += 4) text.substring(i, i + 4 > text.length ? text.length : i + 4)].join('-');
}

Uint8List? decodeRecovery(String s) {
  final clean = s.toUpperCase().replaceAll(RegExp(r'[\s-]'), '').replaceAll('O', '0').replaceAll(RegExp('[IL]'), '1');
  final out = Uint8List(32);
  var bits = 0, value = 0, at = 0;
  for (final c in clean.split('')) {
    final v = _alphabet.indexOf(c);
    if (v < 0) return null;
    value = (value << 5) | v;
    bits += 5;
    if (bits >= 8) {
      if (at == 32) return null;
      out[at++] = (value >> (bits - 8)) & 255;
      bits -= 8;
      value &= (1 << bits) - 1;
    }
  }
  return at == 32 ? out : null;
}

Future<Uint8List> _unlock(String password, String salt, int m, int t, int p, String sealed) async {
  final kdf = Argon2id(memory: m, iterations: t, parallelism: p, hashLength: 32);
  final key = await kdf.deriveKey(secretKey: SecretKey(utf8.encode(unorm.nfkc(password))), nonce: base64.decode(salt));
  return _open(await key.extractBytes(), base64.decode(sealed), 'KBV1 password');
}

Future<String> _wrap(String password, Uint8List salt, int m, int t, int p, Uint8List vaultKey) async {
  final kdf = Argon2id(memory: m, iterations: t, parallelism: p, hashLength: 32);
  final key = await kdf.deriveKey(secretKey: SecretKey(utf8.encode(unorm.nfkc(password))), nonce: salt);
  return base64.encode(await _seal(await key.extractBytes(), vaultKey, 'KBV1 password'));
}

/// A new vault: its header for the server, its key, and the recovery key to show once.
/// Nothing that opens it leaves this phone: the server gets the key only sealed.
Future<({Map<String, dynamic> header, Uint8List key, String recovery})> createVault(String password) async {
  final vaultKey = _randomBytes(32), recovery = _randomBytes(32), salt = _randomBytes(16);
  final m = defaultKdf['m']!, t = defaultKdf['t']!, p = defaultKdf['p']!;
  final byPassword = await Isolate.run(() => _wrap(password, salt, m, t, p, vaultKey));
  final byRecovery = await _seal(await _derive(recovery, 'KBV1 recovery'), vaultKey, 'KBV1 recovery');
  return (
    header: {'version': 1, 'kdf': defaultKdf, 'salt': base64.encode(salt), 'by_password': byPassword, 'by_recovery': base64.encode(byRecovery)},
    key: vaultKey,
    recovery: encodeRecovery(recovery),
  );
}

/// The header with a new password. The recovery key stays the same.
Future<Map<String, dynamic>> headerWithPassword(Map<String, dynamic> header, Uint8List vaultKey, String password) async {
  final salt = _randomBytes(16);
  final kdf = header['kdf'] as Map;
  final int m = kdf['m'], t = kdf['t'], p = kdf['p'];
  final sealed = await Isolate.run(() => _wrap(password, salt, m, t, p, vaultKey));
  return {...header, 'salt': base64.encode(salt), 'by_password': sealed};
}

/// The header with a fresh recovery key in place of the old one, which then opens nothing (review F2).
/// The vault key stays, so what was sealed before still opens.
Future<({Map<String, dynamic> header, String recovery})> headerWithRecovery(Map<String, dynamic> header, Uint8List vaultKey) async {
  final recovery = _randomBytes(32);
  final sealed = await _seal(await _derive(recovery, 'KBV1 recovery'), vaultKey, 'KBV1 recovery');
  return (header: {...header, 'by_recovery': base64.encode(sealed)}, recovery: encodeRecovery(recovery));
}

/// The vault key. Throws if the password is wrong. Takes seconds: Argon2 is meant to.
Future<Uint8List> unlockWithPassword(Map<String, dynamic> header, String password) {
  final kdf = header['kdf'] as Map, salt = header['salt'] as String, sealed = header['by_password'] as String;
  final int m = kdf['m'], t = kdf['t'], p = kdf['p'];
  return Isolate.run(() => _unlock(password, salt, m, t, p, sealed));
}

Future<Uint8List> unlockWithRecovery(Map<String, dynamic> header, String recovery) async {
  final raw = decodeRecovery(recovery);
  if (raw == null) throw VaultError('not a recovery key');
  return _open(await _derive(raw, 'KBV1 recovery'), base64.decode(header['by_recovery']), 'KBV1 recovery');
}

class VaultKeys {
  VaultKeys(this.files, this.meta);
  final List<int> files, meta;
}

Future<VaultKeys> vaultKeys(List<int> vaultKey) async => VaultKeys(await _derive(vaultKey, 'KBV1 files'), await _derive(vaultKey, 'KBV1 meta'));

Future<String> sealMeta(VaultKeys keys, Map<String, dynamic> meta) async => base64.encode(await _seal(keys.meta, utf8.encode(jsonEncode(meta)), 'KBV1 meta'));

Future<Map<String, dynamic>> openMeta(VaultKeys keys, String sealed) async => jsonDecode(utf8.decode(await _open(keys.meta, base64.decode(sealed), 'KBV1 meta')));

// --- Dropping into a locked vault (docs/adr/0029) ------------------------------

const droppedPrefix = 'd1.';
final _x25519 = X25519();
final _ed25519 = Ed25519();

/// The vault's drop box, from its key. Nothing to keep or lose: the recovery key brings it back too.
Future<SimpleKeyPair> _dropBox(List<int> vaultKey) async => _x25519.newKeyPairFromSeed(await _derive(vaultKey, 'KBV1 drop box'));

Future<List<int>> dropBoxPublic(List<int> vaultKey) async => (await (await _dropBox(vaultKey)).extractPublicKey()).bytes;

/// First 8 bytes of the SHA-256 of a phone's public key: which phone signed this.
Future<List<int>> _dropperId(List<int> public) async => (await Sha256().hash(public)).bytes.sublist(0, 8);

/// What a phone keeps to drop into a locked vault: its signing key, and the drop box as it was when the
/// vault was open here. Not as the server says it now, or the server could hand out a box of its own.
class Dropper {
  Dropper(this.seed, this.box, {this.of = const []});
  factory Dropper.fromJson(Map<String, dynamic> j) => Dropper(base64.decode(j['seed']), base64.decode(j['box']), of: ((j['of'] as List?) ?? const []).cast<String>());
  final List<int> seed, box;

  /// Which vault it is for ([marksOf]). Empty where an older version did not note it.
  final List<String> of;
  Map<String, dynamic> toJson() => {'seed': base64.encode(seed), 'box': base64.encode(box), if (of.isNotEmpty) 'of': of};

  /// Whether the vault of this header may be the one it is for. One started over has another drop box: what is sealed for the
  /// old one, nobody can open.
  Future<bool> isFor(Map<String, dynamic> header) async => of.isEmpty || (await marksOf(header)).any(of.contains);

  Future<SimpleKeyPair> get _pair => _ed25519.newKeyPairFromSeed(seed);
  Future<List<int>> public() async => (await (await _pair).extractPublicKey()).bytes;
}

/// What tells one vault from another without opening it: its key as sealed for the password and for the recovery key. Each is
/// made anew when that is changed, both only with a new vault, or when both were changed while this phone did not look.
Future<List<String>> marksOf(Map<String, dynamic> header) async => [
      for (final slot in const ['by_recovery', 'by_password']) base64.encode((await Sha256().hash(utf8.encode('$slot ${header[slot]}'))).bytes),
    ];

/// A new phone for this vault, which must be open: only then is the box known to be the right one.
Future<Dropper> newDropper(List<int> vaultKey) async => Dropper(_randomBytes(32), await dropBoxPublic(vaultKey));

Future<List<int>> _dropKey(List<int> shared, List<int> ephemeral, List<int> box) async {
  if (shared.every((b) => b == 0)) throw VaultError('wrong key, or the data was changed'); // a point of low order
  final key = await Hkdf(hmac: Hmac.sha256(), outputLength: 32).deriveKey(secretKey: SecretKey(shared), nonce: [...ephemeral, ...box], info: utf8.encode('KBD1 meta'));
  return key.extractBytes();
}

List<int> _dropSigned(List<int> box, List<int> ephemeral, List<int> id, List<int> sealed) => [...utf8.encode('KBD1 meta signature'), ...box, ...ephemeral, ...id, ...sealed];

/// The name of a dropped file, with its key: for the vault only to read, by this phone only to make.
Future<String> sealDropped(Dropper d, Map<String, dynamic> meta) async {
  final ephemeral = await _x25519.newKeyPair();
  final eph = (await ephemeral.extractPublicKey()).bytes;
  final shared = await _x25519.sharedSecretKey(keyPair: ephemeral, remotePublicKey: SimplePublicKey(d.box, type: KeyPairType.x25519));
  final key = await _dropKey(await shared.extractBytes(), eph, d.box);
  final sealed = await _seal(key, utf8.encode(jsonEncode(meta)), 'KBD1 meta');
  final id = await _dropperId(await d.public());
  final signature = await _ed25519.sign(_dropSigned(d.box, eph, id, sealed), keyPair: await d._pair);
  return '$droppedPrefix${base64.encode([...eph, ...id, ...sealed, ...signature.bytes])}';
}

/// Whether a phone given [places] (the vault's folders it backs up into) may drop into [folder]: there or
/// below (review F5). An empty place is the vault's top, and allows everything.
bool dropAllowed(String folder, List<String> places) => places.any((p) => p.isEmpty || folder == p || folder.startsWith('$p/'));

/// The meta of a dropped file, if a phone on the list made it for this vault. Throws otherwise.
/// [droppers] are public keys in base64; [places] says, by key, where each may drop (review F5): a phone
/// not in it was added before that, and drops anywhere until it opens the vault itself.
Future<Map<String, dynamic>> openDropped(List<int> vaultKey, Iterable<String> droppers, String value, {Map<String, List<String>> places = const {}}) async {
  if (!value.startsWith(droppedPrefix)) throw VaultError('not a dropped name');
  final List<int> all;
  try {
    all = base64.decode(value.substring(droppedPrefix.length));
  } on FormatException {
    throw VaultError('wrong key, or the data was changed');
  }
  if (all.length < 32 + 8 + 12 + _tag + 64) throw VaultError('too short');
  final eph = all.sublist(0, 32), id = all.sublist(32, 40), sealed = all.sublist(40, all.length - 64), signature = all.sublist(all.length - 64);
  List<int>? signer;
  for (final d in droppers) {
    final public = base64.decode(d);
    if (_same(await _dropperId(public), id)) signer = public;
  }
  if (signer == null) throw VaultError('from a phone that is not on the list');
  final box = await _dropBox(vaultKey), boxPublic = (await box.extractPublicKey()).bytes;
  final good = await _ed25519.verify(_dropSigned(boxPublic, eph, id, sealed), signature: Signature(signature, publicKey: SimplePublicKey(signer, type: KeyPairType.ed25519)));
  if (!good) throw VaultError('wrong key, or the data was changed');
  final shared = await _x25519.sharedSecretKey(keyPair: box, remotePublicKey: SimplePublicKey(eph, type: KeyPairType.x25519));
  final plain = await _open(await _dropKey(await shared.extractBytes(), eph, boxPublic), sealed, 'KBD1 meta');
  final Object? meta = jsonDecode(utf8.decode(plain));
  // Signed by the phone, which may be in other hands by now: it says what a file is, and nothing else.
  if (meta is! Map<String, dynamic> || meta['file_id'] is! String || meta['name'] is! String || meta['size'] is! int || meta['mtime'] is! int || meta['file_key'] is! String) throw VaultError('not a dropped name');
  // Every field of the kind it must be: a folder of 1 would break the vault's list (review F5).
  final String name = meta['name'];
  if ((meta['size'] as int) < 0 || (meta['size'] as int) > _most || name.isEmpty || name.contains('/') || (meta['folder'] != null && meta['folder'] is! String) || (meta['type'] != null && meta['type'] is! String)) throw VaultError('not a dropped name');
  if (base64.decode(meta['file_key']).length != 32 || meta['type'] == vaultFolderType || meta['type'] == vaultThumbType) throw VaultError('not a dropped name');
  // No name that leads back up: "Backups/PC/../../Private" begins with a folder it was given, and is not in it.
  if ('${meta['folder'] ?? ''}/$name'.split('/').any((part) => part == '..' || part == '.')) throw VaultError('not a dropped name');
  // Only into the folders it was given: a stolen phone cannot put files anywhere else in the vault.
  final mine = places[base64.encode(signer)];
  if (mine != null && !dropAllowed(meta['folder'] as String? ?? '', mine)) throw VaultError('outside the folders this phone was given');
  return meta;
}

// --- Files -------------------------------------------------------------------

const _most = (1 << 53) - 1; // the largest whole number a browser counts to

int _chunksOf(int size) => max(1, (size + chunkSize - 1) ~/ chunkSize);

int sealedSize(int size) => headerBytes + _chunksOf(size) * _tag + size;

/// The size a file is sealed at, so that the server learns little from it (PADMÉ, K509): at least 256
/// bytes, then rounded up by at most 6.25 %, with sizes falling into few groups. The real size
/// stays in the sealed name; zeros fill the rest, inside the encryption. The same in the web's crypto.ts.
int paddedSize(int real) {
  final l = max(real, 256), e = l.bitLength - 1, bits = e - e.bitLength;
  return ((l + (1 << bits) - 1) >> bits) << bits;
}

/// How many plain bytes a sealed file of [total] bytes holds, for a file of [size]: the size itself for
/// one sealed before padding, the padded size after. Null when it is neither: not this file.
int? plainIn(int total, int size) {
  if (size < 0) return null;
  if (total == sealedSize(size)) return size;
  if (total == sealedSize(paddedSize(size))) return paddedSize(size);
  return null;
}

Uint8List _chunkNonce(int index, bool last) {
  final nonce = Uint8List(12);
  final view = ByteData.sublistView(nonce);
  view.setUint32(4, index ~/ (1 << 32));
  view.setUint32(8, index & 0xffffffff);
  nonce[0] = last ? 1 : 0;
  return nonce;
}

Uint8List _chunkData(List<int> fileId, int index, bool last) {
  final place = Uint8List(9);
  final view = ByteData.sublistView(place);
  view.setUint32(0, index ~/ (1 << 32));
  view.setUint32(4, index & 0xffffffff);
  place[8] = last ? 1 : 0;
  return Uint8List.fromList([..._magic, ...fileId, ...place]);
}

/// Seals the file's bytes and, with [pad], zeros after them up to [paddedSize].
Future<void> _sealChunks(List<int> raw, List<int> fileId, RandomAccessFile from, RandomAccessFile to, {bool pad = true}) async {
  final size = await from.length(), total = pad ? paddedSize(size) : size;
  final key = SecretKey(raw), count = _chunksOf(total);
  for (var i = 0; i < count; i++) {
    final last = i == count - 1;
    final want = last ? total - i * chunkSize : chunkSize, own = (size - i * chunkSize).clamp(0, want);
    final read = own == 0 ? Uint8List(0) : await from.read(own);
    if (read.length != own) throw VaultError('the file changed while it was read');
    final plain = own == want ? read : (Uint8List(want)..setRange(0, own, read));
    final box = await _gcm.encrypt(plain, secretKey: key, nonce: _chunkNonce(i, last), aad: _chunkData(fileId, i, last));
    await to.writeFrom(box.cipherText);
    await to.writeFrom(box.mac.bytes);
  }
}

Future<String> _sealFile(List<int> filesKey, String fromPath, String toPath) async {
  final fileId = _randomBytes(_idBytes), raw = _randomBytes(32);
  final from = await File(fromPath).open();
  final to = await File(toPath).open(mode: FileMode.writeOnly);
  try {
    await to.writeFrom([..._magic, ...fileId, ...await _seal(filesKey, raw, 'KBV1 file key')]);
    await _sealChunks(raw, fileId, from, to);
    return base64.encode(fileId);
  } finally {
    await from.close();
    await to.close();
  }
}

/// Another way to seal and open the chunks of a file: the phone's own AES, much faster than Dart on
/// big files. The header, the keys and every decision stay here. Use it only through [trustCipher].
abstract class VaultCipher {
  /// Adds the chunks of [from] to the end of [to]: its [size] bytes, then zeros up to [padded].
  Future<void> seal(String from, String to, List<int> key, List<int> fileId, int size, {int? padded});

  /// Opens the chunks after [skip] bytes of [from] into [to]. Throws if anything was changed.
  Future<void> open(String from, String to, List<int> key, List<int> fileId, int size, {int skip = 0});
}

VaultCipher? _cipher;

/// Which way files are sealed now, to be seen in a log.
String get cipherName => _cipher == null ? 'dart' : 'native';

/// Takes [c] into use only if it gives the very bytes this code gives, opens them, and refuses a
/// changed byte, here on this phone. Anything else keeps the slower way, which is known to be right.
Future<bool> trustCipher(VaultCipher? c, Directory temp) async {
  _cipher = null;
  if (c == null) return false;
  await temp.create(recursive: true);
  final place = await temp.createTemp('check');
  try {
    final size = chunkSize + 5;
    final key = List.generate(32, (i) => i * 7 % 256), id = List.generate(_idBytes, (i) => i * 11 % 256);
    final plain = File('${place.path}/plain'), mine = File('${place.path}/mine'), theirs = File('${place.path}/theirs'), back = File('${place.path}/back');
    await plain.writeAsBytes(List.generate(size, (i) => i * 31 % 251));
    final from = await plain.open(), to = await mine.open(mode: FileMode.writeOnly);
    try {
      await _sealChunks(key, id, from, to);
    } finally {
      await from.close();
      await to.close();
    }
    await theirs.writeAsBytes(const []);
    await c.seal(plain.path, theirs.path, key, id, size, padded: paddedSize(size));
    if (!await sameBytes(mine, theirs)) return false;
    await c.open(mine.path, back.path, key, id, paddedSize(size));
    final opened = await back.readAsBytes();
    if (opened.length != paddedSize(size) || !_same(opened.sublist(0, size), await plain.readAsBytes()) || opened.skip(size).any((b) => b != 0)) return false;
    final changed = await mine.readAsBytes();
    changed[100] ^= 1;
    await theirs.writeAsBytes(changed);
    try {
      await c.open(theirs.path, back.path, key, id, size);
      return false; // it took a changed file
    } on Exception {
      // As it should.
    }
    _cipher = c;
    return true;
  } on Exception {
    return false;
  } finally {
    await place.delete(recursive: true);
  }
}

/// Encrypts a file into another one and returns its ID. Each chunk is encrypted once
/// and the upload sends these fixed bytes, so going on after an interruption can
/// never use a nonce again for other data.
Future<String> sealFile(VaultKeys keys, File from, File to) async {
  final key = keys.files, a = from.path, b = to.path, fast = _cipher;
  if (fast == null) return Isolate.run(() => _sealFile(key, a, b));
  final fileId = _randomBytes(_idBytes), raw = _randomBytes(32);
  await to.writeAsBytes([..._magic, ...fileId, ...await _seal(key, raw, 'KBV1 file key')]);
  final size = await from.length();
  await fast.seal(a, b, raw, fileId, size, padded: paddedSize(size));
  return base64.encode(fileId);
}

/// Seals a file with no key of the vault: its own new key, which the name will carry. The header is as
/// always, with nothing in the place of the wrapped key.
Future<({String fileId, Uint8List key})> sealForDrop(File from, File to) async {
  final fileId = _randomBytes(_idBytes), raw = _randomBytes(32), a = from.path, b = to.path, fast = _cipher;
  await to.writeAsBytes([..._magic, ...fileId, ...Uint8List(12 + 32 + _tag)]);
  if (fast != null) {
    final size = await from.length();
    await fast.seal(a, b, raw, fileId, size, padded: paddedSize(size));
  } else {
    await Isolate.run(() async {
      final input = await File(a).open(), output = await File(b).open(mode: FileMode.append);
      try {
        await _sealChunks(raw, fileId, input, output);
      } finally {
        await input.close();
        await output.close();
      }
    });
  }
  return (fileId: base64.encode(fileId), key: raw);
}

Future<void> _openFile(List<int> filesKey, String fromPath, String toPath, String fileId, int size, List<int>? ownKey) async {
  final from = await File(fromPath).open();
  final part = File('$toPath.part');
  final to = await part.open(mode: FileMode.writeOnly);
  var done = false;
  try {
    final total = await from.length();
    final header = await from.read(headerBytes);
    if (header.length < headerBytes || !_same(header.sublist(0, 4), _magic)) throw VaultError('not a vault file');
    final id = header.sublist(4, 4 + _idBytes);
    // The name's record says which file it belongs to, so the server cannot swap two.
    final plain = plainIn(total, size);
    if (base64.encode(id) != fileId || plain == null) throw VaultError('this file does not match its name');
    final key = SecretKey(ownKey ?? await _open(filesKey, header.sublist(4 + _idBytes), 'KBV1 file key'));
    final count = _chunksOf(plain);
    for (var i = 0; i < count; i++) {
      final last = i == count - 1;
      final sealed = await from.read(chunkSize + _tag);
      final end = sealed.length - _tag;
      if (end < 0) throw VaultError('this file does not match its name');
      final box = SecretBox(sealed.sublist(0, end), nonce: _chunkNonce(i, last), mac: Mac(sealed.sublist(end)));
      await to.writeFrom(await _decrypt(box, key, _chunkData(id, i, last)));
    }
    await to.truncate(size); // the padding goes; its zeros were checked with the rest
    done = true;
  } finally {
    await from.close();
    await to.close();
    // Nothing of a file that failed its check stays behind or gets shown.
    if (done) {
      await part.rename(toPath);
    } else {
      await part.delete();
    }
  }
}

/// The SHA-256 of a file, as hex. The app puts the phone's own in here ([nativeSha256]); this one is
/// the fallback, and what tests use.
Future<String> Function(File) fileSha256 = dartSha256;

Future<String> dartSha256(File f) => Isolate.run(() async {
      final sink = Sha256().newHashSink();
      await for (final part in File(f.path).openRead()) {
        sink.add(part);
      }
      sink.close();
      return (await sink.hash()).bytes.map((b) => b.toRadixString(16).padLeft(2, '0')).join();
    });

/// How long the parts of a move into the vault took.
class MoveTiming {
  Duration download = Duration.zero, seal = Duration.zero, upload = Duration.zero, check = Duration.zero;
  bool downloaded = true; // false: a copy on the phone was used
}

/// Whether two files hold the same bytes.
Future<bool> sameBytes(File a, File b) async {
  if (await a.length() != await b.length()) return false;
  final one = await a.open(), two = await b.open();
  try {
    for (;;) {
      final x = await one.read(chunkSize), y = await two.read(chunkSize);
      if (!_same(x, y)) return false;
      if (x.isEmpty) return true;
    }
  } finally {
    await one.close();
    await two.close();
  }
}

bool _same(List<int> a, List<int> b) {
  if (a.length != b.length) return false;
  for (var i = 0; i < a.length; i++) {
    if (a[i] != b[i]) return false;
  }
  return true;
}

/// Decrypts a sealed file. Throws, leaving nothing, if it was changed in any way. [ownKey] is the file's
/// key, when its name carries it: a file dropped while the vault was locked.
Future<void> openFile(VaultKeys keys, File sealed, File to, {required String fileId, required int size, List<int>? ownKey}) async {
  final key = keys.files, a = sealed.path, b = to.path, fast = _cipher;
  if (fast == null) return Isolate.run(() => _openFile(key, a, b, fileId, size, ownKey));
  final from = await sealed.open();
  final List<int> header;
  final int total;
  try {
    total = await from.length();
    header = await from.read(headerBytes);
  } finally {
    await from.close();
  }
  if (header.length < headerBytes || !_same(header.sublist(0, 4), _magic)) throw VaultError('not a vault file');
  final id = header.sublist(4, 4 + _idBytes);
  final plain = plainIn(total, size);
  if (base64.encode(id) != fileId || plain == null) throw VaultError('this file does not match its name');
  final raw = ownKey ?? await _open(key, header.sublist(4 + _idBytes), 'KBV1 file key');
  final part = File('$b.part');
  var done = false;
  try {
    await fast.open(a, part.path, raw, id, plain, skip: headerBytes);
    if (plain != size) {
      final f = await part.open(mode: FileMode.append);
      try {
        await f.truncate(size); // the padding goes
      } finally {
        await f.close();
      }
    }
    done = true;
  } finally {
    // Nothing of a file that failed its check stays behind or gets shown.
    if (done) {
      await part.rename(b);
    } else if (await part.exists()) {
      await part.delete();
    }
  }
}

// --- An open vault -----------------------------------------------------------

/// A folder is an empty sealed file of this type. Nothing about it reaches the server but one more
/// small file, and the format of files does not change. Every item's meta names its folder as a path,
/// "Trips/2024", empty at the top.
const vaultFolderType = 'application/x-keptbox-folder';

/// A small picture of a file, sealed like any file and named after the file_id of what it shows, so
/// that a grid does not fetch and open every picture whole. The server sees one more small file.
const vaultThumbType = 'application/x-keptbox-thumbnail';

/// What follows the # of a link to one vault file: its own key and its name, the same as in
/// web/src/lib/vault/link.ts. Browsers send nothing after a # to any server.
String linkFragment(List<int> key, {required String name, required String type, required int size}) {
  String encode(List<int> bytes) => base64Url.encode(bytes).replaceAll('=', '');
  return 'v1.${encode(key)}.${encode(utf8.encode(jsonEncode({'n': name, 't': type, 's': size})))}';
}

/// For finding a name however it was typed: case and accents do not count, nor Turkish dotted letters.
String foldName(String s) => unorm.nfkd(s.toLowerCase().replaceAll('ı', 'i')).replaceAll(RegExp(r'[\u0300-\u036f]'), '');

class VaultFile {
  VaultFile(this.id, this.rev, this.sealedSize, this.meta);
  final String id;
  final int rev, sealedSize;
  final Map<String, dynamic> meta;
  String get name => meta['name'] as String;
  int get size => meta['size'] as int;
  String get fileId => meta['file_id'] as String;
  String get folder => meta['folder'] is String ? meta['folder'] as String : ''; // never a crash for a strange name
  bool get isFolder => meta['type'] == vaultFolderType;
  bool get isThumb => meta['type'] == vaultThumbType;
  String get path => folder.isEmpty ? name : '$folder/$name';

  /// A file dropped while the vault was locked carries its own key.
  List<int>? get ownKey => meta['file_key'] == null ? null : base64.decode(meta['file_key'] as String);

  /// A folder nothing says but the files in it: there is no item of it on the server, and none is asked for. See [withFolders].
  factory VaultFile.implied(String path, int mtime) {
    final cut = path.lastIndexOf('/');
    return VaultFile('$_implied$path', 0, 0, {'file_id': '', 'name': path.substring(cut + 1), 'type': vaultFolderType, 'size': 0, 'mtime': mtime, if (cut > 0) 'folder': path.substring(0, cut)});
  }
  static const _implied = 'folder:'; // no id on the server has a colon
  bool get implied => id.startsWith(_implied);

  /// The same file with this changed of what is known of it.
  VaultFile as(Map<String, dynamic> change) => VaultFile(id, rev, sealedSize, {...meta, ...change});
}

/// What is in the vault as it is shown: with every folder a file says it is in, and each folder once.
///
/// A folder is an item of its own, made beside its files, and can be missing: the vault was locked, or the page closed, while it
/// was being made. Its files were there and nobody saw them (issue #5). Made by two devices in one moment it is there twice, and
/// whoever deletes the one too many deletes what is in both, for good. The one with the smallest id counts, so that every
/// device keeps the same; [spare] are the others.
({List<VaultFile> all, List<VaultFile> spare}) withFolders(List<VaultFile> items) {
  final found = [for (final f in items) f.folder.startsWith('/') || f.folder.endsWith('/') || f.folder.contains('//') ? f.as({'folder': f.folder.split('/').where((p) => p.isNotEmpty).join('/')}) : f];
  final real = <String, VaultFile>{}, spare = <VaultFile>[];
  for (final f in found.where((f) => f.isFolder)) {
    final had = real[f.path];
    if (had == null) {
      real[f.path] = f;
    } else {
      final first = f.id.compareTo(had.id) < 0;
      real[f.path] = first ? f : had;
      spare.add(first ? had : f);
    }
  }
  final implied = <String, int>{}; // with the newest date in it
  for (final f in found) {
    for (var path = f.folder; path.isNotEmpty; path = path.substring(0, max(0, path.lastIndexOf('/')))) {
      if (!real.containsKey(path)) implied[path] = max(implied[path] ?? 0, f.meta['mtime'] is int ? f.meta['mtime'] as int : 0);
    }
  }
  final extra = {for (final f in spare) f.id};
  return (all: [for (final f in found) if (!extra.contains(f.id)) f, for (final MapEntry(key: path, value: at) in implied.entries) VaultFile.implied(path, at)], spare: spare);
}

/// Changes a page shows at once while the server is still being told (the owner, 2026-12-24: deleting made one wait). One
/// after the other, so that two changes of one thing arrive in their order. It outlives the page: one opened meanwhile
/// shows the same.
class VaultBehind {
  static VaultBehind instance = VaultBehind();
  final _shown = <String, VaultFile?>{}; // as it will be; null: gone
  Future<void> _last = Future.value();

  /// What holds now, for a list asked for now: it may still say how things were when it comes.
  Map<String, VaultFile?> get shown => Map.of(_shown);

  /// The server's list with the changes over it: those of now, and those there were when it was asked for.
  List<VaultFile> over(List<VaultFile> found, [Map<String, VaultFile?> before = const {}]) {
    final over = {...before, ..._shown};
    return over.isEmpty ? found : [for (final f in found) if (over.containsKey(f.id)) ?over[f.id] else f];
  }

  /// [as] is shown until [job] is over, well or not: from then on the server's word counts.
  Future<T> run<T>(Map<String, VaultFile?> as, Future<T> Function() job) async {
    _shown.addAll(as);
    final before = _last, done = Completer<void>();
    _last = done.future;
    try {
      await before;
      return await job();
    } finally {
      as.forEach((id, f) {
        if (_shown.containsKey(id) && identical(_shown[id], f)) _shown.remove(id); // changed again since: that stays
      });
      done.complete();
    }
  }
}

/// A file name from the vault as a safe name in a folder of ours.
String safeName(String name) {
  final clean = name.replaceAll(RegExp(r'[/\\\x00]'), '_');
  return clean.isEmpty || clean == '.' || clean == '..' ? 'file' : clean;
}

/// The vault of one account on this phone. [temp] is a folder of its own: everything in it
/// goes when the vault locks.
class Vault {
  Vault(this.api, this.rootId, this.temp);
  final Api api;
  final String rootId;
  final Directory temp;

  Map<String, dynamic>? header;
  int revision = 0;
  int? began; // which vault this is, from a server that says so: one begun after it was deleted has another number
  Uint8List? _key;
  VaultKeys? _keys;
  int get unreadable => unread.length;
  final thumbs = <String, VaultFile>{}; // by the file_id of what they show

  bool get isOpen => _keys != null;
  VaultKeys get _now => _keys ?? (throw VaultError('the vault is locked')); // it can be locked while something waits for the server

  /// Opened only in the app: the server gives browsers no header (ADR 0017).
  bool appOnly = false;

  /// The server's header is older than one this phone has seen, or another at the same revision
  /// (review F10): the revision seen here and the one offered now. Said, never taken silently.
  ({int seen, int now})? older;
  ({String text, int revision})? _offered; // the header as the server gave it last: the text that is hashed
  String? _taken; // the one gone by here

  String get _seenKey => 'vault-seen-$rootId';

  /// So many headers gone by are remembered.
  static const mostSeen = 5000;

  Future<void> _note(String stored, int rev) async {
    _offered = (text: stored, revision: rev);
    final hash = base64.encode((await Sha256().hash(utf8.encode(stored))).bytes);
    final p = await SharedPreferences.getInstance();
    final raw = p.getString(_seenKey);
    final before = raw == null ? null : jsonDecode(raw) as Map<String, dynamic>;
    final int seen = before?['revision'] ?? 0;
    // What was seen before the newest is kept too: the revision is the server's word, and one that hands
    // out an old header could put a higher number on it. No header is written twice with another between.
    final past = [...?(before?['past'] as List?)?.cast<String>()];
    if (before != null && (rev < seen || (before['hash'] != hash && (rev == seen || past.contains(hash))))) {
      older = (seen: seen, now: rev);
      return;
    }
    older = null;
    if (rev <= seen) return;
    if (before != null && before['hash'] != hash) past.add(before['hash']);
    await p.setString(_seenKey, jsonEncode({'revision': rev, 'hash': hash, 'past': past.length > mostSeen ? past.sublist(past.length - mostSeen) : past}));
  }

  /// The header as it is now is taken, after the person said why it is older (the vault started over
  /// on another device, or the server restored from a backup they know of).
  Future<void> acceptOlder() async {
    await forgetSeen();
    if (_offered case final o?) {
      await _note(o.text, o.revision);
      _take(o.text, o.revision);
    }
  }

  /// This phone starts over with the vault: what it saw of the old one means nothing now.
  Future<void> forgetSeen() async {
    await (await SharedPreferences.getInstance()).remove(_seenKey);
    older = null;
  }

  static String get _unsafe => t('This vault looks changed on the server and is not safe to open.');

  void _take(String text, int rev) {
    _taken = text;
    header = jsonDecode(text);
    revision = rev;
  }

  /// Called when the open vault turns out to be deleted on another device. It has closed itself by then.
  void Function()? onAnew;

  /// Whether what the server has is another vault than the open one: this one was deleted elsewhere, and maybe a new one begun.
  bool _isAnother(Map<String, dynamic> now) => isOpen && began != null && now['began'] != began && !(now['app_only'] == true && now['header'] == null);

  /// Then these keys open nothing any more.
  Future<VaultError> _startedOver() async {
    await lock();
    await forgetSeen();
    onAnew?.call();
    return VaultError(anewText);
  }

  static String get anewText => t('The vault was started over on another device. Open it again.');

  /// Gives a file its sealed name, in the vault it was sealed for.
  Future<void> _name(String id, String meta, int? began) async {
    try {
      await api.setVaultItem(id, meta, began: began);
    } on ApiError catch (e) {
      if (e.code != 'other_vault') rethrow;
      throw isOpen && began == this.began ? await _startedOver() : VaultError(anewText);
    }
  }

  /// Whether this account has a vault. One that is open never goes back to an older header: a phone
  /// taken off the list would be on it again, and an old password would open the vault once this is saved.
  Future<bool> load() async {
    final v = await api.vault();
    if (_isAnother(v)) throw await _startedOver();
    began = v['began'];
    final int rev = v['revision'] ?? 0;
    appOnly = v['app_only'] == true;
    final stored = v['header'];
    if (stored == null || stored == '') {
      revision = rev;
      return false;
    }
    final dynamic read;
    try {
      read = jsonDecode(stored);
    } on FormatException {
      throw VaultError(_unsafe);
    }
    if (read is! Map<String, dynamic> || !headerIsSafe(read)) throw VaultError(_unsafe);
    await _note(stored, rev);
    if (isOpen && older != null && stored != _taken) throw VaultError(_unsafe);
    _doubt = null;
    _take(stored, rev);
    return true;
  }

  /// How many times it was opened here: what is done once per opening counts by this.
  int opens = 0;

  Future<void> _enter(Uint8List key) async {
    opens++;
    _key = key;
    _keys = await vaultKeys(key);
    await temp.create(recursive: true);
  }

  /// The key, for keeping behind the fingerprint. Copied: locking wipes the original.
  Uint8List? get key => _key == null ? null : Uint8List.fromList(_key!);

  /// Opens with a key kept behind the fingerprint.
  ///
  /// A copy: what comes over the platform channel cannot be written to, and locking wipes the key.
  Future<void> unlockWithKey(Uint8List key) => _enter(Uint8List.fromList(key));

  /// Makes the vault of this account and opens it. Returns the recovery key, to show once.
  Future<String> create(String password) async {
    _keying++;
    try {
      // Sent again as it was when no answer came: the server may have it by now, with this very recovery key.
      final (_, made) = _made = switch (_made) { (final p, _) && final before when p == password => before, _ => (password, await createVault(password)) };
      await temp.create(recursive: true); // a phone with no room says so before the server has a vault
      await forgetSeen(); // a new vault: nothing seen of it yet
      await _notShown(made.header);
      await _store(jsonEncode(made.header));
      _made = null;
      await _enter(made.key);
      return made.recovery;
    } finally {
      _keying--;
    }
  }

  (String, ({Map<String, dynamic> header, Uint8List key, String recovery}))? _made;

  Future<void> changePassword(String password) async {
    await _settle();
    await _store(jsonEncode(await headerWithPassword(header!, _key!, password)));
    await _retireOld();
  }

  /// A new recovery key, to show once; the old one stops opening the vault (review F2).
  Future<String> newRecoveryKey() async {
    _keying++;
    try {
      await _settle();
      final made = await headerWithRecovery(header!, _key!);
      await _notShown(made.header);
      await _store(jsonEncode(made.header));
      await _retireOld();
      return made.recovery;
    } finally {
      _keying--;
    }
  }

  /// A recovery key is in force from the moment the server has it, and the person may never have seen it: the answer was lost and the
  /// line stayed away, or the app was closed. So its seal is remembered here before it is sent, until it is on the screen
  /// ([recoveryShown]). When the open vault turns out to have such a key, another is made in its place, to be shown: this.
  String? late;
  int _keying = 0; // one is being made, and whoever asked for it shows it
  String get _unshownKey => 'vault-unshown-$rootId';

  Future<void> _notShown(Map<String, dynamic> header) async {
    final p = await SharedPreferences.getInstance(), seal = header['by_recovery'] as String;
    final all = [...?p.getStringList(_unshownKey)?.where((s) => s != seal), seal];
    await p.setStringList(_unshownKey, all.length > 20 ? all.sublist(all.length - 20) : all);
  }

  Future<void> recoveryShown() async {
    late = null;
    await (await SharedPreferences.getInstance()).remove(_unshownKey);
  }

  Future<void> _tellLate() async {
    final unshown = (await SharedPreferences.getInstance()).getStringList(_unshownKey);
    if (unshown == null || _keying > 0 || late != null || older != null) return;
    try {
      await _settle();
      if (_keying > 0 || !isOpen || !unshown.contains(header!['by_recovery'])) return;
      late = await newRecoveryKey();
    } on ApiError {
      return; // the line again: the next list does it
    }
  }

  /// The server keeps the header before the last as a safety copy, which would still open with the old password or recovery
  /// key. Written once more, that copy is the new one too (review F2). The change itself is made by then: a line that breaks
  /// here is no failure of it, and the next list does this.
  Future<void> _retireOld() async {
    try {
      await _store(jsonEncode(header));
    } on ApiError catch (e) {
      _retire = e.code != 'stale'; // written meanwhile by another device: the copy is this one
    }
  }

  bool _retire = false; // that copy is still to be written over: whatever is stored next does it
  String? _doubt; // a header that was sent, and no answer came: the server may have it
  Future<void> _writing = Future.value(); // one after the other: each names the revision it follows

  /// Has the server keep a header, and takes it.
  Future<void> _store(String text) {
    final job = _writing.then((_) async {
      final retire = _retire;
      _retire = false;
      try {
        final rev = await _put(text);
        _doubt = null;
        _take(text, rev);
        await _note(text, rev);
      } catch (_) {
        _retire = retire;
        rethrow;
      }
    });
    _writing = job.then((_) {}, onError: (_) {});
    return job;
  }

  /// When no answer comes the server is asked what it has: what is in force there counts. The person would be told that nothing
  /// was changed otherwise, and a recovery key would open the vault that nobody was ever shown.
  Future<int> _put(String text) async {
    final after = revision;
    try {
      final now = await api.setVault(text, after);
      if (after == 0) began = now.began;
      return now.revision;
    } on ApiError catch (e) {
      if (!unreachable(e) && e.status < 500 && e.code != 'stale') rethrow;
      for (final seconds in const [0, 1, 3]) {
        if (seconds > 0) await api.wait(Duration(seconds: seconds));
        final Map<String, dynamic> now;
        try {
          now = await api.vault();
        } on ApiError {
          continue;
        }
        if (_isAnother(now)) throw await _startedOver();
        if (now['header'] == text && (now['revision'] ?? 0) > after) {
          if (after == 0) began = now['began'];
          return now['revision'];
        }
        rethrow;
      }
      _doubt = text;
      rethrow;
    }
  }

  /// Before a change: a header sent without an answer that did arrive is the one to change, or this would undo it.
  Future<void> _settle() async {
    final sent = _doubt;
    if (sent == null) return;
    final now = await api.vault();
    if (_isAnother(now)) throw await _startedOver();
    if (now['header'] == sent) {
      _take(sent, now['revision']);
      await _note(sent, revision);
    }
    _doubt = null;
  }

  Future<void> unlock(String password) async => _enter(await unlockWithPassword(header!, password));
  Future<void> recover(String recovery) async => _enter(await unlockWithRecovery(header!, recovery));

  /// Whatever else happens here, the keys are gone first, and every film being fed stops.
  Future<void> lock() async {
    final key = _key;
    _key = null;
    _keys = null;
    late = null;
    key?.fillRange(0, key.length, 0);
    for (final f in [..._feeds]) {
      await f.close();
    }
    try {
      if (await temp.exists()) await temp.delete(recursive: true);
    } on FileSystemException {
      // Something is still being written there: the next start removes it.
    }
  }

  /// Removes the decrypted files, but not what is being sealed for an upload.
  Future<void> forgetOpened() async {
    if (!await temp.exists()) return;
    await for (final entry in temp.list()) {
      if (entry is Directory) await entry.delete(recursive: true);
    }
  }

  /// What is in the vault. What was dropped while it was locked is taken in first, which takes a while when it is much:
  /// [first] is given the list before that. [asking] is called each time before the server is asked.
  Future<List<VaultFile>> list({void Function(List<VaultFile> all)? first, void Function()? asking}) async {
    if (_retire) await _retireOld(); // what a broken line left
    await _tellLate();
    asking?.call();
    var now = await _read();
    if (now.dropped.isNotEmpty) {
      first?.call(now.all);
      // One at a time: two looks in one moment would each make the folders.
      if (_taking case final going?) {
        await going;
      } else {
        final taking = _adopt(now.all, now.dropped);
        _taking = taking.then<void>((_) {}, onError: (_) {});
        try {
          if (!await taking) return now.all;
        } finally {
          _taking = null;
        }
      }
      if (!isOpen) return now.all;
      asking?.call();
      now = await _read();
    }
    if (now.spare.isNotEmpty) unawaited(_clear(now.spare));
    return now.all;
  }

  Future<void>? _taking;

  // The list is on the screen while files are taken in. What the person changes meanwhile counts: those are left alone from
  // then on, and a name that is on its way just then arrives first, or it would take the place of the new one.
  final _changed = <String>{}, _naming = <String, Future<void>>{};
  Future<void> _mine(Iterable<String> ids) async {
    _changed.addAll(ids);
    await Future.wait([for (final id in ids) ?_naming[id]]);
  }

  final _cleared = <String>{};

  // Folders that are there twice: the one too many is an empty item, and goes.
  Future<void> _clear(List<VaultFile> spare) async {
    final nodes = [for (final f in spare) if (f.size == 0 && _cleared.add(f.id)) Node(f.id, f.name, false, f.sealedSize, null, f.rev, 0)];
    if (nodes.isEmpty) return;
    try {
      final went = await api.trashQuietly(nodes);
      await api.purgeMany([for (final n in nodes) if (went.done.contains(n.id)) n]);
    } on Exception {
      // It is not shown, and the next opening tries again.
    }
  }

  /// Items on the server that this vault cannot read, by their id there: another key, or a phone that is not on the list.
  final unread = <String>{};

  Future<({List<VaultFile> all, List<VaultFile> dropped, List<VaultFile> spare})> _read() async {
    final out = <VaultFile>[], dropped = <VaultFile>[], small = <String, VaultFile>{}, strange = <String>{};
    List<Map<String, dynamic>>? allowed;
    for (final item in await api.vaultItems()) {
      try {
        final String meta = item['meta'];
        if (meta.startsWith(droppedPrefix)) {
          allowed ??= await _freshPhones();
          final f = VaultFile(item['id'], item['rev'], item['size'], await openDropped(_key!, [for (final p in allowed) p['key'] as String], meta, places: _placesOf(allowed)));
          out.add(f);
          dropped.add(f);
          continue;
        }
        final f = VaultFile(item['id'], item['rev'], item['size'], await openMeta(_keys!, meta));
        f.isThumb ? small[f.name] = f : out.add(f);
      } on VaultError {
        strange.add(item['id']);
      } on FormatException {
        strange.add(item['id']);
      }
    }
    if (strange.isNotEmpty && allowed == null) {
      try {
        final now = await api.vault();
        if (_isAnother(now)) throw await _startedOver();
      } on ApiError {
        // What this vault can read is shown all the same.
      }
    }
    thumbs
      ..clear()
      ..addAll(small);
    unread
      ..clear()
      ..addAll(strange);
    final (:all, :spare) = withFolders(out);
    return (all: all, dropped: dropped, spare: spare);
  }

  // Phones may have been added on another device since this one opened the vault.
  Future<List<Map<String, dynamic>>> _freshPhones() async {
    try {
      await load();
    } on ApiError {
      // What was read when it opened will do: at worst a dropped file waits for the next look.
    } on VaultError {
      // An older one, or one that is not safe: likewise.
      if (!isOpen) rethrow;
    }
    return phones();
  }

  /// What was dropped while the vault was locked becomes an ordinary item: its name sealed with the
  /// vault's own key, so that it no longer depends on the phone that made it. The folders it asks for
  /// are made, before that: broken off at any point, what is not through is still a dropped one, and the next look goes on.
  /// Of files dropped under one name only the newest stays, as when an open vault backs up;
  /// what was put in here any other way is left alone, or a stolen phone could wipe it by name.
  /// Answers whether anything changed.
  Future<bool> _adopt(List<VaultFile> all, List<VaultFile> dropped) async {
    final keys = _keys;
    if (keys == null) return false;
    bool locked() => !identical(_keys, keys);
    var changed = false;
    final there = {for (final f in all) if (f.isFolder && !f.implied) f.path};
    for (final path in {for (final f in dropped) f.folder}) {
      if (locked()) return changed;
      if (dropped.every((f) => f.folder != path || _changed.contains(f.id))) continue; // they are somewhere else by now
      try {
        changed = await ensureFolder(path, there: there) || changed;
      } on ApiError {
        // Its files are seen in it all the same ([withFolders]).
      } on FileSystemException {
        // Locked meanwhile.
      }
    }
    final adopted = <VaultFile>{};
    // Several at once: a thousand names one after the other took a minute, and the vault was left before it was over (issue #5).
    await eachAtOnce(dropped, 6, (f) async {
      if (_changed.contains(f.id)) return;
      final said = Completer<void>();
      _naming[f.id] = said.future;
      try {
        await _name(f.id, await sealMeta(keys, f.meta), began);
        adopted.add(f);
      } on ApiError {
        // It stays as it is, and is shown; the next look tries again.
      } finally {
        _naming.remove(f.id);
        said.complete();
      }
    }, stop: locked);
    final byPath = <String, List<VaultFile>>{};
    for (final f in all) {
      if (f.ownKey != null && !_changed.contains(f.id)) (byPath[f.path] ??= []).add(f);
    }
    for (final same in byPath.values.where((l) => l.length > 1 && l.any(adopted.contains))) {
      same.sort((a, b) => (b.meta['mtime'] as int).compareTo(a.meta['mtime'] as int));
      // To the trash, not for good: the date is the phone's to say, and a stolen phone must not be
      // able to have the vault delete the real backups by dropping later ones (review F5).
      for (final older in same.skip(1)) {
        if (locked()) return changed;
        if (same.any((f) => _changed.contains(f.id))) break;
        try {
          await api.trash(Node(older.id, older.name, false, older.sealedSize, null, older.rev, 0));
          changed = true;
        } on ApiError {
          // It stays beside the newer one until that is replaced.
        }
      }
    }
    return changed;
  }

  /// The phones that may drop into this vault while it is locked: each a public key and a name.
  Future<List<Map<String, dynamic>>> phones() async {
    final sealed = header?['droppers'] as String?;
    if (sealed == null) return [];
    final Object? list = jsonDecode(utf8.decode(await _open(_keys!.meta, base64.decode(sealed), 'KBV1 droppers')));
    return list is List ? list.cast<Map<String, dynamic>>() : [];
  }

  Future<void> _savePhones(List<Map<String, dynamic>> list) async {
    final next = {
      ...header!,
      'droppers': base64.encode(await _seal(_keys!.meta, utf8.encode(jsonEncode(list)), 'KBV1 droppers')),
      // Their short numbers, in the open: how a computer sees that it was taken off the list (ADR 0122).
      'dropper_ids': [for (final p in list) base64.encode(await _dropperId(base64.decode(p['key'] as String)))],
    };
    await _store(jsonEncode(next));
  }

  static Map<String, List<String>> _placesOf(List<Map<String, dynamic>> phones) => {
        for (final p in phones)
          if (p['folders'] is List) p['key'] as String: [for (final f in p['folders'] as List) if (f is String) f],
      };

  /// Whether the phone of this key is on the list: not once it was removed, nor in a vault that was started over.
  Future<bool> hasPhone(String key) async => (await phones()).any((p) => p['key'] == key);

  /// Lets this phone drop here while the vault is locked, into [places] only: the vault's folders its
  /// backed-up folders go to (review F5). What it answers is for the phone to keep.
  Future<Dropper> addPhone(String name, {List<String> places = const []}) async {
    await load();
    final made = await newDropper(_key!), d = Dropper(made.seed, made.box, of: await marksOf(header!));
    await _savePhones([...await phones(), {'key': base64.encode(await d.public()), 'name': name, 'folders': places}]);
    return d;
  }

  /// Where a phone on the list may drop, as its backed-up folders say now. Only an open vault can
  /// change it, on that phone: a folder added while the vault is locked waits until then. Answers
  /// whether anything changed.
  Future<bool> setPhonePlaces(String key, List<String> places) async {
    final list = await phones();
    final i = list.indexWhere((p) => p['key'] == key);
    if (i < 0) return false;
    final now = [...places]..sort();
    final before = list[i]['folders'] is List ? ([for (final f in list[i]['folders'] as List) '$f']..sort()) : null;
    if (before != null && before.join('\n') == now.join('\n')) return false;
    await load();
    final fresh = await phones();
    final j = fresh.indexWhere((p) => p['key'] == key);
    if (j < 0) return false;
    fresh[j] = {...fresh[j], 'folders': now};
    await _savePhones(fresh);
    return true;
  }

  /// The list as given, for tests that need a phone of an older build (no places).
  @visibleForTesting
  Future<void> replacePhones(List<Map<String, dynamic>> list) => _savePhones(list);

  /// What it dropped before stays readable; what it drops from now on is refused.
  Future<void> removePhone(String key) async {
    await load();
    await _savePhones((await phones()).where((p) => p['key'] != key).toList());
  }

  String _unique() => _randomBytes(16).map((b) => b.toRadixString(16).padLeft(2, '0')).join();

  /// Seals and uploads a file. Returns its id on the server.
  /// [picture] makes a small picture of the file while it is here unsealed (a video's frame, a
  /// PDF's first page), which is sealed beside it: the vault cannot ask the server for one.
  Future<String> add(File file, {required String name, String type = '', int? mtime, String folder = '', void Function(int sent, int total)? progress, Future<List<int>?> Function(File plain)? picture, bool Function()? cancelled, FileNetwork? net}) async {
    final sealed = File('${temp.path}/${_unique()}.kbv'), keys = _now;
    try {
      final stat = await file.stat();
      final id = await sealFile(keys, file, sealed);
      final node = await _send(keys, sealed, id, name: name, type: type, size: stat.size, mtime: mtime ?? stat.modified.millisecondsSinceEpoch, folder: folder, progress: progress, cancelled: cancelled, net: net);
      await _pictureOf(file, id, picture);
      return node;
    } finally {
      if (await sealed.exists()) await sealed.delete();
    }
  }

  /// Seals what is being moved in. Only tests put something else here, to see a wrong seal caught.
  Future<String> sealForMove(File plain, File sealed) => sealFile(_keys!, plain, sealed);

  /// Uploads a file sealed with [keys] and gives it its sealed name. Not when another vault was opened here while it went up.
  Future<String> _send(VaultKeys keys, File sealed, String id, {required String name, required String type, required int size, required int mtime, required String folder, void Function(int sent, int total)? progress, bool Function()? cancelled, FileNetwork? net}) async {
    final home = await api.mkdir(rootId, vaultFolder, existOk: true);
    final node = await api.upload(sealed, home.id, name: '${_unique()}.kbv', cancelled: cancelled, before: net?.before, progress: (sent, total) {
      net?.sent(sent);
      progress?.call(sent, total);
    });
    if (!identical(_now, keys)) throw VaultError(anewText); // [_now] says so when it is locked
    final began = this.began;
    final meta = await sealMeta(keys, {'file_id': id, 'name': name, 'type': type, 'size': size, 'mtime': mtime, if (folder.isNotEmpty) 'folder': folder});
    // Without this the file is there but has no name: worth a few tries.
    for (var tries = 1;; tries++) {
      try {
        await _name(node, meta, began);
        break;
      } on ApiError {
        if (tries == 4) rethrow;
        await api.wait(Duration(seconds: tries));
      } on VaultError {
        // Sealed for a vault that is gone it is nothing to anybody, and would only take room.
        try {
          final n = await api.node(node);
          await api.trash(n);
          await api.purge(n);
        } on ApiError {
          // It stays, without a name.
        }
        rethrow;
      }
    }
    return node;
  }

  /// Moves a file of My files in here. Nothing happens to the original until it is known that the
  /// server holds a sealed copy that opens to the same bytes: the sealed file is opened here and
  /// compared, and the server's SHA-256 of what it stored must be that file's. If not, the copy goes
  /// and the original stays. Then the original is deleted for good, as in the trash it could still
  /// be read. It goes through the trash, which is asked for the revision seen at the start, so a file
  /// changed in the meantime stays.
  ///
  /// [local] is a copy already on this phone of this very revision (kept offline, or opened before):
  /// then nothing is downloaded. What is made lives in [temp], and only for as long as this takes.
  /// [timing] is told how long each part took, to find what is slow.
  Future<void> bringIn(Node n, {String folder = '', File? local, void Function(double)? progress, void Function(MoveTiming)? timing, Future<List<int>?> Function(File plain)? picture, bool Function()? cancelled}) async {
    final place = Directory('${temp.path}/${_unique()}');
    await place.create();
    final clock = Stopwatch()..start(), took = MoveTiming(), keys = _now;
    try {
      final usable = local != null && await local.exists() && await local.length() == n.size;
      final plain = usable ? local : await api.download(n, File('${place.path}/plain'), cancelled: cancelled, progress: (got) => progress?.call(_step(0, got, n.size)));
      took.download = clock.elapsed;
      final sealed = File('${place.path}/${_unique()}.kbv'), back = File('${place.path}/back');
      final fileId = await sealForMove(plain, sealed);
      await openFile(_keys!, sealed, back, fileId: fileId, size: n.size);
      if (!await sameBytes(back, plain)) throw VaultError(_different);
      await back.delete();
      took.seal = clock.elapsed - took.download;
      final id = await _send(keys, sealed, fileId, name: n.name, type: n.mime ?? '', size: n.size, mtime: n.mtime, folder: folder, cancelled: cancelled, progress: (sent, total) => progress?.call(_step(1, sent, total)));
      took.upload = clock.elapsed - took.download - took.seal;
      await _confirmed(
        () async {
          final (theirs, _) = await api.sha256(id);
          final same = theirs == await fileSha256(sealed);
          progress?.call(1);
          return same;
        },
        undo: () async => remove(await _listed(id)),
      );
      took.check = clock.elapsed - took.download - took.seal - took.upload;
      took.downloaded = !usable;
      timing?.call(took);
      await _pictureOf(plain, fileId, picture);
      if (!identical(_now, keys)) throw VaultError(anewText); // locked meanwhile, or another one opened: the original stays
      await api.trash(n);
      await api.purge(n);
    } finally {
      if (await place.exists()) await place.delete(recursive: true);
    }
  }

  /// Moves a file out to the top of My files, the same way round: the vault's copy goes to the trash
  /// only once the server gives back the same bytes. If it does not, what was uploaded goes instead.
  Future<void> takeOut(VaultFile f, {void Function(double)? progress}) async {
    final plain = await open(f, progress: (got) => progress?.call(_step(0, got, f.sealedSize)));
    try {
      final id = await api.upload(plain, rootId, name: safeName(f.name), mtime: _date(f.meta['mtime']), progress: (sent, total) => progress?.call(_step(1, sent, total)));
      final node = await api.node(id);
      await _confirmed(
        () async => sameBytes(await api.download(node, File('${plain.path}.back'), progress: (got) => progress?.call(_step(2, got, f.size))), plain),
        undo: () => api.trash(node),
      );
      await remove(f);
    } finally {
      await plain.parent.delete(recursive: true);
    }
  }

  /// Runs the check of a move. Whatever goes wrong in it, the new copy is taken back, and that going
  /// wrong too must not hide why: the old copy is what counts, and it has not been touched.
  Future<void> _confirmed(Future<bool> Function() same, {required Future<void> Function() undo}) async {
    var good = false;
    try {
      good = await same();
      if (!good) throw VaultError(_different);
    } finally {
      if (!good) {
        try {
          await undo();
        } on Exception {
          // It stays as a second copy.
        }
      }
    }
  }

  Future<VaultFile> _listed(String id) async {
    for (final f in await list()) {
      if (f.id == id) return f;
    }
    throw VaultError(_different);
  }

  String get _different => t('The copy did not come back the same. Nothing was moved.');

  // A move has three parts of about the same size.
  double _step(int part, int done, int total) => (part + (total <= 0 ? 1 : min(done / total, 1))) / 3;

  // The server refuses a date that makes no sense, and a file must not be stuck in here for that.
  int? _date(Object? value) {
    final ms = value is num ? value.toInt() : 0;
    return ms > 0 && ms <= DateTime.now().millisecondsSinceEpoch ? ms : null;
  }

  final _feeds = <VaultFeed>{};

  /// A film to play while it arrives (K918): see [VaultFeed]. Closed by whoever asked, or when the vault
  /// locks.
  Future<VaultFeed> feed(VaultFile f) async {
    final keys = _keys;
    if (keys == null) throw VaultError('the vault is locked');
    final feed = await VaultFeed.start(api, f, keys.files);
    _feeds.add(feed);
    feed._closed.future.then((_) => _feeds.remove(feed));
    return feed;
  }

  /// Decrypts a file into [temp]. It stays there until the vault locks.
  Future<File> open(VaultFile f, {void Function(int)? progress}) async {
    final place = Directory('${temp.path}/${_unique()}');
    await place.create();
    // A random name: a file in the vault may be called anything.
    final sealed = File('${place.path}/${_unique()}.kbv');
    final plain = File('${place.path}/${safeName(f.name)}');
    try {
      await api.download(Node(f.id, f.name, false, f.sealedSize, null, f.rev, 0), sealed, progress: progress);
      await openFile(_keys!, sealed, plain, fileId: f.fileId, size: f.size, ownKey: f.ownKey);
      await sealed.delete();
      return plain;
    } catch (_) {
      await place.delete(recursive: true);
      rethrow;
    }
  }

  /// Where small pictures are kept, still sealed: a second look asks nothing of the server, and without
  /// the key they say nothing. Null: not kept.
  Directory? sealedPictures;

  /// A small picture in memory. Nothing readable stays on the disk for it, and what is kept is sealed.
  Future<Uint8List> openPicture(VaultFile small) async {
    final place = Directory('${temp.path}/${_unique()}');
    await place.create(recursive: true);
    final plain = File('${place.path}/${_unique()}');
    try {
      final kept = sealedPictures == null ? null : File('${sealedPictures!.path}/${small.id}-${small.rev}');
      var sealed = kept;
      if (kept == null || !await kept.exists()) {
        final fetched = File('${place.path}/${_unique()}.kbv');
        await api.download(Node(small.id, small.name, false, small.sealedSize, null, small.rev, 0), fetched);
        sealed = fetched;
        if (kept != null) {
          try {
            await kept.parent.create(recursive: true);
            await fetched.copy('${kept.path}.part');
            await File('${kept.path}.part').rename(kept.path);
          } on FileSystemException {
            // Only a saving: fetched again next time.
          }
        }
      }
      await openFile(_keys!, sealed!, plain, fileId: small.fileId, size: small.size, ownKey: small.ownKey);
      return await plain.readAsBytes();
    } finally {
      await place.delete(recursive: true);
    }
  }


  Future<void> addFolder(String name, String parent) async {
    final empty = File('${temp.path}/${_unique()}');
    await temp.create(recursive: true);
    await empty.writeAsBytes(const []);
    try {
      await add(empty, name: name.replaceAll('/', '_'), type: vaultFolderType, folder: parent);
    } finally {
      try {
        await empty.delete();
      } on FileSystemException {
        // The vault was locked meanwhile, and took it along.
      }
    }
  }

  /// Makes a folder and those above it, where they are not [there] yet, which knows of them from then on. Answers whether
  /// there was one to make.
  Future<bool> ensureFolder(String path, {Set<String>? there}) async {
    final known = there ?? {for (final f in await list()) if (f.isFolder && !f.implied) f.path};
    var parent = '', made = false;
    for (final part in path.split('/').where((p) => p.isNotEmpty)) {
      final here = parent.isEmpty ? part : '$parent/$part';
      if (!known.contains(here)) {
        await addFolder(part, parent);
        known.add(here);
        made = true;
      }
      parent = here;
    }
    return made;
  }

  /// Seals what comes from the phone into a folder, in place of a file of that name. It closes [data]. Answers with its id on
  /// the server. [known] and [there]: what is in the vault, and its folders, for one of many: asking anew for each of a
  /// thousand files took longer than sending them.
  Future<String> keep(UploadData data, {required String name, required String folder, int? mtime, FileNetwork? net, List<VaultFile>? known, Set<String>? there, void Function(int sent, int total)? progress, bool Function()? cancelled}) async {
    final place = Directory('${temp.path}/${_unique()}');
    await place.create(recursive: true);
    try {
      final plain = File('${place.path}/plain');
      final sink = plain.openWrite();
      final total = await data.length();
      for (var at = 0; at < total; at += chunkSize) {
        sink.add(await data.read(at, min(chunkSize, total - at)));
      }
      await sink.close();
      await ensureFolder(folder, there: there);
      final older = (known ?? await list()).where((f) => f.folder == folder && f.name == name && !f.isFolder).toList();
      final node = await add(plain, name: name, folder: folder, mtime: mtime, net: net, progress: progress, cancelled: cancelled);
      for (final f in older) {
        try {
          await remove(f);
        } on ApiError {
          // The new one is in. The older stays beside it until the next takes the place of both.
        }
        known?.remove(f);
      }
      return node;
    } finally {
      await data.close();
      await place.delete(recursive: true);
    }
  }

  /// What is in a folder, at any depth.
  static List<VaultFile> inside(List<VaultFile> all, VaultFile folder) => [
        for (final x in all)
          if (x.folder == folder.path || x.folder.startsWith('${folder.path}/')) x,
      ];

  // Of what was chosen, what does not go along with a folder chosen too.
  static List<VaultFile> _outermost(List<VaultFile> chosen) => [
        for (final f in chosen)
          if (!chosen.any((d) => d.isFolder && d.id != f.id && (f.folder == d.path || f.folder.startsWith('${d.path}/')))) f,
      ];

  /// These as they are once moved into [to], a folder with all it holds. Not into itself. Nothing is sent: [changing] does.
  List<VaultFile> moved(List<VaultFile> all, List<VaultFile> chosen, String to) {
    final out = <VaultFile>[];
    for (final f in _outermost(chosen)) {
      if (f.isFolder) {
        if (to == f.path || to.startsWith('${f.path}/')) throw VaultError(t('A folder cannot be moved into itself.'));
        final now = to.isEmpty ? f.name : '$to/${f.name}';
        out.addAll([for (final x in inside(all, f)) x.as({'folder': now + x.folder.substring(f.path.length)})]);
      }
      out.add(f.as({'folder': to}));
    }
    return out;
  }

  /// The same for a new name: a folder takes all it holds along, as they name it in their path.
  List<VaultFile> renamed(List<VaultFile> all, VaultFile f, String name) {
    if (!f.isFolder) return [f.as({'name': name})];
    final clean = name.replaceAll('/', '_'), to = f.folder.isEmpty ? clean : '${f.folder}/$clean';
    return [for (final x in inside(all, f)) x.as({'folder': to + x.folder.substring(f.path.length)}), f.as({'name': clean})];
  }

  /// What tells the server that these are so now, from [moved] or [renamed]. Sealed at once and with keys of its own, so
  /// that it may be sent when its turn comes, the vault locked by then or not. One that does not arrive is worth a few
  /// tries: half a folder moved is hard to find.
  Future<void> Function() changing(List<VaultFile> now) {
    final own = VaultKeys(const [], List.of(_keys!.meta));
    final sealing = () async {
      try {
        return [for (final f in now) if (!f.implied) (f.id, await sealMeta(own, f.meta))];
      } finally {
        own.meta.fillRange(0, own.meta.length, 0);
      }
    }();
    final alone = _mine([for (final f in now) if (!f.implied) f.id]), began = this.began;
    return () async {
      await alone;
      return eachAtOnce(await sealing, 6, ((String, String) one) async {
          for (var tries = 1;; tries++) {
            try {
              return await _name(one.$1, one.$2, began);
            } on ApiError catch (e) {
              if (tries == 4 || e.status >= 400 && e.status < 500) rethrow;
              await api.wait(Duration(seconds: tries));
            }
          }
        });
    };
  }

  /// Deletes these for good, a folder with all it holds, each with its picture: a few requests however many they are.
  /// Through the trash, which checks each revision; not left there, as in [remove]. What it answers does it, and says
  /// which stayed, and why: it needs no key, so the vault may be locked by then.
  Future<List<Refused>> Function() removing(List<VaultFile> all, List<VaultFile> chosen) {
    final going = {
      for (final f in chosen) ...{f.id: f, if (f.isFolder) for (final x in inside(all, f)) x.id: x},
    }..removeWhere((_, f) => f.implied); // it goes with what is in it
    final small = {for (final f in going.values) f.id: ?thumbs[f.fileId]}; // before the list is asked for again, or locked
    Node node(VaultFile f) => Node(f.id, f.name, false, f.sealedSize, null, f.rev, 0);
    final alone = _mine(going.keys);
    // The files first: one that stays keeps its picture.
    return () async {
    await alone;
    final files = await api.trashQuietly([for (final f in going.values) node(f)]);
    final pictures = await api.trashQuietly([for (final id in files.done) if (small[id] case final s?) node(s)]);
    for (final id in files.done) {
      if (small[id] case final s? when pictures.done.contains(s.id)) thumbs.remove(s.name);
    }
    await api.purgeMany([for (final f in [...going.values, ...small.values]) if (files.done.contains(f.id) || pictures.done.contains(f.id)) node(f)]);
    return files.refused;
    };
  }

  /// What goes after the # of a link to this file. It hands over this file's key, and no other.
  Future<String> linkTo(VaultFile f) async {
    final start = await api.readStart(Node(f.id, f.name, false, f.sealedSize, null, f.rev, 0), headerBytes);
    if (start.length < headerBytes || !_same(start.sublist(0, 4), _magic)) throw VaultError('not a vault file');
    if (base64.encode(start.sublist(4, 4 + _idBytes)) != f.fileId) throw VaultError('this file does not match its name');
    final raw = f.ownKey ?? await _open(_keys!.files, start.sublist(4 + _idBytes), 'KBV1 file key');
    return linkFragment(raw, name: f.name, type: f.meta['type'] as String? ?? '', size: f.size);
  }

  Future<void> addThumb(VaultFile f, List<int> jpeg) => _thumb(f.fileId, jpeg);

  Future<void> _thumb(String fileId, List<int> jpeg) async {
    await temp.create(recursive: true);
    final file = File('${temp.path}/${_unique()}');
    await file.writeAsBytes(jpeg);
    try {
      await add(file, name: fileId, type: vaultThumbType);
    } finally {
      await file.delete();
    }
  }

  /// A picture is a nicety: making or storing it never fails what it is of.
  Future<void> _pictureOf(File plain, String fileId, Future<List<int>?> Function(File plain)? picture) async {
    if (picture == null) return;
    try {
      final jpeg = await picture(plain);
      if (jpeg != null && jpeg.isNotEmpty) await _thumb(fileId, jpeg);
    } catch (_) {
      // It is opened whole to show it, as before.
    }
  }

  /// Deletes for good, with its picture. Through the trash, which checks the revision; not left there,
  /// where it would show among the person's files as a random name nobody can open.
  Future<void> remove(VaultFile f) async {
    final small = thumbs.remove(f.fileId);
    for (final x in [f, ?small]) {
      final n = Node(x.id, x.name, false, x.sealedSize, null, x.rev, 0);
      await api.trash(n);
      await api.purge(n);
    }
  }
}

// --- A film played while it arrives (K918) -------------------------------------

/// Plays a sealed file while it arrives. A server on this phone's own address (127.0.0.1, which other
/// phones cannot reach), at a path of 256 random bits, answers a player's requests for parts of the film
/// with the plain bytes: the sealed 1 MiB pieces they fall in are read from the server as they are asked
/// for and opened one by one, each checked as it opens. A piece that fails its check ends the answer
/// there, and nothing of it is given. A few pieces are kept in memory, nothing on the disk. It stops with
/// the viewer, and when the vault locks.
class VaultFeed {
  VaultFeed._(this._api, this._node, this._server, this._token, this._key, this._id, this._plain, this._size, this._type, this.url);
  final Api _api;
  final Node _node;
  final HttpServer _server;
  final String _token;
  final List<int> _key;
  final List<int> _id;
  final int _plain, _size; // the bytes sealed (padding too), and the film's own
  final String _type;
  final Uri url;
  final _closed = Completer<void>();
  final _pieces = <int, Uint8List>{}; // the last few opened, the newest last

  static Future<VaultFeed> start(Api api, VaultFile f, List<int> filesKey) async {
    final node = Node(f.id, f.name, false, f.sealedSize, null, f.rev, 0);
    final header = await api.readRange(node, 0, headerBytes);
    if (header.length < headerBytes || !_same(header.sublist(0, 4), _magic)) throw VaultError('not a vault file');
    final id = header.sublist(4, 4 + _idBytes);
    final plain = plainIn(f.sealedSize, f.size);
    if (base64.encode(id) != f.fileId || plain == null) throw VaultError('this file does not match its name');
    final key = List<int>.of(f.ownKey ?? await _open(filesKey, header.sublist(4 + _idBytes), 'KBV1 file key'));
    final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    final token = _randomBytes(32).map((b) => b.toRadixString(16).padLeft(2, '0')).join();
    final type = f.meta['type'] is String && (f.meta['type'] as String).contains('/') ? f.meta['type'] as String : 'application/octet-stream';
    final url = Uri(scheme: 'http', host: '127.0.0.1', port: server.port, pathSegments: [token, safeName(f.name)]);
    final feed = VaultFeed._(api, node, server, token, key, id, plain, f.size, type, url);
    server.listen(feed._serve, onError: (_) {});
    return feed;
  }

  Future<void> close() async {
    if (_closed.isCompleted) return;
    _closed.complete();
    _pieces.clear();
    _key.fillRange(0, _key.length, 0);
    await _server.close(force: true);
  }

  bool _isOurs(String asked) {
    if (asked.length != _token.length) return false;
    var differ = 0;
    for (var i = 0; i < asked.length; i++) {
      differ |= asked.codeUnitAt(i) ^ _token.codeUnitAt(i);
    }
    return differ == 0;
  }

  Future<Uint8List> _piece(int i) async {
    if (_pieces.remove(i) case final kept?) return _pieces[i] = kept;
    final count = _chunksOf(_plain), last = i == count - 1;
    final length = (last ? _plain - i * chunkSize : chunkSize) + _tag;
    final sealed = await _api.readRange(_node, headerBytes + i * (chunkSize + _tag), length);
    if (sealed.length != length) throw VaultError('this file does not match its name');
    final end = length - _tag;
    final box = SecretBox(sealed.sublist(0, end), nonce: _chunkNonce(i, last), mac: Mac(sealed.sublist(end)));
    final opened = await _decrypt(box, SecretKey(_key), _chunkData(_id, i, last));
    if (_closed.isCompleted) throw VaultError('closed');
    _pieces[i] = opened;
    if (_pieces.length > 4) _pieces.remove(_pieces.keys.first);
    return opened;
  }

  Future<void> _serve(HttpRequest r) async {
    final res = r.response;
    try {
      final parts = r.uri.pathSegments;
      if (parts.isEmpty || !_isOurs(parts.first) || (r.method != 'GET' && r.method != 'HEAD')) {
        res.statusCode = HttpStatus.notFound;
        return await res.close();
      }
      var start = 0, end = _size - 1;
      final range = r.headers.value(HttpHeaders.rangeHeader);
      if (range != null) {
        final m = RegExp(r'^bytes=(\d*)-(\d*)$').firstMatch(range.trim());
        if (m == null || (m[1]!.isEmpty && m[2]!.isEmpty)) return await _refuse(res);
        if (m[1]!.isEmpty) {
          start = max(0, _size - int.parse(m[2]!));
        } else {
          start = int.parse(m[1]!);
          if (m[2]!.isNotEmpty) end = min(end, int.parse(m[2]!));
        }
        if (start >= _size || start > end) return await _refuse(res);
      }
      res.statusCode = range == null ? HttpStatus.ok : HttpStatus.partialContent;
      res.headers
        ..set(HttpHeaders.acceptRangesHeader, 'bytes')
        ..set(HttpHeaders.contentTypeHeader, _type)
        ..contentLength = _size == 0 ? 0 : end - start + 1;
      if (range != null) res.headers.set(HttpHeaders.contentRangeHeader, 'bytes $start-$end/$_size');
      if (r.method == 'HEAD' || _size == 0) return await res.close();
      for (var at = start; at <= end;) {
        final i = at ~/ chunkSize, piece = await _piece(i);
        final to = min(piece.length, end - i * chunkSize + 1);
        res.add(piece.sublist(at - i * chunkSize, to));
        await res.flush();
        at = i * chunkSize + to;
      }
      await res.close();
    } catch (_) {
      // A piece that did not open, a server gone, a player that went away: the answer ends here, short of
      // what it said, and the player knows it is broken.
      try {
        (await res.detachSocket(writeHeaders: false)).destroy();
      } catch (_) {}
    }
  }

  Future<void> _refuse(HttpResponse res) async {
    res.statusCode = HttpStatus.requestedRangeNotSatisfiable;
    res.headers.set(HttpHeaders.contentRangeHeader, 'bytes */$_size');
    await res.close();
  }
}
