import 'dart:async';
import 'dart:io';
import 'dart:math';
import 'dart:typed_data';

import 'api.dart';
import 'by_hand.dart' show ByHand;
import 'data_limit.dart';
import 'names.dart';
import 'native_cipher.dart';
import 'photo_layout.dart';
import 'photo_news.dart';
import 'pool.dart';
import 'shared_place.dart';
import 'waits.dart' show stopWord;

/// A photo or video on the phone. [version] changes when it is edited.
class MediaItem {
  MediaItem(this.id, this.name, this.open, {this.version = '', this.isVideo = false, this.poster, this.taken, this.clock});
  final String id, name, version;
  final int? taken; // when the phone says it was made, in milliseconds: a file with no date inside keeps it
  final bool isVideo;
  final Future<String?> Function(File file)? clock; // when the picture itself says it was taken: "2026:12:25 16:40:00", by the camera's clock
  final Future<Uint8List?> Function()? poster; // a picture of a video, as JPEG
  final Future<File?> Function() open;
}

class Album {
  Album(this.id, this.name, this.media, {this.count = 0, this.isCamera = false, this.madeByPhone = false, this.cover, this.ids, this.some});
  final String id, name;
  final Future<List<MediaItem>> Function() media;
  final Future<List<MediaItem>> Function(Set<String> ids)? some; // only these of it, without a look through the rest
  final Future<Uint8List?> Function()? cover; // a small picture of what is in it
  final Future<List<({String id, bool isVideo, int? taken})>> Function()? ids; // what is in it, without names or files: quick
  final int count;
  final bool isCamera; // where the phone's camera saves
  final bool madeByPhone; // a list the phone makes by itself (iPhone): no album on KeptBox comes of it
}

/// What the rest of the phone gives camera backup; separate so it can be tested.
abstract class Phone {
  Future<bool> hasPermission();
  Future<bool> onWifi();
  Future<List<Album>> albums();

  /// The albums to back up; null means all of them.
  Future<Set<String>?> chosenAlbums();

  /// The albums with a folder of their own, and which, as a path from the root. The others go where the layout says.
  Future<Map<String, String>> albumDestinations();
  Future<Set<String>> sent();
  Future<void> markSent(Set<String> ids);

  /// What was put into the locked folder (ADR 0064) and may still be in the gallery: no backup is to send it to where
  /// everyone sees it. With each the version of it that was put there: edited since, it is another photo.
  Future<Map<String, String>> locked(Api api);

  /// Whether this one was put there by now: a run can be hours old.
  Future<bool> isLocked(String asset);

  /// How long each of these is, as the phone's list says, without opening any. One left out is not known.
  Future<Map<String, int>> sizes(List<String> ids);

  /// The id of each folder things were sent to, by its path: to tell one that was deleted from one that was moved.
  Future<Map<String, String>> placeIds();
  Future<void> savePlaceIds(Map<String, String> ids);

  /// Where the unfinished upload of an item is, if there is one.
  Future<String?> upload(String key);
  Future<void> saveUpload(String key, String? location);

  /// Called after each item: reading one can leave a copy in the app's cache.
  Future<void> release();
}

class BackupResult {
  int sent = 0, failed = 0;
  int already = 0; // on the server before, wherever it is there: not sent again
  int waiting = 0; // left for Wi-Fi
  int over = 0; // files not started, as they would go over the limit on mobile data (K7207)
  final overIn = <String>{}; // the folders those are in, by their uri
  int left = 0; // found and not sent, whatever the reason: only with none left is it all backed up
  int? newest; // when the newest photo sent was taken, in milliseconds, to tell how long it took
  bool elsewhere = false; // another run has it: nothing was done here
  bool whole = false; // looking at what changed was not enough: all are to be looked at
  bool taken = false; // another run took over in the middle: what it does is what counts
  bool offline = false; // stopped for the connection: it goes on when that is back
  String? stopped; // why it stopped early: 'permission', 'wifi', 'data' (the limit on mobile data), 'unshared' ([ended]), or the server's message
  /// The photos that did not go, by album: they are looked at the next time too, though nothing changed in them.
  final missed = <String, Set<String>>{};

  // Albums the phone would not list, with why: skipped, the rest going on (K1745). The run says so.
  final unread = <String>[];

  /// Folders shared with this person that things go into, and that are not there for them any more (ADR 0080): what was
  /// for them waits, and goes nowhere else.
  final ended = <String>{}, endedIn = <String>{}; // their names, and the phone's folders that go there, by their uri
}

/// What may go over which network. Out of the house the photos can go, and the videos wait for
/// Wi-Fi. Nothing uses mobile data until someone says so.
class MediaRules {
  const MediaRules({this.photosOnData = false, this.videos = true, this.videosOnData = false, this.from, this.layout = const PhotoLayout()});
  final bool photosOnData, videos, videosOnData;

