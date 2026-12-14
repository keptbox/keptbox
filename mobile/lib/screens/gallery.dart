import 'dart:async';
import 'dart:io';
import 'dart:math' as math;

import 'package:flutter/foundation.dart' show ValueListenable;
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:video_player/video_player.dart';

import '../api.dart';
import '../audio.dart' show Music;
import '../i18n.dart';
import '../local_copy.dart';
import '../offline.dart';
import '../phone_copies.dart';
import '../ui/widgets.dart';
import '../ui/theme.dart';
import 'file_sheet.dart' show showDetails;
import 'viewer.dart' show VideoPage, videoView, videoOptions, videoInOrder, NameTitle, MoreFileActions, ViewerBar;

/// What pictures and films share: black, bars that go away, and the phone's own bars with them. The
/// bars lie over the content, and the content has the whole screen from the start, so that a tap only
/// takes the bars away: nothing moves or is placed again.
class MediaFrame extends StatefulWidget {
  const MediaFrame({super.key, required this.bar, required this.child, this.bottom, this.background = Colors.black});
  final PreferredSizeWidget bar;
  final Widget? bottom;
  final Color background;
  final Widget child;
  static const bottomHeight = 56.0;
  static MediaFrameState? of(BuildContext context) => context.findAncestorStateOfType<MediaFrameState>();
  @override
  State<MediaFrame> createState() => MediaFrameState();
}

class MediaFrameState extends State<MediaFrame> {
  static const fade = Duration(milliseconds: 100);
  bool shown = true, turned = false;
  final _edges = <Orientation, EdgeInsets>{};

  // While hidden the phone's bars are gone from the numbers as well. What was measured with them stays,
  // so that nothing inside moves when they come and go.
  MediaQueryData _steady(MediaQueryData now) {
    final seen = _edges[now.orientation] ?? EdgeInsets.zero;
    final top = math.max(seen.top, now.viewPadding.top), bottom = math.max(seen.bottom, now.viewPadding.bottom);
    _edges[now.orientation] = EdgeInsets.only(top: top, bottom: bottom);
    return now.copyWith(
      padding: now.padding.copyWith(top: top, bottom: now.viewInsets.bottom > 0 ? now.padding.bottom : bottom),
      viewPadding: now.viewPadding.copyWith(top: top, bottom: bottom),
    );
  }

  @override
  void initState() {
    super.initState();
    _phoneBars(true);
  }

  void show(bool on) {
    if (on == shown || !mounted) return;
    setState(() => shown = on);
    _phoneBars(on); // together with ours, not after them: the phone takes its own time over it
  }

  void toggle() => show(!shown);

  /// Lays a wide film on its side, whatever the phone's auto-rotate says.
  void turn(bool on) {
    if (on == turned || !mounted) return;
    setState(() => turned = on);
    SystemChrome.setPreferredOrientations(on ? const [DeviceOrientation.landscapeLeft, DeviceOrientation.landscapeRight] : const []);
  }

  // Edge to edge the screen keeps its size whether the phone's bars show or not.
  void _phoneBars(bool on) => SystemChrome.setEnabledSystemUIMode(on ? SystemUiMode.edgeToEdge : SystemUiMode.immersiveSticky);

