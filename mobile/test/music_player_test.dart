import 'dart:async';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:just_audio/just_audio.dart' show LoopMode;
// ignore: depend_on_referenced_packages
import 'package:just_audio_platform_interface/just_audio_platform_interface.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/audio.dart';
import 'package:keptbox/offline.dart';

// Music with just_audio's own Dart side, on a phone that answers as Android's does: what is asked of the player, and
// what is said to play meanwhile. The owner, 2026-12-24: a tap on a song of an album sometimes played another one.

/// Android's side of just_audio (AudioPlayer.java), as far as it matters here.
class _Android extends AudioPlayerPlatform {
  _Android(super.id, this.phone);
  final _Phone phone;
  final _events = StreamController<PlaybackEventMessage>.broadcast();
  List<String> songs = [];
  int index = 0;
  bool playing = false;
  Completer<void>? _loading;

  String? get song => songs.isEmpty ? null : songs[index];

  void _say(ProcessingStateMessage state) {
    if (_events.isClosed) return;
    _events.add(PlaybackEventMessage(processingState: state, updateTime: DateTime.now(), updatePosition: Duration.zero, bufferedPosition: Duration.zero, duration: null, icyMetadata: null, currentIndex: index, androidAudioSessionId: null));
  }

  @override
  Stream<PlaybackEventMessage> get playbackEventMessageStream => _events.stream;

  @override
  Future<LoadResponse> load(LoadRequest r) async {
    if (_loading case final before? when !before.isCompleted) before.completeError(PlatformException(code: 'abort', message: 'Connection aborted'));
    final mine = _loading = Completer<void>();
    songs = [for (final s in (r.audioSourceMessage as ConcatenatingAudioSourceMessage).children) Uri.parse((s as UriAudioSourceMessage).uri).pathSegments.reversed.skip(1).first];
    index = r.initialIndex ?? 0;
    _say(ProcessingStateMessage.loading);
    Timer(phone.takes, () {
      if (mine.isCompleted) return;
      _say(ProcessingStateMessage.ready);
      mine.complete();
    });
    await mine.future;
    return LoadResponse(duration: null);
  }

  @override
  Future<PlayResponse> play(PlayRequest r) {
    playing = true;
    return Completer<PlayResponse>().future; // until it stops
  }

  @override
  Future<PauseResponse> pause(PauseRequest r) async {
    playing = false;
    return PauseResponse();
  }

  @override
  Future<SeekResponse> seek(SeekRequest r) async {
    index = r.index ?? index; // what is asked first is done first: only the answer takes its time
    _say(ProcessingStateMessage.ready);
    await Future<void>.delayed(phone.answers);
    return SeekResponse();
  }

  @override
  Future<SetVolumeResponse> setVolume(SetVolumeRequest r) async => SetVolumeResponse();
  @override
  Future<SetSpeedResponse> setSpeed(SetSpeedRequest r) async => SetSpeedResponse();
  @override
  Future<SetPitchResponse> setPitch(SetPitchRequest r) async => SetPitchResponse();
  @override
  Future<SetSkipSilenceResponse> setSkipSilence(SetSkipSilenceRequest r) async => SetSkipSilenceResponse();
  @override
  Future<SetLoopModeResponse> setLoopMode(SetLoopModeRequest r) async {
    await Future<void>.delayed(phone.answers);
    return SetLoopModeResponse();
  }

  @override
  Future<SetShuffleModeResponse> setShuffleMode(SetShuffleModeRequest r) async {
    await Future<void>.delayed(phone.answers);
    return SetShuffleModeResponse();
  }

  @override
  Future<SetShuffleOrderResponse> setShuffleOrder(SetShuffleOrderRequest r) async => SetShuffleOrderResponse();
  @override
  Future<DisposeResponse> dispose(DisposeRequest r) async => DisposeResponse();
}

class _Phone extends JustAudioPlatform {
  Duration takes = const Duration(milliseconds: 40), answers = const Duration(milliseconds: 3);
  _Android? now;
  @override
  Future<AudioPlayerPlatform> init(InitRequest r) async {
    await Future<void>.delayed(answers);
    return now = _Android(r.id, this);
  }

