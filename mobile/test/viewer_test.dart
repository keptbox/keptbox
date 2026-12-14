import 'dart:async';
import 'dart:convert';
import 'dart:io' show File;

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/phone_delete.dart';
import 'package:pdfrx/pdfrx.dart' show PdfViewerController;
import 'package:keptbox/connection.dart';
import 'package:keptbox/favorites.dart';
import 'package:keptbox/media_exclusions.dart';
import 'package:keptbox/screens/actions.dart';
import 'package:keptbox/screens/file_sheet.dart';
import 'package:keptbox/screens/files.dart' show justMade, markedLong;
import 'package:keptbox/screens/gallery.dart';
import 'package:keptbox/screens/share_sheet.dart';
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/screens/viewer.dart';
import 'package:keptbox/share_in.dart' show platform;
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/thumbhash.dart';
import 'package:keptbox/ui/widgets.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:video_player/video_player.dart' show VideoViewType;

Widget _app(Widget home) => MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: home);

// A picture being fetched turns its circle for as long as the test lasts, so this does not wait for stillness.
Future<void> _settle(WidgetTester tester) async {
  for (var i = 0; i < 12; i++) {
    await tester.pump(const Duration(milliseconds: 100));
  }
}

Node _file(String id, {bool favorite = false}) => Node(id, '$id.jpg', false, 10, 'image/jpeg', 1, 0, favorite: favorite);

