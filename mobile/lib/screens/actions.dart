import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:share_plus/share_plus.dart';

import '../api.dart';
import '../disks.dart';
import '../pool.dart' show eachAtOnce;
import '../local_copy.dart' show onThePhone;
import '../transfers.dart';
import '../offline.dart';
import '../i18n.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'share_sheet.dart' show shareSheet;
import 'shell.dart';
import 'vault.dart' show openVault;
import 'people_picker.dart';
import 'albums.dart' show addToAlbum;
import 'files.dart' show revealInFolder;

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
Future<void> peopleInFolder(BuildContext context, Api api, Node folder) => shareSheet(context, api, folder);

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
  final ok = await guard(context, () => eachAtOnce(nodes, 3, (Node n) => app.api.copy(n, to)));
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
Future<void> shareLink(BuildContext context, Api api, Node n, {String? fragment}) => showPanel(context, (c) => _ShareForm(outer: context, api: api, node: n, fragment: fragment));

/// What was chosen, shared (K813): as one link for all of them, or the files sent to an app. Nothing is
/// downloaded before the person has chosen, and sending says how many must be.
Future<void> shareChosen(BuildContext context, Api api, List<Node> nodes) async {
  if (nodes.length == 1) return shareSheet(context, api, nodes.single);
  final files = nodes.where((n) => !n.isDir).toList();
  // How many are not on the phone yet, said when known: the sheet does not wait for it.
  final onPhone = onThePhone(files);
  await showPanel(context, (c) => Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        Padding(padding: const EdgeInsets.fromLTRB(22, 0, 22, 8), child: Text(t('Share {n} items', {'n': nodes.length}), style: c.type.titleMedium)),
        // Each of them with someone on this server, as one would share it alone (K907).
        SheetItem(
          icon: LucideIcons.users,
          label: t('With people on this server'),
          onTap: () {
            Navigator.pop(c);
            showPanel(context, (_) => _ShareWithPeople(api: api, nodes: nodes));
          },
        ),
        SheetItem(
          icon: LucideIcons.link,
          label: t('One link for all of them'),
          onTap: () {
            Navigator.pop(c);
            showPanel(context, (_) => _ShareForm(outer: context, api: api, node: nodes.first, several: nodes));
          },
        ),
        if (files.isNotEmpty)
          FutureBuilder<List<Node>>(
            future: onPhone,
            builder: (_, here) {
              final away = here.hasData ? files.length - here.data!.length : 0;
              return SheetItem(
                icon: LucideIcons.send,
                label: away == 0 ? t('Send the files') : t('Send the files ({n} to download first)', {'n': away}),
                onTap: () {
                  Navigator.pop(c);
                  guard(context, () => Transfers.instance.shareFiles(api, files));
                },
              );
            },
          ),
        if (files.length < nodes.length) Padding(padding: const EdgeInsets.fromLTRB(22, 4, 22, 0), child: Text(t('Folders go by link: an app takes files only.'), style: c.type.bodySmall)),
        const SizedBox(height: 8),
      ]));
}

/// Several items with people on this server (K907): each person picked gets each of them, as if shared one
/// by one; a folder to see and download only, more given on the folder's own Share. Says how it went.
class _ShareWithPeople extends StatefulWidget {
  const _ShareWithPeople({required this.api, required this.nodes});
  final Api api;
  final List<Node> nodes;
  @override
  State<_ShareWithPeople> createState() => _ShareWithPeopleState();
}

class _ShareWithPeopleState extends State<_ShareWithPeople> {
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
      padding: const EdgeInsets.fromLTRB(22, 0, 22, 16),
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        Text(t('Share {n} items with people', {'n': widget.nodes.length}), style: context.type.titleMedium),
        const SizedBox(height: 6),
        Text(t('Each of them goes to whoever you pick, as if shared one by one.'), style: small),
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
                CircleAvatar(radius: 14, backgroundColor: context.kb.accentSoft, child: Text(who.characters.first.toUpperCase(), style: TextStyle(color: context.kb.accent, fontSize: 12, fontWeight: FontWeight.w600))),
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

/// A new link: for whoever has it, with no account, and its limits. People on this server are the Share
/// sheet's other part (K811). A link to a file of the vault carries its key.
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
          SizedBox.square(dimension: 40, child: Preview(api: widget.api, node: node, radius: 8)),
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
Future<void> linkReady(BuildContext context, String link, {bool made = true}) => showPanel(context, (c) => _LinkReady(link: link, made: made));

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

class _LinkReady extends StatefulWidget {
  const _LinkReady({required this.link, this.made = true});
  final String link;
  final bool made; // just made: says so
  @override
  State<_LinkReady> createState() => _LinkReadyState();
}

class _LinkReadyState extends State<_LinkReady> {
  late final addresses = () {
    final c = App.current?.connection;
    return linkAddresses(widget.link, remote: c?.remote, home: c?.home);
  }();
  int at = 0;

