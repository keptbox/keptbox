import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:connectivity_plus/connectivity_plus.dart';
import 'package:flutter/services.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:keptbox_folders/keptbox_folders.dart';
import 'package:path_provider/path_provider.dart';
import 'package:photo_manager/photo_manager.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:workmanager/workmanager.dart';

import 'api.dart';
import 'going_up.dart';
import 'photo_timeline.dart' show PhotoMarks;
import 'text_drafts.dart';
import 'alarm.dart' show AlarmWatch;
import 'arrivals.dart' show ArrivalWatch;
import 'audio.dart';
import 'songs.dart';
import 'backup_monitor.dart';
import 'data_limit.dart';
import 'disks.dart';
import 'favorites.dart';
import 'backup_log.dart';
import 'by_hand.dart';
import 'camera_backup.dart';
import 'connection.dart';
import 'folder_backup.dart';
import 'free_up_core.dart' show sumsName;
import 'long_lists.dart';
import 'i18n.dart';
import 'locked.dart' show LockedAssets, LockedMoves;
import 'media_exclusions.dart';
import 'session.dart';
import 'offline.dart';
import 'phone_copies.dart';
import 'phone_delete.dart' show PhoneDelete;
import 'phone_folders.dart' show forgetPhoneFolders;
import 'phone_match.dart';
import 'phone_media.dart' show PhoneLibrary, PhonePhoto;
import 'phone_space.dart';
import 'photo_layout.dart';
import 'share_in.dart' show lastPlaceKey, platform;
import 'song_plays.dart';
import 'transfers.dart' show SavedFiles, Transfers;
import 'week.dart';
import 'waits.dart';

const albumsKey = 'camera-albums';
const _placesKey = 'camera-places', _sentKey = 'camera-sent', _lastKey = 'camera-last';
const cameraTimingKey = 'camera-timing', photosRanKey = 'camera-photos-ran';
const enabledKey = 'camera-enabled', wifiKey = 'camera-wifi-only', albumDestKey = 'album-destinations', chargingKey = 'backup-charging-only';

/// Whether backups that start by themselves wait for a charger. A press of the button does not.
/// Whether the photos wait for a charger: the choice for photos, and none there. Folders have their own.
Future<bool> waitsForCharger() async => !((await SharedPreferences.getInstance()).getBool(chargingKey) ?? false) ? false : !await chargingNow();

/// Whether the phone charges; where it cannot say (tests), as if it did.
Future<bool> chargingNow() async {
  try {
    return await Folders.isCharging();
  } on MissingPluginException {
    return true;
  }
}
const _photosDataKey = 'camera-photos-data', _videosKey = 'camera-videos', _videosDataKey = 'camera-videos-data';
const _photosFromKey = 'camera-photos-from';
const taskName = 'keptbox-camera-backup';

/// The one task iOS runs for backups, as Info.plist and AppDelegate name it (ADR 0088).
const iosBackupTask = 'app.keptbox.keptbox.backup';

/// Whether this is iOS, where backups are started differently (ADR 0088). Tests set it.
bool onIOS = Platform.isIOS;
const _accountKey = 'account';

Future<Directory?> _cache() async {
  try {
    return await getTemporaryDirectory();
  } on MissingPluginException {
    return null; // not on a phone
  }
}

/// What a killed app could not clean up: opened vault files first of all. No screen
/// is using these when the app starts.
Future<void> removeLeftovers() async {
  final cache = await _cache();
  if (cache == null) return;
  for (final name in ['vault', 'vault-drop', 'shared-in']) {
    await _remove(Directory('${cache.path}/$name'));
  }
}

Future<void> _remove(FileSystemEntity entry) async {
  try {
    await entry.delete(recursive: true);
  } on FileSystemException {
    // Not there, or in use: the next start tries again.
  }
}

/// The shortcuts to files on the phone's home screen say KeptBox from now on, not the file's name: of [nodes], or all of them.
Future<void> namelessShortcuts([List<String>? nodes]) async {
  try {
    await platform.invokeMethod('namelessShortcuts', nodes);
  } on Exception {
    // Not on an Android phone, or its home screen has none.
  }
}

