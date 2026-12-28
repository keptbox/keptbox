import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart' show RenderParagraph;
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/phone_copies.dart';
import 'package:keptbox/phone_delete.dart';
import 'package:keptbox/phone_media.dart';
import 'package:keptbox/share_in.dart' show platform;
import 'package:keptbox/ui/theme.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:shared_preferences/shared_preferences.dart';

// K1765: deleting from KeptBox and this phone, asked only when something is also on the phone.

Node photo(String id) => Node.fromJson({'id': id, 'parent_id': 'root', 'name': '$id.jpg', 'kind': 'file', 'size': 10, 'mime': 'image/jpeg', 'rev': 1, 'mtime': 1});

class _Seen extends PhoneLibrary {
  @override
  Future<bool> access({bool ask = false}) async => true;
}

String sum(String s) => s.padRight(64, '0');

void main() {
  late List<(List<String>, bool)> removed;
  late Map<String, (String, int)?> onPhone; // what is in the phone's file now; the same as here unless said
  late List<bool> known;
  var away = false, sdk = 33;
  Object? answers; // sent in place of an answer
  late Map<String, String> says; // what the server says of a file; else whether it holds what its own name says
  // The server holds, of each photo here, what its own name says.
  final api = Api('https://k', token: 't', client: MockClient((r) async {
    if (away) throw const SocketException('no route');
    if (answers != null) return http.Response(answers is String ? answers! as String : jsonEncode(answers), 200);
    final body = jsonDecode(r.body) as Map;
    expect(r.url.path, endsWith('/files/compare'));
    known.add(body['known'] == true);
    return http.Response(jsonEncode({'items': [
      for (final i in body['items'] as List)
        {'id': i['id'], 'state': says[i['id']] ?? (i['sha256'] == sum(i['id'] as String) && i['size'] == 10 ? 'same' : 'other')},
    ]}), 200);
  }));
  setUp(() {
    removed = [];
    onPhone = {};
    known = [];
    says = {};
    away = false;
    answers = null;
    sdk = 33;
    PhoneDelete.instance = PhoneDelete()
      ..originals = ((nodes) async => {for (final n in nodes) if (n.id.startsWith('here')) n.id: 'asset-${n.id}'})
      ..sdk = (() async => sdk)
      ..read = ((asset) async {
        final (s, n) = onPhone.containsKey(asset) ? onPhone[asset] ?? ('', -1) : (asset.substring('asset-'.length), 10);
        return n < 0 ? null : (sha256: sum(s), size: n);
      })
      ..release = (() async {})
      ..present = ((assets) async => {for (final a in assets) a: 10})
      ..touched = ((assets) async => {for (final a in assets) a: 'then'})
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

  // Two at once: one waits for KeptBox while the next is chosen on another page. Each knows what it read itself.
  testWidgets('another delete begun meanwhile does not make this one forget what it read', (tester) async {
    for (final version in [33, 28]) {
      sdk = version;
      late BuildContext at;
      HowFar? how;
      await tester.pumpWidget(MaterialApp(
        key: UniqueKey(),
        theme: themeOf(KB.dark, Brightness.dark),
        home: Scaffold(body: Builder(builder: (c) {
          at = c;
          return TextButton(onPressed: () async => how = await beforeDelete(c, [photo('here1'), photo('here2')], api: api), child: const Text('delete'));
        })),
      ));
      await tester.tap(find.text('delete'));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('delete-both')));
      await tester.pumpAndSettle();
      expect(how!.phone, hasLength(2));
      // KeptBox is still deleting. The photo is edited, and something else is deleted meanwhile.
      onPhone['asset-here1'] = ('edited', 10);
      PhoneDelete.instance.touched = (assets) async => {for (final a in assets) a: a == 'asset-here1' ? 'now' : 'then'};
      await beforeDelete(at, [photo('b')], api: api);
      if (!at.mounted) return;
      final went = afterDelete(at, how!, {'here1', 'here2'});
      await tester.pumpAndSettle();
      expect(await went, (went: 1, left: 1), reason: 'Android $version');
      expect(removed.removeLast().$1, ['asset-here2']);
      expect(find.text('Changed on this phone just now, so it stays: 1'), findsOneWidget);
      onPhone.clear();
      PhoneDelete.instance.touched = (assets) async => {for (final a in assets) a: 'then'};
    }
  });

  // KeptBox's delete waits for the server, and the phone may be used meanwhile (the security round before 0.10.0).
  testWidgets('one edited on the phone while KeptBox was deleting stays there, and that is said', (tester) async {
    for (final version in [33, 28]) {
      sdk = version;
      removed = [];
      var looks = 0;
      PhoneDelete.instance.present = (assets) async => {
        for (final a in assets) a: a == 'asset-here2' && looks > 0 ? 12 : 10,
      }..forEach((_, _) => looks++);
      await page(tester, [photo('here1'), photo('here2')]);
      await tester.tap(find.text('delete'));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('delete-both')));
      await tester.pumpAndSettle();
      expect(removed.single.$1, ['asset-here1']);
      expect(find.text('Changed on this phone just now, so it stays: 1'), findsOneWidget);
      await tester.tap(find.text('Close'));
      await tester.pumpAndSettle();
    }
  });

  // Turned, or its place taken out: the file can be just as long as before.
  testWidgets('one edited meanwhile to the very same length stays too', (tester) async {
    PhoneDelete.instance.remove = (assets, toTrash) async {
      removed.add((assets, toTrash));
      return assets.length;
    };
    await page(tester, [photo('here1'), photo('here2')]);
    await tester.tap(find.text('delete'));
    await tester.pumpAndSettle();
    var looks = 0;
    PhoneDelete.instance.touched = (assets) async => {for (final a in assets) a: a == 'asset-here2' && looks > 0 ? 'later' : 'then'}..forEach((_, _) => looks++);
    final read = PhoneDelete.instance.read, reads = <String>[];
    PhoneDelete.instance.read = (asset) async {
      reads.add(asset);
      return asset == 'asset-here2' && reads.where((a) => a == asset).length > 1 ? (sha256: sum('edited'), size: 10) : await read(asset);
    };
    await tester.tap(find.byKey(const ValueKey('delete-both')));
    await tester.pumpAndSettle();
    expect(removed.single.$1, ['asset-here1']);
    expect(reads, ['asset-here1', 'asset-here2', 'asset-here2'], reason: 'only the one that was touched is read again');
    expect(find.text('Changed on this phone just now, so it stays: 1'), findsOneWidget);
  });

  testWidgets('one that was only touched, as a favorite is, goes', (tester) async {
    var looks = 0;
    PhoneDelete.instance.touched = (assets) async => {for (final a in assets) a: '${looks++}'};
    await page(tester, [photo('here1')]);
    await tester.tap(find.text('delete'));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('delete-both')));
    await tester.pumpAndSettle();
    expect(removed.single.$1, ['asset-here1']);
  });

  testWidgets('a phone that cannot say how long its files are has them read again', (tester) async {
    PhoneDelete.instance.present = (_) async => null;
    var reads = 0;
    final read = PhoneDelete.instance.read;
    PhoneDelete.instance.read = (asset) async => ++reads > 2 && asset == 'asset-here2' ? (sha256: sum('edited'), size: 10) : await read(asset);
    await page(tester, [photo('here1'), photo('here2')]);
    await tester.tap(find.text('delete'));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('delete-both')));
    await tester.pumpAndSettle();
    expect(removed.single.$1, ['asset-here1']);
  });

  // Android writes down how long a new photo is a while after it is there, and says 0 until then.
  testWidgets('one whose length the phone learns meanwhile did not change', (tester) async {
    var looks = 0;
    PhoneDelete.instance.present = (assets) async => {for (final a in assets) a: looks == 0 ? 0 : 10}..forEach((_, _) => looks++);
    await page(tester, [photo('here1')]);
    await tester.tap(find.text('delete'));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('delete-both')));
    await tester.pumpAndSettle();
    expect(removed.single.$1, ['asset-here1']);
  });

  testWidgets('a look that was given up says nothing of the next delete', (tester) async {
    await page(tester, [photo('here1')]);
    onPhone = {'asset-here1': ('edited', 11)};
    await tester.tap(find.text('delete'));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('delete-both')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Cancel'));
    await tester.pumpAndSettle();
    PhoneDelete.instance.present = (assets) async => {for (final a in assets) a: 12};
    onPhone = {};
    await tester.tap(find.text('delete'));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('delete-both')));
    await tester.pumpAndSettle();
    expect(removed.single.$1, ['asset-here1']);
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
    expect(find.text('KeptBox has no identical copy of 3'), findsOneWidget);
    expect(find.textContaining('Different in KeptBox: 2\nCould not be read on this phone: 1'), findsOneWidget);
    expect(removed, isEmpty);
    await tester.tap(find.text('Keep these'));
    await tester.pumpAndSettle();
    expect(removed.single.$1, ['asset-here1', 'asset-here5']);
    expect(known, [true]);
    // The person may want them gone all the same: it was "nothing was deleted" and no way on (2026-12-23).
    removed.clear();
    for (final cancel in [true, false]) {
      await tester.tap(find.text('delete'));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('delete-both')));
      await tester.pumpAndSettle();
      await tester.tap(find.text(cancel ? 'Cancel' : 'Delete anyway'));
      await tester.pumpAndSettle();
      if (cancel) expect(removed, isEmpty);
    }
    expect(removed.single.$1, [for (var i = 1; i <= 5; i++) 'asset-here$i']);
  });

  testWidgets('a server that does not answer leaves the phone as it is', (tester) async {
    away = true;
    await page(tester, [photo('here1')]);
    await tester.tap(find.text('delete'));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('delete-both')));
    await tester.pumpAndSettle();
    await tester.pump(const Duration(seconds: 3)); // asked twice more
    await tester.pumpAndSettle();
    expect(find.text('KeptBox did not answer. Nothing was deleted.'), findsOneWidget);
    expect(find.text('Delete anyway'), findsNothing, reason: 'nobody knows whether KeptBox has it');
    expect(removed, isEmpty);
    await tester.pump(const Duration(seconds: 6));
  });

  testWidgets('what is no answer to the question deletes nothing, and leaves no window waiting', (tester) async {
    for (final odd in ['<html>Sign in to this network</html>', {'items': []}, {'items': null}, {}, [], {'items': [{'id': 'here1'}]}, {'items': [{'state': 'same'}, {'state': 'same'}]}]) {
      answers = odd;
      await page(tester, [photo('here1')]);
      await tester.tap(find.text('delete'));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('delete-both')));
      await tester.pumpAndSettle();
      await tester.pump(const Duration(seconds: 3));
      await tester.pumpAndSettle();
      expect(find.text('KeptBox did not answer. Nothing was deleted.'), findsOneWidget, reason: '$odd');
      expect(find.byType(AlertDialog), findsNothing, reason: '$odd');
      expect(removed, isEmpty, reason: '$odd');
      await tester.pump(const Duration(seconds: 6));
      await tester.pumpWidget(const SizedBox());
    }
  });

  testWidgets('a line that drops for a moment does not stop a delete', (tester) async {
    away = true;
    await page(tester, [photo('here1')]);
    await tester.tap(find.text('delete'));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('delete-phone-only')));
    await tester.pump(const Duration(milliseconds: 100));
    away = false;
    await tester.pump(const Duration(milliseconds: 600));
    await tester.pumpAndSettle();
    expect(removed.single.$1, ['asset-here1']);
    await tester.pump(const Duration(seconds: 6));
  });

  // Turned or cropped in KeptBox, its length was another one than the phone's: "could not verify", every time.
  testWidgets('a photo edited in KeptBox goes from the phone without a question', (tester) async {
    says = {'here1': 'edited'};
    await page(tester, [photo('here1')]);
    await tester.tap(find.text('delete'));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('delete-phone-only')));
    await tester.pumpAndSettle();
    expect(find.text('Delete anyway'), findsNothing);
    expect(removed.single.$1, ['asset-here1']);
    await tester.pump(const Duration(seconds: 6));
  });

  testWidgets('one that left the phone meanwhile is no question and no failure', (tester) async {
    onPhone = {'asset-here1': null};
    PhoneDelete.instance.present = (assets) async => {for (final a in assets) if (a != 'asset-here1') a: 10};
    await page(tester, [photo('here1'), photo('here2')]);
    await tester.tap(find.text('delete'));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('delete-both')));
    await tester.pumpAndSettle();
    expect(find.text('Delete anyway'), findsNothing);
    expect(removed.single.$1, ['asset-here2']);
    await tester.pump(const Duration(seconds: 6));
  });

  testWidgets('a server from before the question is asked by content, as it was', (tester) async {
    final asked = <String>[];
    final old = Api('https://k', token: 't', client: MockClient((r) async {
      asked.add(r.url.path.split('/').last);
      if (asked.last == 'compare') return http.Response('{"error":{"code":"not_found","message":"x"}}', 404);
      return http.Response(jsonEncode({'items': [for (final i in (jsonDecode(r.body) as Map)['items'] as List) if (i['sha256'] == sum('here1')) {...i as Map, 'id': 'x'}]}), 200);
    }));
    final states = await tester.runAsync(() => PhoneDelete.instance.compare(old, {'here1': 'asset-here1', 'here2': 'asset-here2'}, known: true));
    expect(states, {'here1': PhoneSame.same, 'here2': PhoneSame.other});
    expect(asked, ['compare', 'verify']);
  });

  // The photo was on both, and went to KeptBox's trash without a word (the owner, 2026-12-23): the look through the
  // phone had failed, and that was taken for "not on this phone".
  testWidgets('a phone that does not answer is not a phone without the photo', (tester) async {
    PhoneLibrary.instance = _Seen();
    addTearDown(() => PhoneLibrary.instance = PhoneLibrary());
    var tries = 0;
    PhoneDelete.instance.originals = (_) async {
      tries++;
      throw PlatformException(code: 'busy');
    };
    final got = <Object?>[];
    await tester.pumpWidget(MaterialApp(
      theme: themeOf(KB.dark, Brightness.dark),
      home: Scaffold(body: Builder(builder: (c) => TextButton(onPressed: () async => got.add(await beforeDelete(c, [photo('here1')], api: api)), child: const Text('ask')))),
    ));
    for (final yes in [false, true]) {
      await tester.tap(find.text('ask'));
      await tester.pumpAndSettle();
      expect(find.text('Delete from KeptBox only?'), findsOneWidget);
      await tester.tap(find.text(yes ? 'Delete' : 'Cancel'));
      await tester.pumpAndSettle();
    }
    expect(tries, 4, reason: 'looked twice each time');
    expect(got.first, isNull);
    expect((got.last! as HowFar).phone, isEmpty);
    expect(removed, isEmpty);
  });

  testWidgets('only what goes from both is red', (tester) async {
    for (final merged in [false, true]) {
      await tester.pumpWidget(MaterialApp(
        theme: themeOf(KB.dark, Brightness.dark),
        home: Scaffold(body: Builder(builder: (c) => TextButton(
          onPressed: () => merged ? choosePhotoDelete(c, phone: true, server: true, toTrash: true) : askHowFar(c, here: 1, all: 1, phoneTrash: true),
          child: const Text('ask'),
        ))),
      ));
      await tester.tap(find.text('ask'));
      await tester.pumpAndSettle();
      Color? of(IconData i) => tester.widget<Icon>(find.byIcon(i)).color;
      expect((of(LucideIcons.smartphone), of(LucideIcons.cloud), of(LucideIcons.trash2)), (KB.dark.text, KB.dark.text, KB.dark.danger), reason: '$merged');
      Color word(IconData i) => tester.renderObject<RenderParagraph>(find.descendant(of: find.ancestor(of: find.byIcon(i), matching: find.byType(ListTile)), matching: find.byType(RichText)).at(1)).text.style!.color!;
      expect((word(LucideIcons.smartphone) == KB.dark.danger, word(LucideIcons.cloud) == KB.dark.danger, word(LucideIcons.trash2)), (false, false, KB.dark.danger), reason: 'the words, $merged');
      await tester.tapAt(const Offset(200, 20));
      await tester.pumpAndSettle();
    }
  });

  testWidgets('a long check shows how far it is, and Cancel leaves everything where it was', (tester) async {
    final hold = Completer<void>();
    addTearDown(() => hold.isCompleted ? null : hold.complete());
    final read = PhoneDelete.instance.read;
    PhoneDelete.instance.read = (a) async {
      if (a == 'asset-here2') await hold.future;
      return read(a);
    };
    HowFar? how = (phone: {'never': 'set'}, toTrash: true, looks: {});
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

  // 2026-12-23, the owner: from the largest files, only the phone's copy is to go.
  testWidgets('from this phone only: KeptBox keeps them, and only what it surely has goes', (tester) async {
    onPhone = {'asset-here2': ('edited', 10)};
    HowFar? how = (phone: {'never': 'set'}, toTrash: true, looks: {});
    Future<void> ask(List<Node> nodes) async {
      await tester.pumpWidget(MaterialApp(
        theme: themeOf(KB.dark, Brightness.dark),
        home: Scaffold(body: Builder(builder: (c) => TextButton(onPressed: () async => how = await beforeDelete(c, nodes, api: api), child: const Text('ask')))),
      ));
      await tester.tap(find.text('ask'));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('delete-phone-only')));
      await tester.pumpAndSettle();
    }

    await ask([photo('here1'), photo('here2'), photo('a')]);
    expect(find.text('KeptBox has no identical copy of this one'), findsOneWidget);
    expect(removed, isEmpty);
    await tester.tap(find.text('Keep it'));
    await tester.pumpAndSettle();
    expect((removed.single.$1.single, removed.single.$2), ('asset-here1', true));
    expect(how, isNull, reason: 'nothing for KeptBox to delete');

    removed.clear();
    await ask([photo('here2')]);
    expect(find.text('The one in KeptBox is different.\nThe phone\'s trash keeps what you delete for 30 days.'), findsOneWidget);
    expect(find.text('Keep it'), findsNothing, reason: 'the only one: Cancel keeps it');
    await tester.tap(find.text('Cancel'));
    await tester.pumpAndSettle();
    expect(removed, isEmpty);
    away = true;
    await ask([photo('here1')]);
    await tester.pump(const Duration(seconds: 3));
    expect(removed, isEmpty);
    await tester.pump(const Duration(seconds: 6));
  });

  testWidgets('iOS: to Recently Deleted, never "for good", whatever Android version it reports', (tester) async {
    sdk = 0;
    PhoneDelete.instance.ios = true;
    await page(tester, [photo('here1')]);
    await tester.tap(find.text('delete'));
    await tester.pumpAndSettle();
    expect(find.textContaining('for good'), findsNothing);
    await tester.tap(find.byKey(const ValueKey('delete-both')));
    await tester.pumpAndSettle();
    expect(removed.single.$2, isTrue);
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
    SharedPreferences.setMockInitialValues({});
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

  test('found by what any part of the app wrote down, only if it is on the phone now, also when it was edited here', () async {
    TestWidgetsFlutterBinding.ensureInitialized();
    SharedPreferences.setMockInitialValues({});
    final dir = Directory.systemTemp.createTempSync('phone-copies'), before = PhoneCopies.instance;
    PhoneCopies make() => PhoneCopies()..place = (() async => dir);
    PhoneCopies.instance = make();
    addTearDown(() => PhoneCopies.instance = before);
    expect(await PhoneCopies.instance.knownAsset('here1'), isNull); // looked at once already, as the app has
    // The backup in the background is another program: it writes, and this one has to see it.
    await make().writeReceipts({'here1': (asset: 'a1', size: 10), 'gone': (asset: 'a-gone', size: 10), 'turned': (asset: 'a-turned', size: 10), 'replaced': (asset: 'a-replaced', size: 10)});
    await make().noteAll({'noted': 'a-noted'});
    final looked = <String>[];
    const channel = MethodChannel('keptbox/folders');
    final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(channel, (call) async {
      final names = (call.arguments['names'] as List).cast<String>(), sizes = (call.arguments['sizes'] as List).cast<int>();
      looked.addAll([for (var i = 0; i < names.length; i++) '${names[i]}|${sizes[i]}']);
      return {if (names.contains('cut.jpg')) 'cut.jpg|10': 'a-cut'};
    });
    addTearDown(() => messenger.setMockMethodCallHandler(channel, null));
    Node edited(String id, int size, int? was) => Node.fromJson({'id': id, 'parent_id': 'root', 'name': '$id.jpg', 'kind': 'file', 'size': size, 'mime': 'image/jpeg', 'rev': 2, 'mtime': 1, 'edited_from': ?was});
    final all = [photo('here1'), photo('gone'), photo('noted'), edited('turned', 25, 10), edited('replaced', 25, null), edited('cut', 7, 10)];
    PhoneDelete.instance.present = (assets) async => {for (final a in assets) if (a != 'a-gone') a: 10};
    expect(await PhoneDelete().originals(all), {'here1': 'a1', 'noted': 'a-noted', 'turned': 'a-turned', 'cut': 'a-cut'});
    expect(looked, ['gone.jpg|10', 'replaced.jpg|25', 'cut.jpg|7', 'cut.jpg|10']);
    // And what this one writes down does not take away what the other did.
    expect((await make().knownIds()), containsAll(['noted', 'cut']));
    PhoneDelete.instance.present = (_) async => null;
    expect((await PhoneDelete().originals(all))['gone'], 'a-gone', reason: 'the phone did not say: it is read before it is deleted');
  });

  group('merged photo selection', () {
    late List<String> trashed;
    late bool refuse, consent;
    late Api mergedApi;

    setUp(() {
      trashed = [];
      refuse = false;
      consent = true;
      PhoneDelete.instance.remove = (assets, toTrash) async {
        removed.add((assets, toTrash));
        return consent ? assets.length : 0;
      };
      mergedApi = Api('https://k', client: MockClient((r) async {
        final body = jsonDecode(r.body) as Map;
        if (r.url.path.endsWith('/compare')) {
          return http.Response(jsonEncode({'items': [
            for (final item in body['items'] as List) {'id': item['id'], 'state': item['sha256'] == sum('here') ? 'same' : 'other'},
          ]}), 200);
        }
        expect(r.url.path, endsWith('/nodes/trash'));
        final ids = [for (final item in body['items'] as List) item['id'] as String];
        final gone = ids.where((id) => !(refuse && id == 'here')).toList();
        trashed.addAll(gone);
        return http.Response(jsonEncode({'trashed': gone, 'refused': [
          for (final id in ids)
            if (!gone.contains(id)) {'id': id, 'code': 'revision', 'message': 'File changed'},
        ]}), 200);
      }));
    });

    Future<void> start(WidgetTester tester, List<Node> nodes, Map<String, String> phone) async {
      await tester.pumpWidget(MaterialApp(
        theme: themeOf(KB.dark, Brightness.dark),
        home: Scaffold(body: Builder(builder: (c) => TextButton(
          onPressed: () => deletePhotos(c, mergedApi, nodes, phone),
          child: const Text('Delete selection'),
        ))),
      ));
      await tester.tap(find.text('Delete selection'));
      await tester.pumpAndSettle();
    }

    testWidgets('phone-only calls Android immediately and reports if consent was denied', (tester) async {
      for (final granted in [false, true]) {
        consent = granted;
        var changed = !granted;
        await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Scaffold(body: Builder(builder: (c) => TextButton(
          onPressed: () async => changed = await deletePhotos(c, mergedApi, [], {'phone:1': 'asset-alone'}),
          child: const Text('Delete selection'),
        )))));
        await tester.tap(find.text('Delete selection'));
        await tester.pumpAndSettle();
        expect(find.text('From this phone'), findsNothing);
        expect(trashed, isEmpty);
        final (assets, toTrash) = removed.removeLast();
        expect(assets, ['asset-alone']);
        expect(toTrash, isTrue);
        expect(changed, granted);
      }
    });

    testWidgets('server-only offers KeptBox trash and never calls Android', (tester) async {
      await start(tester, [photo('remote')], {});
      expect(find.text('From this phone'), findsNothing);
      expect(find.text('From both'), findsNothing);
      await tester.tap(find.text('From KeptBox'));
      await tester.pumpAndSettle();
      expect(trashed, ['remote']);
      expect(removed, isEmpty);
      expect(find.text('Undo'), findsOneWidget);
    });

    testWidgets('trashing a paired server copy leaves the receipt available for restore', (tester) async {
      final place = Directory.systemTemp.createTempSync('kept-photo-receipt');
      final previous = PhoneCopies.instance;
      final copies = PhoneCopies.instance = PhoneCopies()..place = () async => place;
      addTearDown(() {
        PhoneCopies.instance = previous;
        place.deleteSync(recursive: true);
      });
      const receipt = {'here': (asset: 'asset-here', size: 10)};
      await tester.runAsync(() => copies.writeReceipts(receipt));
      await start(tester, [photo('here')], {'here': 'asset-here'});
      await tester.tap(find.text('From KeptBox'));
      await tester.pumpAndSettle();
      expect(trashed, ['here']);
      expect(removed, isEmpty);
      expect(await tester.runAsync(() => copies.receipts({})), receipt);
    });

    testWidgets('a mixed selection offers all three and honors phone-only', (tester) async {
      await start(tester, [photo('here'), photo('remote')], {'here': 'asset-here', 'phone:1': 'asset-alone'});
      expect(find.text('From this phone'), findsOneWidget);
      expect(find.text('From KeptBox'), findsOneWidget);
      expect(find.text('From both'), findsOneWidget);
      await tester.tap(find.text('From this phone'));
      await tester.pumpAndSettle();
      expect(trashed, isEmpty);
      expect(removed.single.$1, ['asset-here', 'asset-alone']);
      expect(removed.single.$2, isTrue);
    });

    testWidgets('both protects the paired original when the server refuses its trash', (tester) async {
      refuse = true;
      await start(tester, [photo('here'), photo('remote')], {'here': 'asset-here', 'phone:1': 'asset-alone'});
      await tester.tap(find.text('From both'));
      await tester.pumpAndSettle();
      expect(trashed, ['remote']);
      expect(removed.single.$1, ['asset-alone']);
      expect(removed.single.$2, isTrue);
    });

    testWidgets('an edited phone copy is kept when verification fails', (tester) async {
      onPhone['asset-here'] = ('edited', 10);
      await start(tester, [photo('here')], {'here': 'asset-here'});
      await tester.tap(find.text('From both'));
      await tester.pumpAndSettle();
      expect(trashed, isEmpty);
      expect(removed, isEmpty);
      await tester.tap(find.text('Keep it'));
      await tester.pumpAndSettle();
      expect(trashed, ['here']);
      expect(removed, isEmpty);
    });

    // Its badge said backed up, and the copy is gone: the phone's is the only one. It is said, and the person decides.
    testWidgets('a photo whose copy is gone goes only after that is said', (tester) async {
      Future<void> press(Map<String, String> phone, List<Node> nodes, String? from, String then) async {
        await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Scaffold(body: Builder(builder: (c) => TextButton(
          onPressed: () => deletePhotos(c, mergedApi, nodes, phone, held: {'phone:9': (asset: 'asset-last', why: PhoneSame.gone)}),
          child: const Text('Delete selection'),
        )))));
        await tester.tap(find.text('Delete selection'));
        await tester.pumpAndSettle();
        if (from != null) {
          await tester.tap(find.text(from));
          await tester.pumpAndSettle();
        }
        expect(find.textContaining('It is no longer in KeptBox.'), findsOneWidget);
        expect(trashed, isEmpty);
        expect(removed, isEmpty);
        await tester.tap(find.text(then));
        await tester.pumpAndSettle();
      }

      await press({}, [], null, 'Cancel');
      expect(removed, isEmpty);
      await press({}, [], null, 'Delete anyway');
      expect(removed.removeLast().$1, ['asset-last']);
      await press({'here': 'asset-here'}, [photo('here')], 'From both', 'Keep it');
      expect(removed.removeLast().$1, ['asset-here']);
      expect(trashed, ['here']);
      trashed.clear();
      await press({'here': 'asset-here', 'phone:1': 'asset-alone'}, [photo('here')], 'From this phone', 'Delete anyway');
      expect(removed.removeLast().$1, unorderedEquals(['asset-here', 'asset-alone', 'asset-last']));
      expect(trashed, isEmpty);
    });
  });

  test('what is read ahead for one account is never word for the next, and the next asks its own server', () async {
    final late = Completer<http.Response>();
    final first = Api('https://k', token: 'a', client: MockClient((r) => late.future)), asked = <String>[];
    final second = Api('https://k', token: 'b', client: MockClient((r) async {
      final items = (jsonDecode(r.body) as Map)['items'] as List;
      asked.addAll([for (final i in items) i['id'] as String]);
      return http.Response(jsonEncode({'items': [for (final i in items) {'id': i['id'], 'state': 'gone'}]}), 200);
    }));
    final phone = PhoneDelete.instance;
    phone.ahead(first, () => const [MapEntry('n1', 'asset-n1')]);
    await pumpEventQueue();
    phone.forgetAhead(); // signed out while the server was still reading
    phone.ahead(second, () => const [MapEntry('n2', 'asset-n2')]);
    await pumpEventQueue();
    expect(asked, ['n2'], reason: 'the one signed in now is not kept waiting for the other, nor asked about at its server');
    late.complete(http.Response(jsonEncode({'items': [{'id': 'n1', 'state': 'same'}]}), 200));
    await pumpEventQueue();
    expect(await phone.compare(second, {'n1': 'asset-n1'}, known: false), {'n1': PhoneSame.gone});
  });

  // It was read and compared while the person still chose: that was up to half an hour ago, and this is for good.
  test('what was read ahead is still asked about at the delete, by what the server wrote down', () async {
    final phone = PhoneDelete.instance;
    Future<void> ahead() async {
      phone.ahead(api, () => const [MapEntry('n1', 'asset-n1')]);
      await pumpEventQueue();
    }

    await ahead();
    expect(await phone.compare(api, {'n1': 'asset-n1'}, known: false), {'n1': PhoneSame.same});
    expect(known, [false, true], reason: 'read from its disk once, then only looked up');
    says['n1'] = 'gone';
    expect(await phone.compare(api, {'n1': 'asset-n1'}, known: false), {'n1': PhoneSame.gone});
    says.clear();
    away = true;
    expect(await phone.compare(api, {'n1': 'asset-n1'}, known: false), {'n1': PhoneSame.away});
  });

  test('with nothing chosen for a moment, what is chosen next is still read ahead', () async {
    final phone = PhoneDelete.instance;
    phone.ahead(api, () => const []);
    await pumpEventQueue();
    phone.ahead(api, () => const [MapEntry('n1', 'asset-n1')]);
    await pumpEventQueue();
    expect(known, hasLength(1));
  });

  test('copy lookup batches only receipt-backed phone tiles and reports each batch', () async {
    final requested = <String>[], progress = <(int, int)>[];
    final api = Api('https://k', client: MockClient((r) async {
      final id = r.url.pathSegments.last;
      requested.add(id);
      return http.Response(jsonEncode(photo(id).toJson()), 200);
    }));
    final nodes = [photo('server'), photo('phone:new'), for (var i = 0; i < 27; i++) photo('phone:$i')];
    final sorted = await sortPhotoSelection(api, nodes,
      phoneOf: (node) => !node.id.startsWith('phone:') ? null
          : (asset: node.id, backup: node.id == 'phone:new' ? null : 'server-${node.id}', size: 10),
      assetOf: (_) => null,
      matches: (_, node, size) => node.size == size,
      progress: (done, total) => progress.add((done, total)), stop: () => false);
    expect(progress, [(0, 27), (24, 27), (27, 27)]);
    expect(requested, unorderedEquals([for (var i = 0; i < 27; i++) 'server-phone:$i']));
    expect(sorted.held, isEmpty);
    expect(sorted.server, hasLength(28));
    expect(sorted.phone, hasLength(28));
  });

  // The same picture twice on the phone is one file on the server, and one receipt: the second took the first one's place.
  testWidgets('two photos of the phone that are one file on the server both go, each looked at', (tester) async {
    final phones = {'t-1': 'asset-here1', 't-2': 'asset-here1b'};
    onPhone = {'asset-here1b': ('here1', 10)};
    final server = Api('https://k', token: 't', client: MockClient((r) async => r.method == 'GET'
        ? http.Response(jsonEncode(photo('here1').toJson()), 200)
        : http.Response(jsonEncode({'items': [for (final i in (jsonDecode(r.body) as Map)['items'] as List) {'id': i['id'], 'state': i['sha256'] == sum('here1') ? 'same' : 'other'}]}), 200)));
    for (final group in [1, 24]) { // together, and in two of the groups that are asked about one after another
      final sorted = await sortPhotoSelection(server, [photo('t-1'), for (var i = 1; i < group; i++) photo('t-1'), photo('t-2')],
          phoneOf: (n) => (asset: phones[n.id]!, backup: 'here1', size: 10), assetOf: (_) => null, matches: (_, _, _) => true, progress: (_, _) {}, stop: () => false);
      expect(sorted.phone.values, unorderedEquals(phones.values));
      expect(sorted.server.keys, ['here1']);
      for (final edited in [false, true]) {
        removed = [];
        onPhone['asset-here1b'] = (edited ? 'edited' : 'here1', 10);
        await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Scaffold(body: Builder(builder: (c) => TextButton(onPressed: () => deletePhotos(c, server, sorted.server.values.toList(), sorted.phone, twins: sorted.twins), child: const Text('delete'))))));
        await tester.tap(find.text('delete'));
        await tester.pumpAndSettle();
        await tester.tap(find.text('From this phone'));
        await tester.pumpAndSettle();
        if (edited) {
          expect(find.text('KeptBox has no identical copy of this one'), findsOneWidget);
          await tester.tap(find.byKey(const ValueKey('rest-stay')));
          await tester.pumpAndSettle();
        }
        expect(removed.single.$1, unorderedEquals(edited ? ['asset-here1'] : phones.values));
        await tester.pump(const Duration(seconds: 9));
      }
    }
  });

  test('one that came to the phone after it was looked for is found, and one that is another picture now is not taken', () async {
    var onIt = {'n2': 'a2'}, sizes = {'a2': 10}, now = DateTime(2026);
    var looks = <String>[];
    final delete = PhoneDelete()
      ..clock = (() => now)
      ..originals = ((nodes) async {
        looks.addAll([for (final n in nodes) n.id]);
        return {for (final n in nodes) if (n.isOf(sizes[onIt[n.id]] ?? -1)) n.id: onIt[n.id]!};
      })
      ..present = ((assets) async => {for (final a in assets) a: ?sizes[a]});
    delete.expect([photo('n1'), photo('n2')]);
    await Future<void>.delayed(const Duration(milliseconds: 250));
    looks = [];
    expect(await delete.originalsNow([photo('n1'), photo('n2')]), {'n2': 'a2'});
    expect(looks, isEmpty, reason: 'just looked for: it is there at once');
    now = now.add(const Duration(seconds: 30));
    onIt = {'n1': 'a1', 'n2': 'a2'};
    sizes = {'a1': 10, 'a2': 99};
    expect(await delete.originalsNow([photo('n1'), photo('n2')]), {'n1': 'a1'});
  });

  // rev-photos2 1: a receipt outlived its server copy. The badge still said backed up; "From both" deleted the
  // phone's only copy. Such a tile is held back, and its receipt goes.
  group('sorting a merged delete', () {
    Api serving(Map<String, Object> answers) => Api('https://k', token: 't', client: MockClient((r) async {
      final id = r.url.pathSegments.last;
      final a = answers[id];
      if (a is int) return http.Response('{"error":{"code":"x","message":"x"}}', a);
      if (a is SocketException) throw a;
      return http.Response(jsonEncode(a), 200);
    }));
    final tiles = {'t-gone': 'gone', 't-changed': 'changed', 't-ok': 'ok', 't-off': 'off', 't-new': null};
    final nodes = [for (final id in tiles.keys) photo(id), photo('server')];
    Future<DeleteSort> sort(Api api, [List<Node>? only]) => sortForDelete(api, only ?? nodes,
      phoneOf: (n) => tiles.containsKey(n.id) ? (asset: 'a-${n.id}', backup: tiles[n.id], size: 10) : null,
      assetOf: (n) => null,
      matches: (id, other, size) => other.size == size);

    test('a tile whose copy is gone or changed is held back, and without an answer nothing goes; only a gone one loses its receipt', () async {
      final api = serving({
        'gone': 404,
        'changed': {'id': 'changed', 'parent_id': 'root', 'name': 'c.jpg', 'kind': 'file', 'size': 99, 'mime': 'image/jpeg', 'rev': 1, 'mtime': 1},
        'ok': {'id': 'ok', 'parent_id': 'root', 'name': 'ok.jpg', 'kind': 'file', 'size': 10, 'mime': 'image/jpeg', 'rev': 1, 'mtime': 1},
        'off': const SocketException('no network'),
      });
      await expectLater(sort(api), throwsA(isA<ApiError>()), reason: 'no answer: nothing is known, and nothing goes');
      final s = await sort(api, [for (final n in nodes) if (n.id != 't-off') n]);
      expect(s.held, {'t-gone': (asset: 'a-t-gone', why: PhoneSame.gone), 't-changed': (asset: 'a-t-changed', why: PhoneSame.other)});
      expect(s.gone, {'gone'});
      expect(s.phone, {'ok': 'a-t-ok', 't-new': 'a-t-new'});
      expect(s.server.keys.toSet(), {'ok', 'server'});
    });

    test('any other server answer stops the whole delete', () async {
      await expectLater(sort(serving({'gone': 500}), [photo('t-gone')]), throwsA(isA<ApiError>()));
    });
  });

  // Android 10 took a photo off its list, said yes, and left the file on the phone; 9 and older let nothing go at all, for the
  // permission was never asked (the trial on Android 9 and 10, 2026-12-26). There the app deletes by itself and looks after it.
  group('Android 10 and older', () {
    final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    const library = MethodChannel('com.fluttercandies/photo_manager');
    Object? gone;
    var let = true;
    void Function()? meanwhile; // while Android's question is on the screen
    late List<MethodCall> asked;
    setUp(() {
      asked = [];
      let = true;
      meanwhile = null;
      PhoneDelete.instance.remove = PhoneDelete().remove;
      messenger.setMockMethodCallHandler(platform, (c) async {
        asked.add(c);
        if (c.method == 'mayDeleteMedia') {
          meanwhile?.call();
          return let;
        }
        return gone;
      });
      messenger.setMockMethodCallHandler(library, (c) async {
        asked.add(c);
        return [for (final id in (c.arguments as Map)['ids'] as List) id];
      });
    });
    tearDown(() {
      messenger.setMockMethodCallHandler(platform, null);
      messenger.setMockMethodCallHandler(library, null);
    });

    test('the app does it itself and says how many are really gone; from 11 on Android does', () async {
      for (final version in [24, 28, 29]) {
        sdk = version;
        asked = [];
        gone = {'gone': ['1'], 'now': {'2': '72'}};
        expect(await PhoneDelete.instance.remove(['1', '2'], false), 1, reason: 'Android $version: one of them is still there');
        expect([for (final c in asked) c.method], ['mayDeleteMedia', 'deleteMedia']);
        expect((asked.last.arguments as Map)['ids'], ['1', '2']);
        expect(PhoneDelete.instance.renumbered, {'2': '72'}, reason: 'the phone lists it anew, and it is the same photo');
      }
      sdk = 30;
      asked = [];
      expect(await PhoneDelete.instance.remove(['1', '2'], false), 2);
      expect([for (final c in asked) c.method], ['deleteWithIds']);
    });

    // The question can stand there for long, and what was compared before it is not what goes after it.
    test('one that changed while the phone asked stays', () async {
      sdk = 28;
      final p = PhoneDelete.instance;
      expect(await p.compare(api, {'a': 'asset-a', 'b': 'asset-b'}, known: false), {'a': PhoneSame.same, 'b': PhoneSame.same});
      meanwhile = () {
        onPhone['asset-a'] = ('another', 10);
        p.touched = (assets) async => {for (final a in assets) a: a == 'asset-a' ? 'now' : 'then'};
      };
      gone = {'gone': ['asset-b'], 'now': <String, String>{}};
      expect(await p.remove(['asset-a', 'asset-b'], false), 1);
      expect((asked.last.arguments as Map)['ids'], ['asset-b']);
    });

    test('and another delete begun while it asked changes nothing of that', () async {
      sdk = 28;
      final p = PhoneDelete.instance, looks = p.begin();
      await p.compare(api, {'a': 'asset-a', 'b': 'asset-b'}, known: false, looks: looks);
      await p.compare(api, {'c': 'asset-c'}, known: false); // one before the phone asked
      meanwhile = () {
        onPhone['asset-a'] = ('another', 10);
        p.touched = (assets) async => {for (final a in assets) a: a == 'asset-a' ? 'now' : 'then'};
        p.begin(); // and one while it asks
      };
      gone = {'gone': ['asset-b'], 'now': <String, String>{}};
      expect(await p.take(['asset-a', 'asset-b'], false, looks), 1);
      expect((asked.last.arguments as Map)['ids'], ['asset-b']);
    });

    testWidgets('not let, or nothing went: said in words, and never that it is deleted', (tester) async {
      sdk = 29;
      for (final (yes, why) in [(false, 'Allow access to photos in the phone settings.'), (true, 'Something went wrong')]) {
        let = yes;
        gone = {'gone': <String>[], 'now': <String, String>{}};
        await tester.pumpWidget(MaterialApp(
          key: UniqueKey(),
          theme: themeOf(KB.dark, Brightness.dark),
          home: Scaffold(body: Builder(builder: (context) => TextButton(onPressed: () => afterDelete(context, (phone: {'n': '1'}, toTrash: false, looks: {}), {'n'}, alone: true), child: const Text('go')))),
        ));
        await tester.tap(find.text('go'));
        await tester.pump();
        await tester.pump(const Duration(milliseconds: 300));
        expect(find.text('Not deleted from this phone: $why'), findsOneWidget);
        expect(find.textContaining('Deleted from this phone only'), findsNothing);
        await tester.pump(const Duration(seconds: 20));
      }
    });
  });
}
