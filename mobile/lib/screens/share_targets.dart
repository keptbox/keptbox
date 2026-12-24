import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../api.dart';
import '../i18n.dart';
import '../share_in.dart' show platform;
import '../transfers.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'shell.dart' show guard;

typedef SendFiles = Future<void> Function(List<String> items);
typedef PrepareShare = Future<void> Function(SendFiles send, ValueChanged<double> progress, Future<void> dismissed);

Future<void> shareTargets(BuildContext context, List<Node> files, {
  required Future<void> Function()? link,
  required PrepareShare prepare,
  String? note,
  String? linkDisabled,
  Future<bool> Function()? checkLink,
  VoidCallback? members,
  Future<void> Function()? people,
}) async {
  unawaited(Transfers.instance.pruneShares());
  final dismissed = Completer<void>();
  final open = await showPanel<Object>(context, (_) => _Targets(files, link != null, prepare, dismissed.future, note, linkDisabled, checkLink, members, people != null));
  dismissed.complete();
  if (!context.mounted) return;
  if (open == true) await link?.call();
  if (open == _people) await people?.call();
}

/// What the sheet answers when People was chosen: the people picker opens after the sheet has closed.
const _people = 'people';

class _Targets extends StatefulWidget {
  const _Targets(this.files, this.canLink, this.prepare, this.dismissed, this.note, this.linkDisabled, this.checkLink, this.members, this.canPeople);
  final List<Node> files;
  final bool canLink;
  final PrepareShare prepare;
  final Future<void> dismissed;
  final String? note;
  final String? linkDisabled;
  final Future<bool> Function()? checkLink;
  final VoidCallback? members;
  final bool canPeople;
  @override
  State<_Targets> createState() => _TargetsState();
}

/// The apps Android offered last for each kind of file: the sheet shows them at once and asks again quietly
/// (the owner, 2026-12-20: they came a second after the sheet). Kept while the app runs.
final _known = <String, List<Map>>{};

String _kindOf(List<Node> files) =>
    '${files.length > 1}|${(files.map((n) => n.mime ?? n.name.split('.').last.toLowerCase()).toSet().toList()..sort()).join(',')}';

Future<List<Map>?> _ask(List<Node> files) async {
  try {
    final found = await platform.invokeListMethod<Map>('shareTargets', {
      'names': [for (final n in files) n.name],
      'types': [for (final n in files) n.mime],
    });
    if (found != null) _known[_kindOf(files)] = found;
    return found;
  } on PlatformException {
    return null; // the system chooser can still open
  } on MissingPluginException {
    return null; // no Android app list here
  }
}

/// Asks once, early, for the apps that take a photo: the first Share of one has them at once.
Future<void> warmShareTargets() async {
  if (_known.isEmpty) await _ask([Node('warm', 'photo.jpg', false, 1, 'image/jpeg', 0, 0)]);
}

class _TargetsState extends State<_Targets> {
  late final types = {
    'names': [for (final n in widget.files) n.name],
    'types': [for (final n in widget.files) n.mime],
  };
  late List<Map> apps = _known[_kindOf(widget.files)] ?? [];
  double? progress;
  late bool? canLink = widget.checkLink == null ? widget.canLink : null;

  @override
  void initState() {
    super.initState();
    if (widget.files.isNotEmpty) _load();
    if (widget.checkLink case final check?) {
      check().then((own) {
        if (mounted) setState(() => canLink = own);
      });
    }
  }

  Future<void> _load() async {
    final found = await _ask(widget.files);
    if (found != null && mounted) setState(() => apps = found);
  }

  Future<void> _send(String? target) async {
    if (progress != null) return;
    setState(() => progress = 0);
    final ok = await guard(context, () => widget.prepare((items) async {
      if (!mounted || ModalRoute.of(context)?.isCurrent != true) throw const Cancelled();
      await platform.invokeMethod('shareFiles', {...types, 'items': items, 'target': ?target});
    }, (value) {
      if (mounted && ModalRoute.of(context)?.isCurrent == true) setState(() => progress = value);
    }, widget.dismissed));
    if (!mounted) return;
    if (ok && ModalRoute.of(context)?.isCurrent == true) {
      Navigator.pop(context);
    } else {
      setState(() => progress = null);
    }
  }

  @override
  Widget build(BuildContext context) {
    Widget tile(Widget icon, String label, VoidCallback? tap) => InkWell(
      onTap: progress == null ? tap : null,
      child: Column(children: [
        const SizedBox(height: 6),
        SizedBox.square(dimension: 44, child: icon),
        const SizedBox(height: 5),
        Text(label, maxLines: 2, overflow: TextOverflow.ellipsis, textAlign: TextAlign.center, style: context.type.bodySmall),
      ]),
    );
    final linkTile = tile(CircleAvatar(backgroundColor: canLink == true ? context.kb.accentSoft : context.kb.line, child: const Icon(LucideIcons.link)),
      t('Link'), canLink == true ? () => Navigator.pop(context, true) : null);
    return ListView(shrinkWrap: true, padding: const EdgeInsets.symmetric(horizontal: 16), children: [
      Text(t('Share'), style: context.type.titleMedium),
      if (widget.note != null) Text(widget.note!, style: context.type.bodySmall),
      if (canLink == false) Text(widget.linkDisabled ?? t('Only your server files can have a link.'), style: context.type.bodySmall),
      if (progress != null) ...[
        Text(t('Preparing files…')),
        LinearProgressIndicator(value: progress == 0 ? null : progress),
        const SizedBox(height: 24),
      ] else GridView.count(
        shrinkWrap: true, physics: const NeverScrollableScrollPhysics(), crossAxisCount: 4,
        mainAxisExtent: 62 + MediaQuery.textScalerOf(context).scale(40),
        padding: const EdgeInsets.only(top: 12),
        children: [
          if (widget.linkDisabled case final reason?) Tooltip(message: reason, child: linkTile) else linkTile,
          if (widget.canPeople)
            tile(CircleAvatar(backgroundColor: canLink == true ? context.kb.accentSoft : context.kb.line, child: const Icon(LucideIcons.users)),
              t('People'), canLink == true ? () => Navigator.pop(context, _people) : null),
          for (final app in apps)
            tile(app['icon'] is Uint8List ? Image.memory(app['icon'], errorBuilder: (_, _, _) => const Icon(Icons.apps)) : const Icon(Icons.apps),
              app['label'], () => _send(app['target'])),
          if (widget.files.isNotEmpty) tile(const CircleAvatar(child: Icon(LucideIcons.ellipsis)), t('More'), () => _send(null)),
        ],
      ),
      if (widget.members != null && progress == null)
        Material(type: MaterialType.transparency, child: ListTile(leading: const Icon(LucideIcons.users), title: Text(t('Share album')), onTap: widget.members)),
    ]);
  }
}
