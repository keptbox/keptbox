import 'dart:async';

import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../api.dart';
import '../clipboard.dart';
import '../i18n.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'files.dart' show ThereAgain, notLoaded;
import 'sections.dart' show formatDate;
import 'shell.dart' show App, Notice, guard, navRoom, say, wordsFor;

/// Passwords for file managers and players, which should not get the real one. Each is shown once,
/// together with what else goes with it, and each can be taken away by itself (ADR 0009).
class WebDavScreen extends StatefulWidget {
  const WebDavScreen({super.key, required this.app});
  final App app;
  @override
  State<WebDavScreen> createState() => _WebDavScreenState();
}

class _WebDavScreenState extends State<WebDavScreen> with ThereAgain {
  List<dynamic>? items;
  String? name, secret; // the one just made: shown this once

  Api get api => widget.app.api;

  @override
  void initState() {
    super.initState();
    _load(first: true);
  }

  @override
  Future<void> loadAgain() => _load();

  Future<void> _load({bool first = false}) async {
    try {
      final now = await api.appPasswords();
      if (!mounted) return;
      setState(() {
        items = now;
        failed = null;
      });
      if (first && now.isEmpty) unawaited(_make()); // nothing to look at yet: what it is for comes first
    } catch (e, stack) {
      final said = wordsFor(e, stack);
      if (!mounted) return;
      if (items == null) {
        setState(() => failed = e);
      } else {
        say(context, said, kind: Notice.error);
      }
    }
  }

  Future<void> _make() async {
    final what = await askText(context, title: t('What is it for?'), label: t('Like VLC, or the laptop'), confirm: t('Make'));
    if (what == null || what.trim().isEmpty || !mounted) return;
    // The password again (K1781): an app password is a way in that outlives this session.
    final password = await askText(context, title: t('Create app password'), body: t('Your password, to be sure it is you.'), label: t('Account password'), confirm: t('Continue'), secret: true);
    if (password == null || password.isEmpty || !mounted) return;
    String? made;
    var needCode = false;
    final asked = await guard(context, () async {
      try {
        made = await api.createAppPassword(what.trim(), password);
      } on ApiError catch (e) {
        if (e.code != 'totp_required') rethrow;
        needCode = true; // two-factor is on: a code as well, as at a sign-in
      }
    });
    if (!asked || !mounted) return;
    if (needCode) {
      final code = await askText(context, title: t('Create app password'), label: t('Code from your app, or a recovery code'), confirm: t('Continue'));
      if (code == null || code.isEmpty || !mounted) return;
      if (!await guard(context, () async => made = await api.createAppPassword(what.trim(), password, code: code)) || !mounted) return;
    }
    setState(() {
      name = what.trim();
      secret = made;
    });
    await _load();
  }

  Future<void> _rename(Map<String, dynamic> a) async {
    final next = await askText(context, title: t('Rename'), label: t('New name'), confirm: t('Rename'), value: a['name']);
    if (next == null || next.trim().isEmpty || next.trim() == a['name'] || !mounted) return;
    if (await guard(context, () => api.renameAppPassword(a['id'], next.trim()))) await _load();
  }

  Future<void> _delete(Map<String, dynamic> a) async {
    final sure = await askSure(context, title: t('Delete “{name}”?', {'name': a['name']}), body: t('What uses this password can no longer connect.'), confirm: t('Delete'), danger: true);
    if (!sure || !mounted) return;
    if (await guard(context, () => api.deleteAppPassword(a['id']))) {
      if (a['name'] == name) {
        setState(() {
          name = null;
          secret = null;
        });
      }
      await _load();
      if (mounted) say(context, t('“{name}” can no longer connect.', {'name': a['name']}), kind: Notice.success);
    }
  }

