import 'dart:async';
import 'dart:io';
import 'dart:math';

import 'package:flutter/material.dart';
import 'package:flutter_cache_manager/flutter_cache_manager.dart';
import '../cache_limit.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:path_provider/path_provider.dart';

import '../api.dart';
import '../chores.dart';
import '../disks.dart';
import '../favorites.dart';
import '../i18n.dart';
import '../offline.dart';
import '../phone_match.dart';
import '../phone_space.dart';
import '../share_in.dart' show platform;
import '../transfers.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import '../vault.dart' show safeName;
import 'files.dart';
import 'free_up.dart';
import 'actions.dart' show pickFolder;
import 'people_filter.dart';
import 'phone_files.dart' show SavedScreen;
import 'clean_photos.dart';
import 'photos.dart' show dayOf, PhotoSource, PhotosScreen;
import 'viewer.dart' show openFile;
import 'shell.dart' show App, guard, navRoom, notBack, say, Notice, noticeBar;
import '../media_exclusions.dart';
import '../network_wait.dart' show unreachable;
import '../phone.dart' show RealPhone;
import '../went_wrong.dart';

export 'phone_files.dart' show SavedScreen, openKept;

String formatDate(BuildContext context, int ms) {
  final d = DateTime.fromMillisecondsSinceEpoch(ms);
  return MaterialLocalizations.of(context).formatShortDate(d);
}


/// A page that loads something and shows it, with pull to refresh.
class Loaded<T> extends StatefulWidget {
  const Loaded({super.key, required this.title, required this.load, required this.build, this.empty, this.actions, this.parts, this.icon = LucideIcons.inbox});
  final String title;
  final IconData icon; // in the place of a list that did not come
  final List<Widget> Function(BuildContext, T?, VoidCallback reload)? actions;
  final Future<T> Function() load;
  /// A big list in parts instead (K901): drawn as each part comes, the first at once.
  final Stream<T> Function()? parts;
  final Widget Function(BuildContext, T, VoidCallback reload) build;
  final String? empty;
  @override
  State<Loaded<T>> createState() => _LoadedState<T>();
}

class _LoadedState<T> extends State<Loaded<T>> with ThereAgain {
  T? data; // stays while it is asked for again, and when that fails
  bool more = false; // a part of it is here, and the rest on its way
  StreamSubscription<T>? _coming;

  @override
  void initState() {
    super.initState();
    _reload();
  }

  @override
  void dispose() {
    unawaited(_coming?.cancel());
    super.dispose();
  }

  @override
  Future<void> loadAgain() async => _reload();

  void _reload() {
    if (!mounted) return;
    unawaited(_coming?.cancel());
    _coming = (widget.parts?.call() ?? widget.load().asStream()).listen(
      (got) => setState(() {
        data = got;
        more = true;
        failed = null;
      }),
      onError: (Object e, StackTrace stack) {
        final said = wordsFor(e, stack);
        setState(() {
          more = false;
          failed = data == null ? e : null;
        });
        if (data != null && !unreachable(e) && mounted) say(context, said, kind: Notice.error);
      },
      onDone: () => setState(() => more = false),
      cancelOnError: true,
    );
  }

  @override
  Widget build(BuildContext context) => Scaffold(
        appBar: AppBar(
          leading: IconButton(icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.maybePop(context)),
          titleSpacing: 0,
          title: Text(widget.title, maxLines: 1, overflow: TextOverflow.ellipsis),
          actions: widget.actions?.call(context, data, _reload),
          // More still coming (K901): a thin line says so under the bar.
          bottom: more
              ? const PreferredSize(preferredSize: Size.fromHeight(2), child: LinearProgressIndicator(key: ValueKey('more-coming'), minHeight: 2))
              : null,
        ),
        body: RefreshIndicator(
          onRefresh: () async => _reload(),
          child: failed != null
              ? ListView(children: [SizedBox(height: 380, child: notLoaded(failed!, widget.icon, _reload))])
              : data == null
                  ? const Center(child: CircularProgressIndicator())
                  : widget.build(context, data as T, _reload),
        ),
      );
}

Widget emptyList(String text, [IconData icon = LucideIcons.inbox]) => ListView(children: [SizedBox(height: 380, child: Empty(icon: icon, title: text))]);

EdgeInsets _listPadding(BuildContext context) => EdgeInsets.only(top: 4, bottom: navRoom(context) + 90);

class TrashScreen extends StatelessWidget {
  const TrashScreen({super.key, required this.api});
  final Api api;

  @override
  Widget build(BuildContext context) => Loaded<List<Node>>(
        title: t('Trash'),
        icon: LucideIcons.trash2,
        load: api.trashList,
        parts: api.trashInParts,
        actions: (c, items, reload) => [
          if (items != null && items.isNotEmpty) EmptyTrashButton(api: api, count: items.length, onDone: reload),
        ],
        build: (c, items, reload) => Column(children: [
          DeletingLine(api: api),
          Expanded(child: items.isEmpty ? emptyList(t('Trash is empty'), LucideIcons.trash2) : _TrashList(api: api, items: items, reload: reload)),
        ]),
      );
}

/// Goes up when something was deleted for good just now: what shows how far that is looks.
final deletedNow = ValueNotifier(0);

/// What was deleted for good is gone from the trash at once, and its files go in the background: while that
/// goes on this says how far it is. With nothing under way it takes no room.
class DeletingLine extends StatefulWidget {
  const DeletingLine({super.key, required this.api});
  final Api api;
  @override
  State<DeletingLine> createState() => _DeletingLineState();
}

class _DeletingLineState extends State<DeletingLine> {
  ({int files, int done})? now;
  Timer? next;

  @override
  void initState() {
    super.initState();
    deletedNow.addListener(_soon);
    _look();
  }

  @override
  void dispose() {
    deletedNow.removeListener(_soon);
    next?.cancel();
    super.dispose();
  }

  // A moment later, not at once: a few files are gone by then, and a line that only flashes tells nothing.
  void _soon() {
    next?.cancel();
    next = Timer(const Duration(milliseconds: 500), _look);
  }

  Future<void> _look() async {
    var got = now;
    try {
      got = await widget.api.deleting();
    } on ApiError {
      // Not reachable for a moment: asked again below if it was under way.
    }
    if (!mounted) return;
    if (now != null && got == null) Transfers.instance.arrived.value++; // what is free has changed
    setState(() => now = got);
    if (got == null) return;
    next?.cancel();
    next = Timer(const Duration(seconds: 1), _look);
  }

  @override
  Widget build(BuildContext context) {
    final at = now;
    if (at == null) return const SizedBox();
    return Container(
      key: const ValueKey('deleting'),
      width: double.infinity,
      margin: const EdgeInsets.fromLTRB(Gap.screen, 4, Gap.screen, 10),
      padding: const EdgeInsets.fromLTRB(14, 12, 14, 14),
      decoration: BoxDecoration(color: context.kb.raised, borderRadius: BorderRadius.circular(14)),
      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
        Text(at.files == 0 ? t('Deleting for good…') : t('Deleting for good: {done} of {total} files', {'done': at.done, 'total': at.files}), style: context.type.titleSmall),
        const SizedBox(height: 2),
        Text(t('This goes on by itself on your server. You can use the app as usual, or close it.'), style: context.type.bodySmall),
        const SizedBox(height: 10),
        ClipRRect(
          borderRadius: BorderRadius.circular(3),
          child: LinearProgressIndicator(value: at.files == 0 ? null : (at.done / at.files).clamp(0.0, 1.0), minHeight: 6, backgroundColor: context.kb.line),
        ),
      ]),
    );
  }
}

/// A folder in the trash, opened (K815): what it holds, to bring back one by one or many at once. What
/// comes back goes to its place, its folders made again there.
class TrashFolderScreen extends StatelessWidget {
  const TrashFolderScreen({super.key, required this.api, required this.folder});
  final Api api;
  final Node folder;
  @override
  Widget build(BuildContext context) => Loaded<List<Node>>(
        title: folder.name,
        load: () => api.trashChildren(folder.id),
        build: (c, items, reload) => items.isEmpty ? emptyList(t('This folder is empty'), LucideIcons.folderOpen) : _TrashList(api: api, items: items, reload: reload, inside: true),
      );
}

/// Asks, then empties, saying it is working until the server has answered; everything showing how full the
/// trash is hears of it. How far the files' own deleting is, [DeletingLine] says.
class EmptyTrashButton extends StatefulWidget {
  const EmptyTrashButton({super.key, required this.api, required this.count, required this.onDone});
  final Api api;
  final int count;
  final VoidCallback onDone;
  @override
  State<EmptyTrashButton> createState() => _EmptyTrashButtonState();
}

class _EmptyTrashButtonState extends State<EmptyTrashButton> {
  bool busy = false;

  Future<void> _empty() async {
    final sure = await askSure(context, title: t('Empty the trash?'), body: t('All {n} items will be deleted permanently. This cannot be undone.', {'n': widget.count}), confirm: t('Empty trash'), danger: true);
    if (!sure || !mounted) return;
    setState(() => busy = true);
    final done = await guard(context, () => Chores.instance.run(ChoreKind.emptyTrash, 0, (_) => widget.api.emptyTrash()));
    deletedNow.value++;
    Transfers.instance.arrived.value++;
    if (!mounted) return;
    setState(() => busy = false);
    if (done) say(context, t('Trash emptied'), kind: Notice.success);
    widget.onDone();
  }

  @override
  Widget build(BuildContext context) => busy
      ? Padding(
          padding: const EdgeInsets.symmetric(horizontal: 14),
          child: Row(mainAxisSize: MainAxisSize.min, children: [
            const SizedBox.square(dimension: 16, child: CircularProgressIndicator(strokeWidth: 2)),
            const SizedBox(width: 10),
            Text(t('Emptying…'), style: context.type.labelMedium?.copyWith(color: context.kb.muted)),
          ]),
        )
      : TextButton(onPressed: _empty, child: Text(t('Empty trash'), style: TextStyle(color: context.kb.danger)));
}

/// What is in the trash, looked at the way the person looks at their files.
class _TrashList extends StatefulWidget {
  const _TrashList({required this.api, required this.items, required this.reload, this.inside = false});
  final Api api;
  final List<Node> items;
  final VoidCallback reload;
  final bool inside; // a folder of the trash, opened: no note, no search
  @override
  State<_TrashList> createState() => _TrashListState();
}

class _TrashListState extends State<_TrashList> {
  late final view = ViewChoice('trash-grid', onChange: () {
    if (mounted) setState(() {});
  });

  Api get api => widget.api;
  String sortKey = 'date';
  bool descending = true;
  final chosen = <String>{}; // held and tapped (K815)
  final search = TextEditingController();
  bool searching = false; // the field opens from the search icon beside the order (K1013)
  List<Node>? found; // what the search found, inside trashed folders too
  Timer? typing;
  int asked = 0;

  @override
  void dispose() {
    typing?.cancel();
    search.dispose();
    super.dispose();
  }

  void _typed(String q) {
    typing?.cancel();
    final now = ++asked;
    if (q.trim().length < 2) return setState(() => found = null);
    typing = Timer(const Duration(milliseconds: 250), () async {
      try {
        final got = await api.trashSearch(q.trim());
        if (mounted && now == asked) setState(() => found = got);
      } on Exception {
        if (mounted && now == asked) setState(() => found = []);
      }
    });
  }

