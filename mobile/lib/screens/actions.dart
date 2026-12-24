import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:share_plus/share_plus.dart';

import '../api.dart';
import '../chores.dart';
import '../pool.dart' show eachAtOnce;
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
  ManyResult? r;
  final ok = await guard(context, () async => r = await app.api.moveMany(nodes, to)); // in one request (K1774)
  if (ok && context.mounted) saidMoved(context, app.api, [for (final n in nodes) if (r!.done.contains(n.id)) n], now: r!.nodes, refused: r!.refused);
  await done();
}

Future<void> copyNodes(BuildContext context, App app, List<Node> nodes, Future<void> Function() done) async {
  final to = await pickFolder(context, app, title: t('Copy to…'), action: t('Copy here'), skip: nodes.map((n) => n.id).toSet());
  if (to == null || !context.mounted) return;
  // The server copies, and a big file takes it a while with nothing else to show: a quiet line at the
  // bottom says it is at work, until the line that it is done takes its place.
  say(context, nodes.length == 1 ? t('Copying {name}…', {'name': nodes.single.name}) : t('Copying {n} items…', {'n': nodes.length}), long: true);
  // Three at once (K1774): each is a real copy on the server, so not all in one go, nor one after another.
  var copied = 0;
  final ok = await guard(context, () => Chores.instance.run(ChoreKind.copy, nodes.length, (tell) => eachAtOnce(nodes, 3, (Node n) async {
        await app.api.copy(n, to);
        tell(++copied);
      })));
  if (ok && context.mounted) say(context, t('Copied {n} items', {'n': nodes.length}), kind: Notice.success);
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

/// A link to send: open to whoever has it, or with a password, a limit and an end.
///
/// [fragment] is what a vault file's link carries after the #: the server never has it.
Future<void> shareLink(BuildContext context, Api api, Node n, {String? fragment, List<Node>? several}) => showPanel(context, (c) => _ShareForm(outer: context, api: api, node: n, fragment: fragment, several: several));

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

/// Create another link with limits, or a vault link with its key.
class _ShareForm extends StatefulWidget {
  const _ShareForm({required this.outer, required this.api, required this.node, this.fragment, this.several});
  final BuildContext outer; // this panel closes before the link is shown
  final Api api;
  final Node node;
  final String? fragment;
  final List<Node>? several; // one link for all of these (K813): for viewing only
  @override
  State<_ShareForm> createState() => _ShareFormState();
}

class _ShareFormState extends State<_ShareForm> {
  static const caps = <int?>[100 << 20, 1 << 30, 10 << 30, 100 << 30, null];
  final password = TextEditingController(), limit = TextEditingController();
  bool upload = false, busy = false;
  DateTime? ends; // null: never (K717)
  int? cap = 1 << 30; // by default a link cannot fill the disk
  String? problem;

  bool get isFolder => widget.node.isDir && widget.several == null;

  @override
  void dispose() {
    password.dispose();
    limit.dispose();
    super.dispose();
  }

  Future<void> _work(Future<void> Function() work) async {
    setState(() {
      busy = true;
      problem = null;
    });
    try {
      await work();
    } on Exception catch (e) {
      if (mounted) setState(() => problem = e is ApiError ? e.message : t('Something went wrong'));
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  Future<void> _createLink() => _work(() async {
        final fragment = widget.fragment, several = widget.several;
        final url = several != null
            ? await widget.api.createItemsLink(several, password: password.text, maxDownloads: int.tryParse(limit.text), expires: ends)
            : await widget.api.createLink(
                widget.node,
                password: password.text,
                upload: upload,
                maxDownloads: upload ? null : int.tryParse(limit.text),
                maxUploadBytes: upload ? cap : null,
                expires: ends,
              );
        if (!mounted) return;
        Navigator.pop(context);
        if (widget.outer.mounted) await linkReady(widget.outer, fragment == null ? url : '$url#$fragment');
      });

  Widget _chips(List<Widget> chips) => Wrap(spacing: 8, runSpacing: 8, children: chips);

  // A small heading over each group: who, what they can do, how long.
  Widget _heading(String text) => Padding(
        padding: const EdgeInsets.fromLTRB(2, 18, 2, 8),
        child: Text(text.toUpperCase(), style: context.type.labelSmall?.copyWith(color: context.kb.muted, letterSpacing: .6)),
      );

  Widget _group(List<Widget> rows) => Container(
        padding: const EdgeInsets.fromLTRB(14, 6, 14, 12),
        decoration: BoxDecoration(color: context.kb.raised, borderRadius: BorderRadius.circular(14)),
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: rows),
      );

  Widget _label(IconData icon, String text) => Padding(
        padding: const EdgeInsets.only(top: 10, bottom: 8),
        child: Row(children: [Icon(icon, size: 17, color: context.kb.muted), const SizedBox(width: 10), Text(text, style: context.type.titleSmall)]),
      );

  // Two choices across the whole width, as one control: which one is on is plain at a glance.
  Widget _either(String left, String right, bool rightOn, void Function(bool) choose) => Choices<bool>(options: [(false, left), (true, right)], chosen: rightOn, onChoose: choose);

  @override
  Widget build(BuildContext context) {
    final vault = widget.fragment != null, node = widget.node;
    final small = context.type.bodySmall?.copyWith(color: context.kb.muted);
    return SingleChildScrollView(
      padding: const EdgeInsets.fromLTRB(20, 6, 20, 20), // showPanel keeps it above the keyboard (K803)
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        // What is being shared, first: the rest is about it.
        Row(children: [
          SizedBox.square(dimension: 40, child: Preview(api: widget.api, node: node)),
          const SizedBox(width: 12),
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
              Text(widget.several == null ? t('Share') : t('One link for {n} items', {'n': widget.several!.length}), style: context.type.titleMedium),
              widget.several == null ? FileName(node.name, style: small) : Text(widget.several!.map((n) => n.name).join(', '), maxLines: 2, overflow: TextOverflow.ellipsis, style: small),
            ]),
          ),
        ]),
        if (vault) Padding(padding: const EdgeInsets.only(top: 10), child: Text(t('The link carries the key of this one file. Whoever has the whole link can open it, and the server cannot.'), style: small)),
        ...[
          if (isFolder && !vault) ...[
            _heading(t('What they can do')),
            _either(t('View and download'), t('Upload only'), upload, (v) => setState(() => upload = v)),
            Padding(
              padding: const EdgeInsets.fromLTRB(2, 8, 2, 0),
              child: Text(upload ? t('A drop box: people can add files but cannot see what is inside, or replace anything.') : t('People see the folder and can download files.'), style: small),
            ),
          ],
          _heading(t('Limits')),
          _group([
            TextField(
              controller: password,
              obscureText: true,
              autofillHints: const [AutofillHints.newPassword],
              decoration: InputDecoration(labelText: t('Password (optional)'), prefixIcon: const Icon(LucideIcons.lock, size: 18), isDense: true),
            ),
            if (!upload) ...[
              const SizedBox(height: 10),
              TextField(
                controller: limit,
                keyboardType: TextInputType.number,
                decoration: InputDecoration(labelText: t('Times it can be opened'), hintText: t('No limit'), prefixIcon: const Icon(LucideIcons.eye, size: 18), isDense: true),
              ),
            ],
            _label(LucideIcons.clock, t('Ends')),
            // A day, a week, or a date and time of one's own (K717).
            EndsPicker(value: ends, onChange: (v) => setState(() => ends = v)),
            if (upload) ...[
              _label(LucideIcons.hardDriveUpload, t('Total upload limit')),
              _chips([
                for (final c in caps) ChoiceChip(showCheckmark: false, visualDensity: VisualDensity.compact, label: Text(c == null ? t('No limit') : formatSize(c)), selected: cap == c, onSelected: (_) => setState(() => cap = c)),
              ]),
            ],
          ]),
        ],
        if (problem != null) Padding(padding: const EdgeInsets.only(top: 10), child: Text(problem!, style: context.type.bodySmall?.copyWith(color: context.kb.danger))),
        const SizedBox(height: 18),
        FilledButton.icon(
          onPressed: busy ? null : _createLink,
          icon: const Icon(LucideIcons.link, size: 18),
          label: Text(t('Create link')),
        ),
      ]),
    );
  }
}

