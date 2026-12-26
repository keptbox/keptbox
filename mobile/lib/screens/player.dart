import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:just_audio/just_audio.dart' show LoopMode;
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../api.dart';
import '../film_places.dart';
import '../audio.dart';
import '../favorites.dart';
import '../i18n.dart';
import '../offline.dart';
import '../songs.dart';
import '../ui/drag_list.dart';
import '../ui/cover_colours.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'shell.dart';
import 'file_sheet.dart' show keepOffline;
import 'music.dart';

/// The page of the song that plays, over everything.
Future<void> openPlayer(BuildContext context) => Navigator.of(context, rootNavigator: true).push(PageRouteBuilder<void>(
      opaque: false,
      transitionDuration: const Duration(milliseconds: 260),
      reverseTransitionDuration: const Duration(milliseconds: 200),
      pageBuilder: (_, _, _) => const NowPlaying(),
      transitionsBuilder: (_, a, _, child) => SlideTransition(position: Tween(begin: const Offset(0, 1), end: Offset.zero).animate(CurvedAnimation(parent: a, curve: Curves.easeOutCubic, reverseCurve: Curves.easeInCubic)), child: child),
    ));

/// The song playing, large (the owner chose this drawing, 2026-12-23).
class NowPlaying extends StatefulWidget {
  const NowPlaying({super.key});
  @override
  State<NowPlaying> createState() => _NowPlayingState();
}

class _NowPlayingState extends State<NowPlaying> with SingleTickerProviderStateMixin {
  double down = 0; // how far a finger has drawn the page down
  bool held = false, leaving = false;
  // How far the pictures are drawn aside: the next one comes in from the right, the one before from the left.
  final aside = ValueNotifier(0.0);
  late final slide = AnimationController(vsync: this, duration: const Duration(milliseconds: 200));
  bool turning = false;

  @override
  void dispose() {
    slide.dispose();
    aside.dispose();
    super.dispose();
  }

  Future<void> _slideTo(double to) async {
    slide.stop();
    final run = Tween(begin: aside.value, end: to).animate(CurvedAnimation(parent: slide, curve: Curves.easeOutCubic));
    void tick() => aside.value = run.value;
    run.addListener(tick);
    slide.reset();
    try {
      await slide.forward().orCancel;
    } on TickerCanceled {
      // a finger has taken hold of it again, or the page is gone
    }
    run.removeListener(tick);
  }

  /// To the song beside this one, its picture coming in; where there is none, back into place.
  Future<void> _turn(int by) async {
    if (turning) return;
    final music = Music.instance;
    if (music.beside(by) == null) return _slideTo(0);
    turning = true;
    await _slideTo(-by * MediaQuery.sizeOf(context).width);
    if (!mounted) return;
    aside.value = 0;
    turning = false;
    await music.skip(by);
  }

  void _draw(DragUpdateDetails d) {
    if (turning) return;
    final to = aside.value + d.delta.dx;
    // Past an end it gives way only a little.
    aside.value = Music.instance.beside(to < 0 ? 1 : -1) == null ? aside.value + d.delta.dx * .25 : to;
  }

  void _drawn(DragEndDetails d) {
    if (turning) return;
    final speed = d.primaryVelocity ?? 0, x = aside.value;
    // As on the bar: a slow, short swipe counts too, and a flick against the way it was drawn takes it back.
    if (x < 0 && speed < 400 && (x < -64 || speed < -300)) return unawaited(_turn(1));
    if (x > 0 && speed > -400 && (x > 64 || speed > 300)) return unawaited(_turn(-1));
    unawaited(_slideTo(0));
  }

  void _leave() {
    if (leaving || !mounted) return;
    leaving = true;
    Navigator.pop(context);
  }

  /// Its album, or everything by whoever sings it: the page of it, and this one makes room.
  VoidCallback? _toPage(Node song, {required bool artist}) {
    final app = App.current, show = app?.show;
    if (app == null || show == null || song.ofOthers || song.locked || !identical(app.api, Music.instance.api ?? app.api) || song.song == null) return null;
    return () {
      if (leaving) return;
      _leave();
      show((_) => SongGroupScreen.of(song, app: app, artist: artist), (top) => SongGroupScreen.isOn(top, song, artist: artist));
    };
  }

