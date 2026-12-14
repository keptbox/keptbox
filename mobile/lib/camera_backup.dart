import 'dart:io';
import 'dart:math';
import 'dart:typed_data';

import 'api.dart';
import 'data_limit.dart';
import 'names.dart';
import 'pool.dart';

/// A photo or video on the phone. [version] changes when it is edited.
class MediaItem {
  MediaItem(this.id, this.name, this.open, {this.version = '', this.isVideo = false, this.poster, this.taken});
  final String id, name, version;
  final int? taken; // when the phone says it was made, in milliseconds: a file with no date inside keeps it
  final bool isVideo;
  final Future<Uint8List?> Function()? poster; // a picture of a video, as JPEG
  final Future<File?> Function() open;
}

class Album {
  Album(this.id, this.name, this.media, {this.count = 0, this.isCamera = false, this.cover});
  final String id, name;
  final Future<List<MediaItem>> Function() media;
  final Future<Uint8List?> Function()? cover; // a small picture of what is in it
  final int count;
  final bool isCamera; // where the phone's camera saves
}

/// What the rest of the phone gives camera backup; separate so it can be tested.
abstract class Phone {
  Future<bool> hasPermission();
  Future<bool> onWifi();
  Future<List<Album>> albums();

  /// The albums to back up; null means all of them.
  Future<Set<String>?> chosenAlbums();

  /// Where each album goes, as a folder path from the root. An album missing here goes to Camera.
  Future<Map<String, String>> albumDestinations();
  Future<Set<String>> sent();
  Future<void> markSent(Set<String> ids);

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
  int waiting = 0; // left for Wi-Fi
  int over = 0; // files not started, as they would go over the limit on mobile data (K7207)
  final overIn = <String>{}; // the folders those are in, by their uri
  int left = 0; // found and not sent, whatever the reason: only with none left is it all backed up
  int? newest; // when the newest photo sent was taken, in milliseconds, to tell how long it took
  bool elsewhere = false; // another run has it: nothing was done here
  bool taken = false; // another run took over in the middle: what it does is what counts
  bool offline = false; // stopped for the connection: it goes on when that is back
  String? stopped; // why it stopped early: 'permission', 'wifi', 'data' (the limit on mobile data), or the server's message
  // Albums the phone would not list, with why: skipped, the rest going on (K1745). The run says so.
  final unread = <String>[];
}

/// What may go over which network. Out of the house the photos can go, and the videos wait for
/// Wi-Fi. Nothing uses mobile data until someone says so.
class MediaRules {
  const MediaRules({this.photosOnData = false, this.videos = true, this.videosOnData = false});
  final bool photosOnData, videos, videosOnData;

  bool wanted(MediaItem m) => videos || !m.isVideo;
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
    return last == null || now.difference(last).inMinutes >= minutes - (minutes >= 60 ? 5 : 1);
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

/// With nothing else saying so, the photos are looked through this often.
const photosAtLeast = Duration(hours: 6);

/// Whether a job Android started should go through the photos. Asked every 15 minutes, so most answers
/// must be no, and a run that did not finish must go on without waiting for the next new photo.
bool photosWanted({required bool cameraOn, BackupTiming? timing, DateTime? ranAt, required bool newPhoto, PhotoState? state, required DateTime now, required bool charging, required bool wifi}) {
  if (!cameraOn) return false;
  // The person said stop. That holds until the charger is on, or for a good while.
  if (state != null && state.paused) return charging || now.difference(state.at) >= photosAtLeast;
  if (state?.open ?? false) return true; // one was cut off: it goes on, whatever its time
  if (timing != null) return timing.due(now, ranAt); // ranAt only moves when a run finished
  if (newPhoto || state == null) return true;
  final waited = now.difference(state.at);
  if (waitsForWifi(state.stopped)) return wifi || waited >= photosAtLeast;
  if (state.left > 0 || (state.stopped != null && state.stopped != 'paused')) return true;
  if (state.failed > 0) return waited >= const Duration(hours: 1); // not every 15 minutes over one bad file
  return waited >= photosAtLeast;
}

/// Whether a run through the photos left something a check should start another for, without a new
/// photo. Not what waits for Wi-Fi or for the person: other things start those.
bool photosLeft(PhotoState state) {
  if (state.paused || waitsForWifi(state.stopped) || state.stopped == 'permission') return false;
  return state.open || state.left > 0 || state.failed > 0 || state.stopped != null;
}

/// How a run is going, as it goes.
class BackupProgress {
  int total = 0, done = 0, sent = 0, failed = 0;
  String? name; // what is going now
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

/// What the Camera folder holds. A file counts as already there if its name and size
/// match, also under the name the server gave it when the name was taken: "a (2).jpg".
class FolderIndex {
  FolderIndex(Iterable<Node> files) {
    for (final f in files) {
      if (!f.isDir) add(f.name, f.size);
    }
  }
  final _bySize = <int, Set<String>>{};
  static final _number = RegExp(r' \(\d+\)(\.[^.]*)?$');

