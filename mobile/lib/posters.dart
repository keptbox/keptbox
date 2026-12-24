import 'dart:math';
import 'dart:io';
import 'dart:ui' as ui show ImmutableBuffer, TargetImageSize, instantiateImageCodec, instantiateImageCodecWithSize;
import 'dart:ui' show ImageByteFormat;

import 'package:flutter/foundation.dart';
import 'package:path_provider/path_provider.dart';
import 'package:pdfrx/pdfrx.dart';

import 'api.dart';
import 'camera_backup.dart' show unreadThere;
import 'share_in.dart' show platform;
import 'ui/widgets.dart' show Kind, kindOf;

/// The server cannot read a video, a PDF or an iPhone's photo, so whoever can gives it a picture, as the web app does.
/// Android takes a frame without fetching the whole file. One at a time: a grid of videos must not fill the
/// connection. A video that gives no frame is not asked for again until the app is next opened.
class Posters {
  Posters({this.frame = _frame});
  static final instance = Posters();

  final Future<Uint8List?> Function(Api api, Node node) frame;

  /// Goes up when a picture arrived, so that what shows the video can look again.
  final made = ValueNotifier(0);
  final _asked = <String>{};
  final _waiting = <(Api, Node)>[];
  bool _busy = false;

  static Future<Uint8List?> _frame(Api api, Node node) => node.mime == 'application/pdf' || node.name.toLowerCase().endsWith('.pdf') ? _firstPage(api, node) : unreadThere(node.name) ? _photo(api, node) : _videoFrame(api, node);

  // An iPhone's photo that came another way than by the app's backup. It is fetched whole: at home only.
  static Future<Uint8List?> _photo(Api api, Node node) async {
    if (!api.atHome || node.size > 40 << 20) return null;
    final file = File('${(await getTemporaryDirectory()).path}/picture-of-${node.id}');
    try {
      await api.download(node, file);
      final codec = await ui.instantiateImageCodecWithSize(await ui.ImmutableBuffer.fromUint8List(await file.readAsBytes()), getTargetSize: (w, h) {
        final by = max(w, h) / 2048;
        return by <= 1 ? const ui.TargetImageSize() : ui.TargetImageSize(width: (w / by).round(), height: (h / by).round());
      });
      final frame = await codec.getNextFrame();
      final png = await frame.image.toByteData(format: ImageByteFormat.png);
      frame.image.dispose();
      codec.dispose();
      return png == null ? null : await platform.invokeMethod<Uint8List>('toJpeg', {'png': png.buffer.asUint8List()});
    } finally {
      if (await file.exists()) await file.delete();
    }
  }

  // Only what the first page needs is fetched.
  static Future<Uint8List?> _firstPage(Api api, Node node) async {
    await pdfrxFlutterInitialize(); // the viewer does this itself, a document opened by hand does not
    final doc = await PdfDocument.openUri(Uri.parse(api.contentUrl(node)), headers: api.auth);
    try {
      return await _pdfPicture(doc);
    } finally {
      await doc.dispose();
    }
  }

  static Future<Uint8List?> _pdfPicture(PdfDocument doc) async {
    final page = doc.pages.first;
    final scale = 640 / max(page.width, page.height);
    final image = await page.render(fullWidth: page.width * scale, fullHeight: page.height * scale, backgroundColor: 0xffffffff);
    if (image == null) return null;
    try {
      final picture = await image.createImage();
      final png = await picture.toByteData(format: ImageByteFormat.png);
      picture.dispose();
      return png == null ? null : await platform.invokeMethod<Uint8List>('toJpeg', {'png': png.buffer.asUint8List()});
    } finally {
      image.dispose();
    }
  }

  static Future<Uint8List?> _videoFrame(Api api, Node node) => platform.invokeMethod<Uint8List>('videoFrame', {'url': api.contentUrl(node), 'headers': api.auth});

  void want(Api api, Node node) {
    if (!_asked.add('${node.id}-${node.rev}')) return;
    _waiting.add((api, node));
    _work();
  }

  Future<void> _work() async {
    if (_busy) return;
    _busy = true;
    while (_waiting.isNotEmpty) {
      final (api, node) = _waiting.removeAt(0);
      try {
        final picture = await frame(api, node);
        if (picture != null) {
          await api.putThumbnail(node.id, picture, locked: node.locked ? node : null);
          made.value++;
        }
      } catch (e) {
        // It keeps its icon. Someone else's video cannot be given a picture, for one. Whatever it
        // was, the next one must still get its turn.
        debugPrint('No picture of ${node.locked ? 'a locked video' : node.name}: $e');
      }
    }
    _busy = false;
  }
}

/// A small picture of a file on this phone: a photo made smaller, a video's frame, a PDF's first
/// page. Null for anything else, or what cannot be read. For the vault, which seals it.
Future<Uint8List?> pictureOfFile(File f, Node like) async {
  switch (kindOf(like)) {
    case Kind.image:
      final codec = await ui.instantiateImageCodec(await f.readAsBytes(), targetWidth: 512);
      final frame = await codec.getNextFrame();
      final png = await frame.image.toByteData(format: ImageByteFormat.png);
      frame.image.dispose();
      codec.dispose();
      return png == null ? null : platform.invokeMethod<Uint8List>('toJpeg', {'png': png.buffer.asUint8List()});
    case Kind.video:
      return platform.invokeMethod<Uint8List>('videoFrameFile', {'path': f.path});
    case Kind.pdf:
      await pdfrxFlutterInitialize();
      final doc = await PdfDocument.openFile(f.path);
      try {
        return await Posters._pdfPicture(doc);
      } finally {
        await doc.dispose();
      }
    default:
      return null;
  }
}
