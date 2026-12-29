import 'package:flutter/foundation.dart';

import 'api.dart' show ApiError;
import 'camera_backup.dart';
import 'folder_backup.dart';
import 'i18n.dart';
import 'network_wait.dart' show unreachable;
import 'ui/widgets.dart' show formatCount;

/// Why a backup that has something to do does nothing now (ADR 0067): one short sentence, the same wherever it shows.
enum Why { charger, battery, saver, wifi, data, hot, server, full, quota, limit, away, signedOut, permission, unreadable, unshared, vault, time, soon, other }

@immutable
class Wait {
  const Wait(this.why, {this.left = 0, this.at, this.words});
  final Why why;
  final int left; // how many still go; 0: not known
  final DateTime? at; // [Why.time]: when
  final String? words; // [Why.other]: the server's own

  /// The person or the server has to do something first: it does not pass by itself.
  bool get needsHelp => const {Why.full, Why.quota, Why.limit, Why.away, Why.signedOut, Why.permission, Why.unreadable, Why.unshared, Why.other}.contains(why);

  @override
  bool operator ==(Object other) => other is Wait && other.why == why && other.left == left && other.at == at && other.words == words;
  @override
  int get hashCode => Object.hash(why, left, at, words);
  @override
  String toString() => 'Wait($why, left $left, at $at, $words)';
}

/// How the phone is now. [battery] in percent, below 0 when not known.
class PhoneNow {
  const PhoneNow({required this.charging, required this.wifi, this.battery = -1, this.saver = false});
  final bool charging, wifi;
  final bool saver; // the phone's own battery saver is on
  final int battery;
  bool get low => !charging && battery >= 0 && battery <= lowBatteryPercent;

  /// Why a backup that starts by itself rests, as the word a run ends with, or null. The charger ends both.
  String? get rests => low ? 'battery' : !charging && saver ? 'saver' : null;
}

const lowBatteryPercent = 15;

/// What Android's own job writes down when it was time, but something is missing.
const jobWaitsCharger = 'waits for the charger', jobWaitsBattery = 'waits: battery low', jobWaitsSaver = 'waits: battery saver';

/// The server's refusal as one of the words a run ends with, or its own sentence where there is none.
String stopWord(ApiError e) => switch (e.code) {
      'disk_full' => 'full',
      'quota_exceeded' => 'quota',
      'disk_limit' => 'limit',
      'disk_away' => 'away',
      _ => e.status == 401 ? 'signed-out' : unreachable(e) ? 'unreachable' : e.message,
    };

Why? _said(String? stopped, PhoneNow phone) => switch (stopped) {
      null || 'paused' => null,
      'wifi' => phone.wifi ? null : Why.wifi,
      'data' => phone.wifi ? null : Why.data,
      'hot' => Why.hot,
      // Over once the charger is on, or the battery full enough: then it goes on.
      'battery' || 'saver' => _rests(phone),
      'unreachable' => Why.server,
      'full' => Why.full,
      'quota' => Why.quota,
      'limit' => Why.limit,
      'away' => Why.away,
      'signed-out' => Why.signedOut,
      'permission' => Why.permission,
      'unreadable' => Why.unreadable,
      'unshared' => Why.unshared,
      _ => Why.other,
    };

Why? _rests(PhoneNow phone) => switch (phone.rests) { null => null, 'saver' => Why.saver, _ => Why.battery };

/// What a run ended with, in words: one of the known ones, or the server's own sentence.
String stopText(String stopped) => waitText(Wait(_said(stopped, const PhoneNow(charging: true, wifi: false)) ?? Why.other, words: stopped));

