import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../api.dart';
import '../favorites.dart';
import '../i18n.dart';
import '../offline.dart';
import '../transfers.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'actions.dart';
import 'albums.dart' show addToAlbum;
import 'files.dart' show justMade, markedLong, openFolder;
import 'shell.dart';
import 'viewer.dart' show openElsewhere;
import 'share_sheet.dart' show shareSheet;
import '../share_in.dart' show platform;
import '../media_exclusions.dart';

/// What a file is, without anything to do about it.
void showDetails(BuildContext context, Node n) => showPanel(
      context,
      (c) {
        final local = MaterialLocalizations.of(c);
        String date(int ms) => '${local.formatFullDate(DateTime.fromMillisecondsSinceEpoch(ms))} ${local.formatTimeOfDay(TimeOfDay.fromDateTime(DateTime.fromMillisecondsSinceEpoch(ms)))}';
        return Padding(
          padding: const EdgeInsets.fromLTRB(22, 8, 22, 20),
          child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.start, children: [
            Text(n.name, style: c.type.titleMedium),
            const SizedBox(height: 12),
            for (final (label, value) in [
              if (!n.isDir) (t('Size'), formatSize(n.size)),
              if (n.takenAt != null) (t('Taken'), date(n.takenAt!)),
              (t('Date'), date(n.mtime)),
              if (!n.isDir) (t('Type'), n.mime ?? '—'),
            ])
              Padding(padding: const EdgeInsets.symmetric(vertical: 5), child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: [SizedBox(width: 80, child: Text(label, style: c.type.bodySmall)), Expanded(child: Text(value, style: c.type.bodyMedium))])),
          ]),
        );
      },
    );

/// Keeps a file or folder on the phone, or stops. From a sheet it does as its line says; from a button
/// with no words ([ask]), stopping asks first. One kept with its folder can only leave with the folder,
/// and that always asks: it is more than was pressed.
Future<void> keepOffline(BuildContext context, Api api, Node n, {bool ask = false}) async {
  final o = Offline.instance;
  if (o.kept(n.id)) {
    if (ask && !await askSure(context, title: t('Stop keeping offline?'), body: t('{name} leaves this phone. It stays on your server.', {'name': n.name}), confirm: t('Stop keeping offline'))) return;
    return o.drop(n.id);
  }
  final folders = o.keptWith(n);
  if (folders.isNotEmpty) {
    final names = folders.map((r) => r.name).join(', ');
    if (!await askSure(context, title: t('Stop keeping {name} offline?', {'name': names}), body: t('This file is kept with that folder. The whole folder leaves this phone. It stays on your server.'), confirm: t('Stop keeping offline'))) return;
    for (final r in folders) {
      await o.drop(r.id);
    }
    return;
  }
  if (!context.mounted) return;
  say(context, t('Kept offline. It stays up to date on Wi-Fi.'), kind: Notice.success);
  await guard(context, () => Offline.instance.keep(api, n));
}

