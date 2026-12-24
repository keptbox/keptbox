import 'dart:math';

import 'package:flutter/material.dart';
import 'package:flutter/scheduler.dart';

import 'vinyl.dart' show TurningVinyl;

/// The mark of the song that plays, in a list: four bars that go up and down with it, and lie low when it is stopped
/// (the owner's choice, 2026-12-24).
class Equalizer extends StatefulWidget {
  const Equalizer({super.key, required this.playing, required this.color, this.size = 18, this.label});
  final bool playing;
  final Color color;
  final double size;
  final String? label;
  @override
  State<Equalizer> createState() => _EqualizerState();
}

class _EqualizerState extends State<Equalizer> with SingleTickerProviderStateMixin {
  late final Ticker _ticker = createTicker(_tick);
  final _now = ValueNotifier((0.0, 0.0)); // the time, and how much of the height is used: 0 at rest
  Duration _last = Duration.zero;

  bool get _wanted => widget.playing && TurningVinyl.turns && !MediaQuery.disableAnimationsOf(context);

  void _tick(Duration at) {
    final passed = (at - _last).inMicroseconds / 1e6;
    if (passed < 1 / 32) return; // thirty a second are enough for four bars
    _last = at;
    final (time, high) = _now.value;
    final step = min(.1, passed);
    final to = _wanted ? min(1.0, high + step / .25) : max(0.0, high - step / .35);
    _now.value = (time + step, to);
    if (to == 0 && !_wanted) _ticker.stop();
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
  void didUpdateWidget(Equalizer old) {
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
  Widget build(BuildContext context) => Semantics(
        label: widget.label,
        child: RepaintBoundary(child: CustomPaint(size: Size.square(widget.size), painter: _Bars(_now, widget.color, widget.playing && !_wanted))),
      );
}

class _Bars extends CustomPainter {
  _Bars(this.now, this.color, this.still) : super(repaint: now);
  final ValueNotifier<(double, double)> now;
  final Color color;
  final bool still; // plays, on a phone that wants no movement: bars of different heights, at rest
  static const _speed = [5.3, 7.1, 4.4, 6.2], _shift = [.4, 2.1, 3.6, 5.2], _rest = [.55, 1.0, .4, .8];

  @override
  void paint(Canvas canvas, Size size) {
    final wide = size.width / 5.5, gap = (size.width - 4 * wide) / 3, pen = Paint()..color = color;
    final (time, high) = now.value;
    for (var i = 0; i < 4; i++) {
      final wave = .5 + .32 * sin(time * _speed[i] + _shift[i]) + .18 * sin(time * _speed[i] * 1.7 + i);
      final part = still ? _rest[i] : .2 + (.8 * wave.clamp(0.0, 1.0)) * high;
      final tall = size.height * part;
      canvas.drawRRect(RRect.fromRectAndRadius(Rect.fromLTWH(i * (wide + gap), size.height - tall, wide, tall), Radius.circular(wide / 2)), pen);
    }
  }

  @override
  bool shouldRepaint(_Bars old) => old.color != color || old.still != still;
}
