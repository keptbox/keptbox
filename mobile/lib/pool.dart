import 'dart:async';
import 'dart:math';

import 'package:shared_preferences/shared_preferences.dart';

const uploadWidthKey = 'upload-at-once';

/// How many files go up at once. Measured against a server on NVMe, with nothing in between: 4 MB photos
/// peak at 8 (675 MB/s), 32 give 526 and 64 give 391, and small files stay level from 4. So more only
/// helps where each file spends long on the way, on a remote connection: 16 is the most that can pay.
/// Six fills a home connection with photos, and does not bury a small server.
const maxUploadWidth = 16, defaultUploadWidth = 5; // the owner's choice (K701); up to 16 by hand

/// For as long as something wants the whole line, such as the night's backup: at least so many at once.
int? widthAtLeast;
Future<int> uploadWidth() async => max(widthAtLeast ?? 1, ((await SharedPreferences.getInstance()).getInt(uploadWidthKey) ?? defaultUploadWidth).clamp(1, maxUploadWidth));

/// Runs [work] for each item, at most [width] at a time, starting them in order. No new one starts
/// once [stop] says so. The first error ends the run once the ones under way are done, and is thrown.
Future<void> eachAtOnce<T>(Iterable<T> items, int width, Future<void> Function(T) work, {bool Function()? stop}) async {
  final next = items.iterator;
  Object? error;
  StackTrace? trace;
  Future<void> lane() async {
    while (error == null && !(stop?.call() ?? false) && next.moveNext()) {
      final item = next.current;
      try {
        await work(item);
      } catch (e, s) {
        error ??= e;
        trace ??= s;
      }
    }
  }

  await Future.wait([for (var i = 0; i < max(1, width); i++) lane()]);
  if (error != null) Error.throwWithStackTrace(error!, trace!);
}

/// Bytes in memory at once, whatever the setting says: 16 big videos at 8 MB a piece would take a small
/// phone down. Small photos never wait for this.
class MemoryBudget {
  MemoryBudget(this.limit);
  final int limit;
  int used = 0;
  final _waiting = <(int, Completer<void>)>[];

  Future<void> take(int bytes) async {
    if (used + bytes <= limit || used == 0) {
      used += bytes;
      return;
    }
    final turn = Completer<void>();
    _waiting.add((bytes, turn));
    await turn.future;
  }

  void give(int bytes) {
    used -= bytes;
    while (_waiting.isNotEmpty && (used + _waiting.first.$1 <= limit || used == 0)) {
      final (next, turn) = _waiting.removeAt(0);
      used += next;
      turn.complete();
    }
  }
}
