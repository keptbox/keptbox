import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/connection.dart';
import 'package:keptbox/offline.dart';
import 'package:keptbox/phone_delete.dart';
import 'package:keptbox/screens/albums.dart';
import 'package:keptbox/screens/file_sheet.dart';
import 'package:keptbox/screens/photos.dart';
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/screens/viewer.dart';
import 'package:keptbox/transfers.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart';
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
  var facesOn = true; // false: the server looks for no faces
  var personPhotos = <String, List<Map<String, dynamic>>>{};
  var mine = <Map<String, dynamic>>[];
  Duration albumsTake = Duration.zero; // how long the albums take to come
  Completer<void>? trashHold; // K1770: the many to the trash waits for this
  var mayNotDelete = <String>{};
  var filesStuck = false; // the list does not come again

  late final client = MockClient((r) async {
    seen.add(r);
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
      if (rest == '/items' && r.method == 'GET') return http.Response(jsonEncode({'items': items[id] ?? []}), 200);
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
      if (rest == '/members' && r.method == 'POST') return http.Response('', 204);
    }
    return http.Response(jsonEncode({'items': []}), 200);
  });
}

Finder _tile(String id) => find.byWidgetPredicate((w) => w is Preview && w.node.id == id);

void main() {
  late _Server server;
  late Api api;
  late App app;
  setUp(() {
    SharedPreferences.setMockInitialValues({});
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
    expect(find.text('40 items · From esra'), findsOneWidget);
    await tester.tap(find.text('New album'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField), 'Wedding');
    await tester.tap(find.text('Create'));
    await tester.pumpAndSettle();
    final post = server.seen.where((r) => r.method == 'POST' && r.url.path == '/api/v1/albums').single;
    expect(jsonDecode(post.body)['name'], 'Wedding');
    expect(find.byType(AlbumScreen), findsOneWidget, reason: 'the new album opens');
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

  // With the keyboard up the name found could not be taken until the keyboard was closed (the owner,
  // 2026-12-12): the panel made room for the keyboard twice and pushed the names out of sight.
  testWidgets('sharing: with the keyboard up, the name found is in sight and one tap takes it', (tester) async {
    tester.view.physicalSize = const Size(1080, 2340);
    tester.view.devicePixelRatio = 2.75;
    addTearDown(tester.view.reset);
    server.albums = [_album('a1', 'Summer', members: 3)];
    server.members['a1'] = [for (final n in ['ali', 'esra', 'can']) {'id': 'u-$n', 'username': n, 'display_name': '', 'can_add': true}];
    await tester.pumpWidget(wrap(AlbumScreen(app: app, album: ServerAlbum.fromJson(server.albums[0]))));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('album-share')));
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

  testWidgets('albums chosen with a hold, deleted (or left) together, with Undo (K1734, K1736)', (tester) async {
    addTearDown(() => albumsGoing.value = {});
    server.albums = [_album('a1', 'Summer 2026'), _album('a2', 'Family', mine: false, owner: 'esra'), _album('a3', 'Kept')];
    server.members['a2'] = [{'id': 'u-robin', 'username': 'robin', 'display_name': '', 'can_add': true}];
    await tester.pumpWidget(wrap(Scaffold(body: AlbumsView(app: app))));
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
    server.albums = [_album('a1', 'Summer'), _album('a2', 'Family', mine: false, owner: 'esra'), _album('a3', 'Kept')];
    server.members['a3'] = [{'id': 'u9', 'username': 'deniz', 'display_name': 'Deniz', 'can_add': false}];
    await tester.pumpWidget(wrap(Scaffold(body: AlbumsView(app: app))));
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

  testWidgets('Add photos sits above the bottom bar, and opens Photos to choose from, a hold and a drag choosing many (K1713)', (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 2.75;
    tester.view.padding = tester.view.viewPadding = const FakeViewPadding(bottom: navSpace * 2.75); // the bar at the bottom, as the shell tells a tab's page
    addTearDown(tester.view.reset);
    server.albums = [_album('a1', 'Summer')];
    server.mine = [for (var i = 0; i < 6; i++) _item('m$i')];
    await tester.pumpWidget(wrap(AlbumScreen(app: app, album: ServerAlbum.fromJson(server.albums[0]))));
    await tester.pumpAndSettle();
    final add = find.byKey(const ValueKey('album-add'));
    final height = tester.view.physicalSize.height / tester.view.devicePixelRatio;
    expect(tester.getRect(add).bottom, lessThanOrEqualTo(height - navSpace), reason: 'not under the bottom bar');
    await tester.tap(add);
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
    expect(find.text('Share 2 items'), findsOneWidget);
    expect(find.text('With people on this server'), findsOneWidget);
    expect(find.text('One link for all of them'), findsOneWidget);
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
    expect(find.textContaining('2 items moved to the trash'), findsOneWidget);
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
    expect(find.textContaining('2 items moved to the trash'), findsOneWidget);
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
    expect(find.text('Send'), findsOneWidget);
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
}
