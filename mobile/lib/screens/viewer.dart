import 'dart:async';
import 'dart:math';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/gestures.dart';
import 'package:flutter/foundation.dart' show ValueListenable;
import 'package:flutter/material.dart';
import 'package:just_audio/just_audio.dart' show LoopMode;
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:pdfrx/pdfrx.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:video_player/video_player.dart';

import '../api.dart';
import '../phone_delete.dart';
import '../backup_log.dart';
import '../audio.dart';
import '../favorites.dart';
import '../i18n.dart';
import '../local_copy.dart';
import '../offline.dart';
import '../share_in.dart' show platform;
import '../transfers.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'file_sheet.dart';
import 'albums.dart' show addToAlbum;
import 'files.dart' show revealInFolder;
import 'gallery.dart';
import 'share_sheet.dart' show shareSheet;
import 'shell.dart';

/// Where on the screen the thing tapped is, for a picture to grow from.
Alignment _originOf(BuildContext context) {
  final box = context.findRenderObject();
  if (box is! RenderBox || !box.attached) return Alignment.center;
  final at = box.localToGlobal(box.size.center(Offset.zero)), screen = MediaQuery.sizeOf(context);
  return Alignment((at.dx / screen.width * 2 - 1).clamp(-1, 1), (at.dy / screen.height * 2 - 1).clamp(-1, 1));
}

/// A picture opens growing out of where it was, with the list behind it fading.
class _GrowRoute extends PageRouteBuilder<void> {
  // Opaque: once it is open the page below stops being painted. Left see-through, a grid of thousands
  // of pictures went on being drawn under the viewer for as long as it was open.
  _GrowRoute(Alignment origin, Widget screen)
      : super(
          opaque: true,
          transitionDuration: const Duration(milliseconds: 200),
          reverseTransitionDuration: const Duration(milliseconds: 160),
          pageBuilder: (_, _, _) => screen,
          transitionsBuilder: (_, animation, _, child) {
            final t = CurvedAnimation(parent: animation, curve: Curves.easeOutCubic);
            return FadeTransition(opacity: t, child: ScaleTransition(scale: Tween(begin: .82, end: 1.0).animate(t), alignment: origin, child: child));
          },
        );
}

/// Opens a file the way the web app does: in the app, straight from the server.
Future<void> openFile(BuildContext context, Api api, List<Node> around, Node n, {VoidCallback? onChanged, ValueListenable<List<Node>>? following}) async {
  final kind = kindOf(n);
  final nav = Navigator.of(context, rootNavigator: true);
  Future<void> show(Widget screen) => nav.push(MaterialPageRoute(builder: (_) => screen));
  // A copy on the phone needs no connection. Pictures stay in the gallery, which turns between them.
  var kept = Offline.instance.fileOf(n);
  // Without the server only what is on the phone opens: kept, saved to Downloads, or the phone's own
  // photo or song. It says so rather than spinning.
  if (App.current?.connection.unreachable ?? false) {
    kept ??= await localCopy(n);
    if (!context.mounted) return;
    if (kept == null) return say(context, t('Not on this phone. Keep it offline to open it without a connection.'), kind: Notice.warning);
    // Photos and videos keep their whole list, to swipe through: each looks for the phone's copy as it
    // comes, and shows its colours when there is none. Other kinds only what the phone has.
    if (!hasPicture(n)) around = await onThePhone(around);
    if (!around.any((x) => x.id == n.id)) around = [...around, n];
    if (!context.mounted) return;
  }
  if (kept != null && (kind == Kind.pdf || kind == Kind.text || kind == Kind.video)) {
    return show(LocalViewer(file: kept, name: n.name, kind: kind, api: api, node: n, onChanged: onChanged));
  }
  switch (kind) {
    case Kind.image || Kind.video:
      final media = around.where((x) => hasPicture(x) || kindOf(x) == Kind.video).toList();
      final at = media.indexWhere((x) => x.id == n.id);
      // Found through search it may be in another folder: then it is shown alone.
      final offline = App.current?.connection.unreachable ?? false;
      await nav.push(_GrowRoute(_originOf(context), ImageScreen(api: api, images: at < 0 ? [n] : media, start: at < 0 ? 0 : at, onChanged: onChanged, following: at < 0 || offline ? null : following)));
    case Kind.audio:
      await guard(context, () async {
        var songs = around.where((x) => kindOf(x) == Kind.audio).toList();
        // Without the server, only those the phone has, played from where they are.
        final local = <String, Uri>{};
        if (App.current?.connection.unreachable ?? false) {
          for (final x in songs) {
            if (await localCopy(x) case final f?) local[x.id] = Uri.file(f.path);
          }
          songs = [for (final x in songs) if (local.containsKey(x.id)) x];
        }
        unawaited(Music.instance.play(api, songs, n, local: local));
      });
    case Kind.pdf:
      await show(PdfScreen(name: n.name, api: api, node: n, onChanged: onChanged, viewer: (c, p) => PdfViewer.uri(Uri.parse(api.contentUrl(n)), headers: api.auth, controller: c, params: p)));
    case Kind.text:
      await show(TextScreen(api: api, node: n, onChanged: onChanged));
    case Kind.archive:
      await show(ArchiveScreen(api: api, node: n));
    default:
      await showPanel(context, (c) => _NoPreview(api: api, node: n));
  }
}

/// Hands a file to another app on the phone: a PDF reader with search, VLC, a printer's app.
///
/// A player gets an address and streams, with nothing to download first. It needs no sign-in, so
/// it is a link that ends after a few hours.
Future<void> openElsewhere(BuildContext context, Api api, Node n) => guard(context, () async {
      final kind = kindOf(n);
      if (kind == Kind.video || kind == Kind.audio) {
        final opened = await platform.invokeMethod<bool>('openStream', {'url': await api.streamUrl(n), 'type': n.mime ?? (kind == Kind.video ? 'video/*' : 'audio/*')});
        if (opened ?? false) return;
      }
      final f = await Transfers.instance.fetch(api, n);
      if (!await openOutside(f, mime: n.mime) && context.mounted) say(context, t('No app on this phone opens this file.'), kind: Notice.warning);
    });

/// What is done less often with an open file, behind one button at the top.
class MoreFileActions extends StatelessWidget {
  const MoreFileActions({super.key, required this.api, required this.node, this.color});
  final Api api;
  final Node node;
  final Color? color;

  PopupMenuEntry<String> _item(BuildContext c, String value, IconData icon, String label) => menuLine(c, value, icon, label);

  @override
  Widget build(BuildContext context) => PopupMenuButton<String>(
        popUpAnimationStyle: quickMenu,
        tooltip: t('More actions'),
        icon: Icon(LucideIcons.ellipsisVertical, size: 21, color: color),
        onSelected: (what) => switch (what) {
          'share' => guard(context, () => Transfers.instance.shareFile(api, node)),
          'offline' => keepOffline(context, api, node),
          'save-as' => saveFileAs(context, api, node),
          'print' => guard(context, () async {
              final f = await Transfers.instance.fetch(api, node);
              await platform.invokeMethod('printFile', {'path': f.path, 'name': node.name, 'pdf': kindOf(node) == Kind.pdf});
            }),
          'pip' => chooseVideo(videoPip, !videoPip.value),
          'away' => chooseVideo(videoAway, !videoAway.value),
          'order' => chooseVideo(videoInOrder, !videoInOrder.value),
          'reveal' => revealInFolder(context, api, App.current, node),
          'album' => App.current == null ? null : addToAlbum(context, App.current!, [node]),
          _ => guard(context, () async {
              await platform.invokeMethod('addShortcut', {'id': node.id, 'name': node.name, 'dir': false});
            }),
        },
        itemBuilder: (c) => [
          // Where it lies, first, in the menu at hand: from Photos it was only in the sheet below (K1707).
          if (node.parentId != null && node.album == null) _item(c, 'reveal', LucideIcons.folderOpen, t('Show in folder')),
          // A photo or a video of one's own, into an album (K1714).
          if (node.album == null && App.current != null && (node.isImage || kindOf(node) == Kind.video)) _item(c, 'album', LucideIcons.imagePlus, t('Add to album')),
          _item(c, 'share', LucideIcons.send, t('Send')), // the file to an app; Share is for people and links (K811)
          // Someone else's, in an album (K301): copies of it, nothing kept or pinned as one's own.
          if (node.album == null) _item(c, 'offline', Offline.instance.isKept(node) ? LucideIcons.cloudOff : LucideIcons.smartphone, Offline.instance.isKept(node) ? t('Stop keeping offline') : t('Keep offline')),
          _item(c, 'save-as', LucideIcons.folderDown, t('Save as…')),
          if (node.isImage || kindOf(node) == Kind.pdf) _item(c, 'print', LucideIcons.printer, t('Print')),
          if (node.album == null) _item(c, 'home', LucideIcons.smartphoneNfc, t('Add to home screen')),
          // How a film goes on when one leaves it (K722), for every film alike.
          if (kindOf(node) == Kind.video) ...[
            const PopupMenuDivider(),
            menuLine(c, 'pip', LucideIcons.pictureInPicture2, t('Small window when I leave'), on: videoPip.value, onToggle: (v) => chooseVideo(videoPip, v)),
            menuLine(c, 'away', LucideIcons.monitorOff, t('Keep playing with the screen off'), on: videoAway.value, onToggle: (v) => chooseVideo(videoAway, v)),
            // The next film of the list when one ends, here and with the screen off (K1750).
            menuLine(c, 'order', LucideIcons.listVideo, t('Play videos one after another'), on: videoInOrder.value, onToggle: (v) => chooseVideo(videoInOrder, v)),
          ],
        ],
      );
}

