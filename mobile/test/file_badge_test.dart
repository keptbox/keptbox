import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/ui/file_badge.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart';

// Files in colour by type, the owner's choice (2026-12-21): the same on the web and in the app.
void main() {
  final svelte = File('../web/src/lib/components/FileIcon.svelte').readAsStringSync();

  test('each type has the same colour and letters as on the web', () {
    final web = {
      for (final m in RegExp(r"(\w+): \['(#[0-9a-f]{6})', '([^']*)'\]").allMatches(svelte))
        m[1]!: (0xFF000000 | int.parse(m[2]!.substring(1), radix: 16), m[3]!),
    };
    expect(web, hasLength(25));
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
}
