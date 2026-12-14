import 'dart:io';
import 'dart:math' show max;

import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../api.dart';
import '../i18n.dart';
import '../local_copy.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'shell.dart' show guard;
import 'viewer.dart' show openFile;

typedef Memory = ({Node node, int takenAt});

/// From a story to its day among all the photos; [back] opens the story again where it was, for the
/// back button there (the owner, 2026-11-12).
typedef DayFrom = void Function(Node node, VoidCallback back);

/// Photos of this date, a year to a group, the most recent year first.
List<(int, List<Memory>)> memoriesByYear(List<Memory> all, {DateTime? now}) {
  final thisYear = (now ?? DateTime.now()).year, groups = <int, List<Memory>>{};
  for (final m in all) {
    (groups[thisYear - DateTime.fromMillisecondsSinceEpoch(m.takenAt, isUtc: true).year] ??= []).add(m);
  }
  return [for (final y in groups.keys.toList()..sort()) (y, groups[y]!)];
}

String yearsAgo(int years) => years == 1 ? t('1 year ago') : t('{n} years ago', {'n': years});

/// One tile for each year, however many photos it has; a tap plays them.
class MemoriesRow extends StatelessWidget {
  const MemoriesRow({super.key, required this.api, required this.memories, this.onDay});
  final Api api;
  final List<Memory> memories;
  final DayFrom? onDay; // to that day among all the photos

  @override
  Widget build(BuildContext context) {
    final groups = memoriesByYear(memories);
    return SizedBox(
      height: 150,
      child: ListView.separated(
        scrollDirection: Axis.horizontal,
        padding: const EdgeInsets.symmetric(horizontal: Gap.screen),
        itemCount: groups.length,
        separatorBuilder: (_, _) => const SizedBox(width: 8),
        itemBuilder: (_, i) => Tap(
          onTap: () => Navigator.of(context, rootNavigator: true).push(MaterialPageRoute(builder: (_) => MemoriesScreen(api: api, onDay: onDay, groups: groups, start: i))),
          label: yearsAgo(groups[i].$1),
          child: SizedBox(
            width: 112,
            child: ClipRRect(
              borderRadius: BorderRadius.circular(14),
              child: Stack(fit: StackFit.expand, children: [
                Preview(api: api, node: groups[i].$2.first.node, fill: true, radius: 0),
                const DecoratedBox(decoration: BoxDecoration(gradient: LinearGradient(begin: Alignment.center, end: Alignment.bottomCenter, colors: [Colors.transparent, Colors.black54]))),
                if (groups[i].$2.length > 1)
                  Positioned(top: 8, right: 8, child: Container(
                    padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 1),
                    decoration: BoxDecoration(color: Colors.black54, borderRadius: BorderRadius.circular(9)),
                    child: Text('${groups[i].$2.length}', style: const TextStyle(color: Colors.white, fontSize: 12)),
                  )),
                Positioned(left: 8, right: 8, bottom: 8, child: Text(yearsAgo(groups[i].$1), maxLines: 2, style: const TextStyle(color: Colors.white, fontSize: 13, fontWeight: FontWeight.w600))),
              ]),
            ),
          ),
        ),
      ),
    );
  }
}

/// A year's photos one after another, like stories: a bar for each, on by itself; a tap on the right
/// or a swipe to the left goes on, the other way back; holding shows only the picture, and pauses; a
/// pull down leaves. After a year comes the next.
class MemoriesScreen extends StatefulWidget {
  const MemoriesScreen({super.key, required this.api, required this.groups, this.start = 0, this.startAt = 0, this.onDay, this.heading, this.sheet});
  final Api api;
  final List<(int, List<Memory>)> groups;
  final int start;
  final DayFrom? onDay;
  final int startAt; // the photo of the first group to start at

  /// Every photo of a place, for the sheet under the story: a place may have far more than the story
  /// shows. Built as it scrolls.
  final List<Node>? sheet;

  /// What is said above the date, for a group: by default how many years ago. A spot on the map says
  /// how many photos it has.
  final String Function(int group)? heading;
  @override
  State<MemoriesScreen> createState() => _MemoriesScreenState();
}