  void _let(DragEndDetails d) {
    if (down > 140 || (d.primaryVelocity ?? 0) > 500) return _leave();
    setState(() {
      down = 0;
      held = false;
    });
  }

  @override
  Widget build(BuildContext context) => GestureDetector(
        onVerticalDragStart: (_) => held = true,
        onVerticalDragUpdate: (d) => setState(() => down = (down + d.delta.dy).clamp(0, double.infinity)),
        onVerticalDragEnd: _let,
        onHorizontalDragStart: (_) => slide.stop(),
        onHorizontalDragUpdate: _draw,
        onHorizontalDragEnd: _drawn,
        onHorizontalDragCancel: () => turning ? null : unawaited(_slideTo(0)),
        child: AnimatedContainer(
          duration: Duration(milliseconds: held ? 0 : 180),
          curve: Curves.easeOut,
          transform: Matrix4.translationValues(0, down, 0),
          child: Scaffold(
            body: _Ground(
              child: ListenableBuilder(
                listenable: Listenable.merge([Music.instance, SleepTimer.instance, Favorites.instance, Offline.instance]),
                builder: (context, _) {
                  if (Music.instance.current == null) {
                    // Stopped, from the notification or with the last of the queue: nothing to show.
                    WidgetsBinding.instance.addPostFrameCallback((_) => _leave());
                    return const SizedBox();
                  }
                  return _page(context);
                },
              ),
            ),
          ),
        ),
      );

