import 'dart:io';
import 'dart:math';
import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../api.dart';
import '../audio.dart';
import '../i18n.dart';
import '../offline.dart';
import '../share_in.dart' show platform;
import '../transfers.dart';
import '../ui/file_badge.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'files.dart';
import 'folder_picker.dart' show pickFolderAt;
import 'share_targets.dart';
import 'share_sheet.dart' show linkPage;
import 'home.dart' show timeAgo;
import 'sections.dart' show emptyList, formatDate;
import 'shell.dart' show App, guard, navRoom, say, Notice;
import 'player.dart';
import 'viewer.dart' show LocalViewer;

/// One thing on this phone: a kept file or folder, or a file saved to Downloads.
class _Item {
  _Item.root(OfflineRoot this.root, OfflineFile? single, int this.size, this.when)
      : kept = single,
        saved = null,
        name = root.name,
        key = 'root:${root.id}';
  _Item.kept(OfflineFile this.kept, this.when)
      : root = null,
        saved = null,
        name = kept.name,
        size = kept.size,
        key = 'file:${kept.id}';
  _Item.saved(SavedFile this.saved)
      : root = null,
        kept = null,
        name = saved.name,
        size = saved.size,
        when = saved.when,
        key = 'saved:${saved.at}';

  final OfflineRoot? root;
  final OfflineFile? kept;
  final SavedFile? saved;
  final String name, key;
  final int? size;
  final int when;

  bool get isFolder => root?.isDir ?? false;
  bool get alone => root?.alone ?? false; // the server has it no more

  /// As a file of the server, to be drawn as My files draws one.
  Node get node => kept?.node(when: when) ?? Node(root?.id ?? key, name, isFolder, size ?? 0, saved?.mime, 0, when);

  /// The same thing as the player knows it.
  String get songId => kept?.id ?? key;
  Node get song => Node(songId, name, false, size ?? 0, kept?.mime ?? saved?.mime, kept?.rev ?? 0, 0);
  Kind get kind => isFolder ? Kind.folder : kindOfName(name, kept?.mime ?? saved?.mime ?? '');
}

/// What is on this phone, with or without a connection, looked at and chosen the way files are.
class SavedScreen extends StatefulWidget {
  const SavedScreen({super.key, this.api, this.folder, this.app});
  final Api? api; // none when the server cannot be reached
  final App? app; // the same, for what goes back to the server
  final OfflineRoot? folder; // a kept folder, opened
  @override
  State<SavedScreen> createState() => _SavedScreenState();
}

class _SavedScreenState extends State<SavedScreen> {
  List<SavedFile>? files;
  late final view = ViewChoice('phone-grid', onChange: () {
    if (mounted) setState(() {});
  });
  String get sortKey => SortOrder.instance.key; // the same order as My files, following it at once
  bool get descending => SortOrder.instance.down;
  final selected = <String>{};
  final area = GlobalKey();
  int? anchor;
  Set<String> before = {};
  final range = RangeChoice(); // chosen when the finger went down
  final scroll = ScrollController();
  String? query; // typed into the search of this list; null when it is not open
  final _leaving = <String>{}; // deleted, gone from the list at once while the phone deletes them

  Offline get o => Offline.instance;

  @override
  void initState() {
    super.initState();
    view.load();
    _load();
    SortOrder.instance.addListener(_resort);
    SavedFiles.changes.addListener(_load);
    SortOrder.instance.load();
  }

  void _resort() {
    if (mounted) setState(() {});
  }

  @override
  void dispose() {
    SortOrder.instance.removeListener(_resort);
    SavedFiles.changes.removeListener(_load);
    scroll.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    final all = widget.folder == null ? await SavedFiles.all(includeChosen: true) : <SavedFile>[];
    if (mounted) setState(() => files = all);
  }