/// After signing out nothing of the account stays: what camera backup knows, its background task, files that
/// were opened, and what names its files: the list of those saved, the logs, what was looked up or added up.
/// First what still works for it is ended: the app goes on running, and would write down or show the rest again.
Future<void> forgetPhone() async {
  Transfers.instance.cancelAll();
  PhoneSpace.instance.forget();
  PhoneDelete.instance
    ..forgetAhead()
    ..forgetExpected();
  MediaExclusions.instance.clear();
  Favorites.instance.clear();
  await Disks.instance.forget();
  SleepTimer.instance.off();
  await Music.instance.forget();
  await SongPlays.instance.forget();
  SongLibrary.instance.forget();
  await BackupMonitor.instance.end();
  try {
    await Folders.forgetAll(); // the folders and places Android lets this app into
  } on MissingPluginException {
    // Not on a phone.
  } on PlatformException {
    // They name nothing here any more.
  }
  final prefs = await SharedPreferences.getInstance();
  await forgetPhoneFolders(prefs); // before the folders go: having none is not to be said to the server
  // Where the albums and folders went, too: another account would have sent its photos into a folder shared with this one.
  // How much mobile data may be used is the phone's, and stays.
  for (final key in prefs.getKeys().where((k) => k.startsWith('camera-') || k.startsWith('backup-') && !k.startsWith('backup-data-') || k == albumDestKey || k == placesKey).toList()) {
    await prefs.remove(key);
  }
  GoingUp.instance.clear();
  await PhotoMarks.instance.forget();
  await TextDraft.forgetAll(prefs);
  await prefs.remove(_accountKey);
  await prefs.remove(accountRootKey);
  await SavedFiles.forgetAll();
  Transfers.instance.end();
  await prefs.remove(lastPlaceKey);
  await BackupLog.clear();
  await AlarmWatch.instance.forget();
  await ArrivalWatch.instance.forget();
  await PhoneMatch.instance.forget(); // before what it writes down
  await PhoneCopies.instance.forget();
  await forgetLongLists();
  await namelessShortcuts();
  try {
    await platform.invokeMethod('clearCrash');
    await _remove(File('${(await getApplicationSupportDirectory()).path}/$sumsName'));
  } on Exception {
    // Not on a phone.
  }
  try {
    const storage = FlutterSecureStorage();
    for (final key in (await storage.readAll()).keys.where((k) => k.startsWith('vault-dropper-'))) {
      await storage.delete(key: key);
    }
  } on Exception {
    // Not on a phone.
  }
  for (final key in prefs.getKeys().where((k) => k.startsWith('connection-') || k.startsWith('vault-finger-') || k.startsWith('locked-') || k == 'app-lock').toList()) {
    await prefs.remove(key);
  }
  try {
    await Workmanager().cancelByUniqueName(onIOS ? iosBackupTask : taskName);
    await Folders.disarm();
  } on MissingPluginException {
    // Not on a phone.
  } on Exception {
    // Never initialized: no backup was ever turned on.
  }
  final cache = await _cache();
  if (cache == null) return;
  await for (final entry in cache.list()) {
    await _remove(entry);
  }
}

/// Another account on this phone starts clean: the token can end without a sign-out,
/// and what the last account sent says nothing about this one's files. The same account ([root] is its own) at another address of its
/// server is not another one: what it keeps here stays.
Future<void> useAccount(String account, {String root = ''}) async {
  final prefs = await SharedPreferences.getInstance();
  final last = prefs.getString(_accountKey);
  if (last != null && last != account && (root.isEmpty || root != prefs.getString(accountRootKey))) {
    await Offline.instance.clear();
    await forgetPhone();
  }
  await prefs.setString(_accountKey, account);
}

// Without the location permission Android removes the place from photos as they
// are read, and the backup would quietly lose it.
const _access = PermissionRequestOption(androidPermission: AndroidPermission(type: RequestType.common, mediaLocation: true));

Future<PermissionState>? _asking;

/// The phone's question whether KeptBox may see the photos, one at a time: who asks while it is on the screen gets the same
/// answer. The library keeps the last asker only, and Android tells a second question "no" at once: on Android 12 and older
/// a page that looked again just then left the backup being switched on waiting for good (the trial on Android 9, 2026-12-26).
Future<PermissionState> askForPhotos() => // the same for all of them: one that asked for less would have the backup lose the places
    _asking ??= PhotoManager.requestPermissionExtend(requestOption: _access).whenComplete(() => _asking = null);

/// Whether the person let KeptBox see a few photos only, as Android 14 and the iPhone offer: what they take later is not
/// among them. Null when the phone did not say.
Future<bool?> seesSomePhotos() async {
  try {
    return await PhotoManager.getPermissionState(requestOption: _access) == PermissionState.limited;
  } catch (_) {
    return null;
  }
}

/// A photo or video of the phone as KeptBox keeps it, to read. On Android its file. On an iPhone a photo can be several,
/// and this is the one of them all (ADR 0088). With [whole] it is null when the phone's has more in it than this: what is
/// asked before that one is deleted.
Future<File?> phoneFile(String asset, {bool whole = false}) async {
  if (!onIOS) return (await AssetEntity.fromId(asset))?.originFile;
  final path = await Folders.photoFile(asset, whole: whole);
  return path == null ? null : File(path);
}

/// The copies made for reading are let go.
Future<void> forgetPhoneFiles() async {
  await PhotoManager.clearFileCache();
  if (onIOS) await Folders.forgetPhotoFiles();
}

/// When it was taken, in milliseconds. For one whose date Android cannot read it gives the day it came to the phone, and an old
/// photo copied here would be today's: its file's own time is nearer, when that is earlier. (What a file without a time has is
/// long before there were phones.)
int takenAt(AssetEntity a) {
  final came = a.createDateSecond ?? 0, changed = a.modifiedDateSecond ?? 0;
  return (changed < came && changed >= 946684800 /* 2000 */ ? changed : came) * 1000;
}

class RealPhone implements Phone {
  /// [ask] shows Android's permission question, which needs the app on screen.
  RealPhone({this.ask = false});
  final bool ask;

  @override
  Future<bool> hasPermission() async => ask ? (await askForPhotos()).hasAccess : await Folders.canReadPhotos();

  @override
  Future<bool> onWifi() async => (await Connectivity().checkConnectivity()).contains(ConnectivityResult.wifi);

