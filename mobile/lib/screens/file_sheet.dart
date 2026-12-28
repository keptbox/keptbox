import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:video_player/video_player.dart';

import '../api.dart';
import '../favorites.dart';
import '../i18n.dart';
import '../offline.dart';
import '../pictures.dart';
import '../phone_media.dart';
import '../phone.dart' show onIOS;
import '../transfers.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'actions.dart';
import 'albums.dart' show addToAlbum;
import 'files.dart' show justMade, markedLong, openFolder;
import '../locked.dart' show canLock;
import 'locked.dart' show lockNodes;
import 'photo_info.dart';
import 'rewind.dart';
import 'shell.dart';
import 'gallery.dart' show MediaFrame, ZoomBox;
import 'viewer.dart' show VideoPage, openElsewhere, videoOptions, videoView;
import 'share_sheet.dart' show shareSheet;
import '../share_in.dart' show platform;
import '../media_exclusions.dart';

/// What a file is, without anything to do about it.
void showDetails(BuildContext context, Node n, {Api? api}) {
  if (n is PhonePhoto || api != null && (n.mime?.startsWith('image/') == true || kindOf(n) == Kind.video)) {
    showPhotoDetails(context, api, n);
    return;
  }
  showPanel(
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
}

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
/// [lock]: puts it into the locked folder the way the screen behind wants it, as [trash].
/// [onBar]: what is on the bar this sheet is opened from (share, favorite, offline, open, move, copy, album, trash,
/// details): it is not here again (the owner, 2026-12-23).
/// [rights]: in a folder shared with one, only what one may do is offered, nothing that would be refused (K713).
/// A photo or a video of one's own, which can go into an album (K1714), or a song into one of songs (ADR 0094).
bool albumable(App? app, Node n, bool inShared) => app != null && !inShared && n.album == null && !n.locked && (n.isImage || const {Kind.video, Kind.audio}.contains(kindOf(n)));

Future<void> showFileSheet(BuildContext context, Api api, Node n, {App? app, bool inShared = false, Rights rights = Rights.all, Future<void> Function()? changed, required Future<void> Function() trash, String? here, Future<void> Function(Node)? reveal, String? note, List<Widget> extra = const [], Set<String> onBar = const {}, Future<void> Function()? lock, void Function(Node now)? replaced, bool inPhotos = true}) => showPanel(
      context,
      (c) {
        void act(Future<void> Function() work) {
          Navigator.pop(c);
          work();
        }

        final after = changed ?? () async {};
        final zip = !n.isDir && n.name.toLowerCase().endsWith('.zip') && app != null;
        final o = Offline.instance.isKept(n), loved = Favorites.instance.of(n);
        final album = albumable(app, n, inShared);
        // The four done most, side by side at the top, where they are close together (K1015); from a bar that has some
        // of them already, the next ones move up. The rest are in the list.
        final most = [
          for (final x in [
            if (album && onBar.contains('share')) ('album', LucideIcons.imagePlus, t('Add to album'), () => addToAlbum(context, app!, [n])),
            if (!inShared || !n.isDir) ('share', LucideIcons.share2, t('Share'), () => shareSheet(context, api, n, canLink: !inShared)),
            ('offline', o ? LucideIcons.cloudOff : LucideIcons.cloudDownload, o ? t('Not offline') : t('Offline'), () => keepOffline(context, api, n)),
            ('favorite', loved ? LucideIcons.heartOff : LucideIcons.heart, loved ? t('Unfavorite') : t('Favorite'), () => guard(context, () => Favorites.instance.toggle(api, n))),
            ('save', LucideIcons.folderDown, t('Save as…'), () => saveFileAs(context, api, n)),
            if (!n.isDir) ('open', LucideIcons.externalLink, t('Open with'), () => openElsewhere(context, api, n)),
            if (onBar.isNotEmpty && app != null && rights.change) ('move', LucideIcons.folderInput, t('Move to…'), () => moveNodes(context, app, [n], after)),
            if (onBar.isNotEmpty && app != null && !inShared) ('copy', LucideIcons.copy, t('Copy to…'), () => copyNodes(context, app, [n], after)),
          ])
            if (!onBar.contains(x.$1)) x,
        ].take(4).toList();
        final taken = {...onBar, for (final x in most) x.$1};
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
                if (!onBar.contains('details')) IconButton(tooltip: t('Details'), icon: Icon(LucideIcons.info, size: 20, color: c.kb.muted), onPressed: () => act(() async => showDetails(context, n, api: api))),
              ]),
            ),
            Padding(
              padding: const EdgeInsets.fromLTRB(8, 2, 8, 10),
              child: Row(children: [
                for (final (i, (_, icon, label, work)) in most.indexed) SheetTopAction(icon, label, () => act(work), primary: i == 0),
              ]),
            ),
            Divider(height: 1, color: c.kb.line),
            const SizedBox(height: 4),
            if (!n.isDir && !taken.contains('open')) SheetItem(dense: true, icon: LucideIcons.externalLink, label: t('Open with'), onTap: () => act(() => openElsewhere(context, api, n))),
            // On the phone's home screen, a folder as well as a file (K1202); it was only in the viewer.
            // iOS lets no app put one there.
            if (!onIOS) SheetItem(dense: true, icon: LucideIcons.smartphoneNfc, label: t('Add to home screen'), onTap: () => act(() => addToHomeScreen(context, n))),
            // Among all the photos, by its day: from a folder, an album or a search (the owner, 2026-12-23). Not a song, which has
            // albums too but no place there.
            if (album && inPhotos && kindOf(n) != Kind.audio)
              SheetItem(key: const ValueKey('sheet-in-photos'), dense: true, icon: LucideIcons.images, label: t('Show in Photos'), onTap: () => act(() async => app!.photo.value = n)),
            if (reveal != null && n.parentId != null) SheetItem(dense: true, icon: LucideIcons.folderOpen, label: t('Show in folder'), onTap: () => act(() => reveal(n))),
            // A photo or a video of one's own, into an album (K1714): from My files as from Photos.
            if (album && !taken.contains('album'))
              SheetItem(key: const ValueKey('sheet-add-to-album'), dense: true, icon: LucideIcons.imagePlus, label: t('Add to album'), onTap: () => act(() => addToAlbum(context, app!, [n]))),
            if (rights.change)
              SheetItem(dense: true, icon: LucideIcons.pencil, label: t('Rename'), onTap: () => act(() async {
                    final name = await askText(context, title: t('Rename'), label: t('New name'), confirm: t('Rename'), value: n.name);
                    if (name != null && name.isNotEmpty && name != n.name && context.mounted) await guard(context, () => api.rename(n, name));
                    await after();
                  })),
            if (rights.change && !n.isDir)
              SheetItem(dense: true, icon: LucideIcons.history, label: t('Version history…'), onTap: () => act(() => showVersions(context, api, n, (now) async {
                    replaced?.call(now);
                    await after();
                  }))),
            if (app != null) ...[
              if (rights.change && !taken.contains('move')) SheetItem(dense: true, icon: LucideIcons.folderInput, label: t('Move to…'), onTap: () => act(() => moveNodes(context, app, [n], after))),
              // Out of a shared folder into one's own files, whatever else one may do there.
              if (!taken.contains('copy')) SheetItem(dense: true, icon: LucideIcons.copy, label: inShared ? t('Copy to My files') : t('Copy to…'), onTap: () => act(() => copyNodes(context, app, [n], after))),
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
            // The folder as it was on a day, and back to it (the owner, 2026-12-24).
            if (app != null && !inShared && n.isDir)
              SheetItem(key: const ValueKey('sheet-rewind'), dense: true, icon: LucideIcons.history, label: t('Go back to a date…'), onTap: () => act(() async {
                    await Navigator.push(context, MaterialPageRoute<void>(builder: (_) => RewindScreen(app: app, at: (n.id, n.name))));
                    await after();
                  })),
            if (app != null && !inShared && canVault([n])) SheetItem(dense: true, icon: LucideIcons.lock, label: t('Move to vault'), onTap: () => act(() => vaultNodes(context, app, [n], after))),
            // A photo or a video, out of sight behind the phone's lock (ADR 0064).
            if (app != null && !inShared && canLock([n])) SheetItem(key: const ValueKey('sheet-lock'), dense: true, icon: LucideIcons.folderLock, label: t('Move to locked folder'), onTap: () => act(lock ?? () => lockNodes(context, app, [n], after))),
            ...extra, // what only this kind of item has, as a kept shared folder's Leave (K1132)
            if (rights.delete && !onBar.contains('trash')) SheetItem(dense: true, icon: LucideIcons.trash2, label: t('Move to trash'), danger: true, onTap: () => act(trash)),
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
        inkOnTop: true, // over the opaque tile (review rev-feel finding 2)
        borderRadius: BorderRadius.circular(14),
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
        // My files kept to is the files directly in it alone.
        above = [for (final n in p) if (n.id != widget.folder.id && n.parentId != null) n.id];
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

/// A picture or a film as it was, looked at before it is brought back: true when it is to be.
class VersionScreen extends StatelessWidget {
  const VersionScreen({super.key, required this.api, required this.node, required this.version, required this.date});
  final Api api;
  final Node node;
  final FileVersion version;
  final String date;

  /// Opens the film as it was. Tests put one of their own here.
  static Future<VideoPlayerController> Function(Api api, Node n, FileVersion v) film = (api, n, v) async {
    final at = api.versionUrl(n.id, v);
    return VideoPlayerController.networkUrl(Uri.parse(at), httpHeaders: api.auth, videoPlayerOptions: videoOptions(), viewType: await videoView(url: at, headers: api.auth));
  };

  @override
  Widget build(BuildContext context) => MediaFrame(
        bar: AppBar(
          backgroundColor: Colors.black54,
          foregroundColor: Colors.white,
          title: Text(date, style: const TextStyle(color: Colors.white, fontSize: 16)),
          actions: [
            TextButton.icon(
              style: TextButton.styleFrom(foregroundColor: Colors.white),
              icon: const Icon(LucideIcons.rotateCcw, size: 18),
              label: Text(t('Restore')),
              onPressed: () => Navigator.pop(context, true),
            ),
          ],
        ),
        child: kindOf(node) == Kind.video
            ? VideoPage(active: true, open: () => film(api, node, version))
            : ZoomBox(
                onZoom: (_) {},
                child: Image(
                  image: versionPicture(api, node, version, 2048),
                  fit: BoxFit.contain,
                  loadingBuilder: (_, child, part) => part == null ? child : const Center(child: CircularProgressIndicator()),
                  errorBuilder: (_, _, _) => Center(child: Text(t('Cannot show this picture'), style: const TextStyle(color: Colors.white70))),
                ),
              ),
      );
}

ImageProvider versionPicture(Api api, Node n, FileVersion v, int size) => ServerPicture(
      size >= 2048 ? viewLine : thumbLine,
      'version-${n.id}-${v.id}-$size',
      () => (api.versionPictureUrl(n.id, v, size), api.auth),
    );

/// What a file was before, each to be brought back.
Future<void> showVersions(BuildContext context, Api api, Node n, Future<void> Function(Node now) restored) {
  final local = MaterialLocalizations.of(context);
  final h24 = MediaQuery.alwaysUse24HourFormatOf(context);
  String date(int ms) {
    final at = DateTime.fromMillisecondsSinceEpoch(ms);
    return '${local.formatMediumDate(at)} ${local.formatTimeOfDay(TimeOfDay.fromDateTime(at), alwaysUse24HourFormat: h24)}';
  }

  // The file as it is now: a list or a viewer may hold it as it was.
  final lookup = Future.wait([api.node(n.id), api.versions(n.id)]);
  var busy = false;
  Future<void> bring(BuildContext c, Node now, FileVersion v) async {
    if (busy || !c.mounted) return;
    busy = true;
    Node? back;
    final done = await guard(c, () async => back = await api.restoreVersion(now, v.id));
    busy = false;
    if (!done || back == null) return;
    if (c.mounted) Navigator.pop(c);
    if (context.mounted) say(context, t('Restored the version from {date}. The replaced content is kept as a version.', {'date': date(v.at)}), kind: Notice.success);
    await restored(back!);
  }

  // To know which one to bring back, a picture and a film are seen, small here and large after a tap (the owner, 2026-12-23).
  final seen = n.isImage || kindOf(n) == Kind.image || kindOf(n) == Kind.video;
  Widget small(BuildContext c, ImageProvider picture) => ClipRRect(
        borderRadius: BorderRadius.circular(8),
        child: SizedBox.square(
          dimension: 52,
          child: ColoredBox(
            color: c.kb.raised,
            child: Image(image: picture, fit: BoxFit.cover, errorBuilder: (c, _, _) => Icon(kindOf(n) == Kind.video ? LucideIcons.film : LucideIcons.image, size: 20, color: c.kb.faint)),
          ),
        ),
      );
  return showPanel(context, (c) => FutureBuilder(
    future: lookup,
    builder: (c, s) {
      final now = s.data?[0] as Node?, items = (s.data?[1] as List<FileVersion>?) ?? const <FileVersion>[];
      Widget note(String text) => Padding(padding: const EdgeInsets.fromLTRB(22, 8, 22, 18), child: Text(text, style: c.type.bodySmall?.copyWith(color: c.kb.muted)));
      return Material(type: MaterialType.transparency, child: SingleChildScrollView(
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          Padding(padding: const EdgeInsets.fromLTRB(22, 2, 22, 10), child: Text(t('Versions of “{name}”', {'name': n.name}), maxLines: 2, overflow: TextOverflow.ellipsis, style: c.type.titleSmall)),
          if (s.hasError)
            note(s.error is ApiError ? (s.error! as ApiError).message : t('Something went wrong'))
          else if (now == null)
            const Padding(padding: EdgeInsets.all(24), child: Center(child: CircularProgressIndicator()))
          else ...[
            ListTile(leading: seen ? small(c, thumbnailOf(api, now, 256)) : null, title: Text(t('Current')), subtitle: Text(formatSize(now.size))),
            for (final v in items)
              ListTile(
                leading: seen ? small(c, versionPicture(api, now, v, 256)) : null,
                onTap: !seen
                    ? null
                    : () async {
                        final nav = Navigator.of(c, rootNavigator: true);
                        if (await nav.push<bool>(MaterialPageRoute(builder: (_) => VersionScreen(api: api, node: now, version: v, date: date(v.at)))) ?? false) {
                          if (c.mounted) await bring(c, now, v);
                        }
                      },
                title: Text(date(v.at)),
                subtitle: Text(formatSize(v.size)),
                trailing: TextButton.icon(
                  icon: const Icon(LucideIcons.rotateCcw, size: 17),
                  label: Text(t('Restore')),
                  onPressed: () => bring(c, now, v),
                ),
              ),
            note(items.isEmpty ? t('No earlier versions yet. When the file is replaced, the old one is kept here.') : t('Older versions are removed after a while; the three newest are always kept.')),
          ],
        ]),
      ));
    },
  ));
}
