import 'dart:async';

import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../api.dart';
import '../i18n.dart';
import '../share_in.dart' show platform;
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'files.dart' show ThereAgain, notLoaded;
import 'shell.dart' show App, guard, navRoom;
import '../on_screen_timer.dart';

/// For whoever runs the server: what it is doing by itself, and whether it looks for faces and for text in photos (the
/// owner, 2026-12-23). People, disks, the database and updates are in the browser, each a tap away.
class ServerPage extends StatefulWidget {
  const ServerPage({super.key, required this.app});
  final App app;
  @override
  State<ServerPage> createState() => _ServerPageState();
}

/// How far one of them is.
typedef _Work = ({bool on, bool ready, int read, int photos, Map<String, dynamic>? download});

class _ServerPageState extends State<ServerPage> with ThereAgain {
  _Work? faces, text;
  String model = 'off';
  String? recommended;
  bool older = false; // the server knows nothing of the text in photos
  bool busy = false;
  Timer? _again;

  Api get api => widget.app.api;

  @override
  void initState() {
    super.initState();
    unawaited(loadAgain());
  }

  @override
  Future<void> loadAgain() async {
    try {
      await _look();
    } on Exception catch (e) {
      if (mounted) setState(() => failed = e);
    }
  }

  @override
  void dispose() {
    _again?.cancel();
    super.dispose();
  }

  static _Work _work(Map<String, dynamic> j, {required bool on, required int read}) =>
      (on: on, ready: j['available'] == true, read: read, photos: (j['photos'] as num?)?.toInt() ?? 0, download: j['download'] as Map<String, dynamic>?);
  static bool _going(_Work? w) => w != null && w.on && ('${w.download?['file'] ?? ''}'.isNotEmpty || w.read < w.photos);

  Future<void> _look() async {
    _again?.cancel();
    // Not a record's wait: its error is a bundle of both, which nobody understands, and the page said nothing at all.
    final said = await Future.wait<Map<String, dynamic>?>([
      api.adminFaces(),
      api.adminPhotoText().then<Map<String, dynamic>?>((j) => j, onError: (Object e) => e is ApiError && e.status == 404 ? null : throw e),
    ]);
    if (!mounted) return;
    final f = said[0]!, x = said[1];
    setState(() {
      failed = null;
      model = '${f['model']}';
      recommended = f['recommended'] as String?;
      faces = _work(f, on: model != 'off', read: (f['scanned'] as num?)?.toInt() ?? 0);
      older = x == null;
      text = x == null ? null : _work(x, on: x['on'] == true, read: (x['read'] as num?)?.toInt() ?? 0);
    });
    // Followed while there is something to follow. Without a line it is asked again, and nothing is said each time.
    if (_going(faces) || _going(text)) _follow();
  }

  void _follow() => _again = OnScreenTimer(const Duration(seconds: 5), () => _look().catchError((_) {
        if (mounted) _follow();
      }));

  Future<void> _change(Future<void> Function() what) async {
    setState(() => busy = true);
    await guard(context, () async {
      await what();
      await _look();
    });
    if (mounted) setState(() => busy = false);
  }

  Future<void> _turnText(bool on) async {
    if (on &&
        !await askSure(context,
            title: t('Text in photos'),
            body: '${t('Reads what is written in photos, such as receipts, signs and screenshots, so that search finds them. Everything is read on this server.')}\n\n${t('For languages written with Latin letters. It downloads 13 MB once, uses about 1.5 GB of memory while it reads, and takes hours for a big library.')}',
            confirm: t('Turn on'))) {
      return;
    }
    if (mounted) await _change(() => api.setAdminPhotoText(on));
  }

