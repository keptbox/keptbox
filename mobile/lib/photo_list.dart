import 'dart:async';
import 'dart:math';

import 'api.dart';
import 'offline.dart';

/// The whole list of photos, or of videos, kept on the phone (ADR 0069): the page has its full length at once, wherever
/// one scrolls, and with no connection too. The server says a tag for each month; only a month with another tag than
/// here is read again, so opening the page costs one small request, however many photos there are.
class PhotoList {
  PhotoList(this.api, this.kind);
  static final _of = Expando<Map<String, PhotoList>>();
  static PhotoList of(Api api, String kind) => (_of[api] ??= {}).putIfAbsent(kind, () => PhotoList(api, kind));

  final Api api;
  final String kind; // images, videos

  /// The server is from before this: its list comes in parts, as one scrolls.
  bool old = false;

  List<ListedMonth>? _months;
  List<Node>? _all;
  Future<void>? _read;
  int _listed = Offline.instance.unlisted;
  Future<Object?> _turn = Future.value();

  static const _atOnce = 2000;
  String get _file => 'timeline-$kind';

  /// All of it, newest first; null while nothing is known of it.
  List<Node>? get all => _months == null || _listed != Offline.instance.unlisted ? null : _all ??= [for (final m in _months!) ...m.items];

  /// What was kept from last time, before anything is asked of the server.
  Future<List<Node>?> kept() async {
    if (_listed != Offline.instance.unlisted) {
      // Something went into the locked folder: what is in hand here still has it.
      _listed = Offline.instance.unlisted;
      _months = _all = _read = null;
    }
    await (_read ??= () async {
      final had = await Offline.instance.monthsKept(_file);
      _months ??= had;
    }());
    return all;
  }

  /// Asks the server what changed, and reads only that. True when the list is another one now.
  Future<bool> refresh() {
    final turn = _turn.then((_) => _refresh());
    _turn = turn.then<Object?>((_) => null, onError: (_) => null);
    return turn;
  }

  Future<bool> _refresh() async {
    if (old) return false;
    await kept();
    final listed = _listed;
    final List<({String month, String tag, int count})> index;
    try {
      index = await api.timeline(kind);
    } on ApiError catch (e) {
      if (e.status != 404) rethrow;
      old = true;
      return false;
    }
    final had = {for (final m in _months ?? const <ListedMonth>[]) m.month: m};
    final missing = [for (final m in index) if (had[m.month]?.tag != m.tag) m];
    if (_months != null && missing.isEmpty && had.length == index.length) return false;
    final parts = <List<String>>[];
    var room = 0;
    for (final m in missing) {
      if (parts.isEmpty || m.count > room) {
        parts.add([]);
        room = _atOnce;
      }
      parts.last.add(m.month);
      room -= m.count;
    }
    final got = <String, ListedMonth>{};
    for (var i = 0; i < parts.length; i += 3) {
      for (final months in await Future.wait([for (final p in parts.sublist(i, min(i + 3, parts.length))) api.timelineMonths(kind, p)])) {
        for (final m in months) {
          got[m.month] = m;
        }
      }
    }
    if (listed != Offline.instance.unlisted) return _refresh(); // read before something went into the locked folder
    // One that is gone since the index was read comes in neither: the next look finds it out.
    _months = [for (final m in index) ?(got[m.month] ?? (had[m.month]?.tag == m.tag ? had[m.month] : null))];
    _all = null;
    unawaited(Offline.instance.keepMonths(_file, _months!, read: listed));
    return true;
  }
}

/// A list kept as one array: first the months with their tags and counts, then the files, each as in every kept list,
/// so that what goes into the locked folder is taken out of this one too ([Offline.unlist]).
List<Object?> monthsToJson(List<ListedMonth> months) => [
      {'months': [for (final m in months) [m.month, m.tag, m.items.length]]},
      for (final m in months)
        for (final n in m.items) {...n.toJson(), 'month': m.month},
    ];

List<ListedMonth>? monthsFromJson(Object? j) {
  if (j is! List || j.isEmpty || j.first is! Map || (j.first as Map)['months'] is! List) return null;
  final items = <String, List<Node>>{};
  for (final n in j.skip(1)) {
    (items['${n['month']}'] ??= []).add(Node.fromJson(Map<String, dynamic>.from(n as Map)));
  }
  return [
    for (final [String month, String tag, int count] in (j.first as Map)['months'] as List)
      // Some were taken out of it here: read again.
      (month: month, tag: items[month]?.length == count ? tag : '', items: items[month] ?? const []),
  ];
}
