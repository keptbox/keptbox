import 'dart:async';

import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../api.dart';
import '../i18n.dart';
import '../phone_delete.dart';
import '../transfers.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'photos.dart';
import 'shell.dart';
import 'viewer.dart';

/// The lists of photos to clean up (ADR 0068), on Clean up: how many each has. Nothing without a server that has them.
class CleanPhotosRows extends StatefulWidget {
  const CleanPhotosRows({super.key, required this.app});
  final App app;
  @override
  State<CleanPhotosRows> createState() => _CleanPhotosRowsState();
}

class _CleanPhotosRowsState extends State<CleanPhotosRows> {
  CleanTotals? found;

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    try {
      final now = await widget.app.api.cleanPhotos();
      if (mounted) setState(() => found = now);
    } on Exception {
      // The rest of the page says what is wrong.
    }
  }

  Future<void> _open(Widget page) async {
    await Navigator.push(context, MaterialPageRoute<void>(builder: (_) => page));
    await _load();
  }

  Widget _list(String kind, String title, String empty) {
    final api = widget.app.api;
    return PhotosScreen(
      app: widget.app,
      source: PhotoSource(
        title: title,
        zoomKey: 'clean-columns',
        empty: empty,
        emptyTitle: t('Nothing found'),
        load: (onPart) async {
          final all = <Node>[];
          for (var more = true; more;) {
            final part = await api.cleanList(kind, offset: all.length, limit: all.isEmpty ? 100 : 500);
            all.addAll(part.items);
            more = part.more && part.items.isNotEmpty;
            if (more) onPart?.call(_newest(all));
          }
          return _newest(all);
        },
        actions: (context, chosen, done) => [
          if (chosen.isNotEmpty) IconButton(key: const ValueKey('clean-keep'), tooltip: t('Keep'), icon: const Icon(LucideIcons.check), onPressed: () => keepPhotos(context, api, chosen, done)),
        ],
      ),
    );
  }

  static List<Node> _newest(List<Node> all) => [...all]..sort((a, b) => b.when.compareTo(a.when));

  @override
  Widget build(BuildContext context) {
    final f = found;
    if (f == null) return const SizedBox.shrink();
    String count(String text, CleanTotal of) => of.count == 0 ? t('Nothing found') : t(text, {'n': formatCount(of.count), 'size': formatSize(of.bytes)});
    final nothingYet = f.waiting == 0 ? t('What the server finds here later shows up by itself.') : t('{n} photos are still to be looked at. This goes on by itself.', {'n': formatCount(f.waiting)});
    return Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
      Padding(padding: const EdgeInsets.fromLTRB(Gap.screen, 20, Gap.screen, 8), child: Text(t('Photos to clean up'), style: context.type.titleMedium)),
      Padding(
        padding: const EdgeInsets.symmetric(horizontal: Gap.screen),
        child: RowGroup([
          Row2(key: const ValueKey('clean-similar'), icon: LucideIcons.images, title: t('Similar photos'), subtitle: count('{n} groups · {size} without the best of each', f.similar), onTap: () => _open(SimilarPhotosScreen(app: widget.app, empty: nothingYet))),
          Row2(key: const ValueKey('clean-blurred'), icon: LucideIcons.scanEye, title: t('Blurred photos'), subtitle: count('{n} photos · {size}', f.blurred), onTap: () => _open(_list('blurred', t('Blurred photos'), nothingYet))),
          Row2(key: const ValueKey('clean-screenshots'), icon: LucideIcons.smartphone, title: t('Screenshots'), subtitle: count('{n} photos · {size}', f.screenshots), onTap: () => _open(_list('screenshots', t('Screenshots'), nothingYet))),
        ]),
      ),
      if (f.waiting > 0) Padding(padding: const EdgeInsets.fromLTRB(Gap.screen, 8, Gap.screen, 0), child: Text(nothingYet, style: context.type.bodySmall)),
    ]);
  }
}

// The day and the time on the camera's clock.
String _taken(BuildContext context, DateTime at) {
  final words = MaterialLocalizations.of(context);
  return '${words.formatShortDate(at)}, ${words.formatTimeOfDay(TimeOfDay.fromDateTime(at), alwaysUse24HourFormat: MediaQuery.alwaysUse24HourFormatOf(context))}';
}

/// These stay, and are not offered for cleaning up again.
Future<void> keepPhotos(BuildContext context, Api api, List<Node> nodes, Future<void> Function() done) async {
  if (!await guard(context, () => api.keepPhotos([for (final n in nodes) n.id])) || !context.mounted) return;
  say(context, nodes.length == 1 ? t('It stays, and is not offered again') : t('{n} stay, and are not offered again', {'n': nodes.length}), kind: Notice.success);
  await done();
}

