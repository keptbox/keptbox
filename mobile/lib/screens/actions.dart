import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:share_plus/share_plus.dart';

import '../api.dart';
import '../transfers.dart';
import '../offline.dart';
import '../i18n.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'share_sheet.dart' show shareNodes, peoplePage;
import 'shell.dart';
import '../locked.dart' show canLock;
import 'locked.dart' show lockNodes;
import 'vault.dart' show openVault;
import 'people_picker.dart';
import 'albums.dart' show addToAlbum;
import 'files.dart' show revealInFolder;
import 'folder_picker.dart' show pickFolder;

export 'folder_picker.dart' show pickFolder, pickFolderAt;

/// What someone may do in a shared folder, in few words: "View · Add · Edit".
String rightsText(Map p) => [
      t('View'),
      if (p['can_add'] != false) t('Add'),
      if (p['can_change'] != false) t('Edit'),
      if (p['can_delete'] ?? p['can_change'] ?? true) t('Delete'),
    ].join(' · ');

/// Viewing always, and the rest as tick boxes (K712): the same for someone new and for each person in.
class RightsChips extends StatelessWidget {
  const RightsChips({super.key, required this.add, required this.change, required this.delete, required this.onChange});
  final bool add, change, delete;
  final void Function(bool add, bool change, bool delete) onChange;
  @override
  Widget build(BuildContext context) {
    Widget chip(String label, bool on, ValueChanged<bool>? flip) => FilterChip(
          label: Text(label),
          selected: on,
          onSelected: flip,
          visualDensity: VisualDensity.compact,
          materialTapTargetSize: MaterialTapTargetSize.shrinkWrap,
        );
    return Wrap(spacing: 6, runSpacing: 4, children: [
      chip(t('View'), true, null), // always: who is in a folder sees it
      chip(t('Add'), add, (v) => onChange(v, change, delete)),
      chip(t('Edit'), change, (v) => onChange(add, v, delete)),
      chip(t('Delete'), delete, (v) => onChange(add, change, v)),
    ]);
  }
}

/// Who else is in a folder of mine, and what each may do besides looking (K712): the People part of the one
/// sheet for sharing (K811).
Future<void> peopleInFolder(BuildContext context, Api api, Node folder) => peoplePage(context, api, [folder]);

/// What can be done with chosen files, the same from every list. [done] reloads what is shown.

bool canVault(Iterable<Node> nodes) => nodes.every((n) => !n.isDir && !n.name.endsWith('.kbv'));

Future<void> moveNodes(BuildContext context, App app, List<Node> nodes, Future<void> Function() done) async {
  final to = await pickFolder(context, app, title: t('Move to…'), action: t('Move here'), skip: nodes.map((n) => n.id).toSet());
  if (to == null || !context.mounted) return;
  await carry(context, app.api, nodes, to);
  await done();
}

Future<void> copyNodes(BuildContext context, App app, List<Node> nodes, Future<void> Function() done) async {
  final to = await pickFolder(context, app, title: t('Copy to…'), action: t('Copy here'), skip: nodes.map((n) => n.id).toSet());
  if (to == null || !context.mounted) return;
  await carry(context, app.api, nodes, to, copy: true);
  await done();
}

Future<void> compressNodes(BuildContext context, App app, List<Node> nodes, String parent, Future<void> Function() done) async {
  final name = await askText(context, title: t('Compress'), label: t('Zip name'), confirm: t('Compress'), value: nodes.length == 1 ? nodes.first.name : t('Archive'));
  if (name == null || name.isEmpty || !context.mounted) return;
  say(context, t('Compressing…'), long: true); // the same: the server works, the line says so
  final ok = await guard(context, () => app.api.compress(parent, name, nodes));
  if (ok && context.mounted) say(context, t('Saved in {name}', {'name': name.toLowerCase().endsWith('.zip') ? name : '$name.zip'}), kind: Notice.success);
  await done();
}

Future<void> vaultNodes(BuildContext context, App app, List<Node> nodes, Future<void> Function() done) async {
  if (!await askSure(context, title: t('Move to vault'), body: t('Encrypted on this phone, then the original is deleted from the server, its older versions too. The server has had this file, so the vault keeps it safe from now on, not before.'), confirm: t('Move to vault')) || !context.mounted) return;
  await openVault(context, app, bring: nodes);
  await done();
}

