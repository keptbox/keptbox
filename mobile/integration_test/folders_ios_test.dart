// keptbox_folders through the real channel on iOS (K1795): a folder kept as if chosen in Files (a debug-only
// hook, as the picker cannot be driven from here), listed, read, hashed and deleted from, and the phone's own
// answers. Run on a simulator:
//   flutter test integration_test/folders_ios_test.dart -d <simulator id>
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:integration_test/integration_test.dart';
import 'package:keptbox_folders/keptbox_folders.dart';

const channel = MethodChannel('keptbox/folders');

void main() {
  IntegrationTestWidgetsFlutterBinding.ensureInitialized();
  if (!Platform.isIOS) return;

  late Directory dir;
  setUp(() async {
    dir = await Directory.systemTemp.createTemp('chosen');
    await File('${dir.path}/a.txt').writeAsString('abc');
    await Directory('${dir.path}/Sub').create();
    await File('${dir.path}/Sub/b.bin').writeAsBytes(List.filled(300000, 7));
  });
  tearDown(() => dir.delete(recursive: true));

  Future<String> keep() async => ((await channel.invokeMapMethod<String, dynamic>('keepForTest', {'path': dir.path}))!)['uri'] as String;

  testWidgets('a folder: listed, read in parts, hashed, a file deleted', (tester) async {
    final uri = await keep();
    expect(uri, startsWith('ios-folder:'));
    final list = await Folders.list(uri, counted: (_) {}, stop: () => false);
    expect([for (final e in list) e.path]..sort(), ['Sub/b.bin', 'a.txt']);
    final b = list.firstWhere((e) => e.path == 'Sub/b.bin');
    expect(b.size, 300000);
    expect(b.mtime, greaterThan(DateTime(2026).millisecondsSinceEpoch));

    final o = await Folders.open(uri, b.id);
    expect(o.size, 300000);
    final parts = [await Folders.read(o.key, 0, 262144), await Folders.read(o.key, 262144, 262144)];
    expect(parts.map((p) => p.length), [262144, 37856]);
    await Folders.close(o.key);

    expect(await Folders.sha256(uri, 'a.txt'), 'ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad' /* SHA-256 of abc */);
    expect(await Folders.canDelete(uri), isTrue);
    expect(await Folders.delete(uri, 'a.txt'), isTrue);
    expect(File('${dir.path}/a.txt').existsSync(), isFalse);
    expect(File('${dir.path}/Sub/b.bin').existsSync(), isTrue);
    await expectLater(Folders.sha256(uri, '../a.txt'), throwsA(isA<PlatformException>().having((e) => e.code, 'code', 'folders')));

    await Folders.forget(uri);
    await expectLater(Folders.list(uri), throwsA(isA<PlatformException>().having((e) => e.code, 'code', 'folders')));
  });

  testWidgets('the phone: heat, charging, its state, the photo library, and what is Android\'s alone', (tester) async {
    final heat = await Folders.heat();
    expect(heat.level, inInclusiveRange(0, 2));
    expect(await Folders.isCharging(), isA<bool>());
    final state = await Folders.phoneState();
    expect(state['system'], startsWith('iOS '));
    expect(state['battery'], isA<int>());
    expect(await Folders.canReadPhotos(), isA<bool>());
    expect(await Folders.findPhotos([('none.jpg', 1)]), isEmpty);
    expect(await Folders.findPhoto('none.jpg', 1), isNull);
    expect(await Folders.photoPath('x'), isNull);
    // With a photo put in the library beforehand and access given (KEPT_PHOTO=name|size), it is found by both.
    const photo = String.fromEnvironment('KEPT_PHOTO');
    if (photo.isNotEmpty) {
      final [name, size] = photo.split('|');
      expect((await Folders.phoneState())['photos'], 'all');
      expect(await Folders.canReadPhotos(), isTrue);
      final found = await Folders.findPhotos([(name, int.parse(size)), (name, int.parse(size) + 1)]);
      expect(found.keys, ['$name|$size'], reason: 'by name and size, not by name alone');
      expect(await Folders.findPhoto(name, int.parse(size)), found['$name|$size']);
    }
    // The app's own channel: the half minute after leaving the app is asked for and given back, by transfers
    // and the backup apart (ADR 0088); what iOS does not have yet is "not implemented" (K1801).
    const platform = MethodChannel('keptbox/platform');
    await platform.invokeMethod('keepWorking', {'on': true, 'for': 'backup'});
    await platform.invokeMethod('keepWorking', {'on': true});
    await platform.invokeMethod('keepWorking', {'on': false, 'for': 'backup'});
    await platform.invokeMethod('keepWorking', {'on': false});
    await expectLater(platform.invokeMethod('lockAvailable'), throwsA(isA<MissingPluginException>()));
    // Android's alone: answered "not here", without a throw.
    await Folders.arm(watch: true, waitWifi: false, instant: true);
    await Folders.disarm();
    await Folders.runStarts();
    await Folders.tidyChannels();
    await Folders.askExactAlarms();
    await Folders.hideReadyNotification();
  });
}
