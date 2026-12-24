import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/connection.dart';
import 'package:keptbox/phone_delete.dart';
import 'package:keptbox/screens/clean_photos.dart';
import 'package:keptbox/screens/photos.dart';
import 'package:keptbox/screens/sections.dart';
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/screens/gallery.dart' show ImageScreen;
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart';
import 'package:shared_preferences/shared_preferences.dart';

// Photos to clean up (ADR 0068): nothing is chosen beforehand, nothing goes that was not chosen, the best and the
// favourites are never among "all but the best", and what is kept is not offered again.

final _pixel = base64Decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==');

Map<String, dynamic> _photo(String id, {bool favorite = false}) =>
    {'id': id, 'parent_id': 'cam', 'name': '$id.jpg', 'kind': 'file', 'size': 1000, 'mime': 'image/jpeg', 'rev': 3, 'mtime': 1, 'favorite': favorite};

class _Server {
  bool old = false, trashFails = false;
  int waiting = 0;
  final trashed = <String>[], kept = <String>[];
  final refuses = <String>{}, stays = <String>{};
  final asked = <String>[];
  var groups = [
    (best: 'a2', items: [_photo('a1'), _photo('a2'), _photo('a3', favorite: true)]),
    (best: 'b1', items: [_photo('b1'), _photo('b2')]),
  ];
  var blurred = [_photo('m1'), _photo('m2')];

  Map<String, dynamic> _total(int count) => {'count': count, 'bytes': count * 2000};
  bool _here(Map<String, dynamic> n) => !trashed.contains(n['id']) && !kept.contains(n['id']);
  List<Map<String, dynamic>> get _groups => [
        for (final g in groups)
          if (g.items.where(_here).length > 1) {'best': g.best, 'items': [for (final n in g.items) if (_here(n)) n], 'kept': [...stays]},
      ];

  late final client = MockClient((r) async {
    final p = r.url.path, q = r.url.queryParameters;
    if (p.endsWith('/thumbnail')) return http.Response.bytes(_pixel, 200, headers: {'content-type': 'image/png'});
    if (p == '/api/v1/me/clean-photos') {
      if (old) return http.Response('{"error":{"code":"not_found","message":"no such thing"}}', 404);
      final kind = q['kind'];
      asked.add('$kind ${q['offset']}');
      if (kind == null) return http.Response(jsonEncode({'similar': _total(_groups.length), 'blurred': _total(blurred.where(_here).length), 'screenshots': _total(0), 'waiting': waiting}), 200);
      final at = int.parse(q['offset']!), limit = int.parse(q['limit']!);
      final all = kind == 'similar' ? _groups : kind == 'blurred' ? blurred.where(_here).toList() : const [];
      final part = all.skip(at).take(limit).toList();
      return http.Response(jsonEncode({kind == 'similar' ? 'groups' : 'items': part, 'total': all.length, 'more': at + part.length < all.length}), 200);
    }
    if (p == '/api/v1/me/clean-photos/keep') {
      kept.addAll([for (final id in jsonDecode(r.body)['ids']) '$id']);
      return http.Response('', 204);
    }
    if (p == '/api/v1/nodes/trash') {
      if (trashFails) return http.Response('{"error":{"code":"internal","message":"the disk is full"}}', 500);
      final ids = [for (final n in jsonDecode(r.body)['items'] as List) '${n['id']}'], went = [for (final id in ids) if (!refuses.contains(id)) id];
      trashed.addAll(went);
      return http.Response(jsonEncode({'trashed': went, 'refused': [for (final id in ids) if (refuses.contains(id)) {'id': id, 'code': 'conflict', 'message': 'changed since'}]}), 200);
    }
    if (p == '/api/v1/trash/restore') {
      final ids = [for (final id in jsonDecode(r.body)['ids'] as List) '$id'];
      trashed.removeWhere(ids.contains);
      return http.Response(jsonEncode({'restored': ids, 'refused': []}), 200);
    }
    if (p == '/api/v1/me/storage') return http.Response('{"error":{"code":"not_found","message":"no"}}', 404);
    if (p == '/api/v1/me/duplicates') return http.Response('{"groups":[],"total_groups":0,"wasted_bytes":0}', 200);
    if (p == '/api/v1/me/duplicates/cleaning') return http.Response('{"job":null}', 200);
    return http.Response('{"items":[]}', 200);
  });
}