class _MemoriesScreenState extends State<MemoriesScreen> with SingleTickerProviderStateMixin {
  late int group = widget.start;
  late int at = widget.startAt;
  bool holding = false; // only the picture
  double moved = 0;
  // Two fingers look closer, as long as they stay; let go and it is the whole picture again. Taps and
  // swipes of that touch do nothing then.
  final fingers = <int, Offset>{};
  bool pinched = false;
  double startGap = 1, scale = 1;
  Offset startMid = Offset.zero, shift = Offset.zero;
  late final clock = AnimationController(vsync: this, duration: const Duration(seconds: 5))..addStatusListener((s) {
      if (s == AnimationStatus.completed) _step(1);
    });

  List<Memory> get photos => widget.groups[group].$2;

  @override
  void initState() {
    super.initState();
    clock.forward();
  }

  @override
  void dispose() {
    sheet.dispose();
    clock.dispose();
    super.dispose();
  }

  void _step(int by) {
    var g = group, i = at + by;
    if (i >= photos.length) {
      g++;
      i = 0;
      if (g >= widget.groups.length) return Navigator.pop(context);
    } else if (i < 0) {
      if (g == 0) i = 0;
      if (g > 0) {
        g--;
        i = widget.groups[g].$2.length - 1;
      }
    }
    setState(() {
      group = g;
      at = i;
    });
    clock.forward(from: 0);
  }

  // Out of the story, to where it lies among the others: to go on looking around that day.
  void _toDay() {
    final node = photos[at].node, nav = Navigator.of(context, rootNavigator: true), w = widget, g = group, i = at;
    Navigator.pop(context);
    // Back from that day comes here again: the same story, at the same photo.
    widget.onDay?.call(node, () => nav.push(MaterialPageRoute(builder: (_) => MemoriesScreen(api: w.api, groups: w.groups, start: g, startAt: i, onDay: w.onDay, heading: w.heading, sheet: w.sheet))));
  }

  // The sheet of all the place's photos: while it is up, the story waits.
  late final sheet = DraggableScrollableController()..addListener(_sheetMoved);
  bool sheetUp = false;

  void _sheetMoved() {
    final up = sheet.isAttached && sheet.size > _low * 1.25 + .03; // above where it opens (K1306)
    if (up == sheetUp) return;
    setState(() => sheetUp = up);
    up ? clock.stop() : (holding ? null : clock.forward());
  }

  double _low = .05; // the sheet's least, as a part of the screen: its line and the date
  List<double> _snaps = const [];

  // Opened among all of the place's photos, to swipe through as in Photos (K611).
  Future<void> _openFromSheet(List<Node> all, int i) async {
    clock.stop();
    final api = widget.api;
    await guard(context, () async {
      final n = all[i];
      final real = n.name.isEmpty ? await api.node(n.id) : n; // a place's photo known only by its id
      final around = [...all]..[i] = real;
      if (mounted) await openFile(context, api, around, real);
    });
  }

  // The place's photos day by day, the newest first; those known only by their id at the end.
  static List<(DateTime?, List<Node>)> _days(List<Node> all) {
    final out = <(DateTime?, List<Node>)>[];
    final unknown = <Node>[];
    for (final n in all) {
      if (n.name.isEmpty) {
        unknown.add(n);
        continue;
      }
      final w = n.when, day = DateTime(w.year, w.month, w.day);
      if (out.isNotEmpty && out.last.$1 == day) {
        out.last.$2.add(n);
      } else {
        out.add((day, [n]));
      }
    }
    if (unknown.isNotEmpty) out.add((null, unknown));
    return out;
  }

