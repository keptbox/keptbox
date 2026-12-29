import 'dart:math';

import 'package:cached_network_image/cached_network_image.dart';
import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../api.dart';
import '../i18n.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'memories.dart';
import 'files.dart' show ThereAgain, notLoaded;
import 'shell.dart' show guard;

const _tile = 256.0, _choice = 'map-tiles', _satelliteChoice = 'map-satellite';

/// Where a place falls on the world, from 0 to 1.
Offset worldOf(double lat, double lon) {
  final s = sin(lat.clamp(-85.051129, 85.051129) * pi / 180);
  return Offset((lon + 180) / 360, .5 - log((1 + s) / (1 - s)) / (4 * pi));
}

/// Photos close together on screen, as one dot.

/// How close the map goes: one past the last level of tiles (K1302).
const _maxZoom = 20;
class PhotoDot {
  PhotoDot(this.at, this.items);
  final Offset at;
  final List<PhotoPlace> items;
}

/// The dots on screen. Photos are grouped on a grid fixed to the world, one per whole zoom level, and
/// each dot sits at the middle of its photos: moving the map never splits or joins them, and zooming
/// changes them only at each whole level. A grid fixed to the screen moved under the photos as the map
/// moved, and the numbers changed with every drag.
List<PhotoDot> dotsOf(List<PhotoPlace> places, Offset center, double zoom, Size size, {double cell = 64}) {
  final world = _tile * pow(2, zoom).toDouble(), level = _tile * pow(2, zoom.floorToDouble()).toDouble();
  final step = cell / level; // a cell, in world units, at this whole level
  final groups = <(int, int), (Offset, List<PhotoPlace>)>{};
  for (final p in places) {
    final w = worldOf(p.lat, p.lon);
    final key = ((w.dx / step).floor(), (w.dy / step).floor());
    final had = groups[key];
    groups[key] = had == null ? (w, [p]) : (had.$1 + w, had.$2..add(p));
  }
  final out = <PhotoDot>[];
  for (final (sum, items) in groups.values) {
    final at = (sum / items.length.toDouble() - center) * world + Offset(size.width / 2, size.height / 2);
    if (at.dx < -40 || at.dy < -40 || at.dx > size.width + 40 || at.dy > size.height + 40) continue;
    out.add(PhotoDot(at, items));
  }
  return out;
}

/// Where photos were taken. The map's own pictures come from OpenStreetMap, which sees the address
/// and the areas looked at: nothing is asked of it until the person chooses to.
class MapScreen extends StatefulWidget {
  const MapScreen({super.key, required this.api, this.embedded = false, this.onDay, this.focus});
  final Api api;
  final bool embedded; // a tab of Photos, under its heading
  final DayFrom? onDay; // from a story, to that day among all the photos
  final ({double lat, double lon})? focus;
  @override
  State<MapScreen> createState() => _MapScreenState();
}

class _MapScreenState extends State<MapScreen> with SingleTickerProviderStateMixin, ThereAgain {
  List<PhotoPlace>? places;
  Map<String, Node> known = {}; // the photos themselves, fetched once: a tap opens at once
  bool allowed = false, placed = false;
  bool satellite = false; // pictures from Esri, asked for on their own (K817)
  double zoom = 3, startZoom = 3;
  Offset center = const Offset(.5, .5);
  Size size = Size.zero;
  late final glider = AnimationController(vsync: this, duration: const Duration(milliseconds: 260));

  @override
  void dispose() {
    glider.dispose();
    super.dispose();
  }

  double get _world => _tile * pow(2, zoom).toDouble();

  /// Zooms so that the point at [at] on screen stays where it is.
  void _zoomAround(double next, Offset at) {
    next = next.clamp(1, _maxZoom).toDouble();
    final mid = Offset(size.width / 2, size.height / 2);
    final spot = center + (at - mid) / _world;
    zoom = next;
    center = spot - (at - mid) / _world;
    center = Offset(center.dx, center.dy.clamp(0, 1));
  }

  /// A short glide, to a zoom around a point or to a zoom and a centre: steps feel like jumps.
  void _glide(double to, {Offset? around, Offset? toCenter}) {
    final from = zoom, c0 = center, at = around ?? Offset(size.width / 2, size.height / 2);
    final curve = CurvedAnimation(parent: glider, curve: Curves.easeOutCubic);
    void step() => setState(() {
          final k = curve.value;
          if (toCenter != null) {
            zoom = from + (to - from) * k;
            center = Offset.lerp(c0, toCenter, k)!;
          } else {
            _zoomAround(from + (to - from) * k, at);
          }
        });
    glider
      ..stop()
      ..reset();
    curve.addListener(step);
    glider.forward().whenCompleteOrCancel(() => curve.removeListener(step));
  }

  @override
  void initState() {
    super.initState();
    if (widget.focus case final focus?) {
      center = worldOf(focus.lat, focus.lon);
      zoom = 15;
      placed = true;
    }
    _load();
  }

  Future<void> _load() async {
    final p = await SharedPreferences.getInstance();
    if (!mounted) return;
    setState(() {
      allowed = p.getBool(_choice) ?? false;
      satellite = p.getBool(_satelliteChoice) ?? false;
    });
    await loadAgain();
  }