/// The light bar under an open file: what is done most, one tap away, and the rest of the file's
/// actions behind the last button.
class ViewerBar extends StatelessWidget {
  const ViewerBar({super.key, required this.api, required this.node, this.changed, this.dark = false, this.flat = false, this.onRotate, this.onTrashed});
  final Api api;
  final Node node;
  final VoidCallback? changed;
  final VoidCallback? onRotate; // a picture or a film: turning it has the place of Keep offline, and Move to trash that of Share (2026-12-08, the owner)
  final VoidCallback? onTrashed; // it went: on to the next one. Without it the viewer closes
  final bool dark; // over a picture
  final bool flat; // inside a panel, which has its own colour

  // Gone from the list behind, so the viewer has nothing left to show either. No question first: the
  // notice below has Undo (K1737, the owner: the button is pressed twice already).
  Future<void> _trash(BuildContext context) async {
    if (!_going.add(node.id)) return; // pressed twice: it is on its way
    try {
      final how = await beforeDelete(context, [node], api: api); // also on this phone: how far (K1765)
      if (how == null || !context.mounted) return;
      if (await guard(context, () => api.trash(node))) {
        if (context.mounted) await afterDelete(context, how, {node.id});
        if (context.mounted) saidTrashed(context, api, [node]);
        changed?.call();
        if (context.mounted) onTrashed != null ? onTrashed!() : Navigator.pop(context);
      }
    } finally {
      _going.remove(node.id);
    }
  }

  static final _going = <String>{};

  @override
  Widget build(BuildContext context) {
    final color = dark ? Colors.white : context.kb.text;
    Widget button(String tip, IconData icon, VoidCallback tap, {Color? tint, Key? key}) => Expanded(child: IconButton(key: key, tooltip: tip, icon: Icon(icon, size: 22, color: tint ?? color), onPressed: tap));
    return Container(
      color: flat ? null : (dark ? Colors.black54 : context.kb.bg),
      child: SafeArea(
        top: false,
        child: SizedBox(
          height: MediaFrame.bottomHeight,
          child: ListenableBuilder(
            listenable: Listenable.merge([Favorites.instance, Offline.instance]),
            builder: (_, _) {
              final loved = Favorites.instance.of(node), kept = Offline.instance.isKept(node);
              // Someone else's photo in an album: what opens it, nothing that would change it (K301).
              final foreign = node.album != null;
              return Row(children: [
                if (!foreign)
                  Expanded(
                    child: IconButton(
                      tooltip: loved ? t('Remove from favorites') : t('Add to favorites'),
                      icon: loved ? const Icon(Icons.favorite, size: 23, color: Color(0xFFE5484D)) : Icon(LucideIcons.heart, size: 22, color: color),
                      onPressed: () => guard(context, () => Favorites.instance.toggle(api, node)),
                    ),
                  ),
                // A button with no words: stopping asks first. For a picture or a film it is in the menu at the top.
                if (onRotate case final turn?)
                  button(t('Rotate'), LucideIcons.rotateCw, turn)
                else if (!foreign)
                  button(kept ? t('Stop keeping offline') : t('Keep offline'), LucideIcons.smartphone, () => keepOffline(context, api, node, ask: true), tint: kept ? context.kb.accent : null),
                button(t('Open with another app'), LucideIcons.externalLink, () => openElsewhere(context, api, node)),
                if (!foreign)
                  if (onRotate != null) button(t('Move to trash'), LucideIcons.trash2, () => _trash(context)) else button(t('Share'), LucideIcons.userPlus, () => shareSheet(context, api, node)),
                // Where it lies, from wherever it was opened: Photos, a kind's list, Favorites (K707).
                if (!foreign)
                  button(t('More actions'), LucideIcons.ellipsis, () => showFileSheet(context, api, node, app: App.current, changed: () async => changed?.call(), trash: () => _trash(context), reveal: (n) => revealInFolder(context, api, App.current, n)))
                else
                  button(t('Save as…'), LucideIcons.folderDown, () => saveFileAs(context, api, node)),
              ]);
            },
          ),
        ),
      ),
    );
  }
}

/// The name in a viewer's bar. A tap shows it whole under the bar, without covering the file, with
/// a way to rename it.
class NameTitle extends StatefulWidget {
  const NameTitle({super.key, required this.api, required this.node, this.style});
  final Api api;
  final Node node;
  final TextStyle? style;
  @override
  State<NameTitle> createState() => _NameTitleState();
}

class _NameTitleState extends State<NameTitle> {
  late String name = widget.node.name;
  ScaffoldMessengerState? messenger;
  bool shown = false;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    messenger = ScaffoldMessenger.maybeOf(context);
  }

  @override
  void dispose() {
    if (shown) messenger?.hideCurrentMaterialBanner();
    super.dispose();
  }

  void _toggle() {
    final m = messenger;
    if (m == null) return;
    if (shown) {
      m.hideCurrentMaterialBanner();
      setState(() => shown = false);
      return;
    }
    setState(() => shown = true);
    // One thin line: the name, a pencil, and a cross (a single action keeps the banner one row high).
    m.showMaterialBanner(MaterialBanner(
      padding: const EdgeInsetsDirectional.only(start: 16, top: 4, bottom: 4),
      content: Row(children: [
        Expanded(child: SelectableText(name)),
        IconButton(tooltip: t('Rename'), icon: const Icon(LucideIcons.pencil, size: 19), onPressed: _rename),
      ]),
      actions: [IconButton(tooltip: t('Close'), icon: const Icon(LucideIcons.x, size: 19), onPressed: _toggle)],
    ));
  }

  Future<void> _rename() async {
    final next = await askText(context, title: t('Rename'), label: t('Name'), confirm: t('Rename'), value: name);
    if (next == null || next.isEmpty || next == name || !mounted) return;
    final ok = await guard(context, () async => widget.api.rename(await widget.api.node(widget.node.id), next));
    if (!ok || !mounted) return;
    Transfers.instance.arrived.value++; // lists behind show the new name
    messenger?.hideCurrentMaterialBanner();
    setState(() {
      name = next;
      shown = false;
    });
  }

  @override
  Widget build(BuildContext context) => GestureDetector(behavior: HitTestBehavior.opaque, onTap: _toggle, child: FileName(name, style: widget.style));
}

class _NoPreview extends StatelessWidget {
  const _NoPreview({required this.api, required this.node});
  final Api api;
  final Node node;
  @override
  Widget build(BuildContext context) => Padding(
        padding: const EdgeInsets.fromLTRB(22, 12, 22, 16),
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          Center(child: Glyph(kindOf(node), name: node.name, size: 58)),
          const SizedBox(height: 12),
          Text(node.name, textAlign: TextAlign.center, maxLines: 2, overflow: TextOverflow.ellipsis, style: context.type.titleMedium),
          const SizedBox(height: 4),
          Text(t('This kind of file opens in another app.'), textAlign: TextAlign.center, style: context.type.bodySmall),
          const SizedBox(height: 18),
          FilledButton(
            onPressed: () async {
              Navigator.pop(context);
              await guard(context, () async {
                final f = await Transfers.instance.fetch(api, node);
                if (!await openOutside(f, mime: node.mime) && context.mounted) say(context, t('No app on this phone opens this file.'), kind: Notice.warning);
              });
            },
            child: Text(t('Open with another app')),
          ),
          const SizedBox(height: 8),
          OutlinedButton(
            onPressed: () {
              Navigator.pop(context);
              saveFileAs(context, api, node);
            },
            child: Text(t('Save as…')),
          ),
        ]),
      );
}

/// Finding words in what is on screen: the bar over a PDF or a text.
class _FindBar extends StatefulWidget {
  static const height = 56.0;
  const _FindBar({required this.count, required this.at, required this.onChanged, required this.onNext, required this.onPrevious, required this.onClose});
  final int count, at;
  final ValueChanged<String> onChanged;
  final VoidCallback onNext, onPrevious, onClose;
  @override
  State<_FindBar> createState() => _FindBarState();
}

