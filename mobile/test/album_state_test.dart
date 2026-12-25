import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/album_state.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/backup_monitor.dart';
import 'package:keptbox/camera_backup.dart';
import 'package:keptbox/phone_copies.dart';
import 'package:keptbox/screens/backup.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:shared_preferences/shared_preferences.dart';

// How far each album of the phone is backed up, and every photo looked at again when asked (ADR 0081).

void main() {
  test('a photo edited since it was sent goes again', () {
    const r = [(asset: 'a', size: 10), (asset: 'b', size: 20), (asset: 'c', size: 30), (asset: 'c', size: 31), (asset: 'd', size: -1)];
    expect(notEdited({'a', 'b', 'c', 'd', 'e', 'f'}, r, {'a': 10, 'b': 21, 'c': 31, 'd': 5, 'e': 7}), {'a', 'c', 'd', 'e', 'f'});
    expect(notEdited({'a'}, r, {'a': 0}), {'a'}, reason: 'the phone does not say');
  });

  test('of two photos that are one file on the server, the first one edited goes again too', () async {
    SharedPreferences.setMockInitialValues({});
    final dir = Directory.systemTemp.createTempSync('state');
    addTearDown(() => dir.deleteSync(recursive: true));
    PhoneCopies.instance = PhoneCopies()..place = () async => dir;
    addTearDown(() => PhoneCopies.instance = PhoneCopies());
    await PhoneCopies.instance.writeReceipts({'n': (asset: 'a', size: 10)});
    await PhoneCopies.instance.writeReceipts({'n': (asset: 'b', size: 10)});
    expect(await editedSince(null, (_) async => {'a': 12, 'b': 10}), {'a'});
    expect(notEdited({'a', 'b'}, await lengthsSent(), {'a': 12, 'b': 10}), {'b'});
  });


  Album album(String id, List<(String, bool)> items) => Album(id, id, () async => throw StateError('slow: names and files are not needed'), count: items.length, ids: () async => [for (final (i, v) in items) (id: i, isVideo: v, taken: null)]);
  const all = MediaRules(photosOnData: false), photosOnly = MediaRules(photosOnData: false, videos: false);

  test('counts what is to go and what went: no videos where those stay, nothing of the locked folder', () async {
    final a = album('a', [('1', false), ('2', false), ('3', true), ('4', false)]);
    expect(await albumState(a, sent: {'1', '9'}, locked: {'4'}, rules: all), (all: 3, there: 1));
    expect(await albumState(a, sent: {'1', '3'}, locked: {}, rules: photosOnly), (all: 3, there: 1));
  });

  test('from a date on: one older is not missing, and one that went before the date was set is counted as there', () async {
    int year(int y) => DateTime(y).millisecondsSinceEpoch;
    final a = Album('a', 'a', () async => throw StateError('slow'), count: 4, ids: () async => [
      (id: 'old', isVideo: false, taken: year(2020)), (id: 'went', isVideo: false, taken: year(2021)), (id: 'new', isVideo: false, taken: year(2027)), (id: 'none', isVideo: false, taken: null),
    ]);
    expect(await albumState(a, sent: {'went', 'new'}, locked: {}, rules: MediaRules(from: DateTime(2026))), (all: 3, there: 2));
    expect(await albumState(a, sent: {'went', 'new'}, locked: {}, rules: const MediaRules()), (all: 4, there: 2));
  });

  group('looking at all again', () {
    late List<int> asked;
    var status = 200;
    Api server(Set<String> gone) => Api('https://k', token: 't', client: MockClient((r) async {
          if (status != 200) return http.Response(jsonEncode({'error': {'code': 'x', 'message': 'no'}}), status);
          final ids = (jsonDecode(r.body)['ids'] as List).cast<String>();
          asked.add(ids.length);
          return http.Response(jsonEncode({'gone': [for (final id in ids) if (gone.contains(id)) id]}), 200);
        }))..wait = (_) async {};
    setUp(() => (asked, status) = ([], 200));

    test('those the server has stay; the gone, and those of which nothing is known, are looked for', () async {
      expect(await stillThere(server({'n2'}), {'a', 'b', 'c'}, {'a': 'n1', 'b': 'n2', 'z': 'n9'}), {'a'});
      expect(asked, [2], reason: 'only about those that count as sent');
    });

    test('thousands go in parts', () async {
      final many = {for (var i = 0; i < 1200; i++) '$i': 'n$i'};
      expect(await stillThere(server({'n1100'}), many.keys.toSet(), many), hasLength(1199));
      expect(asked, [500, 500, 200]);
    });

    test('a server from before the question: all are compared. One in trouble: nothing is forgotten', () async {
      status = 404;
      expect(await stillThere(server({}), {'a'}, {'a': 'n1'}), isEmpty);
      status = 500;
      await expectLater(stillThere(server({}), {'a'}, {'a': 'n1'}), throwsA(isA<ApiError>()));
    });
  });

  testWidgets('the page says how far each chosen album is, and asks before it looks at all again', (tester) async {
    var checks = 0;
    var there = 1;
    final asked = <String>[];
    await tester.pumpWidget(MaterialApp(
      theme: themeOf(KB.dark, Brightness.dark),
      home: BackupAlbumsPage(
        monitor: BackupMonitor(),
        albums: [album('Camera', [('1', false), ('2', false)]), album('Screenshots', [('3', false)]), album('Signal', [('4', false)])],
        chosen: const {'Camera', 'Signal'},
        onChange: (_) async {},
        places: () async => {},
        onPlace: (_) async => there = 2,
        state: (a) async {
          asked.add(a.id);
          return a.id == 'Camera' ? (all: 2, there: there) : (all: 1, there: 1);
        },
        onCheck: () async => checks++,
      ),
    ));
    await tester.pumpAndSettle();
    expect(find.text('1 of 2 backed up'), findsOneWidget);
    expect(find.text('1 · All backed up'), findsOneWidget);
    expect(asked, ['Camera', 'Signal'], reason: 'not one that is not backed up');
    await tester.tap(find.text('Screenshots'));
    await tester.pumpAndSettle();
    expect(find.text('1 · All backed up'), findsNWidgets(2));
    await tester.tap(find.byKey(const ValueKey('check-again')));
    await tester.pumpAndSettle();
    expect(find.textContaining('also what you deleted there'), findsOneWidget);
    await tester.tap(find.text('Cancel'));
    await tester.pumpAndSettle();
    expect(checks, 0);
    await tester.tap(find.byKey(const ValueKey('check-again')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Check again'));
    await tester.pumpAndSettle();
    expect(checks, 1);
  });
}
