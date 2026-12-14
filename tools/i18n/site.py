#!/usr/bin/env python3
"""The documentation site (site/) in other languages.

  python3 tools/i18n/site.py take LANGUAGE FOLDER   puts translated pages into the site
  python3 tools/i18n/site.py                        says which pages changed in English since they were translated

FOLDER has words.json (as site/.vitepress/locales/en.json), install.md (as docs/install.md) and site/… (as the pages), each
translated line for line. What a translator need not think of is done here: every heading keeps the address it has in English, the guide is
taken from its translation, and the links of the first page stay in the language.
"""
import glob, hashlib, json, os, re, sys

root = os.path.abspath(os.path.join(os.path.dirname(os.path.abspath(__file__)), '..', '..'))
site = os.path.join(root, 'site')
record = os.path.join(site, 'translated.json')  # page of a language: the English it was made from


def read(path):
    with open(path, encoding='utf8') as f:
        return f.read()


def write(path, text):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, 'w', encoding='utf8') as f:
        f.write(text.rstrip('\n') + '\n')


def english(page):
    return os.path.join(root, 'docs/install.md') if page == '_install.md' else os.path.join(site, page)


def mark(page):
    return hashlib.sha256(read(english(page)).encode()).hexdigest()[:12]


def slug(text):  # VitePress's own, for the headings there are here
    text = re.sub(r'[`*_]|\[([^\]]*)\]\([^)]*\)', lambda m: m[1] or '', text)
    return re.sub(r'^(\d)', r'_\1', re.sub(r"[\s~`!@#$%^&*()\-_+=\[\]{}|\;:\"'“”‘’<>,.?/]+", '-', text).strip('-').lower())


def headings(text):
    out, code = [], False
    for i, line in enumerate(text.split('\n')):
        if line.lstrip().startswith('```'):
            code = not code
        elif not code and re.match(r'#+ ', line):
            out.append(i)
    return out


def take(language, folder):
    words = json.loads(read(f'{folder}/words.json'))
    write(f'{site}/.vitepress/locales/{language}.json', json.dumps(words, ensure_ascii=False, indent=2))
    done = json.loads(read(record)) if os.path.exists(record) else {}
    pages = {'_install.md': f'{folder}/install.md'}
    pages.update({p[len(folder) + 6:]: p for p in glob.glob(f'{folder}/site/**/*.md', recursive=True)})
    for page, path in sorted(pages.items()):
        source, lines = read(english(page)).split('\n'), read(path).split('\n')
        ours, theirs = headings('\n'.join(source)), headings('\n'.join(lines))
        if len(ours) != len(theirs):
            sys.exit(f'{path}: {len(theirs)} headings, {len(ours)} in English')
        for a, b in zip(ours, theirs):
            if not source[a].startswith('# '):
                lines[b] = re.sub(r'\s*\{#.*\}$', '', lines[b]) + ' {#' + slug(source[a].lstrip('# ')) + '}'
        text = '\n'.join(lines)
        text = re.sub(r'@include: (?:\.\./)+docs/install\.md#', '@include: ../_install.md#', text)
        text = re.sub(r'^<<< \.\./\.\./deploy', '<<< ../../../deploy', text, flags=re.M)
        if page == 'index.md':
            text = re.sub(r'^(\s+link: )(/)', rf'\1/{language}\2', text, flags=re.M)
        write(f'{site}/{language}/{page}', text)
        done[f'{language}/{page}'] = mark(page)
    write(record, json.dumps(done, indent=1, sort_keys=True))
    print(language, len(pages), 'pages')


if sys.argv[1:2] == ['take'] and len(sys.argv) == 4:
    take(sys.argv[2], sys.argv[3].rstrip('/'))
elif len(sys.argv) == 1:
    old = [p for p, m in json.loads(read(record)).items() if not os.path.exists(english(p[3:])) or mark(p[3:]) != m]
    print('\n'.join(old) or 'every translation is of the English there is now')
else:
    sys.exit(__doc__)
