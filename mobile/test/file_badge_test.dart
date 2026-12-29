import 'dart:io';
import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/main.dart' show chooseFileLook, loadLook;
import 'package:keptbox/screens/style.dart';
import 'package:keptbox/ui/file_badge.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart';
import 'package:lucide_icons_flutter/lucide_icons_500.dart';
import 'package:shared_preferences/shared_preferences.dart';

// Files in colour by type, the owner's choice (2026-12-21): the same on the web and in the app.
void main() {
  setUp(() => fileLook.value = FileLook.letters);
  tearDown(() => fileLook.value = FileLook.letters);
  final svelte = File('../web/src/lib/components/FileIcon.svelte').readAsStringSync(), signs = File('../web/src/lib/components/file-signs.ts').readAsStringSync();

  test('each type has the same colour and letters as on the web', () {
    final web = {
      for (final m in RegExp(r"(\w+): \['(#[0-9a-f]{6})', '([^']*)'\]").allMatches(svelte))
        m[1]!: (0xFF000000 | int.parse(m[2]!.substring(1), radix: 16), m[3]!),
    };
    expect(web, hasLength(27));
    expect(fileBadges, web);
  });

  test('a file is of the same type as on the web, by its ending', () {
    final table = svelte.substring(svelte.indexOf('const byExt'), svelte.indexOf('};', svelte.indexOf('const byExt')));
    final web = {for (final m in RegExp(r"'?([a-z0-9]+)'?:\s*'([a-z]+)'").allMatches(table)) m[1]!: m[2]!};
    expect(web.length, greaterThan(180));
    expect(fileTypes, web);
    expect(fileType(Kind.other, 'Report.PDF'), 'pdf');
    expect(fileType(Kind.image, 'no-ending'), 'image', reason: 'without an ending, what the app took it for');
    expect(fileType(Kind.other, 'archive.unknownthing'), 'other');
    expect(fileType(Kind.other, 'KeptBox.apk'), 'android');
    expect(fileBadges['android'], fileBadges['app'], reason: 'with letters an APK looks as it always has');
  });

  testWidgets('the list draws a file as its coloured page, at the folder\'s size', (tester) async {
    await tester.pumpWidget(MaterialApp(
      theme: themeOf(KB.dark, Brightness.dark),
      home: const Scaffold(body: Column(children: [Glyph(Kind.pdf, size: 40, name: 'a.pdf'), Glyph(Kind.other, size: 40, name: 'b.xlsx'), Glyph(Kind.audio, size: 40, name: 'c.mp3'), Glyph(Kind.other, size: 40, name: 'd')])),
    ));
    for (final type in ['pdf', 'sheet', 'audio', 'other']) {
      expect(find.byKey(ValueKey('badge-$type')), findsOneWidget, reason: type);
    }
    expect(tester.getSize(find.byKey(const ValueKey('badge-pdf'))), const Size.square(35));
    expect(tester.getSize(find.byType(Glyph).first), const Size.square(40));
    expect(find.byType(Icon), findsNothing, reason: 'no grey line icon any more');
  });

  // The owner (2026-12-29): a symbol in place of the letters, for those who choose it.
  test('each type has the same symbol as on the web', () {
    final web = {for (final m in RegExp(r"(\w+): \['([a-z0-9-]+)', 'M").allMatches(signs)) m[1]!: m[2]!.replaceAllMapped(RegExp('-(.)'), (c) => c[1]!.toUpperCase())};
    expect(web, hasLength(24));
    const named = <String, IconData>{
      'table': LucideIcons500.table, 'textAlignStart': LucideIcons500.textAlignStart, 'notepadText': LucideIcons500.notepadText, 'presentation': LucideIcons500.presentation,
      'image': LucideIcons500.image, 'music': LucideIcons500.music, 'play': LucideIcons500.play, 'archive': LucideIcons500.archive, 'code': LucideIcons500.code,
      'terminal': LucideIcons500.terminal, 'bookOpen': LucideIcons500.bookOpen, 'appWindow': LucideIcons500.appWindow, 'package': LucideIcons500.package,
      'disc3': LucideIcons500.disc3, 'type': LucideIcons500.type, 'database': LucideIcons500.database, 'keyRound': LucideIcons500.keyRound, 'mail': LucideIcons500.mail,
      'calendar': LucideIcons500.calendar, 'userRound': LucideIcons500.userRound, 'captions': LucideIcons500.captions, 'magnet': LucideIcons500.magnet,
      'mapPin': LucideIcons500.mapPin, 'box': LucideIcons500.box,
    };
    expect(fileSigns, {for (final e in web.entries) e.key: named[e.value]});
    // Every type has one, but for the PDF, which keeps its letters, the robot of an APK, which is drawn, and what is not known.
    expect({...fileSigns.keys, 'pdf', 'android', 'other'}, fileBadges.keys.toSet());
    expect(fileSigns.values.toSet(), hasLength(fileSigns.length), reason: 'no two types with the same one');
  });

  Future<Uint8List> drawn(WidgetTester tester, String name, FileLook look) async {
    fileLook.value = look;
    await tester.pumpWidget(MaterialApp(
      theme: themeOf(KB.light, Brightness.light),
      home: Center(child: RepaintBoundary(key: const ValueKey('one'), child: FileBadge(Kind.other, name: name, size: 96))),
    ));
    final box = tester.renderObject<RenderRepaintBoundary>(find.byKey(const ValueKey('one')));
    return (await tester.runAsync(() async => (await (await box.toImage()).toByteData())!.buffer.asUint8List()))!;
  }

  testWidgets('symbols: another drawing for each type, the PDF as it was', (tester) async {
    for (final name in ['a.pdf', 'no ending']) {
      expect(await drawn(tester, name, FileLook.symbols), await drawn(tester, name, FileLook.letters), reason: name);
    }
    final seen = <String>[];
    for (final name in ['a.xlsx', 'a.apk', 'a.exe', 'a.mp3', 'a.mp4', 'a.zip']) {
      final letters = await drawn(tester, name, FileLook.letters), symbols = await drawn(tester, name, FileLook.symbols);
      expect(symbols, isNot(letters), reason: name);
      seen.add(String.fromCharCodes(symbols));
    }
    expect(seen.toSet(), hasLength(seen.length));
  });

  testWidgets('chosen on the Style page, taken at once and kept', (tester) async {
    SharedPreferences.setMockInitialValues({});
    loadLook(await SharedPreferences.getInstance());
    expect(fileLook.value, FileLook.letters, reason: 'nobody\'s files change by themselves');
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: const StyleScreen()));
    await tester.pumpAndSettle();
    await tester.scrollUntilVisible(find.text('Symbols'), 200, scrollable: find.byType(Scrollable).first);
    expect(find.text('File icons'), findsOneWidget);
    await tester.ensureVisible(find.text('Symbols'));
    await tester.pumpAndSettle();
    // Each choice drawn as it is, whatever is chosen.
    List<FileLook?> samples(String label) => [for (final b in tester.widgetList<FileBadge>(find.descendant(of: find.byKey(ValueKey('files-$label')), matching: find.byType(FileBadge)))) b.look];
    expect(samples('letters'), everyElement(FileLook.letters));
    expect(samples('symbols'), allOf(isNotEmpty, everyElement(FileLook.symbols)));
    await tester.tap(find.text('Symbols'));
    await tester.pumpAndSettle();
    expect(fileLook.value, FileLook.symbols);
    fileLook.value = FileLook.letters;
    loadLook(await SharedPreferences.getInstance());
    expect(fileLook.value, FileLook.symbols, reason: 'after a new start');
    await chooseFileLook(FileLook.letters);
    loadLook(await SharedPreferences.getInstance());
    expect(fileLook.value, FileLook.letters);
    SharedPreferences.setMockInitialValues({'file-look': 7}); // from a later version with more of them
    loadLook(await SharedPreferences.getInstance());
    expect(fileLook.value, FileLook.letters);
  });
}
