import 'dart:async';
import 'dart:math';

import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../api.dart';
import '../audio.dart';
import '../favorites.dart';
import '../i18n.dart';
import '../music_layout.dart';
import '../network_wait.dart' show unreachable;
import '../song_plays.dart';
import '../songs.dart';
import '../transfers.dart';
import '../ui/equalizer.dart';
import '../ui/theme.dart';
import '../ui/vinyl.dart';
import '../ui/widgets.dart';
import 'files.dart' show ViewChoice, ViewMenu, notHere, pulled;
import 'albums.dart' show albumsChanged, albumsGoing, newAlbum;
import 'music_settings.dart';
import 'sections.dart' show ExcludedFoldersScreen, KindScreen;
import 'shell.dart';
import 'song_albums.dart';
import 'song_head.dart';
import 'song_select.dart';
import 'song_shelves.dart';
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
  final selection = SongSelection();
  int at = 0;
  bool searching = false, pinching = false;
  // Albums and artists: a grid of any size or a list, as My files has it (the owner, 2026-12-24).
  late final view = ViewChoice('music-grid', grid: true, columns: 0, onChange: () {
    if (mounted) setState(() {});
  });

  // What is shown, worked out again only when the songs, the words or the order change.
  (List<Node>?, String, String)? _of;
  List<Node> songs = const [];
  List<List<SongGroup>> groups = const [[], [], []];
  List<ServerAlbum> own = const []; // albums people made, before those the files name

  @override
  void initState() {
    super.initState();
    library.addListener(_changed);
    Transfers.instance.arrived.addListener(_soon);
    KindScreen.excludedChanged.addListener(_load);
    albumsChanged.addListener(_own);
    albumsGoing.addListener(_changed);
    unawaited(MusicLayout.instance.load());
    unawaited(view.load());
    unawaited(_load());
  }

  @override
  void dispose() {
    library.removeListener(_changed);
    Transfers.instance.arrived.removeListener(_soon);
    soon?.cancel();
    KindScreen.excludedChanged.removeListener(_load);
    albumsChanged.removeListener(_own);
    albumsGoing.removeListener(_changed);
    selection.dispose();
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
  Future<void> _pulled() => pulled(context, _load, () => library.stale);
  Future<void> _own() => library.loadOwn(widget.app.api);
  void _changed() => setState(() {});

  Future<void> _newAlbum() async {
    final made = await newAlbum(context, widget.app, music: true);
    if (made != null && mounted) _openOwn(made);
  }

  void _openOwn(ServerAlbum a) => Navigator.push(context, MaterialPageRoute<void>(builder: (_) => SongAlbumScreen(app: widget.app, album: a)));

  void _work() {
    final wanted = plain(words.text).split(' ').where((w) => w.isNotEmpty);
    own = [for (final a in library.own) if (!albumsGoing.value.contains(a.id) && wanted.every(plain(a.name).contains)) a];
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
      child: SelectingSongs(
        app: widget.app,
        selection: selection,
        all: () => songs,
        bar: AppBar(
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
            if (at == 0 && !searching)
              IconButton(
                key: const ValueKey('music-customize'),
                tooltip: t('Choose what Music shows'),
                icon: const Icon(LucideIcons.slidersHorizontal, size: 21),
                onPressed: () => Navigator.push(context, MaterialPageRoute<void>(builder: (_) => const MusicSettingsScreen())),
              ),
            if (at == 1 || at == 2) ViewMenu(view: view),
            if (at == 1 && !searching) IconButton(key: const ValueKey('music-new-album'), tooltip: t('New album'), icon: const Icon(LucideIcons.plus, size: 23), onPressed: _newAlbum),
            const SizedBox(width: 6),
          ],
        ),
        body: Stack(children: [
          Column(children: [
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
        if (unreachable(e)) return notHere(LucideIcons.music);
        return Empty(icon: LucideIcons.music, title: t('Your music could not be loaded'), body: e is ApiError ? e.message : null, action: FilledButton(onPressed: _load, child: Text(t('Try again'))));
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
    if (songs.isEmpty && own.isEmpty && words.text.trim().isNotEmpty) return Empty(icon: LucideIcons.searchX, title: t('Nothing found'));
    return InnerPages(
      controller: pages,
      still: pinching,
      onTurned: (i) => setState(() {
        at = i;
        selection.clear();
      }),
      children: [
        SongList(
          api: widget.app.api,
          songs: songs,
          selection: selection,
          controller: lists[0],
          loading: library.loading,
          onRefresh: _pulled,
          labelAt: _letter,
          above: words.text.trim().isEmpty ? SongShelves(app: widget.app, songs: library.songs ?? const [], own: own, groups: groups, onPart: _go, onGroup: (g, part) => _open(g, const [LucideIcons.disc3, LucideIcons.micVocal, LucideIcons.folder][part - 1]), onOwn: _openOwn) : null,
        ),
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
    final width = MediaQuery.sizeOf(context).width, scale = MediaQuery.textScalerOf(context), list = groups[part];
    final columns = view.columns > 0 ? view.columns : width > 1000 ? 6 : width > 700 ? 4 : 2; // until one chooses
    final icon = part == 0 ? LucideIcons.disc3 : LucideIcons.micVocal, mine = part == 0 ? own : const <ServerAlbum>[];
    // Its name, what is under it, its picture, what a tap does, and what holding it does.
    (String, String, Widget, VoidCallback, VoidCallback?) card(int i) {
      if (i < mine.length) {
        final a = mine[i];
        return (a.name, a.mine ? songCount(a.count) : t('From {name}', {'name': a.owner.name}), OwnAlbumCover(api: widget.app.api, album: a, radius: view.grid ? 16 : 10), () => _openOwn(a), () => unawaited(songAlbumMenu(context, widget.app, a)));
      }
      final g = list[i - mine.length];
      return (g.name, g.line, SongCover(api: widget.app.api, node: g.cover, icon: part == 0 ? null : icon, name: g.name, radius: view.grid ? 16 : 10), () => _open(g, icon), part == 0 ? () => unawaited(songGroupMenu(context, widget.app, g)) : null);
    }

    final count = mine.length + list.length, room = navRoom(context) + 90, key = PageStorageKey('music-covers-$part-${view.grid ? 'grid' : 'list'}');
    if (!view.grid) {
      final side = view.large ? 84.0 : 50.0;
      return RefreshIndicator(
        onRefresh: _pulled,
        child: ListView.builder(
          key: key,
          controller: lists[part + 1],
          physics: const AlwaysScrollableScrollPhysics(),
          padding: EdgeInsets.only(top: 4, bottom: room),
          itemExtent: max(side + 14, scale.scale(48) + 12),
          itemCount: count,
          itemBuilder: (_, i) {
            final (name, line, cover, tap, hold) = card(i);
            return InkWell(
              onTap: tap,
              onLongPress: hold,
              child: Padding(
                padding: const EdgeInsets.symmetric(horizontal: Gap.screen),
                child: Row(children: [
                  SizedBox.square(dimension: side, child: cover),
                  const SizedBox(width: 14),
                  Expanded(
                    child: Column(mainAxisAlignment: MainAxisAlignment.center, crossAxisAlignment: CrossAxisAlignment.start, children: [
                      Text(name, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodyLarge?.copyWith(fontWeight: FontWeight.w500)),
                      if (line.isNotEmpty) Text(line, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodySmall),
                    ]),
                  ),
                ]),
              ),
            );
          },
        ),
      );
    }
    return PinchColumns(
      columns: columns,
      most: max(5, columns),
      onChange: view.setColumns,
      onFingers: (two) => setState(() => pinching = two),
      child: RefreshIndicator(
        onRefresh: _pulled,
        child: GridView.builder(
          key: key,
          controller: lists[part + 1],
          physics: const AlwaysScrollableScrollPhysics(),
          padding: EdgeInsets.fromLTRB(Gap.screen, 6, Gap.screen, room),
          gridDelegate: SliverGridDelegateWithFixedCrossAxisCount(
            crossAxisCount: columns,
            mainAxisSpacing: 14,
            crossAxisSpacing: 14,
            mainAxisExtent: (width - 2 * Gap.screen - (columns - 1) * 14) / columns + 10 + scale.scale(44),
          ),
          itemCount: count,
          itemBuilder: (_, i) {
            final (name, line, cover, tap, hold) = card(i);
            return Tap(
              onTap: tap,
              onLongPress: hold,
              borderRadius: BorderRadius.circular(16),
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                Expanded(child: cover),
                const SizedBox(height: 7),
                Text(name, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.titleSmall),
                Text(line, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodySmall),
              ]),
            );
          },
        ),
      ),
    );
  }

  Widget _folderList() => RefreshIndicator(
        onRefresh: _pulled,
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

/// A song's picture, or a note on a quiet ground for a file with none; an album with none has a record.
class SongCover extends StatelessWidget {
  const SongCover({super.key, required this.api, required this.node, this.size, this.radius = 10, this.icon, this.name, this.colours, this.plays = false});
  final Api? api;
  final Node? node;
  final (Color, Color)? colours; // with an icon, where the page has its own
  final bool plays; // in a list: the one that plays, with the equalizer over it
  final double? size; // none: the room it is given
  final double radius;
  final IconData? icon; // for what is not a song: an artist, a list
  final String? name; // of an album, a singer or a list, which has the colours of it with no picture; none: a song

  @override
  Widget build(BuildContext context) {
    final n = node, api = this.api;
    final own = name, shown = !(n == null || api == null || !(n.song?.cover ?? false));
    final none = own == null && icon == null ? const NoteTile() : NoCover(name: own ?? '', icon: icon, colours: colours);
    return SizedBox(
      width: size,
      height: size,
      child: ClipRRect(
        borderRadius: BorderRadius.circular(radius),
        child: SizedBox.expand(
          child: Stack(fit: StackFit.expand, children: [
            if (!shown)
              none
            else
              LayoutBuilder(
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
            if (plays)
              ColoredBox(
                key: const ValueKey('song-plays'),
                color: shown ? const Color(0x99000000) : context.kb.accentSoft,
                child: Center(child: Equalizer(playing: Music.instance.playing, color: shown ? Colors.white : context.kb.accent, label: t('Playing now'))),
              ),
          ]),
        ),
      ),
    );
  }
}

/// This song, and after it others that go with it: its artist, its album, and what is liked here.
Future<void> _mixFrom(BuildContext context, Api api, Node song) => guard(context, () async {
      final library = SongLibrary.instance, plays = SongPlays.instance;
      if (library.songs == null) await library.load(api);
      await plays.load();
      final others = SongPlays.mix(library.songs ?? const [], of: plays.of, last: plays.last, loved: Favorites.instance.of, dice: Random(), like: song);
      if (context.mounted) unawaited(playSongs(context, api, [song, ...others], song, shuffle: false));
    });

/// What is done with a song from its three dots: a file's own sheet.
Future<void> songMenu(BuildContext context, Api api, Node song) => ViewerBar(
      api: api,
      node: song,
      changed: () => SongLibrary.instance.load(api),
      onTrashed: () {
        SongLibrary.instance.without({song.id});
        final music = Music.instance;
        music.remove(music.queue.indexWhere((s) => s.id == song.id));
        return () => SongLibrary.instance.load(api); // it stayed
      },
    ).menu(context, onBar: const {}, extra: [
      for (final (icon, label, next) in [(LucideIcons.listStart, t('Play next'), true), (LucideIcons.listEnd, t('Add to the queue'), false)])
        Builder(
          builder: (c) => SheetItem(dense: true, icon: icon, label: label, onTap: () {
            Navigator.pop(c);
            queueSongs(context, api, [song], next: next);
          }),
        ),
      Builder(
        builder: (c) => SheetItem(dense: true, icon: LucideIcons.sparkles, label: t('Mix from this song'), onTap: () {
          Navigator.pop(c);
          unawaited(_mixFrom(context, api, song));
        }),
      ),
    ]);

/// Songs one under another, with Play and Shuffle above them; [head] has its own, on the page of an album.
class SongList extends StatelessWidget {
  const SongList({super.key, required this.api, required this.songs, required this.selection, this.bare = false, this.controller, this.head, this.above, this.numbered = false, this.loading = false, this.onRefresh, this.labelAt});
  final Api api;
  final List<Node> songs;
  final SongSelection selection;
  final bool bare; // the songs alone, to choose some
  final ScrollController? controller;
  final Widget? head;
  final Widget? above; // over all of the songs: the shelves of the first page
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
        if (above != null) SliverToBoxAdapter(child: above),
        if (!bare && head == null)
          SliverToBoxAdapter(
            child: Padding(
              padding: const EdgeInsetsDirectional.fromSTEB(Gap.screen, 10, 8, 2),
              child: Row(children: [
                // In the room that is left: a hundred thousand is a long number.
                Expanded(
                  child: Text.rich(
                    TextSpan(children: [if (above != null) TextSpan(text: '${t('All songs')}   ', style: context.type.titleMedium), TextSpan(text: above != null ? formatCount(songs.length) : songCount(songs.length), style: context.type.bodySmall)]),
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                  ),
                ),
                if (loading) const Padding(padding: EdgeInsetsDirectional.only(end: 8), child: SizedBox.square(dimension: 13, child: CircularProgressIndicator(strokeWidth: 2))),
                IconButton(tooltip: t('Shuffle'), onPressed: songs.isEmpty ? null : () => playSongs(context, api, songs, null, shuffle: true), icon: const Icon(LucideIcons.shuffle, size: 20)),
                IconButton(tooltip: t('Play'), onPressed: songs.isEmpty ? null : () => playSongs(context, api, songs, null, shuffle: false), icon: Icon(Icons.play_arrow_rounded, size: 32, color: context.kb.accent)),
              ]),
            ),
          ),
        ListenableBuilder(
          listenable: Listenable.merge([Music.instance, selection]),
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
    final selecting = selection.on, chosen = selection.has(s);
    return InkWell(
      onTap: () => selecting ? selection.toggle(s) : openFile(context, api, songs, s),
      onLongPress: () => selection.hold(s),
      child: Ink(
        color: chosen ? kb.accentSoft : null,
        padding: const EdgeInsetsDirectional.only(start: Gap.screen, end: 6),
        child: Row(children: [
          if (numbered)
            SizedBox(
              width: 30,
              child: plays
                  ? Center(key: const ValueKey('song-plays'), child: Equalizer(playing: Music.instance.playing, color: kb.accent, label: t('Playing now')))
                  : Text(track > 0 ? '$track' : '·', textAlign: TextAlign.center, style: context.type.bodyMedium?.copyWith(color: kb.muted, fontFeatures: const [FontFeature.tabularFigures()])),
            )
          else
            SongCover(api: api, node: s, size: 48, plays: plays),
          const SizedBox(width: 12),
          Expanded(
            child: Column(mainAxisAlignment: MainAxisAlignment.center, crossAxisAlignment: CrossAxisAlignment.start, children: [
              Text(s.songTitle, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodyLarge?.copyWith(fontWeight: FontWeight.w500, color: plays ? kb.ink : null)),
              if (below.isNotEmpty) Text(below, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodySmall),
            ]),
          ),
          if (s.song?.length case final length? when length > Duration.zero)
            Padding(padding: const EdgeInsetsDirectional.only(start: 10), child: Text(formatDuration(length), style: context.type.bodySmall?.copyWith(fontFeatures: const [FontFeature.tabularFigures()]))),
          if (selecting)
            Padding(padding: const EdgeInsets.all(13), child: Icon(chosen ? LucideIcons.circleCheck : LucideIcons.circle, size: 22, color: chosen ? kb.accent : kb.faint))
          else
            IconButton(tooltip: t('More actions'), icon: Icon(LucideIcons.ellipsisVertical, size: 19, color: kb.muted), onPressed: () => songMenu(context, api, s)),
        ]),
      ),
    );
  }
}

/// The songs of one album, artist or folder.
class SongGroupScreen extends StatefulWidget {
  const SongGroupScreen({super.key, required this.app, required this.group, required this.icon, this.colours}) : of = null;

  /// The album or the artist of [of], from the page of the song that plays: what is known of it at once, and the rest as
  /// the server tells of it, for Music may not have been opened yet.
  SongGroupScreen.of(Node this.of, {super.key, required this.app, required bool artist})
      : icon = artist ? LucideIcons.micVocal : LucideIcons.disc3,
        colours = null,
        group = made(of, artist);

  static SongGroup made(Node song, bool artist) => (artist ? SongLibrary.byArtist : SongLibrary.albumOf)(SongLibrary.instance.songs ?? const [], song);

  /// Whether [route] is this very page already. A song is in one album; whose it is goes by the name.
  static bool isOn(Route<dynamic> route, Node song, {required bool artist}) => _SongGroupScreenState._open.any((s) =>
      ModalRoute.of(s.context) == route &&
      s.widget.colours == null &&
      s.widget.icon == (artist ? LucideIcons.micVocal : LucideIcons.disc3) &&
      (artist ? s.group.key == made(song, true).key : s.group.songs.any((x) => x.id == song.id)));

  final Node? of;
  final (Color, Color)? colours; // of Favorites and the other quick tiles, whose sign and colours it has
  final App app;
  final SongGroup group;
  final IconData icon;
  @override
  State<SongGroupScreen> createState() => _SongGroupScreenState();
}

class _SongGroupScreenState extends State<SongGroupScreen> {
  final selection = SongSelection(), list = ScrollController();
  final library = SongLibrary.instance;
  late SongGroup group = widget.group;
  bool coming = false; // the library is on its way, and this page with it
  bool apart = false; // the song it was opened for is not in Music, whose folder may be left out of it
  static final _open = <_SongGroupScreenState>[];

  @override
  void initState() {
    super.initState();
    _open.add(this);
    if (widget.of != null) unawaited(_come());
  }

  Future<void> _come() async {
    coming = true;
    library.addListener(_more);
    await library.load(widget.app.api);
    library.removeListener(_more);
    if (!mounted) return;
    coming = false;
    _more();
  }

  void _more() {
    final song = widget.of!;
    setState(() {
      apart = !(library.songs ?? const []).any((s) => s.id == song.id);
      group = SongGroupScreen.made(song, widget.icon == LucideIcons.micVocal);
    });
  }

  @override
  void dispose() {
    _open.remove(this);
    library.removeListener(_more);
    list.dispose();
    selection.dispose();
    super.dispose();
  }

  // One gone to the trash from here is gone here too.
  List<Node> get songs {
    final there = {for (final s in library.songs ?? group.songs) s.id, if (apart) widget.of!.id};
    return [for (final s in group.songs) if (there.contains(s.id)) s];
  }

  @override
  Widget build(BuildContext context) => SelectingSongs(
        app: widget.app,
        selection: selection,
        all: () => songs,
        under: true,
        bar: SongsBar(list: list, title: group.name.isEmpty ? t('My files') : group.name, actions: [
          if (coming) const Padding(padding: EdgeInsetsDirectional.only(end: 10), child: SizedBox.square(dimension: 13, child: CircularProgressIndicator(strokeWidth: 2))),
          // An album the files name cannot be changed, one of one's own made of it can.
          if (widget.icon == LucideIcons.disc3 && widget.colours == null)
            IconButton(key: const ValueKey('songs-group-more'), tooltip: t('More actions'), icon: const Icon(LucideIcons.ellipsisVertical, size: 21), onPressed: () => songGroupMenu(context, widget.app, group)),
          const SizedBox(width: 6),
        ]),
        body: Stack(children: [
          ListenableBuilder(
            listenable: SongLibrary.instance,
            builder: (context, _) {
              final songs = this.songs, album = widget.icon == LucideIcons.disc3, count = songCount(songs.length);
              return SongList(
                api: widget.app.api,
                songs: songs,
                selection: selection,
                controller: list,
                numbered: album && songs.any((s) => (s.song?.track ?? 0) > 0),
                head: SongsHead(
                  api: widget.app.api,
                  songs: songs,
                  of: group.cover,
                  colours: widget.colours,
                  cover: SongCover(api: widget.app.api, node: widget.colours == null ? group.cover : null, radius: 12, icon: album ? null : widget.icon, name: group.name, colours: widget.colours),
                  title: group.name.isEmpty ? t('My files') : group.name,
                  line: album || group.key.startsWith('mix') ? group.line : '',
                  count: album && group.year > 0 ? '$count · ${group.year}' : count,
                ),
              );
            },
          ),
          const Positioned(left: 0, right: 0, bottom: 0, child: LonePlayer()),
        ]),
      );
}
