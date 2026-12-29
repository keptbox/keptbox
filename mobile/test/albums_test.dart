import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart' show FontLoader;
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/albums_layout.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/by_hand.dart';
import 'package:keptbox/connection.dart';
import 'package:keptbox/i18n.dart';
import 'package:keptbox/offline.dart';
import 'package:keptbox/phone_copies.dart';
import 'package:keptbox/phone_delete.dart';
import 'package:keptbox/phone_media.dart';
import 'package:keptbox/screens/albums.dart';
import 'package:keptbox/screens/albums_settings.dart';
import 'package:keptbox/screens/file_sheet.dart';
import 'package:keptbox/screens/photos.dart';
import 'package:keptbox/screens/photo_zoom.dart' show PhotoZoomBar;
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/screens/viewer.dart';
import 'package:keptbox/transfers.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:shared_preferences/shared_preferences.dart';

// Albums in the app (K301, ADR 0034): the server's albums, mine and shared with me; someone else's photo
// opens through the album and offers nothing that would change it.

final _pixel = base64Decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==');

Map<String, dynamic> _owner(String id, String name) => {'id': id, 'username': name, 'display_name': ''};
Map<String, dynamic> _album(String id, String name, {bool mine = true, bool canAdd = true, int count = 0, String? cover, int members = 0, String owner = 'robin'}) =>
    {'id': id, 'name': name, 'owner': _owner('u-$owner', owner), 'mine': mine, 'can_add': canAdd, 'count': count, 'cover_id': cover, 'members': members, 'created_at': 1, 'updated_at': 2};
Map<String, dynamic> _item(String id, {bool mine = true}) =>
    {'id': id, 'parent_id': mine ? 'cam' : null, 'name': '$id.jpg', 'kind': 'file', 'size': 10, 'mime': 'image/jpeg', 'rev': 1, 'mtime': 1, 'added_by': mine ? 'u-robin' : 'u-esra', 'added_at': 1, 'mine': mine};

class _Server {
  final seen = <http.Request>[];
  var albums = <Map<String, dynamic>>[];
  var items = <String, List<Map<String, dynamic>>>{};
  var members = <String, List<Map<String, dynamic>>>{};
  var people = <Map<String, dynamic>>[];
  bool hiddenFails = false; // the list with those hidden does not come
  bool shareFails = false;
  var facesOn = true; // false: the server looks for no faces
  var personPhotos = <String, List<Map<String, dynamic>>>{};
  var mine = <Map<String, dynamic>>[];
  Duration albumsTake = Duration.zero; // how long the albums take to come
  Completer<void>? trashHold; // K1770: the many to the trash waits for this
  Completer<void>? albumItemsHold;
  Completer<void>? hold; // everything waits for this
  var mayNotDelete = <String>{};
  var filesStuck = false; // the list does not come again

  late final client = MockClient((r) async {
    seen.add(r);
    await hold?.future;
    final p = r.url.path;
    if (p.endsWith('/thumbnail')) return http.Response.bytes(_pixel, 200, headers: {'content-type': 'image/png'});
    if (p == '/api/v1/albums' && r.method == 'GET') {
      await Future.delayed(albumsTake);
      return http.Response(jsonEncode({'items': albums}), 200);
    }
    if (p == '/api/v1/albums' && r.method == 'POST') {
      final made = _album('new', jsonDecode(r.body)['name']);
      albums.add(made);
      return http.Response(jsonEncode(made), 201);
    }
    if (p == '/api/v1/nodes/trash' && r.method == 'POST') {
      await trashHold?.future;
      final ids = [for (final it in jsonDecode(r.body)['items'] as List) it['id'] as String];
      final went = ids.where((id) => !mayNotDelete.contains(id)).toList();
      mine.removeWhere((x) => went.contains(x['id']));
      return http.Response(
          jsonEncode({
            'trashed': went,
            'refused': [
              for (final id in ids.where(mayNotDelete.contains)) {'id': id, 'code': 'not_allowed', 'message': 'you may not delete in this folder'}
            ],
          }),
          200);
    }
    if (p == '/api/v1/files' && filesStuck) await Completer<void>().future;
    if (p == '/api/v1/files') return http.Response(jsonEncode({'items': r.url.queryParameters['type'] == 'images' ? mine : []}), 200);
    if (p == '/api/v1/nodes/p1/path') return http.Response('{"items":[{"id":"root","name":"","kind":"dir"}]}', 200);
    if (p == '/api/v1/people' && hiddenFails && r.url.queryParameters['hidden'] != null) return http.Response('{"error":{"code":"internal","message":"Something went wrong"}}', 500);
    if (p == '/api/v1/people') return http.Response(jsonEncode(facesOn ? {'available': true, 'scanned': 10, 'total': 10, 'items': people} : {'available': false, 'off': true, 'items': []}), 200);
    final pp = RegExp(r'^/api/v1/people/([^/]+)(/.*)?$').firstMatch(p);
    if (pp != null) {
      if (pp.group(2) == '/photos' && r.method == 'GET') return http.Response(jsonEncode({'items': personPhotos[pp.group(1)] ?? []}), 200);
      if (r.method == 'GET') return http.Response('', 404);
      if (r.method == 'DELETE' && pp.group(2) == null) {
        people.removeWhere((x) => x['id'] == pp.group(1));
        return http.Response(jsonEncode({'trashed': r.url.queryParameters['photos'] == 'trash' ? 2 : 0}), 200);
      }
      return http.Response('', 204);
    }
    if (p.endsWith('/picture')) return http.Response.bytes(_pixel, 200, headers: {'content-type': 'image/png'});
    if (p == '/api/v1/users/search') return http.Response(jsonEncode({'items': [{'id': 'u9', 'username': 'deniz', 'display_name': 'Deniz'}], 'more': false}), 200);
    final m = RegExp(r'^/api/v1/albums/([^/]+)(/.*)?$').firstMatch(p);
    if (m != null) {
      final id = m.group(1)!, rest = m.group(2) ?? '';
      final a = albums.firstWhere((x) => x['id'] == id);
      if (rest == '' && r.method == 'GET') return http.Response(jsonEncode({'album': a, 'members': members[id] ?? []}), 200);
      if (rest == '' && r.method == 'PATCH') return http.Response(jsonEncode(a..['name'] = jsonDecode(r.body)['name']), 200);
      if (rest == '/items' && r.method == 'GET') {
        await albumItemsHold?.future;
        return http.Response(jsonEncode({'items': items[id] ?? []}), 200);
      }
      if (rest == '/items' && r.method == 'POST') return http.Response(jsonEncode({'added': (jsonDecode(r.body)['items'] as List).length, 'skipped': 0}), 200);
      if (rest == '/items/remove' && r.method == 'POST') {
        final ids = (jsonDecode(r.body)['ids'] as List).cast<String>();
        items[id]!.removeWhere((x) => ids.contains(x['id']));
        return http.Response(jsonEncode({'removed': ids.length}), 200);
      }
      if (rest.startsWith('/items/') && r.method == 'DELETE') {
        items[id]!.removeWhere((x) => x['id'] == rest.split('/').last);
        return http.Response('', 204);
      }
      if (rest == '/members' && r.method == 'POST') return shareFails ? http.Response('{"error":{"code":"internal","message":"Could not share"}}', 500) : http.Response('', 204);
    }
    return http.Response(jsonEncode({'items': []}), 200);
  });
}

Finder _tile(String id) => find.byWidgetPredicate((w) => w is Preview && w.node.id == id);

class _Gallery extends PhoneLibrary {
  bool allowed = true;
  final items = [for (final id in ['a', 'b', 'c']) PhonePhoto(id, '$id.jpg', 10, 1700000000000, 'image/jpeg', 'cam', 1, false)];
  @override
  Future<bool> access({bool ask = false}) async => allowed;
  @override
  Future<List<PhoneFolder>> folders() async => const [];
  @override
  Future<Map<String, FolderCounts>> folderCounts(PhotoStatus status, {PhotoStatus? previous, Map<String, FolderCounts> counts = const {}}) async => {};
  @override
  Future<List<PhonePhoto>> page(bool video, String? album, PhonePhoto? last, int limit) async => video || last != null ? [] : items;
  @override
  Future<Map<String, int>> present(List<String> ids) async => {for (final p in items) if (ids.contains(p.asset)) p.asset: p.size};
  @override
  Future<Uint8List?> thumbnail(String asset, bool video) async => null;
}

/// Every photo of [_Gallery] is on the server already, as `n-a` and so on.
class _Copied extends PhoneCopies {
  @override
  Future<Map<String, PhotoReceipt>> receipts(Map<String, PhotoReceipt> recent, {bool keepTrashed = false}) async => {for (final id in ['a', 'b', 'c']) 'n-$id': (asset: id, size: 10)};
  @override
  Future<Map<String, String>> assets() async => {for (final id in ['a', 'b', 'c']) id: 'n-$id'};
  @override
  Future<Set<String>> gone() async => const {};
}

class _Hand extends ByHand {
  final waits = <String, Set<String>>{};
  @override
  Future<Map<String, Set<String>>> forAlbums() async => {for (final e in waits.entries) e.key: {...e.value}};
  @override
  Future<void> addForAlbum(Iterable<String> assets, String album) async => (waits[album] ??= {}).addAll(assets);
  @override
  Future<void> dropForAlbum(Iterable<String> assets, String album) async => waits[album]?.removeAll(assets.toList());
}

