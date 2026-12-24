import 'dart:async';

import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../api.dart';
import '../audio.dart';
import '../i18n.dart';
import '../songs.dart';
import '../transfers.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'files.dart' show NoServerBanner;
import 'sections.dart' show ExcludedFoldersScreen, KindScreen;
import 'shell.dart';
import 'viewer.dart';

/// Music (ADR 0077): every song of the account by song, album, artist and folder, as the files say of themselves. The
/// owner chose this drawing (2026-12-23): entered from Home, with no tab of its own.
class MusicScreen extends StatefulWidget {
  const MusicScreen({super.key, required this.app});
  final App app;
  @override
  State<MusicScreen> createState() => _MusicScreenState();
}

class _MusicScreenState extends State<MusicScreen> {
  final library = SongLibrary.instance;
  final pages = PageController(), lists = [for (var i = 0; i < 4; i++) ScrollController()], words = TextEditingController();
  int at = 0;
  bool searching = false;

  // What is shown, worked out again only when the songs, the words or the order change.
  (List<Node>?, String, String)? _of;
  List<Node> songs = const [];
  List<List<SongGroup>> groups = const [[], [], []];

  @override
  void initState() {
    super.initState();
    library.addListener(_changed);
    Transfers.instance.arrived.addListener(_soon);
    KindScreen.excludedChanged.addListener(_load);
    unawaited(_load());
  }

  @override
  void dispose() {
    library.removeListener(_changed);
    Transfers.instance.arrived.removeListener(_soon);
    soon?.cancel();
    KindScreen.excludedChanged.removeListener(_load);
    pages.dispose();
    words.dispose();
    for (final l in lists) {
      l.dispose();
    }
    super.dispose();
  }

  // Files come in one after another while a backup runs: the list is asked for again once they rest.
  Timer? soon;
  void _soon() {
    soon?.cancel();
    soon = Timer(const Duration(seconds: 3), _load);
  }

  Future<void> _load() => library.load(widget.app.api);
  void _changed() => setState(() {});

  void _work() {
    final now = (library.songs, words.text, library.sort);
    if (_of == now) return;
    _of = now;
    songs = SongLibrary.pick(library.songs ?? const [], words.text, library.sort);
    groups = [for (final made in [SongLibrary.albumsOf(songs), SongLibrary.artistsOf(songs), SongLibrary.foldersOf(songs)]) SongLibrary.arranged(made, library.sort)];
  }

  void _go(int part) => pages.animateToPage(part, duration: const Duration(milliseconds: 260), curve: Curves.easeOutCubic);

  void _search(bool on) => setState(() {
        searching = on;
        if (!on) words.clear();
      });

  @override
  Widget build(BuildContext context) {
    _work();
    final parts = [t('Songs'), t('Albums'), t('Artists'), t('Folders')];
    return PopScope(
      canPop: !searching,
      onPopInvokedWithResult: (popped, _) => popped ? null : _search(false),
      child: Scaffold(
        appBar: AppBar(
          title: searching
              ? TextField(
                  controller: words,
                  autofocus: true,
                  textInputAction: TextInputAction.search,
                  decoration: InputDecoration(hintText: t('Song, artist or album'), border: InputBorder.none, enabledBorder: InputBorder.none, focusedBorder: InputBorder.none, filled: false),
                  onChanged: (_) => setState(() {}),
                )
              : Text(t('Music')),
          actions: [
            if (searching)
              IconButton(tooltip: t('Close search'), icon: const Icon(LucideIcons.x, size: 21), onPressed: () => _search(false))
            else
              IconButton(tooltip: t('Search'), icon: const Icon(LucideIcons.search, size: 21), onPressed: () => _search(true)),
            PopupMenuButton<String>(
              popUpAnimationStyle: quickMenu,
              tooltip: t('Sort'),
              icon: const Icon(LucideIcons.arrowDownUp, size: 21),
              onSelected: library.order,
              itemBuilder: (c) => [
                for (final (key, icon, label) in [
                  ('title', LucideIcons.arrowDownAZ, t('By name')),
                  ('artist', LucideIcons.micVocal, t('By artist')),
                  ('album', LucideIcons.disc3, t('By album')),
                  ('new', LucideIcons.calendarClock, t('Newest first')),
                ])
                  PopupMenuItem(
                    value: key,
                    child: Row(children: [
                      Icon(icon, size: 20, color: library.sort == key ? c.kb.accent : c.kb.icon),
                      const SizedBox(width: 14),
                      Expanded(child: Text(label, style: library.sort == key ? TextStyle(color: c.kb.ink) : null)),
                    ]),
                  ),
              ],
            ),
            const SizedBox(width: 6),
          ],
        ),
        body: Stack(children: [
          Column(children: [
            if (library.stale && library.songs != null) NoServerBanner(message: t('Offline. Your music from last time.'), onRetry: _load, stillAway: () => library.stale),
            SizedBox(
              height: 48,
              child: ListView(
                scrollDirection: Axis.horizontal,
                padding: const EdgeInsets.symmetric(horizontal: Gap.screen),
                children: [
                  for (final (i, name) in parts.indexed)
                    Padding(
                      padding: const EdgeInsetsDirectional.only(end: 8),
                      child: Center(child: ChoiceChip(key: ValueKey('music-part-$i'), showCheckmark: false, label: Text(name), selected: at == i, onSelected: (_) => _go(i))),
                    ),
                ],
              ),
            ),
            Expanded(child: _body()),
          ]),
          const Positioned(left: 0, right: 0, bottom: 0, child: LonePlayer()),
        ]),
      ),
    );
  }