class _FindBarState extends State<_FindBar> {
  // Asked for once it is there: the PDF keeps the focus for itself, so autofocus alone left the box shut
  // (K1604); the keyboard comes up with it.
  final focus = FocusNode();
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) focus.requestFocus();
    });
  }

  @override
  void dispose() {
    focus.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => Padding(
        padding: const EdgeInsets.fromLTRB(Gap.screen, 0, 6, 6),
        child: Row(children: [
          Expanded(child: TextField(key: const ValueKey('find-field'), focusNode: focus, autofocus: true, onChanged: widget.onChanged, onSubmitted: (_) => widget.onNext(), textInputAction: TextInputAction.search, decoration: InputDecoration(hintText: t('Find in this file'), isDense: true))),
          const SizedBox(width: 10),
          Text(widget.count == 0 ? '0' : '${widget.at + 1}/${widget.count}', style: context.type.bodySmall),
          IconButton(tooltip: t('Previous'), icon: const Icon(LucideIcons.chevronUp, size: 20), onPressed: widget.count == 0 ? null : widget.onPrevious),
          IconButton(tooltip: t('Next'), icon: const Icon(LucideIcons.chevronDown, size: 20), onPressed: widget.count == 0 ? null : widget.onNext),
          IconButton(tooltip: t('Close'), icon: const Icon(LucideIcons.x, size: 20), onPressed: widget.onClose),
        ]),
      );
}

class PdfScreen extends StatefulWidget {
  const PdfScreen({super.key, required this.name, required this.viewer, this.api, this.node, this.onChanged});
  final String name;
  final Api? api;
  final Node? node; // on the server: the name can be tapped and changed, and the file's actions are there
  final Widget Function(PdfViewerController, PdfViewerParams) viewer;
  final VoidCallback? onChanged;
  @override
  State<PdfScreen> createState() => _PdfScreenState();
}

class _PdfScreenState extends State<PdfScreen> {
  final controller = PdfViewerController();
  final frame = GlobalKey<MediaFrameState>();
  late final searcher = PdfTextSearcher(controller)..addListener(_changed);
  bool finding = false;
  bool reading = false; // a tap hides the bars and the handle, for the whole screen to read; another brings them

  void _changed() {
    if (mounted) setState(() {});
  }

  @override
  void dispose() {
    searcher.removeListener(_changed);
    searcher.dispose();
    super.dispose();
  }

  void _close() {
    searcher.resetTextSearch();
    setState(() => finding = false);
  }

  @override
  Widget build(BuildContext context) {
    final api = widget.api, node = widget.node;
    return MediaFrame(
      key: frame,
      background: context.kb.bg,
      bar: AppBar(
        leading: IconButton(icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.pop(context)),
        titleSpacing: 0,
        title: api != null && node != null ? NameTitle(api: api, node: node) : FileName(widget.name),
        actions: [
          IconButton(tooltip: t('Find in this file'), icon: const Icon(LucideIcons.search, size: 21), onPressed: () => setState(() => finding = true)),
          if (node != null) IconButton(tooltip: t('Details'), icon: const Icon(LucideIcons.info, size: 21), onPressed: () => showDetails(context, node)),
          if (api != null && node != null) MoreFileActions(api: api, node: node),
        ],
        bottom: !finding
            ? null
            : PreferredSize(
                preferredSize: const Size.fromHeight(_FindBar.height),
                child: _FindBar(
                  count: searcher.matches.length,
                  at: searcher.currentIndex ?? 0,
                  onChanged: (q) => q.isEmpty ? searcher.resetTextSearch() : searcher.startTextSearch(q, caseInsensitive: true),
                  onNext: searcher.goToNextMatch,
                  onPrevious: searcher.goToPrevMatch,
                  onClose: _close,
                ),
              ),
      ),
      bottom: api != null && node != null ? ViewerBar(api: api, node: node, changed: widget.onChanged) : null,
      child: Builder(
        builder: (c) {
          final edge = MediaQuery.viewPaddingOf(c);
          final view = View.of(context);
          final over = max(edge.top, view.padding.top / view.devicePixelRatio) + kToolbarHeight + 8, under = edge.bottom + (node != null ? MediaFrame.bottomHeight : 0);
          return widget.viewer(
            controller,
            PdfViewerParams(
              pagePaintCallbacks: [searcher.pageTextMatchPaintCallback],
              // A flick carries on, as in any list: without it a long PDF is crawled through.
              scrollPhysics: PdfViewerParams.getScrollPhysics(context),
              // The bars lie over the pages: room to bring the first and the last out from under them.
              // In the document's own points, so more than the bars need at a page's usual zoom.
              boundaryMargin: const EdgeInsets.symmetric(vertical: 240),
              onViewerReady: (_, viewer) {
                final at = viewer.value.clone();
                at.y = over / viewer.currentZoom;
                viewer.value = at;
              },
              // A big file says how far it has come, instead of a blank page.
              loadingBannerBuilder: (context, got, total) => Center(
                child: Column(mainAxisSize: MainAxisSize.min, children: [
                  CircularProgressIndicator(value: total == null || total == 0 ? null : got / total),
                  const SizedBox(height: 12),
                  Text(total == null ? formatSize(got) : '${formatSize(got)} / ${formatSize(total)}', style: context.type.bodySmall),
                ]),
              ),
              onGeneralTap: (context, controller, details) {
                if (details.type != PdfViewerGeneralTapType.tap) return false;
                if (finding) return true; // the search stays in sight while it is on
                setState(() => reading = !reading);
                frame.currentState?.show(!reading);
                return true;
              },
              // A handle on the right to go through it fast, saying which page.
              // Reading full screen it comes when the pages move or on a tap, and goes after 3 seconds.
              viewerOverlayBuilder: (context, size, handleLinkTap) => [
                _PageHandle(controller: controller, top: over, bottom: under, fullScreen: reading),
                // Zoom and the page, at the foot (K816): above the file's bar, and in its place full screen.
                PdfZoomBar(controller: controller, bottom: reading ? edge.bottom + 14 : under + 10, fullScreen: reading),
              ],
            ),
          );
        },
      ),
    );
  }
}

/// Zoom out, the page of how many, zoom in, and fit to the width (K816): a small bar at the foot of a PDF.
/// A quarter see-through, with an edge, so that it sits on the page without hiding it and its words still
/// read on any page. Full screen it slides down to where the file's bar was.
class PdfZoomBar extends StatefulWidget {
  const PdfZoomBar({super.key, required this.controller, required this.bottom, this.fullScreen = false});
  final PdfViewerController controller;
  final double bottom;
  final bool fullScreen;
  @override
  State<PdfZoomBar> createState() => _PdfZoomBarState();
}

class _PdfZoomBarState extends State<PdfZoomBar> {
  // Full screen it is out of the way (K1012): it comes while the pages move or it is used, and goes 2 s after.
  bool awake = false;
  Timer? rest;
  double? lastY;

  @override
  void initState() {
    super.initState();
    widget.controller.addListener(_moved);
  }

  @override
  void didUpdateWidget(PdfZoomBar old) {
    super.didUpdateWidget(old);
    if (old.fullScreen != widget.fullScreen) setState(() => awake = false);
  }

  @override
  void dispose() {
    rest?.cancel();
    widget.controller.removeListener(_moved);
    super.dispose();
  }

  void _moved() {
    final c = widget.controller;
    final y = c.isReady ? c.value.y : null;
    if (widget.fullScreen && y != null && lastY != null && (y - lastY!).abs() > .5) _wake();
    lastY = y;
    if (mounted) setState(() {});
  }

  void _wake() {
    rest?.cancel();
    if (!awake && mounted) setState(() => awake = true);
    rest = Timer(const Duration(seconds: 2), () {
      if (mounted) setState(() => awake = false);
    });
  }

  @override
  Widget build(BuildContext context) {
    final c = widget.controller, ready = c.isReady;
    final page = ready ? (c.pageNumber ?? 1) : 1, pages = ready ? c.pageCount : 0;
    Widget button(String tip, IconData icon, VoidCallback? onTap) => IconButton(
        tooltip: tip,
        visualDensity: VisualDensity.compact,
        icon: Icon(icon, size: 20, color: context.kb.text),
        onPressed: ready && onTap != null
            ? () {
                if (widget.fullScreen) _wake();
                onTap();
              }
            : null);
    final shown = !widget.fullScreen || awake;
    return AnimatedPositioned(
      duration: const Duration(milliseconds: 180),
      curve: Curves.easeOut,
      left: 0,
      right: 0,
      bottom: widget.bottom,
      child: IgnorePointer(
        ignoring: !shown,
        child: AnimatedOpacity(
        opacity: shown ? 1 : 0,
        duration: const Duration(milliseconds: 200),
        child: Center(
        child: Container(
          key: const ValueKey('pdf-zoom'),
          padding: const EdgeInsets.symmetric(horizontal: 4),
          decoration: BoxDecoration(
            color: context.kb.raised.withValues(alpha: .75),
            borderRadius: BorderRadius.circular(24),
            border: Border.all(color: context.kb.line),
          ),
          child: Row(mainAxisSize: MainAxisSize.min, children: [
            button(t('Zoom out'), LucideIcons.minus, () => c.zoomDown()),
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: 6),
              child: Text(pages == 0 ? '…' : '$page / $pages', style: context.type.labelLarge?.copyWith(fontFeatures: const [FontFeature.tabularFigures()])),
            ),
            button(t('Zoom in'), LucideIcons.plus, () => c.zoomUp()),
            button(t('Fit to width'), LucideIcons.moveHorizontal, () => c.goTo(c.calcMatrixFitWidthForPage(pageNumber: page))),
          ]),
        ),
      ),
      ),
      ),
    );
  }
}

