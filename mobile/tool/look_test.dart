// ignore_for_file: invalid_use_of_visible_for_testing_member
// Draws the screens to PNG files, to look at the design without a phone:
//   flutter test tool/look_test.dart --update-goldens
// Not a test of anything. The pictures go to build/look/.
import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/backup_monitor.dart';
import 'package:keptbox/camera_backup.dart';
import 'package:keptbox/connection.dart';
import 'package:keptbox/i18n.dart';
import 'package:keptbox/screens/account.dart';
import 'package:keptbox/screens/files.dart';
import 'package:keptbox/screens/home.dart';
import 'package:keptbox/screens/login.dart';
import 'package:keptbox/screens/photos.dart';
import 'package:keptbox/screens/server_page.dart';
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart';
import 'package:shared_preferences/shared_preferences.dart';

final home = Platform.environment['HOME']!;

Future<void> font(String family, List<String> paths) async {
  final loader = FontLoader(family);
  for (final p in paths) {
    loader.addFont(File(p).readAsBytes().then((b) => ByteData.sublistView(b)));
  }
  await loader.load();
}

Map<String, dynamic> file(String id, String name, String mime, int size, {bool dir = false, int ago = 0}) =>
    {'id': id, 'name': name, 'kind': dir ? 'dir' : 'file', 'size': size, 'mime': mime, 'rev': 1, 'mtime': DateTime.now().subtract(Duration(hours: ago)).millisecondsSinceEpoch};

final photos = [for (var i = 0; i < 18; i++) file('p$i', 'IMG_20${1000 + i}.jpg', 'image/jpeg', 2400000 + i * 7000, ago: i * 5)];
final docs = [file('d1', 'Kira sözleşmesi.pdf', 'application/pdf', 812000, ago: 3), file('d2', 'Yol notları.txt', 'text/plain', 4200, ago: 9), file('d3', 'Morning walk.mp3', 'audio/mpeg', 6100000, ago: 20)];
final folders = [file('f1', 'Belgeler', '', 0, dir: true), file('f2', 'Camera', '', 0, dir: true), file('f3', 'Müzik', '', 0, dir: true), file('f4', 'Signal yedek', '', 0, dir: true)];

final client = MockClient((r) async {
  final path = r.url.path;
  if (path.endsWith('/files')) return http.Response.bytes(utf8.encode(jsonEncode({'items': r.url.queryParameters['type'] == 'images' ? photos : r.url.queryParameters['type'] == 'videos' ? [] : [...docs, ...photos]})), 200);
  if (path.endsWith('/me/storage')) {
    return http.Response(jsonEncode({'categories': [
      {'category': 'images', 'files': 1284, 'bytes': 41 << 30},
      {'category': 'videos', 'files': 96, 'bytes': 58 << 30},
      {'category': 'audio', 'files': 412, 'bytes': 3 << 30},
      {'category': 'documents', 'files': 233, 'bytes': 900 << 20},
    ], 'trash_bytes': 0}), 200);
  }
  if (path.contains('/children')) return http.Response.bytes(utf8.encode(jsonEncode({'items': [...folders, ...docs, ...photos.take(3)]})), 200);
  return http.Response('{}', 200);
});

