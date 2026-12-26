import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:keptbox_folders/keptbox_folders.dart' show Folders;
import 'package:photo_manager/photo_manager.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'api.dart';
import 'backup_monitor.dart';
import 'going_up.dart';
import 'i18n.dart';
import 'long_lists.dart';
import 'phone.dart';
import 'phone_copies.dart';
import 'phone_match.dart';
import 'share_in.dart' show platform;

/// What a photo's corner says: only in KeptBox, backed up, on its way, or on this phone alone (a cloud struck
/// through, as other photo apps do it: the owner, 2026-12-20).
enum PhotoBadge { server, onPhone, backedUp, uploading, notBackedUp }

class PhonePhoto extends Node {
  PhonePhoto(this.asset, String name, int size, int date, String mime, this.bucket, int modified, this.video, {super.durationMs})
      : super('phone:$asset', name, false, size, mime, modified, date);
  final String asset, bucket;
  final bool video;

  /// The gallery's own address of it, for handing it to another app. Its path is no use there: Android lets an app hand
  /// over only files of its own by path, and every share of a photo of the phone failed (2026-12-21).
  String get address => 'content://media/external/${video ? 'video' : 'images'}/media/$asset';
}

class PhoneFolder {
  const PhoneFolder(this.id, this.name, this.count, this.covers, {this.madeByPhone = false});
  final bool madeByPhone; // a list of the iPhone's own, such as all the videos: no album anyone made
  final String id, name;
  final int count;
  final List<({String asset, bool video})> covers;
}

typedef FolderCounts = ({int backedUp, int uploading});

class PhotoStatus {
  PhotoStatus(this.links, this.queue, this.chosen, {Map<String, String> assets = const {}, this.gone = const {}})
      : server = {...assets, for (final e in links.entries) e.value.asset: e.key};
  final Map<String, PhotoReceipt> links;
  final Set<String> gone; // no longer on the server: nothing is backed up by them
  final Map<String, String> server;
  final Set<String> queue;
  final Set<String>? chosen;

  static Future<PhotoStatus> read() async {
    final prefs = await SharedPreferences.getInstance();
    await prefs.reload();
    final recent = <String, PhotoReceipt>{};
    for (final line in prefs.getStringList(cameraOldReceiptsKey) ?? const <String>[]) {
      try {
        if (jsonDecode(line) case [String node, String asset, int size]) {
          recent[node] = (asset: asset, size: size);
        }
      } on FormatException {
        // A partial log entry is no receipt.
      }
    }
    // Older builds kept the most recent camera receipts with the backup log.
    for (final line in (prefs.getStringList(cameraRecentKey) ?? const <String>[]).reversed) {
      try {
        final f = SentFile.fromJson(jsonDecode(line));
        if (!f.failed && f.vault == null && f.id != null && f.node != null) {
          recent[f.node!] = (asset: f.id!, size: f.size);
        }
      } on FormatException {
        // A partial log entry is no receipt.
      }
    }
    final live = BackupMonitor.instance.live;
    final enabled = prefs.getBool(enabledKey) ?? false;
    final queue = enabled && live != null && !live.inFolders && !live.looking
        ? await cameraQueue.read()
        : <String>{};
    if (queue.isNotEmpty) queue.removeAll(await RealPhone().sent());
    final chosen = enabled ? prefs.getStringList(albumsKey)?.toSet() : <String>{};
    return PhotoStatus(await PhoneCopies.instance.receipts(recent, keepTrashed: true), queue, chosen, assets: await PhoneCopies.instance.assets(), gone: await PhoneCopies.instance.gone());
  }

  /// The server's file of a photo of the phone, if it is there.
  String? nodeOf(String asset, int size) {
    final id = paired(asset, size);
    return gone.contains(id) ? null : id;
  }

  /// The one it was paired with, there or not.
  String? paired(String asset, int size) {
    final id = server[asset];
    final receipt = links[id];
    return receipt != null && (receipt.size < 0 || receipt.size == size) ? id : null;
  }

  PhotoBadge? assetBadge(String asset, String bucket, int size) {
    if (nodeOf(asset, size) != null) return PhotoBadge.backedUp;
    return (chosen == null || chosen!.contains(bucket)) && queue.contains(asset) ? PhotoBadge.uploading : null;
  }

