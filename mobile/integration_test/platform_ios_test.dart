// The app's own channel on iOS (ios/Runner): what can be tried without a person. What asks one (sharing, printing, choosing a place,
// Face ID) is tried by hand.
//   flutter test integration_test/platform_ios_test.dart -d <simulator>
import 'dart:convert';
import 'dart:io';

import 'package:cryptography/cryptography.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:integration_test/integration_test.dart';
import 'package:keptbox/share_in.dart' show platform;
import 'package:path_provider/path_provider.dart';

// One red point.
final png = base64.decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8DwHwAFBQIAX8jx0gAAAABJRU5ErkJggg==');

Future<String> sha(List<int> bytes) async => [for (final b in (await Sha256().hash(bytes)).bytes) b.toRadixString(16).padLeft(2, '0')].join();

void main() {
  IntegrationTestWidgetsFlutterBinding.ensureInitialized();
  late Directory temp;
  setUp(() async => temp = await (await getTemporaryDirectory()).createTemp('platform'));
  tearDown(() => temp.delete(recursive: true));

  testWidgets('a file saved on the phone: kept, never over another, found again, copied, deleted', (tester) async {
    final bytes = List.generate(3 << 20, (i) => i * 7 % 251);
    final from = await File('${temp.path}/x').writeAsBytes(bytes);
    Future<String> save(String name) async => (await platform.invokeMethod<String>('saveToDownloads', {'path': from.path, 'name': name, 'mime': null}))!;
    final one = await save('Şarkı ğü.bin');
    final two = await save('Şarkı ğü.bin');
    expect(two, isNot(one));
    // iOS moves the app's folder with every update: a place that is kept may not say where that is today.
    expect(one, isNot(contains('/Containers/')));
    final at = (await platform.invokeMethod<String>('savedFile', {'at': one}))!;
    expect(at, endsWith('Şarkı ğü.bin'));
    expect(await sha(await File(at).readAsBytes()), await sha(bytes));
    final copy = '${temp.path}/copy.part';
    expect(await platform.invokeMethod<String>('copySavedForShare', {'at': one, 'path': copy, 'size': bytes.length}), await sha(bytes));
    expect(await File(copy).length(), bytes.length);
    await expectLater(platform.invokeMethod<String>('copySavedForShare', {'at': one, 'path': copy, 'size': 5}), throwsA(isA<PlatformException>()));
    await platform.invokeMethod('deleteSaved', {'at': one});
    expect(await platform.invokeMethod<String>('savedFile', {'at': one}), isNull);
    expect(await platform.invokeMethod<bool>('openSaved', {'at': one, 'mime': null}), false);
    expect(await platform.invokeMethod<String>('savedFile', {'at': two}), isNotNull);
    await platform.invokeMethod('deleteSaved', {'at': two});
  });

  testWidgets('no name and no place leads out of the folder for what is saved', (tester) async {
    final from = await File('${temp.path}/x').writeAsString('x');
    final at = (await platform.invokeMethod<String>('saveToDownloads', {'path': from.path, 'name': '../../out.txt', 'mime': null}))!;
    final file = (await platform.invokeMethod<String>('savedFile', {'at': at}))!;
    expect(file, contains('/Documents/'));
    expect(file.split('/'), isNot(contains('..')));
    await platform.invokeMethod('deleteSaved', {'at': at});
    final secret = File('${(await getApplicationSupportDirectory()).path}/secret.txt');
    await secret.writeAsString('s');
    for (final place in ['kept-saved:../Library/Application Support/secret.txt', secret.path, 'file://${secret.path}', '']) {
      expect(await platform.invokeMethod<String>('savedFile', {'at': place}), isNull, reason: place);
      await platform.invokeMethod('deleteSaved', {'at': place});
    }
    expect(await secret.exists(), true);
    await secret.delete();
  });

  testWidgets('a folder chosen on the phone: folders and files go into it, never over another', (tester) async {
    // The chooser gives such a place; here one is made for a folder of the app's own.
    final folder = (await platform.invokeMethod<String>('placeForTest', {'path': temp.path}))!;
    final from = await File('${temp.path}/x').writeAsString('içerik');
    final inside = (await platform.invokeMethod<String>('makeFolderIn', {'folder': folder, 'name': 'Düğün'}))!;
    final a = (await platform.invokeMethod<String>('copyInto', {'path': from.path, 'folder': inside, 'name': 'a.txt', 'mime': 'text/plain'}))!;
    final b = (await platform.invokeMethod<String>('copyInto', {'path': from.path, 'folder': inside, 'name': 'a.txt', 'mime': 'text/plain'}))!;
    expect(a, isNot(b));
    expect(Directory('${temp.path}/Düğün').listSync().length, 2);
    final read = (await platform.invokeMethod<String>('savedFile', {'at': a}))!;
    expect(await File(read).readAsString(), 'içerik');
    await platform.invokeMethod('deleteSaved', {'at': a});
    expect(Directory('${temp.path}/Düğün').listSync().length, 1);
  });

  testWidgets('pictures: made a JPEG, the small one of a saved file, nothing from what is no video', (tester) async {
    final jpeg = (await platform.invokeMethod<Uint8List>('toJpeg', {'png': png}))!;
    expect(jpeg.sublist(0, 2), [0xff, 0xd8]);
    expect(await platform.invokeMethod<Uint8List>('toJpeg', {'png': Uint8List.fromList([1, 2, 3])}), isNull);
    final from = await File('${temp.path}/x').writeAsBytes(png);
    final at = (await platform.invokeMethod<String>('saveToDownloads', {'path': from.path, 'name': 'dot.png', 'mime': 'image/png'}))!;
    final small = await platform.invokeMethod<Uint8List>('savedThumbnail', {'at': at});
    expect(small!.sublist(0, 2), [0xff, 0xd8]);
    await platform.invokeMethod('deleteSaved', {'at': at});
    expect(await platform.invokeMethod<Uint8List>('videoFrameFile', {'path': from.path}), isNull);
    expect(await platform.invokeMethod<bool>('hasVideo', {'url': null, 'path': from.path, 'headers': null}), false);
  });

  testWidgets('the phone: its name, a file\'s checksum, only the web in the browser', (tester) async {
    expect(await platform.invokeMethod<String>('deviceName'), matches(RegExp(r'^KeptBox iOS \(.+; iOS \d+')));
    final from = await File('${temp.path}/x').writeAsBytes(List.generate(5 << 20, (i) => i % 256));
    expect(await platform.invokeMethod<String>('sha256File', {'path': from.path}), await sha(await from.readAsBytes()));
    expect(await platform.invokeMethod<bool>('openBrowser', 'javascript:alert(1)'), false);
    await platform.invokeMethod('keepAwake', true);
    await platform.invokeMethod('keepAwake', false);
    await platform.invokeMethod('secureScreen', true);
    await platform.invokeMethod('secureScreen', false);
  });

  testWidgets('a folder is kept out of the phone\'s backups', (tester) async {
    expect(await platform.invokeMethod<bool>('keepOutOfBackup', temp.path), isTrue);
    expect(platform.invokeMethod<bool>('keepOutOfBackup', '${temp.path}/none'), throwsA(isA<PlatformException>()));
  });

  testWidgets('the locks: nothing opens with a key that is not there', (tester) async {
    final lock = await platform.invokeMethod<bool>('hasScreenLock');
    expect(lock, isNotNull);
    await platform.invokeMethod('lockForget');
    final junk = {'iv': Uint8List(12), 'sealed': Uint8List(40), 'passed': false, 'title': 't', 'subtitle': 's', 'cancel': 'c'};
    await expectLater(platform.invokeMethod('lockOpen', junk), throwsA(isA<PlatformException>().having((e) => e.message, 'message', 'gone')));
    if (lock == false) {
      await expectLater(platform.invokeMethod('lockedOpen', junk), throwsA(isA<PlatformException>().having((e) => e.message, 'message', 'no screen lock')));
      await expectLater(platform.invokeMethod('lockedSeal', {...junk, 'key': Uint8List(32)}), throwsA(isA<PlatformException>()));
      expect(await platform.invokeMethod<bool>('askIdentity', junk), true); // a phone without a lock of its own, as on Android
    }
  });
}
