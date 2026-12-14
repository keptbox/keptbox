#!/usr/bin/env python3
"""The texts of the web app and the Android app, and their translations.

  python3 tools/i18n/texts.py          brings the lists up to date after a text was added, changed or removed
  python3 tools/i18n/texts.py --todo   also prints what each language does not have yet
  python3 tools/i18n/texts.py --todo tr

web/src/lib/i18n/en.json has every text of the web app, which the Android app uses too; mobile/i18n/en.json has those only the app
has. The other languages are beside them. A text a language does not have is shown in English: leave it out, do not copy the English.
mobile/assets/i18n is a copy of the web app's, made here.
"""
import glob, json, os, re, sys

root = os.path.join(os.path.dirname(os.path.abspath(__file__)), '..', '..')
web, app, copies = (os.path.join(root, p) for p in ('web/src/lib/i18n', 'mobile/i18n', 'mobile/assets/i18n'))
languages = sorted(os.path.basename(p)[:-5] for p in glob.glob(f'{web}/[a-z][a-z].json') if not p.endswith('en.json'))


def read(path):
    with open(path, encoding='utf8') as f:
        return f.read()


def catalogue(folder, language):
    return json.loads(read(f'{folder}/{language}.json'))


def write(folder, language, texts):
    text = json.dumps(texts, ensure_ascii=False, indent='\t', sort_keys=True) + '\n'
    with open(f'{folder}/{language}.json', 'w', encoding='utf8') as f:
        f.write(text)


def plain(s):  # what the quotes of a program hold
    return re.sub(r'\\(.)', lambda m: {'n': '\n'}.get(m[1], m[1]), s)


def web_texts():
    """As e2e/i18n.spec.ts finds them, which fails when the list is not up to date."""
    found = set()
    for path in glob.glob(os.path.join(root, 'web/src/**/*'), recursive=True):
        if not path.endswith(('.svelte', '.ts')) or '/design/' in path:
            continue
        code = read(path)
        found.update(plain(m) for m in re.findall(r"\b(?:t|message)\('((?:[^'\\]|\\.)+)'", code))
        if re.search(r'lib/(nav|theme\.svelte)\.ts$', path):
            found.update(plain(m) for m in re.findall(r"\b(?:label|title|body): '((?:[^'\\]|\\.)+)'", code))
    return found


def app_texts():
    found = set()
    for path in glob.glob(os.path.join(root, 'mobile/lib/**/*.dart'), recursive=True):
        code = read(path)
        for quote in "'", '"':
            part = rf'{quote}((?:[^{quote}\\\n]|\\.)*){quote}'
            for m in re.finditer(rf'\bt\(\s*((?:{part}\s*)+)', code):
                parts = re.findall(part, m[1])
                if not any(re.search(r'(?<!\\)\$', p) for p in parts):  # not a text but a piece of a program
                    found.add(''.join(plain(p) for p in parts))
    return found


def main():
    used = web_texts()
    had = set(catalogue(web, 'en'))
    write(web, 'en', {k: k for k in used})
    # The app builds some of its texts' names elsewhere than in t('…'): none is taken out by itself.
    own = {k for k in set(catalogue(app, 'en')) | app_texts() if k not in used}
    new = own - set(catalogue(app, 'en'))
    write(app, 'en', {k: k for k in own})
    for folder, texts in (web, used), (app, own):
        for language in languages:
            write(folder, language, {k: v for k, v in catalogue(folder, language).items() if k in texts and v})
    for language in languages:
        write(copies, language, catalogue(web, language))
    print(f'web {len(used)} texts ({len(used - had)} new, {len(had - used)} gone), app {len(own)} of its own ({len(new)} new)')
    for language in languages:
        todo = sorted(k for folder, texts in ((web, used), (app, own)) for k in texts - set(catalogue(folder, language)))
        print(language, 'has all' if not todo else f'does not have {len(todo)}')
        if todo and '--todo' in sys.argv and (language in sys.argv or sys.argv[-1] == '--todo'):
            print(json.dumps(todo, ensure_ascii=False, indent=1))


main()
