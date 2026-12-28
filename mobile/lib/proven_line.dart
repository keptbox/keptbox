import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math';
import 'dart:typed_data';

import 'connection.dart';
import 'share_in.dart' show platform;

/// Over https the certificate says who the server is. Over plain http nothing does, and an address like 192.168.1.5 is on every
/// network, as are Tailscale's while Tailscale is off. So each connection to such an address has to prove that the server is at its other
/// end before anything else goes over it (ADR 0026). It is the connection that does, not the address: a backup goes on for hours, and
/// the phone can be on another network a moment after the address was asked.

/// What the server proves itself with, for what is not asked through an Api: pictures, documents. Null until it is learned; set by [Connection].
String? lineProof;

/// How long the other end may take for it.
Duration proofWithin = const Duration(seconds: 10);

/// Whether anyone may be at this address, on another network.
bool needsProof(String address) => address.startsWith('http://') && (isHomeAddress(address) || isTailscaleAddress(address));

/// All of Dart's own connections in this isolate: pictures shown by the framework, documents.
class ProvenLines extends HttpOverrides {
  @override
  HttpClient createHttpClient(SecurityContext? context) => super.createHttpClient(context)
    ..connectionTimeout = const Duration(seconds: 20) // Android's own is two minutes, on a line that leads nowhere
    ..connectionFactory = provenLine(() => lineProof, context: context);
}

String _told = '';

/// Android's players open their connections themselves: they are told of whom to ask it too (HomeProof.kt). [at] are the server's
/// addresses. In the background, where nothing plays, there is nobody to tell.
Future<void> tellPlayers(List<String> at) async {
  final key = lineProof, bases = [for (final a in at) if (needsProof(a)) a], news = '$key $bases';
  if (news == _told) return;
  try {
    await platform.invokeMethod<void>('homeProof', {'key': key, 'at': bases});
    _told = news;
  } on Object {
    // No such side here: a test, or a run in the background.
  }
}

/// Opens the connections of an [HttpClient]. [proof] is the key, asked for with each; [opened] hears of each.
Future<ConnectionTask<Socket>> Function(Uri, String?, int?) provenLine(String? Function() proof, {SecurityContext? context, void Function(Socket)? opened}) => (uri, proxyHost, proxyPort) async {
      final ConnectionTask<Socket> task = proxyHost != null
          ? await Socket.startConnect(proxyHost, proxyPort!)
          : uri.isScheme('https')
              ? await SecureSocket.startConnect(uri.host, uri.port, context: context)
              : await Socket.startConnect(uri.host, uri.port);
      Socket? asking;
      var given = false;
      Future<Socket> open() async {
        final s = await task.socket, key = proof();
        opened?.call(s);
        if (key == null || !needsProof('$uri')) return s;
        asking = s;
        final line = proxyHost != null ? null : await _proven(s, uri, key);
        asking = null;
        if (line != null) return line;
        // It is the server, or a proxy before it, that wants a new connection for each question.
        s.destroy();
        if (proxyHost != null) throw const SocketException('a home address is not asked through a proxy');
        if (given) throw const SocketException('given up');
        final again = await Socket.connect(uri.host, uri.port);
        opened?.call(again);
        return again;
      }

      return ConnectionTask.fromSocket(open(), () {
        given = true;
        task.cancel();
        asking?.destroy();
      });
    };

/// [s] once whoever is at its other end has proved to be the server; null when it did, and closes the connection now.
Future<Socket?> _proven(Socket s, Uri uri, String key) async {
  final random = Random.secure();
  final nonce = base64Url.encode(List.generate(24, (_) => random.nextInt(256))).replaceAll('=', '');
  final api = uri.path.indexOf('/api/v1/'), at = api > 0 ? uri.path.substring(0, api) : '';
  final host = uri.host.contains(':') ? '[${uri.host}]' : uri.host;
  final answer = _Answer(), over = Completer<void>();
  void end([Object? e]) {
    if (over.isCompleted) return;
    e == null ? over.complete() : over.completeError(e);
  }

  final sub = s.listen((part) {
    try {
      if (answer.add(part)) end();
    } on FormatException {
      end(const SocketException('no answer of a server'));
    }
  }, onError: end, onDone: () => answer.ended() ? end() : end(const SocketException('the connection was ended')));
  try {
    s.write('GET $at/api/v1/server/proof?nonce=$nonce HTTP/1.1\r\nHost: $host:${uri.port}\r\nAccept-Encoding: identity\r\n\r\n');
    await over.future.timeout(proofWithin, onTimeout: () => throw const SocketException('the server did not say who it is'));
    sub.pause();
    if (!await _signed(answer, key, nonce)) throw const SocketException('another device answers at the address of the server');
  } catch (_) {
    unawaited(sub.cancel());
    s.destroy();
    unawaited(s.done.catchError((_) {}));
    rethrow;
  }
  if (answer.closes) {
    unawaited(sub.cancel());
    return null;
  }
  return _ProvenSocket(s, sub);
}

Future<bool> _signed(_Answer answer, String key, String nonce) async {
  if (answer.status != 200) return false;
  try {
    final said = jsonDecode(utf8.decode(answer.body));
    return said is Map && said['proof'] is String && said['proof'] == await proofOf(key, nonce);
  } on FormatException {
    return false;
  }
}

