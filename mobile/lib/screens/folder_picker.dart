import 'dart:async';

import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../api.dart';
import '../disks.dart';
import '../i18n.dart';
import '../shared_place.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'files.dart' show PathBar, freeFolderName;
import 'people_filter.dart' show ListSearchField;
import 'shell.dart';

// Where to move, copy, unpack or back up to. My files and each disk are places side by side, one of them chosen, and
// the list below is of that one alone (the owner, 2026-12-23: disks above and folders below looked as if the folders
// were on that disk). The path is always there, each part of it a tap away, and a folder can be found by its name.

/// Goes through the folders of My files, of every disk this person reaches, or from [start] (a disk's folder and its
/// name). Answers with the one chosen. A disk only looked at cannot be chosen when something is put there ([writing]).
Future<String?> pickFolder(BuildContext context, App app, {required String title, required String action, Set<String> skip = const {}, (String, String)? start, bool writing = true}) =>
    Navigator.of(context, rootNavigator: true).push<(String, String)>(MaterialPageRoute(builder: (_) => _FolderPicker(app: app, title: title, action: action, skip: skip, start: start, writing: writing, everyDisk: true))).then((r) => r?.$1);

/// The same, answering with the folder's id and its path below My files ("" for that itself). A path is only good
/// inside My files, so only the disks in it are there, not those of others (ADR 0044).
///
/// With [shared], also the folders others share with this person, those where it says yes to what they may do there
/// (ADR 0080). Such a place comes back as [SharedPlace] writes it.
Future<(String, String)?> pickFolderAt(BuildContext context, App app, {required String title, required String action, bool Function(Rights)? shared}) =>
    Navigator.of(context, rootNavigator: true).push<(String, String)>(MaterialPageRoute(builder: (_) => _FolderPicker(app: app, title: title, action: action, skip: const {}, writing: true, everyDisk: false, shared: shared)));

class _FolderPicker extends StatefulWidget {
  const _FolderPicker({required this.app, required this.title, required this.action, required this.skip, this.start, required this.writing, required this.everyDisk, this.shared});
  final App app;
  final String title, action;
  final Set<String> skip;
  final (String, String)? start;
  final bool writing, everyDisk;
  final bool Function(Rights)? shared;
  @override
  State<_FolderPicker> createState() => _FolderPickerState();
}

class _FolderPickerState extends State<_FolderPicker> {
  late final (String, String) mine = (widget.app.me.rootId, t('My files'));
  late final (String, String) first = widget.start ?? mine;
  late final (String, String) others = ('', t('Shared with me'));
  List<(Node, String)> theirs = const []; // the folders of others I may put things into, and whose they are
  bool get _amongOthers => trail.first.$1.isEmpty;

  /// The place chosen and the folders gone into, the last one open.
  late List<(String, String)> trail = [first];
  List<Node>? folders;
  Set<String>? inMine; // what lies at the top of My files, to know which disks are in it
  String? error;

  final search = TextEditingController();
  Timer? _soon;
  String asked = ''; // the name looked for, once the typing rests
  List<Node>? found;
  final _paths = <String, Future<List<(String, String)>?>>{}; // a found folder's way there

  List<Disk> get _disks => [
        for (final d in Disks.instance.list)
          if (!widget.skip.contains(d.nodeId) && (widget.everyDisk || (inMine?.contains(d.nodeId) ?? false))) d,
      ];
  Disk? _disk(String id) => Disks.instance.list.where((d) => d.nodeId == id).firstOrNull;
  bool _closed(Disk d) => !d.online || (widget.writing && !d.write);

  @override
  void initState() {
    super.initState();
    Disks.instance.addListener(_changed);
    unawaited(Disks.instance.askRoom(widget.app.api));
    _load();
    if (widget.shared case final may?) {
      widget.app.api.sharedWithMe().then((got) {
        final found = [
          for (final f in got['folders'] as List)
            if (may(Rights.fromJson(f as Map))) (Node.fromJson(Map<String, dynamic>.from(f['node'] as Map)), '${f['shared_by']}'),
        ];
        if (mounted) setState(() => theirs = found);
      }, onError: (_) {}); // then only my own
    }
  }

  @override
  void dispose() {
    Disks.instance.removeListener(_changed);
    _soon?.cancel();
    search.dispose();
    super.dispose();
  }

  void _changed() {
    if (mounted) setState(() {});
  }

  void _go(List<(String, String)> to) {
    _soon?.cancel();
    search.clear();
    FocusManager.instance.primaryFocus?.unfocus();
    setState(() {
      trail = to;
      asked = '';
      found = null;
    });
    _load();
  }

