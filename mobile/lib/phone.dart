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
import 'audio.dart';
import 'backup_monitor.dart';
import 'data_limit.dart';
import 'disks.dart';
import 'favorites.dart';
import 'backup_log.dart';
import 'camera_backup.dart';
import 'connection.dart';
import 'folder_backup.dart';
import 'free_up_core.dart' show FreeUpFinder, sumsName;
import 'i18n.dart';
import 'media_exclusions.dart';
import 'session.dart';
import 'offline.dart';
import 'phone_copies.dart';
import 'share_in.dart' show lastPlaceKey, platform;
import 'transfers.dart' show SavedFiles, Transfers;

const albumsKey = 'camera-albums';
const _placesKey = 'camera-places', _sentKey = 'camera-sent', _lastKey = 'camera-last', _uploadKey = 'camera-upload-';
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
const taskName = 'keptbox-camera-backup';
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

/// After signing out nothing of the account stays: what camera backup knows, its background task, files that
/// were opened, and what names its files: the list of those saved, the logs, what was looked up or added up.
/// First what still works for it is ended: the app goes on running, and would write down or show the rest again.
Future<void> forgetPhone() async {
  Transfers.instance.cancelAll();
  FreeUpFinder.forgetAll();
  MediaExclusions.instance.clear();
  Favorites.instance.clear();
  await Disks.instance.forget();
  await Music.instance.forget();
  await BackupMonitor.instance.end();
  try {
    await Folders.forgetAll(); // the folders and places Android lets this app into
  } on MissingPluginException {
    // Not on a phone.
  } on PlatformException {
    // They name nothing here any more.
  }
  final prefs = await SharedPreferences.getInstance();
  for (final key in prefs.getKeys().where((k) => k.startsWith('camera-')).toList()) {
    await prefs.remove(key);
  }
  await prefs.remove(_accountKey);
  await SavedFiles.forgetAll();
  await prefs.remove(lastPlaceKey);
  await BackupLog.clear();
  await PhoneCopies.instance.forget();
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
  for (final key in prefs.getKeys().where((k) => k.startsWith('connection-') || k.startsWith('vault-finger-') || k == 'app-lock').toList()) {
    await prefs.remove(key);
  }
  try {
    await Workmanager().cancelByUniqueName(taskName);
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
/// and what the last account sent says nothing about this one's files.
Future<void> useAccount(String account) async {
  final prefs = await SharedPreferences.getInstance();
  final last = prefs.getString(_accountKey);
  if (last != null && last != account) {
    await Offline.instance.clear();
    await forgetPhone();
  }
  await prefs.setString(_accountKey, account);
}

// Without the location permission Android removes the place from photos as they
// are read, and the backup would quietly lose it.
const _access = PermissionRequestOption(androidPermission: AndroidPermission(type: RequestType.common, mediaLocation: true));

class RealPhone implements Phone {
  /// [ask] shows Android's permission question, which needs the app on screen.
  RealPhone({this.ask = false});
  final bool ask;

  @override
  Future<bool> hasPermission() async => ask ? (await PhotoManager.requestPermissionExtend(requestOption: _access)).hasAccess : await Folders.canReadPhotos();

  @override
  Future<bool> onWifi() async => (await Connectivity().checkConnectivity()).contains(ConnectivityResult.wifi);

  @override
  Future<List<Album>> albums() async {
    // In an order said outright: without one, photo_manager asks Android 9 and older for "ORDER BY LIMIT
    // 200", which is no query at all, and every photo run failed there (the owner's GM 8, 2026-11-23).
    final found = await PhotoManager.getAssetPathList(type: RequestType.common, hasAll: false, filterOption: newestFirst);
    return [
      for (final a in found)
        Album(a.id, a.name, () => _media(a), cover: () => _cover(a), count: await a.assetCountAsync, isCamera: RegExp(r'^(camera|dcim|kamera)$', caseSensitive: false).hasMatch(a.name)),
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

  Future<List<MediaItem>> _media(AssetPathEntity album) async {
    final total = await album.assetCountAsync;
    final out = <MediaItem>[];
    for (var page = 0; page * 200 < total; page++) {
      for (final a in await album.getAssetListPaged(page: page, size: 200)) {
        out.add(MediaItem(a.id, await a.titleAsync, () => a.originFile, version: '${a.modifiedDateSecond}', taken: a.createDateTime.millisecondsSinceEpoch, isVideo: a.type == AssetType.video, poster: () => a.thumbnailDataWithSize(const ThumbnailSize(640, 640), format: ThumbnailFormat.jpeg)));
      }
    }
    return out;
  }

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

  /// Sets where an album goes. A path from the root, like "Camera" or "Phone/WhatsApp Images".
  Future<void> setAlbumDestination(String album, String path) async {
    final all = await albumDestinations();
    all[album] = path;
    await (await _prefs).setString(albumDestKey, jsonEncode(all));
  }

  Future<void> choose(Set<String> ids) async => (await _prefs).setStringList(albumsKey, ids.toList());

  @override
  Future<Set<String>> sent() async => ((await _prefs).getStringList(_sentKey) ?? []).toSet();

  @override
  Future<void> markSent(Set<String> ids) async => (await _prefs).setStringList(_sentKey, ids.toList());

  @override
  Future<Map<String, String>> placeIds() async => (jsonDecode((await _prefs).getString(_placesKey) ?? '{}') as Map).cast<String, String>();

  @override
  Future<void> savePlaceIds(Map<String, String> ids) async => (await _prefs).setString(_placesKey, jsonEncode(ids));

  @override
  Future<String?> upload(String key) async => (await _prefs).getString('$_uploadKey$key');

  @override
  Future<void> saveUpload(String key, String? location) async {
    final p = await _prefs;
    await (location == null ? p.remove('$_uploadKey$key') : p.setString('$_uploadKey$key', location));
  }

  @override
  Future<void> release() => PhotoManager.clearFileCache();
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

Future<DateTime?> jobLastRan() async {
  final p = await SharedPreferences.getInstance();
  await p.reload();
  final saved = p.getString(_jobKey);
  return saved == null ? null : DateTime.fromMillisecondsSinceEpoch(jsonDecode(saved)['at']);
}

/// What the last run did, also when it ran by itself.
Future<void> saveLast(BackupResult r) async =>
    (await SharedPreferences.getInstance()).setString(_lastKey, jsonEncode({'at': DateTime.now().millisecondsSinceEpoch, 'sent': r.sent, 'failed': r.failed, 'stopped': r.stopped}));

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
  return MediaRules(photosOnData: p.getBool(_photosDataKey) ?? data, videos: p.getBool(_videosKey) ?? true, videosOnData: p.getBool(_videosDataKey) ?? data);
}

Future<void> saveRules(MediaRules r) async {
  final p = await SharedPreferences.getInstance();
  await p.setBool(_photosDataKey, r.photosOnData);
  await p.setBool(_videosKey, r.videos);
  await p.setBool(_videosDataKey, r.videosOnData);
}

/// What native code asks to run: "keptbox-send:photo", and likewise for time, charger, wifi and restart.
const sendTask = 'keptbox-send';

/// From before noticing was apart from sending; a phone may still have one queued.
const mediaTask = 'keptbox-new-media';

/// The quiet service that hears a new photo, the charger and Wi-Fi at once. On unless switched off.
const instantKey = 'backup-instant', _waitsWifiKey = 'backup-waits-wifi';

/// What started a run, in a word. The regular check has none.
String sourceOf(String task) => task == mediaTask ? 'photo' : (task.startsWith('$sendTask:') ? task.substring(sendTask.length + 1) : 'check');

/// Whether what started it says the photos are worth looking through whatever was last found.
bool sourceLooks(String source) => const {'photo', 'charger', 'wifi', 'restart', 'cool', 'continue'}.contains(source);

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

/// Android runs this by itself. It always reports success: the next one is the retry, and it goes on
/// where this one stopped.
@pragma('vm:entry-point')
void backgroundTask() {
  Workmanager().executeTask((task, _) async {
    final began = DateTime.now(), prefs = await SharedPreferences.getInstance();
    await prefs.reload();
    final cameraOn = prefs.getBool(enabledKey) ?? false;
    final folders = await watchedFolders();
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
    if (!photos && !foldersDue) {
      await noteJobRan(now, 'nothing due');
      if (source != 'check') await BackupLog.add('nothing due');
      await armBackup();
      return true; // the usual case: costs next to nothing
    }
    // The photos may wait for a charger; the folders that are due now do not wait with them.
    final photosNow = asked.only == null && cameraOn && (asked.all || (photos && !await waitsForCharger()));
    if (!photosNow && !foldersDue) {
      await noteJobRan(now, 'waits for the charger');
      await BackupLog.add('waits for the charger');
      await armBackup();
      return true;
    }
    // Nearly empty, a backup can wait for the charger, which starts one by itself. The button still works.
    if (!charging && await _lowBattery()) {
      await noteJobRan(now, 'waits: battery low');
      await BackupLog.add('waits: battery low');
      await armBackup();
      return true;
    }
    await noteJobRan(now, photos ? 'photos' : 'folders');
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
        if (!RunLock.held(await lockFile())) await saveLast(BackupResult()..stopped = 'unreachable');
        await BackupLog.add('the server cannot be reached');
        if (!RunLock.held(await lockFile())) await runEnds(null, soon: true);
        await armBackup();
        return true;
      }
      final me = await api.me();
      await BackupMonitor.asked(take: true);
      // What came during a run goes with it, not after the next one has been noticed.
      for (var round = 0; round < 5; round++) {
        final r = await BackupMonitor.runHere(api, RealPhone(), me.rootId, photos: photosNow, allFolders: asked.all && round == 0, only: round == 0 ? asked.only : null, since: began);
        await BackupLog.add('sent ${r.sent}, failed ${r.failed}, left ${r.left}, waiting ${r.waiting}${r.stopped == null ? '' : ', stopped: ${r.stopped}'}${r.elsewhere ? ', another run is going on' : ''}${r.taken ? ', another run took over' : ''}${r.newest == null ? '' : ', newest photo taken ${now.difference(DateTime.fromMillisecondsSinceEpoch(r.newest!)).inSeconds} s before this run'}');
        if (r.sent == 0 || r.stopped != null || r.elsewhere || r.taken || asked.only != null) break;
      }
    } on ApiError catch (e) {
      await saveLast(BackupResult()..stopped = e.message);
      await BackupLog.error('backup', '${e.status} ${e.code} ${e.message}');
    } catch (e, stack) {
      await saveLast(BackupResult()..stopped = '$e'); // said on the Backup screen, not lost here
      await BackupLog.error('backup', e, stack);
    }
    await armBackup();
    return true;
  });
}

const lowBatteryPercent = 15;

Future<bool> _lowBattery() async {
  try {
    final level = (await Folders.phoneState())['battery'];
    return level is int && level >= 0 && level <= lowBatteryPercent;
  } on Exception {
    return false;
  }
}

/// When the next set time is, of the photos' and the folders'.
DateTime? nextSetTime(BackupTiming? photos, DateTime? photosRan, List<WatchedFolder> folders, DateTime now) {
  DateTime? first;
  void consider(DateTime at) {
    if (first == null || at.isBefore(first!)) first = at;
  }
  if (photos != null) consider(photos.next(now, photosRan));
  for (final f in folders) {
    consider(f.timing.next(now, f.overAt ?? f.lastRun));
  }
  return first;
}

/// Tells Android what should start a backup, as things stand now. [title] and [text] are for the quiet
/// notification, in the person's language: the background task has none, and leaves them as they are.
Future<void> armBackup({String? title, String? text, String? hint, String? sending, String? progressName, String? readyName}) async {
  try {
    final p = await SharedPreferences.getInstance();
    await p.reload();
    final cameraOn = p.getBool(enabledKey) ?? false;
    final folders = await watchedFolders();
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
      paused: timing == null && state != null && state.paused,
      hot: await waitsToCool(),
      // A net under the rest, which looks at a few numbers on Android's side without waking Flutter. With
      // the service hearing everything, once an hour is enough.
      checkMinutes: instant ? 60 : 15,
      title: title,
      text: text,
      hint: hint,
      sending: sending,
      progressName: progressName,
      readyName: readyName,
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
  if (!cameraOn && folders.isEmpty) {
    await Workmanager().cancelByUniqueName(taskName);
    await Folders.disarm();
    return;
  }
  await Workmanager().cancelByUniqueName(taskName); // from when the regular check woke Flutter
  // Photos off, it is the folders that it waits for (K1702: 'new photos' with photos off).
  await armBackup(title: 'KeptBox', text: cameraOn ? t('Ready to back up new photos') : t('Ready to back up your folders'), hint: t('Keeps backups instant on this phone. Tap to hide this line; backups go on.'), sending: t('Getting the backup ready'), progressName: t('Backups and transfers'), readyName: t('Ready to back up'));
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
