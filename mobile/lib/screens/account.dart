import 'dart:async';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../app_update.dart';
import '../backup_monitor.dart';
import '../connection.dart';
import '../i18n.dart';
import '../offline.dart';
import '../phone.dart' show armBackup;
import '../phone_words.dart';
import '../start_page.dart';
import '../tailnet.dart';
import '../transfers.dart';
import '../main.dart' show AppTheme, themeChoice;
import 'home.dart' show timeAgo;
import 'home_settings.dart';
import 'albums_settings.dart';
import 'style.dart';
import '../share_in.dart' show platform;
import '../ui/theme.dart';
import '../ui/widgets.dart';
import '../whats_new.dart';
import 'backup.dart';
import 'sections.dart';
import 'rewind.dart';
import 'removal.dart';
import 'server_page.dart';
import 'links.dart';
import 'transfers_screen.dart';
import 'shell.dart';
import 'locked.dart' show openLocked;
import 'vault.dart';
import 'webdav.dart';
import 'logs.dart';

class AccountScreen extends StatefulWidget {
  const AccountScreen({super.key, required this.app});
  final App app;
  @override
  State<AccountScreen> createState() => _AccountScreenState();
}

const appThemes = {
  AppTheme.system: ('Same as the phone', null),
  AppTheme.light: ('Light', KB.light),
  AppTheme.dark: ('Dark', KB.dark),
  AppTheme.amoled: ('AMOLED black', KB.amoled),
};

class _AccountScreenState extends State<AccountScreen> {
  bool locked = false, memories = true;

  @override
  void initState() {
    super.initState();
    SharedPreferences.getInstance().then((p) {
      if (mounted) {
        setState(() {
          locked = p.getBool('app-lock') ?? false;
          memories = p.getBool(memoriesKey) ?? true;
        });
      }
    });
  }

  void _open(Widget screen) => Navigator.push(context, MaterialPageRoute(builder: (_) => screen));


  Future<void> _addresses() => showPanel(context, (c) => ServerAddresses(app: widget.app));

  // The Style page (K910): a page of its own, not a sheet; it holds three families of accents.
  void _chooseTheme() => Navigator.push(context, MaterialPageRoute(builder: (_) => const StyleScreen()));

  static final _startPages = <StartPage, (IconData, String) Function()>{
    StartPage.home: () => (LucideIcons.house, t('Home')),
    StartPage.files: () => (LucideIcons.folder, t('My files')),
    StartPage.all: () => (LucideIcons.images, t('Photos and videos')),
    StartPage.photos: () => (LucideIcons.image, t('Photos')),
    StartPage.videos: () => (LucideIcons.film, t('Videos')),
    StartPage.albums: () => (LucideIcons.bookImage, t('Albums')),
    StartPage.music: () => (LucideIcons.music, t('Music')),
  };

