import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/api.dart' show ApiError;
import 'package:keptbox/camera_backup.dart';
import 'package:keptbox/folder_backup.dart';
import 'package:keptbox/phone.dart';
import 'package:keptbox/waits.dart';
import 'package:shared_preferences/shared_preferences.dart';

void main() {
  final now = DateTime(2026, 12, 22, 20);
  PhotoState state({int left = 0, int failed = 0, String? stopped, bool open = false, Duration ago = const Duration(minutes: 5)}) =>
      PhotoState(at: now.subtract(ago), left: left, failed: failed, stopped: stopped, open: open);
  Wait? photos(PhotoState? s, {BackupTiming? timing, DateTime? ranAt, bool chargerOnly = false, bool charging = false, bool wifi = true, int battery = 80, bool saver = false, (DateTime, String)? job}) =>
      photosWait(state: s, timing: timing, ranAt: ranAt, chargerOnly: chargerOnly, phone: PhoneNow(charging: charging, wifi: wifi, battery: battery, saver: saver), job: job, now: now);

  group('why the photos wait', () {
    test('nothing waits when all is through, nor when the person stopped it', () {
      expect(photos(state()), isNull);
      expect(photos(state(left: 5, stopped: 'paused')), isNull);
      expect(photos(state(), chargerOnly: true), isNull, reason: 'nothing to go');
    });

    test('while the phone spares its battery, and no longer on the charger', () {
      expect(photos(state(left: 7, stopped: 'saver'), saver: true), const Wait(Why.saver, left: 7));
      expect(photos(state(left: 7), saver: true), const Wait(Why.saver, left: 7));
      expect(photos(state(left: 7, stopped: 'saver')), const Wait(Why.soon, left: 7), reason: 'turned off');
      expect(photos(state(left: 7, stopped: 'saver'), saver: true, charging: true), const Wait(Why.soon, left: 7));
      expect(photos(state(left: 7, stopped: 'battery'), battery: 9), const Wait(Why.battery, left: 7));
      expect(photos(state(left: 7, stopped: 'battery'), battery: 60), const Wait(Why.soon, left: 7));
      expect(photos(state(), saver: true, job: (now, jobWaitsSaver)), const Wait(Why.saver));
      expect(photos(state(), saver: true), isNull, reason: 'nothing to go');
    });

    test('for Wi-Fi, and no longer once it is there', () {
      expect(photos(state(left: 7, stopped: 'wifi'), wifi: false), const Wait(Why.wifi, left: 7));
      expect(photos(state(left: 7, stopped: 'data'), wifi: false), const Wait(Why.data, left: 7));
      expect(photos(state(left: 7, stopped: 'wifi')), const Wait(Why.soon, left: 7));
    });

    test('for a charger, where that was chosen or the battery is low', () {
      expect(photos(state(left: 7), chargerOnly: true), const Wait(Why.charger, left: 7));
      expect(photos(state(left: 7), chargerOnly: true, charging: true), const Wait(Why.soon, left: 7));
      expect(photos(state(left: 7), battery: 12), const Wait(Why.battery, left: 7));
      expect(photos(state(left: 7), battery: 12, charging: true), const Wait(Why.soon, left: 7));
      expect(photos(state(left: 7), battery: -1), const Wait(Why.soon, left: 7), reason: 'not known');
    });

    test('new ones no run has looked at yet: the job said it could not start', () {
      final at = now.subtract(const Duration(minutes: 1));
      expect(photos(state(), chargerOnly: true, job: (at, jobWaitsCharger)), const Wait(Why.charger));
      expect(photos(state(), battery: 9, job: (at, jobWaitsBattery)), const Wait(Why.battery));
      expect(photos(state(), chargerOnly: true, job: (now.subtract(const Duration(hours: 1)), jobWaitsCharger)), isNull, reason: 'a run has been through since');
      expect(photos(state(), job: (at, 'nothing due')), isNull);
      expect(photos(state(left: 7, stopped: 'full'), chargerOnly: true, job: (at, jobWaitsCharger)), const Wait(Why.charger, left: 7), reason: 'the last word counts, not how a run ended before it');
    });

    test('an album chosen a moment ago: nothing was looked through for it yet', () async {
      expect(photos(null, chargerOnly: true), const Wait(Why.charger));
      expect(photos(null, battery: 9), const Wait(Why.battery));
      expect(photos(null), const Wait(Why.soon));
      TestWidgetsFlutterBinding.ensureInitialized();
      SharedPreferences.setMockInitialValues({});
      final phone = RealPhone();
      await phone.choose({'camera'});
      await savePhotoState(BackupResult(), now);
      await phone.choose({'camera', 'chat'});
      expect(await loadPhotoState(), isNull, reason: 'the last run knew nothing of it');
      await savePhotoState(BackupResult(), now);
      await phone.choose({'camera'});
      expect(await loadPhotoState(), isNotNull, reason: 'one less leaves nothing to do');
      await markRunOpen(now);
      await phone.choose({'camera', 'chat'});
      expect((await loadPhotoState())!.open, isTrue, reason: 'a run that is under way stays known');
    });

    test('for what only the person or the server can mend', () {
      for (final (word, why) in [('hot', Why.hot), ('unreachable', Why.server), ('full', Why.full), ('quota', Why.quota), ('limit', Why.limit), ('away', Why.away), ('signed-out', Why.signedOut), ('permission', Why.permission)]) {
        expect(photos(state(stopped: word, left: 3)), Wait(why, left: 3), reason: word);
      }
    });

    test('for its time, said when; one cut off does not wait for it', () {
      const at2 = BackupTiming(mode: 'days', days: {1, 2, 3, 4, 5, 6, 7}, minute: 120);
      expect(photos(state(), timing: at2, ranAt: now.subtract(const Duration(hours: 18))), Wait(Why.time, at: DateTime(2026, 12, 23, 2)));
      expect(photos(state(open: true, left: 4), timing: at2, ranAt: now), const Wait(Why.soon, left: 4));
      expect(photos(null, timing: at2, ranAt: now), Wait(Why.time, at: DateTime(2026, 12, 23, 2)));
    });
  });

  group('why a folder waits', () {
    Wait? folder(WatchedFolder f, {bool charging = false, bool wifi = true, int battery = 80}) => folderWait(f, phone: PhoneNow(charging: charging, wifi: wifi, battery: battery), now: now);
    final hourly = WatchedFolder('u', 'WhatsApp', lastRun: now.subtract(const Duration(days: 2)));

    test('for Wi-Fi, a charger, the limit, or its time', () {
      expect(folder(hourly, wifi: false), const Wait(Why.wifi));
      expect(folder(hourly.copyWith(wifiOnly: false), wifi: false), const Wait(Why.soon));
      expect(folder(hourly.copyWith(chargerOnly: true)), const Wait(Why.charger));
      expect(folder(hourly, battery: 5), const Wait(Why.battery));
      expect(folder(hourly.copyWith(wifiOnly: false, overAt: () => now), wifi: false), const Wait(Why.data));
      expect(folder(hourly.copyWith(lastRun: now)), Wait(Why.time, at: hourly.timing.next(now, now)));
      expect(folder(hourly.copyWith(paused: true)), isNull);
    });
  });

  test('the server\'s refusals are told apart by what they are, not by their English words', () {
    String word(int status, String code) => stopWord(ApiError(status, code, 'words'));
    expect([word(507, 'disk_full'), word(413, 'quota_exceeded'), word(507, 'disk_limit'), word(503, 'disk_away'), word(401, 'unauthorized'), word(0, 'network'), word(503, 'http_error')],
        ['full', 'quota', 'limit', 'away', 'signed-out', 'unreachable', 'unreachable']);
    expect(word(500, 'internal'), 'words');
  });

  test('each has its words', () {
    final words = {for (final w in Why.values) waitText(Wait(w, at: now))};
    expect(words, hasLength(Why.values.length));
    expect(waitText(const Wait(Why.charger, left: 1200)), 'Waiting for the charger · 1,200 to go');
    expect(waitText(const Wait(Why.wifi)), 'Waiting for Wi-Fi');
  });
}
