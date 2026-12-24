import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/data_limit.dart';
import 'package:keptbox/folder_backup.dart';
import 'package:keptbox/long_lists.dart';
import 'package:keptbox/phone.dart';
import 'package:shared_preferences/shared_preferences.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  late Directory dir;
  File file(String name) => File('${dir.path}/$name');
  LongList list() => LongList('l', oldKey: 'old');
  setUp(() async {
    SharedPreferences.setMockInitialValues({});
    dir = await Directory.systemTemp.createTemp('lists');
    listsPlace = () async => dir;
  });
  tearDown(() => dir.delete(recursive: true));

  test('a few more cost a few more bytes, not the whole list again', () async {
    final l = list(), all = {for (var i = 0; i < 5000; i++) '$i'};
    await l.write(all);
    final before = await file('l').length(), begun = await file('l').readAsString();
    await l.write({...all, 'x', 'y'});
    expect(await file('l').length() - before, lessThan(10));
    expect(await file('l').readAsString(), startsWith(begun));
    expect(await list().read(), {...all, 'x', 'y'});
  });

  test('what is taken out is out', () async {
    final l = list();
    await l.write({'1', '2', '3'});
    await l.write({'1', '3', '4'});
    expect(await list().read(), {'1', '3', '4'});
  });

  test('a write that was cut off is not another photo', () async {
    await list().write({'1'});
    await file('l').writeAsString('\n1234\t\n56', mode: FileMode.append); // "5678" was being written
    expect(await list().read(), {'1', '1234'});
    final l = list();
    await l.write({'1', '1234', '9'});
    expect(await list().read(), {'1', '1234', '9'});
  });

  test('what another part of the app wrote meanwhile is not lost, nor doubled', () async {
    final a = list(), b = list();
    await a.write({'1'});
    await b.write({'1', '2'});
    expect(await a.read(), {'1', '2'});
    await a.write({'1', '2', '3'});
    expect(await b.read(), {'1', '2', '3'});
  });

  test('another list of the same length is read anew', () async {
    final a = list(), b = list();
    await a.write({'11', '22'});
    expect(await a.read(), {'11', '22'});
    await b.forget();
    await b.write({'33', '44'});
    expect(await a.read(), {'33', '44'});
  });

  test('it moves out of the settings, once', () async {
    SharedPreferences.setMockInitialValues({'camera-sent': ['1', '2']});
    final p = await SharedPreferences.getInstance();
    final phone = RealPhone();
    expect(await phone.sent(), {'1', '2'});
    expect(p.containsKey('camera-sent'), false);
    await phone.markSent({'1', '2', '3'});
    expect(p.getKeys(), isEmpty);
    expect(await RealPhone().sent(), {'1', '2', '3'});
  });

  test('no room for the file: the settings keep what they have', () async {
    SharedPreferences.setMockInitialValues({'old': ['1']});
    listsPlace = () async => Directory('${dir.path}/not/there');
    expect(await list().read(), {'1'});
    expect((await SharedPreferences.getInstance()).getStringList('old'), ['1']);
  });

  test('the watched folders\' too', () async {
    SharedPreferences.setMockInitialValues({'camera-folder-seen': '{"a":"1:2"}'});
    final phone = RealFolders(() async => true);
    expect(await phone.seen(), {'a': '1:2'});
    expect((await SharedPreferences.getInstance()).getKeys(), isEmpty);
    await phone.saveSeen({'a': '1:2', 'b': '3:4'});
    expect(await RealFolders(() async => true).seen(), {'a': '1:2', 'b': '3:4'});
  });

  test('where a file on its way goes on: kept, let go, and moved out of the settings', () async {
    SharedPreferences.setMockInitialValues({'camera-upload-1@5': '/u/old', 'camera-upload-uri|a|b': '/u/folder'});
    uploadsGoing.anew();
    final phone = RealPhone();
    expect(await phone.upload('1@5'), '/u/old');
    expect(await RealFolders(() async => true).upload('uri|a|b'), '/u/folder');
    expect((await SharedPreferences.getInstance()).getKeys(), isEmpty);
    await phone.saveUpload('2@6', '/u/new');
    await phone.saveUpload('1@5', null);
    uploadsGoing.anew(); // the app was closed
    expect((await phone.upload('1@5'), await phone.upload('2@6')), (null, '/u/new'));
    await useAccount('https://k|alice');
    await useAccount('https://k|bob');
    expect(await phone.upload('2@6'), null);
  });

  test('a phone that has no list yet begins one', () async {
    final folders = RealFolders(() async => true), seen = await folders.seen();
    seen['a'] = '1:2';
    await folders.saveSeen(seen);
    expect(await folders.seen(), {'a': '1:2'});
    await folders.saveUpload('k', '/u');
    expect(await folders.upload('k'), '/u');
    final sent = await RealPhone().sent();
    sent.add('1');
    await RealPhone().markSent(sent);
    expect(await RealPhone().sent(), {'1'});
  });

  test('another account finds none of them', () async {
    await RealPhone().markSent({'1'});
    await RealFolders(() async => true).saveSeen({'a': '1:2'});
    await cameraQueue.write({'1'});
    await useAccount('https://k|alice');
    expect(await RealPhone().sent(), {'1'});
    await useAccount('https://k|bob');
    expect(await RealPhone().sent(), isEmpty);
    expect(await RealFolders(() async => true).seen(), isEmpty);
    expect(await cameraQueue.read(), isEmpty);
  });

  test('mobile data: many parts at one moment are all counted', () async {
    final data = await loadMobileData();
    final use = data.begin(1000)!;
    for (var i = 1; i <= 100; i++) {
      use.at(i * 10);
    }
    use.end();
    await pumpEventQueue();
    expect((await loadMobileData()).used, 1000);
  });
}
