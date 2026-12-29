import 'dart:ui' show Tristate;
import 'dart:async';
import 'dart:convert';
import 'dart:io' show Directory, File;

import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart' show RenderParagraph;
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/phone_delete.dart';
import 'package:keptbox/offline.dart';
import 'package:keptbox/phone_media.dart';
import 'package:pdfrx/pdfrx.dart' show PdfDocument, PdfDocumentRef, PdfDocumentRefByLoader, PdfDocumentRefKey, PdfException, PdfPasswordException, PdfPasswordProvider, PdfViewerController, PdfViewerParams;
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
import 'package:keptbox/phone.dart' show onIOS;
import 'package:keptbox/phone_words.dart';
import 'package:keptbox/screens/sections.dart' show deviceName;
import 'package:keptbox/transfers.dart' show savedIn;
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

PhonePhoto _phone(String asset, {bool video = false}) =>
    PhonePhoto(asset, video ? 'p$asset.mp4' : 'p$asset.jpg', 10, 0, video ? 'video/mp4' : 'image/jpeg', 'cam', 1, video);

PhoneActions _actions({PhotoBadge? Function(PhonePhoto)? badge, Future<bool> Function(PhonePhoto)? delete, Future<bool> Function(PhonePhoto)? lock, String Function(Node)? tile, Future<Node?> Function(PhonePhoto)? served}) => PhoneActions(
      served: served,
      badge: badge ?? (_) => PhotoBadge.notBackedUp,
      delete: delete ?? (_) async => false,
      upload: (_) async => null,
      lock: lock ?? (_) async => false,
      tile: tile ?? (n) => n.id,
    );

/// In the place of the reader of PDFs, whose library is not here: it loads, and shows what the page has for a fault.
class _Reader extends StatefulWidget {
  const _Reader(this.document, this.params);
  final PdfDocumentRef document;
  final PdfViewerParams params;
  @override
  State<_Reader> createState() => _ReaderState();
}

class _ReaderState extends State<_Reader> {
  late final document = widget.document, listenable = document.resolveListenable();
  void _changed() {
    if (mounted) setState(() {});
  }

  @override
  void initState() {
    super.initState();
    listenable.addListener(_changed);
    unawaited(listenable.load());
  }

