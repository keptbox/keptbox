import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:keptbox_folders/keptbox_folders.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../api.dart';
import '../folder_backup.dart';
import '../i18n.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'shell.dart';

/// Which of a folder's sub-folders go (ADR 0110). Read one level at a time, as each is opened: a folder of thousands of
/// files takes minutes to list whole. What is not said to stay goes, a new one too.
class SubFoldersPage extends StatefulWidget {
  const SubFoldersPage({super.key, required this.folder, required this.onChange, this.id, this.path = '', this.inside = Folders.inside});
  final WatchedFolder folder;
  final Future<void> Function(List<String> without) onChange;
  final String? id; // of the folder shown; null: the backed-up one itself
  final String path; // its path in that one
  final Future<List<({String id, String name})>> Function(String uri, [String? id]) inside;
  @override
  State<SubFoldersPage> createState() => _SubFoldersPageState();
}

class _SubFoldersPageState extends State<SubFoldersPage> {
  late List<String> without = widget.folder.without;
  List<({String id, String name})>? folders;
  bool failed = false;

  @override
  void initState() {
    super.initState();
    _read();
  }

  Future<void> _read() async {
    setState(() => failed = false);
    try {
      final got = await widget.inside(widget.folder.uri, widget.id);
      got.sort((a, b) => a.name.toLowerCase().compareTo(b.name.toLowerCase()));
      if (mounted) setState(() => folders = [for (final f in got) if (widget.folder.hidden || !f.name.startsWith('.')) f]);
    } on PlatformException {
      if (mounted) setState(() => failed = true);
    }
  }

  String _path(String name) => widget.path.isEmpty ? name : '${widget.path}/$name';

  Future<void> _set(List<String> next) async {
    setState(() => without = next);
    await widget.onChange(next);
  }

  // Whoever turns one on again has all of it, also what was said of the folders in it.
  Future<void> _turn(String path, bool on) => _set(on ? [for (final w in without) if (w != path && !w.startsWith('$path/')) w] : [...without, path]);

  Widget _row(({String id, String name}) f) {
    final path = _path(f.name), on = !without.contains(path), below = without.where((w) => w.startsWith('$path/')).length;
    return Row2(
      key: ValueKey('sub-$path'),
      icon: on ? LucideIcons.folder : LucideIcons.folderX,
      title: f.name,
      subtitle: !on
          ? t('Stays on the phone')
          : below == 0
              ? null
              : below == 1
                  ? t('1 folder in it stays')
                  : t('{n} folders in it stay', {'n': below}),
      trailing: Switch(value: on, onChanged: (v) => _turn(path, v)),
      onTap: !on
          ? null
          : () => Navigator.of(context).push(MaterialPageRoute(
              builder: (_) => SubFoldersPage(folder: widget.folder.copyWith(without: without), id: f.id, path: path, onChange: _set, inside: widget.inside))),
    );
  }

  @override
  Widget build(BuildContext context) => Scaffold(
        appBar: AppBar(
          leading: IconButton(tooltip: t('Back'), icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.pop(context)),
          titleSpacing: 0,
          title: Text(widget.path.isEmpty ? t('Sub-folders') : widget.path.split('/').last, overflow: TextOverflow.ellipsis),
        ),
        body: ListView(padding: EdgeInsets.fromLTRB(Gap.screen, 6, Gap.screen, navRoom(context) + 20), children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(6, 2, 6, 14),
            child: Text(t('Those turned off stay on the phone. New folders go too, until you turn them off. Nothing is deleted on your server.'), style: context.type.bodySmall),
          ),
          if (failed)
            RowGroup([Row2(icon: LucideIcons.circleAlert, title: t('The phone does not open this folder'), subtitle: t('Try again'), chevron: false, onTap: _read)])
          else if (folders == null)
            Column(key: const ValueKey('subs-looking'), children: [for (var i = 0; i < 4; i++) const Padding(padding: EdgeInsets.symmetric(vertical: 5), child: Skeleton(height: 48))])
          else if (folders!.isEmpty)
            Padding(padding: const EdgeInsets.all(6), child: Text(t('No folders in here'), style: context.type.bodyMedium?.copyWith(color: context.kb.muted)))
          else
            RowGroup([for (final f in folders!) _row(f)]),
        ]),
      );
}

/// Why files stay, in words.
String staysText(Stays why) => switch (why) {
      Stays.sent => t('On your server already'),
      Stays.gone => t('No longer in the vault'),
      Stays.folder => t('In a sub-folder you left out'),
      Stays.hidden => t('Hidden files'),
      Stays.type => t('Excluded file types'),
      Stays.word => t('Excluded words in the name'),
      Stays.size => t('Too large or too small'),
      Stays.date => t('Older than the date you chose'),
    };

String filesText(int n) => n == 1 ? t('1 file') : t('{n} files', {'n': formatCount(n)});

/// What a run of this folder would do, before it does it (ADR 0110): how much goes and from where, what stays and why.
/// It changes nothing, on either side.
class FolderLookPage extends StatefulWidget {
  const FolderLookPage({super.key, required this.folder, required this.phone, this.api, this.rootId = '', this.wait, this.onRun});
  final WatchedFolder folder;
  final FolderPhone phone;
  final Api? api;
  final String rootId;
  final String? wait; // what a run would wait for now, in words
  final VoidCallback? onRun;
  @override
  State<FolderLookPage> createState() => _FolderLookPageState();
}

