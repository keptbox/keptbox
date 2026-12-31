import 'dart:convert';

import 'package:flutter/services.dart' show MissingPluginException;
import 'package:keptbox_folders/keptbox_folders.dart';
import 'package:shared_preferences/shared_preferences.dart';

/// What changed among the phone's photos since a look that went to its end (ADR 0089). The phone counts every change to
/// its photos; a mark is that count as it stood. A run asks for what came after the mark of the last one that left
/// nothing behind, so it looks at one new photo and not through every album, and what a run could not send is among it
/// the next time too.
class PhotoNews {
  const PhotoNews(this.mark, this.changed);

  /// The photos as they are now. Null: this phone cannot say, and every run looks at all of them.
  final String? mark;

  /// The changed ones of each album. Null: all are to be looked at.
  final Map<String, Set<String>>? changed;

  /// Where the phone does not say which album a photo is in: the album is asked.
  static const anyAlbum = '*';

  Set<String> get ids => {...?changed?.values.expand((x) => x)};
}

/// Those of [album] in [changed].
Set<String> changedIn(Map<String, Set<String>> changed, String album) => {...?changed[album], ...?changed[PhotoNews.anyAlbum]};

/// What a look depends on besides the photos: chosen otherwise, all of them are looked at once more.
/// [anew]: how often all were to be looked at again ([lookAnew]).
String lookKey(String rootId, Set<String>? albums, Map<String, String> places, {required bool videos, DateTime? from, int anew = 0}) => jsonEncode([
      rootId,
      if (albums == null) null else [...albums]..sort(),
      [for (final k in places.keys.toList()..sort()) [k, places[k]]],
      videos,
      if (from != null) from.millisecondsSinceEpoch, // none: as it was before there was one, and nothing is looked at anew
      if (anew > 0) 'anew $anew',
    ]);

const _anewKey = 'camera-look-anew';

/// All photos are looked at once more, until a look went to its end: one that is cut off does not count.
Future<void> lookAnew() async {
  final p = await SharedPreferences.getInstance();
  await p.setInt(_anewKey, (p.getInt(_anewKey) ?? 0) + 1);
}

Future<int> looksAnew() async => (await SharedPreferences.getInstance()).getInt(_anewKey) ?? 0;

const _missedKey = 'camera-missed';

/// With those that did not go the last time ([BackupResult.missed]).
Future<PhotoNews> withMissed(PhotoNews news) async {
  final changed = news.changed, saved = (await SharedPreferences.getInstance()).getString(_missedKey);
  if (changed == null || saved == null) return news;
  final missed = jsonDecode(saved) as Map<String, dynamic>;
  return PhotoNews(news.mark, {
    ...changed,
    for (final e in missed.entries) e.key: {...?changed[e.key], ...(e.value as List).cast<String>()},
  });
}

Future<void> saveMissed(Map<String, Set<String>> missed) async {
  final p = await SharedPreferences.getInstance();
  missed.isEmpty ? await p.remove(_missedKey) : await p.setString(_missedKey, jsonEncode({for (final e in missed.entries) e.key: [...e.value]}));
}

/// Asks the phone. [whole]: all are to be looked at, and only the mark is wanted; [week]: also when the last time all were
/// is a week ago, and a charger is on. Tests put their own here.
Future<PhotoNews> Function(String key, Set<String>? albums, {required bool whole, required bool week}) photoNews = (key, albums, {required whole, required week}) async {
  try {
    final now = await Folders.photoNews(key, albums?.toList(), whole: whole, week: week);
    if (now == null) return const PhotoNews(null, null);
    final changed = now['changed'] as Map?;
    return PhotoNews(now['mark'] as String?, changed == null ? null : {for (final e in changed.entries) e.key as String: {...(e.value as List).cast<String>()}});
  } on MissingPluginException {
    return const PhotoNews(null, null);
  } on Exception {
    return const PhotoNews(null, null); // then it looks at all, as it always could
  }
};

/// A look went to its end with nothing left: the next one begins at its mark.
Future<void> Function(PhotoNews news, String key) photosLooked = (news, key) async {
  if (news.mark == null) return;
  try {
    await Folders.photosLooked(news.mark!, key, whole: news.changed == null);
  } on Exception {
    // The next one looks at more than it had to.
  }
};

/// Whether anything changed in [albums] since a run last began, or the phone cannot say. Opening the app asks this
/// instead of looking.
Future<bool> Function(String key, Set<String>? albums) photosChanged = (key, albums) async {
  try {
    return await Folders.photosChanged(key, albums?.toList()) ?? true;
  } on Exception {
    return true;
  }
};