/// What can be done with a file: the four done most side by side on top, the rest as a list (C1, K1015).
/// [changed] is told when the list behind has something new. [trash] moves it to the trash the way the
/// screen behind wants it (a viewer asks first, and closes).
/// [reveal]: in a list that is not one folder (a kind's, Favorites), where it lies.
/// [rights]: in a folder shared with one, only what one may do is offered, nothing that would be refused (K713).
Future<void> showFileSheet(BuildContext context, Api api, Node n, {App? app, bool inShared = false, Rights rights = Rights.all, Future<void> Function()? changed, required Future<void> Function() trash, String? here, Future<void> Function(Node)? reveal, String? note, List<Widget> extra = const []}) => showPanel(
      context,
      (c) {
        void act(Future<void> Function() work) {
          Navigator.pop(c);
          work();
        }

        final after = changed ?? () async {};
        final zip = !n.isDir && n.name.toLowerCase().endsWith('.zip') && app != null;
        return SingleChildScrollView(
          child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(18, 2, 8, 10),
              child: Row(children: [
                Preview(api: api, node: n, size: 44),
                const SizedBox(width: 12),
                Expanded(
                  child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                    Text(n.name, maxLines: 2, overflow: TextOverflow.ellipsis, style: c.type.titleSmall),
                    if (note != null) Text(note, maxLines: 1, overflow: TextOverflow.ellipsis, style: c.type.bodySmall),
                  ]),
                ),
                IconButton(tooltip: t('Details'), icon: Icon(LucideIcons.info, size: 20, color: c.kb.muted), onPressed: () => act(() async => showDetails(context, n))),
              ]),
            ),
            // The four done most, side by side at the top, where they are close together (K1015).
            Padding(
              padding: const EdgeInsets.fromLTRB(8, 2, 8, 10),
              child: Row(children: [
                if (!inShared)
                  SheetTopAction(LucideIcons.share2, t('Share'), () => act(() => shareSheet(context, api, n)), primary: true)
                else if (!n.isDir)
                  SheetTopAction(LucideIcons.send, t('Send'), () => act(() => guard(context, () => Transfers.instance.shareFile(api, n))), primary: true),
                SheetTopAction(Offline.instance.isKept(n) ? LucideIcons.cloudOff : LucideIcons.cloudDownload, Offline.instance.isKept(n) ? t('Not offline') : t('Offline'), () => act(() => keepOffline(context, api, n))),
                SheetTopAction(Favorites.instance.of(n) ? LucideIcons.heartOff : LucideIcons.heart, Favorites.instance.of(n) ? t('Unfavorite') : t('Favorite'), () => act(() => guard(context, () => Favorites.instance.toggle(api, n)))),
                SheetTopAction(LucideIcons.folderDown, t('Save as…'), () => act(() => saveFileAs(context, api, n))),
              ]),
            ),
            Divider(height: 1, color: c.kb.line),
            const SizedBox(height: 4),
            if (!inShared && !n.isDir) SheetItem(dense: true, icon: LucideIcons.send, label: t('Send'), onTap: () => act(() => guard(context, () => Transfers.instance.shareFile(api, n)))),
            if (!n.isDir) SheetItem(dense: true, icon: LucideIcons.externalLink, label: t('Open with'), onTap: () => act(() => openElsewhere(context, api, n))),
            // On the phone's home screen, a folder as well as a file (K1202); it was only in the viewer.
            SheetItem(dense: true, icon: LucideIcons.smartphoneNfc, label: t('Add to home screen'), onTap: () => act(() => addToHomeScreen(context, n))),
            if (reveal != null && n.parentId != null) SheetItem(dense: true, icon: LucideIcons.folderOpen, label: t('Show in folder'), onTap: () => act(() => reveal(n))),
            // A photo or a video of one's own, into an album (K1714): from My files as from Photos.
            if (app != null && !inShared && n.album == null && (n.isImage || kindOf(n) == Kind.video))
              SheetItem(key: const ValueKey('sheet-add-to-album'), dense: true, icon: LucideIcons.imagePlus, label: t('Add to album'), onTap: () => act(() => addToAlbum(context, app, [n]))),
            if (rights.change)
              SheetItem(dense: true, icon: LucideIcons.pencil, label: t('Rename'), onTap: () => act(() async {
                    final name = await askText(context, title: t('Rename'), label: t('New name'), confirm: t('Rename'), value: n.name);
                    if (name != null && name.isNotEmpty && name != n.name && context.mounted) await guard(context, () => api.rename(n, name));
                    await after();
                  })),
            if (app != null) ...[
              if (rights.change) SheetItem(dense: true, icon: LucideIcons.folderInput, label: t('Move to…'), onTap: () => act(() => moveNodes(context, app, [n], after))),
              // Out of a shared folder into one's own files, whatever else one may do there.
              SheetItem(dense: true, icon: LucideIcons.copy, label: inShared ? t('Copy to My files') : t('Copy to…'), onTap: () => act(() => copyNodes(context, app, [n], after))),
              if (rights.add) SheetItem(dense: true, icon: LucideIcons.archive, label: t('Compress'), onTap: () => act(() => compressNodes(context, app, [n], here ?? n.parentId ?? app.me.rootId, after))),
            ],
            if (zip) ...[
              if (rights.add) SheetItem(dense: true, icon: LucideIcons.packageOpen, label: t('Unpack here'), onTap: () => act(() => _unpack(context, api, app, n, null, after, inShared: inShared, rights: rights))),
              // Where one chooses, with New folder there, as Move.
              SheetItem(dense: true, icon: LucideIcons.folderOutput, label: t('Unpack to…'), onTap: () => act(() async {
                    final into = await pickFolder(context, app, title: t('Unpack to…'), action: t('Unpack here'));
                    if (into != null && context.mounted) await _unpack(context, api, app, n, into, after);
                  })),
            ],
            // Its photos and videos on Photos, or not, from the folder itself (K1704): WhatsApp's stickers, say.
            if (app != null && !inShared && n.isDir) _ShowInPhotos(api: api, folder: n),
            if (app != null && !inShared && canVault([n])) SheetItem(dense: true, icon: LucideIcons.lock, label: t('Move to vault'), onTap: () => act(() => vaultNodes(context, app, [n], after))),
            ...extra, // what only this kind of item has, as a kept shared folder's Leave (K1132)
            if (rights.delete) SheetItem(dense: true, icon: LucideIcons.trash2, label: t('Move to trash'), danger: true, onTap: () => act(trash)),
          ]),
        );
      },
    );

/// Unpacks, saying that it works meanwhile. Which folder came out of it is then plain: brought into view and
/// marked where it lies in the list behind, and the notice opens it.
Future<void> _unpack(BuildContext context, Api api, App? app, Node n, String? into, Future<void> Function() after, {bool inShared = false, Rights rights = Rights.all}) async {
  say(context, t('Unpacking {name}…', {'name': n.name}), long: true);
  Node? made;
  final done = await guard(context, () async => made = await api.extract(n, into: into));
  if (!done) {
    if (!context.mounted) messenger.currentState?.hideCurrentSnackBar(); // else why is said in its place
    return;
  }
  final went = t('Unpacked into {name}', {'name': made!.name});
  if (!context.mounted) return messenger.currentState?.hideCurrentSnackBar();
  say(context, went, kind: Notice.success, action: t('Open'), onAction: () {
    if (context.mounted) guard(context, () => openFolder(context, api, app, made!, inShared: inShared, rights: rights));
  });
  await after();
  Transfers.instance.arrived.value++;
  markedLong = made!.id;
  justMade.value = made!.id;
}

