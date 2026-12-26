import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:keptbox_folders/keptbox_folders.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../api.dart';
import '../folder_backup.dart';
import '../i18n.dart';
import '../phone_folders.dart';
import '../shared_place.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'shell.dart';

/// The folders another phone backed up, to be set up here as they were there (ADR 0110). Each has to be opened once by the
/// person: Android lets no app into a folder by itself.
class OtherPhonePage extends StatefulWidget {
  const OtherPhonePage({super.key, required this.api, required this.phone, required this.onAdded});
  final Api api;
  final OtherPhone phone;
  final Future<void> Function() onAdded;
  @override
  State<OtherPhonePage> createState() => _OtherPhonePageState();
}

class _OtherPhonePageState extends State<OtherPhonePage> {
  final done = <WatchedFolder>{};
  bool busy = false;

  Future<void> _open(WatchedFolder f) async {
    if (busy) return;
    busy = true;
    try {
      final picked = await Folders.pick(at: f.uri);
      if (picked == null || !mounted) return;
      if ((await watchedFolders()).any((x) => x.uri == picked.uri)) {
        if (mounted) say(context, t('This folder is backed up already.'), kind: Notice.warning);
        return;
      }
      final was = phonePlace(f.uri), now = phonePlace(picked.uri);
      if (was != null && now != null && was.toLowerCase() != now.toLowerCase()) {
        if (!mounted) return;
        final sure = await askSure(context, title: t('Use another folder?'), body: t('It was “{was}” on the other phone. You opened “{now}”.', {'was': was, 'now': now}), confirm: t('Use it'));
        if (!sure) return await Folders.forget(picked.uri);
      }
      await addAs(picked, f);
      await widget.onAdded();
      if (mounted) setState(() => done.add(f));
    } on PlatformException {
      if (mounted) say(context, t('Something went wrong'), kind: Notice.error);
    } finally {
      busy = false;
    }
  }

  Future<void> _forget() async {
    final sure = await askSure(context, title: t('Forget these settings?'), body: t('Only what your server knows of these folders’ settings goes. Files stay where they are.'), confirm: t('Forget'));
    if (!sure) return;
    try {
      await widget.api.forgetPhone(widget.phone.id);
      await widget.onAdded();
      if (mounted) Navigator.pop(context);
    } on ApiError catch (e) {
      if (mounted) say(context, e.message, kind: Notice.error);
    }
  }

  @override
  Widget build(BuildContext context) => Scaffold(
        appBar: AppBar(
          leading: IconButton(tooltip: t('Back'), icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.pop(context)),
          titleSpacing: 0,
          title: Text(t('Folders of {phone}', {'phone': widget.phone.name}), overflow: TextOverflow.ellipsis),
        ),
        body: ListView(padding: EdgeInsets.fromLTRB(Gap.screen, 6, Gap.screen, navRoom(context) + 20), children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(6, 2, 6, 14),
            child: Text(t('Android lets KeptBox into a folder only when you open it yourself. Tap each one, then “Use this folder”. Its settings are as they were.'), style: context.type.bodySmall),
          ),
          RowGroup([
            for (final f in widget.phone.folders)
              Row2(
                key: ValueKey('other-${f.uri}'),
                icon: LucideIcons.folder,
                title: f.name,
                subtitle: '${phonePlace(f.uri) ?? f.name} → ${placeText(f.place)}',
                chevron: false,
                trailing: done.contains(f)
                    ? Icon(LucideIcons.circleCheck, size: 20, color: context.kb.success, semanticLabel: t('Is set up'))
                    : Text(t('Open'), style: context.type.labelLarge?.copyWith(color: context.kb.ink)),
                onTap: done.contains(f) ? null : () => _open(f),
              ),
          ]),
          const SizedBox(height: 14),
          RowGroup([Row2(icon: LucideIcons.trash2, title: t('Forget these settings'), chevron: false, onTap: _forget)]),
        ]),
      );
}
