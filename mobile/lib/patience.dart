import 'dart:async';
import 'dart:io';
import 'dart:math';
import 'dart:typed_data';

import 'package:http/http.dart' as http;
import 'package:http/io_client.dart';

import 'api.dart' show Cancelled;

/// How long a request is waited for, and who may end it. For work that goes on with nobody looking: a
/// connection can end without a word (the phone slept, Wi-Fi changed), and a request with no limit then waits
/// for ever. A backup stood still like that, and neither Stop nor Back up now reached it (ADR 0031).
///
/// It is held for all the work started inside [held], so that no request of a backup is forgotten. Requests of
/// the screens are outside it, as they were.
class Patience {
  Patience({this.stop, Duration? answer, this.away}) : answer = answer ?? usual;

  /// Told true when something did not get through and is tried again after a while, false once something does.
  final void Function(bool)? away;

  /// Ends what is under way at once, with a [Cancelled].
  final bool Function()? stop;

  /// For the answer, once everything was sent.
  final Duration answer;

  /// Nothing of the body went for this long. Not how long it all takes: a slow line is not a dead one.
  static Duration still = const Duration(seconds: 90);
  static Duration usual = const Duration(minutes: 2);

  /// A part of a file: the server may have to put a big file together before it answers.
  static Duration part = const Duration(minutes: 5);
  static const _look = Duration(milliseconds: 250);

  static Patience? get now => Zone.current[#patience] as Patience?;

  static T held<T>(Patience p, T Function() work) => runZoned(work, zoneValues: {#patience: p});

  bool get stopped => stop?.call() ?? false;

  /// Waits for [work], unless it is stopped meanwhile.
  Future<T> unlessStopped<T>(Future<T> work) => _race(work, () => stopped ? const Cancelled() : null);

  static Future<T> _race<T>(Future<T> work, Object? Function() why) async {
    final over = Completer<T>();
    final look = Timer.periodic(_look, (_) {
      final e = over.isCompleted ? null : why();
      if (e != null) over.completeError(e);
    });
    work.then((v) {
      if (!over.isCompleted) over.complete(v);
    }, onError: (Object e, StackTrace s) {
      if (!over.isCompleted) over.completeError(e, s);
    });
    try {
      return await over.future;
    } finally {
      look.cancel();
    }
  }
}

/// Gives each request the patience it was made under.
class PatientClient extends http.BaseClient {
  PatientClient(this._inner);
  final http.Client _inner;
  static const _piece = 64 << 10;

  @override
  Future<http.StreamedResponse> send(http.BaseRequest request) async {
    final p = Patience.now;
    if (p == null || request is! http.Request) return _inner.send(request);
    if (p.stopped) throw const Cancelled();
    final body = request.bodyBytes, abort = Completer<void>(), quiet = Stopwatch()..start();
    var sent = body.length <= _piece;
    final http.BaseRequest going;
    if (sent) {
      going = http.AbortableRequest(request.method, request.url, abortTrigger: abort.future)..bodyBytes = body;
    } else {
      // In pieces, each taken when there is room for it: so one sees whether anything still goes.
      Stream<List<int>> pieces() async* {
        for (var at = 0; at < body.length; at += _piece) {
          quiet.reset();
          yield body.sublist(at, min(body.length, at + _piece));
        }
        quiet.reset();
        sent = true;
      }

      final streamed = http.AbortableStreamedRequest(request.method, request.url, abortTrigger: abort.future)..contentLength = body.length;
      unawaited(streamed.sink.addStream(pieces()).then((_) => streamed.sink.close()).catchError((_) {}));
      going = streamed;
    }
    going
      ..headers.addAll(request.headers)
      ..followRedirects = request.followRedirects
      ..persistentConnection = request.persistentConnection;
    Future<http.StreamedResponse> whole() async {
      final res = await _inner.send(going), bytes = BytesBuilder(copy: false);
      await for (final part in res.stream) {
        quiet.reset();
        bytes.add(part);
      }
      return http.StreamedResponse(Stream.value(bytes.takeBytes()), res.statusCode, contentLength: res.contentLength, request: request, headers: res.headers, isRedirect: res.isRedirect, reasonPhrase: res.reasonPhrase);
    }

    try {
      return await Patience._race(whole(), () {
        if (p.stopped) return const Cancelled();
        return quiet.elapsed > (sent ? p.answer : Patience.still) ? http.ClientException('no answer in time', request.url) : null;
      });
    } catch (_) {
      if (!abort.isCompleted) abort.complete(); // lets the connection go, which may be what is dead
      rethrow;
    }
  }

  @override
  void close() => _inner.close();
}

/// The app's connections to the server. The phone's own network code can tell a dead one from a slow server,
/// if asked: what was sent and is not heard of in [_unheard] ends it, and so does silence while waiting.
http.Client lineClient() {
  final client = HttpClient()..connectionTimeout = const Duration(seconds: 20);
  client.connectionFactory = (uri, proxyHost, proxyPort) async {
    final ConnectionTask<Socket> task = proxyHost != null
        ? await Socket.startConnect(proxyHost, proxyPort!)
        : uri.isScheme('https')
            ? await SecureSocket.startConnect(uri.host, uri.port)
            : await Socket.startConnect(uri.host, uri.port);
    return ConnectionTask.fromSocket(task.socket.then((s) {
      watchLine(s);
      return s;
    }), task.cancel);
  };
  return IOClient(client);
}

const _unheard = Duration(seconds: 45);

/// The options of Linux, which Android is.
void watchLine(Socket s) {
  if (!Platform.isAndroid && !Platform.isLinux) return;
  const socket = 1, keepAlive = 9, tcp = 6, idle = 4, every = 5, times = 6, unacknowledged = 18;
  for (final (level, option, value) in [(socket, keepAlive, 1), (tcp, idle, 20), (tcp, every, 5), (tcp, times, 5), (tcp, unacknowledged, _unheard.inMilliseconds)]) {
    try {
      s.setRawOption(RawSocketOption.fromInt(level, option, value));
    } on Exception {
      // Not on this phone: the limits of [Patience] are still there.
    }
  }
}
