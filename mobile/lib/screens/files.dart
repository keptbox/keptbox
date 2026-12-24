import 'dart:async';
import 'dart:math' show max;

import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../api.dart';
import '../disks.dart';
import '../phone_delete.dart';
import '../favorites.dart';
import '../i18n.dart';
import '../locked.dart' show LockedMoves;
import '../local_copy.dart';
import '../offline.dart';
import '../transfers.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'shell.dart';
import 'actions.dart';
import 'file_sheet.dart';
import 'sections.dart' show SharedScreen;
import 'viewer.dart';
import 'search_filters.dart';

export '../ui/widgets.dart' show formatSize;

/// What comes before the rest in lists of files, whatever the order: folders (on unless turned off),
/// favorites, what is on this phone. Chosen in the sort menu, and kept for every list.
class SortFirsts extends ChangeNotifier {
  static SortFirsts instance = SortFirsts();
  bool folders = true, favorites = false, phone = false, shared = false;
  bool _loaded = false;
  static const _key = 'files-first';

  Future<void> load() async {
    if (_loaded) return;
    _loaded = true;
    final had = (await SharedPreferences.getInstance()).getStringList(_key);
    if (had == null) return;
    folders = had.contains('folders');
    favorites = had.contains('favorites');
    phone = had.contains('phone');
    shared = had.contains('shared');
    notifyListeners();
  }

  Future<void> set({bool? folders, bool? favorites, bool? phone, bool? shared}) async {
    this.shared = shared ?? this.shared;
    this.folders = folders ?? this.folders;
    this.favorites = favorites ?? this.favorites;
    this.phone = phone ?? this.phone;
    _loaded = true;
    notifyListeners();
    await (await SharedPreferences.getInstance()).setStringList(_key, [if (this.folders) 'folders', if (this.favorites) 'favorites', if (this.phone) 'phone', if (this.shared) 'shared']);
  }

  int compare(Node a, Node b) {
    // Someone else's folders kept in My files, above my own (K1033).
    if (shared && (a.sharedBy != null) != (b.sharedBy != null)) return a.sharedBy != null ? -1 : 1;
    if (folders && a.isDir != b.isDir) return a.isDir ? -1 : 1;
    if (favorites) {
      final fa = Favorites.instance.of(a), fb = Favorites.instance.of(b);
      if (fa != fb) return fa ? -1 : 1;
    }
    if (phone) {
      final pa = Offline.instance.onPhone(a), pb = Offline.instance.onPhone(b);
      if (pa != pb) return pa ? -1 : 1;
    }
    return 0;
  }
}

/// Whether a folder shows the files and folders whose names begin with a dot, as a computer's file manager
/// hides them (the owner, 2026-12-09): hidden until chosen from the menu at the top, kept on this phone.
class HiddenFiles extends ChangeNotifier {
  static HiddenFiles instance = HiddenFiles();
  bool shown = false;
  bool _loaded = false;
  static const _key = 'files-hidden-shown';

  static bool isHidden(Node n) => n.name.startsWith('.');

  Future<void> load() async {
    if (_loaded) return;
    _loaded = true;
    final had = (await SharedPreferences.getInstance()).getBool(_key);
    if (had == null || had == shown) return;
    shown = Api.hiddenShown = had;
    notifyListeners();
  }

  Future<void> set(bool on) async {
    shown = Api.hiddenShown = on;
    _loaded = true;
    notifyListeners();
    await (await SharedPreferences.getInstance()).setBool(_key, on);
  }
}

/// A folder just made, for the list it is in to bring into view and mark (K1030).
final justMade = ValueNotifier<String?>(null);

/// The one of those that took a while to make, as a zip's folder: marked for longer, since one looked away.
String? markedLong;

/// Makes "New folder", or "New folder (2)" and on when taken, at once; then its name is asked, with that
/// name ready to type over. The list shows where it went meanwhile (K1030).
Future<void> newFolderIn(BuildContext context, Api api, String parent) async {
  Node? made;
  final base = t('New folder');
  for (var i = 1; i <= 50 && made == null; i++) {
    try {
      made = await api.mkdir(parent, i == 1 ? base : '$base ($i)');
    } on ApiError catch (e) {
      if (e.status != 409 && e.code != 'exists' && e.code != 'conflict') {
        if (context.mounted) say(context, e.message, kind: Notice.error);
        return;
      }
    }
  }
  if (made == null) return;
  justMade.value = made.id;
  Transfers.instance.arrived.value++;
  if (!context.mounted) return;
  final name = (await askText(context, title: t('Folder name'), label: t('Folder name'), confirm: t('Save'), value: made.name))?.trim();
  if (name == null || name.isEmpty || name == made.name || !context.mounted) return;
  if (await guard(context, () => api.rename(made!, name))) {
    justMade.value = made.id;
    Transfers.instance.arrived.value++;
  }
}

/// Whether My files starts with the Shared with me row (K1033): put away from the Shared with me page.
final sharedRow = ValueNotifier(true);
const sharedRowKey = 'shared-row';
Future<void> loadSharedRow() async => sharedRow.value = (await SharedPreferences.getInstance()).getBool(sharedRowKey) ?? true;
Future<void> setSharedRow(bool on) async {
  sharedRow.value = on;
  await (await SharedPreferences.getInstance()).setBool(sharedRowKey, on);
}

/// The order of every list of files without one of its own: one for all, and a change reaches the
/// lists already open behind at once (the owner's choice, 2026-11-12, as Google Drive's app).
class SortOrder extends ChangeNotifier {
  static SortOrder instance = SortOrder();
  String key = 'date';
  bool down = true;
  bool _loaded = false;

  Future<void> load() async {
    if (_loaded) return;
    _loaded = true;
    final p = await SharedPreferences.getInstance();
    final had = p.getString(filesSortKey);
    if (had == null) return;
    key = had;
    down = p.getBool(filesSortDownKey) ?? true;
    notifyListeners();
  }

  Future<void> set(String key, bool down) async {
    this.key = key;
    this.down = down;
    _loaded = true;
    notifyListeners();
    final p = await SharedPreferences.getInstance();
    await p.setString(filesSortKey, key);
    await p.setBool(filesSortDownKey, down);
  }
}

/// Sorted by [key], after what [SortFirsts] puts first (folders, unless that is turned off). [sizes] go before a
/// file's own, by its id: the ones the list was put in order with.
List<Node> sorted(List<Node> items, String key, bool descending, {Map<String, int> sizes = const {}}) {
  final out = [...items];
  final first = SortFirsts.instance;
  out.sort((a, b) {
    final f = first.compare(a, b);
    if (f != 0) return f;
    final c = switch (key) {
      'size' => (sizes[a.id] ?? a.size).compareTo(sizes[b.id] ?? b.size),
      'date' => a.mtime.compareTo(b.mtime),
      'type' => byType(a.name, b.name),
      _ => a.name.toLowerCase().compareTo(b.name.toLowerCase()),
    };
    return descending ? -c : c;
  });
  return out;
}

/// The ending of a name, in small letters ("" for none).
String endingOf(String name) {
  final dot = name.lastIndexOf('.');
  return dot <= 0 ? '' : name.substring(dot + 1).toLowerCase();
}

/// By type: the ending, then the name.
int byType(String a, String b) {
  final c = endingOf(a).compareTo(endingOf(b));
  return c != 0 ? c : a.toLowerCase().compareTo(b.toLowerCase());
}

/// A handle at the side of a list that scrolls: thin, there only while it moves, saying where one is.
Widget listHandle(ScrollController scroll, Widget view, String Function(BuildContext c, double fraction) labelAt) => Stack(children: [
      view,
      Positioned.fill(
        child: Builder(
          builder: (c) => Padding(
            padding: EdgeInsets.only(bottom: navRoom(c)),
            child: ListenableBuilder(listenable: scroll, builder: (c, _) => DateRail(controller: scroll, labelAt: (f) => labelAt(c, f))),
          ),
        ),
      ),
    ]);

/// The order lists of files open in, the one chosen last: kept for all of them.
const filesSortKey = 'files-sort', filesSortDownKey = 'files-sort-down';

String shortDate(BuildContext context, int ms) => MaterialLocalizations.of(context).formatShortDate(DateTime.fromMillisecondsSinceEpoch(ms));

/// Something changed about the folders shared with me (kept in My files, left): My files listens.
final sharedChanged = ValueNotifier(0);

class FilesScreen extends StatefulWidget {
  const FilesScreen({super.key, required this.api, required this.folderId, required this.title, this.app, this.load, this.parts, this.startGrid = false, this.show, this.startSort, this.empty, this.reloadOn, this.startDescending = false, this.inShared = false, this.ownershipUnknown = false, this.rights = Rights.all, this.extra, this.below, this.onSwipe, this.hideDisks = false, this.diskName, this.trail, this.climbs = false});
  final Api api;
  final String folderId, title;
  final App? app;

  /// For a list that is not a folder, such as all documents: the same actions, no adding.
  final Future<List<Node>> Function()? load;

  /// A list that is not a folder, in parts (K901): what has come and the whole count once known. Asked with
  /// the server's order; the list is shown in the order it comes.
  final Stream<(List<Node>, int?)> Function(String sort)? parts;

  /// Pictures read better as a grid.
  final bool startGrid;

  /// A file to bring into view and mark, for a search result shown where it is.
  final String? show;

  /// The order it opens in, for a list made to be read that way, such as the largest files. Without it,
  /// the order last chosen, newest first until something is chosen.
  final String? startSort;
  final bool startDescending;

  /// In a folder someone shared with me: people, links and the vault are its owner's business.
  final bool inShared;
  final bool ownershipUnknown;

