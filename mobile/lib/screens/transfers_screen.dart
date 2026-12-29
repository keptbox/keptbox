import 'dart:async';
import 'dart:math';

import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../backup_monitor.dart';
import '../camera_backup.dart' show LiveFile;
import '../chores.dart';
import '../api.dart' show DuplicateCleanJob;
import '../phone_match.dart';
import '../folder_backup.dart' show WatchedFolder;
import '../i18n.dart';
import '../offline.dart';
import '../transfers.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import '../waits.dart';
import 'home.dart' show waitIcon;
import 'backup.dart';
import 'shell.dart' show App, stopWork, workIcon, workName;
import '../on_screen_timer.dart';
import '../works.dart';

/// Everything on its way, up and down, vault and backup included: how far, how fast, and a way to stop
/// it. Opened from the notification, from the bar over the screens, from the Backup page while a backup
/// runs, and from Account. What is done to many files at once is here too, and what waits says why (ADR 0067).
class TransfersScreen extends StatefulWidget {
  const TransfersScreen({super.key});

  static const _name = 'transfers';

  static Route<void> route() => MaterialPageRoute(settings: const RouteSettings(name: _name), builder: (_) => const TransfersScreen());

  /// Opens it, unless it is open already: a second tap on the notification should not pile them up.
  static void open(NavigatorState nav) {
    var shown = false;
    nav.popUntil((r) {
      shown = shown || (r.isCurrent && r.settings.name == _name);
      return true;
    });
    if (!shown) nav.push(route());
  }

  // Also while it looks: the page said nothing for minutes while thousands of files were looked through (K1702).
  static LiveBackup? get _backup => BackupMonitor.instance.live;

  /// In a few words, for a row in Settings.
  static String summary() {
    final going = Transfers.instance.active;
    final up = going.where((x) => x.up).length + Transfers.instance.queued + (_backup == null ? 0 : 1), down = going.where((x) => !x.up).length + Offline.instance.coming.length;
    final failed = Transfers.instance.items.where((x) => x.failed).length, other = Chores.instance.going.length + ServerWorks.instance.going.length + (PhoneMatch.instance.going ? 1 : 0);
    final wait = up + down + failed + other == 0 ? BackupMonitor.instance.wait : null;
    if (wait != null && (wait.why != Why.time || wait.left > 0)) return waitText(wait);
    return [
      if (up > 0) t('{n} uploading', {'n': up}),
      if (down > 0) t('{n} downloading', {'n': down}),
      if (failed > 0) t('{n} failed', {'n': failed}),
      if (other > 0) other == 1 ? t('1 other task') : t('{n} other tasks', {'n': other}),
      if (up + down + failed + other == 0) t('No active tasks'),
    ].join(' · ');
  }

  @override
  State<TransfersScreen> createState() => _TransfersScreenState();
}

void _backupPage(BuildContext context) {
  final app = App.current;
  if (app != null) Navigator.of(context).push(MaterialPageRoute(builder: (_) => BackupScreen(app: app)));
}

class _TransfersScreenState extends State<TransfersScreen> {
  late final int _start;
  late final bool _watching; // Home keeps the watch, but this page can come first, from a notification

  @override
  void initState() {
    super.initState();
    _watching = !BackupMonitor.instance.watching;
    BackupMonitor.instance.watch(); // a run in the background task says nothing by itself
    Transfers.instance.listShown = true;
    // On the side where something is going on.
    final going = Transfers.instance.items, none = TransfersScreen._backup == null && going.isEmpty && Offline.instance.coming.isEmpty;
    unawaited(_lookAtCleaning());
    _start = none && (Chores.instance.going.isNotEmpty || ServerWorks.instance.going.isNotEmpty || PhoneMatch.instance.going) ? 2 : TransfersScreen._backup == null && (going.isNotEmpty || Offline.instance.coming.isNotEmpty) && going.every((x) => !x.up) ? 1 : 0;
  }

  // Extra copies are cleaned up on the server, also with the app closed: it is asked, as nothing here knows.
  DuplicateCleanJob? _cleaning;
  ({int files, int done})? _erasing; // deleted for good: the files go after
  Timer? _look;

