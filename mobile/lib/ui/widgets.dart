import 'dart:async';
import 'dart:io' show File;
import 'dart:math';

import 'package:flutter_cache_manager/flutter_cache_manager.dart';
import 'package:flutter/gestures.dart' show kDoubleTapSlop, kDoubleTapTimeout, kTouchSlop;
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../api.dart';
import '../i18n.dart';
import '../pictures.dart';
import '../posters.dart';
import 'theme.dart';
import 'thumbhash.dart';

final messenger = GlobalKey<ScaffoldMessengerState>();

/// The app's own navigator: for what opens from outside a page, like a tap on a notification.
final navigator = GlobalKey<NavigatorState>();

/// Anything tappable: it gives under the finger, which is what makes an app feel quick.
class Tap extends StatefulWidget {
  const Tap({super.key, required this.child, this.onTap, this.onLongPress, this.scale = .97, this.label});
  final Widget child;
  final VoidCallback? onTap, onLongPress;
  final double scale;
  final String? label;
  @override
  State<Tap> createState() => _TapState();
}

class _TapState extends State<Tap> {
  bool down = false;
  void _set(bool v) {
    if (mounted && down != v) setState(() => down = v);
  }

  @override
  Widget build(BuildContext context) {
    final on = widget.onTap != null || widget.onLongPress != null;
    return Semantics(
      button: on,
      label: widget.label,
      child: GestureDetector(
        behavior: HitTestBehavior.opaque,
        onTapDown: on ? (_) => _set(true) : null,
        onTapUp: on ? (_) => _set(false) : null,
        onTapCancel: on ? () => _set(false) : null,
        onTap: widget.onTap,
        onLongPress: widget.onLongPress == null
            ? null
            : () {
                HapticFeedback.mediumImpact();
                widget.onLongPress!();
              },
        child: AnimatedScale(scale: down ? widget.scale : 1, duration: const Duration(milliseconds: 110), curve: Curves.easeOut, child: widget.child),
      ),
    );
  }
}

/// Pages that settle fast after a swipe (K706): the usual spring took most of a second, and a finger
/// going down the list meanwhile held the page halfway. This one is there in about a quarter of a second.
class QuickPages extends PageScrollPhysics {
  const QuickPages({super.parent});

  @override
  QuickPages applyTo(ScrollPhysics? ancestor) => QuickPages(parent: buildParent(ancestor));

  @override
  SpringDescription get spring => SpringDescription.withDampingRatio(mass: .5, stiffness: 600, ratio: 1.1);
}

/// How a menu opens and goes: the usual one takes 0.3 s, and one waits for it at every file.
const quickMenu = AnimationStyle(duration: Duration(milliseconds: 150), reverseDuration: Duration(milliseconds: 100));

/// Taps answered as the finger leaves, with no waiting whether a second one follows: [onTap] for each
/// first one, [onDoubleTap] for a second soon after, near it. A GestureDetector with both holds every
/// single tap back for 0.3 s, also those on the buttons inside it. Being around what scrolls, it hears a tap
/// while a page still settles too; inside, such a tap is lost. Drags, pinches and presses are not its business.
class QuickTaps extends StatefulWidget {
  const QuickTaps({super.key, this.onTap, this.onDoubleTap, required this.child});
  final VoidCallback? onTap;
  final void Function(Offset at)? onDoubleTap;
  final Widget child;
  @override
  State<QuickTaps> createState() => _QuickTapsState();
}

class _QuickTapsState extends State<QuickTaps> {
  final _down = <int>{};
  Offset? _at, _last; // where this finger went down; where the first tap of a possible pair was
  Timer? _pair;

  void _lift(PointerEvent e) {
    final at = _at;
    _down.remove(e.pointer);
    _at = null;
    if (at == null || e is PointerCancelEvent) return;
    final last = _last;
    _pair?.cancel();
    _last = null;
    if (widget.onDoubleTap != null && last != null && (at - last).distance < kDoubleTapSlop) return widget.onDoubleTap!(at);
    _last = at;
    _pair = Timer(kDoubleTapTimeout, () => _last = null);
    widget.onTap?.call();
  }

