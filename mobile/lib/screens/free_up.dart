import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:keptbox_folders/keptbox_folders.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:path_provider/path_provider.dart';
import 'package:photo_manager/photo_manager.dart';

import '../api.dart';
import '../camera_backup.dart';
import '../chores.dart';
import '../folder_backup.dart';
import '../free_up_core.dart';
import '../i18n.dart';
import '../native_cipher.dart';
import '../phone.dart';
import '../phone_delete.dart';
import '../share_in.dart' show platform;
import '../transfers.dart' show SavedFile, SavedFiles, savedIn;
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'shell.dart' show guard, say, Notice;

/// The phone as it really is: photos and videos the backup sent, the files of watched folders, and what
/// was saved from the server to Downloads.
class RealFreeUp implements FreeUpPhone, KeepsSums {
  RealFreeUp({this.foldersOnly = false});
  final bool foldersOnly;
  final _media = <String, MediaItem>{};
  final _entries = <String, (WatchedFolder, FolderEntry)>{};
  final _saved = <String, SavedFile>{};

  @override
  Future<List<PhoneFile>> files({void Function(int found)? counting}) async {
    final out = <PhoneFile>[];
    if (!foldersOnly) {
      final phone = RealPhone();
      if (await phone.hasPermission()) {
        final sent = await phone.sent();
        for (final album in await phone.albums()) {
          for (final item in await album.media()) {
            if (!sent.contains(item.id) || _media.containsKey('media:${item.id}')) continue;
            _media['media:${item.id}'] = item;
            out.add(PhoneFile(key: 'media:${item.id}', name: item.name, isVideo: item.isVideo, when: item.taken ?? 0));
          }
          counting?.call(out.length); // an album at a time: the count moves while the phone is looked through
        }
      }
    }
    // Saved from the server to Downloads: the server is checked all the same, byte for byte, as for
    // the rest, since it may have changed or gone since.
    if (!foldersOnly) {
      for (final s in await SavedFiles.all()) {
        final key = 'saved:${s.at}';
        _saved[key] = s;
        out.add(PhoneFile(key: key, name: s.name, size: s.size, isVideo: kindOfName(s.name, s.mime ?? '') == Kind.video, place: savedIn.place, when: s.when));
      }
    }
    for (final f in await watchedFolders()) {
      if (f.toVault) continue; // sealed there: the server cannot say it holds these bytes
      for (final e in await Folders.list(f.uri)) {
        final key = 'folder:${f.uri}|${e.id}';
        _entries[key] = (f, e);
        out.add(PhoneFile(key: key, name: e.path.split('/').last, size: e.size, place: f.name, when: e.mtime));
      }
      counting?.call(out.length);
    }
    return out;
  }

  // What was read before, with what says it has not changed since: looking again starts where it was.
  Map<String, dynamic>? _sums;
  int _unsaved = 0;
  bool _forgotten = false;

  /// Signed out: they name the person's files, and are not written down again.
  @override
  void forget() {
    _forgotten = true;
    _sums = {};
  }

  Future<File> _sumsFile() async => File('${(await getApplicationSupportDirectory()).path}/$sumsName');

  Future<void> _saveSums() async {
    _unsaved = 0;
    try {
      final file = await _sumsFile();
      if (!_forgotten) file.writeAsStringSync(jsonEncode(_sums)); // at one go: nothing comes in between
    } on FileSystemException {
      // Only a saving.
    }
  }

  Future<({String sha256, int size})?> _remembered(String stamp, bool fresh, Future<({String sha256, int size})?> Function() read) async {
    if (_sums == null) {
      try {
        final file = await _sumsFile();
        _sums = await file.exists() ? jsonDecode(await file.readAsString()) as Map<String, dynamic> : {};
      } on Exception {
        _sums = {};
      }
    }
    if (!fresh) {
      final had = _sums![stamp];
      if (had is List && had.length == 2) return (sha256: had[0] as String, size: had[1] as int);
    }
    final now = await read();
    if (now != null) {
      _sums![stamp] = [now.sha256, now.size];
      if (++_unsaved >= 20) await _saveSums();
    }
    return now;
  }

