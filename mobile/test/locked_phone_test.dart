import 'dart:convert';
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/locked_phone.dart';
import 'package:keptbox/screens/locked.dart' show galleryOnDisk, intoGallery;

import 'locked_test.dart' show sumOf;

// The photos of the locked folder that are on this phone alone (ADR 0064): the only copy there is.

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  late Directory dir;
  late LockedPhone phone;
  LockedPhone again() => LockedPhone()..place = () async => dir;

  setUp(() {
    dir = Directory.systemTemp.createTempSync('locked-phone');
    phone = again();
  });
  tearDown(() => dir.deleteSync(recursive: true));

  File source(List<int> bytes) => File('${dir.path}/gallery.mp4')..writeAsBytesSync(bytes);
  Future<LockedCopy> put(List<int> bytes, {String name = 'film.mp4', String account = 'ada', LockedPhone? to, bool Function()? stop}) =>
      (to ?? phone).put(account, source(bytes), name: name, mime: 'video/mp4', mtime: 5, asset: '9', dest: 'Camera', video: true, path: 'DCIM/Camera/', durationMs: 65000, picture: Uint8List.fromList([4]), details: {'width': 3}, stop: stop);
  List<String> files() => [for (final f in dir.listSync(recursive: true)) if (f is File && f.path.contains('locked-files')) f.uri.pathSegments.last]..sort();

  test('is there whole, with all that is known of it, also after the app was gone', () async {
    final bytes = List.generate(5 << 20, (i) => i % 251);
    final seen = <int>[];
    final c = await phone.put('ada', source(bytes), name: 'film.mp4', mime: 'video/mp4', mtime: 5, asset: '9', dest: 'Camera', video: true, path: 'DCIM/Camera/', durationMs: 65000, picture: Uint8List.fromList([4]), details: {'width': 3}, progress: seen.add);
    expect((seen.first, seen.last), (4 << 20, 5 << 20));
    for (final x in [c, (await again().of('ada')).single]) {
      expect(await x.file.readAsBytes(), bytes);
      expect((x.name, x.mime, x.size, x.mtime, x.durationMs, x.locked), ('film.mp4', 'video/mp4', 5 << 20, 5, 65000, true));
      expect((x.sha256, x.asset, x.path, x.dest, x.video, x.details['width']), (sumOf(bytes), '9', 'DCIM/Camera/', 'Camera', true, 3));
      expect(await x.picture!.readAsBytes(), [4]);
      expect((x.wanted, x.node), (false, null));
    }
    expect(await phone.holds(c.id), isTrue);
    expect(await again().holds(c.id, size: 5 << 20), isTrue);
    expect(await again().holds(c.id, size: 5), isFalse);
    expect(await again().holds('phone-locked:other'), isFalse);
    expect(await again().holds('some-server-file'), isFalse);
  });

  test('is kept out of a phone\'s backups before anything is in it', () async {
    final asked = <(String, bool)>[];
    phone.keepOutOfBackup = (path) async => asked.add((path, Directory(path).existsSync() && files().isEmpty));
    await put([1, 2]);
    expect(asked, [('${dir.path}/locked-files', true)]);
  });

  test('one account does not see another\'s, whatever it is called', () async {
    await put([1], account: '../ada');
    expect(await phone.of('ada'), isEmpty);
    expect((await again().of('../ada')).single.size, 1);
    expect(files().length, 3, reason: 'all of it inside the folder');
  });

  test('cut off anywhere, nothing half is left and nothing whole is lost', () async {
    await expectLater(put([1, 2, 3], stop: () => true), throwsA(isA<Cancelled>()));
    expect(files(), isEmpty);
    expect(await phone.of('ada'), isEmpty);

    // The power went: what lies there is what each moment leaves.
    final c = await put([1, 2, 3]);
    File('${c.dir}/aa.part').writeAsBytesSync([1]);
    File('${c.dir}/bb.part').writeAsBytesSync([1]);
    File('${c.dir}/bb.json').writeAsStringSync('{}');
    File('${c.dir}/bb.thumb').writeAsStringSync('x');
    File('${c.dir}/${c.key}.new').writeAsStringSync('half');
    expect((await again().of('ada')).single.id, c.id);
    expect(files(), containsAll(['${c.key}.json', '${c.key}.mp4', '${c.key}.thumb']));
    expect(files().where((f) => f.startsWith('aa.') || f.startsWith('bb.')), isEmpty);
  });

  test('a note that is broken or gone does not take the file with it', () async {
    final a = await put([1, 2, 3]), b = await put([4]);
    File('${a.dir}/${a.key}.json').writeAsStringSync('{"name": ');
    File('${b.dir}/${b.key}.json').deleteSync();
    final now = {for (final c in await again().of('ada')) c.key: c};
    expect(now.keys.toSet(), {a.key, b.key});
    expect((now[a.key]!.sha256, now[a.key]!.video, now[a.key]!.mime), (sumOf([1, 2, 3]), true, 'video/mp4'));
    expect(await now[b.key]!.file.readAsBytes(), [4]);
    // What is asked of it then is written down again.
    await phone.note(b, wanted: ('root',));
    expect((await again().of('ada')).firstWhere((c) => c.key == b.key).wanted, isTrue);
  });

  test('a name can be anything', () async {
    for (final name in ['../../x.mp4', 'no end', 'a.json', 'b.part', 'c.thumb', 'd.new', 'é.JPG', 'x.a/b', '']) {
      final c = await put([1], name: name);
      expect((await again().of('ada')).firstWhere((x) => x.id == c.id).name, name);
      expect(c.file.parent.path, c.dir);
      expect(c.file.existsSync(), isTrue);
    }
  });

  test('a disk that takes no more is said, and leaves nothing', () async {
    final c = await put([1]);
    Directory(c.dir).listSync().forEach((f) => f.deleteSync());
    Process.runSync('chmod', ['500', c.dir]);
    addTearDown(() => Process.runSync('chmod', ['700', c.dir]));
    await expectLater(put([1, 2]), throwsA(isA<FileSystemException>()));
    expect(files(), isEmpty);
  });

  test('the power gone before its last name was on the disk: whole as it is, it is kept', () async {
    final c = await put([1, 2, 3]), d = await put([4, 5]), e = await put([6]);
    final names = File('${c.dir}/${c.key}.json');
    c.file.renameSync('${c.dir}/${c.key}.part');
    names.renameSync('${c.dir}/${c.key}.new'); // nor that of its note
    d.file.renameSync('${d.dir}/${d.key}.part');
    e.file.renameSync('${e.dir}/${e.key}.part');
    File('${e.dir}/${e.key}.part').writeAsBytesSync([7]); // not what its note says: cut off half way
    final now = {for (final x in await again().of('ada')) x.key: x};
    expect(now.keys.toSet(), {c.key, d.key});
    expect(await now[c.key]!.file.readAsBytes(), [1, 2, 3]);
    expect((now[c.key]!.name, now[c.key]!.sha256), ('film.mp4', sumOf([1, 2, 3])));
    expect((await again().of('ada')).length, 2);
    expect(files().where((f) => f.endsWith('.part') || f.endsWith('.new') || f.startsWith(e.key)), isEmpty);
  });

  test('a disk that could not be read once is read again', () async {
    final c = await put([1]);
    var fails = true;
    final other = LockedPhone()..place = () async => fails ? throw const FileSystemException('not now') : dir;
    await expectLater(other.of('ada'), throwsA(isA<FileSystemException>()));
    fails = false;
    expect((await other.of('ada')).single.id, c.id);
  });

  test('one whose file is gone already can be removed all the same', () async {
    final c = await put([1]);
    c.file.deleteSync();
    await phone.remove(c);
    expect(await phone.of('ada'), isEmpty);
    expect(files(), isEmpty);
  });

  test('what is noted stays noted; what is removed is gone, and is not brought back by a note', () async {
    var told = 0;
    phone.addListener(() => told++);
    final c = await put([1, 2]);
    await phone.note(c, wanted: ('root',));
    await phone.note(c, place: ('/u/1',));
    expect(told, 2);
    var x = (await again().of('ada')).single;
    expect((x.wanted, x.place, x.node), (true, '/u/1', null));
    await phone.note(c, wanted: (null,), place: (null,), node: ('n1',));
    x = (await again().of('ada')).single;
    expect((x.wanted, x.place, x.node), (false, null, 'n1'));
    await phone.remove(c);
    expect(files(), isEmpty);
    expect(await phone.of('ada'), isEmpty);
    expect(await phone.holds(c.id), isFalse);
    await phone.note(c, wanted: ('root',));
    expect(files(), isEmpty);
    expect(jsonEncode(await again().of('ada')), '[]');
  });

  test('goes back into the gallery with its own date, not the day it was taken out', () async {
    const gallery = MethodChannel('com.fluttercandies/photo_manager'), own = MethodChannel('keptbox/platform');
    final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger, calls = <MethodCall>[];
    addTearDown(() {
      messenger.setMockMethodCallHandler(gallery, null);
      messenger.setMockMethodCallHandler(own, null);
    });
    final date = DateTime(2024, 10, 6, 12).millisecondsSinceEpoch;
    final c = await phone.put('ada', source([1, 2]), name: 'film.mp4', mime: 'video/mp4', mtime: date, asset: '9', dest: 'Camera', video: true, path: 'DCIM/Camera/');
    for (final answer in [() => true, () => false, () => throw PlatformException(code: 'no')]) {
      calls.clear();
      messenger.setMockMethodCallHandler(gallery, (call) async {
        calls.add(call);
        return call.method == 'saveVideo' ? {'id': '31', 'type': 2, 'width': 1, 'height': 1, 'duration': 2} : null;
      });
      messenger.setMockMethodCallHandler(own, (call) async {
        calls.add(call);
        return answer();
      });
      expect(await intoGallery(c), '31'); // a phone that will not have the date still has the film
      final dated = calls.singleWhere((x) => x.method == 'mediaDated').arguments as Map;
      expect((dated['asset'], dated['mtime']), ('31', date));
      expect(calls.where((x) => x.method == 'saveVideo'), hasLength(1));
    }
    // Whether the gallery's file is on the disk: asked of the phone, and no answer is a no.
    for (final (answer, said) in [(() => true, true), (() => false, false), (() => null, false), (() => throw PlatformException(code: 'no'), false)]) {
      calls.clear();
      messenger.setMockMethodCallHandler(own, (call) async {
        calls.add(call);
        return answer();
      });
      expect(await galleryOnDisk('31', video: true), said);
      final asked = calls.single.arguments as Map;
      expect((calls.single.method, asked['asset'], asked['video']), ('mediaSynced', '31', true));
    }
  });
}
