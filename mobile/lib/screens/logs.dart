import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../backup_log.dart';
import '../i18n.dart';
import '../phone.dart' show phoneStateLine;
import '../share_in.dart' show platform;
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'shell.dart' show navRoom;

/// The row that leads to the logs, the same wherever it is.
Widget logsRow(BuildContext context) => Row2(
      icon: LucideIcons.bug,
      color: context.kb.warning,
      title: t('Logs'),
      subtitle: t('What went wrong, to copy and send'),
      onTap: () => Navigator.of(context).push(MaterialPageRoute(builder: (_) => const LogsScreen())),
    );

/// Everything the app has written down about what went wrong, newest first, whole, to copy and send.
class LogsScreen extends StatefulWidget {
  const LogsScreen({super.key});
  @override
  State<LogsScreen> createState() => _LogsScreenState();
}

class _LogsScreenState extends State<LogsScreen> {
  String? text, phone;

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<String?> _crash() async {
    try {
      return await platform.invokeMethod<String>('lastCrash');
    } catch (_) {
      return null; // not on a phone
    }
  }

  Future<void> _load() async {
    final all = await BackupLog.read(), now = await phoneStateLine(), crash = BackupLog.withoutAddresses(await _crash() ?? '');
    if (mounted) {
      setState(() {
        text = [if (crash.trim().isNotEmpty) '${t('Last crash')}:\n${crash.trim()}\n', if (all.trim().isNotEmpty) BackupLog.newestFirst(all).join('\n')].join('\n');
        phone = now;
      });
    }
  }

  Future<void> _clear() async {
    await BackupLog.clear();
    try {
      await platform.invokeMethod('clearCrash');
    } catch (_) {
      // Not on a phone.
    }
    await _load();
  }

  @override
  Widget build(BuildContext context) {
    final body = text;
    return Scaffold(
      appBar: AppBar(
        leading: IconButton(icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.pop(context)),
        titleSpacing: 0,
        title: Text(t('Logs')),
        actions: [
          if (body != null && body.isNotEmpty) IconButton(tooltip: t('Clear'), icon: const Icon(LucideIcons.trash2, size: 20), onPressed: _clear),
        ],
      ),
      body: body == null
          ? const SizedBox()
          : body.isEmpty
              ? Empty(icon: LucideIcons.bug, title: t('Nothing here'))
              : ListView(padding: EdgeInsets.fromLTRB(Gap.screen, 6, Gap.screen, navRoom(context) + 20), children: [
                  Text(phone ?? '', style: context.type.labelSmall?.copyWith(color: context.kb.muted)),
                  const SizedBox(height: 6),
                  Text(t('May name files. Read it before you send it.'), style: context.type.labelSmall?.copyWith(color: context.kb.muted)),
                  const SizedBox(height: 10),
                  CopyButton(text: '${phone ?? ''}\n\n$body', filled: true),
                  const SizedBox(height: 14),
                  SelectableText(body, style: context.type.labelSmall?.copyWith(height: 1.5)),
                ]),
    );
  }
}