  /// What was taken before this day stays on the phone (issue 3). Null: everything goes.
  final DateTime? from;

  /// Which folder each goes to (ADR 0107).
  final PhotoLayout layout;

  /// Whether anything may go on mobile data.
  bool get onData => photosOnData || videos && videosOnData;

  /// [edited]: it went before, and is another photo since: it goes again however old it is.
  bool wanted(MediaItem m, {bool edited = false}) => wants(m.isVideo, m.taken, edited: edited);
  bool wants(bool isVideo, int? taken, {bool edited = false}) => (videos || !isVideo) && (edited || from == null || taken == null || taken >= from!.millisecondsSinceEpoch);

  /// The folders by date that one taken then goes into: none for one the phone has no date of. What the picture
  /// itself says ([clock], [MediaItem.clock]) goes first, as on the server's Photos page: for an old photo that was copied to
  /// the phone Android often knows only the day it came.
  List<String> below(int? taken, [String? clock]) {
    if (layout.dates == DateFolders.none) return const [];
    final said = RegExp(r'^(\d{4}):(\d\d):(\d\d) ').firstMatch(clock ?? '');
    final year = int.parse(said?[1] ?? '0'), month = int.parse(said?[2] ?? '0'), day = int.parse(said?[3] ?? '0');
    if (year >= 1900 && year < 2200 && month >= 1 && month <= 12 && day >= 1 && day <= 31) return layout.dates.of(DateTime(year, month, day));
    return taken == null ? const [] : layout.dates.of(DateTime.fromMillisecondsSinceEpoch(taken));
  }

  MediaRules copyWith({bool? photosOnData, bool? videos, bool? videosOnData, DateTime? Function()? from, PhotoLayout? layout}) => MediaRules(
      photosOnData: photosOnData ?? this.photosOnData,
      videos: videos ?? this.videos,
      videosOnData: videosOnData ?? this.videosOnData,
      from: from == null ? this.from : from(),
      layout: layout ?? this.layout);

  bool allows(MediaItem m, {required bool wifi}) => wifi || (m.isVideo ? videosOnData : photosOnData);
}

/// When a folder is backed up: Android cannot say when one changes, as it can for photos.
class BackupTiming {
  const BackupTiming({this.mode = 'hours', this.hours = 24, this.every, this.days = const {1, 2, 3, 4, 5, 6, 7}, this.minute = 3 * 60});
  final String mode; // hours: every so often; days: on chosen days, at a time
  final int hours, minute; // minute: of the day
  final int? every; // minutes, when the person gave their own; otherwise [hours]

  /// The least an interval of one's own can be: the check under the triggers comes every 15 minutes.
  static const fewestMinutes = 15;

  int get minutes => every ?? hours * 60;
  final Set<int> days; // 1 is Monday

  /// Whether a run is due, at a check that comes every few minutes.
  bool due(DateTime now, DateTime? last) {
    if (mode == 'days') {
      final at = DateTime(now.year, now.month, now.day, minute ~/ 60, minute % 60);
      return days.contains(now.weekday) && !now.isBefore(at) && (last == null || last.isBefore(at));
    }
    return last == null || _setBack(now, last) || now.difference(last).inMinutes >= minutes - (minutes >= 60 ? 5 : 1);
  }

  /// When it is next due, for the alarm. One already due and waiting for something does not ring every
  /// minute: the charger, Wi-Fi and the regular check take care of that.
  DateTime next(DateTime now, DateTime? last) {
    final soon = now.add(const Duration(minutes: 15));
    if (mode == 'days') {
      for (var i = 0; i < 8; i++) {
        final at = DateTime(now.year, now.month, now.day + i, minute ~/ 60, minute % 60);
        if (days.contains(at.weekday) && at.isAfter(now)) return at;
      }
      return soon;
    }
    if (last == null) return soon;
    final at = last.add(Duration(minutes: minutes));
    return at.isAfter(now) ? at : soon;
  }

  Map<String, dynamic> toJson() => {'mode': mode, 'hours': hours, if (every != null) 'every': every, 'days': days.toList(), 'minute': minute};
  factory BackupTiming.fromJson(Map<String, dynamic> j) => BackupTiming(
        mode: j['mode'] == 'days' ? 'days' : 'hours',
        hours: j['hours'] ?? 24,
        every: j['every'],
        days: ((j['days'] as List?) ?? const [1, 2, 3, 4, 5, 6, 7]).cast<int>().toSet(),
        minute: j['minute'] ?? 180,
      );
}

