import 'dart:convert';

import 'package:shared_preferences/shared_preferences.dart';

import 'api.dart';

/// Where what is added goes, chosen in the + menu (ADR 0080): a folder of one's own, one somebody shares with this person,
/// or an album more than one person puts pictures into.
class PutWhere {
  const PutWhere(this.id, this.name, {this.album = false, this.shared = false});
  static PutWhere? _read(Object? j) => j is Map && j['id'] is String && j['name'] is String ? PutWhere(j['id'], j['name'], album: j['album'] == true, shared: j['shared'] == true) : null;

  final String id, name;
  final bool album, shared;
  Map<String, dynamic> _json() => {'id': id, 'name': name, if (album) 'album': true, if (shared) 'shared': true};
  bool same(PutWhere? o) => o != null && o.id == id && o.album == album;

  // "camera-": goes with the account on signing out, as the backup's own.
  static const _key = 'camera-put-where', _most = 3;

  /// The places used last, the newest first.
  static Future<List<PutWhere>> recent() async {
    try {
      final kept = jsonDecode((await SharedPreferences.getInstance()).getString(_key) ?? '[]') as List;
      return [for (final j in kept) ?_read(j)];
    } on FormatException {
      return const [];
    }
  }

  Future<void> remember() async {
    final all = [this, for (final w in await recent()) if (!same(w)) w].take(_most);
    await (await SharedPreferences.getInstance()).setString(_key, jsonEncode([for (final w in all) w._json()]));
  }

  /// The places others share with this person where they may add: folders, and albums. Null: the server did not say.
  static Future<List<PutWhere>?> ofOthers(Api api) async {
    try {
      final (got, albums) = await (api.sharedWithMe(), api.albums()).wait;
      return [
        for (final f in got['folders'] as List)
          if (Rights.fromJson(f as Map).add) PutWhere(f['node']['id'] as String, f['node']['name'] as String, shared: true),
        for (final a in albums)
          if (a.canAdd && (!a.mine || a.members > 0)) PutWhere(a.id, a.name, album: true, shared: true),
      ];
    } catch (_) {
      return null;
    }
  }

  /// What to offer: those used last, then the shared ones not among them. An album that is shared no longer is left out
  /// once the server has said so ([others] not null).
  static List<PutWhere> offered(List<PutWhere> recent, List<PutWhere>? others) => [
        for (final w in recent)
          if (!w.album || others == null || others.any(w.same)) others?.where(w.same).firstOrNull ?? w,
        for (final w in others ?? const <PutWhere>[])
          if (!recent.any(w.same)) w,
      ];
}

/// What a photo or video just taken is called: by its time, as cameras do. The phone hands it over as "ddda37f8-….jpg".
String shotName(String path, {required bool video, DateTime? at}) {
  final stamp = (at ?? DateTime.now()).toIso8601String().substring(0, 19).replaceAll(RegExp('[-:]'), '').replaceFirst('T', '_');
  final file = path.substring(path.lastIndexOf('/') + 1);
  return '${video ? 'VID' : 'IMG'}_$stamp${file.contains('.') ? file.substring(file.lastIndexOf('.')) : (video ? '.mp4' : '.jpg')}';
}