/// The handle on a PDF's side. The viewer's own runs from edge to edge, so under the bars that lie over
/// the pages, where it could not be taken hold of.
class _PageHandle extends StatefulWidget {
  const _PageHandle({required this.controller, required this.top, required this.bottom, this.fullScreen = false});
  final PdfViewerController controller;
  final double top, bottom;
  final bool fullScreen;
  @override
  State<_PageHandle> createState() => _PageHandleState();
}

class _PageHandleState extends State<_PageHandle> {
  static const size = Size(44, 72); // what a finger takes hold of; what shows is a little smaller (K916, K1012)
  double from = 0, grabbed = 0;
  bool held = false, stirred = false;
  Timer? rest;
  double? lastY;

  @override
  void initState() {
    super.initState();
    widget.controller.addListener(_moved);
  }

  @override
  void didUpdateWidget(_PageHandle old) {
    super.didUpdateWidget(old);
    if (old.fullScreen != widget.fullScreen) _stir(); // shown for a moment on going full screen, and back
  }

  @override
  void dispose() {
    rest?.cancel();
    widget.controller.removeListener(_moved);
    super.dispose();
  }

  void _moved() {
    final c = widget.controller;
    if (!c.isReady) return;
    final y = c.value.y;
    if (lastY != null && (y - lastY!).abs() > .5) _stir();
    lastY = y;
  }

  void _stir() {
    rest?.cancel();
    if (!stirred && mounted) setState(() => stirred = true);
    rest = Timer(const Duration(seconds: 2), () {
      if (mounted) setState(() => stirred = false);
    });
  }

  @override
  Widget build(BuildContext context) {
    final c = widget.controller;
    if (!c.isReady) return const SizedBox();
    final margin = c.params.boundaryMargin ?? EdgeInsets.zero;
    final range = c.documentSize.height + margin.vertical - c.visibleRect.height;
    final track = c.viewSize.height - size.height - widget.top - widget.bottom;
    final handle = range > 0 && track > 0;
    final top = handle ? ((-c.value.y + margin.top) / range).clamp(0.0, 1.0) * track : 0.0;
    final page = c.pageNumber == null ? '' : '${c.pageNumber} / ${c.pageCount}';
    final shown = !widget.fullScreen || held || stirred;
    return IgnorePointer(
      ignoring: !shown,
      child: AnimatedOpacity(
        opacity: shown ? 1 : 0,
        duration: const Duration(milliseconds: 200),
        child: Stack(children: [
      // Beside it while it is held: a finger on the handle covers what the handle says.
      if (held)
        Positioned(
          right: size.width + 6,
          top: widget.top + top + size.height / 2 - 18,
          child: Container(
            padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 7),
            decoration: BoxDecoration(color: context.kb.raised, borderRadius: BorderRadius.circular(10), border: Border.all(color: context.kb.line)),
            child: Text(page, style: context.type.titleSmall?.copyWith(color: context.kb.text)),
          ),
        ),
      if (handle)
      Positioned(
        right: 0,
        top: widget.top + top,
        width: size.width,
        height: size.height,
        // Taken at the first touch: the viewer under it saw the finger first and kept it, so the handle
        // moved only on a second try. The eager recognizer wins the touch at once; the moves come raw.
        child: RawGestureDetector(
          gestures: {EagerGestureRecognizer: GestureRecognizerFactoryWithHandlers<EagerGestureRecognizer>(EagerGestureRecognizer.new, (_) {})},
          child: Listener(
          onPointerDown: (d) {
            from = top;
            grabbed = d.position.dy;
            rest?.cancel();
            setState(() => held = true);
          },
          onPointerMove: (d) {
            final at = c.value.clone();
            at.y = -(((from + d.position.dy - grabbed) / track).clamp(0.0, 1.0) * range - margin.top);
            c.value = at;
          },
          onPointerUp: (_) {
            setState(() => held = false);
            _stir();
          },
          onPointerCancel: (_) {
            setState(() => held = false);
            _stir();
          },
          child: PdfGrip(held: held),
          ),
        ),
      ),
    ]),
      ),
    );
  }
}

/// What shows of a PDF's page handle (K916): a thin bar at the edge, wider and in the accent while held. The
/// space around it, as wide as a finger, is what takes the touch.
class PdfGrip extends StatelessWidget {
  const PdfGrip({super.key, required this.held});
  final bool held;

  @override
  Widget build(BuildContext context) => ColoredBox(
        color: Colors.transparent,
        child: Align(
          alignment: Alignment.centerRight,
          // A rounded tab on the edge, a quarter narrower than a fingertip and see-through as the zoom bar
          // (K1121), with two grip lines (K1012); in the accent while held.
          child: AnimatedContainer(
            key: const ValueKey('pdf-grip'),
            duration: const Duration(milliseconds: 120),
            width: held ? 20 : 16,
            height: 56,
            decoration: BoxDecoration(
              color: held ? context.kb.accent : context.kb.raised.withValues(alpha: .75),
              borderRadius: const BorderRadius.horizontal(left: Radius.circular(12)),
              border: Border.all(color: held ? context.kb.accent : context.kb.line.withValues(alpha: .6)),
              boxShadow: const [BoxShadow(color: Color(0x33000000), blurRadius: 6, offset: Offset(-1, 1))],
            ),
            child: Row(mainAxisAlignment: MainAxisAlignment.center, children: [
              for (var i = 0; i < 2; i++) ...[
                if (i > 0) const SizedBox(width: 2.5),
                Container(width: 2, height: 18, decoration: BoxDecoration(color: held ? context.kb.onAccent : context.kb.muted, borderRadius: BorderRadius.circular(1))),
              ],
            ]),
          ),
        ),
      );
}

class TextScreen extends StatefulWidget {
  const TextScreen({super.key, required this.api, required this.node, this.onChanged, this.file});
  final Api api;
  final Node node;
  final VoidCallback? onChanged;
  final File? file; // a copy kept on the phone: read from there, with or without a connection
  @override
  State<TextScreen> createState() => _TextScreenState();
}

class _TextScreenState extends State<TextScreen> {
  Future<({String text, bool truncated})> _read() async {
    final file = widget.file;
    if (file == null) return widget.api.text(widget.node);
    return (text: utf8.decode(await file.readAsBytes(), allowMalformed: true), truncated: false);
  }

  late final data = _read();
  final scroll = ScrollController();
  final frame = GlobalKey<MediaFrameState>();
  Offset? down;
  DateTime pressed = DateTime(0);
  bool finding = false;
  String query = '';
  List<int> found = [];
  int at = 0;

  @override
  void dispose() {
    scroll.dispose();
    super.dispose();
  }

  void _find(String text, String q) {
    final lower = text.toLowerCase(), wanted = q.toLowerCase(), hits = <int>[];
    for (var i = wanted.isEmpty ? -1 : lower.indexOf(wanted); i >= 0; i = lower.indexOf(wanted, i + wanted.length)) {
      hits.add(i);
    }
    setState(() {
      query = q;
      found = hits;
      at = 0;
    });
    _show(text);
  }

  void _step(String text, int by) {
    setState(() => at = (at + by) % found.length);
    _show(text);
  }

  // The lines are not measured: the place in the text gives the place on the page closely enough.
  void _show(String text) {
    if (found.isEmpty || !scroll.hasClients || text.isEmpty) return;
    scroll.jumpTo((found[at] / text.length * scroll.position.maxScrollExtent).clamp(0, scroll.position.maxScrollExtent));
  }

  TextSpan _spans(BuildContext context, String text) {
    final style = context.type.bodyMedium?.copyWith(height: 1.55);
    final parts = <TextSpan>[];
    var from = 0;
    for (final (i, hit) in found.indexed) {
      parts.add(TextSpan(text: text.substring(from, hit)));
      parts.add(TextSpan(text: text.substring(hit, hit + query.length), style: TextStyle(backgroundColor: i == at ? context.kb.accent : context.kb.accentSoft, color: i == at ? context.kb.onAccent : null)));
      from = hit + query.length;
    }
    parts.add(TextSpan(text: text.substring(from)));
    return TextSpan(style: style, children: parts);
  }

  // A tap that selects nothing brings the bars and takes them away. The text keeps taps for itself, so it
  // is watched from outside: a short touch that did not move.
  void _touched(PointerUpEvent e) {
    final at = down;
    down = null;
    if (at == null || finding || DateTime.now().difference(pressed) > const Duration(milliseconds: 280) || (e.position - at).distance > 14) return;
    frame.currentState?.toggle();
  }