/// Where the photos stand after the last run that looked at them. A run that is cut off writes nothing,
/// so [open] says one started and never said how it ended.
class PhotoState {
  const PhotoState({required this.at, this.left = 0, this.failed = 0, this.stopped, this.open = false});
  final DateTime at;
  final int left, failed;
  final String? stopped;
  final bool open;

  /// Stopped by the person, with something still to go.
  /// A later run that was cut off is not stopped by them.
  bool get paused => !open && stopped == 'paused' && left > 0;
  bool get finished => !open && left == 0 && failed == 0 && (stopped == null || stopped == 'paused');
}

/// Stopped for something that Wi-Fi ends: there was none, or the limit on mobile data was reached.
bool waitsForWifi(String? stopped) => stopped == 'wifi' || stopped == 'data';

/// The phone's clock was set back since [then]: how long ago that was is not known, and it counts as long enough. Waiting
/// for the clock to come by again took days. A few minutes are the phone putting its own clock right.
bool _setBack(DateTime now, DateTime then) => then.difference(now) > const Duration(minutes: 5);

/// How long Stop, and what waits for Wi-Fi, hold with nothing else saying so.
const photosAtLeast = Duration(hours: 6);

/// Whether a job Android started should go through the photos. Asked every 15 minutes, so most answers
/// must be no, and a run that did not finish must go on without waiting for the next new photo.
bool photosWanted({required bool cameraOn, BackupTiming? timing, DateTime? ranAt, required bool newPhoto, PhotoState? state, required DateTime now, required bool charging, required bool wifi}) {
  if (!cameraOn) return false;
  // The person said stop. That holds until the charger is on, or for a good while.
  final waited = state == null ? Duration.zero : _setBack(now, state.at) ? photosAtLeast : now.difference(state.at);
  if (state != null && state.paused) return charging || waited >= photosAtLeast;
  if (state?.open ?? false) return true; // one was cut off: it goes on, whatever its time
  if (timing != null) return timing.due(now, ranAt); // ranAt only moves when a run finished
  if (newPhoto || state == null) return true;
  if (waitsForWifi(state.stopped)) return wifi || waited >= photosAtLeast;
  if (state.left > 0 || (state.stopped != null && state.stopped != 'paused' && state.stopped != 'unshared')) return true;
  // Nothing left and nothing new: there is nothing to look for (ADR 0089).
  return state.failed > 0 && waited >= const Duration(hours: 1); // not every 15 minutes over one bad file
}

/// Whether a run through the photos left something a check should start another for, without a new
/// photo. Not what waits for Wi-Fi or for the person: other things start those.
bool photosLeft(PhotoState state) {
  if (state.paused || waitsForWifi(state.stopped) || state.stopped == 'permission' || state.stopped == 'unshared') return false;
  return state.open || state.left > 0 || state.failed > 0 || state.stopped != null;
}

/// How a run is going, as it goes.
class BackupProgress {
  int total = 0, done = 0, sent = 0, failed = 0;
  String? name; // what is going now
  bool sealed = false; // for the vault: no notification names it
  final files = <String, LiveFile>{}; // each file on its way, by its key
  int bytes = 0; // sent in this run
  bool looking = true; // still finding out what is new
  // While looking (K1701): in which album or folder ([where]), the [step]th of [steps]; files looked at so far
  // ([checked]) of about how many ([expected], 0 when not known), and how many of them are new ([found]).
  String? where;
  bool inFolders = false;
  int step = 0, steps = 0, checked = 0, expected = 0, found = 0;
  // How much, in bytes: all that is to go ([bytesTotal], 0 when not known before each file is opened, as
  // photos), and of it what is through, sent or found there already ([bytesDone]) (K1702).
  int bytesTotal = 0, bytesDone = 0;
  double get fraction => total == 0 ? 0 : done / total;
}

/// One file on its way in a backup, for the Transfers page.
class LiveFile {
  LiveFile(this.key, this.name, this.size, {this.sent = 0, int? started}) : started = started ?? DateTime.now().millisecondsSinceEpoch;
  final String key, name;
  final int size, started;
  int sent;

  double get fraction => size == 0 ? 0 : (sent / size).clamp(0, 1);

  /// Bytes a second since it started.
  double speed(int now) => now - started < 500 ? 0 : sent * 1000 / (now - started);

  List<dynamic> toJson() => [key, name, size, sent, started];
  factory LiveFile.fromJson(List<dynamic> j) => LiveFile(j[0], j[1], j[2], sent: j[3], started: j[4]);
}

const cameraFolder = 'Camera';

/// What keeps the phone's processor and storage busy, however many files go at once: two photos are read for their
/// sums, or one video for its picture. With eight at once the phone stood still.
final _heavy = MemoryBudget(2);

