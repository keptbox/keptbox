import 'dart:async';

import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../api.dart';
import '../offline.dart';
import '../i18n.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'people_picker.dart';
import 'photos.dart' show PhotoSource, PhotosScreen;
import 'shell.dart' show App, Notice, deferred, guard, navRoom, say;

// Albums (K301, ADR 0034): photos and videos gathered by event, not by folder, each held once wherever it
// lies; shared with accounts that may add their own or only look. Nothing here moves, copies or deletes a
// file. Someone else's photo opens through the album ([Node.album]). And the people in one's photos
// (K1711, ADR 0039), as a card among the albums. An album's photos, a person's and those to choose from
// show as Photos does: by day, with the rail, chosen by dragging (K1713).

/// Albums are said changed here: the Albums tab and an album open load again.
final albumsChanged = ValueNotifier(0);
// Albums deleted but still within their Undo: left out of the list meanwhile (K1736).
final albumsGoing = ValueNotifier<Set<String>>({});

/// People are said changed here: a name, a merge, a photo taken out.
final peopleChanged = ValueNotifier(0);

/// The Albums tab of Photos: People first where the server finds faces, a new album, then the albums,
/// mine and shared with me, as cards.
class AlbumsView extends StatefulWidget {
  const AlbumsView({super.key, required this.app});
  final App app;
  @override
  State<AlbumsView> createState() => _AlbumsViewState();
}

class _AlbumsViewState extends State<AlbumsView> {
  List<ServerAlbum>? albums;
  List<FacePerson> people = [];
  String? error;
  final chosen = <String>{}; // a hold chooses, then a tap (K1734)
  // While the notice with Undo is up, the New album button steps aside: it lay over the notice.
  bool _noticeUp = false;
  Timer? _noticeTimer;

  @override
  void initState() {
    super.initState();
    albumsChanged.addListener(_load);
    peopleChanged.addListener(_load);
    albumsGoing.addListener(_going);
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
  void dispose() {
    albumsChanged.removeListener(_load);
    peopleChanged.removeListener(_load);
    albumsGoing.removeListener(_going);
    _noticeTimer?.cancel();
    super.dispose();
  }

  void _going() {
    if (mounted) setState(() {});
  }

  void _flip(ServerAlbum a) => setState(() => chosen.contains(a.id) ? chosen.remove(a.id) : chosen.add(a.id));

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
      await showPanel(context, (c) => _MembersPanel(api: api, album: album, members: members, onChanged: () async => albumsChanged.value++));
    } else {
      await showPanel(context, (c) => _ShareAlbumsPanel(api: api, albums: mine, othersSkipped: picked.length - mine.length));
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
  }

  Future<void> _new() async {
    final album = await newAlbum(context, widget.app);
    if (album != null && mounted) await Navigator.push(context, MaterialPageRoute(builder: (_) => AlbumScreen(app: widget.app, album: album)));
  }

