import 'dart:math';
import 'dart:typed_data';

import 'package:flutter/painting.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/audio.dart';
import 'package:keptbox/song_plays.dart';
import 'package:keptbox/songs.dart';
import 'package:keptbox/ui/cover_colours.dart';
import 'package:shared_preferences/shared_preferences.dart';

// What is played on this phone, the mix made of it, and the colours of a cover.

Node _song(String id, {String artist = '', String album = ''}) => Node.fromJson({
      'id': id,
      'name': '$id.mp3',
      'kind': 'file',
      'size': 10,
      'mime': 'audio/mpeg',
      'rev': 1,
      'mtime': 1,
      'parent_id': 'f',
      'song': {'title': id, 'artist': artist, 'album': album},
    });

class _Player extends Music {
  bool on = false;
  Node? now;
  @override
  bool get playing => on;
  @override
  Node? get shown => now;
  @override
  Duration? get length => const Duration(minutes: 4);
  void set(Node? song, {bool playing = true}) {
    now = song;
    on = playing;
    notifyListeners();
  }
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  setUp(() => SharedPreferences.setMockInitialValues({}));

  testWidgets('a song counts once it was heard for half a minute, and once for each time it is put on', (time) async {
    final music = _Player(), plays = SongPlays()..follow(music), a = _song('a'), b = _song('b');
    music.set(a);
    await time.pump(const Duration(seconds: 20));
    expect(plays.of(a), 0);
    music.set(b); // passed over
    await time.pump(const Duration(seconds: 31));
    expect((plays.of(a), plays.of(b)), (0, 1));
    await time.pump(const Duration(minutes: 3));
    expect(plays.of(b), 1);
    music.set(a);
    await time.pump(const Duration(seconds: 25));
    music.set(a, playing: false);
    await time.pump(const Duration(minutes: 5));
    expect(plays.of(a), 0, reason: 'a pause is not listening');
    music.set(a);
    await time.pump(const Duration(seconds: 31));
    expect(plays.of(a), 1);
  });

  test('it is still known the next time, and a very long list does not grow for ever', () async {
    final plays = SongPlays();
    for (var i = 0; i < SongPlays.most + 5; i++) {
      await plays.count(_song('s$i'), at: DateTime.fromMillisecondsSinceEpoch(1000 + i));
    }
    final again = SongPlays();
    await again.load();
    expect(again.of(_song('s0')), 0, reason: 'the one longest ago made room');
    expect(again.of(_song('s${SongPlays.most}')), 1);
    await again.forget();
    final after = SongPlays();
    await after.load();
    expect(after.any, isFalse);
  });

  group('the mix', () {
    int none(Node _) => 0;

    test('whoever is played much comes more, yet not alone', () {
      final songs = [for (var i = 0; i < 2000; i++) _song('s$i', artist: 'Artist ${i % 40}')];
      final made = SongPlays.mix(songs, of: (s) => s.songArtist == 'Artist 7' ? 5 : 0, last: none, loved: (_) => false, dice: Random(1));
      final by = <String, int>{};
      for (final s in made) {
        by[s.songArtist] = (by[s.songArtist] ?? 0) + 1;
      }
      expect(made.length, 50);
      expect(made.map((s) => s.id).toSet().length, 50, reason: 'none twice');
      expect(by['Artist 7'], greaterThanOrEqualTo(4));
      expect(by.values.reduce(max), lessThanOrEqualTo(6));
      expect(by.length, greaterThan(10));
    });

    test('from one song: its artist much, others too', () {
      final songs = [for (var i = 0; i < 2000; i++) _song('s$i', artist: 'Artist ${i % 40}')];
      final made = SongPlays.mix(songs, of: none, last: none, loved: (_) => false, dice: Random(1), like: songs[7]);
      final same = made.where((s) => s.songArtist == 'Artist 7').length;
      expect(same, inInclusiveRange(15, 25));
      expect(made.any((s) => s.id == 's7'), isFalse);
    });

    test('stays the same until Monday, and a song that is gone is left out', () async {
      final songs = [for (var i = 0; i < 500; i++) _song('s$i', artist: 'Artist ${i % 40}')], plays = SongPlays();
      final monday = DateTime(2026, 12, 21), sunday = DateTime(2026, 12, 27, 23), next = DateTime(2026, 12, 28);
      final made = await plays.week(songs, (_) => false, now: monday);
      expect((await SongPlays().week(songs, (_) => false, now: sunday)).map((s) => s.id), made.map((s) => s.id));
      final fewer = await SongPlays().week([for (final s in songs) if (s.id != made.first.id) s], (_) => false, now: sunday);
      expect(fewer.map((s) => s.id), made.skip(1).map((s) => s.id));
      expect((await plays.week(songs, (_) => false, now: next)).map((s) => s.id), isNot(made.map((s) => s.id)));
    });

    test('a hundred thousand songs take no time', () {
      final songs = [for (var i = 0; i < 100000; i++) _song('s$i', artist: 'Artist ${i % 900}')];
      final watch = Stopwatch()..start();
      expect(SongPlays.mix(songs, of: none, last: none, loved: (_) => false, dice: Random(1)).length, 50);
      // ignore: avoid_print
      print('mix of 100000: ${watch.elapsedMilliseconds} ms');
      expect(watch.elapsed, lessThan(const Duration(seconds: 2)));
    });
  });

  group('the colours of a cover', () {
    Uint8List pixels(List<(Color, int)> parts) => Uint8List.fromList([
          for (final (c, n) in parts)
            for (var i = 0; i < n; i++) ...[(c.r * 255).round(), (c.g * 255).round(), (c.b * 255).round(), 255],
        ]);
    double hue(Color c) => HSLColor.fromColor(c).hue;

    test('the most there is, and the next that is another; never glaring', () {
      final (a, b) = coloursOf(pixels([(const Color(0xFF0000FF), 500), (const Color(0xFFFF0000), 300), (const Color(0xFF101010), 224)]))!;
      expect(hue(a), closeTo(240, 3));
      expect(hue(b) % 360, anyOf(closeTo(0, 3), closeTo(360, 3)));
      for (final c in [a, b]) {
        expect(HSLColor.fromColor(c).saturation, lessThanOrEqualTo(.7));
      }
    });

    test('one colour gives two shades; a grey picture gives none', () {
      final (a, b) = coloursOf(pixels([(const Color(0xFF2E8B57), 1024)]))!;
      expect(hue(a), closeTo(hue(b), 3));
      expect(a, isNot(b));
      expect(coloursOf(pixels([(const Color(0xFF808080), 1000), (const Color(0xFFFFFFFF), 24)])), isNull);
    });
  });
}
