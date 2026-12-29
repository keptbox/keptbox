import 'dart:async';

import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../api.dart';
import '../i18n.dart';
import '../network_wait.dart' show unreachable;
import '../offline.dart';
import '../songs.dart';
import '../transfers.dart';
import '../ui/drag_list.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'albums.dart' show addToAlbum, albumsChanged, albumsGoing, renameAlbum, shareAlbum, showAlbumPeople;
import 'files.dart' show notHere, notLoaded;
import 'music.dart';
import 'shell.dart';
import 'song_head.dart';
import 'song_select.dart';
import 'viewer.dart' show playSongs, queueSongs;

/// An album of songs somebody made (ADR 0094), in the order they were put in or arranged to.
class SongAlbumScreen extends StatefulWidget {
  const SongAlbumScreen({super.key, required this.app, required this.album});
  final App app;
  final ServerAlbum album;
  @override
  State<SongAlbumScreen> createState() => _SongAlbumScreenState();
}

class _SongAlbumScreenState extends State<SongAlbumScreen> {
  late ServerAlbum album = widget.album;
  List<AlbumMember> members = [];
  List<Node>? songs;
  Object? failed;
  final selection = SongSelection(), _leaving = <String>{}, list = ScrollController();
  int _round = 0;
  Api get api => widget.app.api;
  String get _kept => 'song-album-${album.id}';

  @override
  void initState() {
    super.initState();
    albumsChanged.addListener(_load);
    Transfers.instance.arrived.addListener(_again);
    unawaited(_load());
  }

  @override
  void dispose() {
    albumsChanged.removeListener(_load);
    Transfers.instance.arrived.removeListener(_again);
    list.dispose();
    selection.dispose();
    super.dispose();
  }

  // The server is there again.
  void _again() {
    if (failed != null) unawaited(_load());
  }

  Future<void> _load() async {
    final round = ++_round;
    if (songs == null) {
      final had = (await Offline.instance.answer(_kept))?['items'];
      if (had is List && had.isNotEmpty && mounted && songs == null) setState(() => songs = [for (final j in had) Node.fromJson(Map<String, dynamic>.from(j as Map))]);
    }
    try {
      final ((now, people), all) = await (api.album(album.id), api.albumItems(album.id)).wait;
      if (!mounted || round != _round) return;
      setState(() {
        album = now;
        members = people;
        songs = all;
        failed = null;
      });
      await Offline.instance.saveAnswer(_kept, {'items': [for (final s in all) s.toJson()]});
    } on ParallelWaitError catch (e) {
      final why = (e.errors as (AsyncError?, AsyncError?)).$1?.error ?? (e.errors as (AsyncError?, AsyncError?)).$2?.error;
      if (!mounted || round != _round) return;
      if (why is ApiError && why.status == 404) return Navigator.pop(context); // gone, or no longer shared with me
      setState(() => failed = why);
    }
  }

  List<Node> get _shown => [for (final s in songs ?? const <Node>[]) if (!_leaving.contains(s.id)) s];

  Future<void> _add() => addSongs(context, widget.app, album, {for (final s in _shown) s.id});

  // Out at once, with Undo within the notice's while, as from an album of photos.
  Future<void> _remove(List<Node> chosen) async {
    final out = [for (final s in chosen) if (album.mine || s.album == null) s], ids = {for (final s in out) s.id};
    if (out.isEmpty) return;
    setState(() => _leaving.addAll(ids));
    deferred(context, out.length == 1 ? t('Removed from the album') : t('Removed {n} from the album', {'n': out.length}), () async {
      await api.removeManyFromAlbum(album.id, out);
      if (mounted) setState(() => songs = [for (final s in songs ?? const <Node>[]) if (!ids.contains(s.id)) s]);
      _leaving.removeAll(ids);
      albumsChanged.value++;
    }, restore: () {
      _leaving.removeAll(ids);
      if (mounted) setState(() {});
    });
  }

  void _delete() {
    Navigator.pop(context);
    deleteSongAlbum(context, api, album);
  }

  Future<void> _leave() async {
    if (await leaveSongAlbum(context, widget.app, album) && mounted) Navigator.pop(context);
  }