  @override
  Future<({String sha256, int size})?> read(PhoneFile f, {bool fresh = true}) async {
    try {
      if (_media[f.key] case final item?) {
        return await _remembered('${f.key}|${item.version}|${item.taken}', fresh, () async {
          final File? file = await item.open();
          if (file == null || !await file.exists()) return null;
          final size = await file.length(), sum = await nativeSha256(file);
          await RealPhone().release();
          return (sha256: sum, size: size);
        });
      }
      if (_saved[f.key] case final saved?) {
        final at = await SavedFiles.path(saved);
        if (at == null) return null;
        final file = File(at);
        return (sha256: await nativeSha256(file), size: await file.length());
      }
      if (_entries[f.key] case final found?) {
        final (folder, entry) = found;
        return await _remembered('${f.key}|${entry.size}|${entry.mtime}', fresh, () async => (sha256: await Folders.sha256(folder.uri, entry.id), size: entry.size));
      }
    } on Exception {
      // Cannot be read, so it is not called safe.
    }
    return null;
  }

  @override
  Future<Map<String, int>> stamps(List<PhoneFile> files) async {
    const kind = 'media:';
    final there = await PhoneDelete.instance.present([for (final f in files) if (f.key.startsWith(kind)) f.key.substring(kind.length)]);
    return {for (final e in (there ?? const <String, int>{}).entries) if (e.value > 0) '$kind${e.key}': e.value};
  }

  @override
  Future<Set<String>> delete(List<PhoneFile> files) async {
    final gone = <String>{};
    final media = files.where((f) => _media.containsKey(f.key)).toList();
    if (media.isNotEmpty) {
      // Android asks the person itself; going back there answers with none.
      final ids = await PhotoManager.editor.deleteWithIds([for (final f in media) f.key.substring('media:'.length)]);
      gone.addAll(ids.map((id) => 'media:$id'));
    }
    for (final f in files) {
      if (_saved[f.key] case final saved?) {
        await SavedFiles.delete(saved);
        gone.add(f.key);
      }
    }
    final byFolder = <String, List<PhoneFile>>{};
    for (final f in files) {
      if (_entries[f.key] case final found?) (byFolder[found.$1.uri] ??= []).add(f);
    }
    for (final MapEntry(key: uri, value: list) in byFolder.entries) {
      if (!await Folders.canDelete(uri) && !await Folders.allowDelete(uri)) continue;
      for (final f in list) {
        try {
          if (await Folders.delete(uri, _entries[f.key]!.$2.id)) gone.add(f.key);
        } on Exception {
          // It stays, and is counted as staying.
        }
      }
    }
    return gone;
  }

  Future<Uint8List?> picture(PhoneFile f) async {
    if (f.key.startsWith('media:')) return phoneThumbnail(f.key.substring('media:'.length));
    if (_saved[f.key] case final saved?) {
      try {
        return await platform.invokeMethod<Uint8List>('savedThumbnail', {'at': saved.at});
      } on Exception {
        return null;
      }
    }
    final found = _entries[f.key];
    if (found == null || kindOfName(f.name) != Kind.image) return null;
    try {
      return await platform.invokeMethod<Uint8List>('savedThumbnail', {'at': await Folders.documentUri(found.$1.uri, found.$2.id)});
    } on Exception {
      return null;
    }
  }
}

/// What on the phone is safe on the server, all ticked, to be let go of.
class FreeUpScreen extends StatefulWidget {
  const FreeUpScreen({super.key, required this.api, this.foldersOnly = false, this.phone});
  final Api api;
  final bool foldersOnly; // from Files: the watched folders
  final FreeUpPhone? phone; // a test's
  @override
  State<FreeUpScreen> createState() => _FreeUpScreenState();
}

class _FreeUpScreenState extends State<FreeUpScreen> {
  // It goes on when the page is left: coming back finds it further on, or finished.
  late final finder = widget.phone != null ? FreeUpFinder(FreeUp(widget.api, widget.phone!)) : FreeUpFinder.running(widget.api, () => RealFreeUp(foldersOnly: widget.foldersOnly), foldersOnly: widget.foldersOnly);
  FreeUp get work => finder.work;
  FreeUpPhone get phone => work.phone;
  // In the order chosen (K903): newest first, or largest first.
  bool bySize = false;
  List<SafeFile> get safe => [...finder.safe]..sort((a, b) => bySize ? b.file.size.compareTo(a.file.size) : b.file.when.compareTo(a.file.when));
  final grid = ScrollController();
  String? handleLabel; // what the handle says while held or moving: the date or the size there
  Timer? handleGone;
  final off = <String>{}; // unticked
  int deletedDone = 0, deletedTotal = 0;
  bool deleting = false;
  int get done => deleting ? deletedDone : finder.done;
  int get total => deleting ? deletedTotal : finder.total;
  bool get looking => finder.looking;
  String? problemNow;
  String? get problem => problemNow ?? switch (finder.problem) {
        null => null,
        final ApiError e => e.message,
        _ => t('Something went wrong'),
      };
  final _pictures = <String, Future<Uint8List?>>{};

