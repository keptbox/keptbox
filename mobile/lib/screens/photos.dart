import 'dart:async';
import 'dart:math';

import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart';
import 'package:flutter/services.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../api.dart';
import '../phone_delete.dart';
import '../i18n.dart';
import '../offline.dart';
import '../transfers.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'actions.dart';
import 'account.dart' show memoriesKey;
import 'file_sheet.dart' show showFileSheet;
import 'files.dart' show NoServerBanner, revealInFolder;
import 'map.dart';
import 'memories.dart';
import 'shell.dart';
import 'viewer.dart';
import '../media_exclusions.dart';
import 'albums.dart';
import 'sections.dart' show ExcludedFoldersScreen;

/// Every picture and video on the server, newest first, by day.
/// What Photos shows when it is not the library (K1713): an album's photos, a person's, or one's own to
/// choose some of. The grid, its days and months, the rail, choosing by dragging and the pinch are the
/// same; the tabs, On this day and the map are not there.
class PhotoSource {
  const PhotoSource({required this.title, required this.load, this.subtitle, this.actions, this.pick, this.trailing, this.fab, this.changes, this.empty, this.onTitleTap});
  final String title;
  final String? subtitle; // who an album is shared with, and the like

  /// All of it, newest first; given [onPart], that hears what there is so far, the first ones at once.
  final Future<List<Node>> Function(void Function(List<Node> soFar)? onPart) load;

  /// What the selection bar offers, instead of the trash and the library's ⋮: given what is chosen, and
  /// what to call when it is done.
  final List<Widget> Function(BuildContext context, List<Node> chosen, Future<void> Function() done)? actions;

  /// Choosing mode: a tap chooses, and this button answers the chosen ids to whoever opened it.
  final String? pick;
  final List<Widget> Function(BuildContext context)? trailing; // in the title's row
  final Widget? fab;
  final Listenable? changes; // loads again when it says so
  final String? empty;

  /// A tap on the title: a person's is named this way (K1721).
  final VoidCallback? onTitleTap;
}

class PhotosScreen extends StatefulWidget {
  const PhotosScreen({super.key, required this.app, this.source});
  final App app;
  final PhotoSource? source;
  @override
  State<PhotosScreen> createState() => _PhotosScreenState();
}

String dayOf(BuildContext context, DateTime d) {
  final now = DateTime.now(), day = DateTime(d.year, d.month, d.day), today = DateTime(now.year, now.month, now.day);
  if (day == today) return t('Today');
  if (day == today.subtract(const Duration(days: 1))) return t('Yesterday');
  return MaterialLocalizations.of(context).formatMediumDate(d);
}

const _gap = 2.0, _dayHeight = 56.0, _monthHeight = 64.0;

// A list otherwise guesses its length from the rows it has drawn, and the guess moves as one scrolls.
// Here the length is known, and the date rail and going to a photo both count on it.
class _RowsDelegate extends SliverChildBuilderDelegate {
  _RowsDelegate(super.builder, {required this.total, required int count}) : super(childCount: count);
  final double total;

  @override
  double? estimateMaxScrollOffset(int firstIndex, int lastIndex, double leadingScrollOffset, double trailingScrollOffset) => total;
}

class _Row {
  _Row(this.height, {this.day, this.month, this.when});
  final double height;
  final String? day, month;
  final DateTime? when; // of a month heading: where the rail puts its marks
  final nodes = <Node>[];
}

/// The rail's marks: a year where the photos span several, otherwise each month, at the place in
/// the list where it starts (0 to 1).
List<(double, String)> railMarks(List<double> heights, List<DateTime?> months, {String Function(DateTime)? monthName}) {
  final total = heights.fold(0.0, (a, b) => a + b);
  if (total <= 0) return const [];
  final years = {for (final m in months) ?m?.year};
  final out = <(double, String)>[];
  var at = 0.0;
  int? lastYear;
  for (var i = 0; i < heights.length; i++) {
    final m = months[i];
    if (m != null && (years.length < 2 || m.year != lastYear)) {
      out.add((at / total, years.length < 2 ? (monthName?.call(m) ?? '${m.month}'.padLeft(2, '0')) : '${m.year}'));
      lastYear = m.year;
    }
    at += heights[i];
  }
  return out;
}

class _PhotosScreenState extends State<PhotosScreen> with SingleTickerProviderStateMixin {
  List<Node>? images, videos;
  bool stale = false; // the server is away: the newest of what was here last time
  List<Memory> memories = [];
  String filter = 'all';
  String _before = 'all'; // the tab before the map, to go back to
  int columns = 3;
  final selected = <String>{};
  // Each tab keeps its own place, and two can be on screen while one slides in.
  final _scrolls = {for (final tab in _tabOrder) tab: ScrollController()};
  ScrollController get scroll => _scrolls[filter]!;
  Api get api => widget.app.api;
  // An album's or a person's photos have one list: no tabs.
  List<String> get _order => widget.source == null ? _tabOrder : const ['all'];
  PhotoSource? get source => widget.source;

  // The tabs side by side: the next one is there beside this one while a finger drags, as pages are.
  late final _pages = PageController(initialPage: _order.indexOf(filter));

  // A tab chosen slides in quickly and evenly, and nothing stops it halfway: a finger going down the
  // list meanwhile sent it back (the owner, 2026-11-12).
  bool _sliding = false;
  bool _pinching = false; // two fingers on the page: it neither swipes nor scrolls under them
  // While a list goes up or down, and a moment after, no sideways swipe: a fast swipe down a little
  // aslant turned into one.
  bool _vertical = false;
  Timer? _verticalRest;

