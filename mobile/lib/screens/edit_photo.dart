import 'dart:math' as math;

import 'package:flutter/gestures.dart' show DragStartBehavior;
import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../api.dart';
import '../i18n.dart';
import '../phone_media.dart' show PhonePhoto;
import '../ui/theme.dart';
import 'shell.dart' show guard;

/// What the server can turn and crop (ADR 0066), among what is one's own to change.
bool canEdit(Node n) => n is! PhonePhoto && !n.locked && n.album == null && (n.mime == 'image/jpeg' || n.mime == 'image/png');

const wholePart = Rect.fromLTWH(0, 0, 1, 1);

/// The crop after its [grip] was dragged by [by], all in parts of the picture as shown. A grip is a corner, a side
/// (0 on the other axis) or, in the middle, the whole of it. With a [ratio], width to height in parts, it keeps that.
Rect dragCrop(Rect from, Alignment grip, Offset by, {required Size least, double? ratio}) {
  if (grip == Alignment.center) {
    return from.shift(Offset(by.dx.clamp(-from.left, 1 - from.right), by.dy.clamp(-from.top, 1 - from.bottom)));
  }
  // The room there is from the side, or the middle, that stays.
  double room(double grip, double low, double high) => grip < 0 ? high : grip > 0 ? 1 - low : 2 * math.min((low + high) / 2, 1 - (low + high) / 2);
  final mostW = room(grip.x, from.left, from.right), mostH = room(grip.y, from.top, from.bottom);
  var w = from.width + by.dx * grip.x, h = from.height + by.dy * grip.y;
  if (ratio == null) {
    w = w.clamp(math.min(least.width, mostW), mostW);
    h = h.clamp(math.min(least.height, mostH), mostH);
  } else {
    final most = math.min(mostW, mostH * ratio);
    w = grip.y == 0 ? w : grip.x == 0 ? h * ratio : math.max(w, h * ratio);
    w = w.clamp(math.min(math.max(least.width, least.height * ratio), most), most);
    h = w / ratio;
  }
  double begin(double grip, double low, double high, double long) => grip < 0 ? high - long : grip > 0 ? low : (low + high - long) / 2;
  return Rect.fromLTWH(begin(grip.x, from.left, from.right, w), begin(grip.y, from.top, from.bottom, h), w, h);
}

/// The largest crop of this [ratio] (in parts), in the middle.
Rect cropOf(double ratio) {
  final w = math.min(1.0, ratio);
  return Rect.fromCenter(center: const Offset(.5, .5), width: w, height: w / ratio);
}

/// The same crop once the picture is turned a quarter to the right.
Rect turnCrop(Rect r) => Rect.fromLTWH(1 - r.bottom, r.left, r.height, r.width);

/// Turns and crops a photo. The server makes a new version of it, so that the photo as it was can be had back; here
/// only what to do is chosen. Closes with the photo as it is now, or with nothing.
class EditPhotoScreen extends StatefulWidget {
  const EditPhotoScreen({super.key, required this.api, required this.node, required this.picture, this.turns = 0});
  final Api api;
  final Node node;
  final ImageProvider picture;
  final int turns; // as it was turned in the viewer
  @override
  State<EditPhotoScreen> createState() => _EditPhotoScreenState();
}