  Future<void> _arrange() async {
    final now = await Navigator.push<List<Node>>(context, MaterialPageRoute(builder: (_) => ArrangeSongs(api: api, title: album.name, songs: _shown)));
    if (now == null || !mounted) return;
    final before = songs;
    setState(() => songs = now);
    if (await guard(context, () => api.arrangeAlbum(album.id, [for (final s in now) s.id]))) {
      albumsChanged.value++;
    } else if (mounted) {
      setState(() => songs = before);
    }
  }

  @override
  Widget build(BuildContext context) {
    final shown = _shown;
    return SelectingSongs(
      app: widget.app,
      selection: selection,
      all: () => _shown,
      remove: album.canAdd ? _remove : null,
      under: shown.isNotEmpty,
      bar: SongsBar(list: list, title: shown.isEmpty ? '' : album.name, actions: [
        if (album.canAdd && shown.isNotEmpty) IconButton(tooltip: t('Add songs'), icon: const Icon(LucideIcons.plus, size: 23), onPressed: _add),
        if (album.mine) IconButton(tooltip: t('Share'), icon: const Icon(LucideIcons.share2, size: 21), onPressed: () => shareAlbum(context, api, album, members)),
        PopupMenuButton<String>(
          popUpAnimationStyle: quickMenu,
          tooltip: t('More actions'),
          icon: const Icon(LucideIcons.ellipsisVertical, size: 21),
          onSelected: (what) => switch (what) { 'people' => showAlbumPeople(context, api, album, members), 'order' => _arrange(), 'rename' => renameAlbum(context, api, album), 'delete' => _delete(), _ => _leave() },
          itemBuilder: (c) => [
            if (!album.mine || members.isNotEmpty) menuLine(c, 'people', LucideIcons.users, t('Who is in this album')),
            if (album.mine && shown.length > 1) menuLine(c, 'order', LucideIcons.arrowUpDown, t('Change the order')),
            if (album.mine) menuLine(c, 'rename', LucideIcons.pencil, t('Rename album')),
            if (album.mine) menuLine(c, 'delete', LucideIcons.trash2, t('Delete album'), danger: true) else menuLine(c, 'leave', LucideIcons.logOut, t('Leave album'), danger: true),
          ],
        ),
        const SizedBox(width: 6),
      ]),
      body: Stack(children: [
        if (songs == null)
          failed == null
              ? const Center(child: CircularProgressIndicator())
              : unreachable(failed!) ? notHere(LucideIcons.music) : Empty(icon: LucideIcons.music, title: t('Your music could not be loaded'), body: failed is ApiError ? (failed! as ApiError).message : null, action: FilledButton(onPressed: _load, child: Text(t('Try again'))))
        else if (shown.isEmpty)
          Empty(
            icon: LucideIcons.disc3,
            title: album.name,
            body: t('No songs in it yet.'),
            action: album.canAdd ? FilledButton.icon(onPressed: _add, icon: const Icon(LucideIcons.plus, size: 18), label: Text(t('Add songs'))) : null,
          )
        else
          SongList(
            api: api,
            songs: shown,
            selection: selection,
            onRefresh: _load,
            controller: list,
            head: SongsHead(
              api: api,
              songs: shown,
              of: shown.where((s) => s.song?.cover ?? false).firstOrNull,
              cover: OwnAlbumCover(api: api, album: album, radius: 12),
              title: album.name,
              line: album.mine ? '' : t('From {name}', {'name': album.owner.name}),
              count: songCount(shown.length),
            ),
          ),
        const Positioned(left: 0, right: 0, bottom: 0, child: LonePlayer()),
      ]),
    );
  }
}

/// Songs chosen on a page of their own go into [album]; those [there] already are not offered.
Future<void> addSongs(BuildContext context, App app, ServerAlbum album, Set<String> there) async {
  final chosen = await Navigator.push<List<Node>>(context, MaterialPageRoute(builder: (_) => SongPicker(app: app, album: album, there: there)));
  if (chosen == null || chosen.isEmpty || !context.mounted) return;
  await guard(context, () async {
    for (var i = 0; i < chosen.length; i += 1000) {
      await app.api.addToAlbum(album.id, [for (final s in chosen.skip(i).take(1000)) s.id]);
    }
  });
  albumsChanged.value++;
}