  void _go(String tab) {
    if (tab == filter || !_pages.hasClients) return;
    final from = _order.indexOf(filter), to = _order.indexOf(tab);
    // Next door slides; further jumps, or it would fly through the pages between.
    if ((to - from).abs() == 1) {
      setState(() => _sliding = true);
      _pages.animateToPage(to, duration: const Duration(milliseconds: 180), curve: Curves.easeOut).whenComplete(() {
        if (mounted) setState(() => _sliding = false);
      });
    } else {
      _pages.jumpToPage(to);
    }
  }

  bool _listScrolled(ScrollNotification n) {
    if (n.metrics.axis != Axis.vertical || n.depth > 3) return false;
    if (n is ScrollStartNotification || (n is ScrollUpdateNotification && n.dragDetails != null)) {
      _verticalRest?.cancel();
      if (!_vertical) setState(() => _vertical = true);
    } else if (n is ScrollEndNotification) {
      _verticalRest?.cancel();
      _verticalRest = Timer(const Duration(milliseconds: 250), () {
        if (mounted) setState(() => _vertical = false);
      });
    }
    return false;
  }

  // The screens around where one is, fetched before they are needed. Not while flying past: only where the
  // list slows down. A picture already at hand costs nothing.
  Timer? _aheadTimer;
  double _aheadFrom = 0;

  void _scrolled() {
    _aheadTimer?.cancel();
    _aheadTimer = Timer(const Duration(milliseconds: 90), _readAhead);
  }

  void _readAhead() {
    final p = scroll.only;
    if (!mounted || p == null || _lastRows.isEmpty) return;
    final down = p.pixels >= _aheadFrom, heights = _lastRows.fold<double>(0, (a, r) => a + r.height);
    _aheadFrom = p.pixels;
    final head = p.maxScrollExtent + p.viewportDimension - heights - (navRoom(context) + 20);
    final from = p.pixels - head - (down ? 0 : p.viewportDimension * 2), to = p.pixels - head + p.viewportDimension * (down ? 3 : 1);
    final cell = (MediaQuery.sizeOf(context).width - _gap * (columns - 1)) / columns;
    var at = 0.0;
    final soon = <Node>[];
    for (final r in _lastRows) {
      if (at > to) break;
      if (at + r.height >= from) soon.addAll(r.nodes);
      at += r.height;
    }
    picturesAhead(context, api, down ? soon : soon.reversed.toList(), cell);
  }

  @override
  void initState() {
    super.initState();
    Transfers.instance.arrived.addListener(_load);
    MediaExclusions.instance.addListener(_load); // a folder left out of Photos, or back (K1704)
    widget.source?.changes?.addListener(_load);
    for (final c in _scrolls.values) {
      c.addListener(_scrolled);
    }
    _load();
    SharedPreferences.getInstance().then((p) {
      if (mounted) setState(() => columns = p.getInt('photo-columns') ?? 3);
    });
  }

  // What one was looking at stays where it is: the middle of the screen, in the new columns.
  Future<void> _columns(int n) async {
    String? middle;
    double? atY;
    final p = scroll.only;
    if (p != null && _lastRows.isNotEmpty) {
      final heights = _lastRows.fold<double>(0, (a, r) => a + r.height);
      final head = p.maxScrollExtent + p.viewportDimension - heights - (navRoom(context) + 20);
      final target = p.pixels + p.viewportDimension / 2 - head;
      var at = 0.0;
      for (final r in _lastRows) {
        if (at + r.height >= target && r.nodes.isNotEmpty) {
          middle = r.nodes[r.nodes.length ~/ 2].id;
          atY = at + head - p.pixels;
          break;
        }
        at += r.height;
      }
    }
    setState(() => columns = n);
    if (middle != null) {
      final id = middle, y = atY!;
      WidgetsBinding.instance.addPostFrameCallback((_) {
        final p = scroll.only;
        if (!mounted || p == null) return;
        final i = _lastRows.indexWhere((r) => r.nodes.any((x) => x.id == id));
        if (i < 0) return;
        final heights = _lastRows.fold<double>(0, (a, r) => a + r.height);
        final head = p.maxScrollExtent + p.viewportDimension - heights - (navRoom(context) + 20);
        scroll.jumpTo((head + _lastRows.take(i).fold<double>(0, (a, r) => a + r.height) - y).clamp(0.0, p.maxScrollExtent));
      });
    }
    (await SharedPreferences.getInstance()).setInt('photo-columns', n);
  }

  @override
  void dispose() {
    for (final l in _live.values) {
      l.dispose();
    }
    Transfers.instance.arrived.removeListener(_load);
    MediaExclusions.instance.removeListener(_load);
    widget.source?.changes?.removeListener(_load);
    _aheadTimer?.cancel();
    _verticalRest?.cancel();
    _dragEnd();
    for (final c in _scrolls.values) {
      c.dispose();
    }
    _pages.dispose();
    super.dispose();
  }

  Future<void> _hideMemories() async {
    final p = await SharedPreferences.getInstance();
    await p.setBool(memoriesKey, false);
    if (!mounted) return;
    final was = memories;
    setState(() => memories = []);
    ScaffoldMessenger.of(context).showSnackBar(noticeBar(
      t('Hidden. Turn it on again in Settings → Photos.'),
      Notice.info,
      action: t('Undo'),
      onAction: () async {
          await p.setBool(memoriesKey, true);
          if (mounted) setState(() => memories = was);
        },
    ));
  }

  bool _loading = false, _again = false;