  Widget _page(BuildContext context) {
    final music = Music.instance, song = music.current!, kb = context.kb, sleep = SleepTimer.instance;
    final api = music.served(song) ? music.api : null, loved = Favorites.instance.of(song), kept = Offline.instance.isKept(song);
    final time = context.type.labelMedium?.copyWith(color: kb.muted, fontFeatures: const [FontFeature.tabularFigures()]);
    Widget below(IconData icon, String label, VoidCallback tap, {bool on = false}) => Expanded(
          child: TextButton.icon(
            onPressed: tap,
            style: TextButton.styleFrom(foregroundColor: on ? kb.ink : kb.muted, padding: const EdgeInsets.symmetric(horizontal: 4)),
            icon: Icon(icon, size: 20),
            label: Text(label, maxLines: 1, overflow: TextOverflow.ellipsis),
          ),
        );
    final sound = _Sound(key: ValueKey('${song.id} ${song.rev}'), api: api, song: song);
    return Column(children: [
      Padding(
        padding: const EdgeInsets.fromLTRB(8, 6, 8, 0),
        child: Row(children: [
          IconButton(tooltip: t('Close'), icon: const Icon(LucideIcons.chevronDown, size: 26), onPressed: _leave),
          Expanded(
            child: song.songAlbum.isEmpty
                ? const SizedBox()
                : Tap(
                    onTap: _toPage(song, artist: false),
                    borderRadius: BorderRadius.circular(12),
                    child: SizedBox(height: 44, child: Center(child: Text(t('From {album}', {'album': song.songAlbum}), textAlign: TextAlign.center, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodySmall))),
                  ),
          ),
          if (api != null) IconButton(tooltip: t('More actions'), icon: const Icon(LucideIcons.ellipsisVertical, size: 21), onPressed: () => songMenu(context, api, song)) else const SizedBox(width: 48),
        ]),
      ),
      const SizedBox(height: 8),
      // The picture as large as there is room for; what is left over goes between the parts in equal shares, and none of
      // it over the picture (the owner, 2026-12-24: empty above, and the buttons crowded below).
      Expanded(
        child: Column(mainAxisAlignment: MainAxisAlignment.spaceBetween, children: [
          Flexible(
            child: Padding(
              padding: const EdgeInsets.symmetric(horizontal: 28),
              child: AspectRatio(aspectRatio: 1, child: _Covers(music: music, aside: aside)),
            ),
          ),
          Column(mainAxisSize: MainAxisSize.min, children: [
            const SizedBox(height: 14),
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: 28),
              child: Row(children: [
                Expanded(
                  child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                    Text(song.songTitle, maxLines: 2, overflow: TextOverflow.ellipsis, style: context.type.headlineSmall),
                    if (song.songArtist.isNotEmpty)
                      Tap(
                        onTap: _toPage(song, artist: true),
                        borderRadius: BorderRadius.circular(8),
                        // More to hit than the line is high; what it takes, the room under it gives.
                        child: Padding(padding: const EdgeInsetsDirectional.only(top: 2, bottom: 10, end: 14), child: Text(song.songArtist, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodyMedium?.copyWith(color: kb.muted))),
                      ),
                  ]),
                ),
                if (api != null)
                  IconButton(
                    tooltip: loved ? t('Remove from favorites') : t('Add to favorites'),
                    icon: loved ? const Icon(Icons.favorite, size: 26, color: Color(0xFFE5484D)) : Icon(LucideIcons.heart, size: 24, color: kb.text),
                    onPressed: () => guard(context, () => Favorites.instance.toggle(api, song)),
                  ),
              ]),
            ),
            SizedBox(height: song.songArtist.isEmpty ? 10 : 0),
            StreamBuilder<Duration>(
              stream: music.positions,
              builder: (_, s) {
                final at = s.data ?? Duration.zero, all = music.length ?? Duration.zero;
                return Padding(
                  padding: const EdgeInsets.symmetric(horizontal: 6),
                  child: Column(mainAxisSize: MainAxisSize.min, children: [
                    SeekBar(position: at, duration: all, onSeek: music.seek),
                    // How far it is, and how long it runs: the slider alone said neither.
                    Padding(
                      padding: const EdgeInsets.symmetric(horizontal: 22),
                      child: LayoutBuilder(
                        builder: (_, box) => Row(children: [
                          Expanded(child: Text(formatDuration(at > all && all > Duration.zero ? all : at), maxLines: 1, style: time)),
                          ConstrainedBox(constraints: BoxConstraints(maxWidth: box.maxWidth * .56), child: sound),
                          Expanded(child: Text(all > Duration.zero ? formatDuration(all) : '', textAlign: TextAlign.end, maxLines: 1, style: time)),
                        ]),
                      ),
                    ),
                  ]),
                );
              },
            ),
          ]),
          Padding(
            padding: const EdgeInsets.symmetric(horizontal: 18, vertical: 8),
            child: Row(mainAxisAlignment: MainAxisAlignment.spaceBetween, children: [
              IconButton(tooltip: t('Shuffle'), isSelected: music.shuffled, onPressed: music.toggleShuffle, icon: Icon(LucideIcons.shuffle, size: 22, color: music.shuffled ? kb.accent : kb.muted)),
              IconButton(iconSize: 32, tooltip: t('Previous'), onPressed: music.previous, icon: const Icon(LucideIcons.skipBack)),
              Tap(
                onTap: music.toggle,
                inkOnTop: true,
                label: t(music.playing ? 'Pause' : 'Play'),
                borderRadius: BorderRadius.circular(38),
                child: Container(width: 76, height: 76, decoration: BoxDecoration(color: kb.text, shape: BoxShape.circle), child: Icon(music.playing ? LucideIcons.pause : LucideIcons.play, color: kb.bg, size: 32)),
              ),
              IconButton(iconSize: 32, tooltip: t('Next'), onPressed: music.hasNext ? () => music.beside(1) == null ? music.next() : _turn(1) : null, icon: const Icon(LucideIcons.skipForward)),
              IconButton(
                tooltip: t('Repeat'),
                isSelected: music.loop != LoopMode.off,
                onPressed: music.nextRepeat,
                icon: Icon(music.loop == LoopMode.one ? LucideIcons.repeat1 : LucideIcons.repeat, size: 22, color: music.loop == LoopMode.off ? kb.muted : kb.accent),
              ),
            ]),
          ),
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 0, 16, 14),
            child: Row(children: [
              below(LucideIcons.listMusic, t('Queue'), () => showPanel<void>(context, (_) => const QueuePanel())),
              below(LucideIcons.moon, sleep.end ? t('At its end') : sleep.on ? t('{n} min', {'n': sleep.left!}) : t('Sleep'), () => showSleep(context), on: sleep.on),
              if (api != null) below(kept ? LucideIcons.circleCheck : LucideIcons.cloudDownload, kept ? t('On this phone') : t('Offline'), () => keepOffline(context, api, song, ask: true), on: kept),
            ]),
          ),
        ]),
      ),
    ]);
  }
}

