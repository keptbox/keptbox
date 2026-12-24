import 'dart:async';
import 'dart:io' show FileSystemException;

import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:keptbox_folders/keptbox_folders.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:photo_manager/photo_manager.dart' show PhotoManager;
import 'package:shared_preferences/shared_preferences.dart';

import '../api.dart';
import '../i18n.dart';
import '../locked.dart';
import '../locked_phone.dart';
import '../network_wait.dart' show unreachable;
import '../phone.dart' show onIOS;
import '../phone_delete.dart' show PhoneDelete;
import '../phone_media.dart' show PhoneFolder, PhoneLibrary, PhonePhoto, PhotoBadge;
import '../phone_words.dart';
import '../share_in.dart' show platform, secureScreen;
import '../transfers.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'albums.dart' show AlbumsView, pickPhotos;
import 'photos.dart';
import 'shell.dart';

const _route = 'locked-folder';

Future<void> openLocked(BuildContext context, App app) =>
    Navigator.of(context, rootNavigator: true).push(MaterialPageRoute(settings: const RouteSettings(name: _route), builder: (_) => LockedScreen(app: app)));

/// The locked folder (ADR 0064): behind the phone's own lock, and then the Photos page with what is in it.
class LockedScreen extends StatefulWidget {
  const LockedScreen({super.key, required this.app});
  final App app;
  @override
  State<LockedScreen> createState() => _LockedScreenState();
}

class _LockedScreenState extends State<LockedScreen> with WidgetsBindingObserver {
  late final folder = LockedFolder(widget.app.api, widget.app.me.username);
  final changed = ValueNotifier(0);
  bool seen = false; // it was open: what is on screen stays under the lock when it closes
  Route<void>? cover;
  Timer? idle;
  int alone = 0; // those only on this phone that nobody has asked to back up yet

  @override
  void initState() {
    super.initState();
    LockedFolder.current = folder;
    unawaited(LockedBackup.instance.goOn(widget.app.api, widget.app.me.rootId, widget.app.me.username));
    WidgetsBinding.instance.addObserver(this);
    GestureBinding.instance.pointerRouter.addGlobalRoute(_touched);
    idle = Timer.periodic(const Duration(seconds: 20), (_) => folder.checkIdle());
    secureScreen(true); // not in screenshots, nor in the list of recent apps
    lockedLeaving.addListener(_left);
    folder.addListener(_moved);
    LockedPhone.instance.addListener(_count);
    LockedMoves.instance.addListener(_coming);
    folder.look();
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    GestureBinding.instance.pointerRouter.removeGlobalRoute(_touched);
    idle?.cancel();
    folder.removeListener(_moved);
    LockedPhone.instance.removeListener(_count);
    LockedMoves.instance.removeListener(_coming);
    folder.leave();
    lockedLeaving.removeListener(_left);
    changed.dispose();
    secureScreen(false);
    super.dispose();
  }

  void _touched(PointerEvent e) {
    if (e is PointerDownEvent) folder.touch();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    // The small window of a film is no leaving, and neither is the phone's own question, which only pauses for a moment.
    if (state == AppLifecycleState.paused) folder.wentAway();
    if (state == AppLifecycleState.detached) folder.lock(); // closed, though the app lives on for a transfer
    if (state == AppLifecycleState.resumed && folder.cameBack()) _askAgain();
  }

  // The lock on the whole app asks first where there is one; the same answer does for this.
  Future<void> _askAgain() async {
    final asked = !AppLock.unlocked.value && ((await SharedPreferences.getInstance()).getBool('app-lock') ?? false);
    await AppLock.passed();
    if (mounted) await folder.unlock(passed: asked);
  }

  // Said while they are on their way; once they are in, [LockedMoves] has the page read again.
  int _under = LockedMoves.instance.left;
  void _coming() {
    if (!mounted) return;
    setState(() => _under = LockedMoves.instance.left);
  }

  // What was being deleted is, or stayed: read again.
  void _left() {
    if (lockedLeaving.value.isEmpty && mounted) changed.value++;
  }

  Future<void> _count() async {
    final n = (await LockedPhone.instance.of(folder.account)).where((c) => c.node == null && !c.wanted).length;
    if (mounted && n != alone) setState(() => alone = n);
  }

