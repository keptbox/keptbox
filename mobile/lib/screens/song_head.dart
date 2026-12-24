import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../api.dart';
import '../audio.dart';
import '../i18n.dart';
import '../ui/cover_colours.dart';
import '../ui/theme.dart';
import '../ui/vinyl.dart';
import '../ui/widgets.dart';
import 'viewer.dart' show playSongs;

/// Above the songs of an album, an artist or a mix: the sleeve with its record half out of it, on a ground of the
/// sleeve's own colours, and the buttons that play it. The record turns while one of these songs plays.
class SongsHead extends StatelessWidget {
  const SongsHead({super.key, required this.api, required this.cover, required this.title, required this.line, required this.count, required this.songs, this.of, this.colours, this.actions = const []});
  final Api api;
  final Widget cover;
  final String title, line, count;
  final List<Node> songs;
  final Node? of; // the song whose picture the colours are of
  final (Color, Color)? colours; // of a page that has its own
  final List<Widget> actions;

  static const sleeve = 176.0, out = 64.0;

  @override
  Widget build(BuildContext context) => ListenableBuilder(
        listenable: Listenable.merge([CoverColours.instance, Music.instance]),
        builder: (context, _) {
          final kb = context.kb, music = Music.instance;
          // These and no others: a song of the album among all songs is not the album.
          final on = music.queue.length == songs.length && songs.any((s) => s.id == music.shown?.id), plays = on && music.playing;
          final (light, deep) = colours ?? CoverColours.instance.of(api, of, name: title);
          final ground = Theme.of(context).scaffoldBackgroundColor;
          return DecoratedBox(
            decoration: BoxDecoration(
              gradient: LinearGradient(begin: Alignment.topCenter, end: Alignment.bottomCenter, colors: [Color.lerp(ground, deep, .62)!, Color.lerp(ground, deep, .24)!, ground], stops: const [0, .6, 1]),
            ),
            child: Padding(
              padding: EdgeInsets.fromLTRB(Gap.screen, MediaQuery.paddingOf(context).top + 4, Gap.screen, 6),
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                Center(
                  child: SizedBox(
                    width: sleeve + out,
                    height: sleeve,
                    child: Stack(children: [
                      PositionedDirectional(end: 0, top: 5, child: SizedBox.square(dimension: sleeve - 10, child: Vinyl(name: title, colours: (light, deep)))),
                      PositionedDirectional(
                        start: 0,
                        top: 0,
                        child: DecoratedBox(
                          decoration: const BoxDecoration(boxShadow: [BoxShadow(color: Color(0x66000000), blurRadius: 14, offset: Offset(2, 4))]),
                          child: SizedBox.square(dimension: sleeve, child: cover),
                        ),
                      ),
                    ]),
                  ),
                ),
                const SizedBox(height: 18),
                Row(crossAxisAlignment: CrossAxisAlignment.end, children: [
                  Expanded(
                    child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                      Text(title, maxLines: 2, overflow: TextOverflow.ellipsis, style: context.type.headlineMedium?.copyWith(fontWeight: FontWeight.w700)),
                      if (line.isNotEmpty) Padding(padding: const EdgeInsets.only(top: 3), child: Text(line, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodyMedium?.copyWith(color: kb.text))),
                      const SizedBox(height: 3),
                      Text(count, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodySmall),
                    ]),
                  ),
                  ...actions,
                  IconButton(key: const ValueKey('songs-shuffle'), tooltip: t('Shuffle'), iconSize: 23, onPressed: songs.isEmpty ? null : () => playSongs(context, api, songs, null, shuffle: true), icon: const Icon(LucideIcons.shuffle)),
                  const SizedBox(width: 4),
                  RoundPlay(
                    colours: (light, deep),
                    playing: plays,
                    onTap: songs.isEmpty ? null : () => on ? music.toggle() : playSongs(context, api, songs, null, shuffle: false),
                  ),
                ]),
              ]),
            ),
          );
        },
      );
}

/// Play, round and in the colours of what it plays.
class RoundPlay extends StatelessWidget {
  const RoundPlay({super.key, required this.colours, required this.onTap, this.playing = false, this.size = 56});
  final (Color, Color) colours;
  final VoidCallback? onTap;
  final bool playing;
  final double size;

  @override
  Widget build(BuildContext context) => Tap(
        key: const ValueKey('songs-play'),
        label: playing ? t('Pause') : t('Play'),
        inkOnTop: true,
        borderRadius: BorderRadius.circular(size),
        onTap: onTap,
        child: Container(
          width: size,
          height: size,
          decoration: BoxDecoration(shape: BoxShape.circle, gradient: LinearGradient(begin: Alignment.topLeft, end: Alignment.bottomRight, colors: [colours.$1, colours.$2])),
          child: Icon(playing ? Icons.pause_rounded : Icons.play_arrow_rounded, size: size * .56, color: const Color(0xFF14151A)),
        ),
      );
}

/// The bar over such a page: clear at first, with the ground and the name once the head has gone up under it.
class SongsBar extends StatelessWidget implements PreferredSizeWidget {
  const SongsBar({super.key, required this.list, required this.title, this.actions = const []});
  final ScrollController list;
  final String title;
  final List<Widget> actions;

  @override
  Size get preferredSize => const Size.fromHeight(kToolbarHeight);

  @override
  Widget build(BuildContext context) => ListenableBuilder(
        listenable: list,
        builder: (context, _) {
          final at = list.positions.length == 1 && list.position.hasPixels ? list.offset : 0.0, there = ((at - 150) / 60).clamp(0.0, 1.0);
          return AppBar(
            backgroundColor: Theme.of(context).scaffoldBackgroundColor.withValues(alpha: there),
            scrolledUnderElevation: 0,
            title: Opacity(opacity: there, child: Text(title, maxLines: 1, overflow: TextOverflow.ellipsis)),
            actions: actions,
          );
        },
      );
}