/// How the song is written down, small between the two times (issue #4). Nothing until it is known, and nothing moves then.
class _Sound extends StatefulWidget {
  const _Sound({super.key, required this.api, required this.song});
  final Api? api;
  final Node song;
  @override
  State<_Sound> createState() => _SoundState();
}

class _SoundState extends State<_Sound> {
  late SongSound? sound = SongSounds.known(widget.song);

  @override
  void initState() {
    super.initState();
    if (sound != null) return;
    unawaited(SongSounds.of(widget.song.locked ? null : widget.api, widget.song).then((s) => mounted ? setState(() => sound = s) : null));
  }

  @override
  Widget build(BuildContext context) => sound == null
      ? const SizedBox()
      : FittedBox(
          fit: BoxFit.scaleDown,
          child: Text(sound!.line, key: const ValueKey('song-sound'), maxLines: 1, style: context.type.labelSmall?.copyWith(color: context.kb.muted, fontFeatures: const [FontFeature.tabularFigures()])),
        );
}

/// The picture of the song, and those of the songs beside it, which come in as they are drawn along.
class _Covers extends StatelessWidget {
  const _Covers({required this.music, required this.aside});
  final Music music;
  final ValueNotifier<double> aside;

  @override
  Widget build(BuildContext context) => LayoutBuilder(builder: (context, box) {
        final wide = MediaQuery.sizeOf(context).width, side = box.biggest.shortestSide;
        final places = {0: music.index, 1: music.beside(1), -1: music.beside(-1)};
        return OverflowBox(
          maxWidth: wide,
          child: ValueListenableBuilder(
            valueListenable: aside,
            builder: (context, x, _) => Stack(alignment: Alignment.center, clipBehavior: Clip.none, children: [
              for (final MapEntry(key: by, value: at) in places.entries)
                // Those beside it only once they are drawn in, and then the one that is seen.
                if (at != null && at < music.queue.length && (by == 0 || x * by < 0))
                  Transform.translate(
                    key: ValueKey('at-$at${by == 0 ? '' : by}'),
                    offset: Offset(x + by * wide, 0),
                    child: SizedBox.square(key: ValueKey('cover-$by'), dimension: side, child: SongCover(api: music.api, node: music.queue[at], radius: 22)),
                  ),
            ]),
          ),
        );
      });
}

/// The songs that come, in the order they will: one tapped plays, one can be taken out, and drawn to another place.
class QueuePanel extends StatefulWidget {
  const QueuePanel({super.key});
  @override
  State<QueuePanel> createState() => _QueuePanelState();
}

class _QueuePanelState extends State<QueuePanel> {
  static const row = 58.0;
  // Opens at the one that plays, with the one before it in sight.
  late final list = ScrollController(initialScrollOffset: (Music.instance.order.indexOf(Music.instance.index) - 1).clamp(0, 1 << 30) * row);

