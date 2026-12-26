import 'dart:convert';

import 'package:flutter/services.dart' show PlatformException;
import 'package:shared_preferences/shared_preferences.dart';

import 'api.dart';
import 'camera_backup.dart' show Album, cameraFolder, findPlace, folderAt;
import 'names.dart';
import 'phone_copies.dart';
import 'phone_media.dart' show PhoneLibrary;
import 'shared_place.dart';

// How the phone's photos lie on the server (ADR 0107): all in one main folder, and in it folders for the albums, for the
// dates, for both, or none. An album can have a folder of its own instead; those by date are in that one then.

/// Folders by date. Numbers, so that they lie in their order in any language.
enum DateFolders {
  none(''), year('yyyy'), month('yyyy/MM'), day('yyyy/MM/dd'), dayInYear('yyyy/yyyy-MM-dd');

  const DateFolders(this.pattern);
  final String pattern; // as the server takes it (POST /photos/arrange)

  List<String> of(DateTime at) => this == none
      ? const []
      : pattern.replaceAll('yyyy', '${at.year}'.padLeft(4, '0')).replaceAll('MM', '${at.month}'.padLeft(2, '0')).replaceAll('dd', '${at.day}'.padLeft(2, '0')).split('/');
}

/// Where the photos of one album go: [folder] stays, and is asked after when things that went there are gone; the rest is
/// below it, by date and by album.
class AlbumPlace {
  const AlbumPlace(this.folder, {this.last});
  final String folder;
  final String? last; // the album's folder, in those by date

  List<String> below(List<String> dates) => [...dates, ?last];
}

class PhotoLayout {
  const PhotoLayout({this.main, this.albums = true, this.dates = DateFolders.none, this.dateFirst = false});

  /// The folder all albums go into, as a path from My files ("" is that itself) or a [SharedPlace]. Null: nobody chose
  /// one yet, and each album has a place of its own, as before there was this.
  final String? main;
  final bool albums, dateFirst;
  final DateFolders dates;

  /// Both kinds of folders are there, so that one of them has to come first.
  bool get both => albums && dates != DateFolders.none;

  PhotoLayout copyWith({String? main, bool? albums, DateFolders? dates, bool? dateFirst}) =>
      PhotoLayout(main: main ?? this.main, albums: albums ?? this.albums, dates: dates ?? this.dates, dateFirst: dateFirst ?? this.dateFirst);

  /// Where [album] goes, which has the folder [own] to itself, or none.
  AlbumPlace of(String album, String? own) {
    final top = main, name = serverName(album);
    if (own != null || top == null) return AlbumPlace(own ?? cameraFolder);
    if (!albums) return AlbumPlace(top);
    return both && dateFirst ? AlbumPlace(top, last: name) : AlbumPlace(top.isEmpty ? name : '$top/$name');
  }

  Map<String, dynamic> toJson() => {'main': main, 'albums': albums, 'dates': dates.name, 'date_first': dateFirst};
  static PhotoLayout fromJson(Map j) =>
      PhotoLayout(main: j['main'], albums: j['albums'] != false, dates: DateFolders.values.asNameMap()[j['dates']] ?? DateFolders.none, dateFirst: j['date_first'] == true);

  @override
  bool operator ==(Object other) => other is PhotoLayout && other.main == main && other.albums == albums && other.dates == dates && other.dateFirst == dateFirst;
  @override
  int get hashCode => Object.hash(main, albums, dates, dateFirst);
}

// Forgotten with the account, as everything that begins so ([forgetPhone]).
const _layoutKey = 'camera-layout', _datesKey = 'camera-sorted', _beforeKey = 'camera-places-before', _newKey = 'camera-places-new';

/// The one chosen, or as it was before there was a choice.
Future<PhotoLayout> loadLayout() async {
  final p = await SharedPreferences.getInstance();
  await p.reload(); // the app and the background task are separate processes of Dart
  final saved = p.getString(_layoutKey);
  return saved == null ? PhotoLayout(dates: DateFolders.values.asNameMap()[p.getString(_datesKey)] ?? DateFolders.none) : PhotoLayout.fromJson(jsonDecode(saved));
}

