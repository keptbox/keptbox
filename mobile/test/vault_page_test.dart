// The vault's page: My files' look with the vault's own pictures, the viewer every photo has, and no waiting for the
// server to delete or move (the owner, 2026-12-24).
import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/vault_key.dart';
import 'package:keptbox/phone_question.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/screens/file_sheet.dart' show SheetAction;
import 'package:keptbox/screens/files.dart' show FileCard, FileTile, PathBar;
import 'package:keptbox/screens/gallery.dart';
import 'package:keptbox/screens/vault.dart';
import 'package:keptbox/screens/viewer.dart';
import 'package:keptbox/share_in.dart' show platform;
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart' show SecretText;
import 'package:keptbox/vault.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:shared_preferences/shared_preferences.dart';

final _pixel = base64.decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==');

void main() {
  final fixture = jsonDecode(File('test/fixtures/vault/vault.json').readAsStringSync()) as Map<String, dynamic>;
  final header = Map<String, dynamic>.from(fixture['header'] as Map), recovery = fixture['recovery'] as String;
  late Directory dir;
  late Map<String, String> metas;
  late List<String> calls;
  late VaultKeys keys;
  late Map<String, List<int>> stored;
  Completer<void>? server; // what changes something waits for it
  String? refused, phones; // the header with a phone on its list
  var none = false, listless = false; // no vault yet; its list does not come
  var ways = <String>[]; // what happens to each write of the header in turn: 'cut' never leaves the phone, 'lost' arrives and is not answered
  var unread = false, writes = 0; // the header cannot be asked for; how many times it was written

  Future<void> has(String id, String name, String type, {String folder = '', int size = 7}) async => metas[id] = await sealMeta(keys, {'file_id': id, 'name': name, 'type': type, 'size': size, 'mtime': 1700000000000, 'folder': folder});

  Api api() => Api('https://k', token: 't', client: MockClient((r) async {
        final path = r.url.path.replaceFirst('/api/v1', '');
        if (r.method != 'GET') {
          calls.add('${r.method} $path');
          await server?.future;
        }
        if (path == '/me/vault' && r.method == 'PUT') {
          final way = ways.isEmpty ? 'ok' : ways.removeAt(0);
          if (way == 'cut') throw http.ClientException('the line went');
          phones = jsonDecode(r.body)['header'] as String;
          writes++;
          if (way == 'lost') throw http.ClientException('the line went');
        } else if (path == '/me/vault' && unread) {
          throw http.ClientException('the line went');
        }
        if (path == '/me/vault') return http.Response(jsonEncode({'header': phones ?? (none ? null : jsonEncode(header)), 'revision': phones == null && none ? 0 : 1 + writes}), 200);
        if (path == '/me/vault/items') {
          if (listless) throw http.ClientException('the line went');
          return http.Response(jsonEncode({'items': [for (final e in metas.entries) {'id': e.key, 'rev': 1, 'size': stored[e.key]?.length ?? 9, 'meta': e.value}]}), 200);
        }
        if (path.startsWith('/me/vault/items/')) {
          metas[path.split('/').last] = jsonDecode(r.body)['meta'] as String;
          return http.Response('', 204);
        }
        if (path == '/nodes/trash' || path == '/trash/purge') {
          final trash = path == '/nodes/trash', body = jsonDecode(r.body) as Map;
          final ids = [for (final x in body[trash ? 'items' : 'ids'] as List) trash ? '${(x as Map)['id']}' : '$x'];
          final went = [for (final id in ids) if (id != refused) id];
          went.forEach(metas.remove);
          return http.Response(jsonEncode({trash ? 'trashed' : 'purged': went, 'refused': [for (final id in ids) if (id == refused) {'id': id, 'code': 'stale', 'message': 'It changed'}]}), 200);
        }
        if (path.endsWith('/content') && stored[path.split('/')[2]] != null) return http.Response.bytes(stored[path.split('/')[2]]!, 200);
        return http.Response('', 404);
      }))
    ..wait = (_) async {};

  setUp(() async {
    FlutterSecureStorage.setMockInitialValues({});
    dir = await Directory.systemTemp.createTemp('vault-page');
    keys = await vaultKeys(await unlockWithRecovery(header, recovery));
    metas = {};
    stored = {};
    calls = [];
    server = null;
    refused = phones = null;
    none = listless = unread = false;
    writes = 0;
    ways = [];
    VaultBehind.instance = VaultBehind();
    await has('d', 'Trips', vaultFolderType, size: 0);
    await has('in', 'inside.txt', 'text/plain', folder: 'Trips');
    await has('n', 'notes.txt', 'text/plain');
    await has('f', 'film.mp4', 'video/mp4');
    final plain = File('${dir.path}/p')..writeAsBytesSync(_pixel), sealed = File('${dir.path}/s');
    final id = await sealFile(keys, plain, sealed);
    stored['p'] = sealed.readAsBytesSync();
    metas['p'] = await sealMeta(keys, {'file_id': id, 'name': 'photo.png', 'type': 'image/png', 'size': _pixel.length, 'mtime': 1700000000000});
  });
  tearDown(() => dir.delete(recursive: true));

  Future<void> until(WidgetTester tester, bool Function() done, [String? why]) async {
    final end = DateTime.now().add(const Duration(seconds: 10));
    await tester.runAsync(() async {
      while (!done() && DateTime.now().isBefore(end)) {
        await Future<void>.delayed(const Duration(milliseconds: 10));
        await tester.pump(const Duration(milliseconds: 50));
      }
    });
    expect(done(), isTrue, reason: why);
  }

  /// With [phone] the page comes up in front of the lock, up to [before]; [keep] runs before it, once the phone's side is there.
  Future<void> open(WidgetTester tester, {bool list = false, Future<Object?>? Function(MethodCall)? phone, Future<Object?> Function()? keep, bool Function()? before}) async {
    SharedPreferences.setMockInitialValues({if (list) 'vault-grid': false});
    tester.view
      ..physicalSize = const Size(800, 1000)
      ..devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    const paths = MethodChannel('plugins.flutter.io/path_provider');
    messenger.setMockMethodCallHandler(paths, (_) async => dir.path);
    messenger.setMockMethodCallHandler(platform, phone ?? (call) async => call.method == 'vaultSeal' ? throw PlatformException(code: 'no-native-cipher') : null);
    if (keep != null) await tester.runAsync(keep);
    addTearDown(() {
      messenger.setMockMethodCallHandler(platform, null);
      messenger.setMockMethodCallHandler(paths, null);
    });
    await tester.runAsync(() => tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: VaultScreen(api: api(), me: Me('robin', 'root')))));
    if (before != null) return until(tester, before);
    await until(tester, () => find.text('Open the vault').evaluate().isNotEmpty);
    await tester.ensureVisible(find.text('Forgot it? Use the recovery key'));
    await tester.tap(find.text('Forgot it? Use the recovery key'));
    await tester.pump();
    await tester.enterText(find.byType(TextField), recovery);
    await tester.runAsync(() => tester.tap(find.text('Open the vault')));
    await until(tester, () => find.text('notes.txt').evaluate().isNotEmpty);
  }

  Finder shown(String name) => find.text(name);
  // A film that opens has a ring that never rests.
  Future<void> moment(WidgetTester tester) async {
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 400));
  }

  Future<void> sure(WidgetTester tester, String what) async {
    await moment(tester);
    await tester.tap(find.descendant(of: find.byType(AlertDialog), matching: find.widgetWithText(TextButton, what)));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 300));
  }

  testWidgets('the recovery key of a new vault is shown first of all, also when the list does not come', (tester) async {
    none = listless = true;
    metas.clear();
    await open(tester, before: () => find.text('Create the vault').evaluate().isNotEmpty);
    await tester.enterText(find.byType(TextField).first, 'a long vault password');
    await tester.enterText(find.byType(TextField).last, 'a long vault password');
    await tester.ensureVisible(find.text('I understand that nobody can get my files back for me'));
    await tester.tap(find.text('I understand that nobody can get my files back for me'));
    await tester.pump();
    await tester.ensureVisible(find.widgetWithText(FilledButton, 'Create the vault'));
    await tester.runAsync(() => tester.tap(find.widgetWithText(FilledButton, 'Create the vault')));
    await until(tester, () => find.text('Save your recovery key').evaluate().isNotEmpty, 'shown');
    final told = tester.widget<SecretText>(find.byType(SecretText)).text;
    expect((await tester.runAsync(() => unlockWithRecovery(jsonDecode(phones!), told)))!.length, 32);
    listless = false;
    await tester.tap(find.text('I have saved it'));
    await tester.pump();
    await tester.tap(find.text('Continue'));
    await until(tester, () => find.text('Save your recovery key').evaluate().isEmpty);
  });

  testWidgets('a header that cannot be read at all: said, not a page that waits for ever', (tester) async {
    phones = '{"version":';
    await open(tester, before: () => find.textContaining('This vault looks changed').evaluate().isNotEmpty);
  });

  testWidgets('a new recovery key is shown, and a new password said to be in force, when the line goes after the change', (tester) async {
    await open(tester);
    Future<void> choose(String what) async {
      await tester.tap(find.byTooltip('More options'));
      await tester.pumpAndSettle();
      await tester.tap(find.text(what));
      await tester.pumpAndSettle();
    }

    await choose('Change vault password');
    ways = ['ok', 'cut'];
    await tester.enterText(find.descendant(of: find.byType(AlertDialog), matching: find.byType(TextField)), 'another long password');
    await tester.runAsync(() => tester.tap(find.descendant(of: find.byType(AlertDialog), matching: find.text('Change'))));
    await until(tester, () => find.textContaining('Vault password changed.').evaluate().isNotEmpty);
    expect((await tester.runAsync(() => unlockWithPassword(jsonDecode(phones!), 'another long password')))!.length, 32);

    await choose('New recovery key');
    ways = ['ok', 'cut'];
    await tester.runAsync(() => tester.tap(find.text('Make a new key')));
    await until(tester, () => find.text('Save your recovery key').evaluate().isNotEmpty);
    final told = tester.widget<SecretText>(find.byType(SecretText)).text;
    expect((await tester.runAsync(() => unlockWithRecovery(jsonDecode(phones!), told)))!.length, 32);
  });

  testWidgets('a new recovery key whose answer never came is shown once the server is there again, as one made anew', (tester) async {
    await open(tester);
    await tester.tap(find.widgetWithIcon(PopupMenuButton<String>, LucideIcons.ellipsisVertical));
    await tester.pumpAndSettle();
    await tester.tap(find.text('New recovery key'));
    await tester.pumpAndSettle();
    ways = ['lost'];
    unread = true;
    await tester.runAsync(() => tester.tap(find.text('Make a new key')));
    await until(tester, () => ways.isEmpty && find.textContaining('connection').evaluate().isNotEmpty);
    expect(find.text('Save your recovery key'), findsNothing);
    final lost = phones;
    unread = false;
    unawaited(tester.widget<RefreshIndicator>(find.byType(RefreshIndicator)).onRefresh());
    await until(tester, () => find.text('Save your recovery key').evaluate().isNotEmpty);
    expect(phones, isNot(lost));
    final told = tester.widget<SecretText>(find.byType(SecretText)).text;
    expect((await tester.runAsync(() => unlockWithRecovery(jsonDecode(phones!), told)))!.length, 32);
    final there = phones;
    await tester.tap(find.text('I have saved it'));
    await tester.pump();
    await tester.tap(find.text('Continue'));
    await until(tester, () => find.text('notes.txt').evaluate().isNotEmpty);
    var again = false;
    unawaited(tester.widget<RefreshIndicator>(find.byType(RefreshIndicator)).onRefresh().whenComplete(() => again = true));
    await until(tester, () => again);
    expect((find.text('Save your recovery key').evaluate().length, phones), (0, there), reason: 'once');
    await tester.pump(const Duration(seconds: 10));
  });

  testWidgets('a folder looks as it was chosen to, in the grid and in the list', (tester) async {
    final was = folderLook.value;
    addTearDown(() => folderLook.value = was);
    folderLook.value = FolderLook.filled;
    await open(tester);
    expect(find.descendant(of: find.widgetWithText(FileCard, 'Trips'), matching: find.byIcon(Icons.folder_rounded)), findsOneWidget);
    expect(find.byIcon(LucideIcons.folder), findsNothing);
    await tester.tap(find.byTooltip('View'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('List'));
    await tester.pumpAndSettle();
    expect(find.descendant(of: find.widgetWithText(FileTile, 'Trips'), matching: find.byIcon(Icons.folder_rounded)), findsOneWidget);
  });

  // As in My files: the mark is for a picture, the icon has a sign of its own (2026-12-29).
  testWidgets('a film without a picture has one play sign in the list, not two', (tester) async {
    await open(tester, list: true);
    final row = find.widgetWithText(FileTile, 'film.mp4');
    await until(tester, () => find.descendant(of: row, matching: find.byKey(const ValueKey('badge-video'))).evaluate().isNotEmpty);
    await moment(tester);
    expect(find.descendant(of: row, matching: find.byIcon(LucideIcons.play)), findsNothing);
  });

  testWidgets('in a folder the way back up is above the list, as in My files', (tester) async {
    await open(tester);
    expect(find.byType(PathBar), findsNothing);
    await tester.tap(shown('Trips'));
    await tester.pumpAndSettle();
    expect(shown('inside.txt'), findsOneWidget);
    // Choosing something moves nothing under the finger: the way up stays where it is.
    final at = tester.getTopLeft(shown('inside.txt'));
    await tester.longPress(shown('inside.txt'));
    await tester.pumpAndSettle();
    expect(find.text('1 selected'), findsOneWidget);
    expect(tester.getTopLeft(shown('inside.txt')), at);
    await tester.tap(find.byTooltip('Clear selection'));
    await tester.pumpAndSettle();
    await tester.tap(find.descendant(of: find.byType(PathBar), matching: find.text('Vault')));
    await tester.pumpAndSettle();
    expect(shown('notes.txt'), findsOneWidget);
  });

  testWidgets('what is deleted is gone at once, and the list can be used while the server is told', (tester) async {
    await open(tester);
    server = Completer();
    await tester.longPress(shown('notes.txt'));
    await tester.pump();
    await tester.tap(shown('Trips'));
    await tester.pump();
    expect(find.text('2 selected'), findsOneWidget);
    await tester.tap(find.byTooltip('Delete for good'));
    await sure(tester, 'Delete for good');
    expect(shown('notes.txt'), findsNothing);
    expect(shown('Trips'), findsNothing);
    expect(find.textContaining('selected'), findsNothing);
    expect(find.byKey(const ValueKey('vault-doing')), findsNothing, reason: 'nothing to wait for');
    await tester.tap(shown('photo.png'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 400));
    expect(find.byType(ImageScreen), findsOneWidget);
    server!.complete();
    await until(tester, () => calls.contains('POST /trash/purge') && metas.length == 2);
    expect(metas.keys, unorderedEquals(['f', 'p']), reason: 'the folder went with what it holds');
  });

  testWidgets('what the server does not delete comes back, with why', (tester) async {
    refused = 'n';
    await open(tester);
    await tester.longPress(shown('notes.txt'));
    await tester.pump();
    await tester.tap(find.byTooltip('Delete for good'));
    server = Completer();
    await sure(tester, 'Delete for good');
    expect(shown('notes.txt'), findsNothing);
    server!.complete();
    await until(tester, () => shown('notes.txt').evaluate().isNotEmpty);
    expect(find.text('1 not deleted: It changed'), findsOneWidget);
  });

  testWidgets('a new name is there at once; locked before the server heard it, it is told all the same', (tester) async {
    await open(tester);
    server = Completer();
    await tester.tap(find.descendant(of: find.widgetWithText(FileCard, 'Trips'), matching: find.byTooltip('More actions')));
    await tester.pumpAndSettle();
    await tester.tap(find.widgetWithText(SheetAction, 'Rename'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField), 'Travel');
    await tester.runAsync(() => tester.tap(find.descendant(of: find.byType(AlertDialog), matching: find.text('Rename')).last));
    await tester.pumpAndSettle();
    expect(shown('Travel'), findsOneWidget);
    await tester.runAsync(() => tester.tap(find.byTooltip('Lock')));
    await until(tester, () => find.text('Open the vault').evaluate().isNotEmpty);
    server!.complete();
    await until(tester, () => calls.length == 2);
    final now = await tester.runAsync(() async => [for (final id in ['d', 'in']) await openMeta(keys, metas[id]!)]);
    expect(now!.first['name'], 'Travel');
    expect(now.last['folder'], 'Travel');
  });

  // Issue #5: whoever looked and went back at once cut it off, and the folders were never seen again.
  testWidgets('what was dropped is on the page before it is taken in, and leaving the page does not cut that off', (tester) async {
    SharedPreferences.setMockInitialValues({});
    await tester.runAsync(() async {
      final v = Vault(api(), 'root', Directory('${dir.path}/other'));
      await v.load();
      await v.recover(recovery);
      final d = await v.addPhone('Pixel', places: ['Backups']);
      for (var i = 0; i < 9; i++) {
        metas['x$i'] = await sealDropped(d, {'file_id': 'x$i', 'name': '$i.txt', 'type': '', 'size': 4, 'mtime': 5, 'folder': 'Backups/sub${i % 3}', 'file_key': base64.encode(List.filled(32, i))});
      }
      await v.lock();
    });
    calls.clear();
    server = Completer();
    int dropped() => metas.values.where((m) => m.startsWith('d1.')).length;
    await open(tester);
    expect((shown('Backups').evaluate().length, dropped()), (1, 9), reason: 'nothing is waited for');
    await tester.tap(shown('Backups'));
    await tester.pumpAndSettle();
    expect([for (var i = 0; i < 3; i++) shown('sub$i').evaluate().length], [1, 1, 1]);
    await tester.pumpWidget(const SizedBox());
    server!.complete();
    await until(tester, () => dropped() == 0, 'all of them are taken in');
  });

  // The owner, 2026-12-29: the question for the finger vanished, nothing said why, and the button did nothing any more.
  testWidgets('the finger that was not read: said, and the button asks again', (tester) async {
    final key = (await tester.runAsync(() => unlockWithRecovery(header, recovery)))!;
    final questions = <Completer<Object?>>[];
    await open(tester, phone: (call) async {
      if (call.method == 'vaultSeal') throw PlatformException(code: 'no-native-cipher');
      if (call.method == 'lockSeal') return {'iv': Uint8List(12), 'sealed': Uint8List(48)};
      if (call.method != 'lockOpen') return null;
      questions.add(Completer());
      return questions.last.future;
    }, keep: () => VaultKeyStore('robin').save(key, header), before: () => questions.isNotEmpty);
    Future<void> answer(Object? got) async {
      await tester.runAsync(() async => got is Exception ? questions.last.completeError(got) : questions.last.complete(got));
      await moment(tester);
    }

    Future<void> press() async {
      final before = questions.length;
      await tester.ensureVisible(find.text('Use fingerprint'));
      await tester.tap(find.text('Use fingerprint'));
      await until(tester, () => questions.length == before + 1);
      await tester.pump(); // what the press changed, drawn
    }

    const again = 'The fingerprint was not read. Try again, or use the vault password.';
    await answer(PlatformException(code: 'lock', message: 'unread'));
    expect(find.text(again), findsOneWidget);
    await press();
    expect(find.text(again), findsNothing, reason: 'it is asked anew');
    await answer(PlatformException(code: 'lock', message: 'wait'));
    expect(find.textContaining('Wait half a minute'), findsOneWidget);
    await press();
    await answer(null); // the person went back: nothing to say
    expect(find.textContaining('Wait half a minute').evaluate().length + find.text(again).evaluate().length, 0);

    // Gone without any answer at all.
    await press();
    final lost = questions.last;
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
    await tester.pump(questionPatience * 2);
    expect(find.text(again), findsNothing);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pump(questionPatience * 1.5);
    expect(find.text(again), findsOneWidget);
    await press();
    FocusManager.instance.primaryFocus?.unfocus();
    await tester.pump();
    await tester.runAsync(() async => lost.completeError(PlatformException(code: 'lock', message: 'overtaken')));
    await moment(tester);
    expect(tester.widget<EditableText>(find.byType(EditableText).first).focusNode.hasFocus, isFalse, reason: 'the keyboard does not come up over the new question');
    expect((find.text(again).evaluate().length, find.text('Use fingerprint').evaluate().length), (0, 1), reason: 'the new question is on the screen');
    await answer(key);
    await until(tester, () => find.text('notes.txt').evaluate().isNotEmpty);
  });

  testWidgets('the recovery key is copied as a secret, by its button and by hand', (tester) async {
    await open(tester);
    final copied = <String, List<String>>{'plain': [], 'secret': []};
    final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(platform, (call) async {
      if (call.method == 'copySecret') copied['secret']!.add((call.arguments as Map)['text'] as String);
      return null;
    });
    messenger.setMockMethodCallHandler(SystemChannels.platform, (call) async {
      if (call.method == 'Clipboard.setData') copied['plain']!.add((call.arguments as Map)['text'] as String);
      return null;
    });
    addTearDown(() => messenger.setMockMethodCallHandler(SystemChannels.platform, null));
    await tester.tap(find.widgetWithIcon(PopupMenuButton<String>, LucideIcons.ellipsisVertical));
    await tester.pumpAndSettle();
    await tester.tap(find.text('New recovery key'));
    await tester.pumpAndSettle();
    await tester.runAsync(() => tester.tap(find.text('Make a new key')));
    await until(tester, () => find.text('Save your recovery key').evaluate().isNotEmpty);
    await tester.pumpAndSettle();
    final key = tester.widget<SecretText>(find.byType(SecretText)).text;
    expect(key.length, greaterThan(20));
    await tester.tap(find.text('Copy'));
    await tester.pump();
    expect(copied, {'plain': <String>[], 'secret': [key]});
    await tester.pump(const Duration(seconds: 3));
  });

  testWidgets('photos and films open in the viewer all have, with what the vault can do at the bottom', (tester) async {
    await open(tester);
    await tester.tap(shown('film.mp4'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 400));
    expect(find.byType(ImageScreen), findsOneWidget);
    expect(find.text('1 / 2'), findsOneWidget, reason: 'one swipes from the film to the photo');
    expect(tester.widget<MediaFrame>(find.byType(MediaFrame)).bottom, isNotNull, reason: "the film's own bar stands above it");
    for (final tip in ['Move to My files', 'Rotate', 'Share', 'Delete for good', 'More actions']) {
      expect(find.descendant(of: find.byType(SealedBar), matching: find.byTooltip(tip)), findsOneWidget);
    }
    await tester.tap(find.byTooltip('More options'));
    await moment(tester);
    for (final tile in ['Small window', 'In the background', 'Play the next', 'Repeat']) {
      expect(find.byKey(ValueKey('menu-tile-$tile')), findsOneWidget);
    }
    expect(find.text('Playback speed'), findsOneWidget);
    expect(find.text('Slideshow'), findsOneWidget);
    await tester.tapAt(const Offset(10, 500));
    await moment(tester);
    // Deleted from here: on to the next, at once.
    server = Completer();
    await tester.tap(find.byTooltip('Delete for good'));
    await sure(tester, 'Delete for good');
    await tester.pump(const Duration(milliseconds: 300));
    expect(find.text('photo.png'), findsOneWidget);
    expect(find.text('film.mp4'), findsNothing);
    server!.complete();
    await until(tester, () => calls.contains('POST /trash/purge'));
    expect(metas.containsKey('f'), isFalse);
  });
}
