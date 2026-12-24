import 'dart:async';
import 'dart:convert';
import 'dart:io' show Directory;
import 'dart:math';
import 'dart:ui' as ui;

import 'package:flutter/material.dart';
import 'package:flutter/foundation.dart' show SynchronousFuture;
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/phone_media.dart';
import 'package:keptbox/pictures.dart' show ServerPicture;
import 'package:keptbox/screens/edit_photo.dart';
import 'package:keptbox/screens/file_sheet.dart' show VersionScreen;
import 'package:keptbox/screens/gallery.dart';
import 'package:keptbox/screens/viewer.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:video_player_platform_interface/video_player_platform_interface.dart';

Widget _app(Widget home) => MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: home);

Future<void> _settle(WidgetTester tester) async {
  for (var i = 0; i < 12; i++) {
    await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 5))); // files are looked at
    await tester.pump(const Duration(milliseconds: 100));
  }
}

// What keeps pictures on the phone puts its list away a while after.
Future<void> _close(WidgetTester tester) async {
  await tester.pumpWidget(const SizedBox());
  await tester.pump(const Duration(seconds: 11));
}

Rect _frame(WidgetTester tester) => tester.getRect(find.descendant(of: find.byType(CropFrame), matching: find.byType(AspectRatio)));

Node _photo(String id, {String mime = 'image/jpeg', int rev = 1}) => Node(id, '$id.jpg', false, 10, mime, rev, 0);

/// A picture that is there at once.
class _Ready extends ImageProvider<_Ready> {
  _Ready(this.image);
  final ui.Image image;
  @override
  Future<_Ready> obtainKey(ImageConfiguration configuration) => SynchronousFuture(this);
  @override
  ImageStreamCompleter loadImage(_Ready key, ImageDecoderCallback decode) => OneFrameImageStreamCompleter(SynchronousFuture(ImageInfo(image: image.clone())));
}

class _Films extends VideoPlayerPlatform {
  final events = <int, StreamController<VideoEvent>>{};
  final opened = <String?>[], gone = <int>[];
  final playing = <int>{};
  bool broken = false;
  @override
  Future<void> init() async {}
  @override
  Future<int?> createWithOptions(VideoCreationOptions options) async {
    opened.add(options.dataSource.uri);
    final id = opened.length;
    if (broken) {
      events[id] = StreamController()..addError(PlatformException(code: 'no', message: 'cannot be played'));
      return id;
    }
    events[id] = StreamController()..add(VideoEvent(eventType: VideoEventType.initialized, duration: const Duration(seconds: 2), size: const Size(160, 90)));
    return id;
  }

  @override
  Stream<VideoEvent> videoEventsFor(int id) => events[id]!.stream;
  @override
  Future<void> play(int id) async => playing.add(id);
  @override
  Future<void> pause(int id) async => playing.remove(id);
  @override
  Future<void> dispose(int id) async => gone.add(id);
  @override
  Future<void> setLooping(int id, bool looping) async {}
  @override
  Future<void> setVolume(int id, double volume) async {}
  @override
  Future<void> setPlaybackSpeed(int id, double speed) async {}
  @override
  Future<void> setMixWithOthers(bool mix) async {}
  @override
  Future<Duration> getPosition(int id) async => Duration.zero;
  @override
  Future<void> seekTo(int id, Duration position) async {}
  @override
  Widget buildViewWithOptions(VideoViewOptions options) => const SizedBox.expand();
}

