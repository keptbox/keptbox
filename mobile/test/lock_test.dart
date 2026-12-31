import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/backup_log.dart';
import 'package:keptbox/connection.dart' show Connection;
import 'package:keptbox/backup_monitor.dart';
import 'package:keptbox/audio.dart';
import 'package:keptbox/disks.dart';
import 'package:keptbox/favorites.dart';
import 'package:keptbox/locked_phone.dart';
import 'package:keptbox/main.dart';
import 'package:keptbox/media_exclusions.dart';
import 'package:keptbox/offline.dart';
import 'package:keptbox/screens/login.dart';
import 'package:keptbox/screens/backup.dart';
import 'package:keptbox/screens/new_text.dart';
import 'package:keptbox/phone.dart';
import 'package:keptbox/phone_copies.dart';
import 'package:keptbox/phone_question.dart';
import 'package:keptbox/screens/files.dart';
import 'package:keptbox/screens/phone_files.dart';
import 'package:keptbox/share_in.dart' show platform;
import 'package:keptbox/screens/photos.dart' show PhotosScreen;
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/screens/transfers_screen.dart';
import 'package:keptbox/session.dart';
import 'package:keptbox/transfers.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart' show navigator;
import 'package:shared_preferences/shared_preferences.dart';

class _Session extends Session {
  _Session(this.api);
  final Api api;
  @override
  Future<Api?> restore() async => api;
  @override
  Future<void> clear() async => cleared = true;
  bool cleared = false;
}

const channel = MethodChannel('keptbox/platform');

