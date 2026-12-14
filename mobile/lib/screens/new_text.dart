import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../api.dart';
import '../i18n.dart';
import '../ui/theme.dart';
import 'shell.dart' show guard, say, Notice;

/// A new text document (K1037): a name and the words, saved as a .txt where it was asked for. A name
/// already there gets a number, as any upload does.
class NewTextScreen extends StatefulWidget {
  const NewTextScreen({super.key, required this.api, required this.parent, this.saved});
  final Api api;
  final String parent;
  final VoidCallback? saved;
  @override
  State<NewTextScreen> createState() => _NewTextScreenState();
}

class _NewTextScreenState extends State<NewTextScreen> {
  late final name = TextEditingController(text: t('New document.txt'));
  final words = TextEditingController();
  bool saving = false;

  @override
  void dispose() {
    name.dispose();
    words.dispose();
    super.dispose();
  }

  String get _fileName {
    final n = name.text.trim().isEmpty ? t('New document.txt') : name.text.trim();
    return n.contains('.') ? n : '$n.txt';
  }

  Future<void> _save() async {
    setState(() => saving = true);
    final ok = await guard(context, () async {
      await widget.api.uploadData(BytesData(utf8.encode(words.text)), widget.parent, name: _fileName);
    });
    if (!mounted) return;
    setState(() => saving = false);
    if (ok) {
      widget.saved?.call();
      say(context, t('Saved'), kind: Notice.success);
      Navigator.pop(context);
    }
  }

  @override
  Widget build(BuildContext context) => Scaffold(
        appBar: AppBar(
          leading: IconButton(tooltip: t('Close'), icon: const Icon(LucideIcons.x), onPressed: () => Navigator.pop(context)),
          titleSpacing: 0,
          title: Text(t('New text document')),
          actions: [
            Padding(
              padding: const EdgeInsets.only(right: 10),
              child: FilledButton(onPressed: saving ? null : _save, child: Text(saving ? t('Saving…') : t('Save'))),
            ),
          ],
        ),
        body: Padding(
          padding: const EdgeInsets.fromLTRB(Gap.screen, 6, Gap.screen, 12),
          child: Column(children: [
            TextField(controller: name, decoration: InputDecoration(labelText: t('Name'), isDense: true), textInputAction: TextInputAction.next),
            const SizedBox(height: 12),
            Expanded(
              child: TextField(
                controller: words,
                autofocus: true,
                expands: true,
                maxLines: null,
                textAlignVertical: TextAlignVertical.top,
                keyboardType: TextInputType.multiline,
                decoration: InputDecoration(hintText: t('Write here'), alignLabelWithHint: true),
              ),
            ),
          ]),
        ),
      );
}
