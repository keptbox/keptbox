import 'dart:async';
import 'dart:io';

import 'package:path_provider/path_provider.dart';
import 'dart:ui';

import 'package:flutter/material.dart';
import 'package:image_picker_android/image_picker_android.dart';
import 'package:image_picker_platform_interface/image_picker_platform_interface.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:flutter/services.dart';
import 'package:flutter_localizations/flutter_localizations.dart';
import 'package:audio_service/audio_service.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'albums_layout.dart';
import 'api.dart';
import 'arrivals.dart' show ArrivalWatch;
import 'app_login.dart';
import 'audio.dart';
import 'offline.dart';
import 'cache_limit.dart';
import 'song_plays.dart';
import 'start_page.dart';
import 'transfers.dart';
import 'backup_monitor.dart';
import 'connection.dart';
import 'proven_line.dart';
import 'locked.dart' show LockedBackup, LockedMoves;
import 'locked_phone.dart';
import 'disks.dart';
import 'i18n.dart';
import 'package:keptbox_folders/keptbox_folders.dart';
import 'notify.dart' show Notify, onNotificationTap;
import 'phone.dart';
import 'phone_folders.dart';
import 'screens/actions.dart' show pickFolderAt;
import 'screens/files.dart' show FilesScreen, HiddenFiles;
import 'screens/login.dart';
import 'screens/sections.dart' show SavedScreen;
import 'screens/shell.dart';
import 'screens/backup.dart';
import 'screens/transfers_screen.dart';
import 'photo_timeline.dart' show PhotoMarks;
import 'screens/viewer.dart' show openFile, inPip, pipClosed, loadVideoChoices;
import 'session.dart';
import 'tailnet.dart';
import 'text_drafts.dart';
import 'share_in.dart';
import 'works.dart';
import 'ui/theme.dart';
import 'phone_copies.dart';
import 'ui/widgets.dart' show askSure, DragClosesMenus, PopupWatch, messenger, navigator, phonePicture, thumbCache;
import 'whats_new.dart';
import 'window_opens.dart';
import 'on_screen_timer.dart';

/// In this order, because the choice is stored by position.
enum AppTheme { system, light, dark, amoled }

final themeChoice = ValueNotifier(AppTheme.system);

Future<void> chooseTheme(AppTheme theme) async {
  themeChoice.value = theme;
  (await SharedPreferences.getInstance()).setInt('theme', theme.index);
}

Future<void> chooseAccent(Accent accent) async {
  accentChoice.value = accent;
  (await SharedPreferences.getInstance()).setInt('accent', accent.index);
}

Future<void> chooseFolderLook(FolderLook look) async {
  folderLook.value = look;
  (await SharedPreferences.getInstance()).setInt('folder-look', look.index);
}

Future<void> chooseFileLook(FileLook look) async {
  fileLook.value = look;
  (await SharedPreferences.getInstance()).setInt('file-look', look.index);
}

Future<void> chooseFolderColour(Accent colour) async {
  folderColour.value = colour;
  (await SharedPreferences.getInstance()).setInt('folder-colour', colour.index);
}

/// The accent and the folders' look, as chosen last. Not chosen: the balanced blue in the light, the vivid one
/// in the dark, and gradient folders (2026-12-06, the owner). The first blue, no longer offered, is "not chosen".
void loadLook(SharedPreferences prefs) {
  accentChoice.value = Accent.values[(prefs.getInt('accent') ?? Accent.blue.index).clamp(0, Accent.values.length - 1)];
  folderLook.value = FolderLook.values[(prefs.getInt('folder-look') ?? FolderLook.twoTone.index).clamp(0, FolderLook.values.length - 1)];
  if (folderLook.value == FolderLook.shaded) folderLook.value = FolderLook.gradient; // one gradient now (K910)
  fileLook.value = FileLook.values.elementAtOrNull(prefs.getInt('file-look') ?? 0) ?? FileLook.letters;
  folderColour.value = Accent.values[(prefs.getInt('folder-colour') ?? Accent.iYellow.index).clamp(0, Accent.values.length - 1)];
  Disks.instance.loadLook(prefs);
}

