import 'pool.dart';
import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';
import 'dart:math';
import 'dart:ui' show Rect;

import 'package:http/http.dart' as http;

import 'aside.dart';
import 'chores.dart';
import 'i18n.dart';
import 'names.dart';
import 'patience.dart';
import 'works.dart';

/// A file may not go on over the network there is now: it needs Wi-Fi ([why] 'wifi'), or it would go over the
/// limit on mobile data ('data').
class NeedsWifi implements Exception {
  const NeedsWifi(this.why);
  final String why;
}

/// Someone stopped a download. Nothing went wrong, so nothing is said.
class Cancelled implements Exception {
  const Cancelled();
}

/// What one may do in a folder shared with one, besides looking (K712). In one's own files, everything.
class Rights {
  const Rights({this.add = true, this.change = true, this.delete = true});
  factory Rights.fromJson(Map j) => Rights(add: j['can_add'] != false, change: j['can_change'] != false, delete: j['can_delete'] ?? j['can_change'] ?? true);
  final bool add, change, delete;
  static const all = Rights();
}

/// Folders left out of a list, and the disk each is on.
typedef Exclusions = ({List<Node> folders, Map<String, String> disks});

/// A folder Photos could be kept to (2026-12-05): its photos and videos say when they were taken, as a
/// camera's do and a program's pictures do not. [path] is the names of the folders above it from the top,
/// [above] their IDs; [items] the photos and videos in it and below it, [dated] those with a date.
typedef FolderSuggestion = ({Node node, List<String> path, List<String> above, int items, int dated});

/// Whether this can be the id of a file or a folder: what another app hands over is looked at first.
bool isNodeId(String id) => RegExp(r'^[A-Za-z0-9_-]{1,64}$').hasMatch(id);

/// One that did not go to the trash, and why (the message is already in the person's language).
typedef Refused = ({String id, String code, String message});

/// What a many to the trash did: the IDs that went, and those that did not.
typedef TrashResult = ({Set<String> trashed, List<Refused> refused});

/// What many at once did (K1774): the IDs that went, those that did not, and the nodes as they are now
/// where the server says (none from a server that does them one at a time).
typedef ManyResult = ({Set<String> done, List<Refused> refused, List<Node> nodes});

/// What the server says of a move or a copy: how far it is, or once it is over what went and what did not (ADR 0104).
/// [went]: how many, where each is not named ([many]), as of photos put in order.
typedef WorkAnswer = ({ServerWork? work, ManyResult many, int went});

/// How many photos would go where, and how much would stay or be copied (ADR 0107).
class ArrangePlan {
  ArrangePlan.fromJson(Map j)
      : files = _sum(j, 'files'),
        unknown = _sum(j, 'unknown'),
        across = _sum(j, 'across'),
        unsaid = [for (final f in j['folders'] ?? const []) f['unsaid']].contains(null) ? null : _sum(j, 'unsaid'),
        then = [for (final f in j['then'] ?? const []) (into: '${f['into']}', path: '${f['path']}', files: f['files'] as int, stay: f['stay'] as int, now: f['now'] as int?)],
        shared = [for (final f in j['folders'] ?? const []) if (f['shared'] == true && (f['files'] ?? 0) > 0) f].length,
        examples = [for (final e in j['examples'] ?? const []) (from: '${e['from']}', to: '${e['to']}')];
  final int files, unknown, across, shared;

  /// Of how many no phone has said which album they are of. Null: the server is from before it could be told.
  final int? unsaid;

  /// The folders as they would be, below the one everything goes [into], with how many of theirs stay where they are and how
  /// many lie there now (null: a server that does not say it). One with no files is emptied.
  final List<({String into, String path, int files, int stay, int? now})> then;
  final List<({String from, String to})> examples;
  static int _sum(Map j, String of) => [for (final f in j['folders'] ?? const []) (f[of] ?? 0) as int].fold(0, (a, b) => a + b);
}

class ApiError implements Exception {
  ApiError(this.status, this.code, this.message);
  final int status;
  final String code;
  final String message;
  @override
  String toString() => message;
}

class PhotoPlace {
  PhotoPlace(this.id, this.rev, this.lat, this.lon);
  final String id;
  final int rev;
  final double lat, lon;
}

/// How a song is written down (issue #4). What the file does not say is 0.
class SongSound {
  const SongSound(this.format, {this.rate = 0, this.bits = 0, this.bitrate = 0});
  final String format;
  final int rate, bits, bitrate; // samples a second; bits of a sample, where all of the sound was kept; bits a second, where not

  static SongSound? of(Object? j) => j is Map && j['format'] is String ? SongSound(j['format'] as String, rate: j['sample_rate'] as int? ?? 0, bits: j['bits'] as int? ?? 0, bitrate: j['bitrate'] as int? ?? 0) : null;
}

class PhotoDetails {
  const PhotoDetails({
    this.takenAt, this.width, this.height, this.make, this.model, this.lens,
    this.iso, this.fNumber, this.exposureTime, this.focalLength, this.focalLength35mm,
    this.lat, this.lon, this.durationMs, this.text, this.sound,
  });

  factory PhotoDetails.fromJson(Map<String, dynamic> j) => PhotoDetails(
    takenAt: j['taken_at'] as int?,
    width: j['width'] as int?,
    height: j['height'] as int?,
    make: j['make'] as String?,
    model: j['model'] as String?,
    lens: j['lens'] as String?,
    iso: j['iso'] as int?,
    fNumber: (j['f_number'] as num?)?.toDouble(),
    exposureTime: (j['exposure_time'] as num?)?.toDouble(),
    focalLength: (j['focal_length'] as num?)?.toDouble(),
    focalLength35mm: j['focal_length_35mm'] as int?,
    lat: (j['lat'] as num?)?.toDouble(),
    lon: (j['lon'] as num?)?.toDouble(),
    durationMs: j['duration_ms'] as int?,
    text: j['text'] as String?,
    sound: SongSound.of(j['sound']),
  );

  final int? takenAt, width, height, iso, focalLength35mm, durationMs;
  final String? make, model, lens;
  final String? text; // read in the picture on the server (ADR 0071)
  final SongSound? sound; // of a song, and then nothing else
  final double? fNumber, exposureTime, focalLength, lat, lon;
}

/// A person found in one's photos (ADR 0039).
class FacePerson {
  FacePerson(this.id, this.name, {this.faces = 0, this.photos = 0, this.cover = '', this.hidden = false});
  factory FacePerson.fromJson(Map<String, dynamic> j) =>
      FacePerson(j['id'], j['name'] ?? '', faces: j['faces'] ?? 0, photos: j['photos'] ?? 0, cover: j['cover_face_id'] ?? '', hidden: j['hidden'] == true);
  final String id, name, cover;
  final int faces, photos;
  final bool hidden;
}

/// An album as the server says it (ADR 0034).
class ServerAlbum {
  ServerAlbum(this.id, this.name, this.owner, {this.music = false, this.mine = false, this.canAdd = false, this.count = 0, this.coverId, this.covers, this.members = 0, this.updatedAt = 0});
  factory ServerAlbum.fromJson(Map<String, dynamic> j) => ServerAlbum(j['id'], j['name'], AlbumMember.fromJson(j['owner']),
      music: j['kind'] == 'music', mine: j['mine'] == true, canAdd: j['can_add'] == true, count: j['count'] ?? 0, coverId: j['cover_id'], covers: (j['covers'] as List?)?.cast<String>(), members: j['members'] ?? 0, updatedAt: j['updated_at'] ?? 0);
  final String id, name;
  final AlbumMember owner;
  final bool mine, canAdd;
  final bool music; // an album of songs (ADR 0094)

  final int count, members, updatedAt;
  final String? coverId;
  final List<String>? covers;

  List<String> get coverItems => covers ?? [?coverId];

  /// The album's thumbnail route also works for covers belonging to other members.
  String coverUrl(Api api, String item, {int size = 512}) => '${api.base}/api/v1/albums/$id/items/$item/thumbnail?size=$size&v=$updatedAt';
}

class AlbumMember {
  AlbumMember(this.id, this.username, this.displayName, {this.canAdd = false});
  factory AlbumMember.fromJson(Map<String, dynamic> j) => AlbumMember(j['id'], j['username'] ?? '', j['display_name'] ?? '', canAdd: j['can_add'] == true);
  final String id, username, displayName;
  final bool canAdd;
  String get name => displayName.isEmpty ? username : displayName;
}

class Person {
  const Person(this.username, this.displayName);
  final String username, displayName;
}

class Node {
  Node(this.id, this.name, this.isDir, this.size, this.mime, this.rev, this.mtime, {this.parentId, this.trashedAt, this.durationMs, this.takenAt, this.thumbhash, this.editedFrom, this.favorite = false});
  factory Node.fromJson(Map<String, dynamic> j) =>
      Node(j['id'], j['name'], j['kind'] == 'dir', j['size'] ?? 0, j['mime'], j['rev'] ?? 0, j['mtime'] ?? 0, parentId: j['parent_id'], trashedAt: j['trashed_at'], durationMs: j['duration_ms'], takenAt: j['taken_at'], favorite: j['favorite'] == true, thumbhash: j['thumbhash'], editedFrom: j['edited_from'])
        ..sizeOld = j['size_old'] == true
        ..ofOthers = j['of_others'] == true
        ..sharedBy = j['shared_by']
        ..album = j['album']
        ..song = j['song'] is Map ? SongInfo.fromJson(Map<String, dynamic>.from(j['song'] as Map)) : null
        ..was = j['was']
        ..ownershipUnknown = j['ownership_unknown'] == true;
  /// As the server says it, so that a list can be kept and read back.
  Map<String, dynamic> toJson() => {'id': id, 'name': name, 'kind': isDir ? 'dir' : 'file', 'size': size, 'mime': mime, 'rev': rev, 'mtime': mtime, 'parent_id': parentId, 'trashed_at': trashedAt, 'duration_ms': durationMs, 'taken_at': takenAt, if (favorite) 'favorite': true, if (thumbhash != null) 'thumbhash': thumbhash, 'edited_from': ?editedFrom, if (ofOthers) 'of_others': true, 'shared_by': ?sharedBy, 'album': ?album, if (ownershipUnknown) 'ownership_unknown': true, 'song': ?song?.toJson()};
  final String id, name;
  final bool isDir;
  final int size, rev, mtime;
  final String? mime, parentId;
  final int? trashedAt;
  final bool favorite; // as the list said: Favorites knows what was tapped since

  /// How long a video runs, when the server has read it.
  final int? durationMs;

  /// When it was taken, as the file says; EXIF has no time zone, so it is read as written.
  final int? takenAt;

  /// Of a photo edited on the server: how long it was as it came (ADR 0066).
  final int? editedFrom;

  /// Whether the phone's file of [bytes] can be this one, as it is or as it came: an edit leaves the phone's copy as it was.
  bool isOf(int bytes) => bytes == size || bytes == editedFrom;

  /// A very small picture of it, to draw at once while the preview comes.
  final String? thumbhash;

  /// A folder's size of before the last change: the server is working out the new one.
  bool sizeOld = false;

  /// The same with this size.
  Node sized(int bytes) => Node.fromJson({...toJson(), 'size': bytes});

  /// The ID it had before it was moved to another disk, in that move's answer: there it is a new item.
  String? was;

  /// Only on this side: whose folder this is, when someone shared it and I keep it in My files (K908).
  String? sharedBy;

  /// Only on this side: the disk it shows, among the folders of My files (ADR 0137). It is opened and shared there;
  /// whoever runs the server names it and takes it away.
  Disk? disk;

  /// Whether it is mine to choose, move and delete: not someone else's folder kept in My files, nor a disk.
  bool get mine => sharedBy == null && disk == null;

  /// Only on this side: opened from a folder someone shared with me, so it is theirs.
  bool ofOthers = false;

  /// Only on this side: someone else's photo in an album I am in (K301, ADR 0034). It opens through the
  /// album's own routes, never as a node, and nothing that would change the file is offered.
  String? album;
  bool get canOwnLink => !ofOthers && sharedBy == null && album == null;

  /// Only on this side: it lies in the locked folder (ADR 0064) and opens through that folder's own routes. No copy
  /// of it is looked for or left on this phone.
  bool locked = false;

  /// What a music file says about itself, in the list of all the songs (ADR 0077).
  SongInfo? song;

  /// Some lists include shared folders without saying which items are mine.
  bool ownershipUnknown = false;
  /// [when] as a number: making a DateTime for each of tens of thousands is felt.
  int get whenMs => takenAt ?? mtime;
  DateTime get when => takenAt != null ? DateTime.fromMillisecondsSinceEpoch(takenAt!, isUtc: true) : DateTime.fromMillisecondsSinceEpoch(mtime);
  /// The last two are an iPhone's: the server has their picture from the phone that sent them (ADR 0088).
  bool get isImage => const ['image/jpeg', 'image/png', 'image/gif', 'image/webp', 'image/bmp', 'image/heic', 'image/heif'].contains(mime);
}