  @override
  Future<DisposePlayerResponse> disposePlayer(DisposePlayerRequest r) async {
    now = null;
    return DisposePlayerResponse();
  }
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  late _Phone phone;
  late Music music;
  late Api api;
  List<Node> album(String name, int many) => [for (var i = 0; i < many; i++) Node('$name$i', '$name$i.mp3', false, 1, 'audio/mpeg', 1, 0)];
  final a = album('a', 9), b = album('b', 9);

  setUp(() {
    for (final c in ['com.ryanheise.audio_session', 'com.ryanheise.av_audio_session', 'com.ryanheise.android_audio_manager']) {
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(MethodChannel(c), (_) async => null);
    }
    Offline.instance.files.clear();
    JustAudioPlatform.instance = phone = _Phone();
    music = Music();
    api = Api('https://k', token: 't', client: MockClient((_) async => http.Response('', 404)));
  });

  void tap(List<Node> songs, Node song) => unawaited(music.play(api, songs, song).catchError((_) {}));
  Future<void> rest([int ms = 200]) => Future<void>.delayed(Duration(milliseconds: ms));
  // A busy computer takes longer than the rest before it: once it was asked while the song was still being loaded.
  Future<void> plays(String id) async {
    (String?, bool?, String?, bool) now() => (phone.now?.song, phone.now?.playing, music.current?.id, music.playing);
    for (var i = 0; i < 250 && now() != (id, true, id, true); i++) {
      await rest(20);
    }
    expect(now(), (id, true, id, true));
  }

  test('the song that is tapped plays', () async {
    tap(a, a[5]);
    await rest();
    await plays('a5');
  });

  test('from the tap on, no other song is named, however long the server takes', () async {
    tap(a, a[5]);
    await rest();
    phone.takes = const Duration(milliseconds: 120);
    final said = <String?>{};
    void look() => said.add(music.current?.id);
    music.addListener(look);
    tap(b, b[2]);
    look();
    for (var i = 0; i < 30; i++) {
      look();
      await rest(10);
    }
    expect(said, {'b2'});
    await plays('b2');
  });

  for (final ms in [0, 1, 4, 10, 30, 60]) {
    test('two taps $ms ms apart: the last one plays, the first time', () async {
      tap(a, a[1]);
      if (ms > 0) await rest(ms);
      tap(a, a[6]);
      await rest(400);
      await plays('a6');
    });

    test('two taps $ms ms apart: the last one plays, with one playing already', () async {
      tap(a, a[1]);
      await rest();
      tap(a, a[3]);
      if (ms > 0) await rest(ms);
      tap(b, b[7]);
      await rest(400);
      await plays('b7');
    });

    test('a swipe to the next song and then a tap, $ms ms apart', () async {
      tap(a, a[1]);
      await rest();
      unawaited(music.skip(1));
      if (ms > 0) await rest(ms);
      tap(a, a[6]);
      await rest(1300);
      await plays('a6');
    });
  }

  test('stopped while the server is still being asked, it stays quiet', () async {
    tap(a, a[1]);
    await rest();
    phone.takes = const Duration(milliseconds: 100);
    tap(b, b[2]);
    await rest(30);
    await music.stop();
    await rest(300);
    expect(music.queue, isEmpty);
    expect(music.playing, isFalse);
  });

  test('the notification names the song that was tapped, and none before it', () async {
    final controls = MusicControls(music), named = <String?>[];
    controls.mediaItem.listen((m) => named.add(m?.id));
    tap(a, a[5]);
    await rest();
    phone.takes = const Duration(milliseconds: 100);
    named.clear();
    tap(b, b[2]);
    await rest(400);
    expect(named.toSet(), {'b2'});
  });

  test('after it was stopped, and with the songs mixed', () async {
    tap(a, a[1]);
    await rest();
    await music.stop();
    tap(b, b[4]);
    await rest();
    await plays('b4');
    await music.toggleShuffle();
    tap(a, a[7]);
    await rest();
    await plays('a7');
    expect(music.loop, LoopMode.off);
  });
}
