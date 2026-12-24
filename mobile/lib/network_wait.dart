import 'dart:async';
import 'dart:io';

import 'package:connectivity_plus/connectivity_plus.dart';
import 'package:flutter/foundation.dart' show setEquals;
import 'package:http/http.dart' as http;

import 'api.dart';

/// Whether [e] says the server could not be reached, rather than that it refused: no network, or a proxy
/// in front of a server that is restarting (a 502, 504, or a 503 that is not the server's own words). Such
/// a transfer waits and goes on; one the server refused fails (K1112).
bool unreachable(Object e) {
  if (e is SocketException || e is http.ClientException || e is TimeoutException) return true;
  if (e is! ApiError) return false;
  if (e.status == 0) return e.code == 'network';
  return e.status == 502 || e.status == 504 || (e.status == 503 && e.code == 'http_error');
}

/// Waits until the phone has a network again, or [most] at the latest, to try once more then: a network
/// the phone has is not always one that reaches the server. [stop] ends the wait early, checked each second
/// (a pause or a cancel). Replaced in tests.
Future<void> Function({bool Function()? stop, Duration most}) untilOnline = _untilOnline;

Future<void> _untilOnline({bool Function()? stop, Duration most = const Duration(seconds: 15)}) async {
  final done = Completer<void>();
  void end() {
    if (!done.isCompleted) done.complete();
  }

  final timer = Timer(most, end);
  final tick = Timer.periodic(const Duration(seconds: 1), (_) {
    if (stop?.call() ?? false) end();
  });
  StreamSubscription<List<ConnectivityResult>>? sub;
  try {
    // The first word is how it is already, said the moment one listens, and the same one comes again with every change
    // of strength: only another network is news. Taken for one, a server that was away was asked many times a second.
    var was = {...await Connectivity().checkConnectivity().timeout(const Duration(seconds: 2))};
    sub = Connectivity().onConnectivityChanged.listen((kinds) {
      final now = {...kinds};
      if (kinds.any((k) => k != ConnectivityResult.none) && !setEquals(now, was)) end();
      was = now;
    }, onError: (_) {});
  } catch (_) {
    // No plugin (tests, or a phone without it): the timer alone.
  }
  try {
    await done.future;
  } finally {
    timer.cancel();
    tick.cancel();
    await sub?.cancel();
  }
}