  List<_Item> get items {
    final folder = widget.folder;
    final out = <_Item>[
      if (folder != null)
        for (final f in o.filesOf(folder.id)) _Item.kept(f, folder.checked ?? 0)
      else ...[
        for (final r in o.roots) _Item.root(r, r.isDir || o.filesOf(r.id).isEmpty ? null : o.filesOf(r.id).first, o.filesOf(r.id).fold<int>(0, (n, f) => n + f.size), r.checked ?? 0),
        for (final f in files ?? const <SavedFile>[]) _Item.saved(f),
      ],
    ];
    out.removeWhere((x) => _leaving.contains(x.key));
    final wanted = query?.trim().toLowerCase() ?? '';
    if (wanted.isNotEmpty) out.removeWhere((x) => !x.name.toLowerCase().contains(wanted));
    out.sort((a, b) {
      if (a.isFolder != b.isFolder) return a.isFolder ? -1 : 1;
      final c = switch (sortKey) {
        'size' => (a.size ?? 0).compareTo(b.size ?? 0),
        'date' => a.when.compareTo(b.when),
        'type' => byType(a.name, b.name),
        _ => a.name.toLowerCase().compareTo(b.name.toLowerCase()),
      };
      return descending ? -c : c;
    });
    return out;
  }

  File? _fileOf(_Item x) => x.kept == null ? null : o.pathOf(x.kept!);

  // The way the file is known to Android, to hand it to another app.
  String? _address(_Item x) => x.saved?.at ?? _fileOf(x)?.path;

  Future<void> _open(_Item x) async {
    final root = x.root;
    if (x.isFolder && root != null) {
      await Navigator.push(context, MaterialPageRoute(builder: (_) => SavedScreen(api: widget.api, folder: root, app: widget.app)));
    } else if (x.kind == Kind.audio) {
      await _play(x);
    } else if (x.kept case final f?) {
      await openKept(context, f, api: widget.api);
    } else if (x.saved case final f?) {
      await _openSaved(f);
    }
  }

  static Uri _uriOf(SavedFile f) => f.at.startsWith('content:') ? Uri.parse(f.at) : Uri.file(f.at);

  // A song plays here, from the phone, and the songs of this list follow it, in the order they are in.
  Future<void> _play(_Item x) async {
    if (x.saved case final f?) {
      if (await SavedFiles.path(f) == null) return _gone(f);
    }
    final songs = [for (final y in items) if (!y.isFolder && y.kind == Kind.audio && (y.kept != null || y.saved != null)) y];
    final local = {
      for (final y in songs)
        if (y.saved case final f?) y.songId: _uriOf(f) else if (y.kept case final k?) y.songId: Uri.file(o.pathOf(k).path),
    };
    final onlyHere = {for (final y in songs) if (y.saved != null) y.songId};
    if (!mounted) return;
    await guard(context, () => Music.instance.play(widget.api, [for (final y in songs) y.song], x.song, local: local, onlyHere: onlyHere));
    if (mounted) await openPlayer(context);
  }

  Future<void> _gone(SavedFile f) async {
    await SavedFiles.forget(f);
    await _load();
    if (mounted) say(context, t('This file is no longer on the phone.'), kind: Notice.warning);
  }

  // What KeptBox can show it shows itself, as it does with a connection: a picture, a PDF, a text, a
  // film. Anything else goes to an app that knows it, and so does everything when [outside] is asked.
  Future<void> _openSaved(SavedFile f, {bool outside = false}) async {
    final kind = kindOfName(f.name, f.mime ?? '');
    if (!outside && const [Kind.image, Kind.pdf, Kind.text, Kind.video].contains(kind)) {
      final at = await SavedFiles.path(f);
      if (at == null) return _gone(f);
      if (!mounted) return;
      // Over everything, the tab bar too, as a file opened from My files: the film has its bar.
      await Navigator.of(context, rootNavigator: true).push(MaterialPageRoute(builder: (_) => LocalViewer(file: File(at), name: f.name, kind: kind, date: DateTime.fromMillisecondsSinceEpoch(f.date ?? f.when))));
      return;
    }
    if (await SavedFiles.open(f)) return;
    await SavedFiles.forget(f);
    await _load();
    if (mounted) say(context, t('This file is no longer on the phone.'), kind: Notice.warning);
  }

