import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:flutter_local_notifications/flutter_local_notifications.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'i18n.dart';
import 'phone.dart' show onIOS;
import 'ui/widgets.dart' show formatCount;

const _backup = 1, _vault = 2, _transfers = 3, _heat = 4, _alarm = 5, _arrivals = 6, _week = 7;

/// How often a notification saying how far something is changes: about once a second, so that it flows.
/// Some phones blink their light at every change, however quiet the channel; whoever minds turns progress
/// in notifications off (the backup's More settings), and only what is done or needs a look is said.
const _progressEvery = Duration(seconds: 1);

/// Where the choice is kept, for the app and for backups in the background alike.
const progressKey = 'notify-progress';

/// What a tap on a notification should open; the app sets it.
void Function(String? payload)? onNotificationTap;

/// What the phone shows in its notifications. Everything here may fail quietly: a
/// notification is never a reason for a backup to stop.
class Notify {
  /// For tests, where there is no phone to notify.
  static bool off = false;

  static final _plugin = FlutterLocalNotificationsPlugin();
  static bool _ready = false;

  static Future<void> _init() async {
    if (_ready) return;
    await _plugin.initialize(
      settings: const InitializationSettings(
        android: AndroidInitializationSettings('@drawable/ic_stat_keptbox'),
        iOS: DarwinInitializationSettings(requestAlertPermission: false, requestSoundPermission: false, requestBadgePermission: false), // asked by [ask], when there is a reason
      ),
      onDidReceiveNotificationResponse: (r) => onNotificationTap?.call(r.payload),
    );
    _ready = true;
  }

  /// From the start of the app, so that a tap on what the background task has shown reaches it: that
  /// task is another Dart world, which tells this one nothing.
  static Future<void> listen() async {
    if (off) return;
    try {
      await _init();
    } catch (_) {
      // Not on a phone.
    }
  }

  /// What the notification that started the app was for, if one did.
  static Future<String?> startedBy() async {
    if (off) return null;
    try {
      await _init();
      final how = await _plugin.getNotificationAppLaunchDetails();
      return how?.didNotificationLaunchApp == true ? how?.notificationResponse?.payload : null;
    } catch (_) {
      return null;
    }
  }

  static Future<void> ask() async {
    try {
      await _init();
      await _plugin.resolvePlatformSpecificImplementation<AndroidFlutterLocalNotificationsPlugin>()?.requestNotificationsPermission();
      await _plugin.resolvePlatformSpecificImplementation<IOSFlutterLocalNotificationsPlugin>()?.requestPermissions(alert: true, sound: true);
    } on MissingPluginException {
      // Not on a phone.
    } on PlatformException {
      // Asked already, or not allowed: the app works without.
    }
  }

  static final _shown = <int, DateTime>{};

  static bool? _wanted;

  /// Whether progress shows in notifications: on unless turned off.
  static Future<bool> progressWanted() async {
    if (_wanted case final w?) return w;
    try {
      return _wanted = (await SharedPreferences.getInstance()).getBool(progressKey) ?? true;
    } catch (_) {
      return true;
    }
  }

  static Future<void> setProgressWanted(bool on) async {
    _wanted = on;
    await (await SharedPreferences.getInstance()).setBool(progressKey, on);
    if (!on) {
      for (final id in [_backup, _vault, _transfers]) {
        try {
          await _plugin.cancel(id: id);
        } catch (_) {
          // Not on a phone.
        }
      }
    }
  }

  static Future<void> _progress(String title, String body, AndroidNotificationDetails details, {int id = _backup, String? payload}) async {
    final now = DateTime.now(), last = _shown[id];
    if (last != null && now.difference(last) < _progressEvery) return;
    if (!await progressWanted()) return;
    _shown[id] = now;
    await _show(title, body, details, id: id, payload: payload);
  }

