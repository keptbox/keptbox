// Writes what the web's tests open: flutter test tool/make_drop_fixture_test.dart
import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/vault.dart';

void main() {
  test('a file dropped by the app, for the fixture vault', () async {
    final fixture = jsonDecode(File('test/fixtures/vault/vault.json').readAsStringSync()) as Map<String, dynamic>;
    final vaultKey = await unlockWithRecovery(fixture['header'], fixture['recovery']);
    final d = await newDropper(vaultKey);
    const text = 'Dropped by the phone, özel harflerle, while the vault was locked.\n';
    final dir = await Directory.systemTemp.createTemp('drop');
    final plain = File('${dir.path}/plain')..writeAsStringSync(text);
    final made = await sealForDrop(plain, File('test/fixtures/vault/dropped.kbv'));
    final size = plain.lengthSync();
    final meta = await sealDropped(d, {'file_id': made.fileId, 'name': 'dropped özel.txt', 'type': '', 'size': size, 'mtime': 1700000000000, 'folder': 'Backups/Signal', 'file_key': base64.encode(made.key)});
    File('test/fixtures/vault/dropped.json').writeAsStringSync(jsonEncode({'meta': meta, 'phone': base64.encode(await d.public()), 'box': base64.encode(await dropBoxPublic(vaultKey)), 'name': 'dropped özel.txt', 'text': text}));
    await dir.delete(recursive: true);
  });
}
