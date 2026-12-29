import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../api.dart';
import '../i18n.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'people_filter.dart';
import 'share_sheet.dart' show oneLinkPage, peoplePage;
import 'albums.dart' show AlbumCover, AlbumScreen;
import 'files.dart' show ThereAgain, notLoaded;
import 'song_albums.dart';
import 'shell.dart' show App, guard;

/// The links this account has given out (K602): what each opens, and, per link, its name, what it
/// allows, its password and how long it lives. The web has the same in Shared links.
class LinksScreen extends StatefulWidget {
  const LinksScreen({super.key, required this.api});
  final Api api;
  @override
  State<LinksScreen> createState() => _LinksScreenState();
}

class _LinksScreenState extends State<LinksScreen> with ThereAgain {
  List<Map<String, dynamic>>? links;
  String query = ''; // the Links tab's search, by the link's name or what it shows (K1203)
  List<Map<String, dynamic>> folders = []; // mine, with people in them (K715)
  List<Map<String, dynamic>> albums = []; // my albums others see (the owner, 2026-12-12)

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  Future<void> loadAgain() => _load();

  Future<void> _load() async {
    try {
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
          failed = null;
        });
      }
    } on Exception catch (e) {
      if (!mounted) return;
      if (links == null) return setState(() => failed = e);
      await guard(context, () async => throw e); // what is shown stays, and it is said why it is not the newest
    }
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
            ? (failed == null ? const Center(child: CircularProgressIndicator()) : notLoaded(failed!, LucideIcons.link, _load))
            : TabBarView(physics: const QuickPages(), children: [_links(open), _people(forPeople)]),
      ),
    );
  }

  // What a row shows on its left: the picture of what is shared, as in the lists (K812); a vault file, one in
  // the trash, or a link for several, an icon that says so.
  Widget _picture(Map<String, dynamic>? node, {int several = 0, double size = 44}) {
    // The app's own pictures, not icons in frames of their own (K1016).
    Widget box(IconData icon) => SizedBox(width: size, height: size, child: Icon(icon, size: 26, color: context.kb.icon));
    if (several > 1) return box(LucideIcons.layers);
    if (node == null) return box(LucideIcons.fileQuestion);
    if ((node['name'] as String? ?? '').endsWith('.kbv')) return box(LucideIcons.lock);
    try {
      return Preview(api: widget.api, node: Node.fromJson(node), size: size);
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
  // each may do as icons. A tap on a thing opens its People page, where that changes.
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
                  await peoplePage(context, widget.api, [Node.fromJson(node)]);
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
              child: AlbumCover.server(api: widget.api, album: album, radius: 8, emptySize: 26, size: 256),
            ),
            title: album.name,
            below: RightsLine(person: withPerson ? names[username] : null, add: m['can_add'] == true),
            onTap: App.current == null
                ? null
                : () async {
                    await Navigator.push(context, MaterialPageRoute(builder: (_) => album.music ? SongAlbumScreen(app: App.current!, album: album) : AlbumScreen(app: App.current!, album: album)));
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

  // The page that Share opens, with this link alone (the owner, 2026-12-26: one place for a link's settings).
  Future<void> _edit(Map<String, dynamic> l) async {
    final several = (l['items'] as List?)?.length ?? 0, sealed = _sealed(l);
    await oneLinkPage(context, widget.api, l,
      title: several > 1 ? t('{n} items', {'n': several}) : sealed ? t('A file in the vault') : (l['node']?['name'] ?? t('In the trash')),
      picture: _picture(l['node'], several: several, size: 56),
      folder: several < 2 && l['node']?['kind'] == 'dir', sealed: sealed);
    if (mounted) await _load();
  }
}
