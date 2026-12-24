import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:flutter/scheduler.dart';
import 'package:flutter/semantics.dart';
import 'package:flutter/services.dart';

/// Rows of one height whose order is changed by a handle at their beginning (the owner, 2026-12-24). The others make
/// room at once, and near an edge the list goes on by itself: the nearer the finger, the faster, and faster still while
/// it is held there. Flutter's own list goes at one speed, too slow for a queue of thousands.
class DragList extends StatefulWidget {
  const DragList({super.key, required this.controller, required this.extent, required this.count, required this.row, required this.onMove, this.gripWidth = 46, this.shrinkWrap = false});
  final ScrollController controller;
  final double extent, gripWidth;
  final int count;

  /// A row, with its handle within [gripWidth] from its beginning.
  final Widget Function(BuildContext context, int i) row;
  final void Function(int from, int to) onMove;
  final bool shrinkWrap;

  @override
  State<DragList> createState() => _DragListState();
}

class _DragListState extends State<DragList> with TickerProviderStateMixin {
  static const zone = 96.0;
  int? held;
  int target = 0;
  double finger = 0, grab = 0; // in the list's own room; where in the row it was taken
  double? landing; // let go: where the row floats to
  late final Ticker _ticker = createTicker(_scroll);
  late final AnimationController _land = AnimationController(vsync: this, duration: const Duration(milliseconds: 140))
    ..addListener(() => setState(() {}))
    ..addStatusListener((s) => s == AnimationStatus.completed ? _landed() : null);
  Duration _last = Duration.zero;
  double _inZone = 0; // seconds at the edge
  double _height = 0;

  double get _at => widget.controller.hasClients ? widget.controller.offset : 0;

  @override
  void didUpdateWidget(DragList old) {
    super.didUpdateWidget(old);
    // Songs came or went meanwhile: the places are other ones now.
    if (old.count != widget.count) _drop();
  }

  @override
  void dispose() {
    _ticker.dispose();
    _land.dispose();
    super.dispose();
  }

  void _drop() {
    _ticker.stop();
    _land.stop();
    held = landing = null;
  }

  void _take(Offset at) {
    if (_land.isAnimating) _landed();
    final i = ((_at + at.dy) / widget.extent).floor();
    if (i < 0 || i >= widget.count) return;
    HapticFeedback.selectionClick();
    setState(() {
      held = target = i;
      finger = at.dy;
      grab = _at + at.dy - i * widget.extent;
      landing = null;
    });
    _edge();
  }

  // Runs only while the finger is at an edge.
  void _edge() {
    final runs = held != null && landing == null && _depth != 0;
    if (runs == _ticker.isActive) return;
    _last = Duration.zero;
    _inZone = 0;
    runs ? _ticker.start() : _ticker.stop();
  }

  void _moved(double y) {
    if (held == null || landing != null) return;
    setState(() {
      finger = y;
      _aim();
    });
    _edge();
  }

  void _aim() {
    final to = ((_at + _top + widget.extent / 2) / widget.extent).floor().clamp(0, widget.count - 1);
    if (to == target) return;
    target = to;
    HapticFeedback.selectionClick();
  }

  double get _top => (finger - grab).clamp(0.0, (_height - widget.extent).clamp(0.0, double.infinity));

  // How far into the edge the finger is: 0 outside it, 1 at the very edge and past it; below zero towards the top.
  double get _depth {
    final edge = zone.clamp(0.0, _height / 3);
    if (edge == 0) return 0;
    if (finger < edge) return -((edge - finger) / edge).clamp(0.0, 1.0);
    if (finger > _height - edge) return ((finger - _height + edge) / edge).clamp(0.0, 1.0);
    return 0;
  }

