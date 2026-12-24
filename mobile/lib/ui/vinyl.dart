import 'dart:io';
import 'dart:math';

import 'package:flutter/material.dart';
import 'package:flutter/scheduler.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import 'theme.dart';

const songPairs = [
  (Color(0xFFFF8A5B), Color(0xFFD9437A)),
  (Color(0xFF5BC8FF), Color(0xFF3A6BF0)),
  (Color(0xFF7BE0A6), Color(0xFF1F9D8B)),
  (Color(0xFFFFD166), Color(0xFFF0803A)),
  (Color(0xFFC79BFF), Color(0xFF6A4FF0)),
  (Color(0xFFFF9EC4), Color(0xFFB14BE0)),
  (Color(0xFF9DE0F2), Color(0xFF2B8FB8)),
  (Color(0xFFE8E07A), Color(0xFF7FA53A)),
];

/// The two colours of an album with no picture: from its name, so always the same ones.
(Color, Color) songColours(String name) {
  var h = 7;
  for (final c in name.codeUnits) {
    h = (h * 31 + c) & 0x3fffffff;
  }
  return songPairs[h % songPairs.length];
}

/// A record, its label in the song's colours or with its picture ([label]).
class Vinyl extends StatelessWidget {
  const Vinyl({super.key, required this.name, this.label, this.colours});
  final (Color, Color)? colours; // of a picture, where there is one
  final String name;
  final Widget? label;

  @override
  Widget build(BuildContext context) => RepaintBoundary(
        child: CustomPaint(
          painter: _Record(colours ?? songColours(name), label == null),
          foregroundPainter: label == null ? null : const _Hole(),
          child: label == null
              ? const SizedBox.expand()
              : Center(child: FractionallySizedBox(widthFactor: _Record.label, heightFactor: _Record.label, child: ClipOval(child: label))),
        ),
      );
}

class _Record extends CustomPainter {
  const _Record(this.colours, this.labelled);
  final (Color, Color) colours;
  final bool labelled;
  static const label = .46;

  @override
  void paint(Canvas canvas, Size size) {
    final c = size.center(Offset.zero), r = size.shortestSide / 2, all = Rect.fromCircle(center: c, radius: r);
    canvas.drawCircle(c, r, Paint()..color = const Color(0xFF101013));
    final groove = Paint()
      ..style = PaintingStyle.stroke
      ..strokeWidth = max(.5, r * .012)
      ..color = const Color(0xFF2B2B31);
    final many = (r / 3.2).clamp(5, 26).round();
    for (var i = 1; i < many; i++) {
      canvas.drawCircle(c, r * (label + .04 + (1 - label - .07) * i / many), groove);
    }
    // The light on it, from two sides.
    canvas.drawCircle(
      c,
      r,
      Paint()
        ..shader = const SweepGradient(
          colors: [Color(0x00FFFFFF), Color(0x38FFFFFF), Color(0x00FFFFFF), Color(0x00FFFFFF), Color(0x38FFFFFF), Color(0x00FFFFFF), Color(0x00FFFFFF)],
          stops: [0, .07, .16, .5, .57, .66, 1],
          transform: GradientRotation(-1.1),
        ).createShader(all),
    );
    if (!labelled) return;
    final middle = Rect.fromCircle(center: c, radius: r * label);
    canvas.drawCircle(c, r * label, Paint()..shader = LinearGradient(begin: Alignment.topLeft, end: Alignment.bottomRight, colors: [colours.$1, colours.$2]).createShader(middle));
    const _Hole().paint(canvas, size);
  }

  @override
  bool shouldRepaint(_Record old) => old.colours != colours || old.labelled != labelled;
}

class _Hole extends CustomPainter {
  const _Hole();
  @override
  void paint(Canvas canvas, Size size) => canvas.drawCircle(size.center(Offset.zero), max(1.5, size.shortestSide * .035), Paint()..color = const Color(0xFF101013));
  @override
  bool shouldRepaint(_Hole old) => false;
}

/// What stands for a song with no picture: a note on a quiet ground, the same for all of them. A record in its own
/// colours for each took the eye off the names (the owner, 2026-12-24).
class NoteTile extends StatelessWidget {
  const NoteTile({super.key});
  @override
  Widget build(BuildContext context) => ColoredBox(
        color: context.kb.raised,
        child: LayoutBuilder(builder: (context, box) {
          final side = box.biggest.shortestSide;
          return Center(child: Icon(LucideIcons.music, size: (side * .42).clamp(12.0, 120.0), color: context.kb.faint));
        }),
      );
}

/// What stands for an album with no picture, a record in the colours of its name, or for a singer or a list, whose
/// [icon] it has.
class NoCover extends StatelessWidget {
  const NoCover({super.key, required this.name, this.icon, this.colours});
  final (Color, Color)? colours; // of a page that has its own; none: by the name
  final String name;
  final IconData? icon; // for what is not an album: a singer, a list

