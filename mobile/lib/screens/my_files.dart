import 'dart:async';

import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../api.dart';
import '../disks.dart';
import '../i18n.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'disk_deck.dart' show listing;
import 'files.dart';
import 'shell.dart';

/// My files, the tab (ADR 0044). With disks besides KeptBox's own, the disks are tabs under the title,
/// swiped across as Photos' tabs are, with a down arrow at their end for the whole list; the disk in
/// front is the one Home shows. With none, it is My files as it always was.
class MyFilesTab extends StatefulWidget {
  const MyFilesTab({super.key, required this.app});
  final App app;

  @override
  State<MyFilesTab> createState() => _MyFilesTabState();
}

class _MyFilesTabState extends State<MyFilesTab> {
  int _step = 1; // which way the last change went, for the slide

  @override
  void initState() {
    super.initState();
    Disks.instance.load(widget.app.api);
  }

  Future<void> _go(String? nodeId) async {
    final all = <String?>[null, for (final d in Disks.instance.list) d.nodeId];
    _step = all.indexOf(nodeId) >= all.indexOf(Disks.instance.current) ? 1 : -1;
    await Disks.instance.choose(nodeId);
  }

  @override
  Widget build(BuildContext context) => ListenableBuilder(
        listenable: Disks.instance,
        builder: (context, _) {
          final app = widget.app, disks = Disks.instance;
          if (!disks.many) return FilesScreen(api: app.api, folderId: app.me.rootId, title: t('My files'), app: app);
          final on = disks.chosen;
          final id = on?.nodeId ?? app.me.rootId;
          return AnimatedSwitcher(
            duration: const Duration(milliseconds: 220),
            transitionBuilder: (child, animation) => SlideTransition(
              position: Tween(begin: Offset(child.key == ValueKey(id) ? .15 * _step : -.15 * _step, 0), end: Offset.zero).animate(CurvedAnimation(parent: animation, curve: Curves.easeOut)),
              child: FadeTransition(opacity: animation, child: child),
            ),
            child: FilesScreen(
              key: ValueKey(id),
              api: app.api,
              folderId: id,
              title: t('My files'),
              app: app,
              hideDisks: on == null,
              diskName: on?.name,
              below: DiskTabs(api: app.api, onChoose: _go),
              onSwipe: (step) => _go(disks.beside(step)),
            ),
          );
        },
      );
}

/// The disks as tabs: KeptBox's own first, a disk that is away dimmed with a hollow dot, and at the end
/// a down arrow that lists them all with their free room.
class DiskTabs extends StatelessWidget implements PreferredSizeWidget {
  const DiskTabs({super.key, required this.api, required this.onChoose});
  final Api api;
  final Future<void> Function(String? nodeId) onChoose;

  @override
  Size get preferredSize => const Size.fromHeight(46);

  @override
  Widget build(BuildContext context) {
    final disks = Disks.instance, kb = context.kb;
    Widget tab(String? id, String label, {bool away = false}) {
      final on = disks.current == id;
      return Padding(
        padding: const EdgeInsetsDirectional.only(end: 16),
        child: Tap(
          key: ValueKey('disk-tab-${id ?? 'keptbox'}'),
          onTap: () => onChoose(id),
          label: away ? '$label, ${t('Not connected')}' : label,
          child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.start, children: [
            Row(mainAxisSize: MainAxisSize.min, children: [
              Text(label, style: context.type.titleMedium?.copyWith(color: on ? kb.text : kb.faint)),
              if (away) ...[
                const SizedBox(width: 5),
                Container(width: 7, height: 7, decoration: BoxDecoration(shape: BoxShape.circle, border: Border.all(color: kb.faint, width: 1.5))),
              ],
            ]),
            const SizedBox(height: 6),
            AnimatedContainer(duration: const Duration(milliseconds: 180), height: 2, width: on ? 22 : 0, color: kb.accent),
          ]),
        ),
      );
    }

    return Padding(
      padding: const EdgeInsetsDirectional.fromSTEB(Gap.screen, 4, 4, 0),
      child: Row(children: [
        Expanded(
          child: SingleChildScrollView(
            scrollDirection: Axis.horizontal,
            child: Row(children: [
              tab(null, t('KeptBox')),
              for (final d in disks.list) tab(d.nodeId, d.name, away: !d.online),
            ]),
          ),
        ),
        IconButton(
          key: const ValueKey('disk-list'),
          tooltip: t('All disks'),
          icon: const Icon(LucideIcons.chevronDown, size: 22),
          onPressed: () {
            unawaited(Disks.instance.askRoom(api));
            _list(context);
          },
        ),
      ]),
    );
  }

  Future<void> _list(BuildContext context) async {
    final disks = Disks.instance, kb = context.kb;
    // The panel's own context closes the panel: the page's would close the page under it.
    Widget row(BuildContext c, String? id, String name, String detail, {bool away = false}) => Material(
          type: MaterialType.transparency, // the panel's colour is under it; the splash shows
          child: ListTile(
          key: ValueKey('disk-row-${id ?? 'keptbox'}'),
          leading: Icon(LucideIcons.hardDrive, color: away ? kb.faint : (disks.current == id ? kb.accent : kb.muted)),
          title: Text(name, style: away ? TextStyle(color: kb.muted) : null),
          subtitle: Text(detail),
          trailing: disks.current == id ? Icon(LucideIcons.check, color: kb.ink) : null,
          onTap: () {
            Navigator.pop(c);
            onChoose(id);
          },
          ),
        );
    await showPanel(
      context,
      (c) => SingleChildScrollView(
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.start, children: [
          Padding(padding: const EdgeInsets.fromLTRB(Gap.screen, 4, Gap.screen, 8), child: Text(t('Disks'), style: c.type.titleMedium)),
          ListenableBuilder(listenable: disks, builder: (_, _) => row(c, null, t('KeptBox'), disks.room == null ? t('Where KeptBox keeps your files') : t('{size} free', {'size': formatSize(disks.room!)}))),
          for (final d in disks.list)
            row(
              c,
              d.nodeId,
              d.name,
              [
                if (!d.online) t('Not connected') else if (d.indexing case final found?) listing(found) else t('{size} free', {'size': formatSize(d.free)}),
                if (!d.write) t('Reads only'),
                if (d.owner != null) t('From {name}', {'name': d.owner!}),
              ].join(' · '),
              away: !d.online,
            ),
          const SizedBox(height: 8),
        ]),
      ),
    );
  }
}
