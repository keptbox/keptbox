import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../api.dart';
import '../camera_backup.dart' show Album;
import '../i18n.dart';
import '../names.dart';
import '../phone.dart';
import '../photo_layout.dart';
import '../shared_place.dart';
import '../transfers.dart' show Transfers;
import '../ui/theme.dart';
import '../ui/widgets.dart';
import '../works.dart';
import 'folder_picker.dart' show pickFolderAt;
import 'shell.dart';

// Where the phone's photos lie on the server (ADR 0107), chosen in one place for all albums: the main folder, what is in
// it, and above both a picture of how that looks. What is on the server from before follows only when one says so.

/// The folder a phone that backs up for the first time puts its photos into.
PhotoLayout firstLayout() => PhotoLayout(main: serverName(t('Photos')));

/// The albums whose photos may be on the server: those chosen now, and those that had a folder.
List<Album> _sentOnes(List<Album> albums, Set<String>? chosen, Map<String, String> places) =>
    [for (final a in albums) if (chosen == null || chosen.contains(a.id) || places.containsKey(a.id)) a];

/// How it is now, as the phone has it written down.
Future<Laid> readLaid(RealPhone phone, List<Album> albums) async => laidNow(await loadLayout(), await phone.albumDestinations(), _sentOnes(albums, await phone.chosenAlbums(), await phone.albumDestinations()));

/// Writes [next] down, and asks whether what is on the server from before is to lie so too.
Future<void> useLayout(BuildContext context, App app, RealPhone phone, List<Album> albums, Laid now, Laid next) async {
  await changeLayout(now, next, _sentOnes(albums, await phone.chosenAlbums(), await phone.albumDestinations()), saveOwn: phone.saveAlbumDestinations);
  if (!context.mounted) return;
  (Map<String, dynamic>, ArrangePlan)? found;
  final asked = await guard(context, () async => found = await fromBefore(app, phone, albums));
  if (!context.mounted || !asked) return;
  if (found case (final how, final plan) when plan.files > 0) return askToArrange(context, app, next.layout, how, plan);
  final stay = found?.$2.unknown ?? 0;
  say(context, [t('New photos go there from now on.'), if (stay > 0) _stay(stay)].join('\n'), kind: Notice.success, long: stay > 0);
}

String _lie(int n) => n == 1 ? t('1 photo on your server still lies in the old folder.') : t('{photos} on your server still lie in the old folders.', {'photos': _photos(n)});

String _stay(int n) => n == 1 ? t('1 photo stays where it is: nothing says which album it is from.') : t('{photos} stay where they are: nothing says which album they are from.', {'photos': _photos(n)});

/// What of the photos from before lies elsewhere than it would now or cannot be placed, and how to ask for that to change.
/// Null: nothing, or the server is from before it could do that.
Future<(Map<String, dynamic>, ArrangePlan)?> fromBefore(App app, RealPhone phone, List<Album> albums) async {
  if ((await placesBefore()).isEmpty && (await loadLayout()).main == null) return null;
  final api = app.api, laid = await readLaid(phone, albums);
  var how = await arrangement(api, app.me.rootId, laid, albums, await phone.placeIds());
  var plan = how == null ? null : await api.planArrange(how);
  if (how == null || plan == null) return null;
  if (plan.unsaid case final unsaid?) {
    final own = await apart(api, app.me.rootId, laid, albums), noted = unsaid > 0 ? await sayAlbums(api, albums) : 0;
    if (own.isNotEmpty) how = {...how, 'apart': own};
    if (noted > 0 || own.isNotEmpty) plan = await api.planArrange(how) ?? plan;
  }
  if (plan.files > 0 || plan.unknown > 0) return (how, plan);
  await forgetPlacesBefore();
  return null;
}

String _photos(int n) => n == 1 ? t('1 photo') : t('{n} photos and videos', {'n': formatCount(n)});