  Future<void> _lookAtCleaning() async {
    final api = App.current?.api;
    if (api == null) return;
    DuplicateCleanJob? job;
    try {
      job = await api.duplicateCleaningStatus();
    } on Exception {
      // Not reached: nothing is known of it.
    }
    unawaited(ServerWorks.instance.look(api)); // also what was begun on the web or another phone
    final gone = await api.deleting().then<({int files, int done})?>((x) => x, onError: (_) => null);
    if (!mounted) return;
    _erasing = gone;
    setState(() => _cleaning = job?.running ?? false ? job : null);
    _look = OnScreenTimer(Duration(seconds: _cleaning == null && gone == null ? 15 : 2), _lookAtCleaning);
  }

  @override
  void dispose() {
    _look?.cancel();
    if (_watching) BackupMonitor.instance.unwatch();
    Transfers.instance.listShown = false;
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => DefaultTabController(
        length: 3,
        animationDuration: const Duration(milliseconds: 180),
        initialIndex: _start,
        child: ListenableBuilder(
          listenable: Listenable.merge([Transfers.instance, BackupMonitor.instance, Offline.instance, Chores.instance, ServerWorks.instance, PhoneMatch.instance]),
          builder: (context, _) {
            final all = Transfers.instance.items, backup = TransfersScreen._backup, kept = Offline.instance.coming;
            final count = Transfers.instance.active.length + kept.length + (backup == null ? 0 : 1) + Chores.instance.going.length + ServerWorks.instance.going.length + (PhoneMatch.instance.going ? 1 : 0) + (_cleaning == null ? 0 : 1) + (_erasing == null ? 0 : 1);
            final canStop = all.any((x) => x.canPause && x.running), canGoOn = all.any((x) => x.paused);
            return Scaffold(
              appBar: AppBar(
                leading: IconButton(icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.pop(context)),
                titleSpacing: 0,
                title: Text(count == 0 ? t('No active tasks') : count == 1 ? t('1 active task') : t('{n} active tasks', {'n': count})),
                actions: [
                  if (all.isNotEmpty)
                    _Menu(
                      tip: t('More actions'),
                      choices: [
                        if (canStop) (t('Stop all'), LucideIcons.pause, Transfers.instance.pauseAll),
                        if (canGoOn) (t('Resume all'), LucideIcons.play, Transfers.instance.resumeAll),
                        (t('Cancel all'), LucideIcons.x, Transfers.instance.cancelAll),
                      ],
                    ),
                ],
                bottom: TabBar(tabs: [Tab(text: t('Upload')), Tab(text: t('Download')), Tab(text: t('Other'))]),
              ),
              body: TabBarView(physics: const QuickPages(), children: [
                _list(context, all.where((x) => x.up).toList(), backup: backup, up: true),
                _list(context, all.where((x) => !x.up).toList(), kept: kept),
                _others(),
              ]),
            );
          },
        ),
      );

  // What has something to send and does not: why, and the way to send it all the same.
  List<Widget> _waits(BackupMonitor m, App? app, List<WatchedFolder> cut) {
    void now([String? folder]) {
      if (app != null) m.run(app.api, app.me.rootId, allFolders: folder == null, folder: folder);
    }

    final wait = m.wait, byWhy = <Why, List<WatchedFolder>>{};
    for (final (f, w) in m.foldersWait) {
      if (!cut.contains(f)) (byWhy[w.why] ??= []).add(f);
    }
    return [
      if (wait != null && (wait.why != Why.time || wait.left > 0)) _WaitRow(name: m.enabled ? t('Photos and videos') : t('Backup'), wait: wait, now: wait.needsHelp ? null : now),
      for (final MapEntry(key: why, value: some) in byWhy.entries) _WaitRow(name: some.map((f) => f.name).join(', '), wait: Wait(why), now: why == Why.vault ? null : () => now(some.length == 1 ? some.single.uri : null)),
    ];
  }

  Widget _others() {
    final match = PhoneMatch.instance, clean = _cleaning, erasing = _erasing;
    final rows = [
      for (final w in ServerWorks.instance.going) _ServerWorkRow(key: ValueKey(w.id), work: w),
      for (final c in Chores.instance.going)
        _WorkRow(key: ObjectKey(c), icon: _choreIcon(c.kind), name: _choreName(c.kind), done: c.done, total: c.total, stop: c.stop),
      if (match.going) _WorkRow(icon: LucideIcons.gitCompare, name: t('Comparing the photos of this phone with your server'), done: match.done, total: match.total),
      if (erasing != null) _WorkRow(icon: LucideIcons.trash2, name: t('Deleting for good…'), done: erasing.done, total: erasing.files),
      if (clean != null) _WorkRow(icon: LucideIcons.copyX, name: t('Cleaning up extra copies'), done: clean.doneGroups, total: clean.totalGroups, stop: () => unawaited(App.current!.api.stopDuplicateCleaning().catchError((_) {}))),
    ];
    return rows.isEmpty ? Empty(icon: LucideIcons.circleCheck, title: t('Nothing here')) : ListView(padding: const EdgeInsets.symmetric(vertical: 4), children: rows);
  }

  Widget _list(BuildContext context, List<Transfer> items, {LiveBackup? backup, List<OfflineRoot> kept = const [], bool up = false}) {
    // Stopped by the person: it stays here, with the way on, rather than looking cancelled (K615).
    final m = BackupMonitor.instance, app = App.current;
    final stopped = up && backup == null && (m.photoState?.paused ?? false) ? m.photoState!.left : null;
    // A folder stopped before it was through stays here too, with the way on (K1702): it said "Nothing here".
    final cut = up && backup == null ? m.cutFolders : const <WatchedFolder>[];
    final waits = up && backup == null ? _waits(m, app, cut) : const <Widget>[];
    if (waits.isEmpty && items.isEmpty && backup == null && stopped == null && cut.isEmpty && kept.isEmpty && !(up && Transfers.instance.queued > 0)) return Empty(icon: LucideIcons.circleCheck, title: t('Nothing here'));
    return ListView(padding: const EdgeInsets.symmetric(vertical: 4), children: [
      if (up && Transfers.instance.queued > 0)
        _Line(
          picture: Container(decoration: BoxDecoration(color: context.kb.raised, borderRadius: BorderRadius.circular(10)), child: Icon(LucideIcons.hourglass, size: 22, color: context.kb.muted)),
          name: t('{n} waiting', {'n': Transfers.instance.queued}),
          state: t('They start as the ones above finish.'),
          fraction: 0,
          menu: _Actions([(t('Cancel the waiting ones'), LucideIcons.x, Transfers.instance.cancelQueue)]),
        ),
      ...waits,
      if (stopped != null)
        _StoppedBackupRow(
          name: t('Backup stopped'),
          state: t('Stopped. {n} still to go.', {'n': formatCount(stopped)}),
          goOn: () {
            if (app != null) m.run(app.api, app.me.rootId, allFolders: true);
          },
        ),
      if (cut.isNotEmpty)
        _StoppedBackupRow(
          name: cut.length == 1 ? cut.single.name : t('{n} folders', {'n': cut.length}),
          state: t('Stopped before it was through'),
          // One folder goes on alone; several, with the others, as the button does.
          goOn: () {
            if (app != null) cut.length == 1 ? m.run(app.api, app.me.rootId, folder: cut.single.uri) : m.run(app.api, app.me.rootId, allFolders: true);
          },
        ),
      if (backup != null) ...[
        BackupOverview(live: backup, onTap: () => _backupPage(context)),
        for (final f in backup.files) _BackupFileRow(key: ValueKey(f.key), file: f),
      ],
      for (final root in kept) _KeptRow(key: ValueKey(root.id), root: root),
      for (final x in items) _Row(key: ObjectKey(x), item: x),
    ]);
  }
}

class _Menu extends StatelessWidget {
  const _Menu({required this.tip, required this.choices});
  final String tip;
  final List<(String, IconData, VoidCallback)> choices;
  @override
  Widget build(BuildContext context) => PopupMenuButton<int>(
        popUpAnimationStyle: quickMenu,
        tooltip: tip,
        icon: const Icon(LucideIcons.ellipsisVertical, size: 20),
        onSelected: (i) => choices[i].$3(),
        itemBuilder: (c) => [
          for (final (i, choice) in choices.indexed)
            menuLine(c, i, choice.$2, choice.$1),
        ],
      );
}

/// What can be done to one line, as icons side by side: a menu was one tap too many for stopping.
class _Actions extends StatelessWidget {
  const _Actions(this.actions);
  final List<(String, IconData, VoidCallback)> actions;
  @override
  Widget build(BuildContext context) => Row(mainAxisSize: MainAxisSize.min, children: [
        for (final (tip, icon, act) in actions)
          IconButton(
            tooltip: tip,
            visualDensity: VisualDensity.compact,
            icon: Icon(icon, size: 19, color: icon == LucideIcons.x ? context.kb.muted : context.kb.text),
            onPressed: act,
          ),
      ]);
}

/// One line and a thin bar under it, however it got there.
class _Line extends StatelessWidget {
  const _Line({required this.picture, required this.name, required this.state, required this.fraction, required this.menu, this.speed, this.danger = false, this.onTap, this.percent = true});
  final bool percent; // a stopped one shows no percent that says nothing
  final Widget picture, menu;
  final String name, state;
  final String? speed;
  final double? fraction;
  final bool danger;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    final small = context.type.labelSmall?.copyWith(color: context.kb.muted);
    final line = Column(mainAxisSize: MainAxisSize.min, children: [
      Padding(
        padding: const EdgeInsets.fromLTRB(Gap.screen, 10, 2, 8),
        child: Row(children: [
          SizedBox.square(dimension: 44, child: picture),
          const SizedBox(width: 12),
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
              FileName(name, style: context.type.bodyMedium),
              const SizedBox(height: 4),
              Row(children: [
                Expanded(child: Text(state, maxLines: 2, overflow: TextOverflow.ellipsis, style: danger ? small?.copyWith(color: context.kb.danger) : small)),
                if (speed != null) Padding(padding: const EdgeInsets.only(left: 8), child: Text(speed!, style: small)),
                if (fraction != null && percent) Padding(padding: const EdgeInsets.only(left: 8), child: Text('${(fraction! * 100).round()} %', style: small)),
              ]),
            ]),
          ),
          menu,
        ]),
      ),
      LinearProgressIndicator(value: fraction, minHeight: 2, backgroundColor: context.kb.raised),
    ]);
    return onTap == null ? line : Tap(onTap: onTap!, child: line);
  }
}