  @override
  void dispose() {
    _pair?.cancel();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => Semantics(
        onTap: widget.onTap, // for a screen reader, which sends no fingers
        child: Listener(
          behavior: HitTestBehavior.opaque,
          onPointerDown: (e) {
            _down.add(e.pointer);
            _at = _down.length == 1 ? e.localPosition : null; // two fingers: a pinch
            if (_down.length > 1) _last = null;
          },
          onPointerMove: (e) {
            if (_at case final at? when (e.localPosition - at).distance > kTouchSlop) _at = null; // a drag
          },
          onPointerUp: _lift,
          onPointerCancel: _lift,
          child: widget.child,
        ),
      );
}

/// A picture file no larger than [most] pixels either way. A phone's photo whole is some 50 MB in memory:
/// opened at every swipe it held the swipe up, and pushed the pictures beside it out again.
ImageProvider pictureFile(File file, int most) => ResizeImage(FileImage(file), width: most, height: most, policy: ResizeImagePolicy.fit);

/// A rounded panel.
class Panel extends StatelessWidget {
  const Panel({super.key, required this.child, this.padding = const EdgeInsets.all(18), this.color, this.radius = Gap.radius, this.onTap});
  final Widget child;
  final EdgeInsets padding;
  final Color? color;
  final double radius;
  final VoidCallback? onTap;
  @override
  Widget build(BuildContext context) {
    final box = Container(
      padding: padding,
      decoration: BoxDecoration(color: color ?? context.kb.surface, borderRadius: BorderRadius.circular(radius), border: Border.all(color: context.kb.line.withValues(alpha: .6))),
      child: child,
    );
    return onTap == null ? box : Tap(onTap: onTap, child: box);
  }
}

/// What kind of file something is, for its icon and colour.
enum Kind { folder, image, video, audio, pdf, text, archive, other }

Kind kindOf(Node n) => n.isDir ? Kind.folder : kindOfName(n.name, n.mime ?? '');

Kind kindOfName(String fileName, [String m = '']) {
  final name = fileName.toLowerCase();
  if (m.startsWith('image/') || RegExp(r'\.(jpe?g|png|gif|webp|bmp|heic)$').hasMatch(name)) return Kind.image;
  if (m.startsWith('video/') || RegExp(r'\.(mp4|m4v|webm|mov|mkv)$').hasMatch(name)) return Kind.video;
  if (m.startsWith('audio/') || RegExp(r'\.(mp3|flac|wav|ogg|oga|m4a|aac|opus)$').hasMatch(name)) return Kind.audio;
  if (m == 'application/pdf' || name.endsWith('.pdf')) return Kind.pdf;
  if (RegExp(r'\.(zip|tar|tar\.gz|tgz|7z|rar)$').hasMatch(name)) return Kind.archive;
  if (m.startsWith('text/') || RegExp(r'\.(txt|md|json|csv|log|ya?ml|xml|ini)$').hasMatch(name)) return Kind.text;
  return Kind.other;
}

Color kindColor(Kind k) => switch (k) {
      Kind.folder => const Color(0xFF7F9BD6),
      Kind.image => const Color(0xFF7FB58E),
      Kind.video => const Color(0xFFB08FC7),
      Kind.audio => const Color(0xFFD8A35D),
      Kind.pdf => const Color(0xFFD9806B),
      Kind.text => const Color(0xFF86A6C4),
      Kind.archive => const Color(0xFFC4AC6E),
      Kind.other => const Color(0xFF9298A0),
    };

IconData kindIcon(Kind k) => switch (k) {
      Kind.folder => LucideIcons.folder,
      Kind.image => LucideIcons.image,
      Kind.video => LucideIcons.film,
      Kind.audio => LucideIcons.music,
      Kind.pdf => LucideIcons.fileText,
      Kind.text => LucideIcons.fileText,
      Kind.archive => LucideIcons.archive,
      Kind.other => LucideIcons.file,
    };

/// A finer icon by the file's type, as on the web: an app, a disk image, a font... All from the
/// icon font the app already has, so nothing is added to its size.
final _byExt = <String, (IconData, Color)>{
  'apk': (LucideIcons.smartphone, Color(0xFF7FB58E)), 'aab': (LucideIcons.smartphone, Color(0xFF7FB58E)), 'xapk': (LucideIcons.smartphone, Color(0xFF7FB58E)),
  'ipa': (LucideIcons.smartphone, Color(0xFF9298A0)), 'exe': (LucideIcons.appWindow, Color(0xFF7F9BD6)), 'msi': (LucideIcons.appWindow, Color(0xFF7F9BD6)),
  'appimage': (LucideIcons.appWindow, Color(0xFF7F9BD6)), 'deb': (LucideIcons.package, Color(0xFFC4AC6E)), 'rpm': (LucideIcons.package, Color(0xFFC4AC6E)),
  'dmg': (LucideIcons.package, Color(0xFFC4AC6E)), 'pkg': (LucideIcons.package, Color(0xFFC4AC6E)), 'jar': (LucideIcons.package, Color(0xFFC4AC6E)),
  'iso': (LucideIcons.disc, Color(0xFFB08FC7)), 'img': (LucideIcons.disc, Color(0xFFB08FC7)), 'vhd': (LucideIcons.disc, Color(0xFFB08FC7)), 'vmdk': (LucideIcons.disc, Color(0xFFB08FC7)),
  'ttf': (LucideIcons.type, Color(0xFF86A6C4)), 'otf': (LucideIcons.type, Color(0xFF86A6C4)), 'woff': (LucideIcons.type, Color(0xFF86A6C4)), 'woff2': (LucideIcons.type, Color(0xFF86A6C4)),
  'epub': (LucideIcons.bookOpen, Color(0xFFD8A35D)), 'mobi': (LucideIcons.bookOpen, Color(0xFFD8A35D)), 'azw3': (LucideIcons.bookOpen, Color(0xFFD8A35D)), 'cbz': (LucideIcons.bookOpen, Color(0xFFD8A35D)),
  'doc': (LucideIcons.fileText, Color(0xFF7F9BD6)), 'docx': (LucideIcons.fileText, Color(0xFF7F9BD6)), 'odt': (LucideIcons.fileText, Color(0xFF7F9BD6)),
  'xls': (LucideIcons.fileSpreadsheet, Color(0xFF7FB58E)), 'xlsx': (LucideIcons.fileSpreadsheet, Color(0xFF7FB58E)), 'ods': (LucideIcons.fileSpreadsheet, Color(0xFF7FB58E)), 'csv': (LucideIcons.fileSpreadsheet, Color(0xFF7FB58E)),
  'ppt': (LucideIcons.presentation, Color(0xFFD9806B)), 'pptx': (LucideIcons.presentation, Color(0xFFD9806B)), 'odp': (LucideIcons.presentation, Color(0xFFD9806B)),
  'db': (LucideIcons.database, Color(0xFF9298A0)), 'sqlite': (LucideIcons.database, Color(0xFF9298A0)), 'sql': (LucideIcons.database, Color(0xFF9298A0)),
  'sh': (LucideIcons.squareTerminal, Color(0xFF7FB58E)), 'bat': (LucideIcons.squareTerminal, Color(0xFF7FB58E)), 'ps1': (LucideIcons.squareTerminal, Color(0xFF7FB58E)),
  'bash': (LucideIcons.squareTerminal, Color(0xFF7FB58E)), 'zsh': (LucideIcons.squareTerminal, Color(0xFF7FB58E)), 'cmd': (LucideIcons.squareTerminal, Color(0xFF7FB58E)),
  // Keys, certificates, password safes: a ".key" is a key here, not a Keynote deck (as on the web).
  for (final e in const ['key', 'pem', 'crt', 'cer', 'csr', 'der', 'p12', 'pfx', 'jks', 'keystore', 'pub', 'asc', 'gpg', 'pgp', 'sig', 'kdbx', 'ppk'])
    e: (LucideIcons.fileKey, Color(0xFFC4AC6E)),
  'eml': (LucideIcons.mail, Color(0xFF7F9BD6)), 'msg': (LucideIcons.mail, Color(0xFF7F9BD6)), 'mbox': (LucideIcons.mail, Color(0xFF7F9BD6)),
  'ics': (LucideIcons.calendarDays, Color(0xFFD9806B)), 'vcf': (LucideIcons.contact, Color(0xFF7FB58E)),
  'srt': (LucideIcons.captions, Color(0xFF9298A0)), 'vtt': (LucideIcons.captions, Color(0xFF9298A0)), 'ass': (LucideIcons.captions, Color(0xFF9298A0)),
  'torrent': (LucideIcons.magnet, Color(0xFFB08FC7)),
  'gpx': (LucideIcons.mapPinned, Color(0xFF7FB58E)), 'kml': (LucideIcons.mapPinned, Color(0xFF7FB58E)), 'kmz': (LucideIcons.mapPinned, Color(0xFF7FB58E)), 'geojson': (LucideIcons.mapPinned, Color(0xFF7FB58E)),
  'py': (LucideIcons.fileCode, Color(0xFF86A6C4)), 'js': (LucideIcons.fileCode, Color(0xFF86A6C4)), 'ts': (LucideIcons.fileCode, Color(0xFF86A6C4)), 'go': (LucideIcons.fileCode, Color(0xFF86A6C4)),
  'dart': (LucideIcons.fileCode, Color(0xFF86A6C4)), 'java': (LucideIcons.fileCode, Color(0xFF86A6C4)), 'kt': (LucideIcons.fileCode, Color(0xFF86A6C4)), 'c': (LucideIcons.fileCode, Color(0xFF86A6C4)),
  'cpp': (LucideIcons.fileCode, Color(0xFF86A6C4)), 'rs': (LucideIcons.fileCode, Color(0xFF86A6C4)), 'html': (LucideIcons.fileCode, Color(0xFF86A6C4)), 'css': (LucideIcons.fileCode, Color(0xFF86A6C4)),
  'json': (LucideIcons.fileCode, Color(0xFF86A6C4)), 'xml': (LucideIcons.fileCode, Color(0xFF86A6C4)), 'yaml': (LucideIcons.fileCode, Color(0xFF86A6C4)), 'yml': (LucideIcons.fileCode, Color(0xFF86A6C4)),
};

(IconData, Color) iconOf(Kind kind, [String? name]) {
  if (name != null && kind != Kind.folder) {
    final dot = name.lastIndexOf('.');
    final found = dot < 0 ? null : _byExt[name.substring(dot + 1).toLowerCase()];
    if (found != null) return found;
  }
  return (kindIcon(kind), kindColor(kind));
}

class Glyph extends StatelessWidget {
  const Glyph(this.kind, {super.key, this.size = 44, this.name, this.look});
  final Kind kind;
  final double size;
  final String? name; // for the finer icon of its type
  final FolderLook? look; // drawn so whatever was chosen, for showing the choices
  @override
  Widget build(BuildContext context) {
    final (icon, color) = iconOf(kind, name);
    if (kind == Kind.folder) {
      return ValueListenableBuilder(
        valueListenable: folderLook,
        builder: (context, chosen, _) {
          final shown = look ?? chosen, tint = folderColor(context);
          return Container(width: size, height: size, decoration: folderBox(context, tint, 8, shown), child: Center(child: folderIcon(tint, shown, size * .46)));
        },
      );
    }
    return Container(
      width: size,
      height: size,
      decoration: BoxDecoration(color: context.kb.raised, borderRadius: BorderRadius.circular(8)),
      child: Icon(icon, size: size * .46, color: color),
    );
  }
}

/// A folder's colour: the soft blue it always had with the blue accent, else the chosen accent (K606).
Color folderColor(BuildContext context) => accentChoice.value == Accent.blue ? kindColor(Kind.folder) : context.kb.accent;

/// The box a folder's icon sits in, as chosen on the Style sheet (K606). Filled and shaded folders are
/// the shape itself, with no box round them (K719); a tile in a grid keeps its plain ground.
BoxDecoration folderBox(BuildContext context, Color tint, double radius, FolderLook look, {bool tile = false}) {
  final corner = BorderRadius.circular(radius);
  return switch (look) {
    FolderLook.outline => BoxDecoration(color: context.kb.raised, borderRadius: corner),
    FolderLook.soft => BoxDecoration(color: tint.withValues(alpha: .18), borderRadius: corner),
    FolderLook.filled || FolderLook.gradient || FolderLook.shaded => BoxDecoration(color: tile ? context.kb.raised : null, borderRadius: corner),
  };
}

/// Whether a folder of this look is drawn as the solid shape, larger, with no box (K719).
bool solidFolder(FolderLook look) => look == FolderLook.filled || look == FolderLook.gradient || look == FolderLook.shaded;

/// A folder's icon in the chosen look. [size] is the outline icon's; the solid shape, having no box
/// round it, takes nearly the whole place (twice that, which the box is). Shaded: two tones of the same
/// colour, lighter above, for a little depth (K719).
Widget folderIcon(Color tint, FolderLook look, double size) {
  if (!solidFolder(look)) return Icon(LucideIcons.folder, size: size, color: tint);
  final shape = Icon(Icons.folder_rounded, size: size * 1.9, color: look == FolderLook.filled ? tint : Colors.white);
  if (look == FolderLook.filled) return shape;
  return ShaderMask(
    blendMode: BlendMode.srcIn,
    // One gradient, the gentle one (K910).
    shaderCallback: (r) => LinearGradient(begin: Alignment.topCenter, end: Alignment.bottomCenter, colors: [Color.lerp(tint, Colors.white, .2)!, tint]).createShader(r),
    child: shape,
  );
}

final _forgotten = <String>{};

/// Every picture of a file the caches may hold, gone: one moved into the vault must not stay readable
/// here in the grid's or the viewer's cache (review F6).
Future<void> forgetPictures(Api api, Node node) async {
  for (final size in const [256, 768, 1024, 2048]) {
    try {
      await _forget('thumb-${node.id}-${node.rev}-$size', size);
    } on Object {
      // Not in it, or no cache here.
    }
  }
}

Future<void> _forget(String key, int size) async {
  final line = size >= 2048 ? viewLine : thumbLine;
  line.forget(key);
  PaintingBinding.instance.imageCache.evict(ServerPicture(line, key, () => ('', const {})));
  await (size >= 2048 ? viewCache : thumbCache).removeFile(key);
}

/// What cannot be decoded leaves the cache. A Wi-Fi sign-in page can answer a picture's address with
/// a page and 200, and without this that picture would stay broken for good.
void forgetThumbnail(Api api, Node node, int size) {
  final key = 'thumb-${node.id}-${node.rev}-$size';
  if (!_forgotten.add(key)) return;
  try {
    unawaited(_forget(key, size).catchError((_) {}));
  } on Object {
    // No cache here: nothing to forget.
  }
}

/// The small pictures, of the grids and lists.
final thumbCache = CacheManager(Config('keptbox-thumbs', stalePeriod: const Duration(days: 60), maxNrOfCacheObjects: 6000));

/// The big ones of the viewer apart, and fewer of them: those are what fill a phone.
final viewCache = CacheManager(Config('keptbox-views', stalePeriod: const Duration(days: 30), maxNrOfCacheObjects: 400));

/// A grid wants a screenful at once, and each is small.
final thumbLine = PictureLine.cached(thumbCache, atOnce: 16), viewLine = PictureLine.cached(viewCache, atOnce: 4);

/// Where pictures come from; tests put their own here.
ImageProvider Function(Api api, Node node, int size) thumbnailOf = (api, node, size) => ServerPicture(
      size >= 2048 ? viewLine : thumbLine,
      'thumb-${node.id}-${node.rev}-$size', // the same at home and away
      () => (api.thumbnailUrl(node, size: size), api.auth),
    );

/// The whole picture, its colours until it is there. Not under it: their shape is only nearly the picture's,
/// and they stood out as a blurred strip at two of its edges.
Widget wholePicture(Api api, Node node, int size) {
  final hint = thumbhashImage(node.thumbhash);
  final colours = hint == null ? const SizedBox() : Image(image: hint, fit: BoxFit.contain, gaplessPlayback: true, errorBuilder: (_, _, _) => const SizedBox());
  return Image(
    image: thumbnailOf(api, node, size),
    fit: BoxFit.contain,
    gaplessPlayback: true,
    frameBuilder: (_, child, frame, sync) => sync || frame != null ? child : colours,
    errorBuilder: (_, _, _) => colours,
  );
}

int _aheadRound = 0;

/// Pictures that will be needed soon, the nearest first, in place of those said before. They are fetched
/// after what is on screen, and drawn ready once they are here.
void picturesAhead(BuildContext context, Api api, List<Node> nodes, double width) {
  final round = ++_aheadRound, wanted = [for (final n in nodes) if (hasThumbnail(n)) (thumbnailOf(api, n, gridPixels), gridImage(api, n, context, width))];
  void draw(int i) {
    if (round == _aheadRound && context.mounted) precacheImage(wanted[i].$2, context, onError: (_, _) {}); // the tile says it itself
  }

  if (wanted.any((w) => w.$1 is! ServerPicture)) {
    for (var i = 0; i < wanted.length; i++) {
      draw(i);
    }
    return;
  }
  thumbLine.ahead([for (final w in wanted) w.$1 as ServerPicture], ready: draw);
}

bool hasPicture(Node n) => n.isImage || kindOf(n) == Kind.video;

/// A small picture can be had of these too, but they do not open among the pictures.
bool hasThumbnail(Node n) => hasPicture(n) || kindOf(n) == Kind.pdf;

/// The one size of the grids, whatever the number of columns: changing them fetches nothing. It is the one
/// the server has ready (ADR 0052); any other would have to be made while one looks.
const gridPixels = 768;

/// A tile's picture, decoded no bigger than a tile can use. Wide enough to cover it also when the picture is
/// wider than it is high.
ImageProvider gridImage(Api api, Node node, BuildContext context, double width) {
  final picture = thumbnailOf(api, node, gridPixels);
  final wanted = (width * MediaQuery.devicePixelRatioOf(context) * 1.8).round();
  return wanted > 0 && wanted < gridPixels ? ResizeImage(picture, width: wanted) : picture;
}

/// The size of a picture on the phone itself, sharp on this screen and no bigger than needed.
int previewPixels(double width, double ratio) {
  final pixels = width * ratio;
  return pixels <= 256 ? 256 : (pixels <= 512 ? 512 : 1024);
}

/// A picture of a file from this phone itself, for when the server's cannot be had (no connection): the
/// app sets it to the phone's own photos and videos. None in tests.
Future<Uint8List?> Function(Node node)? phonePicture;

/// The server's picture could not be had: the phone's own, if it has the file, or else [fallback].
class _PhonePreview extends StatefulWidget {
  const _PhonePreview({required this.node, required this.fallback});
  final Node node;
  final Widget fallback;
  static final _made = <String, Future<Uint8List?>>{};
  @override
  State<_PhonePreview> createState() => _PhonePreviewState();
}

class _PhonePreviewState extends State<_PhonePreview> {
  late final Future<Uint8List?>? picture = phonePicture == null
      ? null
      : _PhonePreview._made.putIfAbsent('${widget.node.id}-${widget.node.rev}', () {
          if (_PhonePreview._made.length > 2000) _PhonePreview._made.clear(); // a bound, not a cache to keep
          return phonePicture!(widget.node).catchError((_) => null);
        });

