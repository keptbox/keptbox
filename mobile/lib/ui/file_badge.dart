import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons_500.dart';

import 'theme.dart' show FileLook, fileLook;
import 'widgets.dart' show Kind;

/// A file's type, as the web's FileIcon.svelte names it: the same table, so a file is drawn alike on both.
const fileTypes = <String, String>{
  'pdf': 'pdf', 'jpg': 'image', 'jpeg': 'image', 'png': 'image', 'gif': 'image', 'webp': 'image',
  'avif': 'image', 'heic': 'image', 'heif': 'image', 'svg': 'image', 'bmp': 'image', 'tif': 'image',
  'tiff': 'image', 'ico': 'image', 'psd': 'image', 'raw': 'image', 'dng': 'image', 'cr2': 'image',
  'nef': 'image', 'arw': 'image', 'mp4': 'video', 'm4v': 'video', 'mkv': 'video', 'mov': 'video',
  'webm': 'video', 'avi': 'video', 'wmv': 'video', 'flv': 'video', 'mpg': 'video', 'mpeg': 'video',
  'ts': 'video', '3gp': 'video', 'mp3': 'audio', 'flac': 'audio', 'wav': 'audio', 'ogg': 'audio', 'oga': 'audio',
  'm4a': 'audio', 'aac': 'audio', 'wma': 'audio', 'opus': 'audio', 'mid': 'audio', 'midi': 'audio',
  'zip': 'archive', 'rar': 'archive', '7z': 'archive', 'tar': 'archive', 'gz': 'archive', 'tgz': 'archive',
  'bz2': 'archive', 'xz': 'archive', 'zst': 'archive', 'lz4': 'archive', 'cab': 'archive', 'doc': 'word',
  'docx': 'word', 'odt': 'word', 'rtf': 'word', 'pages': 'word', 'txt': 'doc', 'md': 'doc', 'log': 'doc',
  'xls': 'sheet', 'xlsx': 'sheet', 'ods': 'sheet', 'csv': 'sheet', 'tsv': 'sheet', 'numbers': 'sheet',
  'ppt': 'slides', 'pptx': 'slides', 'odp': 'slides', 'xlsm': 'sheet', 'epub': 'book', 'mobi': 'book',
  'azw': 'book', 'azw3': 'book', 'fb2': 'book', 'djvu': 'book', 'cbz': 'book', 'cbr': 'book', 'apk': 'android',
  'aab': 'android', 'xapk': 'android', 'ipa': 'app', 'exe': 'app', 'msi': 'app', 'app': 'app', 'appimage': 'app',
  'deb': 'package', 'rpm': 'package', 'pkg': 'package', 'dmg': 'package', 'flatpak': 'package',
  'snap': 'package', 'jar': 'package', 'whl': 'package', 'crx': 'package', 'iso': 'disk', 'img': 'disk',
  'vhd': 'disk', 'vhdx': 'disk', 'vmdk': 'disk', 'qcow2': 'disk', 'bin': 'disk', 'ttf': 'font', 'otf': 'font',
  'woff': 'font', 'woff2': 'font', 'db': 'data', 'sqlite': 'data', 'sqlite3': 'data', 'sql': 'data',
  'parquet': 'data', 'sh': 'script', 'bash': 'script', 'zsh': 'script', 'fish': 'script', 'ksh': 'script',
  'csh': 'script', 'command': 'script', 'bat': 'script', 'cmd': 'script', 'ps1': 'script', 'psm1': 'script',
  'key': 'key', 'pem': 'key', 'crt': 'key', 'cer': 'key', 'csr': 'key', 'der': 'key', 'p12': 'key', 'pfx': 'key',
  'jks': 'key', 'keystore': 'key', 'pub': 'key', 'asc': 'key', 'gpg': 'key', 'pgp': 'key', 'sig': 'key',
  'kdbx': 'key', 'ppk': 'key', 'eml': 'mail', 'msg': 'mail', 'mbox': 'mail', 'ics': 'calendar',
  'vcs': 'calendar', 'vcf': 'contact', 'srt': 'subtitle', 'vtt': 'subtitle', 'ass': 'subtitle',
  'ssa': 'subtitle', 'sub': 'subtitle', 'torrent': 'torrent', 'gpx': 'map', 'kml': 'map', 'kmz': 'map',
  'geojson': 'map', 'js': 'code', 'mjs': 'code', 'jsx': 'code', 'tsx': 'code', 'go': 'code', 'rs': 'code',
  'py': 'code', 'rb': 'code', 'php': 'code', 'java': 'code', 'kt': 'code', 'swift': 'code', 'c': 'code',
  'h': 'code', 'cpp': 'code', 'hpp': 'code', 'cs': 'code', 'dart': 'code', 'lua': 'code', 'svelte': 'code',
  'vue': 'code', 'json': 'code', 'xml': 'code', 'html': 'code', 'htm': 'code', 'css': 'code', 'scss': 'code',
  'yaml': 'code', 'yml': 'code', 'toml': 'code', 'ini': 'code', 'conf': 'code',
  'glb': 'model', 'gltf': 'model', 'obj': 'model', 'stl': 'model', 'blend': 'model', 'fbx': 'model', 'dae': 'model',
  '3ds': 'model', '3mf': 'model', 'ply': 'model', 'usdz': 'model',
};

