import 'dart:async';

import 'package:flutter/material.dart';
import 'package:just_audio/just_audio.dart' show LoopMode;
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../film_places.dart';
import '../audio.dart';
import '../favorites.dart';
import '../i18n.dart';
import '../offline.dart';
import '../songs.dart';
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

class _NowPlayingState extends State<NowPlaying> {
  double down = 0; // how far a finger has drawn the page down
  bool held = false, leaving = false;

  void _leave() {
    if (leaving || !mounted) return;
    leaving = true;
    Navigator.pop(context);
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
        child: AnimatedContainer(
          duration: Duration(milliseconds: held ? 0 : 180),
          curve: Curves.easeOut,
          transform: Matrix4.translationValues(0, down, 0),
          child: Scaffold(
            body: SafeArea(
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
    return Column(children: [
      Padding(
        padding: const EdgeInsets.fromLTRB(8, 6, 8, 0),
        child: Row(children: [
          IconButton(tooltip: t('Close'), icon: const Icon(LucideIcons.chevronDown, size: 26), onPressed: _leave),
          Expanded(child: Text(song.songAlbum.isEmpty ? '' : t('From {album}', {'album': song.songAlbum}), textAlign: TextAlign.center, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodySmall)),
          if (api != null) IconButton(tooltip: t('More actions'), icon: const Icon(LucideIcons.ellipsisVertical, size: 21), onPressed: () => songMenu(context, api, song)) else const SizedBox(width: 48),
        ]),
      ),
      Expanded(
        child: Padding(
          padding: const EdgeInsets.fromLTRB(28, 14, 28, 18),
          child: Center(
            child: AspectRatio(
              aspectRatio: 1,
              child: AnimatedSwitcher(duration: const Duration(milliseconds: 220), child: SongCover(key: ValueKey(song.id), api: music.api, node: song, radius: 22)),
            ),
          ),
        ),
      ),
      Padding(
        padding: const EdgeInsets.symmetric(horizontal: 28),
        child: Row(children: [
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
              Text(song.songTitle, maxLines: 2, overflow: TextOverflow.ellipsis, style: context.type.headlineSmall),
              if (song.songArtist.isNotEmpty) Text(song.songArtist, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodyMedium?.copyWith(color: kb.muted)),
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
      const SizedBox(height: 10),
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
                child: Row(mainAxisAlignment: MainAxisAlignment.spaceBetween, children: [
                  Text(formatDuration(at > all && all > Duration.zero ? all : at), style: time),
                  Text(all > Duration.zero ? formatDuration(all) : '', style: time),
                ]),
              ),
            ]),
          );
        },
      ),
      const SizedBox(height: 6),
      Padding(
        padding: const EdgeInsets.symmetric(horizontal: 18),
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
          IconButton(iconSize: 32, tooltip: t('Next'), onPressed: music.hasNext ? music.next : null, icon: const Icon(LucideIcons.skipForward)),
          IconButton(
            tooltip: t('Repeat'),
            isSelected: music.loop != LoopMode.off,
            onPressed: music.nextRepeat,
            icon: Icon(music.loop == LoopMode.one ? LucideIcons.repeat1 : LucideIcons.repeat, size: 22, color: music.loop == LoopMode.off ? kb.muted : kb.accent),
          ),
        ]),
      ),
      Padding(
        padding: const EdgeInsets.fromLTRB(16, 14, 16, 14),
        child: Row(children: [
          below(LucideIcons.listMusic, t('Queue'), () => showPanel<void>(context, (_) => const QueuePanel())),
          below(LucideIcons.moon, sleep.end ? t('At its end') : sleep.on ? t('{n} min', {'n': sleep.left!}) : t('Sleep'), () => showSleep(context), on: sleep.on),
          if (api != null) below(kept ? LucideIcons.circleCheck : LucideIcons.cloudDownload, kept ? t('On this phone') : t('Offline'), () => keepOffline(context, api, song, ask: true), on: kept),
        ]),
      ),
    ]);
  }
}

/// The songs that come, in the order they will: one tapped plays, and one can be taken out.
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
            child: ListView.builder(
              controller: list,
              shrinkWrap: order.length < 12,
              itemExtent: row,
              itemCount: order.length,
              itemBuilder: (_, i) {
                final at = order[i], s = music.queue[at], plays = at == music.index;
                return InkWell(
                  onTap: () => music.jump(at),
                  child: Padding(
                    padding: const EdgeInsetsDirectional.only(start: Gap.screen, end: 6),
                    child: Row(children: [
                      SongCover(api: music.api, node: s, size: 42),
                      const SizedBox(width: 12),
                      Expanded(
                        child: Column(mainAxisAlignment: MainAxisAlignment.center, crossAxisAlignment: CrossAxisAlignment.start, children: [
                          Text(s.songTitle, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodyMedium?.copyWith(fontWeight: FontWeight.w500, color: plays ? kb.ink : null)),
                          if (s.songLine.isNotEmpty) Text(s.songLine, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodySmall),
                        ]),
                      ),
                      if (plays)
                        Padding(padding: const EdgeInsets.all(14), child: Icon(LucideIcons.audioLines, size: 20, color: kb.accent, semanticLabel: t('Playing now')))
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
      return Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        Padding(padding: const EdgeInsets.fromLTRB(22, 0, 22, 2), child: Text(t('Sleep timer'), style: c.type.titleMedium)),
        Padding(
          padding: const EdgeInsets.fromLTRB(22, 0, 22, 8),
          child: Text(sleep.end ? t('It stops at the end of this one.') : sleep.on ? t('It stops in {n} min.', {'n': sleep.left!}) : t('The sound fades and stops by itself.'), style: c.type.bodySmall),
        ),
        for (final n in const [15, 30, 45, 60, 90]) line(LucideIcons.moon, t('{n} minutes', {'n': n}), () => sleep.after(Duration(minutes: n))),
        line(LucideIcons.circleStop, t('At the end of this one'), sleep.atEnd),
        if (sleep.on) line(LucideIcons.x, t('Turn off'), sleep.off),
        const SizedBox(height: 8),
      ]);
    });