  @override
  void dispose() {
    // Manual with every bar is how an app starts, on any Android: edge to edge is not.
    SystemChrome.setEnabledSystemUIMode(SystemUiMode.manual, overlays: SystemUiOverlay.values);
    if (turned) SystemChrome.setPreferredOrientations(const []);
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => widget.background == Colors.black ? OnBlack(child: _page(context)) : _page(context);

  Widget _page(BuildContext context) => PopScope(
        canPop: !turned, // back leaves the turned film first, then the screen
        onPopInvokedWithResult: (popped, _) {
          if (!popped) turn(false);
        },
        child: MediaQuery(
          data: _steady(MediaQuery.of(context)),
          child: Scaffold(
          backgroundColor: widget.background,
          extendBodyBehindAppBar: true,
          appBar: PreferredSize(
            preferredSize: widget.bar.preferredSize,
            child: IgnorePointer(
              ignoring: !shown,
              child: AnimatedOpacity(opacity: shown ? 1 : 0, duration: fade, child: widget.bar),
            ),
          ),
          body: Stack(fit: StackFit.expand, children: [
            widget.child,
            if (widget.bottom case final bottom?)
              Positioned(
                left: 0,
                right: 0,
                bottom: 0,
                child: IgnorePointer(
                  ignoring: !shown,
                  child: AnimatedOpacity(opacity: shown ? 1 : 0, duration: fade, child: bottom),
                ),
              ),
          ]),
          ),
        ),
      );
}

/// The pictures and films of a folder: swipe between them, pinch or double tap to zoom.
/// The films whose sound goes on when the app leaves [items] at [from]: that one, and with [inOrder] the
/// films after it in the list, photos passed over (K1750).
List<Node> videoQueue(List<Node> items, int from, {required bool inOrder}) {
  if (from < 0 || from >= items.length) return const [];
  if (!inOrder) return [items[from]];
  return [for (var i = from; i < items.length; i++) if (kindOf(items[i]) == Kind.video) items[i]];
}

/// The next film of the list after [from], or null.
int? nextVideo(List<Node> items, int from) {
  for (var i = from + 1; i < items.length; i++) {
    if (kindOf(items[i]) == Kind.video) return i;
  }
  return null;
}

class ImageScreen extends StatefulWidget {
  const ImageScreen({super.key, required this.api, required this.images, this.start = 0, this.onChanged, this.following});
  final Api api;
  final List<Node> images;
  final int start;
  final VoidCallback? onChanged;

  /// The list it was opened from, while it is still arriving: the count and the swiping follow it, so
  /// that a photo opened early and one opened later say the same.
  final ValueListenable<List<Node>>? following;
  @override
  State<ImageScreen> createState() => _ImageScreenState();
}

class _ImageScreenState extends State<ImageScreen> {
  late final pages = PageController(initialPage: widget.start);
  late int index = widget.start;
  late List<Node> images = widget.images;
  bool zoomed = false, two = false; // two: more than one finger on the screen
  int fingers = 0;
  final _boxes = <String, GlobalKey<ZoomBoxState>>{}; // the pictures, for a double tap
  final turns = <String, int>{}; // quarter turns of a picture, in the view only: the file is left as it is
  final startAt = <String, Duration>{}; // where a film begins, its sound having come there while away (K1750)

  // Leaving with the screen-off choice: the film's sound, and the next films with in order, go on in the
  // music player, its controls in the notification, the screen off or not (K1750).
  Future<void> _away(Node n, Duration at) async {
    final queue = videoQueue(images, images.indexWhere((x) => x.id == n.id), inOrder: videoInOrder.value);
    if (queue.isEmpty) return;
    final local = <String, Uri>{};
    for (final q in queue) {
      if (await localCopy(q) case final f?) local[q.id] = Uri.file(f.path);
    }
    await Music.instance.play(widget.api, queue, n, local: local, start: at);
  }

  // Back: the music player stops, and the film it had come to goes on here, where it was, paused if it
  // was paused from the notification.
  Future<(Duration, bool)?> _back() async {
    final m = Music.instance, now = m.current, at = m.player.position, playing = m.playing;
    await m.stop();
    if (now == null || !mounted) return null;
    if (now.id == images[index].id) return (at, playing);
    final i = images.indexWhere((x) => x.id == now.id);
    if (i >= 0) {
      startAt[now.id] = at;
      pages.jumpToPage(i);
    }
    return null;
  }

  // A film ended: with in order, the next film of the list.
  void _ended() {
    if (!videoInOrder.value || !pages.hasClients) return;
    final next = nextVideo(images, index);
    if (next != null) pages.animateToPage(next, duration: const Duration(milliseconds: 320), curve: Curves.easeOutCubic);
  }

  @override
  void initState() {
    super.initState();
    widget.following?.addListener(_grew);
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _preload();
  }