  // The sheet's top is the faint line, then the date and the calendar icon: they live in the sheet,
  // and pulling it up shows the place's photos day by day (the owner, 2026-11-13). Built as it scrolls.
  Widget _sheet(BuildContext context, EdgeInsets pad, Widget dateRow) {
    final all = widget.sheet!, days = _days(all), index = {for (final (i, n) in all.indexed) n.id: i};
    return LayoutBuilder(builder: (context, box) {
      final low = _low = ((26 + 64 + pad.bottom) / box.maxHeight).clamp(.05, .5);
      // Pulled up, it stops first at two rows of photos (K917): the line, the date, the day, two rows and
      // a little of the next to say there is more; pulled again it goes up to the top.
      final tile = (box.maxWidth - 4 - 6) / 4;
      final half = ((26 + 52 + 42 + 2 * tile + 2 + 28) / box.maxHeight).clamp(low + .05, .8);
      // The same list while the size is the same (K1001): a new one on each build reads as new stops, and the
      // sheet snaps back to the nearest one in the middle of a pull.
      // It opens a quarter higher than its least (K1306), more of it there to take with a finger, and that is
      // a stop of its own: let go, it goes to the nearest stop the way the finger went, as a spring does.
      final first = (low * 1.25).clamp(low, half - .04);
      if (_snaps.length != 2 || _snaps[0] != first || _snaps[1] != half) _snaps = [first, half];
      // Held, only the picture: the sheet's line and headings go too (the owner, 2026-12-09). Pulled up, it is
      // what is looked at, and stays. The same widgets either way, or the sheet would lose where it is.
      final away = holding && !sheetUp;
      return IgnorePointer(ignoring: away, child: AnimatedOpacity(opacity: away ? 0 : 1, duration: const Duration(milliseconds: 150), child: DraggableScrollableSheet(
        controller: sheet,
        initialChildSize: first,
        minChildSize: low,
        maxChildSize: .92,
        snap: true,
        snapSizes: _snaps,
        snapAnimationDuration: null, // the finger's speed carries it, not a fixed time
        builder: (c, scroll) => AnimatedContainer(
          duration: const Duration(milliseconds: 160),
          // Solid once pulled up: pictures that come late must not show the story through them.
          decoration: BoxDecoration(color: sheetUp ? const Color(0xFF141414) : Colors.transparent, borderRadius: const BorderRadius.vertical(top: Radius.circular(16))),
          child: CustomScrollView(controller: scroll, slivers: [
            SliverToBoxAdapter(
              child: Column(children: [
                // A faint line, there to be pulled: it does not catch the eye over a photo.
                Semantics(
                  label: t('All photos here'),
                  child: SizedBox(height: 26, child: Center(child: Container(width: 36, height: 4, decoration: BoxDecoration(color: Colors.white38, borderRadius: BorderRadius.circular(2))))),
                ),
                Padding(padding: EdgeInsets.fromLTRB(Gap.screen, 0, 8, sheetUp ? 4 : pad.bottom + 8), child: chrome(dateRow)),
              ]),
            ),
            for (final (day, photos) in days) ...[
              SliverToBoxAdapter(
                child: Padding(
                  padding: const EdgeInsets.fromLTRB(Gap.screen, 14, Gap.screen, 8),
                  child: Text(day == null ? t('More from this place') : MaterialLocalizations.of(c).formatFullDate(day), style: const TextStyle(color: Colors.white70, fontSize: 14, fontWeight: FontWeight.w600)),
                ),
              ),
              SliverPadding(
                padding: const EdgeInsets.symmetric(horizontal: 2),
                sliver: SliverGrid.builder(
                  gridDelegate: const SliverGridDelegateWithFixedCrossAxisCount(crossAxisCount: 4, mainAxisSpacing: 2, crossAxisSpacing: 2),
                  itemCount: photos.length,
                  itemBuilder: (_, i) => Tap(
                    onTap: () => _openFromSheet(all, index[photos[i].id]!),
                    scale: .96,
                    // A grey place while the picture comes: never a hole in the grid.
                    child: ColoredBox(
                      color: Colors.white10,
                      child: Image(image: thumbnailOf(widget.api, photos[i], 256), fit: BoxFit.cover, gaplessPlayback: true, errorBuilder: (_, _, _) => const SizedBox()),
                    ),
                  ),
                ),
              ),
            ],
            SliverToBoxAdapter(child: SizedBox(height: pad.bottom + 12)),
          ]),
        ),
      )));
    });
  }

  Widget chrome(Widget child) => IgnorePointer(ignoring: holding, child: AnimatedOpacity(opacity: holding ? 0 : 1, duration: const Duration(milliseconds: 150), child: child));

