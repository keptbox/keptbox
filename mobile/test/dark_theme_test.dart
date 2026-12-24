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

  test('every accent choice matches the web in light, dark and system dark', () {
    final css = File('../web/src/app.css').readAsStringSync();
    Map<String, Color> tokens(String selector) {
      final match = RegExp(RegExp.escape(selector) + r'(?:,[^{]+)? \{([^}]+)\}').firstMatch(css);
      expect(match, isNotNull, reason: selector);
      return {
        for (final token in RegExp(r'--kc-(accent|accent-fg): #([0-9a-f]{6});').allMatches(match![1]!))
          token[1]!: Color(0xFF000000 | int.parse(token[2]!, radix: 16)),
      };
    }

    expect(accentChoices, hasLength(9));
    for (final accent in accentChoices) {
      final id = 'i-${accent.name.substring(1).toLowerCase()}';
      // The blue is the ground's own: app.css's first rules, not one of its own.
      final selector = accent == Accent.iBlue ? ':root' : ":root[data-accent='$id']";
      final light = KB.light.withAccent(accent);
      final dark = KB.dark.withAccent(accent);
      final darkTokens = {'accent': dark.accent, 'accent-fg': dark.onAccent};
      expect(tokens(selector), {'accent': light.accent, 'accent-fg': light.onAccent}, reason: '$id light');
      expect(tokens("$selector[data-theme='dark']"), darkTokens, reason: '$id dark');
      expect(tokens("$selector:not([data-theme='light'])"), darkTokens, reason: '$id system dark');
    }
  });

  test('every folder colour matches the web, and none follows the accent', () {
    final css = File('../web/src/app.css').readAsStringSync();
    Color hex(String s) => Color(0xFF000000 | int.parse(s, radix: 16));
    for (final colour in accentChoices) {
      final id = 'i-${colour.name.substring(1).toLowerCase()}';
      final own = RegExp("\\[data-folders='$id'\\] \\{\\s*--kc-type-folder: light-dark\\(#([0-9a-f]{6}), #([0-9a-f]{6})\\);").firstMatch(css);
      // The yellow is the ground's own, the same in light and dark.
      final (light, dark) = own == null ? (hex('f7be31'), hex('f7be31')) : (hex(own[1]!), hex(own[2]!));
      expect(own == null, colour == Accent.iYellow, reason: id);
      expect((KB.light.withFolders(colour).folder, KB.dark.withFolders(colour).folder), (light, dark), reason: id);
    }
    expect(RegExp(r'--kc-type-folder: #([0-9a-f]{6});').allMatches(css).map((m) => m[1]), ['f7be31', 'f7be31'], reason: 'the ground, and the yellow dot to choose it: no theme and no accent changes it');
    expect(KB.dark.withAccent(Accent.iPink).folder, const Color(0xFFF7BE31));
    expect(KB.light.withFolders(Accent.iGreen).withAccent(Accent.iPink).folder, const Color(0xFF34C759), reason: 'whichever is set first');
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
