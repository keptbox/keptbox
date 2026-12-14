import 'dart:async';
import 'dart:io';
import 'dart:math';

import 'package:file_picker/file_picker.dart';
import 'package:connectivity_plus/connectivity_plus.dart';
import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart' show RenderProxyBox;
import 'package:flutter/services.dart';
import 'package:image_picker/image_picker.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../api.dart';
import '../audio.dart';
import '../backup_log.dart';
import '../camera_backup.dart' show cameraFolder;
import '../connection.dart';
import '../disks.dart';
import '../i18n.dart';
import '../offline.dart';
import '../phone.dart' show realName;
import '../share_in.dart' show askSameNames, platform;
import '../pool.dart';
import '../backup_monitor.dart';
import '../transfers.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'files.dart';
import 'my_files.dart';
import 'new_text.dart';
import 'home.dart';
import 'photos.dart';
import 'transfers_screen.dart';
import 'account.dart';
import 'viewer.dart';

/// Room left for the floating navigation at the bottom of every list, before the shell has measured it.
const navSpace = 72.0;

/// What the bottom of a page keeps clear (2026-12-06, the owner: "Home: what shows" ended under the bar).
/// In a tab, the shell gives its pages the bar at the bottom as their padding, measured: the navigation, the
/// music when it plays, and the phone's own bar below them. Elsewhere, the phone's own bar alone.
double navRoom(BuildContext context) => MediaQuery.paddingOf(context).bottom;

/// What every screen of a signed-in person works with.
class App {
  App({required this.api, required this.me, required this.connection, required this.signOut}) : folder = ValueNotifier(me.rootId) {
    current = this;
  }

  /// Who is signed in now, for screens opened from anywhere, such as a viewer.
  static App? current;
  final Api api;
  final Me me;
  final Connection connection;
  final Future<void> Function() signOut;

  /// The folder open in the Files tab: what the add button adds to.
  final ValueNotifier<String> folder;

  /// A folder someone shared with me, while it is on screen, from whichever tab it was opened: what
  /// is added then goes there, not to my own files.
  String? sharedHere;
}

/// Shows a short message. It reaches the screen even if the page that asked has gone.
/// [overButton]: the page has a round button at the bottom, which Flutter already puts a notice above;
/// the room kept for the tab bar would then lift it to the middle of the page.
void say(BuildContext context, Object message, {Notice kind = Notice.info, String? action, VoidCallback? onAction, bool long = false, bool overButton = false}) {
  final to = messenger.currentState ?? (context.mounted ? ScaffoldMessenger.maybeOf(context) : null);
  to
    ?..hideCurrentSnackBar()
    ..showSnackBar(noticeBar(message, kind, action: action, onAction: onAction, long: long, margin: overButton ? const EdgeInsets.fromLTRB(16, 0, 16, 10) : null));
}

/// Says it went to the trash, with a way back. Lists hear of both. [refused] did not go: how many, and the
/// first one's why, in the same notice, which is then long enough to be read (K1770).
void saidTrashed(BuildContext context, Api api, List<Node> nodes, {List<Refused> refused = const []}) {
  Transfers.instance.arrived.value++;
  final not = refused.isEmpty
      ? null
      : refused.length == 1
          ? t('1 not moved: {why}', {'why': refused.first.message})
          : t('{n} not moved: {why}', {'n': refused.length, 'why': refused.first.message});
  if (nodes.isEmpty) {
    if (not != null) say(context, not, kind: Notice.error, long: true);
    return;
  }
  // No name: a long one would take two lines, and the person knows what they just moved.
  final went = nodes.length == 1 ? t('1 item moved to the trash') : t('{n} items moved to the trash', {'n': nodes.length});
  say(
    context,
    not == null ? went : '$went\n$not',
    kind: not == null ? Notice.success : Notice.error,
    long: not != null,
    action: t('Undo'),
    onAction: () async {
      // In one request (K1774): thousands one after another took minutes.
      ManyResult? r;
      if (await guard(context, () async => r = await api.restoreMany(nodes))) {
        Transfers.instance.arrived.value++;
        if (r!.refused.isNotEmpty && context.mounted) say(context, notBack(r!.refused), kind: Notice.error, long: true);
      }
    },
  );
}

/// Done for the eye at once, for real when the notice has gone unless Undo was tapped (K1736): for what the
/// server cannot bring back, an album deleted or photos taken out of one. [restore] shows it again.
void deferred(BuildContext context, String message, Future<void> Function() commit, {VoidCallback? restore}) {
  var settled = false;
  late final Timer timer;
  Future<void> run() async {
    if (settled) return;
    settled = true;
    try {
      await commit();
    } on Object catch (e) {
      restore?.call();
      if (context.mounted) say(context, e, kind: Notice.error);
    }
  }

  timer = Timer(const Duration(seconds: 6), run); // as long as the notice stays
  say(context, message, kind: Notice.success, action: t('Undo'), onAction: () {
    if (settled) return;
    settled = true;
    timer.cancel();
    restore?.call();
  });
}

/// Among many, those that did not move: how many, and the first one's why (K1770).
String notMoved(List<Refused> refused) =>
    refused.length == 1 ? t('1 not moved: {why}', {'why': refused.first.message}) : t('{n} not moved: {why}', {'n': refused.length, 'why': refused.first.message});

