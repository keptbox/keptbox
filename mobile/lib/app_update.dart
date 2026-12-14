import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'api.dart';
import 'i18n.dart';
import 'share_in.dart' show platform;
import 'ui/theme.dart';

/// This app's release number, given when a release is built (`--dart-define=KEPT_VERSION=1.2.3`).
/// A build without one is never told of a newer app: it cannot tell what is newer.
const appVersion = String.fromEnvironment('KEPT_VERSION', defaultValue: 'dev');

List<int>? _parse(String v) {
  final parts = (v.startsWith('v') ? v.substring(1) : v).split('.');
  if (parts.length != 3) return null;
  final out = <int>[];
  for (final p in parts) {
    final n = int.tryParse(p);
    if (n == null || n < 0) return null;
    out.add(n);
  }
  return out;
}

/// Whether [latest] is a newer release than [current], as the server tells it (update.Newer).
bool newerVersion(String latest, String current) {
  final a = _parse(latest), b = _parse(current);
  if (a == null || b == null) return false;
  for (var i = 0; i < 3; i++) {
    if (a[i] != b[i]) return a[i] > b[i];
  }
  return false;
}

/// A newer app, as the server knows it from the release it checked (ADR 0049). Told on Home once a version,
/// in one line that goes away with its cross until the next one (2026-12-06, the owner: inform, do not
/// impose); Settings' App version row says it for as long as it is newer.
class AppUpdate extends ChangeNotifier {
  AppUpdate._();
  static final instance = AppUpdate._();
  static const laterKey = 'app-update-later';

  String? version; // told on Home: null once put away
  String? newest, url; // known, put away or not

  /// Asks the server. True when a newer app is known after it.
  Future<bool> check(Api api, {String current = appVersion}) async {
    try {
      final found = await api.appUpdate();
      if (found == null || !newerVersion(found.version, current)) return newest != null;
      newest = found.version;
      url = found.url;
      final prefs = await SharedPreferences.getInstance();
      version = prefs.getString(laterKey) == found.version ? null : found.version;
      notifyListeners();
      return true;
    } on Object {
      return newest != null; // an older server, or none: nothing more to tell
    }
  }

  Future<void> later() async {
    final v = version;
    version = null;
    notifyListeners();
    if (v != null) await (await SharedPreferences.getInstance()).setString(laterKey, v);
  }

  /// Opens the download in the browser; Android's installer then checks it is signed as this app is.
  Future<bool> download() async => url != null && (await platform.invokeMethod<bool>('openBrowser', url) ?? false);
}

/// On Home, under the backup line, while a newer app is known and not put away: one line.
class AppUpdateCard extends StatelessWidget {
  const AppUpdateCard({super.key, required this.version, required this.onDownload, required this.onLater});
  final String version;
  final VoidCallback onDownload, onLater;

  @override
  Widget build(BuildContext context) => Padding(
        padding: const EdgeInsets.fromLTRB(Gap.screen, 8, Gap.screen, 0),
        child: Container(
          key: const ValueKey('app-update'),
          decoration: BoxDecoration(color: context.kb.raised, borderRadius: BorderRadius.circular(12)),
          padding: const EdgeInsets.fromLTRB(14, 2, 2, 2),
          child: Row(children: [
            Icon(LucideIcons.sparkles, size: 17, color: context.kb.accent),
            const SizedBox(width: 10),
            Expanded(child: Text(t('KeptBox {version} is out', {'version': version}), maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodyMedium)),
            TextButton(key: const ValueKey('app-update-download'), onPressed: onDownload, child: Text(t('Download'))),
            IconButton(key: const ValueKey('app-update-later'), tooltip: t('Hide until the next version'), onPressed: onLater, icon: Icon(LucideIcons.x, size: 18, color: context.kb.muted)),
          ]),
        ),
      );
}