  @override
  Widget build(BuildContext context) => MediaFrame(
        key: frame,
        background: context.kb.bg,
        bar: AppBar(
          leading: IconButton(icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.pop(context)),
          titleSpacing: 0,
          title: NameTitle(api: widget.api, node: widget.node),
          actions: [
            IconButton(tooltip: t('Find in this file'), icon: const Icon(LucideIcons.search, size: 21), onPressed: () => setState(() => finding = true)),
            IconButton(tooltip: t('Details'), icon: const Icon(LucideIcons.info, size: 21), onPressed: () => showDetails(context, widget.node)),
            MoreFileActions(api: widget.api, node: widget.node),
          ],
          bottom: !finding
              ? null
              : PreferredSize(
                  preferredSize: const Size.fromHeight(_FindBar.height),
                  child: FutureBuilder(
                    future: data,
                    builder: (_, s) {
                      final text = s.data?.text ?? '';
                      return _FindBar(
                        count: found.length,
                        at: at,
                        onChanged: (q) => _find(text, q),
                        onNext: () => _step(text, 1),
                        onPrevious: () => _step(text, -1),
                        onClose: () {
                          _find(text, '');
                          setState(() => finding = false);
                        },
                      );
                    },
                  ),
                ),
        ),
        bottom: ViewerBar(api: widget.api, node: widget.node, changed: widget.onChanged),
        child: FutureBuilder(
          future: data,
          builder: (c, s) {
            if (s.hasError) return Empty(icon: LucideIcons.fileQuestionMark, title: t('No preview available'), body: '${s.error}');
            if (!s.hasData) return const Center(child: CircularProgressIndicator());
            final edge = MediaQuery.paddingOf(c);
            final under = edge.bottom + MediaFrame.bottomHeight;
            return Listener(
              onPointerDown: (e) {
                down = e.position;
                pressed = DateTime.now();
              },
              onPointerUp: _touched,
              // A thumb on the right that can be held and dragged, for long texts.
              child: RawScrollbar(
                controller: scroll,
                interactive: true,
                thickness: 8,
                minThumbLength: 56,
                radius: const Radius.circular(4),
                thumbColor: context.kb.faint,
                padding: EdgeInsets.only(top: edge.top, bottom: under),
                child: SingleChildScrollView(
                  controller: scroll,
                  padding: EdgeInsets.fromLTRB(Gap.screen, edge.top + Gap.screen, Gap.screen, under + Gap.screen),
                  child: SelectableText.rich(_spans(context, s.data!.text)),
                ),
              ),
            );
          },
        ),
      );
}

class ArchiveScreen extends StatefulWidget {
  const ArchiveScreen({super.key, required this.api, required this.node});
  final Api api;
  final Node node;
  @override
  State<ArchiveScreen> createState() => _ArchiveScreenState();
}

class _ArchiveScreenState extends State<ArchiveScreen> {
  late final data = widget.api.archive(widget.node);

  static final _media = RegExp(r'\.(jpe?g|png|gif|webp|bmp|mp4|m4v|webm|mp3|m4a|aac|ogg|oga|opus|flac|wav)$', caseSensitive: false);
  static final _picture = RegExp(r'\.(jpe?g|png|gif|webp|bmp)$', caseSensitive: false);

  void _open(String path) {
    final url = widget.api.archiveEntryUrl(widget.node, path);
    final name = path.split('/').last;
    Navigator.push(
      context,
      MaterialPageRoute(
        builder: (_) => _picture.hasMatch(path)
            ? OnBlack(child: Scaffold(backgroundColor: Colors.black, appBar: _darkBar(context, name), body: InteractiveViewer(
                  maxScale: 6,
                  // Taken out of the archive on the server first, which can take a while: say so.
                  child: Center(child: Image.network(url, headers: widget.api.auth, loadingBuilder: (_, child, p) => p == null ? child : const CircularProgressIndicator(color: Colors.white70))),
                )))
            : OnBlack(child: Scaffold(backgroundColor: Colors.black, appBar: _darkBar(context, name), body: VideoPage(open: () async => VideoPlayerController.networkUrl(Uri.parse(url), httpHeaders: widget.api.auth, videoPlayerOptions: videoOptions(), viewType: await videoView(url: url, headers: widget.api.auth)), active: true))),
      ),
    );
  }

  @override
  Widget build(BuildContext context) => Scaffold(
        appBar: AppBar(leading: IconButton(icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.pop(context)), titleSpacing: 0, title: FileName(widget.node.name)),
        body: FutureBuilder(
          future: data,
          builder: (_, s) {
            if (s.hasError) return Empty(icon: LucideIcons.archive, title: t('No preview available'), body: '${s.error}');
            if (!s.hasData) return const Center(child: CircularProgressIndicator());
            final entries = [for (final e in s.data!['entries'] as List) if (e['dir'] != true) e];
            return ListView.builder(
              padding: const EdgeInsets.only(bottom: 24),
              itemCount: entries.length,
              itemBuilder: (_, i) {
                final path = entries[i]['path'] as String;
                final openable = entries[i]['encrypted'] != true && _media.hasMatch(path);
                final node = Node(path, path, false, entries[i]['size'] ?? 0, null, 0, 0);
                return Tap(
                  onTap: openable ? () => _open(path) : null,
                  scale: .985,
                  child: Padding(
                    padding: const EdgeInsets.symmetric(horizontal: Gap.screen, vertical: 9),
                    child: Row(children: [
                      Glyph(kindOf(node), name: node.name, size: 40),
                      const SizedBox(width: 14),
                      Expanded(child: Text(path, maxLines: 2, overflow: TextOverflow.ellipsis, style: context.type.bodyMedium)),
                      const SizedBox(width: 10),
                      Text(formatSize(node.size), style: context.type.bodySmall),
                      // Just this one out, without the whole archive.
                      if (entries[i]['encrypted'] != true)
                        IconButton(
                          tooltip: t('Save to phone'),
                          icon: Icon(LucideIcons.download, size: 19, color: context.kb.muted),
                          onPressed: () async {
                            if (await guard(context, () => Transfers.instance.saveEntry(widget.api, widget.node, path)) && context.mounted) say(context, t('Saved in Downloads/KeptBox'), kind: Notice.success);
                          },
                        ),
                    ]),
                  ),
                );
              },
            );
          },
        ),
      );
}

PreferredSizeWidget _darkBar(BuildContext context, String title, {Color background = Colors.black, List<Widget>? actions}) => AppBar(
      actions: actions,
      backgroundColor: background,
      foregroundColor: Colors.white,
      leading: IconButton(icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.pop(context)),
      titleSpacing: 0,
      title: Text(title, maxLines: 1, overflow: TextOverflow.ellipsis, style: const TextStyle(color: Colors.white)),
    );

/// A film, streamed, with controls that get out of the way.
class VideoPage extends StatefulWidget {
  const VideoPage({super.key, required this.open, required this.active, this.onZoom, this.onAway, this.onBack, this.onEnded, this.startAt});
  final Future<VideoPlayerController> Function() open;
  final bool active; // the page on screen: the others stay silent
  final void Function(bool)? onZoom;

  /// Leaving the app with the screen-off choice on, the film's sound is handed on from [at]: to the music
  /// player, whose notification has its controls and which goes on with the screen off (K1750).
  final void Function(Duration at)? onAway;

  /// Back in the app after [onAway]: where to go on in this film and whether to play, or null when the
  /// list went on to another film, which the page around shows.
  final Future<(Duration, bool)?> Function()? onBack;

  /// The film came to its end.
  final VoidCallback? onEnded;

  /// Where to begin, for a film the sound went on to while the app was away.
  final Duration? startAt;
  @override
  State<VideoPage> createState() => _VideoPageState();
}

class _VideoPageState extends State<VideoPage> with WidgetsBindingObserver, SingleTickerProviderStateMixin {
  VideoPlayerController? video;
  bool? pipSaid; // what the phone was last told: may it make a small window of this film
  bool pausedAway = false; // paused here because the app went to the background
  bool handedOn = false; // its sound handed to the music player while the app is away (K1750)
  bool endSaid = false;
  final view = TransformationController();
  bool controls = true, failed = false, zoomed = false, leaving = false;
  Duration? scrubbing; // where the finger is on the bar, while it is there
  // Whether it is meant to play, as YouTube shows it (K1402): after a jump the player stops a moment to load,
  // and its own "playing" showed the Play of a pause. The middle shows what was asked, a ring while it loads.
  bool? wanted;
  bool get _playing => wanted ?? (video?.value.isPlaying ?? false);
  bool get _loading {
    final value = video?.value;
    return value != null && _playing && value.isBuffering && !value.isCompleted;
  }

  bool _seeking = false;
  Future<void> _seek(Duration to) async {
    final v = video;
    if (v == null) return;
    _seeking = true;
    try {
      await v.seekTo(to);
      if (mounted && _playing && !v.value.isPlaying && !v.value.isCompleted) await v.play(); // on after the jump, as asked
    } finally {
      _seeking = false;
    }
  }
  Timer? hide;
  Animation<double>? route;
  // Taps are told apart by hand, so that one answers at once (the owner, 2026-12-12: the buttons came late,
  // as a double tap was waited for): where and when a finger came down, and the tap before.
  Offset? downAt;
  DateTime downWhen = DateTime(0);
  int fingers = 0;
  Offset? lastTapAt;
  DateTime lastTapWhen = DateTime(0);
  int jumped = 0; // the seconds the double taps of the moment went, shown for a little while
  Timer? jumpShown;
  // It comes in quickly and goes softly (K1752: it came and went at once); what it says stays while it goes.
  late final jumpFade = AnimationController(vsync: this, duration: const Duration(milliseconds: 140), reverseDuration: const Duration(milliseconds: 260))..addStatusListener((s) {
      if (s == AnimationStatus.dismissed && mounted) setState(() => jumpSaid = 0);
    });
  int jumpSaid = 0;

