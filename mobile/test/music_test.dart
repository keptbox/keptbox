import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/audio.dart';
import 'package:keptbox/connection.dart';
import 'package:keptbox/music_layout.dart';
import 'package:keptbox/screens/albums.dart' show albumsGoing;
import 'package:keptbox/screens/music.dart';
import 'package:keptbox/screens/music_settings.dart';
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/screens/song_albums.dart' show SongAlbumScreen;
import 'package:keptbox/screens/song_head.dart';
import 'package:keptbox/screens/song_select.dart';
import 'package:keptbox/screens/song_shelves.dart';
import 'package:keptbox/song_plays.dart';
import 'package:keptbox/screens/viewer.dart' show LockedVideoMenu;
import 'package:keptbox/screens/player.dart';
import 'package:keptbox/songs.dart';
import 'package:keptbox/ui/equalizer.dart';
import 'package:keptbox/transfers.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/vinyl.dart';
import 'package:keptbox/ui/widgets.dart' show SeekBar, Tap;
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:shared_preferences/shared_preferences.dart';

// Music in the app (ADR 0077): songs, albums, artists and folders as the files say, a page for the one that plays, and
// a time after which it stops.

Map<String, dynamic> _song(String id, {int ms = 0, String? title, String? artist, String? album, String? by, int track = 0, int disc = 0, int year = 0, bool cover = false, String parent = 'f1', String folder = 'Music', int at = 1, String? name}) => {
      'id': id,
      'name': name ?? '$id.mp3',
      'kind': 'file',
      'size': 10,
      'mime': 'audio/mpeg',
      'rev': 1,
      'mtime': at,
      'parent_id': parent,
      'song': {'title': ?title, 'artist': ?artist, 'album': ?album, 'album_artist': ?by, if (track > 0) 'track': track, if (disc > 0) 'disc': disc, if (year > 0) 'year': year, if (ms > 0) 'duration_ms': ms, if (cover) 'cover': true, 'folder': folder},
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
  Future<void> seek(Duration to) async => asked.add('seek');

  @override
  Future<void> pause() async {
    asked.add('pause');
    going = false;
    notifyListeners();
  }

  @override
  Future<bool> skip(int by) async {
    final to = beside(by);
    asked.add('skip $by');
    if (to == null) return false;
    at = to;
    notifyListeners();
    return true;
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
  Future<void> move(int from, int to) async {
    asked.add('move $from $to');
    final it = queue[from];
    queue = [...queue]..removeAt(from)..insert(to, it);
    notifyListeners();
  }

  @override
  Future<void> add(Api? api, List<Node> songs, {bool next = false, Map<String, Uri> local = const {}}) async {
    asked.add('${next ? 'next' : 'last'} ${[for (final s in songs) s.id].join(' ')}');
    queue = [...queue]..insertAll(next ? at + 1 : queue.length, songs);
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
  late List<Map<String, dynamic>> albums; // of songs: their items under 'songs'
  late Map<String, Map<String, dynamic>> sounds; // how the songs are written down, by id

  App account() {
    final client = MockClient((r) async {
      seen.add(r);
      if (r.url.path == '/api/v1/files') {
        final from = int.parse(r.url.queryParameters['offset'] ?? '0'), count = int.parse(r.url.queryParameters['limit'] ?? '1000');
        final page = songs.skip(from).take(count).toList();
        return http.Response.bytes(utf8.encode(jsonEncode({'items': page, 'more': from + page.length < songs.length})), 200, headers: {'content-type': 'application/json'});
      }
      if (r.url.path == '/api/v1/albums') {
        Map<String, dynamic> told(Map<String, dynamic> a) => {...a, 'count': (a['songs'] as List).length, 'owner': {'id': 'u1', 'username': 'robin'}, 'mine': true, 'can_add': true, 'kind': 'music'}..remove('songs');
        if (r.method == 'GET') return http.Response(jsonEncode({'items': r.url.queryParameters['kind'] == 'music' ? [for (final a in albums) told(a)] : []}), 200);
        final j = jsonDecode(r.body) as Map<String, dynamic>;
        expect(j['kind'], 'music');
        albums.insert(0, {'id': 'al${albums.length}', 'name': j['name'], 'songs': [...j['items'] as List]});
        return http.Response(jsonEncode(told(albums.first)), 201);
      }
      if (RegExp(r'^/api/v1/albums/(\w+)(/.*)?$').firstMatch(r.url.path) case final m?) {
        final a = albums.firstWhere((a) => a['id'] == m[1]), its = a['songs'] as List;
        switch ((r.method, m[2])) {
          case ('GET', null):
            return http.Response(jsonEncode({'album': {...a, 'count': its.length, 'owner': {'id': 'u1', 'username': 'robin'}, 'mine': true, 'can_add': true, 'kind': 'music'}..remove('songs'), 'members': []}), 200);
          case ('GET', '/items'):
            return http.Response.bytes(utf8.encode(jsonEncode({'items': [for (final id in its) {...songs.firstWhere((s) => s['id'] == id), 'mine': true}], 'total': its.length})), 200, headers: {'content-type': 'application/json'});
          case ('POST', '/items'):
            final more = [for (final x in jsonDecode(r.body)['items'] as List) if (!its.contains(x)) x];
            its.addAll(more);
            return http.Response(jsonEncode({'added': more.length, 'skipped': 0}), 200);
          case ('POST', '/items/remove'):
            its.removeWhere((jsonDecode(r.body)['ids'] as List).contains);
            return http.Response('{"removed":1}', 200);
          case ('PUT', '/order'):
            a['songs'] = [...jsonDecode(r.body)['items'] as List];
            return http.Response('', 204);
          case ('PATCH', null):
            a['name'] = jsonDecode(r.body)['name'];
            return http.Response(jsonEncode({...a, 'count': its.length, 'owner': {'id': 'u1', 'username': 'robin'}, 'mine': true, 'can_add': true, 'kind': 'music'}..remove('songs')), 200);
          case ('DELETE', null):
            albums.remove(a);
            return http.Response('', 204);
        }
      }
      if (r.url.path.contains('/favorite')) return http.Response('{}', 200);
      if (RegExp(r'^/api/v1/nodes/(\w+)/details$').firstMatch(r.url.path) case final m?) return http.Response(jsonEncode({'sound': ?sounds[m[1]]}), 200);
      return http.Response('{"error":{"code":"not_found","message":"none"}}', 404);
    });
    final api = Api('https://k', token: 't', client: client);
    return App(api: api, me: Me('robin', 'root', 1 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
  }

  Widget page(Widget home) => MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: home);

  setUp(() {
    SharedPreferences.setMockInitialValues({'player-hint': 3});
    SongLibrary.instance = SongLibrary();
    SongSounds.forget();
    SongPlays.instance = SongPlays();
    Music.instance = music = _Player();
    seen = [];
    albums = [];
    sounds = {};
    songs = [
      _song('c', title: 'Harbour', artist: 'Deniz Kaya', album: 'Shore', track: 2, year: 2019, at: 5),
      _song('a', title: 'Summer Evening', artist: 'Deniz Kaya', album: 'Shore', track: 1, year: 2019, cover: true, at: 4),
      _song('b', ms: 271400, title: 'Long Road', artist: 'Blue Room', album: 'Night', track: 1, year: 2021, at: 9),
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
      // Ann is not Anna, whose song lies in Ann's album.
      Node by(String id, String artist, [String of = '']) => Node.fromJson({'id': id, 'name': '$id.mp3', 'kind': 'file', 'parent_id': 'f', 'song': {'artist': artist, 'album_artist': of}});
      final anna = by('j', 'Anna', 'Ann'), own = by('k', 'Anna');
      expect(SongLibrary.byArtist([anna, own], anna).songs, hasLength(2));
      expect(SongLibrary.byArtist([anna, own], anna).name, 'Anna');
      for (final artist in ['Ann feat. Bo', 'Ann, Bo', 'Ann & Bo', 'Ann']) {
        expect(SongLibrary.byArtist([], by('l', artist, 'Ann')).name, 'Ann');
      }
      expect([for (final g in SongLibrary.foldersOf(list)) '${g.name}: ${g.songs.length}'], containsAll(['Music: 3', 'Recordings: 1']));
    });
  });

  group('the page', () {
    Future<void> open(WidgetTester tester) async {
      tester.view.physicalSize = const Size(420, 1100);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      await tester.pumpWidget(page(MusicScreen(app: account())));
      await tester.pumpAndSettle();
    }

    // The notice goes, and what waited for its Undo is done.
    Future<void> rest(WidgetTester tester) async {
      await tester.pumpAndSettle();
      await tester.pump(const Duration(seconds: 7));
      await tester.pumpAndSettle();
    }

    double top(WidgetTester tester, String text) => tester.getTopLeft(find.text(text)).dy;

    testWidgets('the songs by title, how many, and Play has them all in that order', (tester) async {
      await open(tester);
      expect(find.text('All songs   4'), findsOneWidget);
      expect(top(tester, 'Harbour'), lessThan(top(tester, 'Long Road')));
      expect(top(tester, 'Long Road'), lessThan(top(tester, 'Summer Evening')));
      expect(find.text('Deniz Kaya · Shore'), findsNWidgets(2));
      await tester.tap(find.byTooltip('Play'));
      await tester.pumpAndSettle();
      expect(music.asked.last, 'any of c b a d, in order');
      expect(find.byKey(const ValueKey('song-plays')), findsOneWidget, reason: 'the one that plays is marked');
      await tester.tap(find.byTooltip('Shuffle'));
      expect(music.asked.last, 'any of c b a d, shuffled');
      await tester.tap(find.text('Long Road'));
      await tester.pumpAndSettle();
      expect(music.asked.last, 'b of c b a d', reason: 'one of the list, the others after it');
    });

    testWidgets('how long each plays stands before its menu, and nothing where it is not known', (tester) async {
      await open(tester);
      final row = find.ancestor(of: find.text('Long Road'), matching: find.byType(InkWell)).first;
      final length = find.descendant(of: row, matching: find.text('4:31')), menu = find.descendant(of: row, matching: find.byTooltip('More actions'));
      expect(length, findsOneWidget);
      expect(tester.getRect(length).right, lessThanOrEqualTo(tester.getRect(menu).left));
      expect(tester.getRect(length).left, greaterThan(tester.getRect(find.text('Long Road')).right));
      expect(find.textContaining(RegExp(r'^\d+:\d\d$')), findsOneWidget, reason: 'the others do not say');
      expect(Node.fromJson(Node.fromJson(_song('x', ms: 5000)).toJson()).song?.length, const Duration(seconds: 5), reason: 'kept with the list');
    });

    testWidgets('thousands: the first part at once, then all of them', (tester) async {
      songs = [for (var i = 0; i < 2500; i++) _song('s$i', title: 'Song ${'$i'.padLeft(4, '0')}')];
      await open(tester);
      expect(find.text('All songs   2,500'), findsOneWidget);
      expect(seen.where((r) => r.url.path == '/api/v1/files').length, greaterThan(2));
      expect(find.text('Song 0000'), findsOneWidget);
      expect(find.text('Song 2499'), findsNothing, reason: 'only what is on the screen is drawn');
    });

    testWidgets('albums and artists: a page of their own, played in order; a swipe goes between the parts', (tester) async {
      await open(tester);
      await tester.tap(find.text('Albums').first);
      await tester.pumpAndSettle();
      expect(find.text('Night'), findsOneWidget);
      await tester.tap(find.text('Shore'));
      await tester.pumpAndSettle();
      expect(find.text('2 songs · 2019'), findsOneWidget);
      expect(top(tester, 'Summer Evening'), lessThan(top(tester, 'Harbour')));
      await tester.tap(find.byKey(const ValueKey('songs-play')));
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
      expect(find.text('All songs   5'), findsOneWidget);
    });

    testWidgets('over the songs: ways in, one\'s albums and what is played most', (tester) async {
      for (final id in ['a', 'a', 'b', 'b', 'b', 'c', 'c', 'd', 'd']) {
        await SongPlays.instance.count(Node.fromJson(songs.firstWhere((s) => s['id'] == id)));
      }
      await open(tester);
      final first = tester.getTopLeft(find.byKey(const ValueKey('shelf-most-b'))).dx;
      expect(first, lessThan(tester.getTopLeft(find.byKey(const ValueKey('shelf-most-a'))).dx), reason: 'the one played most is first');
      expect(top(tester, 'Night'), top(tester, 'Shore'), reason: 'albums side by side');
      await tester.tap(find.text('Recently added'), warnIfMissed: false);
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('songs-play')));
      await tester.pumpAndSettle();
      expect(music.asked.last, 'any of b c a d, in order', reason: 'the newest first');
      await tester.tap(find.byKey(const ValueKey('songs-play')));
      expect(music.asked.last, 'pause');
      await tester.pageBack();
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('shelf-most-b')));
      await tester.pumpAndSettle();
      expect(music.asked.last, startsWith('b of b '), reason: 'and after it the others played most');
      await tester.tap(find.text('Shuffle'), warnIfMissed: false);
      expect(music.asked.last, 'any of c a b d, shuffled');
      await tester.tap(find.text('Mix of the week'), warnIfMissed: false);
      await tester.pumpAndSettle();
      expect(find.text('By what you play. New every Monday.'), findsOneWidget);
      expect(find.text('4 songs'), findsOneWidget);
      await tester.pageBack();
      await tester.pumpAndSettle();
      await tester.tap(find.text('All').first);
      await tester.pumpAndSettle();
      expect(find.text('Shuffle'), findsNothing, reason: 'the part with every album');
    });

    // The owner, 2026-12-24: a coloured record at the start of every song took the eye off the names.
    testWidgets('a song with no picture has a quiet note, an album with none its record', (tester) async {
      await open(tester);
      final row = find.ancestor(of: find.text('Long Road'), matching: find.byType(InkWell)).first;
      expect(find.descendant(of: row, matching: find.byType(Vinyl)), findsNothing);
      expect(find.descendant(of: row, matching: find.byType(NoteTile)), findsOneWidget);
      expect(find.descendant(of: find.ancestor(of: find.text('Night'), matching: find.byType(Tap)).first, matching: find.byType(Vinyl)), findsOneWidget);
    });

    testWidgets('the one that plays has an equalizer on its picture, which rests when it is stopped', (tester) async {
      await open(tester);
      await tester.tap(find.text('Long Road'));
      await tester.pumpAndSettle();
      final row = find.ancestor(of: find.text('Long Road'), matching: find.byType(InkWell)).first;
      final bars = find.descendant(of: row, matching: find.byType(Equalizer));
      expect(find.byType(Equalizer), findsOneWidget, reason: 'one song plays');
      expect(tester.widget<Equalizer>(bars).playing, isTrue);
      expect(tester.getCenter(bars).dx, closeTo(tester.getCenter(find.descendant(of: row, matching: find.byType(SongCover))).dx, .5));
      await music.pause();
      await tester.pump();
      expect(tester.widget<Equalizer>(bars).playing, isFalse);
    });

    testWidgets('the four ways in say how many songs are behind them', (tester) async {
      await open(tester);
      final all = find.ancestor(of: find.text('Shuffle'), matching: find.byType(GridView));
      expect(find.descendant(of: all, matching: find.text('4 songs')), findsWidgets);
      expect(find.descendant(of: all, matching: find.text('0 songs')), findsOneWidget, reason: 'no favorite yet');
      expect(find.descendant(of: all, matching: find.text('New every Monday')), findsOneWidget);
    });

    // The owner, 2026-12-24: the record on an album's page lies still, and Favorites is red as a heart, not the colour of its name.
    testWidgets('the record of an album lies still while it plays; Favorites is red', (tester) async {
      await open(tester);
      await tester.tap(find.text('Night'));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('songs-play')));
      await tester.pumpAndSettle();
      expect(music.playing, isTrue);
      final head = find.byType(SongsHead);
      expect(find.descendant(of: head, matching: find.byType(Vinyl)), findsWidgets);
      expect(find.descendant(of: head, matching: find.byType(TurningVinyl)), findsNothing);
      await tester.pageBack();
      await tester.pumpAndSettle();
      await tester.tap(find.text('Favorites'));
      await tester.pumpAndSettle();
      final (light, deep) = tester.widget<RoundPlay>(find.byType(RoundPlay)).colours;
      for (final c in [light, deep]) {
        final hue = HSLColor.fromColor(c).hue;
        expect(hue < 12 || hue > 335, isTrue, reason: '$c');
      }
      expect(tester.widget<SongCover>(find.descendant(of: head, matching: find.byType(SongCover))).colours, (light, deep));
    });

    testWidgets('albums and artists: a grid of any size, or a list, and it stays', (tester) async {
      await open(tester);
      await tester.tap(find.byKey(const ValueKey('music-part-1')));
      await tester.pumpAndSettle();
      double side() => tester.getSize(find.ancestor(of: find.text('Night'), matching: find.byType(Tap)).first).width;
      final two = side();
      final one = await tester.startGesture(const Offset(150, 400), pointer: 7), other = await tester.startGesture(const Offset(300, 400), pointer: 8);
      await one.moveBy(const Offset(40, 0));
      await other.moveBy(const Offset(-40, 0));
      await tester.pump();
      await one.up();
      await other.up();
      await tester.pumpAndSettle();
      expect(side(), lessThan(two * .75), reason: 'three beside one another');
      expect(find.text('Night'), findsOneWidget, reason: 'neither opened nor gone to another part');
      await tester.tap(find.byTooltip('View'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('List'));
      await tester.pumpAndSettle();
      expect(top(tester, 'Night'), isNot(top(tester, 'Shore')), reason: 'one under another');
      await tester.tap(find.byKey(const ValueKey('music-part-2')));
      await tester.pumpAndSettle();
      expect(find.byTooltip('View'), findsOneWidget);
      final kept = await SharedPreferences.getInstance();
      expect((kept.getBool('music-grid'), kept.getInt('music-grid-columns')), (false, 3));
      await tester.tap(find.text('Blue Room'));
      await tester.pumpAndSettle();
      expect(find.text('Long Road'), findsOneWidget);
    });

    testWidgets('what stands over the songs is chosen, in any order, and stays', (tester) async {
      await open(tester);
      expect(top(tester, 'Favorites'), lessThan(top(tester, 'Night')), reason: 'the tiles first');
      await tester.tap(find.byKey(const ValueKey('music-customize')));
      await tester.pumpAndSettle();
      expect(find.byType(MusicSettingsScreen), findsOneWidget);
      await MusicLayout.instance.movePart(1, 0); // the albums before the tiles
      await tester.pump();
      await tester.tap(find.byKey(const ValueKey('part-artists')));
      await tester.tap(find.byKey(const ValueKey('part-loved')));
      await tester.pump();
      await tester.pageBack();
      await tester.pumpAndSettle();
      final albums = tester.getTopLeft(find.byKey(const ValueKey('shelf-artists-blue room'))).dy, tiles = tester.getTopLeft(find.byKey(const ValueKey('music-tile-shuffle'))).dy;
      expect(top(tester, 'Night'), lessThan(tiles));
      expect(tiles, lessThan(albums), reason: 'the artists come after them');
      expect(find.byKey(const ValueKey('shelf-loved-a')), findsNothing, reason: 'no favorite, no empty shelf');
      await MusicLayout.instance.turnPart('tiles', false);
      await MusicLayout.instance.turnPart('albums', false);
      await tester.pumpAndSettle();
      expect(find.byKey(const ValueKey('music-tile-shuffle')), findsNothing);
      expect(find.text('All songs   4'), findsOneWidget);
      await MusicLayout.instance.load(); // as after a restart
      expect(MusicLayout.instance.shownParts, ['most', 'artists', 'loved']);
      await MusicLayout.instance.reset();
      expect(MusicLayout.instance.parts, MusicLayout.defaultParts);
    });

    testWidgets('favorites have a page, empty ones too', (tester) async {
      songs[0]['favorite'] = true;
      await open(tester);
      await tester.tap(find.text('Favorites'), warnIfMissed: false);
      await tester.pumpAndSettle();
      expect(find.text('Harbour'), findsOneWidget);
      expect(find.text('Long Road'), findsNothing);
    });

    testWidgets('from a song\'s menu: a mix that begins with it', (tester) async {
      await open(tester);
      await tester.tap(find.byTooltip('More actions').at(1));
      await tester.pumpAndSettle();
      await tester.ensureVisible(find.text('Mix from this song'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Mix from this song'), warnIfMissed: false);
      await tester.pumpAndSettle();
      expect(music.asked.last, startsWith('b of b '));
      expect(music.queue.map((s) => s.id).toSet(), {'a', 'b', 'c', 'd'});
    });

    testWidgets('a hundred thousand songs, large letters and a narrow phone: nothing runs over', (tester) async {
      tester.view.physicalSize = const Size(320, 640);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      final many = List.filled(100000, Node.fromJson(songs.first)), selection = SongSelection();
      addTearDown(selection.dispose);
      final app = account();
      await tester.pumpWidget(page(MediaQuery(
        data: const MediaQueryData(size: Size(320, 640), textScaler: TextScaler.linear(1.6)),
        child: Scaffold(body: SongList(api: app.api, songs: many, selection: selection, above: SongShelves(app: app, songs: many, own: const [], groups: const [[], [], []], onPart: (_) {}, onGroup: (_, _) {}, onOwn: (_) {}))),
      )));
      await tester.pumpAndSettle();
      expect(find.text('All songs   100,000'), findsOneWidget);
      expect(tester.takeException(), isNull);
    });

    testWidgets('ten thousand songs with every part on: the page is worked out at once', (tester) async {
      final app = account();
      final many = [for (var i = 0; i < 10000; i++) Node.fromJson(_song('s$i', title: 'Song ${i * 7919 % 10000}', artist: 'Singer ${i % 700}', album: 'Record ${i % 1100}', at: i))];
      for (final id in ['a', 'a', 'b', 'b']) {
        await SongPlays.instance.count(Node.fromJson(_song(id)));
      }
      for (final (id, _) in MusicLayout.defaultParts) {
        await MusicLayout.instance.turnPart(id, true);
      }
      addTearDown(MusicLayout.instance.reset);
      final watch = Stopwatch()..start();
      final songs = SongLibrary.pick(many, '', 'title'), groups = [SongLibrary.albumsOf(many), SongLibrary.artistsOf(many), SongLibrary.foldersOf(many)];
      final sorted = watch.elapsedMilliseconds;
      await tester.pumpWidget(page(Scaffold(body: SongList(api: app.api, songs: songs, selection: SongSelection(), above: SongShelves(app: app, songs: songs, own: const [], groups: groups, onPart: (_) {}, onGroup: (_, _) {}, onOwn: (_) {})))));
      final drawn = watch.elapsedMilliseconds - sorted;
      debugPrint('10000 songs: sorted in $sorted ms, drawn in $drawn ms');
      expect(sorted + drawn, lessThan(3000), reason: 'a loose bound; it says what it took');
      await tester.fling(find.byType(CustomScrollView).first, const Offset(0, -900), 6000);
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
      expect(tester.widgetList(find.byType(SongCover)).length, lessThan(80), reason: 'only what is in sight is built');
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

    // The owner, 2026-12-24: held down, a song is chosen, as a file is anywhere; its ⋮ has the menu.
    testWidgets('held down, songs are chosen, and go into an album made for them', (tester) async {
      await open(tester);
      await tester.longPress(find.text('Harbour'));
      await tester.pumpAndSettle();
      expect(find.text('1 selected'), findsOneWidget);
      expect(find.byTooltip('More actions'), findsOneWidget, reason: 'the bar\'s; the rows have a mark in its place');
      await tester.tap(find.text('Summer Evening'));
      await tester.pumpAndSettle();
      expect(find.text('2 selected'), findsOneWidget);
      expect(music.asked, isEmpty, reason: 'a tap chooses now');
      await tester.tap(find.byTooltip('Add to album'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('New album'));
      await tester.pumpAndSettle();
      await tester.enterText(find.byType(TextField).last, 'For the road');
      await tester.tap(find.text('Create'));
      await rest(tester);
      expect(albums.single['songs'], ['c', 'a']);
      expect(find.textContaining('selected'), findsNothing, reason: 'done, and nothing is chosen any more');
      // Back takes the choice away, not the page.
      await tester.longPress(find.text('Harbour'));
      await tester.pumpAndSettle();
      await tester.binding.handlePopRoute();
      await tester.pumpAndSettle();
      expect(find.textContaining('selected'), findsNothing);
      expect(find.byType(MusicScreen), findsOneWidget);
    });

    testWidgets('chosen songs play next, or all of them are chosen', (tester) async {
      await open(tester);
      await tester.tap(find.text('Long Road'));
      await tester.pumpAndSettle();
      await tester.longPress(find.text('Harbour'));
      await tester.pumpAndSettle();
      await tester.tap(find.byTooltip('Play next'));
      await rest(tester);
      expect(music.asked.last, 'next c');
      await tester.longPress(find.text('Harbour').first);
      await tester.pumpAndSettle();
      await tester.tap(find.byTooltip('Select all'));
      await tester.pumpAndSettle();
      expect(find.text('4 selected'), findsOneWidget);
    });

    testWidgets('albums of one\'s own: made with the plus, first in the list, filled, arranged and emptied', (tester) async {
      await open(tester);
      expect(find.byTooltip('New album'), findsNothing, reason: 'only among the albums');
      await tester.tap(find.text('Albums').first);
      await tester.pumpAndSettle();
      await tester.tap(find.byTooltip('New album'));
      await tester.pumpAndSettle();
      await tester.enterText(find.byType(TextField).last, 'Zen');
      await tester.tap(find.text('Create'));
      await tester.pumpAndSettle();
      // Its page is open, empty, with the way to fill it.
      await tester.tap(find.text('Add songs'));
      await tester.pumpAndSettle();
      for (final s in ['Summer Evening', 'Harbour', 'Long Road']) {
        await tester.tap(find.text(s));
        await tester.pump();
      }
      await tester.tap(find.text('Add 3 songs'));
      await rest(tester);
      expect(albums.single['songs'], ['a', 'c', 'b'], reason: 'in the order they were chosen');
      expect(top(tester, 'Summer Evening'), lessThan(top(tester, 'Harbour')));
      await tester.tap(find.byKey(const ValueKey('songs-play')));
      await tester.pumpAndSettle();
      expect(music.asked.last, 'any of a c b, in order');
      // Arranged.
      await tester.tap(find.descendant(of: find.byType(AppBar), matching: find.byTooltip('More actions')));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Change the order'));
      await tester.pumpAndSettle();
      final finger = await tester.startGesture(tester.getCenter(find.byKey(const ValueKey('album-grip-b'))));
      await finger.moveBy(const Offset(0, -300));
      await tester.pump(const Duration(milliseconds: 50));
      await finger.up();
      await tester.pumpAndSettle();
      await tester.tap(find.text('Done'));
      await tester.pumpAndSettle();
      expect(albums.single['songs'], ['b', 'a', 'c']);
      // One taken out: it stays among the songs.
      await tester.longPress(find.text('Harbour'));
      await tester.pumpAndSettle();
      await tester.tap(find.byTooltip('Remove from album'));
      await tester.pumpAndSettle();
      expect(find.text('Harbour'), findsNothing);
      await rest(tester);
      expect(albums.single['songs'], ['b', 'a']);
      await tester.pageBack();
      await tester.pumpAndSettle();
      expect(tester.getTopLeft(find.text('Zen')).dy, lessThanOrEqualTo(top(tester, 'Shore')));
      expect(find.text('2 songs'), findsOneWidget);
    });

    testWidgets('an album held where it stands: renamed, filled and deleted, with Undo', (tester) async {
      addTearDown(() => albumsGoing.value = {});
      albums = [{'id': 'al0', 'name': 'Zen', 'songs': <dynamic>['a']}];
      await open(tester);
      Future<void> choose(String what) async {
        await tester.tap(find.text(what).last);
        await tester.pumpAndSettle();
      }

      // On the first page and among the albums.
      await tester.longPress(find.byKey(const ValueKey('shelf-al0')));
      await tester.pumpAndSettle();
      await choose('Rename album');
      await tester.enterText(find.byType(TextField).last, 'Calm');
      await choose('Rename');
      expect(albums.single['name'], 'Calm');
      await tester.tap(find.byKey(const ValueKey('music-part-1')));
      await tester.pumpAndSettle();
      await tester.longPress(find.text('Calm'));
      await tester.pumpAndSettle();
      await choose('Add songs');
      expect(find.text('Summer Evening'), findsNothing, reason: 'in it already');
      await choose('Long Road');
      await choose('Add 1 song');
      expect(albums.single['songs'], ['a', 'b']);
      expect(find.text('2 songs'), findsWidgets);
      await tester.longPress(find.text('Calm'));
      await tester.pumpAndSettle();
      await choose('Delete album');
      expect(find.text('Calm'), findsNothing);
      await tester.tap(find.text('Undo'));
      await tester.pumpAndSettle();
      expect(find.text('Calm'), findsOneWidget);
      await tester.longPress(find.text('Calm'));
      await tester.pumpAndSettle();
      await choose('Delete album');
      await rest(tester);
      await tester.pump(const Duration(seconds: 7));
      await tester.pumpAndSettle();
      expect(albums, isEmpty);
      expect(songs, hasLength(4), reason: 'the songs stay');
    });

    testWidgets('of an album the files name, one of one\'s own is made, to rename and to fill', (tester) async {
      await open(tester);
      await tester.tap(find.byKey(const ValueKey('music-part-1')));
      await tester.pumpAndSettle();
      await tester.longPress(find.text('Shore'));
      await tester.pumpAndSettle();
      expect(find.text('Rename album'), findsNothing);
      await tester.tap(find.text('Make it an album of your own'));
      await tester.pumpAndSettle();
      await tester.enterText(find.byType(TextField).last, 'By the sea');
      await tester.tap(find.text('Create'));
      await tester.pumpAndSettle();
      expect((albums.single['name'], '${albums.single['songs']}'), ('By the sea', '[a, c]'), reason: 'in the order of the record');
      expect(find.byType(SongAlbumScreen), findsOneWidget);
      // The page of such an album has it too.
      await tester.pageBack();
      await tester.pumpAndSettle();
      await tester.tap(find.text('Shore'));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('songs-group-more')));
      await tester.pumpAndSettle();
      expect(find.text('Make it an album of your own'), findsOneWidget);
    });

    testWidgets('with no connection and nothing seen yet it says so calmly, and shows by itself later', (tester) async {
      var away = true;
      final api = Api('https://k', token: 't', client: MockClient((r) async => away ? throw http.ClientException('down') : http.Response('{"items":[]}', 200)))..wait = (_) async {};
      await tester.pumpWidget(page(MusicScreen(key: UniqueKey(), app: App(api: api, me: Me('robin', 'root', 1 << 30), connection: Connection(api, remote: api.base), signOut: () async {}))));
      await tester.pumpAndSettle();
      expect(find.text('Not on this phone yet'), findsOneWidget);
      expect(find.textContaining('could not'), findsNothing);
      away = false;
      Transfers.instance.arrived.value++;
      await tester.pump(const Duration(seconds: 3));
      await tester.pumpAndSettle();
      expect(find.text('Not on this phone yet'), findsNothing);
      expect(find.text('No music yet'), findsOneWidget);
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

    testWidgets('the bar says the song, how far it is and how long, and opens its page', (tester) async {
      await open(tester);
      expect(find.text('Harbour'), findsOneWidget);
      // No name of who plays it, and the two times at the ends of the line between them (the owner, 2026-12-24).
      expect(find.text('Deniz Kaya'), findsNothing);
      final at = tester.getRect(find.text('1:04')), all = tester.getRect(find.text('4:12')), line = tester.getRect(find.byKey(const ValueKey('song-line')));
      expect(at.center.dy, closeTo(all.center.dy, .5));
      expect(line.center.dy, closeTo(at.center.dy, 1));
      expect(at.right, lessThan(line.left));
      expect(line.right, lessThan(all.left));
      expect(at.left, closeTo(tester.getRect(find.text('Harbour')).left, .5), reason: 'under the name, one edge');
      await tester.tap(find.text('Harbour'));
      await tester.pumpAndSettle();
      expect(find.byType(NowPlaying), findsOneWidget);
      expect(find.text('From Shore'), findsOneWidget);
      for (final time in ['1:04', '4:12']) {
        expect(find.descendant(of: find.byType(NowPlaying), matching: find.text(time)), findsOneWidget);
      }
      expect(find.byTooltip('Add to favorites'), findsOneWidget);
      expect(find.text('Offline'), findsOneWidget);
      expect(tester.takeException(), isNull);
      await tester.tap(find.byTooltip('Close'));
      await tester.pumpAndSettle();
      expect(find.byType(NowPlaying), findsNothing);
      expect(music.asked, isEmpty, reason: 'it plays on');
    });

    testWidgets('the needle lies on the grooves while it plays, and moves without haste to the rim when it does not', (tester) async {
      Widget record(bool plays) => Directionality(textDirection: TextDirection.ltr, child: Center(child: TurningVinyl(name: 'x', playing: plays, size: 100)));
      // How far the needle is from the middle; 50 is the rim.
      double needle() {
        final arm = tester.renderObject<RenderBox>(find.byKey(const ValueKey('record-arm')));
        return (arm.localToGlobal(const Offset(9, 17) * (arm.size.width / 24)) - tester.getCenter(find.byType(TurningVinyl))).distance;
      }

      await tester.pumpWidget(record(true));
      expect(needle(), inInclusiveRange(25, 40));
      await tester.pumpWidget(record(false));
      await tester.pump(const Duration(milliseconds: 500));
      expect(needle(), inExclusiveRange(34, 50), reason: 'on its way: a hand lifts it, no switch');
      await tester.pumpAndSettle();
      expect(needle(), inInclusiveRange(50, 54));
      await tester.pumpWidget(record(true));
      await tester.pumpAndSettle();
      expect(needle(), inInclusiveRange(25, 40));
    });

    testWidgets('the record in the bar has the colour of the theme alone, and nothing shows through the bar', (tester) async {
      await open(tester);
      for (final id in [0, 1]) {
        await music.jump(id); // without a picture, and with one
        await tester.pump();
        final record = tester.widget<TurningVinyl>(find.byType(TurningVinyl));
        final hue = HSLColor.fromColor(KB.dark.accent).hue;
        expect([record.colours!.$1, record.colours!.$2].map((c) => HSLColor.fromColor(c).hue), everyElement(closeTo(hue, 2)));
      }
      final ground = tester.widgetList<Container>(find.descendant(of: find.byType(MiniPlayer), matching: find.byType(Container))).map((c) => c.decoration).whereType<BoxDecoration>().firstWhere((d) => d.border != null);
      expect(ground.color!.a, 1);
    });

    testWidgets('the page of the song has its picture or a note, never a record', (tester) async {
      await open(tester);
      await tester.tap(find.text('Harbour'));
      await tester.pumpAndSettle();
      final page = find.byType(NowPlaying);
      expect(find.descendant(of: page, matching: find.byType(Vinyl)), findsNothing);
      expect(find.descendant(of: page, matching: find.byType(NoteTile)), findsWidgets);
    });

    // What people asked for in issue #4.
    testWidgets('how it is written down stands small between the two times, in the middle', (tester) async {
      sounds = {
        'c': {'format': 'FLAC', 'sample_rate': 96000, 'bits': 24},
        'a': {'format': 'MP3', 'sample_rate': 44100, 'bitrate': 319800},
        'b': {'format': 'AAC', 'sample_rate': 44100},
      };
      await open(tester);
      await tester.tap(find.text('Harbour'));
      await tester.pumpAndSettle();
      final said = find.text('FLAC · 24-bit / 96 kHz'), page = find.byType(NowPlaying);
      expect(said, findsOneWidget);
      final at = tester.getRect(find.descendant(of: page, matching: find.text('1:04'))), all = tester.getRect(find.descendant(of: page, matching: find.text('4:12'))), it = tester.getRect(said);
      expect(it.center.dx, closeTo(200, .5));
      expect(it.center.dy, closeTo(at.center.dy, 1.5));
      expect(it.left, greaterThanOrEqualTo(at.right));
      expect(it.right, lessThanOrEqualTo(all.left));
      await music.jump(1);
      await tester.pumpAndSettle();
      expect(find.text('MP3 · 320 kbps'), findsOneWidget);
      await music.jump(2);
      await tester.pumpAndSettle();
      expect(find.text('AAC · 44.1 kHz'), findsOneWidget);
      await music.jump(0);
      await tester.pumpAndSettle();
      expect(seen.where((r) => r.url.path == '/api/v1/nodes/c/details'), hasLength(1), reason: 'asked once, and known from then on');
    });

    testWidgets('a server that does not say, or none at all: what the ending says', (tester) async {
      await open(tester);
      await tester.tap(find.text('Harbour'));
      await tester.pumpAndSettle();
      final play = tester.getRect(find.byKey(const ValueKey('cover-0')));
      expect(find.text('MP3'), findsOneWidget);
      music.api = null;
      music.queue = [Node.fromJson(_song('x', title: 'Alone', name: 'alone.flac')), Node.fromJson(_song('y', title: 'Odd', name: 'odd'))];
      await music.jump(0);
      await tester.pumpAndSettle();
      expect(find.text('FLAC'), findsOneWidget);
      await music.jump(1);
      await tester.pumpAndSettle();
      expect(find.byKey(const ValueKey('song-sound')), findsNothing);
      expect(tester.getRect(find.byKey(const ValueKey('cover-0'))), play, reason: 'nothing moves for it');
    });

    testWidgets('its album and its artist are pages to go to', (tester) async {
      songs.add(_song('d', title: 'Duet', artist: 'Deniz Kaya', album: 'Hits', by: 'Various Artists', parent: 'f9', at: 1));
      await open(tester);
      final app = App.current!, opened = <WidgetBuilder>[];
      app.show = (page, _) => opened.add(page);
      await tester.tap(find.text('Harbour'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('From Shore'));
      await tester.pumpAndSettle();
      expect(find.byType(NowPlaying), findsNothing, reason: 'the player makes room');
      expect(opened, hasLength(1));
      expect(music.asked, isEmpty, reason: 'it plays on');
      await tester.pumpWidget(page(Builder(builder: opened.last)));
      await tester.pumpAndSettle();
      // The whole album in its order, though Music was never opened before.
      expect(find.byType(SongGroupScreen), findsOneWidget);
      expect(tester.getTopLeft(find.text('Summer Evening')).dy, lessThan(tester.getTopLeft(find.text('Harbour').first).dy)); // the other is on the bar at the bottom
      for (final other in ['Long Road', 'Duet']) {
        expect(find.text(other), findsNothing);
      }

      await tester.pumpWidget(page(const Scaffold(body: Align(alignment: Alignment.bottomCenter, child: MiniPlayer()))));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Harbour'));
      await tester.pumpAndSettle();
      await tester.tap(find.descendant(of: find.byType(NowPlaying), matching: find.text('Deniz Kaya')));
      await tester.pumpAndSettle();
      expect(opened, hasLength(2));
      await tester.pumpWidget(page(Builder(builder: opened.last)));
      await tester.pumpAndSettle();
      expect(find.text('Summer Evening'), findsOneWidget);
      expect(find.text('Harbour'), findsNWidgets(2));
      expect(find.text('Duet'), findsOneWidget, reason: 'also the one in an album of many');
      expect(find.text('Long Road'), findsNothing);
    });

    testWidgets('someone else\'s song, or one with nowhere to go, is only named', (tester) async {
      await open(tester);
      App.current!.show = null;
      await tester.tap(find.text('Harbour'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('From Shore'));
      await tester.pumpAndSettle();
      expect(find.byType(NowPlaying), findsOneWidget);
    });

    testWidgets('the page is evenly spaced, on a tall phone and on a short one', (tester) async {
      await open(tester);
      await tester.tap(find.text('Harbour'));
      await tester.pumpAndSettle();
      for (final high in [860.0, 1000.0, 600.0]) {
        tester.view.physicalSize = Size(400, high);
        await tester.pumpAndSettle();
        expect(tester.takeException(), isNull);
        final cover = tester.getRect(find.byKey(const ValueKey('cover-0')));
        Rect on(Finder what) => tester.getRect(find.descendant(of: find.byType(NowPlaying), matching: what));
        final times = on(find.text('1:04')), play = tester.getRect(find.ancestor(of: find.descendant(of: find.byType(NowPlaying), matching: find.byIcon(LucideIcons.pause)), matching: find.byType(Container)).first), queue = on(find.byIcon(LucideIcons.listMusic));
        final head = tester.getRect(find.byTooltip('Close'));
        expect(cover.top - head.bottom, lessThan(30), reason: 'no empty room over the picture ($high)');
        final under = queue.top - play.bottom, over = play.top - times.bottom;
        expect(under, greaterThan(high < 700 ? 8 : 26), reason: 'room between the play button and the row under it ($high)');
        expect(under, closeTo(over, 16), reason: 'the same above and below it ($high)');
      }
    });

    testWidgets('a swipe on the page goes to the next song and to the one before, at once', (tester) async {
      await open(tester);
      await tester.tap(find.text('Harbour'));
      await tester.pumpAndSettle();
      final page = find.byType(NowPlaying), middle = tester.getCenter(find.byKey(const ValueKey('cover-0')));
      await tester.flingFrom(middle, const Offset(-200, 0), 900);
      await tester.pumpAndSettle();
      expect(music.asked, ['skip 1']);
      expect(find.descendant(of: page, matching: find.text('Summer Evening')), findsOneWidget);
      // More than three seconds into it, where the button would begin the same one again.
      await tester.flingFrom(middle, const Offset(200, 0), 900);
      await tester.pumpAndSettle();
      expect(music.asked, ['skip 1', 'skip -1']);
      expect(find.descendant(of: page, matching: find.text('Harbour')), findsOneWidget);
      // A thumb goes in a bow: mostly sideways is sideways, and the page does not come down.
      final finger = await tester.startGesture(middle);
      for (var i = 0; i < 10; i++) {
        await finger.moveBy(Offset(-14, 6.0 + i));
        await tester.pump(const Duration(milliseconds: 16));
      }
      expect(tester.getTopLeft(find.byTooltip('Close')).dy, lessThan(20));
      await tester.pump(const Duration(milliseconds: 200));
      await finger.up();
      await tester.pumpAndSettle();
      expect(page, findsOneWidget);
      expect(music.asked, ['skip 1', 'skip -1', 'skip 1']);
    });

    testWidgets('a short swipe comes back, and so does one past the first song', (tester) async {
      await open(tester);
      await tester.tap(find.text('Harbour'));
      await tester.pumpAndSettle();
      final cover = find.byKey(const ValueKey('cover-0')), middle = tester.getCenter(cover);
      for (final by in [-30.0, 260.0]) {
        await tester.timedDragFrom(middle, Offset(by, 0), const Duration(milliseconds: 700));
        await tester.pumpAndSettle();
        expect(tester.getCenter(cover).dx, closeTo(middle.dx, .5));
      }
      expect(music.asked, isEmpty);
    });

    testWidgets('the line of the song is still drawn along, not the page', (tester) async {
      await open(tester);
      await tester.tap(find.text('Harbour'));
      await tester.pumpAndSettle();
      await tester.dragFrom(tester.getCenter(find.byType(SeekBar)), const Offset(-120, 0));
      await tester.pumpAndSettle();
      expect(music.asked.where((a) => a.startsWith('skip')), isEmpty);
      expect(music.asked, contains('seek'));
      await tester.pump(const Duration(seconds: 3)); // the bar waits for the player to get there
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

    Future<void> openQueue(WidgetTester tester) async {
      await open(tester);
      await tester.tap(find.byType(MiniPlayer));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Queue'));
      await tester.pumpAndSettle();
    }

    // The owner, 2026-12-24: a handle before each song, and the order changes as it is drawn.
    testWidgets('the queue: a song is drawn to another place by its handle', (tester) async {
      await openQueue(tester);
      double y(String text) => tester.getCenter(find.text(text).last).dy;
      final was = [y('Harbour'), y('Summer Evening'), y('Long Road')];
      final finger = await tester.startGesture(tester.getCenter(find.byKey(const ValueKey('queue-grip-c'))));
      await tester.pump();
      await finger.moveBy(const Offset(0, 30));
      await tester.pump(const Duration(milliseconds: 200));
      await finger.moveBy(const Offset(0, 90));
      await tester.pumpAndSettle();
      expect(y('Summer Evening'), was[0], reason: 'the others make room at once');
      expect(y('Long Road'), was[1]);
      expect(music.asked, isEmpty, reason: 'not before it is let go');
      await finger.up();
      await tester.pumpAndSettle();
      expect(music.asked, ['move 0 2']);
      expect([for (final s in music.queue) s.id], ['a', 'b', 'c', 'd']);
      expect(y('Harbour'), was[2]);
      expect(tester.takeException(), isNull);
      // Up again, past the top.
      final again = await tester.startGesture(tester.getCenter(find.byKey(const ValueKey('queue-grip-c'))));
      await again.moveBy(const Offset(0, -400));
      await tester.pump(const Duration(milliseconds: 50));
      await again.up();
      await tester.pumpAndSettle();
      expect(music.asked.last, 'move 2 0');
      expect(find.byType(QueuePanel), findsOneWidget, reason: 'the panel is not drawn down by it');
    });

    testWidgets('the queue: near an edge the list goes on by itself, faster the nearer the finger is', (tester) async {
      songs = [for (var i = 0; i < 400; i++) _song('s$i', title: 'Song $i')];
      await openQueue(tester);
      final list = find.descendant(of: find.byType(QueuePanel), matching: find.byType(ListView)), box = tester.getRect(list);
      double offset() => tester.widget<ListView>(list).controller!.offset;
      Future<double> held(double fromEdge) async {
        final finger = await tester.startGesture(tester.getCenter(find.byKey(const ValueKey('queue-grip-s3'))));
        await finger.moveTo(Offset(box.left + 20, box.bottom - fromEdge));
        for (var i = 0; i < 30; i++) {
          await tester.pump(const Duration(milliseconds: 16));
        }
        final went = offset();
        await finger.up();
        await tester.pumpAndSettle();
        final to = int.parse(music.asked.last.split(' ').last);
        expect(((to * 58 - went) - (box.height - fromEdge - 29)).abs(), lessThan(60), reason: 'let go under the finger');
        await music.move(to, 3);
        tester.widget<ListView>(list).controller!.jumpTo(0);
        await tester.pumpAndSettle();
        return went;
      }

      final slow = await held(70), fast = await held(2);
      expect(slow, inExclusiveRange(20, 700));
      expect(fast, greaterThan(slow * 3));
      expect(fast, greaterThan(1400));
    });

    testWidgets('sleep: a time of one\'s own, in minutes or hours, by the bar or written', (tester) async {
      await open(tester);
      await tester.tap(find.text('Harbour'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Sleep'));
      await tester.pumpAndSettle();
      expect(find.text('90 minutes'), findsNothing);
      final field = find.byKey(const ValueKey('sleep-own')), start = find.byKey(const ValueKey('sleep-start'));
      await tester.ensureVisible(start);
      await tester.enterText(field, '80');
      await tester.pumpAndSettle();
      expect(find.text('Stop after 1 h 20 min'), findsOneWidget);
      // Hours: the same time, said in hours; a comma is as good as a point.
      await tester.tap(find.text('hours'));
      await tester.pumpAndSettle();
      expect(tester.widget<TextField>(field).controller!.text, anyOf('1.33', '1.3'));
      await tester.enterText(field, '2,5');
      await tester.pumpAndSettle();
      expect(find.text('Stop after 2 h 30 min'), findsOneWidget);
      await tester.enterText(field, '');
      await tester.pumpAndSettle();
      expect(tester.widget<FilledButton>(start).onPressed, isNull);
      // The bar: its middle is an hour and a half, and the field says it.
      await tester.tap(find.text('minutes'));
      await tester.pumpAndSettle();
      await tester.tapAt(tester.getCenter(find.byKey(const ValueKey('sleep-bar'))));
      await tester.pumpAndSettle();
      expect(tester.widget<TextField>(field).controller!.text, '90');
      await tester.enterText(field, '20');
      await tester.pumpAndSettle();
      await tester.ensureVisible(start);
      await tester.tap(start);
      await tester.pumpAndSettle();
      expect(find.text('20 min'), findsOneWidget);
      await tester.pump(const Duration(minutes: 20, seconds: 15));
      expect(music.asked, ['pause']);
      await tester.pumpAndSettle();
      // Chosen again: the time of last time stands there.
      await tester.tap(find.text('Sleep'));
      await tester.pumpAndSettle();
      expect(tester.widget<TextField>(field).controller!.text, '20');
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

  group('the order of the queue', () {
    test('mixed songs keep the order they are given, once', () {
      final order = QueueOrder()..insert(0, 4);
      order.next = [2, 0, 3, 1];
      order.shuffle(initialIndex: 0);
      expect(order.indices, [2, 0, 3, 1]);
      order.removeRange(0, 1);
      expect(order.indices, [1, 2, 0]);
      order.shuffle(initialIndex: 2);
      expect(order.indices.first, 2, reason: 'mixed anew, from the one that plays');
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
