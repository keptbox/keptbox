import 'dart:async';
import 'dart:math';

import 'package:flutter/material.dart';

import '../api.dart';
import '../favorites.dart';
import '../i18n.dart';
import '../music_layout.dart';
import '../song_plays.dart';
import '../songs.dart';
import '../ui/theme.dart';
import '../ui/vinyl.dart';
import '../ui/widgets.dart';
import 'music.dart';
import 'music_settings.dart';
import 'shell.dart' show App;
import 'song_albums.dart';
import 'viewer.dart' show playSongs;

/// The colours of a quick tile, and of the page it opens: Favorites red as a heart is (the owner, 2026-12-24).
(Color, Color) tileColours(String id) => switch (id) {
      'loved' => const (Color(0xFFFF6B6B), Color(0xFFC9184A)),
      'week' => songPairs[1],
      'new' => songPairs[2],
      'most' => songPairs[3],
      'played' => songPairs[6],
      _ => songPairs[4],
    };

/// Over the songs of Music's first page (the owner's choice of four, 2026-12-24): quick tiles, and shelves of albums,
/// artists and songs, those one wants and in one's own order (ADR 0097). All of it comes from the list that is there
/// already: nothing more is asked of the server.
class SongShelves extends StatefulWidget {
  const SongShelves({super.key, required this.app, required this.songs, required this.own, required this.groups, required this.onPart, required this.onGroup, required this.onOwn});
  final App app;
  final List<Node> songs;
  final List<ServerAlbum> own;
  final List<List<SongGroup>> groups; // albums, artists, folders
  final void Function(int part) onPart; // all of them: the page with every one
  final void Function(SongGroup, int part) onGroup;
  final void Function(ServerAlbum) onOwn;

  /// As many as anyone draws along; the rest is a tap away.
  static const most = 14;

  /// As many as the page of a tile has.
  static const many = 200;
  @override
  State<SongShelves> createState() => _SongShelvesState();
}

class _SongShelvesState extends State<SongShelves> {
  final plays = SongPlays.instance, layout = MusicLayout.instance;
  Object? _of;
  List<List<SongGroup>> groups = const [[], [], []];
  Map<String, List<Node>> sets = const {}; // the songs of each tile and shelf
  int fresh = 0; // what came this month

  @override
  void initState() {
    super.initState();
    for (final l in [plays, layout, Favorites.instance]) {
      l.addListener(_changed);
    }
    unawaited(plays.load());
  }

  @override
  void dispose() {
    for (final l in [plays, layout, Favorites.instance]) {
      l.removeListener(_changed);
    }
    super.dispose();
  }

  void _changed() => setState(() => _of = null);

  // Worked out again only when the songs, the plays, the hearts or what is wanted change; and only what is wanted.
  void _work() {
    if (identical(_of, widget.groups)) return;
    _of = widget.groups;
    final wanted = {...layout.shownParts, if (layout.shownParts.contains('tiles')) ...layout.shownTiles};
    int heard(SongGroup g) => plays.any ? g.songs.fold(0, (n, s) => n + plays.of(s)) : 0;
    // Those one plays first, then those with a picture, then the newest.
    List<SongGroup> ranked(List<SongGroup> all) {
      final list = [for (final g in all) (heard(g), g.cover == null ? 0 : 1, g.newest, g)]..sort((a, b) => a.$1 != b.$1 ? b.$1 - a.$1 : a.$2 != b.$2 ? b.$2 - a.$2 : b.$3.compareTo(a.$3));
      return [for (final r in list.take(SongShelves.most)) r.$4];
    }

    groups = [for (final (i, id) in const ['albums', 'artists', 'folders'].indexed) wanted.contains(id) ? ranked(widget.groups[i]) : const []];
    List<Node> by(Iterable<Node> of, int Function(Node) what) => ([...of]..sort((a, b) => what(b).compareTo(what(a)))).take(SongShelves.many).toList();
    sets = {
      if (wanted.contains('loved')) 'loved': widget.songs.where(Favorites.instance.of).toList(),
      if (wanted.contains('new')) 'new': by(widget.songs, (s) => s.mtime),
      if (wanted.contains('most')) 'most': by(plays.any ? widget.songs.where((s) => plays.of(s) > 1) : const [], plays.of),
      if (wanted.contains('played')) 'played': by(plays.any ? widget.songs.where((s) => plays.last(s) > 0) : const [], plays.last),
    };
    final now = DateTime.now(), month = DateTime(now.year, now.month).millisecondsSinceEpoch;
    fresh = wanted.contains('new') ? widget.songs.where((s) => s.mtime >= month).length : 0;
  }

