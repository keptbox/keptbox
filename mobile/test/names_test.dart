import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/names.dart';

// Names the server would refuse go as ones that look the same (K1703). The same table is read by the
// server's tests (server/internal/names), which check that every name here is one it takes as it is.
void main() {
  final table = [for (final c in jsonDecode(File('test/data/server_names.json').readAsStringSync()) as List) (c['in'] as String, c['out'] as String)];

  test('each name of the table becomes what it says', () {
    for (final (from, to) in table) {
      expect(serverName(from), to, reason: from);
    }
  });

  test('a name the server takes stays as it is, and a changed one does not change again', () {
    for (final (_, to) in table) {
      expect(serverName(to), to);
    }
  });

  test('two names never become one', () {
    final from = [for (final (f, _) in table) f].where((f) => f.length < 100).toList();
    expect({for (final f in from) serverName(f)}.length, from.length);
    expect(serverName('a.'), isNot(serverName('a')));
    expect(serverName('a.'), isNot(serverName('a_')));
  });

  test('never longer than the server takes, the ending kept', () {
    final long = serverName('${'ğ' * 300}.opus');
    expect(utf8.encode(long).length, lessThanOrEqualTo(255));
    expect(long, endsWith('.opus'));
  });
}
