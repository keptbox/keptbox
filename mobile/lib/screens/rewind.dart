import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../api.dart';
import '../i18n.dart';
import '../network_wait.dart' show unreachable;
import '../transfers.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'file_sheet.dart' show VersionScreen, versionPicture;
import 'files.dart';
import 'folder_picker.dart';
import 'shell.dart';
import 'viewer.dart' show openFile;

/// Files as they were on a day, as on the web (K1201; the owner, 2026-12-24: for one folder too): first which folder
/// and which day, on a calendar that marks the days something changed in it; then the folder as it was, to bring
/// single things back from, or to make all of it as it was then.
class RewindScreen extends StatefulWidget {
  const RewindScreen({super.key, required this.app, this.at});
  final App app;

  /// The folder it is opened for, its id and its name; all of My files without one.
  final (String, String)? at;
  @override
  State<RewindScreen> createState() => _RewindScreenState();
}

class _RewindScreenState extends State<RewindScreen> with ThereAgain {
  Api get api => widget.app.api;

  late (String, String) folder = widget.at ?? (widget.app.me.rootId, t('My files'));
  DateTime? from; // the earliest there is something from; none until the server has said
  Set<DateTime> changed = const {};
  int asked = 0;

  @override
  void initState() {
    super.initState();
    _range();
  }

  @override
  Future<void> loadAgain() => _range();

  Future<void> _range() async {
    final ask = ++asked;
    setState(() {
      from = null;
      failed = null;
    });
    try {
      final r = await api.rewindRange(folder.$1);
      if (!mounted || ask != asked) return;
      setState(() {
        from = r.from;
        changed = {for (final at in r.changes) DateUtils.dateOnly(at)};
      });
    } catch (e, stack) {
      wordsFor(e, stack); // its cause, for the list of errors
      if (mounted && ask == asked) setState(() => failed = e);
    }
  }

  Future<void> _choose() async {
    final id = await pickFolder(context, widget.app, title: t('Choose a folder'), action: t('Choose'));
    if (id == null || !mounted) return;
    var name = t('My files');
    if (id != widget.app.me.rootId && !await guard(context, () async => name = (await api.node(id)).name)) return;
    if (!mounted) return;
    folder = (id, name);
    await _range();
  }

  Future<void> _go(DateTime at) async {
    final done = await Navigator.push<bool>(context, MaterialPageRoute(builder: (_) => FolderThenScreen(app: widget.app, folder: folder, at: at)));
    if (done == true && mounted) Navigator.pop(context); // to the files as they are now
  }

  @override
  Widget build(BuildContext context) => Scaffold(
        appBar: AppBar(
          leading: IconButton(icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.maybePop(context)),
          titleSpacing: 0,
          title: Text(t('Rewind')),
        ),
        body: ListView(
          padding: EdgeInsets.fromLTRB(Gap.screen, 8, Gap.screen, navRoom(context) + 24),
          children: [
            Text(t('Choose a date: see what was there, open old versions, bring back what changed or went to the trash.'), style: context.type.bodyMedium?.copyWith(color: context.kb.muted)),
            const SizedBox(height: 14),
            Panel(
              padding: EdgeInsets.zero,
              child: Row2(key: const ValueKey('rewind-folder'), icon: LucideIcons.folder, title: folder.$2, onTap: _choose),
            ),
            const SizedBox(height: 12),
            if (failed case final why?)
              notLoaded(why, LucideIcons.history, _range)
            else if (from case final from?)
              RewindCalendar(key: ValueKey(folder.$1), from: from, changed: changed, onChoose: _go)
            else
              const Padding(padding: EdgeInsets.all(60), child: Center(child: CircularProgressIndicator())),
          ],
        ),
      );
}

/// A month at a time; only the days there is something to go back to can be chosen, with a dot under those something
/// changed on.
class RewindCalendar extends StatefulWidget {
  const RewindCalendar({super.key, required this.from, required this.changed, required this.onChoose});
  final DateTime from;
  final Set<DateTime> changed;
  final ValueChanged<DateTime> onChoose;

  /// The moment meant by a day and an hour: never before there was anything, nor later than now.
  static DateTime momentOf(DateTime day, TimeOfDay time, DateTime from, DateTime now) {
    final at = DateTime(day.year, day.month, day.day, time.hour, time.minute, 59), last = now.subtract(const Duration(minutes: 1));
    if (at.isBefore(from)) return from;
    return at.isAfter(last) ? (last.isBefore(from) ? from : last) : at;
  }

  @override
  State<RewindCalendar> createState() => _RewindCalendarState();
}