  static Future<void> _show(String title, String body, AndroidNotificationDetails details, {int id = _backup, String? payload}) async {
    if (off || onIOS && !iosShows(details)) return;
    try {
      await _init();
      final loud = details.importance == Importance.high;
      await _plugin.show(id: id, title: title, body: body, notificationDetails: NotificationDetails(
        android: details,
        iOS: DarwinNotificationDetails(presentSound: loud, presentBadge: false, presentBanner: loud, interruptionLevel: loud ? InterruptionLevel.active : InterruptionLevel.passive),
      ), payload: payload);
    } catch (_) {
      // Not on a phone (a test: the plugin is not even set up), or not allowed. Never a reason to stop.
    }
  }

  /// On an iPhone each word on how far something is would come as a notification of its own, and good news that takes
  /// itself away on Android would stay: only what is to be looked at is shown there.
  @visibleForTesting
  static bool iosShows(AndroidNotificationDetails d) => !d.showProgress && !d.ongoing && d.timeoutAfter == null;

  static AndroidNotificationDetails _channel({bool ongoing = false, int? progress, int max = 100, int? goesAfter, bool unknown = false}) => AndroidNotificationDetails(
        'backup-progress', // the same as the Android side's. A new id: Android keeps a channel's settings for good
        t('Backups and transfers'),
        icon: '@drawable/ic_stat_keptbox',
        enableLights: false, // the channel asks for no light; a phone that blinks anyway is what the setting is for
        enableVibration: false,
        playSound: false,
        silent: true,
        timeoutAfter: goesAfter,
        importance: Importance.low,
        priority: Priority.low,
        ongoing: ongoing,
        onlyAlertOnce: true,
        showProgress: progress != null || unknown,
        indeterminate: unknown,
        progress: progress ?? 0,
        maxProgress: max,
        category: AndroidNotificationCategory.progress,
      );

  /// [part]: how far, counting the files on their way by how far each is. The percent goes in the
  /// title: some phones (the owner's Xiaomi) show only the title and the bar.
  static Future<void> backupRunning(int done, int total, String name, {double? part}) {
    final p = part ?? (total == 0 ? 0 : done / total);
    return _progress('${t('Backing up {done} of {total}', {'done': formatCount(done), 'total': formatCount(total)})} · ${percentText(p)}', name, _channel(ongoing: true, progress: (p * 1000).round(), max: 1000), payload: 'transfers');
  }

  /// A run still finding out what is new: where it looks and how far, so that it does not read as an upload
  /// (K1701). [part] null: nothing to go by, a bar that moves on its own.
  static Future<void> backupLooking(String title, String body, {double? part}) => _progress(
        part == null ? title : '$title · ${percentText(part)}',
        body,
        _channel(ongoing: true, progress: part == null ? null : (part * 1000).round(), max: 1000, unknown: part == null),
        payload: 'backup',
      );

  /// "42%", "%42" in Turkish.
  static String percentText(double part) => t('{n}%', {'n': (part.clamp(0.0, 1.0) * 100).floor()});

  /// Good news says itself and goes. Only what needs a person stays in the list.
  static Future<void> backupDone(int sent, {String? trouble}) {
    _shown.remove(_backup);
    if (trouble != null) return _show(t('Backup needs a look'), trouble, _channel(), payload: 'backup');
    return sent == 0 ? clear() : _show(t('Backup finished'), t('{n} files sent', {'n': sent}), _channel(goesAfter: 8000));
  }

  /// The words of the transfers' notification: what goes and how far, and a name.
  static String transfersTitle(int count, double part, {required bool up}) =>
      '${count == 1 ? (up ? t('Uploading') : t('Downloading')) : t('{n} transfers', {'n': count})} · ${percentText(part)}';

  /// Shown again at the next word, however soon: Android's keep-alive notice, which has the same id, has
  /// just been put in its place.
  static void transfersAgain() => _shown.remove(_transfers);

  /// Uploads and downloads going on; a tap opens the list of them.
  static Future<void> transfers(int count, double part, String name, {required bool up}) => _progress(
        transfersTitle(count, part, up: up),
        name,
        _channel(ongoing: true, progress: (part * 1000).round(), max: 1000),
        id: _transfers,
        payload: 'transfers',
      );

