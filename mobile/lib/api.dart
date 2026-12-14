import 'pool.dart';
import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';
import 'dart:math';

import 'package:http/http.dart' as http;

import 'i18n.dart';
import 'names.dart';
import 'patience.dart';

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
  ServerAlbum(this.id, this.name, this.owner, {this.mine = false, this.canAdd = false, this.count = 0, this.coverId, this.members = 0, this.updatedAt = 0});
  factory ServerAlbum.fromJson(Map<String, dynamic> j) => ServerAlbum(j['id'], j['name'], AlbumMember.fromJson(j['owner']),
      mine: j['mine'] == true, canAdd: j['can_add'] == true, count: j['count'] ?? 0, coverId: j['cover_id'], members: j['members'] ?? 0, updatedAt: j['updated_at'] ?? 0);
  final String id, name;
  final AlbumMember owner;
  final bool mine, canAdd;
  final int count, members, updatedAt;
  final String? coverId;

  /// Its cover, through the album: it may be someone else's photo.
  String coverUrl(Api api, {int size = 512}) => '${api.base}/api/v1/albums/$id/items/$coverId/thumbnail?size=$size&v=$updatedAt';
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
  Node(this.id, this.name, this.isDir, this.size, this.mime, this.rev, this.mtime, {this.parentId, this.trashedAt, this.durationMs, this.takenAt, this.thumbhash, this.favorite = false});
  factory Node.fromJson(Map<String, dynamic> j) =>
      Node(j['id'], j['name'], j['kind'] == 'dir', j['size'] ?? 0, j['mime'], j['rev'] ?? 0, j['mtime'] ?? 0, parentId: j['parent_id'], trashedAt: j['trashed_at'], durationMs: j['duration_ms'], takenAt: j['taken_at'], favorite: j['favorite'] == true, thumbhash: j['thumbhash']);
  /// As the server says it, so that a list can be kept and read back.
  Map<String, dynamic> toJson() => {'id': id, 'name': name, 'kind': isDir ? 'dir' : 'file', 'size': size, 'mime': mime, 'rev': rev, 'mtime': mtime, 'parent_id': parentId, 'trashed_at': trashedAt, 'duration_ms': durationMs, 'taken_at': takenAt, if (favorite) 'favorite': true, if (thumbhash != null) 'thumbhash': thumbhash};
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

  /// A very small picture of it, to draw at once while the preview comes.
  final String? thumbhash;

  /// Only on this side: whose folder this is, when someone shared it and I keep it in My files (K908).
  String? sharedBy;

  /// Only on this side: opened from a folder someone shared with me, so it is theirs.
  bool ofOthers = false;

  /// Only on this side: someone else's photo in an album I am in (K301, ADR 0034). It opens through the
  /// album's own routes, never as a node, and nothing that would change the file is offered.
  String? album;
  DateTime get when => takenAt != null ? DateTime.fromMillisecondsSinceEpoch(takenAt!, isUtc: true) : DateTime.fromMillisecondsSinceEpoch(mtime);
  bool get isImage => const ['image/jpeg', 'image/png', 'image/gif', 'image/webp', 'image/bmp'].contains(mime);
}

/// One of several files with the same content, and the folder it is in.
typedef DuplicateCopy = ({Node node, String folder});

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
    if (api.stranger) throw http.ClientException('not this server');
    return line.send(request);
  }
}

/// The KeptBox server. Same API as the web app, with a session token as a
/// Bearer token instead of a cookie.
class Api {
  Api(String server, {this.token, http.Client? client}) : base = normalize(server), _line = PatientClient(client ?? lineClient());

  /// Changes with the connection in use: the same server, reached at home or away.
  String base;
  final http.Client _line;
  late final http.Client _http = _KnownServer(this, _line);
  String? token;

  static const chunk = 8 << 20; // per request: below what proxies allow
  static final uploadMemory = MemoryBudget(64 << 20); // eight big files at a time, whatever the setting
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

