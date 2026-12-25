import 'dart:async';
import 'dart:math';

import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'api.dart';
import 'i18n.dart';
import 'on_screen_timer.dart';

/// A move, a copy or photos put in order (ADR 0107), which the server goes on with by itself (ADR 0104), as it was last seen.
class ServerWork {
  ServerWork.fromJson(Map<String, dynamic> j)
      : id = j['id'],
        copy = j['kind'] == 'copy',
        arrange = j['kind'] == 'arrange',
        state = j['state'] ?? 'running',
        items = j['items'] ?? 0,
        parentId = j['parent_id'] ?? '',
        folder = j['folder'] ?? '',
        went = j['went'] ?? 0,
        began = DateTime.fromMillisecondsSinceEpoch(j['started_at'] ?? 0),
        code = j['code'] ?? '',
        message = j['message'] ?? '',
        files = j['files'] ?? 0,
        doneFiles = j['done_files'] ?? 0,
        bytes = j['bytes'] ?? 0,
        doneBytes = j['done_bytes'] ?? 0;
  final String id, state, parentId, folder, code, message;
  final bool copy, arrange;
  final int items, went, files, doneFiles, bytes, doneBytes;
  final DateTime began;

  bool get running => state == 'running';

  /// How far, or null when nothing says it.
  double? get fraction => bytes > 0 ? min(1, doneBytes / bytes) : files > 0 ? min(1, doneFiles / files) : null;

  /// At its pace until [now], once that says something.
  Duration? left(DateTime now) {
    final spent = now.difference(began);
    return doneBytes == 0 || spent.inSeconds < 3 ? null : spent * ((bytes - doneBytes) / doneBytes);
  }
}

/// How it came to its end. cut: the server was started again in the middle.
enum WorkEnd { done, stopped, cut }

/// What the server moves and copies now, wherever that was begun, and how it ends.
class ServerWorks extends ChangeNotifier {
  static ServerWorks instance = ServerWorks();

  /// What is going on, oldest first.
  final going = <ServerWork>[];

  /// Hears of the end of one that was not begun here, or before the app was closed and opened again.
  void Function(ServerWork work)? over;

  final _asked = <String, Completer<WorkAnswer?>>{};
  Timer? _timer;
  bool _looking = false;

  /// Those begun here whose end was not said yet: said when the app is opened again, if they ended meanwhile.
  static const _begunKey = 'works-begun';
  Future<void> _begun(String id, {bool over = false}) async {
    final prefs = await SharedPreferences.getInstance(), now = prefs.getStringList(_begunKey) ?? const [];
    final next = [...now.where((x) => x != id), if (!over) id];
    await (next.isEmpty ? prefs.remove(_begunKey) : prefs.setStringList(_begunKey, next));
  }

  /// In one request; the server takes no more.
  static const most = 10000;

  /// Moves or copies [nodes] into the folder [to] and answers when that is over, however long it takes.
  Future<({ManyResult many, WorkEnd end})> run(Api api, List<Node> nodes, String to, {bool copy = false}) async {
    final done = <String>{}, refused = <Refused>[], now = <Node>[];
    var end = WorkEnd.done;
    for (var i = 0; i < nodes.length && end == WorkEnd.done; i += most) {
      final a = await _over(api, await api.startWork(nodes.sublist(i, min(i + most, nodes.length)), to, copy: copy));
      if (a == null) {
        end = WorkEnd.cut;
        break;
      }
      done.addAll(a.many.done);
      refused.addAll(a.many.refused);
      now.addAll(a.many.nodes);
      if (a.work?.state == 'stopped') end = WorkEnd.stopped;
    }
    return (many: (done: done, refused: refused, nodes: now), end: end);
  }

  /// Puts the phone's photos in order on the server as [how] says (ADR 0107), and answers when that is over.
  Future<({int went, List<Refused> refused, WorkEnd end})> arrange(Api api, Map<String, dynamic> how) async {
    final a = await _over(api, await api.arrange(how));
    if (a == null) return (went: 0, refused: const <Refused>[], end: WorkEnd.cut);
    return (went: a.went, refused: a.many.refused, end: a.work?.state == 'stopped' ? WorkEnd.stopped : WorkEnd.done);
  }

  /// The answer of one begun just now, when it is over. Null: the server was started again in the middle.
  Future<WorkAnswer?> _over(Api api, WorkAnswer a) async {
    final w = a.work;
    if (w == null) return a;
    unawaited(_begun(w.id));
    final last = _asked[w.id] = Completer<WorkAnswer?>();
    going.add(w);
    notifyListeners();
    _again(api, const Duration(milliseconds: 700));
    final answer = await last.future;
    if (answer?.work case final end? when end.state == 'failed') throw ApiError(500, end.code, t(end.message));
    return answer;
  }

  Future<void> stop(Api api, ServerWork w) async {
    try {
      await api.stopWork(w.id);
    } on ApiError catch (e) {
      if (e.status != 404) rethrow; // over meanwhile
    }
    await look(api);
  }

  void _again(Api api, Duration after) {
    _timer?.cancel();
    _timer = OnScreenTimer(after, () => unawaited(look(api)));
  }

  /// Asks how far it all is, and says of each that is over how it ended.
  Future<void> look(Api api) async {
    if (_looking) return;
    _looking = true;
    final before = [...going]; // what begins while the server answers is not in the answer yet
    try {
      final all = await api.works();
      for (final w in before) {
        final now = all.where((x) => x.id == w.id).firstOrNull;
        if (now?.running ?? false) continue;
        final asked = _asked[w.id];
        if (asked != null) {
          asked.complete(now == null ? null : await api.workOver(w.id)); // unreachable just then: asked for again
          _asked.remove(w.id);
          await _begun(w.id, over: true);
        } else if (now != null) {
          over?.call(now);
          await _begun(w.id, over: true);
        }
        going.remove(w);
      }
      final here = (await SharedPreferences.getInstance()).getStringList(_begunKey) ?? const [];
      for (final id in here) {
        final now = all.where((x) => x.id == id).firstOrNull;
        if (_asked.containsKey(id) || (now?.running ?? false)) continue;
        if (now != null) over?.call(now);
        await _begun(id, over: true);
      }
      final since = [for (final w in going) if (!before.contains(w) && !all.any((x) => x.id == w.id)) w];
      going
        ..clear()
        ..addAll(all.where((w) => w.running))
        ..addAll(since);
    } on Exception {
      // Not reached: asked again below, and what was going on stays as it was last seen. An older server knows of none.
    } finally {
      _looking = false;
      if (before.isNotEmpty || going.isNotEmpty) notifyListeners();
      if (going.isNotEmpty) _again(api, const Duration(seconds: 1));
    }
  }

  /// Signed out: what goes on is no longer this person's to see.
  void clear() {
    _timer?.cancel();
    going.clear();
    _asked.clear();
    unawaited(SharedPreferences.getInstance().then((p) => p.remove(_begunKey)));
    notifyListeners();
  }
}