  @override
  void dispose() {
    list.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final music = Music.instance, kb = context.kb;
    return ListenableBuilder(
      listenable: music,
      builder: (context, _) {
        final order = [for (final i in music.order) if (i < music.queue.length) i];
        return Column(mainAxisSize: MainAxisSize.min, children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(Gap.screen, 0, 10, 4),
            child: Row(children: [
              Expanded(child: Text(t('Queue'), style: context.type.titleMedium)),
              Text(songCount(order.length), style: context.type.bodySmall),
              const SizedBox(width: 6),
              TextButton(
                onPressed: () {
                  Navigator.pop(context);
                  music.stop();
                },
                child: Text(t('Stop')),
              ),
            ]),
          ),
          Flexible(
            child: DragList(
              controller: list,
              shrinkWrap: order.length < 12,
              extent: row,
              count: order.length,
              onMove: music.move,
              row: (_, i) {
                final at = order[i], s = music.queue[at], plays = at == music.index;
                return InkWell(
                  onTap: () => music.jump(at),
                  child: Padding(
                    padding: const EdgeInsetsDirectional.only(end: 6),
                    child: Row(children: [
                      SizedBox(key: ValueKey('queue-grip-${s.id}'), width: 46, height: row, child: Icon(LucideIcons.gripVertical, size: 20, color: kb.faint, semanticLabel: t('Drag to move'))),
                      SongCover(api: music.api, node: s, size: 42, plays: plays),
                      const SizedBox(width: 12),
                      Expanded(
                        child: Column(mainAxisAlignment: MainAxisAlignment.center, crossAxisAlignment: CrossAxisAlignment.start, children: [
                          Text(s.songTitle, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodyMedium?.copyWith(fontWeight: FontWeight.w500, color: plays ? kb.ink : null)),
                          if (s.songLine.isNotEmpty) Text(s.songLine, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodySmall),
                        ]),
                      ),
                      if (plays)
                        const SizedBox(width: 48)
                      else
                        IconButton(key: ValueKey('queue-out-${s.id}'), tooltip: t('Take out of the queue'), icon: Icon(LucideIcons.x, size: 18, color: kb.muted), onPressed: () => music.remove(at)),
                    ]),
                  ),
                );
              },
            ),
          ),
          const SizedBox(height: 10),
        ]);
      },
    );
  }
}

/// How fast films play.
Future<void> showSpeed(BuildContext context) => showPanel<void>(context, (c) => Padding(
      padding: const EdgeInsets.fromLTRB(22, 0, 22, 16),
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        Text(t('Playback speed'), style: c.type.titleMedium),
        const SizedBox(height: 12),
        Wrap(spacing: 8, runSpacing: 4, children: [
          for (final s in filmSpeeds)
            ChoiceChip(
              key: ValueKey('speed-$s'),
              showCheckmark: false,
              label: Text(speedName(s)),
              selected: filmSpeed.value == s,
              onSelected: (_) {
                Navigator.pop(c);
                filmSpeed.value = s;
              },
            ),
        ]),
      ]),
    ));

/// After how long the sound stops by itself, for a song and for a film.
Future<void> showSleep(BuildContext context) => showPanel<void>(context, (c) {
      final sleep = SleepTimer.instance;
      Widget line(IconData icon, String label, VoidCallback act) => SheetItem(
            icon: icon,
            label: label,
            onTap: () {
              Navigator.pop(c);
              act();
            },
          );
      return SingleChildScrollView(
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          Padding(padding: const EdgeInsets.fromLTRB(22, 0, 22, 2), child: Text(t('Sleep timer'), style: c.type.titleMedium)),
          Padding(
            padding: const EdgeInsets.fromLTRB(22, 0, 22, 8),
            child: Text(sleep.end ? t('It stops at the end of this one.') : sleep.on ? t('It stops in {n} min.', {'n': sleep.left!}) : t('The sound fades and stops by itself.'), style: c.type.bodySmall),
          ),
          for (final n in const [15, 30, 45, 60]) line(LucideIcons.moon, t('{n} minutes', {'n': n}), () => sleep.after(Duration(minutes: n))),
          line(LucideIcons.circleStop, t('At the end of this one'), sleep.atEnd),
          const OwnSleep(),
          if (sleep.on) line(LucideIcons.x, t('Turn off'), sleep.off),
          const SizedBox(height: 8),
        ]),
      );
    });

/// A time of one's own (the owner, 2026-12-24): by the bar, or written in minutes or hours. Last time's stands there.
class OwnSleep extends StatefulWidget {
  const OwnSleep({super.key});
  @override
  State<OwnSleep> createState() => _OwnSleepState();
}

class _OwnSleepState extends State<OwnSleep> {
  static const _kept = 'sleep-own', most = 180, longest = 24 * 60; // the bar's end, and what can be written
  final field = TextEditingController();
  int? minutes = 90;
  bool hours = false;

