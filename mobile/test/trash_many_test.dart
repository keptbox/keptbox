import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';

// K1770: many to the trash in a few requests; a server from before it, one at a time as then.

Node file(String id) => Node.fromJson({'id': id, 'parent_id': 'root', 'name': '$id.jpg', 'kind': 'file', 'size': 1, 'mime': 'image/jpeg', 'rev': 7, 'mtime': 1});

void main() {
  test('2500 go in three requests, each with its revision; what did not go comes back with why', () async {
    final asked = <List>[];
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      expect('${r.method} ${r.url.path}', 'POST /api/v1/nodes/trash');
      final items = jsonDecode(r.body)['items'] as List;
      asked.add(items);
      final refuse = items.where((i) => i['id'] == 'f5').toList();
      return http.Response(
          jsonEncode({
            'trashed': [for (final i in items) if (i['id'] != 'f5') i['id']],
            'refused': [for (final i in refuse) {'id': i['id'], 'code': 'stale', 'message': 'changed by someone else, reload and try again'}],
          }),
          200);
    }));
    final heard = <int>[];
    final r = await api.trashMany([for (var i = 0; i < 2500; i++) file('f$i')], progress: heard.add);
    expect(asked.map((a) => a.length), [1000, 1000, 500]);
    expect(asked.first.first, {'id': 'f0', 'rev': 7});
    expect(r.trashed, hasLength(2499));
    expect(r.trashed.contains('f5'), isFalse);
    expect(r.refused.single.id, 'f5');
    expect(r.refused.single.code, 'stale');
    expect(heard, [1000, 2000, 2500]);
  });

  test('a server without it: one at a time, and one refused stops nothing else', () async {
    final deleted = <String>[];
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      if (r.method == 'POST') return http.Response(jsonEncode({'error': {'code': 'not_found', 'message': 'no such API endpoint'}}), 404);
      final id = r.url.pathSegments.last;
      expect(r.headers['If-Match'], '"7"');
      if (id == 'f1') return http.Response(jsonEncode({'error': {'code': 'not_allowed', 'message': 'you may not delete in this folder'}}), 403);
      deleted.add(id);
      return http.Response('', 204);
    }));
    final r = await api.trashMany([for (var i = 0; i < 20; i++) file('f$i')]);
    expect(deleted, hasLength(19));
    expect(r.trashed, hasLength(19));
    expect(r.refused.single.id, 'f1');
    expect(r.refused.single.code, 'not_allowed');
  });

  test('a node that is not there is not taken for a server without it', () async {
    final api = Api('https://k', token: 't', client: MockClient((r) async => http.Response(jsonEncode({'error': {'code': 'forbidden', 'message': 'no'}}), 404)));
    await expectLater(api.trashMany([file('a')]), throwsA(isA<ApiError>()));
  });

  test('back, moved, marked and out of an album: one request each thousand, the nodes as they are now (K1774)', () async {
    final asked = <String>[];
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      asked.add('${r.method} ${r.url.path}');
      final body = jsonDecode(r.body) as Map;
      switch (r.url.path) {
        case '/api/v1/trash/restore':
          return http.Response(jsonEncode({'restored': [for (final id in body['ids']) {'id': id, 'name': '$id.jpg', 'kind': 'file', 'size': 1, 'rev': 9, 'mtime': 1}], 'refused': []}), 200);
        case '/api/v1/nodes/move':
          expect(body['parent_id'], 'dest');
          final items = body['items'] as List;
          return http.Response(
              jsonEncode({
                'moved': [for (final it in items.skip(1)) {'id': it['id'], 'name': 'x', 'kind': 'file', 'size': 1, 'rev': it['rev'] + 1, 'mtime': 1, 'parent_id': 'dest'}],
                'refused': [{'id': items.first['id'], 'code': 'conflict', 'message': 'an item with this name already exists'}],
              }),
              200);
        case '/api/v1/me/favorites':
          expect(body['on'], isTrue);
          return http.Response(jsonEncode({'done': body['ids'], 'refused': []}), 200);
        case '/api/v1/albums/a1/items/remove':
          return http.Response(jsonEncode({'removed': (body['ids'] as List).length}), 200);
      }
      return http.Response('{}', 404);
    }));
    final nodes = [for (var i = 0; i < 1500; i++) file('f$i')];
    final back = await api.restoreMany(nodes);
    expect(back.done, hasLength(1500));
    expect(back.nodes.first.rev, 9);
    final moved = (await api.startWork(nodes.take(3).toList(), 'dest')).many;
    expect(moved.done, {'f1', 'f2'});
    expect(moved.nodes.map((n) => n.rev), [8, 8], reason: 'their revisions since, for Undo');
    expect(moved.refused.single.code, 'conflict');
    expect((await api.favoriteMany(nodes, true)).done, hasLength(1500));
    await api.removeManyFromAlbum('a1', nodes.take(5).toList());
    expect(asked, [
      'POST /api/v1/trash/restore', 'POST /api/v1/trash/restore', // a thousand, then the rest
      'POST /api/v1/nodes/move',
      'POST /api/v1/me/favorites', 'POST /api/v1/me/favorites',
      'POST /api/v1/albums/a1/items/remove',
    ]);
  });

  test('a server without them: one at a time, as before', () async {
    final asked = <String>[];
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      if (r.method == 'POST' && !r.url.path.endsWith('/restore') || r.url.path == '/api/v1/trash/restore') {
        if (r.url.path == '/api/v1/trash/restore' || r.url.path == '/api/v1/nodes/move' || r.url.path == '/api/v1/me/favorites' || r.url.path.endsWith('/items/remove')) {
          return http.Response(jsonEncode({'error': {'code': 'not_found', 'message': 'no such API endpoint'}}), 404);
        }
      }
      asked.add('${r.method} ${r.url.path}');
      return http.Response('{}', 200);
    }));
    final nodes = [file('a'), file('b')];
    expect((await api.restoreMany(nodes)).done, {'a', 'b'});
    expect((await api.startWork(nodes, 'dest')).many.done, {'a', 'b'});
    expect((await api.favoriteMany(nodes, true)).done, {'a', 'b'});
    await api.removeManyFromAlbum('a1', nodes);
    expect(asked, containsAll(['POST /api/v1/trash/a/restore', 'PATCH /api/v1/nodes/b', 'PUT /api/v1/nodes/a/favorite', 'DELETE /api/v1/albums/a1/items/b']));
  });
}