/// Away at once, with Undo within the notice's while. The songs stay.
void deleteSongAlbum(BuildContext context, Api api, ServerAlbum album) {
  final id = album.id;
  albumsGoing.value = {...albumsGoing.value, id};
  void back() => albumsGoing.value = {...albumsGoing.value}..remove(id);
  deferred(context, t('Deleted “{name}”', {'name': album.name}), () async {
    try {
      await api.deleteAlbum(id);
    } on Object {
      back();
      rethrow;
    }
    albumsChanged.value++;
  }, restore: back);
}

/// Out of an album of somebody else's. Whether that happened.
Future<bool> leaveSongAlbum(BuildContext context, App app, ServerAlbum album) async {
  if (!await askSure(context, title: t('Leave “{name}”?', {'name': album.name}), body: t('The songs you put in leave it with you.'), confirm: t('Leave')) || !context.mounted) return false;
  var left = false;
  await guard(context, () async {
    final (_, members) = await app.api.album(album.id);
    final me = members.where((m) => m.username == app.me.username).firstOrNull;
    if (me == null) return;
    await app.api.leaveAlbum(album.id, me.id);
    left = true;
  });
  if (left) albumsChanged.value++;
  return left;
}

/// What can be done with an album of one's own right where it stands, held for a moment.
Future<void> songAlbumMenu(BuildContext context, App app, ServerAlbum album) async {
  final api = app.api;
  Future<List<Node>?> songs() async {
    List<Node>? all;
    await guard(context, () async => all = await api.albumItems(album.id));
    return context.mounted ? all : null;
  }

  await _albumSheet(context, OwnAlbumCover(api: api, album: album, size: 48, radius: 10), album.name, songCount(album.count), [
    if (album.count > 0)
      (LucideIcons.play, t('Play'), false, () async {
        final all = await songs();
        if (all != null && all.isNotEmpty && context.mounted) await playSongs(context, api, all, null);
      }),
    if (album.canAdd)
      (LucideIcons.plus, t('Add songs'), false, () async {
        final all = await songs();
        if (all != null && context.mounted) await addSongs(context, app, album, {for (final s in all) s.id});
      }),
    if (album.mine) (LucideIcons.pencil, t('Rename album'), false, () => renameAlbum(context, api, album)),
    if (album.mine)
      (LucideIcons.share2, t('Share'), false, () async {
        List<AlbumMember>? members;
        await guard(context, () async => members = (await api.album(album.id)).$2);
        if (members != null && context.mounted) await shareAlbum(context, api, album, members!);
      }),
    if (album.mine) (LucideIcons.trash2, t('Delete album'), true, () async => deleteSongAlbum(context, api, album)) else (LucideIcons.logOut, t('Leave album'), true, () => leaveSongAlbum(context, app, album)),
  ]);
}

/// The same for an album the files themselves name: that is written in each of them, so one of one's own is made of it to
/// change.
Future<void> songGroupMenu(BuildContext context, App app, SongGroup group) => _albumSheet(context, SongCover(api: app.api, node: group.cover, size: 48, name: group.name, radius: 10), group.name, songCount(group.songs.length), [
      (LucideIcons.play, t('Play'), false, () => playSongs(context, app.api, group.songs, null)),
      (LucideIcons.listStart, t('Play next'), false, () async => queueSongs(context, app.api, group.songs, next: true)),
      (LucideIcons.listPlus, t('Add to album'), false, () => addToAlbum(context, app, group.songs)),
      (LucideIcons.discAlbum, t('Make it an album of your own'), false, () => ownAlbumOf(context, app, group)),
    ], note: t('This album comes from what is written in the files. One of your own can be renamed, and songs put in and taken out.'));

