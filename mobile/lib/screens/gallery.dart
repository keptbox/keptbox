import 'dart:async';
import 'dart:io';
import 'dart:math' as math;

import 'package:flutter/foundation.dart' show ValueListenable;
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:video_player/video_player.dart';

import '../api.dart';
import '../audio.dart' show FilmSound, Music;
import '../i18n.dart';
import '../keep_awake.dart';
import '../local_copy.dart';
import '../locked.dart' show LockedFolder;
import '../motion.dart';
import '../offline.dart';
import '../phone_media.dart' show PhoneLibrary, PhonePhoto, PhoneThumb, PhotoBadge;
import '../ui/widgets.dart';
import '../ui/theme.dart';
import 'edit_photo.dart';
import 'file_sheet.dart' show showDetails;
import 'files.dart' show OnPhoneMark;
import 'shell.dart' show Notice, guard, say;
import 'viewer.dart' show PhoneActions, PhonePhotoBar, LockedBar, LockedVideoMenu, SealedView, SealedBar, vaultPip, vaultAway, PhoneFileMenu, VideoPage, lockedAway, lockedPip, videoView, videoOptions, videoInOrder, videoRepeat, NameTitle, MoreFileActions, ViewerBar;

/// What pictures and films share: black, bars that go away, and the phone's own bars with them. The
/// bars lie over the content, and the content has the whole screen from the start, so that a tap only
/// takes the bars away: nothing moves or is placed again.
class MediaFrame extends StatefulWidget {
  const MediaFrame({super.key, required this.bar, required this.child, this.bottom, this.background = Colors.black, this.onShown});
  final VoidCallback? onShown; // the bars are back
  final PreferredSizeWidget bar;
  final Widget? bottom;
  final Color background;
  final Widget child;
  static const bottomHeight = 56.0;
  static const idleTime = Duration(seconds: 3);
  static bool? barsShown(BuildContext context) => context.dependOnInheritedWidgetOfExactType<_MediaBars>()?.shown;
  static MediaFrameState? of(BuildContext context) => context.findAncestorStateOfType<MediaFrameState>();
  @override
  State<MediaFrame> createState() => MediaFrameState();
}

class MediaFrameState extends State<MediaFrame> {
  static const fade = Duration(milliseconds: 100);
  bool shown = true, turned = false;
  bool _reader = false;
  bool _current = true;
  Timer? _idle;
  Object? _film; // the one on screen, and whether it plays
  bool Function() _plays = () => false;
  final _pointers = <int>{};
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
    PopupWatch.covered.addListener(_rest);
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _current = ModalRoute.isCurrentOf(context) ?? true;
    _route = ModalRoute.of(context);
    _reader = MediaQuery.accessibleNavigationOf(context);
    _rest();
  }

  /// A film is on screen, or with no [plays] it no longer is. While it plays the bars go when nobody touches them; over
  /// a photo they stay until a tap (the owner, 2026-12-22).
  void film(Object film, bool Function()? plays) {
    if (plays == null && !identical(_film, film)) return; // another one has come since
    _film = plays == null ? null : film;
    _plays = plays ?? () => false;
    _rest();
  }

  void _rest() {
    _idle?.cancel();
    if (_reader) return; // someone who hears the buttons read out needs them to stay
    if (_film != null && shown && _current && _pointers.isEmpty && PopupWatch.covered.value == 0) {
      _idle = Timer(MediaFrame.idleTime, () {
        if (_plays()) show(false);
      });
    }
  }

  void _down(PointerDownEvent event) {
    _pointers.add(event.pointer);
    _rest();
  }

  void _up(PointerEvent event) {
    _pointers.remove(event.pointer);
    _rest();
  }

  void show(bool on) {
    if (!mounted) return;
    if (on != shown) {
      setState(() => shown = on);
      if (on) widget.onShown?.call();
      _phoneBars(on);
    }
    _rest();
  }

  void toggle() => show(!shown);

  final _pulled = ValueNotifier(0.0);
  ModalRoute<Object?>? _route;

  /// The picture is on its way out under a finger, [far] from 0 to 1: the black and the bars go, and what is behind is
  /// drawn, only for as long as it shows.
  void pull(double far) {
    if ((far > 0) != (_pulled.value > 0) && (_route?.isCurrent ?? false)) _route!.overlayEntries.first.opaque = far == 0 && _route!.opaque;
    _pulled.value = far;
  }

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
    _idle?.cancel();
    _pulled.dispose();
    PopupWatch.covered.removeListener(_rest);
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
          child: Listener(
            onPointerDown: _down,
            onPointerUp: _up,
            onPointerCancel: _up,
            child: ValueListenableBuilder(
              valueListenable: _pulled,
              builder: (_, far, _) => Scaffold(
              backgroundColor: widget.background.withValues(alpha: 1 - far),
              extendBodyBehindAppBar: true,
              appBar: PreferredSize(
                preferredSize: widget.bar.preferredSize,
                child: IgnorePointer(
                  ignoring: !shown,
                  child: _bar(widget.bar, far),
                ),
              ),
              body: Stack(fit: StackFit.expand, children: [
                _MediaBars(shown: shown, child: widget.child),
                if (widget.bottom case final bottom?)
                  Positioned(
                    left: 0,
                    right: 0,
                    bottom: 0,
                    child: IgnorePointer(
                      ignoring: !shown,
                      child: _bar(bottom, far),
                    ),
                  ),
              ]),
            ),
            ),
          ),
        ),
      );

  Widget _bar(Widget bar, double far) => AnimatedOpacity(opacity: shown ? math.max(0, 1 - far * 4) : 0, duration: fade, child: bar);
}

