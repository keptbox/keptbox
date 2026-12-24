import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../api.dart';
import '../audio.dart';
import '../i18n.dart';
import '../phone_delete.dart';
import '../songs.dart';
import '../ui/theme.dart';
import 'actions.dart';
import 'albums.dart' show addToAlbum;
import 'shell.dart';
import 'viewer.dart' show queueSongs;

/// The songs chosen on a page, in the order they were chosen (the owner, 2026-12-24: held down, a song is chosen as a
/// file is anywhere, and its three dots have the menu).
class SongSelection extends ChangeNotifier {
  SongSelection({this.picking = false});
  final bool picking; // the page is there to choose songs: a tap chooses from the start
  final _chosen = <String, Node>{};

  bool get on => picking || _chosen.isNotEmpty;
  int get length => _chosen.length;
  List<Node> get songs => [..._chosen.values];
  bool has(Node s) => _chosen.containsKey(s.id);

  void hold(Node s) {
    if (has(s)) return;
    HapticFeedback.selectionClick();
    _chosen[s.id] = s;
    notifyListeners();
  }

  void toggle(Node s) {
    if (_chosen.remove(s.id) == null) _chosen[s.id] = s;
    notifyListeners();
  }

  void all(List<Node> songs) {
    for (final s in songs) {
      _chosen[s.id] = s;
    }
    notifyListeners();
  }

  void clear() {
    if (_chosen.isEmpty) return;
    _chosen.clear();
    notifyListeners();
  }
}

/// Back takes the choice away first, and the bar above says how many and what can be done with them, as Photos' does.
class SelectingSongs extends StatelessWidget {
  const SelectingSongs({super.key, required this.app, required this.selection, required this.all, required this.bar, required this.body, this.remove, this.under = false});
  final bool under; // the page goes on under its bar
  final App app;
  final SongSelection selection;
  final List<Node> Function() all; // what there is to choose on the page
  final PreferredSizeWidget bar; // while nothing is chosen
  final Widget body;

  /// Out of the album whose page it is, in the place of the trash.
  final Future<void> Function(List<Node>)? remove;

  @override
  Widget build(BuildContext context) => ListenableBuilder(
        listenable: selection,
        builder: (context, _) => PopScope(
          canPop: selection.length == 0,
          onPopInvokedWithResult: (popped, _) => popped ? null : selection.clear(),
          child: Scaffold(extendBodyBehindAppBar: under, appBar: selection.length == 0 ? bar : _chosenBar(context), body: body),
        ),
      );

  PreferredSizeWidget _chosenBar(BuildContext context) {
    final songs = selection.songs, api = app.api, shown = all(), mine = songs.every((s) => s.album == null);
    Widget act(String key, IconData icon, String tip, VoidCallback tap, {Color? color}) => IconButton(key: ValueKey(key), tooltip: tip, icon: Icon(icon, color: color), onPressed: tap);
    return AppBar(
      backgroundColor: context.kb.accentSoft,
      leading: IconButton(tooltip: t('Clear selection'), icon: const Icon(LucideIcons.x), onPressed: selection.clear),
      titleSpacing: 0,
      title: Text(t('{n} selected', {'n': songs.length}), maxLines: 1, overflow: TextOverflow.ellipsis),
      actions: [
        if (songs.length < shown.length) act('songs-all', LucideIcons.checkCheck, t('Select all'), () => selection.all(shown)),
        act('songs-next', LucideIcons.listStart, t('Play next'), () {
          selection.clear();
          queueSongs(context, api, songs, next: true);
        }),
        if (mine)
          act('songs-album', LucideIcons.listPlus, t('Add to album'), () async {
            await addToAlbum(context, app, songs);
            selection.clear();
          }),
        if (remove case final remove?)
          act('songs-remove', LucideIcons.listX, t('Remove from album'), () {
            selection.clear();
            remove(songs);
          })
        else if (mine)
          act('songs-trash', LucideIcons.trash2, t('Move to trash'), () => _trash(context, songs), color: context.kb.danger),
        if (mine)
          act('songs-more', LucideIcons.ellipsisVertical, t('More actions'), () {
            selectionActions(context, app, songs, app.me.rootId, () async {
              selection.clear();
              await SongLibrary.instance.load(api);
            }, onBar: const {'album'});
          }),
      ],
    );
  }

  Future<void> _trash(BuildContext context, List<Node> songs) async {
    final api = app.api, library = SongLibrary.instance;
    // No question first: the notice has Undo (K1737). Only when some are also on this phone, how far (K1765).
    final how = await beforeDelete(context, songs, api: api);
    if (how == null || !context.mounted) return;
    selection.clear();
    library.without({for (final s in songs) s.id}); // gone from the list at once; what the server does not take comes back
    late final TrashResult r;
    if (await guard(context, () async => r = await trashAll(api, songs)) && context.mounted) {
      final music = Music.instance;
      for (final id in r.trashed) {
        await music.remove(music.queue.indexWhere((s) => s.id == id));
      }
      final phone = context.mounted ? await afterDelete(context, how, r.trashed) : null;
      if (context.mounted) saidTrashed(context, api, [for (final s in songs) if (r.trashed.contains(s.id)) s], refused: r.refused, phone: phone);
      if (r.refused.isEmpty) return;
    }
    await library.load(api);
  }
}