  /// What I may do there besides looking (K712): only that is offered (K713).
  final Rights rights;

  /// One more button in the bar, for what only this list has (a kind's excluded folders).
  final Widget? extra;

  /// Under the title: the disks' tabs, in My files with disks (ADR 0044).
  final PreferredSizeWidget? below;

  /// A swipe across the list: to the disk after (1) or before (-1).
  final void Function(int step)? onSwipe;

  /// The top of My files with disks: KeptBox's own, without the disks' folders, which are the tabs.
  final bool hideDisks;

  /// The disk this folder is on, said under its title (ADR 0044); passed on to its folders.
  final String? diskName;

  /// The folders above this one, the top first, as (id, name): shown above the list, each a way up, as a
  /// computer's file manager has it (2026-12-05, the owner).
  final List<(String, String)>? trail;

  /// Opened where something lies ("Show in folder"): back goes up a folder, not back to where it was shown
  /// from, until the top (2026-12-05, the owner: they may want the folder above, to delete it whole).
  final bool climbs;

  /// What an empty list says, when it is not a folder.
  final (String, IconData)? empty;

  /// Something whose change can change what [load] answers, such as a heart taken away.
  final Listenable? reloadOn;
  @override
  State<FilesScreen> createState() => _FilesScreenState();
}

class _FilesScreenState extends State<FilesScreen> {
  List<Node>? items;
  String? error;
  // Lists of pictures have a choice of their own. Not chosen, both are a grid: files in large tiles, two in a
  // row (2026-12-14, the owner), pictures three.
  late final _gridKey = widget.startGrid ? 'pictures-grid' : 'files-grid', _columnsKey = '$_gridKey-columns';
  late final view = ViewChoice(_gridKey, grid: true, columns: widget.startGrid ? 3 : 2, columnsKey: _columnsKey, onChange: () {
    if (mounted) setState(() {});
  });
  bool get grid => view.grid;
  bool get large => view.large; // the list with big pictures, the third way to look
  int get columns => view.columns;
  late String? shown = widget.show;
  final scroll = ScrollController();
  // A list with an order of its own (Recent, a type's list) keeps it; the rest follow SortOrder.
  late bool _ownDown = widget.startDescending;
  bool get _common => widget.startSort == null;
  bool get descending => _common ? SortOrder.instance.down : _ownDown;
  String? _sharedBefore; // the shared folder this one was opened from
  bool stale = false; // the server cannot be reached: this is the list from the last visit
  (int, int?)? arriving; // a big list coming in parts: how many so far, of how many when known (K819, K901)
  // A kind's list in parts, sorted on the server (the owner, 2026-12-06): the next part waits for the end of
  // the list to come near, not all of a big kind at once.
  Completer<void>? _wantMore;
  String? _partsSort; // the order the parts came in
  int _loadSerial = 0;
  String get _serverSort => descending
      ? const {'name': 'name-desc', 'size': 'size', 'date': 'date', 'type': 'type-desc'}[sortKey] ?? 'date'
      : const {'name': 'name', 'size': 'smallest', 'date': 'oldest', 'type': 'type'}[sortKey] ?? 'oldest';
  late String _ownKey = widget.startSort ?? 'date';
  String get sortKey => _common ? SortOrder.instance.key : _ownKey;
  final selected = <String>{};
  final range = RangeChoice();
  double _across = 0; // how far a swipe across the list went, for the disk beside (ADR 0044)

  Api get api => widget.api;
  // In My files, the shared folders kept there are among my own, sorted with them (K908); still theirs.
  List<Node> get list {
    var own = items ?? <Node>[];
    if (!LockedMoves.instance.isEmpty) own = [for (final n in own) if (!LockedMoves.instance.hides(n)) n]; // on their way into the locked folder
    // In a folder, the hidden ones only when asked for; one to be shown (a search's) is there all the same.
    if (_folder && !HiddenFiles.instance.shown) own = [for (final n in own) if (!HiddenFiles.isHidden(n) || n.id == shown) n];
    if (widget.hideDisks && Disks.instance.many) {
      final disks = {for (final d in Disks.instance.list) d.nodeId};
      own = [for (final n in own) if (!disks.contains(n.id)) n];
    }
    final kept = [
      for (final f in pinned)
        if (!own.any((n) => n.id == f['node']['id'])) Node.fromJson(Map<String, dynamic>.from(f['node']))..sharedBy = f['shared_by'] as String?,
    ];
    if (widget.parts != null) return own; // already in the order chosen, from the server
    return sorted(kept.isEmpty ? own : [...own, ...kept], sortKey, descending, sizes: _placedBy);
  }

  // Folders change their size all day, and a new one comes a moment after the list: it is written in its row, but no
  // row changes its place before the eyes (the owner, 2026-12-23). The order is made anew on opening, on pulling
  // down, by choosing one, and on coming back after a while.
  final _placedBy = <String, int>{};
  DateTime _placedAt = DateTime.now();

  void _placeAnew() {
    _placedBy.clear();
    _placedAt = DateTime.now();
    _place(items ?? const []);
  }

  void _place(List<Node> found) {
    for (final n in found) {
      if (n.isDir && n.size >= 0) _placedBy.putIfAbsent(n.id, () => n.size);
    }
  }

  /// What came, over what is shown: a folder whose size is not known yet keeps the one it had, and while parts are
  /// still to come the rows of before stay.
  static List<Node> _over(List<Node> found, List<Node> before, {required bool whole}) {
    final sizes = {for (final n in before) if (n.isDir && n.size >= 0) n.id: n.size};
    final ids = whole ? const <String>{} : {for (final n in found) n.id};
    return [
      for (final n in found) n.isDir && n.size < 0 && sizes[n.id] != null ? n.sized(sizes[n.id]!) : n,
      if (!whole)
        for (final n in before)
          if (!ids.contains(n.id)) n,
    ];
  }

  void _nearEnd() {
    final want = _wantMore;
    if (want == null || want.isCompleted || !scroll.hasClients) return;
    if (scroll.position.extentAfter < 5000) {
      _wantMore = null;
      want.complete();
    }
  }

  bool get _folder => widget.load == null && widget.parts == null;
  int get _hiddenHere => _folder && !HiddenFiles.instance.shown ? (items ?? const <Node>[]).where(HiddenFiles.isHidden).length : 0;

  List<Node> get chosen => list.where((n) => selected.contains(n.id) && n.sharedBy == null).toList();
  Map<String, dynamic>? _keptOf(Node n) => n.sharedBy == null ? null : pinned.where((f) => f['node']['id'] == n.id).firstOrNull;

  @override
  void initState() {
    super.initState();
    Transfers.instance.arrived.addListener(_load);
    LockedMoves.instance.addListener(_resort);
    justMade.addListener(_madeHere);
    sharedChanged.addListener(_sharedChanged);
    SortFirsts.instance.addListener(_resort);
    SortFirsts.instance.load();
    HiddenFiles.instance.addListener(_resort);
    HiddenFiles.instance.load();
    widget.reloadOn?.addListener(_load);
    if (widget.inShared) {
      _sharedBefore = widget.app?.sharedHere;
      widget.app?.sharedHere = widget.folderId;
    } else if (widget.load == null) {
      widget.app?.folder.value = widget.folderId;
    }
    scroll.addListener(_nearEnd);
    _load();
    view.load();
    if (_common) {
      SortOrder.instance.addListener(_resort);
      SortOrder.instance.load();
      sharedRow.addListener(_resort);
      loadSharedRow();
    }
  }

  void _resort() {
    if (!mounted) return;
    if (widget.parts != null && _partsSort != null && _partsSort != _serverSort) {
      _load(); // another order: from the start, in that order
      return;
    }
    setState(_placeAnew);
  }

  @override
  void dispose() {
    Transfers.instance.arrived.removeListener(_load);
    LockedMoves.instance.removeListener(_resort);
    justMade.removeListener(_madeHere);
    sharedChanged.removeListener(_sharedChanged);
    SortFirsts.instance.removeListener(_resort);
    HiddenFiles.instance.removeListener(_resort);
    SortOrder.instance.removeListener(_resort);
    sharedRow.removeListener(_resort);
    widget.reloadOn?.removeListener(_load);
    if (widget.inShared) widget.app?.sharedHere = _sharedBefore;
    _wantMore?.complete(); // a part waiting for a scroll that will not come
    scroll.dispose();
    super.dispose();
  }

  void _sharedChanged() {
    if (_top) _countShared(); // kept or left elsewhere: My files follows at once (K713)
  }

  void _markOwnership(List<Node> nodes) {
    for (final n in nodes) {
      n.ofOthers |= widget.inShared;
      n.ownershipUnknown |= widget.ownershipUnknown;
    }
  }

  // My files itself: what others shared has one entry at the top, not mixed in with one's own.
  bool get _top => widget.load == null && !widget.inShared && widget.app != null && widget.folderId == widget.app!.me.rootId;
  int shared = 0;
  List<Map<String, dynamic>> pinned = []; // folders shared with me that I keep among my own (K603)

  Future<void> _countShared() async {
    try {
      final got = await api.sharedWithMe();
      final n = (got['folders'] as List).length + (got['items'] as List).length;
      final mine = [for (final f in got['folders'] as List) if (f['in_my_files'] == true) Map<String, dynamic>.from(f)];
      if (mounted) {
        setState(() {
          shared = n;
          pinned = mine;
        });
      }
    } catch (_) {} // without the server it waits for the next visit
  }

  Future<void> _pulled() {
    setState(_placeAnew);
    return _load();
  }