/// Among many, those that did not come back from the trash, and why (K1774).
String notBack(List<Refused> refused) =>
    refused.length == 1 ? t('1 not brought back: {why}', {'why': refused.first.message}) : t('{n} not brought back: {why}', {'n': refused.length, 'why': refused.first.message});

/// Says it moved, with a way back to where each was. If a name is taken there by now, it says so. [nodes]
/// are those that moved, as they were; [now] as the server has them since, when it said; [refused] did not.
void saidMoved(BuildContext context, Api api, List<Node> nodes, {List<Node> now = const [], List<Refused> refused = const []}) {
  final current = {for (final n in now) n.id: n};
  final back = <String, List<String>>{}; // the folder each was in → those
  for (final n in nodes) {
    if (n.parentId != null) back.putIfAbsent(n.parentId!, () => []).add(n.id);
  }
  final not = refused.isEmpty ? null : notMoved(refused);
  if (nodes.isEmpty) {
    if (not != null) say(context, not, kind: Notice.error, long: true);
    return;
  }
  final went = nodes.length == 1 ? t('1 item moved') : t('Moved {n} items', {'n': nodes.length});
  say(
    context,
    not == null ? went : '$went\n$not',
    kind: not == null ? Notice.success : Notice.error,
    long: not != null,
    action: back.isEmpty ? null : t('Undo'),
    onAction: back.isEmpty
        ? null
        : () async {
            if (await guard(context, () async {
              for (final e in back.entries) {
                // Each at its revision since the move: the server's answer, or asked again.
                final those = [for (final id in e.value) current[id] ?? await api.node(id)];
                await api.moveMany(those, e.key);
              }
            })) {
              Transfers.instance.arrived.value++;
            }
          },
  );
}

/// Whether it worked, at a glance: what a word on a black bar does not say.
enum Notice { success, info, warning, error }

SnackBar noticeBar(Object message, Notice kind, {String? action, VoidCallback? onAction, bool long = false, EdgeInsets? margin}) => SnackBar(
      margin: margin,
      // With an action it would stay until pressed, over whatever comes next.
      persist: false,
      // [long]: what is said while something slow goes on, taken away when it is done.
      duration: long ? const Duration(minutes: 10) : Duration(seconds: kind == Notice.error ? 8 : 6),
      backgroundColor: Colors.transparent,
      elevation: 0,
      padding: EdgeInsets.zero,
      // The coloured box draws its own edge; the bar's own one stayed behind when the box was swiped
      // away (K708). The bar itself goes sideways now, frame and all.
      shape: const RoundedRectangleBorder(borderRadius: BorderRadius.all(Radius.circular(12))),
      dismissDirection: DismissDirection.horizontal,
      // The action inside the bar, at its right: as Flutter's own it sat beside it, a second box.
      content: _NoticeContent('$message', kind, action: action, onAction: onAction),
    );

class _NoticeContent extends StatelessWidget {
  const _NoticeContent(this.message, this.kind, {this.action, this.onAction});
  final String message;
  final Notice kind;
  final String? action;
  final VoidCallback? onAction;

  @override
  Widget build(BuildContext context) {
    final kb = context.kb;
    final (icon, color) = switch (kind) {
      Notice.success => (LucideIcons.circleCheck, kb.success),
      Notice.info => (LucideIcons.info, kb.accent),
      Notice.warning => (LucideIcons.triangleAlert, kb.warning),
      Notice.error => (LucideIcons.circleAlert, kb.danger),
    };
    // Good news is a full green, readable on any page under it; the rest a tint of its colour.
    final solid = kind == Notice.success;
    final fill = solid ? kb.successSolid : Color.alphaBlend(color.withValues(alpha: .16), kb.surface);
    final ink = solid ? Colors.white : kb.text;
    return Container(
      padding: EdgeInsetsDirectional.fromSTEB(14, action == null ? 12 : 4, action == null ? 14 : 4, action == null ? 12 : 4),
      decoration: BoxDecoration(
        color: fill,
        borderRadius: BorderRadius.circular(12),
        border: solid ? null : Border.all(color: color.withValues(alpha: .45)),
        boxShadow: const [BoxShadow(color: Color(0x33000000), blurRadius: 12, offset: Offset(0, 4))],
      ),
      child: Row(children: [
        Icon(icon, size: 19, color: solid ? Colors.white : color),
        const SizedBox(width: 10),
        Expanded(child: Text(message, maxLines: 2, overflow: TextOverflow.ellipsis, style: context.type.bodyMedium?.copyWith(color: ink, fontWeight: solid ? FontWeight.w500 : null))),
        if (action case final label?)
          TextButton(
            style: TextButton.styleFrom(foregroundColor: solid ? Colors.white : color, textStyle: context.type.labelLarge?.copyWith(fontWeight: FontWeight.w700)),
            onPressed: () {
              messenger.currentState?.hideCurrentSnackBar();
              onAction?.call();
            },
            child: Text(label),
          ),
      ]),
    );
  }
}