  @override
  Future<List<Album>> albums() async {
    if (onIOS) return _iosAlbums();
    // In an order said outright: without one, photo_manager asks Android 9 and older for "ORDER BY LIMIT
    // 200", which is no query at all, and every photo run failed there (the owner's GM 8, 2026-11-23).
    final found = await PhotoManager.getAssetPathList(type: RequestType.common, hasAll: false, filterOption: newestFirst);
    return [
      for (final a in found)
        Album(a.id, a.name, () => _media(a), cover: () => _cover(a), ids: () => _ids(a), some: (ids) => _some(a, ids), count: await a.assetCountAsync, isCamera: RegExp(r'^(camera|dcim|kamera)$', caseSensitive: false).hasMatch(a.name)),
    ];
  }

  // Named, measured and read as the Photos page does it, so that both say the same of one photo. The first is all of them.
  Future<List<Album>> _iosAlbums() async {
    final phone = PhoneLibrary.instance;
    Future<List<PhonePhoto>> all(String album) async {
      final out = <PhonePhoto>[];
      for (final video in [false, true]) {
        for (PhonePhoto? last;;) {
          final page = await phone.page(video, album, last, 500);
          if (page.isEmpty) break;
          out.addAll(page);
          last = page.last;
        }
      }
      return out..sort((a, b) => b.mtime.compareTo(a.mtime));
    }

    MediaItem item(PhonePhoto a) =>
        MediaItem(a.asset, a.name, () => phoneFile(a.asset), version: '${a.rev}', taken: a.mtime, isVideo: a.video, poster: () => phone.picture(a.asset, a.video ? 640 : 2048));

    return [
      for (final (i, f) in (await phone.folders()).indexed)
        Album(f.id, f.name, () async => [for (final a in await all(f.id)) item(a)], some: (ids) async => ids.length > 500
            ? [for (final a in await all(f.id)) item(a)]
            : [for (final video in [false, true]) for (final a in await phone.some(video, f.id, [...ids])) item(a)], cover: () => phone.thumbnail(f.covers.first.asset, f.covers.first.video), ids: () async => [for (final a in await all(f.id)) (id: a.asset, isVideo: a.video, taken: a.mtime)], count: f.count, isCamera: i == 0, madeByPhone: f.madeByPhone),
    ];
  }

  Future<List<({String id, bool isVideo, int? taken})>> _ids(AssetPathEntity album) async {
    final total = await album.assetCountAsync;
    return [
      for (var page = 0; page * 1000 < total; page++)
        for (final a in await album.getAssetListPaged(page: page, size: 1000)) (id: a.id, isVideo: a.type == AssetType.video, taken: takenAt(a)),
    ];
  }

  Future<Uint8List?> _cover(AssetPathEntity album) async {
    final first = await album.getAssetListRange(start: 0, end: 1);
    return first.isEmpty ? null : first.first.thumbnailDataWithSize(const ThumbnailSize.square(180));
  }

  /// The newest first, for every list of the phone's photos.
  /// All of them: what Android could not measure (a video cut off while it was recorded, an unusual format) has no
  /// width or length, and would be left out without a word. And up to any date, not up to when the app started.
  static final newestFirst = FilterOptionGroup(
    imageOption: _any,
    videoOption: _any,
    createTimeCond: DateTimeCond.def().copyWith(ignore: true),
    orders: [const OrderOption(type: OrderOptionType.createDate, asc: false)],
  );
  // 24 days: the plugin reads the milliseconds as a 32-bit number, and fails with more.
  static const _any = FilterOption(sizeConstraint: SizeConstraint(ignoreSize: true), durationConstraint: DurationConstraint(max: Duration(days: 24), allowNullable: true));

  // A few of an album, each asked for by itself. Many are quicker by the page.
  Future<List<MediaItem>> _some(AssetPathEntity album, Set<String> ids) async {
    if (ids.length > 100) return _media(album);
    return [
      for (final id in ids)
        if (await AssetEntity.fromId(id) case final a?) await _item(a),
    ];
  }

  Future<List<MediaItem>> _media(AssetPathEntity album) async {
    final total = await album.assetCountAsync;
    final out = <MediaItem>[];
    for (var page = 0; page * 200 < total; page++) {
      for (final a in await album.getAssetListPaged(page: page, size: 200)) {
        out.add(await _item(a));
      }
    }
    return out;
  }

  Future<MediaItem> _item(AssetEntity a) async =>
      MediaItem(a.id, await a.titleAsync, () => a.originFile, version: '${a.modifiedDateSecond}', taken: takenAt(a), clock: a.type == AssetType.image ? (f) => Folders.pictureClock(f.path) : null, isVideo: a.type == AssetType.video, poster: () => a.thumbnailDataWithSize(a.type == AssetType.video ? const ThumbnailSize(640, 640) : const ThumbnailSize(2048, 2048), format: ThumbnailFormat.jpeg));

  Future<SharedPreferences> get _prefs async {
    final p = await SharedPreferences.getInstance();
    await p.reload(); // the app and the background task are separate processes of Dart
    return p;
  }

  @override
  Future<Set<String>?> chosenAlbums() async => (await _prefs).getStringList(albumsKey)?.toSet();

  @override
  Future<Map<String, String>> albumDestinations() async {
    final saved = (await _prefs).getString(albumDestKey);
    return saved == null ? {} : Map<String, String>.from(jsonDecode(saved));
  }

