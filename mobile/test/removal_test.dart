import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:cryptography/dart.dart' show DartSha256;
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/connection.dart';
import 'package:keptbox/locked_phone.dart';
import 'package:keptbox/offline.dart';
import 'package:keptbox/phone_delete.dart';
import 'package:keptbox/screens/locked.dart';
import 'package:keptbox/screens/removal.dart';
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/text_drafts.dart';
import 'package:keptbox/transfers.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart';
import 'package:shared_preferences/shared_preferences.dart';

String sumOf(List<int> b) => [for (final x in const DartSha256().hashSync(b).bytes) x.toRadixString(16).padLeft(2, '0')].join();

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  const channel = MethodChannel('keptbox/platform');
  late Directory dir;
  late bool passes, hasLock;
  final called = <String>[];
  final gallery = <String, List<int>>{};

  setUp(() {
    dir = Directory.systemTemp.createTempSync('removal');
    SharedPreferences.setMockInitialValues({});
    LockedPhone.instance = LockedPhone()
      ..place = (() async => dir)
      ..keepOutOfBackup = ((_) async {});
    passes = hasLock = true;
    called.clear();
    gallery.clear();
    Transfers.instance.items.clear();
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(channel, (c) async {
      called.add(c.method);
      return switch (c.method) { 'askIdentity' => passes, 'hasScreenLock' => hasLock, _ => null };
    });
    final into = intoGallery, onDisk = galleryOnDisk, delete = PhoneDelete.instance;
    addTearDown(() {
      intoGallery = into;
      galleryOnDisk = onDisk;
      PhoneDelete.instance = delete;
    });
    galleryOnDisk = (_, {required video}) async => true;
    intoGallery = (c) async {
      gallery['new-${c.name}'] = c.file.readAsBytesSync();
      return 'new-${c.name}';
    };
    PhoneDelete.instance = PhoneDelete()..read = (a) async => gallery[a] == null ? null : (sha256: sumOf(gallery[a]!), size: gallery[a]!.length);
  });
  tearDown(() {
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(channel, null);
    dir.deleteSync(recursive: true);
  });

  Future<LockedCopy> put(WidgetTester tester, String name, {String account = 'ada', String? node}) async => (await tester.runAsync(() async {
        final bytes = utf8.encode(name);
        final c = await LockedPhone.instance.put(account, File('${dir.path}/from')..writeAsBytesSync(bytes),
            name: name, mime: 'image/jpeg', mtime: 1800000000000, asset: 'gone', dest: 'Camera', path: 'DCIM/', video: false);
        if (node != null) await LockedPhone.instance.note(c, node: (node,));
        return c;
      }))!;

  Future<void> settle(WidgetTester tester) async {
    for (var i = 0; i < 12; i++) {
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 15)));
      await tester.pump(const Duration(milliseconds: 60));
    }
  }

  // The disk is a real one, and slow while other tests run: waited for, not counted on.
  Future<void> until(WidgetTester tester, bool Function() there) async {
    for (var i = 0; i < 300 && !there(); i++) {
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 15)));
      await tester.pump(const Duration(milliseconds: 20));
    }
    await settle(tester); // and nothing more comes after it
  }

  Future<void> show(WidgetTester tester) async {
    final api = Api('https://k', token: 't', client: MockClient((r) async => throw http.ClientException('away')))..wait = (_) async {};
    final app = App(api: api, me: Me('Ada', 'ada', 0), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), scaffoldMessengerKey: messenger, home: RemovalScreen(app: app)));
    await until(tester, () => find.byType(CircularProgressIndicator).evaluate().isEmpty);
  }

  Finder key(String k) => find.byKey(ValueKey('removal-$k'));
  Future<int> left(WidgetTester tester) async => (await tester.runAsync(() => LockedPhone.instance.of('ada')))!.length;

  testWidgets('with nothing only in the app it says so, and opens the phone\'s page of it', (tester) async {
    await put(tester, 'both.jpg', node: 'n1'); // in KeptBox too
    await show(tester);
    expect(key('clear'), findsOneWidget);
    expect(key('locked'), findsNothing);
    await tester.tap(key('go'));
    expect(called, contains('openAppPage'));
  });

  testWidgets('kept files the server has no more stand in the way, and are a tap away', (tester) async {
    await tester.runAsync(() => Offline.instance.load(Directory('${dir.path}/offline')..createSync()));
    Offline.instance.roots.add(OfflineRoot('k', 'plan.txt', false, alone: true));
    Offline.instance.files['k'] = OfflineFile('k', 'plan.txt', 1, 4, 'text/plain', 'k-plan.txt', {'k'});
    addTearDown(() {
      Offline.instance.roots.clear();
      Offline.instance.files.clear();
    });
    await show(tester);
    expect(key('clear'), findsNothing);
    expect(find.text('One file kept on this phone may be the last copy'), findsOneWidget);
    await tester.tap(key('kept'));
    await settle(tester);
    expect(find.text('plan.txt'), findsOneWidget);
  });

  testWidgets('what is only here is counted, and stands in the way', (tester) async {
    await put(tester, 'a.jpg');
    await put(tester, 'b.jpg');
    await put(tester, 'both.jpg', node: 'n1');
    await show(tester);
    expect(find.textContaining('Locked folder: 2 only on this phone'), findsOneWidget);
    expect(key('clear'), findsNothing);
    expect(key('go'), findsNothing);
  });

  testWidgets('put back in the gallery, behind the phone\'s lock and with no server', (tester) async {
    await put(tester, 'a.jpg');
    await put(tester, 'b.jpg');
    await show(tester);

    passes = false;
    await tester.tap(key('gallery'));
    await settle(tester);
    expect(gallery, isEmpty, reason: 'not the owner of the phone');
    expect(await left(tester), 2);

    passes = true;
    hasLock = false;
    await tester.tap(key('gallery'));
    await settle(tester);
    expect(gallery, isEmpty, reason: 'no lock to ask');
    messenger.currentState!.clearSnackBars();

    hasLock = true;
    await tester.tap(key('gallery'));
    await until(tester, () => key('clear').evaluate().isNotEmpty);
    expect(gallery.keys, {'new-a.jpg', 'new-b.jpg'});
    expect(await left(tester), 0);
    expect(find.text('2 items are back in this phone\'s gallery'), findsOneWidget);
    await settle(tester);
    expect(key('clear'), findsOneWidget);
  });

  testWidgets('one the gallery did not take stays, and the app is not called safe to remove', (tester) async {
    await put(tester, 'a.jpg');
    await put(tester, 'b.jpg');
    final whole = intoGallery;
    intoGallery = (c) async {
      final id = await whole(c);
      if (c.name == 'b.jpg') gallery[id!] = [0]; // other bytes than were given
      return id;
    };
    await show(tester);
    await tester.tap(key('gallery'));
    await until(tester, () => find.textContaining('Locked folder: 1 only').evaluate().isNotEmpty);
    expect(gallery.keys, {'new-a.jpg', 'new-b.jpg'}, reason: 'both were tried');
    expect(await left(tester), 1);
    expect(find.textContaining('Locked folder: 1 only on this phone'), findsOneWidget);
    expect(key('clear'), findsNothing);
  });

  testWidgets('those of another account count too', (tester) async {
    await put(tester, 'a.jpg', account: 'bob/ü');
    await put(tester, 'b.jpg', account: 'bob/ü', node: 'n1');
    await show(tester);
    expect(find.textContaining('another account: 1 only'), findsOneWidget);
    expect(key('clear'), findsNothing);
  });

  testWidgets('what cannot be looked at is not called safe', (tester) async {
    LockedPhone.instance.place = () async => throw const FileSystemException('no');
    await show(tester);
    expect(key('clear'), findsNothing);
    expect(find.textContaining('Do not remove the app yet'), findsOneWidget);
    LockedPhone.instance.place = () async => dir;
    await tester.tap(find.text('Try again'));
    await until(tester, () => key('clear').evaluate().isNotEmpty);
    expect(key('clear'), findsOneWidget);
  });

  testWidgets('a text not saved and an upload not finished stand in the way', (tester) async {
    await tester.runAsync(() async {
      final prefs = await SharedPreferences.getInstance();
      await TextDraft('root', 'list.txt', 'milk', null, 1).keep(prefs, TextDraft.key('ada', 'root', null));
    });
    await show(tester);
    expect(key('text'), findsOneWidget);
    expect(find.text('list.txt'), findsOneWidget);
    expect(key('clear'), findsNothing);

    await tester.runAsync(() async => TextDraft.forgetAll(await SharedPreferences.getInstance()));
    final hold = Completer<void>();
    unawaited(Transfers.instance.queue([1, 2], 1, (_) => hold.future));
    await tester.pumpWidget(const SizedBox());
    await show(tester);
    expect(key('sending'), findsOneWidget);
    expect(key('clear'), findsNothing);
    hold.complete();
    await until(tester, () => key('clear').evaluate().isNotEmpty);
    expect(key('clear'), findsOneWidget);
  });
}