Future<void> shareChosen(BuildContext context, Api api, List<Node> nodes, {bool canLink = true}) =>
    shareNodes(context, api, nodes, canLink: canLink);

Future<void> inviteSeveral(BuildContext context, Api api, List<Node> nodes) =>
    showPanel(context, (_) => ShareWithPeople(api: api, nodes: nodes));

/// Several items with people on this server (K907): each person picked gets each of them, as if shared one
/// by one; a folder to see and download only, more given on the folder's own Share. Says how it went.
class ShareWithPeople extends StatefulWidget {
  const ShareWithPeople({super.key, required this.api, required this.nodes, this.inPage = false});
  /// On the People page, which has its own margins and heading.
  final bool inPage;
  final Api api;
  final List<Node> nodes;
  @override
  State<ShareWithPeople> createState() => _ShareWithPeopleState();
}

class _ShareWithPeopleState extends State<ShareWithPeople> {
  final typing = TextEditingController();
  final given = <String, int>{}; // who, and how many of them
  String? problem;
  bool busy = false, canAdd = false, canChange = false, canDelete = false;
  bool get _folders => widget.nodes.any((n) => n.isDir);

  @override
  void dispose() {
    typing.dispose();
    super.dispose();
  }

  Future<void> _give(String who) async {
    setState(() {
      busy = true;
      problem = null;
    });
    var done = 0;
    String? failed;
    for (final n in widget.nodes) {
      try {
        n.isDir ? await widget.api.addMember(n.id, who, canAdd: canAdd, canChange: canChange, canDelete: canDelete) : await widget.api.shareWith(n, who);
        done++;
      } on ApiError catch (e) {
        failed ??= e.message;
        if (done == 0 && e.code == 'not_found') break; // no such person: the rest would say the same
      }
    }
    if (!mounted) return;
    setState(() {
      busy = false;
      if (done > 0) given[who] = done;
      if (done == 0) typing.text = who;
      problem = failed;
    });
  }

  @override
  Widget build(BuildContext context) {
    final small = context.type.bodySmall;
    return Padding(
      padding: widget.inPage ? EdgeInsets.zero : const EdgeInsets.fromLTRB(22, 0, 22, 16),
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        if (widget.inPage)
          Text(t('Each of them goes to whoever you pick, as if shared one by one.'), style: small)
        else if (widget.nodes.length == 1)
          Text(t('Share “{name}” with people', {'name': widget.nodes.single.name}), style: context.type.titleMedium, maxLines: 2, overflow: TextOverflow.ellipsis)
        else ...[
          Text(t('Share {n} items with people', {'n': widget.nodes.length}), style: context.type.titleMedium),
          const SizedBox(height: 6),
          Text(t('Each of them goes to whoever you pick, as if shared one by one.'), style: small),
        ],
        // What they may do in the folders among them, chosen before picking (K1034).
        if (_folders) ...[
          const SizedBox(height: 10),
          Text(t('In the folders they may also'), style: context.type.labelLarge?.copyWith(color: context.kb.muted)),
          const SizedBox(height: 4),
          Wrap(spacing: 8, children: [
            FilterChip(label: Text(t('Add')), avatar: const Icon(LucideIcons.upload, size: 16), selected: canAdd, onSelected: (v) => setState(() => canAdd = v)),
            FilterChip(label: Text(t('Edit')), avatar: const Icon(LucideIcons.pencil, size: 16), selected: canChange, onSelected: (v) => setState(() => canChange = v)),
            FilterChip(label: Text(t('Delete')), avatar: const Icon(LucideIcons.trash2, size: 16), selected: canDelete, onSelected: (v) => setState(() => canDelete = v)),
          ]),
          const SizedBox(height: 4),
          Text(t('What they add takes room in your storage, not in theirs.'), style: small),
        ],
        const SizedBox(height: 10),
        PeoplePicker(api: widget.api, controller: typing, chosen: given.keys.toSet(), onPick: _give),
        if (busy) const Padding(padding: EdgeInsets.only(top: 8), child: LinearProgressIndicator()),
        if (problem != null) Padding(padding: const EdgeInsets.only(top: 6), child: Text(problem!, style: small?.copyWith(color: context.kb.danger))),
        if (given.isNotEmpty) ...[
          const SizedBox(height: 14),
          Text(t('Who has them'), style: context.type.labelLarge?.copyWith(color: context.kb.muted)),
          for (final MapEntry(key: who, value: n) in given.entries)
            Padding(
              padding: const EdgeInsets.symmetric(vertical: 6),
              child: Row(children: [
                CircleAvatar(radius: 14, backgroundColor: context.kb.accentSoft, child: Text(who.characters.first.toUpperCase(), style: TextStyle(color: context.kb.ink, fontSize: 12, fontWeight: FontWeight.w600))),
                const SizedBox(width: 10),
                Expanded(child: Text(who, style: context.type.bodyMedium)),
                Text(t('{n} of {total}', {'n': n, 'total': widget.nodes.length}), style: small),
              ]),
            ),
        ],
      ]),
    );
  }
}

