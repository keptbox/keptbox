import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../i18n.dart';
import '../main.dart' show AppTheme, themeChoice, chooseTheme, chooseAccent, chooseFolderColour, chooseFolderLook, chooseFileLook;
import '../ui/file_badge.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'account.dart' show appThemes, ThemeSwatch;
import 'shell.dart' show navRoom;

/// How the app looks (K910): the theme, the accent, the folders' own colour and how they and the files are drawn, each seen as it is. The accents
/// are Apple's system colours, all in view (the owner, 2026-12-21).
class StyleScreen extends StatefulWidget {
  const StyleScreen({super.key});
  @override
  State<StyleScreen> createState() => _StyleScreenState();
}

String accentName(Accent a) {
  final key = RegExp(r'^[abci][A-Z]').hasMatch(a.name) ? a.name.substring(1) : a.name; // aBlue: Blue
  return switch (key.toLowerCase()) {
    'blue' => t('Blue'),
    'indigo' => t('Indigo'),
    'violet' || 'plum' || 'purple' => t('Violet'),
    'teal' || 'cyan' => t('Teal'),
    'green' => t('Green'),
    'yellow' => t('Yellow'),
    'orange' || 'ember' => t('Orange'),
    'rose' || 'pink' => t('Rose'),
    _ => t('Graphite'),
  };
}

class _StyleScreenState extends State<StyleScreen> {
  // Not chosen, the blue drawn on this ground is the one ticked: what is seen is what is ticked.
  Accent _inUse(BuildContext c) => shownAccent(accentChoice.value, dark: Theme.of(c).brightness == Brightness.dark);

  // The palette on screen before its accent: the swatches show each accent as it would be.
  KB _base(BuildContext c) => Theme.of(c).brightness == Brightness.light ? KB.light : (themeChoice.value == AppTheme.amoled ? KB.amoled : KB.dark);

  Widget _heading(BuildContext c, String text) => Padding(padding: const EdgeInsets.fromLTRB(Gap.screen, 18, Gap.screen, 6), child: Text(text, style: c.type.titleSmall?.copyWith(color: c.kb.muted)));

  Widget _dots(BuildContext c, Accent inUse, void Function(Accent) choose) => Padding(
        padding: const EdgeInsets.fromLTRB(Gap.screen - 12, 6, Gap.screen - 12, 8),
        child: Wrap(runSpacing: 14, children: [for (final a in accentChoices) FractionallySizedBox(widthFactor: 1 / 5, child: _dot(c, a, inUse == a, () => choose(a)))]),
      );

  Widget _dot(BuildContext c, Accent accent, bool on, VoidCallback choose) {
    final kb = _base(c).withAccent(accent);
    return Tap(
      label: accentName(accent),
      borderRadius: BorderRadius.circular(12),
      onTap: choose,
      child: Column(children: [
        Ink(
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

  @override
  Widget build(BuildContext context) => ListenableBuilder(
        listenable: Listenable.merge([themeChoice, accentChoice, folderColour, folderLook, fileLook]),
        builder: (c, _) => Scaffold(
          appBar: AppBar(leading: IconButton(icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.pop(c)), titleSpacing: 0, title: Text(t('Style'))),
          body: ListView(padding: EdgeInsets.only(bottom: navRoom(c) + 24), children: [
            _heading(c, t('Theme')),
            for (final e in appThemes.entries)
              Tap(
                label: t(e.value.$1),
                onTap: () => chooseTheme(e.key),
                child: Padding(
                  padding: const EdgeInsets.symmetric(horizontal: Gap.screen, vertical: 10),
                  child: Row(children: [
                    ThemeSwatch(e.value.$2?.withAccent(accentChoice.value)),
                    const SizedBox(width: 14),
                    Expanded(child: Text(t(e.value.$1), style: c.type.bodyLarge)),
                    if (themeChoice.value == e.key) Icon(LucideIcons.circleCheck, size: 21, color: c.kb.ink),
                  ]),
                ),
              ),
            _heading(c, t('Accent colour')),
            _dots(c, _inUse(c), chooseAccent),
            _heading(c, t('Folder colour')),
            KeyedSubtree(key: const ValueKey('folder-colour'), child: _dots(c, folderColour.value, chooseFolderColour)),
            _heading(c, t('Folder icons')),
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: Gap.screen - 6, vertical: 6),
              child: Row(children: [
                for (final (look, label) in [(FolderLook.twoTone, t('Two-tone')), (FolderLook.outline, t('Outline')), (FolderLook.soft, t('Soft fill')), (FolderLook.filled, t('Filled')), (FolderLook.gradient, t('Gradient'))])
                  Expanded(
                    child: Tap(
                      label: label,
                      inkOnTop: true,
                      borderRadius: BorderRadius.circular(12),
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
            _heading(c, t('File icons')),
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: Gap.screen - 6, vertical: 6),
              child: Row(children: [
                for (final (look, label) in [(FileLook.letters, t('Letters')), (FileLook.symbols, t('Symbols'))])
                  Expanded(
                    child: Tap(
                      key: ValueKey('files-${look.name}'),
                      label: label,
                      inkOnTop: true,
                      borderRadius: BorderRadius.circular(12),
                      onTap: () => chooseFileLook(look),
                      child: Column(children: [
                        Container(
                          padding: const EdgeInsets.symmetric(horizontal: 3, vertical: 8),
                          decoration: BoxDecoration(borderRadius: BorderRadius.circular(12), border: Border.all(color: fileLook.value == look ? c.kb.accent : Colors.transparent, width: 2)),
                          child: Row(mainAxisAlignment: MainAxisAlignment.center, children: [
                            for (final name in const ['a.xlsx', 'a.pptx', 'a.zip', 'a.apk']) Flexible(child: FileBadge(Kind.other, name: name, size: 38, look: look)),
                          ]),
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
