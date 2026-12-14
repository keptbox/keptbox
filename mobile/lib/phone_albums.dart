import 'dart:convert';

import 'package:shared_preferences/shared_preferences.dart';

import 'api.dart';
import 'camera_backup.dart';
import 'names.dart';

// The phone's albums chosen for backup become albums on the server too, of the same name (K1713, the
// owner's wish): what is in "Holiday" on the phone is in "Holiday" on KeptBox, wherever its files went.
// Nothing is moved or copied: an album only points at the files the backup sent (ADR 0034).
//
// - Each phone album is made once. One its owner deleted on the server stays deleted: that was a choice.
// - A photo joins once it is on the server, found by its name in the folder it went to; one the phone
//   already said is in is not asked for again, so a run with nothing new asks the server nothing.
// - The phone remembers per server and account, so another server is not told of albums it never had.

/// On unless turned off on the Backup page.
const albumsAsAlbumsKey = 'phone-albums-as-albums';

const _batch = 1000; // the server's most at once (drive.MaxAlbumAdd)

String _key(Api api, String rootId) => 'phone-albums@${api.base}@$rootId';

/// What the phone knows of one of its albums on the server.
class _Link {
  _Link(this.album, this.added, {this.gone = false});
  factory _Link.fromJson(Map<String, dynamic> j) => _Link(j['album'], {...(j['added'] as List? ?? const []).cast<String>()}, gone: j['gone'] == true);
  String? album;
  final Set<String> added; // phone ids already in it
  bool gone;
  Map<String, dynamic> toJson() => {'album': album, 'added': added.toList(), if (gone) 'gone': true};
}

/// Puts what the backup found of each album into its album on the server, making it when needed. [found]
/// is each album with its photos and the folder they go to; [places] the folders' ids by path. Answers how
/// many photos went in. Fails quietly: an album left out now is tried again next run.
Future<int> syncPhoneAlbums(Api api, String rootId, List<(Album, List<MediaItem>, String)> found, Map<String, String> places) async {
  final prefs = await SharedPreferences.getInstance();
  await prefs.reload();
  if (!(prefs.getBool(albumsAsAlbumsKey) ?? true)) return 0;
  final key = _key(api, rootId);
  final links = <String, _Link>{
    for (final e in (jsonDecode(prefs.getString(key) ?? '{}') as Map<String, dynamic>).entries) e.key: _Link.fromJson(e.value),
  };
  Future<void> save() => prefs.setString(key, jsonEncode({for (final e in links.entries) e.key: e.value.toJson()}));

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
    final link = links[album.id] ??= _Link(null, {});
    if (link.gone) continue;
    final fresh = [for (final m in media) if (!link.added.contains(m.id)) m];
    if (fresh.isEmpty) continue;
    final names = await listing(dest);
    if (names == null) continue;
    final there = <(String, String)>[ // phone id, server id
      for (final m in fresh)
        if (names[serverName(m.name).toLowerCase()] case final id?) (m.id, id),
    ];
    if (there.isEmpty) continue;
    try {
      final id = link.album ??= (await api.createAlbum(album.name)).id;
      await save();
      for (var i = 0; i < there.length; i += _batch) {
        final part = there.skip(i).take(_batch).toList();
        final (added, _) = await api.addToAlbum(id, [for (final p in part) p.$2]);
        total += added;
        link.added.addAll(part.map((p) => p.$1));
        await save();
      }
    } on ApiError catch (e) {
      if (e.status == 404 && link.album != null) {
        link.gone = true; // deleted on the server: not made again
        await save();
      }
    }
  }
  return total;
}