class _EditPhotoScreenState extends State<EditPhotoScreen> {
  late int turns = widget.turns % 4;
  Rect crop = wholePart;
  (int, int)? shape; // what was chosen: 4 to 3. (0, 0) is the photo's own
  Size? size; // of the picture, unturned
  bool saving = false, failed = false;
  ImageStream? _stream;
  late final _listener = ImageStreamListener((image, _) {
    final now = Size(image.image.width.toDouble(), image.image.height.toDouble());
    image.dispose();
    if (mounted && size != now) setState(() => size = now);
  }, onError: (_, _) {
    if (mounted) setState(() => failed = true);
  });

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (_stream != null) return;
    _stream = widget.picture.resolve(createLocalImageConfiguration(context))..addListener(_listener);
  }

  @override
  void dispose() {
    _stream?.removeListener(_listener);
    super.dispose();
  }

  Size get shown => turns.isOdd ? size!.flipped : size!;
  bool get changed => turns != 0 || crop != wholePart;

  // Width to height in parts of the picture. A photo that stands gets a crop that stands.
  double? get ratio {
    final (int, int)? shape = this.shape;
    if (shape == null) return null;
    if (shape == (0, 0)) return 1;
    final of = shape.$1 / shape.$2, wide = shown.width >= shown.height;
    return (wide ? of : 1 / of) / shown.aspectRatio;
  }

  void _turn() => setState(() {
        turns = (turns + 1) % 4;
        crop = turnCrop(crop);
      });

  void _shape((int, int)? to) => setState(() {
        shape = to;
        if (ratio case final r?) crop = cropOf(r);
      });

  Future<void> _save() async {
    if (saving) return;
    setState(() => saving = true);
    Node? now;
    await guard(context, () async => now = await widget.api.editPhoto(widget.node, turns: turns, crop: crop == wholePart ? null : crop));
    if (!mounted) return;
    setState(() => saving = false);
    if (now != null) Navigator.pop(context, now);
  }

  @override
  Widget build(BuildContext context) => OnBlack(
        child: PopScope(
          canPop: !saving, // it is made meanwhile: leaving would not take it back
          child: Scaffold(
            backgroundColor: Colors.black,
            appBar: AppBar(
              backgroundColor: Colors.black,
              foregroundColor: Colors.white,
              titleSpacing: 0,
              leading: IconButton(tooltip: t('Cancel'), icon: const Icon(LucideIcons.x), onPressed: saving ? null : () => Navigator.pop(context)),
              title: Text(t('Crop and rotate'), style: const TextStyle(color: Colors.white, fontSize: 16, fontWeight: FontWeight.w500)),
              actions: [
                if (saving)
                  const Padding(padding: EdgeInsets.symmetric(horizontal: 20), child: Center(child: SizedBox.square(dimension: 20, child: CircularProgressIndicator(strokeWidth: 2, color: Colors.white))))
                else
                  TextButton(
                    onPressed: size == null || !changed ? null : _save,
                    style: TextButton.styleFrom(foregroundColor: Colors.white, disabledForegroundColor: Colors.white38),
                    child: Text(t('Save')),
                  ),
                const SizedBox(width: 6),
              ],
            ),
            body: SafeArea(
              top: false,
              child: Column(children: [
                Expanded(
                  child: failed
                      ? Center(child: Text(t('No preview available'), style: const TextStyle(color: Colors.white70)))
                      : size == null
                      ? const Center(child: CircularProgressIndicator(color: Colors.white))
                      : AbsorbPointer(
                          absorbing: saving,
                          child: CropFrame(
                            shape: shown.aspectRatio,
                            crop: crop,
                            ratio: ratio,
                            onCrop: (to) => setState(() => crop = to),
                            child: RotatedBox(quarterTurns: turns, child: Image(image: widget.picture, fit: BoxFit.fill, gaplessPlayback: true)),
                          ),
                        ),
                ),
                SizedBox(
                  height: 60,
                  child: Row(children: [
                    const SizedBox(width: 6),
                    IconButton(tooltip: t('Rotate'), icon: const Icon(LucideIcons.rotateCw, size: 22, color: Colors.white), onPressed: size == null || saving ? null : _turn),
                    Expanded(
                      child: SingleChildScrollView(
                        scrollDirection: Axis.horizontal,
                        padding: const EdgeInsets.symmetric(horizontal: 6),
                        child: Row(children: [
                          for (final (of, name) in [(null, t('Any shape')), ((0, 0), t('Original')), ((1, 1), '1:1'), ((4, 3), '4:3'), ((3, 2), '3:2'), ((16, 9), '16:9')])
                            TextButton(
                              onPressed: size == null || saving ? null : () => _shape(of),
                              style: TextButton.styleFrom(foregroundColor: shape == of ? Colors.white : Colors.white60, minimumSize: const Size(52, 48)),
                              child: Text(name, style: TextStyle(fontWeight: shape == of ? FontWeight.w700 : FontWeight.w400)),
                            ),
                        ]),
                      ),
                    ),
                  ]),
                ),
              ]),
            ),
          ),
        ),
      );
}