  PhotoBadge? folderBadge(PhoneFolder folder, FolderCounts? counts) {
    if (counts == null || chosen != null && !chosen!.contains(folder.id)) return null;
    if (counts.uploading > 0) return PhotoBadge.uploading;
    return folder.count > 0 && counts.backedUp == folder.count ? PhotoBadge.backedUp : null;
  }

  int? _size(String asset) => links[server[asset]]?.size;
}

// A progress update can be just a few more bytes. Refresh only when the set
// of files changes, including uploads made by a background worker.
//
// With thousands of photos a refresh reads and sorts all of them again. After every file of a backup that kept the app
// at work without a pause, and it stood still under the finger (the owner, 2026-12-22). So the first change shows at
// once, those after it together, and the app has at least nine tenths of the time for itself. The end of a run shows at once.
class PhotoWatch {
  static const least = Duration(seconds: 2), most = Duration(seconds: 20);
  Object? _last;
  Future<void> Function()? changed;
  Timer? _later;
  bool _busy = false, _again = false;
  void start(Future<void> Function() callback) {
    changed = callback;
    _last = _signature;
    BackupMonitor.instance.addListener(_check);
    PhoneMatch.instance.joined.addListener(_check);
  }

  Object get _signature {
    final b = BackupMonitor.instance, l = b.live;
    return (b.enabled, b.photoAlbums, l?.looking, l?.inFolders, l?.total, l?.done, l?.sent,
        l?.files.map((f) => f.key).join(','), b.recent.firstOrNull?.at, PhoneMatch.instance.joined.value);
  }

  void _check() {
    final now = _signature;
    if (now == _last) return;
    _last = now;
    _again = true;
    if (BackupMonitor.instance.live == null) {
      _later?.cancel();
      _later = null;
    }
    if (_later == null) _go();
  }

  Future<void> _go() async {
    if (_busy) return; // it looks once more when it is done
    _busy = true;
    _again = false;
    final took = Stopwatch()..start();
    try {
      await changed?.call();
    } finally {
      _busy = false;
      if (changed != null) {
        final rest = took.elapsed * 9;
        final over = _again && BackupMonitor.instance.live == null;
        _later?.cancel();
        _later = Timer(over ? Duration.zero : rest < least ? least : rest > most ? most : rest, () {
          _later = null;
          if (_again) _go();
        });
      }
    }
  }

  void dispose() {
    changed = null;
    _later?.cancel();
    _later = null;
    BackupMonitor.instance.removeListener(_check);
    PhoneMatch.instance.joined.removeListener(_check);
  }
}

class PhoneLibrary {
  static PhoneLibrary instance = PhoneLibrary();

  /// An iPhone answers through the plugin, which is there in the background too: its backup asks the same (ADR 0088).
  MethodChannel get _phone => onIOS ? Folders.channel : platform;

  Future<bool> access({bool ask = false}) async {
    if (!Platform.isAndroid && !onIOS) return false;
    try {
      if (ask) {
        await askForPhotos(const PermissionRequestOption());
      }
      return await _phone.invokeMethod<bool>('mediaAccess') ?? false;
    } on Exception {
      return false;
    }
  }

  Future<List<PhoneFolder>> folders() async {
    final rows = await _phone.invokeListMethod<List>('mediaFolders') ?? const [];
    return [
      for (final [String id, String name, int count, List covers, ...more] in rows)
        PhoneFolder(id, name, count, [
          for (final [String asset, bool video] in covers) (asset: asset, video: video),
        ], madeByPhone: more.firstOrNull == true),
    ];
  }

  Future<Map<String, FolderCounts>> folderCounts(PhotoStatus status, {
    PhotoStatus? previous, Map<String, FolderCounts> counts = const {},
  }) async {
    final candidates = {...?previous?.server.keys, ...?previous?.queue, ...status.server.keys, ...status.queue};
    final changes = <List<Object?>>[];
    for (final asset in candidates) {
      final oldSize = previous?._size(asset), size = status._size(asset);
      final wasQueued = previous?.queue.contains(asset) ?? false, queued = status.queue.contains(asset);
      if (oldSize != size || wasQueued != queued) changes.add([asset, oldSize, wasQueued, size, queued]);
    }
    if (changes.isEmpty) return counts;
    final deltas = await _phone.invokeMapMethod<String, List>('mediaFolderCounts', {'changes': changes}) ?? const {};
    return {
      ...counts,
      for (final MapEntry(key: folder, value: [int backedUp, int uploading]) in deltas.entries)
        folder: (backedUp: (counts[folder]?.backedUp ?? 0) + backedUp, uploading: (counts[folder]?.uploading ?? 0) + uploading),
    };
  }

