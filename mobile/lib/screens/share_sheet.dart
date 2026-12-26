import 'dart:async';

import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../api.dart';
import '../i18n.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import '../transfers.dart';
import 'actions.dart' show LinkAddress, ShareWithPeople;
import 'share_targets.dart';
import 'people_picker.dart';
import 'shell.dart' show guard;

Future<void> shareSheet(BuildContext context, Api api, Node node, {bool canLink = true}) =>
    shareNodes(context, api, [node], canLink: canLink);

const _maxLinkItems = 1000;

Future<void> shareNodes(BuildContext context, Api api, List<Node> nodes, {bool canLink = true, WidgetBuilder? albumMembers}) {
  final files = nodes.where((n) => !n.isDir).toList();
  final tooMany = nodes.length > _maxLinkItems;
  final own = canLink && !tooMany && nodes.isNotEmpty && nodes.every((n) => n.canOwnLink);
  return shareTargets(context, files,
    link: own ? () => linkPage(context, api, nodes, open: true) : null,
    checkLink: own && nodes.any((n) => n.ownershipUnknown) ? () => api.canLinkNodes(nodes) : null,
    linkDisabled: tooMany ? t('A link can include up to 1,000 items.') : null,
    members: albumMembers != null && !own ? () => showPanel(context, albumMembers) : null,
    // People on this server, on a page of their own (the owner, 2026-12-20: app, link, person); an album has its members.
    people: !own ? null : albumMembers != null ? () async => showPanel(context, albumMembers) : () => peoplePage(context, api, nodes),
    note: albumMembers != null && nodes.isNotEmpty ? t('Only your current photos and videos are included.')
        : files.length < nodes.length ? t('Folders go by link: an app takes files only.') : null,
    prepare: (send, progress, dismissed) => Transfers.instance.share(api, files, progress, send, dismissed: dismissed),
  );
}

/// The link page: the links to what was chosen, each with its address and all that can be set for it (the owner, 2026-12-26:
/// a second link had a sheet of its own, with settings that were nowhere else). People are on their own page (2026-12-20).
/// From Share, [open] makes the link at once if none is live.
Future<void> linkPage(BuildContext context, Api api, List<Node> nodes, {String? fragment, Widget? thumbnail, bool open = false}) =>
    Navigator.of(context, rootNavigator: true).push<void>(MaterialPageRoute(
      fullscreenDialog: true, builder: (_) => _LinkPage(api, nodes, fragment: fragment, thumbnail: thumbnail, open: open),
    ));

/// The same page for one link of the list of them all. [sealed]: to a file in the vault. Its key is not here, so the address
/// would open nothing, and the link can only be turned off.
Future<void> oneLinkPage(BuildContext context, Api api, Map<String, dynamic> link, {required String title, required Widget picture, bool folder = false, bool sealed = false}) =>
    Navigator.of(context, rootNavigator: true).push<void>(MaterialPageRoute(
      fullscreenDialog: true, builder: (_) => _LinkPage(api, const [], only: link, title: title, thumbnail: picture, folder: folder, sealed: sealed),
    ));

/// The people page: who on this server has what was chosen, adding someone and what they may do.
Future<void> peoplePage(BuildContext context, Api api, List<Node> nodes) =>
    Navigator.of(context, rootNavigator: true).push<void>(MaterialPageRoute(
      fullscreenDialog: true, builder: (_) => _PeoplePage(api, nodes),
    ));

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


/// What a page is about, on top: the picture and the name, or the first picture and how many.
class _Subject extends StatelessWidget {
  const _Subject(this.api, this.nodes, {this.thumbnail, this.title});
  final Api api;
  final List<Node> nodes;
  final Widget? thumbnail;
  final String? title; // with its picture, instead of the nodes

  @override
  Widget build(BuildContext context) {
    final several = nodes.length > 1;
    return Row(children: [
      SizedBox.square(dimension: 56, child: thumbnail ?? Preview(api: api, node: nodes.first, radius: 10)),
      const SizedBox(width: 14),
      Expanded(
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          FileName(title ?? (several ? t('{n} items', {'n': nodes.length}) : nodes.first.name), style: context.type.titleMedium),
          if (several) ...[
            const SizedBox(height: 2),
            Text(nodes.take(3).map((n) => n.name).join(', '), maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodySmall),
          ],
        ]),
      ),
    ]);
  }
}