/// The picture, [shape] wide to high, with the frame of what stays over it. A finger takes the nearest corner or side,
/// also from beside the picture, or, well inside, moves the frame.
class CropFrame extends StatefulWidget {
  const CropFrame({super.key, required this.shape, required this.crop, required this.onCrop, required this.child, this.ratio});
  final double shape;
  final Rect crop;
  final double? ratio;
  final void Function(Rect) onCrop;
  final Widget child;
  @override
  State<CropFrame> createState() => _CropFrameState();
}

class _CropFrameState extends State<CropFrame> {
  static const _near = 36.0, _least = 56.0;
  final _picture = GlobalKey();
  Alignment? _grip;
  late Rect _from;
  Offset _by = Offset.zero;

  Alignment _gripAt(Offset at, Rect frame) {
    double side(double at, double low, double high) {
      final near = math.min(_near, (high - low) / 3);
      return (at - low).abs() <= near || at < low ? -1 : (at - high).abs() <= near || at > high ? 1 : 0;
    }

    return Alignment(side(at.dx, frame.left, frame.right), side(at.dy, frame.top, frame.bottom));
  }

  RenderBox get _box => _picture.currentContext!.findRenderObject()! as RenderBox;

  @override
  Widget build(BuildContext context) => GestureDetector(
        behavior: HitTestBehavior.opaque,
        dragStartBehavior: DragStartBehavior.down,
        onPanStart: (d) {
          final size = _box.size, r = _from = widget.crop;
          _by = Offset.zero;
          _grip = _gripAt(_box.globalToLocal(d.globalPosition), Rect.fromLTWH(r.left * size.width, r.top * size.height, r.width * size.width, r.height * size.height));
        },
        onPanUpdate: (d) {
          final grip = _grip, size = _box.size;
          if (grip == null) return;
          _by += d.delta; // from where it began: a finger that went too far and comes back finds its corner
          widget.onCrop(dragCrop(_from, grip, Offset(_by.dx / size.width, _by.dy / size.height), ratio: widget.ratio, least: Size(_least / size.width, _least / size.height)));
        },
        onPanEnd: (_) => _grip = null,
        onPanCancel: () => _grip = null,
        child: Center(
          child: Padding(
            // Clear of the sides of the screen, where a finger goes back instead of taking a corner.
            padding: EdgeInsets.symmetric(vertical: 24, horizontal: math.max(24, 16 + MediaQuery.systemGestureInsetsOf(context).horizontal / 2)),
            child: AspectRatio(
              aspectRatio: widget.shape,
              child: CustomPaint(key: _picture, foregroundPainter: _FramePainter(widget.crop), child: widget.child),
            ),
          ),
        ),
      );
}

class _FramePainter extends CustomPainter {
  _FramePainter(this.crop);
  final Rect crop;

  @override
  void paint(Canvas canvas, Size size) {
    final r = Rect.fromLTWH(crop.left * size.width, crop.top * size.height, crop.width * size.width, crop.height * size.height);
    canvas.drawPath(Path.combine(PathOperation.difference, Path()..addRect(Offset.zero & size), Path()..addRect(r)), Paint()..color = const Color(0x99000000));
    final thin = Paint()
      ..color = Colors.white38
      ..strokeWidth = 1;
    for (final part in [1 / 3, 2 / 3]) {
      canvas.drawLine(Offset(r.left + r.width * part, r.top), Offset(r.left + r.width * part, r.bottom), thin);
      canvas.drawLine(Offset(r.left, r.top + r.height * part), Offset(r.right, r.top + r.height * part), thin);
    }
    canvas.drawRect(r, Paint()..color = Colors.white..style = PaintingStyle.stroke..strokeWidth = 1.5);
    final thick = Paint()
      ..color = Colors.white
      ..strokeWidth = 4
      ..strokeCap = StrokeCap.square;
    final long = math.min(20.0, math.min(r.width, r.height) / 3);
    for (final (at, x, y) in [(r.topLeft, 1, 1), (r.topRight, -1, 1), (r.bottomLeft, 1, -1), (r.bottomRight, -1, -1)]) {
      canvas.drawLine(at, at + Offset(long * x, 0), thick);
      canvas.drawLine(at, at + Offset(0, long * y), thick);
    }
  }

  @override
  bool shouldRepaint(_FramePainter old) => old.crop != crop;
}
