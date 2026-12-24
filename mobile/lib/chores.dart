import 'package:flutter/foundation.dart';

enum ChoreKind { trash, restore, move, copy, emptyTrash, clean }

/// Something the app does to many files at once that is no transfer: deleting, moving, copying, comparing.
class Chore {
  Chore(this.kind, this.total, {this.stop});
  final ChoreKind kind;
  final int total; // 0: not known
  final VoidCallback? stop;
  int done = 0;
  final began = DateTime.now();
}

/// What is being done to the files, for the Jobs page (ADR 0067): it goes on when its page is left, and there it is seen.
class Chores extends ChangeNotifier {
  static final instance = Chores();
  final going = <Chore>[];

  /// Shows [work] as long as it runs; [work] tells how far it is.
  Future<T> run<T>(ChoreKind kind, int total, Future<T> Function(void Function(int done) tell) work, {VoidCallback? stop}) async {
    final c = Chore(kind, total, stop: stop);
    going.add(c);
    notifyListeners();
    try {
      return await work((done) {
        c.done = done;
        notifyListeners();
      });
    } finally {
      going.remove(c);
      notifyListeners();
    }
  }
}
