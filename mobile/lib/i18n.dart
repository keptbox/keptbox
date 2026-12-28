import 'dart:convert';

import 'package:flutter/services.dart';

// Same idea as the web app: the English text is the key, and a missing
// translation shows English. assets/i18n has the web app's catalogues, i18n/ the texts only this app has;
// tools/i18n/texts.py keeps both up to date (ADR 0051).
class I18n {
  static Map<String, dynamic> _messages = {};
  static const _languages = ['tr', 'es', 'de', 'fr', 'pt', 'zh', 'ja', 'ru', 'ar'];

  /// The language shown, for how numbers are written ("3.120" in Turkish, "3,120" in English).
  static String language = 'en';

  static Future<void> load(String language) async {
    final known = _languages.contains(language);
    _messages = {if (known) for (final folder in ['assets/i18n', 'i18n']) ...jsonDecode(await rootBundle.loadString('$folder/$language.json'))};
    I18n.language = known ? language : 'en';
  }

  static void use(Map<String, dynamic> messages) => _messages = messages;
}

String t(String text, [Map<String, Object>? vars]) {
  var out = I18n._messages[text] as String? ?? '';
  if (out.isEmpty) out = text;
  vars?.forEach((k, v) => out = out.replaceAll('{$k}', '$v'));
  return out;
}
