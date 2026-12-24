import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/camera_backup.dart';
import 'package:keptbox/long_lists.dart';
import 'package:keptbox/names.dart';
import 'package:keptbox/phone_copies.dart';
import 'package:keptbox/phone_albums.dart';
import 'package:shared_preferences/shared_preferences.dart';

// The phone's albums chosen for backup become albums on the server (K1713): made once, filled as their
// photos arrive, never made again once deleted there, and only when the switch is on.

MediaItem _m(String id, String name) => MediaItem(id, name, () async => File('/nowhere'));

class _Server {
  String? refused; // this one never gets into an album
  final trash = <String>{}; // in the trash, or not a photo: the server leaves them out of any album
  final seen = <String>[];
  var folders = <String, List<String>>{}; // folder id → names in it
  var albums = <String, List<String>>{}; // album id → node ids
  var made = 0;
  final names = <String, String>{}; // album id → name
  var members = 0;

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
      names[id] = jsonDecode(r.body)['name'];
      return http.Response(jsonEncode({'id': id, 'name': jsonDecode(r.body)['name'], 'owner': {'id': 'u', 'username': 'robin', 'display_name': ''}, 'mine': true, 'can_add': true, 'count': 0, 'members': 0}), 201);
    }
    if (p == '/api/v1/albums') {
      return http.Response(jsonEncode({'items': [
        for (final e in albums.entries)
          {'id': e.key, 'name': names[e.key], 'owner': {'id': 'u', 'username': 'robin', 'display_name': ''}, 'mine': !e.key.startsWith('of-'), 'can_add': true, 'count': e.value.length, 'members': members},
      ]}), 200);
    }
    final one = RegExp(r'^/api/v1/albums/([^/]+)$').firstMatch(p);
    if (one != null && r.method == 'DELETE') {
      albums.remove(one.group(1));
      return http.Response('', 204);
    }
    final add = RegExp(r'^/api/v1/albums/([^/]+)/items$').firstMatch(p);
    if (add != null && r.method == 'POST') {
      final items = albums[add.group(1)];
      if (items == null) return http.Response(jsonEncode({'error': {'code': 'not_found', 'message': 'gone'}}), 404);
      final ids = (jsonDecode(r.body)['items'] as List).cast<String>();
      items.addAll(ids.where((id) => id != refused && !trash.contains(id) && !items.contains(id)));
      final took = ids.where((id) => id != refused && !trash.contains(id)).length;
      return http.Response(jsonEncode({'added': took, 'skipped': ids.length - took}), 200);
    }
    if (add != null) return http.Response(jsonEncode({'items': [for (final n in albums[add.group(1)]!) {'id': n, 'name': n, 'kind': 'file', 'size': 1, 'rev': 1, 'mtime': 1, 'mine': true}], 'more': false}), 200);
    return http.Response(jsonEncode({'error': {'code': 'not_found', 'message': '?'}}), 404);
  }));
}

