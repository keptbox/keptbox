import 'dart:async';
import 'dart:io';
import 'dart:math';

import 'package:flutter/gestures.dart';
import 'package:flutter/foundation.dart' show ValueListenable;
import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart';
import 'package:flutter/services.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../api.dart';
import '../phone.dart' show onIOS;
import '../phone_delete.dart';
import '../phone_match.dart';
import '../phone_media.dart';
import '../backup_monitor.dart' show sendByHand;
import '../going_up.dart';
import '../photo_list.dart';
import '../photo_timeline.dart';
import '../i18n.dart';
import '../locked.dart' show LockedMoves;
import '../offline.dart';
import '../transfers.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'actions.dart';
import 'account.dart' show memoriesKey;
import 'file_sheet.dart' show showFileSheet;
import 'files.dart' show notHere, notLoaded, pulled, revealInFolder;
import 'locked.dart' show lockNodes, openLocked;
import 'map.dart';
import 'photo_search.dart';
import 'photo_zoom.dart';
import 'memories.dart';
import 'shell.dart';
import 'viewer.dart';
import '../media_exclusions.dart';
import '../network_wait.dart' show unreachable;
import 'albums.dart';
import 'sections.dart' show CleanupScreen, ExcludedFoldersScreen;

export 'photo_zoom.dart' show dayOf;
/// What Photos shows when it is not the library (K1713): an album's photos, a person's, or one's own to
/// choose some of. The grid, its days and months, the rail, choosing by dragging and the pinch are the
/// same; the tabs, On this day and the map are not there.
class PhotoSource {
  const PhotoSource({required this.title, required this.load, this.zoomKey = 'source-columns', this.subtitle, this.actions, this.pick, this.trailing, this.fab, this.changes, this.leaving, this.empty, this.emptyTitle, this.emptyIcon, this.onTitleTap, this.bare = false, this.phoneFolder, this.badge, this.badges, this.onThisPhone = false, this.locks = false, this.kept, this.picked});
  final PhoneFolder? phoneFolder;
  final bool onThisPhone; // everything in the phone's gallery, and nothing of KeptBox's
  final String title, zoomKey;
  final String? subtitle; // who an album is shared with, and the like

  /// All of it, newest first; given [onPart], that hears what there is so far, the first ones at once.
  final Future<List<Node>> Function(void Function(List<Node> soFar)? onPart) load;

  /// What the selection bar offers, instead of the trash and the library's ⋮: given what is chosen, and
  /// what to call when it is done.
  final List<Widget> Function(BuildContext context, List<Node> chosen, Future<void> Function() done)? actions;

  /// Choosing mode: a tap chooses, and this button answers the chosen ids to whoever opened it.
  final String? pick;

  /// Hears what was chosen that way, before the page closes: more than their ids, for photos of this phone.
  final void Function(List<Node> chosen)? picked;

  /// The name its list is kept under on this phone: there at once the next time, while the server is asked.
  final String? kept;

  /// What is chosen that way goes into the locked folder; the page closes with an answer once it is on its way.
  final bool locks;
  final List<Widget> Function(BuildContext context)? trailing; // in the title's row
  final Widget? fab;
  final Listenable? changes; // loads again when it says so

  /// What is on its way out of here, shown no more.
  final ValueListenable<Set<String>>? leaving;

  /// What a tile's corner says, and what says that it may be another by now.
  final PhotoBadge? Function(Node node)? badge;
  final Listenable? badges;
  final String? empty, emptyTitle;
  final IconData? emptyIcon;

  /// No title of its own: the page around it has one, as the search has its box.
  final bool bare;

  /// A tap on the title: a person's is named this way (K1721).
  final VoidCallback? onTitleTap;
}

class PhotosScreen extends StatefulWidget {
  const PhotosScreen({super.key, required this.app, this.source, this.first = 'all'});
  final App app;
  final PhotoSource? source;
  final String first; // the tab it opens on
  @override
  State<PhotosScreen> createState() => _PhotosScreenState();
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

class _PhotosScreenState extends State<PhotosScreen> with SingleTickerProviderStateMixin, WidgetsBindingObserver {
  List<Node>? images, videos;
  bool stale = false; // the server is away: the newest of what was here last time
  Object? failed; // why a list of its own did not come, with nothing of it to show
  List<Memory> memories = [];
  late String filter = widget.source == null && _tabOrder.contains(widget.first) ? widget.first : 'all';
  String _before = 'all'; // the tab before the map, to go back to
  String get _zoomKey => source?.zoomKey ?? 'photo-columns';
  late final zoom = PhotoZoom(_zoomKey);
  int get columns => zoom.columns;
  bool _hideZoom = false;
  final _fingers = ValueNotifier(0); // on the page now
  double get _footer => navRoom(context) + 76;
  final selected = <String>{};
  // Each tab keeps its own place, and two can be on screen while one slides in.
  final _anchors = {for (final tab in _tabOrder) tab: PhotoAnchor()};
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
    if (n is ScrollUpdateNotification && n.dragDetails != null && !_pinching) {
      final hide = (n.scrollDelta ?? 0) > 0 && n.metrics.pixels > 0;
      if (hide != _hideZoom) setState(() => _hideZoom = hide);
    }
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
    _nearEnd();
    _aheadTimer?.cancel();
    _aheadTimer = Timer(const Duration(milliseconds: 90), _readAhead);
  }

  double get _cell => (MediaQuery.sizeOf(context).width - photoGap * (columns - 1)) / columns;

  void _readAhead() {
    final p = scroll.only;
    if (!mounted || p == null || _lastRows.isEmpty) return;
    final down = p.pixels >= _aheadFrom;
    _aheadFrom = p.pixels;
    final head = _anchors[filter]!.head;
    final from = p.pixels - head - (down ? 0 : p.viewportDimension * 2), to = p.pixels - head + p.viewportDimension * (down ? 3 : 1);
    final cell = _cell;
    var at = 0.0;
    final soon = <Node>[];
    for (final r in _lastRows) {
      if (at > to) break;
      if (at + r.height >= from) soon.addAll(r.nodes);
      at += r.height;
    }
    picturesAhead(context, api, [for (final n in down ? soon : soon.reversed) if (n is! PhonePhoto) n], cell);
  }

  // On its way into the locked folder it is off the page at once, and back on it if it did not go.
  void _movesChanged() {
    if (!mounted) return;
    if (_displayFeed case final feed?) {
      _publish(feed, loading: feed != _timeline && _loading);
    } else {
      setState(_sorted.clear);
    }
  }

