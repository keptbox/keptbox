import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'app_update.dart';
import 'i18n.dart';
import 'ui/theme.dart';
import 'ui/widgets.dart';

/// What an update brought, in a few short lines: shown once, after the update, and again from Settings' App version.
///
/// A release with something a person sees gets new [lines] and the next [number]. Small repairs do not.
abstract final class WhatsNew {
  static const number = 8;
  static const seenKey = 'whats-new-seen';

  static List<(IconData, String)> get lines => [
        (LucideIcons.folderTree, t('A backed-up folder can leave out sub-folders, and shows what would go before it starts.')),
        (LucideIcons.smartphone, t('A folder can empty itself on the phone, once your server has the very same files. It is off until you turn it on.')),
        (LucideIcons.images, t('Photos that came from Immich go into the folders of their albums too. You see how it will look first.')),
        (LucideIcons.shieldCheck, t('Many repairs that protect your files. Update the server and the program on your computer too.')),
      ];

  /// Whether there is something the person has not been shown. An app nobody is signed in to was just installed, or is as good as:
  /// all of it is new there, and nothing is told.
  static Future<bool> due({required bool signedIn}) async {
    final prefs = await SharedPreferences.getInstance();
    if ((prefs.getInt(seenKey) ?? 0) >= number) return false;
    if (!signedIn) await prefs.setInt(seenKey, number);
    return signedIn;
  }

  /// [note] is a line about the version, from Settings.
  static Future<void> show(BuildContext context, {String? note}) async {
    final prefs = await SharedPreferences.getInstance();
    await prefs.setInt(seenKey, number);
    if (!context.mounted) return;
    await showPanel<void>(context, (c) => _Lines(note: note));
  }
}

class _Lines extends StatelessWidget {
  const _Lines({this.note});
  final String? note;

  @override
  Widget build(BuildContext context) => Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        Flexible(
          child: SingleChildScrollView(
            padding: const EdgeInsets.fromLTRB(22, 4, 22, 0),
            child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
              Text(t('What’s new'), style: context.type.titleLarge),
              if (note != null || appVersion != 'dev')
                Padding(
                  padding: const EdgeInsets.only(top: 3),
                  child: Text([if (appVersion != 'dev') 'KeptBox $appVersion', ?note].join('  ·  '), style: context.type.bodySmall?.copyWith(color: context.kb.muted)),
                ),
              const SizedBox(height: 16),
              for (final (icon, text) in WhatsNew.lines)
                Padding(
                  padding: const EdgeInsets.only(bottom: 14),
                  child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
                    Icon(icon, size: 20, color: context.kb.accent),
                    const SizedBox(width: 14),
                    Expanded(child: Text(text, style: context.type.bodyMedium)),
                  ]),
                ),
            ]),
          ),
        ),
        Padding(
          padding: const EdgeInsets.fromLTRB(22, 4, 22, 10),
          child: FilledButton(key: const ValueKey('whats-new-ok'), onPressed: () => Navigator.pop(context), child: Text(t('OK'))),
        ),
      ]);
}