Future<void> askToArrange(BuildContext context, App app, PhotoLayout layout, Map<String, dynamic> how, ArrangePlan plan) async {
  final yes = await showPanel<bool>(context, (c) {
    final main = [for (final f in how['from'] as List) if (f['own'] != true) f['into']].firstOrNull;
    final then = [for (final f in plan.then) if (f.into == main) (path: f.path, files: f.files, stay: f.stay, now: f.now)];
    final drawn = then.any((f) => f.files > 0); // not from a server that does not say how it will look, nor when all go elsewhere
    final example = drawn ? null : plan.examples.firstOrNull;
    Widget line(IconData icon, String path, Color color) => Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
          Padding(padding: const EdgeInsets.only(top: 1), child: Icon(icon, size: 17, color: color)),
          const SizedBox(width: 10),
          Expanded(child: Text(path.replaceAll('/', ' › '), style: c.type.bodyMedium?.copyWith(color: color))),
        ]);
    Widget note(String text) => Padding(padding: const EdgeInsets.only(top: 10), child: Text(text, style: c.type.bodySmall));
    return SingleChildScrollView(
      child: Padding(
        padding: const EdgeInsets.fromLTRB(22, 4, 22, 18),
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          Text(t('Move the older ones too?'), style: c.type.titleMedium),
          const SizedBox(height: 8),
          Text(_lie(plan.files), style: c.type.bodyMedium),
          if (drawn) ...[
            const SizedBox(height: 12),
            Text(t('This is how it will look:'), style: c.type.bodyMedium),
            const SizedBox(height: 10),
            FoldersThen(main: layout.main!, folders: then),
          ],
          if (example != null) ...[
            const SizedBox(height: 14),
            Container(
              padding: const EdgeInsets.all(14),
              decoration: BoxDecoration(color: c.kb.raised, borderRadius: BorderRadius.circular(14)),
              child: Column(children: [
                line(LucideIcons.folder, example.from, c.kb.muted),
                Padding(padding: const EdgeInsets.symmetric(vertical: 6), child: Row(children: [Icon(LucideIcons.arrowDown, size: 17, color: c.kb.faint)])),
                line(LucideIcons.folderCheck, [if (layout.main?.isNotEmpty ?? false) layout.main!, example.to].join('/'), c.kb.text),
              ]),
            ),
          ],
          note(t('Nothing is deleted or sent again. They stay in their albums, and favorites stay favorites.')),
          if (plan.shared > 0) note(t('Some of these folders are shared: others no longer see there what moves away.')),
          if (plan.across > 0) note(t('{size} go to another disk and are copied, which takes a while.', {'size': formatSize(plan.across)})),
          if (plan.unknown > 0) note(_stay(plan.unknown)),
          const SizedBox(height: 18),
          FilledButton(key: const ValueKey('arrange-yes'), style: FilledButton.styleFrom(backgroundColor: c.kb.danger, foregroundColor: c.kb.bg), onPressed: () => Navigator.pop(c, true), child: Text(t('Move them too'))),
          const SizedBox(height: 8),
          OutlinedButton(key: const ValueKey('arrange-no'), onPressed: () => Navigator.pop(c, false), child: Text(t('Only new photos'))),
        ]),
      ),
    );
  });
  if (!context.mounted) return;
  if (yes ?? false) return arrangePhotos(context, app.api, how);
  say(context, t('New photos go there from now on.'), kind: Notice.success);
}

/// Has the server do it, and says how it ended wherever one is by then. How far it is stands in the bar and among the jobs.
Future<void> arrangePhotos(BuildContext context, Api api, Map<String, dynamic> how) async {
  final at = navigator.currentContext ?? context;
  ({int went, List<Refused> refused, WorkEnd end})? r;
  if (!await guard(at, () async => r = await ServerWorks.instance.arrange(api, how)) || !at.mounted) return;
  Transfers.instance.arrived.value++;
  final (:went, :refused, :end) = r!;
  if (end == WorkEnd.cut) return say(at, t('Not finished: the server was started again. What had not gone yet is where it was.'), kind: Notice.warning, long: true);
  if (end == WorkEnd.stopped) return say(at, t('Stopped. {n} moved, the rest is where it was.', {'n': formatCount(went)}), kind: Notice.info);
  final not = refused.isEmpty ? null : notMoved(refused);
  say(at, not == null ? arrangedText(went) : went == 0 ? not : '${arrangedText(went)}\n$not', kind: not == null ? Notice.success : Notice.error, long: not != null);
}