  void _open(String id, String line, List<Node> songs) {
    final (icon, name) = MusicSettingsScreen.name(id);
    Navigator.push(context, MaterialPageRoute<void>(builder: (_) => SongGroupScreen(app: widget.app, group: SongGroup('mix-$id', name, line, songs), icon: icon, colours: tileColours(id))));
  }

  Future<void> _week() async {
    final songs = await plays.week(widget.songs, Favorites.instance.of);
    if (mounted) _open('week', t('By what you play. New every Monday.'), songs);
  }

  @override
  Widget build(BuildContext context) {
    _work();
    return Column(crossAxisAlignment: CrossAxisAlignment.start, children: [for (final id in layout.shownParts) ..._part(id)]);
  }

  List<Widget> _part(String id) {
    final api = widget.app.api;
    final (icon, name) = MusicSettingsScreen.name(id);
    switch (id) {
      case 'tiles':
        return [if (layout.shownTiles.isNotEmpty) _tiles()];
      case 'albums':
        return [
          if (widget.own.isNotEmpty || groups[0].isNotEmpty) ...[
            _Title(name, onAll: () => widget.onPart(1)),
            _shelf([
              for (final a in widget.own.take(SongShelves.most)) (a.id, OwnAlbumCover(api: api, album: a, radius: 14), a.name, a.mine ? '' : t('From {name}', {'name': a.owner.name}), () => widget.onOwn(a), () => unawaited(songAlbumMenu(context, widget.app, a))),
              for (final g in groups[0].take(max(4, SongShelves.most - widget.own.length))) (g.key, SongCover(api: api, node: g.cover, name: g.name, radius: 14), g.name, g.line, () => widget.onGroup(g, 1), () => unawaited(songGroupMenu(context, widget.app, g))),
            ]),
          ],
        ];
      case 'artists' || 'folders':
        final part = id == 'artists' ? 2 : 3;
        return [
          if (groups[part - 1].isNotEmpty) ...[
            _Title(name, onAll: () => widget.onPart(part)),
            _shelf([
              for (final g in groups[part - 1]) ('$id-${g.key}', SongCover(api: api, node: g.cover, name: g.name, icon: icon, radius: part == 2 ? 56 : 14), g.name.isEmpty ? t('My files') : g.name, g.line, () => widget.onGroup(g, part), null),
            ]),
          ],
        ];
      default:
        final list = sets[id] ?? const <Node>[];
        // What is played most says something only once there are a few.
        if (list.isEmpty || id == 'most' && list.length < 4) return const [];
        return [
          _Title(name, onAll: () => _open(id, '', list)),
          _shelf([for (final s in list.take(SongShelves.most)) ('$id-${s.id}', SongCover(api: api, node: s, radius: 14), s.songTitle, s.songArtist, () => unawaited(playSongs(context, api, list, s)), null)]),
        ];
    }
  }

  Widget _tiles() {
    final scale = MediaQuery.textScalerOf(context), wide = MediaQuery.sizeOf(context).width > 700;
    Widget tile(String id) {
      final (icon, name) = MusicSettingsScreen.name(id);
      final list = sets[id] ?? const <Node>[];
      final (line, tap) = switch (id) {
        'shuffle' => (songCount(widget.songs.length), () => unawaited(playSongs(context, widget.app.api, widget.songs, null, shuffle: true))),
        'week' => (t('New every Monday'), () => unawaited(_week())),
        'new' when fresh > 0 => (t('{n} this month', {'n': formatCount(fresh)}), () => _open(id, '', list)),
        _ => (songCount(list.length), () => _open(id, '', list)),
      };
      return _Tile(key: ValueKey('music-tile-$id'), colours: tileColours(id), icon: icon, label: name, line: line, onTap: tap);
    }

    return Padding(
      padding: const EdgeInsets.fromLTRB(Gap.screen, 10, Gap.screen, 0),
      child: GridView.count(
        crossAxisCount: wide ? 4 : 2,
        shrinkWrap: true,
        padding: EdgeInsets.zero,
        physics: const NeverScrollableScrollPhysics(),
        mainAxisSpacing: 9,
        crossAxisSpacing: 9,
        childAspectRatio: ((MediaQuery.sizeOf(context).width - 2 * Gap.screen - 9 * (wide ? 3 : 1)) / (wide ? 4 : 2)) / scale.scale(58),
        children: [for (final id in layout.shownTiles) tile(id)],
      ),
    );
  }