  // KeptBox's and this phone's, newest first. This phone's at once: they wait for no server, and without one they are
  // all there is to see.
  Future<List<Node>> _load(void Function(List<Node> soFar)? onPart) async {
    unawaited(_count());
    Future<List<Node>> all(List<Node> there) async {
      final here = await LockedPhone.instance.of(folder.account), both = {for (final c in here) ?c.node};
      final going = lockedLeaving.value;
      return [for (final n in there) if (!both.contains(n.id) && !going.contains(n.id)) n, for (final c in here) if (!going.contains(c.id) && !going.contains(c.node)) c]..sort((a, b) => b.when.compareTo(a.when));
    }

    final own = await all(const []);
    if (own.isNotEmpty) onPart?.call(own);
    if (folder.offline && !await folder.reach()) return own;
    try {
      return await all(await widget.app.api.lockedItems(onPage: onPart == null ? null : (some) async => onPart(await all(some))));
    } on ApiError catch (e) {
      if (e.code == 'locked') return own; // closed on the server meanwhile: behind the lock here too, and read again after it
      if (!unreachable(e)) rethrow;
      folder.wentOffline();
      return own;
    }
  }

  void _moved() {
    if (!mounted) return;
    if (folder.door == LockedDoor.open) {
      if (cover case final c? when c.isActive) Navigator.of(context, rootNavigator: true).removeRoute(c);
      cover = null;
      seen = true;
      if (folder.stale) changed.value++;
      folder.stale = false;
    } else if (seen && cover == null) {
      // Over whatever is open in it, a film too, which is there again afterwards. At once: not a frame of it shows.
      cover = PageRouteBuilder<void>(
        transitionDuration: Duration.zero,
        reverseTransitionDuration: Duration.zero,
        pageBuilder: (_, _, _) => PopScope(
          canPop: false,
          onPopInvokedWithResult: (popped, _) {
            if (!popped) _leave();
          },
          child: LockedGate(folder: folder, onLeave: _leave),
        ),
      );
      Navigator.of(context, rootNavigator: true).push(cover!);
    }
    setState(() {});
  }

  // Everything of it goes: the lock, what was open, the folder.
  void _leave() {
    final nav = Navigator.of(context, rootNavigator: true);
    nav.popUntil((r) => r.settings.name == _route || r.isFirst);
    if (mounted && nav.canPop()) nav.pop();
  }

  Future<void> _fromPhone() async {
    if (!await PhoneLibrary.instance.access(ask: true)) {
      if (mounted) say(context, t('Allow access to photos in the phone settings.'), kind: Notice.warning);
      return;
    }
    if (!mounted) return;
    await Navigator.push(context, MaterialPageRoute<void>(builder: (_) => PhotosScreen(app: widget.app, source: PhotoSource(title: t('From this phone'), onThisPhone: true, pick: t('Add'), locks: true, zoomKey: 'picker-columns', load: (_) async => []))));
  }

  Future<void> _done(Future<void> Function() reload) async {
    Transfers.instance.arrived.value++; // the lists it went back to
    await reload();
  }