  Widget _body() {
    final all = library.songs;
    if (all == null) {
      if (library.failed case final e?) {
        return Empty(icon: LucideIcons.cloudOff, title: t('Your music could not be loaded'), body: e is ApiError ? e.message : null, action: FilledButton(onPressed: _load, child: Text(t('Try again'))));
      }
      return ListView(physics: const NeverScrollableScrollPhysics(), padding: const EdgeInsets.all(Gap.screen), children: [for (var i = 0; i < 9; i++) const Padding(padding: EdgeInsets.only(bottom: 12), child: Skeleton(height: 52, radius: 12))]);
    }
    if (all.isEmpty && !library.loading) {
      return Empty(
        icon: LucideIcons.music,
        title: t('No music yet'),
        body: t('Songs in your files are shown here, by album and artist.'),
        action: TextButton(onPressed: _folders, child: Text(t('Choose folders'))),
      );
    }
    if (songs.isEmpty && words.text.trim().isNotEmpty) return Empty(icon: LucideIcons.searchX, title: t('Nothing found'));
    return InnerPages(
      controller: pages,
      onTurned: (i) => setState(() => at = i),
      children: [
        SongList(api: widget.app.api, songs: songs, controller: lists[0], loading: library.loading, onRefresh: _load, labelAt: _letter),
        _covers(0),
        _covers(1),
        _folderList(),
      ],
    );
  }

  String _letter(double fraction) {
    if (songs.isEmpty) return '';
    final s = songs[(fraction * (songs.length - 1)).round()];
    final said = switch (library.sort) { 'artist' => s.songArtist, 'album' => s.songAlbum, 'new' => '', _ => s.songTitle };
    return said.isEmpty ? '' : said.characters.first.toUpperCase();
  }

  void _open(SongGroup g, IconData icon) => Navigator.push(context, MaterialPageRoute<void>(builder: (_) => SongGroupScreen(app: widget.app, group: g, icon: icon)));
  void _folders() => Navigator.push(context, MaterialPageRoute<void>(builder: (_) => ExcludedFoldersScreen(app: widget.app, type: 'audio', title: t('Music'))));

  Widget _covers(int part) {
    final width = MediaQuery.sizeOf(context).width, columns = width > 1000 ? 6 : width > 700 ? 4 : 2, list = groups[part];
    final icon = part == 0 ? LucideIcons.disc3 : LucideIcons.micVocal;
    return RefreshIndicator(
      onRefresh: _load,
      child: GridView.builder(
        key: PageStorageKey('music-covers-$part'),
        controller: lists[part + 1],
        physics: const AlwaysScrollableScrollPhysics(),
        padding: EdgeInsets.fromLTRB(Gap.screen, 6, Gap.screen, navRoom(context) + 90),
        gridDelegate: SliverGridDelegateWithFixedCrossAxisCount(
          crossAxisCount: columns,
          mainAxisSpacing: 14,
          crossAxisSpacing: 14,
          mainAxisExtent: (width - 2 * Gap.screen - (columns - 1) * 14) / columns + 10 + MediaQuery.textScalerOf(context).scale(44),
        ),
        itemCount: list.length,
        itemBuilder: (_, i) {
          final g = list[i];
          return Tap(
            onTap: () => _open(g, icon),
            borderRadius: BorderRadius.circular(16),
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
              Expanded(child: SongCover(api: widget.app.api, node: g.cover, icon: icon, radius: 16)),
              const SizedBox(height: 7),
              Text(g.name, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.titleSmall),
              Text(g.line, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodySmall),
            ]),
          );
        },
      ),
    );
  }

  Widget _folderList() => RefreshIndicator(
        onRefresh: _load,
        child: ListView.builder(
          key: const PageStorageKey('music-folders'),
          controller: lists[3],
          physics: const AlwaysScrollableScrollPhysics(),
          padding: EdgeInsets.fromLTRB(0, 4, 0, navRoom(context) + 90),
          itemCount: groups[2].length + 1,
          itemBuilder: (_, i) {
            // Recordings and the like can be left out of Music: said where the folders are.
            if (i == groups[2].length) {
              return Padding(
                padding: const EdgeInsets.fromLTRB(Gap.screen, 10, Gap.screen, 0),
                child: Align(alignment: AlignmentDirectional.centerStart, child: TextButton.icon(onPressed: _folders, icon: const Icon(LucideIcons.folderCog, size: 18), label: Text(t('Choose folders')))),
              );
            }
            final g = groups[2][i];
            return ListTile(
              contentPadding: const EdgeInsets.symmetric(horizontal: Gap.screen),
              leading: const Glyph(Kind.folder, size: 40),
              title: Text(g.name.isEmpty ? t('My files') : g.name, maxLines: 1, overflow: TextOverflow.ellipsis),
              subtitle: Text(g.line),
              onTap: () => _open(g, LucideIcons.folder),
            );
          },
        ),
      );
}