  List<Offset> get _two => fingers.values.take(2).toList();

  void _down(PointerDownEvent e) {
    if (fingers.isEmpty) pinched = false;
    fingers[e.pointer] = e.localPosition;
    if (fingers.length == 2) {
      startGap = max((_two[0] - _two[1]).distance, 1);
      startMid = (_two[0] + _two[1]) / 2;
      if (!pinched) {
        pinched = true;
        if (!holding) _hold(true);
      }
    }
  }

  void _move(PointerMoveEvent e) {
    if (!fingers.containsKey(e.pointer)) return;
    fingers[e.pointer] = e.localPosition;
    if (fingers.length < 2) return;
    setState(() {
      scale = ((_two[0] - _two[1]).distance / startGap).clamp(1.0, 5.0);
      shift = (_two[0] + _two[1]) / 2 - startMid;
    });
  }

  void _up(PointerEvent e) {
    if (fingers.remove(e.pointer) == null || !pinched || fingers.length >= 2) return;
    setState(() {
      scale = 1;
      shift = Offset.zero;
    });
    if (fingers.isEmpty && holding) _hold(false);
  }

  // A film plays in the viewer, the story waiting meanwhile.
  Future<void> _play(Node n) async {
    clock.stop();
    await openFile(context, widget.api, [n], n);
    if (mounted && !holding) clock.forward();
  }

  void _hold(bool on) {
    setState(() => holding = on);
    on ? clock.stop() : clock.forward();
  }

  // The next one is ready when it comes.
  void _getNextReady() {
    final next = at + 1 < photos.length ? photos[at + 1] : (group + 1 < widget.groups.length ? widget.groups[group + 1].$2.first : null);
    if (next != null) precacheImage(thumbnailOf(widget.api, next.node, 2048), context, onError: (_, _) {});
  }

