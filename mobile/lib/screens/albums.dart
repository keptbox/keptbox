import 'dart:async';

import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../albums_layout.dart';
import '../api.dart';
import '../backup_monitor.dart' show phoneToAlbum;
import '../offline.dart';
import '../phone_media.dart';
import '../put_where.dart';
import '../i18n.dart';
import '../network_wait.dart' show unreachable;
import '../transfers.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'albums_settings.dart';
import 'files.dart' show ThereAgain, notLoaded;
import 'locked.dart' show openLocked;
import 'map.dart' show MapScreen;
import 'people_picker.dart';
import 'sections.dart' show FavoritesScreen;
import 'photo_zoom.dart';
import 'share_sheet.dart' show shareNodes;
import 'photos.dart' show PhotoSource, PhotosScreen;
import 'shell.dart' show App, Measured, Notice, capture, deferred, guard, navRoom, say, wordsFor;

// Albums (K301, ADR 0034): photos and videos gathered by event, not by folder, each held once wherever it
// lies; shared with accounts that may add their own or only look. Nothing here moves, copies or deletes a
// file. Someone else's photo opens through the album ([Node.album]). And the people in one's photos
// (K1711, ADR 0039), as a card among the albums. An album's photos, a person's and those to choose from
// show as Photos does: by day, with the rail, chosen by dragging (K1713).

/// Albums are said changed here: the Albums tab and an album open load again.
final albumsChanged = ValueNotifier(0);
// Albums deleted but still within their Undo: left out of the list meanwhile (K1736).
final albumsGoing = ValueNotifier<Set<String>>({});

Future<void> _shareAlbums(BuildContext context, Api api, List<ServerAlbum> albums, WidgetBuilder members) async {
  Future<void>? loading;
  final nodes = await showPanel<List<Node>>(context, (panel) {
    loading ??= () async {
      final items = <String, Node>{};
      final ok = await guard(context, () async {
        for (final album in albums) {
          if (!panel.mounted || ModalRoute.of(panel)?.isCurrent != true) return;
          for (final n in await api.albumItems(album.id)) {
            if (n.canOwnLink) items[n.id] = n;
          }
        }
      });
      if (panel.mounted && ModalRoute.of(panel)?.isCurrent == true) {
        Navigator.pop(panel, ok ? items.values.toList() : null);
      }
    }();
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 0, 16, 20),
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.start, children: [
        Text(t('Loading album items…')),
        const SizedBox(height: 12),
        const LinearProgressIndicator(),
      ]),
    );
  });
  if (context.mounted && nodes != null) {
    await shareNodes(context, api, nodes, albumMembers: members);
  }
}

/// People are said changed here: a name, a merge, a photo taken out.
final peopleChanged = ValueNotifier(0);

/// The Albums tab of Photos, in three parts that are chosen in a bar at the bottom or a menu in the title, whichever one
/// likes ([AlbumsLayout], ADR 0084), and not by swiping: that goes on to the tabs around, as everywhere in Photos. Mine, after the boxes one wants there; those of this phone; and those
/// shared, by me or with me.
class AlbumsView extends StatefulWidget {
  const AlbumsView({super.key, required this.app, this.choose, this.title, this.tabs, this.part});
  final App app;

  /// What the page around has above the lists. It goes away as one goes down and is back at the first bit of going up, all of
  /// it together. [title] is given what stands in it in place of the page's name, and its buttons.
  final Widget Function(Widget? words, List<Widget> actions)? title;
  final Widget? tabs;

  /// Only this part, on a page of its own: what a box opens.
  final int? part;

  /// To choose from the photos of one of them: what a tap does instead of opening it. Nothing is made, shared or
  /// deleted there.
  final void Function({ServerAlbum? album, PhoneFolder? folder})? choose;
  @override
  State<AlbumsView> createState() => _AlbumsViewState();
}

class _AlbumsViewState extends State<AlbumsView> with WidgetsBindingObserver, SingleTickerProviderStateMixin {
  List<ServerAlbum>? albums;
  List<FacePerson> people = [];
  String? error;
  final chosen = <String>{}; // a hold chooses, then a tap (K1734)
  // While the notice with Undo is up, what floats at the bottom steps aside: it lay over the notice.
  bool _noticeUp = false;

  bool _scrolled(ScrollUpdateNotification n) {
    final d = n.scrollDelta ?? 0, at = n.metrics;
    if (at.axis != Axis.vertical) return false;
    _slide.stop();
    if (d != 0) _down = d > 0;
    _up.value = (_up.value + d).clamp(0.0, _most(at.pixels));
    if (n.dragDetails != null) _aside.value = d > 0 && at.pixels > 0;
    return false;
  }

  // The top lies over the lists, moved up by [_up] as they go: the lists themselves keep their size, so nothing jumps under
  // the finger. Never so far up that a list's own top would be seen empty.
  final _up = ValueNotifier(0.0);
  final _aside = ValueNotifier(false); // the bar at the bottom: gone going down, back only going up (the owner, 2026-12-23)
  bool _down = false; // where the finger last took the list
  late final _slide = AnimationController(vsync: this, duration: const Duration(milliseconds: 160));
  double? _tall; // measured once it is drawn
  double get _top => _tall ?? (widget.title == null ? 0 : 76) + (widget.tabs == null ? 0 : 50);
  bool get _inTitle => widget.part == null && AlbumsLayout.instance.look == AlbumsLook.menu;

  double _most(double pixels) => pixels.clamp(0.0, _top);

  void _topTo(double to) {
    final from = _up.value;
    if ((from - to).abs() < .5) return;
    final run = Tween(begin: from, end: to).animate(CurvedAnimation(parent: _slide, curve: Curves.easeOutCubic));
    void tick() => _up.value = run.value;
    run.addListener(tick);
    _slide.forward(from: 0).whenCompleteOrCancel(() => run.removeListener(tick));
  }

