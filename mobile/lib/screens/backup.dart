import 'dart:async';
import 'dart:math';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:keptbox_folders/keptbox_folders.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../album_state.dart';
import '../api.dart';
import '../backup_monitor.dart';
import '../data_limit.dart';
import '../pool.dart';
import '../camera_backup.dart';
import '../folder_backup.dart';
import '../i18n.dart';
import '../locked.dart' show LockedAssets;
import '../notify.dart';
import '../phone.dart';
import '../shared_place.dart';
import '../phone_albums.dart' show albumsAsAlbumsKey, emptyAlbumsKey;
import '../share_in.dart' show platform;
import '../vault_key.dart';
import '../waits.dart';
import '../week.dart';
import 'night_backup.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'actions.dart' show pickFolderAt;
import 'files.dart' show FilesScreen;
import 'home.dart';
import 'shell.dart';
import 'transfers_screen.dart';
import 'vault.dart' show openVault;
import 'viewer.dart' show openFile;

/// What the backup page showed last, shown again at once while it is asked anew (K1038): it had the
/// albums and the switches come in a moment late, and jump.
class _Last {
  static bool ready = false;
  static MediaRules rules = const MediaRules();
  static MobileData data = MobileData();
  static List<WatchedFolder> folders = [];
  static BackupTiming? timing;
  static bool canDrop = false, exact = true, instant = true, charging = false, asAlbums = true, emptyAlbums = false;
  static int sdk = 99, width = 3;
  static List<Album> albums = [];
  static Set<String>? chosen;
}

/// Everything about camera backup: what it is doing, what it sent, what it takes.
class BackupScreen extends StatefulWidget {
  const BackupScreen({super.key, required this.app});
  final App app;
  @override
  State<BackupScreen> createState() => _BackupScreenState();
}

class _BackupScreenState extends State<BackupScreen> with WidgetsBindingObserver {
  final phone = RealPhone(ask: true);
  final monitor = BackupMonitor.instance;
  MediaRules rules = const MediaRules();
  MobileData data = MobileData(); // its limit, and what went this month
  bool free = true; // Android leaves background work alone
  bool maker = false; // the phone's maker has a page of its own for it
  bool wasGoing = false, charging = false;
  bool asAlbums = true; // the phone's albums become albums on the server (K1713)
  bool emptyAlbums = false; // those with nothing in them too
  BackupTiming? cameraTiming; // null: as they come
  bool canDrop = false; // this phone may back up into the vault while it is locked
  bool instant = true, exact = true;
  int sdk = 99;
  bool refreshOn = true, lowPower = false; // iOS: Background App Refresh, Low Power Mode
  int width = 3; // files at once
  List<Album> albums = [];
  Set<String>? chosen;
  List<WatchedFolder> folders = [];

  // The pages opened from here (photos, a folder) show this state: they are drawn again with it.
  final _pages = ValueNotifier(0);