/// A section's heading on these pages: room above it, a little below, in the muted colour.
class _Heading extends StatelessWidget {
  const _Heading(this.text);
  final String text;
  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.only(top: 28, bottom: 8),
    child: Text(text, style: context.type.labelLarge?.copyWith(color: context.kb.muted, letterSpacing: .2)),
  );
}

/// What is on the page, and under it what went wrong: always in sight, however long the page is and wherever it stands.
class _Body extends StatelessWidget {
  const _Body({required this.children, this.problem, this.controller});
  final List<Widget> children;
  final String? problem;
  final ScrollController? controller;

  @override
  Widget build(BuildContext context) => SafeArea(child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
    Expanded(child: ListView(controller: controller, padding: const EdgeInsets.fromLTRB(20, 12, 20, 24), children: children)),
    if (problem case final said?)
      Semantics(liveRegion: true, child: Padding(
        padding: const EdgeInsets.fromLTRB(20, 10, 20, 14),
        child: Row(children: [
          Icon(LucideIcons.circleAlert, size: 18, color: context.kb.danger),
          const SizedBox(width: 10),
          Expanded(child: Text(said, style: context.type.bodyMedium?.copyWith(color: context.kb.danger))),
        ]),
      )),
  ]));
}

/// A row with an icon, words and what is at its end (a switch, an arrow), the icon and words aligned on every row.
class _Line extends StatelessWidget {
  const _Line({required this.icon, required this.title, this.color, this.note, this.end, this.onTap});
  final IconData icon;
  final Color? color; // of the icon
  final String title;
  final String? note;
  final Widget? end;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) => InkWell(
    onTap: onTap,
    borderRadius: BorderRadius.circular(12),
    child: ConstrainedBox(
      constraints: const BoxConstraints(minHeight: 56),
      child: Row(children: [
        Icon(icon, size: 21, color: color ?? context.kb.icon),
        const SizedBox(width: 16),
        Expanded(
          child: Padding(
            padding: const EdgeInsets.symmetric(vertical: 8),
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, mainAxisSize: MainAxisSize.min, children: [
              Text(title, style: context.type.bodyLarge),
              if (note != null) Text(note!, style: context.type.bodySmall),
            ]),
          ),
        ),
        ?end,
      ]),
    ),
  );
}

class _LinkPage extends StatefulWidget {
  const _LinkPage(this.api, this.nodes, {this.fragment, this.thumbnail, this.open = false, this.only, this.title, this.folder = false, this.sealed = false});
  final String? fragment, title;
  final Widget? thumbnail;
  final Api api;
  final List<Node> nodes;
  final bool open, folder, sealed;
  final Map<String, dynamic>? only; // this link and no other
  @override
  State<_LinkPage> createState() => _LinkPageState();
}

class _LinkPageState extends State<_LinkPage> {
  bool busy = false;
  bool get several => widget.nodes.length > 1;
  List<Map<String, dynamic>>? links; // public links that name any of these
  String? problem;
  late bool _makeOne = widget.open; // once, as the page opens: never again by itself after Turn off
  String? _shown; // the link whose settings are open; the others are a line each
  final _scroll = ScrollController();

  /// May take uploads: one folder, not in the vault.
  bool get _folder => widget.only != null ? widget.folder : !several && widget.fragment == null && widget.nodes.first.isDir;

  @override
  void initState() {
    super.initState();
    if (widget.only case final link?) {
      links = [link];
      _shown = link['id'];
    } else {
      _load();
    }
  }

  @override
  void dispose() {
    _scroll.dispose();
    super.dispose();
  }

  late final _ids = {for (final n in widget.nodes) n.id};

  Future<List<Map<String, dynamic>>> _publicLinks() async {
    return [for (final l in await widget.api.allLinks())
      if (l['recipient'] == null && (_ids.contains(l['node_id']) || (l['items'] as List?)?.any(_ids.contains) == true)) l];
  }

