import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/api.dart';
import 'package:video_player/video_player.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:keptbox/share_in.dart' show platform;
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/screens/memories.dart';
import 'package:keptbox/ui/widgets.dart' show thumbnailOf;

Node photo(String id) => Node.fromJson({'id': id, 'parent_id': null, 'name': '$id.jpg', 'kind': 'file', 'size': 1, 'mime': 'image/jpeg', 'mtime': 0, 'rev': 1});
Memory taken(String id, int year) => (node: photo(id), takenAt: DateTime.utc(year, 6, 1, 12).millisecondsSinceEpoch);

Future<void> story(WidgetTester tester, List<(int, List<Memory>)> groups, {int start = 0}) => tester.pumpWidget(MaterialApp(
      home: Builder(
        builder: (c) => TextButton(
          child: const Text('home'),
          onPressed: () => Navigator.push(c, MaterialPageRoute(builder: (_) => MemoriesScreen(api: Api('http://127.0.0.1:1'), groups: groups, start: start))),
        ),
      ),
    ));

class _Film extends VideoPlayerController {
  _Film({this.broken = false}) : super.networkUrl(Uri.parse('https://k/film'));
  final bool broken;
  bool gone = false;
  @override
  Future<void> initialize() async => broken ? throw Exception('no such film') : value = const VideoPlayerValue(duration: Duration(minutes: 1), size: Size(1920, 1080), isInitialized: true);
  @override
  Future<void> play() async => value = value.copyWith(isPlaying: true);
  @override
  Future<void> pause() async => value = value.copyWith(isPlaying: false);
  @override
  Future<void> seekTo(Duration to) async => at(to);
  void at(Duration to) => value = value.copyWith(position: to);
  void finish() => value = value.copyWith(isPlaying: false, isCompleted: true, position: value.duration);
  @override
  Future<void> dispose() async {
    gone = true;
    await super.dispose();
  }
}

