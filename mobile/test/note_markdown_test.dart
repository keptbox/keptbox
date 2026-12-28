import 'dart:convert';
import 'dart:math';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/ui/note_markdown.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart';

// Notes as Obsidian writes them (the owner, 2026-12-23). The web reads them the same way: web/e2e/note-markdown-unit.spec.ts.
String plain(List<Inline> parts) => parts.map((p) => p.kind == InlineKind.text ? p.text : p.children.isNotEmpty ? '<${p.kind.name}>${plain(p.children)}</>' : '<${p.kind.name}>${p.text}</>').join();
String only(String text) => plain(readMarkdown(text).first.parts);

void main() {
  test('words: highlight, tags, addresses, notes at the foot, and files by name', () {
    expect(only('a ==bright **b**== c'), 'a <mark>bright <bold>b</></> c');
    expect(only('see #work/plan, not a#b, #12 or issue/#x'), 'see <tag>work/plan</>, not a#b, #12 or issue/#x');
    expect(only('at https://example.test/a?b=1. And (https://example.test)'), 'at <link>https://example.test/a?b=1</>. And (<link>https://example.test</>)');
    // The longest mark that ends counts, and what ends within 2048 letters.
    expect(only('***a** b'), '<bold>*a</> b');
    expect(only('***a***'), '<bold><italic>a</></>');
    expect(only('*${'a' * 2048}*'), '<italic>${'a' * 2048}</>');
    expect(only('*${'a' * 2049}*'), '*${'a' * 2049}*');
    expect(only('one[^1]'), 'one<foot>1</>');
    expect(only('snake_case_name and _this_ and __that__'), 'snake_case_name and <italic>this</> and <bold>that</>');
    final files = readMarkdown('[[Plans/Trip#Day 1|the trip]] [[Home]] ![[map.png|300]] ![m](img/a%20b.png) [n](../note.md)').first.parts.where((p) => p.kind == InlineKind.file);
    expect([for (final f in files) (f.name, f.text, f.embed, f.width)], [('Trip', 'the trip', false, null), ('Home', 'Home', false, null), ('map.png', 'map.png', true, 300.0), ('a b.png', 'm', true, null), ('note.md', 'n', false, null)]);
  });

  test('what is no safe address stays words', () {
    for (final s in ['[x](javascript:alert(1))', '[x](file:///etc/passwd)', '[x](data:text/html,a)', '[x](//example.test/a)', '[x](https://user@example.test/)', '![x](vbscript:a)', 'https://user:pw@example.test/']) {
      expect(only(s), isNot(matches('<(link|file)>')), reason: s);
    }
  });

  test('blocks: about the note, callouts, quotes in quotes, tables, code, headings to the sixth', () {
    final about = readMarkdown('---\ntitle: "My trip"\ntags:\n  - sea\n  - sun\n---\nHello');
    expect(about[0].values, [('title', 'My trip'), ('tags', 'sea, sun')]);
    expect(plain(about[1].parts), 'Hello');
    expect(readMarkdown('---\nno such thing\n---').first.kind, BlockKind.rule, reason: 'a line, not something about the note');
    final box = readMarkdown('> [!warning]- Mind the step\n> first\n>\n> - a\n> > deeper\nafter').first;
    expect((box.kind, box.type, box.open, plain(box.parts)), (BlockKind.callout, 'warning', false, 'Mind the step'));
    expect([for (final b in box.blocks) b.kind], [BlockKind.paragraph, BlockKind.list, BlockKind.quote]);
    final tip = readMarkdown('> [!tip]\n> x').first;
    expect((plain(tip.parts), tip.open), ('Tip', null));
    final [table, next] = readMarkdown('| Name | Cost |\n|:--|--:|\n| a \\| b | `1|2` |\n| short\n\nend');
    expect(table.kind, BlockKind.table);
    expect(table.align, [TextAlign.start, TextAlign.end]);
    expect([for (final r in table.rows.skip(1)) r.map(plain).toList()], [['a | b', '<code>1|2</>'], ['short', '']]);
    expect(next.kind, BlockKind.paragraph);
    expect([for (final b in readMarkdown('a | b\nnot a table')) b.kind], [BlockKind.paragraph]);
    final code = readMarkdown('```ts title="x"\nlet a = 1\n```').first;
    expect((code.text, code.type), ('let a = 1', 'ts'));
    expect(readMarkdown('###### six').first.kind, BlockKind.h6);
    expect(plain(readMarkdown('- one\n  goes on\n- two').first.items.first.parts), 'one\ngoes on');
  });

  test('code is coloured without a letter of it changed', () {
    const code = 'const a = "x // y"; // say\nreturn 12';
    final got = coloredCode(code, 'js');
    expect(got.map((p) => p.$2).join(), code);
    expect(got.where((p) => p.$1 != CodeKind.plain), [(CodeKind.word, 'const'), (CodeKind.string, '"x // y"'), (CodeKind.comment, '// say'), (CodeKind.word, 'return'), (CodeKind.number, '12')]);
    expect(coloredCode('# not code', ''), [(CodeKind.plain, '# not code')]);
  });

  test('text made to be slow is read quickly', () {
    // The best of three: other tests run at the same time, and take the computer from this one for seconds.
    void quick(void Function() read, String what) {
      var best = 1 << 30;
      for (var n = 0; n < 3 && best >= 4000; n++) {
        final watch = Stopwatch()..start();
        read();
        best = min(best, watch.elapsedMilliseconds);
      }
      expect(best, lessThan(4000), reason: what);
    }

    for (final s in ['[' * 60000, '[[' * 40000, '*a ' * 40000, '==' * 50000, '> ' * 50000, '${'|' * 90000}\n${'|-' * 45000}', '`' * 90001, '![[a|' * 20000, '> > > > > > > > x\n' * 8000, '#' * 90000, 'https://' * 20000, '[a](' * 30000]) {
      quick(() => readMarkdown(s), s.substring(0, 12));
    }
    quick(() => coloredCode('/*' * 9000, 'js'), 'code');
  });

  testWidgets('a note shows its callouts, tables, code and the files it names; nothing is fetched from elsewhere', (tester) async {
    tester.view
      ..physicalSize = const Size(400, 1600)
      ..devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    final before = thumbnailOf;
    thumbnailOf = (_, _, _) => MemoryImage(base64Decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=='));
    addTearDown(() => thumbnailOf = before);
    String? copied;
    tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(SystemChannels.platform, (call) async {
      if (call.method == 'Clipboard.setData') copied = call.arguments['text'] as String;
      return null;
    });
    final asked = <String>[], shown = <String>[];
    Map<String, dynamic> file(String id, String name, String mime, String parent) => {'id': id, 'parent_id': parent, 'name': name, 'kind': 'file', 'size': 1, 'mime': mime, 'rev': 1, 'mtime': 1};
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      asked.add('${r.url.host} ${r.url.queryParameters['q']}');
      final items = switch (r.url.queryParameters['q']) {
        'Packing' => [file('far', 'packing.md', 'text/markdown', 'other'), file('near', 'Packing.md', 'text/markdown', 'here'), file('no', 'Packing list.md', 'text/markdown', 'here')],
        'map.png' => [file('map', 'map.png', 'image/png', 'here')],
        _ => <Map<String, dynamic>>[],
      };
      return http.Response(jsonEncode({'items': items, 'inside': []}), 200);
    }));
    final note = Node('n', 'Trip.md', false, 1, 'text/markdown', 1, 0, parentId: 'here');
    const text = '---\nplace: Datça\n---\n# Trip\nRead ==this== first #travel, then [[Packing|the list]] and [[Nowhere]].\n\n> [!warning] Mind the step\n> The pier is **wet**.\n\n> [!tip]- More\n> hidden words\n\n'
        '| Day | Cost |\n|---|--:|\n| One | 12 |\n\n```js\nconst a = 1; // one\n```\n\n- [x] tickets\n- [ ] shoes\n\n![[map.png|200]]\n\n![far](https://example.test/x.png)';
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Scaffold(body: NoteMarkdown(text, files: NoteFiles(api, note, (_, n) => shown.add(n.id))))));
    await tester.pumpAndSettle();
    expect(tester.takeException(), isNull);
    for (final words in ['Datça', 'Mind the step', 'The pier is wet.', 'One', '12', 'const a = 1; // one', 'tickets']) {
      expect(find.text(words, findRichText: true), findsOneWidget, reason: words);
    }
    expect(find.text('hidden words', findRichText: true), findsNothing);
    await tester.tap(find.text('More', findRichText: true));
    await tester.pumpAndSettle();
    expect(find.text('hidden words', findRichText: true), findsOneWidget);
    expect(tester.getSize(find.byType(Image)).width, 200);
    expect(asked.where((a) => !a.startsWith('k ')), isEmpty);
    await tester.tap(find.text('the list'));
    await tester.pumpAndSettle();
    expect(shown, ['near'], reason: 'the one beside the note, not another of that name');
    await tester.tap(find.byTooltip('Copy'));
    await tester.pump();
    expect(copied, 'const a = 1; // one');
    await tester.tap(find.text('Nowhere'));
    await tester.pumpAndSettle();
    expect(find.text('“Nowhere” was not found in your files.'), findsOneWidget);
    await tester.pump(const Duration(seconds: 9));
  });

  // A note can come from anyone: through an upload link, in a shared folder. Each of these once held the app for up to minutes.
  test('no line of a note holds the reader up, at the full size of a note', () {
    const n = 190000;
    final spaces = ' ' * n, wide = '|${'a|' * 60}\n|${'-|' * 60}\n';
    final slow = {
      'a fence, spaces, a tick': '```$spaces`', 'a fence, letters, a tick': '~~~${'a' * n}`', 'spaces under an item': '- a\n$spaces', 'a heading with a line separator': '# ${spaces}x\u2028',
      'a footnote with one': '[^a]:${spaces}x\u2028', 'a callout with one': '> [!a]${spaces}x\u2028', 'about the note, with one': '---\na: b\n- ${spaces}x\u2028y\n---', 'marks that never end': '*😀 ' * (n ~/ 4),
      'marks within words': '${'_a ' * (n ~/ 3)}a_b', 'letters after a mark': 'a_' * (n ~/ 2), 'addresses with a long end': 'https://a.b/${'.' * 1900}x ' * (n ~/ 1913), 'rows without their cells': wide + '|\n' * (n ~/ 2),
      'tables without their cells': (wide + '|\n' * 200) * (n ~/ 700),
    };
    slow.forEach((name, text) {
      final watch = Stopwatch()..start();
      readMarkdown(text);
      expect(watch.elapsedMilliseconds, lessThan(4000), reason: name);
    });
    final watch = Stopwatch()..start();
    coloredCode(r'"\' * 10000, 'js');
    expect(watch.elapsedMilliseconds, lessThan(1200), reason: 'strings that never end');
  });

  test('a table is not made larger than the note that holds it', () {
    final rows = readMarkdown('|${'a|' * 60}\n|${'-|' * 60}\n${'|\n' * 50000}').first.rows;
    expect(rows, hasLength(50001));
    expect(rows[1], hasLength(60), reason: 'a usual table has all its cells');
    expect(rows.fold(0, (sum, r) => sum + r.length), lessThan(70000));
  });

  Future<void> draw(WidgetTester tester, String text, {NoteFiles? files}) async {
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Scaffold(body: NoteMarkdown(text, key: UniqueKey(), files: files))));
    await tester.pump();
  }

  testWidgets('of a note full of links, tags or rows only a part is made at once', (tester) async {
    for (final (name, text) in [
      ('tags', '#a ' * 20000), ('links', '[a](https://b.c) ' * 5000), ('links in lines', '[a](https://b.c)\n' * 5000), ('footnotes', '[^1] ' * 10000), ('an item of tags', '- ${'#a ' * 20000}'), ('a heading', '# ${'#a ' * 20000}'),
      ('rows in a quote', '> - a\n' * 10000), ('tags in a quote', '> ${'#a ' * 20000}'), ('a box', '> [!tip] x\n${'> - a\n' * 10000}'), ('a table of tags', '|a|b|\n|-|-|\n${'|${'#a ' * 100}|b|\n' * 100}'),
    ]) {
      await draw(tester, text);
      expect(find.byType(RichText).evaluate().length, inInclusiveRange(1, 2500), reason: name);
    }
  });

  testWidgets('nothing of a long note is lost: its paragraph goes on in pieces, a long quote opens further', (tester) async {
    String shown() => tester.widgetList<RichText>(find.byType(RichText)).map((w) => w.text.toPlainText(includePlaceholders: false)).join('\n');
    await draw(tester, [for (var i = 0; i < 600; i++) 'line $i [[n$i]]'].join('\n'));
    final seen = <String>{};
    final scroll = tester.state<ScrollableState>(find.byType(Scrollable).first).position;
    while (true) {
      seen.addAll(RegExp(r'line \d+').allMatches(shown()).map((m) => m[0]!));
      if (scroll.pixels >= scroll.maxScrollExtent) break;
      scroll.jumpTo(min(scroll.pixels + 400, scroll.maxScrollExtent));
      await tester.pump();
    }
    expect(seen, hasLength(600));

    await draw(tester, [for (var i = 0; i < 1000; i++) '[z$i](https://b.c)'].join(' '));
    final links = tester.state<ScrollableState>(find.byType(Scrollable).first).position;
    while (links.pixels < links.maxScrollExtent) {
      links.jumpTo(links.maxScrollExtent);
      await tester.pump();
    }
    expect(find.widgetWithText(InkWell, 'z999'), findsOneWidget, reason: 'the last one too can be tapped');

    await draw(tester, [for (var i = 0; i < 900; i++) '> - row $i'].join('\n'));
    for (var more = 0; more < 2; more++) {
      expect(shown(), isNot(contains('row 899')));
      final button = find.textContaining('Show more');
      await tester.ensureVisible(button);
      await tester.pump();
      await tester.tap(button);
      await tester.pump();
    }
    expect(shown(), contains('row 899'));
    expect(find.textContaining('Show more'), findsNothing);
  });

  testWidgets('a note cannot make the app search the server thousands of times', (tester) async {
    var asked = 0, running = 0, most = 0;
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      asked++;
      most = max(most, ++running);
      await Future<void>.delayed(const Duration(milliseconds: 1));
      running--;
      return http.Response('{"items":[],"inside":[]}', 200);
    }));
    final files = NoteFiles(api, Node('n', 'Trip.md', false, 1, 'text/markdown', 1, 0, parentId: 'here'), (_, _) {});
    final all = [for (var i = 0; i < 3000; i++) files.picture('p$i')];
    await tester.pump(const Duration(seconds: 5));
    await tester.pump(const Duration(seconds: 5));
    expect(await Future.wait(all), everyElement(isNull));
    expect(asked, 200);
    expect(most, lessThanOrEqualTo(4));
    final link = files.find('a link'); // touched by hand: always looked for
    await tester.pump(const Duration(seconds: 1));
    await link;
    expect(asked, 201);
  });
}
