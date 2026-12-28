// Sets the app up for iOS's background backup to be tried by hand (ADR 0088): signed in, one folder (of the
// app's own, kept through the debug-only hook) with a new file in it, photos off, and iOS asked for its task.
// It does not end the app: on a phone the task is then started from the debugger; on the simulator, which
// has no BGTaskScheduler, KEPT_RUN_NOW runs the same in a background engine. Then the file is looked for on
// the server.
// See tools/ios/README.md, "The backup in the background". Run as an app, not with `flutter test`, which
// would remove it at the end:
//   flutter build ios --simulator --debug -t integration_test/background_ios_test.dart --dart-define=KEPT_SERVER=…
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:integration_test/integration_test.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/folder_backup.dart';
import 'package:keptbox/phone.dart';
import 'package:keptbox/session.dart';
import 'package:keptbox_folders/keptbox_folders.dart';
import 'package:path_provider/path_provider.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:workmanager/workmanager.dart';

const server = String.fromEnvironment('KEPT_SERVER', defaultValue: 'http://127.0.0.1:18080');
const user = String.fromEnvironment('KEPT_USER', defaultValue: 'robin');
const password = String.fromEnvironment('KEPT_PASSWORD', defaultValue: 'correct horse battery');

void main() {
  IntegrationTestWidgetsFlutterBinding.ensureInitialized();
  if (!Platform.isIOS) return;

  testWidgets('ready for a backup in the background', semanticsEnabled: false, (tester) async {
    final api = Api(server);
    await api.login(user, password);
    await Session().save(api);
    await useAccount(user);
    final dir = Directory('${(await getApplicationDocumentsDirectory()).path}/KBBackground');
    await dir.create(recursive: true);
    final name = 'kb-bg-${DateTime.now().millisecondsSinceEpoch}.txt';
    await File('${dir.path}/$name').writeAsString('sent by iOS in the background');
    final kept = (await const MethodChannel('keptbox/folders').invokeMapMethod<String, dynamic>('keepForTest', {'path': dir.path}))!;
    for (final f in await watchedFolders()) {
      await removeFolder(f);
    }
    final added = (await addFolder(PickedFolder(kept['uri'] as String, kept['name'] as String))).single;
    await updateFolder(added.uri, (now) => now.copyWith(wifiOnly: false));
    await (await SharedPreferences.getInstance()).setBool(enabledKey, false);
    await scheduleBackup();
    // The simulator has no BGTaskScheduler (it refuses every request): with KEPT_RUN_NOW the same Dart runs
    // at once in a background engine of its own, through workmanager's one-off task, under iOS's task name.
    if (const bool.fromEnvironment('KEPT_RUN_NOW')) await Workmanager().registerOneOffTask('$iosBackupTask.now', iosBackupTask);
    // ignore: avoid_print
    print('KB-BG-READY ${added.dest}/$name');
  });
}
