import 'dart:convert';

import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

/// What Home shows and in which order, and which tiles Mine has (K1744, K1746): each person's own, kept on
/// the phone. Parts and tiles not known (an older or newer app) are left out; new ones come in where they
/// belong, as their default says.
class HomeLayout extends ChangeNotifier {
  HomeLayout._();
  static final instance = HomeLayout._();

  static const partsKey = 'home-parts', tilesKey = 'home-tiles';

  /// Home's parts, in their first order, and whether each shows at first.
  static const defaultParts = [
    ('space', true), // the space used, and the backup's line under it
    ('photos', true), // photos on KeptBox
    ('latest', true), // added to KeptBox
    ('mine', true),
    ('search', true), // the search bar: where one wants it, as the rest, and here to start with (the owner, 2026-12-26)
    ('server', true), // on your server, by kind
    ('memories', false), // on this day
    ('albums', false),
    ('people', false),
    ('favorites', false),
    ('shared', false), // shared with me
    ('recent', false),
  ];

  /// Mine's tiles, likewise.
  static const defaultTiles = [
    ('favorites', true),
    ('phone', true),
    ('music', true), // the pages of songs, albums and artists (ADR 0077)
    ('trash', true),
    ('people', true),
    ('vault', true),
    ('albums', false),
    ('shared', false),
    ('links', false),
    ('recent', false),
    ('transfers', false),
    ('cleanup', false),
    ('map', false),
    ('locked', false),
  ];

  List<(String, bool)> parts = [...defaultParts];
  List<(String, bool)> tiles = [...defaultTiles];

  /// Where the search bar stands: by itself among the parts, or under the title of Mine or of On your server (the owner,
  /// 2026-12-23). While that part does not show, by itself.
  String searchIn = 'own';
  static const searchInKey = 'home-search-in', searchPlaces = ['own', 'mine', 'server'];

  Future<void> putSearch(String where) async {
    searchIn = where;
    notifyListeners();
    await (await SharedPreferences.getInstance()).setString(searchInKey, where);
  }

  Iterable<String> get shownParts => parts.where((p) => p.$2).map((p) => p.$1);
  Iterable<String> get shownTiles => tiles.where((p) => p.$2).map((p) => p.$1);
  bool shows(String part) => parts.any((p) => p.$1 == part && p.$2);

  Future<void> load() async {
    final p = await SharedPreferences.getInstance();
    parts = readParts(p.getString(partsKey), defaultParts);
    tiles = readParts(p.getString(tilesKey), defaultTiles);
    final where = p.getString(searchInKey);
    searchIn = searchPlaces.contains(where) ? where! : 'own';
    // For one build the search bar had a choice of its own: at the top, with Mine (at the top without it), or hidden. That is where it starts.
    if (p.getString('home-search') case final was?) {
      final at = parts.indexWhere((x) => x.$1 == 'search'), mine = parts.indexWhere((x) => x.$1 == 'mine');
      if (was == 'mine' && shows('mine')) {
        parts = movedPart(parts, at, at < mine ? mine - 1 : mine);
      } else if (was != 'hidden') {
        parts = movedPart(parts, at, 0);
      }
      if (was == 'hidden') parts = [for (final x in parts) x.$1 == 'search' ? ('search', false) : x];
      await _save();
      await p.remove('home-search');
    }
    await p.remove('bottom-search');
    notifyListeners();
  }

  Future<void> _save() async {
    final p = await SharedPreferences.getInstance();
    await p.setString(partsKey, jsonEncode([for (final x in parts) {'id': x.$1, 'on': x.$2}]));
    await p.setString(tilesKey, jsonEncode([for (final x in tiles) {'id': x.$1, 'on': x.$2}]));
  }

  Future<void> turnPart(String id, bool on) => _change(() => parts = [for (final x in parts) x.$1 == id ? (id, on) : x]);
  Future<void> turnTile(String id, bool on) => _change(() => tiles = [for (final x in tiles) x.$1 == id ? (id, on) : x]);
  Future<void> movePart(int from, int to) => _change(() => parts = movedPart(parts, from, to));
  Future<void> moveTile(int from, int to) => _change(() => tiles = movedPart(tiles, from, to));

  Future<void> reset() async {
    await putSearch('own');
    await _change(() {
      parts = [...defaultParts];
      tiles = [...defaultTiles];
    });
  }

  Future<void> _change(VoidCallback change) async {
    change();
    notifyListeners();
    await _save();
  }
}

/// What was saved, in its order, then whatever it did not know of, each where its default puts it.
List<(String, bool)> readParts(String? saved, List<(String, bool)> defaults) {
  final known = {for (final d in defaults) d.$1: d.$2};
  final out = <(String, bool)>[];
  try {
    for (final e in (jsonDecode(saved ?? '[]') as List)) {
      final id = e['id'] as String;
      if (known.containsKey(id) && !out.any((o) => o.$1 == id)) out.add((id, e['on'] == true));
    }
  } on Object {
    return [...defaults]; // something unreadable counts as nothing
  }
  for (var i = 0; i < defaults.length; i++) {
    final d = defaults[i];
    if (out.any((o) => o.$1 == d.$1)) continue;
    out.insert(i < out.length ? i : out.length, d);
  }
  return out;
}

/// [to] is where it ends up, as onReorderItem says it.
List<(String, bool)> movedPart(List<(String, bool)> list, int from, int to) {
  final out = [...list];
  final item = out.removeAt(from);
  out.insert(to.clamp(0, out.length), item);
  return out;
}