  @override
  Widget build(BuildContext context) => picture == null
      ? widget.fallback
      : FutureBuilder<Uint8List?>(
          future: picture,
          builder: (_, got) => got.data == null ? widget.fallback : Image.memory(got.data!, fit: BoxFit.cover, gaplessPlayback: true, excludeFromSemantics: true),
        );
}

/// A file's picture, or its icon until there is one or when there is none.
class Preview extends StatelessWidget {
  const Preview({super.key, required this.api, required this.node, this.size = 44, this.radius = 8, this.fill = false});
  final Api api;
  final Node node;
  final double size, radius;
  final bool fill; // takes the place it is given, for grids
  @override
  Widget build(BuildContext context) {
    final kind = kindOf(node);
    // In a tile the icon grows with it: a folder fills a good part, as on a desk.
    final tint = kind == Kind.folder ? folderColor(context) : iconOf(kind, node.name).$2;
    final fallback = fill
        ? Container(
            decoration: kind == Kind.folder ? folderBox(context, tint, 0, folderLook.value, tile: true) : BoxDecoration(color: context.kb.raised),
            child: LayoutBuilder(builder: (_, box) {
              final size = (box.biggest.shortestSide * (kind == Kind.folder ? .5 : .36)).clamp(24.0, 84.0);
              return Center(child: kind == Kind.folder ? folderIcon(tint, folderLook.value, size * (solidFolder(folderLook.value) ? .7 : 1)) : Icon(iconOf(kind, node.name).$1, color: tint, size: size));
            }))
        : Glyph(kind, size: size, name: node.name);
    if (!hasThumbnail(node)) return fill ? ClipRRect(borderRadius: BorderRadius.circular(radius), child: fallback) : fallback;
    Widget image(int tries, double width) {
      return Image(
      key: ValueKey(tries),
      image: gridImage(api, node, context, width),
      fit: BoxFit.cover,
      gaplessPlayback: true,
      frameBuilder: (_, child, frame, sync) => sync ? child : AnimatedOpacity(opacity: frame == null ? 0 : 1, duration: const Duration(milliseconds: 220), child: child),
      errorBuilder: (_, _, _) {
        forgetThumbnail(api, node, gridPixels);
        if ((kind == Kind.video || kind == Kind.pdf) && node.trashedAt == null) Posters.instance.want(api, node);
        // Without the server (or before it has made one): the phone's own picture, else the colours
        // under it, else the icon. The icon used to cover the colours, which looked like nothing at all.
        return _PhonePreview(node: node, fallback: thumbhashImage(node.thumbhash) != null ? const SizedBox() : fallback);
      },
    );
    }
    // How wide it is really drawn, for a tile; the pictures are asked for at that sharpness.
    Widget sized(int tries) => fill ? LayoutBuilder(builder: (_, box) => image(tries, box.maxWidth)) : image(tries, size);
    return ClipRRect(
      borderRadius: BorderRadius.circular(radius),
      // Sized here, so that the mark sits on the picture and not on whatever room the parent gives.
      child: SizedBox(
        width: fill ? double.infinity : size,
        height: fill ? double.infinity : size,
        child: Stack(fit: StackFit.expand, children: [
          if (thumbhashImage(node.thumbhash) case final hint?) Image(image: hint, fit: BoxFit.cover, gaplessPlayback: true, excludeFromSemantics: true, errorBuilder: (_, _, _) => const SizedBox()),
          ColoredBox(color: thumbhashImage(node.thumbhash) == null ? context.kb.raised : Colors.transparent, child: kind == Kind.video ? ValueListenableBuilder(valueListenable: Posters.instance.made, builder: (_, tries, _) => sized(tries)) : sized(0)),
          // A tile: top right, out of the way of the picture. A small row picture: in the middle.
          // Five or more to a row leaves no room for the time: the mark alone then.
          if (kind == Kind.video && fill)
            Positioned.fill(child: LayoutBuilder(builder: (_, c) => Align(alignment: Alignment.topRight, child: Padding(padding: const EdgeInsets.all(5), child: VideoMark(node: node, withTime: c.maxWidth >= 84))))),
          if (kind == Kind.video && !fill)
            Center(child: Container(padding: const EdgeInsets.all(4), decoration: const BoxDecoration(color: Colors.black54, shape: BoxShape.circle), child: const Icon(LucideIcons.play, size: 10, color: Colors.white))),
        ]),
      ),
    );
  }
}

/// A count with its thousands apart as the language writes them: 3.120, 3,120, 3 120 (K1702).
String formatCount(int n) {
  final sep = switch (I18n.language) { 'tr' || 'de' || 'es' || 'pt' => '.', 'fr' || 'ru' => '\u202f', _ => ',' };
  final digits = n.abs().toString(), out = StringBuffer(n < 0 ? '-' : '');
  for (var i = 0; i < digits.length; i++) {
    if (i > 0 && (digits.length - i) % 3 == 0) out.write(sep);
    out.write(digits[i]);
  }
  return out.toString();
}

String formatSize(int bytes) {
  if (bytes < 0) return '…'; // a folder's size still being worked out (K902)
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  var n = bytes.toDouble();
  var i = 0;
  while (n >= 1024 && i < units.length - 1) {
    n /= 1024;
    i++;
  }
  return '${i == 0 || n >= 10 ? n.toStringAsFixed(0) : n.toStringAsFixed(1)} ${units[i]}';
}

/// A heading above a part of a screen. With onTap the whole line leads somewhere, and says so.
class Heading extends StatelessWidget {
  const Heading(this.text, {super.key, this.onTap, this.trailing});
  final String text;
  final VoidCallback? onTap;
  final Widget? trailing;
  @override
  Widget build(BuildContext context) => Tap(
        onTap: onTap,
        scale: .99,
        child: Padding(
          padding: const EdgeInsets.fromLTRB(Gap.screen, 24, Gap.screen, 10),
          child: Row(children: [
            // With something at the far end the text takes the room, not half of it.
            if (trailing != null) Expanded(child: Text(text, style: context.type.titleLarge)) else Flexible(child: Text(text, style: context.type.titleLarge)),
            if (onTap != null) Padding(padding: const EdgeInsetsDirectional.only(start: 4), child: Icon(LucideIcons.chevronRight, size: 19, color: context.kb.muted)),
            ?trailing,
          ]),
        ),
      );
}

/// A soft block where something is still coming.
class Skeleton extends StatefulWidget {
  const Skeleton({super.key, this.width, this.height = 16, this.radius = 10});
  final double? width;
  final double height, radius;
  @override
  State<Skeleton> createState() => _SkeletonState();
}

class _SkeletonState extends State<Skeleton> with SingleTickerProviderStateMixin {
  late final pulse = AnimationController(vsync: this, duration: const Duration(milliseconds: 1100))..repeat(reverse: true);
  @override
  void dispose() {
    pulse.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => FadeTransition(
        opacity: Tween(begin: .45, end: 1.0).animate(pulse),
        child: Container(width: widget.width, height: widget.height, decoration: BoxDecoration(color: context.kb.raised, borderRadius: BorderRadius.circular(widget.radius))),
      );
}

/// Progress as a ring, with whatever belongs in it.
class Ring extends StatelessWidget {
  const Ring({super.key, required this.value, this.size = 58, this.width = 5, this.child, this.color});
  final double? value; // null: going on, how far is not known
  final double size, width;
  final Widget? child;
  final Color? color;
  @override
  Widget build(BuildContext context) => SizedBox(
        width: size,
        height: size,
        child: Stack(alignment: Alignment.center, children: [
          if (value == null)
            SizedBox(width: size, height: size, child: CircularProgressIndicator(strokeWidth: width, color: color ?? context.kb.accent, backgroundColor: context.kb.raised, strokeCap: StrokeCap.round))
          else
            TweenAnimationBuilder<double>(
              tween: Tween(end: value!.clamp(0, 1)),
              duration: const Duration(milliseconds: 420),
              curve: Curves.easeOutCubic,
              builder: (_, v, _) => CustomPaint(size: Size.square(size), painter: _RingPainter(v, width, color ?? context.kb.accent, context.kb.raised)),
            ),
          ?child,
        ]),
      );
}

class _RingPainter extends CustomPainter {
  _RingPainter(this.value, this.width, this.color, this.track);
  final double value, width;
  final Color color, track;
  @override
  void paint(Canvas canvas, Size size) {
    final paint = Paint()
      ..style = PaintingStyle.stroke
      ..strokeWidth = width
      ..strokeCap = StrokeCap.round;
    final rect = (Offset.zero & size).deflate(width / 2);
    canvas.drawArc(rect, 0, 2 * pi, false, paint..color = track);
    if (value > 0) canvas.drawArc(rect, -pi / 2, 2 * pi * value, false, paint..color = color);
  }