class PhotoLayoutPage extends StatefulWidget {
  const PhotoLayoutPage({super.key, required this.app, required this.phone, required this.albums, required this.chosen, required this.onSaved});
  final App app;
  final RealPhone phone;
  final List<Album> albums;
  final Set<String>? chosen;
  final VoidCallback onSaved; // what goes on now begins again, with the new folders
  @override
  State<PhotoLayoutPage> createState() => _PhotoLayoutPageState();
}

class _PhotoLayoutPageState extends State<PhotoLayoutPage> {
  Laid? now; // as it is; null until read
  late PhotoLayout next;
  late Map<String, String> own, ownNow; // chosen by hand; an album from before there was a choice goes along
  (Map<String, dynamic>, ArrangePlan)? before;
  bool busy = false;

  bool get _changed => now != null && (next != now!.layout || !mapEquals(own, ownNow));

  @override
  void initState() {
    super.initState();
    Transfers.instance.arrived.addListener(_look);
    unawaited(_read());
  }

  @override
  void dispose() {
    Transfers.instance.arrived.removeListener(_look);
    super.dispose();
  }

  Future<void> _read() async {
    final laid = await readLaid(widget.phone, widget.albums), byHand = await widget.phone.albumDestinations();
    if (!mounted) return;
    setState(() {
      now = laid;
      next = laid.layout;
      own = {for (final e in laid.own.entries) if (byHand.containsKey(e.key)) e.key: e.value};
      ownNow = {...own};
      before = null;
    });
    await _look();
  }

  /// What is still where it was: asked again when the older ones went, also when that was begun before the page was opened.
  Future<void> _look() async {
    try {
      final found = await fromBefore(widget.app, widget.phone, widget.albums);
      if (mounted) setState(() => before = found);
    } on Exception {
      // Not reached: asked again the next time.
    }
  }

  // Without any folder in it, the photos would lie loose among everything else in My files.
  void _set(PhotoLayout to) => setState(() => next = to.main == '' && !to.albums && to.dates == DateFolders.none ? to.copyWith(main: firstLayout().main) : to);

  Future<void> _save() async {
    setState(() => busy = true);
    final done = await guard(context, () => useLayout(context, widget.app, widget.phone, widget.albums, now!, (layout: next, own: own)));
    if (done) widget.onSaved();
    if (!mounted) return;
    setState(() => busy = false);
    if (done) await _read(); // otherwise what was chosen stays, to try again
  }