  @override
  void initState() {
    super.initState();
    if (_library) {
      _watch.start(_backupChanged);
      WidgetsBinding.instance.addObserver(this);
    }
    Transfers.instance.arrived.addListener(_load);
    Offline.instance.addListener(_redraw);
    LockedMoves.instance.addListener(_movesChanged);
    MediaExclusions.instance.addListener(_load); // a folder left out of Photos, or back (K1704)
    widget.source?.changes?.addListener(_load);
    widget.source?.leaving?.addListener(_leave);
    widget.source?.badges?.addListener(_redraw);
    if (source == null) {
      widget.app.photo.addListener(_photoAsked);
      WidgetsBinding.instance.addPostFrameCallback((_) => _photoAsked()); // asked before this page was ever open
    }
    for (final c in _scrolls.values) {
      c.addListener(_scrolled);
    }
    _load();
    zoom.load().then((_) {
      if (mounted) setState(() {});
    });
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (_library && state == AppLifecycleState.resumed) unawaited(_load(firstPageOnly: true));
  }

  void _columns(int n) {
    if (n == columns || n < zoom.level.least || n > zoom.level.most) return;
    _anchors[filter]!.keepMiddle(scroll);
    setState(() => zoom.pinch(n));
  }

  void _level(PhotoLevel next) {
    if (next == zoom.level) return;
    _anchors[filter]!.keepMiddle(scroll);
    setState(() => zoom.choose(next));
  }