  // At rest all of it is there or none of it, no line left hanging (the owner, 2026-12-23): there after the least bit of going
  // up. Near the top of the list it is where the list has it.
  bool _rested(ScrollEndNotification n) {
    if (n.metrics.axis != Axis.vertical) return false;
    final most = _most(n.metrics.pixels);
    // In a notification: the list is still putting itself to rest.
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      if (n.metrics.pixels <= 0) _aside.value = false;
      if (!_slide.isAnimating) _topTo(_down || _up.value >= most ? most : 0);
    });
    return false;
  }

  // A list that became shorter, or that of another part, may stand higher than the top allows.
  bool _resized(ScrollMetricsNotification n) {
    if (n.metrics.axis == Axis.vertical && _up.value > _most(n.metrics.pixels)) _topTo(_most(n.metrics.pixels));
    return false;
  }

  Timer? _noticeTimer;
  int? _columns;
  bool _pinching = false;
  static const mine = 0, phone = 1, shared = 2;
  int _at = mine;
  bool _known = false; // which part one was in
  final _grids = [ScrollController(), ScrollController(), ScrollController()];
  bool? _access; // to the phone's photos; not known yet
  final _watch = PhotoWatch();
  List<PhoneFolder> _folders = [];
  PhotoStatus? _status;
  Map<String, FolderCounts> _counts = {};
  bool _refreshFolders = false, _phoneAgain = false;
  Future<void>? _phoneWork;

  Future<void> _phone({bool folders = true}) {
    _refreshFolders |= folders;
    _phoneAgain = true;
    return _phoneWork ??= _readPhone();
  }

  Future<void> _readPhone() async {
    try {
      do {
        _phoneAgain = false;
        final refresh = _refreshFolders || _status == null;
        _refreshFolders = false;
        await _readFolders(refresh);
      } while (mounted && _phoneAgain);
    } finally {
      _phoneWork = null;
    }
  }

  Future<void> _readFolders(bool refresh) async {
    try {
      final library = PhoneLibrary.instance;
      final access = await library.access();
      if (!mounted) return;
      if (access != _access) setState(() => _access = access);
      if (!access) {
        if (_status != null) {
          setState(() {
            _folders = [];
            _status = null;
            _counts = {};
          });
        }
        return;
      }
      final list = refresh ? await library.folders() : _folders;
      final status = await PhotoStatus.read();
      if (!mounted) return;
      final counts = list.isEmpty ? <String, FolderCounts>{} : await library.folderCounts(status,
        previous: refresh ? null : _status, counts: refresh ? const {} : _counts);
      if (!mounted) return;
      setState(() {
        _folders = list;
        _status = status;
        _counts = counts;
      });
    } on Exception {
      // Keep the previous album list after a transient read failure.
      _refreshFolders |= refresh;
    }
  }

  Widget _card(PhoneFolder folder) {
    return Tap(
      key: ValueKey('phone-album-${folder.id}'),
      onTap: () async {
        if (widget.choose case final choose?) return choose(folder: folder);
        await Navigator.push(context, MaterialPageRoute(builder: (_) => PhotosScreen(app: widget.app,
          source: PhotoSource(title: folder.name, phoneFolder: folder, zoomKey: 'album-columns', load: (_) async => []))));
        if (mounted) _phone();
      },
      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
        AspectRatio(aspectRatio: 1, child: Stack(fit: StackFit.expand, children: [
          AlbumCover(pictures: [
            for (final (:asset, :video) in folder.covers)
              PhoneThumb(asset, video, key: ValueKey(asset)),
          ]),
          if (_status?.folderBadge(folder, _counts[folder.id]) case final badge?) badgeCorner(badge),
        ])),
        const SizedBox(height: 8),
        Text(folder.name, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.titleSmall),
        Text(t('{n} items', {'n': formatCount(folder.count)}), maxLines: 1, overflow: TextOverflow.ellipsis,
          style: context.type.bodySmall?.copyWith(color: context.kb.muted)),
      ]),
    );
  }


  void _zoom(int before, int next, double width, double labels) {
    final grid = _grids[_at], p = grid.only;
    if (p != null) {
      final top = _top + 8;
      double stride(int n) => (width - 2 * Gap.screen - (n - 1) * 12) / n + labels + 16;
      // The album in the middle stays there.
      final middle = p.pixels + p.viewportDimension / 2, index = ((middle - top) / stride(before)).floor() * before + before ~/ 2;
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (!mounted || grid.only != p) return;
        final center = top + (index ~/ next + .5) * stride(next) - 8;
        grid.jumpTo((center - p.viewportDimension / 2).clamp(0.0, p.maxScrollExtent));
      });
    }
    setState(() => _columns = next);
    saveColumns('albums-columns', next);
  }

  // Where one was is still there after a look at another tab.
  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (_known) return;
    _known = true;
    _at = widget.part ?? PageStorage.maybeOf(context)?.readState(context, identifier: 'albums-part') as int? ?? mine;
  }

  void _go(int to) {
    PageStorage.maybeOf(context)?.writeState(context, to, identifier: 'albums-part');
    _aside.value = false;
    setState(() => _at = to);
  }

  Future<void> _allow() async {
    if (await PhoneLibrary.instance.access(ask: true) && mounted) await _phone();
  }

  @override
  void initState() {
    super.initState();
    SharedPreferences.getInstance().then((prefs) {
      final saved = prefs.getInt('albums-columns');
      if (mounted && saved != null && _columns == null) setState(() => _columns = saved.clamp(2, 4));
    });
    WidgetsBinding.instance.addObserver(this);
    _watch.start(() => _phone(folders: false));
    albumsChanged.addListener(_load);
    peopleChanged.addListener(_load);
    albumsGoing.addListener(_going);
    Transfers.instance.arrived.addListener(_again);
    AlbumsLayout.instance.addListener(_arranged);
    _showLast();
    _load();
  }

  static const _albumsAnswer = 'albums', _peopleAnswer = 'people';

  // What was here last time, at once, while the server is asked (K1751: a turning ring for every visit).
  Future<void> _showLast() async {
    final a = await Offline.instance.answer(_albumsAnswer), p = await Offline.instance.answer(_peopleAnswer);
    if (!mounted || albums != null || a == null) return;
    try {
      setState(() {
        albums = Api.albumsFrom(a);
        people = p == null ? [] : Api.peopleFrom(p).$2;
      });
    } on Object {
      // Something unreadable kept: the server's answer comes all the same.
    }
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed) unawaited(_phone());
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    _watch.dispose();
    _slide.dispose();
    _up.dispose();
    _aside.dispose();
    for (final g in _grids) {
      g.dispose();
    }
    albumsChanged.removeListener(_load);
    peopleChanged.removeListener(_load);
    albumsGoing.removeListener(_going);
    Transfers.instance.arrived.removeListener(_again);
    AlbumsLayout.instance.removeListener(_arranged);
    _noticeTimer?.cancel();
    super.dispose();
  }

  void _arranged() {
    _aside.value = false; // the bar just chosen is seen
    _going();
  }

  // The server is there again, and this page had nothing to show without it.
  void _again() {
    if (error != null) _load();
  }

  void _going() {
    if (mounted) setState(() {});
  }

  void _flip(ServerAlbum a) {
    setState(() => chosen.contains(a.id) ? chosen.remove(a.id) : chosen.add(a.id));
  }

  Future<void> _shareChosen(List<ServerAlbum> picked) async {
    final api = widget.app.api, mine = [for (final a in picked) if (a.mine) a];
    if (mine.length == 1) {
      final album = mine.single;
      List<AlbumMember> members;
      try {
        (_, members) = await api.album(album.id);
      } on ApiError catch (e) {
        if (mounted) say(context, e.message, kind: Notice.error);
        return;
      }
      if (!mounted) return;
      await _shareAlbums(context, api, mine, (c) => _MembersPanel(api: api, album: album, members: members, onChanged: () async => albumsChanged.value++));
    } else {
      await _shareAlbums(context, api, mine, (c) => _ShareAlbumsPanel(api: api, albums: mine, othersSkipped: picked.length - mine.length));
    }
    if (mounted) setState(chosen.clear);
  }

  // Mine are deleted, others' left; every photo stays. Undo within the notice's while (K1734, K1736).
  Future<void> _deleteChosen() async {
    final list = [for (final a in albums ?? const <ServerAlbum>[]) if (chosen.contains(a.id)) a];
    if (list.isEmpty) return;
    final ids = {for (final a in list) a.id};
    final api = widget.app.api;
    final me = widget.app.me.username;
    setState(() {
      chosen.clear();
      _noticeUp = true;
    });
    _noticeTimer?.cancel();
    _noticeTimer = Timer(const Duration(seconds: 7), () {
      if (mounted) setState(() => _noticeUp = false);
    });
    albumsGoing.value = {...albumsGoing.value, ...ids};
    deferred(
      context,
      list.length == 1 ? (list.single.mine ? t('Deleted “{name}”', {'name': list.single.name}) : t('Left “{name}”', {'name': list.single.name})) : t('{n} albums deleted', {'n': list.length}),
      () async {
        Object? failed;
        for (final a in list) {
          try {
            if (a.mine) {
              await api.deleteAlbum(a.id);
            } else {
              final (_, members) = await api.album(a.id);
              await api.leaveAlbum(a.id, members.firstWhere((m) => m.username == me).id);
            }
          } on Object catch (e) {
            failed = e;
            albumsGoing.value = {...albumsGoing.value}..remove(a.id); // still there: shown again
          }
        }
        albumsChanged.value++;
        if (failed != null) throw failed;
      },
      restore: () => albumsGoing.value = {...albumsGoing.value}..removeAll(ids),
    );
  }

  // The albums and the people asked for together, not one after the other (K1751), and kept for next time.
  Future<void> _load() async {
    final phone = _phone();
    final api = widget.app.api;
    try {
      final peopleSoon = api.peopleAnswer().then<Map<String, dynamic>?>((p) => p, onError: (_) => null); // an older server, or no faces: no card
      final albumsGot = await api.albumsAnswer();
      final peopleGot = await peopleSoon;
      if (mounted) {
        setState(() {
          albums = Api.albumsFrom(albumsGot);
          people = peopleGot == null ? [] : Api.peopleFrom(peopleGot).$2;
          error = null;
        });
      }
      await Offline.instance.saveAnswer(_albumsAnswer, albumsGot);
      if (peopleGot != null) await Offline.instance.saveAnswer(_peopleAnswer, peopleGot);
    } on ApiError catch (e) {
      if (mounted && albums == null) setState(() => error = e.message);
    }
    await phone;
  }

  Future<void> _new() async {
    final album = await newAlbum(context, widget.app);
    if (album != null && mounted) await Navigator.push(context, MaterialPageRoute(builder: (_) => AlbumScreen(app: widget.app, album: album)));
  }

  @override
  Widget build(BuildContext context) {
    final width = MediaQuery.sizeOf(context).width;
    final columns = _columns ?? (width > 700 ? 4 : 2);
    final labels = 12 + MediaQuery.textScalerOf(context).scale(44);
    final extent = (width - 2 * Gap.screen - (columns - 1) * 12) / columns + labels;
    final all = albums;
    final list = [for (final a in all ?? const <ServerAlbum>[]) if (!albumsGoing.value.contains(a.id) && (_at == shared ? _isShared(a) : a.mine)) a];
    final choosing = chosen.isNotEmpty;
    final delegate = SliverGridDelegateWithFixedCrossAxisCount(crossAxisCount: columns, mainAxisSpacing: 16, crossAxisSpacing: 12, mainAxisExtent: extent);
    final still = _pinching ? const NeverScrollableScrollPhysics() : const AlwaysScrollableScrollPhysics();
    final picked = [for (final a in list) if (chosen.contains(a.id)) a];

    // What the page shows is chosen at its end, as Home's is.
    final arrange = Center(
      child: TextButton.icon(
        key: const ValueKey('albums-customize'),
        onPressed: () => Navigator.push(context, MaterialPageRoute<void>(builder: (_) => const AlbumsSettingsScreen())),
        icon: const Icon(LucideIcons.layoutDashboard, size: 18),
        label: Text(t('Choose what Albums shows')),
      ),
    );
    Widget grid(int part, String key, int count, Widget Function(int) card) => CustomScrollView(
          key: ValueKey(key),
          controller: _grids[part],
          physics: still,
          slivers: [
            SliverPadding(padding: EdgeInsets.fromLTRB(Gap.screen, _top + 8, Gap.screen, 0), sliver: SliverGrid.builder(gridDelegate: delegate, itemCount: count, itemBuilder: (_, i) => card(i))),
            if (part == mine && widget.choose == null) SliverPadding(padding: const EdgeInsets.fromLTRB(Gap.screen, 18, Gap.screen, 0), sliver: SliverToBoxAdapter(child: arrange)),
            SliverToBoxAdapter(child: SizedBox(height: navRoom(context) + 96)),
          ],
        );
    Widget empty(IconData icon, String title, String body, {Widget? action}) => ListView(physics: still, padding: EdgeInsets.only(top: _top), children: [SizedBox(height: 360, child: Empty(icon: icon, title: title, body: body, action: action)), if (icon == LucideIcons.images && widget.choose == null) arrange]);

    // The first time ever: the cards' places, not a ring (K1751); after that, last time's albums at once.
    Widget waits(String key) => error != null
        ? Padding(padding: EdgeInsets.only(top: _top), child: Empty(icon: LucideIcons.images, title: error!))
        : GridView.count(
            key: ValueKey(key),
            padding: EdgeInsets.fromLTRB(Gap.screen, _top + 8, Gap.screen, 0),
            crossAxisCount: columns,
            mainAxisSpacing: 16,
            crossAxisSpacing: 12,
            mainAxisExtent: extent,
            children: List.generate(4, (_) => const Skeleton(height: 180, radius: 14)),
          );

    Widget served(int part) {
      if (all == null) return waits(part == mine ? 'albums-loading' : 'albums-loading-shared');
      final here = [for (final a in all) if (!albumsGoing.value.contains(a.id) && (part == shared ? _isShared(a) : a.mine)) a];
      final cards = <Widget>[
        if (part == mine && widget.choose == null)
          for (final box in _boxes(all)) IgnorePointer(ignoring: choosing, child: Opacity(opacity: choosing ? .4 : 1, child: box)),
        for (final a in here) AlbumCard(app: widget.app, album: a, selected: chosen.contains(a.id), onLongPress: widget.choose == null ? () => _flip(a) : null, onTap: widget.choose == null ? (choosing ? () => _flip(a) : null) : () => widget.choose!(album: a)),
      ];
      if (cards.isNotEmpty) return grid(part, part == mine ? 'albums-grid' : 'albums-grid-shared', cards.length, (i) => cards[i]);
      return part == mine
          ? empty(LucideIcons.images, t('No albums yet'), t('Photos gathered by event, wherever they lie. Make one with the plus.'))
          : empty(LucideIcons.users, t('Nothing shared yet'), t('Albums you share with someone, and those others share with you, are here.'));
    }

    Widget ofPhone() {
      if (_folders.isNotEmpty) return grid(phone, 'albums-grid-phone', _folders.length, (i) => _card(_folders[i]));
      if (_access == null) return waits('albums-loading-phone');
      return _access!
          ? empty(LucideIcons.smartphone, t('No albums on this phone'), t('The folders of this phone that have photos or videos are here.'))
          : empty(LucideIcons.smartphone, t('Albums of this phone'), t('KeptBox may not see this phone\'s photos yet.'), action: FilledButton(onPressed: _allow, child: Text(t('Show photos on this phone'))));
    }

    // New album is a plus above the bottom bar or in the title, not a card taking an album's room (K1720).
    final makes = !choosing && !_noticeUp && widget.choose == null && widget.part == null && _at != phone && all != null;
    return PopScope(
      canPop: !choosing,
      onPopInvokedWithResult: (popped, _) {
        if (!popped) setState(chosen.clear);
      },
      child: NotificationListener<ScrollUpdateNotification>(
        onNotification: _scrolled,
        child: NotificationListener<ScrollEndNotification>(onNotification: _rested, child: NotificationListener<ScrollMetricsNotification>(onNotification: _resized, child: Stack(children: [
            Positioned.fill(
              child: PinchColumns(
                columns: columns,
                most: 4,
                onChange: (next) => _zoom(columns, next, width, labels),
                onFingers: (two) => setState(() => _pinching = two),
                child: KeyedSubtree(
                  key: PageStorageKey('albums-part-$_at'),
                  child: RefreshIndicator(onRefresh: _load, edgeOffset: _top, child: _at == phone ? ofPhone() : served(_at)),
                ),
              ),
            ),
          Positioned(
            left: 0,
            right: 0,
            top: 0,
            child: ValueListenableBuilder(
              valueListenable: _up,
              builder: (_, up, top) => Transform.translate(offset: Offset(0, -up), child: top),
              child: ColoredBox(
                color: Theme.of(context).scaffoldBackgroundColor,
                child: Measured(
                  onHeight: (h) {
                    if (mounted && h != _tall) setState(() => _tall = h);
                  },
                  child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
                    if (widget.title case final title?)
                      title(_inTitle ? _menu(all, context.type.headlineMedium) : null, [if (_inTitle && makes) _plus()])
                    else if (_inTitle)
                      Padding(
                        padding: const EdgeInsets.fromLTRB(Gap.screen, 4, 8, 4),
                        child: Row(children: [Expanded(child: _menu(all, context.type.titleLarge)), if (makes) _plus() else const SizedBox(height: 48)]),
                      ),
                    ?widget.tabs,
                  ]),
                ),
              ),
            ),
          ),
          // Several chosen: how many, and what is done with them (K1734), in the place of the bar.
          if (choosing)
            Positioned(left: 12, right: 12, bottom: navRoom(context) + 10, child: _selection(list, picked))
          else if (!_inTitle && !_noticeUp && widget.part == null) ...[
            // In the middle, the plus beside it, as day, month and year stand in an album.
            Positioned(
              left: widget.choose == null ? 80 : 12,
              right: widget.choose == null ? 80 : 12,
              bottom: navRoom(context) + 16,
              height: 56, // the plus's: their middles are on one line
              child: ValueListenableBuilder(
                valueListenable: _aside,
                builder: (_, aside, bar) => IgnorePointer(
                  ignoring: aside,
                  child: AnimatedSlide(offset: Offset(0, aside ? .4 : 0), duration: const Duration(milliseconds: 160), child: AnimatedOpacity(opacity: aside ? 0 : 1, duration: const Duration(milliseconds: 160), child: bar)),
                ),
                child: Center(child: PillBar(key: const ValueKey('albums-parts'), least: 52, values: [t('Mine'), t('Phone'), t('Shared albums')], at: _at, onChoose: _go)),
              ),
            ),
            if (makes)
              Positioned(
                right: Gap.screen,
                bottom: navRoom(context) + 16,
                child: FloatingActionButton(key: const ValueKey('new-album'), heroTag: 'new-album', tooltip: t('New album'), onPressed: _new, child: const Icon(LucideIcons.plus)),
              ),
          ],
        ]))),
      ),
    );
  }

  static bool _isShared(ServerAlbum a) => !a.mine || a.members > 0;

  Widget _plus() => IconButton(key: const ValueKey('new-album'), tooltip: t('New album'), icon: const Icon(LucideIcons.plus), onPressed: _new);

  // The part one is in, as the page's title, and the others behind it.
  Widget _menu(List<ServerAlbum>? all, TextStyle? style) {
    final here = [for (final a in all ?? const <ServerAlbum>[]) if (!albumsGoing.value.contains(a.id)) a];
    PopupMenuItem<VoidCallback> line(String key, IconData icon, String label, int? count, VoidCallback go, {bool on = false}) {
      final color = on ? context.kb.ink : context.kb.text;
      return PopupMenuItem(
        key: ValueKey(key),
        value: go,
        child: Row(children: [
          Icon(icon, size: 20, color: color),
          const SizedBox(width: 14),
          Expanded(child: Text(label, style: context.type.bodyLarge?.copyWith(color: color))),
          if (count != null) Padding(padding: const EdgeInsetsDirectional.only(start: 20), child: Text(formatCount(count), style: context.type.bodyMedium?.copyWith(color: context.kb.muted))),
        ]),
      );
    }

    final names = [t('My albums'), t('On this phone'), t('Shared albums')];
    return Align(
      alignment: AlignmentDirectional.centerStart,
      child: PopupMenuButton<VoidCallback>(
        key: const ValueKey('albums-menu'),
        popUpAnimationStyle: quickMenu,
        position: PopupMenuPosition.under,
        tooltip: t('Albums'),
        onSelected: (go) => go(),
        itemBuilder: (_) => [
          line('albums-menu-mine', LucideIcons.images, names[mine], all == null ? null : here.where((a) => a.mine).length, () => _go(mine), on: _at == mine),
          line('albums-menu-phone', LucideIcons.smartphone, names[phone], _status == null ? null : _folders.length, () => _go(phone), on: _at == phone),
          line('albums-menu-shared', LucideIcons.users, names[shared], all == null ? null : here.where(_isShared).length, () => _go(shared), on: _at == shared),
          if (people.isNotEmpty && widget.choose == null) line('albums-menu-people', LucideIcons.user, t('People'), people.length, () => unawaited(Navigator.push(context, MaterialPageRoute<void>(builder: (_) => PeopleScreen(app: widget.app))))),
        ],
        child: Padding(
          padding: const EdgeInsets.symmetric(vertical: 4),
          child: Row(mainAxisSize: MainAxisSize.min, children: [
            Flexible(child: Text(names[_at], maxLines: 1, overflow: TextOverflow.ellipsis, style: style)),
            const SizedBox(width: 6),
            Icon(LucideIcons.chevronDown, size: 22, color: context.kb.ink),
          ]),
        ),
      ),
    );
  }

  // What one wants before one's albums, in one's own order; People only where the server has found some.
  List<Widget> _boxes(List<ServerAlbum> all) {
    void open(Widget page) => unawaited(Navigator.push(context, MaterialPageRoute<void>(builder: (_) => page)));
    Widget box(String id, {List<Widget> pictures = const [], String below = '', required VoidCallback go}) {
      final (icon, name) = AlbumsSettingsScreen.box(id);
      return Tap(
        key: ValueKey('box-$id'),
        inkOnTop: true,
        borderRadius: BorderRadius.circular(14),
        onTap: go,
        label: name,
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          AspectRatio(
            aspectRatio: 1,
            child: pictures.isEmpty
                ? DecoratedBox(decoration: BoxDecoration(color: context.kb.raised, borderRadius: BorderRadius.circular(14)), child: Icon(icon, size: 38, color: context.kb.ink))
                : AlbumCover(pictures: pictures),
          ),
          const SizedBox(height: 8),
          Text(name, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.titleSmall),
          Text(below, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodySmall?.copyWith(color: context.kb.muted)),
        ]),
      );
    }

    // A page of its own, as People has, and Back leads here again (the owner, 2026-12-23).
    void only(String id, int part) => open(Scaffold(appBar: AppBar(title: Text(AlbumsSettingsScreen.box(id).$2)), body: AlbumsView(app: widget.app, part: part)));
    final ours = [for (final a in all) if (_isShared(a) && !albumsGoing.value.contains(a.id)) a];
    return [
      for (final id in AlbumsLayout.instance.shown)
        ...switch (id) {
          'people' => [if (people.isNotEmpty) PeopleCard(app: widget.app, people: people)],
          'shared' => [
              box(id, below: t('{n} albums', {'n': formatCount(ours.length)}), go: () => only(id, shared), pictures: [
                for (final a in ours.where((a) => a.coverItems.isNotEmpty).take(4)) AlbumCover.picture(widget.app.api, a, a.coverItems.first),
              ]),
            ],
          'phone' => [
              box(id, below: _status == null ? '' : t('{n} albums', {'n': formatCount(_folders.length)}), go: () => only(id, phone), pictures: [
                for (final f in _folders.where((f) => f.covers.isNotEmpty).take(4)) PhoneThumb(f.covers.first.asset, f.covers.first.video, key: ValueKey(f.covers.first.asset)),
              ]),
            ],
          'favorites' => [box(id, go: () => open(FavoritesScreen(app: widget.app)))],
          'map' => [box(id, go: () => open(Scaffold(appBar: AppBar(title: Text(t('Map'))), body: MapScreen(api: widget.app.api, embedded: true))))],
          'locked' => [box(id, go: () => unawaited(openLocked(context, widget.app)))],
          _ => const <Widget>[],
        },
    ];
  }

  Widget _selection(List<ServerAlbum> list, List<ServerAlbum> picked) => Material(
        key: const ValueKey('albums-selection'),
        color: Color.alphaBlend(context.kb.accentSoft, context.kb.raised),
        elevation: 5,
        borderRadius: BorderRadius.circular(16),
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 2),
          child: Row(children: [
            IconButton(tooltip: t('Clear selection'), icon: const Icon(LucideIcons.x), onPressed: () => setState(chosen.clear)),
            Expanded(child: Text(t('{n} selected', {'n': chosen.length}), style: context.type.titleMedium)),
            if (chosen.length < list.length) IconButton(tooltip: t('Select all'), icon: const Icon(LucideIcons.checkCheck), onPressed: () => setState(() => chosen.addAll(list.map((a) => a.id)))),
            if (picked.length == 1 && picked.single.mine)
              IconButton(
                key: const ValueKey('albums-rename'),
                tooltip: t('Rename album'),
                icon: const Icon(LucideIcons.pencil),
                onPressed: () async {
                  await renameAlbum(context, widget.app.api, picked.single);
                  if (mounted) setState(chosen.clear);
                },
              ),
            // Shared with someone, from the bar (K7201): one album, its members; several, a person each of mine
            // gets. Others' albums are not mine to share.
            if (picked.any((a) => a.mine))
              IconButton(
                key: const ValueKey('albums-share'),
                tooltip: t('Share'),
                icon: const Icon(LucideIcons.userPlus),
                onPressed: () => _shareChosen(picked),
              ),
            IconButton(
              key: const ValueKey('albums-delete'),
              tooltip: picked.every((a) => !a.mine) ? t('Leave album') : t('Delete'),
              icon: Icon(picked.every((a) => !a.mine) ? LucideIcons.logOut : LucideIcons.trash2, color: context.kb.danger),
              onPressed: _deleteChosen,
            ),
          ]),
        ),
      );
}