  Future<void> _load() async {
    if (_top) unawaited(_countShared());
    if (DateTime.now().difference(_placedAt) > const Duration(minutes: 10)) _placeAnew();
    final folder = widget.load == null ? widget.folderId : null;
    // What was here last time, at once; what is there now follows and takes its place.
    final Future<void>? remembered = folder != null && items == null
        ? Offline.instance.listing(folder).then((known) {
            if (known == null || !mounted) return;
            _markOwnership(known);
            // The server may have been faster than the phone's own disk: then only what it could not say yet.
            final shown = items == null ? known : _over(items!, known, whole: arriving == null);
            _place(shown);
            setState(() => items = shown);
          })
        : null;
    // Written only once what was kept has been read: the server may be faster than the phone's own disk.
    void keep(List<Node> list) => unawaited((remembered ?? Future<void>.value()).then((_) => Offline.instance.saveListing(folder!, _over(list, items ?? const [], whole: true))));
    try {
      var found = <Node>[];
      if (widget.parts case final parts?) {
        final serial = ++_loadSerial, sort = _serverSort;
        final keep = _partsSort == sort ? items?.length ?? 0 : 0; // as many as were shown, when it loads again
        _partsSort = sort;
        final before = _wantMore;
        _wantMore = null;
        before?.complete(); // a load before this one ends
        await for (final (soFar, total) in parts(sort)) {
          if (!mounted || serial != _loadSerial) return;
          found = soFar;
          setState(() {
            items = soFar;
            arriving = total == null && soFar.length < keep ? (soFar.length, null) : null;
          });
          if (total == null && soFar.length >= keep) {
            // While it waits the stream waits too: no part is asked for until the end comes near.
            final want = _wantMore = Completer<void>();
            WidgetsBinding.instance.addPostFrameCallback((_) => _nearEnd()); // a short list is near its end
            await want.future;
            if (!mounted || serial != _loadSerial) return;
            setState(() => arriving = (soFar.length, null));
          }
        }
      } else if (widget.load case final load?) {
        found = await load();
      } else {
        // The first part at once, the rest as it comes, without waiting for a scroll (K819).
        await for (final (soFar, total) in api.childrenInParts(widget.folderId)) {
          if (!mounted) return;
          _markOwnership(soFar);
          found = soFar;
          final shown = _over(soFar, items ?? const [], whole: soFar.length >= total);
          _place(shown);
          setState(() {
            items = shown;
            arriving = soFar.length < total ? (soFar.length, total) : null;
          });
        }
      }
      // Folders whose size the server had no time for: filled in as it comes (K902).
      final later = folder != null && found.any((n) => n.isDir && (n.size < 0 || n.sizeOld));
      if (folder != null) {
        found = _over(found, items ?? const [], whole: true);
        keep(found);
      }
      if (later) {
        unawaited(api.folderSizes(folder).then((sizes) {
          List<Node> withThem(List<Node> list) => [for (final n in list) n.isDir && sizes[n.id] != null ? n.sized(sizes[n.id]!) : n];
          // Kept with the sizes, so an offline look shows them too, not "…" (K1603).
          keep(withThem(found));
          if (!mounted || items == null) return;
          final shown = withThem(items!);
          _place(shown); // only those that had none
          setState(() => items = shown);
        }, onError: (_) {}));
      }
      if (!mounted) return;
      setState(() {
        items = found;
        arriving = null;
        error = null;
        stale = false;
        selected.removeWhere((id) => !found.any((n) => n.id == id));
      });
      if (shown != null) WidgetsBinding.instance.addPostFrameCallback((_) => _pointOut());
    } on ApiError catch (e) {
      await remembered; // it may have been the faster one to say nothing
      if (mounted) {
        setState(() {
          error = e.message;
          stale = e.status == 0 && items != null;
        });
      }
    }
  }

  /// The trail a folder opened from here has: this one's, and this one. None for a list that is not a folder.
  List<(String, String)>? get _trailBelow => widget.load != null || widget.folderId.isEmpty ? null : [...?widget.trail, (widget.folderId, widget.title)];

  /// Up to the trail's [i]th folder: where it was opened from, back that many pages; opened where something
  /// lies, in place of this page, with the folder it came up from marked.
  void _upTo(int i) {
    final trail = widget.trail!;
    if (!widget.climbs) {
      var left = trail.length - i;
      Navigator.popUntil(context, (_) => left-- == 0);
      return;
    }
    final (id, name) = trail[i];
    Navigator.pushReplacement(
      context,
      _UpRoute(FilesScreen(api: api, folderId: id, title: name, app: widget.app, inShared: widget.inShared, ownershipUnknown: widget.ownershipUnknown, diskName: widget.diskName, trail: trail.sublist(0, i), climbs: true, show: i == trail.length - 1 ? widget.folderId : trail[i + 1].$1)),
    );
  }

  Future<void> _open(Node n) async {
    if (_keptOf(n) case final f?) {
      await Navigator.push(context, MaterialPageRoute(builder: (_) => FilesScreen(api: api, folderId: n.id, title: n.name, app: widget.app, inShared: true, rights: Rights.fromJson(f))));
      return _load();
    }
    if (n.isDir) {
      await Navigator.push(context, MaterialPageRoute(builder: (_) => FilesScreen(api: api, folderId: n.id, title: n.name, app: widget.app, inShared: widget.inShared, ownershipUnknown: n.ownershipUnknown || !n.canOwnLink, rights: widget.rights, diskName: widget.diskName, trail: _trailBelow, climbs: widget.climbs)));
      if (widget.inShared) {
        widget.app?.sharedHere = widget.folderId;
      } else {
        widget.app?.folder.value = widget.folderId;
      }
      return _load();
    }
    // Without the server only what is on the phone opens, and it says so rather than spinning.
    if (stale && await localCopy(n) == null && mounted) return say(context, t('Not on this phone. Keep it offline to open it without a connection.'), kind: Notice.warning);
    if (widget.inShared) {
      for (final x in list) {
        x.ofOthers = true;
      }
    }
    await openFile(context, api, list, n, onChanged: _load);
  }

  // A folder just made here: once the list has it, it is brought into view and marked (K1030).
  void _madeHere() {
    final id = justMade.value;
    if (id == null) return;
    Future<void> look([int tries = 0]) async {
      if (!mounted) return;
      if (list.any((n) => n.id == id)) {
        setState(() => shown = id);
        WidgetsBinding.instance.addPostFrameCallback((_) => _pointOut());
        justMade.value = null;
      } else if (tries < 20) {
        await Future<void>.delayed(const Duration(milliseconds: 150));
        await look(tries + 1);
      }
    }
    look();
  }

  /// List, big list or grid, kept for next time.
  // Coming from a search: the row is brought into view and marked for a moment. A jump, measured from
  // what the list really laid out: an animated scroll over thousands of rows is what stuttered, and a
  // height written down here was wrong as soon as the text was larger.
  void _pointOut() {
    final i = list.indexWhere((n) => n.id == shown);
    final at = scroll.only, count = list.length;
    if (i < 0 || at == null) return;
    final rows = grid ? (count / columns).ceil() : count;
    final row = grid ? i ~/ columns : i;
    // Below the row above the list, which is part of what scrolls.
    final head = (_headKey.currentContext?.findRenderObject() as RenderBox?)?.size.height ?? 0;
    final top = head + (grid ? 4.0 : 0.0), bottom = navRoom(context) + 90;
    final each = (at.maxScrollExtent + at.viewportDimension - top - bottom) / rows;
    scroll.jumpTo((top + row * each - (at.viewportDimension - each) / 2).clamp(0.0, at.maxScrollExtent));
    final id = shown;
    Timer(Duration(milliseconds: id == markedLong ? 8000 : 1200), () {
      if (mounted && shown == id) setState(() => shown = null);
    });
  }

  Future<void> _reveal(Node n) => revealInFolder(context, api, widget.app, n);

  // What is selected can be held and dragged onto a folder, as on the web.
  Widget _movable(Node n, Widget tile) {
    if (widget.app == null) return tile;
    var out = tile;
    if (n.isDir) {
      out = DragTarget<List<Node>>(
        onWillAcceptWithDetails: (d) => !d.data.any((x) => x.id == n.id),
        onAcceptWithDetails: (d) => _dropInto(d.data, n),
        builder: (c, over, _) => over.isEmpty ? tile : ColoredBox(color: c.kb.accentSoft, child: tile),
      );
    }
    if (!selected.contains(n.id)) return out;
    return LongPressDraggable<List<Node>>(
      data: chosen,
      feedback: Material(color: Colors.transparent, child: Pill(text: t('{n} selected', {'n': selected.length}))),
      childWhenDragging: Opacity(opacity: .4, child: out),
      child: out,
    );
  }

  Future<void> _dropInto(List<Node> nodes, Node folder) async {
    ManyResult? r;
    if (await guard(context, () async => r = await api.moveMany(nodes, folder.id)) && mounted) {
      saidMoved(context, api, [for (final n in nodes) if (r!.done.contains(n.id)) n], now: r!.nodes, refused: r!.refused);
    }
    await _after();
  }

  Future<void> _after() async {
    if (mounted) setState(selected.clear);
    await _load();
  }

  // A list of one kind holds files from everywhere: a zip of them goes to the top of My files.
  String get _here => widget.load == null ? widget.folderId : widget.app!.me.rootId;

  void _tap(Node n, int i) {
    if (selected.isEmpty) {
      _open(n);
    } else {
      setState(() {
        selected.contains(n.id) ? selected.remove(n.id) : selected.add(n.id);
        range.last = i;
      });
    }
  }

