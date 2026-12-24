// How fast the viewers answer (K7401-K7404): times, not only outcomes, so that a wait cannot come back unseen.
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
import 'package:keptbox/phone_copies.dart';
import 'package:keptbox/screens/gallery.dart';
import 'package:keptbox/screens/map.dart';
import 'package:keptbox/screens/viewer.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart';
import 'package:shared_preferences/shared_preferences.dart';

final _pixel = base64.decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==');

/// The vault's side of the viewer, with nothing to do but show.
SealedView sealedOf(Future<File?> Function(Node) file) => SealedView(
      file: file,
      film: (_) => throw UnimplementedError(),
      small: (_) async => null,
      details: (_) async {},
      menu: (_) async {},
      share: (_) async {},
      takeOut: (_) async => false,
      delete: (_) async => false,
      plays: () {},
      work: ValueNotifier((false, null)),
    );

/// A picture that never arrives.
class _Never extends ImageProvider<_Never> {
  const _Never();
  @override
  Future<_Never> obtainKey(ImageConfiguration configuration) => Completer<_Never>().future;
}

Widget _app(Widget home) => MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: home);
Node _file(String id) => Node(id, '$id.jpg', false, _pixel.length, 'image/jpeg', 1, 0);
const _ms = Duration(milliseconds: 1);