  @override
  Widget build(BuildContext context) {
    final m = photos[at], when = DateTime.fromMillisecondsSinceEpoch(m.takenAt, isUtc: true), pad = MediaQuery.paddingOf(context);
    _getNextReady();
    final heading = widget.heading?.call(group) ?? yearsAgo(widget.groups[group].$1);
    final dateRow = Row(children: [
      Expanded(
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, mainAxisSize: MainAxisSize.min, children: [
          if (heading.isNotEmpty) Text(heading, style: const TextStyle(color: Color(0xF2FFFFFF), fontSize: 14, shadows: _soft)),
          Text(MaterialLocalizations.of(context).formatFullDate(when), style: const TextStyle(color: Colors.white, fontSize: 18, fontWeight: FontWeight.w600, shadows: _soft)),
        ]),
      ),
      if (widget.onDay != null) IconButton(tooltip: t('Show in Photos'), icon: const Icon(LucideIcons.calendarDays, color: Colors.white, shadows: _soft), onPressed: _toDay),
    ]);
    return OnBlack(child: Scaffold(
      backgroundColor: Colors.black,
      body: Listener(
        onPointerDown: _down,
        onPointerMove: _move,
        onPointerUp: _up,
        onPointerCancel: _up,
        child: GestureDetector(
        behavior: HitTestBehavior.opaque,
        onTapUp: (d) {
          if (!pinched && !sheetUp) _step(d.localPosition.dx < MediaQuery.sizeOf(context).width / 3 ? -1 : 1);
        },
        onLongPressStart: (_) {
          if (!pinched) _hold(true);
        },
        onLongPressEnd: (_) {
          if (!pinched) _hold(false);
        },
        onLongPressCancel: () {
          if (holding && !pinched) _hold(false);
        },
        onHorizontalDragStart: (_) => moved = 0,
        onHorizontalDragUpdate: (d) => moved += d.delta.dx,
        onHorizontalDragEnd: (d) {
          if (pinched || sheetUp) return;
          final speed = d.primaryVelocity ?? 0;
          if (speed < -200 || moved < -60) {
            _step(1);
          } else if (speed > 200 || moved > 60) {
            _step(-1);
          }
        },
        onVerticalDragEnd: (d) {
          if (!pinched && (d.primaryVelocity ?? 0) > 200) Navigator.pop(context);
        },
        child: Stack(fit: StackFit.expand, children: [
          // The sharp one at once, the last one staying until it is there: no blurry one in between. The
          // phone's own copy over it, where it has one: also a photo too big for the server's preview.
          AnimatedContainer(
            duration: fingers.length >= 2 ? Duration.zero : const Duration(milliseconds: 200),
            curve: Curves.easeOut,
            transform: Matrix4.translationValues(shift.dx + startMid.dx, shift.dy + startMid.dy, 0)..scaleByDouble(scale, scale, 1, 1)..translateByDouble(-startMid.dx, -startMid.dy, 0, 1),
            child: _StoryPicture(key: ValueKey(m.node.id), api: widget.api, node: m.node),
          ),
          // A faint dark at the very bottom, so the date reads on a white photo too: not a band.
          Positioned(
            left: 0,
            right: 0,
            bottom: 0,
            height: pad.bottom + 140,
            child: IgnorePointer(child: chrome(const DecoratedBox(decoration: BoxDecoration(gradient: LinearGradient(begin: Alignment.topCenter, end: Alignment.bottomCenter, colors: [Color(0x00000000), Color(0x59000000)]))))),
          ),
          if (kindOf(m.node) == Kind.video)
            Center(
              child: chrome(IconButton.filled(
                tooltip: t('Play'),
                iconSize: 36,
                style: IconButton.styleFrom(backgroundColor: Colors.black45, foregroundColor: Colors.white, padding: const EdgeInsets.all(14)),
                icon: const Icon(LucideIcons.play),
                onPressed: () => _play(m.node),
              )),
            ),
          Positioned(
            top: pad.top + 10,
            left: 10,
            right: 10,
            child: chrome(Row(children: [
              for (var i = 0; i < photos.length; i++) ...[
                if (i > 0) const SizedBox(width: 3),
                Expanded(
                  child: AnimatedBuilder(
                    animation: clock,
                    builder: (_, _) => ClipRRect(
                      borderRadius: BorderRadius.circular(2),
                      child: LinearProgressIndicator(minHeight: 3, value: i < at ? 1 : (i == at ? clock.value : 0), backgroundColor: Colors.white24, valueColor: const AlwaysStoppedAnimation(Colors.white)),
                    ),
                  ),
                ),
              ],
            ])),
          ),
          Positioned(
            top: pad.top + 20,
            right: 4,
            child: chrome(IconButton(tooltip: t('Close'), icon: const Icon(LucideIcons.x, color: Colors.white), onPressed: () => Navigator.pop(context))),
          ),
          if (widget.sheet == null)
            Positioned(
              left: Gap.screen,
              right: 8,
              bottom: pad.bottom + 18,
              child: chrome(dateRow),
            )
          else
            _sheet(context, pad, dateRow),
        ]),
      ),
      ),
    ));
  }
}

// Under the story's words: they read on a white photo too.
const _soft = [Shadow(color: Color(0x99000000), blurRadius: 6, offset: Offset(0, 1))];


/// A story's photo: its colours at once, the server's large preview, and the phone's own copy over
/// them when it has one. Never black while something can be shown.
class _StoryPicture extends StatefulWidget {
  const _StoryPicture({super.key, required this.api, required this.node});
  final Api api;
  final Node node;
  @override
  State<_StoryPicture> createState() => _StoryPictureState();
}

class _StoryPictureState extends State<_StoryPicture> {
  File? phone;

  @override
  void initState() {
    super.initState();
    localCopy(widget.node).then((f) {
      if (f != null && mounted && widget.node.isImage) setState(() => phone = f);
    });
  }

  @override
  Widget build(BuildContext context) => Stack(fit: StackFit.expand, children: [
        wholePicture(widget.api, widget.node, 2048),
        if (phone case final file?) Image.file(file, cacheWidth: 2048, fit: BoxFit.contain, frameBuilder: (_, child, frame, sync) => sync || frame != null ? child : const SizedBox(), errorBuilder: (_, _, _) => const SizedBox()),
      ]);
}