  // The picture is a native view drawn above Flutter: left in place it stays on screen for the
  // whole closing animation. It goes the moment the screen starts to close.
  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final a = ModalRoute.of(context)?.animation;
    if (a == route) return;
    route?.removeStatusListener(_routeMoved);
    route = a?..addStatusListener(_routeMoved);
  }

  void _routeMoved(AnimationStatus s) {
    if (s != AnimationStatus.reverse || leaving || !mounted) return;
    video?.pause();
    setState(() => leaving = true);
    _tellPip();
  }

  @override
  void initState() {
    super.initState();
    view.addListener(_zoomChanged);
    WidgetsBinding.instance.addObserver(this);
    videoPip.addListener(_tellPip);
    inPip.addListener(_pipChanged);
    pipClosed.addListener(_pipShut);
    if (widget.active) _start();
  }

  /// Every film may go on in the background (videoOptions); here it is paused when it should not (K722):
  /// in the small window it goes on, and with the screen off only if that was chosen.
  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    final v = video;
    if (v == null || !widget.active) return;
    // With the screen off or in another app: the sound goes on in the music player, with controls in the
    // notification and the next films of the list after it (K1750).
    if (state == AppLifecycleState.paused && videoAway.value && !inPip.value && v.value.isPlaying && widget.onAway != null) {
      handedOn = true;
      final at = v.value.position;
      v.pause();
      widget.onAway!(at);
      return;
    }
    if (state == AppLifecycleState.resumed && handedOn) {
      handedOn = false;
      widget.onBack?.call().then((back) async {
        if (back == null || !mounted || video != v) return;
        await v.seekTo(back.$1);
        if (back.$2) await v.play();
      });
      return;
    }
    if (state == AppLifecycleState.paused && !videoAway.value && !inPip.value && v.value.isPlaying) {
      pausedAway = true;
      v.pause();
    } else if (state == AppLifecycleState.resumed && pausedAway) {
      pausedAway = false;
      v.play();
    }
  }

  /// The phone makes a small window of the app on leaving only while a film plays on screen here, the
  /// small window was chosen, and the page has a frame whose bars can go (K722).
  void _tellPip() {
    if (!mounted) return;
    final v = video;
    final on = videoPip.value && widget.active && !leaving && !failed && MediaFrame.of(context) != null && v != null && v.value.isInitialized && v.value.isPlaying;
    if (on == pipSaid) return;
    pipSaid = on;
    _sayPip(on, v?.value.size ?? Size.zero);
  }

  static void _sayPip(bool on, Size size) =>
      platform.invokeMethod<void>('pip', {'on': on, 'w': size.width.round(), 'h': size.height.round()}).catchError((Object _) {}); // not on a phone

  void _pipShut() {
    pausedAway = false; // not to go on by itself when the app comes back
    video?.pause();
  }

  // In the small window only the picture shows; back in the app, the bars for a moment.
  void _pipChanged() {
    if (!mounted || !widget.active) return;
    if (inPip.value) {
      hide?.cancel();
      _setControls(false);
    } else {
      _showControls();
    }
  }

  @override
  void didUpdateWidget(VideoPage old) {
    super.didUpdateWidget(old);
    if (widget.active && video == null) _start();
    if (!widget.active) {
      hide?.cancel(); // its timer must not hide the bars over the next page
      video?.pause();
      _tellPip();
    } else if (!old.active && video != null) {
      // The screen around it is in the middle of its own build now.
      WidgetsBinding.instance.addPostFrameCallback((_) => _showControls());
    }
  }

  void _zoomChanged() {
    final now = view.value.getMaxScaleOnAxis() > 1.01;
    if (now == zoomed) return;
    zoomed = now;
    widget.onZoom?.call(now);
  }

  // A few seconds in, what the phone said about its decoders goes to the Logs page, once: a film that
  // stays black on one phone shows there which decoder it got (K537).
  Timer? _decoders;

  void _noteDecoders(VideoPlayerController v) => _decoders = Timer(const Duration(seconds: 8), () async {
        if (!mounted || video != v) return;
        try {
          final lines = await platform.invokeMethod<String>('videoLog');
          await BackupLog.add('video ${v.value.size.width.round()}x${v.value.size.height.round()}, ${v.viewType.name}, at ${v.value.position.inSeconds} s:\n${lines ?? ''}');
        } on Exception {
          // Not on a phone.
        } on Error {
          // Not on a phone.
        }
      });

  Future<void> _start() async {
    final v = await widget.open();
    if (!mounted) return v.dispose();
    video = v;
    v.addListener(_tick);
    try {
      await v.initialize();
      // Drawn through a texture (Android could not tell whether the file has pictures: a big .webm
      // over the network), some phones keep it black with the sound going until a seek. One at the
      // start, as the owner's own seek did (K537); on the emulator it never went black.
      if (v.viewType == VideoViewType.textureView) await v.seekTo(Duration.zero);
      if (widget.startAt case final at?) await v.seekTo(at); // where its sound had come to (K1750)
      if (mounted && widget.active) await v.play();
      _showControls();
      _noteDecoders(v);
    } on Exception {
      if (mounted) setState(() => failed = true);
      _setControls(true); // the way back must be there
    }
  }

  void _tick() {
    if (!mounted) return;
    final value = video?.value;
    if (value != null) {
      if (wanted == null && value.isPlaying) wanted = true; // it started by itself: that is what is wanted
      if (value.isCompleted) wanted = false; // at the end, Play again
      // Said once at its end, for the next film of the list (K1750).
      if (value.isCompleted && !endSaid && widget.active) {
        endSaid = true;
        widget.onEnded?.call();
      } else if (!value.isCompleted) {
        endSaid = false;
      }
      // Stopped from outside (the small window shut, the app left), not loading nor jumping: it is paused.
      if (wanted == true && !_seeking && !value.isPlaying && !value.isBuffering) wanted = false;
    }
    _tellPip();
    if (!controls && (video?.value.isCompleted ?? false)) return _setControls(true);
    setState(() {});
  }

  void _setControls(bool on) {
    if (!mounted) return;
    setState(() => controls = on);
    if (widget.active) MediaFrame.of(context)?.show(on);
  }

  void _showControls() {
    hide?.cancel();
    _setControls(true);
    hide = Timer(const Duration(seconds: 3), () {
      if (video?.value.isPlaying ?? false) _setControls(false);
    });
  }

  /// A tap on the picture, answered at once: the buttons come or go. A second one soon after on the left
  /// third goes back ten seconds, on the right third on ten (K721), and while that shows each tap on that side
  /// adds ten more, as on YouTube; the middle is left to the buttons.
  void _tapped(Offset at) {
    final width = context.size?.width;
    if (width == null) return;
    int sideOf(Offset p) => p.dx < width / 3 ? -1 : (p.dx > width * 2 / 3 ? 1 : 0);
    final side = sideOf(at), now = DateTime.now();
    final last = lastTapAt;
    final soon = last != null && now.difference(lastTapWhen) < const Duration(milliseconds: 300) && sideOf(last) == side;
    final going = jumped != 0 && jumped.sign == side; // the jumps of the moment, still showing
    if (side != 0 && (going || soon)) {
      lastTapAt = null;
      hide?.cancel();
      if (controls) _setControls(false);
      _jump(side);
      return;
    }
    lastTapAt = at;
    lastTapWhen = now;
    controls ? _setControls(false) : _showControls();
  }

  /// Ten seconds back (side -1) or on (1); taps in a row add up, and how far shows on that side a moment.
  void _jump(int side) {
    final v = video;
    if (v == null || !v.value.isInitialized) return;
    final step = side * 10;
    final value = v.value;
    var to = value.position + Duration(seconds: step);
    if (to < Duration.zero) to = Duration.zero;
    if (to > value.duration) to = value.duration;
    _seek(to);
    jumpShown?.cancel();
    setState(() => jumpSaid = jumped = jumped.sign == step.sign ? jumped + step : step);
    jumpFade.forward();
    jumpShown = Timer(const Duration(milliseconds: 900), () {
      if (!mounted) return;
      jumped = 0;
      jumpFade.reverse();
    });
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    videoPip.removeListener(_tellPip);
    inPip.removeListener(_pipChanged);
    pipClosed.removeListener(_pipShut);
    if (pipSaid ?? false) _sayPip(false, Size.zero);
    hide?.cancel();
    jumpShown?.cancel();
    jumpFade.dispose();
    _decoders?.cancel();
    route?.removeStatusListener(_routeMoved);
    view.dispose();
    video?.removeListener(_tick);
    video?.dispose();
    super.dispose();
  }

  String _time(Duration d) => formatDuration(d); // 1:02:09 for a long one

  @override
  Widget build(BuildContext context) {
    final v = video;
    if (failed) return Empty(icon: LucideIcons.videoOff, title: t('This video cannot be played here'), body: t('Open it in another app.'));
    if (leaving) return const ColoredBox(color: Colors.black);
    if (v == null || !v.value.isInitialized) return const Center(child: CircularProgressIndicator(color: Colors.white70));
    final value = v.value;
    final frame = MediaFrame.of(context);
    final turned = frame?.turned ?? false;
    final canTurn = frame != null && value.aspectRatio > 1 && (turned || MediaQuery.orientationOf(context) == Orientation.portrait);
    const shadow = [Shadow(color: Colors.black54, blurRadius: 6)];
    final accent = context.kb.accent;
    return Stack(fit: StackFit.expand, children: [
        VideoLayout(
        picture: AspectRatio(aspectRatio: value.aspectRatio, child: VideoPlayer(v)),
        // Under the buttons, and in no gesture's contest, so a tap answers at once; a pinch goes on through.
        under: Listener(
          behavior: HitTestBehavior.translucent,
          onPointerDown: (e) {
            fingers++;
            if (fingers == 1) {
              downAt = e.localPosition;
              downWhen = DateTime.now();
            } else {
              downAt = null; // two fingers: a pinch, not a tap
            }
          },
          onPointerUp: (e) {
            fingers = max(0, fingers - 1);
            final at = downAt;
            downAt = null;
            if (at == null || (e.localPosition - at).distance > 18 || DateTime.now().difference(downWhen) > const Duration(milliseconds: 350)) return;
            _tapped(e.localPosition);
          },
          onPointerCancel: (_) {
            fingers = max(0, fingers - 1);
            downAt = null;
          },
        ),
        view: view,
        visible: controls,
        buttons: Row(mainAxisAlignment: MainAxisAlignment.center, children: [
          _Round(Icons.replay_10_rounded, 56, () => _seek(value.position - const Duration(seconds: 10)), tip: t('Back 10 seconds')),
          const SizedBox(width: 24),
          // A ring in its place while it loads; otherwise what was asked: Pause while it is to play (K1402).
          _loading
              ? const SizedBox(key: ValueKey('video-loading'), width: 72, height: 72, child: Padding(padding: EdgeInsets.all(16), child: CircularProgressIndicator(color: Colors.white, strokeWidth: 3)))
              : _Round(
                  _playing ? Icons.pause_rounded : Icons.play_arrow_rounded,
                  72,
                  key: const ValueKey('video-play'),
                  tip: _playing ? t('Pause') : t('Play'),
                  () {
                    final play = !_playing;
                    setState(() => wanted = play);
                    play ? v.play() : v.pause();
                    _showControls();
                  },
                ),
          const SizedBox(width: 24),
          _Round(Icons.forward_10_rounded, 56, () => _seek(value.position + const Duration(seconds: 10)), tip: t('On 10 seconds')),
        ]),
        // As YouTube has it: the time over the bar's start, full screen at its end, the bar thin across.
        bar: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          Row(children: [
            Padding(
              padding: const EdgeInsetsDirectional.only(start: 8),
              child: Text.rich(
                TextSpan(children: [
                  TextSpan(text: _time(scrubbing ?? value.position)),
                  TextSpan(text: '  /  ${_time(value.duration)}', style: const TextStyle(color: Colors.white70)),
                ]),
                style: const TextStyle(color: Colors.white, fontSize: 13, fontWeight: FontWeight.w500, shadows: shadow, fontFeatures: [FontFeature.tabularFigures()]),
              ),
            ),
            const Spacer(),
            if (canTurn)
              IconButton(
                tooltip: turned ? t('Exit full screen') : t('Full screen'),
                color: Colors.white,
                icon: Icon(turned ? Icons.fullscreen_exit_rounded : Icons.fullscreen_rounded, size: 28, shadows: shadow),
                onPressed: () {
                  frame.turn(!turned);
                  _showControls();
                },
              )
            else
              const SizedBox(height: 40),
          ]),
          // While dragging, where it goes shows above the finger, as the clock shows it too.
          SliderTheme(
            data: SliderTheme.of(context).copyWith(
              trackHeight: 3,
              thumbShape: const RoundSliderThumbShape(enabledThumbRadius: 7, elevation: 0, pressedElevation: 0),
              overlayShape: const RoundSliderOverlayShape(overlayRadius: 18),
              overlayColor: accent.withValues(alpha: .25),
              thumbColor: accent,
              trackShape: const RoundedRectSliderTrackShape(),
              showValueIndicator: ShowValueIndicator.onDrag,
              valueIndicatorColor: Colors.white,
              valueIndicatorTextStyle: const TextStyle(color: Colors.black, fontWeight: FontWeight.w600),
            ),
            child: SizedBox(
              height: 28,
              child: SeekBar(
                position: value.position,
                duration: value.duration,
                label: _time,
                activeColor: accent,
                inactiveColor: Colors.white30,
                onDragging: (at) {
                  setState(() => scrubbing = at);
                  _showControls();
                },
                onSeek: _seek,
              ),
            ),
          ),
        ]),
        ),
        // Loading with the buttons away: the ring alone, in the middle (K1402).
        if (_loading && !controls) const IgnorePointer(child: Center(child: SizedBox(width: 44, height: 44, child: CircularProgressIndicator(color: Colors.white, strokeWidth: 3)))),
        // A double tap's jump, as YouTube shows it: a soft half round on that side, arrows and how far (K1402).
        if (jumpSaid != 0)
          Align(
            alignment: jumpSaid < 0 ? Alignment.centerLeft : Alignment.centerRight,
            child: IgnorePointer(
              key: const ValueKey('jumped'),
              child: FadeTransition(
                opacity: CurvedAnimation(parent: jumpFade, curve: Curves.easeOut),
                child: FractionallySizedBox(
                widthFactor: .38,
                heightFactor: 1,
                child: DecoratedBox(
                  decoration: BoxDecoration(
                    color: Colors.white.withValues(alpha: .12),
                    borderRadius: jumpSaid < 0 ? const BorderRadius.horizontal(right: Radius.elliptical(220, 400)) : const BorderRadius.horizontal(left: Radius.elliptical(220, 400)),
                  ),
                  child: Column(mainAxisAlignment: MainAxisAlignment.center, children: [
                    Icon(jumpSaid < 0 ? LucideIcons.chevronsLeft : LucideIcons.chevronsRight, color: Colors.white, size: 30),
                    const SizedBox(height: 4),
                    Text(t('{n} s', {'n': jumpSaid.abs()}), style: const TextStyle(color: Colors.white, fontSize: 14, fontWeight: FontWeight.w600, fontFeatures: [FontFeature.tabularFigures()])),
                  ]),
                ),
                ),
              ),
            ),
          ),
      ]);
  }
}