  void _open(Node n) {
    if (chosen.isNotEmpty) return setState(() => chosen.contains(n.id) ? chosen.remove(n.id) : chosen.add(n.id));
    if (n.isDir) {
      Navigator.push(context, MaterialPageRoute(builder: (_) => TrashFolderScreen(api: api, folder: n))).then((_) => widget.reload());
    } else {
      _menu(n);
    }
  }

  Future<void> _restoreChosen(List<Node> shown) async {
    final many = [for (final n in shown) if (chosen.contains(n.id)) n];
    ManyResult? r;
    final ok = await guard(context, () async => r = await api.restoreMany(many)); // in one request (K1774)
    Transfers.instance.arrived.value++;
    if (!mounted) return;
    if (ok) {
      final back = t('{n} items are back where they were', {'n': r!.done.length});
      r!.refused.isEmpty ? say(context, back, kind: Notice.success) : say(context, '$back\n${notBack(r!.refused)}', kind: Notice.error, long: true);
    }
    setState(chosen.clear);
    widget.reload();
  }

  // While choosing, a bar where the note was: how many, all of them, bring back, and done (K815).
  Widget _choosing(BuildContext c, List<Node> shown) => Container(
        margin: const EdgeInsets.fromLTRB(10, 0, 10, 6),
        padding: const EdgeInsets.symmetric(horizontal: 4),
        decoration: BoxDecoration(color: c.kb.accentSoft, borderRadius: BorderRadius.circular(14)),
        child: Row(children: [
          IconButton(tooltip: t('Clear selection'), icon: const Icon(LucideIcons.x, size: 20), onPressed: () => setState(chosen.clear)),
          Expanded(child: Text(t('{n} selected', {'n': chosen.length}), style: c.type.titleSmall)),
          if (chosen.length < shown.length) TextButton(onPressed: () => setState(() => chosen.addAll(shown.map((n) => n.id))), child: Text(t('Select all'))),
          FilledButton.icon(onPressed: () => _restoreChosen(shown), icon: const Icon(LucideIcons.undo2, size: 18), label: Text(t('Restore'))),
        ]),
      );

  Widget _searchBox(BuildContext c) => Padding(
        padding: const EdgeInsets.fromLTRB(Gap.screen, 0, Gap.screen, 6),
        child: TextField(
          controller: search,
          autofocus: true,
          onChanged: _typed,
          textInputAction: TextInputAction.search,
          decoration: InputDecoration(
            hintText: t('Search the trash'),
            prefixIcon: const Icon(LucideIcons.search, size: 18),
            isDense: true,
            suffixIcon: IconButton(tooltip: t('Close'), icon: const Icon(LucideIcons.x, size: 18), onPressed: () => setState(() {
                  search.clear();
                  found = null;
                  searching = false;
                })),
          ),
        ),
      );

  // By when it came here, which is what the date means in the trash.
  List<Node> get _sorted {
    int by(Node a, Node b) => switch (sortKey) {
          'size' => a.size.compareTo(b.size),
          'date' => (a.trashedAt ?? a.mtime).compareTo(b.trashedAt ?? b.mtime),
          _ => a.name.toLowerCase().compareTo(b.name.toLowerCase()),
        };
    final out = [...widget.items]..sort(by);
    return descending ? out.reversed.toList() : out;
  }

  @override
  void initState() {
    super.initState();
    view.load();
  }

  Future<void> _restore(Node n) async {
    await guard(context, () => api.restore(n));
    Transfers.instance.arrived.value++;
    widget.reload();
  }

  String? _left(Node n) => switch (daysLeft(n, api.trashDays)) {
        final days? => days <= 1 ? t('Deleted within a day') : t('{n} days left', {'n': days}),
        _ => null,
      };

  void _menu(Node n) => showPanel(
        context,
        (c) => Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          Padding(padding: const EdgeInsets.fromLTRB(22, 2, 22, 6), child: FileName(n.name, style: c.type.titleMedium)),
          if (_left(n) case final left?) Padding(padding: const EdgeInsets.fromLTRB(22, 0, 22, 8), child: Text(left, style: c.type.bodySmall)),
          SheetItem(
            icon: LucideIcons.undo2,
            label: t('Restore'),
            onTap: () {
              Navigator.pop(c);
              _restore(n);
            },
          ),
          const SizedBox(height: 8),
        ]),
      );

  // Said once at the top, so nobody has to look for it on each item.
  Widget _note(BuildContext c) => Padding(
        padding: const EdgeInsets.fromLTRB(Gap.screen, 0, 6, 6),
        child: Row(children: [
          Expanded(child: Text(api.trashDays > 0 ? t('Items are deleted for good {n} days after they come here.', {'n': api.trashDays}) : t('Items stay here until you delete them or empty the trash.'), style: c.type.bodySmall)),
          IconButton(tooltip: t('Search the trash'), icon: Icon(LucideIcons.search, size: 19, color: c.kb.muted), onPressed: () => setState(() => searching = true)),
          IconButton(
            tooltip: t('Sort by'),
            icon: Icon(LucideIcons.arrowDownUp, size: 19, color: c.kb.muted),
            onPressed: () => showSortMenu(c, () => (sortKey, descending), (key, down) => setState(() {
                  sortKey = key;
                  descending = down;
                })),
          ),
          ViewMenu(view: view),
        ]),
      );

  @override
  Widget build(BuildContext context) {
    final items = found ?? _sorted;
    // Back ends the choosing first, as in the files (K815).
    return PopScope(
      canPop: chosen.isEmpty,
      onPopInvokedWithResult: (popped, _) {
        if (!popped) setState(chosen.clear);
      },
      child: Column(children: [
        Expanded(child: _body(context, items)),
      ]),
    );
  }

  Widget _top(BuildContext context, List<Node> items) => Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        if (!widget.inside) ...[if (searching) _searchBox(context) else if (chosen.isEmpty) _note(context)],
        if (chosen.isNotEmpty) _choosing(context, items),
        if (found != null && found!.isEmpty) Padding(padding: const EdgeInsets.all(Gap.screen), child: Text(t('Nothing found'), style: context.type.bodyMedium)),
      ]);

  Widget _body(BuildContext context, List<Node> items) {
    if (view.grid) {
      final cell = (MediaQuery.sizeOf(context).width - 28 - 10 * (view.columns - 1)) / view.columns;
      return PinchColumns(
        columns: view.columns,
        most: 5,
        onChange: view.setColumns,
        child: CustomScrollView(slivers: [
          SliverPadding(padding: const EdgeInsets.only(top: 4), sliver: SliverToBoxAdapter(child: _top(context, items))),
          SliverPadding(
            padding: EdgeInsets.fromLTRB(14, 4, 14, navRoom(context) + 40),
            sliver: SliverGrid.builder(
              gridDelegate: SliverGridDelegateWithFixedCrossAxisCount(crossAxisCount: view.columns, mainAxisSpacing: 10, crossAxisSpacing: 10, mainAxisExtent: cell * .75 + FileCard.under),
              itemCount: items.length,
              itemBuilder: (_, i) => FileCard(api: api, node: items[i], selected: chosen.contains(items[i].id), onTap: () => _open(items[i]), onHold: () => setState(() => chosen.add(items[i].id)), onMenu: () => _menu(items[i])),
            ),
          ),
        ]),
      );
    }
    return ListView(padding: _listPadding(context), children: [
      _top(context, items),
      for (final (i, n) in items.indexed)
        FileTile(
          divideAfter: i < items.length - 1,
          api: api,
          node: n,
          large: view.large,
          detail: _left(n),
          selecting: chosen.isNotEmpty,
          selected: chosen.contains(n.id),
          onTap: () => _open(n),
          onHold: () => setState(() => chosen.add(n.id)),
          action: chosen.isNotEmpty ? null : TextButton(onPressed: () => _restore(n), child: Text(t('Restore'))),
        ),
    ]);
  }
}

/// How long an item stays in the trash, if the server empties it by itself.
int? daysLeft(Node n, int keepDays, {DateTime? now}) {
  final trashed = n.trashedAt;
  if (keepDays <= 0 || trashed == null) return null;
  final ends = DateTime.fromMillisecondsSinceEpoch(trashed).add(Duration(days: keepDays));
  return (ends.difference(now ?? DateTime.now()).inHours / 24).ceil();
}

/// Everything of one kind, wherever it is: the same list and actions as a folder.
class KindScreen extends StatelessWidget {
  const KindScreen({super.key, required this.api, required this.type, required this.title, this.app});
  final Api api;
  final String type, title;
  final App? app;

  /// Told when a kind's excluded folders change: its list loads again.
  static final excludedChanged = ValueNotifier(0);

  @override
  Widget build(BuildContext context) => FilesScreen(
        api: api,
        folderId: '',
        title: title,
        app: app,
        load: () => api.browse(type: type),
        // In parts: a kind of thousands shows its first part at once (K901), the next as the end comes near,
        // sorted on the server in the order chosen (the owner, 2026-12-06).
        parts: (sort) => api.browseInParts(type: type, sort: sort),
        startGrid: type == 'image' || type == 'video',
        reloadOn: excludedChanged,
        // Folders left out of this list only, such as recordings out of Audio (the owner, 2026-11-12).
        extra: type.isEmpty || app == null
            ? null
            : PopupMenuButton<String>(
                popUpAnimationStyle: quickMenu,
                tooltip: t('More actions'),
                icon: const Icon(LucideIcons.ellipsisVertical, size: 21),
                onSelected: (_) => Navigator.push(context, MaterialPageRoute(builder: (_) => ExcludedFoldersScreen(app: app!, type: type, title: title))),
                itemBuilder: (c) => [menuLine(c, 'excluded', LucideIcons.folderCog, t('Choose folders'))],
              ),
      );
}

/// The folders a kind's list shows: all but those left out, or only those chosen (2026-12-05). The files
/// stay where they are, and every other list and search still has them.
class ExcludedFoldersScreen extends StatefulWidget {
  const ExcludedFoldersScreen({super.key, required this.app, required this.type, required this.title});
  final App app;
  final String type, title;

  /// The folders this phone's camera backup sends photos to, their IDs: suggested first for Photos. Tests
  /// give their own.
  static Future<Set<String>> Function() backedUp = () async => {for (final id in (await RealPhone().placeIds()).values) if (id.isNotEmpty) id};
  @override
  State<ExcludedFoldersScreen> createState() => _ExcludedFoldersScreenState();
}

class _ExcludedFoldersScreenState extends State<ExcludedFoldersScreen> with ThereAgain {
  List<Node>? folders;
  Map<String, String> onDisk = {}; // folder → the disk's folder it is on
  // The folders the list is kept to (2026-12-05): with any, only what is in them shows. Null from an older
  // server, which has no such list: then only the folders left out are offered.
  List<Node>? kept;
  bool only = false; // the way chosen: only some folders, not all but some
  List<String> _keptBefore = []; // what it was kept to, back if "Only these" is chosen again
  // For Photos, the folders shared with me too, each shown there or not (K1710). Read afresh each time: one
  // whose access was taken away is not among them any more.
  List<Map<String, dynamic>> shared = [];
  // Folders Photos could be kept to (2026-12-05, the owner: "the album backups should show; the other
  // folders added to Files sometimes hold a program's pictures"): this phone's backup first, then those the
  // server finds whose photos say when they were taken. Empty until read, and for the other kinds.
  List<({FolderSuggestion folder, bool phone})> suggested = [];

