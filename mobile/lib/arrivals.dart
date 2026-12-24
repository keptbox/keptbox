import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'api.dart';
import 'i18n.dart';
import 'notify.dart';
import 'screens/files.dart' show FilesScreen;
import 'screens/shell.dart' show App, Notice, say;
import 'ui/theme.dart';
import 'ui/widgets.dart';

/// Files others sent through the person's open links, not seen yet (ADR 0079), as the server tells it.
class Arrivals {
  Arrivals(this.files, this.to, this.folders);
  static Arrivals? fromJson(Object? j) {
    if (j is! Map) return null;
    final folders = [for (final f in j['folders'] as List) (id: f['id'] as String, name: f['name'] as String)];
    return folders.isEmpty ? null : Arrivals(j['files'] as int, j['to'] as int, folders);
  }

  final int files, to;
  final List<({String id, String name})> folders; // the newest first; without a name: the top of My files

  static String nameOf(({String id, String name}) f) => f.name.isEmpty ? t('My files') : f.name;

  String get where => [for (final f in folders.take(2)) nameOf(f), if (folders.length > 2) '+${folders.length - 2}'].join(', ');
  String get line => files == 1 ? t('1 file came through your link: {folder}', {'folder': where}) : t('{n} files came through your link: {folder}', {'n': formatCount(files), 'folder': where});
  String get title => files == 1 ? t('1 file came through your link') : t('{n} files came through your link', {'n': formatCount(files)});
}

/// What Home says of it, and a notification from the background.
class ArrivalWatch extends ChangeNotifier {
  static ArrivalWatch instance = ArrivalWatch();
  static const _toldKey = 'arrivals-told';
  Arrivals? now;
  Api? _of; // whose it is

  /// Signed out: another account's page never shows it.
  Future<void> forget() async {
    now = null;
    _of = null;
    notifyListeners();
    await (await SharedPreferences.getInstance()).remove(_toldKey);
  }

  /// Asks the server. With [tell], from the background: said in a notification, again only when more came.
  Future<void> look(Api api, {bool tell = false}) async {
    if (!identical(_of, api)) {
      now = null;
      _of = api;
      notifyListeners();
    }
    final Arrivals? found;
    try {
      found = Arrivals.fromJson(await api.arrivals());
    } on Object {
      return; // an older server, or none: nothing new to say
    }
    if (!identical(_of, api)) return; // signed out meanwhile
    now = found;
    notifyListeners();
    if (!tell || found == null) return;
    final prefs = await SharedPreferences.getInstance();
    if (found.to <= (prefs.getInt(_toldKey) ?? 0)) return;
    await prefs.setInt(_toldKey, found.to);
    await Notify.arrivals(found.title, found.where);
  }

  /// Put away, here and on every other device.
  Future<void> seen(Api api) async {
    final a = now;
    if (a == null) return;
    await api.arrivalsSeen(a.to);
    if (identical(now, a)) now = null;
    notifyListeners();
    await Notify.arrivalsSeen();
  }

  /// Opens the folder the newest came into, and puts it away. Null: nothing waits.
  Future<void> open(NavigatorState nav, App app) async {
    final a = now;
    if (a == null) return;
    final f = a.folders.first;
    nav.push(MaterialPageRoute(builder: (_) => FilesScreen(api: app.api, folderId: f.id, title: Arrivals.nameOf(f), app: app)));
    await seen(app.api);
  }
}

/// On Home, near the top.
class ArrivalCard extends StatefulWidget {
  const ArrivalCard({super.key, required this.app, required this.arrivals});
  final App app;
  final Arrivals arrivals;
  @override
  State<ArrivalCard> createState() => _ArrivalCardState();
}

class _ArrivalCardState extends State<ArrivalCard> {
  bool busy = false;

  Future<void> _do(Future<void> Function() what) async {
    setState(() => busy = true);
    try {
      await what();
    } on ApiError catch (e) {
      if (mounted) say(context, e.message, kind: Notice.error);
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  @override
  Widget build(BuildContext context) => Padding(
        padding: const EdgeInsets.fromLTRB(Gap.screen, 8, Gap.screen, 0),
        child: Container(
          key: const ValueKey('arrivals'),
          decoration: BoxDecoration(color: context.kb.raised, borderRadius: BorderRadius.circular(12)),
          padding: const EdgeInsetsDirectional.fromSTEB(14, 4, 4, 4),
          child: Row(children: [
            Icon(LucideIcons.inbox, size: 20, color: context.kb.ink),
            const SizedBox(width: 10),
            Expanded(child: Text(widget.arrivals.line, maxLines: 3, overflow: TextOverflow.ellipsis, style: context.type.bodyMedium)),
            TextButton(key: const ValueKey('arrivals-open'), onPressed: busy ? null : () => _do(() => ArrivalWatch.instance.open(Navigator.of(context), widget.app)), child: Text(t('Open'))),
            IconButton(key: const ValueKey('arrivals-seen'), tooltip: t('Hide'), icon: const Icon(LucideIcons.x, size: 18), onPressed: busy ? null : () => _do(() => ArrivalWatch.instance.seen(widget.app.api))),
          ]),
        ),
      );
}
