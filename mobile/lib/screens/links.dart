import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../api.dart';
import '../i18n.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'actions.dart' show linkReady;
import 'people_filter.dart';
import 'share_sheet.dart' show shareSheet;
import 'albums.dart' show AlbumScreen;
import 'shell.dart' show App, guard, say, Notice;

/// The links this account has given out (K602): what each opens, and, per link, its name, what it
/// allows, its password and how long it lives. The web has the same in Shared links.
class LinksScreen extends StatefulWidget {
  const LinksScreen({super.key, required this.api});
  final Api api;
  @override
  State<LinksScreen> createState() => _LinksScreenState();
}

class _LinksScreenState extends State<LinksScreen> {
  List<Map<String, dynamic>>? links;
  String query = ''; // the Links tab's search, by the link's name or what it shows (K1203)
  List<Map<String, dynamic>> folders = []; // mine, with people in them (K715)
  List<Map<String, dynamic>> albums = []; // my albums others see (the owner, 2026-12-12)

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    final ok = await guard(context, () async {
      final got = await widget.api.allLinks();
      var mine = <String, dynamic>{};
      try {
        mine = await widget.api.sharedByMe();
      } on ApiError {
        // A server from before: the People tab stays empty.
      }
      if (mounted) {
        setState(() {
          links = got;
          folders = [for (final f in (mine['folders'] as List?) ?? const []) Map<String, dynamic>.from(f)];
          albums = [for (final a in (mine['albums'] as List?) ?? const []) Map<String, dynamic>.from(a)];
        });
      }
    });
    if (!ok && mounted && links == null) setState(() => links = []);
  }

  // A link to a vault file carries its key after the #, which is not here: it can only be turned off.
  static bool _sealed(Map<String, dynamic> l) => (l['node']?['name'] as String? ?? '').endsWith('.kbv');


  // Two tabs (K715): links anyone with them can use, and what is shared with people on this server.
  @override
  Widget build(BuildContext context) {
    final open = [for (final l in links ?? const <Map<String, dynamic>>[]) if (l['recipient'] == null) l];
    final forPeople = [for (final l in links ?? const <Map<String, dynamic>>[]) if (l['recipient'] != null) l];
    return DefaultTabController(
      length: 2,
      animationDuration: const Duration(milliseconds: 180),
      child: Scaffold(
        appBar: AppBar(
          leading: IconButton(icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.pop(context)),
          titleSpacing: 0,
          title: Text(t('Shared links')),
          bottom: TabBar(tabs: [Tab(text: t('Links')), Tab(text: t('People'))]),
        ),
        body: links == null
            ? const Center(child: CircularProgressIndicator())
            : TabBarView(physics: const QuickPages(), children: [_links(open), _people(forPeople)]),
      ),
    );
  }

  // What a row shows on its left: the picture of what is shared, as in the lists (K812); a vault file, one in
  // the trash, or a link for several, an icon that says so.
  Widget _picture(Map<String, dynamic>? node, {int several = 0}) {
    // The app's own pictures, not icons in frames of their own (K1016).
    Widget box(IconData icon) => SizedBox(width: 44, height: 44, child: Icon(icon, size: 26, color: context.kb.icon));
    if (several > 1) return box(LucideIcons.layers);
    if (node == null) return box(LucideIcons.fileQuestion);
    if ((node['name'] as String? ?? '').endsWith('.kbv')) return box(LucideIcons.lock);
    try {
      return Preview(api: widget.api, node: Node.fromJson(node), size: 44);
    } on Object {
      return box(node['kind'] == 'dir' ? LucideIcons.folder : LucideIcons.file); // a node from an older server, in part
    }
  }

  Widget _row({Key? key, required Widget picture, required String title, String? subtitle, Widget? below, VoidCallback? onTap, Widget? trailing}) => InkWell(
        key: key,
        onTap: onTap,
        child: Padding(
          padding: const EdgeInsets.fromLTRB(Gap.screen, 8, 8, 8),
          child: Row(children: [
            picture,
            const SizedBox(width: 14),
            Expanded(
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                Text(title, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodyLarge?.copyWith(fontWeight: FontWeight.w500)),
                if (subtitle != null) Text(subtitle, maxLines: 2, overflow: TextOverflow.ellipsis, style: context.type.bodySmall),
                if (below != null) Padding(padding: const EdgeInsets.only(top: 2), child: below),
              ]),
            ),
            ?trailing,
          ]),
        ),
      );

  // By person (K812), as the owner's D5 (K1016): people along the top, a tap shows one's things; what
  // each may do as icons. A tap on a thing opens its Share, where that changes.
  Widget _people(List<Map<String, dynamic>> forPeople) {
    final names = <String, String>{};
    final things = <SharedThing>[];
    DateTime? when(Object? ms) => ms is int ? DateTime.fromMillisecondsSinceEpoch(ms) : null;
    void add(String username, String? display, Map<String, dynamic>? node, RightsLine Function(String? person) rights) {
      final name = (display?.isNotEmpty ?? false) ? display! : username;
      names.putIfAbsent(username, () => name);
      things.add(SharedThing(
        person: username,
        text: node?['name'] as String? ?? '',
        build: (c, withPerson) => _row(
          picture: _picture(node),
          title: node?['name'] ?? t('In the trash'),
          below: rights(withPerson ? names[username] : null),
          onTap: node == null
              ? null
              : () async {
                  await shareSheet(context, widget.api, Node.fromJson(node));
                  await _load();
                },
        ),
      ));
    }

    for (final f in folders) {
      for (final m in f['members'] as List) {
        add(m['username'], m['display_name'], Map<String, dynamic>.from(f['node']),
            (p) => RightsLine(person: p, add: m['can_add'] != false, change: m['can_change'] != false, delete: m['can_delete'] ?? m['can_change'] ?? true));
      }
    }
    // An album: its cover, its name, and what each may do there; a tap opens the album, where it is shared.
    for (final a in albums) {
      final album = ServerAlbum.fromJson(Map<String, dynamic>.from(a['album']));
      for (final m in a['members'] as List) {
        final username = m['username'] as String, display = m['display_name'] as String?;
        names.putIfAbsent(username, () => (display?.isNotEmpty ?? false) ? display! : username);
        things.add(SharedThing(
          person: username,
          text: album.name,
          build: (c, withPerson) => _row(
            key: ValueKey('shared-album-${album.id}'),
            picture: SizedBox(
              width: 44,
              height: 44,
              child: ClipRRect(
                borderRadius: BorderRadius.circular(8),
                child: album.coverId == null
                    ? Icon(LucideIcons.images, size: 26, color: c.kb.icon)
                    : Image(image: NetworkImage(album.coverUrl(widget.api), headers: widget.api.auth), fit: BoxFit.cover, errorBuilder: (_, _, _) => Icon(LucideIcons.images, size: 26, color: c.kb.icon)),
              ),
            ),
            title: album.name,
            below: RightsLine(person: withPerson ? names[username] : null, add: m['can_add'] == true),
            onTap: App.current == null
                ? null
                : () async {
                    await Navigator.push(context, MaterialPageRoute(builder: (_) => AlbumScreen(app: App.current!, album: album)));
                    await _load();
                  },
          ),
        ));
      }
    }
    for (final l in forPeople) {
      add(l['recipient'], null, l['node'] == null ? null : Map<String, dynamic>.from(l['node']),
          (p) => RightsLine(person: p, download: l['allow_download'] != false, password: l['has_password'] == true, ends: when(l['expires_at'])));
    }
    if (things.isEmpty) {
      return Empty(icon: LucideIcons.users, title: t('Nothing shared with people'), body: t('A file\'s or a folder\'s Share adds people on this server, with what each may do.'));
    }
    final people = [for (final e in names.entries) (key: e.key, name: e.value)]..sort((a, b) => a.name.toLowerCase().compareTo(b.name.toLowerCase()));
    return PeopleFilter(onRefresh: _load, people: people, things: things);
  }

  Widget _links(List<Map<String, dynamic>> open) => open.isEmpty
      ? Empty(icon: LucideIcons.link, title: t('No shared links'), body: t('A file\'s or a folder\'s Share link makes one, with a password and days if you like.'))
      : Column(children: [
          ListSearchField(onChanged: (v) => setState(() => query = v), hint: t('Search links or files')),
          Expanded(
            child: RefreshIndicator(
              onRefresh: _load,
              child: ListView(padding: const EdgeInsets.only(top: 4, bottom: 120), children: [
                if (query.isNotEmpty && !open.any(_found)) Padding(padding: const EdgeInsets.all(32), child: Center(child: Text(t('Nothing found'), style: context.type.bodyMedium?.copyWith(color: context.kb.muted)))),
                for (final l in open.where(_found))
              () {
                final several = (l['items'] as List?)?.length ?? 0;
                return _row(
                  picture: _picture(l['node'], several: several),
                  title: [
                    if ((l['name'] as String?)?.isNotEmpty ?? false) l['name'],
                    several > 1 ? t('{n} items', {'n': several}) : _sealed(l) ? t('A file in the vault') : (l['node']?['name'] ?? t('In the trash')),
                  ].join(' · '),
                  below: RightsLine(download: l['allow_download'] != false, add: l['allow_upload'] == true, password: l['has_password'] == true, ends: l['expires_at'] is int ? DateTime.fromMillisecondsSinceEpoch(l['expires_at']) : null),
                  onTap: () => _edit(l),
                );
              }(),
              ]),
            ),
          ),
        ]);

  bool _found(Map<String, dynamic> l) => matches(query, [l['name'] as String? ?? '', l['node']?['name'] as String? ?? '']);

  String _url(Map<String, dynamic> l) {
    final String url = l['url'] ?? '';
    return url.startsWith('/') ? '${widget.api.base}$url' : url;
  }

  Future<void> _edit(Map<String, dynamic> l) async {
    final sealed = _sealed(l), folder = l['node']?['kind'] == 'dir';
    final name = TextEditingController(text: l['name'] ?? ''), password = TextEditingController();
    var view = l['allow_download'] == true, add = l['allow_upload'] == true, removePassword = false;
    final was = l['expires_at'] == null ? null : DateTime.fromMillisecondsSinceEpoch(l['expires_at']);
    DateTime? ends = was; // as it is, until changed (K717)
    final changed = await showPanel<bool>(context, (c) => StatefulBuilder(builder: (c, set) {
          // A whole row turns it, as in the app's settings (a ListTile here would hide its own ink).
          Widget toggle(String label, bool value, void Function(bool) change) => GestureDetector(
                behavior: HitTestBehavior.opaque,
                onTap: () => set(() => change(!value)),
                child: Row(children: [Expanded(child: Text(label, style: c.type.bodyLarge)), Switch(value: value, onChanged: (v) => set(() => change(v)))]),
              );
          return Padding(
            padding: const EdgeInsets.fromLTRB(20, 4, 20, 16), // showPanel keeps it above the keyboard (K803)
            child: SingleChildScrollView(
              child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
                Text(sealed ? t('A file in the vault') : (l['node']?['name'] ?? t('In the trash')), maxLines: 2, overflow: TextOverflow.ellipsis, style: c.type.titleMedium),
                const SizedBox(height: 12),
                if (!sealed) ...[
                  TextField(controller: name, maxLength: 120, decoration: InputDecoration(labelText: t('Name'), helperText: t('Only you see it.'))),
                  if (l['recipient'] == null) toggle(t('People can view and download'), view, (v) => view = v),
                  if (folder && l['recipient'] == null) toggle(t('People can add files'), add, (v) => add = v),
                  const SizedBox(height: 8),
                  Text(t('Expires'), style: c.type.labelLarge),
                  const SizedBox(height: 6),
                  EndsPicker(value: ends, onChange: (v) => set(() => ends = v)),
                  const SizedBox(height: 12),
                  // For one person there is none to set: they sign in. One from before can be taken away.
                  if (l['recipient'] == null) TextField(controller: password, obscureText: true, enabled: !removePassword, decoration: InputDecoration(labelText: t('New password'), helperText: l['has_password'] == true ? t('Leave empty to keep it') : t('None'))),
                  if (l['has_password'] == true) toggle(t('Remove the password'), removePassword, (v) => removePassword = v),
                  const SizedBox(height: 12),
                  FilledButton(
                    onPressed: () async {
                      final change = <String, dynamic>{
                        if (name.text.trim() != (l['name'] ?? '')) 'name': name.text,
                        if (view != (l['allow_download'] == true)) 'allow_download': view,
                        if (add != (l['allow_upload'] == true)) 'allow_upload': add,
                        if (ends != was) 'expires_at': ends?.millisecondsSinceEpoch,
                        if (removePassword) 'password': '' else if (password.text.isNotEmpty) 'password': password.text,
                      };
                      if (change.isEmpty) return Navigator.pop(c, false);
                      if (await guard(c, () => widget.api.updateLink(l['id'], change)) && c.mounted) Navigator.pop(c, true);
                    },
                    child: Text(t('Save')),
                  ),
                  const SizedBox(height: 8),
                  OutlinedButton.icon(
                    icon: const Icon(LucideIcons.copy, size: 18),
                    label: Text(t('Copy link')),
                    // The address to give, home or remote, then Copy (which says it copied) or Share (K804).
                    onPressed: () => linkReady(c, _url(l), made: false),
                  ),
                ],
                const SizedBox(height: 8),
                TextButton.icon(
                  style: TextButton.styleFrom(foregroundColor: c.kb.danger),
                  icon: const Icon(LucideIcons.trash2, size: 18),
                  label: Text(t('Turn off this link')),
                  onPressed: () async {
                    final sure = await askSure(c, title: t('Turn off this link?'), body: t('People who have it will no longer be able to open it. This cannot be undone; you can make a new link later.'), confirm: t('Turn off'), danger: true);
                    if (sure && c.mounted && await guard(c, () => widget.api.revokeLink(l['id'])) && c.mounted) Navigator.pop(c, true);
                  },
                ),
              ]),
            ),
          );
        }));
    // After the panel has gone: it still builds while it slides away.
    WidgetsBinding.instance.addPostFrameCallback((_) => Future.delayed(const Duration(milliseconds: 400), () {
          name.dispose();
          password.dispose();
        }));
    if (changed == true) {
      if (mounted) say(context, t('Link changed. Its address stays the same.'), kind: Notice.success);
      await _load();
    }
  }
}