Map<String, dynamic> _person(String id, String name) => {'id': id, 'name': name, 'faces': 4, 'photos': 3, 'cover_face_id': 'f-$id', 'hidden': false};

/// The app's own font: the tests' has letters as wide as they are tall.
Future<void> _ownFont(WidgetTester tester) async {
  await tester.runAsync(() async {
    final loader = FontLoader('Instrument Sans');
    for (final weight in ['Regular', 'Medium', 'SemiBold', 'Bold']) {
      loader.addFont(File('assets/fonts/InstrumentSans-$weight.ttf').readAsBytes().then(ByteData.sublistView));
    }
    await loader.load();
  });
}

void main() {
  for (var count = 0; count <= 4; count++) {
    final total = count;
    testWidgets('album cover tiles for $total pictures', (tester) async {
      const side = 120.0;
      final cover = GlobalKey();
      final pictures = List.generate(total, (_) => GlobalKey());
      await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Center(
        child: SizedBox.square(dimension: side, child: AlbumCover(key: cover, pictures: [
          for (final key in pictures) ColoredBox(key: key, color: Colors.red),
        ])),
      )));
      final frame = tester.getRect(find.byKey(cover));
      final boxes = [for (final key in pictures) tester.getRect(find.byKey(key)).shift(-frame.topLeft)];
      const half = 59.0, second = 61.0;
      expect(boxes, switch (total) {
        0 => <Rect>[],
        1 => [const Rect.fromLTWH(0, 0, side, side)],
        2 => [const Rect.fromLTWH(0, 0, half, side), const Rect.fromLTWH(second, 0, half, side)],
        3 => [const Rect.fromLTWH(0, 0, side, half), const Rect.fromLTWH(0, second, half, half), const Rect.fromLTWH(second, second, half, half)],
        _ => [for (final y in [0.0, second]) for (final x in [0.0, second]) Rect.fromLTWH(x, y, half, half)],
      });
      expect(find.descendant(of: find.byKey(cover), matching: find.byType(Icon)), total == 0 ? findsOneWidget : findsNothing);
      expect(tester.widget<ClipRRect>(find.descendant(of: find.byKey(cover), matching: find.byType(ClipRRect))).borderRadius,
        BorderRadius.circular(14));
    });
  }

  late _Server server;
  late Api api;
  late App app;
  setUp(() async {
    SharedPreferences.setMockInitialValues({});
    await AlbumsLayout.instance.load();
    thumbnailOf = (api, node, size) => MemoryImage(_pixel);
    server = _Server();
    api = Api('https://k', token: 't', client: server.client);
    app = App(api: api, me: Me('robin', 'root', 1 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
  });

  Widget wrap(Widget home) => MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: home);

  test("someone else's photo opens through the album, one's own as a node", () {
    final theirs = Node.fromJson(_item('x', mine: false))..album = 'a1';
    final mine = Node.fromJson(_item('y'));
    expect(api.contentUrl(theirs), contains('/albums/a1/items/x/content'));
    expect(api.thumbnailUrl(theirs), contains('/albums/a1/items/x/thumbnail'));
    expect(api.contentUrl(mine), contains('/nodes/y/content'));
  });

  test('the items say which are mine: those of others carry the album', () async {
    server.albums = [_album('a1', 'Summer')];
    server.items['a1'] = [_item('mine1'), _item('theirs1', mine: false)];
    final got = await api.albumItems('a1');
    expect(got.map((n) => n.album), [null, 'a1']);
  });

  testWidgets('album pinches stop at two and four and persist separately from Photos', (tester) async {
    tester.view.physicalSize = const Size(360, 780);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    server.albums = [for (var i = 0; i < 40; i++) _album('a$i', 'Summer $i')];
    await tester.pumpWidget(wrap(PhotosScreen(app: app)));
    await tester.pumpAndSettle();
    await tester.ensureVisible(find.text('Albums'));
    await tester.tap(find.text('Albums'));
    await tester.pumpAndSettle();
    int columns() => (tester.widget<SliverGrid>(find.descendant(of: find.byKey(const ValueKey('albums-grid')), matching: find.byType(SliverGrid))).gridDelegate as SliverGridDelegateWithFixedCrossAxisCount).crossAxisCount;
    expect(columns(), 2);
    for (final (inward, expected) in [(false, 2), (true, 3), (true, 4), (true, 4), (false, 3)]) {
      final a = await tester.startGesture(const Offset(120, 350));
      final b = await tester.startGesture(const Offset(240, 350));
      await tester.pump();
      await a.moveBy(Offset(inward ? 40 : -45, 0));
      await tester.pump();
      await a.up();
      await b.up();
      await tester.pumpAndSettle();
      expect(columns(), expected);
    }
    final prefs = await SharedPreferences.getInstance();
    expect(prefs.getInt('albums-columns'), 3);
    expect(prefs.getInt('photo-columns'), isNull);
    await tester.pumpWidget(wrap(Scaffold(body: AlbumsView(app: app))));
    await tester.pumpAndSettle();
    expect(columns(), 3);
  });

  testWidgets('the Albums tab lists them, New album a floating button above the bar, and a new one asks its name', (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 2.75;
    tester.view.padding = tester.view.viewPadding = const FakeViewPadding(bottom: navSpace * 2.75); // the bar at the bottom, as the shell tells a tab's page
    addTearDown(tester.view.reset);
    server.albums = [_album('a1', 'Summer 2026', count: 12, members: 2), _album('a2', 'Family', mine: false, count: 40, owner: 'esra')];
    await tester.pumpWidget(wrap(Scaffold(body: AlbumsView(app: app))));
    await tester.pumpAndSettle();
    // A button, not a card among the albums (K1720).
    final button = find.byKey(const ValueKey('new-album'));
    expect(button, findsOneWidget);
    expect(find.descendant(of: find.byKey(const ValueKey('albums-grid')), matching: find.text('New album')), findsNothing);
    expect(tester.getRect(button).bottom, lessThanOrEqualTo(2400 / 2.75 - navSpace));
    expect(find.text('Summer 2026'), findsOneWidget);
    expect(find.text('12 items · Shared with 2'), findsOneWidget);
    // Those of others have their own part (the owner, 2026-12-23); one shared by me is there too.
    expect(find.text('Family'), findsNothing);
    await tester.tap(find.text('Shared albums'));
    await tester.pumpAndSettle();
    expect(find.text('40 items · From esra'), findsOneWidget);
    expect(find.text('Summer 2026'), findsOneWidget);
    await tester.tap(find.byTooltip('New album'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField), 'Wedding');
    await tester.tap(find.text('Create'));
    await tester.pumpAndSettle();
    final post = server.seen.where((r) => r.method == 'POST' && r.url.path == '/api/v1/albums').single;
    expect(jsonDecode(post.body)['name'], 'Wedding');
    expect(find.byType(AlbumScreen), findsOneWidget, reason: 'the new album opens');
  });

  // The owner, 2026-12-23, night: swiping there led to the phone's albums and was confusing. It goes between Photos' tabs only.
  testWidgets('a swipe on Albums goes to the tabs around, whichever part one is in', (tester) async {
    tester.view.physicalSize = const Size(400, 800);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    server.albums = [_album('a1', 'Summer'), _album('a2', 'Family', mine: false, owner: 'esra')];
    await tester.pumpWidget(wrap(PhotosScreen(app: app)));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Albums'));
    await tester.pumpAndSettle();
    int part() => tester.widget<PillBar>(find.byKey(const ValueKey('albums-parts'))).at;
    await tester.tap(find.text('Shared albums'));
    await tester.pump();
    await tester.pump();
    expect((part(), find.text('Family').evaluate().length, find.text('Summer').evaluate().length), (2, 1, 0), reason: 'there at once, nothing slides');
    await tester.fling(find.byType(AlbumsView), const Offset(200, 0), 900);
    await tester.pumpAndSettle();
    expect(find.byType(AlbumsView), findsNothing, reason: 'Videos, the tab before');
    await tester.tap(find.text('Albums').first);
    await tester.pumpAndSettle();
    expect(part(), 2, reason: 'where one was');
  });

  // The owner, 2026-12-23, evening: a line stayed at the top a while after the title had gone. All of it goes, or is there.
  testWidgets('the top of Albums goes away going down and comes back going up, all of it together', (tester) async {
    tester.view.physicalSize = const Size(400, 800);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    server.albums = [for (var i = 0; i < 30; i++) _album('a$i', 'Album $i'), _album('s', 'Family', mine: false, owner: 'esra')];
    await tester.pumpWidget(wrap(PhotosScreen(app: app)));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Albums'));
    await tester.pumpAndSettle();
    final title = find.text('Photos').first, tabs = find.text('Videos'), grid = find.byKey(const ValueKey('albums-grid')), card = find.byKey(const ValueKey('album-a0'));
    double at(Finder f) => tester.getRect(f).top;
    final (title0, tabs0, card0) = (at(title), at(tabs), at(card));
    expect(card0 - tester.getRect(tabs).bottom, lessThan(40), reason: 'the albums are right under the tabs: no line between');
    // Let go half way: it is where the list has it, nothing hangs over the albums.
    for (final dy in [-60.0, -50.0]) {
      await tester.drag(grid, Offset(0, dy));
      await tester.pumpAndSettle();
      expect((title0 - at(title), tabs0 - at(tabs)), (card0 - at(card), card0 - at(card)));
    }
    expect(at(card), lessThan(card0 - 50));
    await tester.drag(grid, const Offset(0, -400));
    await tester.pumpAndSettle();
    expect(tester.getRect(tabs).bottom, lessThanOrEqualTo(0), reason: 'the whole screen is for the albums');
    // A little up, and all of it is there.
    await tester.drag(grid, const Offset(0, 60));
    await tester.pumpAndSettle();
    expect((at(title), at(tabs)), (title0, tabs0));
    // Down again and over to another part: its top is not left empty.
    await tester.drag(grid, const Offset(0, -300));
    await tester.pumpAndSettle();
    expect(tester.getRect(tabs).bottom, lessThanOrEqualTo(0));
    await tester.drag(grid, const Offset(0, 30)); // the bar is back
    await tester.pumpAndSettle();
    await tester.tap(find.text('Shared albums'));
    await tester.pumpAndSettle();
    expect(find.text('Family'), findsOneWidget);
    expect((at(title), at(tabs)), (title0, tabs0));
    expect(tester.takeException(), isNull);
  });

  testWidgets('the bar stands in the middle; gone going down, it is back only going up', (tester) async {
    await _ownFont(tester);
    tester.view.physicalSize = const Size(411, 800);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    server.albums = [for (var i = 0; i < 30; i++) _album('a$i', 'Album $i')];
    await tester.pumpWidget(wrap(Scaffold(body: AlbumsView(app: app))));
    await tester.pumpAndSettle();
    final parts = find.byKey(const ValueKey('albums-parts')), grid = find.byKey(const ValueKey('albums-grid'));
    expect(tester.getRect(find.descendant(of: parts, matching: find.byType(Material)).first).height, closeTo(42, .5), reason: 'at its full size on a usual phone');
    double seen() => tester.widget<AnimatedOpacity>(find.ancestor(of: parts, matching: find.byType(AnimatedOpacity)).first).opacity;
    final bar = find.descendant(of: parts, matching: find.byType(Material)).first;
    expect(seen(), 1);
    expect(tester.getCenter(bar).dx, closeTo(411 / 2, .5));
    expect(tester.getCenter(parts).dy, closeTo(tester.getCenter(find.byKey(const ValueKey('new-album'))).dy, .5));
    await tester.drag(grid, const Offset(0, -300));
    await tester.pumpAndSettle();
    expect(seen(), 0, reason: 'at rest too');
    await tester.drag(grid, const Offset(0, -100));
    await tester.pumpAndSettle();
    expect(seen(), 0);
    await tester.drag(grid, const Offset(0, 60));
    await tester.pumpAndSettle();
    expect(seen(), 1);
    // Chosen on the settings page while it was away: it is there on coming back.
    await tester.drag(grid, const Offset(0, -200));
    await tester.pumpAndSettle();
    expect(seen(), 0);
    await AlbumsLayout.instance.choose(AlbumsLook.menu);
    await AlbumsLayout.instance.choose(AlbumsLook.bar);
    await tester.pumpAndSettle();
    expect(seen(), 1);
    await tester.tap(find.text('Phone'));
    await tester.pumpAndSettle();
    expect(tester.getCenter(bar).dx, closeTo(411 / 2, .5), reason: 'where there is no plus too');
  });

  testWidgets('the parts behind the title, the tabs of Photos under it', (tester) async {
    tester.view.physicalSize = const Size(360, 780);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    await AlbumsLayout.instance.choose(AlbumsLook.menu);
    server.albums = [_album('a1', 'Summer'), _album('a2', 'Garden', members: 1), _album('a3', 'Family', mine: false, owner: 'esra')];
    server.people = [_person('f1', 'Ada')];
    await tester.pumpWidget(wrap(PhotosScreen(app: app)));
    await tester.pumpAndSettle();
    await tester.ensureVisible(find.text('Albums'));
    await tester.tap(find.text('Albums'));
    await tester.pumpAndSettle();
    expect((find.text('My albums').evaluate().length, find.text('Videos').evaluate().length, find.byKey(const ValueKey('albums-parts')).evaluate().length), (1, 1, 0), reason: 'the tabs stay (the owner, 2026-12-23)');
    final plus = find.byKey(const ValueKey('new-album'));
    expect(tester.getRect(plus).bottom, lessThan(90), reason: 'beside the title');
    Future<void> open() async {
      await tester.tap(find.byKey(const ValueKey('albums-menu')));
      await tester.pumpAndSettle();
    }

    String count(String line) => tester.widgetList<Text>(find.descendant(of: find.byKey(ValueKey('albums-menu-$line')), matching: find.byType(Text))).last.data!;
    await open();
    expect((count('mine'), count('shared'), count('people')), ('2', '2', '1'));
    await tester.tap(find.byKey(const ValueKey('albums-menu-shared')));
    await tester.pumpAndSettle();
    expect((find.text('Shared albums').evaluate().length, find.text('Family').evaluate().length), (1, 1), reason: 'the title says where one is');
    await open();
    await tester.tap(find.byKey(const ValueKey('albums-menu-people')));
    await tester.pumpAndSettle();
    expect(find.byType(PeopleScreen), findsOneWidget);
    await tester.tap(find.byTooltip('Back').last);
    await tester.pumpAndSettle();
  });

  testWidgets('what stands before the albums is chosen at the end of the page, and is kept', (tester) async {
    tester.view.physicalSize = const Size(400, 1400);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    server.albums = [_album('a1', 'Summer'), _album('a2', 'Family', mine: false, owner: 'esra')];
    server.people = [_person('f1', 'Ada')];
    await tester.pumpWidget(wrap(Scaffold(body: AlbumsView(app: app))));
    await tester.pumpAndSettle();
    final people = find.byKey(const ValueKey('people-card')), shared = find.byKey(const ValueKey('box-shared'));
    expect((people.evaluate().length, shared.evaluate().length), (1, 0), reason: 'as it was before');
    await tester.tap(find.byKey(const ValueKey('albums-customize')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('box-people')));
    await tester.tap(find.byKey(const ValueKey('box-shared')));
    await tester.tap(find.byKey(const ValueKey('box-map')));
    await tester.pumpAndSettle();
    // Map to the front, by its handle.
    final handle = find.descendant(of: find.byKey(const ValueKey('box-map')), matching: find.byIcon(LucideIcons.gripVertical));
    final up = tester.getCenter(find.byKey(const ValueKey('box-people'))).dy - tester.getCenter(find.byKey(const ValueKey('box-map'))).dy;
    await tester.timedDrag(handle, Offset(0, up - 30), const Duration(milliseconds: 400));
    await tester.pumpAndSettle();
    Navigator.of(tester.element(find.byType(AlbumsSettingsScreen))).pop();
    await tester.pumpAndSettle();
    final map = find.byKey(const ValueKey('box-map'));
    expect((people.evaluate().length, shared.evaluate().length, map.evaluate().length), (0, 1, 1));
    expect(tester.getRect(map).left, lessThan(tester.getRect(shared).left));
    expect(tester.getRect(shared).top, lessThan(tester.getRect(find.byKey(const ValueKey('album-a1'))).top));
    // The app started anew.
    final kept = [...AlbumsLayout.instance.boxes];
    AlbumsLayout.instance.boxes = [...AlbumsLayout.defaultBoxes];
    await AlbumsLayout.instance.load();
    expect(AlbumsLayout.instance.boxes, kept);
    expect(AlbumsLayout.instance.shown, ['map', 'shared']);
    await tester.pumpAndSettle();
    await tester.tap(shared);
    await tester.pumpAndSettle();
    expect((find.text('Family').evaluate().length, find.byKey(const ValueKey('albums-parts')).evaluate().length, find.byKey(const ValueKey('new-album')).evaluate().length), (1, 0, 0), reason: 'a page with only them');
    await tester.tap(find.byTooltip('Back'));
    await tester.pumpAndSettle();
    expect((find.text('Summer').evaluate().length, shared.evaluate().length, tester.widget<PillBar>(find.byKey(const ValueKey('albums-parts'))).at), (1, 1, 0), reason: 'back where one was');
  });

  testWidgets('the other look is seen at once', (tester) async {
    tester.view.physicalSize = const Size(400, 2400);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(wrap(const AlbumsSettingsScreen()));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('albums-look-menu')));
    await tester.pumpAndSettle();
    expect(AlbumsLayout.instance.look, AlbumsLook.menu);
    await tester.tap(find.byKey(const ValueKey('albums-reset')));
    await tester.pumpAndSettle();
    expect(AlbumsLayout.instance.look, AlbumsLook.bar);
  });

  // The owner asked whether the bar runs over in other languages (2026-12-23).
  testWidgets('both looks fit in every language, on a small phone and with large letters', (tester) async {
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    addTearDown(() {
      I18n.use({});
      I18n.language = 'en';
    });
    await _ownFont(tester);
    server.albums = [_album('a1', 'Summer'), _album('a2', 'Family', mine: false, owner: 'esra')];
    for (final language in const ['tr', 'es', 'de', 'fr', 'pt', 'zh', 'ja', 'ru', 'ar']) {
      await tester.runAsync(() => I18n.load(language));
      for (final (width, letters) in [(360.0, 1.0), (320.0, 1.5)]) {
        tester.view.physicalSize = Size(width, 700);
        for (final look in AlbumsLook.values) {
          await AlbumsLayout.instance.choose(look);
          await tester.pumpWidget(MaterialApp(
            key: UniqueKey(),
            theme: themeOf(KB.dark, Brightness.dark),
            builder: (c, page) => MediaQuery(data: MediaQuery.of(c).copyWith(textScaler: TextScaler.linear(letters)), child: Directionality(textDirection: language == 'ar' ? TextDirection.rtl : TextDirection.ltr, child: page!)),
            home: Scaffold(body: AlbumsView(app: app)),
          ));
          await tester.pumpAndSettle();
          expect(tester.takeException(), isNull, reason: '$language $width $look');
          if (look == AlbumsLook.bar) {
            final bar = tester.getRect(find.descendant(of: find.byKey(const ValueKey('albums-parts')), matching: find.byType(Material)).first), plus = tester.getRect(find.byKey(const ValueKey('new-album')));
            expect(bar.overlaps(plus), isFalse, reason: language);
            expect((bar.left >= 0, bar.right <= width), (true, true), reason: language);
            if (letters == 1 && !const ['zh', 'ja', 'ru', 'ar'].contains(language)) expect(bar.height, greaterThan(31), reason: '$language: still easy to hit (the others are drawn in the phone\'s font, which is not here)');
          }
        }
      }
    }
  });

  testWidgets('while albums are chosen, what is done with them stays in sight', (tester) async {
    tester.view.physicalSize = const Size(400, 800);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    server.albums = [for (var i = 0; i < 30; i++) _album('a$i', 'Album $i')];
    await tester.pumpWidget(wrap(Scaffold(body: AlbumsView(app: app))));
    await tester.pumpAndSettle();
    final grid = find.byKey(const ValueKey('albums-grid'));
    await tester.drag(grid, const Offset(0, -500));
    await tester.pumpAndSettle();
    await tester.longPressAt(const Offset(100, 400));
    await tester.pumpAndSettle();
    final bar = find.byKey(const ValueKey('albums-selection'));
    expect(tester.getRect(bar).bottom, inInclusiveRange(700, 800), reason: 'in the place of the bar of the parts');
    expect(find.byKey(const ValueKey('albums-parts')), findsNothing);
    await tester.drag(grid, const Offset(0, -300));
    await tester.pumpAndSettle();
    expect(tester.getRect(bar).bottom, inInclusiveRange(700, 800));
  });

  // The owner, 2026-12-23, evening: no words on it at all, wherever the list is.
  testWidgets('New album is only its plus', (tester) async {
    tester.view.physicalSize = const Size(1080, 2000);
    tester.view.devicePixelRatio = 2.75;
    addTearDown(tester.view.reset);
    server.albums = [for (var i = 0; i < 30; i++) _album('a$i', 'Album $i')];
    await tester.pumpWidget(wrap(Scaffold(body: AlbumsView(app: app))));
    await tester.pumpAndSettle();
    final button = find.byKey(const ValueKey('new-album')), at = tester.getRect(button);
    expect((find.descendant(of: button, matching: find.byType(Text)).evaluate().length, at.width), (0, 56));
    expect(find.byTooltip('New album'), findsOneWidget, reason: 'its name is still there for a screen reader');
    await tester.drag(find.byKey(const ValueKey('albums-grid')), const Offset(0, -300));
    await tester.pumpAndSettle();
    expect(tester.getRect(button), at);
    await tester.tap(button);
    await tester.pumpAndSettle();
    expect(find.byType(TextField), findsOneWidget);
  });

  testWidgets('its owner shares it and adds to it; a member who only looks does neither', (tester) async {
    server.albums = [_album('a1', 'Summer'), _album('a2', 'Family', mine: false, canAdd: false, owner: 'esra')];
    server.items['a1'] = [_item('p1'), _item('p2', mine: false)];
    server.items['a2'] = [_item('q1', mine: false)];
    await tester.pumpWidget(wrap(AlbumScreen(app: app, album: ServerAlbum.fromJson(server.albums[0]))));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('album-share')), findsOneWidget);
    expect(find.byKey(const ValueKey('album-add')), findsOneWidget);
    expect(tester.widgetList<Preview>(find.byType(Preview)).map((p) => api.thumbnailUrl(p.node)), [contains('/nodes/p1/'), contains('/albums/a1/items/p2/')], reason: 'theirs through the album');

    await tester.pumpWidget(wrap(AlbumScreen(key: const ValueKey('a2'), app: app, album: ServerAlbum.fromJson(server.albums[1]))));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('album-share')), findsNothing);
    expect(find.byKey(const ValueKey('album-add')), findsNothing);
  });

  // The owner, 2026-12-23: the bar of day, month and year stands beside the plus, not above it, and never touches it.
  testWidgets('in an album the bar of levels is beside the plus, in long languages and on small phones too', (tester) async {
    addTearDown(tester.view.reset);
    tester.view.devicePixelRatio = 1;
    server.albums = [_album('a1', 'Summer')];
    server.items['a1'] = [_item('p1')];
    for (final (width, scale) in [(412.0, 1.0), (320.0, 1.0), (360.0, 1.6)]) {
      tester.view.physicalSize = Size(width, 800);
      await tester.pumpWidget(MediaQuery(data: MediaQueryData(size: Size(width, 800), textScaler: TextScaler.linear(scale)), child: wrap(AlbumScreen(key: ValueKey(width), app: app, album: ServerAlbum.fromJson(server.albums[0])))));
      await tester.pumpAndSettle();
      final plus = tester.getRect(find.byKey(const ValueKey('album-add'))), bar = tester.getRect(find.descendant(of: find.byType(PhotoZoomBar), matching: find.byType(Material)).first);
      expect(plus.size, const Size(56, 56));
      expect(bar.right, lessThan(plus.left - 4), reason: 'at $width');
      expect((bar.center.dy - plus.center.dy).abs(), lessThan(12), reason: 'one line at $width');
      expect((bar.center.dx - width / 2).abs(), lessThan(1), reason: 'in the middle at $width');
      expect(tester.takeException(), isNull);
      await tester.pump(const Duration(seconds: 4));
    }
  });

  testWidgets('who is in an album: two names on top, everyone and what each may do in the menu', (tester) async {
    server.albums = [_album('a1', 'Summer'), _album('a2', 'Family', mine: false, canAdd: false, owner: 'esra')];
    server.items['a1'] = [_item('p1')];
    server.items['a2'] = [_item('q1', mine: false)];
    server.members['a1'] = [for (final (n, add) in [('ada', true), ('can', false), ('deniz', true), ('efe', false)]) {'id': 'u-$n', 'username': n, 'can_add': add}];
    server.members['a2'] = [{'id': 'u-robin', 'username': 'robin', 'can_add': false}];
    Future<void> open(int i) async {
      await tester.pumpWidget(wrap(AlbumScreen(key: ValueKey(i), app: app, album: ServerAlbum.fromJson(server.albums[i]))));
      await tester.pumpAndSettle();
      await tester.tap(find.byTooltip('More actions'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Who is in this album'));
      await tester.pumpAndSettle();
    }

    await open(0);
    expect(find.textContaining('Shared with ada, can +2'), findsOneWidget);
    for (final n in ['ada', 'can', 'deniz', 'efe']) {
      expect(find.text(n), findsOneWidget);
    }
    expect((find.text('Can add').evaluate().length, find.text('Only looks').evaluate().length, find.byType(Switch).evaluate().length), (2, 2, 4), reason: 'the owner changes it here');
    await tester.pumpWidget(const SizedBox());
    // In somebody else's album: the same, to see and not to change.
    await open(1);
    expect(find.text('esra'), findsOneWidget);
    expect(find.text('Owner'), findsOneWidget);
    expect(find.text('Only looks'), findsOneWidget);
    expect(find.byType(Switch), findsNothing);
  });

  // With the keyboard up the name found could not be taken until the keyboard was closed (the owner,
  // 2026-12-12): the panel made room for the keyboard twice and pushed the names out of sight.
  testWidgets('sharing: with the keyboard up, the name found is in sight and one tap takes it', (tester) async {
    tester.view.physicalSize = const Size(1080, 2340);
    tester.view.devicePixelRatio = 2.75;
    addTearDown(tester.view.reset);
    server.albums = [_album('a1', 'Summer', members: 3)];
    server.items['a1'] = [_item('p1')];
    server.members['a1'] = [for (final n in ['ali', 'esra', 'can']) {'id': 'u-$n', 'username': n, 'display_name': '', 'can_add': true}];
    await tester.pumpWidget(wrap(AlbumScreen(app: app, album: ServerAlbum.fromJson(server.albums[0]))));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('album-share')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('People')); // an album's members, from the Share sheet (2026-12-20)
    await tester.pumpAndSettle();
    tester.view.viewInsets = const FakeViewPadding(bottom: 900); // the keyboard
    await tester.enterText(find.widgetWithText(TextField, 'Name or username'), 'de');
    await tester.pump(const Duration(milliseconds: 300));
    await tester.pumpAndSettle();
    final keyboardTop = 2340 / 2.75 - 900 / 2.75;
    final found = find.text('@deniz');
    expect(found, findsOneWidget);
    expect(tester.getRect(found).bottom, lessThanOrEqualTo(keyboardTop), reason: 'above the keyboard');
    await tester.tap(found);
    await tester.pumpAndSettle();
    final post = server.seen.where((r) => r.method == 'POST' && r.url.path == '/api/v1/albums/a1/members').single;
    expect(jsonDecode(post.body)['username'], 'deniz');
  });

  testWidgets('album share shows progress and keeps app sharing available over the link limit', (tester) async {
    server.albums = [_album('a1', 'Summer')];
    await tester.pumpWidget(wrap(Scaffold(body: AlbumsView(app: app))));
    await tester.pumpAndSettle();
    await tester.longPress(find.text('Summer'));
    await tester.pump();
    server.items['a1'] = [for (var i = 0; i < 1001; i++) _item('p$i')];
    server.albumItemsHold = Completer<void>();
    await tester.tap(find.byKey(const ValueKey('albums-share')));
    await tester.pump(const Duration(milliseconds: 300));
    expect(find.text('Loading album items…'), findsOneWidget);
    expect(find.byType(LinearProgressIndicator), findsOneWidget);
    server.albumItemsHold!.complete();
    await tester.pumpAndSettle();
    expect(find.text('A link can include up to 1,000 items.'), findsOneWidget);
    await tester.tap(find.text('Link'));
    await tester.pumpAndSettle();
    expect(find.text('Enable share link'), findsNothing);
    expect(find.text('More'), findsOneWidget);
    expect(find.text('Share album'), findsOneWidget);
    expect(server.seen.where((r) => r.method == 'POST' && r.url.path.endsWith('/links')), isEmpty);
  });

  testWidgets('chosen and removed at once, with Undo; only the album lets them go (K1736); the trash in sight too (K1732)', (tester) async {
    server.albums = [_album('a1', 'Summer')];
    server.items['a1'] = [_item('p1'), _item('p2')];
    await tester.pumpWidget(wrap(AlbumScreen(app: app, album: ServerAlbum.fromJson(server.albums[0]))));
    await tester.pumpAndSettle();
    await tester.longPress(_tile('p1'));
    await tester.pumpAndSettle();
    expect(find.text('1 selected'), findsOneWidget);
    expect(find.byKey(const ValueKey('photos-trash')), findsOneWidget, reason: 'one\'s own: the trash, as on Photos');
    await tester.tap(find.byTooltip('Remove from album'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 300));
    expect(find.text('Remove'), findsNothing, reason: 'no question');
    expect(_tile('p1'), findsNothing, reason: 'gone at once');
    await tester.tap(find.text('Undo'));
    await tester.pumpAndSettle();
    expect(_tile('p1'), findsOneWidget, reason: 'back');
    await tester.pump(const Duration(seconds: 7));
    expect(server.seen.where((r) => r.method == 'DELETE'), isEmpty, reason: 'undone: nothing sent');
    // Again, left alone: sent when the notice goes.
    await tester.pumpAndSettle();
    await tester.longPress(_tile('p1'));
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('Remove from album'));
    await tester.pump();
    await tester.pump(const Duration(seconds: 7));
    await tester.pumpAndSettle();
    final out = server.seen.where((r) => r.method == 'POST' && r.url.path == '/api/v1/albums/a1/items/remove').single; // in one request (K1774)
    expect(jsonDecode(out.body)['ids'], ['p1']);
    expect(find.byType(Preview), findsOneWidget);
  });

  testWidgets('one album held is renamed from the bar; several, or somebody else\'s, are not', (tester) async {
    server.albums = [_album('a1', 'Summer 2026'), _album('a3', 'Kept')];
    await tester.pumpWidget(wrap(Scaffold(body: AlbumsView(app: app))));
    await tester.pumpAndSettle();
    await tester.longPress(find.text('Summer 2026'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Kept'));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('albums-rename')), findsNothing);
    await tester.tap(find.text('Kept'));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('albums-rename')));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField).last, 'Summer');
    await tester.tap(find.text('Rename'));
    await tester.pumpAndSettle();
    expect(jsonDecode(server.seen.singleWhere((r) => r.method == 'PATCH' && r.url.path == '/api/v1/albums/a1').body), {'name': 'Summer'});
    expect(find.byKey(const ValueKey('albums-selection')), findsNothing);
  });

  testWidgets('albums chosen with a hold, deleted (or left) together, with Undo (K1734, K1736)', (tester) async {
    addTearDown(() => albumsGoing.value = {});
    server.albums = [_album('a1', 'Summer 2026', members: 1), _album('a2', 'Family', mine: false, owner: 'esra'), _album('a3', 'Kept', members: 1)];
    server.members['a2'] = [{'id': 'u-robin', 'username': 'robin', 'display_name': '', 'can_add': true}];
    await tester.pumpWidget(wrap(Scaffold(body: AlbumsView(app: app))));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Shared albums')); // mine and others' together
    await tester.pumpAndSettle();
    await tester.longPress(find.text('Summer 2026'));
    await tester.pump();
    await tester.tap(find.text('Family'));
    await tester.pump();
    expect(find.text('2 selected'), findsOneWidget);
    expect(find.byKey(const ValueKey('new-album')), findsNothing, reason: 'choosing: the button steps aside');
    await tester.tap(find.byKey(const ValueKey('albums-delete')));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 400)); // the notice comes up
    expect(find.text('Summer 2026'), findsNothing);
    expect(find.text('Family'), findsNothing);
    expect(find.text('Kept'), findsOneWidget);
    expect(find.byKey(const ValueKey('new-album')), findsNothing, reason: 'not over the notice');
    await tester.tap(find.text('Undo'));
    await tester.pumpAndSettle();
    expect(find.text('Summer 2026'), findsOneWidget);
    await tester.pump(const Duration(seconds: 7));
    expect(server.seen.where((r) => r.method == 'DELETE'), isEmpty);
    await tester.longPress(find.text('Summer 2026'));
    await tester.pump();
    await tester.tap(find.text('Family'));
    await tester.pump();
    await tester.tap(find.byKey(const ValueKey('albums-delete')));
    await tester.pump();
    await tester.pump(const Duration(seconds: 7));
    await tester.pumpAndSettle();
    expect(server.seen.where((r) => r.method == 'DELETE').map((r) => r.url.path), ['/api/v1/albums/a1', '/api/v1/albums/a2/members/u-robin'], reason: 'mine deleted, theirs left');
  });

  // K7201 (the owner, 2026-12-12): albums chosen with a hold get a person in the bar. One of mine: its members;
  // several: a person named gets each of mine, others' skipped, and someone already in one keeps their right.
  testWidgets('albums chosen with a hold are shared from the bar: one, its members; several, each of mine', (tester) async {
    server.albums = [_album('a1', 'Summer', members: 1), _album('a2', 'Family', mine: false, owner: 'esra'), _album('a3', 'Kept', members: 1)];
    server.items['a1'] = [_item('p1')];
    server.members['a3'] = [{'id': 'u9', 'username': 'deniz', 'display_name': 'Deniz', 'can_add': false}];
    await tester.pumpWidget(wrap(Scaffold(body: AlbumsView(app: app))));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Shared albums')); // mine and others' together
    await tester.pumpAndSettle();
    await tester.longPress(find.text('Family'));
    await tester.pump();
    expect(find.byKey(const ValueKey('albums-share')), findsNothing, reason: 'not mine to share');

    await tester.tap(find.text('Family')); // off again
    await tester.pump();
    await tester.longPress(find.text('Summer'));
    await tester.pump();
    await tester.tap(find.byKey(const ValueKey('albums-share')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('People')); // an album's members, from the Share sheet (2026-12-20)
    await tester.pumpAndSettle();
    expect(find.text('Share album'), findsWidgets, reason: 'one album: its members panel');
    Navigator.of(tester.element(find.text('Name or username'))).pop();
    await tester.pumpAndSettle();
    expect(find.text('1 selected'), findsNothing, reason: 'done choosing');

    await tester.longPress(find.text('Summer'));
    await tester.pump();
    await tester.tap(find.text('Family'));
    await tester.tap(find.text('Kept'));
    await tester.pump();
    await tester.tap(find.byKey(const ValueKey('albums-share')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('People')); // an album's members, from the Share sheet (2026-12-20)
    await tester.pumpAndSettle();
    expect(find.text('Share 2 albums'), findsOneWidget);
    expect(find.text('Albums others shared with you are left as they are: 1'), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('albums-can-add')));
    await tester.enterText(find.widgetWithText(TextField, 'Name or username'), 'de');
    await tester.pump(const Duration(milliseconds: 300));
    await tester.pumpAndSettle();
    await tester.tap(find.text('@deniz'));
    await tester.pumpAndSettle();
    final posts = server.seen.where((r) => r.method == 'POST' && r.url.path.endsWith('/members')).toList();
    expect(posts.map((r) => r.url.path), ['/api/v1/albums/a1/members'], reason: 'theirs skipped; a3 has deniz already');
    expect(jsonDecode(posts.single.body), {'username': 'deniz', 'can_add': false});
    expect(find.text('Shared; already a member of 1'), findsOneWidget);
  });

  testWidgets('Add sits above the bottom bar, and opens Photos to choose from, a hold and a drag choosing many (K1713)', (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 2.75;
    tester.view.padding = tester.view.viewPadding = const FakeViewPadding(bottom: navSpace * 2.75); // the bar at the bottom, as the shell tells a tab's page
    addTearDown(tester.view.reset);
    server.albums = [_album('a1', 'Summer')];
    server.mine = [for (var i = 0; i < 6; i++) _item('m$i')];
    await tester.pumpWidget(wrap(AlbumScreen(app: app, album: ServerAlbum.fromJson(server.albums[0]))));
    await tester.pumpAndSettle();
    final add = find.byKey(const ValueKey('album-add'));
    expect((find.descendant(of: add, matching: find.byType(Text)).evaluate().length, find.byTooltip('Add').evaluate().length), (0, 1), reason: 'only the plus (the owner, 2026-12-23), its name for a screen reader');
    final height = tester.view.physicalSize.height / tester.view.devicePixelRatio;
    expect(tester.getRect(add).bottom, lessThanOrEqualTo(height - navSpace), reason: 'not under the bottom bar');
    await tester.tap(add);
    await tester.pumpAndSettle();
    expect(find.text('Take a photo'), findsOneWidget, reason: 'straight into the album (the owner, 2026-12-23)');
    expect(find.byKey(const ValueKey('album-add-phone')), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('album-add-own')));
    await tester.pumpAndSettle();
    expect(find.text('Add to Summer'), findsOneWidget);
    final finger = await tester.startGesture(tester.getCenter(_tile('m0')));
    await tester.pump(const Duration(milliseconds: 700));
    await finger.moveTo(tester.getCenter(_tile('m1')));
    await tester.pump();
    await finger.moveTo(tester.getCenter(_tile('m3')));
    await tester.pump();
    await finger.up();
    await tester.pumpAndSettle();
    expect(find.text('4 selected'), findsOneWidget);
    // Its button is at the bottom, saying how many, not in the bar on top (K1714).
    expect(find.descendant(of: find.byType(AppBar), matching: find.byKey(const ValueKey('pick-done'))), findsNothing);
    expect(find.text('Add 4'), findsOneWidget);
    expect(tester.getRect(find.byKey(const ValueKey('pick-done'))).bottom, lessThanOrEqualTo(height - navSpace));
    await tester.tap(find.byKey(const ValueKey('pick-done')));
    await tester.pumpAndSettle();
    final post = server.seen.where((r) => r.method == 'POST' && r.url.path == '/api/v1/albums/a1/items').single;
    expect((jsonDecode(post.body)['items'] as List).toSet(), {'m0', 'm1', 'm2', 'm3'});
    expect(find.text('Add to Summer'), findsNothing, reason: 'back in the album');
  });

  testWidgets('photos of this phone go into the album; without access it says where to give it (the owner, 2026-12-23)', (tester) async {
    final library = PhoneLibrary.instance, copies = PhoneCopies.instance, hand = ByHand.instance;
    final gallery = PhoneLibrary.instance = _Gallery();
    PhoneCopies.instance = _Copied();
    ByHand.instance = _Hand();
    addTearDown(() {
      PhoneLibrary.instance = library;
      PhoneCopies.instance = copies;
      ByHand.instance = hand;
    });
    server.albums = [_album('a1', 'Summer')];
    await tester.pumpWidget(wrap(AlbumScreen(app: app, album: ServerAlbum.fromJson(server.albums[0]))));
    await tester.pumpAndSettle();
    Future<void> fromPhone() async {
      await tester.tap(find.byKey(const ValueKey('album-add')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('album-add-phone')));
      await tester.pumpAndSettle();
    }

    gallery.allowed = false;
    await fromPhone();
    expect(find.text('Allow access to photos in the phone settings.'), findsOneWidget);
    expect(find.text('Add to Summer'), findsNothing);

    gallery.allowed = true;
    await fromPhone();
    expect(find.text('Add to Summer'), findsOneWidget);
    final photos = find.byWidgetPredicate((w) => w is PhoneThumb);
    expect(photos, findsNWidgets(3));
    await tester.longPress(photos.at(0));
    await tester.pumpAndSettle();
    await tester.tap(photos.at(2));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('pick-done')));
    await tester.pumpAndSettle();
    final post = server.seen.where((r) => r.method == 'POST' && r.url.path == '/api/v1/albums/a1/items').single;
    expect((jsonDecode(post.body)['items'] as List).toSet(), {'n-a', 'n-c'});
    expect(find.text('Added to Summer'), findsOneWidget);
    expect(find.text('Add to Summer'), findsNothing, reason: 'back in the album');
  });

  testWidgets('a photo\'s sheet in My files puts it into an album; a document\'s, or one in a shared folder, has no such line (K1714)', (tester) async {
    server.albums = [_album('a1', 'Summer')];
    final photo = Node.fromJson(_item('p1'));
    final doc = Node.fromJson({..._item('d1'), 'name': 'd1.pdf', 'mime': 'application/pdf'});
    Future<void> sheet(Node n, {bool inShared = false}) async {
      await tester.pumpWidget(wrap(Scaffold(body: Builder(builder: (c) => TextButton(onPressed: () => showFileSheet(c, api, n, app: app, inShared: inShared, trash: () async {}), child: const Text('go'))))));
      await tester.tap(find.text('go'));
      await tester.pumpAndSettle();
    }

    await sheet(doc);
    expect(find.byKey(const ValueKey('sheet-add-to-album')), findsNothing);
    await sheet(photo, inShared: true);
    expect(find.byKey(const ValueKey('sheet-add-to-album')), findsNothing);
    await sheet(photo);
    await tester.ensureVisible(find.byKey(const ValueKey('sheet-add-to-album')));
    await tester.tap(find.byKey(const ValueKey('sheet-add-to-album')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Summer'));
    await tester.pumpAndSettle();
    final post = server.seen.where((r) => r.method == 'POST' && r.url.path == '/api/v1/albums/a1/items').single;
    expect(jsonDecode(post.body)['items'], ['p1']);
  });

  testWidgets('photos chosen on Photos go into an album from a button of the bar itself (K1714)', (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 2.75;
    addTearDown(tester.view.reset);
    SharedPreferences.setMockInitialValues({'memories': false});
    server.albums = [_album('a1', 'Summer')];
    server.mine = [_item('m1'), _item('m2')];
    await tester.pumpWidget(wrap(PhotosScreen(app: app)));
    await tester.pumpAndSettle();
    await tester.longPress(_tile('m1'));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('photos-add-to-album')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Summer'));
    await tester.pumpAndSettle();
    final post = server.seen.where((r) => r.method == 'POST' && r.url.path == '/api/v1/albums/a1/items').single;
    expect(jsonDecode(post.body)['items'], ['m1']);
  });

  // K7202 (the owner, 2026-12-12): several photos chosen are shared from the bar, as several files in My files.
  testWidgets('photos chosen are shared from the bar: with people, one link, or sent; in an album only one\'s own', (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 2.75;
    addTearDown(tester.view.reset);
    SharedPreferences.setMockInitialValues({'memories': false});
    server.mine = [_item('m1'), _item('m2')];
    await tester.pumpWidget(wrap(PhotosScreen(app: app)));
    await tester.pumpAndSettle();
    await tester.longPress(_tile('m1'));
    await tester.pumpAndSettle();
    await tester.tap(_tile('m2'));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('photos-share')));
    await tester.pumpAndSettle();
    expect(find.text('Share'), findsOneWidget);
    expect(find.text('Link'), findsOneWidget);
    expect(find.text('More'), findsOneWidget);
    await tester.tapAt(const Offset(20, 20));
    await tester.pumpAndSettle();

    server.albums = [_album('a1', 'Summer')];
    server.items['a1'] = [_item('p1'), _item('p2', mine: false)];
    await tester.pumpWidget(wrap(AlbumScreen(app: app, album: ServerAlbum.fromJson(server.albums[0]))));
    await tester.pumpAndSettle();
    await tester.longPress(_tile('p1'));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('photos-share')), findsOneWidget);
    await tester.tap(_tile('p2'));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('photos-share')), findsNothing, reason: 'someone else\'s photo is not one\'s own to share');
  });

  testWidgets('many to the trash: gone and unchosen at once, one request, and what may not go comes back with why (K1770)', (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 2.75;
    addTearDown(tester.view.reset);
    SharedPreferences.setMockInitialValues({'memories': false});
    PhoneDelete.instance = PhoneDelete()..originals = ((nodes) async => {});
    addTearDown(() => PhoneDelete.instance = PhoneDelete());
    server.mine = [_item('m1'), _item('m2'), _item('m3')];
    server.mayNotDelete = {'m3'};
    server.trashHold = Completer();
    await tester.pumpWidget(wrap(PhotosScreen(app: app)));
    await tester.pumpAndSettle();
    await tester.longPress(_tile('m1'));
    await tester.pumpAndSettle();
    await tester.tap(_tile('m2'));
    await tester.tap(_tile('m3'));
    await tester.pumpAndSettle();
    expect(find.text('3 selected'), findsOneWidget);
    await tester.tap(find.byTooltip('Move to trash'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 50));
    // The server has not answered yet.
    expect(find.byType(Preview), findsNothing, reason: 'gone from the grid at once');
    expect(find.textContaining('selected'), findsNothing, reason: 'the selection cleared at once');
    server.filesStuck = true; // back without the server's list
    server.trashHold!.complete();
    await tester.pumpAndSettle();
    expect(server.seen.where((r) => r.method == 'POST' && r.url.path == '/api/v1/nodes/trash'), hasLength(1), reason: 'one request, not one each');
    expect(server.seen.where((r) => r.method == 'DELETE'), isEmpty);
    expect(_tile('m3'), findsOneWidget, reason: 'the one that may not go is back');
    expect(_tile('m1'), findsNothing);
    expect(find.textContaining('2 items deleted from the server'), findsOneWidget);
    expect(find.textContaining('1 not moved: you may not delete in this folder'), findsOneWidget);
  });

  testWidgets('many to the trash: gone before the phone is looked through, and back, chosen, if the question is answered no (2026-12-05)', (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 2.75;
    addTearDown(tester.view.reset);
    SharedPreferences.setMockInitialValues({'memories': false});
    // Looking through the phone takes its time, as with 3000 photos on the owner's phone.
    var looking = Completer<Map<String, String>>();
    PhoneDelete.instance = PhoneDelete()
      ..originals = ((nodes) => looking.future)
      ..sdk = (() async => 33);
    addTearDown(() => PhoneDelete.instance = PhoneDelete());
    server.mine = [_item('m1'), _item('m2'), _item('m3')];
    await tester.pumpWidget(wrap(PhotosScreen(app: app)));
    await tester.pumpAndSettle();
    await tester.longPress(_tile('m1'));
    await tester.pumpAndSettle();
    await tester.tap(_tile('m2'));
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('Move to trash'));
    await tester.pump();
    expect(_tile('m1'), findsNothing, reason: 'gone at once, while the phone is still looked through');
    expect(_tile('m2'), findsNothing);
    expect(_tile('m3'), findsOneWidget);
    // A reload meanwhile (a backup, a pull) does not bring them back: the server has not had them yet.
    Transfers.instance.arrived.value++;
    await tester.pump(const Duration(milliseconds: 100));
    expect(_tile('m1'), findsNothing, reason: 'kept off by a reload while on their way');
    // Both are on this phone: asked how far, and the question closed with no.
    looking.complete({'m1': 'a1', 'm2': 'a2'});
    await tester.pumpAndSettle();
    expect(find.text('From KeptBox only'), findsOneWidget);
    await tester.tapAt(const Offset(20, 40)); // outside the panel: no answer
    await tester.pumpAndSettle();
    expect(_tile('m1'), findsOneWidget, reason: 'back: nothing was deleted');
    expect(_tile('m2'), findsOneWidget);
    expect(find.text('2 selected'), findsOneWidget, reason: 'still chosen, to try again');
    expect(server.seen.where((r) => r.method == 'POST' && r.url.path == '/api/v1/nodes/trash'), isEmpty);
    // Again, from KeptBox only: they go.
    looking = Completer()..complete({'m1': 'a1', 'm2': 'a2'});
    await tester.tap(find.byTooltip('Move to trash'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('From KeptBox only'));
    await tester.pumpAndSettle();
    expect(server.seen.where((r) => r.method == 'POST' && r.url.path == '/api/v1/nodes/trash'), hasLength(1));
    expect(_tile('m1'), findsNothing);
    expect(find.textContaining('2 items deleted from the server'), findsOneWidget);
  });

  testWidgets('People is a card among the albums, four faces in it; a person opens their photos, and gets a name (K1711)', (tester) async {
    server.albums = [_album('a1', 'Summer')];
    server.people = [for (var i = 0; i < 5; i++) {'id': 'h$i', 'name': i == 0 ? 'Esra' : '', 'faces': 4, 'photos': 3 + i, 'cover_face_id': 'f$i', 'hidden': false}];
    server.personPhotos['h0'] = [_item('e1'), _item('e2')];
    await tester.pumpWidget(wrap(Scaffold(body: AlbumsView(app: app))));
    await tester.pumpAndSettle();
    final card = find.byKey(const ValueKey('people-card'));
    expect(card, findsOneWidget);
    expect(find.descendant(of: card, matching: find.byType(FaceCircle)), findsNWidgets(4));
    expect(find.text('5 people'), findsOneWidget);
    await tester.tap(card);
    await tester.pumpAndSettle();
    expect(find.byType(PeopleScreen), findsOneWidget);
    expect(find.text('Esra'), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('person-h0')));
    await tester.pumpAndSettle();
    expect(find.byType(PersonScreen), findsOneWidget);
    expect(find.byType(Preview), findsNWidgets(2));
    await tester.tap(find.byKey(const ValueKey('person-name')));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField), 'Esra Y');
    await tester.tap(find.text('Save'));
    await tester.pumpAndSettle();
    final patch = server.seen.where((r) => r.method == 'PATCH' && r.url.path == '/api/v1/people/h0').single;
    expect(jsonDecode(patch.body), {'name': 'Esra Y'});
    expect(find.text('Esra Y'), findsWidgets);
    await tester.longPress(_tile('e1'));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('person-takeout')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Take out'));
    await tester.pumpAndSettle();
    expect(server.seen.where((r) => r.method == 'DELETE').map((r) => r.url.path), ['/api/v1/people/h0/photos/e1']);
  });