/// Photos taken one after another and nearly the same, a group each, with the best one marked. Nothing is chosen
/// beforehand: a tap opens one, a long press or its circle chooses it.
class SimilarPhotosScreen extends StatefulWidget {
  const SimilarPhotosScreen({super.key, required this.app, required this.empty});
  final App app;
  final String empty; // what is said when there are none
  @override
  State<SimilarPhotosScreen> createState() => _SimilarPhotosScreenState();
}

class _SimilarPhotosScreenState extends State<SimilarPhotosScreen> {
  List<SimilarPhotos>? groups;
  String? error;
  bool more = false;
  int _loads = 0;
  final selected = <String>{};
  Api get api => widget.app.api;

  List<Node> get _all => [for (final g in groups ?? const <SimilarPhotos>[]) ...g.items];
  List<Node> get _chosen => [for (final n in _all) if (selected.contains(n.id)) n];
  static Iterable<String> _rest(SimilarPhotos g) => [for (final n in g.items) if (n.id != g.best && !n.favorite && !g.kept.contains(n.id)) n.id];

  @override
  void initState() {
    super.initState();
    _load();
    Transfers.instance.arrived.addListener(_load); // some went to the trash, or came back with Undo
  }

  @override
  void dispose() {
    Transfers.instance.arrived.removeListener(_load);
    super.dispose();
  }

  // The first ones at once, the rest behind them; what is on the screen stays until the new list is whole.
  Future<void> _load() async {
    final mine = ++_loads, first = groups == null, got = <SimilarPhotos>[];
    try {
      for (var at = 0, going = true; going;) {
        final limit = at == 0 ? 30 : 500, part = await api.similarPhotos(offset: at, limit: limit);
        if (!mounted || mine != _loads) return;
        got.addAll(part.groups);
        at += limit;
        going = part.more;
        if (!first && going) continue;
        setState(() {
          groups = [...got];
          more = going;
          error = null;
          selected.retainAll({for (final n in _all) n.id});
        });
      }
    } on ApiError catch (e) {
      if (mounted && mine == _loads) {
        setState(() {
          error = e.message;
          more = false;
        });
      }
    }
  }

  void _leave(Set<String> ids) => setState(() {
        groups = [
          for (final g in groups ?? const <SimilarPhotos>[])
            if (g.items.where((n) => !ids.contains(n.id)).length > 1) SimilarPhotos(g.best, [for (final n in g.items) if (!ids.contains(n.id)) n], g.kept),
        ];
        selected.removeAll(ids);
      });

  Future<void> _trash() async {
    final nodes = _chosen, before = groups, had = {...selected};
    _loads++; // a list on its way still has them
    _leave({for (final n in nodes) n.id});
    final how = await beforeDelete(context, nodes, api: api);
    if (!mounted) return;
    if (how == null) {
      setState(() {
        groups = before;
        selected.addAll(had);
      });
      return;
    }
    TrashResult? r;
    if (await guard(context, () async => r = await trashAll(api, nodes)) && mounted) {
      await afterDelete(context, how, r!.trashed);
      if (mounted) saidTrashed(context, api, [for (final n in nodes) if (r!.trashed.contains(n.id)) n], refused: r!.refused);
      return;
    }
    if (mounted) await _load();
  }

  Future<void> _keep(List<Node> nodes) => keepPhotos(context, api, nodes, () async {
        if (!mounted) return;
        _leave({for (final n in nodes) n.id});
        await _load();
      });

  void _toggle(Iterable<String> ids, {bool? on}) => setState(() => (on ?? !ids.every(selected.contains)) ? selected.addAll(ids) : selected.removeAll(ids));

  PreferredSizeWidget _bar() => selected.isEmpty
      ? AppBar(
          leading: IconButton(tooltip: t('Back'), icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.pop(context)),
          titleSpacing: 0,
          title: Text(t('Similar photos')),
          actions: [
            if (groups?.isNotEmpty ?? false)
              TextButton(key: const ValueKey('similar-all'), onPressed: () => _toggle([for (final g in groups!) ..._rest(g)], on: true), child: Text(t('Select all but the best'))),
          ],
        )
      : AppBar(
          backgroundColor: context.kb.accentSoft,
          leading: IconButton(tooltip: t('Clear selection'), icon: const Icon(LucideIcons.x), onPressed: () => setState(selected.clear)),
          titleSpacing: 0,
          title: Text('${t('{n} selected', {'n': selected.length})} · ${formatSize(_chosen.fold(0, (sum, n) => sum + n.size))}', maxLines: 1, overflow: TextOverflow.ellipsis),
          actions: [
            IconButton(key: const ValueKey('clean-keep'), tooltip: t('Keep'), icon: const Icon(LucideIcons.check), onPressed: () => _keep(_chosen)),
            IconButton(key: const ValueKey('clean-trash'), tooltip: t('Move to trash'), icon: Icon(LucideIcons.trash2, color: context.kb.danger), onPressed: _trash),
          ],
        );

