import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/audio.dart';
import 'package:keptbox/connection.dart';
import 'package:keptbox/screens/music.dart';
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/screens/viewer.dart' show LockedVideoMenu;
import 'package:keptbox/screens/player.dart';
import 'package:keptbox/songs.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:shared_preferences/shared_preferences.dart';

// Music in the app (ADR 0077): songs, albums, artists and folders as the files say, a page for the one that plays, and
// a time after which it stops.

Map<String, dynamic> _song(String id, {String? title, String? artist, String? album, String? by, int track = 0, int disc = 0, int year = 0, bool cover = false, String parent = 'f1', String folder = 'Music', int at = 1, String? name}) => {
      'id': id,
      'name': name ?? '$id.mp3',
      'kind': 'file',
      'size': 10,
      'mime': 'audio/mpeg',
      'rev': 1,
      'mtime': at,
      'parent_id': parent,
      'song': {'title': ?title, 'artist': ?artist, 'album': ?album, 'album_artist': ?by, if (track > 0) 'track': track, if (disc > 0) 'disc': disc, if (year > 0) 'year': year, if (cover) 'cover': true, 'folder': folder},
    };

class _Player extends Music {
  final asked = <String>[];
  @override
  Stream<Duration> get positions => Stream.value(const Duration(seconds: 64));
  @override
  Duration? get length => const Duration(seconds: 252);
  @override
  List<int> get order => [for (var i = 0; i < queue.length; i++) i];
  @override
  bool get shuffled => mixed;
  @override
  bool get hasNext => queue.length > 1;
  bool mixed = false, going = false;
  int at = 0;
  @override
  int get index => at;
  @override
  bool get playing => going;
  @override
  Future<void> pause() async {
    asked.add('pause');
    going = false;
    notifyListeners();
  }

  @override
  Future<void> jump(int to) async {
    asked.add('jump $to');
    at = to;
    notifyListeners();
  }

  @override
  Future<void> remove(int which) async {
    asked.add('remove $which');
    queue = [...queue]..removeAt(which);
    notifyListeners();
  }

  @override
  Future<void> stop() async {
    asked.add('stop');
    queue = [];
    notifyListeners();
  }

  @override
  Future<void> play(Api? api, List<Node> songs, Node? first, {Map<String, Uri> local = const {}, Set<String> onlyHere = const {}, Duration start = Duration.zero, bool film = false, bool repeat = false, bool? shuffle}) async {
    this.api = api;
    queue = songs;
    at = first == null ? 0 : songs.indexWhere((s) => s.id == first.id);
    if (shuffle != null) mixed = shuffle;
    going = true;
    asked.add('${first?.id ?? 'any'} of ${[for (final s in songs) s.id].join(' ')}${shuffle == null ? '' : shuffle ? ', shuffled' : ', in order'}');
    notifyListeners();
  }
}

