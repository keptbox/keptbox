import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/i18n.dart';

// The catalogues people translate (ADR 0051). A text a language does not have is shown in English.
Map<String, dynamic> read(String path) => jsonDecode(File(path).readAsStringSync());
List<String> variables(String s) => [for (final m in RegExp(r'\{\w+\}').allMatches(s)) m[0]!]..sort();

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  const languages = ['tr', 'es', 'de', 'fr', 'pt', 'zh', 'ja', 'ru', 'ar'];

  test('every language goes with the list of texts, and the copies of the web app are up to date', () {
    final own = read('i18n/en.json');
    final web = read('../web/src/lib/i18n/en.json');
    expect(own.length, greaterThan(300));
    expect(own.keys.where(web.containsKey), isEmpty); // in one place only
    for (final l in languages) {
      final texts = read('i18n/$l.json');
      expect(texts.keys.where((k) => !own.containsKey(k)), isEmpty, reason: l);
      expect(texts.entries.where((e) => (e.value as String).trim().isEmpty), isEmpty, reason: l);
      expect(texts.entries.where((e) => variables(e.key).join() != variables(e.value).join()), isEmpty, reason: l);
      expect(read('assets/i18n/$l.json'), read('../web/src/lib/i18n/$l.json'), reason: '$l: run tools/i18n/texts.py');
    }
  });

  test('every text the app shows is in a list', () {
    final known = {...read('i18n/en.json').keys, ...read('../web/src/lib/i18n/en.json').keys};
    final missing = <String>{};
    for (final f in Directory('lib').listSync(recursive: true).whereType<File>().where((f) => f.path.endsWith('.dart'))) {
      for (final m in RegExp(r"\bt\('((?:[^'\\\n$]|\\.)*)'[,)]").allMatches(f.readAsStringSync())) {
        final text = m[1]!.replaceAllMapped(RegExp(r'\\(.)'), (e) => e[1] == 'n' ? '\n' : e[1]!);
        if (!known.contains(text)) missing.add(text);
      }
    }
    expect(missing, isEmpty, reason: 'run tools/i18n/texts.py');
  });

  // Clean up said "3 groups" in Turkish too: a text handed on in a variable is seen by no list. These are, by other means.
  test('a text is written in its t(), or known to be in the lists', () {
    const known = {'search_filters.dart: t(name)', 'files.dart: t(e.value)', 'photos.dart: t(f.value)', 'sections.dart: t(label)', 'shell.dart: t(w.message)', 'works.dart: t(end.message)'};
    final found = {
      for (final f in Directory('lib').listSync(recursive: true))
        if (f is File && f.path.endsWith('.dart') && !f.path.endsWith('i18n.dart'))
          for (final m in RegExp(r'(?<![\w.$])t\([a-z_][\w.]*[,)]').allMatches(f.readAsStringSync())) '${f.uri.pathSegments.last}: ${m[0]}',
    };
    expect(found.difference(known), isEmpty);
  });

  test('both lists are loaded, and what is missing is English', () async {
    addTearDown(() => I18n.use({}));
    await I18n.load('tr');
    expect(t('Trash'), read('../web/src/lib/i18n/tr.json')['Trash']);
    expect(t('Keep offline'), 'Çevrimdışı tut');
    I18n.use({'Trash': ''});
    expect(t('Trash'), 'Trash');
    expect(t('{n} of them', {'n': 3}), '3 of them');
  });

  // The app may have been started days before somebody opens it (window_opens.dart), and the phone speaks another language by then.
  test('loaded again, nothing of the language before stays', () async {
    addTearDown(() => I18n.use({}));
    await I18n.load('tr');
    expect((I18n.language, t('Trash')), ('tr', 'Çöp kutusu'));
    await I18n.load('de');
    expect((I18n.language, t('Trash')), ('de', read('../web/src/lib/i18n/de.json')['Trash']));
    for (final other in ['en', 'nl']) {
      await I18n.load('tr');
      await I18n.load(other);
      expect((I18n.language, t('Trash'), t('Keep offline')), ('en', 'Trash', 'Keep offline'), reason: other);
    }
  });
}
