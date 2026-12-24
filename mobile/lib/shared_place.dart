import 'api.dart';
import 'i18n.dart';
import 'names.dart' show serverName;

// Where a backup goes is kept as text: a path below My files ("Phone/Signal"), or a folder someone shares with this
// person (ADR 0080), by its id, as nothing above it can be seen: "shared:ID:Family › 2026/WhatsApp", the names only to
// be read, and after the first / folders below it.

final _shared = RegExp(r'^shared:([0-9A-Za-z-]{1,64}):([^/]+)((?:/[^/]+)*)$');

class SharedPlace {
  const SharedPlace(this.id, this.label, this.below);
  final String id, label;
  final List<String> below;

  /// Null: a path below My files.
  static SharedPlace? of(String place) {
    final m = _shared.firstMatch(place);
    return m == null ? null : SharedPlace(m[1]!, m[2]!, [for (final p in m[3]!.split('/')) if (p.isNotEmpty) p]);
  }

  /// The same place without what is [below] it.
  String get top => 'shared:$id:$label';
}

/// The folder [id], of which the names from the shared one down are [path] ("Family / 2026" or "Family/2026"), and
/// [below] it a folder that is made when needed.
String sharedPlace(String id, String path, {String? below}) =>
    'shared:$id:${path.split('/').map((p) => p.trim()).where((p) => p.isNotEmpty).join(' › ')}${below == null ? '' : '/${serverName(below.replaceAll('/', '-'))}'}';

/// [place] if it is among my own files: what is locked never goes to where others are.
String? ownPlace(String? place) => place == null || SharedPlace.of(place) != null ? null : place;

/// A place in words.
String placeText(String place) => switch (SharedPlace.of(place)) {
      final p? => [t('Shared with me'), p.label, ...p.below].join(' › '),
      _ => [t('My files'), ...place.split('/').where((p) => p.isNotEmpty)].join(' › '),
    };

/// Whether the shared folder of [place] is not there for this person any more: no longer shared, or in the trash. A
/// server that does not answer says nothing of that.
Future<bool> shareEnded(Api api, SharedPlace place) async {
  try {
    await api.node(place.id);
    return false;
  } on ApiError catch (e) {
    return e.status == 404 || e.status == 403;
  } on Exception {
    return false;
  }
}

/// What is in a shared folder already: by name, and only the same bytes count. Among my own files the server is asked
/// for the bytes wherever they are (ADR 0065); here somebody else is to see them, so only this folder counts.
class InShared {
  InShared(this.api);
  final Api api;
  final _lists = <String, Future<Map<String, Node>>>{};

  Future<String?> find(String folder, String name, int size, Future<String> Function() sum) async {
    final list = await (_lists[folder] ??= api.children(folder).then((l) => {for (final n in l) if (!n.isDir) n.name.toLowerCase(): n}));
    final n = list[serverName(name).toLowerCase()];
    if (n == null || n.size != size) return null;
    try {
      return (await api.sha256(n.id)).$1 == await sum() ? n.id : null;
    } on ApiError catch (e) {
      if (e.status == 404) return null; // gone meanwhile, or a server from before 0.9.1: it is sent, and is there once (ADR 0076)
      rethrow;
    }
  }
}