  @override
  void initState() {
    super.initState();
    unawaited(loadAgain());
  }

  @override
  Future<void> loadAgain() async {
    unawaited(_loadFolders());
    if (widget.type == 'media') {
      unawaited(Disks.instance.load(widget.app.api).then((_) => mounted ? setState(() {}) : null));
      unawaited(_suggest());
      widget.app.api.sharedWithMe().then((got) {
        if (mounted) setState(() => shared = [for (final f in (got['folders'] as List?) ?? const []) Map<String, dynamic>.from(f as Map)]);
      }, onError: (_) {}); // an older server, or none shared: the part stays away
    }
  }

  Future<void> _loadFolders() async {
    try {
      final got = await widget.app.api.exclusions(widget.type);
      Exclusions? inc;
      try {
        inc = await widget.app.api.inclusions(widget.type);
      } on ApiError catch (e) {
        if (e.status == 0) rethrow; // away: said as any other
      }
      if (!mounted) return;
      setState(() {
        folders = got.folders;
        onDisk = {...got.disks, ...?inc?.disks};
        kept = inc?.folders;
        only = kept?.isNotEmpty ?? false;
        failed = null;
      });
    } on Exception catch (e) {
      if (mounted) setState(() => failed = e);
    }
  }

  Future<void> _showShared(Map<String, dynamic> f, bool on) => guard(context, () async {
        await widget.app.api.setInPhotos(f['node']['id'] as String, on);
        if (mounted) setState(() => f['in_photos'] = on);
        sharedChanged.value++;
        MediaExclusions.instance.changed(); // Photos loads again
      });

  // Disks (ADR 0044): each person chooses for themselves whether a disk's photos are in their Photos. One's
  // own disk is left out as a folder is; another's shared disk is switched as a folder shared with one is.
  final _diskShown = <String, bool>{};
  bool _shows(Disk d) => _diskShown[d.nodeId] ?? (d.owner == null ? !(folders ?? []).any((f) => f.id == d.nodeId) : d.photos);

  Future<void> _showDisk(Disk d, bool on) async {
    final before = _shows(d);
    setState(() => _diskShown[d.nodeId] = on);
    final bool done;
    if (d.owner == null) {
      final ids = [for (final f in folders ?? <Node>[]) if (f.id != d.nodeId) f.id];
      done = await _save(on ? ids : [...ids, d.nodeId]);
    } else {
      done = await guard(context, () => widget.app.api.setInPhotos(d.nodeId, on));
      MediaExclusions.instance.changed();
    }
    if (!done && mounted) setState(() => _diskShown[d.nodeId] = before); // what the server still has
    unawaited(Disks.instance.load(widget.app.api));
  }

  Future<bool> _save(List<String> ids) => guard(context, () async {
        final got = await widget.app.api.setExclusions(widget.type, ids);
        KindScreen.excludedChanged.value++;
        if (widget.type == 'media') MediaExclusions.instance.saved(got.folders); // Photos and the folders' menus (K1704)
        if (mounted) {
          setState(() {
            folders = got.folders;
            onDisk = got.disks;
          });
        }
      });

  Future<bool> _saveKept(List<String> ids) => guard(context, () async {
        final got = await widget.app.api.setInclusions(widget.type, ids);
        KindScreen.excludedChanged.value++;
        if (widget.type == 'media') MediaExclusions.instance.savedKept(got.folders);
        if (mounted) {
          setState(() {
            kept = got.folders;
            onDisk = {...onDisk, ...got.disks};
          });
        }
      });

  /// All but some, or only some. Back to all forgets the folders kept to on the server at once (the list
  /// shows everything again); chosen again while here, they come back. Chosen the first time it begins with the
  /// folders that show now, on every list (the owner, 2026-12-24): empty, or with the phone's backup alone, the
  /// others were gone at once.
  Future<void> _way(bool toOnly) async {
    final before = only;
    var done = true;
    setState(() => only = toOnly);
    if (!toOnly && (kept ?? []).isNotEmpty) {
      _keptBefore = [for (final f in kept!) f.id];
      done = await _saveKept([]);
    } else if (toOnly && (kept ?? []).isEmpty && _keptBefore.isNotEmpty) {
      done = await _saveKept(_keptBefore);
    } else if (toOnly && (kept ?? []).isEmpty) {
      final now = await widget.app.api.shownFolders(widget.type).catchError((_) => <Node>[]); // an older server: empty
      if (now.isNotEmpty && mounted && only && (kept ?? []).isEmpty) done = await _saveKept([for (final f in now) f.id]);
    }
    if (!done && mounted && only == toOnly) setState(() => only = before); // what the server still does
  }

  /// The top folder kept to is the files directly in it.
  String _keptName(Node f) => f.id == widget.app.me.rootId ? t('Files in no folder') : f.name;

  /// Reads what to suggest: the folders this phone backs up to that are still there, then the server's,
  /// each once. An older server, or none: only the phone's, or nothing.
  Future<void> _suggest() async {
        final api = widget.app.api;
        final ids = await ExcludedFoldersScreen.backedUp().catchError((_) => <String>{});
        final mine = <FolderSuggestion>[];
        for (final id in ids) {
          try {
            final path = await api.path(id);
            if (path.isEmpty) continue;
            final above = [for (final n in path.sublist(0, path.length - 1)) if (n.parentId != null) n];
            mine.add((node: path.last, path: [for (final n in above) n.name], above: [for (final n in above) n.id], items: 0, dated: 0));
          } on ApiError {
            continue; // deleted on the server, or in its trash
          }
        }
        final server = await api.suggestedFolders(widget.type).catchError((_) => <FolderSuggestion>[]);
        if (!mounted) return;
        setState(() => suggested = [
              for (final f in mine) (folder: f, phone: true),
              for (final f in server)
                if (!ids.contains(f.node.id)) (folder: f, phone: false),
            ]);
      }

  /// The suggestions not yet in: neither kept to, nor inside a folder kept to.
  List<({FolderSuggestion folder, bool phone})> get _toSuggest {
    final ids = {for (final f in kept ?? <Node>[]) f.id};
    return [for (final s in suggested) if (!ids.contains(s.folder.node.id) && !s.folder.above.any(ids.contains)) s];
  }

  Row2 _suggestionRow(({FolderSuggestion folder, bool phone}) s) {
    final f = s.folder;
    final where = f.path.join(' › ');
    return Row2(
      key: ValueKey('suggested-${f.node.id}'),
      icon: s.phone ? LucideIcons.smartphone : LucideIcons.images,
      title: f.node.name,
      subtitle: [s.phone ? t('Backed up from this phone') : t('{count} photos and videos', {'count': '${f.items}'}), if (where.isNotEmpty) where].join(' · '),
      chevron: false,
      onTap: () => _open(f.node.id, f.node.name),
      trailing: IconButton(tooltip: t('Add {name}', {'name': f.node.name}), icon: Icon(LucideIcons.plus, size: 20, color: context.kb.ink), onPressed: () => _saveKept([...(kept ?? []).map((k) => k.id), f.node.id])),
    );
  }

  /// One more folder to keep the list to.
  Future<void> _addKept() async {
    final id = await pickFolder(context, widget.app, title: t('Choose a folder'), action: t('Show this folder'), writing: false);
    if (id == null || !mounted || (kept ?? []).any((f) => f.id == id)) return;
    await _saveKept([...(kept ?? []).map((f) => f.id), id]);
  }

  /// A folder to leave out: in My files, or inside [disk], the picker opening in it (2026-11-24).
  Future<void> _add([Disk? disk]) async {
    final id = await pickFolder(context, widget.app, title: t('Exclude a folder'), action: t('Exclude this folder'), writing: false, start: disk == null ? null : (disk.nodeId, disk.name));
    if (id == null || !mounted || (folders ?? []).any((f) => f.id == id)) return;
    await _save([...(folders ?? []).map((f) => f.id), id]);
  }

  bool _isDisk(String id) => Disks.instance.list.any((d) => d.nodeId == id);

  /// A folder's row opens it, to see what is in it before keeping or leaving it out (2026-12-06, the owner).
  void _open(String id, String name, {Map<String, dynamic>? shared}) => Navigator.push(
        context,
        MaterialPageRoute(
          builder: (_) => shared == null
              ? FilesScreen(api: widget.app.api, folderId: id, title: name, app: widget.app)
              : FilesScreen(api: widget.app.api, folderId: id, title: name, app: widget.app, inShared: true, rights: Rights.fromJson(shared)),
        ),
      );

  /// The disk a folder is on, said under it, when there are disks.
  String? _diskOf(Node f) {
    final disk = Disks.instance.list.where((d) => d.nodeId == f.id || d.nodeId == onDisk[f.id]).firstOrNull;
    return disk?.name;
  }

  Row2 _folderRow(Node f) => Row2(
        key: ValueKey('excluded-${f.id}'),
        icon: LucideIcons.folderMinus,
        title: f.name,
        chevron: false,
        onTap: () => _open(f.id, f.name),
        trailing: IconButton(tooltip: t('Remove {name}', {'name': f.name}), icon: Icon(LucideIcons.x, size: 18, color: context.kb.muted), onPressed: () => _save([for (final x in folders!) if (x.id != f.id) x.id])),
      );

  /// One card a disk: its name and whether it shows on Photos at all, then the folders of it left out, then
  /// a way to leave out one more of it. KeptBox's own first, without the switch (2026-11-24, the owner: a
  /// whole disk only was not enough).
  List<Widget> _diskCards() {
    final kb = context.kb;
    Widget card({required Key key, required String name, required String detail, Widget? trailing, required bool shows, required List<Node> inside, required VoidCallback add, required String addLabel}) => Padding(
          key: key,
          padding: const EdgeInsets.only(bottom: 14),
          child: RowGroup([
            Row2(icon: LucideIcons.hardDrive, title: name, subtitle: detail.isEmpty ? null : detail, chevron: false, color: kb.text, trailing: trailing),
            if (shows) ...[
              for (final f in inside) _folderRow(f),
              Row2(icon: LucideIcons.folderPlus, title: addLabel, color: kb.accent, chevron: false, onTap: add),
            ] else
              Padding(
                padding: const EdgeInsets.fromLTRB(16, 12, 16, 14),
                child: Row(children: [
                  Icon(LucideIcons.eyeOff, size: 18, color: kb.muted),
                  const SizedBox(width: 15),
                  Expanded(child: Text(t('None of this disk\'s photos and videos are on Photos.'), style: context.type.bodySmall)),
                ]),
              ),
          ]),
        );
    final mine = [for (final f in folders!) if (!onDisk.containsKey(f.id) && !_isDisk(f.id)) f];
    return [
      card(key: const ValueKey('excluded-disk-kept'), name: t('KeptBox'), detail: t('Where KeptBox keeps your files'), shows: true, inside: mine, add: _add, addLabel: t('Exclude a folder')),
      for (final d in Disks.instance.list)
        card(
          key: ValueKey('excluded-disk-${d.nodeId}'),
          name: d.name,
          detail: [if (!d.online) t('Not connected'), if (d.owner != null) t('From {name}', {'name': d.owner!})].join(' · '),
          trailing: Switch(key: ValueKey('disk-photos-${d.nodeId}'), value: _shows(d), onChanged: (v) => _showDisk(d, v)),
          shows: _shows(d),
          inside: [for (final f in folders!) if (onDisk[f.id] == d.nodeId && f.id != d.nodeId) f],
          add: () => _add(d),
          addLabel: t('Exclude a folder on this disk'),
        ),
    ];
  }

