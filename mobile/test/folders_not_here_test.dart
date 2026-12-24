// keptbox_folders on a phone whose side has none of its calls (iOS until K1795): every call answers
// "not here" instead of failing with MissingPluginException, and calls that would hand back a folder's
// contents say so plainly rather than make up an empty folder.
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox_folders/keptbox_folders.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  // No handler on the channel: what a phone without the plugin's native side gives.
  setUp(() => TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(const MethodChannel('keptbox/folders'), null));

  test('calls with a neutral answer give it', () async {
    expect(await Folders.pick(), isNull);
    expect(await Folders.canDelete('u'), isFalse);
    expect(await Folders.allowDelete('u'), isFalse);
    expect(await Folders.delete('u', 'i'), isFalse);
    final h = await Folders.heat();
    expect(h.level, 0);
    expect(await Folders.isCharging(), isTrue);
    expect(await Folders.findPhoto('a.jpg', 3), isNull);
    expect(await Folders.findPhotos([('a.jpg', 3)]), isEmpty);
    expect(await Folders.photoPath('1'), isNull);
    expect(await Folders.canReadPhotos(), isFalse);
    expect(await Folders.phoneState(), isEmpty);
    await Folders.runStarts();
    await Folders.tidyChannels();
    await Folders.close('k');
    await Folders.arm(watch: true, waitWifi: false, instant: false);
    await Folders.disarm();
    await Folders.hideReadyNotification();
    await Folders.askExactAlarms();
    await Folders.forget('u');
  });

  test('calls that hand back a folder\'s contents say not here, never an empty folder', () async {
    final notHereError = isA<PlatformException>().having((e) => e.code, 'code', notHere);
    await expectLater(Folders.list('u'), throwsA(notHereError));
    await expectLater(Folders.list('u', counted: (_) {}, stop: () => false), throwsA(notHereError));
    await expectLater(Folders.open('u', 'i'), throwsA(notHereError));
    await expectLater(Folders.read('k', 0, 10), throwsA(notHereError));
    await expectLater(Folders.sha256('u', 'i'), throwsA(notHereError));
    await expectLater(Folders.documentUri('u', 'i'), throwsA(notHereError));
  });

  test('a phone that has the call still gets its answer', () async {
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(const MethodChannel('keptbox/folders'), (call) async {
      if (call.method == 'list') return [{'id': '1', 'path': 'a.jpg', 'size': 3, 'mtime': 9}];
      if (call.method == 'canDelete') return true;
      return null;
    });
    final got = await Folders.list('u');
    expect(got.single.path, 'a.jpg');
    expect(await Folders.canDelete('u'), isTrue);
  });
}