  Future<void> _chooseStartPage() async {
    final to = await showPanel<StartPage>(
      context,
      (c) => SingleChildScrollView(
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          Padding(padding: const EdgeInsets.fromLTRB(22, 2, 22, 8), child: Text(t('Start page'), style: c.type.titleMedium)),
          for (final MapEntry(key: page, value: words) in _startPages.entries)
            Semantics(
              selected: startPage.value == page,
              child: SheetItem(key: ValueKey('start-${page.name}'), icon: startPage.value == page ? LucideIcons.check : words().$1, label: words().$2, onTap: () => Navigator.pop(c, page)),
            ),
          const SizedBox(height: 8),
        ]),
      ),
    );
    if (to != null) await chooseStartPage(to);
  }

  /// The project's page on asking and reporting, in the browser. Nothing of the server or the account goes with it.
  Future<void> _help() async {
    final page = 'https://keptbox.github.io/keptbox/${I18n.language == 'en' ? '' : '${I18n.language}/'}about/help';
    if (!(await platform.invokeMethod<bool>('openBrowser', page) ?? false) && mounted) say(context, page);
  }

  /// A newer app known: its download. Else asked again, and said.
  Future<void> _version() async {
    final u = AppUpdate.instance;
    if (u.newest != null) {
      if (!await u.download() && mounted) say(context, t('No browser opened the download.'), kind: Notice.error);
      return;
    }
    final found = await u.check(widget.app.api);
    if (!found && mounted) await WhatsNew.show(context, note: t('No newer version known.'));
  }

  final _pages = ValueNotifier(0);

  // The pages opened from here show this state: they are drawn again with it.
  @override
  void setState(VoidCallback fn) {
    super.setState(fn);
    _pages.value++;
  }

  @override
  void dispose() {
    _pages.dispose();
    super.dispose();
  }

  /// One subject, one page (the owner's choice, 2026-12-13): the list that leads here stays short.
  void _subject(String title, List<Widget> Function(BuildContext) rows) => _open(ListenableBuilder(
        listenable: _pages,
        builder: (c, _) => Scaffold(
          appBar: AppBar(leading: IconButton(tooltip: t('Back'), icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.pop(c)), titleSpacing: 0, title: Text(title)),
          body: ListView(padding: EdgeInsets.fromLTRB(Gap.screen, 6, Gap.screen, navRoom(c) + 20), children: rows(c)),
        ),
      ));

  void _photos() {
    unawaited(widget.app.api.photoReading().then((got) => mounted && got['people'] is Map && got['texts'] is Map ? setState(() => reading = got) : null, onError: (_) {}));
    _photoSettings();
  }

  void _photoSettings() => _subject(t('Photos'), (_) => [
        RowGroup([
          Row2(
            icon: LucideIcons.folderCog,
            title: t('Choose folders'),
            subtitle: t('Which folders Photos shows'),
            onTap: () => _open(ExcludedFoldersScreen(app: widget.app, type: 'media', title: t('Photos'))),
          ),
          Row2(
            icon: LucideIcons.history,
            title: t('On this day'),
            subtitle: t('Photos from this date in earlier years'),
            trailing: Switch(
              value: memories,
              onChanged: (v) async {
                setState(() => memories = v);
                (await SharedPreferences.getInstance()).setBool(memoriesKey, v);
              },
            ),
          ),
          if (reading case final now?) ...[
            _read(now, 'people', LucideIcons.users, t('People in photos'), t('Groups the faces in your photos, so that you can name them.'),
                t('The people found in your photos and the names you gave them are deleted. The photos stay.')),
            _read(now, 'texts', LucideIcons.scanText, t('Text in photos'), t('Search finds your photos by what is written in them.'),
                t('The text read in your photos is deleted. The photos stay.')),
          ],
        ]),
      ]);

  // What is looked for in one's own photos (ADR 0082). Null until the server said, or from an older one.
  Map<String, dynamic>? reading;

  Widget _read(Map<String, dynamic> now, String kind, IconData icon, String title, String about, String gone) => Row2(
        icon: icon,
        title: title,
        subtitle: now[kind]['server'] == true ? about : '$about ${t('The administrator has not turned this on.')}',
        trailing: Switch(
          key: ValueKey('reading-$kind'),
          value: now[kind]['on'] == true,
          onChanged: (on) async {
            if (!on && !await askSure(context, title: t('Turn off {name}?', {'name': title}), body: gone, confirm: t('Turn off'), danger: true)) return;
            if (!mounted || !await guard(context, () => widget.app.api.setPhotoReading(kind, on)) || !mounted) return;
            setState(() => now[kind]['on'] = on);
          },
        ),
      );

  /// Which of the server's two addresses is used: under the name, always in sight (the owner, 2026-12-13).
  Widget _connection() => ListenableBuilder(
        listenable: widget.app.connection,
        builder: (_, _) {
          final c = widget.app.connection, api = widget.app.api, kb = context.kb;
          // One thin switch, the owner's choice B2 (K1014): the two big buttons took half the screen.
          final shown = c.chosen == null ? c.order : (c.chosen! ? Order.home : Order.remote);
          Future<void> pick(Order o) async {
            if (o == Order.home && c.home == null) return _addresses();
            await c.setOrder(o);
          }

          return Panel(
            padding: const EdgeInsets.fromLTRB(12, 12, 12, 6),
            child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
              Container(
                key: const ValueKey('connection-switch'),
                padding: const EdgeInsets.all(3),
                decoration: BoxDecoration(color: kb.raised, borderRadius: BorderRadius.circular(11)),
                child: Row(children: [
                  for (final (o, label) in [(Order.auto, t('Automatic')), (Order.home, t('At home')), (Order.remote, t('Remote'))])
                    Expanded(
                      child: Semantics(
                        selected: shown == o,
                        button: true,
                        child: Tap(
                          onTap: () => pick(o),
                          inkOnTop: true,
                          borderRadius: BorderRadius.circular(8),
                          child: AnimatedContainer(
                            duration: const Duration(milliseconds: 160),
                            height: 32,
                            alignment: Alignment.center,
                            decoration: BoxDecoration(
                              // To the same white unseen, not to a black unseen: on the way the old one went grey (K1303).
                              color: shown == o ? kb.surface : kb.surface.withValues(alpha: 0),
                              borderRadius: BorderRadius.circular(8),
                              boxShadow: [BoxShadow(color: shown == o ? const Color(0x14000000) : const Color(0x00000000), blurRadius: 2, offset: const Offset(0, 1))],
                            ),
                            child: Text(label, style: context.type.labelLarge?.copyWith(color: shown == o ? kb.text : kb.muted, fontWeight: shown == o ? FontWeight.w600 : FontWeight.w500)),
                          ),
                        ),
                      ),
                    ),
                ]),
              ),
              const SizedBox(height: 6),
              Tap(
                onTap: _addresses,
                child: Padding(
                  padding: const EdgeInsets.symmetric(vertical: 6, horizontal: 2),
                  child: Row(children: [
                    Container(width: 7, height: 7, decoration: BoxDecoration(color: c.unreachable ? kb.danger : (c.homeDown ? kb.warning : kb.success), shape: BoxShape.circle)),
                    const SizedBox(width: 7),
                    Expanded(
                      child: Text(
                        c.unreachable ? t('Your server does not answer') : c.homeDown ? t('Home does not answer: remote in use') : (c.atHome ? t('Now at home: {address}', {'address': api.base}) : t('Now remote: {address}', {'address': api.base})),
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: context.type.bodySmall,
                      ),
                    ),
                    Text(t('Change'), style: context.type.labelMedium?.copyWith(color: kb.ink)),
                  ]),
                ),
              ),
            ]),
          );
        },
      );

  void _security() => _subject(t('Security'), (_) => [
        RowGroup([
          Row2(
            icon: LucideIcons.fingerprintPattern,
            title: t('Lock the app'),
            subtitle: phoneWords.lockWhen,
            trailing: Switch(
              value: locked,
              onChanged: (v) async {
                setState(() => locked = v);
                await (await SharedPreferences.getInstance()).setBool('app-lock', v);
                await AppLock.hideInRecents(v);
              },
            ),
          ),
          Row2(icon: LucideIcons.lock, title: t('Vault'), subtitle: t('Encrypted on this phone'), onTap: () => openVault(context, widget.app)),
          Row2(key: const ValueKey('account-locked'), icon: LucideIcons.folderLock, title: t('Locked folder'), subtitle: t('Photos and videos behind this phone\'s lock'), onTap: () => openLocked(context, widget.app)),
          Row2(icon: LucideIcons.smartphone, title: t('Devices'), subtitle: t('Where you are signed in'), onTap: () => _open(DevicesScreen(api: widget.app.api))),
        ]),
      ]);

  void _appearance() => _subject(t('Appearance'), (_) => [
        RowGroup([
          ValueListenableBuilder(
            valueListenable: themeChoice,
            builder: (_, theme, _) => Row2(icon: LucideIcons.palette, title: t('Style'), subtitle: t(appThemes[theme]!.$1), onTap: _chooseTheme),
          ),
          ValueListenableBuilder(
            valueListenable: startPage,
            builder: (_, page, _) => Row2(key: const ValueKey('account-start-page'), icon: LucideIcons.logIn, title: t('Start page'), subtitle: t('The app opens with: {page}', {'page': _startPages[page]!().$2}), onTap: _chooseStartPage),
          ),
          // What Home shows, next to how the app looks (K1744).
          Row2(key: const ValueKey('account-home'), icon: LucideIcons.layoutDashboard, title: t('Home'), subtitle: t('What it shows, and Mine\'s tiles'), onTap: () => _open(const HomeSettingsScreen())),
          Row2(key: const ValueKey('account-albums'), icon: LucideIcons.bookImage, title: t('Albums'), subtitle: t('Choose what Albums shows'), onTap: () => _open(const AlbumsSettingsScreen())),
        ]),
      ]);

  /// Who is signed in, and for whoever runs the server the way to what it does. How much room is used is on Home.
  Widget _who(BuildContext context) {
    final kb = context.kb, me = widget.app.me;
    return Row(children: [
      Container(
        width: 42,
        height: 42,
        alignment: Alignment.center,
        decoration: BoxDecoration(color: kb.accent, shape: BoxShape.circle),
        child: Text(me.username.isEmpty ? '?' : me.username[0].toUpperCase(), style: context.type.titleLarge?.copyWith(color: kb.onAccent)),
      ),
      const SizedBox(width: 13),
      Expanded(child: Text(me.username, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.headlineSmall)),
      // Someone else's account says nothing of it.
      if (me.isAdmin)
        Tap(
          onTap: () => _open(ServerPage(app: widget.app)),
          label: t('Administration'),
          inkOnTop: true,
          borderRadius: BorderRadius.circular(20),
          child: Container(
            margin: const EdgeInsets.only(left: 10),
            padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
            decoration: BoxDecoration(color: kb.accentSoft, borderRadius: BorderRadius.circular(20)),
            child: Row(mainAxisSize: MainAxisSize.min, children: [
              Text(t('Administration'), style: context.type.labelLarge?.copyWith(color: kb.ink)),
              const SizedBox(width: 6),
              Icon(LucideIcons.chevronRight, size: 14, color: kb.ink),
            ]),
          ),
        ),
    ]);
  }

  @override
  Widget build(BuildContext context) {
    final app = widget.app, monitor = BackupMonitor.instance;
    return Scaffold(
      body: SafeArea(bottom: false, child: ListView(padding: EdgeInsets.fromLTRB(Gap.screen, 14, Gap.screen, navRoom(context) + 20), children: [
        _who(context),
        const SizedBox(height: 16),
        _connection(),
        const SizedBox(height: 18),
        // The app's settings, a subject a row, each saying how it stands. Each group says what it is (the owner,
        // 2026-12-23: a jumble without).
        GroupTitle(t('Settings')),
        RowGroup([
          ListenableBuilder(
            listenable: monitor,
            builder: (_, _) => Row2(
              key: const ValueKey('account-backup'),
              icon: LucideIcons.cloudUpload,
              title: t('Backup'),
              subtitle: !monitor.active ? t('Off') : (monitor.last == null ? t('On') : t('Last backup {when}', {'when': timeAgo(monitor.last!.$1)})),
              onTap: () => _open(BackupScreen(app: app)),
            ),
          ),
          Row2(key: const ValueKey('account-photos'), icon: LucideIcons.images, title: t('Photos'), subtitle: t('Which folders it shows, and memories'), onTap: _photos),
          Row2(key: const ValueKey('account-security'), icon: LucideIcons.shieldCheck, title: t('Security'), subtitle: t('App lock, vault, devices'), onTap: _security),
          Row2(key: const ValueKey('account-appearance'), icon: LucideIcons.palette, title: t('Appearance'), subtitle: t('Theme, start page, and what Home shows'), onTap: _appearance),
          Row2(icon: LucideIcons.hardDrive, title: t('WebDAV'), subtitle: t('Connect file managers and players'), onTap: () => _open(WebDavScreen(app: app))),
        ]),
        const SizedBox(height: 18),
        // Places, not settings: a group of their own. Not on top of My files: that page is for the folders (ADR 0061).
        GroupTitle(t('Your files')),
        RowGroup([
          ListenableBuilder(
            listenable: Listenable.merge([Transfers.instance, monitor, Offline.instance]),
            builder: (context, _) => Row2(icon: LucideIcons.arrowUpDown, title: t('Jobs'), subtitle: TransfersScreen.summary(), onTap: () => TransfersScreen.open(Navigator.of(context, rootNavigator: true))),
          ),
          Row2(icon: LucideIcons.users, title: t('Shared with me'), onTap: () => _open(SharedScreen(api: app.api, app: app))),
          Row2(icon: LucideIcons.link, title: t('Shared links'), onTap: () => _open(LinksScreen(api: app.api))),
          Row2(icon: LucideIcons.download, title: t('On this phone'), onTap: () => _open(SavedScreen(api: app.api, app: app))),
          Row2(icon: LucideIcons.clock, title: t('Recent'), onTap: () => _open(RecentScreen(api: app.api))),
          Row2(icon: LucideIcons.brushCleaning, title: t('Clean up'), onTap: () => _open(CleanupScreen(api: app.api, app: app))),
          Row2(key: const ValueKey('account-rewind'), icon: LucideIcons.history, title: t('Rewind'), onTap: () => _open(RewindScreen(app: app))),
          Row2(icon: LucideIcons.trash2, title: t('Trash'), onTap: () => _open(TrashScreen(api: app.api))),
        ]),
        const SizedBox(height: 18),
        GroupTitle(t('Help')),
        RowGroup([
          logsRow(context),
          Row2(key: const ValueKey('account-help'), icon: LucideIcons.circleHelp, title: t('Help and feedback'), subtitle: t('Report a problem or suggest an idea'), onTap: _help),
          // Which app this is, and a newer one when there is (2026-12-06): asked again with a tap.
          ListenableBuilder(
            listenable: AppUpdate.instance,
            builder: (context, _) {
              final newest = AppUpdate.instance.newest;
              return Row2(
                key: const ValueKey('account-version'),
                icon: newest == null ? LucideIcons.info : LucideIcons.sparkles,
                color: newest == null ? null : context.kb.accent,
                title: t('App version'),
                subtitle: newest != null ? t('{version} is out: tap to download', {'version': newest}) : (appVersion == 'dev' ? t('A development build') : appVersion),
                onTap: _version,
              );
            },
          ),
        ]),
        const SizedBox(height: 14),
        RowGroup([
          Row2(key: const ValueKey('account-removal'), icon: LucideIcons.packageMinus, title: t('Before you remove the app'), subtitle: t('What is only on this phone, and saving it'), onTap: () => _open(RemovalScreen(app: app))),
          Row2(icon: LucideIcons.logOut, title: t('Sign out'), color: context.kb.danger, chevron: false, onTap: app.signOut),
        ]),
      ])),
    );
  }
}

