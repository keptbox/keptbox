import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/connection.dart';
import 'package:keptbox/disks.dart';
import 'package:keptbox/i18n.dart';
import 'package:keptbox/offline.dart';
import 'package:keptbox/screens/account.dart';
import 'package:keptbox/screens/albums.dart';
import 'package:keptbox/screens/backup.dart';
import 'package:keptbox/screens/clean_photos.dart';
import 'package:keptbox/screens/files.dart';
import 'package:keptbox/screens/free_up.dart';
import 'package:keptbox/screens/home.dart';
import 'package:keptbox/screens/links.dart';
import 'package:keptbox/screens/locked.dart';
import 'package:keptbox/screens/map.dart';
import 'package:keptbox/screens/music.dart';
import 'package:keptbox/screens/photo_search.dart';
import 'package:keptbox/screens/photo_zoom.dart';
import 'package:keptbox/screens/photos.dart';
import 'package:keptbox/screens/rewind.dart';
import 'package:keptbox/screens/sections.dart';
import 'package:keptbox/screens/server_page.dart';
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/screens/song_albums.dart';
import 'package:keptbox/screens/vault.dart';
import 'package:keptbox/screens/viewer.dart';
import 'package:keptbox/screens/webdav.dart';
import 'package:keptbox/songs.dart';
import 'package:keptbox/transfers.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart';
import 'package:shared_preferences/shared_preferences.dart';