  @override
  Widget build(BuildContext context) => Scaffold(
        appBar: AppBar(leading: IconButton(icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.pop(context)), titleSpacing: 0, title: Text(t('Choose folders'))),
        body: folders == null
            ? (failed == null ? const Center(child: CircularProgressIndicator()) : notLoaded(failed!, LucideIcons.folderMinus, loadAgain))
            : ListView(padding: _listPadding(context), children: [
                // Two ways (2026-12-05, the owner: leaving out folder after folder was tiring): all but some,
                // or only some.
                if (kept != null)
                  Padding(
                    padding: const EdgeInsets.fromLTRB(Gap.screen, 4, Gap.screen, 10),
                    child: SegmentedButton<bool>(
                      key: const ValueKey('folders-way'),
                      showSelectedIcon: false,
                      segments: [
                        ButtonSegment(value: false, label: Text(t('All, except these'))),
                        ButtonSegment(value: true, label: Text(t('Only these'))),
                      ],
                      selected: {only},
                      onSelectionChanged: (v) => _way(v.first),
                    ),
                  ),
                Padding(
                  padding: const EdgeInsets.fromLTRB(Gap.screen, 0, Gap.screen, 12),
                  child: Text(
                    only
                        ? (widget.type == 'media' ? t('Photos, the map and On this day show only what is in these folders. The files stay where they are.') : t('{kind} shows only what is in these folders. The files stay where they are.', {'kind': widget.title}))
                        : (widget.type == 'media' ? t('Their photos and videos stay off Photos, the map and On this day. The files stay where they are.') : t('Left out of {kind} only. The files stay where they are.', {'kind': widget.title})),
                    style: context.type.bodySmall,
                  ),
                ),
                if (only) ...[
                  RowGroup([
                    for (final f in kept!)
                      Row2(
                        key: ValueKey('kept-${f.id}'),
                        icon: LucideIcons.folderCheck,
                        title: _keptName(f),
                        subtitle: _diskOf(f),
                        chevron: false,
                        onTap: () => _open(f.id, f.id == widget.app.me.rootId ? t('My files') : f.name),
                        trailing: IconButton(tooltip: t('Remove {name}', {'name': _keptName(f)}), icon: Icon(LucideIcons.x, size: 18, color: context.kb.muted), onPressed: () => _saveKept([for (final x in kept!) if (x.id != f.id) x.id])),
                      ),
                    Row2(icon: LucideIcons.folderPlus, title: t('Add a folder'), color: context.kb.accent, chevron: false, onTap: _addKept),
                  ]),
                  if (_toSuggest.isNotEmpty) ...[
                    Padding(
                      padding: const EdgeInsets.fromLTRB(Gap.screen, 22, Gap.screen, 4),
                      child: Row(children: [
                        Expanded(child: Text(t('Suggested'), style: context.type.titleSmall)),
                        if (_toSuggest.length > 1)
                          TextButton(
                            key: const ValueKey('suggested-all'),
                            onPressed: () => _saveKept([...(kept ?? []).map((k) => k.id), for (final s in _toSuggest) s.folder.node.id]),
                            child: Text(t('Add all')),
                          ),
                      ]),
                    ),
                    Padding(
                      padding: const EdgeInsets.fromLTRB(Gap.screen, 0, Gap.screen, 10),
                      child: Text(t('Folders whose photos and videos say when they were taken. A program\'s pictures do not, so their folders are not here.'), style: context.type.bodySmall),
                    ),
                    RowGroup([for (final s in _toSuggest) _suggestionRow(s)]),
                  ],
                  // What is left out still is, inside them: shown once there is some, to take away.
                  if (folders!.isNotEmpty) ...[
                    Padding(padding: const EdgeInsets.fromLTRB(Gap.screen, 22, Gap.screen, 8), child: Text(t('Left out inside them'), style: context.type.titleSmall)),
                    RowGroup([
                      for (final f in folders!)
                        if (!_isDisk(f.id)) _folderRow(f),
                    ]),
                  ],
                ] else if (widget.type == 'media' && Disks.instance.many)
                  ..._diskCards()
                else
                  RowGroup([
                    for (final f in folders!)
                      if (!_isDisk(f.id)) _folderRow(f),
                    Row2(icon: LucideIcons.folderPlus, title: t('Add a folder'), color: context.kb.accent, chevron: false, onTap: _add),
                  ]),
                if (shared.isNotEmpty) ...[
                  Padding(padding: const EdgeInsets.fromLTRB(Gap.screen, 22, Gap.screen, 4), child: Text(t('Shared with me'), style: context.type.titleSmall)),
                  Padding(padding: const EdgeInsets.fromLTRB(Gap.screen, 0, Gap.screen, 10), child: Text(t('Their photos and videos are on Photos only when switched on.'), style: context.type.bodySmall)),
                  RowGroup([
                    for (final f in shared)
                      Row2(
                        icon: LucideIcons.folderSymlink,
                        title: f['node']['name'] as String,
                        subtitle: t('Shared by {name}', {'name': f['shared_by']}),
                        chevron: false,
                        onTap: () => _open(f['node']['id'] as String, f['node']['name'] as String, shared: f),
                        trailing: Switch(key: ValueKey('shared-photos-${f['node']['id']}'), value: f['in_photos'] == true, onChanged: (v) => _showShared(f, v)),
                      ),
                  ]),
                ],
              ]),
      );
}

/// The files with a heart, as My files shows a folder: the same views, order, menus and choosing.
class FavoritesScreen extends StatelessWidget {
  const FavoritesScreen({super.key, required this.app});
  final App app;

  @override
  Widget build(BuildContext context) => FilesScreen(
        api: app.api,
        folderId: '',
        title: t('Favorites'),
        app: app,
        load: () async => (await Favorites.instance.list(app.api)).where(Favorites.instance.of).toList(),
        empty: (t('Files you mark with a heart show up here.'), LucideIcons.heart),
        reloadOn: Favorites.instance,
        extra: IconButton(
          tooltip: t('Photos'),
          icon: const Icon(LucideIcons.images),
          onPressed: () => Navigator.push(context, MaterialPageRoute(
            builder: (_) => PhotosScreen(
              app: app,
              source: PhotoSource(
                zoomKey: 'favorite-columns',
                title: t('Favorites'),
                changes: Favorites.instance,
                load: (_) async {
                  final all = await Favorites.instance.list(app.api);
                  return all.where((n) => Favorites.instance.of(n) && const {Kind.image, Kind.video}.contains(kindOf(n))).toList()
                    ..sort((a, b) => b.when.compareTo(a.when));
                },
              ),
            ),
          )),
        ),
      );
}

/// What happened to the files, newest first. A page at a time as one scrolls: a long history built all
/// at once, pictures and all, weighed on the phone.
class RecentScreen extends StatefulWidget {
  const RecentScreen({super.key, required this.api});
  final Api api;
  static const verbs = {'create': 'Added', 'update': 'Changed', 'move': 'Moved or renamed', 'trash': 'Moved to trash', 'restore': 'Restored', 'purge': 'Deleted for good'};
  static const page = 50;

  /// What can be looked at alone: the server's kinds, as the filter names them.
  static const kinds = [(null, 'All'), ('create', 'Added'), ('update', 'Changed'), ('move', 'Moved'), ('trash,restore', 'Trash'), ('purge', 'Deleted for good')];
  @override
  State<RecentScreen> createState() => _RecentScreenState();
}

class _RecentScreenState extends State<RecentScreen> {
  final items = <dynamic>[];
  bool loading = false, ended = false;
  String? error;
  String? only; // one kind, or all
  int asked = 0; // the answer to an earlier filter is not this one's

  @override
  void initState() {
    super.initState();
    Transfers.instance.arrived.addListener(_again);
    _more();
  }

  @override
  void dispose() {
    Transfers.instance.arrived.removeListener(_again);
    super.dispose();
  }

  // The server is there again, and this page had nothing to show without it.
  void _again() {
    if (items.isEmpty && error != null) _more(fresh: true);
  }

  void _only(String? kind) {
    if (kind == only) return;
    setState(() {
      only = kind;
      items.clear();
      ended = false;
      loading = false;
    });
    _more(fresh: true);
  }

  Future<void> _more({bool fresh = false}) async {
    if ((loading && !fresh) || (ended && !fresh)) return;
    final ask = ++asked;
    setState(() {
      loading = true;
      error = null;
    });
    try {
      final got = await widget.api.activity(before: fresh || items.isEmpty ? null : items.last['seq'] as int, limit: RecentScreen.page, ops: only);
      if (!mounted || ask != asked) return;
      setState(() {
        if (fresh) items.clear();
        items.addAll(got);
        ended = got.length < RecentScreen.page;
      });
    } on ApiError catch (e) {
      if (mounted && ask == asked) setState(() => error = e.message);
    } finally {
      if (mounted && ask == asked) setState(() => loading = false);
    }
  }

  // A heading for each day, and the time in the row: when, at a glance. What is gone for good leaves
  // no name behind (ADR 0028's no-trace rule).
  Widget _row(BuildContext c, dynamic e) {
    final when = DateTime.fromMillisecondsSinceEpoch(e['at']), name = e['node']?['name'] as String?;
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: Gap.screen, vertical: 9),
      child: Row(children: [
        e['node'] != null ? Preview(api: widget.api, node: Node.fromJson(e['node'])) : Glyph(Kind.other, size: 44),
        const SizedBox(width: 12),
        Expanded(
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
            Text(name ?? t('An item'), maxLines: 1, overflow: TextOverflow.ellipsis, style: c.type.bodyLarge),
            Text(t(RecentScreen.verbs[e['op']] ?? 'Changed'), style: c.type.bodySmall),
          ]),
        ),
        const SizedBox(width: 10),
        Text(MaterialLocalizations.of(c).formatTimeOfDay(TimeOfDay.fromDateTime(when), alwaysUse24HourFormat: MediaQuery.alwaysUse24HourFormatOf(c)), style: c.type.bodySmall),
      ]),
    );
  }

  static DateTime _day(dynamic e) {
    final d = DateTime.fromMillisecondsSinceEpoch(e['at']);
    return DateTime(d.year, d.month, d.day);
  }

  Widget _heading(BuildContext c, dynamic e) => Padding(
        padding: const EdgeInsets.fromLTRB(Gap.screen, 16, Gap.screen, 4),
        // Another year says which.
        child: Text(_day(e).year == DateTime.now().year ? dayOf(MaterialLocalizations.of(c), _day(e)) : MaterialLocalizations.of(c).formatFullDate(_day(e)), style: c.type.titleSmall?.copyWith(color: c.kb.muted)),
      );

  Widget _kinds(BuildContext c) => SizedBox(
        height: 48,
        child: ListView(scrollDirection: Axis.horizontal, padding: const EdgeInsets.symmetric(horizontal: Gap.screen, vertical: 6), children: [
          for (final (kind, label) in RecentScreen.kinds)
            Padding(
              padding: const EdgeInsets.only(right: 8),
              child: ChoiceChip(showCheckmark: false, visualDensity: VisualDensity.compact, label: Text(t(label)), selected: only == kind, onSelected: (_) => _only(kind)),
            ),
        ]),
      );

  @override
  Widget build(BuildContext context) => Scaffold(
        appBar: AppBar(leading: IconButton(icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.pop(context)), titleSpacing: 0, title: Text(t('Recent'))),
        body: Column(children: [
          _kinds(context),
          Expanded(
            // A swipe sideways goes to the next kind, or back (K1307); up and down still scroll.
            child: GestureDetector(
              key: const ValueKey('recent-swipe'),
              behavior: HitTestBehavior.translucent,
              onHorizontalDragEnd: (d) {
                final v = d.primaryVelocity ?? 0;
                if (v.abs() < 300) return;
                final kinds = [for (final (k, _) in RecentScreen.kinds) k];
                final at = kinds.indexOf(only) + (v < 0 ? 1 : -1);
                if (at >= 0 && at < kinds.length) _only(kinds[at]);
              },
              child: RefreshIndicator(
              onRefresh: () => _more(fresh: true),
              child: items.isEmpty && error != null
                  ? ListView(children: [SizedBox(height: 380, child: notHere(LucideIcons.clock))])
                  : items.isEmpty && !loading
                      ? emptyList(only == null ? t('What happens to your files shows up here.') : t('Nothing of this kind yet.'), LucideIcons.clock)
                      : ListView.builder(
                          padding: _listPadding(context),
                          itemCount: items.length + (ended ? 0 : 1),
                          itemBuilder: (c, i) {
                            if (i >= items.length - 10) WidgetsBinding.instance.addPostFrameCallback((_) => _more());
                            if (i >= items.length) return const Padding(padding: EdgeInsets.all(20), child: Center(child: SizedBox.square(dimension: 22, child: CircularProgressIndicator(strokeWidth: 2))));
                            final row = _row(c, items[i]);
                            if (i > 0 && _day(items[i - 1]) == _day(items[i])) return row;
                            return Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [_heading(c, items[i]), row]);
                          },
                        ),
              ),
            ),
          ),
        ]),
      );
}

