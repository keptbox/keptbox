import 'dart:convert';
import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/phone_copies.dart';
import 'package:keptbox/phone_delete.dart';
import 'package:keptbox/phone_media.dart';
import 'package:keptbox/screens/phone_largest.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:shared_preferences/shared_preferences.dart';

PhonePhoto _item(String id, int size, {bool video = false}) => PhonePhoto(id, '$id.${video ? 'mp4' : 'jpg'}', size, 0, video ? 'video/mp4' : 'image/jpeg', 'camera', 1, video);

class _Library extends PhoneLibrary {
  List<PhonePhoto> items = [];
  @override
  Future<bool> access({bool ask = false}) async => true;
  @override
  Future<List<PhonePhoto>> page(bool video, String? album, PhonePhoto? last, int limit) async => last != null ? [] : [for (final p in items) if (p.video == video) p];
  @override
  Future<Uint8List?> thumbnail(String asset, bool video) async => null;
}

class _Copies extends PhoneCopies {
  Map<String, PhotoReceipt> found = {};
  @override
  Future<Map<String, PhotoReceipt>> receipts(Map<String, PhotoReceipt> recent, {bool keepTrashed = false}) async => {...found};
  @override
  Future<Map<String, String>> assets() async => const {};
  @override
  Future<Set<String>> gone() async => const {};
}

String _sum(String s) => s.codeUnits.map((c) => c.toRadixString(16)).join().padLeft(64, '0');

void main() {
  late _Library phone;
  late List<List<String>> removed;
  var holds = true; // the server has the same file
  final api = Api('https://k', token: 't', client: MockClient((r) async {
    final items = (jsonDecode(r.body) as Map)['items'] as List;
    return http.Response(jsonEncode({'items': [for (final i in items) {'id': (i as Map)['id'], 'state': holds && i['sha256'] == _sum((i['id'] as String).substring(2)) ? 'same' : 'other'}]}), 200);
  }));

  setUp(() {
    SharedPreferences.setMockInitialValues({});
    holds = true;
    removed = [];
    phone = _Library()..items = [_item('small', 10), _item('film', 5 << 20, video: true), _item('big', 3 << 20), _item('alone', 2 << 20)];
    PhoneLibrary.instance = phone;
    PhoneCopies.instance = _Copies()..found = {'n-film': (asset: 'film', size: 5 << 20), 'n-big': (asset: 'big', size: 3 << 20)};
    PhoneDelete.instance = PhoneDelete()
      ..sdk = (() async => 33)
      ..read = ((asset) async => (sha256: _sum(asset), size: phone.items.firstWhere((p) => p.asset == asset).size))
      ..release = (() async {})
      ..present = ((assets) async => {for (final p in phone.items) if (assets.contains(p.asset)) p.asset: p.size})
      ..remove = ((assets, _) async {
        removed.add([...assets]..sort());
        phone.items.removeWhere((p) => assets.contains(p.asset));
        return assets.length;
      });
  });
  tearDown(() {
    PhoneLibrary.instance = PhoneLibrary();
    PhoneCopies.instance = PhoneCopies();
    PhoneDelete.instance = PhoneDelete();
  });

  Future<void> open(WidgetTester tester) async {
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: PhoneLargestScreen(api: api)));
    await tester.pumpAndSettle();
  }

  List<String> order(WidgetTester tester) => [for (final t in tester.widgetList<ListTile>(find.byType(ListTile))) (t.key! as ValueKey<String>).value];

  testWidgets('the largest first, each with whether KeptBox has it', (tester) async {
    await open(tester);
    expect(order(tester), ['film', 'big', 'alone', 'small']);
    expect((find.text('Also in KeptBox').evaluate().length, find.text('Only on this phone').evaluate().length), (2, 2));
    expect(find.byKey(const ValueKey('phone-largest-delete')), findsNothing);
  });

  testWidgets('those KeptBox has go from the phone; what is only here is said first', (tester) async {
    await open(tester);
    await tester.tap(find.byKey(const ValueKey('film')));
    await tester.pump();
    await tester.tap(find.byKey(const ValueKey('phone-largest-delete')));
    await tester.pumpAndSettle();
    expect(removed, [['film']]);
    expect(order(tester), ['big', 'alone', 'small']);

    await tester.tap(find.byKey(const ValueKey('alone')));
    await tester.tap(find.byKey(const ValueKey('big')));
    await tester.pump();
    await tester.tap(find.byKey(const ValueKey('phone-largest-delete')));
    await tester.pumpAndSettle();
    expect(find.text('One of these is only on this phone'), findsOneWidget);
    await tester.tap(find.text('Cancel'));
    await tester.pumpAndSettle();
    expect(removed, hasLength(1));
    await tester.tap(find.byKey(const ValueKey('phone-largest-delete')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Delete'));
    await tester.pumpAndSettle();
    expect(removed.last, ['alone', 'big']);
    await tester.pump(const Duration(seconds: 6));
  });

  testWidgets('one that KeptBox does not surely hold goes only after that is said, though a note says it was sent', (tester) async {
    holds = false;
    await open(tester);
    Future<void> ask() async {
      await tester.tap(find.byKey(const ValueKey('phone-largest-delete')));
      await tester.pumpAndSettle();
      expect(find.text('KeptBox has no identical copy of this one'), findsOneWidget);
    }

    await tester.tap(find.byKey(const ValueKey('film')));
    await tester.pump();
    await ask();
    expect(find.text('Keep it'), findsNothing, reason: 'there is nothing else to delete');
    await tester.tap(find.text('Cancel'));
    await tester.pumpAndSettle();
    expect(removed, isEmpty);
    await ask();
    await tester.tap(find.text('Delete anyway'));
    await tester.pumpAndSettle();
    expect(removed, [['film']]);
    await tester.pump(const Duration(seconds: 6));
  });
}