class _Row extends StatelessWidget {
  const _Row({super.key, required this.item});
  final Transfer item;

  Widget _picture(BuildContext context) {
    final x = item, node = x.node, api = x.api, file = x.file;
    if (x.vault) return Center(child: Icon(LucideIcons.lock, size: 26, color: context.kb.muted));
    if (node != null && api != null) return Preview(api: api, node: node);
    if (file != null && kindOfName(x.name) == Kind.image) {
      final pixels = min(200, (44 * MediaQuery.devicePixelRatioOf(context)).round());
      return ClipRRect(
        borderRadius: BorderRadius.circular(filePictureRadius),
        child: Image.file(file, width: 44, height: 44, fit: BoxFit.cover, cacheWidth: pixels, errorBuilder: (_, _, _) => Glyph(Kind.image, name: x.name)),
      );
    }
    return Glyph(kindOfName(x.name), name: x.name);
  }

  @override
  Widget build(BuildContext context) {
    final x = item, how = Transfers.instance;
    final amount = x.total == 0 ? formatSize(x.sent) : '${formatSize(x.sent)} / ${formatSize(x.total)}';
    final state = x.failed
        ? x.error!
        : x.cancelled
            ? t('Stopping…')
            : x.paused
                ? '${t('Paused')} · $amount'
                : x.waiting
                    ? '${t('Waiting for the network')} · $amount'
                    : x.turn
                        ? t('Waiting for its turn')
                        : amount;
    return _Line(
      picture: _picture(context),
      name: x.name,
      state: state,
      danger: x.failed,
      // No figure yet, or none that means anything: it is not stuck, it is on its way.
      speed: !x.running || x.waiting || x.turn ? null : (x.speed > 0 ? '${formatSize(x.speed.round())}/s' : '∞'),
      fraction: x.total == 0 && x.running ? null : x.fraction,
      menu: _Actions([
        if (x.canPause && x.running) (t('Pause'), LucideIcons.pause, () => how.pause(x)),
        if (x.paused) (t('Resume'), LucideIcons.play, () => how.resume(x)),
        if (x.canRetry) (t('Retry'), LucideIcons.refreshCw, () => how.retry(x)),
        (t('Cancel'), LucideIcons.x, () => how.cancel(x)),
      ]),
    );
  }
}