/// Why the photos wait. With no [state] no run has looked at them yet. Null: nothing waits, or the person stopped it, which is said in its own way. [job]: when
/// Android's job last ran and what it wrote down. [ended]: how the last run of all ended, which may not have come to
/// the photos.
Wait? photosWait({required PhotoState? state, BackupTiming? timing, DateTime? ranAt, required bool chargerOnly, required PhoneNow phone, (DateTime, String)? job, String? ended, required DateTime now}) {
  if (state != null && state.paused) return null;
  final word = ended == null || ended == 'paused' ? state?.stopped : ended;
  final left = state?.left ?? 0, open = state?.open ?? false;
  // A new photo no run has looked at yet: the job was woken for it, and could not start.
  final held = job != null && (state == null || job.$1.isAfter(state.at)) && (const {jobWaitsCharger, jobWaitsBattery, jobWaitsSaver}.contains(job.$2));
  final pending = state == null || open || left > 0 || state.failed > 0 || (word != null && word != 'paused') || held;
  final timed = timing != null && !open && !(state != null && timing.due(now, ranAt)) ? timing.next(now, ranAt) : null;
  if (!pending) return timed == null ? null : Wait(Why.time, at: timed);
  if (_said(word, phone) case final why? when !held) return Wait(why, left: left, words: why == Why.other ? word : null);
  if (chargerOnly && !phone.charging) return Wait(Why.charger, left: left);
  if (_rests(phone) case final why?) return Wait(why, left: left);
  if (timed != null) return Wait(Why.time, left: left, at: timed);
  return Wait(Why.soon, left: left);
}

/// Why a watched folder waits; null for one the person stopped.
Wait? folderWait(WatchedFolder f, {required PhoneNow phone, required DateTime now}) {
  if (f.paused) return null;
  if (f.forOpen) return const Wait(Why.vault);
  if (f.overAt != null && !phone.wifi) return const Wait(Why.data);
  if (!f.due(now, wifi: phone.wifi)) return Wait(Why.time, at: f.next(now));
  if (f.wifiOnly && !phone.wifi) return const Wait(Why.wifi);
  if (f.chargerOnly && !phone.charging) return const Wait(Why.charger);
  if (_rests(phone) case final why?) return Wait(why);
  return const Wait(Why.soon);
}

String _clock(DateTime at) => '${at.hour.toString().padLeft(2, '0')}:${at.minute.toString().padLeft(2, '0')}';

/// [w] in one short sentence.
String waitText(Wait w, {DateTime? now}) {
  final what = switch (w.why) {
    Why.charger => t('Waiting for the charger'),
    Why.battery => t('The battery is low: waiting for the charger'),
    Why.saver => t('Battery saver is on: the backup rests'),
    Why.wifi => t('Waiting for Wi-Fi'),
    Why.data => t('Mobile data limit reached, the rest waits for Wi-Fi'),
    Why.hot => t('Backup paused: the phone is too hot'),
    Why.server => t('Your server cannot be reached, at home or from outside'),
    Why.full => t('The server’s disk is full'),
    Why.quota => t('Your space on the server is full'),
    Why.limit => t('The limit of this disk on the server is reached'),
    Why.away => t('The disk it goes to is not connected to the server'),
    Why.signedOut => t('Sign in again, and it goes on'),
    Why.permission => t('Allow access to photos in the phone settings.'),
    Why.unreadable => t('Some photo albums could not be read on this phone; the rest went. Settings → Advanced → Logs says which.'),
    Why.unshared => t('A folder you back up into is no longer shared with you. Choose another place for it.'),
    Why.vault => t('Waiting until you open the vault'),
    Why.time => _when(w.at!, now ?? DateTime.now()),
    Why.soon => t('Not finished. It goes on by itself.'),
    Why.other => w.words ?? t('Something went wrong'),
  };
  return w.left > 0 ? '$what · ${t('{n} to go', {'n': formatCount(w.left)})}' : what;
}

String _when(DateTime at, DateTime now) {
  final days = DateTime(at.year, at.month, at.day).difference(DateTime(now.year, now.month, now.day)).inHours / 24, time = _clock(at);
  return days < .5
      ? t('Next backup today at {time}', {'time': time})
      : days < 1.5
          ? t('Next backup tomorrow at {time}', {'time': time})
          : t('Next backup in {n} days, at {time}', {'n': days.round(), 'time': time});
}