void main() {
  const places = MethodChannel('plugins.flutter.io/path_provider');
  setUp(() => TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(places, (_) async => Directory.systemTemp.path));
  tearDown(() => TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(places, null));

  void screen(WidgetTester tester) {
    tester.view.physicalSize = const Size(400, 800);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
  }

  group('a crop', () {
    const least = Size(.1, .1);
    void near(Rect a, Rect b) {
      for (final (x, y) in [(a.left, b.left), (a.top, b.top), (a.right, b.right), (a.bottom, b.bottom)]) {
        expect(x, moreOrLessEquals(y, epsilon: 1e-9), reason: '$a, not $b');
      }
    }

    test('follows the corner or side that is dragged, and the other ones stay', () {
      near(dragCrop(wholePart, Alignment.topLeft, const Offset(.25, .5), least: least), const Rect.fromLTRB(.25, .5, 1, 1));
      near(dragCrop(wholePart, Alignment.bottomRight, const Offset(-.25, -.5), least: least), const Rect.fromLTRB(0, 0, .75, .5));
      near(dragCrop(wholePart, Alignment.centerLeft, const Offset(.3, .5), least: least), const Rect.fromLTRB(.3, 0, 1, 1));
      near(dragCrop(const Rect.fromLTRB(.2, .2, .6, .6), Alignment.center, const Offset(9, -.1), least: least), const Rect.fromLTRB(.6, .1, 1, .5));
    });

    test('of a chosen shape keeps it', () {
      near(cropOf(.5), const Rect.fromLTRB(.25, 0, .75, 1));
      near(cropOf(2), const Rect.fromLTRB(0, .25, 1, .75));
      near(dragCrop(cropOf(.5), Alignment.bottomRight, const Offset(-.25, 0), least: least, ratio: .5), const Rect.fromLTRB(.25, 0, .75, 1));
      near(dragCrop(cropOf(.5), Alignment.bottomRight, const Offset(-.25, -.5), least: least, ratio: .5), const Rect.fromLTRB(.25, 0, .5, .5));
      near(dragCrop(cropOf(.5), Alignment.centerRight, const Offset(-.25, 0), least: least, ratio: .5), const Rect.fromLTRB(.25, .25, .5, .75));
    });

    test('never leaves the picture, wherever a finger goes', () {
      final chance = Random(3);
      double any(double most) => (chance.nextDouble() * 2 - 1) * most;
      for (var i = 0; i < 20000; i++) {
        final ratio = i.isEven ? null : .2 + chance.nextDouble() * 4;
        var r = ratio == null ? wholePart : cropOf(ratio);
        for (var k = 0; k < 5; k++) {
          r = dragCrop(r, Alignment(chance.nextInt(3) - 1, chance.nextInt(3) - 1), Offset(any(1.5), any(1.5)), least: least, ratio: ratio);
          expect(r.left > -1e-9 && r.top > -1e-9 && r.right < 1 + 1e-9 && r.bottom < 1 + 1e-9 && r.width > .001 && r.height > .001, isTrue, reason: '$r');
          if (ratio != null) expect(r.width / r.height, moreOrLessEquals(ratio, epsilon: 1e-6));
        }
      }
    });

    test('turns with the picture', () {
      near(turnCrop(const Rect.fromLTRB(0, 0, .5, .25)), const Rect.fromLTRB(.75, 0, 1, .5));
      var r = const Rect.fromLTRB(.1, .2, .5, .9);
      for (var i = 0; i < 4; i++) {
        r = turnCrop(r);
      }
      near(r, const Rect.fromLTRB(.1, .2, .5, .9));
    });
  });

  test('only what the server can edit, and only what is one\'s own to change, is offered', () {
    expect(canEdit(_photo('a')), isTrue);
    expect(canEdit(_photo('a', mime: 'image/png')), isTrue);
    expect(canEdit(_photo('a', mime: 'image/heic')), isFalse);
    expect(canEdit(_photo('a', mime: 'image/gif')), isFalse);
    expect(canEdit(_photo('a')..album = 'x'), isFalse);
    expect(canEdit(_photo('a')..locked = true), isFalse);
    expect(canEdit(PhonePhoto('1', 'a.jpg', 1, 1, 'image/jpeg', 'cam', 1, false)), isFalse, reason: 'the server has not got it');
  });

  group('the editor', () {
    late List<http.Request> seen;
    Node? got;
    late http.Response Function() answer;
    Future<void> open(WidgetTester tester, {int turns = 0}) async {
      screen(tester);
      seen = [];
      got = null;
      final image = (await tester.runAsync(() => createTestImage(width: 200, height: 100)))!;
      final api = Api('https://k', token: 't', client: MockClient((r) async {
        seen.add(r);
        return answer();
      }));
      await tester.pumpWidget(_app(Builder(builder: (c) => TextButton(
        onPressed: () async => got = await Navigator.push(c, MaterialPageRoute<Node>(builder: (_) => EditPhotoScreen(api: api, node: _photo('p', rev: 4), picture: _Ready(image), turns: turns))),
        child: const Text('go')))));
      await tester.tap(find.text('go'));
      await _settle(tester);
    }

    TextButton save(WidgetTester tester) => tester.widget(find.widgetWithText(TextButton, 'Save'));
    setUp(() => answer = () => http.Response(jsonEncode({'id': 'p', 'name': 'p.jpg', 'kind': 'file', 'rev': 5, 'size': 9, 'mime': 'image/jpeg'}), 200));

    testWidgets('turns and crops, and sends the crop of the picture as it is once turned', (tester) async {
      await open(tester);
      expect(save(tester).onPressed, isNull, reason: 'nothing to save yet');
      await tester.tap(find.byTooltip('Rotate'));
      await tester.pump();
      final frame = _frame(tester);
      expect(frame.width / frame.height, moreOrLessEquals(.5, epsilon: .01));
      await tester.dragFrom(frame.topLeft, Offset(frame.width / 4, frame.height / 2));
      await tester.pump();
      await tester.tap(find.text('Save'));
      await _settle(tester);
      expect(seen.single.url.path, '/api/v1/nodes/p/edit');
      expect(seen.single.headers['If-Match'], '"4"');
      final sent = jsonDecode(seen.single.body) as Map, crop = sent['crop'] as Map;
      expect(sent['turns'], 1);
      for (final (key, want) in [('x', .25), ('y', .5), ('w', .75), ('h', .5)]) {
        expect(crop[key], moreOrLessEquals(want, epsilon: .02), reason: key);
      }
      expect(got?.rev, 5);
    });

    testWidgets('a finger beside the picture still has its corner; a shape is kept', (tester) async {
      await open(tester);
      final frame = _frame(tester);
      await tester.dragFrom(frame.bottomRight + const Offset(12, 12), Offset(-frame.width / 2, 0));
      await tester.pump();
      expect(tester.widget<CropFrame>(find.byType(CropFrame)).crop.width, moreOrLessEquals(.5, epsilon: .02));
      await tester.tap(find.text('1:1'));
      await tester.pump();
      expect(tester.widget<CropFrame>(find.byType(CropFrame)).crop, const Rect.fromLTRB(.25, 0, .75, 1));
    });

    testWidgets('its corners are clear of the sides of the screen, where a finger goes back', (tester) async {
      tester.view.systemGestureInsets = const FakeViewPadding(left: 30, right: 30);
      await open(tester);
      final frame = _frame(tester);
      expect(frame.left, greaterThanOrEqualTo(46));
      expect(frame.right, lessThanOrEqualTo(400 - 46));
    });

    testWidgets('comes with the turn from the viewer, and saves it alone', (tester) async {
      await open(tester, turns: 3);
      await tester.tap(find.text('Save'));
      await _settle(tester);
      expect(jsonDecode(seen.single.body), {'turns': 3});
    });

    testWidgets('a server that says no leaves everything as it was, to try again', (tester) async {
      answer = () => http.Response(jsonEncode({'error': {'code': 'stale', 'message': 'changed meanwhile'}}), 412);
      await open(tester, turns: 1);
      await tester.tap(find.text('Save'));
      await _settle(tester);
      expect(find.byType(EditPhotoScreen), findsOneWidget);
      expect(got, isNull);
      expect(save(tester).onPressed, isNotNull);
    });
  });

  group('in the viewer', () {
    late List<http.Request> seen;
    Api api({bool motion = false, bool versions = true}) => Api('https://k', token: 't', client: MockClient((r) async {
          seen.add(r);
          if (r.method == 'HEAD') return motion ? http.Response('', 200, headers: {'content-type': 'video/mp4'}) : http.Response('', 404);
          if (r.url.path.endsWith('/versions')) return http.Response(jsonEncode({'items': !versions ? <Object>[] : [{'id': 'v9', 'rev': 1, 'size': 10, 'created_at': 1000}, {'id': 'v8', 'rev': 0, 'size': 8, 'created_at': 500}]}), 200);
          if (r.url.path.endsWith('/restore')) return http.Response(jsonEncode({'id': 'p', 'name': 'p.jpg', 'kind': 'file', 'rev': 3, 'size': 10, 'mime': 'image/jpeg'}), 200);
          if (r.url.path == '/api/v1/nodes/p') return http.Response(jsonEncode({'id': 'p', 'name': 'p.jpg', 'kind': 'file', 'rev': 2, 'size': 9, 'mime': 'image/jpeg'}), 200);
          if (r.url.path.endsWith('/edit')) return http.Response(jsonEncode({'id': 'p', 'name': 'p.jpg', 'kind': 'file', 'rev': 2, 'size': 9, 'mime': 'image/jpeg'}), 200);
          return http.Response('', 404);
        }));
    setUp(() => seen = []);

    testWidgets('a photo turned there can be kept that way, and nothing is sent before', (tester) async {
      screen(tester);
      var changed = 0;
      await tester.pumpWidget(_app(ImageScreen(api: api(), images: [_photo('p'), _photo('q')], onChanged: () => changed++)));
      await _settle(tester);
      expect(find.text('Save'), findsNothing);
      await tester.tap(find.byTooltip('Rotate'));
      await _settle(tester);
      expect(seen.where((r) => r.method == 'POST'), isEmpty);
      await tester.tap(find.text('Save'));
      await _settle(tester);
      final sent = seen.singleWhere((r) => r.method == 'POST');
      expect(sent.url.path, '/api/v1/nodes/p/edit');
      expect(jsonDecode(sent.body), {'turns': 1});
      expect(find.text('Save'), findsNothing);
      expect(changed, 1);
      expect(tester.widget<ViewerBar>(find.byType(ViewerBar)).node.rev, 2, reason: 'what is done next is done to the photo as it is now');
      expect(find.byKey(const ValueKey(('p', 2))), findsOneWidget, reason: 'its new picture is fetched');
      await tester.tap(find.text('Undo'));
      await _settle(tester);
      final back = seen.lastWhere((r) => r.method == 'POST');
      expect((back.url.path, back.headers['If-Match']), ('/api/v1/nodes/p/versions/v9/restore', '"2"'));
      expect(tester.widget<ViewerBar>(find.byType(ViewerBar)).node.rev, 3);
      expect(changed, 2);
      await _close(tester);
    });

    testWidgets('where nothing keeps versions, it says the photo as it was is in the trash', (tester) async {
      screen(tester);
      await tester.pumpWidget(_app(ImageScreen(api: api(versions: false), images: [_photo('p'), _photo('q')])));
      await _settle(tester);
      await tester.tap(find.byTooltip('Rotate'));
      await _settle(tester);
      await tester.tap(find.text('Save'));
      await _settle(tester);
      // The new picture is waited for, up to some seconds; the message comes after, and goes again by itself.
      final said = find.text('Saved. The photo as it was is in the trash.');
      for (var i = 0; i < 8 && said.evaluate().isEmpty; i++) {
        await _settle(tester);
      }
      expect(said, findsOneWidget);
      expect(find.text('Undo'), findsNothing);
      await _close(tester);
    });

    testWidgets('an earlier version is brought back from the menu, also to a photo that has changed meanwhile', (tester) async {
      screen(tester);
      await tester.pumpWidget(_app(ImageScreen(api: api(), images: [_photo('p')])));
      await _settle(tester);
      await tester.tap(find.descendant(of: find.byType(ViewerBar), matching: find.byTooltip('More actions')));
      await _settle(tester);
      await tester.tap(find.text('Version history…'));
      await _settle(tester);
      expect(find.text('Current'), findsOneWidget);
      await tester.tap(find.text('Restore').last);
      await _settle(tester);
      final back = seen.singleWhere((r) => r.method == 'POST');
      expect((back.url.path, back.headers['If-Match']), ('/api/v1/nodes/p/versions/v8/restore', '"2"'));
      expect(find.text('Current'), findsNothing);
      await tester.pump(const Duration(seconds: 6)); // the new picture does not come here: it is waited for so long
      await _settle(tester);
      expect(tester.widget<ViewerBar>(find.byType(ViewerBar)).node.rev, 3);
      await _close(tester);
    });

    testWidgets('earlier versions are seen, small in the list and large after a tap, and brought back from there', (tester) async {
      screen(tester);
      await tester.pumpWidget(_app(ImageScreen(api: api(), images: [_photo('p')])));
      await _settle(tester);
      await tester.tap(find.descendant(of: find.byType(ViewerBar), matching: find.byTooltip('More actions')));
      await _settle(tester);
      await tester.tap(find.text('Version history…'));
      await _settle(tester);
      Iterable<String> shown() => tester.widgetList<Image>(find.byType(Image)).map((i) => i.image).whereType<ServerPicture>().map((p) => p.key);
      expect(shown(), containsAll(['version-p-v9-256', 'version-p-v8-256']));
      await tester.tap(find.byType(ListTile).last);
      await _settle(tester);
      expect(find.byType(VersionScreen), findsOneWidget);
      expect(shown(), contains('version-p-v8-2048'));
      expect(seen.where((r) => r.method == 'POST'), isEmpty, reason: 'looking changes nothing');
      await tester.tap(find.descendant(of: find.byType(VersionScreen), matching: find.text('Restore')));
      await _settle(tester);
      expect(seen.singleWhere((r) => r.method == 'POST').url.path, '/api/v1/nodes/p/versions/v8/restore');
      expect((find.byType(VersionScreen).evaluate().length, find.text('Current').evaluate().length), (0, 0));
      await tester.pump(const Duration(seconds: 6));
      await _settle(tester);
      await _close(tester);
    });

    testWidgets('someone else\'s photo turns in the view only', (tester) async {
      screen(tester);
      await tester.pumpWidget(_app(ImageScreen(api: api(), images: [_photo('p')..album = 'x'])));
      await _settle(tester);
      await tester.tap(find.byTooltip('Rotate'));
      await _settle(tester);
      expect(find.text('Save'), findsNothing);
      await _close(tester);
    });

    group('a motion photo', () {
      late _Films films;
      late VideoPlayerPlatform before;
      setUp(() {
        before = VideoPlayerPlatform.instance;
        VideoPlayerPlatform.instance = films = _Films();
      });
      tearDown(() => VideoPlayerPlatform.instance = before);
      double bars(WidgetTester tester) => tester.widget<AnimatedOpacity>(find.ancestor(of: find.byType(ViewerBar), matching: find.byType(AnimatedOpacity)).first).opacity;

      testWidgets('plays once from its button, then is the photo again', (tester) async {
        screen(tester);
        await tester.pumpWidget(_app(ImageScreen(api: api(motion: true), images: [_photo('p')])));
        await tester.pump(const Duration(milliseconds: 100));
        expect(seen.where((r) => r.method == 'HEAD'), isEmpty, reason: 'not for a photo one swipes past');
        await _settle(tester);
        await tester.tap(find.text('Motion photo'));
        await _settle(tester);
        expect(films.opened.single, contains('/nodes/p/content?v=1&motion=1'));
        expect(films.playing, {1});
        films.events[1]!.add(VideoEvent(eventType: VideoEventType.completed));
        await _settle(tester);
        expect(find.byType(MotionFilm), findsNothing);
        expect(films.gone, [1]);
        expect(find.text('Motion photo'), findsOneWidget);
        await _close(tester);
      });

      testWidgets('moves while a finger holds it, which is no tap', (tester) async {
        screen(tester);
        await tester.pumpWidget(_app(ImageScreen(api: api(motion: true), images: [_photo('p')])));
        await _settle(tester);
        final finger = await tester.startGesture(const Offset(200, 300));
        await tester.pump(const Duration(milliseconds: 600));
        await _settle(tester);
        expect(find.byType(MotionFilm), findsOneWidget);
        await finger.up();
        await _settle(tester);
        expect(find.byType(MotionFilm), findsNothing);
        expect(bars(tester), 1);
        await tester.tapAt(const Offset(200, 300));
        await _settle(tester);
        expect(bars(tester), 0, reason: 'a tap is one again');
        await _close(tester);
      });

      testWidgets('ends when one goes on to the next photo', (tester) async {
        screen(tester);
        await tester.pumpWidget(_app(ImageScreen(api: api(motion: true), images: [_photo('p'), _photo('q')])));
        await _settle(tester);
        await tester.tap(find.text('Motion photo'));
        await _settle(tester);
        await tester.fling(find.byType(PageView), const Offset(-200, 0), 1500);
        await _settle(tester);
        expect(find.byType(MotionFilm), findsNothing);
        expect(films.gone, [1]);
        await _close(tester);
      });

      test('a server from before it says the photo itself: no film', () async {
        for (final (status, type, film) in [(200, 'video/mp4', true), (200, 'image/jpeg', false), (404, 'video/mp4', false)]) {
          final a = Api('https://k', token: 't', client: MockClient((_) async => http.Response('', status, headers: {'content-type': type})));
          expect(await a.hasMotion(_photo('p')), film, reason: '$status $type');
        }
      });

      group('a slideshow', () {
        int at(WidgetTester tester) => tester.widget<PageView>(find.byType(PageView)).controller!.page!.round();
        Future<void> start(WidgetTester tester, {int at = 0}) async {
          screen(tester);
          await tester.pumpWidget(_app(ImageScreen(api: api(), images: [_photo('p'), Node('v', 'v.mp4', false, 10, 'video/mp4', 1, 0), _photo('q')], start: at)));
          await _settle(tester);
          await tester.tap(find.byType(MoreFileActions).first);
          await _settle(tester);
          await tester.tap(find.text('Slideshow'));
          await _settle(tester);
        }

        testWidgets('plays a film to its end, with no bars, and goes on', (tester) async {
          await start(tester);
          await tester.pump(ImageScreen.slideTime);
          await _settle(tester);
          for (var i = 0; i < 3; i++) {
            expect((at(tester), bars(tester)), (1, 0));
            await tester.pump(ImageScreen.slideTime);
            await _settle(tester);
          }
          expect(films.playing, {1});
          films.events[1]!.add(VideoEvent(eventType: VideoEventType.completed));
          await _settle(tester);
          expect((at(tester), bars(tester)), (2, 0));
          await tester.pump(ImageScreen.slideTime);
          await _settle(tester);
          expect(at(tester), 0);
          await _close(tester);
        });

        testWidgets('started on a film that is paused, it plays', (tester) async {
          await start(tester, at: 1);
          expect((at(tester), bars(tester)), (1, 0));
          await tester.tapAt(const Offset(200, 300));
          await _settle(tester);
          expect(bars(tester), 1, reason: 'a tap ends it over a film too');
          films.events[1]!.add(VideoEvent(eventType: VideoEventType.completed));
          await _settle(tester);
          expect(at(tester), 1);
          films.playing.clear();
          await tester.tap(find.byType(MoreFileActions).first);
          await _settle(tester);
          await tester.tap(find.text('Slideshow'));
          await _settle(tester);
          expect(films.playing, {1});
          await _close(tester);
        });

        testWidgets('a film that does not open does not hold it up', (tester) async {
          films.broken = true;
          await start(tester);
          await tester.pump(ImageScreen.slideTime);
          await _settle(tester);
          expect(at(tester), 1);
          await tester.pump(ImageScreen.slideTime);
          await _settle(tester);
          expect(at(tester), 2);
          await _close(tester);
        });
      });

      testWidgets('a photo that is only a photo has no button', (tester) async {
        screen(tester);
        await tester.pumpWidget(_app(ImageScreen(api: api(), images: [_photo('p')])));
        await _settle(tester);
        expect(seen.where((r) => r.method == 'HEAD'), hasLength(1));
        expect(find.text('Motion photo'), findsNothing);
        await _close(tester);
      });
    });
  });
}