/// A song's picture, or a note on a quiet ground for a file with none.
class SongCover extends StatelessWidget {
  const SongCover({super.key, required this.api, required this.node, this.size, this.radius = 10, this.icon = LucideIcons.music});
  final Api? api;
  final Node? node;
  final double? size; // none: the room it is given
  final double radius;
  final IconData icon;

  @override
  Widget build(BuildContext context) {
    final kb = context.kb;
    final none = LayoutBuilder(
      builder: (_, box) => ColoredBox(color: kb.raised, child: Center(child: Icon(icon, size: (box.biggest.shortestSide * .42).clamp(16.0, 96.0), color: kb.faint))),
    );
    final n = node, api = this.api;
    return SizedBox(
      width: size,
      height: size,
      child: ClipRRect(
        borderRadius: BorderRadius.circular(radius),
        child: SizedBox.expand(
          child: n == null || api == null || !(n.song?.cover ?? false)
              ? none
              : LayoutBuilder(
                  builder: (_, box) => Image(
                    image: gridImage(api, n, context, box.maxWidth),
                    fit: BoxFit.cover,
                    gaplessPlayback: true,
                    excludeFromSemantics: true,
                    frameBuilder: (_, child, frame, sync) => sync ? child : AnimatedOpacity(opacity: frame == null ? 0 : 1, duration: const Duration(milliseconds: 220), child: child),
                    errorBuilder: (_, _, _) {
                      forgetThumbnail(api, n, gridPixels);
                      return none;
                    },
                  ),
                ),
        ),
      ),
    );
  }
}

/// What is done with a song from its three dots: a file's own sheet.
Future<void> songMenu(BuildContext context, Api api, Node song) => ViewerBar(
      api: api,
      node: song,
      changed: () => SongLibrary.instance.load(api),
      onTrashed: () {
        SongLibrary.instance.without(song.id);
        final music = Music.instance;
        music.remove(music.queue.indexWhere((s) => s.id == song.id));
        return () => SongLibrary.instance.load(api); // it stayed
      },
    ).menu(context, onBar: const {});

/// Songs one under another, with Play and Shuffle above them; [head] before those, on the page of an album.
class SongList extends StatelessWidget {
  const SongList({super.key, required this.api, required this.songs, this.controller, this.head, this.numbered = false, this.loading = false, this.onRefresh, this.labelAt});
  final Api api;
  final List<Node> songs;
  final ScrollController? controller;
  final Widget? head;
  final bool numbered; // an album: the number on the record, and who plays instead of the album
  final bool loading;
  final Future<void> Function()? onRefresh;
  final String Function(double fraction)? labelAt;