void main() {
  late _Server server;
  late App app;

  setUp(() {
    SharedPreferences.setMockInitialValues({});
    PhoneDelete.instance = PhoneDelete()..originals = (nodes) async => {}; // nothing of the server is on this phone
    thumbnailOf = (api, node, size) => MemoryImage(_pixel);
    server = _Server();
    final api = Api('https://k', token: 't', client: server.client);
    app = App(api: api, me: Me('robin', 'root', 1 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
  });

  Future<void> open(WidgetTester tester, Widget home) async {
    await tester.binding.setSurfaceSize(const Size(420, 1600));
    addTearDown(() => tester.binding.setSurfaceSize(null));
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), scaffoldMessengerKey: messenger, home: home));
    await tester.pumpAndSettle();
  }

  Future<void> similar(WidgetTester tester) => open(tester, SimilarPhotosScreen(app: app, empty: 'Later'));
  Finder photo(String id) => find.byWidgetPredicate((w) => w is Preview && w.node.id == id);
  Finder tile(String id) => find.byKey(ValueKey('similar-$id'));

  testWidgets('Clean up has the three lists with how many each has, and says what is still to be looked at', (tester) async {
    server.waiting = 1200;
    await open(tester, CleanupScreen(api: app.api, app: app));
    expect(find.text('2 groups · ${formatSize(4000)} without the best of each'), findsOneWidget);
    expect(find.text('2 photos · ${formatSize(4000)}'), findsOneWidget);
    expect(find.descendant(of: find.byKey(const ValueKey('clean-screenshots')), matching: find.text('Nothing found')), findsOneWidget);
    expect(find.textContaining('${formatCount(1200)} photos are still to be looked at'), findsOneWidget);
  });

  testWidgets('a server without it: Clean up is as it was', (tester) async {
    server.old = true;
    await open(tester, CleanupScreen(api: app.api, app: app));
    expect(find.text('Photos to clean up'), findsNothing);
    expect(find.text('Identical files'), findsOneWidget);
  });

  testWidgets('nothing is chosen beforehand; all but the best leaves the best and the favourites', (tester) async {
    await similar(tester);
    expect(find.text('Best'), findsNWidgets(2));
    expect(find.byKey(const ValueKey('clean-trash')), findsNothing);
    await tester.tap(find.byKey(const ValueKey('similar-all')));
    await tester.pumpAndSettle();
    expect(find.text('2 selected · ${formatSize(2000)}'), findsOneWidget);
    expect(server.trashed, isEmpty);
    await tester.tap(find.byKey(const ValueKey('clean-trash')));
    await tester.pumpAndSettle();
    expect(server.trashed, ['a1', 'b2']);
    expect(tile('a2'), findsOneWidget);
    expect(tile('a3'), findsOneWidget);
    expect(tile('b1'), findsNothing, reason: 'alone, it is like no other');
  });

  testWidgets('what the person said stays is not among all but the best, when a photo like it comes later', (tester) async {
    server.stays.add('b2');
    await similar(tester);
    await tester.tap(find.byKey(const ValueKey('similar-all')));
    await tester.pumpAndSettle();
    expect(find.text('1 selected · ${formatSize(1000)}'), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('clean-trash')));
    await tester.pumpAndSettle();
    expect(server.trashed, ['a1']);
  });

  testWidgets('Undo brings them back into their group', (tester) async {
    await similar(tester);
    await tester.longPress(tile('b2'));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('clean-trash')));
    await tester.pumpAndSettle();
    expect(tile('b2'), findsNothing);
    await tester.tap(find.text('Undo'));
    await tester.pumpAndSettle();
    expect(server.trashed, isEmpty);
    expect(tile('b2'), findsOneWidget);
  });

  testWidgets('what the server does not take stays in sight, and so does everything when it takes nothing', (tester) async {
    server.refuses.add('a1');
    await similar(tester);
    await tester.tap(find.byKey(const ValueKey('similar-all')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('clean-trash')));
    await tester.pumpAndSettle();
    expect(server.trashed, ['b2']);
    expect(tile('a1'), findsOneWidget);
    server.trashFails = true;
    await tester.longPress(tile('a1'));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('clean-trash')));
    await tester.pumpAndSettle();
    expect(tile('a1'), findsOneWidget);
  });

  testWidgets('Keep all: the group goes from the list and not to the trash', (tester) async {
    await similar(tester);
    await tester.tap(find.text('Keep all').first);
    await tester.pumpAndSettle();
    expect(server.kept, ['a1', 'a2', 'a3']);
    expect(server.trashed, isEmpty);
    expect(tile('a1'), findsNothing);
    expect(tile('b1'), findsOneWidget);
  });

  testWidgets('a tap always opens the photo, also while choosing; its circle and a long press choose', (tester) async {
    await similar(tester);
    await tester.longPress(tile('a1'));
    await tester.pumpAndSettle();
    expect(find.text('1 selected · ${formatSize(1000)}'), findsOneWidget);
    // Chosen or not, a look at it changes nothing of what is chosen (the owner, 2026-12-24).
    for (final id in ['a1', 'a2']) {
      await tester.tap(tile(id));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 500));
      expect(find.byType(ImageScreen), findsOneWidget);
      Navigator.of(tester.element(find.byType(ImageScreen))).pop();
      await tester.pumpAndSettle();
      expect(find.text('1 selected · ${formatSize(1000)}'), findsOneWidget);
    }
    await tester.tap(find.byTooltip('Select a2.jpg'));
    await tester.pumpAndSettle();
    expect(find.text('2 selected · ${formatSize(2000)}'), findsOneWidget);
    await tester.longPress(tile('a2'));
    await tester.pumpAndSettle();
    expect(find.text('1 selected · ${formatSize(1000)}'), findsOneWidget);
    await tester.binding.handlePopRoute();
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('clean-trash')), findsNothing);
    expect(find.byType(SimilarPhotosScreen), findsOneWidget);
  });

  // It shrank, and was read anew at every size on the way: black meanwhile, all of them at "all but the best".
  testWidgets('choosing leaves the pictures as they are: the same size at every frame', (tester) async {
    await similar(tester);
    final was = tester.getSize(photo('a1'));
    await tester.tap(find.byKey(const ValueKey('similar-all')));
    for (var i = 0; i < 10; i++) {
      await tester.pump(const Duration(milliseconds: 16));
      expect(tester.getSize(photo('a1')), was);
    }
    expect(tester.widget<Preview>(photo('a1')).radius, tester.widget<Preview>(photo('a2')).radius);
  });

  testWidgets('a long list has the handle at its side, and it leads to the end', (tester) async {
    server.groups = [for (var i = 0; i < 45; i++) (best: 'g$i', items: [for (var k = 0; k < 2 + i % 5; k++) _photo('${k == 0 ? 'g' : 'h$k-'}$i')])];
    await similar(tester);
    final list = tester.state<ScrollableState>(find.descendant(of: find.byType(CustomScrollView), matching: find.byType(Scrollable)).first).position;
    final far = list.maxScrollExtent;
    list.jumpTo(300);
    await tester.pump();
    final rail = find.byType(DateRail);
    expect(rail, findsOneWidget);
    // The length is known from the beginning, so the handle does not jump under the finger.
    list.jumpTo(far);
    await tester.pumpAndSettle();
    expect(list.maxScrollExtent, moreOrLessEquals(far, epsilon: 1));
    expect(photo('g44'), findsOneWidget);
  });

  testWidgets('a group of thousands: only what is on the screen is drawn', (tester) async {
    server.groups = [(best: 'g0', items: [for (var i = 0; i < 9000; i++) _photo('g$i')])];
    await similar(tester);
    expect(find.byType(Preview).evaluate().length, lessThan(60));
    await tester.tap(find.byKey(const ValueKey('similar-all')));
    await tester.pumpAndSettle();
    expect(find.textContaining('selected'), findsOneWidget);
    tester.state<ScrollableState>(find.descendant(of: find.byType(CustomScrollView), matching: find.byType(Scrollable)).first).position.jumpTo(1e9);
    await tester.pumpAndSettle();
    expect(photo('g8999'), findsOneWidget);
  });

  testWidgets('in a long language and with large letters the head of a group still fits', (tester) async {
    tester.platformDispatcher.textScaleFactorTestValue = 1.6;
    addTearDown(tester.platformDispatcher.clearTextScaleFactorTestValue);
    await similar(tester);
    expect(tester.takeException(), isNull);
    expect(find.text('All but the best'), findsNWidgets(2));
  });

  testWidgets('a long list comes in parts, and all of it', (tester) async {
    server.groups = [for (var i = 0; i < 45; i++) (best: 'g$i', items: [_photo('g$i'), _photo('h$i')])];
    await similar(tester);
    expect(server.asked, ['similar 0', 'similar 30']);
    await tester.tap(find.byKey(const ValueKey('similar-all')));
    await tester.pumpAndSettle();
    expect(find.textContaining('45 selected'), findsOneWidget);
  });

  testWidgets('none: the page says so', (tester) async {
    server.groups = [];
    await similar(tester);
    expect(find.text('Nothing found'), findsOneWidget);
    expect(find.text('Later'), findsOneWidget);
  });

  testWidgets('the blurred ones open as a photo page, with Keep and the trash', (tester) async {
    await open(tester, CleanupScreen(api: app.api, app: app));
    await tester.tap(find.byKey(const ValueKey('clean-blurred')));
    await tester.pumpAndSettle();
    expect(find.byType(PhotosScreen), findsOneWidget);
    await tester.longPress(photo('m1'));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('photos-trash')), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('clean-keep')));
    await tester.pumpAndSettle();
    expect(server.kept, ['m1']);
    expect(photo('m1'), findsNothing);
    expect(photo('m2'), findsOneWidget);
  });
}
