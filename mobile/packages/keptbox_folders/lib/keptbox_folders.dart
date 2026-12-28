import 'dart:async';

import 'package:flutter/services.dart';

const _channel = MethodChannel('keptbox/folders');

/// The phone's side does not have this call: iOS until K1795, and what iOS has no counterpart for after it.
/// Calls that must hand back a folder's contents raise it as a [PlatformException] with this code; the rest
/// answer as a phone that has nothing of the kind would (nothing picked, nothing found, cannot delete).
const notHere = 'not_here';

/// A call the phone's side may not have. [orElse] is its answer then; without one, the call fails with [notHere],
/// for calls where any made-up answer could be taken for the real thing (an empty folder is not a missing one).
Future<T?> _call<T>(String method, [Object? args, T? Function()? orElse]) async {
  try {
    return await _channel.invokeMethod<T>(method, args);
  } on MissingPluginException {
    if (orElse != null) return orElse();
    throw PlatformException(code: notHere, message: 'Not on this phone: $method');
  }
}

class PickedFolder {
  PickedFolder(this.uri, this.name);
  final String uri, name;
}

/// A listing ended by Stop before it was through.
class ListingStopped implements Exception {
  const ListingStopped();
}

class FolderEntry {
  FolderEntry(this.id, this.path, this.size, this.mtime);
  final String id, path; // path is relative to the folder, with / between parts
  final int size, mtime;
}

class OpenedEntry {
  OpenedEntry(this.key, this.size);
  final String key;
  final int size;
}

/// Folders chosen in Android's picker. Read only, unless deleting was allowed for one of them.
class Folders {
  /// The plugin itself, for the photo library an iPhone has here (PhotoLibrary.swift).
  static MethodChannel get channel => _channel;

  /// Null if the person went back. [at]: where to begin, the address of a folder as another phone may have had it.
  static Future<PickedFolder?> pick({String? at}) async {
    final Map<dynamic, dynamic>? got = await _call('pick', at == null ? null : {'at': at}, () => null);
    return got == null ? null : PickedFolder(got['uri'], got['name']);
  }

  /// Everything below the folder. A folder of thousands takes minutes: [counted] hears how many were seen so
  /// far, about every half second, and [stop] ends it in the middle, with a [ListingStopped].
  static Future<List<FolderEntry>> list(String uri, {void Function(int seen)? counted, bool Function()? stop}) async {
    Timer? ask;
    if (counted != null || stop != null) {
      var asking = false;
      ask = Timer.periodic(const Duration(milliseconds: 500), (_) async {
        if (asking) return;
        asking = true;
        try {
          if (stop?.call() ?? false) await _channel.invokeMethod('stopListing', {'uri': uri});
          final n = counted == null ? null : await _channel.invokeMethod<int>('listed', {'uri': uri});
          if (n != null && n >= 0) counted!(n);
        } on PlatformException {
          // an older build of the plugin: no count, the listing goes on all the same
        } on MissingPluginException {
          // the same
        } finally {
          asking = false;
        }
      });
    }
    try {
      final List<dynamic> got = (await _call<List<dynamic>>('list', {'uri': uri}))!;
      return [for (final f in got) FolderEntry(f['id'], f['path'], f['size'], f['mtime'])];
    } on PlatformException catch (e) {
      if (e.code == 'stopped') throw const ListingStopped();
      rethrow;
    } finally {
      ask?.cancel();
    }
  }

  /// The folders right in this one, or in the one of this [id] below it. One level at a time: quick, however much is in them.
  static Future<List<({String id, String name})>> inside(String uri, [String? id]) async {
    try {
      final got = await _call<List<dynamic>>('inside', {'uri': uri, 'id': id});
      return [for (final f in got ?? const []) (id: f['id'] as String, name: f['name'] as String)];
    } on PlatformException catch (e) {
      if (e.code != notHere) rethrow;
    }
    // iOS: from the whole list, where a folder is known by its path.
    final above = id == null ? '' : '$id/';
    final names = {for (final f in await list(uri)) if (f.path.startsWith(above) && f.path.indexOf('/', above.length) > 0) f.path.substring(above.length, f.path.indexOf('/', above.length))};
    return [for (final name in names) (id: '$above$name', name: name)];
  }

  static Future<OpenedEntry> open(String uri, String id) async {
    final Map<dynamic, dynamic> got = (await _call<Map<dynamic, dynamic>>('open', {'uri': uri, 'id': id}))!;
    return OpenedEntry(got['key'], got['size']);
  }

  static Future<Uint8List> read(String key, int offset, int count) async => (await _call<Uint8List>('read', {'key': key, 'offset': offset, 'count': count}))!;

