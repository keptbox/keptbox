export type Selection = { text: string; start: number; end: number };
export type Command = 'bold' | 'italic' | 'strike' | 'h1' | 'h2' | 'h3' | 'bullet' | 'number' | 'check' | 'quote' | 'code' | 'block' | 'link' | 'rule' | 'indent' | 'outdent';

export const markdownName = (name: string) => /\.md$/i.test(name);
export const editableTextName = (name: string) => /\.(md|txt)$/i.test(name);

const list = /^([ \t]*)([-+*] \[[ xX]\] |[-+*] |\d{1,9}[.)] )/;
const lineMarks: Partial<Record<Command, [RegExp, string]>> = {
	h1: [/^#{1,3} /, '# '], h2: [/^#{1,3} /, '## '], h3: [/^#{1,3} /, '### '],
	bullet: [list, '- '], number: [list, '1. '], check: [list, '- [ ] '], quote: [/^> /, '> ']
};

function splice({ text }: Selection, start: number, end: number, insert: string, from: number, to = from): Selection {
	return { text: text.slice(0, start) + insert + text.slice(end), start: start + from, end: start + to };
}

function wrap(s: Selection, mark: string): Selection {
	const { text, start, end } = s;
	const value = text.slice(start, end);
	const stars = (left: number, right: number) => {
		let count = 0;
		while (text[left - count - 1] === '*' && text[right + count] === '*') count++;
		return count;
	};
	const isStar = mark === '*' || mark === '**';
	const active = (count: number) => mark === '*' ? count % 2 === 1 : count >= 2;
	const width = mark.length;
	if (start >= width && text.startsWith(mark, start - width) && text.startsWith(mark, end)
		&& (!isStar || active(stars(start, end)))) {
		return splice(s, start - width, end + width, value, 0, value.length);
	}
	if (value.length >= 2 * width && value.startsWith(mark) && value.endsWith(mark)) {
		const open = value.match(/^\*+/)?.[0].length ?? 0;
		const close = value.match(/\*+$/)?.[0].length ?? 0;
		if (!isStar || active(Math.min(open, close))) {
			const inner = value.slice(width, -width);
			return splice(s, start, end, inner, 0, inner.length);
		}
	}
	return splice(s, start, end, mark + value + mark, width, width + value.length);
}

export function continueList(s: Selection): Selection | undefined {
	const { text, start, end } = s;
	const first = start === 0 ? 0 : text.lastIndexOf('\n', start - 1) + 1;
	const next = text.indexOf('\n', end);
	const last = next < 0 ? text.length : next;
	const prefix = list.exec(text.slice(first, start));
	if (!prefix) return;
	const rest = text.slice(first + prefix[0].length, start) + text.slice(end, last);
	if (!rest.trim()) return splice(s, first, last, '', 0);
	const [, indent, mark] = prefix;
	const number = /^(\d+)([.)]) /.exec(mark);
	const marker = number ? `${Number(number[1]) + 1}${number[2]} ` : mark.replace(/\[[xX]\]/, '[ ]');
	const insert = '\n' + indent + marker;
	return splice(s, start, end, insert, insert.length);
}

