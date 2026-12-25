import 'dart:convert';
import 'dart:io';
import 'dart:ui' as ui;

import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart' show RenderRepaintBoundary;
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/screens/files.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

Widget _in(double width, String name) => MaterialApp(home: Scaffold(body: Center(child: SizedBox(width: width, child: FileName(name)))));

void main() {
  testWidgets('the words of a button in a menu are never cut', (tester) async {
    expect([for (final l in ['Repeat', 'In the background', 'Play the next', 'Sıradakine geç']) inTwo(l)], ['Repeat', 'In the\nbackground', 'Play\nthe next', 'Sıradakine\ngeç']);
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Center(child: SizedBox(width: 48, child: Material(child: MenuTileButton(icon: Icons.headphones, label: 'In the background', hint: 'x', on: true, onTap: () {}))))));
    expect(tester.getSize(find.byType(FittedBox)).width, lessThanOrEqualTo(48));
    expect(tester.takeException(), isNull);
  });

  // Found on the emulator (2026-12-26): only the small switch itself took a touch, the words beside it did nothing.
  testWidgets('a row with a switch is turned by a touch anywhere on it, once', (tester) async {
    var on = false, turned = 0;
    Widget page({bool can = true, VoidCallback? own}) => MaterialApp(
          theme: themeOf(KB.light, Brightness.light),
          home: Scaffold(
            body: StatefulBuilder(
              builder: (_, set) => RowGroup([
                Row2(
                  icon: Icons.movie,
                  title: 'Include videos',
                  onTap: own,
                  trailing: Switch(
                    value: on,
                    onChanged: !can
                        ? null
                        : (v) => set(() {
                              on = v;
                              turned++;
                            }),
                  ),
                ),
              ]),
            ),
          ),
        );
    await tester.pumpWidget(page());
    await tester.tap(find.text('Include videos'));
    await tester.pumpAndSettle();
    expect((on, turned), (true, 1));
    await tester.tap(find.byType(Switch));
    await tester.pumpAndSettle();
    expect((on, turned), (false, 2));
    final said = tester.getSemantics(find.byType(Switch));
    expect(said.label, contains('Include videos'));
    expect(said.flagsCollection.isButton, isFalse);
    await tester.pumpWidget(page(can: false));
    await tester.tap(find.text('Include videos'));
    await tester.pumpAndSettle();
    expect((on, turned), (false, 2));
    var opened = 0;
    await tester.pumpWidget(page(own: () => opened++));
    await tester.tap(find.text('Include videos'));
    await tester.pumpAndSettle();
    expect((on, opened), (false, 1));
  });

  // 2026-12-20, the owner: the small list as it was, its names semibold; the large list the roomy one,
  // with 16 px names and a 48 px menu target; a hairline under every row but the last in both.
  testWidgets('file rows: the small list as it was, the large one roomy, a hairline between rows in both', (t) async {
    t.view.devicePixelRatio = 2.5;
    addTearDown(t.view.resetDevicePixelRatio);
    final node = Node('doc', 'Budget.txt', false, 100, 'text/plain', 1, 0);
    var opened = 0, menus = 0;
    Widget row(String name, {bool divide = false, bool dense = false, bool large = false}) => FileTile(
          key: ValueKey(name), api: null, node: node, detail: name, divideAfter: divide, dense: dense, large: large,
          onTap: () => opened++, onMenu: dense ? null : () => menus++,
        );
    await t.pumpWidget(MaterialApp(
      theme: themeOf(KB.dark, Brightness.dark),
      home: Scaffold(body: Column(children: [
        row('first', divide: true), row('last'), row('dense', dense: true), row('large', large: true, divide: true), row('large last', large: true),
      ])),
    ));

    final first = find.byKey(const ValueKey('first')), large = find.byKey(const ValueKey('large'));
    Finder within(Finder of, Finder finder) => find.descendant(of: of, matching: finder);
    expect(t.getSize(first).height, 60, reason: 'as it was: the menu\'s 48 px target and the padding');
    expect(t.getSize(find.byKey(const ValueKey('last'))).height, 60);
    expect(t.getSize(find.byKey(const ValueKey('dense'))).height, 46);
    expect(t.getSize(large).height, 70);
    expect(t.getSize(within(first, find.byType(Glyph))), const Size.square(40), reason: '36 read as cramped (the owner, 2026-12-20)');
    final smallName = t.widget<FileName>(within(first, find.byType(FileName))).style!;
    expect((smallName.fontSize, smallName.fontWeight), (15, FontWeight.w600));
    final largeName = t.widget<FileName>(within(large, find.byType(FileName))).style!;
    expect((largeName.fontSize, largeName.fontWeight), (16, FontWeight.w600));
    final largeDetail = t.widget<Text>(find.text('large')).style!;
    // The muted grey, not the faint one: faint was under 3:1 in the light theme (review rev-feel finding 1, 2026-12-20).
    expect((largeDetail.fontSize, largeDetail.color), (13, KB.dark.muted));
    final lines = find.byWidgetPredicate((w) => w is ColoredBox && w.color == KB.dark.line);
    expect(lines, findsNWidgets(2), reason: 'under first and large, not under the last of each');
    expect(t.getSize(lines.first), Size(t.getSize(first).width, 1 / 2.5));

    final roomy = t.getSize(within(large, find.byTooltip('More actions')));
    expect((roomy.width >= 48, roomy.height >= 48), (true, true));
    expect(t.widget<Icon>(within(first, find.byIcon(LucideIcons.ellipsisVertical))).color, KB.dark.icon);
    await t.tap(within(first, find.byTooltip('More actions')));
    expect((menus, opened), (1, 0));
    await t.tap(within(first, find.text('Budget.txt')));
    expect((menus, opened), (1, 1));
  });

  testWidgets('ink paints above an opaque tile, follows its corners and keeps both actions', (t) async {
    final key = GlobalKey();
    final area = find.byKey(key);
    final taps = <String>[], haptics = <String?>[];
    final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(SystemChannels.platform, (call) async {
      if (call.method == 'HapticFeedback.vibrate') haptics.add(call.arguments as String?);
      return null;
    });
    addTearDown(() => messenger.setMockMethodCallHandler(SystemChannels.platform, null));
    await t.pumpWidget(MaterialApp(
      theme: themeOf(KB.dark, Brightness.dark),
      home: Scaffold(body: Center(child: RepaintBoundary(
        key: key,
        child: Tap(
          inkOnTop: true, borderRadius: BorderRadius.circular(16), label: 'Open photo',
          onTap: () => taps.add('tap'), onLongPress: () => taps.add('hold'),
          child: const SizedBox.square(dimension: 80, child: ColoredBox(color: Colors.black)),
        ),
      ))),
    ));
    final semantics = t.ensureSemantics();
    try {
      expect(find.bySemanticsLabel('Open photo'), findsOneWidget);
    } finally {
      semantics.dispose();
    }
    Future<(int, int)> pixels() async {
      final boundary = t.renderObject<RenderRepaintBoundary>(area);
      return (await t.runAsync(() async {
        final image = await boundary.toImage();
        try {
          final bytes = (await image.toByteData(format: ui.ImageByteFormat.rawRgba))!;
          return (bytes.getUint32(0), bytes.getUint32((40 * 80 + 40) * 4));
        } finally {
          image.dispose();
        }
      }))!;
    }

    final (corner, center) = await pixels();
    final finger = await t.startGesture(t.getCenter(area));
    await t.pump(const Duration(milliseconds: 110));
    await t.pump(const Duration(milliseconds: 90));
    final (pressedCorner, pressedCenter) = await pixels();
    expect(pressedCenter, isNot(center));
    expect(pressedCorner, corner);
    expect(t.getSize(area), const Size.square(80));
    await finger.up();
    await t.pumpAndSettle();
    await t.longPress(area);
    await t.pumpAndSettle();
    expect(taps, ['tap', 'hold']);
    expect(haptics, ['HapticFeedbackType.mediumImpact']);
  });

  testWidgets('an open menu goes away when a finger drags anywhere, not only on a tap', (t) async {
    await t.pumpWidget(MaterialApp(
      navigatorObservers: [PopupWatch()],
      builder: (_, child) => DragClosesMenus(child: child!),
      home: Scaffold(
        appBar: AppBar(actions: [PopupMenuButton<int>(itemBuilder: (_) => const [PopupMenuItem(value: 1, child: Text('Free up space'))])]),
        body: ListView(children: [for (var i = 0; i < 50; i++) SizedBox(height: 60, child: Text('row $i'))]),
      ),
    ));
    await t.tap(find.byType(PopupMenuButton<int>));
    await t.pumpAndSettle();
    expect(find.text('Free up space'), findsOneWidget);
    await t.dragFrom(const Offset(200, 500), const Offset(0, -150));
    await t.pumpAndSettle();
    expect(find.text('Free up space'), findsNothing);
    await t.tap(find.byType(PopupMenuButton<int>));
    await t.pumpAndSettle();
    await t.tap(find.text('Free up space'));
    await t.pumpAndSettle();
    expect(PopupWatch.open, isNull, reason: 'forgotten once it is closed');
  });

  test('a range: the first hold chooses one, the next all between, either way', () {
    final ids = ['a', 'b', 'c', 'd', 'e'], chosen = <String>{};
    final r = RangeChoice();
    expect(r.hold(ids, 3, chosen), false, reason: 'nothing chosen yet: the person chooses this one');
    chosen.add('d');
    expect(r.hold(ids, 1, chosen), true);
    expect(chosen, {'b', 'c', 'd'});
    expect(r.hold(ids, 1, chosen), false, reason: 'the same one again is not a range');
    expect(r.hold(ids, 3, chosen), false, reason: 'one already chosen is held to drag from');
  });

  testWidgets('a grid giving way to a list under the same rail breaks nothing', (t) async {
    final scroll = ScrollController();
    addTearDown(scroll.dispose);
    var grid = true;
    late StateSetter set;
    await t.pumpWidget(MaterialApp(
      theme: themeOf(KB.dark, Brightness.dark),
      home: Scaffold(
        body: StatefulBuilder(builder: (_, s) {
          set = s;
          return Stack(children: [
            grid ? GridView.builder(controller: scroll, gridDelegate: const SliverGridDelegateWithFixedCrossAxisCount(crossAxisCount: 2), itemCount: 500, itemBuilder: (_, i) => Text('$i')) : ListView.builder(controller: scroll, itemCount: 500, itemBuilder: (_, i) => Text('$i')),
            Positioned.fill(child: ListenableBuilder(listenable: scroll, builder: (_, _) => DateRail(controller: scroll, labelAt: (_) => ''))),
          ]);
        }),
      ),
    ));
    await t.pump();
    scroll.jumpTo(300);
    await t.pump();
    for (var i = 0; i < 4; i++) {
      set(() => grid = !grid);
      await t.pump();
      expect(t.takeException(), isNull);
      await t.pump(const Duration(milliseconds: 16));
    }
    await t.pump(const Duration(seconds: 2)); // the rail's own timer
  });

  testWidgets('the handle is there for a list with half a screen more below, and not for a shorter one', (t) async {
    Future<bool> handleFor(int rows) async {
      final scroll = ScrollController();
      addTearDown(scroll.dispose);
      await t.pumpWidget(MaterialApp(
        theme: themeOf(KB.dark, Brightness.dark),
        home: Scaffold(
          body: Stack(children: [
            ListView.builder(key: ValueKey(rows), controller: scroll, itemExtent: 100, itemCount: rows, itemBuilder: (_, i) => Text('$i')),
            Positioned.fill(child: ListenableBuilder(listenable: scroll, builder: (_, _) => DateRail(controller: scroll, labelAt: (_) => ''))),
          ]),
        ),
      ));
      await t.pump();
      scroll.jumpTo(50);
      await t.pump();
      final there = find.byKey(const ValueKey('handle')).evaluate().isNotEmpty;
      await t.pump(const Duration(seconds: 2)); // the rail's own timer
      return there;
    }

    // The test screen is 600 high: ten rows leave 400 below, eight leave 200.
    expect(await handleFor(10), true, reason: 'it was only for lists over two screens long');
    expect(await handleFor(8), false);
  });

  testWidgets('a seek bar follows the finger, asks the player to jump now and then, and once where it is let go', (t) async {
    final seeks = <Duration>[];
    await t.pumpWidget(MaterialApp(
      theme: themeOf(KB.dark, Brightness.dark),
      home: Scaffold(body: Center(child: SizedBox(width: 400, child: SeekBar(position: Duration.zero, duration: const Duration(minutes: 10), onSeek: (d) async => seeks.add(d))))),
    ));
    final bar = t.getRect(find.byType(Slider));
    final finger = await t.startGesture(Offset(bar.left + 30, bar.center.dy));
    for (var i = 0; i < 20; i++) {
      await finger.moveBy(const Offset(10, 0));
      await t.pump(const Duration(milliseconds: 16));
    }
    // The player has not moved (position stays 0); the bar is where the finger is all the same.
    expect(t.widget<Slider>(find.byType(Slider)).value, greaterThan(const Duration(minutes: 3).inMilliseconds));
    expect(seeks.length, lessThan(8), reason: 'about every 120 ms over 320 ms of moving, not 20 times');
    await finger.up();
    await t.pump();
    expect(seeks.last.inMilliseconds, closeTo(t.widget<Slider>(find.byType(Slider)).value, 1));
    await t.pump(const Duration(seconds: 3));
  });

  group('a picture the server cannot give (no connection)', () {
    final pixel = Uint8List.fromList(base64.decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=='));
    final was = thumbnailOf;
    setUp(() {
      thumbnailOf = (api, node, size) => MemoryImage(Uint8List.fromList([1, 2, 3])); // cannot be read: as no answer
      // A picture that fails is let go of from the cache, which wants a folder.
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(const MethodChannel('plugins.flutter.io/path_provider'), (_) async => Directory.systemTemp.path);
    });
    tearDown(() {
      thumbnailOf = was;
      phonePicture = null;
    });
    Future<void> tile(WidgetTester t, Node n) async {
      final api = Api('https://k', token: 't');
      await t.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Scaffold(body: Center(child: SizedBox.square(dimension: 120, child: Preview(api: api, node: n, fill: true))))));
      await t.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 50)));
      await t.pump();
      await t.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 50)));
      await t.pump();
    }

    testWidgets('the phone\'s own picture of the photo, where it has one', (t) async {
      phonePicture = (n) async => pixel;
      await tile(t, Node('p1', 'IMG_1.jpg', false, 10, 'image/jpeg', 1, 0));
      expect(find.byWidgetPredicate((w) => w is Image && w.image is MemoryImage && (w.image as MemoryImage).bytes == pixel), findsOneWidget);
    });

    testWidgets('else its colours stay in sight, not covered by an icon', (t) async {
      phonePicture = (n) async => null;
      await tile(t, Node('p2', 'IMG_2.jpg', false, 10, 'image/jpeg', 1, 0, thumbhash: '1QcSHQRnh493V4dIh4eXh1h4kJUI'));
      expect(find.byIcon(LucideIcons.image), findsNothing);
    });
  });

  testWidgets('a name that fits is one text', (t) async {
    await t.pumpWidget(_in(400, 'short.pdf'));
    expect(find.text('short.pdf'), findsOneWidget);
  });

  testWidgets('a name cut short still ends with its type', (t) async {
    const name = 'a very long name that cannot possibly fit in this narrow box.pdf';
    await t.pumpWidget(_in(120, name));
    expect(find.text('.pdf'), findsOneWidget);
    expect(find.text(name), findsNothing);
    expect(t.takeException(), isNull); // and nothing overflows
  });

  test('files get an icon of their type, as on the web', () {
    expect(iconOf(Kind.other, 'KeptBox.apk').$1, LucideIcons.smartphone);
    expect(iconOf(Kind.other, 'setup.EXE').$1, LucideIcons.appWindow);
    expect(iconOf(Kind.other, 'debian.iso').$1, LucideIcons.disc);
    expect(iconOf(Kind.other, 'signing.KEY').$1, LucideIcons.fileKey, reason: 'a key, not slides');
    expect(iconOf(Kind.other, 'server.pem').$1, LucideIcons.fileKey);
    expect(iconOf(Kind.text, 'deploy.sh').$1, LucideIcons.squareTerminal);
    expect(iconOf(Kind.other, 'party.ics').$1, LucideIcons.calendarDays);
    expect(iconOf(Kind.other, 'walk.gpx').$1, LucideIcons.mapPinned);
    expect(iconOf(Kind.other, 'mystery').$1, kindIcon(Kind.other));
    expect(iconOf(Kind.folder, 'looks.apk').$1, kindIcon(Kind.folder), reason: 'a folder stays a folder');
  });

  testWidgets('a link\'s end: a week, or a date and time of one\'s own, and how long that is said small (K717)', (tester) async {
    DateTime? got;
    var cleared = false;
    await tester.pumpWidget(MaterialApp(
      theme: themeOf(KB.dark, Brightness.dark),
      home: Scaffold(body: StatefulBuilder(builder: (c, set) => EndsPicker(value: got, onChange: (v) => set(() {
            got = v;
            cleared = v == null;
          })))),
    ));
    await tester.tap(find.text('7 days'));
    await tester.pumpAndSettle();
    expect(got!.difference(DateTime.now()).inDays, inInclusiveRange(6, 7));
    expect(find.text('Valid 7 days'), findsOneWidget);
    final before = got!;
    await tester.tap(find.textContaining(RegExp(r'\d{4}'))); // the chosen date stands in the last choice
    await tester.pumpAndSettle();
    await tester.tap(find.text('OK'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('OK'));
    await tester.pumpAndSettle();
    expect((got!.hour, got!.minute), (before.hour, before.minute), reason: 'the time picker opens at the time it had, and that is kept');
    await tester.tap(find.text('Never'));
    await tester.pumpAndSettle();
    expect(cleared, true);
    expect(find.textContaining('Valid'), findsNothing);
  });

  testWidgets('a name from the vault is not for the keyboard to learn', (tester) async {
    for (final private in [true, false]) {
      await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Builder(builder: (c) => TextButton(onPressed: () => askText(c, title: 'Rename', label: 'New name', confirm: 'OK', value: 'tax.pdf', private: private), child: const Text('go')))));
      await tester.tap(find.text('go'));
      await tester.pumpAndSettle();
      final field = tester.widget<TextField>(find.byType(TextField));
      expect((field.enableIMEPersonalizedLearning, field.enableSuggestions, field.autocorrect), (!private, !private, !private));
      await tester.tap(find.text('Cancel'));
      await tester.pumpAndSettle();
      await tester.pump(const Duration(seconds: 1));
    }
  });
}

