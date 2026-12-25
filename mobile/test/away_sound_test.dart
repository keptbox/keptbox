import 'dart:async';

import 'package:audio_service/audio_service.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/audio.dart';
import 'package:keptbox/phone_media.dart';
import 'package:keptbox/screens/gallery.dart';
import 'package:keptbox/screens/viewer.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:video_player/video_player.dart';
import 'package:video_player_platform_interface/video_player_platform_interface.dart';

Node _node(String id) => Node(id, '$id.mp4', false, 10, 'video/mp4', 1, 0);

class _Film extends VideoPlayerController {
  _Film() : super.networkUrl(Uri.parse('https://k/film')) {
    value = const VideoPlayerValue(duration: Duration(minutes: 5), isInitialized: true, isPlaying: true);
  }
  @override
  Future<void> play() async => value = value.copyWith(isPlaying: true);
  @override
  Future<void> pause() async => value = value.copyWith(isPlaying: false);
  @override
  Future<void> seekTo(Duration to) async => value = value.copyWith(position: to);
}

/// The phone's players: what each was told, and what it says.
class _Phone extends VideoPlayerPlatform {
  final events = <int, StreamController<VideoEvent>>{};
  final said = <String>[];
  @override
  Future<void> init() async {}
  @override
  Future<int?> createWithOptions(VideoCreationOptions options) async {
    final id = events.length + 1;
    events[id] = StreamController()..add(VideoEvent(eventType: VideoEventType.initialized, duration: const Duration(minutes: 2), size: const Size(160, 90)));
    return id;
  }

  @override
  Stream<VideoEvent> videoEventsFor(int id) => events[id]!.stream;
  @override
  Future<void> play(int id) async {
    said.add('play $id');
    events[id]!.add(VideoEvent(eventType: VideoEventType.isPlayingStateUpdate, isPlaying: true));
  }

  @override
  Future<void> pause(int id) async => said.add('pause $id');
  @override
  Future<void> seekTo(int id, Duration position) async => said.add('seek $id');
  @override
  Future<Duration> getPosition(int id) async => const Duration(seconds: 7);
  @override
  Future<void> dispose(int id) async => said.add('gone $id');
  @override
  Future<void> setMixWithOthers(bool mix) async {}
  @override
  Future<void> setLooping(int id, bool looping) async {}
  @override
  Future<void> setVolume(int id, double volume) async {}
  @override
  Future<void> setPlaybackSpeed(int id, double speed) async {}
  @override
  Widget buildViewWithOptions(VideoViewOptions options) => const SizedBox();
}

class _Songs extends Music {
  final asked = <String>[];
  int stops = 0;
  @override
  Future<void> play(Api? api, List<Node> songs, Node? first, {Map<String, Uri> local = const {}, Set<String> onlyHere = const {}, Duration start = Duration.zero, bool film = false, bool repeat = false, bool? shuffle}) async {
    unfollow();
    queue = [first!];
    asked.add('${first.id} of ${[for (final s in songs) s.id].join(' ')}${film ? ', a film' : ''}');
  }

  @override
  Future<void> stop() async => stops++;
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  setUp(() => SharedPreferences.setMockInitialValues({}));
  tearDown(() => Music.instance = Music());

