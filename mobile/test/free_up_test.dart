import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/free_up_core.dart';
import 'package:keptbox/screens/free_up.dart';
import 'package:keptbox/ui/theme.dart';

class _Phone implements FreeUpPhone {
  _Phone(Map<String, (String, int)> files) : content = {...files};
  final Map<String, (String, int)> content; // key: its hash and length now
  final deleted = <String>[];
  bool refuse = false; // the person goes back in Android's question
  Set<String>? onlyThese;
  void Function()? beforeDelete;
  int asked = 0;
  final readNow = <String>[], readAny = <String>[];

  @override
  Future<List<PhoneFile>> files({void Function(int found)? counting}) async {
    counting?.call(content.length);
    return [for (final (i, k) in content.keys.indexed) PhoneFile(key: k, name: '$k.jpg', when: 1000 + i, size: content[k]!.$2)];
  }

  @override
  Future<({String sha256, int size})?> read(PhoneFile f, {bool fresh = true}) async {
    (fresh ? readNow : readAny).add(f.key);
    final now = content[f.key];
    return now == null ? null : (sha256: now.$1, size: now.$2);
  }

  @override
  Future<Map<String, int>> stamps(List<PhoneFile> files) async {
    looks++;
    if (looks == 2) beforeLastLook?.call();
    return {for (final f in files) if (content[f.key] case final c? when looks > 1 || !unsaid.contains(f.key)) f.key: c.$2};
  }

  int looks = 0;
  final unsaid = <String>{}; // the phone does not know at first how long these are
  void Function()? beforeLastLook;

  @override
  Future<Set<String>> delete(List<PhoneFile> files) async {
    asked++;
    beforeDelete?.call();
    if (refuse) return {};
    final gone = {for (final f in files) if (onlyThese == null || onlyThese!.contains(f.key)) f.key};
    deleted.addAll(gone);
    return gone;
  }
}

class _Keeper extends _Phone implements KeepsSums {
  _Keeper(super.files);
  bool forgotten = false;
  @override
  void forget() => forgotten = true;
}

String hash(String letter) => letter * 64;