  Future<void> _load() async {
    final here = trail;
    setState(() {
      folders = null;
      error = null;
    });
    if (here.last.$1.isEmpty) return; // the shared ones, at hand already
    try {
      final all = [for (final n in await widget.app.api.children(here.last.$1)) if (n.isDir) n];
      if (!mounted) return;
      if (here.last.$1 == mine.$1) inMine = {for (final n in all) n.id};
      if (!identical(here, trail)) return; // gone elsewhere meanwhile
      // A disk is a place above, not one of the folders.
      setState(() => folders = [for (final n in all) if (!widget.skip.contains(n.id) && _disk(n.id) == null) n]);
    } on ApiError catch (e) {
      if (!mounted || !identical(here, trail)) return;
      setState(() {
        folders = [];
        error = e.message;
      });
    }
  }

  void _typed(String text) {
    _soon?.cancel();
    final q = text.trim();
    if (q.isEmpty) {
      setState(() {
        asked = '';
        found = null;
      });
      return;
    }
    _soon = Timer(const Duration(milliseconds: 250), () => _find(q));
  }

  Future<void> _find(String q) async {
    setState(() {
      asked = q;
      found = null;
      error = null;
    });
    try {
      final r = await widget.app.api.search(q, {'type': 'folders', 'limit': '100'});
      if (!mounted || asked != q) return;
      setState(() => found = [
            for (final (n, _) in theirs) if (n.name.toLowerCase().contains(q.toLowerCase())) n,
            for (final n in r.named) if (n.isDir && !widget.skip.contains(n.id) && _disk(n.id) == null) n,
          ]);
    } on ApiError catch (e) {
      if (!mounted || asked != q) return;
      setState(() {
        found = [];
        error = e.message;
      });
    }
  }

  /// The way to a found folder from its place, itself last. Null when it cannot be chosen: inside what is being moved,
  /// or on a disk that is not one of the places here.
  Future<List<(String, String)>?> _way(Node n) => _paths[n.id] ??= () async {
        if (theirs.any((x) => x.$1.id == n.id)) return [others, (n.id, n.name)];
        final all = await widget.app.api.path(n.id);
        if (all.any((x) => widget.skip.contains(x.id))) return null;
        final disk = all.indexWhere((x) => _disk(x.id) != null);
        if (disk >= 0 && !_disks.any((d) => d.nodeId == all[disk].id && !_closed(d))) return null;
        final from = disk >= 0 ? disk : all.indexWhere((x) => x.id == mine.$1);
        if (from < 0) return null;
        return [for (final x in all.skip(from)) x.id == mine.$1 ? mine : (x.id, x.name)];
      }();

  void _back() {
    if (search.text.isNotEmpty) return _go(trail);
    _go(trail.length > 1 ? trail.sublist(0, trail.length - 1) : [first]);
  }

  // No need to leave to make the folder one wants.
  Future<void> _newFolder() async {
    final here = trail;
    final name = await askText(context, title: t('New folder'), label: t('Folder name'), confirm: t('Create'), value: freeFolderName([for (final f in folders ?? const <Node>[]) f.name]), selected: true);
    if (name == null || name.trim().isEmpty || !mounted) return;
    await guard(context, () async {
      final made = await widget.app.api.mkdir(here.last.$1, name.trim());
      if (mounted) _go([...here, (made.id, made.name)]);
    });
  }

  void _choose() {
    if (_amongOthers) return Navigator.pop(context, (trail.last.$1, sharedPlace(trail.last.$1, [for (final x in trail.skip(1)) x.$2.replaceAll('/', '-')].join('/'))));
    // Below My files a disk is a folder of its own name there, so it is part of the path.
    final top = trail.first.$1 == mine.$1 ? trail.skip(1) : trail;
    Navigator.pop(context, (trail.last.$1, [for (final x in top) x.$2].join('/')));
  }

