import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/locked.dart';
import 'package:keptbox/settings_now.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:shared_preferences_platform_interface/shared_preferences_platform_interface.dart';

void main() {
  test('only what is asked for, as it is now, also what another part of the app wrote', () async {
    SharedPreferences.setMockInitialValues({'a': '1', 'b': ['x'], 'c': 3});
    await SharedPreferences.getInstance(); // this part has read them
    expect(await settingsNow({'a', 'b', 'none'}), {'a': '1', 'b': ['x']});
    await SharedPreferencesStorePlatform.instance.setValue('String', 'flutter.a', '2');
    expect(await settingsNow({'a'}), {'a': '2'});
  });

  test('a photo the app moved into the locked folder a moment ago is known to the backup in the background', () async {
    SharedPreferences.setMockInitialValues({});
    expect(await LockedMoves.keeps('7'), false);
    final store = SharedPreferencesStorePlatform.instance;
    await store.setValue('String', 'flutter.locked-assets', '{"7":"node@1"}');
    expect(await LockedMoves.keeps('7'), true);
    expect(await LockedMoves.keeps('8'), false);
  });
}
