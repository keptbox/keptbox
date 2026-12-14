import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../api.dart';
import '../i18n.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'actions.dart' show linkReady, shareLink;
import 'people_picker.dart';
import 'shell.dart' show guard;

enum ShareTab { people, link }

/// Sharing a file or a folder, from one place (K811): the people on this server who have it, and the
/// links that show it. It opens at a steady height that leaves room to type, and does not jump about.
Future<void> shareSheet(BuildContext context, Api api, Node node, {ShareTab tab = ShareTab.people}) => showPanel(
      context,
      (c) => SizedBox(height: MediaQuery.sizeOf(c).height * .74, child: ShareSheet(outer: context, api: api, node: node, tab: tab)),
    );

/// What someone may do with a folder, besides seeing it, said as a sentence.
String rightsSentence({required bool add, required bool change, required bool delete}) => switch ((add, change, delete)) {
      (false, false, false) => t('Can view'),
      (true, false, false) => t('Can view and add'),
      (false, true, false) => t('Can view and edit'),
      (false, false, true) => t('Can view and delete'),
      (true, true, false) => t('Can view, add and edit'),
      (true, false, true) => t('Can view, add and delete'),
      (false, true, true) => t('Can view, edit and delete'),
      (true, true, true) => t('Can do everything'),
    };

class ShareSheet extends StatefulWidget {
  const ShareSheet({super.key, required this.outer, required this.api, required this.node, this.tab = ShareTab.people});
  final BuildContext outer; // where a link form opens, above this sheet
  final Api api;
  final Node node;
  final ShareTab tab;
  @override
  State<ShareSheet> createState() => _ShareSheetState();
}

class _ShareSheetState extends State<ShareSheet> {
  late ShareTab tab = widget.tab;
  final typing = TextEditingController();
  List<Map<String, dynamic>>? people; // a folder's members, or a file's links for one account
  List<Map<String, dynamic>>? links; // links for whoever has them
  String? problem;

  Node get node => widget.node;
  bool get folder => node.isDir;

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void dispose() {
    typing.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    try {
      final all = await widget.api.nodeLinks(node.id);
      final members = folder ? [for (final m in await widget.api.members(node.id)) Map<String, dynamic>.from(m)] : null;
      if (!mounted) return;
      setState(() {
        links = [for (final l in all) if (l['recipient'] == null) l];
        people = members ?? [for (final l in all) if (l['recipient'] != null) {'id': l['id'], 'username': l['recipient'], 'display_name': ''}];
      });
    } on ApiError catch (e) {
      if (mounted) setState(() => problem = e.message);
    }
  }

  // Someone new is in at once, seeing and downloading only (K906): more is given on their row, which
  // says so. A wrong name goes back into the box to be corrected.
  Future<void> _add(String who) async {
    setState(() {
      problem = null;
    });
    try {
      folder ? await widget.api.addMember(node.id, who, canAdd: false, canChange: false, canDelete: false) : await widget.api.shareWith(node, who);
      await _load();
      // The person is in the list at once: that says enough (K1035); how to change their rights is said under it.
    } on ApiError catch (e) {
      typing.text = who;
      if (mounted) setState(() => problem = e.message);
    }
  }

  String _name(Map<String, dynamic> p) => (p['display_name'] as String?)?.isNotEmpty == true ? p['display_name'] : p['username'];

  ({bool add, bool change, bool delete}) _rights(Map<String, dynamic> p) =>
      (add: p['can_add'] != false, change: p['can_change'] != false, delete: p['can_delete'] ?? p['can_change'] ?? true);