  @override
  bool shouldRepaint(_RingPainter old) => old.value != value || old.color != color;
}

/// One line of a list of settings or actions.
class Row2 extends StatelessWidget {
  const Row2({super.key, this.icon, this.picture, required this.title, this.subtitle, this.below, this.trailing, this.onTap, this.color, this.chevron = true});
  final IconData? icon;
  final Widget? picture; // in the icon's place, larger: a folder or a preview (K1016)
  final Widget? below; // under the title, in the subtitle's place
  final String title;
  final String? subtitle;
  final Widget? trailing;
  final VoidCallback? onTap;
  final Color? color;
  final bool chevron;
  @override
  Widget build(BuildContext context) {
    final kb = context.kb;
    return Tap(
      onTap: onTap,
      scale: .985,
      child: Padding(
        padding: EdgeInsets.symmetric(horizontal: 16, vertical: picture != null ? 8 : 13),
        child: Row(children: [
          if (picture != null) picture! else Icon(icon, size: 20, color: color ?? kb.muted),
          SizedBox(width: picture != null ? 12 : 15),
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
              Text(title, style: context.type.titleMedium?.copyWith(fontWeight: FontWeight.w500, color: color == kb.danger ? kb.danger : null)),
              if (subtitle != null) Padding(padding: const EdgeInsets.only(top: 2), child: Text(subtitle!, style: context.type.bodySmall)),
              if (below != null) Padding(padding: const EdgeInsets.only(top: 3), child: below),
            ]),
          ),
          if (trailing != null) trailing! else if (onTap != null && chevron) Icon(LucideIcons.chevronRight, size: 18, color: kb.faint),
        ]),
      ),
    );
  }
}

/// A group's name, small, above it: as a phone's own settings are laid out (2026-12-06, the owner).
class GroupHead extends StatelessWidget {
  const GroupHead(this.title, {super.key});
  final String title;
  @override
  Widget build(BuildContext context) => Padding(
        padding: const EdgeInsets.fromLTRB(6, 22, 6, 8),
        child: Text(title, style: context.type.titleSmall?.copyWith(color: context.kb.muted)),
      );
}

