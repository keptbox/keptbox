import 'dart:convert';

import 'package:shared_preferences/shared_preferences.dart';

import 'api.dart';
import 'camera_backup.dart';
import 'long_lists.dart';
import 'names.dart';
import 'phone_copies.dart';

// The phone's albums chosen for backup become albums on the server too, of the same name (K1713, the
// owner's wish): what is in "Holiday" on the phone is in "Holiday" on KeptBox, wherever its files went.
// Nothing is moved or copied: an album only points at the files the backup sent (ADR 0034).
//
// - An album of one's own there with the same name is that album: it is filled, not made a second time. A library
//   brought in from another program has its albums already (the owner, 2026-12-22).
// - Those this app did make a second time, before it knew that, are put together once: the photos go into the other
//   one, and the app's own is taken away when all of them are there. Files are never touched.
// - Each phone album is made once. One its owner deleted on the server stays deleted: that was a choice.
// - A photo joins once it is on the server: the backup knows which file there is this photo, wherever it is. One from
//   before it wrote that down is found by its name in the folder it went to. One the phone already said is in is not
//   asked for again, so a run with nothing new asks the server nothing.
// - The phone remembers per server and account, so another server is not told of albums it never had.

/// On unless turned off on the Backup page.
const albumsAsAlbumsKey = 'phone-albums-as-albums';

/// Off unless turned on there: an album with nothing to put in it is not made.
const emptyAlbumsKey = 'phone-albums-empty-too';

const _batch = 1000; // the server's most at once (drive.MaxAlbumAdd)

String _key(Api api, String rootId) => 'phone-albums@${api.base}@$rootId';

final _file = LongMap('phone-albums.json');

/// What the phone knows of one of its albums on the server.
class _Link {
  _Link(this.album, this.added, {this.gone = false, this.looked = false});
  factory _Link.fromJson(Map<String, dynamic> j) => _Link(j['album'], {...(j['added'] as List? ?? const []).cast<String>()}, gone: j['gone'] == true, looked: j['looked'] == true);
  String? album;
  final Set<String> added; // phone ids already in it
  bool gone;
  bool looked; // it is known not to be a second one of a name
  Map<String, dynamic> toJson() => {'album': album, 'added': added.toList(), if (gone) 'gone': true, if (looked) 'looked': true};
}

String _named(String name) => name.trim().toLowerCase();

/// The server went back to a backup (ADR 0138): an album it has no more is made again, unless it was deleted there before, and the photos
/// that were [lost] go into theirs once more.
Future<void> albumsWentBack(Api api, String rootId, Set<String> lost) async {
  final all = await _file.read() ?? {}, key = _key(api, rootId);
  if (all[key] case final Map<String, dynamic> links when links.isNotEmpty) {
    final mine = {for (final a in await api.albums()) if (a.mine) a.id};
    all[key] = {
      for (final e in links.entries)
        e.key: switch (_Link.fromJson(e.value)) {
          _Link(gone: false, :final album?) when !mine.contains(album) => _Link(null, {}),
          final link => link..added.removeAll(lost),
        }.toJson(),
    };
    await _file.write(all);
  }
}