/// Asks where, then downloads in the background and puts it there.
Future<void> saveFileAs(BuildContext context, Api api, Node n) async {
  var done = false;
  if (n.isDir) {
    final picked = await Transfers.instance.pickFolderToSave();
    if (picked == null || !context.mounted) return;
    say(context, t('Saving in the background. It is in Transfers.'), kind: Notice.info);
    int? saved;
    await guard(context, () async => saved = await Transfers.instance.saveInto(api, [n], picked));
    if (saved != null && context.mounted) say(context, t('{n} saved', {'n': saved!}), kind: Notice.success);
    return;
  }
  await guard(context, () async => done = await Transfers.instance.saveAs(api, n, started: () {
        if (context.mounted) say(context, t('Saving in the background. It is in Transfers.'), kind: Notice.info);
      }));
  if (done && context.mounted) say(context, t('Saved'), kind: Notice.success);
}

/// Runs something and says what went wrong in words, if it does.
Future<bool> guard(BuildContext context, Future<void> Function() work) async {
  try {
    await work();
    return true;
  } on Cancelled {
    return false;
  } on ApiError catch (e) {
    unawaited(BackupLog.error('a request', '${e.status} ${e.code} ${e.message}'));
    if (context.mounted) say(context, e.message, kind: Notice.error);
  } on FileSystemException catch (e, stack) {
    unawaited(BackupLog.error('a file on the phone', e, stack));
    if (context.mounted) say(context, t('Something went wrong'), kind: Notice.error);
  } on PlatformException catch (e, stack) {
    unawaited(BackupLog.error('Android', e, stack));
    if (context.mounted) say(context, t('Something went wrong'), kind: Notice.error);
  }
  return false;
}

/// Says what went up, for small files that are gone before anything else could say so.
void _uploaded(BuildContext context, bool done, int count) {
  if (done && count > 0 && context.mounted) say(context, count == 1 ? t('Uploaded') : t('{n} uploaded', {'n': count}), kind: Notice.success);
}

/// Picks files from the phone and uploads them.
Future<void> uploadInto(BuildContext context, Api api, String folder) async {
  final messages = ScaffoldMessenger.maybeOf(context);
  final picked = await FilePicker.pickFiles(onFileLoading: (status) {
    if (status == FilePickerStatus.picking && context.mounted) say(context, t('Preparing the file…'), kind: Notice.info); // a big one is copied first
  });
  messages?.hideCurrentSnackBar(); // it is prepared: what comes now says itself
  if (!context.mounted) return;
  final width = await uploadWidth();
  if (!context.mounted) return;
  final files = picked.where((f) => f.path != null).toList();
  final replace = await askSameNames(context, api, folder, [for (final f in files) f.name]);
  if (replace == null || !context.mounted) return;
  final went = await guard(context, () => Transfers.instance.queue(files, width, (f) => Transfers.instance.upload(api, File(f.path!), folder, name: f.name, replace: replace.contains(f.name))));
  if (context.mounted) _uploaded(context, went, files.length);
}

/// Picks photos and videos in the phone's own gallery view, where they can be recognised. What the
/// picker hands over are copies, so they go when they have been sent.
Future<void> uploadMedia(BuildContext context, Api api, String folder) async {
  // Android copies every one chosen before handing them over, which takes a while for thousands: said
  // from the start, under the picker, so the screen it leaves for is not silent.
  final messages = ScaffoldMessenger.maybeOf(context);
  say(context, t('Getting the photos ready…'), kind: Notice.info, long: true);
  final picked = await ImagePicker().pickMultipleMedia();
  messages?.hideCurrentSnackBar();
  if (picked.isEmpty || !context.mounted) return;
  if (picked.length > 20) say(context, t('{n} files on their way. Transfers shows how far.', {'n': picked.length}), kind: Notice.info);
  final width = await uploadWidth();
  if (!context.mounted) return;
  // Asked for a handful, where a photo picked twice is likely a slip; thousands start at once, and one
  // of a name that is there goes beside it as before.
  var replace = <String>{};
  if (picked.length <= 200) {
    final names = [for (final f in picked) await realName(f.name)];
    if (!context.mounted) return;
    final asked = await askSameNames(context, api, folder, names);
    if (asked == null || !context.mounted) return;
    replace = asked;
  }
  final went = await guard(context, () => Transfers.instance.queue(picked, width, (f) async {
        final name = await realName(f.name);
        await Transfers.instance.upload(api, File(f.path), folder, name: name, removeAfter: true, replace: replace.contains(name));
      }));
  if (context.mounted) _uploaded(context, went, picked.length);
}

/// Takes a photo or a video with the phone's camera. It goes into the folder open in Files, as an
/// upload from there would; from anywhere else, to the Camera folder.
Future<void> capture(BuildContext context, App app, {bool video = false, String? into}) async {
  final picker = ImagePicker();
  final shot = await (video ? picker.pickVideo(source: ImageSource.camera) : picker.pickImage(source: ImageSource.camera));
  if (shot == null || !context.mounted) return;
  final done = await guard(context, () async {
    final folder = into ?? (await app.api.mkdir(app.me.rootId, cameraFolder, existOk: true)).id;
    await Transfers.instance.upload(app.api, File(shot.path), folder, name: shot.name, removeAfter: true);
  });
  if (done && context.mounted) say(context, into == null ? t('Saved to the Camera folder') : t('Saved here'), kind: Notice.success);
}