void main() {
  var asked = 0;
  bool? passes = false; // null: the phone could not ask
  Completer<void>? thinking; // the question stands until then
  late List<Uri> requests;
  late List<Object?> hidden; // what was said of the list of recent apps
  late _Session session;
  Map<String, Object?>? shortcut, shared;

  Completer<void>? slow; // the server answers who this is only then

  Future<void> start(WidgetTester tester, {bool lock = true, int status = 200, bool known = false}) async {
    final files = Directory.systemTemp.createTempSync('lock'); // the phone's own, of this test alone
    LockedPhone.instance = LockedPhone()..place = () async => files;
    addTearDown(() => files.deleteSync(recursive: true));
    passes = false;
    thinking = null;
    requests = [];
    hidden = [];
    asked = 0;
    shortcut = shared = null;
    SharedPreferences.setMockInitialValues({'app-lock': lock, if (known) 'me-remembered': jsonEncode(Me('robin', 'root', 3))});
    tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(channel, (c) async {
      switch (c.method) {
        case 'askIdentity':
          asked++;
          await thinking?.future;
          return passes;
        case 'hideInRecents':
          hidden.add(c.arguments);
        case 'takeOpenNode':
          final s = shortcut;
          shortcut = null;
          return s;
        case 'takeShared':
          final s = shared;
          shared = null;
          return s;
      }
      return null;
    });
    addTearDown(() => tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(channel, null));
    const line = MethodChannel('dev.fluttercommunity.plus/connectivity');
    tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(line, (_) async => ['mobile']);
    addTearDown(() => tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(line, null));
    const changes = EventChannel('dev.fluttercommunity.plus/connectivity_status');
    tester.binding.defaultBinaryMessenger.setMockStreamHandler(changes, MockStreamHandler.inline(onListen: (_, _) {}));
    addTearDown(() => tester.binding.defaultBinaryMessenger.setMockStreamHandler(changes, null));
    final api = Api('https://box.example.org', token: 't', client: MockClient((r) async {
      requests.add(r.url);
      if (r.url.path.endsWith('/me')) {
        await slow?.future;
        return status == 200
            ? http.Response(jsonEncode({'user': {'username': 'robin', 'is_admin': false}, 'root_id': 'root', 'used_bytes': 5}), 200)
            : http.Response(jsonEncode({'error': {'code': status == 401 ? 'unauthenticated' : 'disk_away', 'message': 'The disk is not connected'}}), status);
      }
      return http.Response('{"error":{"code":"not_found","message":"no"}}', 404);
    }));
    // The addresses are asked over a line of their own, which a test refuses, in real time.
    await tester.runAsync(() async {
      await tester.pumpWidget(KeptBoxApp(session: session = _Session(api)));
      await Future<void>.delayed(const Duration(milliseconds: 300));
    });
    await settle(tester);
  }

  Future<void> tell(WidgetTester tester, String method) async {
    // Not waited for: the answer comes when the page it opened is closed.
    unawaited(tester.binding.defaultBinaryMessenger.handlePlatformMessage(channel.name, channel.codec.encodeMethodCall(MethodCall(method)), (_) {}));
    await settle(tester);
  }

  // Every start shows who is remembered, and then what the server says. The pages held on to what was made for the first,
  // while “Show in Photos” and the album of the song that plays spoke to the second: nothing happened (2026-12-26).
  testWidgets('what the server says after the start is the same account to every page', (tester) async {
    slow = Completer();
    addTearDown(() => slow = null);
    await start(tester, lock: false, known: true);
    expect(find.byType(Shell), findsOneWidget, reason: 'who is remembered, before the server answers');
    final first = tester.widget<Shell>(find.byType(Shell)).app;
    await tester.runAsync(() async {
      slow!.complete();
      await Future<void>.delayed(const Duration(milliseconds: 100));
    });
    await settle(tester);
    final now = App.current!;
    expect(identical(now, first), true);
    expect(now.me.usedBytes, 5, reason: 'and what the server says is known');
    expect(now.show, isNotNull);
    expect(find.byType(PhotosScreen), findsNothing);
    now.photo.value = Node('p', 'beach.jpg', false, 5, 'image/jpeg', 1, 10);
    await settle(tester);
    expect(find.byType(PhotosScreen), findsOneWidget);
    await close(tester);
  });

  // Out of reach for a moment the server answers late: by then that person may have signed out, and somebody else be here.
  testWidgets('who signed out does not come back with a late answer of the server', (tester) async {
    slow = Completer();
    addTearDown(() => slow = null);
    await start(tester, lock: false, known: true);
    expect(find.byType(Shell), findsOneWidget);
    App.current!.signOut().ignore();
    for (var i = 0; i < 100 && find.byType(LoginScreen).evaluate().isEmpty; i++) {
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 50)));
      await tester.pump(const Duration(milliseconds: 100));
    }
    expect(find.byType(LoginScreen), findsOneWidget);
    expect(App.current, isNull);
    await tester.runAsync(() async {
      slow!.complete();
      await Future<void>.delayed(const Duration(milliseconds: 100));
    });
    await settle(tester);
    expect(find.byType(LoginScreen), findsOneWidget);
    expect(find.byType(Shell), findsNothing);
    expect(await rememberedMe(), isNull);
    await close(tester);
  });

  // A page opened over the tabs, as from a notification, stayed there when the server said that the sign-in had ended.
  testWidgets('a sign-in that ended takes its open pages along', (tester) async {
    slow = Completer();
    addTearDown(() => slow = null);
    await start(tester, lock: false, known: true, status: 401);
    navigator.currentState!.push(MaterialPageRoute<void>(builder: (_) => const Scaffold(body: Text('my papers')))).ignore();
    await settle(tester);
    expect(find.text('my papers'), findsOneWidget);
    await tester.runAsync(() async {
      slow!.complete();
      await Future<void>.delayed(const Duration(milliseconds: 100));
    });
    await settle(tester);
    expect(session.cleared, isTrue);
    expect(find.text('my papers'), findsNothing);
    expect(find.byType(LoginScreen), findsOneWidget);
    expect(App.current, isNull);
    await close(tester);
  });

  // Out of reach at first and there again later, the way to the server may be another one: the tabs go over to it.
  testWidgets('the tabs listen to the account they are given now', (tester) async {
    final api = Api('https://k', token: 't', client: MockClient((_) async => http.Response('{"error":{"code":"not_found","message":"no"}}', 404)));
    App account() => App(api: api, me: Me('robin', 'root', 1 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
    final before = account(), now = account();
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Shell(app: before)));
    await settle(tester);
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Shell(app: now)));
    await settle(tester);
    expect((before.show, now.show != null), (null, true));
    now.photo.value = Node('p', 'beach.jpg', false, 5, 'image/jpeg', 1, 10);
    await settle(tester);
    expect(find.byType(PhotosScreen), findsOneWidget);
    await close(tester);
  });

  testWidgets('without the lock the app opens, and nothing is asked', (tester) async {
    await start(tester, lock: false);
    expect((find.byType(Shell).evaluate().length, asked), (1, 0));
    expect(find.text('Unlock'), findsNothing);
    await close(tester);
  });

  testWidgets('locked, the app is not there until the person passes', (tester) async {
    await start(tester);
    expect((find.text('Unlock').evaluate().length, find.byType(Shell).evaluate().length, asked), (1, 0, 1));
    passes = true;
    await tester.tap(find.text('Unlock'));
    await settle(tester);
    expect((find.text('Unlock').evaluate().length, find.byType(Shell).evaluate().length, asked), (0, 1, 2));
    await close(tester);
  });

  // Android drops a question asked while the app is on its way out, and answers nothing (the review before
  // the release, 12 #4): that is not "passed", and not a "no" that waits for a press either.
  testWidgets('a question the phone could not ask is asked again once the app is back', (tester) async {
    await start(tester);
    passes = null;
    await tester.tap(find.text('Unlock'));
    await settle(tester);
    expect((asked, find.byType(Shell).evaluate().length), (2, 0));
    passes = true;
    go(tester, AppLifecycleState.paused);
    go(tester, AppLifecycleState.resumed);
    await settle(tester);
    expect((asked, find.byType(Shell).evaluate().length), (3, 1));
    await close(tester);
  });

  // The owner, 2026-12-29: the question went away without a word, the button stayed off, and only closing the app helped.
  testWidgets('a question that went away without an answer: the button asks once more, and only that one counts', (tester) async {
    await start(tester);
    final first = thinking = Completer();
    await tester.tap(find.text('Unlock'));
    await tester.pump();
    TextButton button() => tester.widget(find.widgetWithText(TextButton, 'Unlock'));
    go(tester, AppLifecycleState.inactive); // the question stands before the app
    await tester.pump(questionPatience * 3);
    expect(button().onPressed, isNull);
    go(tester, AppLifecycleState.resumed);
    await tester.pump(questionPatience ~/ 2);
    expect(button().onPressed, isNull, reason: 'the answer may be on its way');
    await tester.pump(questionPatience);
    expect(button().onPressed, isNotNull);
    final second = thinking = Completer();
    await tester.tap(find.text('Unlock'));
    await tester.pump();
    expect(asked, 3);
    passes = false;
    first.complete(); // the one before ends now
    await settle(tester);
    expect((button().onPressed, find.byType(Shell).evaluate().length), (null, 0), reason: 'the new one is still on the screen');
    passes = true;
    second.complete();
    thinking = null;
    await settle(tester);
    expect(find.byType(Shell), findsOneWidget);
    await close(tester);
  });

  // Dropped by the phone, it never stood before the app: nothing came back, as nothing had gone.
  testWidgets('a question that never came up: the button asks once more', (tester) async {
    await start(tester);
    final lost = thinking = Completer();
    await tester.tap(find.text('Unlock'));
    await tester.pump(questionPatience);
    TextButton button() => tester.widget(find.widgetWithText(TextButton, 'Unlock'));
    expect(button().onPressed, isNull, reason: 'a slow phone may still bring it');
    await tester.pump(questionPatience * 1.5);
    expect(button().onPressed, isNotNull);
    thinking = null;
    passes = true;
    await tester.tap(find.text('Unlock'));
    await settle(tester);
    expect(find.byType(Shell), findsOneWidget);
    lost.complete();
    await close(tester);
  });

  testWidgets('a late answer counts when nothing else was asked meanwhile', (tester) async {
    await start(tester);
    final one = thinking = Completer();
    passes = true;
    await tester.tap(find.text('Unlock'));
    await tester.pump();
    go(tester, AppLifecycleState.inactive);
    go(tester, AppLifecycleState.resumed);
    await tester.pump(questionPatience * 2);
    one.complete();
    thinking = null;
    await settle(tester);
    expect(find.byType(Shell), findsOneWidget);
    await close(tester);
  });

  testWidgets('passed, and gone before the answer came: away counts from then', (tester) async {
    AppLock.grace = const Duration(milliseconds: 50);
    addTearDown(() => AppLock.grace = const Duration(minutes: 1));
    await start(tester);
    passes = true;
    thinking = Completer();
    await tester.tap(find.text('Unlock'));
    await tester.pump();
    go(tester, AppLifecycleState.paused);
    thinking!.complete();
    thinking = null;
    await settle(tester);
    expect(AppLock.unlocked.value, isFalse, reason: 'passed, and not here');
    await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 60)));
    passes = false;
    go(tester, AppLifecycleState.resumed);
    await settle(tester);
    expect((asked, find.byType(Shell).evaluate().length), (3, 0));
    await close(tester);
  });

  testWidgets('closed while a transfer keeps the app going, it asks again however soon it is opened', (tester) async {
    await start(tester);
    passes = true;
    await tester.tap(find.text('Unlock'));
    await settle(tester);
    expect(find.text('Unlock'), findsNothing);
    passes = false;
    go(tester, AppLifecycleState.paused);
    go(tester, AppLifecycleState.detached);
    go(tester, AppLifecycleState.resumed);
    await settle(tester);
    expect(find.text('Unlock'), findsOneWidget);
    await close(tester);
  });

  testWidgets('what is sent while the app is away waits for the lock, not only behind it', (tester) async {
    AppLock.grace = const Duration(milliseconds: 50);
    addTearDown(() => AppLock.grace = const Duration(minutes: 1));
    await start(tester);
    passes = true;
    await tester.tap(find.text('Unlock'));
    await settle(tester);
    passes = false;
    go(tester, AppLifecycleState.paused);
    await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 60)));
    // A file's shortcut: a song would play, a film would begin.
    requests.clear();
    shortcut = {'id': 'song1', 'name': 'a.mp3', 'dir': false};
    await tell(tester, 'openNode');
    go(tester, AppLifecycleState.resumed);
    await settle(tester);
    expect(find.text('Unlock'), findsOneWidget);
    expect(requests.where((u) => u.path.contains('song1')), isEmpty, reason: 'not even looked for');
    passes = true;
    await tester.tap(find.text('Unlock'));
    await settle(tester);
    expect(requests.where((u) => u.path.endsWith('/nodes/song1')), isNotEmpty);
    await close(tester);
  });

  testWidgets('a shortcut of another app\'s making reaches no other address', (tester) async {
    await start(tester, lock: false);
    requests.clear();
    for (final id in ['../me/sessions', 'a?b=1', 'a/b', '']) {
      shortcut = {'id': id, 'name': null, 'dir': null};
      await tell(tester, 'openNode');
      shortcut = {'id': id, 'name': 'Tax', 'dir': true};
      await tell(tester, 'openNode');
    }
    expect(requests.where((u) => u.path.contains('sessions') || u.hasQuery && u.query == 'b=1' || u.path.contains('a/b')), isEmpty);
    expect(find.byType(FilesScreen), findsNothing);
    await close(tester);
  });

  testWidgets('with the lock on, the list of recent apps does not show what was open', (tester) async {
    await start(tester);
    expect(hidden, isNotEmpty);
    expect(hidden.toSet(), {true});
    await close(tester);
    await start(tester, lock: false);
    expect(hidden.toSet(), {false});
    await close(tester);
  });

  // "Sign out" where the server is away left the account's files on the phone (the review, 12 #7).
  testWidgets('signing out with the server away forgets as much as at any other time', (tester) async {
    await start(tester, lock: false, status: 503);
    final prefs = await SharedPreferences.getInstance();
    await prefs.setStringList('camera-sent', ['1']);
    await prefs.setString('share-last-folder', '{"id":"f","path":"Private"}');
    Favorites.instance.toggle(session.api, Node('f1', 'a', false, 1, null, 1, 1)).ignore();
    const draftKey = 'text-draft:root:folder:root';
    await prefs.setString(draftKey, '{"name":"unfinished.md","words":"private note"}');
    await tester.tap(find.text('Sign out'));
    await settle(tester);
    final confirm = find.widgetWithText(AlertDialog, 'You have unsaved text. Sign out and delete it?');
    expect(confirm, findsOneWidget);
    await tester.tap(find.descendant(of: confirm, matching: find.text('Cancel')));
    await settle(tester);
    expect(session.cleared, isFalse);
    expect(prefs.getString(draftKey), isNotNull);
    await tester.tap(find.text('Sign out'));
    await settle(tester);
    await tester.tap(find.descendant(of: confirm, matching: find.text('Sign out')));
    // Part of it is done in real time, as files are.
    for (var i = 0; i < 100 && find.byType(LoginScreen).evaluate().isEmpty; i++) {
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 100)));
      await tester.pump(const Duration(milliseconds: 100));
    }
    expect(find.byType(LoginScreen), findsOneWidget);
    expect(session.cleared, isTrue);
    expect(prefs.getString(draftKey), isNull);
    expect((prefs.getStringList('camera-sent'), prefs.getString('share-last-folder')), (null, null));
    expect(requests.where((u) => u.path.endsWith('/auth/logout')), isNotEmpty, reason: 'the server is told, if it can be');
    await close(tester);
  });

  testWidgets('what the locked folder has on this phone alone is said before signing out, and stays there', (tester) async {
    await start(tester, lock: false, status: 503);
    final dir = await LockedPhone.instance.place();
    await rememberMe(Me('robin', 'root')); // from before the server was away
    final c = await tester.runAsync(() => LockedPhone.instance.put('robin', File('${dir.path}/f')..writeAsBytesSync([1]), name: 'f.jpg', mime: 'image/jpeg', mtime: 1, asset: '1', dest: 'Camera', video: false));
    Future<void> until(Finder what) async {
      for (var i = 0; i < 100 && what.evaluate().isEmpty; i++) {
        await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 20)));
        await tester.pump(const Duration(milliseconds: 100));
      }
    }

    final asks = find.widgetWithText(AlertDialog, 'One item in the locked folder is only on this phone');
    await tester.tap(find.text('Sign out'));
    await until(asks);
    await tester.tap(find.descendant(of: asks, matching: find.text('Cancel')));
    await settle(tester);
    expect(session.cleared, isFalse);
    await tester.tap(find.text('Sign out'));
    await until(asks);
    await tester.tap(find.descendant(of: asks, matching: find.text('Sign out')));
    await until(find.byType(LoginScreen));
    expect((session.cleared, c!.file.existsSync()), (true, true));
    await close(tester);
  });

  // The server had died: "Sign out", to sign in at the new one, threw away the last copies without a word.
  testWidgets('what is kept on this phone is said before signing out while the server is away', (tester) async {
    await start(tester, lock: false, status: 503);
    Offline.instance.roots.add(OfflineRoot('k', 'plan.txt', false));
    Offline.instance.files['k'] = OfflineFile('k', 'plan.txt', 1, 4, 'text/plain', 'k-plan.txt', {'k'});
    addTearDown(() {
      Offline.instance.roots.clear();
      Offline.instance.files.clear();
    });
    Future<void> until(Finder what) async {
      for (var i = 0; i < 100 && what.evaluate().isEmpty; i++) {
        await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 20)));
        await tester.pump(const Duration(milliseconds: 100));
      }
    }

    final asks = find.widgetWithText(AlertDialog, 'One file kept on this phone may be the last copy');
    await tester.tap(find.text('Sign out'));
    await until(asks);
    await tester.tap(find.descendant(of: asks, matching: find.text('Cancel')));
    await settle(tester);
    expect((session.cleared, Offline.instance.files.length), (false, 1));
    await tester.tap(find.text('Sign out'));
    await until(asks);
    await tester.tap(find.descendant(of: asks, matching: find.text('Sign out')));
    await until(find.byType(LoginScreen));
    expect((session.cleared, Offline.instance.files.length), (true, 0));
    await close(tester);
  });

  testWidgets('a tap on a notification opens nothing over the lock, and it waits behind it', (tester) async {
    await start(tester);
    openNotified('transfers');
    await settle(tester);
    expect(find.byType(TransfersScreen), findsNothing);
    passes = true;
    await tester.tap(find.text('Unlock'));
    await settle(tester);
    expect(find.byType(TransfersScreen), findsOneWidget);
    await close(tester);
  });

  testWidgets('what a long press on the icon offers: a new text, search, uploading; and the Backup page from the tile', (tester) async {
    await start(tester, lock: false);
    for (final (what, seen) in [('text', find.byType(NewTextScreen)), ('search', find.byType(TextField)), ('upload', find.byType(AddSheet)), ('backup', find.byType(BackupScreen))]) {
      final before = seen.evaluate().length;
      shortcut = {'do': what};
      await tell(tester, 'openNode');
      expect(seen.evaluate().length, greaterThan(before), reason: what);
      navigator.currentState!.pop();
      await settle(tester);
    }
    shortcut = {'do': 'delete everything'};
    await tell(tester, 'openNode');
    expect(find.byType(Shell), findsOneWidget);
    await close(tester);
  });

  testWidgets('and none of it over the lock', (tester) async {
    await start(tester);
    shortcut = {'do': 'text'};
    await tell(tester, 'openNode');
    expect(find.byType(NewTextScreen), findsNothing);
    passes = true;
    await tester.tap(find.text('Unlock'));
    await settle(tester);
    expect(find.byType(NewTextScreen), findsOneWidget, reason: 'it waited');
    await close(tester);
  });

  testWidgets('a shortcut on the home screen opens nothing over the lock', (tester) async {
    await start(tester);
    shortcut = {'id': 'f1', 'name': 'Tax', 'dir': true};
    await tell(tester, 'openNode');
    expect((find.text('Tax').evaluate().length, find.byType(FilesScreen).evaluate().length), (0, 0));
    passes = true;
    await tester.tap(find.text('Unlock'));
    await settle(tester);
    expect(find.byType(FilesScreen), findsOneWidget, reason: 'it waited');
    await close(tester);
  });

  testWidgets('a file sent from another app asks nothing over the lock', (tester) async {
    await start(tester);
    shared = {'files': [{'uri': 'content://other.app/f', 'name': 'a.txt', 'size': 3, 'mtime': null}], 'text': false, 'refused': 0};
    await tell(tester, 'shared');
    expect(find.text('a.txt'), findsNothing);
    expect(find.text('Unlock'), findsOneWidget);
    passes = true;
    await tester.tap(find.text('Unlock'));
    await settle(tester);
    expect(find.text('a.txt'), findsOneWidget, reason: 'it waited');
    await close(tester);
  });

  testWidgets('with the server\'s disk away the files on the phone are behind the lock too', (tester) async {
    await start(tester, status: 503);
    expect(find.text('Unlock'), findsOneWidget);
    expect((find.text('On this phone').evaluate().length, find.byType(SavedScreen).evaluate().length), (0, 0));
    passes = true;
    await tester.tap(find.text('Unlock'));
    await settle(tester);
    expect(find.text('On this phone'), findsOneWidget);
    await close(tester);
  });

  // With a film in its small window the app is never in the background, only not quite there.
  for (final away in [AppLifecycleState.paused, AppLifecycleState.inactive]) {
    testWidgets('away for a while ($away), it asks again; a moment away, it does not', (tester) async {
      AppLock.grace = const Duration(milliseconds: 50);
      addTearDown(() => AppLock.grace = const Duration(minutes: 1));
      await start(tester);
      passes = true;
      await tester.tap(find.text('Unlock'));
      await settle(tester);
      passes = false;
      final shell = tester.state(find.byType(Shell));
      final before = asked;
      go(tester, away);
      go(tester, AppLifecycleState.resumed);
      await settle(tester);
      expect((asked, find.text('Unlock').evaluate().length), (before, 0));

      go(tester, away);
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 60)));
      go(tester, AppLifecycleState.resumed);
      await settle(tester);
      expect((asked, find.text('Unlock').evaluate().length, find.byType(Shell).evaluate().length), (before + 1, 1, 0));
      passes = true;
      await tester.tap(find.text('Unlock'));
      await settle(tester);
      expect(tester.state(find.byType(Shell)), same(shell), reason: 'what was open goes on as it was');
      await close(tester);
    });
  }

  test('signing out leaves nothing that names the account\'s files', () async {
    TestWidgetsFlutterBinding.ensureInitialized();
    final dir = await Directory.systemTemp.createTemp('left');
    addTearDown(() => dir.delete(recursive: true));
    BackupLog.place = () async => dir;
    PhoneCopies.instance = PhoneCopies()..place = () async => dir;
    SharedPreferences.setMockInitialValues({
      'saved-files': ['{"n":"Report.pdf","s":10,"m":null,"a":"content://media/external/downloads/1","w":1}'],
      'share-last-folder': '{"id":"folder-of-alice","path":"Private"}',
    });
    await BackupLog.error('a transfer', 'x /storage/emulated/0/Signal/signal-2026-12-01.backup');
    await File('${dir.path}/phone-copies.json').writeAsString('{"n1":"asset"}');
    expect(await PhoneCopies.instance.knownAsset('n1'), 'asset');
    // And what the app holds in memory, which goes on running.
    final server = Api('https://box.example.org', token: 't', client: MockClient((r) async => http.Response(switch (r.url.path.split('/').last) {
          'disks' => '{"items":[{"node_id":"d1","name":"Big"}]}',
          'favorite' => '{}',
          _ => '{"items":[{"id":"x1","name":"Hidden","kind":"dir"}]}',
        }, 200)));
    await Disks.instance.load(server);
    await Disks.instance.choose('d1');
    await MediaExclusions.instance.load(server);
    await Favorites.instance.toggle(server, Node('n1', 'a', false, 1, null, 1, 1));
    expect(Disks.instance.current, 'd1');
    expect(MediaExclusions.instance.ids, {'x1'});
    expect(Favorites.instance.of(Node('n1', 'a', false, 1, null, 1, 1)), isTrue);
    Music.instance
      ..queue = [Node('s1', 'Song.mp3', false, 1, null, 1, 1)]
      ..api = server;
    final asked = <String>[];
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(platform, (call) async {
      asked.add('${call.method} ${call.arguments}');
      return null;
    });
    addTearDown(() => TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(platform, null));
    await forgetPhone();
    expect(asked, contains('namelessShortcuts null'), reason: 'the names on the phone\'s home screen');
    expect(await SavedFiles.all(), isEmpty);
    expect((await SharedPreferences.getInstance()).getString('share-last-folder'), isNull);
    expect(await BackupLog.read(), isEmpty);
    expect(await PhoneCopies.instance.knownAsset('n1'), isNull);
    expect([MediaExclusions.instance.ids, Disks.instance.current, Music.instance.api], [null, null, null]);
    expect(Disks.instance.list, isEmpty);
    expect(Music.instance.queue, isEmpty);
    expect((await SharedPreferences.getInstance()).getString('current-disk'), isNull);
    expect(Favorites.instance.of(Node('n1', 'a', false, 1, null, 1, 1)), isFalse);
    expect(dir.listSync(), isEmpty);
  });

  test('the log does not say where the server is', () async {
    final dir = await Directory.systemTemp.createTemp('log');
    addTearDown(() => dir.delete(recursive: true));
    BackupLog.place = () async => dir;
    final to = Uri.parse('https://box.example.org:8443/api/v1/nodes/1/content?download=1');
    await BackupLog.error('a transfer', http.ClientException('no answer in time', to));
    await BackupLog.error('a transfer', http.ClientException("SocketException: Failed host lookup: 'box.example.org' (OS Error: No address associated with hostname, errno = 7)", to));
    await BackupLog.error('a transfer', SocketException('Connection refused', osError: const OSError('Connection refused', 111), address: InternetAddress('203.0.113.7'), port: 8443));
    await BackupLog.add('java.net.UnknownHostException: Unable to resolve host "box.example.org": No address associated with hostname');
    await BackupLog.add('java.net.ConnectException: Failed to connect to box.example.org/203.0.113.7:8443');
    final all = await BackupLog.read();
    expect(all, isNot(contains('example.org')));
    expect(all, isNot(contains('203.0.113.7')));
    expect(all, contains('/api/v1/nodes/1/content'), reason: 'what was asked is still there');
    expect(all, contains('Connection refused'));
  });

  /// A log is pasted where everybody can read it. Whoever knows the server from elsewhere would have the shared files with that, and
  /// a film of the vault is played from an address with its name.
  test('the log gives no link away, and nothing of the vault', () async {
    final dir = await Directory.systemTemp.createTemp('log');
    addTearDown(() => dir.delete(recursive: true));
    BackupLog.place = () async => dir;
    await BackupLog.error('a transfer', http.ClientException('no answer in time', Uri.parse('https://box.example.org/api/v1/public/Zq7-secret_Link/nodes/n1/content?download=1')));
    await BackupLog.add('opened https://box.example.org:8443/s/Zq7-secret_Link');
    await BackupLog.add('opened https://[2001:db8::5]:8443/s/Zq7-secret_Link?x=1');
    await BackupLog.add('ExoPlaybackException: Unable to connect to http://127.0.0.1:41234/f00dcafe/Divorce%20papers.mp4, code 2');
    final all = await BackupLog.read();
    expect(all, isNot(contains('secret_Link')));
    expect(all, isNot(contains('Divorce')));
    expect(all, isNot(contains('f00dcafe')));
    expect(all, contains('/api/v1/public/…/nodes/n1/content'), reason: 'what was asked is still there');
    expect(all, allOf(contains('ExoPlaybackException'), contains('code 2')));
  });
}

void go(WidgetTester tester, AppLifecycleState to) {
  if (to == AppLifecycleState.paused) {
    tester.binding
      ..handleAppLifecycleStateChanged(AppLifecycleState.inactive)
      ..handleAppLifecycleStateChanged(AppLifecycleState.hidden);
  }
  if (to == AppLifecycleState.resumed && tester.binding.lifecycleState == AppLifecycleState.paused) {
    tester.binding
      ..handleAppLifecycleStateChanged(AppLifecycleState.hidden)
      ..handleAppLifecycleStateChanged(AppLifecycleState.inactive);
  }
  tester.binding.handleAppLifecycleStateChanged(to);
}

/// The app asks for things with timers of its own, so it never quite settles.
Future<void> settle(WidgetTester tester) async {
  for (var i = 0; i < 12; i++) {
    await tester.pump(const Duration(milliseconds: 100));
  }
}

Future<void> close(WidgetTester tester) async {
  await tester.pumpWidget(const SizedBox());
  BackupMonitor.instance.unwatch(); // Home's watch on the backup ends with the test
  await tester.pump(const Duration(seconds: 20));
}