class _MediaBars extends InheritedWidget {
  const _MediaBars({required this.shown, required super.child});
  final bool shown;
  @override
  bool updateShouldNotify(_MediaBars oldWidget) => shown != oldWidget.shown;
}

class MediaDate extends StatelessWidget {
  const MediaDate(this.date, {super.key});
  final DateTime date;

  @override
  Widget build(BuildContext context) {
    final local = MaterialLocalizations.of(context);
    return Text('${local.formatDecimal(date.day)} ${local.formatMonthYear(date)}',
      maxLines: 1, overflow: TextOverflow.ellipsis, style: const TextStyle(color: Colors.white70, fontSize: 12));
  }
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

/// What one swipes between.
bool inViewer(Node n) => n is PhonePhoto || hasPicture(n) || kindOf(n) == Kind.video;

class ImageScreen extends StatefulWidget {
  const ImageScreen({super.key, required this.api, required this.images, this.start = 0, this.onChanged, this.following, this.phone, this.sealed});
  final Api api;
  final List<Node> images;
  final int start;
  final VoidCallback? onChanged;

  /// For the photos of this phone among them (the owner, 2026-12-22: a swipe goes through all, wherever they are).
  final PhoneActions? phone;

  /// For the photos of the vault, which are all of them then: nothing is asked of the server about one.
  final SealedView? sealed;

  /// The list it was opened from, while it is still arriving: the count and the swiping follow it, so
  /// that a photo opened early and one opened later say the same.
  final ValueListenable<List<Node>>? following;

  /// How long a photo of the slideshow stays.
  static const slideTime = Duration(seconds: 4);

  /// How long a photo is on screen before it is asked whether a film is in it: not for each one swiped past.
  static const lookTime = Duration(milliseconds: 350);
  @override
  State<ImageScreen> createState() => _ImageScreenState();
}

class _ImageScreenState extends State<ImageScreen> {
  late final pages = PageController(initialPage: widget.start);
  late int index = widget.start;
  late List<Node> images = widget.images;
  bool zoomed = false;
  final _boxes = <String, GlobalKey<ZoomBoxState>>{}; // the pictures, for a double tap
  final turns = <String, int>{}; // quarter turns of a picture, in the view only: the file is left as it is
  final startAt = <String, Duration>{}; // where a film begins, its sound having come there while away (K1750)

  Future<File?> _copyOf(Node n) => widget.sealed != null ? widget.sealed!.file(n) : n is PhonePhoto ? PhoneLibrary.instance.file(n) : localCopy(n);

  bool _handed = false; // the next films' sound is the music player's while the app is away

  // Leaving with the screen-off choice: the film plays on as it is, with its controls in the notification (K1750).
  // One of the vault has no name there, which anyone may read, and no next.
  void _away(Node n, VideoPlayerController film) => Music.instance.follow(widget.sealed != null ? FilmSound(Node('vault', t('Vault'), false, 0, n.mime, 0, 0), film) : FilmSound(n, film, next: () => _awayNext(n)));