  @override
  void setState(VoidCallback fn) {
    super.setState(fn);
    _pages.value++;
  }

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    monitor.watch();
    monitor.addListener(_changed);
    if (_Last.ready) {
      rules = _Last.rules;
      data = _Last.data;
      folders = _Last.folders;
      cameraTiming = _Last.timing;
      canDrop = _Last.canDrop;
      exact = _Last.exact;
      sdk = _Last.sdk;
      instant = _Last.instant;
      charging = _Last.charging;
      asAlbums = _Last.asAlbums;
      emptyAlbums = _Last.emptyAlbums;
      width = _Last.width;
      albums = _Last.albums;
      chosen = _Last.chosen;
    }
    _load();
    _background();
  }

  // A run that ended has moved the folders' times.
  void _changed() {
    final going = monitor.live != null;
    if (wasGoing && !going) _load();
    wasGoing = going;
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    monitor.removeListener(_changed);
    _pages.dispose();
    super.dispose();
  }

  // Back from Android's settings: see what was decided there.
  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed) _background();
  }

  Future<void> _background() async {
    final isFree = await backgroundIsFree(), hasPage = await hasMakerPage();
    if (mounted) {
      setState(() {
        free = isFree;
        maker = hasPage;
      });
    }
  }

  Future<void> _load() async {
    final p = await SharedPreferences.getInstance();
    final found = await watchedFolders(), saved = await loadRules(), timing = await loadCameraTiming(), dataNow = await loadMobileData();
    final drops = await DropperStore(widget.app.me.rootId).load() != null;
    var exactNow = true, sdkNow = 99, refreshNow = true, lowNow = false;
    try {
      final state = await Folders.phoneState();
      exactNow = state['exact'] ?? true;
      sdkNow = state['sdk'] ?? 99;
      refreshNow = state['backgroundRefresh'] ?? true;
      lowNow = state['lowPower'] ?? false;
    } on Exception {
      // Not on a phone.
    }
    if (mounted) {
      setState(() {
        rules = saved;
        data = dataNow;
        folders = found;
        cameraTiming = timing;
        canDrop = drops;
        exact = exactNow;
        sdk = sdkNow;
        refreshOn = refreshNow;
        lowPower = lowNow;
        instant = p.getBool(instantKey) ?? true;
        charging = p.getBool(chargingKey) ?? false;
        asAlbums = p.getBool(albumsAsAlbumsKey) ?? true;
        emptyAlbums = p.getBool(emptyAlbumsKey) ?? false;
        width = (p.getInt(uploadWidthKey) ?? defaultUploadWidth).clamp(1, maxUploadWidth); // what the uploads really use
      });
      _Last.ready = true;
      _Last.rules = rules;
      _Last.data = data;
      _Last.folders = folders;
      _Last.timing = cameraTiming;
      _Last.canDrop = canDrop;
      _Last.exact = exact;
      _Last.sdk = sdk;
      _Last.instant = instant;
      _Last.charging = charging;
      _Last.asAlbums = asAlbums;
      _Last.emptyAlbums = emptyAlbums;
      _Last.width = width;
    }
    if (p.getBool(enabledKey) ?? false) {
      await _loadAlbums();
    } else if (albums.isNotEmpty && mounted) {
      setState(() => albums = _Last.albums = []); // turned off: last time's albums are not this time's
    }
  }

  Future<void> _loadAlbums() async {
    if (!await phone.hasPermission()) return;
    final found = await phone.albums(), picked = await phone.chosenAlbums();
    found.sort((a, b) => a.isCamera == b.isCamera ? b.count.compareTo(a.count) : (a.isCamera ? -1 : 1));
    if (!mounted) return;
    setState(() {
      albums = found;
      chosen = picked;
    });
    _Last.albums = found;
    _Last.chosen = picked;
  }

  Future<void> _enable(bool on) async {
    final p = await SharedPreferences.getInstance();
    await p.setBool(enabledKey, on);
    await scheduleBackup();
    if (on) {
      await Notify.ask();
      await _loadAlbums();
      // Nothing is chosen for the person: they pick what goes, if anything.
      if (await phone.chosenAlbums() == null) await _choose({});
      _run();
      await _askForBackground();
    }
    await monitor.refresh();
  }

  // Said once, at the moment it matters, with the button that goes to the right page.
  Future<void> _askForBackground() async {
    final p = await SharedPreferences.getInstance();
    await _background();
    if (free || (p.getBool('background-asked') ?? false) || !mounted) return;
    await p.setBool('background-asked', true);
    if (mounted) _explainBackground();
  }

  /// What iOS allows, said plainly (ADR 0088).
  void _explainIos() => showPanel(context, (c) => Padding(
        padding: const EdgeInsets.fromLTRB(22, 4, 22, 18),
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          Text(t('Backups on iPhone'), style: c.type.titleMedium),
          const SizedBox(height: 8),
          Text(t('While KeptBox is open, backups run at once. When it is closed, iOS decides when KeptBox may run: mostly at night, while the phone charges and is on Wi-Fi, and less often for an app that is seldom opened.'), style: c.type.bodyMedium),
          const SizedBox(height: 8),
          Text(t('Leaving the app during a backup gives it about half a minute to finish what it is sending. The rest goes on later, from where it stopped.'), style: c.type.bodyMedium),
          const SizedBox(height: 8),
          Text(t('Only folders chosen in Files can be backed up: iOS does not let apps read the folders of other apps, such as WhatsApp\'s.'), style: c.type.bodyMedium),
          if (!refreshOn) ...[
            const SizedBox(height: 8),
            Text(t('Background App Refresh is off for KeptBox, so iOS does not run backups in the background. Turn it on in Settings.'), style: c.type.bodyMedium?.copyWith(color: c.kb.warning)),
          ],
          if (lowPower) ...[
            const SizedBox(height: 8),
            Text(t('Low Power Mode is on: iOS holds background work back until it is off.'), style: c.type.bodyMedium),
          ],
          if (!refreshOn) ...[
            const SizedBox(height: 16),
            FilledButton(
              onPressed: () {
                Navigator.pop(c);
                platform.invokeMethod('openSettings').catchError((_) => null);
              },
              child: Text(t('Open Settings')),
            ),
          ],
        ]),
      ));

  void _explainBackground() => showPanel(context, (c) => Padding(
        padding: const EdgeInsets.fromLTRB(22, 4, 22, 18),
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          Text(t('Let backups run in the background'), style: c.type.titleMedium),
          const SizedBox(height: 8),
          Text(t('To save battery, Android can stop apps it thinks are idle, and backups then wait until you open KeptBox. Allowing it here takes one tap.'), style: c.type.bodyMedium),
          const SizedBox(height: 16),
          FilledButton(
            onPressed: () {
              Navigator.pop(c);
              askBackgroundFree();
            },
            child: Text(t('Allow background work')),
          ),
          if (maker)
            OutlinedButton(
              onPressed: () {
                Navigator.pop(c);
                openMakerPage();
              },
              child: Text(t('Open this phone\'s own battery settings')),
            ),
        ]),
      ));

  Future<void> _setRules(MediaRules next) async {
    setState(() => rules = next);
    await saveRules(next);
  }

  // Photos and folders share one limit, so it has one place, always there: under "For all of them" (K7501: it
  // came and went with the switches, now here and now there, and the owner took it for two limits, or found none).
  bool get _photosOnData => monitor.enabled && (rules.photosOnData || (rules.videos && rules.videosOnData));
  bool get _foldersOnData => folders.any((f) => !f.wifiOnly && !f.paused);

  Widget _dataRow() => Row2(
        key: const ValueKey('data-limit'),
        icon: LucideIcons.gauge,
        title: t('Mobile data limit a month'),
        subtitle: !_photosOnData && !_foldersOnData ? t('Backups do not use mobile data now: they wait for Wi-Fi.') : t('{size} sent this month', {'size': formatSize(data.used)}),
        trailing: Row(mainAxisSize: MainAxisSize.min, children: [
          Text(data.limit == null ? t('No limit') : limitText(data.limit!), style: context.type.bodyMedium?.copyWith(color: context.kb.muted)),
          const SizedBox(width: 6),
          Icon(LucideIcons.chevronRight, size: 18, color: context.kb.faint),
        ]),
        onTap: _dataLimit,
      );

  void _dataLimit() => showPanel(context, (c) {
        Future<void> set(int? bytes) async {
          Navigator.pop(c);
          await setDataLimit(bytes);
          await _load(); // seen at once; Android is told after
          await monitor.refresh();
          await scheduleBackup();
        }

        return _LimitPanel(now: data.limit, choose: set);
      });

  Future<void> _setWidth(int n) async {
    setState(() => width = n);
    await (await SharedPreferences.getInstance()).setInt(uploadWidthKey, n);
  }

  Future<void> _choose(Set<String> ids) async {
    final before = chosen ?? const <String>{}, places = await phone.albumDestinations();
    setState(() => chosen = ids);
    await phone.choose(ids);
    // A newly chosen album goes into My files under its own name, not into one shared folder.
    for (final a in albums.where((a) => ids.contains(a.id) && !before.contains(a.id) && !places.containsKey(a.id))) {
      await phone.setAlbumDestination(a.id, a.name);
    }
  }

  /// Where a folder or album goes: a folder of My files picked by browsing, or, for the vault, a
  /// path typed in (the vault's folders are only known while it is open).
  /// [folder]: the name of the phone's folder that goes there; null for photos. Into a shared folder it goes as one of
  /// that name, not over what others put there.
  Future<String?> _placeFor(bool vault, String now, {String? folder}) async {
    if (vault) {
      final typed = await askText(context, title: t('Folder in the vault'), label: t('Path, like Backups/Signal'), confirm: t('Save'), value: now);
      final clean = typed?.split('/').map((p) => p.trim()).where((p) => p.isNotEmpty).join('/');
      return clean == null || clean.isEmpty ? null : clean;
    }
    final picked = await pickFolderAt(context, widget.app, title: t('Back up into…'), action: t('Back up here'), shared: (r) => r.add && (folder == null || r.change));
    if (picked == null) return null;
    if (picked.$2.isEmpty) {
      if (mounted) say(context, t('Choose a folder inside My files.'), kind: Notice.warning);
      return null;
    }
    if (folder != null && SharedPlace.of(picked.$2) != null) return sharedPlace(picked.$1, SharedPlace.of(picked.$2)!.label, below: folder);
    return picked.$2;
  }

  String _clock(int minute) => '${(minute ~/ 60).toString().padLeft(2, '0')}:${(minute % 60).toString().padLeft(2, '0')}';

  String _timingText(BackupTiming timing) {
    if (timing.mode == 'days') {
      final names = MaterialLocalizations.of(context).narrowWeekdays;
      final days = timing.days.length == 7 ? t('Every day') : (timing.days.toList()..sort()).map((d) => names[d % 7]).join(' ');
      return '$days · ${_clock(timing.minute)}';
    }
    return _everyText(timing.minutes);
  }

  static String _everyText(int minutes) => minutes % 60 != 0
      ? t('Every {n} minutes', {'n': minutes})
      : minutes == 60
          ? t('Every hour')
          : minutes == 24 * 60
              ? t('Every day')
              : t('Every {n} hours', {'n': minutes ~/ 60});

  /// How a folder's backup stands, in words.
  String _folderState(WatchedFolder f) {
    final last = f.lastRun;
    if (f.paused) return t('Off');
    final wait = monitor.foldersWait.where((x) => x.$1.uri == f.uri).firstOrNull?.$2;
    return [
      f.unfinished ? t('Stopped before it was through') : last == null ? t('Not backed up yet') : t('Last backup {when}', {'when': timeAgo(last)}),
      if (wait != null) waitText(wait),
    ].join(' · ');
  }

  /// A choice among a few, as a small pill: several fit on one line.
  Widget _pill(BuildContext c, String label, bool on, VoidCallback tap) => Tap(
        onTap: tap,
        inkOnTop: true,
        borderRadius: BorderRadius.circular(20),
        child: AnimatedContainer(
          duration: const Duration(milliseconds: 150),
          padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 9),
          decoration: BoxDecoration(
            color: on ? c.kb.accent : c.kb.raised,
            borderRadius: BorderRadius.circular(20),
            border: Border.all(color: on ? c.kb.accent : c.kb.line),
          ),
          child: Text(label, style: c.type.labelLarge?.copyWith(color: on ? c.kb.onAccent : c.kb.text)),
        ),
      );

  // Every so often, or on chosen days at a time. [selected] is false when something else is chosen
  // ([first], as the photos' "soon after"), and [timing] then only says what the choices start from.
  List<Widget> _timingRows(BuildContext c, BackupTiming timing, bool selected, void Function(BackupTiming) save, {Widget? first}) {
    BackupTiming days({Set<int>? on, int? minute}) => BackupTiming(mode: 'days', hours: timing.hours, every: timing.every, days: on ?? timing.days, minute: minute ?? timing.minute);
    final names = MaterialLocalizations.of(c).narrowWeekdays, onDays = selected && timing.mode == 'days', every = selected && timing.mode == 'hours';
    const usual = [60, 12 * 60, 24 * 60];
    final own = every && !usual.contains(timing.minutes);
    return [
      // One line that slides sideways, the chosen one brought into sight: wrapped, they took two lines of
      // the sheet (K1605).
      PillLine(
        chosen: [if (first != null) !selected, for (final m in usual) every && timing.minutes == m, own, onDays].indexOf(true),
        children: [
          ?first,
          for (final m in usual) _pill(c, _everyText(m), every && timing.minutes == m, () => save(BackupTiming(hours: m ~/ 60, days: timing.days, minute: timing.minute))),
          _pill(c, own ? _everyText(timing.minutes) : t('Other interval'), own, () async {
            final m = await _askMinutes(c, own ? timing.minutes : 30);
            if (m != null) save(BackupTiming(hours: max(1, m ~/ 60), every: m % 60 == 0 ? null : m, days: timing.days, minute: timing.minute));
          }),
          _pill(c, t('On chosen days'), onDays, () => save(days())),
        ],
      ),
      if (onDays)
        Padding(
          padding: const EdgeInsets.fromLTRB(20, 2, 20, 4),
          child: Row(children: [
            for (final d in const [1, 2, 3, 4, 5, 6, 7])
              Expanded(
                child: Tap(
                  onTap: () {
                    final next = {...timing.days};
                    next.contains(d) ? next.remove(d) : next.add(d);
                    if (next.isNotEmpty) save(days(on: next));
                  },
                  inkOnTop: true,
                  borderRadius: BorderRadius.circular(8),
                  child: Container(
                    margin: const EdgeInsets.symmetric(horizontal: 2),
                    height: 36,
                    alignment: Alignment.center,
                    decoration: BoxDecoration(color: timing.days.contains(d) ? c.kb.accent : c.kb.raised, borderRadius: BorderRadius.circular(8)),
                    child: Text(names[d % 7], style: c.type.labelMedium?.copyWith(color: timing.days.contains(d) ? c.kb.onAccent : c.kb.muted)),
                  ),
                ),
              ),
          ]),
        ),
      if (onDays)
        Row2(
          icon: LucideIcons.clock,
          title: t('Time'),
          trailing: Text(_clock(timing.minute), style: c.type.titleMedium),
          onTap: () async {
            final at = await showTimePicker(context: c, initialTime: TimeOfDay(hour: timing.minute ~/ 60, minute: timing.minute % 60));
            if (at != null) save(days(minute: at.hour * 60 + at.minute));
          },
        ),
    ];
  }

  /// An interval of one's own, in minutes. Not below what the check under the triggers can keep.
  Future<int?> _askMinutes(BuildContext c, int start) =>
      _askNumber(c, title: t('Other interval'), unit: t('minutes'), help: t('At least {n} minutes', {'n': BackupTiming.fewestMinutes}), start: start, least: BackupTiming.fewestMinutes, most: 7 * 24 * 60);

  Future<int?> _askNumber(BuildContext c, {required String title, required String unit, String? help, required int start, required int least, required int most}) async {
    final field = TextEditingController(text: '$start');
    int? read() {
      final n = int.tryParse(field.text.trim());
      return n == null || n < least || n > most ? null : n;
    }

    final got = await showDialog<int>(
      context: c,
      builder: (d) => StatefulBuilder(
        builder: (d, set) => AlertDialog(
          title: Text(title),
          content: TextField(
            controller: field,
            autofocus: true,
            keyboardType: TextInputType.number,
            onChanged: (_) => set(() {}),
            decoration: InputDecoration(suffixText: unit, helperText: help),
          ),
          actions: [
            TextButton(onPressed: () => Navigator.pop(d), child: Text(t('Cancel'))),
            FilledButton(onPressed: read() == null ? null : () => Navigator.pop(d, read()), child: Text(t('Save'))),
          ],
        ),
      ),
    );
    WidgetsBinding.instance.addPostFrameCallback((_) => Future.delayed(const Duration(milliseconds: 400), field.dispose)); // after it has gone
    return got;
  }

  // When the photos go: as they come, or at set times like a folder.
  void _cameraWhen() => _whenPanel(t('When photos go'), cameraTiming, soon: true, (next) async {
        setState(() => cameraTiming = next);
        await saveCameraTiming(next);
        await scheduleBackup();
        await monitor.refresh();
      });

  // What it shows is kept outside the panel's builder, which Android runs again when the keyboard comes or goes.
  void _whenPanel(String title, BackupTiming? start, Future<void> Function(BackupTiming?) keep, {bool soon = false}) {
    final now = ValueNotifier(start);
    showPanel(context, (c) => ValueListenableBuilder(
          valueListenable: now,
          builder: (c, timing, _) {
            void save(BackupTiming? next) {
              now.value = next;
              keep(next);
            }

            return SingleChildScrollView(
              child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.start, children: [
                Padding(padding: const EdgeInsets.fromLTRB(22, 2, 22, 6), child: Text(title, style: c.type.titleMedium)),
                ..._timingRows(c, timing ?? const BackupTiming(), timing != null, save, first: soon ? _pill(c, t('Soon after you take them'), timing == null, () => save(null)) : null),
                const SizedBox(height: 10),
              ]),
            );
          },
        ));
  }

  /// A page of this one: the photos', a folder's. The same groups in the same order on each: what, when, over
  /// what connection (the owner, 2026-12-13: a setting belongs with its subject, not under another's).
  Future<void> _page(String title, List<Widget> Function(BuildContext) rows) => Navigator.of(context).push(MaterialPageRoute(
        builder: (_) => ListenableBuilder(
          listenable: Listenable.merge([_pages, monitor]),
          builder: (c, _) => Scaffold(
            appBar: AppBar(leading: IconButton(tooltip: t('Back'), icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.pop(c)), titleSpacing: 0, title: Text(title, overflow: TextOverflow.ellipsis)),
            body: ListView(padding: EdgeInsets.fromLTRB(Gap.screen, 6, Gap.screen, navRoom(c) + 20), children: rows(c)),
          ),
        ),
      ));

  void _photos() => _page(t('Photos and videos'), (c) => [
        RowGroup([
          Row2(
            icon: LucideIcons.cloudUpload,
            title: t('Back up new photos'),
            subtitle: t('They go to your server by themselves, also with the app closed.'),
            trailing: Switch(key: const ValueKey('photos-on'), value: monitor.enabled, onChanged: _enable),
          ),
        ]),
        if (monitor.enabled) ...[
          GroupHead(t('What')),
          RowGroup([
            if (albums.isNotEmpty) Row2(icon: LucideIcons.images, title: t('Photo albums'), subtitle: _chosenText(), onTap: _albums),
            Row2(
              icon: LucideIcons.film,
              title: t('Include videos'),
              trailing: Switch(value: rules.videos, onChanged: (v) => _setRules(MediaRules(photosOnData: rules.photosOnData, videos: v, videosOnData: rules.videosOnData))),
            ),
            if (albums.isNotEmpty)
              Row2(
                icon: LucideIcons.bookImage,
                title: t('Make them albums on KeptBox too'),
                subtitle: t('Each album chosen here becomes an album of the same name.'),
                trailing: Switch(
                  key: const ValueKey('as-albums'),
                  value: asAlbums,
                  onChanged: (v) async {
                    setState(() => asAlbums = _Last.asAlbums = v);
                    await (await SharedPreferences.getInstance()).setBool(albumsAsAlbumsKey, v);
                  },
                ),
              ),
            if (albums.isNotEmpty && asAlbums)
              Row2(
                icon: LucideIcons.album,
                title: t('Create empty albums too'),
                trailing: Switch(
                  key: const ValueKey('empty-albums'),
                  value: emptyAlbums,
                  onChanged: (v) async {
                    setState(() => emptyAlbums = _Last.emptyAlbums = v);
                    await (await SharedPreferences.getInstance()).setBool(emptyAlbumsKey, v);
                  },
                ),
              ),
          ]),
          GroupHead(t('When')),
          RowGroup([
            Row2(icon: LucideIcons.clock, title: cameraTiming == null ? t('Soon after you take them') : _timingText(cameraTiming!), onTap: _cameraWhen),
            Row2(
              icon: LucideIcons.batteryCharging,
              title: t('Only while charging'),
              subtitle: t('Back up now always works.'),
              trailing: Switch(
                value: charging,
                onChanged: (v) async {
                  setState(() => charging = _Last.charging = v);
                  await (await SharedPreferences.getInstance()).setBool(chargingKey, v);
                  await scheduleBackup();
                },
              ),
            ),
          ]),
          GroupHead(t('Connection')),
          RowGroup([
            Row2(
              icon: LucideIcons.signal,
              title: t('Also on mobile data'),
              subtitle: t('Off: they wait for Wi-Fi.'),
              trailing: Switch(
                key: const ValueKey('photos-on-data'),
                value: rules.photosOnData,
                // Off is off for the videos too: their switch goes away with it.
                onChanged: (v) => _setRules(MediaRules(photosOnData: v, videos: rules.videos, videosOnData: v && rules.videosOnData)),
              ),
            ),
            // Also there when only the videos go over mobile data, as could be chosen before: never unseen.
            if (rules.videos && (rules.photosOnData || rules.videosOnData))
              Row2(
                title: t('Videos on mobile data too'),
                subtitle: t('Videos are large. Off: they wait for Wi-Fi.'),
                trailing: Switch(
                  key: const ValueKey('videos-on-data'),
                  value: rules.videosOnData,
                  onChanged: (v) => _setRules(MediaRules(photosOnData: rules.photosOnData, videos: rules.videos, videosOnData: v)),
                ),
              ),
          ]),
        ],
      ]);

  // Everything about one folder, in the order of the photos' page.
  void _folder(String uri, String name) => _page(name, (c) {
        final f = folders.where((x) => x.uri == uri).firstOrNull;
        if (f == null) return const [];
        Future<void> save(WatchedFolder next) async {
          final list = await updateFolder(next);
          if (mounted) setState(() => folders = _Last.folders = list);
        }

        final skipped = [if (!f.hidden) t('Hidden files'), ...f.skip.map((e) => '.$e')];
        return [
          RowGroup([
            Row2(
              icon: LucideIcons.cloudUpload,
              title: t('Back up this folder'),
              subtitle: f.paused ? t('What was sent stays on your server.') : _folderState(f),
              trailing: Switch(
                key: const ValueKey('folder-on'),
                value: !f.paused,
                onChanged: (v) async {
                  await save(f.copyWith(paused: !v));
                  await scheduleBackup();
                  await monitor.refresh();
                },
              ),
            ),
          ]),
          if (!f.paused) ...[
            GroupHead(t('What')),
            RowGroup([
              Row2(icon: LucideIcons.fileX, title: t('Excluded'), subtitle: skipped.isEmpty ? t('Nothing') : skipped.join(', '), onTap: () => _leftOut(f, save)),
            ]),
            GroupHead(t('Where to')),
            RowGroup([
              Row2(
                icon: f.toVault ? LucideIcons.lock : LucideIcons.folderInput,
                title: f.toVault ? '${t('Vault')} / ${f.place}' : placeText(f.place),
                onTap: () async {
                  final to = await _placeFor(f.toVault, f.place, folder: f.name);
                  if (to != null) await save(f.copyWith(dest: to));
                },
              ),
              Row2(
                icon: LucideIcons.shieldCheck,
                title: t('Into the vault'),
                subtitle: f.toVault ? (canDrop ? t('Also while it is locked') : t('Only while it is open')) : null,
                trailing: Switch(
                  value: f.toVault,
                  onChanged: (v) async {
                    await save(f.copyWith(toVault: v));
                    await _load();
                  },
                ),
              ),
              // Led there, rather than told where to look: a key of the vault can only be given while it is open.
              if (f.toVault && !canDrop)
                Row2(
                  icon: LucideIcons.smartphone,
                  title: t('Allow this phone, to back up while it is locked'),
                  onTap: () async {
                    await openVault(c, widget.app, showPhones: true);
                    await _load();
                  },
                ),
              if (!f.toVault)
                Row2(
                  icon: LucideIcons.history,
                  title: t('Older copies to keep'),
                  subtitle: _versionsText(f.keepVersions),
                  onTap: () => _versions(f, (keep) => save(f.copyWith(keepVersions: keep))),
                ),
            ]),
            GroupHead(t('When')),
            RowGroup([
              Row2(icon: LucideIcons.clock, title: _timingText(f.timing), onTap: () => _whenPanel(f.name, f.timing, (next) async {
                    final now = folders.where((x) => x.uri == uri).firstOrNull;
                    if (now != null && next != null) await save(now.copyWith(timing: next));
                  })),
              Row2(
                icon: LucideIcons.batteryCharging,
                title: t('Only while charging'),
                subtitle: t('At its time without a charger, it waits for one.'),
                trailing: Switch(
                  value: f.chargerOnly,
                  onChanged: (v) async {
                    await save(f.copyWith(chargerOnly: v));
                    await scheduleBackup();
                  },
                ),
              ),
            ]),
            GroupHead(t('Connection')),
            RowGroup([
              Row2(
                icon: LucideIcons.signal,
                title: t('Also on mobile data'),
                subtitle: t('Off: this folder waits for Wi-Fi.'),
                trailing: Switch(key: const ValueKey('folder-on-data'), value: !f.wifiOnly, onChanged: (v) => save(f.copyWith(wifiOnly: !v))),
              ),
            ]),
            // This folder alone, now, whatever its time (K1701): a long button below, where the thumb is (K1778).
            // One kept in a vault that must be open goes when it is opened, not from here.
            if (!f.toVault || canDrop)
              Padding(
                padding: const EdgeInsets.only(top: 22),
                child: FilledButton.icon(
                  key: const ValueKey('folder-now'),
                  style: FilledButton.styleFrom(minimumSize: const Size.fromHeight(50)),
                  onPressed: () => _runFolder(f),
                  icon: const Icon(LucideIcons.refreshCw, size: 18),
                  label: Text(t('Back up now')),
                ),
              ),
          ],
          const SizedBox(height: 14),
          RowGroup([
            Row2(
              icon: LucideIcons.trash2,
              title: t('Remove from backup'),
              color: c.kb.danger,
              chevron: false,
              onTap: () async {
                if (await _removeFolder(f) && c.mounted) Navigator.pop(c);
              },
            ),
          ]),
        ];
      });

  // Hidden files, and endings of names that stay on the phone.
  Future<void> _leftOut(WatchedFolder start, Future<void> Function(WatchedFolder) save) async {
    final current = ValueNotifier(start);
    await showPanel(context, (c) => ValueListenableBuilder(
        valueListenable: current,
        builder: (c, f, _) {
          Future<void> change(WatchedFolder next) async {
            current.value = next;
            await save(next);
          }

          return SingleChildScrollView( // showPanel keeps it above the keyboard (K803)
            child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.start, children: [
              Padding(padding: const EdgeInsets.fromLTRB(22, 2, 22, 6), child: Text(t('Excluded'), style: c.type.titleMedium)),
              Row2(
                icon: LucideIcons.eyeOff,
                title: t('Hidden files'),
                subtitle: t('Names starting with a dot. Mostly what apps keep for themselves.'),
                trailing: Switch(value: !f.hidden, onChanged: (v) => change(f.copyWith(hidden: !v))),
              ),
              Padding(
                padding: const EdgeInsets.fromLTRB(22, 8, 22, 4),
                child: TypePills(types: f.skip, onChanged: (types) => change(f.copyWith(skip: types))),
              ),
              const SizedBox(height: 16),
            ]),
          );
        }));
  }

  // What is rarely changed: how many at once and the service that starts at once. Logs are under Settings → Advanced (K702).
  void _more() => Navigator.of(context).push(MaterialPageRoute(
        builder: (_) => StatefulBuilder(
          builder: (c, set) => Scaffold(
            appBar: AppBar(leading: IconButton(tooltip: t('Back'), icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.pop(c)), titleSpacing: 0, title: Text(t('Speed and notifications'))),
            body: ListView(padding: EdgeInsets.fromLTRB(Gap.screen, 6, Gap.screen, navRoom(context) + 20), children: [
              RowGroup([
                Row2(
                  icon: LucideIcons.zap,
                  title: t('Back up at once'),
                  subtitle: t('Starts as soon as there is a new photo, a charger or Wi-Fi. Where the phone needs it, a quiet line stays in the notifications for it.'),
                  trailing: Switch(
                    value: instant,
                    onChanged: (v) async {
                      set(() {});
                      setState(() => instant = v);
                      await (await SharedPreferences.getInstance()).setBool(instantKey, v);
                      await scheduleBackup();
                      set(() {});
                    },
                  ),
                ),
                Row2(
                  icon: LucideIcons.layers,
                  title: t('Simultaneous uploads'),
                  subtitle: t('More is faster for many small photos; fewer is gentler on a weak connection.'),
                  trailing: Row(mainAxisSize: MainAxisSize.min, children: [
                    IconButton(tooltip: t('Fewer'), icon: const Icon(LucideIcons.minus, size: 18), onPressed: width <= 1 ? null : () async {
                      await _setWidth(width - 1);
                      set(() {});
                    }),
                    SizedBox(width: 18, child: Text('$width', textAlign: TextAlign.center, style: c.type.titleMedium)),
                    IconButton(tooltip: t('More'), icon: const Icon(LucideIcons.plus, size: 18), onPressed: width >= maxUploadWidth ? null : () async {
                      await _setWidth(width + 1);
                      set(() {});
                    }),
                  ]),
                ),
              ]),
              const SizedBox(height: 14),
              RowGroup([
                Row2(
                  icon: LucideIcons.thermometer,
                  title: t('Pause when the phone is hot'),
                  subtitle: t('Off: it stops only when the phone is far too hot.'),
                  trailing: FutureBuilder<SharedPreferences>(
                    future: SharedPreferences.getInstance(),
                    builder: (_, p) => Switch(
                      value: p.data?.getBool(pauseHotKey) ?? false,
                      onChanged: (v) async {
                        await (await SharedPreferences.getInstance()).setBool(pauseHotKey, v);
                        set(() {});
                      },
                    ),
                  ),
                ),
                if (!onIOS) Row2( // an iPhone shows none
                  icon: LucideIcons.bellRing,
                  title: t('Progress in notifications'),
                  subtitle: t('How far a backup or a transfer is, about every second. Some phones flash their light with each change: then turn it off, and only what is done or needs a look is said.'),
                  trailing: FutureBuilder<bool>(
                    future: Notify.progressWanted(),
                    builder: (_, on) => Switch(
                      value: on.data ?? true,
                      onChanged: (v) async {
                        await Notify.setProgressWanted(v);
                        set(() {});
                      },
                    ),
                  ),
                ),
                Row2(
                  icon: LucideIcons.calendarCheck,
                  title: t('Weekly summary'),
                  subtitle: t('Once a week: what was backed up, and what was not.'),
                  trailing: FutureBuilder<bool>(
                    future: BackupWeek.wanted(),
                    builder: (_, on) => Switch(
                      key: const ValueKey('week'),
                      value: on.data ?? true,
                      onChanged: (v) async {
                        await BackupWeek.setWanted(v);
                        set(() {});
                      },
                    ),
                  ),
                ),
              ]),
            ]),
          ),
        ),
      ));

  String _versionsText(int keep) => switch (keep) {
        WatchedFolder.serverKeeps => t('The server decides'),
        0 => t('None'),
        1 => t('The last one'),
        _ => t('The last {n}', {'n': keep}),
      };

  // A file with the same name every day replaces yesterday's, which stays as an older copy.
  void _versions(WatchedFolder f, void Function(int) chosen) => showPanel(context, (c) => SingleChildScrollView(
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.start, children: [
          Padding(padding: const EdgeInsets.fromLTRB(22, 2, 22, 4), child: Text(t('Older copies to keep'), style: c.type.titleMedium)),
          Padding(padding: const EdgeInsets.fromLTRB(22, 0, 22, 8), child: Text(t('A changed file replaces the one on your server, and what it replaced stays as an older copy, taking up space. A file backed up daily, like Signal\'s, adds up fast. Older copies you say no to are deleted for good.'), style: c.type.bodySmall)),
          for (final keep in const [WatchedFolder.serverKeeps, 0, 1, 3])
            choiceRow(c, _versionsText(keep), f.keepVersions == keep, () {
              Navigator.pop(c);
              chosen(keep);
            }),
          const SizedBox(height: 10),
        ]),
      ));

  Future<void> _addFolder() async {
    try {
      final picked = await Folders.pick();
      if (picked == null) return;
      final all = _chargingAll(); // as the rest goes
      var list = await addFolder(picked);
      if (all) list = await updateFolder(list.firstWhere((f) => f.uri == picked.uri).copyWith(chargerOnly: true));
      await scheduleBackup();
      if (!mounted) return;
      setState(() => folders = list);
      await monitor.refresh();
      final added = list.firstWhere((f) => f.uri == picked.uri);
      _folder(added.uri, added.name);
      await _askForBackground();
    } on PlatformException {
      if (mounted) say(context, t('Something went wrong'), kind: Notice.error);
    }
  }

  Future<bool> _removeFolder(WatchedFolder f) async {
    final sure = await askSure(context, title: t('Remove “{name}” from backup?', {'name': f.name}), body: t('What was sent stays on your server.'), confirm: t('Remove'), danger: true);
    if (!sure) return false;
    final list = await removeFolder(f);
    if (mounted) setState(() => folders = _Last.folders = list); // gone at once; Android is told after
    scheduleBackup().then((_) => monitor.refresh());
    return true;
  }

  // It may have moved or gone since it was sent: the server says.
  Future<Node?> _sentNode(SentFile f) async {
    try {
      final n = await widget.app.api.node(f.node!);
      if (n.trashedAt == null) return n;
    } on ApiError catch (e) {
      if (e.status != 404) {
        if (mounted) say(context, e.message, kind: Notice.error);
        return null;
      }
    }
    if (mounted) say(context, t('That file is not on your server any more.'), kind: Notice.warning);
    return null;
  }

  Future<void> _openSent(SentFile f) async {
    final n = await _sentNode(f);
    if (n != null && mounted) await openFile(context, widget.app.api, [n], n);
  }

  Future<void> _folderOfSent(SentFile f) async {
    final n = await _sentNode(f), parent = n?.parentId;
    if (parent == null) return;
    final folder = await widget.app.api.node(parent);
    if (!mounted) return;
    await Navigator.of(context).push(MaterialPageRoute(builder: (_) => FilesScreen(api: widget.app.api, folderId: parent, title: folder.parentId == null ? t('My files') : folder.name, app: widget.app, show: n!.id)));
  }

  // A folder's own Back up now (K1701): that folder alone, at once; what goes on stops and goes on after it.
  void _runFolder(WatchedFolder f) {
    final busy = monitor.running;
    monitor.run(widget.app.api, widget.app.me.rootId, folder: f.uri, phone: phone);
    say(context, busy ? t('“{name}” goes first; the rest goes on after it.', {'name': f.name}) : t('Backing up “{name}” now.', {'name': f.name}), kind: Notice.info);
  }

  void _run() {
    final busy = monitor.running;
    monitor.run(widget.app.api, widget.app.me.rootId, allFolders: true, phone: phone);
    // Said at once: the press is heard, what went on stops, and it starts again with what is chosen (K1601).
    if (busy) say(context, t('Starting again with what is chosen now.'), kind: Notice.info);
  }

  // New albums go now: "all backed up" would be untrue until the next photo.
  Future<void> _albums() async {
    final before = {...?chosen};
    await Navigator.of(context).push(MaterialPageRoute(
      builder: (_) => BackupAlbumsPage(
        monitor: monitor,
        state: _albumState,
        onCheck: () async {
          await askCheckAgain();
          monitor.run(widget.app.api, widget.app.me.rootId, photosNow: true, phone: phone);
        },
        albums: albums,
        chosen: chosen ?? albums.map((a) => a.id).toSet(),
        onChange: _choose,
        places: phone.albumDestinations,
        onPlace: (a) async {
          final to = await _placeFor(false, '');
          if (to == null) return;
          await phone.setAlbumDestination(a.id, to);
          if (mounted) say(context, t('What is not backed up yet goes there.'), kind: Notice.info);
        },
      ),
    ));
    if (monitor.enabled && !before.containsAll(chosen ?? const {})) monitor.run(widget.app.api, widget.app.me.rootId, photosNow: true, phone: phone);
  }

  Future<AlbumState> _albumState(Album a) async => albumState(a, sent: await phone.sent(), locked: (await LockedAssets.all()).keys.toSet(), rules: await loadRules());

  String _chosenText() {
    final ids = chosen;
    if (ids == null || ids.length == albums.length) return t('All folders');
    final names = albums.where((a) => ids.contains(a.id)).map((a) => a.name).toList();
    if (names.isEmpty) return t('No folder chosen');
    return names.length <= 2 ? names.join(', ') : t('{n} folders', {'n': names.length});
  }

  /// Whether everything that is backed up waits for a charger; with nothing yet, what was chosen last.
  bool _chargingAll() {
    final each = [if (monitor.enabled) charging, for (final f in folders) if (!f.paused) f.chargerOnly];
    return each.isEmpty ? charging : each.every((x) => x);
  }

  Widget _chargingRow() {
    final all = _chargingAll();
    final some = all ? const <String>[] : [if (monitor.enabled && charging) t('Photos and videos'), for (final f in folders) if (!f.paused && f.chargerOnly) f.name];
    return Row2(
      icon: LucideIcons.batteryCharging,
      title: t('Only while charging'),
      subtitle: some.isEmpty ? null : t('Now only for: {names}', {'names': some.join(', ')}),
      trailing: Switch(
        key: const ValueKey('charging-all'),
        value: all,
        onChanged: (v) async {
          await (await SharedPreferences.getInstance()).setBool(chargingKey, v);
          final list = await chargerForAll(v);
          if (mounted) {
            setState(() {
              charging = _Last.charging = v;
              folders = _Last.folders = list;
            });
          }
          await scheduleBackup();
        },
      ),
    );
  }

  Widget _ring(double? part) => SizedBox.square(dimension: 19, child: CircularProgressIndicator(strokeWidth: 2, value: part, color: context.kb.accent, backgroundColor: context.kb.raised));

  /// [says] is for a screen reader, and only what the card's line does not say already.
  Widget _mark(IconData icon, Color color, String? says) => Icon(icon, size: 21, color: color, semanticLabel: says);

  Widget _photosCard(LiveBackup? live) {
    final kb = context.kb, state = monitor.photoState, on = monitor.enabled;
    final nothing = monitor.noneChosen;
    final waits = on && !nothing && (state == null || state.open || state.left > 0 || state.failed > 0 || state.stopped != null);
    return SourceCard(
      key: const ValueKey('card-photos'),
      icon: LucideIcons.images,
      title: t('Photos and videos'),
      subtitle: !on
          ? t('Off')
          : nothing
              ? t('No album chosen, so nothing goes')
              : state == null
                  ? t('Not backed up yet')
                  : waits
                      ? t('Not finished yet')
                      : albums.isEmpty
                          ? t('Last backup {when}', {'when': timeAgo(state.at)})
                          : _chosenText(),
      mark: live != null && !live.inFolders
          ? _ring(live.looking ? live.lookedPart : live.fraction)
          : !on
              ? _mark(LucideIcons.cloudOff, kb.faint, null)
              : nothing || waits
                  ? _mark(LucideIcons.clock, kb.warning, t('Not finished yet'))
                  : _mark(LucideIcons.circleCheck, kb.success, t('Last backup {when}', {'when': timeAgo(state!.at)})),
      facts: [
        if (on) ...[
          (LucideIcons.clock, cameraTiming == null ? t('At once') : _timingText(cameraTiming!)),
          if (charging) (LucideIcons.batteryCharging, t('While charging')),
          _photosOnData ? (LucideIcons.signal, t('Wi-Fi and mobile data')) : (LucideIcons.wifi, t('Wi-Fi only')),
        ],
      ],
      onTap: _photos,
    );
  }

  Widget _folderCard(WatchedFolder f, LiveBackup? live) {
    final kb = context.kb, says = _folderState(f), done = f.lastRun != null && !f.unfinished;
    final whenOpen = f.toVault && !canDrop;
    final place = phonePlace(f.uri);
    final line = f.paused || !done || place == null || place == f.name ? says : place; // not its name twice
    return SourceCard(
      key: ValueKey('card-${f.uri}'),
      icon: LucideIcons.folder,
      title: f.name,
      subtitle: line,
      mark: live != null && live.inFolders && live.where == f.name
          ? _ring(live.looking ? live.lookedPart : live.fraction)
          : f.paused
              ? _mark(LucideIcons.cloudOff, kb.faint, null)
              : done
                  ? _mark(LucideIcons.circleCheck, kb.success, line == says ? null : says)
                  : _mark(LucideIcons.clock, kb.warning, null),
      facts: [
        if (!f.paused) ...[
          (LucideIcons.clock, whenOpen ? t('When the vault is open') : _timingText(f.timing)),
          if (f.chargerOnly) (LucideIcons.batteryCharging, t('While charging')),
          f.wifiOnly ? (LucideIcons.wifi, t('Wi-Fi only')) : (LucideIcons.signal, t('Wi-Fi and mobile data')),
          if (f.toVault) (LucideIcons.lock, t('Vault')),
        ],
      ],
      onTap: () => _folder(f.uri, f.name),
    );
  }

  /// What went last, at the foot of the page: seen on coming here, with nothing to open first.
  List<Widget> _sent() => [
        GroupHead(t('Recently sent')),
        Panel(
          key: const ValueKey('recently-sent'),
          padding: const EdgeInsets.symmetric(vertical: 6),
          child: Column(children: [
            // What went into the vault one after another is one row, how many: no names (review F6).
            for (final (f, n) in groupVaultSent(monitor.recent).take(12))
              SentRow(
                key: ValueKey('${f.name}${f.at}'),
                api: widget.app.api,
                file: f,
                count: n,
                // Into the vault: it opens the vault (asking to unlock) at the file's folder.
                onOpen: f.vault != null ? () => openVault(context, widget.app, at: f.vault) : () => _openSent(f),
                onFolder: () => _folderOfSent(f),
              ),
          ]),
        ),
      ];

  // As the owner chose it from four drawings (2026-12-13): each thing that is backed up is a card that says how
  // it goes and opens its own page; what holds for all of them is below, once.
  @override
  Widget build(BuildContext context) => Scaffold(
        appBar: AppBar(leading: IconButton(tooltip: t('Back'), icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.pop(context)), titleSpacing: 0, title: Text(t('Backup'))),
        body: ListenableBuilder(
          listenable: monitor,
          builder: (_, _) {
            final live = monitor.live, last = monitor.last;
            // The first time only: the phone's own settings, a moment away, before anything is drawn.
            if (!_Last.ready) return const SizedBox();
            final warnings = [
              if (onIOS && monitor.active)
                refreshOn
                    ? Row2(key: const ValueKey('ios-background'), icon: LucideIcons.info, title: t('iOS decides when backups run in the background'), onTap: _explainIos)
                    : Row2(key: const ValueKey('ios-background'), icon: LucideIcons.batteryWarning, title: t('Background App Refresh is off for KeptBox'), color: context.kb.warning, onTap: _explainIos),
              if (!free && monitor.active && !onIOS) Row2(icon: LucideIcons.batteryWarning, title: t('Android may stop backups'), color: context.kb.warning, onTap: _explainBackground),
              if (!exact && !onIOS && (cameraTiming != null || folders.isNotEmpty))
                Row2(
                  icon: LucideIcons.alarmClock,
                  color: context.kb.warning,
                  title: t('Allow exact times'),
                  subtitle: t('Without this a set time can come some minutes late.'),
                  onTap: () async {
                    await Folders.askExactAlarms();
                    await Future<void>.delayed(const Duration(seconds: 1));
                    await _load();
                    await scheduleBackup();
                  },
                ),
            ];
            return ListView(padding: EdgeInsets.fromLTRB(Gap.screen, 6, Gap.screen, navRoom(context) + 20), children: [
              // Also while it looks for what is new: the person pressed, and should see it doing something.
              if (live == null || live.looking) BackupLine(always: true, trouble: true, monitor: monitor, onTap: () {}),
              if (live != null && !live.looking)
                // Everything on its way is one tap from its progress.
                Panel(
                  onTap: () => TransfersScreen.open(Navigator.of(context, rootNavigator: true)),
                  child: Semantics(label: t('Jobs'), child: BackupRunPanel(live: live)),
                ),
              if (live != null) ...[
                const SizedBox(height: 10),
                OutlinedButton.icon(onPressed: monitor.stopping ? _run : monitor.pause, icon: Icon(monitor.stopping ? LucideIcons.refreshCw : LucideIcons.pause, size: 18), label: Text(monitor.stopping ? t('Back up now') : t('Stop'))),
              ],
              if (warnings.isNotEmpty) ...[const SizedBox(height: 10), RowGroup(warnings)],
              GroupHead(t('What is backed up')),
              _photosCard(live),
              for (final f in folders) ...[const SizedBox(height: 10), _folderCard(f, live)],
              const SizedBox(height: 10),
              DashedButton(icon: LucideIcons.plus, label: t('Add a folder'), onTap: _addFolder),
              if (monitor.active && live == null) ...[
                const SizedBox(height: 12),
                FilledButton.icon(
                  key: const ValueKey('all-now'),
                  style: FilledButton.styleFrom(minimumSize: const Size.fromHeight(50)),
                  onPressed: _run,
                  icon: const Icon(LucideIcons.refreshCw, size: 18),
                  label: Text(t('Back up everything now')),
                ),
                const SizedBox(height: 8),
                OutlinedButton.icon(
                  key: const ValueKey('night'),
                  style: OutlinedButton.styleFrom(minimumSize: const Size.fromHeight(48)),
                  onPressed: () => Navigator.of(context, rootNavigator: true).push(NightBackupScreen.route(widget.app)),
                  icon: const Icon(LucideIcons.moon, size: 18),
                  label: Text(t('Night backup')),
                ),
                if (last != null)
                  Padding(
                    padding: const EdgeInsets.only(top: 10),
                    child: Text([t('Last backup {when}', {'when': timeAgo(last.$1)}), if (last.$2.already > 0) t('{n} were on the server already and were not sent again', {'n': '${last.$2.already}'})].join('\n'), textAlign: TextAlign.center, style: context.type.bodySmall),
                  ),
              ],
              GroupHead(t('For all of them')),
              RowGroup([
                _dataRow(),
                _chargingRow(),
                // What is rarely changed, one tap further: the page stays short.
                Row2(icon: LucideIcons.slidersHorizontal, title: t('Speed and notifications'), onTap: _more),
              ]),
              if (monitor.recent.isNotEmpty) ..._sent(),
            ]);
          },
        ),
      );
}

