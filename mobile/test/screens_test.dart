import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math';

import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart' show RenderParagraph;
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:video_player/video_player.dart';
import 'package:keptbox/main.dart';
import 'package:keptbox/offline.dart';
import 'package:keptbox/cache_limit.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/app_update.dart';
import 'package:keptbox/phone_copies.dart';
import 'package:keptbox/audio.dart';
import 'package:keptbox/backup_monitor.dart';
import 'package:keptbox/connection.dart';
import 'package:keptbox/i18n.dart';
import 'package:keptbox/screens/actions.dart';
import 'package:keptbox/screens/files.dart';
import 'package:keptbox/screens/account.dart';
import 'package:keptbox/screens/new_text.dart';
import 'package:keptbox/screens/gallery.dart';
import 'package:keptbox/screens/links.dart';
import 'package:keptbox/screens/login.dart';
import 'package:keptbox/screens/map.dart';
import 'package:keptbox/screens/people_picker.dart';
import 'package:keptbox/screens/search.dart';
import 'package:keptbox/screens/sections.dart';
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/screens/style.dart';
import 'package:keptbox/posters.dart';
import 'package:keptbox/screens/viewer.dart';
import 'package:keptbox/session.dart';
import 'package:keptbox/share_in.dart';
import 'package:keptbox/transfers.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart';
import 'package:keptbox/whats_new.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:shared_preferences/shared_preferences.dart';

// The app's own look, as in the real thing.
Widget app(Widget home) => MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: home);

/// A film with no player behind it: the widget draws nothing and the state is what is tested.
class _Film extends VideoPlayerController {
  _Film(this.shape) : super.networkUrl(Uri.parse('https://k/film'));
  final Size shape;

  @override
  Future<void> initialize() async => value = VideoPlayerValue(duration: const Duration(minutes: 1), size: shape, isInitialized: true);
  @override
  Future<void> play() async => value = value.copyWith(isPlaying: true);
  @override
  Future<void> pause() async => value = value.copyWith(isPlaying: false);
  int seeks = 0;
  @override
  Future<void> seekTo(Duration to) async {
    seeks++;
    value = value.copyWith(position: to);
  }

  void finish() => value = value.copyWith(isPlaying: false, isCompleted: true, position: value.duration);
}

class _Downloads extends Api {
  _Downloads({this.write = false, this.hold = false}) : super('https://k', token: 't');
  final bool write, hold;
  int asked = 0;

  @override
  Future<File> download(Node n, File to, {void Function(int)? progress, String? linkToken, bool Function()? cancelled, bool resume = false, Future<void>? abort}) async {
    asked++;
    while (hold) {
      await Future<void>.delayed(const Duration(milliseconds: 5));
      if (cancelled?.call() ?? false) throw const Cancelled();
    }
    progress?.call(n.size);
    if (write) to.writeAsBytesSync(List.filled(n.size, 1));
    return to;
  }
}

class _SavedSession extends Session {
  _SavedSession(this.api);
  final Api api;
  @override
  Future<Api?> restore() async => api;
  @override
  Future<void> clear() async {}
}

class _FakeMusic extends Music {
  final calls = <String>[];
  @override
  Stream<Duration> get positions => Stream.value(const Duration(seconds: 30));
  @override
  Duration? get length => const Duration(seconds: 120);
  @override
  int? beside(int by) => 0;
  @override
  Future<bool> skip(int by) async {
    calls.add(by > 0 ? 'next' : 'previous');
    return true;
  }

  @override
  Future<void> stop() async => calls.add('stop');
}