  @override
  Widget build(BuildContext context) {
    final (name, link) = addresses[at];
    return Padding(
      padding: const EdgeInsets.fromLTRB(22, 6, 22, 16),
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        Text(widget.made ? t('Your link is ready') : t('Link'), style: context.type.titleMedium),
        const SizedBox(height: 10),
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

/// The actions of a selection, in one panel: the bar has room for few.
Future<void> selectionActions(BuildContext context, App app, List<Node> nodes, String parent, Future<void> Function() done) => showPanel(
      context,
      (c) {
        void go(Future<void> Function(BuildContext, App, List<Node>, Future<void> Function()) what) {
          Navigator.pop(c);
          what(context, app, nodes, done);
        }

        final one = nodes.length == 1 ? nodes.single : null;
        final media = nodes.every((n) => n.isImage || kindOf(n) == Kind.video);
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

        // The four done most on top, side by side, the rest in a short list under them (K1748): a plain list
        // of nine was taller than a small phone's screen.
        return SingleChildScrollView(
          child: Column(mainAxisSize: MainAxisSize.min, children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(22, 0, 22, 10),
              child: Align(alignment: AlignmentDirectional.centerStart, child: Text(t('{n} selected', {'n': nodes.length}), style: c.type.titleMedium)),
            ),
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: 8),
              child: Row(children: [
                if (media) SheetTopAction(LucideIcons.imagePlus, t('Add to album'), addToAlbumNow, primary: true, key: const ValueKey('sel-album')),
                SheetTopAction(LucideIcons.folderInput, t('Move to…'), () => go(moveNodes), primary: !media, key: const ValueKey('sel-move')),
                SheetTopAction(LucideIcons.copy, t('Copy to…'), () => go(copyNodes), key: const ValueKey('sel-copy')),
                SheetTopAction(LucideIcons.heart, t('Favorite'), favorite, key: const ValueKey('sel-favorite')),
                if (!media) SheetTopAction(LucideIcons.cloudDownload, t('Offline'), keepOffline, key: const ValueKey('sel-offline')),
              ]),
            ),
            Divider(height: 22, indent: 16, endIndent: 16, color: c.kb.line),
            // One chosen in Photos or a kind's list: where it lies (K1707).
            if (one != null && one.parentId != null && one.parentId != parent)
              SheetItem(icon: LucideIcons.folderOpen, label: t('Show in folder'), onTap: () {
                Navigator.pop(c);
                revealInFolder(context, app.api, app, one);
              }),
            SheetItem(
              icon: LucideIcons.archive,
              label: t('Compress'),
              onTap: () {
                Navigator.pop(c);
                compressNodes(context, app, nodes, parent, done);
              },
            ),
            if (canVault(nodes)) SheetItem(icon: LucideIcons.lock, label: t('Move to vault'), onTap: () => go(vaultNodes)),
            if (media) SheetItem(icon: LucideIcons.cloudDownload, label: t('Keep offline'), onTap: keepOffline),
            if (nodes.isNotEmpty)
              SheetItem(
                icon: LucideIcons.folderDown,
                label: t('Save as…'),
                onTap: () async {
                  Navigator.pop(c);
                  int? saved;
                  final picked = await Transfers.instance.pickFolderToSave();
                  if (picked == null || !context.mounted) return;
                  say(context, t('Saving in the background. It is in Transfers.'), kind: Notice.info);
                  await guard(context, () async => saved = await Transfers.instance.saveInto(app.api, nodes, picked));
                  if (saved != null && context.mounted) say(context, t('{n} saved', {'n': saved!}), kind: Notice.success);
                },
              ),
            const SizedBox(height: 8),
          ]),
        );
      },
    );

/// Goes through the folders of My files, or of [start] (a disk's folder and its name). Answers with the one chosen.
/// At the top of My files the disks come first, with a disk's icon: every disk this person reaches, and one
/// only looked at cannot be chosen when something is put there ([writing]).
Future<String?> pickFolder(BuildContext context, App app, {required String title, required String action, Set<String> skip = const {}, (String, String)? start, bool writing = true}) =>
    Navigator.of(context, rootNavigator: true).push<(String, String)>(MaterialPageRoute(builder: (_) => _FolderPicker(app: app, title: title, action: action, skip: skip, start: start, writing: writing, everyDisk: true))).then((r) => r?.$1);

/// The same, answering with the folder's id and its path below where it started ("" for that itself). A path
/// is only good inside My files, so only the disks in it are first, not those of others (ADR 0044).
Future<(String, String)?> pickFolderAt(BuildContext context, App app, {required String title, required String action, Set<String> skip = const {}, (String, String)? start}) =>
    Navigator.of(context, rootNavigator: true).push<(String, String)>(MaterialPageRoute(builder: (_) => _FolderPicker(app: app, title: title, action: action, skip: skip, start: start, writing: true, everyDisk: false)));