/// One of several to choose from, in a panel.
Widget choiceRow(BuildContext c, String label, bool on, VoidCallback tap) => Tap(
      onTap: tap,
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 22, vertical: 12),
        child: Row(children: [
          Icon(on ? LucideIcons.circleCheck : LucideIcons.circle, size: 21, color: on ? c.kb.accent : c.kb.faint),
          const SizedBox(width: 14),
          Expanded(child: Text(label, style: c.type.bodyLarge)),
        ]),
      ),
    );

String limitText(int bytes) => formatSize(bytes).replaceFirst('.0 ', ' '); // 1 GB, as people say it

/// How much mobile data backups may use in a month: the usual amounts, and a field for any other. The field is
/// in the panel itself: behind a row of its own, at the very end, it was not found.
class _LimitPanel extends StatefulWidget {
  const _LimitPanel({required this.now, required this.choose});
  final int? now;
  final Future<void> Function(int?) choose;
  @override
  State<_LimitPanel> createState() => _LimitPanelState();
}

class _LimitPanelState extends State<_LimitPanel> {
  static const _mb = 1 << 20, _gb = 1 << 30, _usual = [100 * _mb, 500 * _mb, _gb, 5 * _gb];
  late final bool own = widget.now != null && !_usual.contains(widget.now);
  late int unit = own && widget.now! % _gb != 0 ? _mb : _gb;
  late final field = TextEditingController(text: own ? '${widget.now! ~/ unit}' : '');

