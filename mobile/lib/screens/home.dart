import 'dart:async';
import 'dart:math';

import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../api.dart';
import '../alarm.dart';
import '../arrivals.dart';
import '../app_update.dart';
import '../backup_monitor.dart';
import '../camera_backup.dart' show waitsForWifi;
import '../disks.dart';
import '../favorites.dart';
import '../home_layout.dart';
import '../i18n.dart';
import '../offline.dart';
import '../transfers.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'music.dart';
import '../waits.dart';
import 'albums.dart' show AlbumCard, AlbumsView, FaceCircle, PeopleScreen, PersonScreen;
import 'backup.dart';
import 'disk_deck.dart';
import 'home_settings.dart';
import 'links.dart';
import 'map.dart';
import 'memories.dart';
import 'transfers_screen.dart';
import 'files.dart' show FileTile, NoServerBanner, revealInFolder;
import 'search.dart';
import 'sections.dart';
import 'shell.dart';
import 'locked.dart' show openLocked;
import 'vault.dart';
import 'viewer.dart';

const _kinds = [
  ('images', 'Photos', Kind.image),
  ('videos', 'Videos', Kind.video),
  ('audio', 'Audio and music', Kind.audio), // recordings too: they can be left out of it (K532)
  ('documents', 'Documents', Kind.pdf),
  ('archives', 'Archives', Kind.archive),
];

/// Not a dashboard: what is new on your server, and a way into everything on it.
class HomeScreen extends StatefulWidget {
  const HomeScreen({super.key, required this.app, required this.openTab});
  final App app;
  final void Function(int) openTab;
  @override
  State<HomeScreen> createState() => _HomeScreenState();
}

class _HomeScreenState extends State<HomeScreen> {
  List<Node>? photos, latest;
  // The parts one may add (K1744), asked for only when they show.
  List<Memory> memories = [];
  List<ServerAlbum>? albums;
  List<FacePerson>? people;
  List<Node>? loved; // a few favourites
  List<Map<String, dynamic>>? shared, recent;
  final layout = HomeLayout.instance;
  Map<String, dynamic>? storage;
  int? favorites, onPhone; // how many with a heart, how much on the phone
  final monitor = BackupMonitor.instance;
  // Disks (ADR 0044): the one in front gives the space, On your server and the trash; the rest of Home is
  // every disk's.
  final disks = Disks.instance;
  final diskReports = <String, Map<String, dynamic>>{};
  Map<String, dynamic>? get report => disks.current == null ? storage : diskReports[disks.current];
  // Where the server could not say what is there (null: KeptBox's own): that part stays away, and is not waited for.
  final _unsaid = <String?>{};

  Api get api => widget.app.api;

  void _diskChanged() {
    if (!mounted) return;
    setState(() {});
    final on = disks.current;
    if (on != null) {
      api.diskStorage(on).then((r) {
        if (!mounted) return;
        setState(() {
          diskReports[on] = r;
          _unsaid.remove(on);
        });
      }, onError: (_) {
        if (mounted) setState(() => _unsaid.add(on));
      });
    }
  }

  @override
  void initState() {
    super.initState();
    monitor.watch();
    Transfers.instance.arrived.addListener(_soon);
    _away = widget.app.connection.unreachable;
    widget.app.connection.addListener(_line);
    Favorites.instance.addListener(_loadMine);
    Offline.instance.addListener(_loadMine);
    layout.addListener(_laidOut);
    layout.load();
    disks.addListener(_diskChanged);
    disks.load(api).then((_) => _diskChanged());
    _showLast();
    _load();
    AppUpdate.instance.check(api); // a newer app, told on Home (ADR 0049)
  }

  // Chosen otherwise in the settings: shown at once, what a new part needs asked for.
  void _laidOut() {
    if (!mounted) return;
    setState(() {});
    _loadExtras();
  }

  // Only for the parts that show: Home opens as quickly with them off as before they were there.
  Future<void> _loadExtras() async {
    Future<T?> quietly<T>(Future<T> f) => f.then<T?>((v) => v, onError: (_) => null);
    final jobs = <Future<void>>[
      if (layout.shows('memories')) quietly(api.onThisDay(DateTime.now())).then((v) => memories = v ?? memories),
      if (layout.shows('albums')) quietly(api.albums()).then((v) => albums = v ?? albums),
      if (layout.shows('people')) quietly(api.people()).then((v) => people = v?.$2 ?? people),
      if (layout.shows('favorites')) quietly(Favorites.instance.list(api)).then((v) => loved = v?.where((n) => !n.isDir).take(3).toList() ?? loved),
      if (layout.shows('shared'))
        quietly(api.sharedWithMe()).then((v) {
          if (v == null) return;
          shared = [for (final f in (v['folders'] as List? ?? const [])) Map<String, dynamic>.from(f['node'] as Map), for (final i in (v['items'] as List? ?? const [])) Map<String, dynamic>.from(i as Map)].take(3).toList();
        }),
      if (layout.shows('recent')) quietly(api.activity(limit: 3)).then((v) => recent = v == null ? recent : [for (final e in v) Map<String, dynamic>.from(e as Map)]),
    ];
    if (jobs.isEmpty) return;
    await Future.wait(jobs);
    if (mounted) setState(() {});
  }

  @override
  void dispose() {
    _soonTimer?.cancel();
    Transfers.instance.arrived.removeListener(_soon);
    widget.app.connection.removeListener(_line);
    Favorites.instance.removeListener(_loadMine);
    Offline.instance.removeListener(_loadMine);
    layout.removeListener(_laidOut);
    disks.removeListener(_diskChanged);
    super.dispose();
  }