  // Ids in order, to tell whether a fresh list is any different from the one shown.
  static bool _same(List<Node>? a, List<Node> b) {
    if (a == null || a.length != b.length) return false;
    for (var i = 0; i < a.length; i++) {
      if (a[i].id != b[i].id || a[i].rev != b[i].rev) return false;
    }
    return true;
  }

  // One at a time: asked again while it runs (a delete, a backup, a pull), it runs once more after.
  Future<void> _load() async {
    if (_loading) {
      _again = true;
      return;
    }
    _loading = true;
    try {
      do {
        _again = false;
        await _loadOnce();
      } while (_again && mounted);
    } finally {
      _loading = false;
    }
  }

  Future<void> _loadOnce() async {
    if (source case final from?) {
      try {
        final first = images == null;
        final list = await from.load(!first
            ? null
            : (some) {
                if (!mounted) return;
                setState(() {
                  images = some;
                  videos = const [];
                  _coming = {'images'};
                });
              });
        if (mounted) {
          final ids = {for (final n in list) n.id};
          setState(() {
            images = list;
            videos = const [];
            _coming = {};
            stale = false;
            selected.removeWhere((id) => !ids.contains(id));
          });
        }
      } on ApiError catch (e) {
        if (mounted) {
          setState(() => _coming = {});
          say(context, e.message, kind: Notice.error);
        }
      }
      return;
    }
    try {
      // The first time the first ones show at once, and a big library goes on arriving behind them.
      // Later the page shows what it has until the whole new list is there: re-sorting it on every
      // page of 500 is what made a delete and a pull stutter.
      final first = images == null;
      final found = await Future.wait([
        for (final kind in const ['images', 'videos'])
          api.browseTaken(kind, onPage: !first ? null : (some) => _part(kind, some, more: true)).then((all) {
            if (first) _part(kind, all, more: false);
            return all;
          }),
      ]);
      // What is on its way to the trash stays off, though the server still had it when it answered.
      if (_going.isNotEmpty) {
        for (var i = 0; i < 2; i++) {
          found[i] = [for (final n in found[i]) if (!_going.contains(n.id)) n];
        }
      }
      final showing = (await SharedPreferences.getInstance()).getBool(memoriesKey) ?? true;
      final earlier = !showing ? <Memory>[] : await api.onThisDay(DateTime.now()).catchError((_) => <Memory>[]); // an older server has none
      if (!mounted) return;
      final sameImages = _same(images, found[0]), sameVideos = _same(videos, found[1]);
      if (!sameImages || !sameVideos || stale || _coming.isNotEmpty || memories.length != earlier.length) {
        setState(() {
          _coming = {};
          memories = earlier;
          if (!sameImages) images = found[0];
          if (!sameVideos) videos = found[1];
          stale = false;
        });
      }
      await Offline.instance.saveListing(_imagesListing, found[0].take(_remembered).toList());
      await Offline.instance.saveListing(_videosListing, found[1].take(_remembered).toList());
    } on ApiError catch (e) {
      if (e.status != 0) {
        if (mounted) {
          setState(() => _coming = {}); // what came is shown, all of it
          say(context, e.message, kind: Notice.error);
        }
        return;
      }
      // Away from the server: the newest of what was there last time, if nothing is on screen yet.
      final lastImages = images ?? await Offline.instance.listing(_imagesListing), lastVideos = videos ?? await Offline.instance.listing(_videosListing);
      if (!mounted) return;
      setState(() {
        images = lastImages ?? [];
        videos = lastVideos ?? [];
        _coming = {};
        stale = true;
      });
    }
  }

  // The first time only: what there is of it so far. A kind that has not answered yet counts as coming.
  Set<String> _coming = {};
  void _part(String kind, List<Node> some, {required bool more}) {
    if (!mounted) return;
    setState(() {
      if (images == null && videos == null) _coming = {'images', 'videos'};
      final shown = _going.isEmpty ? some : [for (final n in some) if (!_going.contains(n.id)) n];
      kind == 'images' ? images = shown : videos = shown;
      _coming = {..._coming, if (more) kind}..removeWhere((k) => k == kind && !more);
    });
  }

  static const _imagesListing = 'list-photos', _videosListing = 'list-videos', _remembered = 500;

  // Sorted once per tab and per list: a build should not sort twenty thousand photos.
  final _sorted = <String, (List<Node>?, List<Node>?, Set<String>, List<Node>)>{};

  List<Node> get shown => shownIn(filter);
  final _live = <String, ValueNotifier<List<Node>>>{};

  List<Node> shownIn(String tab) {
    final had = _sorted[tab];
    if (had != null && identical(had.$1, images) && identical(had.$2, videos) && identical(had.$3, _coming)) return had.$4;
    final list = newestFirst([
      if (tab != 'videos') (items: images ?? const [], more: _coming.contains('images')),
      if (tab != 'photos') (items: videos ?? const [], more: _coming.contains('videos')),
    ]);
    _sorted[tab] = (images, videos, _coming, list);
    return list;
  }

  // From a story to its day among all the photos, marked for a moment. It may still be on its way in a
  // big library, in which case this is tried again as the pages arrive.
  String? pointed, _pending;
  List<_Row> _lastRows = [];

  // From a story to its day: back returns to the story, on the tab it was opened from (the map, or
  // here), not out of Photos.
  ({String tab, VoidCallback reopen})? _back;

  void _showDay(Node n, VoidCallback back) {
    setState(() {
      _back = (tab: filter, reopen: back);
      filter = 'all';
      _pending = n.id;
    });
    if (_pages.hasClients) _pages.jumpToPage(0);
    WidgetsBinding.instance.addPostFrameCallback((_) => _pointAt());
  }

