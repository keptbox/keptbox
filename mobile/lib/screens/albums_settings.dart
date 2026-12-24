import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../albums_layout.dart';
import '../i18n.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'home_settings.dart' show layoutHeading, layoutRow;
import 'shell.dart' show navRoom;

/// How the Albums page looks and the boxes before one's albums (ADR 0084), made as Home's own page is. Opened from the end of
/// Albums and from Style.
class AlbumsSettingsScreen extends StatelessWidget {
  const AlbumsSettingsScreen({super.key});

  static (IconData, String) box(String id) => switch (id) {
        'people' => (LucideIcons.users, t('People')),
        'shared' => (LucideIcons.userRound, t('Shared albums')),
        'phone' => (LucideIcons.smartphone, t('On this phone')),
        'favorites' => (LucideIcons.heart, t('Favorites')),
        'map' => (LucideIcons.map, t('Map')),
        'locked' => (LucideIcons.folderLock, t('Locked folder')),
        _ => (LucideIcons.circle, id),
      };

  @override
  Widget build(BuildContext context) {
    final layout = AlbumsLayout.instance;
    return Scaffold(
      appBar: AppBar(
        title: Text(t('Albums')),
        actions: [TextButton(key: const ValueKey('albums-reset'), onPressed: layout.reset, child: Text(t('Back to default')))],
      ),
      body: ListenableBuilder(
        listenable: layout,
        builder: (context, _) => CustomScrollView(slivers: [
          SliverToBoxAdapter(child: layoutHeading(context, t('Look'), t('How you go between your albums, this phone\'s and the shared ones.'))),
          SliverToBoxAdapter(
            child: Padding(
              padding: const EdgeInsets.fromLTRB(Gap.screen, 8, Gap.screen, 8),
              child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
                for (final (look, label) in [(AlbumsLook.bar, t('A bar at the bottom')), (AlbumsLook.menu, t('A menu in the title'))]) ...[
                  if (look != AlbumsLook.bar) const SizedBox(width: 14),
                  Expanded(
                    child: Semantics(
                      selected: layout.look == look,
                      child: Tap(
                        key: ValueKey('albums-look-${look.name}'),
                        label: label,
                        inkOnTop: true,
                        borderRadius: BorderRadius.circular(16),
                        onTap: () => layout.choose(look),
                        child: Column(children: [
                          _Drawn(look, on: layout.look == look),
                          const SizedBox(height: 8),
                          Text(label, textAlign: TextAlign.center, style: context.type.labelLarge),
                          const SizedBox(height: 4),
                        ]),
                      ),
                    ),
                  ),
                ],
              ]),
            ),
          ),
          SliverToBoxAdapter(child: layoutHeading(context, t('Boxes before your albums'), t('Switch them on or off, and drag them into the order you want.'))),
          SliverReorderableList(
            key: const ValueKey('albums-boxes'),
            itemCount: layout.boxes.length,
            onReorderItem: layout.move,
            itemBuilder: (c, i) {
              final (id, on) = layout.boxes[i];
              final (icon, title) = box(id);
              return layoutRow(c, i, 'box-$id', on, icon, title, null, (v) => layout.turn(id, v));
            },
          ),
          SliverToBoxAdapter(child: SizedBox(height: navRoom(context) + 24)),
        ]),
      ),
    );
  }
}

/// The page in small, as it is with [look].
class _Drawn extends StatelessWidget {
  const _Drawn(this.look, {required this.on});
  final AlbumsLook look;
  final bool on;

  @override
  Widget build(BuildContext context) {
    final kb = context.kb, bar = look == AlbumsLook.bar;
    Widget block(double width, double height, Color color) => Container(width: width, height: height, decoration: BoxDecoration(color: color, borderRadius: BorderRadius.circular(height / 2)));
    Widget covers() => Expanded(
          child: Row(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
            for (var i = 0; i < 2; i++) ...[
              if (i > 0) const SizedBox(width: 8),
              Expanded(child: DecoratedBox(decoration: BoxDecoration(color: kb.line, borderRadius: BorderRadius.circular(8)))),
            ],
          ]),
        );
    return Container(
      height: 168,
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(color: kb.raised, borderRadius: BorderRadius.circular(16), border: Border.all(color: on ? kb.accent : Colors.transparent, width: 2)),
      child: Stack(children: [
        Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          Row(children: [
            block(52, 10, bar ? kb.faint : kb.accent),
            if (!bar) Icon(LucideIcons.chevronDown, size: 16, color: kb.accent),
          ]),
          const SizedBox(height: 7),
          Row(children: [for (var i = 0; i < 4; i++) Padding(padding: const EdgeInsets.only(right: 6), child: block(18, 5, i == 3 ? kb.muted : kb.line))]),
          const SizedBox(height: 8),
          covers(),
          const SizedBox(height: 8),
          covers(),
        ]),
        if (bar)
          Align(
            alignment: Alignment.bottomCenter,
            child: Row(children: [
              const SizedBox(width: 28), // the bar in the middle
              Expanded(
                child: Container(
                  height: 22,
                  padding: const EdgeInsets.all(3),
                  decoration: BoxDecoration(color: kb.bg, borderRadius: BorderRadius.circular(11)),
                  child: Row(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
                    Expanded(child: DecoratedBox(decoration: BoxDecoration(color: kb.accent, borderRadius: BorderRadius.circular(8)))),
                    const Spacer(flex: 2),
                  ]),
                ),
              ),
              const SizedBox(width: 6),
              Container(width: 22, height: 22, decoration: BoxDecoration(color: kb.accent, shape: BoxShape.circle), child: Icon(LucideIcons.plus, size: 14, color: kb.onAccent)),
            ]),
          ),
      ]),
    );
  }
}
