import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/connection.dart';
import 'package:keptbox/offline.dart';
import 'package:keptbox/photo_list.dart';
import 'package:keptbox/screens/photos.dart';
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/transfers.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart';
import 'package:shared_preferences/shared_preferences.dart';

// The Photos page with the whole list on the phone (ADR 0069), as the owner asked on 2026-12-22: all of it there,
// nothing loaded while one scrolls.

final _pixel = Uint8List.fromList(base64.decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=='));

void main() {
  late Directory dir;
  late List<String> asked;
  Completer<void>? hold;
  var away = false, tag = 'a', count = 900, old = false;
  final start = DateTime(2026, 12, 20, 12).millisecondsSinceEpoch;

  Map<String, dynamic> photo(int i) => {'id': 's$i', 'parent_id': 'cam', 'name': 's$i.jpg', 'kind': 'file', 'size': 10, 'mime': 'image/jpeg', 'rev': 1, 'mtime': start - i * 60000};
  App app() {
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      final q = r.url.queryParameters, images = q['type'] == 'images';
      await hold?.future;
      if (away) throw http.ClientException('down');
      if (r.url.path.endsWith('/me/timeline')) {
        if (old) return http.Response('{"error":{"code":"not_found","message":"no"}}', 404);
        asked.add(q['month'] == null ? 'index of ${q['type']}' : 'month');
        final month = {'month': '2026-12', 'count': count, 'tag': tag};
        return http.Response(jsonEncode({'months': [if (images) {...month, if (q['month'] != null) 'items': [for (var i = 0; i < count; i++) photo(i)]}]}), 200);
      }
      if (r.url.path.endsWith('/files') && q['offset'] != null || q['type'] != null) {
        final from = int.parse(q['offset'] ?? '0'), most = int.parse(q['limit'] ?? '160');
        if (images) asked.add('page $from');
        final items = [if (images) for (var i = from; i < count && i < from + most; i++) photo(i)];
        return http.Response(jsonEncode({'items': items, 'more': images && from + most < count}), 200);
      }
      return http.Response(jsonEncode({'items': []}), 200);
    }));
    return App(api: api, me: Me('robin', 'root'), connection: Connection(api, remote: api.base), signOut: () async {});
  }

  setUp(() async {
    SharedPreferences.setMockInitialValues({'memories': false});
    dir = await Directory.systemTemp.createTemp('kb');
    await Offline.instance.load(dir);
    asked = [];
    hold = null;
    (away, tag, count, old) = (false, 'a', 900, false);
    thumbnailOf = (_, _, _) => MemoryImage(_pixel);
  });
  tearDown(() => dir.delete(recursive: true));

  // The page reads files, which only goes on in real time.
  Future<void> settle(WidgetTester tester) async {
    for (var i = 0; i < 25; i++) {
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 20)));
      await tester.pump(const Duration(milliseconds: 100));
    }
  }

  Future<void> open(WidgetTester tester, App app) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 2.75;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: PhotosScreen(app: app)));
    await settle(tester);
  }

  // Down to the very end in one go, as with the handle; what is there without another request.
  Future<void> toTheEnd(WidgetTester tester) async {
    final p = tester.stateList<ScrollableState>(find.byType(Scrollable)).map((s) => s.position).firstWhere((p) => p.axis == Axis.vertical);
    p.jumpTo(p.maxScrollExtent);
    await tester.pump();
    p.jumpTo(p.maxScrollExtent);
    await tester.pump();
  }

  Finder tile(String id) => find.byWidgetPredicate((w) => w is Preview && w.node.id == id);

  Future<void> keep(WidgetTester tester) => tester.runAsync(() async {
        final list = PhotoList(app().api, 'images');
        await list.refresh();
        await PhotoList(app().api, 'videos').refresh();
        await Offline.instance.monthsKept('timeline-images');
        asked.clear();
      });

  testWidgets('what was kept is on the page before the server answers, down to the last photo', (tester) async {
    await keep(tester);
    hold = Completer();
    await open(tester, app());
    expect(tile('s0'), findsOneWidget);
    await toTheEnd(tester);
    expect(tile('s899'), findsOneWidget);
    hold!.complete();
    hold = null;
    await settle(tester);
    expect(asked, unorderedEquals(['index of images', 'index of videos']), reason: 'nothing changed: a small question each, no list read');
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets('with no connection all of it is there', (tester) async {
    await keep(tester);
    away = true;
    await open(tester, app());
    await toTheEnd(tester);
    expect(tile('s899'), findsOneWidget);
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets('with no connection and nothing seen yet it does not say that there are no photos', (tester) async {
    away = true;
    final a = app();
    await open(tester, a);
    expect(find.text('No photos yet'), findsNothing, reason: 'the server may have thousands');
    expect(find.text('Not on this phone yet'), findsOneWidget);
    away = false;
    Transfers.instance.arrived.value++;
    await settle(tester);
    expect(tile('s0'), findsOneWidget, reason: 'by itself');
    count = 0;
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets('the first time the first page comes first, then all of it, once', (tester) async {
    await open(tester, app());
    expect(asked.first, 'page 0');
    expect(asked.where((a) => a == 'month').length, 1);
    await toTheEnd(tester);
    expect(tile('s899'), findsOneWidget);
    expect(asked.where((a) => a.startsWith('page') && a != 'page 0'), isEmpty);
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets('a server from before gives it in parts, as ever', (tester) async {
    old = true;
    await open(tester, app());
    expect(tile('s0'), findsOneWidget);
    for (var i = 0; i < 6; i++) {
      await toTheEnd(tester);
      await settle(tester);
    }
    expect(tile('s899'), findsOneWidget);
    expect(asked.where((a) => a != 'page 0'), isNotEmpty);
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets('a photo that came or went since is so on the page', (tester) async {
    await keep(tester);
    (tag, count) = ('b', 899);
    await open(tester, app());
    await toTheEnd(tester);
    expect(tile('s899'), findsNothing);
    expect(tile('s898'), findsOneWidget);
    await tester.pumpWidget(const SizedBox());
  });
}