  // The next film while nothing is drawn, the screen off or not: its sound, from the music player.
  Future<void> _awayNext(Node n, {bool ended = false}) async {
    final m = Music.instance, was = m.film;
    final next = widget.sealed == null && (videoInOrder.value || !ended) ? nextVideo(images, images.indexWhere((x) => x.id == n.id)) : null;
    if (next == null) {
      if (ended) m.unfollow(); // it is over, and so is the notification
      return;
    }
    final queue = videoQueue(images, images.indexWhere((x) => x.id == n.id), inOrder: true), first = images[next];
    final local = <String, Uri>{};
    for (final q in queue) {
      if (await _copyOf(q) case final f?) local[q.id] = Uri.file(f.path);
    }
    queue.removeWhere((q) => q is PhonePhoto && !local.containsKey(q.id)); // gone since: the server has no such film
    if (m.film != was || was == null) return; // back in the app meanwhile
    _handed = true;
    unawaited(was.video.pause());
    await m.play(widget.api, queue, first, local: local, film: true, repeat: videoRepeat.value, onlyHere: {for (final q in queue) if (q is PhonePhoto) q.id});
  }

  // Back: a film that played on has its buttons here again, and nothing is heard of it. Where the music player had
  // come to another, it stops, and that film goes on here, paused if it was paused from the notification.
  Future<(Duration, bool)?> _back() async {
    final m = Music.instance;
    if (!_handed) {
      m.unfollow();
      return null;
    }
    _handed = false;
    if (node.locked) await LockedFolder.current?.passed(); // its sound was paused as the folder closed
    final now = m.current, at = m.player.position, playing = m.playing;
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

  // The slideshow: a photo has its time, a film goes to its end, and after the last comes the first. The bars back,
  // by a tap or anything else, end it.
  bool slides = false, _gone = false;
  Timer? _slide;

  void _slideshow(BuildContext inside) {
    setState(() => slides = true);
    KeepAwake.hold(this, true);
    MediaFrame.of(inside)?.show(false);
    _timeSlide();
  }

  void _endSlides() {
    if (!slides) return;
    slides = false;
    if (!_gone) setState(() {});
    _slide?.cancel();
    KeepAwake.hold(this, false);
  }

  void _timeSlide() {
    _slide?.cancel();
    if (slides && !zoomed && kindOf(node) != Kind.video) _slide = Timer(ImageScreen.slideTime, _nextSlide);
  }

  void _nextSlide() {
    if (!slides || !pages.hasClients) return;
    if (images.length < 2) return _endSlides();
    if (index + 1 < images.length) {
      pages.animateToPage(index + 1, duration: const Duration(milliseconds: 320), curve: Curves.easeOutCubic);
    } else {
      pages.jumpToPage(0);
    }
  }

  // The film in a motion photo (ADR 0066): what opens it, or null for a photo that is only a photo.
  final _films = <(String, int), Future<(VideoPlayerController, File?)> Function()?>{};
  Timer? _look;
  bool moving = false, held = false; // the film plays over its picture; under a finger, until it lifts

  void _lookForFilm() {
    unawaited(_lookForServed());
    _look?.cancel();
    final n = node;
    if (_films.containsKey((n.id, n.rev)) || !const ['image/jpeg', 'image/heic', 'image/heif'].contains(n.mime)) return;
    _look = Timer(ImageScreen.lookTime, () async {
      Future<(VideoPlayerController, File?)> Function()? film;
      try {
        final here = await _copyOf(n).then<File?>((f) => f, onError: (_) => null); // Android would not say: the server knows too
        if (here != null) {
          if (await findMotion(here) case final found?) {
            film = () async {
              final out = await takeMotion(here, found, into: widget.sealed?.temp);
              return (VideoPlayerController.file(out, videoPlayerOptions: videoOptions()), out);
            };
          }
        } else if (n is! PhonePhoto && widget.sealed == null && await widget.api.hasMotion(n)) {
          film = () async => (VideoPlayerController.networkUrl(Uri.parse(widget.api.motionUrl(n)), httpHeaders: widget.api.auth, videoPlayerOptions: videoOptions()), null);
        }
      } on Object {
        return; // not known: asked again the next time it is on screen
      }
      if (mounted) setState(() => _films[(n.id, n.rev)] = film);
    });
  }

  Future<(VideoPlayerController, File?)> Function()? get _film => _films[(node.id, node.rev)];
  void _move(bool on) {
    if (mounted && on != moving) setState(() => moving = on);
  }

  bool saving = false;

  // The photo as it is now, in the place of the one before.
  Future<void> _replaced(Node before, Node now) async {
    now
      ..sharedBy = before.sharedBy
      ..ofOthers = before.ofOthers
      ..ownershipUnknown = before.ownershipUnknown;
    // Its new picture is there before the old one goes, which would lie on its side meanwhile.
    await precacheImage(_ZoomImage.first(widget.api, now), context, onError: (_, _) {}).timeout(const Duration(seconds: 5), onTimeout: () {});
    if (!mounted) return;
    setState(() {
      turns.removeWhere((id, _) => (_served[id]?.id ?? id) == now.id);
      images = [for (final x in images) (_served[x.id]?.id ?? x.id) == now.id ? now : x];
      zoomed = false;
    });
    widget.onChanged?.call();
  }

  Future<void> _edited(Node before, Node now) async {
    await _replaced(before, now);
    // On a disk of its own nothing keeps versions: what is replaced goes to that disk's trash (ADR 0044).
    final was = await widget.api.versions(now.id).then((v) => v.firstOrNull, onError: (_) => null);
    if (!mounted) return;
    if (was == null) return say(context, t('Saved. The photo as it was is in the trash.'), kind: Notice.success);
    say(context, t('Saved. The photo as it was is among its versions.'), kind: Notice.success, action: t('Undo'), onAction: () => guard(context, () async {
          final back = await widget.api.restoreVersion(now, was.id);
          if (mounted) await _replaced(now, back);
        }));
  }

  Future<void> _edit() async {
    final n = _file;
    final now = await Navigator.push(context, MaterialPageRoute<Node>(builder: (_) => EditPhotoScreen(api: widget.api, node: n, picture: thumbnailOf(widget.api, n, _ZoomImage.whole), turns: turns[node.id] ?? 0)));
    if (now != null && mounted) await _edited(n, now);
  }

  Future<void> _saveTurned() async {
    final n = _file, turned = turns[node.id] ?? 0;
    if (saving) return;
    setState(() => saving = true);
    Node? now;
    await guard(context, () async => now = await widget.api.editPhoto(n, turns: turned));
    if (now case final now? when mounted) await _edited(n, now);
    if (mounted) setState(() => saving = false);
  }

  void _zoom(bool now) {
    setState(() => zoomed = now);
    _timeSlide();
  }

  // A film ended: with in order, the next film of the list.
  void _ended() {
    if (slides) return _nextSlide();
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
    _lookForFilm();
  }

  @override
  void dispose() {
    _look?.cancel();
    _gone = true;
    _endSlides();
    widget.following?.removeListener(_grew);
    pages.dispose();
    super.dispose();
  }

  // More of the list arrived: the same photo stays on screen, at its place in the whole.
  void _grew() {
    final list = widget.following!.value;
    gone.retainAll({for (final x in list) x.id}); // a list without it: should Undo bring it back, it is shown again
    final now = [for (final x in list) if (!gone.contains(x.id) && (widget.sealed != null || inViewer(x))) x];
    // The phone's photo and the server's copy of it are one: found to be so, or sent, while one looks at it.
    final tile = widget.phone?.tile ?? (n) => n.id;
    final here = tile(node), at = now.indexWhere((x) => tile(x) == here);
    if (at < 0 || !mounted) return;
    if (now[at].id != node.id) now[at] = node; // the one on screen stays as it is: a film would begin again
    setState(() {
      images = now;
      index = at;
    });
    unawaited(_lookForServed()); // it may be backed up by now
    if (pages.hasClients && pages.page?.round() != at) pages.jumpToPage(at);
  }

  void _preload() {
    if (widget.sealed case final sealed?) {
      // Each has to be fetched and opened whole: the one on either side, and no film.
      for (final i in [index + 1, index - 1]) {
        if (i < 0 || i >= images.length || kindOf(images[i]) == Kind.video) continue;
        sealed.file(images[i]).then((file) {
          if (file != null && mounted) precacheImage(pictureFile(file, _ZoomImage.whole), context, onError: (_, _) {});
        });
      }
      return;
    }
    for (final i in [index + 1, index - 1, index + 2, index - 2]) {
      if (i < 0 || i >= images.length) continue;
      if (images[i] case final PhonePhoto photo) {
        if (photo.video) continue;
        PhoneLibrary.instance.file(photo).then((file) {
          if (file != null && mounted) precacheImage(pictureFile(file, _ZoomImage.whole), context, onError: (_, _) {});
        });
        continue;
      }
      if (!images[i].isImage) continue;
      precacheImage(_ZoomImage.first(widget.api, images[i]), context, onError: (_, _) {}); // the page shows its own error
    }
  }

  Node get node => images[index];
  Node get _file => _served[node.id] ?? node; // what is changed: the server's, for a photo of the phone that is backed up

  // The phone's photo on the screen, when it is backed up, has all that can be done with the server's: its bar is that
  // one's. It stood there with three buttons, one of them "Backed up" and dead (the owner, 2026-12-23). The picture
  // stays the phone's, at once and whole.
  final _served = <String, Node>{}, _asked = <String>{};

  Future<void> _lookForServed() async {
    final photo = node, phone = widget.phone;
    if (photo is! PhonePhoto || phone?.served == null || _served.containsKey(photo.id)) return;
    if (phone!.badge(photo) != PhotoBadge.backedUp || !_asked.add(photo.id)) return;
    final there = await phone.served!(photo);
    _asked.remove(photo.id);
    if (mounted) setState(() => there == null ? null : _served[photo.id] = there); // drawn again either way: it may be gone
  }

  // Deleted from the phone alone: from now on the picture is the server's, as there is no other.
  void _leftPhone(Node photo, Node there) {
    if (mounted) setState(() => images = [for (final x in images) x.id == photo.id ? there : x]);
  }

  final gone = <String>{}; // moved to the trash from here, until the list behind knows

  // Moved to the trash: on to the next one, or the one before the last, as the site does. What it answers brings the
  // photo back to its place and to the screen, unless one has gone on since.
  VoidCallback _trashed(Node n) {
    final at = images.indexWhere((x) => x.id == n.id);
    if (at < 0) return () {};
    if (images.length == 1) {
      Navigator.pop(context);
      return () {};
    }
    gone.add(n.id);
    final left = [for (final x in images) if (x.id != n.id) x];
    final to = math.min(at < index ? index - 1 : index, left.length - 1);
    _show(left, to);
    final next = node.id;
    return () {
      if (!mounted || !gone.remove(n.id) || images.any((x) => x.id == n.id)) return;
      final back = [...images]..insert(math.min(at, images.length), n), here = node.id == next ? n.id : node.id;
      _show(back, back.indexWhere((x) => x.id == here));
    };
  }

  void _show(List<Node> list, int at) {
    setState(() {
      images = list;
      index = at;
      zoomed = moving = false;
    });
    if (pages.hasClients && pages.page?.round() != at) pages.jumpToPage(at);
    _preload();
    _lookForFilm();
  }

  // What there is to know of the photo on the screen.
  void _details() => widget.sealed != null ? widget.sealed!.details(node) : showDetails(context, node, api: widget.api);

  bool get _editable => widget.sealed == null && canEdit(_file);

  void _turn() => setState(() => turns[node.id] = ((turns[node.id] ?? 0) + 1) % 4);

  @override
  Widget build(BuildContext context) {
    final node = this.node, mine = node is PhonePhoto ? node : null, served = _served[node.id], sealed = widget.sealed;
    return MediaFrame(
      onShown: _endSlides,
      bar: AppBar(
        // The count under the name, where it has the width it needs, also at 100 000.
        title: Column(crossAxisAlignment: CrossAxisAlignment.start, mainAxisSize: MainAxisSize.min, children: [
          if (node.locked || mine != null || sealed != null) FileName(node.name, style: const TextStyle(color: Colors.white)) else NameTitle(key: ValueKey(node.id), api: widget.api, node: node, style: const TextStyle(color: Colors.white)),
          Row(mainAxisSize: MainAxisSize.min, children: [
            Flexible(child: MediaDate(node.when)),
            if (images.length > 1) ...[
              const SizedBox(width: 8),
              Text('${index + 1} / ${images.length}', style: const TextStyle(color: Colors.white60, fontSize: 12, fontFeatures: [FontFeature.tabularFigures()])),
            ],
          ]),
        ]),
        backgroundColor: Colors.black54,
        foregroundColor: Colors.white,
        leading: IconButton(icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.pop(context)),
        titleSpacing: 0,
        titleTextStyle: const TextStyle(fontFamily: 'Instrument Sans', fontSize: 15, fontWeight: FontWeight.w500, color: Colors.white),
        // A big one takes a while to come and be opened, to be shared.
        bottom: sealed == null
            ? null
            : PreferredSize(
                preferredSize: const Size.fromHeight(2),
                child: ValueListenableBuilder(valueListenable: sealed.work, builder: (_, w, _) => w.$1 ? LinearProgressIndicator(value: w.$2, minHeight: 2) : const SizedBox(height: 2)),
              ),
        actions: [
          if (mine == null && sealed == null) OnPhoneMark(node: node, boxed: true, copyOnly: true),
          IconButton(tooltip: t('Details'), icon: const Icon(LucideIcons.info, size: 21), onPressed: _details),
          if (sealed != null)
            Builder(builder: (c) => LockedVideoMenu(pip: vaultPip, away: vaultAway, film: kindOf(node) == Kind.video, onSlides: images.length > 1 ? () => _slideshow(c) : null))
          else if (mine != null && served == null)
            Builder(builder: (c) => PhoneFileMenu(
              video: mine.video,
              onSlides: widget.phone != null && images.length > 1 ? () => _slideshow(c) : null,
              onLock: widget.phone == null ? null : () async {
                if (await widget.phone!.lock(mine) && mounted) _trashed(mine);
              },
            ))
          else if (!node.locked)
            Builder(builder: (c) => MoreFileActions(api: widget.api, node: served ?? node, color: Colors.white, onSlides: images.length > 1 ? () => _slideshow(c) : null, onEdit: canEdit(served ?? node) ? _edit : null))
          else if (kindOf(node) == Kind.video)
            const LockedVideoMenu(),
        ],
      ),
      // A picture or a film turns and goes to the trash from the bar below. Keep offline is in the menu at
      // the top, Share in the one below.
      bottom: _withPills(sealed != null
          ? SealedBar(node: node, view: sealed, onRotate: _turn, onGone: () {
              if (mounted) _trashed(node);
            })
          : served != null
          ? ViewerBar(key: ValueKey(served.id), api: widget.api, node: served, dark: true, changed: widget.onChanged, onRotate: _turn, onTrashed: () => _trashed(node), onReplaced: (now) => _replaced(served, now), onLeftPhone: () => _leftPhone(node, served))
          : mine != null
          ? widget.phone == null ? null : PhonePhotoBar(key: ValueKey(mine.id), photo: mine, actions: widget.phone!, onGone: () => _trashed(mine))
          : node.locked
          ? LockedBar(api: widget.api, node: node, onRotate: _turn, onGone: () {
              widget.onChanged?.call();
              if (mounted) _trashed(node);
            })
          : ViewerBar(api: widget.api, node: node, dark: true, changed: widget.onChanged, onRotate: _turn, onTrashed: () => _trashed(node), onReplaced: (now) => _replaced(node, now))),
      // A film's taps are its own (VideoPage): its buttons come and go with them.
      child: PictureTaps(
        box: () => _boxes[this.node.id]?.currentState,
        film: kindOf(node) == Kind.video,
        still: () => held, // the finger that held the photo to see it move is no tap
        // Held, a motion photo moves until the finger lifts. Only there: elsewhere a finger that rests may still swipe.
        child: GestureDetector(
          onLongPressStart: _film == null || moving ? null : (_) {
            held = true;
            _move(true);
          },
          onLongPressEnd: !held ? null : (_) {
            held = false;
            _move(false);
          },
          child: PicturePages(
          controller: pages,
          zoomed: zoomed,
          count: images.length,
          onPull: (c, far) => MediaFrame.of(c)?.pull(far),
          onUp: () {
            _endSlides();
            _details();
          },
          onPage: (i) {
            setState(() {
              index = i;
              zoomed = moving = held = false;
            });
            _timeSlide();
            _preload();
            _lookForFilm();
          },
          builder: (_, i) {
            final n = images[i];
            if (sealed != null && kindOf(n) == Kind.video) {
              return RotatedBox(quarterTurns: turns[n.id] ?? 0, child: VideoPage(key: ValueKey(n.id), active: i == index, pip: vaultPip, away: vaultAway, onPlays: sealed.plays, onZoom: _zoom, onAway: (film) => _away(n, film), onAwayEnded: () => _awayNext(n, ended: true), onBack: _back, onEnded: _ended, slides: slides, place: n.id, open: () => sealed.film(n)));
            }
            if (kindOf(n) == Kind.video) {
              // The phone's copy when it has one: no network spent, and it plays without a connection.
              // Turned as a picture is, in the view only.
              return RotatedBox(quarterTurns: turns[n.id] ?? 0, child: VideoPage(key: ValueKey(n.id), active: i == index, pip: n.locked ? lockedPip : null, away: n.locked ? lockedAway : null, mayGoOn: n.locked ? LockedFolder.current?.passed : null, onPlays: n.locked ? LockedFolder.current?.plays : null, onZoom: _zoom, onAway: (film) => _away(n, film), onAwayEnded: () => _awayNext(n, ended: true), onBack: _back, onEnded: _ended, slides: slides, startAt: startAt[n.id], place: n.id, open: () async {
                final here = await _copyOf(n);
                if (here ?? (n is PhonePhoto ? File('') : null) case final f?) return VideoPlayerController.file(f, videoPlayerOptions: videoOptions(), viewType: await videoView(path: f.path));
                return VideoPlayerController.networkUrl(Uri.parse(widget.api.contentUrl(n)), httpHeaders: widget.api.auth, videoPlayerOptions: videoOptions(), viewType: await videoView(url: widget.api.contentUrl(n), headers: widget.api.auth, pictured: n.thumbhash != null));
              }));
            }
            final film = moving && i == index && _film != null ? MotionFilm(open: _film!, onEnded: () => _move(false)) : null;
            if (sealed != null) return _HereImage(key: ValueKey(n.id), box: _boxes.putIfAbsent(n.id, GlobalKey.new), node: n, file: sealed.file, small: _SealedSmall(node: n, view: sealed), turns: turns[n.id] ?? 0, onZoom: _zoom, film: film);
            if (n is PhonePhoto) return _HereImage(key: ValueKey(n.id), box: _boxes.putIfAbsent(n.id, GlobalKey.new), node: n, file: (_) => PhoneLibrary.instance.file(n), small: PhoneThumb(n.asset, n.video, whole: true), turns: turns[n.id] ?? 0, onZoom: _zoom, film: film);
            // Edited, it is another picture: begun anew.
            return _ZoomImage(key: ValueKey((n.id, n.rev)), box: _boxes.putIfAbsent(n.id, GlobalKey.new), api: widget.api, node: n, turns: turns[n.id] ?? 0, onZoom: _zoom, film: film);
          },
        ),
        ),
      ),
    );
  }

  // What this photo offers besides, over the bar: its film, and to keep it as it was turned.
  Widget? _withPills(Widget? bar) {
    final turned = (turns[node.id] ?? 0) != 0 && _editable;
    final pills = [
      if (_film != null) _Pill(icon: moving ? LucideIcons.square : LucideIcons.circlePlay, label: t(moving ? 'Stop' : 'Motion photo'), onTap: () => _move(!moving)),
      if (turned) _Pill(icon: LucideIcons.check, label: t('Save'), busy: saving, onTap: _saveTurned),
      if (turned) _Pill(icon: LucideIcons.crop, label: t('Crop'), onTap: saving ? null : _edit),
    ];
    if (pills.isEmpty) return bar;
    return Column(mainAxisSize: MainAxisSize.min, children: [
      Padding(padding: const EdgeInsets.fromLTRB(12, 0, 12, 12), child: Wrap(spacing: 8, runSpacing: 8, alignment: WrapAlignment.center, children: pills)),
      if (bar != null) bar else SizedBox(height: MediaQuery.viewPaddingOf(context).bottom),
    ]);
  }
}

class _Pill extends StatelessWidget {
  const _Pill({required this.icon, required this.label, required this.onTap, this.busy = false});
  final IconData icon;
  final String label;
  final VoidCallback? onTap;
  final bool busy;
  @override
  Widget build(BuildContext context) => TextButton.icon(
        onPressed: busy ? null : onTap,
        style: TextButton.styleFrom(backgroundColor: const Color(0xB3202020), foregroundColor: Colors.white, disabledForegroundColor: Colors.white60, shape: const StadiumBorder(), padding: const EdgeInsets.symmetric(horizontal: 16)),
        icon: busy ? const SizedBox.square(dimension: 16, child: CircularProgressIndicator(strokeWidth: 2, color: Colors.white)) : Icon(icon, size: 17),
        label: Text(label),
      );
}

/// The film of a motion photo, once, over its picture: which stays until the film has something to show, and is there
/// again as it goes.
class MotionFilm extends StatefulWidget {
  const MotionFilm({super.key, required this.open, required this.onEnded});
  final Future<(VideoPlayerController, File?)> Function() open; // and the file made for it, gone afterwards
  final VoidCallback onEnded;
  @override
  State<MotionFilm> createState() => _MotionFilmState();
}

class _MotionFilmState extends State<MotionFilm> {
  VideoPlayerController? film;
  File? made;
  bool ready = false, ended = false;