  void _pointAt() {
    final id = _pending;
    final p = scroll.only;
    if (id == null || !mounted || p == null) return;
    final i = _lastRows.indexWhere((r) => r.nodes.any((n) => n.id == id));
    if (i < 0) return;
    _pending = null;
    final heights = _lastRows.fold<double>(0, (a, r) => a + r.height);
    final head = p.maxScrollExtent + p.viewportDimension - heights - (navRoom(context) + 20);
    final before = _lastRows.take(i).fold<double>(0, (a, r) => a + r.height);
    scroll.jumpTo((head + before - (p.viewportDimension - _lastRows[i].height) / 2).clamp(0.0, p.maxScrollExtent));
    setState(() => pointed = id);
    Timer(const Duration(milliseconds: 2400), () {
      if (mounted) setState(() => pointed = null);
    });
  }

  void _pick(Node n) => setState(() => selected.contains(n.id) ? selected.remove(n.id) : selected.add(n.id));

  // Choosing by dragging: from the photo held to the one under the finger, kept in step with what
  // was chosen before; the list scrolls by itself near the top or bottom edge.
  int? anchor;
  bool adding = true;
  Set<String> before = {};
  Offset? finger;
  Timer? edge;
  List<Node>? _following;

  final range = RangeChoice();

  void _dragStart(int index, List<Node> list) {
    HapticFeedback.selectionClick();
    anchor = index;
    // A second hold with something chosen chooses all between, as in My files; dragging on adds more.
    if (range.hold([for (final n in list) n.id], index, selected)) {
      adding = true;
      before = {...selected};
      setState(() {});
    } else {
      adding = !selected.contains(list[index].id);
      before = {...selected};
      _dragTo(index, list);
    }
    // Followed from here, not from the photo held: scrolling takes that one off the screen, and with it
    // the only thing that heard the finger, which then could neither turn back nor let go.
    _following = list;
    GestureBinding.instance.pointerRouter.addGlobalRoute(_fingerMoved);
  }

  void _fingerMoved(PointerEvent e) {
    final list = _following;
    if (list == null) return;
    if (e is PointerMoveEvent) _dragMove(e.position, list);
    if (e is PointerUpEvent || e is PointerCancelEvent) _dragEnd();
  }

  void _dragTo(int index, List<Node> list) {
    final from = anchor;
    if (from == null) return;
    final lo = min(from, index), hi = max(from, index);
    setState(() {
      selected
        ..clear()
        ..addAll(before);
      for (var i = lo; i <= hi; i++) {
        adding ? selected.add(list[i].id) : selected.remove(list[i].id);
      }
    });
  }

  int? _indexAt(Offset global) {
    final hit = HitTestResult();
    WidgetsBinding.instance.hitTestInView(hit, global, View.of(context).viewId);
    for (final e in hit.path) {
      final target = e.target;
      if (target is RenderMetaData && target.metaData is _PhotoAt) return (target.metaData as _PhotoAt).index;
    }
    return null;
  }

  void _dragMove(Offset global, List<Node> list) {
    finger = global;
    final at = _indexAt(global);
    if (at != null) _dragTo(at, list);
    final height = MediaQuery.sizeOf(context).height;
    final speed = global.dy < 140 ? -14.0 : global.dy > height - navRoom(context) - 60 ? 14.0 : 0.0;
    edge?.cancel();
    if (speed == 0) return;
    edge = Timer.periodic(const Duration(milliseconds: 16), (_) {
      if (!scroll.hasClients || anchor == null) return edge?.cancel();
      final p = scroll.position;
      scroll.jumpTo((p.pixels + speed).clamp(p.minScrollExtent, p.maxScrollExtent));
      final f = finger, now = f == null ? null : _indexAt(f);
      if (now != null) _dragTo(now, list);
    });
  }

  void _dragEnd() {
    edge?.cancel();
    if (_following != null) GestureBinding.instance.pointerRouter.removeGlobalRoute(_fingerMoved);
    _following = null;
    anchor = null;
    finger = null;
  }

  List<Node> get chosen => shown.where((n) => selected.contains(n.id)).toList();

  Future<void> _after() async {
    if (mounted) setState(selected.clear);
    await _load();
  }

  // ⋮ on a selection: one photo gets its own sheet, with its picture, the four done most on top and the
  // rest below, as in My files; several get the selection's (K1725).
  Future<void> _more() async {
    final nodes = chosen;
    if (nodes.length == 1) {
      final n = nodes.single;
      return showFileSheet(context, api, n, app: widget.app, changed: _after, trash: () async {
        final how = await beforeDelete(context, [n], api: api);
        if (how == null || !mounted) return;
        if (await guard(context, () => api.trash(n))) {
          if (mounted) await afterDelete(context, how, {n.id});
          if (mounted) saidTrashed(context, api, [n]);
          await _after();
        }
      }, reveal: (n) => revealInFolder(context, api, widget.app, n));
    }
    return selectionActions(context, widget.app, nodes, widget.app.me.rootId, _after);
  }

  Future<void> _trash() async {
    final nodes = chosen;
    // Gone from the grid, and the selection cleared, at once (K1770), before anything is asked or looked
    // up: looking for the phone's own copies of 3000 photos took half a minute, and they stayed on screen
    // all that time (2026-12-05, the owner). Those the server does not take come back, and all of them if
    // the question is answered with no; the list from the server follows quietly (saidTrashed asks for it).
    final before = (images, videos), chosenIds = {for (final n in nodes) n.id}, had = {...selected};
    _going.addAll(chosenIds);
    try {
      await _trashNow(nodes, before, chosenIds, had);
    } finally {
      _going.removeAll(chosenIds);
    }
  }

