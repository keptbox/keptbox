import 'dart:convert';

import 'package:shared_preferences/shared_preferences.dart';

import 'camera_backup.dart' show PhotoState;
import 'folder_backup.dart' show WatchedFolder;
import 'i18n.dart';
import 'notify.dart';
import 'ui/widgets.dart' show formatCount, formatSize;
import 'waits.dart' show stopText;

/// What the backup of this phone sent since the last weekly summary (ADR 0081): one notification a week, by day, that says
/// it goes on by itself, or that it does not. Kept with "camera-", which goes with the account.
class BackupWeek {
  static const _key = 'camera-week', wantedKey = 'notify-week';
  static const length = Duration(days: 7);

  static Future<SharedPreferences> get _prefs async {
    final p = await SharedPreferences.getInstance();
    await p.reload(); // the app and the background task each write here
    return p;
  }

  static ({int from, int sent, int bytes})? _read(SharedPreferences p) {
    final saved = p.getString(_key);
    if (saved == null) return null;
    final j = jsonDecode(saved) as Map;
    return (from: j['from'] as int, sent: j['sent'] as int, bytes: j['bytes'] as int);
  }

  static Future<void> _write(SharedPreferences p, int from, int sent, int bytes) => p.setString(_key, jsonEncode({'from': from, 'sent': sent, 'bytes': bytes}));

  static Future<bool> wanted() async => (await _prefs).getBool(wantedKey) ?? true;
  static Future<void> setWanted(bool on) async => (await _prefs).setBool(wantedKey, on);

  /// A run has ended: what it sent.
  static Future<void> add(int sent, int bytes, {DateTime? now}) async {
    if (sent == 0) return;
    final p = await _prefs, w = _read(p);
    await _write(p, w?.from ?? (now ?? DateTime.now()).millisecondsSinceEpoch, (w?.sent ?? 0) + sent, (w?.bytes ?? 0) + bytes);
  }

  /// What of the backup is still to go or stands still, in words; null when all is through. [folders]: those not paused.
  static String? waits({required bool photosOn, PhotoState? photos, required List<WatchedFolder> folders}) {
    final behind = [for (final f in folders) if (f.unfinished || f.lastRun == null) f.name];
    final said = [
      if (photosOn)
        if (photos == null || photos.left > 0)
          photos == null ? t('Photos: not backed up yet') : t('{n} photos to go', {'n': formatCount(photos.left)})
        else if (photos.failed > 0)
          t('{n} could not be sent', {'n': formatCount(photos.failed)})
        else if (photos.stopped case final why? when why != 'paused')
          stopText(why),
      if (behind.isNotEmpty) t('Not finished: {names}', {'names': behind.join(', ')}),
    ];
    return said.isEmpty ? null : said.join(' · ');
  }

  /// From the background: says it when a week is over, never at night, and begins the next. [waits]: why something is
  /// still to go, in words, or null when all is through. A week with nothing new and nothing waiting is not spoken of.
  static Future<void> tell({required String? waits, DateTime? now}) async {
    final at = now ?? DateTime.now(), p = await _prefs, w = _read(p);
    if (w == null || w.from > at.millisecondsSinceEpoch) return _write(p, at.millisecondsSinceEpoch, w?.sent ?? 0, w?.bytes ?? 0); // the first, or the clock was set back
    if (at.difference(DateTime.fromMillisecondsSinceEpoch(w.from)) < length || at.hour < 9 || at.hour >= 21) return;
    await _write(p, at.millisecondsSinceEpoch, 0, 0);
    if (!(p.getBool(wantedKey) ?? true) || (w.sent == 0 && waits == null)) return;
    final title = switch (w.sent) {
      0 => t('Nothing was backed up this week'),
      1 => t('1 file backed up this week'),
      _ => t('{n} files backed up this week', {'n': formatCount(w.sent)}),
    };
    await Notify.week(title, [if (w.bytes > 0) formatSize(w.bytes), waits ?? t('Everything you chose is on your server.')].join(' · '));
  }
}