  static const _notPictures = ['videos', 'audio', 'documents', 'archives', 'other'];

  static const _photosListing = 'list-home-photos', _latestListing = 'list-home-latest', _storageAnswer = 'home-storage';

  // What was here last time, at once, while the server is asked (K1719: the page waited seconds for all
  // of it, the storage report too, before a photo showed).
  Future<void> _showLast() async {
    final lastPhotos = await Offline.instance.listing(_photosListing), lastFiles = await Offline.instance.listing(_latestListing);
    // The space too, as it was last time, at once (K1733: it came a second late).
    final lastStorage = await Offline.instance.answer(_storageAnswer);
    if (!mounted) return;
    setState(() {
      photos ??= lastPhotos;
      latest ??= lastFiles;
      storage ??= lastStorage;
    });
  }

  // Files arriving one after another (a backup) ask for the page again once, not once each.
  late bool _away = widget.app.connection.unreachable;

  // The server is there: at once, not with what arrives now and then.
  void _line() {
    final was = _away;
    _away = widget.app.connection.unreachable;
    if (!was || _away) return;
    _soonTimer?.cancel();
    unawaited(_load());
  }

  Timer? _soonTimer;
  void _soon() {
    _soonTimer?.cancel();
    _soonTimer = Timer(const Duration(seconds: 2), _load);
  }

  // Only what this page shows: asking for all the files would be megabytes for three rows. Each part shows
  // when it comes: the photos do not wait for the storage report, which is the slowest.
  Future<void> _load() async {
    unawaited(AlarmWatch.instance.look(api));
    unawaited(ArrivalWatch.instance.look(api));
    final report = api.storage(summary: true).then((r) {
      if (mounted) {
        setState(() {
          storage = r;
          _unsaid.remove(null);
        });
      }
      if (mounted) Disks.instance.knowRoom(r);
      Offline.instance.saveAnswer(_storageAnswer, r);
    }, onError: (_) {
      if (mounted) setState(() => _unsaid.add(null));
    });
    try {
      final found = await Future.wait([api.browse(type: 'images', limit: 12), for (final kind in _notPictures) api.browse(type: kind, limit: 3)]);
      if (!mounted) return;
      final others = [for (final list in found.skip(1)) ...list]..sort((a, b) => b.mtime.compareTo(a.mtime));
      setState(() {
        photos = found[0];
        latest = others.take(3).toList();
      });
      unawaited(_loadExtras());
      await Offline.instance.saveListing(_photosListing, photos!);
      await Offline.instance.saveListing(_latestListing, latest!);
      await report;
    } on ApiError catch (e) {
      // Away from the server the banner says so, and what was here last time stays useful.
      if (e.status != 0 && mounted) say(context, e.message, kind: Notice.error);
      final lastPhotos = photos ?? await Offline.instance.listing(_photosListing), lastFiles = latest ?? await Offline.instance.listing(_latestListing);
      if (mounted) {
        setState(() {
          photos = lastPhotos ?? [];
          latest = lastFiles ?? [];
        });
      }
    }
    await _loadMine();
  }

  Future<void> _loadMine() async {
    final kept = Offline.instance.files.values.fold<int>(0, (sum, f) => sum + f.size);
    final saved = (await SavedFiles.all()).fold<int>(0, (sum, f) => sum + f.size);
    int? loved;
    try {
      loved = (await Favorites.instance.list(api)).length;
    } on Exception {
      // The tile opens all the same.
    }
    if (mounted) {
      setState(() {
        favorites = loved;
        onPhone = kept + saved;
      });
    }
  }

  // Tapping a row opens the file; this is the way to where it lies.
  // Where it lies, with the folders above it and back climbing them, as from anywhere else (2026-12-05).
  Future<void> _folderOf(Node n) => guard(context, () => revealInFolder(context, api, widget.app, n));

  void _open(Widget screen) => Navigator.push(context, MaterialPageRoute(builder: (_) => screen));

  Widget _searchBar({double above = 0, double below = 0}) => Padding(
        padding: EdgeInsets.fromLTRB(Gap.screen, above, Gap.screen, below),
        child: SizedBox(
          width: double.infinity,
          child: OutlinedButton.icon(
            onPressed: () => openSearch(context, widget.app, changed: _load),
            style: OutlinedButton.styleFrom(alignment: AlignmentDirectional.centerStart, foregroundColor: context.kb.muted, minimumSize: const Size(0, 48), tapTargetSize: MaterialTapTargetSize.shrinkWrap),
            icon: const Icon(LucideIcons.search, size: 18),
            label: Text(t('Search in KeptBox'), maxLines: 1, overflow: TextOverflow.ellipsis),
          ),
        ),
      );