/// Whether Home shows photos of this date in earlier years.
const memoriesKey = 'show-memories';

/// The two addresses of the server, at home and from outside, and which goes first.
class ServerAddresses extends StatefulWidget {
  const ServerAddresses({super.key, required this.app});
  final App app;
  @override
  State<ServerAddresses> createState() => _AddressesState();
}

class _AddressesState extends State<ServerAddresses> {
  late final remote = TextEditingController(text: widget.app.connection.remote);
  late final home = TextEditingController(text: widget.app.connection.home ?? '');
  late Order order = widget.app.connection.order;
  String? note;
  bool busy = false;

  Future<void> _save() async {
    setState(() {
      busy = true;
      note = null;
    });
    final c = widget.app.connection;
    if (order != c.order) await c.setOrder(order);
    // Both are tried, and what is said names the one that does not answer. Away from home the home address
    // cannot answer, and only that was tried: "nothing answers" while the remote one let the app in (the
    // owner, 2026-12-12).
    final h = home.text.trim(), r = remote.text.trim();
    final answer = await Future.wait([h.isEmpty ? Future.value(true) : c.reaches(h), r.isEmpty ? Future.value(true) : c.reaches(r)]);
    await c.setAddresses(remote: remote.text, home: home.text);
    unawaited(armBackup()); // what notices a new photo asks at these
    if (!mounted) return;
    final (homeAnswers, remoteAnswers) = (answer[0], answer[1]);
    if (!remoteAnswers) {
      setState(() {
        busy = false;
        note = homeAnswers ? t('The remote address does not answer right now. It is saved anyway.') : t('Neither address answers right now. They are saved anyway.');
      });
      return;
    }
    final messenger = ScaffoldMessenger.maybeOf(context);
    Navigator.pop(context);
    if (!homeAnswers) messenger?.showSnackBar(noticeBar(t('Saved. The home address answers only on your home network.'), Notice.info));
  }