/// What a music file says about itself, and the name of the folder it lies in for one that says nothing.
class SongInfo {
  SongInfo.fromJson(Map<String, dynamic> j)
      : title = j['title'] ?? '',
        artist = j['artist'] ?? '',
        album = j['album'] ?? '',
        by = j['album_artist'] ?? '',
        folder = j['folder'] ?? '',
        track = j['track'] ?? 0,
        disc = j['disc'] ?? 0,
        year = j['year'] ?? 0,
        cover = j['cover'] == true,
        length = Duration(milliseconds: j['duration_ms'] ?? 0);
  final String title, artist, album, by, folder; // by: whose album it is
  final int track, disc, year;
  final bool cover; // the file has a picture: its thumbnail
  final Duration length; // nought where it is not known
  Map<String, dynamic> toJson() => {
        if (title.isNotEmpty) 'title': title,
        if (artist.isNotEmpty) 'artist': artist,
        if (album.isNotEmpty) 'album': album,
        if (by.isNotEmpty) 'album_artist': by,
        if (folder.isNotEmpty) 'folder': folder,
        if (track > 0) 'track': track,
        if (disc > 0) 'disc': disc,
        if (year > 0) 'year': year,
        if (cover) 'cover': true,
        if (length > Duration.zero) 'duration_ms': length.inMilliseconds,
      };
}

/// An item as it was at a date (Rewind).
typedef RewindItem = ({Node node, String? version, bool trashed});
typedef FileVersion = ({String id, int rev, int size, int at});

/// One of several files with the same content, and the folder it is in.
typedef DuplicateCopy = ({Node node, String folder});

/// One month of the photo list, as the server gave it.
typedef ListedMonth = ({String month, String tag, List<Node> items});

class DuplicateGroup {
  DuplicateGroup(this.size, this.wastedBytes, this.copies);
  final int size, wastedBytes;
  final List<DuplicateCopy> copies; // the first to arrive first
  String get key => copies.first.node.id;
}

class Duplicates {
  Duplicates(this.groups, this.total, this.wastedBytes);
  factory Duplicates.fromJson(Map<String, dynamic> j) => Duplicates(
        [
          for (final g in j['groups'] as List) DuplicateGroup(g['size'], g['wasted_bytes'], [for (final c in g['copies'] as List) (node: Node.fromJson(c['node']), folder: c['folder'] as String)]),
        ],
        j['total_groups'],
        j['wasted_bytes'],
      );
  final List<DuplicateGroup> groups;
  final int total, wastedBytes;
}

/// How many photos there are to look through for cleaning up (ADR 0068), and what they take.
typedef CleanTotal = ({int count, int bytes});

class CleanTotals {
  CleanTotals.fromJson(Map<String, dynamic> j)
      : similar = _of(j['similar']),
        blurred = _of(j['blurred']),
        screenshots = _of(j['screenshots']),
        waiting = j['waiting'] ?? 0;
  static CleanTotal _of(dynamic j) => (count: j['count'], bytes: j['bytes']);
  final CleanTotal similar, blurred, screenshots; // similar counts groups, and the bytes without the best of each
  final int waiting; // photos the server has not looked at yet
}

/// Photos taken one after another and nearly the same, the id of the best one, and those the person said stay.
class SimilarPhotos {
  SimilarPhotos(this.best, this.items, [this.kept = const {}]);
  final String best;
  final Set<String> kept;
  final List<Node> items;
}

/// Progress and result of a background duplicate-cleanup run on the server.
class DuplicateCleanJob {
  DuplicateCleanJob({
    required this.state,
    required this.totalGroups,
    required this.doneGroups,
    required this.trashed,
    required this.freedBytes,
    required this.skippedGroups,
    required this.refusedCount,
    required this.refused,
    required this.startedAt,
    this.finishedAt,
    this.error,
  });
  factory DuplicateCleanJob.fromJson(Map<String, dynamic> j) => DuplicateCleanJob(
        state: j['state'] as String,
        totalGroups: j['total_groups'] as int,
        doneGroups: j['done_groups'] as int,
        trashed: j['trashed'] as int,
        freedBytes: j['freed_bytes'] as int,
        skippedGroups: (j['skipped_groups'] as int?) ?? 0,
        refusedCount: (j['refused_count'] as int?) ?? 0,
        refused: [for (final r in (j['refused'] as List?) ?? const []) (id: '${r['id']}', code: '${r['code']}', message: t('${r['message']}'))],
        startedAt: (j['started_at'] as int?) ?? 0,
        finishedAt: j['finished_at'] as int?,
        error: j['error'] as String?,
      );
  final String state;
  final int totalGroups, doneGroups, trashed, freedBytes, skippedGroups, refusedCount, startedAt;
  final int? finishedAt;
  final String? error;
  final List<Refused> refused;
  bool get running => state == 'running';
}

/// What an upload reads from, in parts.
abstract class UploadData {
  Future<int> length();
  Future<List<int>> read(int offset, int count);
  Future<void> close();
}

/// Bytes already in memory, such as a new text document's (K1037).
class BytesData implements UploadData {
  BytesData(this.bytes);
  final List<int> bytes;
  @override
  Future<int> length() async => bytes.length;
  @override
  Future<List<int>> read(int offset, int count) async => bytes.sublist(offset, min(bytes.length, offset + count));
  @override
  Future<void> close() async {}
}

class FileData implements UploadData {
  FileData(this.file);
  final File file;
  RandomAccessFile? _open;

  @override
  Future<int> length() => file.length();

  @override
  Future<List<int>> read(int offset, int count) async {
    final source = _open ??= await file.open();
    await source.setPosition(offset);
    return source.read(count);
  }

  @override
  Future<void> close() async => _open?.close();
}

/// A disk someone reaches (ADR 0044): the folder it shows as, and its room.
class Disk {
  const Disk({required this.nodeId, required this.name, this.online = true, this.free = 0, this.total = 0, this.write = false, this.limit, this.used = 0, this.owner, this.photos = true, this.indexing});
  factory Disk.fromJson(Map<String, dynamic> j) => Disk(
        nodeId: j['node_id'] as String,
        name: j['name'] as String,
        online: j['online'] as bool? ?? true,
        free: (j['free'] as num?)?.toInt() ?? 0,
        total: (j['total'] as num?)?.toInt() ?? 0,
        write: j['write'] as bool? ?? false,
        limit: (j['limit'] as num?)?.toInt(),
        used: (j['used'] as num?)?.toInt() ?? 0,
        owner: j['owner'] as String?,
        photos: j['photos'] as bool? ?? true,
        indexing: (j['indexing'] as num?)?.toInt(),
      );
  final String nodeId, name;
  final bool online, write, photos;
  final int free, total, used;
  final int? limit;
  final String? owner;

  /// While its first listing goes on, what it has found so far (K1777); null once it is done. Not kept on
  /// the phone: it is only true now.
  final int? indexing;
  Map<String, dynamic> toJson() => {'node_id': nodeId, 'name': name, 'online': online, 'free': free, 'total': total, 'write': write, 'limit': limit, 'used': used, 'owner': owner, 'photos': photos};
}

class Me {
  Me(this.username, this.rootId, [this.usedBytes = 0, this.quota, this.isAdmin = false]);
  final String username, rootId;
  final int usedBytes;
  final int? quota;
  final bool isAdmin;

  // Remembered on the phone, for opening with the server away. It decides nothing: the server does.
  Map<String, dynamic> toJson() => {'u': username, 'r': rootId, 'b': usedBytes, 'q': quota, 'a': isAdmin};
  factory Me.fromJson(Map<String, dynamic> j) => Me(j['u'], j['r'], j['b'], j['q'], j['a']);
}

/// Whether a plain http address leaves the person's own network. At home http is normal, and
/// certificates for a NAS are a chore; out on the internet a password would travel readable.
bool notEncrypted(String server) {
  final s = Api.normalize(server);
  if (!s.startsWith('http://')) return false;
  final host = (Uri.tryParse(s)?.host ?? '').toLowerCase();
  if (host.isEmpty || !host.contains('.') && !host.contains(':')) return false; // "nas"
  if (host == 'localhost' || host.endsWith('.local') || host.endsWith('.lan') || host.endsWith('.home.arpa')) return false;
  if (host.contains(':')) return !(host == '::1' || host.startsWith('fc') || host.startsWith('fd') || host.startsWith('fe80'));
  // "192.168." while it is being typed: numbers and dots, not yet four numbers, say nothing yet.
  if (RegExp(r'^[0-9.]+$').hasMatch(host) && (host.endsWith('.') || host.split('.').length < 4)) return false;
  final parts = host.split('.').map(int.tryParse).toList();
  if (parts.length != 4 || parts.contains(null)) return true; // a name on the internet
  final a = parts[0]!, b = parts[1]!;
  final private = a == 10 || a == 127 || (a == 192 && b == 168) || (a == 172 && b >= 16 && b <= 31) || (a == 169 && b == 254);
  final tailnet = a == 100 && b >= 64 && b <= 127; // an encrypted tunnel
  return !private && !tailnet;
}

class _KnownServer extends http.BaseClient {
  _KnownServer(this.api, this.line);
  final Api api;
  final http.Client line;

  @override
  Future<http.StreamedResponse> send(http.BaseRequest request) async {
    try {
      return await _ask(request);
    } on HandshakeException catch (e) {
      // The line went in the middle of the secure greeting, as it does on the way out of the house: like any other that
      // goes, what was asked is tried again. Signing in it may be an address without https, and that is said.
      if (api.token == null || !e.message.contains('terminated')) rethrow;
      throw http.ClientException(e.message, request.url);
    }
  }

  Future<http.StreamedResponse> _ask(http.BaseRequest request) async {
    if (api.stranger) throw http.ClientException('not this server');
    // Only a question, which does no harm asked twice; and not in a backup, which has a patience of its own.
    if (request.method != 'GET' || request is! http.Request || request is http.Abortable || Patience.now != null) return line.send(request);
    final asked = '${request.url}', from = api.base;
    for (var times = 1;; times++) {
      final over = Completer<void>(), turned = Completer<http.StreamedResponse?>();
      void turn() => turned.complete(null);
      final going = line.send(http.AbortableRequest('GET', asked.startsWith(from) ? Uri.parse('${api.base}${asked.substring(from.length)}') : request.url, abortTrigger: over.future)
        ..headers.addAll(request.headers)
        ..followRedirects = request.followRedirects
        ..persistentConnection = request.persistentConnection);
      if (times < 5) api._asking.add(turn);
      try {
        if (await Future.any([going, turned.future]) case final answer?) return answer;
      } finally {
        api._asking.remove(turn);
      }
      // The way changed and no answer had come: there will be none, or not for long. It is let go and asked again.
      going.then((late) => late.stream.listen(null, onError: (_) {}).cancel()).ignore();
      over.complete();
      if (api.stranger) throw http.ClientException('not this server');
    }
  }
}

typedef ServerMark = ({String mark, bool wentBack});

/// The KeptBox server. Same API as the web app, with a session token as a
/// Bearer token instead of a cookie.
class Api {
  Api(String server, {this.token, http.Client? client}) : base = normalize(server) {
    _line = PatientClient(client ?? lineClient(() => proofKey));
  }

  /// What the server proves itself with at an address anyone can have (set by Connection). None in signing in.
  String? proofKey;

  /// Changes with the connection in use: the same server, reached at home or away.
  String base;

  final _asking = <void Function()>{};

  /// The server is reached another way now, or not at all (told by Connection). A question on its way goes on waiting on a line
  /// that is gone, for twenty seconds and more; it is asked again instead.
  void newWay() {
    for (final turn in [..._asking]) {
      turn();
    }
  }

  late final http.Client _line;
  late final http.Client _http = _KnownServer(this, _line);
  String? token;

  /// Hears that the locked folder is closed on the server, whatever was asked of it (ADR 0064).
  void Function()? onLocked;

  static const chunk = 8 << 20; // per request: below what proxies allow
  static final uploadMemory = MemoryBudget(32 << 20); // four big files at a time, whatever the setting: each part is in memory more than once
  static const maxRetries = 6;

  /// Waits between upload retries; tests make it instant.
  Future<void> Function(Duration) wait = Future.delayed;

  static String normalize(String server) {
    var s = server.trim();
    while (s.endsWith('/')) {
      s = s.substring(0, s.length - 1);
    }
    if (!s.startsWith('http://') && !s.startsWith('https://')) s = 'https://$s';
    return s;
  }

  /// The app's own name to the server, before the phone says more. The server knows the app by "KeptBox ".
  static final String app = Platform.isIOS ? 'KeptBox iOS' : 'KeptBox Android';

  /// How this phone is named to the server, so the Devices list says which one: set at start from
  /// Android ("KeptBox Android (Xiaomi 21081111RG; Android 11)").
  static String device = app;