  @override
  void initState() {
    super.initState();
    _say();
    SharedPreferences.getInstance().then((p) {
      final was = p.getInt(_kept);
      if (was == null || !mounted) return;
      setState(() => minutes = was);
      _say();
    });
  }

  @override
  void dispose() {
    field.dispose();
    super.dispose();
  }

  void _say() {
    final m = minutes;
    field.text = m == null ? '' : hours ? (m / 60).toStringAsFixed(2).replaceFirst(RegExp(r'\.?0+$'), '') : '$m';
  }

  void _written(String s) {
    final n = double.tryParse(s.trim().replaceAll(',', '.'));
    final m = n == null ? null : (hours ? n * 60 : n).round();
    setState(() => minutes = m == null || m < 1 || m > longest ? null : m);
  }

  void _start() {
    final m = minutes!;
    SharedPreferences.getInstance().then((p) => p.setInt(_kept, m));
    Navigator.pop(context);
    SleepTimer.instance.after(Duration(minutes: m));
  }

  @override
  Widget build(BuildContext context) {
    final kb = context.kb, m = minutes;
    final ends = m == null ? null : TimeOfDay.fromDateTime(DateTime.now().add(Duration(minutes: m)));
    return Container(
      margin: const EdgeInsets.fromLTRB(16, 8, 16, 6),
      padding: const EdgeInsets.fromLTRB(16, 14, 16, 14),
      decoration: BoxDecoration(color: kb.raised, borderRadius: BorderRadius.circular(18)),
      child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        Row(children: [
          Expanded(child: Text(t('Your own time'), style: context.type.titleSmall)),
          if (ends != null) Text(t('Until {time}', {'time': MaterialLocalizations.of(context).formatTimeOfDay(ends, alwaysUse24HourFormat: MediaQuery.alwaysUse24HourFormatOf(context))}), style: context.type.bodySmall),
        ]),
        const SizedBox(height: 12),
        Row(children: [
          SizedBox(
            width: 104,
            child: TextField(
              key: const ValueKey('sleep-own'),
              controller: field,
              keyboardType: const TextInputType.numberWithOptions(decimal: true),
              textAlign: TextAlign.center,
              style: context.type.headlineSmall?.copyWith(fontFeatures: const [FontFeature.tabularFigures()]),
              decoration: InputDecoration(isDense: true, filled: true, fillColor: kb.surface, contentPadding: const EdgeInsets.symmetric(vertical: 10), semanticCounterText: ''),
              onChanged: _written,
              onSubmitted: (_) => minutes == null ? null : _start(),
            ),
          ),
          const SizedBox(width: 12),
          Expanded(
            child: SegmentedButton<bool>(
              showSelectedIcon: false,
              segments: [ButtonSegment(value: false, label: Text(t('minutes'))), ButtonSegment(value: true, label: Text(t('hours')))],
              selected: {hours},
              onSelectionChanged: (v) {
                setState(() => hours = v.first);
                _say();
              },
            ),
          ),
        ]),
        const SizedBox(height: 14),
        SleepBar(
          key: const ValueKey('sleep-bar'),
          minutes: (m ?? 0).clamp(0, most),
          most: most,
          onChanged: (n) {
            setState(() => minutes = n);
            _say();
          },
        ),
        const SizedBox(height: 14),
        FilledButton.icon(
          key: const ValueKey('sleep-start'),
          onPressed: m == null ? null : _start,
          icon: const Icon(LucideIcons.moon, size: 18),
          label: Text(t('Stop after {time}', {'time': m == null ? '…' : m < 60 ? t('{n} min', {'n': m}) : m % 60 == 0 ? t('{n} h', {'n': m ~/ 60}) : t('{h} h {m} min', {'h': m ~/ 60, 'm': m % 60})})),
        ),
      ]),
    );
  }
}

/// The bar of the time: thick, from evening into night, the moon where the finger is.
class SleepBar extends StatelessWidget {
  const SleepBar({super.key, required this.minutes, required this.most, required this.onChanged});
  final int minutes, most;
  final ValueChanged<int> onChanged;
  static const _knob = 34.0, _step = 5;