  // A second long press selects everything between, as on the web.
  void _hold(int i) {
    final all = list;
    if (all[i].sharedBy != null) {
      _menu(all[i]); // not mine to choose for moving or deleting
      return;
    }
    setState(() {
      if (!range.hold([for (final n in all) n.id], i, selected)) selected.contains(all[i].id) ? selected.remove(all[i].id) : selected.add(all[i].id);
    });
  }

  Future<void> _trash(List<Node> nodes) async {
    // Photos and videos whose original is on this phone: how far (K1765).
    final how = await beforeDelete(context, nodes, api: api, shared: widget.inShared);
    if (how == null || !mounted) return;
    // Gone from the list, and the selection cleared, at once; those the server does not take come back (K1770).
    final before = items, chosenIds = {for (final n in nodes) n.id};
    setState(() {
      selected.clear();
      items = items?.where((n) => !chosenIds.contains(n.id)).toList();
    });
    late final TrashResult r;
    if (await guard(context, () async => r = await trashAll(api, nodes)) && mounted) {
      if (r.refused.isNotEmpty) setState(() => items = before?.where((n) => !r.trashed.contains(n.id)).toList());
      await afterDelete(context, how, r.trashed);
      if (mounted) saidTrashed(context, api, [for (final n in nodes) if (r.trashed.contains(n.id)) n], refused: r.refused);
    }
    await _load();
  }

  Future<void> _menu(Node n, {Set<String> onBar = const {}}) => _keptOf(n) != null ? _keptMenu(n) : showFileSheet(context, api, n, onBar: onBar, app: widget.app, inShared: widget.inShared, rights: widget.rights, changed: _after, here: widget.app == null ? null : _here, trash: () => _trash([n]), reveal: widget.load != null ? _reveal : null);

  void _options() => showSortMenu(context, firsts: true, () => (sortKey, descending), (key, down) {
        // For every list that has no order of its own, those open behind too.
        if (_common) {
          SortOrder.instance.set(key, down);
          return;
        }
        setState(() {
          _ownKey = key;
          _ownDown = down;
          _placeAnew();
        });
      });

  void _search() => showSearch(context: context, delegate: FileSearch(api, _open, (n) => revealInFolder(context, api, widget.app, n, climbs: false)));

  PreferredSizeWidget _bar() {
    final isRoot = !Navigator.canPop(context);
    if (selected.isNotEmpty) {
      return AppBar(
        backgroundColor: context.kb.accentSoft,
        leading: IconButton(tooltip: t('Clear selection'), icon: const Icon(LucideIcons.x), onPressed: () => setState(selected.clear)),
        titleSpacing: 0,
        // Dragging is there but cannot be seen: say so while there is a folder to drop onto.
        title: Column(crossAxisAlignment: CrossAxisAlignment.start, mainAxisSize: MainAxisSize.min, children: [
          Text(t('{n} selected', {'n': selected.length})),
          if (widget.app != null && list.any((n) => n.isDir && !selected.contains(n.id)))
            Row(mainAxisSize: MainAxisSize.min, children: [
              Icon(LucideIcons.move, size: 12, color: context.kb.muted),
              const SizedBox(width: 4),
              Flexible(child: Text(t('Hold and drag onto a folder to move'), maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.labelSmall?.copyWith(color: context.kb.muted))),
            ]),
        ]),
        actions: [
          // With everything chosen the same button undoes it.
          if (selected.length < list.length)
            IconButton(tooltip: t('Select all'), icon: const Icon(LucideIcons.checkCheck), onPressed: () => setState(() => selected.addAll([for (final n in list) if (n.sharedBy == null) n.id])))
          else
            IconButton(tooltip: t('Deselect all'), icon: const Icon(LucideIcons.squareMinus), onPressed: () => setState(selected.clear)),
          // The rest is in the bar at the bottom, where the thumb is (K601).
        ],
      );
    }
    return AppBar(
      toolbarHeight: 64,
      automaticallyImplyLeading: !isRoot,
      leading: isRoot ? null : IconButton(icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.maybePop(context)),
      titleSpacing: isRoot ? Gap.screen : 0,
      bottom: widget.below ?? ((widget.trail?.isNotEmpty ?? false) ? PathBar(trail: widget.trail!, here: widget.title, onUp: _upTo) : null),
      title: widget.diskName != null && !isRoot
          // In a folder of a disk, which disk it is (ADR 0044).
          ? Column(crossAxisAlignment: CrossAxisAlignment.start, mainAxisSize: MainAxisSize.min, children: [
              Text(widget.title, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.titleLarge),
              Row(mainAxisSize: MainAxisSize.min, children: [
                Icon(LucideIcons.hardDrive, size: 12, color: context.kb.ink),
                const SizedBox(width: 4),
                Flexible(child: Text(widget.diskName!, key: const ValueKey('folder-disk'), maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.labelSmall?.copyWith(color: context.kb.ink))),
              ]),
            ])
          : Text(widget.title, maxLines: 1, overflow: TextOverflow.ellipsis, style: isRoot ? context.type.headlineMedium : context.type.titleLarge),
      actions: [
        IconButton(tooltip: t('Search in KeptBox'), icon: const Icon(LucideIcons.search, size: 21), onPressed: _search),
        ViewMenu(view: view),
        IconButton(tooltip: t('Sort by'), icon: const Icon(LucideIcons.arrowDownUp, size: 21), onPressed: _options),
        ?widget.extra,
        // The rest of a folder's choices, at the end of the bar as on a computer (the owner, 2026-12-09).
        if (_folder)
          PopupMenuButton<String>(
            popUpAnimationStyle: quickMenu,
            key: const ValueKey('folder-more'),
            tooltip: t('More options'),
            icon: const Icon(LucideIcons.ellipsisVertical, size: 21),
            onSelected: (_) => HiddenFiles.instance.set(!HiddenFiles.instance.shown),
            // A box, empty or ticked, as on the web: Flutter's own checked item shows nothing while off, and
            // did not read as a thing to tick (the owner, 2026-12-09).
            itemBuilder: (c) => [
              PopupMenuItem(
                value: 'hidden',
                child: MergeSemantics(
                  child: Semantics(
                    checked: HiddenFiles.instance.shown,
                    child: Row(mainAxisSize: MainAxisSize.min, children: [
                      Icon(HiddenFiles.instance.shown ? LucideIcons.squareCheck : LucideIcons.square, size: 20, color: HiddenFiles.instance.shown ? Theme.of(c).colorScheme.primary : null),
                      const SizedBox(width: 12),
                      Flexible(child: Text(t('Show hidden files'))),
                    ]),
                  ),
                ),
              ),
            ],
          ),
        const SizedBox(width: 6),
      ],
    );
  }

  // What sits above My files' own items: Shared with me, and the shared folders kept here. Part of the
  // list, so that it scrolls away with it (K703), not fixed over it.
  final _headKey = GlobalKey();
  Widget? _header() {
    if (!_top || shared == 0 || !sharedRow.value) return null;
    return Column(key: _headKey, mainAxisSize: MainAxisSize.min, children: [
        if (shared > 0)
          Tap(
            onTap: () => Navigator.push(context, MaterialPageRoute(builder: (_) => SharedScreen(api: api, app: widget.app))),
            child: Padding(
              padding: const EdgeInsets.fromLTRB(Gap.screen, 6, 12, 6),
              child: Row(children: [
                Container(
                  width: 44,
                  height: 44,
                  decoration: BoxDecoration(color: context.kb.accentSoft, borderRadius: BorderRadius.circular(12)),
                  child: Icon(LucideIcons.users, size: 21, color: context.kb.ink),
                ),
                const SizedBox(width: 14),
                Expanded(child: Text(t('Shared with me'), style: context.type.bodyLarge)),
                Text('$shared', style: context.type.bodySmall),
                const SizedBox(width: 4),
                Icon(LucideIcons.chevronRight, size: 18, color: context.kb.faint),
              ]),
            ),
          ),
    ]);
  }

  // A kept folder's menu, as my own folders' (K1132): what needs no more than seeing it; not renamed, moved
  // or trashed from here, it is the owner's; then keep it here, or leave it (K713, K908).
  Future<void> _keptMenu(Node n) => showFileSheet(
        context,
        api,
        n,
        app: widget.app,
        inShared: true,
        rights: const Rights(add: true, change: false, delete: false),
        changed: _after,
        here: widget.app?.me.rootId,
        trash: () async {},
        note: t('Shared by {shared_by}', {'shared_by': n.sharedBy ?? ''}),
        extra: [
          Builder(builder: (c) => SheetItem(dense: true, icon: LucideIcons.folderMinus, label: t('Remove from My files'), onTap: () => _leaveKept(c, n, leave: false))),
          Builder(builder: (c) => SheetItem(dense: true, icon: LucideIcons.logOut, label: t('Leave this folder'), danger: true, onTap: () => _leaveKept(c, n, leave: true))),
        ],
      );

  Future<void> _leaveKept(BuildContext sheet, Node n, {required bool leave}) async {
    Navigator.pop(sheet);
    await guard(context, () async {
      if (leave) {
        final sure = await askSure(context, title: t('Leave “{name}”?', {'name': n.name}), body: t('It stays with {shared_by}, who can add you again.', {'shared_by': n.sharedBy ?? ''}), confirm: t('Leave'));
        if (!sure) return;
        await api.leaveFolder(n.id);
      } else {
        await api.setInMyFiles(n.id, false);
      }
      sharedChanged.value++;
    });
  }