  static Future<void> close(String key) => _call('close', {'key': key}, () {});

  /// The SHA-256 of a file, as it is now.
  static Future<String> sha256(String uri, String id) async => (await _call<String>('sha256', {'uri': uri, 'id': id}))!;

  /// Its address, for asking Android about it.
  static Future<String> documentUri(String uri, String id) async => (await _call<String>('documentUri', {'uri': uri, 'id': id}))!;

  /// A folder is picked for reading: deleting from it has to be allowed apart, and only of that folder.
  static Future<bool> canDelete(String uri) async => await _call<bool>('canDelete', {'uri': uri}, () => false) ?? false;
  static Future<bool> allowDelete(String uri) async => await _call<bool>('allowDelete', {'uri': uri}, () => false) ?? false;
  static Future<bool> delete(String uri, String id) async => await _call<bool>('delete', {'uri': uri, 'id': id}, () => false) ?? false;


  /// Deletes it only if it is still as long, and was last changed when, as it was listed. False: it is another now.
  static Future<bool> deleteAs(String uri, FolderEntry e) async => await _call<bool>('deleteAs', {'uri': uri, 'id': e.id, 'size': e.size, 'mtime': e.mtime}, () => false) ?? false;

  /// How hot the phone is. Level 0: fine. 1: too hot for what starts by itself. 2: too hot for anything.
  static Future<({int level, double celsius})> heat() async {
    final h = await _call<Map<dynamic, dynamic>>('heat', null, () => null) ?? const {};
    return (level: (h['level'] as int?) ?? 0, celsius: (h['celsius'] as num?)?.toDouble() ?? 0);
  }

  /// A run through the photos begins: what comes after this is for the next one.
  static Future<void> runStarts() => _call('runStarts', null, () {});

  /// A run begins. [token] is in its lock: should what does the run end without [runEnds], Android goes on with
  /// it. [byHand]: someone asked for it, so it does not wait for a charger. [onScreen]: the app does it itself,
  /// and is kept alive for it.
  static Future<void> runBegins(String token, {required bool byHand, required bool onScreen}) => _call('runBegins', {'token': token, 'byHand': byHand, 'onScreen': onScreen}, () {});

  /// The run ended in order. Null: whichever it was. [soon]: for the connection, and is to be tried again soon.
  static Future<void> runEnds(String? token, {bool soon = false}) => _call('runEnds', {'token': token, 'soon': soon}, () {});

  /// A run of the app's own is over: a photo taken while it went on asked in vain for one, and gets it now.
  static Future<void> meanwhile() => _call('meanwhile', null, () {});

  /// Removes the channels of earlier versions from Android's list.
  static Future<void> tidyChannels() => _call('tidyChannels', null, () {});

  /// Whether a charger is connected. True when it cannot tell: nothing is held back for that.
  static Future<bool> isCharging() async => await _call<bool>('isCharging', null, () => true) ?? true;

  /// The phone's own photo or video of this name and size, by its number in Android's media list.
  static Future<String?> findPhoto(String name, int size) => _call<String>('findPhoto', {'name': name, 'size': size}, () => null);

  /// The phone's own photos and videos of these names and sizes, in one look: "name|size" → its number.
  static Future<Map<String, String>> findPhotos(List<(String, int)> wanted) async =>
      ((await _call<Map<dynamic, dynamic>>('findPhotos', {'names': [for (final w in wanted) w.$1], 'sizes': [for (final w in wanted) w.$2]}, () => null)) ?? const {}).cast<String, String>();

  /// How long each of these photos and videos is, in one look at the phone's list. Those it does not know are left out.
  static Future<Map<String, int>> photoSizes(List<String> ids) async =>
      ((await _call<Map<dynamic, dynamic>>('photoSizes', {'ids': ids}, () => null)) ?? const {}).cast<String, int>();

  /// On iOS, the photo as KeptBox keeps it, written out for reading: as it was edited, a Live Photo with its film in it.
  /// Null when it is gone; with [whole], also when the phone's has more than would be in it. An error when it cannot be read.
  static Future<String?> photoFile(String id, {bool whole = false}) => _call<String>('photoFile', {'id': id, 'whole': whole}, () => null);

  /// On iOS, puts a photo or film of KeptBox into the phone's photos, a Live Photo as one again. Answers which it is there.
  static Future<String?> savePhoto(String path, {required String name, required bool video, int? taken}) =>
      _call<String>('savePhoto', {'path': path, 'name': name, 'video': video, 'taken': taken}, () => null);