  @override
  Future<void> loadAgain() async {
    try {
      final found = await widget.api.photoPlaces();
      if (!mounted) return;
      setState(() {
        places = found;
        failed = null;
      });
    } on Exception catch (e) {
      if (mounted) setState(() => failed = e);
      return;
    }
    // Only to open faster: if it fails, a tap asks for each photo as before.
    try {
      known = {for (final n in await widget.api.browse(type: 'images')) n.id: n};
    } catch (_) {}
  }

  Future<void> _toggleSatellite() async {
    final p = await SharedPreferences.getInstance();
    if (!satellite && !(p.containsKey(_satelliteChoice))) {
      if (!mounted) return;
      final ok = await askSure(context, title: t('Satellite pictures'), body: t('They come from Esri. Your photos stay here, but Esri sees your address and the areas you look at.'), confirm: t('Show them'));
      if (!ok) return;
    }
    await p.setBool(_satelliteChoice, !satellite);
    if (mounted) setState(() => satellite = !satellite);
  }

  Future<void> _allow() async {
    (await SharedPreferences.getInstance()).setBool(_choice, true);
    setState(() => allowed = true);
  }

  void _fit(Size size) {
    final all = places;
    if (placed || all == null || all.isEmpty) return;
    placed = true;
    final points = [for (final p in all) worldOf(p.lat, p.lon)];
    final xs = points.map((o) => o.dx), ys = points.map((o) => o.dy);
    final x0 = xs.reduce(min), x1 = xs.reduce(max), y0 = ys.reduce(min), y1 = ys.reduce(max);
    center = Offset((x0 + x1) / 2, (y0 + y1) / 2);
    zoom = (log(size.shortestSide / _tile / max(max(x1 - x0, y1 - y0), 1e-5)) / ln2).floorToDouble().clamp(2, 15);
  }

  // What a number stands for, at once. Whoever wants to come closer has their fingers and a double tap.
  // A place being opened: a ring turns on its circle meanwhile, a big one takes a moment.
  String? opening;

  Future<void> _open(PhotoDot dot) async {
    if (opening != null) return;
    setState(() => opening = dot.items.first.id);
    try {
      await _story(dot);
    } finally {
      if (mounted) setState(() => opening = null);
    }
  }

  Future<void> _story(PhotoDot dot) => guard(context, () async {
        // From the list fetched once; one by one only what is not in it (past its first thousand).
        final nodes = await Future.wait(dot.items.take(200).map((p) async => known[p.id] ?? await widget.api.node(p.id)));
        if (!mounted) return;
        // Every photo of the place for the sheet, the newest first; those past the first thousand known
        // by their id only, which is enough for their pictures.
        final sheet = [for (final p in dot.items) known[p.id] ?? Node(p.id, '', false, 0, 'image/jpeg', p.rev, 0)]..sort((a, b) => b.when.compareTo(a.when));
        // As the memories: one after another, full screen, newest first.
        nodes.sort((a, b) => b.when.compareTo(a.when));
        final story = [for (final n in nodes) (node: n, takenAt: DateTime.utc(n.when.year, n.when.month, n.when.day, n.when.hour, n.when.minute).millisecondsSinceEpoch)];
        final total = dot.items.length;
        await Navigator.of(context, rootNavigator: true).push(MaterialPageRoute(
          builder: (_) => MemoriesScreen(api: widget.api, groups: [(0, story)], onDay: widget.onDay, sheet: total > 1 ? sheet : null, heading: (_) => ''), // no count above the date (the owner, 2026-11-13)
        ));
      });

  /// The zoom moves smoothly; tiles come in whole levels, drawn larger or smaller to fit. The level
  /// below lies under them, so tiles still on their way leave no holes.
  Widget _tiles(Size size) {
    final z = zoom.round().clamp(1, 19); // OpenStreetMap's last level; closer, its tiles drawn larger (K1302)
    return Stack(children: [..._tilesAt(z - 1, size), ..._tilesAt(z, size)]);
  }

  List<Widget> _tilesAt(int z, Size size) {
    if (z < 0) return const [];
    final n = 1 << z, side = _tile * pow(2, zoom - z).toDouble(), world = side * n;
    final left = center.dx * world - size.width / 2, top = center.dy * world - size.height / 2;
    return [
      for (var y = max(0, (top / side).floor()); y <= min(n - 1, ((top + size.height) / side).floor()); y++)
        for (var x = (left / side).floor(); x <= ((left + size.width) / side).floor(); x++)
          Positioned(
            key: ValueKey('${satellite ? 's' : 'm'}$z/$x/$y'),
            left: x * side - left,
            top: y * side - top,
            width: side + .5,
            height: side + .5,
            child: Image(
              image: CachedNetworkImageProvider(
                satellite ? 'https://server.arcgisonline.com/ArcGIS/rest/services/World_Imagery/MapServer/tile/$z/$y/${x % n}' : 'https://tile.openstreetmap.org/$z/${x % n}/$y.png',
                headers: const {'User-Agent': 'KeptBox app'},
              ),
              gaplessPlayback: true,
              fit: BoxFit.fill,
              errorBuilder: (_, _, _) => const SizedBox(),
            ),
          ),
    ];
  }