/// The optional lock on the whole app: the phone's fingerprint or PIN, when the app opens and after
/// a while away. It keeps a borrowed phone out; what is in the vault has its own key.
///
/// It stands above the navigator, so nothing opens over it: a tap on a notification, a shortcut, a file sent
/// from another app. Those wait for [passed], so that nothing they open plays or is read behind it either.
/// The app underneath goes on as it was.
class AppLock extends StatefulWidget {
  const AppLock({super.key, required this.child});
  final Widget child;

  /// How long the app may be away with no question. Tests make it short.
  static Duration grace = const Duration(minutes: 1);

  /// Whether the person is in: yes, too, where there is no lock at all.
  static final unlocked = ValueNotifier(true);

  /// Done once the person is in.
  static Future<void> passed() {
    if (unlocked.value) return Future.value();
    final done = Completer<void>();
    void look() {
      if (!unlocked.value) return;
      unlocked.removeListener(look);
      done.complete();
    }

    unlocked.addListener(look);
    return done.future;
  }

  /// Whether the list of recent apps may show what is on the screen. Android 13 and later can leave that out
  /// alone; before it, only together with every screenshot, which a lock does not take away.
  static Future<void> hideInRecents(bool hide) async {
    try {
      await platform.invokeMethod<void>('hideInRecents', hide);
    } on PlatformException {
      // It shows there, then.
    } on MissingPluginException {
      // Not on a phone.
    }
  }

  @override
  State<AppLock> createState() => _AppLockState();
}

class _AppLockState extends State<AppLock> with WidgetsBindingObserver {
  bool open = false, asking = false;
  bool known = false; // whether there is a lock at all has been read
  bool on = false; // and there is
  bool checking = false;
  bool late = false; // to be asked once the app is on screen: before that Android shows no question
  DateTime? left;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    _check();
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    AppLock.unlocked.value = true;
    super.dispose();
  }

  void _tell() => AppLock.unlocked.value = open && !checking && !late && left == null;

  Future<void> _check() async {
    checking = true;
    _tell();
    try {
      await _ask();
    } finally {
      checking = false;
      if (mounted) _tell();
    }
  }

  Future<void> _ask() async {
    on = (await SharedPreferences.getInstance()).getBool('app-lock') ?? false;
    if (!mounted) return;
    unawaited(AppLock.hideInRecents(on));
    setState(() {
      known = true;
      open = !on;
    });
    if (!on || asking) return;
    final now = WidgetsBinding.instance.lifecycleState;
    if (now != null && now != AppLifecycleState.resumed) {
      late = true;
      return;
    }
    setState(() => asking = true);
    bool? passed;
    try {
      passed = await platform.invokeMethod<bool>('askIdentity', {'title': 'KeptBox', 'subtitle': t('Use your fingerprint or the phone\'s lock.'), 'cancel': t('Cancel')});
    } on PlatformException {
      passed = false;
    } on MissingPluginException {
      passed = true;
    }
    if (!mounted) return;
    setState(() {
      asking = false;
      open = passed ?? false;
    });
    late = passed == null; // it could not be asked: once the app is back, then
    // What went on while it asked was not heard: passed, and gone before the answer came, is away too.
    final then = WidgetsBinding.instance.lifecycleState;
    if (then != null && then != AppLifecycleState.resumed) left ??= DateTime.now();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (asking) return; // the question itself puts the app in the background
    if (state != AppLifecycleState.resumed) {
      // Not only in the background: with a film in its small window the app is never quite there.
      left ??= DateTime.now();
      _tell();
      return;
    }
    final away = left == null ? Duration.zero : DateTime.now().difference(left!);
    left = null;
    if (late || (open && away > AppLock.grace)) {
      late = false;
      if (on && open) setState(() => open = false); // at once: not a moment of what was open
      _check();
    }
    _tell();
  }

  // Always the same tree, so that locking never ends what is open underneath.
  @override
  Widget build(BuildContext context) => Stack(children: [
        Positioned.fill(child: ExcludeFocus(excluding: !open, child: Offstage(offstage: !open, child: widget.child))),
        if (!open)
          Positioned.fill(
            child: Material(
              color: Theme.of(context).scaffoldBackgroundColor,
              child: !known
                  ? const SizedBox()
                  : Center(
                      child: Column(mainAxisSize: MainAxisSize.min, children: [
                        const Logo(size: 56),
                        const SizedBox(height: 20),
                        TextButton(onPressed: asking ? null : _check, child: Text(t('Unlock'))),
                      ]),
                    ),
            ),
          ),
      ]);
}

class Shell extends StatefulWidget {
  const Shell({super.key, required this.app});
  final App app;
  @override
  State<Shell> createState() => _ShellState();
}

