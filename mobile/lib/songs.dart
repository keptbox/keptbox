import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'api.dart';
import 'i18n.dart';
import 'offline.dart';
import 'ui/widgets.dart' show formatCount;

/// How a song is shown wherever it is named (ADR 0077): as the file says, or by the names of the file and its folder.
extension SongNames on Node {
  String get songTitle => switch (song?.title) { final t? when t.isNotEmpty => t, _ => name.replaceFirst(RegExp(r'(?<=.)\.[^.]+$'), '') };
  String get songArtist => song?.artist ?? '';

  /// Its album, or the folder it lies in.
  String get songAlbum => switch (song) { null => '', final s => s.album.isNotEmpty ? s.album : s.folder };
  String get songLine => [songArtist, songAlbum].where((x) => x.isNotEmpty).join(' · ');
}

/// What stands small on the page of the song that plays (issue #4): "FLAC · 24-bit / 96 kHz", "MP3 · 320 kbps".
extension SoundLine on SongSound {
  String get line {
    var kilo = (rate / 1000).toStringAsFixed(3).replaceFirst(RegExp(r'\.?0+$'), '');
    if (const {'tr', 'de', 'es', 'pt', 'fr', 'ru'}.contains(I18n.language)) kilo = kilo.replaceFirst('.', ',');
    final often = rate > 0 ? t('{n} kHz', {'n': kilo}) : '';
    final more = bitrate > 0 ? t('{n} kbps', {'n': (bitrate / 1000).round()}) : [if (bits > 0) t('{n}-bit', {'n': bits}), if (often.isNotEmpty) often].join(' / ');
    return more.isEmpty ? format : '$format · $more';
  }
}

/// How the songs are written down, asked of the server once for each.
class SongSounds {
  static final _known = <String, SongSound>{};
  static const _endings = {'mp3': 'MP3', 'flac': 'FLAC', 'wav': 'WAV', 'aif': 'AIFF', 'aiff': 'AIFF', 'opus': 'Opus', 'ogg': 'OGG', 'oga': 'OGG', 'm4a': 'M4A', 'aac': 'AAC', 'wma': 'WMA', 'amr': 'AMR', 'mid': 'MIDI', 'midi': 'MIDI'};

  static String _key(Node n) => '${n.id} ${n.rev}';
  static SongSound? known(Node n) => _known[_key(n)];

  /// As far as the name goes: with no connection, or a server from before.
  static SongSound? byName(Node n) => switch (_endings[n.name.toLowerCase().split('.').last]) { final f? when n.name.contains('.') => SongSound(f), _ => null };

  static Future<SongSound?> of(Api? api, Node n) async {
    if (known(n) case final had?) return had;
    try {
      if ((await api?.photoDetails(n))?.sound case final said?) {
        if (_known.length > 2000) _known.clear();
        return _known[_key(n)] = said;
      }
    } catch (_) {} // what the name says does for now; asked again the next time
    return byName(n);
  }

  static void forget() => _known.clear();
}

/// An album, an artist or a folder with its songs, in the order they are played.
class SongGroup {
  SongGroup(this.key, this.name, this.line, this.songs);
  final String key, name;
  final String line; // under the name: whose album it is
  final List<Node> songs;

  /// The song whose picture stands for all.
  Node? get cover {
    for (final s in songs) {
      if (s.song?.cover ?? false) return s;
    }
    return null;
  }

  int get year => songs.fold(0, (y, s) => s.song == null || s.song!.year <= y ? y : s.song!.year);
  int get newest => songs.fold(0, (at, s) => s.mtime > at ? s.mtime : at);
}

const _accents = {
  'à': 'a', 'á': 'a', 'â': 'a', 'ã': 'a', 'ä': 'a', 'å': 'a', 'ā': 'a', 'ç': 'c', 'ć': 'c', 'č': 'c', 'è': 'e', 'é': 'e', 'ê': 'e', 'ë': 'e', 'ē': 'e', 'ə': 'e', 'ğ': 'g', //
  'ì': 'i', 'í': 'i', 'î': 'i', 'ï': 'i', 'ı': 'i', 'İ': 'i', 'ñ': 'n', 'ń': 'n', 'ò': 'o', 'ó': 'o', 'ô': 'o', 'õ': 'o', 'ö': 'o', 'ø': 'o', 'ś': 's', 'ş': 's', 'š': 's', 'ß': 'ss', //
  'ù': 'u', 'ú': 'u', 'û': 'u', 'ü': 'u', 'ū': 'u', 'ý': 'y', 'ÿ': 'y', 'ź': 'z', 'ż': 'z', 'ž': 'z', 'ł': 'l', 'æ': 'ae', 'œ': 'oe', '\u0307': '',
};
final _accent = RegExp('[${_accents.keys.join()}]');

