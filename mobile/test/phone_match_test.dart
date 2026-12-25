import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math';

import 'package:flutter/services.dart' show MissingPluginException;
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/phone_copies.dart';
import 'package:keptbox/phone_match.dart';
import 'package:keptbox/phone_media.dart';
import 'package:shared_preferences/shared_preferences.dart';

// The owner, 2026-12-22: the same photo stood twice on the page, once as only on the phone and once as only on the
// server, with the very same name and size: nothing had ever compared the two, as its album is not in the backup.

class _Library extends PhoneLibrary {
  _Library(this.dir);
  final Directory dir;
  final items = <PhonePhoto>[];
  final read = <String>[];
  bool allowed = true;
  Future<void> Function()? reading;

  void add(String asset, String content, {int? size, int modified = 1}) {
    items.removeWhere((p) => p.asset == asset);
    File('${dir.path}/$asset').writeAsStringSync(content);
    items.add(PhonePhoto(asset, '$asset.jpg', size ?? content.length, 1000 - items.length, 'image/jpeg', 'chat', modified, false));
  }

  @override
  Future<bool> access({bool ask = false}) async => allowed;
  @override
  Future<List<PhonePhoto>> page(bool video, String? album, PhonePhoto? last, int limit) async {
    final all = [for (final p in items) if (p.video == video) p];
    return (last == null ? all : all.skipWhile((p) => p.asset != last.asset).skip(1)).take(min(limit, 500)).toList(); // Android's side gives no more at once
  }

  @override
  Future<File?> file(PhonePhoto photo) async {
    read.add(photo.asset);
    await reading?.call();
    final f = File('${dir.path}/${photo.asset}');
    return f.existsSync() ? f : null;
  }
}

class _Again extends _Library {
  _Again(super.dir);
  int pages = 0;
  @override
  Future<List<PhonePhoto>> page(bool video, String? album, PhonePhoto? last, int limit) async {
    if (++pages > 20) throw StateError('for ever');
    return [for (final p in items) if (p.video == video) p];
  }
}

/// Signed out in the moment the first match is being written.
class _Leaving extends PhoneCopies {
  _Leaving(this.leave);
  void Function()? leave;
  @override
  Future<void> writeReceipts(Map<String, PhotoReceipt?> changes) {
    final written = super.writeReceipts(changes);
    leave?.call();
    leave = null;
    return written;
  }
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  late Directory dir;
  late _Library phone;
  late PhoneMatch match;
  late Map<String, String> server; // node: what is in it
  late List<String> asked;
  int? refuse;
  var older = false; // a server that does not know the question what is gone

  Api api() => Api('https://k', client: MockClient((r) async {
        asked.add(r.url.path.split('/').last);
        if (refuse case final status?) return http.Response('{}', status);
        final body = jsonDecode(r.body) as Map;
        if (r.url.path.endsWith('/files/gone')) {
          if (older) return http.Response('{}', 404);
          return http.Response(jsonEncode({'gone': [for (final id in body['ids']) if (!server.containsKey(id)) id]}), 200);
        }
        if (r.url.path.endsWith('/files/sizes')) {
          return http.Response(jsonEncode({'sizes': [for (final s in body['sizes']) if (server.values.any((c) => c.length == s)) s]}), 200);
        }
        expect(body['backup'], true, reason: 'a copy on an attached disk counts, and nothing in the vault does');
        return http.Response(jsonEncode({'items': [
          for (final i in body['items'])
            for (final e in server.entries)
              if ('sum:${e.value}' == i['sha256']) {...i, 'id': e.key},
        ]}), 200);
      }));

  setUp(() {
    SharedPreferences.setMockInitialValues({});
    dir = Directory.systemTemp.createTempSync('match');
    PhoneCopies.instance = PhoneCopies()..place = () async => dir;
    PhoneLibrary.instance = phone = _Library(dir);
    match = PhoneMatch()
      ..place = (() async => dir)
      ..locked = ((_) async => const {})
      ..sum = (f) async => 'sum:${f.readAsStringSync()}';
    server = {};
    asked = [];
    refuse = null;
    older = false;
  });
  tearDown(() {
    PhoneCopies.instance = PhoneCopies();
    PhoneLibrary.instance = PhoneLibrary();
    dir.deleteSync(recursive: true);
  });

  Future<Map<String, String?>> joined() async {
    final status = await PhotoStatus.read();
    return {for (final p in phone.items) p.asset: status.nodeOf(p.asset, p.size)};
  }