Future<void> _forgetVaultLeftovers() async {
  try {
    // The film of a motion photo of the locked folder, too, if Android ended the app as it played.
    for (final name in ['vault', 'motion']) {
      final left = Directory('${(await getTemporaryDirectory()).path}/$name');
      if (await left.exists()) await left.delete(recursive: true);
    }
  } on Object {
    // Gone already, or the phone would not say where: the vault's own lock removes it too.
  }
}

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  HttpOverrides.global = ProvenLines(); // before anything opens a connection
  await I18n.load(PlatformDispatcher.instance.locale.languageCode);
  // What an open vault decrypted, left by an app Android ended: gone at every start, not only when the
  // vault's screen is next opened (review F6). The vault is never open before this.
  unawaited(_forgetVaultLeftovers());
  // The phone's own gallery view, instead of a file browser. Off unless asked for.
  final picker = ImagePickerPlatform.instance;
  if (picker is ImagePickerAndroid) picker.useAndroidPhotoPicker = true;
  // Without the server, a photo of the phone's own still has its picture in the grids: Android's.
  phonePicture = (n) async {
    final asset = await PhoneCopies.instance.knownAsset(n.id);
    return asset == null ? null : phoneThumbnail(asset, size: 256);
  };
  final prefs = await SharedPreferences.getInstance();
  themeChoice.value = AppTheme.values[(prefs.getInt('theme') ?? 0).clamp(0, AppTheme.values.length - 1)];
  loadLook(prefs);
  loadStartPage(prefs);
  await loadVideoChoices();
  unawaited(PhotoMarks.instance.kept()); // before Photos asks
  // A part of a screen that fails says so in few words, not in a grey block. What is wrong is in Logs.
  ErrorWidget.builder = (_) => const Center(child: Text('!', textDirection: TextDirection.ltr, style: TextStyle(color: Color(0xFF8A8A8A), fontSize: 14)));
  // What goes wrong in Dart is kept where the person can read it: see Logs.
  FlutterError.onError = (e) {
    FlutterError.presentError(e);
    noteError('${e.exception}\n${e.stack}');
  };
  PlatformDispatcher.instance.onError = (e, stack) {
    noteError('$e\n$stack');
    return true;
  };
  unawaited(Folders.tidyChannels().catchError((_) {}));
  await Offline.instance.load();
  await AlbumsLayout.instance.load(); // before the page is first drawn: it does not change under the eye
  await HiddenFiles.instance.load(); // before the first list: Home's leaves them out as chosen
  PaintingBinding.instance.imageCache
    ..maximumSize = 2000
    ..maximumSizeBytes = 200 << 20;
  await SavedFiles.load();
  SongPlays.instance.follow(Music.instance);
  await AudioService.init(
    builder: () => MusicControls(Music.instance),
    config: AudioServiceConfig(androidNotificationChannelId: 'app.keptbox.keptbox.player', androidNotificationChannelName: t('Music'), androidNotificationIcon: 'drawable/ic_stat_keptbox', androidNotificationOngoing: true),
  );
  if (Platform.isAndroid && await windowOpens()) {
    // That may have taken days: a backup in the background has written to these, and the phone may speak another language by now.
    await prefs.reload();
    await I18n.load(PlatformDispatcher.instance.locale.languageCode);
  }
  // Old copies go after a few days, and the whole cache keeps to its limit (K1403).
  unawaited(Transfers.instance.prune().then((_) => CacheLimit.instance.enforce()));
  unawaited(_dropOldPreviews());
  try {
    Api.device = await platform.invokeMethod<String>('deviceName') ?? Api.device;
    await phoneName();
  } on Exception {
    // The plain name, then.
  }
  onNotificationTap = openNotified;
  unawaited(Notify.listen());
  runApp(const KeptBoxApp());
}

