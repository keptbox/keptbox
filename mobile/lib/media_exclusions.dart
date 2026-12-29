import 'package:flutter/foundation.dart';

import 'api.dart';

/// The folders left out of Photos (K1704): All, Photos, Videos, the map and On this day leave them out;
/// the files stay where they are. One list for the whole Photos page, on the server as `media`. Kept here
/// once read, so that a folder's menu can say at once whether it shows there; Photos listens, and loads
/// again when it changes.
///
/// And the folders Photos is kept to (2026-12-05, the owner: leaving out folder after folder was tiring):
/// with any, Photos shows only what is inside them, less what is left out.
class MediaExclusions extends ChangeNotifier {
  static final instance = MediaExclusions();

  /// Null until read.
  Set<String>? ids;

  /// The folders Photos is kept to; empty: all of them, or an older server. Null until read.
  Set<String>? kept;

  int _account = 0; // an answer for the one before says nothing

  /// Another account's, from now on.
  void clear() {
    _account++;
    ids = kept = null;
    notifyListeners();
  }

  Future<Set<String>> load(Api api) async {
    final mine = _account;
    final both = await Future.wait([api.excluded('media'), api.inclusions('media').then((e) => e.folders, onError: (Object e) => e is ApiError && e.status == 404 ? <Node>[] : throw e)]);
    if (mine != _account) return {for (final n in both[0]) n.id};
    ids = {for (final n in both[0]) n.id};
    kept = {for (final n in both[1]) n.id};
    notifyListeners();
    return ids!;
  }

  /// What the server now leaves out, once a list was saved elsewhere (the Excluded folders page).
  void saved(Iterable<Node> folders) {
    ids = {for (final n in folders) n.id};
    notifyListeners();
  }

  /// What Photos is now kept to, once saved elsewhere.
  void savedKept(Iterable<Node> folders) {
    kept = {for (final n in folders) n.id};
    notifyListeners();
  }

  /// Something else that Photos shows changed: a folder shared with me shown there or not (K1710).
  void changed() => notifyListeners();

  /// Whether a folder's photos are on Photos, given the folders above it ([above], from the top down): not
  /// left out itself, and, when Photos is kept to some folders, inside one of them.
  bool shows(String folder, List<String> above) {
    if (ids?.contains(folder) ?? false) return false;
    final k = kept ?? const {};
    return k.isEmpty || k.contains(folder) || above.any(k.contains);
  }

  /// Leaves [folder] out of Photos, or shows it there again. When Photos is kept to some folders, showing one
  /// outside them adds it to them, and hiding one of them takes it away (left out too if one above it is
  /// still kept to, or if it was the last).
  Future<void> show(Api api, String folder, bool shown, {List<String> above = const []}) async {
    if (ids == null) await load(api);
    final out = {...ids!}, k = {...?kept};
    final under = above.any(k.contains);
    if (shown) {
      out.remove(folder);
      if (k.isNotEmpty && !under && !k.contains(folder)) savedKept(await api.setInclusions('media', [...k, folder]).then((e) => e.folders));
    } else {
      // The last one kept to stays so, left out: none kept to would put every folder back on Photos.
      if (k.length > 1 && k.remove(folder)) {
        savedKept(await api.setInclusions('media', k.toList()).then((e) => e.folders));
        if (!under) return notifyListeners(); // outside every folder Photos is kept to now
      }
      out.add(folder);
    }
    saved(await api.setExcluded('media', out.toList()));
  }
}
