import 'dart:convert';
import 'dart:io';

import 'package:flutter/foundation.dart' show mapEquals;

import 'api.dart';
import 'long_lists.dart' show listsPlace;
import 'phone_copies.dart';
import 'phone_media.dart';

typedef PhotoPage = ({List<Node> items, bool more});

class PhotoLane {
  PhotoLane(this.video, this.local, this.fetch);

  /// One that is there whole from the start: the list kept on the phone.
  PhotoLane.whole(this.video, List<Node> all) : local = false, fetch = _none {
    _take(all);
    more = false;
  }
  static Future<PhotoPage> _none(Node? last, int offset) async => (items: const <Node>[], more: false);

  final bool video, local;
  final Future<PhotoPage> Function(Node? last, int offset) fetch;
  final items = <Node>[];
  final _positions = <String, int>{};
  bool more = true;
  int _offset = 0;
  Node? last;

  Future<void> advance() async {
    if (!more) return;
    final page = await fetch(last, _offset);
    more = page.more && page.items.isNotEmpty && page.items.last.id != last?.id;
    _take(page.items);
  }

  void _take(List<Node> page) {
    if (page.isNotEmpty) last = page.last;
    for (final n in page) {
      if (!_positions.containsKey(n.id)) {
        _positions[n.id] = _offset;
        items.add(n);
      }
      _offset++;
    }
  }

  /// Keep the already loaded tail when the refreshed page joins it. The
  /// shared row gives the change in offset for the next server request.
  void keepOlderFrom(PhotoLane previous) {
    final boundary = last;
    if (!more || boundary == null) return;
    final join = previous.items.indexWhere((n) => n.id == boundary.id && n.when == boundary.when);
    if (join < 0) return;
    // A page can overlap a previous page. Count its raw rows for the offset.
    final shift = _offset - previous._positions[boundary.id]! - 1;
    _offset = previous._offset + shift;
    for (final n in previous.items.skip(join + 1)) {
      if (_positions.containsKey(n.id)) continue;
      _positions[n.id] = previous._positions[n.id]! + shift;
      items.add(n);
    }
    last = previous.last;
    more = previous.more;
  }
}

/// Which photos of the server were on this phone the last time: the phone is asked again at each opening, and until it
/// has answered the marks on the photos are as they were, not clouds that turn into something else (2026-12-23).
class PhotoMarks {
  PhotoMarks([this._place]);
  static PhotoMarks instance = PhotoMarks();
  static const file = 'photo-marks.json';
  final Future<Directory> Function()? _place;
  Map<String, int>? _sizes;

  /// What is known so far: read as the app starts, before the photos ask.
  Map<String, int> get now => _sizes ?? const {};

  Future<File> get _file async => File('${(await (_place ?? listsPlace)()).path}/$file');

  /// Asset and size.
  Future<Map<String, int>> kept() async {
    if (_sizes case final s?) return s;
    try {
      final s = (jsonDecode(await (await _file).readAsString()) as Map).cast<String, int>();
      return _sizes ??= {...s};
    } on Object {
      return _sizes ??= {}; // the first time, or half written: the phone is asked anyway
    }
  }

  Future<void> forget() async {
    _sizes = null;
    try {
      await (await _file).delete();
    } on Object {
      // Never written.
    }
  }

  Future<void> keep(Map<String, int> sizes) async {
    if (mapEquals(sizes, _sizes)) return;
    _sizes = sizes;
    try {
      await (await _file).writeAsString(jsonEncode(sizes));
    } on Object {
      // Only a shortcut for the next opening.
    }
  }
}

class PhotoTimeline {
  PhotoTimeline(this.lanes, this.status, {this.library, this._was});
  final Map<String, int>? _was;
  Map<String, int> get was => _was ?? PhotoMarks.instance.now;
  final List<PhotoLane> lanes;
  final PhoneLibrary? library;
  PhotoStatus status;
  final _present = <String, int>{};

  Iterable<PhotoLane> _sources(String tab) => lanes.where((lane) => switch (tab) {
    'photos' => !lane.video,
    'videos' => lane.video,
    _ => true,
  });

  Iterable<PhotoLane> pending(String tab) => _sources(tab).where((l) => l.more);

  // The newest unread boundary limits what we can show. Keep the raw
  // boundary even if every row in a page pairs with another source.
  static int _edge(PhotoLane lane) => lane.last?.whenMs ?? 9007199254740991;

  Future<void> next(String tab) async {
    final waiting = pending(tab).toList();
    if (waiting.isEmpty) return;
    final edge = waiting.map(_edge).reduce((a, b) => a > b ? a : b);
    await Future.wait([for (final lane in waiting) if (_edge(lane) == edge) lane.advance()]);
  }