  /// Whether the hidden files (names beginning with a dot, and what is in such folders) are shown: the kinds'
  /// lists, Added to KeptBox and Photos leave them out as the folders do, unless chosen (the owner,
  /// 2026-12-09). Set by HiddenFiles; search finds them all the same, and what is cleaned up counts them.
  static bool hiddenShown = false;
  static String _hidden(bool all) => all || hiddenShown ? '' : '&no_hidden=1';

  /// Reached over the home network (set by Connection): big things may come whole.
  bool atHome = false;

  /// The only address known is one that any network can have, and what is there now has not proved to be
  /// the server (set by Connection): nothing is sent to it.
  bool stranger = false;

  Map<String, String> get auth => {
        'User-Agent': device,
        if (token != null && !stranger) 'Authorization': 'Bearer $token',
      };

  Uri _uri(String path) => Uri.parse('$base/api/v1$path');

  /// In a backup, a small request that does not get through is asked again a few times: one lost on a busy or
  /// changing line ended the whole run as "offline". Only for what does no harm done twice. Elsewhere, where a
  /// person waits for the answer, they hear it at once.
  Future<T> _insist<T>(Future<T> Function() work) async {
    final p = Patience.now;
    for (var tries = 1;; tries++) {
      try {
        final answer = await work();
        if (tries > 1) p?.away?.call(false);
        return answer;
      } on ApiError catch (e) {
        if (p == null || e.code != 'network' || tries == 4) rethrow;
        p.away?.call(true);
      }
      await p.unlessStopped(wait(Duration(seconds: 1 << tries)));
    }
  }

  Future<http.Response> _send(String method, String path, {Object? body, Map<String, String>? headers}) => method == 'GET' ? _insist(() => _ask(method, path, body, headers)) : _ask(method, path, body, headers);

  Future<http.Response> _ask(String method, String path, Object? body, Map<String, String>? headers) async {
    final req = http.Request(method, _uri(path))..headers.addAll({...auth, ...?headers});
    if (body != null) {
      req.headers['Content-Type'] = 'application/json';
      req.body = jsonEncode(body);
    }
    http.Response res;
    try {
      res = await http.Response.fromStream(await _http.send(req));
    } on TlsException {
      // Typed without http:// it is taken for https, which a plain server answers with nonsense.
      throw ApiError(0, 'tls', t('No secure connection to this address. If your server has no https, write http:// in front of it.'));
    } on SocketException {
      throw _notReached();
    } on http.ClientException {
      throw _notReached();
    }
    if (res.statusCode >= 300 && res.statusCode < 400) throw _notReached(); // sent on to somebody's sign-in page: nothing was done
    if (res.statusCode >= 400) {
      Map<String, dynamic>? err;
      try {
        err = (_decode(res) as Map<String, dynamic>)['error'];
      } catch (_) {}
      if (err?['code'] == 'locked') onLocked?.call();
      throw ApiError(res.statusCode, err?['code'] ?? 'http_error', t(err?['message'] ?? 'Something went wrong'));
    }
    return res;
  }

  Future<dynamic> _json(String method, String path, {Object? body, Map<String, String>? headers}) async {
    final res = await _send(method, path, body: body, headers: headers);
    return res.bodyBytes.isEmpty ? null : _decode(res);
  }

  // Always UTF-8. The http package falls back to Latin-1 when a reply names no charset,
  // which would turn "sözleşme" into nonsense.
  static dynamic _decode(http.Response res) {
    try {
      return jsonDecode(utf8.decode(res.bodyBytes));
    } on FormatException {
      throw _notReached();
    }
  }

  // Something else answered in the server's place, often with a 200: the sign-in page of a hotel's Wi-Fi, or of a proxy.
  // Taken for an answer, half the pages turned for ever and a button did nothing (2026-12-29).
  static ApiError _notReached() => ApiError(0, 'network', t('This needs a connection to your server.'));

  // The server sends no file as a page (it could run in a browser), so a page in the place of a file is not from it.
  static void _noPage(http.BaseResponse res) {
    if (res.statusCode < 300 && (res.headers['content-type'] ?? '').startsWith('text/html')) throw _notReached();
  }

  static Me _me(Map<String, dynamic> j) => Me(j['user']['username'], j['root_id'], j['used_bytes'] ?? 0, j['user']['quota_bytes'], j['user']['is_admin'] ?? false);

  /// Signs in. The token is the session in the Set-Cookie header.
  Future<Me> login(String login, String password, {String code = ''}) async {
    final res = await _send('POST', '/auth/login', body: {'login': login, 'password': password, 'code': code});
    final cookie = RegExp(r'kept_session=([^;,\s]+)').firstMatch(res.headers['set-cookie'] ?? '');
    if (cookie == null) throw ApiError(0, 'no_session', t('Something went wrong'));
    token = cookie.group(1);
    return _me(_decode(res));
  }

  /// Finishes a sign-in done on the server's page. The token is the session, as in [login].
  Future<Me> appToken(String code, String verifier) async {
    final res = await _send('POST', '/auth/app-token', body: {'code': code, 'verifier': verifier});
    final cookie = RegExp(r'kept_session=([^;,\s]+)').firstMatch(res.headers['set-cookie'] ?? '');
    if (cookie == null) throw ApiError(0, 'no_session', t('Something went wrong'));
    token = cookie.group(1);
    return _me(_decode(res));
  }

  Future<Me> me() async => _me(await _json('GET', '/me'));

  // For whoever runs the server (ADR 0039, 0071).
  Future<Map<String, dynamic>> adminFaces() async => Map<String, dynamic>.from(await _json('GET', '/admin/faces'));
  Future<void> setAdminFaces(String model) async => _json('PUT', '/admin/faces', body: {'model': model});
  Future<Map<String, dynamic>> adminPhotoText() async => Map<String, dynamic>.from(await _json('GET', '/admin/photo-text'));
  Future<void> setAdminPhotoText(bool on) async => _json('PUT', '/admin/photo-text', body: {'on': on});

  /// The newest release's Android app, as the server knows it (ADR 0049); null when none is known.
  Future<({String version, String url})?> appUpdate() async {
    final j = await _json('GET', '/updates/app');
    final v = j is Map ? j['version'] : null, u = j is Map ? j['url'] : null;
    if (v is! String || u is! String || v.isEmpty || !u.startsWith('https://')) return null;
    return (version: v, url: u);
  }

  /// Many files changed or gone at once, not by one's own hand (ADR 0070).
  Future<Object?> alarm() async => (await _json('GET', '/me/alarm'))['alarm'];
  Future<void> alarmSeen(int to) async => _json('POST', '/me/alarm/seen', body: {'to': to});

  /// What is looked for in one's own photos (ADR 0082): 'people' and 'texts', each one's choice ('on') and whether the
  /// server does it at all ('server').
  Future<Map<String, dynamic>> photoReading() async => Map<String, dynamic>.from(await _json('GET', '/me/photo-reading'));
  Future<void> setPhotoReading(String kind, bool on) async => _json('PUT', '/me/photo-reading', body: {kind: on});

  /// What others sent through one's open links, not seen yet (ADR 0079).
  Future<Object?> arrivals() async => (await _json('GET', '/me/arrivals'))['arrivals'];
  Future<void> arrivalsSeen(int to) async => _json('POST', '/me/arrivals/seen', body: {'to': to});

  /// Brings back what the alarm spoke of, or says what that would be.
  Future<({int restored, int versions, int unknown, int failed})> undoAlarm(int to, {required bool apply}) async {
    final j = await _json('POST', '/me/alarm/undo', body: {'to': to, 'apply': apply});
    final items = j['items'] as List;
    return (
      restored: items.where((i) => i['action'] == 'restore').length,
      versions: items.where((i) => i['action'] == 'version').length,
      unknown: (j['unknown'] as List).length,
      failed: j['failed'] as int,
    );
  }

  /// A picture of a video, which the server cannot make itself.
  Future<void> putThumbnail(String id, List<int> jpeg, {Node? locked}) async {
    final path = locked != null ? '/locked/items/$id/thumbnail?rev=${locked.rev}' : '/nodes/$id/thumbnail?rev=${(await _json('GET', '/nodes/$id'))['rev']}';
    final res = await _http.put(_uri(path), headers: {...auth, 'Content-Type': 'image/jpeg'}, body: jpeg);
    if (res.statusCode >= 300) throw ApiError(res.statusCode, 'thumbnail', t('Something went wrong'));
  }

  /// See Connection.proves.
  /// The key that proves the server at a home address, and its public address ('' if none is set,
  /// or the server is older than this field).
  Future<(String, String)> homeProofKey() async {
    final j = await _json('GET', '/server/home-key');
    return (j['key'] as String, (j['public_url'] as String?) ?? '');
  }

  Future<void> logout() async {
    await _send('POST', '/auth/logout');
    token = null;
  }

  /// How many days the server keeps what is in the trash, as of the last look. 0: until emptied.
  int trashDays = 0;

  Future<List<Node>> trashList() async {
    final j = await _json('GET', '/trash');
    trashDays = j['keep_days'] ?? 0;
    return _nodes(j);
  }

  /// The trash in parts (K901): what has come so far, the first part at once. A server from before sends it
  /// whole: that is one part.
  Stream<List<Node>> trashInParts({int first = 300, int more = 2000}) async* {
    var got = <Node>[];
    var total = 0;
    do {
      final j = await _json('GET', '/trash?offset=${got.length}&limit=${got.isEmpty ? first : more}');
      trashDays = j['keep_days'] ?? trashDays;
      final part = _nodes(j);
      got = [...got, ...part];
      total = j['total'] ?? got.length;
      yield got;
      if (part.isEmpty) break;
    } while (got.length < total);
  }

  Future<void> restore(Node n) => _json('POST', '/trash/${n.id}/restore');

  /// What a folder may go back to (Rewind): from when, and the hours something changed in it. A server from before
  /// answers for all files.
  Future<({DateTime from, List<DateTime> changes})> rewindRange(String folder) async {
    final j = await _json('GET', '/me/rewind?folder=${Uri.encodeQueryComponent(folder)}');
    DateTime at(Object? ms) => DateTime.fromMillisecondsSinceEpoch(ms as int);
    return (from: at(j['from']), changes: [for (final c in j['changes'] as List) at(c['at'])]);
  }

  /// A folder as it was at a moment: each item with its size then, and the version it had when it changed since.
  Future<({List<RewindItem> items, List<Node> path})> folderAt(String id, DateTime at) async {
    final j = await _json('GET', '/nodes/${Uri.encodeComponent(id)}/at?time=${at.millisecondsSinceEpoch}');
    return (
      items: [
        for (final i in j['items'] as List)
          (node: Node.fromJson({...i['node'] as Map<String, dynamic>, 'size': i['size']}), version: i['version_id'] as String?, trashed: i['trashed'] == true),
      ],
      path: [for (final n in j['path'] as List) Node.fromJson(n)],
    );
  }

  /// Makes a folder as it was at a moment; without [apply] it only says what that would do.
  Future<({int restored, int versions, int trashed, int unknown, int failed})> rollback(String id, DateTime at, {required bool apply}) async {
    final j = await _json('POST', '/nodes/${Uri.encodeComponent(id)}/rollback', body: {'at': at.millisecondsSinceEpoch, 'apply': apply});
    int of(String action) => (j['items'] as List).where((i) => i['action'] == action).length;
    return (restored: of('restore'), versions: of('version'), trashed: of('trash'), unknown: (j['unknown'] as List).length, failed: j['failed'] as int);
  }

  /// What a folder in the trash holds (K815).
  Future<List<Node>> trashChildren(String id) async => [for (final j in (await _json('GET', '/trash/$id/children'))['items']) Node.fromJson(j)];

  /// What is in the trash by name, inside trashed folders too (K815).
  Future<List<Node>> trashSearch(String q) async => [for (final j in (await _json('GET', '/trash/search?q=${Uri.encodeQueryComponent(q)}'))['items']) Node.fromJson(j)];

  Future<void> purge(Node n) => _json('DELETE', '/trash/${n.id}');

  Future<Map<String, dynamic>> sharedWithMe() async => await _json('GET', '/shared-with-me');

  /// Who else is in a folder of mine, each with an id, a username and a name.
  Future<List<dynamic>> members(String folder) async => (await _json('GET', '/nodes/$folder/members'))['items'];
  /// [canChange]: may also rename, move and delete; otherwise only add (K603). For someone already in,
  /// it changes what they may do.
  /// What they may do besides looking (K712): add, edit (rename, move, replace) and delete, each on its own.
  Future<void> addMember(String folder, String username, {bool canAdd = true, bool canChange = true, bool canDelete = true}) =>
      _json('POST', '/nodes/$folder/members', body: {'username': username, 'can_add': canAdd, 'can_change': canChange, 'can_delete': canDelete});

  /// Keeps a folder shared with me among my own files, or not: mine to choose, nobody else's.
  /// Its photos and videos in my Photos, or not (K718).
  Future<void> setInPhotos(String folder, bool on) => _json('PUT', '/shared/$folder/in-photos', body: {'on': on});

