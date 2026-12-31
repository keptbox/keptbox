import 'dart:async';

import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../i18n.dart';
import '../locked.dart' show LockedKeys;
import '../locked_phone.dart';
import '../offline.dart';
import '../phone.dart' show onIOS;
import '../phone_words.dart';
import '../share_in.dart' show platform;
import '../text_drafts.dart';
import '../transfers.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'locked.dart' show backUpLocked, takeOut;
import 'new_text.dart';
import 'phone_files.dart' show SavedScreen;
import 'shell.dart';
import 'transfers_screen.dart';

/// What would go with the app if it were removed from this phone, and the way out for each (ADR 0099; the owner,
/// 2026-12-24). It says that nothing would only after it could look everywhere.
class RemovalScreen extends StatefulWidget {
  const RemovalScreen({super.key, required this.app});
  final App app;
  @override
  State<RemovalScreen> createState() => _RemovalScreenState();
}

class _RemovalScreenState extends State<RemovalScreen> {
  List<LockedCopy>? alone; // of the locked folder, on this phone and nowhere else
  int others = 0; // the same, of accounts not signed in now
  TextDraft? draft;
  bool failed = false, working = false;
  int _asked = 0;

  String get _account => widget.app.me.rootId;

  @override
  void initState() {
    super.initState();
    LockedPhone.instance.addListener(_look);
    _look();
  }

  @override
  void dispose() {
    LockedPhone.instance.removeListener(_look);
    super.dispose();
  }

  Future<void> _look() async {
    final mine = ++_asked;
    try {
      final here = [for (final c in await LockedPhone.instance.of(_account)) if (c.node == null) c];
      final elsewhere = await LockedPhone.instance.aloneElsewhere(_account), text = await TextDraft.latest(_account);
      if (!mounted || mine != _asked) return;
      setState(() {
        alone = here;
        others = elsewhere;
        draft = text;
        failed = false;
      });
    } on Object {
      if (mounted && mine == _asked) setState(() => failed = true); // what could not be looked at is not called safe
    }
  }

  // Out of the locked folder everybody with the phone in hand sees them: the phone's lock is asked, as at its door.
  Future<void> _toGallery() async {
    setState(() => working = true);
    try {
      final keys = LockedKeys(_account);
      if (!await keys.screenLock()) {
        if (mounted) say(context, phoneWords.noLock, kind: Notice.warning);
        return;
      }
      if (!await keys.ask() || !mounted) return;
      await takeOut(context, widget.app.api, [...alone!], _look);
    } finally {
      if (mounted) setState(() => working = false);
    }
  }

  Future<void> _text() async {
    final d = draft!;
    await Navigator.of(context, rootNavigator: true).push(MaterialPageRoute<bool>(
      builder: (_) => NewTextScreen(api: widget.app.api, parent: d.parent, existing: d.node, fromStartup: true, saved: () => Transfers.instance.arrived.value++),
    ));
    if (mounted) await _look();
  }

  @override
  Widget build(BuildContext context) => Scaffold(
        appBar: AppBar(leading: IconButton(tooltip: t('Back'), icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.pop(context)), titleSpacing: 0, title: Text(t('Before you remove the app'))),
        body: ListenableBuilder(
          listenable: Listenable.merge([Transfers.instance, Offline.instance]),
          builder: (context, _) => ListView(padding: EdgeInsets.fromLTRB(Gap.screen, 8, Gap.screen, navRoom(context) + 24), children: _body(context)),
        ),
      );