  /// The folders of their own the albums have, by the albums' ids. A path from the root, like "Camera" or "Phone/WhatsApp Images".
  Future<void> saveAlbumDestinations(Map<String, String> all) async => (await _prefs).setString(albumDestKey, jsonEncode(all));

  /// Chooses the albums. With a new one among them the last run says nothing any more: it did not look there.
  Future<void> choose(Set<String> ids) async {
    final p = await _prefs, before = p.getStringList(albumsKey) ?? const <String>[];
    await p.setStringList(albumsKey, ids.toList());
    if (ids.any((id) => !before.contains(id))) await p.remove(_photoStateKey);
  }

  @override
  Future<Set<String>> sent() => _sent.read();
  final _sent = LongList('camera-sent', oldKey: _sentKey);

  @override
  Future<Map<String, String>> locked(Api api) => LockedAssets.still(api);

  @override
  Future<bool> isLocked(String asset) => LockedMoves.keeps(asset);

  @override
  Future<void> markSent(Set<String> ids) => _sent.write(ids);

  @override
  Future<Map<String, int>> sizes(List<String> ids) async {
    try {
      return await Folders.photoSizes(ids);
    } on Exception {
      return const {}; // then each is looked at closer
    }
  }

  @override
  Future<Map<String, String>> placeIds() async => {for (final at in await placesNew()) at: '', ...(jsonDecode((await _prefs).getString(_placesKey) ?? '{}') as Map).cast<String, String>()};

  @override
  Future<void> savePlaceIds(Map<String, String> ids) async => (await _prefs).setString(_placesKey, jsonEncode(ids));

  @override
  Future<String?> upload(String key) => uploadsGoing.at(key);

  @override
  Future<void> saveUpload(String key, String? location) => uploadsGoing.save(key, location);

  @override
  Future<void> release() => forgetPhoneFiles();
}

/// When photos go by themselves. Null is as they come, soon after they are taken.
Future<BackupTiming?> loadCameraTiming() async {
  final p = await SharedPreferences.getInstance();
  await p.reload();
  final saved = p.getString(cameraTimingKey);
  return saved == null ? null : BackupTiming.fromJson(jsonDecode(saved));
}

Future<void> saveCameraTiming(BackupTiming? timing) async {
  final p = await SharedPreferences.getInstance();
  timing == null ? await p.remove(cameraTimingKey) : await p.setString(cameraTimingKey, jsonEncode(timing));
}

Future<void> markPhotosRan(DateTime at) async => (await SharedPreferences.getInstance()).setInt(photosRanKey, at.millisecondsSinceEpoch);

/// Whether the photos' schedule says it is time. Without a schedule it always is.
Future<bool> photosDue(DateTime now) async {
  final timing = await loadCameraTiming();
  if (timing == null) return true;
  final ran = (await SharedPreferences.getInstance()).getInt(photosRanKey);
  return timing.due(now, ran == null ? null : DateTime.fromMillisecondsSinceEpoch(ran));
}

const _photoStateKey = 'camera-photo-state', _runOpenKey = 'camera-run-open', _jobKey = 'camera-job-ran';

/// A run that looks at the photos has started: if nothing more is heard, it was cut off.
Future<void> markRunOpen(DateTime at) async => (await SharedPreferences.getInstance()).setInt(_runOpenKey, at.millisecondsSinceEpoch);

/// How it ended. Runs of folders alone leave this as it is: they say nothing about the photos.
Future<void> savePhotoState(BackupResult r, DateTime at) async {
  final p = await SharedPreferences.getInstance();
  await p.setString(_photoStateKey, jsonEncode({'at': at.millisecondsSinceEpoch, 'left': r.left, 'failed': r.failed, 'stopped': r.stopped}));
  await p.remove(_runOpenKey);
}

Future<PhotoState?> loadPhotoState() async {
  final p = await SharedPreferences.getInstance();
  await p.reload();
  final saved = p.getString(_photoStateKey), open = p.getInt(_runOpenKey);
  if (saved == null) return open == null ? null : PhotoState(at: DateTime.fromMillisecondsSinceEpoch(open), open: true);
  final j = jsonDecode(saved);
  return PhotoState(at: DateTime.fromMillisecondsSinceEpoch(j['at']), left: j['left'] ?? 0, failed: j['failed'] ?? 0, stopped: j['stopped'], open: open != null);
}

/// When Android last started the background job, and what it decided: to see from the app whether
/// the phone lets it run at all.
Future<void> noteJobRan(DateTime at, String what) async => (await SharedPreferences.getInstance()).setString(_jobKey, jsonEncode({'at': at.millisecondsSinceEpoch, 'what': what}));

/// When Android's job last ran, and what it wrote down.
Future<(DateTime, String)?> jobNote() async {
  final p = await SharedPreferences.getInstance();
  await p.reload();
  final saved = p.getString(_jobKey);
  if (saved == null) return null;
  final j = jsonDecode(saved) as Map;
  return (DateTime.fromMillisecondsSinceEpoch(j['at']), '${j['what']}');
}

Future<DateTime?> jobLastRan() async {
  final p = await SharedPreferences.getInstance();
  await p.reload();
  final saved = p.getString(_jobKey);
  return saved == null ? null : DateTime.fromMillisecondsSinceEpoch(jsonDecode(saved)['at']);
}