class _ShellState extends State<Shell> with WidgetsBindingObserver {
  int tab = 0;
  final navigators = List.generate(4, (_) => GlobalKey<NavigatorState>());
  final seen = <int>{0}; // a tab is built when first opened
  final dock = ValueNotifier(0.0); // how tall the bar at the bottom is, measured; 0 until it is

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    widget.app.connection.addListener(_lineChanged);
    _lineChanged();
    _keepUp();
    Disks.instance.load(widget.app.api); // known before Home asks, so that it shows one look, not two (ADR 0044)
    // At start the home page says it in its own banner; the notice is for a line lost on the way.
    WidgetsBinding.instance.addPostFrameCallback((_) => _started = true);
  }

  Timer? _asking;
  bool _wasAway = false;
  DateTime? _left; // when the app went from the screen
  bool _started = false;

  // With the server away it keeps asking, and everything on screen loads again the moment it answers.
  void _lineChanged() {
    final c = widget.app.connection;
    if (c.unreachable) {
      // Said once, calmly: the app goes on with what is on the phone (K1401).
      if (!_wasAway && mounted && _started) say(context, t('Offline. Files on this phone still open.'), kind: Notice.info);
      _wasAway = true;
      if (_asking == null) {
        _asking = Timer.periodic(const Duration(seconds: 15), (_) => c.apply());
        unawaited(c.apply()); // once more at once, with more time to answer
      }
      return;
    }
    _asking?.cancel();
    _asking = null;
    if (_wasAway) {
      _wasAway = false;
      Transfers.instance.arrived.value++;
      if (mounted) say(context, t('Connected again.'), kind: Notice.success);
    }
  }

  @override
  void dispose() {
    _asking?.cancel();
    widget.app.connection.removeListener(_lineChanged);
    WidgetsBinding.instance.removeObserver(this);
    dock.dispose();
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state != AppLifecycleState.resumed) {
      _left ??= DateTime.now();
      return;
    }
    widget.app.connection.cameBack(_left == null ? Duration.zero : DateTime.now().difference(_left!));
    _left = null;
    _keepUp();
  }

  // What is kept offline comes on Wi-Fi only: a kept folder can be big.
  Future<void> _keepUp() async {
    // Back up now pressed, all or a folder's own, and the app left before its run began: it begins now, with
    // what was asked, which the run reads back (K1601, K1701). One cut off in the middle goes on too.
    unawaited(BackupMonitor.instance.goOn(widget.app.api, widget.app.me.rootId));
    if ((await Connectivity().checkConnectivity()).contains(ConnectivityResult.wifi)) await Offline.instance.sync(widget.app.api, auto: true);
  }

  void _go(int i) {
    HapticFeedback.selectionClick();
    if (i == tab) {
      navigators[i].currentState?.popUntil((r) => r.isFirst);
      return;
    }
    setState(() {
      tab = i;
      seen.add(i);
    });
    Transfers.instance.arrived.value++; // what is shown is fresh when it comes into view
  }

  Future<void> _add() {
    final app = widget.app, target = app.sharedHere ?? (tab == 1 ? app.folder.value : app.me.rootId);
    return showPanel(
      context,
      (c) {
        void go(Future<void> Function() work) {
          Navigator.pop(c);
          work();
        }

        final into = tab == 1 || app.sharedHere != null ? target : null;
        return AddSheet(
          photos: () => go(() => uploadMedia(context, app.api, target)),
          camera: () => go(() => capture(context, app, into: into)),
          files: () => go(() => uploadInto(context, app.api, target)),
          folder: () => go(() => newFolderIn(context, app.api, target)),
          text: () => go(() async {
            await Navigator.of(context, rootNavigator: true).push(MaterialPageRoute(builder: (_) => NewTextScreen(api: app.api, parent: target, saved: () => Transfers.instance.arrived.value++)));
          }),
          video: () => go(() => capture(context, app, video: true, into: into)),
        );
      },
    );
  }

  Future<void> _back() async {
    if (await navigators[tab].currentState?.maybePop() ?? false) return;
    if (tab != 0) {
      setState(() => tab = 0);
    } else {
      await SystemNavigator.pop();
    }
  }

  Widget _page(int i) => switch (i) {
        0 => HomeScreen(app: widget.app, openTab: _go),
        1 => MyFilesTab(app: widget.app), // with disks, their tabs (ADR 0044)
        2 => PhotosScreen(app: widget.app),
        _ => AccountScreen(app: widget.app),
      };

  @override
  Widget build(BuildContext context) => PopScope(
        // Always here first: a page of a tab may have a selection to end, and a tab goes back to
        // Home. NavigatorPopHandler steps aside when the tab has no page to pop, and back then
        // left the app from any tab.
        canPop: false,
        onPopInvokedWithResult: (popped, _) => popped ? null : _back(),
        child: Scaffold(
          extendBody: true,
          body: Stack(children: [
            // The tabs' pages keep clear of the bar at the bottom: told it as their padding (see navRoom).
            Positioned.fill(
              child: ValueListenableBuilder(
                valueListenable: dock,
                builder: (context, tall, tabs) {
                  final mq = MediaQuery.of(context), bottom = tall > 0 ? tall : mq.padding.bottom + navSpace;
                  return MediaQuery(data: mq.copyWith(padding: mq.padding.copyWith(bottom: bottom), viewPadding: mq.viewPadding.copyWith(bottom: max(mq.viewPadding.bottom, bottom))), child: tabs!);
                },
                child: Stack(children: [
                  for (var i = 0; i < 4; i++)
                    Offstage(
                      offstage: tab != i,
                      child: TickerMode(
                        enabled: tab == i,
                        child: seen.contains(i)
                            ? Navigator(key: navigators[i], observers: [PopupWatch()], onGenerateRoute: (s) => MaterialPageRoute(settings: s, builder: (_) => _page(i)))
                            : const SizedBox(),
                      ),
                    ),
                ]),
              ),
            ),
            Positioned(left: 0, right: 0, bottom: 0, child: _Measured(onHeight: (h) => dock.value = h, child: _Dock(key: const ValueKey('dock'), tab: tab, onTab: _go, onAdd: _add))),
          ]),
        ),
      );
}