  List<SafeFile> get chosen => safe.where((s) => !off.contains(s.file.key)).toList();
  int get freed => chosen.fold<int>(0, (n, s) => n + s.file.size);

  void _changed() {
    if (mounted) setState(() {});
  }

  @override
  void initState() {
    super.initState();
    finder.addListener(_changed);
    unawaited(finder.start());
  }

  @override
  void dispose() {
    finder.removeListener(_changed);
    grid.dispose();
    handleGone?.cancel();
    super.dispose();
  }

  // The date or size of what is at the top of the grid now, said beside the handle for a moment.
  void _scrolled(List<SafeFile> list) {
    if (!grid.hasClients || list.isEmpty) return;
    final width = MediaQuery.sizeOf(context).width - 28, cell = (width - 12) / 3 + 6;
    final at = ((grid.offset / cell).floor() * 3).clamp(0, list.length - 1);
    final f = list[at].file;
    final label = bySize ? formatSize(f.size) : (f.when == 0 ? '' : MaterialLocalizations.of(context).formatMediumDate(DateTime.fromMillisecondsSinceEpoch(f.when)));
    handleGone?.cancel();
    setState(() => handleLabel = label.isEmpty ? null : label);
    handleGone = Timer(const Duration(milliseconds: 900), () {
      if (mounted) setState(() => handleLabel = null);
    });
  }

  Future<void> _delete() async {
    final list = chosen;
    if (list.isEmpty) return;
    // Android asks about photos itself. It does not about the files of a folder.
    if (list.any((s) => s.file.place.isNotEmpty)) {
      final sure = await askSure(context, title: t('Delete {n} from this phone?', {'n': list.length}), body: t('{size} comes free. It stays on your server.', {'size': formatSize(freed)}), confirm: t('Delete'), danger: true);
      if (!sure || !mounted) return;
    }
    setState(() {
      deleting = true;
      deletedDone = 0;
      deletedTotal = list.length;
    });
    Freed? result;
    await guard(context, () async {
      result = await Chores.instance.run(ChoreKind.clean, list.length, (tell) => work.delete(list, onProgress: (d, a) {
            tell(d);
            if (mounted) setState(() => deletedDone = d);
          }));
    });
    if (!mounted) return;
    setState(() => deleting = false);
    final r = result;
    if (r == null) return;
    if (r.deleted > 0) {
      await _lookAgain();
      if (!mounted) return;
      say(context, r.kept > 0 ? t('{size} freed. {n} stayed on this phone.', {'size': formatSize(r.bytes), 'n': r.kept}) : t('{size} freed on this phone.', {'size': formatSize(r.bytes)}), kind: r.kept > 0 ? Notice.warning : Notice.success);
    } else {
      say(context, t('Nothing was deleted.'), kind: Notice.info);
    }
  }

  // What is gone is known to the phone, not to this list.
  Future<void> _lookAgain() async {
    setState(off.clear);
    await finder.start();
  }

  Future<Uint8List?> _picture(PhoneFile f) {
    final p = phone;
    if (p is! RealFreeUp) return Future.value();
    return _pictures[f.key] ??= p.picture(f);
  }

  Widget _tile(SafeFile s) {
    final on = !off.contains(s.file.key), kb = context.kb;
    return Tap(
      onTap: () => setState(() => on ? off.add(s.file.key) : off.remove(s.file.key)),
      label: s.file.name,
      inkOnTop: true,
      borderRadius: BorderRadius.circular(8),
      child: Stack(fit: StackFit.expand, children: [
        ClipRRect(
          borderRadius: BorderRadius.circular(8),
          child: FutureBuilder(
            future: _picture(s.file),
            builder: (_, shot) => shot.data != null ? Image.memory(shot.data!, fit: BoxFit.cover, gaplessPlayback: true) : ColoredBox(color: kb.raised, child: Center(child: Glyph(s.file.isVideo ? Kind.video : kindOfName(s.file.name), name: s.file.name))),
          ),
        ),
        if (!on) DecoratedBox(decoration: BoxDecoration(color: Colors.black54, borderRadius: BorderRadius.circular(8))),
        Positioned(top: 6, right: 6, child: Icon(on ? Icons.check_circle : Icons.circle_outlined, size: 22, color: on ? kb.accent : Colors.white70)),
        Positioned(
          left: 0,
          right: 0,
          bottom: 0,
          child: Container(
            padding: const EdgeInsets.fromLTRB(6, 10, 6, 4),
            decoration: const BoxDecoration(gradient: LinearGradient(begin: Alignment.topCenter, end: Alignment.bottomCenter, colors: [Colors.transparent, Colors.black54]), borderRadius: BorderRadius.vertical(bottom: Radius.circular(8))),
            child: Text(formatSize(s.file.size), maxLines: 1, style: context.type.labelSmall?.copyWith(color: Colors.white)),
          ),
        ),
      ]),
    );
  }