/// A face cut out of a photo, as a circle.
class FaceCircle extends StatelessWidget {
  const FaceCircle({super.key, required this.api, required this.face, this.size = 56});
  final Api api;
  final String face;
  final double size;
  @override
  Widget build(BuildContext context) => ClipOval(
        child: SizedBox.square(
          dimension: size,
          child: face.isEmpty
              ? ColoredBox(color: context.kb.line, child: Icon(LucideIcons.user, color: context.kb.faint))
              : UntilThere((failed) => Image(image: facePicture(api, face), fit: BoxFit.cover, gaplessPlayback: true, errorBuilder: (_, _, _) {
                    failed();
                    return ColoredBox(color: context.kb.line);
                  })),
        ),
      );
}

/// People, as an album's card: four of them in circles, two by two (K1711, as the owner drew it).
class PeopleCard extends StatelessWidget {
  const PeopleCard({super.key, required this.app, required this.people});
  final App app;
  final List<FacePerson> people;
  @override
  Widget build(BuildContext context) => Tap(
        key: const ValueKey('people-card'),
        inkOnTop: true,
        borderRadius: BorderRadius.circular(14),
        onTap: () => Navigator.push(context, MaterialPageRoute(builder: (_) => PeopleScreen(app: app))),
        label: t('People'),
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          AspectRatio(
            aspectRatio: 1,
            child: DecoratedBox(
              decoration: BoxDecoration(color: context.kb.raised, borderRadius: BorderRadius.circular(14)),
              child: Padding(
                padding: const EdgeInsets.all(10),
                child: LayoutBuilder(builder: (c, box) {
                  final side = (box.maxWidth - 8) / 2;
                  return Wrap(spacing: 8, runSpacing: 8, children: [for (final p in people.take(4)) FaceCircle(api: app.api, face: p.cover, size: side)]);
                }),
              ),
            ),
          ),
          const SizedBox(height: 8),
          Text(t('People'), maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.titleSmall),
          Text(t('{n} people', {'n': formatCount(people.length)}), maxLines: 1, style: context.type.bodySmall?.copyWith(color: context.kb.muted)),
        ]),
      );
}