/// The picture in the middle, the buttons over it, the bar at the bottom of the screen, whatever the
/// shape of the video. It fills the place it is given: a stack sized by the video would put the bar
/// at the bottom of the video. Pinching zooms the picture, never the buttons.
class VideoLayout extends StatelessWidget {
  const VideoLayout({super.key, required this.picture, required this.buttons, required this.bar, required this.visible, this.view, this.under});
  final Widget picture, buttons, bar;
  final Widget? under; // over the picture and under the buttons: what a touch there does (K721)
  final bool visible;
  final TransformationController? view;
  @override
  Widget build(BuildContext context) {
    final edge = MediaQuery.paddingOf(context);
    // Above the viewer's own bar, where there is one.
    final lift = MediaFrame.of(context)?.widget.bottom != null ? MediaFrame.bottomHeight : 0.0;
    return Stack(fit: StackFit.expand, children: [
        InteractiveViewer(transformationController: view, maxScale: 6, child: Center(child: picture)),
        if (under case final layer?) Positioned.fill(child: layer),
        AnimatedOpacity(
          opacity: visible ? 1 : 0,
          duration: const Duration(milliseconds: 140),
          curve: Curves.easeOut,
          child: IgnorePointer(
            ignoring: !visible,
            child: Stack(fit: StackFit.expand, children: [
              // A soft shade over the picture, deeper at the bottom where the time and the bar are, as on YouTube.
              const IgnorePointer(
                key: ValueKey('video-shade'),
                child: DecoratedBox(
                  decoration: BoxDecoration(
                    gradient: LinearGradient(
                      begin: Alignment.topCenter,
                      end: Alignment.bottomCenter,
                      stops: [0, .55, 1],
                      colors: [Color(0x47000000), Color(0x47000000), Color(0x99000000)],
                    ),
                  ),
                ),
              ),
              Center(child: buttons),
              Positioned(left: edge.left + 8, right: edge.right + 8, bottom: edge.bottom + 4 + lift, child: bar),
            ]),
          ),
        ),
      ]);
  }
}

/// A round button over a film: a soft dark disc, a filled icon that changes with a little turn of size, and a
/// ripple where the finger is, so a tap is felt at once.
class _Round extends StatelessWidget {
  const _Round(this.icon, this.size, this.onTap, {super.key, this.tip});
  final IconData icon;
  final double size;
  final VoidCallback onTap;
  final String? tip;
  @override
  Widget build(BuildContext context) => Semantics(
        button: true,
        label: tip,
        child: Material(
          color: Colors.black.withValues(alpha: .32),
          shape: const CircleBorder(),
          clipBehavior: Clip.antiAlias,
          child: InkWell(
            onTap: onTap,
            splashColor: Colors.white24,
            highlightColor: Colors.white10,
            child: SizedBox(
              width: size,
              height: size,
              child: AnimatedSwitcher(
                duration: const Duration(milliseconds: 150),
                transitionBuilder: (child, a) => ScaleTransition(scale: Tween(begin: .7, end: 1.0).animate(a), child: FadeTransition(opacity: a, child: child)),
                child: Icon(icon, key: ValueKey(icon), color: Colors.white, size: size * .62, shadows: const [Shadow(color: Colors.black38, blurRadius: 8)]),
              ),
            ),
          ),
        ),
      );
}

