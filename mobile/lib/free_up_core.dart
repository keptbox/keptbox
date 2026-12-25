import 'api.dart';

/// What versions up to 0.10.0 added up, in the app's own folder: it names the files of the phone.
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
  /// What may go, by what was written down when it came or went; nothing is read for it.
  Future<List<PhoneFile>> files();

  /// What is in the file now, and how long it is. Null if it cannot be read.
  Future<({String sha256, int size})?> read(PhoneFile f);

  /// How long the phone says these are now, by key; one it says nothing of, or does not know yet, is left out. Quick, unlike [read].
  Future<Map<String, int>> stamps(List<PhoneFile> files);

  /// Deletes them, asking whatever the phone asks. Answers with the keys of those really gone: going
  /// back in the phone's own question leaves everything where it was.
  Future<Set<String>> delete(List<PhoneFile> files);
}


class Freed {
  Freed(this.gone, this.bytes, this.kept);
  final Set<String> gone;
  int get deleted => gone.length;
  final int bytes;
  final int kept; // chosen, and still there: it changed, or the phone or the person said no
}

/// Deletes files from the phone that are safe on the server. The one rule: a file goes only if the
/// server has just said it holds these very bytes, and the phone has just read these very bytes.
class FreeUp {
  FreeUp(this.api, this.phone);
  final Api api;
  final FreeUpPhone phone;

  // The server may have to read each from its disk the first time.
  static const batchFiles = 60, batchBytes = 1 << 30, readers = 4;

  Future<List<(PhoneFile, String)>> _ask(List<(PhoneFile, String)> batch) async {
    final found = await api.verifyContents([for (final (f, sum) in batch) (sha256: sum, size: f.size)]);
    final held = {for (final c in found) (c.sha256, c.size)};
    return [for (final (f, sum) in batch) if (held.contains((sum, f.size))) (f, sum)];
  }

  /// If the server cannot be asked this throws, and nothing has gone.
  Future<Freed> delete(List<PhoneFile> chosen, {void Function(int done, int total)? onProgress}) async {
    final still = <(PhoneFile, String)>[];
    var batch = <(PhoneFile, String)>[], bytes = 0, done = 0;
    Future<void> flush() async {
      if (batch.isEmpty) return;
      still.addAll(await _ask(batch));
      batch = [];
      bytes = 0;
    }

    onProgress?.call(0, chosen.length);
    final before = await phone.stamps(chosen);
    for (final f in chosen) {
      final now = await phone.read(f);
      if (now != null && now.size > 0 && now.size == f.size) {
        batch.add((f, now.sha256));
        bytes += now.size;
      }
      onProgress?.call(++done, chosen.length);
      if (batch.length >= batchFiles || bytes >= batchBytes) await flush();
    }
    await flush();
    // Reading them all takes minutes: one edited since it was read stays.
    final now = still.isEmpty ? before : await phone.stamps([for (final (f, _) in still) f]);
    final same = <PhoneFile>[], gone = <String>{};
    for (final (f, sum) in still) {
      if ((before[f.key], now[f.key]) case (final was?, final is_?)) {
        if (was == is_) same.add(f);
      } else if ((await phone.read(f))?.sha256 == sum) {
        // The phone does not say, and it is for good: read once more, and gone before the next is looked at.
        gone.addAll(await phone.delete([f]));
      }
    }
    if (same.isNotEmpty) gone.addAll(await phone.delete(same));
    final really = [for (final (f, _) in still) if (gone.contains(f.key)) f];
    return Freed({for (final f in really) f.key}, really.fold<int>(0, (n, f) => n + f.size), chosen.length - really.length);
  }
}