class _FolderLookPageState extends State<FolderLookPage> {
  RunLook? look;
  bool failed = false, left = false;
  int seen = 0;

  @override
  void initState() {
    super.initState();
    _look();
  }

  @override
  void dispose() {
    left = true; // a big folder's listing ends with the page
    super.dispose();
  }

  Future<void> _look() async {
    setState(() {
      failed = false;
      seen = 0;
    });
    try {
      final got = await lookOver(widget.phone, widget.folder, api: widget.api, rootId: widget.rootId, stop: () => left, counted: (n) {
        if (mounted) setState(() => seen = n);
      });
      if (mounted) setState(() => look = got);
    } on ListingStopped {
      // Gone back meanwhile.
    } on PlatformException {
      if (mounted) setState(() => failed = true);
    }
  }

  Widget _line(IconData icon, String title, String much, {Color? color}) =>
      Row2(icon: icon, color: color, title: title, chevron: false, trailing: Text(much, style: context.type.bodyMedium?.copyWith(color: context.kb.muted)));

  List<Widget> _found(RunLook l) {
    final into = l.into.entries.toList()..sort((a, b) => b.value.$2.compareTo(a.value.$2));
    final stays = [for (final why in Stays.values) if (l.stays[why] case final n?) (why, n)];
    return [
      Panel(
        key: const ValueKey('look-goes'),
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          Text(l.goes == 0 ? t('Nothing to send') : '${filesText(l.goes)} · ${formatSize(l.bytes)}', style: context.type.headlineSmall),
          const SizedBox(height: 4),
          Text(
              l.goes == 0
                  ? l.stays[Stays.gone] == null
                      ? t('All that is to go is on your server.')
                      : t('What was deleted in the vault does not go again by itself. “Compare from the start” sends it.')
                  : widget.folder.lastRun == null || widget.folder.doubts
                      ? t('At most this much goes. What your server has already is not sent again.')
                      : t('This much would go now.'),
              style: context.type.bodySmall),
          if (l.goes > 0 && widget.wait != null) Padding(padding: const EdgeInsets.only(top: 4), child: Text(widget.wait!, style: context.type.bodySmall)),
        ]),
      ),
      if (into.isNotEmpty) ...[
        GroupHead(t('What goes')),
        RowGroup([
          for (final e in into.take(30)) _line(LucideIcons.folder, e.key.isEmpty ? widget.folder.name : e.key, '${filesText(e.value.$1)} · ${formatSize(e.value.$2)}'),
          if (into.length > 30) _line(LucideIcons.ellipsis, t('{n} more folders', {'n': formatCount(into.length - 30)}), ''),
        ]),
      ],
      if (l.sent > 0 || stays.isNotEmpty) ...[
        GroupHead(t('What stays as it is')),
        RowGroup([
          if (l.sent > 0) _line(LucideIcons.circleCheck, staysText(Stays.sent), filesText(l.sent), color: context.kb.success),
          for (final (why, n) in stays) _line(LucideIcons.smartphone, staysText(why), filesText(n)),
        ]),
      ],
      if (l.leaves > 0) ...[
        GroupHead(t('What leaves the phone')),
        RowGroup([
          Row2(
            key: const ValueKey('look-leaves'),
            icon: LucideIcons.smartphone,
            title: '${filesText(l.leaves)} · ${formatSize(l.leavesBytes)}',
            subtitle: t('After the backup, those your server has just the same. Each is compared first.'),
            chevron: false,
          ),
        ]),
      ],
      if ((l.goes > 0 || l.leaves > 0) && widget.onRun != null)
        Padding(
          padding: const EdgeInsets.only(top: 22),
          child: FilledButton.icon(
            key: const ValueKey('look-run'),
            style: FilledButton.styleFrom(minimumSize: const Size.fromHeight(50)),
            onPressed: () {
              Navigator.pop(context);
              widget.onRun!();
            },
            icon: const Icon(LucideIcons.refreshCw, size: 18),
            label: Text(t('Back up now')),
          ),
        ),
    ];
  }

  @override
  Widget build(BuildContext context) => Scaffold(
        appBar: AppBar(
          leading: IconButton(tooltip: t('Back'), icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.pop(context)),
          titleSpacing: 0,
          title: Text(t('What would go'), overflow: TextOverflow.ellipsis),
        ),
        body: ListView(padding: EdgeInsets.fromLTRB(Gap.screen, 6, Gap.screen, navRoom(context) + 20), children: [
          if (failed)
            RowGroup([Row2(icon: LucideIcons.circleAlert, title: t('The phone does not open this folder'), subtitle: t('Try again'), chevron: false, onTap: _look)])
          else if (look case final l?)
            ..._found(l)
          else
            Panel(
              key: const ValueKey('look-looking'),
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                Text(t('Looking through the folder'), style: context.type.titleMedium),
                const SizedBox(height: 4),
                Text(seen == 0 ? t('Nothing is sent or changed.') : t('{n} files seen so far', {'n': formatCount(seen)}), style: context.type.bodySmall),
                const SizedBox(height: 14),
                const LinearProgressIndicator(),
              ]),
            ),
        ]),
      );
}