  @override
  Widget build(BuildContext context) {
    final scale = MediaQuery.textScalerOf(context).scale(1).clamp(1.0, 2.0);
    final list = CustomScrollView(
      key: head == null ? const PageStorageKey('music-songs') : null,
      controller: controller,
      physics: const AlwaysScrollableScrollPhysics(),
      slivers: [
        if (head != null) SliverToBoxAdapter(child: head),
        SliverToBoxAdapter(
          child: Padding(
            padding: const EdgeInsets.fromLTRB(Gap.screen, 6, Gap.screen, 8),
            child: Row(children: [
              FilledButton.icon(onPressed: songs.isEmpty ? null : () => playSongs(context, api, songs, null, shuffle: false), icon: const Icon(LucideIcons.play, size: 18), label: Text(t('Play'))),
              const SizedBox(width: 8),
              OutlinedButton.icon(onPressed: songs.isEmpty ? null : () => playSongs(context, api, songs, null, shuffle: true), icon: const Icon(LucideIcons.shuffle, size: 18), label: Text(t('Shuffle'))),
              const SizedBox(width: 10),
              Expanded(
                child: Row(mainAxisAlignment: MainAxisAlignment.end, children: [
                  if (loading) const Padding(padding: EdgeInsetsDirectional.only(end: 8), child: SizedBox.square(dimension: 13, child: CircularProgressIndicator(strokeWidth: 2))),
                  if (head == null) Flexible(child: Text(songCount(songs.length), maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodySmall)),
                ]),
              ),
            ]),
          ),
        ),
        ListenableBuilder(
          listenable: Music.instance,
          builder: (context, _) {
            final plays = Music.instance.shown?.id;
            return SliverFixedExtentList.builder(
              itemExtent: 64 * (1 + (scale - 1) * .7),
              itemCount: songs.length,
              itemBuilder: (_, i) => _row(context, songs[i], songs[i].id == plays),
            );
          },
        ),
        SliverToBoxAdapter(child: SizedBox(height: navRoom(context) + 90)),
      ],
    );
    final refreshed = onRefresh == null ? list : RefreshIndicator(onRefresh: onRefresh!, child: list);
    if (labelAt == null || controller == null || songs.length < 60) return refreshed;
    return Stack(children: [refreshed, Positioned.fill(bottom: navRoom(context), child: DateRail(controller: controller!, labelAt: labelAt!))]);
  }

  Widget _row(BuildContext context, Node s, bool plays) {
    final kb = context.kb, below = numbered ? s.songArtist : s.songLine, track = s.song?.track ?? 0;
    return InkWell(
      onTap: () => openFile(context, api, songs, s),
      onLongPress: () => songMenu(context, api, s),
      child: Padding(
        padding: const EdgeInsetsDirectional.only(start: Gap.screen, end: 6),
        child: Row(children: [
          if (numbered)
            SizedBox(width: 30, child: Text(track > 0 ? '$track' : '·', textAlign: TextAlign.center, style: context.type.bodyMedium?.copyWith(color: kb.muted, fontFeatures: const [FontFeature.tabularFigures()])))
          else
            SongCover(api: api, node: s, size: 48),
          const SizedBox(width: 12),
          Expanded(
            child: Column(mainAxisAlignment: MainAxisAlignment.center, crossAxisAlignment: CrossAxisAlignment.start, children: [
              Text(s.songTitle, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodyLarge?.copyWith(fontWeight: FontWeight.w500, color: plays ? kb.ink : null)),
              if (below.isNotEmpty) Text(below, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodySmall),
            ]),
          ),
          if (plays) Icon(LucideIcons.audioLines, key: const ValueKey('song-plays'), size: 20, color: kb.accent, semanticLabel: t('Playing now')),
          IconButton(tooltip: t('More actions'), icon: Icon(LucideIcons.ellipsisVertical, size: 19, color: kb.muted), onPressed: () => songMenu(context, api, s)),
        ]),
      ),
    );
  }
}

/// The songs of one album, artist or folder.
class SongGroupScreen extends StatelessWidget {
  const SongGroupScreen({super.key, required this.app, required this.group, required this.icon});
  final App app;
  final SongGroup group;
  final IconData icon;

  @override
  Widget build(BuildContext context) => Scaffold(
        appBar: AppBar(),
        body: Stack(children: [
          ListenableBuilder(
            listenable: SongLibrary.instance,
            builder: (context, _) {
              // One gone to the trash from here is gone here too.
              final there = {for (final s in SongLibrary.instance.songs ?? group.songs) s.id};
              final songs = [for (final s in group.songs) if (there.contains(s.id)) s];
              final album = icon == LucideIcons.disc3, count = songCount(songs.length);
              return SongList(
                api: app.api,
                songs: songs,
                numbered: album && songs.any((s) => (s.song?.track ?? 0) > 0),
                head: Padding(
                  padding: const EdgeInsets.fromLTRB(Gap.screen, 0, Gap.screen, 10),
                  child: Row(children: [
                    SongCover(api: app.api, node: group.cover, size: 116, radius: 16, icon: icon),
                    const SizedBox(width: 16),
                    Expanded(
                      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                        Text(group.name.isEmpty ? t('My files') : group.name, maxLines: 3, overflow: TextOverflow.ellipsis, style: context.type.headlineSmall),
                        if (album && group.line.isNotEmpty) Padding(padding: const EdgeInsets.only(top: 3), child: Text(group.line, maxLines: 2, overflow: TextOverflow.ellipsis, style: context.type.bodyMedium)),
                        const SizedBox(height: 3),
                        Text(album && group.year > 0 ? '$count · ${group.year}' : count, style: context.type.bodySmall),
                      ]),
                    ),
                  ]),
                ),
              );
            },
          ),
          const Positioned(left: 0, right: 0, bottom: 0, child: LonePlayer()),
        ]),
      );
}
