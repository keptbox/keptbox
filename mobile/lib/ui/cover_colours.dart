import 'dart:async';
import 'dart:math';
import 'dart:typed_data';
import 'dart:ui' as ui;

import 'package:flutter/material.dart';

import '../api.dart';
import '../songs.dart';
import 'vinyl.dart';
import 'widgets.dart' show thumbnailOf;

/// The two colours of a picture, out of its pixels (red, green, blue, opacity): the one there is most of among those that
/// are colours at all, and the next that is not nearly the same. Null for a grey one. Neither glares: they are kept as
/// lively as a printed sleeve, not a sign (the owner, 2026-12-24).
(Color, Color)? coloursOf(Uint8List rgba) {
  const parts = 24;
  final weight = List.filled(parts, 0.0), hue = List.filled(parts, 0.0), sat = List.filled(parts, 0.0), light = List.filled(parts, 0.0);
  for (var i = 0; i + 3 < rgba.length; i += 4) {
    if (rgba[i + 3] < 128) continue;
    final c = HSLColor.fromColor(Color.fromARGB(255, rgba[i], rgba[i + 1], rgba[i + 2]));
    if (c.saturation < .16 || c.lightness < .1 || c.lightness > .94) continue;
    final at = (c.hue / 360 * parts).floor() % parts, w = c.saturation * (1 - (c.lightness - .5).abs());
    weight[at] += w;
    hue[at] += c.hue * w;
    sat[at] += c.saturation * w;
    light[at] += c.lightness * w;
  }
  final order = [for (var i = 0; i < parts; i++) i]..sort((a, b) => weight[b].compareTo(weight[a]));
  final first = order.first;
  if (weight[first] < rgba.length / 4 * .012) return null;
  Color of(int i, double least, double most) => HSLColor.fromAHSL(1, hue[i] / weight[i], (sat[i] / weight[i]).clamp(.32, .68), (light[i] / weight[i]).clamp(least, most)).toColor();
  final second = order.skip(1).where((i) {
    final far = (i - first).abs();
    return weight[i] > weight[first] * .18 && min(far, parts - far) > 1;
  }).firstOrNull;
  final a = of(first, .56, .7);
  return (a, second != null ? of(second, .42, .58) : HSLColor.fromColor(a).withLightness(.44).toColor());
}

/// The colours a song is shown in: of its picture, once that has been looked at; till then, and without one, its own.
class CoverColours extends ChangeNotifier {
  static final instance = CoverColours();
  final _known = <String, (Color, Color)>{};
  final _looking = <String>{};
  final _failed = <String, DateTime>{};

  static String _key(Node n) => '${n.album ?? ''}/${n.id}/${n.rev}';

  /// [name]: whose colours without a picture, where it is not the song's.
  (Color, Color) of(Api? api, Node? node, {String? name}) {
    final own = songColours(name ?? node?.songTitle ?? '');
    if (api == null || node == null || !(node.song?.cover ?? false)) return own;
    final key = _key(node);
    if (_known[key] case final had?) return had;
    if (DateTime.now().difference(_failed[key] ?? DateTime(2000)).inSeconds > 30 && _looking.add(key)) unawaited(_look(api, node, key, own));
    return own;
  }

  Future<void> _look(Api api, Node node, String key, (Color, Color) own) async {
    ui.Image? picture;
    try {
      picture = await _small(thumbnailOf(api, node, 256));
      final bytes = await picture.toByteData();
      _known[key] = bytes == null ? own : coloursOf(bytes.buffer.asUint8List()) ?? own;
      if (_known.length > 400) _known.remove(_known.keys.first);
      notifyListeners();
    } catch (_) {
      _failed[key] = DateTime.now(); // its own colours do; it is tried again another time
    } finally {
      picture?.dispose();
    }
    _looking.remove(key);
  }

  static Future<ui.Image> _small(ImageProvider picture) {
    final done = Completer<ui.Image>(), stream = (picture is ResizeImage ? picture : ResizeImage(picture, width: 32, height: 32)).resolve(ImageConfiguration.empty);
    late final ImageStreamListener heard;
    heard = ImageStreamListener((info, _) {
      stream.removeListener(heard);
      done.isCompleted ? info.dispose() : done.complete(info.image);
    }, onError: (e, _) {
      stream.removeListener(heard);
      if (!done.isCompleted) done.completeError(e);
    });
    stream.addListener(heard);
    return done.future;
  }
}