/// The song playing, large.
class NowPlaying extends StatelessWidget {
  const NowPlaying({super.key});
  @override
  Widget build(BuildContext context) {
    final music = Music.instance;
    return ListenableBuilder(
      listenable: music,
      builder: (_, _) {
        final song = music.current;
        if (song == null) return const SizedBox(height: 60);
        final p = music.player;
        final kb = context.kb;
        return Padding(
          padding: const EdgeInsets.fromLTRB(20, 0, 20, 18),
          child: Column(mainAxisSize: MainAxisSize.min, children: [
            Align(
              alignment: AlignmentDirectional.centerEnd,
              child: IconButton(
                tooltip: t('Close player'),
                icon: const Icon(LucideIcons.x, size: 20),
                onPressed: () {
                  Navigator.pop(context);
                  music.stop();
                },
              ),
            ),
            const Glyph(Kind.audio, size: 96),
            const SizedBox(height: 16),
            Text(song.name, textAlign: TextAlign.center, maxLines: 2, overflow: TextOverflow.ellipsis, style: context.type.titleLarge),
            const SizedBox(height: 8),
            StreamBuilder<Duration>(
              stream: p.positionStream,
              builder: (_, s) {
                final at = s.data ?? Duration.zero, all = p.duration ?? Duration.zero;
                final time = context.type.labelMedium?.copyWith(color: kb.muted, fontFeatures: const [FontFeature.tabularFigures()]);
                return Column(mainAxisSize: MainAxisSize.min, children: [
                  SeekBar(position: at, duration: all, onSeek: p.seek),
                  // How far it is, and how long it runs: the slider alone said neither.
                  Padding(
                    padding: const EdgeInsets.symmetric(horizontal: 22),
                    child: Row(mainAxisAlignment: MainAxisAlignment.spaceBetween, children: [
                      Text(formatDuration(at > all && all > Duration.zero ? all : at), style: time),
                      Text(all > Duration.zero ? formatDuration(all) : '', style: time),
                    ]),
                  ),
                ]);
              },
            ),
            Row(mainAxisAlignment: MainAxisAlignment.spaceBetween, children: [
              IconButton(tooltip: t('Shuffle'), onPressed: music.toggleShuffle, icon: Icon(LucideIcons.shuffle, size: 21, color: p.shuffleModeEnabled ? kb.accent : kb.muted)),
              IconButton(iconSize: 30, tooltip: t('Previous'), onPressed: music.previous, icon: const Icon(LucideIcons.skipBack)),
              Tap(
                onTap: music.toggle,
                child: Container(width: 68, height: 68, decoration: BoxDecoration(color: kb.text, shape: BoxShape.circle), child: Icon(music.playing ? LucideIcons.pause : LucideIcons.play, color: kb.bg, size: 28)),
              ),
              IconButton(iconSize: 30, tooltip: t('Next'), onPressed: p.hasNext ? music.next : null, icon: const Icon(LucideIcons.skipForward)),
              IconButton(
                tooltip: t('Repeat'),
                onPressed: music.nextRepeat,
                icon: Icon(p.loopMode == LoopMode.one ? LucideIcons.repeat1 : LucideIcons.repeat, size: 21, color: p.loopMode == LoopMode.off ? kb.muted : kb.accent),
              ),
            ]),
            if (music.api case final api? when music.served(song)) ...[
              const SizedBox(height: 6),
              ViewerBar(key: ValueKey(song.id), api: api, node: song, flat: true),
            ],
          ]),
        );
      },
    );
  }
}

/// For the vault: a decrypted file, in the app, never handed to another one if it can be helped.
class LocalViewer extends StatefulWidget {
  const LocalViewer({super.key, required this.file, required this.name, required this.kind, this.api, this.node, this.onChanged, this.stream});
  final File file;
  /// A film played from this address instead, while it arrives: the vault's (K918).
  final Uri? stream;
  final String name;
  final Kind kind;
  // Only for a kept copy of a file on the server: it has that file's actions. What is on the phone alone,
  // and the vault's, have no such thing.
  final Api? api;
  final Node? node;
  final VoidCallback? onChanged;
  @override
  State<LocalViewer> createState() => _LocalViewerState();
}

class _LocalViewerState extends State<LocalViewer> {
  int turns = 0; // quarter turns, in the view only, as in ImageScreen

  @override
  Widget build(BuildContext context) {
    final LocalViewer(:api, :node, :file, :stream, :name, :kind, :onChanged) = widget;
    final served = api != null && node != null;
    if (kind == Kind.pdf) return PdfScreen(name: name, api: api, node: node, onChanged: onChanged, viewer: (c, p) => PdfViewer.file(file.path, controller: c, params: p));
    if (kind == Kind.text) {
      if (served) return TextScreen(api: api, node: node, file: file, onChanged: onChanged);
      return OnBlack(child: Scaffold(
        backgroundColor: Colors.black,
        appBar: _darkBar(context, name),
        body: FutureBuilder(
          future: file.readAsString(),
          builder: (_, s) => s.hasData ? SingleChildScrollView(padding: const EdgeInsets.all(Gap.screen), child: SelectableText(s.data!, style: const TextStyle(color: Colors.white70))) : const Center(child: CircularProgressIndicator()),
        ),
      ));
    }
    return MediaFrame(
      bar: _darkBar(context, name, background: Colors.black54, actions: [
        if (served) ...[
          IconButton(tooltip: t('Details'), icon: const Icon(LucideIcons.info, size: 21), onPressed: () => showDetails(context, node)),
          MoreFileActions(api: api, node: node, color: Colors.white),
        ],
      ]),
      bottom: served ? ViewerBar(api: api, node: node, dark: true, changed: onChanged, onRotate: () => setState(() => turns = (turns + 1) % 4)) : null,
      child: kind == Kind.image
          ? Builder(
              builder: (c) => GestureDetector(
                onTap: () => MediaFrame.of(c)?.toggle(),
                child: InteractiveViewer(maxScale: 6, child: RotatedBox(quarterTurns: turns, child: Center(child: Image.file(file, cacheWidth: 4096)))),
              ),
            )
          : RotatedBox(quarterTurns: turns, child: VideoPage(
              open: () async => stream != null
                  ? VideoPlayerController.networkUrl(stream, videoPlayerOptions: videoOptions(), viewType: await videoView(url: stream.toString()))
                  : VideoPlayerController.file(file, videoPlayerOptions: videoOptions(), viewType: await videoView(path: file.path)),
              active: true)),
    );
  }
}

/// How a video is drawn. The platform view looks right on more phones, but the plugin crashes the
/// app on a file with no pictures (sound in a .webm): those, and whatever Android cannot read ahead,
/// get the texture view, which plays them.
/// What a film may do when one leaves the app (K722), both off to start with and set in the player's menu:
/// go on in a small window over other apps, and go on with the screen off or in another app.
final videoPip = ValueNotifier(false), videoAway = ValueNotifier(false);

/// Whether a film that ends goes on to the next film of the list it was opened from (K1750).
final videoInOrder = ValueNotifier(false);

/// Whether the app is a small window now: the phone says so.
final inPip = ValueNotifier(false);

/// Told when the small window was closed with its X (K1105): the film stops.
final pipClosed = ValueNotifier(0);

Future<void> chooseVideo(ValueNotifier<bool> which, bool on) async {
  which.value = on;
  (await SharedPreferences.getInstance()).setBool(which == videoPip ? 'video-pip' : which == videoInOrder ? 'video-in-order' : 'video-away', on);
}

Future<void> loadVideoChoices() async {
  final prefs = await SharedPreferences.getInstance();
  videoPip.value = prefs.getBool('video-pip') ?? false;
  videoAway.value = prefs.getBool('video-away') ?? false;
  videoInOrder.value = prefs.getBool('video-in-order') ?? false;
}

/// Every film is able to go on in the background; [VideoPage] pauses it itself when that was not chosen.
VideoPlayerOptions videoOptions() => VideoPlayerOptions(allowBackgroundPlayback: true);

/// [pictured]: the server took a picture from it, so it has pictures, and the film is not read over the network
/// once more only to ask (a 20-minute film took 4-5 s to start, the owner, 2026-12-09).
Future<VideoViewType> videoView({String? url, String? path, Map<String, String>? headers, bool pictured = false}) async {
  if (pictured) return VideoViewType.platformView;
  try {
    final has = await platform.invokeMethod<bool>('hasVideo', {'url': url, 'path': path, 'headers': headers});
    return has == true ? VideoViewType.platformView : VideoViewType.textureView;
  } on Exception {
    return VideoViewType.textureView;
  }
}
