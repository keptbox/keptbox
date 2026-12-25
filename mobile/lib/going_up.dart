import 'package:flutter/foundation.dart';

import 'backup_monitor.dart';

/// How far each photo and video of this phone is on its way up, for the mark in its own corner (the owner, 2026-12-22).
/// A change draws that corner and nothing else: with 800 on their way the page is as quick as with none.
class GoingUp extends ChangeNotifier {
  static final instance = GoingUp();
  final _waiting = <String>{}, _through = <String>{};
  var _parts = <String, double>{};
  final _said = Stopwatch();

  /// These were asked for by hand, and wait for their turn.
  void asked(Iterable<String> assets) {
    _waiting.addAll(assets);
    notifyListeners();
  }

  /// Those on their way now, and how far each is.
  void now(Map<String, double> parts) {
    final same = parts.length == _parts.length && parts.keys.every(_parts.containsKey);
    _parts = parts;
    if (same && _said.isRunning && _said.elapsedMilliseconds < 200) return; // not for every chunk
    _said
      ..reset()
      ..start();
    notifyListeners();
  }

  void through(String asset) {
    _waiting.remove(asset);
    _through.add(asset);
    notifyListeners();
  }

  /// Signed out.
  void clear() {
    _waiting.clear();
    _through.clear();
    _parts = {};
    notifyListeners();
  }

  /// The pages know by themselves now how it went with these.
  void forget(Iterable<String> assets) {
    for (final a in assets) {
      _waiting.remove(a);
      _through.remove(a);
      _parts.remove(a);
    }
    notifyListeners();
  }

  /// 0 to 1 while it goes; null when it does not go now. By hand or in a backup, here or in the background.
  double? part(String asset) {
    if (_parts[asset] case final part?) return part;
    final live = BackupMonitor.instance.live;
    if (live == null || live.inFolders) return null;
    for (final f in live.files) {
      if (f.key.startsWith('$asset@')) return f.fraction;
    }
    return null;
  }

  bool waits(String asset) => _waiting.contains(asset);

  /// It is there, though the page has not read that yet: it reads all of them again only now and then.
  bool isThrough(String asset) => _through.contains(asset) || (BackupMonitor.instance.live != null && _lately.contains(asset));

  List<SentFile>? _of;
  Set<String> _ids = const {};
  Set<String> get _lately {
    final recent = BackupMonitor.instance.recent;
    if (!identical(_of, recent)) {
      _of = recent;
      _ids = {for (final f in recent) if (!f.failed && f.vault == null && f.node != null) ?f.id};
    }
    return _ids;
  }
}