  @override
  void dispose() {
    for (final l in _live.values) {
      l.dispose();
    }
    _watch.dispose();
    WidgetsBinding.instance.removeObserver(this);
    Transfers.instance.arrived.removeListener(_load);
    Offline.instance.removeListener(_redraw);
    LockedMoves.instance.removeListener(_movesChanged);
    widget.app.photo.removeListener(_photoAsked);
    MediaExclusions.instance.removeListener(_load);
    widget.source?.changes?.removeListener(_load);
    widget.source?.leaving?.removeListener(_leave);
    widget.source?.badges?.removeListener(_redraw);
    _aheadTimer?.cancel();
    _verticalRest?.cancel();
    _fingers.dispose();
    _dragEnd();
    PhoneDelete.instance.expectNone(); // after the drag, which looks ahead for what it chose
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

  // One at a time: asked again while it runs (a delete, a backup, a pull), it runs once more after.
  bool _reloadAll = false;

  Future<void> _load({bool firstPageOnly = false}) async {
    _reloadAll |= !firstPageOnly;
    if (_loading) {
      _again = true;
      return;
    }
    _loading = true;
    try {
      do {
        _again = false;
        final reloadAll = _reloadAll;
        _reloadAll = false;
        await _loadOnce(firstPageOnly: !reloadAll);
      } while (_again && mounted);
    } finally {
      _loading = false;
      if (mounted && _library && _access) unawaited(PhoneMatch.instance.run(api)); // those of the two that are one
      WidgetsBinding.instance.addPostFrameCallback((_) => _nearEnd());
    }
  }

  // The beginning of the list: enough to fill the screen many times, and quick to read.
  static const _keptMost = 500;

  Future<void> _showKept(String name) async {
    final last = await Offline.instance.listing(name);
    if (!mounted || images != null || last == null || last.isEmpty) return;
    final ended = failed != null; // the server failed before this was read: what is here is shown all the same
    setState(() {
      images = last;
      videos = const [];
      failed = null;
      _coming = {if (last.length == _keptMost && !ended) 'images'}; // more of it than was kept
    });
  }

  Future<void> _loadOnce({required bool firstPageOnly}) async {
    if (source case final from? when !_library) {
      if (failed != null && mounted) setState(() => failed = null);
      try {
        final first = images == null;
        if (first && from.kept != null) unawaited(_showKept(from.kept!));
        final list = await from.load(!first
            ? null
            : (some) {
                if (!mounted || some.length < (images?.length ?? 0)) return; // last time's are more: they stay until all is there
                setState(() {
                  images = some;
                  videos = const [];
                  _coming = {'images'};
                });
              });
        if (from.kept case final name?) unawaited(Offline.instance.saveListing(name, list.take(_keptMost).toList()));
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
      } catch (e, stack) {
        // What is shown stays. That the server is away stands on Home and nowhere else.
        final away = unreachable(e), said = wordsFor(e, stack);
        if (!mounted) return;
        setState(() {
          _coming = {};
          stale = away;
          failed = images == null ? e : null;
        });
        if (failed == null && !away) say(context, said, kind: Notice.error);
      }
      return;
    }
    final access = await PhoneLibrary.instance.access();
    if (!mounted) return;
    setState(() => _access = access);
    final folder = source?.phoneFolder;
    final status = access ? PhotoStatus.read() : Future.value(PhotoStatus({}, {}, {}));
    final lanes = <PhotoLane>[];
    var offline = false, phoneFailed = false;
    for (final video in [false, true]) {
      final kind = video ? 'videos' : 'images';
      if (folder == null && !(source?.onThisPhone ?? false)) {
        lanes.add(PhotoLane(video, false, (_, offset) async {
          final whole = PhotoList.of(api, kind);
          try {
            // The whole list where there is one already, with what changed (ADR 0069). The first time the first page
            // is on the screen before that.
            if (offset == 0 && !whole.old && await whole.kept() != null) {
              await whole.refresh();
              if (whole.all case final all?) return (items: all, more: false);
            }
            return await api.photoPage(kind, offset, offset == 0 ? 160 : 500);
          } on ApiError catch (e) {
            if (e.status != 0 && e.status < 500) {
              if (offset > 0) rethrow;
              _failed(e);
              return (items: <Node>[], more: false);
            }
            offline = true;
            if (offset > 0) rethrow;
            if (await whole.kept() case final all?) return (items: all, more: false);
            final cached = await Offline.instance.listing(video ? 'list-videos' : 'list-photos');
            // Kept from an earlier visit: whose each one is was not kept, so the share sheet asks (share-sheet).
            return (items: [for (final n in cached ?? const <Node>[]) n..ownershipUnknown = true], more: false);
          }
        }));
      }
      if (access) {
        lanes.add(PhotoLane(video, true, (last, _) async {
          try {
            final many = last == null ? 160 : 2000, page = await PhoneLibrary.instance.page(video, folder?.id, last as PhonePhoto?, many);
            return (items: page, more: page.length == many);
          } on Exception {
            if (last != null) rethrow;
            if (!phoneFailed) _failed(const FormatException('Media library'));
            phoneFailed = true;
            return (items: <Node>[], more: false);
          }
        }));
      }
    }
    final feed = PhotoTimeline(lanes, PhotoStatus({}, {}, {}));
    final tab = filter;
    final previous = _timeline;
    final target = firstPageOnly ? 0 : previous?.rows(tab).length ?? 0;
    final oldPage = _pageWork;
    try {
      // A slow server does not hold up the first screen of phone photos.
      final local = lanes.where((l) => l.local).toList();
      final remote = lanes.where((l) => !l.local).toList();
      await Future.wait([
        Future.wait(remote.map((lane) => lane.advance())),
        () async {
          await Future.wait(local.map((lane) => lane.advance()));
          PhotoTimeline? first;
          final last = [
            if (images == null && remote.isNotEmpty)
              for (final video in [false, true])
                if (await PhotoList.of(api, video ? 'videos' : 'images').kept() case final all?) PhotoLane.whole(video, all),
          ];
          if (mounted && images == null && remote.any((l) => l.more && l.last == null) &&
              (last.isNotEmpty || local.any((l) => l.items.isNotEmpty))) {
            // What the marks on the photos say is read from this phone: the first photos wait for it a moment.
            final said = await status.timeout(const Duration(milliseconds: 600), onTimeout: () => feed.status);
            if (mounted) _publish(first = PhotoTimeline([...local, ...last], said), loading: true);
          }
          feed.status = await status;
          if (mounted && first != null && _displayFeed == first) {
            first.status = feed.status;
            await first.checkCopies();
            if (!mounted || _displayFeed != first) return;
            _publish(first, loading: true);
          }
        }(),
      ]);
      await oldPage;
      if (!mounted) return;
      if (firstPageOnly && !offline) _recognizeRestoredCopies(feed);
      if (firstPageOnly && previous != null) {
        for (final lane in lanes) {
          for (final old in previous.lanes) {
            if (lane.video == old.video && lane.local == old.local) lane.keepOlderFrom(old);
          }
        }
      }
      await feed.checkCopies();
      while (mounted && feed.rows(tab).length < target && feed.pending(tab).isNotEmpty) {
        await feed.next(tab);
        await feed.checkCopies();
      }
      if (!mounted) return;
      stale = offline;
      _timeline = feed;
      if (access) unawaited(PhotoMarks.instance.keep(feed.marks));
      if (!firstPageOnly && !offline) _recognizeRestoredCopies(feed);
      _publish(feed);
      if (!mounted || folder != null || offline) return;
      if (lanes.any((l) => !l.local)) unawaited(_wholeLists());
      for (final lane in lanes.where((l) => !l.local && l.more)) {
        unawaited(Offline.instance.saveListing(lane.video ? 'list-videos' : 'list-photos', lane.items.take(500).toList()));
      }
      unawaited(_loadMemories());
    } on Exception catch (e) {
      _failed(e);
    }
  }

  // The first time on this phone: the whole list comes behind what is on the screen, and is shown once, when it is there.
  Future<void> _wholeLists() async {
    final lists = [for (final kind in ['images', 'videos']) PhotoList.of(api, kind)];
    if (lists.every((l) => l.old || l.all != null)) return;
    try {
      await Future.wait([for (final l in lists) if (l.all == null) l.refresh()]);
    } on ApiError {
      return; // it comes in parts meanwhile, and is asked for again the next time
    }
    if (mounted && lists.any((l) => l.all != null)) await _load(firstPageOnly: true);
  }

  Future<void> _loadMemories() async {
    final prefs = await SharedPreferences.getInstance();
    final show = prefs.getBool(memoriesKey) ?? true;
    final earlier = show ? await api.onThisDay(DateTime.now()).catchError((_) => <Memory>[]) : <Memory>[];
    if (mounted && show == (prefs.getBool(memoriesKey) ?? true) && (earlier.isNotEmpty || memories.isNotEmpty)) {
      setState(() => memories = earlier);
    }
  }

  final _watch = PhotoWatch();
  bool get _library => source == null || source!.phoneFolder != null || source!.onThisPhone;
  bool _access = false;
  Future<void>? _pageWork;
  PhotoTimeline? _timeline, _displayFeed;
  final _mergedRows = <String, List<Node>>{};
  Set<String> _coming = {};

  void _failed(Exception e) {
    if (!mounted) return;
    setState(() {
      _coming = {};
      images ??= const [];
      videos ??= const [];
    });
    say(context, e is ApiError ? e.message : t('Cannot read photos on this phone'), kind: Notice.error);
  }

  int _revision = 0;
  Future<void> _backupChanged() async {
    final feed = _displayFeed;
    if (feed == null || !_access) return;
    final revision = ++_revision;
    final status = await PhotoStatus.read();
    if (!mounted || feed != _displayFeed || revision != _revision) return;
    feed.status = status;
    await feed.checkCopies();
    unawaited(PhotoMarks.instance.keep(feed.marks));
    if (mounted && feed == _displayFeed && revision == _revision) {
      _publish(feed, loading: feed != _timeline && _loading);
    }
  }

  void _publish(PhotoTimeline feed, {bool loading = false}) {
    List<Node> left(List<Node> all) => all.where((n) => !_going.contains(n.id) && !LockedMoves.instance.hides(n)).toList();
    final tabs = feed.tabs();
    final following = _following, heldIndex = anchor;
    final held = following == null || heldIndex == null ? null : feed.tileId(following[heldIndex]);
    final earlier = {if (held != null) for (final n in following!) if (before.contains(n.id)) feed.tileId(n)};
    final was = {if (selected.isNotEmpty) for (final n in shown) if (selected.contains(n.id)) feed.tileId(n)};
    setState(() {
      _displayFeed = feed;
      images = left(tabs.photos);
      videos = left(tabs.videos);
      _mergedRows
        ..clear()
        ..['photos'] = images!
        ..['videos'] = videos!
        ..['all'] = left(tabs.all);
      _coming = {for (final lane in feed.lanes) if (lane.more) lane.video ? 'videos' : 'images'};
      if (loading) _coming = {'images', 'videos'};
      if (held != null) {
        final list = shown;
        final index = list.indexWhere((n) => feed.tileId(n) == held);
        if (index < 0) {
          _dragEnd();
        } else {
          _follow(list);
          anchor = index;
          before = {for (final n in list) if (earlier.contains(feed.tileId(n))) n.id};
        }
      }
      if (selected.isNotEmpty) {
        selected
          ..clear()
          ..addAll(shown.where((n) => was.contains(feed.tileId(n))).map((n) => n.id));
      }
    });
    WidgetsBinding.instance.addPostFrameCallback((_) => _nearEnd());
  }

  Future<void> _nearEnd() async {
    final feed = _timeline;
    final tab = filter;
    if (!mounted || _loading || _pageWork != null || feed == null || !_moreComing(tab) ||
        tab == 'albums' || tab == 'map' || feed.pending(tab).isEmpty) {
      return;
    }
    // With the server's list whole, the phone's own follows at once, however far one is from its end: all of it, and
    // then the page is drawn once. Else more comes as one scrolls.
    final rest = feed.pending('all').every((l) => l.local), p = scroll.only;
    if (!rest && (p == null || !p.hasContentDimensions || (_pending == null && p.extentAfter > p.viewportDimension * 1.5))) return;
    _pageWork = () async {
      try {
        final oldLengths = {for (final lane in feed.lanes) lane: lane.items.length};
        do {
          await feed.next(rest ? 'all' : tab);
        } while (rest && mounted && feed == _timeline && !_loading && feed.pending('all').isNotEmpty);
        await feed.checkCopies();
        if (mounted && feed == _timeline && !_loading) {
          _recognizeRestoredCopies(feed, after: oldLengths);
          _publish(feed);
          if (_pending != null && feed.pending(tab).isEmpty && !shown.any((n) => n.id == _pending)) {
            _notHere();
          }
        }
      } on Exception catch (e) {
        _failed(e);
      }
    }();
    try {
      await _pageWork;
    } finally {
      _pageWork = null;
    }
  }

  bool _moreComing(String tab) => switch (tab) {
    'photos' => _coming.contains('images'),
    'videos' => _coming.contains('videos'),
    _ => _coming.isNotEmpty,
  };

  // Sorted once per tab and per list: a build should not sort twenty thousand photos.
  final _sorted = <String, (List<Node>?, List<Node>?, Set<String>, List<Node>)>{};

  List<Node> get shown => shownIn(filter);
  final _live = <String, ValueNotifier<List<Node>>>{};

  List<Node> shownIn(String tab) {
    if (_mergedRows[tab] case final rows?) return rows;
    final had = _sorted[tab];
    if (had != null && identical(had.$1, images) && identical(had.$2, videos) && identical(had.$3, _coming)) return had.$4;
    final list = newestFirst([
      if (tab != 'videos') (items: images ?? const [], more: _coming.contains('images')),
      if (tab != 'photos') (items: videos ?? const [], more: _coming.contains('videos')),
    ]);
    if (LockedMoves.instance.hidesSome) list.removeWhere(LockedMoves.instance.hides);
    _sorted[tab] = (images, videos, _coming, list);
    return list;
  }

  // From a story to its day among all the photos, marked for a moment. It may still be on its way in a
  // big library, in which case this is tried again as the pages arrive.
  String? pointed, _pending;
  List<PhotoRow> _lastRows = [];

  // From a story to its day: back returns to the story, on the tab it was opened from (the map, or
  // here), not out of Photos.
  ({String tab, VoidCallback reopen})? _back;

  void _showDay(Node n, VoidCallback? back) {
    setState(() {
      _back = back == null ? null : (tab: filter, reopen: back);
      filter = 'all';
      _pending = n.id;
    });
    if (_pages.hasClients) _pages.jumpToPage(0);
    WidgetsBinding.instance.addPostFrameCallback((_) => _pointAt());
  }

  // Show in Photos, from a file's sheet: among all of them, where it lies by its day.
  void _photoAsked() {
    final n = widget.app.photo.value;
    if (n == null || !mounted) return;
    widget.app.photo.value = null;
    selected.clear();
    _showDay(n, null);
  }

  // It is not among them: its folder was left out of Photos, say.
  void _notHere() {
    _pending = null;
    say(context, t('It is not on the Photos page. Its folder may have been left out of Photos.'));
  }

  void _pointAt() {
    final id = _pending;
    final p = scroll.only;
    if (id == null || !mounted || p == null) return;
    final i = _lastRows.indexWhere((r) => r.nodes.any((n) => n.id == id));
    if (i < 0) {
      if (!_loading && _pageWork == null && images != null && !_moreComing('all')) return _notHere();
      unawaited(_nearEnd());
      return;
    }
    _pending = null;
    final head = _anchors[filter]!.head;
    final before = _lastRows.take(i).fold<double>(0, (a, r) => a + r.height);
    scroll.jumpTo((head + before - (p.viewportDimension - _lastRows[i].height) / 2).clamp(0.0, p.maxScrollExtent));
    setState(() => pointed = id);
    Timer(const Duration(milliseconds: 2400), () {
      if (mounted) setState(() => pointed = null);
    });
  }

  void _pick(Node n) {
    setState(() => selected.contains(n.id) ? selected.remove(n.id) : selected.add(n.id));
    _mayGo();
  }

  // The bin may be next: whether this phone has them too is found out meanwhile.
  void _mayGo() {
    if (selected.isEmpty) PhoneDelete.instance.expectNone();
    if (!picking && selected.isNotEmpty && !_library) PhoneDelete.instance.expect([for (final n in shown) if (n is! PhonePhoto && selected.contains(n.id)) n]);
  }

  // Choosing by dragging: from the photo held to the one under the finger, kept in step with what
  // was chosen before; the list scrolls by itself near the top or bottom edge.
  int? anchor;
  bool adding = true;
  Set<String> before = {};
  Offset? finger;
  Timer? edge;
  List<Node>? _following;
  Map<String, int> _followingIndex = {};

  void _follow(List<Node> list) {
    _following = list;
    _followingIndex = {for (final (index, node) in list.indexed) node.id: index};
  }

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
    _follow(list);
    GestureBinding.instance.pointerRouter.addGlobalRoute(_fingerMoved);
  }