  Future<void> setInMyFiles(String folder, bool on) => _json('PUT', '/shared/$folder/in-my-files', body: {'on': on});
  Future<void> removeMember(String folder, String member) => _json('DELETE', '/nodes/$folder/members/$member');

  /// Leaves a folder someone else shared with me.
  Future<void> leaveFolder(String folder) async {
    final me = await _json('GET', '/me');
    await removeMember(folder, me['user']['id']);
  }

  /// What happened to the files, newest first: [limit] at most, older than the entry [before] (its seq).
  Future<List<dynamic>> activity({int? before, int limit = 200, String? ops}) async => (await _json('GET', '/activity?limit=$limit${before == null ? '' : '&before=$before'}${ops == null ? '' : '&ops=$ops'}'))['items'];

  Future<List<PhotoPlace>> photoPlaces() async => [for (final p in (await _json('GET', '/me/photo-places'))['items']) PhotoPlace(p['id'], p['rev'], (p['lat'] as num).toDouble(), (p['lon'] as num).toDouble())];
  Future<PhotoDetails> photoDetails(Node n) async {
    final id = Uri.encodeComponent(n.id);
    final at = n.locked ? '/locked/items/$id' : n.album == null ? '/nodes/$id' : '/albums/${Uri.encodeComponent(n.album!)}/items/$id';
    return PhotoDetails.fromJson(await _json('GET', '$at/details'));
  }

  /// Photos of this date in earlier years, with when each was taken.
  Future<List<({Node node, int takenAt})>> onThisDay(DateTime day) async {
    final j = await _json('GET', '/me/on-this-day?month=${day.month}&day=${day.day}&year=${day.year}');
    return [for (final m in j['items']) (node: Node.fromJson(m['node']), takenAt: m['taken_at'] as int)];
  }

  // summary: the kinds and the trash only, quick and kept by the server between changes (K1733).
  Future<Map<String, dynamic>> storage({bool summary = false}) async => await _json('GET', summary ? '/me/storage?summary=1' : '/me/storage');

  /// The disks this person reaches (ADR 0044): their own and shared ones they were let into.
  Future<List<Disk>> disks() async => [for (final d in ((await _json('GET', '/me/disks'))['items'] as List)) Disk.fromJson(Map<String, dynamic>.from(d as Map))];

  /// One disk's summary for Home: its kinds, its own trash, its free room.
  Future<Map<String, dynamic>> diskStorage(String nodeId) async => await _json('GET', '/me/storage?disk=${Uri.encodeQueryComponent(nodeId)}');

  Future<List<Node>> favorites() async => _nodes(await _json('GET', '/me/favorites'), ownershipUnknown: true);
  Future<void> setFavorite(String id, bool on) => _json(on ? 'PUT' : 'DELETE', '/nodes/$id/favorite');

  /// Files with the same content, those wasting the most first.
  Future<String> currentAccountId() async {
    final me = await _json('GET', '/me');
    final id = me['user']?['id'];
    if (id is! String || id.isEmpty) throw ApiError(0, 'missing_account', t('Something went wrong'));
    return id;
  }

  Future<Duplicates> duplicates({int offset = 0, int limit = 200}) async =>
      Duplicates.fromJson(await _json('GET', offset == 0 && limit == 200 ? '/me/duplicates' : '/me/duplicates?offset=$offset&limit=$limit'));

  /// The photos to clean up (ADR 0068); null from a server without it.
  Future<CleanTotals?> cleanPhotos() async {
    try {
      return CleanTotals.fromJson(await _json('GET', '/me/clean-photos'));
    } on ApiError catch (e) {
      if (e.status == 404) return null;
      rethrow;
    }
  }

  Future<({List<SimilarPhotos> groups, bool more})> similarPhotos({int offset = 0, int limit = 100}) async {
    final j = await _json('GET', '/me/clean-photos?kind=similar&offset=$offset&limit=$limit');
    return (groups: [for (final g in j['groups'] as List) SimilarPhotos(g['best'], [for (final n in g['items'] as List) Node.fromJson(n)], {for (final id in g['kept'] as List? ?? const []) '$id'})], more: j['more'] == true);
  }

  /// [kind]: 'blurred' or 'screenshots'.
  Future<({List<Node> items, bool more})> cleanList(String kind, {int offset = 0, int limit = 100}) async {
    final j = await _json('GET', '/me/clean-photos?kind=$kind&offset=$offset&limit=$limit');
    return (items: [for (final n in j['items'] as List) Node.fromJson(n)], more: j['more'] == true);
  }

  /// These stay, and are not offered for cleaning up again.
  Future<void> keepPhotos(List<String> ids) async {
    for (var i = 0; i < ids.length; i += 1000) {
      await _json('POST', '/me/clean-photos/keep', body: {'ids': ids.sublist(i, i + 1000 > ids.length ? ids.length : i + 1000)});
    }
  }

  Future<List<dynamic>> devices() async => (await _json('GET', '/me/devices'))['items'];

  Future<void> signOutDevice(String id) => _json('DELETE', '/me/devices/$id');

  /// A link for one account checks the session cookie, not a Bearer token.
  Map<String, String> get linkAuth => {'User-Agent': app, if (token != null) 'Cookie': 'kept_session=$token'};

  /// A link's folder in parts, as one's own.
  Stream<List<Node>> linkChildrenInParts(String token, String id, {int first = 300, int more = 2000}) async* {
    var got = <Node>[];
    var total = 0;
    do {
      final res = await _http.get(_uri('/public/$token/nodes/$id/children?offset=${got.length}&limit=${got.isEmpty ? first : more}'), headers: linkAuth);
      if (res.statusCode != 200) throw ApiError(res.statusCode, 'http_error', t('This link cannot be opened'));
      final j = _decode(res), part = _nodes(j);
      got = [...got, ...part];
      total = j['total'] ?? got.length;
      yield got;
      if (part.isEmpty) break;
    } while (got.length < total);
  }

  /// One page of the same filtered Photos listing, for the phone/server merge.
  Future<({List<Node> items, bool more})> photoPage(String type, int offset, int limit) async {
    String path(String sort) => '/files?sort=$sort&type=$type${_hidden(false)}&limit=$limit&offset=$offset';
    Map<String, dynamic> page;
    try {
      page = await _json('GET', path('taken'));
    } on ApiError catch (e) {
      if (e.status != 400) rethrow;
      page = await _json('GET', path('date'));
      // This server orders by modification time and may still send photo facts.
      final items = _nodes(page);
      return (
        items: [for (final n in items) Node(n.id, n.name, n.isDir, n.size, n.mime, n.rev, n.mtime,
            parentId: n.parentId, durationMs: n.durationMs, thumbhash: n.thumbhash, favorite: n.favorite)],
        more: page['more'] == true || (page['more'] == null && items.length == limit),
      );
    }
    final items = _nodes(page);
    return (items: items, more: page['more'] == true || (page['more'] == null && items.length == limit));
  }

  /// The whole list of photos or videos by month, for a phone that keeps it (ADR 0069): how many each month has, and a
  /// tag that is another one when any of them changed.
  Future<List<({String month, String tag, int count})>> timeline(String type) async {
    final j = await _json('GET', '/me/timeline?type=$type${_hidden(false)}');
    if (j is! Map || j['months'] is! List) throw ApiError(404, 'not_found', t('Something went wrong'));
    return [for (final m in j['months'] as List) (month: '${m['month']}', tag: '${m['tag']}', count: m['count'] as int)];
  }

  /// The files of these months. One the server does not have any more is not among them.
  Future<List<ListedMonth>> timelineMonths(String type, List<String> months) async {
    final res = await _send('GET', '/me/timeline?type=$type${_hidden(false)}${[for (final m in months) '&month=$m'].join()}');
    return _asideListed(res.bodyBytes);
  }

  static Future<List<ListedMonth>> _asideListed(List<int> bytes) async {
    try {
      return await aside(bytes.length, () => _listedMonths(bytes));
    } on FormatException {
      throw _notReached();
    }
  }

  static List<ListedMonth> _listedMonths(List<int> bytes) => [
        for (final m in jsonDecode(utf8.decode(bytes))['months'] as List)
          (month: '${m['month']}', tag: '${m['tag']}', items: [for (final n in m['items'] as List) Node.fromJson(n)]),
      ];

  /// Pictures or videos newest first by when they were taken, all of them, in parts: [onPage] hears what there
  /// is so far. An older server knows only its own date, and no parts.
  Future<List<Node>> browseTaken(String type, {void Function(List<Node> soFar)? onPage}) async {
    try {
      return await _allOf((offset, limit) => _json('GET', '/files?sort=taken&type=$type${_hidden(false)}&limit=$limit&offset=$offset'), onPage,
        read: (j) => Node.fromJson(j)..ownershipUnknown = _includesShared(type));
    } on ApiError catch (e) {
      if (e.status == 400) return browse(type: type);
      rethrow;
    }
  }

  /// A whole list in parts, the first one small and at once. [onPage] hears the first, and then each time it
  /// has doubled: drawing a big library again at every part made it stutter (ADR 0052).
  Future<List<Node>> _allOf(Future<dynamic> Function(int offset, int limit) get, void Function(List<Node> soFar)? onPage, {Node Function(Map<String, dynamic>)? read}) async {
    final all = <Node>[], ids = <String>{};
    var told = 0;
    while (true) {
      final Map<String, dynamic> page = await get(all.length, all.isEmpty ? 300 : 1000);
      final before = all.length;
      for (final n in read == null ? _nodes(page) : [for (final j in page['items'] as List) read(j)]) {
        if (ids.add(n.id)) all.add(n); // each once, while uploads shift the parts
      }
      if (page['more'] != true || all.length == before) return all;
      if (onPage != null && all.length >= told * 2) {
        told = all.length;
        onPage(List.of(all));
      }
    }
  }

  Future<List<Node>> children(String id) async => _nodes(await _json('GET', '/nodes/${Uri.encodeComponent(id)}/children'));

  /// The sizes of a folder's folders, for a listing that went without them (K902).
  Future<Map<String, int>> folderSizes(String id) async => Map<String, int>.from((await _json('GET', '/nodes/${Uri.encodeComponent(id)}/folder-sizes'))['sizes'] ?? const {});

  /// A kind's list (Documents, Audio…) in parts (K901): what has come so far, and the whole count when it is
  /// known; the server says only whether more is left, so it is null until the end.
  /// [sort] is the server's order (name, name-desc, size, smallest, date, oldest, type, type-desc), so that
  /// the parts come in the order shown; the next part is only asked for when the one before is taken.
  Stream<(List<Node>, int?)> browseInParts({String type = '', String sort = 'date', bool noDisks = false, int first = 300, int more = 1000}) async* {
    var got = <Node>[];
    while (true) {
      final Map<String, dynamic> page = await _json('GET', '/files?sort=$sort${type.isEmpty ? '' : '&type=$type'}${noDisks ? '&no_disks=1' : ''}${_hidden(noDisks)}&limit=${got.isEmpty ? first : more}&offset=${got.length}');
      final found = _nodes(page, ownershipUnknown: _includesShared(type));
      got = [...got, ...found];
      final left = page['more'] == true && found.isNotEmpty;
      yield (got, left ? null : got.length);
      if (!left) return;
    }
  }

  /// A folder in parts (K819): what has come so far and how many there are in all, the first part at once.
  /// A server from before sends it whole, without a total: that is one part.
  Stream<(List<Node>, int)> childrenInParts(String id, {int first = 500, int more = 2000}) async* {
    var got = <Node>[];
    var total = 0;
    do {
      final j = await _json('GET', '/nodes/$id/children?offset=${got.length}&limit=${got.isEmpty ? first : more}');
      final part = _nodes(j);
      got = [...got, ...part];
      total = j['total'] ?? got.length;
      yield (got, total);
      if (part.isEmpty) break;
    } while (got.length < total);
  }

  /// Files of a kind, wherever they are: images, videos, audio, documents, archives.
  /// The folders left out of a kind's list (recordings out of Audio, say).
  // People: the faces in one's own photos, grouped on the server (K1711, ADR 0039). Not available where the
  // server has no faces helper.
  Future<(bool, List<FacePerson>)> people({bool hidden = false}) async => peopleFrom(await peopleAnswer(hidden: hidden));

  /// The server's answer as it came, to keep on the phone and show at once next time (K1751).
  Future<Map<String, dynamic>> peopleAnswer({bool hidden = false}) async => Map<String, dynamic>.from(await _json('GET', '/people${hidden ? '?hidden=1' : ''}'));
  static (bool, List<FacePerson>) peopleFrom(Map<String, dynamic> j) => (j['available'] == true, [for (final p in (j['items'] as List?) ?? const []) FacePerson.fromJson(p)]);