/// One photo being looked at or sent, and its sum: worked out once at most, and only when someone asks.
class InHand {
  InHand(this._work);
  final Future<String> Function() _work;
  late final Future<String> sum = _work();

  /// The server's file with these bytes as soon as it is known; null when this one ended without: it failed, was
  /// skipped, or the run is over.
  final node = Completer<String?>();
}

/// What the account has already, told by what is in a photo: not by its name, nor by where it is. A library that came
/// from another program, or from another phone, stood in other folders and was sent once more, all of it (the owner,
/// 2026-12-22).
///
/// Asked cheaply: first which lengths the server has at all, hundreds at a time. A photo of a length it has none of is
/// new, and costs no reading; only the others are hashed, and the server says which file holds the same bytes.
class AlreadyThere {
  AlreadyThere(this.api, this._sum);
  final Api api;
  final Future<String> Function(File) _sum;
  Future<String> sum(File file) async {
    await _heavy.take(1);
    try {
      return await _sum(file);
    } finally {
      _heavy.give(1);
    }
  }

  final _asked = <int>{}, _there = <int>{};
  bool _old = false; // a server from before 0.9.0: it knows sums only, on its own disk

  static const _most = 500; // the server's most at once

  Future<void> look(Iterable<int> sizes) async {
    final all = {for (final s in sizes) if (s > 0 && !_asked.contains(s)) s}.toList();
    for (var i = 0; i < all.length && !_old; i += _most) {
      final part = all.skip(i).take(_most).toList();
      try {
        _there.addAll(await api.haveSizes(part));
        _asked.addAll(part);
      } on ApiError catch (e) {
        if (e.status == 404 || e.status == 405) {
          _old = true;
        } else if (hopeless(e)) {
          rethrow;
        } // otherwise nothing is known of these lengths: each is looked at closer
      }
    }
  }

  /// The server's file with these very bytes, or null: then it is to be sent.
  Future<String?> find(InHand file, int size) async {
    if (size <= 0 || (_asked.contains(size) && !_there.contains(size))) return null;
    final s = await file.sum;
    return (await holding([(sha256: s, size: size)]))[s];
  }

  /// Whether the server said it has a file of this length.
  bool has(int size) => _there.contains(size);

  /// Whether it said anything about lengths: one that is older, or in trouble, did not.
  bool get told => _asked.isNotEmpty;

  /// The server's files with these very bytes, by their sums.
  Future<Map<String, String>> holding(List<({String sha256, int size})> wanted) async {
    final sizes = {for (final w in wanted) w.sha256: w.size};
    return {for (final c in await api.verifyContents(wanted, known: _old, backup: !_old)) if (sizes[c.sha256] == c.size) c.sha256: c.id};
  }

  /// Sent in this run: another photo of the phone may hold the same.
  void arrived(int size) => _there.add(size);
}

/// The server cannot read a video, and the phone has a picture of it anyway. A backup never fails
/// over a picture.
/// A photo the server cannot read, an iPhone's own kind: the phone that has it can, and gives its picture.
bool unreadThere(String name) => RegExp(r'\.(heic|heif|avif)$', caseSensitive: false).hasMatch(name);

Future<void> _sendPoster(Api api, MediaItem m, String node) async {
  try {
    await _heavy.take(2); // a decoder of its own: one at a time
    final Uint8List? picture;
    try {
      picture = await m.poster?.call();
    } finally {
      _heavy.give(2);
    }
    if (picture != null) await api.putThumbnail(node, picture);
  } on Exception {
    // The grid shows an icon, as it did.
  }
}

/// Stops the run: the next file would fail for the same reason.
/// A disk that is away, or a limit reached there (ADR 0044), waits for the next run as a full disk does.
bool hopeless(ApiError e) => e.status == 0 || e.status == 401 || e.status == 503 || e.code == 'quota_exceeded' || e.code == 'disk_full' || e.code == 'disk_away' || e.code == 'disk_limit';

/// The id kept for a place whose photos were all on the server already, elsewhere: it has no folder there yet, which is
/// not the same as one that was deleted.
const _noFolder = '';

/// Whether a folder things were sent to is gone: deleted, in the trash, or inside something that is.
/// One moved or renamed is not gone. Nor is one the server could not say anything about: a bad
/// connection must not send everything again.
Future<({bool gone, String? id})> findPlace(Api api, String rootId, String path, String? known) async {
  try {
    final shared = SharedPlace.of(path);
    var id = shared?.id ?? rootId;
    for (final part in shared?.below ?? path.split('/').where((p) => p.isNotEmpty)) {
      final next = (await api.children(id)).where((n) => n.isDir && n.name.toLowerCase() == part.toLowerCase()).firstOrNull;
      if (next == null) {
        if (known == null) return (gone: true, id: null);
        if (known == _noFolder) return (gone: false, id: known);
        try {
          await api.node(known); // answers only for what is alive, wherever it is now
          return (gone: false, id: known);
        } on ApiError catch (e) {
          return (gone: e.status == 404, id: e.status == 404 ? null : known);
        }
      }
      id = next.id;
    }
    return (gone: false, id: id);
  } on Exception {
    return (gone: false, id: known);
  }
}

