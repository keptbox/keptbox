import 'dart:async';
import 'dart:math';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../backup_monitor.dart';
import '../i18n.dart';
import '../keep_awake.dart';
import '../pool.dart' show widthAtLeast;
import '../share_in.dart' show platform;
import '../ui/theme.dart';
import '../ui/widgets.dart';
import '../waits.dart';
import 'backup.dart' show shortTime;
import 'shell.dart' show App;

/// A night of backing up (ADR 0067): run after run until nothing is left, or only what a person has to mend; and what
/// came of it, for the morning.
class Night extends ChangeNotifier {
  Night(this.monitor, this.go, {DateTime Function()? clock}) : clock = clock ?? DateTime.now {
    began = this.clock();
    _seen = monitor.last?.$1;
  }

  final BackupMonitor monitor;
  final Future<void> Function() go; // starts one run
  final DateTime Function() clock;
  late final DateTime began;

  /// How long it waits before it tries again: a network that is gone is often back soon.
  static const again = Duration(minutes: 1);

  /// Several files at once, whatever was chosen for the day.
  static const width = 8;

  int sent = 0, already = 0, failed = 0, bytes = 0, _bytesNow = 0, _idle = 0, _sentBefore = 0;
  DateTime? ended;
  Wait? left; // why something stayed
  DateTime? _seen;
  Timer? _next;
  bool _over = false;
  bool get done => ended != null;

  void start() {
    widthAtLeast = width;
    monitor.addListener(_look);
    unawaited(_run());
  }

  Future<void> _run() async {
    if (_over || done) return;
    if (monitor.live == null) await go().catchError((_) {});
    if (_over || done) return;
    await monitor.refresh();
    _look();
    if (_over || done || monitor.live != null) return;
    if (monitor.last?.$2.stopped == 'paused') return _end(Wait(Why.other, words: t('Stopped. {n} still to go.', {'n': formatCount(monitor.photoState?.left ?? 0)}))); // by the person, from the notification
    final wait = monitor.wait, all = [?wait, for (final (_, w) in monitor.foldersWait) if (w.why != Why.vault) w];
    if (wait?.needsHelp ?? false) return _end(wait);
    final coming = all.where((w) => w.why != Why.time || w.left > 0);
    if (coming.isEmpty && monitor.cutFolders.isEmpty) return _end(monitor.foldersWait.where((x) => x.$2.why == Why.vault).firstOrNull?.$2); // nothing is left that can go tonight
    // For the network or the server it waits all night; what simply does not go is not tried for ever.
    _idle = sent > _sentBefore || coming.any((w) => w.why != Why.soon && w.why != Why.time) ? 0 : _idle + 1;
    _sentBefore = sent;
    if (_idle >= 3) return _end(wait);
    _next = Timer(again, _run);
    notifyListeners();
  }

  // A run told how it is, or how it ended.
  void _look() {
    if (monitor.live case final live?) _bytesNow = max(_bytesNow, live.bytes);
    if (monitor.last case (final at, final r) when at != _seen) {
      _seen = at;
      sent += r.sent;
      already += r.already;
      failed = r.failed; // those are tried again in the next run
      bytes += _bytesNow;
      _bytesNow = 0;
    }
    notifyListeners();
  }

  void _end(Wait? why) {
    left = why;
    ended = clock();
    _rest();
    notifyListeners();
  }

  void _rest() {
    _next?.cancel();
    monitor.removeListener(_look);
    widthAtLeast = null;
  }

  @override
  void dispose() {
    _over = true;
    _rest();
    super.dispose();
  }
}

/// The phone lies on its charger all night with this open: the screen as dark as it goes but on, so that Android holds
/// nothing back, and in the morning what went and what did not.
class NightBackupScreen extends StatefulWidget {
  const NightBackupScreen({super.key, required this.night});
  final Night night;

  static Route<void> route(App app) => MaterialPageRoute(
        fullscreenDialog: true,
        builder: (_) => NightBackupScreen(night: Night(BackupMonitor.instance, () => BackupMonitor.instance.run(app.api, app.me.rootId, allFolders: true))),
      );

  @override
  State<NightBackupScreen> createState() => _NightBackupScreenState();
}

class _NightBackupScreenState extends State<NightBackupScreen> {
  late final night = widget.night;
  bool awake = true; // touched a moment ago: bright, with the buttons
  Timer? _dark;
  late final Timer _clock;
  var _shift = Alignment.center; // a little elsewhere each minute: what stands still all night stays in the glass

  Future<void> _tell(String what, bool on) => platform.invokeMethod<void>(what, on).catchError((_) {});

  @override
  void initState() {
    super.initState();
    KeepAwake.hold(this, true);
    unawaited(SystemChrome.setEnabledSystemUIMode(SystemUiMode.immersiveSticky));
    night
      ..addListener(_changed)
      ..start();
    _clock = Timer.periodic(const Duration(minutes: 1), (_) {
      final r = Random();
      if (mounted) setState(() => _shift = Alignment(r.nextDouble() * .3 - .15, r.nextDouble() * .5 - .25));
    });
    _wake();
  }

  bool _said = false;
  void _changed() {
    if (night.done && !_said) {
      _said = true;
      KeepAwake.hold(this, false); // the phone turns its screen off as always
      unawaited(_tell('dim', false));
      _dark?.cancel();
      awake = true;
    }
    if (mounted) setState(() {});
  }