  group('the notification', () {
    testWidgets('has the controls of the film itself, and says no pause while it only waits', (tester) async {
      final music = Music(), controls = MusicControls(music), film = _Film(), states = <PlaybackState>[];
      final n = _node('one');
      var next = 0;
      final heard = controls.playbackState.listen(states.add);
      music.follow(FilmSound(n, film, next: () async => next++));
      await tester.pump();
      expect((controls.playbackState.value.playing, controls.playbackState.value.processingState), (true, AudioProcessingState.ready));
      expect((controls.mediaItem.value!.title, controls.mediaItem.value!.duration), ('one', const Duration(minutes: 5)));
      expect((music.shown, music.playing), (null, true), reason: 'no song bar in the app for it');

      // Loading, loaded, playing again: neither word for a moment in between.
      states.clear();
      film.value = film.value.copyWith(isBuffering: true);
      film.value = film.value.copyWith(isPlaying: false);
      film.value = film.value.copyWith(isBuffering: false);
      await tester.pump(const Duration(milliseconds: 100));
      film.value = film.value.copyWith(isPlaying: true);
      await tester.pump(const Duration(seconds: 2));
      expect([for (final s in states) s.playing], everyElement(true), reason: 'said as a pause, the phone sleeps');

      await controls.pause();
      await tester.pump();
      expect((film.value.isPlaying, controls.playbackState.value.playing), (false, false));
      await controls.play();
      await tester.pump();
      expect((film.value.isPlaying, controls.playbackState.value.playing), (true, true));
      await controls.seek(const Duration(minutes: 1));
      await tester.pump();
      expect((film.value.position, controls.playbackState.value.updatePosition), (const Duration(minutes: 1), const Duration(minutes: 1)));
      await controls.skipToNext();
      await controls.skipToPrevious();
      expect((next, film.value.position), (1, Duration.zero));

      // Stopped by the phone (headphones out, a call): said a moment later.
      film.value = film.value.copyWith(isPlaying: false);
      await tester.pump(const Duration(seconds: 2));
      expect(controls.playbackState.value.playing, false);

      music.unfollow();
      await tester.pump();
      expect(controls.playbackState.value.processingState, AudioProcessingState.idle, reason: 'the notification goes');
      states.clear();
      await film.play();
      await tester.pump(const Duration(seconds: 2));
      expect(states, isEmpty);
      unawaited(heard.cancel()); // awaited in a test's own time, it never comes
    });

    testWidgets('does not name a locked film', (tester) async {
      final music = Music(), controls = MusicControls(music);
      music.follow(FilmSound(_node('secret')..locked = true, _Film()));
      await tester.pump();
      expect('${controls.mediaItem.value}', isNot(contains('secret')));
      music.unfollow();
    });
  });