/// A group of rows in one panel.
class RowGroup extends StatelessWidget {
  const RowGroup(this.rows, {super.key});
  final List<Widget> rows;
  @override
  Widget build(BuildContext context) => Panel(
        padding: EdgeInsets.zero,
        child: Column(children: [
          for (var i = 0; i < rows.length; i++) ...[
            if (i > 0) Padding(padding: const EdgeInsetsDirectional.only(start: 51), child: Divider(color: context.kb.line.withValues(alpha: .6))),
            rows[i],
          ],
        ]),
      );
}

/// A place for one more of what is above it: a dashed outline instead of a card.
class DashedButton extends StatelessWidget {
  const DashedButton({super.key, required this.icon, required this.label, required this.onTap});
  final IconData icon;
  final String label;
  final VoidCallback onTap;
  @override
  Widget build(BuildContext context) => Tap(
        onTap: onTap,
        scale: .985,
        child: CustomPaint(
          painter: _Dashes(context.kb.line),
          child: SizedBox(
            height: 52,
            child: Row(mainAxisAlignment: MainAxisAlignment.center, children: [
              Icon(icon, size: 18, color: context.kb.accent),
              const SizedBox(width: 10),
              Flexible(child: Text(label, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.titleMedium?.copyWith(color: context.kb.accent))),
            ]),
          ),
        ),
      );
}

class _Dashes extends CustomPainter {
  const _Dashes(this.color);
  final Color color;

  @override
  void paint(Canvas canvas, Size size) {
    final line = Paint()
      ..style = PaintingStyle.stroke
      ..strokeWidth = 1.4
      ..color = color;
    final edge = Path()..addRRect(RRect.fromRectAndRadius((Offset.zero & size).deflate(.7), const Radius.circular(16)));
    for (final part in edge.computeMetrics()) {
      for (var at = 0.0; at < part.length; at += 9) {
        canvas.drawPath(part.extractPath(at, at + 5), line);
      }
    }
  }

  @override
  bool shouldRepaint(_Dashes old) => old.color != color;
}

/// A sheet from the bottom, in the app's look.
Future<T?> showPanel<T>(BuildContext context, WidgetBuilder builder) => showModalBottomSheet<T>(
      context: context,
      isScrollControlled: true,
      useRootNavigator: true,
      backgroundColor: Colors.transparent,
      barrierColor: Colors.black54,
      sheetAnimationStyle: const AnimationStyle(duration: Duration(milliseconds: 180), reverseDuration: Duration(milliseconds: 140)),
      // Never taller than most of the screen (K1749): on a short phone a long panel reached the top, and
      // there was nowhere left to grab it or to tap beside it.
      constraints: BoxConstraints(maxHeight: MediaQuery.sizeOf(context).height * .85),
      // Edge to edge, rounded above (K1015): the gaps at its sides looked loose, and took room from it.
      builder: (c) => SafeArea(
        bottom: false,
        child: Container(
          padding: EdgeInsets.only(bottom: 8 + MediaQuery.viewPaddingOf(c).bottom + MediaQuery.viewInsetsOf(c).bottom),
          decoration: BoxDecoration(color: c.kb.surface, borderRadius: const BorderRadius.vertical(top: Radius.circular(20)), border: Border(top: BorderSide(color: c.kb.line))),
          child: Column(mainAxisSize: MainAxisSize.min, children: [
            // The handle, and room around it the whole width to drag the panel down by: outside whatever
            // scrolls inside, so a drag here is always the panel's.
            SizedBox(
              key: const ValueKey('panel-handle'),
              width: double.infinity,
              height: 26,
              child: Center(child: Container(width: 38, height: 4, decoration: BoxDecoration(color: c.kb.line, borderRadius: BorderRadius.circular(2)))),
            ),
            Flexible(child: builder(c)),
          ]),
        ),
      ),
    );

/// One of the few things done most, at the top of a sheet, side by side (K1015): a round button and its
/// name under it. [primary] is drawn in the accent.
class SheetTopAction extends StatelessWidget {
  const SheetTopAction(this.icon, this.label, this.onTap, {super.key, this.primary = false});
  final IconData icon;
  final String label;
  final VoidCallback onTap;
  final bool primary;
  @override
  Widget build(BuildContext context) => Expanded(
        child: Tap(
          onTap: onTap,
          label: label,
          child: Padding(
            padding: const EdgeInsets.symmetric(vertical: 4),
            child: Column(mainAxisSize: MainAxisSize.min, children: [
              Container(
                width: 50,
                height: 50,
                decoration: BoxDecoration(color: primary ? context.kb.accent : context.kb.raised, shape: BoxShape.circle),
                child: Icon(icon, size: 22, color: primary ? context.kb.onAccent : context.kb.text),
              ),
              const SizedBox(height: 6),
              Text(label, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.labelMedium?.copyWith(color: context.kb.label)),
            ]),
          ),
        ),
      );
}

/// One choice in a sheet.
class SheetItem extends StatelessWidget {
  const SheetItem({super.key, required this.icon, required this.label, required this.onTap, this.danger = false, this.centered = false, this.dense = false});
  final IconData icon;
  final String label;
  final VoidCallback onTap;
  final bool danger;
  final bool centered; // alone at the foot of a sheet, as its last word: in the middle, where a thumb finds it
  final bool dense; // a list under a sheet's main actions: shorter rows, so all of it is in reach
  @override
  Widget build(BuildContext context) {
    final color = danger ? context.kb.danger : context.kb.text;
    return Tap(
      onTap: onTap,
      scale: .985,
      child: Padding(
        padding: EdgeInsets.symmetric(horizontal: 22, vertical: dense ? 12 : 15),
        child: centered
            ? Row(mainAxisAlignment: MainAxisAlignment.center, children: [Icon(icon, size: 21, color: danger ? color : context.kb.icon), const SizedBox(width: 10), Flexible(child: Text(label, style: context.type.bodyLarge?.copyWith(color: color)))])
            : Row(children: [Icon(icon, size: 21, color: danger ? color : context.kb.icon), const SizedBox(width: 16), Expanded(child: Text(label, style: context.type.bodyLarge?.copyWith(color: color)))]),
      ),
    );
  }
}

/// A bar to move through a film or a song. While the finger is on it, it shows the finger, not the
/// player, which lags behind each jump; and it jumps at most every [every], to the latest place, and
/// once more where the finger is let go. Following the player while dragging, and asking it to jump
/// on every move, is what made it shake.
class SeekBar extends StatefulWidget {
  const SeekBar({super.key, required this.position, required this.duration, required this.onSeek, this.label, this.activeColor, this.inactiveColor, this.onDragging, this.every = const Duration(milliseconds: 120)});
  final Duration position, duration;
  final Future<void> Function(Duration) onSeek;
  final String Function(Duration)? label; // shown above the finger while dragging
  final Color? activeColor, inactiveColor;
  final void Function(Duration? at)? onDragging; // where the finger is, null when let go: for a clock beside
  final Duration every;
  @override
  State<SeekBar> createState() => _SeekBarState();
}

class _SeekBarState extends State<SeekBar> {
  double? dragging; // where the finger is, while it is on the bar
  double? landing; // let go there: shown until the player has got there
  DateTime _last = DateTime.fromMillisecondsSinceEpoch(0);
  Timer? _pending;

  @override
  void dispose() {
    _pending?.cancel();
    super.dispose();
  }

  void _seek(double x) {
    _pending?.cancel();
    final wait = widget.every - DateTime.now().difference(_last);
    if (wait <= Duration.zero) {
      _last = DateTime.now();
      widget.onSeek(Duration(milliseconds: x.round()));
    } else {
      _pending = Timer(wait, () => _seek(dragging ?? x));
    }
  }

  @override
  Widget build(BuildContext context) {
    final max = widget.duration.inMilliseconds.toDouble().clamp(1.0, double.infinity);
    final at = widget.position.inMilliseconds.toDouble();
    // Let go: the bar stays where the finger left it until the player is near, so it does not jump back.
    if (landing != null && (at - landing!).abs() < 1500) landing = null;
    final shown = (dragging ?? landing ?? at).clamp(0.0, max);
    return Slider(
      value: shown,
      max: max,
      label: widget.label?.call(Duration(milliseconds: shown.round())),
      activeColor: widget.activeColor,
      inactiveColor: widget.inactiveColor,
      onChangeStart: (x) => setState(() => dragging = x),
      onChanged: (x) {
        setState(() => dragging = x);
        widget.onDragging?.call(Duration(milliseconds: x.round()));
        _seek(x);
      },
      onChangeEnd: (x) async {
        _pending?.cancel();
        setState(() {
          dragging = null;
          landing = x;
        });
        widget.onDragging?.call(null);
        _last = DateTime.now();
        await widget.onSeek(Duration(milliseconds: x.round()));
        Timer(const Duration(seconds: 2), () {
          if (mounted && landing == x) setState(() => landing = null); // never stuck if the player could not get there
        });
      },
    );
  }
}

