import 'dart:async';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/backup_monitor.dart';
import 'package:keptbox/waits.dart';

/// Whatever shows a backup looks at its lock, and the phone's folder for it is not there in a test. Each test
/// file has one of its own, with no run in it; those about the lock put theirs. The same with the phone's charger and
/// Wi-Fi, which a widget test would wait for without end.
Future<void> testExecutable(FutureOr<void> Function() testMain) async {
  final dir = Directory.systemTemp.createTempSync('keptbox-lock');
  lockFile = () async => File('${dir.path}/backup.lock');
  BackupMonitor.askPhone = () async => const PhoneNow(charging: true, wifi: true);
  tearDownAll(() => dir.deleteSync(recursive: true));
  await testMain();
}
