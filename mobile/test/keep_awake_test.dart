import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/keep_awake.dart';
import 'package:keptbox/screens/viewer.dart';
import 'package:keptbox/share_in.dart' show platform;
import 'package:keptbox/ui/theme.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:video_player/video_player.dart';

class _Film extends VideoPlayerController {
  _Film() : super.networkUrl(Uri.parse('https://k/film'));

  @override
  Future<void> initialize() async => value = const VideoPlayerValue(duration: Duration(minutes: 1), size: Size(160, 90), isInitialized: true);
  @override
  Future<void> play() async => value = value.copyWith(isPlaying: true, isCompleted: false);
  @override
  Future<void> pause() async => value = value.copyWith(isPlaying: false);
  @override
  Future<void> seekTo(Duration to) async => value = value.copyWith(position: to);

  void loading(bool on) => value = value.copyWith(isBuffering: on);
  void finish() => value = value.copyWith(isPlaying: false, isCompleted: true, position: value.duration);
}

// The phone turned its screen off in the middle of a film (the owner, 2026-12-24).
void main() {
  final said = <Object?>[];
  setUp(() {
    SharedPreferences.setMockInitialValues({});
    said.clear();
    TestWidgetsFlutterBinding.ensureInitialized().defaultBinaryMessenger.setMockMethodCallHandler(platform, (MethodCall c) async {
      if (c.method == 'keepAwake') said.add(c.arguments);
      return null;
    });
  });
  tearDown(() => TestWidgetsFlutterBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(platform, null));

  Widget page(_Film film, {bool active = true, Key? key}) => MaterialApp(
        theme: themeOf(KB.dark, Brightness.dark),
        home: Scaffold(body: VideoPage(key: key, open: () async => film, active: active)),
      );

  testWidgets('the screen stays on while a film plays, and may sleep once it is paused, over or gone', (tester) async {
    final film = _Film();
    await tester.pumpWidget(page(film));
    await tester.pump();
    await tester.pump();
    expect(film.value.isPlaying, true);
    expect(said, [true]);
    film.loading(true); // the line is slow: still a film being watched
    await tester.pump();
    film.loading(false);
    await tester.pump();
    expect(said, [true], reason: 'said once, not at each moment of the film');
    await film.pause();
    await tester.pump();
    expect(said, [true, false], reason: 'paused and put down');
    await film.play();
    await tester.pump();
    film.finish();
    await tester.pump();
    expect(said, [true, false, true, false], reason: 'at its end');
    await film.play();
    await tester.pump();
    await tester.pumpWidget(const SizedBox());
    expect(said, [true, false, true, false, true, false], reason: 'left while it played');
  });

  testWidgets('a film beside the one watched does not hold it', (tester) async {
    await tester.pumpWidget(page(_Film(), active: false));
    await tester.pump();
    await tester.pump();
    expect(said, isEmpty);
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets('two who want it on: it is let go when both have', (tester) async {
    final slides = Object(), film = Object();
    KeepAwake.hold(slides, true);
    KeepAwake.hold(film, true);
    KeepAwake.hold(film, false); // a film of a slideshow ends
    await tester.pump();
    expect(said, [true]);
    KeepAwake.hold(slides, false);
    KeepAwake.hold(slides, false);
    await tester.pump();
    expect(said, [true, false]);
  });
}
