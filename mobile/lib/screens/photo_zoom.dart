import 'dart:async';

import 'package:flutter/foundation.dart' show ValueListenable;
import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart' show RenderSliver;
import 'package:shared_preferences/shared_preferences.dart';

import '../api.dart';
import '../i18n.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart' show PillBar;

String dayOf(MaterialLocalizations words, DateTime d) {
  d = d.toLocal();
  final now = DateTime.now(), day = DateTime(d.year, d.month, d.day), today = DateTime(now.year, now.month, now.day);
  if (day == today) return t('Today');
  if (day == DateTime(now.year, now.month, now.day - 1)) return t('Yesterday');
  return words.formatMediumDate(d);
}

const photoGap = 2.0, _dayHeight = 56.0, _monthHeight = 64.0;

// A list otherwise guesses its length from the rows it has drawn, and the guess moves as one scrolls.
// Here the length is known, and the date rail and going to a photo both count on it.
class _PhotoRowsDelegate extends SliverChildBuilderDelegate {
  _PhotoRowsDelegate(super.builder, {required this.total, required int count}) : super(childCount: count);
  final double total;

  @override
  double? estimateMaxScrollOffset(int firstIndex, int lastIndex, double leadingScrollOffset, double trailingScrollOffset) => total;
}

class PhotoRow {
  PhotoRow(this.height, {this._day, this.heading, this.when});
  final double height;
  final String Function()? _day;
  /// Written when it is drawn: a long list has thousands of days, and few are ever seen.
  late final String? day = _day?.call();
  final String? heading;
  final DateTime? when; // of a month heading: where the rail puts its marks
  final nodes = <Node>[];
}

class PhotoGridSliver extends StatelessWidget {
  const PhotoGridSliver({super.key, required this.rows, required this.columns, required this.tile, this.map = false});

  final List<PhotoRow> rows;
  final int columns;
  final Widget Function(Node) tile;
  final bool map;

  @override
  Widget build(BuildContext context) => SliverVariedExtentList(
    itemExtentBuilder: (i, _) => i < rows.length ? rows[i].height : null,
    delegate: _PhotoRowsDelegate(total: rows.fold(0, (a, r) => a + r.height), count: rows.length, (_, i) {
      final row = rows[i];
      if (row.height == 0) return const SizedBox();
      if (row.nodes.isEmpty) {
        if (map) {
          return Padding(
            padding: const EdgeInsets.fromLTRB(Gap.screen, 14, Gap.screen, 8),
            child: Text(row.day ?? row.heading!, maxLines: 1, style: const TextStyle(color: Colors.white70, fontSize: 14, fontWeight: FontWeight.w600)),
          );
        }
        final day = row.day != null;
        return Padding(
          padding: day ? const EdgeInsets.fromLTRB(Gap.screen, 18, Gap.screen, 10) : const EdgeInsets.fromLTRB(Gap.screen, 22, Gap.screen, 4),
          child: Text(row.day ?? row.heading!, maxLines: 1, style: day ? context.type.titleSmall : context.type.headlineSmall),
        );
      }
      final side = map ? photoGap : 0.0;
      return Padding(
        padding: EdgeInsets.fromLTRB(side, 0, side, photoGap),
        child: Row(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          spacing: photoGap,
          children: [
            for (final n in row.nodes) Expanded(child: tile(n)),
            for (var k = row.nodes.length; k < columns; k++) const Spacer(),
          ],
        ),
      );
    }),
  );
}

Future<void> saveColumns(String key, int columns) async {
  await (await SharedPreferences.getInstance()).setInt(key, columns);
}

/// How photos are grouped, chosen on the bar at the bottom, in reading order: Day, Month, Year (the owner,
/// 2026-12-20). A pinch changes only how many go across, within the level's own range; each level keeps its own.
enum PhotoLevel {
  day(3, 2, 10), // days as one likes, no real limit (the owner, 2026-12-20); one across would be a single photo
  month(5, 3, 8),
  year(6, 3, 10);

  const PhotoLevel(this.columns, this.least, this.most);
  /// Across at first, and the fewest and most a pinch gives.
  final int columns, least, most;

  String get label => switch (this) {
    year => t('Year'),
    month => t('Month'),
    day => t('Day'),
  };
}

/// The level chosen and how many go across at each, kept between launches under [key]: Day at first.
class PhotoZoom {
  PhotoZoom(this.key);
  final String key;
  PhotoLevel level = PhotoLevel.day;
  final _columns = <PhotoLevel, int>{};

  int get columns => _columns[level] ?? level.columns;

  Future<void> load() async {
    final p = await SharedPreferences.getInstance();
    level = PhotoLevel.values.asNameMap()[p.getString('$key-level')] ?? PhotoLevel.day;
    for (final l in PhotoLevel.values) {
      if (p.getInt('$key-${l.name}') case final n?) _columns[l] = n.clamp(l.least, l.most);
    }
  }

  /// Another level from the bar: false when it is the one already shown.
  bool choose(PhotoLevel next) {
    if (next == level) return false;
    level = next;
    unawaited(SharedPreferences.getInstance().then((p) => p.setString('$key-level', next.name)));
    return true;
  }

  /// [n] across at this level, from a pinch: false when out of its range or already so.
  bool pinch(int n) {
    if (n == columns || n < level.least || n > level.most) return false;
    _columns[level] = n;
    unawaited(saveColumns('$key-${level.name}', n));
    return true;
  }
}

/// [PhotoZoomBar], gone while nobody touches the page for three seconds, and back with the next touch (the owner,
/// 2026-12-22). [fingers] is how many are on the page.
class RestingZoomBar extends StatefulWidget {
  const RestingZoomBar({super.key, required this.level, required this.onChoose, required this.fingers});
  final PhotoLevel level;
  final ValueChanged<PhotoLevel> onChoose;
  final ValueListenable<int> fingers;
  @override
  State<RestingZoomBar> createState() => _RestingZoomBarState();
}