class DevicesScreen extends StatelessWidget {
  const DevicesScreen({super.key, required this.api});
  final Api api;

  @override
  Widget build(BuildContext context) => Loaded<List<dynamic>>(
        title: t('Devices'),
        icon: LucideIcons.smartphone,
        load: api.devices,
        build: (c, items, reload) => ListView(padding: _listPadding(context), children: [
          for (final d in items)
            Row2(
              icon: LucideIcons.smartphone,
              title: deviceName(d['user_agent'] as String? ?? ''),
              subtitle: d['current'] ? t('This device') : t('last used {date}', {'date': formatDate(c, d['last_seen_at'])}),
              trailing: d['current']
                  ? null
                  : TextButton(
                      onPressed: () async {
                        await guard(c, () => api.signOutDevice(d['id']));
                        reload();
                      },
                      child: Text(t('Sign out')),
                    ),
            ),
        ]),
      );
}

class SharedScreen extends StatelessWidget {
  const SharedScreen({super.key, required this.api, this.app});
  final Api api;
  final App? app;

  @override
  Widget build(BuildContext context) => Loaded<Map<String, dynamic>>(
        title: t('Shared with me'),
        icon: LucideIcons.users,
        load: api.sharedWithMe,
        // Whether My files starts with a row leading here (K1033): a switch that flips in place.
        actions: (c, data, reload) => [
          ValueListenableBuilder<bool>(
            valueListenable: sharedRow,
            builder: (c, on, _) => PopupMenuButton<String>(
              popUpAnimationStyle: quickMenu,
              tooltip: t('More actions'),
              icon: const Icon(LucideIcons.ellipsisVertical, size: 21),
              itemBuilder: (m) => [menuLine(m, 'row', LucideIcons.listStart, t('Show at the top of My files'), on: on, onToggle: (v) => setSharedRow(v))],
            ),
          ),
        ],
        build: (c, data, reload) {
          final folders = data['folders'] as List, items = data['items'] as List;
          if (folders.isEmpty && items.isEmpty) return emptyList(t('Files and folders other people on this server share with you show up here.'), LucideIcons.users);
          // By person, as what I share is (K904): people along the top, one flat list (D5, K1016); what I may do
          // as icons; the app's own folder and pictures.
          Widget folderRow(Map f, bool withPerson) => Row2(
                picture: Glyph(Kind.folder, size: 40),
                title: f['node']['name'],
                below: RightsLine(person: withPerson ? f['shared_by'] as String : null, add: f['can_add'] != false, change: f['can_change'] != false, delete: f['can_delete'] ?? f['can_change'] ?? true),
                // One menu, in words: keeping it in My files and leaving were two unclear icons (K713).
                trailing: PopupMenuButton<String>(
                  popUpAnimationStyle: quickMenu,
                  tooltip: t('More actions'),
                  icon: Icon(LucideIcons.ellipsisVertical, size: 20, color: c.kb.muted),
                  onSelected: (what) async {
                    final id = f['node']['id'] as String;
                    if (what == 'leave') {
                      final sure = await askSure(c, title: t('Leave “{name}”?', {'name': f['node']['name']}), body: t('It stays with {shared_by}, who can add you again.', {'shared_by': f['shared_by']}), confirm: t('Leave'));
                      if (!sure || !c.mounted || !await guard(c, () => api.leaveFolder(id))) return;
                    } else if (!await guard(c, () => api.setInMyFiles(id, f['in_my_files'] != true))) {
                      return;
                    }
                    sharedChanged.value++; // My files shows it, or no longer, at once
                    reload();
                  },
                  itemBuilder: (c) => [
                    menuLine(c, 'keep', f['in_my_files'] == true ? LucideIcons.folderMinus : LucideIcons.folderPlus, f['in_my_files'] == true ? t('Remove from My files') : t('Add to My files')),
                    // Shared, and yet apart from one's own photos unless wanted there (K718).
                    // Flipped in place, the menu open, so the new state is seen (K909).
                    menuLine(c, 'photos', LucideIcons.image, t('Show in Photos'), on: f['in_photos'] == true, onToggle: (v) async {
                      if (!await guard(c, () => api.setInPhotos(f['node']['id'] as String, v))) throw const Cancelled(); // the switch goes back
                      f['in_photos'] = v;
                      sharedChanged.value++;
                    }),
                    menuLine(c, 'leave', LucideIcons.logOut, t('Leave this folder'), danger: true),
                  ],
                ),
                onTap: () => Navigator.push(c, MaterialPageRoute(builder: (_) => FilesScreen(api: api, folderId: f['node']['id'], title: f['node']['name'], app: app, inShared: true, rights: Rights.fromJson(f)))),
              );
          Widget itemRow(Map i, bool withPerson) => Row2(
                picture: i['kind'] == 'dir' ? Glyph(Kind.folder, size: 40) : Preview(api: api, node: Node.fromJson(Map<String, dynamic>.from(i)), size: 40),
                title: i['name'],
                below: RightsLine(person: withPerson ? i['shared_by'] as String : null),
                onTap: () {
                  final token = (i['url'] as String).split('/').last;
                  final node = Node.fromJson(Map<String, dynamic>.from(i));
                  if (node.isDir) {
                    Navigator.push(c, MaterialPageRoute(builder: (_) => LinkFolderScreen(api: api, token: token, id: node.id, title: node.name)));
                  } else {
                    openLinkFile(c, api, token, node);
                  }
                },
              );
          final things = <SharedThing>[
            for (final f in folders) SharedThing(person: f['shared_by'] as String, text: f['node']['name'] as String, build: (_, w) => folderRow(f, w)),
            for (final i in items) SharedThing(person: i['shared_by'] as String, text: i['name'] as String, build: (_, w) => itemRow(i, w)),
          ];
          final names = {for (final x in things) x.person}.toList()..sort((a, b) => a.toLowerCase().compareTo(b.toLowerCase()));
          return PeopleFilter(people: [for (final n in names) (key: n, name: n)], things: things, bottom: 90);
        },
      );
}

/// A file someone shared. It says it is coming, and when no app can open it, what can be done instead.
Future<void> openLinkFile(BuildContext context, Api api, String token, Node n) async {
  final part = ValueNotifier<int>(0);
  var cancelled = false, shown = true;
  unawaited(showDialog<void>(
    context: context,
    barrierDismissible: false,
    builder: (c) => AlertDialog(
      title: Text(n.name, maxLines: 2, overflow: TextOverflow.ellipsis),
      content: ValueListenableBuilder(
        valueListenable: part,
        builder: (_, got, _) => Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.start, children: [
          LinearProgressIndicator(value: n.size > 0 ? got / n.size : null),
          const SizedBox(height: 10),
          Text('${formatSize(got)} / ${formatSize(n.size)}', style: c.type.labelSmall),
        ]),
      ),
      actions: [
        TextButton(
          onPressed: () {
            cancelled = true;
            Navigator.pop(c);
          },
          child: Text(t('Cancel')),
        ),
      ],
    ),
  ).whenComplete(() => shown = false));
  try {
    final dir = Directory('${(await getTemporaryDirectory()).path}/files/shared');
    await dir.create(recursive: true);
    final file = await api.download(n, File('${dir.path}/${safeName(n.name)}'), linkToken: token, progress: (got) => part.value = got, cancelled: () => cancelled);
    if (shown && context.mounted) Navigator.of(context, rootNavigator: true).pop();
    if (!await openOutside(file, mime: n.mime) && context.mounted) {
      ScaffoldMessenger.of(context).showSnackBar(noticeBar(
        t('No app on this phone opens this file.'),
        Notice.warning,
        action: t('Save to phone'),
        onAction: () async {
          final at = await platform.invokeMethod<String>('saveToDownloads', {'path': file.path, 'name': safeName(n.name), 'mime': n.mime});
          if (at != null) {
            await SavedFiles.add(SavedFile.of(n, at));
            if (context.mounted) say(context, savedIn.said, kind: Notice.success);
          }
        },
      ));
    }
  } on Cancelled {
    // They went back.
  } on ApiError catch (e) {
    if (shown && context.mounted) Navigator.of(context, rootNavigator: true).pop();
    if (context.mounted) say(context, e.message, kind: Notice.error);
  } finally {
    part.dispose();
  }
}

class LinkFolderScreen extends StatelessWidget {
  const LinkFolderScreen({super.key, required this.api, required this.token, required this.id, required this.title});
  final Api api;
  final String token, id, title;

  @override
  Widget build(BuildContext context) => Loaded<List<Node>>(
        title: title,
        load: () => api.linkChildrenInParts(token, id).last,
        parts: () => api.linkChildrenInParts(token, id),
        build: (c, items, _) => items.isEmpty
            ? emptyList(t('This folder is empty'), LucideIcons.folderOpen)
            : ListView.builder(
                padding: _listPadding(context),
                itemCount: items.length,
                itemBuilder: (_, i) {
                  final n = items[i];
                  return Row2(
                    icon: kindIcon(kindOf(n)),
                    color: kindColor(kindOf(n)),
                    title: n.name,
                    onTap: () => n.isDir
                        ? Navigator.push(c, MaterialPageRoute(builder: (_) => LinkFolderScreen(api: api, token: token, id: n.id, title: n.name)))
                        : openLinkFile(c, api, token, n),
                  );
                },
              ),
      );
}

