import 'dart:convert';
import 'dart:math';

import 'package:keptbox_folders/keptbox_folders.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'api.dart';
import 'folder_backup.dart';

// The settings of the folders this phone backs up, kept on the server too (ADR 0110): a new phone, or this one after a
// reinstall, offers the same. Android lets no app into a folder by itself, so each has to be opened once by the person.

const _idKey = 'phone-id', _saidKey = 'phone-said', _notNowKey = 'phones-not-now', _nameKey = 'phone-name';

/// After signing out this is another phone: whoever signs in again is offered the folders this one had, and does not
/// take them from the server for having none.
Future<void> forgetPhoneFolders(SharedPreferences p) => Future.wait([_idKey, _saidKey, _notNowKey].map(p.remove));

/// Another phone's folders that are not backed up here.
typedef OtherPhone = ({String id, String name, List<WatchedFolder> folders});

Future<String> _phoneId(SharedPreferences p) async {
  if (p.getString(_idKey) case final known?) return known;
  final random = Random.secure(), id = [for (var i = 0; i < 32; i++) random.nextInt(16).toRadixString(16)].join();
  await p.setString(_idKey, id);
  return id;
}

/// The phone's model, as [Api.device] has it. Only the app itself learns it, when it starts: it is kept for the backups in the background.
Future<String> phoneName() async {
  final p = await SharedPreferences.getInstance();
  final model = RegExp(r'^KeptBox (?:Android|iOS) \((.+); (?:Android|iOS) [^)]+\)$').firstMatch(Api.device)?.group(1);
  if (model == null) return p.getString(_nameKey) ?? Api.device;
  final name = model.length > 100 ? model.substring(0, 100) : model;
  await p.setString(_nameKey, name);
  return name;
}

/// What is said of a folder: what was chosen, not how its backup stands.
Map<String, dynamic> folderSettings(WatchedFolder f) => {
      for (final MapEntry(:key, :value) in f.toJson().entries)
        if (!const {'last', 'cut', 'on', 'over', 'fresh', 'held'}.contains(key)) key: key == 'cleared' ? [0, 0] : value,
    };

/// Says to the server what this phone backs up, if it is not what was said last. What goes into the vault is not said: its
/// places there are nobody's to know. A server from before this has no such thing, and one that does not answer hears it the next time.
Future<void> sayFolders(Api api, String account) async {
  final p = await SharedPreferences.getInstance();
  final folders = [for (final f in await watchedFolders()) if (!f.toVault) folderSettings(f)];
  final name = await phoneName(), now = '$account|$name|${jsonEncode(folders)}', said = p.getString(_saidKey);
  if (said == now || (folders.isEmpty && !(said?.startsWith('$account|') ?? false))) return;
  try {
    final id = await _phoneId(p);
    folders.isEmpty ? await api.forgetPhone(id) : await api.keepPhone(id, name, folders);
  } on Object catch (e) {
    // Whatever is wrong with this, a backup goes on: it is said the next time.
    if (!(folders.isEmpty && e is ApiError && e.status == 404)) return;
  }
  await p.setString(_saidKey, now);
}

String _where(WatchedFolder f) => '${phonePlace(f.uri) ?? f.name}|${f.place}'.toLowerCase();

Future<List<OtherPhone>> _phones(Api api) async {
  final out = <OtherPhone>[];
  for (final phone in await api.phones()) {
    final folders = <WatchedFolder>[];
    for (final f in phone.folders) {
      try {
        folders.add(WatchedFolder.fromJson(f));
      } on TypeError {
        // Written by an app this one does not understand.
      }
    }
    out.add((id: phone.id, name: phone.name, folders: folders));
  }
  return out;
}

/// The phones, and this one before a reinstall, with folders that are not backed up here. None when the server cannot say.
Future<List<OtherPhone>> otherPhones(Api api) async {
  try {
    final p = await SharedPreferences.getInstance(), mine = p.getString(_idKey);
    final here = {for (final f in await watchedFolders()) _where(f)};
    return [
      for (final phone in await _phones(api))
        if (phone.id != mine)
          if ([for (final f in phone.folders) if (!here.contains(_where(f))) f] case final missing when missing.isNotEmpty) (id: phone.id, name: phone.name, folders: missing),
    ];
  } on Object {
    return const []; // no answer, or none this app understands
  }
}

/// Whether to ask by itself about a phone's folders: once, until one says "Not now".
Future<bool> mayOffer(OtherPhone phone) async => !((await SharedPreferences.getInstance()).getStringList(_notNowKey) ?? const []).contains(phone.id);
Future<void> notNow(OtherPhone phone) async {
  final p = await SharedPreferences.getInstance();
  await p.setStringList(_notNowKey, {...?p.getStringList(_notNowKey), phone.id}.toList());
}

/// Backs up the folder that was opened as the other phone did [saved].
Future<List<WatchedFolder>> addAs(PickedFolder picked, WatchedFolder saved) => addFolder(picked, like: saved);

/// A folder that was not gone through yet may go to a place that holds the only copies of what left another phone, or this one
/// before a reinstall: those are never replaced ([WatchedFolder.cleared]).
Future<void> knowCleared(Api api) async {
  final fresh = [for (final f in await watchedFolders()) if (f.lastRun == null && !f.cleared && !f.toVault) f];
  if (fresh.isEmpty) return;
  try {
    final only = {for (final p in await _phones(api)) for (final f in p.folders) if (f.cleared) f.place.toLowerCase()};
    for (final f in fresh) {
      if (only.contains(f.place.toLowerCase())) await foldersCleared(f.uri, 0, 0);
    }
  } on Object {
    // A server from before this has nothing to say, and no answer to this stops a backup.
  }
}