  /// How this phone is named to the server, so the Devices list says which one: set at start from
  /// Android ("KeptBox Android (Xiaomi 21081111RG; Android 11)").
  static String device = 'KeptBox Android';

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
        return await work();
      } on ApiError catch (e) {
        if (p == null || e.code != 'network' || tries == 4) rethrow;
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
      throw ApiError(0, 'network', t('Offline. This needs the server.'));
    } on http.ClientException {
      throw ApiError(0, 'network', t('Offline. This needs the server.'));
    }
    if (res.statusCode >= 400) {
      Map<String, dynamic>? err;
      try {
        err = (_decode(res) as Map<String, dynamic>)['error'];
      } catch (_) {}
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
  static dynamic _decode(http.Response res) => jsonDecode(utf8.decode(res.bodyBytes));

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

  /// The newest release's Android app, as the server knows it (ADR 0049); null when none is known.
  Future<({String version, String url})?> appUpdate() async {
    final j = await _json('GET', '/updates/app');
    final v = j is Map ? j['version'] : null, u = j is Map ? j['url'] : null;
    if (v is! String || u is! String || v.isEmpty || !u.startsWith('https://')) return null;
    return (version: v, url: u);
  }

  /// A picture of a video, which the server cannot make itself.
  Future<void> putThumbnail(String id, List<int> jpeg) async {
    final node = await _json('GET', '/nodes/$id');
    final res = await _http.put(_uri('/nodes/$id/thumbnail?rev=${node['rev']}'), headers: {...auth, 'Content-Type': 'image/jpeg'}, body: jpeg);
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

  Future<List<Node>> favorites() async => _nodes(await _json('GET', '/me/favorites'));
  Future<void> setFavorite(String id, bool on) => _json(on ? 'PUT' : 'DELETE', '/nodes/$id/favorite');

  /// Files with the same content, those wasting the most first.
  Future<Duplicates> duplicates() async => Duplicates.fromJson(await _json('GET', '/me/duplicates'));

  Future<List<dynamic>> devices() async => (await _json('GET', '/me/devices'))['items'];

  Future<void> signOutDevice(String id) => _json('DELETE', '/me/devices/$id');

  /// A link for one account checks the session cookie, not a Bearer token.
  Map<String, String> get linkAuth => {'User-Agent': 'KeptBox Android', if (token != null) 'Cookie': 'kept_session=$token'};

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

  /// Pictures or videos newest first by when they were taken, all of them, in parts: [onPage] hears what there
  /// is so far. An older server knows only its own date, and no parts.
  Future<List<Node>> browseTaken(String type, {void Function(List<Node> soFar)? onPage}) async {
    try {
      return await _allOf((offset, limit) => _json('GET', '/files?sort=taken&type=$type${_hidden(false)}&limit=$limit&offset=$offset'), onPage);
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
      final found = _nodes(page);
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
  Future<ServerAlbum> createAlbum(String name, {List<String> items = const []}) async => ServerAlbum.fromJson(await _json('POST', '/albums', body: {'name': name, 'items': items}));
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

  Future<List<Node>> browse({String? type, String sort = 'date', int? limit, bool noDisks = false}) async => _nodes(await _json('GET', '/files?sort=$sort${noDisks ? '&no_disks=1' : ''}${_hidden(noDisks)}${limit == null ? '' : '&limit=$limit'}${type == null || type.isEmpty ? '' : '&type=$type'}'));

  /// The start of a text file. The answer is the text itself, not JSON.
  Future<({String text, bool truncated})> text(Node n) async {
    final res = await _http.get(_uri('/nodes/${n.id}/text'), headers: auth);
    if (res.statusCode != 200) throw ApiError(res.statusCode, 'http_error', t('Something went wrong'));
    return (text: utf8.decode(res.bodyBytes, allowMalformed: true), truncated: res.headers['kept-truncated'] == 'true');
  }

  Future<Map<String, dynamic>> archive(Node n) async => await _json('GET', '/nodes/${n.id}/archive');

  /// Unpacks a zip on the server into a new folder beside it, and answers with that folder.
  /// Unpacks a zip into a new folder beside it, or in the folder [into].
  Future<Node> extract(Node n, {String? into}) async => Node.fromJson(await _json('POST', '/nodes/${n.id}/extract', body: into == null ? null : {'parent_id': into}));

  /// One item of an archive, as a file on this phone.
  Future<File> downloadEntry(Node archive, String path, File to) async {
    final res = await _http.send(http.Request('GET', Uri.parse('$base/api/v1/nodes/${archive.id}/archive/entry?path=${Uri.encodeQueryComponent(path)}'))..headers.addAll(auth));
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
  Future<List<Node>> search(String q, [Map<String, String> filters = const {}]) async =>
      _nodes(await _json('GET', '/search?${Uri(queryParameters: {'q': q, ...filters}).query}'));

  List<Node> _nodes(dynamic j) => [for (final n in j['items']) Node.fromJson(n)];

  Future<Node> mkdir(String parent, String name, {bool existOk = false}) async {
    Future<dynamic> make() => _json('POST', '/nodes/${Uri.encodeComponent(parent)}/children', body: {'name': name, 'kind': 'dir', 'exist_ok': existOk});
    return Node.fromJson(await (existOk ? _insist<dynamic>(make) : make()));
  }

  Map<String, String> _rev(Node n) => {'If-Match': '"${n.rev}"'};

  Future<void> rename(Node n, String name) => _json('PATCH', '/nodes/${n.id}', body: {'name': name}, headers: _rev(n));

  Future<void> trash(Node n) => _json('DELETE', '/nodes/${n.id}', headers: _rev(n));

  /// Many to the trash, a thousand in each request (K1770): one request each, 2900 photos took minutes
  /// on the owner's phone. What did not go comes back with why, in the person's language; one that may not
  /// go stops nothing else. A server from before it has no such request: there they go one at a time, six
  /// at once, as before. [progress] hears how many have been answered.
  Future<TrashResult> trashMany(List<Node> nodes, {void Function(int answered)? progress}) async {
    final r = await _inParts(nodes, '/nodes/trash', 'trashed', (part) => {'items': [for (final n in part) {'id': n.id, 'rev': n.rev}]}, trash, progress: progress);
    return (trashed: r.done, refused: r.refused);
  }

  /// The extra copies of same files to the trash (K1775): for each group the one kept and those to go. The
  /// server first compares each with the one kept, byte for byte, and keeps what differs. A server from
  /// before it: each to the trash as before (it matched them by their content's hash).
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
      if (e.status != 404 || e.code != 'not_found') rethrow;
      return trashMany([for (final (_, remove) in groups) ...remove]);
    }
  }

  /// Many back from the trash, the same way (K1774). The nodes as they are now, where the server says.
  Future<ManyResult> restoreMany(List<Node> nodes) => _inParts(nodes, '/trash/restore', 'restored', (part) => {'ids': [for (final n in part) n.id]}, restore);

  /// Many into one folder, each at the revision seen (K1774). Their new revisions are in [ManyResult.nodes].
  Future<ManyResult> moveMany(List<Node> nodes, String parent) =>
      _inParts(nodes, '/nodes/move', 'moved', (part) => {'parent_id': parent, 'items': [for (final n in part) {'id': n.id, 'rev': n.rev}]}, (n) => move(n, parent));

  /// Many marked as favorites, or unmarked (K1774).
  Future<ManyResult> favoriteMany(List<Node> nodes, bool on) => _inParts(nodes, '/me/favorites', 'done', (part) => {'on': on, 'ids': [for (final n in part) n.id]}, (n) => setFavorite(n.id, on));

  /// Many out of an album (K1774): those this person may take out go.
  Future<void> removeManyFromAlbum(String album, List<Node> nodes) =>
      _inParts(nodes, '/albums/$album/items/remove', null, (part) => {'ids': [for (final n in part) n.id]}, (n) => removeFromAlbum(album, n.id));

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

  Future<ManyResult> _oneByOne(List<Node> nodes, Future<void> Function(Node) one, void Function(int answered)? progress) async {
    final done = <String>{}, refused = <Refused>[];
    var answered = 0;
    await eachAtOnce(nodes, 6, (Node n) async {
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

  /// Keeps only the newest [keep] earlier contents of a file.
  Future<void> trimVersions(String id, int keep) async => _json('DELETE', '/nodes/$id/versions?keep=$keep');

  Future<Node> node(String id) async => Node.fromJson(await _json('GET', '/nodes/${Uri.encodeComponent(id)}'));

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
  Future<int> setVault(String header, int revision) async => (await _json('PUT', '/me/vault', body: {'header': header, 'revision': revision}))['revision'];

  /// The vault only in the app, or in a browser too. Turning it off is the app's alone.
  Future<void> setVaultAppOnly(bool on) => _json('PUT', '/me/vault/app-only', body: {'on': on});

  Future<List<dynamic>> vaultItems() async => (await _json('GET', '/me/vault/items'))['items'];

  /// Starts the vault over: everything in it goes for good. Needs the account password.
  Future<void> deleteVault(String password) => _json('POST', '/me/vault/delete', body: {'password': password});

  Future<void> setVaultItem(String id, String meta) => _json('PUT', '/me/vault/items/$id', body: {'meta': meta});

  /// Which of these contents are safely here: the server reads and hashes its own files to say so.
  Future<List<({String sha256, int size, String id})>> verifyContents(List<({String sha256, int size})> wanted, {bool known = false}) async {
    final j = await _json('POST', '/files/verify', body: {
      if (known) 'known': true,
      'items': [for (final c in wanted) {'sha256': c.sha256, 'size': c.size}],
    });
    return [for (final c in j['items']) (sha256: c['sha256'] as String, size: (c['size'] as num).toInt(), id: c['id'] as String)];
  }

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

  /// Every link this account has given out, with the node each opens.
  /// The links of one item, those for one account too (they have a recipient).
  Future<List<Map<String, dynamic>>> nodeLinks(String id) async => [for (final l in (await _json('GET', '/nodes/$id/links'))['items']) Map<String, dynamic>.from(l)];
  Future<List<Map<String, dynamic>>> allLinks() async => [for (final l in (await _json('GET', '/links'))['items']) Map<String, dynamic>.from(l)];

  /// Its name, what it allows, its password or its end (K602). Its address stays.
  Future<void> updateLink(String id, Map<String, dynamic> change) => _json('PATCH', '/links/$id', body: change);

  /// What I share with people on this server (K715): my folders with members, and links for one account.
  Future<Map<String, dynamic>> sharedByMe() async => Map<String, dynamic>.from(await _json('GET', '/shared-by-me'));

  Future<void> revokeLink(String id) => _json('DELETE', '/links/$id');

  Future<String> createLink(Node n, {String? password, int? maxDownloads, DateTime? expires, bool upload = false, int? maxUploadBytes}) async {
    final j = await _json('POST', '/nodes/${n.id}/links', body: {
      'allow_download': !upload,
      'allow_upload': upload,
      'max_upload_bytes': ?maxUploadBytes,
      if (password != null && password.isNotEmpty) 'password': password,
      'max_downloads': ?maxDownloads,
      if (expires != null) 'expires_at': expires.millisecondsSinceEpoch,
    });
    final String url = j['url']; // in full when the server has a public address: this may be the home one
    return url.startsWith('/') ? '$base$url' : url;
  }

  /// One link for several items (K813), for viewing and downloading.
  Future<String> createItemsLink(List<Node> items, {String? password, int? maxDownloads, DateTime? expires}) async {
    final j = await _json('POST', '/links', body: {
      'items': [for (final n in items) n.id],
      'allow_download': true,
      if (password != null && password.isNotEmpty) 'password': password,
      'max_downloads': ?maxDownloads,
      if (expires != null) 'expires_at': expires.millisecondsSinceEpoch,
    });
    final String url = j['url'];
    return url.startsWith('/') ? '$base$url' : url;
  }

  /// The first bytes of a file.
  Future<Uint8List> readStart(Node n, int count) async {
    final res = await _http.get(_uri('/nodes/${n.id}/content?download=1'), headers: {...auth, 'Range': 'bytes=0-${count - 1}'});
    if (res.statusCode != 206 && res.statusCode != 200) throw ApiError(res.statusCode, 'http_error', t('Something went wrong'));
    return res.bodyBytes.length > count ? res.bodyBytes.sublist(0, count) : res.bodyBytes;
  }

  /// [length] bytes of a file from [from] on (K918): a vault film is read a piece at a time.
  Future<Uint8List> readRange(Node n, int from, int length) async {
    final res = await _http.get(_uri('/nodes/${n.id}/content?download=1'), headers: {...auth, 'Range': 'bytes=$from-${from + length - 1}'});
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

  String contentUrl(Node n) => n.album != null ? '$base/api/v1/albums/${n.album}/items/${n.id}/content?v=${n.rev}' : '$base/api/v1/nodes/${n.id}/content?v=${n.rev}';

  // What is in the trash has its own address: the server keeps those apart from the living files.
  String thumbnailUrl(Node n, {int size = 256}) => n.album != null
      ? '$base/api/v1/albums/${n.album}/items/${n.id}/thumbnail?size=$size&v=${n.rev}'
      : '$base/api/v1/${n.trashedAt == null ? 'nodes' : 'trash'}/${n.id}/thumbnail?size=$size&v=${n.rev}';

  /// Saves a file to [to], through a part file, so a broken download leaves nothing that looks whole.
  /// [resume] goes on from what an earlier try left in the .part file, and leaves it there for the next
  /// one when this one stops or breaks. What the server called that content is kept beside it, and it goes on
  /// only if it is still that: a file replaced meanwhile, of the same length, would come out as half of each.
  Future<File> download(Node n, File to, {void Function(int)? progress, String? linkToken, bool Function()? cancelled, bool resume = false}) async {
    final path = linkToken == null ? '/nodes/${n.id}/content?download=1' : '/public/$linkToken/nodes/${n.id}/content?download=1';
    final part = File('${to.path}.part');
    final tagFile = File('${to.path}.part.tag');
    Future<void> dropPart() async {
      for (final f in [tagFile, part]) {
        if (await f.exists()) await f.delete();
      }
    }

    final tag = resume && await part.exists() && await tagFile.exists() ? (await tagFile.readAsString()).trim() : '';
    var got = tag.isEmpty ? 0 : await part.length();
    final req = http.Request('GET', _uri(path))..headers.addAll(linkToken == null ? auth : linkAuth);
    if (got > 0) {
      req.headers['Range'] = 'bytes=$got-';
      req.headers['If-Range'] = tag;
    }
    final res = await _http.send(req);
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
          {String? name, String? resume, String onConflict = 'rename', int? mtime, Future<void> Function(String location)? started, void Function(int sent, int total)? progress, bool Function()? cancelled, bool Function()? keep, Future<void> Function(int at, int total)? before}) =>
      uploadData(FileData(file), parent, name: name ?? file.uri.pathSegments.last, resume: resume, onConflict: onConflict, mtime: mtime, started: started, progress: progress, cancelled: cancelled, keep: keep, before: before);

  /// Gives up an upload that was kept to go on with, at a location [started] gave.
  Future<void> dropUpload(String location) => _http.delete(Uri.parse('$base$location'), headers: {...auth, 'Tus-Resumable': '1.0.0'}).catchError((_) => http.Response('', 0));

  /// The same from anything that can be read in parts. It closes [source]. [before] is asked before anything is
  /// made on the server and before each part, with how far it is, and may end it by throwing: a phone that has left
  /// its Wi-Fi. What is there stays for [resume]; with no [started] nobody knows where that is, and it goes.
  Future<String> uploadData(UploadData source, String parent,
      {required String name, String? resume, String onConflict = 'rename', int? mtime, Future<void> Function(String location)? started, void Function(int sent, int total)? progress, bool Function()? cancelled, bool Function()? keep, Future<void> Function(int at, int total)? before}) async {
    try {
      // A name the server would refuse goes as one that looks the same (K1703: WhatsApp's "DOC-….").
      return await _sendParts(source, parent, serverName(name), resume, onConflict, mtime, started, progress, cancelled, keep, before);
    } finally {
      await source.close();
    }
  }

  Future<String> _sendParts(UploadData source, String parent, String fileName, String? resume, String onConflict, int? mtime, Future<void> Function(String location)? started, void Function(int sent, int total)? progress, bool Function()? cancelled, bool Function()? keep, Future<void> Function(int at, int total)? before) async {
    final total = await source.length();
    // A part that does not move is given up and sent again, and Stop ends one on its way, not only the next.
    final outer = Patience.now;
    final line = Patience(answer: Patience.part, stop: () => (cancelled?.call() ?? false) || (outer?.stopped ?? false));
    Future<T> patiently<T>(Future<T> Function() work) => Patience.held(line, work);
    Uri? url;
    var offset = 0, failures = 0, resumed = false, busy = false;
    if (resume != null) {
      try {
        final old = Uri.parse('$base$resume');
        final head = await patiently(() => _head(old));
        if (head.headers['upload-length'] == '$total') {
          offset = int.parse(head.headers['upload-offset'] ?? '0');
          url = old;
          resumed = true;
        }
      } on Cancelled {
        rethrow;
      } on Exception {
        // Gone, or offline: creating a new one below finds out which.
      }
    }
    await before?.call(offset, total);
    if (url == null) {
      Future<http.Response> create() async {
        try {
          return await patiently(() => _http.post(_uri('/uploads'), headers: {
                ...auth,
                'Tus-Resumable': '1.0.0',
                'Upload-Length': '$total',
                'Upload-Metadata': 'filename ${_b64(fileName)},parent_id ${_b64(parent)},on_conflict ${_b64(onConflict)}${mtime == null ? '' : ',mtime ${_b64('$mtime')}'}',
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
      final created = total == 0 ? await create() : await _insist(create);
      if (created.statusCode != 201) {
        Map<String, dynamic>? err;
        try {
          err = (_decode(created) as Map<String, dynamic>)['error'];
        } catch (_) {}
        throw ApiError(created.statusCode, err?['code'] ?? 'http_error', t(err?['message'] ?? 'Upload failed'));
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
            return await _sendParts(source, parent, fileName, null, onConflict, mtime, started, progress, cancelled, keep, before);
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
          try {
            await line.unlessStopped(wait(Duration(seconds: min(30, 1 << failures))));
            offset = await patiently(() => _offset(url!));
          } on Exception {
            // Still offline: the next round tries again. Stopped: it sees that first.
          }
        }
    }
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