  @override
  Widget build(BuildContext context) => SingleChildScrollView(
        padding: const EdgeInsets.fromLTRB(20, 10, 20, 20),
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          Text(t('Server addresses'), style: context.type.titleLarge),
          const SizedBox(height: 6),
          Text(t('At home the phone can reach the server directly, which is much faster. Enter that address here, then switch between the two.'), style: context.type.bodySmall),
          const SizedBox(height: 16),
          TextField(controller: home, keyboardType: TextInputType.url, autocorrect: false, decoration: InputDecoration(labelText: t('Home network address'), hintText: 'http://192.168.1.20:8044')),
          const SizedBox(height: 12),
          TextField(controller: remote, keyboardType: TextInputType.url, autocorrect: false, decoration: InputDecoration(labelText: t('Remote address'))),
          const SizedBox(height: 16),
          Text(t('Which goes first'), style: context.type.titleSmall),
          const SizedBox(height: 8),
          SegmentedButton<Order>(
            showSelectedIcon: false,
            segments: [
              ButtonSegment(value: Order.auto, label: Text(t('Automatic'))),
              ButtonSegment(value: Order.home, label: Text(t('At home'))), // the home network, not the Home page (K1303)
              ButtonSegment(value: Order.remote, label: Text(t('Remote'))),
            ],
            selected: {order},
            onSelectionChanged: (s) => setState(() => order = s.first),
          ),
          const SizedBox(height: 6),
          Text(
            switch (order) {
              Order.auto => t('On Wi-Fi the home address is tried first. On mobile data only the remote one is used.'),
              Order.home => t('The home address is used whenever it answers.'),
              Order.remote => t('The remote address is used whenever it answers, the home one only when it does not.'),
            },
            style: context.type.bodySmall,
          ),
          if (note != null) Padding(padding: const EdgeInsets.only(top: 10), child: Text(note!, style: context.type.bodySmall?.copyWith(color: context.kb.warning))),
          const SizedBox(height: 16),
          FilledButton(onPressed: busy ? null : _save, child: Text(t('Save'))),
          if (Platform.isAndroid) const TailnetSettings(),
        ]),
      );
}

/// A small picture of a theme: its background, a panel, and its accent.
class ThemeSwatch extends StatelessWidget {
  const ThemeSwatch(this.colors, {super.key});
  final KB? colors;
  @override
  Widget build(BuildContext context) {
    final c = colors;
    return Container(
      width: 40,
      height: 40,
      clipBehavior: Clip.antiAlias,
      decoration: BoxDecoration(color: c?.bg ?? KB.light.bg, borderRadius: BorderRadius.circular(10), border: Border.all(color: context.kb.line)),
      child: c == null
          ? Row(crossAxisAlignment: CrossAxisAlignment.stretch, children: [const Expanded(child: SizedBox()), Expanded(child: ColoredBox(color: KB.dark.bg))])
          : Align(alignment: Alignment.bottomRight, child: Container(width: 22, height: 22, decoration: BoxDecoration(color: c.raised, borderRadius: const BorderRadius.only(topLeft: Radius.circular(8))), child: Center(child: Container(width: 8, height: 8, decoration: BoxDecoration(color: c.accent, shape: BoxShape.circle))))),
    );
  }
}
