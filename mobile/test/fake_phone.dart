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
  @override
  Future<Set<String>> sent() async => {...marked};
  @override
  Future<void> markSent(Set<String> ids) async => marked = {...ids};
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