  Widget _body() {
    // Not an error to be fixed: working offline, this folder not yet seen on this phone (K1401).
    if (error != null && items == null) return Empty(icon: LucideIcons.cloudOff, title: t('Working offline'), body: t('Not opened on this phone yet. It shows once you are online.'));
    if (items == null) {
      return ListView(padding: const EdgeInsets.all(Gap.screen), children: [
        for (var i = 0; i < 8; i++)
          const Padding(
            padding: EdgeInsets.only(bottom: 16),
            child: Row(children: [Skeleton(width: 44, height: 44, radius: 13), SizedBox(width: 14), Expanded(child: Skeleton(height: 14))]),
          ),
      ]);
    }
    final all = list, head = _header();
    if (all.isEmpty) {
      if (widget.empty case (final text, final icon)?) return ListView(children: [?head, SizedBox(height: 420, child: Empty(icon: icon, title: text))]);
    }
    // Not empty, only hidden: said so, with where to show them.
    if (all.isEmpty && _hiddenHere > 0) return ListView(children: [?head, SizedBox(height: 420, child: Empty(icon: LucideIcons.eyeOff, title: t('Only hidden items here'), body: t('Show them with Show hidden files in the menu at the top.')))]);
    if (all.isEmpty) return ListView(children: [?head, SizedBox(height: 420, child: Empty(icon: LucideIcons.folderOpen, title: t('This folder is empty'), body: t('Add something with the plus button.')))]);
    if (grid) {
      // A picture a quarter lower than square-ish, and room under it for the name, the size and the
      // menu: the extent is set, so every tile is the same and nothing is cut.
      final cell = (MediaQuery.sizeOf(context).width - 28 - 10 * (columns - 1)) / columns;
      return _withHandle(all, CustomScrollView(controller: scroll, slivers: [
        if (head != null) SliverToBoxAdapter(child: head),
        SliverPadding(
          padding: EdgeInsets.fromLTRB(14, 4, 14, navRoom(context) + 90),
          sliver: SliverGrid(
            gridDelegate: SliverGridDelegateWithFixedCrossAxisCount(crossAxisCount: columns, mainAxisSpacing: 10, crossAxisSpacing: 10, mainAxisExtent: cell * .75 + FileCard.under),
            delegate: SliverChildBuilderDelegate(
              childCount: all.length,
              (_, i) => _movable(
                all[i],
                FileCard(api: api, node: all[i], selected: selected.contains(all[i].id), marked: shown == all[i].id, onTap: () => _tap(all[i], i), onHold: selected.contains(all[i].id) ? null : () => _hold(i), onMenu: selected.isEmpty ? () => _menu(all[i]) : null),
              ),
            ),
          ),
        ),
      ]));
    }
    return _withHandle(all, CustomScrollView(controller: scroll, slivers: [
      if (head != null) SliverToBoxAdapter(child: head),
      SliverPadding(
        padding: EdgeInsets.only(bottom: navRoom(context) + 90),
        // Every row is the height of this one: the list then knows its length without laying them all out.
        sliver: SliverPrototypeExtentList(
          prototypeItem: FileTile(api: api, node: all.first, large: large, onTap: () {}),
          delegate: SliverChildBuilderDelegate(
            childCount: all.length,
            (_, i) => _movable(all[i], FileTile(api: api, node: all[i], large: large, divideAfter: i < all.length - 1, selected: selected.contains(all[i].id), marked: shown == all[i].id, selecting: selected.isNotEmpty, onTap: () => _tap(all[i], i), onHold: selected.contains(all[i].id) ? null : () => _hold(i), onMenu: () => _menu(all[i]))),
          ),
        ),
      ),
    ]));
  }

  // A handle for a long list: thin, there only while it moves, saying where one is by what the list is sorted by.
  Widget _withHandle(List<Node> all, Widget view) => listHandle(scroll, view, (c, f) {
        final n = all[(f * (all.length - 1)).round()];
        return switch (sortKey) {
          'type' => endingOf(n.name).toUpperCase(),
          'size' => formatSize(n.size),
          'date' => MaterialLocalizations.of(c).formatMonthYear(n.when),
          _ => n.name.isEmpty ? '' : n.name.characters.first.toUpperCase(),
        };
      });

  @override
  Widget build(BuildContext context) => PopScope(
        // Back ends a selection before it leaves. Opened where something lies, back goes to where it was shown
        // from, not up a folder (2026-12-06, the owner): the trail above is there for going up.
        canPop: selected.isEmpty,
        onPopInvokedWithResult: (popped, _) {
          if (!popped) setState(selected.clear);
        },
        child: Scaffold(
          appBar: _bar(),
          body: Stack(children: [
            Column(children: [
            if (stale) NoServerBanner(message: t('Offline. The folder as it was last time.'), onRetry: _load, stillAway: () => stale),
            if (arriving case (final have, final total?))
              Padding(
                key: const ValueKey('arriving'),
                padding: const EdgeInsets.fromLTRB(Gap.screen, 4, Gap.screen, 4),
                child: Row(children: [
                  const SizedBox.square(dimension: 14, child: CircularProgressIndicator(strokeWidth: 2)),
                  const SizedBox(width: 10),
                  Text(t('{have} of {total} loaded…', {'have': have, 'total': total}), style: context.type.bodySmall),
                ]),
              ),
            if (arriving case (final have, null))
              Padding(
                key: const ValueKey('arriving'),
                padding: const EdgeInsets.fromLTRB(Gap.screen, 4, Gap.screen, 4),
                child: Row(children: [
                  const SizedBox.square(dimension: 14, child: CircularProgressIndicator(strokeWidth: 2)),
                  const SizedBox(width: 10),
                  Text(t('{n} loaded, more coming…', {'n': have}), style: context.type.bodySmall),
                ]),
              ),
            Expanded(
              child: GestureDetector(
                // Across the list: the disk beside (ADR 0044), as Photos' tabs go. How far counts as much as
                // how fast: a finger that slows before it lifts has no speed left at the end.
                onHorizontalDragStart: widget.onSwipe == null ? null : (_) => _across = 0,
                onHorizontalDragUpdate: widget.onSwipe == null ? null : (d) => _across += d.primaryDelta ?? 0,
                onHorizontalDragEnd: widget.onSwipe == null
                    ? null
                    : (d) {
                        final v = d.primaryVelocity ?? 0;
                        if (v.abs() > 300) {
                          widget.onSwipe!(v < 0 ? 1 : -1);
                        } else if (_across.abs() > 80) {
                          widget.onSwipe!(_across < 0 ? 1 : -1);
                        }
                      },
                child: PinchColumns(columns: columns, most: 5, onChange: view.setColumns, child: RefreshIndicator(onRefresh: _pulled, child: _body())),
              ),
            ),
            ]),
            if (selected.isNotEmpty) Positioned(left: 12, right: 12, bottom: navRoom(context) + 10, child: _selectionBar()),
            if (selected.isEmpty) const Positioned(left: 0, right: 0, bottom: 0, child: LonePlayer()),
          ]),
        ),
      );

  // What is done with many, at the bottom where the thumb reaches (as pCloud, the owner's wish): share,
  // move, copy, trash, and the rest in a sheet of what works on many.
  Widget _selectionBar() {
    final app = widget.app, many = chosen;
    final here = {'share', 'trash', if (app != null) ...['move', 'copy']}; // on this bar, so not in its sheet
    Widget act(String tip, IconData icon, VoidCallback? onTap, {Color? color}) => IconButton(tooltip: tip, onPressed: onTap, icon: Icon(icon, size: 21, color: onTap == null ? context.kb.faint : (color ?? context.kb.text)));
    return Material(
      color: context.kb.raised,
      elevation: 6,
      shadowColor: Colors.black54,
      borderRadius: BorderRadius.circular(28),
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 4),
        // The count is in the bar at the top; here only what can be done, evenly spread.
        child: Row(mainAxisAlignment: MainAxisAlignment.spaceEvenly, children: [
          // A link for all of them, or the files sent to an app: asked first, nothing downloaded before (K813).
          act(t('Share'), LucideIcons.share2, widget.inShared && many.every((n) => n.isDir) ? null : () => shareChosen(context, api, many, canLink: !widget.inShared)),
          if (app != null) ...[
            act(t('Move to…'), LucideIcons.folderInput, widget.rights.change ? () => moveNodes(context, app, many, _after) : null),
            act(t('Copy to…'), LucideIcons.copy, () => copyNodes(context, app, many, _after)),
          ],
          act(t('Move to trash'), LucideIcons.trash2, widget.rights.delete ? () => _trash(many) : null, color: context.kb.danger),
          act(
            t('More actions'),
            LucideIcons.ellipsisVertical,
            many.length == 1 ? () => _menu(many.first, onBar: here) : (app == null ? null : () => selectionActions(context, app, many, _here, _after, onBar: here)),
          ),
        ]),
      ),
    );
  }
}

/// Opens the folder a file is in, with the file shown: for lists that are not one folder, and the viewer.
/// [climbs]: back goes up a folder at a time (2026-12-05); from search it goes back to the search instead.
Future<void> revealInFolder(BuildContext context, Api api, App? app, Node n, {bool climbs = true}) async {
  final parent = n.parentId;
  if (parent == null) return;
  // The folders from the top down, for the trail above it and for back to climb (2026-12-05). One not of
  // mine (in a folder shared with me) has none to show: opened as before.
  List<Node>? path;
  try {
    path = await api.path(parent);
  } on ApiError catch (e) {
    if (e.status == 0) rethrow;
  }
  final folder = path?.lastOrNull ?? await api.node(parent);
  if (!context.mounted) return;
  String named(Node f) => f.parentId == null ? t('My files') : f.name;
  final trail = path == null ? null : [for (final f in path.take(path.length - 1)) (f.id, named(f))];
  final uncertain = path?.firstOrNull == null || path!.first.parentId != null;
  await Navigator.push(context, MaterialPageRoute(builder: (_) => FilesScreen(api: api, folderId: parent, title: named(folder), app: app, ownershipUnknown: uncertain, show: n.id, trail: trail, climbs: climbs && trail != null)));
}