export function format(s: Selection, command: Command): Selection {
	const { text, start, end } = s;
	switch (command) {
		case 'bold': return wrap(s, '**');
		case 'italic': return wrap(s, '*');
		case 'strike': return wrap(s, '~~');
		case 'code': return wrap(s, '`');
		case 'link': {
			const label = text.slice(start, end).replace(/[\[\]\\]/g, '\\$&');
			const insert = `[${label}](https://)`;
			const offset = label.length + 3;
			return splice(s, start, end, insert, label ? offset : 1, label ? offset + 8 : 1);
		}
	}
	const first = start === 0 ? 0 : text.lastIndexOf('\n', start - 1) + 1;
	const next = text.indexOf('\n', Math.max(start, end - 1));
	const last = next < 0 ? text.length : next;
	const value = text.slice(first, last);
	if (command === 'block') {
		if (value.length >= 8 && value.startsWith('```\n') && value.endsWith('\n```')) {
			const inner = value.slice(4, -4);
			return splice(s, first, last, inner, 0, inner.length);
		}
		if (text.slice(first - 4, first) === '```\n' && text.slice(last, last + 4) === '\n```') {
			return splice(s, first - 4, last + 4, value, start - first, end - first);
		}
		return splice(s, first, last, '```\n' + value + '\n```', start - first + 4, end - first + 4);
	}
	if (command === 'rule') {
		const insert = value ? value + '\n\n---\n\n' : '---\n\n';
		return splice(s, first, last, insert, insert.length);
	}
	const lines = value.split('\n');
	const rule = lineMarks[command];
	const matches = rule ? lines.map((line) => rule[0].exec(line)) : [];
	const remove = !!rule && matches.every((match) => match && sameMark(match[2] ?? match[0], rule[1], command));
	let oldOffset = first;
	let newOffset = first;
	let newStart = start;
	let newEnd = end;
	const changed = lines.map((line, i) => {
		const match = matches[i];
		let at = match?.[1]?.length ?? (rule?.[0] === list ? line.match(/^[ \t]*/)![0].length : 0);
		let take = (match?.[0].length ?? at) - at;
		let add = rule && !remove ? (command === 'number' ? `${i + 1}. ` : rule[1]) : '';
		if (command === 'indent' || command === 'outdent') {
			at = 0;
			take = 0;
			if (list.test(line)) {
				if (command === 'indent') add = '  ';
				else take = /^[ ]{1,2}|^\t/.exec(line)?.[0].length ?? 0;
			}
		}
		const map = (position: number) => newOffset + (position - oldOffset < at
			? position - oldOffset : Math.max(at, position - oldOffset - take) + add.length);
		if (start >= oldOffset && start <= oldOffset + line.length) newStart = map(start);
		if (end >= oldOffset && end <= oldOffset + line.length) newEnd = map(end);
		const result = line.slice(0, at) + add + line.slice(at + take);
		oldOffset += line.length + 1;
		newOffset += result.length + 1;
		return result;
	}).join('\n');
	if (end === last + 1) newEnd = first + changed.length + 1;
	return splice(s, first, last, changed, newStart - first, newEnd - first);
}

function sameMark(mark: string, wanted: string, command: Command): boolean {
	if (command === 'number') return /^\d/.test(mark);
	if (command === 'bullet') return /^[-+*] $/.test(mark);
	if (command === 'check') return /^[-+*] \[[ xX]\] $/.test(mark);
	return mark === wanted;
}

export function remember(history: Selection[], value: Selection): Selection[] {
	let remaining = 4 * 1024 * 1024 - value.text.length;
	const keep = history.slice(-99);
	let first = keep.length;
	while (first > 0 && (remaining -= keep[first - 1].text.length) >= 0) first--;
	return [...keep.slice(first), value];
}

const graphemes = new Intl.Segmenter();
export function textCounts(text: string) {
	const words = text.trim();
	let characters = 0;
	for (const _ of graphemes.segment(text)) characters++;
	return { words: words ? words.split(/\s+/u).length : 0, characters };
}

/** Keep the breaks on unchanged lines and on edits that keep the line count.
 * If lines were inserted or removed, use the original's usual break in the changed region. */
export function preserveLineEndings(original: string, text: string): string {
	if (!original.includes('\r')) return text;
	const endings = original.match(/\r\n?|\n/g) ?? [];
	const counts = new Map<string, number>();
	for (const ending of endings) counts.set(ending, (counts.get(ending) ?? 0) + 1);
	const usual = [...counts].sort((a, b) => b[1] - a[1])[0][0];
	if (counts.size === 1) return text.replace(/\n/g, usual);

	const before = original.split(/\r\n?|\n/);
	const after = text.split('\n');
	let prefix = 0;
	let suffix = 0;
	if (before.length !== after.length) {
		while (prefix < Math.min(before.length, after.length) && before[prefix] === after[prefix]) prefix++;
		while (suffix < Math.min(before.length, after.length) - prefix && before.at(-1 - suffix) === after.at(-1 - suffix)) suffix++;
	}
	const shift = before.length - after.length;
	return after.map((line, i) => {
		if (i === after.length - 1) return line;
		const ending = shift === 0 || i < prefix ? endings[i]
			: i >= after.length - suffix ? endings[i + shift] : usual;
		return line + (ending ?? usual);
	}).join('');
}
