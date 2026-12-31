import 'dart:convert';
import 'dart:io';
import 'dart:async';
import 'dart:ui' as ui;

import 'package:file_picker/file_picker.dart';
import 'package:flutter/foundation.dart' show listEquals;
import 'package:flutter/material.dart';
import 'package:connectivity_plus/connectivity_plus.dart';
import 'package:flutter/services.dart';
import 'package:image_picker/image_picker.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:path_provider/path_provider.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:video_player/video_player.dart';

import '../api.dart';
import '../backup_monitor.dart';
import '../folder_backup.dart';
import '../i18n.dart';
import '../local_copy.dart';
import '../native_cipher.dart';
import '../phone_words.dart';
import '../posters.dart';
import '../notify.dart';
import '../offline.dart';
import '../phone.dart' show RealPhone, namelessShortcuts;
import '../share_in.dart';
import '../transfers.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import '../pool.dart';
import '../put_where.dart' show shotName;
import '../vault.dart';
import '../vault_key.dart';
import 'file_sheet.dart' show SheetAction, SheetGroup;
import 'files.dart' show FileCard, FileTile, PathBar, ThereAgain, ViewChoice, ViewMenu, endingOf, freeFolderName, fileGrid, fileGridPadding, listHandle, showSortMenu, sorted;
import 'gallery.dart' show ImageScreen;
import 'sections.dart' show deviceName;
import 'share_sheet.dart' show linkPage;
import 'share_targets.dart';
import 'shell.dart' show App, guard, say, wordsFor, Notice;
import 'viewer.dart';

/// On the root navigator: a vault has the whole screen, without the navigation under it.
/// [bring] is what moves in once the vault is open, so that there is one unlock screen for all.
/// [at]: the vault's folder to show once it is open, as for something sent into it.
Future<void> openVault(BuildContext context, App app, {List<Node> bring = const [], bool showPhones = false, String? at}) =>
    Navigator.of(context, rootNavigator: true).push(MaterialPageRoute(settings: const RouteSettings(name: _route), builder: (_) => VaultScreen(api: app.api, me: app.me, bring: bring, showPhones: showPhones, at: at)));

class VaultScreen extends StatefulWidget {
  const VaultScreen({super.key, required this.api, required this.me, this.bring = const [], this.showPhones = false, this.at});
  final String? at;
  final Api api;
  final Me me;
  final List<Node> bring;
  final bool showPhones; // brought here to allow this phone: that opens as soon as the vault does
  @override
  State<VaultScreen> createState() => _VaultScreenState();
}

enum _Status { loading, away, none, locked, open, confirm }

const _route = 'vault';

class _VaultScreenState extends State<VaultScreen> with WidgetsBindingObserver, ThereAgain {
  static const idle = Duration(minutes: 15);
  // Looking something up in another app must not mean opening the vault again. Longer than
  // this in the background, and it locks when the app comes back.
  static const grace = Duration(minutes: 1);
  static const thumbnailBytes = 32 << 20;
  static const largestPosterSource = 600 << 20; // beyond this a video keeps its icon
  Vault? vault;
  _Status status = _Status.loading;
  List<VaultFile> files = [];
  final secret = TextEditingController();
  final secretFocus = FocusNode(); // where "Use the vault password" on the fingerprint prompt leads
  final repeat = TextEditingController();
  final code = TextEditingController(); // the authenticator's, when the account has two-factor on
  bool askCode = false;
  String? recovery; // shown once, right after making the vault
  bool understood = false, saved = false;
  bool useRecovery = false, working = false, showSecret = false;
  // The file picker and other apps showing a file put this app in the background.
  // That must not lock the vault and pull the file from under them.
  bool away = false;
  bool handed = false; // given to another app with Share: kept until the vault locks
  String? error;
  Timer? timer;
  DateTime touched = DateTime.now();
  DateTime? leftAt;
  bool leftWhileWorking = false;
  bool fingerprint = false;
  late final view = ViewChoice('vault-grid', grid: true, onChange: () {
    if (mounted) setState(() {});
  });
  bool get grid => view.grid;
  String sortKey = 'name';
  bool descending = false;
  final scroll = ScrollController();
  static const _sortKey = 'vault-sort';
  bool _phonesShown = false;
  double? progress;
  String? moving; // says which of several, while they move
  int _jobs = 0; // what [_work] has under way: the list can be used meanwhile
  bool get busy => working || _jobs > 0;
  final _running = <Future<void>>{};