/// The type of a file by its name; without a known ending, by what the app took it for.
String fileType(Kind kind, String? name) {
  final dot = name?.lastIndexOf('.') ?? -1;
  final found = dot < 0 ? null : fileTypes[name!.substring(dot + 1).toLowerCase()];
  return found ?? switch (kind) {
    Kind.image => 'image',
    Kind.video => 'video',
    Kind.audio => 'audio',
    Kind.pdf => 'pdf',
    Kind.text => 'doc',
    Kind.archive => 'archive',
    _ => 'other',
  };
}

/// Each type's colour and the few letters on its page (the owner's choice, 2026-12-21: files in colour by
/// type, as in the picture he chose). The same as on the web: FileIcon.svelte. Music and films have a sign
/// drawn, not a letter: as text the phone may show them as emoji.
const fileBadges = <String, (int, String)>{
  'pdf': (0xFFE5483B, 'PDF'), 'sheet': (0xFF1E9E5A, 'XLS'), 'word': (0xFF2F74E0, 'DOC'), 'audio': (0xFFF08A24, '♪'),
  'video': (0xFF8A4FE0, '▶'), 'image': (0xFF14A3B8, 'IMG'), 'archive': (0xFFA0703C, 'ZIP'), 'slides': (0xFFE8622C, 'PPT'),
  'doc': (0xFF6B7785, 'TXT'), 'book': (0xFFC2577A, 'BOOK'), 'code': (0xFF475569, '</>'), 'script': (0xFF334155, '>_'),
  'android': (0xFF3AA757, 'APP'), 'app': (0xFF3AA757, 'APP'), 'package': (0xFF8D6E63, 'PKG'), 'disk': (0xFF607D8B, 'ISO'), 'font': (0xFFB4532A, 'Aa'),
  'data': (0xFF5C6BC0, 'DB'), 'key': (0xFFB8860B, 'KEY'), 'mail': (0xFF0E8FD6, 'MAIL'), 'calendar': (0xFFD9480F, 'CAL'),
  'contact': (0xFF00897B, 'VCF'), 'subtitle': (0xFF78909C, 'SUB'), 'torrent': (0xFF43A047, 'TOR'), 'map': (0xFF2E7D32, 'MAP'),
  'model': (0xFF7D8F1D, '3D'), 'other': (0xFF8E959E, ''),
};

/// The symbol in place of the letters, for those who choose it (ADR 0121); the same on the web. A PDF keeps its letters, which
/// everybody knows it by. An APK has a robot's head, drawn below. Of a weight of the font this alone uses: a build keeps only these.
const fileSigns = <String, IconData>{
  'sheet': LucideIcons500.table, 'word': LucideIcons500.textAlignStart, 'doc': LucideIcons500.notepadText, 'slides': LucideIcons500.presentation,
  'image': LucideIcons500.image, 'audio': LucideIcons500.music, 'video': LucideIcons500.play, 'archive': LucideIcons500.archive, 'code': LucideIcons500.code,
  'script': LucideIcons500.terminal, 'book': LucideIcons500.bookOpen, 'app': LucideIcons500.appWindow, 'package': LucideIcons500.package, 'disk': LucideIcons500.disc3,
  'font': LucideIcons500.type, 'data': LucideIcons500.database, 'key': LucideIcons500.keyRound, 'mail': LucideIcons500.mail, 'calendar': LucideIcons500.calendar,
  'contact': LucideIcons500.userRound, 'subtitle': LucideIcons500.captions, 'torrent': LucideIcons500.magnet, 'map': LucideIcons500.mapPin, 'model': LucideIcons500.box,
};

/// A file as a coloured page with a folded corner and its type on it, [size] square (the page is a little
/// narrower, as a page is).
class FileBadge extends StatelessWidget {
  const FileBadge(this.kind, {super.key, this.name, this.size = 40, this.look});
  final Kind kind;
  final String? name;
  final double size;
  final FileLook? look; // drawn so whatever was chosen, for showing the choices
  @override
  Widget build(BuildContext context) {
    final type = fileType(kind, name);
    final (color, label) = fileBadges[type] ?? fileBadges['other']!;
    return Semantics(
      excludeSemantics: true,
      child: ValueListenableBuilder(
        valueListenable: fileLook,
        builder: (_, chosen, _) {
          final symbols = (look ?? chosen) == FileLook.symbols;
          return CustomPaint(
            size: Size.square(size),
            painter: _Page(Color(color), label, sign: symbols ? fileSigns[type] : null, robot: symbols && type == 'android'),
            key: ValueKey('badge-$type'),
          );
        },
      ),
    );
  }
}

