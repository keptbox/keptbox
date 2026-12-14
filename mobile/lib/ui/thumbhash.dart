import 'dart:convert';
import 'dart:math';
import 'dart:typed_data';

import 'package:flutter/widgets.dart';

/// Draws a ThumbHash (Evan Wallace's format, MIT; the server leaves out alpha): the colours and rough shape
/// of a picture from about 20 bytes, here at once, with nothing asked of the network.
class ThumbhashPixels {
  ThumbhashPixels(this.width, this.height, this.rgb);
  final int width, height;
  final Uint8List rgb; // three bytes a pixel, top row first
}

ThumbhashPixels decodeThumbhash(List<int> hash) {
  final h24 = hash[0] | hash[1] << 8 | hash[2] << 16, h16 = hash[3] | hash[4] << 8;
  final lDc = (h24 & 63) / 63, pDc = ((h24 >> 6) & 63) / 31.5 - 1, qDc = ((h24 >> 12) & 63) / 31.5 - 1;
  final lScale = ((h24 >> 18) & 31) / 31, pScale = ((h16 >> 3) & 63) / 63, qScale = ((h16 >> 9) & 63) / 63;
  final landscape = (h16 >> 15) != 0;
  final shorter = h16 & 7;
  final lx = max(3, landscape ? 7 : shorter), ly = max(3, landscape ? shorter : 7);
  var at = 0;
  List<double> channel(int nx, int ny, double scale) {
    final ac = <double>[];
    for (var cy = 0; cy < ny; cy++) {
      for (var cx = cy > 0 ? 0 : 1; cx * ny < nx * (ny - cy); cx++) {
        final byte = 5 + (at >> 1);
        final v = byte < hash.length ? (hash[byte] >> ((at & 1) * 4)) & 15 : 0;
        at++;
        ac.add((v / 7.5 - 1) * scale);
      }
    }
    return ac;
  }

  final lAc = channel(lx, ly, lScale), pAc = channel(3, 3, pScale * 1.25), qAc = channel(3, 3, qScale * 1.25);
  final ratio = (landscape ? 7 : max(1, shorter)) / (landscape ? max(1, shorter) : 7);
  final w = landscape ? 32 : max(1, (32 * ratio).round()), h = landscape ? max(1, (32 / ratio).round()) : 32;
  final rgb = Uint8List(w * h * 3);
  final fx = List<double>.filled(max(lx, 3), 0), fy = List<double>.filled(max(ly, 3), 0);
  int byte(double f) => (f.clamp(0.0, 1.0) * 255).round();
  var i = 0;
  for (var y = 0; y < h; y++) {
    for (var x = 0; x < w; x++) {
      var l = lDc, p = pDc, q = qDc;
      for (var cx = 0; cx < fx.length; cx++) {
        fx[cx] = cos(pi / w * (x + .5) * cx);
      }
      for (var cy = 0; cy < fy.length; cy++) {
        fy[cy] = cos(pi / h * (y + .5) * cy);
      }
      var j = 0;
      for (var cy = 0; cy < ly; cy++) {
        final f2 = fy[cy] * 2;
        for (var cx = cy > 0 ? 0 : 1; cx * ly < lx * (ly - cy); cx++, j++) {
          l += lAc[j] * fx[cx] * f2;
        }
      }
      j = 0;
      for (var cy = 0; cy < 3; cy++) {
        final f2 = fy[cy] * 2;
        for (var cx = cy > 0 ? 0 : 1; cx < 3 - cy; cx++, j++) {
          p += pAc[j] * fx[cx] * f2;
          q += qAc[j] * fx[cx] * f2;
        }
      }
      final b = l - 2 / 3 * p, r = (3 * l - b + q) / 2, g = r - q;
      rgb[i++] = byte(r);
      rgb[i++] = byte(g);
      rgb[i++] = byte(b);
    }
  }
  return ThumbhashPixels(w, h, rgb);
}

/// As a BMP, which any image widget can show.
Uint8List thumbhashBmp(ThumbhashPixels p) {
  final row = (p.width * 3 + 3) & ~3, size = 54 + row * p.height;
  final out = Uint8List(size), d = ByteData.sublistView(out);
  out[0] = 0x42;
  out[1] = 0x4d;
  d.setUint32(2, size, Endian.little);
  d.setUint32(10, 54, Endian.little);
  d.setUint32(14, 40, Endian.little);
  d.setInt32(18, p.width, Endian.little);
  d.setInt32(22, -p.height, Endian.little); // top row first
  d.setUint16(26, 1, Endian.little);
  d.setUint16(28, 24, Endian.little);
  d.setUint32(34, row * p.height, Endian.little);
  for (var y = 0; y < p.height; y++) {
    for (var x = 0; x < p.width; x++) {
      final from = (x + y * p.width) * 3, to = 54 + y * row + x * 3;
      out[to] = p.rgb[from + 2];
      out[to + 1] = p.rgb[from + 1];
      out[to + 2] = p.rgb[from];
    }
  }
  return out;
}

final _drawn = <String, MemoryImage>{};

/// The picture of a hash, kept for the ones in sight. Null when there is nothing to draw.
ImageProvider? thumbhashImage(String? hash) {
  if (hash == null || hash.isEmpty) return null;
  final had = _drawn.remove(hash);
  if (had != null) return _drawn[hash] = had; // last used goes last
  try {
    final bytes = base64.decode(hash);
    if (bytes.length < 6) return null;
    if (_drawn.length >= 800) _drawn.remove(_drawn.keys.first);
    return _drawn[hash] = MemoryImage(thumbhashBmp(decodeThumbhash(bytes)));
  } on FormatException {
    return null;
  } on RangeError {
    return null;
  }
}
