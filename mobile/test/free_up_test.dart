import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/free_up_core.dart';

class _Phone implements FreeUpPhone {
  _Phone(Map<String, (String, int)> files) : content = {...files};
  final Map<String, (String, int)> content; // key: its hash and length now
  final deleted = <String>[];
  bool refuse = false; // the person goes back in Android's question
  Set<String>? onlyThese;
  void Function()? beforeDelete;
  int asked = 0;

  @override
  Future<List<PhoneFile>> files() async {
    return [for (final (i, k) in content.keys.indexed) PhoneFile(key: k, name: '$k.jpg', when: 1000 + i, size: content[k]!.$2)];
  }

  @override
  Future<({String sha256, int size})?> read(PhoneFile f) async {
    onRead?.call(f.key);
    final now = content[f.key];
    return now == null ? null : (sha256: now.$1, size: now.$2);
  }

  void Function(String key)? onRead;

  @override
  Future<Map<String, int>> stamps(List<PhoneFile> files) async {
    looks++;
    if (looks == 2) beforeLastLook?.call();
    return {for (final f in files) if (content[f.key] case final c? when !neverSaid && (looks > 1 || !unsaid.contains(f.key))) f.key: c.$2};
  }

  int looks = 0;
  bool neverSaid = false; // as with the files of a folder
  final unsaid = <String>{}; // the phone does not know at first how long these are
  void Function()? beforeLastLook;

  @override
  Future<Set<String>> delete(List<PhoneFile> files) async {
    asked++;
    beforeDelete?.call();
    if (refuse) return {};
    final gone = {for (final f in files) if (onlyThese == null || onlyThese!.contains(f.key)) f.key};
    deleted.addAll(gone);
    return gone;
  }
}

String hash(String letter) => letter * 64;

