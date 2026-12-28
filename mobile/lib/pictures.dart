import 'dart:async';
import 'dart:io';
import 'dart:ui' as ui;

import 'package:flutter/foundation.dart';
import 'package:flutter/painting.dart';
import 'package:flutter_cache_manager/flutter_cache_manager.dart';
import 'package:http/http.dart' as http;

import 'patience.dart';

/// Fetches the server's pictures in the order a person needs them (ADR 0052): what is on screen now, the
/// last asked for first; then what comes next. What was scrolled past leaves the line, and gives its
/// place up even if it was already being fetched. The line used to go in the order asked: whoever scrolled
/// far waited for everything on the way.
class PictureLine {
  PictureLine({required this.atOnce, required this.find, required this.keep, this._client});

  /// With a cache on the phone.
  PictureLine.cached(CacheManager cache, {required int atOnce})
      : this(
          atOnce: atOnce,
          find: (key) async => (await cache.getFileFromCache(key))?.file.readAsBytes(),
          keep: (key, url, bytes) => cache.putFile(url, bytes, key: key, maxAge: const Duration(days: 60), fileExtension: 'img'),
        );

  final int atOnce;
  final Future<Uint8List?> Function(String key) find;
  final Future<void> Function(String key, String url, Uint8List bytes) keep;
  http.Client? _client;

  /// The server was asked and does not answer.
  static const patience = Duration(seconds: 60);

  final _all = <String, PictureFetch>{};
  final _seen = <PictureFetch>[]; // on screen, the last asked for at the end
  var _next = <PictureFetch>[]; // what comes next, the nearest first
  final _going = <PictureFetch>{};

  PictureFetch of(String key, PictureAddress address) => _all.putIfAbsent(key, () => PictureFetch._(this, key, address));

  /// What will be needed soon, the nearest first, in place of what was said before. [ready] is told each
  /// one that is on the phone.
  void ahead(List<ServerPicture> wanted, {void Function(int i)? ready}) {
    final before = _next, wants = [for (final w in wanted) of(w.key, w.address)], now = wants.toSet();
    for (final f in _all.values.where((f) => f._soon)) {
      if (!now.contains(f)) f._soon = false;
    }
    _next = [for (final f in wants) if (f._state == _State.waiting && f._lookers == 0) f];
    for (final (i, f) in wants.indexed) {
      f._soon = true;
      if (ready != null) f.bytes.then((_) => ready(i), onError: (_) {});
      if (f._state == _State.idle) unawaited(_look(f));
    }
    for (final f in before) {
      if (!now.contains(f)) _park(f);
    }
    _go();
  }

  /// The server is reached another way now: those on their way are asked for anew there, and do not wait for a line that is gone.
  void again() {
    for (final f in [..._going]) {
      f._giveUp();
    }
  }

  /// This one is not to be kept any more, also if it is on its way now.
  void forget(String key) => _all.remove(key)?._forgotten = true;

  Future<void> _look(PictureFetch f) async {
    f._state = _State.looking;
    Uint8List? had;
    try {
      had = await find(f.key);
    } on Object {
      // No cache here, or its file is gone: from the server.
    }
    if (had != null && had.isNotEmpty) return _done(f, had);
    f._state = _State.idle;
    _queue(f);
    _go();
  }

  void _queue(PictureFetch f) {
    _seen.remove(f);
    _next.remove(f);
    if (f._lookers > 0) {
      _seen.add(f);
    } else if (f._soon) {
      _next.add(f);
    } else {
      f._state = _State.idle;
      if (identical(_all[f.key], f) && !f._used) _all.remove(f.key);
      return;
    }
    f._state = _State.waiting;
  }

  void _park(PictureFetch f) {
    if (f._state == _State.waiting) _queue(f);
  }

  void _looked(PictureFetch f, int by) {
    f._lookers += by;
    switch (f._state) {
      case _State.idle when f._lookers > 0:
        unawaited(_look(f));
      case _State.waiting:
        _queue(f);
      default:
    }
    _go();
  }

  void _go() {
    while (_seen.isNotEmpty && _going.length < atOnce) {
      unawaited(_fetch(_seen.removeLast()));
    }
    if (_seen.isNotEmpty) {
      // Full, and someone waits: those nobody looks at any more make room.
      var room = _seen.length - _going.where((f) => f._gaveUp).length;
      for (final f in _going) {
        if (room <= 0) break;
        if (f._lookers == 0 && !f._gaveUp) {
          f._giveUp();
          room--;
        }
      }
      return;
    }
    // Ahead of need at most half of the places, so that what is looked at next finds one free.
    while (_next.isNotEmpty && _going.length < (atOnce + 1) ~/ 2) {
      unawaited(_fetch(_next.removeAt(0)));
    }
  }

