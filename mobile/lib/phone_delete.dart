import 'dart:async';

import 'package:flutter/material.dart';
import 'package:keptbox_folders/keptbox_folders.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:photo_manager/photo_manager.dart';

import 'api.dart';
import 'free_up_core.dart' show FreeUp;
import 'i18n.dart';
import 'native_cipher.dart';
import 'phone_copies.dart';
import 'pool.dart';
import 'screens/shell.dart' show Notice, say;
import 'ui/theme.dart';
import 'ui/widgets.dart';

/// Deleting from KeptBox and from this phone (K1765, the owner): when what is deleted has its original
/// on this phone, the delete asks once how far it goes. The phone's copy goes to the phone's own trash
/// where Android has one (11 and later), and is deleted for good on older ones, which is said. Deleting
/// in the phone's gallery never deletes in KeptBox: a backup is a copy, not a mirror.
class PhoneDelete {
  static PhoneDelete instance = PhoneDelete(); // tests put their own here

  /// The phone's own copies of these server photos and videos: what the backup sent, and the rest found
  /// by name and size in one look through the phone's list. Asking for each in turn took five minutes for
  /// 2700 photos on the owner's phone.
  Future<Map<String, String>> Function(List<Node> nodes) originals = (nodes) async {
    final out = <String, String>{}, rest = <Node>[];
    for (final n in nodes) {
      final kind = kindOfName(n.name, n.mime ?? '');
      if (n.isDir || (kind != Kind.image && kind != Kind.video)) continue;
      if (await PhoneCopies.instance.knownAsset(n.id) case final asset?) {
        out[n.id] = asset;
      } else {
        rest.add(n);
      }
    }
    if (rest.isEmpty) return out;
    final found = await Folders.findPhotos([for (final n in rest) (n.name, n.size)]);
    final fresh = <String, String>{};
    for (final n in rest) {
      if (found['${n.name}|${n.size}'] case final asset?) fresh[n.id] = asset;
    }
    await PhoneCopies.instance.noteAll(fresh); // known at once the next time
    return out..addAll(fresh);
  };

  /// What is in the phone's file now, read whole, and how long it is. Null if it cannot be read.
  Future<({String sha256, int size})?> Function(String asset) read = (asset) async {
    try {
      final file = await (await AssetEntity.fromId(asset))?.originFile;
      return file == null || !await file.exists() ? null : (sha256: await nativeSha256(file), size: await file.length());
    } on Exception {
      return null; // not called the same, then
    }
  };

  /// Once a look is over: Android may have made copies to read from.
  Future<void> Function() release = PhotoManager.clearFileCache;

  /// Of these, the ones whose phone file KeptBox holds, byte for byte: what was found by name and size may
  /// have been edited on the phone since, or be another photo altogether (the review before the release, 13 #2).
  /// [known]: the server's word for what it wrote down will do, where the phone's trash keeps the file too; without
  /// it the server reads its own copy again. Nothing is the same that could not be looked at.
  Future<Set<String>> same(Api api, List<Node> nodes, Map<String, String> originals, {required bool known, void Function(int done)? onProgress, bool Function()? stop}) async {
    final out = <String>{};
    var batch = <(Node, String)>[], bytes = 0, done = 0;
    Future<void> flush() async {
      if (batch.isEmpty) return;
      final asking = batch;
      batch = [];
      bytes = 0;
      final held = {for (final c in await api.verifyContents([for (final (n, sum) in asking) (sha256: sum, size: n.size)], known: known)) (c.sha256, c.size)};
      out.addAll([for (final (n, sum) in asking) if (held.contains((sum, n.size))) n.id]);
    }

    try {
      await eachAtOnce([for (final n in nodes) if (originals.containsKey(n.id)) n], FreeUp.readers, (n) async {
        final now = await read(originals[n.id]!);
        if (now != null && now.size == n.size) {
          batch.add((n, now.sha256));
          bytes += n.size;
        }
        onProgress?.call(++done);
        if (batch.length >= FreeUp.batchFiles || bytes >= FreeUp.batchBytes) await flush();
      }, stop: stop);
      if (!(stop?.call() ?? false)) await flush();
    } on Exception {
      // The server did not say: the rest stay on the phone.
    }
    try {
      await release();
    } on Exception {
      // Only a saving.
    }
    return out;
  }

  /// Android's version: its trash came with 11 (30).
  Future<int> Function() sdk = () async => (await Folders.phoneState())['sdk'] as int? ?? 0;

  /// Takes these phone files away: to the phone's trash, or for good. How many went; Android asks first.
  Future<int> Function(List<String> assets, bool toTrash) remove = (assets, toTrash) async {
    if (!toTrash) return (await PhotoManager.editor.deleteWithIds(assets)).length;
    final entities = <AssetEntity>[];
    for (final id in assets) {
      if (await AssetEntity.fromId(id) case final e?) entities.add(e);
    }
    return entities.isEmpty ? 0 : (await PhotoManager.editor.android.moveToTrash(entities)).length;
  };
}

/// Of these server files, those whose original is on this phone: server file → phone file.
Future<Map<String, String>> originalsOnPhone(List<Node> nodes) async {
  try {
    return await PhoneDelete.instance.originals(nodes);
  } on Exception {
    return const {}; // not readable here: the delete is KeptBox's alone, as before
  }
}

