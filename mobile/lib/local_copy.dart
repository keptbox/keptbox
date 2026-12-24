import 'dart:io';

import 'api.dart';
import 'locked_phone.dart';
import 'offline.dart';
import 'phone_copies.dart';
import 'transfers.dart';

/// What the phone has of a server file, to open without the network and without spending it: a copy
/// kept offline, one saved to Downloads, or a file of the phone's own (a photo it took, a song it
/// has) of the same name and size. Null when it has none.
Future<File?> localCopy(Node n) async {
  if (n is LockedCopy) return n.file; // in the locked folder, and on this phone
  if (n.isDir || n.locked) return null;
  if (Offline.instance.fileOf(n) case final kept?) return kept;
  if (Offline.instance.hasCopy(n)) {
    try {
      for (final s in await SavedFiles.all(includeChosen: true)) {
        if (!s.matches(n)) continue;
        if (await SavedFiles.path(s) case final at?) return File(at);
      }
    } catch (_) {
      // Not on a phone, or Android would not say: the phone's own copy may still be found.
    }
  }
  return PhoneCopies.instance.fileOf(n);
}

/// Of a list, those the phone has, or is likely to: kept, saved, or known as the phone's own. Cheap,
/// for a whole folder; [localCopy] says for sure of one.
Future<List<Node>> onThePhone(List<Node> nodes) async {
  final known = await PhoneCopies.instance.knownIds();
  return [for (final n in nodes) if (Offline.instance.onPhone(n) || known.contains(n.id)) n];
}