/// A tap on a notification opens what it was about, over whatever is open, once the app's lock is passed.
Future<void> openNotified(String? payload) async {
  await AppLock.passed();
  final nav = navigator.currentState;
  if (nav == null) return;
  if (payload == 'alarm') {
    nav.popUntil((r) => r.isFirst); // Home says it, with the way back
    Shell.ask?.call('home');
  }
  if (payload == 'transfers') TransfersScreen.open(nav);
  final app = App.current;
  if (payload == 'arrivals' && app != null) {
    nav.popUntil((r) => r.isFirst);
    await ArrivalWatch.instance.look(app.api);
    await ArrivalWatch.instance.open(nav, app).catchError((_) {}); // not put away: Home says it again
  }
  if (payload == 'backup' && app != null) nav.push(MaterialPageRoute(builder: (_) => BackupScreen(app: app)));
}

class KeptBoxApp extends StatelessWidget {
  const KeptBoxApp({super.key, this.session});
  final Session? session;

  @override
  Widget build(BuildContext context) => ListenableBuilder(
        listenable: Listenable.merge([themeChoice, accentChoice, folderColour]),
        builder: (_, _) => _app(themeChoice.value, accentChoice.value, folderColour.value),
      );

  Widget _app(AppTheme mode, Accent accent, Accent folders) => MaterialApp(
          title: 'KeptBox',
          debugShowCheckedModeBanner: false,
          themeMode: switch (mode) { AppTheme.system => ThemeMode.system, AppTheme.light => ThemeMode.light, _ => ThemeMode.dark },
          theme: themeOf(KB.light.withAccent(accent).withFolders(folders), Brightness.light),
          darkTheme: themeOf((mode == AppTheme.amoled ? KB.amoled : KB.dark).withAccent(accent).withFolders(folders), Brightness.dark),
          scaffoldMessengerKey: messenger,
          navigatorKey: navigator,
          navigatorObservers: [PopupWatch()],
          // Follows the phone: without these Flutter stays in English, left to right.
          localizationsDelegates: GlobalMaterialLocalizations.delegates,
          supportedLocales: const [Locale('en'), Locale('tr'), Locale('es'), Locale('de'), Locale('fr'), Locale('pt'), Locale('zh'), Locale('ja'), Locale('ru'), Locale('ar')],
          // The bar is above every page, also a video; the lock above all of it, whatever opened it.
          builder: (context, child) => AnnotatedRegion(
            value: phoneBars(context.kb, Theme.of(context).brightness), // a page without a bar of its own
            child: AppLock(child: DragClosesMenus(child: Stack(children: [child!, const TransferBar()]))),
          ),
          home: Start(session: session ?? Session()),
        );
}

/// Opens where the last visit ended: the files, or the sign-in screen.
class Start extends StatefulWidget {
  const Start({super.key, required this.session});
  final Session session;
  @override
  State<Start> createState() => _StartState();
}

class _StartState extends State<Start> with WidgetsBindingObserver {
  Tailnet? tailnet;
  Api? api;
  Me? me;
  Connection? connection;
  bool loading = true;
  String? problem; // signed in, but the server cannot be used right now
  Timer? retry;
  final waiting = <SharedFile>[];
  bool came = false; // opened for something: a file sent here, a shortcut, a notification

  @override
  void initState() {
    super.initState();
    if (Platform.isAndroid) {
      tailnet = Tailnet(() {
        connection?.expect();
        _say(t('Turning on Tailscale…'));
      }, _reaches,
        needed: () => _asking(false, Connection.onlyThroughTailscale),
        onLine: _newLine);
    }
    WidgetsBinding.instance.addObserver(this);
    _restore();
  }

  @override
  void dispose() {
    tailnet?.dispose();
    WidgetsBinding.instance.removeObserver(this);
    retry?.cancel();
    super.dispose();
  }

  Future<bool> _asking(bool signedOut, Future<bool> Function(Api) what) async {
    final a = await widget.session.restore();
    return a == null ? signedOut : what(a);
  }

  Future<bool> _reaches() => _asking(true, (a) async => !(await Connection.load(a)).unreachable);

