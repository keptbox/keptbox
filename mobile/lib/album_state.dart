import 'package:shared_preferences/shared_preferences.dart';

import 'api.dart';
import 'camera_backup.dart';

/// How much of a phone album is backed up: [there] of [all] that are to go.
typedef AlbumState = ({int all, int there});

/// Counts by the phone's own list of what went, without opening a photo. Videos count only where they are to go
/// ([rules]), and what is in the locked folder ([locked]) is no business of the backup.
Future<AlbumState> albumState(Album album, {required Set<String> sent, required Set<String> locked, required MediaRules rules}) async {
  final items = [
    for (final (:id, :isVideo) in await album.ids?.call() ?? [for (final m in await album.media()) (id: m.id, isVideo: m.isVideo)])
      if ((!isVideo || rules.videos) && !locked.contains(id)) id,
  ];
  return (all: items.length, there: items.where(sent.contains).length);
}

const checkAgainKey = 'camera-check-again';

/// Of these photos, those the backup sent as they are now. A photo edited and saved over itself keeps the phone's number for
/// it, and "sent" would be said of what it was before: it goes again, and what was sent stays an own file. [receipts]: how long
/// each was as it went, every time; [now]: how long it is. What is not known of either stays as it is.
Set<String> notEdited(Set<String> sent, Iterable<({String asset, int size})> receipts, Map<String, int> now) {
  final went = <String, Set<int>>{};
  for (final r in receipts) {
    (went[r.asset] ??= {}).add(r.size);
  }
  return {
    for (final id in sent)
      if ((now[id] ?? 0) <= 0 || went[id] == null || went[id]!.any((s) => s < 0 || s == now[id])) id,
  };
}

/// The person asked for every photo to be looked at again: the next run begins with [stillThere].
Future<void> askCheckAgain() async => (await SharedPreferences.getInstance()).setBool(checkAgainKey, true);

/// Of [sent], those the server has now, by what it was given for each ([receipts]: the phone's id, the server's). The others are
/// compared by their bytes in the run that follows, wherever they may be there, and sent if they are nowhere (ADR 0065).
Future<Set<String>> stillThere(Api api, Set<String> sent, Map<String, String> receipts) async {
  final nodes = {for (final id in sent) ?receipts[id]}.toList(), gone = <String>{};
  for (var i = 0; i < nodes.length; i += 500) {
    try {
      gone.addAll(await api.goneOf(nodes.skip(i).take(500).toList()));
    } on ApiError catch (e) {
      if (e.status == 404 || e.status == 405) return {}; // a server from before this question: all are compared
      rethrow;
    }
  }
  return {
    for (final id in sent)
      if (receipts[id] case final node? when !gone.contains(node)) id,
  };
}