/// A device as a person calls it: the phone's maker and model, or the browser and system, from
/// what it sent as its name.
String deviceName(String agent) {
  if (agent.isEmpty) return t('Unknown device');
  final phone = RegExp(r'^KeptBox (?:Android|iOS) \((.+); ((?:Android|iOS) [^)]+)\)$').firstMatch(agent);
  if (phone != null) return '${phone[1]} · ${phone[2]}';
  if (agent == 'KeptBox Android') return t('KeptBox app on Android');
  if (agent == 'KeptBox iOS') return t('KeptBox app on iOS');
  final browser = [for (final (k, v) in const [('Edg/', 'Edge'), ('OPR/', 'Opera'), ('Firefox/', 'Firefox'), ('Chrome/', 'Chrome'), ('Safari/', 'Safari')]) if (agent.contains(k)) v].firstOrNull;
  final system = [for (final (k, v) in const [('Android', 'Android'), ('iPhone', 'iPhone'), ('Windows', 'Windows'), ('Mac OS', 'macOS'), ('Linux', 'Linux')]) if (agent.contains(k)) v].firstOrNull;
  if (browser != null) return system == null ? browser : t('{browser} on {system}', {'browser': browser, 'system': system});
  return agent.length > 60 ? '${agent.substring(0, 60)}…' : agent;
}

/// What can go from the server: the same content kept more than once, and what is largest or oldest.
class CleanupScreen extends StatefulWidget {
  const CleanupScreen({super.key, required this.api, this.app});
  final Api api;
  final App? app;
  @override
  State<CleanupScreen> createState() => _CleanupScreenState();
}

class _CleanupScreenState extends State<CleanupScreen> with ThereAgain {
  Duplicates? found;
  String? _account;
  int _loadSeq = 0;
  final _pageOffsets = <DuplicateGroup, int>{};
  Map<String, dynamic>? report;
  String? error;
  bool busy = false, stopping = false, loadingMore = false;
  int cache = 0, saved = 0, shown = _dozen;
  static const _dozen = 12;
  final keep = <String, String>{}; // a group: the copy that stays
  int? _movedSoFar; // an older server's clean-up, page by page: how many went so far
  DuplicateCleanJob? cleanJob;
  Timer? _cleanPoll;
  int _dismissedCleanAt = 0;

  bool get _cleaning => cleanJob?.running ?? false;

  @override
  void initState() {
    super.initState();
    _load();
    _checkCleanJob();
    unawaited(lookAtPhone()); // so that the page has it when it is opened
  }

  @override
  void dispose() {
    _cleanPoll?.cancel();
    super.dispose();
  }

  @override
  Future<void> loadAgain() => _load();

  Future<void> _load() async {
    final mine = ++_loadSeq;
    unawaited(_loadPhone());
    unawaited(_loadTrash());
    try {
      final account = await widget.api.currentAccountId();
      final now = await widget.api.duplicates();
      if (mounted && mine == _loadSeq) {
        setState(() {
          if (_account != account) {
            keep.clear();
            shown = _dozen;
          }
          _account = account;
          _pageOffsets.clear();
          found = now;
          failed = error = null;
        });
      }
    } on ApiError catch (e) {
      if (mounted && mine == _loadSeq) {
        setState(() {
          failed = e;
          error = e.message;
        });
      }
    }
    // The ring is a picture of it: the rest of the page does not wait for it, nor fail with it.
    try {
      final where = await widget.api.storage();
      if (mounted) setState(() => report = where);
    } on ApiError {
      // Without the ring, then.
    }
  }

  // What the app takes on the phone.
  Future<void> _loadPhone() async {
    try {
      final inCache = await folderSize(await getTemporaryDirectory());
      final inDownloads = (await SavedFiles.all()).fold<int>(0, (n, f) => n + f.size);
      if (mounted) {
        setState(() {
          cache = inCache;
          saved = inDownloads;
        });
      }
    } on Exception {
      // Not on a phone: nothing to say about it.
    }
  }

  int trashed = 0;

  Future<void> _loadTrash() async {
    try {
      final now = await widget.api.trashList();
      if (mounted) setState(() => trashed = now.length);
    } on ApiError {
      // The row stays away: it can be emptied from the trash itself.
    }
  }

