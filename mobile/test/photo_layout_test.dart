import 'dart:convert';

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
  final all = [camera, chat, shots];

  late Map<String, (String, String)> folders; // id: the folder it is in, its name
  late List<Map<String, dynamic>> asked; // of the server, to put photos in order
  late Map<String, dynamic>? plan; // what it says would go; null: a server from before
  late bool away;

  setUp(() {
    SharedPreferences.setMockInitialValues({});
    FlutterSecureStorage.setMockInitialValues({});
    folders = {'root': ('', ''), 'cam': ('root', 'Camera'), 'wa': ('root', 'WhatsApp Images'), 'work': ('root', 'Work')};
    asked = [];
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
      expect([for (final f in how!['from'] as List) (f['id'], f['album'], f['into'])], [('cam', 'Camera', 'ph'), ('wa', 'WhatsApp Images', 'ph'), ('ph-c', 'Camera', 'ph')]);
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
      await tap(tester, key('arrange-yes'));
      expect(asked.last['background'] ?? asked[asked.length - 2]['background'], true);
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
