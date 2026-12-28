import 'dart:convert';
import 'dart:io';
import 'dart:math';
import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/motion.dart';

List<int> _be32(int n) => [n >> 24 & 255, n >> 16 & 255, n >> 8 & 255, n & 255];
List<int> _le32(int n) => _be32(n).reversed.toList();
List<int> _box(String kind, List<int> body) => [..._be32(body.length + 8), ...ascii.encode(kind), ...body];

final film = [..._be32(24), ...ascii.encode('ftypmp42'), ..._be32(0), ...ascii.encode('mp42isom'), ...List.filled(3000, 7)];

List<int> jpegWith(String xmp) {
  final seg = [...ascii.encode('http://ns.adobe.com/xap/1.0/'), 0, ...ascii.encode(xmp)], n = seg.length + 2;
  return [0xff, 0xd8, 0xff, 0xe1, n >> 8, n & 255, ...seg, ...List.filled(5000, 3), 0xff, 0xd9];
}

List<int> samsungEnd(List<int> film) {
  List<int> thing(String name, List<int> data) => [0, 0, 0x30, 0x0a, ..._le32(name.length), ...ascii.encode(name), ...data];
  final a = thing('Image_UTC_Data', ascii.encode('1670000000000')), m = thing('MotionPhoto_Data', film);
  final list = [...ascii.encode('SEFH'), ..._le32(107), ..._le32(2)];
  for (final (back, long) in [(a.length + m.length, a.length), (m.length, m.length)]) {
    list.addAll([0, 0, 0x30, 0x0a, ..._le32(back), ..._le32(long)]);
  }
  return [...a, ...m, ...list, ..._le32(list.length), ...ascii.encode('SEFT')];
}

void main() {
  late Directory dir;
  setUp(() => dir = Directory.systemTemp.createTempSync('motion'));
  tearDown(() => dir.deleteSync(recursive: true));
  File file(List<int> bytes) => File('${dir.path}/photo')..writeAsBytesSync(bytes);

  final n = film.length;
  final kinds = {
    'google': [
      ...jpegWith('<Container:Item Item:Semantic="Primary" Item:Length="0" Item:Padding="0"/><Container:Item Item:Semantic="GainMap" Item:Length="900"/><Container:Item Item:Semantic="MotionPhoto" Item:Length="$n" Item:Padding="0"/>'),
      ...List.filled(900, 0), ...film,
    ],
    'google, the film before something else': [
      ...jpegWith('<Container:Item Item:Semantic="MotionPhoto" Item:Length="$n" Item:Padding="4"/><Container:Item Item:Semantic="Depth" Item:Length="100"/>'),
      ...film, ...List.filled(104, 0),
    ],
    'google, older': [...jpegWith('GCamera:MicroVideo="1" GCamera:MicroVideoOffset="$n"'), ...film],
    'samsung': [...jpegWith(''), ...samsungEnd(film)],
    'heic': [..._box('ftyp', ascii.encode('heicmif1heic')), ..._box('meta', List.filled(700, 0)), ..._box('mdat', List.filled(9000, 0)), ..._box('mpvd', film)],
  };
  for (final MapEntry(key: name, value: bytes) in kinds.entries) {
    test('finds the film of a photo: $name', () async {
      final photo = file(bytes), found = await findMotion(photo);
      expect(found, isNotNull);
      final out = await takeMotion(photo, found!, into: dir);
      expect(out.readAsBytesSync(), film);
    });
  }

  test('a photo full of beginnings is not gone through from each of them', () async {
    final photo = file([0xff, 0xd8, ...ascii.encode('<a:Item ' * 130000)]), watch = Stopwatch()..start();
    expect(await findMotion(photo), isNull);
    expect(watch.elapsedMilliseconds, lessThan(3000));
  });

  test('believes no file that names a film it has not', () async {
    for (final bytes in [
      <int>[],
      [0xff, 0xd8],
      jpegWith(''),
      jpegWith('MicroVideoOffset="0"'),
      jpegWith('MicroVideoOffset="999999999999"'),
      jpegWith('MicroVideoOffset="3000"'),
      [...jpegWith(''), ..._le32(0xffffffff), ...ascii.encode('SEFT')],
      [..._box('ftyp', ascii.encode('heicmif1heic')), 0, 0, 0, 1, ...ascii.encode('mdat'), ...List.filled(8, 255)],
      [..._box('ftyp', ascii.encode('heicmif1heic')), 0, 0, 0, 2, ...ascii.encode('mdat')],
      film,
    ]) {
      expect(await findMotion(file(bytes)), isNull);
    }
  });

  test('a broken photo is no motion photo, and nothing worse', () async {
    final chance = Random(7);
    for (final whole in kinds.values) {
      for (var i = 0; i < 40; i++) {
        final cut = Uint8List.fromList(whole.sublist(0, chance.nextInt(whole.length)));
        for (var k = 0; k < 6 && cut.isNotEmpty; k++) {
          cut[chance.nextInt(cut.length)] = chance.nextInt(256);
        }
        final photo = file(cut), found = await findMotion(photo);
        if (found case (final at, final length)?) expect(at > 0 && length >= 256 && at + length <= cut.length, isTrue);
      }
    }
  });
}
