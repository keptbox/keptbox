import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/home_layout.dart';
import 'package:shared_preferences/shared_preferences.dart';

void main() {
  const defaults = [('a', true), ('b', true), ('c', false)];

  test('what was saved keeps its order; what it did not know comes in where its default puts it', () {
    expect(readParts('[{"id":"b","on":false},{"id":"a","on":true}]', defaults), [('b', false), ('a', true), ('c', false)]);
    expect(readParts('[{"id":"c","on":true}]', defaults), [('a', true), ('b', true), ('c', true)]);
  });

  test('unknown, twice-said or unreadable is left out, never a crash', () {
    expect(readParts('[{"id":"z","on":true},{"id":"a","on":false},{"id":"a","on":true}]', defaults), [('a', false), ('b', true), ('c', false)]);
    expect(readParts('not json', defaults), defaults);
    expect(readParts(null, defaults), defaults);
  });

  // The owner, 2026-12-22: the search bar is a part like the others, to be dragged above or below any of them.
  // Its first place is between Mine and On your server (the owner, 2026-12-26).
  test('the search bar is a part of Home, below Mine to start with, and what was chosen for it before stays', () async {
    final layout = HomeLayout.instance;
    Future<List<String>> after(Map<String, Object> saved) async {
      SharedPreferences.setMockInitialValues(saved);
      await layout.load();
      return layout.shownParts.toList();
    }

    expect(await after({}), ['space', 'photos', 'latest', 'mine', 'search', 'server']);
    const arranged = '[{"id":"search","on":true},{"id":"space","on":true},{"id":"mine","on":true}]';
    expect((await after({'home-parts': arranged})).first, 'search', reason: 'who arranged Home finds it as it was');
    expect((await after({'home-search': 'top'})).first, 'search');
    expect((await after({'home-search': 'top', 'home-parts': '[{"id":"mine","on":true},{"id":"space","on":true}]'})).first, 'search');
    var shown = await after({'home-search': 'mine'});
    expect(shown[shown.indexOf('search') + 1], 'mine');
    expect(shown.first, isNot('search'));
    expect((await after({'home-search': 'mine', 'home-parts': '[{"id":"space","on":true},{"id":"mine","on":false}]'})).first, 'search', reason: 'it stood at the top without Mine');
    expect(await after({'home-search': 'hidden'}), isNot(contains('search')));
    expect(layout.parts.map((p) => p.$1), contains('search'), reason: 'it can be switched on again');

    // Asked once only: what is done with it from now on counts.
    await after({'home-search': 'mine'});
    await layout.movePart(layout.parts.indexWhere((p) => p.$1 == 'search'), layout.parts.length - 1);
    await layout.load();
    expect(layout.parts.last, ('search', true));
    await layout.reset();
    expect(layout.shownParts, ['space', 'photos', 'latest', 'mine', 'search', 'server']);
  });

  test('moved, turned, kept and reset', () async {
    SharedPreferences.setMockInitialValues({});
    final l = HomeLayout.instance;
    await l.load();
    expect(l.shownParts.take(2), ['space', 'photos']);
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