/// Choices across the width, one of them on: each has an equal share, and a long label goes onto a
/// second line rather than being squeezed.
class Choices<T> extends StatelessWidget {
  const Choices({super.key, required this.options, required this.chosen, required this.onChoose});
  final List<(T, String)> options;
  final T chosen;
  final void Function(T) onChoose;
  @override
  Widget build(BuildContext context) {
    final kb = context.kb;
    return Container(
      decoration: BoxDecoration(borderRadius: BorderRadius.circular(10), border: Border.all(color: kb.line)),
      clipBehavior: Clip.antiAlias,
      child: IntrinsicHeight(
        child: Row(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          for (final (i, (value, label)) in options.indexed) ...[
            if (i > 0) VerticalDivider(width: 1, thickness: 1, color: kb.line),
            Expanded(
              child: Semantics(
                button: true,
                selected: value == chosen,
                child: Material(
                  color: value == chosen ? kb.accentSoft : Colors.transparent,
                  child: InkWell(
                    onTap: () => onChoose(value),
                    child: Container(
                      constraints: const BoxConstraints(minHeight: 42),
                      padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 6),
                      alignment: Alignment.center,
                      child: Text(label, textAlign: TextAlign.center, maxLines: 2, overflow: TextOverflow.ellipsis, style: context.type.labelLarge?.copyWith(color: value == chosen ? kb.text : kb.muted)),
                    ),
                  ),
                ),
              ),
            ),
          ],
        ]),
      ),
    );
  }
}

/// Asks for a line of text.
Future<String?> askText(BuildContext context, {required String title, String? body, required String label, required String confirm, String value = '', bool secret = false, bool number = false, bool private = false}) {
  final field = TextEditingController(text: value);
  var hidden = secret;
  return showDialog<String>(
    context: context,
    builder: (c) => StatefulBuilder(
      builder: (c, set) => AlertDialog(
        title: Text(title),
        content: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.start, children: [
          if (body != null) Padding(padding: const EdgeInsets.only(bottom: 10), child: Text(body, style: c.type.bodySmall)),
          TextField(
          controller: field,
          autofocus: true,
          obscureText: hidden,
          keyboardType: number ? TextInputType.number : null,
          autofillHints: secret ? const [AutofillHints.password] : null,
          // [private]: a name from the vault. The keyboard would learn it, and offer it elsewhere.
          autocorrect: !secret && !private,
          enableSuggestions: !secret && !private,
          enableIMEPersonalizedLearning: !secret && !private,
          decoration: InputDecoration(
            labelText: label,
            suffixIcon: !secret ? null : IconButton(tooltip: t(hidden ? 'Show what you typed' : 'Hide what you typed'), icon: Icon(hidden ? LucideIcons.eye : LucideIcons.eyeOff, size: 20), onPressed: () => set(() => hidden = !hidden)),
          ),
          onSubmitted: (v) => Navigator.pop(c, secret ? v : v.trim()),
        ),
        ]),
        actions: [
          TextButton(onPressed: () => Navigator.pop(c), child: Text(t('Cancel'))),
          TextButton(onPressed: () => Navigator.pop(c, secret ? field.text : field.text.trim()), child: Text(confirm)),
        ],
      ),
    ),
  ).whenComplete(() => Timer(const Duration(milliseconds: 400), field.dispose));
}

Future<bool> askSure(BuildContext context, {required String title, String? body, required String confirm, bool danger = false}) async =>
    await showDialog<bool>(
      context: context,
      builder: (c) => AlertDialog(
        title: Text(title),
        content: body == null ? null : Text(body),
        actions: [
          TextButton(onPressed: () => Navigator.pop(c, false), child: Text(t('Cancel'))),
          TextButton(style: danger ? TextButton.styleFrom(foregroundColor: c.kb.danger) : null, onPressed: () => Navigator.pop(c, true), child: Text(confirm)),
        ],
      ),
    ) ??
    false;

/// Nothing here: an icon and a line, in the middle of the page.
class Empty extends StatelessWidget {
  const Empty({super.key, required this.icon, required this.title, this.body});
  final IconData icon;
  final String title;
  final String? body;
  @override
  Widget build(BuildContext context) => Center(
        child: Padding(
          padding: const EdgeInsets.all(40),
          child: Column(mainAxisSize: MainAxisSize.min, children: [
            Icon(icon, size: 26, color: context.kb.faint),
            const SizedBox(height: 16),
            Text(title, textAlign: TextAlign.center, style: context.type.headlineSmall),
            if (body != null) Padding(padding: const EdgeInsets.only(top: 6), child: Text(body!, textAlign: TextAlign.center, style: context.type.bodyMedium?.copyWith(color: context.kb.muted))),
          ]),
        ),
      );
}

/// The mark: a box inside a cloud, the same drawing as the web app's.
class Logo extends StatelessWidget {
  const Logo({super.key, this.size = 28});
  final double size;
  @override
  Widget build(BuildContext context) => CustomPaint(size: Size.square(size), painter: _LogoPainter(context.kb.accent, context.kb.onAccent));
}

class _LogoPainter extends CustomPainter {
  _LogoPainter(this.back, this.front);
  final Color back, front;

  @override
  void paint(Canvas canvas, Size size) {
    canvas.scale(size.width / 32);
    canvas.drawRRect(RRect.fromRectAndRadius(const Rect.fromLTWH(0, 0, 32, 32), const Radius.circular(8)), Paint()..color = back);
    final cloud = Path()
      ..moveTo(10.2, 25)
      ..relativeArcToPoint(const Offset(-1.1, -12.3), radius: const Radius.circular(6.2))
      ..relativeArcToPoint(const Offset(14.6, -1), radius: const Radius.circular(7.6))
      ..relativeArcToPoint(const Offset(-.6, 13.3), radius: const Radius.circular(6.7))
      ..close();
    canvas.drawPath(cloud, Paint()..color = front);
    final box = Path()
      ..moveTo(11.5, 14.5)
      ..relativeLineTo(9, 0)
      ..relativeArcToPoint(const Offset(.8, .8), radius: const Radius.circular(.8))
      ..lineTo(21.3, 17)
      ..lineTo(10.7, 17)
      ..relativeLineTo(0, -1.7)
      ..relativeArcToPoint(const Offset(.8, -.8), radius: const Radius.circular(.8))
      ..close()
      ..moveTo(11.7, 18.3)
      ..relativeLineTo(8.6, 0)
      ..relativeLineTo(0, 3.3)
      ..relativeArcToPoint(const Offset(-1, 1), radius: const Radius.circular(1))
      ..relativeLineTo(-6.6, 0)
      ..relativeArcToPoint(const Offset(-1, -1), radius: const Radius.circular(1))
      ..close();
    canvas.drawPath(box, Paint()..color = back);
  }

  @override
  bool shouldRepaint(_LogoPainter old) => old.back != back || old.front != front;
}

/// Two fingers change how many columns a grid has, as in a phone's own gallery. It hears every finger,
/// also where the list below it is being dragged and its pages take none (a Scrollable lets no new
/// finger through while it moves): that is why it goes above a PageView, not in its pages. onFingers
/// says when two are down and when they are no longer, for what would move under them to keep still.
class PinchColumns extends StatefulWidget {
  const PinchColumns({super.key, required this.columns, required this.onChange, required this.child, this.most = 6, this.onFingers});
  final int columns, most;
  final void Function(int) onChange;
  final void Function(bool two)? onFingers;
  final Widget child;
  @override
  State<PinchColumns> createState() => _PinchColumnsState();
}

class _PinchColumnsState extends State<PinchColumns> {
  final fingers = <int, Offset>{};
  double? start;

  double get _apart {
    final p = fingers.values.toList();
    return (p[0] - p[1]).distance;
  }

  void _move(PointerEvent e) {
    if (!fingers.containsKey(e.pointer)) return;
    fingers[e.pointer] = e.position;
    if (fingers.length != 2 || start == null) return;
    final ratio = _apart / start!;
    if (ratio > 1.3 && widget.columns > 2) {
      widget.onChange(widget.columns - 1);
    } else if (ratio < .75 && widget.columns < widget.most) {
      widget.onChange(widget.columns + 1);
    } else {
      return;
    }
    HapticFeedback.selectionClick();
    start = _apart;
  }

