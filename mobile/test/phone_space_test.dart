import 'dart:async';
import 'dart:convert';
import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/phone_copies.dart';
import 'package:keptbox/phone_delete.dart';
import 'package:keptbox/phone_match.dart';
import 'package:keptbox/phone_media.dart';
import 'package:keptbox/phone_space.dart';
import 'package:keptbox/screens/free_up.dart';
import 'package:keptbox/free_up_core.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:shared_preferences/shared_preferences.dart';

PhonePhoto _item(String id, int size, {bool video = false, int day = 1}) => PhonePhoto(id, '$id.${video ? 'mp4' : 'jpg'}', size, day * 86400000, video ? 'video/mp4' : 'image/jpeg', 'camera', 1, video);

class _Library extends PhoneLibrary {
  List<PhonePhoto> items = [];
  int looks = 0;
  @override
  Future<bool> access({bool ask = false}) async => true;
  @override
  Future<List<PhonePhoto>> page(bool video, String? album, PhonePhoto? last, int limit) async => last != null || (looks++) < 0 ? [] : [for (final p in items) if (p.video == video) p];
  @override
  Future<Uint8List?> thumbnail(String asset, bool video) async => null;
}

class _Copies extends PhoneCopies {
  Map<String, PhotoReceipt> found = {};
  @override
  Future<Map<String, PhotoReceipt>> receipts(Map<String, PhotoReceipt> recent, {bool keepTrashed = false}) async => {...found};
  @override
  Future<Map<String, String>> assets() async => all;
  Map<String, String> all = const {};
  @override
  Future<Set<String>> gone() async => const {};
}

class _Slow extends _Library {
  final go = Completer<void>();
  @override
  Future<List<PhonePhoto>> page(bool video, String? album, PhonePhoto? last, int limit) async {
    final had = await super.page(video, album, last, limit);
    await go.future;
    return had;
  }
}

/// Android counts from the top: one that comes in front pushes the last of a page onto the next.
class _Moving extends PhoneLibrary {
  _Moving(this.items);
  final List<PhonePhoto> items;
  @override
  Future<bool> access({bool ask = false}) async => true;
  @override
  Future<List<PhonePhoto>> page(bool video, String? album, PhonePhoto? last, int limit) async {
    if (video) return const [];
    final at = last == null ? 0 : items.indexWhere((p) => p.asset == last.asset) - 2;
    return items.skip(at).take(limit).toList();
  }
}

class _Edited extends PhoneDelete {
  @override
  void ahead(Api api, Iterable<MapEntry<String, String>> Function() wanted) {} // nothing is known when the bin is pressed

  @override
  Future<Set<String>> changedSince(Iterable<String> assets, [Looks? looks]) async => {for (final a in assets) if (a == 'film') a};
}

String _sum(String s) => s.codeUnits.map((c) => c.toRadixString(16)).join().padLeft(64, '0');