  Future<void> _share(List<_Item> chosen) async {
    final addresses = [for (final x in chosen) ?_address(x)];
    if (addresses.isEmpty) return;
    final api = widget.api;
    final files = [for (final x in chosen) if (_address(x) != null) x.node];
    final own = api != null && chosen.every((x) => x.kept != null) && files.every((n) => n.canOwnLink);
    await shareTargets(context, files,
      link: own ? () => linkPage(context, api, files, open: true) : null,
      checkLink: own ? () => api.canLinkNodes(files) : null,
      prepare: (send, _, _) => send(addresses),
    );
  }

  Future<void> _openWith(_Item x) async {
    if (x.saved case final f?) return _openSaved(f, outside: true);
    if (_fileOf(x) case final file?) {
      if (!await openOutside(file, mime: x.kept?.mime) && mounted) say(context, t('No app on this phone opens this file.'), kind: Notice.warning);
    }
  }

  Future<void> _saveAs(_Item x) async {
    final f = x.kept;
    if (f == null) return;
    await guard(context, () => Transfers.instance.saveCopyAs(f.node(), () async => o.pathOf(f)));
  }

  // A file of a kept folder stays with the folder: the folder is what was asked for.
  bool _canRemove(_Item x) => x.root != null || x.saved != null;

  Future<void> _remove(List<_Item> chosen) async {
    final gone = chosen.where(_canRemove).toList();
    if (gone.isEmpty) return;
    final room = gone.fold<int>(0, (n, x) => n + (x.size ?? 0)), last = [for (final x in gone) if (x.alone) x];
    final sure = await askSure(
      context,
      title: gone.length == 1 ? t('Delete from this phone?') : t('Delete {n} from this phone?', {'n': gone.length}),
      body: last.length == 1
          ? t('{name} is no longer found on your server. This may be the last copy.', {'name': last.single.name})
          : last.isNotEmpty
          ? t('{n} of these are no longer found on your server. They may be the last copies.', {'n': last.length})
          : gone.any((x) => x.saved != null) // which file of the server it was is not known, nor whether that is still there
          ? t('What is on your server stays as it is.')
          : gone.length == 1 ? t('{name} stays on your server.', {'name': gone.single.name}) : t('{size} comes free. It stays on your server.', {'size': formatSize(room)}),
      confirm: t('Delete'),
      danger: true,
    );
    if (!sure) return;
    setState(selected.clear);
    await _delete(gone);
  }

  // The server has it no more: it goes there again, where the person says, and stays here as that one.
  Future<void> _giveBack(App app, OfflineRoot root) async {
    final to = await pickFolderAt(context, app, title: t('Upload to…'), action: t('Upload here'), shared: (r) => r.add);
    if (to == null || !mounted) return;
    await guard(context, () => o.giveBack(app.api, root, to.$1, (f, into, there) => Transfers.instance.upload(app.api, o.pathOf(f), into, name: f.name, there: there)));
  }

  // Gone from the list at once, as anywhere: deleting a big file takes the phone a while.
  Future<void> _delete(List<_Item> gone) async {
    var stays = false;
    setState(() => _leaving.addAll(gone.map((x) => x.key)));
    try {
      for (final x in gone) {
        if (x.root case final r?) await o.drop(r.id);
        if (x.saved case final f?) stays = !await SavedFiles.delete(f) || stays;
      }
    } finally {
      await _load();
      if (mounted) setState(() => _leaving.removeAll(gone.map((x) => x.key)));
      if (stays && mounted) say(context, t('Something went wrong'), kind: Notice.warning);
    }
  }