  @override
  Widget build(BuildContext context) => !seen
      ? LockedGate(folder: folder, onLeave: () => Navigator.maybePop(context))
      : PhotosScreen(
          app: widget.app,
          source: PhotoSource(
            title: t('Locked folder'),
            zoomKey: 'locked-columns',
            changes: changed,
            leaving: lockedLeaving,
            emptyIcon: LucideIcons.folderLock,
            emptyTitle: folder.offline ? t('Nothing of it is on this phone') : t('Nothing in the locked folder'),
            empty: folder.offline ? t('What is on your server shows once it is reached. Photos of this phone can go in now.') : t('Add photos and videos with +, or select them elsewhere, open ⋮ and choose “Move to locked folder”.'),
            subtitle: folder.offline ? t('What is on this phone') : _under > 0 ? t('Moving to the locked folder…') : (alone == 0 ? null : (alone == 1 ? t('One is only on this phone') : t('{n} are only on this phone', {'n': alone}))),
            badge: (n) => n is! LockedCopy ? PhotoBadge.server : (n.node != null ? PhotoBadge.backedUp : (n.wanted ? PhotoBadge.uploading : PhotoBadge.notBackedUp)),
            badges: LockedPhone.instance,
            load: _load,
            trailing: (_) => [
              if (alone > 0) IconButton(key: const ValueKey('locked-backup-all'), tooltip: t('Back up what is only on this phone'), icon: const Icon(LucideIcons.cloudUpload), onPressed: () async {
                await backUpLocked(await LockedPhone.instance.of(folder.account));
              }),
              PopupMenuButton<String>(
                key: const ValueKey('locked-add'),
                popUpAnimationStyle: quickMenu,
                tooltip: t('Add'),
                icon: const Icon(LucideIcons.plus),
                onSelected: (from) => switch (from) {
                  'phone' => _fromPhone(),
                  'kept' => pickPhotos(context, widget.app, t('From KeptBox'), locks: true),
                  _ => Navigator.push(context, MaterialPageRoute<void>(builder: (_) => _FromAlbums(app: widget.app))),
                },
                itemBuilder: (c) => [
                  menuLine(c, 'phone', LucideIcons.smartphone, t('From this phone')),
                  menuLine(c, 'kept', LucideIcons.cloud, t('From KeptBox')),
                  menuLine(c, 'albums', LucideIcons.images, t('Albums')),
                ],
              ),
              IconButton(key: const ValueKey('locked-lock'), tooltip: t('Lock'), icon: const Icon(LucideIcons.lockKeyhole), onPressed: _leave),
            ],
            actions: (context, chosen, done) => [
              if (chosen.any((n) => n is LockedCopy && n.node == null && !n.wanted)) IconButton(key: const ValueKey('locked-backup'), tooltip: t('Back up'), icon: const Icon(LucideIcons.cloudUpload), onPressed: () async {
                await backUpLocked(chosen);
                await done();
              }),
              IconButton(key: const ValueKey('locked-out'), tooltip: t('Take out of the locked folder'), icon: const Icon(LucideIcons.folderOutput), onPressed: () => takeOut(context, widget.app.api, chosen, () => _done(done))),
              IconButton(key: const ValueKey('locked-purge'), tooltip: t('Delete for good'), icon: Icon(LucideIcons.trash2, color: context.kb.danger), onPressed: () => purgeLocked(context, widget.app.api, chosen, done)),
            ],
          ),
        );
}

/// The albums, this phone's and KeptBox's, to choose photos for the locked folder from.
class _FromAlbums extends StatelessWidget {
  const _FromAlbums({required this.app});
  final App app;

  Future<void> _open(BuildContext context, {ServerAlbum? album, PhoneFolder? folder}) async {
    List<Node> mine(List<Node> all) => [for (final n in all) if (canLock([n])) n]; // others' stay theirs
    final went = await Navigator.push<List<String>>(
      context,
      MaterialPageRoute(
        builder: (_) => PhotosScreen(
          app: app,
          source: PhotoSource(
            title: album?.name ?? folder!.name,
            phoneFolder: folder,
            pick: t('Add'),
            locks: true,
            zoomKey: 'picker-columns',
            load: (onPart) async => album == null ? const [] : mine(await app.api.albumItems(album.id, onPage: onPart == null ? null : (some) => onPart(mine(some)))),
          ),
        ),
      ),
    );
    if (went != null && context.mounted) Navigator.pop(context); // back in the locked folder
  }

  @override
  Widget build(BuildContext context) => Scaffold(
        appBar: AppBar(leading: IconButton(tooltip: t('Back'), icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.pop(context)), titleSpacing: 0, title: Text(t('Albums'))),
        body: SafeArea(bottom: false, child: AlbumsView(app: app, choose: ({album, folder}) => _open(context, album: album, folder: folder))),
      );
}

/// What stands before the locked folder: the fingerprint, the account's password the first time, or why it does not open.
class LockedGate extends StatefulWidget {
  const LockedGate({super.key, required this.folder, required this.onLeave});
  final LockedFolder folder;
  final VoidCallback onLeave;
  @override
  State<LockedGate> createState() => _LockedGateState();
}

class _LockedGateState extends State<LockedGate> {
  final password = TextEditingController();
  bool shown = false;

  @override
  void dispose() {
    password.dispose();
    super.dispose();
  }

