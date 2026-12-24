import 'dart:async';
import 'dart:math';

import 'package:audio_service/audio_service.dart';
import 'package:flutter/foundation.dart';
import 'package:just_audio/just_audio.dart';
import 'package:video_player/video_player.dart';

import 'film_places.dart';
import 'api.dart';
import 'offline.dart';
import 'songs.dart';

/// A film whose sound goes on while the app is away. Its own player plays on and the notification only has the
/// controls: handing the sound to another player and back was heard, both ways (the owner, 2026-12-23).
class FilmSound {
  FilmSound(this.node, this.video, {this.next});
  final Node node;
  final VideoPlayerController video;

  /// To the film after this one, or null where it is the last.
  final Future<void> Function()? next;
  bool asked = true; // to play: only a pause that was asked for lets the phone sleep

  /// Whether it plays, also while it waits for the network or has just come to its end.
  bool get plays => asked && (video.value.isPlaying || video.value.isBuffering || video.value.isCompleted);
}

/// Sound that stops by itself after a while, or at the end of what plays: for songs and for films, whichever plays then
/// (the owner, 2026-12-23).
class SleepTimer extends ChangeNotifier {
  static final instance = SleepTimer();
  Timer? _timer;
  int _seconds = 0;
  bool end = false; // at the end of the one that plays

  /// Films on the screen, which stop themselves.
  final stops = <VoidCallback>[];

  bool get on => end || _timer != null;

  /// The minutes left, the one that runs counted whole; none at the end of a song.
  int? get left => _timer == null ? null : max(1, ((_seconds - _timer!.tick) / 60).ceil());

  void after(Duration time) {
    off();
    _seconds = time.inSeconds;
    // The ticks count on when the phone was slow to call.
    _timer = Timer.periodic(const Duration(seconds: 1), (timer) {
      if (timer.tick >= _seconds) return unawaited(_stop());
      if ((_seconds - timer.tick) % 60 == 0) notifyListeners();
    });
    notifyListeners();
  }

  void atEnd() {
    off();
    end = true;
    Music.instance._watchEnd(true);
    notifyListeners();
  }

  void off() {
    _timer?.cancel();
    _timer = null;
    if (end) Music.instance._watchEnd(false);
    end = false;
    notifyListeners();
  }

  /// What played came to its end: whether the next must not begin.
  bool ended() {
    if (!end) return false;
    off();
    return true;
  }

  Future<void> _stop() async {
    off();
    for (final stop in [...stops]) {
      stop();
    }
    await Music.instance.sleep();
  }
}

/// How the songs are mixed, which the queue may arrange: just_audio only mixes, so the order wanted is given to it as the
/// next mixing.
class QueueOrder extends DefaultShuffleOrder {
  List<int>? next;

  @override
  void shuffle({int? initialIndex}) {
    if (next case final n? when n.length == indices.length) {
      indices.setAll(0, n);
    } else {
      super.shuffle(initialIndex: initialIndex);
    }
    next = null;
  }
}