/// An album of one's own with the songs of [group], by a name one can change first.
Future<void> ownAlbumOf(BuildContext context, App app, SongGroup group) async {
  final mine = [for (final s in group.songs) if (s.album == null) s.id];
  final name = await askText(context, title: t('New album'), label: t('Name'), confirm: t('Create'), value: group.name);
  if (name == null || name.trim().isEmpty || !context.mounted) return;
  ServerAlbum? made;
  final done = await guard(context, () async {
    made = await app.api.createAlbum(name.trim(), items: mine.take(1000).toList(), music: true);
    for (var i = 1000; i < mine.length; i += 1000) {
      await app.api.addToAlbum(made!.id, mine.skip(i).take(1000).toList());
    }
  });
  if (made != null) albumsChanged.value++;
  if (done && context.mounted) await Navigator.push(context, MaterialPageRoute<void>(builder: (_) => SongAlbumScreen(app: app, album: made!)));
}

Future<void> _albumSheet(BuildContext context, Widget cover, String name, String line, List<(IconData, String, bool, Future<void> Function())> items, {String? note}) async {
  final act = await showPanel<Future<void> Function()>(context, (c) => SingleChildScrollView(
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(22, 2, 22, 10),
            child: Row(children: [
              cover,
              const SizedBox(width: 14),
              Expanded(
                child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                  Text(name, maxLines: 2, overflow: TextOverflow.ellipsis, style: c.type.titleMedium),
                  Text(line, style: c.type.bodySmall),
                ]),
              ),
            ]),
          ),
          for (final (icon, label, danger, act) in items) SheetItem(icon: icon, label: label, danger: danger, onTap: () => Navigator.pop(c, act)),
          if (note != null) Padding(padding: const EdgeInsets.fromLTRB(22, 8, 22, 12), child: Text(note, style: c.type.bodySmall)),
        ]),
      ));
  if (act != null && context.mounted) await act();
}

/// The picture of an album of songs: up to four of its records, or one.
class OwnAlbumCover extends StatelessWidget {
  const OwnAlbumCover({super.key, required this.api, required this.album, this.size, this.radius = 16});
  final Api api;
  final ServerAlbum album;
  final double? size;
  final double radius;

  @override
  Widget build(BuildContext context) {
    final covers = album.coverItems.length >= 4 ? album.coverItems.take(4).toList() : album.coverItems.take(1).toList();
    if (covers.isEmpty) return SongCover(api: api, node: null, size: size, radius: radius, name: album.name);
    Widget one(String id) => SongCover(api: api, node: Node.fromJson({'id': id, 'name': '', 'kind': 'file', 'size': 0, 'mime': 'audio/mpeg', 'rev': album.updatedAt, 'mtime': 0, 'album': album.id, 'song': {'cover': true}}), radius: 0);
    return SizedBox(
      width: size,
      height: size,
      child: ClipRRect(
        borderRadius: BorderRadius.circular(radius),
        child: covers.length == 1
            ? one(covers.single)
            : Column(children: [
                for (final at in [0, 2])
                  Expanded(child: Row(crossAxisAlignment: CrossAxisAlignment.stretch, children: [Expanded(child: one(covers[at])), Expanded(child: one(covers[at + 1]))])),
              ]),
      ),
    );
  }
}

/// All the songs, to choose some for an album.
class SongPicker extends StatefulWidget {
  const SongPicker({super.key, required this.app, required this.album, required this.there});
  final App app;
  final ServerAlbum album;
  final Set<String> there; // in the album already: not offered again
  @override
  State<SongPicker> createState() => _SongPickerState();
}

class _SongPickerState extends State<SongPicker> {
  void _again() => unawaited(SongLibrary.instance.load(widget.app.api));

  // The server is there again.
  void _there() {
    if (SongLibrary.instance.failed != null) _again();
  }

  final selection = SongSelection(picking: true), words = TextEditingController(), list = ScrollController();

  @override
  void initState() {
    super.initState();
    Transfers.instance.arrived.addListener(_there);
    if (SongLibrary.instance.songs == null) _again();
  }