void main() {
  late _Player music;
  late List<Map<String, dynamic>> songs;
  late List<http.Request> seen;

  App account() {
    final client = MockClient((r) async {
      seen.add(r);
      if (r.url.path == '/api/v1/files') {
        final from = int.parse(r.url.queryParameters['offset'] ?? '0'), count = int.parse(r.url.queryParameters['limit'] ?? '1000');
        final page = songs.skip(from).take(count).toList();
        return http.Response.bytes(utf8.encode(jsonEncode({'items': page, 'more': from + page.length < songs.length})), 200, headers: {'content-type': 'application/json'});
      }
      if (r.url.path.contains('/favorite')) return http.Response('{}', 200);
      return http.Response('{"error":{"code":"not_found","message":"none"}}', 404);
    });
    final api = Api('https://k', token: 't', client: client);
    return App(api: api, me: Me('robin', 'root', 1 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
  }

  Widget page(Widget home) => MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: home);

  setUp(() {
    SharedPreferences.setMockInitialValues({'player-hint': 3});
    SongLibrary.instance = SongLibrary();
    Music.instance = music = _Player();
    seen = [];
    songs = [
      _song('c', title: 'Harbour', artist: 'Deniz Kaya', album: 'Shore', track: 2, year: 2019, at: 5),
      _song('a', title: 'Summer Evening', artist: 'Deniz Kaya', album: 'Shore', track: 1, year: 2019, cover: true, at: 4),
      _song('b', title: 'Long Road', artist: 'Blue Room', album: 'Night', track: 1, year: 2021, at: 9),
      _song('d', name: 'voice 12.m4a', parent: 'f2', folder: 'Recordings', at: 1),
    ];
  });
  tearDown(() {
    SleepTimer.instance.off();
    Music.instance = Music();
    App.current = null;
  });

  group('what a song says', () {
    Node node(Map<String, dynamic> j) => Node.fromJson(j);

    test('its title, artist and album; without them the name of the file and of its folder', () {
      final a = node(songs[1]), d = node(songs[3]);
      expect((a.songTitle, a.songLine), ('Summer Evening', 'Deniz Kaya · Shore'));
      expect((d.songTitle, d.songLine), ('voice 12', 'Recordings'));
      final old = Node.fromJson({...songs[1]}..remove('song'));
      expect((old.songTitle, old.songLine), ('a', ''), reason: 'a server that does not tell');
      expect(Node.fromJson(jsonDecode(jsonEncode(a.toJson()))).songLine, 'Deniz Kaya · Shore', reason: 'kept with the list');
    });

    test('the notification says it too, with the cover; what is locked is not named', () {
      final api = Api('https://k', token: 't');
      final a = Music.said(node(songs[1]), api);
      expect((a.title, a.artist, a.album), ('Summer Evening', 'Deniz Kaya', 'Shore'));
      expect(a.artUri.toString(), contains('/nodes/a/thumbnail'));
      expect(a.artHeaders, api.auth);
      final known = Music.lasting(a, const Duration(minutes: 3));
      expect((known.duration, known.title), (const Duration(minutes: 3), 'Summer Evening'));
      expect(known.artHeaders, api.auth, reason: 'without the sign-in the server refuses the cover');
      expect(Music.said(node(songs[0]), api).artUri, null, reason: 'the file has no picture');
      final locked = Music.said(node(songs[1])..locked = true, api);
      expect((locked.title, locked.artist, locked.album, locked.artUri), ('KeptBox', null, null, null));
    });

    test('albums: by what they are called and whose they are, in the order of the record', () {
      final list = [
        for (final s in [
          ...songs,
          _song('e', title: 'One', artist: 'Ada', album: 'Hits', by: 'Many', track: 1, parent: 'f3'),
          _song('f', title: 'Two', artist: 'Ece', album: 'Hits', by: 'Many', track: 2, parent: 'f4'),
          _song('g', title: 'Three', artist: 'Ada', album: 'hits', disc: 2, track: 1, parent: 'f5'),
          _song('h', title: 'Four', artist: 'Ece', album: 'hits', disc: 1, track: 7, parent: 'f5'),
        ])
          node(s)
      ];
      final albums = SongLibrary.albumsOf(list);
      String said(SongGroup g) => '${g.name} / ${g.line}: ${[for (final s in g.songs) s.id].join(' ')}';
      expect([for (final g in albums) said(g)], containsAll(['Shore / Deniz Kaya: a c', 'Night / Blue Room: b', 'Hits / Many: e f', 'hits / Various artists: h g', 'Recordings / : d']));
      expect(albums, hasLength(5), reason: 'two records of one name are two');
      expect(albums.firstWhere((g) => g.name == 'Shore').cover?.id, 'a', reason: 'the song with the picture');
      expect([for (final g in SongLibrary.artistsOf(list)) '${g.name}: ${g.songs.length}'], containsAll(['Deniz Kaya: 2', 'Blue Room: 1', 'Many: 2', 'Unknown artist: 1']));
      expect([for (final g in SongLibrary.foldersOf(list)) '${g.name}: ${g.songs.length}'], containsAll(['Music: 3', 'Recordings: 1']));
    });
  });

  group('the page', () {
    Future<void> open(WidgetTester tester) async {
      await tester.pumpWidget(page(MusicScreen(app: account())));
      await tester.pumpAndSettle();
    }

    double top(WidgetTester tester, String text) => tester.getTopLeft(find.text(text)).dy;

    testWidgets('the songs by title, how many, and Play has them all in that order', (tester) async {
      await open(tester);
      expect(find.text('4 songs'), findsOneWidget);
      expect(top(tester, 'Harbour'), lessThan(top(tester, 'Long Road')));
      expect(top(tester, 'Long Road'), lessThan(top(tester, 'Summer Evening')));
      expect(find.text('Deniz Kaya · Shore'), findsNWidgets(2));
      await tester.tap(find.text('Play'));
      await tester.pumpAndSettle();
      expect(music.asked.last, 'any of c b a d, in order');
      expect(find.byKey(const ValueKey('song-plays')), findsOneWidget, reason: 'the one that plays is marked');
      await tester.tap(find.text('Shuffle'));
      expect(music.asked.last, 'any of c b a d, shuffled');
      await tester.tap(find.text('Long Road'));
      await tester.pumpAndSettle();
      expect(music.asked.last, 'b of c b a d', reason: 'one of the list, the others after it');
    });

    testWidgets('thousands: the first part at once, then all of them', (tester) async {
      songs = [for (var i = 0; i < 2500; i++) _song('s$i', title: 'Song ${'$i'.padLeft(4, '0')}')];
      await open(tester);
      expect(find.text('2,500 songs'), findsOneWidget);
      expect(seen.where((r) => r.url.path == '/api/v1/files').length, greaterThan(2));
      expect(find.text('Song 0000'), findsOneWidget);
      expect(find.text('Song 2499'), findsNothing, reason: 'only what is on the screen is drawn');
    });

    testWidgets('albums and artists: a page of their own, played in order; a swipe goes between the parts', (tester) async {
      await open(tester);
      await tester.tap(find.text('Albums'));
      await tester.pumpAndSettle();
      expect(find.text('Night'), findsOneWidget);
      await tester.tap(find.text('Shore'));
      await tester.pumpAndSettle();
      expect(find.text('2 songs · 2019'), findsOneWidget);
      expect(top(tester, 'Summer Evening'), lessThan(top(tester, 'Harbour')));
      await tester.tap(find.text('Play'));
      expect(music.asked.last, 'any of a c, in order');
      await tester.pageBack();
      await tester.pumpAndSettle();
      await tester.fling(find.text('Night'), const Offset(-300, 0), 1200);
      await tester.pumpAndSettle();
      expect(find.text('Blue Room'), findsOneWidget);
      expect(find.text('Unknown artist'), findsOneWidget);
      await tester.fling(find.text('Blue Room'), const Offset(-300, 0), 1200);
      await tester.pumpAndSettle();
      expect(find.text('Recordings'), findsOneWidget);
    });

    testWidgets('search finds by title, artist and album in every part, without accents', (tester) async {
      songs.add(_song('i', title: 'Yağmur Dinince', artist: 'Işık', album: 'Şehir'));
      await open(tester);
      await tester.tap(find.byTooltip('Search'));
      await tester.pumpAndSettle();
      await tester.enterText(find.byType(TextField), 'yagmur');
      await tester.pumpAndSettle();
      expect(find.text('Yağmur Dinince'), findsOneWidget);
      expect(find.text('Harbour'), findsNothing);
      expect(find.text('1 song'), findsOneWidget);
      await tester.enterText(find.byType(TextField), 'shore');
      await tester.pumpAndSettle();
      expect(find.text('2 songs'), findsOneWidget);
      await tester.enterText(find.byType(TextField), 'zzz');
      await tester.pumpAndSettle();
      expect(find.text('Nothing found'), findsOneWidget);
      await tester.tap(find.byTooltip('Close search'));
      await tester.pumpAndSettle();
      expect(find.text('5 songs'), findsOneWidget);
    });

    testWidgets('the order chosen stays', (tester) async {
      await open(tester);
      await tester.tap(find.byTooltip('Sort'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Newest first'));
      await tester.pumpAndSettle();
      expect(top(tester, 'Long Road'), lessThan(top(tester, 'Harbour')));
      await tester.pumpWidget(const SizedBox());
      SongLibrary.instance = SongLibrary();
      await open(tester);
      expect(top(tester, 'Long Road'), lessThan(top(tester, 'Harbour')));
    });

    testWidgets('no music yet, and a server that does not answer, are said', (tester) async {
      songs = [];
      await open(tester);
      expect(find.text('No music yet'), findsOneWidget);
      SongLibrary.instance = SongLibrary();
      final api = Api('https://k', token: 't', client: MockClient((r) async => http.Response('{"error":{"code":"internal","message":"It broke"}}', 500)));
      await tester.pumpWidget(page(MusicScreen(key: UniqueKey(), app: App(api: api, me: Me('robin', 'root', 1 << 30), connection: Connection(api, remote: api.base), signOut: () async {}))));
      await tester.pumpAndSettle();
      expect(find.text('Try again'), findsOneWidget);
      expect(find.text('No music yet'), findsNothing);
    });
  });

  group('the one that plays', () {
    Future<void> open(WidgetTester tester) async {
      tester.view
        ..physicalSize = const Size(400, 860)
        ..devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      final app = account();
      music
        ..api = app.api
        ..queue = [for (final s in songs) Node.fromJson(s)]
        ..going = true;
      await tester.pumpWidget(page(const Scaffold(body: Align(alignment: Alignment.bottomCenter, child: MiniPlayer()))));
      await tester.pumpAndSettle();
    }

    testWidgets('the bar says the song and who plays it, and opens its page', (tester) async {
      await open(tester);
      expect(find.text('Harbour'), findsOneWidget);
      expect(find.text('Deniz Kaya'), findsOneWidget);
      // How far it is and how long, as under a film (the owner, 2026-12-23), above the line at the bottom.
      expect(find.text('1:04 / 4:12'), findsOneWidget);
      await tester.tap(find.text('Harbour'));
      await tester.pumpAndSettle();
      expect(find.byType(NowPlaying), findsOneWidget);
      expect(find.text('From Shore'), findsOneWidget);
      expect(find.text('1:04'), findsOneWidget);
      expect(find.text('4:12'), findsOneWidget);
      expect(find.byTooltip('Add to favorites'), findsOneWidget);
      expect(find.text('Offline'), findsOneWidget);
      expect(tester.takeException(), isNull);
      await tester.tap(find.byTooltip('Close'));
      await tester.pumpAndSettle();
      expect(find.byType(NowPlaying), findsNothing);
      expect(music.asked, isEmpty, reason: 'it plays on');
    });

    testWidgets('a drag down puts the page away', (tester) async {
      await open(tester);
      await tester.tap(find.text('Harbour'));
      await tester.pumpAndSettle();
      await tester.fling(find.text('From Shore'), const Offset(0, 300), 1200);
      await tester.pumpAndSettle();
      expect(find.byType(NowPlaying), findsNothing);
    });

    testWidgets('the queue: one tapped plays, one taken out is gone', (tester) async {
      await open(tester);
      await tester.tap(find.text('Harbour'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Queue'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Long Road'));
      await tester.pumpAndSettle();
      expect(music.asked.last, 'jump 2');
      await tester.tap(find.byKey(const ValueKey('queue-out-a')));
      await tester.pumpAndSettle();
      expect(music.asked.last, 'remove 1');
      expect(find.text('Summer Evening'), findsNothing);
    });

    testWidgets('sleep: it stops after the time chosen, and says how long is left', (tester) async {
      await open(tester);
      await tester.tap(find.text('Harbour'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Sleep'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('15 minutes'));
      await tester.pumpAndSettle();
      expect(find.text('15 min'), findsOneWidget);
      await tester.pump(const Duration(minutes: 14));
      expect(music.asked, isEmpty);
      expect(find.text('1 min'), findsOneWidget);
      await tester.pump(const Duration(minutes: 1, seconds: 15));
      expect(music.asked, ['pause']);
      await tester.pumpAndSettle();
      expect(find.text('Sleep'), findsOneWidget, reason: 'once');
    });
  });

  group('the time to sleep', () {
    testWidgets('at the end of the one that plays, and off again', (tester) async {
      final sleep = SleepTimer.instance..atEnd();
      expect(sleep.on, true);
      sleep.off();
      expect(sleep.ended(), false, reason: 'the next one may play');
      sleep.atEnd();
      expect(sleep.ended(), true, reason: 'the next one must not');
      expect(sleep.on, false);
    });

    testWidgets('a film on the screen stops too', (tester) async {
      var stopped = 0;
      final sleep = SleepTimer.instance;
      void stop() => stopped++;
      sleep.stops.add(stop);
      addTearDown(() => sleep.stops.remove(stop));
      sleep.after(const Duration(minutes: 30));
      await tester.pump(const Duration(minutes: 31));
      expect(stopped, 1);
      expect(sleep.on, false);
    });

    testWidgets('the menu of a film has it, for the locked ones too', (tester) async {
      await tester.pumpWidget(page(Scaffold(appBar: AppBar(actions: const [LockedVideoMenu()]))));
      await tester.tap(find.byType(LockedVideoMenu));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Sleep timer'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('At the end of this one'));
      await tester.pumpAndSettle();
      expect(SleepTimer.instance.end, true);
      await tester.tap(find.byType(LockedVideoMenu));
      await tester.pumpAndSettle();
      expect(find.text('Sleep timer: at its end'), findsOneWidget);
    });
  });
}