/// A file or folder coming to be kept on the phone. Stopping it means no longer keeping it.
class _KeptRow extends StatelessWidget {
  const _KeptRow({super.key, required this.root});
  final OfflineRoot root;

  @override
  Widget build(BuildContext context) => _Line(
        picture: root.isDir
            ? Container(decoration: BoxDecoration(color: context.kb.raised, borderRadius: BorderRadius.circular(10)), child: Icon(LucideIcons.folder, size: 22, color: context.kb.ink))
            : Glyph(kindOfName(root.name), name: root.name),
        name: root.name,
        // Stopped by hand or waiting for the network, it says so, and goes on from the file in hand (K1112).
        state: Offline.instance.paused.contains(root.id)
            ? t('Paused')
            : Offline.instance.offline.contains(root.id)
                ? t('Waiting for the network')
                : t('Keeping offline…'),
        fraction: Offline.instance.progress[root.id],
        menu: _Actions([
          if (Offline.instance.paused.contains(root.id))
            (t('Resume'), LucideIcons.play, () => Offline.instance.resume(root.id))
          else
            (t('Pause'), LucideIcons.pause, () => Offline.instance.pause(root.id)),
          (t('Stop keeping offline'), LucideIcons.x, () => Offline.instance.drop(root.id)),
        ]),
      );
}

