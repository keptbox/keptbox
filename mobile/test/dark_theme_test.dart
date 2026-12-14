import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/ui/theme.dart';

// K7206 (the owner, 2026-12-12): the dark theme is the web's, the same neutral greys; the app's own had a
// brown in it. Read from the web's app.css, so that the two cannot drift apart unseen.
Map<String, Color> _webDark() {
  final css = File('../web/src/app.css').readAsStringSync();
  final at = css.indexOf(":root[data-theme='dark'] {");
  expect(at, greaterThan(0));
  final block = css.substring(at, css.indexOf('}', at));
  return {for (final m in RegExp(r'--kc-([a-z-]+): #([0-9a-f]{6});').allMatches(block)) m[1]!: Color(0xFF000000 | int.parse(m[2]!, radix: 16))};
}

double _contrast(Color a, Color b) {
  final (x, y) = (a.computeLuminance() + .05, b.computeLuminance() + .05);
  return x > y ? x / y : y / x;
}

void main() {
  test('the dark theme has the web\'s colours', () {
    final web = _webDark(), app = KB.dark.withAccent(Accent.blue);
    expect({
      'bg': app.bg, 'subtle': app.surface, 'hover': app.raised, 'line': app.line, 'fg': app.text, 'muted': app.muted, 'faint': app.faint,
      'accent': app.accent, 'accent-fg': app.onAccent, 'danger': app.danger, 'success': app.success, 'warning': app.warning,
    }, {for (final k in ['bg', 'subtle', 'hover', 'line', 'fg', 'muted', 'faint', 'accent', 'accent-fg', 'danger', 'success', 'warning']) k: web[k]});
  });

  test('AMOLED stays true black, with the dark theme\'s words', () {
    expect(KB.amoled.bg, const Color(0xFF000000));
    expect([KB.amoled.text, KB.amoled.muted, KB.amoled.faint, KB.amoled.danger], [KB.dark.text, KB.dark.muted, KB.dark.faint, KB.dark.danger]);
  });

  test('no brown left: every grey of the dark grounds is neutral or a little cool', () {
    for (final c in [KB.dark, KB.amoled]) {
      for (final g in [c.bg, c.surface, c.raised, c.line]) {
        expect(g.b, greaterThanOrEqualTo(g.r), reason: '$g');
      }
    }
  });

  test('words read on every dark ground', () {
    for (final c in [KB.dark, KB.amoled]) {
      for (final g in [c.bg, c.surface, c.raised]) {
        expect(_contrast(c.text, g), greaterThan(7), reason: 'text on $g');
        expect(_contrast(c.muted, g), greaterThan(4.5), reason: 'muted on $g');
        expect(_contrast(c.faint, g), greaterThan(4.5), reason: 'faint on $g');
      }
    }
  });
}