  Widget _row(Map<String, dynamic> a) {
    final used = a['last_used_at'] as int?;
    return Padding(
      padding: const EdgeInsets.fromLTRB(14, 6, 2, 6),
      child: Row(children: [
        Expanded(
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
            Text(a['name'], maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodyLarge),
            Text('${t('Made {date}', {'date': formatDate(context, a['created_at'])})} · ${used == null ? t('Never used') : t('Last used {date}', {'date': formatDate(context, used)})}', maxLines: 2, overflow: TextOverflow.ellipsis, style: context.type.bodySmall),
          ]),
        ),
        IconButton(tooltip: t('Rename'), icon: Icon(LucideIcons.pencil, size: 18, color: context.kb.muted), onPressed: () => _rename(a)),
        IconButton(tooltip: t('Delete'), icon: Icon(LucideIcons.trash2, size: 18, color: context.kb.danger), onPressed: () => _delete(a)),
      ]),
    );
  }

  @override
  Widget build(BuildContext context) {
    final fresh = secret, list = items;
    return Scaffold(
      appBar: AppBar(leading: IconButton(icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.pop(context)), titleSpacing: 0, title: Text(t('WebDAV'))),
      body: failed != null && fresh == null ? notLoaded(failed!, LucideIcons.keyRound, _load) : ListView(padding: EdgeInsets.fromLTRB(Gap.screen, 6, Gap.screen, navRoom(context) + 40), children: [
        if (fresh != null) ...[
          Panel(
            padding: const EdgeInsets.all(14),
            child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
              Text(name ?? '', style: context.type.titleMedium),
              const SizedBox(height: 4),
              Text(t('Copy the password now: it is not shown again.'), style: context.type.bodySmall?.copyWith(color: context.kb.warning)),
              const SizedBox(height: 10),
              CopyField(label: t('Address'), value: '${api.base}/dav/'),
              CopyField(label: t('User name'), value: widget.app.me.username),
              CopyField(label: t('Password'), value: fresh, secret: true),
            ]),
          ),
          const SizedBox(height: 16),
        ],
        if (list == null)
          const Skeleton(height: 90, radius: 12)
        else if (list.isNotEmpty) ...[
          Padding(padding: const EdgeInsets.fromLTRB(2, 0, 2, 8), child: Text(t('In use'), style: context.type.titleMedium)),
          Panel(padding: const EdgeInsets.symmetric(vertical: 4), child: Column(children: [for (final a in list) _row(a as Map<String, dynamic>)])),
          const SizedBox(height: 14),
        ],
        OutlinedButton.icon(onPressed: _make, icon: const Icon(LucideIcons.plus, size: 18), label: Text(list != null && list.isNotEmpty ? t('Make another') : t('Make a password'))),
      ]),
    );
  }
}

/// A name, its value, and a copy button for just that: nobody has to guess what is being copied.
class CopyField extends StatefulWidget {
  const CopyField({super.key, required this.label, required this.value, this.secret = false});
  final String label, value;
  final bool secret; // see copyText
  @override
  State<CopyField> createState() => _CopyFieldState();
}

class _CopyFieldState extends State<CopyField> {
  bool done = false;
  Timer? back;

  @override
  void dispose() {
    back?.cancel();
    super.dispose();
  }

  Future<void> _copy() async {
    await copyText(widget.value, secret: widget.secret);
    back?.cancel();
    if (!mounted) return;
    setState(() => done = true);
    back = Timer(const Duration(seconds: 2), () {
      if (mounted) setState(() => done = false);
    });
  }

  @override
  Widget build(BuildContext context) => Padding(
        padding: const EdgeInsets.only(top: 6),
        child: Row(children: [
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
              Text(widget.label, style: context.type.labelSmall?.copyWith(color: context.kb.muted)),
              widget.secret
                  ? SecretText(widget.value, style: context.type.titleSmall?.copyWith(fontFeatures: const [FontFeature.tabularFigures()]))
                  : SelectableText(widget.value, style: context.type.bodyMedium?.copyWith(fontFeatures: const [FontFeature.tabularFigures()])),
            ]),
          ),
          IconButton(
            tooltip: t('Copy {what}', {'what': widget.label}),
            icon: Icon(done ? LucideIcons.check : LucideIcons.copy, size: 18, color: done ? context.kb.success : context.kb.muted),
            onPressed: _copy,
          ),
        ]),
      );
}
