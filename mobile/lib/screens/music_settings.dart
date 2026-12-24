import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../i18n.dart';
import '../music_layout.dart';
import 'home_settings.dart' show layoutHeading, layoutRow;
import 'shell.dart' show navRoom;

/// What the first page of Music shows over the songs (ADR 0097), made as Home's own page is.
class MusicSettingsScreen extends StatelessWidget {
  const MusicSettingsScreen({super.key});

  static (IconData, String) name(String id) => switch (id) {
        'tiles' => (LucideIcons.layoutGrid, t('Quick tiles')),
        'albums' => (LucideIcons.disc3, t('Albums')),
        'artists' => (LucideIcons.micVocal, t('Artists')),
        'folders' => (LucideIcons.folder, t('Folders')),
        'shuffle' => (LucideIcons.shuffle, t('Shuffle')),
        'loved' => (LucideIcons.heart, t('Favorites')),
        'week' => (LucideIcons.sparkles, t('Mix of the week')),
        'new' => (LucideIcons.clock, t('Recently added')),
        'most' => (LucideIcons.flame, t('Most played')),
        'played' => (LucideIcons.history, t('Recently played')),
        _ => (LucideIcons.circle, id),
      };

  @override
  Widget build(BuildContext context) {
    final layout = MusicLayout.instance;
    return Scaffold(
      appBar: AppBar(
        title: Text(t('Music')),
        actions: [TextButton(key: const ValueKey('music-reset'), onPressed: layout.reset, child: Text(t('Back to default')))],
      ),
      body: ListenableBuilder(
        listenable: layout,
        builder: (context, _) => CustomScrollView(slivers: [
          SliverToBoxAdapter(child: layoutHeading(context, t('Before your songs'), t('Switch them on or off, and drag them into the order you want.'))),
          SliverReorderableList(
            key: const ValueKey('music-parts'),
            itemCount: layout.parts.length,
            onReorderItem: layout.movePart,
            itemBuilder: (c, i) {
              final (id, on) = layout.parts[i];
              final (icon, title) = name(id);
              return layoutRow(c, i, 'part-$id', on, icon, title, id == 'tiles' ? t('Your tiles, chosen below') : null, (v) => layout.turnPart(id, v));
            },
          ),
          SliverToBoxAdapter(child: layoutHeading(context, t('Quick tiles'), t('Two to a row, in this order.'))),
          SliverReorderableList(
            key: const ValueKey('music-tiles'),
            itemCount: layout.tiles.length,
            onReorderItem: layout.moveTile,
            itemBuilder: (c, i) {
              final (id, on) = layout.tiles[i];
              final (icon, title) = name(id);
              return layoutRow(c, i, 'tile-$id', on, icon, title, null, (v) => layout.turnTile(id, v));
            },
          ),
          SliverToBoxAdapter(child: SizedBox(height: navRoom(context) + 24)),
        ]),
      ),
    );
  }
}