  @override
  void initState() {
    super.initState();
    unawaited(_play());
  }

  Future<void> _play() async {
    try {
      final (film, made) = await widget.open();
      this.film = film;
      this.made = made;
      if (!mounted) return _close();
      await film.initialize();
      if (!mounted) return; // dispose closed it
      film.addListener(_watch);
      setState(() => ready = true);
      await film.play();
    } on Object {
      if (!mounted) return;
      say(context, t('This video cannot be played here'), kind: Notice.error);
      _end();
    }
  }

  void _watch() {
    if (film!.value.isCompleted || film!.value.hasError) _end();
  }

  void _end() {
    if (ended) return;
    ended = true;
    widget.onEnded();
  }

  void _close() {
    film?.removeListener(_watch);
    final made = this.made;
    unawaited((film?.dispose() ?? Future.value()).catchError((_) {}).whenComplete(() => made?.delete().then<void>((_) {}, onError: (_) {})));
  }

  @override
  void dispose() {
    _close();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => !ready
      ? const SizedBox()
      : Center(child: AspectRatio(aspectRatio: film!.value.aspectRatio, child: VideoPlayer(film!)));
}

/// The taps on the pictures one swipes between: one takes the bars away or brings them back, at once, two
/// zoom there and back. Around the pages, so that a tap counts also while a page still settles.
class PictureTaps extends StatelessWidget {
  const PictureTaps({super.key, required this.box, this.film = false, this.still, required this.child});
  final bool Function()? still; // no tap counts now
  final ZoomBoxState? Function() box; // the picture on screen, once it is there
  final bool film; // a film is on screen: its taps are its own
  final Widget child;

