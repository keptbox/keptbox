import { expect, test } from './test.ts';
import { colored, noteMarkdown, type Block, type Inline } from '../src/lib/note-markdown.ts';

// Notes as Obsidian writes them (the owner, 2026-12-23). The app reads them the same way: mobile/test/note_markdown_test.dart.
const plain = (parts: Inline[]): string => parts.map((p) => ('children' in p ? `<${p.kind}>${plain(p.children)}</>` : p.kind === 'text' ? p.text : `<${p.kind}>${p.text}</>`)).join('');
const only = (text: string) => plain((noteMarkdown(text)[0] as Extract<Block, { parts: Inline[] }>).parts);

test('words: highlight, tags, addresses, notes at the foot, and files by name', () => {
	expect(only('a ==bright **b**== c')).toBe('a <mark>bright <bold>b</></> c');
	expect(only('see #work/plan, not a#b, #12 or issue/#x')).toBe('see <tag>work/plan</>, not a#b, #12 or issue/#x');
	expect(only('at https://example.test/a?b=1. And (https://example.test)')).toBe('at <link>https://example.test/a?b=1</>. And (<link>https://example.test</>)');
	// The longest mark that ends counts, and what ends within 2048 letters.
	expect(only('***a** b')).toBe('<bold>*a</> b');
	expect(only('***a***')).toBe('<bold><italic>a</></>');
	expect(only(`*${'a'.repeat(2048)}*`)).toBe(`<italic>${'a'.repeat(2048)}</>`);
	expect(only(`*${'a'.repeat(2049)}*`)).toBe(`*${'a'.repeat(2049)}*`);
	expect(only('one[^1]')).toBe('one<foot>1</>');
	expect(only('snake_case_name and _this_ and __that__')).toBe('snake_case_name and <italic>this</> and <bold>that</>');
	const parts = (noteMarkdown('[[Plans/Trip#Day 1|the trip]] [[Home]] ![[map.png|300]] ![m](img/a%20b.png) [n](../note.md)')[0] as Extract<Block, { parts: Inline[] }>).parts.filter((p) => p.kind === 'file');
	expect(parts).toEqual([
		{ kind: 'file', name: 'Trip', text: 'the trip', embed: false, width: undefined },
		{ kind: 'file', name: 'Home', text: 'Home', embed: false, width: undefined },
		{ kind: 'file', name: 'map.png', text: 'map.png', embed: true, width: 300 },
		{ kind: 'file', name: 'a b.png', text: 'm', embed: true },
		{ kind: 'file', name: 'note.md', text: 'n', embed: false }
	]);
});

test('what is no safe address stays words', () => {
	for (const s of ['[x](javascript:alert(1))', '[x](file:///etc/passwd)', '[x](data:text/html,a)', '[x](//example.test/a)', '[x](https://user@example.test/)', '![x](vbscript:a)', 'https://user:pw@example.test/']) {
		expect(JSON.stringify(noteMarkdown(s)), s).not.toMatch(/"kind":"(link|file)"/);
	}
});

test('blocks: about the note, callouts, quotes in quotes, tables, code, headings to the sixth', () => {
	expect(noteMarkdown('---\ntitle: "My trip"\ntags:\n  - sea\n  - sun\n---\nHello')).toEqual([
		{ kind: 'properties', values: [['title', 'My trip'], ['tags', 'sea, sun']] },
		{ kind: 'paragraph', parts: [{ kind: 'text', text: 'Hello' }] }
	]);
	expect(noteMarkdown('---\nno such thing\n---')[0].kind).toBe('rule'); // a line, not something about the note
	const [box] = noteMarkdown('> [!warning]- Mind the step\n> first\n>\n> - a\n> > deeper\nafter');
	expect(box).toMatchObject({ kind: 'callout', type: 'warning', open: false, title: [{ text: 'Mind the step' }] });
	expect((box as Extract<Block, { kind: 'callout' }>).blocks.map((b) => b.kind)).toEqual(['paragraph', 'list', 'quote']);
	expect(noteMarkdown('> [!tip]\n> x')[0]).toMatchObject({ title: [{ text: 'Tip' }], open: undefined });
	const [table, next] = noteMarkdown('| Name | Cost |\n|:--|--:|\n| a \\| b | `1|2` |\n| short\n\nend');
	expect(table).toMatchObject({ kind: 'table', align: ['start', 'end'] });
	const rows = (table as Extract<Block, { kind: 'table' }>).rows;
	expect(rows.map((r) => r.map(plain))).toEqual([['a | b', '<code>1|2</>'], ['short', '']]);
	expect(next.kind).toBe('paragraph');
	expect(noteMarkdown('a | b\nnot a table').map((b) => b.kind)).toEqual(['paragraph']);
	expect(noteMarkdown('```ts title="x"\nlet a = 1\n```')[0]).toEqual({ kind: 'code', text: 'let a = 1', language: 'ts' });
	expect(noteMarkdown('###### six')[0].kind).toBe('h6');
	expect(noteMarkdown('- one\n  goes on\n- two')[0]).toMatchObject({ items: [{ parts: [{ text: 'one' }, { text: '\n' }, { text: 'goes on' }] }, {}] });
});