class _Page extends CustomPainter {
  _Page(this.color, this.label, {this.sign, this.robot = false});
  final Color color;
  final String label;
  final IconData? sign; // in place of the letters
  final bool robot;

  // In 24 units, as the web's svg: the page, its corner, and the two signs.
  static final _sheet = Path()
    ..moveTo(6, 2)
    ..lineTo(14, 2)
    ..lineTo(19, 7)
    ..lineTo(19, 20)
    ..arcToPoint(const Offset(17, 22), radius: const Radius.circular(2))
    ..lineTo(6, 22)
    ..arcToPoint(const Offset(4, 20), radius: const Radius.circular(2))
    ..lineTo(4, 4)
    ..arcToPoint(const Offset(6, 2), radius: const Radius.circular(2))
    ..close();
  static final _corner = Path()
    ..moveTo(14, 2)
    ..lineTo(14, 6)
    ..arcToPoint(const Offset(15, 7), radius: const Radius.circular(1), clockwise: false)
    ..lineTo(19, 7)
    ..close();
  static final _play = Path()
    ..moveTo(9.5, 12)
    ..lineTo(15.5, 15.5)
    ..lineTo(9.5, 19)
    ..close();
  static final _note = Path()
    ..addOval(const Rect.fromLTRB(6.9, 16.4, 10.9, 19.6))
    ..addOval(const Rect.fromLTRB(12.4, 15.1, 16.4, 18.3))
    ..moveTo(9.8, 10.5)
    ..lineTo(16.4, 9)
    ..lineTo(16.4, 16.7)
    ..lineTo(15.3, 16.7)
    ..lineTo(15.3, 11.7)
    ..lineTo(10.9, 12.7)
    ..lineTo(10.9, 18)
    ..lineTo(9.8, 18)
    ..close();

  @override
  void paint(Canvas canvas, Size size) {
    canvas.scale(size.width / 24, size.height / 24);
    canvas.drawPath(_sheet, Paint()..color = color);
    canvas.drawPath(_corner, Paint()..color = Colors.white.withValues(alpha: .45));
    final white = Paint()..color = Colors.white;
    if (sign case final sign?) {
      final text = TextPainter(
        text: TextSpan(text: String.fromCharCode(sign.codePoint), style: TextStyle(color: Colors.white, fontSize: 9.8, height: 1, fontFamily: sign.fontFamily, package: sign.fontPackage)),
        textDirection: TextDirection.ltr,
      )..layout();
      return text.paint(canvas, Offset(11.5 - text.width / 2, 14.5 - text.height / 2));
    }
    if (robot) return _robot(canvas);
    if (label == '▶') return canvas.drawPath(_play, white);
    if (label == '♪') return canvas.drawPath(_note, white);
    if (label.isEmpty) return;
    final text = TextPainter(
      text: TextSpan(text: label, style: TextStyle(color: Colors.white, fontSize: label.length > 3 ? 4.6 : 5.6, fontWeight: FontWeight.w700, height: 1)),
      textDirection: TextDirection.ltr,
    )..layout();
    final baseline = text.computeDistanceToActualBaseline(TextBaseline.alphabetic);
    text.paint(canvas, Offset(11.5 - text.width / 2, 17.5 - baseline));
  }

  // A head with two feelers and two eyes, in the web's 24 units: FileIcon.svelte.
  void _robot(Canvas canvas) {
    Paint line(double width) => Paint()
      ..color = Colors.white
      ..style = PaintingStyle.stroke
      ..strokeWidth = width
      ..strokeCap = StrokeCap.round
      ..strokeJoin = StrokeJoin.round;
    final head = Path()
      ..moveTo(2.5, 18.5)
      ..arcToPoint(const Offset(21.5, 18.5), radius: const Radius.circular(9.5))
      ..close();
    canvas
      ..translate(6.6, 9.6)
      ..scale(.41)
      ..drawPath(head, Paint()..color = Colors.white)
      ..drawPath(head, line(1.6))
      ..drawLine(const Offset(7, 10.4), const Offset(4.9, 6.6), line(2.2))
      ..drawLine(const Offset(17, 10.4), const Offset(19.1, 6.6), line(2.2))
      ..drawCircle(const Offset(8.2, 14.4), 1.45, Paint()..color = color)
      ..drawCircle(const Offset(15.8, 14.4), 1.45, Paint()..color = color);
  }

  @override
  bool shouldRepaint(_Page old) => old.color != color || old.label != label || old.sign != sign || old.robot != robot;
}
