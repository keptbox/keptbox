import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/network_wait.dart' show unreachable;

// An upload kept from an earlier run whose folder on the server has gone since (K1705): the server answers
// 404 as it puts the file in place. It used to fail so on every run; it goes afresh instead.
void main() {
  late Directory dir;
  setUp(() async => dir = await Directory.systemTemp.createTemp('resume'));
  tearDown(() => dir.delete(recursive: true));

  test('a kept upload whose folder is gone is dropped, and the file goes afresh where it goes now', () async {
    final seen = <String>[];
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      seen.add('${r.method} ${r.url.path}');
      if (r.method == 'HEAD') return http.Response('', 200, headers: {'upload-length': '6', 'upload-offset': '3'});
      if (r.method == 'PATCH' && r.url.path.endsWith('/old')) return http.Response('{"error":{"code":"not_found","message":"not found"}}', 404);
      if (r.method == 'DELETE') return http.Response('', 204);
      if (r.method == 'POST') return http.Response('', 201, headers: {'location': '/api/v1/uploads/new'});
      if (r.method == 'PATCH') return http.Response('', 204, headers: {'upload-offset': '6', 'kept-node-id': 'n1'});
      return http.Response('', 500);
    }));
    final file = File('${dir.path}/VID-20241006-WA0020.mp4')..writeAsBytesSync([1, 2, 3, 4, 5, 6]);
    final kept = <String>[];
    final node = await api.uploadData(FileData(file), 'video-folder', name: 'VID-20241006-WA0020.mp4', resume: '/api/v1/uploads/old', started: (at) async => kept.add(at));
    expect(node, 'n1');
    expect(seen, containsAllInOrder(['HEAD /api/v1/uploads/old', 'PATCH /api/v1/uploads/old', 'DELETE /api/v1/uploads/old', 'POST /api/v1/uploads', 'PATCH /api/v1/uploads/new']));
    expect(kept, ['/api/v1/uploads/new'], reason: 'the new one is what a later run goes on with');
  });

  test('a new upload that is refused so says it, and is not tried again and again', () async {
    var posts = 0;
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      if (r.method == 'POST') {
        posts++;
        return http.Response('', 201, headers: {'location': '/api/v1/uploads/u'});
      }
      if (r.method == 'PATCH') return http.Response('', 404);
      return http.Response('', 204);
    }));
    final file = File('${dir.path}/a.mp4')..writeAsBytesSync([1, 2, 3]);
    await expectLater(api.uploadData(FileData(file), 'gone', name: 'a.mp4'), throwsA(isA<ApiError>().having((e) => e.status, 'status', 404)));
    expect(posts, 1);
  });

  test('a date the server does not take keeps no file from it', () async {
    for (final size in [0, 3]) {
      final asked = <String>[];
      final api = Api('https://k', token: 't', client: MockClient((r) async {
        if (r.method == 'POST') {
          asked.add(r.headers['Upload-Metadata']!);
          if (asked.last.contains('mtime ')) return http.Response('{"error":{"code":"bad_request","message":"mtime must be a time"}}', 400);
          return http.Response('', 201, headers: {'location': '/api/v1/uploads/u', if (size == 0) 'kept-node-id': 'n1'});
        }
        return http.Response('', 204, headers: {'upload-offset': '$size', 'kept-node-id': 'n1'});
      }));
      final file = File('${dir.path}/a$size.jpg')..writeAsBytesSync(List.filled(size, 1));
      expect(await api.uploadData(FileData(file), 'photos', name: 'a.jpg', mtime: 0), 'n1');
      expect(asked, hasLength(2));
    }
    // Refused for something else, it is said, and asked once more at most.
    var posts = 0;
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      posts++;
      return http.Response('{"error":{"code":"invalid_name","message":"no"}}', 400);
    }));
    final file = File('${dir.path}/b.jpg')..writeAsBytesSync([1]);
    await expectLater(api.uploadData(FileData(file), 'photos', name: 'b.jpg', mtime: 5), throwsA(isA<ApiError>().having((e) => e.code, 'code', 'invalid_name')));
    expect(posts, 2);
  });

  // The owner, 2026-12-22: outside, the line went in the middle of a video, and 3 GB began at 0 again. The question how far
  // it had got was not answered, and that was taken for "there is no such upload".
  group('a line that goes away', () {
    late List<String> seen;
    late int have;
    late Object Function()? head; // what the question how far it is gets instead of an answer
    late List<int> got;
    late Api api;
    setUp(() {
      seen = [];
      have = 0;
      head = null;
      got = [];
      api = Api('https://k', token: 't', client: MockClient((r) async {
        seen.add('${r.method} ${r.url.path}');
        if (r.method == 'HEAD') {
          final trouble = head?.call();
          if (trouble is http.Response) return trouble;
          if (trouble != null) throw trouble;
          return http.Response('', 200, headers: {'upload-length': '6', 'upload-offset': '$have'});
        }
        if (r.method == 'POST') return http.Response('', 201, headers: {'location': '/api/v1/uploads/new'});
        if (r.method == 'PATCH') {
          got.addAll(r.bodyBytes);
          return http.Response('', 204, headers: {'upload-offset': '6', 'kept-node-id': 'n1'});
        }
        return http.Response('', 204);
      }))..wait = ((_) async {});
    });
    File video() => File('${dir.path}/v.mp4')..writeAsBytesSync([1, 2, 3, 4, 5, 6]);

    for (final (what, trouble) in <(String, Object Function())>[
      ('no network', () => const SocketException('no route')),
      ('a line that ends', () => http.ClientException('closed')),
      ('a proxy whose server is away', () => http.Response('', 502)),
      ('a server that is stopping', () => http.Response('', 503)),
    ]) {
      test('$what is not taken for an upload that is gone', () async {
        head = trouble;
        final file = video(), started = <String>[];
        await expectLater(api.upload(file, 'p', resume: '/api/v1/uploads/old', started: (at) async => started.add(at)), throwsA(predicate(unreachable)));
        expect(seen.toSet(), {'HEAD /api/v1/uploads/old'}, reason: 'nothing is begun, and nothing dropped');
        expect(started, isEmpty, reason: 'where it was stays written down');
        head = null;
        have = 4;
        expect(await api.upload(file, 'p', resume: '/api/v1/uploads/old', started: (at) async => started.add(at)), 'n1');
        expect(got, [5, 6], reason: 'only what was missing');
        expect(started, isEmpty);
      });
    }

    for (final status in [404, 410]) {
      test('one the server says is gone ($status) begins again', () async {
        head = () => http.Response('', status);
        final started = <String>[];
        expect(await api.upload(video(), 'p', resume: '/api/v1/uploads/old', started: (at) async => started.add(at)), 'n1');
        expect(started, ['/api/v1/uploads/new']);
        expect(got, [1, 2, 3, 4, 5, 6]);
      });
    }

    test('one for a file of another length is not this file\'s: it begins again', () async {
      head = () => http.Response('', 200, headers: {'upload-length': '7', 'upload-offset': '4'});
      final started = <String>[];
      expect(await api.upload(video(), 'p', resume: '/api/v1/uploads/old', started: (at) async => started.add(at)), 'n1');
      expect(started, ['/api/v1/uploads/new']);
      expect(got, [1, 2, 3, 4, 5, 6]);
    });

    test('signed out meanwhile is said, and what was sent stays', () async {
      head = () => http.Response('', 401);
      await expectLater(api.upload(video(), 'p', resume: '/api/v1/uploads/old', started: (_) async {}), throwsA(isA<ApiError>().having((e) => e.status, 'status', 401)));
      expect(seen, ['HEAD /api/v1/uploads/old']);
    });
  });
}