  Future<void> _leave() async {
    if (await askSure(context, title: t('Leave without saving?'), body: t('The folders stay as they were.'), confirm: t('Leave')) && mounted) {
      setState(() {
        next = now!.layout;
        own = {...ownNow};
      });
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) Navigator.pop(context);
      });
    }
  }

  Widget _choice(BuildContext c, String title, bool on, VoidCallback tap, {Key? key, String? subtitle}) => Semantics(
        inMutuallyExclusiveGroup: true,
        checked: on,
        child: Row2(key: key, icon: on ? LucideIcons.circleCheckBig : LucideIcons.circle, color: on ? c.kb.ink : c.kb.faint, title: title, subtitle: subtitle, chevron: false, onTap: tap),
      );

  void _pickMain() {
    final usual = firstLayout().main!;
    showPanel(context, (c) {
      void use(String main) {
        Navigator.pop(c);
        _set(next.copyWith(main: main));
      }

      return SingleChildScrollView(
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.start, children: [
          Padding(padding: const EdgeInsets.fromLTRB(22, 2, 22, 6), child: Text(t('Main folder'), style: c.type.titleMedium)),
          _choice(c, usual, next.main == usual, () => use(usual), key: const ValueKey('main-usual'), subtitle: placeText(usual)),
          _choice(c, t('My files'), next.main == '', () => use(''), key: const ValueKey('main-files'), subtitle: t('The folders are among your other files')),
          _choice(c, t('Another folder'), next.main != usual && next.main != '', key: const ValueKey('main-other'), subtitle: next.main != usual && next.main != '' ? placeText(next.main!) : null, () async {
            Navigator.pop(c);
            final picked = await pickFolderAt(context, widget.app, title: t('Main folder'), action: t('Use this folder'), shared: (r) => r.add);
            if (picked != null && mounted) _set(next.copyWith(main: picked.$2));
          }),
          const SizedBox(height: 10),
        ]),
      );
    });
  }

  static String _datesText(DateFolders d) => switch (d) {
        DateFolders.none => t('None'),
        DateFolders.year => t('Year'),
        DateFolders.month => t('Year and month'),
        DateFolders.day => t('Year, month and day'),
        DateFolders.dayInYear => t('Year and full date'),
      };
  static String _datesLook(DateFolders d) => d.of(DateTime.now()).join(' › ');

  void _pickDates() => showPanel(context, (c) => SingleChildScrollView(
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.start, children: [
          Padding(padding: const EdgeInsets.fromLTRB(22, 2, 22, 6), child: Text(t('Folders by date'), style: c.type.titleMedium)),
          for (final d in DateFolders.values)
            _choice(c, _datesText(d), d == next.dates, key: ValueKey('dates-${d.name}'), subtitle: d == DateFolders.none ? null : _datesLook(d), () {
              Navigator.pop(c);
              _set(next.copyWith(dates: d));
            }),
          const SizedBox(height: 10),
        ]),
      ));

  List<Album> get _going => [for (final a in widget.albums) if (widget.chosen?.contains(a.id) ?? true) a];

  @override
  Widget build(BuildContext context) {
    final c = context;
    final inMain = [for (final a in _going) if (now == null || !own.containsKey(a.id)) a.name];
    final names = inMain.isEmpty ? [t('Camera')] : inMain;
    final apart = [for (final a in _going) if (now != null && own.containsKey(a.id)) a.name];
    return PopScope(
      canPop: !_changed,
      onPopInvokedWithResult: (popped, _) {
        if (!popped) unawaited(_leave());
      },
      child: Scaffold(
        appBar: AppBar(leading: IconButton(tooltip: t('Back'), icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.maybePop(c)), titleSpacing: 0, title: Text(t('Folders on the server'), overflow: TextOverflow.ellipsis)),
        body: now == null
            ? const SizedBox()
            : Column(children: [
                Expanded(
                  child: ListView(padding: EdgeInsets.fromLTRB(Gap.screen, 6, Gap.screen, (_changed ? 0 : navRoom(c)) + 20), children: [
                    LayoutLook(layout: next, albums: names),
                    GroupHead(t('Main folder')),
                    RowGroup([
                      Row2(key: const ValueKey('layout-main'), icon: LucideIcons.folder, title: placeText(next.main!), subtitle: t('All albums go in here'), onTap: _pickMain),
                    ]),
                    GroupHead(t('Folders in it')),
                    RowGroup([
                      Row2(
                        icon: LucideIcons.images,
                        title: t('A folder for each album'),
                        subtitle: next.albums ? names.take(3).join(', ') : t('Off: all albums lie together.'),
                        trailing: Switch(key: const ValueKey('layout-albums'), value: next.albums, onChanged: (v) => _set(next.copyWith(albums: v))),
                      ),
                      Row2(
                        key: const ValueKey('layout-dates'),
                        icon: LucideIcons.calendarDays,
                        title: t('Folders by date'),
                        subtitle: next.dates == DateFolders.none ? _datesText(next.dates) : '${_datesText(next.dates)} · ${_datesLook(next.dates)}',
                        onTap: _pickDates,
                      ),
                    ]),
                    if (next.both) ...[
                      GroupHead(t('Which comes first')),
                      Segments(values: [t('Album'), t('Date')], at: next.dateFirst ? 1 : 0, onChoose: (i) => _set(next.copyWith(dateFirst: i == 1))),
                    ],
                    if (apart.isNotEmpty) ...[
                      GroupHead(t('With a folder of their own')),
                      RowGroup([
                        Row2(
                          icon: LucideIcons.folders,
                          title: apart.length <= 3 ? apart.join(', ') : t('{n} albums', {'n': apart.length}),
                          subtitle: t('They do not go into the main folder. Each one\'s place is on the page of the albums.'),
                        ),
                        Row2(key: const ValueKey('layout-own'), icon: LucideIcons.folderInput, title: t('Put them into the main folder too'), chevron: false, onTap: () => setState(own.clear)),
                      ]),
                    ],
                    // About how it is now, so not while one chooses; last, where nothing jumps when it goes.
                    if (before case (final how, final plan)? when plan.files > 0 && !_changed) ...[
                      const SizedBox(height: 22),
                      ListenableBuilder(
                        listenable: ServerWorks.instance,
                        builder: (c, _) {
                          final going = ServerWorks.instance.going.any((w) => w.arrange);
                          return RowGroup([
                            Row2(
                              key: const ValueKey('layout-before'),
                              icon: LucideIcons.folderSync,
                              title: going ? t('The older ones are being moved') : t('Move the older ones too'),
                              subtitle: going ? null : _lie(plan.files),
                              onTap: going ? null : () => askToArrange(context, widget.app, next, how, plan),
                            ),
                          ]);
                        },
                      ),
                    ],
                  ]),
                ),
                if (_changed)
                  Padding(
                    padding: EdgeInsets.fromLTRB(Gap.screen, 10, Gap.screen, navRoom(c) + 14),
                    child: SizedBox(width: double.infinity, child: FilledButton(key: const ValueKey('layout-save'), onPressed: busy ? null : _save, child: busy ? const SizedBox.square(dimension: 18, child: CircularProgressIndicator(strokeWidth: 2)) : Text(t('Use these folders')))),
                  ),
              ]),
      ),
    );
  }
}