class _RewindCalendarState extends State<RewindCalendar> {
  final today = DateUtils.dateOnly(DateTime.now());
  late final first = DateUtils.dateOnly(widget.from);
  late DateTime month = DateTime(today.year, today.month);
  DateTime? day;
  TimeOfDay time = const TimeOfDay(hour: 23, minute: 59);

  Widget _day(BuildContext c, DateTime d) {
    final on = !d.isBefore(first) && !d.isAfter(today), picked = d == day, marked = on && widget.changed.contains(d);
    final ink = picked ? c.kb.onAccent : !on ? c.kb.faint.withValues(alpha: .5) : d == today ? c.kb.accent : c.kb.text;
    return Semantics(
      button: on,
      selected: picked,
      label: MaterialLocalizations.of(c).formatFullDate(d),
      excludeSemantics: true,
      child: InkResponse(
        key: ValueKey('day-${d.day}'),
        radius: 24,
        onTap: on ? () => setState(() => day = d) : null,
        child: Center(
          child: Container(
            width: 40,
            height: 40,
            decoration: BoxDecoration(shape: BoxShape.circle, color: picked ? c.kb.accent : null),
            child: Stack(alignment: Alignment.center, children: [
              Text('${d.day}', style: c.type.bodyMedium?.copyWith(color: ink, fontWeight: picked || d == today ? FontWeight.w700 : null)),
              if (marked) Positioned(bottom: 5, child: Container(key: ValueKey('changed-${d.day}'), width: 5, height: 5, decoration: BoxDecoration(shape: BoxShape.circle, color: picked ? c.kb.onAccent : c.kb.accent))),
            ]),
          ),
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final words = MaterialLocalizations.of(context), start = words.firstDayOfWeekIndex;
    final lead = (month.weekday % 7 - start) % 7, count = DateUtils.getDaysInMonth(month.year, month.month);
    void step(int n) => setState(() => month = DateUtils.addMonthsToMonthDate(month, n));
    final chosen = day;
    return Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
      Panel(
        padding: const EdgeInsets.fromLTRB(10, 8, 10, 12),
        child: Column(children: [
          Row(children: [
            IconButton(tooltip: words.previousMonthTooltip, icon: const Icon(LucideIcons.chevronLeft, size: 20), onPressed: month.isAfter(first) ? () => step(-1) : null),
            Expanded(child: Text(words.formatMonthYear(month), textAlign: TextAlign.center, style: context.type.titleSmall)),
            IconButton(tooltip: words.nextMonthTooltip, icon: const Icon(LucideIcons.chevronRight, size: 20), onPressed: DateUtils.isSameMonth(month, today) ? null : () => step(1)),
          ]),
          Row(children: [
            for (var i = 0; i < 7; i++) Expanded(child: Text(words.narrowWeekdays[(start + i) % 7], textAlign: TextAlign.center, style: context.type.bodySmall)),
          ]),
          const SizedBox(height: 4),
          for (var row = 0; row * 7 < lead + count; row++)
            Row(children: [
              for (var i = row * 7 - lead + 1; i <= row * 7 - lead + 7; i++)
                Expanded(child: SizedBox(height: 44, child: i < 1 || i > count ? null : _day(context, DateTime(month.year, month.month, i)))),
            ]),
        ]),
      ),
      const SizedBox(height: 12),
      Panel(
        padding: EdgeInsets.zero,
        child: Row2(
          key: const ValueKey('rewind-time'),
          icon: LucideIcons.clock,
          title: t('Time'),
          trailing: Text(words.formatTimeOfDay(time, alwaysUse24HourFormat: MediaQuery.alwaysUse24HourFormatOf(context)), style: context.type.bodyMedium),
          onTap: () async {
            final at = await showTimePicker(context: context, initialTime: time);
            if (at != null && mounted) setState(() => time = at);
          },
        ),
      ),
      const SizedBox(height: 16),
      FilledButton.icon(
        key: const ValueKey('rewind-go'),
        icon: const Icon(LucideIcons.history, size: 18),
        label: Text(t('Rewind')),
        onPressed: chosen == null ? null : () => widget.onChoose(RewindCalendar.momentOf(chosen, time, widget.from, DateTime.now())),
      ),
    ]);
  }
}

/// A folder as it was at a moment. Answers true once it was made so again.
class FolderThenScreen extends StatefulWidget {
  const FolderThenScreen({super.key, required this.app, required this.folder, required this.at});
  final App app;
  final (String, String) folder;
  final DateTime at;
  @override
  State<FolderThenScreen> createState() => _FolderThenScreenState();
}

class _FolderThenScreenState extends State<FolderThenScreen> with ThereAgain {
  late final view = ViewChoice('rewind-grid', onChange: () {
    if (mounted) setState(() {});
  });
  late (String, String) folder = widget.folder;
  List<(String, String)> trail = const [];
  List<RewindItem>? items;
  String sortKey = 'name';
  bool descending = false, busy = false;
  int asked = 0;

