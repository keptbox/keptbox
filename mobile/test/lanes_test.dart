import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/camera_backup.dart';
import 'package:keptbox/pool.dart';

import 'fake_phone.dart';

const anyNetwork = MediaRules(photosOnData: true, videosOnData: true);

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  group('a few at a time', () {
    test('never more than asked, and all of them', () async {
      var now = 0, most = 0;
      final done = <int>[];
      await eachAtOnce(List.generate(10, (i) => i), 3, (i) async {
        most = (++now) > most ? now : most;
        await Future.delayed(Duration(milliseconds: 5 + i % 3));
        now--;
        done.add(i);
      });
      expect((most, done.toSet().length), (3, 10));
    });

    test('the first error ends it, after the ones under way', () async {
      final started = <int>[];
      await expectLater(
        eachAtOnce(List.generate(10, (i) => i), 2, (i) async {
          started.add(i);
          await Future.delayed(const Duration(milliseconds: 2));
          if (i == 1) throw StateError('no');
        }),
        throwsStateError,
      );
      expect(started.length, lessThan(5));
    });

    test('nothing new starts once told to stop', () async {
      var stop = false;
      final started = <int>[];
      await eachAtOnce(List.generate(10, (i) => i), 2, (i) async {
        started.add(i);
        if (i == 2) stop = true;
      }, stop: () => stop);
      expect(started.length, lessThan(5));
    });
  });

  group('albums go where they are told, a few at a time', () {
    late Directory dir;
    setUp(() async => dir = await Directory.systemTemp.createTemp('kb'));
    tearDown(() => dir.delete(recursive: true));

    MediaItem item(String id) {
      final f = File('${dir.path}/$id')..writeAsStringSync('photo $id');
      return MediaItem(id, '$id.jpg', () async => f);
    }

    test('an album with a place goes there, one without goes to Camera, three at once', () async {
      final folders = <String, String>{}; // id: path
      final into = <String, String>{}; // file: path of its folder
      var made = 0, now = 0, most = 0;
      Map<String, String> meta(http.BaseRequest r) => {
            for (final kv in r.headers['Upload-Metadata']!.split(','))
              kv.split(' ').first: utf8.decode(base64.decode(kv.split(' ').last)),
          };
      final api = Api('https://k', token: 't', client: MockClient((r) async {
        if (nothingThere(r.url) case final said?) return http.Response(said, 200);
        final path = r.url.path;
        if (path.endsWith('/children') && r.method == 'GET') return http.Response(jsonEncode({'items': []}), 200);
        if (path.endsWith('/children')) {
          final parent = path.split('/')[4], name = jsonDecode(r.body)['name'];
          final where = parent == 'root' ? name : '${folders[parent]}/$name';
          final id = folders.entries.where((e) => e.value == where).map((e) => e.key).firstOrNull ?? 'd${made++}';
          folders[id] = where;
          return http.Response(jsonEncode({'id': id, 'name': name, 'kind': 'dir'}), 201);
        }
        if (r.method == 'POST') {
          final m = meta(r);
          into[m['filename']!] = folders[m['parent_id']]!;
          return http.Response('', 201, headers: {'location': '/api/v1/uploads/${m['filename']}', 'upload-offset': '0'});
        }
        most = (++now) > most ? now : most;
        await Future.delayed(const Duration(milliseconds: 5));
        now--;
        return http.Response('', 204, headers: {'kept-node-id': 'n', 'upload-offset': '${r.bodyBytes.length}'});
      }))..wait = (_) async {};
      final phone = FakePhone([])
        ..shelves = {
          'shots': [for (var i = 0; i < 5; i++) item('s$i')],
          'old': [item('o0'), item('o1')],
        }
        ..destinations = {'shots': 'Phone/Shots'};
      final res = await runCameraBackup(api, phone, 'root', rules: anyNetwork, width: 3, sum: (f) async => f.readAsStringSync());
      expect(res.sent, 7);
      expect(into, {for (var i = 0; i < 5; i++) 's$i.jpg': 'Phone/Shots', 'o0.jpg': 'Camera', 'o1.jpg': 'Camera'});
      expect(folders.values.toSet(), {'Phone', 'Phone/Shots', 'Camera'}); // each made once
      expect(most, inInclusiveRange(2, 3));
    });
  });
}
