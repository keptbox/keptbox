import 'dart:async';
import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/connection.dart';
import 'package:keptbox/screens/photos.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart';
import 'package:shared_preferences/shared_preferences.dart';

final _pixel = base64.decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==');
Map<String, dynamic> _item(String id, int when, {String mime = 'image/jpeg'}) => {'id': id, 'name': '$id.${mime == 'image/jpeg' ? 'jpg' : 'mp4'}', 'kind': 'file', 'size': 10, 'mime': mime, 'rev': 1, 'mtime': when};

void main() {
  test('a list comes in parts, the first small, told when it has doubled, each item once', () async {
    final asked = <(int, int)>[], told = <int>[];
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      final offset = int.parse(r.url.queryParameters['offset']!), limit = int.parse(r.url.queryParameters['limit']!);
      asked.add((offset, limit));
      // One arrived meanwhile: everything moved down by one after the first part.
      final from = offset == 0 ? 0 : offset - 1, to = (from + limit).clamp(0, 5000);
      return http.Response(jsonEncode({'items': [for (var i = from; i < to; i++) _item('p$i', 9000000 - i)], 'more': to < 5000}), 200);
    }));
    final all = await api.browseTaken('images', onPage: (some) => told.add(some.length));
    expect(all, hasLength(5000));
    expect({for (final n in all) n.id}, hasLength(5000));
    expect(asked.first, (0, 300));
    expect(asked[1].$2, 1000);
    expect(told, [300, 1299, 3297], reason: 'not at every part');
  });

  test('what is older than the last of a kind still coming waits', () {
    Node n(String id, int when) => Node.fromJson(_item(id, when));
    final photos = [n('a', 100), n('b', 50)], videos = [n('v', 70), n('w', 10)];
    List<String> ids(bool p, bool v) => [for (final x in newestFirst([(items: photos, more: p), (items: videos, more: v)])) x.id];
    expect(ids(true, true), ['a', 'v', 'b']);
    expect(ids(false, true), ['a', 'v', 'b', 'w']);
    expect(ids(false, false), ['a', 'v', 'b', 'w']);
    expect(newestFirst([(items: photos, more: true), (items: <Node>[], more: true)]), isEmpty);
  });

  testWidgets('Photos shows the first ones while the rest comes, and says that it does', (tester) async {
    SharedPreferences.setMockInitialValues({'memories': false});
    thumbnailOf = (api, node, size) => MemoryImage(_pixel);
    final rest = Completer<void>(), now = DateTime.now().millisecondsSinceEpoch;
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      if (!r.url.path.endsWith('/files')) return http.Response('{"items":[]}', 200);
      if (r.url.queryParameters['type'] == 'videos') return http.Response('{"items":[],"more":false}', 200);
      final offset = int.parse(r.url.queryParameters['offset']!);
      if (offset > 0) await rest.future;
      return http.Response(jsonEncode({'items': [for (var i = offset; i < offset + 300; i++) _item('p$i', now - i * 1000)], 'more': offset == 0}), 200);
    }));
    final app = App(api: api, me: Me('robin', 'root'), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: PhotosScreen(app: app)));
    for (var i = 0; i < 5; i++) {
      await tester.pump(const Duration(milliseconds: 50));
    }
    expect(find.byType(Preview), findsWidgets);
    final list = tester.state<ScrollableState>(find.descendant(of: find.byType(CustomScrollView), matching: find.byType(Scrollable)).first).position;
    final before = list.maxScrollExtent;
    list.jumpTo(before);
    await tester.pump();
    expect(find.byKey(const ValueKey('more-coming')), findsOneWidget);
    rest.complete();
    for (var i = 0; i < 5; i++) {
      await tester.pump(const Duration(milliseconds: 100));
    }
    expect(list.maxScrollExtent, greaterThan(before * 1.5));
    expect(list.pixels, before, reason: 'one stays where one is');
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('more-coming')), findsNothing);
  });
}
