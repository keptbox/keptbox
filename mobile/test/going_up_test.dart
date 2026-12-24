import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/backup_monitor.dart';
import 'package:keptbox/camera_backup.dart';
import 'package:keptbox/going_up.dart';
import 'package:keptbox/phone_media.dart';

// How far a photo is on its way up, in its own corner (the owner, 2026-12-22): with 800 on their way the page is as
// quick as with none, as a corner draws only itself, and only for a new figure.

void main() {
  final up = GoingUp.instance, monitor = BackupMonitor.instance;
  final all = [for (var i = 0; i < 800; i++) 'p$i'];

  tearDown(() {
    up.now({});
    up.forget(all);
    monitor
      ..live = null
      ..recent = [];
  });

  Future<void> show(WidgetTester tester, List<String> assets, {PhotoBadge badge = PhotoBadge.notBackedUp, double scale = 1}) => tester.pumpWidget(MaterialApp(
        home: GridView.count(crossAxisCount: 4, children: [for (final a in assets) Stack(key: ValueKey(a), children: [GoingUpCorner(a, badge, scale: scale)])]),
      ));
  Finder inside(String asset, Finder what) => find.descendant(of: find.byKey(ValueKey(asset)), matching: what);
  Finder mark(String asset, PhotoBadge badge) => inside(asset, find.byKey(ValueKey(badge)));
  double? ring(WidgetTester tester, String asset) => tester.widget<CircularProgressIndicator>(inside(asset, find.byType(CircularProgressIndicator))).value;

  testWidgets('it waits, goes, and is through, each in its corner', (tester) async {
    await show(tester, ['p0', 'p1']);
    expect(mark('p0', PhotoBadge.notBackedUp), findsOneWidget);
    up.asked(['p0']);
    await tester.pump();
    expect(mark('p0', PhotoBadge.uploading), findsOneWidget);
    up.now({'p0': .42});
    await tester.pump();
    expect(ring(tester, 'p0'), .42);
    expect(inside('p0', find.text('42%')), findsOneWidget);
    final disc = inside('p0', find.byWidgetPredicate((w) => w is DecoratedBox && w.decoration == const BoxDecoration(shape: BoxShape.circle, color: Colors.black54)));
    expect(tester.getRect(disc).contains(tester.getRect(find.byType(CircularProgressIndicator)).inflate(1).topLeft), true, reason: 'dark under the whole ring: a white photo hid it');
    up.now({});
    up.through('p0');
    await tester.pump();
    expect(mark('p0', PhotoBadge.backedUp), findsOneWidget);
    expect(mark('p1', PhotoBadge.notBackedUp), findsOneWidget, reason: 'nobody asked for that one');
    up.forget(['p0']);
    await tester.pump();
    expect(mark('p0', PhotoBadge.notBackedUp), findsOneWidget, reason: 'what the page says counts again');
  });

  testWidgets('a backup says it too, by the name it gives a photo; one of folders does not', (tester) async {
    await show(tester, ['p1', 'p11'], badge: PhotoBadge.uploading);
    monitor.live = LiveBackup(total: 2, files: [LiveFile('p1@7', 'a.jpg', 200, sent: 50)]);
    up.notifyListeners();
    await tester.pump();
    expect(ring(tester, 'p1'), .25);
    expect(mark('p11', PhotoBadge.uploading), findsOneWidget);
    monitor
      ..live = LiveBackup(total: 2)
      ..recent = [SentFile('a.jpg', 200, 1, id: 'p1', node: 'n1')];
    up.notifyListeners();
    await tester.pump();
    expect(mark('p1', PhotoBadge.backedUp), findsOneWidget);
    monitor
      ..live = LiveBackup(total: 2, inFolders: true, files: [LiveFile('p11@7', 'a.jpg', 200, sent: 50)])
      ..recent = [SentFile('a.jpg', 200, 1, id: 'p1', node: 'n1', failed: true)];
    up.notifyListeners();
    await tester.pump();
    expect(find.byType(CircularProgressIndicator), findsNothing);
    expect(mark('p1', PhotoBadge.uploading), findsOneWidget, reason: 'one that failed is not there');
  });

  testWidgets('with 800 on their way a new figure draws one corner, and one that says the same none', (tester) async {
    await show(tester, all);
    up.asked(all);
    up.now({'p0': .10});
    await tester.pump();
    final drawn = <Widget>[];
    debugOnRebuildDirtyWidget = (e, _) => drawn.add(e.widget);
    addTearDown(() => debugOnRebuildDirtyWidget = null);
    up.now({'p0': .104, 'p799': 0}); // the last is far below the screen
    await tester.pump();
    expect(drawn.whereType<GoingUpCorner>(), isEmpty);
    up.now({'p0': .5});
    await tester.pump();
    expect([for (final w in drawn.whereType<GoingUpCorner>()) w.asset], ['p0']);
    expect(drawn.length, lessThan(40), reason: 'the ring and its text, not the grid');
    debugOnRebuildDirtyWidget = null;
  });

  test('hundreds of chunks a second are told a few times', () {
    var told = 0;
    void hear() => told++;
    up.addListener(hear);
    addTearDown(() => up.removeListener(hear));
    for (var i = 0; i < 1000; i++) {
      up.now({'p0': i / 1000});
    }
    expect(told, lessThan(20));
  });

  testWidgets('small squares have the ring without the figure', (tester) async {
    await show(tester, ['p0'], scale: .4);
    up.now({'p0': .5});
    await tester.pump();
    expect(ring(tester, 'p0'), .5);
    expect(find.text('50%'), findsNothing);
  });
}