/// One album: its cover, its name, how many, and with whom.
class AlbumCard extends StatelessWidget {
  const AlbumCard({super.key, required this.app, required this.album, this.selected = false, this.onTap, this.onLongPress});
  final App app;
  final ServerAlbum album;
  final bool selected; // chosen with a hold (K1734)
  final VoidCallback? onTap, onLongPress; // onTap: instead of opening it, while choosing
  @override
  Widget build(BuildContext context) {
    final kb = context.kb;
    final who = album.mine ? (album.members > 0 ? t('Shared with {n}', {'n': album.members}) : null) : t('From {name}', {'name': album.owner.name});
    return Tap(
      key: ValueKey('album-${album.id}'),
      inkOnTop: true,
      borderRadius: BorderRadius.circular(14),
      onTap: onTap ?? () => Navigator.push(context, MaterialPageRoute(builder: (_) => AlbumScreen(app: app, album: album))),
      onLongPress: onLongPress,
      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
        AspectRatio(
          aspectRatio: 1,
          child: Stack(fit: StackFit.expand, children: [
            AnimatedPadding(
              duration: const Duration(milliseconds: 120),
              padding: EdgeInsets.all(selected ? 8 : 0),
              child: AlbumCover.server(api: app.api, album: album),
            ),
            if (selected) ...[
              DecoratedBox(decoration: BoxDecoration(borderRadius: BorderRadius.circular(14), border: Border.all(color: kb.accent, width: 3))),
              Positioned(top: 8, left: 8, child: Icon(LucideIcons.circleCheck, size: 22, color: kb.ink)),
            ],
          ]),
        ),
        const SizedBox(height: 8),
        Text(album.name, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.titleSmall),
        Text([t('{n} items', {'n': formatCount(album.count)}), ?who].join(' · '), maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodySmall?.copyWith(color: kb.muted)),
      ]),
    );
  }
}

class AlbumCover extends StatelessWidget {
  const AlbumCover({super.key, required this.pictures, this.radius = 14, this.emptySize = 30});

  factory AlbumCover.server({required Api api, required ServerAlbum album, double radius = 14, double emptySize = 30, int size = 512}) =>
      AlbumCover(radius: radius, emptySize: emptySize, pictures: [
        for (final id in album.coverItems.take(4)) picture(api, album, id, size: size),
      ]);

  static Widget picture(Api api, ServerAlbum album, String id, {int size = 512}) => UntilThere((failed) => Image(
        image: NetworkImage(album.coverUrl(api, id, size: size), headers: api.auth),
        fit: BoxFit.cover,
        errorBuilder: (c, _, _) {
          failed();
          return ColoredBox(color: c.kb.raised);
        },
      ));

  final List<Widget> pictures;
  final double radius, emptySize;
  static const gap = SizedBox.square(dimension: 2);

  @override
  Widget build(BuildContext context) {
    final kb = context.kb;
    Widget pair(int first) => Row(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
      Expanded(child: pictures[first]),
      gap,
      Expanded(child: pictures[first + 1]),
    ]);

    return ClipRRect(
      borderRadius: BorderRadius.circular(radius),
      child: ColoredBox(
        color: kb.raised,
        child: switch (pictures.length) {
          0 => Center(child: Icon(LucideIcons.images, size: emptySize, color: kb.faint)),
          1 => pictures.first,
          2 => pair(0),
          _ => Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
            Expanded(child: pictures.length == 3 ? pictures.first : pair(0)),
            gap,
            Expanded(child: pair(pictures.length == 3 ? 1 : 2)),
          ]),
        },
      ),
    );
  }
}