Future<void> saveLayout(PhotoLayout l) async => (await SharedPreferences.getInstance()).setString(_layoutKey, jsonEncode(l.toJson()));

/// A layout with the albums that have a folder of their own, by their id.
typedef Laid = ({PhotoLayout layout, Map<String, String> own});

/// How the albums lie now, in words of a main folder: until one was chosen each had a place of its own, most of them under
/// their name in My files. That is what My files as the main folder is, and what else was chosen is an album's own folder.
Laid laidNow(PhotoLayout saved, Map<String, String> places, Iterable<Album> albums) {
  if (saved.main != null) return (layout: saved, own: places);
  final now = saved.copyWith(main: '');
  return (
    layout: now,
    own: {
      for (final a in albums)
        if ((places[a.id] ?? cameraFolder) case final at when at != now.of(a.name, null).folder) a.id: at,
    },
  );
}

/// A folder photos went to before the layout was changed.
class PlaceBefore {
  const PlaceBefore(this.folder, {this.album, this.flat = false});
  final String folder;
  final String? album; // null: of several, and the folder does not say which
  final bool flat; // there were none by date below it: what is in such folders there is not from here

  Map<String, dynamic> toJson() => {'folder': folder, 'album': album, 'flat': flat};
  static PlaceBefore fromJson(Map j) => PlaceBefore(j['folder'], album: j['album'], flat: j['flat'] == true);
}

/// Where the photos of [albums] went with [laid]; not what lies in the folders of others, which is not ours to put in order.
List<PlaceBefore> placesOf(Laid laid, Iterable<Album> albums) => _together([
      for (final a in albums)
        if (laid.layout.of(a.name, laid.own[a.id]) case final at when SharedPlace.of(at.folder) == null)
          PlaceBefore(at.folder, album: at.last == null && at.folder != laid.layout.main ? serverName(a.name) : null, flat: laid.layout.dates == DateFolders.none && at.last == null),
    ]);

/// Each folder once. One that several albums went to does not say whose a photo is.
List<PlaceBefore> _together(Iterable<PlaceBefore> all) {
  final by = <String, PlaceBefore>{};
  for (final b in all) {
    final key = b.folder.toLowerCase(), had = by[key];
    by[key] = had == null ? b : PlaceBefore(had.folder, album: had.album == b.album ? had.album : null, flat: had.flat && b.flat);
  }
  return by.values.toList();
}

/// The folders that may still hold photos from before.
Future<List<PlaceBefore>> placesBefore() async {
  final saved = (await SharedPreferences.getInstance()).getString(_beforeKey);
  return saved == null ? const [] : [for (final j in jsonDecode(saved) as List) PlaceBefore.fromJson(j)];
}

Future<void> forgetPlacesBefore() async => (await SharedPreferences.getInstance()).remove(_beforeKey);

/// Folders nothing was sent to yet when they were chosen: one that is not there is not one that was deleted, and nothing
/// is sent again for it. Kept apart from the ids of those that are there ([Phone.placeIds]), which a backup that goes on
/// just then writes down as it knew them.
Future<List<String>> placesNew() async => (await SharedPreferences.getInstance()).getStringList(_newKey) ?? const [];

/// From [now] to [next] for [albums], all that were ever sent: what comes from now on goes there, and where the photos were
/// so far is remembered.
Future<void> changeLayout(Laid now, Laid next, Iterable<Album> albums, {required Future<void> Function(Map<String, String>) saveOwn}) async {
  final p = await SharedPreferences.getInstance();
  await p.setString(_beforeKey, jsonEncode([for (final b in _together([...await placesBefore(), ...placesOf(now, albums)])) b.toJson()]));
  await p.setStringList(_newKey, {
    ...await placesNew(),
    for (final a in albums)
      if (next.layout.of(a.name, next.own[a.id]).folder case final at when SharedPlace.of(at) == null) at,
  }.toList());
  await saveOwn(next.own);
  await saveLayout(next.layout);
}

/// Where the server puts what it brings over from Immich, by year (immichFolder in server/internal/importer).
const immichFolder = 'From Immich';