  Future<void> _load() async {
    if (widget.nodes.isEmpty) return;
    try {
      final public = await _publicLinks();
      if (!mounted) return;
      setState(() {
        links = public;
        _shown = public.where((l) => !_ended(l)).firstOrNull?['id'];
      });
      // From Share, Link means a link: made now when none is live (the owner, 2026-12-20).
      final make = _makeOne && public.every(_ended);
      _makeOne = false;
      if (make) await _change(_create);
    } on ApiError catch (e) {
      if (mounted) setState(() => problem = e.message);
    }
  }

  Future<void> _create() async {
    final made = await widget.api.enableLink(widget.nodes);
    links = [made, ...?links];
    _shown = made['id'];
    if (_scroll.hasClients) unawaited(_scroll.animateTo(0, duration: const Duration(milliseconds: 220), curve: Curves.easeOutCubic)); // it is the first one
  }

  Future<void> _change(Future<void> Function() work) async {
    if (busy) return;
    setState(() {
      busy = true;
      problem = null;
    });
    try {
      await work();
    } on ApiError catch (e) {
      problem = e.message;
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  bool _ended(Map<String, dynamic> link) {
    final ends = link['expires_at'] as int?, max = link['max_downloads'] as int?;
    final uploadCap = link['max_upload_bytes'] as int?;
    return (ends != null && ends <= DateTime.now().millisecondsSinceEpoch) ||
        (max != null && (link['download_count'] ?? 0) >= max) ||
        (link['allow_upload'] == true && link['allow_download'] != true &&
            uploadCap != null && (link['uploaded_bytes'] ?? 0) >= uploadCap);
  }

  String? _itemOf(Map<String, dynamic> link) {
    final count = (link['items'] as List?)?.length ?? 0;
    if (count > 1) return t('Link for {n} items', {'n': count});
    if (several) return widget.nodes.where((n) => n.id == link['node_id']).firstOrNull?.name;
    return null;
  }

  /// What whoever has the link may do, as a sentence.
  String _allows(Map<String, dynamic> link) => link['allow_upload'] == true
      ? (link['allow_download'] == true ? t('View and upload') : t('Upload only'))
      : link['allow_download'] == false ? t('Can view') : t('Can view and download');

  static String? _nameOf(Map<String, dynamic> link) => (link['name'] as String?)?.isNotEmpty == true ? link['name'] : null;

  String _description(Map<String, dynamic> link) => [
    ?_itemOf(link),
    ?_nameOf(link),
    ..._state(link),
  ].join(' · ');

  // [open]: its settings are under it, and say the limit themselves.
  List<String> _state(Map<String, dynamic> link, {bool open = false}) => [
    if (!open) if (link['max_downloads'] case final int max) t('{used} of {max} downloads', {'used': link['download_count'] ?? 0, 'max': max}),
    if (_ended(link)) t('Ended'),
    if (link['open_count'] case final int n) n == 0 ? t('Not opened yet') : t('Opened {n}×, last on {date}', {'n': n, 'date': MaterialLocalizations.of(context).formatMediumDate(DateTime.fromMillisecondsSinceEpoch(link['opened_at'] ?? 0))}),
  ];

  Future<void> _turnOff(Map<String, dynamic> link) async {
    final what = _description(link);
    if (!await askSure(context, title: t('Turn off this link?'), body: '${what.isEmpty ? '' : '$what\n\n'}${t('People who have it will no longer be able to open it. This cannot be undone; you can make a new link later.')}', confirm: t('Turn off'), danger: true) || !mounted) return;
    await _change(() async {
      await widget.api.revokeLink(link['id']);
      links!.remove(link);
      if (_shown == link['id']) _shown = links!.where((l) => !_ended(l)).firstOrNull?['id'];
    });
    if (widget.only != null && links!.isEmpty && mounted) Navigator.pop(context); // nothing left to show
  }

  static const _caps = <int?>[100 << 20, 1 << 30, 10 << 30, 100 << 30, null];

  // What a folder's link allows: seeing what is in it, adding to it, or both.
  Future<void> _allow(Map<String, dynamic> link, String what) async {
    final view = what != 'add', add = what != 'view';
    if (view && link['allow_download'] != true && !await askSure(context, title: t('Allow downloading?'),
      body: t('Anyone with this link will be able to see and download what is in the folder.'),
      confirm: t('Allow downloading'))) {
      return;
    }
    if (!mounted) return;
    await _patch(link, {
      if (view != (link['allow_download'] == true)) 'allow_download': view,
      if (add != (link['allow_upload'] == true)) 'allow_upload': add,
      if (add && link['allow_upload'] != true) 'max_upload_bytes': 1 << 30, // to start with: a link cannot fill the disk
    });
    if (!add) {
      link['max_upload_bytes'] = null; // as the server does
      if (link.containsKey('upload_types')) link['upload_types'] = null;
    }
  }

  /// The kinds of files an upload link takes (ADR 0112), as people say them.
  static String _kindsOf(List? kinds) => kinds == null || kinds.isEmpty ? t('All files') : [
    for (final String k in kinds)
      switch (k) { 'media' => t('Photos and videos'), 'audio' => t('Audio and music'), 'documents' => t('Documents'), _ => k.substring(1).toUpperCase() },
  ].join(', ');

  /// What was typed, "zip, .STL *.tar.gz", as endings; null when one of them is none. The server has the same rule.
  static List<String>? _endings(String typed) {
    final all = {for (final w in typed.toLowerCase().split(RegExp(r'[\s,;]+'))) if (w.isNotEmpty) '.${w.split('.').last}'};
    return all.isNotEmpty && all.length <= 30 && all.every(RegExp(r'^\.[a-z0-9][a-z0-9_+-]{0,15}$').hasMatch) ? all.toList() : null;
  }

  Future<void> _kinds(Map<String, dynamic> link) async {
    final now = (link['upload_types'] as List?)?.cast<String>() ?? const <String>[];
    final own = now.isNotEmpty && now.every((k) => k.startsWith('.')) && !(now.length == 1 && now.single == '.pdf');
    final chosen = await showPanel<String>(context, (c) => ListView(shrinkWrap: true, children: [
      Padding(padding: const EdgeInsets.fromLTRB(22, 4, 22, 8), child: Text(t('Kinds of files'), style: c.type.titleMedium)),
      for (final (kind, title, on) in [
        ('', t('All files'), now.isEmpty),
        ('media', t('Photos and videos'), now.length == 1 && now.single == 'media'),
        ('audio', t('Audio and music'), now.length == 1 && now.single == 'audio'),
        ('documents', t('Documents'), now.length == 1 && now.single == 'documents'),
        ('.pdf', t('Only PDF'), now.length == 1 && now.single == '.pdf'),
        ('own', t('Other endings…'), own),
      ])
        Semantics(
          inMutuallyExclusiveGroup: true,
          checked: on,
          child: Row2(
            icon: on ? LucideIcons.circleCheckBig : LucideIcons.circle, color: on ? c.kb.ink : c.kb.faint,
            title: title, subtitle: kind == 'own' && own ? _kindsOf(now) : null, chevron: false, onTap: () => Navigator.pop(c, kind),
          ),
        ),
    ]));
    if (chosen == null || !mounted) return;
    if (chosen != 'own') return _patch(link, {'upload_types': chosen.isEmpty ? null : [chosen]});
    final said = await askText(context, title: t('Kinds of files'), body: t('Endings of names, for example: zip, stl'), label: t('Endings'), confirm: t('Save'),
      value: own ? [for (final k in now) k.substring(1)].join(', ') : '');
    if (said == null || !mounted) return;
    final read = _endings(said);
    if (read == null) {
      problem = t('Endings of names, for example: zip, stl');
      return;
    }
    await _patch(link, {'upload_types': read});
  }

  Future<void> _patch(Map<String, dynamic> link, Map<String, Object?> change) async {
    if (change.isEmpty) return;
    await widget.api.updateLink(link['id'], change);
    for (final MapEntry(key: field, value: value) in change.entries) {
      if (field == 'password') {
        link['has_password'] = value != '';
      } else {
        link[field] = value;
      }
    }
  }

  // How often its files may be downloaded; nothing typed is no limit.
  Future<void> _limit(Map<String, dynamic> link) async {
    final said = await askText(context, title: t('Download limit'), body: t('A file counts when somebody opens or downloads it, once in each browser. Leave it empty for no limit.'),
      label: t('Download limit'), confirm: t('Save'), value: '${link['max_downloads'] ?? ''}', number: true);
    if (said == null || !mounted) return;
    final most = int.tryParse(said);
    if (said.isNotEmpty && (most == null || most < 1 || most > 1000000)) {
      problem = t('A number from 1 to 1,000,000');
      return;
    }
    await _patch(link, {'max_downloads': most});
  }

  Future<void> _name(Map<String, dynamic> link) async {
    final name = await askText(context, title: t('Name'), body: t('Only you see it.'), label: t('Name'), confirm: t('Save'), value: _nameOf(link) ?? '');
    if (name == null || !mounted || name == (_nameOf(link) ?? '')) return;
    await _patch(link, {'name': name.characters.take(120).toString()});
  }

  Future<void> _password(Map<String, dynamic> link, bool on) async {
    final password = on ? await askText(context, title: t('Require password'), body: t('At least 4 characters'), label: t('Password'), confirm: t('Save'), secret: true) : '';
    if (password == null || !mounted) return;
    if (on && password.characters.length < 4) {
      problem = t('At least 4 characters');
      return;
    }
    await _patch(link, {'password': password});
  }

  // The whole row turns it, as a list row with a switch does.
  Widget _switch(IconData icon, String title, bool on, Future<void> Function(bool)? change, {String? note}) => _Line(
    icon: icon, title: title, note: note,
    onTap: busy || change == null ? null : () => _change(() => change(!on)),
    end: Switch(value: on, onChanged: busy || change == null ? null : (v) => _change(() => change(v))),
  );

  // A line that opens a question, with what is set now under its name.
  Widget _asks(IconData icon, String title, String note, Future<void> Function() ask) => _Line(
    icon: icon, title: title, note: note,
    onTap: busy ? null : () => _change(ask),
    end: Icon(LucideIcons.chevronRight, size: 18, color: context.kb.muted),
  );

  // Something chosen in place, under its name and as far in as the names are.
  Widget _choice(IconData icon, String title, Widget choice, {String? note, String? below}) => Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
    _Line(icon: icon, title: title, note: note),
    IgnorePointer(ignoring: busy, child: choice),
    if (below != null) Padding(padding: const EdgeInsets.only(top: 8), child: Text(below, style: context.type.bodySmall)),
    const SizedBox(height: 10),
  ]);