  // Mine's tiles, those chosen in the order chosen (K1746), two to a row; one left over takes its row alone.
  Widget _mine(bool away) {
    final kb = context.kb, trash = (report?['trash_bytes'] as int?) ?? 0;
    _Half tile(String id) => switch (id) {
          'favorites' => _Half(icon: LucideIcons.heart, color: const Color(0xFFE5484D), label: t('Favorites'), detail: favorites == null ? '' : (favorites == 1 ? t('1 file') : t('{n} files', {'n': favorites!})), onTap: () => _open(FavoritesScreen(app: widget.app))),
          'phone' => _Half(icon: LucideIcons.smartphone, color: kb.accent, label: t('On this phone'), detail: (onPhone ?? 0) == 0 ? '' : formatSize(onPhone!), onTap: () => _open(SavedScreen(api: away ? null : api, app: away ? null : widget.app))),
          'music' => _Half(icon: LucideIcons.music, color: kindColor(Kind.audio), label: t('Music'), detail: '', onTap: () => _open(MusicScreen(app: widget.app))),
          'vault' => _Half(icon: LucideIcons.lock, color: kb.accent, label: t('Vault'), detail: away ? t('Needs a connection') : t('Encrypted'), dim: away, onTap: () => openVault(context, widget.app)),
          'locked' => _Half(icon: LucideIcons.folderLock, color: kb.accent, label: t('Locked folder'), detail: away ? t('Needs a connection') : '', dim: away, onTap: () => openLocked(context, widget.app)),
          'trash' => _Half(icon: LucideIcons.trash2, color: kb.muted, label: t('Trash'), detail: away ? t('Needs a connection') : trash == 0 ? '' : formatSize(trash), dim: away, onTap: () => _open(TrashScreen(api: api))),
          'albums' => _Half(icon: LucideIcons.bookImage, color: kb.accent, label: t('Albums'), detail: '', dim: away, onTap: () => _open(Scaffold(appBar: AppBar(title: Text(t('Albums'))), body: AlbumsView(app: widget.app)))),
          'people' => _Half(icon: LucideIcons.users, color: kb.accent, label: t('People'), detail: '', dim: away, onTap: () => _open(PeopleScreen(app: widget.app))),
          'shared' => _Half(icon: LucideIcons.userRound, color: kb.accent, label: t('Shared with me'), detail: '', dim: away, onTap: () => _open(SharedScreen(api: api, app: widget.app))),
          'links' => _Half(icon: LucideIcons.link, color: kb.accent, label: t('Shared links'), detail: '', dim: away, onTap: () => _open(LinksScreen(api: api))),
          'recent' => _Half(icon: LucideIcons.history, color: kb.accent, label: t('Recent'), detail: '', dim: away, onTap: () => _open(RecentScreen(api: api))),
          'transfers' => _Half(icon: LucideIcons.arrowUpDown, color: kb.accent, label: t('Jobs'), detail: '', onTap: () => _open(const TransfersScreen())),
          'cleanup' => _Half(icon: LucideIcons.brushCleaning, color: kb.accent, label: t('Clean up'), detail: '', dim: away, onTap: () => _open(CleanupScreen(api: api, app: widget.app))),
          'map' => _Half(icon: LucideIcons.map, color: kb.accent, label: t('Map'), detail: '', dim: away, onTap: () => _open(Scaffold(appBar: AppBar(title: Text(t('Map'))), body: MapScreen(api: api, embedded: true)))),
          _ => _Half(icon: LucideIcons.circle, color: kb.muted, label: id, detail: '', onTap: () {}),
        };
    final ids = layout.shownTiles.toList();
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: Gap.screen),
      child: Column(children: [
        for (var i = 0; i < ids.length; i += 2) ...[
          if (i > 0) const SizedBox(height: 8),
          Row(children: [
            Expanded(child: tile(ids[i])),
            if (i + 1 < ids.length) ...[const SizedBox(width: 8), Expanded(child: tile(ids[i + 1]))],
          ]),
        ],
      ]),
    );
  }

  // The part the search bar stands in, if that one shows now.
  String? _searchWithin(bool away) => switch (layout.searchIn) {
        'mine' when layout.shows('mine') && layout.shownTiles.isNotEmpty => 'mine',
        'server' when layout.shows('server') && !away => 'server',
        _ => null,
      };

  // The parts chosen, in the order chosen (K1744). The search bar by itself stands as far from what is above it as from the
  // title below it, which brings its own room; under Mine's tiles it goes on their grid.
  List<Widget> _parts(bool away) {
    final out = <Widget>[];
    String? last; // the part above that shows something
    for (final id in layout.shownParts) {
      if (id == 'search') {
        if (_searchWithin(away) != null) continue;
        out.add(_searchBar(above: switch (last) { null || 'mine' || 'space' => 8, 'photos' || 'albums' || 'people' || 'memories' => 22, _ => 14 }));
        last = id;
        continue;
      }
      final made = _part(id, away);
      if (made.isEmpty) continue;
      out.addAll(made);
      last = id;
    }
    return out;
  }

  // One part of Home, by its name (K1744). Nothing when it has nothing to show, or needs the server away.
  List<Widget> _part(String id, bool away) {
    final kb = context.kb;
    switch (id) {
      case 'space':
        if (away) return const [];
        // Not known yet whether there are disks: nothing, rather than one look and then another (the owner).
        if (!disks.known) return const [Padding(padding: EdgeInsets.all(Gap.screen), child: Skeleton(height: 74, radius: 6))];
        if (disks.many) return [DiskDeck(kept: storage, disks: disks, reports: diskReports, unsaid: _unsaid, space: (r) => _Space(report: r))];
        if (storage == null && _unsaid.contains(null)) return const [];
        return [if (storage == null) const Padding(padding: EdgeInsets.all(Gap.screen), child: Skeleton(height: 74, radius: 6)) else _Space(report: storage!)];
      case 'photos':
        if (photos == null) return const [Padding(padding: EdgeInsets.all(Gap.screen), child: Skeleton(height: 230, radius: 6))];
        if (photos!.isEmpty) return const [];
        return [
          Heading(t('Photos on KeptBox'), onTap: () => widget.openTab(2)),
          _Mosaic(key: const ValueKey('home-mosaic'), api: api, photos: photos!, count: _photoCount, onOpen: (n) => openFile(context, api, photos!, n, onChanged: _load), onAll: () => widget.openTab(2)),
        ];
      case 'latest':
        if (latest == null || latest!.isEmpty) return const [];
        return [
          Heading(t('Added to KeptBox'), onTap: away ? null : () => _open(KindScreen(api: api, app: widget.app, type: '', title: t('Added to KeptBox')))),
          for (final n in latest!)
            FileTile(
              api: api,
              node: n,
              dense: true,
              onTap: () => openFile(context, api, latest!, n, onChanged: _load),
              action: away ? const SizedBox() : IconButton(tooltip: t('Show in folder'), visualDensity: VisualDensity.compact, icon: Icon(LucideIcons.folderOpen, size: 19, color: kb.faint), onPressed: () => _folderOf(n)),
            ),
        ];
      case 'mine':
        // In the same place with or without the server: the hand finds it where it was.
        return [
          if (layout.shownTiles.isNotEmpty) ...[Heading(t('Mine')), if (_searchWithin(away) == 'mine') _searchBar(below: 8), _mine(away)],
        ];
      case 'server':
        if (away) return const [];
        return [
          Heading(disks.many ? '${t('On your server')} · ${disks.chosen?.name ?? t('KeptBox')}' : t('On your server'), onTap: () => widget.openTab(1)),
          if (_searchWithin(away) == 'server') _searchBar(below: 8),
          if (report != null) _Shelves(report: report!, onKind: _kind) else if (!_unsaid.contains(disks.current)) const Padding(padding: EdgeInsets.symmetric(horizontal: Gap.screen), child: Skeleton(height: 180, radius: 6)),
        ];
      case 'memories':
        if (away || memories.isEmpty) return const [];
        return [Heading(t('On this day')), MemoriesRow(api: api, memories: memories)];
      case 'albums':
        final list = albums;
        if (away || list == null || list.isEmpty) return const [];
        return [
          Heading(t('Albums'), onTap: () => _open(Scaffold(appBar: AppBar(title: Text(t('Albums'))), body: AlbumsView(app: widget.app)))),
          SizedBox(
            height: 196,
            child: ListView.separated(
              key: const ValueKey('home-albums'),
              scrollDirection: Axis.horizontal,
              padding: const EdgeInsets.symmetric(horizontal: Gap.screen),
              itemCount: list.length,
              separatorBuilder: (_, _) => const SizedBox(width: 12),
              itemBuilder: (_, i) => SizedBox(width: 140, child: AlbumCard(app: widget.app, album: list[i])),
            ),
          ),
        ];
      case 'people':
        final list = people;
        if (away || list == null || list.isEmpty) return const [];
        return [
          Heading(t('People'), onTap: () => _open(PeopleScreen(app: widget.app))),
          SizedBox(
            height: 92,
            child: ListView.separated(
              key: const ValueKey('home-people'),
              scrollDirection: Axis.horizontal,
              padding: const EdgeInsets.symmetric(horizontal: Gap.screen),
              itemCount: list.length,
              separatorBuilder: (_, _) => const SizedBox(width: 12),
              itemBuilder: (_, i) => Tap(
                onTap: () => _open(PersonScreen(app: widget.app, person: list[i])),
                label: list[i].name.isEmpty ? t('Add a name') : list[i].name,
                inkOnTop: true, // over the face (review rev-feel finding 2)
                borderRadius: BorderRadius.circular(14),
                child: SizedBox(
                  width: 64,
                  child: Column(children: [
                    FaceCircle(api: api, face: list[i].cover, size: 64),
                    const SizedBox(height: 4),
                    Text(list[i].name, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.labelMedium),
                  ]),
                ),
              ),
            ),
          ),
        ];
      case 'favorites':
        final list = loved;
        if (list == null || list.isEmpty) return const [];
        return [
          Heading(t('Favorites'), onTap: () => _open(FavoritesScreen(app: widget.app))),
          for (final n in list) FileTile(api: api, node: n, dense: true, onTap: () => openFile(context, api, list, n, onChanged: _load)),
        ];
      case 'shared':
        final list = shared;
        if (away || list == null || list.isEmpty) return const [];
        return [
          Heading(t('Shared with me'), onTap: () => _open(SharedScreen(api: api, app: widget.app))),
          for (final i in list)
            FileTile(api: api, node: Node.fromJson(i), dense: true, onTap: () => _open(SharedScreen(api: api, app: widget.app))),
        ];
      case 'recent':
        final list = recent;
        if (away || list == null || list.isEmpty) return const [];
        return [
          Heading(t('Recent'), onTap: () => _open(RecentScreen(api: api))),
          for (final e in list)
            if (e['node'] != null)
              FileTile(api: api, node: Node.fromJson(Map<String, dynamic>.from(e['node'] as Map)), dense: true, onTap: () => _open(RecentScreen(api: api))),
        ];
    }
    return const [];
  }

  @override
  Widget build(BuildContext context) => Scaffold(
        body: ListenableBuilder(
          listenable: widget.app.connection,
          builder: (context, _) {
            final away = widget.app.connection.unreachable && !widget.app.connection.connecting;
            return RefreshIndicator(
              onRefresh: () async {
                if (widget.app.connection.unreachable) await widget.app.connection.apply();
                await _load();
              },
              // Scrolled, it ends under the clock and not behind it.
              child: SafeArea(bottom: false, child: ListView(padding: EdgeInsets.only(top: 8, bottom: navRoom(context) + 110), children: [
                _TopBar(app: widget.app, monitor: monitor, onBackup: () => _open(BackupScreen(app: widget.app)), onAccount: () => widget.openTab(3)),
                if (away) ...[
                  const SizedBox(height: 8),
                  NoServerBanner(
                    message: t('Offline. Files on this phone still open.'),
                    // Back: the page fills again at once, not at the next pull.
                    onRetry: () async {
                      await widget.app.connection.apply();
                      if (!widget.app.connection.unreachable) await _load();
                    },
                    stillAway: () => widget.app.connection.unreachable,
                  ),
                ] else
                  // What is wrong with the backup is said whatever parts are chosen.
                  ListenableBuilder(listenable: monitor, builder: (_, _) => BackupLine(monitor: monitor, onTap: () => _open(BackupScreen(app: widget.app)))),
                ListenableBuilder(
                  listenable: AlarmWatch.instance,
                  builder: (_, _) => switch (AlarmWatch.instance.now) {
                    final a? when !away => AlarmCard(api: api, alarm: a, onBack: _load),
                    _ => const SizedBox.shrink(),
                  },
                ),
                ListenableBuilder(
                  listenable: ArrivalWatch.instance,
                  builder: (_, _) => switch (ArrivalWatch.instance.now) {
                    final a? when !away => ArrivalCard(app: widget.app, arrivals: a),
                    _ => const SizedBox.shrink(),
                  },
                ),
                ListenableBuilder(
                  listenable: AppUpdate.instance,
                  builder: (context, _) {
                    final v = AppUpdate.instance.version;
                    if (v == null) return const SizedBox.shrink();
                    return AppUpdateCard(
                      version: v,
                      onLater: AppUpdate.instance.later,
                      onDownload: () async {
                        if (!await AppUpdate.instance.download() && context.mounted) say(context, t('No browser opened the download.'), kind: Notice.error);
                      },
                    );
                  },
                ),
                ..._parts(away),
                // The way to what Home shows, at its end where the eye is done with it.
                Padding(
                  padding: const EdgeInsets.fromLTRB(Gap.screen, 18, Gap.screen, 0),
                  child: Center(
                    child: TextButton.icon(
                      key: const ValueKey('home-customize'),
                      onPressed: () => _open(const HomeSettingsScreen()),
                      icon: const Icon(LucideIcons.layoutDashboard, size: 18),
                      label: Text(t('Choose what Home shows')),
                    ),
                  ),
                ),
              ])),
            );
          },
        ),
      );


  // The list here is only the newest few: the report knows them all.
  int? get _photoCount {
    for (final c in (storage?['categories'] as List?) ?? const []) {
      if (c['category'] == 'images') return c['files'] as int;
    }
    return null;
  }

  void _kind(String kind, String label) => kind == 'images' ? widget.openTab(2) : _open(KindScreen(api: api, app: widget.app, type: kind, title: label));
}

