import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/camera_backup.dart';
import 'package:keptbox/connection.dart';
import 'package:keptbox/phone.dart';
import 'package:keptbox/phone_copies.dart';
import 'package:keptbox/phone_media.dart';
import 'package:keptbox/photo_layout.dart';
import 'package:keptbox/screens/photo_layout.dart';
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/shared_place.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart';
import 'package:shared_preferences/shared_preferences.dart';

/// Where the phone's photos lie on the server: one choice for all albums, and what lies there from before (ADR 0107).
void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  Album album(String id, String name) => Album(id, name, () async => const [], count: 1);
  final camera = album('c', 'Camera'), chat = album('w', 'WhatsApp Images'), shots = album('s', 'Screenshots');
  var all = [camera, chat, shots];

  late Map<String, (String, String)> folders; // id: the folder it is in, its name
  late List<Map<String, dynamic>> asked; // of the server, to put photos in order
  const knowing = <String, dynamic>{ // once the phone has said which album photos are of
    'folders': [{'id': 'ph', 'files': 5200, 'there': 0, 'unknown': 310, 'unsaid': 310, 'shared': false, 'across': 0}],
    'examples': [{'from': 'Photos/2026/a.jpg', 'to': 'Camera/a.jpg'}],
    'then': [
      {'into': 'ph', 'path': '2026', 'files': 310, 'stay': 310, 'now': 5410},
      {'into': 'ph', 'path': '2025', 'files': 0, 'stay': 0, 'now': 12},
      {'into': 'ph', 'path': 'WhatsApp Images', 'files': 1300, 'stay': 0, 'now': 0},
      {'into': 'ph', 'path': 'Camera', 'files': 3900, 'stay': 0, 'now': 100},
      {'into': 'chat', 'path': '', 'files': 7, 'stay': 0},
    ],
  };
  late Map<String, dynamic>? plan; // what it says would go; null: a server from before
  late bool away;
  late List<Map<String, dynamic>> told; // which album photos are of

  setUp(() {
    SharedPreferences.setMockInitialValues({});
    FlutterSecureStorage.setMockInitialValues({});
    folders = {'root': ('', ''), 'cam': ('root', 'Camera'), 'wa': ('root', 'WhatsApp Images'), 'work': ('root', 'Work')};
    asked = [];
    told = [];
    plan = {'folders': [{'id': 'cam', 'files': 1200, 'there': 0, 'unknown': 0, 'shared': false, 'across': 0}], 'examples': [{'from': 'Camera/a.jpg', 'to': 'Camera/2026/12/a.jpg'}]};
    away = false;
  });

  Api api() => Api('https://k', token: 't', client: MockClient((r) async {
        if (away) throw http.ClientException('away');
        final parts = r.url.pathSegments;
        http.Response json(Object o, [int status = 200]) => http.Response.bytes(utf8.encode(jsonEncode(o)), status, headers: {'content-type': 'application/json'});
        if (r.url.path.endsWith('/photos/arrange')) {
          if (plan == null) return json({'error': {'code': 'not_found', 'message': 'no'}}, 404);
          final how = jsonDecode(r.body) as Map<String, dynamic>;
          asked.add(how);
          return json(how['plan'] == true ? plan! : {'went': 1200, 'refused': <Object>[]});
        }
        if (r.url.path.endsWith('/photos/phone-albums')) {
          final albums = (jsonDecode(r.body) as Map<String, dynamic>)['albums'] as Map<String, dynamic>;
          told.add(albums);
          if (plan != null) plan = knowing;
          return json({'noted': albums.values.fold<int>(0, (n, ids) => n + (ids as List).length)});
        }
        if (parts.last == 'children') {
          final parent = parts[parts.length - 2];
          if (r.method == 'GET') return json({'items': [for (final e in folders.entries) if (e.key != 'root' && e.value.$1 == parent) {'id': e.key, 'name': e.value.$2, 'kind': 'dir', 'rev': 1, 'mtime': 0}]});
          final name = jsonDecode(r.body)['name'] as String, there = folders.entries.where((e) => e.value == (parent, name)).firstOrNull?.key;
          final id = there ?? 'new-$name';
          folders[id] = (parent, name);
          return json({'id': id, 'name': name, 'kind': 'dir'}, there == null ? 201 : 200);
        }
        if (parts[parts.length - 2] == 'nodes') return json({'id': parts.last, 'name': folders[parts.last]!.$2, 'kind': 'dir', 'rev': 1, 'mtime': 0});
        return json({'items': <Object>[]});
      }))..wait = (_) async {};

  /// From [now] to [next], and what the server would be asked.
  Future<Map<String, dynamic>?> after(Laid now, Laid next, {Map<String, String> places = const {}}) async {
    await changeLayout(now, next, all, saveOwn: (_) async {});
    return arrangement(api(), 'root', next, all, places);
  }

  const none = <String, String>{};
  Laid before([Map<String, String> places = const {'c': 'Camera', 'w': 'WhatsApp Images', 's': 'Screenshots'}, DateFolders dates = DateFolders.none]) => laidNow(PhotoLayout(dates: dates), places, all);

  group('how it was before there was a choice', () {
    test('each album under its name in My files is My files as the main folder; what was chosen otherwise is an own folder', () {
      expect(before().layout, const PhotoLayout(main: ''));
      expect(before().own, isEmpty);
      final had = before({'c': 'Camera', 'w': 'Phone/Chat'}, DateFolders.year);
      expect(had.layout, const PhotoLayout(main: '', dates: DateFolders.year));
      expect(had.own, {'w': 'Phone/Chat', 's': 'Camera'}, reason: 'one with no place goes to Camera, as it always did');
    });

    test('the folders by date of before there was more are kept', () async {
      SharedPreferences.setMockInitialValues({'camera-sorted': 'month'});
      expect(await loadLayout(), const PhotoLayout(dates: DateFolders.month));
      SharedPreferences.setMockInitialValues({'camera-sorted': 'together'});
      expect(await loadLayout(), const PhotoLayout());
    });
  });

  group('what the server is asked', () {
    test('each old folder says its album, and all go into the main one', () async {
      final how = await after(before(), (layout: const PhotoLayout(main: 'Photos', dates: DateFolders.month, dateFirst: true), own: none));
      expect(how!['from'], [
        {'id': 'cam', 'into': 'new-Photos', 'album': 'Camera', 'flat': true},
        {'id': 'wa', 'into': 'new-Photos', 'album': 'WhatsApp Images', 'flat': true},
      ], reason: 'Screenshots has no folder there: nothing to go');
      expect((how['album'], how['date'], how['date_first']), (true, 'yyyy/MM', true));
      expect(how['albums'], ['Camera', 'WhatsApp Images', 'Screenshots']);
      expect(how['offset'], DateTime.now().timeZoneOffset.inMinutes);
    });

    test('a folder of several albums does not say whose a photo is', () async {
      final how = await after(before(none), (layout: const PhotoLayout(main: 'Photos'), own: none));
      expect(how!['from'], [{'id': 'cam', 'into': 'new-Photos', 'flat': true}]);
    });

    test('from dates first to albums first: out of the main folder and those by date in it', () async {
      folders['ph'] = ('root', 'Photos');
      final how = await after((layout: const PhotoLayout(main: 'Photos', dates: DateFolders.year, dateFirst: true), own: none), (layout: const PhotoLayout(main: 'Photos', dates: DateFolders.year), own: none));
      expect(how!['from'], [{'id': 'ph', 'into': 'ph'}]);
    });

    test('photos no phone sent lie in the main folder and in the one of Immich: both are looked through', () async {
      folders
        ..['ph'] = ('root', 'Photos')
        ..['im'] = ('root', 'From Immich');
      const next = (layout: PhotoLayout(main: 'Photos'), own: none);
      expect((await arrangement(api(), 'root', next, all, none))!['from'], [{'id': 'ph', 'into': 'ph'}, {'id': 'im', 'into': 'ph'}], reason: 'also when nothing was ever sent before');
      final how = await after((layout: const PhotoLayout(main: 'Photos', albums: false), own: none), next);
      expect(how!['from'], [{'id': 'ph', 'into': 'ph'}, {'id': 'im', 'into': 'ph'}], reason: 'and what lies by year in it, though the phone made no such folders');
      SharedPreferences.setMockInitialValues({});
      expect((await arrangement(api(), 'root', (layout: const PhotoLayout(main: ''), own: none), all, none))!['from'], [{'id': 'im', 'into': 'root'}], reason: 'My files itself holds anything');
      expect(await arrangement(api(), 'root', (layout: PhotoLayout(main: sharedPlace('fam', 'Family')), own: none), all, none), isNull);
    });

    test('the phone says of each photo there which album it is of, each once, and nothing of a list of its own', () async {
      final dir = Directory.systemTemp.createTempSync('layout');
      addTearDown(() => dir.deleteSync(recursive: true));
      final had = PhoneCopies.instance;
      addTearDown(() => PhoneCopies.instance = had);
      PhoneCopies.instance = PhoneCopies()..place = () async => dir;
      List<({String id, bool isVideo, int? taken})> ids(int from, int to) => [for (var i = from; i < to; i++) (id: 'p$i', isVideo: false, taken: 1)];
      Album of(String name, int from, int to, {bool phones = false}) => Album(name, name, () async => const [], ids: () async => ids(from, to), madeByPhone: phones);
      expect(await sayAlbums(api(), [of('Camera', 0, 10)]), 0, reason: 'nothing is known to be there');
      await PhoneCopies.instance.writeReceipts({for (var i = 0; i < 6000; i++) 'n$i': (asset: 'p$i', size: 1)});
      expect(await sayAlbums(api(), [of('Videos', 0, 6000, phones: true), of('Camera', 0, 5500), of('Mum / Dad', 5400, 7000)]), 6000);
      expect(told, hasLength(2));
      expect([for (final t in told) t.map((k, v) => MapEntry(k, (v as List).length))], [{'Camera': 5000}, {'Camera': 500, 'Mum ／ Dad': 500}]);
    });

    test('an Android phone says all albums in one answer: none is gone through by itself, which took it half a minute', () async {
      final dir = Directory.systemTemp.createTempSync('layout');
      addTearDown(() => dir.deleteSync(recursive: true));
      final had = PhoneCopies.instance, library = PhoneLibrary.instance;
      addTearDown(() {
        PhoneCopies.instance = had;
        PhoneLibrary.instance = library;
      });
      PhoneCopies.instance = PhoneCopies()..place = () async => dir;
      PhoneLibrary.instance = _Quick({'c': [1, 2, 3], 'w': [4, 9], 'gone': [5]});
      Album of(String id, String name) => Album(id, name, () async => fail('gone through'), ids: () async => fail('gone through'));
      await PhoneCopies.instance.writeReceipts({for (var i = 1; i < 6; i++) 'n$i': (asset: '$i', size: 1)});
      expect(await sayAlbums(api(), [of('c', 'Camera'), of('w', 'Chat'), of('new', 'Empty')]), 4);
      expect(told, [{'Camera': ['n1', 'n2', 'n3'], 'Chat': ['n4']}]);
    });

    test('an album that gets a folder of its own takes its photos along, and what others are to see is not touched', () async {
      final own = await after(before(), (layout: const PhotoLayout(main: ''), own: {'w': 'Work/Chat'}));
      expect((own!['from'] as List).last, {'id': 'wa', 'into': 'new-Chat', 'album': 'WhatsApp Images', 'own': true, 'flat': true});
      SharedPreferences.setMockInitialValues({});
      final shared = await after(before(), (layout: const PhotoLayout(main: ''), own: {'c': sharedPlace('fam', 'Family'), 'w': sharedPlace('fam', 'Family')}));
      expect(shared, isNull);
      SharedPreferences.setMockInitialValues({});
      final back = await after((layout: const PhotoLayout(main: ''), own: {'c': sharedPlace('fam', 'Family')}), (layout: const PhotoLayout(main: 'Photos'), own: none));
      expect([for (final f in back!['from'] as List) f['id']], ['wa'], reason: 'the photos in the folder of another person stay there');
    });

    test('changed twice, the folders from the first time are still known; one that was renamed is found by its id', () async {
      const first = (layout: PhotoLayout(main: 'Photos'), own: none);
      await changeLayout(before(), first, all, saveOwn: (_) async {});
      folders
        ..['ph'] = ('root', 'Photos')
        ..['ph-c'] = ('ph', 'Camera')
        ..['wa'] = ('root', 'Chat of 2026');
      final how = await after(first, (layout: const PhotoLayout(main: 'Photos', albums: false, dates: DateFolders.year), own: none), places: {'WhatsApp Images': 'wa'});
      expect([for (final f in how!['from'] as List) (f['id'], f['album'], f['into'])], [('cam', 'Camera', 'ph'), ('wa', 'WhatsApp Images', 'ph'), ('ph-c', 'Camera', 'ph'), ('ph', null, 'ph')]);
    });
  });

  test('a new folder is not one that was deleted: nothing goes again for it', () async {
    final phone = RealPhone();
    await phone.savePlaceIds({'Camera': 'cam'});
    await changeLayout(before(), (layout: const PhotoLayout(main: 'Photos'), own: {'s': sharedPlace('fam', 'Family')}), all, saveOwn: phone.saveAlbumDestinations);
    expect(await phone.placeIds(), {'Photos/Camera': '', 'Photos/WhatsApp Images': '', 'Camera': 'cam'}, reason: 'one shared with others is looked through: they are to see what is in it');
    await phone.savePlaceIds({'Photos/Camera': 'x'});
    expect((await phone.placeIds())['Photos/Camera'], 'x');
  });

  group('the page', () {
    setUp(() {
      final phone = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
      phone.setMockMethodCallHandler(const MethodChannel('keptbox/folders'), (c) async => null);
    });

    Future<void> settle(WidgetTester tester) async {
      for (var i = 0; i < 8; i++) {
        await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 10)));
        await tester.pump(const Duration(milliseconds: 100));
      }
    }

    Future<void> open(WidgetTester tester, {Map<String, Object>? saved, Size size = const Size(390, 1100), double text = 1}) async {
      tester.view
        ..physicalSize = size
        ..devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      SharedPreferences.setMockInitialValues(saved ?? {albumsKey: ['c', 'w'], albumDestKey: jsonEncode({'c': 'Camera', 'w': 'WhatsApp Images'})});
      final a = api();
      final app = App(api: a, me: Me('robin', 'root', 1 << 30), connection: Connection(a, remote: a.base), signOut: () async {});
      final phone = RealPhone();
      await tester.pumpWidget(const SizedBox());
      await tester.pumpWidget(MaterialApp(
        key: UniqueKey(),
        navigatorKey: navigator,
        theme: themeOf(KB.dark, Brightness.dark),
        builder: (c, child) => MediaQuery(data: MediaQuery.of(c).copyWith(textScaler: TextScaler.linear(text)), child: child!),
        home: Scaffold(
          body: Builder(
            builder: (c) => TextButton(
              onPressed: () => Navigator.of(c).push(MaterialPageRoute<void>(builder: (_) => PhotoLayoutPage(app: app, phone: phone, albums: all, chosen: const {'c', 'w'}, onSaved: () {}))),
              child: const Text('open'),
            ),
          ),
        ),
      ));
      await tester.tap(find.text('open'));
      await settle(tester);
    }

    List<String> look(WidgetTester tester) => [
          for (final e in find.descendant(of: find.byType(LayoutLook), matching: find.byType(Text)).evaluate()) (e.widget as Text).data!,
        ];
    Finder key(String k) => find.byKey(ValueKey(k));
    Future<void> tap(WidgetTester tester, Finder f) async {
      if (f.evaluate().isEmpty) await tester.scrollUntilVisible(f, 80, scrollable: find.descendant(of: find.byType(PhotoLayoutPage), matching: find.byType(Scrollable)).first);
      await tester.ensureVisible(f);
      await tester.pump(const Duration(milliseconds: 300));
      await tester.tap(f);
      await settle(tester);
    }

    testWidgets('it shows how the folders are, and at each choice how they would be; nothing is changed until one says so', (tester) async {
      final now = DateTime.now(), y = '${now.year}', m = '${now.month}'.padLeft(2, '0'), d = '${now.day}'.padLeft(2, '0'), photo = 'IMG_$y$m$d.jpg';
      await open(tester);
      expect(look(tester), ['My files', 'Camera', photo, 'WhatsApp Images']);
      expect(key('layout-save'), findsNothing);
      expect(find.text('Which comes first'), findsNothing);
      await tap(tester, key('layout-main'));
      await tap(tester, key('main-usual'));
      expect(look(tester), ['Photos', 'Camera', photo, 'WhatsApp Images']);
      await tap(tester, key('layout-dates'));
      await tap(tester, key('dates-month'));
      expect(look(tester), ['Photos', 'Camera', y, m, photo, 'WhatsApp Images']);
      await tap(tester, find.text('Date'));
      expect(look(tester), ['Photos', y, m, 'Camera', photo, 'WhatsApp Images']);
      await tap(tester, key('layout-albums'));
      expect(look(tester), ['Photos', y, m, photo]);
      expect(find.text('Which comes first'), findsNothing);
      expect((await loadLayout()).main, isNull);
      expect(asked, isEmpty);
    });

    testWidgets('used, it is written down and the older ones are asked about; yes has the server move them', (tester) async {
      await open(tester);
      await tap(tester, key('layout-main'));
      await tap(tester, key('main-usual'));
      await tap(tester, key('layout-dates'));
      await tap(tester, key('dates-month'));
      await tap(tester, key('layout-save'));
      expect(await loadLayout(), const PhotoLayout(main: 'Photos', dates: DateFolders.month));
      expect(await RealPhone().albumDestinations(), isEmpty, reason: 'they had no folder chosen by hand');
      expect(find.text('Move the older ones too?'), findsOneWidget);
      expect(find.textContaining('1,200'), findsWidgets);
      expect(find.text('Photos › Camera › 2026 › 12 › a.jpg'), findsOneWidget);
      expect(asked.map((x) => x['plan']), [true]);
      plan = {'folders': <Object>[], 'examples': <Object>[]};
      await tap(tester, key('arrange-yes'));
      expect(asked[1]['background'], true);
      expect(asked[1]['from'], asked[0]['from']);
      expect(find.text('1,200 photos are in their new folders'), findsOneWidget);
      expect(key('layout-before'), findsNothing);
      expect(await placesBefore(), isEmpty, reason: 'nothing is left in them');
      await tester.pump(const Duration(seconds: 10));
    });

    testWidgets('photos from Immich by year, put into albums: the folders are shown as they will be, and what stays', (tester) async {
      folders['ph'] = ('root', 'Photos');
      final dir = Directory.systemTemp.createTempSync('layout'), had = PhoneCopies.instance;
      addTearDown(() => dir.deleteSync(recursive: true));
      addTearDown(() => PhoneCopies.instance = had);
      PhoneCopies.instance = PhoneCopies()..place = () async => dir;
      await tester.runAsync(() => PhoneCopies.instance.writeReceipts({'n1': (asset: 'c1', size: 1)}));
      final before = all;
      addTearDown(() => all = before);
      all = [Album('c', 'Camera', () async => const [], count: 1, ids: () async => [(id: 'c1', isVideo: false, taken: 1)]), chat, shots];
      plan = {'folders': [{'id': 'ph', 'files': 0, 'there': 0, 'unknown': 5510, 'unsaid': 5510, 'shared': false, 'across': 0}], 'examples': <Object>[], 'then': <Object>[]};
      await open(tester, saved: {
        albumsKey: ['c', 'w'],
        'camera-layout': jsonEncode(const PhotoLayout(main: 'Photos', albums: false, dates: DateFolders.year).toJson()),
      });
      await tap(tester, key('layout-albums'));
      await tap(tester, key('layout-dates'));
      await tap(tester, key('dates-none'));
      await tap(tester, key('layout-save'));
      expect(told, isNotEmpty);
      expect(told.first, {'Camera': ['n1']});
      List<String> tree() => [for (final e in find.descendant(of: find.byType(FoldersThen), matching: find.byType(Text)).evaluate()) (e.widget as Text).data!.replaceAll(RegExp('[\u2066\u2069]'), '')];
      expect(tree(), ['Photos', 'Camera', '+3,800 → 3,900', 'WhatsApp Images', '+1,300', '2026', '310 stay'], reason: 'how many come, and how many it is then; an emptied folder goes');
      expect(find.text('5,200 photos and videos on your server still lie in the old folders.'), findsWidgets);
      expect(find.text('310 photos and videos stay where they are: nothing says which album they are from.'), findsOneWidget);
      final yes = tester.widget<FilledButton>(key('arrange-yes'));
      expect(yes.style!.backgroundColor!.resolve({}), KB.dark.danger);
      await tap(tester, key('arrange-yes'));
      expect(asked.where((x) => x['background'] == true), hasLength(1));
      await tester.pump(const Duration(seconds: 10));
    });

    testWidgets('nothing says which album any is of: that is said, not only where new ones go', (tester) async {
      folders['ph'] = ('root', 'Photos');
      plan = {'folders': [{'id': 'ph', 'files': 0, 'there': 0, 'unknown': 310, 'unsaid': 310, 'shared': false, 'across': 0}], 'examples': <Object>[], 'then': <Object>[]};
      await open(tester, saved: {
        albumsKey: ['c', 'w'],
        'camera-layout': jsonEncode(const PhotoLayout(main: 'Photos', albums: false, dates: DateFolders.year).toJson()),
      });
      await tap(tester, key('layout-albums'));
      await tap(tester, key('layout-save'));
      expect(key('arrange-yes'), findsNothing);
      expect(find.textContaining('310 photos and videos stay where they are'), findsOneWidget);
      expect(key('layout-before'), findsNothing);
      await tester.pump(const Duration(seconds: 10));
    });

    testWidgets('a hundred folders: the fullest are shown, and how many more there are', (tester) async {
      tester.view
        ..physicalSize = const Size(320, 900)
        ..devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Scaffold(body: SingleChildScrollView(child: FoldersThen(main: 'Photos', folders: [
        for (var i = 0; i < 100; i++) (path: 'Album $i', files: 100 + i, stay: 0, now: null),
        for (var y = 2020; y < 2026; y++) (path: 'Camera/$y', files: 1000, stay: 0, now: null),
        (path: '2019', files: 3000, stay: 3000, now: null),
        (path: '', files: 2, stay: 0, now: null),
      ])))));
      expect([for (final e in find.byType(Text).evaluate()) (e.widget as Text).data!],
          ['Photos', 'Camera', '6,000', '2025', '1,000', '2024', '1,000', '2023', '1,000', '3 more folders', 'Album 99', '199', 'Album 98', '198', 'Album 97', '197', 'Album 96', '196', '96 more folders', '2019', '3,000 stay', 'Photos and videos', '2']);
      expect(tester.takeException(), isNull);
    });

    // The owner, 2026-12-26: "1903" said nothing; "+120 → 1903" does.
    testWidgets('each folder says how many come or go, and those where something changes stand first', (tester) async {
      await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: const Scaffold(body: SingleChildScrollView(child: FoldersThen(main: 'Photos', folders: [
        (path: 'Trips', files: 5000, stay: 0, now: 5000),
        (path: 'Camera/2025', files: 1903, stay: 0, now: 1783),
        (path: 'Camera/2026/12', files: 80, stay: 0, now: 0), // it only gets months: the album and the year have what they had
        (path: 'Camera/2026', files: 0, stay: 0, now: 100),
        (path: 'Mixed', files: 30, stay: 10, now: 12),
        (path: '', files: 7, stay: 0, now: 9),
      ])))));
      String plain(Object? s) => '$s'.replaceAll(RegExp('[\u2066\u2069]'), '');
      expect([for (final e in find.byType(Text).evaluate()) plain((e.widget as Text).data)],
          ['Photos', 'Camera', '+100 → 1,983', '2026', '−20 → 80', '2025', '+120 → 1,903', 'Mixed', '+18 → 30 · 10 stay', 'Trips', '5,000', 'Photos and videos', '−2 → 7']);
    });

    for (final dir in TextDirection.values) {
      testWidgets('long names and numbers fit a small phone with large text, ${dir.name}', (tester) async {
        tester.view
          ..physicalSize = const Size(320, 900)
          ..devicePixelRatio = 1;
        addTearDown(tester.view.reset);
        await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: MediaQuery(
          data: const MediaQueryData(size: Size(320, 900), textScaler: TextScaler.linear(1.6)),
          child: Directionality(textDirection: dir, child: const Scaffold(body: SingleChildScrollView(child: FoldersThen(main: 'Photos', folders: [
            (path: 'WhatsApp Business Animated Gifs from my family/2026', files: 123456, stay: 1200, now: 23456),
            (path: 'Camera', files: 98765, stay: 0, now: 1),
            (path: 'Trip', files: 5, stay: 0, now: 5),
          ])))),
        )));
        expect(tester.takeException(), isNull);
        final number = find.textContaining('98,765');
        expect(tester.getRect(number).left, greaterThanOrEqualTo(0));
        expect(tester.getRect(number).right, lessThanOrEqualTo(320));
        expect(tester.getSize(find.textContaining('WhatsApp')).width, greaterThan(200), reason: 'the name can still be told');
        final trip = tester.getRect(find.text('Trip')), five = tester.getRect(find.text('5'));
        expect(five.center.dy, closeTo(trip.center.dy, 3), reason: 'beside it where there is room, at the far end');
        expect(dir == TextDirection.ltr ? five.right : 320 - five.left, greaterThan(300));
      });
    }

    testWidgets('all of the main folder goes elsewhere: an example is shown, not a tree with nothing in it', (tester) async {
      folders['ph'] = ('root', 'Photos');
      plan = {
        'folders': [{'id': 'ph', 'files': 40, 'there': 0, 'unknown': 0, 'shared': false, 'across': 0}],
        'examples': [{'from': 'Photos/2026/a.jpg', 'to': 'Chat/a.jpg'}],
        'then': [{'into': 'ph', 'path': '2026', 'files': 0, 'stay': 0, 'now': 40}, {'into': 'chat', 'path': '', 'files': 40, 'stay': 0, 'now': 0}],
      };
      await open(tester, saved: {albumsKey: ['c', 'w'], 'camera-layout': jsonEncode(const PhotoLayout(main: 'Photos').toJson())});
      await tap(tester, key('layout-before'));
      expect(find.byType(FoldersThen), findsNothing);
      expect(find.textContaining('Chat'), findsWidgets);
    });

    // "It stays there and confuses me" (the owner, 2026-12-26): it is about how it is now, not about what one is choosing.
    testWidgets('the older ones are not offered while one chooses, and nothing moves on the page for it', (tester) async {
      folders['ph'] = ('root', 'Photos');
      plan = {...plan!, 'folders': [{'id': 'ph', 'files': 392, 'there': 1511, 'unknown': 0, 'shared': false, 'across': 0}]};
      await open(tester, saved: {albumsKey: ['c', 'w'], 'camera-layout': jsonEncode(const PhotoLayout(main: 'Photos').toJson())});
      expect(key('layout-before'), findsOneWidget);
      double top(String k) => tester.getTopLeft(key(k)).dy;
      expect(top('layout-before'), greaterThan(top('layout-dates')));
      final was = (top('layout-main'), top('layout-albums'));
      await tap(tester, key('layout-main'));
      await tap(tester, key('main-files'));
      expect(key('layout-before'), findsNothing);
      expect((top('layout-main'), top('layout-albums')), was);
      await tap(tester, key('layout-main'));
      await tap(tester, key('main-usual'));
      expect(key('layout-before'), findsOneWidget);
    });

    testWidgets('only new ones: nothing moves, and the older ones can follow another day', (tester) async {
      await open(tester);
      await tap(tester, key('layout-albums'));
      expect(look(tester).first, 'Photos', reason: 'with no folder at all they would lie loose among the other files');
      await tap(tester, key('layout-save'));
      await tap(tester, key('arrange-no'));
      expect([for (final x in asked) if (x['plan'] != true) x], isEmpty);
      expect(key('layout-before'), findsOneWidget);
      await tester.pump(const Duration(seconds: 10));
      await tap(tester, key('layout-before'));
      plan = {'folders': <Object>[], 'examples': <Object>[]};
      await tap(tester, key('arrange-yes'));
      expect(asked.last['background'] ?? asked[asked.length - 2]['background'], true);
      expect(key('layout-before'), findsNothing, reason: 'they went: it said so of all of them for as long as the page was open');
      await tester.pump(const Duration(seconds: 10));
    });

    testWidgets('a server from before, or none in reach: new photos go there all the same', (tester) async {
      plan = null;
      await open(tester);
      await tap(tester, key('layout-main'));
      await tap(tester, key('main-usual'));
      await tap(tester, key('layout-save'));
      expect(find.text('Move the older ones too?'), findsNothing);
      expect(find.text('New photos go there from now on.'), findsOneWidget);
      expect((await loadLayout()).main, 'Photos');
      await tester.pump(const Duration(seconds: 10));
      away = true;
      await open(tester);
      await tap(tester, key('layout-main'));
      await tap(tester, key('main-usual'));
      await tap(tester, key('layout-save'));
      expect((await loadLayout()).main, 'Photos');
      expect(await placesBefore(), hasLength(2), reason: 'asked about when the server is there again');
      await tester.pump(const Duration(seconds: 10));
    });

    testWidgets('an album with a folder chosen by hand keeps it until one puts it in; leaving asks first', (tester) async {
      await open(tester, saved: {albumsKey: ['c', 'w'], albumDestKey: jsonEncode({'c': 'Camera', 'w': 'Work/Chat'})});
      expect(look(tester), isNot(contains('WhatsApp Images')));
      expect(find.text('With a folder of their own'), findsOneWidget);
      await tap(tester, key('layout-own'));
      expect(look(tester), contains('WhatsApp Images'));
      await tap(tester, find.byTooltip('Back'));
      expect(find.text('Leave without saving?'), findsOneWidget);
      await tap(tester, find.text('Leave'));
      expect(find.byType(PhotoLayoutPage), findsNothing);
      expect(await RealPhone().albumDestinations(), {'c': 'Camera', 'w': 'Work/Chat'});
    });

    testWidgets('on a small phone with large letters nothing runs over', (tester) async {
      folders.addAll({'long': ('root', 'A rather long name of a folder'), 'more': ('long', 'and one more in it')});
      await open(tester, size: const Size(320, 560), text: 1.6, saved: {
        albumsKey: ['c', 'w'],
        albumDestKey: jsonEncode({'w': 'Work/Chat'}),
        'camera-layout': jsonEncode(const PhotoLayout(main: 'A rather long name of a folder/and one more in it', dates: DateFolders.day, dateFirst: true).toJson()),
      });
      await tap(tester, key('layout-albums'));
      await tap(tester, key('layout-albums'));
      await tap(tester, key('layout-dates'));
      expect(tester.takeException(), isNull);
      await tap(tester, key('dates-dayInYear'));
      await tap(tester, key('layout-save'));
      expect(tester.takeException(), isNull);
      expect(key('arrange-yes'), findsOneWidget);
    });
  });
}

class _Quick extends PhoneLibrary {
  _Quick(this.all);
  final Map<String, List<int>> all;
  @override
  Future<Map<String, List<int>>?> inAlbums() async => all;
}
