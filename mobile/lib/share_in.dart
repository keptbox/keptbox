import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'api.dart';
import 'backup_log.dart';
import 'i18n.dart';
import 'pool.dart';
import 'transfers.dart';
import 'ui/theme.dart';
import 'ui/widgets.dart';
import 'vault.dart' show safeName;

/// The native side: MainActivity.kt.
const platform = MethodChannel('keptbox/platform');

class SharedFile {
  SharedFile(this.uri, this.name, {this.size, this.mtime});
  final String uri; // where the sending app holds it: read when it goes, not before
  final String name; // what the sending app calls it: not to be trusted
  final int? size, mtime;
}

/// Reads a shared file where it lies, through the native side.
class SharedData implements UploadData {
  SharedData(this.uri);
  final String uri;
  int? _key, _size;

  Future<void> _open() async {
    if (_key != null) return;
    final Map<dynamic, dynamic> got = (await platform.invokeMethod('sharedOpen', {'uri': uri}))!;
    _key = got['key'];
    _size = got['size'];
  }

  @override
  Future<int> length() async {
    await _open();
    return _size!;
  }

  @override
  Future<List<int>> read(int offset, int count) async {
    await _open();
    return (await platform.invokeMethod<Uint8List>('sharedRead', {'key': _key, 'offset': offset, 'count': count}))!;
  }

  @override
  Future<void> close() async {
    if (_key != null) await platform.invokeMethod('sharedClose', {'key': _key});
    _key = null;
  }
}

class ShareBatch {
  ShareBatch(this.files, {this.onlyText = false, this.unreadable = 0});
  final List<SharedFile> files;
  final bool onlyText; // text, and no files
  final int unreadable; // files the sending app did not let us read
}

Future<ShareBatch> takeShared() async {
  try {
    final Map<dynamic, dynamic>? got = await platform.invokeMethod('takeShared');
    if (got == null) return ShareBatch([]);
    final files = [for (final f in got['files'] as List) SharedFile(f['uri'], f['name'], size: f['size'], mtime: f['mtime'])];
    return ShareBatch(files, onlyText: files.isEmpty && got['text'] == true, unreadable: got['refused'] ?? 0);
  } on MissingPluginException {
    return ShareBatch([]); // not on a phone
  }
}

/// Keeps what went wrong in Dart for the Logs page. The native side does the same.
Future<void> noteError(String text) async {
  await BackupLog.error('the app', text);
  try {
    await platform.invokeMethod('note', text);
  } catch (_) {
    // No screen behind this, as in background work. Writing down an error may never cause one.
  }
}

Future<void> secureScreen(bool on) async {
  try {
    await platform.invokeMethod('secureScreen', on);
  } on MissingPluginException {
    // Not on a phone.
  }
}

const lastPlaceKey = 'share-last-folder';

/// Sends the files into a folder, a few at a time, and says how it went. They show among the transfers.
Future<String> sendShared(Api api, String folder, List<SharedFile> files, {UploadData Function(SharedFile)? open, Set<String> replace = const {}}) async {
  String? trouble;
  await Transfers.instance.queue(files, await uploadWidth(), (f) async {
    try {
      await Transfers.instance.uploadData(api, (open ?? (x) => SharedData(x.uri))(f), folder, name: safeName(f.name), mtime: f.mtime, replace: replace.contains(safeName(f.name)));
    } on ApiError catch (e) {
      trouble ??= e.message;
    } on PlatformException {
      trouble ??= t('Upload failed');
    } on FileSystemException {
      trouble ??= t('Upload failed');
    }
  });
  return trouble ?? t('Shared to KeptBox');
}