  @override
  Widget build(BuildContext context) => LayoutBuilder(builder: (context, box) {
        final side = box.biggest.shortestSide;
        final (a, b) = colours ?? songColours(name);
        if (icon != null) {
          return DecoratedBox(
            decoration: BoxDecoration(gradient: LinearGradient(begin: Alignment.topLeft, end: Alignment.bottomRight, colors: [a, b])),
            child: Center(child: Icon(icon, size: (side * .4).clamp(16.0, 88.0), color: Colors.white)),
          );
        }
        if (side <= 64) return Vinyl(name: name);
        return DecoratedBox(
          decoration: BoxDecoration(gradient: LinearGradient(begin: Alignment.topLeft, end: Alignment.bottomRight, colors: [Color.lerp(a, Colors.black, .35)!, Color.lerp(b, Colors.black, .62)!])),
          child: Center(child: FractionallySizedBox(widthFactor: .82, heightFactor: .82, child: Vinyl(name: name))),
        );
      });
}

/// A record that turns while it plays, comes to rest when it does not, and whose arm lies on it only then (the owner's
/// choice of four, 2026-12-24).
class TurningVinyl extends StatefulWidget {
  const TurningVinyl({super.key, required this.name, required this.playing, this.size = 46, this.colours});
  final (Color, Color)? colours;
  final String name;
  final bool playing;
  final double size;

  /// How long the arm takes to lie down and to go: a hand would, not a switch (the owner, 2026-12-24).
  static const arm = Duration(milliseconds: 1000);

  /// Whether they turn at all: a test waits until nothing moves any more.
  static bool turns = !Platform.environment.containsKey('FLUTTER_TEST');
  @override
  State<TurningVinyl> createState() => _TurningVinylState();
}

class _TurningVinylState extends State<TurningVinyl> with SingleTickerProviderStateMixin {
  static double _angle = 0; // goes on from here when the bar is made anew
  static const _turn = 3.2; // seconds
  late final Ticker _ticker = createTicker(_tick);
  final _now = ValueNotifier(_angle);
  double _speed = 0;
  Duration _last = Duration.zero;

  bool get _wanted => widget.playing && TurningVinyl.turns && !MediaQuery.disableAnimationsOf(context);

  void _tick(Duration at) {
    final passed = min(.1, (at - _last).inMicroseconds / 1e6);
    _last = at;
    _speed = _wanted ? min(1, _speed + passed / .5) : max(0, _speed - passed / .9);
    _angle = (_angle + passed * _speed / _turn) % 1;
    _now.value = _angle;
    if (_speed == 0 && !_wanted) _ticker.stop();
  }

  void _go() {
    if (_wanted && !_ticker.isActive) {
      _last = Duration.zero;
      _ticker.start();
    }
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _go();
  }

  @override
  void didUpdateWidget(TurningVinyl old) {
    super.didUpdateWidget(old);
    _go();
  }

  @override
  void dispose() {
    _ticker.dispose();
    _now.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => SizedBox.square(
        dimension: widget.size,
        child: Stack(clipBehavior: Clip.none, children: [
          Positioned.fill(
            child: RepaintBoundary(
              child: ValueListenableBuilder(
                valueListenable: _now,
                builder: (_, at, child) => Transform.rotate(angle: at * 2 * pi, child: child),
                child: Vinyl(name: widget.name, colours: widget.colours),
              ),
            ),
          ),
          Positioned(
            right: -widget.size * .06,
            top: -widget.size * .06,
            width: widget.size * .5,
            height: widget.size * .5,
            child: AnimatedRotation(
              turns: widget.playing ? 0 : -.12, // its needle on the record's rim, and no longer on the grooves
              alignment: const Alignment(.7, -.7),
              duration: TurningVinyl.arm,
              curve: Curves.easeInOutCubic,
              child: const CustomPaint(key: ValueKey('record-arm'), painter: _Arm()),
            ),
          ),
        ]),
      );
}

class _Arm extends CustomPainter {
  const _Arm();
  @override
  void paint(Canvas canvas, Size size) {
    final s = size.width / 24;
    Offset at(double x, double y) => Offset(x * s, y * s);
    final line = Path()
      ..moveTo(20 * s, 4 * s)
      ..lineTo(16 * s, 13 * s)
      ..lineTo(9 * s, 17 * s);
    Paint pen(Color c, double width) => Paint()
      ..color = c
      ..style = PaintingStyle.stroke
      ..strokeWidth = width * s
      ..strokeCap = StrokeCap.round
      ..strokeJoin = StrokeJoin.round;
    canvas
      ..drawPath(line, pen(const Color(0x66000000), 4))
      ..drawPath(line, pen(const Color(0xFFE8EAED), 2.2))
      ..drawCircle(at(20, 4), 2.6 * s, Paint()..color = const Color(0xFFE8EAED));
  }

  @override
  bool shouldRepaint(_Arm old) => false;
}