/// The top of the screen. What is wanted most sits one tap away: which way the server is reached,
/// for the moment you leave the house, and how the backup is doing. The account is in the bottom bar.
class _TopBar extends StatelessWidget {
  const _TopBar({required this.app, required this.monitor, required this.onBackup, required this.onAccount});
  final App app;
  final BackupMonitor monitor;
  final VoidCallback onBackup, onAccount;

  void _switch(BuildContext context) {
    final c = app.connection;
    if (c.home == null) {
      onAccount(); // no home address yet: that is where it is entered
      return;
    }
    c.choose(home: !c.atHome);
  }

  @override
  Widget build(BuildContext context) {
    final kb = context.kb;
    return Padding(
      padding: const EdgeInsets.fromLTRB(Gap.screen, 6, 14, 0),
      child: Row(children: [
        const Logo(size: 30),
        const SizedBox(width: 10),
        Expanded(child: Text('KeptBox', maxLines: 1, style: context.type.titleLarge)),
        ListenableBuilder(
          listenable: app.connection,
          builder: (_, _) {
            final home = app.connection.atHome, coming = app.connection.connecting, away = app.connection.unreachable && !coming;
            final said = t(coming ? 'Connecting…' : away ? 'Offline' : (home ? 'Home network' : 'Remote'));
            return Tap(
              onTap: () => _switch(context),
              label: said,
              child: Container(
                padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 7),
                decoration: BoxDecoration(borderRadius: BorderRadius.circular(8), border: Border.all(color: away ? kb.danger : kb.line)),
                child: Row(mainAxisSize: MainAxisSize.min, children: [
                  Icon(away ? LucideIcons.wifiOff : (home ? LucideIcons.house : LucideIcons.globe), size: 14, color: away ? kb.danger : (home ? kb.success : kb.muted)),
                  const SizedBox(width: 6),
                  Text(said, style: context.type.labelMedium?.copyWith(color: kb.text)),
                ]),
              ),
            );
          },
        ),
        const SizedBox(width: 4),
        ListenableBuilder(listenable: monitor, builder: (_, _) => _BackupIcon(monitor: monitor, onTap: onBackup)),
      ]),
    );
  }
}