/// Says how tall its child is laid out, after each change.
class _Measured extends SingleChildRenderObjectWidget {
  const _Measured({required this.onHeight, super.child});
  final ValueChanged<double> onHeight;
  @override
  RenderObject createRenderObject(BuildContext context) => _MeasuredBox(onHeight);
  @override
  void updateRenderObject(BuildContext context, _MeasuredBox box) => box.onHeight = onHeight;
}

class _MeasuredBox extends RenderProxyBox {
  _MeasuredBox(this.onHeight);
  ValueChanged<double> onHeight;
  double? _told;
  @override
  void performLayout() {
    super.performLayout();
    final h = size.height;
    if (h == _told) return;
    _told = h;
    WidgetsBinding.instance.addPostFrameCallback((_) => onHeight(h));
  }
}

/// The bottom of the screen: what is on its way, the music, and the navigation.
class _Dock extends StatelessWidget {
  const _Dock({super.key, required this.tab, required this.onTab, required this.onAdd});
  final int tab;
  final void Function(int) onTab;
  final VoidCallback onAdd;

  @override
  Widget build(BuildContext context) => Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        ListenableBuilder(listenable: Music.instance, builder: (_, _) => Music.instance.current == null ? const SizedBox() : MiniPlayer(key: ValueKey(Music.instance.playing))),
        _Nav(tab: tab, onTab: onTab, onAdd: onAdd),
      ]);
}

class _SongProgress extends StatelessWidget {
  const _SongProgress({required this.music});
  final Music music;
  @override
  Widget build(BuildContext context) => StreamBuilder<Duration>(
        stream: music.positions,
        builder: (context, at) {
          final all = music.length?.inMilliseconds ?? 0;
          final part = all <= 0 ? 0.0 : ((at.data?.inMilliseconds ?? 0) / all).clamp(0.0, 1.0);
          return ClipRRect(
            borderRadius: BorderRadius.circular(1),
            child: Stack(children: [
              Container(color: context.kb.line),
              FractionallySizedBox(widthFactor: part, child: Container(color: context.kb.text.withValues(alpha: .75))),
            ]),
          );
        },
      );
}

class _Glass extends StatelessWidget {
  const _Glass({required this.child});
  final Widget child;
  @override
  // Nearly solid, with no blur: a blur behind it is made again on every frame anything moves below,
  // which on a phone is the cost of a scroll or a page sliding in.
  Widget build(BuildContext context) => ClipRRect(
        borderRadius: BorderRadius.circular(14),
        child: Container(
          decoration: BoxDecoration(color: context.kb.raised.withValues(alpha: .97), borderRadius: BorderRadius.circular(14), border: Border.all(color: context.kb.line)),
          child: child,
        ),
      );
}

/// Sits on the edge of the screen. Adding is in the middle, because it is wanted from everywhere.
class _Nav extends StatelessWidget {
  const _Nav({required this.tab, required this.onTab, required this.onAdd});
  final int tab;
  final void Function(int) onTab;
  final VoidCallback onAdd;

  Widget _item(BuildContext context, int i, IconData icon, String label) {
    final on = i == tab, color = on ? context.kb.text : context.kb.faint;
    return Expanded(
      child: Tap(
        onTap: () => onTab(i),
        label: label,
        scale: .94,
        child: Column(mainAxisAlignment: MainAxisAlignment.center, children: [
          AnimatedContainer(duration: const Duration(milliseconds: 200), width: on ? 18 : 0, height: 2, margin: const EdgeInsets.only(bottom: 7), color: context.kb.accent),
          Icon(icon, size: 22, color: color),
          const SizedBox(height: 4),
          Text(label, maxLines: 1, overflow: TextOverflow.clip, style: context.type.labelSmall?.copyWith(color: color, fontWeight: on ? FontWeight.w600 : FontWeight.w500)),
        ]),
      ),
    );
  }

  @override
  // Solid for the same reason as the music bar: no blur to make again under every scroll.
  Widget build(BuildContext context) => ClipRect(
        child: RepaintBoundary(
          child: Container(
            decoration: BoxDecoration(color: context.kb.bg.withValues(alpha: .98), border: Border(top: BorderSide(color: context.kb.line))),
            child: SafeArea(
              top: false,
              child: SizedBox(
                height: 62,
                child: Row(children: [
                  _item(context, 0, LucideIcons.house, t('Home')),
                  _item(context, 1, LucideIcons.folder, t('Files')),
                  SizedBox(
                    width: 72,
                    child: Center(
                      child: Tap(
                        onTap: onAdd,
                        label: t('Add'),
                        scale: .92,
                        child: Container(width: 46, height: 46, decoration: BoxDecoration(color: context.kb.text, borderRadius: BorderRadius.circular(13)), child: Icon(LucideIcons.plus, color: context.kb.bg)),
                      ),
                    ),
                  ),
                  _item(context, 2, LucideIcons.images, t('Photos')),
                  _item(context, 3, LucideIcons.settings, t('Settings')),
                ]),
              ),
            ),
          ),
        ),
      );
}

