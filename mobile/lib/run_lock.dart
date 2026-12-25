import 'dart:io';
import 'dart:math';

/// Keeps two runs from going at once: the app's and the background task's are in separate isolates,
/// and both would send the same new photo. A file, because the lock of the file system does not work
/// between isolates of one process.
///
/// It says whose it is: the process, by its number and when it started, and the run. A run that died leaves it
/// behind, and one whose process is gone is dead at once, not after a while: the app closed in the middle of a
/// backup came back to one that seemed to go on, and waited for it (ADR 0031). Within the same process it is
/// dead when it has not been heard of for [stale]. Android's side reads it the same way (BackupRun.java).
class RunLock {
  RunLock(this.file);
  final File file;
  static const beat = Duration(seconds: 5), stale = Duration(seconds: 20);
  final String token = [for (var i = 0; i < 8; i++) Random.secure().nextInt(256).toRadixString(16).padLeft(2, '0')].join();

  /// This process, told from a later one that was given the same number.
  static final String process = '$pid ${_started()}';

  static String _started() {
    try {
      final stat = File('/proc/self/stat').readAsStringSync();
      return stat.substring(stat.lastIndexOf(')') + 2).split(' ')[19]; // the name before it may hold anything
    } on Object {
      return '0';
    }
  }

  static (DateTime, Stopwatch)? _ahead; // a time after now, and since when it is known

  static String? _read(File file) {
    try {
      return file.readAsStringSync().trim();
    } on FileSystemException {
      return null;
    }
  }

  /// Whether a run that is alive has it.
  static bool held(File file) {
    final who = _read(file);
    if (who == null) return false;
    if (who.isNotEmpty && !who.startsWith('$process ')) return false;
    try {
      final at = file.lastModifiedSync(), age = DateTime.now().difference(at);
      if (age > -beat) return age < stale;
      // The clock was set back since: the time says nothing then. It lives until it has stood still for as long.
      if (_ahead case (final seen, final since) when seen == at) return since.elapsed < stale;
      _ahead = (at, Stopwatch()..start());
      return true;
    } on FileSystemException {
      return false;
    }
  }

  /// Whether one is there whose run is dead.
  static bool left(File file) => file.existsSync() && !held(file);

  /// Takes it from whoever has it. A run that still lives sees that it is no longer its own, and ends.
  static void takeAway(File file) {
    try {
      file.deleteSync();
    } on FileSystemException {
      // Already gone.
    }
  }

  bool take() {
    for (var tries = 0; tries < 3; tries++) {
      try {
        file.createSync(exclusive: true);
        file.writeAsStringSync('$process $token', flush: true);
        return true;
      } on FileSystemException {
        if (!left(file)) return false;
        takeAway(file);
      }
    }
    return false;
  }

  bool get mine => _read(file) == '$process $token';

  /// The run is alive: called as it goes. False: another run has it now, and this one is to end.
  bool touch() {
    if (!mine) return false;
    try {
      file.setLastModifiedSync(DateTime.now());
    } on FileSystemException {
      // Only makes the lock look old sooner.
    }
    return true;
  }

  void release() {
    if (mine) takeAway(file);
  }
}