  @override
  void dispose() {
    field.dispose();
    super.dispose();
  }

  /// What is typed, in bytes: 1.5 and 1,5 alike. From 1 MB to 1 TB.
  int? get _typed {
    final n = double.tryParse(field.text.trim().replaceFirst(',', '.'));
    final bytes = n == null ? null : (n * unit).round();
    return bytes == null || bytes < _mb || bytes > 1024 * _gb ? null : bytes;
  }

  Widget _option(String title, int? bytes) => choiceRow(context, title, widget.now == bytes, () => widget.choose(bytes));

  @override
  Widget build(BuildContext context) {
    void save() {
      final bytes = _typed; // as the field is now, not as it was when this was drawn
      if (bytes != null) widget.choose(bytes);
    }
    return SingleChildScrollView(
      child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.start, children: [
        Padding(padding: const EdgeInsets.fromLTRB(22, 2, 22, 4), child: Text(t('Mobile data limit'), style: context.type.titleMedium)),
        Padding(padding: const EdgeInsets.fromLTRB(22, 0, 22, 8), child: Text(t('How much backups may send over mobile data in a month, photos and folders together. A file that would go over it is not started, and waits for Wi-Fi.'), style: context.type.bodySmall)),
        _option(t('No limit'), null),
        for (final n in _usual) _option(limitText(n), n),
        Padding(padding: const EdgeInsets.fromLTRB(22, 10, 22, 0), child: Text(t('Other amount'), style: context.type.labelLarge?.copyWith(color: own ? context.kb.accent : context.kb.muted))),
        Padding(
          padding: const EdgeInsets.fromLTRB(22, 6, 22, 10),
          child: Row(crossAxisAlignment: CrossAxisAlignment.center, children: [
            Expanded(
              child: TextField(
                key: const ValueKey('limit-field'),
                controller: field,
                keyboardType: const TextInputType.numberWithOptions(decimal: true),
                textInputAction: TextInputAction.done,
                onChanged: (_) => setState(() {}),
                onSubmitted: (_) => save(),
                // With the keyboard up, the button beside it is in sight too.
                scrollPadding: const EdgeInsets.all(40),
                decoration: const InputDecoration(isDense: true),
              ),
            ),
            const SizedBox(width: 10),
            SegmentedButton<int>(
              showSelectedIcon: false,
              style: const ButtonStyle(visualDensity: VisualDensity.compact),
              segments: const [ButtonSegment(value: _mb, label: Text('MB')), ButtonSegment(value: _gb, label: Text('GB'))],
              selected: {unit},
              onSelectionChanged: (s) => setState(() => unit = s.single),
            ),
            const SizedBox(width: 10),
            FilledButton(key: const ValueKey('limit-save'), onPressed: _typed == null ? null : save, child: Text(t('Save'))),
          ]),
        ),
      ]),
    );
  }
}