  @override
  void dispose() {
    widget.following?.removeListener(_grew);
    pages.dispose();
    super.dispose();
  }

  // More of the list arrived: the same photo stays on screen, at its place in the whole.
  void _grew() {
    final list = widget.following!.value;
    gone.retainAll({for (final x in list) x.id}); // a list without it: should Undo bring it back, it is shown again
    final now = [for (final x in list) if (!gone.contains(x.id) && (hasPicture(x) || kindOf(x) == Kind.video)) x];
    final at = now.indexWhere((x) => x.id == node.id);
    if (at < 0 || !mounted) return;
    setState(() {
      images = now;
      index = at;
    });
    if (pages.hasClients && pages.page?.round() != at) pages.jumpToPage(at);
  }

  void _preload() {
    for (final i in [index + 1, index - 1, index + 2, index - 2]) {
      if (i < 0 || i >= images.length) continue;
      if (!images[i].isImage) continue;
      precacheImage(_ZoomImage.first(widget.api, images[i]), context, onError: (_, _) {}); // the page shows its own error
    }
  }

  Node get node => images[index];

  final gone = <String>{}; // moved to the trash from here, until the list behind knows

  // Moved to the trash: on to the next one, or the one before the last, as the site does.
  void _trashed(Node n) {
    final at = images.indexWhere((x) => x.id == n.id);
    if (at < 0) return;
    if (images.length == 1) return Navigator.pop(context);
    gone.add(n.id);
    final left = [for (final x in images) if (x.id != n.id) x];
    final to = math.min(at < index ? index - 1 : index, left.length - 1);
    setState(() {
      images = left;
      index = to;
      zoomed = false;
    });
    if (pages.hasClients && pages.page?.round() != to) pages.jumpToPage(to);
    _preload();
  }

  void _turn() => setState(() => turns[node.id] = ((turns[node.id] ?? 0) + 1) % 4);

  // Two fingers moving sideways would otherwise turn the page instead of zooming.
  void _fingers(int change) {
    fingers += change;
    if (two != fingers > 1) setState(() => two = fingers > 1); // not for every finger: nothing else changes with one
  }