  Widget _group(SimilarPhotos g) => Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
        Container(
          width: double.infinity,
          padding: const EdgeInsets.fromLTRB(Gap.screen, 10, 6, 2),
          child: Wrap(alignment: WrapAlignment.spaceBetween, crossAxisAlignment: WrapCrossAlignment.center, children: [
            Text('${_taken(context, g.items.first.when)} · ${t('{n} photos', {'n': g.items.length})}', style: context.type.bodySmall),
            Wrap(children: [
              TextButton(onPressed: () => _keep(g.items), child: Text(t('Keep all'))),
              TextButton(onPressed: () => _toggle(_rest(g)), child: Text(t('All but the best'))),
            ]),
          ]),
        ),
        GridView.count(
          crossAxisCount: 3,
          mainAxisSpacing: 2,
          crossAxisSpacing: 2,
          shrinkWrap: true,
          padding: EdgeInsets.zero,
          physics: const NeverScrollableScrollPhysics(),
          children: [for (final n in g.items) _tile(g, n)],
        ),
      ]);

  Widget _tile(SimilarPhotos g, Node n) {
    final on = selected.contains(n.id);
    return Semantics(
      selected: on,
      label: n.name,
      child: GestureDetector(
        key: ValueKey('similar-${n.id}'),
        behavior: HitTestBehavior.opaque,
        onTap: () => selected.isEmpty ? unawaited(openFile(context, api, g.items, n)) : _toggle([n.id]),
        onLongPress: () => _toggle([n.id]),
        child: Stack(fit: StackFit.expand, children: [
          AnimatedPadding(duration: const Duration(milliseconds: 120), padding: EdgeInsets.all(on ? 10 : 0), child: Preview(api: api, node: n, fill: true, radius: on ? 8 : 0)),
          PositionedDirectional(
            top: 0,
            end: 0,
            child: IconButton(
              tooltip: t('Select {name}', {'name': n.name}),
              icon: Icon(on ? LucideIcons.circleCheckBig : LucideIcons.circle, size: 22, color: on ? context.kb.accent : Colors.white, shadows: on ? null : const [Shadow(blurRadius: 4)]),
              onPressed: () => _toggle([n.id]),
            ),
          ),
          if (n.id == g.best)
            PositionedDirectional(
              start: 6,
              bottom: 6,
              child: Container(
                padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 3),
                decoration: BoxDecoration(color: Colors.black.withValues(alpha: .6), borderRadius: BorderRadius.circular(20)),
                child: Row(mainAxisSize: MainAxisSize.min, children: [
                  Icon(n.favorite ? LucideIcons.heart : LucideIcons.sparkles, size: 12, color: Colors.white),
                  const SizedBox(width: 4),
                  Text(t('Best'), style: context.type.labelSmall?.copyWith(color: Colors.white)),
                ]),
              ),
            ),
        ]),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final list = groups;
    return PopScope(
      canPop: selected.isEmpty,
      onPopInvokedWithResult: (popped, _) {
        if (!popped) setState(selected.clear);
      },
      child: Scaffold(
        appBar: _bar(),
        body: list == null
            ? Center(child: error == null ? const CircularProgressIndicator() : Text(error!))
            : RefreshIndicator(
                onRefresh: _load,
                child: list.isEmpty
                    ? ListView(children: [Empty(icon: LucideIcons.images, title: t('Nothing found'), body: widget.empty)])
                    : ListView.builder(
                        padding: EdgeInsets.only(bottom: navRoom(context) + 24),
                        itemCount: list.length + (more ? 2 : 1),
                        itemBuilder: (context, i) => i == 0
                            ? Padding(padding: const EdgeInsets.fromLTRB(Gap.screen, 4, Gap.screen, 4), child: Text(t('Taken one after another and nearly the same. The sharpest is marked; you choose what goes.'), style: context.type.bodySmall))
                            : i > list.length
                                ? const Padding(padding: EdgeInsets.all(20), child: Center(child: SizedBox.square(dimension: 20, child: CircularProgressIndicator(strokeWidth: 2))))
                                : _group(list[i - 1]),
                      ),
              ),
      ),
    );
  }
}