  Future<void> _chooseFaces() async {
    final to = await showPanel<String>(
      context,
      (c) => SingleChildScrollView(
        child: Padding(
          padding: const EdgeInsets.fromLTRB(Gap.screen, 4, Gap.screen, 16),
          child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
            Text(t('Faces in photos'), style: c.type.titleMedium),
            const SizedBox(height: 10),
            for (final (id, title, about) in [
              ('off', t('Off'), t('No faces are looked for and nothing is downloaded. No memory used for it.')),
              ('light', t('Light (SFace)'), t('Fast and small: about 0.5 GB of memory while new photos are read. Now and then one person shows as two.')),
              ('arcface', t('More accurate (ArcFace)'), t('Better at telling people apart: about 1.2 GB of memory while new photos are read, and 174 MB to download. Slower on a small machine.')),
            ])
              Padding(
                padding: const EdgeInsets.only(bottom: 8),
                child: Semantics(
                  selected: model == id,
                  child: Panel(
                    color: model == id ? c.kb.accentSoft : null,
                    padding: const EdgeInsets.all(14),
                    onTap: () => Navigator.pop(c, id),
                    child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                      Text(title, style: c.type.titleMedium),
                      if (recommended == id) Text(t('Recommended for this server'), style: c.type.labelMedium?.copyWith(color: c.kb.ink)),
                      const SizedBox(height: 2),
                      Text(about, style: c.type.bodySmall),
                    ]),
                  ),
                ),
              ),
          ]),
        ),
      ),
    );
    if (to == null || to == model || !mounted) return;
    final n = faces?.photos ?? 0;
    final (title, body, confirm) = switch (to) {
      'off' => (t('Turn off finding faces?'), t('No more photos are read for faces, and People is empty. Names you gave are kept, for if you turn it on again.'), t('Turn off')),
      'arcface' => (t('Switch to the more accurate model?'), t('Downloads 174 MB once, then reads all {n} photos again in the background. Names you gave stay.', {'n': n}), t('Download and switch')),
      _ when model == 'off' => (t('Turn on finding faces?'), t('Photos are read for faces in the background. Names you gave stay.'), t('Turn on')),
      _ => (t('Switch to the light model?'), t('Reads all {n} photos again in the background. Names you gave stay.', {'n': n}), t('Switch')),
    };
    if (!await askSure(context, title: title, body: body, confirm: confirm) || !mounted) return;
    await _change(() => api.setAdminFaces(to));
  }

  Widget _how(_Work w) {
    final d = w.download, part = '${d?['file'] ?? ''}'.isNotEmpty, why = '${d?['error'] ?? ''}';
    final said = !w.on
        ? t('Off')
        : part
        ? t('Downloading the model: {done} of {total}', {'done': formatSize((d!['done'] as num).toInt()), 'total': formatSize((d['total'] as num).toInt())})
        : why.isNotEmpty
        ? t('It did not work: {why}. It is tried again in a while.', {'why': why})
        : !w.ready
        ? t('Getting ready')
        : w.read < w.photos
        ? t('Working: {n} of {total} photos read', {'n': formatCount(w.read), 'total': formatCount(w.photos)})
        : t('Done: all {n} photos read. New ones are read as they come.', {'n': formatCount(w.photos)});
    final bar = part ? ((d!['total'] as num) > 0 ? (d['done'] as num) / (d['total'] as num) : 0.0) : (_going(w) && w.ready && why.isEmpty ? w.read / w.photos : null);
    return Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
      Text(said, style: context.type.bodySmall?.copyWith(color: w.on && why.isNotEmpty && !part ? context.kb.danger : null)),
      if (bar != null) Padding(padding: const EdgeInsets.only(top: 7, bottom: 2), child: ClipRRect(borderRadius: BorderRadius.circular(3), child: LinearProgressIndicator(value: bar.toDouble(), minHeight: 5))),
    ]);
  }

  void _browser(String at) => platform.invokeMethod('openBrowser', '${api.base}/admin#$at');

  @override
  Widget build(BuildContext context) {
    final faces = this.faces, text = this.text;
    Widget away() => Icon(LucideIcons.externalLink, size: 16, color: context.kb.faint);
    return Scaffold(
      appBar: AppBar(leading: IconButton(tooltip: t('Back'), icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.pop(context)), titleSpacing: 0, title: Text(t('Administration'))),
      body: RefreshIndicator(
        onRefresh: () => guard(context, _look),
        child: ListView(padding: EdgeInsets.fromLTRB(Gap.screen, 6, Gap.screen, navRoom(context) + 20), children: [
          GroupTitle(t('What the server is doing')),
          if (faces == null && failed != null)
            notLoaded(failed!, LucideIcons.server, loadAgain)
          else if (faces == null)
            const Skeleton(height: 150, radius: Gap.radius)
          else
            RowGroup([
              Row2(icon: LucideIcons.scanFace, title: t('Faces in photos'), below: _how(faces), onTap: busy ? null : _chooseFaces),
              Row2(
                icon: LucideIcons.scanText,
                title: t('Text in photos'),
                below: text == null ? Text(older ? t('This server is older than the app. Update it to use this.') : '', style: context.type.bodySmall) : _how(text),
                trailing: text == null ? null : Switch(value: text.on, onChanged: busy ? null : _turnText),
              ),
            ]),
          Padding(padding: const EdgeInsets.fromLTRB(4, 10, 4, 0), child: Text(t('Both are done on your own server. No photo leaves it.'), style: context.type.bodySmall)),
          const SizedBox(height: 18),
          GroupTitle(t('In the browser')),
          RowGroup([
            Row2(icon: LucideIcons.users, title: t('People'), subtitle: t('Accounts and storage limits'), trailing: away(), onTap: () => _browser('people')),
            Row2(icon: LucideIcons.hardDrive, title: t('Storage and backup'), subtitle: t('Disks, and the server\'s nightly backup'), trailing: away(), onTap: () => _browser('storage')),
            Row2(icon: LucideIcons.server, title: t('Server'), subtitle: t('Updates and the database'), trailing: away(), onTap: () => _browser('server')),
          ]),
        ]),
      ),
    );
  }
}