  @override
  void dispose() {
    listenable.removeListener(_changed);
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => listenable.error == null ? const SizedBox() : widget.params.errorBannerBuilder!(context, listenable.error!, listenable.stackTrace, document);
}

Node _file(String id, {bool favorite = false}) => Node(id, '$id.jpg', false, 10, 'image/jpeg', 1, 0, favorite: favorite);

void main() {
  const size = Size(400, 800);
  // No phone here: nothing has an original on it, so a delete asks nothing of the phone (K1765).
  setUp(() => PhoneDelete.instance = PhoneDelete()
    ..originals = ((_) async => const {})
    ..present = ((assets) async => {for (final a in assets) a: 10})
    ..touched = ((assets) async => {for (final a in assets) a: 'then'}));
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
    // The owner, 2026-12-22: the bars and the date of an open photo stay until a tap takes them away.
    testWidgets('the dated bars of a photo stay until they are tapped away', (tester) async {
      screen(tester);
      await tester.pumpWidget(_app(ImageScreen(api: server([]), images: [_file('idle')])));
      expect(find.text('1 January 1970'), findsOneWidget);
      await tester.pump(const Duration(seconds: 20));
      expect(opacityOfBars(tester), 1);
      await tester.pumpWidget(const SizedBox());
    });

    testWidgets('an open server viewer updates when the file is saved', (tester) async {
      screen(tester);
      final node = _file('saved-preview');
      addTearDown(() => Offline.instance.noteSaved([]));
      await tester.pumpWidget(_app(ImageScreen(api: server([]), images: [node])));
      expect(find.bySemanticsLabel('On this phone'), findsNothing);
      Offline.instance.noteSaved([Offline.savedKey(node.name, node.size)]);
      await tester.pump();
      expect(find.bySemanticsLabel('On this phone'), findsOneWidget);
    });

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

  // Fading away under TalkBack, the buttons could not be found, or went while they were being read out.
  testWidgets('a film that plays puts the bars away after three seconds; not one that is paused, nor for a screen reader', (tester) async {
    Future<bool> shownAfterAWhile({bool reader = false, bool playing = true}) async {
      await tester.pumpWidget(_app(Builder(
        builder: (c) => MediaQuery(
          data: MediaQuery.of(c).copyWith(accessibleNavigation: reader),
          child: MediaFrame(key: UniqueKey(), bar: AppBar(), child: const SizedBox.expand()),
        ),
      )));
      final frame = tester.state<MediaFrameState>(find.byType(MediaFrame))..film(const Object(), () => playing);
      await tester.pump(const Duration(milliseconds: 2900));
      expect(frame.shown, true);
      await tester.pump(const Duration(milliseconds: 200));
      return frame.shown;
    }

    expect(await shownAfterAWhile(), false);
    expect(await shownAfterAWhile(playing: false), true);
    expect(await shownAfterAWhile(reader: true), true);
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
      expect(seen.where((r) => !const ['GET', 'HEAD'].contains(r.method)), isEmpty); // nothing is saved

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

    testWidgets('the photo viewer loads EXIF and its folder only when Details opens', (tester) async {
      screen(tester);
      final seen = <String>[];
      final result = Completer<http.Response>();
      final api = Api('https://k', client: MockClient((r) async {
        seen.add(r.url.path);
        if (r.url.path == '/api/v1/nodes/photo/details') return result.future;
        if (r.url.path == '/api/v1/nodes/folder') {
          return http.Response('{"id":"folder","kind":"dir","name":"Camera","mtime":0,"rev":1,"size":0}', 200);
        }
        return http.Response('', 404);
      }));
      final photo = Node('photo', 'photo.jpg', false, 10, 'image/jpeg', 1, 0, parentId: 'folder');
      await tester.pumpWidget(_app(ImageScreen(api: api, images: [photo])));
      await _settle(tester);
      expect(seen, isNot(contains('/api/v1/nodes/photo/details')));
      await tester.tap(find.byTooltip('Details'));
      await _settle(tester);
      expect(find.text('Loading details…'), findsOneWidget);
      result.complete(http.Response(jsonEncode({
        'taken_at': DateTime.utc(2025, 8, 12, 14, 30).millisecondsSinceEpoch,
        'width': 4000, 'height': 3000, 'make': 'Canon', 'model': 'EOS R', 'lens': 'RF 26',
        'iso': 100, 'f_number': 1.8, 'exposure_time': 1 / 120, 'focal_length': 26,
        'focal_length_35mm': 35, 'lat': 0, 'lon': -26.5, 'text': 'MARKET\nTOPLAM 297,65',
      }), 200));
      await _settle(tester);
      expect(tester.widget<SelectableText>(find.byKey(const ValueKey('photo-text'))).data, 'MARKET\nTOPLAM 297,65');
      for (final field in ['Text in the photo', 'Copy', 'Taken', 'Name', 'Size', '4000 × 3000 (12 MP)', 'Canon EOS R', 'RF 26',
        'ISO 100', 'f/1.8', '1/120 s', '26 mm (35 mm)', '0, -26.5', 'Camera']) {
        expect(find.text(field), findsWidgets, reason: field);
      }
      expect(find.text('Duration'), findsNothing);
      expect(seen.where((p) => p.endsWith('/details')), ['/api/v1/nodes/photo/details']);
    });

    testWidgets('a phone video reads its details locally, without a server', (tester) async {
      screen(tester);
      final calls = <MethodCall>[];
      final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
      messenger.setMockMethodCallHandler(platform, (call) async {
        calls.add(call);
        return {'width': 1920, 'height': 1080, 'duration_ms': 90000, 'folder': 'Screenshots'};
      });
      addTearDown(() => messenger.setMockMethodCallHandler(platform, null));
      final video = PhonePhoto('42', 'clip.mp4', 100, 1, 'video/mp4', 'screens', 1, true);
      await tester.pumpWidget(_app(Scaffold(body: Builder(builder: (c) => TextButton(
        onPressed: () => showDetails(c, video), child: const Text('Open details'),
      )))));
      await tester.tap(find.text('Open details'));
      await tester.pumpAndSettle();
      expect(calls.single.method, 'mediaDetails');
      expect(calls.single.arguments, {'id': '42', 'video': true});
      expect(find.text('1920 × 1080 (2.07 MP)'), findsOneWidget);
      expect(find.text('1:30'), findsOneWidget);
      expect(find.text('Screenshots'), findsOneWidget);
      expect(find.text('Taken'), findsNothing);
      expect(find.text('Lens'), findsNothing);
    });

    // 2026-12-23, the owner: the same choices were in the menu at the top and in the sheet from the bar below.
    // The top one has what is done with the picture on the screen, the bar and its sheet what is done with the file.
    for (final (name, node) in [('a photo', Node('menu1', 'menu1.jpg', false, 10, 'image/jpeg', 1, 0, parentId: 'f')), ('a film', Node('menu2', 'film.mp4', false, 10, 'video/mp4', 1, 0, parentId: 'f')), ('a text', Node('menu3', 'a.txt', false, 1, 'text/plain', 1, 0, parentId: 'f'))]) {
      testWidgets('$name has each choice in one place: at the top, on the bar or in its sheet', (tester) async {
        screen(tester);
        final api = server([]);
        final before = App.current;
        App.current = App(api: api, me: Me('robin', 'root', 1 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
        addTearDown(() => App.current = before);
        await tester.pumpWidget(_app(name == 'a text' ? TextScreen(api: api, node: node) : ImageScreen(api: api, images: [node, _file('beside')])));
        await tester.pump(const Duration(milliseconds: 300));
        // One name for one thing, however it is put.
        const same = {'Remove from favorites': 'Favorite', 'Add to favorites': 'Favorite', 'Open with another app': 'Open with', 'Keep offline': 'Offline'};
        String plain(String s) => same[s] ?? s;
        final places = <List<String>>[
          for (final bar in [find.byType(AppBar), find.byType(ViewerBar)])
            [for (final b in tester.widgetList<IconButton>(find.descendant(of: bar, matching: find.byType(IconButton)))) if (b.tooltip case final tip? when tip != 'More actions') plain(tip)],
        ];
        final top = find.byType(MoreFileActions);
        if (find.descendant(of: top, matching: find.byTooltip('More actions')).evaluate().isNotEmpty) {
          await tester.tap(top);
          await _settle(tester);
          places.add([for (final x in tester.widgetList<Text>(find.descendant(of: find.byWidgetPredicate((w) => w is PopupMenuItem), matching: find.byType(Text)))) plain(x.data!)]);
          await tester.tapAt(const Offset(5, 300));
          await _settle(tester);
        }
        await tester.tap(find.descendant(of: find.byType(ViewerBar), matching: find.byTooltip('More actions')));
        await _settle(tester);
        final sheet = find.byType(BottomSheet);
        places.add([
          for (final a in tester.widgetList<SheetTopAction>(find.descendant(of: sheet, matching: find.byType(SheetTopAction)))) plain(a.label),
          for (final a in tester.widgetList<SheetItem>(find.descendant(of: sheet, matching: find.byType(SheetItem)))) plain(a.label),
          for (final b in tester.widgetList<IconButton>(find.descendant(of: sheet, matching: find.byType(IconButton)))) ?b.tooltip,
        ]);
        final all = [for (final p in places) ...p];
        expect([for (final x in all.toSet()) if (all.where((y) => y == x).length > 1) x], isEmpty, reason: '$places');
        // And nothing got lost.
        for (final item in ['Favorite', 'Share', 'Offline', 'Save as…', 'Open with', 'Add to home screen', 'Show in folder', 'Rename', 'Move to…', 'Copy to…', 'Move to trash', 'Details', if (name != 'a text') ...['Add to album', 'Slideshow', 'Rotate'], if (name == 'a photo') 'Print']) {
          expect(all, contains(item), reason: '$places');
        }
        await tester.pumpWidget(const SizedBox());
        await tester.pump(const Duration(seconds: 1));
      });
    }
  });

  testWidgets('a film\'s More actions begins with four buttons, coloured as chosen (K722, the owner, 2026-12-23)', (tester) async {
    screen(tester);
    SharedPreferences.setMockInitialValues({});
    final all = [videoPip, videoAway, videoInOrder, videoRepeat];
    void off() {
      for (final v in all) {
        v.value = false;
      }
    }

    off();
    addTearDown(off);
    var slides = 0;
    await tester.pumpWidget(_app(Scaffold(body: Align(alignment: Alignment.topRight, child: MoreFileActions(api: server([]), onSlides: () => slides++, node: Node('v', 'film.mp4', false, 1, 'video/mp4', 1, 0))))));
    await tester.tap(find.byTooltip('More actions'));
    await _settle(tester);
    final handle = tester.ensureSemantics();
    bool? on(String label) => tester.getSemantics(find.bySemanticsLabel(label)).flagsCollection.isToggled == Tristate.isTrue;
    // Side by side, above the rest of the menu.
    final tops = {for (final label in ['Small window', 'In the background', 'Play the next', 'Repeat']) tester.getTopLeft(find.byKey(ValueKey('menu-tile-$label'))).dy};
    expect(tops, hasLength(1));
    expect(tops.single, lessThan(tester.getTopLeft(find.text('Slideshow')).dy));
    expect(on('Small window when I leave'), false);
    await tester.tap(find.byKey(const ValueKey('menu-tile-Small window')));
    await _settle(tester);
    expect(videoPip.value, true);
    expect((await SharedPreferences.getInstance()).getBool('video-pip'), true);
    // The menu stays open and the button is coloured, so the change is seen (K909).
    expect(on('Small window when I leave'), true);
    await tester.tap(find.byKey(const ValueKey('menu-tile-In the background')));
    await _settle(tester);
    expect((videoAway.value, (await SharedPreferences.getInstance()).getBool('video-away')), (true, true));
    // The next one or the same again: not both.
    await tester.tap(find.byKey(const ValueKey('menu-tile-Play the next')));
    await _settle(tester);
    expect((on('Play videos one after another'), on('Repeat this video')), (true, false));
    await tester.tap(find.text('Repeat'));
    await _settle(tester);
    expect((on('Play videos one after another'), on('Repeat this video')), (false, true));
    await tester.tapAt(const Offset(5, 500));
    await _settle(tester);
    // Opened again it says the same, and the rest of the menu is there.
    await tester.tap(find.byTooltip('More actions'));
    await _settle(tester);
    expect((on('Small window when I leave'), on('Repeat this video')), (true, true));
    handle.dispose();
    await tester.tap(find.text('Slideshow'));
    await _settle(tester);
    expect(slides, 1);
    // Not on what is not a film.
    await tester.pumpWidget(_app(Scaffold(body: MoreFileActions(api: server([]), node: Node('t', 'a.pdf', false, 1, 'application/pdf', 1, 0)))));
    await tester.tap(find.byTooltip('More actions'));
    await _settle(tester);
    expect(find.byKey(const ValueKey('menu-tile-Small window')), findsNothing);
  });

  // The owner, 2026-12-23: a film that is on the phone alone had no such menu.
  // And for both, what else can be done is behind one button: the top of the picture was crowded.
  testWidgets('what is on the phone alone has one menu at the top: a film\'s with the four buttons, a photo\'s without', (tester) async {
    screen(tester);
    SharedPreferences.setMockInitialValues({});
    videoPip.value = videoAway.value = false;
    addTearDown(() => videoPip.value = videoAway.value = false);
    for (final video in [true, false]) {
      await tester.pumpWidget(_app(ImageScreen(key: ValueKey(video), api: server([]), images: [_phone('77', video: video), _phone('78')], phone: _actions())));
      await _settle(tester);
      final menu = find.byKey(const ValueKey('phone-file-menu'));
      expect(menu, findsOneWidget);
      expect(find.byTooltip('Slideshow'), findsNothing);
      expect(find.byTooltip('Move to locked folder'), findsNothing);
      await tester.tap(menu);
      await _settle(tester);
      expect(find.text('Slideshow'), findsOneWidget);
      expect(find.text('Move to locked folder'), findsOneWidget);
      expect(find.text('Sleep timer'), video ? findsOneWidget : findsNothing);
      if (!video) {
        expect(find.byKey(const ValueKey('menu-tile-In the background')), findsNothing);
        await tester.tapAt(const Offset(5, 500));
        await _settle(tester);
        continue;
      }
      await tester.tap(find.byKey(const ValueKey('menu-tile-In the background')));
      await _settle(tester);
      expect(videoAway.value, true);
      await tester.tapAt(const Offset(5, 500));
      await _settle(tester);
    }
    await tester.pumpWidget(const SizedBox());
    await tester.pump(const Duration(seconds: 1));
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
      await tester.pumpWidget(_app(Scaffold(body: Builder(
        builder: (c) => TextButton(
          onPressed: () => Navigator.push(c, MaterialPageRoute(builder: (_) => Scaffold(body: Center(child: ViewerBar(api: api, node: _file('bin1'), changed: changed))))),
          child: const Text('start'),
        ),
      ))));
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
        expect(seen.where((r) => !const ['GET', 'HEAD'].contains(r.method)).last.url.path, contains(gone));
        expect(at(tester), next);
      }
      await tester.tap(find.byTooltip('Move to trash'));
      await _settle(tester);
      expect(find.byType(ImageScreen), findsNothing);
      expect(seen.where((r) => !const ['GET', 'HEAD'].contains(r.method)), hasLength(3));
    });

    testWidgets('a picture the server keeps stays on screen', (tester) async {
      await pictures(tester, [_file('a'), _file('b')], status: 500);
      await tester.tap(find.byTooltip('Move to trash'));
      await _settle(tester);
      expect(at(tester), 'a.jpg');
      expect(find.text('1 / 2'), findsOneWidget);
    });

    testWidgets('the next one is there before the server has answered; one it keeps comes back', (tester) async {
      final wait = Completer<void>();
      await pictures(tester, [_file('a'), _file('b'), _file('c')], start: 1, status: 500, wait: wait);
      await tester.tap(find.byTooltip('Move to trash'));
      await _settle(tester);
      expect(at(tester), 'c.jpg');
      expect(find.text('2 / 2'), findsOneWidget);
      wait.complete();
      await _settle(tester);
      expect(at(tester), 'b.jpg');
      expect(find.text('2 / 3'), findsOneWidget);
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
      expect(seen.where((r) => !const ['GET', 'HEAD'].contains(r.method)), hasLength(1));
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

    // The owner, 2026-12-23: a photo marked as backed up had three buttons, "Backed up" among them and dead.
    testWidgets('a photo of the phone that is backed up has the bar of the server\'s photos, once the server has named it', (tester) async {
      screen(tester);
      final answer = Completer<Node?>();
      var asked = 0, went = 0;
      PhoneDelete.instance
        ..sdk = (() async => 33)
        ..originals = (nodes) async => {'theirs': '77'};
      await tester.pumpWidget(_app(ImageScreen(api: server([]), images: [_phone('77'), _phone('78')], phone: _actions(
        badge: (p) => p.asset == '77' ? PhotoBadge.backedUp : PhotoBadge.notBackedUp,
        served: (p) {
          asked++;
          expect(p.asset, '77');
          return answer.future;
        },
      ), onChanged: () => went++)));
      await tester.pump(const Duration(milliseconds: 100));
      expect(find.text('Backed up'), findsOneWidget, reason: 'until it has answered');
      answer.complete(_file('theirs'));
      await _settle(tester);
      expect(find.text('Backed up'), findsNothing);
      for (final tip in ['Add to favorites', 'Rotate', 'Share', 'Move to trash']) {
        expect(find.byTooltip(tip), findsOneWidget, reason: tip);
      }
      expect(tester.widget<Icon>(find.descendant(of: find.byTooltip('Move to trash'), matching: find.byType(Icon))).color, const Color(0xFFFF8A80), reason: 'red, as for one on the phone alone');
      await tester.tap(find.byTooltip('Move to trash'));
      await _settle(tester);
      expect(find.byKey(const ValueKey('delete-both')), findsOneWidget, reason: 'it is on both: it is asked from where');
      await tester.tap(find.byKey(const ValueKey('delete-keptbox-only')));
      await _settle(tester);
      expect((asked, went > 0), (1, true));
      expect(find.text('Upload'), findsOneWidget, reason: 'the next one, which is on the phone alone');
    });

    testWidgets('deleted from the phone only, it is the server\'s from then on, and stays on the screen', (tester) async {
      screen(tester);
      final removed = <String>[];
      PhoneDelete.instance
        ..sdk = (() async => 33)
        ..originals = ((_) async => {if (removed.isEmpty) 'theirs': '77'})
        ..read = ((_) async => (sha256: 'a' * 64, size: 10))
        ..release = (() async {})
        ..remove = (assets, _) async {
          removed.addAll(assets);
          return assets.length;
        };
      final api = Api('https://k', token: 't', client: MockClient((r) async => r.url.path.endsWith('/files/compare') ? http.Response('{"items":[{"id":"theirs","state":"same"}]}', 200) : http.Response('{}', 404)));
      await tester.pumpWidget(_app(ImageScreen(api: api, images: [_phone('77'), _phone('78')], phone: _actions(
        badge: (p) => p.asset == '77' ? PhotoBadge.backedUp : PhotoBadge.notBackedUp,
        served: (_) async => _file('theirs'),
      ))));
      await _settle(tester);
      expect(find.byType(NameTitle), findsNothing, reason: 'the phone\'s, so far');
      await tester.tap(find.byTooltip('Move to trash'));
      await _settle(tester);
      await tester.tap(find.byKey(const ValueKey('delete-phone-only')));
      await _settle(tester);
      expect(removed, ['77']);
      expect(at(tester), 'theirs.jpg', reason: 'the file on the phone is no more');
      expect(find.byTooltip('Rotate'), findsOneWidget);
      await tester.pump(const Duration(seconds: 6));
    });

    testWidgets('turned, the phone\'s picture turns, and Save keeps it in KeptBox', (tester) async {
      screen(tester);
      final sent = <http.Request>[];
      final api = Api('https://k', token: 't', client: MockClient((r) async {
        sent.add(r);
        if (r.method == 'POST' && r.url.path.endsWith('/nodes/theirs/edit')) {
          return http.Response(jsonEncode({'id': 'theirs', 'parent_id': 'root', 'name': 'turned.jpg', 'kind': 'file', 'size': 12, 'mime': 'image/jpeg', 'rev': 2, 'mtime': 1}), 200);
        }
        return http.Response('{}', 404);
      }));
      await tester.pumpWidget(_app(ImageScreen(api: api, images: [_phone('77'), _phone('78')], phone: _actions(
        badge: (p) => p.asset == '77' ? PhotoBadge.backedUp : PhotoBadge.notBackedUp,
        served: (_) async => _file('theirs'),
      ))));
      await _settle(tester);
      Iterable<int> turns() => tester.widgetList<RotatedBox>(find.descendant(of: find.byType(PageView), matching: find.byType(RotatedBox))).map((b) => b.quarterTurns);
      expect(turns(), isNot(contains(1)));
      await tester.tap(find.byTooltip('Rotate'));
      await _settle(tester);
      expect(turns(), contains(1), reason: 'the picture on the screen is the phone\'s: it is that one that turns');
      await tester.tap(find.text('Save'));
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 50)));
      await _settle(tester);
      await tester.pump(const Duration(seconds: 6));
      await _settle(tester);
      expect(jsonDecode(sent.firstWhere((r) => r.url.path.endsWith('/edit')).body)['turns'], 1);
      expect(at(tester), 'turned.jpg', reason: 'the server\'s, as it is now');
      expect(turns(), isNot(contains(1)), reason: 'and not turned twice');
    });

    testWidgets('and one whose copy is gone from the server can be uploaded', (tester) async {
      screen(tester);
      var there = true;
      await tester.pumpWidget(_app(ImageScreen(api: server([]), images: [_phone('77')], phone: _actions(
        badge: (_) => there ? PhotoBadge.backedUp : PhotoBadge.notBackedUp,
        served: (_) async {
          there = false;
          return null;
        },
      ))));
      await _settle(tester);
      expect(find.text('Upload'), findsOneWidget);
      expect(find.text('Backed up'), findsNothing);
    });

    // The owner, 2026-12-24: going back from a picture felt slow.
    testWidgets('going back goes at once: mostly gone after three frames, wholly in a tenth of a second', (tester) async {
      screen(tester);
      final api = server([]);
      await tester.pumpWidget(_app(Builder(builder: (c) => Scaffold(body: TextButton(onPressed: () => openFile(c, api, [_file('d1')], _file('d1')), child: const Text('open'))))));
      await tester.tap(find.text('open'));
      await _settle(tester);
      expect(find.byType(ImageScreen), findsOneWidget);
      double seen() => tester.widget<FadeTransition>(find.ancestor(of: find.byType(ImageScreen), matching: find.byType(FadeTransition)).first).opacity.value;
      expect(seen(), 1);
      Navigator.of(tester.element(find.byType(ImageScreen))).pop();
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 48));
      expect(seen(), lessThan(.25));
      await tester.pump(const Duration(milliseconds: 52));
      await tester.pump();
      expect(find.byType(ImageScreen), findsNothing);
    });

    testWidgets('a phone-only viewer stays open when Android denies deletion', (tester) async {
      screen(tester);
      var answered = 0;
      PhoneDelete.instance
        ..sdk = (() async => 33)
        ..remove = (assets, toTrash) async {
          expect(assets, ['77']);
          expect(toTrash, isTrue);
          return ++answered == 1 ? 0 : 1;
        };
      final photo = _phone('77');
      await tester.pumpWidget(_app(Scaffold(body: Builder(builder: (context) => TextButton(
        onPressed: () => Navigator.push(context, MaterialPageRoute(builder: (_) => ImageScreen(
          api: server([]), images: [photo], phone: _actions(delete: (_) => deletePhotos(context, server([]), [], {'phone:77': '77'})),
        ))),
        child: const Text('Open photo'),
      )))));
      await tester.tap(find.text('Open photo'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Delete'));
      await tester.pumpAndSettle();
      expect(find.text('From this phone'), findsNothing);
      expect(find.byType(ImageScreen), findsOneWidget);
      expect(answered, 1);
      await tester.tap(find.text('Delete'));
      await tester.pumpAndSettle();
      expect(find.byType(ImageScreen), findsNothing);
      expect(answered, 2);
    });

    // The owner, 2026-12-22: "I swipe, two or three go, then one does not". What a finger does on a real phone: it
    // jumps far between two frames, comes down again while the page still moves, stops before it is lifted.
    group('pulled down it closes, pulled up it says what it is', () {
      const behind = Key('behind');
      Future<void> open(WidgetTester tester, {List<Node>? images}) async {
        screen(tester);
        await tester.pumpWidget(_app(Builder(builder: (c) => Scaffold(key: behind, body: TextButton(
          onPressed: () => Navigator.of(c).push(PageRouteBuilder<void>(pageBuilder: (_, _, _) => ImageScreen(api: server(<http.Request>[]), images: images ?? [_file('d1'), _file('d2'), _file('d3')], start: 1))),
          child: const Text('open'),
        )))));
        await tester.tap(find.text('open'));
        await _settle(tester);
        expect(find.byKey(behind), findsNothing, reason: 'covered: not drawn');
      }

      Future<TestGesture> pull(WidgetTester tester, List<Offset> steps) async {
        final g = await tester.startGesture(tester.getCenter(find.byType(PageView)));
        for (final s in steps) {
          await g.moveBy(s);
          await tester.pump(const Duration(milliseconds: 16));
        }
        return g;
      }

      List<Offset> down(double by, [int steps = 10]) => [for (var i = 0; i < steps; i++) Offset(0, by / steps)];

      testWidgets('down: the picture goes with the finger, what is behind shows, and it closes', (tester) async {
        await open(tester);
        final before = tester.getCenter(find.byType(PageView));
        final g = await pull(tester, down(200));
        expect(tester.getCenter(find.byType(PageView)).dy, greaterThan(before.dy + 100));
        expect(tester.getRect(find.byType(PageView)).width, lessThan(400), reason: 'smaller');
        expect(find.byKey(behind), findsOneWidget);
        expect(tester.widget<Scaffold>(find.descendant(of: find.byType(MediaFrame), matching: find.byType(Scaffold)).first).backgroundColor!.a, lessThan(.8), reason: 'seen through the black');
        await g.up();
        await _settle(tester);
        expect(find.byType(ImageScreen), findsNothing);
      });

      testWidgets('a short quick one closes it too', (tester) async {
        await open(tester);
        await tester.fling(find.byType(PageView), const Offset(0, 65), 1500);
        await _settle(tester);
        expect(find.byType(ImageScreen), findsNothing);
      });

      testWidgets('a little, or down and up again: it stays, and covers what is behind as before', (tester) async {
        await open(tester);
        final before = tester.getRect(find.byType(PageView));
        for (final steps in [down(60), [...down(200), ...down(-150)]]) {
          final g = await pull(tester, steps);
          await tester.pump(const Duration(milliseconds: 300)); // no throw
          await g.up();
          await _settle(tester);
          expect(find.byType(ImageScreen), findsOneWidget);
          expect(tester.getRect(find.byType(PageView)), before);
          expect(find.byKey(behind), findsNothing);
        }
      });

      testWidgets('taken away in the middle of it: as before', (tester) async {
        await open(tester);
        final g = await pull(tester, down(200));
        await g.cancel();
        await _settle(tester);
        expect(find.byType(ImageScreen), findsOneWidget);
        expect(find.byKey(behind), findsNothing);
      });

      testWidgets('up: what the photo is', (tester) async {
        await open(tester);
        final g = await pull(tester, down(-120));
        await g.up();
        await _settle(tester);
        expect(find.byType(ImageScreen), findsOneWidget);
        expect(find.text('d2.jpg'), findsWidgets);
        expect(find.byType(BottomSheet), findsOneWidget);
      });

      testWidgets('zoomed, a finger moves the picture; two fingers never close it', (tester) async {
        await open(tester);
        tester.state<ZoomBoxState>(find.byType(ZoomBox).first).doubleTap(const Offset(200, 100));
        await tester.pump();
        final g = await pull(tester, down(250));
        await g.up();
        await _settle(tester);
        expect(find.byType(ImageScreen), findsOneWidget);
        tester.state<ZoomBoxState>(find.byType(ZoomBox).first).doubleTap(const Offset(200, 100));
        await tester.pump();
        final c = tester.getCenter(find.byType(PageView));
        final a = await tester.startGesture(c - const Offset(30, 0)), b = await tester.startGesture(c + const Offset(30, 0));
        for (var i = 0; i < 10; i++) {
          await a.moveBy(const Offset(0, 25));
          await b.moveBy(const Offset(0, 25));
          await tester.pump(const Duration(milliseconds: 16));
        }
        await a.up();
        await b.up();
        await _settle(tester);
        expect(find.byType(ImageScreen), findsOneWidget);
      });
    });

    group('slideshow', () {
      final awake = <Object?>[];
      Future<void> start(WidgetTester tester, {List<Node>? images, int at = 0}) async {
        screen(tester);
        awake.clear();
        TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(platform, (call) async {
          if (call.method == 'keepAwake') awake.add(call.arguments);
          return null;
        });
        addTearDown(() => TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(platform, null));
        await tester.pumpWidget(_app(ImageScreen(api: server(<http.Request>[]), images: images ?? [_file('s1'), _file('s2'), _file('s3')], start: at)));
        await _settle(tester);
        await tester.tap(find.byType(MoreFileActions).first);
        await _settle(tester);
        await tester.tap(find.text('Slideshow'));
        await _settle(tester);
      }

      int at(WidgetTester tester) => tester.widget<PageView>(find.byType(PageView)).controller!.page!.round();
      bool bars(WidgetTester tester) => tester.state<MediaFrameState>(find.byType(MediaFrame)).shown;

      testWidgets('goes on by itself, round to the first, without the bars and with the screen on', (tester) async {
        await start(tester, at: 1);
        expect((at(tester), bars(tester)), (1, false));
        expect(awake, [true]);
        await tester.pump(ImageScreen.slideTime);
        await _settle(tester);
        expect(at(tester), 2);
        await tester.pump(ImageScreen.slideTime);
        await _settle(tester);
        expect(at(tester), 0);
      });

      testWidgets('a tap ends it, and so does leaving', (tester) async {
        await start(tester);
        await tester.tapAt(tester.getCenter(find.byType(PageView)));
        await _settle(tester);
        expect((bars(tester), awake.join()), (true, 'truefalse'));
        await tester.pump(ImageScreen.slideTime * 3);
        await _settle(tester);
        expect(at(tester), 0);
        await tester.tap(find.byType(MoreFileActions).first);
        await _settle(tester);
        await tester.tap(find.text('Slideshow'));
        await _settle(tester);
        await tester.pumpWidget(const SizedBox());
        expect(awake, [true, false, true, false]);
      });

      testWidgets('pulled up for the details, it stays at that photo', (tester) async {
        await start(tester);
        final g = await tester.startGesture(tester.getCenter(find.byType(PageView)));
        for (var i = 0; i < 10; i++) {
          await g.moveBy(const Offset(0, -12));
          await tester.pump(const Duration(milliseconds: 16));
        }
        await g.up();
        await _settle(tester);
        expect(find.byType(BottomSheet), findsOneWidget);
        await tester.pump(ImageScreen.slideTime * 3);
        await _settle(tester);
        expect(at(tester), 0);
      });

      testWidgets('a zoomed picture stays until it is as it was; a swipe gives the next its whole time', (tester) async {
        await start(tester);
        tester.state<ZoomBoxState>(find.byType(ZoomBox).first).doubleTap(const Offset(200, 100));
        await tester.pump(ImageScreen.slideTime * 3);
        await _settle(tester);
        expect(at(tester), 0);
        tester.state<ZoomBoxState>(find.byType(ZoomBox).first).doubleTap(const Offset(200, 100));
        await tester.pump(ImageScreen.slideTime - const Duration(seconds: 2));
        await tester.fling(find.byType(PageView), const Offset(-200, 0), 1500);
        await _settle(tester); // 1.2 s of its own
        expect(at(tester), 1);
        await tester.pump(ImageScreen.slideTime - const Duration(milliseconds: 1900));
        expect(at(tester), 1, reason: 'not the rest of the one before');
        await tester.pump(const Duration(seconds: 1));
        await _settle(tester);
        expect(at(tester), 2);
      });

      testWidgets('one photo alone has none', (tester) async {
        screen(tester);
        await tester.pumpWidget(_app(ImageScreen(api: server(<http.Request>[]), images: [_file('s1')])));
        await _settle(tester);
        await tester.tap(find.byType(MoreFileActions).first);
        await _settle(tester);
        expect(find.text('Slideshow'), findsNothing);
      });
    });

    group('every swipe turns the page', () {
      late double width;
      Future<void> open(WidgetTester tester, {int start = 2, int many = 9}) async {
        screen(tester);
        await tester.pumpWidget(_app(ImageScreen(api: server(<http.Request>[]), images: [for (var i = 1; i <= many; i++) _file('w$i')], start: start)));
        await _settle(tester);
        width = tester.getSize(find.byType(PageView)).width;
      }

      int at(WidgetTester tester) => tester.widget<PageView>(find.byType(PageView)).controller!.page!.round();
      // [steps]: how far the finger is seen to go each time, a frame apart.
      Future<void> swipe(WidgetTester tester, List<Offset> steps, {Duration rest = Duration.zero}) async {
        final g = await tester.createGesture();
        await g.down(tester.getCenter(find.byType(PageView)), timeStamp: tester.binding.clock.now().difference(DateTime(2015)));
        for (final s in steps) {
          await tester.pump(const Duration(milliseconds: 16));
          await g.moveBy(s, timeStamp: tester.binding.clock.now().difference(DateTime(2015)));
        }
        if (rest > Duration.zero) {
          await tester.pump(rest);
          await g.moveBy(Offset.zero, timeStamp: tester.binding.clock.now().difference(DateTime(2015)));
        }
        await g.up(timeStamp: tester.binding.clock.now().difference(DateTime(2015)));
      }

      testWidgets('a quick one, far from one frame to the next, and one in an arc', (tester) async {
        await open(tester);
        await swipe(tester, const [Offset(-60, 4), Offset(-60, 4)]);
        await _settle(tester);
        expect(at(tester), 3);
        await swipe(tester, const [Offset(-9, 25), Offset(-12, 20), Offset(-40, 5), Offset(-40, 0)]);
        await _settle(tester);
        expect(at(tester), 4);
        await swipe(tester, const [Offset(70, -10), Offset(70, -10)]);
        await _settle(tester);
        expect(at(tester), 3);
        await swipe(tester, const [Offset(-70, 0)]); // short, and all of it in one frame
        await _settle(tester);
        expect(at(tester), 4);
      });

      testWidgets('one after the other, faster than a page comes to rest', (tester) async {
        await open(tester);
        for (var i = 0; i < 4; i++) {
          await swipe(tester, const [Offset(-20, 0), Offset(-25, 0), Offset(-25, 0)]);
          await tester.pump(const Duration(milliseconds: 40));
        }
        await _settle(tester);
        expect(at(tester), 6);
        await swipe(tester, const [Offset(-20, 0), Offset(-25, 0), Offset(-25, 0)]);
        await tester.pump(const Duration(milliseconds: 40));
        await swipe(tester, const [Offset(20, 0), Offset(25, 0), Offset(25, 0)]);
        await _settle(tester);
        expect(at(tester), 6, reason: 'on and back');
      });

      testWidgets('nine as fast as the frames come; the page may lag far behind', (tester) async {
        await open(tester, many: 14);
        for (var i = 0; i < 9; i++) {
          await swipe(tester, const [Offset(-30, 0), Offset(-45, 0)]);
          await tester.pump(const Duration(milliseconds: 16));
        }
        await _settle(tester);
        expect(at(tester), 11);
      });

      testWidgets('one leaves and the next comes down in the same late frame', (tester) async {
        await open(tester);
        final c = tester.getCenter(find.byType(PageView));
        var ms = 1000;
        List<PointerEvent> finger(int id) => [
              PointerDownEvent(pointer: id, position: c, timeStamp: Duration(milliseconds: ms += 30)),
              for (var i = 1; i <= 3; i++) PointerMoveEvent(pointer: id, position: c - Offset(30.0 * i, 0), delta: const Offset(-30, 0), timeStamp: Duration(milliseconds: ms += 10)),
              PointerUpEvent(pointer: id, position: c - const Offset(90, 0), timeStamp: Duration(milliseconds: ms += 5)),
            ];
        final all = [...finger(71), ...finger(72)];
        all.take(6).forEach(tester.binding.handlePointerEvent); // the first, whole, and the second's touch
        await tester.pump(const Duration(milliseconds: 16));
        all.skip(6).forEach(tester.binding.handlePointerEvent);
        await _settle(tester);
        expect(at(tester), 4);
      });

      testWidgets('a slow one that stops before the finger leaves needs a quarter of the way, not half', (tester) async {
        await open(tester);
        await swipe(tester, [for (var i = 0; i < 10; i++) Offset(-width * .3 / 10, 0)], rest: const Duration(milliseconds: 300));
        await _settle(tester);
        expect(at(tester), 3);
        await swipe(tester, [for (var i = 0; i < 10; i++) Offset(-width * .12 / 10, 0)], rest: const Duration(milliseconds: 300));
        await _settle(tester);
        expect(at(tester), 3, reason: 'hardly moved');
        await swipe(tester, [...[for (var i = 0; i < 10; i++) Offset(-width * .05, 0)], const Offset(60, 0), const Offset(60, 0)]);
        await _settle(tester);
        expect(at(tester), 3, reason: 'thrown back: it stays');
      });

      testWidgets('a tap while the page moves does not take it back', (tester) async {
        await open(tester);
        await swipe(tester, const [Offset(-20, 0), Offset(-25, 0), Offset(-25, 0)]);
        await tester.pump(const Duration(milliseconds: 40));
        await tester.pump(const Duration(milliseconds: 20));
        await tester.tapAt(tester.getCenter(find.byType(PageView)));
        await _settle(tester);
        expect(at(tester), 3);
      });

      testWidgets('two fingers that hardly moved apart do not hold it; zoomed, it turns at the edge alone', (tester) async {
        await open(tester);
        final box = tester.state<ZoomBoxState>(find.byType(ZoomBox).first);
        box.view.value = Matrix4.diagonal3Values(1.04, 1.04, 1);
        await tester.pump();
        await swipe(tester, const [Offset(-60, 4), Offset(-60, 4)]);
        await _settle(tester);
        expect(at(tester), 3);

        final next = tester.state<ZoomBoxState>(find.byType(ZoomBox).first)..doubleTap(Offset(width / 2, 100));
        await _settle(tester);
        await swipe(tester, const [Offset(-40, 0), Offset(-40, 0), Offset(-10, 0)]);
        await _settle(tester);
        expect((at(tester), next.zoomed), (3, true), reason: 'it goes over the picture');
        next.view.value = Matrix4.identity()..setTranslationRaw(-width * 1.5, -100, 0)..multiply(Matrix4.diagonal3Values(2.5, 2.5, 1));
        await tester.pump();
        await swipe(tester, const [Offset(-40, 0), Offset(-60, 0), Offset(-60, 0)]);
        await _settle(tester);
        expect(at(tester), 4);
      });

      testWidgets('two fingers still zoom', (tester) async {
        await open(tester);
        final c = tester.getCenter(find.byType(PageView));
        final a = await tester.startGesture(c - const Offset(30, 0)), b = await tester.startGesture(c + const Offset(30, 0));
        for (var i = 0; i < 6; i++) {
          await a.moveBy(const Offset(-12, 0));
          await b.moveBy(const Offset(12, 0));
          await tester.pump(const Duration(milliseconds: 16));
        }
        await a.up();
        await b.up();
        await _settle(tester);
        expect((at(tester), tester.state<ZoomBoxState>(find.byType(ZoomBox).first).zoomed), (2, true));
      });
    });

    // The owner, 2026-12-22: from a photo of the phone a swipe went nowhere, and from one of the server past them.
    testWidgets('photos of the phone and of the server are swiped through as they lie, each with its own bar', (tester) async {
      screen(tester);
      final seen = <http.Request>[], went = <String>[], pictures = <String>{};
      final was = thumbnailOf;
      thumbnailOf = (api, node, size) {
        pictures.add(node.id);
        return MemoryImage(base64.decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=='));
      };
      addTearDown(() => thumbnailOf = was);
      final live = ValueNotifier<List<Node>>([_file('a'), _phone('77'), _phone('78'), _file('b')]);
      await tester.pumpWidget(_app(ImageScreen(api: server(seen), images: live.value, start: 1, following: live, phone: _actions(
        delete: (p) async {
          went.add(p.asset);
          return true;
        },
        tile: (n) => n.id == 's78' ? 'phone:78' : n.id,
      ))));
      await _settle(tester);
      Future<void> swipe(double dx) async {
        await tester.fling(find.byType(PageView), Offset(dx, 0), 1000);
        await _settle(tester);
      }

      expect(find.text('p77.jpg'), findsWidgets);
      expect(find.text('2 / 4'), findsOneWidget);
      expect(find.byType(ViewerBar), findsNothing);
      expect(find.text('Upload'), findsOneWidget);
      await swipe(300);
      expect(find.text('a.jpg'), findsWidgets);
      expect((find.byType(ViewerBar).evaluate().length, find.text('Upload').evaluate().length), (1, 0));
      await swipe(-300);
      await tester.tap(find.text('Upload'));
      await _settle(tester);
      expect((find.text('Upload').evaluate().length, find.byIcon(LucideIcons.cloudCheck).evaluate().length), (0, 1));
      await swipe(-300);
      expect(find.text('p78.jpg'), findsWidgets);
      expect((find.text('Upload').evaluate().length, find.byIcon(LucideIcons.cloudCheck).evaluate().length), (1, 0), reason: 'the bar of this one, not of the one before');

      // The server's copy of it takes its place in the list: nothing moves under the one who looks.
      live.value = [_file('new'), _file('a'), _phone('77'), _file('s78'), _file('b')];
      await _settle(tester);
      expect((find.text('p78.jpg').evaluate().isNotEmpty, find.text('4 / 5').evaluate().length), (true, 1));
      await tester.tap(find.text('Delete'));
      await _settle(tester);
      expect(went, ['78']);
      expect(find.text('b.jpg'), findsWidgets, reason: 'on to the next one');
      expect(pictures, {'a', 'b'}, reason: 'nor for a picture, ahead of time either');
      expect(seen.where((r) => r.url.toString().contains('phone')), isEmpty, reason: 'the server knows nothing of an id of the phone');
      await tester.pumpWidget(const SizedBox());
    });

    // Old Turkish notes and subtitles are often written in Windows-1254: the page turned for ever.
    testWidgets('a text on the phone in other letters than UTF-8 is shown, and one that is not there said', (tester) async {
      screen(tester);
      final place = Directory.systemTemp.createTempSync('texts'), note = File('${place.path}/not.txt')..writeAsBytesSync([...'Al'.codeUnits, 0xfd, ...' ekmek'.codeUnits]);
      addTearDown(() => place.deleteSync(recursive: true));
      Future<void> show(File f) async {
        await tester.runAsync(() async {
          await tester.pumpWidget(_app(LocalViewer(key: ValueKey(f.path), file: f, name: 'not.txt', kind: Kind.text)));
          for (var i = 0; i < 10; i++) {
            await Future<void>.delayed(const Duration(milliseconds: 10));
            await tester.pump(const Duration(milliseconds: 100));
          }
        });
      }

      await show(note);
      expect(tester.widget<SelectableText>(find.byType(SelectableText)).data, 'Al\uFFFD ekmek');
      await show(File('${place.path}/gone.txt'));
      expect(find.byType(CircularProgressIndicator), findsNothing);
      expect(find.text('No preview available'), findsOneWidget);
      // A log of a gigabyte does not come into memory whole.
      final log = File('${place.path}/log.txt')..writeAsBytesSync(List.filled((4 << 20) + 5, 0x0a));
      final (:text, :truncated, bom: _) = (await tester.runAsync(() => textIn(log)))!;
      expect((text.length, truncated), (4 << 20, true));
    });

    testWidgets('a picture on the phone that cannot be drawn is said, on its own and out of an archive', (tester) async {
      screen(tester);
      await tester.runAsync(() async {
        await tester.pumpWidget(_app(LocalViewer(file: File('/nowhere.jpg'), name: 'k.jpg', kind: Kind.image)));
        for (var i = 0; i < 10; i++) {
          await Future<void>.delayed(const Duration(milliseconds: 10));
          await tester.pump(const Duration(milliseconds: 100));
        }
      });
      expect(tester.takeException(), isNull);
      expect(find.text('Cannot show this picture'), findsOneWidget);
      await tester.runAsync(() async {
        await tester.pumpWidget(_app(ArchiveScreen(api: server([], body: {'entries': [{'path': 'in/a.jpg', 'size': 5}]}), node: _file('z'))));
        await Future<void>.delayed(const Duration(milliseconds: 20));
        await tester.pump();
        await tester.tap(find.text('in/a.jpg'));
        for (var i = 0; i < 10; i++) {
          await Future<void>.delayed(const Duration(milliseconds: 10));
          await tester.pump(const Duration(milliseconds: 100));
        }
      });
      expect(tester.takeException(), isNull);
      expect(find.text('Cannot show this picture'), findsOneWidget);
    });

    // What the reader of PDFs draws by itself is a blue page for programmers, with the stack trace on it.
    testWidgets('a PDF that does not open says so in the app\'s words, and one with a password asks for it', (tester) async {
      screen(tester);
      Object wrong = const PdfException('Failed to load PDF document FPDF_ERR_FORMAT.');
      var tries = 0;
      final asked = <String?>[];
      Future<PdfDocument> load(PdfPasswordProvider password) async {
        tries++;
        await Future<void>.delayed(const Duration(milliseconds: 1)); // the file is opened first
        if (wrong is PdfPasswordException) {
          for (String? said = ''; said != null;) {
            asked.add(said = await password());
          }
        }
        throw wrong;
      }

      Future<void> show(Api api) => tester.pumpWidget(_app(PdfScreen(key: UniqueKey(), name: 'a.pdf', api: api, node: _file('p'), viewer: (c, p, password) => _Reader(PdfDocumentRefByLoader((_) => load(password), key: PdfDocumentRefKey('a', [UniqueKey()])), p))));
      await show(server([]));
      await _settle(tester);
      expect(find.text('No preview available'), findsOneWidget);
      expect(find.textContaining('FPDF_ERR'), findsNothing);
      expect(find.textContaining('errorBannerBuilder', findRichText: true), findsNothing);
      await tester.tap(find.text('Try again'));
      await _settle(tester);
      expect(tries, 2);
      wrong = const PdfPasswordException('No password supplied by PasswordProvider.');
      await show(server([]));
      await _settle(tester);
      expect(find.text('This PDF is protected with a password'), findsOneWidget);
      expect(find.text('Wrong password'), findsNothing);
      await tester.enterText(find.byType(TextField), '1234');
      await tester.tap(find.text('Open'));
      await _settle(tester);
      expect(find.text('Wrong password'), findsOneWidget, reason: 'asked again: it was not that');
      await tester.tap(find.text('Cancel'));
      await _settle(tester);
      expect(asked, ['1234', null]);
      expect(find.text('This PDF is protected with a password'), findsOneWidget, reason: 'the page says it now');
      await tester.tap(find.text('Open'));
      await _settle(tester);
      expect(find.byType(TextField), findsOneWidget);
      expect(find.text('Wrong password'), findsNothing, reason: 'asked anew');
      await tester.tap(find.text('Cancel'));
      await _settle(tester);
      await tester.pumpWidget(const SizedBox());
      await tester.pump(const Duration(seconds: 1));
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

    // The owner, 2026-12-21: Share, Upload, Delete from the left; the locked folder at the top right.
    testWidgets('a photo of this phone alone: its bar in order, and Share hands over the gallery\'s own address', (tester) async {
      final sent = <Map>[];
      final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
      messenger.setMockMethodCallHandler(platform, (call) async {
        if (call.method == 'shareTargets') return [{'label': 'Mail', 'target': 'mail/Send', 'icon': null}];
        if (call.method == 'shareFiles') sent.add(call.arguments as Map);
        return null;
      });
      addTearDown(() => messenger.setMockMethodCallHandler(platform, null));
      for (final video in [false, true]) {
        final did = <String>[];
        screen(tester);
        await tester.pumpWidget(const SizedBox());
        await tester.pumpWidget(_app(ImageScreen(api: server([]), images: [_phone('77', video: video)], phone: _actions(
          lock: (_) async {
            did.add('lock');
            return false;
          },
        ))));
        await tester.pump(const Duration(milliseconds: 100));
        final at = [for (final word in ['Share', 'Upload', 'Delete']) tester.getCenter(find.text(word))];
        expect((at[0].dx < at[1].dx, at[1].dx < at[2].dx), (true, true));
        expect({for (final p in at) p.dy}, hasLength(1));
        expect(at[1].dx, closeTo(size.width / 2, 1), reason: 'Upload in the middle');
        final more = tester.getCenter(find.byTooltip('More actions'));
        expect((more.dx > tester.getCenter(find.byTooltip('Details')).dx, more.dy < 100), (true, true), reason: 'top right');
        await tester.tap(find.byTooltip('More actions'));
        await _settle(tester);
        await tester.tap(find.text('Move to locked folder'));
        await _settle(tester);
        expect(did, ['lock']);
        await tester.tap(find.text('Share'));
        await _settle(tester);
        await tester.tap(find.text('Mail'));
        await _settle(tester);
        expect(sent.removeLast()['items'], ['content://media/external/${video ? 'video' : 'images'}/media/77'], reason: 'Android refuses a path that is not the app\'s own');
      }
    });

    testWidgets('closes at once, and says so when the server keeps the file', (tester) async {
      var told = 0;
      await open(tester, server([], status: 500), () => told++);
      expect(told, 0, reason: 'the list behind has it still');
      expect(find.byType(ViewerBar), findsNothing);
      expect(find.byType(SnackBar), findsOneWidget);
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

  testWidgets('tabs have a quiet ripple when pressed in both themes', (tester) async {
    for (final (kb, brightness, splash, highlight) in [
      (KB.light, Brightness.light, .08, .05),
      (KB.dark, Brightness.dark, .10, .06),
    ]) {
      await tester.pumpWidget(MaterialApp(
        theme: themeOf(kb, brightness),
        home: DefaultTabController(length: 2, child: Scaffold(
          appBar: AppBar(bottom: const TabBar(tabs: [Tab(text: 'Links'), Tab(text: 'People')])),
          body: const TabBarView(children: [SizedBox(), SizedBox()]),
        )),
      ));
      await tester.pumpAndSettle();
      final theme = Theme.of(tester.element(find.byType(TabBar)));
      expect(theme.splashFactory, InkRipple.splashFactory); // (2026-12-20, the owner)
      expect(theme.splashColor, kb.text.withValues(alpha: splash)); // (2026-12-20, the owner)
      expect(theme.highlightColor, kb.text.withValues(alpha: highlight)); // (2026-12-20, the owner)
      final overlay = theme.tabBarTheme.overlayColor!;
      for (final states in [{WidgetState.pressed}, {WidgetState.selected, WidgetState.pressed}]) {
        expect(overlay.resolve(states), theme.splashColor, reason: '$states'); // (2026-12-20, the owner)
      }
      for (final states in [{WidgetState.hovered}, {WidgetState.focused}]) {
        expect(overlay.resolve(states), Colors.transparent, reason: '$states');
      }
    }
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
      expect(find.text('Send'), findsNothing);
      for (final item in ['Open with', 'Rename', 'Move to trash']) {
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

    testWidgets('an iPhone: nothing for its home screen, and what is saved is in the Files app', (tester) async {
      onIOS = true;
      addTearDown(() => onIOS = false);
      expect(savedIn.said, contains('Files app'));
      await open(tester, Node('d7', 'Holidays', true, 0, null, 1, 0));
      expect(find.text('Rename'), findsOneWidget);
      expect(find.text('Add to home screen'), findsNothing);
      onIOS = false;
      expect(savedIn.said, contains('Downloads/KeptBox'));
    });

    test('an iPhone: asked with Face ID, and what leaves its photos stays in Recently Deleted', () {
      addTearDown(() => onIOS = false);
      for (final ios in [true, false]) {
        onIOS = ios;
        final w = phoneWords;
        for (final s in [w.lockWhen, w.askFinger, w.askLock, w.useFinger, w.vaultOpens, w.askedOnce]) {
          expect(s.contains('Face ID'), ios, reason: s);
          expect(s.toLowerCase().contains('fingerprint'), !ios, reason: s);
        }
        for (final s in [w.galleryLeaves, w.leavesGallery]) {
          expect(s.contains('Recently Deleted'), ios, reason: s);
        }
        for (final s in [w.galleryLeaves, w.leavesGallery, w.bothTrashes, w.noLock]) {
          expect(s.contains('Android'), !ios && s != w.noLock, reason: s);
        }
      }
      expect(deviceName('KeptBox iOS (iPhone 17; iOS 26.3)'), 'iPhone 17 · iOS 26.3');
      expect(deviceName('KeptBox Android (Xiaomi 21081111RG; Android 11)'), 'Xiaomi 21081111RG · Android 11');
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

    testWidgets('leaves the trash to the screen behind', (tester) async {
      var asked = 0;
      await open(tester, _file('sheet2'), trash: () async => asked++);
      await tester.tap(find.text('Move to trash'));
      await _settle(tester);
      expect(asked, 1);
    });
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
      expect(find.text('Link'), findsOneWidget);
      await tester.tap(find.text('Link'));
      await _settle(tester);
    }

    final folder = Node('dir1', 'Family', true, 0, null, 1, 0);
    Iterable<String> sent(List<http.Request> seen, String end) => seen.where((r) => r.method == 'POST' && r.url.path.endsWith(end)).map((r) => jsonDecode(r.body)['username'] as String);
    Finder box() => find.widgetWithText(TextField, 'Name or username');
    // Which of the three a folder's link allows, on the link page.
    String allowed(WidgetTester tester) {
      final row = find.ancestor(of: find.byIcon(LucideIcons.circleCheckBig), matching: find.byType(InkWell)).first;
      return tester.widget<Text>(find.descendant(of: row, matching: find.byType(Text)).first).data!;
    }
    Future<void> peopleOf(WidgetTester tester, Api api, Node n) async {
      screen(tester);
      tester.view.physicalSize = const Size(420, 1200);
      await tester.pumpWidget(_app(Scaffold(body: Builder(builder: (c) => TextButton(onPressed: () => shareSheet(c, api, n), child: const Text('start'))))));
      await tester.tap(find.text('start'));
      await _settle(tester);
      await tester.tap(find.text('People'));
      await _settle(tester);
    }

    testWidgets('the switches change only the chosen public link and revocation needs confirmation', (tester) async {
      final seen = <http.Request>[];
      final api = Api('https://k', token: 't', client: MockClient((r) async {
        seen.add(r);
        if (r.method == 'GET') {
          return http.Response(jsonEncode({'items': [
            {'id': 'personal', 'node_id': 's', 'recipient': 'ali', 'url': '/s/private'},
            {'id': 'other', 'items': ['other', 'secret'], 'url': '/s/other'},
          ]}), 200);
        }
        if (r.method == 'POST') return http.Response('{"id":"new","url":"/s/abc","allow_download":true}', 201);
        return http.Response('{}', 200);
      }));
      // From Share, Link makes the link at once when none is live (the owner, 2026-12-20): ali's own link and one
      // for other items are not it.
      await sheet(tester, api, _file('s'));
      expect(find.text('ali'), findsNothing, reason: 'people are on their own page');
      Future<void> tap(String label) async {
        await tester.ensureVisible(find.text(label));
        await tester.tap(find.text(label));
        await _settle(tester);
      }

      expect(seen.where((r) => r.method == 'POST').single.url.path, '/api/v1/nodes/s/links');
      expect(jsonDecode(seen.last.body), {'allow_download': true, 'allow_upload': false});
      expect(find.text('https://k/s/abc'), findsOneWidget);
      expect(find.text('Copy'), findsOneWidget);
      expect(find.text('Share'), findsOneWidget);
      expect(find.text('Upload only'), findsNothing, reason: 'a file takes no uploads');
      await tap('Require password');
      await tester.enterText(find.widgetWithText(TextField, 'Password'), 'abc');
      await tap('Save');
      expect(seen.where((r) => r.method == 'PATCH'), isEmpty);
      expect(find.text('At least 4 characters'), findsOneWidget);
      await tap('Require password');
      await tester.enterText(find.widgetWithText(TextField, 'Password'), 'abcd');
      await tap('Save');
      expect(jsonDecode(seen.last.body), {'password': 'abcd'});
      await tap('Require password');
      expect(jsonDecode(seen.last.body), {'password': ''});
      await tap('7 days');
      final week = DateTime.fromMillisecondsSinceEpoch(jsonDecode(seen.last.body)['expires_at']);
      expect(week.difference(DateTime.now()).inHours, inInclusiveRange(7 * 24 - 1, 7 * 24));
      await tap('Never');
      expect(jsonDecode(seen.last.body), {'expires_at': null});
      // How often it may be downloaded, and a name to tell it by: on this page as well (the owner, 2026-12-26).
      expect(find.text('No limit'), findsOneWidget);
      await tap('Download limit');
      await tester.enterText(find.widgetWithText(TextField, 'Download limit'), '0');
      await tap('Save');
      expect(jsonDecode(seen.last.body), {'expires_at': null}, reason: 'nothing sent that is no number of downloads');
      await tap('Download limit');
      await tester.enterText(find.widgetWithText(TextField, 'Download limit'), '5');
      await tap('Save');
      expect(jsonDecode(seen.last.body), {'max_downloads': 5});
      expect(find.text('0 of 5 downloads'), findsOneWidget);
      await tap('Download limit');
      await tester.enterText(find.widgetWithText(TextField, 'Download limit'), '');
      await tap('Save');
      expect(jsonDecode(seen.last.body), {'max_downloads': null});
      await tap('Name');
      await tester.enterText(find.widgetWithText(TextField, 'Name'), 'For Ali');
      await tap('Save');
      expect(jsonDecode(seen.last.body), {'name': 'For Ali'});
      expect(find.text('For Ali'), findsWidgets);
      expect(seen.where((r) => r.method == 'PATCH').map((r) => r.url.path), List.filled(7, '/api/v1/links/new'));
      await tap('Turn off link');
      expect(find.text('Turn off this link?'), findsOneWidget);
      await tap('Cancel');
      expect(seen.where((r) => r.method == 'DELETE'), isEmpty);
      await tap('Turn off link');
      await tap('Turn off');
      expect(seen.singleWhere((r) => r.method == 'DELETE').url.path, '/api/v1/links/new');
      expect(find.text('https://k/s/abc'), findsNothing);
      expect(find.text('Create link'), findsOneWidget, reason: 'not made again by itself');
      expect(seen.where((r) => r.method == 'POST'), hasLength(1));
    });

    testWidgets('People has who has it, and taking their access away', (tester) async {
      final seen = <http.Request>[];
      final api = Api('https://k', token: 't', client: MockClient((r) async {
        seen.add(r);
        if (r.method == 'GET') return http.Response(jsonEncode({'items': [{'id': 'personal', 'node_id': 's', 'recipient': 'ali', 'url': '/s/private'}]}), 200);
        return http.Response('{}', 200);
      }));
      await peopleOf(tester, api, _file('s'));
      expect(find.text('Share with people'), findsOneWidget);
      expect(find.text('Who has it'), findsOneWidget);
      expect(find.textContaining('/s/'), findsNothing, reason: 'no link here: that is the link page');
      await tester.tap(find.text('ali'));
      await _settle(tester);
      await tester.tap(find.text("Take away ali's access"));
      await _settle(tester);
      expect(seen.lastWhere((r) => r.method == 'DELETE').url.path, '/api/v1/links/personal');
      expect(seen.where((r) => r.method == 'POST'), isEmpty, reason: 'People makes no link');
    });

    testWidgets('a vault link keeps its fragment on the phone and offers no account invite', (tester) async {
      screen(tester);
      tester.view.physicalSize = const Size(420, 1200);
      final seen = <http.Request>[];
      final api = routes(seen);
      await tester.pumpWidget(_app(Scaffold(body: Builder(builder: (c) => TextButton(
        onPressed: () => linkPage(c, api, [_file('vault')], fragment: 'key', thumbnail: const Icon(Icons.lock)),
        child: const Text('start'),
      )))));
      await tester.tap(find.text('start'));
      await _settle(tester);
      expect(seen.where((r) => r.method == 'POST'), isEmpty, reason: 'not from Share: nothing made by itself');
      await tester.tap(find.text('Create link'));
      await _settle(tester);
      expect(find.text('https://k/s/tok#key'), findsOneWidget);
      expect(find.text('Invited'), findsNothing);
      expect(seen.any((r) => r.body.contains('key') || r.url.toString().contains('key')), isFalse);
    });

    testWidgets('a rejected download change leaves the existing upload link private', (tester) async {
      final requests = <http.Request>[];
      final api = Api('https://k', client: MockClient((r) async {
        requests.add(r);
        if (r.method == 'PATCH') return http.Response('{"error":{"code":"bad_request","message":"Denied"}}', 400);
        if (r.url.path.endsWith('/members')) return http.Response('{"items":[]}', 200);
        return http.Response('{"items":[{"id":"drop","node_id":"dir1","url":"/s/drop","allow_download":false,"allow_upload":true}]}', 200);
      }));
      await sheet(tester, api, folder);
      await tester.tap(find.text('View and upload'));
      await _settle(tester);
      expect(find.text('Anyone with this link will be able to see and download what is in the folder.'), findsOneWidget);
      expect(requests.where((r) => r.method == 'PATCH'), isEmpty);
      await tester.tap(find.text('Cancel'));
      await _settle(tester);
      expect(requests.where((r) => r.method == 'PATCH'), isEmpty);
      await tester.tap(find.text('View and upload'));
      await _settle(tester);
      await tester.tap(find.widgetWithText(TextButton, 'Allow downloading'));
      await _settle(tester);
      expect(requests.last.url.path, '/api/v1/links/drop');
      expect(jsonDecode(requests.last.body), {'allow_download': true});
      expect(find.text('Denied'), findsOneWidget);
      expect(allowed(tester), 'Upload only', reason: 'as it was');
      expect(requests.where((r) => r.method == 'POST'), isEmpty, reason: 'a live link is there: none made');
    });

    testWidgets('all matching links are shown and revoking one leaves the other enabled', (tester) async {
      final direct = {'id': 'one', 'node_id': 's', 'name': 'Family', 'url': '/s/one', 'allow_download': true};
      final several = {'id': 'set', 'node_id': 'a', 'items': ['a', 'b', 's'], 'url': '/s/set', 'allow_download': true};
      final revoked = <String>[];
      final api = Api('https://k', client: MockClient((r) async {
        if (r.method == 'DELETE') revoked.add(r.url.pathSegments.last);
        if (r.url.path == '/api/v1/links') {
          expect(r.method, 'GET', reason: 'a second link must never be created by the switch');
          return http.Response(jsonEncode({'items': [several, direct]}), 200);
        }
        return http.Response('{"items":[]}', 200);
      }));
      await sheet(tester, api, _file('s'));
      expect(find.byKey(const ValueKey('set')), findsOneWidget);
      expect(find.byKey(const ValueKey('one')), findsOneWidget);
      expect(find.text('Link for 3 items'), findsOneWidget);
      expect(find.text('Family'), findsOneWidget);
      final off = find.descendant(of: find.byKey(const ValueKey('set')), matching: find.text('Turn off link'));
      await tester.ensureVisible(off);
      await tester.tap(off);
      await _settle(tester);
      expect(revoked, isEmpty, reason: 'asked first');
      await tester.tap(find.text('Turn off'));
      await _settle(tester);
      expect(revoked, ['set']);
      expect(find.byKey(const ValueKey('set')), findsNothing);
      expect(find.byKey(const ValueKey('one')), findsOneWidget, reason: 'the other stays');
    });

    testWidgets('a Favorite from a shared folder can go to an app but cannot get a link', (tester) async {
      screen(tester);
      final asked = <String>[];
      final api = Api('https://k', client: MockClient((r) async {
        asked.add(r.url.path);
        if (r.url.path.endsWith('/favorites')) return http.Response(jsonEncode({'items': [_file('theirs').toJson()]}), 200);
        return http.Response('{"items":[{"id":"team","name":"Team","kind":"dir","parent_id":"their-root"}]}', 200);
      }));
      final favorite = (await api.favorites()).single;
      await tester.pumpWidget(_app(Scaffold(body: Builder(builder: (c) => TextButton(onPressed: () => shareSheet(c, api, favorite), child: const Text('start'))))));
      await tester.tap(find.text('start'));
      await _settle(tester);
      expect(find.text('Only your server files can have a link.'), findsOneWidget);
      await tester.tap(find.text('Link'));
      await _settle(tester);
      expect(find.text('Enable share link'), findsNothing);
      expect(find.text('More'), findsOneWidget);
      expect(asked, ['/api/v1/me/favorites', '/api/v1/nodes/theirs/path']);
    });

    testWidgets('ended and exhausted links show their status and allow a new link', (tester) async {
      final requests = <http.Request>[];
      final api = Api('https://k', client: MockClient((r) async {
        requests.add(r);
        if (r.method == 'POST') return http.Response('{"id":"fresh","url":"/s/fresh","allow_download":true}', 201);
        return http.Response(jsonEncode({'items': r.url.path == '/api/v1/links' ? [
          {'id': 'expired', 'node_id': 's', 'url': '/s/expired', 'expires_at': 1},
          {'id': 'used', 'node_id': 's', 'url': '/s/used', 'max_downloads': 1, 'download_count': 1, 'open_count': 3, 'opened_at': DateTime(2026, 12, 20, 9).millisecondsSinceEpoch},
        ] : []}), 200);
      }));
      // None live: from Share a new one is made at once, and the ended ones are still listed, as ended.
      await sheet(tester, api, _file('s'));
      expect(requests.where((r) => r.method == 'POST').single.url.path, '/api/v1/nodes/s/links');
      expect(find.text('https://k/s/fresh'), findsOneWidget);
      expect(find.text('Copy'), findsOneWidget, reason: 'only the live one');
      await tester.ensureVisible(find.textContaining('1 of 1 downloads'));
      expect(find.text('Ended'), findsOneWidget);
      expect(find.textContaining('1 of 1 downloads'), findsOneWidget);
      expect(find.textContaining('Opened 3×, last on Sun, Dec 20'), findsOneWidget);
    });

    testWidgets('a full upload-only link has ended and can be replaced', (tester) async {
      final requests = <http.Request>[];
      final api = Api('https://k', client: MockClient((r) async {
        requests.add(r);
        if (r.method == 'POST') return http.Response('{"id":"fresh","url":"/s/fresh","allow_download":true}', 201);
        return http.Response(jsonEncode({'items': r.url.path == '/api/v1/links' ? [
          {'id': 'full', 'node_id': 'dir1', 'url': '/s/full', 'allow_upload': true, 'allow_download': false,
            'max_upload_bytes': 100, 'uploaded_bytes': 100},
        ] : []}), 200);
      }));
      await sheet(tester, api, folder);
      expect(requests.where((r) => r.method == 'POST').single.url.path, '/api/v1/nodes/dir1/links');
      expect(find.text('https://k/s/fresh'), findsOneWidget);
      expect(find.text('Copy'), findsOneWidget, reason: 'only the new one');
      await tester.ensureVisible(find.text('Ended'));
      expect(find.text('Ended'), findsOneWidget);
    });

    testWidgets('one Share: matches start at two letters, and the one picked has it at once (K811)', (tester) async {
      final seen = <http.Request>[];
      await peopleOf(tester, routes(seen, found: [{'username': 'ali', 'display_name': 'Ali Veli'}]), _file('s1'));
      expect(find.text('Share with people'), findsOneWidget);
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
      await peopleOf(tester, routes(seen, found: [{'username': 'ali', 'display_name': 'Ali Veli'}]), _file('s1k'));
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
      await peopleOf(tester, routes(seen, unknown: {'nobody'}), _file('s2'));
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
      await peopleOf(tester, routes(seen), folder);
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
      final api = Api('https://k', client: MockClient((r) async {
        seen.add(r);
        if (r.url.path.endsWith('/shared-by-me')) {
          return http.Response('{"items":[{"recipient":"ali","node_id":"m1"},{"recipient":"unrelated","node_id":"other"}]}', 200);
        }
        if (r.method == 'POST') return http.Response('{"id":"s1","url":"/s/tok","allow_download":true}', 201);
        return http.Response('{"items":[]}', 200);
      }));
      screen(tester);
      tester.view.physicalSize = const Size(420, 1200);
      final chosen = [_file('m1'), _file('m2'), Node('d9', 'Trip', true, 0, null, 1, 0)];
      await tester.pumpWidget(_app(Scaffold(body: Builder(builder: (c) => TextButton(onPressed: () => shareChosen(c, api, chosen), child: const Text('start'))))));
      await tester.tap(find.text('start'));
      await _settle(tester);
      expect(seen, isEmpty, reason: 'nothing downloaded or asked before a choice');
      expect(find.text('Share'), findsOneWidget);
      expect(find.text('More'), findsOneWidget);
      expect(find.text('Folders go by link: an app takes files only.'), findsOneWidget);
      await tester.tap(find.text('Link'));
      await _settle(tester);
      expect(find.text('3 items'), findsOneWidget);
      expect(find.text('ali'), findsNothing, reason: 'who has them is on the People page');
      expect(find.text('Upload only'), findsNothing, reason: 'for viewing only');
      final made = seen.singleWhere((r) => r.method == 'POST' && r.url.path == '/api/v1/links');
      expect(jsonDecode(made.body)['items'], ['m1', 'm2', 'd9']);
      expect(jsonDecode(made.body)['allow_download'], isTrue);
      expect(find.text('https://k/s/tok'), findsOneWidget);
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
      await tester.tap(find.text('People'));
      await _settle(tester);
      expect(find.text('Share with people'), findsOneWidget);
      expect(find.text('2 items'), findsOneWidget);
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

    // The owner, 2026-12-20: the Share sheet offers apps, a link and a person side by side.
    testWidgets('People on the Share sheet goes straight to the people on this server, for one and for several', (tester) async {
      final seen = <http.Request>[];
      final api = routes(seen, found: [{'username': 'ali', 'display_name': 'Ali Veli'}]);
      screen(tester);
      tester.view.physicalSize = const Size(420, 1200);
      final chosen = [_file('p1'), _file('p2')];
      await tester.pumpWidget(_app(Scaffold(body: Builder(builder: (c) => Column(children: [
        TextButton(onPressed: () => shareChosen(c, api, chosen), child: const Text('several')),
        TextButton(onPressed: () => shareSheet(c, api, _file('p3')), child: const Text('one')),
      ])))));
      await tester.tap(find.text('several'));
      await _settle(tester);
      expect(find.text('Link'), findsOneWidget);
      await tester.tap(find.text('People'));
      await _settle(tester);
      expect(find.text('Share with people'), findsOneWidget, reason: 'a page of its own');
      expect(find.text('2 items'), findsOneWidget);
      expect(find.textContaining('/s/'), findsNothing, reason: 'no link on it');
      await tester.enterText(box(), 'al');
      await _settle(tester);
      await tester.tap(find.text('Ali Veli'));
      await _settle(tester);
      expect(seen.where((r) => r.method == 'POST' && r.url.path.endsWith('/shares')).map((r) => r.url.path),
        ['/api/v1/nodes/p1/shares', '/api/v1/nodes/p2/shares']);
      await tester.tap(find.byType(CloseButton));
      await _settle(tester);

      await tester.tap(find.text('one'));
      await _settle(tester);
      await tester.tap(find.text('People'));
      await _settle(tester);
      expect(find.text('Share with people'), findsOneWidget);
      expect(find.text('Who has it'), findsOneWidget);
      expect(find.text('Each of them goes to whoever you pick, as if shared one by one.'), findsNothing);
    });

    testWidgets('People is not offered for what is not mine to share', (tester) async {
      screen(tester);
      tester.view.physicalSize = const Size(420, 1200);
      await tester.pumpWidget(_app(Scaffold(body: Builder(builder: (c) => TextButton(
        onPressed: () => shareSheet(c, routes([]), _file('p4'), canLink: false), child: const Text('start'))))));
      await tester.tap(find.text('start'));
      await _settle(tester);
      expect(find.text('Link'), findsOneWidget);
      expect(find.text('People'), findsNothing);
    });

    // The owner, 2026-12-26: New link opened the sheet of before, with settings the page did not have. One page has them all.
    testWidgets('another link is made on the page itself, and has its own settings', (tester) async {
      final seen = <http.Request>[];
      var n = 0;
      final api = Api('https://k', client: MockClient((r) async {
        seen.add(r);
        if (r.method == 'POST') return http.Response(jsonEncode({'id': 'l${++n}', 'node_id': 's3', 'url': '/s/no$n', 'allow_download': true, 'allow_upload': false}), 201);
        return http.Response('{"items":[]}', 200);
      }));
      await sheet(tester, api, _file('s3'));
      expect(find.text('https://k/s/no1'), findsOneWidget);
      await tester.ensureVisible(find.text('Another link'));
      await tester.tap(find.text('Another link'));
      await _settle(tester);
      expect(find.byType(BottomSheet), findsNothing);
      expect(seen.where((r) => r.method == 'POST' && r.url.path.endsWith('/links')), hasLength(2), reason: 'the one Link made at once, and this one');
      // The new one is open, the first folded to its line; a tap turns that round.
      expect(find.text('https://k/s/no2').hitTestable(), findsOneWidget, reason: 'in sight, at the top');
      expect(find.text('https://k/s/no1'), findsNothing);
      expect(find.text('Require password'), findsOneWidget, reason: 'one set of settings at a time');
      await tester.tap(find.descendant(of: find.byKey(const ValueKey('l1')), matching: find.text('Can view and download')));
      await _settle(tester);
      expect(find.text('https://k/s/no1'), findsOneWidget);
      expect(find.text('https://k/s/no2'), findsNothing);
      await tester.ensureVisible(find.text('Require password'));
      await tester.tap(find.text('Require password'));
      await _settle(tester);
      await tester.enterText(find.widgetWithText(TextField, 'Password'), 'abcd');
      await tester.tap(find.text('Save'));
      await _settle(tester);
      expect(seen.last.url.path, '/api/v1/links/l1', reason: 'the open one, not the newest');
    });

    testWidgets('a folder\'s link can be a drop box with a limit, or both', (tester) async {
      final seen = <http.Request>[];
      final api = Api('https://k', client: MockClient((r) async {
        seen.add(r);
        if (r.method == 'POST') return http.Response('{"id":"d","node_id":"dir1","url":"/s/d","allow_download":true,"allow_upload":false,"max_downloads":3}', 201);
        return http.Response('{"items":[]}', 200);
      }));
      Future<void> tap(String label) async {
        await tester.ensureVisible(find.text(label));
        await tester.tap(find.text(label));
        await _settle(tester);
      }

      await sheet(tester, api, folder);
      expect(allowed(tester), 'View and download');
      expect(find.text('Total upload limit'), findsNothing);
      await tap('Upload only');
      expect(jsonDecode(seen.last.body), {'allow_download': false, 'allow_upload': true, 'max_upload_bytes': 1 << 30}, reason: 'it cannot fill the disk by itself');
      expect(find.text('Download limit'), findsNothing, reason: 'nothing can be downloaded');
      expect(find.text('What they add takes room in your storage.'), findsOneWidget);
      expect(find.text('0 B of 1.0 GB received'), findsOneWidget);
      await tap('No limit');
      expect(jsonDecode(seen.last.body), {'max_upload_bytes': null});
      await tap('View and upload');
      await tester.tap(find.widgetWithText(TextButton, 'Allow downloading'));
      await _settle(tester);
      expect(jsonDecode(seen.last.body), {'allow_download': true}, reason: 'no limit was chosen, and stays');
      expect(find.text('Download limit'), findsOneWidget);
      await tap('View and download');
      expect(jsonDecode(seen.last.body), {'allow_upload': false});
      expect(find.text('Total upload limit'), findsNothing);
      await tap('View and upload');
      expect(jsonDecode(seen.last.body), {'allow_upload': true, 'max_upload_bytes': 1 << 30}, reason: 'the server forgot the limit with the uploads');
      expect(seen.where((r) => r.method == 'POST'), hasLength(1));
    });

    // The owner, 2026-12-26: "I ask for a PDF and they send a zip". For links only (ADR 0112).
    testWidgets('an upload link takes the kinds of files one chooses', (tester) async {
      final seen = <http.Request>[];
      final api = Api('https://k', client: MockClient((r) async {
        seen.add(r);
        if (r.method == 'POST') return http.Response('{"id":"d","node_id":"dir1","url":"/s/d","allow_download":true,"allow_upload":false,"upload_types":null}', 201);
        return http.Response('{"items":[]}', 200);
      }));
      Future<void> tap(String label) async {
        await tester.ensureVisible(find.text(label).last);
        await tester.tap(find.text(label).last);
        await _settle(tester);
      }

      Object? sent() => jsonDecode(seen.last.body);
      await sheet(tester, api, folder);
      tester.view.physicalSize = const Size(420, 1700); // all of the page at once
      await _settle(tester);
      expect(find.text('Kinds of files'), findsNothing, reason: 'nobody adds anything');
      await tap('Upload only');
      expect(find.text('All files'), findsOneWidget);
      await tap('Kinds of files');
      await tap('Only PDF');
      expect(sent(), {'upload_types': ['.pdf']});
      expect(find.byType(BottomSheet), findsNothing);
      expect(find.text('PDF'), findsOneWidget);
      await tap('Kinds of files');
      await tap('Photos and videos');
      expect(sent(), {'upload_types': ['media']});
      await tap('Kinds of files');
      await tap('Audio and music');
      expect(sent(), {'upload_types': ['audio']});
      expect(find.text('Audio and music'), findsOneWidget);
      final before = seen.length;
      await tap('Kinds of files');
      await tap('Other endings…');
      await tester.enterText(find.widgetWithText(TextField, 'Endings'), 'zip/stl');
      await tap('Save');
      expect(seen, hasLength(before), reason: 'none that is no ending goes to the server');
      expect(find.text('Endings of names, for example: zip, stl').hitTestable(), findsOneWidget);
      await tap('Kinds of files');
      await tap('Other endings…');
      await tester.enterText(find.widgetWithText(TextField, 'Endings'), 'zip, .STL *.tar.gz zip');
      await tap('Save');
      expect(sent(), {'upload_types': ['.zip', '.stl', '.gz']});
      expect(find.text('ZIP, STL, GZ'), findsOneWidget);
      await tap('Kinds of files');
      await tap('Other endings…');
      expect(tester.widget<TextField>(find.widgetWithText(TextField, 'Endings')).controller!.text, 'zip, stl, gz', reason: 'to go on from');
      await tap('Cancel');
      await tap('Kinds of files');
      await tap('All files');
      expect(sent(), {'upload_types': null});
      // With the uploads they go, as the server does it.
      await tap('Kinds of files');
      await tap('Documents');
      await tap('View and download');
      await tap('Allow downloading'); // the question before it
      expect(sent(), {'allow_download': true, 'allow_upload': false});
      await tap('Upload only');
      expect(find.text('All files'), findsOneWidget);
    });

    testWidgets('a server from before says nothing of kinds, and is not asked', (tester) async {
      await sheet(tester, Api('https://k', client: MockClient((r) async => http.Response(
        '{"items":[{"id":"d","node_id":"dir1","url":"/s/d","allow_download":false,"allow_upload":true}]}', 200))), folder);
      expect(find.text('Total upload limit'), findsOneWidget);
      expect(find.text('Kinds of files'), findsNothing);
    });

    testWidgets('on a narrow phone with large letters what a link allows is there to read, all of it', (tester) async {
      tester.view.physicalSize = const Size(320, 900);
      tester.view.devicePixelRatio = 1;
      tester.platformDispatcher.textScaleFactorTestValue = 1.4;
      addTearDown(tester.view.reset);
      addTearDown(tester.platformDispatcher.clearTextScaleFactorTestValue);
      await sheet(tester, Api('https://k', client: MockClient((r) async => r.method == 'POST'
        ? http.Response('{"id":"d","node_id":"dir1","url":"/s/d","allow_download":true,"allow_upload":false}', 201)
        : http.Response('{"items":[]}', 200))), folder);
      for (final label in ['View and download', 'View and upload', 'Upload only']) {
        await tester.ensureVisible(find.text(label));
        expect(tester.renderObject<RenderParagraph>(find.text(label)).didExceedMaxLines, isFalse, reason: label);
        expect(tester.widget<Text>(find.text(label)).maxLines, isNull, reason: 'whatever the language makes of it');
      }
      expect(tester.takeException(), isNull);
    });

    testWidgets('a link ends at a date and time one picks, said as how long that is (K717)', (tester) async {
      final seen = <http.Request>[];
      final api = Api('https://k', client: MockClient((r) async {
        seen.add(r);
        return r.method == 'POST' ? http.Response('{"id":"e","node_id":"s4","url":"/s/e","allow_download":true}', 201) : http.Response('{"items":[]}', 200);
      }));
      await sheet(tester, api, _file('s4'));
      await tester.ensureVisible(find.text('Pick a date'));
      await tester.tap(find.text('Pick a date'));
      await _settle(tester);
      await tester.tap(find.text('OK')); // the date: a week from now to start with
      await _settle(tester);
      await tester.tap(find.text('OK')); // the time: 23:59 to start with
      await _settle(tester);
      expect(find.textContaining('Valid'), findsOneWidget);
      final ends = DateTime.fromMillisecondsSinceEpoch(jsonDecode(seen.last.body)['expires_at'] as int);
      expect(ends.difference(DateTime.now()).inDays, inInclusiveRange(6, 8));
      expect((ends.hour, ends.minute), (23, 59));
    });

    testWidgets('a link that has ended can be opened up again', (tester) async {
      final seen = <http.Request>[];
      final api = Api('https://k', client: MockClient((r) async {
        seen.add(r);
        if (r.method == 'POST') return http.Response('{"id":"fresh","node_id":"s","url":"/s/fresh","allow_download":true}', 201);
        return http.Response(jsonEncode({'items': [{'id': 'old', 'node_id': 's', 'url': '/s/old', 'allow_download': true, 'expires_at': 1}]}), 200);
      }));
      await sheet(tester, api, _file('s'));
      await tester.ensureVisible(find.text('Ended'));
      await tester.tap(find.text('Ended'));
      await _settle(tester);
      expect(find.text('https://k/s/old'), findsOneWidget);
      await tester.ensureVisible(find.text('Never'));
      await tester.tap(find.text('Never'));
      await _settle(tester);
      expect(seen.last.url.path, '/api/v1/links/old');
      expect(jsonDecode(seen.last.body), {'expires_at': null});
      expect(find.text('Ended'), findsNothing);
      expect(find.text('https://k/s/old'), findsOneWidget, reason: 'it stays open where it is');
    });

    // The owner, 2026-12-26: "whose room do these uploads take? I did not understand".
    testWidgets('who adds to a folder of mine takes my room, said where they are let in and where they are allowed to', (tester) async {
      await peopleOf(tester, routes([]), folder);
      const room = 'What they add takes room in your storage, not in theirs.';
      expect(find.text(room), findsOneWidget);
      await tester.enterText(box(), 'ali');
      await tester.testTextInput.receiveAction(TextInputAction.done);
      await _settle(tester);
      await tester.tap(find.text('ali').first); // this server also has a link for them, listed after the member
      await _settle(tester);
      expect(find.descendant(of: find.byType(BottomSheet), matching: find.text(room)), findsOneWidget, reason: 'under Add files and folders');
    });

    testWidgets('who cannot be added is said in sight, however many have the folder already', (tester) async {
      final api = Api('https://k', client: MockClient((r) async {
        if (r.method == 'POST') return http.Response('{"error":{"code":"not_found","message":"Nobody by that name"}}', 404);
        if (r.url.path.endsWith('/members')) {
          return http.Response(jsonEncode({'items': [for (var i = 0; i < 30; i++) {'id': 'u$i', 'username': 'guest$i', 'can_add': false, 'can_change': false, 'can_delete': false}]}), 200);
        }
        return http.Response('{"items":[]}', 200);
      }));
      await peopleOf(tester, api, folder);
      await tester.enterText(box(), 'alli');
      await tester.testTextInput.receiveAction(TextInputAction.done);
      await _settle(tester);
      expect(find.text('Nobody by that name').hitTestable(), findsOneWidget);
    });

    testWidgets('a file someone may only see says nothing of room', (tester) async {
      await peopleOf(tester, routes([]), _file('s8'));
      expect(find.textContaining('takes room'), findsNothing);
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

  testWidgets('a file the server does not take for text says that, and nothing of an error', (tester) async {
    final api = Api('https://kept.test', client: MockClient((r) async => http.Response('{"error":{"code":"not_text","message":"this file is not text"}}', 415, headers: {'content-type': 'application/json'})));
    final node = Node('n1', 'old-letters.txt', false, 52, 'text/plain', 1, 0);
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: TextScreen(api: api, node: node)));
    await tester.pumpAndSettle();
    expect(find.text('No preview available'), findsOneWidget);
    expect(find.text('this file is not text'), findsOneWidget);
    expect(find.text('Something went wrong'), findsNothing);
  });
}
