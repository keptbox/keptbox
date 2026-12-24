import 'dart:io';
import 'dart:async';
import 'dart:convert';
import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart' show MethodCall, MissingPluginException;
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/offline.dart';
import 'package:keptbox/backup_monitor.dart';
import 'package:keptbox/connection.dart';
import 'package:keptbox/long_lists.dart';
import 'package:keptbox/phone_copies.dart';
import 'package:keptbox/phone_delete.dart';
import 'package:keptbox/phone_match.dart';
import 'package:keptbox/phone_media.dart';
import 'package:keptbox/photo_timeline.dart';
import 'package:keptbox/screens/albums.dart';
import 'package:keptbox/screens/gallery.dart' show ImageScreen;
import 'package:keptbox/screens/photo_zoom.dart';
import 'package:keptbox/screens/photos.dart';
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/share_in.dart' show platform;
import 'package:keptbox/transfers.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'fake_phone.dart';

// The owner, 2026-12-21: the phone's own films say how long they are, as those of the server do; and the clouds stand on
// the picture itself, without a dark disc around them, the room it took being theirs.
void _marks() {
  testWidgets('a film of this phone says how long it is, as the native list gives it', (tester) async {
    tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(platform, (call) async => call.method == 'mediaPage'
        ? [['7', 'film.mp4', 10, _date, 'video/mp4', 'camera', 1, 83000], ['8', 'odd.mp4', 10, _date, 'video/mp4', 'camera', 1, 0]]
        : null);
    addTearDown(() => tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(platform, null));
    final films = await PhoneLibrary().page(true, null, null, 10);
    expect(films.map((n) => n.durationMs), [83000, null], reason: 'one Android has not measured says nothing');
    await tester.pumpWidget(MaterialApp(home: Center(child: VideoMark(node: films.first))));
    expect(find.text('1:23'), findsOneWidget);
  });

  testWidgets('the cloud has no disc, and stays readable in the smallest squares', (tester) async {
    Future<Icon> cloud(double cell) async {
      await tester.pumpWidget(MaterialApp(home: Stack(children: [badgeCorner(PhotoBadge.server, scale: markScale(cell))])));
      expect(find.descendant(of: find.byKey(const ValueKey(PhotoBadge.server)), matching: find.byType(DecoratedBox)), findsNothing);
      return tester.widget<Icon>(find.byType(Icon));
    }

    final large = await cloud(130), small = await cloud(48), least = await cloud(38);
    expect(large.size, 18);
    expect(small.size, inInclusiveRange(10, 12));
    expect(least.size, greaterThanOrEqualTo(10));
    expect(large.shadows, isNotEmpty, reason: 'seen on a white wall too');
  });
}

final _date = DateTime(2025, 12, 20).millisecondsSinceEpoch;
Node _server(String id, int time, {int size = 10, int? trashedAt}) =>
    Node(id, 'same.jpg', false, size, 'image/jpeg', 1, _date + time, trashedAt: trashedAt);
PhonePhoto _phone(String id, int time, {String bucket = 'camera', bool video = false}) =>
    PhonePhoto(id, 'same.jpg', 10, _date + time, video ? 'video/mp4' : 'image/jpeg', bucket, 1, video);

class _Library extends PhoneLibrary {
  List<PhonePhoto> items = [];
  List<PhoneFolder> albums = [];
  int pages = 0, rows = 0;
  final checks = <String>[];

  @override
  Future<bool> access({bool ask = false}) async => true;

  @override
  Future<List<PhoneFolder>> folders() async => albums;

  @override
  Future<Map<String, FolderCounts>> folderCounts(PhotoStatus status, {
    PhotoStatus? previous, Map<String, FolderCounts> counts = const {},
  }) async => {
    for (final folder in albums) folder.id: (
      backedUp: items.where((n) => n.bucket == folder.id && status.nodeOf(n.asset, n.size) != null).length,
      uploading: items.where((n) => n.bucket == folder.id && status.assetBadge(n.asset, n.bucket, n.size) == PhotoBadge.uploading).length,
    ),
  };

  @override
  Future<List<PhonePhoto>> page(bool video, String? album, PhonePhoto? last, int limit) async {
    pages++;
    final matching = items.where((n) => n.video == video && (album == null || n.bucket == album));
    final page = (last == null ? matching : matching.skipWhile((n) => n.asset != last.asset).skip(1)).take(limit).toList();
    rows += page.length;
    return page;
  }

  @override
  Future<Map<String, int>> present(List<String> ids) async {
    checks.addAll(ids);
    return {for (final n in items) if (ids.contains(n.asset)) n.asset: n.size};
  }

  @override
  Future<Uint8List?> thumbnail(String asset, bool video) async => null;

  @override
  Future<File?> file(PhonePhoto photo) async => null;
}

/// A phone that is slow to say what went before, and has no albums.
class _Asked extends FakePhone {
  _Asked(this.wait) : super([]);
  final Future<Set<String>?> wait;
  @override
  Future<Set<String>> sent() async => await wait ?? {};
}

class _Copies extends PhoneCopies {
  final found = <String, PhotoReceipt>{};
  @override
  Future<Map<String, PhotoReceipt>> receipts(Map<String, PhotoReceipt> recent, {bool keepTrashed = false}) async => {...found};
  @override
  Future<Map<String, String>> assets() async => const {};
  @override
  Future<Set<String>> gone() async => const {};
}

class _SlowCopies extends _Copies {
  @override
  Future<Map<String, PhotoReceipt>> receipts(Map<String, PhotoReceipt> recent, {bool keepTrashed = false}) =>
      Future.delayed(const Duration(milliseconds: 200), () => {...found});
}

class _Match extends PhoneMatch {
  final runs = <bool>[];
  @override
  Future<void> run(Api api, {bool byHand = false}) async => runs.add(byHand);
}