  group('leaving a film with "play in the background"', () {
    late _Phone phone;
    late _Songs songs;
    late VideoPlayerPlatform before;
    final api = Api('https://k', token: 't', client: MockClient((r) async => http.Response('{}', 200)));
    setUp(() {
      before = VideoPlayerPlatform.instance;
      VideoPlayerPlatform.instance = phone = _Phone();
      Music.instance = songs = _Songs();
      videoAway.value = true;
    });
    tearDown(() {
      VideoPlayerPlatform.instance = before;
      videoAway.value = videoInOrder.value = false;
    });

    // The owner, 2026-12-25: a film was moved to the locked folder, and one was still heard, with no picture and nothing
    // in the notifications to stop it. The page was drawn again while the film was on its way (a list that changed), and
    // began it a second time; the first was nobody's from then on.
    testWidgets('a page drawn again while its film is on the way has one player, and leaves none behind', (tester) async {
      final way = <Completer<VideoPlayerController>>[];
      Widget page(int drawn) => MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Scaffold(body: VideoPage(key: const ValueKey('film'), active: true, startAt: Duration(seconds: drawn), open: () => (way..add(Completer())).last.future)));
      await tester.pumpWidget(page(0));
      await tester.pumpWidget(page(1));
      await tester.pumpWidget(page(2));
      for (final w in way) {
        w.complete(VideoPlayerController.networkUrl(Uri.parse('https://k/film')));
      }
      for (var i = 0; i < 5; i++) {
        await tester.pump(const Duration(milliseconds: 50));
      }
      expect(phone.said.where((x) => x.startsWith('play')), hasLength(1));
      await tester.pumpWidget(const SizedBox());
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 50))); // the phone's word is waited for
      await tester.pump();
      expect({for (final id in phone.events.keys) 'gone $id'}.difference(phone.said.toSet()), isEmpty, reason: 'heard on, with no button anywhere');
      await tester.pump(const Duration(seconds: 10));
    });

    testWidgets('moved to the locked folder, it is not heard any more, nor twice the one after it', (tester) async {
      tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(const MethodChannel('keptbox/platform'), (c) async => null);
      PhonePhoto film(String n) => PhonePhoto(n, '$n.mp4', 10, 0, 'video/mp4', 'cam', 1, true);
      final all = [for (final n in ['11', '12', '13']) film(n)];
      final list = ValueNotifier<List<Node>>(all);
      addTearDown(list.dispose);
      Future<void> passes([int n = 6]) async {
        for (var i = 0; i < n; i++) {
          await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 20)));
          await tester.pump(const Duration(milliseconds: 60));
        }
      }

      await tester.pumpWidget(MaterialApp(
        theme: themeOf(KB.dark, Brightness.dark),
        home: ImageScreen(api: api, images: all, following: list, phone: PhoneActions(badge: (_) => PhotoBadge.notBackedUp, delete: (_) async => false, upload: (_) async => null, tile: (n) => n.id, lock: (p) async => true)),
      ));
      await passes();
      await tester.tap(find.byTooltip('More actions'));
      await passes();
      await tester.tap(find.text('Move to locked folder'));
      // The page behind says more than once what it has now, while the next film is opened.
      for (var i = 0; i < 4; i++) {
        await tester.pump();
        list.value = all.sublist(1);
        list.value = [...all.sublist(1)];
      }
      await passes();
      final heard = {for (final x in phone.said) if (x.startsWith('play ')) x.substring(5)}.difference({for (final x in phone.said) if (x.startsWith('gone ')) x.substring(5)});
      expect(heard, hasLength(1), reason: 'the one on the screen: ${phone.said}');
      await tester.pumpWidget(const SizedBox());
      await passes();
      expect({for (final id in phone.events.keys) 'gone $id'}.difference(phone.said.toSet()), isEmpty);
      await tester.pump(const Duration(seconds: 10));
    });

    Future<void> open(WidgetTester tester) async {
      tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(const MethodChannel('keptbox/platform'), (c) async => null);
      await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: ImageScreen(api: api, images: [_node('one'), _node('two')], start: 0)));
      for (var i = 0; i < 40 && !phone.said.contains('play 1'); i++) {
        await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 20))); // the disk is asked for a copy
        await tester.pump(const Duration(milliseconds: 60));
      }
      expect(phone.said, contains('play 1'));
      phone.said.clear();
    }

    void now(WidgetTester tester, AppLifecycleState s) => tester.binding.handleAppLifecycleStateChanged(s);
    Future<void> close(WidgetTester tester) async {
      now(tester, AppLifecycleState.resumed);
      await tester.pumpWidget(const SizedBox());
      await tester.pump(const Duration(seconds: 9));
    }

    testWidgets('the player is not touched, out and back', (tester) async {
      await open(tester);
      now(tester, AppLifecycleState.paused);
      await tester.pump(const Duration(seconds: 1));
      expect((songs.film?.node.id, phone.said.join()), ('one', ''));
      now(tester, AppLifecycleState.resumed);
      await tester.pump(const Duration(seconds: 1));
      expect((songs.film, phone.said.join(), songs.asked.length, songs.stops), (null, '', 0, 0));
      await close(tester);
    });

    testWidgets('at its end the next one of the list is heard, and is there on coming back', (tester) async {
      videoInOrder.value = true;
      await open(tester);
      now(tester, AppLifecycleState.paused);
      phone.events[1]!.add(VideoEvent(eventType: VideoEventType.completed));
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 100)));
      await tester.pump(const Duration(milliseconds: 100));
      expect(songs.asked, ['two of one two, a film']);
      now(tester, AppLifecycleState.resumed);
      await tester.pump(const Duration(milliseconds: 100));
      await tester.pump(const Duration(milliseconds: 500));
      expect((songs.stops, find.text('two.mp4').evaluate().isNotEmpty), (1, true));
      await close(tester);
    });

    testWidgets('at its end with nothing after it, the notification goes', (tester) async {
      await open(tester);
      now(tester, AppLifecycleState.paused);
      phone.events[1]!.add(VideoEvent(eventType: VideoEventType.completed));
      await tester.pump(const Duration(milliseconds: 100));
      expect((songs.film, songs.asked.length), (null, 0));
      await close(tester);
    });

    testWidgets('asked to sleep at its end, the next one of the list is not heard', (tester) async {
      videoInOrder.value = true;
      await open(tester);
      SleepTimer.instance.atEnd();
      now(tester, AppLifecycleState.paused);
      phone.events[1]!.add(VideoEvent(eventType: VideoEventType.completed));
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 100)));
      await tester.pump(const Duration(milliseconds: 100));
      expect((songs.asked.length, songs.film?.asked, SleepTimer.instance.on), (0, false, false));
      now(tester, AppLifecycleState.resumed);
      await tester.pump(const Duration(milliseconds: 500));
      await close(tester);
    });

    testWidgets('on the screen, it stops when its time is over', (tester) async {
      await open(tester);
      phone.said.clear();
      SleepTimer.instance.after(const Duration(minutes: 1));
      await tester.pump(const Duration(seconds: 61));
      await tester.pump(const Duration(milliseconds: 100));
      expect(phone.said.where((d) => d.startsWith('pause')), hasLength(1));
      await close(tester);
    });

    testWidgets('its page gone meanwhile, nothing is left in the notification', (tester) async {
      await open(tester);
      now(tester, AppLifecycleState.paused);
      await tester.pumpWidget(const SizedBox());
      now(tester, AppLifecycleState.resumed);
      await tester.pumpWidget(const SizedBox());
      expect(songs.film, isNull);
      await close(tester);
    });
  });
}
