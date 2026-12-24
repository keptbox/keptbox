import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/local_copy.dart';
import 'package:keptbox/offline.dart';
import 'package:keptbox/phone_copies.dart';

void main() {
  late Directory dir;
  late PhoneCopies copies;
  late Map<String, File> assets; // what the phone has, by its number
  late List<String> asked;

  setUp(() async {
    dir = await Directory.systemTemp.createTemp('copies');
    assets = {};
    asked = [];
    copies = PhoneCopies()
      ..place = (() async => dir)
      ..open = ((a) async => assets[a])
      ..find = (name, size) async {
        asked.add(name);
        for (final e in assets.entries) {
          if (e.value.path.endsWith('/$name') && e.value.lengthSync() == size) return e.key;
        }
        return null;
      };
  });
  tearDown(() => dir.delete(recursive: true));

  Future<File> photo(String name, int size) => File('${dir.path}/$name').writeAsBytes(List.filled(size, 1));
  Node node(String id, String name, int size) => Node.fromJson({'id': id, 'name': name, 'kind': 'file', 'size': size, 'rev': 1, 'mtime': 0, 'mime': 'image/jpeg'});

  test('a photo a backup sent opens from the phone, and is not looked for', () async {
    assets['7'] = await photo('a.jpg', 10);
    await copies.note('n1', '7');
    expect((await copies.fileOf(node('n1', 'a.jpg', 10)))?.path, assets['7']!.path);
    expect(asked, isEmpty);
  });

  test('what the backup in the background wrote is seen, and not written over', () async {
    await copies.note('mine', '1');
    final background = PhoneCopies()..place = (() async => dir);
    await background.note('its', '2'); // within the same second
    expect((await copies.knownAsset('its'), await copies.knownAsset('mine')), ('2', '1'));
    await background.noteAll({'more': '3'});
    await copies.note('last', '4');
    expect(await background.knownIds(), {'mine', 'its', 'more', 'last'});
    expect(await (PhoneCopies()..place = (() async => dir)).knownIds(), {'mine', 'its', 'more', 'last'});
    await copies.forget(); // signed out
    expect(await background.knownIds(), isEmpty);
    expect([for (final f in dir.listSync()) f.path.split('/').last], isNot(contains(contains('.new'))));
  });

  test('two that write at once lose nothing', () async {
    await Future.wait([for (var i = 0; i < 20; i++) copies.note('n$i', 'a$i')]);
    expect(await (PhoneCopies()..place = (() async => dir)).knownIds(), hasLength(20));
  });

  test('durable receipts exclude viewer guesses and remember a trashed copy', () async {
    await copies.noteAll({'guess': '12'});
    await copies.writeReceipts({'backed': (asset: '13', size: 10)});
    final otherProcess = PhoneCopies()..place = (() async => dir);
    expect(await otherProcess.receipts({}), {'backed': (asset: '13', size: 10)});
    await otherProcess.writeReceipts({'backed': null});
    expect(await copies.receipts({'backed': (asset: '13', size: 10)}), isEmpty);
    expect(await copies.receipts({}, keepTrashed: true), {'backed': (asset: '13', size: 10)});
    await otherProcess.writeReceipts({'backed': (asset: '13', size: 10)});
    expect(await copies.receipts({}), {'backed': (asset: '13', size: 10)});
    await copies.forget();
    expect(await otherProcess.receipts({}), isEmpty);
  });

  test('one from before is found by name and size once, and then remembered', () async {
    assets['8'] = await photo('b.jpg', 20);
    expect(await copies.fileOf(node('n2', 'b.jpg', 20)), isNotNull);
    expect(await copies.fileOf(node('n2', 'b.jpg', 20)), isNotNull);
    expect(asked, ['b.jpg']);
    final again = PhoneCopies()
      ..place = (() async => dir)
      ..open = ((a) async => assets[a])
      ..find = (n, s) async => throw StateError('should be remembered');
    expect(await again.fileOf(node('n2', 'b.jpg', 20)), isNotNull, reason: 'kept on disk');
  });

  test('not on the phone, or not the same size: the server\'s, and asked only once', () async {
    assets['9'] = await photo('c.jpg', 30);
    expect(await copies.fileOf(node('n3', 'c.jpg', 31)), isNull);
    expect(await copies.fileOf(node('n3', 'c.jpg', 31)), isNull);
    expect(asked, ['c.jpg']);
  });

  test('a phone photo changed since it was sent is not shown for the server\'s', () async {
    assets['7'] = await photo('d.jpg', 10);
    await copies.note('n4', '7');
    await assets['7']!.writeAsBytes(List.filled(12, 1)); // edited on the phone
    expect(await copies.fileOf(node('n4', 'd.jpg', 10)), isNull);
  });

  group('what opens without the server', () {
    late Directory store;
    setUp(() async {
      store = await Directory.systemTemp.createTemp('kept');
      await Offline.instance.load(store);
      PhoneCopies.instance = copies;
    });
    tearDown(() async {
      PhoneCopies.instance = PhoneCopies();
      await store.delete(recursive: true);
    });

    test('a document or a song the phone has is found too, not only photos', () async {
      assets['9'] = await photo('notes.pdf', 30);
      final pdf = Node.fromJson({'id': 'd1', 'name': 'notes.pdf', 'kind': 'file', 'size': 30, 'rev': 1, 'mtime': 0, 'mime': 'application/pdf'});
      expect((await localCopy(pdf))?.path, assets['9']!.path);
      expect(await localCopy(node('d2', 'nowhere.jpg', 5)), isNull);
    });

    test('of a list, those known to be on the phone, without asking Android for each', () async {
      assets['7'] = await photo('a.jpg', 10);
      await copies.note('n1', '7');
      asked.clear();
      final list = await onThePhone([node('n1', 'a.jpg', 10), node('n9', 'z.jpg', 3)]);
      expect(list.map((n) => n.id), ['n1']);
      expect(asked, isEmpty);
    });
  });

  test('receipts are read on from where they were left, also those another process wrote', () async {
    final reader = PhoneCopies()..place = copies.place, writer = PhoneCopies()..place = copies.place;
    final file = File('${(await copies.place()).path}/photo-receipts.jsonl');
    await writer.writeReceipts({'a': (asset: '1', size: 1)});
    expect((await reader.receipts({})).keys, ['a']);
    // What was read once is not looked at again: spoiled on the disk, it is still known.
    final text = await file.readAsString();
    await file.writeAsString(text.replaceAll('"a"', '"z"'));
    await writer.writeReceipts({'b': (asset: '2', size: 2)});
    expect((await reader.receipts({})).keys, ['a', 'b']);
    // A line that is being written is read when it is whole.
    await file.writeAsString('\n["c","3"', mode: FileMode.append);
    expect((await reader.receipts({})).keys, ['a', 'b']);
    await file.writeAsString(',3]\n', mode: FileMode.append);
    expect((await reader.receipts({}))['c'], (asset: '3', size: 3));
    await writer.forget();
    await writer.writeReceipts({'d': (asset: '4', size: 4)});
    expect((await reader.receipts({})).keys, ['d'], reason: 'another account began again');
  });
}
