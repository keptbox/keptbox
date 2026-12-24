import 'dart:convert';

import 'package:shared_preferences/shared_preferences.dart';

import 'api.dart';

const _prefix = 'text-draft:';

class TextDraft {
  const TextDraft(this.parent, this.name, this.words, this.node, this.time, {this.bom});
  final String parent, name, words;
  final Node? node;
  final int time;
  final bool? bom;

  static String key(String account, String parent, Node? node) =>
      '$_prefix$account:${node == null ? 'folder:$parent' : 'file:${node.id}'}';

  static TextDraft? read(SharedPreferences prefs, String key) {
    try {
      final raw = prefs.getString(key);
      if (raw == null) return null;
      final json = jsonDecode(raw) as Map<String, dynamic>;
      return TextDraft(json['parent'], json['name'], json['words'],
        json['node'] == null ? null : Node.fromJson(json['node']), json['time'], bom: json['bom'] as bool?);
    } on FormatException {
      return null;
    } on TypeError {
      return null;
    }
  }

  Future<bool> keep(SharedPreferences prefs, String key) =>
      prefs.setString(key, jsonEncode({'parent': parent, 'name': name, 'words': words, 'node': node?.toJson(), 'time': time, 'bom': bom}));

  static Future<TextDraft?> latest(String account) async {
    final prefs = await SharedPreferences.getInstance();
    TextDraft? last;
    for (final key in prefs.getKeys().where((key) => key.startsWith('$_prefix$account:'))) {
      final draft = read(prefs, key);
      if (draft != null && (last == null || draft.time > last.time)) last = draft;
    }
    return last;
  }

  static bool hasAny(SharedPreferences prefs) => prefs.getKeys().any((key) => key.startsWith(_prefix));

  static Future<void> forgetAll(SharedPreferences prefs) async {
    for (final key in prefs.getKeys().where((key) => key.startsWith(_prefix)).toList()) {
      await prefs.remove(key);
    }
  }
}