Widget _treeLine(BuildContext context, int depth, String name, {bool photo = false, String? count}) {
  final kb = context.kb;
  return Padding(
    padding: EdgeInsetsDirectional.only(start: depth * 20.0, top: 5, bottom: 5),
    child: Row(children: [
      Icon(photo ? LucideIcons.image : LucideIcons.folder, size: 18, color: photo ? kb.faint : kb.ink),
      const SizedBox(width: 10),
      // The number below the name where both do not fit on one line.
      Expanded(
        child: Wrap(alignment: WrapAlignment.spaceBetween, crossAxisAlignment: WrapCrossAlignment.center, spacing: 10, children: [
          Text(name, maxLines: 1, overflow: TextOverflow.ellipsis, style: depth == 0 ? context.type.titleMedium : context.type.bodyMedium?.copyWith(color: photo ? kb.muted : null)),
          if (count != null) Text(count, style: context.type.bodySmall),
        ]),
      ),
    ]),
  );
}

String _mainName(String main) => main.isEmpty ? t('My files') : placeText(main).split(' › ').last;

typedef _Then = ({int files, int stay, int? now});

/// The folders as they will be once the older photos have moved, with how many come and are in each: what one says yes to.
class FoldersThen extends StatelessWidget {
  const FoldersThen({super.key, required this.main, required this.folders});
  final String main;
  final List<({String path, int files, int stay, int? now})> folders;

  static const _shown = 6, _within = 3; // the fullest ones: a hundred lines tell nobody anything

  /// "+120 → 1,903": how many come, and how many it is then. Only the number where nothing changes, or nobody knows.
  static String _many(_Then f) {
    final n = formatCount(f.files), more = f.now == null ? 0 : f.files - f.now!;
    if (f.stay > 0 && f.stay == f.files) return t('{n} stay', {'n': n});
    // Left to right in every language, or the arrow would point from the sum to what comes.
    final much = more == 0 ? n : f.now == 0 ? '+$n' : '\u2066${more > 0 ? '+' : '−'}${formatCount(more.abs())} → $n\u2069';
    return f.stay == 0 ? much : '$much · ${t('{n} stay', {'n': formatCount(f.stay)})}';
  }

