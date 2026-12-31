import 'package:shared_preferences/shared_preferences.dart';

import 'api.dart';
import 'camera_backup.dart';
import 'phone_copies.dart';
import 'phone_media.dart' show PhotoStatus;

/// How much of a phone album is backed up: [there] of [all] that are to go.
typedef AlbumState = ({int all, int there});

/// Counts by the phone's own list of what went, without opening a photo. Videos count only where they are to go
/// ([rules]), and what is in the locked folder ([locked]) is no business of the backup.
Future<AlbumState> albumState(Album album, {required Set<String> sent, required Set<String> locked, required MediaRules rules}) async {
  final items = [
    for (final (:id, :isVideo, :taken) in await album.ids?.call() ?? [for (final m in await album.media()) (id: m.id, isVideo: m.isVideo, taken: m.taken)])
      // One older than the date is not missing; one that went before the date was set is there.
      if ((rules.wants(isVideo, taken) || ((!isVideo || rules.videos) && sent.contains(id))) && !locked.contains(id)) id,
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

/// How long each photo was, every time one went. What a page goes by has the last of each server file only, and two photos
/// of the phone can be one file there: the first of them, edited, never went again.
Future<List<PhotoReceipt>> lengthsSent() async => [...(await PhotoStatus.read()).links.values, ...await PhoneCopies.instance.went()];

/// Of the photos that went before, those that are another picture now: of none of the lengths that went. [among]: only these are
/// asked about; null: all. Told by what was written down when they went, so that it holds until the new one has gone too.
Future<Set<String>> editedSince(Set<String>? among, Future<Map<String, int>> Function(List<String>) sizes) async {
  final receipts = await lengthsSent();
  final went = {for (final r in receipts) if (among == null || among.contains(r.asset)) r.asset};
  return went.isEmpty ? const {} : went.difference(notEdited(went, receipts, await sizes(went.toList())));
}

/// The person asked for every photo to be looked at again: the next run begins with [stillThere].
Future<void> askCheckAgain() async => (await SharedPreferences.getInstance()).setBool(checkAgainKey, true);

/// Of [sent], those the server has now, by what it was given for each ([receipts]: the phone's id, the server's). The others are
/// compared by their bytes in the run that follows, wherever they may be there, and sent if they are nowhere (ADR 0065). [never]: of
/// those that are gone only the ones the server never had count, after a backup was put back there (ADR 0138).
Future<Set<String>> stillThere(Api api, Set<String> sent, Map<String, String> receipts, {bool never = false}) async {
  final nodes = {for (final id in sent) ?receipts[id]}.toList(), gone = <String>{};
  for (var i = 0; i < nodes.length; i += 500) {
    try {
      final part = nodes.skip(i).take(500).toList();
      gone.addAll(await (never ? api.neverHad(part) : api.goneOf(part)));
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