  void _menu(_Item x) => showPanel(context, (c) {
        return StatefulBuilder(builder: (c, set) {
          void act(Future<void> Function() work) {
            Navigator.pop(c);
            work();
          }

          final root = x.root, api = widget.api;
          return Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.start, children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(22, 2, 8, 6),
              child: Row(children: [
                Expanded(child: FileName(x.name, style: c.type.titleMedium)),
                IconButton(tooltip: t('Details'), icon: Icon(LucideIcons.info, size: 20, color: c.kb.muted), onPressed: () => act(() async => _details(x))),
              ]),
            ),
            if (!x.isFolder) ...[
              Row2(icon: LucideIcons.share2, title: t('Share'), chevron: false, onTap: () => act(() => _share([x]))),
              Row2(icon: LucideIcons.externalLink, title: t('Open with another app'), chevron: false, onTap: () => act(() => _openWith(x))),
              if (x.kept != null) Row2(icon: LucideIcons.folderDown, title: t('Save as…'), chevron: false, onTap: () => act(() => _saveAs(x))),
            ],
            if (root != null) ...[
              if (x.alone && widget.app != null) Row2(icon: LucideIcons.upload, title: t('Upload to…'), chevron: false, onTap: () => act(() => _giveBack(widget.app!, root))),
              if (api != null) Row2(icon: LucideIcons.refreshCw, title: t('Refresh'), chevron: false, onTap: () => act(() async => guard(context, () => o.sync(api, only: root.id)))),
              Row2(
                icon: LucideIcons.wifi,
                title: t('Update by itself on Wi-Fi'),
                subtitle: t('Off: it stays as it is until you refresh it.'),
                trailing: Switch(
                  value: root.auto,
                  onChanged: (v) async {
                    await o.setAuto(root.id, v);
                    set(() {});
                  },
                ),
              ),
            ],
            if (_canRemove(x))
              Row2(
                icon: LucideIcons.smartphone,
                title: t('Remove from this phone'),
                subtitle: x.alone
                    ? t('No longer found on your server. This may be the last copy.')
                    : x.saved != null
                    ? t('What is on your server stays as it is.')
                    : t('{size} comes free. It stays on your server.', {'size': formatSize(x.size ?? 0)}),
                color: c.kb.danger,
                chevron: false,
                onTap: () => act(() => x.alone ? _remove([x]) : _delete([x])),
              ),
            const SizedBox(height: 10),
          ]);
        });
      });



  void _tap(_Item x) {
    if (selected.isEmpty) {
      _open(x);
    } else {
      setState(() => selected.contains(x.key) ? selected.remove(x.key) : selected.add(x.key));
    }
  }

  // The item under a finger: each carries its place in the list.
  int? _indexAt(Offset global) {
    final box = area.currentContext?.findRenderObject() as RenderBox?;
    if (box == null) return null;
    final hit = BoxHitTestResult();
    box.hitTest(hit, position: box.globalToLocal(global));
    for (final e in hit.path) {
      final target = e.target;
      if (target is RenderMetaData && target.metaData is int) return target.metaData as int;
    }
    return null;
  }

  void _dragTo(int? i, List<_Item> all) {
    final from = anchor;
    if (i == null || from == null) return;
    setState(() {
      selected
        ..clear()
        ..addAll(before)
        ..addAll([for (var k = min(from, i); k <= max(from, i); k++) all[k].key]);
    });
  }

  Widget _picture(_Item x, double size, {bool fill = false}) => _PhonePicture(key: ValueKey(x.key), item: x, file: _fileOf(x), api: widget.api ?? App.current?.api, size: size, fill: fill);

  Widget _progress(_Item x) => switch (x.root == null ? null : o.progress[x.root!.id]) {
        final coming? => Padding(padding: const EdgeInsets.symmetric(horizontal: 12), child: SizedBox.square(dimension: 20, child: CircularProgressIndicator(strokeWidth: 2.5, value: coming, backgroundColor: context.kb.raised))),
        _ => selected.isNotEmpty ? const SizedBox(width: 12) : IconButton(tooltip: t('More actions'), icon: Icon(LucideIcons.ellipsisVertical, size: 18, color: context.kb.faint), onPressed: () => _menu(x)),
      };

  // What a row says under the name: as in My files, its size and date. Where it is kept and when it
  // was last brought up to date are in its details.
  String _line(_Item x) {
    final size = formatSize(x.size ?? 0);
    if (x.isFolder) return '${t('{n} files', {'n': o.filesOf(x.root!.id).length})} · $size';
    return x.saved != null ? '$size · ${formatDate(context, x.when)}' : size;
  }

  // The rows and tiles of My files, with the phone's own pictures: every list of files alike.
  Widget _tile(_Item x, bool chosen, {required bool divideAfter}) => FileTile(
        divideAfter: divideAfter,
        api: null,
        node: x.node,
        picture: _picture(x, 0, fill: true),
        marks: false,
        large: view.large,
        detail: _line(x),
        selected: chosen,
        selecting: selected.isNotEmpty,
        onTap: () => _tap(x),
        action: o.progress[x.root?.id] != null ? _progress(x) : null,
        onMenu: () => _menu(x),
      );

  Widget _card(_Item x, bool chosen) => FileCard(
        api: null,
        node: x.node,
        picture: _picture(x, 0, fill: true),
        marks: false,
        selected: chosen,
        onTap: () => _tap(x),
        onMenu: selected.isEmpty ? () => _menu(x) : null,
      );

  void _details(_Item x) {
    final root = x.root, checked = root?.checked;
    final rows = <(String, String)>[
      (t('Where'), x.saved != null ? savedIn.where : x.root != null ? t('Kept offline') : t('Kept with its folder')),
      (t('Size'), formatSize(x.size ?? 0)),
      if (root != null && root.isDir) (t('Files'), '${o.filesOf(root.id).length}'),
      if (x.alone) (t('Server'), t('No longer found on your server. This may be the last copy.')),
      if (root != null) (t('Updated'), checked == null ? t('Not updated yet') : timeAgo(DateTime.fromMillisecondsSinceEpoch(checked))),
      if (root != null) (t('Updates'), root.auto ? t('By itself on Wi-Fi') : t('By hand')),
      if (x.saved != null) (t('Saved'), formatDate(context, x.when)),
    ];
    showPanel(context, (c) => Padding(
          padding: const EdgeInsets.fromLTRB(22, 2, 22, 22),
          child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.start, children: [
            Padding(padding: const EdgeInsets.only(bottom: 10), child: FileName(x.name, style: c.type.titleMedium)),
            for (final (label, value) in rows)
              Padding(padding: const EdgeInsets.symmetric(vertical: 5), child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: [SizedBox(width: 90, child: Text(label, style: c.type.bodySmall)), Expanded(child: Text(value, style: c.type.bodyMedium))])),
          ]),
        ));
  }

  PreferredSizeWidget _bar(List<_Item> all) {
    if (selected.isNotEmpty) {
      final chosen = all.where((x) => selected.contains(x.key)).toList();
      return AppBar(
        backgroundColor: context.kb.accentSoft,
        leading: IconButton(tooltip: t('Clear selection'), icon: const Icon(LucideIcons.x), onPressed: () => setState(selected.clear)),
        titleSpacing: 0,
        title: Text(t('{n} selected', {'n': selected.length})),
        actions: [
          if (selected.length < all.length)
            IconButton(tooltip: t('Select all'), icon: const Icon(LucideIcons.checkCheck), onPressed: () => setState(() => selected.addAll(all.map((x) => x.key))))
          else
            IconButton(tooltip: t('Deselect all'), icon: const Icon(LucideIcons.squareMinus), onPressed: () => setState(selected.clear)),
          if (chosen.any((x) => !x.isFolder)) IconButton(tooltip: t('Share'), icon: const Icon(LucideIcons.share2, size: 21), onPressed: () => _share(chosen.where((x) => !x.isFolder).toList())),
          if (chosen.any(_canRemove)) IconButton(tooltip: t('Delete'), icon: Icon(LucideIcons.trash2, color: context.kb.danger), onPressed: () => _remove(chosen)),
        ],
      );
    }
    final api = widget.api;
    if (query != null) {
      // Searching this list: what is typed narrows it at once, with no server asked.
      return AppBar(
        toolbarHeight: 64,
        leading: IconButton(tooltip: MaterialLocalizations.of(context).backButtonTooltip, icon: const Icon(LucideIcons.chevronLeft), onPressed: () => setState(() => query = null)),
        titleSpacing: 0,
        title: TextField(
          autofocus: true,
          textInputAction: TextInputAction.search,
          decoration: InputDecoration(hintText: t('Search on this phone'), border: InputBorder.none, enabledBorder: InputBorder.none, focusedBorder: InputBorder.none, filled: false),
          onChanged: (v) => setState(() => query = v),
        ),
      );
    }
    return AppBar(
      toolbarHeight: 64,
      leading: IconButton(icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.pop(context)),
      titleSpacing: 0,
      title: Text(widget.folder?.name ?? t('On this phone'), maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.titleLarge),
      actions: [
        IconButton(tooltip: t('Search on this phone'), icon: const Icon(LucideIcons.search, size: 21), onPressed: () => setState(() => query = '')),
        if (api != null && o.roots.isNotEmpty) IconButton(tooltip: o.syncing ? t('Refreshing…') : t('Refresh'), icon: const Icon(LucideIcons.refreshCw, size: 20), onPressed: o.syncing ? null : () => guard(context, () => o.sync(api))),
        ViewMenu(view: view),
        IconButton(
          tooltip: t('Sort by'),
          icon: const Icon(LucideIcons.arrowDownUp, size: 21),
          onPressed: () => showSortMenu(context, () => (sortKey, descending), (key, down) => SortOrder.instance.set(key, down)),
        ),
        const SizedBox(width: 6),
      ],
    );
  }

  Widget _body(List<_Item> all) {
    if (all.isEmpty && (query ?? '').trim().isNotEmpty) return emptyList(t('Nothing found'), LucideIcons.search);
    if (all.isEmpty) return emptyList(savedIn.empty, LucideIcons.download);
    Widget place(int i, Widget child) => MetaData(metaData: i, behavior: HitTestBehavior.opaque, child: child);
    final Widget shown;
    if (view.grid) {
      shown = GridView.builder(
        controller: scroll,
        physics: const AlwaysScrollableScrollPhysics(),
        padding: fileGridPadding.copyWith(bottom: navRoom(context) + 40),
        gridDelegate: fileGrid(context, view.columns),
        itemCount: all.length,
        itemBuilder: (_, i) => place(i, _card(all[i], selected.contains(all[i].key))),
      );
    } else {
      shown = ListView.builder(
        controller: scroll,
        physics: const AlwaysScrollableScrollPhysics(),
        padding: EdgeInsets.only(top: 4, bottom: navRoom(context) + 40),
        itemCount: all.length,
        itemBuilder: (_, i) => place(i, _tile(all[i], selected.contains(all[i].key), divideAfter: i < all.length - 1)),
      );
    }
    return PinchColumns(
      columns: view.columns,
      most: 5,
      onChange: view.setColumns,
      // Hold one to choose it, and move the finger to choose all between.
      child: GestureDetector(
        key: area,
        onLongPressStart: (d) {
          final i = _indexAt(d.globalPosition);
          if (i == null) return;
          anchor = i;
          // A second hold with something chosen chooses all between, as in My files.
          if (range.hold([for (final x in all) x.key], i, selected)) {
            before = {...selected};
            setState(() {});
            return;
          }
          before = {...selected};
          _dragTo(i, all);
        },
        onLongPressMoveUpdate: (d) => _dragTo(_indexAt(d.globalPosition), all),
        // The handle of My files, saying the same things.
        child: listHandle(scroll, shown, (c, f) {
          final x = all[(f * (all.length - 1)).round()];
          return switch (sortKey) {
            'type' => endingOf(x.name).toUpperCase(),
            'size' => formatSize(x.size ?? 0),
            'date' => MaterialLocalizations.of(c).formatMonthYear(DateTime.fromMillisecondsSinceEpoch(x.when)),
            _ => x.name.isEmpty ? '' : x.name.characters.first.toUpperCase(),
          };
        }),
      ),
    );
  }

  @override
  Widget build(BuildContext context) => ListenableBuilder(
        listenable: o,
        builder: (context, _) {
          final all = items;
          selected.removeWhere((k) => !all.any((x) => x.key == k));
          return PopScope(
            canPop: selected.isEmpty && query == null,
            onPopInvokedWithResult: (popped, _) {
              // Back ends a selection first, then the search, and only then leaves.
              if (popped) return;
              setState(() {
                if (selected.isNotEmpty) {
                  selected.clear();
                } else {
                  query = null;
                }
              });
            },
            child: Scaffold(
              appBar: _bar(all),
              body: files == null
                  ? const SizedBox()
                  : widget.api == null
                      ? _body(all)
                      : RefreshIndicator(onRefresh: () async => guard(context, () => o.sync(widget.api!)), child: _body(all)),
            ),
          );
        },
      );
}