/// Small letters without their marks, to search and to order by.
String plain(String s) => s.toLowerCase().replaceAllMapped(_accent, (m) => _accents[m[0]]!);

/// All the songs of the account, in one place for the pages of Music: last time's at once, then the server's, a part at
/// a time.
class SongLibrary extends ChangeNotifier {
  static SongLibrary instance = SongLibrary();
  static const orders = ['title', 'artist', 'album', 'new'];
  static const _sortKey = 'songs-sort', _kept = 'songs', _keptOwn = 'song-albums';

  List<Node>? songs; // null until something is known
  List<ServerAlbum> own = []; // the albums of songs people made (ADR 0094)
  bool loading = false, stale = false; // stale: the server did not answer, these are last time's
  Object? failed;
  String sort = 'title';
  int _round = 0, _ownRound = 0;

  Future<void> load(Api api) async {
    final round = ++_round;
    loading = true;
    failed = null;
    if (songs == null) {
      final p = await SharedPreferences.getInstance(), order = p.getString(_sortKey);
      if (orders.contains(order)) sort = order!;
      final had = (await Offline.instance.answer(_kept))?['items'];
      if (round != _round) return;
      if (await Offline.instance.answer(_keptOwn) case final j? when own.isEmpty) own = Api.musicAlbumsFrom(j);
      if (round != _round) return;
      if (had is List && had.isNotEmpty) songs = [for (final j in had) Node.fromJson(Map<String, dynamic>.from(j as Map))];
    }
    notifyListeners();
    unawaited(loadOwn(api));
    final before = songs?.length ?? 0;
    try {
      await for (final (got, all) in api.browseInParts(type: 'audio', sort: 'name')) {
        if (round != _round) return;
        // What is known already does not shrink while the parts come.
        if (all == null && got.length < before) continue;
        songs = got;
        if (all == null) notifyListeners();
      }
      stale = false;
      unawaited(Offline.instance.saveAnswer(_kept, {'items': [for (final s in songs ?? const <Node>[]) s.toJson()]}));
    } catch (e) {
      if (round != _round) return;
      failed = e;
      stale = true;
    }
    loading = false;
    notifyListeners();
  }

  Future<void> loadOwn(Api api) async {
    final round = ++_ownRound;
    try {
      final j = await api.musicAlbumsAnswer();
      if (round != _ownRound) return;
      own = Api.musicAlbumsFrom(j);
      notifyListeners();
      await Offline.instance.saveAnswer(_keptOwn, j);
    } catch (_) {} // last time's stay, as the songs do
  }

  Future<void> order(String by) async {
    sort = by;
    notifyListeners();
    await (await SharedPreferences.getInstance()).setString(_sortKey, by);
  }

  /// Gone to the trash or the locked folder: out of the lists at once.
  void without(Set<String> ids) {
    songs = [for (final s in songs ?? const <Node>[]) if (!ids.contains(s.id)) s];
    notifyListeners();
  }

  /// Signed out.
  void forget() {
    _round++;
    _ownRound++;
    songs = failed = null;
    own = [];
    loading = stale = false;
    notifyListeners();
  }

  /// Those that match every word of [query], in the order chosen.
  static List<Node> pick(List<Node> songs, String query, String sort) {
    final words = plain(query).split(' ').where((w) => w.isNotEmpty).toList();
    final found = <(Node, String)>[];
    for (final s in songs) {
      if (words.isNotEmpty) {
        final said = plain('${s.songTitle} ${s.songLine} ${s.song?.by ?? ''}');
        if (!words.every(said.contains)) continue;
      }
      found.add((s, sort == 'new' ? '' : _order(s, sort)));
    }
    sort == 'new' ? found.sort((a, b) => b.$1.mtime.compareTo(a.$1.mtime)) : found.sort((a, b) => a.$2.compareTo(b.$2));
    return [for (final f in found) f.$1];
  }

  static String _place(Node s) => '${'${s.song?.disc ?? 0}'.padLeft(4, '0')}${'${s.song?.track ?? 0}'.padLeft(6, '0')} ${plain(s.songTitle)}';

  // What says nothing of an artist comes after all that do.
  static String _order(Node s, String by) => switch (by) {
        'artist' => '${s.songArtist.isEmpty ? '\uffff' : plain(s.songArtist)}\u0000${plain(s.songAlbum)}\u0000${_place(s)}',
        'album' => '${s.songAlbum.isEmpty ? '\uffff' : plain(s.songAlbum)}\u0000${_place(s)}',
        _ => plain(s.songTitle),
      };

  static List<Node> _sorted(List<Node> songs, String Function(Node) by) => [for (final x in ([for (final s in songs) (s, by(s))]..sort((a, b) => a.$2.compareTo(b.$2)))) x.$1];