  // The viewer over this page follows both: what is in the folder, and whether something is being fetched.
  final _pictured = ValueNotifier<List<Node>>(const []);
  final _busy = ValueNotifier<(bool, double?)>((false, null));
  final _films = <VaultFeed>[]; // the last few opened: one swiped back to is still there
  String path = ''; // the vault folder on screen
  String query = '';
  bool searching = false;
  final picked = <String>{};
  late List<Node> incoming = widget.bring;
  late final keys = VaultKeyStore(widget.me.username);
  final pictures = <String, Future<ImageProvider?>>{}; // decrypted for showing, gone when it locks
  final smallAtOnce = MemoryBudget(6); // small pictures side by side; whole files one at a time
  bool backfilling = false;
  final wholes = <String, Future<File?>>{}; // the same, of full size
  Future<void> pictureQueue = Future.value();

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    secureScreen(true);
    view.load();
    SharedPreferences.getInstance().then((p) {
      final had = p.getStringList(_sortKey);
      if (had != null && had.length == 2 && mounted) {
        setState(() {
          sortKey = had.first;
          descending = had.last == 'down';
        });
      }
    });
    _load();
  }

  @override
  void setState(VoidCallback fn) {
    super.setState(fn);
    _busy.value = (busy, progress);
    if (!_viewing) return;
    final now = _pictures();
    if (!listEquals([for (final n in now) (n.id, n.name)], [for (final n in _pictured.value) (n.id, n.name)])) _pictured.value = now;
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    timer?.cancel();
    scroll.dispose();
    secret.dispose();
    secretFocus.dispose();
    repeat.dispose();
    code.dispose();
    // Leaving the vault while it seals or sends: it locks once that is done, not half way, which made
    // a big move start over.
    final v = vault;
    if (_running.isNotEmpty) {
      Future.wait([for (final job in _running) job.then<void>((_) {}, onError: (Object _, StackTrace _) {})]).then((_) => v?.lock());
    } else {
      v?.lock();
    }
    secureScreen(false);
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed) {
      final back = away;
      away = false;
      leftWhileWorking = false;
      // A timer does not run while Android has the app frozen: the clock tells.
      // A film that played on, in the small window or with the screen off, kept it in use.
      final since = leftAt != null && touched.isAfter(leftAt!) ? touched : leftAt;
      final gone = since == null ? Duration.zero : DateTime.now().difference(since);
      leftAt = null;
      if ((vault?.isOpen ?? false) && !busy && (gone > grace || DateTime.now().difference(touched) > idle)) {
        _lock();
      } else if (back && !busy && !handed) {
        _forgetShown(); // what another app was showing
      }
    }
    if (state == AppLifecycleState.detached && !busy) leftAt = touched = DateTime(0); // closed, though the app lives on for a transfer
    if (state == AppLifecycleState.paused && !away) {
      if (busy) {
        leftWhileWorking = true;
      } else {
        leftAt = DateTime.now();
      }
    }
  }

  Future<void> _forgetShown() async {
    pictures.clear();
    wholes.clear();
    await vault?.forgetOpened();
    if (mounted) setState(() {});
  }

  void _touch() {
    timer?.cancel();
    touched = DateTime.now();
    if (vault?.isOpen ?? false) timer = Timer(idle, () => busy ? _touch() : _lock());
  }

  Future<void> _lock() async {
    timer?.cancel();
    handed = false;
    pictures.clear();
    wholes.clear();
    try {
      await vault?.lock();
    } finally {
      if (mounted) {
        setState(() {
          files = [];
          picked.clear();
          status = _Status.locked;
        });
      }
    }
    if (!mounted) return;
    Navigator.of(context).popUntil((r) => r.settings.name == _route || r.isFirst); // what was open goes too
  }

  Future<void> _load() async {
    final temp = await getTemporaryDirectory();
    final v = Vault(widget.api, widget.me.rootId, Directory('${temp.path}/vault'))..sealedPictures = Directory('${temp.path}/vault-pictures');
    v.onAnew = _anew;
    await trustCipher(NativeCipher(), Directory('${temp.path}/vault-check'));
    fileSha256 = nativeSha256;
    debugPrint('vault cipher: $cipherName');
    await v.lock(); // what a crash may have left
    try {
      final found = await v.load();
      if (!mounted) return;
      final saved = found && await keys.has();
      setState(() {
        vault = v;
        failed = error = null;
        // Only in the app, and no header: this app signed in through the browser and is not the app's
        // own yet (review F1). The account password, once, makes it so.
        status = found ? _Status.locked : (v.appOnly ? _Status.confirm : _Status.none);
        fingerprint = saved;
      });
      if (saved && v.older == null) await _unlockWithFinger(); // an older header is said first
    } on VaultError catch (e) {
      failed = e;
      _fail(t('This vault looks changed on the server and is not safe to open.'), _Status.away);
    } catch (e, stack) {
      failed = e;
      _fail(wordsFor(e, stack), _Status.away);
    }
  }

  /// The open vault was deleted on another device: what is there now is asked for, and why is said.
  Future<void> _anew() async {
    await _lock();
    await _load();
    if (mounted && error == null) setState(() => error = Vault.anewText);
  }

  @override
  Future<void> loadAgain() => _load();

  void _fail(String message, [_Status? next]) {
    if (!mounted) return;
    setState(() {
      error = message;
      working = false;
      status = next ?? status;
    });
  }

  int _placesAt = 0; // the opening whose drop places were brought up to date

  // What is in each folder, at any depth (K728): worked out here, the server cannot read the names.
  Map<String, int>? _sizes;
  List<VaultFile>? _sizesOf;
  int _sizeOf(VaultFile folder) {
    if (!identical(_sizesOf, files)) {
      _sizesOf = files;
      _sizes = {};
      for (final f in files) {
        if (f.isFolder) continue;
        final parts = f.folder.split('/').where((p) => p.isNotEmpty).toList();
        for (var i = 1; i <= parts.length; i++) {
          final at = parts.take(i).join('/');
          _sizes![at] = (_sizes![at] ?? 0) + f.size;
        }
      }
    }
    return _sizes![folder.path] ?? 0;
  }

  Future<void> _refresh() async {
    if (_placesAt != vault!.opens) {
      _placesAt = vault!.opens;
      await _syncPlaces();
    }
    final v = vault!, seen = Completer<void>();
    var before = VaultBehind.instance.shown;
    void show(List<VaultFile> found) {
      if (mounted && v.isOpen) setState(() => files = VaultBehind.instance.over(found, before));
      if (!seen.isCompleted) seen.complete();
    }

    // What was dropped while it was locked is shown at once and taken in behind the list. The page can be left meanwhile: the
    // vault locks when it is done, not half way (issue #5).
    final all = v.list(asking: () => before = VaultBehind.instance.shown, first: (found) {
      _jobs++;
      show(found);
    }), taking = all.then<void>((_) {}, onError: (_) {});
    _running.add(taking);
    all.then((found) {
      final behind = seen.isCompleted;
      show(found);
      if (behind) _tookIn();
    }, onError: (Object e, StackTrace s) {
      if (!seen.isCompleted) return seen.completeError(e, s);
      _tookIn(); // shown as it was: the next look goes on
    }).whenComplete(() => _running.remove(taking));
    await seen.future;
    if (v.late case final key? when recovery == null) await _showRecovery(key);
    unawaited(_backfill());
  }

  Future<void> _tookIn() async {
    _jobs--;
    if (!mounted) return;
    setState(() {});
    if (leftWhileWorking && _jobs == 0) {
      leftWhileWorking = false;
      await _lock();
    }
  }

  /// Shown as done at once, the server told behind it (the owner, 2026-12-24: deleting made one wait). What it does not
  /// take comes back, with why.
  void _behind(Map<String, VaultFile?> as, Future<List<Refused>> Function() job, {bool deletes = false}) {
    final was = {for (final f in files) if (as.containsKey(f.id)) f.id: f};
    final going = VaultBehind.instance.run(as, job);
    setState(() {
      picked.clear();
      files = VaultBehind.instance.over(files);
    });
    void back(Iterable<String> ids, String why) {
      if (!mounted) return;
      if (vault?.isOpen ?? false) {
        final these = {for (final id in ids) id: ?was[id]};
        setState(() => files = [for (final f in files) if (!these.containsKey(f.id)) f, ...these.values]);
      }
      final n = ids.length;
      say(context, overButton: true, !deletes ? why : n == 1 ? t('1 not deleted: {why}', {'why': why}) : t('{n} not deleted: {why}', {'n': n, 'why': why}), kind: Notice.error, long: true);
    }

    going.then((refused) {
      if (refused.isNotEmpty) back([for (final r in refused) r.id], refused.first.message);
    }, onError: (Object e) => back(as.keys, e is ApiError ? e.message : t('Something went wrong'))).whenComplete(() async {
      if (!mounted || !(vault?.isOpen ?? false)) return;
      try {
        await _refresh();
      } on Exception {
        // As it is shown, until the next look.
      }
    });
  }

  /// This phone may drop only into the vault's folders its backed-up folders go to (review F5). Once per
  /// opening, before what it dropped is taken in, the list says the folders as they are now.
  Future<void> _syncPlaces() async {
    try {
      final mine = await DropperStore(widget.me.rootId).load();
      if (mine == null) return;
      final key = base64.encode(await mine.public()), store = DropperStore(widget.me.rootId);
      if (!await vault!.hasPhone(key)) {
        // Removed from the list, or the vault was started over: what this phone would send nobody could read.
        await store.forget();
        return await noteError('vault: this phone is not on its list any more, and sends only while it is open');
      }
      await vault!.setPhonePlaces(key, await _myPlaces());
      final of = await marksOf(vault!.header!);
      if (!listEquals(of, mine.of)) await store.save(Dropper(mine.seed, mine.box, of: of));
    } on ApiError catch (e) {
      await noteError('vault phone places: ${e.status} ${e.code}');
    } on VaultError {
      await noteError('vault phone places: the server offers an older vault');
    }
  }

  static Future<List<String>> _myPlaces() async => {for (final f in await watchedFolders()) if (f.toVault) f.place}.toList();

  Future<void> _create() async {
    if (secret.text.length < 10) return _fail(t('At least 10 characters.'));
    if (secret.text != repeat.text) return _fail(t('The two passwords are not the same.'));
    setState(() {
      working = true;
      error = null;
    });
    final String key;
    try {
      key = await vault!.create(secret.text);
    } catch (e, stack) {
      return _fail(wordsFor(e, stack));
    }
    secret.clear();
    repeat.clear();
    if (!mounted) return;
    // First of all, whatever comes after it: it is shown once, and nobody else knows it.
    setState(() {
      working = false;
      recovery = key;
      status = _Status.open;
    });
    await vault!.recoveryShown();
    _touch();
    await _work(() async {}); // the list
  }

  // The phones that may back up here while the vault is locked. Only an open vault can say so: that is
  // how a phone comes to know the drop box for certain, and how the list stays out of the server's hands.
  Future<void> _phones() async {
    final v = vault!, store = DropperStore(widget.me.rootId);
    var list = await v.phones();
    final mine = await store.load();
    var myKey = mine == null ? null : base64.encode(await mine.public());
    if (!mounted) return;
    await showPanel(context, (c) => StatefulBuilder(builder: (c, set) {
          final others = list.where((p) => p['key'] != myKey).toList();
          final allowed = myKey != null && list.any((p) => p['key'] == myKey);
          Future<void> change(Future<void> Function() work) async {
            await guard(context, work);
            final now = await v.phones();
            set(() => list = now);
          }

          return SingleChildScrollView(
            child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.start, children: [
              Padding(padding: const EdgeInsets.fromLTRB(22, 2, 22, 4), child: Text(t('Devices'), style: c.type.titleMedium)),
              Padding(padding: const EdgeInsets.fromLTRB(22, 0, 22, 8), child: Text(t('A phone or computer on this list can back up folders into the vault while it is locked, only into the vault\'s folders it backs up to. It can add files, and can read nothing here, not even what it sent. The server can neither read the list nor add to it. A folder added later counts once the vault has been opened on that phone.'), style: c.type.bodySmall)),
              Row2(
                icon: LucideIcons.smartphone,
                title: t('This phone'),
                subtitle: deviceName(Api.device),
                trailing: Switch(
                  value: allowed,
                  onChanged: (on) => change(() async {
                    if (on) {
                      final d = await v.addPhone(deviceName(Api.device), places: await _myPlaces());
                      await store.save(d);
                      await foldersForOpen((await watchedFolders()).where((f) => f.toVault), false);
                      myKey = base64.encode(await d.public());
                    } else {
                      await store.forget();
                      if (myKey != null) await v.removePhone(myKey!);
                      myKey = null;
                    }
                  }),
                ),
              ),
              for (final p in others)
                Row2(
                  icon: LucideIcons.smartphone,
                  title: p['name'] as String,
                  trailing: IconButton(
                    tooltip: t('Stop {name} backing up here', {'name': p['name']}),
                    icon: Icon(LucideIcons.x, size: 18, color: c.kb.muted),
                    onPressed: () async {
                      final sure = await askSure(c, title: t('Stop {name} backing up here', {'name': p['name']}), body: t('What it has sent stays in the vault. What it sends from now on is refused. If it was lost or stolen, this is the thing to do.'), confirm: t('Stop'));
                      if (sure) await change(() => v.removePhone(p['key'] as String));
                    },
                  ),
                ),
              const SizedBox(height: 10),
            ]),
          );
        }));
  }

  Future<void> _changePassword() async {
    final next = await askText(context,
        title: t('Change vault password'),
        body: t('From now on the old password opens nothing. Someone who already has a copy of the server\'s data from before, and the old password, can still open what was in the vault then.'),
        label: t('New vault password'),
        confirm: t('Change'),
        secret: true);
    if (next == null || next.isEmpty || !mounted) return;
    if (next.length < 10) return say(context, overButton: true, t('At least 10 characters.'), kind: Notice.warning);
    var changed = false;
    await _work(() async {
      await vault!.changePassword(next);
      changed = true;
    });
    if (mounted && changed) say(context, overButton: true, t('Vault password changed. The recovery key stays the same.'), kind: Notice.success);
  }

  // The old key stops opening the vault; the new one is shown once, as when the vault was made.
  Future<void> _newRecovery() async {
    final sure = await askSure(context, title: t('New recovery key'), body: t('The recovery key you have now stops working. You will see the new one once, to save it.'), confirm: t('Make a new key'));
    if (!sure || !mounted) return;
    await _work(() async => _showRecovery(await vault!.newRecoveryKey()));
  }

  /// A new recovery key on the screen, before anything else is asked of the server: it is shown once.
  Future<void> _showRecovery(String key) async {
    if (!mounted) return; // the page was left: the next time the vault is opened one is made and shown
    setState(() {
      saved = false;
      recovery = key;
    });
    await vault!.recoveryShown();
    await keys.renew(vault!.header!);
  }

  /// The key behind the fingerprint is not this vault's, or nothing says it is: the password, then.
  Future<void> _fingerIsOld() async {
    await keys.forget();
    await vault!.lock();
    _fail(t('Enter the vault password this time.'));
    if (mounted) setState(() => fingerprint = false);
  }

  int _asked = 0; // times the finger was asked for

  Future<void> _unlockWithFinger() async {
    // A vault started over elsewhere has another key. With the old one it would open empty, and what is
    // added then could not be read by any other device.
    final mine = await keys.isFor(vault!.header!);
    if (mine == false) return _fingerIsOld();
    away = true; // the system's question counts as leaving the app
    final asked = ++_asked;
    setState(() => error = null);
    final key = await keys.read(why: (word) {
      if (!mounted || asked != _asked || status != _Status.locked) return;
      setState(() => error = switch (word) {
            'gone' || 'overtaken' => null,
            'wait' => t('Too many tries. Wait half a minute, or use the vault password.'),
            'locked out' => t('Too many tries. Lock the phone and open it with its PIN, then try again. Or use the vault password.'),
            _ => phoneWords.notRead,
          });
    });
    if (!mounted || asked != _asked) return; // asked once more meanwhile: that one counts
    away = false;
    if (key == null) {
      // "Use the vault password": the field is ready for it. Or the key no longer works: then the button goes.
      final still = await keys.has();
      if (mounted) setState(() => fingerprint = still);
      if (mounted) secretFocus.requestFocus();
      return;
    }
    setState(() {
      working = true;
      error = null;
    });
    try {
      await vault!.unlockWithKey(key);
      await _refresh();
      if (files.isEmpty && (mine == null || vault!.unreadable > 0)) return await _fingerIsOld(); // nothing shows that it is this vault's key
      if (mine == null) await keys.renew(vault!.header!);
      _opened();
    } on ApiError catch (e) {
      _fail(e.message);
    }
  }

  // A browser's vault runs code the server sends; the app's does not. With this on, the server gives
  // browsers no header to try passwords against, and they cannot change the vault.
  Future<void> _toggleAppOnly() async {
    final v = vault;
    if (v == null) return;
    final on = !v.appOnly;
    if (on && !await askSure(context, title: t('Open the vault only in the app?'), body: t('The vault will not open in a browser, and a browser cannot change it. Only the app can turn this off.'), confirm: t('Only in the app'))) return;
    if (!mounted) return;
    if (await guard(context, () => widget.api.setVaultAppOnly(on))) {
      setState(() => v.appOnly = on);
      if (mounted) say(context, overButton: true, on ? t('The vault now opens only in the app.') : t('The vault opens in a browser too.'), kind: Notice.success);
    }
  }

  Future<void> _toggleFinger() async {
    if (fingerprint) {
      await keys.forget();
      if (mounted) setState(() => fingerprint = false);
      return;
    }
    final key = vault?.key;
    if (key == null) return;
    if (!await keys.available()) {
      if (mounted) say(context, overButton: true, t('This phone needs a screen lock for that.'), kind: Notice.warning);
      return;
    }
    away = true; // the system's question counts as leaving the app
    final done = await keys.save(key, vault!.header!, why: (_) {
      if (mounted) say(context, overButton: true, t('The phone did not answer, so this stays off. Try again.'), kind: Notice.warning);
    });
    key.fillRange(0, key.length, 0);
    if (!mounted) return;
    away = false;
    setState(() => fingerprint = done);
    if (done) say(context, overButton: true, phoneWords.vaultOpens, kind: Notice.success);
  }

  // The way back up, in a folder. It stays while files are chosen: the list must not move under the finger.
  PathBar? _way() => status != _Status.open || path.isEmpty || searching
          ? null
          : PathBar(trail: [('', t('Vault')), for (final x in path.split('/').take('/'.allMatches(path).length)) (x, x)], here: path.split('/').last, onUp: _upTo);

  // The count at the top and what can be done at the bottom, where the thumb is, as in My files.
  PreferredSizeWidget _countBar() => AppBar(
        toolbarHeight: 64,
        backgroundColor: context.kb.accentSoft,
        leading: IconButton(tooltip: t('Clear selection'), icon: const Icon(LucideIcons.x), onPressed: () => setState(picked.clear)),
        titleSpacing: 0,
        title: Text(t('{n} selected', {'n': picked.length})),
        bottom: _way(),
        actions: [
          // With everything chosen the same button undoes it.
          if (picked.length < here.length)
            IconButton(tooltip: t('Select all'), icon: const Icon(LucideIcons.checkCheck), onPressed: () => setState(() => picked.addAll(here.map((f) => f.id))))
          else
            IconButton(tooltip: t('Deselect all'), icon: const Icon(LucideIcons.squareMinus), onPressed: () => setState(picked.clear)),
        ],
      );

  Widget _selectionBar() {
    final many = chosen, plain = many.every((f) => !f.isFolder);
    Widget act(String tip, IconData icon, VoidCallback? onTap, {Color? color}) => IconButton(tooltip: tip, onPressed: onTap, icon: Icon(icon, size: 21, color: onTap == null ? context.kb.faint : (color ?? context.kb.text)));
    return Material(
      color: context.kb.raised,
      elevation: 6,
      shadowColor: Colors.black54,
      borderRadius: BorderRadius.circular(28),
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 4),
        child: Row(mainAxisAlignment: MainAxisAlignment.spaceEvenly, children: [
          act(t('Share'), LucideIcons.share2, plain ? () => _share(many) : null),
          act(t('Move to folder…'), LucideIcons.folderInput, () => _moveInside(many)),
          act(t('Move to My files'), LucideIcons.lockOpen, plain ? _takeOutAll : null),
          act(t('Delete for good'), LucideIcons.trash2, () => _deleteAll(many), color: context.kb.danger),
          act(t('More actions'), LucideIcons.ellipsisVertical, many.length == 1 ? () => _menu(many.single, onBar: const {'share', 'move', 'out', 'delete'}) : null),
        ]),
      ),
    );
  }

  // Each opened first, then all handed on together.
  Future<void> _share(List<VaultFile> list) => shareTargets(
        context,
        [for (final f in list) _node(f)],
        link: list.length == 1 ? () => _shareLink(list.single) : null,
        prepare: (send, _, _) => _out(list, (plain) async {
          await send([for (final f in plain) f.path]);
          handed = true; // the vault keeps the copies until it locks
        }),
      );

  Future<void> _takeOutAll() async {
    final list = chosen;
    if (!await askSure(context, title: t('Move to My files'), body: t('{n} files leave the vault. The server can read them again.', {'n': list.length}), confirm: t('Move to My files')) || !mounted) return;
    setState(picked.clear);
    await _work(() async {
      for (final (i, f) in list.indexed) {
        if (mounted) setState(() => moving = t('Moving {i} of {n}', {'i': i + 1, 'n': list.length}));
        await vault!.takeOut(f, progress: _show);
        if (mounted) setState(() => files = [for (final x in files) if (x.id != f.id) x]);
      }
      moving = null;
      progress = null;
      Transfers.instance.arrived.value++;
    });
  }

  // However it was opened: what waits to move in goes now.
  void _opened() {
    if (!mounted) return;
    setState(() {
      working = false;
      status = _Status.open;
      // Asked for a folder (a file sent into the vault lies there): there, if it is there.
      final at = widget.at;
      if (at != null && at.isNotEmpty && files.any((f) => f.isFolder && f.path == at)) path = at;
    });
    _touch();
    if (widget.showPhones && !_phonesShown) {
      _phonesShown = true;
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) _phones();
      });
    }
    unawaited(_bring().then((_) => _backUp()));
  }

  // Folders kept in the vault go now. Never beside another run: the two would send the same files, and each forget what the
  // other had written down as sent.
  Future<void> _backUp() async {
    bool here() => mounted && (vault?.isOpen ?? false);
    final now = DateTime.now(), folders = {for (final f in await watchedFolders()) if (f.toVault && !f.paused && !f.held(now)) f.uri};
    if (folders.isEmpty) return;
    final lock = await lockFile();
    while (here() && RunLock.held(lock)) {
      await Future<void>.delayed(const Duration(seconds: 3));
    }
    if (!here()) return;
    var sent = 0;
    await _work(() async {
      final res = await BackupMonitor.runHere(widget.api, RealPhone(), widget.me.rootId, photos: false, only: folders, onScreen: true, vault: vault!, stop: () => !here(), onVaultFile: (name) {
        if (mounted) setState(() => moving = t('Backing up {name}', {'name': name}));
      });
      sent = res.sent;
      moving = null;
    }, saying: '');
    unawaited(BackupMonitor.instance.refresh());
    if (sent > 0 && mounted) say(context, overButton: true, t('Backed up into the vault: {n}', {'n': sent}), kind: Notice.success);
  }

  Future<void> _unlock() async {
    setState(() {
      working = true;
      error = null;
    });
    try {
      await (useRecovery ? vault!.recover(secret.text) : vault!.unlock(secret.text));
      secret.clear();
      await _refresh();
      _opened();
    } on VaultError {
      _fail(t(useRecovery ? 'This recovery key does not open the vault.' : 'Wrong vault password'));
    } on FormatException {
      _fail(t('This vault looks changed on the server and is not safe to open.'));
    } catch (e, stack) {
      _fail(wordsFor(e, stack));
    }
  }

  /// Runs something that takes a while, and says it if it fails. The list can be used meanwhile, and another be started.
  // [saying]: what it is, over the list; nothing for what the bar of transfers tells already.
  Future<void> _work(Future<void> Function() job, {String? saying}) async {
    setState(() {
      _jobs++;
      moving = saying == '' ? null : saying ?? t('Saving…');
      error = null;
    });
    _touch();
    final going = job();
    _running.add(going);
    try {
      await going;
      if (mounted && (vault?.isOpen ?? false)) await _refresh();
    } on Cancelled {
      // Given up by hand.
    } catch (e, stack) {
      _fail(wordsFor(e, stack));
    } finally {
      _running.remove(going);
      _jobs--;
      if (_jobs == 0) {
        progress = null;
        moving = null;
      }
      if (mounted) {
        setState(() {});
        _touch();
        if (leftWhileWorking && _jobs == 0) {
          leftWhileWorking = false;
          await _lock();
        }
      }
    }
  }

  List<VaultFile> get here {
    // Names are only known here, in the open vault: a search asks nothing of the server.
    final wanted = foldName(query.trim());
    final found = {for (final f in files) if (wanted.isEmpty ? f.folder == path : foldName(f.name).contains(wanted)) f.id: f};
    return [for (final n in sorted([for (final f in found.values) _node(f)], sortKey, descending)) found[n.id]!];
  }

  List<VaultFile> get chosen => files.where((f) => picked.contains(f.id)).toList();

  void _sort() => showSortMenu(context, () => (sortKey, descending), (key, down) {
        setState(() {
          sortKey = key;
          descending = down;
        });
        SharedPreferences.getInstance().then((p) => p.setStringList(_sortKey, [key, down ? 'down' : 'up']));
      });

  void _pick(VaultFile f) => setState(() => picked.contains(f.id) ? picked.remove(f.id) : picked.add(f.id));

  // A second hold with something chosen chooses all between, as in My files.
  final range = RangeChoice();
  void _hold(List<VaultFile> shown, int i) {
    if (range.hold([for (final f in shown) f.id], i, picked)) return setState(() {});
    _pick(shown[i]);
  }

  void _addMenu() => showPanel(
        context,
        (c) {
          void go(VoidCallback what) {
            Navigator.pop(c);
            what();
          }

          return Column(mainAxisSize: MainAxisSize.min, children: [
            // Taken straight into the vault (K1036): it never reaches the gallery.
            SheetItem(icon: LucideIcons.camera, label: t('Take a photo'), onTap: () => go(() => _capture(video: false))),
            SheetItem(icon: LucideIcons.video, label: t('Record a video'), onTap: () => go(() => _capture(video: true))),
            SheetItem(icon: LucideIcons.images, label: t('Photos or videos'), onTap: () => go(_addMedia)),
            SheetItem(icon: LucideIcons.file, label: t('Files'), onTap: () => go(_add)),
            SheetItem(icon: LucideIcons.folderPlus, label: t('New folder'), onTap: () => go(_newFolder)),
            const SizedBox(height: 8),
          ]);
        },
      );

  Future<void> _newFolder() async {
    final free = freeFolderName([for (final f in files) if (f.folder == path) f.name]);
    final name = await askText(context, title: t('New folder'), label: t('Folder name'), confirm: t('Create'), value: free, selected: true, private: true);
    if (name != null && name.trim().isNotEmpty) await _work(() => vault!.addFolder(name.trim(), path));
  }

  // The camera's file is in the app's own cache, not the gallery; it goes once sealed into the vault.
  Future<void> _capture({required bool video}) async {
    away = true;
    final shot = video ? await ImagePicker().pickVideo(source: ImageSource.camera) : await ImagePicker().pickImage(source: ImageSource.camera);
    if (shot == null) return;
    final file = File(shot.path);
    try {
      await _addAll([(file, shotName(shot.path, video: video))]);
    } finally {
      if (await file.exists()) await file.delete();
    }
  }

  Future<void> _addMedia() async {
    away = true;
    final media = await ImagePicker().pickMultipleMedia();
    await _addAll([for (final m in media) (File(m.path), m.name)]);
  }

  /// Where something goes: the list of folders. Null when it was left.
  // A page, not a sheet: with many folders a sheet runs out of room. In and out as in My files, and
  // the button at the bottom says where it goes.
  Future<String?> _chooseFolder({Set<String> skip = const {}}) => Navigator.push<String>(
        context,
        MaterialPageRoute(builder: (_) => _VaultFolders(folders: [for (final f in files) if (f.isFolder && !skip.any((x) => f.path == x || f.path.startsWith('$x/'))) f.path], start: path, touched: _touch, make: (name, parent) async {
              await vault!.addFolder(name, parent);
              await _refresh();
            })),
      );

  Future<void> _moveInside(List<VaultFile> list) async {
    final to = await _chooseFolder(skip: {for (final f in list) if (f.isFolder) f.path});
    if (to == null || !mounted || !(vault?.isOpen ?? false)) return;
    _change(() => vault!.moved(files, list, to));
  }

  void _change(List<VaultFile> Function() so) {
    final List<VaultFile> now;
    try {
      now = so();
    } on VaultError catch (e) {
      return say(context, overButton: true, e.message, kind: Notice.warning);
    }
    final send = vault!.changing(now);
    _behind({for (final f in now) f.id: f}, () async {
      await send();
      return const [];
    });
  }

  /// Whether they go. The rest is done behind the list, which is without them at once.
  Future<bool> _deleteAll(List<VaultFile> list) async {
    if (!await askSure(context, title: t('Delete {n} items for good?', {'n': list.length}), body: t('What is deleted in the vault does not go to the trash: nobody could open it there.'), confirm: t('Delete for good'), danger: true)) return false;
    if (!mounted || !(vault?.isOpen ?? false)) return false;
    final all = files, job = vault!.removing(all, list);
    _behind({
      for (final f in list) ...{f.id: null, if (f.isFolder) for (final x in Vault.inside(all, f)) x.id: null},
    }, job, deletes: true);
    return true;
  }

  Future<void> _add() async {
    away = true;
    // Android hands over a copy, made before the picker answers: a big one takes a while. Say so.
    final found = await FilePicker.pickFiles(onFileLoading: (status) {
      if (!mounted) return;
      final busy = status == FilePickerStatus.picking;
      setState(() {
        moving = busy ? t('Preparing the file…') : null;
        working = busy;
        progress = null;
      });
    });
    await _addAll([for (final f in found) if (f.path != null) (File(f.path!), f.name)]);
  }

  Future<void> _addAll(List<(File, String)> list) async {
    if (list.isEmpty) return;
    await _work(saying: '', () async {
      for (final (file, name) in list) {
        // In the list of transfers and its notification too, where its name is not shown.
        final item = Transfers.instance.track(name, await file.length(), vault: true);
        try {
          await vault!.add(file, name: name, folder: path, cancelled: () => item.cancelled, picture: (plain) => pictureOfFile(plain, Node('', name, false, 0, null, 0, 0)), progress: (sent, total) {
            Transfers.instance.update(item, sent, total);
            if (mounted) setState(() => progress = total == 0 ? null : sent / total);
          });
        } on Cancelled {
          // Stopped by hand: the rest go on.
        } finally {
          Transfers.instance.done(item);
        }
        await _refresh(); // each one shows as it lands, not all at the end
      }
      progress = null;
    });
  }

  void _show(double part) {
    if (mounted) setState(() => progress = part);
  }

  /// Moves in what was chosen in My files. One that fails stays where it was, and the rest go on.
  Future<void> _bring() async {
    final list = incoming;
    if (list.isEmpty) return;
    incoming = const [];
    // Always asked where, also with no folders yet: a new one can be made there.
    final folder = await _chooseFolder();
    if (folder == null) return; // left the picker: nothing moves
    final failed = <String>[];
    final took = MoveTiming()..downloaded = false;
    await _work(saying: '', () async {
        for (final n in list) {
        try {
          // A copy already on this phone saves downloading it: kept, saved, the phone's own, or one
          // opened lately. The sealed file must go up in any case: only this phone has the key.
          final local = await localCopy(n) ?? await Transfers.instance.cachedCopy(n);
          // In the list of transfers and its notification, where its name is not shown.
          final item = Transfers.instance.track(n.name, 1000, vault: true);
          try {
            await vault!.bringIn(n, folder: folder, local: local, cancelled: () => item.cancelled, picture: (plain) => pictureOfFile(plain, n), progress: (part) {
              _show(part);
              Transfers.instance.update(item, (part * 1000).round());
            }, timing: (m) {
              took
                ..download += m.download
                ..seal += m.seal
                ..upload += m.upload
                ..check += m.check
                ..downloaded |= m.downloaded;
            });
          } finally {
            Transfers.instance.done(item);
          }
          await Transfers.instance.forget(n);
          await Offline.instance.forget(n.id);
          await namelessShortcuts([n.id]);
          await forgetPictures(widget.api, n);
          await _refresh();
        } on Cancelled {
          failed.add('${n.name}: ${t('Stopped. It is still where it was.')}');
        } on ApiError catch (e) {
          failed.add('${n.name}: ${e.message}');
        } on VaultError catch (e) {
          failed.add('${n.name}: ${e.message}');
        } on FileSystemException catch (e) {
          failed.add('${n.name}: ${e.message}');
        }
      }
      moving = null;
      progress = null;
    });
    await Notify.vaultMoved(list.length - failed.length, failed.length);
    if (!mounted) return;
    if (failed.isNotEmpty) setState(() => error = failed.join('\n'));
    // Where the time went, so a slow move can be told apart: the network, or this phone.
    String clock(Duration d) => '${d.inMinutes}:${(d.inSeconds % 60).toString().padLeft(2, '0')}';
    if (failed.length < list.length) {
      say(context, overButton: true, '${t('Moved to the vault: {n}', {'n': list.length - failed.length})}\n${[
        if (took.downloaded) t('Download {t}', {'t': clock(took.download)}),
        t('Sealing {t}', {'t': clock(took.seal)}),
        t('Upload {t}', {'t': clock(took.upload)}),
        t('Check {t}', {'t': clock(took.check)}),
      ].join(' · ')}', kind: failed.isEmpty ? Notice.success : Notice.warning);
    }
  }

  Future<void> _shareLink(VaultFile f) async {
    try {
      final fragment = await vault!.linkTo(f);
      away = true; // the share sheet is another app
      if (mounted) await linkPage(context, widget.api, [_node(f)], fragment: fragment, thumbnail: _thumb(f));
    } on ApiError catch (e) {
      if (mounted) say(context, overButton: true, e.message, kind: Notice.error);
    } on VaultError catch (e) {
      if (mounted) say(context, overButton: true, e.message, kind: Notice.error);
    }
  }

  /// Whether it leaves: it is on its way then, and shown until it has.
  Future<bool> _takeOut(VaultFile f) async {
    if (!await askSure(context, title: t('Move to My files'), body: t('“{name}” leaves the vault. The server can read it again.', {'name': f.name}), confirm: t('Move to My files')) || !mounted || !(vault?.isOpen ?? false)) return false;
    unawaited(_work(saying: t('Moving {i} of {n}', {'i': 1, 'n': 1}), () async {
      await vault!.takeOut(f, progress: _show);
      progress = null;
      pictures.remove(f.id);
      Transfers.instance.arrived.value++; // My files has a new file
      if (mounted) say(context, overButton: true, t('Moved to My files: {n}', {'n': 1}), kind: Notice.success);
    }));
    return true;
  }

  Node _node(VaultFile f) => Node(f.id, f.name, f.isFolder, f.isFolder ? _sizeOf(f) : f.size, f.meta['type'] as String?, f.rev, f.meta['mtime'] as int? ?? 0);

  Future<void> _open(VaultFile f) async {
    if (f.isFolder) {
      if (scroll.hasClients) scroll.jumpTo(0);
      return setState(() {
        path = f.path;
        searching = false;
        query = '';
      });
    }
    if (_shows(f)) return _showPictures(f);
    if (!busy) await _openFile(f);
  }

  // What a thumbnail already opened is not fetched and opened again. Not behind the queue of
  // thumbnails either: what is asked for by hand goes first.
  Future<File?> _pictureNow(VaultFile f) => wholes[f.id] ??= () async {
        if (!(vault?.isOpen ?? false)) return null;
        try {
          return await vault!.open(f);
        } on Exception {
          wholes.remove(f.id);
          return null;
        }
      }();

  // Made once, from a picture that had to be opened whole anyway.
  Future<void> _makeThumb(VaultFile f, File whole) async {
    if (!files.any((x) => x.id == f.id)) return; // deleted meanwhile
    try {
      final codec = await ui.instantiateImageCodec(await whole.readAsBytes(), targetWidth: 512);
      final frame = await codec.getNextFrame();
      final png = await frame.image.toByteData(format: ui.ImageByteFormat.png);
      frame.image.dispose();
      codec.dispose();
      if (png == null) return;
      final jpeg = await platform.invokeMethod<Uint8List>('toJpeg', {'png': png.buffer.asUint8List()});
      if (jpeg != null && (vault?.isOpen ?? false)) await vault!.addThumb(f, jpeg);
    } catch (_) {
      // It stays without one, and is opened whole the next time.
    }
  }

  bool _shows(VaultFile f) => !f.isFolder && const {Kind.image, Kind.video}.contains(kindOf(_node(f)));
  List<Node> _pictures() => [for (final f in here) if (_shows(f)) _node(f)];
  bool _viewing = false;

  // The viewer every photo and film has, with what this page opens for it.
  Future<void> _showPictures(VaultFile f) async {
    final all = {for (final x in here) x.id: x}, nodes = _pictures();
    VaultFile of(Node n) => files.where((x) => x.id == n.id).firstOrNull ?? all[n.id]!;
    _viewing = true;
    _pictured.value = nodes;
    await Navigator.push(
      context,
      MaterialPageRoute<void>(
        builder: (_) => ImageScreen(
          api: widget.api,
          images: nodes,
          start: nodes.indexWhere((n) => n.id == f.id),
          following: _pictured,
          sealed: SealedView(
            file: (n) {
              _touch();
              return _pictureNow(of(n));
            },
            film: (n) => _film(of(n)),
            small: (n) => vault?.thumbs[of(n).fileId] == null ? Future.value() : _picture(of(n)),
            details: (n) async => _details(of(n)),
            menu: (n) => _menu(of(n), onBar: const {'share', 'out', 'delete', 'details'}),
            share: (n) => _share([of(n)]),
            takeOut: (n) => _takeOut(of(n)),
            delete: (n) => _deleteAll([of(n)]),
            plays: _touch,
            work: _busy,
            temp: vault!.temp,
          ),
        ),
      ),
    );
    _viewing = false;
    while (_films.isNotEmpty) {
      unawaited(_films.removeLast().close());
    }
  }

  // It plays while it arrives (K918); one that cannot be fed so comes whole.
  Future<VideoPlayerController> _film(VaultFile f) async {
    _touch();
    final open = vault;
    if (open == null || !open.isOpen) throw VaultError('the vault is locked');
    try {
      final feed = await open.feed(f);
      _films.add(feed);
      if (_films.length > 4) unawaited(_films.removeAt(0).close());
      return VideoPlayerController.networkUrl(feed.url, videoPlayerOptions: videoOptions(), viewType: await videoView(url: '${feed.url}', pictured: open.thumbs.containsKey(f.fileId)));
    } on Exception {
      final whole = await _pictureNow(f);
      if (whole == null) rethrow;
      return VideoPlayerController.file(whole, videoPlayerOptions: videoOptions(), viewType: await videoView(path: whole.path));
    }
  }

  Future<void> _openFile(VaultFile f) => _work(saying: t('Opening…'), () async {
        final plain = await vault!.open(f, progress: (got) {
          if (mounted && f.sealedSize > 0) setState(() => progress = got / f.sealedSize);
        });
        progress = null;
        final kind = kindOf(_node(f));
        if (kind == Kind.other || kind == Kind.archive) {
          away = true;
          if (!await openOutside(plain) && mounted) say(context, overButton: true, t('No app on this phone opens this file.'), kind: Notice.warning);
        } else if (mounted) {
          unawaited(Navigator.push(context, MaterialPageRoute(builder: (_) => LocalViewer(file: plain, name: f.name, kind: kind))));
        }
      });

  // Pictures from before each got one when it came in, or dropped while the vault was locked: made now, one
  // at a time and on Wi-Fi, while the vault is open, so that the next look is immediate. The server cannot do
  // this for the vault: it sees nothing.
  Future<void> _backfill() async {
    if (backfilling) return;
    backfilling = true;
    try {
      for (final f in files.toList()) {
        final open = vault?.isOpen ?? false;
        if (!mounted || !open) return;
        if (f.isFolder || kindOf(_node(f)) != Kind.image || f.size > thumbnailBytes || vault!.thumbs.containsKey(f.fileId)) continue;
        if (!(await Connectivity().checkConnectivity()).contains(ConnectivityResult.wifi)) return;
        final whole = await _pictureNow(f);
        if (whole != null) await _makeThumb(f, whole);
      }
    } on Exception {
      // The next time it opens.
    } finally {
      backfilling = false;
    }
  }

  Future<ImageProvider?> _small(VaultFile small) async {
    await smallAtOnce.take(1);
    try {
      if (!(vault?.isOpen ?? false)) return null;
      return MemoryImage(await vault!.openPicture(small));
    } on Exception {
      return null;
    } finally {
      smallAtOnce.give(1);
    }
  }

  // A small picture: side by side, from what is kept if it is there. Without one, one at a time and only what
  // comes on screen: each means fetching the whole file.
  Future<ImageProvider?> _picture(VaultFile f) => pictures[f.id] ??= () {
        final small = vault?.thumbs[f.fileId];
        if (small != null) return _small(small);
        final job = pictureQueue.then<ImageProvider?>((_) async {
          if (!(vault?.isOpen ?? false)) return null;
          try {
            // Made on first view, once: each means fetching the whole file, so a big one waits for Wi-Fi.
            if (f.size > thumbnailBytes && (f.size > largestPosterSource || !(await Connectivity().checkConnectivity()).contains(ConnectivityResult.wifi))) return null;
            final node = _node(f);
            if (kindOf(node) == Kind.image) {
              final whole = await _pictureNow(f);
              if (whole != null) unawaited(_makeThumb(f, whole));
              return whole == null ? null : ResizeImage(FileImage(whole), width: 512);
            }
            final plain = await vault!.open(f);
            final jpeg = await pictureOfFile(plain, node);
            if (jpeg == null || !(vault?.isOpen ?? false)) return null;
            await vault!.addThumb(f, jpeg);
            final made = vault!.thumbs[f.fileId];
            return made == null ? null : MemoryImage(await vault!.openPicture(made));
          } on Exception {
            return null;
          }
        });
        pictureQueue = job.then((_) {});
        return job;
      }();

  // As My files' sheet, with what has a sense in a vault: no heart, no keeping offline, no zip, which
  // would tell the server about a sealed file or leave it open on the phone. What leaves the vault
  // (share, another app, save) is opened here first, by the person's own choice.
  // [onBar]: what the bar it was opened from has already.
  Future<void> _menu(VaultFile f, {Set<String> onBar = const {}}) => showPanel(
        context,
        (c) {
          void act(Future<void> Function() work) {
            Navigator.pop(c);
            work();
          }

          return SingleChildScrollView(
            child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
              Padding(
                padding: const EdgeInsets.fromLTRB(18, 2, 8, 4),
                child: Row(children: [
                  SizedBox.square(dimension: 40, child: _hasPicture(f) ? ClipRRect(borderRadius: BorderRadius.circular(filePictureRadius), child: _thumb(f)) : Glyph(kindOf(_node(f)), size: 40, name: f.name)),
                  const SizedBox(width: 12),
                  Expanded(child: Text(f.name, maxLines: 2, overflow: TextOverflow.ellipsis, style: c.type.titleSmall)),
                  if (!onBar.contains('details')) IconButton(tooltip: t('Details'), icon: Icon(LucideIcons.info, size: 20, color: c.kb.muted), onPressed: () => act(() async => _details(f))),
                ]),
              ),
              if (!f.isFolder)
                SheetGroup(t('Share'), [
                  if (!onBar.contains('share')) SheetAction(LucideIcons.share2, t('Share'), () => act(() => _share([f]))),
                  SheetAction(LucideIcons.externalLink, t('Open with'), () => act(() => _out([f], (plain) async {
                        if (!await openOutside(plain.single) && mounted) say(context, overButton: true, t('No app on this phone opens this file.'), kind: Notice.warning);
                      }))),
                ]),
              if (!f.isFolder) SheetGroup(t('Keep'), [
                SheetAction(LucideIcons.folderDown, t('Save as…'), () => act(() => _out([f], (plain) => guard(context, () => platform.invokeMethod('saveAs', {'path': plain.single.path, 'name': f.name, 'mime': _node(f).mime}))))),
                if (!onBar.contains('out')) SheetAction(LucideIcons.lockOpen, t('Move to My files'), () => act(() => _takeOut(f))),
              ]),
              SheetGroup(t('Organize'), [
                SheetAction(LucideIcons.pencil, t('Rename'), () => act(() => _rename(f))),
                if (!onBar.contains('move')) SheetAction(LucideIcons.folderInput, t('Move to…'), () => act(() => _moveInside([f]))),
              ]),
              if (!onBar.contains('delete')) ...[
                const Divider(height: 14),
                SheetItem(icon: LucideIcons.trash2, label: t('Delete for good'), danger: true, centered: true, onTap: () => act(() => _deleteAll([f]))),
              ],
              const SizedBox(height: 4),
            ]),
          );
        },
      );

  // Opened here, then handed on: away is set, as leaving for another app must not lock the vault midway.
  Future<void> _out(List<VaultFile> list, Future<void> Function(List<File> plain) then) => _work(saying: t('Opening…'), () async {
        final plain = <File>[];
        final wasAway = away;
        try {
          final whole = list.fold(0, (n, f) => n + f.sealedSize);
          var before = 0;
          for (final f in list) {
            plain.add(await vault!.open(f, progress: (got) {
              if (mounted && whole > 0) setState(() => progress = (before + got) / whole);
            }));
            before += f.sealedSize;
          }
          progress = null;
          away = true;
          await then(plain);
        } catch (_) {
          away = wasAway;
          for (final f in plain) {
            try {
              await f.parent.delete(recursive: true);
            } on FileSystemException {
              // Locking also clears it.
            }
          }
          rethrow;
        }
      });

  void _details(VaultFile f) {
    final node = _node(f), mtime = f.meta['mtime'];
    final rows = <(String, String)>[
      (t('Where'), f.folder.isEmpty ? t('Vault') : '${t('Vault')} / ${f.folder}'),
      (t('Size'), formatSize(f.isFolder ? _sizeOf(f) : f.size)),
      if (!f.isFolder) (t('Type'), node.mime ?? '—'),
      if (mtime is int) (t('Modified'), MaterialLocalizations.of(context).formatMediumDate(DateTime.fromMillisecondsSinceEpoch(mtime))),
      (t('Protection'), t('Encrypted on your devices; the server cannot read it')),
    ];
    showPanel(context, (c) => Padding(
          padding: const EdgeInsets.fromLTRB(22, 2, 22, 22),
          child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.start, children: [
            Padding(padding: const EdgeInsets.only(bottom: 10), child: Text(f.name, style: c.type.titleMedium)),
            for (final (label, value) in rows)
              Padding(padding: const EdgeInsets.symmetric(vertical: 5), child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: [SizedBox(width: 90, child: Text(label, style: c.type.bodySmall)), Expanded(child: Text(value, style: c.type.bodyMedium))])),
          ]),
        ));
  }

  Future<void> _rename(VaultFile f) async {
    final name = await askText(context, title: t('Rename'), label: t('New name'), confirm: t('Rename'), value: f.name, private: true);
    if (name != null && name.isNotEmpty && name != f.name && mounted && (vault?.isOpen ?? false)) _change(() => vault!.renamed(files, f, name));
  }

  InputDecoration _password(String label) => InputDecoration(
        labelText: label,
        suffixIcon: IconButton(
          tooltip: t(showSecret ? 'Hide what you typed' : 'Show what you typed'),
          icon: Icon(showSecret ? LucideIcons.eyeOff : LucideIcons.eye, size: 20, color: context.kb.muted),
          onPressed: () => setState(() => showSecret = !showSecret),
        ),
      );

  /// What stands before the vault, as before the locked folder: a sign, what it is, and what is asked, in the middle.
  Widget _gate(IconData icon, String title, String about, List<Widget> asked, {Widget? first}) => Center(
        child: SingleChildScrollView(
          padding: const EdgeInsets.fromLTRB(28, 12, 28, 48),
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 360),
            child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
              if (first != null) ...[first, const SizedBox(height: 24)],
              Center(
                child: Container(
                  width: 60,
                  height: 60,
                  decoration: BoxDecoration(color: context.kb.raised, borderRadius: BorderRadius.circular(17)),
                  child: Icon(icon, size: 28, color: context.kb.text),
                ),
              ),
              const SizedBox(height: 18),
              Text(title, textAlign: TextAlign.center, style: context.type.titleLarge),
              const SizedBox(height: 6),
              Text(about, textAlign: TextAlign.center, style: context.type.bodyMedium?.copyWith(color: context.kb.muted)),
              const SizedBox(height: 22),
              ...asked,
            ]),
          ),
        ),
      );

  // No answer, or one it is not safe to go by. Not a word of making a vault here: there may well be one, and it was offered to
  // make another in its place whenever the server was away (2026-12-29).
  Widget _awayPage() => _gate(LucideIcons.lockKeyhole, t('Vault'), error ?? t('Something went wrong'), [
        OutlinedButton(
          key: const ValueKey('vault-again'),
          onPressed: () {
            setState(() {
              status = _Status.loading;
              error = null;
            });
            _load();
          },
          child: Text(t('Try again')),
        ),
      ]);

  Widget _createForm() => _gate(LucideIcons.lockKeyhole, t('Create the vault'), t('Files in the vault are encrypted on this phone before they are uploaded. Nobody else can read them or their names, not even whoever runs this server.'), [
        TextField(controller: secret, obscureText: !showSecret, autocorrect: false, enableSuggestions: false, enableIMEPersonalizedLearning: false, keyboardType: TextInputType.visiblePassword, autofillHints: const [AutofillHints.newPassword], decoration: _password(t('Vault password'))),
        const SizedBox(height: 12),
        TextField(controller: repeat, obscureText: !showSecret, autocorrect: false, enableSuggestions: false, enableIMEPersonalizedLearning: false, keyboardType: TextInputType.visiblePassword, autofillHints: const [AutofillHints.newPassword], decoration: InputDecoration(labelText: t('Repeat the vault password'))),
        if (error != null) Padding(padding: const EdgeInsets.only(top: 10), child: Text(error!, style: TextStyle(color: context.kb.danger))),
        const SizedBox(height: 16),
        Tap(
          onTap: () => setState(() => understood = !understood),
          child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
            Icon(understood ? LucideIcons.circleCheck : LucideIcons.circle, size: 21, color: understood ? context.kb.accent : context.kb.faint),
            const SizedBox(width: 12),
            Expanded(child: Text(t('I understand that nobody can get my files back for me'), style: context.type.bodyMedium)),
          ]),
        ),
        const SizedBox(height: 18),
        FilledButton(onPressed: working || !understood ? null : _create, child: Text(working ? t('Creating…') : t('Create the vault'))),
      ]);

  Widget _recoveryPage() => _gate(LucideIcons.lifeBuoy, t('Save your recovery key'), t('If you forget the vault password, this key is the only way in. Keep it somewhere safe, away from this server. It will not be shown again.'), [
        Panel(child: SecretText(recovery!, style: context.type.bodyLarge?.copyWith(fontFeatures: const [FontFeature.tabularFigures()], height: 1.6))),
        const SizedBox(height: 12),
        // Copy, into a password manager or anywhere safe: the button that asked a manager to save it did not
        // work reliably (Bitwarden did not offer to), so it went (K709).
        CopyButton(text: recovery!, secret: true),
        const SizedBox(height: 16),
        Tap(
          onTap: () => setState(() => saved = !saved),
          child: Row(children: [
            Icon(saved ? LucideIcons.circleCheck : LucideIcons.circle, size: 21, color: saved ? context.kb.accent : context.kb.faint),
            const SizedBox(width: 12),
            Expanded(child: Text(t('I have saved it'), style: context.type.bodyMedium)),
          ]),
        ),
        const SizedBox(height: 16),
        FilledButton(
          onPressed: saved
              ? () {
                  setState(() => recovery = null);
                  _bring();
                }
              : null,
          child: Text(t('Continue')),
        ),
      ]);

  Future<void> _confirm() async {
    final password = secret.text;
    if (password.isEmpty) return;
    setState(() => working = true);
    var ok = false;
    try {
      await widget.api.confirmApp(password, code: askCode ? code.text.trim() : null);
      ok = true;
    } on ApiError catch (e) {
      // With two-factor on it asks for the code as well, as a sign-in does (review A2).
      if (e.code == 'totp_required' && !askCode) {
        if (mounted) setState(() => askCode = true);
      } else if (mounted) {
        say(context, overButton: true, e.message, kind: Notice.warning);
      }
    }
    if (!mounted) return;
    setState(() => working = false);
    if (ok) {
      secret.clear();
      code.clear();
      setState(() => status = _Status.loading);
      await _load();
    }
  }

  Widget _confirmForm() => _gate(LucideIcons.shieldCheck, t('Your account password, once'), t('This app was signed in through the browser, and your vault opens only in the app. Type your account password once, and this phone may open it.'), [
        TextField(controller: secret, obscureText: true, autofillHints: const [AutofillHints.password], decoration: InputDecoration(labelText: t('Account password')), onSubmitted: (_) => askCode ? null : _confirm()),
        if (askCode) ...[
          const SizedBox(height: 12),
          TextField(controller: code, autofocus: true, keyboardType: TextInputType.number, autofillHints: const [AutofillHints.oneTimeCode], decoration: InputDecoration(labelText: t('Code from your app, or a recovery code')), onSubmitted: (_) => _confirm()),
        ],
        const SizedBox(height: 14),
        FilledButton(onPressed: working ? null : _confirm, child: Text(t('Continue'))),
      ]);

  // The server offered a vault older than this phone has seen (review F10).
  Widget _olderHeader(({int seen, int now}) older) => Panel(
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
            Icon(LucideIcons.shieldAlert, size: 20, color: context.kb.danger),
            const SizedBox(width: 10),
            Expanded(
              child: Text(
                t('The server offers an older vault than this phone has seen (change {now}, this phone saw {seen}). If you started the vault over on another device, that is why. If not, the server may have been rolled back or changed: an old vault password could open it again.', {'now': '${older.now}', 'seen': '${older.seen}'}),
                style: context.type.bodyMedium,
              ),
            ),
          ]),
          Align(
            alignment: AlignmentDirectional.centerEnd,
            child: TextButton(
              onPressed: () async {
                await vault!.acceptOlder();
                if (mounted) setState(() {});
              },
              child: Text(t('I know why, carry on')),
            ),
          ),
        ]),
      );

  Widget _unlockForm() => _gate(LucideIcons.lockKeyhole, t('Vault'), t('Only you can open what is in here.'), first: vault?.older == null ? null : _olderHeader(vault!.older!), [
        TextField(
          controller: secret,
          focusNode: secretFocus,
          obscureText: !useRecovery && !showSecret,
          // A password manager may fill it (the person's choice); the recovery key it is not offered for.
          autofillHints: useRecovery ? null : const [AutofillHints.password],
          autocorrect: false,
          enableSuggestions: false,
          enableIMEPersonalizedLearning: false,
          keyboardType: TextInputType.visiblePassword,
          decoration: InputDecoration(
            labelText: t(useRecovery ? 'Recovery key' : 'Vault password'),
            suffixIcon: useRecovery
                ? null
                : IconButton(
                    tooltip: t(showSecret ? 'Hide what you typed' : 'Show what you typed'),
                    icon: Icon(showSecret ? LucideIcons.eyeOff : LucideIcons.eye, size: 20, color: context.kb.muted),
                    onPressed: () => setState(() => showSecret = !showSecret),
                  ),
          ),
          onSubmitted: (_) => _unlock(),
        ),
        if (error != null) Padding(padding: const EdgeInsets.only(top: 10), child: Text(error!, style: TextStyle(color: context.kb.danger))),
        const SizedBox(height: 14),
        FilledButton(onPressed: working ? null : _unlock, child: Text(working ? t('Opening…') : t('Open the vault'))),
        if (fingerprint) ...[
          const SizedBox(height: 8),
          OutlinedButton.icon(onPressed: working ? null : _unlockWithFinger, icon: const Icon(LucideIcons.fingerprintPattern, size: 19), label: Text(phoneWords.useFinger)),
        ],
        TextButton(
          onPressed: () => setState(() {
            useRecovery = !useRecovery;
            secret.clear();
            error = null;
          }),
          child: Text(t(useRecovery ? 'Use the vault password' : 'Forgot it? Use the recovery key')),
        ),
        // The last way out, only shown once the recovery key is the question.
        if (useRecovery) TextButton(onPressed: working ? null : _startOver, child: Text(t('Lost the recovery key too?'), style: TextStyle(color: context.kb.danger))),
      ]);

  // Without the password and the recovery key nothing in the vault can be opened, by anyone. What is
  // left is to delete it and make a new one, after saying plainly what that means.
  Future<void> _startOver() async {
    final sure = await askSure(
      context,
      title: t('Start the vault over?'),
      body: t('Without the vault password or the recovery key, nobody can open what is in the vault, not even whoever runs the server. Starting over deletes every file in it for good and makes an empty vault.'),
      confirm: t('Delete everything in the vault'),
      danger: true,
    );
    if (!sure || !mounted) return;
    final password = await askText(context, title: t('Your account password'), label: t('Password'), confirm: t('Delete for good'), secret: true);
    if (password == null || password.isEmpty || !mounted) return;
    setState(() => working = true);
    final ok = await guard(context, () => widget.api.deleteVault(password));
    if (!mounted) return;
    setState(() => working = false);
    if (ok) {
      await keys.forget(); // a fingerprint key for the old vault is no use
      await DropperStore(widget.me.rootId).forget(); // nor is what this phone sealed for it with: nobody can open that any more
      await vault?.forgetSeen();
      useRecovery = false;
      secret.clear();
      await _load();
      if (mounted) say(context, overButton: true, t('The vault was deleted. Make a new one.'), kind: Notice.success);
    }
  }

  // A sealed picture made when it came in shows for any kind; a picture without one is small enough to open whole.
  bool _hasPicture(VaultFile f) => !f.isFolder && ((vault?.thumbs.containsKey(f.fileId) ?? false) || const {Kind.image, Kind.video, Kind.pdf}.contains(kindOf(_node(f))));

  // For a tile; [small]: for a row, where a file without a picture has the icon of every list.
  Widget _thumb(VaultFile f, {bool small = false}) {
    final node = _node(f), kind = kindOf(node);
    final icon = small ? Glyph(kind, name: f.name) : TileIcon(kind, name: f.name);
    if (!_hasPicture(f)) return icon;
    final film = kind == Kind.video;
    final picture = FutureBuilder<ImageProvider?>(
      future: _picture(f),
      builder: (_, s) => s.data == null
          ? icon
          : Image(
              image: s.data!,
              fit: BoxFit.cover,
              gaplessPlayback: true,
              frameBuilder: film && small ? (_, child, _, _) => FilmMarked(child) : null, // on the picture, not on the icon
              errorBuilder: (_, _, _) => icon,
            ),
    );
    if (!film || small) return picture;
    return Stack(fit: StackFit.expand, children: [
      picture,
      Positioned(top: 5, right: 5, child: VideoMark(node: node)),
    ]);
  }

  FileTile _row(List<VaultFile> shown, int i) {
    final f = shown[i], found = query.trim().isNotEmpty && f.folder.isNotEmpty;
    final size = formatSize(f.isFolder ? _sizeOf(f) : f.size);
    return FileTile(
      divideAfter: i < shown.length - 1,
      api: null,
      node: _node(f),
      picture: _hasPicture(f) ? _thumb(f, small: !view.large) : null,
      marks: false,
      large: view.large,
      detail: found ? '${f.folder} · $size' : size,
      selected: picked.contains(f.id),
      selecting: picked.isNotEmpty,
      onTap: () => picked.isEmpty ? _open(f) : _pick(f),
      onHold: () => _hold(shown, i),
      onMenu: () => _menu(f),
    );
  }

  Widget _list() {
    final shown = here, all = <Node>[for (final f in shown) _node(f)];
    if (shown.isEmpty) {
      return ListView(children: [
        SizedBox(
          height: 420,
          child: query.trim().isNotEmpty
              ? Empty(icon: LucideIcons.searchX, title: t('Nothing found'))
              : path.isNotEmpty
              ? Empty(icon: LucideIcons.folderOpen, title: t('This folder is empty'), body: t('Add something with the plus button.'))
              : Empty(icon: LucideIcons.lockOpen, title: t('Nothing in the vault yet.'), body: t('Add with the plus button. Files are encrypted on this phone first.')),
        ),
      ]);
    }
    final note = vault!.unreadable > 0 ? Padding(padding: const EdgeInsets.all(Gap.screen), child: Text(t('{n} items could not be read with this vault key.', {'n': vault!.unreadable}), style: TextStyle(color: context.kb.danger))) : null;
    final under = MediaQuery.paddingOf(context).bottom + 100;
    // The tiles and rows of My files, with the vault's own sealed pictures: every list of files alike.
    final view = CustomScrollView(controller: scroll, physics: const AlwaysScrollableScrollPhysics(), slivers: [
      if (note != null) SliverToBoxAdapter(child: note),
      if (grid && query.trim().isEmpty)
        SliverPadding(
          padding: fileGridPadding.copyWith(bottom: under),
          sliver: SliverGrid.builder(
            gridDelegate: fileGrid(context, this.view.columns),
            itemCount: shown.length,
            itemBuilder: (_, i) => FileCard(
              api: null,
              node: all[i],
              picture: _thumb(shown[i]),
              marks: false,
              selected: picked.contains(shown[i].id),
              onTap: () => picked.isEmpty ? _open(shown[i]) : _pick(shown[i]),
              onHold: () => _hold(shown, i),
              onMenu: picked.isEmpty ? () => _menu(shown[i]) : null,
            ),
          ),
        )
      else
        SliverPadding(
          padding: EdgeInsets.only(bottom: under),
          sliver: SliverPrototypeExtentList(
            prototypeItem: FileTile(api: null, node: all.first, marks: false, large: this.view.large, detail: '', onTap: () {}),
            delegate: SliverChildBuilderDelegate(childCount: shown.length, (_, i) => _row(shown, i)),
          ),
        ),
    ]);
    return listHandle(scroll, view, (c, part) {
      final n = all[(part * (all.length - 1)).round().clamp(0, all.length - 1)];
      return switch (sortKey) {
        'type' => endingOf(n.name).toUpperCase(),
        'size' => formatSize(n.size),
        'date' => MaterialLocalizations.of(c).formatMonthYear(n.when),
        _ => n.name.isEmpty ? '' : n.name.characters.first.toUpperCase(),
      };
    });
  }

  // The vault and the folders above this one, each a tap away.
  void _upTo(int i) => setState(() {
        path = path.split('/').take(i).join('/');
        picked.clear();
      });

  // What goes on meanwhile, in words, over the list.
  Widget _doing() => Padding(
        key: const ValueKey('vault-doing'),
        padding: const EdgeInsets.fromLTRB(Gap.screen, 4, Gap.screen, 6),
        child: Row(children: [
          SizedBox.square(dimension: 14, child: CircularProgressIndicator(strokeWidth: 2, value: progress)),
          const SizedBox(width: 10),
          Expanded(child: Text(moving!, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodySmall)),
          if (progress case final part?) Text('${(part * 100).floor()}%', style: context.type.bodySmall?.copyWith(fontFeatures: const [FontFeature.tabularFigures()])),
        ]),
      );

  @override
  Widget build(BuildContext context) => Listener(
        onPointerDown: (_) => _touch(),
        child: PopScope(
        // Back ends a selection, then goes up a folder, then leaves.
        canPop: picked.isEmpty && path.isEmpty && !searching,
        onPopInvokedWithResult: (popped, _) {
          if (popped) return;
          setState(() {
            if (picked.isNotEmpty) {
              picked.clear();
            } else if (searching) {
              searching = false;
              query = '';
            } else {
              path = path.contains('/') ? path.substring(0, path.lastIndexOf('/')) : '';
            }
          });
        },
        child: Scaffold(
          appBar: picked.isNotEmpty ? _countBar() : AppBar(
            toolbarHeight: 64,
            leading: IconButton(icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.maybePop(context)),
            titleSpacing: 0,
            title: Text(status != _Status.open ? '' : (path.isEmpty ? t('Vault') : path.split('/').last), maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.titleLarge),
            bottom: _way(),
            actions: [
              if (status == _Status.open && recovery == null) ...[
                IconButton(tooltip: t('Search in the vault'), icon: const Icon(LucideIcons.search, size: 21), onPressed: () => setState(() => searching = true)),
                ViewMenu(view: view),
                IconButton(tooltip: t('Lock'), icon: const Icon(LucideIcons.lock, size: 21), onPressed: busy ? null : _lock),
                PopupMenuButton<String>(
                  popUpAnimationStyle: quickMenu,
                  tooltip: t('More options'),
                  icon: const Icon(LucideIcons.ellipsisVertical, size: 21),
                  onSelected: (what) => switch (what) {
                    'sort' => _sort(),
                    'password' => _changePassword(),
                    'recovery' => _newRecovery(),
                    'phones' => _phones(),
                    'app' => _toggleAppOnly(),
                    _ => _toggleFinger(),
                  },
                  itemBuilder: (c) => [
                    menuLine(c, 'sort', LucideIcons.arrowDownUp, t('Sort by')),
                    const PopupMenuDivider(height: 8),
                    for (final (value, icon, label, on) in [
                      ('password', LucideIcons.keyRound, t('Change vault password'), false),
                      ('recovery', LucideIcons.lifeBuoy, t('New recovery key'), false),
                      ('phones', LucideIcons.smartphone, t('Devices'), false),
                      ('finger', LucideIcons.fingerprintPattern, phoneWords.useFinger, fingerprint),
                      ('app', LucideIcons.shieldCheck, t('Open only in the app'), vault?.appOnly ?? false),
                    ])
                      // The last two are on or off: their switch says which (K807).
                      menuLine(c, value, icon, label, on: value == 'finger' || value == 'app' ? on : null),
                  ],
                ),
                const SizedBox(width: 2),
              ],
            ],
          ),
          floatingActionButton: status == _Status.open && recovery == null && picked.isEmpty
              ? Tap(
                  onTap: _addMenu,
                  label: t('Add to the vault'),
                  inkOnTop: true,
                  borderRadius: BorderRadius.circular(20),
                  child: Container(width: 58, height: 58, decoration: BoxDecoration(color: context.kb.accent, borderRadius: BorderRadius.circular(20)), child: Icon(LucideIcons.plus, color: context.kb.onAccent)),
                )
              : null,
          body: Stack(children: [
            Column(children: [
              if (searching && status == _Status.open)
                Padding(
                  padding: const EdgeInsets.fromLTRB(Gap.screen, 6, Gap.screen, 8),
                  child: TextField(
                    autofocus: true,
                    autocorrect: false,
                    enableSuggestions: false,
                    enableIMEPersonalizedLearning: false,
                    onChanged: (q) => setState(() => query = q),
                    textInputAction: TextInputAction.search,
                    decoration: InputDecoration(
                      hintText: t('Search in the vault'),
                      prefixIcon: const Icon(LucideIcons.search, size: 19),
                      suffixIcon: IconButton(tooltip: t('Close'), icon: const Icon(LucideIcons.x, size: 19), onPressed: () => setState(() {
                        searching = false;
                        query = '';
                      })),
                    ),
                  ),
                ),
              if (busy && moving != null && status == _Status.open) _doing(),
              // On the forms the message sits under the field it is about; elsewhere at the top.
              if (error != null && status == _Status.open) Padding(padding: const EdgeInsets.fromLTRB(Gap.screen, 4, Gap.screen, 10), child: Text(error!, style: TextStyle(color: context.kb.danger))),
              Expanded(
                child: switch (status) {
                  _Status.loading => const Center(child: CircularProgressIndicator()),
                  _Status.away => _awayPage(),
                  _Status.none => _createForm(),
                  _Status.locked => _unlockForm(),
                  _Status.confirm => _confirmForm(),
                  _Status.open => recovery != null ? _recoveryPage() : PinchColumns(columns: view.columns, most: 5, onChange: view.setColumns, child: RefreshIndicator(onRefresh: () => guard(context, _refresh), child: _list())),
                },
              ),
            ]),
            if (picked.isNotEmpty) Positioned(left: 12, right: 12, bottom: MediaQuery.paddingOf(context).bottom + 12, child: _selectionBar()),
          ]),
        ),
        ),
      );
}