  test('the same bytes are one photo, whatever the album; the same length alone is not', () async {
    phone
      ..add('1', 'beach')
      ..add('2', 'house')
      ..add('3', 'a long one');
    server = {'n1': 'beach', 'n2': 'mouse'};
    await match.run(api());
    expect(await joined(), {'1': 'n1', '2': null, '3': null});
    expect(phone.read, ['1', '2'], reason: 'what is of a length the server has nothing of is not read');
    expect((match.found, match.other, match.going), (1, 1, false));
    expect(match.joined.value, 1);
  });

  test('a phone that gives the same photos again and again is not asked for ever, and none is looked at twice', () async {
    PhoneLibrary.instance = phone = _Again(dir);
    phone
      ..add('1', 'beach')
      ..add('2', 'house');
    server = {'n1': 'beach', 'n2': 'house'};
    await match.run(api());
    expect(phone.read, ['1', '2']);
    expect(match.found, 2);
    expect((phone as _Again).pages, lessThan(6));
  });

  test('a clock set back does not keep it from looking again', () async {
    var now = DateTime(2026, 5, 2);
    match.clock = () => now;
    phone.add('1', 'beach');
    await match.run(api());
    now = DateTime(2026, 5, 1);
    server = {'n1': 'beach'};
    await match.run(api());
    expect(await joined(), {'1': 'n1'});
  });

  test('what was read once is not read again, unless it changed; what came to the server since is found', () async {
    phone.add('1', 'house');
    server = {'n': 'mouse'};
    await match.run(api());
    expect(await joined(), {'1': null});
    server['m'] = 'house';
    match = PhoneMatch() // the app was begun again
      ..place = (() async => dir)
      ..locked = ((_) async => const {})
      ..sum = (f) async => 'sum:${f.readAsStringSync()}';
    await match.run(api());
    expect([await joined(), phone.read], [{'1': 'm'}, ['1']]);

    phone.add('2', 'garden');
    server = {'n': 'jungle'};
    await match.run(api(), byHand: true);
    phone.add('2', 'forest', modified: 2); // edited, and as long as before
    server = {'f': 'forest'};
    await match.run(api(), byHand: true);
    expect([(await joined())['2'], phone.read], ['f', ['1', '2', '2']]);
  });

  test('two of the phone with the same bytes are both backed up by the one on the server, and stay so', () async {
    phone
      ..add('1', 'beach')
      ..add('2', 'beach');
    server = {'n': 'beach'};
    await match.run(api());
    expect(await joined(), {'1': 'n', '2': 'n'});
    asked.clear();
    await match.run(api(), byHand: true);
    expect([asked, phone.read], [['gone'], ['1', '2']], reason: 'only whether the one there is there still');
  });

  test('what is in the locked folder is passed over', () async {
    phone
      ..add('1', 'beach')
      ..add('2', 'house');
    server = {'n1': 'beach', 'n2': 'house'};
    match.locked = (_) async => {'1': '1'};
    await match.run(api());
    expect(await joined(), {'1': null, '2': 'n2'});
  });

  test('a file that is gone, or not as long as the phone says, is no match and stops nothing', () async {
    phone
      ..add('1', 'beach', size: 5)
      ..add('2', 'garden', size: 5)
      ..add('3', 'house');
    File('${dir.path}/1').deleteSync();
    server = {'n1': 'beach', 'n2': 'garden', 'n3': 'house'};
    await match.run(api());
    expect(await joined(), {'1': null, '2': null, '3': 'n3'});
  });

  test('without the server, with an older one, or without leave to see photos it ends quietly', () async {
    phone.add('1', 'beach');
    server = {'n': 'beach'};
    for (final status in [401, 404, 500, 503]) {
      refuse = status;
      await match.run(api(), byHand: true);
      expect([await joined(), phone.read, match.going, match.failed], [{'1': null}, <String>[], false, true], reason: '$status');
    }
    refuse = null;
    await match.run(api(), byHand: true);
    expect([await joined(), match.failed], [{'1': 'n'}, false], reason: 'the next time it goes');
    phone.read.clear();
    phone.allowed = false;
    await match.run(api(), byHand: true);
    expect(phone.read, isEmpty);
    PhoneLibrary.instance = PhoneLibrary(); // not on a phone at all
    await match.run(api(), byHand: true);
    expect(match.going, false);
  });

  test('by itself once in a while; by hand at any time', () async {
    phone.add('1', 'house');
    server = {'n': 'mouse'};
    await match.run(api());
    asked.clear();
    await match.run(api());
    expect(asked, isEmpty);
    await match.run(api(), byHand: true);
    expect(asked, isNotEmpty);
  });