  @override
  Widget build(BuildContext context) => QuickTaps(
        onTap: film
            ? null
            : () {
                if (!(still?.call() ?? false)) MediaFrame.of(context)?.toggle();
              },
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
    final now = Pinch.zoomed(view);
    if (now == zoomed) return;
    zoomed = now;
    widget.onZoom(now);
  }

  void doubleTap(Offset at) {
    const s = doubleTapScale;
    view.value = zoomed ? Matrix4.identity() : (Matrix4.diagonal3Values(s, s, 1)..setTranslationRaw(-at.dx * (s - 1), -at.dy * (s - 1), 0));
  }

  @override
  Widget build(BuildContext context) => Pinch(view: view, child: widget.child);
}

class _ZoomImage extends StatefulWidget {
  const _ZoomImage({super.key, required this.box, required this.api, required this.node, required this.onZoom, this.turns = 0, this.film});
  final Widget? film; // of a motion photo, while it plays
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
    if (kept == null && (!moves || Offline.instance.hasCopy(widget.node))) {
      localCopy(widget.node).then((f) {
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
            ?widget.film,
          ]),
        ),
      ),
    );
  }
}

/// A photo whose file is here, in the viewer, this phone's or one opened from the vault: its small picture at once, then
/// itself, and all of it once zoomed.
class _HereImage extends StatefulWidget {
  const _HereImage({super.key, required this.box, required this.node, required this.file, required this.small, required this.onZoom, this.turns = 0, this.film});
  final int turns;
  final Widget? film;
  final GlobalKey<ZoomBoxState> box;
  final Node node;
  final Future<File?> Function(Node) file;
  final Widget small;
  final void Function(bool) onZoom;
  @override
  State<_HereImage> createState() => _HereImageState();
}