/// Every page, opened for the first time while the server does not answer, or something else answers in its place: a
/// hotel's Wi-Fi, a proxy with a sign-in page of its own. None turns for ever, none says that there is nothing, and
/// nothing goes wrong without a word.
void main() {
  final me = AlbumMember('u', 'robin', 'Robin');
  final pages = <String, Widget Function(App)>{
    'files': (a) => Scaffold(body: FilesScreen(api: a.api, app: a, folderId: 'root', title: 'My files')),
    'photos': (a) => PhotosScreen(app: a),
    'albums': (a) => AlbumsView(app: a),
    'people': (a) => PeopleScreen(app: a),
    'links': (a) => LinksScreen(api: a.api),
    'map': (a) => MapScreen(api: a.api),
    'music': (a) => MusicScreen(app: a),
    'photo search': (a) => PhotoSearchScreen(app: a),
    'rewind': (a) => RewindScreen(app: a),
    'recent': (a) => RecentScreen(api: a.api),
    'cleanup': (a) => CleanupScreen(api: a.api, app: a),
    'server': (a) => ServerPage(app: a),
    'favorites': (a) => FavoritesScreen(app: a),
    'account': (a) => AccountScreen(app: a),
    'trash': (a) => TrashScreen(api: a.api),
    'shared': (a) => SharedScreen(api: a.api, app: a),
    'folders of Photos': (a) => ExcludedFoldersScreen(app: a, type: 'media', title: 'Photos'),
    'vault': (a) => VaultScreen(api: a.api, me: a.me),
    'home': (a) => HomeScreen(app: a, openTab: (_) {}),
    'an album': (a) => AlbumScreen(app: a, album: ServerAlbum('al', 'Summer', me, mine: true, count: 3)),
    'a person': (a) => PersonScreen(app: a, person: FacePerson('p1', 'Eda', photos: 3)),
    'an album of songs': (a) => SongAlbumScreen(app: a, album: ServerAlbum('mu', 'Road', me, mine: true, music: true, count: 3)),
    'songs to choose': (a) => SongPicker(app: a, album: ServerAlbum('mu', 'Road', me, mine: true, music: true), there: const {}),
    'similar photos': (a) => SimilarPhotosScreen(app: a, empty: 'No similar photos'),
    'free up space': (a) => FreeUpScreen(api: a.api),
    'the locked folder': (a) => LockedScreen(app: a),
    'app passwords': (a) => WebDavScreen(app: a),
    'a text': (a) => TextScreen(api: a.api, node: Node('t', 'a.txt', false, 5, 'text/plain', 1, 0)),
    'an archive': (a) => ArchiveScreen(api: a.api, node: Node('z', 'a.zip', false, 5, 'application/zip', 1, 0)),
    'a folder as it was': (a) => FolderThenScreen(app: a, folder: ('f', 'Papers'), at: DateTime(2026, 12, 1)),
    'backup': (a) => BackupScreen(app: a),
  };
  final ways = <String, Future<http.Response> Function(http.Request)>{
    'no line': (r) async => throw http.ClientException('no route'),
    'a sign-in page as a 200': (r) async => http.Response('<html>Log in to the Wi-Fi</html>', 200, headers: {'content-type': 'text/html'}),
    'sent on to a sign-in page': (r) async => http.Response('', 302, headers: {'location': 'https://login.example'}),
    'an error of the server': (r) async => r.url.path.endsWith('/health') ? http.Response('{"status":"ok"}', 200) : http.Response(jsonEncode({'error': {'code': 'internal', 'message': 'Something went wrong'}}), 500),
  };
  // What a page says when there is nothing: with no answer nobody knows that.
  const nothing = [
    'No shared links',
    'No photos yet',
    'No photos with a place yet',
    'No albums yet',
    'Files you mark with a heart show up here.',
    'What happens to your files shows up here.',
    'Create the vault',
    'Files and folders other people on this server share with you show up here.',
    'Trash is empty',
    'No similar photos',
    'Nothing in it yet',
    'No songs in it yet.',
    'No people yet',
    'Nothing found',
    'Nothing here then',
  ];

  late Directory place;
  setUp(() async {
    I18n.use({});
    SharedPreferences.setMockInitialValues({});
    FlutterSecureStorage.setMockInitialValues({});
    place = Directory.systemTemp.createTempSync('away');
    final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(const MethodChannel('plugins.flutter.io/path_provider'), (_) async => place.path);
    messenger.setMockMethodCallHandler(const MethodChannel('dev.fluttercommunity.plus/connectivity'), (_) async => ['wifi']);
    await Offline.instance.load(place);
  });
  tearDown(() async {
    await Offline.instance.clear();
    if (place.existsSync()) place.deleteSync(recursive: true);
  });

  Future<List<String>> open(WidgetTester tester, Widget Function(App) page, Future<http.Response> Function(http.Request) answer, void Function(Iterable<String>) escaped) async {
    tester.view
      ..physicalSize = const Size(800, 1600)
      ..devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    final wrong = <String>{}, before = FlutterError.onError;
    FlutterError.onError = (d) => wrong.add('${d.exception}'.split('\n').first);
    final client = MockClient(answer), api = Api('https://k', token: 't', client: client);
    final app = App(api: api, me: Me('robin', 'root', 3), connection: Connection(api, remote: api.base, client: client), signOut: () async {});
    Disks.instance.reset();
    await runZonedGuarded(() async {
      await tester.runAsync(() async {
        await app.connection.apply();
        await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: page(app)));
        for (var i = 0; i < 20; i++) {
          await Future<void>.delayed(const Duration(milliseconds: 10));
          await tester.pump(const Duration(milliseconds: 400));
        }
      });
    }, (e, _) => wrong.add('$e'.split('\n').first));
    FlutterError.onError = before;
    escaped(wrong);
    return [for (final e in find.byType(Text).evaluate()) (e.widget as Text).data ?? ''];
  }

  Future<void> away(WidgetTester tester) async {
    await tester.pumpWidget(const SizedBox());
    await tester.pump(const Duration(seconds: 30));
  }

  final waiting = find.byWidgetPredicate((w) => w is Skeleton || w is ProgressIndicator && w.value == null);

  for (final page in pages.entries) {
    for (final way in ways.entries) {
      testWidgets('${page.key}: ${way.key}', (tester) async {
        var wrong = const Iterable<String>.empty();
        final said = await open(tester, page.value, way.value, (w) => wrong = w);
        expect(wrong, isEmpty, reason: 'told to nobody');
        expect(waiting, findsNothing, reason: 'it turns for ever');
        for (final word in nothing) {
          expect(said, isNot(contains(word)), reason: 'nobody knows that');
        }
        expect(said.where((s) => s.contains('Exception') || s.contains("type '")), isEmpty, reason: 'words for programmers');
        await away(tester);
      });
    }
  }

  // What each needs to show something, in few words.
  http.Response there(http.Request r) {
    final path = r.url.path.replaceFirst('/api/v1', '');
    final said = switch (path) {
      '/health' => {'status': 'ok'},
      '/admin/faces' => {'model': 'off', 'available': true, 'photos': 3, 'scanned': 0},
      '/admin/photo-text' => {'on': false, 'available': true, 'photos': 3, 'read': 0},
      '/vault' => {'header': '', 'revision': 0},
      '/me/exclusions/media' || '/me/inclusions/media' => {'items': [], 'disks': {}},
      '/me/storage' => {'categories': [], 'trash_bytes': 0, 'free_bytes': 5, 'total_bytes': 9, 'largest_files': [], 'largest_folders': []},
      '/me' => {'user': {'id': 'u', 'username': 'robin'}, 'root_id': 'root'},
      '/me/rewind' => {'from': DateTime(2026, 12, 1).millisecondsSinceEpoch, 'changes': []},
      '/nodes/f/at' => {'items': [], 'path': [{'id': 'root', 'name': '', 'kind': 'dir', 'size': 0, 'rev': 1, 'mtime': 0}, {'id': 'f', 'parent_id': 'root', 'name': 'Papers', 'kind': 'dir', 'size': 0, 'rev': 1, 'mtime': 0}]},
      '/me/duplicates' => {'groups': [], 'total_groups': 0, 'wasted_bytes': 0},
      '/me/clean-photos' => {'similar': {'count': 0, 'bytes': 0}, 'blurred': {'count': 0, 'bytes': 0}, 'screenshots': {'count': 0, 'bytes': 0}, 'waiting': 0},
      '/albums/al' || '/albums/mu' => {'album': {'id': path.split('/').last, 'name': 'Summer', 'owner': {'id': 'u', 'username': 'robin'}, 'mine': true}, 'members': []},
      _ => {'items': [], 'folders': [], 'albums': [], 'people': [], 'groups': [], 'available': true, 'total': 0},
    };
    return http.Response(jsonEncode(said), 200, headers: {'content-type': 'application/json'});
  }

  for (final (name, sign) in [
    ('people', 'No people yet'),
    ('links', 'No shared links'),
    ('map', 'No photos with a place yet'),
    ('server', 'Faces in photos'),
    ('folders of Photos', 'All, except these'),
    ('vault', 'Create the vault'),
    ('recent', 'What happens to your files shows up here.'),
    ('an album', 'Nothing in it yet'),
    ('a person', 'Nothing in it yet'),
    ('an album of songs', 'No songs in it yet.'),
    ('songs to choose', 'Nothing found'),
    ('app passwords', 'Make a password'),
    ('cleanup', 'No two of your files are the same.'),
    ('trash', 'Trash is empty'),
    ('shared', 'Files and folders other people on this server share with you show up here.'),
    ('a folder as it was', 'Nothing here then'),
    ('rewind', 'W'),
  ]) {
    testWidgets('$name comes by itself once the server is there again', (tester) async {
      SongLibrary.instance = SongLibrary();
      var away = true;
      var said = await open(tester, pages[name]!, (r) async => away ? throw http.ClientException('no route') : there(r), (_) {});
      expect(said, isNot(contains(sign)));
      away = false;
      await tester.runAsync(() async {
        Transfers.instance.arrived.value++; // as Shell says when the line is back
        for (var i = 0; i < 20; i++) {
          await Future<void>.delayed(const Duration(milliseconds: 10));
          await tester.pump(const Duration(milliseconds: 400));
        }
      });
      said = [for (final e in find.byType(Text).evaluate()) (e.widget as Text).data ?? ''];
      expect(said, contains(sign));
      expect(said, isNot(contains('Not on this phone yet')));
      expect(said, isNot(contains('This needs a connection to your server.')));
      await tester.pumpWidget(const SizedBox());
      await tester.pump(const Duration(seconds: 30));
    });
  }

  testWidgets('a text comes by itself once the server is there again', (tester) async {
    var away = true;
    await open(tester, pages['a text']!, (r) async => away ? throw http.ClientException('no route') : r.url.path.endsWith('/text') ? http.Response('dear diary', 200) : there(r), (_) {});
    expect(find.text('Not on this phone yet'), findsOneWidget);
    away = false;
    await tester.runAsync(() async {
      Transfers.instance.arrived.value++;
      for (var i = 0; i < 20; i++) {
        await Future<void>.delayed(const Duration(milliseconds: 10));
        await tester.pump(const Duration(milliseconds: 400));
      }
    });
    expect(find.textContaining('dear diary', findRichText: true), findsWidgets);
    expect(find.text('Not on this phone yet'), findsNothing);
    await tester.pumpWidget(const SizedBox());
    await tester.pump(const Duration(seconds: 30));
  });

  // guard() is behind most buttons: what it did not know it let go by without a word, and the button had done nothing.
  for (final (what, wrong, said) in <(String, Object, String)>[
    ('a line that went', http.ClientException('reset'), 'This needs a connection to your server.'),
    ('a line too slow', TimeoutException('slow'), 'This needs a connection to your server.'),
    ('something unreadable', const FormatException('odd'), 'Something went wrong'),
    ('a certificate that is not good', const HandshakeException('CERTIFICATE_VERIFY_FAILED'), 'Something went wrong'),
  ]) {
    testWidgets('a button says what went wrong: $what', (tester) async {
      late BuildContext at;
      await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Scaffold(body: Builder(builder: (c) => SizedBox.expand(child: Text('${(at = c).mounted}'))))));
      expect(await guard(at, () async => throw wrong), isFalse);
      await tester.pump(const Duration(milliseconds: 300));
      expect(find.text(said), findsOneWidget);
      await tester.pump(const Duration(seconds: 10));
      await tester.pumpWidget(const SizedBox());
    });
  }

  testWidgets('a fault of the app itself is said too, and still told to who looks for faults', (tester) async {
    late BuildContext at;
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Scaffold(body: Builder(builder: (c) => SizedBox.expand(child: Text('${(at = c).mounted}'))))));
    expect(await guard(at, () async => throw StateError('odd')), isFalse);
    expect(tester.takeException(), isStateError);
    await tester.pump(const Duration(milliseconds: 300));
    expect(find.text('Something went wrong'), findsOneWidget);
    await tester.pump(const Duration(seconds: 10));
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets('what this phone keeps of a list is shown, also when the server failed before it was read', (tester) async {
    await tester.runAsync(() => Offline.instance.saveListing('kept-list', [Node('p', 'sea.jpg', false, 5, 'image/jpeg', 1, 0)]));
    final said = await open(tester, (a) => PhotosScreen(app: a, source: PhotoSource(title: 'Summer', kept: 'kept-list', load: (_) async => throw ApiError(0, 'offline', 'no line'))), ways['no line']!, (_) {});
    expect(said, isNot(contains('Not on this phone yet')));
    expect(find.byType(PhotoGridSliver), findsOneWidget);
    await away(tester);
  });

  testWidgets('the trash keeps what it shows when the next look at it fails, and says why unless the server is away', (tester) async {
    var way = 'there';
    await open(tester, pages['trash']!, (r) async => switch (way) {
          'away' => throw http.ClientException('no route'),
          'broken' => http.Response(jsonEncode({'error': {'code': 'internal', 'message': 'Something went wrong'}}), 500),
          _ => r.url.path.endsWith('/trash') ? http.Response(jsonEncode({'items': [{'id': 'x', 'name': 'old.txt', 'kind': 'file', 'size': 1, 'rev': 1, 'mtime': 0, 'trashed_at': 1}]}), 200) : there(r),
        }, (_) {});
    expect(find.text('old.txt', findRichText: true), findsOneWidget);
    for (final (now, told) in [('away', findsNothing), ('broken', findsOneWidget)]) {
      way = now;
      await tester.runAsync(() async {
        await tester.widget<RefreshIndicator>(find.byType(RefreshIndicator).first).onRefresh();
        for (var i = 0; i < 20; i++) {
          await Future<void>.delayed(const Duration(milliseconds: 10));
          await tester.pump(const Duration(milliseconds: 50));
        }
      });
      expect(find.text('old.txt', findRichText: true), findsOneWidget, reason: now);
      expect(find.text('Something went wrong'), told, reason: now);
    }
    await away(tester);
  });

  // The server stops while the app is open, and the page is the first to notice.
  testWidgets('a page that could not reach the server has the app look for it', (tester) async {
    var heard = false;
    await open(tester, pages['trash']!, (r) async {
      if (heard || !r.url.path.endsWith('/health')) throw http.ClientException('no route');
      heard = true; // it was there when the app looked last
      return there(r);
    }, (_) {});
    expect(find.text('Not on this phone yet'), findsOneWidget);
    expect(heard, isTrue);
    expect(App.current!.connection.unreachable, isTrue, reason: 'from here on the app asks for it, and tells the pages when it is there');
    await away(tester);
  });

  testWidgets('a page whose question got lost asks again by itself when the server is there all the same', (tester) async {
    asksAgain = const Duration(milliseconds: 100);
    addTearDown(() => asksAgain = const Duration(seconds: 10));
    var lost = true;
    await open(tester, pages['trash']!, (r) async => lost && r.url.path.contains('trash') ? throw http.ClientException('reset') : there(r), (_) {});
    expect(find.text('Not on this phone yet'), findsOneWidget);
    lost = false;
    await tester.runAsync(() async {
      for (var i = 0; i < 40; i++) {
        await Future<void>.delayed(const Duration(milliseconds: 10));
        await tester.pump(const Duration(milliseconds: 400));
      }
    });
    expect(find.text('Trash is empty'), findsOneWidget);
    await away(tester);
  });
}