/// Asks for another name for an album of one's own, of photos or of songs.
Future<void> renameAlbum(BuildContext context, Api api, ServerAlbum album) async {
  final name = await askText(context, title: t('Rename album'), label: t('Name'), confirm: t('Rename'), value: album.name);
  if (name == null || name.trim().isEmpty || name.trim() == album.name || !context.mounted) return;
  if (await guard(context, () => api.renameAlbum(album.id, name.trim()))) albumsChanged.value++;
}

/// Asks for a name and makes the album, with [items] in it if given.
Future<ServerAlbum?> newAlbum(BuildContext context, App app, {List<String> items = const [], bool music = false}) async {
  final name = await askText(context, title: t('New album'), label: t('Name'), confirm: t('Create'));
  if (name == null || name.trim().isEmpty || !context.mounted) return null;
  ServerAlbum? made;
  await guard(context, () async => made = await app.api.createAlbum(name.trim(), items: items, music: music));
  if (made != null) albumsChanged.value++;
  return made;
}

/// Puts photos chosen elsewhere (Photos) into an album: one of those I may add to, or a new one. Songs go into the albums
/// of songs.
Future<void> addToAlbum(BuildContext context, App app, List<Node> nodes) async {
  final music = nodes.every((n) => kindOf(n) == Kind.audio);
  final ids = [for (final n in nodes) if (n.album == null) n.id];
  List<ServerAlbum> albums = [];
  if (!await guard(context, () async => albums = [for (final a in music ? Api.musicAlbumsFrom(await app.api.musicAlbumsAnswer()) : await app.api.albums()) if (a.canAdd) a]) || !context.mounted) return;
  final chosen = await showPanel<String>(
    context,
    (c) => SingleChildScrollView(
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        Padding(padding: const EdgeInsets.fromLTRB(22, 2, 22, 8), child: Text(t('Add to album'), style: c.type.titleMedium)),
        SheetItem(icon: LucideIcons.plus, label: t('New album'), onTap: () => Navigator.pop(c, '')),
        for (final a in albums) SheetItem(icon: !a.mine ? LucideIcons.users : music ? LucideIcons.disc3 : LucideIcons.images, label: a.name, onTap: () => Navigator.pop(c, a.id)),
      ]),
    ),
  );
  if (chosen == null || !context.mounted) return;
  if (chosen.isEmpty) {
    final made = await newAlbum(context, app, items: ids, music: music);
    if (made != null && context.mounted) say(context, t('Added to {album}', {'album': made.name}), kind: Notice.success);
    return;
  }
  final album = albums.firstWhere((a) => a.id == chosen);
  await guard(context, () async {
    final (added, skipped) = await app.api.addToAlbum(chosen, ids);
    albumsChanged.value++;
    if (!context.mounted) return;
    // What could not go in is counted, never said one by one (ADR 0034): someone else's, not a photo.
    say(context, skipped == 0 ? t('Added to {album}', {'album': album.name}) : t('{n} added, {m} could not go in', {'n': added, 'm': skipped}), kind: Notice.success);
  });
}

/// One's own photos and videos, as Photos shows them, to choose some of: by day, with the rail, a hold and a
/// drag choosing many (K1713). Answers their ids.
Future<List<String>?> pickPhotos(BuildContext context, App app, String title, {bool locks = false}) => Navigator.push<List<String>>(
      context,
      MaterialPageRoute(
        builder: (_) => PhotosScreen(
          app: app,
          source: PhotoSource(
            zoomKey: 'picker-columns',
            title: title,
            pick: t('Add'),
            locks: locks,
            load: (onPart) async {
              var images = (items: <Node>[], more: true), videos = (items: <Node>[], more: true);
              void show() {
                final some = newestFirst([images, videos]);
                if (some.isNotEmpty) onPart?.call(some);
              }

              await Future.wait([
                app.api.browseTaken('images', onPage: (some) {
                  images = (items: some, more: true);
                  show();
                }).then((all) {
                  images = (items: all, more: false);
                  if (videos.more) show();
                }),
                app.api.browseTaken('videos', onPage: (some) {
                  videos = (items: some, more: true);
                  show();
                }).then((all) {
                  videos = (items: all, more: false);
                  if (images.more) show();
                }),
              ]);
              return newestFirst([images, videos]);
            },
          ),
        ),
      ),
    );

/// Sharing an album of songs: the same as one of photos.
Future<void> shareAlbum(BuildContext context, Api api, ServerAlbum album, List<AlbumMember> members) =>
    _shareAlbums(context, api, [album], (c) => _MembersPanel(api: api, album: album, members: members, onChanged: () async => albumsChanged.value++));

/// Everyone in it and what each may do.
Future<void> showAlbumPeople(BuildContext context, Api api, ServerAlbum album, List<AlbumMember> members) =>
    showPanel<void>(context, (c) => _MembersPanel(api: api, album: album, members: members, onChanged: () async => albumsChanged.value++, sharing: false));

/// An album: its photos as Photos shows them, and what may be done there by whoever looks.
class AlbumScreen extends StatefulWidget {
  const AlbumScreen({super.key, required this.app, required this.album});
  final App app;
  final ServerAlbum album;
  @override
  State<AlbumScreen> createState() => _AlbumScreenState();
}

class _AlbumScreenState extends State<AlbumScreen> {
  late ServerAlbum album = widget.album;
  List<AlbumMember> members = [];
  Api get api => widget.app.api;

  @override
  void initState() {
    super.initState();
    albumsChanged.addListener(_info);
    _info();
  }

  @override
  void dispose() {
    albumsChanged.removeListener(_info);
    super.dispose();
  }

  Future<void> _info() async {
    try {
      final (a, m) = await api.album(album.id);
      if (mounted) {
        setState(() {
          album = a;
          members = m;
        });
      }
    } on ApiError catch (e) {
      if (!mounted) return;
      if (e.status == 404) {
        Navigator.pop(context); // gone, or no longer shared with me
      } else if (!unreachable(e)) {
        say(context, e.message, kind: Notice.error);
      }
    }
  }

  // Mine to take out: what I put in, or anything in my own album.
  bool _mayRemove(Node n) => album.mine || n.album == null;

  // Out of the album at once, no question; Undo within the notice's while (K1736). The photos stay.
  final _leaving = <String>{};
  Future<void> _remove(List<Node> chosen, Future<void> Function() done) async {
    final out = [for (final n in chosen) if (_mayRemove(n)) n];
    if (out.isEmpty) return;
    final ids = {for (final n in out) n.id};
    final id = album.id;
    _leaving.addAll(ids);
    await done();
    if (!mounted) return;
    deferred(
      context,
      out.length == 1 ? t('Removed from the album') : t('Removed {n} from the album', {'n': out.length}),
      () async {
        try {
          await api.removeManyFromAlbum(id, out); // in one request (K1774)
        } finally {
          _leaving.removeAll(ids);
          albumsChanged.value++;
        }
      },
      restore: () {
        _leaving.removeAll(ids);
        if (mounted) done();
      },
    );
  }

  Future<void> _cover(Node n, Future<void> Function() done) async {
    if (await guard(context, () => api.setAlbumCover(album.id, n.id))) {
      albumsChanged.value++;
      await done();
    }
  }

  Future<void> _rename() => renameAlbum(context, api, album);

  // Deleted at once, no question; Undo within the notice's while (K1736). Every photo stays.
  Future<void> _delete() async {
    final id = album.id;
    albumsGoing.value = {...albumsGoing.value, id};
    Navigator.pop(context);
    deferred(context, t('Deleted “{name}”', {'name': album.name}), () async {
      try {
        await api.deleteAlbum(id);
      } on Object {
        albumsGoing.value = {...albumsGoing.value}..remove(id);
        rethrow;
      }
      albumsChanged.value++;
    }, restore: () => albumsGoing.value = {...albumsGoing.value}..remove(id));
  }

  Future<void> _leave() async {
    final sure = await askSure(context, title: t('Leave “{name}”?', {'name': album.name}), body: t('The photos you put in leave it with you.'), confirm: t('Leave'));
    if (!sure || !mounted) return;
    if (await guard(context, () => api.leaveAlbum(album.id, _myId()))) {
      albumsChanged.value++;
      if (mounted) Navigator.pop(context);
    }
  }

  // Who I am in it: the server knows me by id, the members list says which one is mine by name.
  String _myId() => members.firstWhere((m) => m.username == widget.app.me.username, orElse: () => AlbumMember('', '', '')).id;

  // Also a new picture, straight from the camera (the owner, 2026-12-23): it is among one's own, and in the album.
  Future<void> _add() => showPanel(context, (c) {
        final here = PutWhere(album.id, album.name, album: true);
        void go(Future<void> Function() work) {
          Navigator.pop(c);
          work().then((_) => albumsChanged.value++);
        }

        return Column(mainAxisSize: MainAxisSize.min, children: [
          SheetItem(key: const ValueKey('album-add-own'), icon: LucideIcons.images, label: t('Choose from my photos'), onTap: () => go(_choose)),
          SheetItem(key: const ValueKey('album-add-phone'), icon: LucideIcons.smartphone, label: t('Choose from this phone'), onTap: () => go(_fromPhone)),
          SheetItem(icon: LucideIcons.camera, label: t('Take a photo'), onTap: () => go(() => capture(context, widget.app, to: here))),
          SheetItem(icon: LucideIcons.video, label: t('Record a video'), onTap: () => go(() => capture(context, widget.app, video: true, to: here))),
          const SizedBox(height: 8),
        ]);
      });

