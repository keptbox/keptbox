import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:keptbox/transfers.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/i18n.dart';
import 'package:keptbox/connection.dart';
import 'package:keptbox/screens/photos.dart';
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart';
import 'package:shared_preferences/shared_preferences.dart';

// A 1x1 PNG, so tiles have a picture without a network.
final _pixel = Uint8List.fromList(base64.decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=='));

void main() {
  testWidgets('holding a photo and dragging chooses everything passed over', (tester) async {
    SharedPreferences.setMockInitialValues({});
    tester.view.physicalSize = const Size(1080, 2400); // a phone: the second row is far from the edges
    tester.view.devicePixelRatio = 2.75;
    addTearDown(tester.view.reset);
    thumbnailOf = (api, node, size) => MemoryImage(_pixel);
    final now = DateTime.now().millisecondsSinceEpoch;
    final client = MockClient((r) async {
      final images = r.url.queryParameters['type'] == 'images';
      return http.Response(jsonEncode({'items': [if (images) for (var i = 0; i < 6; i++) {'id': 'p$i', 'name': 'p$i.jpg', 'kind': 'file', 'size': 10, 'mime': 'image/jpeg', 'rev': 1, 'mtime': now - i}]}), 200);
    });
    final api = Api('https://k', token: 't', client: client);
    final app = App(api: api, me: Me('robin', 'root'), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: PhotosScreen(app: app)));
    await tester.pumpAndSettle();
    final tiles = find.byType(Preview);
    expect(tiles, findsNWidgets(6));
    final finger = await tester.startGesture(tester.getCenter(tiles.at(0)));
    await tester.pump(const Duration(milliseconds: 700)); // held
    await finger.moveTo(tester.getCenter(tiles.at(1)));
    await tester.pump();
    await finger.moveTo(tester.getCenter(tiles.at(4)));
    await tester.pump();
    await finger.up();
    await tester.pumpAndSettle();
    expect(find.text('5 selected'), findsOneWidget, reason: 'the first five, passed over in order');
    // Dragging back from a chosen one lets them go again.
    final again = await tester.startGesture(tester.getCenter(tiles.at(4)));
    await tester.pump(const Duration(milliseconds: 700));
    await again.moveTo(tester.getCenter(tiles.at(3)));
    await tester.pump();
    await again.up();
    await tester.pumpAndSettle();
    expect(find.text('3 selected'), findsOneWidget);
  });

  testWidgets('with one chosen, holding another chooses all between, as in My files', (tester) async {
    SharedPreferences.setMockInitialValues({'memories': false});
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 2.75;
    addTearDown(tester.view.reset);
    thumbnailOf = (api, node, size) => MemoryImage(_pixel);
    final now = DateTime.now().millisecondsSinceEpoch;
    final client = MockClient((r) async => http.Response(jsonEncode({'items': [if (r.url.queryParameters['type'] == 'images') for (var i = 0; i < 8; i++) {'id': 'p$i', 'name': 'p$i.jpg', 'kind': 'file', 'size': 10, 'mime': 'image/jpeg', 'rev': 1, 'mtime': now - i}]}), 200));
    final api = Api('https://k', token: 't', client: client);
    final app = App(api: api, me: Me('robin', 'root'), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: PhotosScreen(app: app)));
    await tester.pumpAndSettle();
    final tiles = find.byType(Preview);
    await tester.longPress(tiles.at(1));
    await tester.pumpAndSettle();
    expect(find.text('1 selected'), findsOneWidget);
    await tester.longPress(tiles.at(5));
    await tester.pumpAndSettle();
    expect(find.text('5 selected'), findsOneWidget, reason: 'the second to the sixth');
  });

  testWidgets('dragging to the edge scrolls, and turning back or letting go stops it, though the photo held has left the screen', (tester) async {
    SharedPreferences.setMockInitialValues({'memories': false});
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 2.75;
    addTearDown(tester.view.reset);
    thumbnailOf = (api, node, size) => MemoryImage(_pixel);
    final now = DateTime.now().millisecondsSinceEpoch;
    final client = MockClient((r) async => http.Response(jsonEncode({'items': [if (r.url.queryParameters['type'] == 'images') for (var i = 0; i < 600; i++) {'id': 'p$i', 'name': 'p$i.jpg', 'kind': 'file', 'size': 10, 'mime': 'image/jpeg', 'rev': 1, 'mtime': now - i}]}), 200));
    final api = Api('https://k', token: 't', client: client);
    final app = App(api: api, me: Me('robin', 'root'), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: PhotosScreen(app: app)));
    await tester.pumpAndSettle();
    double at() => tester.stateList<ScrollableState>(find.byType(Scrollable)).map((s) => s.position.pixels).reduce((a, b) => a > b ? a : b);
    final height = tester.view.physicalSize.height / tester.view.devicePixelRatio;
    final held = find.byType(Preview).first, start = tester.getCenter(held);
    final finger = await tester.startGesture(start);
    await tester.pump(const Duration(milliseconds: 700));
    await finger.moveTo(Offset(start.dx, height - 20)); // at the bottom edge
    for (var i = 0; i < 120; i++) {
      await tester.pump(const Duration(milliseconds: 16));
    }
    final gone = at();
    expect(gone, greaterThan(height), reason: 'it scrolled, far enough for the photo held to be gone');
    await finger.moveTo(Offset(start.dx, height / 2)); // back to the middle
    await tester.pump(const Duration(milliseconds: 16));
    final turned = at();
    for (var i = 0; i < 30; i++) {
      await tester.pump(const Duration(milliseconds: 16));
    }
    expect(at(), turned, reason: 'moving the finger back stops it');
    await finger.moveTo(Offset(start.dx, height - 20)); // and it goes again
    for (var i = 0; i < 30; i++) {
      await tester.pump(const Duration(milliseconds: 16));
    }
    expect(at(), greaterThan(turned));
    await finger.up();
    await tester.pump(const Duration(milliseconds: 16));
    final left = at();
    for (var i = 0; i < 30; i++) {
      await tester.pump(const Duration(milliseconds: 16));
    }
    expect(at(), left, reason: 'letting go stops it');
  });

  testWidgets('changing the grid asks for nothing new: one size for every number of columns', (tester) async {
    SharedPreferences.setMockInitialValues({'memories': false});
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 2.75;
    addTearDown(tester.view.reset);
    final asked = <int>{};
    thumbnailOf = (api, node, size) {
      asked.add(size);
      return MemoryImage(_pixel);
    };
    final now = DateTime.now().millisecondsSinceEpoch;
    final client = MockClient((r) async => http.Response(jsonEncode({'items': [if (r.url.queryParameters['type'] == 'images') for (var i = 0; i < 12; i++) {'id': 'p$i', 'name': 'p$i.jpg', 'kind': 'file', 'size': 10, 'mime': 'image/jpeg', 'rev': 1, 'mtime': now - i, 'thumbhash': '1pYKZJhwd3eAiHh4h4eEjweIdw=='}]}), 200));
    final api = Api('https://k', token: 't', client: client);
    final app = App(api: api, me: Me('robin', 'root'), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: PhotosScreen(app: app)));
    await tester.pumpAndSettle();
    expect(asked, {768}, reason: 'three columns');
    final state = tester.state<State>(find.byType(PinchColumns));
    final pinch = state.widget as PinchColumns;
    for (final n in [2, 4, 3]) {
      pinch.onChange(n);
      await tester.pumpAndSettle();
      expect(asked, {768}, reason: '$n columns');
    }
    expect(find.descendant(of: find.byType(Preview).first, matching: find.byWidgetPredicate((w) => w is Image && w.image is MemoryImage && w.excludeFromSemantics)), findsOneWidget, reason: 'the colours of the picture are there at once');
  });

  group('the page', () {
    testWidgets('changing the columns leaves in view what was in the middle', (tester) async {
      SharedPreferences.setMockInitialValues({'memories': false});
      tester.view.physicalSize = const Size(1080, 2400);
      tester.view.devicePixelRatio = 2.75;
      addTearDown(tester.view.reset);
      thumbnailOf = (api, node, size) => MemoryImage(_pixel);
      final now = DateTime.now().millisecondsSinceEpoch;
      final client = MockClient((r) async => http.Response(jsonEncode({'items': [if (r.url.queryParameters['type'] == 'images') for (var i = 0; i < 300; i++) {'id': 'p$i', 'name': 'p$i.jpg', 'kind': 'file', 'size': 10, 'mime': 'image/jpeg', 'rev': 1, 'mtime': now - i}]}), 200));
      final api = Api('https://k', token: 't', client: client);
      final app = App(api: api, me: Me('robin', 'root'), connection: Connection(api, remote: api.base), signOut: () async {});
      await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: PhotosScreen(app: app)));
      await tester.pumpAndSettle();
      await tester.drag(find.byType(CustomScrollView), const Offset(0, -3000));
      await tester.pumpAndSettle();
      Set<String> inView() {
        final height = tester.view.physicalSize.height / tester.view.devicePixelRatio;
        return {for (final e in find.byType(Preview).evaluate()) if ((e.renderObject as RenderBox).localToGlobal(Offset.zero).dy.clamp(0, height) == (e.renderObject as RenderBox).localToGlobal(Offset.zero).dy) (e.widget as Preview).node.id};
      }

      final middle = () {
        final height = tester.view.physicalSize.height / tester.view.devicePixelRatio;
        Preview? best;
        var least = double.infinity;
        for (final e in find.byType(Preview).evaluate()) {
          final d = ((e.renderObject as RenderBox).localToGlobal(Offset.zero).dy - height / 2).abs();
          if (d < least) {
            least = d;
            best = e.widget as Preview;
          }
        }
        return best!.node.id;
      }();
      final pinch = tester.widget<PinchColumns>(find.byType(PinchColumns));
      pinch.onChange(4);
      await tester.pumpAndSettle();
      expect(inView(), anyOf(contains(middle), contains('p${int.parse(middle.substring(1)) + 1}'), contains('p${int.parse(middle.substring(1)) - 1}')), reason: 'was $middle');
    });

    testWidgets('the tabs go out of the way going down and come back going up', (tester) async {
      SharedPreferences.setMockInitialValues({'memories': false});
      tester.view.physicalSize = const Size(1080, 2400);
      tester.view.devicePixelRatio = 2.75;
      addTearDown(tester.view.reset);
      thumbnailOf = (api, node, size) => MemoryImage(_pixel);
      final now = DateTime.now().millisecondsSinceEpoch;
      final client = MockClient((r) async => http.Response(jsonEncode({'items': [if (r.url.queryParameters['type'] == 'images') for (var i = 0; i < 300; i++) {'id': 'p$i', 'name': 'p$i.jpg', 'kind': 'file', 'size': 10, 'mime': 'image/jpeg', 'rev': 1, 'mtime': now - i}]}), 200));
      final api = Api('https://k', token: 't', client: client);
      final app = App(api: api, me: Me('robin', 'root'), connection: Connection(api, remote: api.base), signOut: () async {});
      await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: PhotosScreen(app: app)));
      await tester.pumpAndSettle();
      expect(find.text('Videos').hitTestable(), findsOneWidget);
      await tester.drag(find.byType(CustomScrollView), const Offset(0, -800));
      await tester.pumpAndSettle();
      expect(find.text('Videos').hitTestable(), findsNothing);
      await tester.drag(find.byType(CustomScrollView), const Offset(0, 120));
      await tester.pumpAndSettle();
      expect(find.text('Videos').hitTestable(), findsOneWidget);
    });

    testWidgets('reloads asked for together run one after another, not side by side', (tester) async {
      SharedPreferences.setMockInitialValues({'memories': false});
      tester.view.physicalSize = const Size(1080, 2400);
      tester.view.devicePixelRatio = 2.75;
      addTearDown(tester.view.reset);
      thumbnailOf = (api, node, size) => MemoryImage(_pixel);
      final now = DateTime.now().millisecondsSinceEpoch;
      var lists = 0;
      final client = MockClient((r) async {
        if (r.url.path.endsWith('/files')) lists++;
        return http.Response(jsonEncode({'items': [if (r.url.queryParameters['type'] == 'images') for (var i = 0; i < 40; i++) {'id': 'p$i', 'name': 'p$i.jpg', 'kind': 'file', 'size': 1, 'mime': 'image/jpeg', 'rev': 1, 'mtime': now - i * 1000}]}), 200);
      });
      final api = Api('https://k', token: 't', client: client);
      final app = App(api: api, me: Me('robin', 'root'), connection: Connection(api, remote: api.base), signOut: () async {});
      await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: PhotosScreen(app: app)));
      await tester.pumpAndSettle();
      lists = 0;
      // Three asks while the first runs: it, then one more for all that came meanwhile.
      Transfers.instance.arrived.value++;
      Transfers.instance.arrived.value++;
      Transfers.instance.arrived.value++;
      await tester.pumpAndSettle();
      expect(lists, 4, reason: 'images and videos, twice: not three times side by side');
    });

    Future<void> open(WidgetTester tester, {int? older}) async {
      SharedPreferences.setMockInitialValues({'memories': false});
      tester.view.physicalSize = const Size(1080, 2400);
      tester.view.devicePixelRatio = 2.75;
      addTearDown(tester.view.reset);
      thumbnailOf = (api, node, size) => MemoryImage(_pixel);
      final now = DateTime.now().millisecondsSinceEpoch;
      final client = MockClient((r) async {
        final images = r.url.queryParameters['type'] == 'images';
        return http.Response(jsonEncode({'items': [
          if (images) ...[
            {'id': 'p0', 'name': 'p0.jpg', 'kind': 'file', 'size': 1, 'mime': 'image/jpeg', 'rev': 1, 'mtime': now},
            if (older != null) {'id': 'p1', 'name': 'p1.jpg', 'kind': 'file', 'size': 1, 'mime': 'image/jpeg', 'rev': 1, 'mtime': older},
          ],
        ]}), 200);
      });
      final api = Api('https://k', token: 't', client: client);
      final app = App(api: api, me: Me('robin', 'root'), connection: Connection(api, remote: api.base), signOut: () async {});
      await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: PhotosScreen(app: app)));
      await tester.pumpAndSettle();
    }

    testWidgets('a swiped tab is there in under a second, ready for the list to go down (K706)', (tester) async {
      await open(tester);
      final pages = tester.widget<PageView>(find.byType(PageView)).controller!;
      await tester.fling(find.byType(PageView), const Offset(-300, 0), 800);
      await tester.pump(); // the finger is off
      await tester.pump(const Duration(milliseconds: 350));
      expect(pages.page, closeTo(pages.page!.roundToDouble(), .01), reason: 'settled, not half way');
      expect(pages.page!.round(), 1);
    });

    testWidgets('Map is the fourth tab, as an icon at the far right', (tester) async {
      await open(tester);
      for (final tab in ['All', 'Photos', 'Videos']) {
        expect(find.text(tab), findsWidgets, reason: tab);
      }
      expect(find.byIcon(LucideIcons.map), findsOneWidget);
      final right = tester.getCenter(find.byIcon(LucideIcons.map)).dx;
      expect(right, greaterThan(tester.getCenter(find.text('Videos')).dx), reason: 'at the far right');
      expect(right, greaterThan(tester.view.physicalSize.width / tester.view.devicePixelRatio * .8));
    });

    testWidgets('Back from the map goes to the tab one came from, and the Videos tab is called Videos', (tester) async {
      await open(tester);
      final on = tester.element(find.byType(PhotosScreen)).kb.text;
      Text tab(String name) => tester.widget<Text>(find.text(name).last);
      await tester.tap(find.text('Videos').last);
      await tester.pumpAndSettle();
      expect(find.widgetWithText(Padding, 'Videos'), findsWidgets);
      expect(tester.widgetList<Text>(find.byType(Text)).where((t) => t.data == 'Photos' && (t.style?.fontSize ?? 0) > 20), isEmpty, reason: 'the heading says Videos');
      await tester.tap(find.byIcon(LucideIcons.map));
      await tester.pumpAndSettle();
      final popped = await tester.binding.handlePopRoute();
      await tester.pumpAndSettle();
      expect(popped, true, reason: 'Photos took the back itself');
      expect(tab('Videos').style?.color, on);
    });

    testWidgets('the month one is in has no heading, an earlier one does, and Today stays', (tester) async {
      final now = DateTime.now();
      final earlier = DateTime(now.year - 1, 3, 5, 12);
      await open(tester, older: earlier.millisecondsSinceEpoch);
      final words = MaterialLocalizations.of(tester.element(find.byType(PhotosScreen)));
      expect(find.text(words.formatMonthYear(DateTime(now.year, now.month))), findsNothing);
      expect(find.text('Today'), findsOneWidget);
      expect(find.text(words.formatMonthYear(DateTime(earlier.year, earlier.month))), findsOneWidget);
    });

    // Two fingers spreading, as a hand does: the first lands and drifts sideways before the second is
    // down, then both move apart a little at a time (the owner, 2026-12-08: a pinch went to the tabs).
    Future<void> pinch(WidgetTester tester, double from, double to) async {
      final centre = tester.getCenter(find.byType(PhotosScreen));
      final a = await tester.startGesture(centre - Offset(from, 0), pointer: 7);
      await a.moveBy(const Offset(-24, 0));
      await tester.pump();
      final b = await tester.startGesture(centre + Offset(from, 0), pointer: 8);
      final step = (to - from) / 6;
      for (var i = 0; i < 6; i++) {
        await a.moveBy(Offset(-step, 0));
        await b.moveBy(Offset(step, 0));
        await tester.pump(const Duration(milliseconds: 16));
      }
      await a.up();
      await b.up();
      await tester.pumpAndSettle();
    }

    testWidgets('a pinch on All changes the columns both ways and stays on All, and is remembered', (tester) async {
      await open(tester);
      Text tab(String name) => tester.widget<Text>(find.text(name).last);
      final on = tester.element(find.byType(PhotosScreen)).kb.text;
      int columns() => tester.widget<PinchColumns>(find.byType(PinchColumns)).columns;
      expect(columns(), 3);
      await pinch(tester, 30, 140); // apart: larger
      expect(tab('All').style?.color, on, reason: 'the pinch is not a swipe');
      expect(columns(), 2);
      await pinch(tester, 70, 40); // together: smaller, one step
      expect(tab('All').style?.color, on);
      expect(columns(), 3);
      await pinch(tester, 70, 40);
      expect(columns(), 4);
      expect((await SharedPreferences.getInstance()).getInt('photo-columns'), 4, reason: 'opens next time as it was left');
      await pinch(tester, 40, 70); // apart again, one step
      expect(tab('All').style?.color, on);
      expect(columns(), 3);
      await pinch(tester, 140, 20); // a long pinch goes through more than one
      expect(columns(), greaterThan(4));
    });

    testWidgets('a swipe goes through the tabs, not past the last', (tester) async {
      await open(tester);
      Text tab(String name) => tester.widget<Text>(find.text(name).last);
      final on = tester.element(find.byType(PhotosScreen)).kb.text;
      expect(tab('All').style?.color, on);
      await tester.fling(find.byType(PhotosScreen), const Offset(-300, 0), 1000);
      await tester.pumpAndSettle();
      expect(tab('Photos').style?.color, on);
      await tester.fling(find.byType(PhotosScreen), const Offset(300, 0), 1000);
      await tester.pumpAndSettle();
      expect(tab('All').style?.color, on);
      await tester.fling(find.byType(PhotosScreen), const Offset(300, 0), 1000);
      await tester.pumpAndSettle();
      expect(tab('All').style?.color, on, reason: 'nothing before the first');
    });

    testWidgets('dragging sideways, the next tab is there beside this one, following the finger', (tester) async {
      await open(tester);
      // A tab's photos, one for each tab built: the pinch is above them all since the owner's test of 2026-12-08.
      final tabPages = find.byWidgetPredicate((w) => w is KeyedSubtree && w.key is ValueKey<String> && (w.key! as ValueKey<String>).value.startsWith('photos-'));
      expect(tabPages, findsOneWidget);
      final finger = await tester.startGesture(tester.getCenter(find.byType(PhotosScreen)));
      await finger.moveBy(const Offset(-40, 0));
      await finger.moveBy(const Offset(-120, 0));
      await tester.pump();
      expect(tabPages, findsNWidgets(2), reason: 'both on screen while dragging');
      final next = tester.getTopLeft(tabPages.last).dx;
      final width = tester.view.physicalSize.width / tester.view.devicePixelRatio;
      expect(next, lessThan(width), reason: 'the next one has come in by as much as the finger moved');
      expect(next, greaterThan(width - 200));
      await finger.moveBy(const Offset(100, 0)); // back: it goes back with the finger
      await tester.pump();
      expect(tester.getTopLeft(tabPages.last).dx, greaterThan(next));
      await finger.up();
      await tester.pumpAndSettle();
      expect(tabPages, findsOneWidget, reason: 'let go short of the middle: it stays');
    });

    testWidgets('from a story to its day: the photo is on screen and marked', (tester) async {
      SharedPreferences.setMockInitialValues({});
      tester.view.physicalSize = const Size(1080, 2400);
      tester.view.devicePixelRatio = 2.75;
      addTearDown(tester.view.reset);
      thumbnailOf = (api, node, size) => MemoryImage(_pixel);
      final now = DateTime.now();
      final at = now.millisecondsSinceEpoch;
      final old = DateTime(now.year - 1, now.month, now.day, 12).millisecondsSinceEpoch;
      Map<String, Object?> photo(String id, int mtime) => {'id': id, 'name': '$id.jpg', 'kind': 'file', 'size': 1, 'mime': 'image/jpeg', 'rev': 1, 'mtime': mtime};
      final client = MockClient((r) async {
        if (r.url.path.endsWith('/on-this-day')) {
          return http.Response(jsonEncode({'items': [{'node': photo('old1', old), 'taken_at': old}]}), 200);
        }
        final images = r.url.queryParameters['type'] == 'images';
        return http.Response(jsonEncode({'items': [
          if (images) ...[
            for (var i = 0; i < 300; i++) photo('p$i', at - i),
            photo('old1', old),
            for (var i = 0; i < 90; i++) photo('q$i', old - 86400000 * 40 - i),
          ],
        ]}), 200);
      });
      final api = Api('https://k', token: 't', client: client);
      final app = App(api: api, me: Me('robin', 'root'), connection: Connection(api, remote: api.base), signOut: () async {});
      await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: PhotosScreen(app: app)));
      await tester.pumpAndSettle();
      await tester.tap(find.text('1 year ago'));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 600));
      await tester.tap(find.byTooltip('Show in Photos'));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 600));
      final marked = find.byWidgetPredicate((w) => w is DecoratedBox && w.decoration is BoxDecoration && (w.decoration as BoxDecoration).border != null && (w.decoration as BoxDecoration).border!.top.width == 3);
      expect(marked, findsOneWidget);
      final y = tester.getCenter(marked).dy;
      final height = tester.view.physicalSize.height / tester.view.devicePixelRatio;
      expect(y, inExclusiveRange(0, height - navSpace), reason: 'it is where one is looking, not above or below');
      await tester.pump(const Duration(seconds: 3));
      expect(marked, findsNothing, reason: 'only for a moment');
    });
  });

  testWidgets('a tab chosen slides in fast and a finger going down meanwhile does not send it back', (tester) async {
    SharedPreferences.setMockInitialValues({'memories': false});
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 2.75;
    addTearDown(tester.view.reset);
    thumbnailOf = (api, node, size) => MemoryImage(_pixel);
    final now = DateTime.now().millisecondsSinceEpoch;
    final client = MockClient((r) async => http.Response(jsonEncode({'items': [for (var i = 0; i < 40; i++) {'id': 'p$i', 'name': 'p$i.jpg', 'kind': 'file', 'size': 10, 'mime': 'image/jpeg', 'rev': 1, 'mtime': now - i}]}), 200));
    final api = Api('https://k', token: 't', client: client);
    final app = App(api: api, me: Me('robin', 'root'), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: PhotosScreen(app: app)));
    await tester.pumpAndSettle();
    final pages = tester.widget<PageView>(find.byType(PageView)).controller!;
    expect(pages.page, 0);
    await tester.tap(find.text('Photos').last); // the tab; the first is the page's title
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 30)); // a third of the way
    final finger = await tester.startGesture(tester.getCenter(find.byType(PageView)));
    await finger.moveBy(const Offset(0, -200));
    await tester.pump(const Duration(milliseconds: 16));
    await finger.up();
    await tester.pumpAndSettle();
    expect(pages.page, 1, reason: 'it went on to Photos');

    // Going down fast, a swipe a little aslant stays a swipe down.
    await tester.fling(find.byType(PageView), const Offset(0, -600), 3000);
    await tester.pump(const Duration(milliseconds: 50));
    await tester.drag(find.byType(PageView), const Offset(-160, -120));
    await tester.pumpAndSettle();
    expect(pages.page, 1, reason: 'no sideways turn while the list was going');
  });

  testWidgets('the page chooses its folders left out, and one photo chosen says where it lies (K1707, K1708)', (tester) async {
    SharedPreferences.setMockInitialValues({'memories': false});
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 2.75;
    addTearDown(tester.view.reset);
    thumbnailOf = (api, node, size) => MemoryImage(_pixel);
    final now = DateTime.now().millisecondsSinceEpoch;
    final client = MockClient((r) async {
      if (r.url.path.endsWith('/me/included/media')) return http.Response(jsonEncode({'items': []}), 200);
      if (r.url.path.endsWith('/me/excluded/media')) return http.Response(jsonEncode({'items': [{'id': 'wa', 'parent_id': 'root', 'name': 'WhatsApp', 'kind': 'dir', 'size': 0, 'rev': 1, 'mtime': 0}]}), 200);
      return http.Response(jsonEncode({'items': [if (r.url.queryParameters['type'] == 'images') for (var i = 0; i < 4; i++) {'id': 'p$i', 'parent_id': 'cam', 'name': 'p$i.jpg', 'kind': 'file', 'size': 10, 'mime': 'image/jpeg', 'rev': 1, 'mtime': now - i}]}), 200);
    });
    final api = Api('https://k', token: 't', client: client);
    final app = App(api: api, me: Me('robin', 'root'), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: PhotosScreen(app: app)));
    await tester.pumpAndSettle();
    await tester.longPress(find.byType(Preview).first);
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('More actions'));
    await tester.pumpAndSettle();
    expect(find.text('Show in folder'), findsOneWidget, reason: 'one chosen: where it lies');
    Navigator.of(tester.element(find.text('Show in folder'))).pop();
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('Clear selection'));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('photos-excluded')));
    await tester.pumpAndSettle();
    expect(find.text('Choose folders'), findsOneWidget);
    expect(find.text('WhatsApp'), findsOneWidget);
  });

  // The languages the app's own font has the letters of: others are drawn in the phone's font, which is not here.
  for (final language in ['tr', 'de', 'es', 'fr', 'pt']) {
    testWidgets('the tabs, Albums with them, fit a phone in $language, the Map icon too (K301)', (tester) async {
      SharedPreferences.setMockInitialValues({'memories': false});
      // The app's own font, read outside the test's clock (inside it the reading never ends).
      await tester.runAsync(() async {
        final loader = FontLoader('Instrument Sans');
        for (final weight in ['Regular', 'Medium', 'SemiBold', 'Bold']) {
          loader.addFont(File('assets/fonts/InstrumentSans-$weight.ttf').readAsBytes().then(ByteData.sublistView));
        }
        await loader.load();
      });
      final words = Map<String, dynamic>.from(jsonDecode(File('assets/i18n/$language.json').readAsStringSync()));
      I18n.use(words);
      addTearDown(() => I18n.use({}));
      tester.view.physicalSize = const Size(1080, 2400);
      tester.view.devicePixelRatio = 3; // 360 wide
      addTearDown(tester.view.reset);
      thumbnailOf = (api, node, size) => MemoryImage(_pixel);
      final api = Api('https://k', token: 't', client: MockClient((r) async => http.Response(jsonEncode({'items': []}), 200)));
      final app = App(api: api, me: Me('robin', 'root'), connection: Connection(api, remote: api.base), signOut: () async {});
      await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: PhotosScreen(app: app)));
      await tester.pumpAndSettle();
      final albums = tester.getRect(find.text(words['Albums'] ?? 'Albums').first), map = tester.getRect(find.bySemanticsLabel(words['Map'] ?? 'Map').first);
      expect(albums.right, lessThanOrEqualTo(map.left), reason: 'the last word whole, before the Map');
      expect(map.right, lessThanOrEqualTo(360));
    });
  }
}