/// The addresses a link can go out with: the remote one first, when there is one, or the one of home. The
/// person may know who it is for: someone in the house or not.
List<(String, String)> linkAddresses(String link, {required String? remote, required String? home}) {
  final path = Uri.parse(link).replace(scheme: 'http', host: 'x', port: 80);
  final tail = '${path.path}${path.hasQuery ? '?${path.query}' : ''}${path.hasFragment ? '#${path.fragment}' : ''}';
  String at(String base) => '${base.replaceFirst(RegExp(r'/+$'), '')}$tail';
  final out = <(String, String)>[];
  if (remote != null) out.add((t('Remote'), at(remote)));
  if (home != null && home != remote) out.add((t('Home network'), at(home)));
  return out.isEmpty ? [('', link)] : out;
}

/// A link's address, home or remote as the person likes, to copy or to send with an app.
class LinkAddress extends StatefulWidget {
  const LinkAddress({super.key, required this.link});
  final String link;
  @override
  State<LinkAddress> createState() => _LinkAddressState();
}

class _LinkAddressState extends State<LinkAddress> {
  late final addresses = () {
    final c = App.current?.connection;
    return linkAddresses(widget.link, remote: c?.remote, home: c?.home);
  }();
  int at = 0;

  @override
  Widget build(BuildContext context) {
    final (name, link) = addresses[at];
    return Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
      Container(
        padding: const EdgeInsets.fromLTRB(12, 8, 4, 12),
        decoration: BoxDecoration(color: context.kb.raised, borderRadius: BorderRadius.circular(10)),
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          if (addresses.length > 1)
            Row(children: [
              Expanded(child: Text(name, style: context.type.labelMedium?.copyWith(color: context.kb.muted))),
              IconButton(
                tooltip: t('Change address'),
                visualDensity: VisualDensity.compact,
                icon: const Icon(LucideIcons.arrowLeftRight, size: 18),
                onPressed: () => setState(() => at = (at + 1) % addresses.length),
              ),
            ]),
          Padding(padding: const EdgeInsets.only(right: 8), child: SelectableText(link, maxLines: 3, style: context.type.bodySmall)),
        ]),
      ),
      const SizedBox(height: 12),
      Row(children: [
        Expanded(child: CopyButton(text: link)),
        const SizedBox(width: 10),
        Expanded(child: FilledButton.icon(onPressed: () => SharePlus.instance.share(ShareParams(text: link)), icon: const Icon(LucideIcons.share2, size: 18), label: FittedBox(fit: BoxFit.scaleDown, child: Text(t('Share'), maxLines: 1)))),
      ]),
    ]);
  }
}