/// Opens a folder from anywhere, with the folders above it for back to climb.
Future<void> openFolder(BuildContext context, Api api, App? app, Node n, {bool inShared = false, Rights rights = Rights.all}) async {
  List<Node>? path;
  if (!inShared) {
    try {
      path = await api.path(n.id);
    } on ApiError catch (e) {
      if (e.status == 0) rethrow;
    }
  }
  if (!context.mounted) return;
  final trail = path == null ? null : [for (final f in path.take(path.length - 1)) (f.id, f.parentId == null ? t('My files') : f.name)];
  final uncertain = path?.firstOrNull == null || path!.first.parentId != null;
  await Navigator.push(context, MaterialPageRoute(builder: (_) => FilesScreen(api: api, folderId: n.id, title: n.name, app: app, inShared: inShared, ownershipUnknown: uncertain, rights: rights, trail: trail, climbs: trail != null)));
}

/// Back up a folder: the page comes in from the left, as going back does.
class _UpRoute extends PageRouteBuilder<void> {
  _UpRoute(Widget page)
      : super(
          pageBuilder: (_, _, _) => page,
          transitionDuration: const Duration(milliseconds: 220),
          transitionsBuilder: (_, a, _, child) => SlideTransition(position: Tween(begin: const Offset(-.25, 0), end: Offset.zero).chain(CurveTween(curve: Curves.easeOutCubic)).animate(a), child: FadeTransition(opacity: a, child: child)),
        );
}

/// Where a folder is: the folders above it, each a tap away, and it, as a computer's file manager shows
/// it. Scrolled to its end, where this folder is.
class PathBar extends StatelessWidget implements PreferredSizeWidget {
  const PathBar({super.key, required this.trail, required this.here, required this.onUp});
  final List<(String, String)> trail;
  final String here;
  final void Function(int i) onUp;

  @override
  Size get preferredSize => const Size.fromHeight(34);

  @override
  Widget build(BuildContext context) {
    final kb = context.kb, style = context.type.bodySmall;
    final parts = <Widget>[
      for (var i = 0; i < trail.length; i++) ...[
        InkWell(
          key: ValueKey('trail-$i'),
          borderRadius: BorderRadius.circular(6),
          onTap: () => onUp(i),
          child: Padding(padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 6), child: Text(trail[i].$2, style: style?.copyWith(color: kb.ink))),
        ),
        Icon(LucideIcons.chevronRight, size: 14, color: kb.faint),
      ],
      Padding(padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 6), child: Text(here, style: style?.copyWith(color: kb.text, fontWeight: FontWeight.w600))),
    ];
    // From the start of the line, under the title, however short; scrolled to its end when long.
    return SizedBox(
      height: 34,
      child: LayoutBuilder(
        builder: (context, box) => SingleChildScrollView(
          key: const ValueKey('folder-trail'),
          scrollDirection: Axis.horizontal,
          reverse: true, // the end, this folder, in sight
          padding: const EdgeInsets.symmetric(horizontal: Gap.screen - 6),
          child: ConstrainedBox(
            constraints: BoxConstraints(minWidth: max(0, box.maxWidth - 2 * (Gap.screen - 6))),
            child: Row(children: parts),
          ),
        ),
      ),
    );
  }
}

/// Above a list that is not fresh, so that nobody takes it for what is on the server now.
/// Says that what is shown is from the last visit, or only from the phone. Try again shows that it is
/// trying, and says so when the server still does not answer (2026-12-05, the owner: a tap did nothing
/// that could be seen).
class NoServerBanner extends StatefulWidget {
  const NoServerBanner({super.key, required this.message, required this.onRetry, required this.stillAway});
  final String message;
  final Future<void> Function() onRetry;

  /// After trying: whether the server is still away.
  final bool Function() stillAway;
  @override
  State<NoServerBanner> createState() => _NoServerBannerState();
}

class _NoServerBannerState extends State<NoServerBanner> {
  bool trying = false;

  Future<void> _retry() async {
    setState(() => trying = true);
    try {
      await widget.onRetry();
    } on Object {
      // said below, as still away
    }
    if (!mounted) return;
    setState(() => trying = false);
    if (widget.stillAway()) say(context, t('Still no connection to your server.'), kind: Notice.error);
  }

  // While the app is still finding the server it is too soon to call it offline.
  @override
  Widget build(BuildContext context) {
    final line = App.current?.connection;
    return line == null ? _banner(context) : ListenableBuilder(listenable: line, builder: (context, _) => line.connecting ? _coming(context) : _banner(context));
  }

  Widget _coming(BuildContext context) => Padding(
        padding: const EdgeInsets.symmetric(horizontal: Gap.screen, vertical: 12),
        child: Row(children: [
          const SizedBox.square(dimension: 14, child: CircularProgressIndicator(strokeWidth: 2)),
          const SizedBox(width: 12),
          Expanded(child: Text(t('Connecting…'), style: context.type.bodySmall)),
        ]),
      );

  Widget _banner(BuildContext context) => Container(
        color: context.kb.raised,
        padding: const EdgeInsets.fromLTRB(Gap.screen, 4, 6, 4),
        child: Row(children: [
          Icon(LucideIcons.wifiOff, size: 16, color: context.kb.muted),
          const SizedBox(width: 10),
          Expanded(child: Text(widget.message, style: context.type.bodySmall)),
          TextButton(
            key: const ValueKey('try-again'),
            onPressed: trying ? null : _retry,
            child: trying
                ? Row(mainAxisSize: MainAxisSize.min, children: [
                    const SizedBox.square(dimension: 14, child: CircularProgressIndicator(strokeWidth: 2)),
                    const SizedBox(width: 8),
                    Text(t('Trying…')),
                  ])
                : Text(t('Try again')),
          ),
        ]),
      );
}

/// How a list is looked at, kept per kind of list.
class ViewChoice {
  ViewChoice(this.key, {this.grid = false, this.columns = 3, String? columnsKey, required this.onChange}) : columnsKey = columnsKey ?? '$key-columns';
  final String key, columnsKey;
  final VoidCallback onChange;
  bool grid;
  bool large = false; // the list with big pictures, the third way to look
  int columns;

  Future<void> load() async {
    final p = await SharedPreferences.getInstance();
    grid = p.getBool(key) ?? grid;
    large = p.getBool('$key-large') ?? false;
    columns = p.getInt(columnsKey) ?? columns;
    onChange();
  }

  Future<void> set(String how) async {
    grid = how == 'grid';
    large = how == 'large';
    onChange();
    final p = await SharedPreferences.getInstance();
    await p.setBool(key, grid);
    await p.setBool('$key-large', large);
  }

  Future<void> setColumns(int n) async {
    columns = n;
    onChange();
    (await SharedPreferences.getInstance()).setInt(columnsKey, n);
  }
}

class ViewMenu extends StatelessWidget {
  const ViewMenu({super.key, required this.view});
  final ViewChoice view;
  @override
  Widget build(BuildContext context) => PopupMenuButton<String>(
        popUpAnimationStyle: quickMenu,
        tooltip: t('View'),
        icon: Icon(view.grid ? LucideIcons.layoutGrid : view.large ? LucideIcons.rows3 : LucideIcons.list, size: 21),
        onSelected: view.set,
        itemBuilder: (_) => [
          for (final (how, label, icon, on) in [('list', t('List'), LucideIcons.list, !view.grid && !view.large), ('large', t('Large list'), LucideIcons.rows3, view.large), ('grid', t('Grid'), LucideIcons.layoutGrid, view.grid)])
            PopupMenuItem(value: how, child: Row(children: [Icon(icon, size: 19, color: on ? context.kb.accent : null), const SizedBox(width: 12), Text(label, style: on ? TextStyle(color: context.kb.ink) : null)])),
        ],
      );
}

/// The way to sort: a tap on the one in use turns it round.
/// [firsts]: also what comes first (folders, favorites, on this phone), for lists of server files.
void showSortMenu(BuildContext context, (String, bool) Function() now, void Function(String key, bool descending) change, {bool firsts = false}) => showPanel(
      context,
      (c) => StatefulBuilder(
        builder: (c, set) {
          final (key, descending) = now();
          void sort(String next) {
            change(next, next == key ? !descending : next != 'name' && next != 'type');
            set(() {});
          }

          return Column(mainAxisSize: MainAxisSize.min, children: [
            for (final e in const {'name': 'Name', 'type': 'Type', 'size': 'Size', 'date': 'Date'}.entries)
              SheetItem(icon: key == e.key ? (descending ? LucideIcons.arrowDown : LucideIcons.arrowUp) : LucideIcons.minus, label: t(e.value), onTap: () => sort(e.key)),
            if (firsts) ...[
              const Divider(height: 14),
              Padding(
                padding: const EdgeInsets.fromLTRB(22, 4, 22, 2),
                child: Align(alignment: AlignmentDirectional.centerStart, child: Text(t('Show first'), style: c.type.labelLarge?.copyWith(color: c.kb.muted))),
              ),
              for (final (label, on, turn) in [
                (t('Folders'), SortFirsts.instance.folders, (bool v) => SortFirsts.instance.set(folders: v)),
                (t('Favorites'), SortFirsts.instance.favorites, (bool v) => SortFirsts.instance.set(favorites: v)),
                (t('On this phone'), SortFirsts.instance.phone, (bool v) => SortFirsts.instance.set(phone: v)),
                (t('Shared with me'), SortFirsts.instance.shared, (bool v) => SortFirsts.instance.set(shared: v)),
              ])
                // In line with the rows above: the box where their arrow is, the words where theirs are.
                Semantics(
                  checked: on,
                  child: SheetItem(
                    icon: on ? LucideIcons.squareCheck : LucideIcons.square,
                    label: label,
                    onTap: () async {
                      await turn(!on);
                      set(() {});
                    },
                  ),
                ),
            ],
            const SizedBox(height: 8),
          ]);
        },
      ),
    );