  Widget _dot(PhotoDot dot) {
    final first = dot.items.first;
    return Positioned(
      left: dot.at.dx - 26,
      top: dot.at.dy - 26,
      child: Tap(
        inkOnTop: true,
        borderRadius: BorderRadius.circular(26),
        onTap: () => _open(dot),
        label: t('{n} photos here', {'n': dot.items.length}),
        child: Container(
          width: 52,
          height: 52,
          decoration: BoxDecoration(shape: BoxShape.circle, border: Border.all(color: Colors.white, width: 2)),
          child: ClipOval(
            child: Stack(fit: StackFit.expand, children: [
              Image(image: thumbnailOf(widget.api, Node(first.id, '', false, 0, 'image/jpeg', first.rev, 0), 256), fit: BoxFit.cover, errorBuilder: (_, _, _) => ColoredBox(color: context.kb.accent)),
              if (dot.items.length > 1) ColoredBox(color: Colors.black38, child: Center(child: Text('${dot.items.length}', style: const TextStyle(color: Colors.white, fontWeight: FontWeight.w600)))),
              if (opening == first.id) const CircularProgressIndicator(strokeWidth: 3, color: Colors.white),
            ]),
          ),
        ),
      ),
    );
  }

  Widget _body() {
    final focus = widget.focus;
    if (focus == null && places == null) return failed == null ? const Center(child: CircularProgressIndicator()) : notLoaded(failed!, LucideIcons.map, loadAgain);
    final all = places ?? const <PhotoPlace>[];
    if (focus == null && all.isEmpty) return Empty(icon: LucideIcons.map, title: t('No photos with a place yet'), body: t('Photos taken with location on show up here. It may take a few minutes after they arrive.'));
    if (!allowed) {
      return Padding(
        padding: const EdgeInsets.all(Gap.screen),
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          Text(t('The map itself comes from OpenStreetMap. Your photos stay here, but OpenStreetMap sees your address and the areas you look at.'), style: context.type.bodyMedium),
          const SizedBox(height: 14),
          FilledButton(onPressed: _allow, child: Text(t('Show the map'))),
        ]),
      );
    }
    return LayoutBuilder(builder: (_, box) {
      final size = this.size = box.biggest;
      _fit(size);
      final pin = focus == null ? null : (worldOf(focus.lat, focus.lon) - center) * _world + size.center(Offset.zero);
      return GestureDetector(
        onScaleStart: (_) {
          glider.stop();
          startZoom = zoom;
        },
        // The fingers carry the map, and the zoom happens around the point between them.
        onScaleUpdate: (d) => setState(() {
          center -= d.focalPointDelta / _world;
          center = Offset(center.dx, center.dy.clamp(0, 1));
          if (d.pointerCount > 1) _zoomAround(startZoom + log(d.scale) / ln2, d.localFocalPoint);
        }),
        child: ClipRect(
          child: ColoredBox(
            color: context.kb.raised,
            child: Stack(fit: StackFit.expand, children: [
              // Under the photos and the button, so that a tap on those does not wait for a second one.
              QuickTaps(onDoubleTap: (at) => _glide(min(_maxZoom.toDouble(), zoom + 1), around: at), child: _tiles(size)),
              for (final dot in dotsOf(all, center, zoom, size)) _dot(dot),
              if (pin != null) Positioned(
                left: pin.dx - 13, top: pin.dy - 26,
                child: IgnorePointer(child: Icon(LucideIcons.mapPin, size: 26, color: context.kb.ink, semanticLabel: t('Photo location'))),
              ),
              Positioned(right: 6, bottom: MediaQuery.paddingOf(context).bottom + 4, child: Text(satellite ? '© Esri, Maxar, Earthstar Geographics' : '© OpenStreetMap', style: context.type.labelSmall?.copyWith(color: satellite ? Colors.white70 : Colors.black54))),
              Positioned(
                left: 10,
                top: 10,
                child: Material(
                  color: satellite ? context.kb.accent : context.kb.surface.withValues(alpha: .92),
                  shape: StadiumBorder(side: BorderSide(color: context.kb.line)),
                  child: InkWell(
                    customBorder: const StadiumBorder(),
                    onTap: _toggleSatellite,
                    child: Padding(
                      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
                      child: Row(mainAxisSize: MainAxisSize.min, children: [
                        Icon(LucideIcons.satellite, size: 17, color: satellite ? context.kb.onAccent : context.kb.text),
                        const SizedBox(width: 6),
                        Text(t('Satellite'), style: context.type.labelLarge?.copyWith(color: satellite ? context.kb.onAccent : context.kb.text)),
                      ]),
                    ),
                  ),
                ),
              ),
            ]),
          ),
        ),
      );
    });
  }

  @override
  Widget build(BuildContext context) => widget.embedded ? _body() : Scaffold(
        appBar: AppBar(leading: IconButton(icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.pop(context)), titleSpacing: 0, title: Text(t('Map'))),
        body: _body(),
      );
}
