import 'dart:async';

import 'package:flutter/foundation.dart';

import 'free_up_core.dart';
import 'phone_media.dart';
import 'ui/widgets.dart' show Kind, kindOfName;

/// Something that takes room on this phone. [safe]: KeptBox has it, by what was written down as it went there; that is
/// for showing it, and it is compared with the file itself before it goes (ADR 0095).
class SpaceItem {
  SpaceItem.photo(PhonePhoto p, this.node)
      : key = 'media:${p.asset}',
        name = p.name,
        size = p.size,
        when = p.when.millisecondsSinceEpoch,
        kind = p.video ? Kind.video : Kind.image,
        photo = p,
        file = null;
  SpaceItem.file(PhoneFile f)
      : key = f.key,
        name = f.name,
        size = f.size,
        when = f.when,
        kind = f.isVideo ? Kind.video : kindOfName(f.name),
        photo = null,
        node = null,
        file = f;
  final String key, name;
  final int size, when;
  final Kind kind;
  final PhonePhoto? photo;
  final PhoneFile? file; // saved from KeptBox, or in a backed-up folder
  final String? node; // KeptBox's own of this photo
  bool get safe => file != null || node != null;
}

/// All of it, kept while the app runs: a page that shows it has it at once and nothing is read through to open one (the
/// owner, 2026-12-24: two minutes of reading and comparing before anything could be chosen, and the same again after
/// every delete). What the phone's own list and the backup's notes say is enough to show; the files are compared when
/// they are chosen.
class PhoneSpace extends ChangeNotifier {
  PhoneSpace([this.phone]);
  static PhoneSpace instance = PhoneSpace(); // tests put their own here

  /// Downloads and backed-up folders; none: photos and films alone.
  FreeUpPhone? phone;

  var all = <SpaceItem>[];
  int version = 0; // another list
  bool looking = false, denied = false, looked = false;
  int _look = 0;
  final _gone = <String>{}; // deleted since the look under way began

  int get safeBytes => _bytes(true);
  int get safeCount => all.where((i) => i.safe).length;
  int _bytes(bool safe) => all.fold(0, (n, i) => i.safe == safe ? n + i.size : n);

  /// The first time shows what there is as it comes; later the old list stays until the new one is whole.
  Future<void> look({bool ask = false}) async {
    if (looking) return;
    final mine = ++_look, first = !looked, out = <SpaceItem>[];
    looking = true;
    _gone.clear();
    scheduleMicrotask(notifyListeners); // a page asks while it is built itself, and the one below it listens too
    final since = Stopwatch()..start();
    void show({bool whole = false}) {
      if (mine != _look || !whole && (!first || since.elapsedMilliseconds < 300 && version > 0)) return;
      since.reset();
      all = [for (final i in out) if (!_gone.contains(i.key)) i];
      version++;
      notifyListeners();
    }

    try {
      final library = PhoneLibrary.instance;
      denied = !await library.access(ask: ask);
      if (!denied) {
        final status = await PhotoStatus.read();
        final had = <String>{}; // a photo that comes meanwhile pushes others onto the next page
        Future<void> read(bool video) async {
          for (PhonePhoto? last;;) {
            final page = await library.page(video, null, last, 500);
            if (mine != _look || page.isEmpty || page.last.asset == last?.asset) return;
            out.addAll([for (final p in page) if (p.size > 0 && had.add(p.asset)) SpaceItem.photo(p, status.nodeOf(p.asset, p.size))]);
            last = page.last;
            show();
          }
        }

        await Future.wait([read(true), read(false)]); // films first: they are what one looks for
      }
      if (phone case final phone?) {
        show(whole: first);
        // A folder of pictures is in the phone's own list too: once is enough, as the one that is known to be in KeptBox.
        final files = {for (final f in await phone.files()) if (f.size > 0) '${f.name}|${f.size}': f};
        for (final (n, i) in out.indexed) {
          final same = files.remove('${i.name}|${i.size}');
          if (same != null && !i.safe) out[n] = SpaceItem.file(same);
        }
        out.addAll(files.values.map(SpaceItem.file));
      }
      if (mine == _look) looked = true;
    } on Exception {
      // What was found stays.
    }
    if (mine != _look) return;
    looking = false;
    show(whole: true);
  }

  /// These are not there any more: nothing is looked through again for that.
  void took(Set<String> keys) {
    if (keys.isEmpty) return;
    _gone.addAll(keys);
    all = [for (final i in all) if (!keys.contains(i.key)) i];
    version++;
    notifyListeners();
  }

  /// After signing out: which of them are in KeptBox is that person's.
  void forget() {
    _look++;
    all = [];
    looking = looked = denied = false;
    version = 0;
    notifyListeners();
  }
}
