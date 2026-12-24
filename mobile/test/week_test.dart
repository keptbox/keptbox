import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/camera_backup.dart';
import 'package:keptbox/folder_backup.dart';
import 'package:keptbox/notify.dart';
import 'package:keptbox/week.dart';
import 'package:shared_preferences/shared_preferences.dart';

// The weekly summary of the backup (ADR 0081).

void main() {
  late List<String> said;
  final monday = DateTime(2026, 12, 21, 10);
  DateTime later(int days, [int hours = 0]) => monday.add(Duration(days: days, hours: hours));

  setUp(() {
    SharedPreferences.setMockInitialValues({});
    said = [];
    Notify.weekly = (title, body) => said.add('$title | $body');
  });
  tearDown(() => Notify.weekly = null);

  test('once a week, with what all runs of it sent', () async {
    await BackupWeek.tell(waits: null, now: monday);
    await BackupWeek.add(10, 3 << 20, now: later(1));
    await BackupWeek.add(4, 1 << 20, now: later(3));
    await BackupWeek.tell(waits: null, now: later(6));
    expect(said, isEmpty);
    await BackupWeek.tell(waits: null, now: later(7));
    await BackupWeek.tell(waits: null, now: later(7, 1));
    expect(said, ['14 files backed up this week | 4.0 MB · Everything you chose is on your server.']);
    await BackupWeek.add(1, 1 << 20, now: later(9));
    await BackupWeek.tell(waits: '3 photos to go', now: later(14, 1));
    expect(said.last, '1 file backed up this week | 1.0 MB · 3 photos to go', reason: 'counted anew');
  });

  test('never at night: it waits for the morning, and loses nothing', () async {
    await BackupWeek.add(2, 0, now: monday);
    await BackupWeek.tell(waits: null, now: later(7, 13)); // 23:00
    expect(said, isEmpty);
    await BackupWeek.tell(waits: null, now: later(7, 23));
    expect(said, ['2 files backed up this week | Everything you chose is on your server.']);
  });

  test('a quiet week is not spoken of; one in which it stood still is', () async {
    await BackupWeek.tell(waits: null, now: monday);
    await BackupWeek.tell(waits: null, now: later(7));
    expect(said, isEmpty);
    await BackupWeek.tell(waits: 'Waiting for Wi-Fi', now: later(14));
    expect(said, ['Nothing was backed up this week | Waiting for Wi-Fi']);
  });

  test('turned off it says nothing, and turned on again it does not speak of the time before', () async {
    await BackupWeek.setWanted(false);
    await BackupWeek.add(5, 0, now: monday);
    await BackupWeek.tell(waits: null, now: later(7));
    await BackupWeek.setWanted(true);
    await BackupWeek.add(1, 0, now: later(8));
    await BackupWeek.tell(waits: null, now: later(14));
    expect(said, ['1 file backed up this week | Everything you chose is on your server.']);
  });

  test('a clock set back does not silence it for good', () async {
    await BackupWeek.add(5, 0, now: later(300));
    await BackupWeek.tell(waits: null, now: monday);
    await BackupWeek.tell(waits: null, now: later(7));
    expect(said, hasLength(1));
  });

  test('what waits, in words', () {
    final now = DateTime.now();
    String? of(PhotoState? s, [List<WatchedFolder> folders = const [], bool on = true]) => BackupWeek.waits(photosOn: on, photos: s, folders: folders);
    expect(of(PhotoState(at: now)), isNull);
    expect(of(PhotoState(at: now, left: 12)), '12 photos to go');
    expect(of(PhotoState(at: now, failed: 2)), '2 could not be sent');
    expect(of(PhotoState(at: now, stopped: 'full')), 'The server’s disk is full');
    expect(of(PhotoState(at: now, stopped: 'paused')), isNull);
    expect(of(null), 'Photos: not backed up yet');
    expect(of(null, const [], false), isNull);
    expect(of(PhotoState(at: now), [WatchedFolder('a', 'Signal', lastRun: now), WatchedFolder('b', 'Papers'), WatchedFolder('c', 'Notes', lastRun: now, unfinished: true)]), 'Not finished: Papers, Notes');
  });
}