  Future<Map<String, dynamic>> said(PhonePhoto photo) async => await _phone.invokeMapMethod<String, dynamic>('mediaDetails', {
    'id': photo.asset, 'video': photo.video,
  }) ?? const {};

  Future<(PhotoDetails, String?)> details(PhonePhoto photo) async {
    final info = await said(photo);
    return (PhotoDetails.fromJson(info), info['folder'] as String?);
  }

  /// The photos and videos in each album, by the album's id, all in one question. Null where the phone cannot say it so:
  /// on an iPhone one can be in several albums.
  Future<Map<String, List<int>>?> inAlbums() async {
    try {
      return onIOS ? null : await _phone.invokeMapMethod<String, List<int>>('mediaAlbums');
    } on Exception {
      return null;
    }
  }

  Future<Map<String, int>> present(List<String> ids) async {
    if (ids.isEmpty) return {};
    return await _phone.invokeMapMethod<String, int>('mediaPresent', {'ids': ids}) ?? {};
  }

  /// What the phone itself says of when each was last written to: other words, and something was.
  Future<Map<String, String>> touched(List<String> ids) async {
    if (ids.isEmpty) return {};
    return await _phone.invokeMapMethod<String, String>('mediaTouched', {'ids': ids}) ?? {};
  }

  Future<List<PhonePhoto>> page(bool video, String? album, PhonePhoto? last, int limit) => _rows(video, album, last, limit);

  /// On an iPhone: those of [ids] that are in the album.
  Future<List<PhonePhoto>> some(bool video, String album, List<String> ids) => _rows(video, album, null, 500, ids);

  Future<List<PhonePhoto>> _rows(bool video, String? album, PhonePhoto? last, int limit, [List<String>? ids]) async {
    final rows = await _phone.invokeListMethod<List>('mediaPage', {
      'video': video, 'album': album, 'before': last?.mtime, 'last': last?.asset, 'limit': limit, 'ids': ?ids,
    });
    return [
      for (final r in rows ?? const [])
        PhonePhoto(r[0], r[1], r[2], r[3], r[4], r[5], r[6], video, durationMs: r.length > 7 && r[7] > 0 ? r[7] : null),
    ];
  }

  /// The photo itself, or null: gone, or not to be read any more.
  Future<File?> file(PhonePhoto photo) async {
    try {
      return await phoneFile(photo.asset);
    } on Exception {
      return null;
    }
  }

  /// On an iPhone: the whole picture, this long on its longer side, for a server that cannot read the photo itself.
  Future<Uint8List?> picture(String asset, int edge) => _phone.invokeMethod<Uint8List>('mediaThumb', {'id': asset, 'whole': edge});

  Future<Uint8List?> thumbnail(String asset, bool video) async {
    try {
      final image = await _phone.invokeMethod<Uint8List>('mediaThumb', {'id': asset, 'video': video});
      if (image != null || onIOS) return image;
      // Older Android versions use the photo manager's thumbnail path.
      return await AssetEntity(id: asset, typeInt: video ? 2 : 1, width: 0, height: 0)
          .thumbnailDataWithSize(const ThumbnailSize.square(320));
    } on Exception {
      return null;
    }
  }
}

class PhoneThumb extends StatefulWidget {
  const PhoneThumb(this.asset, this.video, {super.key, this.whole = false});
  final bool whole; // all of it on black, as in the viewer; else it fills its square
  final String asset;
  final bool video;
  @override
  State<PhoneThumb> createState() => _PhoneThumbState();
}

class _PhoneThumbState extends State<PhoneThumb> {
  late final picture = PhoneLibrary.instance.thumbnail(widget.asset, widget.video);