/// One thing that is backed up: its name, whether it is through, and when and over what it goes.
class SourceCard extends StatelessWidget {
  const SourceCard({super.key, required this.icon, required this.title, required this.subtitle, required this.mark, required this.facts, required this.onTap});
  final IconData icon;
  final String title, subtitle;
  final Widget mark;
  final List<(IconData, String)> facts;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final kb = context.kb;
    return Panel(
      padding: const EdgeInsets.all(16),
      radius: 16,
      onTap: onTap,
      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
        Row(children: [
          Container(
            width: 42,
            height: 42,
            alignment: Alignment.center,
            decoration: BoxDecoration(color: facts.isEmpty ? kb.raised : kb.accentSoft, borderRadius: BorderRadius.circular(12)),
            child: Icon(icon, size: 21, color: facts.isEmpty ? kb.faint : kb.accent),
          ),
          const SizedBox(width: 13),
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
              Text(title, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.titleMedium),
              const SizedBox(height: 2),
              Text(subtitle, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodySmall),
            ]),
          ),
          const SizedBox(width: 12),
          mark,
        ]),
        if (facts.isNotEmpty) ...[
          const SizedBox(height: 14),
          Wrap(spacing: 8, runSpacing: 8, children: [
            for (final (icon, says) in facts)
              Container(
                padding: const EdgeInsets.symmetric(horizontal: 11, vertical: 6),
                decoration: BoxDecoration(color: kb.raised, borderRadius: BorderRadius.circular(15)),
                child: Row(mainAxisSize: MainAxisSize.min, children: [
                  Icon(icon, size: 14, color: kb.muted),
                  const SizedBox(width: 6),
                  Flexible(child: Text(says, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.labelMedium?.copyWith(color: kb.muted))),
                ]),
              ),
          ]),
        ],
      ]),
    );
  }
}

