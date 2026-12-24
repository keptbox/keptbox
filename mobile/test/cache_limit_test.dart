import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/cache_limit.dart';
import 'package:shared_preferences/shared_preferences.dart';

// The cache keeps to its limit, the oldest of the kinds that matter least going first (K1403); what is
// kept offline is not in its folders at all.
void main() {
  late Directory tmp;
  setUp(() async {
    SharedPreferences.setMockInitialValues({});
    tmp = await Directory.systemTemp.createTemp('cache');
    CacheLimit.instance.place = () async => tmp;
  });
  tearDown(() => tmp.delete(recursive: true));

  Future<File> put(String path, int size, int daysAgo) async {
    final f = File('${tmp.path}/$path');
    await f.parent.create(recursive: true);
    await f.writeAsBytes(List.filled(size, 1));
    await f.setLastModified(DateTime.now().subtract(Duration(days: daysAgo)));
    return f;
  }

  test('sizes by kind: pictures, previews, opened files', () async {
    await put('keptbox-thumbs/a', 100, 1);
    await put('keptbox-views/b', 200, 1);
    await put('files/x/c.pdf', 300, 1);
    await put('share_plus/d', 50, 1);
    await put('share-out/batch/file/a.pdf', 25, 1);
    expect(await CacheLimit.instance.sizes(), {'copies': 375, 'previews': 200, 'pictures': 100});
  });

  test('the limit trims unused shares, and Clear includes recent handoffs', () async {
    final unused = await put('share-out/unused/file/a', 400, 1);
    final handed = await put('share-out/handed/file/b', 300, 2);
    await put('share-out/handed/used', 0, 0);
    final offline = await put('offline/kept', 100, 2);
    await CacheLimit.instance.enforce(bytes: 300);
    expect(await unused.exists(), isFalse);
    expect(await handed.exists(), isTrue, reason: 'automatic trimming keeps the receiving app’s copy for a day');
    await CacheLimit.instance.clearCopies();
    expect(await handed.exists(), isFalse);
    expect(await offline.exists(), isTrue);
    expect((await CacheLimit.instance.sizes())['copies'], 0);
  });

  test('over the limit, opened files go first, the oldest first, then previews; pictures stay', () async {
    final oldCopy = await put('files/1/old.mp4', 400, 9), newCopy = await put('files/2/new.pdf', 400, 1);
    final oldView = await put('keptbox-views/v1', 300, 8), newView = await put('keptbox-views/v2', 300, 2);
    final thumb = await put('keptbox-thumbs/t', 100, 30);
    await CacheLimit.instance.enforce(bytes: 600); // 1500 there; 700 left after the copies, still over
    expect(await oldCopy.exists(), false);
    expect(await newCopy.exists(), false);
    expect(await oldView.exists(), false, reason: 'still over: the older preview too');
    expect(await newView.exists(), true);
    expect(await thumb.exists(), true, reason: 'the lists need these most');
  });

  test('under the limit nothing goes', () async {
    final f = await put('files/1/a', 100, 30);
    await CacheLimit.instance.enforce(bytes: 1000);
    expect(await f.exists(), true);
  });

  test('1, 5, 16 GB or none: 1 GB unless chosen; one no longer on offer counts as the nearest (the owner, 2026-12-22)', () async {
    expect(CacheLimit.choices, [1024, 5 * 1024, 16 * 1024, CacheLimit.unlimited]);
    expect(await CacheLimit.instance.limitMb(), 1024);
    await CacheLimit.instance.setLimitMb(5 * 1024);
    expect(await CacheLimit.instance.limitMb(), 5 * 1024);
    for (final (was, now) in [(250, 1024), (32 * 1024, 16 * 1024), (2048, 1024)]) {
      SharedPreferences.setMockInitialValues({'cache-limit-mb': was});
      expect(await CacheLimit.instance.limitMb(), now);
    }
  });

  test('with no limit nothing goes by itself', () async {
    final f = await put('files/1/a', 100, 30);
    await CacheLimit.instance.setLimitMb(CacheLimit.unlimited);
    await CacheLimit.instance.enforce();
    expect(await f.exists(), true);
  });
}
