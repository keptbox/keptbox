import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/network_wait.dart';
import 'package:keptbox/offline.dart';

Map<String, dynamic> file(String id, String name, String text, {int rev = 1}) => {'id': id, 'name': name, 'kind': 'file', 'size': text.length, 'rev': rev, 'mtime': 0, 'text': text};
Map<String, dynamic> dir(String id, String name) => {'id': id, 'name': name, 'kind': 'dir', 'rev': 1, 'mtime': 0};

void main() {
  late Directory place;
  late Offline o;
  late Map<String, List<Map<String, dynamic>>> tree;
  late List<String> fetched;
  var down = false;
  String? broken, missing;
  void Function(String id)? onFetch;

  Api api() => Api('https://k', token: 't', client: MockClient((r) async {
        if (down) return http.Response('', 503);
        final parts = r.url.path.split('/');
        final all = tree.values.expand((x) => x);
        if (parts.last == 'children' && parts[parts.length - 2] == missing) return http.Response(jsonEncode({'error': {'code': 'not_found', 'message': 'gone'}}), 404);
        if (parts.last == 'children') return http.Response(jsonEncode({'items': tree[parts[parts.length - 2]] ?? []}), 200);
        if (parts.last == 'content') {
          fetched.add(parts[parts.length - 2]);
          onFetch?.call(parts[parts.length - 2]);
          if (parts[parts.length - 2] == broken) return http.Response('', 500);
          return http.Response(all.firstWhere((n) => n['id'] == parts[parts.length - 2])['text'], 200);
        }
        final found = all.where((n) => n['id'] == parts.last);
        return found.isEmpty ? http.Response(jsonEncode({'error': {'code': 'not_found', 'message': 'gone'}}), 404) : http.Response(jsonEncode(found.first), 200);
      }));

  Node node(Map<String, dynamic> j) => Node.fromJson(j);

  setUp(() async {
    place = await Directory.systemTemp.createTemp('offline');
    o = Offline();
    await o.load(place);
    fetched = [];
    down = false;
    broken = missing = null;
    onFetch = null;
    tree = {
      'top': [dir('sub', 'Sub'), file('a', 'a.txt', 'first')],
      'sub': [file('b', 'b.txt', 'second')],
      'root': [file('c', 'c.txt', 'alone'), dir('top', 'Top')],
    };
  });
  tearDown(() => place.delete(recursive: true));

  group('by itself or by hand', () {
    test('a kept file that updates only by hand is left alone by the automatic round', () async {
      await o.keep(api(), node(dir('top', 'Top')));
      await o.setAuto('top', false);
      tree['top'] = [file('a', 'a.txt', 'first'), file('new', 'new.txt', 'later')];
      expect(await o.sync(api(), auto: true), 0);
      expect(o.files.keys, isNot(contains('new')));
      expect(await o.sync(api(), only: 'top'), 1, reason: 'but it comes when asked');
      expect(o.files.keys, contains('new'));
    });

    test('the choice and the time of the last look are remembered', () async {
      await o.keep(api(), node(dir('top', 'Top')));
      await o.setAuto('top', false);
      final again = Offline();
      await again.load(place);
      expect(again.roots.single.auto, false);
      expect(again.roots.single.checked, isNotNull);
    });

    test('older notes of what is kept update by themselves', () {
      expect(OfflineRoot.fromJson({'id': 'a', 'name': 'a'}).auto, true);
    });
  });

  test('what is asked for during a round comes after it, not never', () async {
    final first = o.keep(api(), node(dir('top', 'Top')));
    await o.keep(api(), node(file('c', 'c.txt', 'alone')));
    await first;
    expect(o.files.keys.toSet(), {'a', 'b', 'c'});
  });

  test('progress goes up as it comes, and is gone when it is done', () async {
    final seen = <double>[];
    o.addListener(() {
      if (o.progress['top'] case final p?) seen.add(p);
    });
    await o.keep(api(), node(dir('top', 'Top')));
    expect(seen, isNotEmpty);
    expect(seen.last, greaterThan(.9));
    expect(o.progress, isEmpty);
  });

  test('what is on its way is listed, and dropping it stops it and leaves nothing behind', () async {
    final seen = <List<String>>[];
    var dropped = false;
    o.addListener(() {
      seen.add([for (final r in o.coming) r.id]);
      if (!dropped && o.coming.isNotEmpty) {
        dropped = true;
        o.drop('top');
      }
    });
    await o.keep(api(), node(dir('top', 'Top')));
    expect(seen.any((c) => c.contains('top')), isTrue);
    expect(o.coming, isEmpty);
    expect(o.roots, isEmpty);
    expect(o.files, isEmpty);
    final left = place.listSync().map((f) => f.uri.pathSegments.last).toList();
    expect(left, ['index.json'], reason: 'neither a whole file nor a part of one');
    expect(fetched, isEmpty, reason: 'nothing more is asked of the server');
  });

  test('dropping one kept folder leaves the copy another still needs', () async {
    await o.keep(api(), node(dir('sub', 'Sub')));
    expect(o.files.keys, ['b']);
    var dropped = false;
    o.addListener(() {
      if (!dropped && o.coming.any((r) => r.id == 'top')) {
        dropped = true;
        o.drop('top');
      }
    });
    await o.keep(api(), node(dir('top', 'Top')));
    expect(o.files.keys, ['b']);
    expect(o.files['b']!.roots, {'sub'});
    expect(await o.pathOf(o.files['b']!).exists(), isTrue);
  });

  group('the list of a folder', () {
    test('comes back as it was', () async {
      await o.saveListing('top', [node(dir('sub', 'Sub')), node(file('a', 'a.txt', 'first'))]);
      final back = await o.listing('top');
      expect(back!.map((n) => (n.id, n.isDir, n.size, n.rev)), [('sub', true, 0, 1), ('a', false, 5, 1)]);
    });

    test('none yet, or a broken one, is simply none', () async {
      expect(await o.listing('never'), isNull);
      await File('${place.path}/listings/bad.json').create(recursive: true);
      await File('${place.path}/listings/bad.json').writeAsString('{not json');
      expect(await o.listing('bad'), isNull);
    });

    test('goes with everything else at signing out', () async {
      await o.saveListing('top', []);
      await o.clear();
      expect(await o.listing('top'), isNull);
    });
  });

  test('a folder is kept with all it holds, and a second look fetches nothing', () async {
    await o.keep(api(), node(dir('top', 'Top')));
    expect(o.files.keys.toSet(), {'a', 'b'});
    expect(await o.fileOf(node(file('b', 'b.txt', 'second')))!.readAsString(), 'second');
    expect(o.bytes, 11);
    fetched.clear();
    expect(await o.sync(api()), 0);
    expect(fetched, isEmpty);
  });

  test('a file that changed comes again; until then the old copy is not given as the new', () async {
    final a = file('a', 'a.txt', 'first');
    await o.keep(api(), node(a));
    final changed = file('a', 'a.txt', 'changed!', rev: 2);
    tree['top'] = [changed];
    expect(o.fileOf(node(changed)), isNull);
    expect(await o.sync(api()), 1);
    expect(await o.fileOf(node(changed))!.readAsString(), 'changed!');
  });

  test('a renamed file leaves no old copy behind', () async {
    await o.keep(api(), node(file('a', 'a.txt', 'first')));
    tree['top'] = [file('a', 'new.txt', 'first', rev: 2)];
    await o.sync(api());
    expect(place.listSync().whereType<File>().map((f) => f.path.split('/').last).toSet(), {'index.json', 'a-new.txt'});
  });

  test('what left a kept folder goes from the phone', () async {
    await o.keep(api(), node(dir('top', 'Top')));
    tree['sub'] = [];
    await o.sync(api());
    expect(o.files.keys, ['a']);
    expect(place.listSync().where((f) => f.path.contains('b.txt')), isEmpty);
  });

  test('no connection takes nothing away', () async {
    await o.keep(api(), node(dir('top', 'Top')));
    down = true;
    expect(await o.sync(api()), 0);
    expect(o.files.keys.toSet(), {'a', 'b'});
    expect(o.syncing, isFalse);
  });

  test('kept by hand while out of reach: it waits for the network, then comes (K1112)', () async {
    final before = untilOnline;
    var waited = 0;
    untilOnline = ({bool Function()? stop, Duration most = const Duration(seconds: 15)}) async {
      waited++;
      expect(o.offline, {'top'}, reason: 'it says it waits');
      down = false;
    };
    addTearDown(() => untilOnline = before);
    down = true;
    await o.keep(api(), node(dir('top', 'Top')));
    expect(waited, 1);
    expect(o.files.keys.toSet(), {'a', 'b'});
    expect(o.offline, isEmpty);
  });

  test('keeping offline paused stops at the file in hand, and goes on from it when resumed (K1112)', () async {
    onFetch = (id) {
      if (id == 'b') o.pause('top');
    };
    final going = o.keep(api(), node(dir('top', 'Top')));
    for (var i = 0; i < 200 && !o.paused.contains('top'); i++) {
      await Future<void>.delayed(const Duration(milliseconds: 5));
    }
    expect(o.paused, {'top'});
    await Future<void>.delayed(const Duration(milliseconds: 50));
    expect(o.files.keys, isEmpty, reason: 'nothing more comes while paused');
    expect(fetched, ['b']);
    onFetch = null;
    o.resume('top');
    await going;
    expect(o.files.keys.toSet(), {'a', 'b'});
    expect(fetched, ['b', 'b', 'a'], reason: 'the file in hand again, then the rest');
    expect(o.paused, isEmpty);
  });

  test('a paused one stopped for good ends at once', () async {
    onFetch = (id) => o.pause('top');
    final going = o.keep(api(), node(dir('top', 'Top')));
    for (var i = 0; i < 200 && !o.paused.contains('top'); i++) {
      await Future<void>.delayed(const Duration(milliseconds: 5));
    }
    await o.drop('top');
    await going.timeout(const Duration(seconds: 2));
    expect(o.files, isEmpty);
    expect(o.syncing, isFalse);
  });

  test('a kept file gone from the server stays until it is dropped', () async {
    final c = file('c', 'c.txt', 'alone');
    await o.keep(api(), node(c));
    tree['root'] = [];
    await o.sync(api());
    expect(await o.fileOf(node(c))!.readAsString(), 'alone');
    await o.drop('c');
    expect(o.files, isEmpty);
    expect(o.roots, isEmpty);
  });

  test('one that is gone from the server before any of it came is not kept, and that is said', () async {
    await expectLater(o.keep(api(), node(file('gone', 'gone.txt', 'x'))), throwsA(isA<ApiError>().having((e) => e.message, 'why', 'gone')));
    expect(o.kept('gone'), isFalse, reason: 'nothing of it is here, and nothing will come');
    final again = Offline();
    await again.load(place);
    expect(again.roots, isEmpty);
    // A server that has trouble, or something in its place that knows no such page, says nothing about the file.
    broken = 'a';
    await o.keep(api(), node(file('a', 'a.txt', 'first')));
    expect(o.kept('a'), isTrue);
    await o.keep(Api('https://k', token: 't', client: MockClient((_) async => http.Response('404 page not found', 404))), node(file('b', 'b.txt', 'second')));
    expect(o.kept('b'), isTrue);
    broken = null;
    await o.sync(api());
    expect(o.files.keys.toSet(), {'a', 'b'});
  });

  test('a folder that went from inside a kept one while it was looked through takes nothing else with it', () async {
    missing = 'sub';
    await o.keep(api(), node(dir('top', 'Top')));
    expect(o.kept('top'), isTrue, reason: 'it is there: only one in it went');
    expect(o.files.keys.toSet(), {'a'});
    missing = null;
    await o.sync(api());
    expect(o.files.keys.toSet(), {'a', 'b'});
    missing = 'sub';
    await o.sync(api());
    expect(o.files.keys.toSet(), {'a', 'b'}, reason: 'no copy goes before the folder above lists it no more');
    tree['top'] = [file('a', 'a.txt', 'first')];
    await o.sync(api());
    expect(o.files.keys.toSet(), {'a'});
  });

  test('a line that breaks in the middle of a round leaves the rest of it to the next, and nothing is thrown', () async {
    await o.keep(api(), node(file('c', 'c.txt', 'alone')));
    broken = 'a';
    await o.keep(api(), node(dir('top', 'Top')));
    broken = null;
    onFetch = (_) => throw http.ClientException('Connection closed while receiving data');
    expect(await o.sync(api(), auto: true), 0);
    expect(o.syncing, isFalse);
    onFetch = null;
    expect(await o.sync(api(), auto: true), greaterThan(0));
    expect(o.files.keys.toSet(), {'a', 'b', 'c'});
  });

  test('a file inside a kept folder counts as kept, with that folder, and not as kept by itself', () async {
    await o.keep(api(), node(dir('top', 'Top')));
    final b = node(file('b', 'b.txt', 'second'));
    expect(o.kept('b'), false);
    expect(o.isKept(b), true);
    expect(o.keptWith(b).map((r) => r.name), ['Top']);
    expect(o.isKept(node(file('c', 'c.txt', 'alone'))), false);
    await o.keep(api(), b); // kept by itself too: it says so, and the folder is still another reason
    expect(o.keptWith(b).map((r) => r.id), ['top']);
    await o.drop('top');
    expect(o.isKept(b), true);
    expect(o.keptWith(b), isEmpty);
  });

  test('a file in two kept things stays until both are dropped', () async {
    await o.keep(api(), node(dir('top', 'Top')));
    await o.keep(api(), node(file('a', 'a.txt', 'first')));
    await o.drop('top');
    expect(o.files.keys, ['a']);
    expect(o.pathOf(o.files['a']!).existsSync(), isTrue);
    await o.drop('a');
    expect(o.files, isEmpty);
  });

  test('a file that went into the vault is kept nowhere in the clear, whatever it was kept for', () async {
    await o.keep(api(), node(dir('top', 'Top')));
    await o.keep(api(), node(file('a', 'a.txt', 'first')));
    final was = o.pathOf(o.files['a']!);
    expect(was.existsSync(), isTrue);
    await o.forget('a');
    expect((was.existsSync(), o.fileOf(node(file('a', 'a.txt', 'first'))), o.kept('a'), o.kept('top')), (false, null, false, true));
    expect(o.files.keys, ['b'], reason: 'the rest of the folder stays');
    final again = Offline();
    await again.load(place);
    expect(again.files.keys, ['b']);
  });

  test('it is all still there after the app was closed', () async {
    await o.keep(api(), node(dir('top', 'Top')));
    final again = Offline();
    await again.load(place);
    expect(again.kept('top'), isTrue);
    expect(await again.fileOf(node(file('a', 'a.txt', 'first')))!.readAsString(), 'first');
  });

  test('what came before a failure is remembered, and the rest comes next time', () async {
    broken = 'a';
    await o.keep(api(), node(dir('top', 'Top'))); // Sub first: its file comes, then this one fails
    expect(o.files.keys, ['b']);
    final again = Offline();
    await again.load(place);
    expect(again.files.keys, ['b'], reason: 'not lost with the app');
    broken = null;
    expect(await again.sync(api()), 1);
    expect(again.files.keys.toSet(), {'a', 'b'});
  });

  test('says what is on the phone, kept or saved', () async {
    final a = node(file('a', 'a.txt', 'first')), other = node(file('z', 'report.pdf', 'xxxx'));
    expect(o.onPhone(a), isFalse);
    await o.keep(api(), a);
    expect(o.onPhone(a), isTrue);
    expect(o.onPhone(node(file('a', 'a.txt', 'first', rev: 2))), isTrue, reason: 'it is the kept thing, on its way');
    expect(o.onPhone(other), isFalse);
    o.noteSaved([Offline.savedKey('report.pdf', 4)]);
    expect(o.onPhone(other), isTrue);
  });

  test('signing out leaves nothing', () async {
    await o.keep(api(), node(dir('top', 'Top')));
    await o.clear();
    expect(o.files, isEmpty);
    expect(place.listSync(), isEmpty);
  });
}