/// Goes through the vault's folders, to choose where something goes.
class _VaultFolders extends StatefulWidget {
  const _VaultFolders({required this.folders, required this.start, required this.touched, this.make});
  final List<String> folders; // full paths
  final String start;
  final VoidCallback touched;
  final Future<void> Function(String name, String parent)? make; // a new folder, sealed as the others
  @override
  State<_VaultFolders> createState() => _VaultFoldersState();
}

class _VaultFoldersState extends State<_VaultFolders> {
  late String at = widget.folders.contains(widget.start) ? widget.start : '';
  late final folders = [...widget.folders];
  bool making = false;

  // As in My files' picker: a new folder where one is, and straight into it.
  Future<void> _newFolder() async {
    final free = freeFolderName([for (final f in folders) if (_parent(f) == at) f.split('/').last]);
    final name = (await askText(context, title: t('New folder'), label: t('Folder name'), confirm: t('Create'), value: free, selected: true, private: true))?.trim();
    if (name == null || name.isEmpty || name.contains('/') || !mounted) return;
    final made = at.isEmpty ? name : '$at/$name';
    setState(() => making = true);
    final ok = await guard(context, () => widget.make!(name, at));
    if (!mounted) return;
    setState(() {
      making = false;
      if (ok) {
        if (!folders.contains(made)) folders.add(made);
        at = made;
      }
    });
    widget.touched();
  }