  // What the cache holds by kind, how much it may hold, and Clear (K1403, on this page by the owner's choice).
  Future<void> _cachePanel() async {
    var sizes = await CacheLimit.instance.sizes();
    var limit = await CacheLimit.instance.limitMb();
    if (!mounted) return;
    await showPanel(context, (c) => StatefulBuilder(builder: (c, set) {
          String mb(int m) => m == CacheLimit.unlimited ? t('No limit') : m >= 1024 ? '${m ~/ 1024} GB' : '$m MB';
          Widget line(String label, int bytes) => Padding(
                padding: const EdgeInsets.symmetric(vertical: 6),
                child: Row(children: [Expanded(child: Text(label, style: c.type.bodyLarge)), Text(formatSize(bytes), style: c.type.bodyMedium?.copyWith(color: c.kb.muted))]),
              );
          return Padding(
            padding: const EdgeInsets.fromLTRB(Gap.screen, 4, Gap.screen, 16),
            child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
              Text(t('Cache'), style: c.type.titleMedium),
              const SizedBox(height: 4),
              Text(t('What the app keeps of your server, to show it faster. It all comes again when needed. Files kept offline are not in it.'), style: c.type.bodySmall),
              const SizedBox(height: 10),
              line(t('Small pictures'), sizes['pictures'] ?? 0),
              line(t('Previews'), sizes['previews'] ?? 0),
              line(t('Opened files'), sizes['copies'] ?? 0),
              const SizedBox(height: 12),
              Text(t('At most'), style: c.type.titleSmall),
              const SizedBox(height: 8),
              Wrap(spacing: 8, children: [
                for (final m in CacheLimit.choices)
                  ChoiceChip(
                    key: ValueKey('cache-limit-$m'),
                    showCheckmark: false,
                    label: Text(mb(m)),
                    selected: limit == m,
                    onSelected: (_) async {
                      set(() => limit = m);
                      await CacheLimit.instance.setLimitMb(m); // what is over goes now, the oldest first
                      final now = await CacheLimit.instance.sizes();
                      set(() => sizes = now);
                      await _loadPhone();
                    },
                  ),
              ]),
              const SizedBox(height: 4),
              Text(t('Over it, the oldest go first: opened files, then previews.'), style: c.type.bodySmall),
              const SizedBox(height: 14),
              OutlinedButton.icon(
                icon: const Icon(LucideIcons.trash2, size: 18),
                label: Text(t('Clear the cache')),
                onPressed: () async {
                  Navigator.pop(c);
                  await _clearCache();
                },
              ),
            ]),
          );
        }));
  }

  Future<void> _clearCache() async {
    await DefaultCacheManager().emptyCache();
    await thumbCache.emptyCache();
    await viewCache.emptyCache();
    await CacheLimit.instance.clearCopies();
    await _loadPhone();
    if (mounted) say(context, t('Cache cleared'), kind: Notice.success);
  }

  String _kept(DuplicateGroup g) {
    final id = keep[g.key];
    return g.copies.any((c) => c.node.id == id) ? id! : g.copies.first.node.id;
  }

  // Asked again first: a copy trashed elsewhere since this was read must not leave none behind.
  /// A photo of the phone may have been paired with a copy that went: it takes the one that stayed.
  void _pairAgain() => unawaited(PhoneMatch.instance.run(widget.api, byHand: true));

  Future<void> _clean(List<DuplicateGroup> groups) async {
    setState(() => busy = true);
    var moved = 0, bytes = 0;
    List<Refused> refused = const [];
    await guard(context, () async {
      final pages = <DuplicateGroup>[];
      for (final offset in {for (final g in groups) _pageOffsets[g] ?? 0}) {
        pages.addAll((await widget.api.duplicates(offset: offset)).groups);
      }
      final wanted = {for (final g in groups) for (final c in g.copies) c.node.id: _kept(g)};
      final asked = <(String, List<Node>)>[];
      for (final g in pages) {
        final stays = wanted[g.copies.first.node.id];
        if (stays == null || !g.copies.any((c) => c.node.id == stays)) continue;
        asked.add((stays, [for (final c in g.copies) if (c.node.id != stays) c.node]));
      }
      if (asked.isEmpty) return;
      // One request; the server compares each with the one kept, byte for byte, before it goes (K1775).
      final r = await widget.api.cleanDuplicates(asked);
      refused = r.refused;
      for (final (_, remove) in asked) {
        for (final n in remove) {
          if (r.trashed.contains(n.id)) {
            moved++;
            bytes += n.size;
          }
        }
      }
    });
    if (!mounted) return;
    setState(() => busy = false);
    final went = moved > 0 ? t('{n} moved to the trash. {size} comes back when they leave it.', {'n': moved, 'size': formatSize(bytes)}) : null;
    final kept = refused.isEmpty
        ? null
        : refused.length == 1
            ? t('1 kept: {why}', {'why': refused.first.message})
            : t('{n} kept: {why}', {'n': refused.length, 'why': refused.first.message});
    if (went != null || kept != null) say(context, [?went, ?kept].join('\n'), kind: kept == null ? Notice.success : Notice.warning, long: kept != null);
    _pairAgain();
    await _load();
  }

  /// Every group, on a server without the clean-up in the background: a page of groups at a time, each compared
  /// byte for byte by the server as before, until none is left (the owner, 2026-12-20: of 4210 only the first
  /// page of 200 went, and nothing said how far it was). The copy that stays is the one chosen, or the first.
  Future<void> _cleanByPages() async {
    setState(() {
      busy = true;
      _movedSoFar = 0;
    });
    var moved = 0, bytes = 0, skip = 0;
    final kept = <String, Refused>{}; // by file: one asked about again is still one
    // Each group is asked about once, known by the copy that stays (never moved, so the same after). A group
    // with a copy kept back stays in the list, and the server sorts by what is wasted, so it moves down: the
    // list is read again from the top after each round, past the groups already asked about, never by a count
    // that a moved group would make skip one not yet seen.
    final asked = <String>{};
    String? stale; // a page with only groups asked about already, as it came
    await guard(context, () async {
      while (mounted) {
        final page = await widget.api.duplicates(offset: skip, limit: 200);
        if (page.groups.isEmpty) break;
        final fresh = [for (final g in page.groups) if (!asked.contains(_kept(g))) g];
        if (fresh.isEmpty) {
          // Further down, where a server that pages (0.9.1 on) has more. One before that always gives the first
          // 200, offset or not: the same page again ends it.
          final same = page.groups.map(_kept).join(' ');
          if (same == stale) break;
          stale = same;
          skip += page.groups.length;
          continue;
        }
        stale = null;
        final round = [for (final g in fresh) (_kept(g), [for (final c in g.copies) if (c.node.id != _kept(g)) c.node])];
        asked.addAll(round.map((g) => g.$1));
        final r = await widget.api.cleanDuplicates(round);
        for (final x in r.refused) {
          kept[x.id] = x;
        }
        for (final (_, remove) in round) {
          for (final n in remove) {
            if (r.trashed.contains(n.id)) {
              moved++;
              bytes += n.size;
            }
          }
        }
        skip = 0;
        if (mounted) setState(() => _movedSoFar = moved);
      }
    });
    if (!mounted) return;
    setState(() {
      busy = false;
      _movedSoFar = null;
    });
    final went = moved > 0 ? t('{n} moved to the trash. {size} comes back when they leave it.', {'n': moved, 'size': formatSize(bytes)}) : null;
    final refused = kept.values.toList();
    final stayed = refused.isEmpty
        ? null
        : refused.length == 1
            ? t('1 kept: {why}', {'why': refused.first.message})
            : t('{n} kept: {why}', {'n': refused.length, 'why': refused.first.message});
    if (went != null || stayed != null) say(context, [?went, ?stayed].join('\n'), kind: stayed == null ? Notice.success : Notice.warning, long: stayed != null);
    _pairAgain();
    await _load();
  }

  Future<void> _cleanAll(Duplicates d) async {
    final account = _account;
    if (account == null) return;
    final sure = await askSure(context, title: t('Move the extra copies to the trash?'), body: t('One copy of each stays, the one chosen here. From the trash they can still be restored.'), confirm: t('Move to trash'));
    if (!sure || !mounted || account != _account) return;
    setState(() => busy = true);
    DuplicateCleanJob? started;
    var supported = true;
    await guard(context, () async {
      try {
        started = await widget.api.startDuplicateCleaning(account: account, keep: keep.values.toList());
        if (started == null) supported = false;
      } on ApiError catch (e) {
        if (e.status != 409 || e.code != 'account_changed') rethrow;
        if (!mounted) return;
        setState(() {
          found = null;
          _account = null;
          cleanJob = null;
          _dismissedCleanAt = 0;
        });
        say(context, t('Another account signed in. Reloading the list.'), kind: Notice.warning);
        await _load();
      }
    });
    if (!mounted) return;
    setState(() => busy = false);
    if (!supported) {
      await _cleanByPages();
      return;
    }
    if (started == null) {
      await _checkCleanJob();
      return;
    }
    setState(() {
      cleanJob = started;
      _dismissedCleanAt = 0;
    });
    if (started!.running) {
      _cleanPoll?.cancel();
      _cleanPoll = Timer(const Duration(milliseconds: 400), () => _checkCleanJob(wasRunning: true));
    } else {
      await _finishCleanJob(started!);
    }
  }

  Future<void> _checkCleanJob({bool wasRunning = false}) async {
    _cleanPoll?.cancel();
    DuplicateCleanJob? next = cleanJob;
    try {
      next = await widget.api.duplicateCleaningStatus();
    } on ApiError {
      if (mounted && (wasRunning || _cleaning)) {
        _cleanPoll = Timer(const Duration(seconds: 1), () => _checkCleanJob(wasRunning: true));
      }
      return;
    }
    if (!mounted) return;
    final finishedNow = (wasRunning || _cleaning) && next != null && !next.running;
    setState(() {
      cleanJob = next;
      if (next == null || !next.running) stopping = false;
    });
    if (next != null && next.running) {
      _cleanPoll = Timer(const Duration(milliseconds: 600), () => _checkCleanJob(wasRunning: true));
      return;
    }
    if (finishedNow) await _finishCleanJob(next);
  }

  Future<void> _finishCleanJob(DuplicateCleanJob done) async {
    if (!mounted) return;
    if (done.state == 'stopped' && (done.error?.isNotEmpty ?? false)) {
      // The result banner shows the reason on its own.
      _pairAgain();
      await _load();
      return;
    }
    if (done.state == 'failed') {
      say(context, done.error != null && done.error!.isNotEmpty ? t(done.error!) : t('Something went wrong'), kind: Notice.error, long: true);
    } else {
      final went = done.trashed > 0
          ? (done.state == 'stopped'
              ? t('Stopped. {n} moved to the trash. {size} comes back when they leave it.', {'n': done.trashed, 'size': formatSize(done.freedBytes)})
              : t('{n} moved to the trash. {size} comes back when they leave it.', {'n': done.trashed, 'size': formatSize(done.freedBytes)}))
          : null;
      final why = done.refused.isNotEmpty ? done.refused.first.message : '';
      final kept = done.refusedCount == 0
          ? null
          : done.refusedCount == 1
              ? t('1 kept: {why}', {'why': why})
              : t('{n} kept: {why}', {'n': done.refusedCount, 'why': why});
      if (went != null || kept != null) say(context, [?went, ?kept].join('\n'), kind: kept == null ? Notice.success : Notice.warning, long: kept != null);
    }
    _pairAgain();
    await _load();
  }

  Future<void> _stopCleaning() async {
    if (!_cleaning || stopping) return;
    setState(() => stopping = true);
    final sent = await guard(context, () => widget.api.stopDuplicateCleaning());
    if (!mounted) return;
    if (!sent) setState(() => stopping = false);
    await _checkCleanJob(wasRunning: true);
  }

  Future<void> _showMore(Duplicates d) async {
    if (loadingMore) return;
    final nextShown = shown + _dozen;
    if (nextShown > d.groups.length && d.groups.length < d.total) {
      setState(() => loadingMore = true);
      try {
        final page = await widget.api.duplicates(offset: d.groups.length, limit: 200);
        if (!mounted) return;
        if (found != d) {
          setState(() => loadingMore = false);
          return;
        }
        for (final g in page.groups) {
          _pageOffsets[g] = d.groups.length;
        }
        final seen = {for (final g in d.groups) g.key};
        final merged = [...d.groups, for (final g in page.groups) if (!seen.contains(g.key)) g];
        setState(() {
          found = Duplicates(merged, page.total, page.wastedBytes);
          shown = nextShown;
          loadingMore = false;
        });
      } on ApiError catch (e) {
        if (mounted) {
          setState(() => loadingMore = false);
          say(context, e.message, kind: Notice.error);
        }
      }
      return;
    }
    setState(() => shown = nextShown);
  }

  void _files(String title, String sort, String order, bool descending) => Navigator.push(
        context,
        MaterialPageRoute(builder: (_) => FilesScreen(api: widget.api, folderId: '', title: title, load: () => widget.api.browse(sort: sort, noDisks: true), parts: (sort) => widget.api.browseInParts(sort: sort, noDisks: true), startSort: order, startDescending: descending)),
      );

  int _frees(DuplicateGroup g) => g.size * (g.copies.length - 1);

  // Choosing which stays, with a look at them: a tap opens one, so that nobody has to guess.
  void _choose(DuplicateGroup g) => showPanel(
        context,
        (c) => StatefulBuilder(
          builder: (c, set) {
            final stays = _kept(g);
            return SingleChildScrollView(
              child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
                Padding(padding: const EdgeInsets.fromLTRB(20, 2, 20, 2), child: Text(t('{n} copies of {size}', {'n': g.copies.length, 'size': formatSize(g.size)}), style: c.type.titleMedium)),
                Padding(padding: const EdgeInsets.fromLTRB(20, 0, 20, 8), child: Text(t('Choose the one that stays. A tap on a file opens it.'), style: c.type.bodySmall)),
                for (final copy in g.copies)
                  Row(children: [
                    IconButton(
                      tooltip: t('Keep {name} in {folder}', {'name': copy.node.name, 'folder': copy.folder.isEmpty ? t('My files') : copy.folder}),
                      icon: Icon(copy.node.id == stays ? LucideIcons.circleCheck : LucideIcons.circle, size: 22, color: copy.node.id == stays ? c.kb.accent : c.kb.faint),
                      onPressed: () {
                        setState(() => keep[g.key] = copy.node.id);
                        set(() {});
                      },
                    ),
                    Expanded(
                      child: Tap(
                        onTap: () => openFile(context, widget.api, [copy.node], copy.node),
                        child: Padding(
                          padding: const EdgeInsets.fromLTRB(0, 6, 14, 6),
                          child: Row(children: [
                            Preview(api: widget.api, node: copy.node, size: 40),
                            const SizedBox(width: 12),
                            Expanded(
                              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                                FileName(copy.node.name, style: c.type.bodyMedium),
                                Text(copy.folder.isEmpty ? t('My files') : '${t('My files')} / ${copy.folder.replaceAll('/', ' / ')}', maxLines: 1, overflow: TextOverflow.ellipsis, style: c.type.bodySmall),
                              ]),
                            ),
                            if (copy.node.id == stays) Padding(padding: const EdgeInsets.only(left: 8), child: Text(t('Stays'), style: c.type.labelMedium?.copyWith(color: c.kb.ink))),
                          ]),
                        ),
                      ),
                    ),
                  ]),
                Padding(
                  padding: const EdgeInsets.fromLTRB(20, 8, 20, 14),
                  child: FilledButton(
                    onPressed: busy || _cleaning
                        ? null
                        : () {
                            Navigator.pop(c);
                            _clean([g]);
                          },
                    child: Text(g.copies.length == 2 ? t('Trash the other one') : t('Trash the others')),
                  ),
                ),
              ]),
            );
          },
        ),
      );

  // One row for each: a few of its pictures, what it is, and what it would free.
  Widget _group(DuplicateGroup g) {
    final pictures = g.copies.take(3).toList();
    return Tap(
      onTap: busy || _cleaning ? null : () => _choose(g),
      child: Padding(
        padding: const EdgeInsets.fromLTRB(Gap.screen, 7, Gap.screen, 7),
        child: Row(children: [
          SizedBox(
            width: 44 + 8.0 * (pictures.length - 1),
            height: 44,
            child: Stack(children: [
              for (var i = pictures.length - 1; i >= 0; i--) Positioned(left: 8.0 * i, child: Preview(api: widget.api, node: pictures[i].node)),
            ]),
          ),
          const SizedBox(width: 12),
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
              FileName(g.copies.first.node.name, style: context.type.bodyMedium),
              Text(t('{n} copies · frees {size}', {'n': g.copies.length, 'size': formatSize(_frees(g))}), style: context.type.bodySmall),
            ]),
          ),
          Icon(LucideIcons.chevronRight, size: 18, color: context.kb.faint),
        ]),
      ),
    );
  }

  Widget _title(String text, [IconData icon = LucideIcons.copy]) => Padding(
        padding: const EdgeInsets.fromLTRB(Gap.screen, 22, Gap.screen, 8),
        child: Row(children: [Icon(icon, size: 18, color: context.kb.accent), const SizedBox(width: 8), Expanded(child: Text(text, style: context.type.titleMedium))]),
      );

  @override
  Widget build(BuildContext context) {
    final d = found, r = report;
    return Scaffold(
      appBar: AppBar(leading: IconButton(icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.pop(context)), titleSpacing: 0, title: Text(t('Clean up'))),
      body: RefreshIndicator(
        onRefresh: _load,
        child: ListView(padding: _listPadding(context), children: [
          if (r != null) _SpaceRing(report: r),
          _title(t('On this phone'), LucideIcons.smartphone),
          Padding(
            padding: const EdgeInsets.symmetric(horizontal: Gap.screen),
            child: RowGroup([
              ListenableBuilder(
                listenable: PhoneSpace.instance,
                builder: (_, _) {
                  final space = PhoneSpace.instance;
                  return Row2(
                    key: const ValueKey('free-up-row'),
                    icon: LucideIcons.sparkles,
                    title: t('Free up space'),
                    subtitle: space.safeCount > 0 ? t('{size} can go: {n} are on your server too', {'size': formatSize(space.safeBytes), 'n': formatCount(space.safeCount)}) : t('Photos, videos, downloads and backed-up folders that are safe on your server'),
                    onTap: () => _phone(PhoneShow.safe),
                  );
                },
              ),
              Row2(key: const ValueKey('phone-largest-row'), icon: LucideIcons.arrowDownWideNarrow, title: t('Largest on this phone'), onTap: () => _phone(PhoneShow.largest)),
              Row2(key: const ValueKey('phone-oldest-row'), icon: LucideIcons.history, title: t('Oldest on this phone'), onTap: () => _phone(PhoneShow.oldest)),
            ]),
          ),
          _title(t('On the server'), LucideIcons.server),
          Padding(
            padding: const EdgeInsets.symmetric(horizontal: Gap.screen),
            child: RowGroup([
              Row2(icon: LucideIcons.arrowDownWideNarrow, title: t('Largest on the server'), onTap: () => _files(t('Largest on the server'), 'size', 'size', true)),
              Row2(icon: LucideIcons.history, title: t('Oldest on the server'), onTap: () => _files(t('Oldest on the server'), 'oldest', 'date', false)),
              if (trashed > 0)
                Row2(icon: LucideIcons.trash2, title: t('Trash'), subtitle: trashed == 1 ? t('1 item') : t('{n} items', {'n': trashed}), chevron: false, trailing: EmptyTrashButton(api: widget.api, count: trashed, onDone: _loadTrash), onTap: () async {
                  await Navigator.push(context, MaterialPageRoute(builder: (_) => TrashScreen(api: widget.api)));
                  await _loadTrash();
                }),
            ]),
          ),
          Padding(padding: const EdgeInsets.only(top: 10), child: DeletingLine(api: widget.api)),
          if (widget.app case final app?) CleanPhotosRows(app: app),
          _title(t('Identical files')),
          if (_cleaning && cleanJob != null)
            Container(
              key: const ValueKey('duplicates-cleaning'),
              width: double.infinity,
              margin: const EdgeInsets.fromLTRB(Gap.screen, 0, Gap.screen, 10),
              padding: const EdgeInsets.fromLTRB(14, 12, 14, 14),
              decoration: BoxDecoration(color: context.kb.raised, borderRadius: BorderRadius.circular(14)),
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                Text(
                  cleanJob!.totalGroups == 0
                      ? t('Cleaning up extra copies…')
                      : t('Cleaning up extra copies: {done} of {total} groups · {size} freed', {'done': cleanJob!.doneGroups, 'total': cleanJob!.totalGroups, 'size': formatSize(cleanJob!.freedBytes)}),
                  style: context.type.titleSmall,
                ),
                const SizedBox(height: 2),
                Text(t('This goes on by itself on your server. You can use the app as usual, or close it.'), style: context.type.bodySmall),
                const SizedBox(height: 10),
                ClipRRect(
                  borderRadius: BorderRadius.circular(3),
                  child: LinearProgressIndicator(
                    value: cleanJob!.totalGroups == 0 ? null : (cleanJob!.doneGroups / cleanJob!.totalGroups).clamp(0.0, 1.0),
                    minHeight: 6,
                    backgroundColor: context.kb.line,
                  ),
                ),
                const SizedBox(height: 10),
                OutlinedButton.icon(
                  onPressed: stopping ? null : _stopCleaning,
                  icon: const Icon(LucideIcons.square, size: 15),
                  label: Text(stopping ? t('Stopping…') : t('Stop')),
                ),
              ]),
            )
          else if (cleanJob != null && !cleanJob!.running && (cleanJob!.finishedAt ?? 0) != _dismissedCleanAt && (cleanJob!.state == 'failed' || cleanJob!.state == 'stopped' || cleanJob!.refusedCount > 0))
            Container(
              key: const ValueKey('duplicates-result'),
              width: double.infinity,
              margin: const EdgeInsets.fromLTRB(Gap.screen, 0, Gap.screen, 10),
              padding: const EdgeInsets.fromLTRB(14, 10, 6, 10),
              decoration: BoxDecoration(color: context.kb.raised, borderRadius: BorderRadius.circular(14)),
              child: Row(children: [
                Expanded(
                  child: Text(
                    cleanJob!.state == 'failed'
                        ? t('Last clean-up failed: {why}', {'why': cleanJob!.error != null && cleanJob!.error!.isNotEmpty ? t(cleanJob!.error!) : t('Something went wrong')})
                        : cleanJob!.state == 'stopped'
                            ? (cleanJob!.error?.isNotEmpty ?? false)
                                ? t(cleanJob!.error!)
                                : t('Last clean-up stopped at {done} of {total} groups ({size} freed).', {'done': cleanJob!.doneGroups, 'total': cleanJob!.totalGroups, 'size': formatSize(cleanJob!.freedBytes)})
                            : cleanJob!.refusedCount == 1
                                ? t('1 kept: {why}', {'why': cleanJob!.refused.isNotEmpty ? cleanJob!.refused.first.message : ''})
                                : t('{n} kept: {why}', {'n': cleanJob!.refusedCount, 'why': cleanJob!.refused.isNotEmpty ? cleanJob!.refused.first.message : ''}),
                    style: context.type.bodySmall,
                  ),
                ),
                IconButton(
                  tooltip: t('Close'),
                  icon: const Icon(LucideIcons.x, size: 16),
                  onPressed: () => setState(() => _dismissedCleanAt = cleanJob?.finishedAt ?? 0),
                ),
              ]),
            ),
          if (error != null && d == null)
            Padding(padding: const EdgeInsets.symmetric(horizontal: Gap.screen), child: Text(error!, style: context.type.bodySmall))
          else if (d == null)
            const Padding(padding: EdgeInsets.all(Gap.screen), child: Skeleton(height: 90, radius: 12))
          else if (d.groups.isEmpty)
            Padding(padding: const EdgeInsets.symmetric(horizontal: Gap.screen), child: Text(t('No two of your files are the same.'), style: context.type.bodyMedium))
          else ...[
            Padding(
              padding: const EdgeInsets.fromLTRB(Gap.screen, 0, Gap.screen, 10),
              child: Text(d.total == 1 ? t('1 file exists more than once. Keeping one copy frees {size}.', {'size': formatSize(d.wastedBytes)}) : t('{n} files exist more than once. Keeping one copy of each frees {size}.', {'n': d.total, 'size': formatSize(d.wastedBytes)}), style: context.type.bodySmall),
            ),
            Padding(
              padding: const EdgeInsets.fromLTRB(Gap.screen, 0, Gap.screen, 8),
              child: OutlinedButton.icon(onPressed: busy || _cleaning ? null : () => _cleanAll(d), icon: Icon(LucideIcons.trash2, size: 17, color: context.kb.danger), label: Text((_movedSoFar ?? 0) > 0 ? t('{n} moved so far…', {'n': _movedSoFar!}) : busy || _cleaning ? t('Moving…') : t('Clean up all'), style: TextStyle(color: context.kb.danger))),
            ),
            for (final g in d.groups.take(shown)) _group(g),
            if (d.total > min(shown, d.groups.length))
              Padding(
                padding: const EdgeInsets.fromLTRB(Gap.screen, 8, Gap.screen, 0),
                child: OutlinedButton(
                  onPressed: loadingMore ? null : () => _showMore(d),
                  child: Text(loadingMore ? t('Loading more…') : t('Show more ({n} left)', {'n': d.total - min(shown, d.groups.length)})),
                ),
              ),
          ],
          _title(t('What the app keeps on this phone'), LucideIcons.layers),
          Padding(
            padding: const EdgeInsets.symmetric(horizontal: Gap.screen),
            child: RowGroup([
              Row2(key: const ValueKey('cache-row'), icon: LucideIcons.layers, title: t('Cache'), subtitle: formatSize(cache), onTap: _cachePanel),
              Row2(icon: LucideIcons.download, title: savedIn.said, subtitle: formatSize(saved), onTap: () => Navigator.push(context, MaterialPageRoute(builder: (_) => SavedScreen(api: widget.api)))),
              Row2(icon: LucideIcons.cloudDownload, title: t('Kept offline'), subtitle: formatSize(Offline.instance.bytes), onTap: () => Navigator.push(context, MaterialPageRoute(builder: (_) => SavedScreen(api: widget.api)))),
            ]),
          ),
        ]),
      ),
    );
  }

  Future<void> _phone(PhoneShow show) => Navigator.push(context, MaterialPageRoute<void>(builder: (_) => FreeUpScreen(api: widget.api, show: show)));
}