  /// Each with its key, picture, name, the line under it, what a tap does, and what holding it does.
  Widget _shelf(List<(String, Widget, String, String, VoidCallback, VoidCallback?)> cards) {
    const side = 112.0;
    return SizedBox(
      height: side + 8 + MediaQuery.textScalerOf(context).scale(38),
      child: ListView.separated(
        scrollDirection: Axis.horizontal,
        padding: const EdgeInsets.symmetric(horizontal: Gap.screen),
        itemCount: cards.length,
        separatorBuilder: (_, _) => const SizedBox(width: 12),
        itemBuilder: (context, i) {
          final (key, cover, name, line, tap, hold) = cards[i];
          return SizedBox(
            width: side,
            child: Tap(
              key: ValueKey('shelf-$key'),
              borderRadius: BorderRadius.circular(14),
              onTap: tap,
              onLongPress: hold,
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                SizedBox.square(dimension: side, child: cover),
                const SizedBox(height: 6),
                Text(name, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.labelLarge?.copyWith(color: context.kb.text)),
                if (line.isNotEmpty) Text(line, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodySmall),
              ]),
            ),
          );
        },
      ),
    );
  }
}

class _Title extends StatelessWidget {
  const _Title(this.text, {this.onAll});
  final String text;
  final VoidCallback? onAll;
  @override
  Widget build(BuildContext context) => Padding(
        padding: EdgeInsetsDirectional.fromSTEB(Gap.screen, onAll == null ? 16 : 8, 8, onAll == null ? 9 : 1),
        child: Row(children: [
          Expanded(child: Text(text, style: context.type.titleMedium)),
          if (onAll != null) TextButton(onPressed: onAll, child: Text(t('All'))),
        ]),
      );
}

class _Tile extends StatelessWidget {
  const _Tile({super.key, required this.colours, required this.icon, required this.label, required this.line, required this.onTap});
  final (Color, Color) colours;
  final IconData icon;
  final String label, line;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final (a, b) = colours;
    final ground = context.kb.raised;
    return Tap(
      onTap: onTap,
      inkOnTop: true,
      borderRadius: BorderRadius.circular(16),
      child: DecoratedBox(
        decoration: BoxDecoration(
          borderRadius: BorderRadius.circular(16),
          gradient: LinearGradient(begin: Alignment.topLeft, end: Alignment.bottomRight, colors: [Color.lerp(ground, a, .3)!, Color.lerp(ground, b, .34)!]),
        ),
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 13),
          child: Row(children: [
            Icon(icon, size: 22, color: context.kb.isDark ? a : Color.lerp(b, Colors.black, .15)),
            const SizedBox(width: 12),
            Expanded(
              child: Column(mainAxisAlignment: MainAxisAlignment.center, crossAxisAlignment: CrossAxisAlignment.start, children: [
                // A long word is drawn a little smaller, not cut.
                FittedBox(fit: BoxFit.scaleDown, alignment: AlignmentDirectional.centerStart, child: Text(label, maxLines: 1, style: context.type.labelLarge?.copyWith(color: context.kb.text, height: 1.2))),
                FittedBox(fit: BoxFit.scaleDown, alignment: AlignmentDirectional.centerStart, child: Text(line, maxLines: 1, style: context.type.bodySmall?.copyWith(height: 1.25))),
              ]),
            ),
          ]),
        ),
      ),
    );
  }
}
