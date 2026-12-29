import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/media_exclusions.dart';

void main() {
  // A folder's menu says whether its photos show on Photos. With the list of "Only these" unread it said that they do.
  test('what Photos is kept to is not guessed when the server could not say it; an older server has none', () async {
    var status = 500, code = 'internal';
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      if (r.url.path.endsWith('/me/excluded/media')) return http.Response(jsonEncode({'items': [], 'disks': {}}), 200);
      if (status == 200) return http.Response(jsonEncode({'items': [{'id': 'only', 'name': 'Only', 'kind': 'dir', 'rev': 1, 'mtime': 0}]}), 200);
      return http.Response(jsonEncode({'error': {'code': code, 'message': 'Something went wrong'}}), status);
    }));
    final list = MediaExclusions();
    await expectLater(list.load(api), throwsA(isA<ApiError>()));
    expect((list.ids, list.kept), (null, null), reason: 'asked again the next time');
    status = 200;
    await list.load(api);
    expect(list.shows('another', []), isFalse);
    status = 500;
    await expectLater(list.load(api), throwsA(isA<ApiError>()));
    expect(list.kept, {'only'}, reason: 'the last known choice stays');
    list.clear();
    (status, code) = (404, 'not_found');
    await list.load(api);
    expect(list.shows('another', []), isTrue);
  });
}