/// A backup run, which may be going on in the background task: all of it in one line, since that
/// task only writes down the file in hand.
/// The backup on top, whole (K1702): what it does and how far in a large percent, a bar, then how much of how
/// much, how fast, how many files and how long, each with its name under it, two by two; Stop at the end. While
/// it still looks, where it looks and how far. It took one crowded line before.
class BackupOverview extends StatelessWidget {
  const BackupOverview({super.key, required this.live, this.onTap});
  final LiveBackup live;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    final kb = context.kb, looking = live.looking;
    final muted = context.type.bodySmall?.copyWith(color: kb.muted);
    final number = context.type.titleMedium?.copyWith(fontWeight: FontWeight.w600, fontFeatures: const [FontFeature.tabularFigures()]);
    Widget figure(String value, String what, {Key? key}) => Expanded(
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
            Text(value, key: key, maxLines: 1, overflow: TextOverflow.ellipsis, style: number),
            const SizedBox(height: 2),
            Text(what, maxLines: 1, overflow: TextOverflow.ellipsis, style: muted),
          ]),
        );
    final title = looking ? lookingText(live) : (live.where == null ? t('Backing up') : t('Backing up {name}', {'name': live.where!}));
    final under = looking
        ? (live.where == null ? null : lookingDetail(live))
        : live.files.length > 1
            ? t('{n} files at once', {'n': live.files.length})
            : (live.files.isNotEmpty ? fileText(live.files.first.name) : live.name);
    final left = live.left;
    return Padding(
      padding: const EdgeInsets.fromLTRB(Gap.screen, 12, Gap.screen, 10),
      child: Panel(
        onTap: onTap,
        padding: const EdgeInsets.fromLTRB(18, 16, 18, 8),
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
            Padding(padding: const EdgeInsets.only(top: 2), child: Icon(looking ? LucideIcons.scanSearch : LucideIcons.cloudUpload, size: 20, color: kb.ink)),
            const SizedBox(width: 12),
            Expanded(
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                Text(title, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.titleSmall?.copyWith(color: kb.text, fontWeight: FontWeight.w600)),
                if (under != null) ...[const SizedBox(height: 2), Text(under, key: const ValueKey('overview-under'), maxLines: 1, overflow: TextOverflow.ellipsis, style: muted)],
              ]),
            ),
            if (!looking) ...[
              const SizedBox(width: 12),
              Text(t('{n}%', {'n': (live.fraction * 100).floor()}), key: const ValueKey('overview-percent'), style: context.type.headlineSmall?.copyWith(fontWeight: FontWeight.w600, fontFeatures: const [FontFeature.tabularFigures()])),
            ],
          ]),
          const SizedBox(height: 14),
          ClipRRect(
            borderRadius: BorderRadius.circular(3),
            child: LinearProgressIndicator(value: looking ? live.lookedPart : live.fraction, minHeight: 6, backgroundColor: kb.raised),
          ),
          if (!looking) ...[
            const SizedBox(height: 16),
            Row(children: [
              figure(live.bytesTotal > 0 ? '${formatSize(live.bytesThrough)} / ${formatSize(live.bytesTotal)}' : formatSize(live.bytes), live.bytesTotal > 0 ? t('Uploaded') : t('Sent'), key: const ValueKey('overview-size')),
              figure(live.speed > 0 ? '${formatSize(live.speed.round())}/s' : '–', t('Speed')),
            ]),
            const SizedBox(height: 12),
            Row(children: [
              figure('${formatCount(live.done)} / ${formatCount(live.total)}', t('Files'), key: const ValueKey('overview-files')),
              figure(left == null ? '–' : shortTime(left), t('Time left')),
            ]),
            if (live.away) Padding(padding: const EdgeInsets.only(top: 10), child: Text(waitText(const Wait(Why.server)), style: muted?.copyWith(color: kb.warning))),
            if (live.failed > 0) Padding(padding: const EdgeInsets.only(top: 10), child: Text(t('{n} could not be sent', {'n': formatCount(live.failed)}), style: muted?.copyWith(color: kb.danger))),
          ],
          const SizedBox(height: 6),
          Align(
            alignment: AlignmentDirectional.centerEnd,
            // Pressed, it says so until the run has ended: pressing again did nothing one could see (K1702).
            child: BackupMonitor.instance.stopping
                ? TextButton.icon(onPressed: null, icon: const SizedBox.square(dimension: 16, child: CircularProgressIndicator(strokeWidth: 1.6)), label: Text(t('Stopping…')))
                : TextButton.icon(onPressed: BackupMonitor.instance.pause, icon: const Icon(LucideIcons.pause, size: 18), label: Text(t('Stop'))),
          ),
        ]),
      ),
    );
  }
}