  @override
  Widget build(BuildContext context) {
    final list = chosen, busy = looking || deleting;
    return Scaffold(
      appBar: AppBar(
        leading: IconButton(icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.pop(context)),
        titleSpacing: 0,
        title: Text(t('Free up space')),
        actions: [
          if (safe.length > 1)
            PopupMenuButton<bool>(
              popUpAnimationStyle: quickMenu,
              tooltip: t('Sort by'),
              icon: const Icon(LucideIcons.arrowDownUp, size: 20),
              onSelected: (size) => setState(() => bySize = size),
              itemBuilder: (c) => [
                menuLine(c, false, LucideIcons.calendar, t('Newest first'), on: !bySize),
                menuLine(c, true, LucideIcons.hardDrive, t('Largest first'), on: bySize),
              ],
            ),
          if (safe.isNotEmpty)
            off.isEmpty
                ? IconButton(tooltip: t('Deselect all'), icon: const Icon(LucideIcons.squareMinus), onPressed: () => setState(() => off.addAll(safe.map((s) => s.file.key))))
                : IconButton(tooltip: t('Select all'), icon: const Icon(LucideIcons.checkCheck), onPressed: () => setState(off.clear)),
        ],
      ),
      body: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        if (busy)
          Padding(
            padding: const EdgeInsets.fromLTRB(Gap.screen, 4, Gap.screen, 8),
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
              Text(
                deleting
                    ? t('Checking again before deleting: {done} of {total}', {'done': done, 'total': total})
                    : total == 0
                        ? t('Looking through the phone: {n} found', {'n': finder.listed}) // before the comparing starts (K903)
                        : t('Comparing with your server: {done} of {total}', {'done': done, 'total': total}),
                style: context.type.bodySmall,
              ),
              const SizedBox(height: 6),
              LinearProgressIndicator(value: total == 0 ? null : done / total, minHeight: 3),
            ]),
          ),
        if (problem != null) Padding(padding: const EdgeInsets.fromLTRB(Gap.screen, 4, Gap.screen, 8), child: Text(problem!, style: context.type.bodySmall?.copyWith(color: context.kb.danger))),
        if (safe.isNotEmpty) Padding(padding: const EdgeInsets.fromLTRB(Gap.screen, 0, Gap.screen, 8), child: Text(t('These are on your server, byte for byte. Untick what you want to keep on the phone.'), style: context.type.bodySmall)),
        Expanded(
          child: safe.isEmpty
              ? (busy ? const SizedBox() : Empty(icon: LucideIcons.circleCheck, title: t('Nothing to free'), body: t('Nothing on this phone is on your server yet, or it has already gone.')))
              : Stack(children: [
                  NotificationListener<ScrollUpdateNotification>(
                    onNotification: (_) {
                      _scrolled(safe);
                      return false;
                    },
                    // A handle on the right to go through it fast (K903), and beside it the date or the size.
                    child: Scrollbar(
                      controller: grid,
                      interactive: true,
                      thickness: 8,
                      radius: const Radius.circular(4),
                      child: GridView.builder(
                        controller: grid,
                        padding: const EdgeInsets.fromLTRB(14, 0, 18, 12),
                        gridDelegate: const SliverGridDelegateWithFixedCrossAxisCount(crossAxisCount: 3, mainAxisSpacing: 6, crossAxisSpacing: 6),
                        itemCount: safe.length,
                        itemBuilder: (_, i) => _tile(safe[i]),
                      ),
                    ),
                  ),
                  if (handleLabel case final label?)
                    Positioned(
                      right: 22,
                      top: 12,
                      child: Container(
                        key: const ValueKey('handle-label'),
                        padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
                        decoration: BoxDecoration(color: context.kb.raised, borderRadius: BorderRadius.circular(12), border: Border.all(color: context.kb.line)),
                        child: Text(label, style: context.type.labelMedium),
                      ),
                    ),
                ]),
        ),
        if (safe.isNotEmpty)
          SafeArea(
            top: false,
            child: Padding(
              padding: const EdgeInsets.fromLTRB(Gap.screen, 6, Gap.screen, 8), // the SafeArea keeps it above the bar at the bottom
              child: FilledButton(
                onPressed: deleting || list.isEmpty ? null : _delete,
                child: Text(t('Delete {n} from this phone: frees {size}', {'n': list.length, 'size': formatSize(freed)})),
              ),
            ),
          ),
      ]),
    );
  }
}