  @override
  void dispose() {
    Transfers.instance.arrived.removeListener(_there);
    selection.dispose();
    words.dispose();
    list.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => ListenableBuilder(
        listenable: Listenable.merge([selection, SongLibrary.instance]),
        builder: (context, _) {
          final all = SongLibrary.instance.songs, n = selection.length;
          final songs = all == null ? null : SongLibrary.pick([for (final s in all) if (!widget.there.contains(s.id)) s], words.text, SongLibrary.instance.sort);
          return Scaffold(
            appBar: AppBar(
              leading: IconButton(tooltip: t('Close'), icon: const Icon(LucideIcons.x), onPressed: () => Navigator.pop(context)),
              titleSpacing: 0,
              title: Text(n == 0 ? t('Add to {album}', {'album': widget.album.name}) : t('{n} selected', {'n': n}), maxLines: 1, overflow: TextOverflow.ellipsis),
            ),
            body: Column(children: [
              Padding(
                padding: const EdgeInsets.fromLTRB(Gap.screen, 0, Gap.screen, 6),
                child: TextField(
                  controller: words,
                  textInputAction: TextInputAction.search,
                  decoration: InputDecoration(hintText: t('Song, artist or album'), prefixIcon: const Icon(LucideIcons.search, size: 19), isDense: true),
                  onChanged: (_) => setState(() {}),
                ),
              ),
              Expanded(
                child: songs == null
                    ? switch (SongLibrary.instance.failed) { null => const Center(child: CircularProgressIndicator()), final why => notLoaded(why, LucideIcons.music, _again) }
                    : songs.isEmpty
                        ? Empty(icon: LucideIcons.searchX, title: t('Nothing found'))
                        : SongList(api: widget.app.api, songs: songs, selection: selection, controller: list, bare: true),
              ),
            ]),
            bottomNavigationBar: n == 0
                ? null
                : SafeArea(
                    child: Padding(
                      padding: const EdgeInsets.fromLTRB(Gap.screen, 8, Gap.screen, 10),
                      child: FilledButton(onPressed: () => Navigator.pop(context, selection.songs), child: Text(n == 1 ? t('Add 1 song') : t('Add {n} songs', {'n': n}))),
                    ),
                  ),
          );
        },
      );
}

/// Songs one under another with a handle each, to put them in order.
class ArrangeSongs extends StatefulWidget {
  const ArrangeSongs({super.key, required this.api, required this.title, required this.songs});
  final Api api;
  final String title;
  final List<Node> songs;
  @override
  State<ArrangeSongs> createState() => _ArrangeSongsState();
}

class _ArrangeSongsState extends State<ArrangeSongs> {
  final list = ScrollController();
  late List<Node> songs = widget.songs;

  @override
  void dispose() {
    list.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => Scaffold(
        appBar: AppBar(
          leading: IconButton(tooltip: t('Close'), icon: const Icon(LucideIcons.x), onPressed: () => Navigator.pop(context)),
          titleSpacing: 0,
          title: Text(widget.title, maxLines: 1, overflow: TextOverflow.ellipsis),
          actions: [TextButton(onPressed: () => Navigator.pop(context, songs), child: Text(t('Done'))), const SizedBox(width: 8)],
        ),
        body: DragList(
          controller: list,
          extent: 62,
          count: songs.length,
          onMove: (from, to) => setState(() => songs = [...songs]..removeAt(from)..insert(to, songs[from])),
          row: (context, i) {
            final s = songs[i];
            return Padding(
              padding: const EdgeInsetsDirectional.only(end: Gap.screen),
              child: Row(children: [
                SizedBox(key: ValueKey('album-grip-${s.id}'), width: 46, height: 62, child: Icon(LucideIcons.gripVertical, size: 20, color: context.kb.faint, semanticLabel: t('Drag to move'))),
                SongCover(api: widget.api, node: s, size: 46),
                const SizedBox(width: 12),
                Expanded(
                  child: Column(mainAxisAlignment: MainAxisAlignment.center, crossAxisAlignment: CrossAxisAlignment.start, children: [
                    Text(s.songTitle, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodyLarge?.copyWith(fontWeight: FontWeight.w500)),
                    if (s.songLine.isNotEmpty) Text(s.songLine, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodySmall),
                  ]),
                ),
              ]),
            );
          },
        ),
      );
}