  Api get api => widget.app.api;

  @override
  void initState() {
    super.initState();
    view.load();
    _load();
  }

  @override
  Future<void> loadAgain() => _load();

  Future<void> _load() async {
    final ask = ++asked;
    try {
      final got = await api.folderAt(folder.$1, widget.at);
      if (!mounted || ask != asked) return;
      setState(() {
        items = got.items;
        failed = null;
        trail = [for (final f in got.path.take(got.path.length - 1)) (f.id, f.parentId == null ? t('My files') : f.name)];
      });
    } catch (e, stack) {
      final said = wordsFor(e, stack);
      if (!mounted || ask != asked) return;
      setState(() => failed = items == null ? e : null);
      if (items != null && !unreachable(e)) say(context, said, kind: Notice.error);
    }
  }

  void _into((String, String) to) {
    setState(() {
      folder = to;
      items = null;
      failed = null;
    });
    _load();
  }

  List<RewindItem> get _sorted {
    int by(Node a, Node b) => switch (sortKey) {
          'size' => a.size.compareTo(b.size),
          'date' => a.mtime.compareTo(b.mtime),
          'type' => kindOf(a).index.compareTo(kindOf(b).index),
          _ => a.name.toLowerCase().compareTo(b.name.toLowerCase()),
        };
    return [...items!]..sort((a, b) {
        if (a.node.isDir != b.node.isDir) return a.node.isDir ? -1 : 1;
        return descending ? by(b.node, a.node) : by(a.node, b.node);
      });
  }

  FileVersion _version(RewindItem i) => (id: i.version!, rev: 0, size: i.node.size, at: widget.at.millisecondsSinceEpoch);
  bool _seen(RewindItem i) => i.version != null && !i.trashed && (kindOf(i.node) == Kind.image || kindOf(i.node) == Kind.video);

  Future<void> _open(RewindItem i) async {
    final n = i.node;
    if (i.trashed) return _menu(i);
    if (n.isDir) return _into((n.id, n.name));
    if (i.version == null) return openFile(context, api, [for (final x in _sorted) if (!x.trashed && x.version == null && !x.node.isDir) x.node], n, onChanged: _load);
    if (!_seen(i)) return _menu(i);
    final back = await Navigator.of(context, rootNavigator: true).push<bool>(MaterialPageRoute(builder: (_) => VersionScreen(api: api, node: n, version: _version(i), date: _when(context))));
    if (back == true && mounted) await _bringBack(i);
  }

  Future<void> _bringBack(RewindItem i) async {
    final done = await guard(context, () => i.trashed ? api.restore(i.node) : api.restoreVersion(i.node, i.version!));
    if (!done || !mounted) return;
    Transfers.instance.arrived.value++;
    say(context, t('Brought back'), kind: Notice.success);
    await _load();
  }

  String? _became(RewindItem i) => i.trashed ? t('In the trash now') : i.version != null ? t('Changed since') : null;