  Future<void> _fetch(PictureFetch f, {bool again = false}) async {
    f._state = _State.going;
    f._abort = Completer<void>();
    _going.add(f);
    Object? failed;
    Uint8List? got;
    var late = false;
    final (url, headers) = f.address();
    final limit = Timer(patience, () {
      late = true;
      f._giveUp();
    });
    try {
      final res = await http.Response.fromStream(await (_client ??= lineClient()).send(http.AbortableRequest('GET', Uri.parse(url), abortTrigger: f._abort!.future)..headers.addAll(headers)));
      // A Wi-Fi sign-in page answers with 200 too.
      if (res.statusCode == 200 && (res.headers['content-type'] ?? '').startsWith('image/')) {
        got = res.bodyBytes;
      } else {
        failed = PictureFailed(res.statusCode);
      }
    } on Object catch (e) {
      failed = e;
    }
    limit.cancel();
    final gaveUp = f._gaveUp && !late;
    _going.remove(f);
    f._abort = null;
    if (got != null) {
      _done(f, got);
      if (!f._forgotten) {
        try {
          await keep(f.key, url, got);
        } on Object {
          // Shown all the same; asked for again next time.
        }
      }
    } else if (gaveUp) {
      f._state = _State.idle;
      _queue(f); // someone may look at it again already
    } else if (!again && f._lookers > 0 && (failed is PictureFailed ? failed.status >= 500 : failed is! SocketException && !late)) {
      return _fetch(f, again: true); // a connection that had ended meanwhile, or a server starting
    } else {
      f._state = _State.done;
      if (identical(_all[f.key], f)) _all.remove(f.key);
      f._bytes.completeError(failed!);
    }
    _go();
  }

  void _done(PictureFetch f, Uint8List bytes) {
    f._state = _State.done;
    if (identical(_all[f.key], f)) _all.remove(f.key);
    f._bytes.complete(bytes);
  }

  @visibleForTesting
  int get waiting => _seen.length + _next.length;
}

/// Where it is and what to say there, asked when it is fetched: the server may be at home or away by then.
typedef PictureAddress = (String url, Map<String, String> headers) Function();

enum _State { idle, looking, waiting, going, done }

class PictureFailed implements Exception {
  const PictureFailed(this.status);
  final int status;
  @override
  String toString() => 'picture: $status';
}

/// One picture, for all who want it.
class PictureFetch {
  PictureFetch._(this._line, this.key, this.address) {
    _bytes.future.ignore();
  }
  final PictureLine _line;
  final String key;
  final PictureAddress address;
  final _bytes = Completer<Uint8List>();
  Completer<void>? _abort;
  var _state = _State.idle;
  var _lookers = 0;
  var _soon = false, _forgotten = false, _used = false;

  Future<Uint8List> get bytes => _bytes.future;
  bool get _gaveUp => _abort?.isCompleted ?? false;
  void _giveUp() {
    if (!_gaveUp) _abort?.complete();
  }

  void look() => _line._looked(this, 1);
  void leave() => _line._looked(this, -1);
}

/// A picture of the server as Flutter wants it.
@immutable
class ServerPicture extends ImageProvider<ServerPicture> {
  const ServerPicture(this.line, this.key, this.address);
  final PictureLine line;
  final String key;
  final PictureAddress address;

  @override
  Future<ServerPicture> obtainKey(ImageConfiguration configuration) => SynchronousFuture(this);

  @override
  ImageStreamCompleter loadImage(ServerPicture key, ImageDecoderCallback decode) {
    final fetch = line.of(this.key, address).._used = true;
    final shown = _Watched(fetch, fetch.bytes.then((b) async => decode(await ui.ImmutableBuffer.fromUint8List(b))));
    // What failed is asked for again next time.
    shown.addEphemeralErrorListener((_, _) => scheduleMicrotask(() => PaintingBinding.instance.imageCache.evict(key)));
    return shown;
  }

  @override
  bool operator ==(Object other) => other is ServerPicture && other.key == key && identical(other.line, line);
  @override
  int get hashCode => key.hashCode;
  @override
  String toString() => 'ServerPicture($key)';
}

/// Tells the line whether anybody looks. Flutter's own cache listens first, and goes on listening until the
/// picture is there: that one does not count.
class _Watched extends MultiFrameImageStreamCompleter {
  _Watched(this.fetch, Future<ui.Codec> codec) : super(codec: codec, scale: 1);
  final PictureFetch fetch;
  final _listening = <ImageStreamListener>[];
  ImageStreamListener? _cache;

  @override
  void addListener(ImageStreamListener listener) {
    super.addListener(listener);
    if (_cache == null) {
      _cache = listener;
      return;
    }
    _listening.add(listener);
    if (_listening.length == 1) fetch.look();
  }

  @override
  void removeListener(ImageStreamListener listener) {
    super.removeListener(listener);
    if (_listening.remove(listener) && _listening.isEmpty) fetch.leave();
  }
}