  List<Widget> _settings(Map<String, dynamic> link) {
    final view = link['allow_download'] != false, add = link['allow_upload'] == true;
    final ends = link['expires_at'] as int?, most = link['max_downloads'] as int?, cap = link['max_upload_bytes'] as int?;
    final got = formatSize(link['uploaded_bytes'] ?? 0);
    return [
      if (_folder) ...[
        _Line(icon: LucideIcons.globe, title: t('What they can do'), note: t('Anyone with the link')),
        // A line each, as wide as the page: in three boxes side by side the names were cut in German, and in large letters.
        for (final (what, on, title, note) in [
          ('view', !add, t('View and download'), t('People see the folder and can download files.')),
          ('both', view && add, t('View and upload'), t('People see the folder, download files and add their own.')),
          ('add', !view, t('Upload only'), t('A drop box: people can add files but cannot see what is inside, or replace anything.')),
        ])
          Semantics(
            inMutuallyExclusiveGroup: true,
            checked: on,
            child: _Line(
              icon: on ? LucideIcons.circleCheckBig : LucideIcons.circle, color: on ? context.kb.ink : context.kb.faint,
              title: title, note: note,
              onTap: busy || on ? null : () => _change(() => _allow(link, what)),
            ),
          ),
        const SizedBox(height: 6),
      ] else
        _Line(icon: LucideIcons.globe, title: t('Anyone with the link'), note: _allows(link)),
      if (add)
        _choice(LucideIcons.hardDriveUpload, t('Total upload limit'), Wrap(spacing: 8, runSpacing: 4, children: [
          for (final c in [if (!_caps.contains(cap)) cap, ..._caps])
            ChoiceChip(showCheckmark: false, visualDensity: VisualDensity.compact, label: Text(c == null ? t('No limit') : formatSize(c)), selected: cap == c,
              onSelected: (_) => _change(() => _patch(link, {if (cap != c) 'max_upload_bytes': c}))),
        ]), note: cap == null ? t('{size} received', {'size': got}) : t('{size} of {size2} received', {'size': got, 'size2': formatSize(cap)}),
          below: t('What they add takes room in your storage.')),
      if (add && link.containsKey('upload_types')) // not from a server from before
        _asks(LucideIcons.fileCheck, t('Kinds of files'), _kindsOf(link['upload_types']), () => _kinds(link)),
      _switch(LucideIcons.lock, t('Require password'), link['has_password'] == true, (on) => _password(link, on)),
      _choice(LucideIcons.calendarClock, t('Ends'), EndsPicker(
        value: ends == null ? null : DateTime.fromMillisecondsSinceEpoch(ends),
        onChange: (v) => _change(() => _patch(link, {'expires_at': v?.millisecondsSinceEpoch})),
      )),
      if (view)
        _asks(LucideIcons.download, t('Download limit'), most == null ? t('No limit') : t('{used} of {max} downloads', {'used': link['download_count'] ?? 0, 'max': most}), () => _limit(link)),
      _asks(LucideIcons.tag, t('Name'), _nameOf(link) ?? t('Only you see it.'), () => _name(link)),
    ];
  }