  Future<void> checkCopies() async {
    final ids = <String>{};
    for (final lane in lanes) {
      for (final n in lane.items) {
        if (n is PhonePhoto) {
          _present[n.asset] = n.size;
        } else if (status.links[n.id] case final receipt? when !_present.containsKey(receipt.asset)) {
          ids.add(receipt.asset);
        }
      }
    }
    ids.removeAll(_present.keys);
    if (ids.isEmpty) return;
    try {
      final found = await (library ?? PhoneLibrary.instance).present(ids.toList());
      for (final id in ids) {
        _present.putIfAbsent(id, () => found[id] ?? -1);
      }
    } on Exception {
      // A failed lookup can be retried with the next page.
    }
  }

  /// For [PhotoMarks]: what the phone said now, and of what it was not asked about what was known before.
  Map<String, int> get marks {
    final out = <String, int>{};
    for (final r in status.links.values) {
      final size = _present[r.asset] ?? was[r.asset] ?? -1;
      if (size >= 0) out[r.asset] = size;
    }
    return out;
  }

  String? assetOf(Node n) {
    if (n is PhonePhoto) return n.asset;
    final receipt = status.links[n.id];
    return receipt != null && receiptMatches(receipt, n) && n.isOf(_present[receipt.asset] ?? was[receipt.asset] ?? -1)
        ? receipt.asset
        : null;
  }

  static bool receiptMatches(PhotoReceipt receipt, Node n) =>
      !n.isDir && n.trashedAt == null && !n.ofOthers && n.album == null &&
      (receipt.size < 0 || n.isOf(receipt.size));

  String tileId(Node n) => switch (n) {
    PhonePhoto() => n.id,
    _ => switch (assetOf(n)) {
      final asset? => 'phone:$asset',
      null => n.id,
    },
  };

  PhotoBadge? badge(Node n) => n is PhonePhoto
      ? status.assetBadge(n.asset, n.bucket, n.size) ?? PhotoBadge.notBackedUp
      : assetOf(n) == null ? PhotoBadge.server : PhotoBadge.backedUp;

  /// The three tabs at once. With nothing left to read, the third is the first two together: a photo and a film are
  /// never the same one, and putting tens of thousands in order a third time would be felt.
  ({List<Node> photos, List<Node> videos, List<Node> all}) tabs() {
    final photos = rows('photos'), videos = rows('videos');
    return (
      photos: photos,
      videos: videos,
      all: pending('all').isEmpty ? _merge([_inOrder(photos, null), _inOrder(videos, null)]) : rows('all'),
    );
  }

  static int _compare((int, Node) a, (int, Node) b) => a.$1 != b.$1 ? (a.$1 > b.$1 ? -1 : 1) : a.$2.id.compareTo(b.$2.id);

  // Newest first, down to the edge. A list comes in that order already, but for photos of one moment: looking costs a
  // hundredth of sorting.
  static List<(int, Node)> _inOrder(List<Node> items, int? edge) {
    final out = <(int, Node)>[];
    var sorted = true;
    for (final n in items) {
      final row = (n.whenMs, n);
      if (edge != null && row.$1 < edge) break;
      if (sorted && out.isNotEmpty && _compare(out.last, row) > 0) sorted = false;
      out.add(row);
    }
    if (!sorted) out.sort(_compare);
    return out;
  }

  static List<Node> _merge(List<List<(int, Node)>> lists) {
    final at = List.filled(lists.length, 0), out = <Node>[];
    while (true) {
      var first = -1;
      for (var i = 0; i < lists.length; i++) {
        if (at[i] < lists[i].length && (first < 0 || _compare(lists[i][at[i]], lists[first][at[first]]) < 0)) first = i;
      }
      if (first < 0) return out;
      out.add(lists[first][at[first]++].$2);
    }
  }

  List<Node> rows(String tab) {
    final sources = _sources(tab);
    final waiting = pending(tab);
    final edge = waiting.isEmpty ? null : waiting.map(_edge).reduce((a, b) => a > b ? a : b);
    final rows = _merge([for (final source in sources) _inOrder(source.items, edge)]);
    final merged = <String, Node>{};
    for (final n in rows) {
      final key = tileId(n);
      final first = merged[key];
      if (n.isDir || n.trashedAt != null) continue;
      if (first == null) {
        merged[key] = n;
      } else if (first is PhonePhoto && n is! PhonePhoto) {
        // Keep the date and position that already appeared. Open the server
        // copy once the filtered listing has actually returned it.
        merged[key] = n.whenMs == first.whenMs ? n : _DatedCopy(n, first.when);
      }
    }
    return merged.values.toList();
  }
}

class _DatedCopy extends Node {
  _DatedCopy(Node node, this.when)
      : super(node.id, node.name, node.isDir, node.size, node.mime, node.rev, node.mtime,
            parentId: node.parentId, durationMs: node.durationMs, takenAt: node.takenAt,
            thumbhash: node.thumbhash, editedFrom: node.editedFrom, favorite: node.favorite);
  @override
  final DateTime when;
  @override
  int get whenMs => when.millisecondsSinceEpoch;
}