  @override
  Widget build(BuildContext context) {
    final node = this.node;
    return MediaFrame(
      bar: AppBar(
        // The count under the name, where it has the width it needs, also at 100 000.
        title: Column(crossAxisAlignment: CrossAxisAlignment.start, mainAxisSize: MainAxisSize.min, children: [
          NameTitle(key: ValueKey(node.id), api: widget.api, node: node, style: const TextStyle(color: Colors.white)),
          if (images.length > 1) Text('${index + 1} / ${images.length}', maxLines: 1, style: const TextStyle(color: Colors.white60, fontSize: 12, fontFeatures: [FontFeature.tabularFigures()])),
        ]),
        backgroundColor: Colors.black54,
        foregroundColor: Colors.white,
        leading: IconButton(icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.pop(context)),
        titleSpacing: 0,
        titleTextStyle: const TextStyle(fontFamily: 'Instrument Sans', fontSize: 15, fontWeight: FontWeight.w500, color: Colors.white),
        actions: [
          IconButton(tooltip: t('Details'), icon: const Icon(LucideIcons.info, size: 21), onPressed: () => showDetails(context, node)),
          MoreFileActions(api: widget.api, node: node, color: Colors.white),
        ],
      ),
      // A picture or a film turns and goes to the trash from the bar below. Keep offline is in the menu at
      // the top, Share in the one below.
      bottom: ViewerBar(api: widget.api, node: node, dark: true, changed: widget.onChanged, onRotate: _turn, onTrashed: () => _trashed(node)),
      child: Listener(
        onPointerDown: (_) => _fingers(1),
        onPointerUp: (_) => _fingers(-1),
        onPointerCancel: (_) => _fingers(-1),
        // A film's taps are its own (VideoPage): its buttons come and go with them.
        child: PictureTaps(
          box: () => _boxes[this.node.id]?.currentState,
          film: kindOf(node) == Kind.video,
          child: PageView.builder(
          controller: pages,
          physics: zoomed || two ? const NeverScrollableScrollPhysics() : const QuickPages(),
          itemCount: images.length,
          onPageChanged: (i) {
            setState(() {
              index = i;
              zoomed = false;
            });
            _preload();
          },
          itemBuilder: (_, i) {
            final n = images[i];
            if (kindOf(n) == Kind.video) {
              // The phone's copy when it has one: no network spent, and it plays without a connection.
              // Turned as a picture is, in the view only.
              return RotatedBox(quarterTurns: turns[n.id] ?? 0, child: VideoPage(key: ValueKey(n.id), active: i == index, onZoom: (z) => setState(() => zoomed = z), onAway: (at) => _away(n, at), onBack: _back, onEnded: _ended, startAt: startAt[n.id], open: () async {
                if (await localCopy(n) case final f?) return VideoPlayerController.file(f, videoPlayerOptions: videoOptions(), viewType: await videoView(path: f.path));
                return VideoPlayerController.networkUrl(Uri.parse(widget.api.contentUrl(n)), httpHeaders: widget.api.auth, videoPlayerOptions: videoOptions(), viewType: await videoView(url: widget.api.contentUrl(n), headers: widget.api.auth, pictured: n.thumbhash != null));
              }));
            }
            return _ZoomImage(key: ValueKey(n.id), box: _boxes.putIfAbsent(n.id, GlobalKey.new), api: widget.api, node: n, turns: turns[n.id] ?? 0, onZoom: (z) => setState(() => zoomed = z));
          },
          ),
        ),
      ),
    );
  }
}

/// The taps on the pictures one swipes between: one takes the bars away or brings them back, at once, two
/// zoom there and back. Around the pages, so that a tap counts also while a page still settles.
class PictureTaps extends StatelessWidget {
  const PictureTaps({super.key, required this.box, this.film = false, required this.child});
  final ZoomBoxState? Function() box; // the picture on screen, once it is there
  final bool film; // a film is on screen: its taps are its own
  final Widget child;

  @override
  Widget build(BuildContext context) => QuickTaps(
        onTap: film ? null : () => MediaFrame.of(context)?.toggle(),
        onDoubleTap: film
            ? null
            : (at) {
                box()?.doubleTap(at);
                MediaFrame.of(context)?.show(false); // the first tap may have brought the bars: zooming is for the picture
              },
        child: child,
      );
}

/// A picture to pinch, and to zoom into with a double tap (PictureTaps). Says when it is zoomed: a finger
/// then moves the picture, not the page.
class ZoomBox extends StatefulWidget {
  const ZoomBox({super.key, required this.child, required this.onZoom});
  final Widget child;
  final void Function(bool) onZoom;
  @override
  State<ZoomBox> createState() => ZoomBoxState();
}

class ZoomBoxState extends State<ZoomBox> {
  static const doubleTapScale = 2.5;
  final view = TransformationController();
  bool zoomed = false;

  @override
  void initState() {
    super.initState();
    view.addListener(_changed);
  }

  @override
  void dispose() {
    view.dispose();
    super.dispose();
  }

  void _changed() {
    final now = view.value.getMaxScaleOnAxis() > 1.01;
    if (now == zoomed) return;
    zoomed = now;
    widget.onZoom(now);
  }

  void doubleTap(Offset at) {
    const s = doubleTapScale;
    view.value = zoomed ? Matrix4.identity() : (Matrix4.diagonal3Values(s, s, 1)..setTranslationRaw(-at.dx * (s - 1), -at.dy * (s - 1), 0));
  }

  @override
  Widget build(BuildContext context) => InteractiveViewer(transformationController: view, maxScale: 6, child: widget.child);
}

class _ZoomImage extends StatefulWidget {
  const _ZoomImage({super.key, required this.box, required this.api, required this.node, required this.onZoom, this.turns = 0});
  final GlobalKey<ZoomBoxState> box;
  final Api api;
  final Node node;
  final int turns;
  final void Function(bool) onZoom;

