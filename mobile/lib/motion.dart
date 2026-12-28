import 'dart:convert' show latin1;
import 'dart:io';
import 'dart:math' as math;
import 'dart:typed_data';

import 'package:path_provider/path_provider.dart';

/// The film inside a motion photo that lies on this phone (ADR 0066), found as the server finds it (drive/motion.go):
/// behind a JPEG's picture, told in its XMP or in the list Samsung keeps at the end, or in a box of a HEIC's own.
/// Nothing the file says is believed before a film stands there. Null when the photo is only a photo.
Future<(int at, int length)?> findMotion(File photo) async {
  final f = await photo.open();
  try {
    final size = await f.length();
    Future<Uint8List> read(int at, int n) async {
      await f.setPosition(at);
      return f.read(n);
    }

    Future<bool> isFilm(int at, int length) async {
      if (at <= 0 || length < 256 || at > size - length) return false;
      final b = await read(at, 8);
      return b.length == 8 && _is(b, 4, 'ftyp') && ByteData.sublistView(b).getUint32(0) <= length;
    }

    final start = await read(0, 12);
    if (start.length < 12) return null;
    if (start[0] == 0xff && start[1] == 0xd8) {
      for (final (fromEnd, length) in _xmpFilms(latin1.decode(await read(0, math.min(size, 1 << 20))))) {
        if (await isFilm(size - fromEnd, length)) return (size - fromEnd, length);
      }
      if (await _samsungFilm(read, size) case (final at, final length)? when await isFilm(at, length)) return (at, length);
    } else if (_is(start, 4, 'ftyp')) {
      if (await _boxedFilm(read, size) case (final at, final length)? when await isFilm(at, length)) return (at, length);
    }
    return null;
  } finally {
    await f.close();
  }
}

typedef _Read = Future<Uint8List> Function(int at, int n);

bool _is(Uint8List b, int at, String word) {
  if (at + word.length > b.length) return false;
  for (var i = 0; i < word.length; i++) {
    if (b[at + i] != word.codeUnitAt(i)) return false;
  }
  return true;
}

final _micro = RegExp(r'MicroVideoOffset(?:="|>)(\d{1,12})');
final _item = RegExp(r'<[A-Za-z]*:?Item\b[^<>]*>'); // never over the next <, so that each part is read once
final _length = RegExp(r'Length="(\d{1,12})"');
final _padding = RegExp(r'Padding="(\d{1,12})"');

// How far from the end each film the XMP names begins, and its length.
List<(int, int)> _xmpFilms(String head) {
  int number(RegExp what, String s) => int.parse(what.firstMatch(s)?.group(1) ?? '0');
  final out = <(int, int)>[];
  var after = 0; // what lies behind the film
  for (final m in _item.allMatches(head).take(64).toList().reversed) {
    final item = m.group(0)!, length = number(_length, item), padding = number(_padding, item);
    if (item.contains('Semantic="MotionPhoto"')) {
      out.add((after + padding + length, length));
      break;
    }
    after += length + padding;
  }
  final n = number(_micro, head);
  if (n > 0) out.add((n, n));
  return out;
}

Future<(int, int)?> _samsungFilm(_Read read, int size) async {
  final n = math.min(size, 1 << 16), tail = await read(size - n, n), b = ByteData.sublistView(tail);
  if (tail.length < 20 || tail.length != n || !_is(tail, n - 4, 'SEFT')) return null;
  final list = b.getUint32(n - 8, Endian.little), from = n - 8 - list;
  if (list < 12 || from < 0 || !_is(tail, from, 'SEFH')) return null;
  const name = 'MotionPhoto_Data', head = 8 + name.length;
  final start = size - n + from, count = b.getUint32(from + 8, Endian.little);
  for (var i = 0; i < count && 12 + (i + 1) * 12 <= list; i++) {
    final e = from + 12 + i * 12, back = b.getUint32(e + 4, Endian.little), long = b.getUint32(e + 8, Endian.little);
    if (back > start || long <= head) continue;
    if (_is(await read(start - back, head), 8, name)) return (start - back + head, long - head);
  }
  return null;
}

Future<(int, int)?> _boxedFilm(_Read read, int size) async {
  var at = 0;
  for (var i = 0; i < 64 && at + 8 <= size; i++) {
    final raw = await read(at, 16), b = ByteData.sublistView(raw);
    if (raw.length < 8) return null;
    var long = b.getUint32(0), head = 8;
    if (long == 0) long = size - at;
    if (long == 1) {
      if (raw.length < 16) return null;
      long = b.getInt64(8);
      head = 16;
    }
    if (long < head || long > size - at) return null;
    if (_is(raw, 4, 'mpvd')) return (at + head, long - head);
    at += long;
  }
  return null;
}

/// A film that has to be a file of its own to be played, taken out of the photo for as long as it plays.
Future<File> takeMotion(File photo, (int at, int length) film, {Directory? into}) async {
  final dir = Directory('${(into ?? await getTemporaryDirectory()).path}/motion');
  await dir.create(recursive: true);
  final out = File('${dir.path}/${DateTime.now().microsecondsSinceEpoch}.mp4');
  final to = out.openWrite();
  await to.addStream(photo.openRead(film.$1, film.$1 + film.$2));
  await to.close();
  return out;
}