Future<void> listsPlaceCleared(Directory dir) => File('${dir.path}/phone-albums.json').delete();

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  late _Server server;
  late Directory dir;
  setUp(() async {
    SharedPreferences.setMockInitialValues({});
    dir = await Directory.systemTemp.createTemp('albums');
    listsPlace = () async => dir;
    PhoneCopies.instance = PhoneCopies()..place = () async => dir;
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

  test('a list the iPhone makes by itself becomes no album', () async {
    server.folders['cam'] = ['a.jpg'];
    final recents = Album('ph0', 'Recents', () async => [], isCamera: true, madeByPhone: true), media = [_m('1', 'a.jpg')];
    expect(await syncPhoneAlbums(server.api, 'root', [(recents, media, 'Camera'), (holiday, media, 'Camera')], {'Camera': 'cam'}), 1);
    expect(server.names.values, ['Holiday']);
  });

  // The owner, 2026-12-22: the albums came from another program first, and the phone made each of them once more.
  group('an album of that name is there already', () {
    setUp(() {
      server.folders['cam'] = ['a.jpg'];
      server.albums['mine'] = ['old1', 'old2'];
      server.names['mine'] = 'holiday ';
    });
    Future<int> sync(List<MediaItem> media, {List<Album>? of}) => syncPhoneAlbums(server.api, 'root', [for (final a in of ?? [holiday]) (a, media, 'Camera')], {'Camera': 'cam'});

    test('it is filled, not made a second time', () async {
      expect(await sync([_m('1', 'a.jpg')]), 1);
      expect(server.made, 0);
      expect(server.albums, {'mine': ['old1', 'old2', 'node-a.jpg']});
    });

    test('someone else\'s is not it', () async {
      server.albums['of-ana'] = server.albums.remove('mine')!;
      server.names['of-ana'] = 'Holiday';
      await sync([_m('1', 'a.jpg')]);
      expect(server.albums, {'of-ana': ['old1', 'old2'], 'al1': ['node-a.jpg']});
    });

    test('two of the phone with one name do not end in one', () async {
      await sync([_m('1', 'a.jpg')], of: [holiday, Album('ph9', 'Holiday', () async => [])]);
      expect(server.albums['al1'], ['node-a.jpg']);
      expect(server.albums['mine'], hasLength(3));
    });

    Future<void> madeTwice() async {
      SharedPreferences.setMockInitialValues({'phone-albums@https://k@root': jsonEncode({'ph1': {'album': 'twice', 'added': ['1']}})});
      server.albums['twice'] = ['node-a.jpg', 'old1'];
      server.names['twice'] = 'Holiday';
    }

    test('one made a second time before is put into it, once, and taken away', () async {
      await madeTwice();
      expect(await sync([_m('1', 'a.jpg')]), 0);
      expect(server.albums, {'mine': ['old1', 'old2', 'node-a.jpg']});
      expect((await SharedPreferences.getInstance()).getKeys(), isEmpty, reason: 'no longer among the settings');
      server.folders['cam']!.add('b.jpg');
      expect(await sync([_m('1', 'a.jpg'), _m('2', 'b.jpg')]), 1);
      expect(server.albums, {'mine': ['old1', 'old2', 'node-a.jpg', 'node-b.jpg']});
    });

    test('not all of it arrived: both stay', () async {
      await madeTwice();
      server.refused = 'node-a.jpg';
      await sync([_m('1', 'a.jpg')]);
      expect(server.albums['twice'], ['node-a.jpg', 'old1']);
    });

    test('one that was renamed there, or is shared, is left as it is', () async {
      await madeTwice();
      server.names['twice'] = 'Our holiday';
      await sync([_m('1', 'a.jpg')]);
      expect(server.albums.keys, {'mine', 'twice'});
      await listsPlaceCleared(dir);
      await madeTwice();
      server.members = 1;
      await sync([_m('1', 'a.jpg')]);
      expect(server.albums.keys, {'mine', 'twice'});
    });

    test('the second one was deleted by hand: what is new goes into the one that was kept', () async {
      await madeTwice();
      server.albums.remove('twice');
      server.folders['cam']!.add('b.jpg');
      await sync([_m('1', 'a.jpg'), _m('2', 'b.jpg')]);
      expect(server.albums, {'mine': ['old1', 'old2', 'node-b.jpg']});
    });
  });

  test('a photo the server had in another folder, under another name, joins by what the backup wrote down', () async {
    server.folders['cam'] = [];
    await PhoneCopies.instance.writeReceipts({'imported': (asset: '1', size: 5)});
    expect(await syncPhoneAlbums(server.api, 'root', [(holiday, [_m('1', 'a.jpg')], 'Camera')], {}), 1);
    expect(server.albums['al1'], ['imported']);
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

  // The owner, 2026-12-23: the backup kept making empty albums. It asked for an album for photos it once sent, and
  // the server had them in the trash.
  group('no empty albums', () {
    setUp(() {
      server.folders['cam'] = ['a.jpg'];
      server.trash.add('node-a.jpg');
    });
    final a = _m('1', 'a.jpg');
    Future<int> sync(List<MediaItem> media) => syncPhoneAlbums(server.api, 'root', [(holiday, media, 'Camera')], {'Camera': 'cam'});

    test('photos the server takes into no album leave none behind, and are not asked about again', () async {
      expect(await sync([a]), 0);
      expect(server.albums, isEmpty);
      server.seen.clear();
      await sync([a]);
      expect(server.seen, isEmpty, reason: 'not made and taken away again on every run');
    });

    test('the album comes with the first photo that can go in', () async {
      await sync([a]);
      server.folders['cam']!.add('b.jpg');
      expect(await sync([a, _m('2', 'b.jpg')]), 1);
      expect(server.albums.values, [['node-b.jpg']]);
    });

    test('an empty album one made oneself stays', () async {
      server.albums['mine'] = [];
      server.names['mine'] = 'Holiday';
      await sync([a]);
      expect(server.albums.keys, ['mine']);
    });

    test('one asked for empty ones too: made at once, and kept', () async {
      SharedPreferences.setMockInitialValues({emptyAlbumsKey: true});
      server.folders['cam'] = [];
      await sync([a]);
      expect(server.albums, {'al1': <String>[]});
      await sync([]);
      expect(server.made, 1);
      server.folders['cam'] = ['a.jpg'];
      await sync([a]);
      expect(server.albums, {'al1': <String>[]});
    });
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