  /// As large as a picture is until it is zoomed: a phone's screen shows no more.
  static const whole = 2048;

  /// What a page shows first, fetched before one gets there: the copy kept here, or the server's.
  static ImageProvider first(Api api, Node node) {
    final kept = Offline.instance.fileOf(node);
    return kept == null ? thumbnailOf(api, node, whole) : pictureFile(kept, whole);
  }

  @override
  State<_ZoomImage> createState() => _ZoomImageState();
}

class _ZoomImageState extends State<_ZoomImage> {
  // Bounds the memory of a very large photo, zoomed.
  static const largest = 4096;
  late final bool moves = widget.node.mime == 'image/gif';
  // The server's 2048 is there before anyone looks, so at home too it comes first. The original only once it
  // matters, and for what moves or is not a photo.
  late bool sharp = moves || widget.node.mime == 'image/svg+xml';
  late final kept = Offline.instance.fileOf(widget.node);
  File? phone; // the phone's own copy, when this is one of its photos
  late bool looked = kept != null || moves; // the phone was asked for its copy

  @override
  void initState() {
    super.initState();
    if (kept == null && !moves) {
      PhoneCopies.instance.fileOf(widget.node).then((f) {
        if (mounted) {
          setState(() {
            phone = f;
            looked = true;
          });
        }
      });
    }
  }

  void _zoomed(bool now) {
    if (now && !sharp) setState(() => sharp = true); // the picture so far is 2048 pixels: the original, once it matters
    widget.onZoom(now);
  }

  static const _broken = Center(child: Icon(LucideIcons.imageOff, color: Colors.white54, size: 56));

  // A layer that is nothing until it can be shown whole: the ones below stay meanwhile.
  Widget _over(ImageProvider image, {Widget until = const SizedBox()}) =>
      Image(image: image, fit: BoxFit.contain, gaplessPlayback: true, frameBuilder: (_, child, frame, sync) => sync || frame != null ? child : until, errorBuilder: (_, _, _) => until);

  @override
  Widget build(BuildContext context) {
    final api = widget.api, node = widget.node, own = kept ?? phone;
    // The phone's own copy while the server's is not there, or never will be (no connection, a photo too
    // big for its preview). With the server's on screen it would show nothing new until one zooms.
    Widget meanwhile() => phone == null ? const SizedBox() : _over(pictureFile(phone!, _ZoomImage.whole));
    return ZoomBox(
      key: widget.box,
      onZoom: _zoomed,
      // At once, never black: what the grid has, then the big one over it, with no fade between
      // them (other photo apps do the same). On a phone the grid's size is already most of the picture.
      child: RotatedBox(
        quarterTurns: widget.turns,
        child: SizedBox.expand(
          child: Stack(fit: StackFit.expand, children: [
            // A kept copy is the whole picture, here, with or without a connection.
            if (kept case final file?)
              Image(
                image: pictureFile(file, moves ? largest : _ZoomImage.whole),
                fit: BoxFit.contain,
                gaplessPlayback: true,
                frameBuilder: (_, child, frame, sync) => sync || frame != null ? child : wholePicture(api, node, gridPixels),
                errorBuilder: (_, _, _) => _broken,
              )
            else ...[
              wholePicture(api, node, gridPixels),
              Image(
                image: thumbnailOf(api, node, _ZoomImage.whole),
                fit: BoxFit.contain,
                gaplessPlayback: true,
                // Broken only once there is nothing else to show: a photo too big for the server's preview
                // is often on this phone, and that copy is still being looked for.
                errorBuilder: (_, _, _) => looked && phone == null ? _broken : meanwhile(),
                frameBuilder: (_, child, frame, sync) => sync || frame != null ? child : meanwhile(),
              ),
            ],
            // The original: the one on this phone, without the network, or the server's.
            if (sharp && !(moves && kept != null))
              _over(own != null ? pictureFile(own, largest) : ResizeImage(NetworkImage(api.contentUrl(node), headers: api.auth), width: largest)),
          ]),
        ),
      ),
    );
  }
}
