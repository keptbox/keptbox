import 'package:audio_service/audio_service.dart';
import 'package:flutter/foundation.dart';
import 'package:just_audio/just_audio.dart';

import 'api.dart';
import 'offline.dart';

/// Music from the server, streamed, or from the phone's own copy when there is one: that needs no
/// connection. It goes on in the background, with its controls in the phone's notification, and a
/// folder's songs play one after the other.
class Music extends ChangeNotifier {
  static Music instance = Music();
  AudioPlayer? _player;
  List<Node> queue = [];
  List<MediaItem> items = [];
  Api? api; // the songs' server; none when it cannot be reached
  Set<String> _onlyHere = {}; // songs that are on the phone alone, such as one saved to Downloads

  // The sign-in goes with each request from Android's own player (K1003): just_audio's proxy on this phone,
  // which it uses for headers otherwise, crashed on a request for a song it no longer knew.
  AudioPlayer get player => _player ??= AudioPlayer(useProxyForRequestHeaders: false)
    ..currentIndexStream.listen((_) => notifyListeners())
    ..playerStateStream.listen((_) => notifyListeners());

  int get index => _player?.currentIndex ?? 0;
  Node? get current => queue.isEmpty || index >= queue.length ? null : queue[index];
  bool get playing => _player?.playing ?? false;

  /// Where the song is, as it plays, and how long it runs (null until the file is open).
  Stream<Duration> get positions => player.positionStream;
  Duration? get length => _player?.duration;

  /// Whether the song is a file on the server, with a file's actions.
  bool served(Node song) => api != null && !_onlyHere.contains(song.id);

  /// Where a song is read from: [local] says so for what is on the phone alone, a kept copy comes next,
  /// and the server last. Null when there is no way to it.
  Uri? _place(Api? api, Node n, Map<String, Uri> local) {
    if (local[n.id] case final at?) return at;
    if (Offline.instance.fileOf(n) case final kept?) return Uri.file(kept.path);
    return api == null ? null : Uri.parse(api.contentUrl(n));
  }

  /// [start]: where in [first] to begin, for a film's sound taken over when the app leaves it (K1750).
  Future<void> play(Api? api, List<Node> songs, Node first, {Map<String, Uri> local = const {}, Set<String> onlyHere = const {}, Duration start = Duration.zero}) async {
    songs = [for (final n in songs) if (_place(api, n, local) != null) n];
    if (songs.isEmpty) return;
    this.api = api;
    _onlyHere = onlyHere;
    queue = songs;
    items = [for (final n in songs) MediaItem(id: n.id, title: n.name.replaceFirst(RegExp(r'\.[^.]+$'), ''), album: 'KeptBox')];
    notifyListeners();
    await player.setAudioSources(
      [
        for (final n in songs)
          switch (_place(api, n, local)!) {
            final at when at.scheme == 'http' || at.scheme == 'https' => AudioSource.uri(at, headers: api?.auth),
            final at => AudioSource.uri(at),
          },
      ],
      initialIndex: songs.indexWhere((n) => n.id == first.id).clamp(0, songs.length),
      initialPosition: start,
    );
    await player.play();
  }

  Future<void> next() async {
    if (player.hasNext) await player.seekToNext();
  }

  /// To the start of this song, or to the one before if it has barely begun.
  Future<void> previous() async {
    if (player.position.inSeconds > 3 || !player.hasPrevious) return player.seek(Duration.zero);
    await player.seekToPrevious();
  }

  /// Off, the whole list, this song, and round again.
  Future<void> nextRepeat() async {
    await player.setLoopMode(LoopMode.values[(player.loopMode.index + 1) % LoopMode.values.length]);
    notifyListeners();
  }

  Future<void> toggleShuffle() async {
    await player.setShuffleModeEnabled(!player.shuffleModeEnabled);
    notifyListeners();
  }

  Future<void> toggle() => playing ? player.pause() : player.play();

  Future<void> stop() async {
    queue = []; // first: the bar goes at once, however long the player takes
    notifyListeners();
    await _player?.stop();
  }

  /// Signed out: neither the songs nor the way to them stays.
  Future<void> forget() async {
    api = null;
    _onlyHere = {};
    await stop();
    items = [];
    await _player?.clearAudioSources();
  }
}

/// The phone's notification and lock screen. Always previous, play and next, in that order: the
/// small view of a media notification has room for three.
class MusicControls extends BaseAudioHandler with SeekHandler {
  MusicControls(this.music) {
    music.player.playbackEventStream.listen((_) => _publish());
    music.player.playingStream.listen((_) => _publish());
    music.player.currentIndexStream.listen((i) {
      if (i != null && i < music.items.length) mediaItem.add(music.items[i]);
    });
    // How long it runs is known only once the file is open, from the server or from the phone. The
    // notification needs it to show the time and the bar.
    music.player.durationStream.listen((d) {
      final i = music.player.currentIndex;
      if (d == null || i == null || i >= music.items.length || music.items[i].duration == d) return;
      music.items[i] = music.items[i].copyWith(duration: d);
      mediaItem.add(music.items[i]);
    });
  }

  final Music music;

  void _publish() {
    final p = music.player;
    playbackState.add(PlaybackState(
      controls: [MediaControl.skipToPrevious, if (p.playing) MediaControl.pause else MediaControl.play, MediaControl.skipToNext],
      systemActions: const {MediaAction.seek},
      androidCompactActionIndices: const [0, 1, 2],
      processingState: switch (p.processingState) {
        ProcessingState.idle => AudioProcessingState.idle,
        ProcessingState.loading => AudioProcessingState.loading,
        ProcessingState.buffering => AudioProcessingState.buffering,
        ProcessingState.ready => AudioProcessingState.ready,
        ProcessingState.completed => AudioProcessingState.completed,
      },
      playing: p.playing,
      updatePosition: p.position,
      bufferedPosition: p.bufferedPosition,
      speed: p.speed,
      queueIndex: p.currentIndex,
    ));
  }

  @override
  Future<void> play() => music.player.play();
  @override
  Future<void> pause() => music.player.pause();
  @override
  Future<void> seek(Duration position) => music.player.seek(position);
  @override
  Future<void> skipToNext() => music.next();
  @override
  Future<void> skipToPrevious() => music.previous();
  @override
  Future<void> stop() async {
    await music.stop();
    await super.stop();
  }
}