/// What is on its way, over every page: a download started in a video has to show there too, or
/// people tap again. It sits above the bottom bar and the music, where those are.
class TransferBar extends StatelessWidget {
  const TransferBar({super.key});

  /// What was swiped away: hidden, not stopped. A new transfer brings the bar back (K613).
  static final _hidden = <Object>{};
  static final _swiped = ValueNotifier(0);

  @override
  Widget build(BuildContext context) => ListenableBuilder(
        listenable: Listenable.merge([Transfers.instance, Music.instance, Offline.instance, PopupWatch.covered, _swiped]),
        builder: (context, _) {
          final items = Transfers.instance.active.toList(), kept = Offline.instance.coming;
          // Under a sheet or a dialog, not over its buttons.
          if ((items.isEmpty && kept.isEmpty) || Transfers.instance.listShown || PopupWatch.covered.value > 0) return const SizedBox();
          final ids = <Object>{...items.map(identityHashCode), ...kept.map((k) => k.id)};
          if (_hidden.containsAll(ids)) return const SizedBox();
          _hidden.retainAll(ids); // what has ended is forgotten
          final first = items.firstOrNull, others = items.length + kept.length - 1;
          final fraction = first?.fraction ?? Offline.instance.progress[kept.first.id] ?? 0, percent = (fraction * 100).round();
          final lift = MediaQuery.paddingOf(context).bottom + navSpace + 12 + (Music.instance.current == null ? 0 : 62);
          return Positioned(
            left: 12,
            right: 12,
            bottom: lift,
            child: Dismissible(
              key: ValueKey(Object.hashAll(ids)),
              direction: DismissDirection.horizontal,
              onDismissed: (_) {
                _hidden.addAll(ids);
                _swiped.value++;
              },
              child: Material(
              type: MaterialType.transparency,
              child: _Glass(
                child: Tap(
                  onTap: () => TransfersScreen.open(navigator.currentState!),
                  child: Padding(
                  padding: const EdgeInsets.fromLTRB(12, 7, 4, 7),
                  child: Row(children: [
                    Ring(value: fraction, size: 30, width: 3.5, child: Icon(first?.up ?? false ? LucideIcons.arrowUp : LucideIcons.arrowDown, size: 13, color: context.kb.text)),
                    const SizedBox(width: 12),
                    Expanded(child: FileName(first == null ? kept.first.name : (first.vault ? t('Vault file') : first.name), style: context.type.bodyMedium)),
                    const SizedBox(width: 8),
                    Text(others > 0 ? '$percent% +$others' : '$percent%', style: context.type.labelMedium),
                    // This bar lies above the pages, where no tooltip can open: it would only break the bar.
                    Semantics(
                      label: t('Cancel'),
                      button: true,
                      child: IconButton(icon: const Icon(LucideIcons.x, size: 18), onPressed: () => first == null ? Offline.instance.drop(kept.first.id) : Transfers.instance.cancel(first)),
                    ),
                  ]),
                  ),
                ),
              ),
            ),
            ),
          );
        },
      );
}

/// The music bar on a page that covers the tabs and their dock: a folder opened from the viewer or a
/// shortcut, on top of everything. There the dock's bar was hidden under the page (2026-12-06, the owner).
/// Inside a tab, nothing: the dock has it.
class LonePlayer extends StatelessWidget {
  const LonePlayer({super.key});
  @override
  Widget build(BuildContext context) {
    if (Navigator.of(context) != Navigator.of(context, rootNavigator: true)) return const SizedBox.shrink();
    return ListenableBuilder(
      listenable: Music.instance,
      builder: (_, _) => Music.instance.current == null ? const SizedBox.shrink() : SafeArea(top: false, child: MiniPlayer(key: ValueKey(Music.instance.playing))),
    );
  }
}

class MiniPlayer extends StatefulWidget {
  const MiniPlayer({super.key});
  @override
  State<MiniPlayer> createState() => _MiniPlayerState();
}

class _MiniPlayerState extends State<MiniPlayer> with TickerProviderStateMixin {
  // The bar follows the finger: down as far as it is dragged, and away if let go far enough or with
  // a flick; the song's name slides sideways and the next one comes in from the other side. A first
  // few times the name leans aside a little, once, so it shows that it moves.
  double dy = 0, dx = 0;
  late final settle = AnimationController(vsync: this, duration: const Duration(milliseconds: 220));
  Animation<double>? _run;
  String? hinted;

  @override
  void dispose() {
    settle.dispose();
    super.dispose();
  }

  Future<void> _animate(double from, double to, void Function(double) apply, {Curve curve = Curves.easeOutCubic}) async {
    settle.stop();
    final run = Tween(begin: from, end: to).animate(CurvedAnimation(parent: settle, curve: curve));
    void tick() => setState(() => apply(run.value));
    _run?.removeListener(tick);
    _run = run..addListener(tick);
    settle.reset();
    await settle.forward().orCancel.catchError((_) {});
    run.removeListener(tick);
  }

  Future<void> _hint(String song) async {
    if (hinted == song) return;
    hinted = song;
    final p = await SharedPreferences.getInstance();
    final times = p.getInt('player-hint') ?? 0;
    if (times >= 3 || !mounted) return;
    await p.setInt('player-hint', times + 1);
    await Future.delayed(const Duration(milliseconds: 900));
    if (!mounted || dx != 0) return;
    await _animate(0, -18, (v) => dx = v, curve: Curves.easeInOut);
    if (mounted) await _animate(-18, 0, (v) => dx = v, curve: Curves.easeInOut);
  }