/// A backup the person stopped: what is left, and going on with one tap. Nothing of it was undone.
class _StoppedBackupRow extends StatelessWidget {
  const _StoppedBackupRow({required this.name, required this.state, required this.goOn});
  final String name, state;
  final VoidCallback goOn;

  @override
  Widget build(BuildContext context) => _Line(
        picture: Container(decoration: BoxDecoration(color: context.kb.raised, borderRadius: BorderRadius.circular(10)), child: Icon(LucideIcons.pause, size: 22, color: context.kb.warning)),
        name: name,
        state: state,
        fraction: 0,
        percent: false,
        onTap: () => _backupPage(context),
        menu: _Actions([(t('Go on'), LucideIcons.play, goOn)]),
      );
}

/// A backup that has something to do and waits: for what, and starting it all the same.
class _WaitRow extends StatelessWidget {
  const _WaitRow({required this.name, required this.wait, this.now});
  final String name;
  final Wait wait;
  final VoidCallback? now;

  @override
  Widget build(BuildContext context) => _Line(
        picture: Container(decoration: BoxDecoration(color: context.kb.raised, borderRadius: BorderRadius.circular(10)), child: Icon(waitIcon(wait.why), size: 22, color: context.kb.warning)),
        name: name,
        state: waitText(wait),
        fraction: 0,
        percent: false,
        onTap: () => _backupPage(context),
        menu: _Actions([if (now != null) (t('Back up now'), LucideIcons.play, now!)]),
      );
}