/// The backup at a glance: a mark on a cloud, and movement while it runs.
class _BackupIcon extends StatelessWidget {
  const _BackupIcon({required this.monitor, required this.onTap});
  final BackupMonitor monitor;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final kb = context.kb, last = monitor.last?.$2;
    final trouble = monitor.active && last != null && (last.failed > 0 || (last.stopped != null && last.stopped != 'paused' && !waitsForWifi(last.stopped)));
    final state = monitor.photoState, unfinished = monitor.enabled && (state == null || !state.finished);
    final IconData icon;
    final Color color;
    if (monitor.running && monitor.live!.looking) {
      (icon, color) = (LucideIcons.search, kb.muted); // only looking whether anything is new
    } else if (monitor.running) {
      (icon, color) = (LucideIcons.cloudUpload, kb.accent);
    } else if (!monitor.active) {
      (icon, color) = (LucideIcons.cloudOff, kb.faint);
    } else if (trouble) {
      (icon, color) = (LucideIcons.cloudAlert, kb.warning);
    } else if (unfinished) {
      (icon, color) = (LucideIcons.cloud, kb.muted); // the check mark is only for what is all there
    } else {
      (icon, color) = (LucideIcons.cloudCheck, kb.success);
    }
    return Tap(
      onTap: onTap,
      label: t('Backup'),
      child: SizedBox(
        width: 42,
        height: 42,
        child: Stack(alignment: Alignment.center, children: [
          if (monitor.running) SizedBox(width: 34, height: 34, child: CircularProgressIndicator(strokeWidth: 2, value: monitor.live!.looking ? monitor.live!.lookedPart : monitor.live!.fraction, color: kb.accent, backgroundColor: kb.raised)),
          Icon(icon, size: monitor.running ? 16 : 22, color: color),
        ]),
      ),
    );
  }
}