  Future<void> _endSideways(double velocity, double width) async {
    final music = Music.instance;
    final far = min(width * .25, 80.0); // a slow, short swipe counts too
    final next = dx < -far || velocity < -400, back = dx > far || velocity > 400;
    if (!next && !back) return _animate(dx, 0, (v) => dx = v);
    final away = next ? -width : width;
    await _animate(dx, away, (v) => dx = v);
    next ? music.next() : music.previous();
    dx = -away;
    if (mounted) await _animate(-away, 0, (v) => dx = v);
  }

  Future<void> _endDown(double velocity, double height) async {
    if (dy < height * .45 && velocity < 400) return _animate(dy, 0, (v) => dy = v);
    await _animate(dy, height + 24, (v) => dy = v);
    Music.instance.stop();
    dy = 0;
  }

  @override
  Widget build(BuildContext context) {
    final music = Music.instance, song = music.current!;
    _hint(song.id);
    return LayoutBuilder(builder: (context, box) {
      const height = 58.0;
      return Transform.translate(
        offset: Offset(0, max(-6.0, dy)),
        child: Opacity(
          opacity: (1 - dy / (height * 1.6)).clamp(0, 1).toDouble(),
          child: Padding(
            padding: const EdgeInsets.fromLTRB(12, 0, 12, 8),
            child: GestureDetector(
              onHorizontalDragStart: (_) => settle.stop(),
              onHorizontalDragUpdate: (d) => setState(() => dx += d.delta.dx),
              onHorizontalDragEnd: (d) => _endSideways(d.primaryVelocity ?? 0, box.maxWidth),
              onVerticalDragStart: (_) => settle.stop(),
              onVerticalDragUpdate: (d) => setState(() => dy = max(-6, dy + d.delta.dy)),
              onVerticalDragEnd: (d) => _endDown(d.primaryVelocity ?? 0, height),
              child: Tap(
                onTap: () => showPanel(context, (_) => const NowPlaying()),
                scale: .99,
                child: _Glass(
                  child: Stack(children: [
                    Padding(
                    padding: const EdgeInsets.fromLTRB(10, 5, 4, 5),
                    child: Row(children: [
                      Expanded(
                        child: ClipRect(
                          child: Transform.translate(
                            offset: Offset(dx, 0),
                            child: Opacity(
                              opacity: (1 - dx.abs() / (box.maxWidth * .6)).clamp(0, 1).toDouble(),
                              child: Row(children: [
                                const Glyph(Kind.audio, size: 38),
                                const SizedBox(width: 12),
                                Expanded(child: Text(song.name, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodyMedium?.copyWith(fontWeight: FontWeight.w500))),
                              ]),
                            ),
                          ),
                        ),
                      ),
                      IconButton(tooltip: t('Previous'), onPressed: music.previous, icon: const Icon(LucideIcons.skipBack, size: 20)),
                      IconButton(tooltip: t(music.playing ? 'Pause' : 'Play'), onPressed: music.toggle, icon: Icon(music.playing ? LucideIcons.pause : LucideIcons.play, size: 22)),
                      IconButton(tooltip: t('Next'), onPressed: music.next, icon: const Icon(LucideIcons.skipForward, size: 20)),
                    ]),
                    ),
                    // How far the song is, as a thin line along the bottom.
                    Positioned(left: 12, right: 12, bottom: 0, height: 2, child: _SongProgress(music: music)),
                  ]),
                ),
              ),
            ),
          ),
        ),
      );
    });
  }
}

/// What the Add button offers: the main three side by side on top, the rest under a title each (K1136), as
/// pCloud has it.
class AddSheet extends StatelessWidget {
  const AddSheet({super.key, required this.photos, required this.camera, required this.files, required this.folder, required this.text, required this.video});
  final VoidCallback photos, camera, files, folder, text, video;

  @override
  Widget build(BuildContext context) {
    Widget group(String title) => Padding(
          padding: const EdgeInsets.fromLTRB(Gap.screen, 12, Gap.screen, 2),
          child: Align(alignment: AlignmentDirectional.centerStart, child: Text(title, style: context.type.labelMedium?.copyWith(color: context.kb.muted, fontWeight: FontWeight.w600))),
        );
    return Column(mainAxisSize: MainAxisSize.min, children: [
      Padding(
        padding: const EdgeInsets.fromLTRB(8, 4, 8, 10),
        child: Row(children: [
          // Four on top, the video left of the camera (K1308).
          SheetTopAction(LucideIcons.images, t('Photos'), photos, primary: true),
          SheetTopAction(LucideIcons.video, t('Video'), video),
          SheetTopAction(LucideIcons.camera, t('Camera'), camera),
          SheetTopAction(LucideIcons.upload, t('Files'), files),
        ]),
      ),
      Divider(height: 1, color: context.kb.line),
      group(t('Create')),
      SheetItem(dense: true, icon: LucideIcons.folderPlus, label: t('New folder'), onTap: folder),
      SheetItem(dense: true, icon: LucideIcons.filePlus, label: t('New text document'), onTap: text),
      const SizedBox(height: 8),
    ]);
  }
}