App _app(Api api) => App(api: api, me: Me('owner', 'root'), connection: Connection(api, remote: api.base), signOut: () async {});
http.Response _json(Object body) => http.Response(jsonEncode(body), 200);
List<String> _ids(List<Node> rows) => [for (final n in rows) n.id];
final _pixel = MemoryImage(base64Decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=='));

void main() {
  _marks();
  TestWidgetsFlutterBinding.ensureInitialized();
  setUp(() {
    PhoneCopies.instance = PhoneCopies()..place = (() async => throw MissingPluginException());
  });
  tearDown(() => PhoneCopies.instance = PhoneCopies());

  PhotoLane lane(List<Node> items, {required bool local, bool video = false, int limit = 2}) =>
      PhotoLane(video, local, (_, offset) async => (items: items.skip(offset).take(limit).toList(), more: offset + limit < items.length));

  // The owner, 2026-12-22: the phone stood still while a backup went. Each file that arrived had all of the page's
  // photos read and sorted again.
  testWidgets('while a backup goes its files are taken together, and its end shows at once', (tester) async {
    final monitor = BackupMonitor.instance..live = LiveBackup(total: 500);
    addTearDown(() => monitor.live = null);
    var times = 0, seen = -1;
    final watch = PhotoWatch()
      ..start(() async {
        times++;
        seen = monitor.live?.done ?? 500;
      });
    void arrives(int n) {
      monitor.live = n == 500 ? null : LiveBackup(total: 500, done: n);
      monitor.notifyListeners(); // ignore: invalid_use_of_protected_member, invalid_use_of_visible_for_testing_member
    }
    arrives(1);
    expect((times, seen), (1, 1), reason: 'the first at once');
    for (var i = 2; i <= 400; i++) { // forty a second, for ten seconds
      await tester.pump(const Duration(milliseconds: 25));
      arrives(i);
    }
    expect(times, inInclusiveRange(4, 7));
    expect(seen, greaterThan(300), reason: 'it does keep up');
    await tester.pump(const Duration(seconds: 3)); // a long film goes now: nobody says anything for a while
    expect(seen, 400, reason: 'the last of them are not left out');
    arrives(500);
    await tester.pump();
    expect(seen, 500, reason: 'the end is not waited for');
    final all = times;
    await tester.pump(const Duration(seconds: 30));
    expect(times, all, reason: 'nothing new, nothing read');
    arrives(3);
    watch.dispose();
    await tester.pump(const Duration(seconds: 30));
    expect(times, all + 1);
  });

  testWidgets('a backup that ends while the page is still reading is read once more, at once', (tester) async {
    final monitor = BackupMonitor.instance..live = LiveBackup(total: 5);
    addTearDown(() => monitor.live = null);
    final reading = Completer<void>();
    final seen = <bool>[];
    final watch = PhotoWatch()
      ..start(() async {
        seen.add(monitor.live == null);
        if (seen.length == 1) await reading.future;
      });
    void says(LiveBackup? live) {
      monitor.live = live;
      monitor.notifyListeners(); // ignore: invalid_use_of_protected_member, invalid_use_of_visible_for_testing_member
    }
    says(LiveBackup(total: 5, done: 1));
    says(null);
    expect(seen, [false]);
    reading.complete();
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 1));
    expect(seen, [false, true]);
    watch.dispose();
  });

  test('only receipts merge copies, by date across sources and page boundaries', () async {
    final phone = [_phone('new', 12), _phone('lookalike', 10), _phone('pair', 8), _phone('last', 1)];
    final server = [_server('remote', 11), _server('another', 6), _server('paired', 4), _server('old', 0)];
    final movies = [_phone('video', 9, video: true)];
    final library = _Library()..items = [...phone, ...movies];
    final feed = PhotoTimeline([
      lane(phone, local: true),
      lane(server, local: false),
      lane(movies, local: true, video: true),
    ], PhotoStatus({'paired': (asset: 'pair', size: 10)}, {}, null), library: library);

    await feed.next('all');
    await feed.checkCopies();
    expect(_ids(feed.rows('all')), ['phone:new', 'remote', 'phone:lookalike']);
    expect(_ids(feed.rows('videos')), ['phone:video']);
    await feed.next('all');
    await feed.checkCopies();
    expect(_ids(feed.rows('all')), ['phone:new', 'remote', 'phone:lookalike', 'phone:video', 'phone:pair', 'another']);
    final date = feed.rows('all')[4].when;
    await feed.next('all');
    await feed.checkCopies();
    final rows = feed.rows('all');
    expect(_ids(rows), ['phone:new', 'remote', 'phone:lookalike', 'phone:video', 'paired', 'another', 'phone:last', 'old']);
    expect(rows[4].when, date);
    expect(feed.tileId(rows[4]), 'phone:pair');
    expect(feed.badge(rows[4]), PhotoBadge.backedUp);
    expect(feed.badge(rows[1]), PhotoBadge.server);
    expect(feed.badge(rows[2]), PhotoBadge.notBackedUp, reason: 'on this phone alone: a cloud struck through (the owner, 2026-12-20)');
    expect(feed.pending('all'), isEmpty);
  });

  // Turned or cropped on the server, a photo has another length than the phone's copy: it stood there twice.
  test('an edited photo and the phone\'s copy of it are one, and other content under its name is not', () async {
    for (final (from, want) in [(10, ['paired']), (11, ['paired', 'phone:pair']), (null, ['paired', 'phone:pair'])]) {
      final phone = [_phone('pair', 4)];
      final edited = Node.fromJson({..._server('paired', 4).toJson(), 'size': 777, 'edited_from': ?from});
      expect(Node.fromJson(edited.toJson()).editedFrom, from, reason: 'lists are kept on the phone');
      final feed = PhotoTimeline([lane(phone, local: true), lane([edited], local: false)], PhotoStatus({'paired': (asset: 'pair', size: 10)}, {}, null), library: _Library()..items = phone);
      await feed.next('all');
      await feed.next('all');
      await feed.checkCopies();
      expect(_ids(feed.rows('all')), want, reason: '$from');
      if (from == 10) expect(feed.badge(feed.rows('all').single), PhotoBadge.backedUp);
    }
  });

  test('equal dates, overlapping pages and a page of pairs lose no rows', () async {
    final first = [_server('a', 5), _server('b', 5)];
    final phone = [_phone('1', 5), _phone('2', 5), _phone('3', 5)];
    final feed = PhotoTimeline([
      PhotoLane(false, false, (_, offset) async => switch (offset) {
        0 => (items: first, more: true),
        2 => (items: [first.last, _server('c', 5)], more: true),
        4 => (items: [_server('last', 0)], more: false),
        _ => throw StateError('wrong raw offset: $offset'),
      }),
      lane(phone, local: true),
    ], PhotoStatus({
      for (final (i, id) in ['a', 'b', 'c'].indexed) id: (asset: '${i + 1}', size: 10),
    }, {}, null), library: _Library()..items = phone);

    while (feed.pending('all').isNotEmpty) {
      await feed.next('all');
      await feed.checkCopies();
    }
    expect(_ids(feed.rows('all')), ['a', 'b', 'c', 'last']);
  });

  test('badges follow the queue, chosen folders and recorded size', () {
    const folder = PhoneFolder('camera', 'Camera', 2, []);
    final first = PhotoStatus({}, {'one'}, {'camera'});
    expect(first.assetBadge('one', 'camera', 10), PhotoBadge.uploading);
    expect(first.assetBadge('two', 'camera', 10), isNull);
    expect(first.folderBadge(folder, (backedUp: 0, uploading: 1)), PhotoBadge.uploading);
    expect(PhotoStatus({}, {'one'}, {}).folderBadge(folder, (backedUp: 0, uploading: 1)), isNull);

    final partly = PhotoStatus({'a': (asset: 'one', size: 10)}, {}, {'camera'});
    expect(partly.assetBadge('one', 'camera', 10), PhotoBadge.backedUp);
    expect(partly.assetBadge('one', 'camera', 11), isNull);
    expect(partly.folderBadge(folder, (backedUp: 1, uploading: 0)), isNull);

    final all = PhotoStatus({'a': (asset: 'one', size: 10), 'b': (asset: 'two', size: 10)}, {}, {'camera'});
    expect(all.folderBadge(folder, (backedUp: 2, uploading: 0)), PhotoBadge.backedUp);
    expect(PhotoStatus(all.links, {}, {}).folderBadge(folder, (backedUp: 2, uploading: 0)), isNull);
  });

  test('phone albums read only their totals and covers, then send badge deltas', () async {
    final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    final calls = <MethodCall>[];
    messenger.setMockMethodCallHandler(platform, (call) async {
      calls.add(call);
      if (call.method == 'mediaFolders') {
        return [['camera', 'Camera', 60000, [['42', true], ['41', false]]]];
      }
      return {'camera': [1, -1]};
    });
    addTearDown(() => messenger.setMockMethodCallHandler(platform, null));
    final library = PhoneLibrary();
    final folder = (await library.folders()).single;
    expect(folder.count, 60000);
    expect(folder.covers, [(asset: '42', video: true), (asset: '41', video: false)]);
    final old = PhotoStatus({'a': (asset: '41', size: 10)}, {'42'}, null);
    const counts = {'camera': (backedUp: 1, uploading: 1)};
    expect(await library.folderCounts(old, previous: old, counts: counts), counts);
    expect(calls, hasLength(1));
    final next = PhotoStatus({...old.links, 'b': (asset: '42', size: 10)}, {}, null);
    expect(await library.folderCounts(next, previous: old, counts: counts), {'camera': (backedUp: 2, uploading: 0)});
    expect(calls.last.method, 'mediaFolderCounts');
    expect(calls.last.arguments, {'changes': [['42', null, true, 10, false]]});
  });

  test('a first-page refresh replaces newer rows and joins the loaded tail at the right offset', () async {
    final older = [for (var i = 0; i < 10; i++) _server('p$i', 10 - i)];
    final previous = lane(older, local: false, limit: 4);
    await previous.advance();
    await previous.advance();
    final newer = [_server('new', 30), ...older];
    final offsets = <int>[];
    final refreshed = PhotoLane(false, false, (_, offset) async {
      offsets.add(offset);
      return (items: newer.skip(offset).take(4).toList(), more: offset + 4 < newer.length);
    });
    await refreshed.advance();
    refreshed.keepOlderFrom(previous);
    expect(offsets, [0]);
    expect(_ids(refreshed.items), _ids(newer.take(9).toList()));
    await refreshed.advance();
    expect(offsets, [0, 9]);
    expect(_ids(refreshed.items), _ids(newer));
  });

  test('a refresh with a gap pages from its new boundary', () async {
    final previous = lane([_server('old', 1)], local: true, limit: 1);
    await previous.advance();
    final refreshed = lane([_server('a', 3), _server('b', 2)], local: true, limit: 1);
    await refreshed.advance();
    refreshed.keepOlderFrom(previous);
    expect(_ids(refreshed.items), ['a']);
    await refreshed.advance();
    expect(_ids(refreshed.items), ['a', 'b']);
  });

  // The owner, 2026-12-22: the same photo stood there twice, as only on the phone and as only in KeptBox.
  testWidgets('the page has the photos of the two compared, and shows one tile as soon as two are one', (tester) async {
    SharedPreferences.setMockInitialValues({'memories': false});
    final originalThumb = thumbnailOf, originalLibrary = PhoneLibrary.instance;
    thumbnailOf = (_, _, _) => _pixel;
    PhoneLibrary.instance = _Library()..items = [_phone('1', 50)];
    final copies = PhoneCopies.instance = _Copies();
    final match = PhoneMatch.instance = _Match();
    addTearDown(() {
      thumbnailOf = originalThumb;
      PhoneLibrary.instance = originalLibrary;
      PhoneMatch.instance = PhoneMatch();
    });
    final app = _app(Api('https://k', client: MockClient((r) async => r.url.queryParameters['type'] == 'images'
        ? _json({'items': [_server('n', 40).toJson()], 'more': false})
        : _json({'items': [], 'more': false}))));
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: PhotosScreen(app: app)));
    for (var i = 0; i < 8; i++) {
      await tester.pump(const Duration(milliseconds: 100));
    }
    Finder cloud(PhotoBadge b) => find.byKey(ValueKey(b));
    expect([cloud(PhotoBadge.server), cloud(PhotoBadge.notBackedUp), cloud(PhotoBadge.backedUp)].map((f) => f.evaluate().length), [1, 1, 0]);
    expect(match.runs, [false], reason: 'by itself');
    copies.found['n'] = (asset: '1', size: 10);
    match.joined.value++;
    for (var i = 0; i < 4; i++) {
      await tester.pump(const Duration(milliseconds: 100));
    }
    expect([cloud(PhotoBadge.server), cloud(PhotoBadge.notBackedUp), cloud(PhotoBadge.backedUp)].map((f) => f.evaluate().length), [0, 0, 1]);
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets('a photo of the phone opens among all the others of the page', (tester) async {
    SharedPreferences.setMockInitialValues({'memories': false});
    final originalThumb = thumbnailOf, originalLibrary = PhoneLibrary.instance;
    thumbnailOf = (_, _, _) => _pixel;
    PhoneLibrary.instance = _Library()..items = [_phone('1', 50), PhonePhoto('2', 'IMG.HEIC', 10, _date + 10, 'image/heic', 'camera', 1, false)];
    addTearDown(() {
      thumbnailOf = originalThumb;
      PhoneLibrary.instance = originalLibrary;
    });
    final app = _app(Api('https://k', client: MockClient((r) async => r.url.queryParameters['type'] == 'images'
        ? _json({'items': [_server('new', 60).toJson(), _server('old', 30).toJson()], 'more': false})
        : _json({'items': [], 'more': false}))));
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: PhotosScreen(app: app)));
    for (var i = 0; i < 8; i++) {
      await tester.pump(const Duration(milliseconds: 100));
    }
    await tester.tap(find.byWidgetPredicate((w) => w is PhoneThumb && w.asset == '1'));
    for (var i = 0; i < 8; i++) {
      await tester.pump(const Duration(milliseconds: 100));
    }
    final viewer = tester.widget<ImageScreen>(find.byType(ImageScreen));
    expect(_ids(viewer.images), ['new', 'phone:1', 'old', 'phone:2']);
    expect((viewer.start, find.text('2 / 4').evaluate().length), (1, 1));
    await tester.pumpWidget(const SizedBox());
  });

  // The owner, 2026-12-21 and 22: this bar is the one that goes when the screen is left alone.
  testWidgets('Day, Month, Year rest after three seconds and are back with a touch', (tester) async {
    SharedPreferences.setMockInitialValues({'memories': false});
    final originalThumb = thumbnailOf;
    thumbnailOf = (_, _, _) => _pixel;
    addTearDown(() => thumbnailOf = originalThumb);
    final app = _app(Api('https://k', client: MockClient((r) async => r.url.queryParameters['type'] == 'images'
        ? _json({'items': [for (var i = 0; i < 60; i++) _server('p$i', 60 - i).toJson()], 'more': false})
        : _json({'items': [], 'more': false}))));
    Future<void> open({bool reader = false}) async {
      await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Builder(
        builder: (c) => MediaQuery(data: MediaQuery.of(c).copyWith(accessibleNavigation: reader), child: PhotosScreen(key: ValueKey(reader), app: app)))));
      for (var i = 0; i < 5; i++) {
        await tester.pump(const Duration(milliseconds: 100));
      }
    }
    double seen() => tester.widget<AnimatedOpacity>(find.ancestor(of: find.byType(PhotoZoomBar), matching: find.byType(AnimatedOpacity)).first).opacity;

    await open();
    expect(seen(), 1);
    await tester.pump(const Duration(seconds: 3));
    expect(seen(), 0);
    expect(find.text('Month').hitTestable(), findsNothing, reason: 'nothing unseen is pressed');
    await tester.drag(find.byType(CustomScrollView), const Offset(0, 30));
    await tester.pump(const Duration(milliseconds: 400));
    expect(seen(), 1, reason: 'a touch brings it back');

    // Not while a finger is on the page.
    final finger = await tester.startGesture(tester.getCenter(find.text('Month')) - const Offset(0, 200));
    await tester.pump(const Duration(milliseconds: 100));
    await finger.moveBy(const Offset(0, 30));
    await tester.pump(const Duration(seconds: 5));
    expect(seen(), 1);
    await finger.up();
    await tester.pump(const Duration(seconds: 2));
    expect(seen(), 1);
    await tester.pump(const Duration(seconds: 2));
    expect(seen(), 0);

    await open(reader: true);
    await tester.pump(const Duration(seconds: 10));
    expect(seen(), 1, reason: 'someone who hears the buttons read out needs them to stay');
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets('resuming Photos refreshes just the first page and keeps the loaded tail', (tester) async {
    SharedPreferences.setMockInitialValues({'memories': false});
    final originalThumb = thumbnailOf;
    thumbnailOf = (_, _, _) => _pixel;
    addTearDown(() => thumbnailOf = originalThumb);
    final old = [for (var i = 0; i < 900; i++) _server('p$i', 900 - i)];
    var photos = old;
    final offsets = <int>[];
    final app = _app(Api('https://k', client: MockClient((r) async {
      final fields = r.url.queryParameters;
      if (fields['type'] != 'images') return _json({'items': [], 'more': false});
      if (!r.url.path.endsWith('/files')) return http.Response('{}', 404); // a server that gives no whole list
      final offset = int.parse(fields['offset']!), limit = int.parse(fields['limit']!);
      offsets.add(offset);
      return _json({'items': [for (final n in photos.skip(offset).take(limit)) n.toJson()], 'more': offset + limit < photos.length});
    })));
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: PhotosScreen(app: app)));
    for (var i = 0; i < 8; i++) {
      await tester.pump(const Duration(milliseconds: 100));
    }
    final scroll = tester.widget<CustomScrollView>(find.byType(CustomScrollView)).controller!;
    scroll.jumpTo(scroll.position.maxScrollExtent);
    for (var i = 0; i < 8; i++) {
      await tester.pump(const Duration(milliseconds: 100));
    }
    expect(offsets, [0, 160]);
    scroll.jumpTo(scroll.position.maxScrollExtent * .55);
    await tester.pump();
    expect(tester.widgetList<Preview>(find.byType(Preview)).first.node.id, matches(RegExp(r'^p[2-6]\d\d$')));
    final before = scroll.position.pixels;
    photos = [_server('added', 901), ...old];
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.paused);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    for (var i = 0; i < 8; i++) {
      await tester.pump(const Duration(milliseconds: 100));
    }
    expect(offsets, [0, 160, 0]);
    expect(scroll.position.pixels, before);
    expect(tester.widgetList<Preview>(find.byType(Preview)).first.node.id, matches(RegExp(r'^p[2-6]\d\d$')));
  });

  test('a kept receipt pairs again when any restore returns the server copy', () async {
    final phone = _phone('1', 2);
    final copies = _Library()..items = [phone];
    final status = PhotoStatus({'copy': (asset: '1', size: 10)}, {}, null);
    for (final trashed in [true, false]) {
      final server = _server('copy', 1, trashedAt: trashed ? _date : null);
      final feed = PhotoTimeline([
        lane([phone], local: true), lane([server], local: false),
      ], status, library: copies);
      await feed.next('all');
      await feed.checkCopies();
      expect(_ids(feed.rows('all')), [trashed ? 'phone:1' : 'copy']);
      expect(status.nodeOf('1', 10), 'copy');
    }
  });

  testWidgets('each photo stands under its own local day, at midnight, a minute before it, and in a list that goes back up', (tester) async {
    late List<PhotoRow> rows;
    int ms(int day, int hour, int minute) => DateTime(2025, 10, day, hour, minute).millisecondsSinceEpoch;
    // The clocks go back on the 26th in much of Europe: that day has 25 hours.
    final times = [ms(27, 0, 0), ms(26, 23, 59), ms(26, 0, 0), ms(25, 23, 59), ms(25, 0, 1), ms(26, 12, 0)];
    final list = [for (final (i, at) in times.indexed) Node('n$i', 'n$i.jpg', false, 1, 'image/jpeg', 1, at)];
    await tester.pumpWidget(MaterialApp(home: Builder(builder: (context) {
      rows = photoRows(context, list, 3, 360);
      return const SizedBox();
    })));
    final days = <(String, List<String>)>[];
    for (final row in rows) {
      if (row.day case final day?) days.add((day, []));
      if (row.nodes.isNotEmpty) days.last.$2.addAll(row.nodes.map((n) => n.id));
    }
    expect([for (final (day, ids) in days) '$day: ${ids.join(' ')}'], ['Mon, Oct 27: n0', 'Sun, Oct 26: n1 n2', 'Sat, Oct 25: n3 n4', 'Sun, Oct 26: n5']);
  });

  testWidgets('phone and server dates use the same local day heading', (tester) async {
    final today = DateTime.now();
    final earlier = DateTime(today.year, today.month, today.day, 0, 15);
    final later = earlier.add(const Duration(minutes: 30));
    final phone = PhonePhoto('1', 'phone.jpg', 10, earlier.millisecondsSinceEpoch, 'image/jpeg', 'camera', 1, false);
    final server = Node('server', 'server.jpg', false, 10, 'image/jpeg', 1, 0, takenAt: later.millisecondsSinceEpoch);
    late List<PhotoRow> rows;
    await tester.pumpWidget(MaterialApp(home: Builder(builder: (context) {
      rows = photoRows(context, [server, phone], 3, 360);
      return const SizedBox();
    })));
    expect(rows.map((row) => row.day).nonNulls, ['Today']);
    expect(rows.expand((row) => row.nodes), [server, phone]);
  });

  test('visibility comes from the two listings, even when a receipt exists', () async {
    SharedPreferences.setMockInitialValues({
      'camera-recent': [
        jsonEncode(SentFile('', 10, 1, vault: 'locked', node: 'vault', id: 'vault-asset')),
        jsonEncode(SentFile('same.jpg', 10, 2, node: 'excluded-folder-copy', id: 'local')),
        jsonEncode(SentFile('same.jpg', 10, 3, node: 'public-copy', id: 'locked-asset')),
      ],
    });
    final local = _phone('local', 2, bucket: 'never-backed-up');
    final library = _Library()..items = [local]; // Android exposes only public, visible media.
    final status = await PhotoStatus.read();
    final feed = PhotoTimeline([
      lane([local], local: true),
      lane([_server('public-copy', 1), _server('trashed', 0, trashedAt: 1)], local: false),
    ], status, library: library);
    await feed.next('all');
    await feed.checkCopies();
    expect(status.links, isNot(contains('vault')));
    expect(_ids(feed.rows('all')), ['phone:local', 'public-copy']);
    expect(feed.badge(feed.rows('all').last), PhotoBadge.server);
    expect(library.checks, ['locked-asset']);

    final requests = <Uri>[];
    final api = Api('https://k', client: MockClient((r) async {
      requests.add(r.url);
      expect(r.url.path, '/api/v1/files');
      expect(r.url.queryParameters['type'], 'images');
      expect(r.url.queryParameters['no_hidden'], '1');
      return _json({'items': [_server('visible', 1).toJson()], 'more': true});
    }));
    expect((await api.photoPage('images', 32, 16)).more, isTrue);
    expect(requests.single.queryParameters['offset'], '32');
    expect(requests.single.queryParameters['limit'], '16');
  });

  test('the first page of 60,000 items has bounded work and takes under a second', () async {
    const total = 15000, limit = 160;
    final read = <int>[];
    final feed = PhotoTimeline([
      for (var source = 0; source < 4; source++)
        PhotoLane(source.isOdd, source < 2, (_, offset) async {
          read.add(offset);
          return (
            items: List.generate(limit, (i) {
              final index = total - offset - i, date = index * 4 + source;
              return source < 2 ? _phone('$source-$index', date, video: source.isOdd) : _server('$source-$index', date);
            }),
            more: offset + limit < total,
          );
        }),
    ], PhotoStatus({}, {}, {}));
    final watch = Stopwatch()..start();
    await feed.next('all');
    await feed.checkCopies();
    final first = feed.rows('all');
    expect(watch.elapsed, lessThan(const Duration(seconds: 1)));
    expect(read, [0, 0, 0, 0]);
    expect(first.length, inInclusiveRange(limit, 4 * limit));
    expect(first.first.id, '3-15000');
  });

  testWidgets('deleting a phone-only selection asks Android directly and keeps a denied photo selected', (tester) async {
    SharedPreferences.setMockInitialValues({'memories': false});
    final monitor = BackupMonitor.instance..holdForLook = true;
    final library = _Library()..items = [_phone('only', 3)];
    PhoneLibrary.instance = library;
    var asked = 0;
    PhoneDelete.instance = PhoneDelete()
      ..sdk = (() async => 33)
      ..remove = (assets, toTrash) async {
        expect(assets, ['only']);
        expect(toTrash, isTrue);
        if (++asked == 1) return 0;
        library.items.clear();
        return 1;
      };
    addTearDown(() {
      PhoneLibrary.instance = PhoneLibrary();
      PhoneDelete.instance = PhoneDelete();
      monitor.holdForLook = false;
    });
    final app = _app(Api('https://k', client: MockClient((_) async => _json({'items': []}))));
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: PhotosScreen(app: app)));
    await tester.pumpAndSettle();
    await tester.longPress(find.byType(PhoneThumb));
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('Move to trash'));
    await tester.pumpAndSettle();
    expect(asked, 1);
    expect(find.text('From this phone'), findsNothing);
    expect(find.text('1 selected'), findsOneWidget);
    await tester.tap(find.byTooltip('Move to trash'));
    await tester.pumpAndSettle();
    expect(asked, 2);
    expect(find.byType(PhoneThumb), findsNothing);
  });

  testWidgets('a server photo loses its cloud-only badge as soon as it is saved', (tester) async {
    final node = _server('saved-photo', 1000);
    final app = _app(Api('https://k', client: MockClient((r) async =>
      _json({'items': [if (r.url.queryParameters['type'] == 'images') node.toJson()]}))));
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: PhotosScreen(app: app)));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey(PhotoBadge.server)), findsOneWidget);
    addTearDown(() => Offline.instance.noteSaved([]));
    Offline.instance.noteSaved([Offline.savedKey(node.name, node.size)]);
    await tester.pump();
    expect(find.byKey(const ValueKey(PhotoBadge.server)), findsNothing);
    expect(find.bySemanticsLabel('On this phone'), findsOneWidget);
  });

  testWidgets('chosen photos of the phone are backed up from the bar, and choosing is over at once', (tester) async {
    SharedPreferences.setMockInitialValues({'memories': false});
    PhoneLibrary.instance = _Library()..items = [_phone('10', 3), _phone('11', 2), _phone('12', 1)];
    final hold = Completer<Set<String>?>(), phone = _Asked(hold.future), before = handPhone;
    handPhone = () => phone;
    addTearDown(() {
      handPhone = before;
      PhoneLibrary.instance = PhoneLibrary();
    });
    final app = _app(Api('https://k', client: MockClient((r) async => _json({'items': []}))));
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), scaffoldMessengerKey: messenger, home: PhotosScreen(app: app)));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey(PhotoBadge.notBackedUp)), findsNWidgets(3));
    await tester.longPress(find.byType(PhoneThumb).at(0));
    await tester.pumpAndSettle();
    await tester.tap(find.byType(PhoneThumb).at(1));
    await tester.pumpAndSettle();
    await tester.runAsync(() async {
      await tester.tap(find.byKey(const ValueKey('photos-backup')));
      await Future<void>.delayed(const Duration(milliseconds: 100));
    });
    await tester.pump();
    expect(find.byKey(const ValueKey('photos-backup')), findsNothing, reason: 'choosing is over');
    expect(find.byKey(const ValueKey(PhotoBadge.uploading)), findsNWidgets(2));
    expect(find.byKey(const ValueKey(PhotoBadge.notBackedUp)), findsOneWidget);
    expect(Transfers.instance.items.single.name, '2 photos and videos');
    await tester.runAsync(() async => hold.complete({}));
    // As long as it takes on a busy computer, not a time that is mostly enough.
    for (var i = 0; i < 100 && find.byType(SnackBar).evaluate().isEmpty; i++) {
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 50)));
      await tester.pump();
    }
    await tester.pumpAndSettle();
    expect(find.text('2 could not be uploaded. Try again later.'), findsOneWidget, reason: 'this phone has none of them');
    expect(find.byKey(const ValueKey(PhotoBadge.notBackedUp)), findsNWidgets(3));
    expect(Transfers.instance.items, isEmpty);
  });

  // 2026-12-23, the owner: at each opening the clouds came first, and turned into phone and cloud a moment later.
  testWidgets('the marks are right from the first frame, however slow the server and the phone\'s own notes are', (tester) async {
    SharedPreferences.setMockInitialValues({});
    final place = listsPlace;
    listsPlace = () => throw const FileSystemException('none in a widget test');
    PhoneLibrary.instance = _Library()..items = [_phone('10', 2), _phone('11', 1)];
    PhoneCopies.instance = _SlowCopies()..found['server-10'] = (asset: '10', size: 10);
    addTearDown(() {
      listsPlace = place;
      PhoneLibrary.instance = PhoneLibrary();
    });
    final waiting = Completer<http.Response>();
    final app = _app(Api('https://k', client: MockClient((r) async => r.url.path.endsWith('/files') ? waiting.future : _json({'items': []}))));
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: PhotosScreen(app: app)));
    final seen = <int>{};
    for (var i = 0; i < 60; i++) {
      await tester.pump(const Duration(milliseconds: 16));
      if (find.byType(PhoneThumb).evaluate().isNotEmpty) seen.add(find.byKey(const ValueKey(PhotoBadge.backedUp)).evaluate().length);
    }
    expect(seen, {1});
    waiting.complete(_json({'items': [], 'more': false}));
    await tester.pumpAndSettle();
  });

  test('a photo of the server is known to be on the phone from last time, until the phone says what is there now', () async {
    final library = _Library()..items = [_phone('10', 1)];
    final receipts = <String, PhotoReceipt>{'a': (asset: '10', size: 10), 'b': (asset: '11', size: 10)};
    final feed = PhotoTimeline([PhotoLane.whole(false, [_server('a', 2), _server('b', 1)])], PhotoStatus(receipts, {}, {}), library: library, was: {'10': 10, '11': 10});
    expect([for (final n in feed.rows('all')) feed.badge(n)], [PhotoBadge.backedUp, PhotoBadge.backedUp]);
    await feed.checkCopies();
    expect([for (final n in feed.rows('all')) feed.badge(n)], [PhotoBadge.backedUp, PhotoBadge.server], reason: 'deleted from the phone meanwhile');
    expect(feed.marks, {'10': 10});
  });

  test('the marks are kept from one opening to the next', () async {
    final dir = Directory.systemTemp.createTempSync('marks');
    addTearDown(() => dir.deleteSync(recursive: true));
    final marks = PhotoMarks(() async => dir);
    expect(await marks.kept(), isEmpty);
    await marks.keep({'10': 10});
    expect(await PhotoMarks(() async => dir).kept(), {'10': 10});
    File('${dir.path}/${PhotoMarks.file}').writeAsStringSync('[half');
    expect(await PhotoMarks(() async => dir).kept(), isEmpty);
    await PhotoMarks(() async => throw const FileSystemException('full')).keep({'1': 1});
  });

  testWidgets('phone photos appear while the server is slow and the badge changes live', (tester) async {
    SharedPreferences.setMockInitialValues({'camera-enabled': true, 'camera-queue': ['10']});
    final place = listsPlace;
    listsPlace = () => throw const FileSystemException('none in a widget test');
    addTearDown(() => listsPlace = place);
    final p = await SharedPreferences.getInstance();
    final library = _Library()..items = [_phone('10', 2), _phone('11', 1)];
    PhoneLibrary.instance = library;
    final monitor = BackupMonitor.instance
      ..holdForLook = true
      ..live = LiveBackup(total: 1);
    addTearDown(() {
      PhoneLibrary.instance = PhoneLibrary();
      monitor
        ..holdForLook = false
        ..live = null
        ..recent = []
        ..enabled = false;
    });
    final waiting = Completer<http.Response>();
    final app = _app(Api('https://k', client: MockClient((r) async {
      if (r.url.path.endsWith('/files')) return waiting.future;
      return _json({'items': []});
    })));
    await monitor.refresh();
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: PhotosScreen(app: app)));
    for (var i = 0; i < 5; i++) {
      await tester.pump(const Duration(milliseconds: 16));
    }
    expect(find.byType(PhoneThumb), findsNWidgets(2));
    expect(find.byKey(const ValueKey(PhotoBadge.uploading)), findsOneWidget);
    await p.setStringList('camera-recent', [jsonEncode(SentFile('same.jpg', 10, 1, id: '10', node: 'server-10'))]);
    monitor.live = LiveBackup(total: 1, done: 1, sent: 1);
    await monitor.refresh();
    for (var i = 0; i < 5; i++) {
      await tester.pump(const Duration(milliseconds: 16));
    }
    expect(find.byKey(const ValueKey(PhotoBadge.uploading)), findsNothing);
    expect(find.byKey(const ValueKey(PhotoBadge.backedUp)), findsOneWidget);
    waiting.complete(_json({'items': [], 'more': false}));
    await tester.pumpAndSettle();
    expect(find.byType(PhoneThumb), findsNWidgets(2));
    expect(library.pages, 2);
  });

  testWidgets('from five across the marks on a photo shrink with it', (tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 2.75;
    addTearDown(tester.view.reset);
    final monitor = BackupMonitor.instance..holdForLook = true;
    PhoneLibrary.instance = _Library()..items = [_phone('1', 3, video: true)];
    addTearDown(() {
      monitor.holdForLook = false;
      PhoneLibrary.instance = PhoneLibrary();
    });
    Future<(double, double, double)> marks(int across) async {
      SharedPreferences.setMockInitialValues({'memories': false, 'photo-columns-level': 'day', 'photo-columns-day': across});
      await monitor.refresh();
      final app = _app(Api('https://k', client: MockClient((r) async => _json({'items': []}))));
      await tester.pumpWidget(MaterialApp(key: UniqueKey(), theme: themeOf(KB.dark, Brightness.dark), home: PhotosScreen(app: app)));
      await tester.pumpAndSettle();
      final cloud = find.descendant(of: find.byKey(const ValueKey(PhotoBadge.notBackedUp)), matching: find.byType(Icon));
      return (tester.getSize(cloud).width, tester.getSize(find.byType(VideoMark)).width, tester.getSize(find.byType(PhoneThumb)).width);
    }

    final four = await marks(4);
    expect(four.$1, closeTo(18, .5));
    for (final across in [8, 10]) {
      final (cloud, _, tile) = await marks(across);
      expect(cloud, 10, reason: 'never too small to read');
      expect(cloud / tile, lessThan(.3));
    }
    for (final across in [5, 6]) {
      final (cloud, play, tile) = await marks(across);
      expect(cloud / tile, closeTo(four.$1 / four.$3, .01), reason: 'the same part of the photo, $across across');
      expect(play / tile, lessThan(.26), reason: '$across across, without the time');
    }
    expect((await marks(2)).$1, 18, reason: 'no larger on large ones');
  });

  testWidgets('phone albums have their own part of Albums and use the photo grid', (tester) async {
    SharedPreferences.setMockInitialValues({
      'album-columns': 8,
      'camera-enabled': true,
      'camera-recent': [jsonEncode(SentFile('same.jpg', 10, 1, id: '1', node: 'server'))],
    });
    PhoneLibrary.instance = _Library()
      ..items = [_phone('1', 1)]
      ..albums = [const PhoneFolder('camera', 'Camera', 1, [(asset: '1', video: false)])];
    addTearDown(() => PhoneLibrary.instance = PhoneLibrary());
    thumbnailOf = (_, _, _) => _pixel;
    final app = _app(Api('https://k', client: MockClient((r) async {
      if (r.url.path.endsWith('/albums')) {
        return _json({'items': [
          {'id': 'a', 'name': 'Holiday', 'mine': true, 'owner': {'id': 'owner', 'username': 'owner'}, 'count': 1},
        ]});
      }
      return _json({'items': []});
    })));
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Scaffold(body: AlbumsView(app: app))));
    await tester.pumpAndSettle();
    final card = find.byKey(const ValueKey('phone-album-camera'));
    expect((find.text('Holiday').evaluate().length, card.evaluate().length), (1, 0));
    await tester.tap(find.text('Phone'));
    await tester.pumpAndSettle();
    expect(find.text('Holiday'), findsNothing);
    expect(find.byKey(const ValueKey('new-album')), findsNothing, reason: 'an album of KeptBox is not made here');
    expect(find.descendant(of: card, matching: find.byKey(const ValueKey(PhotoBadge.backedUp))), findsOneWidget);
    await tester.tap(card);
    await tester.pumpAndSettle();
    expect(find.byType(PhotosScreen), findsOneWidget);
    expect(find.byType(PhoneThumb), findsOneWidget);
    expect(find.byKey(const ValueKey(PhotoBadge.backedUp)), findsOneWidget);
  });

  testWidgets('⋮ on one server photo and one of this phone speaks of the selection, not of one file', (tester) async {
    SharedPreferences.setMockInitialValues({'memories': false});
    final monitor = BackupMonitor.instance..holdForLook = true;
    PhoneLibrary.instance = _Library()..items = [_phone('1', 3)];
    final originalThumb = thumbnailOf;
    thumbnailOf = (_, _, _) => _pixel;
    addTearDown(() {
      monitor
        ..holdForLook = false
        ..recent = [];
      PhoneLibrary.instance = PhoneLibrary();
      thumbnailOf = originalThumb;
    });
    await monitor.refresh();
    final app = _app(Api('https://k', client: MockClient((r) async => _json({'items': [
      if (r.url.queryParameters['type'] == 'images') _server('kept', 2).toJson(),
    ]}))));
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: PhotosScreen(app: app)));
    await tester.pumpAndSettle();
    await tester.longPress(find.byType(PhoneThumb));
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('Select all'));
    await tester.pumpAndSettle();
    expect(find.text('2 selected'), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('photos-more')));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('sel-lock')), findsOneWidget);
    expect(find.byKey(const ValueKey('sheet-lock')), findsNothing, reason: 'its trash and its name are those of one file');
  });

  testWidgets('drag follows the tile identity when a merge shortens the laid-out list', (tester) async {
    SharedPreferences.setMockInitialValues({'memories': false});
    final prefs = await SharedPreferences.getInstance();
    final monitor = BackupMonitor.instance..holdForLook = true;
    final library = _Library()..items = [_phone('1', 3), _phone('2', 1)];
    PhoneLibrary.instance = library;
    final originalThumb = thumbnailOf;
    thumbnailOf = (_, _, _) => _pixel;
    addTearDown(() {
      monitor
        ..holdForLook = false
        ..recent = [];
      PhoneLibrary.instance = PhoneLibrary();
      thumbnailOf = originalThumb;
    });
    await monitor.refresh();
    final app = _app(Api('https://k', client: MockClient((r) async => _json({'items': [
      if (r.url.queryParameters['type'] == 'images') _server('copy', 2).toJson(),
    ]}))));
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: PhotosScreen(app: app)));
    await tester.pumpAndSettle();
    final finger = await tester.startGesture(tester.getCenter(find.byType(PhoneThumb).first));
    await tester.pump(const Duration(milliseconds: 700));
    await tester.pump();
    final oldPosition = tester.getCenter(find.byType(PhoneThumb).last);
    await prefs.setStringList(cameraRecentKey, [jsonEncode(SentFile('same.jpg', 10, 1, id: '1', node: 'copy'))]);
    await monitor.refresh();
    await tester.idle();
    // The pointer still hits the third tile from the previous frame.
    await finger.moveTo(oldPosition);
    await finger.up();
    await tester.pumpAndSettle();
    expect(find.byType(PhoneThumb), findsOneWidget);
    expect(find.text('2 selected'), findsOneWidget);
  });
}
