import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/offline.dart';
import 'package:keptbox/transfers.dart';
import 'package:keptbox/screens/files.dart';
import 'package:keptbox/screens/sections.dart';
import 'package:keptbox/screens/share_targets.dart';
import 'package:keptbox/share_in.dart' show askSameNames, platform;
import 'package:keptbox/screens/viewer.dart' show LocalViewer;
import 'package:keptbox/ui/theme.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:shared_preferences/shared_preferences.dart';

Widget _app(Widget home) => MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: home);

void main() {
  final calls = <MethodCall>[];
  late Directory tmp;
  String? readable; // where Android lets the app read a saved file; null: it is gone
  Object? went; // what the phone says of a delete
  Completer<void>? deleting; // a delete that takes its time, as a big file's does
  final api = Api('https://k', token: 't', client: MockClient((r) async {
    if (r.url.path.endsWith('/nodes/f1/content') || r.url.path.contains('/content')) return http.Response('hello', 200);
    return http.Response('[]', 404);
  }));

  setUp(() async {
    calls.clear();
    readable = null;
    deleting = null;
    went = 'gone';
    tmp = await Directory.systemTemp.createTemp('kb');
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(platform, (call) async {
      calls.add(call);
      if (call.method == 'shareTargets') return [{'label': 'Mail', 'target': 'mail/Send'}];
      if (call.method == 'deleteSaved' && deleting != null) await deleting!.future;
      if (call.method == 'deleteSaved') return went;
      return call.method == 'savedFile' ? readable : null;
    });
    await Offline.instance.load(tmp);
  });
  tearDown(() => tmp.delete(recursive: true));

  Future<void> show(WidgetTester tester, List<SavedFile> saved, {Map<String, Object> prefs = const {}}) async {
    SortOrder.instance = SortOrder(); // as when the app starts: not the order another test chose
    tester.view.physicalSize = const Size(420, 900);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    SharedPreferences.setMockInitialValues({...prefs, 'saved-files': [for (final f in saved) '{"n":"${f.name}","s":${f.size},"m":"${f.mime}","a":"${f.at}","w":${f.when}}']});
    await tester.pumpWidget(_app(const SavedScreen()));
    await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 30)));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 200));
  }

  SavedFile file(String name, int size, int when) => SavedFile(name, size, 'text/plain', 'content://x/$name', when);

  testWidgets('sorts by date, then by what is asked', (tester) async {
    await show(tester, [file('b.txt', 1, 100), file('a.txt', 2, 200)]);
    expect(tester.getTopLeft(find.text('a.txt')).dy, lessThan(tester.getTopLeft(find.text('b.txt')).dy));
    await tester.tap(find.byTooltip('Sort by'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Name'));
    await tester.pumpAndSettle();
    await tester.tapAt(const Offset(200, 50));
    await tester.pumpAndSettle();
    expect(tester.getTopLeft(find.text('a.txt')).dy, lessThan(tester.getTopLeft(find.text('b.txt')).dy));
    await tester.tap(find.byTooltip('Sort by'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Size'));
    await tester.pumpAndSettle();
    await tester.tapAt(const Offset(200, 50));
    await tester.pumpAndSettle();
    expect(tester.getTopLeft(find.text('a.txt')).dy, lessThan(tester.getTopLeft(find.text('b.txt')).dy), reason: 'largest first');
  });

  testWidgets('has the three views, with pictures in a grid', (tester) async {
    await show(tester, [file('b.txt', 1, 100)]);
    await tester.tap(find.byTooltip('View'));
    await tester.pumpAndSettle();
    expect(find.text('Large list'), findsOneWidget);
    await tester.tap(find.text('Grid'));
    await tester.pumpAndSettle();
    expect(find.byType(GridView), findsOneWidget);
    expect(find.text('b.txt'), findsOneWidget);
  });

  testWidgets('a long press chooses, moving the finger chooses all between, and a tap takes one back', (tester) async {
    await show(tester, [file('a.txt', 1, 300), file('b.txt', 1, 200), file('c.txt', 1, 100)]);
    final gesture = await tester.startGesture(tester.getCenter(find.text('a.txt')));
    await tester.pump(const Duration(milliseconds: 600));
    expect(find.text('1 selected'), findsOneWidget);
    await gesture.moveTo(tester.getCenter(find.text('c.txt')));
    await tester.pump();
    expect(find.text('3 selected'), findsOneWidget);
    await gesture.up();
    await tester.pump(const Duration(milliseconds: 400));
    await tester.tap(find.text('b.txt'));
    await tester.pump(const Duration(milliseconds: 400));
    expect(find.text('2 selected'), findsOneWidget);
  });

  testWidgets('choosing all, then sharing them hands them to Android', (tester) async {
    await show(tester, [file('a.txt', 1, 300), file('b.txt', 1, 200)]);
    final gesture = await tester.startGesture(tester.getCenter(find.text('a.txt')));
    await tester.pump(const Duration(milliseconds: 600));
    await gesture.up();
    await tester.pump(const Duration(milliseconds: 400));
    await tester.tap(find.byTooltip('Select all'));
    await tester.pump();
    expect(find.text('2 selected'), findsOneWidget);
    await tester.tap(find.byTooltip('Share'));
    await tester.pumpAndSettle();
    expect(tester.getTopLeft(find.text('Link')).dx, lessThan(tester.getTopLeft(find.text('Mail')).dx));
    expect(calls.where((c) => c.method == 'shareFiles'), isEmpty);
    await tester.tap(find.text('Mail'));
    await tester.pumpAndSettle();
    final share = calls.singleWhere((c) => c.method == 'shareFiles');
    expect(share.arguments['target'], 'mail/Send');
    expect(share.arguments['items'], unorderedEquals(['content://x/a.txt', 'content://x/b.txt']));
  });

  testWidgets('a long picker scrolls in four columns and dismissing progress stops the handoff', (tester) async {
    final finish = Completer<void>();
    var dismissedWhilePreparing = false;
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(platform, (call) async {
      calls.add(call);
      if (call.method == 'shareTargets') return [for (var i = 0; i < 32; i++) {'label': 'App $i', 'target': 'pkg$i/Send'}];
      return null;
    });
    await tester.pumpWidget(_app(Scaffold(body: Builder(builder: (c) => TextButton(
      onPressed: () => shareTargets(c, [Node('a', 'a.txt', false, 1, 'text/plain', 1, 0)], link: null,
        prepare: (send, progress, dismissed) async {
          dismissed.then((_) => dismissedWhilePreparing = true);
          progress(.5);
          await finish.future;
          progress(1);
          await send(['content://x/a.txt']);
        }),
      child: const Text('start'),
    )))));
    await tester.tap(find.text('start'));
    await tester.pumpAndSettle();
    expect(tester.getCenter(find.text('Link')).dy, tester.getCenter(find.text('App 2')).dy);
    expect(tester.getCenter(find.text('Link')).dx, tester.getCenter(find.text('App 3')).dx);
    await tester.dragFrom(tester.getCenter(find.text('App 7')), const Offset(0, -700));
    await tester.pumpAndSettle();
    await tester.tap(find.text('App 31'));
    await tester.pumpAndSettle();
    expect(tester.widget<LinearProgressIndicator>(find.byType(LinearProgressIndicator)).value, .5);
    await tester.tapAt(const Offset(20, 20));
    await tester.pumpAndSettle();
    expect(dismissedWhilePreparing, isTrue);
    finish.complete();
    await tester.pumpAndSettle();
    expect(calls.where((c) => c.method == 'shareFiles'), isEmpty);
  });

  testWidgets('More uses the chooser with the original phone URI and type', (tester) async {
    await show(tester, [file('a.txt', 1, 300)]);
    await tester.longPress(find.text('a.txt'));
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('Share'));
    await tester.pumpAndSettle();
    expect(tester.getTopLeft(find.text('More')).dx, greaterThan(tester.getTopLeft(find.text('Mail')).dx));
    await tester.tap(find.text('More'));
    await tester.pumpAndSettle();
    final share = calls.singleWhere((c) => c.method == 'shareFiles');
    expect(share.arguments['items'], ['content://x/a.txt']);
    expect(share.arguments['types'], ['text/plain']);
    expect(share.arguments.containsKey('target'), isFalse);
  });

  testWidgets('Save as from On this phone keeps a receipt after dropping the offline copy', (tester) async {
    final node = Node('kept', 'kept.jpg', false, 2, 'image/jpeg', 1, 0);
    final offline = Offline.instance;
    offline.roots.add(OfflineRoot(node.id, node.name, false));
    offline.files[node.id] = OfflineFile(node.id, node.name, node.rev, node.size, node.mime, node.name, {node.id});
    File('${tmp.path}/${node.name}').writeAsStringSync('ok');
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(platform, (call) async {
      calls.add(call);
      return call.method == 'pickSaveTarget' || call.method == 'saveAs' ? 'content://picked/copy' : null;
    });
    await show(tester, []);
    await tester.tap(find.byTooltip('More actions'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Save as…'));
    await tester.pumpAndSettle();
    await tester.runAsync(() => offline.drop(node.id));
    expect(offline.fileOf(node), isNull);
    expect(offline.hasCopy(node), isTrue);
    await SavedFiles.forgetAll();
  });

  testWidgets('Link is disabled for kept files from shared folders, including old entries', (tester) async {
    final checked = <String>[];
    final server = Api('https://k', client: MockClient((r) async {
      checked.add(r.url.path);
      expect(r.url.path, '/api/v1/nodes/old/path');
      return http.Response('{"items":[{"id":"team","name":"Team","parent_id":"their-root","kind":"dir"}]}', 200);
    }));
    for (final id in ['known', 'old']) {
      Offline.instance.roots.add(OfflineRoot(id, '$id.txt', false));
      final stored = OfflineFile(id, '$id.txt', 1, 2, 'text/plain', '$id.txt', {id}, ofOthers: id == 'known', sharedBy: id == 'known' ? 'Alex' : null);
      Offline.instance.files[id] = OfflineFile.fromJson(stored.toJson());
      File('${tmp.path}/$id.txt').writeAsStringSync('ok');
    }
    SharedPreferences.setMockInitialValues({});
    await tester.pumpWidget(_app(SavedScreen(api: server)));
    await tester.pumpAndSettle();
    for (final id in ['known', 'old']) {
      await tester.longPress(find.text('$id.txt'));
      await tester.pumpAndSettle();
      await tester.tap(find.byTooltip('Share'));
      await tester.pumpAndSettle();
      expect(find.text('Only your server files can have a link.'), findsOneWidget);
      await tester.tap(find.text('Link'));
      await tester.pumpAndSettle();
      expect(find.text('Enable share link'), findsNothing);
      await tester.tap(find.text('Mail'));
      await tester.pumpAndSettle();
      expect(calls.lastWhere((c) => c.method == 'shareFiles').arguments['items'], ['${tmp.path}/$id.txt']);
      await tester.tap(find.text('$id.txt'));
      await tester.pumpAndSettle();
    }
    expect(checked, ['/api/v1/nodes/old/path']);
  });

  testWidgets('deleting asks first, and then it is gone from the list and from Android', (tester) async {
    await show(tester, [file('a.txt', 1, 300)]);
    final gesture = await tester.startGesture(tester.getCenter(find.text('a.txt')));
    await tester.pump(const Duration(milliseconds: 600));
    await gesture.up();
    await tester.pump(const Duration(milliseconds: 400));
    await tester.tap(find.byTooltip('Delete'));
    await tester.pumpAndSettle();
    expect(calls.where((c) => c.method == 'deleteSaved'), isEmpty);
    await tester.tap(find.text('Delete').last);
    await tester.pumpAndSettle();
    await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 30)));
    await tester.pumpAndSettle();
    expect(calls.where((c) => c.method == 'deleteSaved'), hasLength(1));
    expect(find.text('a.txt'), findsNothing);
  });

  // Up to Android 9 a saved file is known by its path alone, and another file of the person can lie there by now. The phone's
  // side leaves that one (its size and when it was saved are told), and what would not go is not said to be gone.
  for (final (answer, listed) in [('stays', true), ('other', false)]) {
    testWidgets('a file that is not deleted is not said to be: $answer', (tester) async {
      went = answer;
      await show(tester, [file('a.txt', 7, 300)]);
      await tester.longPress(find.text('a.txt'));
      await tester.pumpAndSettle();
      await tester.tap(find.byTooltip('Delete'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Delete').last);
      await tester.pumpAndSettle();
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 30)));
      await tester.pump(const Duration(milliseconds: 400));
      final said = calls.singleWhere((c) => c.method == 'deleteSaved').arguments as Map;
      expect((said['size'], said['when']), (7, 300));
      expect(find.text('a.txt'), listed ? findsOneWidget : findsNothing);
      expect(find.text('Something went wrong'), findsOneWidget);
      await tester.pump(const Duration(seconds: 20));
    });
  }

  testWidgets('a deleted file leaves the list at once, while the phone is still deleting it', (tester) async {
    deleting = Completer();
    await show(tester, [file('big.mkv', 1500000000, 300), file('small.txt', 1, 200)]);
    await tester.tap(find.byTooltip('More actions').first);
    await tester.pumpAndSettle();
    await tester.tap(find.text('Remove from this phone'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 300));
    expect(find.text('big.mkv'), findsNothing);
    expect(find.text('small.txt'), findsOneWidget);
    deleting!.complete();
    await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 30)));
    await tester.pumpAndSettle();
    expect(find.text('big.mkv'), findsNothing);
  });

  group('kept here, and the server has it no more', () {
    Future<void> put(WidgetTester tester, {required bool alone, int n = 1}) async {
      await tester.runAsync(() async {
        File('${tmp.path}/index.json').writeAsStringSync(jsonEncode({
          'roots': [for (var i = 0; i < n; i++) OfflineRoot('k$i', 'plan$i.txt', false, alone: alone && i < 2)],
          'files': [for (var i = 0; i < n; i++) OfflineFile('k$i', 'plan$i.txt', 1, 4, 'text/plain', 'k$i-plan.txt', {'k$i'})],
        }));
        for (var i = 0; i < n; i++) {
          File('${tmp.path}/k$i-plan.txt').writeAsStringSync('plan');
        }
        await Offline.instance.load(tmp);
      });
      addTearDown(() {
        Offline.instance.roots.clear();
        Offline.instance.files.clear();
      });
      await show(tester, []);
    }

    bool there(int i) => File('${tmp.path}/k$i-plan.txt').existsSync();
    Future<void> settle(WidgetTester tester) async {
      for (var i = 0; i < 6; i++) {
        await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 20)));
        await tester.pump(const Duration(milliseconds: 100));
      }
      await tester.pumpAndSettle();
    }

    testWidgets('its menu does not say it stays there, and asks before the last copy goes', (tester) async {
      await put(tester, alone: true);
      await tester.tap(find.byTooltip('More actions'));
      await tester.pumpAndSettle();
      expect(find.textContaining('stays on your server'), findsNothing);
      expect(find.text('No longer found on your server. This may be the last copy.'), findsOneWidget);
      expect(find.text('Upload to…'), findsNothing, reason: 'no server to go to');
      await tester.tap(find.text('Remove from this phone'));
      await settle(tester);
      expect(find.text('plan0.txt is no longer found on your server. This may be the last copy.'), findsOneWidget);
      await tester.tap(find.text('Cancel'));
      await settle(tester);
      expect((there(0), find.text('plan0.txt').evaluate().length), (true, 1));
      await tester.tap(find.byTooltip('More actions'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Remove from this phone'));
      await settle(tester);
      await tester.tap(find.text('Delete'));
      await settle(tester);
      expect((there(0), find.text('plan0.txt').evaluate().length), (false, 0));
    });

    testWidgets('among several chosen it is counted', (tester) async {
      await put(tester, alone: true, n: 3);
      await tester.longPress(find.text('plan0.txt'));
      await tester.pumpAndSettle();
      await tester.tap(find.byTooltip('Select all'));
      await tester.pumpAndSettle();
      await tester.tap(find.byTooltip('Delete'));
      await tester.pumpAndSettle();
      expect(find.text('2 of these are no longer found on your server. They may be the last copies.'), findsOneWidget);
      await tester.tap(find.text('Cancel'));
      await settle(tester);
      expect([for (var i = 0; i < 3; i++) there(i)], [true, true, true]);
    });

    testWidgets('one the server has goes from the menu as before', (tester) async {
      await put(tester, alone: false);
      await tester.tap(find.byTooltip('More actions'));
      await tester.pumpAndSettle();
      expect(find.textContaining('It stays on your server.'), findsOneWidget);
      await tester.tap(find.text('Remove from this phone'));
      await settle(tester);
      expect(there(0), false);
    });
  });

  testWidgets('of a file saved to Downloads nobody knows whether the server still has it, and nothing says so', (tester) async {
    await show(tester, [file('letter.txt', 2048, 300)]);
    await tester.tap(find.byTooltip('More actions'));
    await tester.pumpAndSettle();
    expect(find.textContaining('stays on your server'), findsNothing);
    expect(find.text('What is on your server stays as it is.'), findsOneWidget);
  });

  testWidgets('rows are those of My files, and where a file is kept is in its details, not on the row', (tester) async {
    await show(tester, [file('letter.txt', 2048, 300)]);
    expect(find.byType(FileTile), findsOneWidget);
    expect(find.textContaining('In Downloads'), findsNothing);
    await tester.tap(find.byTooltip('More actions'));
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('Details'));
    await tester.pumpAndSettle();
    expect(find.text('In Downloads'), findsOneWidget);
    expect(find.text('2.0 KB'), findsOneWidget);
  });

  testWidgets('back ends a selection before it leaves', (tester) async {
    await show(tester, [file('a.txt', 1, 300)]);
    final gesture = await tester.startGesture(tester.getCenter(find.text('a.txt')));
    await tester.pump(const Duration(milliseconds: 600));
    await gesture.up();
    await tester.pump(const Duration(milliseconds: 400));
    await tester.binding.handlePopRoute();
    await tester.pump();
    expect(find.text('1 selected'), findsNothing);
    expect(find.text('a.txt'), findsOneWidget);
  });

  group('the mark and the addresses', () {
    final picture = Node('p1', 'a.jpg', false, 5, 'image/jpeg', 2, 0);

    test('what is in the trash asks for its picture at its own address', () {
      final gone = Node.fromJson({'id': 'x', 'name': 'a.jpg', 'kind': 'file', 'size': 1, 'mime': 'image/jpeg', 'rev': 3, 'mtime': 0, 'trashed_at': 5});
      expect(api.thumbnailUrl(gone), contains('/trash/x/thumbnail'));
      expect(api.thumbnailUrl(picture), contains('/nodes/p1/thumbnail'));
    });

    testWidgets('sits on the corner of the picture in a row, and not beside the name', (tester) async {
      await tester.runAsync(() => Offline.instance.keep(api, Node('f1', 'a.txt', false, 5, 'text/plain', 1, 0)));
      final kept = Node('f1', 'a.txt', false, 5, 'text/plain', 1, 0);
      await tester.pumpWidget(_app(Scaffold(body: FileTile(api: api, node: kept, onTap: () {}))));
      await tester.pump();
      final mark = tester.getRect(find.byIcon(LucideIcons.smartphone));
      final name = tester.getRect(find.text('a.txt'));
      expect(mark.right, lessThan(name.left), reason: 'over the picture, on the far side from the name');
    });
  });


  testWidgets('opens in the order chosen last in My files, and keeps the one chosen here for it', (tester) async {
    await show(tester, [file('b.txt', 1, 200), file('a.txt', 2, 100)], prefs: {'files-sort': 'name', 'files-sort-down': false});
    bool byName() => tester.getTopLeft(find.text('a.txt')).dy < tester.getTopLeft(find.text('b.txt')).dy;
    expect(byName(), isTrue, reason: 'by name, though b is newer');
    await tester.tap(find.byTooltip('Sort by'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Size'));
    await tester.pumpAndSettle();
    expect((await SharedPreferences.getInstance()).getString('files-sort'), 'size');
  });

  testWidgets('search narrows the list as it is typed, and back ends it', (tester) async {
    await show(tester, [file('letter.txt', 1, 300), file('notes.txt', 1, 200)]);
    await tester.tap(find.byTooltip('Search on this phone'));
    await tester.pump();
    await tester.enterText(find.byType(TextField), 'LETT');
    await tester.pump();
    expect(find.text('letter.txt'), findsOneWidget);
    expect(find.text('notes.txt'), findsNothing);
    await tester.enterText(find.byType(TextField), 'zzz');
    await tester.pump();
    expect(find.text('Nothing found'), findsOneWidget);
    await tester.binding.handlePopRoute();
    await tester.pump();
    expect(find.byType(TextField), findsNothing);
    expect(find.text('notes.txt'), findsOneWidget);
  });

  testWidgets('a saved text opens in KeptBox, not in another app', (tester) async {
    readable = (File('${tmp.path}/letter.txt')..writeAsStringSync('inside the letter')).path;
    await show(tester, [file('letter.txt', 1, 300)]);
    await tester.tap(find.text('letter.txt'));
    await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 50)));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 400)); // the page coming in
    expect(find.byType(LocalViewer), findsOneWidget);
    // Reading the file is real disk work, which a widget test's clock does not wait for.
    for (var i = 0; i < 10 && find.textContaining('inside the letter', findRichText: true).evaluate().isEmpty; i++) {
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 30)));
      await tester.pump();
    }
    expect(find.textContaining('inside the letter', findRichText: true), findsWidgets);
    expect(calls.where((c) => c.method == 'openSaved'), isEmpty);
  });

  testWidgets('one that is gone says so and leaves the list, and no other app is asked', (tester) async {
    await show(tester, [file('letter.txt', 1, 300)]);
    await tester.tap(find.text('letter.txt'));
    await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 50)));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 300));
    expect(find.text('This file is no longer on the phone.'), findsOneWidget);
    expect(find.text('letter.txt'), findsNothing);
    expect(calls.where((c) => c.method == 'openSaved'), isEmpty);
    await tester.pump(const Duration(seconds: 8)); // the notice's own timer
  });

  testWidgets('what KeptBox cannot show goes to another app, and so does anything from the menu', (tester) async {
    readable = (File('${tmp.path}/letter.txt')..writeAsStringSync('x')).path;
    await show(tester, [SavedFile('a.zip', 1, 'application/zip', 'content://x/a.zip', 300), file('letter.txt', 1, 200)]);
    await tester.tap(find.text('a.zip'));
    await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 30)));
    await tester.pump();
    expect(calls.where((c) => c.method == 'openSaved').single.arguments['at'], 'content://x/a.zip');
    calls.clear();
    await tester.pump(const Duration(seconds: 8)); // openSaved answers nothing here: the notice's timer

    await show(tester, [file('letter.txt', 1, 200)]);
    await tester.tap(find.byTooltip('More actions'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Open with another app'));
    await tester.pumpAndSettle();
    await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 30)));
    await tester.pump();
    expect(calls.where((c) => c.method == 'openSaved').single.arguments['at'], 'content://x/letter.txt');
    expect(find.byType(LocalViewer), findsNothing);
    await tester.pump(const Duration(seconds: 8));
  });

  group('files of names that are there already', () {
    final there = Api('https://k', token: 't', client: MockClient((r) async {
      if (r.url.path.endsWith('/nodes/broken/children')) return http.Response('{"error":{"code":"not_found","message":"gone"}}', 404);
      return http.Response('{"items":[{"id":"1","name":"letter.txt","kind":"file","size":3},{"id":"2","name":"Docs","kind":"dir"}]}', 200);
    }));

    Future<Set<String>?> ask(WidgetTester tester, List<String> names, String? press, {String folder = 'f'}) async {
      Set<String>? answer = {'unset'};
      await tester.pumpWidget(_app(Builder(builder: (c) => TextButton(onPressed: () async => answer = await askSameNames(c, there, folder, names), child: const Text('go')))));
      await tester.tap(find.text('go'));
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 30)));
      await tester.pumpAndSettle();
      if (press != null) {
        expect(find.text('"letter.txt" is already here'), findsOneWidget);
        await tester.tap(find.text(press));
        await tester.pumpAndSettle();
      } else {
        expect(find.byType(AlertDialog), findsNothing);
      }
      return answer;
    }

    testWidgets('Replace names them, Keep both names none, Cancel says stop', (tester) async {
      expect(await ask(tester, ['letter.txt', 'new.txt'], 'Replace'), {'letter.txt'});
      expect(await ask(tester, ['letter.txt', 'new.txt'], 'Keep both'), <String>{});
      expect(await ask(tester, ['letter.txt', 'new.txt'], 'Cancel'), isNull);
    });

    testWidgets('nothing is asked for new names, a folder of that name, or a folder that cannot be read', (tester) async {
      expect(await ask(tester, ['new.txt', 'Docs'], null), <String>{});
      expect(await ask(tester, ['letter.txt'], null, folder: 'broken'), <String>{});
    });
  });
}