  Future<void> _use() async {
    if (password.text.isEmpty) return;
    final typed = password.text;
    await widget.folder.usePassword(typed);
    if (mounted && widget.folder.error == null) password.clear();
  }

  @override
  Widget build(BuildContext context) => ListenableBuilder(
        listenable: widget.folder,
        builder: (context, _) {
          final f = widget.folder, kb = context.kb;
          Widget text(String s) => Text(s, textAlign: TextAlign.center, style: context.type.bodyMedium?.copyWith(color: kb.muted));
          final busy = f.working ? const SizedBox.square(dimension: 18, child: CircularProgressIndicator(strokeWidth: 2)) : null;
          final body = switch (f.door) {
            LockedDoor.looking || LockedDoor.open => const [SizedBox.square(dimension: 24, child: CircularProgressIndicator(strokeWidth: 2))],
            LockedDoor.away => [
                text(f.error ?? t('This needs a connection to your server.')),
                const SizedBox(height: 20),
                FilledButton(onPressed: f.working ? null : f.look, child: busy ?? Text(t('Try again'))),
              ],
            LockedDoor.old => [text(t('Your server is from before the locked folder. Update KeptBox on the server first.'))],
            LockedDoor.noScreenLock => [
                text(phoneWords.noLock),
                const SizedBox(height: 20),
                FilledButton(onPressed: () => platform.invokeMethod<void>('openLockSettings'), child: Text(t('Open settings'))),
                TextButton(onPressed: f.working ? null : f.look, child: busy ?? Text(t('Try again'))),
              ],
            LockedDoor.shut => [
                text(t('Photos and videos you keep here are shown nowhere else in KeptBox.')),
                const SizedBox(height: 20),
                FilledButton.icon(key: const ValueKey('locked-unlock'), onPressed: f.working ? null : f.unlock, icon: busy ?? const Icon(LucideIcons.fingerprintPattern, size: 18), label: Text(t('Unlock'))),
              ],
            LockedDoor.password => [
                text(t('Photos and videos you keep here are shown nowhere else in KeptBox.')),
                const SizedBox(height: 20),
                TextField(
                  key: const ValueKey('locked-password'),
                  controller: password,
                  obscureText: !shown,
                  autocorrect: false,
                  enableSuggestions: false,
                  autofillHints: const [AutofillHints.password],
                  onSubmitted: (_) => _use(),
                  onChanged: (_) => setState(() {}),
                  decoration: InputDecoration(
                    labelText: t('Account password'),
                    suffixIcon: IconButton(tooltip: t(shown ? 'Hide what you typed' : 'Show what you typed'), icon: Icon(shown ? LucideIcons.eyeOff : LucideIcons.eye, size: 19), onPressed: () => setState(() => shown = !shown)),
                  ),
                ),
                const SizedBox(height: 14),
                SizedBox(width: double.infinity, child: FilledButton(key: const ValueKey('locked-open'), onPressed: f.working || password.text.isEmpty ? null : _use, child: busy ?? Text(t('Open')))),
                const SizedBox(height: 14),
                Text(phoneWords.askedOnce, textAlign: TextAlign.center, style: context.type.bodySmall),
                const SizedBox(height: 6),
                Text(t('This is a lock, not encryption: whoever runs the server can read these files. For what nobody else may ever read there is the vault.'), textAlign: TextAlign.center, style: context.type.bodySmall),
              ],
          };
          return Scaffold(
            appBar: AppBar(leading: IconButton(tooltip: t('Back'), icon: const Icon(LucideIcons.chevronLeft), onPressed: widget.onLeave), titleSpacing: 0, title: Text(t('Locked folder'))),
            body: SafeArea(
              child: Center(
                child: SingleChildScrollView(
                  padding: const EdgeInsets.fromLTRB(28, 12, 28, 48),
                  child: ConstrainedBox(
                    constraints: const BoxConstraints(maxWidth: 360),
                    child: Column(mainAxisSize: MainAxisSize.min, children: [
                      Container(
                        width: 60,
                        height: 60,
                        decoration: BoxDecoration(color: kb.raised, borderRadius: BorderRadius.circular(17)),
                        child: Icon(LucideIcons.folderLock, size: 28, color: kb.text),
                      ),
                      const SizedBox(height: 18),
                      ...body,
                      if (f.error != null && f.door != LockedDoor.away) ...[
                        const SizedBox(height: 14),
                        Text(f.error!, key: const ValueKey('locked-error'), textAlign: TextAlign.center, style: context.type.bodyMedium?.copyWith(color: kb.danger)),
                      ],
                    ]),
                  ),
                ),
              ),
            ),
          );
        },
      );
}