/// What the last run did, also when it ran by itself.
Future<void> saveLast(BackupResult r) async =>
    (await SharedPreferences.getInstance()).setString(_lastKey, jsonEncode({'at': DateTime.now().millisecondsSinceEpoch, 'sent': r.sent, 'already': r.already, 'failed': r.failed, 'stopped': r.stopped}));

Future<(DateTime, BackupResult)?> loadLast() async {
  final p = await SharedPreferences.getInstance();
  await p.reload();
  final saved = p.getString(_lastKey);
  if (saved == null) return null;
  final j = jsonDecode(saved);
  return (
    DateTime.fromMillisecondsSinceEpoch(j['at']),
    BackupResult()
      ..sent = j['sent']
      ..already = j['already'] ?? 0
      ..failed = j['failed']
      ..stopped = j['stopped'],
  );
}

/// The person set another limit on mobile data (null: none). What waited because of the old one goes at the
/// next check, and nothing says any more that it is reached: the next run says how it is.
Future<void> setDataLimit(int? bytes) async {
  await saveDataLimit(bytes);
  if ((await loadMobileData()).full) return;
  await foldersFitAgain();
  final p = await SharedPreferences.getInstance();
  for (final key in const [_photoStateKey, _lastKey]) {
    final saved = p.getString(key);
    final j = saved == null ? null : jsonDecode(saved);
    if (j != null && j['stopped'] == 'data') await p.setString(key, jsonEncode({...j as Map, 'stopped': null}));
  }
}

/// What may go over which network. Someone who had turned "Only on Wi-Fi" off keeps that.
Future<MediaRules> loadRules() async {
  final p = await SharedPreferences.getInstance();
  await p.reload();
  final data = !(p.getBool(wifiKey) ?? true);
  return MediaRules(photosOnData: p.getBool(_photosDataKey) ?? data, videos: p.getBool(_videosKey) ?? true, videosOnData: p.getBool(_videosDataKey) ?? data,
      from: switch (p.getInt(_photosFromKey)) { final ms? => DateTime.fromMillisecondsSinceEpoch(ms), _ => null }, layout: await loadLayout());
}

Future<void> saveRules(MediaRules r) async {
  final p = await SharedPreferences.getInstance();
  await p.setBool(_photosDataKey, r.photosOnData);
  await p.setBool(_videosKey, r.videos);
  await p.setBool(_videosDataKey, r.videosOnData);
  r.from == null ? await p.remove(_photosFromKey) : await p.setInt(_photosFromKey, r.from!.millisecondsSinceEpoch);
}

/// What native code asks to run: "keptbox-send:photo", and likewise for time, charger, wifi and restart.
const sendTask = 'keptbox-send';

/// From before noticing was apart from sending; a phone may still have one queued.
const mediaTask = 'keptbox-new-media';

/// The quiet service that hears a new photo, the charger and Wi-Fi at once. On unless switched off.
const instantKey = 'backup-instant', _waitsWifiKey = 'backup-waits-wifi';

/// What started a run, in a word. The regular check has none.
String sourceOf(String task) => task == mediaTask ? 'photo' : task == iosBackupTask ? 'ios' : (task.startsWith('$sendTask:') ? task.substring(sendTask.length + 1) : 'check');

/// Whether what started it says the photos are worth looking through whatever was last found. iOS has nothing that hears a
/// new photo, and its runs are few: each of them looks.
bool sourceLooks(String source) => const {'photo', 'found', 'week', 'charger', 'wifi', 'restart', 'cool', 'continue', 'ios'}.contains(source);

/// Only the server is asked, for what it has to tell (a backup of its own that failed, files that came through a link): the
/// photos are left alone. Android starts this when nothing else has for six hours.
const asksServer = 'server';

Future<void> _tellWeek() async {
  final on = (await SharedPreferences.getInstance()).getBool(enabledKey) ?? false, folders = [for (final f in await watchedFolders()) if (!f.paused) f];
  if (on || folders.isNotEmpty) await BackupWeek.tell(waits: BackupWeek.waits(photosOn: on, photos: on ? await loadPhotoState() : null, folders: folders));
}

/// A run begins: Android is told, so that it goes on with it should the app end in the middle, and knows
/// which photos are new after this. [onScreen]: the app's own run, which has nothing else to keep it alive.
Future<void> runBegins(String token, {required bool photos, required bool byHand, required bool onScreen}) async {
  try {
    if (photos) await Folders.runStarts();
    await Folders.runBegins(token, byHand: byHand, onScreen: onScreen);
  } catch (_) {
    // Not on a phone.
  }
}

/// The app's own run is over, and Android has been told what is left: it looks whether a photo came meanwhile. One that Android
/// started looks by itself.
Future<void> photosMeanwhile() async {
  try {
    await Folders.meanwhile();
  } catch (_) {
    // Not on a phone, or it could not look: the regular check does.
  }
}

/// It ended, and said how. Null: whichever it was, given up on. [soon]: for the connection, so Android tries
/// again in a few minutes, and then less and less often.
Future<void> runEnds(String? token, {bool soon = false}) async {
  try {
    await Folders.runEnds(token, soon: soon);
  } catch (_) {
    // Not on a phone.
  }
}

/// Whether something waits for Wi-Fi, for Android to listen for it.
Future<void> noteWaitsWifi(BackupResult r) async => (await SharedPreferences.getInstance()).setBool(_waitsWifiKey, waitsForWifi(r.stopped) || r.waiting > 0);