/// What takes the room on the server, at a glance.
class _SpaceRing extends StatelessWidget {
  const _SpaceRing({required this.report});
  final Map<String, dynamic> report;

  int _of(Iterable<String> kinds) => (report['categories'] as List).where((c) => kinds.contains(c['category'])).fold<int>(0, (n, c) => n + (c['bytes'] as int));

  @override
  Widget build(BuildContext context) {
    final kb = context.kb;
    final parts = [
      (t('Photos'), _of(const ['images']), kindColor(Kind.image)),
      (t('Videos'), _of(const ['videos']), kindColor(Kind.video)),
      (t('Files'), _of(const ['audio', 'documents', 'archives']), kindColor(Kind.pdf)),
      (t('Other'), _of(const ['other']), kb.faint),
      // Only once something is in it: a server from before it says nothing.
      if (((report['locked_bytes'] as int?) ?? 0) > 0) (t('Locked folder'), report['locked_bytes'] as int, kindColor(Kind.folder)),
      (t('Trash'), (report['trash_bytes'] as int?) ?? 0, kb.muted),
    ];
    final all = parts.fold<int>(0, (n, p) => n + p.$2);
    return Padding(
      padding: const EdgeInsets.fromLTRB(Gap.screen, 6, Gap.screen, 0),
      child: Row(children: [
        SizedBox.square(
          dimension: 112,
          child: CustomPaint(
            painter: _RingPainter([for (final p in parts) (p.$2, p.$3)], all, kb.raised),
            child: Center(child: Text(formatSize(all), maxLines: 1, style: context.type.labelLarge?.copyWith(color: kb.text))),
          ),
        ),
        const SizedBox(width: 20),
        Expanded(
          child: Column(children: [
            for (final p in parts)
              Padding(
                padding: const EdgeInsets.symmetric(vertical: 2.5),
                child: Row(children: [
                  Container(width: 9, height: 9, decoration: BoxDecoration(color: p.$3, shape: BoxShape.circle)),
                  const SizedBox(width: 8),
                  Expanded(child: Text(p.$1, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodySmall?.copyWith(color: kb.text))),
                  Text(formatSize(p.$2), style: context.type.bodySmall),
                ]),
              ),
          ]),
        ),
      ]),
    );
  }
}

class _RingPainter extends CustomPainter {
  _RingPainter(this.parts, this.all, this.empty);
  final List<(int, Color)> parts;
  final int all;
  final Color empty;

  @override
  void paint(Canvas canvas, Size size) {
    const width = 11.0;
    final rect = (Offset.zero & size).deflate(width / 2);
    final pen = Paint()
      ..style = PaintingStyle.stroke
      ..strokeWidth = width;
    canvas.drawArc(rect, 0, 2 * pi, false, pen..color = empty);
    if (all <= 0) return;
    var from = -pi / 2;
    for (final (bytes, color) in parts) {
      if (bytes <= 0) continue;
      final sweep = 2 * pi * bytes / all;
      // A very small part still shows, a thin line of it.
      canvas.drawArc(rect, from, max(sweep - .03, .02), false, pen..color = color);
      from += sweep;
    }
  }

  @override
  bool shouldRepaint(_RingPainter old) => old.all != all || old.parts.length != parts.length;
}
