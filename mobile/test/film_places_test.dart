import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/film_places.dart';
import 'package:keptbox/screens/viewer.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:video_player/video_player.dart';
import 'package:video_player_platform_interface/video_player_platform_interface.dart';

/// A player that is where it was sent.
class _Phone extends VideoPlayerPlatform {
  _Phone(this.length);
  final Duration length;
  final events = <int, StreamController<VideoEvent>>{};
  final said = <String>[];
  Duration at = Duration.zero;
  Completer<void>? slow; // a jump that takes its time
  @override
  Future<void> init() async {}
  @override
  Future<int?> createWithOptions(VideoCreationOptions options) async {
    final id = events.length + 1;
    at = Duration.zero;
    events[id] = StreamController()..add(VideoEvent(eventType: VideoEventType.initialized, duration: length, size: const Size(160, 90)));
    return id;
  }

  @override
  Stream<VideoEvent> videoEventsFor(int id) => events[id]!.stream;
  @override
  Future<void> play(int id) async {
    said.add('play');
    events[id]!.add(VideoEvent(eventType: VideoEventType.isPlayingStateUpdate, isPlaying: true));
  }

  @override
  Future<void> pause(int id) async => events[id]!.add(VideoEvent(eventType: VideoEventType.isPlayingStateUpdate, isPlaying: false));
  @override
  Future<void> seekTo(int id, Duration position) async {
    if (position > Duration.zero) await slow?.future;
    at = position;
    if (position > Duration.zero) said.add('seek ${position.inSeconds}');
  }

  @override
  Future<Duration> getPosition(int id) async => at;
  @override
  Future<void> dispose(int id) async {}
  @override
  Future<void> setMixWithOthers(bool mix) async {}
  @override
  Future<void> setLooping(int id, bool looping) async {}
  @override
  Future<void> setVolume(int id, double volume) async {}
  @override
  Future<void> setPlaybackSpeed(int id, double speed) async => said.add('speed $speed');
  @override
  Widget buildViewWithOptions(VideoViewOptions options) => const SizedBox();
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  setUp(() {
    SharedPreferences.setMockInitialValues({});
    FilmPlaces.instance = FilmPlaces();
    filmSpeed.value = 1;
  });
  tearDown(() => filmSpeed.value = 1);

  group('where a film was left', () {
    const hour = Duration(hours: 1), half = Duration(minutes: 30);

    test('is kept, over a restart of the app too', () async {
      await FilmPlaces.instance.note('a', half, hour);
      expect(await FilmPlaces.instance.of('a'), half);
      FilmPlaces.instance = FilmPlaces();
      expect(await FilmPlaces.instance.of('a'), half);
      expect(await FilmPlaces.instance.of('b'), null);
    });

    test('is forgotten at the beginning, near the end and in a short film', () async {
      for (final at in [const Duration(seconds: 5), const Duration(minutes: 59, seconds: 30), hour]) {
        await FilmPlaces.instance.note('a', half, hour);
        await FilmPlaces.instance.note('a', at, hour);
        expect(await FilmPlaces.instance.of('a'), null, reason: '$at');
      }
      await FilmPlaces.instance.note('short', const Duration(seconds: 30), const Duration(seconds: 60));
      expect(await FilmPlaces.instance.of('short'), null);
    });

    test('is kept of the last few hundred, the oldest going first; one watched again is new', () async {
      for (var i = 0; i < FilmPlaces.most; i++) {
        await FilmPlaces.instance.note('f$i', half, hour);
      }
      await FilmPlaces.instance.note('f0', half, hour);
      await FilmPlaces.instance.note('one more', half, hour);
      expect(await FilmPlaces.instance.of('f0'), half);
      expect(await FilmPlaces.instance.of('f1'), null);
      expect(await FilmPlaces.instance.of('one more'), half);
    });

    test('written badly, it is as if there were none', () async {
      SharedPreferences.setMockInitialValues({'film-places': '{"a": "x"'});
      expect(await FilmPlaces.instance.of('a'), null);
      await FilmPlaces.instance.note('a', half, hour);
      expect(await FilmPlaces.instance.of('a'), half);
    });
  });

