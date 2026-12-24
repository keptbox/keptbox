import 'dart:convert';

import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'home_layout.dart' show movedPart, readParts;

/// How the parts of the Albums page are chosen (the owner chose two of the drawings, 2026-12-23): a small bar at the
/// bottom, as day, month and year have in Photos, or a menu in the page's title.
enum AlbumsLook { bar, menu }

/// How the Albums page looks, and which boxes stand before one's own albums, in which order: each person's own, kept on the
/// phone (ADR 0084).
class AlbumsLayout extends ChangeNotifier {
  AlbumsLayout._();
  static final instance = AlbumsLayout._();

  static const lookKey = 'albums-look', boxesKey = 'albums-boxes';

  static const defaultBoxes = [
    ('people', true),
    ('shared', false),
    ('phone', false),
    ('favorites', false),
    ('map', false),
    ('locked', false),
  ];

  AlbumsLook look = AlbumsLook.bar;
  List<(String, bool)> boxes = [...defaultBoxes];

  Iterable<String> get shown => boxes.where((b) => b.$2).map((b) => b.$1);

  Future<void> load() async {
    final p = await SharedPreferences.getInstance();
    look = AlbumsLook.values.asNameMap()[p.getString(lookKey)] ?? AlbumsLook.bar;
    boxes = readParts(p.getString(boxesKey), defaultBoxes);
    notifyListeners();
  }

  Future<void> choose(AlbumsLook to) => _change(() => look = to);
  Future<void> turn(String id, bool on) => _change(() => boxes = [for (final b in boxes) b.$1 == id ? (id, on) : b]);
  Future<void> move(int from, int to) => _change(() => boxes = movedPart(boxes, from, to));
  Future<void> reset() => _change(() {
        look = AlbumsLook.bar;
        boxes = [...defaultBoxes];
      });

  Future<void> _change(VoidCallback change) async {
    change();
    notifyListeners();
    final p = await SharedPreferences.getInstance();
    await p.setString(lookKey, look.name);
    await p.setString(boxesKey, jsonEncode([for (final b in boxes) {'id': b.$1, 'on': b.$2}]));
  }
}
