import 'dart:async';

import 'package:flutter/services.dart';

const _channel = MethodChannel('keptbox/folders');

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
  /// Null if the person went back.
  static Future<PickedFolder?> pick() async {
    final Map<dynamic, dynamic>? got = await _channel.invokeMethod('pick');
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
      final List<dynamic> got = await _channel.invokeMethod('list', {'uri': uri});
      return [for (final f in got) FolderEntry(f['id'], f['path'], f['size'], f['mtime'])];
    } on PlatformException catch (e) {
      if (e.code == 'stopped') throw const ListingStopped();
      rethrow;
    } finally {
      ask?.cancel();
    }
  }

  static Future<OpenedEntry> open(String uri, String id) async {
    final Map<dynamic, dynamic> got = (await _channel.invokeMethod('open', {'uri': uri, 'id': id}))!;
    return OpenedEntry(got['key'], got['size']);
  }

  static Future<Uint8List> read(String key, int offset, int count) async => (await _channel.invokeMethod<Uint8List>('read', {'key': key, 'offset': offset, 'count': count}))!;

  static Future<void> close(String key) => _channel.invokeMethod('close', {'key': key});

  /// The SHA-256 of a file, as it is now.
  static Future<String> sha256(String uri, String id) async => (await _channel.invokeMethod<String>('sha256', {'uri': uri, 'id': id}))!;

  /// Its address, for asking Android about it.
  static Future<String> documentUri(String uri, String id) async => (await _channel.invokeMethod<String>('documentUri', {'uri': uri, 'id': id}))!;

  /// A folder is picked for reading: deleting from it has to be allowed apart, and only of that folder.
  static Future<bool> canDelete(String uri) async => await _channel.invokeMethod<bool>('canDelete', {'uri': uri}) ?? false;
  static Future<bool> allowDelete(String uri) async => await _channel.invokeMethod<bool>('allowDelete', {'uri': uri}) ?? false;
  static Future<bool> delete(String uri, String id) async => await _channel.invokeMethod<bool>('delete', {'uri': uri, 'id': id}) ?? false;


  /// How hot the phone is. Level 0: fine. 1: too hot for what starts by itself. 2: too hot for anything.
  static Future<({int level, double celsius})> heat() async {
    final h = await _channel.invokeMethod<Map<dynamic, dynamic>>('heat') ?? const {};
    return (level: (h['level'] as int?) ?? 0, celsius: (h['celsius'] as num?)?.toDouble() ?? 0);
  }

  /// A run through the photos begins: what comes after this is for the next one.
  static Future<void> runStarts() => _channel.invokeMethod('runStarts');

  /// A run begins. [token] is in its lock: should what does the run end without [runEnds], Android goes on with
  /// it. [byHand]: someone asked for it, so it does not wait for a charger. [onScreen]: the app does it itself,
  /// and is kept alive for it.
  static Future<void> runBegins(String token, {required bool byHand, required bool onScreen}) => _channel.invokeMethod('runBegins', {'token': token, 'byHand': byHand, 'onScreen': onScreen});

  /// The run ended in order. Null: whichever it was. [soon]: for the connection, and is to be tried again soon.
  static Future<void> runEnds(String? token, {bool soon = false}) => _channel.invokeMethod('runEnds', {'token': token, 'soon': soon});

  /// Removes the channels of earlier versions from Android's list.
  static Future<void> tidyChannels() => _channel.invokeMethod('tidyChannels');

  /// Whether a charger is connected. True when it cannot tell: nothing is held back for that.
  static Future<bool> isCharging() async => await _channel.invokeMethod<bool>('isCharging') ?? true;

  /// The phone's own photo or video of this name and size, by its number in Android's media list.
  static Future<String?> findPhoto(String name, int size) => _channel.invokeMethod<String>('findPhoto', {'name': name, 'size': size});

  /// The phone's own photos and videos of these names and sizes, in one look: "name|size" → its number.
  static Future<Map<String, String>> findPhotos(List<(String, int)> wanted) async =>
      ((await _channel.invokeMethod<Map<dynamic, dynamic>>('findPhotos', {'names': [for (final w in wanted) w.$1], 'sizes': [for (final w in wanted) w.$2]})) ?? const {}).cast<String, String>();

  /// Where the phone keeps that photo, if the app can read it there.
  static Future<String?> photoPath(String id) => _channel.invokeMethod<String>('photoPath', {'id': id});

  /// Whether the phone lets the app read photos. Unlike photo_manager, this works in the background.
  static Future<bool> canReadPhotos() async => await _channel.invokeMethod<bool>('canReadPhotos') ?? false;

  /// Tells Android what should start a backup. [watch]: new photos. [waitWifi]: something waits for
  /// Wi-Fi. [alarmAt]: the next set time, in milliseconds. [instant]: a quiet service that hears all
  /// of it at once. [chargerOnly]: nothing starts by itself without a charger. [pending]: a run left
  /// something. [paused]: the person stopped it, which holds until the charger is on. [hot]: it stopped for the heat, so look again until the phone has cooled.
  /// [checkMinutes]: how often the net under all this looks. The charger is always listened for. Null
  /// texts stay as they were.
  static Future<void> arm({required bool watch, required bool waitWifi, int? alarmAt, required bool instant, bool chargerOnly = false, bool wantsCharger = false, bool pending = false, bool paused = false, bool hot = false, int checkMinutes = 60, String? title, String? text, String? hint, String? sending, String? progressName, String? readyName}) => _channel.invokeMethod('arm', {
        'watch': watch,
        'waitWifi': waitWifi,
        'alarmAt': alarmAt,
        'instant': instant,
        'chargerOnly': chargerOnly,
        'wantsCharger': wantsCharger,
        'pending': pending,
        'paused': paused,
        'hot': hot,
        'checkMinutes': checkMinutes,
        'title': title,
        'text': text,
        'hint': hint,
        'sending': sending,
        'progressName': progressName,
        'readyName': readyName,
      });

  static Future<void> disarm() => _channel.invokeMethod('disarm');

  /// What decides how freely the phone lets the app run.
  static Future<Map<dynamic, dynamic>> phoneState() async => await _channel.invokeMethod<Map<dynamic, dynamic>>('phoneState') ?? const {};

  /// Android's page for the quiet notification: below Android 13 it cannot be swiped away.
  static Future<void> hideReadyNotification() => _channel.invokeMethod('hideReadyNotification');

  /// The page where Android 12 and up allow alarms on the minute.
  static Future<void> askExactAlarms() => _channel.invokeMethod('askExactAlarms');

  static Future<void> forget(String uri) => _channel.invokeMethod('forget', {'uri': uri});

  /// Gives back every folder and file the person let this app into.
  static Future<void> forgetAll() => _channel.invokeMethod('forgetAll');
}
