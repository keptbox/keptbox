import 'dart:async';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/backup_monitor.dart';

/// Whatever shows a backup looks at its lock, and the phone's folder for it is not there in a test. Each test
/// file has one of its own, with no run in it; those about the lock put theirs.
Future<void> testExecutable(FutureOr<void> Function() testMain) async {
  final dir = Directory.systemTemp.createTempSync('keptbox-lock');
  lockFile = () async => File('${dir.path}/backup.lock');
  tearDownAll(() => dir.deleteSync(recursive: true));
  await testMain();
}