  void _scroll(Duration now) {
    final dt = (now - _last).inMicroseconds / 1e6, d = _depth;
    _last = now;
    if (held == null || !widget.controller.hasClients) return;
    _inZone += dt;
    final speed = (120 + 3400 * d * d) * (1 + _inZone.clamp(0.0, 3.0) * d.abs() * .6);
    final p = widget.controller.position, to = (p.pixels + speed * d.sign * dt).clamp(p.minScrollExtent, p.maxScrollExtent);
    if (to == p.pixels) return;
    widget.controller.jumpTo(to);
    setState(_aim);
  }

  void _let() {
    if (held == null || landing != null) return;
    _ticker.stop();
    landing = _top;
    _land.forward(from: 0);
  }

  void _landed() {
    final from = held, to = target;
    setState(_drop);
    if (from != null && from != to) widget.onMove(from, to);
  }

  Widget _row(BuildContext context, int i) {
    final h = held;
    final away = h == null || i == h ? 0.0 : i > h && i <= target ? -1.0 : i < h && i >= target ? 1.0 : 0.0;
    final m = WidgetsLocalizations.of(context);
    return Semantics(
      customSemanticsActions: {
        if (i > 0) CustomSemanticsAction(label: m.reorderItemUp): () => widget.onMove(i, i - 1),
        if (i < widget.count - 1) CustomSemanticsAction(label: m.reorderItemDown): () => widget.onMove(i, i + 1),
      },
      child: AnimatedSlide(
        offset: Offset(0, away),
        // Once it is let go the rows are where they belong already.
        duration: h == null ? Duration.zero : const Duration(milliseconds: 160),
        curve: Curves.easeOutCubic,
        child: Opacity(opacity: i == h ? 0 : 1, child: widget.row(context, i)),
      ),
    );
  }

  @override
  Widget build(BuildContext context) => RawGestureDetector(
        gestures: {
          _Grip: GestureRecognizerFactoryWithHandlers<_Grip>(
            _Grip.new,
            (g) => g
              ..on = ((at) => Directionality.of(context) == TextDirection.rtl ? at.dx > (context.size?.width ?? 0) - widget.gripWidth : at.dx < widget.gripWidth)
              ..onStart = ((d) => _take(d.localPosition))
              ..onUpdate = ((d) => _moved(d.localPosition.dy))
              ..onEnd = ((_) => _let())
              ..onCancel = _let,
          ),
        },
        child: LayoutBuilder(builder: (context, box) {
          final list = ListView.builder(controller: widget.controller, shrinkWrap: widget.shrinkWrap, itemExtent: widget.extent, itemCount: widget.count, itemBuilder: _row);
          final h = held;
          return Stack(clipBehavior: Clip.none, children: [
            NotificationListener<ScrollMetricsNotification>(
              onNotification: (n) {
                _height = n.metrics.viewportDimension;
                return false;
              },
              child: list,
            ),
            if (h != null && h < widget.count)
              Positioned(
                left: 0,
                right: 0,
                top: landing == null ? _top : landing! + (target * widget.extent - _at - landing!) * Curves.easeOutCubic.transform(_land.value),
                height: widget.extent,
                child: IgnorePointer(
                  child: Material(
                    elevation: 10,
                    shadowColor: Colors.black87,
                    color: Color.lerp(Theme.of(context).colorScheme.surface, Theme.of(context).colorScheme.onSurface, .1),
                    child: ExcludeSemantics(child: widget.row(context, h)),
                  ),
                ),
              ),
          ]);
        }),
      );
}

/// The handle: what begins on it is the drag's at once, never the list's or the panel's.
class _Grip extends PanGestureRecognizer {
  _Grip() {
    dragStartBehavior = DragStartBehavior.down;
  }
  bool Function(Offset at)? on;

  @override
  bool isPointerAllowed(PointerEvent event) => (on?.call(event.localPosition) ?? false) && super.isPointerAllowed(event);

  @override
  void addAllowedPointer(PointerDownEvent event) {
    super.addAllowedPointer(event);
    resolve(GestureDisposition.accepted);
  }
}
