import 'dart:async';
import 'dart:io';
import 'dart:math';

import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart';
import 'package:flutter/services.dart';
import 'package:keptbox_folders/keptbox_folders.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../api.dart';
import '../chores.dart';
import '../folder_backup.dart';
import '../free_up_core.dart';
import '../i18n.dart';
import '../native_cipher.dart';
import '../phone_delete.dart';
import '../phone_match.dart';
import '../phone_media.dart';
import '../phone_space.dart';
import '../share_in.dart' show platform;
import '../transfers.dart' show SavedFile, SavedFiles, savedIn;
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'files.dart' show shortDate;
import 'shell.dart' show say, Notice;
import 'viewer.dart' show openFile;

/// Files of the phone that KeptBox has, besides its photos and films: those of watched folders, and what was saved from
/// the server to Downloads.
class RealFreeUp implements FreeUpPhone {
  final _entries = <String, (WatchedFolder, FolderEntry)>{};
  final _saved = <String, SavedFile>{};

  @override
  Future<List<PhoneFile>> files() async {
    final out = <PhoneFile>[];
    for (final s in await SavedFiles.all()) {
      final key = 'saved:${s.at}';
      _saved[key] = s;
      out.add(PhoneFile(key: key, name: s.name, size: s.size, isVideo: kindOfName(s.name, s.mime ?? '') == Kind.video, place: savedIn.place, when: s.when));
    }
    final folders = [for (final f in await watchedFolders()) if (!f.toVault) f]; // sealed there: the server cannot say it holds these bytes
    if (folders.isEmpty) return out;
    final sent = await RealFolders(() async => false).seen();
    for (final f in folders) {
      try {
        for (final e in await Folders.list(f.uri)) {
          if (!sentAlready(sent, f, e)) continue;
          final key = 'folder:${f.uri}|${e.id}', name = e.path.split('/').last;
          _entries[key] = (f, e);
          out.add(PhoneFile(key: key, name: name, size: e.size, isVideo: kindOfName(name) == Kind.video, place: f.name, when: e.mtime));
        }
      } on Exception {
        // That folder is not there now; the others are.
      }
    }
    return out;
  }

  @override
  Future<({String sha256, int size})?> read(PhoneFile f) async {
    try {
      if (_saved[f.key] case final saved?) {
        final at = await SavedFiles.path(saved);
        if (at == null) return null;
        final file = File(at);
        return (sha256: await nativeSha256(file), size: await file.length());
      }
      if (_entries[f.key] case (final folder, final entry)) return (sha256: await Folders.sha256(folder.uri, entry.id), size: entry.size);
    } on Exception {
      // Cannot be read, so it is not called safe.
    }
    return null;
  }

  /// Nothing of these is said by the phone without reading them.
  @override
  Future<Map<String, int>> stamps(List<PhoneFile> files) async => const {};

