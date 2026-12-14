import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/ui/thumbhash.dart';

void main() {
  // What the server makes of a picture going from dark to red left to right, and to blue top to bottom,
  // with little green: TestThumbhashOfAKnownPicture in server/internal/preview.
  const fromTheServer = '1pYKZJhwd3eAiHh4h4eEjweIdw==';

  test('it draws what the server made of a picture', () {
    final p = decodeThumbhash(base64.decode(fromTheServer));
    expect(p.width, 32, reason: 'landscape, as the picture');
    expect(p.height, inInclusiveRange(12, 20));
    List<int> at(int x, int y) => p.rgb.sublist((x + y * p.width) * 3, (x + y * p.width) * 3 + 3);
    final topLeft = at(1, 1), right = at(p.width - 2, 1), bottom = at(1, p.height - 2);
    expect(right[0], greaterThan(topLeft[0] + 80), reason: 'redder to the right');
    expect(bottom[2], greaterThan(topLeft[2] + 80), reason: 'bluer to the bottom');
    expect(topLeft[1], lessThan(90), reason: 'little green anywhere');
    expect(right[1], lessThan(90));
  });

  test('as a BMP with the right size and header', () {
    final p = decodeThumbhash(base64.decode(fromTheServer));
    final bmp = thumbhashBmp(p);
    expect(String.fromCharCodes(bmp.take(2)), 'BM');
    expect(bmp.length, 54 + ((p.width * 3 + 3) & ~3) * p.height);
  });

  test('what is not a hash draws nothing, and does not throw', () {
    expect(thumbhashImage(null), isNull);
    expect(thumbhashImage(''), isNull);
    expect(thumbhashImage('not base64 !!'), isNull);
    expect(thumbhashImage('AQID'), isNull, reason: 'too short');
  });

  test('the same hash is one picture', () {
    expect(identical(thumbhashImage(fromTheServer), thumbhashImage(fromTheServer)), isTrue);
  });
}