  group('a film on the screen', () {
    late VideoPlayerPlatform before;
    late _Phone phone;
    setUp(() {
      before = VideoPlayerPlatform.instance;
      VideoPlayerPlatform.instance = phone = _Phone(const Duration(minutes: 10));
    });
    tearDown(() => VideoPlayerPlatform.instance = before);

    Future<void> open(WidgetTester tester, {String? place = 'film', bool slides = false, Duration? startAt}) async {
      tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(const MethodChannel('keptbox/platform'), (c) async => null);
      phone.said.clear();
      await tester.pumpWidget(MaterialApp(
        theme: themeOf(KB.dark, Brightness.dark),
        home: Scaffold(body: VideoPage(key: UniqueKey(), active: true, place: place, slides: slides, startAt: startAt, open: () async => VideoPlayerController.networkUrl(Uri.parse('https://k/film')))),
      ));
      for (var i = 0; i < 6; i++) {
        await tester.pump(const Duration(milliseconds: 100));
      }
      expect(phone.said, contains('play'));
    }

    Future<void> watchTo(WidgetTester tester, Duration at) async {
      phone.at = at;
      await tester.pump(const Duration(milliseconds: 600));
      await tester.pump(const Duration(milliseconds: 600));
    }

    Future<void> close(WidgetTester tester) async {
      await tester.pumpWidget(const SizedBox());
      await tester.pump(const Duration(seconds: 9));
    }

    testWidgets('goes on where it was left, and from the start with one tap', (tester) async {
      await open(tester);
      expect(phone.said.where((s) => s.startsWith('seek')), isEmpty);
      expect(find.byKey(const ValueKey('from-the-start')), findsNothing);
      await watchTo(tester, const Duration(minutes: 4));
      expect(await FilmPlaces.instance.of('film'), const Duration(minutes: 4), reason: 'kept while it plays: the app may be ended');
      await watchTo(tester, const Duration(minutes: 4, seconds: 3));
      await close(tester);
      expect(await FilmPlaces.instance.of('film'), const Duration(minutes: 4, seconds: 3));

      await open(tester);
      expect(phone.said, containsAllInOrder(['seek 243', 'play']));
      final again = find.byKey(const ValueKey('from-the-start'));
      expect(again, findsOneWidget);
      await tester.tap(again);
      await tester.pump(const Duration(milliseconds: 600));
      expect(phone.at, Duration.zero);
      expect(again, findsNothing);
      await close(tester);
      expect(await FilmPlaces.instance.of('film'), null);
    });

    testWidgets('closed before it has begun, it keeps the place', (tester) async {
      await FilmPlaces.instance.note('film', const Duration(minutes: 4), const Duration(minutes: 10));
      phone.slow = Completer();
      await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Scaffold(body: VideoPage(active: true, place: 'film', open: () async => VideoPlayerController.networkUrl(Uri.parse('https://k/film'))))));
      for (var i = 0; i < 6; i++) {
        await tester.pump(const Duration(milliseconds: 100));
      }
      expect(phone.said, isNot(contains('play')), reason: 'still on its way there');
      await close(tester);
      expect(await FilmPlaces.instance.of('film'), const Duration(minutes: 4));
    });

    testWidgets('watched to the end, it begins anew', (tester) async {
      await FilmPlaces.instance.note('film', const Duration(minutes: 4), const Duration(minutes: 10));
      await open(tester);
      phone.events.values.last.add(VideoEvent(eventType: VideoEventType.completed));
      await tester.pump(const Duration(milliseconds: 600));
      await close(tester);
      expect(await FilmPlaces.instance.of('film'), null);
    });

    testWidgets('in a slideshow, or where its sound had come to, the place does not matter', (tester) async {
      await FilmPlaces.instance.note('film', const Duration(minutes: 4), const Duration(minutes: 10));
      await open(tester, slides: true);
      expect(phone.said, isNot(contains('seek 240')));
      await watchTo(tester, const Duration(minutes: 6));
      await close(tester);
      expect(await FilmPlaces.instance.of('film'), const Duration(minutes: 4), reason: 'a slideshow is not watching it');
      await open(tester, startAt: const Duration(minutes: 7));
      expect(phone.said, allOf(contains('seek 420'), isNot(contains('seek 240'))));
      expect(find.byKey(const ValueKey('from-the-start')), findsNothing);
      await close(tester);
    });

    testWidgets('plays as fast as was chosen, the next one too, and says so', (tester) async {
      await open(tester);
      final mark = find.byKey(const ValueKey('film-speed'));
      expect(mark, findsNothing);
      filmSpeed.value = 1.5;
      await tester.pump(const Duration(milliseconds: 100));
      expect(phone.said, contains('speed 1.5'));
      expect(find.descendant(of: mark, matching: find.text('1.5×')), findsOneWidget);
      await close(tester);
      await open(tester);
      expect(phone.said, contains('speed 1.5'));
      // The mark is the way back.
      await tester.tap(mark);
      for (var i = 0; i < 6; i++) {
        await tester.pump(const Duration(milliseconds: 100));
      }
      await tester.tap(find.byKey(const ValueKey('speed-1.0')));
      for (var i = 0; i < 6; i++) {
        await tester.pump(const Duration(milliseconds: 100));
      }
      expect((filmSpeed.value, phone.said.last), (1, 'speed 1.0'));
      expect(mark, findsNothing);
      await close(tester);
    });
  });

  testWidgets('the menu of a film has the speed', (tester) async {
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Scaffold(appBar: AppBar(actions: const [LockedVideoMenu(), PhoneFileMenu(video: true)]))));
    for (final menu in [LockedVideoMenu, PhoneFileMenu]) {
      filmSpeed.value = 1;
      await tester.tap(find.byType(menu));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Playback speed'));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('speed-0.5')));
      await tester.pumpAndSettle();
      expect(filmSpeed.value, .5);
      await tester.tap(find.byType(menu));
      await tester.pumpAndSettle();
      expect(find.text('Playback speed: 0.5×'), findsOneWidget);
      await tester.tapAt(const Offset(5, 500));
      await tester.pumpAndSettle();
    }
  });
}
