import 'dart:async';
import 'dart:math';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:intl/intl.dart';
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
import '../phone_folders.dart';
import '../phone_albums.dart' show albumsAsAlbumsKey, emptyAlbumsKey;
import '../share_in.dart' show platform;
import '../vault_key.dart';
import '../waits.dart';
import '../week.dart';
import 'night_backup.dart';
import 'other_phone.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import '../photo_layout.dart';
import 'actions.dart' show pickFolderAt;
import 'photo_layout.dart';
import 'files.dart' show FilesScreen;
import 'folder_rules.dart';
import 'home.dart';
import 'sections.dart' show formatDate;
import 'shell.dart';
import 'transfers_screen.dart';
import 'vault.dart' show openVault;
import 'viewer.dart' show openFile;

/// What the backup page showed last, shown again at once while it is asked anew (K1038): it had the
/// albums and the switches come in a moment late, and jump.
class _Last {
  static String? of; // whose they are
  static bool ready = false;
  static void begin(String account) {
    if (of == account) return;
    of = account;
    ready = false;
    layout = const PhotoLayout();
    folders = [];
    albums = [];
    chosen = null;
  }

  static MediaRules rules = const MediaRules();
  static MobileData data = MobileData();
  static List<WatchedFolder> folders = [];
  static PhotoLayout layout = const PhotoLayout();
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
  bool some = false; // the phone shows KeptBox a few photos only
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
  List<OtherPhone> others = const []; // with folders that are not backed up here
  PhotoLayout layout = const PhotoLayout();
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
    _Last.begin(widget.app.me.rootId);
    layout = _Last.layout;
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
    _load().then((_) => mounted ? _others() : null);
    _background();
  }

  // A run that ended has moved the folders' times. A short one is over before it is seen going: its times tell.
  void _changed() {
    final going = monitor.live != null;
    final moved = !going && monitor.watched.any((w) => folders.any((f) => f.uri == w.uri && f.lastRun != w.lastRun));
    if (wasGoing && !going || moved) _load();
    wasGoing = going;
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    monitor.removeListener(_changed);
    unawaited(sayFolders(widget.app.api, widget.app.me.rootId)); // what was changed here, for another phone one day
    _pages.dispose();
    super.dispose();
  }

  // Back from Android's settings: see what was decided there.
  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed) _background();
  }

  Future<void> _background() async {
    final isFree = await backgroundIsFree(), hasPage = await hasMakerPage(), few = await seesSomePhotos();
    if (!mounted) return;
    final allNow = some && few == false;
    setState(() {
      free = isFree;
      maker = hasPage;
      some = few ?? some;
    });
    if (allNow && monitor.enabled && await _loadAlbums()) _goOn(); // the rest of them goes at once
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
      final allowed = await _loadAlbums();
      // The last run stopped for want of just this access: they go now, and the page no longer asks for it.
      if (allowed && mounted && !_turningOn && !_wentOnceAllowed && !monitor.running && (await loadPhotoState())?.stopped == 'permission') {
        _wentOnceAllowed = true;
        _goOn();
      }
    } else if (albums.isNotEmpty && mounted) {
      setState(() => albums = _Last.albums = []); // turned off: last time's albums are not this time's
    }
    await _readLayout();
  }

  bool _turningOn = false, _wentOnceAllowed = false;

  /// Whether the phone lets KeptBox see them.
  Future<bool> _loadAlbums() async {
    if (!await phone.hasPermission()) return false;
    final found = await phone.albums(), picked = await phone.chosenAlbums();
    found.sort((a, b) => a.isCamera == b.isCamera ? b.count.compareTo(a.count) : (a.isCamera ? -1 : 1));
    if (!mounted) return true;
    setState(() {
      albums = found;
      chosen = picked;
    });
    _Last.albums = found;
    _Last.chosen = picked;
    return true;
  }

  Future<void> _enable(bool on) async {
    final p = await SharedPreferences.getInstance();
    _turningOn = on;
    try {
      // Nothing is chosen for the person: they pick what goes, if anything. Written down before Android hears of the
      // backup: it may start a run while its questions are on the screen, and no choice at all means every folder.
      if (on && await phone.chosenAlbums() == null) await _choose({});
      await p.setBool(enabledKey, on);
      await scheduleBackup();
      if (on) {
        await Notify.ask();
        await _loadAlbums();
        _run();
        await _askForBackground(); // looks at what the person allowed, too
      }
    } finally {
      _turningOn = false;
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
    final before = chosen ?? const <String>{}, places = await phone.albumDestinations(), layout = await loadLayout();
    setState(() => chosen = ids);
    await phone.choose(ids);
    if (layout.main != null) return; // it says where a new one goes
    // Nothing was sent from this phone yet: all of them into one folder.
    if (before.isEmpty && places.isEmpty) return saveLayout(firstLayout());
    // From before there was a main folder: a newly chosen album goes into My files under its own name, as the others did.
    await phone.saveAlbumDestinations({for (final a in albums) if (ids.contains(a.id) && !before.contains(a.id)) a.id: a.name, ...places});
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
      return '${timing.days.length == 7 ? t('Every day') : daysText(timing.days, Localizations.localeOf(context).toString())} · ${_clock(timing.minute)}';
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

  /// Whether the run going on is at this folder now.
  static bool _goes(WatchedFolder f, LiveBackup live) => live.inFolders && live.where == f.name;

  /// How a folder's backup stands, in words.
  String _folderState(WatchedFolder f) {
    final last = f.lastRun;
    if (f.paused) return t('Off');
    final live = monitor.live;
    if (live != null && _goes(f, live)) return live.looking ? lookingText(live) : t('Backing up {done} of {total}', {'done': formatCount(live.done), 'total': formatCount(live.total)});
    // Every folder of a run is written down as begun before the first of them goes: it did not stop, it comes (issue #8).
    if (live != null && f.unfinished && f.goesOn) return t('Waiting for its turn');
    final wait = monitor.foldersWait.where((x) => x.$1.uri == f.uri).firstOrNull?.$2;
    return [
      f.unfinished ? t('Stopped before it was through') : last == null ? t('Not backed up yet') : t('Last backup {when}', {'when': timeAgo(last)}),
      if (wait != null) waitText(wait),
    ].join(' · ');
  }

  /// One of a few choices, on a line of its own: all of them are seen at once, and each is as wide as the sheet (the owner,
  /// 2026-12-25: they were small, on a line that slid sideways).
  Widget _choice(BuildContext c, String title, bool on, VoidCallback tap, {String? subtitle}) => Semantics(
        inMutuallyExclusiveGroup: true,
        checked: on,
        child: Row2(icon: on ? LucideIcons.circleCheckBig : LucideIcons.circle, color: on ? c.kb.ink : c.kb.faint, title: title, subtitle: subtitle, chevron: false, onTap: tap),
      );

  // Every so often, or on chosen days at a time. [selected] is false when something else is chosen
  // ([first], as the photos' "soon after"), and [timing] then only says what the choices start from.
  List<Widget> _timingRows(BuildContext c, BackupTiming timing, bool selected, void Function(BackupTiming) save, {Widget? first}) {
    BackupTiming days({Set<int>? on, int? minute}) => BackupTiming(mode: 'days', hours: timing.hours, every: timing.every, days: on ?? timing.days, minute: minute ?? timing.minute);
    final names = MaterialLocalizations.of(c).narrowWeekdays, onDays = selected && timing.mode == 'days', every = selected && timing.mode == 'hours';
    const usual = [60, 12 * 60, 24 * 60];
    final own = every && !usual.contains(timing.minutes);
    return [
      ?first,
      for (final m in usual) _choice(c, _everyText(m), every && timing.minutes == m, () => save(BackupTiming(hours: m ~/ 60, days: timing.days, minute: timing.minute))),
      _choice(c, own ? _everyText(timing.minutes) : t('Other interval'), own, () async {
        final m = await _askMinutes(c, own ? timing.minutes : 30);
        if (m != null) save(BackupTiming(hours: max(1, m ~/ 60), every: m % 60 == 0 ? null : m, days: timing.days, minute: timing.minute));
      }),
      _choice(c, t('On chosen days'), onDays, () => save(days())),
      if (onDays)
        Padding(
          padding: const EdgeInsetsDirectional.fromSTEB(49, 0, 14, 4), // under the words of its choice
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
                    height: 40,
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

  // Where they lie on the server: the main folder and what is in it, for all albums (ADR 0107).
  Future<void> _folders() async {
    await Navigator.of(context).push(MaterialPageRoute(
      builder: (_) => PhotoLayoutPage(app: widget.app, phone: phone, albums: albums, chosen: chosen, onSaved: () {
        if (monitor.running) _run(); // what goes on now would still go to the old ones
      }),
    ));
    await _readLayout();
  }

  Future<void> _readLayout() async {
    final now = (await readLaid(phone, albums)).layout;
    if (mounted) setState(() => layout = _Last.layout = now);
  }

  // Which folders one photo goes through: "Photos › Album › Year › Month".
  static String _layoutText(PhotoLayout l) => [
        l.main?.isEmpty ?? true ? t('My files') : placeText(l.main!).split(' › ').skip(1).join(' › '),
        for (final part in l.both && l.dateFirst ? const ['dates', 'album'] : const ['album', 'dates'])
          if (part == 'album' && l.albums)
            t('Album')
          else if (part == 'dates')
            ...switch (l.dates) {
              DateFolders.none => const <String>[],
              DateFolders.year => [t('Year')],
              DateFolders.month => [t('Year'), t('Month')],
              DateFolders.day => [t('Year'), t('Month'), t('Day')],
              DateFolders.dayInYear => [t('Year'), t('Day')],
            },
      ].join(' › ');

  void _fromWhen() => _fromPanel(t('Which photos go'), rules.from, (next) async {
        await _setRules(rules.copyWith(from: () => next));
        if (chosen?.isNotEmpty ?? false) _run(); // the older ones now go, or no longer do
      });

  // From which day on they go: all of them, those from today on, or from a day picked.
  void _fromPanel(String title, DateTime? start, Future<void> Function(DateTime?) keep) {
    final now = DateTime.now(), today = DateTime(now.year, now.month, now.day);
    final from = ValueNotifier(start);
    Future<void> save(DateTime? next) async {
      if (next == from.value) return;
      from.value = next;
      await keep(next);
    }

    showPanel(context, (c) => ValueListenableBuilder(
          valueListenable: from,
          builder: (c, at, _) {
            final picked = at != null && at != today;
            return SingleChildScrollView(
              child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.start, children: [
                Padding(padding: const EdgeInsets.fromLTRB(22, 2, 22, 6), child: Text(title, style: c.type.titleMedium)),
                _choice(c, t('All of them'), at == null, () => save(null)),
                _choice(c, t('From today on'), at == today, () => save(today)),
                _choice(c, t('From a date'), picked, subtitle: picked ? formatDate(c, at.millisecondsSinceEpoch) : null, () async {
                  final day = await showDatePicker(context: c, initialDate: at ?? today, firstDate: DateTime(1990), lastDate: at != null && at.isAfter(today) ? at : today);
                  if (day != null) await save(DateTime(day.year, day.month, day.day));
                }),
                Padding(padding: const EdgeInsets.fromLTRB(22, 6, 22, 12), child: Text(t('Older ones stay on the phone only. Nothing is deleted.'), style: c.type.bodySmall)),
              ]),
            );
          },
        ));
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
                ..._timingRows(c, timing ?? const BackupTiming(), timing != null, save, first: soon ? _choice(c, t('Soon after you take them'), timing == null, () => save(null)) : null),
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
            // Before the albums: choosing those has them go.
            Row2(
              key: const ValueKey('photos-from'),
              icon: LucideIcons.calendarDays,
              title: t('From which date'),
              subtitle: rules.from == null ? t('All of them') : t('Taken on {date} or later', {'date': formatDate(c, rules.from!.millisecondsSinceEpoch)}),
              onTap: _fromWhen,
            ),
            if (albums.isNotEmpty) Row2(icon: LucideIcons.images, title: t('Photo albums'), subtitle: _chosenText(), onTap: _albums),
            Row2(
              icon: LucideIcons.film,
              title: t('Include videos'),
              trailing: Switch(value: rules.videos, onChanged: (v) => _setRules(rules.copyWith(videos: v))),
            ),
            Row2(key: const ValueKey('photos-sorted'), icon: LucideIcons.folderTree, title: t('Folders on the server'), subtitle: _layoutText(layout), onTap: _folders),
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
            Row2(key: const ValueKey('photos-when'), icon: LucideIcons.clock, title: cameraTiming == null ? t('Soon after you take them') : _timingText(cameraTiming!), onTap: _cameraWhen),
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
                onChanged: (v) => _setRules(rules.copyWith(photosOnData: v, videosOnData: v && rules.videosOnData)),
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
                  onChanged: (v) => _setRules(rules.copyWith(videosOnData: v)),
                ),
              ),
          ]),
        ],
      ]);

  // Everything about one folder, in the order of the photos' page.
  /// One that was just added goes once its page is left: until then the person says what of it goes.
  Future<void> _folder(String uri, String name) async {
    await _folderPage(uri, name);
    final f = (await watchedFolders()).where((x) => x.uri == uri && x.heldUntil != null).firstOrNull;
    if (f == null) return;
    final list = await updateFolder(uri, (now) => now.copyWith(heldUntil: () => null));
    if (mounted) setState(() => folders = _Last.folders = list);
    await scheduleBackup();
    await _begin();
  }

  /// What was just set up goes now, by its own rules: what is due begins within a quarter of an hour by itself, and the page said "now".
  Future<void> _begin() async {
    if (folders.any((f) => !f.paused && f.lastRun == null)) {
      unawaited(monitor.run(widget.app.api, widget.app.me.rootId, phone: phone));
    } else {
      await monitor.refresh();
    }
  }

  Future<void> _folderPage(String uri, String name) => _page(name, (c) {
        final f = folders.where((x) => x.uri == uri).firstOrNull;
        if (f == null) return const [];
        final skipped = [
          if (!f.hidden) t('Hidden files'),
          ...f.skip.map((e) => '.$e'),
          ...f.words.map((w) => '“$w”'),
          if (f.most != null) t('Larger than {size}', {'size': limitText(f.most!)}),
          if (f.least != null) t('Smaller than {size}', {'size': limitText(f.least!)}),
        ];
        // From the folder as it is stored now, never from what this page read before: a run writes there too.
        Future<void> change(WatchedFolder Function(WatchedFolder now) next) async {
          final list = await updateFolder(uri, next);
          if (mounted) setState(() => folders = _Last.folders = list);
        }
        return [
          RowGroup([
            Row2(
              icon: LucideIcons.cloudUpload,
              title: t('Back up this folder'),
              subtitle: f.paused ? t('What was sent stays on your server.') : f.held(DateTime.now()) ? t('Starts when you leave this page.') : _folderState(f),
              trailing: Switch(
                key: const ValueKey('folder-on'),
                value: !f.paused,
                onChanged: (v) async {
                  await change((now) => now.copyWith(paused: !v));
                  await scheduleBackup();
                  await monitor.refresh();
                },
              ),
            ),
          ]),
          if (!f.paused) ...[
            GroupHead(t('What')),
            RowGroup([
              Row2(
                key: const ValueKey('folder-from'),
                icon: LucideIcons.calendarDays,
                title: t('From which date'),
                subtitle: f.from == null ? t('All of them') : t('Changed on {date} or later', {'date': formatDate(c, f.from!.millisecondsSinceEpoch)}),
                onTap: () => _fromPanel(t('From which date'), f.from, (next) => change((now) => now.copyWith(from: () => next))),
              ),
              Row2(
                key: const ValueKey('folder-subs'),
                icon: LucideIcons.folderTree,
                title: t('Sub-folders'),
                subtitle: f.without.isEmpty ? t('All of them') : t('Without {names}', {'names': f.without.join(', ')}),
                onTap: () => Navigator.of(c).push(MaterialPageRoute(builder: (_) => SubFoldersPage(folder: f, onChange: (without) => change((now) => now.copyWith(without: without))))),
              ),
              Row2(icon: LucideIcons.fileX, title: t('Excluded'), subtitle: skipped.isEmpty ? t('Nothing') : skipped.join(', '), onTap: () => _leftOut(f, change)),
            ]),
            GroupHead(t('Where to')),
            RowGroup([
              Row2(
                icon: f.toVault ? LucideIcons.lock : LucideIcons.folderInput,
                title: f.toVault ? '${t('Vault')} / ${f.place}' : placeText(f.place),
                onTap: () async {
                  final to = await _placeFor(f.toVault, f.place, folder: f.name);
                  if (to != null) await change((now) => now.copyWith(dest: to));
                },
              ),
              Row2(
                icon: LucideIcons.shieldCheck,
                title: t('Into the vault'),
                subtitle: f.toVault ? (canDrop ? t('Also while it is locked') : t('Only while it is open')) : null,
                trailing: Switch(
                  value: f.toVault,
                  onChanged: (v) async {
                    await change((now) => now.copyWith(toVault: v));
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
                  onTap: () => _versions(f, (keep) => change((now) => now.copyWith(keepVersions: keep))),
                ),
            ]),
            GroupHead(t('When')),
            RowGroup([
              for (final (i, at) in f.timings.indexed)
                Row2(
                  key: ValueKey('folder-time-$i'),
                  icon: LucideIcons.clock,
                  title: _timingText(at),
                  trailing: f.more.isEmpty
                      ? null
                      : IconButton(
                          tooltip: t('Remove this time'),
                          icon: const Icon(LucideIcons.x, size: 18),
                          onPressed: () async {
                            await change((now) {
                              if (now.more.isEmpty || i >= now.timings.length) return now;
                              final rest = [...now.timings]..removeAt(i);
                              return now.copyWith(timing: rest.first, more: rest.sublist(1));
                            });
                            await scheduleBackup();
                          },
                        ),
                  onTap: () => _whenPanel(f.name, at, (next) => change((now) {
                        final all = [...now.timings];
                        if (next == null || i >= all.length) return now;
                        all[i] = next;
                        return now.copyWith(timing: all.first, more: all.sublist(1));
                      })),
                ),
              Row2(
                key: const ValueKey('folder-more-times'),
                icon: LucideIcons.plus,
                title: t('Another time'),
                subtitle: t('Such as weekdays at 23:00 and the weekend at 10:00.'),
                chevron: false,
                onTap: () async {
                  final at = f.timings.length;
                  // At the weekend, to begin with: every day is what the first one mostly says already.
                  await change((now) => now.copyWith(more: [...now.more, const BackupTiming(mode: 'days', days: {6, 7}, minute: 10 * 60)]));
                  await scheduleBackup();
                  _whenPanel(f.name, const BackupTiming(mode: 'days', days: {6, 7}, minute: 10 * 60), (next) => change((now) {
                        final all = [...now.timings];
                        if (next == null || at >= all.length) return now;
                        all[at] = next;
                        return now.copyWith(timing: all.first, more: all.sublist(1));
                      }));
                },
              ),
              Row2(
                icon: LucideIcons.batteryCharging,
                title: t('Only while charging'),
                subtitle: t('At its time without a charger, it waits for one.'),
                trailing: Switch(
                  value: f.chargerOnly,
                  onChanged: (v) async {
                    await change((now) => now.copyWith(chargerOnly: v));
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
                trailing: Switch(key: const ValueKey('folder-on-data'), value: !f.wifiOnly, onChanged: (v) => change((now) => now.copyWith(wifiOnly: !v))),
              ),
            ]),
            if (!onIOS && !f.toVault && SharedPlace.of(f.place) == null) ...[
              GroupHead(t('On the phone')),
              RowGroup([
                FutureBuilder<bool>(
                  future: f.clearAfter == null ? null : Folders.canDelete(f.uri),
                  builder: (_, may) => Row2(
                    key: const ValueKey('folder-clear'),
                    icon: LucideIcons.smartphone,
                    title: t('Remove after sending'),
                    subtitle: may.data == false
                        ? t('Android does not allow it in this folder now. Tap to allow it.')
                        : [
                            _clearText(f.clearAfter),
                            if (f.clearedFiles > 0) t('{files}, {size} so far', {'files': filesText(f.clearedFiles), 'size': formatSize(f.clearedBytes)}),
                          ].join(' · '),
                    onTap: () async {
                      if (may.data != false) return _clearPanel(f, change);
                      if (await Folders.allowDelete(f.uri) && mounted) _pages.value++;
                    },
                  ),
                ),
              ]),
            ],
            Padding(
              padding: const EdgeInsets.only(top: 22),
              child: OutlinedButton.icon(
                key: const ValueKey('folder-look'),
                style: OutlinedButton.styleFrom(minimumSize: const Size.fromHeight(50)),
                onPressed: () {
                  final wait = monitor.foldersWait.where((x) => x.$1.uri == f.uri).firstOrNull?.$2;
                  Navigator.of(c).push(MaterialPageRoute(
                      builder: (_) => FolderLookPage(
                          folder: f, phone: RealFolders(phone.onWifi), api: widget.app.api, rootId: widget.app.me.rootId, wait: wait == null ? null : waitText(wait), onRun: !f.toVault || canDrop ? () => _runFolder(f) : null)));
                },
                icon: const Icon(LucideIcons.eye, size: 18),
                label: Text(t('See what would go')),
              ),
            ),
            // This folder alone, now, whatever its time (K1701): a long button below, where the thumb is (K1778).
            // One kept in a vault that must be open goes when it is opened, not from here.
            if (!f.toVault || canDrop)
              Padding(
                padding: const EdgeInsets.only(top: 10),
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
            if (!f.paused)
              Row2(
                key: const ValueKey('folder-compare'),
                icon: LucideIcons.listChecks,
                title: t('Compare from the start'),
                subtitle: f.fresh ? t('Goes on with the next backup.') : t('When something seems to be missing on your server.'),
                chevron: false,
                onTap: () => _compare(f),
              ),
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

  static String _clearText(int? days) => days == null
      ? t('Off')
      : days == 1
          ? t('After a day')
          : t('After {n} days', {'n': days});

  /// After how long what was sent leaves the phone (ADR 0110). Turned on, it is said what that means, and Android is asked.
  void _clearPanel(WatchedFolder f, Future<void> Function(WatchedFolder Function(WatchedFolder)) change) {
    const usual = [1, 7, 30, 90];
    showPanel(context, (c) {
      Future<void> choose(int? days) async {
        Navigator.pop(c);
        if (days != null && f.clearAfter == null) {
          final sure = await askSure(context,
              title: t('Remove sent files from the phone?'),
              body: t('Files that were sent and not changed for this long are deleted from this folder on the phone. Before each one goes, your server reads its copy again and the two are compared. After that your server has the only copy. Android may first ask you to allow this folder.'),
              confirm: t('Turn on'),
              danger: true);
          if (!sure) return;
          if (!await Folders.canDelete(f.uri) && !await Folders.allowDelete(f.uri)) {
            if (mounted) say(context, t('Android did not allow it, so nothing is removed.'), kind: Notice.warning);
            return;
          }
        }
        await change((now) => now.copyWith(clearAfter: () => days, cleared: now.cleared || days != null));
      }

      final own = f.clearAfter != null && !usual.contains(f.clearAfter);
      return SingleChildScrollView(
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.start, children: [
          Padding(padding: const EdgeInsets.fromLTRB(22, 2, 22, 6), child: Text(t('Remove after sending'), style: c.type.titleMedium)),
          for (final days in const [null, ...usual]) _choice(c, _clearText(days), f.clearAfter == days, () => choose(days)),
          _choice(c, own ? _clearText(f.clearAfter) : t('Another number of days'), own, () async {
            final n = await _askNumber(c, title: t('Remove after sending'), unit: t('days'), start: f.clearAfter ?? 14, least: 1, most: 3650);
            if (n != null) await choose(n);
          }),
          Padding(padding: const EdgeInsets.fromLTRB(22, 6, 22, 12), child: Text(t('Only what your server has just the same leaves the phone. It stays on your server.'), style: c.type.bodySmall)),
        ]),
      );
    });
  }

  /// Every file of the folder is looked for on the server, whatever was written down as sent (ADR 0110).
  Future<void> _compare(WatchedFolder f) async {
    final sure = await askSure(context, title: t('Compare “{name}” from the start?', {'name': f.name}), body: t('Each file is looked for on your server. What is missing there is sent again, also what you deleted there.'), confirm: t('Compare'));
    if (!sure) return;
    final list = await updateFolder(f.uri, (now) => now.copyWith(fresh: true));
    if (!mounted) return;
    setState(() => folders = _Last.folders = list);
    if (!f.toVault || canDrop) _runFolder(f); // else when the vault is opened
  }

  // Hidden files, sizes, words and endings of names that stay on the phone.
  Future<void> _leftOut(WatchedFolder start, Future<void> Function(WatchedFolder Function(WatchedFolder now)) save) async {
    final current = ValueNotifier(start);
    await showPanel(context, (c) => ValueListenableBuilder(
        valueListenable: current,
        builder: (c, f, _) {
          Future<void> change(WatchedFolder Function(WatchedFolder now) next) async {
            current.value = next(current.value);
            await save(next);
          }

          return SingleChildScrollView( // showPanel keeps it above the keyboard (K803)
            child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.start, children: [
              Padding(padding: const EdgeInsets.fromLTRB(22, 2, 22, 6), child: Text(t('Excluded'), style: c.type.titleMedium)),
              Row2(
                icon: LucideIcons.eyeOff,
                title: t('Hidden files'),
                subtitle: t('Names starting with a dot. Mostly what apps keep for themselves.'),
                trailing: Switch(value: !f.hidden, onChanged: (v) => change((now) => now.copyWith(hidden: !v))),
              ),
              Padding(
                padding: const EdgeInsets.fromLTRB(22, 8, 22, 4),
                child: TypePills(types: f.skip, onChanged: (types) => change((now) => now.copyWith(skip: types))),
              ),
              Padding(
                padding: const EdgeInsets.fromLTRB(22, 8, 22, 4),
                child: TypePills.words(types: f.words, onChanged: (words) => change((now) => now.copyWith(words: words))),
              ),
              Row2(
                key: const ValueKey('folder-most'),
                icon: LucideIcons.arrowUpWideNarrow,
                title: t('Larger than'),
                subtitle: f.most == null ? t('No limit') : limitText(f.most!),
                onTap: () async {
                  final n = await _askNumber(c, title: t('Larger than'), unit: 'MB', help: t('0: no limit'), start: (f.most ?? 0) >> 20, least: 0, most: 1 << 20);
                  if (n != null) await change((now) => now.copyWith(most: () => n == 0 ? null : n << 20));
                },
              ),
              Row2(
                key: const ValueKey('folder-least'),
                icon: LucideIcons.arrowDownWideNarrow,
                title: t('Smaller than'),
                subtitle: f.least == null ? t('No limit') : limitText(f.least!),
                onTap: () async {
                  final n = await _askNumber(c, title: t('Smaller than'), unit: 'KB', help: t('0: no limit'), start: (f.least ?? 0) >> 10, least: 0, most: 1 << 30);
                  if (n != null) await change((now) => now.copyWith(least: () => n == 0 ? null : n << 10));
                },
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
              if (!onIOS) ...[
                const SizedBox(height: 14),
                RowGroup([
                  Row2(
                    key: const ValueKey('tile'),
                    icon: LucideIcons.panelTop,
                    title: t('Button in the quick settings'),
                    subtitle: t('“Back up now” beside Wi-Fi, when you pull the screen down. Starts without opening the app.'),
                    chevron: false,
                    onTap: () => _tile(c),
                  ),
                ]),
              ],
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

  /// Android 13 and up ask the person; before, they put it there themselves and are told how.
  Future<void> _tile(BuildContext c) async {
    final there = await Folders.addTile();
    if (!c.mounted || there == false) return;
    if (there == true) return say(c, t('It is in your quick settings.'));
    await showDialog<void>(
      context: c,
      builder: (d) => AlertDialog(
        title: Text(t('Button in the quick settings')),
        content: Text(t('Pull the screen down twice, tap the pencil and drag the KeptBox button up.')),
        actions: [FilledButton(onPressed: () => Navigator.pop(d), child: Text(t('OK')))],
      ),
    );
  }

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

  /// A folder of this phone, or those another phone had (ADR 0110), when there are any.
  Future<void> _add() async {
    if (others.isEmpty) return _addFolder();
    await showPanel(context, (c) => SingleChildScrollView(
          child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.start, children: [
            Padding(padding: const EdgeInsets.fromLTRB(22, 2, 22, 6), child: Text(t('Add a folder'), style: c.type.titleMedium)),
            Row2(icon: LucideIcons.folderPlus, title: t('Choose a folder of this phone'), onTap: () {
              Navigator.pop(c);
              _addFolder();
            }),
            for (final o in others)
              Row2(icon: LucideIcons.smartphone, title: t('As on {phone}', {'phone': o.name}), subtitle: _names(o), onTap: () {
                Navigator.pop(c);
                _asThere(o);
              }),
            const SizedBox(height: 10),
          ]),
        ));
  }

  static String _names(OtherPhone o) => o.folders.map((f) => f.name).join(', ');

  Future<void> _asThere(OtherPhone o) async {
    var added = false;
    await Navigator.of(context).push(MaterialPageRoute(
      builder: (_) => OtherPhonePage(api: widget.app.api, phone: o, onAdded: () async {
            await scheduleBackup();
            await monitor.refresh();
            final list = await watchedFolders(), left = await otherPhones(widget.app.api);
            added = true;
            if (!mounted) return;
            setState(() {
              folders = _Last.folders = list;
              others = left;
            });
          })));
    if (added && mounted) await _begin();
  }

  /// Asked for apart, once the page is there. On a phone that backs up no folder yet it is offered, once.
  Future<void> _others() async {
    final found = await otherPhones(widget.app.api);
    if (!mounted || found.isEmpty) return;
    others = found;
    final o = found.first;
    if (folders.isNotEmpty || !await mayOffer(o) || !mounted || !(ModalRoute.of(context)?.isCurrent ?? true)) return;
    final yes = await askSure(context,
        title: t('Set up the folders of {phone}?', {'phone': o.name}), body: t('These were backed up there: {names}. They can be backed up from this phone the same way.', {'names': _names(o)}), confirm: t('Set them up'));
    await notNow(o); // asked once; it stays under "Add a folder"
    if (yes && mounted) _asThere(o);
  }

  Future<void> _addFolder() async {
    try {
      final picked = await Folders.pick();
      if (picked == null) return;
      final all = _chargingAll(); // as the rest goes
      var list = await addFolder(picked);
      if (all) list = await updateFolder(picked.uri, (now) => now.copyWith(chargerOnly: true));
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

  /// The photos go as they do by themselves: nobody pressed for the folders, which have their own times and may wait for a charger.
  void _goOn() => monitor.run(widget.app.api, widget.app.me.rootId, photosNow: true, phone: phone);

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
        places: () async {
          final (:layout, :own) = await readLaid(phone, albums);
          return {for (final a in albums) a.id: [layout.of(a.name, own[a.id]).folder, ...layout.of(a.name, own[a.id]).below(const [])].where((x) => x.isNotEmpty).join('/')};
        },
        onPlace: _placeOf,
      ),
    ));
    if (monitor.enabled && !before.containsAll(chosen ?? const {})) monitor.run(widget.app.api, widget.app.me.rootId, photosNow: true, phone: phone);
  }

  // One album: with the others, or in a folder of its own.
  Future<void> _placeOf(Album a) async {
    final now = await readLaid(phone, albums);
    if (!mounted) return;
    final own = now.own[a.id], main = now.layout.main!;
    final to = await showPanel<bool>(context, (c) => SingleChildScrollView(
          child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.start, children: [
            Padding(padding: const EdgeInsets.fromLTRB(22, 2, 22, 6), child: Text(a.name, style: c.type.titleMedium)),
            _choice(c, t('In the main folder'), own == null, subtitle: placeText(main), () => Navigator.pop(c, false)),
            _choice(c, t('In a folder of its own'), own != null, subtitle: own == null ? null : placeText(own), () => Navigator.pop(c, true)),
            const SizedBox(height: 10),
          ]),
        ));
    if (to == null || !mounted || (!to && own == null)) return;
    final picked = to ? await _placeFor(false, '') : null;
    if ((to && picked == null) || picked == own && to || !mounted) return;
    await useLayout(context, widget.app, phone, albums, now, (layout: now.layout, own: {for (final e in now.own.entries) if (e.key != a.id) e.key: e.value, a.id: ?picked}));
    if (monitor.running) _run();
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
      mark: on && live != null && !live.inFolders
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
    final kb = context.kb, says = _folderState(f), done = f.lastRun != null && !f.unfinished && !f.forOpen, goes = live != null && _goes(f, live);
    final whenOpen = f.toVault && !canDrop;
    final place = phonePlace(f.uri);
    final line = f.paused || !done || goes || place == null || place == f.name ? says : place; // not its name twice
    return SourceCard(
      key: ValueKey('card-${f.uri}'),
      icon: LucideIcons.folder,
      title: f.name,
      subtitle: line,
      mark: goes
          ? _ring(live.looking ? live.lookedPart : live.fraction)
          : f.paused
              ? _mark(LucideIcons.cloudOff, kb.faint, null)
              : done
                  ? _mark(LucideIcons.circleCheck, kb.success, line == says ? null : says)
                  : _mark(LucideIcons.clock, kb.warning, null),
      facts: [
        if (!f.paused) ...[
          (LucideIcons.clock, whenOpen ? t('When the vault is open') : f.more.isEmpty ? _timingText(f.timing) : '${_timingText(f.timing)} +${f.more.length}'),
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
              if (some && monitor.enabled)
                Row2(
                  key: const ValueKey('some-photos'),
                  icon: LucideIcons.images,
                  color: context.kb.warning,
                  title: t('KeptBox sees only some of your photos'),
                  subtitle: t('The ones you take from now on are not backed up. Allow all photos in the phone settings.'),
                  onTap: () => platform.invokeMethod(onIOS ? 'openSettings' : 'openAppPage').catchError((_) => null),
                ),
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
              DashedButton(icon: LucideIcons.plus, label: t('Add a folder'), onTap: _add),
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
  const TypePills({super.key, required this.types, required this.onChanged}) : words = false;

  /// The same for words in names: each may have spaces in it, and none has a dot put before it.
  const TypePills.words({super.key, required this.types, required this.onChanged}) : words = true;
  final bool words;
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
    final found = widget.words ? {for (final w in typed.toLowerCase().split(RegExp('[,;]'))) if (w.trim().isNotEmpty) w.trim()} : WatchedFolder.endings(typed);
    final more = found.where((e) => !types.contains(e)).toList();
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
              for (final e in types) InputChip(label: Text(widget.words ? e : '.$e'), onDeleted: () => _remove(e), deleteButtonTooltipMessage: t('Remove'), visualDensity: VisualDensity.compact),
            ]),
          ),
        TextField(
          controller: field,
          decoration: InputDecoration(labelText: widget.words ? t('Words in the name') : t('File types'), hintText: widget.words ? t('draft, copy') : 'tmp, log', helperText: t('Separated by commas. Stays on the phone.')),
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
    final what = live.files.length > 1 ? t('{n} files at once', {'n': live.files.length}) : (live.files.isNotEmpty ? fileText(live.files.first.name) : live.name ?? '');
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

/// Days of the week in a few words, 1 being Monday: "Mon – Fri", "Sat, Sun". Letters alone, "S S", said nothing.
String daysText(Set<int> days, String locale) {
  final name = DateFormat.E(Intl.verifiedLocale(locale, DateFormat.localeExists, onFailure: (_) => 'en_US')), out = <String>[];
  String of(int d) => name.format(DateTime(2024, 1, d)); // the first of that month was a Monday
  for (var d = 1; d <= 7; d++) {
    if (!days.contains(d)) continue;
    final from = d;
    while (days.contains(d + 1)) {
      d++;
    }
    out.addAll(d - from < 2 ? [for (var i = from; i <= d; i++) of(i)] : ['${of(from)} – ${of(d)}']);
  }
  return out.join(', ');
}
