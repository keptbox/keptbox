import 'package:flutter/foundation.dart';

import 'api.dart';
import 'pool.dart';

/// What was added up before, in the app's own folder: it names the files of the phone.
const sumsName = 'free-up-sums.json';

/// A file on this phone that could go, once it is known to be safe on the server.
class PhoneFile {
  PhoneFile({required this.key, required this.name, this.size = 0, this.isVideo = false, this.place = '', this.when = 0});
  final String key, name;
  final int when; // when it was taken or changed, in milliseconds; 0 unknown (K903)
  final bool isVideo;
  final String place; // the watched folder it is in, if any
  int size;
}

/// What the phone has to offer for this; apart, so that the rules below can be tried without one.
abstract class FreeUpPhone {
  /// Everything that may go; [counting] hears how many were found so far, as the phone is looked through
  /// (K903): with thousands of photos that took half a minute with nothing said.
  Future<List<PhoneFile>> files({void Function(int found)? counting});

  /// What is in the file, and how long it is. Null if it cannot be read. Without [fresh] a sum made
  /// earlier of the same version will do: that is for looking through. What is about to go is read now.
  Future<({String sha256, int size})?> read(PhoneFile f, {bool fresh = true});

  /// How long the phone says these are now, by key; one it says nothing of, or does not know yet, is left out. Quick, unlike [read].
  Future<Map<String, int>> stamps(List<PhoneFile> files);

  /// Deletes them, asking whatever the phone asks. Answers with the keys of those really gone: going
  /// back in the phone's own question leaves everything where it was.
  Future<Set<String>> delete(List<PhoneFile> files);
}

/// One that keeps what it added up for the next look, until it is told to forget.
abstract interface class KeepsSums {
  void forget();
}

class SafeFile {
  SafeFile(this.file, this.sha256, this.serverId);
  final PhoneFile file;
  final String sha256, serverId;
}

class Freed {
  Freed(this.deleted, this.bytes, this.kept);
  final int deleted, bytes;
  final int kept; // chosen, and still there: it changed, or the phone or the person said no
}

/// Finds what is safe to delete from the phone, and deletes it. The one rule: a file goes only if the
/// server has just said it holds these very bytes, and the phone has just read these very bytes.
class FreeUp {
  FreeUp(this.api, this.phone);
  final Api api;
  final FreeUpPhone phone;

  // The server may have to read each from its disk the first time.
  static const batchFiles = 60, batchBytes = 1 << 30, readers = 4;

  Future<List<SafeFile>> _ask(List<(PhoneFile, String)> batch, {bool known = false}) async {
    final found = await api.verifyContents([for (final (f, sum) in batch) (sha256: sum, size: f.size)], known: known);
    final byContent = {for (final c in found) (c.sha256, c.size): c.id};
    return [
      for (final (f, sum) in batch)
        if (byContent[(sum, f.size)] case final id?) SafeFile(f, sum, id),
    ];
  }

  /// Looks through the phone. [onFound] hears of each batch as the server answers it.
  Future<void> find({void Function(int done, int total)? onProgress, void Function(List<SafeFile>)? onFound, bool Function()? stop, void Function(int found)? onListing}) async {
    final all = await phone.files(counting: onListing);
    var batch = <(PhoneFile, String)>[], bytes = 0, done = 0;
    Future<void> flush() async {
      if (batch.isEmpty) return;
      final asking = batch;
      batch = [];
      bytes = 0;
      final safe = await _ask(asking, known: true);
      if (safe.isNotEmpty) onFound?.call(safe);
    }

    onProgress?.call(0, all.length);
    // A few at a time: reading is what takes long, and a phone has the cores.
    await eachAtOnce(all, readers, (f) async {
      final now = await phone.read(f, fresh: false);
      if (now != null && now.size > 0) {
        f.size = now.size;
        batch.add((f, now.sha256));
        bytes += now.size;
      }
      onProgress?.call(++done, all.length);
      if (batch.length >= batchFiles || bytes >= batchBytes) await flush();
    }, stop: stop);
    if (!(stop?.call() ?? false)) await flush();
  }

  /// Everything is checked once more first, on both sides: minutes may have passed. If the server cannot
  /// be asked this throws, and nothing has gone.
  Future<Freed> delete(List<SafeFile> chosen, {void Function(int done, int total)? onProgress}) async {
    final still = <SafeFile>[];
    var batch = <(PhoneFile, String)>[], bytes = 0, done = 0;
    Future<void> flush() async {
      if (batch.isEmpty) return;
      still.addAll(await _ask(batch));
      batch = [];
      bytes = 0;
    }

    onProgress?.call(0, chosen.length);
    final before = await phone.stamps([for (final s in chosen) s.file]);
    for (final s in chosen) {
      final now = await phone.read(s.file);
      if (now != null && now.sha256 == s.sha256 && now.size == s.file.size) {
        batch.add((s.file, s.sha256));
        bytes += now.size;
      }
      onProgress?.call(++done, chosen.length);
      if (batch.length >= batchFiles || bytes >= batchBytes) await flush();
    }
    await flush();
    // Reading them all takes minutes: one edited since it was read stays.
    final now = still.isEmpty ? before : await phone.stamps([for (final s in still) s.file]);
    still.removeWhere((s) => switch ((before[s.file.key], now[s.file.key])) { (final was?, final is_?) => was != is_, _ => false });
    if (still.isEmpty) return Freed(0, 0, chosen.length);
    final gone = await phone.delete([for (final s in still) s.file]);
    final really = still.where((s) => gone.contains(s.file.key));
    return Freed(really.length, really.fold<int>(0, (n, s) => n + s.file.size), chosen.length - really.length);
  }
}

/// A look through the phone that goes on when the page is left, and is there when one comes back.
class FreeUpFinder extends ChangeNotifier {
  FreeUpFinder(this.work);
  final FreeUp work;
  final safe = <SafeFile>[];
  int done = 0, total = 0;
  int listed = 0; // found on the phone so far, while it is looked through (K903)
  bool looking = false;
  Object? problem;
  bool _over = false;

  static final _running = <bool, FreeUpFinder>{};

  /// The look going on, or finished, of this sign-in; one of another is never shown. [foldersOnly]: which.
  static FreeUpFinder running(Api api, FreeUpPhone Function() phone, {required bool foldersOnly}) {
    final had = _running[foldersOnly], at = had?.work.api;
    if (had != null && (identical(at, api) || (at!.base == api.base && at.token == api.token))) return had;
    had?.end();
    return _running[foldersOnly] = FreeUpFinder(FreeUp(api, phone()));
  }

  /// After signing out: what was found is that person's, and so is what was added up.
  static void forgetAll() {
    for (final f in _running.values) {
      f.end();
    }
    _running.clear();
  }

  void end() {
    _over = true;
    safe.clear();
    done = total = listed = 0;
    if (work.phone case final KeepsSums p) p.forget();
  }

  Future<void> start() async {
    if (looking || _over) return;
    looking = true;
    problem = null;
    safe.clear();
    done = total = listed = 0;
    notifyListeners();
    try {
      await work.find(
        stop: () => _over,
        onListing: (n) {
          if (_over) return;
          listed = n;
          notifyListeners();
        },
        onProgress: (d, a) {
          if (_over) return;
          done = d;
          total = a;
          notifyListeners();
        },
        onFound: (some) {
          if (_over) return;
          safe.addAll(some);
          notifyListeners();
        },
      );
    } on Exception catch (e) {
      problem = e;
    }
    looking = false;
    notifyListeners();
  }
}
