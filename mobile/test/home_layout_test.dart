import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/home_layout.dart';
import 'package:shared_preferences/shared_preferences.dart';

void main() {
  const defaults = [('a', true), ('b', true), ('c', false)];

  test('what was saved keeps its order; what it did not know comes in where its default puts it', () {
    expect(HomeLayout.readForTest('[{"id":"b","on":false},{"id":"a","on":true}]', defaults), [('b', false), ('a', true), ('c', false)]);
    expect(HomeLayout.readForTest('[{"id":"c","on":true}]', defaults), [('a', true), ('b', true), ('c', true)]);
  });

  test('unknown, twice-said or unreadable is left out, never a crash', () {
    expect(HomeLayout.readForTest('[{"id":"z","on":true},{"id":"a","on":false},{"id":"a","on":true}]', defaults), [('a', false), ('b', true), ('c', false)]);
    expect(HomeLayout.readForTest('not json', defaults), defaults);
    expect(HomeLayout.readForTest(null, defaults), defaults);
  });

  test('moved, turned, kept and reset', () async {
    SharedPreferences.setMockInitialValues({});
    final l = HomeLayout.instance;
    await l.load();
    expect(l.shownParts.first, 'space');
    await l.movePart(l.parts.indexWhere((p) => p.$1 == 'server'), 0);
    await l.turnPart('photos', false);
    await l.turnTile('map', true);
    await l.load(); // as at the next start
    expect(l.parts.first, ('server', true));
    expect(l.shows('photos'), false);
    expect(l.shownTiles, contains('map'));
    await l.reset();
    await l.load();
    expect(l.parts, HomeLayout.defaultParts);
    expect(l.tiles, HomeLayout.defaultTiles);
  });
}