  void _wake() {
    if (night.done) return;
    setState(() => awake = true);
    unawaited(_tell('dim', false));
    _dark?.cancel();
    _dark = Timer(const Duration(seconds: 8), () {
      if (!mounted) return;
      setState(() => awake = false);
      unawaited(_tell('dim', true));
    });
  }

  @override
  void dispose() {
    _dark?.cancel();
    _clock.cancel();
    night
      ..removeListener(_changed)
      ..dispose();
    KeepAwake.hold(this, false);
    unawaited(_tell('dim', false));
    unawaited(SystemChrome.setEnabledSystemUIMode(SystemUiMode.edgeToEdge));
    super.dispose();
  }

  void _stop() {
    unawaited(BackupMonitor.instance.pause());
    Navigator.pop(context);
  }

  static const _text = Color(0xffb0b0b0), _faint = Color(0xff7d7d7d);

  @override
  Widget build(BuildContext context) => Theme(
        data: themeOf(KB.dark, Brightness.dark),
        child: Scaffold(
          backgroundColor: Colors.black,
          body: GestureDetector(
            behavior: HitTestBehavior.opaque,
            onTap: _wake,
            child: SafeArea(
              child: Padding(
                padding: const EdgeInsets.all(28),
                child: Column(children: [
                  Expanded(child: AnimatedAlign(duration: const Duration(seconds: 1), alignment: night.done ? Alignment.center : _shift, child: SingleChildScrollView(child: night.done ? _morning(context) : _going(context)))),
                  AnimatedOpacity(
                    opacity: awake ? 1 : 0,
                    duration: const Duration(milliseconds: 200),
                    child: IgnorePointer(
                      ignoring: !awake,
                      child: Row(mainAxisAlignment: MainAxisAlignment.center, children: [
                        if (!night.done) ...[OutlinedButton.icon(onPressed: _stop, icon: const Icon(LucideIcons.pause, size: 18), label: Text(t('Stop'))), const SizedBox(width: 12)],
                        FilledButton(onPressed: () => Navigator.pop(context), child: Text(t('Close'))),
                      ]),
                    ),
                  ),
                ]),
              ),
            ),
          ),
        ),
      );

  Widget _line(String text, {Color color = _faint, double size = 15}) =>
      Padding(padding: const EdgeInsets.only(top: 8), child: Text(text, textAlign: TextAlign.center, style: TextStyle(color: color, fontSize: size, height: 1.35, fontFeatures: const [FontFeature.tabularFigures()])));

  Widget _going(BuildContext context) {
    final live = night.monitor.live, wait = night.monitor.wait ?? night.monitor.foldersWait.firstOrNull?.$2, left = live?.left;
    return Column(mainAxisSize: MainAxisSize.min, children: [
      Text(TimeOfDay.fromDateTime(DateTime.now()).format(context), style: const TextStyle(color: _faint, fontSize: 20)),
      const SizedBox(height: 20),
      if (live == null)
        _line(wait == null ? t('Looking for new photos') : waitText(wait), color: _text, size: 18)
      else if (live.looking) ...[
        _line(lookingText(live), color: _text, size: 18),
        if (live.where != null) _line(lookingDetail(live)),
      ] else ...[
        Text(t('{n}%', {'n': (live.fraction * 100).floor()}), style: const TextStyle(color: _text, fontSize: 64, fontWeight: FontWeight.w300, fontFeatures: [FontFeature.tabularFigures()])),
        _line(t('{done} of {total} files', {'done': formatCount(live.done), 'total': formatCount(live.total)}), color: _text),
        if (!live.away) _line([if (live.speed > 0) '${formatSize(live.speed.round())}/s', if (left != null) t('{time} left', {'time': shortTime(left)})].join(' · ')),
      ],
      if (live?.away ?? false) _line(waitText(const Wait(Why.server)), color: KB.dark.warning),
      if (night.sent > 0) _line(t('{n} sent tonight', {'n': formatCount(night.sent)})),
      if (!night.monitor.phoneIs.charging) _line(t('Connect the charger: this can take all night.'), color: KB.dark.warning),
      if (awake) _line(t('The screen goes dark and stays on. Leave the phone like this until the morning.')),
    ]);
  }

  Widget _morning(BuildContext context) {
    final whole = night.left == null && night.failed == 0;
    return Column(mainAxisSize: MainAxisSize.min, children: [
      Icon(whole ? LucideIcons.circleCheck : LucideIcons.triangleAlert, size: 44, color: whole ? KB.dark.success : KB.dark.warning),
      const SizedBox(height: 12),
      _line(whole ? t('Everything is backed up') : t('Not everything went'), color: Colors.white, size: 22),
      _line(t('Finished at {time}', {'time': TimeOfDay.fromDateTime(night.ended!).format(context)})),
      const SizedBox(height: 12),
      _line(night.bytes > 0 ? '${t('{n} sent', {'n': formatCount(night.sent)})} · ${formatSize(night.bytes)}' : t('{n} sent', {'n': formatCount(night.sent)}), color: _text),
      if (night.already > 0) _line(t('{n} were on the server already and were not sent again', {'n': formatCount(night.already)}), color: _text),
      if (night.failed > 0) _line(t('{n} could not be sent', {'n': formatCount(night.failed)}), color: KB.dark.warning),
      if (night.left case final why?) _line(waitText(why), color: KB.dark.warning),
    ]);
  }
}