/// The one short answer read by hand, as the connection it comes over is used for more afterwards.
class _Answer {
  static const _most = 8 << 10;
  final _all = BytesBuilder();
  int? status;
  int? _length;
  bool _chunked = false, closes = false;
  int _bodyAt = 0;
  List<int> body = const [];

  /// Whether it is all there.
  bool add(List<int> part) {
    _all.add(part);
    if (_all.length > _most) throw const FormatException('too long');
    final bytes = _all.toBytes();
    if (status == null && !_head(bytes)) return false;
    if (_length case final n?) {
      if (bytes.length < _bodyAt + n) return false;
      body = bytes.sublist(_bodyAt, _bodyAt + n);
      if (bytes.length > _bodyAt + n) closes = true; // more than was asked for: not a connection to go on with
      return true;
    }
    return _chunked && _chunks(bytes);
  }

  /// The connection ended: that is the end of an answer that did not say its length.
  bool ended() {
    if (status == null || _length != null || _chunked) return false;
    body = _all.toBytes().sublist(_bodyAt);
    return closes = true;
  }

  bool _head(Uint8List bytes) {
    final text = latin1.decode(bytes), end = text.indexOf('\r\n\r\n');
    if (end < 0) return false;
    final lines = text.substring(0, end).split('\r\n'), first = RegExp(r'^HTTP/1\.([01]) (\d{3})\b').firstMatch(lines.first);
    if (first == null) throw const FormatException('not http');
    status = int.parse(first.group(2)!);
    closes = first.group(1) == '0';
    for (final line in lines.skip(1)) {
      final cut = line.indexOf(':');
      if (cut < 0) continue;
      final value = line.substring(cut + 1).trim().toLowerCase();
      switch (line.substring(0, cut).toLowerCase()) {
        case 'content-length':
          _length = int.parse(value);
          if (_length! < 0 || _length! > _most) throw const FormatException('too long');
        case 'transfer-encoding':
          _chunked = value == 'chunked';
        case 'connection':
          if (value == 'close') closes = true;
      }
    }
    if (_chunked) _length = null;
    _bodyAt = end + 4;
    return true;
  }

  bool _chunks(Uint8List bytes) {
    final text = latin1.decode(bytes), out = BytesBuilder();
    for (var at = _bodyAt;;) {
      final line = text.indexOf('\r\n', at);
      if (line < 0) return false;
      final n = int.parse(text.substring(at, line).split(';').first.trim(), radix: 16), from = line + 2;
      if (n < 0 || n > _most) throw const FormatException('too long');
      if (bytes.length < from + n + 2) return false;
      if (n == 0) {
        body = out.takeBytes();
        if (bytes.length != from + 2) closes = true;
        return true;
      }
      out.add(bytes.sublist(from, from + n));
      at = from + n + 2;
    }
  }
}

/// A connection something was read from already, as if new.
class _ProvenSocket extends Stream<Uint8List> implements Socket {
  _ProvenSocket(this._s, StreamSubscription<Uint8List> sub) {
    _in = StreamController(sync: true, onListen: sub.resume, onPause: sub.pause, onResume: sub.resume, onCancel: sub.cancel);
    sub
      ..onData(_in.add)
      ..onError(_in.addError)
      ..onDone(_in.close);
  }

  final Socket _s;
  late final StreamController<Uint8List> _in;

  @override
  StreamSubscription<Uint8List> listen(void Function(Uint8List)? onData, {Function? onError, void Function()? onDone, bool? cancelOnError}) => _in.stream.listen(onData, onError: onError, onDone: onDone, cancelOnError: cancelOnError);

  @override
  Encoding get encoding => _s.encoding;
  @override
  set encoding(Encoding e) => _s.encoding = e;
  @override
  void add(List<int> data) => _s.add(data);
  @override
  void addError(Object error, [StackTrace? stackTrace]) => _s.addError(error, stackTrace);
  @override
  Future<dynamic> addStream(Stream<List<int>> stream) => _s.addStream(stream);
  @override
  void write(Object? object) => _s.write(object);
  @override
  void writeAll(Iterable<dynamic> objects, [String separator = '']) => _s.writeAll(objects, separator);
  @override
  void writeCharCode(int charCode) => _s.writeCharCode(charCode);
  @override
  void writeln([Object? object = '']) => _s.writeln(object);
  @override
  Future<dynamic> flush() => _s.flush();
  @override
  Future<dynamic> close() => _s.close();
  @override
  Future<dynamic> get done => _s.done;
  @override
  void destroy() => _s.destroy();
  @override
  InternetAddress get address => _s.address;
  @override
  InternetAddress get remoteAddress => _s.remoteAddress;
  @override
  int get port => _s.port;
  @override
  int get remotePort => _s.remotePort;
  @override
  bool setOption(SocketOption option, bool enabled) => _s.setOption(option, enabled);
  @override
  Uint8List getRawOption(RawSocketOption option) => _s.getRawOption(option);
  @override
  void setRawOption(RawSocketOption option) => _s.setRawOption(option);
}
