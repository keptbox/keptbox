import 'dart:io';

import 'package:path_provider/path_provider.dart';

/// What went wrong in the app, and what backups did, to copy and send when something is off. Android's
/// own side writes to the same file. An error is written down whole, or nobody can tell what it was: it
/// may name a file, which the page showing this says. It stays small: the oldest go.
class BackupLog {
  static const limit = 64 * 1024, keep = 32 * 1024;

  /// One error can't take the place of all the others, however long it is or however often it comes.
  static const _longest = 6 * 1024;
  static String? _last;

  /// Tests put their own here.
  static Future<Directory> Function() place = getApplicationSupportDirectory;

  static Future<File> _file() async => File('${(await place()).path}/backup-log.txt');

  /// Never in the way of a backup.
  static Future<void> add(String what, {DateTime? at}) async {
    try {
      final file = await _file(), when = (at ?? DateTime.now()).toIso8601String().substring(0, 19).replaceFirst('T', ' ');
      await file.writeAsString('$when $what\n', mode: FileMode.append, flush: true);
      if (await file.length() > limit) await _trim(file);
    } catch (_) {
      // Only a note: whatever goes wrong here, as where there is no app around it, never stops anything.
    }
  }

  /// An error, as it is, with where it came from.
  static Future<void> error(String where, Object e, [StackTrace? stack]) async {
    final trace = stack == null ? '' : '\n${stack.toString().trimRight().split('\n').take(16).join('\n')}';
    var text = '$where: $e$trace';
    if (text.length > _longest) text = '${text.substring(0, _longest)}…';
    if (text == _last) return; // a screen that fails fails on every frame
    _last = text;
    await add('error in $text');
  }

  /// Newest first. An entry can be several lines, which stay in their order.
  static List<String> newestFirst(String all) {
    final entries = <String>[];
    for (final line in all.trimRight().split('\n')) {
      if (entries.isEmpty || RegExp(r'^\d{4}-\d\d-\d\d \d\d:\d\d:\d\d ').hasMatch(line)) {
        entries.add(line);
      } else {
        entries.last = '${entries.last}\n$line';
      }
    }
    return entries.reversed.toList();
  }

  static Future<void> _trim(File file) async {
    final all = await file.readAsBytes();
    var from = all.length - keep;
    while (from < all.length && all[from] != 10) {
      from++;
    }
    await file.writeAsBytes(all.sublist(from < all.length ? from + 1 : all.length), flush: true);
  }

  /// For whoever it is sent to: where the server is stays out. An error of the network names it, as the
  /// address asked, the name looked up or the number called. So does the secret part of a link, and all of an address on the
  /// phone itself, where the vault plays its films under their names.
  static String withoutAddresses(String text) => text
      .replaceAll(RegExp(r'''\bhttp://127\.0\.0\.1[^\s,;)"']*'''), 'http://…')
      .replaceAllMapped(RegExp(r'''(/(?:s|public)/)[^/\s,;)?#"']+'''), (m) => '${m[1]}…')
      .replaceAllMapped(RegExp(r'\b(https?://)(\[[^\]\s]*\]|[^/\s,;)?#]+)'), (m) => '${m[1]}…')
      .replaceAllMapped(RegExp(r'''(host lookup: ')[^']*'''), (m) => '${m[1]}…')
      .replaceAllMapped(RegExp(r'''(resolve host "|onnect to |address = )[^",\s]+'''), (m) => '${m[1]}…');

  static Future<String> read() async {
    try {
      final file = await _file();
      return await file.exists() ? withoutAddresses(await file.readAsString()) : '';
    } on Exception {
      return '';
    }
  }

  static Future<void> clear() async {
    _last = null;
    try {
      final file = await _file();
      if (await file.exists()) await file.delete();
    } on Exception {
      // Nothing to keep anyway.
    }
  }
}