  Future<List<Node>> personPhotos(String id, {void Function(List<Node> soFar)? onPage}) => _allOf((offset, limit) => _json('GET', '/people/$id/photos?limit=$limit&offset=$offset'), onPage);
  Future<void> namePerson(String id, String name) => _json('PATCH', '/people/$id', body: {'name': name});
  Future<void> hidePerson(String id, bool hidden) => _json('PATCH', '/people/$id', body: {'hidden': hidden});
  /// Forgets a person; with [photos] their photos go to the trash too (K1727). Answers how many went.
  Future<int> deletePerson(String id, {bool photos = false}) async => ((await _json('DELETE', '/people/$id${photos ? '?photos=trash' : ''}')) as Map)['trashed'] ?? 0;
  Future<void> mergePerson(String id, String into) => _json('POST', '/people/$id/merge', body: {'into': into});
  Future<void> removeFromPerson(String id, String node) => _json('DELETE', '/people/$id/photos/$node');
  String faceUrl(String face, {int size = 256}) => '$base/api/v1/faces/$face/picture?size=$size';

  // Albums (K301, ADR 0034): references to photos and videos, shared with accounts that may add or only look.
  Future<List<ServerAlbum>> albums() async => albumsFrom(await albumsAnswer());
  Future<Map<String, dynamic>> albumsAnswer() async => Map<String, dynamic>.from(await _json('GET', '/albums'));
  static List<ServerAlbum> albumsFrom(Map<String, dynamic> j) => [for (final a in (j['items'] as List? ?? const [])) ServerAlbum.fromJson(a)];

  /// The albums of songs. A server from before them answers with those of photos, which are not wanted here.
  Future<Map<String, dynamic>> musicAlbumsAnswer() async => Map<String, dynamic>.from(await _json('GET', '/albums?kind=music'));
  static List<ServerAlbum> musicAlbumsFrom(Map<String, dynamic> j) => [for (final a in albumsFrom(j)) if (a.music) a];

  Future<ServerAlbum> createAlbum(String name, {List<String> items = const [], bool music = false}) async {
    final made = ServerAlbum.fromJson(await _json('POST', '/albums', body: {'name': name, 'items': items, if (music) 'kind': 'music'}));
    if (music && !made.music) {
      await deleteAlbum(made.id); // a server from before made one of photos
      throw ApiError(400, 'older_server', t('This server is older than the app. Update it to use this.'));
    }
    return made;
  }

  /// The songs of an album in this order.
  Future<void> arrangeAlbum(String id, List<String> items) => _json('PUT', '/albums/$id/order', body: {'items': items});
  Future<(ServerAlbum, List<AlbumMember>)> album(String id) async {
    final j = await _json('GET', '/albums/$id');
    return (ServerAlbum.fromJson(j['album']), [for (final m in (j['members'] as List?) ?? const []) AlbumMember.fromJson(m)]);
  }

  Future<ServerAlbum> renameAlbum(String id, String name) async => ServerAlbum.fromJson(await _json('PATCH', '/albums/$id', body: {'name': name}));
  Future<ServerAlbum> setAlbumCover(String id, String item) async => ServerAlbum.fromJson(await _json('PATCH', '/albums/$id', body: {'cover_id': item}));
  Future<void> deleteAlbum(String id) => _json('DELETE', '/albums/$id');

  /// The album's photos, each as a node; someone else's open through the album ([Node.album]).
  Future<List<Node>> albumItems(String id, {void Function(List<Node> soFar)? onPage}) =>
      _allOf((offset, limit) => _json('GET', '/albums/$id/items?limit=$limit&offset=$offset'), onPage, read: (j) => Node.fromJson(j)..album = j['mine'] == true ? null : id);

  /// How many went in, and how many could not (not one's own, not a photo or video, in the vault).
  Future<(int, int)> addToAlbum(String id, List<String> items) async {
    final j = await _json('POST', '/albums/$id/items', body: {'items': items});
    return (j['added'] as int, j['skipped'] as int);
  }

  Future<void> removeFromAlbum(String id, String item) => _json('DELETE', '/albums/$id/items/$item');
  Future<void> shareAlbum(String id, String username, {bool canAdd = true}) => _json('POST', '/albums/$id/members', body: {'username': username, 'can_add': canAdd});

  /// Takes [member] out; one's own id leaves it.
  Future<void> leaveAlbum(String id, String member) => _json('DELETE', '/albums/$id/members/$member');

  Future<List<Node>> excluded(String type) async => (await exclusions(type)).folders;
  Future<List<Node>> setExcluded(String type, List<String> folders) async => (await setExclusions(type, folders)).folders;

  /// The folders left out of a kind's list, and the disk each is on (folder → the disk's folder), so that
  /// the page shows them under their disk (2026-11-24). An older server says no disks.
  Future<Exclusions> exclusions(String type) async => _exclusions(await _json('GET', '/me/excluded/$type'));
  Future<Exclusions> setExclusions(String type, List<String> folders) async => _exclusions(await _json('PUT', '/me/excluded/$type', body: {'folders': folders}));
  /// The folders a kind's list is kept to (2026-12-05): with any, it shows only what is inside them.
  Future<Exclusions> inclusions(String type) async => _exclusions(await _json('GET', '/me/included/$type'));
  Future<Exclusions> setInclusions(String type, List<String> folders) async => _exclusions(await _json('PUT', '/me/included/$type', body: {'folders': folders}));
  /// The folders [type]'s list has something from now, where "Only these" begins.
  Future<List<Node>> shownFolders(String type) async => _nodes(await _json('GET', '/me/included/$type/shown'));

  /// The folders the server suggests keeping [type]'s list to; only Photos' (media) has any.
  Future<List<FolderSuggestion>> suggestedFolders(String type) async => [
        for (final e in ((await _json('GET', '/me/included/$type/suggested'))['items'] as List? ?? const []).cast<Map<String, dynamic>>())
          (
            node: Node.fromJson(e['node'] as Map<String, dynamic>),
            path: [for (final x in (e['path'] as List? ?? const [])) '$x'],
            above: [for (final x in (e['above'] as List? ?? const [])) '$x'],
            items: (e['items'] as num?)?.toInt() ?? 0,
            dated: (e['dated'] as num?)?.toInt() ?? 0,
          ),
      ];
  Exclusions _exclusions(dynamic j) => (folders: _nodes(j), disks: {for (final e in ((j['disks'] as Map?) ?? const {}).entries) '${e.key}': '${e.value}'});

  Future<List<Node>> browse({String? type, String sort = 'date', int? limit, bool noDisks = false}) async => _nodes(await _json('GET', '/files?sort=$sort${noDisks ? '&no_disks=1' : ''}${_hidden(noDisks)}${limit == null ? '' : '&limit=$limit'}${type == null || type.isEmpty ? '' : '&type=$type'}'), ownershipUnknown: _includesShared(type));

  bool _includesShared(String? type) => type == 'images' || type == 'videos';

  /// The start of a text file. The answer is the text itself, not JSON.
  Future<({String text, bool truncated, bool bom})> text(Node n) async {
    final res = await _http.get(_uri('/nodes/${n.id}/text'), headers: auth);
    _noPage(res);
    if (res.statusCode == 415) throw ApiError(415, 'not_text', t('this file is not text'));
    if (res.statusCode != 200) throw ApiError(res.statusCode, 'http_error', t('Something went wrong'));
    final bytes = res.bodyBytes;
    // The server removed the BOM. Dart's decoder also strips a leading U+FEFF.
    final beginsWithMarker = bytes.length >= 3 && bytes[0] == 0xef && bytes[1] == 0xbb && bytes[2] == 0xbf;
    return (text: (beginsWithMarker ? '\uFEFF' : '') + utf8.decode(bytes, allowMalformed: true),
      truncated: res.headers['kept-truncated'] == 'true', bom: res.headers['kept-utf8-bom'] == 'true');
  }

  Future<Map<String, dynamic>> archive(Node n) async => await _json('GET', '/nodes/${n.id}/archive');

  /// Unpacks a zip on the server into a new folder beside it, and answers with that folder.
  /// Unpacks a zip into a new folder beside it, or in the folder [into].
  Future<Node> extract(Node n, {String? into}) async => Node.fromJson(await _json('POST', '/nodes/${n.id}/extract', body: into == null ? null : {'parent_id': into}));

  /// One item of an archive, as a file on this phone.
  Future<File> downloadEntry(Node archive, String path, File to) async {
    final res = await _http.send(http.Request('GET', Uri.parse('$base/api/v1/nodes/${archive.id}/archive/entry?path=${Uri.encodeQueryComponent(path)}'))..headers.addAll(auth));
    _noPage(res);
    if (res.statusCode != 200) throw ApiError(res.statusCode, 'http_error', t('Something went wrong'));
    final sink = to.openWrite();
    try {
      await res.stream.pipe(sink);
    } catch (_) {
      if (await to.exists()) await to.delete();
      rethrow;
    }
    return to;
  }

  String archiveEntryUrl(Node n, String path) => '$base/api/v1/nodes/${n.id}/archive/entry?path=${Uri.encodeQueryComponent(path)}&inline=1';

  Future<void> emptyTrash() => _json('DELETE', '/trash');

  /// How far the deleting of what was deleted for good is: gone from every list at once, its files follow in
  /// the background. Null with nothing under way, and from a server from before it.
  Future<({int files, int done})?> deleting() async {
    try {
      final j = await _json('GET', '/trash/deleting');
      return j['items'] is int && j['items'] > 0 ? (files: j['files'] as int, done: j['done'] as int) : null;
    } on ApiError catch (e) {
      if (e.status == 404 || e.status == 405) return null;
      rethrow;
    }
  }

  /// By name, with the filters (K7204) as the server takes them: type, ext, min_size, since_days, no_hidden.
  /// And those with the words in them, documents and photos, each with the text around the words.
  Future<({List<Node> named, List<({Node node, String around})> inside})> search(String q, [Map<String, String> filters = const {}]) async {
    final j = await _json('GET', '/search?${Uri(queryParameters: {'q': q, ...filters}).query}'), named = _nodes(j), ids = {for (final n in named) n.id};
    return (
      named: named,
      inside: [
        for (final h in j['inside'] as List? ?? const [])
          if (!ids.contains(h['node']['id'])) (node: Node.fromJson(h['node']), around: '${h['snippet'] ?? ''}'.replaceAll(RegExp(r'\s+'), ' ').trim()),
      ],
    );
  }

  List<Node> _nodes(dynamic j, {bool ownershipUnknown = false}) => [
    for (final n in j['items']) Node.fromJson(n)..ownershipUnknown |= ownershipUnknown,
  ];

  Future<Node> mkdir(String parent, String name, {bool existOk = false}) async {
    Future<dynamic> make() => _json('POST', '/nodes/${Uri.encodeComponent(parent)}/children', body: {'name': name, 'kind': 'dir', 'exist_ok': existOk});
    return Node.fromJson(await (existOk ? _insist<dynamic>(make) : make()));
  }

  Map<String, String> _rev(Node n) => {'If-Match': '"${n.rev}"'};

  /// Turns a photo by quarters to the right and then keeps only the [crop] of it, in parts of the picture as it is once
  /// turned. The photo stays the same one, with what it was among its versions (ADR 0066).
  Future<Node> editPhoto(Node n, {int turns = 0, Rect? crop}) async => Node.fromJson(await _json('POST', '/nodes/${n.id}/edit',
      body: {'turns': turns, if (crop != null) 'crop': {'x': crop.left, 'y': crop.top, 'w': crop.width, 'h': crop.height}}, headers: _rev(n)));

  Future<void> rename(Node n, String name) => _json('PATCH', '/nodes/${n.id}', body: {'name': name}, headers: _rev(n));

  Future<void> trash(Node n) => _json('DELETE', '/nodes/${n.id}', headers: _rev(n));

  /// Many to the trash, a thousand in each request (K1770): one request each, 2900 photos took minutes
  /// on the owner's phone. What did not go comes back with why, in the person's language; one that may not
  /// go stops nothing else. A server from before it has no such request: there they go one at a time, six
  /// at once, as before. [progress] hears how many have been answered.
  Future<TrashResult> trashMany(List<Node> nodes, {void Function(int answered)? progress}) async {
    final r = await Chores.instance.run(ChoreKind.trash, nodes.length, (tell) => _inParts(nodes, '/nodes/trash', 'trashed', (part) => {'items': [for (final n in part) {'id': n.id, 'rev': n.rev}]}, trash, progress: (n) {
          tell(n);
          progress?.call(n);
        }));
    return (trashed: r.done, refused: r.refused);
  }

  /// The extra copies of same files to the trash (K1775): for each group the one kept and those to go. The
  /// server first compares each with the one kept, byte for byte, and keeps what differs.
  Future<TrashResult> cleanDuplicates(List<(String keep, List<Node> remove)> groups) async {
    try {
      final j = await _json('POST', '/me/duplicates/clean', body: {
        'groups': [
          for (final (keep, remove) in groups) {'keep': keep, 'remove': [for (final n in remove) {'id': n.id, 'rev': n.rev}]},
        ],
      });
      return (
        trashed: {for (final id in j['trashed'] as List) '$id'},
        refused: [for (final r in (j['refused'] as List?) ?? const []) (id: '${r['id']}', code: '${r['code']}', message: t('${r['message']}'))],
      );
    } on ApiError catch (e) {
      if (e.status != 404 && e.status != 405) rethrow;
      throw ApiError(e.status, e.code, t('Update the server to clean up extra copies'));
    }
  }