/// After this many photos (or videos) that did not fit in what is left of the mobile data, the rest of
/// them are not opened any more in this run: there can be thousands.
const _tooBigTries = 20;

/// Sends what is new from the chosen albums.
///
/// The phone's list of what it sent is a shortcut; the bytes on the server decide ([AlreadyThere]), in whatever
/// folder. So after a reinstall, a run that was cut off or a library brought in from elsewhere, nothing is sent twice.
/// Two different photos with the same name both arrive, the second as "name (2)". An upload cut off halfway
/// goes on from where it stopped: Android ends background work after about ten minutes.
///
/// A photo deleted on the server is not sent again: that was someone's choice. A whole folder
/// deleted there is, with everything that went to it.
///
/// [onProgress] is told how it goes; [onSent] each file that arrived. [stop] ends the run after
/// the file in hand. [onThere] is told of each that was on the server already, and as which file. [albumsToo] is given, at the end of a run not stopped, each album with what was found
/// in it and where it goes, and the folders' ids: the albums made on the server (K1713). [data] counts what
/// goes over mobile data, and holds back what would go over its limit. [byHand]: the lengths of the files the person is
/// sending: a photo taken in the app is one of those and lies in the gallery too, and goes once. [edited]: what went before
/// and was changed since, which goes again also when it is older than the rules' date.
Future<BackupResult> runCameraBackup(Api api, Phone phone, String rootId,
    {required MediaRules rules, MobileData? data, int width = 1, Future<void> Function(List<String>)? onQueue, void Function(BackupProgress)? onProgress, FutureOr<void> Function(String name, int size, String? id, String node)? onSent, FutureOr<void> Function(int size, String id, String node)? onThere, void Function(String name)? onFailed, bool Function()? stop, bool Function(String key)? skip, Map<String, Set<String>>? changed,
    Future<void> Function(List<(Album, List<MediaItem>, String)> found, Map<String, String> places)? albumsToo,
    Future<String> Function(File) sum = nativeSha256, Future<Set<int>> Function()? byHand, Set<String> edited = const {}}) async {
  final res = BackupResult();
  final now = BackupProgress();
  onProgress?.call(now);
  if (!await phone.hasPermission()) return res..stopped = 'permission';
  final hand = byHand ?? ByHand.instance.lengths;
  final locked = await phone.locked(api);
  final sent = await phone.sent(), chosen = await phone.chosenAlbums(), dests = await phone.albumDestinations(), seen = <String>{};
  final todo = <(MediaItem, String)>[], albumOf = <String, Album>{};
  final found = <(Album, List<MediaItem>, String)>[];
  final ids = await phone.placeIds(), looked = <String, bool>{}, ended = <String, bool>{};
  // The albums on the server follow once the files are there; never in the way of a backup.
  Future<BackupResult> albumsThen(BackupResult r) async {
    if (albumsToo != null && !(stop?.call() ?? false)) {
      try {
        await albumsToo(found, {for (final e in ids.entries) if (e.value != _noFolder) e.key: e.value});
      } catch (_) {}
    }
    return r;
  }

  // [changed]: only these are looked at (ADR 0089), and an album with none of them not at all.
  final albums = changed?.isEmpty ?? false ? const <Album>[] : [for (final a in await phone.albums()) if ((chosen == null || chosen.contains(a.id)) && (changed == null || changedIn(changed, a.id).isNotEmpty)) a];
  // Said as it goes, which album and how far (K1701): a big library takes minutes, and a turning ring alone
  // looked frozen.
  now
    ..steps = albums.length
    ..expected = changed == null ? albums.fold(0, (a, b) => a + b.count) : 0;
  for (final album in albums) {
    // Looking through a big library takes minutes: Stop is heard between albums too, not only once
    // files go (K1601: it went on "looking for new photos" after Stop).
    if (stop?.call() ?? false) return res..stopped = 'paused';
    now
      ..where = album.name
      ..step += 1;
    onProgress?.call(now);
    final dest = rules.layout.of(album.name, dests[album.id]).folder;
    final shared = SharedPlace.of(dest);
    if (shared != null && (ended[shared.id] ??= await shareEnded(api, shared))) {
      res.ended.add(shared.label);
      continue;
    }
    // One the phone will not list is left for now, not the whole run: the other albums and the folders
    // still go (K1745: on Android 9 every run stopped here, and the folders never had their turn).
    final List<MediaItem> media;
    try {
      final ids = changed == null ? null : changedIn(changed, album.id);
      final all = ids == null ? await album.media() : [for (final m in await (album.some?.call(ids) ?? album.media())) if (ids.contains(m.id)) m];
      media = [for (final m in all) if (!locked.containsKey(m.id) || (locked[m.id]!.isNotEmpty && locked[m.id] != m.version)) m];
    } on Object catch (e) {
      res.unread.add('${album.name}: ${'$e'.split('\n').first}');
      continue;
    }
    // Not those that stay on the phone: the albums would look for them by name, and find another photo.
    found.add((album, [for (final m in media) if (sent.contains(m.id) || rules.wanted(m, edited: edited.contains(m.id))) m], dest));
    if (sent.isNotEmpty && !looked.containsKey(dest)) {
      final found = await findPlace(api, rootId, dest, ids[dest]);
      looked[dest] = found.gone;
      found.id == null ? ids.remove(dest) : ids[dest] = found.id!;
    }
    // The folder on the server is gone: all that was sent to it goes again, not only what is new.
    if (changed != null && (looked[dest] ?? false)) return res..whole = true;
    if (looked[dest] ?? false) sent.removeAll(media.map((m) => m.id));
    for (final m in media) {
      if (!rules.wanted(m, edited: edited.contains(m.id)) || sent.contains(m.id) || !seen.add(m.id)) continue;
      todo.add((m, dest));
      albumOf[m.id] = album;
    }
    now
      ..checked += media.length
      ..found = todo.length;
    onProgress?.call(now);
  }
  if (looked.isNotEmpty) await phone.savePlaceIds(ids);
  if (looked.containsValue(true)) await phone.markSent(sent);
  now
    ..looking = false
    ..total = todo.length
    ..where = null;
  await onQueue?.call([for (final item in todo) item.$1.id]);
  onProgress?.call(now);
  if (todo.isEmpty) return albumsThen(res);
  final wifi = await phone.onWifi();
  if (!todo.any((x) => rules.allows(x.$1, wifi: wifi))) {
    return albumsThen(res
      ..waiting = todo.length
      ..left = todo.length
      ..stopped = 'wifi');
  }
  if (!wifi && (data?.full ?? false)) {
    return albumsThen(res
      ..waiting = todo.length
      ..left = todo.length
      ..over = todo.where((x) => rules.allows(x.$1, wifi: false)).length
      ..stopped = 'data');
  }

  // Each place once, also when several files ask for it at the same moment.
  final places = <String, Future<String>>{};
  Future<String> place(String path) => places[path] ??= () async {
        final id = await folderAt(api, rootId, path);
        ids[path] = id;
        await phone.savePlaceIds(ids);
        return id;
      }();
  // Those by date and by album in it are below the folder that is asked after.
  final below = <String, Future<String>>{};
  Future<String> placeOf(MediaItem m, File file, String dest) async {
    var id = await place(dest), path = dest;
    final album = albumOf[m.id]!;
    String? clock;
    try {
      if (rules.layout.dates != DateFolders.none) clock = await m.clock?.call(file);
    } on Exception {
      // The phone's own date, then.
    }
    for (final part in rules.layout.of(album.name, dests[album.id]).below(rules.below(m.taken, clock))) {
      final parent = id;
      path = '$path/$part';
      try {
        id = await (below[path] ??= api.mkdir(parent, part, existOk: true).then((n) => n.id));
      } catch (_) {
        below.remove(path); // the next photo of it asks again
        rethrow;
      }
    }
    return id;
  }

  final there = AlreadyThere(api, sum), inShared = InShared(api);
  // The photos being looked at or sent now, by length: the same photo kept in two albums of the phone goes once, the
  // second waits until the first is on the server, and takes its place there. Two different ones of one length do not
  // wait.
  final inHand = <int, List<InHand>>{};
  Future<String?> atItsTwin(InHand mine, List<InHand> before) async {
    for (final other in before) {
      bool same;
      try {
        same = await other.sum == await mine.sum;
      } on Exception {
        await other.node.future; // one of the two cannot be read (any more): the server is asked, once the other is done
        continue;
      }
      if (!same) continue;
      if (await other.node.future case final node?) return node;
    }
    return null;
  }

  final going = <String, int>{}; // bytes sent so far of each file under way
  var finished = 0, unsaved = 0;
  String? fatal; // why nothing more can go: the next file would fail the same way
  void tell(String name) {
    now
      ..name = name
      ..bytes = finished + going.values.fold(0, (a, b) => a + b);
    onProgress?.call(now);
  }

  void failed(MediaItem m) {
    res.failed++;
    (res.missed[albumOf[m.id]!.id] ??= {}).add(m.id);
    onFailed?.call(m.name);
    now
      ..failed = res.failed
      ..done += 1;
  }

  // It goes by hand just now, by its length: the next run looks whether it has arrived.
  void later(MediaItem m) {
    (res.missed[albumOf[m.id]!.id] ??= {}).add(m.id);
    now.done += 1;
  }

  bool halted() => (stop?.call() ?? false) || fatal != null;
  final tooBig = {true: 0, false: 0}; // videos and photos that did not fit, each on their own
  void noWifi() {
    res
      ..waiting += 1
      ..stopped = res.stopped ?? 'wifi';
    now.done += 1;
  }

  void tooMuch(MediaItem m) {
    tooBig[m.isVideo] = tooBig[m.isVideo]! + 1;
    res
      ..waiting += 1
      ..over += 1
      ..stopped = 'data';
    now.done += 1;
  }

  Future<void> one((MediaItem, String) item) async {
    final (m, dest) = item;
    final shared = SharedPlace.of(dest) != null; // somebody else is to see it: a copy among my own files is not enough
    final wifi = await phone.onWifi();
    if (!rules.allows(m, wifi: wifi)) return noWifi();
    if (!wifi && data != null && (data.full || tooBig[m.isVideo]! >= _tooBigTries)) return tooMuch(m);
    // Into the locked folder since this run began.
    Future<bool> movedIn() async => !locked.containsKey(m.id) && await phone.isLocked(m.id);
    if (await movedIn()) {
      now.done += 1;
      return;
    }
    final key = '${m.id}@${m.version}';
    now.where = dest;
    tell(m.name);
    var size = 0;
    InHand? mine;
    try {
      final file = await m.open();
      if (file == null) return failed(m);
      size = await file.length();
      mine = InHand(() => there.sum(file));
      final String? twin;
      if (shared) {
        final own = await placeOf(m, file, dest), all = await place(dest);
        // It may be there from before the folders of the months.
        twin = await inShared.find(own, m.name, size, () => mine!.sum) ?? (own == all ? null : await inShared.find(all, m.name, size, () => mine!.sum));
      } else {
        final alike = inHand[size] ??= [], before = [...alike];
        alike.add(mine); // before the first wait: of two, only the later one waits
        twin = await atItsTwin(mine, before);
      }
      // Asked before the server is: what arrives in between is found there.
      final goes = !shared && twin == null && (await hand()).contains(size);
      if (goes) there.arrived(size);
      if (halted()) return; // it waited, and the run is over meanwhile
      // Only the same bytes count: two different photos can share a name and a length (two cameras, an edit).
      if (twin ?? (shared ? null : await there.find(mine, size)) case final node?) {
        mine.node.complete(node);
        await onThere?.call(size, m.id, node);
        res.already++;
        if (!ids.containsKey(dest)) {
          ids[dest] = _noFolder;
          await phone.savePlaceIds(ids);
        }
      } else if (goes) {
        return later(m);
      } else {
        final folder = await placeOf(m, file, dest);
        going[key] = 0;
        final live = now.files[key] = LiveFile(key, m.name, size);
        final net = FileNetwork(phone.onWifi, onData: rules.allows(m, wifi: false), data: data);
        final String node;
        try {
          // Asked once more now that it is said to be on its way: a move that began before this is seen here, and one
          // that begins after it finds this one, and has it let go ([LockedMover.letGo]).
          tell(m.name);
          if (await movedIn()) throw const Cancelled();
          node = await api.upload(file, folder, name: m.name, mtime: m.taken, album: albumOf[m.id]!.madeByPhone ? null : serverName(albumOf[m.id]!.name), resume: await phone.upload(key), started: (at) => phone.saveUpload(key, at), before: net.before,
              // Stop is at once (K704): the file in flight ends at its next chunk and is kept on the server
              // to go on from there next time; skipped, it is dropped.
              cancelled: () => (skip?.call(key) ?? false) || (stop?.call() ?? false), keep: () => stop?.call() ?? false, progress: (sent, _) {
            net.sent(sent);
            going[key] = live.sent = sent;
            tell(m.name);
          });
          await phone.saveUpload(key, null);
          // Through before it could be stopped: this copy goes in too, or it would show.
          if (await movedIn()) {
            final n = await api.node(node);
            shared ? await api.trash(n) : await api.lockMany([n]); // what is in their folder cannot be locked
            throw const Cancelled();
          }
          if (m.isVideo || unreadThere(m.name)) await _sendPoster(api, m, node);
        } finally {
          net.end();
          going.remove(key);
          now.files.remove(key);
        }
        if (!shared) there.arrived(size);
        mine.node.complete(node);
        await onSent?.call(m.name, size, m.id, node);
        finished += size;
        res.sent++;
        if (m.taken case final taken?) res.newest = max(res.newest ?? 0, taken);
        now.sent = res.sent;
      }
    } on ApiError catch (e) {
      if (hopeless(e)) {
        fatal ??= stopWord(e);
        res.offline = res.offline || e.status == 0 || e.status == 503;
        return;
      }
      return failed(m);
    } on FileSystemException {
      return failed(m);
    } on NeedsWifi catch (e) {
      return e.why == 'data' ? tooMuch(m) : noWifi(); // what went of it stays there, and it goes on from that
    } on Cancelled {
      return; // skipped by the person: it is left for the next run
    } finally {
      if (mine != null) {
        inHand[size]?.remove(mine);
        if (!mine.node.isCompleted) mine.node.complete(null);
      }
    }
    sent.add(m.id);
    now
      ..done += 1
      ..bytesDone += size;
    tell(m.name);
    // The whole list is written each time, so not after every photo. What a sudden
    // end loses here costs nothing: the folder still says those are there.
    if (++unsaved >= 25) {
      unsaved = 0;
      await phone.markSent(sent);
    }
  }

  // A few at a time, in batches: between them the phone's copies of what went are let go, which
  // cannot happen while another file is still being read.
  try {
    final goes = await hand(); // before the server is asked, as below
    await there.look((await phone.sizes([for (final (m, _) in todo) m.id])).values);
    goes.forEach(there.arrived);
    for (var i = 0; i < todo.length && (i == 0 || !halted()); i += width * 4) { // the lanes ask before each file
      try {
        await eachAtOnce(todo.skip(i).take(width * 4), width, one, stop: halted);
      } finally {
        await phone.release();
      }
    }
  } on ApiError catch (e) {
    fatal ??= stopWord(e); // the place could not be made, or the server went away
    res.offline = res.offline || e.status == 0 || e.status == 503;
  } finally {
    if (stop?.call() ?? false) {
      res
        ..stopped = 'paused'
        ..offline = false;
    } else if (fatal != null) {
      res.stopped = fatal;
    }
    if (unsaved > 0) await phone.markSent(sent);
    res.left = res.waiting + now.total - now.done;
  }
  return fatal == null ? albumsThen(res) : res;
}