void main() {
  const size = Size(400, 800);
  // No phone here: nothing has an original on it, so a delete asks nothing of the phone (K1765).
  setUp(() => PhoneDelete.instance = PhoneDelete()..originals = ((_) async => const {}));
  tearDown(() => PhoneDelete.instance = PhoneDelete());
  final modes = <String>[];

  setUp(() {
    modes.clear();
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(SystemChannels.platform, (call) async {
      if (call.method == 'SystemChrome.setEnabledSystemUIMode') modes.add('${call.arguments}');
      return null;
    });
  });

  void screen(WidgetTester tester) {
    tester.view.physicalSize = size;
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
  }

  Api server(List<http.Request> seen, {int status = 200, Object body = const {}}) => Api('https://k', token: 't', client: MockClient((r) async {
        seen.add(r);
        return r.url.path.contains('/thumb') || r.url.path.contains('/content') ? http.Response('', 404) : http.Response(jsonEncode(body), status);
      }));

  double opacityOfBars(WidgetTester tester) => tester.widget<AnimatedOpacity>(find.ancestor(of: find.byType(ViewerBar), matching: find.byType(AnimatedOpacity)).first).opacity;

  // A 20-minute film took 4-5 s to start (the owner, 2026-12-09): asking Android whether it has pictures read
  // the film over the network once before the player read it again. A film the server took a picture from
  // has pictures: no need to ask.
  test('a film the server took a picture from is not read first to see whether it has pictures', () async {
    final asked = <String>[];
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(platform, (call) async {
      asked.add(call.method);
      return false;
    });
    addTearDown(() => TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(platform, null));
    expect(await videoView(url: 'https://k/f', pictured: true), VideoViewType.platformView);
    expect(asked, isEmpty);
    expect(await videoView(url: 'https://k/f'), VideoViewType.textureView, reason: 'one with no picture yet is asked about, as before');
    expect(asked, ['hasVideo']);
  });

  group('a tap in a viewer', () {
    testWidgets('takes the bars away and leaves the picture where it was', (tester) async {
      screen(tester);
      await tester.pumpWidget(_app(ImageScreen(api: server([]), images: [_file('tap1')])));
      await tester.pump(const Duration(milliseconds: 100));
      final before = tester.getRect(find.byType(PageView));
      expect(before, Offset.zero & size); // the whole screen from the start
      expect(modes.last, contains('edgeToEdge'));

      await tester.tapAt(const Offset(200, 400));
      await tester.pump(const Duration(milliseconds: 400));
      await tester.pump(const Duration(milliseconds: 400));
      expect(opacityOfBars(tester), 0);
      expect(modes.last, contains('immersiveSticky'));
      expect(tester.getRect(find.byType(PageView)), before);

      await tester.tapAt(const Offset(200, 400));
      await tester.pump(const Duration(milliseconds: 400));
      await tester.pump(const Duration(milliseconds: 400));
      expect(opacityOfBars(tester), 1);
      expect(modes.last, contains('edgeToEdge'));
      expect(tester.getRect(find.byType(PageView)), before);
    });

    testWidgets('moves nothing inside when the phone stops counting its bars', (tester) async {
      screen(tester);
      tester.view.padding = const FakeViewPadding(top: 40, bottom: 30);
      tester.view.viewPadding = const FakeViewPadding(top: 40, bottom: 30);
      late EdgeInsets seen;
      await tester.pumpWidget(_app(MediaFrame(
        bar: AppBar(title: const Text('x')),
        bottom: const SizedBox(height: 56),
        child: Builder(builder: (c) {
          seen = MediaQuery.viewPaddingOf(c);
          return const SizedBox.expand();
        }),
      )));
      final top = seen.top;
      expect(seen.bottom, 30);
      final title = tester.getTopLeft(find.text('x'));
      tester.view.padding = FakeViewPadding.zero; // what Android reports with its bars hidden
      tester.view.viewPadding = FakeViewPadding.zero;
      await tester.pump();
      expect(seen.top, top);
      expect(seen.bottom, 30);
      expect(tester.getTopLeft(find.text('x')), title);
    });
  });

  group('the bars of a picture', () {
    testWidgets('rotate turns the one in view, and only in the view', (tester) async {
      screen(tester);
      final seen = <http.Request>[];
      await tester.pumpWidget(_app(ImageScreen(api: server(seen), images: [_file('turn1'), _file('turn2')])));
      await tester.pump(const Duration(milliseconds: 100));
      seen.clear();
      await tester.tap(find.byTooltip('Rotate'));
      await tester.pump();
      expect(tester.widget<RotatedBox>(find.byType(RotatedBox).first).quarterTurns, 1);
      expect(seen.where((r) => r.method != 'GET'), isEmpty); // nothing is saved

      await tester.fling(find.byType(PageView), const Offset(-300, 0), 1000);
      await _settle(tester);
      expect(find.text('turn2.jpg'), findsWidgets);
      expect(tester.widget<RotatedBox>(find.byType(RotatedBox).last).quarterTurns, 0);
    });

    testWidgets('its colours are there until the picture is, and then gone from under it', (tester) async {
      screen(tester);
      final was = thumbnailOf;
      addTearDown(() => thumbnailOf = was);
      final pixel = base64.decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==');
      const hash = '1QcSHQRnh493V4dIh4eXh1h4kJUI';
      final colours = find.byWidgetPredicate((w) => w is Image && identical(w.image, thumbhashImage(hash)));
      final node = Node('c', 'c.jpg', false, 10, 'image/jpeg', 1, 0, thumbhash: hash);
      thumbnailOf = (api, node, size) => MemoryImage(pixel);
      await tester.pumpWidget(_app(ImageScreen(api: server([]), images: [node])));
      expect(colours, findsOneWidget);
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 100)));
      await _settle(tester);
      expect(colours, findsNothing);
      // No picture to be had: they stay.
      await tester.pumpWidget(const SizedBox());
      thumbnailOf = (api, node, size) => MemoryImage(Uint8List.fromList([1, 2, 3]));
      await tester.pumpWidget(_app(ImageScreen(api: server([]), images: [node])));
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 100)));
      await _settle(tester);
      expect(colours, findsOneWidget);
    });

    testWidgets('details has no button that the bar already has', (tester) async {
      screen(tester);
      await tester.pumpWidget(_app(ImageScreen(api: server([]), images: [_file('info1')])));
      await tester.pump(const Duration(milliseconds: 100));
      await tester.tap(find.byTooltip('Details'));
      await _settle(tester);
      expect(find.text('Size'), findsOneWidget);
      expect(find.text('Open with another app'), findsNothing);
    });

    testWidgets('the menu at the top has what was asked for, and Download is gone', (tester) async {
      screen(tester);
      await tester.pumpWidget(_app(ImageScreen(api: server([]), images: [_file('menu1')])));
      await tester.pump(const Duration(milliseconds: 100));
      await tester.tap(find.byTooltip('More actions').last); // the top one: a body comes before its bar
      await _settle(tester);
      for (final item in ['Send', 'Keep offline', 'Save as…', 'Print', 'Add to home screen']) {
        expect(find.text(item), findsOneWidget, reason: item);
      }
      expect(find.text('Download'), findsNothing);
      expect(find.text('Send to another app'), findsNothing);
    });

    testWidgets('a text has no Print among its actions', (tester) async {
      screen(tester);
      await tester.pumpWidget(_app(Scaffold(body: MoreFileActions(api: server([]), node: Node('t', 'a.txt', false, 1, 'text/plain', 1, 0)))));
      await tester.tap(find.byTooltip('More actions'));
      await _settle(tester);
      expect(find.text('Print'), findsNothing);
      expect(find.text('Send'), findsOneWidget);
    });
  });

  testWidgets('a film\'s More actions has the small window and the screen off, ticked as chosen (K722)', (tester) async {
    screen(tester);
    SharedPreferences.setMockInitialValues({});
    videoPip.value = false;
    videoAway.value = false;
    await tester.pumpWidget(_app(Scaffold(body: MoreFileActions(api: server([]), node: Node('v', 'film.mp4', false, 1, 'video/mp4', 1, 0)))));
    await tester.tap(find.byTooltip('More actions'));
    await _settle(tester);
    Finder row(String label) => find.ancestor(of: find.text(label), matching: find.byType(InkWell)).first;
    Switch switchOf(String label) => tester.widget<Switch>(find.descendant(of: row(label), matching: find.byType(Switch)));
    expect(switchOf('Small window when I leave').value, false);
    await tester.tap(find.text('Small window when I leave'));
    await _settle(tester);
    expect(videoPip.value, true);
    expect((await SharedPreferences.getInstance()).getBool('video-pip'), true);
    // The menu stays open, the switch flipped in place, so the change is seen (K909).
    expect(find.text('Small window when I leave'), findsOneWidget);
    expect(switchOf('Small window when I leave').value, true);
    await tester.tap(find.text('Keep playing with the screen off'));
    await _settle(tester);
    expect(videoAway.value, true);
    expect((await SharedPreferences.getInstance()).getBool('video-away'), true);
    // An icon at the start of each line, the switch at the end, on when chosen (K807).
    expect(find.descendant(of: row('Keep playing with the screen off'), matching: find.byIcon(LucideIcons.monitorOff)), findsOneWidget);
    expect(switchOf('Keep playing with the screen off').value, true);
    expect(find.descendant(of: find.widgetWithText(PopupMenuItem<String>, 'Send'), matching: find.byType(Switch)), findsNothing);
    await tester.tapAt(const Offset(5, 5));
    await _settle(tester);
    // Opened again it says the same.
    await tester.tap(find.byTooltip('More actions'));
    await _settle(tester);
    expect(switchOf('Small window when I leave').value, true);
    await tester.tapAt(const Offset(5, 5));
    await _settle(tester);
    // Not on what is not a film.
    await tester.pumpWidget(_app(Scaffold(body: MoreFileActions(api: server([]), node: Node('t', 'a.txt', false, 1, 'text/plain', 1, 0)))));
    await tester.tap(find.byTooltip('More actions'));
    await _settle(tester);
    expect(find.text('Small window when I leave'), findsNothing);
    videoPip.value = false;
    videoAway.value = false;
  });

  testWidgets('a PDF\'s zoom bar: out, the page, in, fit to width; down in the file bar\'s place full screen (K816)', (tester) async {
    screen(tester);
    final controller = PdfViewerController();
    final bottom = ValueNotifier(66.0);
    await tester.pumpWidget(_app(Scaffold(body: ValueListenableBuilder(valueListenable: bottom, builder: (_, b, _) => Stack(children: [PdfZoomBar(controller: controller, bottom: b)])))));
    for (final tip in ['Zoom out', 'Zoom in', 'Fit to width']) {
      expect(find.byTooltip(tip), findsOneWidget, reason: tip);
    }
    expect(tester.widget<IconButton>(find.widgetWithIcon(IconButton, LucideIcons.plus)).onPressed, isNull, reason: 'nothing to zoom before the file is there');
    final up = tester.getBottomLeft(find.byKey(const ValueKey('pdf-zoom'))).dy;
    bottom.value = 14; // full screen: where the file's bar was
    await tester.pumpAndSettle();
    expect(tester.getBottomLeft(find.byKey(const ValueKey('pdf-zoom'))).dy - up, closeTo(52, 1));
    final color = (tester.widget<Container>(find.byKey(const ValueKey('pdf-zoom'))).decoration as BoxDecoration).color!;
    expect(color.a, closeTo(.75, .01), reason: 'a quarter see-through');
    // Full screen it is out of the way until the pages move or it is used (K1012).
    await tester.pumpWidget(_app(Scaffold(body: Stack(children: [PdfZoomBar(controller: controller, bottom: 14, fullScreen: true)]))));
    await tester.pumpAndSettle();
    expect(tester.widget<AnimatedOpacity>(find.ancestor(of: find.byKey(const ValueKey('pdf-zoom')), matching: find.byType(AnimatedOpacity))).opacity, 0);
  });

  testWidgets('the viewer\'s More actions shows where a file lies, from any list (K707)', (tester) async {
    screen(tester);
    await tester.pumpWidget(_app(Scaffold(body: ViewerBar(api: server([]), node: Node('p1', 'p1.jpg', false, 10, 'image/jpeg', 1, 0, parentId: 'folder')))));
    await tester.tap(find.byTooltip('More actions'));
    await _settle(tester);
    expect(find.text('Show in folder'), findsOneWidget);
  });

  group('the heart', () {
    testWidgets('fills at once and tells the server', (tester) async {
      screen(tester);
      final seen = <http.Request>[];
      await tester.pumpWidget(_app(Scaffold(body: ViewerBar(api: server(seen), node: _file('love1')))));
      await tester.tap(find.byTooltip('Add to favorites'));
      await tester.pump();
      expect(find.byTooltip('Remove from favorites'), findsOneWidget);
      expect(seen.where((r) => r.url.path.contains('love1') && r.url.path.contains('favorite')), hasLength(1));
      expect(Favorites.instance.of(_file('love1')), isTrue);
    });

    testWidgets('goes back and says so when the server refuses', (tester) async {
      screen(tester);
      await tester.pumpWidget(_app(Scaffold(body: ViewerBar(api: server([], status: 500), node: _file('love2')))));
      await tester.tap(find.byTooltip('Add to favorites'));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 100));
      expect(find.byTooltip('Add to favorites'), findsOneWidget);
      expect(Favorites.instance.of(_file('love2')), isFalse);
      expect(find.byType(SnackBar), findsOneWidget);
    });

    testWidgets('shows what the server already knows', (tester) async {
      screen(tester);
      await tester.pumpWidget(_app(Scaffold(body: ViewerBar(api: server([]), node: _file('love3', favorite: true)))));
      expect(find.byTooltip('Remove from favorites'), findsOneWidget);
      expect(find.byIcon(LucideIcons.heart), findsNothing);
      expect(find.byIcon(Icons.favorite), findsOneWidget);
    });
  });

  group('moving to the trash from a viewer', () {
    Future<void> open(WidgetTester tester, Api api, VoidCallback changed) async {
      screen(tester);
      tester.view.physicalSize = const Size(600, 1400);
      await tester.pumpWidget(_app(Builder(
        builder: (c) => TextButton(
          onPressed: () => Navigator.push(c, MaterialPageRoute(builder: (_) => Scaffold(body: Center(child: ViewerBar(api: api, node: _file('bin1'), changed: changed))))),
          child: const Text('start'),
        ),
      )));
      await tester.tap(find.text('start'));
      await _settle(tester);
      await tester.tap(find.byTooltip('More actions'));
      await _settle(tester);
      await tester.tap(find.text('Move to trash'));
      await _settle(tester);
    }

    testWidgets('goes at once, no question (K1737)', (tester) async {
      final seen = <http.Request>[];
      var told = 0;
      await open(tester, server(seen), () => told++);
      expect(find.text('Cancel'), findsNothing); // nothing asked
      expect(seen.where((r) => r.url.path.contains('bin1')), isNotEmpty);
      expect(told, 1);
      expect(find.byType(ViewerBar), findsNothing);
      expect(find.text('start'), findsOneWidget); // the notice with Undo is saidTrashed's, as before
    });

    Future<List<http.Request>> pictures(WidgetTester tester, List<Node> images, {int start = 0, int status = 200, ValueNotifier<List<Node>>? following, Completer<void>? wait}) async {
      screen(tester);
      final seen = <http.Request>[];
      final api = Api('https://k', token: 't', client: MockClient((r) async {
        seen.add(r);
        if (r.method != 'GET') await wait?.future;
        return r.url.path.contains('/thumb') || r.url.path.contains('/content') ? http.Response('', 404) : http.Response('{}', status);
      }));
      await tester.pumpWidget(_app(Builder(
        builder: (c) => TextButton(onPressed: () => Navigator.push(c, MaterialPageRoute(builder: (_) => ImageScreen(api: api, images: images, start: start, following: following))), child: const Text('start')),
      )));
      await tester.tap(find.text('start'));
      await _settle(tester);
      seen.clear();
      return seen;
    }

    String at(WidgetTester tester) => tester.widget<NameTitle>(find.byType(NameTitle)).node.name;

    testWidgets('a picture: on to the next, from the last to the one before, and closed when none is left', (tester) async {
      final seen = await pictures(tester, [_file('a'), _file('b'), _file('c')], start: 1);
      for (final (gone, next) in [('b', 'c.jpg'), ('c', 'a.jpg')]) {
        await tester.tap(find.byTooltip('Move to trash'));
        await _settle(tester);
        expect(seen.where((r) => r.method != 'GET').last.url.path, contains(gone));
        expect(at(tester), next);
      }
      await tester.tap(find.byTooltip('Move to trash'));
      await _settle(tester);
      expect(find.byType(ImageScreen), findsNothing);
      expect(seen.where((r) => r.method != 'GET'), hasLength(3));
    });

    testWidgets('a picture the server keeps stays on screen', (tester) async {
      await pictures(tester, [_file('a'), _file('b')], status: 500);
      await tester.tap(find.byTooltip('Move to trash'));
      await _settle(tester);
      expect(at(tester), 'a.jpg');
      expect(find.text('1 / 2'), findsOneWidget);
    });

    testWidgets('pressed twice, one picture goes, not two', (tester) async {
      final wait = Completer<void>();
      final seen = await pictures(tester, [_file('a'), _file('b')], wait: wait);
      await tester.tap(find.byTooltip('Move to trash'));
      await tester.pump(const Duration(milliseconds: 50));
      await tester.tap(find.byTooltip('Move to trash'));
      await tester.pump(const Duration(milliseconds: 50));
      wait.complete();
      await _settle(tester);
      expect(seen.where((r) => r.method != 'GET'), hasLength(1));
      expect(at(tester), 'b.jpg');
    });

    testWidgets('a list that does not know yet does not bring it back; one after Undo does', (tester) async {
      final a = _file('a'), b = _file('b'), c = _file('c');
      final live = ValueNotifier([a, b]);
      await pictures(tester, [a, b], following: live);
      await tester.tap(find.byTooltip('Move to trash'));
      await _settle(tester);
      live.value = [a, b, c]; // still arriving, from before
      await _settle(tester);
      expect(find.text('1 / 2'), findsOneWidget);
      live.value = [b, c];
      await _settle(tester);
      live.value = [a, b, c];
      await _settle(tester);
      expect(find.text('2 / 3'), findsOneWidget);
      expect(at(tester), 'b.jpg');
    });

    testWidgets('a kept film or picture has the same bar', (tester) async {
      screen(tester);
      await tester.pumpWidget(_app(LocalViewer(file: File('/nowhere.jpg'), name: 'k.jpg', kind: Kind.image, api: server([]), node: _file('k'))));
      await tester.pump(const Duration(milliseconds: 100));
      expect(find.byTooltip('Move to trash'), findsOneWidget);
      await tester.tap(find.byTooltip('Rotate'));
      await tester.pump();
      expect(tester.widget<RotatedBox>(find.byType(RotatedBox).first).quarterTurns, 1);
    });

    testWidgets('stays when the server refuses', (tester) async {
      var told = 0;
      await open(tester, server([], status: 500), () => told++);
      expect(told, 0);
      expect(find.byType(ViewerBar), findsOneWidget);
    });
  });

  testWidgets('a PDF\'s handle: thin at the edge, wider and in the accent while held; no second zoom bar (K916)', (tester) async {
    Future<Size> grip(bool held) async {
      await tester.pumpWidget(_app(Scaffold(body: Align(alignment: Alignment.topRight, child: SizedBox(width: 36, height: 56, child: PdfGrip(held: held))))));
      await tester.pumpAndSettle();
      return tester.getSize(find.byKey(const ValueKey('pdf-grip')));
    }
    final rest = await grip(false);
    final restColor = (tester.widget<AnimatedContainer>(find.byKey(const ValueKey('pdf-grip'))).decoration as BoxDecoration).color!;
    expect(restColor.a, lessThan(1), reason: 'see-through as the zoom bar, the page shows under it (K1121)');
    final holding = await grip(true);
    expect(rest.width, inInclusiveRange(14, 18), reason: 'a quarter narrower than a fingertip, still to see and to take (K1012, K1121)');
    expect(rest.height, greaterThanOrEqualTo(48));
    expect(holding.width, greaterThan(rest.width));
    final color = (tester.widget<AnimatedContainer>(find.byKey(const ValueKey('pdf-grip'))).decoration as BoxDecoration).color;
    final accent = Theme.of(tester.element(find.byType(PdfGrip))).extension<KB>()!.accent;
    expect(color, accent);
    expect(find.byType(IconButton), findsNothing);
  });

  testWidgets('switching tabs leaves no grey wash on their row in the light theme (K1106)', (tester) async {
    await tester.pumpWidget(_app(DefaultTabController(length: 2, child: Scaffold(appBar: AppBar(bottom: const TabBar(tabs: [Tab(text: 'Links'), Tab(text: 'People')])), body: const TabBarView(children: [SizedBox(), SizedBox()])))));
    final theme = Theme.of(tester.element(find.byType(TabBar))).tabBarTheme;
    for (final s in [{WidgetState.pressed}, {WidgetState.hovered}, {WidgetState.focused}, {WidgetState.selected, WidgetState.pressed}]) {
      expect(theme.overlayColor?.resolve(s), Colors.transparent, reason: '$s');
    }
    expect(theme.splashFactory, NoSplash.splashFactory);
  });

  testWidgets('a notice goes with a swipe sideways', (tester) async {
    await tester.pumpWidget(_app(Scaffold(body: Builder(builder: (c) => TextButton(onPressed: () => say(c, 'Saved', kind: Notice.success), child: const Text('start'))))));
    await tester.tap(find.text('start'));
    await tester.pumpAndSettle();
    expect(find.text('Saved'), findsOneWidget);
    // Half way, the bar itself goes with the finger: no frame of it stays behind (K708).
    Finder frame() => find.descendant(of: find.byType(SnackBar), matching: find.byType(Material)).first;
    final before = tester.getTopLeft(frame()).dx;
    final finger = await tester.startGesture(tester.getCenter(find.text('Saved')));
    await finger.moveBy(const Offset(-60, 0));
    await finger.moveBy(const Offset(-60, 0));
    await tester.pump();
    expect(tester.getTopLeft(frame()).dx, lessThan(before - 50));
    final shape = tester.widget<SnackBar>(find.byType(SnackBar)).shape as RoundedRectangleBorder?;
    expect(shape?.side ?? BorderSide.none, BorderSide.none, reason: 'no edge of the bar\'s own');
    await finger.moveBy(const Offset(-400, 0));
    await finger.up();
    await tester.pumpAndSettle();
    expect(find.text('Saved'), findsNothing);
    expect(tester.takeException(), isNull);
  });

  group('the files sheet', () {
    Future<void> open(WidgetTester tester, Node n, {Future<void> Function()? trash}) async {
      screen(tester);
      await tester.pumpWidget(_app(Builder(
        builder: (c) => TextButton(onPressed: () => showFileSheet(c, server([]), n, trash: trash ?? () async {}), child: const Text('start')),
      )));
      await tester.tap(find.text('start'));
      await _settle(tester);
    }

    testWidgets('four main actions side by side on top, the rest a list, edge to edge (C1, K1015)', (tester) async {
      await open(tester, _file('sheet1'));
      final top = ['Share', 'Offline', 'Favorite', 'Save as…'];
      for (final item in top) {
        expect(find.text(item), findsOneWidget, reason: item);
      }
      final y = tester.getCenter(find.text('Share')).dy;
      for (final item in top) {
        expect(tester.getCenter(find.text(item)).dy, closeTo(y, 1), reason: '$item beside Share');
      }
      // One Share for people and links; sending the file to an app is Send (K811).
      for (final item in ['Send', 'Open with', 'Rename', 'Move to trash']) {
        expect(find.text(item), findsOneWidget, reason: item);
        expect(tester.getCenter(find.text(item)).dy, greaterThan(y), reason: '$item under the main ones');
      }
      expect(tester.getCenter(find.text('Move to trash')).dy, greaterThan(tester.getCenter(find.text('Rename')).dy), reason: 'the dangerous one last');
      expect(find.text('Download'), findsNothing);
      final sheet = tester.getRect(find.ancestor(of: find.text('Share'), matching: find.byType(Container)).last);
      expect(sheet.left, 0, reason: 'no gap at its sides');
      expect(tester.takeException(), isNull); // nothing overflowed
    });

    testWidgets('a folder goes on the phone\'s home screen from its sheet, as a file does (K1202)', (tester) async {
      final asked = <MethodCall>[];
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(platform, (c) async {
        asked.add(c);
        return null;
      });
      addTearDown(() => TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(platform, null));
      await open(tester, Node('d7', 'Holidays', true, 0, null, 1, 0));
      await tester.ensureVisible(find.text('Add to home screen'));
      await tester.tap(find.text('Add to home screen'));
      await _settle(tester);
      final call = asked.where((c) => c.method == 'addShortcut').single;
      expect(call.arguments, {'id': 'd7', 'name': 'Holidays', 'dir': true}); // a folder: opened with no server (K1305)
    });

    testWidgets('a folder is shared from one Share, and has not what only a file can do', (tester) async {
      await open(tester, Node('d1', 'Folder', true, 0, null, 1, 0));
      expect(find.text('Share'), findsOneWidget); // the one action for people and links
      expect(find.text('People'), findsNothing);
      expect(find.text('Send'), findsNothing);
      expect(find.text('Open with'), findsNothing);
      expect(find.text('Save as…'), findsOneWidget, reason: 'a whole folder can be saved too');
    });

    testWidgets('unpacking says it works, and then which folder came out, with a way into it', (tester) async {
      final hold = Completer<void>();
      final api = Api('https://k', token: 't', client: MockClient((r) async {
        if (r.url.path.endsWith('/extract')) {
          await hold.future;
          return http.Response(jsonEncode({'id': 'made', 'parent_id': 'root', 'name': 'Trip', 'kind': 'dir', 'size': 0, 'rev': 1, 'mtime': 0}), 201);
        }
        if (r.url.path.endsWith('/nodes/made/children')) return http.Response(jsonEncode({'items': [{'id': 'in', 'parent_id': 'made', 'name': 'inside.txt', 'kind': 'file', 'size': 3, 'rev': 1, 'mtime': 0}]}), 200);
        if (r.url.path.endsWith('/path')) return http.Response(jsonEncode({'items': [{'id': 'root', 'name': '', 'kind': 'dir', 'size': 0, 'rev': 1, 'mtime': 0}, {'id': 'made', 'parent_id': 'root', 'name': 'Trip', 'kind': 'dir', 'size': 0, 'rev': 1, 'mtime': 0}]}), 200);
        return http.Response(jsonEncode({'items': []}), 200);
      }));
      final app = App(api: api, me: Me('robin', 'root', 1 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
      screen(tester);
      var changed = 0;
      justMade.value = null;
      await tester.pumpWidget(_app(Scaffold(body: Builder(builder: (c) => TextButton(onPressed: () => showFileSheet(c, api, Node('z', 'Trip.zip', false, 10, 'application/zip', 1, 0, parentId: 'root'), app: app, changed: () async => changed++, trash: () async {}), child: const Text('start'))))));
      await tester.tap(find.text('start'));
      await _settle(tester);
      await tester.tap(find.text('Unpack here'));
      await _settle(tester);
      expect(find.text('Unpacking Trip.zip…'), findsOneWidget);
      expect(justMade.value, null);
      hold.complete();
      await _settle(tester);
      expect(find.text('Unpacking Trip.zip…'), findsNothing);
      expect(find.text('Unpacked into Trip'), findsOneWidget);
      expect(changed, 1, reason: 'the list behind has it');
      expect((justMade.value, markedLong), ('made', 'made'), reason: 'and is told to bring it into view, marked for long');
      justMade.value = null;
      await tester.tap(find.text('Open'));
      await _settle(tester);
      expect(find.text('inside.txt'), findsOneWidget);
    });

    testWidgets('a zip unpacks where one chooses', (tester) async {
      final asked = <http.Request>[];
      final api = Api('https://k', token: 't', client: MockClient((r) async {
        asked.add(r);
        if (r.url.path.endsWith('/extract')) return http.Response(jsonEncode({'id': 'made', 'parent_id': 'docs', 'name': 'Trip', 'kind': 'dir', 'size': 0, 'rev': 1, 'mtime': 0}), 201);
        if (r.url.path.contains('/nodes/root')) return http.Response(jsonEncode({'items': [{'id': 'docs', 'parent_id': 'root', 'name': 'Docs', 'kind': 'dir', 'size': 0, 'rev': 1, 'mtime': 0}]}), 200);
        return http.Response(jsonEncode({'items': []}), 200);
      }));
      final app = App(api: api, me: Me('robin', 'root', 1 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
      screen(tester);
      await tester.pumpWidget(_app(Builder(builder: (c) => TextButton(onPressed: () => showFileSheet(c, api, Node('z', 'Trip.zip', false, 10, 'application/zip', 1, 0, parentId: 'root'), app: app, trash: () async {}), child: const Text('start')))));
      await tester.tap(find.text('start'));
      await _settle(tester);
      expect(find.text('Unpack here'), findsOneWidget);
      await tester.tap(find.text('Unpack to…'));
      await _settle(tester);
      await tester.tap(find.text('Docs'));
      await _settle(tester);
      await tester.tap(find.widgetWithText(FilledButton, 'Unpack here'));
      await _settle(tester);
      final extract = asked.where((r) => r.url.path.endsWith('/nodes/z/extract')).toList();
      expect(extract, hasLength(1));
      expect(jsonDecode(extract.single.body), {'parent_id': 'docs'});
    });

    testWidgets("one's own folder has Show in Photos, flipped in place; off, it is left out of Photos (K1704)", (tester) async {
      final put = <List<dynamic>>[];
      var excluded = <String>[];
      Map<String, dynamic> dir(String id) => {'id': id, 'parent_id': 'root', 'name': id, 'kind': 'dir', 'size': 0, 'rev': 1, 'mtime': 0};
      final api = Api('https://k', token: 't', client: MockClient((r) async {
        if (r.url.path.endsWith('/me/excluded/media')) {
          if (r.method == 'PUT') {
            excluded = [...(jsonDecode(r.body)['folders'] as List).cast<String>()];
            put.add(excluded);
          }
          return http.Response(jsonEncode({'items': [for (final id in excluded) dir(id)]}), 200);
        }
        return http.Response(jsonEncode({'items': []}), 200);
      }));
      MediaExclusions.instance.ids = null;
      addTearDown(() => MediaExclusions.instance.ids = null);
      final app = App(api: api, me: Me('robin', 'root', 1 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
      screen(tester);
      final folder = Node('wa', 'WhatsApp', true, 0, null, 1, 0, parentId: 'root');
      await tester.pumpWidget(_app(Builder(builder: (c) => TextButton(onPressed: () => showFileSheet(c, api, folder, app: app, trash: () async {}), child: const Text('start')))));
      await tester.tap(find.text('start'));
      await _settle(tester);
      Switch shows() => tester.widget<Switch>(find.byKey(const ValueKey('show-in-photos')));
      expect(shows().value, true);
      var told = 0;
      void heard() => told++;
      MediaExclusions.instance.addListener(heard);
      addTearDown(() => MediaExclusions.instance.removeListener(heard));
      await tester.tap(find.byKey(const ValueKey('show-in-photos')));
      await _settle(tester);
      expect(put.last, ['wa']);
      expect(shows().value, false, reason: 'in place, the sheet open');
      expect(told, greaterThan(0), reason: 'Photos loads again');
      await tester.tap(find.text('Show in Photos'));
      await _settle(tester);
      expect(put.last, isEmpty);
      expect(shows().value, true);
    });

    testWidgets('a file, or a folder shared with one, has no such switch', (tester) async {
      final api = Api('https://k', token: 't', client: MockClient((r) async => http.Response(jsonEncode({'items': []}), 200)));
      final app = App(api: api, me: Me('robin', 'root', 1 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
      screen(tester);
      await tester.pumpWidget(_app(Builder(builder: (c) => TextButton(onPressed: () => showFileSheet(c, api, Node('f', 'a.jpg', false, 1, 'image/jpeg', 1, 0, parentId: 'root'), app: app, trash: () async {}), child: const Text('start')))));
      await tester.tap(find.text('start'));
      await _settle(tester);
      expect(find.byKey(const ValueKey('show-in-photos')), findsNothing);
    });

    testWidgets("a viewer's ⋮ says first where the file lies, opened from Photos too (K1707)", (tester) async {
      final api = Api('https://k', token: 't', client: MockClient((r) async => http.Response(jsonEncode({'items': []}), 200)));
      await tester.pumpWidget(_app(Scaffold(appBar: AppBar(actions: [MoreFileActions(api: api, node: Node('p', 'p.jpg', false, 1, 'image/jpeg', 1, 0, parentId: 'cam'))]))));
      await tester.tap(find.byTooltip('More actions'));
      await tester.pumpAndSettle();
      expect(find.text('Show in folder'), findsOneWidget);
      expect(tester.getTopLeft(find.text('Show in folder')).dy, lessThan(tester.getTopLeft(find.text('Send')).dy), reason: 'first');
    });

    testWidgets('leaves the trash to the screen behind', (tester) async {
      var asked = 0;
      await open(tester, _file('sheet2'), trash: () async => asked++);
      await tester.tap(find.text('Move to trash'));
      await _settle(tester);
      expect(asked, 1);
    });
  });

  testWidgets('a new link is shown with Copy and Share, and goes nowhere by itself', (tester) async {
    screen(tester);
    tester.view.physicalSize = const Size(400, 1000);
    final api = server([], body: {'id': 's', 'token': 'tok', 'url': 'https://k/s/tok', 'node_id': 'link1', 'allow_download': true, 'allow_upload': false, 'created_at': 1, 'opens': 0});
    await tester.pumpWidget(_app(Builder(builder: (c) => TextButton(onPressed: () => shareLink(c, api, _file('link1')), child: const Text('start')))));
    await tester.tap(find.text('start'));
    await _settle(tester);
    await tester.tap(find.text('Create link'));
    await _settle(tester);
    expect(find.text('Your link is ready'), findsOneWidget);
    expect(find.textContaining('/s/tok'), findsOneWidget);
    expect(find.text('Copy'), findsOneWidget);
    expect(find.text('Share'), findsOneWidget);
  });

  group('sharing', () {
    Api routes(List<http.Request> seen, {Set<String> unknown = const {}, List<Map<String, String>> found = const []}) {
      final has = <String>[]; // who was given it
      return Api('https://k', token: 't', client: MockClient((r) async {
          seen.add(r);
          if (r.url.path.endsWith('/users/search')) return http.Response(jsonEncode({'items': found}), 200);
          if (r.method == 'GET' && r.url.path.endsWith('/links')) {
            return http.Response(jsonEncode({'items': [for (final who in has) {'id': 'l-$who', 'recipient': who, 'url': '/s/$who', 'allow_download': true, 'allow_upload': false}]}), 200);
          }
          if (r.method == 'GET' && r.url.path.endsWith('/members')) {
            return http.Response(jsonEncode({'items': [for (final who in has) {'id': 'u-$who', 'username': who, 'display_name': '', 'can_add': true, 'can_change': false, 'can_delete': false}]}), 200);
          }
          if (r.url.path.endsWith('/links')) {
            final body = jsonDecode(r.body);
            if ((body['password'] ?? '').length == 2) return http.Response(jsonEncode({'error': {'code': 'bad_request', 'message': 'too short'}}), 400);
            return http.Response(jsonEncode({'url': '/s/tok'}), 200);
          }
          if (r.url.path.endsWith('/shares') || r.url.path.endsWith('/members')) {
            final who = jsonDecode(r.body)['username'];
            if (unknown.contains(who)) return http.Response(jsonEncode({'error': {'code': 'not_found', 'message': 'no such person'}}), 404);
            has.add(who);
            return http.Response('{}', 200);
          }
          return http.Response('{"items":[]}', 200);
        }));
    }

    Future<void> sheet(WidgetTester tester, Api api, Node n) async {
      screen(tester);
      tester.view.physicalSize = const Size(420, 1200);
      await tester.pumpWidget(_app(Scaffold(body: Builder(builder: (c) => TextButton(onPressed: () => shareSheet(c, api, n), child: const Text('start'))))));
      await tester.tap(find.text('start'));
      await _settle(tester);
    }

    Future<void> open(WidgetTester tester, Api api, Node n, {String? fragment}) async {
      screen(tester);
      tester.view.physicalSize = const Size(420, 1200);
      await tester.pumpWidget(_app(Scaffold(body: Builder(builder: (c) => TextButton(onPressed: () => shareLink(c, api, n, fragment: fragment), child: const Text('start'))))));
      await tester.tap(find.text('start'));
      await _settle(tester);
    }

    final folder = Node('dir1', 'Family', true, 0, null, 1, 0);
    Iterable<String> sent(List<http.Request> seen, String end) => seen.where((r) => r.method == 'POST' && r.url.path.endsWith(end)).map((r) => jsonDecode(r.body)['username'] as String);
    Finder box() => find.widgetWithText(TextField, 'Name or username');

    testWidgets('one Share: matches start at two letters, and the one picked has it at once (K811)', (tester) async {
      final seen = <http.Request>[];
      await sheet(tester, routes(seen, found: [{'username': 'ali', 'display_name': 'Ali Veli'}]), _file('s1'));
      expect(find.text('People'), findsOneWidget);
      expect(find.text('Link'), findsOneWidget);
      expect(find.text('Nobody else has it yet.'), findsOneWidget);
      await tester.enterText(box(), 'a');
      await _settle(tester);
      expect(seen.where((r) => r.url.path.endsWith('/users/search')), isEmpty);
      await tester.enterText(box(), 'al');
      await _settle(tester);
      expect(seen.singleWhere((r) => r.url.path.endsWith('/users/search')).url.queryParameters['q'], 'al');
      await tester.tap(find.text('Ali Veli'));
      await _settle(tester);
      expect(sent(seen, '/shares'), ['ali']);
      expect(find.text('Who has it'), findsOneWidget);
      expect(find.text('Can view'), findsOneWidget);
      expect(tester.widget<TextField>(box()).controller!.text, isEmpty);
      await tester.enterText(box(), 'al');
      await _settle(tester);
      expect(find.text('Ali Veli'), findsNothing); // not offered twice
    });

    testWidgets('with the keyboard up a match takes the first tap (K803)', (tester) async {
      final seen = <http.Request>[];
      await sheet(tester, routes(seen, found: [{'username': 'ali', 'display_name': 'Ali Veli'}]), _file('s1k'));
      tester.view.viewInsets = const FakeViewPadding(bottom: 450);
      addTearDown(tester.view.resetViewInsets);
      await tester.enterText(box(), 'al');
      await _settle(tester);
      await tester.tap(find.text('Ali Veli'));
      await _settle(tester);
      expect(sent(seen, '/shares'), ['ali']);
    });

    testWidgets('a wrong name is said, and comes back to be corrected', (tester) async {
      final seen = <http.Request>[];
      await sheet(tester, routes(seen, unknown: {'nobody'}), _file('s2'));
      await tester.enterText(box(), 'nobody');
      await tester.testTextInput.receiveAction(TextInputAction.done);
      await _settle(tester);
      expect(find.text('no such person'), findsOneWidget);
      expect(tester.widget<TextField>(box()).controller!.text, 'nobody');
      await tester.enterText(box(), 'ayse');
      await tester.testTextInput.receiveAction(TextInputAction.done);
      await _settle(tester);
      expect(sent(seen, '/shares'), ['nobody', 'ayse']);
      expect(find.text('no such person'), findsNothing);
      expect(find.text('ayse'), findsOneWidget, reason: 'in the list at once: no message to say so (K1035)');
      expect(find.textContaining('has it now'), findsNothing);
      expect(find.text('Tap a name to change what they may do.'), findsNothing, reason: 'a file has no rights to change');
    });

    testWidgets('in a folder someone new may see and download only, and is told how to give more (K811, K906)', (tester) async {
      final seen = <http.Request>[];
      await sheet(tester, routes(seen), folder);
      await tester.enterText(box(), 'ali');
      await tester.testTextInput.receiveAction(TextInputAction.done);
      await _settle(tester);
      final body = jsonDecode(seen.lastWhere((r) => r.method == 'POST' && r.url.path.endsWith('/members')).body);
      expect(body, {'username': 'ali', 'can_add': false, 'can_change': false, 'can_delete': false}, reason: 'seeing and downloading only, to start with (K906)');
      expect(sent(seen, '/shares'), isEmpty);
      expect(find.textContaining('has it now'), findsNothing);
      // How to give more, said under Who has it as a note (K1035).
      expect(tester.getTopLeft(find.text('Tap a name to change what they may do.')).dy, greaterThan(tester.getTopLeft(find.text('Who has it')).dy));
    });

    testWidgets('several chosen: asked first, then one link for all of them (K813)', (tester) async {
      final seen = <http.Request>[];
      final api = routes(seen);
      screen(tester);
      tester.view.physicalSize = const Size(420, 1200);
      final chosen = [_file('m1'), _file('m2'), Node('d9', 'Trip', true, 0, null, 1, 0)];
      await tester.pumpWidget(_app(Scaffold(body: Builder(builder: (c) => TextButton(onPressed: () => shareChosen(c, api, chosen), child: const Text('start'))))));
      await tester.tap(find.text('start'));
      await _settle(tester);
      expect(seen, isEmpty, reason: 'nothing downloaded or asked before a choice');
      expect(find.text('Share 3 items'), findsOneWidget);
      expect(find.textContaining('Send the files'), findsOneWidget);
      expect(find.text('Folders go by link: an app takes files only.'), findsOneWidget);
      await tester.tap(find.text('One link for all of them'));
      await _settle(tester);
      expect(find.text('One link for 3 items'), findsOneWidget);
      expect(find.text('Upload only'), findsNothing, reason: 'for viewing only');
      await tester.tap(find.widgetWithText(FilledButton, 'Create link'));
      await _settle(tester);
      final made = seen.singleWhere((r) => r.method == 'POST' && r.url.path == '/api/v1/links');
      expect(jsonDecode(made.body)['items'], ['m1', 'm2', 'd9']);
      expect(jsonDecode(made.body)['allow_download'], isTrue);
      expect(find.text('Your link is ready'), findsOneWidget);
    });

    testWidgets('several chosen go to someone on this server, each of them (K907)', (tester) async {
      final seen = <http.Request>[];
      final api = routes(seen, found: [{'username': 'ali', 'display_name': 'Ali Veli'}, {'username': 'bea', 'display_name': 'Bea'}]);
      screen(tester);
      tester.view.physicalSize = const Size(420, 1200);
      final chosen = [_file('p1'), Node('d7', 'Trip', true, 0, null, 1, 0)];
      await tester.pumpWidget(_app(Scaffold(body: Builder(builder: (c) => TextButton(onPressed: () => shareChosen(c, api, chosen), child: const Text('start'))))));
      await tester.tap(find.text('start'));
      await _settle(tester);
      await tester.tap(find.text('With people on this server'));
      await _settle(tester);
      expect(find.text('Share 2 items with people'), findsOneWidget);
      await tester.enterText(box(), 'al');
      await _settle(tester);
      await tester.tap(find.text('Ali Veli'));
      await _settle(tester);
      expect(seen.where((r) => r.method == 'POST' && r.url.path == '/api/v1/nodes/p1/shares').map((r) => jsonDecode(r.body)['username']), ['ali']);
      final member = seen.singleWhere((r) => r.method == 'POST' && r.url.path == '/api/v1/nodes/d7/members');
      expect(jsonDecode(member.body), containsPair('can_add', false), reason: 'a folder to see and download only, to start with');
      expect(find.text('Who has them'), findsOneWidget);
      expect(find.text('2 of 2'), findsOneWidget);
      // What they may do in the folders, chosen there (K1034).
      await tester.tap(find.widgetWithText(FilterChip, 'Add'));
      await _settle(tester);
      await tester.enterText(box(), 'be');
      await _settle(tester);
      await tester.tap(find.text('Bea'));
      await _settle(tester);
      final second = seen.lastWhere((r) => r.method == 'POST' && r.url.path == '/api/v1/nodes/d7/members');
      expect(jsonDecode(second.body), containsPair('can_add', true));
    });

    testWidgets('its Link part lists the links and makes a new one', (tester) async {
      final seen = <http.Request>[];
      await sheet(tester, routes(seen), _file('s3'));
      await tester.tap(find.text('Link'));
      await _settle(tester);
      await tester.tap(find.text('New link'));
      await _settle(tester);
      await tester.tap(find.widgetWithText(FilledButton, 'Create link'));
      await _settle(tester);
      expect(seen.where((r) => r.method == 'POST' && r.url.path.endsWith('/links')), hasLength(1));
      expect(find.text('Your link is ready'), findsOneWidget);
    });

    testWidgets('a folder can be a drop box with a limit, and a file cannot', (tester) async {
      final seen = <http.Request>[];
      await open(tester, routes(seen), folder);
      await tester.tap(find.text('Upload only'));
      await tester.pump();
      expect(find.text('Times it can be opened'), findsNothing);
      await tester.tap(find.widgetWithText(FilledButton, 'Create link'));
      await _settle(tester);
      final body = jsonDecode(seen.singleWhere((r) => r.url.path.endsWith('/links')).body);
      expect(body['allow_upload'], isTrue);
      expect(body['allow_download'], isFalse);
      expect(body['max_upload_bytes'], 1 << 30);
      expect(find.text('Your link is ready'), findsOneWidget);
    });

    testWidgets('a link ends at a date and time one picks, said as how long that is (K717)', (tester) async {
      final seen = <http.Request>[];
      await open(tester, routes(seen), _file('s4'));
      expect(find.text('30 days'), findsNothing);
      expect(find.text('Never'), findsOneWidget);
      await tester.tap(find.text('Pick a date'));
      await _settle(tester);
      await tester.tap(find.text('OK')); // the date: a week from now to start with
      await _settle(tester);
      await tester.tap(find.text('OK')); // the time: 23:59 to start with
      await _settle(tester);
      expect(find.textContaining('Valid'), findsOneWidget);
      await tester.tap(find.widgetWithText(FilledButton, 'Create link'));
      await _settle(tester);
      final body = jsonDecode(seen.singleWhere((r) => r.url.path.endsWith('/links')).body);
      final ends = DateTime.fromMillisecondsSinceEpoch(body['expires_at'] as int);
      expect(ends.difference(DateTime.now()).inDays, inInclusiveRange(6, 8));
      expect((ends.hour, ends.minute), (23, 59));
    });

    testWidgets('a file has no drop box, and asks for view and download', (tester) async {
      final seen = <http.Request>[];
      await open(tester, routes(seen), _file('s3'));
      expect(find.text('Upload only'), findsNothing);
      await tester.tap(find.widgetWithText(FilledButton, 'Create link'));
      await _settle(tester);
      final body = jsonDecode(seen.singleWhere((r) => r.url.path.endsWith('/links')).body);
      expect(body['allow_upload'], isFalse);
      expect(body['allow_download'], isTrue);
      expect(body.containsKey('max_upload_bytes'), isFalse);
    });

    testWidgets('a refused link leaves the form as it was, and says why', (tester) async {
      await open(tester, routes([]), _file('s4'));
      await tester.enterText(find.widgetWithText(TextField, 'Password (optional)'), 'ab');
      await tester.tap(find.widgetWithText(FilledButton, 'Create link'));
      await _settle(tester);
      expect(find.text('too short'), findsOneWidget);
      expect(find.text('Your link is ready'), findsNothing);
      expect(find.widgetWithText(FilledButton, 'Create link'), findsOneWidget);
    });

    testWidgets('a file of the vault can only be a link, and the link carries its key', (tester) async {
      await open(tester, routes([]), _file('s5'), fragment: 'secret');
      expect(find.text('Specific people'), findsNothing);
      await tester.tap(find.widgetWithText(FilledButton, 'Create link'));
      await _settle(tester);
      expect(find.textContaining('/s/tok#secret'), findsOneWidget);
    });
  });

  group('a notice says whether it worked', () {
    Future<BuildContext> open(WidgetTester tester) async {
      late BuildContext at;
      await tester.pumpWidget(MaterialApp(scaffoldMessengerKey: messenger, theme: themeOf(KB.dark, Brightness.dark), home: Scaffold(body: Builder(builder: (c) {
        at = c;
        return const SizedBox();
      }))));
      return at;
    }

    testWidgets('on a page with a round button it sits at the bottom, not lifted to the middle', (tester) async {
      tester.view.physicalSize = const Size(400, 800);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      late BuildContext at;
      await tester.pumpWidget(MaterialApp(scaffoldMessengerKey: messenger, theme: themeOf(KB.dark, Brightness.dark), home: Scaffold(
        floatingActionButton: FloatingActionButton(onPressed: () {}, child: const Icon(Icons.add)),
        body: Builder(builder: (c) {
          at = c;
          return const SizedBox();
        }),
      )));
      say(at, 'The vault now opens with your fingerprint.', overButton: true);
      await tester.pumpAndSettle();
      final bar = tester.getRect(find.byType(SnackBar)), button = tester.getRect(find.byType(FloatingActionButton));
      expect(bar.bottom, lessThanOrEqualTo(button.top));
      expect(button.top - bar.bottom, lessThan(30), reason: 'just above the button, not far up the page');
    });

    for (final (kind, icon) in [(Notice.success, LucideIcons.circleCheck), (Notice.info, LucideIcons.info), (Notice.warning, LucideIcons.triangleAlert), (Notice.error, LucideIcons.circleAlert)]) {
      testWidgets('$kind has its own icon', (tester) async {
        final at = await open(tester);
        say(at, 'said', kind: kind);
        await tester.pump();
        await tester.pump(const Duration(milliseconds: 300));
        expect(find.byIcon(icon), findsOneWidget);
        expect(find.text('said'), findsOneWidget);
      });
    }

    testWidgets('something that went wrong is an error, in words', (tester) async {
      final at = await open(tester);
      await guard(at, () async => throw ApiError(403, 'read_only_disk', 'This disk can only be read.'));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 300));
      expect(find.text('This disk can only be read.'), findsOneWidget);
      expect(find.byIcon(LucideIcons.circleAlert), findsOneWidget);
    });

    testWidgets('an action is still there to press', (tester) async {
      final at = await open(tester);
      var pressed = 0;
      say(at, 'hidden', action: 'Undo', onAction: () => pressed++);
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 300));
      await tester.tap(find.text('Undo'));
      expect(pressed, 1);
    });
  });
}