  @override
  Widget build(BuildContext context) => Listener(
        behavior: HitTestBehavior.translucent,
        onPointerDown: (e) {
          fingers[e.pointer] = e.position;
          start = fingers.length == 2 ? _apart : null;
          if (fingers.length == 2) widget.onFingers?.call(true);
        },
        onPointerMove: _move,
        onPointerUp: _lift,
        onPointerCancel: _lift,
        child: widget.child,
      );

  void _lift(PointerEvent e) {
    final had = fingers.length;
    fingers.remove(e.pointer);
    if (had == 2 && fingers.length < 2) widget.onFingers?.call(false);
  }
}

/// A handle on the right for long lists: dragging it runs through them, and says where you are.
/// A count for a small space: 12K instead of 12345.
String shortCount(int n) => n < 10000 ? '$n' : (n < 1000000 ? '${n ~/ 1000}K' : '${(n / 1000000).toStringAsFixed(1)}M');

/// Knows when a popup menu is open, in whichever navigator: each needs its own watch.
class PopupWatch extends NavigatorObserver {
  static Route<dynamic>? open;

  /// How many sheets, dialogs and menus are open, on any navigator: what lies over every page (the
  /// transfer bar) steps aside for them, so their buttons can be reached (K613).
  static final covered = ValueNotifier(0);
  static bool _menu(Route<dynamic> r) => r is PopupRoute && r.runtimeType.toString().contains('PopupMenu');
  @override
  void didPush(Route<dynamic> route, Route<dynamic>? previousRoute) {
    if (_menu(route)) open = route;
    if (route is PopupRoute) covered.value++;
  }

  void _gone(Route<dynamic> route) {
    if (identical(route, open)) open = null;
    if (route is PopupRoute && covered.value > 0) covered.value--;
  }

  @override
  void didPop(Route<dynamic> route, Route<dynamic>? previousRoute) => _gone(route);

  @override
  void didRemove(Route<dynamic> route, Route<dynamic>? previousRoute) => _gone(route);
}

/// A popup menu goes away when a finger drags anywhere, as it does on a tap outside it: one held open
/// while the page under it was scrolled stood in the way.
class DragClosesMenus extends StatefulWidget {
  const DragClosesMenus({super.key, required this.child});
  final Widget child;
  @override
  State<DragClosesMenus> createState() => _DragClosesMenusState();
}

class _DragClosesMenusState extends State<DragClosesMenus> {
  Offset? down;
  @override
  Widget build(BuildContext context) => Listener(
        behavior: HitTestBehavior.translucent,
        onPointerDown: (e) => down = e.position,
        onPointerMove: (e) {
          final menu = PopupWatch.open, from = down;
          if (menu == null || from == null || (e.position - from).distance < 14) return;
          down = null;
          if (menu.isCurrent) menu.navigator?.pop();
        },
        child: widget.child,
      );
}

/// Choosing a range, the same in every list: with something chosen, holding another one, not chosen yet,
/// chooses everything between it and the one held before.
class RangeChoice {
  int? last;

  /// Answers whether a range was chosen; if not, the one held is the person's to choose or let go.
  bool hold(List<String> ids, int i, Set<String> selected) {
    final from = last;
    last = i;
    // One already chosen is held to drag from, or to let go: not a range.
    if (selected.isEmpty || from == null || from == i || from >= ids.length || i >= ids.length || selected.contains(ids[i])) return false;
    for (var k = from < i ? from : i; k <= (from < i ? i : from); k++) {
      selected.add(ids[k]);
    }
    return true;
  }
}

/// A list's controller, asked about the one list it serves. While a view gives way to another, a grid to
/// a list, both hold the controller for a moment, and asking for its position then throws.
extension OneList on ScrollController {
  ScrollPosition? get only => positions.length == 1 ? positions.first : null;
}

class DateRail extends StatefulWidget {
  const DateRail({super.key, required this.controller, required this.labelAt, this.marks = const []});
  final ScrollController controller;
  final String Function(double fraction) labelAt;

  /// Years (or months) along the rail, at where they start in the list, shown while it is held.
  final List<(double, String)> marks;
  @override
  State<DateRail> createState() => _DateRailState();
}

class _DateRailState extends State<DateRail> {
  bool dragging = false, moving = false;
  double at = 0; // where the finger has the handle
  Timer? rest;

  @override
  void initState() {
    super.initState();
    widget.controller.addListener(_scrolled);
  }

  @override
  void dispose() {
    rest?.cancel();
    widget.controller.removeListener(_scrolled);
    super.dispose();
  }

  void _scrolled() {
    rest?.cancel();
    if (mounted) setState(() => moving = true);
    rest = Timer(const Duration(milliseconds: 1500), () {
      if (mounted) setState(() => moving = false);
    });
  }

  double get _fraction {
    final p = widget.controller.only;
    if (p == null || !p.hasContentDimensions || p.maxScrollExtent <= 0) return 0;
    return (p.pixels / p.maxScrollExtent).clamp(0, 1);
  }

  // The handle stays under the finger: what it moved, not where it is, moves the list.
  void _drag(double moved, double room) {
    final c = widget.controller;
    at = (at + moved).clamp(0, room);
    final p = c.only;
    if (p != null && room > 0) c.jumpTo(at / room * p.maxScrollExtent);
  }

  @override
  Widget build(BuildContext context) {
    final p = widget.controller.only;
    // Wherever there is more than half a screen below: it was only for lists over two screens long, and a
    // folder of forty files had none.
    if (p == null || !p.hasContentDimensions || p.maxScrollExtent < p.viewportDimension * .5) return const SizedBox();
    return LayoutBuilder(builder: (_, box) {
      const handle = 44.0;
      final top = _fraction * (box.maxHeight - handle);
      return IgnorePointer(
        ignoring: !dragging && !moving,
        child: AnimatedOpacity(
        opacity: dragging || moving ? 1 : 0,
        duration: const Duration(milliseconds: 200),
        child: Stack(children: [
          // Only while it is held: scrolling the list is for the pictures. Marks too close to the one
          // above are left out: they would only overlap.
          if (dragging) ...() {
            final room = box.maxHeight - handle;
            var last = -1e9;
            return [
              for (final (f, label) in widget.marks)
                if (f * room - last >= 30 && (f * room - top).abs() > handle / 2 + 6) ...[
                  () {
                    last = f * room;
                    return Positioned(
                      right: 32,
                      top: f * room + handle / 2 - 11,
                      child: Container(
                        height: 22,
                        padding: const EdgeInsets.symmetric(horizontal: 8),
                        alignment: Alignment.center,
                        decoration: BoxDecoration(color: context.kb.raised.withValues(alpha: .92), borderRadius: BorderRadius.circular(11), border: Border.all(color: context.kb.line)),
                        child: Text(label, style: context.type.labelSmall?.copyWith(color: context.kb.text, fontFeatures: const [FontFeature.tabularFigures()])),
                      ),
                    );
                  }(),
                ],
            ];
          }(),
          // Keyed: the years arrive above it the moment it is held, and it must stay the same widget or
          // the finger on it is lost.
          Positioned(
            key: const ValueKey('handle'),
            right: 0,
            top: top,
            child: GestureDetector(
              behavior: HitTestBehavior.opaque,
              onVerticalDragStart: (_) => setState(() {
                dragging = true;
                at = top;
              }),
              onVerticalDragUpdate: (d) => _drag(d.delta.dy, box.maxHeight - handle),
              onVerticalDragEnd: (_) => setState(() => dragging = false),
              onVerticalDragCancel: () => setState(() => dragging = false),
              child: SizedBox(
                height: handle,
                child: Row(mainAxisSize: MainAxisSize.min, children: [
                  if (dragging)
                    Container(
                      margin: const EdgeInsets.only(right: 10),
                      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 7),
                      decoration: BoxDecoration(color: context.kb.raised, borderRadius: BorderRadius.circular(8), border: Border.all(color: context.kb.line)),
                      child: Text(widget.labelAt(_fraction), style: context.type.labelMedium?.copyWith(color: context.kb.text)),
                    ),
                  Container(width: 26, height: handle, decoration: BoxDecoration(color: context.kb.raised, borderRadius: const BorderRadius.horizontal(left: Radius.circular(8))), child: Icon(LucideIcons.chevronsUpDown, size: 15, color: context.kb.muted)),
                ]),
              ),
            ),
          ),
        ]),
        ),
      );
    });
  }
}

/// The play mark on a video tile, with how long it runs when the server knows.
class VideoMark extends StatelessWidget {
  const VideoMark({super.key, required this.node, this.withTime = true});
  final Node node;
  final bool withTime;