  static String _plain(String name) => name.toLowerCase().replaceFirstMapped(_number, (m) => m[1] ?? '');

  void add(String name, int size) => (_bySize[size] ??= {}).add(_plain(name));
  void forget(String name, int size) => _bySize[size]?.remove(_plain(name));
  bool has(String name, int size) => _bySize[size]?.contains(_plain(name)) ?? false;
}

/// The server cannot read a video, and the phone has a picture of it anyway. A backup never fails
/// over a picture.
Future<void> _sendPoster(Api api, MediaItem m, String node) async {
  try {
    final picture = await m.poster?.call();
    if (picture != null) await api.putThumbnail(node, picture);
  } on Exception {
    // The grid shows an icon, as it did.
  }
}

/// Stops the run: the next file would fail for the same reason.
/// A disk that is away, or a limit reached there (ADR 0044), waits for the next run as a full disk does.
bool hopeless(ApiError e) => e.status == 0 || e.status == 401 || e.status == 503 || e.code == 'quota_exceeded' || e.code == 'disk_full' || e.code == 'disk_away' || e.code == 'disk_limit';

/// Whether a folder things were sent to is gone: deleted, in the trash, or inside something that is.
/// One moved or renamed is not gone. Nor is one the server could not say anything about: a bad
/// connection must not send everything again.
Future<({bool gone, String? id})> findPlace(Api api, String rootId, String path, String? known) async {
  try {
    var id = rootId;
    for (final part in path.split('/').where((p) => p.isNotEmpty)) {
      final next = (await api.children(id)).where((n) => n.isDir && n.name.toLowerCase() == part.toLowerCase()).firstOrNull;
      if (next == null) {
        if (known == null) return (gone: true, id: null);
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
/// The phone's list of what it sent is a shortcut; the folder itself decides. So after
/// a reinstall, or a run that was cut off, nothing is sent twice. Two different photos
/// with the same name both arrive, the second as "name (2)". An upload cut off halfway
/// goes on from where it stopped: Android ends background work after about ten minutes.
///
/// A photo deleted on the server is not sent again: that was someone's choice. A whole folder
/// deleted there is, with everything that went to it.
///
/// [onProgress] is told how it goes; [onSent] each file that arrived. [stop] ends the run after
/// the file in hand. [albumsToo] is given, at the end of a run not stopped, each album with what was found
/// in it and where it goes, and the folders' ids: the albums made on the server (K1713). [data] counts what
/// goes over mobile data, and holds back what would go over its limit.
Future<BackupResult> runCameraBackup(Api api, Phone phone, String rootId,
    {required MediaRules rules, MobileData? data, int width = 1, void Function(BackupProgress)? onProgress, void Function(String name, int size, String? id, String node)? onSent, void Function(String name)? onFailed, bool Function()? stop, bool Function(String key)? skip,
    Future<void> Function(List<(Album, List<MediaItem>, String)> found, Map<String, String> places)? albumsToo}) async {
  final res = BackupResult();
  final now = BackupProgress();
  onProgress?.call(now);
  if (!await phone.hasPermission()) return res..stopped = 'permission';
  final sent = await phone.sent(), chosen = await phone.chosenAlbums(), dests = await phone.albumDestinations(), seen = <String>{};
  final todo = <(MediaItem, String)>[];
  final found = <(Album, List<MediaItem>, String)>[];
  final ids = await phone.placeIds(), looked = <String, bool>{};
  // The albums on the server follow once the files are there; never in the way of a backup.
  Future<BackupResult> albumsThen(BackupResult r) async {
    if (albumsToo != null && !(stop?.call() ?? false)) {
      try {
        await albumsToo(found, ids);
      } catch (_) {}
    }
    return r;
  }

  final albums = [for (final a in await phone.albums()) if (chosen == null || chosen.contains(a.id)) a];
  // Said as it goes, which album and how far (K1701): a big library takes minutes, and a turning ring alone
  // looked frozen.
  now
    ..steps = albums.length
    ..expected = albums.fold(0, (a, b) => a + b.count);
  for (final album in albums) {
    // Looking through a big library takes minutes: Stop is heard between albums too, not only once
    // files go (K1601: it went on "looking for new photos" after Stop).
    if (stop?.call() ?? false) return res..stopped = 'paused';
    now
      ..where = album.name
      ..step += 1;
    onProgress?.call(now);
    // Albums chosen before each had its own place went to Camera, and still do.
    final dest = dests[album.id] ?? cameraFolder;
    // One the phone will not list is left for now, not the whole run: the other albums and the folders
    // still go (K1745: on Android 9 every run stopped here, and the folders never had their turn).
    final List<MediaItem> media;
    try {
      media = await album.media();
    } on Object catch (e) {
      res.unread.add('${album.name}: ${'$e'.split('\n').first}');
      continue;
    }
    found.add((album, media, dest));
    if (sent.isNotEmpty && !looked.containsKey(dest)) {
      final found = await findPlace(api, rootId, dest, ids[dest]);
      looked[dest] = found.gone;
      found.id == null ? ids.remove(dest) : ids[dest] = found.id!;
    }
    if (looked[dest] ?? false) sent.removeAll(media.map((m) => m.id));
    todo.addAll([for (final m in media) if (rules.wanted(m) && !sent.contains(m.id) && seen.add(m.id)) (m, dest)]);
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
  final places = <String, Future<(String, FolderIndex)>>{};
  Future<(String, FolderIndex)> place(String path) => places[path] ??= () async {
        final id = await folderAt(api, rootId, path);
        ids[path] = id;
        await phone.savePlaceIds(ids);
        return (id, FolderIndex(await api.children(id)));
      }();

  final going = <String, int>{}; // bytes sent so far of each file under way
  var finished = 0, unsaved = 0;
  String? fatal; // why nothing more can go: the next file would fail the same way
  void tell(String name) {
    now
      ..name = name
      ..bytes = finished + going.values.fold(0, (a, b) => a + b);
    onProgress?.call(now);
  }

  void failed(String name) {
    res.failed++;
    onFailed?.call(name);
    now
      ..failed = res.failed
      ..done += 1;
  }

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
    final wifi = await phone.onWifi();
    if (!rules.allows(m, wifi: wifi)) return noWifi();
    if (!wifi && data != null && (data.full || tooBig[m.isVideo]! >= _tooBigTries)) return tooMuch(m);
    final key = '${m.id}@${m.version}';
    now.where = dest;
    tell(m.name);
    var size = 0;
    try {
      final file = await m.open();
      if (file == null) return failed(m.name);
      size = await file.length();
      final (folder, there) = await place(dest);
      final named = serverName(m.name); // as the server has it (K1703)
      if (!there.has(named, size)) {
        there.add(named, size); // claimed now: another lane must not send it too
        going[key] = 0;
        final live = now.files[key] = LiveFile(key, m.name, size);
        final net = FileNetwork(phone.onWifi, onData: rules.allows(m, wifi: false), data: data);
        final String node;
        try {
          node = await api.upload(file, folder, name: m.name, mtime: m.taken, resume: await phone.upload(key), started: (at) => phone.saveUpload(key, at), before: net.before,
              // Stop is at once (K704): the file in flight ends at its next chunk and is kept on the server
              // to go on from there next time; skipped, it is dropped.
              cancelled: () => (skip?.call(key) ?? false) || (stop?.call() ?? false), keep: () => stop?.call() ?? false, progress: (sent, _) {
            net.sent(sent);
            going[key] = live.sent = sent;
            tell(m.name);
          });
          await phone.saveUpload(key, null);
          if (m.isVideo) await _sendPoster(api, m, node);
        } catch (_) {
          there.forget(named, size);
          rethrow;
        } finally {
          net.end();
          going.remove(key);
          now.files.remove(key);
        }
        finished += size;
        res.sent++;
        if (m.taken case final taken?) res.newest = max(res.newest ?? 0, taken);
        now.sent = res.sent;
        onSent?.call(m.name, size, m.id, node);
      }
    } on ApiError catch (e) {
      if (hopeless(e)) {
        fatal ??= e.message;
        res.offline = res.offline || e.status == 0 || e.status == 503;
        return;
      }
      return failed(m.name);
    } on FileSystemException {
      return failed(m.name);
    } on NeedsWifi catch (e) {
      return e.why == 'data' ? tooMuch(m) : noWifi(); // what went of it stays there, and it goes on from that
    } on Cancelled {
      return; // skipped by the person: it is left for the next run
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
  bool halted() => (stop?.call() ?? false) || fatal != null;
  try {
    for (var i = 0; i < todo.length && (i == 0 || !halted()); i += width * 4) { // the lanes ask before each file
      try {
        await eachAtOnce(todo.skip(i).take(width * 4), width, one, stop: halted);
      } finally {
        await phone.release();
      }
    }
  } on ApiError catch (e) {
    fatal ??= e.message; // the place could not be made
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
  var id = rootId;
  for (final part in path.split('/').where((p) => p.isNotEmpty)) {
    id = (await api.mkdir(id, part, existOk: true)).id;
  }
  return id;
}
