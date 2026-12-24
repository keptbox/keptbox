import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'api.dart';
import 'i18n.dart';
import 'notify.dart';
import 'screens/shell.dart' show Notice, say;
import 'ui/theme.dart';
import 'ui/widgets.dart';

/// Many files changed or gone in a short time, not by the person's own hand (ADR 0070), as the server tells it.
class FilesAlarm {
  FilesAlarm(this.from, this.to, this.changed, this.deleted, this.via);
  static FilesAlarm? fromJson(Object? j) => j is! Map
      ? null
      : FilesAlarm(j['from'] as int, j['to'] as int, j['changed'] as int, j['deleted'] as int,
          [for (final v in j['via'] as List? ?? const []) (kind: '${v['kind']}', name: '${v['name'] ?? ''}')]);

  final int from, to, changed, deleted;
  final List<({String kind, String name})> via;

  String get title => t('{n} files changed or gone in a short time', {'n': formatCount(changed + deleted)});
  String get way => [
        for (final v in via)
          switch (v.kind) {
            'desktop' => t('the computer {name}', {'name': v.name}),
            'webdav' => t('a program over WebDAV'),
            'link' => t('a public link'),
            'member' => v.name.isEmpty ? t('a member of a shared folder') : v.name,
            _ => t('something outside KeptBox, on the disk itself'),
          },
      ].join(', ');
}

/// What Home says of it, and once a notification from the background.
class AlarmWatch extends ChangeNotifier {
  static AlarmWatch instance = AlarmWatch();
  static const _toldKey = 'alarm-told';
  FilesAlarm? now;
  Api? _of; // whose it is

  /// Signed out: another account's page never shows it.
  Future<void> forget() async {
    now = null;
    _of = null;
    notifyListeners();
    await (await SharedPreferences.getInstance()).remove(_toldKey);
  }

  /// Asks the server. With [tell], from the background: a new one is said in a notification, once.
  Future<void> look(Api api, {bool tell = false}) async {
    if (!identical(_of, api)) {
      now = null;
      _of = api;
      notifyListeners();
    }
    final FilesAlarm? found;
    try {
      found = FilesAlarm.fromJson(await api.alarm());
    } on Object {
      return; // an older server, or none: nothing new to say
    }
    if (!identical(_of, api)) return; // signed out meanwhile
    now = found;
    notifyListeners();
    if (!tell || found == null) return;
    final prefs = await SharedPreferences.getInstance();
    // Up to when it was told of: one that starts inside that is the same, going on, or its later part a week after.
    final told = prefs.getInt(_toldKey) ?? 0;
    if (found.to > told) await prefs.setInt(_toldKey, found.to);
    if (found.from <= told) return;
    await Notify.alarm(found.title, t('Open KeptBox to look, and to bring them back.'));
  }

  Future<void> seen(Api api) async {
    final a = now;
    if (a == null) return;
    await api.alarmSeen(a.to);
    now = null;
    notifyListeners();
  }
}

/// On Home, above everything else.
class AlarmCard extends StatefulWidget {
  const AlarmCard({super.key, required this.api, required this.alarm, required this.onBack});
  final Api api;
  final FilesAlarm alarm;

  /// They are back: the page fills anew, and asks whether there is still something to warn of.
  final VoidCallback onBack;
  @override
  State<AlarmCard> createState() => _AlarmCardState();
}

class _AlarmCardState extends State<AlarmCard> {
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

  Future<void> _bringBack() async {
    final to = widget.alarm.to, plan = await widget.api.undoAlarm(to, apply: false);
    if (!mounted) return;
    final sure = await askSure(
      context,
      title: t('Bring them back?'),
      body: [
        t('Deleted items brought back: {n}', {'n': formatCount(plan.restored)}),
        t('Files brought back to their old contents: {n}', {'n': formatCount(plan.versions)}),
        if (plan.unknown > 0) t('{n} files were changed outside KeptBox, with no earlier version. They stay as they are.', {'n': formatCount(plan.unknown)}),
        t('Nothing else is touched, and what the files hold now stays as an earlier version.'),
      ].join('\n\n'),
      confirm: t('Bring back'),
    );
    if (!sure) return;
    final done = await widget.api.undoAlarm(to, apply: true);
    widget.onBack();
    if (!mounted) return;
    say(context, done.failed > 0 ? t('{n} steps could not be done.', {'n': done.failed}) : t('Brought back'), kind: done.failed > 0 ? Notice.error : Notice.success);
  }

  @override
  Widget build(BuildContext context) {
    final a = widget.alarm, words = MaterialLocalizations.of(context), at = DateTime.fromMillisecondsSinceEpoch(a.from);
    final when = '${words.formatShortMonthDay(at)} ${words.formatTimeOfDay(TimeOfDay.fromDateTime(at), alwaysUse24HourFormat: MediaQuery.alwaysUse24HourFormatOf(context))}';
    return Padding(
      padding: const EdgeInsets.fromLTRB(Gap.screen, 8, Gap.screen, 0),
      child: Container(
        key: const ValueKey('alarm'),
        decoration: BoxDecoration(color: context.kb.raised, borderRadius: BorderRadius.circular(12), border: Border.all(color: context.kb.danger)),
        padding: const EdgeInsets.fromLTRB(14, 12, 14, 6),
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
            Icon(LucideIcons.triangleAlert, size: 20, color: context.kb.danger),
            const SizedBox(width: 10),
            Expanded(child: Text(a.title, style: context.type.titleSmall)),
          ]),
          const SizedBox(height: 6),
          Text(t('{when}, through: {way}. Changed: {changed}, deleted: {deleted}.', {'when': when, 'way': a.way, 'changed': formatCount(a.changed), 'deleted': formatCount(a.deleted)}), style: context.type.bodySmall),
          const SizedBox(height: 4),
          Text(t('If this was not you, stop what did it first, then bring the files back.'), style: context.type.bodySmall),
          Align(
            alignment: AlignmentDirectional.centerEnd,
            child: Wrap(children: [
              TextButton(key: const ValueKey('alarm-seen'), onPressed: busy ? null : () => _do(() => AlarmWatch.instance.seen(widget.api)), child: Text(t('That was me'))),
              TextButton(key: const ValueKey('alarm-undo'), style: TextButton.styleFrom(foregroundColor: context.kb.danger), onPressed: busy ? null : () => _do(_bringBack), child: Text(t('Bring them back'))),
            ]),
          ),
        ]),
      ),
    );
  }
}