void main() {
  late _Library phone;
  late List<List<String>> removed;
  late List<bool> forGood;
  final reads = <String>[];
  final known = <Object?>[];
  var holds = true, away = false; // the server has the same file; it does not answer
  final api = Api('https://k', token: 't', client: MockClient((r) async {
    if (away) return http.Response('{}', 500);
    known.add((jsonDecode(r.body) as Map)['known']);
    final items = (jsonDecode(r.body) as Map)['items'] as List;
    return http.Response(jsonEncode({'items': [for (final i in items) {'id': (i as Map)['id'], 'state': holds && i['sha256'] == _sum((i['id'] as String).substring(2)) ? 'same' : 'other'}]}), 200);
  }));

  setUp(() {
    SharedPreferences.setMockInitialValues({});
    holds = true;
    away = false;
    removed = [];
    forGood = [];
    reads.clear();
    known.clear();
    PhoneSpace.instance = PhoneSpace();
    phone = _Library()..items = [_item('small', 10, day: 9), _item('film', 5 << 20, video: true, day: 3), _item('big', 3 << 20, day: 1), _item('alone', 2 << 20, day: 2)];
    PhoneLibrary.instance = phone;
    PhoneCopies.instance = _Copies()..found = {'n-film': (asset: 'film', size: 5 << 20), 'n-big': (asset: 'big', size: 3 << 20)};
    PhoneDelete.instance = PhoneDelete()
      ..sdk = (() async => 33)
      ..read = ((asset) async {
        reads.add(asset);
        return (sha256: _sum(asset), size: phone.items.firstWhere((p) => p.asset == asset).size);
      })
      ..release = (() async {})
      ..present = ((assets) async => {for (final p in phone.items) if (assets.contains(p.asset)) p.asset: p.size})
      ..touched = ((assets) async => {for (final a in assets) a: 'then'})
      ..remove = ((assets, toTrash) async {
        forGood.add(!toTrash);
        removed.add([...assets]..sort());
        phone.items.removeWhere((p) => assets.contains(p.asset));
        return assets.length;
      });
  });
  tearDown(() {
    PhoneLibrary.instance = PhoneLibrary();
    PhoneCopies.instance = PhoneCopies();
    PhoneDelete.instance = PhoneDelete();
  });

  Future<void> open(WidgetTester tester, [PhoneShow show = PhoneShow.safe]) async {
    tester.view.physicalSize = const Size(420, 900);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: FreeUpScreen(api: api, show: show)));
    await tester.pumpAndSettle();
  }

  Finder at(String asset) => find.byKey(ValueKey('media:$asset'));
  final delete = find.byKey(const ValueKey('phone-delete'));
  List<String> order(WidgetTester tester) {
    final found = {for (final p in phone.items) if (at(p.asset).evaluate().isNotEmpty) p.asset: tester.getTopLeft(at(p.asset))};
    return found.keys.toList()..sort((a, b) => (found[a]!.dy * 1000 + found[a]!.dx).compareTo(found[b]!.dy * 1000 + found[b]!.dx));
  }

  testWidgets('what KeptBox has is there at once, nothing chosen and nothing read for it', (tester) async {
    await open(tester);
    expect(order(tester), ['film', 'big']);
    expect(find.text('can go: 2 are on your server too'), findsOneWidget);
    expect([...reads, ...known, ...delete.evaluate()], isEmpty);
  });

  testWidgets('after a delete the rest is still there, and the phone is not looked through again', (tester) async {
    await open(tester);
    final looks = phone.looks;
    await tester.longPress(at('film'));
    await tester.pumpAndSettle();
    expect(reads, ['film'], reason: 'compared while one still chooses');
    await tester.tap(delete);
    await tester.pumpAndSettle();
    expect([removed, forGood], [[['film']], [true]]);
    expect(reads, ['film'], reason: 'once was enough');
    expect(known, [null, true], reason: 'the server read its own again, and said at the delete that it is still there');
    expect(order(tester), ['big']);
    expect(phone.looks, looks);
    expect(find.textContaining('Deleted from this phone: 1 · 5.0 MB freed. The server keeps them.'), findsOneWidget);
    await tester.pump(const Duration(seconds: 9));
  });

  testWidgets('only what is chosen goes, also after all were chosen and let go of again', (tester) async {
    await open(tester);
    await tester.tap(find.byTooltip('Select all'));
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('Deselect all'));
    await tester.pumpAndSettle();
    expect(delete, findsNothing);
    await tester.longPress(at('big'));
    await tester.pumpAndSettle();
    await tester.tap(delete);
    await tester.pumpAndSettle();
    expect(removed, [['big']]);
    expect(order(tester), ['film']);
    await tester.pump(const Duration(seconds: 9));
  });

  testWidgets('held and dragged on, all between are chosen; the list goes along at the edge', (tester) async {
    phone.items = [for (var i = 0; i < 90; i++) _item('p$i', 1000 - i)];
    PhoneCopies.instance = _Copies()..found = {for (final p in phone.items) 'n-${p.asset}': (asset: p.asset, size: p.size)};
    await open(tester);
    final finger = await tester.startGesture(tester.getCenter(at('p1')));
    await tester.pump(const Duration(milliseconds: 700));
    expect(find.text('1 selected'), findsOneWidget);
    await finger.moveTo(tester.getCenter(at('p6')));
    await tester.pump();
    expect(find.text('6 selected'), findsOneWidget);
    await finger.moveTo(tester.getCenter(at('p4')));
    await tester.pump();
    expect(find.text('4 selected'), findsOneWidget, reason: 'back again lets go of them');
    await finger.moveTo(const Offset(200, 860));
    for (var i = 0; i < 120; i++) {
      await tester.pump(const Duration(milliseconds: 16));
    }
    expect(at('p1'), findsNothing);
    final n = int.parse(tester.widget<Text>(find.textContaining(' selected')).data!.split(' ').first);
    expect(n, greaterThan(40));
    await finger.up();
    await tester.pumpAndSettle();
    expect(find.text('$n selected'), findsOneWidget);
  });

  testWidgets('opened over a page that shows the same numbers, it does not disturb that one while it is built', (tester) async {
    final space = PhoneSpace.instance;
    await tester.pumpWidget(MaterialApp(
      theme: themeOf(KB.dark, Brightness.dark),
      home: Builder(
        builder: (c) => Column(children: [
          ListenableBuilder(listenable: space, builder: (_, _) => Text('${space.safeCount} can go, looking ${space.looking}')),
          TextButton(onPressed: () => Navigator.push(c, MaterialPageRoute<void>(builder: (_) => FreeUpScreen(api: api))), child: const Text('open')),
        ]),
      ),
    ));
    await tester.tap(find.text('open'));
    await tester.pump();
    expect(tester.takeException(), isNull);
    await tester.pumpAndSettle();
    expect(find.byType(FreeUpScreen), findsOneWidget);
    expect(space.looking, isFalse);
  });

  testWidgets('the same page opened again has the list at once', (tester) async {
    await open(tester);
    await tester.pumpWidget(const SizedBox());
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: FreeUpScreen(api: api)));
    expect(order(tester), ['film', 'big']);
    await tester.pumpAndSettle();
  });

  testWidgets('the circle on a picture chooses it, the picture itself opens', (tester) async {
    await open(tester);
    await tester.tap(find.byTooltip('Select film.mp4'));
    await tester.pumpAndSettle();
    expect(delete, findsOneWidget);
    expect(find.byType(FreeUpScreen), findsOneWidget, reason: 'nothing was opened over it');
    await tester.tap(find.byTooltip('Select film.mp4'));
    await tester.pumpAndSettle();
    expect(delete, findsNothing);
  });

  testWidgets('one the server does not surely hold stays, though a note says it was sent', (tester) async {
    holds = false;
    await open(tester);
    await tester.longPress(at('film'));
    await tester.pumpAndSettle();
    await tester.tap(delete);
    await tester.pumpAndSettle();
    expect(removed, isEmpty);
    expect(find.textContaining('Still on this phone: 1'), findsOneWidget);
    await tester.pump(const Duration(seconds: 9));
  });

  testWidgets('the same picture twice on the phone, once on the server: both go', (tester) async {
    phone.items = [_item('film', 5 << 20, video: true), PhonePhoto('twin', 'twin.mp4', 5 << 20, 86400000, 'video/mp4', 'camera', 1, true)];
    PhoneCopies.instance = _Copies()
      ..found = {'n-film': (asset: 'film', size: 5 << 20)}
      ..all = {'film': 'n-film', 'twin': 'n-film'};
    final read = PhoneDelete.instance.read;
    PhoneDelete.instance.read = (asset) => read(asset == 'twin' ? 'film' : asset);
    await open(tester);
    await tester.tap(find.byTooltip('Select all'));
    await tester.pumpAndSettle();
    await tester.tap(delete);
    await tester.pumpAndSettle();
    expect(removed, [['film', 'twin']]);
    expect(phone.items, isEmpty);
    await tester.pump(const Duration(seconds: 9));
  });

  test('a photo that comes while the phone is looked through moves the rest on, and is there once all the same', () async {
    PhoneLibrary.instance = _Moving([for (var i = 0; i < 600; i++) _item('p$i', 100 + i)]);
    final space = PhoneSpace();
    await space.look();
    expect(space.all.map((i) => i.key).toSet(), hasLength(space.all.length));
    expect(space.all, hasLength(600));
  });

  testWidgets('one changed on the phone after it was compared stays; the server reads its own copy each time', (tester) async {
    PhoneDelete.instance = _Edited()
      ..sdk = PhoneDelete.instance.sdk
      ..read = PhoneDelete.instance.read
      ..release = PhoneDelete.instance.release
      ..present = PhoneDelete.instance.present
      ..touched = PhoneDelete.instance.touched
      ..remove = PhoneDelete.instance.remove;
    await open(tester);
    await tester.longPress(at('film'));
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('Select big.jpg'));
    await tester.pumpAndSettle();
    known.clear();
    await tester.tap(delete);
    await tester.pumpAndSettle();
    expect(removed, [['big']], reason: 'the film was edited meanwhile');
    expect(at('film'), findsOneWidget);
    expect(find.textContaining('Still on this phone: 1'), findsOneWidget);
    expect(known, isNotEmpty);
    expect(known.every((k) => k != true), isTrue, reason: 'what the server wrote down is not enough for a delete');
    await tester.pump(const Duration(seconds: 9));
  });

  testWidgets('stopped while the files are compared, nothing goes', (tester) async {
    final hold = Completer<void>(), read = PhoneDelete.instance.read;
    await open(tester);
    PhoneDelete.instance.read = (asset) async {
      await hold.future;
      return read(asset);
    };
    await tester.longPress(at('film'));
    await tester.pump(const Duration(milliseconds: 400));
    await tester.tap(delete);
    await tester.pump(const Duration(milliseconds: 400));
    await tester.tap(find.text('Cancel'));
    await tester.pump();
    hold.complete();
    await tester.pumpAndSettle();
    expect(find.textContaining('did not answer'), findsNothing);
    expect(removed, isEmpty);
    expect(at('film'), findsOneWidget);
    await tester.pump(const Duration(seconds: 9));
  });

  test('deleted while the phone is being looked through, it does not come back into the list', () async {
    final slow = _Slow()..items = [_item('film', 5 << 20, video: true), _item('big', 3 << 20)];
    PhoneLibrary.instance = slow;
    final space = PhoneSpace(), looking = space.look();
    await Future<void>.delayed(const Duration(milliseconds: 20));
    space.took({'media:film'});
    slow.go.complete();
    await looking;
    expect([for (final i in space.all) i.name], ['big.jpg']);
  });

  testWidgets('with the server away nothing goes, and that is said', (tester) async {
    away = true;
    await open(tester);
    await tester.longPress(at('film'));
    await tester.pumpAndSettle(const Duration(seconds: 1));
    await tester.tap(delete);
    await tester.pump(const Duration(seconds: 3));
    await tester.pumpAndSettle();
    expect(removed, isEmpty);
    expect(find.textContaining('KeptBox did not answer. Nothing was deleted.'), findsOneWidget);
    expect(order(tester), ['film', 'big']);
    await tester.pump(const Duration(seconds: 9));
  });

  // Up to Android 10 one that would not go is taken off the phone's list and listed anew: its room was said to be free.
  testWidgets('one that stayed under another number is not said to be gone', (tester) async {
    PhoneDelete.instance.remove = (assets, _) async {
      PhoneDelete.instance.renumbered.addAll({for (final a in assets) a: '7$a'});
      phone.items.removeWhere((p) => assets.contains(p.asset));
      return 0;
    };
    await open(tester);
    await tester.longPress(at('film'));
    await tester.pumpAndSettle();
    await tester.tap(delete);
    await tester.pumpAndSettle();
    expect(find.text('Nothing was deleted.'), findsOneWidget);
    expect(find.textContaining('freed'), findsNothing);
  });

  testWidgets('going back in the phone\'s question leaves everything, still chosen', (tester) async {
    PhoneDelete.instance.remove = (assets, _) async => 0;
    await open(tester);
    await tester.longPress(at('film'));
    await tester.pumpAndSettle();
    await tester.tap(delete);
    await tester.pumpAndSettle();
    expect(find.text('Nothing was deleted.'), findsOneWidget);
    expect(find.text('1 selected'), findsOneWidget);
    await tester.pump(const Duration(seconds: 9));
  });

  testWidgets('the largest and the oldest, each with whether KeptBox has it', (tester) async {
    await open(tester, PhoneShow.largest);
    expect(order(tester), ['film', 'big', 'alone', 'small']);
    expect((find.textContaining('Also on the server').evaluate().length, find.textContaining('Only on this phone').evaluate().length), (2, 2));
    await open(tester, PhoneShow.oldest);
    await tester.pumpWidget(const SizedBox());
    await open(tester, PhoneShow.oldest);
    expect(order(tester), ['big', 'alone', 'film', 'small']);
  });

  testWidgets('what is only here is said first, and goes to the phone\'s trash', (tester) async {
    await open(tester, PhoneShow.largest);
    await tester.tap(at('alone'));
    await tester.tap(at('big'));
    await tester.pumpAndSettle();
    await tester.tap(delete);
    await tester.pumpAndSettle();
    expect(find.text('One of these is only on this phone'), findsOneWidget);
    await tester.tap(find.text('Cancel'));
    await tester.pumpAndSettle();
    expect(removed, isEmpty);
    await tester.tap(delete);
    await tester.pumpAndSettle();
    await tester.tap(find.text('Delete'));
    await tester.pumpAndSettle();
    expect([removed, forGood], [[['big'], ['alone']], [true, false]]);
    expect(find.textContaining('Moved to this phone\'s trash: 1. The server has no copy.'), findsOneWidget);
    await tester.pump(const Duration(seconds: 9));
  });

  testWidgets('photos that reached the server another way are looked for when asked, and then are in the list', (tester) async {
    final match = PhoneMatch.instance = _Match();
    addTearDown(() => PhoneMatch.instance = PhoneMatch());
    await open(tester);
    final look = find.byKey(const ValueKey('match'));
    await tester.tap(look);
    await tester.pump();
    expect(match.byHand, [true]);
    expect(find.text('Comparing with your server: 3 of 9'), findsOneWidget);
    expect(look, findsNothing, reason: 'one at a time');
    (PhoneCopies.instance as _Copies).found['n-alone'] = (asset: 'alone', size: 2 << 20);
    match.ends(found: 1, other: 2);
    await tester.pumpAndSettle();
    expect(find.text('1 more were found on the server. They are in the list above.'), findsOneWidget);
    expect(order(tester), ['film', 'big', 'alone']);
    match.ends(failed: true);
    await tester.pumpAndSettle();
    expect(find.text('Could not compare now. Try again later.'), findsOneWidget);
  });

  test('whether the phone has them too is known before the bin is pressed, and is looked at once more', () async {
    var asked = 0;
    Node node(String id) => Node.fromJson({'id': id, 'name': '$id.jpg', 'kind': 'file', 'size': phone.items.where((p) => p.asset == id).firstOrNull?.size ?? 1, 'mime': 'image/jpeg', 'rev': 1, 'mtime': 0});
    final here = {'big', 'film'};
    PhoneDelete.instance
      ..originals = ((nodes) async {
        asked += nodes.length;
        return {for (final n in nodes) if (here.contains(n.id)) n.id: n.id};
      })
      ..expect([node('big'), node('film'), node('none')]);
    await Future<void>.delayed(const Duration(milliseconds: 250));
    expect(asked, 3);
    expect(await originalsOnPhone([node('big'), node('none')]), {'big': 'big'});
    expect(asked, 3, reason: 'nothing is looked for again');
    phone.items.removeWhere((p) => p.asset == 'film');
    expect(await originalsOnPhone([node('film'), node('new')]), isEmpty, reason: 'it left the phone meanwhile');
    expect(asked, 4);
  });

  test('a file of a backed-up folder that is in the phone\'s own list too is there once, as safe', () async {
    final space = PhoneSpace(_Files([PhoneFile(key: 'folder:a', name: 'alone.jpg', size: 2 << 20), PhoneFile(key: 'folder:b', name: 'film.mp4', size: 5 << 20), PhoneFile(key: 'folder:c', name: 'c.pdf', size: 4)]));
    await space.look();
    expect({for (final i in space.all) i.key: i.safe}, {'media:small': false, 'media:film': true, 'media:big': true, 'folder:a': true, 'folder:c': true});
    space.forget();
    expect(space.all, isEmpty);
  });
}

class _Match extends PhoneMatch {
  final byHand = <bool>[];
  bool _ran = false;
  @override
  bool get ran => _ran;
  @override
  Future<void> run(Api api, {bool byHand = false}) async {
    this.byHand.add(byHand);
    going = true;
    done = 3;
    total = 9;
    notifyListeners();
    await (_end = Completer()).future;
  }

  Completer<void>? _end;

  void ends({int found = 0, int other = 0, bool failed = false}) {
    going = false;
    _ran = true;
    this.found = found;
    this.other = other;
    this.failed = failed;
    notifyListeners();
    if (_end?.isCompleted == false) _end!.complete();
  }
}

class _Files implements FreeUpPhone {
  _Files(this.list);
  final List<PhoneFile> list;
  @override
  Future<List<PhoneFile>> files() async => list;
  @override
  dynamic noSuchMethod(Invocation i) => super.noSuchMethod(i);
}