  Widget _link(Map<String, dynamic> link) {
    final path = link['url'] as String? ?? '';
    final url = path.startsWith('/') ? '${widget.api.base}$path' : path;
    // The only one: under a heading, always open. Of several one is open, and each says which it is: by its name, or what it is for.
    final alone = links!.length == 1 && (widget.only != null || !_ended(link)), shown = alone || _shown == link['id'];
    final said = [?_nameOf(link), ?_itemOf(link)].join(' · '), what = said.isEmpty ? null : said, state = _state(link, open: shown && !widget.sealed).join(' · ');
    return Column(key: ValueKey<String>(link['id'] as String? ?? path), crossAxisAlignment: CrossAxisAlignment.stretch, children: [
      if (alone)
        _Heading(what ?? t('Link'))
      else
        _Line(
          icon: _ended(link) ? LucideIcons.link2Off : LucideIcons.link,
          title: what ?? (_ended(link) ? t('Link') : _allows(link)),
          note: state.isEmpty ? null : state,
          onTap: () => setState(() => _shown = shown ? null : link['id']),
          end: Icon(shown ? LucideIcons.chevronUp : LucideIcons.chevronDown, size: 18, color: context.kb.muted),
        ),
      if (shown) ...[
        if (!widget.sealed) ...[
          LinkAddress(key: ValueKey(path), link: widget.fragment == null ? url : '$url#${widget.fragment}'),
          if (alone && state.isNotEmpty) Padding(padding: const EdgeInsets.only(top: 8), child: Text(state, style: context.type.bodySmall)),
          const SizedBox(height: 8),
          ..._settings(link),
        ],
        const SizedBox(height: 4),
        Align(
          alignment: AlignmentDirectional.centerStart,
          child: TextButton.icon(
            style: TextButton.styleFrom(foregroundColor: context.kb.danger, padding: const EdgeInsets.symmetric(horizontal: 4)),
            icon: const Icon(LucideIcons.link2Off, size: 19),
            label: Text(t('Turn off link')),
            onPressed: busy ? null : () => _turnOff(link),
          ),
        ),
      ],
    ]);
  }