/// A line for the log about how the phone treats the app now.
Future<String> phoneStateLine() async {
  try {
    final s = await Folders.phoneState();
    final power = 'battery ${s['battery']}%, ${s['celsius']} C, ${s['plugged'] == true ? 'charger on' : 'no charger'}';
    final bucket = switch (s['bucket']) { 5 => 'exempted', 10 => 'active', 20 => 'working set', 30 => 'frequent', 40 => 'rare', 45 => 'restricted', final b => '$b' };
    return 'android ${s['sdk']} ${s['maker']}, standby: $bucket, battery free: ${s['free']}, background restricted: ${s['restricted']}, exact times: ${s['exact']}, $power';
  } on Exception {
    return 'phone state unknown';
  }
}

Future<void> _handGoesOn() async {
  try {
    final api = await Session().restore();
    if (api == null) return;
    await PhotoManager.setIgnorePermissionCheck(true); // as below
    if ((await Connection.load(api, patient: true)).unreachable) {
      if (!RunLock.held(await lockFile())) await runEnds(null, soon: true);
      return;
    }
    final me = await api.me();
    if (await answersForAnother(me)) return;
    await goOnByHand(api, me.rootId, waits: false);
  } on Exception catch (e) {
    await BackupLog.error('photos sent by hand', e);
  }
}

/// Android runs this by itself. It always reports success: the next one is the retry, and it goes on
/// where this one stopped.
@pragma('vm:entry-point')
void backgroundTask() {
  Workmanager().executeTask((task, _) async {
    final began = DateTime.now(), prefs = await SharedPreferences.getInstance();
    await prefs.reload();
    final cameraOn = prefs.getBool(enabledKey) ?? false;
    final folders = await watchedFolders();
    // Sent by hand, and the app was closed in the middle. Whatever else is due comes after.
    if ((await ByHand.instance.photos()).isNotEmpty && !RunLock.held(await lockFile())) await _handGoesOn();
    if (!cameraOn && folders.isEmpty) return true;
    final source = sourceOf(task);
    final timing = await loadCameraTiming();
    final now = DateTime.now();
    final ran = prefs.getInt(photosRanKey);
    final charging = await Folders.isCharging(), wifi = await RealPhone().onWifi();
    final state = await loadPhotoState();
    final photos = photosWanted(
      cameraOn: cameraOn,
      timing: timing,
      ranAt: ran == null ? null : DateTime.fromMillisecondsSinceEpoch(ran),
      newPhoto: sourceLooks(source) && !(source == 'continue' && state?.stopped == 'paused'), // stopped meanwhile: nothing to go on with
      state: state,
      now: now,
      charging: charging,
      wifi: wifi,
    );
    final asked = await BackupMonitor.asked(); // by hand, and the app was closed in the middle: that is what goes
    final foldersDue = asked.only != null || asked.all || folders.any((f) => f.dueNow(now, charging: charging, wifi: wifi));
    // The regular check says nothing unless it does something: it comes every 15 minutes.
    if (source != 'check' || photos || foldersDue) await BackupLog.add('run by $source: charger $charging, wifi $wifi, ${await phoneStateLine()}');
    final asks = source == asksServer;
    if (!photos && !foldersDue && !asks) {
      await noteJobRan(now, 'nothing due');
      if (source != 'check') await BackupLog.add('nothing due');
      if (wifi) await noteWaitsWifi(BackupResult()); // what waited for it is not wanted any more: it would start this again and again
      await armBackup();
      return true; // the usual case: costs next to nothing
    }
    // The photos may wait for a charger; the folders that are due now do not wait with them.
    final photosNow = asked.only == null && cameraOn && (asked.all || (photos && !await waitsForCharger()));
    final only = asks && !photosNow && !foldersDue;
    if (!photosNow && !foldersDue && !only) {
      await noteJobRan(now, jobWaitsCharger);
      await BackupLog.add('waits for the charger');
      await armBackup();
      return true;
    }
    // Nearly empty, a backup can wait for the charger, which starts one by itself. The button still works.
    // So it does while the phone's own battery saver is on.
    if (!charging && !asked.all && asked.only == null) {
      final rests = await phoneRests();
      if (rests != null) {
        final word = rests == 'saver' ? jobWaitsSaver : jobWaitsBattery;
        await noteJobRan(now, word);
        await BackupLog.add(word);
        await armBackup();
        return true;
      }
    }
    await noteJobRan(now, only ? 'nothing due' : photos ? 'photos' : 'folders');
    final api = await Session().restore();
    if (api == null) {
      await BackupLog.add('not signed in');
      return true;
    }
    try {
      await PhotoManager.setIgnorePermissionCheck(true); // no screen to ask on; hasPermission checks
      final connection = await Connection.load(api, patient: true);
      if (await BackupMonitor.stoppedSince(began)) {
        await BackupLog.add('stopped by the person meanwhile');
        return true; // what Stop wrote down stays, and nothing is asked for again
      }
      if (connection.unreachable) {
        // Not in place of what the app's own run says, which gets through.
        if (!only && !RunLock.held(await lockFile())) await saveLast(BackupResult()..stopped = 'unreachable');
        await BackupLog.add('the server cannot be reached');
        if (!only && !RunLock.held(await lockFile())) await runEnds(null, soon: true);
        await armBackup();
        return true;
      }
      final me = await api.me();
      if (await answersForAnother(me)) {
        await BackupLog.add('the server answered for another account: nothing is sent');
        await armBackup();
        return true;
      }
      await AlarmWatch.instance.look(api, tell: true);
      await ArrivalWatch.instance.look(api, tell: true);
      if (only) {
        await armBackup();
        return true;
      }
      await BackupMonitor.asked(take: true);
      // What came during a run goes with it, not after the next one has been noticed.
      for (var round = 0; round < 5; round++) {
        final r = await BackupMonitor.runHere(api, RealPhone(), me.rootId, photos: photosNow, allFolders: asked.all && round == 0, only: round == 0 ? asked.only : null, since: began);
        await BackupLog.add('sent ${r.sent}, on the server already ${r.already}, failed ${r.failed}, left ${r.left}, waiting ${r.waiting}${r.stopped == null ? '' : ', stopped: ${r.stopped}'}${r.elsewhere ? ', another run is going on' : ''}${r.taken ? ', another run took over' : ''}${r.newest == null ? '' : ', newest photo taken ${now.difference(DateTime.fromMillisecondsSinceEpoch(r.newest!)).inSeconds} s before this run'}');
        if (r.sent == 0 || r.stopped != null || r.elsewhere || r.taken || asked.only != null) break;
      }
      await _tellWeek();
    } on ApiError catch (e) {
      await saveLast(BackupResult()..stopped = stopWord(e));
      await BackupLog.error('backup', '${e.status} ${e.code} ${e.message}');
    } catch (e, stack) {
      await saveLast(BackupResult()..stopped = '$e'); // said on the Backup screen, not lost here
      await BackupLog.error('backup', e, stack);
    }
    await armBackup();
    return true;
  });
}