/// How much room is left, first of all: it is your own disk, and nobody else watches it.
class _Space extends StatelessWidget {
  const _Space({required this.report});
  final Map<String, dynamic> report;

  @override
  Widget build(BuildContext context) {
    final kb = context.kb;
    final rows = [
      for (final k in _kinds)
        for (final c in report['categories'] as List)
          if (c['category'] == k.$1 && (c['bytes'] as int) > 0) (c['bytes'] as int, kindColor(k.$3)),
    ];
    final used = (report['categories'] as List).fold<int>(0, (sum, c) => sum + (c['bytes'] as int));
    final free = report['free_bytes'] as int?, total = report['total_bytes'] as int?;
    final whole = total ?? used;
    final low = free != null && total != null && total > 0 && free / total < .1;
    // What else is on that disk: the server often shares it with other things. Without it the bar
    // looks nearly empty on a half full disk.
    // Not with a share (quota): its total is no disk, and when the disk has less room than the share
    // the difference would be drawn as something else on it.
    final quota = report['quota'] == true, byDisk = report['limited_by_disk'] == true;
    final other = !quota && free != null && total != null ? (total - free - used).clamp(0, total) : 0;
    return Padding(
      padding: const EdgeInsets.fromLTRB(Gap.screen, 18, Gap.screen, 6),
      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
        Row(crossAxisAlignment: CrossAxisAlignment.baseline, textBaseline: TextBaseline.alphabetic, children: [
          Text(free == null ? formatSize(used) : formatSize(free), style: context.type.displaySmall?.copyWith(color: low ? kb.danger : null)),
          const SizedBox(width: 8),
          Expanded(child: Text(free == null ? t('used') : t('free of {size}', {'size': formatSize(total ?? 0)}), maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodyMedium?.copyWith(color: kb.muted))),
        ]),
        const SizedBox(height: 10),
        ClipRRect(
          borderRadius: BorderRadius.circular(3),
          child: SizedBox(
            height: 6,
            child: ColoredBox(
              color: kb.raised,
              child: whole <= 0
                  ? const SizedBox.expand()
                  : LayoutBuilder(
                      builder: (_, box) => Row(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
                        for (final r in rows) SizedBox(width: (box.maxWidth * r.$1 / whole).clamp(min(2.0, box.maxWidth), box.maxWidth), child: ColoredBox(color: r.$2)),
                        if (other > 0) SizedBox(width: (box.maxWidth * other / whole).clamp(0, box.maxWidth), child: ColoredBox(color: kb.faint)),
                      ]),
                    ),
            ),
          ),
        ),
        if (byDisk) ...[
          const SizedBox(height: 6),
          Text(t('The server’s disk has less room left than your share.'), style: context.type.bodySmall?.copyWith(color: kb.muted)),
        ],
      ]),
    );
  }
}

IconData waitIcon(Why why) => switch (why) {
      Why.charger => LucideIcons.plugZap,
      Why.battery || Why.saver => LucideIcons.batteryLow,
      Why.wifi || Why.data => LucideIcons.wifiOff,
      Why.hot => LucideIcons.thermometerSun,
      Why.server => LucideIcons.serverOff,
      Why.full || Why.quota || Why.limit || Why.away => LucideIcons.hardDrive,
      Why.vault => LucideIcons.lock,
      Why.time => LucideIcons.clock,
      Why.soon => LucideIcons.hourglass,
      Why.signedOut || Why.permission || Why.unreadable || Why.unshared || Why.other => LucideIcons.triangleAlert,
    };

/// A short line about the backup, and only when there is something to say. A backup that works
/// needs no room on this page; it is in the account settings.
class BackupLine extends StatelessWidget {
  const BackupLine({super.key, required this.monitor, required this.onTap, this.always = false, this.trouble = false});
  final BackupMonitor monitor;
  final VoidCallback onTap;
  final bool always; // on the backup page itself
  final bool trouble; // only what needs a look, or is going on: the page's cards say the rest themselves

