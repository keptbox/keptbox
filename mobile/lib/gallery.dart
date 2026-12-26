import 'dart:io';

import 'package:keptbox_folders/keptbox_folders.dart';
import 'package:photo_manager/photo_manager.dart';

import 'phone.dart' show onIOS;
import 'share_in.dart' show platform;

/// Puts a photo or a film into the phone's gallery, the same bytes, and answers which it is there. [path]: the folder it
/// is to lie in, where Android lets it. Tests put their own here.
Future<String?> Function(File file, {required String name, required bool video, required int mtime, String? path}) putInGallery = (file, {required name, required video, required mtime, path}) async {
  // The iPhone's photos have no folders of an app's choice, and a Live Photo is two files there again.
  if (onIOS) return Folders.savePhoto(file.path, name: name, video: video, taken: mtime);
  try {
    await platform.invokeMethod<bool>('mayAddMedia'); // up to Android 9 it asks; with a no the saving below says so
  } on Exception {
    // A question that could not be asked keeps nothing back: the saving itself says what is wrong.
  }
  final date = DateTime.fromMillisecondsSinceEpoch(mtime), usual = video ? 'Movies/KeptBox' : 'Pictures/KeptBox';
  Future<String> save(String path) async {
    final asset = video
        ? await PhotoManager.editor.saveVideo(file, title: name, relativePath: path, creationDate: date)
        : await PhotoManager.editor.saveImageWithPath(file.path, title: name, relativePath: path, creationDate: date);
    // Android keeps no date an app gives a new file, and one that has none inside would stand under today in the gallery:
    // the file itself gets its old one.
    try {
      await platform.invokeMethod<bool>('mediaDated', {'asset': asset.id, 'mtime': mtime});
    } on Exception {
      // The file is there, which is what counts.
    }
    return asset.id;
  }

  // Android lets an app put photos into these folders only; what came from another goes to one of KeptBox's own.
  final may = [...const ['DCIM/', 'Pictures/'], if (video) 'Movies/'].any((path ?? '').startsWith);
  try {
    return await save(may ? path! : usual);
  } on Exception {
    if (!may) rethrow;
    return save(usual);
  }
};
