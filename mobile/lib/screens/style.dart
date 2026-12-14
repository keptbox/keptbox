import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../i18n.dart';
import '../main.dart' show AppTheme, themeChoice, chooseTheme, chooseAccent, chooseFolderLook;
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'account.dart' show appThemes, ThemeSwatch;
import 'shell.dart' show navRoom;

/// How the app looks (K910): the theme, the accent and how folders are drawn, each seen as it is. A page of
/// its own: the accents are three families of eight, each family opening and closing as one row, the one
/// in use open to start with.
class StyleScreen extends StatefulWidget {
  const StyleScreen({super.key});
  @override
  State<StyleScreen> createState() => _StyleScreenState();
}

String accentName(Accent a) {
  final key = RegExp(r'^[abc][A-Z]').hasMatch(a.name) ? a.name.substring(1) : a.name; // aBlue: Blue
  return switch (key.toLowerCase()) {
    'blue' => t('Blue'),
    'indigo' => t('Indigo'),
    'violet' || 'plum' => t('Violet'),
    'teal' => t('Teal'),
    'green' => t('Green'),
    'orange' || 'ember' => t('Orange'),
    'rose' => t('Rose'),
    _ => t('Graphite'),
  };
}

class _StyleScreenState extends State<StyleScreen> {
  // The family of the accent in use is open; the others closed, so the page stays short.
  late final open = <String>{for (final (name, family) in accentFamilies) if (family.contains(_inUse(context))) name};

  // Not chosen, the blue drawn on this ground is the one ticked: what is seen is what is ticked.
  Accent _inUse(BuildContext c) => shownAccent(accentChoice.value, dark: Theme.of(c).brightness == Brightness.dark);

  // The palette on screen before its accent: the swatches show each accent as it would be.
  KB _base(BuildContext c) => Theme.of(c).brightness == Brightness.light ? KB.light : (themeChoice.value == AppTheme.amoled ? KB.amoled : KB.dark);

  Widget _heading(BuildContext c, String text) => Padding(padding: const EdgeInsets.fromLTRB(Gap.screen, 18, Gap.screen, 6), child: Text(text, style: c.type.titleSmall?.copyWith(color: c.kb.muted)));

  Widget _dot(BuildContext c, Accent accent) {
    final kb = _base(c).withAccent(accent), on = _inUse(c) == accent;
    return Tap(
      label: accentName(accent),
      onTap: () => chooseAccent(accent),
      child: Column(children: [
        Container(
          width: 42,
          height: 42,
          decoration: BoxDecoration(color: kb.accent, shape: BoxShape.circle, border: Border.all(color: on ? c.kb.text : Colors.transparent, width: 2.5)),
          child: on ? Icon(LucideIcons.check, size: 20, color: kb.onAccent) : null,
        ),
        const SizedBox(height: 6),
        Text(accentName(accent), style: c.type.labelMedium, maxLines: 1, overflow: TextOverflow.ellipsis),
      ]),
    );
  }

  Widget _family(BuildContext c, String name, List<Accent> family) {
    final shown = open.contains(name);
    return Container(
      margin: const EdgeInsets.fromLTRB(Gap.screen - 6, 4, Gap.screen - 6, 4),
      decoration: BoxDecoration(color: c.kb.surface, borderRadius: BorderRadius.circular(14), border: Border.all(color: c.kb.line)),
      child: Column(children: [
        InkWell(
          borderRadius: BorderRadius.circular(14),
          onTap: () => setState(() => shown ? open.remove(name) : open.add(name)),
          child: Padding(
            padding: const EdgeInsets.fromLTRB(14, 12, 10, 12),
            child: Row(children: [
              // The family at a glance, closed or open.
              for (final a in family.take(8)) Container(width: 14, height: 14, margin: const EdgeInsets.only(right: 3), decoration: BoxDecoration(color: _base(c).withAccent(a).accent, shape: BoxShape.circle)),
              const SizedBox(width: 10),
              Expanded(child: Text(t(name), style: c.type.bodyLarge?.copyWith(fontWeight: FontWeight.w500))),
              Icon(shown ? LucideIcons.chevronUp : LucideIcons.chevronDown, size: 20, color: c.kb.icon),
            ]),
          ),
        ),
        if (shown)
          Padding(
            padding: const EdgeInsets.fromLTRB(6, 0, 6, 12),
            child: Wrap(runSpacing: 12, children: [for (final a in family) FractionallySizedBox(widthFactor: .25, child: _dot(c, a))]),
          ),
      ]),
    );
  }

  @override
  Widget build(BuildContext context) => ListenableBuilder(
        listenable: Listenable.merge([themeChoice, accentChoice, folderLook]),
        builder: (c, _) => Scaffold(
          appBar: AppBar(leading: IconButton(icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.pop(c)), titleSpacing: 0, title: Text(t('Style'))),
          body: ListView(padding: EdgeInsets.only(bottom: navRoom(c) + 24), children: [
            _heading(c, t('Theme')),
            for (final e in appThemes.entries)
              Tap(
                label: t(e.value.$1),
                scale: .985,
                onTap: () => chooseTheme(e.key),
                child: Padding(
                  padding: const EdgeInsets.symmetric(horizontal: Gap.screen, vertical: 10),
                  child: Row(children: [
                    ThemeSwatch(e.value.$2?.withAccent(accentChoice.value)),
                    const SizedBox(width: 14),
                    Expanded(child: Text(t(e.value.$1), style: c.type.bodyLarge)),
                    if (themeChoice.value == e.key) Icon(LucideIcons.circleCheck, size: 21, color: c.kb.accent),
                  ]),
                ),
              ),
            _heading(c, t('Accent colour')),
            for (final (name, family) in accentFamilies) _family(c, name, family),
            _heading(c, t('Folder icons')),
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: Gap.screen - 6, vertical: 6),
              child: Row(children: [
                for (final (look, label) in [(FolderLook.outline, t('Outline')), (FolderLook.soft, t('Soft fill')), (FolderLook.filled, t('Filled')), (FolderLook.gradient, t('Gradient'))])
                  Expanded(
                    child: Tap(
                      label: label,
                      onTap: () => chooseFolderLook(look),
                      child: Column(children: [
                        Container(
                          padding: const EdgeInsets.all(3),
                          decoration: BoxDecoration(borderRadius: BorderRadius.circular(12), border: Border.all(color: folderLook.value == look ? c.kb.accent : Colors.transparent, width: 2)),
                          child: Glyph(Kind.folder, size: 48, look: look),
                        ),
                        const SizedBox(height: 6),
                        Text(label, textAlign: TextAlign.center, style: c.type.labelMedium),
                      ]),
                    ),
                  ),
              ]),
            ),
          ]),
        ),
      );
}
