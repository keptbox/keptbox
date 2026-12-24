import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/camera_backup.dart';
import 'package:keptbox/connection.dart';
import 'package:keptbox/folder_backup.dart';
import 'package:keptbox/screens/folder_picker.dart';
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/shared_place.dart';

import 'package:keptbox_folders/keptbox_folders.dart' show FolderEntry;

import 'fake_phone.dart';
import 'folder_backup_test.dart' show FakeFolders;

// Backing up straight into a folder someone shares with me (ADR 0080): "fam" is theirs, "root" mine.

const anyNetwork = MediaRules(photosOnData: true, videosOnData: true);

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  late Directory dir;
  late Map<String, List<Map<String, dynamic>>> tree; // a folder's id: what is in it
  late Map<String, String> bytes; // a file's id: its content, which is its sum here
  late Set<String> mine; // contents in my own files, by their sum
  late List<String> done, trashed, locked;
  late Map<String, (String, String, String)> open; // an upload: where to, its name, what to do with one of that name
  var gone = false, made = 0;

  setUp(() async {
    dir = await Directory.systemTemp.createTemp('kb');
    tree = {'root': [], 'fam': []};
    bytes = {};
    mine = {};
    (done, trashed, locked, open) = ([], [], [], {});
    (gone, made) = (false, 0);
  });
  tearDown(() => dir.delete(recursive: true));

  MediaItem item(String id, {String? name, String? body}) {
    final f = File('${dir.path}/$id')..writeAsStringSync(body ?? 'photo $id');
    return MediaItem(id, name ?? '$id.jpg', () async => f);
  }

  Map<String, dynamic> node(String id, String name, String kind, [int size = 0]) => {'id': id, 'name': name, 'kind': kind, 'size': size, 'rev': 1, 'mtime': 0};
  void there(String folder, String id, String name, String body) {
    tree[folder]!.add(node(id, name, 'file', body.length));
    bytes[id] = body;
  }

  http.Response no() => http.Response(jsonEncode({'error': {'code': 'not_found', 'message': 'not found'}}), 404);
  http.Response ok(Object j, [int status = 200]) => http.Response(jsonEncode(j), status);

  Api api() => Api('https://k', token: 't', client: MockClient((r) async {
        final path = r.url.path.split('/api/v1').last, parts = path.split('/').skip(1).toList();
        if (path == '/files/sizes') return ok({'sizes': [for (final s in jsonDecode(r.body)['sizes'] as List) if (mine.any((m) => m.length == s)) s]});
        if (path == '/files/verify') return ok({'items': [for (final i in jsonDecode(r.body)['items'] as List) if (mine.contains(i['sha256'])) {...i as Map, 'id': 'my-copy'}]});
        if (path == '/shared-with-me') {
          return ok({
            'items': [],
            'folders': [
              {'node': node('fam', 'Family', 'dir'), 'shared_by': 'Ada', 'can_add': true, 'can_change': false, 'can_delete': false},
              {'node': node('look', 'Only looking', 'dir'), 'shared_by': 'Ada', 'can_add': false, 'can_change': false, 'can_delete': false},
            ],
          });
        }
        if (path.startsWith('/search')) return ok({'items': [], 'named': []});
        if (parts.first == 'locked') {
          locked.add(r.body);
          return ok({'items': []});
        }
        if (parts.first == 'nodes') {
          final id = parts[1];
          if (gone && id == 'fam') return no();
          if (parts.length == 2 && r.method == 'DELETE') {
            trashed.add(id);
            return http.Response('', 204);
          }
          if (parts.length == 2) return tree.containsKey(id) ? ok(node(id, 'Family', 'dir')) : ok(node(id, 'x', 'file'));
          if (parts[2] == 'sha256') return ok({'sha256': bytes[id], 'rev': 1});
          if (parts[2] == 'children' && r.method == 'GET') return ok({'items': tree[id]});
          if (parts[2] == 'children') {
            final name = jsonDecode(r.body)['name'] as String, had = tree[id]!.where((n) => n['name'] == name).firstOrNull;
            if (had != null) return ok(had, 201);
            final n = node('d${++made}', name, 'dir');
            tree[id]!.add(n);
            tree['d$made'] = [];
            return ok(n, 201);
          }
        }
        if (r.method == 'POST') {
          final m = {for (final kv in r.headers['Upload-Metadata']!.split(',')) kv.split(' ').first: utf8.decode(base64.decode(kv.split(' ').last))};
          final to = m['parent_id']!;
          if (gone && to == 'fam') return no();
          final at = '/api/v1/uploads/${open.length}';
          open[at] = (to, m['filename']!, m['on_conflict'] ?? '');
          return http.Response('', 201, headers: {'location': at, 'upload-offset': '0'});
        }
        if (r.method == 'PATCH') {
          final (to, name, _) = open[r.url.path]!;
          done.add('$to/$name');
          there(to, 'n${done.length}', name, utf8.decode(r.bodyBytes));
          return http.Response('', 204, headers: {'kept-node-id': 'n${done.length}', 'upload-offset': '${r.bodyBytes.length}'});
        }
        return no();
      }))..wait = (_) async {};

  Future<String> text(File f) => f.readAsString();
  final family = sharedPlace('fam', 'Family');

  group('the folder chooser', () {
    late Future<(String, String)?> picked;
    Future<void> show(WidgetTester tester, {bool Function(Rights)? shared}) async {
      final a = api();
      final app = App(api: a, me: Me('robin', 'root'), connection: Connection(a, remote: a.base), signOut: () async {});
      late BuildContext at;
      await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Builder(builder: (c) {
        at = c;
        return const SizedBox();
      })));
      picked = pickFolderAt(at, app, title: 'Back up into…', action: 'Back up here', shared: shared);
      await tester.pumpAndSettle();
    }

    final place = find.byKey(const ValueKey('place-shared'));

    testWidgets('has the folders others share, whose they are, and answers with one of them', (tester) async {
      tree['fam'] = [node('y26', '2026', 'dir')];
      tree['y26'] = [];
      await show(tester, shared: (r) => r.add);
      await tester.tap(place);
      await tester.pumpAndSettle();
      expect(find.text('From Ada'), findsOneWidget);
      expect(find.text('Only looking'), findsNothing, reason: 'nothing may be put there');
      expect(find.text('Back up here'), findsNothing, reason: 'not into the list of them');
      await tester.tap(find.text('Family'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('2026'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Back up here'));
      await tester.pumpAndSettle();
      expect(await picked, ('y26', sharedPlace('y26', 'Family/2026')));
    });

    testWidgets('without them where they cannot be a place, or no right is enough', (tester) async {
      await show(tester);
      expect(place, findsNothing);
      await tester.pumpWidget(const SizedBox());
      await show(tester, shared: (r) => r.add && r.change);
      expect(place, findsNothing);
      await tester.tap(find.text('Back up here'));
      await tester.pumpAndSettle();
      expect(await picked, ('root', ''));
    });
  });

  test('a place among the shared ones says its folder, what is below it, and how it reads', () {
    final p = SharedPlace.of(sharedPlace('fam', 'Family / 2026', below: 'WhatsApp'))!;
    expect((p.id, p.label, p.below.join('/')), ('fam', 'Family › 2026', 'WhatsApp'));
    expect(placeText(sharedPlace('fam', 'Family / 2026', below: 'WhatsApp')), 'Shared with me › Family › 2026 › WhatsApp');
    expect(SharedPlace.of('Phone/shared:x'), isNull);
    expect(SharedPlace.of('shared: things/2026'), isNull, reason: "a folder of one's own may be called anything");
    expect((ownPlace(sharedPlace('fam', 'Family')), ownPlace(null), ownPlace('Phone')), (null, null, 'Phone'), reason: 'what is locked never goes where others are');
    expect(placeText('Phone/Signal'), 'My files › Phone › Signal');
  });

  test('photos go into the shared folder itself, and nothing is made in my own files', () async {
    final phone = FakePhone([item('a'), item('b')])..destinations = {'camera': family};
    final res = await runCameraBackup(api(), phone, 'root', rules: anyNetwork, sum: text);
    expect((res.sent, res.failed, res.left), (2, 0, 0));
    expect(done, ['fam/a.jpg', 'fam/b.jpg']);
    expect(tree['root'], isEmpty);
    expect(phone.marked, {'a', 'b'});
  });

  test('one I have among my own files goes there all the same: they are to see it', () async {
    mine = {'photo a'};
    final phone = FakePhone([item('a')])
      ..destinations = {'camera': family}
      ..lengths = {'a': 7};
    final res = await runCameraBackup(api(), phone, 'root', rules: anyNetwork, sum: text);
    expect((res.sent, res.already), (1, 0));
    expect(done, ['fam/a.jpg']);
  });

  test('the same photo twice on the phone, once for me and once for them, goes to both', () async {
    final phone = FakePhone([item('a', body: 'same')])
      ..shelves['family'] = [item('b', name: 'b.jpg', body: 'same')]
      ..destinations = {'family': family};
    await runCameraBackup(api(), phone, 'root', rules: anyNetwork, width: 2, sum: text);
    expect(done.toSet(), {'d1/a.jpg', 'fam/b.jpg'});
  });

  test('what is in the shared folder already is not sent again; another photo of its name is', () async {
    there('fam', 'x1', 'a.jpg', 'photo a');
    there('fam', 'x2', 'b.jpg', 'PHOTO b'); // as long, and another photo
    final seen = <String>[];
    final phone = FakePhone([item('a'), item('b')])..destinations = {'camera': family};
    final res = await runCameraBackup(api(), phone, 'root', rules: anyNetwork, sum: text, onThere: (_, id, node) => seen.add('$id=$node'));
    expect((res.sent, res.already), (1, 1));
    expect(done, ['fam/b.jpg']);
    expect(seen, ['a=x1']);
  });

  test('no longer shared: that album waits and says so, nothing of it goes elsewhere, and the others go', () async {
    gone = true;
    final phone = FakePhone([item('a')])
      ..shelves['family'] = [item('b')]
      ..destinations = {'family': family};
    phone.marked = {'z'};
    tree['root'] = [node('cam', 'Camera', 'dir')];
    tree['cam'] = [];
    final res = await runCameraBackup(api(), phone, 'root', rules: anyNetwork, sum: text);
    expect(res.ended, {'Family'});
    expect(done, ['cam/a.jpg']);
    expect(phone.marked, {'z', 'a'});
    expect(res.stopped, isNull, reason: 'the monitor says it, the run itself is not cut');
  });

  test('put into the locked folder while it went: it does not stay where others see it', () async {
    final phone = FakePhone([item('a')])..destinations = {'camera': family};
    final server = api();
    final res = await runCameraBackup(server, phone, 'root', rules: anyNetwork, sum: text, onProgress: (n) {
      if (n.files.isNotEmpty && n.files.values.first.sent > 0) phone.hiddenSince = {'a'};
    });
    expect(done, ['fam/a.jpg']);
    expect(trashed, ['n1']);
    expect(locked, isEmpty, reason: 'what is theirs cannot be locked');
    expect(res.sent, 0);
    expect(phone.marked, isEmpty);
  });

  test('a folder goes into one of its own name there, not over what others put', () async {
    there('fam', 'x1', 'a.txt', 'theirs');
    final folder = WatchedFolder('u', 'Papers', dest: sharedPlace('fam', 'Family', below: 'Papers'), wifiOnly: false);
    final phone = FakeFolders(dir, {'u': [FolderEntry('a', 'a.txt', 6, 1), FolderEntry('b', 'in/b.txt', 3, 1)]});
    var res = await runFolderBackup(api(), phone, 'root', [folder]);
    expect((res.sent, res.failed), (2, 0));
    expect(done.toSet(), {'d1/a.txt', 'd2/b.txt'});
    expect([for (final n in tree['fam']!) n['name']], ['a.txt', 'Papers']);
    expect(tree['root'], isEmpty);
    done.clear();
    res = await runFolderBackup(api(), phone, 'root', [folder]);
    expect(done, isEmpty, reason: 'once');
  });

  test('a folder whose shared one is gone: nothing goes, and it says why', () async {
    final folder = WatchedFolder('u', 'Papers', dest: sharedPlace('fam', 'Family', below: 'Papers'), wifiOnly: false);
    final phone = FakeFolders(dir, {'u': [FolderEntry('a', 'a.txt', 6, 1)]})..remembered = {'u|old.txt': 'x'};
    gone = true;
    final res = await runFolderBackup(api(), phone, 'root', [folder]);
    expect(done, isEmpty);
    expect(tree['root'], isEmpty);
    expect(phone.remembered, {'u|old.txt': 'x'}, reason: 'shared again, it goes on from there');
    expect(res.ended, {'Family'});
    expect((res.endedIn.join(), res.failed), ('u', 0), reason: 'not tried file by file');
  });
}
