import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/backup_monitor.dart';
import 'package:keptbox/camera_backup.dart';
import 'package:keptbox/pool.dart';
import 'package:keptbox/screens/night_backup.dart';
import 'package:keptbox/share_in.dart' show platform;
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/waits.dart';
import 'package:shared_preferences/shared_preferences.dart';

/// A backup whose runs end as the test says.
class _Backup extends BackupMonitor {
  _Backup(this.runs) {
    enabled = true;
    phoneIs = const PhoneNow(charging: true, wifi: true);
  }
  final List<({int sent, int left, int failed, String? stopped})> runs;
  int began = 0;

  @override
  Future<void> refresh() async => notifyListeners();

  Future<void> go() async {
    final r = runs[began < runs.length ? began : runs.length - 1];
    began++;
    live = LiveBackup(total: r.sent + r.left, done: 1, bytes: r.sent * 1000000, at: 0);
    notifyListeners();
    await Future<void>.delayed(const Duration(minutes: 10));
    live = null;
    photoState = PhotoState(at: DateTime(2026, 12, 23, 1, began), left: r.left, failed: r.failed, stopped: r.stopped);
    last = (DateTime(2026, 12, 23, 1, began), BackupResult()..sent = r.sent..failed = r.failed..left = r.left..stopped = r.stopped);
    notifyListeners();
  }
}

void main() {
  final told = <(String, Object?)>[];
  setUp(() {
    SharedPreferences.setMockInitialValues({});
    told.clear();
    TestWidgetsFlutterBinding.ensureInitialized();
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(platform, (c) async {
      told.add((c.method, c.arguments));
      return null;
    });
  });
  tearDown(() => TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(platform, null));

  Future<Night> open(WidgetTester tester, _Backup b) async {
    final night = Night(b, b.go, clock: () => DateTime(2026, 12, 23, 3, 12));
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: NightBackupScreen(night: night)));
    await tester.pump();
    return night;
  }

  Object? lastOf(String what) => told.lastWhere((x) => x.$1 == what).$2;
  Future<void> close(WidgetTester tester) async {
    await tester.pumpWidget(const SizedBox());
    await tester.pump(const Duration(minutes: 11)); // a run going on ends in its own time
  }

  testWidgets('with the server away in the middle it says so, not how fast it was', (tester) async {
    final b = _Backup([(sent: 5, left: 0, failed: 0, stopped: null)]);
    await open(tester, b);
    b
      ..live = LiveBackup(total: 5, done: 1, away: true, at: 0)
      ..refresh();
    await tester.pump();
    expect(find.text('Your server cannot be reached, at home or from outside'), findsOneWidget);
    expect(find.textContaining('/s'), findsNothing);
    await close(tester);
  });

  testWidgets('the screen goes dark and stays on, several files at once; a touch brings the buttons', (tester) async {
    final b = _Backup([(sent: 5, left: 0, failed: 0, stopped: null)]);
    await open(tester, b);
    expect((lastOf('keepAwake'), await uploadWidth()), (true, Night.width));
    double buttons() => tester.widget<AnimatedOpacity>(find.ancestor(of: find.text('Close'), matching: find.byType(AnimatedOpacity))).opacity;
    expect(buttons(), 1);
    await tester.pump(const Duration(seconds: 9));
    expect((buttons(), lastOf('dim')), (0, true));
    await tester.tapAt(const Offset(100, 100));
    await tester.pump();
    expect((buttons(), lastOf('dim')), (1, false));
    await close(tester);
    expect((lastOf('keepAwake'), lastOf('dim'), widthAtLeast), (false, false, null), reason: 'the phone is as it was');
  });

  testWidgets('it goes on after the network was away, and says in the morning what went', (tester) async {
    final b = _Backup([(sent: 100, left: 20, failed: 0, stopped: 'unreachable'), (sent: 0, left: 20, failed: 0, stopped: 'unreachable'), (sent: 20, left: 0, failed: 0, stopped: null)]);
    final night = await open(tester, b);
    await tester.pump(const Duration(minutes: 10));
    await tester.pump();
    expect(find.textContaining('Your server cannot be reached'), findsOneWidget);
    expect(night.done, isFalse);
    for (var i = 0; i < 25; i++) {
      await tester.pump(const Duration(minutes: 1));
    }
    expect((b.began, night.done), (3, true));
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('Everything is backed up'), findsOneWidget);
    expect(find.text('Finished at 3:12 AM'), findsOneWidget);
    expect(find.textContaining('120 sent'), findsOneWidget);
    expect(lastOf('keepAwake'), false, reason: 'the phone may sleep now');
    expect(widthAtLeast, isNull);
    await close(tester);
    expect(b.began, 3);
  });

  testWidgets('a full server ends it at once, and is said', (tester) async {
    final b = _Backup([(sent: 7, left: 300, failed: 0, stopped: 'full')]);
    final night = await open(tester, b);
    await tester.pump(const Duration(minutes: 10));
    await tester.pump(const Duration(seconds: 1));
    expect(night.done, isTrue);
    expect(find.text('Not everything went'), findsOneWidget);
    expect(find.text('The server’s disk is full · 300 to go'), findsOneWidget);
    await close(tester);
    expect(b.began, 1);
  });

  testWidgets('a file that never goes is not tried all night', (tester) async {
    final b = _Backup([(sent: 7, left: 0, failed: 1, stopped: null), (sent: 0, left: 0, failed: 1, stopped: null)]);
    final night = await open(tester, b);
    for (var i = 0; i < 80 && !night.done; i++) {
      await tester.pump(const Duration(minutes: 1));
    }
    expect((night.done, b.began), (true, 4));
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('1 could not be sent'), findsOneWidget);
    await close(tester);
  });

  testWidgets('stopped from the notification it stays stopped', (tester) async {
    final b = _Backup([(sent: 7, left: 30, failed: 0, stopped: 'paused')]);
    final night = await open(tester, b);
    await tester.pump(const Duration(minutes: 10));
    await tester.pump(const Duration(seconds: 1));
    expect((night.done, b.began), (true, 1));
    expect(find.text('Not everything went'), findsOneWidget);
    expect(find.textContaining('Stopped. 30 still to go.'), findsOneWidget);
    await close(tester);
  });
}