  @override
  Widget build(BuildContext context) {
    final kb = context.kb, back = Directionality.of(context) == TextDirection.rtl;
    void to(int n) {
      n = n.clamp(_step, most);
      if (n == minutes) return;
      HapticFeedback.selectionClick();
      onChanged(n);
    }

    return LayoutBuilder(builder: (context, box) {
      final room = box.maxWidth - _knob, at = room * minutes / most;
      void touch(Offset p) => to((((back ? box.maxWidth - p.dx : p.dx) - _knob / 2) / room * most / _step).round() * _step);
      return Semantics(
        slider: true,
        label: t('Sleep timer'),
        value: t('{n} minutes', {'n': minutes}),
        increasedValue: t('{n} minutes', {'n': (minutes + _step).clamp(_step, most)}),
        decreasedValue: t('{n} minutes', {'n': (minutes - _step).clamp(_step, most)}),
        onIncrease: () => to(minutes + _step),
        onDecrease: () => to(minutes - _step),
        child: GestureDetector(
          behavior: HitTestBehavior.opaque,
          onTapDown: (d) => touch(d.localPosition),
          onHorizontalDragStart: (d) => touch(d.localPosition),
          onHorizontalDragUpdate: (d) => touch(d.localPosition),
          child: Column(children: [
            SizedBox(
              height: _knob,
              child: Stack(children: [
                Positioned.fill(top: 9, bottom: 9, child: DecoratedBox(decoration: BoxDecoration(color: kb.line, borderRadius: BorderRadius.circular(8)))),
                PositionedDirectional(
                  start: 0,
                  top: 9,
                  bottom: 9,
                  width: at + _knob / 2,
                  child: DecoratedBox(decoration: BoxDecoration(gradient: const LinearGradient(begin: AlignmentDirectional.centerStart, end: AlignmentDirectional.centerEnd, colors: [Color(0xFFF0803A), Color(0xFFD9437A), Color(0xFF6A4FF0)]), borderRadius: BorderRadius.circular(8))),
                ),
                PositionedDirectional(
                  start: at,
                  top: 0,
                  child: Container(
                    width: _knob,
                    height: _knob,
                    decoration: const BoxDecoration(color: Colors.white, shape: BoxShape.circle, boxShadow: [BoxShadow(color: Colors.black38, blurRadius: 8, offset: Offset(0, 2))]),
                    child: const Icon(LucideIcons.moon, size: 17, color: Color(0xFF4A35B8)),
                  ),
                ),
              ]),
            ),
            const SizedBox(height: 4),
            Row(mainAxisAlignment: MainAxisAlignment.spaceBetween, children: [
              for (final n in [0, 60, 120, 180]) Text(n == 0 ? '0' : t('{n} h', {'n': n ~/ 60}), style: context.type.labelSmall?.copyWith(color: kb.faint)),
            ]),
          ]),
        ),
      );
    });
  }
}

/// The page's ground: a little of the cover's colours, from above (the owner, 2026-12-24: all of it grey was cold).
class _Ground extends StatelessWidget {
  const _Ground({required this.child});
  final Widget child;

  @override
  Widget build(BuildContext context) => ListenableBuilder(
        listenable: Listenable.merge([Music.instance, CoverColours.instance]),
        builder: (context, page) {
          final song = Music.instance.shown, pictured = song?.song?.cover ?? false;
          // Without a picture there is nothing to take a colour from: a little of the theme's.
          final (light, deep) = pictured ? CoverColours.instance.of(Music.instance.api, song) : (context.kb.accent, context.kb.accent);
          final (top, middle) = pictured ? (.42, .2) : (.2, .08);
          final ground = Theme.of(context).scaffoldBackgroundColor;
          return AnimatedContainer(
            duration: const Duration(milliseconds: 400),
            decoration: BoxDecoration(
              gradient: LinearGradient(begin: Alignment.topCenter, end: Alignment.bottomCenter, colors: [Color.lerp(ground, light, top)!, Color.lerp(ground, deep, middle)!, ground], stops: const [0, .5, .95]),
            ),
            child: SafeArea(child: page!),
          );
        },
        child: child,
      );
}