  void _newLine() {
    final c = connection;
    if (c != null) {
      unawaited(c.newLine());
    } else if (problem != null) {
      unawaited(_again());
    }
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed) unawaited(Transfers.instance.pruneShares());
  }

  int _turn = 0; // one more whenever somebody signs in or out: what was asked before that is about nobody here
  Future<void> _open() async {
    final turn = _turn;
    bool still() => turn == _turn;
    final opened = await openSession(widget.session, still: still, onSession: tailnet?.signedIn, onKnown: !loading ? null : (known) {
      if (!mounted || !still()) return;
      setState(() {
        api = known.api;
        me = known.me;
        connection = known.connection;
        loading = false;
      });
    });
    if (!still()) return;
    if (opened.api == null && opened.problem == null) _nobody();
    api = opened.api;
    me = opened.me;
    connection = opened.connection;
    problem = opened.problem;
    if (problem != null) {
      retry ??= OnScreenTimer.periodic(const Duration(seconds: 15), (_) => _again());
    } else {
      retry?.cancel();
      retry = null;
    }
  }

  /// Nobody is signed in from here on: the pages that are open were that person's, and nothing opens for them any more.
  void _nobody() {
    _turn++;
    App.current = _account = null;
    navigator.currentState?.popUntil((r) => r.isFirst);
  }

  Future<void> _again() async {
    await _open();
    if (!mounted) return;
    setState(() {});
    if (api != null) _startBackup();
  }

  Future<void> _restore() async {
    await _open();
    if (mounted) setState(() => loading = false);
    await removeLeftovers(); // after the screen is up: clean-up must never hold the app back
    _startBackup();
    platform.setMethodCallHandler((call) async {
      if (call.method == 'shared') await _receive();
      if (call.method == 'signInLink') await _signInLink();
      if (call.method == 'openNode') await _openNode();
      if (call.method == 'pipChanged') inPip.value = call.arguments == true;
      if (call.method == 'pipClosed') pipClosed.value++;
    });
    await _receive();
    await _signInLink();
    await _openNode();
    // Started by a tap on a notification, of this app or of its background task.
    final notified = await Notify.startedBy();
    if (api != null && notified != null) {
      await WidgetsBinding.instance.endOfFrame;
      openNotified(notified);
      came = true;
    }
    await _whatsNew();
  }

  // Once after an update, and only to a person who just opened the app: the next time, if they came for something.
  Future<void> _whatsNew() async {
    if (!await WhatsNew.due(signedIn: api != null || problem != null) || came || api == null) return;
    await AppLock.passed();
    await WidgetsBinding.instance.endOfFrame;
    final at = navigator.currentContext;
    if (at == null || !at.mounted || navigator.currentState!.canPop()) return;
    await WhatsNew.show(at);
  }

  // From a shortcut on the phone's home screen.
  Future<void> _openNode() async {
    final a = api;
    if (a == null) return;
    await AppLock.passed();
    try {
      final open = await platform.invokeMethod<Map<Object?, Object?>>('takeOpenNode');
      final at = navigator.currentContext;
      if (open != null) came = true;
      if (open?['do'] case final String what) return what == 'backup' ? await openNotified('backup') : Shell.ask?.call(what);
      final id = open?['id'] as String?;
      if (id == null || !isNodeId(id) || at == null) return; // any app can send one
      // A folder's shortcut opens the folder with no word from the server, so with no network it shows what
      // the phone knows of it (K1202, K1305). Older shortcuts say neither name nor kind: those ask.
      final name = open?['name'] as String?, dir = open?['dir'] as bool?;
      if (dir == true && name != null) {
        if (!at.mounted) return;
        await Navigator.of(at).push(MaterialPageRoute(builder: (_) => FilesScreen(api: a, folderId: id, title: name, app: App.current, ownershipUnknown: true)));
        return;
      }
      final n = await a.node(id);
      if (!at.mounted) return;
      if (n.isDir) {
        await Navigator.of(at).push(MaterialPageRoute(builder: (_) => FilesScreen(api: a, folderId: n.id, title: n.name, app: App.current, ownershipUnknown: n.ownershipUnknown)));
      } else {
        await openFile(at, a, [n], n);
      }
    } on ApiError catch (e) {
      _say(e.message, Notice.warning); // it may be gone
    } on MissingPluginException {
      // Not on a phone.
    }
  }

  // Back from the server's sign-in page.
  Future<void> _signInLink() async {
    try {
      final link = await platform.invokeMethod<String>('takeSignInLink');
      if (link == null) return;
      final done = await finishAppLogin(link);
      if (done != null) await _signedIn(done.$1, done.$2);
    } on ApiError catch (e) {
      _say(e.message, Notice.error);
    } on PlatformException {
      _say(t('Something went wrong'), Notice.error); // the phone's store of secrets did not open
    } on MissingPluginException {
      // Not on a phone.
    }
  }

  // A person who opens the app sees the backup happen, instead of waiting for Android.
  Future<void> _startBackup() async {
    final a = api, m = me;
    if (a == null || m == null) return;
    try {
      await scheduleBackup(); // also moves an install from before to the current way
    } on Exception {
      // Android's scheduling is not there in tests, and the run below does not need it.
    }
    if (connection case final c?) BackupMonitor.instance.reaches = c.answers;
    await BackupMonitor.instance.run(a, m.rootId);
  }

  // Files sent here from other apps, through Android's share menu. They wait
  // for the sign-in if nobody is signed in yet.
  Future<void> _receive() async {
    await AppLock.passed();
    final batch = await takeShared();
    waiting.addAll(batch.files);
    if (batch.files.isNotEmpty || batch.onlyText || batch.unreadable > 0) came = true;
    if (batch.onlyText) _say(t('Only files can be sent to KeptBox.'), Notice.warning);
    if (batch.unreadable > 0) _say(t('{n} files could not be read from the other app.', {'n': batch.unreadable}), Notice.warning);
    final a = api, m = me;
    if (a == null || m == null || waiting.isEmpty || !mounted) return;
    final items = [...waiting];
    waiting.clear();
    final app = _app(a, m, connection!);
    final said = await receiveShared(context, a, m.rootId, items, pick: () => pickFolderAt(navigator.currentContext ?? context, app, title: t('Upload to…'), action: t('Upload here'), shared: (r) => r.add));
    if (said != null) _say(said, said == t('Shared to KeptBox') ? Notice.success : Notice.error);
  }

  void _say(String text, [Notice kind = Notice.info]) => messenger.currentState?.showSnackBar(noticeBar(text, kind));

  Future<void> _signedIn(Api a, Me m) async {
    _turn++;
    await (await SharedPreferences.getInstance()).setString(lastServerKey, a.base); // filled in after signing out
    await useAccount('${a.base}|${m.username}', root: m.rootId);
    await widget.session.save(a);
    tailnet?.signedIn(true);
    await rememberMe(m);
    await Connection.forgetProof();
    final way = await Connection.load(a);
    await way.learnProofKey();
    setState(() {
      api = a;
      me = m;
      connection = way;
    });
    await _receive();
  }

  bool _signingOut = false;

  Future<void> _signOut({bool stopRetry = false}) async {
    if (_signingOut) return;
    _signingOut = true;
    try {
      final prefs = await SharedPreferences.getInstance();
      if (!mounted) return;
      if (TextDraft.hasAny(prefs) && !await askSure(context,
        title: t('You have unsaved text. Sign out and delete it?'), confirm: t('Sign out'), danger: true,
      )) {
        return;
      }
      final account = (me ?? await rememberedMe())?.username ?? '', alone = <LockedCopy>[];
      try {
        alone.addAll([for (final c in await LockedPhone.instance.of(account)) if (c.node == null) c]);
      } on Exception {
        // Not readable now: nothing of it is touched either way.
      }
      if (alone.isNotEmpty && (!mounted || !await askSure(context,
        title: alone.length == 1 ? t('One item in the locked folder is only on this phone') : t('{n} items in the locked folder are only on this phone', {'n': alone.length}),
        body: t('They stay on this phone and are there again when you sign in with this account. They are lost if KeptBox is removed from this phone first.'),
        confirm: t('Sign out'), danger: true,
      ))) {
        return;
      }
      // What is kept here goes with the sign-out. With the server gone, that is the last there is of it.
      final away = api == null || (connection?.unreachable ?? false), last = away ? Offline.instance.files.length : Offline.instance.aloneCount;
      if (last > 0 && (!mounted || !await askSure(context,
        title: last == 1 ? t('One file kept on this phone may be the last copy') : t('{n} files kept on this phone may be the last copies', {'n': last}),
        body: t('What your server no longer has, or cannot be asked about now, is deleted from this phone when you sign out. To keep it, save it from “On this phone” first.'),
        confirm: t('Sign out'), danger: true,
      ))) {
        return;
      }
      _turn++;
      tailnet?.signedIn(false);
      if (stopRetry) {
        retry?.cancel();
        retry = null;
      }
      // The address in use now is the one to sign in at next, perhaps as someone else.
      // With the server away there is none here, only the one that was kept.
      final a = api ?? await widget.session.restore();
      if (a != null) await prefs.setString(lastServerKey, a.base);
      await LockedMoves.instance.end();
      await LockedBackup.instance.end();
      ServerWorks.instance.clear();
      await Offline.instance.clear(); // what was kept is that person's
      try {
        await a?.logout();
      } on Exception {
        // Offline: the token is forgotten here anyway.
      }
      await widget.session.clear();
      await forgetMe();
      await forgetPhone();
      if (!mounted) return;
      setState(() {
        api = null;
        me = null;
        problem = null;
      });
      _nobody();
    } finally {
      _signingOut = false;
    }
  }

  /// One for as long as the same account is open: pages hold on to it, and speak to each other through it. A new one was
  /// made for every build, and what was asked of the new one nobody heard.
  App? _account;
  App _app(Api a, Me m, Connection way) {
    final had = _account;
    if (had != null && identical(had.api, a) && identical(had.connection, way) && had.me.rootId == m.rootId) {
      App.current = had;
      return had..me = m;
    }
    return _account = App(api: a, me: m, connection: way, signOut: _signOut);
  }

  @override
  Widget build(BuildContext context) {
    if (loading) return const Scaffold(body: Center(child: CircularProgressIndicator()));
    if (problem != null) {
      return Unreachable(
        message: problem!,
        onRetry: _again,
        onSignOut: () => _signOut(stopRetry: true),
      );
    }
    if (api == null || me == null || connection == null) return LoginScreen(onSignedIn: _signedIn);
    return Shell(app: _app(api!, me!, connection!));
  }
}