/// Any app on the phone can open this share. So nothing goes to the server until the person holding the
/// phone says so, and says where. It shows at once what was shared, whatever its size; the last place
/// used is offered again. [pick] asks for a folder: an id and its path below My files.
Future<String?> receiveShared(BuildContext context, Api api, String rootId, List<SharedFile> files, {required Future<(String, String)?> Function() pick, UploadData Function(SharedFile)? open}) async {
  final p = await SharedPreferences.getInstance();
  final Object? saved = jsonDecode(p.getString(lastPlaceKey) ?? 'null');
  var folder = saved is Map ? saved['id'] as String : rootId, path = saved is Map ? saved['path'] as String : '';
  final known = files.fold<int>(0, (sum, f) => sum + (f.size ?? 0));
  if (!context.mounted) return null;
  var yes = false;
  await showPanel(context, (c) => StatefulBuilder(builder: (c, set) => Padding(
        padding: const EdgeInsets.fromLTRB(22, 2, 22, 14),
        child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          Text(t('Upload to KeptBox'), style: c.type.titleMedium),
          const SizedBox(height: 10),
          for (final f in files.take(5))
            Padding(
              padding: const EdgeInsets.symmetric(vertical: 4),
              child: Row(children: [
                Glyph(kindOfName(f.name, ''), size: 36),
                const SizedBox(width: 12),
                Expanded(child: FileName(f.name, style: c.type.bodyMedium)),
                if (f.size != null) Padding(padding: const EdgeInsets.only(left: 10), child: Text(formatSize(f.size!), style: c.type.bodySmall)),
              ]),
            ),
          if (files.length > 5) Padding(padding: const EdgeInsets.only(top: 4), child: Text(t('and {n} more', {'n': files.length - 5}), style: c.type.bodySmall)),
          if (files.length > 1 && known > 0) Padding(padding: const EdgeInsets.only(top: 4), child: Text(t('{size} in all', {'size': formatSize(known)}), style: c.type.bodySmall)),
          const SizedBox(height: 10),
          Row2(
            icon: LucideIcons.folder,
            title: t('Upload to'),
            subtitle: path.isEmpty ? t('My files') : '${t('My files')} / ${path.replaceAll('/', ' / ')}',
            onTap: () async {
              final to = await pick();
              if (to != null) {
                set(() {
                  folder = to.$1;
                  path = to.$2;
                });
              }
            },
          ),
          const SizedBox(height: 10),
          Row(children: [
            Expanded(child: OutlinedButton(onPressed: () => Navigator.pop(c), child: Text(t('Cancel')))),
            const SizedBox(width: 10),
            Expanded(
              child: FilledButton(
                onPressed: () {
                  yes = true;
                  Navigator.pop(c);
                },
                child: Text(t('Upload')),
              ),
            ),
          ]),
        ]),
      )));
  if (!yes) return null;
  await p.setString(lastPlaceKey, jsonEncode({'id': folder, 'path': path}));
  // The letter edited in another app and shared again: the new one in its place, or beside it.
  final replace = context.mounted ? await askSameNames(context, api, folder, [for (final f in files) safeName(f.name)]) : <String>{};
  if (replace == null) return null;
  return sendShared(api, folder, files, open: open, replace: replace);
}

/// Files going into a folder that has files of those names already: a newer one of the same, or
/// another that happens to be called so. Only the person knows, so they are asked, once for all.
/// The names to replace (the old ones stay as versions), none to keep both, null when cancelled.
Future<Set<String>?> askSameNames(BuildContext context, Api api, String folder, Iterable<String> names) async {
  final List<Node> there;
  try {
    there = await api.children(folder);
  } on ApiError {
    return {}; // the upload will say what is wrong
  }
  final here = {for (final n in there) if (!n.isDir) n.name};
  final same = {for (final n in names) if (here.contains(n)) n};
  if (same.isEmpty || !context.mounted) return {};
  final answer = await showDialog<bool>(
    context: context,
    builder: (c) => AlertDialog(
      title: Text(same.length == 1 ? t('"{name}" is already here', {'name': same.first}) : t('{n} of these files are already here', {'n': same.length})),
      content: Text(t('Replace puts the new one in its place and keeps the old one as an earlier version. Keep both adds the new one beside it under another name.')),
      actions: [
        TextButton(onPressed: () => Navigator.pop(c), child: Text(t('Cancel'))),
        TextButton(onPressed: () => Navigator.pop(c, false), child: Text(t('Keep both'))),
        TextButton(onPressed: () => Navigator.pop(c, true), child: Text(t('Replace'))),
      ],
    ),
  );
  return answer == null ? null : (answer ? same : {});
}