  /// Status of the background duplicate-cleanup job, or null when none has run or the server is older.
  Future<DuplicateCleanJob?> duplicateCleaningStatus() async {
    try {
      final j = await _json('GET', '/me/duplicates/cleaning');
      return j['job'] == null ? null : DuplicateCleanJob.fromJson(Map<String, dynamic>.from(j['job'] as Map));
    } on ApiError catch (e) {
      if (e.status == 404 || e.status == 405) return null;
      rethrow;
    }
  }

  /// Starts cleaning every duplicate group in the background; returns null on an older server without it.
  Future<DuplicateCleanJob?> startDuplicateCleaning({required String account, List<String> keep = const []}) async {
    try {
      final j = await _json('POST', '/me/duplicates/cleaning', body: {'account': account, if (keep.isNotEmpty) 'keep': keep});
      return DuplicateCleanJob.fromJson(Map<String, dynamic>.from(j['job'] as Map));
    } on ApiError catch (e) {
      if (e.status == 404 || e.status == 405) return null;
      rethrow;
    }
  }

  /// Stops a running background duplicate-cleanup job; copies already moved stay in the trash.
  Future<void> stopDuplicateCleaning() => _json('DELETE', '/me/duplicates/cleaning');

  /// Many back from the trash, the same way (K1774). The nodes as they are now, where the server says.
  Future<ManyResult> restoreMany(List<Node> nodes) => Chores.instance.run(ChoreKind.restore, nodes.length, (tell) => _inParts(nodes, '/trash/restore', 'restored', (part) => {'ids': [for (final n in part) n.id]}, restore, progress: tell));

  /// Many into one folder, each at the revision seen (K1774). Their new revisions are in [ManyResult.nodes].
  /// Moves or copies up to ten thousand into one folder. What takes longer than a moment goes on by itself: ServerWorks
  /// sees it to its end. A server from before answers when it is done, or does not know the way: then one by one.
  Future<WorkAnswer> startWork(List<Node> nodes, String parent, {bool copy = false}) async {
    try {
      return _worked(
          await _json('POST', copy ? '/nodes/copy' : '/nodes/move', body: {
            'parent_id': parent,
            'background': true,
            if (copy) 'ids': [for (final n in nodes) n.id] else 'items': [for (final n in nodes) {'id': n.id, 'rev': n.rev}],
          }),
          copy: copy);
    } on ApiError catch (e) {
      if (e.status != 405 && (e.status != 404 || e.code != 'not_found')) rethrow;
      final one = copy ? (Node n) => this.copy(n, parent) : (Node n) => move(n, parent);
      final many = await Chores.instance.run(copy ? ChoreKind.copy : ChoreKind.move, nodes.length, (tell) => _oneByOne(nodes, one, tell, lanes: copy ? 3 : 6));
      return (work: null, many: many, went: many.done.length);
    }
  }

  static WorkAnswer _worked(Map j, {required bool copy}) {
    final went = [for (final n in (j[copy ? 'copied' : 'moved'] as List?) ?? const []) Node.fromJson(Map<String, dynamic>.from(n))];
    return (
      work: j['work'] == null ? null : ServerWork.fromJson(Map<String, dynamic>.from(j['work'])),
      many: (
        done: {for (final n in went) n.was ?? n.id},
        refused: [for (final r in (j['refused'] as List?) ?? const []) (id: '${r['id']}', code: '${r['code']}', message: t('${r['message']}'))],
        nodes: went,
      ),
      went: j['went'] ?? went.length,
    );
  }

  /// What putting the photos in order would do, or null: this server is from before it could.
  Future<ArrangePlan?> planArrange(Map<String, dynamic> how) async {
    try {
      return ArrangePlan.fromJson(await _json('POST', '/photos/arrange', body: {...how, 'plan': true}));
    } on ApiError catch (e) {
      if (e.status == 404 || e.status == 405) return null;
      rethrow;
    }
  }

  /// Says of files that were there before the phone came to send them which of its [albums] they are of. Answers of how many
  /// the server did not know it.
  Future<int> sayPhoneAlbums(Map<String, List<String>> albums) async => (await _json('POST', '/photos/phone-albums', body: {'albums': albums}))['noted'];

  Future<WorkAnswer> arrange(Map<String, dynamic> how) async => _worked(await _json('POST', '/photos/arrange', body: {...how, 'background': true}), copy: false);

  /// What the server moves and copies for this person now, and what of it was over in the last minutes.
  Future<List<ServerWork>> works() async => [for (final w in (await _json('GET', '/me/work'))['items']) ServerWork.fromJson(Map<String, dynamic>.from(w))];
  Future<WorkAnswer> workOver(String id) async {
    final j = await _json('GET', '/me/work/$id') as Map;
    return _worked(j, copy: j['work']['kind'] == 'copy');
  }

  Future<void> stopWork(String id) => _json('DELETE', '/me/work/$id');

  /// Many marked as favorites, or unmarked (K1774).
  Future<ManyResult> favoriteMany(List<Node> nodes, bool on) => _inParts(nodes, '/me/favorites', 'done', (part) => {'on': on, 'ids': [for (final n in part) n.id]}, (n) => setFavorite(n.id, on));

  /// Many out of an album (K1774): those this person may take out go.
  Future<void> removeManyFromAlbum(String album, List<Node> nodes) =>
      _inParts(nodes, '/albums/$album/items/remove', null, (part) => {'ids': [for (final n in part) n.id]}, (n) => removeFromAlbum(album, n.id));

  /// Many to the trash and out of it for good with no word of it among the jobs, for the vault: what it deletes shows
  /// nowhere else either.
  Future<ManyResult> trashQuietly(List<Node> nodes) => _inParts(nodes, '/nodes/trash', 'trashed', (part) => {'items': [for (final n in part) {'id': n.id, 'rev': n.rev}]}, trash);
  Future<ManyResult> purgeMany(List<Node> nodes) => _inParts(nodes, '/trash/purge', 'purged', (part) => {'ids': [for (final n in part) n.id]}, purge);

  /// Sends [nodes] a thousand at a time to [path]; what went is the list under [key] (IDs, or nodes).
  /// A server without [path] answers 404 to the first part: then each goes with [one], six at once.
  Future<ManyResult> _inParts(List<Node> nodes, String path, String? key, Map<String, dynamic> Function(List<Node> part) body, Future<void> Function(Node) one,
      {void Function(int answered)? progress}) async {
    final done = <String>{}, refused = <Refused>[], back = <Node>[];
    for (var i = 0; i < nodes.length; i += 1000) {
      final part = nodes.sublist(i, min(i + 1000, nodes.length));
      final Map j;
      try {
        j = await _json('POST', path, body: body(part));
      } on ApiError catch (e) {
        if (i > 0 || e.status != 404 || e.code != 'not_found') rethrow;
        return _oneByOne(nodes, one, progress);
      }
      if (key == null) {
        done.addAll(part.map((n) => n.id));
      } else {
        for (final x in j[key] as List) {
          if (x is Map) {
            final n = Node.fromJson(Map<String, dynamic>.from(x));
            back.add(n);
            done.add(n.id);
          } else {
            done.add('$x');
          }
        }
      }
      refused.addAll([for (final r in (j['refused'] as List?) ?? const []) (id: '${r['id']}', code: '${r['code']}', message: t('${r['message']}'))]);
      progress?.call(i + part.length);
    }
    return (done: done, refused: refused, nodes: back);
  }

  Future<ManyResult> _oneByOne(List<Node> nodes, Future<void> Function(Node) one, void Function(int answered)? progress, {int lanes = 6}) async {
    final done = <String>{}, refused = <Refused>[];
    var answered = 0;
    await eachAtOnce(nodes, lanes, (Node n) async {
      try {
        await one(n);
        done.add(n.id);
      } on ApiError catch (e) {
        if (e.status == 0) rethrow; // no connection: the rest would fail the same
        refused.add((id: n.id, code: e.code, message: e.message));
      }
      progress?.call(++answered);
    });
    return (done: done, refused: refused, nodes: const <Node>[]);
  }

  /// What a file was before, the newest first.
  Future<List<FileVersion>> versions(String id) async => [for (final v in (await _json('GET', '/nodes/$id/versions'))['items']) (id: v['id'] as String, rev: v['rev'] as int, size: v['size'] as int, at: v['created_at'] as int)];

  /// Makes an earlier version the file again; what it is now is kept as a version.
  Future<Node> restoreVersion(Node n, String version) async => Node.fromJson(await _json('POST', '/nodes/${n.id}/versions/$version/restore', headers: _rev(n)));

  /// Keeps only the newest [keep] earlier contents of a file.
  Future<void> trimVersions(String id, int keep) async => _json('DELETE', '/nodes/$id/versions?keep=$keep');

  Future<Node> node(String id) async => Node.fromJson(await _json('GET', '/nodes/${Uri.encodeComponent(id)}'))..ownershipUnknown = true;

  /// The folders from the top of My files down to [id], it too.
  Future<List<Node>> path(String id) async => _nodes(await _json('GET', '/nodes/${Uri.encodeComponent(id)}/path'));

  Future<void> move(Node n, String parent) => _json('PATCH', '/nodes/${n.id}', body: {'parent_id': parent}, headers: _rev(n));

  /// A new password for WebDAV (VLC, file managers): shown this once, never again.
  /// With two-factor on it wants a code as well, and says `totp_required` without one.
  Future<String> createAppPassword(String name, String password, {String? code}) async =>
      (await _json('POST', '/me/app-passwords', body: {'name': name, 'password': password, 'code': ?code}))['secret'] as String;

  Future<List<dynamic>> appPasswords() async => (await _json('GET', '/me/app-passwords'))['items'];

  Future<void> renameAppPassword(String id, String name) => _json('PATCH', '/me/app-passwords/$id', body: {'name': name});

  Future<void> deleteAppPassword(String id) => _json('DELETE', '/me/app-passwords/$id');

  /// The SHA-256 of a file as the server stores it, and the revision it read.
  Future<(String, int)> sha256(String id) async {
    final j = await _json('GET', '/nodes/$id/sha256');
    return (j['sha256'] as String, (j['rev'] as num).toInt());
  }

  Future<void> copy(Node n, String parent) => _json('POST', '/nodes/${n.id}/copy', body: {'parent_id': parent});

  Future<void> compress(String parent, String name, List<Node> nodes) => _json('POST', '/nodes/$parent/compress', body: {'name': name, 'ids': [for (final n in nodes) n.id]});

  Future<Map<String, dynamic>> vault() async => await _json('GET', '/me/vault');

  /// Stores the vault's header. [revision] is the one read, so that two devices cannot overwrite each other.
  /// Answers its revision then, and which vault it is ([Vault.began]).
  Future<({int revision, int? began})> setVault(String header, int revision) async {
    final now = await _json('PUT', '/me/vault', body: {'header': header, 'revision': revision});
    return (revision: now['revision'] as int, began: now['began'] as int?);
  }

  /// The vault only in the app, or in a browser too. Turning it off is the app's alone.
  Future<void> setVaultAppOnly(bool on) => _json('PUT', '/me/vault/app-only', body: {'on': on});

  Future<List<dynamic>> vaultItems() async => (await _json('GET', '/me/vault/items'))['items'];

  /// Starts the vault over: everything in it goes for good. Needs the account password.
  Future<void> deleteVault(String password) => _json('POST', '/me/vault/delete', body: {'password': password});

  /// [began] is the vault it was sealed for: another one, begun since, takes nothing of it.
  Future<void> setVaultItem(String id, String meta, {int? began}) => _json('PUT', '/me/vault/items/$id', body: {'meta': meta, 'began': ?began});

  /// Which of these contents are safely here: the server reads and hashes its own files to say so.
  /// [backup]: which of them a backup need not send, wherever they are; never for what is about to be deleted.
  /// What this person's phones back up besides photos, as their apps wrote it down (ADR 0110).
  Future<List<({String id, String name, List<Map<String, dynamic>> folders})>> phones() async =>
      [for (final p in (await _json('GET', '/me/phones'))['items']) (id: p['id'] as String, name: p['name'] as String, folders: (p['folders'] as List).cast<Map<String, dynamic>>())];
  Future<void> keepPhone(String id, String name, List<Map<String, dynamic>> folders) => _json('PUT', '/me/phones/$id', body: {'name': name, 'folders': folders});
  Future<void> forgetPhone(String id) => _json('DELETE', '/me/phones/$id');

  Future<List<({String sha256, int size, String id})>> verifyContents(List<({String sha256, int size})> wanted, {bool known = false, bool backup = false}) async {
    final j = await _json('POST', '/files/verify', body: {
      if (known) 'known': true,
      if (backup) 'backup': true,
      'items': [for (final c in wanted) {'sha256': c.sha256, 'size': c.size}],
    });
    return [for (final c in j['items']) (sha256: c['sha256'] as String, size: (c['size'] as num).toInt(), id: c['id'] as String)];
  }