  @override
  Widget build(BuildContext context) {
    final d = withTime ? node.durationMs : null;
    return Container(
      padding: EdgeInsets.fromLTRB(4, 3, d == null ? 4 : 6, 3),
      decoration: BoxDecoration(color: Colors.black54, borderRadius: BorderRadius.circular(20)),
      child: Row(mainAxisSize: MainAxisSize.min, children: [
        const Icon(LucideIcons.play, size: 11, color: Colors.white),
        if (d != null) ...[
          const SizedBox(width: 3),
          Text(formatDuration(Duration(milliseconds: d)), style: const TextStyle(color: Colors.white, fontSize: 11, height: 1.1, fontFeatures: [FontFeature.tabularFigures()])),
        ],
      ]),
    );
  }
}

/// 0:07, 4:31, 1:02:09.
String formatDuration(Duration d) {
  final s = d.inSeconds, h = s ~/ 3600, m = (s % 3600) ~/ 60, sec = s % 60;
  String two(int n) => n.toString().padLeft(2, '0');
  return h > 0 ? '$h:${two(m)}:${two(sec)}' : '$m:${two(sec)}';
}

/// A file name on one line that, cut short, still ends with its type: "a-long-na….pdf". Without a
/// short extension it is cut at the end as usual.
class FileName extends StatelessWidget {
  const FileName(this.name, {super.key, this.style});
  final String name;
  final TextStyle? style;

  @override
  Widget build(BuildContext context) {
    final dot = name.lastIndexOf('.');
    final whole = Text(name, maxLines: 1, overflow: TextOverflow.ellipsis, style: style);
    if (dot <= 0 || name.length - dot > 8) return whole;
    // Split only when it does not fit: a name that fits stays one text.
    return LayoutBuilder(builder: (context, box) {
      final painter = TextPainter(
        text: TextSpan(text: name, style: DefaultTextStyle.of(context).style.merge(style)),
        maxLines: 1,
        textDirection: Directionality.of(context),
        textScaler: MediaQuery.textScalerOf(context),
      )..layout();
      final fits = !box.hasBoundedWidth || painter.width <= box.maxWidth;
      painter.dispose();
      if (fits) return whole;
      return Row(mainAxisSize: MainAxisSize.min, children: [
        Flexible(child: Text(name.substring(0, dot), maxLines: 1, overflow: TextOverflow.ellipsis, style: style)),
        Text(name.substring(dot), maxLines: 1, style: style),
      ]);
    });
  }
}

/// A copy button that answers on itself: Copied, with a tick, for two seconds.
class CopyButton extends StatefulWidget {
  const CopyButton({super.key, required this.text, this.filled = false});
  final String text;
  final bool filled;
  @override
  State<CopyButton> createState() => _CopyButtonState();
}

class _CopyButtonState extends State<CopyButton> {
  bool done = false;
  Timer? back;

  @override
  void dispose() {
    back?.cancel();
    super.dispose();
  }

  Future<void> _copy() async {
    await Clipboard.setData(ClipboardData(text: widget.text));
    HapticFeedback.selectionClick();
    if (!mounted) return;
    setState(() => done = true);
    back?.cancel();
    back = Timer(const Duration(seconds: 2), () {
      if (mounted) setState(() => done = false);
    });
  }

  @override
  Widget build(BuildContext context) {
    final icon = Icon(done ? LucideIcons.check : LucideIcons.copy, size: 18);
    final label = Text(done ? t('Copied') : t('Copy'));
    return widget.filled ? FilledButton.icon(onPressed: _copy, icon: icon, label: label) : OutlinedButton.icon(onPressed: _copy, icon: icon, label: label);
  }
}

/// When a link ends (K717): never, a day, a week, or a date and time picked; under it, small, how long
/// that is from now. [value] null is never.
class EndsPicker extends StatelessWidget {
  const EndsPicker({super.key, required this.value, required this.onChange});
  final DateTime? value;
  final ValueChanged<DateTime?> onChange;

  static DateTime _in(int days) => DateTime.now().add(Duration(days: days));

  Future<void> _pick(BuildContext context) async {
    final now = DateTime.now(), from = value ?? _in(7);
    final day = await showDatePicker(context: context, initialDate: from.isBefore(now) ? now : from, firstDate: now, lastDate: now.add(const Duration(days: 3650)));
    if (day == null || !context.mounted) return;
    final time = await showTimePicker(context: context, initialTime: value == null ? const TimeOfDay(hour: 23, minute: 59) : TimeOfDay.fromDateTime(value!));
    if (time == null) return;
    final at = DateTime(day.year, day.month, day.day, time.hour, time.minute);
    onChange(at.isAfter(now) ? at : now.add(const Duration(hours: 1)));
  }

  /// "Valid 12 days", "Valid 5 hours": how long from now, at a glance.
  static String validFor(DateTime end) {
    final left = end.difference(DateTime.now());
    if (left.inHours < 24) return t('Valid {n} hours', {'n': left.inHours.clamp(1, 24)});
    return t('Valid {n} days', {'n': (left.inHours / 24).round()});
  }

  @override
  Widget build(BuildContext context) {
    final v = value;
    final chosen = v == null ? 'never' : 'date';
    final local = MaterialLocalizations.of(context);
    return Column(crossAxisAlignment: CrossAxisAlignment.stretch, mainAxisSize: MainAxisSize.min, children: [
      Choices<String>(
        options: [
          ('never', t('Never')),
          ('1', t('1 day')),
          ('7', t('{n} days', {'n': 7})),
          ('date', v == null ? t('Pick a date') : '${local.formatShortDate(v)} ${local.formatTimeOfDay(TimeOfDay.fromDateTime(v))}'),
        ],
        chosen: chosen,
        onChoose: (c) => switch (c) {
          'never' => onChange(null),
          'date' => _pick(context),
          _ => onChange(_in(int.parse(c))),
        },
      ),
      if (v != null) Padding(padding: const EdgeInsets.only(top: 4, left: 4), child: Text(validFor(v), style: context.type.bodySmall?.copyWith(color: context.kb.faint))),
    ]);
  }
}

/// One line of a ⋮ menu, the same in every menu (K807): an icon at the start, the words, and for a choice
/// that is on or off its switch at the end. With [onToggle] the switch flips in place and the menu stays
/// open, so its new state is seen (K909); without, a tap chooses the line and the menu closes.
PopupMenuEntry<T> menuLine<T>(BuildContext c, T value, IconData icon, String label, {bool? on, bool danger = false, Future<void> Function(bool on)? onToggle}) {
  if (on != null && onToggle != null) return _MenuSwitch<T>(icon: icon, label: label, on: on, onToggle: onToggle);
  return PopupMenuItem<T>(
    value: value,
    child: Row(children: [
      Icon(icon, size: 20, color: danger ? c.kb.danger : (on ?? false) ? c.kb.accent : c.kb.icon),
      const SizedBox(width: 14),
      Expanded(child: Text(label, style: danger ? TextStyle(color: c.kb.danger) : null)),
      if (on != null) ...[
        const SizedBox(width: 8),
        IgnorePointer(child: SizedBox(height: 28, child: FittedBox(child: Switch(value: on, onChanged: (_) {})))),
      ],
    ]),
  );
}

class _MenuSwitch<T> extends PopupMenuEntry<T> {
  const _MenuSwitch({super.key, required this.icon, required this.label, required this.on, required this.onToggle});
  final IconData icon;
  final String label;
  final bool on;
  final Future<void> Function(bool on) onToggle;
  @override
  double get height => kMinInteractiveDimension;
  @override
  bool represents(T? value) => false;
  @override
  State<_MenuSwitch<T>> createState() => _MenuSwitchState<T>();
}

class _MenuSwitchState<T> extends State<_MenuSwitch<T>> {
  late bool on = widget.on;
  bool busy = false;

  // Flipped at once on screen; if it could not be done, back as it was.
  Future<void> _flip() async {
    if (busy) return;
    setState(() {
      on = !on;
      busy = true;
    });
    try {
      await widget.onToggle(on);
    } on Object {
      if (mounted) setState(() => on = !on);
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  @override
  Widget build(BuildContext context) => InkWell(
        onTap: _flip,
        child: ConstrainedBox(
          constraints: const BoxConstraints(minHeight: kMinInteractiveDimension),
          child: Padding(
            padding: const EdgeInsets.symmetric(horizontal: 12),
            child: Row(children: [
              Icon(widget.icon, size: 20, color: on ? context.kb.accent : context.kb.icon),
              const SizedBox(width: 14),
              Expanded(child: Text(widget.label, style: Theme.of(context).popupMenuTheme.textStyle ?? context.type.bodyLarge)),
              const SizedBox(width: 8),
              SizedBox(height: 28, child: FittedBox(child: Switch(value: on, onChanged: busy ? null : (_) => _flip()))),
            ]),
          ),
        ),
      );
}

