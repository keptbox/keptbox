import 'package:shared_preferences_platform_interface/shared_preferences_platform_interface.dart';
import 'package:shared_preferences_platform_interface/types.dart';

/// These settings as they are now, whichever part of the app wrote them last: the pages, or the backup in the
/// background. Only these: SharedPreferences.reload reads all there are, a call into Android for each and for each line
/// of a list. Asked for every photo of a backup, that was half of all the work the phone did.
Future<Map<String, Object>> settingsNow(Set<String> keys) async {
  final all = await SharedPreferencesStorePlatform.instance.getAllWithParameters(
    GetAllParameters(filter: PreferencesFilter(prefix: _prefix, allowList: {for (final k in keys) '$_prefix$k'})),
  );
  return {for (final e in all.entries) e.key.substring(_prefix.length): e.value};
}

const _prefix = 'flutter.'; // SharedPreferences puts it before every name
