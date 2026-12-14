import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';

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
}