/// A picture says which photo it was faster than a name does. The list shows what arrived, so
/// only what did not gets a mark.
/// Choices as pills on one line that slides sideways, the [chosen] one brought into sight when it shows.
class PillLine extends StatefulWidget {
  const PillLine({super.key, required this.children, this.chosen = -1});
  final List<Widget> children;
  final int chosen;
  @override
  State<PillLine> createState() => _PillLineState();
}

class _PillLineState extends State<PillLine> {
  late List<GlobalKey> keys = [for (final _ in widget.children) GlobalKey()];
  final scroll = ScrollController();

  @override
  void initState() {
    super.initState();
    // Only this line moves; Scrollable.ensureVisible would slide the sheet as well.
    WidgetsBinding.instance.addPostFrameCallback((_) {
      final at = widget.chosen;
      final box = at >= 0 && at < keys.length ? keys[at].currentContext?.findRenderObject() as RenderBox? : null;
      final line = context.findRenderObject() as RenderBox?;
      if (!mounted || box == null || line == null || !scroll.hasClients) return;
      final seen = box.localToGlobal(Offset.zero, ancestor: line).dx, x = seen + scroll.offset;
      if (seen >= 0 && seen + box.size.width <= line.size.width) return; // in sight already: left as it is
      scroll.jumpTo((x + box.size.width / 2 - line.size.width / 2).clamp(0, scroll.position.maxScrollExtent));
    });
  }