  // Those the server has already go in at once; the others are backed up first, and go in as each arrives, also after the
  // app was closed (the owner, 2026-12-23).
  Future<void> _fromPhone() async {
    if (!await PhoneLibrary.instance.access(ask: true)) {
      if (mounted) say(context, t('Allow access to photos in the phone settings.'), kind: Notice.warning);
      return;
    }
    if (!mounted) return;
    var chosen = const <PhonePhoto>[];
    await Navigator.push(context, MaterialPageRoute<void>(builder: (_) => PhotosScreen(app: widget.app, source: PhotoSource(title: t('Add to {album}', {'album': album.name}), onThisPhone: true, pick: t('Add'), picked: (all) => chosen = [for (final n in all) if (n is PhonePhoto) n], zoomKey: 'picker-columns', load: (_) async => []))));
    if (chosen.isEmpty || !mounted) return;
    final status = await PhotoStatus.read(), known = {for (final n in chosen) if (status.nodeOf(n.asset, n.size) != null) n.asset};
    ({int added, int skipped, String? why})? went;
    if (!mounted || !await guard(context, () async => went = await phoneToAlbum(api, widget.app.me.rootId, album.id,
        [for (final n in chosen) if (!known.contains(n.asset)) (asset: n.asset, album: n.bucket)], known: known, onAdded: () => albumsChanged.value++))) {
      return;
    }
    if (!mounted) return;
    final (:added, :skipped, :why) = went!;
    if (why != null) {
      say(context, why, kind: Notice.warning);
    } else {
      say(context, skipped == 0 ? t('Added to {album}', {'album': album.name}) : t('{n} added, {m} could not go in', {'n': added, 'm': skipped}), kind: Notice.success);
    }
  }

  Future<void> _choose() async {
    final chosen = await pickPhotos(context, widget.app, t('Add to {album}', {'album': album.name}));
    if (chosen == null || chosen.isEmpty || !mounted) return;
    await guard(context, () async {
      final (added, skipped) = await api.addToAlbum(album.id, chosen);
      if (mounted && skipped > 0) say(context, t('{n} added, {m} could not go in', {'n': added, 'm': skipped}));
    });
    albumsChanged.value++;
  }

  // Everyone in it and what each may do; the owner changes it there too.
  void _people() => showAlbumPeople(context, api, album, members);

  void _share() => shareAlbum(context, api, album, members);

  @override
  Widget build(BuildContext context) {
    // Two names at most, the rest as a number: all of them, and what each may do, are in the menu (the owner, 2026-12-23).
    final names = members.take(2).map((m) => m.name).join(', ') + (members.length > 2 ? ' +${members.length - 2}' : '');
    final who = album.mine ? (members.isEmpty ? t('Only you') : t('Shared with {names}', {'names': names})) : t('From {name}', {'name': album.owner.name});
    return PhotosScreen(
      app: widget.app,
      source: PhotoSource(
        zoomKey: 'album-columns',
        title: album.name,
        subtitle: who,
        kept: 'album-${album.id}',
        load: (onPart) async {
          List<Node> staying(List<Node> all) => [for (final n in all) if (!_leaving.contains(n.id)) n];
          return staying(await api.albumItems(album.id, onPage: onPart == null ? null : (some) => onPart(staying(some))));
        },
        changes: albumsChanged,
        empty: album.canAdd ? t('Add photos and videos here, or choose them on Photos and add them to this album.') : null,
        trailing: (c) => [
          if (album.mine) IconButton(key: const ValueKey('album-share'), tooltip: t('Share'), icon: const Icon(LucideIcons.share2, size: 21), onPressed: _share),
          PopupMenuButton<String>(
            popUpAnimationStyle: quickMenu,
            tooltip: t('More actions'),
            icon: const Icon(LucideIcons.ellipsisVertical, size: 21),
            onSelected: (what) => switch (what) { 'people' => _people(), 'rename' => _rename(), 'delete' => _delete(), _ => _leave() },
            itemBuilder: (c) => [
              if (!album.mine || members.isNotEmpty) menuLine(c, 'people', LucideIcons.users, t('Who is in this album')),
              if (album.mine) menuLine(c, 'rename', LucideIcons.pencil, t('Rename album')),
              if (album.mine) menuLine(c, 'delete', LucideIcons.trash2, t('Delete album'), danger: true) else menuLine(c, 'leave', LucideIcons.logOut, t('Leave album'), danger: true),
            ],
          ),
        ],
        fab: album.canAdd ? FloatingActionButton(key: const ValueKey('album-add'), tooltip: t('Add'), onPressed: _add, child: const Icon(LucideIcons.plus)) : null,
        actions: (c, chosen, done) => [
          if (album.mine && chosen.length == 1) IconButton(tooltip: t('Make it the cover'), icon: const Icon(LucideIcons.imageUp), onPressed: () => _cover(chosen.single, done)),
          IconButton(key: const ValueKey('album-remove'), tooltip: t('Remove from album'), icon: const Icon(LucideIcons.imageMinus), onPressed: () => _remove(chosen, done)),
        ],
      ),
    );
  }
}

/// Who is in an album and whether each may add. Its owner changes that here, and adds someone new by name; the others
/// see it. [sharing]: opened to share it, so the names come first.
class _MembersPanel extends StatefulWidget {
  const _MembersPanel({required this.api, required this.album, required this.members, required this.onChanged, this.sharing = true});
  final Api api;
  final ServerAlbum album;
  final List<AlbumMember> members;
  final Future<void> Function() onChanged;
  final bool sharing;
  @override
  State<_MembersPanel> createState() => _MembersPanelState();
}

class _MembersPanelState extends State<_MembersPanel> {
  late List<AlbumMember> members = [...widget.members];
  final typing = TextEditingController();

  @override
  void dispose() {
    typing.dispose();
    super.dispose();
  }

  Future<void> _reload() => guard(context, () async {
        final (_, m) = await widget.api.album(widget.album.id);
        if (mounted) setState(() => members = m);
        await widget.onChanged();
      });

  Future<void> _add(String username) async {
    final name = username.trim();
    if (name.isEmpty) return;
    typing.clear();
    final done = await guard(context, () => widget.api.shareAlbum(widget.album.id, name));
    if (!mounted) return;
    if (done) return _reload();
    if (typing.text.isEmpty) typing.text = name; // back into the box to be corrected, as when sharing a folder
  }

  Future<void> _canAdd(AlbumMember m, bool v) async {
    if (!v) {
      // Taking the right away takes out what they put in (ADR 0034): said first.
      final sure = await askSure(context, title: t('Only looking, for {name}?', {'name': m.name}), body: t('What {name} put in leaves the album.', {'name': m.name}), confirm: t('Only looking'));
      if (!sure || !mounted) return;
    }
    if (await guard(context, () => widget.api.shareAlbum(widget.album.id, m.username, canAdd: v))) await _reload();
  }

  Future<void> _out(AlbumMember m) async {
    final sure = await askSure(context, title: t('Remove {name} from the album?', {'name': m.name}), body: t('What {name} put in leaves the album.', {'name': m.name}), confirm: t('Remove'));
    if (!sure || !mounted) return;
    if (await guard(context, () => widget.api.leaveAlbum(widget.album.id, m.id))) await _reload();
  }

  bool get mine => widget.album.mine;

  Widget _row(String name, String may, [List<Widget> after = const []]) => Padding(
        padding: const EdgeInsets.symmetric(vertical: 4),
        child: Row(children: [
          CircleAvatar(radius: 16, backgroundColor: context.kb.raised, child: Text(name.characters.first.toUpperCase(), style: context.type.labelLarge)),
          const SizedBox(width: 12),
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
              Text(name, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodyLarge),
              Text(may, style: context.type.bodySmall?.copyWith(color: context.kb.muted)),
            ]),
          ),
          ...after,
        ]),
      );

  // The panel makes room for the keyboard already; here it was made a second time, and the names found were
  // pushed out of sight until the keyboard was closed (the owner, 2026-12-12). It scrolls, so that the picker
  // can bring what it found into sight, as the folder's share sheet does.
  @override
  Widget build(BuildContext context) => SingleChildScrollView(
        padding: const EdgeInsets.fromLTRB(Gap.screen, 2, Gap.screen, 16),
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          Text(widget.sharing ? t('Share album') : t('Who is in this album'), style: context.type.titleMedium),
          const SizedBox(height: 4),
          if (mine) ...[
            Text(t('They see this album only, and add to it when allowed.'), style: context.type.bodySmall),
            const SizedBox(height: 12),
            PeoplePicker(api: widget.api, controller: typing, chosen: {for (final m in members) m.username}, onPick: _add),
            const SizedBox(height: 8),
          ] else
            _row(widget.album.owner.name, t('Owner')),
          for (final m in members)
            _row(m.name, m.canAdd ? t('Can add') : t('Only looks'), [
              if (mine) ...[
                Switch(key: ValueKey('can-add-${m.username}'), value: m.canAdd, onChanged: (v) => _canAdd(m, v)),
                IconButton(tooltip: t('Remove {name}', {'name': m.name}), icon: Icon(LucideIcons.x, size: 18, color: context.kb.muted), onPressed: () => _out(m)),
              ],
            ]),
        ]),
      );
}

