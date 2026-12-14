import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/camera_backup.dart';
import 'package:keptbox/names.dart';
import 'package:keptbox/phone_albums.dart';
import 'package:shared_preferences/shared_preferences.dart';

// The phone's albums chosen for backup become albums on the server (K1713): made once, filled as their
// photos arrive, never made again once deleted there, and only when the switch is on.

MediaItem _m(String id, String name) => MediaItem(id, name, () async => File('/nowhere'));

class _Server {
  final seen = <String>[];
  var folders = <String, List<String>>{}; // folder id → names in it
  var albums = <String, List<String>>{}; // album id → node ids
  var made = 0;

  late final api = Api('https://k', token: 't', client: MockClient((r) async {
    final p = r.url.path;
    seen.add('${r.method} $p');
    final kids = RegExp(r'^/api/v1/nodes/([^/]+)/children$').firstMatch(p);
    if (kids != null && r.method == 'GET') {
      final names = folders[kids.group(1)];
      if (names == null) return http.Response(jsonEncode({'error': {'code': 'not_found', 'message': 'gone'}}), 404);
      return http.Response.bytes(utf8.encode(jsonEncode({'items': [for (final n in names) {'id': 'node-$n', 'name': n, 'kind': 'file', 'size': 1, 'rev': 1, 'mtime': 1}]})), 200, headers: {'content-type': 'application/json; charset=utf-8'});
    }
    if (p == '/api/v1/albums' && r.method == 'POST') {
      final id = 'al${++made}';
      albums[id] = [];
      return http.Response(jsonEncode({'id': id, 'name': jsonDecode(r.body)['name'], 'owner': {'id': 'u', 'username': 'robin', 'display_name': ''}, 'mine': true, 'can_add': true, 'count': 0, 'members': 0}), 201);
    }
    final add = RegExp(r'^/api/v1/albums/([^/]+)/items$').firstMatch(p);
    if (add != null && r.method == 'POST') {
      final items = albums[add.group(1)];
      if (items == null) return http.Response(jsonEncode({'error': {'code': 'not_found', 'message': 'gone'}}), 404);
      final ids = (jsonDecode(r.body)['items'] as List).cast<String>();
      items.addAll(ids);
      return http.Response(jsonEncode({'added': ids.length, 'skipped': 0}), 200);
    }
    return http.Response(jsonEncode({'error': {'code': 'not_found', 'message': '?'}}), 404);
  }));
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  late _Server server;
  setUp(() {
    SharedPreferences.setMockInitialValues({});
    server = _Server();
  });

  final holiday = Album('ph1', 'Holiday', () async => []);
  final whatsapp = Album('ph2', 'WhatsApp Images', () async => []);

  test('an album is made with what is already there, the rest joins as it arrives, nothing asked twice', () async {
    server.folders['cam'] = ['a.jpg', 'other.jpg'];
    final media = [_m('1', 'a.jpg'), _m('2', 'b.jpg')];
    expect(await syncPhoneAlbums(server.api, 'root', [(holiday, media, 'Camera')], {'Camera': 'cam'}), 1);
    expect(server.albums, {'al1': ['node-a.jpg']});
    server.folders['cam']!.add('b.jpg');
    expect(await syncPhoneAlbums(server.api, 'root', [(holiday, media, 'Camera')], {'Camera': 'cam'}), 1);
    expect(server.made, 1, reason: 'made once');
    expect(server.albums['al1'], ['node-a.jpg', 'node-b.jpg']);
    server.seen.clear();
    expect(await syncPhoneAlbums(server.api, 'root', [(holiday, media, 'Camera')], {'Camera': 'cam'}), 0);
    expect(server.seen, isEmpty, reason: 'all in: the server is not asked anything');
  });

  test('a name the server changed (K1703) is found as the server has it', () async {
    final there = serverName('IMG:1?2.jpg');
    expect(there, isNot('IMG:1?2.jpg'));
    server.folders['cam'] = [there];
    await syncPhoneAlbums(server.api, 'root', [(holiday, [_m('1', 'IMG:1?2.jpg')], 'Camera')], {'Camera': 'cam'});
    expect(server.albums['al1'], ['node-$there']);
  });

  test('nothing on the server yet, or a folder not made: no empty album', () async {
    server.folders['cam'] = [];
    await syncPhoneAlbums(server.api, 'root', [(holiday, [_m('1', 'a.jpg')], 'Camera'), (whatsapp, [_m('2', 'w.jpg')], 'Phone/WhatsApp')], {'Camera': 'cam'});
    expect(server.made, 0);
  });

  test('one deleted on the server stays deleted', () async {
    server.folders['cam'] = ['a.jpg'];
    await syncPhoneAlbums(server.api, 'root', [(holiday, [_m('1', 'a.jpg')], 'Camera')], {'Camera': 'cam'});
    server.albums.clear(); // its owner deleted it
    server.folders['cam']!.add('b.jpg');
    final media = [_m('1', 'a.jpg'), _m('2', 'b.jpg')];
    await syncPhoneAlbums(server.api, 'root', [(holiday, media, 'Camera')], {'Camera': 'cam'});
    server.folders['cam']!.add('c.jpg');
    await syncPhoneAlbums(server.api, 'root', [(holiday, [...media, _m('3', 'c.jpg')], 'Camera')], {'Camera': 'cam'});
    expect(server.made, 1);
    expect(server.albums, isEmpty);
  });

  test('turned off on the Backup page: nothing is made', () async {
    SharedPreferences.setMockInitialValues({albumsAsAlbumsKey: false});
    server.folders['cam'] = ['a.jpg'];
    expect(await syncPhoneAlbums(server.api, 'root', [(holiday, [_m('1', 'a.jpg')], 'Camera')], {'Camera': 'cam'}), 0);
    expect(server.seen, isEmpty);
  });

  test('another server, or another account, is not told of albums it never had', () async {
    server.folders['cam'] = ['a.jpg'];
    await syncPhoneAlbums(server.api, 'root', [(holiday, [_m('1', 'a.jpg')], 'Camera')], {'Camera': 'cam'});
    final other = _Server()..folders['cam'] = ['a.jpg'];
    await syncPhoneAlbums(other.api, 'root2', [(holiday, [_m('1', 'a.jpg')], 'Camera')], {'Camera': 'cam'});
    expect(other.made, 1, reason: 'made there too, not taken for the first server\'s');
  });

  test('more than the server takes at once goes in parts', () async {
    server.folders['cam'] = [for (var i = 0; i < 2500; i++) 'p$i.jpg'];
    final media = [for (var i = 0; i < 2500; i++) _m('$i', 'p$i.jpg')];
    expect(await syncPhoneAlbums(server.api, 'root', [(holiday, media, 'Camera')], {'Camera': 'cam'}), 2500);
    expect(server.seen.where((s) => s == 'POST /api/v1/albums/al1/items').length, 3);
  });
}