  @override
  Widget build(BuildContext context) {
    final small = context.type.bodySmall;
    final live = links?.where((link) => !_ended(link)).toList();
    return Scaffold(
      appBar: AppBar(
        leading: const CloseButton(),
        title: Text(t('Share link')),
        actions: [TextButton(onPressed: busy ? null : () => Navigator.pop(context), child: Text(t('Done')))],
      ),
      body: _Body(controller: _scroll, problem: problem, children: [
        if (widget.only != null) ...[
          _Subject(widget.api, const [], thumbnail: widget.thumbnail, title: widget.title),
          for (final link in links!) _link(link),
        ] else if (widget.nodes.isEmpty)
          Text(t('No photos to share by link.'))
        else ...[
          _Subject(widget.api, widget.nodes, thumbnail: widget.thumbnail),
          if (widget.fragment != null) ...[
            const SizedBox(height: 12),
            Text(t('The link carries the key of this one file. Whoever has the whole link can open it, and the server cannot.'), style: small),
          ],
          if ((links == null || busy && live!.isEmpty) && problem == null)
            const Padding(padding: EdgeInsets.only(top: 28), child: LinearProgressIndicator()),
          if (live != null) ...[
            for (final link in live) _link(link),
            if (live.isEmpty && !busy) ...[
              const SizedBox(height: 28),
              Text(t('No link yet: nobody can open it from outside.'), style: context.type.bodyMedium),
              const SizedBox(height: 12),
              FilledButton.icon(
                icon: const Icon(LucideIcons.link, size: 18),
                label: Text(t('Create link')),
                onPressed: () => _change(_create),
              ),
            ],
            if (live.isNotEmpty) ...[
              const SizedBox(height: 12),
              Divider(color: context.kb.line, height: 1),
              const SizedBox(height: 4),
              _Line(
                icon: LucideIcons.plus,
                title: t('Another link'),
                note: t('With its own password and limits. Turning one off leaves the others.'),
                onTap: busy ? null : () => _change(_create),
              ),
            ],
            for (final link in links!.where(_ended)) _link(link),
          ],
        ],
      ]),
    );
  }
}

