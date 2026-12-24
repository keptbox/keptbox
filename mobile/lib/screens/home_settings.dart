import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../home_layout.dart';
import '../i18n.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'shell.dart' show navRoom;

/// What Home shows and in which order, and Mine's tiles (K1744, K1746): a switch for each, and a handle to
/// drag it up or down. Seen at once on Home behind it.
class HomeSettingsScreen extends StatelessWidget {
  const HomeSettingsScreen({super.key});

  static (IconData, String, String?) part(String id) => switch (id) {
        'search' => (LucideIcons.search, t('Search bar'), t('Searches everything in KeptBox')),
        'space' => (LucideIcons.hardDrive, t('Space used'), t('How full your server is')),
        'photos' => (LucideIcons.images, t('Photos on KeptBox'), t('The newest few, and how many there are')),
        'latest' => (LucideIcons.fileClock, t('Added to KeptBox'), t('The newest files that are not photos')),
        'mine' => (LucideIcons.layoutGrid, t('Mine'), t('Your tiles, chosen below')),
        'server' => (LucideIcons.server, t('On your server'), t('What takes the room, by kind')),
        'memories' => (LucideIcons.history, t('On this day'), t('Photos from this date in earlier years')),
        'albums' => (LucideIcons.bookImage, t('Albums'), t('Yours and those shared with you')),
        'people' => (LucideIcons.users, t('People'), t('Faces found in your photos')),
        'favorites' => (LucideIcons.heart, t('Favorites'), t('A few with a heart')),
        'shared' => (LucideIcons.userRound, t('Shared with me'), t('The newest others shared')),
        'recent' => (LucideIcons.clock, t('Recent'), t('What changed last')),
        _ => (LucideIcons.circle, id, null),
      };

  static (IconData, String) tile(String id) => switch (id) {
        'favorites' => (LucideIcons.heart, t('Favorites')),
        'phone' => (LucideIcons.smartphone, t('On this phone')),
        'music' => (LucideIcons.music, t('Music')),
        'vault' => (LucideIcons.lock, t('Vault')),
        'locked' => (LucideIcons.folderLock, t('Locked folder')),
        'trash' => (LucideIcons.trash2, t('Trash')),
        'albums' => (LucideIcons.bookImage, t('Albums')),
        'people' => (LucideIcons.users, t('People')),
        'shared' => (LucideIcons.userRound, t('Shared with me')),
        'links' => (LucideIcons.link, t('Shared links')),
        'recent' => (LucideIcons.history, t('Recent')),
        'transfers' => (LucideIcons.arrowUpDown, t('Jobs')),
        'cleanup' => (LucideIcons.brushCleaning, t('Clean up')),
        'map' => (LucideIcons.map, t('Map')),
        _ => (LucideIcons.circle, id),
      };

  static String _place(String id) => switch (id) {
        'mine' => t('Inside Mine'),
        'server' => t('Inside On your server'),
        _ => t('By itself, where you drag it'),
      };

  Future<void> _choosePlace(BuildContext context) async {
    final layout = HomeLayout.instance;
    final to = await showPanel<String>(
      context,
      (c) => Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        Padding(padding: const EdgeInsets.fromLTRB(22, 2, 22, 8), child: Text(t('Search bar'), style: c.type.titleMedium)),
        for (final (id, icon) in const [('own', LucideIcons.rectangleHorizontal), ('mine', LucideIcons.layoutGrid), ('server', LucideIcons.server)])
          SheetItem(icon: layout.searchIn == id ? LucideIcons.check : icon, label: _place(id), onTap: () => Navigator.pop(c, id)),
        const SizedBox(height: 8),
      ]),
    );
    if (to == null) return;
    await layout.putSearch(to);
    if (!layout.shows('search')) await layout.turnPart('search', true); // chosen, so wanted
  }

  @override
  Widget build(BuildContext context) {
    final layout = HomeLayout.instance;
    return Scaffold(
      appBar: AppBar(
        title: Text(t('Home')),
        actions: [
          TextButton(
            key: const ValueKey('home-reset'),
            onPressed: layout.reset,
            child: Text(t('Back to default')),
          ),
        ],
      ),
      body: ListenableBuilder(
        listenable: layout,
        builder: (context, _) => CustomScrollView(slivers: [
          SliverToBoxAdapter(child: layoutHeading(context, t('Parts of Home'), t('Switch them on or off, and drag them into the order you want.'))),
          SliverReorderableList(
            key: const ValueKey('home-parts'),
            itemCount: layout.parts.length,
            onReorderItem: layout.movePart,
            itemBuilder: (c, i) {
              final (id, on) = layout.parts[i];
              final (icon, title, below) = part(id);
              // The search bar has a place of its own too: a tap chooses it.
              if (id == 'search') return layoutRow(c, i, 'part-$id', on, icon, title, _place(layout.searchIn), (v) => layout.turnPart(id, v), tap: () => _choosePlace(context));
              return layoutRow(c, i, 'part-$id', on, icon, title, below, (v) => layout.turnPart(id, v));
            },
          ),
          SliverToBoxAdapter(child: layoutHeading(context, t('Tiles of Mine'), t('Two to a row, in this order.'))),
          SliverReorderableList(
            key: const ValueKey('home-tiles'),
            itemCount: layout.tiles.length,
            onReorderItem: layout.moveTile,
            itemBuilder: (c, i) {
              final (id, on) = layout.tiles[i];
              final (icon, title) = tile(id);
              return layoutRow(c, i, 'tile-$id', on, icon, title, null, (v) => layout.turnTile(id, v));
            },
          ),
          SliverToBoxAdapter(child: SizedBox(height: navRoom(context) + 24)), // clear of the bottom bar, which stays under it
        ]),
      ),
    );
  }
}

/// A heading on the pages that arrange Home and Albums, with what is done below it.
Widget layoutHeading(BuildContext context, String text, String below) => Padding(
      padding: const EdgeInsets.fromLTRB(Gap.screen, 18, Gap.screen, 6),
      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
        Text(text, style: context.type.titleSmall?.copyWith(color: context.kb.muted)),
        Text(below, style: context.type.bodySmall),
      ]),
    );

/// One part there: a handle to drag it by, and its switch.
Widget layoutRow(BuildContext context, int i, String id, bool on, IconData icon, String title, String? below, void Function(bool) turn, {VoidCallback? tap}) => Material(
      key: ValueKey(id),
      color: Colors.transparent,
      child: ListTile(
        contentPadding: const EdgeInsetsDirectional.only(start: 4, end: Gap.screen),
        leading: Row(mainAxisSize: MainAxisSize.min, children: [
          ReorderableDragStartListener(index: i, child: Padding(padding: const EdgeInsets.all(10), child: Icon(LucideIcons.gripVertical, size: 20, color: context.kb.faint, semanticLabel: t('Drag to move')))),
          Icon(icon, size: 20, color: on ? context.kb.accent : context.kb.faint),
        ]),
        title: Text(title),
        subtitle: below == null ? null : Text(below, maxLines: 1, overflow: TextOverflow.ellipsis),
        trailing: Switch(value: on, onChanged: turn),
        onTap: tap ?? () => turn(!on),
      ),
    );