class _HereImageState extends State<_HereImage> {
  File? file;
  bool looked = false;
  late bool sharp = widget.node.mime == 'image/gif';

  @override
  void initState() {
    super.initState();
    widget.file(widget.node).then((found) {
      if (!mounted) return;
      setState(() {
        file = found;
        looked = true;
      });
    });
  }

  @override
  Widget build(BuildContext context) => ZoomBox(
        key: widget.box,
        onZoom: (now) {
          if (now && !sharp) setState(() => sharp = true);
          widget.onZoom(now);
        },
        child: RotatedBox(quarterTurns: widget.turns, child: SizedBox.expand(
          child: Stack(fit: StackFit.expand, children: [
            widget.small,
            if (file case final file?)
              for (final most in [_ZoomImage.whole, if (sharp) _ZoomImageState.largest])
                Image(image: pictureFile(file, most), fit: BoxFit.contain, gaplessPlayback: true, errorBuilder: (_, _, _) => const SizedBox())
            else if (looked)
              _ZoomImageState._broken,
            ?widget.film,
          ]),
        )),
      );
}

/// The small sealed picture of a photo of the vault, or a ring while there is none and the whole one is on its way.
class _SealedSmall extends StatefulWidget {
  const _SealedSmall({required this.node, required this.view});
  final Node node;
  final SealedView view;
  @override
  State<_SealedSmall> createState() => _SealedSmallState();
}

class _SealedSmallState extends State<_SealedSmall> {
  ImageProvider? picture;
  bool looked = false, waits = false;
  Timer? _ring; // only where one does wait: opened already it is there a frame later

  @override
  void dispose() {
    _ring?.cancel();
    super.dispose();
  }

  @override
  void initState() {
    super.initState();
    _ring = Timer(const Duration(milliseconds: 250), () => setState(() => waits = true));
    widget.view.small(widget.node).then((p) {
      if (p != null && mounted) setState(() => picture = p);
    });
    widget.view.file(widget.node).then((_) {
      if (mounted) setState(() => looked = true);
    });
  }

  @override
  Widget build(BuildContext context) => picture != null
      ? Image(image: picture!, fit: BoxFit.contain, gaplessPlayback: true, errorBuilder: (_, _, _) => const SizedBox())
      : looked || !waits
      ? const SizedBox()
      : const Center(child: CircularProgressIndicator(color: Colors.white70));
}