/// A picture of what is on the phone: from the file itself where that can be read here, from what
/// Android makes of it for one in Downloads, or from the server for a kept film or PDF.
class _PhonePicture extends StatelessWidget {
  const _PhonePicture({super.key, required this.item, required this.file, required this.api, required this.size, this.fill = false});
  final _Item item;
  final File? file;
  final Api? api;
  final double size;
  final bool fill;

  static final _shots = <String, Future<Uint8List?>>{};

  static Future<Uint8List?> _shotOf(String at) => _shots[at] ??= () async {
        try {
          return await platform.invokeMethod<Uint8List>('savedThumbnail', {'at': at});
        } on Exception {
          return null;
        }
      }();

  Widget _fallback(BuildContext context) => fill
      ? Container(
          decoration: BoxDecoration(color: context.kb.raised, borderRadius: BorderRadius.circular(5.5)),
          child: LayoutBuilder(builder: (_, box) => Center(child: FileBadge(item.kind, name: item.name, size: box.biggest.shortestSide * .6))),
        )
      : Glyph(item.kind, size: size, name: item.name);

  Widget _frame(Widget picture) => ClipRRect(borderRadius: BorderRadius.circular(filePictureRadius), child: fill ? picture : SizedBox.square(dimension: size, child: picture));

  @override
  Widget build(BuildContext context) {
    final kept = item.kept, saved = item.saved, local = file;
    if (local != null && item.kind == Kind.image) {
      final pixels = previewPixels(fill ? MediaQuery.sizeOf(context).width / 2 : size, MediaQuery.devicePixelRatioOf(context));
      return _frame(Image.file(local, fit: BoxFit.cover, cacheWidth: pixels, errorBuilder: (c, _, _) => _fallback(c)));
    }
    if (kept != null && api != null && (item.kind == Kind.video || item.kind == Kind.pdf)) {
      final node = kept.node();
      return Preview(api: api!, node: node, size: size == 0 ? 44 : size, fill: fill, radius: filePictureRadius);
    }
    if (saved != null && (item.kind == Kind.image || item.kind == Kind.video || item.kind == Kind.pdf)) {
      return FutureBuilder(
        future: _shotOf(saved.at),
        builder: (c, shot) => shot.data == null ? _fallback(c) : _frame(Image.memory(shot.data!, fit: BoxFit.cover, gaplessPlayback: true)),
      );
    }
    return _fallback(context);
  }
}

/// Opens a kept file from the phone. With the server there it has the file's actions too.
Future<void> openKept(BuildContext context, OfflineFile f, {Api? api}) async {
  final file = Offline.instance.pathOf(f), kind = kindOfName(f.name, f.mime ?? '');
  if (const [Kind.image, Kind.pdf, Kind.text, Kind.video].contains(kind)) {
    final node = api == null ? null : f.node();
    await Navigator.of(context, rootNavigator: true).push(MaterialPageRoute(builder: (_) => LocalViewer(file: file, name: f.name, kind: kind, api: api, node: node, date: f.date == null ? null : DateTime.fromMillisecondsSinceEpoch(f.date!))));
  } else {
    if (!await openOutside(file, mime: f.mime) && context.mounted) say(context, t('No app on this phone opens this file.'), kind: Notice.warning);
  }
}