  /// On its way to the trash: kept off the grid by a load that comes meanwhile.
  final _going = <String>{};

  Future<void> _trashNow(List<Node> nodes, (List<Node>?, List<Node>?) before, Set<String> chosenIds, Set<String> had) async {
    setState(() {
      selected.clear();
      images = images?.where((n) => !chosenIds.contains(n.id)).toList();
      videos = videos?.where((n) => !chosenIds.contains(n.id)).toList();
    });
    // No question first: the notice has Undo (K1737). Only when some are also on this phone, how far (K1765).
    final how = await beforeDelete(context, nodes, api: api);
    if (how == null || !mounted) {
      if (mounted) {
        setState(() {
          images = _backIn(before.$1, images);
          videos = _backIn(before.$2, videos);
          selected.addAll(had);
        });
      }
      return;
    }
    late final TrashResult r;
    if (!await guard(context, () async => r = await trashAll(api, nodes))) {
      _going.removeAll(chosenIds);
      return _after(); // as the server has it
    }
    if (!mounted) return;
    if (r.refused.isNotEmpty) {
      setState(() {
        images = before.$1?.where((n) => !r.trashed.contains(n.id)).toList();
        videos = before.$2?.where((n) => !r.trashed.contains(n.id)).toList();
      });
    }
    await afterDelete(context, how, r.trashed);
    if (mounted) saidTrashed(context, api, [for (final n in nodes) if (r.trashed.contains(n.id)) n], refused: r.refused);
  }

  /// The list as it was before a delete that did not happen, with what came in meanwhile kept.
  static List<Node>? _backIn(List<Node>? was, List<Node>? now) {
    if (was == null) return now;
    final known = {for (final n in was) n.id};
    return [...was, ...?now?.where((n) => !known.contains(n.id))];
  }

  // Choosing for someone (Add photos to an album): a tap chooses, and the bar is there from the start.
  bool get picking => source?.pick != null;

  // What is chosen, shared as in My files (K7202): with people here, one link, or the files sent.
  Widget _shareButton() => IconButton(key: const ValueKey('photos-share'), tooltip: t('Share'), icon: const Icon(LucideIcons.share2), onPressed: () => shareChosen(context, api, chosen));

  PreferredSizeWidget _selectionBar() => AppBar(
        backgroundColor: context.kb.accentSoft,
        leading: picking
            ? IconButton(tooltip: t('Close'), icon: const Icon(LucideIcons.x), onPressed: () => Navigator.pop(context))
            : IconButton(tooltip: t('Clear selection'), icon: const Icon(LucideIcons.x), onPressed: () => setState(selected.clear)),
        titleSpacing: 0,
        title: Text(selected.isEmpty ? source!.title : t('{n} selected', {'n': selected.length}), maxLines: 1, overflow: TextOverflow.ellipsis),
        actions: [
          // With everything chosen the same button undoes it.
          if (selected.isNotEmpty && selected.length < shown.length)
            IconButton(tooltip: t('Select all'), icon: const Icon(LucideIcons.checkCheck), onPressed: () => setState(() => selected.addAll(shown.map((n) => n.id))))
          else if (selected.isNotEmpty)
            IconButton(tooltip: t('Deselect all'), icon: const Icon(LucideIcons.squareMinus), onPressed: () => setState(selected.clear)),
          // Choosing for something: its button is at the bottom, where the thumb is (K1714).
          if (picking)
            const SizedBox(width: 8)
          else if (source?.actions case final actions?) ...[
            // An album's, a person's: their own actions, and the same ⋮ as Photos for what is one's own (K1725).
            ...actions(context, chosen, _after),
            // One's own: the trash in sight too, and ⋮ with everything else Photos has (K1732).
            if (chosen.isNotEmpty && chosen.every((n) => n.album == null)) ...[
              _shareButton(),
              IconButton(key: const ValueKey('photos-trash'), tooltip: t('Move to trash'), icon: Icon(LucideIcons.trash2, color: context.kb.danger), onPressed: _trash),
              IconButton(key: const ValueKey('photos-more'), tooltip: t('More actions'), icon: const Icon(LucideIcons.ellipsisVertical), onPressed: _more),
            ],
          ] else ...[
            IconButton(key: const ValueKey('photos-add-to-album'), tooltip: t('Add to album'), icon: const Icon(LucideIcons.imagePlus), onPressed: () => addToAlbum(context, widget.app, chosen)),
            if (selected.isNotEmpty) _shareButton(),
            IconButton(tooltip: t('Move to trash'), icon: Icon(LucideIcons.trash2, color: context.kb.danger), onPressed: _trash),
            IconButton(key: const ValueKey('photos-more'), tooltip: t('More actions'), icon: const Icon(LucideIcons.ellipsisVertical), onPressed: _more),
          ],
        ],
      );