String _choreName(ChoreKind kind) => switch (kind) {
      ChoreKind.trash => t('Moving to the trash'),
      ChoreKind.restore => t('Restoring from the trash'),
      ChoreKind.move => t('Moving'),
      ChoreKind.copy => t('Copying'),
      ChoreKind.emptyTrash => t('Emptying the trash'),
      ChoreKind.clean => t('Freeing up space on this phone'),
    };

IconData _choreIcon(ChoreKind kind) => switch (kind) {
      ChoreKind.trash || ChoreKind.emptyTrash => LucideIcons.trash2,
      ChoreKind.restore => LucideIcons.undo2,
      ChoreKind.move => LucideIcons.folderInput,
      ChoreKind.copy => LucideIcons.copy,
      ChoreKind.clean => LucideIcons.smartphone,
    };

/// What the server moves or copies: how much of it, how long it still takes, and a way to stop it.
class _ServerWorkRow extends StatelessWidget {
  const _ServerWorkRow({super.key, required this.work});
  final ServerWork work;

  @override
  Widget build(BuildContext context) {
    final left = work.left(DateTime.now());
    return _Line(
      picture: Container(decoration: BoxDecoration(color: context.kb.raised, borderRadius: BorderRadius.circular(10)), child: Icon(workIcon(work), size: 22, color: context.kb.ink)),
      name: workName(work),
      state: [
        if (work.bytes > 0) '${formatSize(work.doneBytes)} / ${formatSize(work.bytes)}' else if (work.arrange) work.files > 0 ? '${formatCount(work.doneFiles)} / ${formatCount(work.files)}' : t('Looking at the photos…') else work.items == 1 ? t('1 item') : t('{n} items', {'n': formatCount(work.items)}),
        if (left != null) leftText(left),
      ].join(' · '),
      fraction: work.fraction,
      menu: _Actions([(t('Stop'), LucideIcons.x, () => unawaited(stopWork(context, work)))]),
    );
  }
}

/// Something done to many files at once, with how many of them.
class _WorkRow extends StatelessWidget {
  const _WorkRow({super.key, required this.icon, required this.name, required this.done, required this.total, this.stop});
  final IconData icon;
  final String name;
  final int done, total;
  final VoidCallback? stop;

  @override
  Widget build(BuildContext context) => _Line(
        picture: Container(decoration: BoxDecoration(color: context.kb.raised, borderRadius: BorderRadius.circular(10)), child: Icon(icon, size: 22, color: context.kb.ink)),
        name: name,
        state: total == 0 ? t('Working…') : t('{done} of {total}', {'done': formatCount(done), 'total': formatCount(total)}),
        fraction: total == 0 || done == 0 ? null : done / total,
        menu: _Actions([if (stop != null) (t('Stop'), LucideIcons.x, stop!)]),
      );
}

/// One file of a backup on its way. Skipping it leaves it for the next run.
class _BackupFileRow extends StatelessWidget {
  const _BackupFileRow({super.key, required this.file});
  final LiveFile file;

  @override
  Widget build(BuildContext context) {
    final speed = file.speed(DateTime.now().millisecondsSinceEpoch);
    return _Line(
      picture: Glyph(kindOfName(file.name), name: file.name),
      name: fileText(file.name), // which file it is, is said nowhere outside the vault
      state: '${formatSize(file.sent)} / ${formatSize(file.size)}',
      speed: speed > 0 ? '${formatSize(speed.round())}/s' : null,
      fraction: file.fraction,
      menu: _Actions([(t('Skip for now'), LucideIcons.x, () => BackupMonitor.instance.skip(file.key))]),
    );
  }
}