/// A link to copy, or to send with an app, as the person likes, from the address chosen: home or remote.
/// The same wherever a link is handed out: just made, or from Shared links (K804).
Future<void> linkReady(BuildContext context, String link, {bool made = true}) => showPanel(context, (c) => LinkAddress(link: link, title: made ? t('Your link is ready') : t('Link')));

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

class LinkAddress extends StatefulWidget {
  const LinkAddress({super.key, required this.link, this.title, this.inset = true});
  final String link;
  /// Above the address; none on the link page, which says it in its own heading.
  final String? title;
  /// Its own side margins, for a panel; none inside a page that has them.
  final bool inset;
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
    return Padding(
      padding: widget.inset ? const EdgeInsets.fromLTRB(22, 6, 22, 16) : EdgeInsets.zero,
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        if (widget.title case final title?) ...[
          Text(title, style: context.type.titleMedium),
          const SizedBox(height: 10),
        ],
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
          Expanded(child: FilledButton.icon(onPressed: () => SharePlus.instance.share(ShareParams(text: link)), icon: const Icon(LucideIcons.share2, size: 18), label: Text(t('Share')))),
        ]),
      ]),
    );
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
          final ok = await guard(context, () async {
            for (final n in nodes) {
              await Offline.instance.keep(app.api, n);
            }
          });
          if (ok && context.mounted) say(context, t('{n} kept on this phone', {'n': nodes.length}), kind: Notice.success);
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