  void _menu(RewindItem i) => showPanel(
        context,
        (c) => Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          Padding(padding: const EdgeInsets.fromLTRB(22, 2, 22, 6), child: FileName(i.node.name, style: c.type.titleMedium)),
          if (_became(i) case final now?) Padding(padding: const EdgeInsets.fromLTRB(22, 0, 22, 8), child: Text(now, style: c.type.bodySmall)),
          SheetItem(
            icon: i.trashed ? LucideIcons.undo2 : LucideIcons.rotateCcw,
            label: i.trashed ? t('Restore') : t('Bring back this version'),
            onTap: () {
              Navigator.pop(c);
              _bringBack(i);
            },
          ),
          const SizedBox(height: 8),
        ]),
      );

  String _when(BuildContext c) {
    final words = MaterialLocalizations.of(c);
    return '${words.formatShortDate(widget.at)} ${words.formatTimeOfDay(TimeOfDay.fromDateTime(widget.at), alwaysUse24HourFormat: MediaQuery.alwaysUse24HourFormatOf(c))}';
  }

  Future<void> _all() async {
    if (busy) return;
    setState(() => busy = true);
    try {
      final plan = await api.rollback(folder.$1, widget.at, apply: false);
      if (!mounted) return;
      final unknown = [if (plan.unknown > 0) t('{n} files were changed outside KeptBox, with no earlier version. They stay as they are.', {'n': formatCount(plan.unknown)})];
      if (plan.restored + plan.versions + plan.trashed == 0) return say(context, [t('Nothing has changed here since then.'), ...unknown].join('\n'), long: unknown.isNotEmpty);
      setState(() => busy = false); // it waits for the person now
      final sure = await askSure(
        context,
        title: '${folder.$2}: ${_when(context)}',
        body: [
          [
            t('Files brought back to their old contents: {n}', {'n': formatCount(plan.versions)}),
            t('Deleted items brought back: {n}', {'n': formatCount(plan.restored)}),
            t('Newer items moved to the trash: {n}', {'n': formatCount(plan.trashed)}),
          ].join('\n'),
          ...unknown,
          t('Are you sure? Everything here becomes as it was then: what did not exist then goes to the trash, what was deleted since comes back, what changed gets its old contents. From the trash and the versions it can be undone.'),
        ].join('\n\n'),
        confirm: t('Go back'),
      );
      if (!sure || !mounted) return;
      setState(() => busy = true);
      final done = await api.rollback(folder.$1, widget.at, apply: true);
      Transfers.instance.arrived.value++;
      if (!mounted) return;
      say(context, done.failed > 0 ? t('{n} steps could not be done.', {'n': done.failed}) : t('Done'), kind: done.failed > 0 ? Notice.error : Notice.success);
      Navigator.pop(context, true);
    } on ApiError catch (e) {
      if (mounted) say(context, e.message, kind: Notice.error);
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  Widget _list(BuildContext context) {
    final shown = _sorted;
    if (shown.isEmpty) return Empty(icon: LucideIcons.history, title: t('Nothing here then'), body: t('This folder held nothing at that date.'));
    Widget? picture(RewindItem i) => _seen(i) ? Image(image: versionPicture(api, i.node, _version(i), 256), fit: BoxFit.cover, errorBuilder: (_, _, _) => Glyph(kindOf(i.node), name: i.node.name)) : null;
    if (view.grid) {
      return PinchColumns(
        columns: view.columns,
        most: 5,
        onChange: view.setColumns,
        child: GridView.builder(
          padding: fileGridPadding.copyWith(bottom: 20),
          gridDelegate: fileGrid(context, view.columns),
          itemCount: shown.length,
          itemBuilder: (_, i) => FileCard(api: api, node: shown[i].node, picture: picture(shown[i]), marks: false, onTap: () => _open(shown[i]), onMenu: _became(shown[i]) == null ? null : () => _menu(shown[i])),
        ),
      );
    }
    return ListView.builder(
      padding: const EdgeInsets.only(top: 4, bottom: 20),
      itemCount: shown.length,
      itemBuilder: (_, i) {
        final it = shown[i], became = _became(it);
        return FileTile(
          api: api,
          node: it.node,
          picture: picture(it),
          marks: false,
          large: view.large,
          divideAfter: i < shown.length - 1,
          detail: became == null ? null : [if (!it.node.isDir && it.node.size >= 0) formatSize(it.node.size), became].join(' · '),
          onTap: () => _open(it),
          action: became == null ? const SizedBox(width: 12) : TextButton(onPressed: () => _bringBack(it), child: Text(t('Restore'))),
        );
      },
    );
  }

  @override
  Widget build(BuildContext context) => PopScope(
        // Back goes up a folder first, as far as the one it was opened for.
        canPop: folder.$1 == widget.folder.$1 || trail.isEmpty,
        onPopInvokedWithResult: (popped, _) {
          if (!popped) _into(trail.last);
        },
        child: Scaffold(
          appBar: AppBar(
            leading: IconButton(icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.maybePop(context)),
            titleSpacing: 0,
            title: Text(_when(context), maxLines: 1, overflow: TextOverflow.ellipsis),
            actions: [
              IconButton(
                tooltip: t('Sort by'),
                icon: const Icon(LucideIcons.arrowDownUp, size: 20),
                onPressed: () => showSortMenu(context, () => (sortKey, descending), (key, down) => setState(() {
                      sortKey = key;
                      descending = down;
                    })),
              ),
              ViewMenu(view: view),
            ],
            bottom: PathBar(trail: trail, here: folder.$2, onUp: (i) => _into(trail[i])),
          ),
          body: failed != null
              ? notLoaded(failed!, LucideIcons.history, _load)
              : items == null
                  ? const Center(child: CircularProgressIndicator())
                  : _list(context),
          bottomNavigationBar: Padding(
            padding: EdgeInsets.fromLTRB(Gap.screen, 10, Gap.screen, navRoom(context) + 12),
            child: FilledButton.icon(
              key: const ValueKey('rewind-all'),
              icon: busy ? const SizedBox.square(dimension: 18, child: CircularProgressIndicator(strokeWidth: 2)) : const Icon(LucideIcons.rotateCcw, size: 18),
              label: Text(t('Make it as it was then')),
              onPressed: items == null || busy ? null : _all,
            ),
          ),
        ),
      );
}