  // The page says what it shows: on the Videos tab, videos.
  // And, at its end, the folders left out of Photos, the Map and the rest, chosen from the page itself (K1708);
  // the tabs below stay as they were (K1606).
  // Choosing, the bar on top already says what for.
  Widget _title([String tab = 'all']) => picking
      ? const SizedBox(height: 8)
      : source != null
      ? Padding(
          padding: const EdgeInsets.fromLTRB(4, 8, 8, 8),
          child: Row(children: [
            if (Navigator.of(context).canPop()) IconButton(tooltip: t('Back'), icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.maybePop(context)),
            Expanded(
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, mainAxisSize: MainAxisSize.min, children: [
                GestureDetector(
                  key: const ValueKey('source-title'),
                  onTap: source!.onTitleTap,
                  child: Text(source!.title, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.headlineSmall),
                ),
                if (source!.subtitle case final sub?) Text(sub, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodySmall?.copyWith(color: context.kb.muted)),
              ]),
            ),
            ...?source!.trailing?.call(context),
          ]),
        )
      : Padding(
        padding: const EdgeInsets.fromLTRB(Gap.screen, 14, 8, 14),
        child: Row(children: [
          Expanded(child: Text(tab == 'videos' ? t('Videos') : t('Photos'), style: context.type.headlineMedium)),
          IconButton(
            key: const ValueKey('photos-excluded'),
            tooltip: t('Choose folders'),
            icon: Icon(LucideIcons.folderCog, size: 21, color: context.kb.muted),
            onPressed: () => Navigator.push(context, MaterialPageRoute(builder: (_) => ExcludedFoldersScreen(app: widget.app, type: 'media', title: t('Photos')))),
          ),
        ]),
      );

  Widget _tabMark(bool on) => AnimatedContainer(duration: const Duration(milliseconds: 180), height: 2, width: on ? 22 : 0, color: context.kb.accent);

  // The words on the left, the map as an icon at the far right; it is still the last one to swipe to.
  Widget _tabs() => ColoredBox(
        color: Theme.of(context).scaffoldBackgroundColor,
        child: Padding(
          padding: const EdgeInsets.fromLTRB(Gap.screen, 8, Gap.screen, 6),
          child: Row(children: [
            // Longer words in some languages go on past the edge rather than break the row.
            Expanded(
              child: SingleChildScrollView(scrollDirection: Axis.horizontal, child: Row(children: [
                for (final f in const {'all': 'All', 'photos': 'Photos', 'videos': 'Videos', 'albums': 'Albums'}.entries)
                  Padding(
                    // Closer than before (22): with Albums the four words fit a phone in Turkish too (K301).
                    padding: const EdgeInsetsDirectional.only(end: 14),
                    child: Tap(
                      onTap: () => _go(f.key),
                      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.start, children: [
                        Text(t(f.value), style: context.type.titleMedium?.copyWith(color: filter == f.key ? context.kb.text : context.kb.faint)),
                        const SizedBox(height: 6),
                        _tabMark(filter == f.key),
                      ]),
                    ),
                  ),
              ])),
            ),
            Tap(
              onTap: () => _go('map'),
              label: t('Map'),
              child: Column(mainAxisSize: MainAxisSize.min, children: [
                Icon(LucideIcons.map, size: 22, color: filter == 'map' ? context.kb.text : context.kb.faint),
                const SizedBox(height: 6),
                _tabMark(filter == 'map'),
              ]),
            ),
          ]),
        ),
      );

  // Albums (K301): gathered by event, mine and shared with me, between Videos and the map.
  Widget _albumsTab() => Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        _title(),
        _tabs(),
        Expanded(child: AlbumsView(app: widget.app)),
      ]);

  // The map keeps a finger's drags for itself: it is left by its tab, or from the very edge of the screen.
  Widget _mapTab() => Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        _title(),
        _tabs(),
        Expanded(
          child: Stack(fit: StackFit.expand, children: [
            Padding(padding: EdgeInsets.only(bottom: navRoom(context)), child: MediaQuery.removePadding(context: context, removeBottom: true, child: MapScreen(api: api, embedded: true, onDay: _showDay))),
            Positioned(
              left: 0,
              top: 0,
              bottom: 0,
              width: 20,
              child: GestureDetector(
                behavior: HitTestBehavior.translucent,
                onHorizontalDragEnd: (d) {
                  if ((d.primaryVelocity ?? 0) > 100) _go('albums');
                },
              ),
            ),
          ]),
        ),
      ]);

  // One list of rows of known height, not a grid for each day: with those the list only learns how
  // long it is while scrolling, and the date rail cannot say where it is. It is also what keeps
  // tens of thousands of pictures light.
  // Made again only when the list, the columns, the width or the date changes: tens of thousands of
  // photos made into rows on every build were the catch half way through a swipe between tabs.
  final _rowsMade = <String, (List<Node>, int, double, int, List<_Row>, Map<String, int>)>{};

  (List<_Row>, Map<String, int>) _rowsOf(BuildContext context, String tab, List<Node> list) {
    final width = MediaQuery.sizeOf(context).width, now = DateTime.now(), today = now.year * 10000 + now.month * 100 + now.day;
    final had = _rowsMade[tab];
    if (had != null && identical(had.$1, list) && had.$2 == columns && had.$3 == width && had.$4 == today) return (had.$5, had.$6);
    final rows = _rows(context, list), indexOf = {for (final (i, n) in list.indexed) n.id: i};
    _rowsMade[tab] = (list, columns, width, today, rows, indexOf);
    return (rows, indexOf);
  }

  List<_Row> _rows(BuildContext context, List<Node> list) {
    final cell = (MediaQuery.sizeOf(context).width - _gap * (columns - 1)) / columns;
    final rows = <_Row>[];
    int? date; // the day of the last one, as a number: the label is made only when it changes
    String? day;
    DateTime? month;
    var filled = columns;
    final words = MaterialLocalizations.of(context);
    for (final n in list) {
      final when = n.when;
      if (month == null || when.year != month.year || when.month != month.month) {
        month = DateTime(when.year, when.month);
        // The month one is in goes without saying: "Today" is enough at the top. It stays on the rail.
        final now = DateTime.now();
        rows.add(rows.isEmpty && when.year == now.year && when.month == now.month ? _Row(0, when: month) : _Row(_monthHeight, month: words.formatMonthYear(month), when: month));
        day = null;
      }
      final stamp = when.year * 10000 + when.month * 100 + when.day;
      if (stamp != date) {
        date = stamp;
        final label = dayOf(context, when);
        if (label != day) {
          rows.add(_Row(_dayHeight, day: label));
          day = label;
          filled = columns;
        }
      }
      if (filled == columns) {
        rows.add(_Row(cell + _gap));
        filled = 0;
      }
      rows.last.nodes.add(n);
      filled++;
    }
    return rows;
  }

  @override
  Widget build(BuildContext context) {
    // Off on the map, which has its own drags, and while choosing, where a finger means choosing.
    final swipes = selected.isEmpty && filter != 'map';
    return PopScope(
      // Back ends a selection first; from the map it goes to the tab one came from (the edge swipe of
      // Android's gestures is a back too), not out of Photos.
      canPop: (selected.isEmpty || picking) && filter != 'map' && _back == null,
      onPopInvokedWithResult: (popped, _) {
        if (popped) return;
        if (selected.isNotEmpty) {
          setState(selected.clear);
        } else if (_back case final back?) {
          setState(() => _back = null);
          if (_pages.hasClients) _pages.jumpToPage(_order.indexOf(back.tab));
          back.reopen();
        } else {
          _go(_before);
        }
      },
      child: Scaffold(
        appBar: selected.isEmpty && !picking ? null : _selectionBar(),
        // Above the bar at the bottom of the app, not under it (K1713).
        floatingActionButton: picking
            ? AnimatedScale(
                scale: selected.isEmpty ? 0 : 1,
                duration: const Duration(milliseconds: 160),
                child: Padding(
                  padding: EdgeInsets.zero, // the Scaffold keeps it above the bar at the bottom (see navRoom)
                  child: FloatingActionButton.extended(
                    key: const ValueKey('pick-done'),
                    onPressed: selected.isEmpty ? null : () => Navigator.pop(context, [for (final n in chosen) n.id]),
                    icon: const Icon(LucideIcons.check),
                    label: Text(t('Add {n}', {'n': formatCount(selected.length)})),
                  ),
                ),
              )
            : source?.fab == null || selected.isNotEmpty
                ? null
                : source!.fab, // above the bar at the bottom: the Scaffold keeps it so (see navRoom)
        floatingActionButtonLocation: picking ? FloatingActionButtonLocation.centerFloat : null,
        body: SafeArea(
          bottom: false,
          child: NotificationListener<ScrollNotification>(
            onNotification: _listScrolled,
            // Above the pages, not in them: a page being swiped lets no second finger through (the owner,
            // 2026-12-08: a pinch on All went to the tabs). Two fingers down, the pages and the list keep still.
            child: PinchColumns(
              columns: columns,
              onChange: (n) => filter == 'map' || filter == 'albums' ? null : _columns(n),
              onFingers: (two) => setState(() => _pinching = two),
              child: PageView(
                controller: _pages,
                physics: swipes && !_sliding && !_vertical && !_pinching ? const QuickPages() : const NeverScrollableScrollPhysics(),
                onPageChanged: (i) => setState(() {
                  if (filter != 'map') _before = filter;
                  filter = _order[i];
                }),
                children: [for (final tab in _order) KeyedSubtree(key: ValueKey(tab), child: tab == 'map' ? _mapTab() : tab == 'albums' ? _albumsTab() : _tab(context, tab))],
              ),
            ),
          ),
        ),
      ),
    );
  }

  // One tab's photos. Two are built while a finger drags between them; what the rest of the page asks
  // about (the rows, the scroll) is the one it is on.
  Widget _tab(BuildContext context, String tab) {
    final list = shownIn(tab);
    final (rows, indexOf) = _rowsOf(context, tab, list);
    final scroll = _scrolls[tab]!;
    // A viewer open on this tab follows the list as more of it arrives.
    final live = _live.putIfAbsent(tab, () => ValueNotifier(list));
    if (!identical(live.value, list)) WidgetsBinding.instance.addPostFrameCallback((_) => live.value = list);
    if (tab == filter) {
      _lastRows = rows;
      if (_pending != null) WidgetsBinding.instance.addPostFrameCallback((_) => _pointAt());
    }
    return KeyedSubtree(
        key: ValueKey('photos-$tab'),
        child: Stack(children: [
          RefreshIndicator(
        onRefresh: _load,
        child: CustomScrollView(controller: scroll, physics: _pinching ? const NeverScrollableScrollPhysics() : null, slivers: [
          SliverToBoxAdapter(child: _title(tab)),
          // Out of the way going down, back at once going up: one may forget what one is looking at.
          if (source == null) SliverPersistentHeader(floating: true, delegate: _TabsHeader(_tabs(), this)),
          // Only under All: someone looking for a photo in Photos or Videos has no use for them.
          if (stale) SliverToBoxAdapter(child: NoServerBanner(message: t('Offline. Your photos from last time.'), onRetry: _load, stillAway: () => stale)),
          if (tab == 'all' && memories.isNotEmpty && source == null)
            SliverToBoxAdapter(
              child: Padding(
                padding: const EdgeInsets.only(bottom: 6),
                child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
                  Heading(t('On this day'), trailing: IconButton(tooltip: t('Hide'), icon: Icon(LucideIcons.x, size: 18, color: context.kb.muted), onPressed: _hideMemories)),
                  MemoriesRow(api: api, memories: memories, onDay: _showDay),
                ]),
              ),
            ),
          if (images == null || (list.isEmpty && _coming.isNotEmpty))
            SliverPadding(
              padding: const EdgeInsets.all(Gap.screen),
              sliver: SliverGrid.count(crossAxisCount: 3, mainAxisSpacing: 4, crossAxisSpacing: 4, children: [for (var i = 0; i < 15; i++) const Skeleton(height: 100, radius: 12)]),
            )
          else if (list.isEmpty)
            SliverFillRemaining(hasScrollBody: false, child: Empty(icon: LucideIcons.images, title: source != null ? t('Nothing in it yet') : t('No photos yet'), body: source != null ? source!.empty : t('Turn on camera backup, and they arrive here.')))
          else
            SliverVariedExtentList(
              itemExtentBuilder: (i, _) => i < rows.length ? rows[i].height : null,
              delegate: _RowsDelegate(total: rows.fold(0, (a, r) => a + r.height), count: rows.length, (_, i) {
                final row = rows[i];
                if (row.height == 0) return const SizedBox();
                if (row.month != null) return Padding(padding: const EdgeInsets.fromLTRB(Gap.screen, 22, Gap.screen, 4), child: Text(row.month!, maxLines: 1, style: context.type.headlineSmall));
                if (row.day != null) return Padding(padding: const EdgeInsets.fromLTRB(Gap.screen, 18, Gap.screen, 10), child: Text(row.day!, maxLines: 1, style: context.type.titleSmall));
                return Padding(
                  padding: const EdgeInsets.only(bottom: _gap),
                  child: Row(children: [
                    for (var k = 0; k < columns; k++) ...[
                      if (k > 0) const SizedBox(width: _gap),
                      Expanded(
                        child: k < row.nodes.length
                            // Hold, then drag: everything passed over is chosen (or let go of, if the first
                            // one was chosen already), as in a phone's own gallery.
                            ? MetaData(
                                metaData: _PhotoAt(indexOf[row.nodes[k].id]!),
                                behavior: HitTestBehavior.opaque,
                                child: GestureDetector(
                                  onLongPressStart: (_) => _dragStart(indexOf[row.nodes[k].id]!, list),
                                  onLongPressEnd: (_) => _dragEnd(),
                                  onLongPressCancel: _dragEnd,
                                  child: Builder(builder: (tile) => Tap(
                                scale: .96,
                                onTap: () => selected.isEmpty && !picking ? openFile(tile, api, list, row.nodes[k], onChanged: _load, following: live) : _pick(row.nodes[k]),
                                child: Stack(fit: StackFit.expand, children: [
                                  Preview(api: api, node: row.nodes[k], fill: true, radius: 1.6),
                                  if (pointed == row.nodes[k].id) DecoratedBox(decoration: BoxDecoration(border: Border.all(color: context.kb.accent, width: 3))),
                                  if (selected.contains(row.nodes[k].id)) ...[
                                    ColoredBox(color: context.kb.accent.withValues(alpha: .35)),
                                    Positioned(top: 6, left: 6, child: Icon(LucideIcons.circleCheck, size: 20, color: context.kb.onAccent)),
                                  ],
                                ]),
                                  )),
                                ),
                              )
                            : const SizedBox(),
                      ),
                    ],
                  ]),
                );
              }),
            ),
          // The rest of a big library is on its way: said where the list ends for now. The same height either way.
          SliverToBoxAdapter(
            child: SizedBox(
              height: navRoom(context) + 20,
              child: _coming.isEmpty || list.isEmpty ? null : const Align(alignment: Alignment.topCenter, child: SizedBox.square(key: ValueKey('more-coming'), dimension: 18, child: CircularProgressIndicator(strokeWidth: 2))),
            ),
          ),
        ]),
          ),
          if (list.isNotEmpty)
            Positioned(
              top: source != null ? 64 : 100,
              bottom: navRoom(context),
              right: 0,
              left: 0,
              child: ListenableBuilder(
                listenable: scroll,
                builder: (_, _) => DateRail(
                  controller: scroll,
                  labelAt: (f) => MaterialLocalizations.of(context).formatMonthYear(list[(f * (list.length - 1)).round()].when),
                  marks: railMarks([for (final r in rows) r.height], [for (final r in rows) r.when], monthName: MaterialLocalizations.of(context).formatMonthYear),
                ),
              ),
            ),
        ]),
      );
  }
}

/// Which photo a tile shows, found under the finger while choosing by dragging.
class _PhotoAt {
  const _PhotoAt(this.index);
  final int index;
}

const _tabOrder = ['all', 'photos', 'videos', 'albums', 'map'];

class _TabsHeader extends SliverPersistentHeaderDelegate {
  _TabsHeader(this.child, this.vsync);
  final Widget child;
  @override
  final TickerProvider vsync;

  static const height = 50.0;
  @override
  double get minExtent => 0;
  @override
  double get maxExtent => height;
  @override
  FloatingHeaderSnapConfiguration get snapConfiguration => FloatingHeaderSnapConfiguration(duration: const Duration(milliseconds: 160));
  @override
  Widget build(BuildContext context, double shrinkOffset, bool overlapsContent) => SizedBox(height: height, child: OverflowBox(alignment: Alignment.bottomCenter, minHeight: height, maxHeight: height, child: child));
  @override
  bool shouldRebuild(_TabsHeader old) => true;
}