test('code is coloured without a letter of it changed', () => {
	const code = 'const a = "x // y"; // say\nreturn 12';
	const got = colored(code, 'js');
	expect(got.map((p) => p.text).join('')).toBe(code);
	expect(got.filter((p) => p.kind !== 'plain').map((p) => [p.kind, p.text])).toEqual([['word', 'const'], ['string', '"x // y"'], ['comment', '// say'], ['word', 'return'], ['number', '12']]);
	expect(colored('# not code', '')).toEqual([{ kind: 'plain', text: '# not code' }]);
});

test('text made to be slow is read quickly', () => {
	for (const s of ['['.repeat(60_000), '[['.repeat(40_000), '*a '.repeat(40_000), '=='.repeat(50_000), '> '.repeat(50_000), '|'.repeat(90_000) + '\n' + '|-'.repeat(45_000), '`'.repeat(90_001), '![[a|'.repeat(20_000), '> > > > > > > > x\n'.repeat(8_000), '#'.repeat(90_000), 'https://'.repeat(20_000), '[a]('.repeat(30_000)]) {
		const from = performance.now();
		noteMarkdown(s);
		expect(performance.now() - from, s.slice(0, 12)).toBeLessThan(1500);
	}
	const from = performance.now();
	colored('/*'.repeat(9_000), 'js');
	expect(performance.now() - from).toBeLessThan(1500);
});

// A note can come from anyone: through an upload link, in a shared folder. Each of these once held the tab for up to minutes.
test('no line of a note holds the reader up, at the full size of a note', () => {
	const n = 190_000, spaces = ' '.repeat(n), wide = `|${'a|'.repeat(60)}\n|${'-|'.repeat(60)}\n`;
	const slow = {
		'a fence, spaces, a tick': '```' + spaces + '`', 'a fence, letters, a tick': '~~~' + 'a'.repeat(n) + '`', 'spaces under an item': '- a\n' + spaces,
		'a heading with a line separator': '# ' + spaces + 'x\u2028', 'a footnote with one': '[^a]:' + spaces + 'x\u2028', 'a callout with one': '> [!a]' + spaces + 'x\u2028', 'about the note, with one': '---\na: b\n- ' + spaces + 'x\u2028y\n---',
		'marks that never end': '*😀 '.repeat(n / 4), 'marks within words': '_a '.repeat(n / 3) + 'a_b', 'addresses with a long end': `https://a.b/${'.'.repeat(1900)}x `.repeat(n / 1913),
		'rows without their cells': wide + '|\n'.repeat(n / 2), 'tables without their cells': (wide + '|\n'.repeat(200)).repeat(n / 700)
	};
	for (const [name, text] of Object.entries(slow)) {
		const from = performance.now();
		noteMarkdown(text);
		expect(performance.now() - from, name).toBeLessThan(1500);
	}
	const from = performance.now();
	for (let i = 0; i < 10; i++) colored('"\\'.repeat(10_000), 'js');
	expect(performance.now() - from, 'strings that never end').toBeLessThan(1500);
});

test('a table is not made larger than the note that holds it', () => {
	const blocks = noteMarkdown(`|${'a|'.repeat(60)}\n|${'-|'.repeat(60)}\n` + '|\n'.repeat(50_000));
	const { rows } = blocks[0] as Extract<Block, { kind: 'table' }>;
	expect(rows).toHaveLength(50_000);
	expect(rows[0]).toHaveLength(60); // a usual table has all its cells
	expect(rows.reduce((sum, r) => sum + r.length, 0)).toBeLessThan(70_000);
});