/// A titled row of actions in a file's sheet, four to a row: the vault's sheet has them too.
class SheetGroup extends StatelessWidget {
  const SheetGroup(this.title, this.actions, {super.key});
  final String title;
  final List<Widget> actions;
  @override
  Widget build(BuildContext context) => actions.isEmpty
      ? const SizedBox()
      : Padding(
          // Groups apart, a title over each: one look finds the way (K711).
          padding: const EdgeInsets.fromLTRB(12, 10, 12, 2),
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
            Padding(padding: const EdgeInsets.fromLTRB(6, 0, 6, 8), child: Text(title, style: context.type.labelMedium?.copyWith(color: context.kb.muted, fontWeight: FontWeight.w600))),
            LayoutBuilder(
              builder: (_, box) => Wrap(children: [
                for (final a in actions) SizedBox(width: box.maxWidth / 4, child: a),
              ]),
            ),
          ]),
        );
}

class SheetAction extends StatelessWidget {
  const SheetAction(this.icon, this.label, this.onTap, {super.key});
  final IconData icon;
  final String label;
  final VoidCallback onTap;
  @override
  Widget build(BuildContext context) => Tap(
        onTap: onTap,
        label: label,
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 3, vertical: 6),
          child: Column(mainAxisSize: MainAxisSize.min, children: [
            Container(width: 50, height: 50, decoration: BoxDecoration(color: context.kb.raised, borderRadius: BorderRadius.circular(14), border: context.kb.isDark ? Border.all(color: context.kb.line) : null), child: Icon(icon, size: 22, color: context.kb.text)),
            const SizedBox(height: 7),
            // Readable at a glance, in the dark too (K808).
            SizedBox(height: 32, child: Text(label, maxLines: 2, textAlign: TextAlign.center, overflow: TextOverflow.ellipsis, style: context.type.labelMedium?.copyWith(color: context.kb.label, height: 1.15))),
          ]),
        ),
      );
}

/// A shortcut on the phone's home screen that opens [n]: a file in the viewer, a folder in Files (K1202).
Future<void> addToHomeScreen(BuildContext context, Node n) => guard(context, () async {
      await platform.invokeMethod('addShortcut', {'id': n.id, 'name': n.name, 'dir': n.isDir});
    });

/// "Show in Photos" for one of one's own folders, flipped in place, the sheet open, as the other switches
/// of the menus (K909). Off, its photos and videos leave Photos, the map and On this day (K1704).
class _ShowInPhotos extends StatefulWidget {
  const _ShowInPhotos({required this.api, required this.folder});
  final Api api;
  final Node folder;
  @override
  State<_ShowInPhotos> createState() => _ShowInPhotosState();
}

class _ShowInPhotosState extends State<_ShowInPhotos> {
  final exclusions = MediaExclusions.instance;
  bool failed = false; // an older server, which has no such list: nothing to show
  // The folders above it, from the top down: whether it is inside one Photos is kept to (2026-12-05).
  List<String>? above;

  @override
  void initState() {
    super.initState();
    _read();
  }

  Future<void> _read() async {
    try {
      if (exclusions.ids == null) await exclusions.load(widget.api);
      // Where it lies matters only when Photos is kept to some folders.
      if ((exclusions.kept ?? const {}).isNotEmpty) {
        final p = await widget.api.path(widget.folder.id);
        above = [for (final n in p) if (n.id != widget.folder.id) n.id];
      }
      if (mounted) setState(() {});
    } on Object {
      if (mounted) setState(() => failed = exclusions.ids == null);
    }
  }

  @override
  Widget build(BuildContext context) {
    final ids = exclusions.ids;
    if (failed) return const SizedBox();
    // Known once both lists and where it lies are: until then the switch waits.
    final ready = ids != null && (above != null || (exclusions.kept ?? const {}).isEmpty);
    final shown = !ready ? true : exclusions.shows(widget.folder.id, above ?? const []);
    Future<void> flip(bool v) async {
      if (await guard(context, () => exclusions.show(widget.api, widget.folder.id, v, above: above ?? const [])) && mounted) setState(() {});
    }

    return Tap(
      onTap: !ready ? null : () => flip(!shown),
      scale: .985,
      child: Padding(
        padding: const EdgeInsets.fromLTRB(22, 4, 14, 4),
        child: Row(children: [
          Icon(LucideIcons.image, size: 21, color: context.kb.icon),
          const SizedBox(width: 16),
          Expanded(child: Text(t('Show in Photos'), style: context.type.bodyLarge)),
          Switch(key: const ValueKey('show-in-photos'), value: shown, onChanged: !ready ? null : flip),
        ]),
      ),
    );
  }
}
