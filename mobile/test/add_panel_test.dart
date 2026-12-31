import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:image_picker_platform_interface/image_picker_platform_interface.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/backup_monitor.dart';
import 'package:keptbox/by_hand.dart';
import 'package:keptbox/camera_backup.dart';
import 'package:keptbox/connection.dart';
import 'package:keptbox/gallery.dart';
import 'package:keptbox/long_lists.dart';
import 'package:keptbox/network_wait.dart';
import 'package:keptbox/phone_copies.dart';
import 'package:keptbox/phone_match.dart';
import 'package:keptbox/put_where.dart';
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/transfers.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'fake_phone.dart';

// Where what the + menu adds goes (ADR 0080; the owner, 2026-12-23): a picture straight into the folder shared at home.

class _Camera extends ImagePickerPlatform {
  _Camera(this.shot);
  final File shot;
  bool ends = false; // the phone ends the app while the camera is open
  LostDataResponse left = LostDataResponse.empty();
  @override
  Future<XFile?> getImageFromSource({required ImageSource source, ImagePickerOptions options = const ImagePickerOptions()}) =>
      ends ? Completer<XFile?>().future : Future.value(source == ImageSource.camera ? XFile(shot.path) : null);
  @override
  Future<LostDataResponse> getLostData() async {
    final was = left;
    left = LostDataResponse.empty(); // Android's side hands it over once
    return was;
  }
}

// Its one album is where the phone's camera saves.
class _Phone extends FakePhone {
  _Phone() : super([]);
  @override
  Future<List<Album>> albums() async => [Album('camera', 'Camera', () async => items, isCamera: true)];
}