/// Those only on this phone, into KeptBox's locked folder too. Behind whatever one does next; the tiles say how far it is.
Future<void> backUpLocked(List<Node> nodes) async {
  final copies = [for (final c in nodes.whereType<LockedCopy>()) if (c.node == null && !c.wanted) c];
  if (copies.isEmpty) return;
  LockedBackup.said = saySaved;
  await LockedBackup.instance.add(copies);
}

void saySaved(LockedSaved r) {
  final line = [
    if (r.went > 0) r.went == 1 ? t('One item of the locked folder is backed up') : t('{n} items of the locked folder are backed up', {'n': r.went}),
    if (r.failed > 0) '${r.failed == 1 ? t('One item of the locked folder could not be backed up') : t('{n} items of the locked folder could not be backed up', {'n': r.failed})}${r.why == null ? '' : ': ${r.why}'}',
  ].join('\n');
  messenger.currentState
    ?..hideCurrentSnackBar()
    ..showSnackBar(noticeBar(line, r.failed == 0 ? Notice.success : Notice.warning, long: r.failed > 0));
}

/// What is to be done with files of the locked folder, some of which are on this phone, some in KeptBox and some in
/// both. [there] does it for KeptBox's and says which went; [here] for one that is only on this phone, or says why not.
/// Of those in both, the phone's goes with KeptBox's. One that is being seen to already is not begun again.
final _busy = <String>{};
Future<({Set<String> done, List<Refused> refused})?> _both(BuildContext context, List<Node> nodes, Future<ManyResult> Function(List<Node> nodes) there, Future<String?> Function(LockedCopy copy) here) async {
  nodes = [for (final n in nodes) if (_busy.add(n.id)) n];
  if (nodes.isEmpty) return null;
  final done = <String>{}, refused = <Refused>[], copies = nodes.whereType<LockedCopy>().toList();
  final ok = await guard(context, () async {
    await LockedBackup.instance.letGo(copies); // one on its way up is either there by then, or here alone
    for (final c in copies.where((c) => c.node == null)) {
      try {
        if (await here(c) case final why?) {
          refused.add((id: c.id, code: 'phone', message: why));
          continue;
        }
        await LockedPhone.instance.remove(c);
        await LockedAssets.forgetNodes({c.id});
        done.add(c.id);
      } on FileSystemException {
        refused.add((id: c.id, code: 'phone', message: t('Something went wrong')));
      }
    }
    final two = {for (final c in copies) if (c.node != null) c.node!: c};
    final server = [for (final n in nodes) if (n is! LockedCopy) n else if (n.node != null) Node(n.node!, n.name, false, n.size, n.mime, 0, n.mtime)..locked = true];
    if (server.isEmpty) return;
    for (final c in two.values) {
      await LockedPhone.instance.note(c, leaving: true); // with the app gone in between, it does not come back
    }
    late final ManyResult r;
    try {
      r = await there(server);
    } on Object {
      for (final c in two.values) {
        await LockedPhone.instance.note(c, leaving: false);
      }
      rethrow;
    }
    for (final id in two.keys.where((id) => !r.done.contains(id))) {
      await LockedPhone.instance.note(two[id]!, leaving: false);
    }
    await LockedAssets.forgetNodes(r.done);
    refused.addAll(r.refused);
    done.addAll(r.done);
    for (final id in r.done) {
      if (two[id] case final c?) await LockedPhone.instance.remove(c);
    }
  }).whenComplete(() => _busy.removeAll([for (final n in nodes) n.id]));
  return !ok && done.isEmpty ? null : (done: done, refused: refused);
}

