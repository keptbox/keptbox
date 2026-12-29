// The small picture of a 3D model (ADR 0111): the browser or the server made it, the app only shows it.
import 'dart:async';
import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/screens/gallery.dart';
import 'package:keptbox/screens/viewer.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:shared_preferences/shared_preferences.dart';

final _pixel = base64.decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==');

/// A picture that comes, or does not, when the test says so.
class _Later extends ImageProvider<_Later> {
  _Later(this.bytes);
  final Future<ImageInfo> bytes;
  @override
  Future<_Later> obtainKey(ImageConfiguration configuration) async => this;
  @override
  ImageStreamCompleter loadImage(_Later key, ImageDecoderCallback decode) => OneFrameImageStreamCompleter(bytes);
}

Node _file(String name) => Node(name, name, false, 1000, null, 1, 0);

void main() {
  final was = thumbnailOf;
  final api = Api('https://k', token: 't', client: MockClient((_) async => http.Response('{}', 404)));
  setUp(() => SharedPreferences.setMockInitialValues({}));
  tearDown(() => thumbnailOf = was);

  Future<void> show(WidgetTester tester, Widget body) =>
      tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Scaffold(body: body)));

  test('a model has a small picture, and does not open among the photos', () {
    for (final name in ['Fox.glb', 'scene.GLTF', 'chair.obj', 'part.stl', 'house.blend']) {
      expect(hasThumbnail(_file(name)), isTrue, reason: name);
      expect(hasPicture(_file(name)), isFalse, reason: name);
      expect(inViewer(_file(name)), isFalse, reason: name);
    }
    // Neither the browser nor the server makes one of these: nothing is asked for.
    for (final name in ['a.fbx', 'a.blend1', 'a.zip', 'glb', 'blend']) {
      expect(hasThumbnail(_file(name)), isFalse, reason: name);
    }
    expect(hasThumbnail(Node('d', 'models.glb', true, 0, null, 1, 0)), isFalse, reason: 'a folder of that name');
  });

  for (final fill in [false, true]) {
    testWidgets('its icon stays until the picture is there, and when there is none (${fill ? 'tile' : 'row'})', (tester) async {
      final picture = Completer<ImageInfo>();
      thumbnailOf = (_, _, _) => _Later(picture.future);
      final icon = find.byKey(const ValueKey('badge-model'));
      Widget one(String name) => Center(child: SizedBox.square(dimension: 120, child: Preview(key: ValueKey(name), api: api, node: _file(name), fill: fill)));
      await show(tester, one('Fox.glb'));
      await tester.pump(const Duration(seconds: 1));
      expect(icon, findsOneWidget, reason: 'no empty box while it waits');
      final decoded = await tester.runAsync(() => decodeImageFromList(_pixel));
      picture.complete(ImageInfo(image: decoded!));
      await tester.pumpAndSettle();
      expect(icon, findsNothing);
      expect(find.byType(RawImage), findsOneWidget);

      thumbnailOf = (_, _, _) => _Later(Future<ImageInfo>.error('none')..ignore());
      await show(tester, one('part.stl'));
      await tester.pumpAndSettle();
      expect(icon, findsOneWidget);
      if (fill) return; // a tile is a box anyway
      final behind = tester.widgetList<ColoredBox>(find.descendant(of: find.byType(Preview), matching: find.byType(ColoredBox)));
      expect(behind.where((b) => b.color.a > 0), isEmpty, reason: 'no box behind the icon, as with every other file in a list');
    });
  }

  // A film's row says "a film" once: over its picture with the mark, without a picture with the icon's own sign (2026-12-29).
  testWidgets('the play mark of a film in a row lies on its picture, never on its icon', (tester) async {
    final icon = find.byKey(const ValueKey('badge-video')), mark = find.byIcon(LucideIcons.play);
    Widget one(String name) => Center(child: Preview(key: ValueKey(name), api: api, node: _file(name)));
    final decoded = await tester.runAsync(() => decodeImageFromList(_pixel));
    thumbnailOf = (_, _, _) => _Later(Future.value(ImageInfo(image: decoded!)));
    await show(tester, one('party.mp4'));
    await tester.pumpAndSettle();
    expect((icon.evaluate().length, mark.evaluate().length), (0, 1), reason: 'a picture: the mark on it');
    thumbnailOf = (_, _, _) => _Later(Future<ImageInfo>.error('none')..ignore());
    await show(tester, one('broken.mp4'));
    await tester.pumpAndSettle();
    expect((icon.evaluate().length, mark.evaluate().length), (1, 0), reason: 'no picture: the icon has its own');
  });

  testWidgets('a tap shows the picture larger, with the ways to open the file', (tester) async {
    thumbnailOf = (_, _, _) => MemoryImage(_pixel);
    await show(tester, Builder(builder: (context) => TextButton(onPressed: () => openFile(context, api, [_file('house.blend')], _file('house.blend')), child: const Text('open'))));
    await tester.tap(find.text('open'));
    await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 50)));
    await tester.pumpAndSettle();
    expect(find.byType(Preview), findsOneWidget);
    expect(tester.getSize(find.byType(Preview)).shortestSide, greaterThanOrEqualTo(160));
    expect(find.text('Open with another app'), findsOneWidget);
    expect(find.text('Save as…'), findsOneWidget);
  });
}