/// Puts what the backup found of each album into its album on the server, making it when needed. [found]
/// is each album with its photos and the folder they go to; [places] the folders' ids by path. Answers how
/// many photos went in. Fails quietly: an album left out now is tried again next run.
Future<int> syncPhoneAlbums(Api api, String rootId, List<(Album, List<MediaItem>, String)> found, Map<String, String> places) async {
  final prefs = await SharedPreferences.getInstance();
  await prefs.reload();
  if (!(prefs.getBool(albumsAsAlbumsKey) ?? true)) return 0;
  final key = _key(api, rootId);
  final all = await _file.read() ?? {}, old = prefs.getString(key); // among the settings until 0.9.0
  final empties = prefs.getBool(emptyAlbumsKey) ?? false;
  final links = <String, _Link>{
    for (final e in (all[key] as Map<String, dynamic>? ?? jsonDecode(old ?? '{}') as Map<String, dynamic>).entries) e.key: _Link.fromJson(e.value),
  };
  Future<void> save() async {
    all[key] = {for (final e in links.entries) e.key: e.value.toJson()};
    if (await _file.write(all) && prefs.containsKey(key)) await prefs.remove(key);
  }

  List<ServerAlbum>? own; // one's own albums there, asked for once, when it matters
  Future<List<ServerAlbum>> mine() async => own ??= [for (final a in await api.albums()) if (a.mine) a];
  // Another album of one's own of that name, the fullest; not one that another album of the phone goes into.
  Future<ServerAlbum?> another(String name, _Link link) async {
    final taken = {for (final l in links.values) if (!identical(l, link)) l.album};
    final same = [for (final a in await mine()) if (_named(a.name) == _named(name) && a.id != link.album && !taken.contains(a.id)) a]..sort((a, b) => b.count.compareTo(a.count));
    return same.firstOrNull;
  }

  final photos = <String, String>{}; // phone id → server id, as the backup wrote it down
  final listings = <String, Map<String, String>?>{}; // a folder's files: name → id
  Future<Map<String, String>?> listing(String dest) async {
    if (listings.containsKey(dest)) return listings[dest];
    final folder = places[dest];
    Map<String, String>? names;
    if (folder != null) {
      try {
        names = {for (final n in await api.children(folder)) if (!n.isDir) n.name.toLowerCase(): n.id};
      } on ApiError {
        names = null; // gone, or the server is away: next time
      }
    }
    return listings[dest] = names;
  }

  var total = 0;
  for (final (album, media, dest) in found) {
    if (album.madeByPhone) continue;
    final link = links[album.id] ??= _Link(null, {});
    if (link.gone && link.looked) continue;
    try {
      if (!link.looked && link.album != null) {
        final made = (await mine()).where((a) => a.id == link.album).firstOrNull;
        // The second one was deleted there, by hand: what comes new goes into the one that was kept.
        if (made == null) {
          if (await another(album.name, link) case final other?) {
            link
              ..album = other.id
              ..gone = false;
          }
        }
        // Renamed there since, or shared with someone: it is not just this app's own any more.
        if (made != null && made.members == 0 && _named(made.name) == _named(album.name)) {
          if (await another(album.name, link) case final other?) {
            if (!await _putTogether(api, made.id, other.id)) continue; // both stay, until the next run
            link.album = other.id;
            own = null;
          }
        }
        link.looked = true;
        await save();
        if (link.gone) continue;
      }
      final fresh = [for (final m in media) if (!link.added.contains(m.id)) m];
      if (fresh.isEmpty && (link.album != null || !empties)) continue;
      if (photos.isEmpty) {
        for (final MapEntry(key: node, value: r) in (await PhoneCopies.instance.receipts(const {}, keepTrashed: true)).entries) {
          photos[r.asset] = node; // the last one written counts
        }
      }
      final names = fresh.every((m) => photos.containsKey(m.id)) ? const <String, String>{} : await listing(dest) ?? const <String, String>{};
      final there = <(String, String)>[ // phone id, server id
        for (final m in fresh)
          if (photos[m.id] ?? names[serverName(m.name).toLowerCase()] case final id?) (m.id, id),
      ];
      if (there.isEmpty && (link.album != null || !empties)) continue;
      var made = false; // by this run, just now
      if (link.album == null) {
        final other = await another(album.name, link);
        made = other == null;
        link
          ..album = (other ?? await api.createAlbum(album.name)).id
          ..looked = true;
        await save();
      }
      var into = 0;
      for (var i = 0; i < there.length; i += _batch) {
        final part = there.skip(i).take(_batch).toList();
        final (added, _) = await api.addToAlbum(link.album!, [for (final p in part) p.$2]);
        total += added;
        into += added;
        link.added.addAll(part.map((p) => p.$1));
      }
      // The server took none of them: they are in its trash, or no photos. The album made for them would stay empty (the
      // owner, 2026-12-23), so it goes again, and is made when a photo comes that can go in.
      if (made && into == 0 && !empties) {
        await api.deleteAlbum(link.album!);
        link.album = null;
      }
      await save(); // cut off before this, they are sent again, and the server has them already
    } on ApiError catch (e) {
      if (e.status == 404 && link.album != null) {
        link.gone = true; // deleted on the server: not made again
        await save();
      }
    }
  }
  return total;
}

/// Everything of album [from] into [into], and [from] away, once the server says all of it is there.
Future<bool> _putTogether(Api api, String from, String into) async {
  Future<Set<String>> items(String id) async => {for (final n in await api.albumItems(id)) n.id};
  final all = await items(from), there = await items(into);
  final missing = all.difference(there).toList();
  for (var i = 0; i < missing.length; i += _batch) {
    await api.addToAlbum(into, missing.skip(i).take(_batch).toList());
  }
  if (missing.isNotEmpty && !(await items(into)).containsAll(all)) return false;
  await api.deleteAlbum(from);
  return true;
}
