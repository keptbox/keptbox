import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/screens/new_text.dart';
import 'package:keptbox/screens/viewer.dart';
import 'package:keptbox/share_in.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/text_drafts.dart';
import 'package:keptbox/ui/note_markdown.dart';
import 'package:keptbox/ui/text_editing.dart';
import 'package:shared_preferences/shared_preferences.dart';

void main() {
  late Api api;
  late List<http.Request> sent;
  late List<String> browser;
  final field = find.byType(TextField);
  final editor = find.byType(NewTextScreen);
  final leave = find.widgetWithText(AlertDialog, 'Save changes?');

  setUp(() {
    SharedPreferences.setMockInitialValues({});
    sent = [];
    browser = [];
    api = Api('https://notes.test', token: 'test', client: MockClient((r) async {
      if (r.url.path.endsWith('/text')) return http.Response('# Stored heading', 200);
      sent.add(r);
      if (r.method == 'POST') {
        return http.Response('', 201, headers: {'location': '/api/v1/uploads/note', 'upload-offset': '0'});
      }
      return http.Response('', 204, headers: {'kept-node-id': 'note', 'upload-offset': '${r.bodyBytes.length}'});
    }))..wait = (_) async {};
  });

  Widget app(Widget home, {TargetPlatform? platform}) =>
      MaterialApp(theme: themeOf(KB.light, Brightness.light).copyWith(platform: platform), home: home);

  Future<void> open(WidgetTester tester, {bool restart = false, TargetPlatform? platform}) async {
    if (restart) {
      await tester.pumpWidget(const SizedBox());
      await tester.pumpAndSettle();
    }
    await tester.pumpWidget(app(Builder(builder: (c) => TextButton(
      onPressed: () => Navigator.push(c, MaterialPageRoute<void>(
        builder: (_) => NewTextScreen(api: api, parent: 'folder'),
      )),
      child: const Text('Start writing'),
    )), platform: platform));
    await tester.tap(find.text('Start writing'));
    await tester.pumpAndSettle();
  }

  TextEditingController controller(WidgetTester tester) => tester.widget<TextField>(field).controller!;

  Future<void> tool(WidgetTester tester, String label) async {
    await tester.ensureVisible(find.byTooltip(label));
    await tester.tap(find.byTooltip(label));
    await tester.pumpAndSettle();
  }

  Future<void> pressEnter(WidgetTester tester) async {
    final text = controller(tester).text;
    tester.testTextInput.updateEditingValue(TextEditingValue(
      text: '$text\n', selection: TextSelection.collapsed(offset: text.length + 1),
    ));
    await tester.pumpAndSettle();
  }

  testWidgets('formats and toggles the selection, then undoes and redoes', (tester) async {
    await open(tester);
    await tester.enterText(field, 'bread');
    controller(tester).selection = const TextSelection(baseOffset: 0, extentOffset: 5);
    for (final (label, formatted) in [('Bold', '**bread**'), ('Italic', '*bread*'), ('Heading 2', '## bread')]) {
      await tool(tester, label);
      expect(controller(tester).text, formatted);
      await tool(tester, label);
      expect(controller(tester).text, 'bread');
    }
    await tool(tester, 'Undo');
    expect(controller(tester).text, '## bread');
    await tool(tester, 'Redo');
    expect(controller(tester).text, 'bread');
    await tool(tester, 'Bold');
    await tool(tester, 'Italic');
    expect(controller(tester).text, '***bread***');
    await tool(tester, 'Bold');
    expect(controller(tester).text, '*bread*');
  });

  testWidgets('a list continues and ends; plain text keeps undo and list behavior', (tester) async {
    await open(tester);
    await tester.tap(find.text('New document.md'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextFormField), 'groceries.txt');
    await tester.tap(find.widgetWithText(FilledButton, 'Save').last);
    await tester.pumpAndSettle();
    expect(find.byTooltip('Bold'), findsNothing);
    expect(find.text('Preview'), findsNothing);
    expect(find.byTooltip('Undo'), findsOneWidget);
    await tester.enterText(field, '9. bread');
    await pressEnter(tester);
    expect(controller(tester).text, '9. bread\n10. ');
    await pressEnter(tester);
    expect(controller(tester).text, '9. bread\n');
    await tool(tester, 'Undo');
    expect(controller(tester).text, '9. bread\n10. ');
  });

  testWidgets('Save is a slim button that keeps its size while it saves', (tester) async {
    final answer = Completer<http.Response>();
    api = Api('https://notes.test', token: 'test', client: MockClient((r) => answer.future))..wait = (_) async {};
    await open(tester);
    await tester.enterText(field, 'Milk');
    await tester.pump();
    final save = find.byKey(const ValueKey('text-save'));
    Finder drawn() => find.descendant(of: save, matching: find.byType(Material));
    final size = tester.getSize(drawn());
    expect(size.height, lessThanOrEqualTo(38), reason: 'the bar is 56 high: the button is not to fill it');
    expect(size.width, lessThanOrEqualTo(tester.getSize(find.descendant(of: save, matching: find.text('Save'))).width + 34), reason: 'no wider than its word needs');
    expect(tester.getSize(save).height, greaterThanOrEqualTo(48), reason: 'a finger still finds it');
    final bar = tester.getRect(find.byType(AppBar));
    expect(tester.getRect(drawn()).center.dy, closeTo(bar.center.dy, 1));

    await tester.tap(save);
    await tester.pump(const Duration(milliseconds: 300));
    expect(find.descendant(of: save, matching: find.byType(CircularProgressIndicator)), findsOneWidget);
    expect(tester.getSize(drawn()), size, reason: 'nothing beside it moves while it saves');
    expect(tester.widget<FilledButton>(save).onPressed, isNull);
    answer.complete(http.Response('', 500));
    await tester.pumpAndSettle();
    expect(find.descendant(of: save, matching: find.byType(CircularProgressIndicator)), findsNothing);
    expect(tester.widget<FilledButton>(save).onPressed, isNotNull, reason: 'it can be tried again');
  });

  testWidgets('the preview renders text and requires permission to open a link', (tester) async {
    final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(platform, (call) async {
      if (call.method == 'openBrowser') browser.add(call.arguments as String);
      return true;
    });
    addTearDown(() => messenger.setMockMethodCallHandler(platform, null));

    await open(tester);
    await tester.enterText(field, '# My heading\n\n**important**\n\n[KeptBox](https://example.test/help)\n\n![remote](https://example.test/picture)\n\n[local file](file:///tmp/note)\n\n<b>literal</b>');
    await tester.tap(find.text('Preview'));
    await tester.pumpAndSettle();
    expect(field, findsNothing);
    expect(find.text('My heading', findRichText: true), findsOneWidget);
    expect(find.text('important', findRichText: true), findsOneWidget);
    expect(find.text('<b>literal</b>', findRichText: true), findsOneWidget);
    expect(find.byType(Image), findsNothing);
    expect(find.widgetWithText(InkWell, 'local file'), findsNothing);
    expect(browser, isEmpty);
    await tester.tap(find.text('KeptBox'));
    await tester.pumpAndSettle();
    expect(find.text('https://example.test/help'), findsOneWidget);
    await tester.tap(find.text('Cancel'));
    await tester.pumpAndSettle();
    expect(browser, isEmpty);
    await tester.tap(find.text('KeptBox'));
    await tester.pumpAndSettle();
    await tester.tap(find.widgetWithText(FilledButton, 'Open link'));
    await tester.pumpAndSettle();
    expect(browser, ['https://example.test/help']);
  });

  testWidgets('back and close offer Cancel, Don\'t save, and Save', (tester) async {
    await open(tester);
    await tester.enterText(field, 'keep writing');
    await tester.pump();
    await tester.binding.handlePopRoute();
    await tester.pumpAndSettle();
    expect(leave, findsOneWidget);
    await tester.tap(find.widgetWithText(TextButton, 'Cancel'));
    await tester.pumpAndSettle();
    expect(controller(tester).text, 'keep writing');
    await tool(tester, 'Close');
    await tester.tap(find.text("Don't save"));
    await tester.pumpAndSettle();
    expect(editor, findsNothing);
    expect(sent, isEmpty);

    await open(tester);
    await tester.enterText(field, 'send this');
    await tool(tester, 'Close');
    await tester.runAsync(() async {
      await tester.tap(find.widgetWithText(FilledButton, 'Save').last);
      for (var i = 0; i < 20 && sent.length < 2; i++) {
        await Future<void>.delayed(const Duration(milliseconds: 25));
        await tester.pump();
      }
    });
    await tester.pumpAndSettle();
    expect(editor, findsNothing);
    expect(utf8.decode(sent.last.bodyBytes), 'send this');
    expect(sent.first.headers['Upload-Metadata'], contains('filename ${base64.encode(utf8.encode('New document.md'))}'));
  });

  testWidgets('an iOS edge swipe asks about unsaved text', (tester) async {
    await open(tester, platform: TargetPlatform.iOS);
    await tester.enterText(field, 'draft');
    await tester.pump();
    await tester.dragFrom(const Offset(8, 300), const Offset(160, 0));
    await tester.pumpAndSettle();
    expect(leave, findsOneWidget);
  });

  testWidgets('an interrupted session keeps the draft and offers to restore it', (tester) async {
    await open(tester);
    await tester.enterText(field, 'survives a restart');
    await tester.pumpAndSettle();
    await tester.pump(const Duration(milliseconds: 300));
    await open(tester, restart: true);
    expect(find.text('Restore draft?'), findsOneWidget);
    await tester.tap(find.widgetWithText(FilledButton, 'Restore draft'));
    await tester.pumpAndSettle();
    expect(controller(tester).text, 'survives a restart');
    tester.binding
      ..handleAppLifecycleStateChanged(AppLifecycleState.inactive)
      ..handleAppLifecycleStateChanged(AppLifecycleState.hidden)
      ..handleAppLifecycleStateChanged(AppLifecycleState.paused)
      ..handleAppLifecycleStateChanged(AppLifecycleState.hidden)
      ..handleAppLifecycleStateChanged(AppLifecycleState.inactive)
      ..handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pumpAndSettle();
    expect(leave, findsNothing);
    expect(controller(tester).text, 'survives a restart');
    await tester.tap(find.byTooltip('Close'));
    await tester.pumpAndSettle();
    expect(leave, findsOneWidget);
  });

  testWidgets('counts and writes drafts after typing, and flushes on background', (tester) async {
    await open(tester);
    final prefs = await SharedPreferences.getInstance();
    final key = TextDraft.key(api.base, 'folder', null);
    await tester.enterText(field, 'three short words');
    await tester.pump();
    expect(find.text('0 words · 0 characters'), findsOneWidget);
    expect(TextDraft.read(prefs, key), isNull);
    await tester.pump(const Duration(milliseconds: 300));
    expect(find.text('3 words · 17 characters'), findsOneWidget);
    expect(TextDraft.read(prefs, key)?.words, 'three short words');

    await tester.enterText(field, 'just before background');
    tester.binding
      ..handleAppLifecycleStateChanged(AppLifecycleState.inactive)
      ..handleAppLifecycleStateChanged(AppLifecycleState.hidden)
      ..handleAppLifecycleStateChanged(AppLifecycleState.paused)
      ..handleAppLifecycleStateChanged(AppLifecycleState.hidden)
      ..handleAppLifecycleStateChanged(AppLifecycleState.inactive)
      ..handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pump();
    expect(TextDraft.read(prefs, key)?.words, 'just before background');
    expect(leave, findsNothing);
    await tester.pump(const Duration(milliseconds: 300));
  });

  testWidgets('Markdown builds visible rows and renders oversized notes as plain text', (tester) async {
    final manyItems = List.generate(3000, (i) => '- Item $i').join('\n');
    await tester.pumpWidget(app(Scaffold(body: NoteMarkdown(manyItems))));
    expect(find.text('Item 0', findRichText: true), findsOneWidget);
    expect(find.text('Item 2999', findRichText: true), findsNothing);
    expect(find.byType(Text).evaluate().length, lessThan(100));

    final large = '# Large note\n${'item\n' * 45_000}';
    await tester.pumpWidget(app(Scaffold(body: NoteMarkdown(large))));
    expect(find.text('Large note', findRichText: true), findsNothing);
    expect(find.textContaining('# Large note'), findsOneWidget);
  });

  for (final (description, raw, bom) in [
    ('BOM', '\uFEFFfirst\nsecond\n', true),
    ('CRLF', 'first\r\nsecond\r\n', false),
    ('mixed', 'first\r\nsecond\nthird\r', false),
    ('CR', 'first\rsecond\r', false),
  ]) {
    testWidgets('editing existing text preserves $description', (tester) async {
      final node = Node('note', 'note.txt', false, raw.length, 'text/plain', 3, 0, parentId: 'folder');
      final server = Api('https://notes.test', token: 'test', client: MockClient((r) async {
        if (r.url.path.endsWith('/text')) {
          return http.Response.bytes(utf8.encode(raw), 200, headers: {if (bom) 'kept-utf8-bom': 'true'});
        }
        if (r.method == 'GET') return http.Response(jsonEncode(node.toJson()), 200);
        sent.add(r);
        return r.method == 'POST'
            ? http.Response('', 201, headers: {'location': '/api/v1/uploads/note', 'upload-offset': '0'})
            : http.Response('', 204, headers: {'kept-node-id': 'note', 'upload-offset': '${r.bodyBytes.length}'});
      }));
      expect((await server.text(node)).bom, bom);
      await tester.pumpWidget(app(TextScreen(api: server, node: node)));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Edit'));
      await tester.pumpAndSettle();
      final source = controller(tester).text;
      expect(source, raw.replaceAll(RegExp(r'\r\n?'), '\n'));
      await tester.enterText(field, source.replaceFirst('second', 'changed'));
      await tester.pump();
      await tester.tap(find.widgetWithText(FilledButton, 'Save'));
      await tester.pumpAndSettle();
      expect(sent.singleWhere((request) => request.method == 'PATCH').bodyBytes, utf8.encode((bom ? '\uFEFF' : '') + raw.replaceFirst('second', 'changed')));
    });
  }

  test('mixed line endings survive line insertion and removal', () {
    const original = 'start\r\nedit\r\nkeep\nlast\r';
    expect(preserveLineEndings(original, 'start\nadded\nchanged\nkeep\nlast\n'),
      'start\r\nadded\r\nchanged\r\nkeep\nlast\r');
    expect(preserveLineEndings(original, 'start\nkeep\nlast\n'), 'start\r\nkeep\nlast\r');
  });

  testWidgets('a startup draft retains the BOM and mixed endings when saved', (tester) async {
    final node = Node('note', 'note.txt', false, 8, 'text/plain', 3, 0, parentId: 'folder');
    final prefs = await SharedPreferences.getInstance();
    final key = TextDraft.key(api.base, 'folder', node);
    const raw = 'first\r\nsecond\rthird\n';
    await TextDraft('folder', 'note.txt', raw, node, 1, bom: true).keep(prefs, key);
    await tester.pumpWidget(app(Builder(builder: (context) => TextButton(
      onPressed: () => Navigator.push(context, MaterialPageRoute<void>(
        builder: (_) => NewTextScreen(api: api, parent: 'folder', existing: node, fromStartup: true),
      )),
      child: const Text('Resume'),
    ))));
    await tester.tap(find.text('Resume'));
    await tester.pumpAndSettle();
    await tester.tap(find.widgetWithText(FilledButton, 'Restore draft'));
    await tester.pumpAndSettle();
    expect(controller(tester).text, 'first\nsecond\nthird\n');
    await tester.tap(find.widgetWithText(FilledButton, 'Save'));
    await tester.pumpAndSettle();
    expect(sent.last.bodyBytes, utf8.encode('\uFEFF$raw'));
    expect(TextDraft.read(prefs, key), isNull);
  });

  testWidgets('an existing Markdown file opens in preview before it can be edited', (tester) async {
    final node = Node('note', 'note.md', false, 16, 'text/markdown', 3, 0, parentId: 'folder');
    await tester.pumpWidget(app(TextScreen(api: api, node: node)));
    await tester.pumpAndSettle();
    expect(find.text('Stored heading', findRichText: true), findsOneWidget);
    expect(field, findsNothing);
    await tester.tap(find.text('Edit'));
    await tester.pumpAndSettle();
    expect(controller(tester).text, '# Stored heading');
  });

  testWidgets('editing from a kept preview opens the current server text', (tester) async {
    final local = Directory.systemTemp.createTempSync('note-preview-');
    addTearDown(() => local.deleteSync(recursive: true));
    final file = File('${local.path}/note.md')..writeAsStringSync('# Local copy');
    final node = Node('note', 'note.md', false, 16, 'text/markdown', 3, 0, parentId: 'folder');
    final latest = Node('note', 'note.md', false, 16, 'text/markdown', 4, 0, parentId: 'folder');
    final server = Api('https://notes.test', client: MockClient((r) async => r.url.path.endsWith('/text')
        ? http.Response('# Server copy', 200)
        : http.Response(jsonEncode(latest.toJson()), 200)));
    await tester.runAsync(() async {
      await tester.pumpWidget(app(TextScreen(api: server, node: node, file: file)));
      for (var i = 0; i < 20 && find.text('Edit').evaluate().isEmpty; i++) {
        await Future<void>.delayed(const Duration(milliseconds: 15));
        await tester.pump(const Duration(milliseconds: 50));
      }
    });
    expect(find.text('Local copy', findRichText: true), findsOneWidget);
    await tester.runAsync(() async {
      await tester.tap(find.text('Edit'));
      for (var i = 0; i < 20 && field.evaluate().isEmpty; i++) {
        await Future<void>.delayed(const Duration(milliseconds: 15));
        await tester.pump(const Duration(milliseconds: 50));
      }
    });
    await tester.pumpAndSettle();
    expect(controller(tester).text, '# Server copy');
  });

  test('editing an existing file requires its original ID and revision', () async {
    final node = Node('note', 'note.md', false, 0, 'text/markdown', 3, 0, parentId: 'folder');
    final client = MockClient((r) async {
      expect(r.headers['If-Match'], '"3"');
      expect(r.headers['Upload-Metadata'], contains('on_conflict ${base64.encode(utf8.encode('replace_if_match'))}'));
      expect(r.headers['Upload-Metadata'], contains('replaces ${base64.encode(utf8.encode('note'))}'));
      return http.Response('{"error":{"code":"stale","message":"File changed"}}', 412);
    });
    final rejectingApi = Api('https://notes.test', client: client);
    await expectLater(
      rejectingApi.uploadData(BytesData(utf8.encode('new words')), 'folder', name: 'note.md', replacing: node),
      throwsA(isA<ApiError>().having((e) => e.status, 'status', 412)),
    );
  });
}