  @override
  void dispose() {
    scroll.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    if (keys.length != widget.children.length) keys = [for (final _ in widget.children) GlobalKey()];
    return SingleChildScrollView(
      controller: scroll,
      scrollDirection: Axis.horizontal,
      padding: const EdgeInsets.fromLTRB(22, 4, 22, 8),
      child: Row(spacing: 8, children: [for (final (i, w) in widget.children.indexed) KeyedSubtree(key: keys[i], child: w)]),
    );
  }
}

class SentRow extends StatefulWidget {
  const SentRow({super.key, required this.file, required this.onOpen, required this.onFolder, this.api, this.count = 1});
  final SentFile file;
  final int count; // files into the vault, one after another, shown as one row
  final Api? api; // for the picture of what no longer has one on the phone
  final VoidCallback onOpen, onFolder;
  @override
  State<SentRow> createState() => _SentRowState();
}

class _SentRowState extends State<SentRow> {
  late final picture = widget.file.id == null ? Future<Uint8List?>.value() : phoneThumbnail(widget.file.id!);

  @override
  Widget build(BuildContext context) {
    final f = widget.file, when = timeAgo(DateTime.fromMillisecondsSinceEpoch(f.at));
    // Sent before the app remembered where to: only the name is left of those. One sent into the vault
    // opens the vault instead.
    final there = !f.failed && f.node != null, sealed = !f.failed && f.vault != null, forVault = f.failed && f.vault != null;
    final row = Padding(
      padding: EdgeInsets.fromLTRB(12, there ? 2 : 6, there ? 2 : 12, there ? 2 : 6),
      child: Row(children: [
        ClipRRect(
          borderRadius: BorderRadius.circular(8),
          child: SizedBox.square(
            dimension: 44,
            // Into the vault: the lock, not what it was, here outside the vault.
            child: sealed
                ? ColoredBox(color: context.kb.accent.withValues(alpha: .12), child: Icon(LucideIcons.lock, size: 20, color: context.kb.ink, semanticLabel: t('In the vault')))
                : FutureBuilder(
                    future: picture,
                    builder: (_, shot) => shot.data != null
                        ? Image.memory(shot.data!, fit: BoxFit.cover, gaplessPlayback: true)
                        : (f.node != null && widget.api != null)
                            ? Preview(api: widget.api!, node: Node(f.node!, f.name, false, f.size, null, 0, f.at))
                            : Glyph(kindOfName(f.name), size: 44),
                  ),
          ),
        ),
        const SizedBox(width: 12),
        Expanded(
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
            // Its name only in the vault: the phone remembers it, but does not show it here.
            sealed
                ? Text(widget.count > 1 ? t('{n} files sent to the vault', {'n': widget.count}) : t('A file sent to the vault'), style: context.type.bodyMedium)
                : forVault
                    ? Text(widget.count > 1 ? t('{n} files for the vault', {'n': widget.count}) : t('A file for the vault'), style: context.type.bodyMedium)
                    : FileName(f.name, style: context.type.bodyMedium),
            Text(f.failed ? '${t('Could not be sent')} · $when' : '${widget.count > 1 ? '' : '${formatSize(f.size)} · '}$when', style: context.type.bodySmall),
          ]),
        ),
        if (f.failed) Padding(padding: const EdgeInsets.only(left: 8), child: Icon(LucideIcons.triangleAlert, size: 18, color: context.kb.warning)),
        if (there) IconButton(tooltip: t('Show in folder'), icon: Icon(LucideIcons.folderOpen, size: 19, color: context.kb.faint), onPressed: widget.onFolder),
      ]),
    );
    return there || sealed ? Tap(onTap: widget.onOpen, child: row) : row;
  }
}

/// The list of what was sent, with what went into the vault one after another (sent, or failed) as one
/// entry and how many: the newest of them stands for the rest.
List<(SentFile, int)> groupVaultSent(List<SentFile> recent) {
  final out = <(SentFile, int)>[];
  for (final f in recent) {
    final last = out.isEmpty ? null : out.last.$1;
    if (f.vault != null && last != null && last.vault != null && last.failed == f.failed) {
      out[out.length - 1] = (last, out.last.$2 + 1);
    } else {
      out.add((f, 1));
    }
  }
  return out;
}

/// A length of time in few characters, for a figure among others.
/// File types as pills: what is typed becomes one at a comma or Enter, with or without the dot, and
/// each is shown with one and goes with its cross.
class TypePills extends StatefulWidget {
  const TypePills({super.key, required this.types, required this.onChanged});
  final List<String> types;
  final void Function(List<String>) onChanged;
  @override
  State<TypePills> createState() => _TypePillsState();
}

class _TypePillsState extends State<TypePills> {
  late var types = [...widget.types];
  final field = TextEditingController();

  @override
  void dispose() {
    field.dispose();
    super.dispose();
  }

  void _add(String typed) {
    final more = WatchedFolder.endings(typed).where((e) => !types.contains(e)).toList();
    field.clear();
    if (more.isEmpty) return;
    setState(() => types = [...types, ...more]);
    widget.onChanged(types);
  }

  void _remove(String e) {
    setState(() => types = types.where((x) => x != e).toList());
    widget.onChanged(types);
  }

  @override
  Widget build(BuildContext context) => Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
        if (types.isNotEmpty)
          Padding(
            padding: const EdgeInsets.only(bottom: 8),
            child: Wrap(spacing: 8, runSpacing: 8, children: [
              for (final e in types) InputChip(label: Text('.$e'), onDeleted: () => _remove(e), deleteButtonTooltipMessage: t('Remove'), visualDensity: VisualDensity.compact),
            ]),
          ),
        TextField(
          controller: field,
          decoration: InputDecoration(labelText: t('File types'), hintText: 'tmp, log', helperText: t('Separated by commas. Stays on the phone.')),
          onChanged: (text) {
            if (text.contains(',') || text.contains(';')) _add(text);
          },
          onSubmitted: _add,
        ),
      ]);
}