/// What the phone says of its charger, its Wi-Fi and its battery. Unknown counts as nothing to wait for.
Future<PhoneNow> phoneNow() async {
  var charging = true, wifi = true, saver = false, battery = -1;
  try {
    charging = await chargingNow();
    wifi = await RealPhone().onWifi();
    final state = await Folders.phoneState();
    if (state['battery'] case final int level) battery = level;
    saver = state['saver'] == true;
  } on Exception {
    // As far as it got.
  } on Error {
    // Not on a phone.
  }
  return PhoneNow(charging: charging, wifi: wifi, battery: battery, saver: saver);
}

/// When the next set time is, of the photos' and the folders'.
DateTime? nextSetTime(BackupTiming? photos, DateTime? photosRan, List<WatchedFolder> folders, DateTime now) {
  DateTime? first;
  void consider(DateTime at) {
    if (first == null || at.isBefore(first!)) first = at;
  }
  if (photos != null) consider(photos.next(now, photosRan));
  for (final f in folders) {
    if (!f.forOpen) consider(f.next(now)); // what waits for the vault to be opened has no time
  }
  return first;
}

/// What iOS is asked for (ADR 0088): its one processing task, or null when nothing is to be backed up.
/// At once when photos come as they are taken (nothing on iOS hears a new one, so each run looks) or
/// something was left; at the next set time otherwise. On a charger only when all that is set waits for
/// one. iOS still decides when, and mostly runs it at night, charging, on Wi-Fi.
({Duration delay, bool charger})? iosRequest({required bool cameraOn, required BackupTiming? timing, required DateTime? photosRan, required PhotoState? state, required List<WatchedFolder> folders, required bool chargerPref, required DateTime now}) {
  if (!cameraOn && folders.isEmpty) return null;
  final next = nextSetTime(cameraOn ? timing : null, photosRan, folders, now);
  final due = (cameraOn && timing != null && timing.due(now, photosRan)) || folders.any((f) => !f.paused && !f.forOpen && !f.held(now) && f.timings.any((t) => t.due(now, f.lastRun)));
  final soon = due || (cameraOn && timing == null) || (state != null && photosLeft(state)) || next == null || !next.isAfter(now);
  return (delay: soon ? Duration.zero : next.difference(now), charger: (!cameraOn || chargerPref) && folders.every((f) => f.chargerOnly || f.paused));
}

/// On iOS, while a backup goes, leaving the app gives it the half minute iOS allows to finish the part in
/// hand (Android needs nothing: its run is a job of its own).
void keepRunningOnIOS(bool on) {
  if (!onIOS) return;
  unawaited(platform.invokeMethod('keepWorking', {'on': on, 'for': 'backup'}).catchError((_) => null));
}