/// Several of my albums shared with a person at once (K7201): each person named gets every album. Someone
/// already in an album keeps what they may do there: asked again, the server would change it, and taking the
/// right to add away takes their photos out (ADR 0034).
class _ShareAlbumsPanel extends StatefulWidget {
  const _ShareAlbumsPanel({required this.api, required this.albums, required this.othersSkipped});
  final Api api;
  final List<ServerAlbum> albums;
  final int othersSkipped;
  @override
  State<_ShareAlbumsPanel> createState() => _ShareAlbumsPanelState();
}

class _ShareAlbumsPanelState extends State<_ShareAlbumsPanel> {
  final typing = TextEditingController();
  final done = <String, String>{}; // who, and what became of it
  bool canAdd = true, busy = false;

  @override
  void dispose() {
    typing.dispose();
    super.dispose();
  }

  Future<void> _add(String username) async {
    final name = username.trim();
    if (name.isEmpty || busy) return;
    typing.clear();
    setState(() => busy = true);
    var added = 0, already = 0;
    String? failed;
    for (final a in widget.albums) {
      try {
        final (_, members) = await widget.api.album(a.id);
        if (members.any((m) => m.username == name)) {
          already++;
          continue;
        }
        await widget.api.shareAlbum(a.id, name, canAdd: canAdd);
        added++;
      } catch (e, stack) {
        failed = wordsFor(e, stack);
        break; // the same answer would come for the rest: no such person, or no server
      }
    }
    albumsChanged.value++;
    if (!mounted) return;
    setState(() {
      busy = false;
      if (added > 0 || already > 0) {
        done[name] = already == 0 ? t('Shared') : t('Shared; already a member of {n}', {'n': already});
      }
    });
    if (failed == null) return;
    if (typing.text.isEmpty) typing.text = name;
    say(context, failed, kind: Notice.error);
  }

  @override
  Widget build(BuildContext context) => SingleChildScrollView(
        padding: const EdgeInsets.fromLTRB(Gap.screen, 2, Gap.screen, 16),
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          Text(t('Share {n} albums', {'n': widget.albums.length}), style: context.type.titleMedium),
          const SizedBox(height: 4),
          Text(widget.albums.map((a) => a.name).join(', '), maxLines: 2, overflow: TextOverflow.ellipsis, style: context.type.bodySmall),
          if (widget.othersSkipped > 0)
            Padding(
              padding: const EdgeInsets.only(top: 4),
              child: Text(t('Albums others shared with you are left as they are: {n}', {'n': widget.othersSkipped}), style: context.type.bodySmall?.copyWith(color: context.kb.muted)),
            ),
          const SizedBox(height: 8),
          Row(children: [
            Expanded(child: Text(t('Can add'), style: context.type.bodyMedium)),
            Switch(key: const ValueKey('albums-can-add'), value: canAdd, onChanged: busy ? null : (v) => setState(() => canAdd = v)),
          ]),
          const SizedBox(height: 4),
          PeoplePicker(api: widget.api, controller: typing, chosen: done.keys.toSet(), onPick: _add),
          if (busy) const Padding(padding: EdgeInsets.only(top: 10), child: LinearProgressIndicator()),
          for (final e in done.entries)
            Padding(
              padding: const EdgeInsets.symmetric(vertical: 4),
              child: Row(children: [
                CircleAvatar(radius: 16, backgroundColor: context.kb.raised, child: Text(e.key.characters.first.toUpperCase(), style: context.type.labelLarge)),
                const SizedBox(width: 12),
                Expanded(child: Text(e.key, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodyLarge)),
                Text(e.value, style: context.type.bodySmall?.copyWith(color: context.kb.muted)),
              ]),
            ),
        ]),
      );
}

/// The people found in one's photos, as circles with their names; a tap shows a person's photos.
class PeopleScreen extends StatefulWidget {
  const PeopleScreen({super.key, required this.app});
  final App app;
  @override
  State<PeopleScreen> createState() => _PeopleScreenState();
}

class _PeopleScreenState extends State<PeopleScreen> with ThereAgain {
  List<FacePerson>? people;
  bool off = false; // no faces looked for on the server
  bool hidden = false; // those taken off the list too
  final chosen = <String>{}; // a hold chooses, then a tap (K1727)

  @override
  void initState() {
    super.initState();
    peopleChanged.addListener(_load);
    _showLast();
    _load();
  }

  @override
  void dispose() {
    peopleChanged.removeListener(_load);
    super.dispose();
  }

  // Those of last time at once: the Albums page keeps the same answer (the owner, 2026-12-23: no ring at every visit).
  Future<void> _showLast() async {
    final kept = await Offline.instance.answer(_AlbumsViewState._peopleAnswer);
    if (!mounted || people != null || kept == null) return;
    try {
      final (_, last) = Api.peopleFrom(kept);
      if (last.isNotEmpty) setState(() => people = last);
    } on Object {
      // Something unreadable kept: the server's answer comes all the same.
    }
  }

  @override
  Future<void> loadAgain() => _load();

  /// Whether they came.
  Future<bool> _load() async {
    try {
      final of = hidden, answer = await widget.app.api.peopleAnswer(hidden: of);
      if (of != hidden) return true; // asked for the others meanwhile
      final (available, got) = Api.peopleFrom(answer);
      if (!of) unawaited(Offline.instance.saveAnswer(_AlbumsViewState._peopleAnswer, answer));
      if (mounted) {
        setState(() {
          off = !available;
          people = got;
          failed = null;
          chosen.removeWhere((id) => !got.any((p) => p.id == id));
        });
      }
      return true;
    } on Exception catch (e) {
      if (!mounted) return false;
      if (people == null) {
        setState(() => failed = e);
      } else {
        await guard(context, () async => throw e); // those of last time stay
      }
      return false;
    }
  }

  Future<void> _showHidden(bool v) async {
    setState(() => hidden = v);
    if (await _load()) return;
    if (mounted) setState(() => hidden = !v);
    throw const Cancelled(); // and the switch goes back too
  }

  void _flip(FacePerson p) => setState(() => chosen.contains(p.id) ? chosen.remove(p.id) : chosen.add(p.id));

  List<FacePerson> get _chosen => [for (final p in people ?? const <FacePerson>[]) if (chosen.contains(p.id)) p];

  Future<void> _hideChosen() async {
    final out = _chosen;
    // All hidden already: shown again; otherwise hidden.
    final hide = out.any((p) => !p.hidden);
    await guard(context, () async {
      for (final p in out) {
        await widget.app.api.hidePerson(p.id, hide);
      }
    });
    setState(chosen.clear);
    peopleChanged.value++;
  }

  Future<void> _deleteChosen() async {
    final out = _chosen;
    if (await deletePeople(context, widget.app, out) && mounted) setState(chosen.clear);
  }