  @override
  Widget build(BuildContext context) {
    final top = <String, _Then>{}, below = <String, Map<String, _Then>>{};
    _Then? loose;
    _Then add(_Then? had, ({String path, int files, int stay, int? now}) f) =>
        (files: (had?.files ?? 0) + f.files, stay: (had?.stay ?? 0) + f.stay, now: f.now == null ? null : (had?.now ?? 0) + f.now!);
    for (final f in folders) {
      if (f.path.isEmpty) {
        loose = add(loose, f);
        continue;
      }
      final [name, ...rest] = f.path.split('/');
      top[name] = add(top[name], f);
      if (rest.isNotEmpty) (below[name] ??= {})[rest.first] = add(below[name]![rest.first], f);
    }
    bool changes(String name) => [top[name]!, ...?below[name]?.values].any((f) => f.now != null && f.now != f.files);
    int rank(MapEntry<String, _Then> e) => e.value.stay == e.value.files ? 2 : changes(e.key) ? 0 : 1; // what stays comes last
    final all = top.entries.where((e) => e.value.files > 0).toList()
      ..sort((a, b) => rank(a) != rank(b) ? rank(a) - rank(b) : b.value.files.compareTo(a.value.files));
    // What stays is shown, however many others there are.
    final shown = all.length <= _shown ? all : [...all.take(_shown - 1), all.last];
    Iterable<Widget> within(Map<String, _Then> below) sync* {
      final names = [for (final e in below.entries) if (e.value.files > 0) e.key]..sort((a, b) => b.compareTo(a));
      for (final n in names.take(_within)) {
        yield _treeLine(context, 2, n, count: _many(below[n]!));
      }
      if (names.length > _within) yield _more(context, 2, names.length - _within);
    }

    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 9),
      decoration: BoxDecoration(color: context.kb.raised, borderRadius: BorderRadius.circular(14)),
      child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        _treeLine(context, 0, _mainName(main)),
        for (final (i, e) in shown.indexed) ...[
          if (i == shown.length - 1 && all.length > shown.length) _more(context, 1, all.length - shown.length),
          _treeLine(context, 1, e.key, count: _many(e.value)),
          if (i == 0) ...within(below[e.key] ?? const {}),
        ],
        if (loose != null && loose.files > 0) _treeLine(context, 1, t('Photos and videos'), photo: true, count: _many(loose)),
      ]),
    );
  }

  static Widget _more(BuildContext c, int depth, int n) => Padding(
        padding: EdgeInsetsDirectional.only(start: depth * 20.0 + 28, top: 5, bottom: 5),
        child: Text(n == 1 ? t('1 more folder') : t('{n} more folders', {'n': formatCount(n)}), style: c.type.bodySmall),
      );
}

/// How the folders will look, with the phone's own albums and today: seen while one chooses.
class LayoutLook extends StatelessWidget {
  const LayoutLook({super.key, required this.layout, required this.albums});
  final PhotoLayout layout;
  final List<String> albums;

  /// Each line with how deep it is; the last of the first way is a photo.
  List<(int, String, bool)> get lines {
    final today = DateTime.now(), dates = layout.dates.of(today), first = serverName(albums.first), more = [for (final a in albums.skip(1).take(2)) serverName(a)];
    final way = [if (layout.albums && !(layout.both && layout.dateFirst)) first, ...dates, if (layout.both && layout.dateFirst) first];
    final photo = 'IMG_${DateFolders.day.of(today).join()}.jpg', at = way.indexOf(first);
    return [
      for (final (i, name) in way.indexed) (i + 1, name, false),
      (way.length + 1, photo, true),
      if (layout.albums) for (final a in more) (at + 1, a, false),
    ];
  }

  @override
  Widget build(BuildContext context) {
    return Panel(
      child: AnimatedSize(
        duration: const Duration(milliseconds: 180),
        alignment: Alignment.topCenter,
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          _treeLine(context, 0, _mainName(layout.main!)),
          for (final (depth, name, photo) in lines) _treeLine(context, depth, name, photo: photo),
        ]),
      ),
    );
  }
}