/// How long, in few characters and in the person's language ("12 dk" in Turkish).
String shortTime(Duration d) => d.inHours >= 1
    ? t('{h} h {m} min', {'h': d.inHours, 'm': d.inMinutes % 60})
    : d.inMinutes >= 1
        ? t('{n} min', {'n': d.inMinutes})
        : t('< 1 min'); // short: it is a large figure in a third of the width, and was cut (K1709)

/// The top of the backup page while it runs, as it was (the owner, 2026-11-12): how many sent and left,
/// and how long, above; below, each file on its way with its own speed, or its size before it has one.
/// No total speed.
class BackupRunPanel extends StatelessWidget {
  const BackupRunPanel({super.key, required this.live});
  final LiveBackup live;

  @override
  Widget build(BuildContext context) {
    final big = context.type.headlineSmall?.copyWith(fontWeight: FontWeight.w600, fontFeatures: const [FontFeature.tabularFigures()]);
    final label = context.type.bodySmall?.copyWith(color: context.kb.muted);
    Widget figure(String value, String what) => Expanded(
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
            Text(value, maxLines: 1, overflow: TextOverflow.fade, softWrap: false, style: big),
            const SizedBox(height: 2),
            Text(what, maxLines: 1, overflow: TextOverflow.ellipsis, style: label),
          ]),
        );
    final percent = (live.fraction * 100).floor();
    final what = live.files.length > 1 ? t('{n} files at once', {'n': live.files.length}) : (live.files.isNotEmpty ? live.files.first.name : live.name ?? '');
    // How much of how much (K1702): with thousands of files of every size the count alone said little.
    final size = live.bytesTotal > 0 ? '${formatSize(live.bytesThrough)} / ${formatSize(live.bytesTotal)}' : t('{n} sent', {'n': formatSize(live.bytes)});
    // As the owner drew it (2026-11-13): no bar; sent, left and time left, large and evenly spread;
    // below, how far in percent with what is on its way, and the speed.
    return Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
      Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
        figure(formatCount(live.done), t('Sent')),
        figure(formatCount(max(0, live.total - live.done)), t('Left')),
        figure(live.left == null ? '–' : shortTime(live.left!), t('Time left')),
      ]),
      const SizedBox(height: 14),
      // What is on its way on the left; the run's percent beside the speed on the right, so that it does
      // not read as the file in hand's (K705).
      Row(children: [
        Expanded(child: Text(size, key: const ValueKey('run-size'), maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodyMedium?.copyWith(fontFeatures: const [FontFeature.tabularFigures()]))),
        const SizedBox(width: 12),
        Text(
          [t('{n}%', {'n': percent}), if (live.speed > 0) '${formatSize(live.speed.round())}/s'].join(' · '),
          maxLines: 1,
          style: context.type.bodyMedium?.copyWith(color: context.kb.muted, fontFeatures: const [FontFeature.tabularFigures()]),
        ),
        Icon(LucideIcons.chevronRight, size: 18, color: context.kb.faint),
      ]),
      const SizedBox(height: 4),
      Text(live.away ? waitText(const Wait(Why.server)) : what, maxLines: live.away ? 2 : 1, overflow: TextOverflow.ellipsis, style: context.type.bodySmall?.copyWith(color: live.away ? context.kb.warning : context.kb.muted)),
    ]);
  }
}

/// Albums are recognised by their pictures, not by their names.
/// The phone's albums: which are backed up, where each goes, and how far each is.
class BackupAlbumsPage extends StatefulWidget {
  const BackupAlbumsPage({super.key, required this.monitor, required this.state, required this.onCheck, required this.albums, required this.chosen, required this.onChange, required this.places, required this.onPlace});
  final List<Album> albums;
  final Set<String> chosen;
  final Future<void> Function(Set<String>) onChange;
  final Future<Map<String, String>> Function() places;
  final Future<void> Function(Album) onPlace; // asks where an album goes
  final BackupMonitor monitor;
  final Future<AlbumState> Function(Album) state;
  final Future<void> Function() onCheck; // looks at every photo again
  @override
  State<BackupAlbumsPage> createState() => _AlbumsPageState();
}

class _AlbumsPageState extends State<BackupAlbumsPage> {
  late Set<String> chosen = {...widget.chosen};
  final covers = <String, Future<Uint8List?>>{};
  Map<String, String> places = {};
  final states = <String, AlbumState>{};
  bool counting = false, again = false; // the phone's lists are gone through once at a time
  bool wentOn = false;

  @override
  void initState() {
    super.initState();
    _places();
    widget.monitor.addListener(_ran);
    _count();
  }

  @override
  void dispose() {
    widget.monitor.removeListener(_ran);
    super.dispose();
  }

  // Anew when a run has begun or ended; in the middle of one it says how far it is itself.
  void _ran() {
    if (widget.monitor.running == wentOn) return;
    setState(() => wentOn = widget.monitor.running);
    _count();
  }

  Future<void> _count() async {
    if (counting) {
      again = true;
      return;
    }
    counting = true;
    do {
      again = false;
      for (final a in widget.albums.where((a) => chosen.contains(a.id)).toList()) {
        try {
          final s = await widget.state(a);
          if (!mounted) return;
          setState(() => states[a.id] = s);
        } on Exception {
          // One the phone will not list: its number alone.
        }
      }
    } while (again && mounted);
    counting = false;
  }

  Future<void> _check() async {
    if (!await askSure(context,
        title: t('Check all photos again?'), body: t('Each photo is looked for on your server. What is missing there is sent again, also what you deleted there.'), confirm: t('Check again'))) {
      return;
    }
    await widget.onCheck();
    if (mounted) say(context, t('Checking. The Backup page shows how far it is.'), kind: Notice.info);
  }

  Widget _state(Album a) {
    final s = states[a.id], small = context.type.bodySmall;
    if (s == null || s.all == 0 || !chosen.contains(a.id)) return Text(formatCount(a.count), style: small);
    if (s.there >= s.all) {
      return Row(children: [
        Icon(LucideIcons.circleCheck, size: 13, color: context.kb.success),
        const SizedBox(width: 4),
        Flexible(child: Text('${formatCount(s.all)} · ${t('All backed up')}', maxLines: 1, overflow: TextOverflow.ellipsis, style: small)),
      ]);
    }
    return Text(t('{n} of {all} backed up', {'n': formatCount(s.there), 'all': formatCount(s.all)}), style: small);
  }

  Future<void> _places() async {
    final now = await widget.places();
    if (mounted) setState(() => places = now);
  }

  Future<void> _set(Set<String> ids) async {
    setState(() => chosen = ids);
    await widget.onChange(ids);
    await _places();
    unawaited(_count());
  }

  Widget _cover(Album a) => ClipRRect(
        borderRadius: BorderRadius.circular(10),
        child: SizedBox.square(
          dimension: 58,
          child: FutureBuilder(
            future: covers[a.id] ??= a.cover?.call() ?? Future.value(null),
            builder: (context, shot) => shot.data == null
                ? ColoredBox(color: context.kb.raised, child: Icon(LucideIcons.image, size: 22, color: context.kb.faint))
                : Image.memory(shot.data!, fit: BoxFit.cover, gaplessPlayback: true),
          ),
        ),
      );

  @override
  Widget build(BuildContext context) {
    final all = widget.albums.map((a) => a.id).toSet();
    final everything = chosen.containsAll(all);
    return Scaffold(
      appBar: AppBar(
        leading: IconButton(tooltip: t('Back'), icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.pop(context)),
        titleSpacing: 0,
        title: Text(t('Photo albums')),
        actions: [TextButton(onPressed: () => _set(everything ? {} : all), child: Text(everything ? t('Select none') : t('Select all')))],
      ),
      body: ListView.builder(
        padding: EdgeInsets.fromLTRB(Gap.screen, 6, Gap.screen, navRoom(context) + 90),
        itemCount: widget.albums.length + 1,
        itemBuilder: (_, i) {
          if (i == 0) {
            return Row2(key: const ValueKey('check-again'), icon: LucideIcons.refreshCw, title: t('Check all again'), onTap: wentOn || chosen.isEmpty ? null : _check);
          }
          final a = widget.albums[i - 1], on = chosen.contains(a.id);
          void toggle() => _set(on ? ({...chosen}..remove(a.id)) : {...chosen, a.id});
          return Tap(
            onTap: toggle,
            label: a.name,
            child: Padding(
              padding: const EdgeInsets.symmetric(vertical: 7),
              child: Row(children: [
                _cover(a),
                const SizedBox(width: 14),
                Expanded(
                  child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                    Text(a.name, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodyLarge),
                    _state(a),
                    // Where it goes, and a way to change it, once it is chosen.
                    if (on)
                      Tap(
                        onTap: () async {
                          await widget.onPlace(a);
                          await _places();
                        },
                        child: Padding(
                          padding: const EdgeInsets.only(top: 2),
                          child: Row(mainAxisSize: MainAxisSize.min, children: [
                            Icon(LucideIcons.folderInput, size: 13, color: context.kb.ink),
                            const SizedBox(width: 4),
                            Flexible(child: Text(placeText(places[a.id] ?? cameraFolder), maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.labelMedium?.copyWith(color: context.kb.ink))),
                          ]),
                        ),
                      ),
                  ]),
                ),
                Switch(value: on, onChanged: (_) => toggle()),
              ]),
            ),
          );
        },
      ),
    );
  }
}
