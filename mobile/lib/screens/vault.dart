import 'dart:convert';
import 'dart:io';
import 'dart:async';
import 'dart:ui' as ui;

import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';
import 'package:connectivity_plus/connectivity_plus.dart';
import 'package:flutter/services.dart';
import 'package:image_picker/image_picker.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:path_provider/path_provider.dart';

import '../api.dart';
import '../folder_backup.dart';
import '../data_limit.dart';
import '../i18n.dart';
import '../local_copy.dart';
import '../native_cipher.dart';
import '../posters.dart';
import '../notify.dart';
import '../offline.dart';
import '../share_in.dart';
import '../transfers.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import '../pool.dart';
import '../vault.dart';
import '../vault_key.dart';
import 'file_sheet.dart' show SheetAction, SheetGroup;
import 'files.dart' show FileCard, FileTile, ViewChoice, ViewMenu, fileGrid, fileGridPadding;
import 'gallery.dart' show MediaFrame, PictureTaps, ZoomBox, ZoomBoxState;
import 'sections.dart' show deviceName;
import 'actions.dart' show shareLink;
import 'shell.dart' show App, guard, say, Notice;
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

enum _Status { loading, none, locked, open, confirm }

const _route = 'vault';

class _VaultScreenState extends State<VaultScreen> with WidgetsBindingObserver {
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
  bool _phonesShown = false;
  double? progress;
  String? moving; // says which of several, while they move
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
    _load();
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    timer?.cancel();
    secret.dispose();
    secretFocus.dispose();
    repeat.dispose();
    code.dispose();
    // Leaving the vault while it seals or sends: it locks once that is done, not half way, which made
    // a big move start over.
    final v = vault;
    if (working && _running != null) {
      _running!.whenComplete(() => v?.lock());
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
      final gone = leftAt == null ? Duration.zero : DateTime.now().difference(leftAt!);
      leftAt = null;
      if ((vault?.isOpen ?? false) && !working && (gone > grace || DateTime.now().difference(touched) > idle)) {
        _lock();
      } else if (back && !working && !handed) {
        _forgetShown(); // what another app was showing
      }
    }
    if (state == AppLifecycleState.paused && !away) {
      if (working) {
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
    if (vault?.isOpen ?? false) timer = Timer(idle, () => working ? _touch() : _lock());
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
        // Only in the app, and no header: this app signed in through the browser and is not the app's
        // own yet (review F1). The account password, once, makes it so.
        status = found ? _Status.locked : (v.appOnly ? _Status.confirm : _Status.none);
        fingerprint = saved;
      });
      if (saved && v.older == null) await _unlockWithFinger(); // an older header is said first
    } on VaultError {
      _fail(t('This vault looks changed on the server and is not safe to open.'), _Status.none);
    } on ApiError catch (e) {
      _fail(e.message, _Status.none);
    }
  }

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
    final found = await vault!.list();
    found.sort((a, b) => a.name.toLowerCase().compareTo(b.name.toLowerCase()));
    if (mounted) setState(() => files = found);
    unawaited(_backfill());
  }

  /// This phone may drop only into the vault's folders its backed-up folders go to (review F5). Once per
  /// opening, before what it dropped is taken in, the list says the folders as they are now.
  Future<void> _syncPlaces() async {
    try {
      final mine = await DropperStore(widget.me.rootId).load();
      if (mine == null) return;
      await vault!.setPhonePlaces(base64.encode(await mine.public()), await _myPlaces());
    } on ApiError catch (e) {
      await noteError('vault phone places: ${e.status} ${e.code}');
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
    try {
      final key = await vault!.create(secret.text);
      secret.clear();
      repeat.clear();
      await _refresh();
      if (!mounted) return;
      setState(() {
        working = false;
        recovery = key;
        status = _Status.open;
      });
      _touch();
    } on ApiError catch (e) {
      _fail(e.message);
    }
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
              Padding(padding: const EdgeInsets.fromLTRB(22, 2, 22, 4), child: Text(t('Phones'), style: c.type.titleMedium)),
              Padding(padding: const EdgeInsets.fromLTRB(22, 0, 22, 8), child: Text(t('A phone on this list can back up folders into the vault while it is locked, only into the vault\'s folders it backs up to. It can add files, and can read nothing here, not even what it sent. The server can neither read the list nor add to it. A folder added later counts once the vault has been opened on that phone.'), style: c.type.bodySmall)),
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
    await _work(() => vault!.changePassword(next));
    if (mounted && error == null) say(context, overButton: true, t('Vault password changed. The recovery key stays the same.'), kind: Notice.success);
  }

  // The old key stops opening the vault; the new one is shown once, as when the vault was made.
  Future<void> _newRecovery() async {
    final sure = await askSure(context, title: t('New recovery key'), body: t('The recovery key you have now stops working. You will see the new one once, to save it.'), confirm: t('Make a new key'));
    if (!sure || !mounted) return;
    String? made;
    await _work(() async {
      made = await vault!.newRecoveryKey();
      await keys.renew(vault!.header!);
    });
    if (mounted && made != null) {
      setState(() {
        saved = false;
        recovery = made;
      });
    }
  }

  /// The key behind the fingerprint is not this vault's, or nothing says it is: the password, then.
  Future<void> _fingerIsOld() async {
    await keys.forget();
    await vault!.lock();
    _fail(t('Enter the vault password this time.'));
    if (mounted) setState(() => fingerprint = false);
  }

  Future<void> _unlockWithFinger() async {
    // A vault started over elsewhere has another key. With the old one it would open empty, and what is
    // added then could not be read by any other device.
    final mine = await keys.isFor(vault!.header!);
    if (mine == false) return _fingerIsOld();
    away = true; // the system's question counts as leaving the app
    final key = await keys.read();
    if (!mounted) return;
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
    final done = await keys.save(key, vault!.header!);
    key.fillRange(0, key.length, 0);
    if (!mounted) return;
    setState(() => fingerprint = done);
    if (done) say(context, overButton: true, t('The vault now opens with your fingerprint.'), kind: Notice.success);
  }

  PreferredSizeWidget _selectionBar() => AppBar(
        backgroundColor: context.kb.accentSoft,
        leading: IconButton(tooltip: t('Clear selection'), icon: const Icon(LucideIcons.x), onPressed: () => setState(picked.clear)),
        title: Text(t('{n} selected', {'n': picked.length})),
        actions: [
          // With everything chosen the same button undoes it.
          if (picked.length < here.length)
            IconButton(tooltip: t('Select all'), icon: const Icon(LucideIcons.checkCheck), onPressed: () => setState(() => picked.addAll(here.map((f) => f.id))))
          else
            IconButton(tooltip: t('Deselect all'), icon: const Icon(LucideIcons.squareMinus), onPressed: () => setState(picked.clear)),
          IconButton(tooltip: t('Move to folder…'), icon: const Icon(LucideIcons.folderInput), onPressed: () => _moveInside(chosen)),
          if (chosen.every((f) => !f.isFolder)) IconButton(tooltip: t('Move to My files'), icon: const Icon(LucideIcons.lockOpen), onPressed: _takeOutAll),
          IconButton(tooltip: t('Delete for good'), icon: Icon(LucideIcons.trash2, color: context.kb.danger), onPressed: () => _trashAll(chosen)),
        ],
      );

  Future<void> _takeOutAll() async {
    final list = chosen;
    if (!await askSure(context, title: t('Move to My files'), body: t('{n} files leave the vault. The server can read them again.', {'n': list.length}), confirm: t('Move to My files')) || !mounted) return;
    await _work(() async {
      for (final f in list) {
        await vault!.takeOut(f, progress: _show);
      }
      progress = null;
      Transfers.instance.arrived.value++;
    });
    if (mounted) setState(picked.clear);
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

  // Folders kept in the vault go now: only an open vault has the key.
  Future<void> _backUp() async {
    final folders = (await watchedFolders()).where((f) => f.toVault).toList();
    if (folders.isEmpty || !mounted) return;
    final phone = RealFolders(() async => (await Connectivity().checkConnectivity()).contains(ConnectivityResult.wifi));
    var sent = 0;
    await _work(() async {
      sent = await runVaultFolders(vault!, phone, folders, data: await loadMobileData(), stop: () => !mounted || !(vault?.isOpen ?? false), onFile: (name) {
        if (mounted) setState(() => moving = t('Backing up {name}', {'name': name}));
      });
      moving = null;
    });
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
    } on ApiError catch (e) {
      _fail(e.message);
    }
  }

  /// Runs something that takes a while, and says it if it fails.
  Future<void>? _running;

  Future<void> _work(Future<void> Function() job) async {
    setState(() {
      working = true;
      error = null;
    });
    _touch();
    try {
      await (_running = job());
      await _refresh();
      if (mounted) setState(() => working = false);
    } on ApiError catch (e) {
      _fail(e.message);
    } on VaultError catch (e) {
      _fail(e.message);
    } on FileSystemException catch (e) {
      _fail(e.message);
    }
    _touch();
    if (leftWhileWorking) {
      leftWhileWorking = false;
      await _lock();
    }
  }

  List<VaultFile> get here {
    // Names are only known here, in the open vault: a search asks nothing of the server.
    final wanted = foldName(query.trim());
    final found = files.where((f) => wanted.isEmpty ? f.folder == path : foldName(f.name).contains(wanted)).toList();
    found.sort((a, b) => a.isFolder == b.isFolder ? 0 : (a.isFolder ? -1 : 1));
    return found;
  }

  List<VaultFile> get chosen => files.where((f) => picked.contains(f.id)).toList();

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
    final name = await askText(context, title: t('New folder'), label: t('Folder name'), confirm: t('Create'), value: '', private: true);
    if (name != null && name.trim().isNotEmpty) await _work(() => vault!.addFolder(name.trim(), path));
  }

  // The camera's file is in the app's own cache, not the gallery; it goes once sealed into the vault.
  Future<void> _capture({required bool video}) async {
    away = true;
    final shot = video ? await ImagePicker().pickVideo(source: ImageSource.camera) : await ImagePicker().pickImage(source: ImageSource.camera);
    if (shot == null) return;
    final file = File(shot.path);
    final stamp = DateTime.now().toIso8601String().substring(0, 19).replaceAll(RegExp('[-:]'), '').replaceFirst('T', '_');
    final ending = shot.path.contains('.') ? shot.path.substring(shot.path.lastIndexOf('.')) : (video ? '.mp4' : '.jpg');
    try {
      await _addAll([(file, '${video ? 'VID' : 'IMG'}_$stamp$ending')]);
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
    if (to == null) return;
    await _work(() async {
      for (final f in list) {
        await (f.isFolder ? vault!.moveFolder(files, f, to) : vault!.moveTo(f, to));
      }
    });
    if (mounted) setState(picked.clear);
  }

  Future<void> _trashAll(List<VaultFile> list) async {
    if (!await askSure(context, title: t('Delete {n} items for good?', {'n': list.length}), body: t('What is deleted in the vault does not go to the trash: nobody could open it there.'), confirm: t('Delete for good'), danger: true) || !mounted) return;
    await _work(() async {
      for (final f in list) {
        await (f.isFolder ? vault!.removeFolder(files, f) : vault!.remove(f));
      }
    });
    if (mounted) setState(picked.clear);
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
    await _work(() async {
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
    await _work(() async {
      for (final (i, n) in list.indexed) {
        if (mounted) setState(() => moving = t('Moving {i} of {n}', {'i': i + 1, 'n': list.length}));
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
      if (mounted) await shareLink(context, widget.api, _node(f), fragment: fragment);
    } on ApiError catch (e) {
      if (mounted) say(context, overButton: true, e.message, kind: Notice.error);
    } on VaultError catch (e) {
      if (mounted) say(context, overButton: true, e.message, kind: Notice.error);
    }
  }

  Future<void> _takeOut(VaultFile f) async {
    if (!await askSure(context, title: t('Move to My files'), body: t('“{name}” leaves the vault. The server can read it again.', {'name': f.name}), confirm: t('Move to My files')) || !mounted) return;
    await _work(() async {
      await vault!.takeOut(f, progress: _show);
      progress = null;
      pictures.remove(f.id);
      Transfers.instance.arrived.value++; // My files has a new file
      if (mounted) say(context, overButton: true, t('Moved to My files: {n}', {'n': 1}), kind: Notice.success);
    });
  }

  Node _node(VaultFile f) => Node(f.id, f.name, false, f.size, f.meta['type'] as String?, f.rev, f.meta['mtime'] as int? ?? 0);

  Future<void> _open(VaultFile f) async {
    if (f.isFolder) {
      return setState(() {
        path = f.path;
        searching = false;
        query = '';
      });
    }
    if (kindOf(_node(f)) == Kind.image) return _showPictures(f);
    await _openFile(f);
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

  Future<void> _showPictures(VaultFile f) async {
    final all = here.where((x) => !x.isFolder && kindOf(_node(x)) == Kind.image).toList();
    await Navigator.push(context, MaterialPageRoute(builder: (_) => VaultPictures(all: all, start: all.indexOf(f), load: _pictureNow, touched: _touch)));
  }

  Future<void> _openFile(VaultFile f) => _work(() async {
        // A film plays while it arrives (K918); one that cannot be fed so comes whole, as before.
        if (kindOf(_node(f)) == Kind.video) {
          VaultFeed? feed;
          try {
            feed = await vault!.feed(f);
          } on Exception {
            feed = null;
          }
          if (feed != null) {
            if (!mounted) return feed.close();
            final open = feed;
            unawaited(Navigator.push(context, MaterialPageRoute(builder: (_) => LocalViewer(file: File(''), stream: open.url, name: f.name, kind: Kind.video))).whenComplete(open.close));
            return;
          }
        }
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
  Future<void> _menu(VaultFile f) => showPanel(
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
                  ClipRRect(borderRadius: BorderRadius.circular(8), child: SizedBox.square(dimension: 40, child: _thumb(f))),
                  const SizedBox(width: 12),
                  Expanded(child: Text(f.name, maxLines: 2, overflow: TextOverflow.ellipsis, style: c.type.titleSmall)),
                  IconButton(tooltip: t('Details'), icon: Icon(LucideIcons.info, size: 20, color: c.kb.muted), onPressed: () => act(() async => _details(f))),
                ]),
              ),
              if (!f.isFolder)
                SheetGroup(t('Share'), [
                  SheetAction(LucideIcons.link, t('Share link'), () => act(() => _shareLink(f))),
                  SheetAction(LucideIcons.share2, t('Share'), () => act(() => _out(f, (plain) {
                        // The app's own way, which hands out this very file. The plugin makes a copy that the lock
                        // knows nothing of. It stays until the vault locks: the other app may be slow to read it.
                        handed = true;
                        return platform.invokeMethod('shareFiles', {'items': [plain.path], 'mime': _node(f).mime});
                      }))),
                  SheetAction(LucideIcons.externalLink, t('Open with'), () => act(() => _out(f, (plain) async {
                        if (!await openOutside(plain) && mounted) say(context, overButton: true, t('No app on this phone opens this file.'), kind: Notice.warning);
                      }))),
                ]),
              SheetGroup(t('Keep'), [
                if (!f.isFolder) SheetAction(LucideIcons.folderDown, t('Save as…'), () => act(() => _out(f, (plain) => guard(context, () => platform.invokeMethod('saveAs', {'path': plain.path, 'name': f.name, 'mime': _node(f).mime}))))),
                if (!f.isFolder) SheetAction(LucideIcons.lockOpen, t('Move to My files'), () => act(() => _takeOut(f))),
              ]),
              SheetGroup(t('Organize'), [
                SheetAction(LucideIcons.pencil, t('Rename'), () => act(() => _rename(f))),
                SheetAction(LucideIcons.folderInput, t('Move to…'), () => act(() => _moveInside([f]))),
              ]),
              const Divider(height: 14),
              SheetItem(icon: LucideIcons.trash2, label: t('Delete for good'), danger: true, centered: true, onTap: () => act(() => _trashAll([f]))),
              const SizedBox(height: 4),
            ]),
          );
        },
      );

  // Opened here, then handed on: away is set, as leaving for another app must not lock the vault midway.
  Future<void> _out(VaultFile f, Future<void> Function(File plain) then) => _work(() async {
        final plain = await vault!.open(f, progress: (got) {
          if (mounted && f.sealedSize > 0) setState(() => progress = got / f.sealedSize);
        });
        progress = null;
        away = true;
        await then(plain);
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
    if (name != null && name.isNotEmpty && name != f.name) await _work(() => f.isFolder ? vault!.renameFolder(files, f, name) : vault!.rename(f, name));
  }

  InputDecoration _password(String label) => InputDecoration(
        labelText: label,
        suffixIcon: IconButton(
          tooltip: t(showSecret ? 'Hide what you typed' : 'Show what you typed'),
          icon: Icon(showSecret ? LucideIcons.eyeOff : LucideIcons.eye, size: 20, color: context.kb.muted),
          onPressed: () => setState(() => showSecret = !showSecret),
        ),
      );

  Widget _createForm() => ListView(padding: const EdgeInsets.fromLTRB(Gap.screen, 12, Gap.screen, 30), children: [
        Text(t('Create the vault'), style: context.type.headlineMedium),
        const SizedBox(height: 8),
        Text(t('Files in the vault are encrypted on this phone before they are uploaded. Nobody else can read them or their names, not even whoever runs this server.'), style: context.type.bodyMedium?.copyWith(color: context.kb.muted)),
        const SizedBox(height: 20),
        TextField(controller: secret, obscureText: !showSecret, autocorrect: false, enableSuggestions: false, enableIMEPersonalizedLearning: false, keyboardType: TextInputType.visiblePassword, autofillHints: const [AutofillHints.newPassword], decoration: _password(t('Vault password'))),
        const SizedBox(height: 12),
        TextField(controller: repeat, obscureText: !showSecret, autocorrect: false, enableSuggestions: false, enableIMEPersonalizedLearning: false, keyboardType: TextInputType.visiblePassword, autofillHints: const [AutofillHints.newPassword], decoration: InputDecoration(labelText: t('Repeat the vault password'))),
        if (error != null) Padding(padding: const EdgeInsets.only(top: 10), child: Text(error!, style: TextStyle(color: context.kb.danger))),
        const SizedBox(height: 16),
        Tap(
          onTap: () => setState(() => understood = !understood),
          scale: 1,
          child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
            Icon(understood ? LucideIcons.circleCheck : LucideIcons.circle, size: 21, color: understood ? context.kb.accent : context.kb.faint),
            const SizedBox(width: 12),
            Expanded(child: Text(t('I understand that nobody can get my files back for me'), style: context.type.bodyMedium)),
          ]),
        ),
        const SizedBox(height: 18),
        FilledButton(onPressed: working || !understood ? null : _create, child: Text(working ? t('Creating…') : t('Create the vault'))),
      ]);

  Widget _recoveryPage() => ListView(padding: const EdgeInsets.fromLTRB(Gap.screen, 12, Gap.screen, 30), children: [
        Text(t('Save your recovery key'), style: context.type.headlineMedium),
        const SizedBox(height: 8),
        Text(t('If you forget the vault password, this key is the only way in. Keep it somewhere safe, away from this server. It will not be shown again.'), style: context.type.bodyMedium?.copyWith(color: context.kb.muted)),
        const SizedBox(height: 18),
        Panel(child: SelectableText(recovery!, style: context.type.bodyLarge?.copyWith(fontFeatures: const [FontFeature.tabularFigures()], height: 1.6))),
        const SizedBox(height: 12),
        // Copy, into a password manager or anywhere safe: the button that asked a manager to save it did not
        // work reliably (Bitwarden did not offer to), so it went (K709).
        CopyButton(text: recovery!),
        const SizedBox(height: 16),
        Tap(
          onTap: () => setState(() => saved = !saved),
          scale: 1,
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

  Widget _confirmForm() => ListView(padding: const EdgeInsets.fromLTRB(Gap.screen, 30, Gap.screen, 30), children: [
        Center(child: Icon(LucideIcons.shieldCheck, size: 34, color: context.kb.muted)),
        const SizedBox(height: 18),
        Text(t('Your account password, once'), textAlign: TextAlign.center, style: context.type.headlineSmall),
        const SizedBox(height: 6),
        Text(t('This app was signed in through the browser, and your vault opens only in the app. Type your account password once, and this phone may open it.'), textAlign: TextAlign.center, style: context.type.bodyMedium?.copyWith(color: context.kb.muted)),
        const SizedBox(height: 22),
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

  Widget _unlockForm() => ListView(padding: const EdgeInsets.fromLTRB(Gap.screen, 30, Gap.screen, 30), children: [
        if (vault?.older case final older?) ...[_olderHeader(older), const SizedBox(height: 22)],
        Center(
          child: Icon(LucideIcons.lock, size: 34, color: context.kb.muted),
        ),
        const SizedBox(height: 18),
        Text(t('Vault'), textAlign: TextAlign.center, style: context.type.headlineSmall),
        const SizedBox(height: 4),
        Text(t('Only you can open what is in here.'), textAlign: TextAlign.center, style: context.type.bodyMedium?.copyWith(color: context.kb.muted)),
        const SizedBox(height: 26),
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
          OutlinedButton.icon(onPressed: working ? null : _unlockWithFinger, icon: const Icon(LucideIcons.fingerprintPattern, size: 19), label: Text(t('Use fingerprint'))),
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
      await vault?.forgetSeen();
      useRecovery = false;
      secret.clear();
      await _load();
      if (mounted) say(context, overButton: true, t('The vault was deleted. Make a new one.'), kind: Notice.success);
    }
  }

  Widget _thumb(VaultFile f) {
    if (f.isFolder) return Container(color: context.kb.raised, child: LayoutBuilder(builder: (_, box) => Center(child: Icon(LucideIcons.folder, color: kindColor(Kind.folder), size: (box.biggest.shortestSide * .5).clamp(22, 84)))));
    final node = _node(f), kind = kindOf(node);
    final icon = Container(color: kindColor(kind).withValues(alpha: .12), child: Center(child: Icon(kindIcon(kind), color: kindColor(kind), size: 28)));
    // A sealed picture made when it came in shows for any kind; a picture without one is small
    // enough to open whole; a video or a PDF without one keeps its icon.
    final hasSmall = vault!.thumbs.containsKey(f.fileId);
    if (!hasSmall && (kind != Kind.image && kind != Kind.video && kind != Kind.pdf)) return icon;
    final picture = FutureBuilder<ImageProvider?>(
      future: _picture(f),
      builder: (_, s) => s.data == null ? icon : Image(image: s.data!, fit: BoxFit.cover, gaplessPlayback: true, errorBuilder: (_, _, _) => icon),
    );
    if (kind != Kind.video) return picture;
    return Stack(fit: StackFit.expand, children: [picture, Positioned(top: 5, right: 5, child: VideoMark(node: node))]);
  }

  Widget _list() {
    final shown = here;
    if (shown.isEmpty && query.trim().isNotEmpty) return Empty(icon: LucideIcons.searchX, title: t('Nothing found'));
    if (shown.isEmpty) return Empty(icon: LucideIcons.lockOpen, title: t('Nothing in the vault yet.'), body: t('Add with the plus button. Files are encrypted on this phone first.'));
    final note = vault!.unreadable > 0 ? Padding(padding: const EdgeInsets.all(Gap.screen), child: Text(t('{n} items could not be read with this vault key.', {'n': vault!.unreadable}), style: TextStyle(color: context.kb.danger))) : null;
    // The tiles and rows of My files, with the vault's own sealed pictures: every list of files alike.
    if (grid && query.trim().isEmpty) {
      return CustomScrollView(slivers: [
        if (note != null) SliverToBoxAdapter(child: note),
        SliverPadding(
          padding: fileGridPadding.copyWith(top: 10, bottom: 110),
          sliver: SliverGrid.builder(
            gridDelegate: fileGrid(context, view.columns),
            itemCount: shown.length,
            itemBuilder: (_, i) => FileCard(
              api: null,
              node: _node(shown[i]),
              picture: _thumb(shown[i]),
              marks: false,
              selected: picked.contains(shown[i].id),
              onTap: working ? () {} : () => picked.isEmpty ? _open(shown[i]) : _pick(shown[i]),
              onHold: () => _hold(shown, i),
              onMenu: picked.isEmpty ? () => _menu(shown[i]) : null,
            ),
          ),
        ),
      ]);
    }
    return ListView.builder(
      padding: const EdgeInsets.only(bottom: 110),
      itemCount: shown.length + (note == null ? 0 : 1),
      itemBuilder: (_, k) {
        if (note != null && k == 0) return note;
        final i = note == null ? k : k - 1, f = shown[i];
        final searchingHere = query.trim().isNotEmpty && f.folder.isNotEmpty;
        return FileTile(
          api: null,
          node: _node(f),
          picture: _thumb(f),
          marks: false,
          large: view.large,
          detail: f.isFolder ? (searchingHere ? f.folder : formatSize(_sizeOf(f))) : (searchingHere ? '${f.folder} · ${formatSize(f.size)}' : formatSize(f.size)),
          selected: picked.contains(f.id),
          selecting: picked.isNotEmpty,
          onTap: working ? () {} : () => picked.isEmpty ? _open(f) : _pick(f),
          onHold: () => _hold(shown, i),
          onMenu: () => _menu(f),
        );
      },
    );
  }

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
          appBar: picked.isNotEmpty ? _selectionBar() : AppBar(
            leading: IconButton(icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.maybePop(context)),
            titleSpacing: 0,
            title: Text(status != _Status.open ? '' : (path.isEmpty ? t('Vault') : path.split('/').last), maxLines: 1, overflow: TextOverflow.ellipsis),
            actions: [
              if (status == _Status.open && recovery == null) ...[
                IconButton(tooltip: t('Search in the vault'), icon: const Icon(LucideIcons.search, size: 21), onPressed: () => setState(() => searching = true)),
                ViewMenu(view: view),
                IconButton(tooltip: t('Lock'), icon: const Icon(LucideIcons.lock, size: 21), onPressed: working ? null : _lock),
                PopupMenuButton<String>(
                  popUpAnimationStyle: quickMenu,
                  tooltip: t('More actions'),
                  enabled: !working,
                  icon: const Icon(LucideIcons.ellipsisVertical, size: 21),
                  onSelected: (what) => switch (what) {
                    'password' => _changePassword(),
                    'recovery' => _newRecovery(),
                    'phones' => _phones(),
                    'app' => _toggleAppOnly(),
                    _ => _toggleFinger(),
                  },
                  itemBuilder: (c) => [
                    for (final (value, icon, label, on) in [
                      ('password', LucideIcons.keyRound, t('Change vault password'), false),
                      ('recovery', LucideIcons.lifeBuoy, t('New recovery key'), false),
                      ('phones', LucideIcons.smartphone, t('Phones'), false),
                      ('finger', LucideIcons.fingerprintPattern, t('Use fingerprint'), fingerprint),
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
          floatingActionButton: status == _Status.open && !working && recovery == null
              ? Tap(
                  onTap: _addMenu,
                  label: t('Add to the vault'),
                  child: Container(width: 58, height: 58, decoration: BoxDecoration(color: context.kb.accent, borderRadius: BorderRadius.circular(20)), child: Icon(LucideIcons.plus, color: context.kb.onAccent)),
                )
              : null,
          body: Column(children: [
            if (working) LinearProgressIndicator(value: progress, minHeight: 3),
            if (searching && status == _Status.open)
              Padding(
                padding: const EdgeInsets.fromLTRB(Gap.screen, 0, Gap.screen, 8),
                child: TextField(autofocus: true, autocorrect: false, enableSuggestions: false, enableIMEPersonalizedLearning: false, onChanged: (q) => setState(() => query = q), textInputAction: TextInputAction.search, decoration: InputDecoration(hintText: t('Search in the vault'), isDense: true)),
              ),
            if (moving != null) Padding(padding: const EdgeInsets.fromLTRB(Gap.screen, 10, Gap.screen, 0), child: Text(moving!, style: context.type.bodySmall)),
            // On the forms the message sits under the field it is about; elsewhere at the top.
            if (error != null && status == _Status.open) Padding(padding: const EdgeInsets.all(16), child: Text(error!, style: TextStyle(color: context.kb.danger))),
            Expanded(
              child: switch (status) {
                _Status.loading => const Center(child: CircularProgressIndicator()),
                _Status.none => _createForm(),
                _Status.locked => _unlockForm(),
                _Status.confirm => _confirmForm(),
                _Status.open => recovery != null ? _recoveryPage() : PinchColumns(columns: view.columns, most: 4, onChange: view.setColumns, child: _list()),
              },
            ),
          ]),
        ),
        ),
      );
}

/// The pictures of a vault folder: swipe between them. The ones beside the one on screen are opened
/// ahead, so that the next is there when the finger gets to it.
class VaultPictures extends StatefulWidget {
  const VaultPictures({super.key, required this.all, required this.start, required this.load, required this.touched});
  final List<VaultFile> all;
  final int start;
  final Future<File?> Function(VaultFile) load;
  final VoidCallback touched;
  @override
  State<VaultPictures> createState() => _VaultPicturesState();
}

class _VaultPicturesState extends State<VaultPictures> {
  late final pages = PageController(initialPage: widget.start);
  late int index = widget.start;
  bool zoomed = false;
  final _boxes = <String, GlobalKey<ZoomBoxState>>{};
  final _opened = <String, File>{}; // opened already: shown at once, with no ring in between

  @override
  void initState() {
    super.initState();
    _open(index);
    _ahead();
  }

  // Opened, and drawn ready, before its page comes.
  Future<File?> _open(int i) => widget.load(widget.all[i]).then((file) {
        if (file != null && mounted) {
          _opened[widget.all[i].id] = file;
          precacheImage(pictureFile(file, 2048), context, onError: (_, _) {});
        }
        return file;
      });

  @override
  void dispose() {
    pages.dispose();
    super.dispose();
  }

  void _ahead() {
    for (final i in [index + 1, index - 1]) {
      if (i >= 0 && i < widget.all.length) _open(i);
    }
  }

  @override
  Widget build(BuildContext context) => MediaFrame(
        bar: AppBar(
          backgroundColor: Colors.black54,
          foregroundColor: Colors.white,
          leading: IconButton(icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.pop(context)),
          titleSpacing: 0,
          title: FileName(widget.all[index].name, style: const TextStyle(color: Colors.white, fontSize: 15)),
        ),
        child: PictureTaps(
          box: () => _boxes[widget.all[index].id]?.currentState,
          child: PageView.builder(
          controller: pages,
          physics: zoomed ? const NeverScrollableScrollPhysics() : const QuickPages(),
          itemCount: widget.all.length,
          onPageChanged: (i) {
            widget.touched();
            setState(() {
              index = i;
              zoomed = false;
            });
            _ahead();
          },
          itemBuilder: (_, i) => FutureBuilder<File?>(
            future: widget.load(widget.all[i]),
            builder: (c, s) {
              final file = s.data ?? _opened[widget.all[i].id];
              if (file == null && s.connectionState != ConnectionState.done) return const Center(child: CircularProgressIndicator(color: Colors.white70));
              if (file == null) return const Center(child: Icon(LucideIcons.imageOff, color: Colors.white54, size: 56));
              return ZoomBox(
                key: _boxes.putIfAbsent(widget.all[i].id, GlobalKey.new),
                onZoom: (z) => setState(() => zoomed = z),
                child: Center(child: Image(image: pictureFile(file, 2048), gaplessPlayback: true)),
              );
            },
          ),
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
    final name = (await askText(context, title: t('New folder'), label: t('Folder name'), confirm: t('Create'), value: '', private: true))?.trim();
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
          leading: IconButton(icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.maybePop(context)),
          titleSpacing: 0,
          title: Text(t('Move to…')),
          actions: [
            if (widget.make != null) IconButton(tooltip: t('New folder'), icon: const Icon(LucideIcons.folderPlus, size: 21), onPressed: making ? null : _newFolder),
            const SizedBox(width: 6),
          ],
        ),
        body: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(Gap.screen, 4, Gap.screen, 10),
            child: Row(children: [
              Icon(LucideIcons.lock, size: 16, color: context.kb.muted),
              const SizedBox(width: 6),
              Expanded(child: Text(at.isEmpty ? t('Vault') : '${t('Vault')} / $at', maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.titleMedium)),
            ]),
          ),
          Expanded(
            child: here.isEmpty
                ? Empty(icon: LucideIcons.folder, title: t('No folders here'))
                : ListView(children: [
                    for (final f in here)
                      Row2(
                        icon: LucideIcons.folder,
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