/// Puts a file of the locked folder back into the phone's gallery, and answers which it is there. Tests put their own here.
Future<String?> Function(LockedCopy copy) intoGallery = (c) async {
  // The iPhone's photos have no folders of an app's choice, and a Live Photo is two files there again.
  if (onIOS) return Folders.savePhoto(c.file.path, name: c.name, video: c.video, taken: c.mtime);
  final date = DateTime.fromMillisecondsSinceEpoch(c.mtime), usual = c.video ? 'Movies/KeptBox' : 'Pictures/KeptBox';
  Future<String> save(String path) async {
    final asset = c.video
        ? await PhotoManager.editor.saveVideo(c.file, title: c.name, relativePath: path, creationDate: date)
        : await PhotoManager.editor.saveImageWithPath(c.file.path, title: c.name, relativePath: path, creationDate: date);
    // Android keeps no date an app gives a new file, and one that has none inside would stand under today in the gallery:
    // the file itself gets its old one.
    try {
      await platform.invokeMethod<bool>('mediaDated', {'asset': asset.id, 'mtime': c.mtime});
    } on Exception {
      // The file is there, which is what counts.
    }
    return asset.id;
  }

  // Android lets an app put photos into these folders only; what came from another goes to one of KeptBox's own.
  final path = c.path ?? '', may = [...const ['DCIM/', 'Pictures/'], if (c.video) 'Movies/'].any(path.startsWith);
  try {
    return await save(may ? path : usual);
  } on Exception {
    if (!may) rethrow;
    return save(usual);
  }
};

/// Whether the gallery's file is written out to the disk. Tests put their own here.
Future<bool> Function(String asset, {required bool video}) galleryOnDisk = (asset, {required video}) async {
  try {
    return await platform.invokeMethod<bool>('mediaSynced', {'asset': asset, 'video': video}) ?? false;
  } on Exception {
    return false;
  }
};

// Out of the app's own storage, back into the gallery. Null when it is there, the same bytes, read once more and written
// out to the disk: only then does the one here go.
Future<String?> _toGallery(LockedCopy c) async {
  Future<bool> there(String asset) async {
    final now = await PhoneDelete.instance.read(asset);
    return now != null && now.sha256 == c.sha256 && now.size == c.size;
  }

  final marked = c.asset.isEmpty ? null : (await LockedAssets.all())[c.asset];
  if (marked?.node == c.id && await there(c.asset)) return null; // it never left the gallery
  try {
    final asset = await intoGallery(c);
    if (asset != null && await galleryOnDisk(asset, video: c.video) && await there(asset)) return null;
    return t('KeptBox could not make sure that this phone\'s gallery holds the same file. It stays in the locked folder too.');
  } on Exception {
    return t('It could not be put into this phone\'s gallery');
  }
}

/// Out of the locked folder, back to where each was.
Future<bool> takeOut(BuildContext context, Api api, List<Node> nodes, Future<void> Function() done) async {
  final r = await _both(context, nodes, api.unlockMany, _toGallery);
  if (r == null) return false;
  LockedMoves.instance.back({...r.done, for (final n in nodes.whereType<LockedCopy>()) if (r.done.contains(n.node)) n.node!});
  if (context.mounted) {
    final not = refusedLine(r.refused, (n) => t('{n} stayed in the locked folder', {'n': n}));
    final phone = nodes.every((n) => n is LockedCopy && r.done.contains(n.id));
    say(context, not ?? (r.done.length == 1 ? (phone ? t('Taken out; it is back in this phone\'s gallery') : t('Taken out; it is back in its folder')) : (phone ? t('{n} items are back in this phone\'s gallery', {'n': r.done.length}) : t('{n} items taken out; they are back in their folders', {'n': r.done.length}))), kind: not == null ? Notice.success : Notice.error);
  }
  await done();
  return r.done.isNotEmpty;
}

/// Being deleted from the locked folder for good: its page is without them at once.
final lockedLeaving = ValueNotifier<Set<String>>(const {});