  @override
  Future<Set<String>> delete(List<PhoneFile> files) async {
    final gone = <String>{};
    for (final f in files) {
      if (_saved[f.key] case final saved?) {
        if (await SavedFiles.delete(saved)) gone.add(f.key);
      }
    }
    final byFolder = <String, List<PhoneFile>>{};
    for (final f in files) {
      if (_entries[f.key] case final found?) (byFolder[found.$1.uri] ??= []).add(f);
    }
    for (final MapEntry(key: uri, value: list) in byFolder.entries) {
      if (!await Folders.canDelete(uri) && !await Folders.allowDelete(uri)) continue;
      // Not known as sent any more before it goes: the next file of its name must not take the place of the only copy.
      final phone = RealFolders(() async => false), sent = await phone.seen();
      for (final f in list) {
        forgetSent(sent, '$uri|${_entries[f.key]!.$2.path}');
      }
      await phone.saveSeen(sent);
      await foldersCleared(uri, 0, 0);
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

/// The phone's list, read again in the background; what is known already stays on the page meanwhile.
Future<void> lookAtPhone({bool ask = false}) {
  final space = PhoneSpace.instance;
  space.phone ??= Platform.isAndroid ? RealFreeUp() : null;
  return space.look(ask: ask);
}

/// Which of the phone's files the page is about.
enum PhoneShow {
  safe, // those KeptBox has, to make room
  largest, oldest, // all of them, each with whether KeptBox has it
}

/// What takes room on this phone, and a way to let it go. Shown at once (ADR 0095): nothing is read or compared before
/// something is chosen, and nothing is looked through again after a delete.
class FreeUpScreen extends StatefulWidget {
  const FreeUpScreen({super.key, required this.api, this.show = PhoneShow.safe});
  final Api api;
  final PhoneShow show;
  @override
  State<FreeUpScreen> createState() => _FreeUpScreenState();
}

enum _Order { largest, oldest, newest }

class _FreeUpScreenState extends State<FreeUpScreen> {
  final space = PhoneSpace.instance;
  late var order = widget.show == PhoneShow.oldest ? _Order.oldest : _Order.largest;
  Set<Kind>? kinds; // none: all
  final chosen = <String>{};
  final grid = ScrollController();
  (int, int)? going; // comparing before the delete: how many of how many
  bool stopped = false;

  // The list as it is ordered now, made once for each change: it was sorted again for every tile, and stood still.
  var _list = <SpaceItem>[];
  Object? _made;
  List<SpaceItem> get list {
    final key = (space.version, order, kinds);
    if (_made == key) return _list;
    _made = key;
    _list = [for (final i in space.all) if ((i.safe || widget.show != PhoneShow.safe) && (kinds?.contains(_group(i.kind)) ?? true)) i]
      ..sort(switch (order) {
        _Order.largest => (a, b) => b.size.compareTo(a.size),
        _Order.oldest => (a, b) => a.when.compareTo(b.when),
        _Order.newest => (a, b) => b.when.compareTo(a.when),
      });
    return _list;
  }

  static Kind _group(Kind k) => k == Kind.image || k == Kind.video ? k : Kind.other;
  Iterable<SpaceItem> get _chosen => space.all.where((i) => chosen.contains(i.key));

  @override
  void initState() {
    super.initState();
    space.addListener(_changed);
    unawaited(lookAtPhone(ask: true));
  }

  @override
  void dispose() {
    _letGo();
    space.removeListener(_changed);
    PhoneDelete.instance.forgetAhead();
    grid.dispose();
    super.dispose();
  }

  void _changed() {
    if (!mounted) return;
    setState(() {
      if (!space.looking) chosen.retainAll({for (final i in space.all) i.key});
    });
  }

  void _choose(void Function() change) {
    if (going != null) return;
    setState(change);
    // What is chosen is read and compared meanwhile, so that the delete need not.
    PhoneDelete.instance.ahead(widget.api, () => [for (final i in _chosen) if (i.photo case final p? when i.node != null) MapEntry(i.node!, p.asset)]);
  }

  // Held and dragged on, all between are chosen, as on Photos; at the edges the list goes along, faster the nearer.
  int? _from;
  bool _adding = true;
  var _before = <String>{};
  Offset _finger = Offset.zero;
  Timer? _edge;

  void _hold(int at, Offset finger) {
    if (going != null) return;
    HapticFeedback.selectionClick();
    _from = at;
    _finger = finger;
    _before = {...chosen};
    _adding = !chosen.contains(list[at].key);
    _reach(at);
    GestureBinding.instance.pointerRouter.addGlobalRoute(_follow); // the tile held may leave the screen
    _edge = Timer.periodic(const Duration(milliseconds: 16), (_) {
      final room = _room;
      if (room == null) return;
      const near = 90.0;
      final down = (_finger.dy - (room.bottom - near)) / near, up = (room.top + near - _finger.dy) / near;
      final way = down > 0 ? min(down, 1.6) : up > 0 ? -min(up, 1.6) : 0.0;
      if (way == 0) return;
      final p = grid.position, to = (p.pixels + way * way.abs() * 34).clamp(p.minScrollExtent, p.maxScrollExtent);
      if (to == p.pixels) return;
      grid.jumpTo(to);
      _under();
    });
  }

  void _follow(PointerEvent e) {
    if (e is PointerMoveEvent) {
      _finger = e.position;
      _under();
    } else if (e is PointerUpEvent || e is PointerCancelEvent) {
      _letGo();
      if (mounted) _choose(() {});
    }
  }

  void _letGo() {
    if (_from == null) return;
    _from = null;
    _edge?.cancel();
    GestureBinding.instance.pointerRouter.removeGlobalRoute(_follow);
  }

  // Where the list is: the finger may be over the bars around it.
  Rect? get _room => switch (grid.hasClients ? grid.position.context.notificationContext?.findRenderObject() : null) {
        final RenderBox box => box.localToGlobal(Offset.zero) & box.size,
        _ => null,
      };

  void _under() {
    final room = _room, hit = HitTestResult();
    if (room == null) return;
    WidgetsBinding.instance.hitTestInView(hit, Offset(_finger.dx.clamp(room.left + 4, room.right - 4), _finger.dy.clamp(room.top + 8, room.bottom - 8)), View.of(context).viewId);
    for (final e in hit.path) {
      if (e.target case RenderMetaData(metaData: final int at)) return _reach(at);
    }
  }

  void _reach(int at) {
    final from = _from;
    if (from == null) return;
    final list = this.list;
    setState(() {
      chosen
        ..clear()
        ..addAll(_before);
      for (var i = min(from, at); i <= max(from, at) && i < list.length; i++) {
        _adding ? chosen.add(list[i].key) : chosen.remove(list[i].key);
      }
    });
  }

  void _flip(SpaceItem i) => _choose(() => chosen.contains(i.key) ? chosen.remove(i.key) : chosen.add(i.key));

  void _open(SpaceItem i) {
    if (i.photo case final p?) {
      final photos = [for (final x in list) ?x.photo];
      final at = photos.indexOf(p);
      unawaited(openFile(context, widget.api, photos.sublist(max(0, at - 200), min(photos.length, at + 200)), p).then((_) => mounted ? space.look() : null));
    } else {
      _flip(i);
    }
  }

  Future<void> _delete() async {
    final all = _chosen.toList(), phone = PhoneDelete.instance;
    if (all.isEmpty || going != null) return;
    // Two photos of the phone can be one file on the server: the second goes by its own name.
    final held = <String, String>{}, twins = <String, String>{};
    for (final i in all) {
      if ((i.photo, i.node) case (final p?, final node?)) {
        if (held.containsKey(node)) twins[i.key] = node;
        held[held.containsKey(node) ? i.key : node] = p.asset;
      }
    }
    final alone = [for (final i in all) if (i.photo case final p? when i.node == null) p.asset], files = [for (final i in all) ?i.file];
    final trash = await phone.hasTrash();
    if (!mounted) return;
    if (alone.isNotEmpty && !await askSure(context,
        title: alone.length == 1 ? t('One of these is only on this phone') : t('{n} of these are only on this phone', {'n': alone.length}),
        body: trash ? t('KeptBox has no copy of them. The phone\'s trash keeps them for 30 days, then they are gone.') : t('KeptBox has no copy of them, and this phone has no trash: they are gone for good.'),
        confirm: t('Delete'),
        danger: true)) {
      return;
    }
    // Android asks about photos itself. It does not about the files of a folder.
    if (!mounted || files.isNotEmpty && held.isEmpty && alone.isEmpty && !await askSure(context, title: t('Delete {n} from this phone?', {'n': files.length}), body: t('{size} comes free. It stays on your server.', {'size': formatSize(files.fold(0, (n, f) => n + f.size))}), confirm: t('Delete'), danger: true)) return;
    if (!mounted) return;
    setState(() {
      stopped = false;
      going = (0, held.length + files.length);
    });
    final gone = <String>{};
    var stayed = 0;
    String? wrong;
    try {
      await Chores.instance.run(ChoreKind.clean, held.length + files.length, (tell) async {
        void said(int done) {
          tell(done);
          if (mounted) setState(() => going = (done, held.length + files.length));
        }

        final sure = <String>[], looks = phone.begin();
        if (held.isNotEmpty) {
          // For good, so that the room is there at once: both sides have read the file before it goes.
          final states = await phone.compare(widget.api, held, twins: twins, known: false, onProgress: said, stop: () => stopped, looks: looks);
          if (stopped) return;
          if (states.values.contains(PhoneSame.away)) {
            wrong = t('KeptBox did not answer. Nothing was deleted.');
            return;
          }
          final changed = await phone.changedSince([for (final e in states.entries) if (e.value.kept) held[e.key]!], looks);
          sure.addAll([for (final e in states.entries) if (e.value.kept && !changed.contains(held[e.key])) held[e.key]!]);
          stayed += states.length - sure.length;
        }
        for (final (assets, toTrash) in [(sure, false), (alone, trash)]) {
          if (assets.isEmpty) continue;
          final went = await phone.take(assets, toTrash, looks), still = await phone.present(assets);
          gone.addAll([for (final a in assets) if (still == null ? went == assets.length : !still.containsKey(a) && !phone.renumbered.containsKey(a)) 'media:$a']);
        }
        if (files.isNotEmpty && !stopped) {
          final r = await FreeUp(widget.api, space.phone!).delete(files, onProgress: (d, _) => said(held.length + d));
          gone.addAll(r.gone);
          stayed += r.kept;
        }
      }, stop: () => stopped = true);
    } on Exception catch (e) {
      wrong = e is ApiError ? e.message : e is PhoneKept ? e.why : t('Something went wrong');
    }
    final freed = [for (final i in all) if (gone.contains(i.key)) i];
    space.took(gone);
    if (!mounted) return;
    setState(() {
      going = null;
      chosen.removeAll(gone);
    });
    final n = freed.length, only = freed.where((i) => !i.safe).length;
    final words = [
      ?wrong,
      if (n > 0) ...[
        if (only < n) t('Deleted from this phone: {n} · {size} freed. The server keeps them.', {'n': formatCount(n - only), 'size': formatSize(freed.fold(0, (s, i) => i.safe ? s + i.size : s))}),
        if (only > 0) trash ? t('Moved to this phone\'s trash: {n}. The server has no copy.', {'n': formatCount(only)}) : t('{n} deleted from this phone.', {'n': formatCount(only)}),
      ] else if (wrong == null) t('Nothing was deleted.'),
      if (stayed > 0) t('Still on this phone: {n}. The server has no identical copy.', {'n': formatCount(stayed)}),
    ];
    say(context, words.join('\n'), kind: wrong != null || stayed > 0 ? Notice.warning : n > 0 ? Notice.success : Notice.info, long: words.length > 1);
  }

  Widget _picture(SpaceItem i) => i.photo != null
      ? PhoneThumb(i.photo!.asset, i.photo!.video, key: ValueKey((i.key, i.photo!.rev)))
      : _FileThumb(phone: space.phone, item: i, key: ValueKey(i.key));

  String _date(SpaceItem i) => i.when <= 0 ? '' : shortDate(context, i.when);

  Widget _tile(int at) {
    final i = list[at];
    final on = chosen.contains(i.key), kb = context.kb;
    return Semantics(
      selected: on,
      label: '${i.name}, ${formatSize(i.size)}',
      child: _held(at, Stack(fit: StackFit.expand, children: [
      Tap(
        key: ValueKey(i.key),
        inkOnTop: true,
        borderRadius: BorderRadius.circular(6),
        onTap: () => _open(i), // always, to look before one chooses; the circle and a long press choose
        child: Stack(fit: StackFit.expand, children: [
          ClipRRect(borderRadius: BorderRadius.circular(6), child: ColoredBox(color: kb.raised, child: _picture(i))),
          if (on) const ChosenFrame(radius: 6),
          Positioned(
            left: 7,
            bottom: 7,
            child: Container(
              padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
              decoration: BoxDecoration(color: const Color(0x99000000), borderRadius: BorderRadius.circular(20)),
              child: Row(mainAxisSize: MainAxisSize.min, children: [
                if (i.kind == Kind.video) const Padding(padding: EdgeInsets.only(right: 3), child: Icon(Icons.play_arrow_rounded, size: 13, color: Colors.white)),
                Text(order == _Order.largest ? formatSize(i.size) : _date(i), style: context.type.labelSmall?.copyWith(color: Colors.white)),
              ]),
            ),
          ),
        ]),
      ),
      // Beside the picture's own touch, not under it.
      Positioned(top: 0, right: 0, child: ChooseCircle(name: i.name, on: on, onTap: () => _flip(i))),
      ])),
    );
  }

  Widget _held(int at, Widget child) => MetaData(
        metaData: at,
        behavior: HitTestBehavior.opaque,
        child: GestureDetector(onLongPressStart: (d) => _hold(at, d.globalPosition), child: child),
      );

  Widget _row(int at) {
    final i = list[at];
    final on = chosen.contains(i.key), kb = context.kb;
    return _held(at, Tap(
      key: ValueKey(i.key),
      onTap: () => _flip(i),
      child: ColoredBox(
        color: on ? kb.accentSoft : Colors.transparent,
        child: Padding(
          padding: const EdgeInsets.fromLTRB(Gap.screen, 5, 6, 5),
          child: Row(children: [
            Tap(label: t('Open'), onTap: () => _open(i), child: ClipRRect(borderRadius: BorderRadius.circular(8), child: SizedBox.square(dimension: 48, child: ColoredBox(color: kb.raised, child: _picture(i))))),
            const SizedBox(width: 12),
            Expanded(
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                FileName(i.name, style: context.type.bodyMedium),
                Row(children: [
                  Icon(i.safe ? LucideIcons.cloudCheck : LucideIcons.smartphone, size: 14, color: i.safe ? kb.success : kb.muted),
                  const SizedBox(width: 4),
                  Flexible(child: Text([i.safe ? t('Also on the server') : t('Only on this phone'), if (_date(i) case final d when d.isNotEmpty) d].join(' · '), maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodySmall)),
                ]),
              ]),
            ),
            const SizedBox(width: 8),
            Text(formatSize(i.size), style: context.type.labelLarge?.copyWith(color: kb.text, fontFeatures: const [FontFeature.tabularFigures()])),
            Checkbox(value: on, onChanged: (_) => _flip(i)),
          ]),
        ),
      ),
    ));
  }

  Widget _chips() {
    final kb = context.kb;
    Widget chip(String label, bool on, VoidCallback tap) => Padding(
          padding: const EdgeInsets.only(right: 8),
          child: ChoiceChip(label: Text(label), selected: on, showCheckmark: false, visualDensity: VisualDensity.compact, side: BorderSide(color: on ? Colors.transparent : kb.line), onSelected: (_) => tap()),
        );
    return SizedBox(
      height: 44,
      child: ListView(scrollDirection: Axis.horizontal, padding: const EdgeInsets.symmetric(horizontal: Gap.screen), children: [
        chip(t('All'), kinds == null, () => setState(() => kinds = null)),
        for (final (kind, label) in [(Kind.video, t('Videos')), (Kind.image, t('Photos')), (Kind.other, t('Files'))])
          if (kinds?.contains(kind) == true || space.all.any((i) => _group(i.kind) == kind && (i.safe || widget.show != PhoneShow.safe))) chip(label, kinds?.contains(kind) ?? false, () => setState(() => kinds = {kind})),
      ]),
    );
  }

  /// Photos that reached the server another way are not known to be there: they are looked for here, where they are of
  /// use, and those found are in the list at once (the owner, 2026-12-24: "21 found" on a row that did nothing).
  Widget _missing() => ListenableBuilder(
        listenable: PhoneMatch.instance,
        builder: (context, _) {
          final m = PhoneMatch.instance;
          return Padding(
            padding: const EdgeInsets.fromLTRB(Gap.screen, 18, Gap.screen, 8),
            child: Column(children: [
              Text(
                m.going
                    ? (m.total == 0 ? t('Looking through the phone…') : t('Comparing with your server: {done} of {total}', {'done': m.done, 'total': m.total}))
                    : m.failed
                        ? t('Could not compare now. Try again later.')
                        : m.ran && m.found > 0
                            ? t('{n} more were found on the server. They are in the list above.', {'n': formatCount(m.found)})
                            : m.ran
                                ? t('The server has no others.')
                                : t('Photos copied to the server from a computer or another app are not in the list yet.'),
                textAlign: TextAlign.center,
                style: context.type.bodySmall,
              ),
              const SizedBox(height: 8),
              if (m.going)
                LinearProgressIndicator(value: m.total == 0 ? null : m.done / m.total, minHeight: 3)
              else
                OutlinedButton.icon(
                  key: const ValueKey('match'),
                  icon: const Icon(LucideIcons.scanSearch, size: 17),
                  label: Text(m.ran ? t('Look again') : t('Look for them')),
                  onPressed: () => unawaited(m.run(widget.api, byHand: true).then((_) => space.look())),
                ),
            ]),
          );
        },
      );

  @override
  Widget build(BuildContext context) {
    final kb = context.kb, list = this.list, picked = _chosen.toList(), bytes = picked.fold(0, (n, i) => n + i.size);
    final all = list.isNotEmpty && list.every((i) => chosen.contains(i.key)), making = widget.show == PhoneShow.safe;
    final width = MediaQuery.sizeOf(context).width, columns = width > 1000 ? 8 : width > 700 ? 5 : 3;
    final bottom = SliverPadding(padding: EdgeInsets.only(bottom: MediaQuery.paddingOf(context).bottom + 24));
    return PopScope(
      canPop: chosen.isEmpty || going != null,
      onPopInvokedWithResult: (popped, _) {
        if (!popped) setState(chosen.clear);
      },
      child: Scaffold(
        appBar: AppBar(
          backgroundColor: chosen.isEmpty ? null : kb.accentSoft,
          leading: chosen.isEmpty || going != null
              ? IconButton(tooltip: t('Back'), icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.maybePop(context))
              : IconButton(tooltip: t('Clear selection'), icon: const Icon(LucideIcons.x), onPressed: () => setState(chosen.clear)),
          titleSpacing: 0,
          title: Text(chosen.isEmpty ? switch (widget.show) { PhoneShow.safe => t('Free up space'), PhoneShow.largest => t('Largest on this phone'), PhoneShow.oldest => t('Oldest on this phone') } : t('{n} selected', {'n': formatCount(chosen.length)})),
          actions: [
            PopupMenuButton<_Order>(
              popUpAnimationStyle: quickMenu,
              tooltip: t('Sort by'),
              icon: const Icon(LucideIcons.arrowDownUp, size: 20),
              onSelected: (o) => setState(() => order = o),
              itemBuilder: (c) => [
                menuLine(c, _Order.largest, LucideIcons.arrowDownWideNarrow, t('Largest first'), on: order == _Order.largest),
                menuLine(c, _Order.oldest, LucideIcons.history, t('Oldest first'), on: order == _Order.oldest),
                menuLine(c, _Order.newest, LucideIcons.calendar, t('Newest first'), on: order == _Order.newest),
              ],
            ),
            if (list.isNotEmpty && going == null)
              all
                  ? IconButton(tooltip: t('Deselect all'), icon: const Icon(LucideIcons.squareMinus), onPressed: () => _choose(chosen.clear))
                  : IconButton(tooltip: t('Select all'), icon: const Icon(LucideIcons.checkCheck), onPressed: () => _choose(() => chosen.addAll([for (final i in list) i.key]))),
          ],
        ),
        body: Stack(children: [
          RefreshIndicator(
            onRefresh: space.look,
            child: CustomScrollView(controller: grid, physics: const AlwaysScrollableScrollPhysics(), slivers: [
              if (making && space.safeCount > 0)
                SliverToBoxAdapter(
                  child: Padding(
                    padding: const EdgeInsets.fromLTRB(Gap.screen, 6, Gap.screen, 6),
                    child: Row(crossAxisAlignment: CrossAxisAlignment.baseline, textBaseline: TextBaseline.alphabetic, children: [
                      Text(formatSize(space.safeBytes), style: context.type.headlineMedium),
                      const SizedBox(width: 10),
                      Expanded(child: Text(t('can go: {n} are on your server too', {'n': formatCount(space.safeCount)}), style: context.type.bodySmall)),
                    ]),
                  ),
                ),
              if (space.all.isNotEmpty) SliverToBoxAdapter(child: _chips()),
              if (list.isEmpty)
                SliverToBoxAdapter(
                  child: space.looking && !space.looked
                      ? const Padding(padding: EdgeInsets.all(60), child: Center(child: CircularProgressIndicator()))
                      : Padding(
                          padding: const EdgeInsets.only(top: 40),
                          child: space.denied
                              ? Empty(icon: LucideIcons.images, title: t('Cannot read photos on this phone'))
                              : making
                                  ? Empty(icon: LucideIcons.circleCheck, title: t('Nothing to free'), body: t('Nothing on this phone is on your server yet, or it has already gone.'))
                                  : Empty(icon: LucideIcons.images, title: t('Nothing here yet')),
                        ),
                )
              else if (making)
                SliverPadding(
                  padding: const EdgeInsets.fromLTRB(3, 4, 3, 0),
                  sliver: SliverGrid.builder(
                    gridDelegate: SliverGridDelegateWithFixedCrossAxisCount(crossAxisCount: columns, mainAxisSpacing: 3, crossAxisSpacing: 3),
                    itemCount: list.length,
                    itemBuilder: (_, i) => _tile(i),
                  ),
                )
              else
                SliverList.builder(itemCount: list.length, itemBuilder: (_, i) => _row(i)),
              if (making && !space.denied && (space.looked || list.isNotEmpty)) SliverToBoxAdapter(child: _missing()),
              bottom,
            ]),
          ),
          if (list.length > 30)
            Positioned.fill(
              child: DateRail(
                controller: grid,
                labelAt: (f) {
                  final i = list[(f * (list.length - 1)).round().clamp(0, list.length - 1)];
                  return order == _Order.largest ? formatSize(i.size) : _date(i);
                },
              ),
            ),
        ]),
        bottomNavigationBar: chosen.isEmpty
            ? null
            : SafeArea(
                child: Padding(
                  padding: const EdgeInsets.fromLTRB(Gap.screen, 8, Gap.screen, 12),
                  child: going == null
                      ? FilledButton.icon(
                          key: const ValueKey('phone-delete'),
                          style: FilledButton.styleFrom(minimumSize: const Size.fromHeight(48), backgroundColor: kb.danger, foregroundColor: Colors.white),
                          icon: const Icon(LucideIcons.trash2, size: 18),
                          label: Text(t('Delete from this phone · {size}', {'size': formatSize(bytes)})),
                          onPressed: _delete,
                        )
                      : Row(children: [
                          Expanded(
                            child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.start, children: [
                              Text(t('Comparing with your server: {done} of {total}', {'done': going!.$1, 'total': going!.$2}), style: context.type.bodySmall),
                              const SizedBox(height: 6),
                              LinearProgressIndicator(value: going!.$1 == 0 || going!.$2 == 0 ? null : going!.$1 / going!.$2, minHeight: 3),
                            ]),
                          ),
                          TextButton(onPressed: () => stopped = true, child: Text(t('Cancel'))),
                        ]),
                ),
              ),
      ),
    );
  }
}

/// A file's own small picture where it is one, and what kind it is otherwise.
class _FileThumb extends StatefulWidget {
  const _FileThumb({super.key, required this.phone, required this.item});
  final FreeUpPhone? phone;
  final SpaceItem item;
  @override
  State<_FileThumb> createState() => _FileThumbState();
}

class _FileThumbState extends State<_FileThumb> {
  late final picture = switch (widget.phone) { final RealFreeUp p => p.picture(widget.item.file!), _ => Future<Uint8List?>.value() };

  @override
  Widget build(BuildContext context) => FutureBuilder(
        future: picture,
        builder: (_, shot) => shot.data != null ? Image.memory(shot.data!, fit: BoxFit.cover) : Center(child: Glyph(widget.item.kind, name: widget.item.name)),
      );
}