  void _fingerMoved(PointerEvent e) {
    if (_following == null) return;
    if (e is PointerMoveEvent) _dragMove(e.position);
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

  String? _tileAt(Offset global) {
    final hit = HitTestResult();
    WidgetsBinding.instance.hitTestInView(hit, global, View.of(context).viewId);
    for (final e in hit.path) {
      final target = e.target;
      if (target case RenderMetaData(metaData: _PhotoAt(:final tab, :final id)) when tab == filter) return id;
    }
    return null;
  }

  void _dragAt(Offset global) {
    final list = _following, id = _tileAt(global);
    if (list == null || id == null) return;
    if (_followingIndex[id] case final index?) _dragTo(index, list);
  }

  void _dragMove(Offset global) {
    finger = global;
    _dragAt(global);
    final height = MediaQuery.sizeOf(context).height;
    final speed = global.dy < 140 ? -14.0 : global.dy > height - navRoom(context) - 60 ? 14.0 : 0.0;
    edge?.cancel();
    if (speed == 0) return;
    edge = Timer.periodic(const Duration(milliseconds: 16), (_) {
      if (!scroll.hasClients || anchor == null) return edge?.cancel();
      final p = scroll.position;
      scroll.jumpTo((p.pixels + speed).clamp(p.minScrollExtent, p.maxScrollExtent));
      if (finger case final at?) _dragAt(at);
    });
  }

  void _dragEnd() {
    edge?.cancel();
    if (_following != null) GestureBinding.instance.pointerRouter.removeGlobalRoute(_fingerMoved);
    _following = null;
    _followingIndex = {};
    anchor = null;
    finger = null;
    _mayGo();
  }

  List<Node> get chosen => shown.where((n) => selected.contains(n.id)).toList();

  // On their way out of here: gone from the list before the server has answered.
  void _leave() {
    final going = widget.source!.leaving!.value;
    if (going.isEmpty || !mounted) return;
    setState(() {
      selected.removeWhere(going.contains);
      images = images?.where((n) => !going.contains(n.id)).toList();
      videos = videos?.where((n) => !going.contains(n.id)).toList();
    });
  }

  Future<void> _after() async {
    if (mounted) setState(selected.clear);
    await _load();
  }

  // ⋮ on a selection: one photo gets its own sheet, with its picture, the four done most on top and the
  // rest below, as in My files; several get the selection's (K1725).
  Future<void> _more() async {
    final nodes = _serverChosen;
    if (nodes.isEmpty) {
      final local = chosen;
      if (local.isEmpty) return;
      return showPanel<void>(context, (c) => Material(type: MaterialType.transparency, child: Column(mainAxisSize: MainAxisSize.min, children: [
        if (local.length == 1) ListTile(title: Text(local.single.name)),
        ListTile(
          key: const ValueKey('sel-lock'),
          leading: Icon(LucideIcons.folderLock, color: c.kb.icon),
          title: Text(t('Move to locked folder')),
          onTap: () {
            Navigator.pop(c);
            unawaited(_lockSelection(local));
          },
        ),
        ListTile(
          leading: Icon(LucideIcons.trash2, color: c.kb.danger),
          title: Text(t('Delete')),
          onTap: () {
            Navigator.pop(c);
            unawaited(_deleteSelection(local));
          },
        ),
      ])));
    }
    if (nodes.length == 1 && chosen.length == 1) {
      final n = nodes.single;
      return showFileSheet(context, api, n, app: widget.app, onBar: _onBar, changed: _after, trash: () async {
        if (_mergedDelete) {
          await _deleteSelection([n]);
          return;
        }
        final how = await beforeDelete(context, [n], api: api);
        if (how == null || !mounted) return;
        if (await guard(context, () => api.trash(n))) {
          final phone = mounted ? await afterDelete(context, how, {n.id}) : null;
          if (mounted) saidTrashed(context, api, [n], phone: phone);
          await _after();
        }
      }, reveal: (n) => revealInFolder(context, api, widget.app, n), lock: () => _lockSelection([n]), inPhotos: source != null || filter != 'all');
    }
    // Those only on this phone go into the locked folder with the rest.
    return selectionActions(context, widget.app, nodes, widget.app.me.rootId, _after, onBar: _onBar, lock: () => _lockSelection(chosen));
  }

  bool _taking = false; // asked twice, it goes in once
  Future<void> _picked() async {
    final ids = [for (final n in chosen) n.id];
    source!.picked?.call(chosen);
    if (!source!.locks) return Navigator.pop(context, ids);
    if (_taking) return;
    _taking = true;
    try {
      if (await _lockSelection(chosen) && mounted) Navigator.pop(context, ids);
    } finally {
      _taking = false;
    }
  }

  /// Into the locked folder (ADR 0064). A tile of this phone is locked in KeptBox where it is backed up; where it is
  /// not, or the copy its badge promised is not there any more, it is sent.
  Future<bool> _lockSelection(List<Node> nodes) async {
    final feed = _displayFeed;
    final after = picking ? () async {} : _after; // a page to choose on closes, and need not read everything again
    if (feed == null || !nodes.any((n) => n is PhonePhoto) && !_mergedDelete) return lockNodes(context, widget.app, nodes, after);
    final status = feed.status;
    late final DeleteSort sorted;
    if (!await guard(context, () async => sorted = await _sortSelection(nodes, feed, status)) || !mounted) return false;
    return lockNodes(context, widget.app, sorted.server.values.toList(), after,
      alone: [for (final n in nodes) if (n is PhonePhoto && (sorted.held.containsKey(n.id) || sorted.phone.containsKey(n.id))) n],
      pairs: {for (final id in sorted.server.keys) id: ?sorted.phone[id]});
  }

  /// The server's file of a photo shown as backed up. One that is not there any more is not backed up, and is said so.
  Future<Node?> _servedOf(PhonePhoto photo) async {
    final id = _displayFeed?.status.nodeOf(photo.asset, photo.size);
    if (id == null) return null;
    try {
      final n = await api.node(id);
      if (n.trashedAt == null) return n;
    } on ApiError catch (e) {
      if (e.status != 403 && e.status != 404) return null; // no answer: as it was
    } on Exception {
      return null;
    }
    if (mounted) setState(() => _unavailableCopies.add(id));
    return null;
  }

  Future<DeleteSort> _sortSelection(List<Node> nodes, PhotoTimeline feed, PhotoStatus status) async {
    try {
      return await sortPhotoSelection(api, nodes,
        phoneOf: (n) => n is PhonePhoto ? (asset: n.asset, backup: status.nodeOf(n.asset, n.size), size: n.size) : null,
        assetOf: feed.assetOf,
        matches: (id, other, size) {
          final receipt = status.links[id];
          // In a folder somebody shares too: the backup may go there (ADR 0080).
          return receipt != null && !other.isDir && other.trashedAt == null && other.isOf(size) && (receipt.size < 0 || other.isOf(receipt.size));
        },
        progress: (done, total) {
          if (mounted) setState(() => _checkingCopies = (done, total));
        },
        stop: () => !mounted);
    } finally {
      if (mounted && _checkingCopies != null) setState(() => _checkingCopies = null);
    }
  }

  bool get _mergedDelete => _library && (Platform.isAndroid || _access);

  bool _deleting = false;
  (int, int)? _checkingCopies;
  final _unavailableCopies = <String>{};

  void _recognizeRestoredCopies(PhotoTimeline feed, {Map<PhotoLane, int> after = const {}}) {
    if (_unavailableCopies.isEmpty) return;
    for (final lane in feed.lanes.where((lane) => !lane.local)) {
      _unavailableCopies.removeAll(lane.items.skip(after[lane] ?? 0).where((n) => n.trashedAt == null).map((n) => n.id));
    }
  }

  void _redraw() => setState(() {});

  PhotoBadge? _badge(Node node) {
    if (node is! PhonePhoto && Offline.instance.hasCopy(node)) return PhotoBadge.onPhone;
    if (source?.badge case final badge?) return badge(node);
    final feed = _displayFeed;
    if (feed == null) return null;
    if (node is PhonePhoto && _unavailableCopies.contains(feed.status.nodeOf(node.asset, node.size))) return PhotoBadge.notBackedUp;
    return feed.badge(node);
  }

  /// Whether any of them went.
  Future<bool> _deleteSelection(List<Node> nodes) async {
    if (_deleting) return false;
    _deleting = true;
    try {
      return await _deleteMerged(nodes);
    } finally {
      _deleting = false;
    }
  }

  /// Sends a photo of this phone alone now, as the backup would; what went wrong, or null.
  Future<String?> _sendByHand(PhonePhoto n) async {
    final why = await sendByHand(api, widget.app.me.rootId, [(asset: n.asset, album: n.bucket)], name: n.name);
    unawaited(_wentUp([n]));
    return why;
  }

  // What the corners said meanwhile is let go once the page has read it itself.
  Future<void> _wentUp(List<PhonePhoto> photos) async {
    if (mounted) await _after();
    GoingUp.instance.forget([for (final n in photos) n.asset]);
  }

  List<PhonePhoto> get _notBackedUp => [for (final n in chosen) if (n is PhonePhoto && _badge(n) == PhotoBadge.notBackedUp && !GoingUp.instance.waits(n.asset)) n];

  /// Sends the chosen ones that are on this phone alone. Choosing is over at once, and each says in its corner how far it is.
  Future<void> _backUpChosen() async {
    final photos = _notBackedUp;
    setState(selected.clear);
    if (photos.isEmpty) return;
    final why = await sendByHand(api, widget.app.me.rootId, [for (final n in photos) (asset: n.asset, album: n.bucket)], name: photos.length == 1 ? photos.single.name : null);
    if (mounted) say(context, why ?? (photos.length == 1 ? t('Backed up') : t('{n} backed up', {'n': formatCount(photos.length)})), kind: why == null ? Notice.success : Notice.warning);
    await _wentUp(photos);
  }

  Widget _backUpButton() => IconButton(key: const ValueKey('photos-backup'), tooltip: t('Back up'), icon: const Icon(LucideIcons.cloudUpload), onPressed: _backUpChosen);

  Future<bool> _deleteMerged(List<Node> nodes) async {
    final feed = _displayFeed;
    if (feed == null) return false;
    final status = feed.status;
    var changed = false;
    await guard(context, () async {
      // A phone tile whose KeptBox copy is gone or changed is never deleted as if it were kept there (rev-photos2 1):
      // its badge said backed up, and the person chose on that. It is said first.
      final sorted = await _sortSelection(nodes, feed, status);
      if (!mounted) return;
      if (sorted.gone.isNotEmpty) setState(() => _unavailableCopies.addAll(sorted.gone));
      changed = await deletePhotos(context, api, sorted.server.values.toList(), sorted.phone,
        held: sorted.held, twins: sorted.twins, onTrashed: _unavailableCopies.addAll);
    });
    if (changed && mounted) await _after();
    return changed;
  }

  Future<void> _trash() async {
    final nodes = chosen;
    if (_mergedDelete) {
      await _deleteSelection(nodes);
      return;
    }
    // Gone from the grid, and the selection cleared, at once (K1770), before anything is asked or looked
    // up: looking for the phone's own copies of 3000 photos took half a minute, and they stayed on screen
    // all that time (2026-12-05, the owner). Those the server does not take come back, and all of them if
    // the question is answered with no; the list from the server follows quietly (saidTrashed asks for it).
    _mergedRows.clear();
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
          _mergedRows.clear();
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
        _mergedRows.clear();
        images = before.$1?.where((n) => !r.trashed.contains(n.id)).toList();
        videos = before.$2?.where((n) => !r.trashed.contains(n.id)).toList();
      });
    }
    final phone = await afterDelete(context, how, r.trashed);
    if (mounted) saidTrashed(context, api, [for (final n in nodes) if (r.trashed.contains(n.id)) n], refused: r.refused, phone: phone);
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
  List<Node> get _serverChosen => chosen.where((n) => n is! PhonePhoto).toList();
  // On the bar already, so not in the sheet of its ⋮.
  Set<String> get _onBar => {'share', 'trash', if (source?.actions == null && _notBackedUp.isEmpty) 'album'};
  Widget _shareButton() => IconButton(key: const ValueKey('photos-share'), tooltip: t('Share'), icon: const Icon(LucideIcons.share2), onPressed: () => shareChosen(context, api, _serverChosen));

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
            if (chosen.isNotEmpty && chosen.every((n) => n.album == null && !n.locked)) ...[
              _shareButton(),
              IconButton(key: const ValueKey('photos-trash'), tooltip: t('Move to trash'), icon: Icon(LucideIcons.trash2, color: context.kb.danger), onPressed: _trash),
              IconButton(key: const ValueKey('photos-more'), tooltip: t('More actions'), icon: const Icon(LucideIcons.ellipsisVertical), onPressed: _more),
            ],
          ] else ...[
            if (_notBackedUp.isNotEmpty) _backUpButton(),
            if (_serverChosen.isNotEmpty) ...[
              if (_notBackedUp.isEmpty) IconButton(key: const ValueKey('photos-add-to-album'), tooltip: t('Add to album'), icon: const Icon(LucideIcons.imagePlus), onPressed: () => addToAlbum(context, widget.app, _serverChosen)),
              _shareButton(),
            ],
            IconButton(tooltip: t('Move to trash'), icon: Icon(LucideIcons.trash2, color: context.kb.danger), onPressed: _trash),
            IconButton(key: const ValueKey('photos-more'), tooltip: t('More actions'), icon: const Icon(LucideIcons.ellipsisVertical), onPressed: _more),
          ],
        ],
      );

  // The page says what it shows: on the Videos tab, videos.
  // And, at its end, the folders left out of Photos, the Map and the rest, chosen from the page itself (K1708);
  // the tabs below stay as they were (K1606).
  // Choosing, the bar on top already says what for.
  // Albums puts its own words there and its plus, as it is arranged (ADR 0084).
  Widget _title([String tab = 'all', Widget? words, List<Widget> actions = const []]) => picking || (source?.bare ?? false)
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
          Expanded(child: words ?? Text(tab == 'videos' ? t('Videos') : t('Photos'), style: context.type.headlineMedium)),
          if ((Platform.isAndroid || onIOS) && !_access)
            IconButton(tooltip: t('Show photos on this phone'), icon: const Icon(LucideIcons.smartphone),
              onPressed: () async { if (await PhoneLibrary.instance.access(ask: true) && mounted) await _load(); }),
          IconButton(
            key: const ValueKey('photos-search'),
            tooltip: t('Search in Photos'),
            icon: Icon(LucideIcons.search, size: 21, color: context.kb.muted),
            onPressed: () => Navigator.push(context, MaterialPageRoute<void>(builder: (_) => PhotoSearchScreen(app: widget.app))),
          ),
          ...actions,
          _menu(tab),
        ]),
      );

  // The rest of the top, with its words: what is chosen once and then forgotten needs no icon of its own (the owner chose
  // this drawing, 2026-12-23).
  Widget _menu(String tab) => PopupMenuButton<VoidCallback>(
        key: const ValueKey('photos-menu'),
        popUpAnimationStyle: quickMenu,
        tooltip: t('More actions'),
        icon: Icon(LucideIcons.ellipsisVertical, size: 21, color: context.kb.muted),
        onSelected: (go) => go(),
        itemBuilder: (c) => [
          menuLine(c, () => openLocked(context, widget.app), LucideIcons.folderLock, t('Locked folder')),
          menuLine(c, () => Navigator.push(context, MaterialPageRoute<void>(builder: (_) => ExcludedFoldersScreen(app: widget.app, type: 'media', title: t('Photos')))), LucideIcons.folderCog, t('Folders shown')),
          if (filter != 'albums' && filter != 'map') menuLine(c, _sizePanel, LucideIcons.layoutGrid, t('Picture size')),
          menuLine(c, () => Navigator.push(context, MaterialPageRoute<void>(builder: (_) => CleanupScreen(api: api, app: widget.app))), LucideIcons.brushCleaning, t('Clean up')),
        ],
      );

  // What two fingers do on the page, with buttons.
  void _sizePanel() => showPanel<void>(context, (_) => StatefulBuilder(builder: (c, again) {
        void change(void Function() what) {
          what();
          again(() {});
        }

        return Padding(
          padding: const EdgeInsets.fromLTRB(22, 4, 22, 24),
          child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
            Text(t('Picture size'), style: c.type.titleLarge),
            const SizedBox(height: 16),
            Segments(
              values: [for (final l in PhotoLevel.values) l.label],
              at: zoom.level.index,
              onChoose: (i) => change(() => _level(PhotoLevel.values[i])),
            ),
            const SizedBox(height: 14),
            Row(children: [
              Expanded(child: Text(t('{n} side by side', {'n': columns}), style: c.type.bodyLarge)),
              IconButton.filledTonal(tooltip: t('Smaller pictures'), icon: const Icon(LucideIcons.minus, size: 20), onPressed: columns >= zoom.level.most ? null : () => change(() => _columns(columns + 1))),
              const SizedBox(width: 8),
              IconButton.filledTonal(tooltip: t('Larger pictures'), icon: const Icon(LucideIcons.plus, size: 20), onPressed: columns <= zoom.level.least ? null : () => change(() => _columns(columns - 1))),
            ]),
          ]),
        );
      }));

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
  Widget _albumsTab() => AlbumsView(app: widget.app, title: (words, actions) => _title('albums', words, actions), tabs: _tabs());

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
  final _rowsMade = <String, (List<Node>, int, double, int, List<PhotoRow>, PhotoLevel)>{};

  List<PhotoRow> _rowsOf(BuildContext context, String tab, List<Node> list) {
    final width = MediaQuery.sizeOf(context).width, now = DateTime.now(), today = now.year * 10000 + now.month * 100 + now.day;
    final had = _rowsMade[tab];
    if (had != null && identical(had.$1, list) && had.$2 == columns && had.$3 == width && had.$4 == today && had.$6 == zoom.level) return had.$5;
    final rows = photoRows(context, list, columns, width, level: zoom.level);
    _rowsMade[tab] = (list, columns, width, today, rows, zoom.level);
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
                    onPressed: selected.isEmpty ? null : _picked,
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
          child: Listener(
            onPointerDown: (_) => _fingers.value++,
            onPointerUp: (_) => _fingers.value--,
            onPointerCancel: (_) => _fingers.value--,
            child: NotificationListener<ScrollNotification>(
            onNotification: _listScrolled,
            // Above the pages, not in them: a page being swiped lets no second finger through (the owner,
            // 2026-12-08: a pinch on All went to the tabs). Two fingers down, the pages and the list keep still.
            child: PinchColumns(
              columns: columns,
              least: filter == 'albums' || filter == 'map' ? columns : zoom.level.least,
              most: filter == 'albums' || filter == 'map' ? columns : zoom.level.most,
              onChange: (n) => filter == 'map' || filter == 'albums' ? null : _columns(n),
              onFingers: (two) => setState(() => _pinching = two),
              child: PageView(
                controller: _pages,
                physics: swipes && !_sliding && !_vertical && !_pinching ? const QuickPages() : const NeverScrollableScrollPhysics(),
                onPageChanged: (i) => setState(() {
                  if (filter != 'map') _before = filter;
                  _dragEnd();
                  filter = _order[i];
                  _hideZoom = false;
                  WidgetsBinding.instance.addPostFrameCallback((_) => _nearEnd());
                }),
                children: [for (final tab in _order) KeyedSubtree(key: ValueKey(tab), child: tab == 'map' ? _mapTab() : tab == 'albums' ? _albumsTab() : _tab(context, tab))],
              ),
            ),
          ),
          ),
        ),
      ),
    );
  }

  // One tab's photos. Two are built while a finger drags between them; what the rest of the page asks
  // about (the rows, the scroll) is the one it is on.
  // The phone's and the server's as they lie on the page, to swipe through. What can be done with one of the phone is
  // this page's to know: Delete and Upload under it (the owner, 2026-12-20).
  Future<void> _open(BuildContext tile, List<Node> list, Node node, ValueNotifier<List<Node>> live) =>
      openFile(tile, api, list, node, onChanged: _load, following: live, phone: PhoneActions(
        badge: _badge,
        delete: (photo) => _deleteSelection([photo]),
        upload: _sendByHand,
        lock: (photo) => _lockSelection([photo]),
        served: _servedOf,
        tile: (n) => _displayFeed?.tileId(n) ?? n.id,
      ));

  Widget _tab(BuildContext context, String tab) {
    final list = shownIn(tab);
    final rows = _rowsOf(context, tab, list);
    final scroll = _scrolls[tab]!;
    // A viewer open on this tab follows the list as more of it arrives.
    final live = _live.putIfAbsent(tab, () => ValueNotifier(list));
    if (!identical(live.value, list)) WidgetsBinding.instance.addPostFrameCallback((_) { if (mounted) live.value = list; });
    if (tab == filter) {
      _lastRows = rows;
      if (_pending != null) WidgetsBinding.instance.addPostFrameCallback((_) => _pointAt());
    }
    return KeyedSubtree(
        key: ValueKey('photos-$tab'),
        child: Stack(children: [
          RefreshIndicator(
        onRefresh: () => pulled(context, _load, () => stale),
        child: CustomScrollView(controller: scroll, physics: _pinching ? const NeverScrollableScrollPhysics() : null, slivers: [
          SliverToBoxAdapter(child: _title(tab)),
          // Out of the way going down, back at once going up: one may forget what one is looking at.
          if (source == null) SliverPersistentHeader(floating: true, delegate: _TabsHeader(_tabs(), this)),
          // Only under All: someone looking for a photo in Photos or Videos has no use for them.
          if (tab == 'all' && memories.isNotEmpty && source == null)
            SliverToBoxAdapter(
              child: Padding(
                padding: const EdgeInsets.only(bottom: 6),
                child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
                  // Its button is taller than the words, so there is room above them already (the owner, 2026-12-23).
                  Heading(t('On this day'), top: 7, trailing: IconButton(tooltip: t('Hide'), icon: Icon(LucideIcons.x, size: 18, color: context.kb.muted), onPressed: _hideMemories)),
                  MemoriesRow(api: api, memories: memories, onDay: _showDay),
                ]),
              ),
            ),
          if (failed case final why?)
            SliverFillRemaining(hasScrollBody: false, child: notLoaded(why, source?.emptyIcon ?? LucideIcons.images, _load))
          else if (images == null || (list.isEmpty && _moreComing(tab)))
            SliverPadding(
              padding: const EdgeInsets.all(Gap.screen),
              sliver: SliverGrid.count(crossAxisCount: columns, mainAxisSpacing: 4, crossAxisSpacing: 4, children: [for (var i = 0; i < 15; i++) const Skeleton(height: 100, radius: 12)]),
            )
          else if (list.isEmpty && stale && source?.emptyTitle == null && source?.phoneFolder == null)
            SliverFillRemaining(hasScrollBody: false, child: notHere(LucideIcons.images))
          else if (list.isEmpty)
            SliverFillRemaining(hasScrollBody: false, child: Empty(icon: source?.emptyIcon ?? LucideIcons.images, title: source?.emptyTitle != null ? source!.emptyTitle! : source != null ? t('Nothing in it yet') : t('No photos yet'), body: source != null ? source!.empty : t('Turn on camera backup, and they arrive here.')))
          else
            PhotoGridSliver(
              key: _anchors[tab]!.key,
              rows: rows,
              columns: columns,
              // Hold, then drag to choose every tile passed over.
              tile: (node) => MetaData(
                metaData: _PhotoAt(tab, node.id),
                behavior: HitTestBehavior.opaque,
                child: GestureDetector(
                  onLongPressStart: (_) {
                    if (tab != filter) return;
                    final current = shown;
                    final index = current.indexWhere((n) => n.id == node.id);
                    if (index >= 0) _dragStart(index, current);
                  },
                  onLongPressEnd: (_) => _dragEnd(),
                  onLongPressCancel: _dragEnd,
                  child: Builder(builder: (tile) => Tap(
                    inkOnTop: true,
                    borderRadius: BorderRadius.circular(1.6),
                    onTap: () => selected.isEmpty && !picking ? _open(tile, list, node, live) : _pick(node),
                    child: Stack(fit: StackFit.expand, children: [
                      if (node is PhonePhoto) ...[
                        PhoneThumb(node.asset, node.video, key: ValueKey((node.asset, node.rev))),
                        if (node.video) videoCorner(node, _cell),
                      ] else
                        Preview(api: api, node: node, fill: true, radius: 1.6),
                        if (_badge(node) case final badge?)
                          node is PhonePhoto && (badge == PhotoBadge.notBackedUp || badge == PhotoBadge.uploading) ? GoingUpCorner(node.asset, badge, scale: markScale(_cell)) : badgeCorner(badge, scale: markScale(_cell)),
                      if (pointed == node.id) DecoratedBox(decoration: BoxDecoration(border: Border.all(color: context.kb.accent, width: 3))),
                      if (selected.contains(node.id)) ...[
                        ColoredBox(color: context.kb.accent.withValues(alpha: .35)),
                        Positioned(top: 6 * markScale(_cell), left: 6 * markScale(_cell), child: Icon(LucideIcons.circleCheck, size: 20 * markScale(_cell), color: context.kb.onAccent)),
                      ],
                    ]),
                  )),
                ),
              ),
            ),
          // The rest of a big library is on its way: said where the list ends for now. The same height either way.
          // Turning below the page, where nobody sees it, it would have the whole page drawn without end. Less than 1, not
          // 0: what is left of the screen under the photos is often a hair more than nothing.
          SliverLayoutBuilder(
            builder: (_, room) => SliverToBoxAdapter(
              child: SizedBox(
                height: _footer,
                child: !_moreComing(tab) || list.isEmpty || room.remainingPaintExtent < 1
                    ? null
                    : const Align(alignment: Alignment.topCenter, child: SizedBox.square(key: ValueKey('more-coming'), dimension: 18, child: CircularProgressIndicator(strokeWidth: 2))),
              ),
            ),
          ),
        ]),
          ),
          if (_checkingCopies case (final done, final total) when tab == filter)
            Align(alignment: Alignment.topCenter, child: LinearProgressIndicator(
              value: done / total,
              semanticsLabel: t('Checking KeptBox copies…'),
              semanticsValue: '$done / $total',
            )),
          if (list.isNotEmpty && selected.isEmpty && !_hideZoom)
            Positioned(
              // Beside an album's plus, not above it, in the middle and never under it: long names of a language make
              // it smaller (the owner, 2026-12-23).
              bottom: navRoom(context) + (source?.fab == null ? 10 : 22),
              left: source?.fab == null ? 12 : 84,
              right: source?.fab == null ? 12 : 84,
              child: RestingZoomBar(level: zoom.level, onChoose: _level, fingers: _fingers),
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
                  labelAt: (f) => MaterialLocalizations.of(context).formatMonthYear(list[(f * (list.length - 1)).round()].when.toLocal()),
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
  const _PhotoAt(this.tab, this.id);
  final String tab, id;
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
