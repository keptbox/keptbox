import 'package:keptbox/api.dart';
import 'package:keptbox/camera_backup.dart';

class FakePhone implements Phone {
  FakePhone(List<MediaItem> items) : shelves = {'camera': items};
  Map<String, List<MediaItem>> shelves;
  Set<String>? chosen;
  bool permission = true, wifi = true;
  Set<String> marked = {};
  final uploads = <String, String>{};
  int released = 0;

  List<MediaItem> get items => shelves['camera']!;
  set items(List<MediaItem> v) => shelves['camera'] = v;

  @override
  Future<bool> hasPermission() async => permission;
  @override
  Future<bool> onWifi() async => wifi;
  @override
  Future<List<Album>> albums() async => [for (final e in shelves.entries) Album(e.key, e.key, () async => e.value)];
  @override
  Future<Set<String>?> chosenAlbums() async => chosen;

  Map<String, String> destinations = {};
  @override
  Future<Map<String, String>> albumDestinations() async => destinations;
  Map<String, String> hidden = {};
  Set<String> hiddenSince = {};
  @override
  Future<Map<String, String>> locked(Api api) async => {...hidden};
  @override
  Future<bool> isLocked(String asset) async => hidden.containsKey(asset) || hiddenSince.contains(asset);
  @override
  Future<Set<String>> sent() async => {...marked};
  @override
  Future<void> markSent(Set<String> ids) async => marked = {...ids};
  Map<String, int> lengths = {}; // as the phone's list says; one not in it is not known
  @override
  Future<Map<String, int>> sizes(List<String> ids) async => {for (final id in ids) id: ?lengths[id]};
  Map<String, String> places = {};
  @override
  Future<Map<String, String>> placeIds() async => {...places};
  @override
  Future<void> savePlaceIds(Map<String, String> ids) async => places = {...ids};
  @override
  Future<String?> upload(String key) async => uploads[key];
  @override
  Future<void> saveUpload(String key, String? at) async => at == null ? uploads.remove(key) : uploads[key] = at;
  @override
  Future<void> release() async => released++;
}

/// What a server with nothing on it says to a backup that asks what is there already; null for any other question.
String? nothingThere(Uri asked) => asked.path.endsWith('/files/sizes')
    ? '{"sizes":[]}'
    : asked.path.endsWith('/files/verify')
        ? '{"items":[]}'
        : null;
