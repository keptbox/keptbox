import 'dart:async';
import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/connection.dart';
import 'package:keptbox/screens/albums.dart' show PersonScreen;
import 'package:keptbox/screens/photo_search.dart';
import 'package:keptbox/screens/server_page.dart';
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart';
import 'package:shared_preferences/shared_preferences.dart';

const _months = ['Ocak', 'Şubat', 'Mart', 'Nisan', 'Mayıs', 'Haziran', 'Temmuz', 'Ağustos', 'Eylül', 'Ekim', 'Kasım', 'Aralık'];
Map<String, dynamic> _photo(String id, String name, DateTime at, {bool video = false}) =>
    {'id': id, 'parent_id': 'root', 'name': name, 'kind': 'file', 'size': 1, 'mime': video ? 'video/mp4' : 'image/jpeg', 'rev': 1, 'mtime': at.millisecondsSinceEpoch};
final _pixel = MemoryImage(base64Decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=='));

http.Response _say(Object body, int status) => http.Response(jsonEncode(body), status, headers: {'content-type': 'application/json; charset=utf-8'});

void main() {
  test('letters are compared without their marks', () {
    expect(plainLetters('MAYIS İğne ŞÜKRÜ Çöp Âlem'), 'mayis igne sukru cop alem');
  });

  test('a date is read as people write it', () {
    PhotoDate? read(String q) => photoDate(q, _months);
    expect(read('2024'), (year: 2024, month: null, day: null));
    expect(read('mayıs'), (year: null, month: 5, day: null));
    expect(read('MAYIS 2024'), (year: 2024, month: 5, day: null));
    expect(read('ağu 2023'), (year: 2023, month: 8, day: null));
    expect(read('23 mayis 2024'), (year: 2024, month: 5, day: 23));
    expect(read('23.5.2024'), (year: 2024, month: 5, day: 23));
    for (final no in ['fatura', '45.5.2024', '23.13.2024', 'fatura 2024', '23', '12 2024', 'ma', 'mayıs haziran', '']) {
      expect(read(no), isNull, reason: no);
    }
  });

  group('the page', () {
    late List<Uri> asked;
    late Map<String, Object> answers; // by what is searched and the kind
    var down = false, admin = false, textAsked = 0;
    Map<String, Object>? text; // what the server does with the text in photos
    Completer<void>? hold;
    final before = thumbnailOf;
    setUp(() {
      SharedPreferences.setMockInitialValues({'memories': false});
      asked = [];
      answers = {};
      down = admin = false;
      textAsked = 0;
      text = null;
      hold = null;
      thumbnailOf = (_, _, _) => _pixel;
    });
    tearDown(() => thumbnailOf = before);

    App app() {
      final api = Api('https://k', token: 't', client: MockClient((r) async {
        final path = r.url.path;
        if (path.endsWith('/search')) {
          asked.add(r.url);
          if (r.url.queryParameters['q'] == 'slow') await hold!.future;
          if (down) throw http.ClientException('no route');
          return _say((answers['${r.url.queryParameters['q']} ${r.url.queryParameters['type']}'] ?? {'items': [], 'inside': []}), 200);
        }
        if (path.endsWith('/admin/photo-text')) {
          textAsked++;
          return text == null ? _say({'error': {'code': 'not_found', 'message': 'no'}}, 404) : _say(text!, 200);
        }
        if (path.endsWith('/admin/faces')) return _say({'available': true, 'model': 'off', 'scanned': 0, 'photos': 0}, 200);
        if (path.endsWith('/people')) return _say(({'enabled': true, 'items': [{'id': 'p1', 'name': 'Ayşe', 'photos': 3}, {'id': 'p2', 'name': ''}]}), 200);
        if (path.endsWith('/albums')) return _say(({'items': [{'id': 'al', 'name': 'Yaz tatili', 'owner': {'id': 'u', 'username': 'ada'}, 'mine': true, 'count': 2}]}), 200);
        return _say(({'items': []}), 200);
      }))..wait = (_) async {};
      return App(api: api, me: Me('owner', 'root', 0, null, admin), connection: Connection(api, remote: api.base), signOut: () async {});
    }

    Future<void> open(WidgetTester tester) async {
      await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: PhotoSearchScreen(app: app())));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 50));
    }

    Future<void> type(WidgetTester tester, String q) async {
      await tester.enterText(find.byKey(const ValueKey('photo-search')), q);
      await tester.pump(PhotoSearchScreen.pause);
      for (var i = 0; i < 6; i++) {
        await tester.pump(const Duration(milliseconds: 20));
      }
    }

    testWidgets('shows the photos and films found, those with the words in the picture too', (tester) async {
      answers['fatura images'] = {
        'items': [_photo('named', 'fatura.jpg', DateTime(2024, 5, 1))],
        'inside': [{'node': _photo('read', 'IMG_1.jpg', DateTime(2025, 5, 1)), 'snippet': 'elektrik faturası'}, {'node': _photo('named', 'fatura.jpg', DateTime(2024, 5, 1)), 'snippet': 'x'}],
      };
      answers['fatura videos'] = {'items': [_photo('film', 'fatura.mp4', DateTime(2023, 5, 1), video: true)], 'inside': []};
      await open(tester);
      expect(asked, isEmpty);
      await type(tester, 'fatura');
      expect(find.byType(MetaData).evaluate().length, greaterThan(1));
      expect(asked.map((u) => u.queryParameters['type']), ['images', 'videos']);
      expect(find.text('Nothing found'), findsNothing);
      await type(tester, 'zzz');
      expect(find.text('Nothing found'), findsOneWidget);
      await tester.pumpWidget(const SizedBox());
    });

    // The owner, 2026-12-23: "it searches by name only". Reading the words in photos was off, and the page did not say so.
    testWidgets('says to who runs the server that the words in photos are not read, and leads to turning it on', (tester) async {
      admin = true;
      text = {'available': true, 'on': false, 'read': 0, 'photos': 4800};
      await open(tester);
      expect(find.text('Words in photos are not read yet.'), findsOneWidget);
      text = {'available': true, 'on': true, 'read': 1200, 'photos': 4800};
      await tester.tap(find.byKey(const ValueKey('photo-search-text')));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 600));
      expect(find.byType(ServerPage), findsOneWidget);
      await tester.tap(find.byTooltip('Back').last);
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 600));
      await tester.pump(const Duration(milliseconds: 100));
      // Back, it says how far it is.
      expect(find.textContaining('1,200 of 4,800'), findsOneWidget);
      await tester.pumpWidget(const SizedBox());
    });

    testWidgets('says nothing of it once all are read, on an older server, or to others', (tester) async {
      for (final (who, what) in [(true, {'available': true, 'on': true, 'read': 48, 'photos': 48}), (true, null), (false, {'available': true, 'on': false, 'read': 0, 'photos': 48})]) {
        admin = who;
        text = what;
        textAsked = 0;
        await open(tester);
        expect(find.byKey(const ValueKey('photo-search-text')), findsNothing, reason: '$who $what');
        expect(textAsked, who ? 1 : 0);
        await tester.pumpWidget(const SizedBox());
      }
    });

    testWidgets('a slow search does not hold up the next one, nor come after it', (tester) async {
      hold = Completer();
      answers['slow images'] = {'items': [_photo('late', 'slow.jpg', DateTime(2024))], 'inside': []};
      answers['quick images'] = {'items': [_photo('q', 'quick.jpg', DateTime(2024))], 'inside': []};
      await open(tester);
      await type(tester, 'slow');
      await type(tester, 'zzz');
      expect(find.text('Nothing found'), findsOneWidget);
      hold!.complete();
      for (var i = 0; i < 6; i++) {
        await tester.pump(const Duration(milliseconds: 20));
      }
      expect(find.text('Nothing found'), findsOneWidget);
      await tester.pumpWidget(const SizedBox());
    });

    testWidgets('a person and an album of that name are one tap away', (tester) async {
      await open(tester);
      await type(tester, 'tatil');
      expect(find.widgetWithText(ActionChip, 'Yaz tatili'), findsOneWidget);
      expect(find.byType(ActionChip), findsOneWidget);
      await type(tester, 'ayse');
      await tester.tap(find.widgetWithText(ActionChip, 'Ayşe'));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 400));
      expect(find.byType(PersonScreen), findsOneWidget);
      await tester.pumpWidget(const SizedBox());
      await tester.pump(const Duration(seconds: 5));
    });

    testWidgets('without the server it says what it can still search', (tester) async {
      down = true;
      await open(tester);
      await type(tester, 'fatura');
      expect(find.text('No connection: only names and dates are searched.'), findsOneWidget);
      await tester.pumpWidget(const SizedBox());
      await tester.pump(const Duration(seconds: 5));
    });
  });
}