/// Tells Android what should start a backup, as things stand now. [title] and [text] are for the quiet
/// notification, in the person's language: the background task has none, and leaves them as they are.
Future<void> armBackup({String? title, String? text, String? hint, String? sending, String? progressName, String? readyName, String? tileName}) async {
  try {
    final p = await SharedPreferences.getInstance();
    await p.reload();
    final cameraOn = p.getBool(enabledKey) ?? false;
    final folders = await watchedFolders();
    if (onIOS) {
      final ran = p.getInt(photosRanKey);
      final r = iosRequest(cameraOn: cameraOn, timing: await loadCameraTiming(), photosRan: ran == null ? null : DateTime.fromMillisecondsSinceEpoch(ran), state: await loadPhotoState(), folders: folders, chargerPref: p.getBool(chargingKey) ?? false, now: DateTime.now());
      if (r == null) {
        await Workmanager().cancelByUniqueName(iosBackupTask);
      } else {
        await Workmanager().registerProcessingTask(iosBackupTask, iosBackupTask, initialDelay: r.delay, constraints: Constraints(networkType: NetworkType.connected, requiresCharging: r.charger));
      }
      return;
    }
    if (!cameraOn && folders.isEmpty) {
      await Folders.disarm();
      return;
    }
    final timing = cameraOn ? await loadCameraTiming() : null;
    final ran = p.getInt(photosRanKey);
    final state = await loadPhotoState();
    final next = nextSetTime(timing, ran == null ? null : DateTime.fromMillisecondsSinceEpoch(ran), folders, DateTime.now());
    final instant = p.getBool(instantKey) ?? true;
    await Folders.arm(
      watch: cameraOn && timing == null,
      // Only when something does wait: this wakes the phone again and again while on Wi-Fi.
      waitWifi: (p.getBool(_waitsWifiKey) ?? false) || (state != null && (waitsForWifi(state.stopped) || state.left > 0)),
      alarmAt: next?.millisecondsSinceEpoch,
      instant: instant,
      // Nothing starts without a charger when all that is set waits for one; the charger is listened
      // for when anything does.
      chargerOnly: (!cameraOn || (p.getBool(chargingKey) ?? false)) && folders.every((f) => f.chargerOnly || f.paused),
      wantsCharger: (cameraOn && (p.getBool(chargingKey) ?? false)) || folders.any((f) => f.chargerOnly && !f.paused),
      // One cut off goes on whatever its time, and so do folders.
      pending: (cameraOn && state != null && (state.open || (timing == null && photosLeft(state)))) || folders.any((f) => f.goesOn && f.overAt == null && !f.paused),
      stoppedAt: timing == null && state != null && state.paused ? state.at.millisecondsSinceEpoch : null,
      hot: await waitsToCool(),
      // A net under the rest, which looks at a few numbers on Android's side without waking Flutter. With
      // the service hearing everything, once an hour is enough.
      checkMinutes: instant ? 60 : 15,
      albums: p.getStringList(albumsKey),
      // Asked by Android's side before it wakes the app: away from the server there is nothing to start.
      addresses: await serverAddresses(),
      dataToo: (cameraOn && (await loadRules()).onData) || folders.any((f) => !f.wifiOnly && !f.paused),
      // On Wi-Fi this starts a run, so nothing that a run there would not take up.
      leftForWifi: (p.getBool(_waitsWifiKey) ?? false) || (cameraOn && timing == null && state != null && !state.open && waitsForWifi(state.stopped)),
      title: title,
      text: text,
      hint: hint,
      sending: sending,
      progressName: progressName,
      readyName: readyName,
      tileName: tileName,
    );
  } on MissingPluginException {
    // Not on a phone.
  } on Exception catch (e) {
    await BackupLog.add('could not set the triggers: ${e.runtimeType}');
  }
}

/// Puts what Android runs in line with the settings. Safe to call at any time.
Future<void> scheduleBackup() async {
  final p = await SharedPreferences.getInstance();
  await p.reload();
  final cameraOn = p.getBool(enabledKey) ?? false;
  final folders = await watchedFolders();
  await Workmanager().initialize(backgroundTask);
  if (onIOS) return armBackup(); // iOS's task, or none; no Android task, triggers or notification
  if (!cameraOn && folders.isEmpty) {
    await Workmanager().cancelByUniqueName(taskName);
    await Folders.disarm();
    return;
  }
  await Workmanager().cancelByUniqueName(taskName); // from when the regular check woke Flutter
  // Photos off, it is the folders that it waits for (K1702: 'new photos' with photos off).
  await armBackup(title: 'KeptBox', text: cameraOn ? t('Ready to back up new photos') : t('Ready to back up your folders'), hint: t('Keeps backups instant on this phone. Tap to hide this line; backups go on.'), sending: t('Getting the backup ready'), progressName: t('Backups and transfers'), readyName: t('Ready to back up'), tileName: t('Back up now'));
}

/// Whether Android leaves background work alone.
Future<bool> backgroundIsFree() async {
  try {
    return await platform.invokeMethod<bool>('backgroundFree') ?? true;
  } on Exception {
    return true; // not known: no reason to bother anyone
  }
}

/// Android's own question, one tap for the person.
Future<void> askBackgroundFree() => platform.invokeMethod('askBackgroundFree');

/// Some makers stop apps on top of what Android does, on a page only they have.
Future<bool> hasMakerPage() async {
  try {
    return await platform.invokeMethod<bool>('hasMakerPage') ?? false;
  } on Exception {
    return false;
  }
}

Future<void> openMakerPage() => platform.invokeMethod('openMakerPage');

/// The small picture of a photo on this phone; null if it is gone. Android keeps these ready.
Future<Uint8List?> phoneThumbnail(String id, {int size = 120}) async {
  try {
    return await (await AssetEntity.fromId(id))?.thumbnailDataWithSize(ThumbnailSize.square(size));
  } on Exception {
    return null;
  }
}

/// Android's gallery view hands out the photo's number as its name, which says nothing on the server.
/// With access to photos the real name can be read; without it the number stays.
Future<String> realName(String picked) async {
  final id = picked.split('.').first;
  if (int.tryParse(id) == null) return picked;
  try {
    return await (await AssetEntity.fromId(id))?.titleAsync ?? picked;
  } on Exception {
    return picked;
  }
}
