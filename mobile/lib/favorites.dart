import 'package:flutter/foundation.dart';

import 'api.dart';
import 'local_copy.dart';
import 'offline.dart';

/// Which files have a heart. Lists say so as they load; a tap shows at once, wherever the file is on
/// screen, and is taken back if the server says no.
class Favorites extends ChangeNotifier {
  static const _listing = 'list-favorites';
  static final instance = Favorites();
  final _now = <String, bool>{};

  /// Another account's, from now on.
  void clear() {
    _now.clear();
    notifyListeners();
  }

  bool of(Node n) => _now[n.id] ?? n.favorite;

  /// The files with a heart. With the server away, those of the last list that are on this phone: the
  /// others could not be opened. It fails when there is none of them, which is not the same as none with a heart.
  Future<List<Node>> list(Api api) async {
    try {
      final found = await api.favorites();
      await Offline.instance.saveListing(_listing, found);
      return found;
    } on ApiError catch (e) {
      if (e.status != 0) rethrow;
      final cached = await Offline.instance.listing(_listing);
      if (cached == null) rethrow; // never seen here: nobody knows that there are none
      final here = await onThePhone([for (final n in cached) n..ownershipUnknown = true]);
      if (here.isEmpty && cached.isNotEmpty) rethrow;
      return here;
    }
  }

  Future<void> toggle(Api api, Node n) async {
    final on = !of(n);
    _now[n.id] = on;
    notifyListeners();
    try {
      await api.setFavorite(n.id, on);
    } catch (_) {
      _now[n.id] = !on;
      notifyListeners();
      rethrow;
    }
  }
}