/// What is asked of the server to have the photos from before lie as they would now: out of the folders they went to, and
/// out of the main one and Immich's, where photos lie that no phone sent. Null when nothing is to be asked: none of these
/// is there, or the main folder is somebody else's.
Future<Map<String, dynamic>?> arrangement(Api api, String rootId, Laid laid, Iterable<Album> albums, Map<String, String> places) async {
  final l = laid.layout, main = l.main;
  if (main == null) return null;
  final own = {for (final a in albums) serverName(a.name).toLowerCase(): ?laid.own[a.id]};
  final made = <String, Future<String>>{};
  Future<String> id(String folder) => made[folder] ??= folderAt(api, rootId, folder);
  // Found before any folder is made for this. My files itself is not looked through: what lies loose there is anything.
  final here = <String>[];
  for (final folder in [if (main.isNotEmpty) main, immichFolder]) {
    if (SharedPlace.of(main) != null) break;
    final known = places[folder], at = await findPlace(api, rootId, folder, (known ?? '').isEmpty ? null : known);
    if (at.id case final id? when !at.gone && id.isNotEmpty && !here.contains(id)) here.add(id);
  }
  final from = <Map<String, dynamic>>[];
  for (final b in await placesBefore()) {
    final its = b.album == null ? null : own[b.album!.toLowerCase()], into = its ?? main;
    if (SharedPlace.of(into) != null) continue; // what others are to see goes there from the phone
    final known = places[b.folder];
    final was = b.folder.isEmpty ? (gone: false, id: rootId) : await findPlace(api, rootId, b.folder, (known ?? '').isEmpty ? null : known);
    if (was.gone || was.id == null) continue;
    from.add({'id': was.id, 'into': await id(into), 'album': ?b.album, if (its != null) 'own': true, if (b.flat) 'flat': true});
  }
  for (final at in here) {
    from
      ..removeWhere((f) => f['id'] == at && f['own'] != true)
      ..add({'id': at, 'into': await id(main)});
  }
  if (from.isEmpty) return null;
  return {
    'from': from.take(_most).toList(),
    'albums': {for (final a in albums) serverName(a.name)}.take(_most).toList(),
    'album': l.albums,
    'date': l.dates.pattern,
    'date_first': l.dateFirst,
    'offset': DateTime.now().timeZoneOffset.inMinutes,
  };
}

const _most = 2000; // the server's most at once

/// The albums with a folder of their own, by name, and which that is: what is found of them in the main one goes there.
Future<Map<String, String>> apart(Api api, String rootId, Laid laid, Iterable<Album> albums) async => {
      for (final a in albums)
        if (laid.own[a.id] case final own? when SharedPlace.of(own) == null) serverName(a.name): await folderAt(api, rootId, own),
    };

/// Tells the server which album of the phone each photo is of that it has: of those that were there already when the backup
/// came to them, it does not know. Answers of how many that was new.
Future<int> sayAlbums(Api api, Iterable<Album> albums) async {
  final there = await PhoneCopies.instance.assets(), seen = <String>{};
  if (there.isEmpty) return 0;
  var part = <String, List<String>>{}, n = 0, noted = 0;
  Future<void> say() async {
    if (n > 0) noted += await api.sayPhoneAlbums(part);
    part = {};
    n = 0;
  }

  final all = await PhoneLibrary.instance.inAlbums();
  for (final a in albums) {
    if (a.madeByPhone) continue;
    final Iterable<String> ids;
    try {
      ids = all != null ? (all[a.id] ?? const []).map((id) => '$id') : [for (final p in await (a.ids?.call() ?? a.media().then((all) => [for (final m in all) (id: m.id, isVideo: m.isVideo, taken: m.taken)]))) p.id];
    } on PlatformException {
      continue; // one the phone will not list
    }
    for (final id in ids) {
      final node = there[id];
      if (node == null || !seen.add(node)) continue; // one kept in two albums is of the first, as when it is sent
      (part[serverName(a.name)] ??= []).add(node);
      if (++n == _said) await say();
    }
  }
  await say();
  return noted;
}

const _said = 5000; // in one request; the server takes twice as many