  /// What [photoFile] wrote is not needed any more.
  static Future<void> forgetPhotoFiles() async => await _call<void>('forgetPhotoFiles', null, () {});

  /// When a picture itself says it was taken, by its camera's clock: "2026:12:25 16:40:00". Null when it does not say.
  static Future<String?> pictureClock(String path) => _call<String>('pictureClock', {'path': path}, () => null);

  /// Where the phone keeps that photo, if the app can read it there.
  static Future<String?> photoPath(String id) => _call<String>('photoPath', {'id': id}, () => null);

  /// What of the phone's photos changed since the last look with this [key] that left nothing ([photosLooked]): a map with
  /// 'mark', the photos as they are now, and 'changed', album → ids. Without 'mark' the phone cannot say; without 'changed'
  /// all are to be looked at: asked for with [whole], chosen otherwise, too much changed, or, for a run in the background
  /// ([week]), it is the one of the week.
  static Future<Map<dynamic, dynamic>?> photoNews(String key, List<String>? albums, {required bool whole, required bool week}) =>
      _call<Map<dynamic, dynamic>>('photoNews', {'key': key, 'albums': albums, 'whole': whole, 'week': week}, () => null);

  /// The look that began at [mark] went to its end and left nothing.
  static Future<void> photosLooked(String mark, String key, {required bool whole}) => _call('photosLooked', {'mark': mark, 'key': key, 'whole': whole}, () {});

  /// Whether a photo of these albums (null: any) changed since a run last began. Null: the phone cannot say.
  static Future<bool?> photosChanged(String key, List<String>? albums) => _call<bool>('photosChanged', {'key': key, 'albums': albums}, () => null);

  /// Whether the phone lets the app read photos. Unlike photo_manager, this works in the background.
  static Future<bool> canReadPhotos() async => await _call<bool>('canReadPhotos', null, () => false) ?? false;

  /// Tells Android what should start a backup. [watch]: new photos. [waitWifi]: something waits for
  /// Wi-Fi. [alarmAt]: the next set time, in milliseconds. [instant]: a quiet service that hears all
  /// of it at once. [chargerOnly]: nothing starts by itself without a charger. [pending]: a run left
  /// something. [stoppedAt]: when the person stopped it, in milliseconds, which holds for a while or until the charger is on. [hot]: it stopped for the heat, so look again until the phone has cooled.
  /// [checkMinutes]: how often the net under all this looks. [albums]: a photo elsewhere starts nothing; null: all. The charger is always listened for. Null
  /// texts stay as they were.
  static Future<void> arm({required bool watch, required bool waitWifi, int? alarmAt, required bool instant, bool chargerOnly = false, bool wantsCharger = false, bool pending = false, int? stoppedAt, bool hot = false, int checkMinutes = 60, List<String>? albums, List<String> addresses = const [], bool dataToo = true, bool leftForWifi = false, String? title, String? text, String? hint, String? sending, String? progressName, String? readyName, String? tileName}) => _call('arm', {
        'watch': watch,
        'waitWifi': waitWifi,
        'alarmAt': alarmAt,
        'instant': instant,
        'chargerOnly': chargerOnly,
        'wantsCharger': wantsCharger,
        'pending': pending,
        'stoppedAt': stoppedAt,
        'hot': hot,
        'checkMinutes': checkMinutes,
        'albums': albums,
        'addresses': addresses,
        'dataToo': dataToo,
        'leftForWifi': leftForWifi,
        'title': title,
        'text': text,
        'hint': hint,
        'sending': sending,
        'progressName': progressName,
        'readyName': readyName,
        'tileName': tileName,
      }, () {});

  static Future<void> disarm() => _call('disarm', null, () {});

  /// What decides how freely the phone lets the app run.
  static Future<Map<dynamic, dynamic>> phoneState() async => await _call<Map<dynamic, dynamic>>('phoneState', null, () => null) ?? const {};

  /// Asks whether "Back up now" may stand among the phone's quick settings. True: it is there now, or was already. False: no.
  /// Null: this phone lets no app ask (before Android 13, iOS), and the person puts it there by hand.
  static Future<bool?> addTile() => _call<bool>('addTile', null, () => null);

  /// Android's page for the quiet notification: below Android 13 it cannot be swiped away.
  static Future<void> hideReadyNotification() => _call('hideReadyNotification', null, () {});

  /// The page where Android 12 and up allow alarms on the minute.
  static Future<void> askExactAlarms() => _call('askExactAlarms', null, () {});

  static Future<void> forget(String uri) => _call('forget', {'uri': uri}, () {});

  /// Gives back every folder and file the person let this app into.
  static Future<void> forgetAll() => _call('forgetAll', null, () {});
}