// K1721, K1727: a name is given with a tap on it; a hold chooses people, hidden or deleted together,
  // deleting asking whether their photos go too.
  testWidgets('people, with faces turned off on the server: said so, not "yet" (2026-12-09)', (tester) async {
    server.facesOn = false;
    await tester.pumpWidget(wrap(PeopleScreen(app: app)));
    await tester.pumpAndSettle();
    expect(find.text('Faces are not looked for on this server'), findsOneWidget);
    expect(find.text('No people yet'), findsNothing);
    server.facesOn = true;
  });

  for (final several in [false, true]) {
    testWidgets('whom ${several ? 'several albums' : 'an album'} could not be shared with is back in the box, to try again', (tester) async {
      server
        ..albums = [_album('a1', 'Summer'), _album('a2', 'Winter')]
        ..items['a1'] = [_item('p1')]
        ..items['a2'] = [_item('p2')]
        ..shareFails = true;
      late BuildContext at;
      await tester.pumpWidget(wrap(several ? Scaffold(body: AlbumsView(app: app)) : Scaffold(body: Builder(builder: (c) => SizedBox.expand(child: Text('${(at = c).mounted}'))))));
      await tester.pumpAndSettle();
      if (several) {
        await tester.longPress(find.text('Summer'));
        await tester.pumpAndSettle();
        await tester.tap(find.text('Winter'));
        await tester.pumpAndSettle();
        await tester.tap(find.byKey(const ValueKey('albums-share')));
        await tester.pumpAndSettle();
        await tester.tap(find.text('People'));
      } else {
        unawaited(showAlbumPeople(at, app.api, ServerAlbum('a1', 'Summer', AlbumMember('u', 'robin', ''), mine: true, canAdd: true), const []));
      }
      await tester.pumpAndSettle();
      final typing = find.widgetWithText(TextField, 'Name or username');
      Future<void> share() async {
        await tester.enterText(typing, 'de');
        await tester.pump(const Duration(milliseconds: 250));
        await tester.pumpAndSettle();
        await tester.tap(find.text('@deniz'));
        await tester.pumpAndSettle();
      }

      await share();
      expect(find.text('Could not share'), findsOneWidget);
      expect(tester.widget<TextField>(typing).controller!.text, 'deniz');
      await tester.pump(const Duration(seconds: 10));
      server.shareFails = false;
      await share();
      expect(tester.widget<TextField>(typing).controller!.text, '');
      await tester.pump(const Duration(seconds: 10));
    });
  }

  testWidgets('Show hidden people goes back off when their list did not come', (tester) async {
    server
      ..people = [_person('f1', 'Ada')]
      ..hiddenFails = true;
    await tester.pumpWidget(wrap(PeopleScreen(app: app)));
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('More actions'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Show hidden people'));
    await tester.pumpAndSettle();
    expect(find.text('Something went wrong'), findsOneWidget);
    expect(tester.widget<Switch>(find.byType(Switch)).value, isFalse, reason: 'the hidden ones are not in the list');
    await tester.tapAt(const Offset(10, 500));
    await tester.pumpAndSettle();
    expect(find.text('Ada'), findsOneWidget);
    // The next look at the list asks for what the switch says.
    server.seen.clear();
    peopleChanged.value++;
    await tester.pumpAndSettle();
    expect(server.seen.where((r) => r.url.path == '/api/v1/people').map((r) => r.url.queryParameters['hidden']), [null]);
    await tester.pump(const Duration(seconds: 10));
  });

  testWidgets('people: a tap on a name names them; a hold chooses, to hide or delete', (tester) async {
    server.people = [for (var i = 0; i < 3; i++) {'id': 'h$i', 'name': i == 0 ? 'Esra' : '', 'faces': 4, 'photos': 3, 'cover_face_id': 'f$i', 'hidden': false}];
    await tester.pumpWidget(wrap(PeopleScreen(app: app)));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('person-name-h1')));
    await tester.pumpAndSettle();
    expect(find.byType(TextField), findsOneWidget, reason: 'naming at once, without opening the person');
    await tester.enterText(find.byType(TextField), 'Can');
    await tester.tap(find.text('Save'));
    await tester.pumpAndSettle();
    expect(jsonDecode(server.seen.lastWhere((r) => r.method == 'PATCH').body), {'name': 'Can'});
    expect(find.byType(PersonScreen), findsNothing);

    await tester.longPress(find.byKey(const ValueKey('person-h1')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('person-h2')));
    await tester.pumpAndSettle();
    expect(find.text('2 selected'), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('people-hide')));
    await tester.pumpAndSettle();
    expect(server.seen.where((r) => r.method == 'PATCH' && jsonDecode(r.body)['hidden'] == true).map((r) => r.url.path).toSet(), {'/api/v1/people/h1', '/api/v1/people/h2'});

    await tester.longPress(find.byKey(const ValueKey('person-h0')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('people-delete')));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('delete-person-only')), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('delete-person-photos')));
    await tester.pumpAndSettle();
    final del = server.seen.where((r) => r.method == 'DELETE').single;
    expect(del.url.path, '/api/v1/people/h0');
    expect(del.url.queryParameters['photos'], 'trash');
  });

  testWidgets('a person\'s title names them with a tap (K1721)', (tester) async {
    server.personPhotos['h0'] = [_item('e1')];
    await tester.pumpWidget(wrap(PersonScreen(app: app, person: FacePerson('h0', ''))));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('source-title')));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField), 'Esra');
    await tester.tap(find.text('Save'));
    await tester.pumpAndSettle();
    expect(find.text('Esra'), findsWidgets);
    await tester.pump(const Duration(seconds: 10)); // the page's own timers run out
  });

  // K1725: in an album, one's own photo chosen has the same ⋮ as on Photos, opening its own sheet; someone
  // else's has none.
  testWidgets('an album\'s chosen photo has Photos\' ⋮ and its sheet', (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 2.75;
    addTearDown(tester.view.reset);
    server.albums = [_album('a1', 'Summer')];
    server.items['a1'] = [_item('p1'), _item('p2', mine: false)];
    await tester.pumpWidget(wrap(AlbumScreen(app: app, album: ServerAlbum.fromJson(server.albums[0]))));
    await tester.pumpAndSettle();
    await tester.longPress(_tile('p1'));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('photos-more')), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('photos-more')));
    await tester.pumpAndSettle();
    expect(find.text('p1.jpg'), findsWidgets, reason: 'the photo\'s own sheet, with its name');
    expect(find.byType(SheetTopAction), findsWidgets, reason: 'the actions done most, on top, as in My files');
    await tester.tapAt(const Offset(20, 20));
    await tester.pumpAndSettle();
    await tester.tap(_tile('p2'));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('photos-more')), findsNothing, reason: 'someone else\'s photo is not one\'s own to act on');
  });

    testWidgets('no faces on the server: no People card', (tester) async {
    server.albums = [_album('a1', 'Summer')];
    await tester.pumpWidget(wrap(Scaffold(body: AlbumsView(app: app))));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('people-card')), findsNothing);
    expect(find.text('Summer'), findsOneWidget);
  });

  testWidgets('photos chosen on Photos go into an album I may add to', (tester) async {
    server.albums = [_album('a1', 'Summer'), _album('a2', 'Only looking', mine: false, canAdd: false)];
    final chosen = [Node.fromJson(_item('p1')), Node.fromJson(_item('p2'))];
    await tester.pumpWidget(wrap(Scaffold(body: Builder(builder: (c) => TextButton(onPressed: () => addToAlbum(c, app, chosen), child: const Text('go'))))));
    await tester.tap(find.text('go'));
    await tester.pumpAndSettle();
    expect(find.text('Only looking'), findsNothing, reason: 'not one to add to');
    await tester.tap(find.text('Summer'));
    await tester.pumpAndSettle();
    final post = server.seen.where((r) => r.method == 'POST' && r.url.path == '/api/v1/albums/a1/items').single;
    expect(jsonDecode(post.body)['items'], ['p1', 'p2']);
    expect(find.text('Added to Summer'), findsOneWidget);
  });

  testWidgets("someone else's photo: open with, rotate and save, nothing that changes it", (tester) async {
    final theirs = Node.fromJson(_item('x', mine: false))..album = 'a1';
    await tester.pumpWidget(wrap(Scaffold(appBar: AppBar(actions: [MoreFileActions(api: api, node: theirs)]), body: const SizedBox(), bottomNavigationBar: ViewerBar(api: api, node: theirs))));
    expect(find.byTooltip('Add to favorites'), findsNothing);
    expect(find.byTooltip('Keep offline'), findsNothing);
    expect(find.byTooltip('Share'), findsNothing);
    expect(find.byTooltip('Open with another app'), findsOneWidget);
    expect(find.byTooltip('Save as…'), findsOneWidget);
    await tester.tap(find.byTooltip('More actions'));
    await tester.pumpAndSettle();
    expect(find.text('Keep offline'), findsNothing);
    expect(find.text('Add to home screen'), findsNothing);
    expect(find.text('Show in folder'), findsNothing);
    expect(find.text('Send'), findsNothing);
    expect(find.text('Share'), findsOneWidget);
  });

  // K1751: the Albums page turned a ring at every visit. The people are asked for with the albums, not after
  // them, and what was there last time shows at once.
  testWidgets('albums and people are asked for together; the first visit shows the cards\' places, not a ring', (tester) async {
    server.albums = [_album('a1', 'Summer K1751')];
    server.albumsTake = const Duration(seconds: 2);
    await tester.pumpWidget(wrap(Scaffold(body: AlbumsView(app: app))));
    await tester.pump(const Duration(milliseconds: 50));
    expect(server.seen.where((r) => r.url.path == '/api/v1/people'), isNotEmpty, reason: 'asked while the albums are still on their way');
    expect(find.byType(CircularProgressIndicator), findsNothing);
    expect(find.byKey(const ValueKey('albums-loading')), findsOneWidget);
    await tester.pump(const Duration(seconds: 3));
    expect(find.text('Summer K1751'), findsOneWidget);
  });

  testWidgets('opened with no connection, the albums come by themselves once the server is there', (tester) async {
    var away = true;
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      if (away) throw http.ClientException('down');
      return http.Response(jsonEncode({'items': [if (r.url.path.endsWith('/albums')) _album('a1', 'Summer back')]}), 200, headers: {'content-type': 'application/json'});
    }))..wait = (_) async {};
    final app = App(api: api, me: Me('robin', 'root', 1 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(wrap(Scaffold(body: AlbumsView(app: app))));
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('Summer back'), findsNothing);
    away = false;
    Transfers.instance.arrived.value++;
    await tester.pump(const Duration(seconds: 1));
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('Summer back'), findsOneWidget);
  });

  // Last: it gives the phone's store a folder, which the tests before do not have.
  testWidgets('what was there last time shows at once, before the server answers', (tester) async {
    final dir = await tester.runAsync(() => Directory.systemTemp.createTemp('albums-k1751'));
    await tester.runAsync(() async {
      await Offline.instance.load(dir);
      await Offline.instance.saveAnswer('albums', {'items': [_album('k1', 'Kept K1751')]});
    });
    server.albums = [_album('k1', 'Kept K1751'), _album('k2', 'New K1751')];
    server.albumsTake = const Duration(seconds: 5);
    await tester.pumpWidget(wrap(Scaffold(body: AlbumsView(app: app))));
    for (var i = 0; i < 6; i++) {
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 20)));
      await tester.pump();
    }
    expect(find.text('Kept K1751'), findsOneWidget, reason: 'last time\'s, at once');
    expect(find.text('New K1751'), findsNothing);
    await tester.pump(const Duration(seconds: 6));
    await tester.pump();
    expect(find.text('New K1751'), findsOneWidget, reason: 'the server\'s, once it came');
    await tester.runAsync(() => dir!.delete(recursive: true));
  });

  // The owner, 2026-12-23: a ring at every visit is a web page, not an app.
  testWidgets('People, a person and an album show what was there last time, at once and with no ring', (tester) async {
    final dir = await tester.runAsync(() => Directory.systemTemp.createTemp('people-kept'));
    await tester.runAsync(() => Offline.instance.load(dir));
    Map<String, dynamic> person(int i) => {'id': 'h$i', 'name': 'Person $i', 'faces': 4, 'photos': 3, 'cover_face_id': 'f$i', 'hidden': false};
    server
      ..people = [person(1)]
      ..personPhotos['h1'] = [_item('e1')]
      ..albums = [_album('a1', 'Summer')]
      ..items['a1'] = [_item('s1')];
    // The disk is a real one, and slow while other tests run.
    Future<void> goes([bool Function()? until]) async {
      for (var i = 0; i < (until == null ? 25 : 200) && !(until?.call() ?? false); i++) {
        await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 15)));
        await tester.pump(const Duration(milliseconds: 20));
      }
    }

    final pages = <(Widget Function(), Finder, Finder)>[
      (() => PeopleScreen(app: app), find.text('Person 1'), find.text('Person 2')),
      (() => PersonScreen(app: app, person: FacePerson('h1', 'Person 1')), _tile('e1'), _tile('e2')),
      (() => AlbumScreen(app: app, album: ServerAlbum.fromJson(_album('a1', 'Summer'))), _tile('s1'), _tile('s2')),
    ];
    for (final (page, _, _) in pages) {
      await tester.pumpWidget(wrap(page()));
      await goes();
      await tester.pumpWidget(const SizedBox());
      await goes();
    }
    server
      ..people = [person(1), person(2)]
      ..personPhotos['h1'] = [_item('e1'), _item('e2')]
      ..items['a1'] = [_item('s1'), _item('s2')];
    for (final (page, old, fresh) in pages) {
      final hold = server.hold = Completer<void>();
      await tester.pumpWidget(wrap(page()));
      await goes(() => old.evaluate().isNotEmpty);
      expect((old.evaluate().length, fresh.evaluate().length), (1, 0), reason: '$old at once');
      expect(find.byType(CircularProgressIndicator), findsNothing);
      hold.complete();
      await goes(() => fresh.evaluate().isNotEmpty);
      expect((old.evaluate().length, fresh.evaluate().length), (1, 1), reason: 'and then as the server has it');
      await tester.pumpWidget(const SizedBox());
      await goes();
    }
    await tester.runAsync(() => dir!.delete(recursive: true));
  });
}