  @override
  Widget build(BuildContext context) {
    final kb = context.kb, live = monitor.live, last = monitor.last, stopped = last?.$2.stopped, wait = monitor.wait;
    String? title, detail;
    var icon = LucideIcons.arrowUp;
    var color = kb.accent;
    if (live != null && live.looking && !always) return const SizedBox.shrink(); // the icon at the top turns; words on Home at every opening were a worry (the owner, 2026-12-23)
    if (live != null && live.looking) {
      // Where it looks and how far, photos or a folder: a ring alone over thousands of files looked frozen (K1701).
      title = lookingText(live);
      detail = live.away ? waitText(const Wait(Why.server)) : (live.where == null ? null : lookingDetail(live));
      if (live.away) (icon, color) = (waitIcon(Why.server), kb.warning);
    } else if (live != null) {
      title = t('Backing up {done} of {total}', {'done': formatCount(live.done), 'total': formatCount(live.total)});
      detail = live.away ? waitText(const Wait(Why.server)) : (live.speed > 0 ? '${formatSize(live.speed.round())}/s' : null);
      if (live.away) (icon, color) = (waitIcon(Why.server), kb.warning);
    } else if (wait != null && stopped != null && stopped != 'paused') {
      title = waitText(wait);
      (icon, color) = (waitIcon(wait.why), kb.warning);
    } else if (monitor.active && (last?.$2.failed ?? 0) > 0) {
      // Never "all backed up" when something did not go: that is the one lie a backup must not tell.
      title = t('{n} files could not be sent. They go again on the next run.', {'n': last!.$2.failed});
      (icon, color) = (LucideIcons.triangleAlert, kb.warning);
    } else if (always && monitor.foldersNever > 0 && live == null) {
      // A folder that never finished is not backed up, whatever the photos say (K1601).
      // Also one whose last run stopped before the end: "all backed up" after a Stop was untrue (K1702).
      title = monitor.foldersBehind.length == 1 ? t('“{name}” is not fully backed up yet', {'name': monitor.foldersBehind.single}) : t('{n} folders not backed up yet', {'n': monitor.foldersNever});
      (icon, color) = (LucideIcons.folderClock, kb.warning);
    } else if (monitor.enabled && monitor.photoState != null && monitor.photoState!.paused) {
      // Whoever stopped it knows, and goes on when they like: nothing on Home (the owner, 2026-12-08). On the
      // backup page and among the transfers it says so, with the way on.
      if (always) title = t('Stopped. {n} still to go.', {'n': formatCount(monitor.photoState!.left)});
      (icon, color) = (LucideIcons.pause, kb.warning);
    } else if (monitor.enabled && monitor.photoState != null && (monitor.photoState!.open || monitor.photoState!.left > 0)) {
      // Android ended it, or there was no connection: the next check goes on from there.
      title = waitText(wait ?? Wait(Why.soon, left: monitor.photoState!.left));
      (icon, color) = (waitIcon(wait?.why ?? Why.soon), kb.warning);
    } else if (always && monitor.enabled && monitor.noneChosen && monitor.folders == 0) {
      title = t('No album chosen, so nothing goes');
      (icon, color) = (LucideIcons.images, kb.warning);
    } else if (always && monitor.enabled && monitor.photoState == null) {
      // Never "all backed up" for what never looked; and what holds it, where something does.
      final held = wait != null && wait.why != Why.soon && wait.why != Why.time;
      title = [t('Not backed up yet'), if (wait != null && wait.why != Why.soon) waitText(wait)].join(' · ');
      (icon, color) = held ? (waitIcon(wait.why), kb.warning) : (LucideIcons.clock, kb.muted);
    } else if (always && monitor.enabled && monitor.timed) {
      // Photos taken since wait for their time: "all backed up" would not be true.
      title = [last == null ? t('Not backed up yet') : t('Last backup {when}', {'when': timeAgo(last.$1)}), if (wait != null) waitText(wait)].join(' · ');
      (icon, color) = (LucideIcons.clock, kb.muted);
    } else if (always) {
      title = monitor.active ? t('All backed up') : t('Backup is off');
      detail = monitor.active && last != null ? timeAgo(last.$1) : null;
      (icon, color) = monitor.active ? (LucideIcons.check, kb.success) : (LucideIcons.cloudOff, kb.muted);
    }
    if (title == null || (trouble && live == null && color != kb.warning)) return const SizedBox();
    final looking = live != null && live.looking;
    return Tap(
      onTap: onTap,
      child: Column(children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(Gap.screen, 10, Gap.screen, 10),
          child: Row(children: [
            // Looking takes a while with no count to show: a ring turns around the arrow on the backup
            // page. On Home only the cloud at the top turns: one turning thing is enough (the owner, 2026-11-12).
            if (live != null && live.looking && always)
              SizedBox.square(
                dimension: 18,
                child: Stack(alignment: Alignment.center, children: [
                  CircularProgressIndicator(strokeWidth: 1.6, value: live.lookedPart, color: color, backgroundColor: kb.raised),
                  Icon(icon, size: 10, color: color),
                ]),
              )
            else
              Icon(icon, size: 16, color: color),
            const SizedBox(width: 10),
            // While looking, how far goes on a line of its own under where: on one line both were cut (K1701).
            Expanded(
              child: looking && detail != null
                  ? Column(crossAxisAlignment: CrossAxisAlignment.start, mainAxisSize: MainAxisSize.min, children: [
                      Text(title, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodyMedium),
                      Text(detail, key: const ValueKey('looking-detail'), maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodySmall?.copyWith(color: kb.muted)),
                    ])
                  : Text(title, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodyMedium),
            ),
            if (detail != null && !looking) Text(detail, style: context.type.bodySmall),
          ]),
        ),
        // A bar under it while it looks too, on the backup page: it moves, so it is not frozen.
        if (live != null && (!looking || always)) Padding(padding: const EdgeInsets.symmetric(horizontal: Gap.screen), child: LinearProgressIndicator(value: looking ? live.lookedPart : live.fraction, minHeight: 2)),
      ]),
    );
  }
}

String timeAgo(DateTime when) {
  final d = DateTime.now().difference(when);
  if (d.inMinutes < 1) return t('just now');
  if (d.inHours < 1) return t('{n} min ago', {'n': d.inMinutes});
  if (d.inDays < 1) return t('{n} h ago', {'n': d.inHours});
  return t('{n} days ago', {'n': d.inDays});
}