class _RestingZoomBarState extends State<RestingZoomBar> {
  bool shown = true, _reader = false;
  Timer? _rest;

  @override
  void initState() {
    super.initState();
    widget.fingers.addListener(_touched);
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _reader = MediaQuery.accessibleNavigationOf(context); // who hears the buttons read out needs them to stay
    if (_reader) shown = true;
    _touched();
  }

  @override
  void didUpdateWidget(RestingZoomBar old) {
    super.didUpdateWidget(old);
    if (old.fingers == widget.fingers) return;
    old.fingers.removeListener(_touched);
    widget.fingers.addListener(_touched);
  }

  @override
  void dispose() {
    widget.fingers.removeListener(_touched);
    _rest?.cancel();
    super.dispose();
  }

  // Back when the finger is lifted, not as it comes down: a list going down takes the bar away anyway.
  void _touched() {
    _rest?.cancel();
    if (_reader || widget.fingers.value > 0) return;
    if (!shown) setState(() => shown = true);
    _rest = Timer(const Duration(seconds: 3), () => setState(() => shown = false));
  }

  @override
  Widget build(BuildContext context) => IgnorePointer(
        ignoring: !shown,
        child: AnimatedOpacity(
          opacity: shown ? 1 : 0,
          duration: const Duration(milliseconds: 150),
          child: PhotoZoomBar(level: widget.level, onChoose: widget.onChoose),
        ),
      );
}

class PhotoZoomBar extends StatelessWidget {
  const PhotoZoomBar({super.key, required this.level, required this.onChoose});
  final PhotoLevel level;
  final ValueChanged<PhotoLevel> onChoose;

  @override
  Widget build(BuildContext context) => Center(child: PillBar(values: [for (final l in PhotoLevel.values) l.label], at: level.index, onChoose: (i) => onChoose(PhotoLevel.values[i])));
}

String Function() _dayText(MaterialLocalizations words, DateTime d, bool map) {
  // The words are taken now: the page may be gone when it is drawn.
  late final day = map ? words.formatFullDate(d) : dayOf(words, d);
  return () => day;
}

List<PhotoRow> photoRows(BuildContext context, List<Node> list, int columns, double width, {PhotoLevel level = PhotoLevel.day, bool map = false}) {
  final cell = (width - photoGap * (columns - 1)) / columns;
  final rows = <PhotoRow>[];
  final words = MaterialLocalizations.of(context);
  final now = DateTime.now();
  int? previous;
  var d = now, from = 1, to = 0; // the day of the photo before, and where it begins and ends
  for (final n in list) {
    // The clock's place is asked once a day, not once a photo: with tens of thousands that is felt.
    final at = n.whenMs;
    if (at < from || at >= to) {
      d = n.when.toLocal();
      from = DateTime(d.year, d.month, d.day).millisecondsSinceEpoch;
      to = DateTime(d.year, d.month, d.day + 1).millisecondsSinceEpoch;
    }
    final month = d.year * 100 + d.month;
    final unknown = map && n.name.isEmpty;
    final stamp = unknown
        ? -1
        : switch (level) {
            PhotoLevel.day => month * 100 + d.day,
            PhotoLevel.month => month,
            PhotoLevel.year => d.year,
          };
    if (stamp != previous) {
      if (unknown) {
        rows.add(PhotoRow(44, heading: t('More from this place')));
      } else if (level == PhotoLevel.day) {
        if (!map && (previous == null || previous ~/ 100 != month)) {
          final current = rows.isEmpty && now.year == d.year && now.month == d.month;
          rows.add(PhotoRow(current ? 0 : _monthHeight, heading: words.formatMonthYear(d), when: d));
        }
        rows.add(PhotoRow(map ? 44 : _dayHeight, day: _dayText(words, d, map)));
      } else {
        rows.add(PhotoRow(map ? 44 : _monthHeight, heading: level == PhotoLevel.year ? words.formatYear(d) : words.formatMonthYear(d), when: d));
      }
      previous = stamp;
    }
    if (rows.last.nodes.isEmpty || rows.last.nodes.length == columns) {
      rows.add(PhotoRow(cell + photoGap));
    }
    rows.last.nodes.add(n);
  }
  return rows;
}

// Read the actual height above the grid. A story, tabs and offline banners can
// change it, and the scroll range alone cannot tell us when a short list fits.
class PhotoAnchor {
  final key = GlobalKey();

  double get head => (key.currentContext?.findRenderObject() as RenderSliver?)?.constraints.precedingScrollExtent ?? 0;

  void keepMiddle(ScrollController scroll) {
    final position = scroll.positions.singleOrNull;
    final grid = key.currentWidget as PhotoGridSliver?;
    if (position == null || grid == null || !position.hasContentDimensions) return;
    final target = position.pixels + position.viewportDimension / 2;
    var y = head;
    for (final row in grid.rows) {
      y += row.height;
      if (y < target || row.nodes.isEmpty) continue;
      final id = row.nodes[row.nodes.length ~/ 2].id;
      WidgetsBinding.instance.addPostFrameCallback((_) {
        final updated = key.currentWidget as PhotoGridSliver?;
        final p = scroll.positions.singleOrNull;
        if (updated == null || p == null || !p.hasContentDimensions) return;
        var offset = head;
        for (final r in updated.rows) {
          if (r.nodes.any((n) => n.id == id)) {
            final center = offset + (r.height - p.viewportDimension) / 2;
            p.jumpTo(center.clamp(0.0, p.maxScrollExtent));
            return;
          }
          offset += r.height;
        }
      });
      break;
    }
  }
}
