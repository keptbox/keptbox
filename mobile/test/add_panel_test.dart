import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:image_picker_platform_interface/image_picker_platform_interface.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/by_hand.dart';
import 'package:keptbox/connection.dart';
import 'package:keptbox/long_lists.dart';
import 'package:keptbox/put_where.dart';
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart';
import 'package:shared_preferences/shared_preferences.dart';

// Where what the + menu adds goes (ADR 0080; the owner, 2026-12-23): a picture straight into the folder shared at home.

class _Camera extends ImagePickerPlatform {
  _Camera(this.shot);
  final File shot;
  @override
  Future<XFile?> getImageFromSource({required ImageSource source, ImagePickerOptions options = const ImagePickerOptions()}) async => source == ImageSource.camera ? XFile(shot.path) : null;
}

void main() {
  test('a photo just taken is called by its time, not by what the phone hands over', () {
    final at = DateTime(2026, 12, 3, 9, 5, 7);
    expect(shotName('/data/user/0/app/cache/ddda37f8-4a24.jpg', video: false, at: at), 'IMG_20261203_090507.jpg');
    expect(shotName('/cache/REC123.webm', video: true, at: at), 'VID_20261203_090507.webm');
    expect(shotName('/a.b/plain', video: true, at: at), 'VID_20261203_090507.mp4');
    expect(shotName('/a.b/plain', video: false, at: at), 'IMG_20261203_090507.jpg');
  });

  TestWidgetsFlutterBinding.ensureInitialized();
  late Directory dir;
  late List<String> sent;
  var down = false;
  final placeBefore = listsPlace, pickerBefore = ImagePickerPlatform.instance;

  setUp(() {
    SharedPreferences.setMockInitialValues({});
    dir = Directory.systemTemp.createTempSync('add');
    listsPlace = () async => dir;
    ByHand.instance = ByHand();
    ImagePickerPlatform.instance = _Camera(File('${dir.path}/shot.jpg')..writeAsStringSync('picture'));
    sent = [];
    down = false;
  });
  tearDown(() {
    listsPlace = placeBefore;
    ImagePickerPlatform.instance = pickerBefore;
    dir.deleteSync(recursive: true);
  });

  final server = MockClient((r) async {
    final path = r.url.path.split('/api/v1').last;
    http.Response ok(Object j, [int status = 200]) => http.Response(jsonEncode(j), status);
    if (path == '/shared-with-me' && !down) {
      Map<String, dynamic> of(String id, String name, bool add) => {'node': {'id': id, 'name': name, 'kind': 'dir'}, 'shared_by': 'Ada', 'can_add': add, 'can_change': add};
      return ok({'items': [], 'folders': [of('fam', 'Family', true), of('look', 'Only looking', false)]});
    }
    if (path == '/albums' && !down) {
      Map<String, dynamic> of(String id, String name, {bool mine = false, bool add = true, int members = 1}) => {'id': id, 'name': name, 'owner': {'id': 'o', 'display_name': 'Ada'}, 'mine': mine, 'can_add': add, 'members': members, 'count': 1};
      return ok({'items': [of('sea', 'Seaside'), of('seen', 'Not mine to add', add: false), of('alone', 'Nobody else', mine: true, members: 0)]});
    }
    if (path.startsWith('/albums/')) {
      sent.add('$path ${r.body}');
      return ok({'added': 1, 'skipped': 0});
    }
    if (path == '/nodes/root/children' && r.method == 'POST') return ok({'id': 'cam', 'name': 'Camera', 'kind': 'dir'}, 201);
    if (r.method == 'POST' && path == '/uploads') {
      final m = {for (final kv in r.headers['Upload-Metadata']!.split(',')) kv.split(' ').first: utf8.decode(base64.decode(kv.split(' ').last))};
      sent.add('${m['parent_id']}/${m['filename']!.replaceFirst(RegExp(r'^IMG_\d{8}_\d{6}'), 'shot')}'); // named by its time
      return http.Response('', 201, headers: {'location': '/api/v1/uploads/1', 'upload-offset': '0'});
    }
    if (r.method == 'PATCH') return http.Response('', 204, headers: {'kept-node-id': 'new', 'upload-offset': '${r.bodyBytes.length}'});
    return http.Response(jsonEncode({'error': {'code': 'x', 'message': 'no'}}), 500);
  });

  Future<void> open(WidgetTester tester, {String target = 'root', bool here = false}) async {
    final api = Api('https://k', token: 't', client: server);
    final app = App(api: api, me: Me('robin', 'root'), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(MaterialApp(
      theme: themeOf(KB.dark, Brightness.dark),
      home: Scaffold(body: Builder(builder: (page) => TextButton(onPressed: () => showPanel(page, (_) => AddPanel(app: app, target: target, here: here, outside: page, text: (_) async {})), child: const Text('plus')))),
    ));
    await tester.tap(find.text('plus'));
    await tester.pumpAndSettle();
  }

  Future<void> shoot(WidgetTester tester) async {
    await tester.runAsync(() async {
      await tester.tap(find.text('Camera'));
      for (var i = 0; i < 40; i++) {
        await tester.pump(const Duration(milliseconds: 50));
        await Future<void>.delayed(const Duration(milliseconds: 10));
      }
    });
    await tester.pump(const Duration(seconds: 10));
    await tester.pumpAndSettle();
  }

  Finder to(String id) => find.byKey(ValueKey('to-$id'));
  bool on(WidgetTester tester, String id) => tester.widget<ChoiceChip>(find.descendant(of: to(id), matching: find.byType(ChoiceChip), matchRoot: true)).selected;

  testWidgets('offers the shared places where I may add, and the page itself is chosen', (tester) async {
    await open(tester);
    expect(on(tester, 'here'), true);
    for (final id in ['fam', 'sea']) {
      expect(to(id), findsOneWidget);
    }
    for (final id in ['look', 'seen', 'alone']) {
      expect(to(id), findsNothing, reason: id);
    }
    await shoot(tester);
    expect(sent, ['cam/shot.jpg'], reason: 'as before: the Camera folder');
  });

  testWidgets('a picture straight into the shared folder; next time it is offered first, and still not chosen by itself', (tester) async {
    await open(tester);
    await tester.tap(to('fam'));
    await tester.pumpAndSettle();
    await shoot(tester);
    expect(sent, ['fam/shot.jpg']);
    await tester.pumpWidget(const SizedBox());
    down = true;
    await open(tester);
    expect(to('fam'), findsOneWidget, reason: 'the one used last, before the server answers');
    expect(on(tester, 'here'), true, reason: 'nothing lands with others unasked');
  });

  testWidgets('a picture into an album goes among my own, then into it; an album takes no folders or documents', (tester) async {
    await open(tester);
    await tester.tap(to('sea'));
    await tester.pumpAndSettle();
    for (final not in ['Files', 'New folder', 'New text document']) {
      expect(find.text(not), findsNothing);
    }
    await shoot(tester);
    expect(sent, ['cam/shot.jpg', '/albums/sea/items {"items":["new"]}']);
  });

  testWidgets('from a folder on screen it goes there', (tester) async {
    await open(tester, target: 'trip', here: true);
    expect(find.text('This folder'), findsOneWidget);
    await shoot(tester);
    expect(sent, ['trip/shot.jpg']);
  });

  test('what is offered: an album shared no longer is left out, and a new name is taken over', () {
    const recent = [PutWhere('sea', 'Seaside', album: true, shared: true), PutWhere('fam', 'Family', shared: true), PutWhere('mine', 'Papers')];
    const others = [PutWhere('fam', 'Our family', shared: true), PutWhere('hill', 'Hills', album: true, shared: true)];
    expect([for (final w in PutWhere.offered(recent, others)) w.name], ['Our family', 'Papers', 'Hills']);
    expect([for (final w in PutWhere.offered(recent, null)) w.name], ['Seaside', 'Family', 'Papers']);
  });
}