/// The grid of My files, for every list of files: the same tiles, at any number to a row.
SliverGridDelegateWithFixedCrossAxisCount fileGrid(BuildContext context, int columns) {
  final cell = (MediaQuery.sizeOf(context).width - 28 - 10 * (columns - 1)) / columns;
  return SliverGridDelegateWithFixedCrossAxisCount(crossAxisCount: columns, mainAxisSpacing: 10, crossAxisSpacing: 10, mainAxisExtent: cell * .75 + FileCard.under);
}

const fileGridPadding = EdgeInsets.fromLTRB(14, 4, 14, 0);

class FileCard extends StatelessWidget {
  const FileCard({super.key, required this.api, required this.node, required this.onTap, this.onHold, this.onMenu, this.selected = false, this.marked = false, this.picture, this.marks = true});
  final bool marked; // brought into view: fades in and out
  final Api? api; // none for a picture of its own, without a server
  /// Its own picture, where the server's is not the one: a sealed one in the vault, the phone's own
  /// copy. Everything else is as in My files, so that every list of files looks alike.
  final Widget? picture;
  final bool marks; // the heart and the phone, where they mean something
  final Node node;
  final VoidCallback onTap;
  final VoidCallback? onHold, onMenu;
  final bool selected;

  /// The height under the picture: name, size, and the menu beside them.
  static const under = 50.0;

  @override
  Widget build(BuildContext context) => Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        Expanded(
          child: Tap(
            onTap: onTap,
            onLongPress: onHold,
            label: node.name,
            inkOnTop: true,
            borderRadius: BorderRadius.circular(filePictureRadius),
            child: Stack(fit: StackFit.expand, children: [
              picture != null ? ClipRRect(borderRadius: BorderRadius.circular(filePictureRadius), child: picture) : api != null ? Preview(api: api!, node: node, fill: true, radius: filePictureRadius) : Glyph(kindOf(node), size: 44, name: node.name),
              if (selected) Container(decoration: BoxDecoration(color: context.kb.accent.withValues(alpha: .35), borderRadius: BorderRadius.circular(5.5), border: Border.all(color: context.kb.accent, width: 2.5))),
              if (selected) Positioned(top: 7, left: 7, child: Icon(LucideIcons.circleCheck, size: 20, color: context.kb.onAccent)),
              IgnorePointer(child: AnimatedOpacity(opacity: marked ? 1 : 0, duration: const Duration(milliseconds: 180), child: Container(decoration: BoxDecoration(color: context.kb.accent.withValues(alpha: .35), borderRadius: BorderRadius.circular(5.5))))),
              if (marks) Positioned(right: 6, bottom: 6, child: OnPhoneMark(node: node, boxed: true)),
              if (node.sharedBy != null) SharedMark(size: 16),
              // Top left: a video says how long it runs top right (the owner, 2026-11-12). The tick of a
              // choice takes its place while chosen.
              if (marks && !selected) Positioned(left: 6, top: 6, child: FavoriteMark(node: node)),
            ]),
          ),
        ),
        SizedBox(
          height: under,
          child: Tap(
            onTap: onTap,
            onLongPress: onHold,
            child: LayoutBuilder(
              // A narrow tile (five to a row) has no room for the button: a long press opens the menu.
              builder: (context, box) => Row(children: [
                Expanded(
                  child: Padding(
                    padding: const EdgeInsets.only(left: 2, top: 4),
                    child: Column(crossAxisAlignment: CrossAxisAlignment.start, mainAxisAlignment: MainAxisAlignment.center, children: [
                      // Good at two to a row, too big at three.
                      // Semibold in every column count: three across had read thin (2026-12-20, the owner).
                      FileName(node.name, style: (box.maxWidth < 140 ? context.type.labelMedium?.copyWith(fontSize: 12) : context.type.labelLarge)?.copyWith(color: context.kb.text, fontWeight: FontWeight.w600)),
                      if (!node.isDir || node.size > 0) Text(formatSize(node.size), maxLines: 1, style: context.type.labelSmall?.copyWith(color: context.kb.muted)),
                    ]),
                  ),
                ),
                if (onMenu != null && box.maxWidth >= 96)
                  SizedBox(
                    width: 30,
                    child: IconButton(tooltip: t('More actions'), padding: EdgeInsets.zero, visualDensity: VisualDensity.compact, icon: Icon(LucideIcons.ellipsisVertical, size: 18, color: context.kb.ink), onPressed: onMenu),
                  ),
              ]),
            ),
          ),
        ),
      ]);
}

/// Someone else's folder kept among mine (K908): people in the folder's middle, a little below it, where
/// the folder's body is.
class SharedMark extends StatelessWidget {
  const SharedMark({super.key, required this.size});
  final double size;

  @override
  Widget build(BuildContext context) {
    // Light: on a pale disc, which the owner liked. Dark: a black disc and a blue mark looked wrong
    // (K1011), so no disc; on a solid folder the mark is cut in its colour, on an outlined one it is blue.
    final kb = context.kb, dark = Theme.of(context).brightness == Brightness.dark;
    final solid = solidFolder(folderLook.value);
    return IgnorePointer(
      child: Align(
        alignment: const Alignment(0, .18),
        child: Container(
          key: const ValueKey('shared-mark'),
          padding: const EdgeInsets.all(2),
          decoration: dark ? null : BoxDecoration(color: kb.bg.withValues(alpha: .9), shape: BoxShape.circle),
          child: Icon(LucideIcons.users, size: dark ? size + 2 : size, color: dark && solid ? kb.bg : kb.accent),
        ),
      ),
    );
  }
}

class FileTile extends StatelessWidget {
  const FileTile({super.key, required this.api, required this.node, required this.onTap, this.onHold, this.onMenu, this.action, this.dense = false, this.detail, this.selected = false, this.selecting = false, this.large = false, this.divideAfter = false, this.marked = false, this.picture, this.marks = true});
  final Widget? picture; // its own, as for FileCard: the vault's, the phone's
  final bool marks;
  final bool marked; // brought into view: fades in and out
  final bool large; // the big list: pictures you can make out, in rows
  final bool dense; // a few rows on a page with much else on it
  final bool divideAfter;
  bool get _small => !large && !dense;
  bool get _lined => !dense; // a hairline under every row but the last, in both lists (2026-12-20, the owner)
  double get _picture => large ? 50 : (dense ? 38 : 40); // small 40 and a 15 px name: 36 and 14 read as cramped (the owner, 2026-12-20)
  final String? detail; // in place of the size and date
  final Api? api;
  final Node node;
  final VoidCallback onTap;
  final VoidCallback? onHold, onMenu;
  final Widget? action; // in place of the menu
  final bool selected, selecting;

  @override
  Widget build(BuildContext context) {
    // The small list as it was, 48 px, its names semibold; the large list (70 px) the roomy one, with the
    // larger names (2026-12-20, the owner: the larger type crowded the small list).
    final row = AnimatedContainer(
      duration: const Duration(milliseconds: 140),
      color: selected || marked ? context.kb.accentSoft : Colors.transparent,
      child: Tap(
        onTap: onTap,
        onLongPress: onHold,
        child: Padding(
          padding: EdgeInsetsDirectional.only(start: Gap.screen, end: 8, top: large ? 10 : (dense ? 4 : 6), bottom: large ? 10 : (dense ? 4 : 6)),
          child: Row(children: [
            // The mark sits on the picture's corner, where it is the same in every view.
            Stack(clipBehavior: Clip.none, children: [
              if (picture case final own?)
                ClipRRect(borderRadius: BorderRadius.circular(filePictureRadius), child: SizedBox.square(dimension: _picture, child: own))
              else if (api case final api?)
                Preview(api: api, node: node, size: _picture, radius: filePictureRadius)
              else
                Glyph(kindOf(node), size: _picture, name: node.name),
              if (marks) Positioned(right: -3, bottom: -3, child: OnPhoneMark(node: node, boxed: true, small: true)),
              if (node.sharedBy != null) Positioned.fill(child: SharedMark(size: large ? 13 : 10)),
              if (marks) Positioned(right: -3, top: -3, child: FavoriteMark(node: node, small: true)),
            ]),
            SizedBox(width: large ? 14 : 12),
            Expanded(
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, mainAxisSize: MainAxisSize.min, children: [
                FileName(node.name, style: large
                    ? context.type.titleMedium?.copyWith(fontSize: 16, fontWeight: FontWeight.w600)
                    : context.type.bodyMedium?.copyWith(fontSize: _small ? 15 : null, fontWeight: _small ? FontWeight.w600 : FontWeight.w500)),
                SizedBox(height: large ? 2 : 0),
                // A folder's size is what is in it (K728); not known yet, or offline, the date alone (K1603).
                Text(detail ?? (node.size < 0 ? shortDate(context, node.mtime) : '${formatSize(node.size)} · ${shortDate(context, node.mtime)}'), maxLines: _lined ? 1 : null, overflow: _lined ? TextOverflow.ellipsis : null, style: large ? context.type.bodySmall?.copyWith(fontSize: 13, color: context.kb.muted) : context.type.bodySmall),
              ]),
            ),
            if (selecting)
              Padding(padding: const EdgeInsets.all(12), child: Icon(selected ? LucideIcons.circleCheck : LucideIcons.circle, size: 21, color: selected ? context.kb.accent : context.kb.faint))
            else if (action != null)
              action!
            else if (onMenu != null)
              IconButton(
                tooltip: t('More actions'),
                constraints: large ? const BoxConstraints(minWidth: 48, minHeight: 48) : null,
                visualDensity: large ? VisualDensity.standard : null,
                icon: Icon(LucideIcons.ellipsisVertical, size: 19, color: _lined ? context.kb.icon : context.kb.faint),
                onPressed: onMenu,
              ),
          ]),
        ),
      ),
    );
    if (!_lined || !divideAfter) return row;
    return Stack(children: [
      row,
      Positioned(
        left: 0,
        right: 0,
        bottom: 0,
        height: 1 / MediaQuery.devicePixelRatioOf(context),
        child: IgnorePointer(child: ColoredBox(color: context.kb.line)),
      ),
    ]);
  }
}