/// Signed in, and the server is away: at the door of the house, or its disk is not connected.
class Unreachable extends StatelessWidget {
  const Unreachable({super.key, required this.message, required this.onRetry, required this.onSignOut});
  final String message;
  final VoidCallback onRetry, onSignOut;
  @override
  Widget build(BuildContext context) => Scaffold(
        body: Center(
          child: Padding(
            padding: const EdgeInsets.all(32),
            child: Column(mainAxisSize: MainAxisSize.min, children: [
              Icon(LucideIcons.cloudOff, size: 44, color: context.kb.faint),
              const SizedBox(height: 18),
              Text(message, textAlign: TextAlign.center, style: context.type.bodyLarge),
              const SizedBox(height: 8),
              Text(t('You are still signed in, and nothing was lost. Trying again by itself.'), textAlign: TextAlign.center, style: context.type.bodySmall),
              const SizedBox(height: 20),
              FilledButton(onPressed: onRetry, child: Text(t('Try again'))),
              OutlinedButton(onPressed: () => Navigator.of(context).push(MaterialPageRoute(builder: (_) => const SavedScreen())), child: Text(t('On this phone'))),
              TextButton(onPressed: onSignOut, child: Text(t('Sign out'))),
            ]),
          ),
        ),
      );
}

/// Before one size served all grids, the same picture was kept in up to four sizes. Once, to free that.
Future<void> _dropOldPreviews() async {
  try {
    final p = await SharedPreferences.getInstance();
    if (p.getBool('previews-one-size') ?? false) return;
    await thumbCache.emptyCache();
    await p.setBool('previews-one-size', true);
  } on Exception {
    // The next start.
  }
}