void main() {
  test('a photo just taken is called by its time, not by what the phone hands over', () {
    final at = DateTime(2026, 12, 3, 9, 5, 7);
    expect(shotName('/data/user/0/app/cache/ddda37f8-4a24.jpg', video: false, at: at), 'IMG_20261203_090507.jpg');
    expect(shotName('/cache/REC123.webm', video: true, at: at), 'VID_20261203_090507.webm');
    expect(shotName('/a.b/plain', video: true, at: at), 'VID_20261203_090507.mp4');
    expect(shotName('/a.b/plain', video: false, at: at), 'IMG_20261203_090507.jpg');
  });

  TestWidgetsFlutterBinding.ensureInitialized();
  late Directory dir;
  late List<String> sent;
  var down = false, away = false; // it refuses; it is not reached
  late List<String> kept; // in the phone's gallery
  final placeBefore = listsPlace, pickerBefore = ImagePickerPlatform.instance, galleryBefore = putInGallery, copiesBefore = PhoneCopies.instance;

  setUp(() {
    SharedPreferences.setMockInitialValues({});
    dir = Directory.systemTemp.createTempSync('add');
    listsPlace = () async => dir;
    ByHand.instance = ByHand();
    ImagePickerPlatform.instance = _Camera(File('${dir.path}/shot.jpg')..writeAsStringSync('picture'));
    sent = [];
    kept = [];
    down = away = false;
    PhoneCopies.instance = PhoneCopies()..place = () async => dir;
    putInGallery = (file, {required name, required video, required mtime, path}) async {
      kept.add('$path/${name.replaceFirst(RegExp(r'^IMG_\d{8}_\d{6}'), 'shot')}: ${file.readAsStringSync()}');
      return 'asset 7';
    };
  });
  tearDown(() {
    listsPlace = placeBefore;
    ImagePickerPlatform.instance = pickerBefore;
    putInGallery = galleryBefore;
    PhoneCopies.instance = copiesBefore;
    dir.deleteSync(recursive: true);
  });

  final server = MockClient((r) async {
    final path = r.url.path.split('/api/v1').last;
    if (away) throw http.ClientException('no route');
    if (nothingThere(r.url) case final none?) return http.Response(none, 200);
    http.Response ok(Object j, [int status = 200]) => http.Response(jsonEncode(j), status);
    if (path == '/shared-with-me' && !down) {
      Map<String, dynamic> of(String id, String name, bool add) => {'node': {'id': id, 'name': name, 'kind': 'dir'}, 'shared_by': 'Ada', 'can_add': add, 'can_change': add};
      return ok({'items': [], 'folders': [of('fam', 'Family', true), of('look', 'Only looking', false)]});
    }
    if (path == '/albums' && !down) {
      Map<String, dynamic> of(String id, String name, {bool mine = false, bool add = true, int members = 1}) => {'id': id, 'name': name, 'owner': {'id': 'o', 'display_name': 'Ada'}, 'mine': mine, 'can_add': add, 'members': members, 'count': 1};
      return ok({'items': [of('sea', 'Seaside'), of('seen', 'Not mine to add', add: false), of('alone', 'Nobody else', mine: true, members: 0)]});
    }
    if (path.startsWith('/albums/')) {
      sent.add('$path ${r.body}');
      return ok({'added': 1, 'skipped': 0});
    }
    if (path == '/nodes/root/children' && r.method == 'POST' && !down) return ok({'id': 'cam', 'name': 'Camera', 'kind': 'dir'}, 201);
    if (r.method == 'POST' && path == '/uploads') {
      final m = {for (final kv in r.headers['Upload-Metadata']!.split(',')) kv.split(' ').first: utf8.decode(base64.decode(kv.split(' ').last))};
      sent.add('${m['parent_id']}/${m['filename']!.replaceFirst(RegExp(r'^IMG_\d{8}_\d{6}'), 'shot')}'); // named by its time
      return http.Response('', 201, headers: {'location': '/api/v1/uploads/1', 'upload-offset': '0'});
    }
    if (r.method == 'PATCH') return http.Response('', 204, headers: {'kept-node-id': 'new', 'upload-offset': '${r.bodyBytes.length}'});
    return http.Response(jsonEncode({'error': {'code': 'x', 'message': 'no'}}), 500);
  });

  Future<void> open(WidgetTester tester, {String target = 'root', bool here = false}) async {
    final api = Api('https://k', token: 't', client: server);
    final app = App(api: api, me: Me('robin', 'root'), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(MaterialApp(
      theme: themeOf(KB.dark, Brightness.dark),
      home: Scaffold(body: Builder(builder: (page) => TextButton(onPressed: () => showPanel(page, (_) => AddPanel(app: app, target: target, here: here, outside: page, text: (_) async {})), child: const Text('plus')))),
    ));
    await tester.tap(find.text('plus'));
    await tester.pumpAndSettle();
  }

  /// Takes a picture and waits until so many requests were made: a busy computer takes its time for the file.
  Future<void> shoot(WidgetTester tester, {int requests = 1}) async {
    await tester.runAsync(() async {
      await tester.tap(find.text('Camera'));
      for (var i = 0; i < 40 || i < 800 && sent.length < requests; i++) {
        await tester.pump(const Duration(milliseconds: 50));
        await Future<void>.delayed(const Duration(milliseconds: 10));
      }
    });
    await tester.pump(const Duration(seconds: 10));
    await tester.pumpAndSettle();
  }

  Finder to(String id) => find.byKey(ValueKey('to-$id'));
  bool on(WidgetTester tester, String id) => tester.widget<ChoiceChip>(find.descendant(of: to(id), matching: find.byType(ChoiceChip), matchRoot: true)).selected;

  testWidgets('offers the shared places where I may add, and the page itself is chosen', (tester) async {
    await open(tester);
    expect(on(tester, 'here'), true);
    for (final id in ['fam', 'sea']) {
      expect(to(id), findsOneWidget);
    }
    for (final id in ['look', 'seen', 'alone']) {
      expect(to(id), findsNothing, reason: id);
    }
    await shoot(tester);
    expect(sent, ['cam/shot.jpg'], reason: 'as before: the Camera folder');
  });

  testWidgets('a picture straight into the shared folder; next time it is offered first, and still not chosen by itself', (tester) async {
    await open(tester);
    await tester.tap(to('fam'));
    await tester.pumpAndSettle();
    await shoot(tester);
    expect(sent, ['fam/shot.jpg']);
    await tester.pumpWidget(const SizedBox());
    down = true;
    await open(tester);
    expect(to('fam'), findsOneWidget, reason: 'the one used last, before the server answers');
    expect(on(tester, 'here'), true, reason: 'nothing lands with others unasked');
  });

  testWidgets('a picture into an album goes among my own, then into it; an album takes no folders or documents', (tester) async {
    await open(tester);
    await tester.tap(to('sea'));
    await tester.pumpAndSettle();
    for (final not in ['Files', 'New folder', 'New text document']) {
      expect(find.text(not), findsNothing);
    }
    await shoot(tester, requests: 2);
    expect(sent, ['cam/shot.jpg', '/albums/sea/items {"items":["new"]}']);
  });

  testWidgets('from a folder on screen it goes there', (tester) async {
    await open(tester, target: 'trip', here: true);
    expect(find.text('This folder'), findsOneWidget);
    await shoot(tester);
    expect(sent, ['trip/shot.jpg']);
  });

  // The owner, 2026-12-25: one on the server and one on the phone.
  group('a picture taken here lies in the phone\'s gallery too', () {
    testWidgets('as one of the phone\'s own camera, and stands once on the page of photos', (tester) async {
      final joined = PhoneMatch.instance.joined.value;
      await open(tester);
      await shoot(tester);
      expect(kept, ['DCIM/Camera/shot.jpg: picture']);
      expect(sent, ['cam/shot.jpg']);
      await tester.runAsync(() async {
        expect(await PhoneCopies.instance.receipts(const {}), {'new': (asset: 'asset 7', size: 7)});
        expect(await PhoneCopies.instance.knownAsset('new'), 'asset 7');
      });
      expect(PhoneMatch.instance.joined.value, joined + 1);
      expect(File('${dir.path}/shot.jpg').existsSync(), false, reason: 'the camera\'s own file is not needed any more');
    });

    testWidgets('the backup knows of it before the gallery has it, and until it has arrived', (tester) async {
      final before = putInGallery, known = <Set<int>>[];
      putInGallery = (file, {required name, required video, required mtime, path}) async {
        known.add(await ByHand().lengths()); // another program, with only what is written down
        return before(file, name: name, video: video, mtime: mtime, path: path);
      };
      await open(tester);
      await shoot(tester);
      down = true;
      await tester.runAsync(() async => expect(await ByHand().lengths(), isEmpty));
      File('${dir.path}/shot.jpg').writeAsStringSync('picture 2');
      await tester.tap(find.text('plus'));
      await tester.pumpAndSettle();
      await shoot(tester);
      expect(known, [{7}, {9}]);
      await tester.runAsync(() async => expect(await ByHand().lengths(), isEmpty, reason: 'it never went by hand: the backup may take it'));
    });

    testWidgets('also when the server is away', (tester) async {
      down = true;
      await open(tester);
      await shoot(tester, requests: 0);
      expect(sent, isEmpty);
      expect(kept, ['DCIM/Camera/shot.jpg: picture']);
    });

    testWidgets('a gallery that will not have it is said, and the server has it all the same', (tester) async {
      putInGallery = (file, {required name, required video, required mtime, path}) async => throw StateError('full');
      await open(tester);
      await tester.runAsync(() async {
        await tester.tap(find.text('Camera'));
        for (var i = 0; i < 40; i++) {
          await tester.pump(const Duration(milliseconds: 50));
          await Future<void>.delayed(const Duration(milliseconds: 10));
        }
      });
      expect(sent, ['cam/shot.jpg']);
      expect(find.text('It could not be put into this phone\'s gallery'), findsOneWidget);
      await tester.pump(const Duration(seconds: 10));
      await tester.pumpAndSettle();
      await tester.runAsync(() async => expect(await PhoneCopies.instance.receipts(const {}), isEmpty));
    });

    testWidgets('a gallery that takes longer than the server gets all of it', (tester) async {
      final slow = Completer<void>();
      putInGallery = (file, {required name, required video, required mtime, path}) async {
        await slow.future;
        kept.add(file.readAsStringSync());
        return 'asset 7';
      };
      await open(tester);
      await shoot(tester);
      expect(sent, ['cam/shot.jpg']);
      expect(File('${dir.path}/shot.jpg').existsSync(), true);
      slow.complete();
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 100)));
      await tester.pump(const Duration(seconds: 10));
      await tester.pumpAndSettle();
      expect(kept, ['picture']);
      expect(File('${dir.path}/shot.jpg').existsSync(), false);
    });
  });

  // Out of the house: it is on the phone at once, and on the server as soon as that is reached.
  group('a picture taken with the server out of reach', () {
    const waits = 'It is on this phone, and goes to KeptBox once your server is reached';
    final waitBefore = untilOnline, phoneBefore = handPhone, lockBefore = lockFile, sumBefore = Transfers.instance.sum;
    late FakePhone phone;

    setUp(() {
      away = true;
      untilOnline = ({stop, most = Duration.zero}) async {
        while (away && !(stop?.call() ?? false)) {
          await Future<void>.delayed(const Duration(milliseconds: 5));
        }
      };
      phone = _Phone();
      handPhone = () => phone;
      lockFile = () async => File('${dir.path}/backup.lock');
      Transfers.instance.sum = (f) => f.readAsString();
      putInGallery = (file, {required name, required video, required mtime, path}) async {
        kept.add('$path/$name');
        final there = file.copySync('${dir.path}/gallery.jpg');
        phone.items = [MediaItem('asset 7', 'shot.jpg', () async => there)];
        return 'asset 7';
      };
    });
    tearDown(() {
      untilOnline = waitBefore;
      handPhone = phoneBefore;
      lockFile = lockBefore;
      Transfers.instance.sum = sumBefore;
    });

    Future<void> reached(WidgetTester tester) async {
      away = false;
      await tester.runAsync(() async {
        for (var i = 0, still = 20; i < 100 && still > 0; i++) {
          if (sent.isNotEmpty && Transfers.instance.items.isEmpty) still--; // and what is said then
          await tester.pump(const Duration(milliseconds: 50));
          await Future<void>.delayed(const Duration(milliseconds: 10));
        }
      });
      await tester.pump(const Duration(seconds: 10));
      await tester.pumpAndSettle();
    }

    Future<void> take(WidgetTester tester) => tester.runAsync(() async {
          await tester.tap(find.text('Camera'));
          for (var i = 0; i < 40; i++) {
            await tester.pump(const Duration(milliseconds: 50));
            await Future<void>.delayed(const Duration(milliseconds: 10));
          }
        });

    testWidgets('is said to be here, not to have failed, and goes by itself', (tester) async {
      await open(tester);
      await take(tester);
      expect(kept, hasLength(1));
      expect(find.text(waits), findsOneWidget);
      expect(find.text('This needs a connection to your server.'), findsNothing);
      await tester.runAsync(() async => expect(await ByHand().photos(), [(asset: 'asset 7', album: 'camera')], reason: 'also after the app has ended'));
      await reached(tester);
      expect(sent, ['cam/shot.jpg']);
      await tester.runAsync(() async {
        expect(await ByHand().photos(), isEmpty);
        expect(await PhoneCopies.instance.receipts(const {}), hasLength(1));
      });
    });

    testWidgets('into the folder on screen it goes there', (tester) async {
      await open(tester, target: 'dir', here: true);
      await take(tester);
      expect(find.text(waits), findsOneWidget);
      await reached(tester);
      expect(sent, ['dir/shot.jpg']);
    });

    testWidgets('for an album it goes into that as well', (tester) async {
      SharedPreferences.setMockInitialValues({'camera-put-where': jsonEncode([{'id': 'sea', 'name': 'Seaside', 'album': true, 'shared': true}])});
      away = false; // the places are asked for
      await open(tester);
      await tester.tap(to('sea'));
      await tester.pumpAndSettle();
      away = true;
      await take(tester);
      expect(find.text(waits), findsOneWidget);
      await reached(tester);
      expect(sent, ['cam/shot.jpg', '/albums/sea/items {"items":["new"]}']);
    });

    testWidgets('and with photos not allowed, that is said', (tester) async {
      phone.permission = false;
      await open(tester);
      await take(tester);
      expect(kept, hasLength(1));
      expect(find.text('Cannot read photos on this phone'), findsOneWidget);
      await tester.pump(const Duration(seconds: 10));
      await tester.pumpAndSettle();
    });
  });

  // Android ends an app that is out of sight when the camera needs the memory, and hands the picture over when it is back.
  group('the app ended while the camera was open', () {
    late _Camera camera;
    setUp(() => camera = ImagePickerPlatform.instance as _Camera);

    Future<void> back(WidgetTester tester) async {
      final api = Api('https://k', token: 't', client: server);
      final app = App(api: api, me: Me('robin', 'root'), connection: Connection(api, remote: api.base), signOut: () async {});
      late BuildContext page;
      await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Scaffold(body: Builder(builder: (c) {
        page = c;
        return const SizedBox();
      }))));
      await tester.runAsync(() => leftByCamera(page, app));
      await tester.pump(const Duration(seconds: 10));
      await tester.pumpAndSettle();
    }

    testWidgets('the picture is not lost, and goes where it was for', (tester) async {
      camera.ends = true;
      await open(tester, target: 'dir', here: true);
      await shoot(tester, requests: 0);
      expect(kept, isEmpty);
      camera.left = LostDataResponse(file: XFile(camera.shot.path), type: RetrieveType.image);
      await back(tester);
      expect(kept, ['DCIM/Camera/shot.jpg: picture']);
      expect(sent, ['dir/shot.jpg']);
      await back(tester);
      expect(sent, hasLength(1));
    });

    testWidgets('one for the vault stays out of the gallery and the library', (tester) async {
      camera.left = LostDataResponse(file: XFile(camera.shot.path), type: RetrieveType.image);
      await back(tester);
      expect(kept, isEmpty);
      expect(sent, isEmpty);
    });

    testWidgets('nor is one taken for what was taken before', (tester) async {
      await open(tester);
      await shoot(tester);
      expect(sent, ['cam/shot.jpg']);
      camera.shot.writeAsStringSync('of the vault');
      camera.left = LostDataResponse(file: XFile(camera.shot.path), type: RetrieveType.image);
      await back(tester);
      expect(sent, hasLength(1));
    });
  });

  test('what is offered: an album shared no longer is left out, and a new name is taken over', () {
    const recent = [PutWhere('sea', 'Seaside', album: true, shared: true), PutWhere('fam', 'Family', shared: true), PutWhere('mine', 'Papers')];
    const others = [PutWhere('fam', 'Our family', shared: true), PutWhere('hill', 'Hills', album: true, shared: true)];
    expect([for (final w in PutWhere.offered(recent, others)) w.name], ['Our family', 'Papers', 'Hills']);
    expect([for (final w in PutWhere.offered(recent, null)) w.name], ['Seaside', 'Family', 'Papers']);
  });
}