  /// What each of these files is to what the phone has: 'same', 'edited', 'other' or 'gone' (ADR 0085).
  Future<List<String>> compareFiles(List<({String id, String sha256, int size})> wanted, {bool known = false}) async {
    final j = await _json('POST', '/files/compare', body: {
      if (known) 'known': true,
      'items': [for (final c in wanted) {'id': c.id, 'sha256': c.sha256, 'size': c.size}],
    });
    // Not an answer to this: something else on the way, such as a sign-in page of the network. Nothing is deleted on it.
    if (j case {'items': final List items} when items.length == wanted.length && items.every((c) => c is Map && c['state'] is String)) {
      return [for (final c in items) c['state'] as String];
    }
    throw ApiError(0, 'network', t('Something went wrong'));
  }

  /// Which of these files are gone from here: deleted, in the trash, or in something that is. At most 500.
  Future<Set<String>> goneOf(List<String> ids) async =>
      {for (final id in (await _json('POST', '/files/gone', body: {'ids': ids}))['gone'] as List) id as String};

  /// Of these, those that are gone and that this account never had, as far as the server knows: lost when a backup was put back, not
  /// deleted by somebody. A server from before it could say that tells what is gone. At most 500.
  Future<Set<String>> neverHad(List<String> ids) async {
    try {
      final j = await _json('POST', '/files/gone', body: {'ids': ids, 'never': true});
      return {for (final id in (j['never'] ?? j['gone']) as List) id as String};
    } on ApiError catch (e) {
      if (e.status != 400) rethrow;
      return goneOf(ids);
    }
  }

  /// The newest entry in the server's journal, and whether it is not past [known], one it gave before: then a backup was put back
  /// (ADR 0108). Null: a server from before 0.10.5, which cannot say.
  Future<ServerMark?> mark(String? known) async {
    try {
      final j = await _json('GET', '/changes?cursor=0&limit=1&mark=${Uri.encodeQueryComponent(known ?? '')}');
      if (j case {'mark': final String mark, 'went_back': final bool back}) return (mark: mark, wentBack: back);
      return null;
    } on ApiError catch (e) {
      if (e.status == 404 || e.status == 405) return null;
      rethrow;
    }
  }

  /// Which of these lengths some file here has: only those can be here already. At most 500.
  Future<Set<int>> haveSizes(List<int> sizes) async =>
      {for (final s in (await _json('POST', '/files/sizes', body: {'sizes': sizes}))['sizes'] as List) (s as num).toInt()};

  /// People on this server by the start of their name.
  /// People on this server by any word of their name or their username, a page at a time (K714).
  Future<({List<Person> people, bool more})> searchUsers(String q, {int offset = 0}) async {
    final got = await _json('GET', '/users/search?q=${Uri.encodeQueryComponent(q)}${offset > 0 ? '&offset=$offset' : ''}');
    return (people: [for (final p in got['items']) Person(p['username'], p['display_name'] ?? '')], more: got['more'] == true);
  }

  /// For one person, who finds it under Shared with me. Nobody else can use it.
  Future<void> shareWith(Node n, String username) => _json('POST', '/nodes/${n.id}/shares', body: {'username': username});

  /// Makes this session the app's own with the account password (review F1): one got through the
  /// server's page is not, and a vault "only in the app" gives it no header until then.
  Future<void> confirmApp(String password, {String? code}) => _json('POST', '/auth/app-confirm', body: {'password': password, 'code': ?code});

  /// The links of one item, those for one account too (they have a recipient).
  Future<List<Map<String, dynamic>>> nodeLinks(String id) async => [for (final l in (await _json('GET', '/nodes/$id/links'))['items']) Map<String, dynamic>.from(l)];

  /// A shared path stops at the shared folder, whose parent is still recorded.
  Future<bool> canLinkNodes(List<Node> nodes) async {
    final checked = <String>{};
    try {
      for (final n in nodes) {
        if (!n.canOwnLink) return false;
        if (!n.ownershipUnknown || !checked.add(n.isDir ? n.id : n.parentId ?? n.id)) continue;
        final trail = await path(n.id);
        if (trail.isEmpty || trail.first.parentId != null) return false;
      }
      return true;
    } on ApiError {
      return false;
    }
  }

  /// Every link this account has given out, with the node each opens.
  Future<List<Map<String, dynamic>>> allLinks() async => [for (final l in (await _json('GET', '/links'))['items']) Map<String, dynamic>.from(l)];

  /// Its name, what it allows, its password or its end (K602). Its address stays.
  Future<void> updateLink(String id, Map<String, dynamic> change) => _json('PATCH', '/links/$id', body: change);

  /// What I share with people on this server (K715): my folders with members, and links for one account.
  Future<Map<String, dynamic>> sharedByMe() async => Map<String, dynamic>.from(await _json('GET', '/shared-by-me'));

  Future<void> revokeLink(String id) => _json('DELETE', '/links/$id');

  /// Keep the id returned by POST so edits always address this exact link.
  Future<Map<String, dynamic>> enableLink(List<Node> nodes) async {
    final several = nodes.length > 1;
    return Map<String, dynamic>.from(await _json('POST', several ? '/links' : '/nodes/${nodes.single.id}/links', body: {
      if (several) 'items': [for (final n in nodes) n.id],
      'allow_download': true,
      if (!several) 'allow_upload': false,
    }));
  }

  // The locked folder (ADR 0064): what is in it is given out only while this session has it open.

  /// Whether it is open for this session, and whether this session has a key to open it with. Null: a server from
  /// before the locked folder.
  Future<({bool open, bool hasKey})?> lockedState() async {
    try {
      final j = await _json('GET', '/locked');
      return (open: j['open'] == true, hasKey: j['has_key'] == true);
    } on ApiError catch (e) {
      if (e.status == 404) return null;
      rethrow;
    }
  }

  /// A key to open it with from now on, for the account's password. It opens it, too.
  Future<String> makeLockedKey(String password) async => (await _json('POST', '/locked/key', body: {'password': password}))['key'];
  Future<void> dropLockedKey() => _json('DELETE', '/locked/key');
  Future<void> openLocked(String key) => _json('POST', '/locked/open', body: {'key': key});
  Future<void> closeLocked() => _json('POST', '/locked/close');

  /// Something asked of it, so that the server does not close it while a film of it plays from this phone.
  Future<void> keepLockedOpen() => _json('GET', '/locked/items?offset=0&limit=1');

  static Node _locked(Map<String, dynamic> j) => Node.fromJson(j)..locked = true;

  Future<List<Node>> lockedItems({void Function(List<Node> soFar)? onPage}) => _allOf((offset, limit) async {
        final j = Map<String, dynamic>.from(await _json('GET', '/locked/items?offset=$offset&limit=$limit'));
        return j..['more'] = offset + (j['items'] as List).length < (j['total'] as int);
      }, onPage, read: _locked);

  static Future<void> _noSuch(Node _) => throw ApiError(404, 'not_found', t('Something went wrong'));

  Future<ManyResult> lockMany(List<Node> nodes) => _inParts(nodes, '/locked/items', 'locked', (part) => {'ids': [for (final n in part) n.id]}, _noSuch);
  Future<ManyResult> unlockMany(List<Node> nodes) => _inParts(nodes, '/locked/restore', 'restored', (part) => {'ids': [for (final n in part) n.id]}, _noSuch);
  Future<ManyResult> purgeLocked(List<Node> nodes) => _inParts(nodes, '/locked/purge', 'purged', (part) => {'ids': [for (final n in part) n.id]}, _noSuch);

  /// Whether that locked file is these very bytes on the server's disk now: asked before the only other copy goes.
  Future<bool> lockedHolds(String id, String sha256, int size) async {
    try {
      return (await _json('POST', '/locked/items/$id/verify', body: {'sha256': sha256, 'size': size}))['same'] == true;
    } on ApiError catch (e) {
      if (e.status == 404) return false; // not there any more
      rethrow;
    }
  }

  /// Which of these are in the locked folder now.
  Future<Set<String>> lockedHeld(Iterable<String> ids) async {
    final all = ids.toSet().toList(), held = <String>{};
    for (var i = 0; i < all.length; i += 1000) {
      held.addAll(((await _json('POST', '/locked/held', body: {'ids': all.skip(i).take(1000).toList()}))['held'] as List).cast<String>());
    }
    return held;
  }

  /// A file of this phone straight into the locked folder: it is in no other list for a moment either. Taken out
  /// later it goes to [folder].
  Future<String> uploadLocked(File file, String folder, {required String name, int? mtime, String? resume, Future<void> Function(String location)? started, void Function(int sent, int total)? progress, bool Function()? cancelled}) async {
    final source = FileData(file);
    try {
      return await _sendParts(source, folder, serverName(name), resume, 'rename', null, mtime, null, started, progress, cancelled, null, null, locked: true);
    } finally {
      await source.close();
    }
  }

  /// The first bytes of a file.
  Future<Uint8List> readStart(Node n, int count) async {
    final res = await _http.get(_uri('/nodes/${n.id}/content?download=1'), headers: {...auth, 'Range': 'bytes=0-${count - 1}'});
    _noPage(res);
    if (res.statusCode != 206 && res.statusCode != 200) throw ApiError(res.statusCode, 'http_error', t('Something went wrong'));
    return res.bodyBytes.length > count ? res.bodyBytes.sublist(0, count) : res.bodyBytes;
  }

  /// [length] bytes of a file from [from] on (K918): a vault film is read a piece at a time.
  Future<Uint8List> readRange(Node n, int from, int length) async {
    final res = await _http.get(_uri('/nodes/${n.id}/content?download=1'), headers: {...auth, 'Range': 'bytes=$from-${from + length - 1}'});
    _noPage(res);
    if (res.statusCode == 206) return res.bodyBytes;
    if (res.statusCode == 200 && res.bodyBytes.length >= from) return res.bodyBytes.sublist(from, min(res.bodyBytes.length, from + length));
    throw ApiError(res.statusCode, 'http_error', t('Something went wrong'));
  }

  /// A plain address for another app, as a player that streams: it cannot send our sign-in. It lives
  /// for a few hours and reaches only this file.
  Future<String> streamUrl(Node n) async {
    final j = await _json('POST', '/nodes/${n.id}/links', body: {'allow_download': true, 'allow_upload': false, 'expires_at': DateTime.now().add(const Duration(hours: 6)).millisecondsSinceEpoch});
    return '$base/api/v1/public/${j['token']}/nodes/${n.id}/content';
  }

  /// The film in a motion photo (ADR 0066).
  String motionUrl(Node n) => '${contentUrl(n)}&motion=1';

  /// Whether there is one. A server from before it says the photo itself, whatever was asked.
  Future<bool> hasMotion(Node n) async {
    final res = await _http.head(Uri.parse(motionUrl(n)), headers: auth);
    if (res.statusCode != 200 && res.statusCode != 404) throw ApiError(res.statusCode, 'motion', '');
    return res.statusCode == 200 && (res.headers['content-type'] ?? '').startsWith('video/');
  }

  String contentUrl(Node n) => n.locked ? '$base/api/v1/locked/items/${n.id}/content?v=${n.rev}' : n.album != null ? '$base/api/v1/albums/${n.album}/items/${n.id}/content?v=${n.rev}' : '$base/api/v1/nodes/${n.id}/content?v=${n.rev}';

  String versionUrl(String id, FileVersion v) => '$base/api/v1/nodes/$id/versions/${v.id}/content';
  String versionPictureUrl(String id, FileVersion v, int size) => '$base/api/v1/nodes/$id/versions/${v.id}/thumbnail?size=$size&v=${v.rev}';

  // What is in the trash has its own address: the server keeps those apart from the living files.
  String thumbnailUrl(Node n, {int size = 256}) => n.locked ? '$base/api/v1/locked/items/${n.id}/thumbnail?size=$size&v=${n.rev}' : n.album != null
      ? '$base/api/v1/albums/${n.album}/items/${n.id}/thumbnail?size=$size&v=${n.rev}'
      : '$base/api/v1/${n.trashedAt == null ? 'nodes' : 'trash'}/${n.id}/thumbnail?size=$size&v=${n.rev}';