  @override
  Widget build(BuildContext context) {
    final looking = asked.isNotEmpty, disks = _disks;
    return PopScope(
      canPop: trail.length == 1 && trail.first.$1 == first.$1 && search.text.isEmpty,
      onPopInvokedWithResult: (popped, _) {
        if (!popped) _back();
      },
      child: Scaffold(
        appBar: AppBar(
          leading: IconButton(tooltip: t('Close'), icon: const Icon(LucideIcons.x), onPressed: () => Navigator.pop(context)),
          titleSpacing: 0,
          title: Text(widget.title),
          actions: [if (!looking && trail.last.$1.isNotEmpty) IconButton(tooltip: t('New folder'), icon: const Icon(LucideIcons.folderPlus), onPressed: _newFolder)],
        ),
        body: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          ListSearchField(controller: search, onChanged: _typed, hint: t('Find a folder')),
          if (disks.isNotEmpty || theirs.isNotEmpty) _places(context, disks),
          if (!looking) PathBar(trail: trail.sublist(0, trail.length - 1), here: trail.last.$2, onUp: (i) => _go(trail.sublist(0, i + 1))),
          Divider(height: 1, color: context.kb.line),
          if (error != null) Padding(padding: const EdgeInsets.all(Gap.screen), child: Text(error!, style: TextStyle(color: context.kb.danger))),
          Expanded(child: looking ? _foundList(context) : _list(context)),
          if (!looking && trail.last.$1.isNotEmpty)
            SafeArea(
              top: false,
              child: Padding(padding: const EdgeInsets.all(Gap.screen), child: FilledButton(onPressed: _choose, child: Text(widget.action))),
            ),
        ]),
      ),
    );
  }

  Widget _places(BuildContext context, List<Disk> disks) => SingleChildScrollView(
        scrollDirection: Axis.horizontal,
        padding: const EdgeInsets.fromLTRB(Gap.screen, 8, Gap.screen, 4),
        child: IntrinsicHeight(
          child: Row(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          _Place(
            key: const ValueKey('place-mine'),
            icon: LucideIcons.folder,
            name: mine.$2,
            note: Disks.instance.room == null ? null : t('{size} free', {'size': formatSize(Disks.instance.room!)}),
            on: trail.first.$1 == mine.$1,
            onTap: () => _go([mine]),
          ),
          if (theirs.isNotEmpty) ...[
            const SizedBox(width: 8),
            _Place(key: const ValueKey('place-shared'), icon: LucideIcons.users, name: others.$2, on: _amongOthers, onTap: () => _go([others])),
          ],
          for (final d in disks) ...[
            const SizedBox(width: 8),
            _Place(
              key: ValueKey('disk-${d.nodeId}'),
              icon: LucideIcons.hardDrive,
              name: d.name,
              note: !d.online ? t('Not connected') : !d.write ? t('Only looking') : t('{size} free', {'size': formatSize(d.free)}),
              on: trail.first.$1 == d.nodeId,
              onTap: _closed(d) ? null : () => _go([(d.nodeId, d.name)]),
            ),
          ],
          ]),
        ),
      );

  Widget _list(BuildContext context) {
    if (trail.last.$1.isEmpty) {
      return ListView(children: [
        for (final (n, whose) in theirs)
          Row2(key: ValueKey('shared-${n.id}'), picture: const Glyph(Kind.folder, size: 40), title: n.name, subtitle: t('From {name}', {'name': whose}), onTap: () => _go([others, (n.id, n.name)])),
      ]);
    }
    final list = folders;
    if (list == null) return const Center(child: CircularProgressIndicator());
    if (list.isEmpty) return error != null ? const SizedBox() : Empty(icon: LucideIcons.folder, title: t('No folders here'));
    return ListView.builder(
      key: ValueKey(trail.last.$1), // each folder from its top
      itemCount: list.length,
      itemBuilder: (_, i) => Row2(picture: const Glyph(Kind.folder, size: 40), title: list[i].name, onTap: () => _go([...trail, (list[i].id, list[i].name)])),
    );
  }

  Widget _foundList(BuildContext context) {
    final list = found;
    if (list == null) return const Center(child: CircularProgressIndicator());
    if (list.isEmpty) return error != null ? const SizedBox() : Empty(icon: LucideIcons.folderSearch, title: t('No folder of that name'));
    return ListView.builder(
      itemCount: list.length,
      itemBuilder: (_, i) => FutureBuilder(
        key: ValueKey('found-${list[i].id}'),
        future: _way(list[i]),
        builder: (context, way) {
          if (way.connectionState != ConnectionState.done) return Row2(picture: const Glyph(Kind.folder, size: 40), title: list[i].name, subtitle: ' ');
          final to = way.data;
          if (to == null) return const SizedBox();
          return Row2(
            picture: const Glyph(Kind.folder, size: 40),
            title: list[i].name,
            subtitle: [for (final x in to.take(to.length - 1)) x.$2].join(' › '),
            onTap: () => _go(to),
          );
        },
      ),
    );
  }
}

/// My files or a disk, to be chosen: a disk says its room, or why it cannot be.
class _Place extends StatelessWidget {
  const _Place({super.key, required this.icon, required this.name, this.note, required this.on, this.onTap});
  final IconData icon;
  final String name;
  final String? note;
  final bool on;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    final kb = context.kb;
    return Semantics(
      selected: on,
      button: true,
      enabled: onTap != null,
      child: Opacity(
        opacity: onTap == null ? .45 : 1,
        child: InkWell(
          borderRadius: BorderRadius.circular(13),
          onTap: onTap,
          child: AnimatedContainer(
            duration: const Duration(milliseconds: 160),
            constraints: const BoxConstraints(minHeight: 52, maxWidth: 220),
            padding: const EdgeInsets.symmetric(horizontal: 13, vertical: 8),
            decoration: BoxDecoration(
              color: on ? kb.accent.withValues(alpha: .12) : kb.raised,
              borderRadius: BorderRadius.circular(13),
              border: Border.all(color: on ? kb.accent : Colors.transparent, width: 1.4),
            ),
            child: Row(mainAxisSize: MainAxisSize.min, children: [
              Icon(icon, size: 20, color: on ? kb.accent : kb.muted),
              const SizedBox(width: 10),
              Flexible(
                child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.start, children: [
                  Text(name, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodyMedium?.copyWith(fontWeight: FontWeight.w600)),
                  if (note != null) Text(note!, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodySmall),
                ]),
              ),
            ]),
          ),
        ),
      ),
    );
  }
}