  /// Songs of one album: called the same, and by the same (the file says whose album it is), or else in one folder or by
  /// one artist. What says no album goes by its folder.
  static List<SongGroup> albumsOf(List<Node> songs) {
    final found = <String, List<Node>>{}, of = <String, String>{};
    for (final s in songs) {
      final i = s.song, name = plain(i?.album ?? '');
      final keys = name.isEmpty
          ? ['in\u0000${s.parentId}']
          : i!.by.isNotEmpty
              ? ['$name\u0000by\u0000${plain(i.by)}']
              : ['$name\u0000in\u0000${s.parentId}', if (i.artist.isNotEmpty) '$name\u0000of\u0000${plain(i.artist)}'];
      final key = keys.map((k) => of[k]).nonNulls.firstOrNull ?? keys.first;
      for (final k in keys) {
        of[k] ??= key;
      }
      (found[key] ??= []).add(s);
    }
    return [
      for (final MapEntry(:key, value: list) in found.entries)
        SongGroup(key, list.first.songAlbum.isEmpty ? t('Unknown album') : list.first.songAlbum, _whose(list), _sorted(list, list.first.song?.album.isNotEmpty ?? false ? _place : _file)),
    ];
  }

  static String _file(Node s) => plain(s.name);

  static String _whose(List<Node> list) {
    if (list.first.song?.by case final by? when by.isNotEmpty) return by;
    final artists = {for (final s in list) if (s.songArtist.isNotEmpty) plain(s.songArtist)};
    return artists.isEmpty ? '' : artists.length > 1 ? t('Various artists') : list.firstWhere((s) => s.songArtist.isNotEmpty).songArtist;
  }

  static List<SongGroup> artistsOf(List<Node> songs) {
    final found = <String, List<Node>>{}, names = <String, String>{};
    for (final s in songs) {
      final by = s.song?.by ?? '', name = by.isNotEmpty ? by : s.songArtist, key = plain(name);
      names[key] ??= name;
      (found[key] ??= []).add(s);
    }
    return [for (final MapEntry(:key, value: list) in found.entries) SongGroup(key, key.isEmpty ? t('Unknown artist') : names[key]!, songCount(list.length), _sorted(list, (s) => _order(s, 'album')))];
  }

  /// The album a song is in, out of [songs]; one that is not among them comes along.
  static SongGroup albumOf(List<Node> songs, Node song) => albumsOf(_with(songs, song)).firstWhere((g) => g.songs.any((s) => s.id == song.id));

  // What stands between two who sing together. Ann is not Anna.
  static final _together = RegExp(r'^(\s*[,;/&+×]|\s+(feat|ft|featuring|with|vs|x|and|ve|und|et|y|e)\b)');
  static bool _sings(String artist, String by) => by.isNotEmpty && artist.startsWith(by) && (artist.length == by.length || _together.hasMatch(artist.substring(by.length)));

  /// Everything by whoever sings a song: also what lies in an album of many, and what they sing with others.
  static SongGroup byArtist(List<Node> songs, Node song) {
    final by = song.song?.by ?? '', name = _sings(plain(song.songArtist), plain(by)) ? by : song.songArtist, key = plain(name);
    final list = [for (final s in _with(songs, song)) if (plain(s.songArtist) == key || plain(s.song?.by ?? '') == key) s];
    return SongGroup(key, name, songCount(list.length), _sorted(list, (s) => _order(s, 'album')));
  }

  static List<Node> _with(List<Node> songs, Node song) => songs.any((s) => s.id == song.id) ? songs : [...songs, song];

  static List<SongGroup> foldersOf(List<Node> songs) {
    final found = <String, List<Node>>{};
    for (final s in songs) {
      (found[s.parentId ?? ''] ??= []).add(s);
    }
    return [for (final MapEntry(:key, value: list) in found.entries) SongGroup(key, list.first.song?.folder ?? '', songCount(list.length), _sorted(list, _file))];
  }

  /// Albums, artists or folders in the order chosen for the songs: by name, whose they are, or the newest first.
  static List<SongGroup> arranged(List<SongGroup> groups, String sort) {
    if (sort == 'new') return groups..sort((a, b) => b.newest.compareTo(a.newest));
    String by(SongGroup g) => '${g.key.isEmpty ? '\uffff' : ''}${sort == 'artist' ? '${plain(g.line)}\u0000' : ''}${plain(g.name)}';
    final keys = {for (final g in groups) g: by(g)};
    return groups..sort((a, b) => keys[a]!.compareTo(keys[b]!));
  }
}

String songCount(int n) => n == 1 ? t('1 song') : t('{n} songs', {'n': formatCount(n)});