/// The actions of a selection, in one panel: the bar has room for few. What is [onBar] is not here again.
Future<void> selectionActions(BuildContext context, App app, List<Node> nodes, String parent, Future<void> Function() done, {Future<void> Function()? lock, Set<String> onBar = const {}}) => showPanel(
      context,
      (c) {
        void go(Future<void> Function(BuildContext, App, List<Node>, Future<void> Function()) what) {
          Navigator.pop(c);
          what(context, app, nodes, done);
        }

        final one = nodes.length == 1 ? nodes.single : null;
        final media = nodes.every((n) => n.isImage || kindOf(n) == Kind.video) || nodes.every((n) => kindOf(n) == Kind.audio);
        void addToAlbumNow() {
          Navigator.pop(c);
          addToAlbum(context, app, nodes);
        }

        Future<void> favorite() async {
          Navigator.pop(c);
          final ok = await guard(context, () => app.api.favoriteMany(nodes, true)); // in one request (K1774)
          if (ok && context.mounted) say(context, t('{n} added to favorites', {'n': nodes.length}), kind: Notice.success);
          await done();
        }

        // Kept on this phone to use without a connection; folders with what is in them.
        Future<void> keepOffline() async {
          Navigator.pop(c);
          var here = 0;
          for (final n in nodes) {
            if (!context.mounted) return;
            if (await guard(context, () => Offline.instance.keep(app.api, n))) here++;
          }
          if (here > 0 && context.mounted) say(context, t('{n} kept on this phone', {'n': here}), kind: Notice.success);
        }

        Future<void> save() async {
          Navigator.pop(c);
          int? saved;
          final picked = await Transfers.instance.pickFolderToSave();
          if (picked == null || !context.mounted) return;
          say(context, t('Saving in the background. It is in Transfers.'), kind: Notice.info);
          await guard(context, () async => saved = await Transfers.instance.saveInto(app.api, nodes, picked));
          if (saved != null && context.mounted) say(context, t('{n} saved', {'n': saved!}), kind: Notice.success);
        }

        void compress() {
          Navigator.pop(c);
          compressNodes(context, app, nodes, parent, done);
        }

        // The four done most on top, side by side, the rest in a short list under them (K1748): a plain list
        // of nine was taller than a small phone's screen.
        // What the bar has already leaves its place to the next.
        final all = [
          for (final x in [
            if (media) ('album', LucideIcons.imagePlus, t('Add to album'), addToAlbumNow),
            ('move', LucideIcons.folderInput, t('Move to…'), () => go(moveNodes)),
            ('copy', LucideIcons.copy, t('Copy to…'), () => go(copyNodes)),
            ('favorite', LucideIcons.heart, t('Favorite'), favorite),
            ('offline', LucideIcons.cloudDownload, t('Keep offline'), keepOffline),
            ('compress', LucideIcons.archive, t('Compress'), compress),
            ('save', LucideIcons.folderDown, t('Save as…'), save),
          ])
            if (!onBar.contains(x.$1)) x,
        ];
        return SingleChildScrollView(
          child: Column(mainAxisSize: MainAxisSize.min, children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(22, 0, 22, 10),
              child: Align(alignment: AlignmentDirectional.centerStart, child: Text(t('{n} selected', {'n': nodes.length}), style: c.type.titleMedium)),
            ),
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: 8),
              child: Row(children: [
                for (final (i, (id, icon, label, work)) in all.take(4).indexed) SheetTopAction(icon, id == 'offline' ? t('Offline') : label, work, primary: i == 0, key: ValueKey('sel-$id')),
              ]),
            ),
            Divider(height: 22, indent: 16, endIndent: 16, color: c.kb.line),
            // One chosen in Photos or a kind's list: where it lies (K1707).
            if (one != null && one.parentId != null && one.parentId != parent)
              SheetItem(icon: LucideIcons.folderOpen, label: t('Show in folder'), onTap: () {
                Navigator.pop(c);
                revealInFolder(context, app.api, app, one);
              }),
            for (final (_, icon, label, work) in all.skip(4)) SheetItem(icon: icon, label: label, onTap: work),
            if (canVault(nodes)) SheetItem(icon: LucideIcons.lock, label: t('Move to vault'), onTap: () => go(vaultNodes)),
            if (canLock(nodes))
              SheetItem(key: const ValueKey('sel-lock'), icon: LucideIcons.folderLock, label: t('Move to locked folder'), onTap: () {
                Navigator.pop(c);
                lock != null ? lock() : lockNodes(context, app, nodes, done);
              }),
            const SizedBox(height: 8),
          ]),
        );
      },
    );