  @override
  Widget build(BuildContext context) {
    final all = albums;
    // The first time ever: the cards' places, not a ring (K1751); after that, last time's albums at once.
    if (all == null) {
      return error != null
          ? Empty(icon: LucideIcons.cloudOff, title: error!)
          : GridView.count(
              key: const ValueKey('albums-loading'),
              padding: const EdgeInsets.fromLTRB(Gap.screen, 8, Gap.screen, 0),
              crossAxisCount: MediaQuery.sizeOf(context).width > 700 ? 4 : 2,
              mainAxisSpacing: 16,
              crossAxisSpacing: 12,
              childAspectRatio: .78,
              children: List.generate(4, (_) => const Skeleton(height: 180, radius: 14)),
            );
    }
    final list = [for (final a in all) if (!albumsGoing.value.contains(a.id)) a];
    final width = MediaQuery.sizeOf(context).width;
    final columns = width > 700 ? 4 : 2;
    final choosing = chosen.isNotEmpty;
    final cards = <Widget>[
      if (people.isNotEmpty && !choosing) PeopleCard(app: widget.app, people: people),
      for (final a in list) AlbumCard(app: widget.app, album: a, selected: chosen.contains(a.id), onLongPress: () => _flip(a), onTap: choosing ? () => _flip(a) : null),
    ];
    final picked = [for (final a in list) if (chosen.contains(a.id)) a];
    // New album is a floating button above the bottom bar, not a card taking an album's room (K1720).
    return PopScope(
      canPop: !choosing,
      onPopInvokedWithResult: (popped, _) {
        if (!popped) setState(chosen.clear);
      },
      child: Stack(children: [
      RefreshIndicator(
        onRefresh: _load,
        child: cards.isEmpty
            ? ListView(children: [SizedBox(height: 360, child: Empty(icon: LucideIcons.images, title: t('No albums yet'), body: t('Photos gathered by event, wherever they lie. Make one with the button below.')))])
            : GridView.builder(
                key: const ValueKey('albums-grid'),
                padding: EdgeInsets.fromLTRB(Gap.screen, choosing ? 64 : 8, Gap.screen, navRoom(context) + 96),
                gridDelegate: SliverGridDelegateWithFixedCrossAxisCount(crossAxisCount: columns, mainAxisSpacing: 16, crossAxisSpacing: 12, childAspectRatio: .78),
                itemCount: cards.length,
                itemBuilder: (c, i) => cards[i],
              ),
      ),
      if (!choosing && !_noticeUp)
        Positioned(
          right: Gap.screen,
          bottom: navRoom(context) + 16,
          child: FloatingActionButton.extended(key: const ValueKey('new-album'), heroTag: 'new-album', onPressed: _new, icon: const Icon(LucideIcons.plus), label: Text(t('New album'))),
        ),
      // Several chosen: how many, and Delete (Leave, for others' albums) together (K1734).
      if (choosing)
        Positioned(
          left: 0,
          right: 0,
          top: 0,
          child: Material(
            key: const ValueKey('albums-selection'),
            color: context.kb.accentSoft,
            child: Padding(
              padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 2),
              child: Row(children: [
                IconButton(tooltip: t('Clear selection'), icon: const Icon(LucideIcons.x), onPressed: () => setState(chosen.clear)),
                Expanded(child: Text(t('{n} selected', {'n': chosen.length}), style: context.type.titleMedium)),
                if (chosen.length < list.length) IconButton(tooltip: t('Select all'), icon: const Icon(LucideIcons.checkCheck), onPressed: () => setState(() => chosen.addAll(list.map((a) => a.id)))),
                // Shared with someone, from the bar (K7201): one album, its members; several, a person each of mine
                // gets. Others' albums are not mine to share.
                if (picked.any((a) => a.mine))
                  IconButton(
                    key: const ValueKey('albums-share'),
                    tooltip: picked.length == 1 ? t('Share album') : t('Share albums'),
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
          ),
        ),
    ]),
    );
  }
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
              : Image(image: NetworkImage(api.faceUrl(face), headers: api.auth), fit: BoxFit.cover, errorBuilder: (_, _, _) => ColoredBox(color: context.kb.line)),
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
      onTap: onTap ?? () => Navigator.push(context, MaterialPageRoute(builder: (_) => AlbumScreen(app: app, album: album))),
      onLongPress: onLongPress,
      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
        AspectRatio(
          aspectRatio: 1,
          child: Stack(fit: StackFit.expand, children: [
            AnimatedPadding(
              duration: const Duration(milliseconds: 120),
              padding: EdgeInsets.all(selected ? 8 : 0),
              child: ClipRRect(
                borderRadius: BorderRadius.circular(14),
                child: album.coverId == null
                    ? ColoredBox(color: kb.raised, child: Center(child: Icon(LucideIcons.images, size: 30, color: kb.faint)))
                    : Image(image: NetworkImage(album.coverUrl(app.api), headers: app.api.auth), fit: BoxFit.cover, errorBuilder: (_, _, _) => ColoredBox(color: kb.raised)),
              ),
            ),
            if (selected) ...[
              DecoratedBox(decoration: BoxDecoration(borderRadius: BorderRadius.circular(14), border: Border.all(color: kb.accent, width: 3))),
              Positioned(top: 8, left: 8, child: Icon(LucideIcons.circleCheck, size: 22, color: kb.accent)),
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

/// Asks for a name and makes the album, with [items] in it if given.
Future<ServerAlbum?> newAlbum(BuildContext context, App app, {List<String> items = const []}) async {
  final name = await askText(context, title: t('New album'), label: t('Name'), confirm: t('Create'));
  if (name == null || name.trim().isEmpty || !context.mounted) return null;
  ServerAlbum? made;
  await guard(context, () async => made = await app.api.createAlbum(name.trim(), items: items));
  if (made != null) albumsChanged.value++;
  return made;
}

/// Puts photos chosen elsewhere (Photos) into an album: one of those I may add to, or a new one.
Future<void> addToAlbum(BuildContext context, App app, List<Node> nodes) async {
  final ids = [for (final n in nodes) if (n.album == null) n.id];
  List<ServerAlbum> albums = [];
  if (!await guard(context, () async => albums = [for (final a in await app.api.albums()) if (a.canAdd) a]) || !context.mounted) return;
  final chosen = await showPanel<String>(
    context,
    (c) => SingleChildScrollView(
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        Padding(padding: const EdgeInsets.fromLTRB(22, 2, 22, 8), child: Text(t('Add to album'), style: c.type.titleMedium)),
        SheetItem(icon: LucideIcons.plus, label: t('New album'), onTap: () => Navigator.pop(c, '')),
        for (final a in albums) SheetItem(icon: a.mine ? LucideIcons.images : LucideIcons.users, label: a.name, onTap: () => Navigator.pop(c, a.id)),
      ]),
    ),
  );
  if (chosen == null || !context.mounted) return;
  if (chosen.isEmpty) {
    final made = await newAlbum(context, app, items: ids);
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
Future<List<String>?> pickPhotos(BuildContext context, App app, String title) => Navigator.push<List<String>>(
      context,
      MaterialPageRoute(
        builder: (_) => PhotosScreen(
          app: app,
          source: PhotoSource(
            title: title,
            pick: t('Add'),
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
      } else {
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

  Future<void> _rename() async {
    final name = await askText(context, title: t('Rename album'), label: t('Name'), confirm: t('Rename'), value: album.name);
    if (name == null || name.trim().isEmpty || name.trim() == album.name || !mounted) return;
    if (await guard(context, () => api.renameAlbum(album.id, name.trim()))) albumsChanged.value++;
  }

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

  Future<void> _add() async {
    final chosen = await pickPhotos(context, widget.app, t('Add to {album}', {'album': album.name}));
    if (chosen == null || chosen.isEmpty || !mounted) return;
    await guard(context, () async {
      final (added, skipped) = await api.addToAlbum(album.id, chosen);
      if (mounted && skipped > 0) say(context, t('{n} added, {m} could not go in', {'n': added, 'm': skipped}));
    });
    albumsChanged.value++;
  }

  void _share() => showPanel(context, (c) => _MembersPanel(api: api, album: album, members: members, onChanged: () async => albumsChanged.value++));

  @override
  Widget build(BuildContext context) {
    final who = album.mine ? (members.isEmpty ? t('Only you') : t('Shared with {names}', {'names': members.map((m) => m.name).join(', ')})) : t('From {name}', {'name': album.owner.name});
    return PhotosScreen(
      app: widget.app,
      source: PhotoSource(
        title: album.name,
        subtitle: who,
        load: (onPart) async {
          List<Node> staying(List<Node> all) => [for (final n in all) if (!_leaving.contains(n.id)) n];
          return staying(await api.albumItems(album.id, onPage: onPart == null ? null : (some) => onPart(staying(some))));
        },
        changes: albumsChanged,
        empty: album.canAdd ? t('Add photos here, or choose them on Photos and add them to this album.') : null,
        trailing: (c) => [
          if (album.mine) IconButton(key: const ValueKey('album-share'), tooltip: t('Share album'), icon: const Icon(LucideIcons.userPlus, size: 21), onPressed: _share),
          PopupMenuButton<String>(
            popUpAnimationStyle: quickMenu,
            tooltip: t('More actions'),
            icon: const Icon(LucideIcons.ellipsisVertical, size: 21),
            onSelected: (what) => switch (what) { 'rename' => _rename(), 'delete' => _delete(), _ => _leave() },
            itemBuilder: (c) => [
              if (album.mine) menuLine(c, 'rename', LucideIcons.pencil, t('Rename album')),
              if (album.mine) menuLine(c, 'delete', LucideIcons.trash2, t('Delete album'), danger: true) else menuLine(c, 'leave', LucideIcons.logOut, t('Leave album'), danger: true),
            ],
          ),
        ],
        fab: album.canAdd ? FloatingActionButton.extended(key: const ValueKey('album-add'), onPressed: _add, icon: const Icon(LucideIcons.imagePlus), label: Text(t('Add photos'))) : null,
        actions: (c, chosen, done) => [
          if (album.mine && chosen.length == 1) IconButton(tooltip: t('Make it the cover'), icon: const Icon(LucideIcons.imageUp), onPressed: () => _cover(chosen.single, done)),
          IconButton(key: const ValueKey('album-remove'), tooltip: t('Remove from album'), icon: const Icon(LucideIcons.imageMinus), onPressed: () => _remove(chosen, done)),
        ],
      ),
    );
  }
}

/// Who an album is shared with, whether each may add, and someone new by name. Only its owner sees this.
class _MembersPanel extends StatefulWidget {
  const _MembersPanel({required this.api, required this.album, required this.members, required this.onChanged});
  final Api api;
  final ServerAlbum album;
  final List<AlbumMember> members;
  final Future<void> Function() onChanged;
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

  Future<void> _reload() async {
    final (_, m) = await widget.api.album(widget.album.id);
    if (mounted) setState(() => members = m);
    await widget.onChanged();
  }

  Future<void> _add(String username) async {
    final name = username.trim();
    if (name.isEmpty) return;
    typing.clear();
    if (await guard(context, () => widget.api.shareAlbum(widget.album.id, name))) await _reload();
  }

  Future<void> _canAdd(AlbumMember m, bool v) async {
    if (!v) {
      // Taking the right away takes out what they put in (ADR 0034): said first.
      final sure = await askSure(context, title: t('Only looking, for {name}?', {'name': m.name}), body: t('The photos {name} put in leave the album.', {'name': m.name}), confirm: t('Only looking'));
      if (!sure || !mounted) return;
    }
    if (await guard(context, () => widget.api.shareAlbum(widget.album.id, m.username, canAdd: v))) await _reload();
  }

  Future<void> _out(AlbumMember m) async {
    final sure = await askSure(context, title: t('Remove {name} from the album?', {'name': m.name}), body: t('The photos {name} put in leave the album.', {'name': m.name}), confirm: t('Remove'));
    if (!sure || !mounted) return;
    if (await guard(context, () => widget.api.leaveAlbum(widget.album.id, m.id))) await _reload();
  }

  // The panel makes room for the keyboard already; here it was made a second time, and the names found were
  // pushed out of sight until the keyboard was closed (the owner, 2026-12-12). It scrolls, so that the picker
  // can bring what it found into sight, as the folder's share sheet does.
  @override
  Widget build(BuildContext context) => SingleChildScrollView(
        padding: const EdgeInsets.fromLTRB(Gap.screen, 2, Gap.screen, 16),
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          Text(t('Share album'), style: context.type.titleMedium),
          const SizedBox(height: 4),
          Text(t('They see this album only, and add their own photos to it when allowed.'), style: context.type.bodySmall),
          const SizedBox(height: 12),
          PeoplePicker(api: widget.api, controller: typing, chosen: {for (final m in members) m.username}, onPick: _add),
          const SizedBox(height: 8),
          for (final m in members)
            Padding(
              padding: const EdgeInsets.symmetric(vertical: 4),
              child: Row(children: [
                CircleAvatar(radius: 16, backgroundColor: context.kb.raised, child: Text(m.name.characters.first.toUpperCase(), style: context.type.labelLarge)),
                const SizedBox(width: 12),
                Expanded(
                  child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                    Text(m.name, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodyLarge),
                    Text(m.canAdd ? t('Can add photos') : t('Only looks'), style: context.type.bodySmall?.copyWith(color: context.kb.muted)),
                  ]),
                ),
                Switch(key: ValueKey('can-add-${m.username}'), value: m.canAdd, onChanged: (v) => _canAdd(m, v)),
                IconButton(tooltip: t('Remove {name}', {'name': m.name}), icon: Icon(LucideIcons.x, size: 18, color: context.kb.muted), onPressed: () => _out(m)),
              ]),
            ),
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
    Object? failed;
    for (final a in widget.albums) {
      try {
        final (_, members) = await widget.api.album(a.id);
        if (members.any((m) => m.username == name)) {
          already++;
          continue;
        }
        await widget.api.shareAlbum(a.id, name, canAdd: canAdd);
        added++;
      } catch (e) {
        failed = e;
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
    if (failed != null) say(context, failed is ApiError ? failed.message : '$failed', kind: Notice.error);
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
            Expanded(child: Text(t('Can add photos'), style: context.type.bodyMedium)),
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

class _PeopleScreenState extends State<PeopleScreen> {
  List<FacePerson>? people;
  bool off = false; // no faces looked for on the server
  bool hidden = false; // those taken off the list too
  final chosen = <String>{}; // a hold chooses, then a tap (K1727)

  @override
  void initState() {
    super.initState();
    peopleChanged.addListener(_load);
    _load();
  }

  @override
  void dispose() {
    peopleChanged.removeListener(_load);
    super.dispose();
  }

  Future<void> _load() async {
    await guard(context, () async {
      final (available, got) = await widget.app.api.people(hidden: hidden);
      if (mounted) {
        setState(() {
          off = !available;
          people = got;
          chosen.removeWhere((id) => !got.any((p) => p.id == id));
        });
      }
    });
  }

  Future<void> _showHidden(bool v) async {
    setState(() => hidden = v);
    await _load();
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
        body: list == null
            ? const Center(child: CircularProgressIndicator())
            : list.isEmpty
                // Turned off by the administrator, or no helper there: not "yet" (the owner, 2026-12-09).
                ? (off ? Empty(icon: LucideIcons.users, title: t('Faces are not looked for on this server')) : Empty(icon: LucideIcons.users, title: t('No people yet'), body: t('Faces are found in your photos in the background, a few at a time.')))
                : GridView.builder(
                    key: const ValueKey('people-grid'),
                    padding: EdgeInsets.fromLTRB(Gap.screen, 12, Gap.screen, navRoom(context) + 24),
                    gridDelegate: const SliverGridDelegateWithMaxCrossAxisExtent(maxCrossAxisExtent: 120, mainAxisSpacing: 18, crossAxisSpacing: 12, childAspectRatio: .8), // face and name: no count (the owner, 2026-11-24)
                    itemCount: list.length,
                    itemBuilder: (c, i) {
                      final p = list[i];
                      final on = chosen.contains(p.id);
                      return Tap(
                        key: ValueKey('person-${p.id}'),
                        onTap: () => choosing ? _flip(p) : Navigator.push(context, MaterialPageRoute(builder: (_) => PersonScreen(app: widget.app, person: p))),
                        onLongPress: () => _flip(p),
                        child: Opacity(
                          opacity: p.hidden ? .45 : 1,
                          child: Column(children: [
                            AspectRatio(
                              aspectRatio: 1,
                              child: Stack(fit: StackFit.expand, children: [
                                LayoutBuilder(builder: (c, box) => AnimatedScale(scale: on ? .86 : 1, duration: const Duration(milliseconds: 120), child: FaceCircle(api: widget.app.api, face: p.cover, size: box.maxWidth))),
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
                              child: Text(p.name.isEmpty ? t('Add a name') : p.name, maxLines: 1, overflow: TextOverflow.ellipsis, style: p.name.isEmpty ? context.type.bodySmall?.copyWith(color: context.kb.accent) : context.type.titleSmall),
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
          title: person.name.isEmpty ? t('Add a name') : person.name,
          onTitleTap: _name,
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
