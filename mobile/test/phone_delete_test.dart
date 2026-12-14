import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/phone_copies.dart';
import 'package:keptbox/phone_delete.dart';
import 'package:keptbox/ui/theme.dart';

// K1765: deleting from KeptBox and this phone, asked only when something is also on the phone.

Node photo(String id) => Node.fromJson({'id': id, 'parent_id': 'root', 'name': '$id.jpg', 'kind': 'file', 'size': 10, 'mime': 'image/jpeg', 'rev': 1, 'mtime': 1});

String sum(String s) => s.padRight(64, '0');

void main() {
  late List<(List<String>, bool)> removed;
  late Map<String, (String, int)?> onPhone; // what is in the phone's file now; the same as here unless said
  late List<bool> known;
  var away = false, sdk = 33;
  // The server holds, of each photo here, what its own name says.
  final api = Api('https://k', token: 't', client: MockClient((r) async {
    if (away) throw const SocketException('no route');
    final body = jsonDecode(r.body) as Map;
    known.add(body['known'] == true);
    return http.Response(jsonEncode({'items': [for (final i in body['items'] as List) if ((i['sha256'] as String).startsWith('here')) {...i as Map, 'id': 'x'}]}), 200);
  }));
  setUp(() {
    removed = [];
    onPhone = {};
    known = [];
    away = false;
    sdk = 33;
    PhoneDelete.instance = PhoneDelete()
      ..originals = ((nodes) async => {for (final n in nodes) if (n.id.startsWith('here')) n.id: 'asset-${n.id}'})
      ..sdk = (() async => sdk)
      ..read = ((asset) async {
        final (s, n) = onPhone.containsKey(asset) ? onPhone[asset] ?? ('', -1) : (asset.substring('asset-'.length), 10);
        return n < 0 ? null : (sha256: sum(s), size: n);
      })
      ..release = (() async {})
      ..remove = ((assets, toTrash) async {
        removed.add((assets, toTrash));
        return assets.length;
      });
  });
  tearDown(() => PhoneDelete.instance = PhoneDelete());

  // A page whose button deletes these, as the apps do: asked, KeptBox's delete (here: what "went"), then the phone.
  Future<void> page(WidgetTester tester, List<Node> nodes, {Set<String>? went, bool shared = false}) => tester.pumpWidget(MaterialApp(
        theme: themeOf(KB.dark, Brightness.dark),
        home: Scaffold(
          body: Builder(
            builder: (c) => Center(
              child: TextButton(
                onPressed: () async {
                  final how = await beforeDelete(c, nodes, api: api, shared: shared);
                  if (how == null || !c.mounted) return;
                  await afterDelete(c, how, went ?? {for (final n in nodes) n.id});
                },
                child: const Text('delete'),
              ),
            ),
          ),
        ),
      ));

  testWidgets('nothing on this phone: no question, the phone untouched', (tester) async {
    await page(tester, [photo('a'), photo('b')]);
    await tester.tap(find.text('delete'));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('delete-both')), findsNothing);
    expect(removed, isEmpty);
  });

  testWidgets('also on this phone, Android 11 and later: to the phone\'s trash, only those that went', (tester) async {
    await page(tester, [photo('here1'), photo('a'), photo('here2')], went: {'here1', 'a'});
    await tester.tap(find.text('delete'));
    await tester.pumpAndSettle();
    expect(find.text('2 of these are also on this phone'), findsOneWidget);
    expect(find.textContaining('Both trashes keep them for 30 days'), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('delete-both')));
    await tester.pumpAndSettle();
    expect(removed, hasLength(1));
    expect(removed.single.$1, ['asset-here1'], reason: 'here2 did not go from KeptBox: it stays on the phone');
    expect(removed.single.$2, isTrue);
  });

  testWidgets('an older Android: said to go for good, and so it does', (tester) async {
    sdk = 28;
    await page(tester, [photo('here1')]);
    await tester.tap(find.text('delete'));
    await tester.pumpAndSettle();
    expect(find.text('This one is also on this phone'), findsOneWidget);
    expect(find.textContaining('for good'), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('delete-both')));
    await tester.pumpAndSettle();
    expect(removed.single.$2, isFalse);
    expect(known, [false], reason: 'gone for good there: the server reads its own copy first');
  });

  // Found by name and size, or by what a backup sent long ago: neither says what is in it now (the review
  // before the release, 13 #2).
  testWidgets('what is not the same on the phone stays there, and that is said before anything goes', (tester) async {
    final nodes = [for (var i = 1; i <= 5; i++) photo('here$i')];
    onPhone = {'asset-here2': ('edited', 10), 'asset-here3': ('here3', 11), 'asset-here4': null};
    await page(tester, nodes);
    await tester.tap(find.text('delete'));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('delete-both')));
    await tester.pumpAndSettle();
    expect(find.text('Staying on this phone: 3'), findsOneWidget);
    expect(removed, isEmpty);
    await tester.tap(find.text('Delete'));
    await tester.pumpAndSettle();
    expect(removed.single.$1, ['asset-here1', 'asset-here5']);
    expect(known, [true]);
  });

  testWidgets('a server that does not answer leaves the phone as it is', (tester) async {
    away = true;
    await page(tester, [photo('here1')]);
    await tester.tap(find.text('delete'));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('delete-both')));
    await tester.pumpAndSettle();
    expect(find.text('Staying on this phone: 1'), findsOneWidget);
    await tester.tap(find.text('Delete'));
    await tester.pumpAndSettle();
    expect(removed, isEmpty);
  });

  testWidgets('a long check shows how far it is, and Cancel leaves everything where it was', (tester) async {
    final hold = Completer<void>();
    addTearDown(() => hold.isCompleted ? null : hold.complete());
    final read = PhoneDelete.instance.read;
    PhoneDelete.instance.read = (a) async {
      if (a == 'asset-here2') await hold.future;
      return read(a);
    };
    HowFar? how = (phone: {'never': 'set'}, toTrash: true);
    await tester.pumpWidget(MaterialApp(
      theme: themeOf(KB.dark, Brightness.dark),
      home: Scaffold(body: Builder(builder: (c) => TextButton(onPressed: () async => how = await beforeDelete(c, [photo('here1'), photo('here2')], api: api), child: const Text('ask')))),
    ));
    await tester.tap(find.text('ask'));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('delete-both')));
    await tester.pump(const Duration(milliseconds: 300));
    expect(find.text('1 / 2'), findsNothing, reason: 'a quick one says nothing');
    await tester.pump(const Duration(milliseconds: 400));
    await tester.pump(const Duration(milliseconds: 400));
    expect(find.text('1 / 2'), findsOneWidget);
    await tester.tap(find.text('Cancel'));
    await tester.pumpAndSettle();
    expect(how, isNull);
    hold.complete();
    await tester.pumpAndSettle();
    expect(removed, isEmpty);
    expect(known, isEmpty, reason: 'stopped: the server is not asked any more');
  });

  testWidgets('in a folder someone shared with me my phone is not asked about', (tester) async {
    await page(tester, [photo('here1')], shared: true);
    await tester.tap(find.text('delete'));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('delete-both')), findsNothing);
    await page(tester, [photo('here1')..ofOthers = true]); // opened from there
    await tester.tap(find.text('delete'));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('delete-both')), findsNothing);
    expect(removed, isEmpty);
  });

  testWidgets('KeptBox only, or nothing at all: the phone untouched', (tester) async {
    await page(tester, [photo('here1')]);
    await tester.tap(find.text('delete'));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('delete-keptbox-only')));
    await tester.pumpAndSettle();
    expect(removed, isEmpty);
    // Closed without a choice: nothing is deleted anywhere.
    var asked = false;
    await tester.pumpWidget(MaterialApp(
      theme: themeOf(KB.dark, Brightness.dark),
      home: Scaffold(
        body: Builder(
          builder: (c) => TextButton(
            onPressed: () async => asked = await beforeDelete(c, [photo('here1')], api: api) == null,
            child: const Text('ask'),
          ),
        ),
      ),
    ));
    await tester.tap(find.text('ask'));
    await tester.pumpAndSettle();
    await tester.tapAt(const Offset(200, 20));
    await tester.pumpAndSettle();
    expect(asked, isTrue);
    expect(removed, isEmpty);
  });

  // The owner chose 2700 photos and waited five minutes: each was looked for on its own. Now what the backup
  // sent is known at once, and the rest are found in one look through the phone's list.
  test('thousands are looked for in one look, and what the backup sent is not looked for at all', () async {
    TestWidgetsFlutterBinding.ensureInitialized();
    final dir = Directory.systemTemp.createTempSync('phone-copies');
    final copies = PhoneCopies.instance;
    PhoneCopies.instance = PhoneCopies()..place = (() async => dir);
    addTearDown(() => PhoneCopies.instance = copies);
    final calls = <String>[];
    const channel = MethodChannel('keptbox/folders');
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(channel, (call) async {
      calls.add(call.method);
      if (call.method != 'findPhotos') return null;
      final names = (call.arguments['names'] as List).cast<String>(), sizes = (call.arguments['sizes'] as List).cast<int>();
      return {for (var i = 0; i < names.length; i++) if (names[i].startsWith('p1')) '${names[i]}|${sizes[i]}': 'found-${names[i]}'};
    });
    addTearDown(() => TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(channel, null));
    await PhoneCopies.instance.note('sent', 'asset-sent');
    final nodes = [photo('sent'), for (var i = 0; i < 300; i++) photo('p$i'), Node.fromJson({'id': 'doc', 'parent_id': 'root', 'name': 'a.pdf', 'kind': 'file', 'size': 10, 'mime': 'application/pdf', 'rev': 1, 'mtime': 1})];
    final found = await PhoneDelete().originals(nodes);
    expect(calls, ['findPhotos'], reason: 'one look, never one each');
    expect(found['sent'], 'asset-sent');
    expect(found['p1'], 'found-p1.jpg');
    expect(found.containsKey('p2'), isFalse);
    expect(found.containsKey('doc'), isFalse, reason: 'only photos and videos');
    // What was found is known the next time, without looking.
    calls.clear();
    final again = await PhoneDelete().originals([photo('p1')]);
    expect(again['p1'], 'found-p1.jpg');
    expect(calls, isEmpty);
  });
}