void main() {
  const size = Size(400, 800);
  final modes = <String>[];
  final was = thumbnailOf;
  late Directory dir;

  setUp(() async {
    modes.clear();
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(SystemChannels.platform, (call) async {
      if (call.method == 'SystemChrome.setEnabledSystemUIMode') modes.add('${call.arguments}');
      return null;
    });
    thumbnailOf = (api, node, size) => MemoryImage(_pixel);
    dir = await Directory.systemTemp.createTemp('kept');
    PhoneCopies.instance = PhoneCopies()
      ..place = (() async => dir)
      ..find = ((name, size) async => null);
  });
  tearDown(() async {
    thumbnailOf = was;
    PhoneCopies.instance = PhoneCopies();
    await dir.delete(recursive: true);
  });

  final api = Api('https://k', token: 't', client: MockClient((r) async => http.Response('', 404)));
  final images = [_file('a'), _file('b'), _file('c')];

  Future<void> show(WidgetTester tester, [Widget? screen]) async {
    tester.view.physicalSize = size;
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(_app(screen ?? ImageScreen(api: api, images: images)));
    await tester.pump(_ms * 100);
  }

  double bars(WidgetTester tester) => tester.widget<FadeTransition>(find.descendant(of: find.ancestor(of: find.byType(AppBar), matching: find.byType(AnimatedOpacity)).first, matching: find.byType(FadeTransition)).first).opacity.value;
  PageController pages(WidgetTester tester) => tester.widget<PageView>(find.byType(PageView)).controller!;
  double zoom(WidgetTester tester) => tester.widget<InteractiveViewer>(find.byType(InteractiveViewer).first).transformationController!.value.getMaxScaleOnAxis();
  const middle = Offset(200, 400);

  group('a tap', () {
    testWidgets('takes the bars away, the phone\'s too, with no wait for a second tap', (tester) async {
      await show(tester);
      expect(bars(tester), 1);
      await tester.tapAt(middle);
      expect(modes.last, contains('immersiveSticky'), reason: 'at once, not after ours have gone');
      await tester.pump();
      await tester.pump(_ms * 110);
      expect(bars(tester), 0);
      await tester.pump(_ms * 400); // a tap later, not a pair
      await tester.tapAt(middle);
      expect(modes.last, contains('edgeToEdge'));
      await tester.pump();
      await tester.pump(_ms * 110);
      expect(bars(tester), 1);
      expect(zoom(tester), 1);
    });

    testWidgets('counts while a page is still settling, and the page gets there', (tester) async {
      await show(tester);
      await tester.fling(find.byType(PageView), const Offset(-250, 0), 1500);
      await tester.pump();
      await tester.pump(_ms * 60);
      expect(pages(tester).page, isNot(1.0), reason: 'still on its way, or this test says nothing');
      await tester.tapAt(middle);
      await tester.pump();
      await tester.pump(_ms * 110);
      expect(bars(tester), 0);
      await tester.pump(_ms * 300);
      expect(pages(tester).page, 1.0);
    });

    testWidgets('a swipe, a drag and a pinch are none', (tester) async {
      await show(tester);
      final before = modes.length;
      await tester.dragFrom(middle, const Offset(0, 60));
      await tester.fling(find.byType(PageView), const Offset(-250, 0), 1500);
      final one = await tester.startGesture(middle - const Offset(40, 0), pointer: 11);
      final two = await tester.startGesture(middle + const Offset(40, 0), pointer: 12);
      await one.up();
      await two.up();
      // There and back with one finger: it ends where it began, and is a drag all the same.
      final finger = await tester.startGesture(middle, pointer: 13);
      await finger.moveBy(const Offset(0, 50));
      await finger.moveBy(const Offset(0, -50));
      await finger.up();
      await tester.pump(_ms * 400); // the picture, pulled a little, is back in its place by then,
      await tester.pump(_ms * 110); // and the bars, which went a little with it, are whole again
      expect(modes, hasLength(before));
      expect(bars(tester), 1);
    });

    testWidgets('on a button of the bar is the button\'s alone', (tester) async {
      await show(tester);
      await tester.tap(find.byTooltip('Rotate'));
      await tester.pump(_ms * 110);
      expect(bars(tester), 1);
      expect(find.byType(ViewerBar), findsOneWidget);
    });
  });

  testWidgets('two taps zoom where they were, with the bars away; two more go back', (tester) async {
    await show(tester);
    Future<void> twice() async {
      await tester.tapAt(middle);
      await tester.pump(_ms * 80);
      await tester.tapAt(middle);
      await tester.pump();
      await tester.pump(_ms * 110);
    }

    await twice();
    expect(zoom(tester), 2.5);
    expect(bars(tester), 0);
    expect(modes.last, contains('immersiveSticky'));
    await tester.pump(_ms * 400);
    await twice();
    expect(zoom(tester), 1);
    expect(bars(tester), 0);
    // Far apart they are two single taps.
    await tester.pump(_ms * 400);
    await tester.tapAt(const Offset(60, 200));
    await tester.pump(_ms * 80);
    await tester.tapAt(const Offset(340, 600));
    await tester.pump();
    expect(zoom(tester), 1);
  });

  testWidgets('a swiped page is in its place within 0.3 s, and the next swipe goes on from there', (tester) async {
    await show(tester);
    for (final to in [1.0, 2.0]) {
      await tester.fling(find.byType(PageView), const Offset(-250, 0), 1500);
      await tester.pump();
      for (var i = 0; i < 19; i++) {
        await tester.pump(_ms * 16);
      }
      expect(pages(tester).page, to);
      expect(tester.state<ScrollableState>(find.descendant(of: find.byType(PageView), matching: find.byType(Scrollable)).first).position.isScrollingNotifier.value, isFalse);
    }
  });

  group('the phone\'s own copy', () {
    Iterable<(String, int?)> files(WidgetTester tester) => [
          for (final i in tester.widgetList<Image>(find.byType(Image)))
            if (i.image case final ResizeImage r)
              if (r.imageProvider case final FileImage f) (f.file.path, r.width),
        ];

    late File mine;
    Future<void> open(WidgetTester tester) async {
      mine = File('${dir.path}/mine.jpg')..writeAsBytesSync(_pixel);
      PhoneCopies.instance
        ..find = ((name, size) async => '7')
        ..open = ((asset) async => mine);
      await tester.runAsync(() => PhoneCopies.instance.note('a', '7'));
      await show(tester, ImageScreen(api: api, images: [images.first]));
      // Real files: some real time, then the test's own. That it was found shows in the zoomed one, at once.
      for (var i = 0; i < 10; i++) {
        await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 20)));
        await tester.pump();
      }
    }

    testWidgets('is not opened while the server\'s picture is on screen; zoomed, the original is', (tester) async {
      await open(tester);
      expect(files(tester), isEmpty);
      await tester.tapAt(middle);
      await tester.pump(_ms * 80);
      await tester.tapAt(middle);
      await tester.pump();
      expect(files(tester), [(mine.path, 4096)]);
    });

    testWidgets('stands in, no larger than the screen needs, while the server\'s is not there', (tester) async {
      thumbnailOf = (api, node, size) => const _Never();
      await open(tester);
      expect(files(tester), [(mine.path, 2048)]);
    });
  });

  testWidgets('a kept picture has the grid\'s under it until it is drawn, and is drawn no larger than needed', (tester) async {
    await tester.runAsync(() => Offline.instance.load(dir));
    addTearDown(() => Offline.instance.files.clear());
    File('${dir.path}/x').writeAsBytesSync(_pixel);
    Offline.instance.files['a'] = OfflineFile('a', 'a.jpg', 1, _pixel.length, 'image/jpeg', 'x', {'a'});
    await show(tester, ImageScreen(api: api, images: [images.first]));
    final shown = tester.widgetList<Image>(find.byType(Image)).map((i) => i.image).toList();
    expect(shown.whereType<ResizeImage>().map((r) => r.width), [2048]);
    expect(shown.whereType<MemoryImage>(), isNotEmpty, reason: 'the grid\'s, never black');
  });

  testWidgets('the vault\'s pictures answer the same way, and show no ring once they are open', (tester) async {
    final file = File('${dir.path}/v.jpg')..writeAsBytesSync(_pixel);
    final all = [for (final n in ['a', 'b', 'c']) Node(n, '$n.jpg', false, 1, 'image/jpeg', 1, 0)];
    // Each ask is a new future, as after a failure: what is open already stays.
    await show(tester, ImageScreen(api: Api('https://k', client: MockClient((r) async => fail('asked the server: ${r.url}'))), images: all, sealed: sealedOf((_) async => file)));
    await tester.tapAt(middle);
    await tester.pump();
    await tester.pump(_ms * 110);
    expect(bars(tester), 0);
    await tester.pump(_ms * 400);
    final finger = await tester.startGesture(middle);
    for (var i = 0; i < 12; i++) {
      await finger.moveBy(const Offset(-20, 0), timeStamp: _ms * 16 * (i + 1));
      await tester.pump(_ms * 16);
      expect(find.byType(CircularProgressIndicator), findsNothing, reason: 'the next one is open already: frame $i');
    }
    await finger.up(timeStamp: _ms * 16 * 13);
    await tester.pump();
    for (var i = 0; i < 20; i++) {
      await tester.pump(_ms * 16);
    }
    expect(pages(tester).page, 1.0);
    await tester.tapAt(middle);
    await tester.pump(_ms * 80);
    await tester.tapAt(middle);
    await tester.pump();
    expect(zoom(tester), 2.5);
    await tester.fling(find.byType(PageView), const Offset(-250, 0), 1500); // moves the picture, not the page
    await tester.pump(_ms * 400);
    expect(pages(tester).page, 1.0);
  });

  testWidgets('a photo on the map opens at a tap, not 0.3 s later; two taps beside it still zoom', (tester) async {
    SharedPreferences.setMockInitialValues({'map-tiles': true});
    final asked = <String>[];
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      asked.add(r.url.path);
      if (r.url.path.contains('/nodes/')) return http.Response('{}', 404);
      return http.Response(jsonEncode({'items': [{'id': 'a', 'rev': 1, 'lat': 41.0, 'lon': 29.0}]}), 200);
    }));
    await show(tester, MapScreen(api: api));
    for (var i = 0; i < 5; i++) {
      await tester.pump(_ms * 100);
    }
    final dot = find.byWidgetPredicate((w) => w is Tap && w.label == '1 photos here');
    expect(dot, findsOneWidget);
    Set<String> tiles() => {for (final i in tester.widgetList<Image>(find.byType(Image))) '${i.image}'};
    final before = tiles();
    await tester.tapAt(const Offset(60, 700));
    await tester.pump(_ms * 80);
    await tester.tapAt(const Offset(60, 700));
    await tester.pump();
    await tester.pump(_ms * 300);
    await tester.pump();
    expect(tiles(), isNot(before), reason: 'a level closer');
    await tester.pump(_ms * 400);
    asked.clear();
    await tester.tap(dot);
    await tester.pump(_ms);
    expect(asked, isNotEmpty, reason: 'asked for at once');
    await tester.pump(_ms * 400);
  });

  test('pages come and go quickly', () {
    final slide = themeOf(KB.dark, Brightness.dark).pageTransitionsTheme.builders[TargetPlatform.android]!;
    expect(slide.transitionDuration, lessThanOrEqualTo(_ms * 200));
    expect(slide.reverseTransitionDuration, lessThanOrEqualTo(_ms * 160));
  });
}