/// For good: the trash would show them. Whether they go: gone from the page at once, the server told behind it (the
/// owner, 2026-12-24); what stays comes back, with why.
Future<bool> purgeLocked(BuildContext context, Api api, List<Node> nodes, Future<void> Function() done) async {
  if (!await askSure(context, title: nodes.length == 1 ? t('Delete for good?') : t('Delete {n} items for good?', {'n': nodes.length}), body: t('What is deleted here does not go to the trash. This cannot be undone.'), confirm: t('Delete for good'), danger: true) || !context.mounted) return false;
  final ids = {for (final n in nodes) n.id}, root = Navigator.of(context, rootNavigator: true).context; // the viewer goes on, or closes
  lockedLeaving.value = {...lockedLeaving.value, ...ids};
  unawaited(() async {
    final r = await _both(root, nodes, api.purgeLocked, (_) async => null);
    lockedLeaving.value = lockedLeaving.value.difference(ids);
    if (r != null && root.mounted) {
      final not = refusedLine(r.refused, (n) => t('{n} could not be deleted', {'n': n}));
      say(root, not ?? (r.done.length == 1 ? t('Deleted for good') : t('{n} items deleted for good', {'n': r.done.length})), kind: not == null ? Notice.success : Notice.error);
    }
    await done();
  }());
  return true;
}

/// Into the locked folder, asked first: they leave albums and links, and the phone's gallery. [alone]: photos that are
/// only on this phone, and stay so until they are backed up from in there; [pairs]: the gallery's copy of a server file where the page knows it. Answers whether they are on
/// their way: nobody waits for the rest ([LockedMoves]).
Future<bool> lockNodes(BuildContext context, App app, List<Node> nodes, Future<void> Function() done, {List<PhonePhoto> alone = const [], Map<String, String> pairs = const {}}) async {
  final n = nodes.length + alone.length;
  if (n == 0) return false;
  try {
    // An older one would never show or back up what is in there. What is only on this phone needs no server
    // otherwise, and does not wait for one that is slow to answer or away.
    final state = app.api.lockedState();
    if (await (nodes.isNotEmpty ? state : state.timeout(const Duration(seconds: 2))) == null) {
      if (context.mounted) say(context, t('Your server is from before the locked folder. Update KeptBox on the server first.'), kind: Notice.warning);
      return false;
    }
  } on Exception catch (e) {
    if (nodes.isNotEmpty || !unreachable(e)) {
      if (context.mounted) say(context, e is ApiError ? e.message : t('Something went wrong'), kind: Notice.error);
      return false;
    }
  }
  if (!context.mounted) return false;
  if (!await askSure(context,
          title: n == 1 ? t('Move to the locked folder?') : t('Move {n} items to the locked folder?', {'n': n}),
          body: [
            if (nodes.isNotEmpty) phoneWords.galleryLeaves,
            if (nodes.isEmpty) phoneWords.leavesGallery,
            if (alone.isNotEmpty) t('What is not in KeptBox yet is not uploaded: it stays on this phone only, until you back it up from the locked folder. Removing KeptBox from the phone before that deletes it.'),
          ].join('\n\n'),
          confirm: t('Move')) ||
      !context.mounted) {
    return false;
  }
  LockedMoves.said = sayLocked;
  await LockedMoves.instance.add(app.api, app.me.rootId, app.me.username, nodes, alone, pairs: pairs);
  await done();
  return true;
}

/// How a move into the locked folder went, wherever the person is by then.
void sayLocked(LockedMove r) {
  final lines = [
    if (r.went > 0) r.went == 1 ? t('Moved to the locked folder') : t('Moved {n} items to the locked folder', {'n': r.went}),
    ?refusedLine(r.refused, (n) => t('{n} could not be moved', {'n': n})),
    if (r.failed > 0) r.failed == 1 && r.why != null ? r.why! : '${t('{n} could not be moved', {'n': r.failed})}${r.why == null ? '' : ': ${r.why}'}',
    // The person thinks they are gone from the phone: said plainly when they are not.
    if (r.kept > 0) r.kept == 1 ? t('It is still in this phone\'s gallery. Move it again to delete it there.') : t('{n} are still in this phone\'s gallery. Move them again to delete them there.', {'n': r.kept}),
    if (r.unsure > 0) r.unsure == 1 ? t('Its copy stays in this phone\'s gallery: KeptBox could not make sure that it holds the same file.') : t('{n} copies stay in this phone\'s gallery: KeptBox could not make sure that it holds the same files.', {'n': r.unsure}),
  ];
  if (lines.isEmpty) return;
  final good = lines.length == 1 && r.went > 0;
  messenger.currentState
    ?..hideCurrentSnackBar()
    ..showSnackBar(noticeBar(lines.join('\n'), good ? Notice.success : Notice.warning, long: !good));
}