void main() {
  // With thousands, minutes pass between reading the first and deleting all of them, and it is for good.
  test('one edited while the others were being read stays', () async {
    final phone = _Phone({'a': (hash('a'), 10), 'b': (hash('b'), 10)});
    phone
      ..unsaid.add('b')
      ..beforeLastLook = () => phone.content['a'] = ('edited', 12);
    final f = FreeUp(Api('https://k', token: 't', client: MockClient((r) async => http.Response(jsonEncode({'items': [for (final i in jsonDecode(r.body)['items'] as List) {...i as Map, 'id': 'n'}]}), 200))), phone);
    final all = await phone.files();
    final r = await f.delete(all);
    expect(phone.deleted, ['b']);
    expect((r.deleted, r.kept), (1, 1));
  });

  // Each of these edits comes after the server said it holds the file: what the phone says of its length is no help.
  for (final (what, now) in [('to the same length', ('edited', 10)), ('to another length', ('edited', 12)), ('and cannot be read now', null)]) {
    test('one edited $what after the server was asked stays, while the others go', () async {
      final phone = _Phone({for (final k in ['a', 'b', 'c']) k: (hash(k), 10)})..unsaid.addAll(['a', 'b', 'c'])..neverSaid = true;
      final f = FreeUp(Api('https://k', token: 't', client: MockClient((r) async {
        now == null ? phone.content.remove('b') : phone.content['b'] = now;
        return http.Response(jsonEncode({'items': [for (final i in jsonDecode(r.body)['items'] as List) {...i as Map, 'id': 'n'}]}), 200);
      })), phone);
      final r = await f.delete([for (final k in ['a', 'b', 'c']) PhoneFile(key: k, name: k, size: 10)]);
      expect(phone.deleted, ['a', 'c']);
      expect((r.deleted, r.kept, r.bytes), (2, 1, 20));
    });
  }

  // One that is edited while those before it go is no less edited.
  test('each is read again just before it goes', () async {
    final phone = _Phone({for (final k in ['a', 'b', 'c']) k: (hash(k), 10)})..unsaid.addAll(['a', 'b', 'c'])..neverSaid = true;
    phone.beforeDelete = () => phone.content['c'] = ('edited', 10);
    final f = FreeUp(Api('https://k', token: 't', client: MockClient((r) async => http.Response(jsonEncode({'items': [for (final i in jsonDecode(r.body)['items'] as List) {...i as Map, 'id': 'n'}]}), 200))), phone);
    await f.delete(await phone.files());
    expect(phone.deleted, ['a', 'b']);
  });

  late Map<String, (int, String)> server; // what the server holds: hash -> length, id
  late List<List<dynamic>> requests;
  final known = <bool>[];
  var down = false;
  Api api() => Api('https://k', token: 't', client: MockClient((r) async {
        if (down) throw const SocketException('no route');
        if (!r.url.path.endsWith('/files/verify')) return http.Response('{}', 404);
        final items = jsonDecode(r.body)['items'] as List;
        requests.add(items);
        known.add(jsonDecode(r.body)['known'] == true);
        return http.Response(
          jsonEncode({
            'items': [
              for (final c in items)
                if (server[c['sha256']] case (final size, final id) when size == c['size']) {'sha256': c['sha256'], 'size': size, 'id': id},
            ],
          }),
          200,
        );
      }));

  setUp(() {
    down = false;
    requests = [];
    known.clear();
    server = {hash('a'): (10, 'na'), hash('b'): (20, 'nb')};
  });

  // What goes of these: a file the server does not hold is not even put to the phone's question.
  Future<List<String>> lookFor(FreeUp f) async {
    await f.delete(await f.phone.files());
    return (f.phone as _Phone).deleted;
  }

  group('what is called safe', () {
    test('only what the server holds with this hash and this length', () async {
      final phone = _Phone({
        'same': (hash('a'), 10),
        'other-length': (hash('b'), 21),
        'other-content': (hash('c'), 10),
        'not-there': (hash('d'), 5),
      });
      final safe = await lookFor(FreeUp(api(), phone));
      expect(safe, ['same']);
    });

    test('what cannot be read is not called safe', () async {
      final phone = _FailsToRead({'x': (hash('a'), 10)});
      expect(await lookFor(FreeUp(api(), phone)), isEmpty);
      expect(requests, isEmpty);
    });

    test('an empty file is never asked about', () async {
      server[hash('e')] = (0, 'ne');
      expect(await lookFor(FreeUp(api(), _Phone({'x': (hash('e'), 0)}))), isEmpty);
      expect(requests, isEmpty);
    });

    test('an answer about something not asked is not believed', () async {
      final liar = Api('https://k', token: 't', client: MockClient((r) async => http.Response(jsonEncode({'items': [{'sha256': hash('z'), 'size': 10, 'id': 'nz'}]}), 200)));
      expect(await lookFor(FreeUp(liar, _Phone({'x': (hash('a'), 10)}))), isEmpty);
    });

    test('an answer with the right hash and another length is not believed', () async {
      final liar = Api('https://k', token: 't', client: MockClient((r) async => http.Response(jsonEncode({'items': [{'sha256': hash('a'), 'size': 11, 'id': 'na'}]}), 200)));
      expect(await lookFor(FreeUp(liar, _Phone({'x': (hash('a'), 10)}))), isEmpty);
    });

    test('the disk of the server decides, not what it wrote down', () async {
      await lookFor(FreeUp(api(), _Phone({'a': (hash('a'), 10)})));
      expect(known, [false]);
    });

    test('asks a few at a time', () async {
      final phone = _Phone({for (var i = 0; i < 135; i++) 'f$i': (hash('a'), 10)});
      await lookFor(FreeUp(api(), phone));
      expect(requests.map((r) => r.length), [60, 60, 15]);
    });

    test('a big file does not wait for others', () async {
      server[hash('v')] = (1200 << 20, 'nv');
      final phone = _Phone({'film': (hash('v'), 1200 << 20), 'small': (hash('a'), 10)});
      await lookFor(FreeUp(api(), phone));
      expect(requests.map((r) => r.length), [1, 1]);
    });

    test('with the server away it fails, and calls nothing safe', () async {
      down = true;
      await expectLater(lookFor(FreeUp(api(), _Phone({'x': (hash('a'), 10)}))), throwsA(isA<ApiError>()));
    });
  });

  group('deleting', () {
    Future<(FreeUp, List<PhoneFile>, _Phone)> ready() async {
      final phone = _Phone({'a': (hash('a'), 10), 'b': (hash('b'), 20)});
      final f = FreeUp(api(), phone);
      return (f, await phone.files(), phone);
    }

    test('deletes what is chosen and says how much came free', () async {
      final (f, safe, phone) = await ready();
      final r = await f.delete(safe);
      expect(phone.deleted, unorderedEquals(['a', 'b']));
      expect((r.deleted, r.bytes, r.kept), (2, 30, 0));
    });

    test('only what is chosen', () async {
      final (f, safe, phone) = await ready();
      final r = await f.delete(safe.where((s) => s.key == 'b').toList());
      expect(phone.deleted, ['b']);
      expect((r.deleted, r.bytes), (1, 20));
    });

    test('a copy that left the server since is kept on the phone', () async {
      final (f, safe, phone) = await ready();
      server.remove(hash('a'));
      final r = await f.delete(safe);
      expect(phone.deleted, ['b']);
      expect((r.deleted, r.bytes, r.kept), (1, 20, 1));
    });

    test('a file that changed on the phone since is kept', () async {
      final (f, safe, phone) = await ready();
      phone.content['a'] = (hash('b'), 20); // even with what the server also holds: it is not what was shown
      final r = await f.delete(safe);
      expect(phone.deleted, ['b']);
      expect(r.kept, 1);
    });

    test('a file gone from the phone since is not counted as freed', () async {
      final (f, safe, phone) = await ready();
      phone.content.remove('a');
      final r = await f.delete(safe);
      expect((r.deleted, r.bytes, r.kept), (1, 20, 1));
    });

    test('with the server away nothing goes', () async {
      final (f, safe, phone) = await ready();
      down = true;
      await expectLater(f.delete(safe), throwsA(isA<ApiError>()));
      expect(phone.asked, 0);
      expect(phone.deleted, isEmpty);
    });

    test('if none is still safe the phone is not even asked', () async {
      final (f, safe, phone) = await ready();
      server.clear();
      final r = await f.delete(safe);
      expect(phone.asked, 0);
      expect((r.deleted, r.kept), (0, 2));
    });

    test('going back in the phone\'s question keeps everything, and frees nothing', () async {
      final (f, safe, phone) = await ready();
      phone.refuse = true;
      final r = await f.delete(safe);
      expect((r.deleted, r.bytes, r.kept), (0, 0, 2));
    });

    test('what the phone could not delete is not counted', () async {
      final (f, safe, phone) = await ready();
      phone.onlyThese = {'b'};
      final r = await f.delete(safe);
      expect((r.deleted, r.bytes, r.kept), (1, 20, 1));
    });
  });

}

class _FailsToRead extends _Phone {
  _FailsToRead(super.files);
  @override
  Future<({String sha256, int size})?> read(PhoneFile f) async => null;
}