class _PeoplePage extends StatefulWidget {
  const _PeoplePage(this.api, this.nodes);
  final Api api;
  final List<Node> nodes;
  @override
  State<_PeoplePage> createState() => _PeoplePageState();
}

class _PeoplePageState extends State<_PeoplePage> {
  final typing = TextEditingController();
  List<Map<String, dynamic>>? people; // a folder's members, or a file's links for one account
  Map<String, Set<String>>? invited; // several: who has each, by item
  String? problem;

  bool get several => widget.nodes.length > 1;
  Node get node => widget.nodes.first;
  bool get folder => node.isDir;

  @override
  void initState() {
    super.initState();
    several ? _loadInvited() : _load();
  }

  @override
  void dispose() {
    typing.dispose();
    super.dispose();
  }

  // A selection has separate invitations per item. One request covers even a large selection.
  Future<void> _loadInvited() async {
    try {
      final data = await widget.api.sharedByMe();
      final names = <String, Set<String>>{};
      for (final item in data['items'] ?? const []) {
        if (item['recipient'] case final String name) (names[item['node_id']] ??= {}).add(name);
      }
      for (final folder in data['folders'] ?? const []) {
        for (final member in folder['members']) {
          (names[folder['node']['id']] ??= {}).add(member['username']);
        }
      }
      if (mounted) setState(() => invited = names);
    } on ApiError catch (e) {
      if (mounted) setState(() => problem = e.message);
    }
  }

  Future<void> _load() async {
    try {
      final direct = await widget.api.nodeLinks(node.id);
      final members = folder ? [for (final m in await widget.api.members(node.id)) Map<String, dynamic>.from(m)] : null;
      if (!mounted) return;
      setState(() {
        people = [
          ...?members,
          for (final l in direct)
            if (l['recipient'] != null) {'accountLink': true, 'id': l['id'], 'username': l['recipient'], 'display_name': ''},
        ];
      });
    } on ApiError catch (e) {
      if (mounted) setState(() => problem = e.message);
    }
  }