  List<Widget> _body(BuildContext context) {
    final kb = context.kb, quiet = context.type.bodyMedium?.copyWith(color: kb.muted), here = alone;
    if (failed) {
      return [
        Panel(
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
            Text(t('KeptBox could not look at everything on this phone. Do not remove the app yet.'), style: context.type.bodyLarge),
            const SizedBox(height: 14),
            FilledButton(onPressed: _look, child: Text(t('Try again'))),
          ]),
        ),
      ];
    }
    if (here == null) return const [Padding(padding: EdgeInsets.all(40), child: Center(child: SizedBox.square(dimension: 24, child: CircularProgressIndicator(strokeWidth: 2))))];
    final size = here.fold(0, (sum, c) => sum + c.size), going = here.where((c) => c.wanted).length;
    final sending = Transfers.instance.active.where((x) => x.up).length + Transfers.instance.queued, broken = Transfers.instance.items.where((x) => x.failed && x.up).length, last = Offline.instance.aloneCount;
    final clear = here.isEmpty && others == 0 && draft == null && sending + broken + last == 0;
    return [
      if (clear)
        Panel(
          key: const ValueKey('removal-clear'),
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
            Row(children: [
              Icon(LucideIcons.circleCheck, color: kb.success),
              const SizedBox(width: 12),
              Expanded(child: Text(t('You can remove the app'), style: context.type.titleMedium)),
            ]),
            const SizedBox(height: 10),
            Text(t('Nothing is only in this app. What is on your server and in this phone\'s gallery stays there.'), style: quiet),
            const SizedBox(height: 14),
            if (onIOS)
              Text(t('Hold KeptBox\'s icon on the Home Screen, then choose Remove App.'), style: quiet)
            else
              OutlinedButton(key: const ValueKey('removal-go'), onPressed: () => platform.invokeMethod<void>('openAppPage').catchError((_) {}), child: Text(t('Open its page in the phone\'s settings'))),
          ]),
        )
      else
        Padding(padding: const EdgeInsets.fromLTRB(4, 4, 4, 14), child: Text(t('This would be deleted with the app:'), style: context.type.bodyLarge)),
      if (here.isNotEmpty) ...[
        Panel(
          key: const ValueKey('removal-locked'),
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
            Row(children: [
              Icon(LucideIcons.folderLock, color: kb.text),
              const SizedBox(width: 12),
              Expanded(child: Text(t('Locked folder: {n} only on this phone ({size})', {'n': here.length, 'size': formatSize(size)}), style: context.type.titleMedium)),
            ]),
            if (going > 0) ...[const SizedBox(height: 8), Text(t('{n} on the way to KeptBox', {'n': going}), style: quiet)],
            const SizedBox(height: 14),
            Wrap(spacing: 10, runSpacing: 10, children: [
              if (going < here.length) FilledButton(key: const ValueKey('removal-back-up'), onPressed: working ? null : () => guard(context, () => backUpLocked(here)), child: Text(t('Back up to KeptBox'))),
              OutlinedButton(key: const ValueKey('removal-gallery'), onPressed: working ? null : _toGallery, child: Text(t('Put back in the gallery'))),
            ]),
          ]),
        ),
        const SizedBox(height: 14),
      ],
      if (draft != null || sending + broken + last > 0 || others > 0) ...[
        RowGroup([
          if (last > 0)
            Row2(key: const ValueKey('removal-kept'), icon: LucideIcons.smartphone, title: last == 1 ? t('One file kept on this phone may be the last copy') : t('{n} files kept on this phone may be the last copies', {'n': last}), subtitle: t('No longer found on your server.'), onTap: () => Navigator.push(context, MaterialPageRoute(builder: (_) => SavedScreen(api: widget.app.api, app: widget.app)))),
          if (sending + broken > 0)
            Row2(key: const ValueKey('removal-sending'), icon: LucideIcons.arrowUpDown, title: t('Uploads that have not finished'), subtitle: '${sending + broken}', onTap: () => TransfersScreen.open(Navigator.of(context, rootNavigator: true))),
          if (draft != null) Row2(key: const ValueKey('removal-text'), icon: LucideIcons.fileText, title: t('A text that is not saved'), subtitle: draft!.name.isEmpty ? null : draft!.name, onTap: _text),
          if (others > 0)
            Row2(key: const ValueKey('removal-others'), icon: LucideIcons.users, title: t('Locked folder of another account: {n} only on this phone', {'n': others}), subtitle: t('Sign in with that account to save them.'), chevron: false),
        ]),
        const SizedBox(height: 14),
      ],
      Padding(
        padding: const EdgeInsets.fromLTRB(4, 6, 4, 0),
        child: Text(t('For a new version, install it over this one: nothing is lost that way.'), style: quiet),
      ),
    ];
  }
}