/// Search in everything, wherever it is begun from.
FileSearch fileSearch(BuildContext context, App app, {VoidCallback? changed}) => FileSearch(
      app.api,
      (n) => n.isDir ? openFolder(context, app.api, app, n) : openFile(context, app.api, [n], n, onChanged: changed),
      (n) => revealInFolder(context, app.api, app, n, climbs: false),
    );

class FileSearch extends SearchDelegate<void> {
  FileSearch(this.api, this.open, this.reveal) : super(searchFieldLabel: t('Search in KeptBox'));
  final Api api;
  final Future<void> Function(Node) open, reveal;

  // A song found plays on with the songs of its own folder, in the order lists have, not only the
  // matches nor the folder open behind.
  Future<void> _song(BuildContext context, Node n) async {
    var around = [n];
    try {
      around = sorted(await api.children(n.parentId!), SortOrder.instance.key, SortOrder.instance.down);
    } catch (_) {} // without the server: the song alone, from the phone if it has it
    if (context.mounted) await openFile(context, api, around, n);
  }

  // A field of its own size in the bar (K1013): the app's form fields are tall and boxed, and the bar's
  // took the whole height up to the status bar.
  @override
  ThemeData appBarTheme(BuildContext context) {
    final base = Theme.of(context), kb = context.kb;
    return base.copyWith(
      inputDecorationTheme: InputDecorationTheme(
        filled: true,
        fillColor: kb.raised,
        isDense: true,
        contentPadding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
        border: OutlineInputBorder(borderRadius: BorderRadius.circular(13), borderSide: BorderSide.none),
        enabledBorder: OutlineInputBorder(borderRadius: BorderRadius.circular(13), borderSide: BorderSide.none),
        focusedBorder: OutlineInputBorder(borderRadius: BorderRadius.circular(13), borderSide: BorderSide(color: kb.accent)),
        hintStyle: TextStyle(color: kb.faint),
      ),
    );
  }

  @override
  TextStyle? get searchFieldStyle => const TextStyle(fontSize: 15);

  @override
  List<Widget> buildActions(BuildContext context) => [
        // The filters (K7204): accent while any is on. No X: the arrow is the way out (the owner, 2026-12-12).
        ValueListenableBuilder<SearchFilters>(
          valueListenable: filters,
          builder: (c, f, _) => IconButton(
            key: const ValueKey('search-filters'),
            tooltip: t('Search filters'),
            isSelected: f.any,
            icon: Icon(LucideIcons.slidersHorizontal, color: f.any ? c.kb.accent : null),
            onPressed: () async {
              final chosen = await chooseSearchFilters(context, filters.value);
              if (chosen == null || !context.mounted) return;
              filters.value = chosen;
              showResults(context);
            },
          ),
        ),
      ];

  /// What the search is narrowed to (K7204); a change finds again.
  final filters = ValueNotifier(const SearchFilters());

  @override
  Widget buildLeading(BuildContext context) => IconButton(icon: const Icon(LucideIcons.chevronLeft), onPressed: () => close(context, null));

  @override
  Widget buildSuggestions(BuildContext context) => ValueListenableBuilder<SearchFilters>(
        valueListenable: filters,
        builder: (_, f, _) => query.trim().length < 2 && !f.narrows ? _chips(context, f) : buildResults(context),
      );

  // The chosen filters, each a chip that takes it away.
  Widget _chips(BuildContext context, SearchFilters f) => f.chips.isEmpty
      ? const SizedBox()
      : Padding(
          padding: const EdgeInsets.fromLTRB(12, 8, 12, 4),
          child: Align(
            alignment: AlignmentDirectional.centerStart,
            child: Wrap(spacing: 8, runSpacing: 6, children: [
              for (final (label, without) in f.chips)
                InputChip(
                  label: Text(label),
                  visualDensity: VisualDensity.compact,
                  deleteButtonTooltipMessage: t('Remove filter: {name}', {'name': label}),
                  onDeleted: () => filters.value = without,
                ),
            ]),
          ),
        );

  @override
  Widget buildResults(BuildContext context) => ValueListenableBuilder<SearchFilters>(
        valueListenable: filters,
        builder: (_, f, _) => Column(children: [
          _chips(context, f),
          Expanded(child: query.trim().isEmpty && !f.narrows ? const SizedBox() : _found(context, f)),
        ]),
      );

  Widget _found(BuildContext context, SearchFilters f) => FutureBuilder(
        future: api.search(query.trim(), f.params),
        builder: (_, s) {
          if (s.hasError) return Center(child: Text('${s.error}'));
          if (!s.hasData) return const Center(child: CircularProgressIndicator());
          final (:named, :inside) = s.data!;
          if (named.isEmpty && inside.isEmpty) return Empty(icon: LucideIcons.searchX, title: t('Nothing found'));
          return ListView.builder(
            itemCount: named.length + (inside.isEmpty ? 0 : inside.length + 1),
            itemBuilder: (context, i) {
              if (i < named.length) return _hit(context, named[i], last: i == named.length - 1);
              final k = i - named.length - 1;
              if (k < 0) return Padding(padding: const EdgeInsets.fromLTRB(Gap.screen, 18, Gap.screen, 6), child: Text(t('Inside files'), style: context.type.titleSmall));
              // Larger, and with the words around: a photo is known by its picture, not its name.
              return _hit(context, inside[k].node, around: inside[k].around, last: k == inside.length - 1);
            },
          );
        },
      );

  Widget _hit(BuildContext context, Node n, {String? around, required bool last}) => FileTile(
        divideAfter: !last,
        api: api,
        node: n,
        large: around != null,
        detail: around,
        onTap: () => kindOf(n) == Kind.audio && n.parentId != null ? _song(context, n) : open(n),
        action: n.parentId == null
            ? null
            : IconButton(
                tooltip: t('Show in folder'),
                icon: Icon(LucideIcons.folderOpen, size: 19, color: context.kb.faint),
                // Over the search, not in its place: back comes to it, its words and what it found
                // (the owner, 2026-12-09).
                onPressed: () => reveal(n),
              ),
      );
}

class Pill extends StatelessWidget {
  const Pill({super.key, required this.text});
  final String text;
  @override
  Widget build(BuildContext context) => Container(
        padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 9),
        decoration: BoxDecoration(color: context.kb.accent, borderRadius: BorderRadius.circular(20)),
        child: Text(text, style: context.type.labelLarge?.copyWith(color: context.kb.onAccent)),
      );
}

/// Says a file has a heart, in the other corner from the phone's mark, as small.
class FavoriteMark extends StatelessWidget {
  const FavoriteMark({super.key, required this.node, this.small = false});
  final Node node;
  final bool small;
  @override
  Widget build(BuildContext context) => ListenableBuilder(
        listenable: Favorites.instance,
        builder: (c, _) => !Favorites.instance.of(node)
            ? const SizedBox()
            : Semantics(
                label: t('Favorite'),
                child: Container(
                  padding: EdgeInsets.all(small ? 2.5 : 3.5),
                  decoration: BoxDecoration(color: small ? c.kb.raised : Colors.black54, shape: BoxShape.circle),
                  child: Icon(Icons.favorite, size: small ? 9 : 12, color: const Color(0xFFE5484D)), // filled, as the web's
                ),
              ),
      );
}

/// Says a file is on this phone: kept or saved, so it opens without a connection.
class OnPhoneMark extends StatelessWidget {
  const OnPhoneMark({super.key, required this.node, this.boxed = false, this.small = false, this.copyOnly = false});
  final Node node;
  final bool boxed; // over a picture
  final bool small; // over the small picture of a row
  final bool copyOnly;
  @override
  Widget build(BuildContext context) => ListenableBuilder(
        listenable: Offline.instance,
        builder: (c, _) {
          final coming = Offline.instance.progress[node.id];
          if (coming != null) return Semantics(label: t('Coming to this phone'), child: SizedBox.square(dimension: small ? 13 : 15, child: CircularProgressIndicator(strokeWidth: 2, value: coming, color: boxed ? Colors.white : c.kb.accent, backgroundColor: boxed ? Colors.white24 : c.kb.raised)));
          if (!(copyOnly ? Offline.instance.hasCopy(node) : Offline.instance.onPhone(node))) return const SizedBox();
          // Small, in a corner: the picture is what the row is for.
          final mark = Semantics(label: t('On this phone'), child: Icon(LucideIcons.smartphone, size: small ? 9 : 12, color: boxed ? (small ? c.kb.onAccent : Colors.white) : c.kb.accent));
          return boxed ? Container(padding: EdgeInsets.all(small ? 2.5 : 3.5), decoration: BoxDecoration(color: small ? c.kb.accent : Colors.black54, shape: BoxShape.circle), child: mark) : mark;
        },
      );
}
