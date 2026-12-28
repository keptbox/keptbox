import 'dart:convert';
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/camera_backup.dart';
import 'package:keptbox/folder_backup.dart';
import 'package:keptbox/phone.dart';
import 'package:shared_preferences/shared_preferences.dart';

/// What Android's side is told, to ask the server itself and to leave alone what has to wait for Wi-Fi (2026-12-27).
void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  Future<Map<Object?, Object?>> told(Map<String, Object> prefs, {Map<String, String> signedIn = const {}}) async {
    SharedPreferences.setMockInitialValues({enabledKey: true, ...prefs});
    FlutterSecureStorage.setMockInitialValues(signedIn);
    Map<Object?, Object?>? args;
    const channel = MethodChannel('keptbox/folders');
    final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(channel, (c) async {
      if (c.method == 'arm') args = c.arguments as Map<Object?, Object?>;
      return null;
    });
    addTearDown(() => messenger.setMockMethodCallHandler(channel, null));
    await armBackup();
    return args!;
  }

  test('both addresses of the server, home first; before any was saved, the one of the sign-in', () async {
    expect((await told({'connection-home': 'http://192.168.1.5:8044', 'connection-remote': 'https://kept.example/'}, signedIn: {'server': 'https://old.example'}))['addresses'],
        ['http://192.168.1.5:8044', 'https://kept.example']);
    expect((await told({}, signedIn: {'server': 'http://192.168.1.5:8044'}))['addresses'], ['http://192.168.1.5:8044']);
    expect((await told({'connection-home': 'http://192.168.1.5:8044', 'connection-remote': 'http://192.168.1.5:8044'}))['addresses'], ['http://192.168.1.5:8044'], reason: 'the same one is asked once');
    expect((await told({}))['addresses'], isEmpty, reason: 'not known: the run finds out');
  });

  test('whether anything may go on mobile data: photos, films that are backed up, or a folder', () async {
    String folder({required bool wifi, bool paused = false}) => jsonEncode(WatchedFolder('content://f', 'F', wifiOnly: wifi, paused: paused).toJson());
    expect((await told({}))['dataToo'], false, reason: 'Wi-Fi only, as it comes');
    expect((await told({wifiKey: false}))['dataToo'], true);
    await saveRules(await loadRules().then((r) => r.copyWith(photosOnData: false, videos: false, videosOnData: true)));
    expect((await loadRules()).onData, false, reason: 'films are not backed up at all');
    expect((await loadRules()).copyWith(videos: true).onData, true);
    expect((await told({'camera-folders': [folder(wifi: true)]}))['dataToo'], false);
    expect((await told({'camera-folders': [folder(wifi: false)]}))['dataToo'], true);
    expect((await told({'camera-folders': [folder(wifi: false, paused: true)]}))['dataToo'], false);
  });

  /// Taken on mobile data, for Wi-Fi only: the run stopped, and on Wi-Fi Android's side found nothing new and started nothing.
  test('what stopped for want of Wi-Fi is said, so that Wi-Fi starts it', () async {
    Future<Object?> left(BackupResult r) async {
      SharedPreferences.setMockInitialValues({});
      await saveLast(r);
      await noteWaitsWifi(r);
      final p = await SharedPreferences.getInstance();
      return (await told({for (final k in p.getKeys()) k: p.get(k)!}))['leftForWifi'];
    }

    expect((await told({}))['leftForWifi'], false);
    expect(await left(BackupResult()..sent = 3), false, reason: 'it ended in order');
    expect(await left(BackupResult()..stopped = 'wifi'..left = 2..waiting = 2), true);
    expect(await left(BackupResult()..stopped = 'data'..left = 2..waiting = 2), true, reason: 'the limit on mobile data');
    expect(await left(BackupResult()..sent = 1..waiting = 1..left = 1), true, reason: 'a film stays behind, the photos went');
    expect(await left(BackupResult()..stopped = 'paused'..left = 2), false, reason: 'the person stopped it');
    expect(await left(BackupResult()..stopped = 'unreachable'), false, reason: 'that is another wait');

    // A run of folders alone came after it, which waited for nothing: the photos still do. Not those at set times, which wait for theirs.
    Future<Object?> after(BackupTiming? timing) async {
      SharedPreferences.setMockInitialValues({});
      await savePhotoState(BackupResult()..stopped = 'wifi'..left = 2, DateTime.now());
      await noteWaitsWifi(BackupResult()..sent = 1);
      await saveCameraTiming(timing);
      final p = await SharedPreferences.getInstance();
      return (await told({for (final k in p.getKeys()) k: p.get(k)!}))['leftForWifi'];
    }

    expect(await after(null), true);
    expect(await after(const BackupTiming()), false);
  });

  /// Android's side holds new photos back after Stop, and has to know for how long (2026-12-27).
  test('when the person stopped it is said, and only while that holds', () async {
    final at = DateTime(2026, 12, 27, 20);
    Future<Object?> after(BackupResult r, {BackupTiming? timing}) async {
      SharedPreferences.setMockInitialValues({});
      await savePhotoState(r, at);
      await saveCameraTiming(timing);
      final p = await SharedPreferences.getInstance();
      return (await told({for (final k in p.getKeys()) k: p.get(k)!}))['stoppedAt'];
    }

    expect((await told({})).containsKey('paused'), false);
    expect(await after(BackupResult()..stopped = 'paused'..left = 2), at.millisecondsSinceEpoch);
    expect(await after(BackupResult()..stopped = 'paused'), null, reason: 'nothing was left');
    expect(await after(BackupResult()..stopped = 'wifi'..left = 2), null, reason: 'not the person');
    expect(await after(BackupResult()..stopped = 'paused'..left = 2, timing: const BackupTiming()), null, reason: 'those at set times wait for theirs');
    // As long as Android's side holds them (SendRules.STOP_MS), or one of the two would wait for the other.
    final java = File('packages/keptbox_folders/android/src/main/java/app/keptbox/folders/SendRules.java').readAsStringSync();
    expect(java, contains('STOP_MS = ${photosAtLeast.inHours} * 60 * 60 * 1000L'));
  });
}