void main() {
  final now = DateTime(2026, 6, 1);

  test('several photos of one year make one group, the nearest year first', () {
    final groups = memoriesByYear([taken('a', 2020), taken('b', 2025), taken('c', 2025), taken('d', 2024)], now: now);
    expect(groups.map((g) => g.$1), [1, 2, 6]);
    expect(groups.first.$2.map((m) => m.node.id), ['b', 'c']);
  });

  test('no memories, no groups', () => expect(memoriesByYear([], now: now), isEmpty));

  testWidgets('it plays on by itself, across years, and leaves at the end', (tester) async {
    await story(tester, memoriesByYear([taken('a', 2025), taken('b', 2025), taken('c', 2024)], now: now));
    await tester.tap(find.text('home'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 400));
    expect(find.text('1 year ago'), findsOneWidget);
    expect(find.byType(LinearProgressIndicator), findsNWidgets(2), reason: 'a bar for each photo of the year');

    await tester.pump(const Duration(seconds: 5, milliseconds: 100)); // to b
    await tester.pump();
    expect(find.text('1 year ago'), findsOneWidget);
    await tester.pump(const Duration(seconds: 5, milliseconds: 100)); // to c, the next year
    await tester.pump();
    expect(find.text('2 years ago'), findsOneWidget);
    expect(find.byType(LinearProgressIndicator), findsOneWidget);

    await tester.pump(const Duration(seconds: 5, milliseconds: 100)); // the end
    await tester.pumpAndSettle();
    expect(find.text('home'), findsOneWidget);
    expect(find.byType(MemoriesScreen), findsNothing);
  });

  testWidgets('a tap on the left goes back, on the right on, and back from the first stays', (tester) async {
    await story(tester, memoriesByYear([taken('a', 2025), taken('c', 2024)], now: now));
    await tester.tap(find.text('home'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 400));
    final size = tester.getSize(find.byType(MemoriesScreen));

    await tester.tapAt(Offset(size.width - 20, size.height / 2));
    await tester.pump();
    expect(find.text('2 years ago'), findsOneWidget);
    await tester.tapAt(Offset(20, size.height / 2));
    await tester.pump();
    expect(find.text('1 year ago'), findsOneWidget);
    await tester.tapAt(Offset(20, size.height / 2));
    await tester.pump();
    expect(find.text('1 year ago'), findsOneWidget);
    expect(find.byType(MemoriesScreen), findsOneWidget);
    await tester.tap(find.byTooltip('Close'));
    await tester.pumpAndSettle();
    expect(find.byType(MemoriesScreen), findsNothing);
  });

  testWidgets('holding pauses it', (tester) async {
    await story(tester, memoriesByYear([taken('a', 2025), taken('c', 2024)], now: now));
    await tester.tap(find.text('home'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 400));
    final size = tester.getSize(find.byType(MemoriesScreen));
    final held = await tester.startGesture(Offset(size.width / 2, size.height / 2));
    await tester.pump(const Duration(seconds: 1));
    await tester.pump(const Duration(seconds: 8));
    expect(find.text('1 year ago'), findsOneWidget, reason: 'still on the first while held');
    await held.up();
    await tester.pump(); // the clock starts counting from this frame
    await tester.pump(const Duration(seconds: 5));
    await tester.pump();
    expect(find.text('2 years ago'), findsOneWidget, reason: 'and goes on after');
  });

  testWidgets('two fingers look closer while they stay; that touch neither steps nor closes', (tester) async {
    await story(tester, memoriesByYear([taken('a', 2025), taken('c', 2024)], now: now));
    await tester.tap(find.text('home'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 400));
    final size = tester.getSize(find.byType(MemoriesScreen)), mid = Offset(size.width / 2, size.height / 2);
    double scale() => tester.widget<AnimatedContainer>(find.byType(AnimatedContainer)).transform!.getMaxScaleOnAxis();
    expect(scale(), 1);
    // As a thumb stays and a finger moves away: sideways, as a swipe would.
    final one = await tester.startGesture(mid + const Offset(60, 0), pointer: 1);
    final two = await tester.startGesture(mid + const Offset(20, 0), pointer: 2);
    for (var i = 0; i < 8; i++) {
      await two.moveBy(const Offset(-15, 0));
      await tester.pump(const Duration(milliseconds: 16));
    }
    expect(scale(), closeTo(4, 0.01), reason: 'the gap went from 40 to 160');
    await tester.pump(const Duration(seconds: 8));
    expect(find.text('1 year ago'), findsOneWidget, reason: 'the story waits while looking closer');
    await one.up();
    await two.up();
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 300));
    expect(scale(), 1, reason: 'the whole picture again');
    expect(find.text('1 year ago'), findsOneWidget, reason: 'the fingers parting sideways were no swipe');
    expect(find.byType(MemoriesScreen), findsOneWidget);
    await tester.pump(const Duration(seconds: 5));
    await tester.pump();
    expect(find.text('2 years ago'), findsOneWidget, reason: 'and it plays on');
  });

  // 2026-12-23, the owner: a film plays unasked, and one goes past it as past a picture.
  group('a film in the story', () {
    Node film(String id) => Node.fromJson({'id': id, 'parent_id': null, 'name': '$id.mp4', 'kind': 'file', 'size': 1, 'mime': 'video/mp4', 'mtime': 0, 'rev': 1});
    Memory filmed(String id, int year) => (node: film(id), takenAt: DateTime.utc(year, 6, 1, 12).millisecondsSinceEpoch);
    late Map<String, _Film> films;
    final before = MemoriesScreen.film, awake = <Object?>[];
    setUp(() {
      films = {};
      MemoriesScreen.film = (_, n) async => films[n.id] = _Film(broken: n.id == 'broken');
      awake.clear();
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(platform, (c) async {
        if (c.method == 'keepAwake') awake.add(c.arguments);
        return null;
      });
      addTearDown(() => TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(platform, null));
    });
    tearDown(() => MemoriesScreen.film = before);
    double bar(WidgetTester tester, int i) => tester.widgetList<LinearProgressIndicator>(find.byType(LinearProgressIndicator)).elementAt(i).value!;
    Future<void> open(WidgetTester tester, List<Memory> all) async {
      await story(tester, memoriesByYear(all, now: now));
      await tester.tap(find.text('home'));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 400));
      await tester.pump();
    }

    testWidgets('plays by itself, for as long as it lasts, and then comes the next', (tester) async {
      await open(tester, [filmed('v', 2025), filmed('w', 2025), taken('a', 2025)]);
      expect(films['v']!.value.isPlaying, isTrue);
      expect(awake, [true], reason: 'the screen stays on for a film');
      expect(find.byTooltip('Play'), findsNothing);
      await tester.pump(const Duration(seconds: 20));
      expect(films.keys, ['v'], reason: 'not after the five seconds of a picture');
      films['v']!.at(const Duration(seconds: 30));
      await tester.pump();
      expect(bar(tester, 0), closeTo(.5, .01));
      films['v']!.finish();
      await tester.pump();
      await tester.pump();
      expect((films['v']!.gone, films['w']?.value.isPlaying), (true, true));
      films['w']!.finish();
      await tester.pump();
      expect(bar(tester, 1), 1);
      expect(awake.last, false);
      expect(bar(tester, 2), lessThan(.1), reason: 'the picture has its own five seconds');
      await tester.pump(const Duration(seconds: 3));
      expect(bar(tester, 2), greaterThan(.4));
      await tester.pumpWidget(const SizedBox());
    });

    testWidgets('a swipe goes past it and back while it plays, and holding stops it', (tester) async {
      await open(tester, [taken('a', 2025), filmed('v', 2025), taken('b', 2025)]);
      Future<void> swipe(double dx) async {
        await tester.fling(find.byType(MemoriesScreen), Offset(dx, 0), 1000);
        await tester.pump();
        await tester.pump();
      }

      await swipe(-300);
      final v = films['v']!;
      expect(v.value.isPlaying, isTrue);
      final finger = await tester.startGesture(tester.getCenter(find.byType(MemoriesScreen)));
      await tester.pump(const Duration(milliseconds: 600));
      expect(v.value.isPlaying, isFalse);
      await finger.up();
      await tester.pump();
      expect(v.value.isPlaying, isTrue);
      await swipe(-300);
      expect((v.gone, bar(tester, 1)), (true, 1));
      await swipe(300);
      expect(identical(films['v'], v), isFalse);
      expect(films['v']!.value.isPlaying, isTrue);
      await swipe(300);
      expect(films['v']!.gone, isTrue);
      expect(bar(tester, 1), 0);
      await tester.pumpWidget(const SizedBox());
    });

    testWidgets('one that cannot be played is a picture, with Play to try it by itself', (tester) async {
      await open(tester, [filmed('broken', 2025), taken('a', 2025)]);
      expect(find.byTooltip('Play'), findsOneWidget);
      await tester.pump(const Duration(seconds: 5, milliseconds: 100));
      await tester.pump();
      expect(bar(tester, 0), 1);
      expect(find.byTooltip('Play'), findsNothing);
      await tester.pumpWidget(const SizedBox());
    });
  });


  group('a story', () {
    Future<void> open(WidgetTester tester, {DayFrom? onDay, List<Node>? sheet, int columns = 5}) async {
      // The level and its columns kept apart since 2026-12-20: three across here is days, four or five months.
      final level = columns == 3 ? 'day' : columns <= 5 ? 'month' : 'year';
      SharedPreferences.setMockInitialValues({'map-columns-level': level, 'map-columns-$level': columns});
      final groups = memoriesByYear([taken('a', 2025), taken('b', 2025), taken('c', 2025)], now: now);
      await tester.pumpWidget(MaterialApp(
        theme: themeOf(KB.dark, Brightness.dark),
        home: Builder(
          builder: (c) => TextButton(
            child: const Text('home'),
            onPressed: () => Navigator.push(c, MaterialPageRoute(builder: (_) => MemoriesScreen(api: Api('http://127.0.0.1:1'), groups: groups, onDay: onDay, sheet: sheet))),
          ),
        ),
      ));
      await tester.tap(find.text('home'));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 400));
    }

    double barOf(WidgetTester tester, int i) => tester.widgetList<LinearProgressIndicator>(find.byType(LinearProgressIndicator)).elementAt(i).value!;

    testWidgets('a swipe moves on and back, without waiting', (tester) async {
      await open(tester);
      await tester.fling(find.byType(MemoriesScreen), const Offset(-300, 0), 1000);
      await tester.pump();
      expect(barOf(tester, 0), 1, reason: 'the first is done with');
      await tester.fling(find.byType(MemoriesScreen), const Offset(300, 0), 1000);
      await tester.pump();
      expect(barOf(tester, 0), lessThan(1));
      await tester.pumpWidget(const SizedBox());
    });

    testWidgets('holding shows only the picture, stops the clock, and letting go brings it all back', (tester) async {
      await open(tester);
      final finger = await tester.startGesture(tester.getCenter(find.byType(MemoriesScreen)));
      await tester.pump(const Duration(milliseconds: 600));
      await tester.pump(const Duration(milliseconds: 300));
      for (final o in tester.widgetList<AnimatedOpacity>(find.byType(AnimatedOpacity))) {
        expect(o.opacity, 0);
      }
      final held = barOf(tester, 0);
      await tester.pump(const Duration(seconds: 2));
      expect(barOf(tester, 0), held, reason: 'paused');
      await finger.up();
      await tester.pump(const Duration(milliseconds: 300));
      for (final o in tester.widgetList<AnimatedOpacity>(find.byType(AnimatedOpacity))) {
        expect(o.opacity, 1);
      }
      expect(find.text('1 year ago'), findsOneWidget);
      await tester.pumpWidget(const SizedBox());
    });

    // A place's story: the sheet's line and its first heading stayed at the bottom (the owner, 2026-12-09).
    testWidgets('holding a place\'s story hides its sheet too, and letting go brings it back', (tester) async {
      thumbnailOf = (api, node, size) => MemoryImage(base64.decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=='));
      Node at(int i) => Node('s$i', 's$i.jpg', false, 1, 'image/jpeg', 1, DateTime(2025, 6, 2, 10, i).millisecondsSinceEpoch);
      await open(tester, onDay: (_, _) {}, columns: 3, sheet: [for (var i = 0; i < 8; i++) at(i)]);
      double shown(Finder f) => tester.widgetList<AnimatedOpacity>(find.ancestor(of: f, matching: find.byType(AnimatedOpacity))).fold(1.0, (v, o) => v * o.opacity);
      final line = find.bySemanticsLabel('All photos here');
      expect(shown(line), 1);
      final finger = await tester.startGesture(tester.getCenter(find.byType(MemoriesScreen)) - const Offset(0, 100));
      await tester.pump(const Duration(milliseconds: 600));
      await tester.pump(const Duration(milliseconds: 300));
      expect(shown(line), 0, reason: 'the line goes with the rest');
      expect(shown(find.text('Monday, June 2, 2025').first), 0, reason: 'and the headings under it');
      await finger.up();
      await tester.pump(const Duration(milliseconds: 300));
      expect(shown(line), 1);
      await tester.pumpWidget(const SizedBox());
    });

    testWidgets('the icon leaves for that day among all the photos, and back comes to the same photo of the story', (tester) async {
      Node? asked;
      VoidCallback? back;
      await open(tester, onDay: (n, b) {
        asked = n;
        back = b;
      });
      await tester.tapAt(Offset(tester.getSize(find.byType(MemoriesScreen)).width - 20, 300)); // on to b
      await tester.pump();
      await tester.tap(find.byTooltip('Show in Photos'));
      await tester.pumpAndSettle();
      expect(asked?.id, 'b');
      expect(find.byType(MemoriesScreen), findsNothing);
      back!();
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 400));
      expect(find.byType(MemoriesScreen), findsOneWidget);
      expect(tester.widgetList<LinearProgressIndicator>(find.byType(LinearProgressIndicator)).first.value, 1, reason: 'the first is behind: it is at b again');
      await tester.pumpWidget(const SizedBox());
    });

    testWidgets('the place\'s sheet holds the date and its icon, and pulled up shows the photos day by day (K611)', (tester) async {
      thumbnailOf = (api, node, size) => MemoryImage(base64.decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=='));
      Node at(String id, DateTime d) => Node(id, '$id.jpg', false, 1, 'image/jpeg', 1, d.millisecondsSinceEpoch);
      await open(tester, onDay: (_, _) {}, columns: 3, sheet: [at('x', DateTime(2025, 6, 2, 10)), at('y', DateTime(2025, 6, 2, 9)), at('z', DateTime(2024, 1, 5))]);
      final screen = tester.getSize(find.byType(MemoriesScreen));
      final line = tester.getCenter(find.bySemanticsLabel('All photos here')), icon = tester.getCenter(find.byTooltip('Show in Photos'));
      expect(line.dy < icon.dy, true, reason: 'the line above the date and its icon');
      await tester.dragFrom(Offset(screen.width / 2, line.dy), Offset(0, -screen.height * .8));
      await tester.pumpAndSettle();
      expect(find.text('Monday, June 2, 2025'), findsOneWidget);
      expect(find.text('Friday, January 5, 2024'), findsOneWidget);
      await tester.tap(find.text('Year'));
      await tester.pumpAndSettle();
      expect(find.text('2025'), findsOneWidget);
      expect(find.text('2024'), findsOneWidget);
      final prefs = await SharedPreferences.getInstance();
      expect(prefs.getString('map-columns-level'), 'year', reason: 'the level chosen is kept');
      expect(prefs.getInt('map-columns-day'), 3, reason: 'the day level keeps its own columns');
      await tester.pumpWidget(const SizedBox());
    });

    testWidgets('a place\'s sheet stops first at two rows of photos, then goes up to the top (K917)', (tester) async {
      thumbnailOf = (api, node, size) => MemoryImage(base64.decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=='));
      Node at(int i) => Node('h$i', 'h$i.jpg', false, 1, 'image/jpeg', 1, DateTime(2025, 6, 2, 10, i).millisecondsSinceEpoch);
      tester.view.physicalSize = const Size(1080, 2340); // a phone, standing
      tester.view.devicePixelRatio = 3;
      addTearDown(tester.view.reset);
      await open(tester, onDay: (_, _) {}, columns: 4, sheet: [for (var i = 0; i < 40; i++) at(i)]);
      final screen = tester.getSize(find.byType(MemoriesScreen));
      int whole() => find.byType(Image).evaluate().where((e) {
            final r = tester.getRect(find.byWidget(e.widget));
            return r.top >= 0 && r.bottom <= screen.height && r.height > 20 && r.height < screen.height / 3; // the sheet's, not the story's photo
          }).length;
      final line = tester.getCenter(find.bySemanticsLabel('All photos here'));
      await tester.dragFrom(Offset(screen.width / 2, line.dy), Offset(0, -screen.height * .3));
      await tester.pumpAndSettle();
      expect(whole(), 8, reason: 'two rows of four, not the whole screen');
      expect(tester.getCenter(find.bySemanticsLabel('All photos here')).dy, greaterThan(screen.height * .4), reason: 'about half way');
      await tester.dragFrom(Offset(screen.width / 2, tester.getCenter(find.bySemanticsLabel('All photos here')).dy), Offset(0, -screen.height * .4));
      await tester.pumpAndSettle();
      expect(whole(), greaterThan(16), reason: 'pulled again: up to the top');
      await tester.pumpWidget(const SizedBox());
    });

    testWidgets('a slow pull, as a finger does, brings the sheet up and it stays (K1001)', (tester) async {
      thumbnailOf = (api, node, size) => MemoryImage(base64.decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=='));
      Node at(int i) => Node('w$i', 'w$i.jpg', false, 1, 'image/jpeg', 1, DateTime(2025, 6, 2, 10, i).millisecondsSinceEpoch);
      tester.view.physicalSize = const Size(1080, 2340);
      tester.view.devicePixelRatio = 3;
      addTearDown(tester.view.reset);
      await open(tester, onDay: (_, _) {}, columns: 4, sheet: [for (var i = 0; i < 40; i++) at(i)]);
      final screen = tester.getSize(find.byType(MemoriesScreen));
      final line = tester.getCenter(find.bySemanticsLabel('All photos here'));
      // Held all the way, a frame at a time: the sheet must follow the finger, not fall back on the way.
      final gesture = await tester.startGesture(Offset(screen.width / 2, line.dy));
      for (var i = 0; i < 30; i++) {
        await gesture.moveBy(Offset(0, -screen.height * .5 / 30));
        await tester.pump(const Duration(milliseconds: 16));
      }
      final held = tester.getCenter(find.bySemanticsLabel('All photos here')).dy;
      expect(held, lessThan(line.dy - screen.height * .4), reason: 'it followed the finger');
      await gesture.up();
      await tester.pumpAndSettle();
      // Let go high, it stays up, at a stop above where it opened, not back there (K1001); it opens higher since
      // K1306, so its two-row stop is nearer.
      expect(tester.getCenter(find.bySemanticsLabel('All photos here')).dy, lessThan(line.dy - screen.height * .2), reason: 'let go high, it stays up');
      await tester.pumpWidget(const SizedBox());
    });

    testWidgets('a place has a sheet of all its photos: pulled up, the story waits', (tester) async {
      thumbnailOf = (api, node, size) => MemoryImage(base64.decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=='));
      await open(tester, sheet: [for (var i = 0; i < 500; i++) Node('s$i', '', false, 0, 'image/jpeg', 1, 0)]);
      expect(find.bySemanticsLabel('All photos here'), findsOneWidget);
      final screen = tester.getSize(find.byType(MemoriesScreen));
      await tester.dragFrom(Offset(screen.width / 2, screen.height - 12), Offset(0, -screen.height * .8));
      await tester.pumpAndSettle();
      expect(find.byType(Image), findsWidgets);
      expect(find.byType(Image).evaluate().length, lessThan(200), reason: 'built as it scrolls, not 500 at once');
      final bar = tester.widgetList<LinearProgressIndicator>(find.byType(LinearProgressIndicator)).first.value;
      await tester.pump(const Duration(seconds: 6));
      expect(tester.widgetList<LinearProgressIndicator>(find.byType(LinearProgressIndicator)).first.value, bar, reason: 'the story waits while the sheet is up');
      expect(find.byType(MemoriesScreen), findsOneWidget);
      await tester.pumpWidget(const SizedBox());
    });

    testWidgets('without a timeline to go to there is no such icon', (tester) async {
      await open(tester);
      expect(find.byTooltip('Show in Photos'), findsNothing);
      await tester.pumpWidget(const SizedBox());
    });
  });
}