void main() {
  late App app;
  late List<ImageProvider> pictures;

  setUpAll(() async {
    lockFile = () async => File('${Directory.systemTemp.path}/keptbox-look/backup.lock'); // none: no backup goes on
    final fonts = 'assets/fonts';
    await font('Instrument Sans', [for (final w in ['Regular', 'Medium', 'SemiBold', 'Bold']) '$fonts/InstrumentSans-$w.ttf']);
    final lucide = Directory('$home/.pub-cache/hosted/pub.dev').listSync().whereType<Directory>().firstWhere((d) => d.path.contains('lucide_icons_flutter'));
    final ttf = lucide.listSync(recursive: true).whereType<File>().firstWhere((f) => f.path.endsWith('assets/lucide.ttf'));
    await font('packages/lucide_icons_flutter/Lucide', [ttf.path]);
    await font('Lucide', [ttf.path]);
  });

  setUp(() async {
    SharedPreferences.setMockInitialValues({'camera-enabled': true});
    final api = Api('https://box.tail0000.ts.net', token: 't', client: client);
    app = App(api: api, me: Me('robin', 'root', 103 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
    final dir = Directory('$home/.cache/keptbox-emu/shots');
    final files = dir.existsSync() ? dir.listSync().whereType<File>().where((f) => f.path.endsWith('.jpg')).toList() : <File>[];
    pictures = [for (final f in files) MemoryImage(f.readAsBytesSync())];
    thumbnailOf = (api, node, size) => pictures.isEmpty ? MemoryImage(File('$home/.cache/keptbox-emu/demo/Photos/IMG_202601.png').readAsBytesSync()) : pictures[node.id.hashCode % pictures.length];
  });

  Future<void> shot(WidgetTester tester, String name, Widget screen, {Brightness brightness = Brightness.dark}) async {
    tester.view.physicalSize = const Size(393 * 2, 852 * 2);
    tester.view.devicePixelRatio = 2;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(MaterialApp(
      debugShowCheckedModeBanner: false,
      theme: themeOf(brightness == Brightness.dark ? KB.dark : KB.light, brightness),
      home: MediaQuery(data: const MediaQueryData(size: Size(393, 852), devicePixelRatio: 2, padding: EdgeInsets.only(top: 34, bottom: 20)), child: screen),
    ));
    for (var round = 0; round < 3; round++) {
      await tester.runAsync(() async {
        await Future<void>.delayed(const Duration(milliseconds: 150));
        for (final e in find.byType(Image).evaluate()) {
          await precacheImage((e.widget as Image).image, e);
        }
        await Future<void>.delayed(const Duration(milliseconds: 150));
      });
      await tester.pump(const Duration(milliseconds: 400));
    }
    await expectLater(find.byType(MaterialApp), matchesGoldenFile('../build/look/$name.png'));
    await tester.pumpWidget(const SizedBox());
    await tester.pump(const Duration(seconds: 1));
  }

  for (final (label, b) in [('dark', Brightness.dark), ('light', Brightness.light)]) {
    testWidgets('home $label', (tester) async {
      BackupMonitor.instance
        ..enabled = true
        ..live = null
        ..last = (DateTime.now().subtract(const Duration(minutes: 3)), BackupResult());
      await shot(tester, 'home-$label', Shell(app: app), brightness: b);
    });
  }

  testWidgets('home sending', (tester) async {
    BackupMonitor.instance
      ..enabled = true
      ..holdForLook = true
      ..live = LiveBackup(total: 340, done: 112, sent: 112, name: 'IMG_20261106_1432.jpg', speed: 4200000, at: DateTime.now().millisecondsSinceEpoch);
    await shot(tester, 'home-sending', Scaffold(body: HomeScreen(app: app, openTab: (_) {})));
    BackupMonitor.instance
      ..holdForLook = false
      ..live = null;
  });

  testWidgets('files', (tester) async => shot(tester, 'files', FilesScreen(api: app.api, folderId: 'root', title: 'My files', app: app)));
  testWidgets('files grid', (tester) async {
    SharedPreferences.setMockInitialValues({'files-grid': true});
    await shot(tester, 'files-grid', FilesScreen(api: app.api, folderId: 'root', title: 'My files', app: app));
  });
  testWidgets('photos', (tester) async => shot(tester, 'photos', PhotosScreen(app: app)));
  testWidgets('account', (tester) async => shot(tester, 'account', AccountScreen(app: app)));
  // For whoever runs the server, in Turkish: what it is doing, and the settings in their groups.
  testWidgets('administration', (tester) async {
    addTearDown(() => I18n.use({}));
    await tester.runAsync(() => I18n.load('tr'));
    final api = Api('https://box.tail0000.ts.net', token: 't', client: MockClient((r) async => http.Response(jsonEncode(
        r.url.path.endsWith('/admin/faces') ? {'available': true, 'model': 'light', 'recommended': 'arcface', 'scanned': 13210, 'photos': 13210} : {'available': true, 'on': true, 'read': 4120, 'photos': 13210}), 200)));
    final mine = App(api: api, me: Me('robin', 'root', 103 << 30, null, true), connection: Connection(api, remote: api.base), signOut: () async {});
    await shot(tester, 'administration', ServerPage(app: mine));
    await shot(tester, 'settings', AccountScreen(app: mine));
  });
  testWidgets('login', (tester) async => shot(tester, 'login', LoginScreen(onSignedIn: (_, _) {}), brightness: Brightness.light));
}
