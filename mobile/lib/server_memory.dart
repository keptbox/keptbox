import 'package:shared_preferences/shared_preferences.dart';

import 'album_state.dart';
import 'api.dart';
import 'backup_log.dart';
import 'backup_monitor.dart' show cameraOldReceiptsKey, cameraRecentKey;
import 'camera_backup.dart';
import 'folder_backup.dart';
import 'phone_albums.dart';
import 'phone_copies.dart';
import 'phone_match.dart';
import 'photo_news.dart';
import 'photo_timeline.dart' show PhotoMarks;

/// What became of the server since this phone last wrote something down of it.
enum Since {
  /// As it was, with what came to it since; or it cannot say.
  same,

  /// It was put back from a backup: what came after that is lost there.
  back,

  /// Another one at the same address: set up anew, or another account.
  other,
}

/// The phone writes down what it sent, and does not send it again: that is true of the server as it was then. A backup put back
/// there, or a server set up anew at the same address, has not got all of it, and the phone said "backed up" of photos that were
/// nowhere (ADR 0138). So with each run goes the last mark the server gave (ADR 0108), and it says whether it is still past it.
class ServerMemory {
  ServerMemory(this.api, this.rootId);
  final Api api;
  final String rootId;

  // Gone with the account, as all that begins so (forgetPhone).
  static const rootKey = 'backup-root', markKey = 'backup-mark';

  /// In a long run the mark is taken anew this often: what goes between two of them could be lost unnoticed.
  static Duration often = const Duration(minutes: 2);

  final _since = Stopwatch()..start();
  bool _wrote = false, _asking = false;

  /// Asks the server, and has the phone forget what is not true of it any more. Whatever fails leaves the mark as it was: the next
  /// run asks again. Never in the way of a backup.
  Future<Since> check(Phone phone, FolderPhone folders) async {
    final p = await SharedPreferences.getInstance();
    try {
      final root = p.getString(rootKey);
      if (root != null && root != rootId) {
        await _anew(p, phone, folders);
        await p.remove(markKey);
        await p.setString(rootKey, rootId);
        await BackupLog.add('another server at this address: all is looked at again');
        await _take(p, await api.mark(null));
        return Since.other;
      }
      final now = await api.mark(p.getString(markKey));
      if (root == null) await p.setString(rootKey, rootId);
      if (now?.wentBack ?? false) {
        final lost = await _lost(phone, folders);
        await BackupLog.add('the server is as it was some time ago: $lost photos are looked at again, and the folders');
        await _take(p, now);
        return Since.back;
      }
      await _take(p, now);
    } on Cancelled {
      // Stopped: what follows hears it too.
    } on Object catch (e) {
      await BackupLog.error('asking whether the server went back', e);
    }
    return Since.same;
  }

  static Future<void> _take(SharedPreferences p, ServerMark? now) async {
    if (now != null && now.mark.isNotEmpty) await p.setString(markKey, now.mark);
  }

  /// Something was written down of the server: from time to time its mark is taken for that, too.
  void wrote() {
    _wrote = true;
    if (_since.elapsed >= often && !_asking) keep();
  }

  /// Takes the newest mark for what was written down. Not when the server went back meanwhile: the next run is to find that out.
  Future<void> keep() async {
    if (!_wrote || _asking) return;
    _asking = true;
    _since.reset();
    try {
      final p = await SharedPreferences.getInstance(), now = await api.mark(p.getString(markKey));
      if (now != null && !now.wentBack) await _take(p, now);
      _wrote = false;
    } on Object {
      // The next run asks.
    } finally {
      _asking = false;
    }
  }

  // Nothing that was written down is of this server. The choices stay: which albums and folders, where to and when.
  Future<void> _anew(SharedPreferences p, Phone phone, FolderPhone folders) async {
    await phone.markSent({});
    await phone.savePlaceIds({});
    await folders.savePlaceIds({});
    await folders.saveSeen({});
    await PhoneMatch.instance.forget(); // before what it writes down
    await PhoneCopies.instance.forget();
    await PhotoMarks.instance.forget();
    await p.setStringList(cameraRecentKey, const []);
    await p.setStringList(cameraOldReceiptsKey, const []); // there, and empty: the list above is not read into it once more
    await lookAnew();
  }

  // Of the photos only those the server never had, as far as it knows, go again: what somebody deleted there stays deleted. Of a
  // folder's files the phone has no ids: all are compared with what lies there, by name, length and date, and sent if they do not.
  Future<int> _lost(Phone phone, FolderPhone folders) async {
    final sent = await phone.sent(), still = await stillThere(api, sent, await PhoneCopies.instance.assets(), never: true);
    final lost = sent.difference(still);
    await albumsWentBack(api, rootId, lost);
    if (lost.isNotEmpty) {
      await lookAnew(); // before they are taken off: a run cut off after this looks at all the next time
      await phone.markSent(still);
    }
    final seen = await folders.seen(), before = seen.length;
    await forgetWentBack(api, seen);
    if (seen.length < before) await folders.saveSeen(seen);
    return lost.length;
  }
}