void main() {
  tearDown(() => Music.instance = Music()); // no song left playing for the next test: its bar would show
  group('the address of a link', () {
    test('remote first, then home; the path as the server made it', () {
      final both = linkAddresses('https://public.example/s/abc?x=1', remote: 'https://far.example/', home: 'http://192.168.1.5:8044');
      expect(both.map((a) => a.$2), ['https://far.example/s/abc?x=1', 'http://192.168.1.5:8044/s/abc?x=1']);
      expect(both.first.$1, 'Remote');
      expect(linkAddresses('https://p/s/abc', remote: 'http://192.168.1.5:8044', home: 'http://192.168.1.5:8044').length, 1, reason: 'nothing to switch between');
      expect(linkAddresses('https://p/s/abc', remote: null, home: null).single.$2, 'https://p/s/abc');
    });
  });

  setUp(() {
    I18n.use({});
    thumbnailOf = (api, node, size) => NetworkImage(api.thumbnailUrl(node, size: size), headers: api.auth); // no disk cache in a test
  });

  testWidgets('the code field appears when the server asks for one', (tester) async {
    final bodies = <Map<String, dynamic>>[];
    Me? signedIn;
    final client = MockClient((r) async {
      final body = jsonDecode(r.body) as Map<String, dynamic>;
      bodies.add(body);
      if (body['code'] == '') return http.Response(jsonEncode({'error': {'code': 'totp_required', 'message': 'enter the code'}}), 401);
      return http.Response(jsonEncode({'user': {'username': 'a'}, 'root_id': 'r'}), 200, headers: {'set-cookie': 'kept_session=tok'});
    });
    await tester.pumpWidget(app(LoginScreen(makeApi: (s) => Api(s, client: client), onSignedIn: (_, m) => signedIn = m)));
    await tester.enterText(find.byType(TextField).at(0), 'k.example');
    await tester.enterText(find.byType(TextField).at(1), 'alice');
    await tester.enterText(find.byType(TextField).at(2), 'password');
    await tester.tap(find.byType(FilledButton));
    await tester.pumpAndSettle();
    expect(signedIn, isNull);
    expect(find.text('Code from your app, or a recovery code'), findsOneWidget);
    await tester.enterText(find.byType(TextField).at(3), '123456');
    await tester.tap(find.byType(FilledButton));
    await tester.pumpAndSettle();
    expect(signedIn?.rootId, 'r');
    expect(bodies.last['code'], '123456');
  });

  group('without a connection', () {
    late Directory place;
    Node file(String id, String name) => Node.fromJson({'id': id, 'parent_id': 'f', 'name': name, 'kind': 'file', 'size': 3, 'mime': 'text/plain', 'mtime': 0, 'rev': 1});
    setUp(() async {
      SharedPreferences.setMockInitialValues({});
      place = await Directory.systemTemp.createTemp('listing');
      await Offline.instance.load(place);
    });
    tearDown(() async {
      await Offline.instance.clear();
      await place.delete(recursive: true);
    });

    testWidgets('offline, a folder whose size was not known shows its date alone, no "…" (K1603)', (tester) async {
      final dir = Node.fromJson({'id': 'd', 'parent_id': 'f', 'name': 'Holidays', 'kind': 'dir', 'size': -1, 'mtime': 0, 'rev': 1});
      await tester.runAsync(() => Offline.instance.saveListing('f', [dir]));
      final client = MockClient((r) async => throw http.ClientException('down'));
      await tester.pumpWidget(app(FilesScreen(api: Api('https://k', token: 't', client: client), folderId: 'f', title: 'F')));
      for (var i = 0; i < 6; i++) {
        await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 30)));
        await tester.pump();
      }
      expect(find.text('Holidays'), findsOneWidget);
      expect(find.textContaining('…'), findsNothing);
    });

    // 2026-12-14, the owner: My files opens as large tiles, two in a row; a look chosen before stays.
    testWidgets('My files not looked at otherwise yet is a grid of large tiles', (tester) async {
      final client = MockClient((r) async => http.Response(jsonEncode({'items': [for (final n in ['a', 'b', 'c']) file(n, '$n.txt').toJson()]}), 200));
      Future<void> open(Map<String, Object> kept) async {
        SharedPreferences.setMockInitialValues(kept);
        await tester.pumpWidget(const SizedBox());
        await tester.pumpWidget(app(FilesScreen(api: Api('https://k', token: 't', client: client), folderId: 'f', title: 'F')));
        for (var i = 0; i < 6; i++) {
          await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 30)));
          await tester.pump();
        }
        expect(find.text('c.txt'), findsOneWidget);
      }

      int across() => (tester.widget<SliverGrid>(find.byType(SliverGrid)).gridDelegate as SliverGridDelegateWithFixedCrossAxisCount).crossAxisCount;
      await open({});
      expect(find.byType(FileCard), findsNWidgets(3));
      expect(across(), 2);
      await open({'files-grid': true, 'files-grid-columns': 4});
      expect(across(), 4, reason: 'the size chosen stays');
      await open({'files-grid': false});
      expect(find.byType(FileCard), findsNothing, reason: 'a list chosen stays a list');
      await open({'files-grid': false, 'files-grid-large': true});
      expect(tester.widget<FileTile>(find.byType(FileTile).first).large, isTrue);
    });

    testWidgets('a folder seen before shows as always, and says why a file does not open', (tester) async {
      await tester.runAsync(() => Offline.instance.saveListing('f', [file('a', 'a.txt')]));
      var fails = true;
      final client = MockClient((r) async {
        if (fails) throw http.ClientException('down');
        return http.Response(jsonEncode({'items': [file('a', 'a.txt').toJson(), file('b', 'b.txt').toJson()]}), 200);
      });
      await tester.pumpWidget(app(FilesScreen(api: Api('https://k', token: 't', client: client), folderId: 'f', title: 'F')));
      for (var i = 0; i < 6; i++) {
        await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 30)));
        await tester.pump();
      }
      expect(find.text('a.txt'), findsOneWidget);
      expect(find.textContaining('Offline'), findsNothing, reason: 'Home says it, and nothing else (the owner, 2026-12-24)');
      expect(find.textContaining('connection'), findsNothing);
      await tester.tap(find.text('a.txt'));
      // It looks for a copy on the phone first (kept, saved, or the phone's own), which is disk work.
      for (var i = 0; i < 10 && find.textContaining('Not on this phone').evaluate().isEmpty; i++) {
        await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 30)));
        await tester.pump();
      }
      expect(find.textContaining('Not on this phone'), findsOneWidget);
      // Who pulls for the newest is told that it could not come.
      ScaffoldMessenger.of(tester.element(find.byType(FilesScreen))).clearSnackBars();
      unawaited(tester.state<RefreshIndicatorState>(find.byType(RefreshIndicator)).show());
      for (var i = 0; i < 10; i++) {
        await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 30)));
        await tester.pump(const Duration(milliseconds: 100));
      }
      expect(find.text('Still no connection to your server.'), findsOneWidget);
      // Back again: what is new shows by itself.
      fails = false;
      Transfers.instance.arrived.value++;
      for (var i = 0; i < 6; i++) {
        await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 30)));
        await tester.pump();
      }
      expect(find.text('b.txt'), findsOneWidget);
    });

    // 2026-12-23, the owner: at every visit My files fetched the folders' sizes again and put the list in order again
    // before the eyes.
    for (final old in [false, true]) {
      testWidgets("by size, the folders keep the size and the place they had until the next visit (${old ? 'an older size from the server' : 'no size from the server'})", (tester) async {
        Node dir(String id, int size) => Node.fromJson({'id': id, 'parent_id': 'f', 'name': id, 'kind': 'dir', 'size': size, 'mtime': 0, 'rev': 1});
        final before = SortOrder.instance;
        SharedPreferences.setMockInitialValues({'files-grid': false, filesSortKey: 'size', filesSortDownKey: true});
        SortOrder.instance = SortOrder();
        addTearDown(() => SortOrder.instance = before);
        await tester.runAsync(() => Offline.instance.saveListing('f', [dir('Alps', 100), dir('Beach', 50)]));
        var counted = Completer<void>();
        var last = [('Alps', 100), ('Beach', 50)]; // as the server worked them out last
        final client = MockClient((r) async {
          if (r.url.path.endsWith('/folder-sizes')) {
            await counted.future;
            last = [('Alps', 10), ('Beach', 500)];
            return http.Response(jsonEncode({'sizes': {'Alps': 10, 'Beach': 500}}), 200);
          }
          return http.Response(jsonEncode({'items': [for (final (id, size) in last) {...dir(id, old ? size : -1).toJson(), if (old) 'size_old': true}]}), 200);
        });
        Future<void> settle() async {
          for (var i = 0; i < 8; i++) {
            await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 30)));
            await tester.pump(const Duration(milliseconds: 100));
          }
        }

        bool alpsFirst() => tester.getTopLeft(find.text('Alps')).dy < tester.getTopLeft(find.text('Beach')).dy;
        Future<void> open() async {
          await tester.pumpWidget(const SizedBox());
          await tester.pumpWidget(app(FilesScreen(api: Api('https://k', token: 't', client: client), folderId: 'f', title: 'F')));
          await settle();
        }

        await open();
        expect(find.textContaining('100 B'), findsOneWidget, reason: 'the last size stays while the server works');
        expect(alpsFirst(), isTrue);
        counted.complete();
        await settle();
        expect(find.textContaining('500 B'), findsOneWidget, reason: 'the new size is said');
        expect(find.textContaining('100 B'), findsNothing);
        expect(alpsFirst(), isTrue, reason: 'nothing changes places before the eyes');
        counted = Completer(); // the next visit: in the new order from the first moment
        await open();
        expect(alpsFirst(), isFalse);
        expect(find.textContaining('500 B'), findsOneWidget);
        counted.complete();
        await settle();
        expect(find.textContaining('500 B'), findsOneWidget);
        expect(alpsFirst(), isFalse);
      });
    }

    testWidgets('a big folder seen before stays whole while its parts come', (tester) async {
      final all = [for (var i = 0; i < 700; i++) file('n$i', 'row $i')];
      await tester.runAsync(() => Offline.instance.saveListing('f', all.sublist(0, 650)));
      final rest = Completer<void>();
      final client = MockClient((r) async {
        final from = int.parse(r.url.queryParameters['offset']!);
        if (from > 0) await rest.future;
        // One of the first part is gone on the server since.
        return http.Response(jsonEncode({'items': all.sublist(from == 0 ? 1 : 501, from == 0 ? 501 : 700), 'total': 699}), 200);
      });
      await tester.pumpWidget(app(FilesScreen(api: Api('https://k', token: 't', client: client), folderId: 'f', title: 'F')));
      Future<void> settle() async {
        for (var i = 0; i < 8; i++) {
          await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 30)));
          await tester.pump();
        }
      }

      int shown() => (tester.state(find.byType(FilesScreen)) as dynamic).list.length as int;
      await settle();
      expect(find.text('500 of 699 loaded…'), findsOneWidget);
      expect(shown(), 650, reason: 'not cut to the first part');
      rest.complete();
      await settle();
      expect(shown(), 699, reason: 'what is gone leaves, what is new is there');
    });

    testWidgets('a folder never seen says, calmly, that it is not here yet and shows when the line is back (K1401)', (tester) async {
      final client = MockClient((r) async => throw http.ClientException('down'));
      await tester.pumpWidget(app(FilesScreen(api: Api('https://k', token: 't', client: client), folderId: 'other', title: 'F')));
      for (var i = 0; i < 4; i++) {
        await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 30)));
        await tester.pump();
      }
      expect(find.text('Not on this phone yet'), findsOneWidget);
      expect(find.textContaining('ffline'), findsNothing);
      expect(find.textContaining('Check your connection'), findsNothing);
    });
  });

  group('sharing a folder with people', () {
    final folder = Node.fromJson({'id': 'f', 'parent_id': 'r', 'name': 'Team', 'kind': 'dir', 'size': 0, 'mtime': 0, 'rev': 1});
    late List<Map<String, dynamic>> people;
    late List<String> asked;
    late List<Map<String, dynamic>> bodies;
    Api server() => Api('https://k', token: 't', client: MockClient((r) async {
          asked.add('${r.method} ${r.url.path.replaceFirst('/api/v1', '')}');
          if (r.body.isNotEmpty) bodies.add(jsonDecode(r.body));
          if (r.url.path.endsWith('/in-my-files')) return http.Response('', 204);
          if (r.url.path.endsWith('/in-photos')) return http.Response('', 204);
          if (r.url.path.endsWith('/users/search')) return http.Response(jsonEncode({'items': [{'username': 'bob', 'display_name': 'Bob Brown'}], 'more': false}), 200);
          if (r.url.path.endsWith('/members') && r.method == 'GET') return http.Response(jsonEncode({'items': people}), 200);
          if (r.url.path.endsWith('/members')) {
            final who = jsonDecode(r.body)['username'];
            if (who == 'nobody') return http.Response(jsonEncode({'error': {'code': 'not_found', 'message': 'no such person'}}), 404);
            people.removeWhere((p) => p['username'] == who);
            people.add({'id': 'u-$who', 'username': who, 'display_name': '', 'can_change': jsonDecode(r.body)['can_change']});
            return http.Response('', 204);
          }
          if (r.method == 'DELETE') {
            people.removeWhere((p) => p['id'] == r.url.pathSegments.last);
            return http.Response('', 204);
          }
          if (r.url.path.endsWith('/me')) return http.Response(jsonEncode({'user': {'id': 'me-id', 'username': 'me'}, 'root_id': 'r'}), 200);
          if (r.url.path.endsWith('/shared-with-me')) {
            return http.Response(jsonEncode({'folders': people.isEmpty ? [] : [{'node': folder.toJson(), 'shared_by': 'ann'}], 'items': []}), 200);
          }
          return http.Response(jsonEncode({'items': []}), 200);
        }));
    setUp(() {
      people = [{'id': 'u-ann', 'username': 'ann', 'display_name': 'Ann', 'can_change': true}];
      asked = [];
      bodies = [];
    });

    testWidgets('what someone may do, in words: seeing always, and adding, editing and deleting as switches (K712, K811)', (tester) async {
      final api = server();
      await tester.pumpWidget(app(Scaffold(body: Builder(builder: (c) => TextButton(onPressed: () => peopleInFolder(c, api, folder), child: const Text('open'))))));
      await tester.tap(find.text('open'));
      await tester.pumpAndSettle();
      expect(find.text('Can do everything'), findsOneWidget); // Ann
      // Someone new starts at seeing and downloading.
      await tester.enterText(find.byType(TextField), 'bob');
      await tester.testTextInput.receiveAction(TextInputAction.done);
      await tester.pumpAndSettle();
      expect(bodies.last, {'username': 'bob', 'can_add': false, 'can_change': false, 'can_delete': false}); // see and download only (K906)
      // Ann's row opens what she may do; taking editing away is at once.
      await tester.tap(find.text('Ann'));
      await tester.pumpAndSettle();
      expect(find.text('What Ann may do'), findsOneWidget);
      Finder line(String label) => find.descendant(of: find.ancestor(of: find.text(label), matching: find.byType(Row)).first, matching: find.byType(Switch));
      expect(tester.widget<Switch>(line('See and download')).onChanged, isNull, reason: 'who is in a folder sees it');
      await tester.tap(line('Rename, move and replace'));
      await tester.pumpAndSettle();
      expect(bodies.last, {'username': 'ann', 'can_add': true, 'can_change': false, 'can_delete': true});
      // Taking her access away is apart, in words about the access.
      expect(find.text('Take away Ann\'s access'), findsOneWidget);
    });

    testWidgets('with the keyboard up, a match under the box takes the first tap (K803)', (tester) async {
      tester.view.physicalSize = const Size(1080, 2400);
      tester.view.devicePixelRatio = 2.75;
      addTearDown(tester.view.reset);
      people = [for (final n in ['ann', 'cem', 'dan', 'eda']) {'id': 'u-$n', 'username': n, 'display_name': n.toUpperCase(), 'can_change': true}];
      final api = server();
      await tester.pumpWidget(app(Scaffold(body: Builder(builder: (c) => TextButton(onPressed: () => peopleInFolder(c, api, folder), child: const Text('open'))))));
      await tester.tap(find.text('open'));
      await tester.pumpAndSettle();
      tester.view.viewInsets = const FakeViewPadding(bottom: 800); // a phone's keyboard, in physical pixels
      await tester.pumpAndSettle();
      await tester.enterText(find.byType(TextField), 'bo');
      await tester.pumpAndSettle();
      await tester.tap(find.text('Bob Brown'));
      await tester.pumpAndSettle();
      expect(bodies.last['username'], 'bob');
    });

    testWidgets('a member keeps a shared folder among their own files, by their own choice (K603)', (tester) async {
      await tester.pumpWidget(app(SharedScreen(api: server())));
      await tester.pumpAndSettle();
      expect(find.bySemanticsLabel(RegExp('Can do everything')), findsOneWidget); // as icons, read out in words (K1016)
      await tester.tap(find.byTooltip('More actions').first);
      await tester.pumpAndSettle();
      final before = sharedChanged.value;
      await tester.tap(find.text('Add to My files'));
      await tester.pumpAndSettle();
      expect(asked, contains('PUT /shared/f/in-my-files'));
      expect(sharedChanged.value, before + 1, reason: 'My files hears of it at once');
      expect(bodies.last, {'on': true});
    });

    testWidgets('the row at the top of My files can be put away from here (K1033)', (tester) async {
      sharedRow.value = true;
      await tester.pumpWidget(app(SharedScreen(api: server())));
      await tester.pumpAndSettle();
      await tester.tap(find.byTooltip('More actions').last); // the bar's, after the rows'
      await tester.pumpAndSettle();
      await tester.tap(find.text('Show at the top of My files'));
      await tester.pumpAndSettle();
      expect(sharedRow.value, false);
      expect(find.text('Show at the top of My files'), findsOneWidget, reason: 'the menu stays, flipped in place');
      sharedRow.value = true;
    });

    testWidgets('a shared folder shows in Photos only when chosen, from its menu (K718)', (tester) async {
      await tester.pumpWidget(app(SharedScreen(api: server())));
      await tester.pumpAndSettle();
      await tester.tap(find.byTooltip('More actions').first);
      await tester.pumpAndSettle();
      await tester.tap(find.text('Show in Photos'));
      await tester.pumpAndSettle();
      expect(asked, contains('PUT /shared/f/in-photos'));
      expect(bodies.last, {'on': true});
    });

    testWidgets('people are added, a wrong name is said, and access is taken away', (tester) async {
      final api = server();
      await tester.pumpWidget(app(Scaffold(body: Builder(builder: (c) => TextButton(onPressed: () => peopleInFolder(c, api, folder), child: const Text('open'))))));
      await tester.tap(find.text('open'));
      await tester.pumpAndSettle();
      expect(find.text('Ann'), findsOneWidget);
      await tester.enterText(find.byType(TextField), 'nobody');
      await tester.testTextInput.receiveAction(TextInputAction.done);
      await tester.pumpAndSettle();
      expect(find.text('no such person'), findsOneWidget);
      await tester.enterText(find.byType(TextField), 'bob');
      await tester.testTextInput.receiveAction(TextInputAction.done);
      await tester.pumpAndSettle();
      expect(find.text('bob'), findsOneWidget);
      expect(find.text('no such person'), findsNothing);
      await tester.tap(find.text('Ann'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Take away Ann\'s access'));
      await tester.pumpAndSettle();
      expect(asked, contains('DELETE /nodes/f/members/u-ann'));
      expect(find.text('Ann'), findsNothing);
    });

    testWidgets('a member can leave, after saying so', (tester) async {
      await tester.pumpWidget(app(SharedScreen(api: server())));
      await tester.pumpAndSettle();
      expect(find.text('Team'), findsOneWidget);
      await tester.tap(find.byTooltip('More actions').first);
      await tester.pumpAndSettle();
      await tester.tap(find.text('Leave this folder'));
      await tester.pumpAndSettle();
      expect(asked, isNot(contains('DELETE /nodes/f/members/me-id')));
      await tester.tap(find.text('Leave'));
      await tester.pumpAndSettle();
      expect(asked, contains('DELETE /nodes/f/members/me-id'));
    });

    testWidgets('inside a shared folder, what is added goes there, and back out it does not', (tester) async {
      final me = App(api: server(), me: Me('me', 'r', 0, null, false), connection: Connection(server(), remote: 'https://k'), signOut: () async {});
      final key = GlobalKey<NavigatorState>();
      await tester.pumpWidget(MaterialApp(navigatorKey: key, theme: themeOf(KB.dark, Brightness.dark), home: const SizedBox()));
      expect(me.sharedHere, isNull);
      key.currentState!.push(MaterialPageRoute(builder: (_) => FilesScreen(api: me.api, folderId: 'f', title: 'Team', app: me, inShared: true)));
      await tester.pumpAndSettle();
      expect(me.sharedHere, 'f');
      expect(me.folder.value, 'r', reason: 'the Files tab keeps its own place');
      key.currentState!.pop();
      await tester.pumpAndSettle();
      expect(me.sharedHere, isNull);
    });
  });

  group('a big library', () {
    Map<String, dynamic> photo(int i) => {'id': 'p$i', 'name': 'p$i.jpg', 'kind': 'file', 'size': 1, 'mime': 'image/jpeg', 'rev': 1, 'mtime': 0};
    test('comes in pages, all of it, and each page is told', () async {
      final asked = <String>[];
      final api = Api('https://k', token: 't', client: MockClient((r) async {
        asked.add(r.url.queryParameters['offset']!);
        final from = int.parse(r.url.queryParameters['offset']!);
        final to = (from + 500).clamp(0, 1200);
        return http.Response(jsonEncode({'items': [for (var i = from; i < to; i++) photo(i)], 'more': to < 1200}), 200);
      }));
      final seen = <int>[];
      final all = await api.browseTaken('images', onPage: (some) => seen.add(some.length));
      expect(all, hasLength(1200));
      expect(asked, ['0', '500', '1000']);
      expect(seen, [500, 1000]);
    });

    test('a server from before pages gives what it has, once', () async {
      var asked = 0;
      final api = Api('https://k', token: 't', client: MockClient((r) async {
        asked++;
        return http.Response(jsonEncode({'items': [photo(1)]}), 200);
      }));
      expect(await api.browseTaken('images'), hasLength(1));
      expect(asked, 1);
    });

    test('a server from before dates falls back to its own order', () async {
      final api = Api('https://k', token: 't', client: MockClient((r) async {
        if (r.url.queryParameters['sort'] == 'taken') return http.Response('{}', 400);
        return http.Response(jsonEncode({'items': [photo(1)]}), 200);
      }));
      expect(await api.browseTaken('images'), hasLength(1));
    });
  });

  test('pictures are asked for at the sharpness of the screen', () {
    expect(previewPixels(44, 3), 256); // a small row
    expect(previewPixels(130, 3), 512); // three to a row
    expect(previewPixels(195, 3), 1024); // two to a row
    expect(previewPixels(90, 2), 256);
  });

  group('cleaning up the server', () {
    Map<String, dynamic> copy(String id, String name, String folder) => {'folder': folder, 'node': {'id': id, 'parent_id': 'p', 'name': name, 'kind': 'file', 'size': 10, 'mime': 'text/plain', 'mtime': 0, 'rev': 1}};
    List<List<Map<String, dynamic>>> groups = [];
    List<String> trashed = [];
    var differs = <String>{};
    var pages = <String>[]; // the offsets asked for
    var compared = <String, int>{}; // how often each copy was sent to be compared, byte for byte
    Api server() => Api('https://k', token: 't', client: MockClient((r) async {
          if (r.url.path.endsWith('/me')) return http.Response('{"user":{"id":"alice-id","username":"alice"},"root_id":"root"}', 200);
          if (r.url.path.endsWith('/me/duplicates')) {
            pages.add(r.url.queryParameters['offset'] ?? '0');
            // As a server before 0.9.1: the most wasted first, the first 200 only, offset or not.
            final live = [for (final g in groups) [for (final c in g) if (!trashed.contains(c['node']['id'])) c]].where((g) => g.length > 1).toList();
            final order = {for (var i = 0; i < live.length; i++) live[i]: i};
            live.sort((a, b) => b.length != a.length ? b.length - a.length : order[a]! - order[b]!);
            if (live.length > 200) live.removeRange(200, live.length);
            return http.Response(jsonEncode({'groups': [for (final g in live) {'size': 10, 'wasted_bytes': 10 * (g.length - 1), 'copies': g}], 'total_groups': live.length, 'wasted_bytes': live.fold<int>(0, (n, g) => n + 10 * (g.length - 1))}), 200);
          }
          if (r.method == 'DELETE') {
            trashed.add(r.url.pathSegments.last);
            return http.Response('', 204);
          }
          if (r.url.path.endsWith('/me/duplicates/clean')) {
            // The server compares each with the one kept (K1775): those in differs stay.
            final went = <String>[], kept = <String>[];
            for (final g in jsonDecode(r.body)['groups'] as List) {
              for (final it in g['remove'] as List) {
                compared.update(it['id'] as String, (n) => n + 1, ifAbsent: () => 1);
                (differs.contains(it['id']) ? kept : went).add(it['id'] as String);
              }
            }
            trashed.addAll(went);
            return http.Response(jsonEncode({'trashed': went, 'refused': [for (final id in kept) {'id': id, 'code': 'not_same', 'message': 'this is not the same as the one kept, byte for byte; it was not moved'}]}), 200);
          }
          return http.Response('', 404);
        }));
    setUp(() {
      differs = {};
      pages = [];
      compared = {};
      trashed = [];
      groups = [[copy('a1', 'a.txt', ''), copy('a2', 'a copy.txt', 'Old/Stuff'), copy('a3', 'a (2).txt', 'Old')], [copy('b1', 'b.txt', ''), copy('b2', 'b.txt', 'Old')]];
    });

    Future<void> open(WidgetTester tester) async {
      tester.view.physicalSize = const Size(420, 3000);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      await tester.pumpWidget(app(CleanupScreen(api: server())));
      await tester.pumpAndSettle();
    }

    testWidgets('the first copy stays unless another is chosen, and the rest go', (tester) async {
      await open(tester);
      expect(find.textContaining('2 files exist more than once'), findsOneWidget);
      await tester.tap(find.text('a.txt'));
      await tester.pumpAndSettle();
      expect(find.text('My files / Old / Stuff'), findsOneWidget);
      await tester.tap(find.byTooltip('Keep a copy.txt in Old/Stuff'));
      await tester.pump();
      await tester.tap(find.text('Trash the others'));
      await tester.pumpAndSettle();
      expect(trashed, unorderedEquals(['a1', 'a3']));
      expect(find.text('a copy.txt'), findsNothing, reason: 'the group is gone: it holds one now');
      expect(find.text('b.txt'), findsOneWidget);
    });

    testWidgets('the cache row opens its kinds, a limit to choose, and Clear (K1403)', (tester) async {
      SharedPreferences.setMockInitialValues({});
      final tmp = Directory.systemTemp.createTempSync('cache');
      addTearDown(() => tmp.deleteSync(recursive: true));
      CacheLimit.instance.place = () async => tmp;
      await open(tester);
      await tester.tap(find.byKey(const ValueKey('cache-row')));
      for (var i = 0; i < 6; i++) {
        await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 40))); // its sizes, read from the disk
        await tester.pump();
      }
      await tester.pumpAndSettle();
      for (final kind in ['Small pictures', 'Previews', 'Opened files']) {
        expect(find.text(kind), findsOneWidget, reason: kind);
      }
      expect(tester.widget<ChoiceChip>(find.byKey(const ValueKey('cache-limit-1024'))).selected, true, reason: '1 GB unless chosen');
      for (final label in ['1 GB', '5 GB', '16 GB', 'No limit']) {
        expect(find.text(label), findsOneWidget, reason: 'the choices the owner asked for (K1706)');
      }
      await tester.tap(find.byKey(const ValueKey('cache-limit-0')));
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 50)));
      await tester.pumpAndSettle();
      expect(await CacheLimit.instance.limitMb(), CacheLimit.unlimited);
      expect(find.text('Clear the cache'), findsOneWidget);
    });

    testWidgets('one row each says how many and what it frees, and a dozen at first', (tester) async {
      groups = [for (var i = 0; i < 15; i++) [copy('x$i', 'x$i.txt', ''), copy('y$i', 'y$i.txt', 'Old'), copy('z$i', 'z$i.txt', 'Old')]];
      await open(tester);
      expect(find.text('3 copies · frees 20 B'), findsNWidgets(12));
      await tester.tap(find.text('Show more (3 left)'));
      await tester.pump();
      expect(find.text('3 copies · frees 20 B'), findsNWidgets(15));
    });

    testWidgets('all of them at once, after asking', (tester) async {
      await open(tester);
      await tester.tap(find.text('Clean up all'));
      await tester.pumpAndSettle();
      expect(trashed, isEmpty);
      await tester.tap(find.text('Move to trash'));
      await tester.pumpAndSettle();
      expect(trashed, unorderedEquals(['a2', 'a3', 'b2']));
      expect(find.text('No two of your files are the same.'), findsOneWidget);
    });

    // 4210 files, and only 200 groups went (the owner, 2026-12-20): a server before 0.9.1 lists the first 200
    // only and has no cleaning job, so the app goes on until none is left. A group with a copy kept back
    // moves down the list as it wastes less; that must not hide one not yet asked about.
    testWidgets('on a server that lists 200 at a time, all of them go, page after page', (tester) async {
      groups = [
        [copy('big1', 'big.txt', ''), copy('big2', 'big.txt', 'A'), copy('big3', 'big.txt', 'B'), copy('big4', 'big.txt', 'C')],
        for (var i = 0; i < 450; i++) [copy('k$i', 'k$i.txt', ''), copy('x$i', 'k$i.txt', 'Old')],
      ];
      differs = {'big2'};
      await open(tester);
      await tester.tap(find.text('Clean up all'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Move to trash'));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 300));
      expect(trashed.toSet(), {'big3', 'big4', for (var i = 0; i < 450; i++) 'x$i'});
      expect(trashed, hasLength(452), reason: 'each once');
      expect(find.textContaining('452 moved to the trash'), findsOneWidget);
      expect(find.textContaining('1 kept: this is not the same'), findsOneWidget, reason: 'asked about once, said once');
      expect(compared.values.where((n) => n > 1), isEmpty, reason: 'each read through once: that is the slow part');
      await tester.pumpAndSettle();
      expect(pages.length, lessThan(12), reason: 'it ends: ${pages.join(',')}');
    });

    testWidgets('on such a server, with more than 200 groups whose copies all stay, it ends', (tester) async {
      groups = [for (var i = 0; i < 205; i++) [copy('k$i', 'k$i.txt', ''), copy('x$i', 'k$i.txt', 'Old')]];
      differs = {for (var i = 0; i < 205; i++) 'x$i'};
      await open(tester);
      await tester.tap(find.text('Clean up all'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Move to trash'));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 300));
      expect(trashed, isEmpty);
      expect(find.textContaining('200 kept: this is not the same'), findsOneWidget, reason: 'the 5 past the first 200 cannot be seen there');
      await tester.pumpAndSettle();
      expect(pages.length, lessThan(8), reason: 'the same page twice ends it: ${pages.join(',')}');
    }, timeout: const Timeout(Duration(seconds: 30)));

    testWidgets('a copy the server finds not the same, byte for byte, stays, and the notice says so (K1775)', (tester) async {
      differs = {'a3'};
      await open(tester);
      await tester.tap(find.text('Clean up all'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Move to trash'));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 300));
      expect(trashed, unorderedEquals(['a2', 'b2']));
      expect(find.textContaining('1 kept: this is not the same as the one kept'), findsOneWidget);
      await tester.pumpAndSettle();
    });

    testWidgets('a copy to keep that went elsewhere meanwhile leaves that group alone', (tester) async {
      await open(tester);
      await tester.tap(find.text('a.txt'));
      await tester.pumpAndSettle();
      await tester.tap(find.byTooltip('Keep a copy.txt in Old/Stuff'));
      await tester.pump();
      trashed.add('a2'); // from another device, after this page read the list
      await tester.tap(find.text('Trash the others'));
      await tester.pumpAndSettle();
      expect(trashed, ['a2'], reason: 'it asked again before moving anything');
    });
  });

  testWidgets('an address without http on a plain server says what to do, not nothing', (tester) async {
    final client = MockClient((r) async => throw const HandshakeException('WRONG_VERSION_NUMBER'));
    await tester.pumpWidget(app(LoginScreen(makeApi: (s) => Api(s, client: client), onSignedIn: (_, _) {})));
    await tester.enterText(find.byType(TextField).at(0), '192.168.1.5:8080');
    await tester.tap(find.byType(FilledButton));
    await tester.pumpAndSettle();
    expect(find.textContaining('write http:// in front of it'), findsOneWidget);
  });

  testWidgets('what goes wrong after signing in is said too', (tester) async {
    final client = MockClient((r) async => http.Response(jsonEncode({'user': {'username': 'a'}, 'root_id': 'r'}), 200, headers: {'set-cookie': 'kept_session=tok'}));
    await tester.pumpWidget(app(LoginScreen(makeApi: (s) => Api(s, client: client), onSignedIn: (_, _) async => throw StateError('no'))));
    await tester.enterText(find.byType(TextField).at(0), 'k.example');
    await tester.tap(find.byType(FilledButton));
    await tester.pumpAndSettle();
    expect(find.text('Something went wrong'), findsOneWidget);
  });

  testWidgets('a wrong password shows the message', (tester) async {
    final client = MockClient((r) async => http.Response(jsonEncode({'error': {'code': 'bad_credentials', 'message': 'wrong username or password'}}), 401));
    await tester.pumpWidget(app(LoginScreen(makeApi: (s) => Api(s, client: client), onSignedIn: (_, _) {})));
    await tester.enterText(find.byType(TextField).at(0), 'k.example');
    await tester.tap(find.byType(FilledButton));
    await tester.pumpAndSettle();
    expect(find.text('wrong username or password'), findsOneWidget);
  });

  testWidgets('without an address the page asks for one', (tester) async {
    await tester.pumpWidget(app(LoginScreen(onSignedIn: (_, _) {})));
    for (final typed in ['', '  ']) {
      await tester.enterText(find.byType(TextField).at(0), typed);
      await tester.tap(find.byType(FilledButton));
      await tester.pumpAndSettle();
      expect(find.text('Enter the server address first.'), findsOneWidget);
    }
  });

  testWidgets('files are listed, folders open', (tester) async {
    final client = MockClient((r) async {
      if (r.url.path.contains('/nodes/root/')) {
        return http.Response(jsonEncode({'items': [
          {'id': 'd', 'name': 'Photos', 'kind': 'dir', 'size': 0, 'rev': 1, 'mtime': 0},
          {'id': 'f', 'name': 'notes.txt', 'kind': 'file', 'size': 2048, 'mime': 'text/plain', 'rev': 1, 'mtime': 0},
        ]}), 200);
      }
      return http.Response(jsonEncode({'items': []}), 200);
    });
    await tester.pumpWidget(app(FilesScreen(api: Api('https://k', token: 't', client: client), folderId: 'root', title: 'My files')));
    await tester.pumpAndSettle();
    expect(find.text('Photos'), findsOneWidget);
    expect(find.textContaining('2.0 KB'), findsOneWidget);
    await tester.tap(find.text('Photos'));
    await tester.pumpAndSettle();
    expect(find.text('This folder is empty'), findsOneWidget);
  });

  testWidgets('hidden files wait behind the menu at the top, the choice kept on the phone (2026-12-09)', (tester) async {
    SharedPreferences.setMockInitialValues({});
    HiddenFiles.instance = HiddenFiles();
    final client = MockClient((r) async {
      if (r.url.path.contains('/nodes/root/')) {
        return http.Response(jsonEncode({'items': [
          {'id': 'g', 'name': '.git', 'kind': 'dir', 'size': 0, 'rev': 1, 'mtime': 0},
          {'id': 'e', 'name': '.env', 'kind': 'file', 'size': 3, 'mime': 'text/plain', 'rev': 1, 'mtime': 0},
          {'id': 'f', 'name': 'notes.txt', 'kind': 'file', 'size': 2048, 'mime': 'text/plain', 'rev': 1, 'mtime': 0},
          {'id': 'o', 'name': 'Only dots', 'kind': 'dir', 'size': 0, 'rev': 1, 'mtime': 0},
        ]}), 200);
      }
      if (r.url.path.contains('/nodes/o/')) return http.Response(jsonEncode({'items': [{'id': 'x', 'name': '.hidden', 'kind': 'file', 'size': 1, 'mime': 'text/plain', 'rev': 1, 'mtime': 0}]}), 200);
      return http.Response(jsonEncode({'items': []}), 200);
    });
    await tester.pumpWidget(app(FilesScreen(api: Api('https://k', token: 't', client: client), folderId: 'root', title: 'My files')));
    await tester.pumpAndSettle();
    expect(find.text('notes.txt'), findsOneWidget);
    expect(find.text('.git'), findsNothing, reason: 'hidden, as a file manager has them');
    expect(find.text('.env'), findsNothing);
    await tester.tap(find.byKey(const ValueKey('folder-more')));
    await tester.pumpAndSettle();
    expect(find.text('Show hidden files'), findsOneWidget);
    // An empty box while off, as on the web: it reads as a thing to tick (the owner, 2026-12-09).
    expect(find.byIcon(LucideIcons.square), findsOneWidget);
    expect(find.byIcon(LucideIcons.squareCheck), findsNothing);
    await tester.tap(find.text('Show hidden files'));
    await tester.pumpAndSettle();
    expect(find.text('.git'), findsOneWidget);
    expect(find.text('.env'), findsOneWidget);
    expect((await SharedPreferences.getInstance()).getBool('files-hidden-shown'), true);
    await tester.tap(find.byKey(const ValueKey('folder-more')));
    await tester.pumpAndSettle();
    expect(find.byIcon(LucideIcons.squareCheck), findsOneWidget);
    expect(tester.getSemantics(find.text('Show hidden files')), isSemantics(isChecked: true, hasCheckedState: true));
    await tester.tap(find.text('Show hidden files'));
    await tester.pumpAndSettle();
    expect(find.text('.env'), findsNothing);
    await tester.tap(find.text('Only dots'));
    await tester.pumpAndSettle();
    expect(find.text('Only hidden items here'), findsOneWidget, reason: 'not said to be empty');
    expect(find.text('This folder is empty'), findsNothing);
    // Another time the app opens: as it was left.
    SharedPreferences.setMockInitialValues({'files-hidden-shown': true});
    HiddenFiles.instance = HiddenFiles();
    await tester.pumpWidget(const SizedBox());
    await tester.pumpWidget(app(FilesScreen(api: Api('https://k', token: 't', client: client), folderId: 'root', title: 'My files')));
    await tester.pumpAndSettle();
    expect(find.text('.env'), findsOneWidget);
    HiddenFiles.instance = HiddenFiles();
  });

  test('AMOLED black is black, and a stored choice from before still means the same', () {
    expect(KB.amoled.bg, const Color(0xFF000000));
    expect(AppTheme.values.map((e) => e.index), [0, 1, 2, 3]);
    expect((AppTheme.system.index, AppTheme.light.index, AppTheme.dark.index), (ThemeMode.system.index, ThemeMode.light.index, ThemeMode.dark.index));
  });

  group('opening the app', () {
    Future<void> open(WidgetTester tester, http.Response Function() server) async {
      SharedPreferences.setMockInitialValues({});
      final session = _SavedSession(Api('https://k.example.org', token: 't', client: MockClient((_) async => server())));
      await tester.runAsync(() async {
        await tester.pumpWidget(app(Start(session: session)));
        await Future<void>.delayed(const Duration(milliseconds: 200));
      });
      await tester.pump();
    }

    testWidgets('a server out of reach is not a sign-out', (tester) async {
      await open(tester, () => throw http.ClientException('no route'));
      expect(find.textContaining('cannot be reached'), findsOneWidget);
      expect(find.textContaining('still signed in'), findsOneWidget);
      expect(find.byType(LoginScreen), findsNothing);
      await tester.pumpWidget(const SizedBox());
    });

    testWidgets('after an update what is new is told once, and not to who came with a file', (tester) async {
      Object? shared;
      tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(platform, (c) async => c.method == 'takeShared' ? shared : null);
      const net = MethodChannel('dev.fluttercommunity.plus/connectivity');
      tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(net, (_) async => ['wifi']);
      const changes = EventChannel('dev.fluttercommunity.plus/connectivity_status');
      tester.binding.defaultBinaryMessenger.setMockStreamHandler(changes, MockStreamHandler.inline(onListen: (_, _) {}));
      addTearDown(() {
        tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(platform, null);
        tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(net, null);
        tester.binding.defaultBinaryMessenger.setMockStreamHandler(changes, null);
      });
      http.Response server(http.Request r) => r.url.path == '/api/v1/me'
          ? http.Response(jsonEncode({'user': {'username': 'ada'}, 'root_id': 'root'}), 200)
          : http.Response(jsonEncode({'error': {'code': 'not_found', 'message': 'no'}}), 404);
      final off = find.text('What’s new');
      Future<void> again() async {
        await tester.pumpWidget(const SizedBox());
        await tester.runAsync(() async {
          await tester.pumpWidget(MaterialApp(navigatorKey: navigator, theme: themeOf(KB.dark, Brightness.dark), home: Start(session: _SavedSession(Api('https://k.example.org', token: 't', client: MockClient((r) async => server(r)))))));
          await Future<void>.delayed(const Duration(milliseconds: 200));
        });
        for (var i = 0; i < 10; i++) {
          await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 20)));
          await tester.pump(const Duration(milliseconds: 100));
        }
      }

      SharedPreferences.setMockInitialValues({WhatsNew.seenKey: WhatsNew.number - 1});
      shared = {'files': <Object>[], 'text': true};
      await again();
      expect(off, findsNothing, reason: 'came to send something');
      shared = null;
      await again();
      expect(off, findsOneWidget);
      await tester.tap(find.byKey(const ValueKey('whats-new-ok')));
      await tester.pump(const Duration(seconds: 1));
      await again();
      expect(off, findsNothing, reason: 'told already');
      await tester.pumpWidget(const SizedBox());
      BackupMonitor.instance.unwatch();
      await tester.pump(const Duration(minutes: 1));
    });

    testWidgets('a server without its disk says so in its own words', (tester) async {
      await open(tester, () => http.Response(jsonEncode({'error': {'code': 'storage_offline', 'message': 'the disk with your files is not available right now'}}), 503));
      expect(find.textContaining('the disk with your files'), findsOneWidget);
      expect(find.byType(LoginScreen), findsNothing);
      await tester.pumpWidget(const SizedBox());
    });

    testWidgets('a sign-in the server refuses goes to the sign-in screen', (tester) async {
      await open(tester, () => http.Response(jsonEncode({'error': {'code': 'unauthenticated', 'message': 'sign in'}}), 401));
      expect(find.byType(LoginScreen), findsOneWidget);
    });
  });

  group('the video screen', () {
    const bar = SizedBox(key: ValueKey('bar'), height: 40, width: double.infinity);
    const buttons = SizedBox(key: ValueKey('buttons'), height: 60, width: 200);

    Future<void> show(WidgetTester tester, double shape, {TransformationController? view}) async {
      tester.view.physicalSize = const Size(400, 800);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      await tester.pumpWidget(app(Scaffold(body: VideoLayout(picture: AspectRatio(aspectRatio: shape, child: const ColoredBox(key: ValueKey('picture'), color: Colors.red)), view: view, buttons: buttons, bar: bar, visible: true))));
    }

    for (final (name, shape) in [('wide', 16 / 9), ('tall', 9 / 16)]) {
      testWidgets('a $name video has its bar at the bottom of the screen and its buttons in the middle', (tester) async {
        await show(tester, shape);
        expect(tester.getBottomLeft(find.byKey(const ValueKey('bar'))).dy, greaterThan(740));
        expect(tester.getCenter(find.byKey(const ValueKey('buttons'))).dy, closeTo(400, 2));
        expect(tester.getCenter(find.byKey(const ValueKey('picture'))).dy, closeTo(400, 2));
      });
    }

    testWidgets('two fingers zoom the picture and leave the buttons alone', (tester) async {
      final view = TransformationController();
      addTearDown(view.dispose);
      await show(tester, 16 / 9, view: view);
      final picture = find.byKey(const ValueKey('picture'));
      final before = tester.getBottomRight(picture).dx - tester.getTopLeft(picture).dx;
      final mid = tester.getCenter(picture);
      final one = await tester.startGesture(mid - const Offset(40, 0), pointer: 1);
      final two = await tester.startGesture(mid + const Offset(40, 0), pointer: 2);
      await tester.pump();
      for (var i = 0; i < 4; i++) {
        await one.moveBy(const Offset(-25, 0));
        await two.moveBy(const Offset(25, 0));
        await tester.pump();
      }
      await one.up();
      await two.up();
      await tester.pumpAndSettle();
      expect(tester.getBottomRight(picture).dx - tester.getTopLeft(picture).dx, greaterThan(before * 1.5));
      expect(tester.getSize(find.byKey(const ValueKey('buttons'))).width, 200);
      expect(tester.getCenter(find.byKey(const ValueKey('buttons'))).dy, closeTo(400, 2));
    });

    testWidgets('a film drawn through a texture is sought to its start once before it plays (K537)', (tester) async {
      final film = _Film(const Size(1920, 1080));
      await tester.pumpWidget(app(Scaffold(body: VideoPage(open: () async => film, active: true))));
      await tester.pump();
      await tester.pump();
      expect(film.seeks, 1);
      expect(film.value.isPlaying, true);
      await tester.pumpWidget(const SizedBox());
      await tester.pump(const Duration(seconds: 5));
    });

    testWidgets('the small window closed with its X stops the film (K1105)', (tester) async {
      final film = _Film(const Size(1920, 1080));
      await tester.pumpWidget(app(Scaffold(body: VideoPage(open: () async => film, active: true))));
      await tester.pump();
      await tester.pump();
      expect(film.value.isPlaying, true);
      pipClosed.value++;
      await tester.pump();
      expect(film.value.isPlaying, false);
      await tester.pumpWidget(const SizedBox());
      await tester.pump(const Duration(seconds: 5));
    });

    testWidgets('loading after a jump shows a ring, not the Play of a pause, and plays on (K1402)', (tester) async {
      final film = _Film(const Size(1920, 1080));
      await tester.pumpWidget(app(Scaffold(body: VideoPage(open: () async => film, active: true))));
      await tester.pump();
      await tester.pump();
      expect(film.value.isPlaying, true);
      // The player stops a moment to load what the jump asked for.
      film.value = film.value.copyWith(isPlaying: false, isBuffering: true);
      await tester.pump();
      expect(find.byKey(const ValueKey('video-loading')), findsOneWidget);
      expect(find.byIcon(Icons.play_arrow_rounded), findsNothing, reason: 'not the look of a pause');
      film.value = film.value.copyWith(isPlaying: true, isBuffering: false);
      await tester.pump();
      expect(find.byKey(const ValueKey('video-loading')), findsNothing);
      expect(find.byIcon(Icons.pause_rounded), findsOneWidget);
      // Paused by hand while loading: Play, no ring.
      await tester.tap(find.byIcon(Icons.pause_rounded));
      film.value = film.value.copyWith(isBuffering: true);
      await tester.pump();
      expect(find.byIcon(Icons.play_arrow_rounded), findsOneWidget);
      expect(find.byKey(const ValueKey('video-loading')), findsNothing);
      await tester.pumpWidget(const SizedBox());
      await tester.pump(const Duration(seconds: 5));
    });

    testWidgets('one tap brings the buttons at once and the next takes them away, quickly, as YouTube does (the owner, 2026-12-12)', (tester) async {
      tester.view.physicalSize = const Size(400, 800);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      final film = _Film(const Size(1920, 1080));
      await tester.pumpWidget(app(Scaffold(body: VideoPage(open: () async => film, active: true))));
      await tester.pump();
      await tester.pump();
      double shown() => tester.widget<AnimatedOpacity>(find.ancestor(of: find.byKey(const ValueKey('video-play')), matching: find.byType(AnimatedOpacity)).first).opacity;
      expect(shown(), 1);
      await tester.tapAt(const Offset(200, 150));
      await tester.pump(); // one frame: no waiting for a second tap that may come
      expect(shown(), 0);
      await tester.pump(const Duration(milliseconds: 400));
      await tester.tapAt(const Offset(200, 150));
      await tester.pump();
      expect(shown(), 1);
      final fade = tester.widget<AnimatedOpacity>(find.ancestor(of: find.byKey(const ValueKey('video-play')), matching: find.byType(AnimatedOpacity)).first).duration;
      expect(fade.inMilliseconds, lessThanOrEqualTo(150), reason: 'in and out quickly');
      // A film on its way: a shade over the picture, under the buttons, so they read on a bright one.
      // Half as dark as it was: the film is watched through it (the owner, 2026-12-23).
      final shade = tester.widget<DecoratedBox>(find.descendant(of: find.byKey(const ValueKey('video-shade')), matching: find.byType(DecoratedBox))).decoration as BoxDecoration;
      expect((shade.gradient! as LinearGradient).colors.map((c) => c.a), everyElement(inInclusiveRange(.1, .31)));
      await tester.pumpWidget(const SizedBox());
      await tester.pump(const Duration(seconds: 5));
    });

    testWidgets('a double tap on the right third goes on 10 s, on the left back, and taps in a row add up (K721)', (tester) async {
      tester.view.physicalSize = const Size(400, 800);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      final film = _Film(const Size(1920, 1080));
      await tester.pumpWidget(app(Scaffold(body: VideoPage(open: () async => film, active: true))));
      await tester.pump();
      await tester.pump();
      await film.seekTo(const Duration(seconds: 30));
      Future<void> twice(Offset at) async {
        await tester.tapAt(at);
        await tester.pump(const Duration(milliseconds: 60));
        await tester.tapAt(at);
        await tester.pump(const Duration(milliseconds: 60));
      }
      await twice(const Offset(330, 400));
      expect(film.value.position, const Duration(seconds: 40));
      expect(find.byKey(const ValueKey('jumped')), findsOneWidget);
      expect(find.descendant(of: find.byKey(const ValueKey('jumped')), matching: find.text('10 s')), findsOneWidget);
      // Then, as on YouTube, each tap on that side adds ten more while it shows (the owner, 2026-12-12).
      await tester.tapAt(const Offset(330, 400));
      await tester.pump(const Duration(milliseconds: 60));
      expect(film.value.position, const Duration(seconds: 50));
      expect(find.descendant(of: find.byKey(const ValueKey('jumped')), matching: find.text('20 s')), findsOneWidget, reason: 'in a row they add up');
      // It comes in softly, and goes softly a moment later (K1752).
      await tester.pump(const Duration(milliseconds: 150));
      expect(tester.widget<FadeTransition>(find.descendant(of: find.byKey(const ValueKey('jumped')), matching: find.byType(FadeTransition))).opacity.value, 1);
      await tester.pump(const Duration(milliseconds: 850));
      await tester.pump(const Duration(milliseconds: 100)); // the fading's frames
      final going = tester.widget<FadeTransition>(find.descendant(of: find.byKey(const ValueKey('jumped')), matching: find.byType(FadeTransition))).opacity.value;
      expect(going, inExclusiveRange(0, 1), reason: 'fading, not gone at once');
      expect(find.descendant(of: find.byKey(const ValueKey('jumped')), matching: find.text('20 s')), findsOneWidget, reason: 'it says the same while it goes');
      await tester.pump(const Duration(milliseconds: 400));
      expect(find.byKey(const ValueKey('jumped')), findsNothing, reason: 'it goes after a moment');
      await twice(const Offset(70, 400));
      expect(film.value.position, const Duration(seconds: 40));
      await film.seekTo(const Duration(seconds: 4));
      await tester.pump(const Duration(seconds: 1));
      await twice(const Offset(70, 400));
      expect(film.value.position, Duration.zero, reason: 'not before the start');
      await film.seekTo(const Duration(seconds: 55));
      await twice(const Offset(330, 400));
      expect(film.value.position, const Duration(minutes: 1), reason: 'not past the end');
      await film.seekTo(const Duration(seconds: 30));
      await tester.pump(const Duration(seconds: 1));
      await twice(const Offset(200, 400));
      expect(film.value.position, const Duration(seconds: 30), reason: 'the middle third is the buttons\'');
      // A single tap still shows and hides the bars, once the double tap's wait is over.
      await tester.pump(const Duration(seconds: 1));
      await tester.pumpWidget(const SizedBox());
      await tester.pump(const Duration(seconds: 5));
    });

    testWidgets('a film may become a small window only while it plays and that was chosen; leaving pauses it unless chosen (K722)', (tester) async {
      SharedPreferences.setMockInitialValues({});
      videoPip.value = false;
      videoAway.value = false;
      final said = <Map<Object?, Object?>>[];
      tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(platform, (c) async {
        if (c.method == 'pip') said.add(c.arguments as Map<Object?, Object?>);
        return null;
      });
      addTearDown(() => tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(platform, null));
      final film = _Film(const Size(1920, 1080));
      await tester.pumpWidget(app(MediaFrame(bar: AppBar(), child: VideoPage(open: () async => film, active: true))));
      await tester.pump();
      await tester.pump();
      expect(film.value.isPlaying, true);
      expect(said.where((m) => m['on'] == true), isEmpty, reason: 'not until chosen');
      await chooseVideo(videoPip, true);
      await tester.pump();
      expect(said.last, {'on': true, 'w': 1920, 'h': 1080});
      await film.pause();
      await tester.pump();
      expect(said.last['on'], false, reason: 'a paused film does not');
      await film.play();
      await tester.pump();
      expect(said.last['on'], true);
      // In the small window only the picture: the bars go, and leaving does not pause it.
      inPip.value = true;
      await tester.pump();
      expect(tester.state<MediaFrameState>(find.byType(MediaFrame)).shown, false);
      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
      expect(film.value.isPlaying, true);
      inPip.value = false;
      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
      await tester.pump();
      // Not chosen: the screen going off pauses it, coming back plays it on.
      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.paused);
      expect(film.value.isPlaying, false);
      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
      expect(film.value.isPlaying, true);
      // Chosen: it goes on.
      await chooseVideo(videoAway, true);
      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.paused);
      expect(film.value.isPlaying, true);
      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
      await tester.pumpWidget(const SizedBox());
      expect(said.last['on'], false, reason: 'gone with the page');
      videoPip.value = false;
      videoAway.value = false;
      await tester.pump(const Duration(seconds: 5));
    });

    // 2026-12-23, the owner, about falling asleep to films: in the small window, then the screen off, the next film
    // never came, as nothing is drawn then; the music player goes on with them.
    testWidgets('in the small window, the screen going off lets it play on when that was chosen, and pauses it when not', (tester) async {
      SharedPreferences.setMockInitialValues({});
      final away = ValueNotifier(true), handed = <VideoPlayerController>[];
      var backs = 0;
      final film = _Film(const Size(1920, 1080));
      void now(AppLifecycleState s) => tester.binding.handleAppLifecycleStateChanged(s);
      await tester.pumpWidget(app(MediaFrame(bar: AppBar(), child: VideoPage(open: () async => film, active: true, pip: ValueNotifier(true), away: away, onAway: handed.add, onBack: () async {
        backs++;
        return null;
      }))));
      await tester.pump();
      await tester.pump();
      addTearDown(() => inPip.value = false);
      inPip.value = true;
      now(AppLifecycleState.inactive);
      expect((handed.length, film.value.isPlaying), (0, true), reason: 'in the small window it plays');
      await film.seekTo(const Duration(seconds: 20));
      final seeks = film.seeks;
      now(AppLifecycleState.paused);
      expect((handed.single, film.value.isPlaying), (film, true), reason: 'the same player, untouched: a change of players was heard');
      // The screen on again: the small window is there, and the app is not quite.
      now(AppLifecycleState.inactive);
      await tester.pump();
      expect((backs, film.value.isPlaying, film.value.position, film.seeks), (1, true, const Duration(seconds: 20), seeks), reason: 'and no jump on the way back');
      now(AppLifecycleState.resumed);
      await tester.pump();
      expect(backs, 1);

      away.value = false;
      now(AppLifecycleState.inactive);
      expect(film.value.isPlaying, true);
      now(AppLifecycleState.paused);
      expect((handed.length, film.value.isPlaying), (1, false));
      now(AppLifecycleState.inactive);
      expect(film.value.isPlaying, true);

      // Closed with its X: it stops, and nothing goes on unheard behind.
      away.value = true;
      inPip.value = false;
      pipClosed.value++;
      now(AppLifecycleState.paused);
      expect((handed.length, film.value.isPlaying), (1, false));
      now(AppLifecycleState.resumed);
      await tester.pumpWidget(const SizedBox());
      await tester.pump(const Duration(seconds: 5));
    });

    // 2026-12-23, the owner: back from the background the middle showed Play over a film that went on; a tap made it
    // the two lines and stopped nothing.
    testWidgets('the middle button follows what the film does, whoever paused it or had it play', (tester) async {
      SharedPreferences.setMockInitialValues({});
      final film = _Film(const Size(1920, 1080));
      await tester.pumpWidget(app(MediaFrame(bar: AppBar(), child: VideoPage(open: () async => film, active: true))));
      await tester.pump();
      await tester.pump();
      String shown() => [for (final word in ['Play', 'Pause']) if (tester.widget<Semantics>(find.descendant(of: find.byKey(const ValueKey('video-play')), matching: find.byType(Semantics)).first).properties.label == word) word].join();
      expect(shown(), 'Pause');
      await film.pause(); // from the notification, or by the phone for a call
      await tester.pump();
      expect(shown(), 'Play');
      await film.play();
      await tester.pump();
      expect(shown(), 'Pause');
      await tester.tap(find.byKey(const ValueKey('video-play')));
      await tester.pump();
      expect((film.value.isPlaying, shown()), (false, 'Play'));
      await tester.pumpWidget(const SizedBox());
      await tester.pump(const Duration(seconds: 5));
    });

    testWidgets('Repeat begins the film again at its end, and goes with no next film', (tester) async {
      SharedPreferences.setMockInitialValues({});
      addTearDown(() => videoRepeat.value = videoInOrder.value = false);
      await chooseVideo(videoInOrder, true);
      await chooseVideo(videoRepeat, true);
      expect((videoRepeat.value, videoInOrder.value), (true, false));
      videoRepeat.value = videoInOrder.value = false;
      await loadVideoChoices();
      expect((videoRepeat.value, videoInOrder.value), (true, false), reason: 'kept');
      var ended = 0;
      final film = _Film(const Size(1920, 1080));
      await tester.pumpWidget(app(MediaFrame(bar: AppBar(), child: VideoPage(open: () async => film, active: true, onEnded: () => ended++))));
      await tester.pump();
      await tester.pump();
      for (var i = 0; i < 2; i++) {
        film.finish();
        await tester.pump();
        expect((ended, film.value.isPlaying, film.value.position), (0, true, Duration.zero));
        film.value = film.value.copyWith(isCompleted: false, position: const Duration(seconds: 5));
        await tester.pump();
      }
      await chooseVideo(videoInOrder, true);
      expect(videoRepeat.value, false);
      film.finish();
      await tester.pump();
      expect((ended, film.value.isPlaying), (1, false));
      await tester.pumpWidget(const SizedBox());
      await tester.pump(const Duration(seconds: 5));
    });

    testWidgets('its menu turns one of the two off as the other goes on, and they are both seen to', (tester) async {
      SharedPreferences.setMockInitialValues({});
      addTearDown(() => videoRepeat.value = videoInOrder.value = false);
      videoInOrder.value = true;
      await tester.pumpWidget(app(const Scaffold(body: LockedVideoMenu())));
      await tester.tap(find.byKey(const ValueKey('locked-video-menu')));
      await tester.pumpAndSettle();
      bool on(String label) => tester.widget<MenuTileButton>(find.byKey(ValueKey('menu-tile-$label'))).on;
      expect((on('Play the next'), on('Repeat')), (true, false));
      await tester.tap(find.text('Repeat'));
      await tester.pumpAndSettle();
      expect((on('Play the next'), on('Repeat')), (false, true));
      expect((videoInOrder.value, videoRepeat.value), (false, true));
    });

    group('and the bars around it', () {
      late List<MethodCall> phone;
      const title = 'film.mp4';

      Future<_Film> open(WidgetTester tester, {Size shape = const Size(1920, 1080), ValueNotifier<bool>? active}) async {
        tester.view.physicalSize = const Size(400, 800);
        tester.view.devicePixelRatio = 1;
        addTearDown(tester.view.reset);
        phone = [];
        tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(SystemChannels.platform, (c) async {
          phone.add(c);
          return null;
        });
        addTearDown(() => tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(SystemChannels.platform, null));
        final film = _Film(shape);
        final on = active ?? ValueNotifier(true);
        await tester.pumpWidget(app(Builder(
          builder: (c) => TextButton(
            onPressed: () => Navigator.push(c, MaterialPageRoute(builder: (_) => MediaFrame(bar: AppBar(title: const Text(title)), child: ValueListenableBuilder(valueListenable: on, builder: (_, a, _) => VideoPage(open: () async => film, active: a))))),
            child: const Text('go'),
          ),
        )));
        await tester.tap(find.text('go'));
        await tester.pump();
        await tester.pump(const Duration(milliseconds: 400));
        return film;
      }

      bool barShown(WidgetTester tester) => tester.widget<AnimatedOpacity>(find.ancestor(of: find.byType(AppBar), matching: find.byType(AnimatedOpacity)).first).opacity == 1;
      // Manual has a call of its own, naming the bars to show.
      String lastMode() {
        final c = phone.lastWhere((c) => c.method.startsWith('SystemChrome.setEnabledSystemUI'));
        return c.method.endsWith('Overlays') ? 'all bars: ${(c.arguments as List).length}' : c.arguments as String;
      }

      Iterable<List<Object?>> turns() => phone.where((c) => c.method == 'SystemChrome.setPreferredOrientations').map((c) => c.arguments as List<Object?>);

      testWidgets('go away with the controls, the phone\'s too, and a tap brings them back', (tester) async {
        await open(tester);
        expect(barShown(tester), isTrue);
        await tester.pump(const Duration(seconds: 3));
        expect(barShown(tester), isFalse);
        await tester.pump(const Duration(milliseconds: 300));
        expect(lastMode(), 'SystemUiMode.immersiveSticky');
        await tester.tapAt(const Offset(200, 300));
        await tester.pump(const Duration(milliseconds: 400));
        expect(barShown(tester), isTrue);
        expect(lastMode(), 'SystemUiMode.edgeToEdge');
        await tester.pump(const Duration(seconds: 4));
      });

      testWidgets('stay while the film is paused', (tester) async {
        final film = await open(tester);
        await film.pause();
        await tester.pump(const Duration(seconds: 10));
        expect(barShown(tester), isTrue);
      });

      testWidgets('hide only after the finger leaves the seek bar', (tester) async {
        await open(tester);
        final finger = await tester.startGesture(tester.getCenter(find.byType(SeekBar)));
        await tester.pump(const Duration(seconds: 4));
        expect(barShown(tester), isTrue);
        await finger.up();
        await tester.pump(const Duration(milliseconds: 2900));
        expect(barShown(tester), isTrue);
        await tester.pump(const Duration(milliseconds: 100));
        expect(barShown(tester), isFalse);
      });

      testWidgets('come back when the film ends', (tester) async {
        final film = await open(tester);
        await tester.pump(const Duration(seconds: 3));
        expect(barShown(tester), isFalse);
        film.finish();
        await tester.pump();
        expect(barShown(tester), isTrue);
      });

      testWidgets('are not hidden by a film that has left the screen', (tester) async {
        final active = ValueNotifier(true);
        await open(tester, active: active);
        active.value = false;
        await tester.pump();
        await tester.pump(const Duration(seconds: 4));
        expect(barShown(tester), isTrue);
      });

      testWidgets('are given back when the screen closes', (tester) async {
        await open(tester);
        await tester.pump(const Duration(seconds: 3));
        await tester.pump(const Duration(milliseconds: 300));
        expect(lastMode(), 'SystemUiMode.immersiveSticky');
        tester.state<NavigatorState>(find.byType(Navigator)).pop();
        await tester.pumpAndSettle();
        expect(lastMode(), 'all bars: 2');
      });

      testWidgets('a wide film can be laid on its side, and back leaves that first', (tester) async {
        await open(tester);
        await tester.tap(find.byTooltip('Full screen'));
        await tester.pump();
        expect(turns().last, ['DeviceOrientation.landscapeLeft', 'DeviceOrientation.landscapeRight']);
        await tester.binding.handlePopRoute();
        await tester.pump(const Duration(milliseconds: 400));
        expect(turns().last, isEmpty);
        expect(find.text(title), findsOneWidget, reason: 'still on the film');
        await tester.binding.handlePopRoute();
        await tester.pumpAndSettle();
        expect(find.text('go'), findsOneWidget);
      });

      testWidgets('a turned film does not stay turned after the screen closes', (tester) async {
        await open(tester);
        await tester.tap(find.byTooltip('Full screen'));
        await tester.pump();
        tester.state<NavigatorState>(find.byType(Navigator)).pop();
        await tester.pumpAndSettle();
        expect(turns().last, isEmpty);
      });

      testWidgets('a tall film has nothing to lay on its side', (tester) async {
        await open(tester, shape: const Size(1080, 1920));
        expect(find.byTooltip('Full screen'), findsNothing);
        await tester.pump(const Duration(seconds: 4));
      });
    });
  });

  testWidgets('words can be found in a text file, and gone through', (tester) async {
    final api = Api('https://k', token: 't', client: MockClient((_) async => http.Response('one Two two three two', 200)));
    await tester.pumpWidget(app(TextScreen(api: api, node: Node('a', 'a.txt', false, 5, 'text/plain', 1, 0))));
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('Find in this file'));
    await tester.pump();
    await tester.enterText(find.byType(TextField), 'two');
    await tester.pump();
    expect(find.text('1/3'), findsOneWidget, reason: 'whatever the case');
    await tester.tap(find.byTooltip('Next'));
    await tester.pump();
    expect(find.text('2/3'), findsOneWidget);
    await tester.tap(find.byTooltip('Previous'));
    await tester.tap(find.byTooltip('Previous'));
    await tester.pump();
    expect(find.text('3/3'), findsOneWidget, reason: 'round to the last');
    await tester.enterText(find.byType(TextField), 'nothing');
    await tester.pump();
    expect(find.text('0'), findsOneWidget);
  });

  testWidgets('the find box takes the keyboard even when the page held it (K1604)', (tester) async {
    // A PDF takes the focus on every touch; autofocus alone then left the box shut.
    final api = Api('https://k', token: 't', client: MockClient((_) async => http.Response('one two', 200)));
    final page = FocusNode();
    addTearDown(page.dispose);
    await tester.pumpWidget(app(Column(children: [
      Focus(focusNode: page, child: const SizedBox(height: 1)),
      Expanded(child: TextScreen(api: api, node: Node('a', 'a.txt', false, 5, 'text/plain', 1, 0))),
    ])));
    await tester.pumpAndSettle();
    page.requestFocus();
    await tester.pump();
    await tester.tap(find.byTooltip('Find in this file'));
    await tester.pump();
    await tester.pump();
    expect(tester.widget<TextField>(find.byKey(const ValueKey('find-field'))).focusNode!.hasFocus, isTrue);
  });

  group('the map', () {
    test('knows where places fall', () {
      expect(worldOf(0, 0).dx, closeTo(.5, 1e-9));
      expect(worldOf(0, 0).dy, closeTo(.5, 1e-9));
      expect(worldOf(0, 180).dx, closeTo(1, 1e-9));
      expect(worldOf(41, 29).dy, lessThan(.5), reason: 'north is up');
      expect(worldOf(-41, 29).dy, greaterThan(.5));
    });

    test('photos close together are one dot, and those far away none', () {
      final near = [PhotoPlace('a', 1, 41.0, 29.0), PhotoPlace('b', 1, 41.0001, 29.0001)];
      final far = PhotoPlace('c', 1, -33.0, 151.0);
      final center = worldOf(41, 29);
      final dots = dotsOf([...near, far], center, 10, const Size(400, 800));
      expect(dots, hasLength(1));
      expect(dots.single.items, hasLength(2));
      // 11 m apart: at level 20 they are 75 pixels apart, more than a cell, so two dots whatever the grid.
      final closer = dotsOf(near, center, 20, const Size(400, 800));
      expect(closer, hasLength(2), reason: 'zooming in parts them');
    });

    test('moving the map never splits or joins dots; only a whole zoom level does', () {
      // Photos spread over a few kilometres, which at zoom 12 fall into several cells.
      final places = [for (var i = 0; i < 60; i++) PhotoPlace('p$i', 1, 41.0 + (i % 6) * .004, 29.0 + (i ~/ 6) * .004)];
      List<int> counts(Offset center, double zoom) => (dotsOf(places, center, zoom, const Size(4000, 4000)).map((d) => d.items.length).toList()..sort());
      final home = worldOf(41.01, 29.02);
      final here = counts(home, 12);
      for (final by in [const Offset(.00001, 0), const Offset(0, .00002), const Offset(-.00003, .00001)]) {
        expect(counts(home + by, 12), here, reason: 'moved by $by');
      }
      expect(counts(home, 12.4), here, reason: 'a pinch within the level keeps them');
    });

    testWidgets('asks nothing of a third party until it is chosen', (tester) async {
      SharedPreferences.setMockInitialValues({});
      final asked = <String>[];
      final api = Api('https://k', token: 't', client: MockClient((r) async {
        asked.add(r.url.host);
        return http.Response(jsonEncode({'items': [{'id': 'a', 'rev': 1, 'lat': 41.0, 'lon': 29.0}]}), 200);
      }));
      await tester.pumpWidget(app(MapScreen(api: api)));
      await tester.pumpAndSettle();
      expect(find.text('Show the map'), findsOneWidget);
      expect(find.byType(Image), findsNothing);
      expect(asked.toSet(), {'k'});
    });
  });

  group('what is on the phone', () {
    late Directory place;
    setUp(() async {
      place = await Directory.systemTemp.createTemp('kept');
      await Offline.instance.load(place);
    });
    tearDown(() async {
      await Offline.instance.clear();
      await place.delete(recursive: true);
    });

    final api = Api('https://k', token: 't', client: MockClient((r) async {
      if (r.url.path.endsWith('/content')) return http.Response('hello', 200);
      return http.Response(jsonEncode({'id': 'a', 'name': 'a.txt', 'kind': 'file', 'size': 5, 'rev': 1, 'mtime': 0}), 200);
    }));
    final file = Node('a', 'a.txt', false, 5, 'text/plain', 1, 0), other = Node('b', 'b.txt', false, 5, 'text/plain', 1, 0);

    testWidgets('a kept file is marked in the list, another is not', (tester) async {
      await tester.runAsync(() => Offline.instance.keep(api, file));
      await tester.pumpWidget(app(Scaffold(body: Column(children: [FileTile(api: api, node: file, onTap: () {}), FileTile(api: api, node: other, onTap: () {})]))));
      await tester.pump();
      expect(find.byIcon(LucideIcons.smartphone), findsOneWidget, reason: 'on the phone, not a download');
    });

    testWidgets('On this phone lists it, opens with no server, and lets it go', (tester) async {
      SharedPreferences.setMockInitialValues({});
      await tester.runAsync(() => Offline.instance.keep(api, file));
      await tester.pumpWidget(app(const SavedScreen())); // as from the screen for an unreachable server
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 50)));
      await tester.pump();
      expect(find.text('a.txt'), findsOneWidget);
      expect(find.text('Refresh'), findsNothing, reason: 'no server to ask');
      // Where it is kept is in its details, not on the row (the owner, 2026-11-11).
      expect(find.textContaining('Kept offline'), findsNothing);
      await tester.tap(find.byTooltip('More actions'));
      await tester.pumpAndSettle();
      await tester.tap(find.byTooltip('Details'));
      await tester.pumpAndSettle();
      expect(find.text('Kept offline'), findsOneWidget);
      await tester.tapAt(const Offset(10, 10)); // closes the details
      await tester.pumpAndSettle();
      await tester.tap(find.byTooltip('More actions'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Remove from this phone'));
      for (var i = 0; i < 6; i++) { // real files: each step needs real time, then a turn of the test's own clock
        await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 30)));
        await tester.pump();
      }
      await tester.pumpAndSettle(); // the panel closes
      expect(find.text('a.txt'), findsNothing);
    });
  });

  test('a big count fits in a small space', () {
    expect(shortCount(304), '304');
    expect(shortCount(9999), '9999');
    expect(shortCount(12345), '12K');
    expect(shortCount(2500000), '2.5M');
  });

  test('a text file comes back as text, not as JSON', () async {
    final api = Api('https://k', token: 't', client: MockClient((_) async => http.Response.bytes(utf8.encode('poptaquesa ğüş'), 200, headers: {'kept-truncated': 'true'})));
    final got = await api.text(Node('a', 'a.txt', false, 5, 'text/plain', 1, 0));
    expect(got.text, 'poptaquesa ğüş');
    expect(got.truncated, isTrue);
  });

  testWidgets('a message with a button goes away by itself', (tester) async {
    await tester.pumpWidget(app(Scaffold(body: Builder(builder: (c) => TextButton(onPressed: () => say(c, 'Saved', action: 'Open'), child: const Text('go'))))));
    await tester.tap(find.text('go'));
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    expect(find.text('Saved'), findsOneWidget);
    await tester.pump(const Duration(seconds: 7));
    await tester.pumpAndSettle();
    expect(find.text('Saved'), findsNothing);
  });

  group('downloads', () {
    final file = Node.fromJson({'id': 'd', 'name': 'film.mp4', 'kind': 'file', 'size': 6, 'mime': 'video/mp4', 'rev': 2, 'mtime': 0});

    Transfers here() => Transfers()..temporary = () async => Directory.systemTemp.createTempSync('kb');

    test('taps on the same file make one download', () async {
      final api = _Downloads();
      final t = here();
      final all = await Future.wait([t.fetch(api, file), t.fetch(api, file), t.fetch(api, file), t.fetch(api, file)]);
      expect(api.asked, 1);
      expect(all.map((f) => f.path).toSet().length, 1);
    });

    test('a file already here comes at once', () async {
      final api = _Downloads(write: true);
      final dir = Directory.systemTemp.createTempSync('kb');
      final t = Transfers()..temporary = () async => dir;
      await t.fetch(api, file);
      await t.fetch(api, file);
      expect(api.asked, 1);
    });

    test('a stopped download is said to be stopped, and leaves the list', () async {
      final t = here();
      final api = _Downloads(hold: true);
      final going = t.fetch(api, file);
      // The temporary folder is real disk work: under a full run it can take longer than the queue of microtasks.
      for (var i = 0; i < 200 && t.items.isEmpty; i++) {
        await Future<void>.delayed(const Duration(milliseconds: 10));
      }
      t.cancel(t.items.single);
      await expectLater(going, throwsA(isA<Cancelled>()));
      expect(t.items, isEmpty);
    });

    testWidgets('the bar shows the percentage as it changes, and a download can be stopped from it', (tester) async {
      final item = Transfer('film.mp4', 100, up: false);
      Transfers.instance.items.add(item);
      addTearDown(() => Transfers.instance.items.clear());
      await tester.pumpWidget(app(const Scaffold(body: Stack(children: [TransferBar()]))));
      expect(find.text('0%'), findsOneWidget);
      item.sent = 40;
      Transfers.instance.notifyListeners();
      await tester.pump();
      expect(find.text('40%'), findsOneWidget);
      await tester.tap(find.byIcon(LucideIcons.x));
      expect(item.cancelled, true);
    });

    testWidgets('a message is not read through the bar: it stands in its place while it is there', (tester) async {
      final item = Transfer('film.mp4', 100);
      Transfers.instance.items.add(item);
      addTearDown(() => Transfers.instance.items.clear());
      late BuildContext page;
      await tester.pumpWidget(MaterialApp(
        theme: themeOf(KB.dark, Brightness.dark),
        builder: (_, child) => Stack(children: [child!, const TransferBar()]),
        home: Scaffold(body: Builder(builder: (c) {
          page = c;
          return const SizedBox();
        })),
      ));
      say(page, 'one');
      await tester.pump(const Duration(milliseconds: 300));
      expect(find.text('0%'), findsNothing);
      say(page, 'two'); // the first one goes, and the second is there still
      await tester.pump(const Duration(seconds: 1));
      await tester.pump(const Duration(seconds: 1));
      expect(find.text('two'), findsOneWidget);
      expect(find.text('0%'), findsNothing);
      await tester.pump(const Duration(seconds: 10));
      await tester.pump(const Duration(seconds: 1));
      expect(find.text('two'), findsNothing);
      expect(find.text('0%'), findsOneWidget);
    });

    testWidgets('the bar works where it really is, above the pages, with no overlay to draw in', (tester) async {
      final item = Transfer('film.mp4', 100, up: false);
      Transfers.instance.items.add(item);
      addTearDown(() => Transfers.instance.items.clear());
      await tester.pumpWidget(MaterialApp(
        theme: themeOf(KB.dark, Brightness.dark),
        builder: (_, child) => Stack(children: [child!, const TransferBar()]),
        home: const Scaffold(),
      ));
      expect(tester.takeException(), isNull);
      expect(find.text('0%'), findsOneWidget);
      expect(find.byType(ErrorWidget), findsNothing);
      await tester.tap(find.byIcon(LucideIcons.x));
      expect(item.cancelled, true);
    });
  });

  group('pictures of videos', () {
    final video = Node.fromJson({'id': 'v', 'name': 'a.mp4', 'kind': 'file', 'size': 1, 'mime': 'video/mp4', 'rev': 3, 'mtime': 0});
    final other = Node.fromJson({'id': 'w', 'name': 'b.mp4', 'kind': 'file', 'size': 1, 'mime': 'video/mp4', 'rev': 1, 'mtime': 0});

    Api server(List<String> seen, {int put = 204}) => Api('https://k', token: 't', client: MockClient((r) async {
          seen.add('${r.method} ${r.url.path}${r.url.hasQuery ? '?${r.url.query}' : ''}');
          if (r.method == 'GET') return http.Response(jsonEncode({'id': 'v', 'rev': 3}), 200);
          return http.Response('', put);
        }));

    test('a frame goes to the server with the revision it belongs to, and whoever shows it hears', () async {
      final seen = <String>[];
      final posters = Posters(frame: (_, _) async => Uint8List.fromList([1, 2, 3]));
      posters.want(server(seen), video);
      await pumpEventQueue();
      expect(seen, contains('PUT /api/v1/nodes/v/thumbnail?rev=3'));
      expect(posters.made.value, 1);
    });

    test('each video is asked for once, also when it gives nothing', () async {
      var asked = 0;
      final posters = Posters(frame: (_, _) async {
        asked++;
        return null;
      });
      final api = server([]);
      posters.want(api, video);
      posters.want(api, video);
      await pumpEventQueue();
      posters.want(api, video);
      await pumpEventQueue();
      expect((asked, posters.made.value), (1, 0));
    });

    test('one at a time: a grid of videos must not fill the connection', () async {
      var running = 0, most = 0;
      final posters = Posters(frame: (_, _) async {
        most = max(most, ++running);
        await Future<void>.delayed(Duration.zero);
        running--;
        return null;
      });
      final api = server([]);
      posters.want(api, video);
      posters.want(api, other);
      await Future<void>.delayed(const Duration(milliseconds: 20));
      expect(most, 1);
    });

    test('a refusal leaves the rest going', () async {
      final seen = <String>[];
      final posters = Posters(frame: (_, n) async => n.id == 'v' ? throw PlatformException(code: 'no') : Uint8List.fromList([1]));
      final api = server(seen);
      posters.want(api, video);
      posters.want(api, other);
      await Future<void>.delayed(const Duration(milliseconds: 20));
      expect(seen.any((s) => s.contains('/nodes/w/thumbnail')), true);
    });
  });

  testWidgets('recent activity comes a page at a time as one scrolls, and stops at the end', (tester) async {
    final asked = <Map<String, String>>[];
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      asked.add(r.url.queryParameters);
      final before = int.tryParse(r.url.queryParameters['before'] ?? '') ?? 121, limit = int.parse(r.url.queryParameters['limit']!);
      final seqs = [for (var s = before - 1; s >= 1 && s > before - 1 - limit; s--) s];
      return http.Response(jsonEncode({'items': [for (final s in seqs) {'seq': s, 'op': 'create', 'at': 0, 'node': {'id': 'n$s', 'name': 'file $s.txt', 'kind': 'file', 'size': 1, 'rev': 1, 'mtime': 0}}]}), 200);
    }));
    await tester.pumpWidget(app(RecentScreen(api: api)));
    await tester.pumpAndSettle();
    expect(asked, hasLength(1), reason: 'one page to start with, not the whole history');
    expect(find.text('file 120.txt'), findsOneWidget);
    for (var i = 0; i < 40 && find.text('file 1.txt').evaluate().isEmpty; i++) {
      await tester.drag(find.byType(ListView).last, const Offset(0, -1500));
      await tester.pumpAndSettle();
    }
    expect(find.text('file 1.txt'), findsOneWidget);
    expect(asked.map((q) => q['before']).toList(), [null, '71', '21']);
    expect(find.byType(CircularProgressIndicator), findsNothing, reason: 'the end is the end');
  });

  testWidgets('recent activity: a heading for each day, the time, one kind at a time', (tester) async {
    final asked = <String?>[];
    final now = DateTime.now(), today = DateTime(now.year, now.month, now.day, 9, 5), before = today.subtract(const Duration(days: 1)), long = DateTime(2024, 3, 7, 18, 30);
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      final ops = r.url.queryParameters['ops'];
      asked.add(ops);
      final all = [
        {'seq': 5, 'op': 'create', 'at': today.millisecondsSinceEpoch, 'node': {'id': 'a', 'name': 'today.txt', 'kind': 'file', 'size': 1, 'rev': 1, 'mtime': 0}},
        {'seq': 4, 'op': 'update', 'at': today.subtract(const Duration(minutes: 1)).millisecondsSinceEpoch, 'node': {'id': 'b', 'name': 'also today.txt', 'kind': 'file', 'size': 1, 'rev': 1, 'mtime': 0}},
        {'seq': 3, 'op': 'purge', 'at': before.millisecondsSinceEpoch},
        {'seq': 1, 'op': 'create', 'at': long.millisecondsSinceEpoch, 'node': {'id': 'c', 'name': 'old.txt', 'kind': 'file', 'size': 1, 'rev': 1, 'mtime': 0}},
      ];
      return http.Response(jsonEncode({'items': [for (final e in all) if (ops == null || ops.split(',').contains(e['op'])) e]}), 200);
    }));
    await tester.pumpWidget(app(RecentScreen(api: api)));
    await tester.pumpAndSettle();
    expect(find.text('Today'), findsOneWidget, reason: 'one heading for the two of today');
    expect(find.text('Yesterday'), findsOneWidget);
    expect(find.text('Thursday, March 7, 2024'), findsOneWidget);
    expect(find.text('9:05 AM'), findsNWidgets(2), reason: 'today and yesterday, at the same time');
    expect(find.text('6:30 PM'), findsOneWidget);
    expect(find.text('An item'), findsOneWidget, reason: 'gone for good, nothing says what it was');

    await tester.tap(find.widgetWithText(ChoiceChip, 'Deleted for good'));
    await tester.pumpAndSettle();
    expect(asked.last, 'purge');
    expect(find.text('today.txt'), findsNothing);
    expect(find.text('An item'), findsOneWidget);
    expect(find.text('Today'), findsNothing);

    await tester.tap(find.widgetWithText(ChoiceChip, 'Trash'));
    await tester.pumpAndSettle();
    expect(asked.last, 'trash,restore');
    expect(find.text('Nothing of this kind yet.'), findsOneWidget);

    await tester.tap(find.widgetWithText(ChoiceChip, 'All'));
    await tester.pumpAndSettle();
    expect(asked.last, isNull);
    expect(find.text('today.txt'), findsOneWidget);

    // A swipe to the left goes to the next kind, to the right back to the first (K1307).
    ChoiceChip chosen() => tester.widgetList<ChoiceChip>(find.byType(ChoiceChip)).firstWhere((c) => c.selected);
    await tester.fling(find.byKey(const ValueKey('recent-swipe')), const Offset(-300, 0), 1500);
    await tester.pumpAndSettle();
    expect((chosen().label as Text).data, isNot('All'));
    expect(asked.last, isNotNull);
    await tester.fling(find.byKey(const ValueKey('recent-swipe')), const Offset(300, 0), 1500);
    await tester.pumpAndSettle();
    expect((chosen().label as Text).data, 'All');
    expect(asked.last, isNull);
  });

  group('what comes first in a list of files', () {
    setUp(() => SharedPreferences.setMockInitialValues({}));
    tearDown(() => SortFirsts.instance = SortFirsts());
    Node n(String id, String name, {bool dir = false}) => Node.fromJson({'id': id, 'name': name, 'kind': dir ? 'dir' : 'file', 'size': 1, 'rev': 1, 'mtime': 0, if (id == 'fav') 'favorite': true});
    final items = [n('b', 'b.txt'), n('fav', 'c.txt'), n('d', 'Docs', dir: true), n('a', 'a.txt')];
    List<String> order() => sorted(items, 'name', false).map((x) => x.name).toList();

    test('folders first by default; turned off they sort with the rest', () async {
      expect(order(), ['Docs', 'a.txt', 'b.txt', 'c.txt']);
      await SortFirsts.instance.set(folders: false);
      expect(order(), ['a.txt', 'b.txt', 'c.txt', 'Docs']);
    });

    test('favorites first, after folders, and the choice is kept', () async {
      await SortFirsts.instance.set(favorites: true);
      expect(order(), ['Docs', 'c.txt', 'a.txt', 'b.txt']);
      final again = SortFirsts();
      await again.load();
      expect((again.folders, again.favorites, again.phone), (true, true, false));
    });
  });

  group('the music bar', () {
    late _FakeMusic music;
    tearDown(() => Music.instance = Music()); // no song left for the tests after
    setUp(() {
      music = _FakeMusic()..queue = [Node.fromJson({'id': 's', 'name': 'song.wav', 'kind': 'file', 'size': 1, 'mime': 'audio/wav', 'rev': 1, 'mtime': 0})];
      Music.instance = music;
    });

    Future<void> flick(WidgetTester tester, Offset by) async {
      await tester.pumpWidget(app(const Scaffold(body: Align(alignment: Alignment.bottomCenter, child: MiniPlayer()))));
      await tester.fling(find.text('song'), by, 900);
      await tester.pumpAndSettle();
    }

    testWidgets('a folder opened over the tabs has the bar; one inside a tab leaves it to the dock (2026-12-06)', (tester) async {
      SharedPreferences.setMockInitialValues({});
      final api = Api('https://k', token: 't', client: MockClient((r) async => http.Response(jsonEncode({'items': []}), 200)));
      FilesScreen folder() => FilesScreen(api: api, folderId: 'x', title: 'Songs', load: () async => []);
      await tester.pumpWidget(app(folder()));
      await tester.pumpAndSettle();
      expect(find.descendant(of: find.byType(FilesScreen), matching: find.text('song')), findsOneWidget, reason: 'on top of everything, as from the viewer');
      await tester.pumpWidget(app(Navigator(onGenerateRoute: (_) => MaterialPageRoute(builder: (_) => folder()))));
      await tester.pumpAndSettle();
      expect(find.text('song'), findsNothing, reason: 'in a tab the dock shows it');
      await tester.pump(const Duration(seconds: 2)); // the bar's first hint
    });

    testWidgets('a thin line says how far the song is', (tester) async {
      await tester.pumpWidget(app(const Scaffold(body: Align(alignment: Alignment.bottomCenter, child: MiniPlayer()))));
      await tester.pump();
      expect(tester.widget<FractionallySizedBox>(find.byType(FractionallySizedBox)).widthFactor, .25);
      // The bar shows once, for a new song, that it can be swiped: let that finish.
      await tester.pump(const Duration(seconds: 3));
      await tester.pumpAndSettle();
    });

    testWidgets('a flick to the left is the next song', (tester) async {
      await flick(tester, const Offset(-200, 0));
      expect(music.calls, ['next']);
    });

    testWidgets('a flick to the right is the one before', (tester) async {
      await flick(tester, const Offset(200, 0));
      expect(music.calls, ['previous']);
    });

    testWidgets('a slow swipe counts too: the speed can read as nothing', (tester) async {
      await tester.pumpWidget(app(const Scaffold(body: Align(alignment: Alignment.bottomCenter, child: MiniPlayer()))));
      final finger = await tester.startGesture(tester.getCenter(find.text('song')));
      for (var i = 0; i < 10; i++) {
        await finger.moveBy(const Offset(-12, 0));
        await tester.pump(const Duration(milliseconds: 120));
      }
      await tester.pump(const Duration(milliseconds: 300));
      await finger.up();
      await tester.pumpAndSettle();
      expect(music.calls, ['next']);
    });

    testWidgets('the bar follows a finger down, comes back if let go early, and goes if let go far', (tester) async {
      await tester.pumpWidget(app(const Scaffold(body: Align(alignment: Alignment.bottomCenter, child: MiniPlayer()))));
      final at = tester.getCenter(find.text('song'));
      final finger = await tester.startGesture(at);
      for (var i = 0; i < 5; i++) {
        await finger.moveBy(const Offset(0, 6)); // past the slop, then a little more
        await tester.pump(const Duration(milliseconds: 16));
      }
      expect(tester.getCenter(find.text('song')).dy, greaterThan(at.dy + 3), reason: 'it moves with the finger');
      await tester.pump(const Duration(milliseconds: 300));
      await finger.up();
      await tester.pumpAndSettle();
      expect(music.calls, isEmpty);
      expect(tester.getCenter(find.text('song')).dy, closeTo(at.dy, 1), reason: 'back in place');
      final again = await tester.startGesture(at);
      for (var i = 0; i < 6; i++) {
        await again.moveBy(const Offset(0, 10));
        await tester.pump(const Duration(milliseconds: 100));
      }
      await tester.pump(const Duration(milliseconds: 300));
      await again.up();
      await tester.pumpAndSettle();
      expect(music.calls, ['stop']);
    });

    testWidgets('a short movement is nothing', (tester) async {
      await tester.pumpWidget(app(const Scaffold(body: Align(alignment: Alignment.bottomCenter, child: MiniPlayer()))));
      final finger = await tester.startGesture(tester.getCenter(find.text('song')));
      for (var i = 0; i < 6; i++) {
        await finger.moveBy(const Offset(-5, 0));
        await tester.pump(const Duration(milliseconds: 120));
      }
      await tester.pump(const Duration(milliseconds: 300));
      await finger.up();
      await tester.pumpAndSettle();
      expect(music.calls, isEmpty);
    });

    testWidgets('a flick down puts it away', (tester) async {
      await flick(tester, const Offset(0, 120));
      expect(music.calls, ['stop']);
    });
  });

  group('a grid of files', () {
    Future<void> open(WidgetTester tester) async {
      final items = [for (var i = 0; i < 12; i++) {'id': 'v$i', 'name': 'clip$i.mp4', 'kind': 'file', 'size': 1, 'mime': 'video/mp4', 'rev': 1, 'mtime': 0}];
      final client = MockClient((r) async => http.Response(jsonEncode({'items': items}), 200));
      final api = Api('https://k', token: 't', client: client);
      await tester.pumpWidget(app(KindScreen(api: api, type: 'video', title: 'Videos')));
      await tester.pumpAndSettle();
    }

    // The grid is a sliver under a header since K703.
    int columns(WidgetTester tester) => (tester.widget<SliverGrid>(find.byType(SliverGrid)).gridDelegate as SliverGridDelegateWithFixedCrossAxisCount).crossAxisCount;

    Future<void> pinch(WidgetTester tester, double from, double to) async {
      final centre = tester.getCenter(find.byType(CustomScrollView));
      final a = await tester.startGesture(centre - Offset(from, 0), pointer: 1);
      final b = await tester.startGesture(centre + Offset(from, 0), pointer: 2);
      await a.moveTo(centre - Offset(to, 0));
      await b.moveTo(centre + Offset(to, 0));
      await tester.pump();
      await a.up();
      await b.up();
      await tester.pumpAndSettle();
    }

    testWidgets('two fingers change the columns, and never below two', (tester) async {
      await open(tester);
      expect(columns(tester), 3);
      await pinch(tester, 40, 80);
      expect(columns(tester), 2);
      await pinch(tester, 40, 80);
      expect(columns(tester), 2);
      await pinch(tester, 80, 40);
      expect(columns(tester), 3);
    });

    testWidgets('a small movement of two fingers changes nothing', (tester) async {
      await open(tester);
      await pinch(tester, 100, 120); // too little for a pinch, too much for a tap
      expect(columns(tester), 3);
    });
  });

  testWidgets('the handle on the right runs through a long list and says where it is', (tester) async {
    final scroll = ScrollController();
    await tester.pumpWidget(app(Scaffold(
      body: Stack(children: [
        ListView.builder(controller: scroll, itemExtent: 100, itemCount: 200, itemBuilder: (_, i) => Text('$i')),
        Positioned.fill(child: ListenableBuilder(listenable: scroll, builder: (_, _) => DateRail(controller: scroll, labelAt: (f) => 'at ${(f * 100).round()}'))),
      ]),
    )));
    await tester.pump();
    scroll.jumpTo(1);
    await tester.pump();
    final handle = find.byIcon(LucideIcons.chevronsUpDown);
    final finger = await tester.startGesture(tester.getCenter(handle));
    await finger.moveBy(const Offset(0, 40));
    await finger.moveBy(const Offset(0, 260));
    await tester.pump();
    expect(scroll.offset, greaterThan(5000));
    expect(find.textContaining('at '), findsOneWidget);
    await finger.up();
    await tester.pump(const Duration(seconds: 2));
    expect(find.textContaining('at '), findsNothing);
  });

  testWidgets('years show on the rail only while it is held, and holding it still moves the list', (tester) async {
    final scroll = ScrollController();
    await tester.pumpWidget(app(Scaffold(
      body: Stack(children: [
        ListView.builder(controller: scroll, itemExtent: 100, itemCount: 200, itemBuilder: (_, i) => Text('$i')),
        Positioned.fill(child: ListenableBuilder(listenable: scroll, builder: (_, _) => DateRail(controller: scroll, labelAt: (f) => 'at ${(f * 100).round()}', marks: const [(.5, '2025'), (.9, '2019')]))),
      ]),
    )));
    await tester.pump();
    scroll.jumpTo(1);
    await tester.pump();
    expect(find.text('2025'), findsNothing, reason: 'scrolling the list is for the pictures');
    final handle = find.byIcon(LucideIcons.chevronsUpDown);
    final finger = await tester.startGesture(tester.getCenter(handle));
    await finger.moveBy(const Offset(0, 40));
    await tester.pump(); // the rail is rebuilt with its years here, under the finger
    expect(find.text('2025'), findsOneWidget);
    final at = tester.getCenter(handle).dy;
    await finger.moveBy(const Offset(0, 200));
    await tester.pump();
    expect(scroll.offset, greaterThan(3000));
    expect(tester.getCenter(handle).dy, closeTo(at + 200, 1), reason: 'the handle stays under the finger');
    await finger.up();
    await tester.pump(const Duration(seconds: 2));
    expect(find.text('2025'), findsNothing);
    expect(find.textContaining('at '), findsNothing, reason: 'nothing stays behind after letting go');
  });

  testWidgets('moved to the trash: Undo brings it back and lists hear of it', (tester) async {
    final asked = <String>[];
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      asked.add('${r.method} ${r.url.path}');
      return http.Response('{"restored":[],"refused":[]}', 200);
    }));
    late BuildContext place;
    await tester.pumpWidget(app(Scaffold(body: Builder(builder: (c) {
      place = c;
      return const SizedBox();
    }))));
    final before = Transfers.instance.arrived.value;
    saidTrashed(place, api, [Node('n1', 'a.jpg', false, 1, null, 1, 0)]);
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 300));
    expect(find.text('1 item deleted from the server'), findsOneWidget, reason: 'one line, no name');
    expect(find.textContaining('a.jpg'), findsNothing);
    expect(find.byType(SnackBarAction), findsNothing, reason: 'Undo is inside the bar, not a box beside it');
    expect(find.descendant(of: find.byType(SnackBar), matching: find.text('Undo')), findsOneWidget);
    expect(Transfers.instance.arrived.value, before + 1);
    await tester.tap(find.text('Undo'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 100));
    expect(asked, contains('POST /api/v1/trash/restore'), reason: 'all in one request (K1774)');
    expect(Transfers.instance.arrived.value, before + 2);
  });

  testWidgets('moved: Undo sends back to each folder in one request, at the revisions since the move (K1774)', (tester) async {
    final sent = <Map>[];
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      if (r.url.path == '/api/v1/nodes/move') sent.add(jsonDecode(r.body) as Map);
      return http.Response('{"moved":[],"refused":[]}', 200);
    }));
    late BuildContext place;
    await tester.pumpWidget(app(Scaffold(body: Builder(builder: (c) {
      place = c;
      return const SizedBox();
    }))));
    Node at(String id, String parent, int rev) => Node.fromJson({'id': id, 'name': '$id.jpg', 'kind': 'file', 'size': 1, 'rev': rev, 'mtime': 0, 'parent_id': parent});
    saidMoved(place, api, [at('a', 'p1', 1), at('b', 'p1', 1), at('c', 'p2', 1)], now: [at('a', 'dest', 2), at('b', 'dest', 2), at('c', 'dest', 2)]);
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 300));
    await tester.tap(find.text('Undo'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 100));
    expect(sent.map((b) => b['parent_id']), unorderedEquals(['p1', 'p2']));
    final p1 = sent.firstWhere((b) => b['parent_id'] == 'p1');
    expect(p1['items'], [{'id': 'a', 'rev': 2}, {'id': 'b', 'rev': 2}]);
  });

  testWidgets('emptying the trash says it is working, and everything showing it hears when it is done', (tester) async {
    final hold = Completer<http.Response>();
    var emptied = false;
    final client = MockClient((r) async {
      if (r.method == 'DELETE') {
        final answer = await hold.future;
        emptied = true;
        return answer;
      }
      return http.Response(jsonEncode({'keep_days': 30, 'items': emptied ? [] : [{'id': 'x', 'name': 'old.txt', 'kind': 'file', 'size': 1, 'rev': 2, 'mtime': 0, 'trashed_at': 1}]}), 200);
    });
    final api = Api('https://k', token: 't', client: client);
    await tester.pumpWidget(app(TrashScreen(api: api)));
    await tester.pumpAndSettle();
    final before = Transfers.instance.arrived.value;
    await tester.tap(find.text('Empty trash'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Empty trash').last);
    await tester.pump();
    await tester.pump(const Duration(seconds: 1)); // the question has gone
    expect(find.text('Emptying…'), findsOneWidget);
    expect(find.text('Empty trash'), findsNothing, reason: 'not twice');
    expect(Transfers.instance.arrived.value, before);
    hold.complete(http.Response('{"deleted":1}', 200));
    for (var i = 0; i < 6; i++) {
      await tester.pump(const Duration(milliseconds: 50));
    }
    expect(find.text('Trash emptied'), findsOneWidget);
    expect(Transfers.instance.arrived.value, before + 1);
    await tester.pumpAndSettle();
    expect(find.text('Trash is empty'), findsOneWidget);
  });

  testWidgets('what is being deleted for good says how far it is until it is gone', (tester) async {
    var answers = [
      {'items': 1, 'files': 0, 'done': 0},
      {'items': 1, 'files': 50000, 'done': 12340},
      {'items': 0, 'files': 0, 'done': 0},
    ];
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      if (r.url.path.endsWith('/trash/deleting')) return http.Response(jsonEncode(answers.length > 1 ? answers.removeAt(0) : answers.first), 200);
      return http.Response(jsonEncode({'keep_days': 30, 'items': []}), 200);
    }));
    await tester.pumpWidget(app(TrashScreen(api: api)));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 100));
    expect(find.text('Deleting for good…'), findsOneWidget);
    expect(find.text('Trash is empty'), findsOneWidget, reason: 'gone from the list already');
    final before = Transfers.instance.arrived.value;
    await tester.pump(const Duration(seconds: 1));
    await tester.pump(const Duration(milliseconds: 100));
    expect(find.text('Deleting for good: 12340 of 50000 files'), findsOneWidget);
    expect(tester.widget<LinearProgressIndicator>(find.descendant(of: find.byKey(const ValueKey('deleting')), matching: find.byType(LinearProgressIndicator))).value, closeTo(.2468, .001));
    await tester.pump(const Duration(seconds: 1));
    await tester.pump(const Duration(milliseconds: 100));
    expect(find.byKey(const ValueKey('deleting')), findsNothing);
    expect(Transfers.instance.arrived.value, before + 1, reason: 'what shows the free room looks again');
    // A server from before it: nothing to show, and no error.
    final old = Api('https://k', token: 't', client: MockClient((r) async => r.url.path.endsWith('/deleting') ? http.Response('{"error":{"code":"not_found","message":"no"}}', 404) : http.Response(jsonEncode({'keep_days': 30, 'items': []}), 200)));
    expect(await old.deleting(), null);
  });

  testWidgets('the trash lists what was deleted and brings it back', (tester) async {
    var restored = false;
    final client = MockClient((r) async {
      if (r.method == 'POST') {
        restored = true;
        return http.Response('{}', 200);
      }
      if (r.url.path.endsWith('/trash')) {
        return http.Response(jsonEncode({'keep_days': 30, 'items': restored ? [] : [{'id': 'x', 'name': 'old.txt', 'kind': 'file', 'size': 1, 'rev': 2, 'mtime': 0, 'trashed_at': DateTime.now().millisecondsSinceEpoch}]}), 200);
      }
      return http.Response(jsonEncode({'items': []}), 200);
    });
    final api = Api('https://k', token: 't', client: client);
    await tester.pumpWidget(app(TrashScreen(api: api)));
    await tester.pumpAndSettle();
    expect(find.text('old.txt'), findsOneWidget);
    expect(find.text('Items are deleted for good 30 days after they come here.'), findsOneWidget);
    expect(find.text('30 days left'), findsOneWidget);
    await tester.tap(find.text('Restore'));
    for (var i = 0; i < 5; i++) {
      await tester.pump(const Duration(milliseconds: 50)); // the answer, then the new list
    }
    await tester.pumpAndSettle();
    expect(restored, true);
    expect(find.text('Trash is empty'), findsOneWidget);
  });

  testWidgets('a big trash shows its first part at once, a line while more comes (K901)', (tester) async {
    final rest = Completer<void>();
    final all = [for (var i = 0; i < 500; i++) {'id': 't$i', 'name': 'gone $i.txt', 'kind': 'file', 'size': 1, 'rev': 1, 'mtime': 0, 'trashed_at': 1}];
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      final offset = int.parse(r.url.queryParameters['offset'] ?? '0'), limit = int.parse(r.url.queryParameters['limit'] ?? '5000');
      if (offset > 0) await rest.future;
      return http.Response(jsonEncode({'keep_days': 30, 'items': all.skip(offset).take(limit).toList(), 'total': all.length}), 200);
    }));
    await tester.pumpWidget(app(TrashScreen(api: api)));
    for (var i = 0; i < 10; i++) {
      await tester.pump(const Duration(milliseconds: 20));
    }
    expect(find.textContaining('gone '), findsWidgets, reason: 'the first part at once');
    expect(find.byKey(const ValueKey('more-coming')), findsOneWidget);
    rest.complete();
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('more-coming')), findsNothing);
  });

  // A kind of thousands (the owner, 2026-12-06): the first part, sorted on the server; the next only as the end
  // of the list comes near, not all of it at once; another order asks again from the start, in that order.
  testWidgets('a kind of thousands comes in parts as it is scrolled, in the order chosen', (tester) async {
    SharedPreferences.setMockInitialValues({});
    SortOrder.instance = SortOrder();
    addTearDown(() => SortOrder.instance = SortOrder());
    final asked = <Map<String, String>>[];
    final all = [for (var i = 0; i < 1200; i++) {'id': 'd$i', 'name': 'doc ${i.toString().padLeft(4, '0')}.pdf', 'kind': 'file', 'size': 1, 'rev': 1, 'mtime': 0}];
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      if (r.url.path.endsWith('/files')) {
        asked.add(r.url.queryParameters);
        final offset = int.parse(r.url.queryParameters['offset'] ?? '0'), limit = int.parse(r.url.queryParameters['limit'] ?? '1000');
        return http.Response(jsonEncode({'items': all.skip(offset).take(limit).toList(), 'more': offset + limit < all.length}), 200);
      }
      return http.Response(jsonEncode({'items': []}), 200);
    }));
    await tester.pumpWidget(app(KindScreen(api: api, type: 'documents', title: 'Documents')));
    for (var i = 0; i < 10; i++) {
      await tester.pump(const Duration(milliseconds: 20));
    }
    expect(find.textContaining('doc 0000'), findsOneWidget);
    expect(asked.map((q) => q['offset']), ['0'], reason: 'only the first part until scrolled');
    final first = asked.single['sort'];
    expect(['name', 'name-desc', 'size', 'smallest', 'date', 'oldest', 'type', 'type-desc'], contains(first));
    for (var i = 0; i < 60 && asked.length < 2; i++) {
      await tester.drag(find.byType(CustomScrollView).first, const Offset(0, -6000));
      await tester.pump(const Duration(milliseconds: 50));
    }
    expect(asked.map((q) => q['offset']), ['0', '300'], reason: 'the next part as the end came near');
    expect(asked.every((q) => q['sort'] == first), true);
    // Another order: from the start, in that order.
    final before = asked.length;
    await SortOrder.instance.set(first == 'size' ? 'name' : 'size', true);
    for (var i = 0; i < 10; i++) {
      await tester.pump(const Duration(milliseconds: 20));
    }
    expect(asked.length, greaterThan(before));
    expect(asked[before]['offset'], '0');
    expect(asked[before]['sort'], isNot(first));
  });

  testWidgets('the trash: found by name, a folder opened, many chosen and brought back (K815)', (tester) async {
    final restored = <String>[];
    final client = MockClient((r) async {
      if (r.method == 'POST' && r.url.path == '/api/v1/trash/restore') {
        final ids = (jsonDecode(r.body)['ids'] as List).cast<String>(); // all in one request (K1774)
        restored.addAll(ids);
        return http.Response(jsonEncode({'restored': [for (final id in ids) {'id': id, 'name': '$id.jpg', 'kind': 'file', 'size': 1, 'rev': 2, 'mtime': 0}], 'refused': []}), 200);
      }
      if (r.url.path.endsWith('/trash/search')) {
        return http.Response(jsonEncode({'items': [{'id': 'in1', 'name': 'beach.jpg', 'kind': 'file', 'size': 1, 'rev': 1, 'mtime': 0}]}), 200);
      }
      if (r.url.path.endsWith('/trash/box/children')) {
        return http.Response(jsonEncode({'items': [for (final n in ['beach', 'hill', 'lake']) {'id': n, 'name': '$n.jpg', 'kind': 'file', 'size': 1, 'rev': 1, 'mtime': 0}]}), 200);
      }
      return http.Response(jsonEncode({'keep_days': 30, 'items': [{'id': 'box', 'name': 'Trip', 'kind': 'dir', 'size': 0, 'rev': 2, 'mtime': 0, 'trashed_at': DateTime.now().millisecondsSinceEpoch}]}), 200);
    });
    final api = Api('https://k', token: 't', client: client);
    await tester.pumpWidget(app(TrashScreen(api: api)));
    await tester.pumpAndSettle();
    expect(find.byType(TextField), findsNothing, reason: 'the field opens from the search icon beside the order (K1013)');
    await tester.tap(find.byTooltip('Search the trash'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField), 'bea');
    await tester.pump(const Duration(milliseconds: 300));
    await tester.pumpAndSettle();
    expect(find.text('beach.jpg'), findsOneWidget, reason: 'found inside a trashed folder');
    await tester.enterText(find.byType(TextField), '');
    await tester.pumpAndSettle();
    await tester.tap(find.text('Trip'));
    await tester.pumpAndSettle();
    expect(find.text('hill.jpg'), findsOneWidget);
    await tester.longPress(find.text('beach.jpg'));
    await tester.pump();
    expect(find.text('1 selected'), findsOneWidget);
    // Back ends the choosing first, and stays in the folder.
    await tester.binding.handlePopRoute();
    await tester.pumpAndSettle();
    expect(find.text('1 selected'), findsNothing);
    expect(find.text('hill.jpg'), findsOneWidget);
    await tester.longPress(find.text('beach.jpg'));
    await tester.pump();
    await tester.tap(find.text('lake.jpg'));
    await tester.pump();
    expect(find.text('2 selected'), findsOneWidget);
    await tester.tap(find.text('Select all'));
    await tester.pump();
    expect(find.text('3 selected'), findsOneWidget);
    await tester.tap(find.widgetWithText(FilledButton, 'Restore'));
    await tester.pumpAndSettle();
    expect(restored, unorderedEquals(['beach', 'hill', 'lake']));
    await tester.pump(const Duration(seconds: 5));
  });

  testWidgets('choosing many shows a bar at the bottom with what works on many (K601)', (tester) async {
    final client = MockClient((r) async => http.Response(
        jsonEncode({'items': [for (final n in ['a', 'b']) {'id': n, 'name': '$n.txt', 'kind': 'file', 'size': 1, 'rev': 1, 'mtime': 0}]}),
        200));
    final api = Api('https://k', token: 't', client: client);
    final me = App(api: api, me: Me('robin', 'root', 1 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(app(FilesScreen(api: api, folderId: 'root', title: 'My files', app: me)));
    await tester.pumpAndSettle();
    expect(find.byTooltip('Copy to…'), findsNothing);
    await tester.longPress(find.text('a.txt'));
    await tester.pumpAndSettle();
    for (final tip in ['Share', 'Move to…', 'Copy to…', 'Move to trash', 'More actions']) {
      expect(find.byTooltip(tip), findsOneWidget, reason: tip);
    }
    final bar = tester.getRect(find.byTooltip('Copy to…'));
    expect(bar.top > tester.getSize(find.byType(FilesScreen)).height / 2, true, reason: 'at the bottom, where the thumb is');
    await tester.tap(find.byTooltip('More actions'));
    await tester.pumpAndSettle();
    expect(find.text('Rename'), findsOneWidget, reason: 'one chosen: its own sheet');
    // What is on the bar under the thumb is not in its sheet again (2026-12-23, the owner).
    for (final twice in ['Share', 'Move to…', 'Copy to…', 'Move to trash']) {
      expect(find.text(twice), findsNothing, reason: twice);
    }
    await tester.tapAt(const Offset(200, 20));
    await tester.pumpAndSettle();
    await tester.tap(find.text('b.txt'));
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('More actions'));
    await tester.pumpAndSettle();
    expect(find.text('Compress'), findsOneWidget, reason: 'two chosen');
    for (final twice in ['Share', 'Move to…', 'Copy to…', 'Move to trash']) {
      expect(find.text(twice), findsNothing, reason: twice);
    }
  });

  testWidgets('many to the trash in My files: one request, gone at once, the refused back with why (K1770)', (tester) async {
    tester.view.physicalSize = const Size(400, 800); // a phone: a grid of two
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    final hold = Completer<void>();
    var listStuck = false;
    final asked = <String>[];
    final client = MockClient((r) async {
      asked.add('${r.method} ${r.url.path}');
      if (r.method == 'POST' && r.url.path == '/api/v1/nodes/trash') {
        await hold.future;
        return http.Response(
            jsonEncode({
              'trashed': ['a', 'b'],
              'refused': [
                {'id': 'c', 'code': 'not_allowed', 'message': 'you may not delete in this folder'}
              ],
            }),
            200);
      }
      if (listStuck) await Completer<void>().future;
      return http.Response(jsonEncode({'items': [for (final n in ['a', 'b', 'c']) {'id': n, 'name': '$n.txt', 'kind': 'file', 'size': 1, 'rev': 1, 'mtime': 0}]}), 200);
    });
    final api = Api('https://k', token: 't', client: client);
    final me = App(api: api, me: Me('robin', 'root', 1 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(app(FilesScreen(api: api, folderId: 'root', title: 'My files', app: me)));
    await tester.pumpAndSettle();
    await tester.longPress(find.text('a.txt'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('b.txt'));
    await tester.tap(find.text('c.txt'));
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('Move to trash'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 50));
    expect(find.text('a.txt'), findsNothing, reason: 'gone at once, before the server answers');
    expect(find.text('c.txt'), findsNothing);
    expect(find.byTooltip('Move to trash'), findsNothing, reason: 'the selection cleared at once');
    listStuck = true;
    hold.complete();
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 300));
    expect(asked.where((a) => a == 'POST /api/v1/nodes/trash'), hasLength(1));
    expect(asked.where((a) => a.startsWith('DELETE')), isEmpty);
    expect(find.text('c.txt'), findsOneWidget, reason: 'the one that may not go is back');
    expect(find.text('a.txt'), findsNothing);
    expect(find.textContaining('1 not moved: you may not delete in this folder'), findsOneWidget);
  });

  testWidgets('a kind\'s list offers Show in folder in a file\'s sheet; a folder does not need it (K612)', (tester) async {
    final client = MockClient((r) async => http.Response(jsonEncode({'items': [{'id': 's', 'parent_id': 'music', 'name': 'song.mp3', 'kind': 'file', 'size': 1, 'rev': 1, 'mtime': 0}]}), 200));
    final api = Api('https://k', token: 't', client: client);
    await tester.pumpWidget(app(FilesScreen(api: api, folderId: '', title: 'Audio and music', load: () => api.browse(type: 'audio'))));
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('More actions'));
    await tester.pumpAndSettle();
    expect(find.text('Show in folder'), findsOneWidget);
    await tester.pumpWidget(const SizedBox());
    await tester.pumpWidget(app(FilesScreen(api: api, folderId: 'music', title: 'Music')));
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('More actions'));
    await tester.pumpAndSettle();
    expect(find.text('Show in folder'), findsNothing);
  });

  testWidgets('a long press selects, a second one selects what is between, and back only ends the selection', (tester) async {
    tester.view.physicalSize = const Size(400, 800); // a phone: a grid of two
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    final client = MockClient((r) async => http.Response(
        jsonEncode({'items': [for (final n in ['a', 'b', 'c', 'd', 'e']) {'id': n, 'name': '$n.txt', 'kind': 'file', 'size': 1, 'rev': 1, 'mtime': 0}]}),
        200));
    await tester.pumpWidget(app(FilesScreen(api: Api('https://k', token: 't', client: client), folderId: 'root', title: 'My files')));
    await tester.pumpAndSettle();
    await tester.longPress(find.text('b.txt'));
    await tester.pumpAndSettle();
    expect(find.text('1 selected'), findsOneWidget);
    await tester.longPress(find.text('d.txt'));
    await tester.pumpAndSettle();
    expect(find.text('3 selected'), findsOneWidget);
    await tester.tap(find.text('c.txt')); // a tap takes one out
    await tester.pumpAndSettle();
    expect(find.text('2 selected'), findsOneWidget);
    await tester.binding.handlePopRoute(); // the phone's back button
    await tester.pumpAndSettle();
    expect(find.textContaining('selected'), findsNothing);
    expect(find.text('My files'), findsOneWidget); // and the page stayed
  });

  testWidgets('one order for all lists: a change reaches the folder open behind at once', (tester) async {
    SharedPreferences.setMockInitialValues({'files-grid': false}); // as a list
    SortOrder.instance = SortOrder();
    addTearDown(() => SortOrder.instance = SortOrder());
    final client = MockClient((r) async => http.Response(
        jsonEncode({'items': [{'id': 'a', 'name': 'a.txt', 'kind': 'file', 'size': 1, 'rev': 1, 'mtime': 1}, {'id': 'z', 'name': 'z.txt', 'kind': 'file', 'size': 1, 'rev': 1, 'mtime': 9}]}),
        200));
    final api = Api('https://k', token: 't', client: client);
    final nav = GlobalKey<NavigatorState>();
    await tester.pumpWidget(MaterialApp(navigatorKey: nav, theme: themeOf(KB.dark, Brightness.dark), home: FilesScreen(api: api, folderId: 'behind', title: 'Behind')));
    await tester.pumpAndSettle();
    nav.currentState!.push(MaterialPageRoute(builder: (_) => FilesScreen(api: api, folderId: 'front', title: 'Front')));
    await tester.pumpAndSettle();
    double y(String name) => tester.getTopLeft(find.text(name)).dy;
    expect(y('z.txt') < y('a.txt'), true, reason: 'newest first to begin with');
    await SortOrder.instance.set('name', false);
    await tester.pumpAndSettle();
    expect(y('a.txt') < y('z.txt'), true, reason: 'the front one');
    nav.currentState!.pop();
    await tester.pumpAndSettle();
    expect(find.text('Behind'), findsOneWidget);
    expect(y('a.txt') < y('z.txt'), true, reason: 'and the one behind, at once');
    final p = await SharedPreferences.getInstance();
    expect(p.getString(filesSortKey), 'name', reason: 'kept for next time');
  });

  // "Tak diye" (the owner, 2026-12-24): the page and its field are there with the first frame, letters typed quickly are
  // one question, and what was found stays until the next answer.
  testWidgets('search opens at once, asks once for a word and keeps what it found until the next', (tester) async {
    final asked = <String>[];
    var wait = Completer<void>()..complete();
    final client = MockClient((r) async {
      final q = r.url.queryParameters['q']!;
      asked.add(q);
      await wait.future;
      return http.Response(jsonEncode({'items': [{'id': 'n-$q', 'parent_id': 'docs', 'name': '$q.txt', 'kind': 'file', 'size': 1, 'rev': 1, 'mtime': 0, 'mime': 'text/plain'}]}), 200);
    });
    await tester.pumpWidget(app(Builder(builder: (c) => TextButton(onPressed: () => Navigator.push(c, SearchRoute(SearchPage(Api('https://k', token: 't', client: client), (n) async {}, (n) async {}))), child: const Text('start')))));
    await tester.tap(find.text('start'));
    await tester.pump();
    await tester.pump();
    expect(find.text('start'), findsNothing, reason: 'no slow change of pages');
    expect(tester.widget<EditableText>(find.byType(EditableText)).focusNode.hasFocus, true, reason: 'the keyboard comes at once');
    for (final typed in ['no', 'not', 'note']) {
      await tester.enterText(find.byType(TextField), typed);
      await tester.pump(const Duration(milliseconds: 40));
    }
    await tester.pumpAndSettle();
    expect(asked, ['note']);
    expect(find.text('note.txt'), findsOneWidget);

    wait = Completer<void>();
    await tester.enterText(find.byType(TextField), 'notes');
    await tester.pump(const Duration(milliseconds: 400));
    expect(asked.last, 'notes');
    expect(find.text('note.txt'), findsOneWidget, reason: 'not an empty page with a circle');
    // An answer that comes late does not take the place of a newer one.
    final late = wait;
    wait = Completer<void>()..complete();
    await tester.enterText(find.byType(TextField), 'letter');
    await tester.pump(const Duration(milliseconds: 400));
    await tester.pump();
    expect(find.text('letter.txt'), findsOneWidget);
    late.complete();
    await tester.pumpAndSettle();
    expect(find.text('letter.txt'), findsOneWidget);
    // Emptied: nothing is asked, nothing stays.
    final before = asked.length;
    await tester.enterText(find.byType(TextField), '');
    await tester.pumpAndSettle();
    expect(find.text('letter.txt'), findsNothing);
    expect(asked.length, before);
  });

  testWidgets('a song found by search plays on with the songs of its own folder', (tester) async {
    final asked = <String>[];
    final client = MockClient((r) async {
      asked.add(r.url.path);
      if (r.url.path.endsWith('/search')) return http.Response(jsonEncode({'items': [{'id': 's2', 'parent_id': 'album', 'name': '02 Two.mp3', 'kind': 'file', 'size': 1, 'rev': 1, 'mtime': 0, 'mime': 'audio/mpeg'}]}), 200);
      if (r.url.path.contains('/nodes/album')) {
        return http.Response(jsonEncode({'items': [for (final n in ['01 One', '02 Two', '03 Three']) {'id': n, 'parent_id': 'album', 'name': '$n.mp3', 'kind': 'file', 'size': 1, 'rev': 1, 'mtime': 0, 'mime': 'audio/mpeg'}]}), 200);
      }
      return http.Response(jsonEncode({'items': []}), 200);
    });
    final api = Api('https://k', token: 't', client: client);
    final opened = <String>[];
    await tester.pumpWidget(app(Builder(builder: (c) => TextButton(onPressed: () => Navigator.push(c, SearchRoute(SearchPage(api, (n) async => opened.add(n.id), (n) async {}))), child: const Text('start')))));
    await tester.tap(find.text('start'));
    await tester.pumpAndSettle();
    // A field of its own size, inside the bar, not up to the status bar (K1013).
    final bar = tester.getRect(find.byType(AppBar)), field = tester.getRect(find.byType(TextField));
    expect(field.height, lessThan(50));
    expect(field.top, greaterThan(bar.top + 4));
    await tester.enterText(find.byType(TextField), 'two');
    await tester.pumpAndSettle();
    await tester.tap(find.text('02 Two.mp3'));
    await tester.pump(const Duration(milliseconds: 300));
    expect(opened, isEmpty, reason: 'not the folder behind\'s songs');
    expect(asked.any((p) => p.contains('/nodes/album')), true, reason: 'its own folder was asked for');
  });

  testWidgets('what is written in a file or a photo is found too, under its own heading, once', (tester) async {
    Map<String, Object?> file(String id, String name, String mime) => {'id': id, 'parent_id': 'docs', 'name': name, 'kind': 'file', 'size': 1, 'rev': 1, 'mtime': 0, 'mime': mime};
    var inside = [
      {'node': file('p1', 'IMG_4417.jpg', 'image/jpeg'), 'snippet': 'MARKET\nÇilek reçeli  89,90'},
      {'node': file('n1', 'jam.txt', 'text/plain'), 'snippet': 'strawberry jam'},
    ];
    var named = [file('n1', 'jam.txt', 'text/plain')];
    final client = MockClient((r) async {
      if (r.url.path.endsWith('/search')) return http.Response(jsonEncode({'items': named, 'inside': inside}), 200, headers: {'content-type': 'application/json; charset=utf-8'});
      return http.Response(jsonEncode({'items': []}), 200);
    });
    final opened = <String>[];
    await tester.pumpWidget(app(Builder(builder: (c) => TextButton(onPressed: () => Navigator.push(c, SearchRoute(SearchPage(Api('https://k', token: 't', client: client), (n) async => opened.add(n.id), (n) async {}))), child: const Text('start')))));
    await tester.tap(find.text('start'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField), 'jam');
    await tester.pumpAndSettle();
    expect(find.text('Inside files'), findsOneWidget);
    expect(find.text('MARKET Çilek reçeli 89,90'), findsOneWidget);
    expect(find.text('jam.txt'), findsOneWidget, reason: 'found by its name: not said twice');
    await tester.tap(find.text('IMG_4417.jpg'));
    expect(opened, ['p1']);
    // Found by its words alone: there is no "Nothing found".
    named = [];
    await tester.enterText(find.byType(TextField), 'jam ');
    await tester.enterText(find.byType(TextField), 'jams');
    await tester.pumpAndSettle();
    expect(find.text('strawberry jam'), findsOneWidget);
    // A server from before says nothing of it.
    inside = [];
    await tester.enterText(find.byType(TextField), 'other');
    await tester.pumpAndSettle();
    expect(find.text('Nothing found'), findsOneWidget);
    expect(find.text('Inside files'), findsNothing);
  });

  // From search to where a file lies, and back to the search as it was (the owner, 2026-12-09).
  testWidgets('Show in folder from search comes back to the search, its words and what it found', (tester) async {
    final client = MockClient((r) async {
      if (r.url.path.endsWith('/search')) return http.Response(jsonEncode({'items': [{'id': 'n1', 'parent_id': 'docs', 'name': 'notes.txt', 'kind': 'file', 'size': 1, 'rev': 1, 'mtime': 0, 'mime': 'text/plain'}]}), 200);
      return http.Response(jsonEncode({'items': []}), 200);
    });
    final api = Api('https://k', token: 't', client: client);
    late BuildContext outer;
    await tester.pumpWidget(app(Builder(builder: (c) {
      outer = c;
      return TextButton(
        onPressed: () => Navigator.push(c, SearchRoute(SearchPage(api, (n) async {}, (n) => Navigator.push(outer, MaterialPageRoute(builder: (_) => const Scaffold(body: Text('the folder'))))))),
        child: const Text('start'),
      );
    })));
    await tester.tap(find.text('start'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField), 'notes');
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('Show in folder'));
    await tester.pumpAndSettle();
    expect(find.text('the folder'), findsOneWidget);
    Navigator.of(tester.element(find.text('the folder'))).pop();
    await tester.pumpAndSettle();
    expect(find.text('the folder'), findsNothing);
    expect(find.text('notes.txt'), findsOneWidget, reason: 'the search, with what it found');
    expect(tester.widget<TextField>(find.byType(TextField)).controller!.text, 'notes');
  });

  // K7204 (the owner, 2026-12-12): filters at the end of the bar: a kind, endings, a size, how recent, and hidden files
  // left out; with a filter the name may be empty; each chosen one is a chip that takes it away.
  testWidgets('search filters go to the server, show as chips, and work without a name', (tester) async {
    final asked = <Map<String, String>>[];
    final client = MockClient((r) async {
      if (r.url.path.endsWith('/search')) {
        asked.add(r.url.queryParameters);
        return http.Response(jsonEncode({'items': [{'id': 'b1', 'parent_id': 'docs', 'name': 'big.pdf', 'kind': 'file', 'size': 5 << 20, 'rev': 1, 'mtime': 0, 'mime': 'application/pdf'}]}), 200);
      }
      return http.Response(jsonEncode({'items': []}), 200);
    });
    final api = Api('https://k', token: 't', client: client);
    await tester.pumpWidget(app(Builder(builder: (c) => TextButton(onPressed: () => Navigator.push(c, SearchRoute(SearchPage(api, (n) async {}, (n) async {}))), child: const Text('start')))));
    await tester.tap(find.text('start'));
    await tester.pumpAndSettle();
    expect(asked, isEmpty, reason: 'nothing typed, nothing chosen: nothing asked');
    final button = find.byKey(const ValueKey('search-filters'));
    expect(tester.widget<IconButton>(button).isSelected, false);
    // One way out, the arrow (the owner, 2026-12-12): an X beside it looked like a second.
    expect(find.descendant(of: find.byType(AppBar), matching: find.byIcon(LucideIcons.chevronLeft)), findsOneWidget);
    expect(find.descendant(of: find.byType(AppBar), matching: find.byIcon(LucideIcons.x)), findsNothing);

    await tester.tap(button);
    await tester.pumpAndSettle();
    expect(find.text('Search filters'), findsOneWidget);
    expect(tester.widget<Switch>(find.byKey(const ValueKey('filters-hidden'))).value, true, reason: 'hidden files are searched unless left out');
    await tester.tap(find.byKey(const ValueKey('kind-documents')));
    await tester.enterText(find.byKey(const ValueKey('filters-ext')), '.PDF, docx');
    await tester.tap(find.byKey(ValueKey('size-${1 << 20}')));
    await tester.ensureVisible(find.byKey(const ValueKey('filters-hidden')));
    await tester.tap(find.byKey(const ValueKey('filters-hidden')));
    await tester.pumpAndSettle();
    await tester.ensureVisible(find.byKey(const ValueKey('filters-apply')));
    await tester.tap(find.byKey(const ValueKey('filters-apply')));
    await tester.pumpAndSettle();

    expect(asked.last, {'q': '', 'type': 'documents', 'ext': 'pdf,docx', 'min_size': '${1 << 20}', 'no_hidden': '1'}, reason: 'no name needed with a filter');
    expect(find.text('big.pdf'), findsOneWidget);
    expect(tester.widget<IconButton>(button).isSelected, true);
    for (final chip in ['Documents', '.pdf .docx', 'At least 1.0 MB', 'Without hidden files']) {
      expect(find.widgetWithText(InputChip, chip), findsOneWidget, reason: chip);
    }

    await tester.tap(find.byTooltip('Remove filter: Documents'));
    await tester.pumpAndSettle();
    expect(asked.last.containsKey('type'), false);
    expect(find.widgetWithText(InputChip, 'Documents'), findsNothing);

    await tester.enterText(find.byType(TextField), 'big');
    await tester.pumpAndSettle();
    expect(asked.last['q'], 'big');
    expect(asked.last['ext'], 'pdf,docx', reason: 'the filters stay while typing');
  });

  testWidgets('what others shared is one entry at the top of My files, only there and only when there is some', (tester) async {
    var sharedCount = 1;
    final client = MockClient((r) async {
      if (r.url.path.endsWith('/shared-with-me')) {
        return http.Response(jsonEncode({'folders': [for (var i = 0; i < sharedCount; i++) {'node': {'id': 's$i', 'name': 'Team', 'kind': 'dir', 'size': 0, 'rev': 1, 'mtime': 0}, 'shared_by': 'ali', 'in_my_files': false}], 'items': []}), 200);
      }
      return http.Response(jsonEncode({'items': [{'id': 'd', 'parent_id': 'root', 'name': 'Docs', 'kind': 'dir', 'size': 0, 'rev': 1, 'mtime': 0}]}), 200);
    });
    final api = Api('https://k', token: 't', client: client);
    final me = App(api: api, me: Me('robin', 'root', 1 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(app(FilesScreen(api: api, folderId: 'root', title: 'My files', app: me)));
    await tester.pumpAndSettle();
    expect(find.text('Shared with me'), findsOneWidget);
    expect(find.text('1'), findsOneWidget);
    expect(find.text('Team'), findsNothing, reason: 'not among my files unless I chose so');
    await tester.tap(find.text('Shared with me'));
    await tester.pumpAndSettle();
    // By whose it is, people along the top (K904, D5).
    expect(find.text('ali'), findsWidgets);
    expect(find.text('Team'), findsOneWidget);

    await tester.pumpWidget(const SizedBox()); // a fresh app, without the page opened above
    await tester.pumpWidget(app(FilesScreen(api: api, folderId: 'd', title: 'Docs', app: me)));
    await tester.pumpAndSettle();
    expect(find.text('Shared with me'), findsNothing, reason: 'only in My files itself');

    sharedCount = 0;
    await tester.pumpWidget(app(FilesScreen(key: UniqueKey(), api: api, folderId: 'root', title: 'My files', app: me)));
    await tester.pumpAndSettle();
    expect(find.text('Shared with me'), findsNothing, reason: 'nothing shared, nothing to show');
  });

  // The owner, 2026-12-22: not wanted there. The search is in the bar at the top.
  testWidgets('My files has its search at the top alone', (tester) async {
    final api = Api('https://k', client: MockClient((_) async => http.Response('{"items":[]}', 200)));
    await tester.pumpWidget(app(FilesScreen(api: api, folderId: 'root', title: 'My files')));
    await tester.pumpAndSettle();
    expect(find.widgetWithText(OutlinedButton, 'Search in KeptBox'), findsNothing);
    await tester.tap(find.byTooltip('Search in KeptBox'));
    await tester.pumpAndSettle();
    expect(find.byType(TextField), findsOneWidget);
  });

  testWidgets('list pictures use the same corner radius as grid pictures', (tester) async {
    final node = Node('pic', 'pic.jpg', false, 10, 'image/jpeg', 1, 0);
    const picture = ColoredBox(color: Colors.grey);
    await tester.pumpWidget(app(Scaffold(body: Column(children: [
      SizedBox(width: 180, height: 180, child: FileCard(api: null, node: node, picture: picture, onTap: () {})),
      for (final large in [false, true]) FileTile(api: null, node: node, picture: picture, large: large, onTap: () {}),
    ]))));
    BorderRadiusGeometry radius(Type kind, {int index = 0}) => tester.widget<ClipRRect>(
      find.descendant(of: find.byType(kind).at(index), matching: find.byType(ClipRRect)).last,
    ).borderRadius;
    expect(radius(FileTile), radius(FileCard));
    expect(radius(FileTile, index: 1), radius(FileCard));
  });

  testWidgets('on a grid card the heart is top left, away from a video\'s time top right', (tester) async {
    final film = Node('v', 'clip.mp4', false, 10, 'video/mp4', 1, 0, favorite: true, durationMs: 83000);
    await tester.pumpWidget(app(Center(child: SizedBox(width: 200, height: 220, child: FileCard(api: null, picture: const ColoredBox(color: Colors.grey), node: film, onTap: () {})))));
    final card = tester.getRect(find.byType(FileCard)), heart = tester.getRect(find.byType(FavoriteMark));
    expect(heart.center.dx < card.center.dx, true, reason: 'on the left');
    expect(heart.top - card.top < 20, true, reason: 'at the top');
    await tester.pumpWidget(app(Center(child: SizedBox(width: 200, height: 220, child: FileCard(api: null, picture: const ColoredBox(color: Colors.grey), node: film, selected: true, onTap: () {})))));
    expect(find.byType(FavoriteMark), findsNothing, reason: 'the tick of a choice takes its place');
  });

  test('every kind of file has its place', () {
    Node n(String name, [String? mime]) => Node(name, name, false, 1, mime, 1, 0);
    expect(kindOf(n('a.jpg')), Kind.image);
    expect(kindOf(n('b', 'image/png')), Kind.image);
    expect(kindOf(n('a.mkv')), Kind.video);
    expect(kindOf(n('a.mp3')), Kind.audio);
    expect(kindOf(n('a.pdf')), Kind.pdf);
    expect(kindOf(n('a.tar.gz')), Kind.archive);
    expect(kindOf(n('a.md')), Kind.text);
    expect(kindOf(n('a.bin')), Kind.other);
    expect(kindOf(Node('d', 'd.jpg', true, 0, null, 1, 0)), Kind.folder);
  });

  testWidgets('files open newest first, and the order chosen last is kept', (tester) async {
    SharedPreferences.setMockInitialValues({'files-grid': false}); // as a list
    SortOrder.instance = SortOrder();
    addTearDown(() => SortOrder.instance = SortOrder());
    final client = MockClient((r) async => http.Response(jsonEncode({'items': [
          {'id': 'o', 'name': 'a-old.txt', 'kind': 'file', 'size': 1, 'rev': 1, 'mtime': 1000},
          {'id': 'n', 'name': 'b-new.txt', 'kind': 'file', 'size': 1, 'rev': 1, 'mtime': 9000},
        ]}), 200));
    await tester.pumpWidget(app(FilesScreen(api: Api('https://k', token: 't', client: client), folderId: 'root', title: 'My files')));
    await tester.pumpAndSettle();
    expect(tester.getTopLeft(find.text('b-new.txt')).dy, lessThan(tester.getTopLeft(find.text('a-old.txt')).dy));
    final p = await SharedPreferences.getInstance();
    await p.setString('files-sort', 'name');
    await p.setBool('files-sort-down', false);
    SortOrder.instance = SortOrder(); // as when the app starts again
    await tester.pumpWidget(const SizedBox());
    await tester.pumpWidget(app(FilesScreen(api: Api('https://k', token: 't', client: client), folderId: 'root', title: 'My files')));
    await tester.pumpAndSettle();
    expect(tester.getTopLeft(find.text('a-old.txt')).dy, lessThan(tester.getTopLeft(find.text('b-new.txt')).dy));
  });

  test('by type: the ending, then the name; folders still first', () {
    final items = [Node('1', 'b.mp3', false, 1, null, 1, 0), Node('2', 'a.wav', false, 1, null, 1, 0), Node('3', 'a.mp3', false, 1, null, 1, 0), Node('4', 'Notes', true, 0, null, 1, 0), Node('5', 'README', false, 1, null, 1, 0)];
    expect(sorted(items, 'type', false).map((n) => n.name), ['Notes', 'README', 'a.mp3', 'b.mp3', 'a.wav']);
  });

  testWidgets('a kind\'s excluded folders: added from the folders, taken away with their cross', (tester) async {
    final sent = <List<dynamic>>[];
    var now = <Map<String, dynamic>>[];
    Map<String, dynamic> dir(String id, String name) => {'id': id, 'parent_id': 'root', 'name': name, 'kind': 'dir', 'size': 0, 'rev': 1, 'mtime': 0};
    final client = MockClient((r) async {
      if (r.url.path.endsWith('/me/included/audio')) return http.Response(jsonEncode({'items': []}), 200);
      if (r.url.path.endsWith('/me/excluded/audio')) {
        if (r.method == 'PUT') {
          final ids = (jsonDecode(r.body)['folders'] as List);
          sent.add(ids);
          now = [for (final id in ids) dir(id, id == 'rec' ? 'Recordings' : id)];
        }
        return http.Response(jsonEncode({'items': now}), 200);
      }
      return http.Response(jsonEncode({'items': [dir('rec', 'Recordings')]}), 200);
    });
    final api = Api('https://k', token: 't', client: client);
    final me = App(api: api, me: Me('robin', 'root', 1 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(app(ExcludedFoldersScreen(app: me, type: 'audio', title: 'Audio and music')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Add a folder'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Recordings'));
    await tester.pumpAndSettle();
    await tester.tap(find.widgetWithText(FilledButton, 'Exclude this folder'));
    await tester.pumpAndSettle();
    expect(sent.last, ['rec']);
    expect(find.text('Recordings'), findsOneWidget);
    await tester.tap(find.byTooltip('Remove Recordings'));
    await tester.pumpAndSettle();
    expect(sent.last, isEmpty);
    expect(find.text('Recordings'), findsNothing);
  });

  testWidgets('a kind\'s folders, only these: chosen from the folders, the way back to all forgets them, and again brings them back (2026-12-05)', (tester) async {
    final sent = <String, List<List<dynamic>>>{'included': [], 'excluded': []};
    final now = <String, List<Map<String, dynamic>>>{'included': [], 'excluded': []};
    Map<String, dynamic> dir(String id, String name) => {'id': id, 'parent_id': 'root', 'name': name, 'kind': 'dir', 'size': 0, 'rev': 1, 'mtime': 0};
    final names = {'root': 'robin', 'docs': 'Docs', 'work': 'Work', 'old': 'Old', 'new': 'New'};
    final client = MockClient((r) async {
      if (r.url.path.endsWith('/me/included/documents/shown')) return http.Response(jsonEncode({'items': [dir('root', 'robin'), dir('old', 'Old'), dir('work', 'Work')]}), 200);
      final list = RegExp(r'/me/(included|excluded)/documents$').firstMatch(r.url.path)?.group(1);
      if (list != null) {
        if (r.method == 'PUT') {
          final ids = (jsonDecode(r.body)['folders'] as List);
          sent[list]!.add(ids);
          now[list] = [for (final id in ids) dir(id, names[id]!)];
        }
        return http.Response(jsonEncode({'items': now[list]}), 200);
      }
      return http.Response(jsonEncode({'items': [dir('docs', 'Docs'), dir('work', 'Work')]}), 200);
    });
    final api = Api('https://k', token: 't', client: client);
    final me = App(api: api, me: Me('robin', 'root', 1 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(app(ExcludedFoldersScreen(app: me, type: 'documents', title: 'Documents')));
    await tester.pumpAndSettle();
    expect(find.text('Choose folders'), findsOneWidget);
    expect(find.text('Left out of Documents only. The files stay where they are.'), findsOneWidget, reason: 'all but some, as before, until chosen otherwise');
    await tester.tap(find.text('Only these'));
    await tester.pumpAndSettle();
    expect(find.text('Documents shows only what is in these folders. The files stay where they are.'), findsOneWidget);
    // It begins with the folders that show now, and one added is beside them (the owner, 2026-12-24).
    expect(sent['included'], [['root', 'old', 'work']]);
    expect(find.text('Files in no folder'), findsOneWidget);
    expect(find.text('robin'), findsNothing);
    await tester.tap(find.text('Add a folder'));
    await tester.pumpAndSettle();
    expect(find.text('Choose a folder'), findsOneWidget);
    await tester.tap(find.text('Docs'));
    await tester.pumpAndSettle();
    await tester.tap(find.widgetWithText(FilledButton, 'Show this folder'));
    await tester.pumpAndSettle();
    expect(sent['included']!.last, ['root', 'old', 'work', 'docs'], reason: 'the earlier ones stay');
    for (final gone in ['Files in no folder', 'Old', 'Work']) {
      await tester.tap(find.byTooltip('Remove $gone'));
      await tester.pumpAndSettle();
    }
    expect(sent['included']!.last, ['docs']);
    expect(find.byKey(const ValueKey('kept-docs')), findsOneWidget);
    // Its name opens it, to see what is in it (2026-12-06, the owner); back comes here again.
    await tester.tap(find.descendant(of: find.byKey(const ValueKey('kept-docs')), matching: find.text('Docs')));
    await tester.pumpAndSettle();
    final opened = find.byType(FilesScreen);
    expect(opened, findsOneWidget);
    expect(tester.widget<FilesScreen>(opened).folderId, 'docs');
    Navigator.of(tester.element(opened)).pop();
    await tester.pumpAndSettle();
    expect(find.byType(FilesScreen), findsNothing);
    expect(find.byKey(const ValueKey('kept-docs')), findsOneWidget);
    // Back to all: on the server at once.
    await tester.tap(find.text('All, except these'));
    await tester.pumpAndSettle();
    expect(sent['included']!.last, isEmpty);
    expect(find.byKey(const ValueKey('kept-docs')), findsNothing);
    // Only these again, while here: Docs comes back.
    await tester.tap(find.text('Only these'));
    await tester.pumpAndSettle();
    expect(sent['included']!.last, ['docs']);
    await tester.tap(find.byTooltip('Remove Docs'));
    await tester.pumpAndSettle();
    expect(sent['included']!.last, isEmpty);
    expect(sent['excluded'], isEmpty, reason: 'the list of those left out untouched');
    // Opened again with some chosen: in that way at once.
    now['included'] = [dir('work', 'Work')];
    await tester.pumpWidget(app(const SizedBox()));
    await tester.pumpWidget(app(ExcludedFoldersScreen(app: me, type: 'documents', title: 'Documents')));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('kept-work')), findsOneWidget);
    expect(find.text('Documents shows only what is in these folders. The files stay where they are.'), findsOneWidget);
  });

  testWidgets('Photos, only these: begins with what shows; of what is not in, the phone\'s backup is suggested first, then the server\'s (2026-12-24)', (tester) async {
    final sent = <List<dynamic>>[];
    var now = <Map<String, dynamic>>[];
    Map<String, dynamic> dir(String id, String name, [String parent = 'root']) => {'id': id, 'parent_id': parent, 'name': name, 'kind': 'dir', 'size': 0, 'rev': 1, 'mtime': 0};
    final folders = {'phone': dir('phone', 'Phone'), 'cam': dir('cam', 'Camera', 'phone'), 'pics': dir('pics', 'Pictures'), 'y23': dir('y23', '2023', 'pics')};
    final client = MockClient((r) async {
      final p = r.url.path;
      if (p.endsWith('/me/included/media')) {
        if (r.method == 'PUT') {
          final ids = jsonDecode(r.body)['folders'] as List;
          sent.add(ids);
          now = [for (final id in ids) folders[id]!];
        }
        return http.Response(jsonEncode({'items': now}), 200);
      }
      if (p.endsWith('/me/included/media/shown')) return http.Response(jsonEncode({'items': [folders['phone'], folders['pics']]}), 200);
      if (p.endsWith('/me/included/media/suggested')) {
        return http.Response(jsonEncode({'items': [
          // The phone's own folder again: listed once, as the phone's.
          {'node': folders['cam'], 'path': ['Phone'], 'above': ['phone'], 'items': 7, 'dated': 7},
          {'node': folders['pics'], 'path': [], 'above': [], 'items': 1234, 'dated': 1200},
          {'node': folders['y23'], 'path': ['Pictures'], 'above': ['pics'], 'items': 40, 'dated': 40},
        ]}), 200);
      }
      if (p.endsWith('/nodes/cam/path')) return http.Response(jsonEncode({'items': [{'id': 'root', 'name': 'robin', 'kind': 'dir', 'size': 0, 'rev': 1, 'mtime': 0}, folders['phone'], folders['cam']]}), 200);
      if (p.endsWith('/nodes/gone/path')) return http.Response(jsonEncode({'error': {'code': 'not_found', 'message': 'not found'}}), 404);
      if (p.endsWith('/me/excluded/media')) return http.Response(jsonEncode({'items': []}), 200);
      return http.Response(jsonEncode({'items': []}), 200);
    });
    final before = ExcludedFoldersScreen.backedUp;
    ExcludedFoldersScreen.backedUp = () async => {'cam', 'gone'}; // one deleted on the server since
    addTearDown(() => ExcludedFoldersScreen.backedUp = before);
    final api = Api('https://k', token: 't', client: client);
    final me = App(api: api, me: Me('robin', 'root', 1 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(app(ExcludedFoldersScreen(app: me, type: 'media', title: 'Photos')));
    await tester.pumpAndSettle();
    expect(find.text('Suggested'), findsNothing, reason: 'suggestions are for choosing only some');
    await tester.tap(find.text('Only these'));
    await tester.pumpAndSettle();
    expect(sent.last, ['phone', 'pics'], reason: 'nothing goes from Photos by choosing it');
    expect(find.byKey(const ValueKey('kept-phone')), findsOneWidget);
    expect(find.text('Suggested'), findsNothing, reason: 'all of it is in');
    // Taken away: what the phone backs up in it is suggested, as the phone's.
    await tester.tap(find.byTooltip('Remove Phone'));
    await tester.pumpAndSettle();
    expect(sent.last, ['pics']);
    expect(find.text('Backed up from this phone · Phone'), findsOneWidget);
    expect(find.byKey(const ValueKey('suggested-gone')), findsNothing);
    expect(find.byKey(const ValueKey('suggested-y23')), findsNothing, reason: 'inside a folder kept to');
    await tester.tap(find.byTooltip('Remove Pictures'));
    await tester.pumpAndSettle();
    expect(find.text('1234 photos and videos'), findsOneWidget);
    expect(find.text('40 photos and videos · Pictures'), findsOneWidget);
    // One added: the one inside it goes from the suggestions too.
    await tester.tap(find.byTooltip('Add Pictures'));
    await tester.pumpAndSettle();
    expect(sent.last, ['pics']);
    expect(find.byKey(const ValueKey('suggested-y23')), findsNothing);
    await tester.tap(find.byTooltip('Remove Pictures'));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('suggested-all')));
    await tester.pumpAndSettle();
    expect(sent.last, ['cam', 'pics', 'y23']);
  });

  testWidgets('Try again shows it is trying, and says so when the server still does not answer (2026-12-05)', (tester) async {
    final hold = Completer<void>();
    var away = true;
    await tester.pumpWidget(app(Scaffold(body: NoServerBanner(message: 'No connection.', onRetry: () => hold.future, stillAway: () => away))));
    await tester.tap(find.text('Try again'));
    await tester.pump();
    expect(find.text('Trying…'), findsOneWidget, reason: 'the tap is seen at once');
    expect(tester.widget<TextButton>(find.byKey(const ValueKey('try-again'))).onPressed, isNull, reason: 'not twice at once');
    hold.complete();
    await tester.pumpAndSettle();
    expect(find.text('Try again'), findsOneWidget);
    expect(find.text('Still no connection to your server.'), findsOneWidget);
    // Back this time: nothing said, the page that asked fills again.
    ScaffoldMessenger.of(tester.element(find.byType(NoServerBanner))).clearSnackBars();
    await tester.pumpAndSettle();
    away = false;
    await tester.pumpWidget(app(Scaffold(body: NoServerBanner(message: 'No connection.', onRetry: () async {}, stillAway: () => away))));
    await tester.tap(find.text('Try again'));
    await tester.pumpAndSettle();
    expect(find.text('Still no connection to your server.'), findsNothing);
  });

  testWidgets('Show in folder: where it lies, the folders above it each a tap away, and back to where it was shown from (2026-12-06)', (tester) async {
    Map<String, dynamic> node(String id, String? parent, String name, {bool dir = true}) => {'id': id, 'parent_id': parent, 'name': name, 'kind': dir ? 'dir' : 'file', 'size': 0, 'rev': 1, 'mtime': 0};
    final nodes = {
      'root': node('root', null, 'robin'),
      'cam': node('cam', 'root', 'Camera'),
      'trip': node('trip', 'cam', 'Trip'),
      'p1': node('p1', 'trip', 'p1.jpg', dir: false),
    };
    final client = MockClient((r) async {
      final path = RegExp(r'^/api/v1/nodes/([^/]+)/path$').firstMatch(r.url.path);
      if (path != null) {
        final out = <Map<String, dynamic>>[];
        for (String? id = path.group(1); id != null; id = nodes[id]!['parent_id'] as String?) {
          out.insert(0, nodes[id]!);
        }
        return http.Response(jsonEncode({'items': out}), 200);
      }
      final children = RegExp(r'^/api/v1/nodes/([^/]+)/children$').firstMatch(r.url.path);
      if (children != null) return http.Response(jsonEncode({'items': [for (final n in nodes.values) if (n['parent_id'] == children.group(1)) n], 'total': 1}), 200);
      return http.Response(jsonEncode({'items': []}), 200);
    });
    final api = Api('https://k', token: 't', client: client);
    final me = App(api: api, me: Me('robin', 'root', 1 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(app(Builder(builder: (c) => Scaffold(body: Center(child: TextButton(onPressed: () => revealInFolder(c, api, me, Node.fromJson(nodes['p1']!)), child: const Text('Photos here')))))));
    await tester.tap(find.text('Photos here'));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('folder-trail')), findsOneWidget);
    final trail = find.byKey(const ValueKey('folder-trail'));
    expect(find.descendant(of: trail, matching: find.text('My files')), findsOneWidget);
    expect(find.descendant(of: trail, matching: find.text('Camera')), findsOneWidget);
    expect(find.descendant(of: trail, matching: find.text('Trip')), findsOneWidget, reason: 'and the folder itself, at its end');
    expect(find.text('p1.jpg'), findsOneWidget);
    // Back: to where it was shown from, not up a folder (2026-12-06, the owner): the trail is for going up.
    await tester.binding.handlePopRoute(); // Android's back
    await tester.pumpAndSettle();
    expect(find.text('Photos here'), findsOneWidget);
    expect(find.byType(FilesScreen), findsNothing);
    // Up by the trail: Camera, with Trip in it marked.
    await tester.tap(find.text('Photos here'));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('trail-1')));
    await tester.pumpAndSettle();
    expect(find.descendant(of: find.byType(AppBar), matching: find.text('Camera')), findsNWidgets(2), reason: 'its title, and the end of its trail');
    expect(find.byKey(const ValueKey('trail-0')), findsOneWidget, reason: 'My files above it');
    expect(find.byKey(const ValueKey('trail-1')), findsNothing, reason: 'nothing more above');
    expect(find.text('Trip'), findsOneWidget, reason: 'the folder it came up from, in the list');
    // A tap on the top of the trail: My files.
    await tester.tap(find.byKey(const ValueKey('trail-0')));
    await tester.pumpAndSettle();
    expect(find.descendant(of: find.byType(AppBar), matching: find.text('My files')), findsOneWidget);
    expect(find.byKey(const ValueKey('folder-trail')), findsNothing, reason: 'nothing above the top');
    // Back is where it was shown from still.
    await tester.binding.handlePopRoute(); // Android's back
    await tester.pumpAndSettle();
    expect(find.text('Photos here'), findsOneWidget);
    await tester.pump(const Duration(seconds: 2)); // the marks on what it came up from fade
  });

  testWidgets('Photos\' list has the folders shared with me, each with its switch (K1710)', (tester) async {
    final put = <String, dynamic>{};
    final client = MockClient((r) async {
      if (r.url.path.endsWith('/shared-with-me')) {
        return http.Response(jsonEncode({'items': [], 'folders': [{'node': {'id': 'fam', 'parent_id': null, 'name': 'Family', 'kind': 'dir', 'size': 0, 'rev': 1, 'mtime': 0}, 'shared_by': 'esra', 'in_my_files': false, 'in_photos': false}]}), 200);
      }
      if (r.url.path.endsWith('/in-photos')) {
        put[r.url.path] = jsonDecode(r.body)['on'];
        return http.Response('', 204);
      }
      return http.Response(jsonEncode({'items': []}), 200);
    });
    final api = Api('https://k', token: 't', client: client);
    final me = App(api: api, me: Me('robin', 'root', 1 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(app(ExcludedFoldersScreen(app: me, type: 'media', title: 'Photos')));
    await tester.pumpAndSettle();
    expect(find.text('Shared with me'), findsOneWidget);
    expect(find.text('Family'), findsOneWidget);
    expect(find.text('Shared by esra'), findsOneWidget);
    expect(tester.widget<Switch>(find.byKey(const ValueKey('shared-photos-fam'))).value, false);
    await tester.tap(find.byKey(const ValueKey('shared-photos-fam')));
    await tester.pumpAndSettle();
    expect(put['/api/v1/shared/fam/in-photos'], true);
    expect(tester.widget<Switch>(find.byKey(const ValueKey('shared-photos-fam'))).value, true);
  });

  testWidgets('Only these, and a folder shown in Photos: what the server could not keep goes back as it was', (tester) async {
    final family = {'node': {'id': 'fam', 'parent_id': null, 'name': 'Family', 'kind': 'dir', 'size': 0, 'rev': 1, 'mtime': 0}, 'shared_by': 'esra', 'in_my_files': false, 'in_photos': false};
    final client = MockClient((r) async {
      if (r.method != 'GET') return http.Response(jsonEncode({'error': {'code': 'internal', 'message': 'Something went wrong'}}), 500);
      if (r.url.path.endsWith('/shared-with-me')) return http.Response(jsonEncode({'items': [], 'folders': [family]}), 200);
      if (r.url.path.endsWith('/shown')) return http.Response(jsonEncode({'items': [{'id': 'docs', 'parent_id': 'root', 'name': 'Docs', 'kind': 'dir', 'size': 0, 'rev': 1, 'mtime': 0}]}), 200);
      return http.Response(jsonEncode({'items': []}), 200);
    });
    final api = Api('https://k', token: 't', client: client);
    final me = App(api: api, me: Me('robin', 'root', 1 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(app(ExcludedFoldersScreen(app: me, type: 'documents', title: 'Documents')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Only these'));
    await tester.pumpAndSettle();
    expect(find.text('Something went wrong'), findsOneWidget);
    expect(find.text('Left out of Documents only. The files stay where they are.'), findsOneWidget, reason: 'the server still shows all of them');
    await tester.pump(const Duration(seconds: 10));
    await tester.pumpWidget(app(SharedScreen(api: api, app: me)));
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('More actions').first);
    await tester.pumpAndSettle();
    await tester.tap(find.text('Show in Photos'));
    await tester.pumpAndSettle();
    expect(tester.widget<Switch>(find.byType(Switch).last).value, false);
    expect(find.text('Something went wrong'), findsOneWidget, reason: 'the switch went back without a word');
    await tester.pump(const Duration(seconds: 10));
  });

  testWidgets('another kind\'s list has no shared part', (tester) async {
    var asked = false;
    final client = MockClient((r) async {
      if (r.url.path.endsWith('/shared-with-me')) asked = true;
      return http.Response(jsonEncode({'items': []}), 200);
    });
    final api = Api('https://k', token: 't', client: client);
    final me = App(api: api, me: Me('robin', 'root', 1 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(app(ExcludedFoldersScreen(app: me, type: 'audio', title: 'Audio and music')));
    await tester.pumpAndSettle();
    expect(asked, false);
    expect(find.text('Shared with me'), findsNothing);
  });

  test('folders first, then the chosen order', () {
    final a = Node('a', 'b.txt', false, 5, null, 1, 10), b = Node('b', 'a.txt', false, 9, null, 1, 5), d = Node('d', 'z', true, 0, null, 1, 0);
    expect(sorted([a, b, d], 'name', false).map((n) => n.id), ['d', 'b', 'a']);
    expect(sorted([a, b, d], 'size', true).map((n) => n.id), ['d', 'b', 'a']);
    expect(sorted([a, b, d], 'date', true).map((n) => n.id), ['d', 'a', 'b']);
  });

  testWidgets('text comes in the language of the catalogue', (tester) async {
    I18n.use({'My files': 'Dosyalarım', 'This folder is empty': 'Bu klasör boş'});
    expect(t('My files'), 'Dosyalarım');
    expect(t('not there'), 'not there');
    I18n.use({'Moved “{name}” to the trash': '“{name}” taşındı'});
    expect(t('Moved “{name}” to the trash', {'name': 'a'}), '“a” taşındı');
  });

  testWidgets('the app follows the phone: Arabic runs right to left, in Material\'s texts too', (tester) async {
    FlutterSecureStorage.setMockInitialValues({});
    SharedPreferences.setMockInitialValues({}); // of its own: alone it never got past the first picture
    tester.platformDispatcher.localesTestValue = const [Locale('ar')];
    addTearDown(tester.platformDispatcher.clearLocalesTestValue);
    await tester.pumpWidget(const KeptBoxApp());
    await tester.pumpAndSettle();
    final context = tester.element(find.byType(Start));
    expect(Directionality.of(context), TextDirection.rtl);
    expect(MaterialLocalizations.of(context).cancelButtonLabel, isNot('Cancel'));
  });

  group('the gallery', () {
    final images = [for (final n in ['a.jpg', 'b.jpg', 'c.jpg']) Node(n, n, false, 10, 'image/jpeg', 1, 0)];
    final api = Api('https://k', token: 't', client: MockClient((_) async => http.Response('', 404)));
    const size = Size(400, 800);

    Future<void> show(WidgetTester tester, {int start = 0}) async {
      tester.view.physicalSize = size;
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      await tester.pumpWidget(app(ImageScreen(api: api, images: images, start: start)));
      await tester.pumpAndSettle();
    }

    String title(WidgetTester tester) => tester.widget<Text>(find.descendant(of: find.byType(AppBar), matching: find.byType(Text)).first).data!;

    Future<void> doubleTap(WidgetTester tester) async {
      final at = tester.getCenter(find.byType(PageView));
      await tester.tapAt(at);
      await tester.pump(const Duration(milliseconds: 60));
      await tester.tapAt(at);
      await tester.pumpAndSettle();
    }

    Iterable<String> urls(WidgetTester tester) => tester.widgetList<Image>(find.byType(Image)).map((i) {
          final p = i.image;
          return ((p is ResizeImage ? p.imageProvider : p) as NetworkImage).url;
        });

    testWidgets('a list still arriving: the count follows it, and the same photo stays', (tester) async {
      tester.view.physicalSize = size;
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      final live = ValueNotifier<List<Node>>(images);
      addTearDown(live.dispose);
      await tester.pumpWidget(app(ImageScreen(api: api, images: images, start: 1, following: live)));
      await tester.pumpAndSettle();
      expect(find.text('2 / 3'), findsOneWidget);
      // Newer ones arrive before it, and older ones after: still b.jpg, now at its place in the whole.
      live.value = [Node('new', 'new.jpg', false, 10, 'image/jpeg', 1, 0), ...images, Node('doc', 'notes.pdf', false, 10, 'application/pdf', 1, 0), Node('old', 'old.jpg', false, 10, 'image/jpeg', 1, 0)];
      await tester.pumpAndSettle();
      expect(title(tester), 'b.jpg');
      expect(find.text('3 / 5'), findsOneWidget, reason: 'the PDF is not a picture to swipe to');
      await tester.fling(find.byType(PageView), const Offset(300, 0), 1000);
      await tester.pumpAndSettle();
      expect(title(tester), 'a.jpg');
    });

    testWidgets('no broken picture while the phone\'s own copy is still looked for; one once there is none', (tester) async {
      final asked = Completer<String?>();
      PhoneCopies.instance = PhoneCopies()
        ..place = (() async => Directory.systemTemp)
        ..find = ((name, size) => asked.future);
      addTearDown(() => PhoneCopies.instance = PhoneCopies());
      await show(tester);
      await tester.pumpAndSettle();
      expect(find.byIcon(LucideIcons.imageOff), findsNothing, reason: 'the server had no preview, but the phone may have the photo');
      asked.complete(null);
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 30)));
      await tester.pumpAndSettle();
      expect(find.byIcon(LucideIcons.imageOff), findsWidgets);
    });

    testWidgets('a picture turns and goes to the trash from the bar below', (tester) async {
      await show(tester);
      expect(find.descendant(of: find.byType(AppBar), matching: find.byTooltip('Rotate')), findsNothing);
      // Rotate where Keep offline was, Move to trash where Rotate was (2026-12-08, the owner).
      final bar = [for (final b in tester.widgetList<IconButton>(find.descendant(of: find.byType(ViewerBar), matching: find.byType(IconButton)))) b.tooltip];
      // Share where Open with was (2026-12-20, the owner); Open with is in More actions, which has Add to album first.
      expect(bar, ['Add to favorites', 'Rotate', 'Share', 'Move to trash', 'More actions']);
    });

    testWidgets('a film turns from the bar below too', (tester) async {
      tester.view.physicalSize = size;
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      await tester.pumpWidget(app(ImageScreen(api: api, images: [Node('v', 'clip.mp4', false, 10, 'video/mp4', 1, 0)])));
      await tester.pump(const Duration(milliseconds: 300));
      expect(find.descendant(of: find.byType(ViewerBar), matching: find.byTooltip('Rotate')), findsOneWidget);
      expect(find.descendant(of: find.byType(ViewerBar), matching: find.byTooltip('Move to trash')), findsOneWidget);
      expect(find.byTooltip('Keep offline'), findsNothing);
      await tester.tap(find.byTooltip('Rotate'));
      await tester.pump();
      expect(tester.widget<RotatedBox>(find.byType(RotatedBox).first).quarterTurns, 1);
      await tester.pumpWidget(const SizedBox());
      await tester.pump(const Duration(seconds: 1));
    });

    testWidgets('a swipe goes to the next and back, and stops at the ends', (tester) async {
      await show(tester, start: 1);
      expect(title(tester), 'b.jpg');
      expect(find.text('2 / 3'), findsOneWidget);
      await tester.fling(find.byType(PageView), const Offset(-300, 0), 1000);
      await tester.pumpAndSettle();
      expect(title(tester), 'c.jpg');
      await tester.fling(find.byType(PageView), const Offset(-300, 0), 1000);
      await tester.pumpAndSettle();
      expect(title(tester), 'c.jpg');
      await tester.fling(find.byType(PageView), const Offset(300, 0), 1000);
      await tester.pumpAndSettle();
      expect(title(tester), 'b.jpg');
    });

    testWidgets('a double tap zooms, the original comes in, and a swipe then pans', (tester) async {
      await show(tester);
      expect(urls(tester).where((u) => u.contains('/content')), isEmpty);
      await doubleTap(tester);
      expect(urls(tester).where((u) => u.contains('/nodes/a.jpg/content')), hasLength(1));
      await tester.fling(find.byType(PageView), const Offset(-300, 0), 1000);
      await tester.pumpAndSettle();
      expect(title(tester), 'a.jpg');
      await doubleTap(tester);
      await tester.fling(find.byType(PageView), const Offset(-300, 0), 1000);
      await tester.pumpAndSettle();
      expect(title(tester), 'b.jpg');
    });

    testWidgets('two fingers moving sideways zoom and do not turn the page', (tester) async {
      await show(tester);
      final c = tester.getCenter(find.byType(PageView));
      final one = await tester.startGesture(c + const Offset(-20, 0), pointer: 1);
      final two = await tester.startGesture(c + const Offset(20, 0), pointer: 2);
      await tester.pump();
      for (var i = 0; i < 10; i++) {
        await one.moveBy(const Offset(-15, 0));
        await two.moveBy(const Offset(5, 0));
        await tester.pump();
      }
      await one.up();
      await two.up();
      await tester.pumpAndSettle();
      expect(title(tester), 'a.jpg');
      final zoom = tester.widget<InteractiveViewer>(find.byType(InteractiveViewer).first).transformationController!.value.getMaxScaleOnAxis();
      expect(zoom, greaterThan(1.5));
    });

    testWidgets('only the folder\'s images, in the order shown, and from the one tapped', (tester) async {
      tester.view.physicalSize = const Size(400, 800); // a phone: a grid of two
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      final client = MockClient((r) async => r.url.path.endsWith('/children')
          ? http.Response(jsonEncode({'items': [
              {'id': 'z', 'name': 'z.png', 'kind': 'file', 'size': 1, 'mime': 'image/png', 'rev': 1, 'mtime': 0},
              {'id': 'n', 'name': 'notes.txt', 'kind': 'file', 'size': 1, 'mime': 'text/plain', 'rev': 1, 'mtime': 0},
              {'id': 'a', 'name': 'a.jpg', 'kind': 'file', 'size': 1, 'mime': 'image/jpeg', 'rev': 1, 'mtime': 0},
            ]}), 200)
          : http.Response('', 404));
      await tester.pumpWidget(app(FilesScreen(api: Api('https://k', token: 't', client: client), folderId: 'root', title: 'My files', startSort: 'name')));
      await tester.pumpAndSettle();
      await tester.tap(find.text('z.png'));
      await tester.pumpAndSettle();
      expect(find.text('2 / 2'), findsOneWidget);
    });
  });

  group('files from another app', () {
    Future<(List<String>, BuildContext)> show(WidgetTester tester) async {
      await tester.pumpWidget(app(const Scaffold(body: SizedBox())));
      return (<String>[], tester.element(find.byType(SizedBox)));
    }

    // Only the look at what the folder holds already, before sending: nothing else may reach the server.
    final api = Api('https://k', token: 't', client: MockClient((r) async => r.method == 'GET' && r.url.path.endsWith('/children') ? http.Response('{"items":[]}', 200) : throw StateError('nothing may reach the server')));

    // Removing the copies is real disk work, which a widget test's clock does not wait for.
    Future<void> settled(WidgetTester tester, bool Function() done) async {
      for (var i = 0; i < 50 && !done(); i++) {
        await tester.runAsync(() => Future.delayed(const Duration(milliseconds: 10)));
        await tester.pump();
      }
    }

    testWidgets('it shows at once what was shared, and nothing goes until the person agrees', (tester) async {
      final (_, context) = await show(tester);
      final files = [for (var i = 0; i < 7; i++) SharedFile('content://x/$i', 'file $i.pdf', size: 3000000)];
      String? said = 'not yet';
      receiveShared(context, api, 'root', files, pick: () async => null).then((s) => said = s);
      await tester.pumpAndSettle();
      expect(find.text('Upload to KeptBox'), findsOneWidget);
      expect(find.text('My files'), findsOneWidget);
      expect(find.text('file 4.pdf'), findsOneWidget);
      expect(find.text('file 5.pdf'), findsNothing);
      expect(find.text('and 2 more'), findsOneWidget);
      await tester.tap(find.text('Cancel'));
      await tester.pumpAndSettle();
      await settled(tester, () => said != 'not yet');
      expect(said, isNull);
    });

    testWidgets('tapping outside it is not agreeing', (tester) async {
      final (_, context) = await show(tester);
      String? said = 'not yet';
      receiveShared(context, api, 'root', [SharedFile('content://x', 'a.pdf')], pick: () async => null).then((s) => said = s);
      await tester.pumpAndSettle();
      await tester.tapAt(const Offset(5, 5));
      await tester.pumpAndSettle();
      await settled(tester, () => said != 'not yet');
      expect(said, isNull);
    });

    testWidgets("an iPhone's own copy goes when it is not wanted, and stays while a failed upload waits for another try", (tester) async {
      final (_, context) = await show(tester);
      final gone = <String>[];
      tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(platform, (c) async {
        if (c.method == 'sharedDone') gone.add(c.arguments['uri']);
        return null;
      });
      addTearDown(() => tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(platform, null));
      receiveShared(context, api, 'root', [SharedFile('file:///in/a.pdf', 'a.pdf'), SharedFile('content://x', 'b.pdf')], pick: () async => null);
      await tester.pumpAndSettle();
      await tester.tap(find.text('Cancel'));
      await tester.pumpAndSettle();
      expect(gone, ['file:///in/a.pdf']);

      await tester.runAsync(() => sendShared(api, 'root', [SharedFile('file:///in/c.pdf', 'c.pdf')], open: (_) => _Unreadable()));
      expect(gone, hasLength(1));
      Transfers.instance.cancel(Transfers.instance.items.singleWhere((x) => x.name == 'c.pdf'));
      await settled(tester, () => gone.length > 1);
      expect(gone.last, 'file:///in/c.pdf');
    });

    testWidgets('the person chooses the folder, and it is offered again next time', (tester) async {
      SharedPreferences.setMockInitialValues({});
      final (_, context) = await show(tester);
      var picks = 0;
      final first = receiveShared(context, api, 'root', [SharedFile('content://x', 'a.pdf')], pick: () async {
        picks++;
        return ('docs', 'Work/Docs');
      }, open: (_) => throw const FileSystemException('none'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Upload to'));
      await tester.pumpAndSettle();
      expect(picks, 1);
      expect(find.text('My files › Work › Docs'), findsOneWidget);
      await tester.tap(find.text('Upload'));
      await tester.pumpAndSettle();
      await tester.runAsync(() => first);
      await tester.pumpAndSettle();
      receiveShared(context, api, 'root', [SharedFile('content://y', 'b.pdf')], pick: () async => null);
      await tester.pumpAndSettle();
      expect(find.text('My files › Work › Docs'), findsOneWidget);
      await tester.tap(find.text('Cancel'));
      await tester.pumpAndSettle();
    });

    testWidgets('the sign-in warns about an address that is not encrypted', (tester) async {
      await tester.pumpWidget(app(LoginScreen(onSignedIn: (_, _) {})));
      const warning = 'This address is not encrypted: your password and files could be read on the way. Use https.';
      await tester.enterText(find.byType(TextField).first, 'http://192.168.1.5:8080');
      await tester.pump(const Duration(seconds: 1));
      expect(find.text(warning), findsNothing);
      // Typed a key at a time, it says nothing until the typing stops: it came and went at each dot.
      for (final typed in ['http://9', 'http://93.', 'http://93.1', 'http://93.18.', 'http://93.18.4.', 'http://93.18.4.7']) {
        await tester.enterText(find.byType(TextField).first, typed);
        await tester.pump(const Duration(milliseconds: 150));
        expect(find.text(warning), findsNothing, reason: typed);
      }
      await tester.pump(const Duration(seconds: 1));
      expect(find.text(warning), findsOneWidget, reason: 'an address on the internet, once typed');
      await tester.enterText(find.byType(TextField).first, 'http://kept.example.com');
      await tester.pump(const Duration(seconds: 1));
      expect(find.text(warning), findsOneWidget);
    });
  });

  testWidgets('Shared links: open links in one tab, what is shared with people in the other (K715)', (tester) async {
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      if (r.url.path.endsWith('/shared-by-me')) {
        return http.Response(jsonEncode({'folders': [{'node': {'id': 'f', 'name': 'Family', 'kind': 'dir', 'size': 0, 'rev': 1, 'mtime': 0}, 'members': [{'id': 'u', 'username': 'ayse', 'display_name': 'Ayse', 'can_add': true, 'can_change': false, 'can_delete': false}]}], 'items': [],
          // An album of mine others see, with whom and what each may (the owner, 2026-12-12).
          'albums': [{'album': {'id': 'al', 'name': 'Trip 2026', 'owner': {'id': 'me', 'username': 'robin', 'display_name': ''}, 'mine': true, 'can_add': true, 'count': 3, 'cover_id': 'c1', 'members': 1, 'created_at': 1, 'updated_at': 2}, 'members': [{'id': 'u2', 'username': 'cem', 'display_name': '', 'can_add': false}]}]}), 200);
      }
      return http.Response(jsonEncode({'items': [
        {'id': 'l1', 'url': '/s/abc', 'name': null, 'has_password': false, 'allow_download': true, 'allow_upload': false, 'expires_at': null, 'node': {'id': 'h', 'name': 'Holiday', 'kind': 'dir', 'size': 0, 'rev': 1, 'mtime': 0}},
        {'id': 'l2', 'url': '/s/def', 'name': null, 'recipient': 'cem', 'has_password': false, 'allow_download': true, 'allow_upload': false, 'expires_at': null, 'node': {'id': 'n', 'name': 'notes.txt', 'kind': 'file', 'size': 5, 'rev': 1, 'mtime': 0}},
        {'id': 'l3', 'url': '/s/ghi', 'name': null, 'items': ['a', 'b', 'c'], 'has_password': false, 'allow_download': true, 'allow_upload': false, 'expires_at': null, 'node': {'id': 'a', 'name': 'a.jpg', 'kind': 'file', 'size': 5, 'rev': 1, 'mtime': 0}},
      ]}), 200);
    }));
    await tester.pumpWidget(app(LinksScreen(api: api)));
    await tester.pumpAndSettle();
    expect(find.text('Holiday'), findsOneWidget);
    expect(find.text('notes.txt'), findsNothing, reason: 'a link for one person is under People');
    expect(find.text('3 items'), findsOneWidget, reason: 'a link for several says how many (K813)');
    await tester.tap(find.text('People'));
    await tester.pumpAndSettle();
    // People along the top, everyone to start with; what they may do as icons, read out in words (D5, K1016).
    final faces = find.byKey(const ValueKey('people-filter'));
    expect(find.descendant(of: faces, matching: find.text('Ayse')), findsOneWidget);
    expect(find.descendant(of: faces, matching: find.text('cem')), findsOneWidget);
    expect(tester.getTopLeft(find.descendant(of: faces, matching: find.text('Ayse'))).dx, lessThan(tester.getTopLeft(find.descendant(of: faces, matching: find.text('cem'))).dx), reason: 'by name: Ayse first');
    expect(find.text('Family'), findsOneWidget);
    expect(find.text('notes.txt'), findsOneWidget);
    expect(find.text('Trip 2026'), findsOneWidget, reason: 'the shared album, among the rest');
    expect(find.byKey(const ValueKey('shared-album-al')), findsOneWidget);
    expect(find.bySemanticsLabel(RegExp('Ayse · Can view and add')), findsOneWidget);
    // A search on each tab, by name or by whom (K1203).
    await tester.enterText(find.byKey(const ValueKey('list-search')), 'notes');
    await tester.pumpAndSettle();
    expect(find.text('notes.txt'), findsOneWidget);
    expect(find.text('Family'), findsNothing);
    await tester.enterText(find.byKey(const ValueKey('list-search')), 'AYSE');
    await tester.pumpAndSettle();
    expect(find.text('Family'), findsOneWidget, reason: 'by whom, in any case');
    expect(find.text('notes.txt'), findsNothing);
    await tester.enterText(find.byKey(const ValueKey('list-search')), 'nothing like it');
    await tester.pumpAndSettle();
    expect(find.text('Nothing found'), findsOneWidget);
    await tester.tap(find.text('Links'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byKey(const ValueKey('list-search')).first, 'holi');
    await tester.pumpAndSettle();
    expect(find.text('Holiday'), findsOneWidget);
    expect(find.text('3 items'), findsNothing);
    await tester.enterText(find.byKey(const ValueKey('list-search')).first, '');
    await tester.tap(find.text('People'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byKey(const ValueKey('list-search')).last, '');
    await tester.pumpAndSettle();
    await tester.tap(find.descendant(of: faces, matching: find.text('cem')));
    await tester.pumpAndSettle();
    expect(find.text('Family'), findsNothing, reason: 'only cem\'s things');
    expect(find.text('notes.txt'), findsOneWidget);
    expect(find.text('Trip 2026'), findsOneWidget);
    expect(find.bySemanticsLabel(RegExp(r'Can view$')), findsNWidgets(2), reason: 'the link, and the album cem only looks at');
    expect(find.bySemanticsLabel(RegExp('cem · Can view')), findsNothing, reason: 'no name on a row of one person\'s list');
    // A tap leads to who has it, where what they may do changes: it led to the links.
    await tester.tap(find.text('notes.txt'));
    await tester.pumpAndSettle();
    expect(find.text('Share with people'), findsOneWidget);
    expect(find.text('Share link'), findsNothing);
  });

  group('my shared links (K602)', () {
    testWidgets('a link\'s name and what it allows change, and only what changed is sent', (tester) async {
      await tester.binding.setSurfaceSize(const Size(420, 1200));
      addTearDown(() => tester.binding.setSurfaceSize(null));
      final sent = <String, dynamic>{};
      final api = Api('https://k', token: 't', client: MockClient((r) async {
        if (r.method == 'GET' && r.url.path == '/api/v1/links') {
          return http.Response(jsonEncode({'items': [
            {'id': 'l1', 'url': '/s/abc', 'name': null, 'has_password': false, 'allow_download': true, 'allow_upload': false, 'expires_at': null, 'node': {'id': 'h', 'name': 'Holiday', 'kind': 'dir', 'size': 0, 'rev': 1, 'mtime': 0}},
            {'id': 'l2', 'url': '/s/def', 'name': null, 'has_password': false, 'allow_download': true, 'allow_upload': false, 'expires_at': null, 'node': {'name': 'x.kbv', 'kind': 'file'}},
          ]}), 200);
        }
        if (r.method == 'PATCH' && r.url.path == '/api/v1/links/l1') {
          sent.addAll(jsonDecode(r.body));
          return http.Response('{}', 200);
        }
        return http.Response('{}', 404);
      }));
      await tester.pumpWidget(app(LinksScreen(api: api)));
      await tester.pumpAndSettle();
      expect(find.text('Holiday'), findsOneWidget);
      // A vault file's link has its key after the #, which the server never had: no name shown.
      expect(find.text('A file in the vault'), findsOneWidget);
      expect(find.textContaining('x.kbv'), findsNothing);

      await tester.tap(find.text('Holiday'));
      await tester.pumpAndSettle();
      // The page that Share opens, with this link alone (the owner, 2026-12-26).
      expect(find.text('Share link'), findsOneWidget);
      expect(find.text('Another link'), findsNothing);
      await tester.ensureVisible(find.text('Only you see it.'));
      await tester.tap(find.text('Only you see it.'));
      await tester.pumpAndSettle();
      await tester.enterText(find.widgetWithText(TextField, 'Name'), 'For Ayşe');
      await tester.tap(find.text('Save'));
      await tester.pumpAndSettle();
      expect(sent, {'name': 'For Ayşe'});
      sent.clear();
      await tester.ensureVisible(find.text('View and upload'));
      await tester.tap(find.text('View and upload'));
      await tester.pumpAndSettle();
      expect(sent, {'allow_upload': true, 'max_upload_bytes': 1 << 30});
      await tester.tap(find.byType(CloseButton));
      await tester.pumpAndSettle();

      // The address is there to be seen, with a Copy that says it copied (K804).
      final copied = <String>[];
      tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(SystemChannels.platform, (call) async {
        if (call.method == 'Clipboard.setData') copied.add((call.arguments as Map)['text'] as String);
        return null;
      });
      addTearDown(() => tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(SystemChannels.platform, null));
      await tester.tap(find.text('Holiday'));
      await tester.pumpAndSettle();
      expect(copied, isEmpty, reason: 'nothing copied before the address is seen');
      await tester.tap(find.widgetWithText(CopyButton, 'Copy'));
      await tester.pump();
      expect(copied, ['https://k/s/abc']);
      expect(find.text('Copied'), findsOneWidget, reason: 'the button says so, in sight');
      await tester.pump(const Duration(seconds: 3));
    });

    testWidgets('a vault file\'s link can only be turned off', (tester) async {
      final api = Api('https://k', token: 't', client: MockClient((r) async => http.Response(jsonEncode({'items': [
            {'id': 'l2', 'url': '/s/def', 'name': null, 'has_password': false, 'allow_download': true, 'allow_upload': false, 'expires_at': null, 'node': {'name': 'x.kbv', 'kind': 'file'}},
          ]}), 200)));
      await tester.pumpWidget(app(LinksScreen(api: api)));
      await tester.pumpAndSettle();
      await tester.tap(find.text('A file in the vault'));
      await tester.pumpAndSettle();
      expect(find.text('Turn off link'), findsOneWidget);
      expect(find.byType(CopyButton), findsNothing, reason: 'without its key the address opens nothing');
      expect(find.text('Require password'), findsNothing);
    });
  });

  testWidgets('a shared folder I chose to keep is among my folders, marked, with its own menu (K603, K908)', (tester) async {
    SharedPreferences.setMockInitialValues({'files-grid': false}); // as a list
    final client = MockClient((r) async {
      if (r.url.path.endsWith('/shared-with-me')) {
        return http.Response(jsonEncode({'folders': [{'node': {'id': 's1', 'name': 'Team', 'kind': 'dir', 'size': 0, 'rev': 1, 'mtime': 0}, 'shared_by': 'ali', 'in_my_files': true, 'can_change': false}], 'items': []}), 200);
      }
      return http.Response(jsonEncode({'items': [{'id': 'd', 'parent_id': 'root', 'name': 'Docs', 'kind': 'dir', 'size': 0, 'rev': 1, 'mtime': 0}]}), 200);
    });
    final api = Api('https://k', token: 't', client: client);
    final me = App(api: api, me: Me('robin', 'root', 1 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(app(FilesScreen(api: api, folderId: 'root', title: 'My files', app: me)));
    await tester.pumpAndSettle();
    expect(find.text('Team'), findsOneWidget);
    // Sorted among my own, by name: Docs, then Team.
    expect(tester.getTopLeft(find.text('Docs')).dy, lessThan(tester.getTopLeft(find.text('Team')).dy));
    expect(tester.getTopLeft(find.text('Shared with me')).dy, lessThan(tester.getTopLeft(find.text('Docs')).dy));
    // The people mark says it is not mine, in the folder's middle.
    final mark = tester.getCenter(find.byKey(const ValueKey('shared-mark'))), folder = tester.getRect(find.ancestor(of: find.byKey(const ValueKey('shared-mark')), matching: find.byType(Stack)).first);
    expect((mark.dx - folder.center.dx).abs(), lessThan(2));
    // Held, it is not chosen: its menu, which keeps or leaves and nothing else.
    await tester.longPress(find.text('Team'));
    await tester.pumpAndSettle();
    expect(find.text('Shared by ali'), findsOneWidget);
    expect(find.text('Remove from My files'), findsOneWidget);
    expect(find.text('Leave this folder'), findsOneWidget);
    // The same sheet as my own folders' (K1032, K1132): the most used side by side at the top, then the rest;
    // nothing that changes it, nor shares it on, it is the owner's.
    expect(find.byType(SheetTopAction), findsNWidgets(3));
    for (final what in ['Offline', 'Favorite', 'Save as…', 'Copy to My files', 'Compress']) {
      expect(find.text(what), findsOneWidget, reason: what);
    }
    for (final what in ['Share', 'Rename', 'Move to…', 'Move to vault', 'Move to trash']) {
      expect(find.text(what), findsNothing, reason: what);
    }
    expect(tester.getTopLeft(find.text('Compress')).dy, lessThan(tester.getTopLeft(find.text('Leave this folder')).dy), reason: 'leaving is last, apart');
    expect(find.textContaining('selected'), findsNothing);
  });

  testWidgets('the Style sheet: an accent and a folder look are taken at once and kept (K606)', (tester) async {
    SharedPreferences.setMockInitialValues({});
    accentChoice.value = Accent.blue;
    folderLook.value = FolderLook.outline;
    await tester.pumpWidget(app(Builder(builder: (c) => Scaffold(body: Center(child: Glyph(Kind.folder, size: 44))))));
    Color? boxOf() => (tester.widget<Container>(find.descendant(of: find.byType(Glyph), matching: find.byType(Container)).first).decoration as BoxDecoration).color;
    expect(boxOf(), isNotNull);
    expect(find.byIcon(LucideIcons.folder), findsOneWidget);
    await chooseFolderLook(FolderLook.filled);
    await tester.pump();
    // K719: filled is the folder's own shape in its colour, with no box round it.
    expect(boxOf(), isNull, reason: 'no box round a filled folder');
    expect(tester.widget<Icon>(find.byIcon(Icons.folder_rounded)).color, const Color(0xFFF7BE31), reason: 'yellow unless chosen, whatever the accent (2026-12-21)');
    expect(find.byType(ShaderMask), findsNothing);
    await chooseFolderLook(FolderLook.gradient);
    await tester.pump();
    expect(boxOf(), isNull);
    expect(find.descendant(of: find.byType(ShaderMask), matching: find.byIcon(Icons.folder_rounded)), findsOneWidget, reason: 'two tones of one colour');
    await chooseFolderLook(FolderLook.filled);
    await tester.pump();
    await chooseAccent(Accent.ember);
    await tester.pump();
    expect((await SharedPreferences.getInstance()).getInt('accent'), Accent.ember.index);
    expect((await SharedPreferences.getInstance()).getInt('folder-look'), FolderLook.filled.index);
    // Apple's system colours (the owner, 2026-12-21): every earlier accent drawn as its nearest.
    expect(KB.light.withAccent(Accent.ember).accent, const Color(0xFFFF9500), reason: 'an earlier accent drawn as its nearest');
    expect(KB.light.withAccent(Accent.bTeal).accent, const Color(0xFF30B0C7));
    expect(KB.dark.withAccent(Accent.aBlue).accent, const Color(0xFF0A84FF));
    expect(KB.light.withAccent(Accent.cYellow).accent, const Color(0xFFF7BE31), reason: 'the owner\'s yellow had the orange\'s place there');
    // Not chosen: the system blue, a little lighter in the dark.
    expect((KB.light.withAccent(Accent.blue).accent, KB.dark.withAccent(Accent.blue).accent), (const Color(0xFF007AFF), const Color(0xFF0A84FF)));
    expect(accentChoices, hasLength(9));
    expect({for (final a in accentChoices) KB.light.withAccent(a).accent}.length, 9, reason: 'all different');
    for (final a in Accent.values) {
      expect(accentChoices, contains(shownAccent(a, dark: false)), reason: '$a is drawn as one of those offered');
    }
    expect((KB.light.withAccent(Accent.iYellow).accent, KB.dark.withAccent(Accent.iYellow).accent), (const Color(0xFFF7BE31), const Color(0xFFF7BE31)));
    for (final a in [Accent.iYellow, Accent.iGreen, Accent.iCyan, Accent.iOrange]) {
      expect(KB.light.withAccent(a).ink.computeLuminance(), lessThan(.2), reason: '$a as words on a light page: darker, so it reads');
    }
    expect(KB.dark.withAccent(Accent.iYellow).ink, const Color(0xFFF7BE31));
    expect(Accent.values.take(4), [Accent.blue, Accent.plum, Accent.ember, Accent.graphite], reason: 'stored by position: the old ones keep theirs');
    // The Style page, not a sheet: the nine all in view, no families to open.
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: const StyleScreen()));
    await tester.pumpAndSettle();
    expect(find.byType(StyleScreen), findsOneWidget);
    expect(find.text('Choose what Home shows'), findsNothing, reason: 'that is next to Style, in Appearance');
    expect(find.text('Vivid'), findsNothing);
    for (final name in ['Blue', 'Indigo', 'Violet', 'Teal', 'Green', 'Yellow', 'Orange', 'Rose', 'Graphite']) {
      expect(find.text(name), findsNWidgets(2), reason: '$name: as the accent, and as the folders\' colour');
    }
    final folders = find.byKey(const ValueKey('folder-colour'));
    await tester.ensureVisible(find.descendant(of: folders, matching: find.text('Green'))); // under the accents
    await tester.pumpAndSettle();
    await tester.tap(find.descendant(of: folders, matching: find.text('Green')));
    await tester.pump();
    expect((folderColour.value, accentChoice.value), (Accent.iGreen, Accent.ember), reason: 'the folders\' alone');
    expect((await SharedPreferences.getInstance()).getInt('folder-colour'), Accent.iGreen.index);
    await tester.ensureVisible(find.text('Teal').first);
    await tester.pumpAndSettle();
    await tester.tap(find.text('Teal').first);
    await tester.pump();
    expect((accentChoice.value, folderColour.value), (Accent.iCyan, Accent.iGreen), reason: 'the accent alone');
    expect((await SharedPreferences.getInstance()).getInt('accent'), Accent.iCyan.index);
    // Two-tone comes first, and the gradient can still be chosen.
    await tester.scrollUntilVisible(find.text('Gradient'), 200, scrollable: find.byType(Scrollable).first);
    expect(find.text('Gradient'), findsOneWidget);
    expect(find.text('Subtle gradient'), findsNothing);
    expect(tester.getTopLeft(find.text('Two-tone')).dx, lessThan(tester.getTopLeft(find.text('Outline')).dx));
    expect(find.bySemanticsLabel(RegExp('Two-tone')), findsWidgets, reason: 'read out by its name');
    await tester.ensureVisible(find.text('Two-tone')); // the nine accents in view push the looks down
    await tester.pumpAndSettle();
    await tester.tap(find.text('Two-tone'));
    await tester.pump();
    expect(folderLook.value, FolderLook.twoTone);
    expect((await SharedPreferences.getInstance()).getInt('folder-look'), 5); // Stored positions are stable.
    accentChoice.value = Accent.blue;
    folderLook.value = FolderLook.twoTone;
    folderColour.value = Accent.iYellow;
  });

  // 2026-12-14, the owner: not chosen, the balanced blue in the light and the vivid one in the dark, and two-tone
  // folders; "KeptBox's original blue" said nowhere. The swatch ticked is the blue on screen.
  testWidgets('not chosen yet: the system blue, two-tone folders', (tester) async {
    Color? ticked() {
      // The swatch is an Ink, so the ripple shows on it (2026-12-20, the owner).
      for (final e in find.ancestor(of: find.byIcon(LucideIcons.check), matching: find.byType(Ink)).evaluate()) { // the accent's is the first
        final d = (e.widget as Ink).decoration;
        if (d is BoxDecoration && d.shape == BoxShape.circle && d.color != null) return d.color;
      }
      return null;
    }

    SharedPreferences.setMockInitialValues({});
    loadLook(await SharedPreferences.getInstance());
    expect((accentChoice.value, folderLook.value, folderColour.value), (Accent.blue, FolderLook.twoTone, Accent.iYellow)); // (2026-12-20 and 21, the owner)
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.light.withAccent(accentChoice.value), Brightness.light), home: const StyleScreen()));
    await tester.pumpAndSettle();
    expect(ticked(), const Color(0xFF007AFF), reason: 'in the light the system blue, ticked');
    // A fresh tree: a theme changing under it would still be half light on its first frame.
    await tester.pumpWidget(const SizedBox());
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark.withAccent(accentChoice.value), Brightness.dark), home: const StyleScreen()));
    await tester.pumpAndSettle();
    expect(ticked(), const Color(0xFF0A84FF), reason: 'in the dark its dark self');
    SharedPreferences.setMockInitialValues({'accent': Accent.blue.index, 'folder-look': FolderLook.outline.index});
    loadLook(await SharedPreferences.getInstance());
    expect((accentChoice.value, folderLook.value), (Accent.blue, FolderLook.outline), reason: 'a look chosen stays');
    SharedPreferences.setMockInitialValues({'accent': Accent.bTeal.index, 'folder-colour': Accent.iPink.index});
    loadLook(await SharedPreferences.getInstance());
    expect((accentChoice.value, folderColour.value), (Accent.bTeal, Accent.iPink), reason: 'one chosen before stays as stored');
    folderColour.value = Accent.iYellow;
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark.withAccent(accentChoice.value), Brightness.dark), home: const StyleScreen()));
    await tester.pumpAndSettle();
    expect(find.textContaining('own blue'), findsNothing);
    expect(ticked(), const Color(0xFF40C8E0), reason: 'and its nearest, the system teal, is ticked');
    accentChoice.value = Accent.blue;
    folderLook.value = FolderLook.twoTone;
  });

  testWidgets('a very big folder: its first part at once, the rest as it comes, how far said (K819)', (tester) async {
    final asked = <String>[];
    final more = Completer<void>();
    final all = [for (var i = 0; i < 1200; i++) {'id': 'f$i', 'parent_id': 'big', 'name': 'row ${i.toString().padLeft(4, '0')}.txt', 'kind': 'file', 'size': 1, 'rev': 1, 'mtime': 0}];
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      asked.add(r.url.query);
      final offset = int.parse(r.url.queryParameters['offset'] ?? '0'), limit = int.parse(r.url.queryParameters['limit'] ?? '5000');
      if (offset > 0) await more.future;
      return http.Response(jsonEncode({'items': all.skip(offset).take(limit).toList(), 'total': all.length}), 200);
    }));
    await tester.pumpWidget(app(FilesScreen(api: api, folderId: 'big', title: 'Big')));
    for (var i = 0; i < 10; i++) {
      await tester.pump(const Duration(milliseconds: 20));
    }
    expect(find.textContaining('row 0'), findsWidgets, reason: 'the first part shows at once');
    expect(find.text('500 of 1200 loaded…'), findsOneWidget);
    expect(asked.first, 'offset=0&limit=500');
    more.complete();
    await tester.pumpAndSettle();
    expect(find.textContaining('loaded…'), findsNothing);
    expect(asked, hasLength(2), reason: 'the rest in one more part');
  });

  testWidgets('a folder whose size the server had no time for says it a moment later (K902)', (tester) async {
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      if (r.url.path.endsWith('/folder-sizes')) return http.Response(jsonEncode({'sizes': {'d': 2048}}), 200);
      return http.Response(jsonEncode({'items': [{'id': 'd', 'parent_id': 'x', 'name': 'Holiday', 'kind': 'dir', 'size': -1, 'rev': 1, 'mtime': 0}]}), 200);
    }));
    await tester.pumpWidget(app(FilesScreen(api: api, folderId: 'x', title: 'X')));
    await tester.pumpAndSettle();
    expect(find.textContaining('2.0 KB'), findsOneWidget);
    expect(find.textContaining('-1'), findsNothing);
  });

  testWidgets('a folder in a list says how much is in it (K728)', (tester) async {
    final api = Api('https://k', token: 't', client: MockClient((r) async => http.Response(jsonEncode({'items': [
          {'id': 'd', 'parent_id': 'root', 'name': 'Holiday', 'kind': 'dir', 'size': 1536, 'rev': 1, 'mtime': 0},
        ]}), 200)));
    await tester.pumpWidget(app(FilesScreen(api: api, folderId: 'x', title: 'X')));
    await tester.pumpAndSettle();
    expect(find.textContaining('1.5 KB'), findsOneWidget);
  });

  testWidgets('a file shown where it lies comes to the middle, with the row above the list counted in', (tester) async {
    SharedPreferences.setMockInitialValues({'files-grid': false}); // as a list
    final before = SortOrder.instance;
    SortOrder.instance = SortOrder(); // not as a test before left it
    addTearDown(() => SortOrder.instance = before);
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      if (r.url.path.endsWith('/shared-with-me')) {
        return http.Response(jsonEncode({'folders': [{'node': {'id': 's', 'name': 'Team', 'kind': 'dir', 'size': 0, 'rev': 1, 'mtime': 0}, 'shared_by': 'ali'}], 'items': []}), 200);
      }
      return http.Response(jsonEncode({'items': [for (var i = 0; i < 60; i++) {'id': 'f$i', 'parent_id': 'root', 'name': 'file $i.txt', 'kind': 'file', 'size': 1, 'rev': 1, 'mtime': 0}]}), 200);
    }));
    final me = App(api: api, me: Me('robin', 'root', 1 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(app(FilesScreen(api: api, folderId: 'root', title: 'My files', app: me, show: 'f12')));
    await tester.pumpAndSettle();
    final at = tester.getCenter(find.text('file 12.txt')).dy, list = tester.getRect(find.byType(CustomScrollView));
    expect((at - list.center.dy).abs(), lessThan(25), reason: 'at $at of $list');
    await tester.pump(const Duration(seconds: 9)); // the mark goes
  });

  testWidgets('Shared with me scrolls away with My files, it does not stay on top (K703)', (tester) async {
    final client = MockClient((r) async {
      if (r.url.path.endsWith('/shared-with-me')) {
        return http.Response(jsonEncode({'folders': [{'node': {'id': 's', 'name': 'Team', 'kind': 'dir', 'size': 0, 'rev': 1, 'mtime': 0}, 'shared_by': 'ali'}], 'items': []}), 200);
      }
      return http.Response(jsonEncode({'items': [for (var i = 0; i < 40; i++) {'id': 'f$i', 'parent_id': 'root', 'name': 'file $i.txt', 'kind': 'file', 'size': 1, 'rev': 1, 'mtime': 0}]}), 200);
    });
    final api = Api('https://k', token: 't', client: client);
    final me = App(api: api, me: Me('robin', 'root', 1 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(app(FilesScreen(api: api, folderId: 'root', title: 'My files', app: me)));
    await tester.pumpAndSettle();
    expect(find.text('Shared with me'), findsOneWidget);
    await tester.drag(find.byType(CustomScrollView), const Offset(0, -600));
    await tester.pumpAndSettle();
    expect(find.text('Shared with me'), findsNothing, reason: 'gone up with the list');
  });

  testWidgets('in a folder shared for looking only, the sheet offers what one may do, and copying to My files (K713)', (tester) async {
    final api = Api('https://k', token: 't', client: MockClient((r) async => http.Response(jsonEncode({'items': [
          {'id': 'p', 'parent_id': 's', 'name': 'plan.txt', 'kind': 'file', 'size': 4, 'rev': 1, 'mtime': 0},
        ]}), 200)));
    final me = App(api: api, me: Me('robin', 'root', 1 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
    Future<void> sheet(Rights rights) async {
      await tester.pumpWidget(const SizedBox()); // nothing of the sheet before stays open
      await tester.pumpWidget(app(FilesScreen(key: UniqueKey(), api: api, folderId: 's', title: 'Team', app: me, inShared: true, rights: rights)));
      await tester.pumpAndSettle();
      await tester.tap(find.byTooltip('More actions').last);
      await tester.pumpAndSettle();
    }
    await sheet(const Rights(add: false, change: false, delete: false));
    for (final gone in ['Rename', 'Move to…', 'Move to trash', 'Compress', 'Move to vault']) {
      expect(find.text(gone), findsNothing, reason: gone);
    }
    expect(find.text('Copy to My files'), findsOneWidget);
    await sheet(Rights.all);
    for (final there in ['Rename', 'Move to…', 'Move to trash']) {
      expect(find.text(there), findsOneWidget, reason: there);
    }
    expect(find.text('Move to vault'), findsNothing, reason: 'not mine to seal');
  });

  testWidgets('finding people: one tap takes a name, @username under it, and More brings the next ones (K714)', (tester) async {
    final asked = <String>[];
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      asked.add(r.url.query);
      final offset = int.tryParse(r.url.queryParameters['offset'] ?? '') ?? 0;
      final page = [for (var i = offset; i < offset + 5 && i < 7; i++) {'id': 'u$i', 'username': 'deniz$i', 'display_name': 'Deniz $i'}];
      return http.Response(jsonEncode({'items': page, 'more': offset + 5 < 7}), 200);
    }));
    final picked = <String>[];
    final box = TextEditingController();
    addTearDown(box.dispose);
    await tester.pumpWidget(app(Scaffold(body: PeoplePicker(api: api, controller: box, onPick: picked.add))));
    await tester.enterText(find.byType(TextField), 'de');
    await tester.pump(const Duration(milliseconds: 300));
    await tester.pumpAndSettle();
    expect(find.text('@deniz0'), findsOneWidget);
    expect(find.text('Deniz 4'), findsOneWidget);
    await tester.tap(find.text('More'));
    await tester.pumpAndSettle();
    expect(asked.last, contains('offset=5'));
    expect(find.text('Deniz 6'), findsOneWidget);
    expect(find.text('More'), findsNothing);
    await tester.tap(find.text('Deniz 6'));
    await tester.pump();
    expect(picked, ['deniz6']);
  });

  testWidgets('a new text document is saved as Markdown where it was asked for (K1037)', (tester) async {
    SharedPreferences.setMockInitialValues({});
    final sent = <String>[];
    final client = MockClient((r) async {
      if (r.url.path.endsWith('/uploads') && r.method == 'POST') {
        sent.add(r.headers['Upload-Metadata'] ?? '');
        return http.Response('', 201, headers: {'location': '/api/v1/uploads/u', 'upload-offset': '0'});
      }
      if (r.method == 'PATCH') return http.Response('', 204, headers: {'kept-node-id': 'n1', 'upload-offset': '${r.bodyBytes.length}'});
      return http.Response('{}', 200);
    });
    final api = Api('https://k', token: 't', client: client)..wait = (_) async {};
    var saved = 0;
    await tester.pumpWidget(app(Builder(builder: (c) => TextButton(onPressed: () => Navigator.push(c, MaterialPageRoute(builder: (_) => NewTextScreen(api: api, parent: 'root', saved: () => saved++))), child: const Text('start')))));
    await tester.tap(find.text('start'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('New document.md'));
    await tester.pumpAndSettle();
    await tester.enterText(find.widgetWithText(TextFormField, 'Name'), 'shopping');
    await tester.tap(find.widgetWithText(FilledButton, 'Save').last);
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField), 'milk, bread');
    await tester.runAsync(() async {
      await tester.tap(find.widgetWithText(FilledButton, 'Save'));
      for (var i = 0; i < 20 && saved == 0; i++) {
        await Future<void>.delayed(const Duration(milliseconds: 50));
        await tester.pump();
      }
    });
    await tester.pumpAndSettle();
    expect(saved, 1);
    final meta = {for (final p in sent.single.split(',')) p.split(' ').first: utf8.decode(base64.decode(p.split(' ').last))};
    expect(meta['filename'], 'shopping.md', reason: 'a name without an ending gets .md');
    expect(find.byType(NewTextScreen), findsNothing);
  });


  testWidgets('the Add sheet: the main three side by side on top, the rest under a title each (K1136)', (tester) async {
    final done = <String>[];
    await tester.pumpWidget(app(Scaffold(
      body: AddSheet(photos: () => done.add('photos'), camera: () => done.add('camera'), files: () => done.add('files'), folder: () => done.add('folder'), text: () => done.add('text'), video: () => done.add('video')),
    )));
    final tops = find.byType(SheetTopAction);
    expect(tops, findsNWidgets(4));
    final y = tester.getTopLeft(tops.first).dy;
    for (var i = 1; i < 4; i++) {
      expect(tester.getTopLeft(tops.at(i)).dy, y, reason: 'in one row');
    }
    // The titles come before what they hold, under the three.
    expect(tester.getTopLeft(find.text('Create')).dy, greaterThan(y));
    expect(tester.getTopLeft(find.text('New folder')).dy, greaterThan(tester.getTopLeft(find.text('Create')).dy));
    // The video on top, left of the camera (K1308).
    expect(tester.getTopLeft(find.text('Video')).dx, lessThan(tester.getTopLeft(find.text('Camera')).dx));
    for (final (label, what) in [('Photos', 'photos'), ('Camera', 'camera'), ('Files', 'files'), ('New folder', 'folder'), ('New text document', 'text'), ('Video', 'video')]) {
      await tester.tap(find.text(label));
      expect(done.last, what, reason: label);
    }
  });

  test('a new folder is offered a name none beside it has', () {
    expect(freeFolderName([]), 'New folder');
    expect(freeFolderName(['Trips', 'new FOLDER', 'New folder (2)', 'New folder (4)']), 'New folder (3)');
  });

  testWidgets('a new folder is made at once, numbered when the name is taken, then named (K1030)', (tester) async {
    final asked = <String>[];
    final client = MockClient((r) async {
      if (r.method == 'POST' && r.url.path.endsWith('/children')) {
        final name = jsonDecode(r.body)['name'];
        asked.add('mkdir $name');
        if (name == 'New folder') return http.Response(jsonEncode({'error': {'code': 'conflict', 'message': 'an item with this name already exists'}}), 409);
        return http.Response(jsonEncode({'id': 'nf', 'parent_id': 'root', 'name': name, 'kind': 'dir', 'size': 0, 'rev': 1, 'mtime': 0}), 201);
      }
      if (r.method == 'PATCH') {
        asked.add('rename ${jsonDecode(r.body)['name']}');
        return http.Response('{}', 200);
      }
      return http.Response('{"items":[]}', 200);
    });
    final api = Api('https://k', token: 't', client: client);
    await tester.pumpWidget(app(Builder(builder: (c) => TextButton(onPressed: () => newFolderIn(c, api, 'root'), child: const Text('start')))));
    await tester.tap(find.text('start'));
    await tester.pumpAndSettle();
    expect(asked, ['mkdir New folder', 'mkdir New folder (2)'], reason: 'made at once, numbered when taken');
    expect(justMade.value, 'nf', reason: 'the list is told, to bring it into view');
    final offered = tester.widget<TextField>(find.byType(TextField)).controller!;
    expect(offered.text, 'New folder (2)');
    expect(offered.selection, const TextSelection(baseOffset: 0, extentOffset: 14), reason: 'typing puts another in its place');
    await tester.enterText(find.byType(TextField), 'Trips');
    await tester.tap(find.text('Save'));
    await tester.pumpAndSettle();
    expect(asked.last, 'rename Trips');
    justMade.value = null;
    await tester.pump(const Duration(seconds: 1)); // the dialog's own timer
  });


  testWidgets('the connection is one thin switch: Automatic, Home, Remote (B2, K1014)', (tester) async {
    SharedPreferences.setMockInitialValues({});
    final api = Api('https://k', token: 't', client: MockClient((r) async => http.Response('{"items":[]}', 200)));
    final me = App(api: api, me: Me('robin', 'root', 1 << 30), connection: Connection(api, remote: api.base, home: 'http://10.0.0.5:8044'), signOut: () async {});
    tester.view.physicalSize = const Size(1080, 2340);
    tester.view.devicePixelRatio = 3;
    addTearDown(tester.view.reset);
    // In the light theme, where the grey showed (K1303).
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.light, Brightness.light), home: AccountScreen(app: me)));
    await tester.pumpAndSettle();
    // Under the name, not on a page of its own (the owner, 2026-12-13).
    expect(tester.getTopLeft(find.byKey(const ValueKey('connection-switch'))).dy, inInclusiveRange(tester.getBottomLeft(find.text('robin')).dy, tester.getTopLeft(find.text('Backup')).dy));
    final bar = tester.getSize(find.byKey(const ValueKey('connection-switch')));
    expect(bar.height, lessThan(48), reason: 'thin, not two big buttons');
    for (final label in ['Automatic', 'At home', 'Remote']) {
      expect(find.descendant(of: find.byKey(const ValueKey('connection-switch')), matching: find.text(label)), findsOneWidget, reason: label);
    }
    await tester.tap(find.text('Remote'));
    // The segments not chosen are the ground's own white, unseen; a black unseen went grey on the way from
    // one to the other, in the light theme (K1303).
    final ground = Theme.of(tester.element(find.byKey(const ValueKey('connection-switch')))).extension<KB>()!.surface;
    final segments = tester.widgetList<AnimatedContainer>(find.descendant(of: find.byKey(const ValueKey('connection-switch')), matching: find.byType(AnimatedContainer)));
    expect(segments, hasLength(3));
    for (final box in segments) {
      final c = (box.decoration as BoxDecoration).color!;
      expect((c.r - ground.r).abs() + (c.g - ground.g).abs() + (c.b - ground.b).abs(), lessThan(.02), reason: 'no grey on the way: $c');
    }
    await tester.pumpAndSettle();
    expect(me.connection.order, Order.remote);
  });

  // 2026-12-13, the owner: a short list, each subject on a page of its own (before: every setting on one long page).
  testWidgets('Account is a short list: each subject opens its own page, Sign out apart at the end', (tester) async {
    SharedPreferences.setMockInitialValues({});
    final asked = <String>[];
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      asked.add(r.url.path);
      if (r.url.path.endsWith('/updates/app')) return http.Response(jsonEncode({}), 200);
      return http.Response('{"items":[]}', 200);
    }));
    final me = App(api: api, me: Me('robin', 'root', 1 << 30, null, true), connection: Connection(api, remote: api.base), signOut: () async {});
    tester.view.physicalSize = const Size(1080, 4400);
    tester.view.devicePixelRatio = 3;
    addTearDown(tester.view.reset);
    AppUpdate.instance
      ..version = null
      ..newest = null
      ..url = null;
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.light, Brightness.light), home: AccountScreen(app: me)));
    await tester.pumpAndSettle();
    double y(String text) => tester.getTopLeft(find.text(text).first).dy;
    // Who is signed in, and Administration for whoever runs the server; no card with how much room is used.
    expect(find.text('robin'), findsOneWidget);
    expect(find.text('R'), findsOneWidget);
    expect(find.text('Administration'), findsOneWidget);
    expect(tester.getCenter(find.text('Administration')).dx, greaterThan(tester.getCenter(find.text('robin')).dx));
    expect((tester.getCenter(find.text('Administration')).dy - tester.getCenter(find.text('robin')).dy).abs(), lessThan(4), reason: 'on one line');
    // In this order (the last rows are a short scroll away on a phone, so the view is a tall one).
    const rows = ['Automatic', 'Backup', 'Photos', 'Security', 'Appearance', 'WebDAV', 'Jobs', 'Shared with me', 'Shared links', 'On this phone', 'Recent', 'Clean up', 'Rewind', 'Trash', 'Logs', 'Help and feedback', 'App version', 'Sign out'];
    for (var i = 1; i < rows.length; i++) {
      expect(y(rows[i]), greaterThan(y(rows[i - 1])), reason: '${rows[i]} after ${rows[i - 1]}');
    }
    // Each subject has its settings on its own page, and not on the list.
    const pages = {
      'account-photos': ['Choose folders', 'On this day'],
      'account-security': ['Lock the app', 'Vault', 'Devices'],
      'account-appearance': ['Style', 'Home', 'Albums'],
    };
    for (final MapEntry(key: row, value: inside) in pages.entries) {
      for (final text in inside) {
        expect(find.text(text), findsNothing, reason: '$text is not on the list');
      }
      await tester.ensureVisible(find.byKey(ValueKey(row)));
      await tester.tap(find.byKey(ValueKey(row)));
      await tester.pumpAndSettle();
      for (final text in inside) {
        expect(find.text(text), findsOneWidget, reason: '$text on $row');
      }
      await tester.tap(find.byIcon(LucideIcons.chevronLeft));
      await tester.pumpAndSettle();
    }
    // Help: the project's page in the browser, and nothing of this server or account in its address.
    final opened = <Object?>[];
    tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(platform, (c) async {
      if (c.method == 'openBrowser') opened.add(c.arguments);
      return true;
    });
    addTearDown(() => tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(platform, null));
    await tester.tap(find.text('Help and feedback'));
    await tester.pumpAndSettle();
    expect(opened, ['https://keptbox.github.io/keptbox/about/help']);
    // The version: a build without a number says so; a tap asks the server, which knows of none.
    expect(find.text('A development build'), findsOneWidget);
    await tester.tap(find.text('App version'));
    await tester.pumpAndSettle();
    expect(asked, contains('/api/v1/updates/app'));
    expect(find.textContaining('No newer version known.'), findsOneWidget);
    expect(find.text('What’s new'), findsOneWidget, reason: 'what this version brought, to read again');
    await tester.tap(find.byKey(const ValueKey('whats-new-ok')));
    await tester.pumpAndSettle();
    // A newer one known: said in the row, put away on Home or not.
    AppUpdate.instance
      ..newest = '9.9.9'
      ..url = 'https://example.com/KeptBox.apk';
    AppUpdate.instance.notifyListeners();
    await tester.pump();
    expect(find.text('9.9.9 is out: tap to download'), findsOneWidget);
    AppUpdate.instance
      ..newest = null
      ..url = null;
    await tester.pump(const Duration(seconds: 5)); // the notice goes
  });

  testWidgets('Account: no Administration for a member, and a switch on a subject\'s page moves when tapped', (tester) async {
    SharedPreferences.setMockInitialValues({});
    final api = Api('https://k', token: 't', client: MockClient((r) async => http.Response('{"items":[]}', 200)));
    final me = App(api: api, me: Me('robin', 'member', 1 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.light, Brightness.light), home: AccountScreen(app: me)));
    await tester.pumpAndSettle();
    expect(find.text('robin'), findsOneWidget);
    expect(find.text('Administration'), findsNothing);
    await tester.tap(find.byKey(const ValueKey('account-photos')));
    await tester.pumpAndSettle();
    bool on() => tester.widget<Switch>(find.byType(Switch)).value;
    final before = on();
    await tester.tap(find.byType(Switch));
    await tester.pumpAndSettle();
    expect(on(), !before, reason: 'the page shows what was just chosen');
  });

  testWidgets('Photos settings: one chooses what is looked for in one\'s own photos, asked before what was found goes', (tester) async {
    SharedPreferences.setMockInitialValues({});
    final sent = <String>[];
    var refuse = false;
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      if (r.url.path != '/api/v1/me/photo-reading') return http.Response('{"items":[]}', 200);
      if (r.method == 'GET') return http.Response('{"people":{"on":true,"server":true},"texts":{"on":true,"server":false}}', 200);
      if (refuse) return http.Response('{"error":{"code":"internal","message":"no"}}', 500);
      sent.add(r.body);
      return http.Response('', 204);
    }));
    final me = App(api: api, me: Me('robin', 'member', 1 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.light, Brightness.light), home: AccountScreen(app: me)));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('account-photos')));
    await tester.pumpAndSettle();
    final people = find.byKey(const ValueKey('reading-people')), texts = find.byKey(const ValueKey('reading-texts'));
    bool on(Finder f) => tester.widget<Switch>(f).value;
    expect([on(people), on(texts)], [true, true]);
    expect(find.textContaining('The administrator has not turned this on.'), findsOneWidget);

    await tester.tap(people);
    await tester.pumpAndSettle();
    expect(find.textContaining('the names you gave them are deleted'), findsOneWidget);
    await tester.tap(find.text('Cancel'));
    await tester.pumpAndSettle();
    expect((on(people), sent.length), (true, 0));

    await tester.tap(people);
    await tester.pumpAndSettle();
    await tester.tap(find.text('Turn off'));
    await tester.pumpAndSettle();
    expect((on(people), on(texts), sent.single), (false, true, '{"people":false}'));
    await tester.tap(people); // on again without a question
    await tester.pumpAndSettle();
    expect((on(people), sent.last), (true, '{"people":true}'));

    refuse = true;
    await tester.tap(texts);
    await tester.pumpAndSettle();
    await tester.tap(find.text('Turn off'));
    await tester.pumpAndSettle();
    expect((on(texts), sent.length), (true, 2), reason: 'what the server refused is not shown as done');
    await tester.pump(const Duration(seconds: 6));
  });

  testWidgets('a notice that says why is read to its end, not cut after two lines', (tester) async {
    tester.view
      ..physicalSize = const Size(1080, 2400)
      ..devicePixelRatio = 2.75;
    addTearDown(tester.view.reset);
    const why = 'Moved to the locked folder\nIts copy stays in this phone\'s gallery: KeptBox could not make sure that it holds the same file.';
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.light, Brightness.light), home: Scaffold(body: Builder(builder: (c) => TextButton(onPressed: () => ScaffoldMessenger.of(c).showSnackBar(noticeBar(why, Notice.warning)), child: const Text('go'))))));
    await tester.tap(find.text('go'));
    await tester.pumpAndSettle();
    expect(tester.renderObject<RenderParagraph>(find.descendant(of: find.text(why), matching: find.byType(RichText))).didExceedMaxLines, false);
  });
}

class _Unreadable implements UploadData {
  @override
  Future<int> length() async => throw const FileSystemException('none');
  @override
  Future<List<int>> read(int offset, int count) async => throw const FileSystemException('none');
  @override
  Future<void> close() async {}
}