  @override
  Widget build(BuildContext context) => FutureBuilder(
    future: picture,
    builder: (_, snap) => snap.hasData
        ? Image.memory(snap.data!, fit: widget.whole ? BoxFit.contain : BoxFit.cover)
        : widget.whole ? const SizedBox() : const ColoredBox(color: Colors.black12),
  );
}

/// The corner of a photo of this phone: how far it is on its way up, while it goes, and [badge] otherwise. It listens
/// by itself and draws only itself, and only when its own figure is another one.
class GoingUpCorner extends StatefulWidget {
  const GoingUpCorner(this.asset, this.badge, {super.key, this.scale = 1});
  final String asset;
  final PhotoBadge badge;
  final double scale;
  @override
  State<GoingUpCorner> createState() => _GoingUpCornerState();
}

class _GoingUpCornerState extends State<GoingUpCorner> {
  final _news = Listenable.merge([GoingUp.instance, BackupMonitor.instance]);
  late (int?, PhotoBadge) _shown = _look();

  (int?, PhotoBadge) _look() {
    final up = GoingUp.instance, part = up.part(widget.asset);
    return up.isThrough(widget.asset)
        ? (null, PhotoBadge.backedUp)
        : part != null
            ? ((part * 100).floor(), PhotoBadge.uploading)
            : (null, up.waits(widget.asset) ? PhotoBadge.uploading : widget.badge);
  }

  void _check() {
    final now = _look();
    if (now != _shown) setState(() => _shown = now);
  }

  @override
  void initState() {
    super.initState();
    _news.addListener(_check);
  }

  @override
  void didUpdateWidget(GoingUpCorner old) {
    super.didUpdateWidget(old);
    _shown = _look();
  }

  @override
  void dispose() {
    _news.removeListener(_check);
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final (percent, badge) = _shown;
    if (percent == null) return badgeCorner(badge, scale: widget.scale);
    final size = max(16.0, 24 * widget.scale);
    const shade = [Shadow(blurRadius: 3, color: Colors.black87), Shadow(blurRadius: 8, color: Colors.black45)];
    return PositionedDirectional(
      bottom: 5 * widget.scale,
      end: 5 * widget.scale,
      child: Semantics(
        label: '$percent%',
        excludeSemantics: true,
        child: Row(key: const ValueKey('going-up'), mainAxisSize: MainAxisSize.min, children: [
          // From five across there is no room for the figure.
          if (widget.scale >= .9) Text('$percent%', style: const TextStyle(color: Colors.white, fontSize: 11, fontWeight: FontWeight.w600, shadows: shade)),
          SizedBox(width: 4 * widget.scale),
          Container(
            width: size,
            height: size,
            padding: EdgeInsets.all(max(1.5, 2.5 * widget.scale)),
            decoration: const BoxDecoration(shape: BoxShape.circle, color: Colors.black54), // under the ring too: seen on a white wall
            child: CircularProgressIndicator(value: percent / 100, strokeWidth: max(2, 3 * widget.scale), color: Colors.white, backgroundColor: Colors.white24),
          ),
        ]),
      ),
    );
  }
}

/// On the picture itself, with a shadow and no disc around it: the room that took is the cloud's (the owner,
/// 2026-12-21). Never too small to read.
Widget badgeCorner(PhotoBadge badge, {double scale = 1}) => PositionedDirectional(
  bottom: 4 * scale, end: 4 * scale,
  key: ValueKey(badge),
  child: Icon(switch (badge) {
      PhotoBadge.server => Icons.cloud_outlined,
      PhotoBadge.onPhone => Icons.smartphone,
      PhotoBadge.backedUp => Icons.cloud_done_outlined,
      PhotoBadge.uploading => Icons.arrow_upward,
      PhotoBadge.notBackedUp => Icons.cloud_off_outlined,
    }, size: max(10, 18 * scale), color: Colors.white, shadows: const [Shadow(blurRadius: 3, color: Colors.black87), Shadow(blurRadius: 8, color: Colors.black45)], semanticLabel: switch (badge) {
      PhotoBadge.server => t('Only in KeptBox'),
      PhotoBadge.onPhone => t('On this phone'),
      PhotoBadge.backedUp => t('Backed up'),
      PhotoBadge.uploading => t('Waiting to upload or uploading'),
      PhotoBadge.notBackedUp => t('Not backed up'),
    }),
);