/// How far a delete goes, when [here] of [all] have their original on this phone: null when it is not
/// to go at all, false for KeptBox only, true for KeptBox and this phone.
Future<bool?> askHowFar(BuildContext context, {required int here, required int all, required bool phoneTrash}) => showPanel<bool>(
      context,
      (c) {
        final kb = c.kb;
        Widget choice(Key key, IconData icon, String title, String detail, bool value, {bool danger = false}) => Material(
              type: MaterialType.transparency,
              child: ListTile(
                key: key,
                leading: Icon(icon, color: danger ? kb.danger : kb.text),
                title: Text(title, style: danger ? TextStyle(color: kb.danger) : null),
                subtitle: Text(detail),
                onTap: () => Navigator.pop(c, value),
              ),
            );
        return SingleChildScrollView(
          child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.start, children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(Gap.screen, 4, Gap.screen, 8),
              child: Text(all == 1 ? t('This one is also on this phone') : t('{n} of these are also on this phone', {'n': here}), style: c.type.titleMedium),
            ),
            choice(const ValueKey('delete-keptbox-only'), LucideIcons.cloud, t('From KeptBox only'), t('In KeptBox\'s trash for 30 days. The originals stay on this phone.'), false),
            choice(
              const ValueKey('delete-both'),
              LucideIcons.smartphone,
              t('From KeptBox and this phone'),
              phoneTrash
                  ? t('Both trashes keep them for 30 days. Android asks once more.')
                  : t('Deleted from this phone for good: this Android has no trash. KeptBox\'s trash keeps them for 30 days.'),
              true,
              danger: true,
            ),
            const SizedBox(height: 8),
          ]),
        );
      },
    );

/// How far a delete goes on the phone: the files to take away after KeptBox's (empty for none), and whether they
/// go to the phone's trash.
typedef HowFar = ({Map<String, String> phone, bool toTrash});

const HowFar _onlyKeptBox = (phone: {}, toTrash: true);

/// [PhoneDelete.same], saying how far it is when that takes a while. Null: the person stopped it.
Future<Set<String>?> _checked(BuildContext context, Api api, List<Node> nodes, Map<String, String> originals, {required bool known}) async {
  final done = ValueNotifier(0), answer = Completer<Set<String>?>();
  final nav = Navigator.of(context, rootNavigator: true);
  Route<void>? shown;
  final soon = Timer(const Duration(milliseconds: 600), () {
    if (!context.mounted) return;
    nav.push(shown = DialogRoute<void>(
      context: context,
      barrierDismissible: false,
      builder: (c) => AlertDialog(
        title: Text(t('Checking that KeptBox holds the same files…')),
        content: ValueListenableBuilder(
          valueListenable: done,
          builder: (_, n, _) => Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.start, children: [
            LinearProgressIndicator(value: n == 0 ? null : n / originals.length, minHeight: 3),
            const SizedBox(height: 10),
            Text('$n / ${originals.length}', style: c.type.bodySmall),
          ]),
        ),
        actions: [TextButton(onPressed: () => Navigator.pop(c), child: Text(t('Cancel')))],
      ),
    ));
    unawaited(shown!.popped.then((_) {
      if (!answer.isCompleted) answer.complete();
    }));
  });
  unawaited(PhoneDelete.instance.same(api, nodes, originals, known: known, onProgress: (n) => done.value = n, stop: () => answer.isCompleted).then((s) {
    if (!answer.isCompleted) answer.complete(s);
  }));
  final same = await answer.future;
  soon.cancel();
  if (shown case final r? when r.isActive) nav.removeRoute(r);
  return same;
}

/// Asks how far, when it must, before a delete: null when the delete is not to happen. Of what others gave to a
/// folder shared with me ([shared]) nothing is asked: my own copies are no business of theirs, nor of that folder's.
Future<HowFar?> beforeDelete(BuildContext context, List<Node> nodes, {required Api api, bool shared = false}) async {
  if (shared || nodes.any((n) => n.ofOthers)) return _onlyKeptBox;
  // Many: said at once, so that the press is seen to have done something (K1765, 2700 photos).
  if (nodes.length > 50) say(context, t('Moving {n} to the trash…', {'n': nodes.length}));
  final originals = await originalsOnPhone(nodes);
  if (originals.isEmpty || !context.mounted) return _onlyKeptBox;
  final toTrash = await PhoneDelete.instance.sdk() >= 30;
  if (!context.mounted) return null;
  final both = await askHowFar(context, here: originals.length, all: nodes.length, phoneTrash: toTrash);
  if (both == null) return null;
  if (!both) return _onlyKeptBox;
  if (!context.mounted) return null;
  final same = await _checked(context, api, nodes, originals, known: toTrash);
  if (same == null || !context.mounted) return null;
  final stay = originals.length - same.length;
  // Said before anything goes: the person chose both, and may want to look first.
  if (stay > 0 && !await askSure(context, title: t('Staying on this phone: {n}', {'n': stay}), body: t('KeptBox could not make sure that it holds the same files. Everything else goes as you chose.'), confirm: t('Delete'), danger: true)) return null;
  return (phone: {for (final e in originals.entries) if (same.contains(e.key)) e.key: e.value}, toTrash: toTrash);
}

/// After KeptBox's delete: the phone's copies of those that went.
Future<void> afterDelete(BuildContext context, HowFar how, Set<String> gone) async {
  final assets = [for (final e in how.phone.entries) if (gone.contains(e.key)) e.value];
  if (assets.isEmpty) return;
  try {
    final went = await PhoneDelete.instance.remove(assets, how.toTrash);
    if (context.mounted && went > 0) say(context, how.toTrash ? t('{n} went to this phone\'s trash.', {'n': went}) : t('{n} deleted from this phone.', {'n': went}), kind: Notice.success);
  } on Exception catch (e) {
    if (context.mounted) say(context, t('Not deleted from this phone: {why}', {'why': '$e'}), kind: Notice.error);
  }
}

/// Moves these to KeptBox's trash in as few requests as can be (K1770): one each, 2900 photos took minutes.
Future<TrashResult> trashAll(Api api, List<Node> nodes) => api.trashMany(nodes);