  @override
  Widget build(BuildContext context) {
    final list = people;
    final choosing = chosen.isNotEmpty;
    return PopScope(
      canPop: !choosing,
      onPopInvokedWithResult: (popped, _) {
        if (!popped) setState(chosen.clear);
      },
      child: Scaffold(
        appBar: choosing
            ? AppBar(
                backgroundColor: context.kb.accentSoft,
                leading: IconButton(tooltip: t('Clear selection'), icon: const Icon(LucideIcons.x), onPressed: () => setState(chosen.clear)),
                titleSpacing: 0,
                title: Text(t('{n} selected', {'n': chosen.length})),
                actions: [
                  IconButton(key: const ValueKey('people-hide'), tooltip: _chosen.any((p) => !p.hidden) ? t('Hide') : t('Show among people'), icon: Icon(_chosen.any((p) => !p.hidden) ? LucideIcons.eyeOff : LucideIcons.eye), onPressed: _hideChosen),
                  IconButton(key: const ValueKey('people-delete'), tooltip: t('Delete'), icon: Icon(LucideIcons.trash2, color: context.kb.danger), onPressed: _deleteChosen),
                ],
              )
            : AppBar(
                leading: IconButton(tooltip: t('Back'), icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.pop(context)),
                titleSpacing: 0,
                title: Text(t('People')),
                actions: [
                  PopupMenuButton<String>(
                    popUpAnimationStyle: quickMenu,
                    tooltip: t('More actions'),
                    icon: const Icon(LucideIcons.ellipsisVertical, size: 21),
                    itemBuilder: (c) => [menuLine(c, 'hidden', LucideIcons.eyeOff, t('Show hidden people'), on: hidden, onToggle: _showHidden)],
                  ),
                ],
              ),
        body: list == null && failed != null
            ? notLoaded(failed!, LucideIcons.users, _load)
            : list == null
            // The first time ever: the faces' places, not a ring.
            ? GridView.extent(
                key: const ValueKey('people-loading'),
                padding: const EdgeInsets.fromLTRB(Gap.screen, 12, Gap.screen, 0),
                maxCrossAxisExtent: 120,
                mainAxisSpacing: 18,
                crossAxisSpacing: 12,
                childAspectRatio: .8,
                children: List.generate(9, (_) => const Align(alignment: Alignment.topCenter, child: AspectRatio(aspectRatio: 1, child: Skeleton(height: 100, radius: 60)))),
              )
            : list.isEmpty
                // Turned off by the administrator, or no helper there: not "yet" (the owner, 2026-12-09).
                ? (off ? Empty(icon: LucideIcons.users, title: t('Faces are not looked for on this server')) : Empty(icon: LucideIcons.users, title: t('No people yet'), body: t('Faces are found in your photos in the background, a few at a time.')))
                : GridView.builder(
                    key: const ValueKey('people-grid'),
                    padding: EdgeInsets.fromLTRB(Gap.screen, 12, Gap.screen, navRoom(context) + 24),
                    gridDelegate: () {
                      // Face and name: no count (the owner, 2026-11-24). The name has its room on a small phone and with large letters too.
                      final room = MediaQuery.sizeOf(context).width - 2 * Gap.screen, across = (room / (120 + 12)).ceil();
                      return SliverGridDelegateWithFixedCrossAxisCount(crossAxisCount: across, mainAxisSpacing: 14, crossAxisSpacing: 12, mainAxisExtent: (room - 12 * (across - 1)) / across + 8 + MediaQuery.textScalerOf(context).scale(24));
                    }(),
                    itemCount: list.length,
                    itemBuilder: (c, i) {
                      final p = list[i];
                      final on = chosen.contains(p.id);
                      void open() {
                        if (choosing) {
                          _flip(p);
                        } else {
                          Navigator.push(context, MaterialPageRoute(builder: (_) => PersonScreen(app: widget.app, person: p)));
                        }
                      }

                      return Tap(
                        key: ValueKey('person-${p.id}'),
                        onTap: open,
                        onLongPress: () => _flip(p),
                        child: Opacity(
                          opacity: p.hidden ? .45 : 1,
                          child: Column(children: [
                            AspectRatio(
                              aspectRatio: 1,
                              child: Stack(fit: StackFit.expand, children: [
                                LayoutBuilder(builder: (c, box) => Tap(
                                  onTap: open,
                                  onLongPress: () => _flip(p),
                                  inkOnTop: true,
                                  borderRadius: BorderRadius.circular(box.maxWidth / 2),
                                  child: AnimatedScale(scale: on ? .86 : 1, duration: const Duration(milliseconds: 120), child: FaceCircle(api: widget.app.api, face: p.cover, size: box.maxWidth)),
                                )),
                                if (choosing)
                                  Align(
                                    alignment: Alignment.topLeft,
                                    child: Icon(on ? LucideIcons.circleCheck : LucideIcons.circle, color: on ? context.kb.accent : Colors.white, size: 24),
                                  ),
                              ]),
                            ),
                            const SizedBox(height: 8),
                            // A tap on the name gives one at once (K1721); the face opens their photos.
                            GestureDetector(
                              key: ValueKey('person-name-${p.id}'),
                              behavior: HitTestBehavior.opaque,
                              onTap: choosing ? () => _flip(p) : () => namePerson(context, widget.app, p),
                              child: Text(p.name.isEmpty ? t('Add a name') : p.name, maxLines: 1, overflow: TextOverflow.ellipsis, style: p.name.isEmpty ? context.type.bodySmall?.copyWith(color: context.kb.ink) : context.type.titleSmall),
                            ),
                          ]),
                        ),
                      );
                    },
                  ),
      ),
    );
  }
}

/// Asks for a person's name and gives it; answers it, or null when nothing changed (K1721).
Future<String?> namePerson(BuildContext context, App app, FacePerson p) async {
  final name = await askText(context, title: p.name.isEmpty ? t('Add a name') : t('Rename'), label: t('Name'), confirm: t('Save'), value: p.name);
  if (name == null || name.trim() == p.name || !context.mounted) return null;
  if (!await guard(context, () => app.api.namePerson(p.id, name.trim()))) return null;
  peopleChanged.value++;
  return name.trim();
}

/// Deletes people after asking how: the people only, their photos staying, or their photos to the trash as
/// well, from where they come back for the trash's days (K1727).
Future<bool> deletePeople(BuildContext context, App app, List<FacePerson> people) async {
  if (people.isEmpty) return false;
  final how = await showPanel<String>(
    context,
    (c) => Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
      Padding(
        padding: const EdgeInsets.fromLTRB(22, 2, 22, 4),
        child: Text(people.length == 1 ? t('Delete {name}?', {'name': people.single.name.isEmpty ? t('this person') : people.single.name}) : t('Delete {n} people?', {'n': people.length}), style: c.type.titleMedium),
      ),
      Padding(padding: const EdgeInsets.fromLTRB(22, 0, 22, 10), child: Text(t('Their faces are not grouped again.'), style: c.type.bodySmall)),
      SheetItem(key: const ValueKey('delete-person-only'), icon: LucideIcons.userX, label: t('Only the person; the photos stay'), onTap: () => Navigator.pop(c, 'person')),
      SheetItem(key: const ValueKey('delete-person-photos'), icon: LucideIcons.trash2, danger: true, label: t('With their photos, to the trash'), onTap: () => Navigator.pop(c, 'photos')),
    ]),
  );
  if (how == null || !context.mounted) return false;
  var trashed = 0;
  final ok = await guard(context, () async {
    for (final p in people) {
      trashed += await app.api.deletePerson(p.id, photos: how == 'photos');
    }
  });
  peopleChanged.value++;
  if (ok && context.mounted) say(context, how == 'photos' ? t('{n} photos moved to the trash', {'n': trashed}) : t('Deleted'), kind: Notice.success);
  return ok;
}

/// A person's photos, as Photos shows them; their name, merging with another, hiding, and a photo taken out.
class PersonScreen extends StatefulWidget {
  const PersonScreen({super.key, required this.app, required this.person});
  final App app;
  final FacePerson person;
  @override
  State<PersonScreen> createState() => _PersonScreenState();
}

class _PersonScreenState extends State<PersonScreen> {
  late FacePerson person = widget.person;
  Api get api => widget.app.api;

  Future<void> _name() async {
    final name = await namePerson(context, widget.app, person);
    if (name != null && mounted) {
      setState(() => person = FacePerson(person.id, name, faces: person.faces, photos: person.photos, cover: person.cover, hidden: person.hidden));
    }
  }

  Future<void> _delete() async {
    if (await deletePeople(context, widget.app, [person]) && mounted) Navigator.pop(context);
  }

  Future<void> _hide() async {
    if (await guard(context, () => api.hidePerson(person.id, !person.hidden))) {
      peopleChanged.value++;
      if (mounted) Navigator.pop(context);
    }
  }

  // The same person, found twice: this one goes into the one chosen.
  Future<void> _merge() async {
    List<FacePerson> others = [];
    if (!await guard(context, () async => others = [for (final p in (await api.people()).$2) if (p.id != person.id) p]) || !mounted) return;
    final into = await showPanel<FacePerson>(
      context,
      (c) => SingleChildScrollView(
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          Padding(padding: const EdgeInsets.fromLTRB(22, 2, 22, 8), child: Text(t('The same person as…'), style: c.type.titleMedium)),
          for (final p in others)
            Tap(
              key: ValueKey('merge-${p.id}'),
              onTap: () => Navigator.pop(c, p),
              child: Padding(
                padding: const EdgeInsets.symmetric(horizontal: 22, vertical: 8),
                child: Row(children: [
                  FaceCircle(api: api, face: p.cover, size: 40),
                  const SizedBox(width: 14),
                  Expanded(child: Text(p.name.isEmpty ? t('Add a name') : p.name, style: c.type.bodyLarge)),
                ]),
              ),
            ),
        ]),
      ),
    );
    if (into == null || !mounted) return;
    if (await guard(context, () => api.mergePerson(person.id, into.id))) {
      peopleChanged.value++;
      if (!mounted) return;
      await Navigator.pushReplacement(context, MaterialPageRoute(builder: (_) => PersonScreen(app: widget.app, person: into)));
    }
  }

  Future<void> _takeOut(List<Node> chosen, Future<void> Function() done) async {
    final sure = await askSure(context, title: t('Not {name}?', {'name': person.name.isEmpty ? t('this person') : person.name}), body: t('These photos leave this person. The photos stay where they are.'), confirm: t('Take out'));
    if (!sure || !mounted) return;
    await guard(context, () async {
      for (final n in chosen) {
        await api.removeFromPerson(person.id, n.id);
      }
    });
    peopleChanged.value++;
    await done();
  }

  @override
  Widget build(BuildContext context) => PhotosScreen(
        app: widget.app,
        source: PhotoSource(
          zoomKey: 'person-columns',
          title: person.name.isEmpty ? t('Add a name') : person.name,
          onTitleTap: _name,
          kept: 'person-${person.id}',
          load: (onPart) => api.personPhotos(person.id, onPage: onPart),
          changes: peopleChanged,
          trailing: (c) => [
            IconButton(key: const ValueKey('person-name'), tooltip: person.name.isEmpty ? t('Add a name') : t('Rename'), icon: const Icon(LucideIcons.pencil, size: 20), onPressed: _name),
            PopupMenuButton<String>(
              popUpAnimationStyle: quickMenu,
              tooltip: t('More actions'),
              icon: const Icon(LucideIcons.ellipsisVertical, size: 21),
              onSelected: (what) => switch (what) { 'merge' => _merge(), 'hide' => _hide(), _ => _delete() },
              itemBuilder: (c) => [
                menuLine(c, 'merge', LucideIcons.merge, t('The same person as…')),
                menuLine(c, 'hide', person.hidden ? LucideIcons.eye : LucideIcons.eyeOff, person.hidden ? t('Show among people') : t('Hide this person')),
                menuLine(c, 'delete', LucideIcons.userX, t('Delete person'), danger: true),
              ],
            ),
          ],
          actions: (c, chosen, done) => [IconButton(key: const ValueKey('person-takeout'), tooltip: t('Not this person'), icon: const Icon(LucideIcons.userX), onPressed: () => _takeOut(chosen, done))],
        ),
      );
}