  // Someone new is in at once, seeing and downloading only (K906): more is given on their row, which
  // says so. A wrong name goes back into the box to be corrected.
  Future<void> _add(String who) async {
    setState(() => problem = null);
    try {
      folder ? await widget.api.addMember(node.id, who, canAdd: false, canChange: false, canDelete: false) : await widget.api.shareWith(node, who);
      await _load();
    } on ApiError catch (e) {
      if (!mounted) return;
      typing.text = who;
      setState(() => problem = e.message);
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
    final member = folder && p['accountLink'] != true;
    await showPanel(context, (c) => StatefulBuilder(builder: (c, set) {
          Future<void> change(({bool add, bool change, bool delete}) next) async {
            final was = r;
            set(() => r = next);
            if (!await guard(c, () => widget.api.addMember(node.id, p['username'], canAdd: next.add, canChange: next.change, canDelete: next.delete))) set(() => r = was);
          }

          Widget line(IconData icon, String label, String? note, bool on, ValueChanged<bool>? flip) =>
              _Line(icon: icon, title: label, note: note, end: Switch(value: on, onChanged: flip));

          return SingleChildScrollView(
            padding: const EdgeInsets.fromLTRB(22, 2, 16, 12),
            child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
              Text(member ? t('What {name} may do', {'name': name}) : name, style: c.type.titleMedium),
              const SizedBox(height: 10),
              if (member) ...[
                line(LucideIcons.eye, t('See and download'), t('Everyone in a folder can'), true, null),
                line(LucideIcons.filePlus2, t('Add files and folders'), t('What they add takes room in your storage, not in theirs.'), r.add, (v) => change((add: v, change: r.change, delete: r.delete))),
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
                    final ok = await guard(c, () => member ? widget.api.removeMember(node.id, p['id']) : widget.api.revokeLink(p['id']));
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
        padding: const EdgeInsets.symmetric(vertical: 8),
        child: Row(children: [
          CircleAvatar(radius: 20, backgroundColor: context.kb.accentSoft, child: Text(name.characters.first.toUpperCase(), style: context.type.titleSmall?.copyWith(color: context.kb.ink))),
          const SizedBox(width: 14),
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
              Text(name, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodyLarge?.copyWith(fontWeight: FontWeight.w500)),
              Text(folder && p['accountLink'] != true ? rightsSentence(add: r.add, change: r.change, delete: r.delete) : t('Can view'), style: context.type.bodySmall),
            ]),
          ),
          Icon(LucideIcons.chevronRight, size: 18, color: context.kb.muted),
        ]),
      ),
    );
  }

  List<Widget> _one(TextStyle? small) => [
    const SizedBox(height: 20),
    Text(folder ? t('People on this server you add find it under Shared with me, and work in it as you allow.') : t('People on this server you add find it under Shared with me, signed in.'), style: small),
    if (folder) ...[
      const SizedBox(height: 8),
      Row(children: [
        Icon(LucideIcons.hardDrive, size: 14, color: context.kb.muted),
        const SizedBox(width: 6),
        Expanded(child: Text(t('What they add takes room in your storage, not in theirs.'), style: small)),
      ]),
    ],
    const SizedBox(height: 14),
    PeoplePicker(api: widget.api, controller: typing, chosen: {for (final p in people ?? const []) p['username'] as String}, onPick: _add),
    _Heading(t('Who has it')),
    if (people == null && problem == null)
      const LinearProgressIndicator()
    else if (people?.isEmpty ?? true)
      Text(t('Nobody else has it yet.'), style: small)
    else ...[
      if (folder)
        Padding(
          padding: const EdgeInsets.only(bottom: 4),
          child: Row(children: [
            Icon(LucideIcons.info, size: 14, color: context.kb.ink),
            const SizedBox(width: 6),
            Expanded(child: Text(t('Tap a name to change what they may do.'), style: small?.copyWith(color: context.kb.ink))),
          ]),
        ),
      for (final p in people!) _who(p),
    ],
  ];

  List<Widget> _many(TextStyle? small) => [
    const SizedBox(height: 20),
    ShareWithPeople(api: widget.api, nodes: widget.nodes, inPage: true),
    _Heading(t('Who has each')),
    if (invited == null && problem == null) const LinearProgressIndicator(),
    for (final n in widget.nodes)
      _Line(
        icon: n.isDir ? LucideIcons.folder : LucideIcons.file,
        title: n.name,
        note: invited?[n.id]?.join(', ') ?? (invited == null ? null : t('Nobody else has it yet.')),
        end: Icon(LucideIcons.chevronRight, size: 18, color: context.kb.muted),
        onTap: () async {
          await peoplePage(context, widget.api, [n]);
          if (mounted) await _loadInvited();
        },
      ),
  ];

  @override
  Widget build(BuildContext context) {
    final small = context.type.bodySmall;
    return Scaffold(
      appBar: AppBar(
        leading: const CloseButton(),
        title: Text(t('Share with people')),
        actions: [TextButton(onPressed: () => Navigator.pop(context), child: Text(t('Done')))],
      ),
      body: _Body(problem: problem, children: [
        _Subject(widget.api, widget.nodes),
        ...several ? _many(small) : _one(small),
      ]),
    );
  }
}