  static Future<void> transfersDone() {
    _shown.remove(_transfers);
    return clear(id: _transfers);
  }

  /// It stays until a run goes on or finds nothing: it is why nothing is being sent.
  static Future<void> tooHot() {
    _shown.remove(_backup);
    return _show(t('Backup paused: the phone is too hot'), t('It goes on by itself when the phone has cooled.'), _channel(), payload: 'backup');
  }

  /// The limit on mobile data was reached: what would go over it waits, and nothing is sent by halves (K7207).
  static Future<void> dataLimit(int left) {
    _shown.remove(_backup);
    return _show(t('Mobile data limit reached'), t('{n} files wait for Wi-Fi. The limit is on the Backup page.', {'n': left}), _channel(), payload: 'backup');
  }

  /// A run the person started goes on, unless it gets much hotter: they should know.
  static Future<void> warm(double celsius) => _show(t('The phone is getting hot'), t('{n} °C. Backup goes on because you started it.', {'n': celsius.round()}), _channel(goesAfter: 10000), id: _heat, payload: 'backup');

  /// Many files changed or gone at once (ADR 0070): the one notification that makes a sound.
  static Future<void> alarm(String title, String body) {
    alarmed?.call(title);
    return _show(
        title,
        body,
        AndroidNotificationDetails('warnings', t('Warnings'),
            icon: '@drawable/ic_stat_keptbox', importance: Importance.high, priority: Priority.high, category: AndroidNotificationCategory.error, styleInformation: BigTextStyleInformation(body)),
        id: _alarm,
        payload: 'alarm',
      );
  }

  /// Once a week, what the backup did (ADR 0081): quiet, as the backup's own.
  static Future<void> week(String title, String body) {
    weekly?.call(title, body);
    return _show(title, body, _channel(), id: _week, payload: 'backup');
  }

  /// For tests: told of each summary.
  @visibleForTesting
  static void Function(String title, String body)? weekly;

  /// Others sent files through an open link (ADR 0079). It stays until it is looked at.
  static Future<void> arrivals(String title, String body) {
    arrived?.call(title, body);
    return _show(title, body, AndroidNotificationDetails('arrivals', t('Files through your links'), icon: '@drawable/ic_stat_keptbox', category: AndroidNotificationCategory.social), id: _arrivals, payload: 'arrivals');
  }

  static Future<void> arrivalsSeen() => clear(id: _arrivals);

  /// For tests: told of each of those.
  @visibleForTesting
  static void Function(String title, String body)? arrived;

  /// For tests: told of each warning.
  @visibleForTesting
  static void Function(String title)? alarmed;

  /// A move into or out of the vault, which goes on while the app is in the background and locks
  /// the vault when it ends. The name of the file is not shown: the vault's names are private.
  static Future<void> vaultMoving(int i, int n, double part) =>
      _progress('${t('Moving {i} of {n} into the vault', {'i': i, 'n': n})} · ${percentText(part)}', '', _channel(ongoing: true, progress: (part * 1000).round(), max: 1000), id: _vault, payload: 'transfers');

  static Future<void> vaultMoved(int moved, int failed) {
    _shown.remove(_vault);
    return failed > 0
      ? _show(t('Vault: {n} could not be moved', {'n': failed}), t('They are where they were.'), _channel(), id: _vault)
      : _show(t('Moved to the vault: {n}', {'n': moved}), '', _channel(goesAfter: 6000), id: _vault);
  }

  /// For tests: told of each one taken away.
  @visibleForTesting
  static void Function(int id)? cleared;

  static Future<void> clear({int id = _backup}) async {
    cleared?.call(id);
    if (off) return;
    try {
      await _init();
      await _plugin.cancel(id: id);
    } catch (_) {
      // Not on a phone, or nothing to take away.
    }
  }
}