class _FolderPicker extends StatefulWidget {
  const _FolderPicker({required this.app, required this.title, required this.action, required this.skip, this.start, required this.writing, required this.everyDisk});
  final App app;
  final String title, action;
  final Set<String> skip;
  final (String, String)? start;
  final bool writing, everyDisk;
  @override
  State<_FolderPicker> createState() => _FolderPickerState();
}

class _FolderPickerState extends State<_FolderPicker> {
  late final trail = <(String, String)>[widget.start ?? (widget.app.me.rootId, t('My files'))];
  List<Node>? folders;
  String? error;

  bool get _atTop => trail.length == 1 && trail.first.$1 == widget.app.me.rootId;
  Set<String> get _diskIds => {for (final d in Disks.instance.list) d.nodeId};

  /// The disks first at the top of My files: all of them, or only those that are folders there.
  List<Disk> get _disks {
    if (!_atTop || folders == null) return const [];
    final here = {for (final f in folders!) f.id};
    return [for (final d in Disks.instance.list) if (!widget.skip.contains(d.nodeId) && (widget.everyDisk || here.contains(d.nodeId))) d];
  }

  List<Node> get _folders => _atTop ? [for (final f in folders ?? const <Node>[]) if (!_diskIds.contains(f.id)) f] : folders ?? const [];
  bool _closed(Disk d) => !d.online || (widget.writing && !d.write);

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    setState(() => folders = null);
    try {
      final all = await widget.app.api.children(trail.last.$1);
      if (mounted) setState(() => folders = all.where((n) => n.isDir && !widget.skip.contains(n.id)).toList());
    } on ApiError catch (e) {
      if (mounted) {
        setState(() {
          folders = [];
          error = e.message;
        });
      }
    }
  }

  void _into(Node n) => _go(n.id, n.name);

  void _go(String id, String name) {
    trail.add((id, name));
    _load();
  }

  void _up() {
    trail.removeLast();
    _load();
  }

  // No need to leave to make the folder one wants.
  Future<void> _newFolder() async {
    final name = await askText(context, title: t('New folder'), label: t('Folder name'), confirm: t('Create'));
    if (name == null || name.trim().isEmpty || !mounted) return;
    await guard(context, () async {
      final made = await widget.app.api.mkdir(trail.last.$1, name.trim());
      if (mounted) _into(made);
    });
  }

  @override
  Widget build(BuildContext context) => PopScope(
        canPop: trail.length == 1,
        onPopInvokedWithResult: (popped, _) {
          if (!popped) _up();
        },
        child: Scaffold(
          appBar: AppBar(
            leading: IconButton(icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.maybePop(context)),
            titleSpacing: 0,
            title: Text(widget.title),
            actions: [IconButton(tooltip: t('New folder'), icon: const Icon(LucideIcons.folderPlus), onPressed: _newFolder)],
          ),
          body: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
            Padding(padding: const EdgeInsets.fromLTRB(Gap.screen, 4, Gap.screen, 10), child: Text(trail.last.$2, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.titleMedium)),
            if (error != null) Padding(padding: const EdgeInsets.all(Gap.screen), child: Text(error!, style: TextStyle(color: context.kb.danger))),
            Expanded(
              child: folders == null
                  ? const Center(child: CircularProgressIndicator())
                  : _folders.isEmpty && _disks.isEmpty
                      ? Empty(icon: LucideIcons.folder, title: t('No folders here'))
                      : ListView(children: [
                          for (final d in _disks)
                            Opacity(
                              opacity: _closed(d) ? .45 : 1,
                              child: Row2(
                                key: ValueKey('disk-${d.nodeId}'),
                                icon: LucideIcons.hardDrive,
                                color: context.kb.accent,
                                title: d.name,
                                subtitle: !d.online ? t('Not connected') : !d.write ? t('Only looking') : t('{size} free', {'size': formatSize(d.free)}),
                                onTap: _closed(d) ? null : () => _go(d.nodeId, d.name),
                              ),
                            ),
                          if (_disks.isNotEmpty && _folders.isNotEmpty) Divider(height: 1, color: context.kb.line),
                          for (final f in _folders) Row2(icon: LucideIcons.folder, title: f.name, onTap: () => _into(f)),
                        ]),
            ),
            SafeArea(
              top: false,
              child: Padding(
                padding: const EdgeInsets.all(Gap.screen),
                child: FilledButton(onPressed: () => Navigator.pop(context, (trail.last.$1, [for (final x in trail.skip(1)) x.$2].join('/'))), child: Text(widget.action)),
              ),
            ),
          ]),
        ),
      );
}