  // One person: what they may do, as switches with plain words, and taking their access away, apart and
  // in red, so that it reads as about the access, not the person.
  Future<void> _person(Map<String, dynamic> p) async {
    var r = _rights(p);
    final name = _name(p);
    await showPanel(context, (c) => StatefulBuilder(builder: (c, set) {
          Future<void> change(({bool add, bool change, bool delete}) next) async {
            final was = r;
            set(() => r = next);
            if (!await guard(c, () => widget.api.addMember(node.id, p['username'], canAdd: next.add, canChange: next.change, canDelete: next.delete))) set(() => r = was);
          }

          Widget line(IconData icon, String label, String? note, bool on, ValueChanged<bool>? flip) => Padding(
                padding: const EdgeInsets.symmetric(vertical: 6),
                child: Row(children: [
                  Icon(icon, size: 21, color: c.kb.text.withValues(alpha: .82)),
                  const SizedBox(width: 14),
                  Expanded(
                    child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                      Text(label, style: c.type.bodyLarge),
                      if (note != null) Text(note, style: c.type.bodySmall),
                    ]),
                  ),
                  Switch(value: on, onChanged: flip),
                ]),
              );

          return SingleChildScrollView(
            padding: const EdgeInsets.fromLTRB(22, 2, 16, 12),
            child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
              Text(folder ? t('What {name} may do', {'name': name}) : name, style: c.type.titleMedium),
              const SizedBox(height: 10),
              if (folder) ...[
                line(LucideIcons.eye, t('See and download'), t('Everyone in a folder can'), true, null),
                line(LucideIcons.filePlus2, t('Add files and folders'), null, r.add, (v) => change((add: v, change: r.change, delete: r.delete))),
                line(LucideIcons.pencil, t('Rename, move and replace'), null, r.change, (v) => change((add: r.add, change: v, delete: r.delete))),
                line(LucideIcons.trash2, t('Delete'), t('To your trash, where you can bring it back'), r.delete, (v) => change((add: r.add, change: r.change, delete: v))),
              ] else
                Text(t('They can see and download it, signed in, under Shared with me.'), style: c.type.bodyMedium),
              const SizedBox(height: 12),
              Divider(color: c.kb.line, height: 1),
              const SizedBox(height: 6),
              Align(
                alignment: AlignmentDirectional.centerStart,
                child: TextButton.icon(
                  style: TextButton.styleFrom(foregroundColor: c.kb.danger),
                  icon: const Icon(LucideIcons.userMinus, size: 19),
                  label: Text(t('Take away {name}\'s access', {'name': name})),
                  onPressed: () async {
                    final ok = await guard(c, () => folder ? widget.api.removeMember(node.id, p['id']) : widget.api.revokeLink(p['id']));
                    if (ok && c.mounted) Navigator.pop(c);
                  },
                ),
              ),
            ]),
          );
        }));
    await _load();
  }

  Widget _who(Map<String, dynamic> p) {
    final name = _name(p), r = _rights(p);
    return InkWell(
      borderRadius: BorderRadius.circular(12),
      onTap: () => _person(p),
      child: Padding(
        padding: const EdgeInsets.symmetric(vertical: 8, horizontal: 4),
        child: Row(children: [
          CircleAvatar(radius: 19, backgroundColor: context.kb.accentSoft, child: Text(name.characters.first.toUpperCase(), style: context.type.titleSmall?.copyWith(color: context.kb.accent))),
          const SizedBox(width: 12),
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
              Text(name, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodyLarge?.copyWith(fontWeight: FontWeight.w500)),
              Text(folder ? rightsSentence(add: r.add, change: r.change, delete: r.delete) : t('Can view'), style: context.type.bodySmall),
            ]),
          ),
          Icon(LucideIcons.chevronRight, size: 18, color: context.kb.muted),
        ]),
      ),
    );
  }

  Widget _link(Map<String, dynamic> l) {
    final upload = l['allow_upload'] == true;
    final ends = l['expires_at'] as int?;
    final details = [
      if (l['has_password'] == true) t('Password'),
      ends == null ? t('No end') : (ends < DateTime.now().millisecondsSinceEpoch ? t('Ended') : EndsPicker.validFor(DateTime.fromMillisecondsSinceEpoch(ends))),
      if (!upload) l['max_downloads'] == null ? t('{n} downloads', {'n': l['download_count'] ?? 0}) : t('{used} of {max} downloads used', {'used': l['download_count'] ?? 0, 'max': l['max_downloads']}),
    ];
    final url = (l['url'] as String? ?? '').startsWith('/') ? '${widget.api.base}${l['url']}' : (l['url'] as String? ?? '');
    return Container(
      margin: const EdgeInsets.only(bottom: 10),
      padding: const EdgeInsets.fromLTRB(14, 10, 6, 10),
      decoration: BoxDecoration(color: context.kb.raised, borderRadius: BorderRadius.circular(14)),
      child: Row(children: [
        Icon(upload ? LucideIcons.inbox : LucideIcons.link, size: 21, color: context.kb.text.withValues(alpha: .82)),
        const SizedBox(width: 12),
        Expanded(
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
            Text((l['name'] as String?)?.isNotEmpty == true ? l['name'] : (upload ? t('Upload only') : t('View and download')), style: context.type.bodyLarge?.copyWith(fontWeight: FontWeight.w500)),
            Text(details.join(' · '), style: context.type.bodySmall),
          ]),
        ),
        IconButton(tooltip: t('Copy link'), icon: Icon(LucideIcons.copy, size: 20, color: context.kb.text.withValues(alpha: .82)), onPressed: () => linkReady(context, url, made: false)),
        IconButton(
          tooltip: t('Turn off this link'),
          icon: Icon(LucideIcons.link2Off, size: 20, color: context.kb.danger),
          onPressed: () async {
            if (!await askSure(context, title: t('Turn off this link?'), body: t('People who have it will no longer be able to open it. This cannot be undone; you can make a new link later.'), confirm: t('Turn off'), danger: true) || !mounted) return;
            if (await guard(context, () => widget.api.revokeLink(l['id']))) await _load();
          },
        ),
      ]),
    );
  }

  @override
  Widget build(BuildContext context) {
    final small = context.type.bodySmall;
    return Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
      Padding(
        padding: const EdgeInsets.fromLTRB(20, 0, 20, 12),
        child: Row(children: [
          SizedBox.square(dimension: 42, child: Preview(api: widget.api, node: node, radius: 9)),
          const SizedBox(width: 12),
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
              Text(t('Share'), style: context.type.titleMedium),
              FileName(node.name, style: small),
            ]),
          ),
        ]),
      ),
      Padding(
        padding: const EdgeInsets.symmetric(horizontal: 20),
        child: Choices<ShareTab>(options: [(ShareTab.people, t('People')), (ShareTab.link, t('Link'))], chosen: tab, onChoose: (v) => setState(() => tab = v)),
      ),
      Expanded(
        child: ListView(padding: const EdgeInsets.fromLTRB(20, 14, 20, 16), children: [
          if (tab == ShareTab.people) ...[
            Text(folder ? t('People on this server you add find it under Shared with me, and work in it as you allow. Its files count towards your storage.') : t('People on this server you add find it under Shared with me, signed in.'), style: small),
            const SizedBox(height: 10),
            PeoplePicker(api: widget.api, controller: typing, chosen: {for (final p in people ?? const []) p['username'] as String}, onPick: _add),
            if (problem != null) Padding(padding: const EdgeInsets.only(top: 6), child: Text(problem!, style: small?.copyWith(color: context.kb.danger))),
            const SizedBox(height: 14),
            if (people == null)
              const Center(child: Padding(padding: EdgeInsets.all(16), child: CircularProgressIndicator()))
            else if (people!.isEmpty)
              Text(t('Nobody else has it yet.'), style: small)
            else ...[
              Text(t('Who has it'), style: context.type.labelLarge?.copyWith(color: context.kb.muted)),
              if (folder)
                Padding(
                  padding: const EdgeInsets.only(top: 2),
                  child: Row(children: [
                    Icon(LucideIcons.info, size: 14, color: context.kb.accent),
                    const SizedBox(width: 6),
                    Expanded(child: Text(t('Tap a name to change what they may do.'), style: small?.copyWith(color: context.kb.accent))),
                  ]),
                ),
              const SizedBox(height: 4),
              for (final p in people!) _who(p),
            ],
          ] else ...[
            Text(t('A link works for whoever has it, with no account: with a password, an end and a limit if you like.'), style: small),
            const SizedBox(height: 12),
            if (links == null)
              const Center(child: Padding(padding: EdgeInsets.all(16), child: CircularProgressIndicator()))
            else
              for (final l in links!) _link(l),
            const SizedBox(height: 4),
            FilledButton.icon(
              icon: const Icon(LucideIcons.link, size: 18),
              label: Text(t('New link')),
              onPressed: () async {
                await shareLink(widget.outer, widget.api, node);
                await _load();
              },
            ),
          ],
        ]),
      ),
    ]);
  }
}
