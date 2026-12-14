import 'dart:io';

import 'package:flutter/services.dart';

import 'share_in.dart' show platform;
import 'vault.dart';

/// The phone's own AES, through android/.../VaultCipher.kt.
class NativeCipher implements VaultCipher {
  @override
  Future<void> seal(String from, String to, List<int> key, List<int> fileId, int size, {int? padded}) => _call('vaultSeal', from, to, key, fileId, size, 0, padded: padded);

  @override
  Future<void> open(String from, String to, List<int> key, List<int> fileId, int size, {int skip = 0}) => _call('vaultOpen', from, to, key, fileId, size, skip);

  Future<void> _call(String method, String from, String to, List<int> key, List<int> fileId, int size, int skip, {int? padded}) async {
    try {
      await platform.invokeMethod(method, {'from': from, 'to': to, 'key': Uint8List.fromList(key), 'id': Uint8List.fromList(fileId), 'size': size, 'skip': skip, 'padded': padded ?? size});
    } on PlatformException catch (e) {
      throw VaultError('this file could not be opened: ${e.code}');
    }
  }
}

/// The phone's own SHA-256 (it has hardware help); Dart's if that fails. A wrong answer could only
/// make a move into the vault stop, never let one through: it must match the server's.
Future<String> nativeSha256(File f) async {
  try {
    final hex = await platform.invokeMethod<String>('sha256File', {'path': f.path});
    if (hex != null && hex.length == 64) return hex;
  } on PlatformException {
    // The slower way below.
  } on MissingPluginException {
    // Not on a phone.
  }
  return dartSha256(f);
}