void main() {
  // It goes on when the page is left, and was shown to whoever signed in next (the review, 13 #1).
  // With thousands, minutes pass between reading the first and deleting all of them, and it is for good.
  test('one edited while the others were being read stays', () async {
    final phone = _Phone({'a': (hash('a'), 10), 'b': (hash('b'), 10)});
    phone
      ..unsaid.add('b')
      ..beforeLastLook = () => phone.content['a'] = ('edited', 12);
    final f = FreeUp(Api('https://k', token: 't', client: MockClient((r) async => http.Response(jsonEncode({'items': [for (final i in jsonDecode(r.body)['items'] as List) {...i as Map, 'id': 'n'}]}), 200))), phone);
    final all = await phone.files();
    final r = await f.delete([SafeFile(all[0], hash('a'), 'n'), SafeFile(all[1], hash('b'), 'n')]);
    expect(phone.deleted, ['b']);
    expect((r.deleted, r.kept), (1, 1));
  });

  test('a look through the phone is shown to the one who began it, and to no other', () async {
    Api signedIn(String token) => Api('https://k', token: token, client: MockClient((r) async => http.Response(jsonEncode({'items': [for (final i in jsonDecode(r.body)['items'] as List) {...i as Map, 'id': 'n'}]}), 200)));
    final robin = signedIn('robin'), phone = _Keeper({'a': (hash('a'), 5)});
    final look = FreeUpFinder.running(robin, () => phone, foldersOnly: false);
    await look.start();
    expect(look.safe, hasLength(1));
    expect(FreeUpFinder.running(robin, () => fail('there is one'), foldersOnly: false), same(look));
    expect(FreeUpFinder.running(signedIn('robin'), () => fail('the same sign-in'), foldersOnly: false), same(look));
    final other = FreeUpFinder.running(signedIn('sam'), () => _Keeper({}), foldersOnly: false);
    expect(other, isNot(same(look)));
    expect([...other.safe, ...look.safe], isEmpty);
    expect(phone.forgotten, isTrue);
    // Signed out in the middle of one: what comes after that is not taken in.
    final going = _Keeper({'b': (hash('b'), 5)});
    FreeUpFinder.forgetAll();
    final late = FreeUpFinder.running(robin, () => going, foldersOnly: false), done = late.start();
    FreeUpFinder.forgetAll();
    await done;
    await late.start();
    expect(late.safe, isEmpty);
    expect((late.total, going.forgotten), (0, true));
    // Signed out while the server was answering: the answer comes to nobody.
    var answered = false;
    final slow = Api('https://k', token: 'robin', client: MockClient((r) async {
      FreeUpFinder.forgetAll();
      answered = true;
      return http.Response(jsonEncode({'items': [for (final i in jsonDecode(r.body)['items'] as List) {...i as Map, 'id': 'n'}]}), 200);
    }));
    final asked = FreeUpFinder.running(slow, () => _Keeper({'c': (hash('c'), 5)}), foldersOnly: false);
    await asked.start();
    expect(answered, isTrue);
    expect(asked.safe, isEmpty);
  });

  late Map<String, (int, String)> server; // what the server holds: hash -> length, id
  late List<List<dynamic>> requests;
  final known = <bool>[];
  var down = false;
  Api api() => Api('https://k', token: 't', client: MockClient((r) async {
        if (down) throw const SocketException('no route');
        if (!r.url.path.endsWith('/files/verify')) return http.Response('{}', 404);
        final items = jsonDecode(r.body)['items'] as List;
        requests.add(items);
        known.add(jsonDecode(r.body)['known'] == true);
        return http.Response(
          jsonEncode({
            'items': [
              for (final c in items)
                if (server[c['sha256']] case (final size, final id) when size == c['size']) {'sha256': c['sha256'], 'size': size, 'id': id},
            ],
          }),
          200,
        );
      }));

  setUp(() {
    down = false;
    requests = [];
    known.clear();
    server = {hash('a'): (10, 'na'), hash('b'): (20, 'nb')};
  });

  Future<List<SafeFile>> lookFor(FreeUp f) async {
    final out = <SafeFile>[];
    await f.find(onFound: out.addAll);
    return out;
  }

  group('what is called safe', () {
    test('only what the server holds with this hash and this length', () async {
      final phone = _Phone({
        'same': (hash('a'), 10),
        'other-length': (hash('b'), 21),
        'other-content': (hash('c'), 10),
        'not-there': (hash('d'), 5),
      });
      final safe = await lookFor(FreeUp(api(), phone));
      expect(safe.map((s) => s.file.key), ['same']);
      expect(safe.single.serverId, 'na');
    });

    test('what cannot be read is not called safe', () async {
      final phone = _FailsToRead({'x': (hash('a'), 10)});
      expect(await lookFor(FreeUp(api(), phone)), isEmpty);
      expect(requests, isEmpty);
    });

    test('an empty file is never asked about', () async {
      server[hash('e')] = (0, 'ne');
      expect(await lookFor(FreeUp(api(), _Phone({'x': (hash('e'), 0)}))), isEmpty);
      expect(requests, isEmpty);
    });

    test('an answer about something not asked is not believed', () async {
      final liar = Api('https://k', token: 't', client: MockClient((r) async => http.Response(jsonEncode({'items': [{'sha256': hash('z'), 'size': 10, 'id': 'nz'}]}), 200)));
      expect(await lookFor(FreeUp(liar, _Phone({'x': (hash('a'), 10)}))), isEmpty);
    });

    test('an answer with the right hash and another length is not believed', () async {
      final liar = Api('https://k', token: 't', client: MockClient((r) async => http.Response(jsonEncode({'items': [{'sha256': hash('a'), 'size': 11, 'id': 'na'}]}), 200)));
      expect(await lookFor(FreeUp(liar, _Phone({'x': (hash('a'), 10)}))), isEmpty);
    });

    test('looking may use what it read earlier; what is about to go is read now', () async {
      server[hash('a')] = (10, 'na');
      final phone = _Phone({'a': (hash('a'), 10)});
      final work = FreeUp(api(), phone);
      final safe = <SafeFile>[];
      await work.find(onFound: safe.addAll);
      expect(phone.readAny, ['a']);
      expect(phone.readNow, isEmpty);
      expect(known, [true]);
      await work.delete(safe);
      expect(phone.readNow, ['a']);
      expect(known, [true, false], reason: 'the disk decides for what is deleted');
    });

    test('asks a few at a time', () async {
      final phone = _Phone({for (var i = 0; i < 135; i++) 'f$i': (hash('a'), 10)});
      await lookFor(FreeUp(api(), phone));
      expect(requests.map((r) => r.length), [60, 60, 15]);
    });

    test('a big file does not wait for others', () async {
      server[hash('v')] = (1200 << 20, 'nv');
      final phone = _Phone({'film': (hash('v'), 1200 << 20), 'small': (hash('a'), 10)});
      await lookFor(FreeUp(api(), phone));
      expect(requests.map((r) => r.length), [1, 1]);
    });

    test('with the server away it fails, and calls nothing safe', () async {
      down = true;
      await expectLater(lookFor(FreeUp(api(), _Phone({'x': (hash('a'), 10)}))), throwsA(isA<ApiError>()));
    });
  });

  group('deleting', () {
    Future<(FreeUp, List<SafeFile>, _Phone)> ready() async {
      final phone = _Phone({'a': (hash('a'), 10), 'b': (hash('b'), 20)});
      final f = FreeUp(api(), phone);
      return (f, await lookFor(f), phone);
    }

    test('deletes what is chosen and says how much came free', () async {
      final (f, safe, phone) = await ready();
      final r = await f.delete(safe);
      expect(phone.deleted, unorderedEquals(['a', 'b']));
      expect((r.deleted, r.bytes, r.kept), (2, 30, 0));
    });

    test('only what is chosen', () async {
      final (f, safe, phone) = await ready();
      final r = await f.delete(safe.where((s) => s.file.key == 'b').toList());
      expect(phone.deleted, ['b']);
      expect((r.deleted, r.bytes), (1, 20));
    });

    test('a copy that left the server since is kept on the phone', () async {
      final (f, safe, phone) = await ready();
      server.remove(hash('a'));
      final r = await f.delete(safe);
      expect(phone.deleted, ['b']);
      expect((r.deleted, r.bytes, r.kept), (1, 20, 1));
    });

    test('a file that changed on the phone since is kept', () async {
      final (f, safe, phone) = await ready();
      phone.content['a'] = (hash('b'), 20); // even with what the server also holds
      final r = await f.delete(safe);
      expect(phone.deleted, ['b']);
      expect(r.kept, 1);
    });

    test('a file gone from the phone since is not counted as freed', () async {
      final (f, safe, phone) = await ready();
      phone.content.remove('a');
      final r = await f.delete(safe);
      expect((r.deleted, r.bytes, r.kept), (1, 20, 1));
    });

    test('with the server away nothing goes', () async {
      final (f, safe, phone) = await ready();
      down = true;
      await expectLater(f.delete(safe), throwsA(isA<ApiError>()));
      expect(phone.asked, 0);
      expect(phone.deleted, isEmpty);
    });

    test('if none is still safe the phone is not even asked', () async {
      final (f, safe, phone) = await ready();
      server.clear();
      final r = await f.delete(safe);
      expect(phone.asked, 0);
      expect((r.deleted, r.kept), (0, 2));
    });

    test('going back in the phone\'s question keeps everything, and frees nothing', () async {
      final (f, safe, phone) = await ready();
      phone.refuse = true;
      final r = await f.delete(safe);
      expect((r.deleted, r.bytes, r.kept), (0, 0, 2));
    });

    test('what the phone could not delete is not counted', () async {
      final (f, safe, phone) = await ready();
      phone.onlyThese = {'b'};
      final r = await f.delete(safe);
      expect((r.deleted, r.bytes, r.kept), (1, 20, 1));
    });
  });

  group('the page', () {
    Future<_Phone> show(WidgetTester tester, [Map<String, (String, int)>? files]) async {
      tester.view.physicalSize = const Size(420, 900);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      final phone = _Phone(files ?? {'a': (hash('a'), 10), 'b': (hash('b'), 20), 'c': (hash('c'), 7)});
      await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: FreeUpScreen(api: api(), phone: phone)));
      await tester.pumpAndSettle();
      return phone;
    }

    testWidgets('lists what is safe, all ticked, and says what it would free', (tester) async {
      await show(tester);
      expect(find.text('Delete 2 from this phone: frees 30 B'), findsOneWidget);
      expect(find.byIcon(Icons.check_circle), findsNWidgets(2));
    });

    testWidgets('it counts while it looks through the phone, then sorts by size on asking (K903)', (tester) async {
      await show(tester);
      expect(find.textContaining('Looking through the phone'), findsNothing, reason: 'done by now');
      // Newest first to start with: b (taken later) before a.
      Finder tile(String sizeText) => find.text(sizeText);
      expect(tester.getTopLeft(tile('20 B')).dx, lessThan(tester.getTopLeft(tile('10 B')).dx));
      await tester.tap(find.byTooltip('Sort by'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Largest first'));
      await tester.pumpAndSettle();
      expect(tester.getTopLeft(tile('20 B')).dx, lessThan(tester.getTopLeft(tile('10 B')).dx), reason: 'b is the larger too');
    });

    testWidgets('unticking leaves it out, and it stays', (tester) async {
      final phone = await show(tester);
      await tester.tap(find.byIcon(Icons.check_circle).first); // the newest first (K903): b
      await tester.pump();
      expect(find.text('Delete 1 from this phone: frees 10 B'), findsOneWidget);
      await tester.tap(find.byType(FilledButton));
      await tester.pumpAndSettle();
      expect(phone.deleted, ['a']);
    });

    testWidgets('says how much came free', (tester) async {
      await show(tester);
      await tester.tap(find.byType(FilledButton));
      await tester.pump();
      await tester.pumpAndSettle();
      expect(find.text('30 B freed on this phone.'), findsOneWidget);
    });

    testWidgets('going back in the phone\'s question says nothing went', (tester) async {
      final phone = await show(tester);
      phone.refuse = true;
      await tester.tap(find.byType(FilledButton));
      await tester.pumpAndSettle();
      expect(find.text('Nothing was deleted.'), findsOneWidget);
      expect(find.text('Delete 2 from this phone: frees 30 B'), findsOneWidget);
    });

    testWidgets('with nothing safe it says so and offers nothing', (tester) async {
      await show(tester, {'c': (hash('c'), 7)});
      expect(find.text('Nothing to free'), findsOneWidget);
      expect(find.byType(FilledButton), findsNothing);
    });
  });
}

class _FailsToRead extends _Phone {
  _FailsToRead(super.files);
  @override
  Future<({String sha256, int size})?> read(PhoneFile f, {bool fresh = true}) async => null;
}