/// A place in the queue the player is on its way to; each its own, also when two are the same place.
class _Soon {
  _Soon(this.at);
  final int at;
}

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

  // The songs change places: until the player says where the one that plays is now, it is where it will be. Without it
  // another song was named for a moment.
  _Soon? _soon;
  Future<void> _placed(int at, Future<void> Function() change) async {
    final mine = _soon = _Soon(at);
    notifyListeners();
    try {
      await change();
      if (player.currentIndex != at) await player.currentIndexStream.firstWhere((i) => i == at, orElse: () => null).timeout(const Duration(seconds: 1), onTimeout: () => null);
    } finally {
      if (_soon == mine) _soon = null; // else the next change is on its way already
      notifyListeners();
    }
  }

  _Soon? _asked; // the last song asked for: only that one plays

  StreamSubscription<Duration>? _end;
  void _watchEnd(bool on) {
    _end?.cancel();
    _end = on ? _player?.positionStream.listen(_nearEnd) : null;
  }

  // The last moment of the song after which it should be quiet: the next one is never heard.
  void _nearEnd(Duration at) {
    if (!SleepTimer.instance.end || film != null || !playing) return;
    final all = length;
    if (all != null && all > Duration.zero && all - at < const Duration(milliseconds: 350) && SleepTimer.instance.ended()) unawaited(pause());
  }

  /// Softly to silence, then it pauses.
  Future<void> sleep() async {
    if (!playing) return;
    final film = this.film?.video, song = film == null ? _player : null;
    Future<void> loud(double v) async => film != null ? await film.setVolume(v) : await song?.setVolume(v);
    if (film != null || song != null) {
      for (var v = 9; v > 0 && playing; v--) {
        await loud(v / 10);
        await Future<void>.delayed(const Duration(milliseconds: 400));
      }
    }
    await pause();
    await loud(1);
  }

  int get index => _soon?.at ?? _player?.currentIndex ?? 0;
  Node? get current => film != null ? film!.node : queue.isEmpty || index >= queue.length ? null : queue[index];

  /// The song for the player's bar. The sound of a locked film goes on only while the app is away.
  Node? get shown => film != null || (current?.locked ?? false) ? null : current;
  bool get playing => film?.plays ?? _player?.playing ?? false;

  /// The film that plays on while the app is away.
  FilmSound? film;
  bool starting = false; // songs are being opened to play: to the phone that is playing, or it would let the app sleep

  void follow(FilmSound f) {
    film?.video.removeListener(notifyListeners);
    film = f..video.addListener(notifyListeners);
    notifyListeners();
  }

  /// Back on the screen, or over: the film has its own buttons again.
  void unfollow() {
    if (film == null) return;
    film!.video.removeListener(notifyListeners);
    film = null;
    notifyListeners();
  }

  Future<void> pause() async {
    film?.asked = false;
    await (film?.video.pause() ?? player.pause());
  }

  Future<void> resume() async {
    film?.asked = true;
    await (film?.video.play() ?? player.play());
  }

  Future<void> seek(Duration to) => film?.video.seekTo(to) ?? player.seek(to);

  /// Where the song is, as it plays, and how long it runs (null until the file is open).
  Stream<Duration> get positions => player.positionStream;
  Duration? get length => _player?.duration;

  /// The songs in the order they are played, as places in [queue].
  List<int> get order => _player?.effectiveIndices ?? const [];
  bool get shuffled => _player?.shuffleModeEnabled ?? false;
  bool get hasNext => _player?.hasNext ?? false;
  LoopMode get loop => _player?.loopMode ?? LoopMode.off;

  /// To this one of the queue.
  Future<void> jump(int to) async {
    await player.seek(Duration.zero, index: to);
    if (!player.playing) unawaited(player.play());
  }

  /// Out of the queue; the last one ends it.
  Future<void> remove(int which) async {
    if (which < 0 || which >= queue.length) return;
    if (queue.length == 1) return stop();
    final at = index, stays = which < at ? at - 1 : min(at, queue.length - 2);
    queue = [...queue]..removeAt(which);
    items = [...items]..removeAt(which);
    await _placed(stays, () => player.removeAudioSourceAt(which));
  }

  /// More songs, right after the one that plays or at the end. With none in the queue they play.
  Future<void> add(Api? api, List<Node> songs, {bool next = false, Map<String, Uri> local = const {}}) async {
    if (queue.isEmpty || film != null) return play(api, songs, songs.firstOrNull, local: local, shuffle: false);
    songs = [for (final n in songs) if (_place(api, n, local) != null) n];
    if (songs.isEmpty) return;
    final was = [...order], at = index, all = queue.length, mixed = shuffled, into = next && !mixed ? at + 1 : all;
    queue = [...queue]..insertAll(into, songs);
    items = [...items]..insertAll(into, [for (final n in songs) said(n, api)]);
    await _placed(at, () => player.insertAudioSources(into, [for (final n in songs) _source(api, n, local)]));
    if (!mixed) return;
    final after = next ? was.indexOf(at) + 1 : was.length;
    _order.next = [...was.take(after), for (var i = 0; i < songs.length; i++) all + i, ...was.skip(after)];
    await player.shuffle();
    notifyListeners();
  }

  /// To another place in the order they are played, both as places in [order] (the owner, 2026-12-24). The one that
  /// plays plays on.
  Future<void> move(int from, int to) async {
    final was = [...order];
    if (from == to || from < 0 || to < 0 || from >= was.length || to >= was.length) return;
    if (shuffled) {
      _order.next = moved(was, from, to);
      final told = player.shuffle();
      notifyListeners();
      return told;
    }
    final at = index;
    queue = moved(queue, from, to);
    items = moved(items, from, to);
    await _placed(at == from ? to : at > from && at <= to ? at - 1 : at < from && at >= to ? at + 1 : at, () => player.moveAudioSource(from, to));
  }

  @visibleForTesting
  static List<T> moved<T>(List<T> list, int from, int to) => [...list]..removeAt(from)..insert(to, list[from]);

  /// Whether the song is a file on the server, with a file's actions.
  bool served(Node song) => api != null && !_onlyHere.contains(song.id);

  /// Where a song is read from: [local] says so for what is on the phone alone, a kept copy comes next,
  /// and the server last. Null when there is no way to it.
  Uri? _place(Api? api, Node n, Map<String, Uri> local) {
    if (local[n.id] case final at?) return at;
    if (Offline.instance.fileOf(n) case final kept?) return Uri.file(kept.path);
    return api == null ? null : Uri.parse(api.contentUrl(n));
  }

  AudioSource _source(Api? api, Node n, Map<String, Uri> local) => switch (_place(api, n, local)!) {
        final at when at.scheme == 'http' || at.scheme == 'https' => AudioSource.uri(at, headers: api?.auth),
        final at => AudioSource.uri(at),
      };

  // Said anew when its length is known: the library's own copy drops the headers, and the server refuses the cover then.
  static MediaItem lasting(MediaItem m, Duration? d) => MediaItem(id: m.id, title: m.title, artist: m.artist, album: m.album, artUri: m.artUri, artHeaders: m.artHeaders, duration: d);

  // The notification and the lock screen are for all to see: what is in the locked folder is not named there.
  @visibleForTesting
  static MediaItem said(Node n, [Api? api]) {
    if (n.locked) return const MediaItem(id: 'locked', title: 'KeptBox');
    final cover = api != null && (n.song?.cover ?? false);
    return MediaItem(
      id: n.id,
      title: n.songTitle,
      artist: n.songArtist.isEmpty ? null : n.songArtist,
      album: n.songAlbum.isEmpty ? 'KeptBox' : n.songAlbum,
      artUri: cover ? Uri.parse(api.thumbnailUrl(n, size: 768)) : null,
      artHeaders: cover ? api.auth : null,
    );
  }

  QueueOrder _order = QueueOrder();
  (LoopMode, bool)? _songs; // how songs were to go on, while the sound of films does

  /// Films go on as was chosen for films, in order or the same again; the songs after them as was chosen for songs.
  Future<void> asFilm(bool film, {bool repeat = false}) async {
    if (film) {
      _songs ??= (player.loopMode, player.shuffleModeEnabled);
      await player.setLoopMode(repeat ? LoopMode.one : LoopMode.off);
      await player.setShuffleModeEnabled(false);
      await player.setSpeed(filmSpeed.value);
    } else if (_songs case final (LoopMode, bool) was) {
      _songs = null;
      await player.setLoopMode(was.$1);
      await player.setShuffleModeEnabled(was.$2);
      await player.setSpeed(1);
    }
  }

  /// [start]: where in [first] to begin, for a film's sound taken over when the app leaves it (K1750).
  /// Without [first], from the start, or from any one when they are shuffled. [shuffle] is left as it was unless said.
  Future<void> play(Api? api, List<Node> songs, Node? first, {Map<String, Uri> local = const {}, Set<String> onlyHere = const {}, Duration start = Duration.zero, bool film = false, bool repeat = false, bool? shuffle}) async {
    songs = [for (final n in songs) if (_place(api, n, local) != null) n];
    if (songs.isEmpty) return;
    this.api = api;
    _onlyHere = onlyHere;
    final at = first == null ? (shuffle ?? false ? Random().nextInt(songs.length) : 0) : max(0, songs.indexWhere((n) => n.id == first.id));
    // Until the player has the new songs, its place is one among the old: another song of the album was named, for as
    // long as the server took (the owner, 2026-12-24).
    final mine = _soon = _asked = _Soon(at);
    queue = songs;
    items = [for (final n in songs) said(n, api)];
    starting = true;
    unfollow();
    notifyListeners();
    try {
      await asFilm(film, repeat: repeat);
      if (shuffle != null) await player.setShuffleModeEnabled(shuffle);
      Future<void> open() => player.setAudioSources([for (final n in songs) _source(api, n, local)], initialIndex: at, initialPosition: start, shuffleOrder: _order = QueueOrder());
      if (_asked != mine) return; // another song was tapped meanwhile
      try {
        await open();
      } on PlayerInterruptedException {
        if (_asked != mine) return;
        // Tapped again while the player was still being made for the first song, it is left half made, and plays nothing
        // from then on: it is made anew.
        await player.stop();
        if (_asked != mine) return;
        await open();
      }
      if (_asked != mine) return;
      if (_soon == mine) _soon = null;
      final plays = player.play(); // done only when it stops
      starting = false;
      await plays;
    } finally {
      if (_soon == mine) _soon = null;
      if (_asked == mine && starting) {
        starting = false;
        notifyListeners();
      }
    }
  }

  Future<void> next() async {
    if (film case final f?) return f.next?.call();
    if (player.hasNext) await player.seekToNext();
  }

  /// To the start of this song, or to the one before if it has barely begun.
  Future<void> previous() async {
    if (film != null) return seek(Duration.zero);
    if (player.position.inSeconds > 3 || !player.hasPrevious) return player.seek(Duration.zero);
    await player.seekToPrevious();
  }

  /// The place in [queue] of the song that is [by] further on, in the order they are played; null past an end.
  int? beside(int by) {
    final order = this.order, at = order.indexOf(index);
    if (film != null || at < 0 || order.length < 2) return null;
    final to = loop == LoopMode.all ? (at + by) % order.length : at + by;
    return to < 0 || to >= order.length ? null : order[to];
  }

  /// To that song, at once: a swipe back is the song before, also from the middle of this one, where [previous] begins
  /// it again. Whether there was one.
  Future<bool> skip(int by) async {
    final to = beside(by);
    if (to == null) return false;
    await _placed(to, () => player.seek(Duration.zero, index: to));
    return true;
  }

  /// Off, the whole list, this song, and round again.
  Future<void> nextRepeat() async {
    await player.setLoopMode(LoopMode.values[(player.loopMode.index + 1) % LoopMode.values.length]);
    notifyListeners();
  }

  Future<void> toggleShuffle() async {
    if (!player.shuffleModeEnabled) await player.shuffle(); // from the one that plays on
    await player.setShuffleModeEnabled(!player.shuffleModeEnabled);
    notifyListeners();
  }

  Future<void> toggle() => playing ? pause() : resume();

  Future<void> stop() async {
    queue = []; // first: the bar goes at once, however long the player takes
    _asked = _soon = null; // and what is on its way does not begin
    if (film case final f?) {
      unfollow();
      await f.video.pause();
    }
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
    music.addListener(_filmMoved);
    music.player.playbackEventStream.listen((_) => _publish());
    music.player.playingStream.listen((_) => _publish());
    music.player.currentIndexStream.listen((i) {
      if (i != null && music.index < music.items.length) mediaItem.add(music.items[music.index]);
    });
    // How long it runs is known only once the file is open, from the server or from the phone. The
    // notification needs it to show the time and the bar.
    music.player.durationStream.listen((d) {
      final i = music.index;
      if (d == null || i >= music.items.length || music.items[i].duration == d) return;
      music.items[i] = Music.lasting(music.items[i], d);
      mediaItem.add(music.items[i]);
    });
  }

  final Music music;

  FilmSound? _film; // the one the notification shows
  bool _starting = false;
  (bool, bool, Duration?)? _said; // plays, waits, how long it runs
  Duration _at = Duration.zero;
  DateTime _when = DateTime(0);
  Timer? _quiet;

  // Told ten times a second; the notification counts the time itself and hears of what it cannot know.
  void _filmMoved() {
    final f = music.film;
    if (f == null) {
      if (_film == null && _starting == music.starting) return;
      _film = _said = null;
      _starting = music.starting;
      _quiet?.cancel();
      _quiet = null;
      if (music.index < music.items.length) mediaItem.add(music.items[music.index]);
      return _publish();
    }
    final v = f.video.value, now = DateTime.now(), says = (f.plays, v.isBuffering, v.isInitialized ? v.duration : null);
    // Between "loaded" and "plays" it is neither for a moment. Said as a pause, the phone could put the app to sleep.
    if (_film == f && !f.plays && f.asked && (_said?.$1 ?? false)) {
      _quiet ??= Timer(const Duration(seconds: 1), () {
        _quiet = null;
        if (music.film == f && !f.plays) _sayFilm(f, says);
      });
      return;
    }
    _quiet?.cancel();
    _quiet = null;
    final due = _at + (_said?.$1 ?? false ? now.difference(_when) : Duration.zero);
    if (_film == f && _said == says && (v.position - due).abs() < const Duration(milliseconds: 1500)) return;
    _sayFilm(f, says);
  }

  void _sayFilm(FilmSound f, (bool, bool, Duration?) says) {
    final v = f.video.value;
    if (_film != f || _said?.$3 != says.$3) mediaItem.add(Music.lasting(Music.said(f.node, music.api), says.$3));
    _film = f;
    _said = says;
    _at = v.position;
    _when = DateTime.now();
    _say(playing: says.$1, state: says.$2 ? AudioProcessingState.buffering : AudioProcessingState.ready, at: v.position, buffered: v.position, speed: v.playbackSpeed);
  }

  void _say({required bool playing, required AudioProcessingState state, required Duration at, required Duration buffered, required double speed, int? index}) =>
      playbackState.add(PlaybackState(
        controls: [MediaControl.skipToPrevious, if (playing) MediaControl.pause else MediaControl.play, MediaControl.skipToNext],
        systemActions: const {MediaAction.seek},
        androidCompactActionIndices: const [0, 1, 2],
        processingState: state,
        playing: playing,
        updatePosition: at,
        bufferedPosition: buffered,
        speed: speed,
        queueIndex: index,
      ));

  void _publish() {
    if (music.film != null) return; // the notification is the film's
    final p = music.player;
    _say(
      playing: p.playing || music.starting,
      state: switch (p.processingState) {
        ProcessingState.idle => music.starting ? AudioProcessingState.loading : AudioProcessingState.idle,
        ProcessingState.loading => AudioProcessingState.loading,
        ProcessingState.buffering => AudioProcessingState.buffering,
        ProcessingState.ready => AudioProcessingState.ready,
        ProcessingState.completed => AudioProcessingState.completed,
      },
      at: p.position,
      buffered: p.bufferedPosition,
      speed: p.speed,
      index: music.index,
    );
  }

  @override
  Future<void> play() => music.resume();
  @override
  Future<void> pause() => music.pause();
  @override
  Future<void> seek(Duration position) => music.seek(position);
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
