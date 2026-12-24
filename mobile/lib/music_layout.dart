import 'dart:convert';

import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'home_layout.dart' show movedPart, readParts;

/// What stands over the songs on the first page of Music, in which order, and which quick tiles: each person's own, kept on
/// the phone, as Home's parts are (ADR 0097).
class MusicLayout extends ChangeNotifier {
  MusicLayout._();
  static final instance = MusicLayout._();

  static const partsKey = 'music-parts', tilesKey = 'music-tiles';

  static const defaultParts = [
    ('tiles', true),
    ('albums', true),
    ('most', true),
    ('artists', false),
    ('played', false), // recently played
    ('new', false), // recently added
    ('loved', false),
    ('folders', false),
  ];

  static const defaultTiles = [
    ('shuffle', true),
    ('loved', true),
    ('week', true),
    ('new', true),
    ('most', false),
    ('played', false),
  ];

  List<(String, bool)> parts = [...defaultParts], tiles = [...defaultTiles];

  Iterable<String> get shownParts => parts.where((p) => p.$2).map((p) => p.$1);
  Iterable<String> get shownTiles => tiles.where((p) => p.$2).map((p) => p.$1);

  Future<void> load() async {
    final p = await SharedPreferences.getInstance();
    parts = readParts(p.getString(partsKey), defaultParts);
    tiles = readParts(p.getString(tilesKey), defaultTiles);
    notifyListeners();
  }

  Future<void> turnPart(String id, bool on) => _change(() => parts = [for (final x in parts) x.$1 == id ? (id, on) : x]);
  Future<void> turnTile(String id, bool on) => _change(() => tiles = [for (final x in tiles) x.$1 == id ? (id, on) : x]);
  Future<void> movePart(int from, int to) => _change(() => parts = movedPart(parts, from, to));
  Future<void> moveTile(int from, int to) => _change(() => tiles = movedPart(tiles, from, to));
  Future<void> reset() => _change(() {
        parts = [...defaultParts];
        tiles = [...defaultTiles];
      });

  Future<void> _change(VoidCallback change) async {
    change();
    notifyListeners();
    final p = await SharedPreferences.getInstance();
    await p.setString(partsKey, jsonEncode([for (final x in parts) {'id': x.$1, 'on': x.$2}]));
    await p.setString(tilesKey, jsonEncode([for (final x in tiles) {'id': x.$1, 'on': x.$2}]));
  }
}