/// The id of the folder at a path below the root ("Camera", "Phone/Signal"), made if missing.
Future<String> folderAt(Api api, String rootId, String path) async {
  final shared = SharedPlace.of(path);
  var id = shared?.id ?? rootId;
  for (final part in shared?.below ?? path.split('/').where((p) => p.isNotEmpty)) {
    id = (await api.mkdir(id, part, existOk: true)).id;
  }
  return id;
}

/// The phone as a backup run sees it, with only [assets] in it, from their albums ([albums]) whether those are
/// chosen for backup or not: photos sent by hand from the viewer (the owner, 2026-12-20). What was sent, where
/// unfinished uploads are and where each album goes are the phone's own, so a later run knows these went.
class OnlyThese implements Phone {
  OnlyThese(this.phone, this.assets, this.albumIds);
  final Phone phone;
  final Set<String> assets, albumIds;

  @override
  Future<List<Album>> albums() async => [
    for (final a in await phone.albums())
      if (albumIds.contains(a.id))
        Album(a.id, a.name, () async => [for (final m in await a.media()) if (assets.contains(m.id)) m], count: assets.length, isCamera: a.isCamera),
  ];
  @override
  Future<Set<String>?> chosenAlbums() async => null; // every album here: only theirs are
  @override
  Future<bool> hasPermission() => phone.hasPermission();
  @override
  Future<bool> onWifi() => phone.onWifi();
  @override
  Future<Map<String, String>> albumDestinations() => phone.albumDestinations();
  @override
  Future<bool> isLocked(String asset) async => false;
  @override
  Future<Map<String, String>> locked(Api api) async => const {}; // asked for by name
  @override
  Future<Map<String, int>> sizes(List<String> ids) => phone.sizes(ids);
  // One that went before, and is on the server no more, was asked for again. The list itself loses none by that.
  Set<String> _had = const {};
  @override
  Future<Set<String>> sent() async => (_had = await phone.sent()).difference(assets);
  @override
  Future<void> markSent(Set<String> ids) => phone.markSent({..._had, ...ids});
  @override
  Future<Map<String, String>> placeIds() => phone.placeIds();
  @override
  Future<void> savePlaceIds(Map<String, String> ids) => phone.savePlaceIds(ids);
  @override
  Future<String?> upload(String key) => phone.upload(key);
  @override
  Future<void> saveUpload(String key, String? location) => phone.saveUpload(key, location);
  @override
  Future<void> release() => phone.release();
}