/// The newest pictures, edge to edge: the first thing you see is your own life, not a chart.
class _Mosaic extends StatelessWidget {
  const _Mosaic({super.key, required this.api, required this.photos, required this.onOpen, required this.onAll, this.count});
  final Api api;
  final List<Node> photos;
  final int? count; // all there are, of which [photos] is the start
  final void Function(Node) onOpen;
  final VoidCallback onAll;

  Widget _tile(BuildContext context, int i, {String? over}) => Tap(
        onTap: over == null ? () => onOpen(photos[i]) : onAll,
        inkOnTop: true,
        child: Stack(fit: StackFit.expand, children: [
          Preview(api: api, node: photos[i], fill: true, radius: 0),
          if (over != null) ColoredBox(color: Colors.black54, child: Center(child: Text(over, style: context.type.titleLarge?.copyWith(color: Colors.white)))),
        ]),
      );

  @override
  Widget build(BuildContext context) {
    final side = (MediaQuery.sizeOf(context).width - 2 * Gap.screen - 8) / 3;
    // Without the report there is no telling how many: the few remembered would be the wrong number.
    final more = (count ?? 3) - 3;
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: Gap.screen),
      child: SizedBox(
        height: side,
        child: Row(children: [
          for (var i = 0; i < 3; i++) ...[
            if (i > 0) const SizedBox(width: 4),
            Expanded(child: i < photos.length ? ClipRRect(borderRadius: BorderRadius.circular(6.4), child: _tile(context, i, over: i == 2 && more > 0 ? '+${shortCount(more)}' : null)) : const SizedBox()),
          ],
        ]),
      ),
    );
  }
}

class _Half extends StatelessWidget {
  const _Half({required this.icon, required this.color, required this.label, required this.detail, required this.onTap, this.dim = false});
  final IconData icon;
  final Color color;
  final String label, detail;
  final bool dim; // it does not work now, and says so instead of failing
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) => Tap(
        onTap: dim ? () => say(context, t('This needs a connection to your server.'), kind: Notice.warning) : onTap,
        inkOnTop: true,
        borderRadius: BorderRadius.circular(12),
        label: label,
        child: Opacity(
          opacity: dim ? .45 : 1,
          child: Container(
          height: 62,
          padding: const EdgeInsets.symmetric(horizontal: 12),
          decoration: BoxDecoration(color: context.kb.surface, borderRadius: BorderRadius.circular(12), border: Border.all(color: context.kb.line)),
          child: Row(children: [
            Icon(icon, size: 20, color: color),
            const SizedBox(width: 10),
            Expanded(
              child: Column(mainAxisAlignment: MainAxisAlignment.center, crossAxisAlignment: CrossAxisAlignment.start, children: [
                Text(label, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodyMedium?.copyWith(fontWeight: FontWeight.w500)),
                if (detail.isNotEmpty) Text(detail, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodySmall),
              ]),
            ),
          ]),
          ),
        ),
      );
}

/// What is on the server by kind. It is the way in and the storage report at once: the line
/// under each says how much of the space it takes.
class _Shelves extends StatelessWidget {
  const _Shelves({required this.report, required this.onKind});
  final Map<String, dynamic> report;
  final void Function(String kind, String label) onKind;

  @override
  Widget build(BuildContext context) {
    final byKind = {for (final c in report['categories'] as List) c['category'] as String: c};
    final total = byKind.values.fold<int>(0, (sum, c) => sum + (c['bytes'] as int));
    return Column(children: [
      for (final k in _kinds)
        if (byKind[k.$1] != null)
          _Shelf(
            icon: kindIcon(k.$3),
            color: kindColor(k.$3),
            label: t(k.$2),
            detail: t('{n} files', {'n': byKind[k.$1]['files']}),
            size: byKind[k.$1]['bytes'],
            share: total == 0 ? 0 : byKind[k.$1]['bytes'] / total,
            onTap: () => onKind(k.$1, t(k.$2)),
          ),
    ]);
  }
}

class _Shelf extends StatelessWidget {
  const _Shelf({required this.icon, required this.color, required this.label, required this.detail, required this.onTap, this.size, this.share});
  final IconData icon;
  final Color color;
  final String label, detail;
  final int? size;
  final double? share;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) => Tap(
        onTap: onTap,
        child: Padding(
          padding: const EdgeInsets.fromLTRB(Gap.screen, 11, Gap.screen, 11),
          child: Row(children: [
            Icon(icon, size: 20, color: color),
            const SizedBox(width: 14),
            Expanded(
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                Row(children: [
                  Expanded(child: Text(label, style: context.type.bodyLarge?.copyWith(fontWeight: FontWeight.w500))),
                  Text(size == null ? detail : formatSize(size!), style: context.type.bodySmall?.copyWith(fontFeatures: const [FontFeature.tabularFigures()])),
                ]),
                if (share != null) ...[
                  const SizedBox(height: 7),
                  ClipRRect(
                    borderRadius: BorderRadius.circular(2),
                    child: LayoutBuilder(
                      builder: (_, box) => ColoredBox(
                        color: context.kb.raised,
                        child: Align(
                          alignment: AlignmentDirectional.centerStart,
                          child: Container(width: (box.maxWidth * share!).clamp(min(3.0, box.maxWidth), box.maxWidth), height: 4, color: color),
                        ),
                      ),
                    ),
                  ),
                ],
              ]),
            ),
          ]),
        ),
      );
}