  /// Saves a file to [to], through a part file, so a broken download leaves nothing that looks whole.
  /// [resume] goes on from what an earlier try left in the .part file, and leaves it there for the next
  /// one when this one stops or breaks. What the server called that content is kept beside it, and it goes on
  /// only if it is still that: a file replaced meanwhile, of the same length, would come out as half of each.
  Future<File> download(Node n, File to, {void Function(int)? progress, String? linkToken, bool Function()? cancelled, bool resume = false, Future<void>? abort}) async {
    final path = linkToken != null ? '/public/$linkToken/nodes/${n.id}/content?download=1'
        : n.album != null ? '/albums/${n.album}/items/${n.id}/content?download=1' : '/nodes/${n.id}/content?download=1';
    final part = File('${to.path}.part');
    final tagFile = File('${to.path}.part.tag');
    Future<void> dropPart() async {
      for (final f in [tagFile, part]) {
        if (await f.exists()) await f.delete();
      }
    }

    final tag = resume && await part.exists() && await tagFile.exists() ? (await tagFile.readAsString()).trim() : '';
    var got = tag.isEmpty ? 0 : await part.length();
    if (abort != null && (cancelled?.call() ?? false)) throw const Cancelled();
    final req = http.AbortableRequest('GET', _uri(path), abortTrigger: abort)..headers.addAll(linkToken == null ? auth : linkAuth);
    if (got > 0) {
      req.headers['Range'] = 'bytes=$got-';
      req.headers['If-Range'] = tag;
    }
    final res = await _http.send(req);
    _noPage(res); // before what came so far is taken for older and thrown away
    if (got > 0 && res.statusCode == 416) {
      // More here than the server has: not what this should be. Next time from the start.
      await dropPart();
      throw ApiError(0, 'incomplete', t('Network error')); // not out of reach: trying again would not help (K1112)
    }
    if (res.statusCode != 200 && res.statusCode != 206) throw ApiError(res.statusCode, 'http_error', t('Something went wrong'));
    // A server that ignores the range sends it all, from the first byte.
    final appending = res.statusCode == 206 && got > 0 && (res.headers['content-range'] ?? '').startsWith('bytes $got-');
    if (!appending) {
      got = 0;
      await dropPart(); // first, so that the name written next is never beside older bytes
      final now = res.headers['etag'] ?? res.headers['last-modified'] ?? '';
      if (resume && now.isNotEmpty && !now.startsWith('W/')) await tagFile.writeAsString(now, flush: true);
    }
    final sink = part.openWrite(mode: appending ? FileMode.writeOnlyAppend : FileMode.writeOnly);
    if (got > 0) progress?.call(got);
    try {
      await for (final data in res.stream) {
        if (cancelled?.call() ?? false) throw const Cancelled();
        sink.add(data);
        got += data.length;
        progress?.call(got);
      }
      await sink.close();
    } catch (_) {
      await sink.close();
      if (!resume) await dropPart();
      rethrow;
    }
    if (cancelled?.call() ?? false) {
      if (!resume) await dropPart();
      throw const Cancelled();
    }
    if (got != n.size) {
      await dropPart();
      throw ApiError(0, 'incomplete', t('Network error'));
    }
    if (await tagFile.exists()) await tagFile.delete();
    return part.rename(to.path);
  }

  static String _b64(String s) => base64.encode(utf8.encode(s));

  /// Uploads with tus. A broken connection is retried from the byte the server has.
  ///
  /// [resume] is a location [started] gave earlier, for an upload another run left
  /// unfinished. It is a path, so a token only ever goes to this server. If that upload
  /// is gone or was for a file of another size, this one starts over.
  Future<String> upload(File file, String parent,
          {String? name, String? resume, String onConflict = 'rename', int? mtime, String? album, Future<void> Function(String location)? started, void Function(int sent, int total)? progress, bool Function()? cancelled, bool Function()? keep, Future<void> Function(int at, int total)? before}) =>
      uploadData(FileData(file), parent, name: name ?? file.uri.pathSegments.last, resume: resume, onConflict: onConflict, mtime: mtime, album: album, started: started, progress: progress, cancelled: cancelled, keep: keep, before: before);

  /// Gives up an upload that was kept to go on with, at a location [started] gave.
  Future<void> dropUpload(String location) => _http.delete(Uri.parse('$base$location'), headers: {...auth, 'Tus-Resumable': '1.0.0'}).catchError((_) => http.Response('', 0));

  /// The same from anything that can be read in parts. It closes [source]. [before] is asked before anything is
  /// made on the server and before each part, with how far it is, and may end it by throwing: a phone that has left
  /// its Wi-Fi. What is there stays for [resume]; with no [started] nobody knows where that is, and it goes.
  Future<String> uploadData(UploadData source, String parent,
      {required String name, String? resume, String onConflict = 'rename', Node? replacing, int? mtime, String? album, Future<void> Function(String location)? started, void Function(int sent, int total)? progress, bool Function()? cancelled, bool Function()? keep, Future<void> Function(int at, int total)? before}) async {
    try {
      // A name the server would refuse goes as one that looks the same (K1703: WhatsApp's "DOC-….").
      return await _sendParts(source, parent, replacing?.name ?? serverName(name), resume, replacing == null ? onConflict : 'replace_if_match', replacing, mtime, album, started, progress, cancelled, keep, before);
    } finally {
      await source.close();
    }
  }

  Future<String> _sendParts(UploadData source, String parent, String fileName, String? resume, String onConflict, Node? replacing, int? mtime, String? album, Future<void> Function(String location)? started, void Function(int sent, int total)? progress, bool Function()? cancelled, bool Function()? keep, Future<void> Function(int at, int total)? before, {bool locked = false}) async {
    final total = await source.length();
    // A part that does not move is given up and sent again, and Stop ends one on its way, not only the next.
    final outer = Patience.now;
    final line = Patience(answer: Patience.part, stop: () => (cancelled?.call() ?? false) || (outer?.stopped ?? false));
    Future<T> patiently<T>(Future<T> Function() work) => Patience.held(line, work);
    Uri? url;
    var offset = 0, failures = 0, resumed = false, busy = false;
    if (resume != null) {
      if (await _insist(() => patiently(() => uploadAt(resume))) case (:final length, :final have) when length == total) {
        offset = have;
        url = Uri.parse('$base$resume');
        resumed = true;
      }
    }
    await before?.call(offset, total);
    if (url == null) {
      var dated = mtime != null;
      Future<http.Response> create() async {
        try {
          return await patiently(() => _http.post(_uri('/uploads'), headers: {
                ...auth,
                'Tus-Resumable': '1.0.0',
                'Upload-Length': '$total',
                if (replacing != null) 'If-Match': '"${replacing.rev}"',
                'Upload-Metadata': 'filename ${_b64(fileName)},parent_id ${_b64(parent)},on_conflict ${_b64(onConflict)}${dated ? ',mtime ${_b64('$mtime')}' : ''}${album == null ? '' : ',album ${_b64(album)}'}${replacing == null ? '' : ',replaces ${_b64(replacing.id)}'}${onConflict == 'rename' && !locked ? ',once ${_b64('1')}' : ''}${locked ? ',locked ${_b64('1')}' : ''}',
              }));
        } on TlsException {
          throw ApiError(0, 'tls', t('Network error'));
        } on SocketException {
          throw ApiError(0, 'network', t('Network error'));
        } on http.ClientException {
          throw ApiError(0, 'network', t('Network error'));
        }
      }

      // An empty file is there with this one request: asked twice, it would be there twice.
      var created = total == 0 ? await create() : await _insist(create);
      if (created.statusCode == 400 && dated) {
        // A date before 1970, or ahead of the server's clock: better there without it than not at all.
        dated = false;
        created = total == 0 ? await create() : await _insist(create);
      }
      if (created.statusCode != 201) {
        Map<String, dynamic>? err;
        try {
          err = (_decode(created) as Map<String, dynamic>)['error'];
        } catch (_) {}
        // Neither made nor refused: not from the server, and it waits, as with a proxy whose server is away.
        throw ApiError(created.statusCode < 400 ? 502 : created.statusCode, err?['code'] ?? 'http_error', t(err?['message'] ?? 'Upload failed'));
      }
      final done = created.headers['kept-node-id'];
      if (done != null) return done;
      final location = created.headers['location']!;
      url = Uri.parse('$base$location');
      await started?.call(location);
    }
    for (;;) {
        if (cancelled?.call() ?? false) {
          // Gone from the server at once: nothing half sent stays or turns up as a broken file. Unless it
          // is to go on later.
          if (!(keep?.call() ?? false)) await _http.delete(url, headers: {...auth, 'Tus-Resumable': '1.0.0'}).catchError((_) => http.Response('', 0));
          throw const Cancelled();
        }
        try {
          await before?.call(offset, total);
        } catch (_) {
          if (started == null) await _http.delete(url, headers: {...auth, 'Tus-Resumable': '1.0.0'}).catchError((_) => http.Response('', 0));
          rethrow;
        }
        try {
          final size = min(chunk, total - offset);
          await uploadMemory.take(size);
          final http.Response res;
          final List<int> data;
          try {
            data = await source.read(offset, size);
            res = await patiently(() => _http.patch(url!, body: data, headers: {
              ...auth,
              'Tus-Resumable': '1.0.0',
              'Upload-Offset': '$offset',
              'Content-Type': 'application/offset+octet-stream',
            }));
          } finally {
            uploadMemory.give(size);
          }
          if (res.statusCode == 409) {
            offset = await patiently(() => _offset(url!));
            continue;
          }
          // One kept from an earlier run, whose folder on the server has since gone (deleted, moved, made
          // again): it can never arrive there. It is dropped, and the file goes afresh where it goes now
          // (K1705: two WhatsApp videos stopped the night before failed with 404 every run after).
          if (resumed && (res.statusCode == 404 || res.statusCode == 410)) {
            await _http.delete(url, headers: {...auth, 'Tus-Resumable': '1.0.0'}).catchError((_) => http.Response('', 0));
            return await _sendParts(source, parent, fileName, null, onConflict, replacing, mtime, album, started, progress, cancelled, keep, before, locked: locked);
          }
          // The server still holds it for the connection before this one, which ended in the middle (the app was
          // closed, and its backup goes on in the background): it lets go in a moment.
          busy = res.statusCode == 423;
          if (res.statusCode >= 400 && res.statusCode < 500 && !busy) {
            throw ApiError(res.statusCode, 'upload', t('Upload failed ({status})', {'status': res.statusCode}));
          }
          if (res.statusCode != 204) throw const SocketException('server error');
          offset = int.parse(res.headers['upload-offset'] ?? '${offset + data.length}');
          failures = 0;
          outer?.away?.call(false);
          progress?.call(offset, total);
          final node = res.headers['kept-node-id'];
          if (node != null) return node;
        } on ApiError {
          rethrow;
        } on Cancelled {
          if (!(cancelled?.call() ?? false)) rethrow; // the whole run ends, and goes on from here another time
        } on Exception {
          // Busy for so long: this file waits for the next run, and the others go on.
          if (++failures > maxRetries) throw busy ? ApiError(423, 'upload', t('Upload failed ({status})', {'status': 423})) : ApiError(0, 'network', t('Network error'));
          if (!busy) outer?.away?.call(true);
          try {
            await line.unlessStopped(wait(Duration(seconds: min(30, 1 << failures))));
            offset = await patiently(() => _offset(url!));
          } on Exception {
            // Still offline: the next round tries again. Stopped: it sees that first.
          }
        }
    }
  }

  /// How far the upload at [location] is, one [started] gave earlier. Null: the server has it no more. Only its own word
  /// counts for that: with no answer it throws, as any other request, and the upload is asked for again later. Taken for
  /// gone, a video of 3 GB began at 0 each time the line went (the owner, 2026-12-22).
  Future<({int length, int have})?> uploadAt(String location) async {
    final http.Response res;
    try {
      res = await _http.head(Uri.parse('$base$location'), headers: {...auth, 'Tus-Resumable': '1.0.0'});
    } on TlsException {
      throw ApiError(0, 'tls', t('Network error'));
    } on SocketException {
      throw ApiError(0, 'network', t('Network error'));
    } on http.ClientException {
      throw ApiError(0, 'network', t('Network error'));
    }
    if (res.statusCode == 404 || res.statusCode == 410) return null;
    final length = int.tryParse(res.headers['upload-length'] ?? ''), have = int.tryParse(res.headers['upload-offset'] ?? '');
    if (res.statusCode != 200 || length == null || have == null) throw ApiError(res.statusCode < 400 ? 502 : res.statusCode, 'http_error', t('Upload failed ({status})', {'status': res.statusCode}));
    return (length: length, have: have);
  }

  Future<http.Response> _head(Uri url) async {
    final res = await _http.head(url, headers: {...auth, 'Tus-Resumable': '1.0.0'});
    if (res.statusCode != 200) throw const SocketException('no upload');
    return res;
  }

  Future<int> _offset(Uri url) async => int.parse((await _head(url)).headers['upload-offset'] ?? '0');
}

/// Pictures and videos, each newest first, as one. While one of them is still coming, what is older than its
/// last waits: so nothing is put in above what one looks at.
List<Node> newestFirst(List<({List<Node> items, bool more})> lists) {
  final all = [for (final l in lists) ...l.items]..sort((a, b) => b.when.compareTo(a.when));
  DateTime? known;
  for (final l in lists) {
    if (!l.more) continue;
    if (l.items.isEmpty) return [];
    if (known == null || l.items.last.when.isAfter(known)) known = l.items.last.when;
  }
  return known == null ? all : [for (final n in all) if (!n.when.isBefore(known)) n];
}