  String _parent(String p) => p.contains('/') ? p.substring(0, p.lastIndexOf('/')) : '';

  @override
  Widget build(BuildContext context) {
    final here = [for (final f in folders) if (_parent(f) == at) f]..sort((a, b) => a.toLowerCase().compareTo(b.toLowerCase()));
    return PopScope(
      canPop: at.isEmpty,
      onPopInvokedWithResult: (popped, _) {
        if (!popped) setState(() => at = _parent(at));
      },
      child: Scaffold(
        appBar: AppBar(
          leading: IconButton(tooltip: t('Close'), icon: const Icon(LucideIcons.x), onPressed: () => Navigator.pop(context)),
          titleSpacing: 0,
          title: Text(t('Move to…')),
          actions: [
            if (widget.make != null) IconButton(tooltip: t('New folder'), icon: const Icon(LucideIcons.folderPlus), onPressed: making ? null : _newFolder),
            const SizedBox(width: 6),
          ],
        ),
        body: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          PathBar(
            trail: at.isEmpty ? const [] : [('', t('Vault')), for (final x in at.split('/').take('/'.allMatches(at).length)) (x, x)],
            here: at.isEmpty ? t('Vault') : at.split('/').last,
            onUp: (i) => setState(() => at = at.split('/').take(i).join('/')),
          ),
          Divider(height: 1, color: context.kb.line),
          Expanded(
            child: here.isEmpty
                ? Empty(icon: LucideIcons.folder, title: t('No folders here'))
                : ListView(children: [
                    for (final f in here)
                      Row2(
                        picture: const Glyph(Kind.folder, size: 40),
                        title: f.substring(f.lastIndexOf('/') + 1),
                        onTap: () {
                          widget.touched();
                          setState(() => at = f);
                        },
                      ),
                  ]),
          ),
          SafeArea(
            top: false,
            child: Padding(padding: const EdgeInsets.all(Gap.screen), child: FilledButton(onPressed: () => Navigator.pop(context, at), child: Text(t('Move here')))),
          ),
        ]),
      ),
    );
  }
}