  test('signed out in the middle: nothing more is written down', () async {
    phone.add('1', 'beach');
    server = {'n': 'beach'};
    final hold = Completer<void>(), begun = Completer<void>();
    phone.reading = () {
      begun.complete();
      return hold.future;
    };
    final run = match.run(api());
    await begun.future;
    await match.forget();
    hold.complete();
    await run;
    expect(await joined(), {'1': null});
    expect(dir.listSync().map((f) => f.uri.pathSegments.last), isNot(contains(PhoneMatch.sumsFile)));
    expect(match.going, false);
  });

  test('all of a phone with thousands are looked at, not the newest page alone', () async {
    for (var i = 0; i < 1203; i++) {
      phone.add('$i', 'p$i'.padRight(6));
    }
    server = {'last': 'p1202 ', 'middle': 'p700  ', 'first': 'p0    '};
    await match.run(api());
    expect((await joined())..removeWhere((_, node) => node == null), {'0': 'first', '700': 'middle', '1202': 'last'});
    expect((match.total, match.found), (1203, 3));
  });

  test('signed out while a match is written down: the next account finds nothing of it', () async {
    phone
      ..add('1', 'beach')
      ..add('2', 'house');
    server = {'n1': 'beach', 'n2': 'house'};
    late Future<void> leaving;
    PhoneCopies.instance = _Leaving(() => leaving = () async {
          await match.forget();
          await PhoneCopies.instance.forget();
        }())
      ..place = () async => dir;
    await match.run(api());
    await leaving;
    await pumpEventQueue();
    expect([for (final f in dir.listSync()) f.uri.pathSegments.last]..sort(), ['1', '2'], reason: 'the photos themselves and nothing else');
  });

  test('many are asked about a few at a time, and join as they are found', () async {
    for (var i = 0; i < 50; i++) {
      phone.add('$i', 'photo ${100 + i}');
      server['n$i'] = 'photo ${100 + i}';
    }
    final steps = <int>[];
    match.joined.addListener(() => steps.add(match.found));
    await match.run(api());
    expect(steps, [20, 40, 50]);
    expect((await joined()).values, isNot(contains(null)));
    expect((match.done, match.total), (50, 50));
  });

  // The owner, 2026-12-22: 4,500 found, and still two of each, one in both places and one on the server alone. The
  // library held each twice; what the phone is paired with may be the copy the clean-up took away.
  test('the paired copy went to the trash and the same photo is still there: paired with that one', () async {
    phone.add('1', 'beach');
    server = {'sent': 'beach'};
    await match.run(api());
    server = {'immich': 'beach'};
    await match.run(api(), byHand: true);
    expect(await joined(), {'1': 'immich'});
    expect((match.found, match.joined.value > 1), (1, true));
    expect(phone.read, ['1'], reason: 'what is in it is known');
  });

  test('the paired copy is gone and there is no other: not backed up, until it comes back', () async {
    phone
      ..add('1', 'beach')
      ..add('2', 'house');
    server = {'a': 'beach', 'b': 'house'};
    await match.run(api());
    server = {'b': 'house'};
    final before = match.joined.value;
    await match.run(api(), byHand: true);
    expect(await joined(), {'1': null, '2': 'b'});
    expect(match.joined.value, greaterThan(before), reason: 'the page shows it');
    final written = File('${dir.path}/photo-receipts.jsonl').lengthSync();
    await match.run(api(), byHand: true);
    expect(File('${dir.path}/photo-receipts.jsonl').lengthSync(), written, reason: 'said once');
    server = {'a': 'beach', 'b': 'house'};
    await match.run(api(), byHand: true);
    expect(await joined(), {'1': 'a', '2': 'b'});
  });

  test('a server that cannot say what is gone, or has trouble, takes no pair apart', () async {
    phone.add('1', 'beach');
    server = {'a': 'beach'};
    await match.run(api());
    server = {};
    older = true;
    await match.run(api(), byHand: true);
    expect([await joined(), match.failed], [{'1': 'a'}, false]);
    older = false;
    refuse = 503;
    await match.run(api(), byHand: true);
    expect([await joined(), match.failed], [{'1': 'a'}, true]);
  });

  test('no plugin, no harm', () async {
    match.place = () async => throw MissingPluginException();
    phone.add('1', 'beach');
    server = {'n': 'beach'};
    await match.run(api());
    expect(await joined(), {'1': 'n'});
  });
}
