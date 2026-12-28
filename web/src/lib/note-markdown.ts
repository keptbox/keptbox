// Markdown as people write it in their notes, Obsidian's additions with it (ADR 0078): read into blocks that are drawn as
// text, never as HTML. mobile/lib/ui/note_markdown.dart reads the same way.
// A note can come from anyone. So every pattern here can match a line in one way only: the
// time to read a note grows with its length and no faster.
export type Inline = { kind: 'text' | 'code' | 'tag' | 'foot'; text: string }
	| { kind: 'bold' | 'italic' | 'strike' | 'mark'; children: Inline[] }
	| { kind: 'link'; text: string; address: string }
	/** Another file by its name: a link to it, or its picture in the note ([embed]). */
	| { kind: 'file'; text: string; name: string; embed: boolean; width?: number };
export type Block = { kind: 'paragraph' | 'h1' | 'h2' | 'h3' | 'h4' | 'h5' | 'h6'; parts: Inline[] }
	| { kind: 'code'; text: string; language: string }
	| { kind: 'rule' }
	| { kind: 'quote'; blocks: Block[] }
	/** A box with a title and a colour: `> [!tip] Title`. [open] is undefined when it does not fold. */
	| { kind: 'callout'; type: string; title: Inline[]; open?: boolean; blocks: Block[] }
	| { kind: 'table'; align: Align[]; head: Inline[][]; rows: Inline[][][] }
	| { kind: 'properties'; values: [string, string][] }
	| { kind: 'footnote'; label: string; parts: Inline[] }
	| { kind: 'list'; ordered: boolean; items: Item[] };
export type Align = 'start' | 'center' | 'end';
export type Item = { parts: Inline[]; checked?: boolean; number?: number; children: Extract<Block, { kind: 'list' }>[] };

const unsafe = /[\s\\\u0000-\u001f\u007f-\u009f\u200e\u200f\u202a-\u202e\u2066-\u2069]/u;

export function linkAddress(raw: string): string | undefined {
	if (!/^https?:\/\/[^/?#]/i.test(raw) || unsafe.test(raw)) return;
	try {
		const url = new URL(raw);
		if (url.hostname && !raw.split(/[/?#]/, 3)[2]?.includes('@') && !url.username && !url.password) return url.href;
	} catch { /* An unfinished address is plain text. */ }
}

// A file beside the note, from a link without an address of its own: its name alone, whatever folders are written before it.
function fileName(raw: string): string | undefined {
	if (/^[a-z][a-z0-9+.-]*:/i.test(raw) || raw.startsWith('#') || raw.startsWith('//')) return;
	let name = raw.split(/[#?]/, 1)[0];
	try { name = decodeURIComponent(name); } catch { /* As it is written. */ }
	name = name.slice(name.lastIndexOf('/') + 1).trim();
	return name && name !== '.' && name !== '..' && !/[\\\u0000-\u001f]/.test(name) ? name : undefined;
}

const escaped = (text: string) => text.replace(/\\([\\`*_~\[\]!|#=])/g, '$1');
const inlineMatch = new RegExp([
	String.raw`\\[\\${'`'}*_~\[\]!|#=]`, // 1, 2, 3: [[file|words]]
	String.raw`(!?)\[\[([^\[\]|\n]{1,300})(?:\\?\|([^\[\]\n]{0,300}))?\]\]`, // 4: a footnote
	String.raw`\[\^([^\]\s]{1,40})\]`, // 5, 6: [words](address)
	String.raw`!?\[((?:\\[^\n]|[^\[\]\\\n])*)\]\(([^()\s]+)\)`, // 7, 8: code
	'(`)([^`\\n]+)`', // 9: bold and the like begins; [ending] finds where it ends
	String.raw`(\*{1,3}|_{1,3}|~~|==)(?=\S)`, // 10: an address as it is
	'(https?:\\/\\/[^\\s<>"\'`|\\\\]{1,2000})', // 11: a tag
	String.raw`#([\p{L}\p{N}_\/\-]{1,80})`
].join('|'), 'gu');
const word = /[\p{L}\p{N}]/u;

/** Where the first [mark] from [first] on stands that can end words, one after a letter that is no space. What was found is
 * kept, so that a text full of marks is gone through once and not once for each of them. */
function ending(text: string) {
	const found = new Map<string, { from: number; at: number }>();
	return (mark: string, first: number): number => {
		const known = found.get(mark);
		if (known && first >= known.from && first <= known.at) return known.at;
		let at = text.indexOf(mark, first);
		while (at >= 0 && /\s/.test(text[at - 1])) at = text.indexOf(mark, at + 1);
		if (at < 0) at = Infinity;
		found.set(mark, { from: first, at });
		return at;
	};
}

function inline(text: string, depth = 0): Inline[] {
	if (depth >= 8) return [{ kind: 'text', text }];
	const parts: Inline[] = [];
	const say = (words: string) => {
		if (!words) return;
		const last = parts.at(-1);
		if (last?.kind === 'text') last.text += words;
		else parts.push({ kind: 'text', text: words });
	};
	const find = new RegExp(inlineMatch.source, inlineMatch.flags); // its place is its own: this calls itself
	const end = ending(text);
	let from = 0;
	for (let match = find.exec(text); match; match = find.exec(text)) {
		const start = match.index;
		const [, embeds, target, alias, foot, label, raw, tick, literal, begins, bare, tag] = match;
		let whole = match[0], mark = begins, inside = '';
		if (begins) {
			// *** may be three marks, two or one: the longest that ends within 2048 letters.
			for (; mark; mark = begins.length === mark.length && /^[~=]/.test(mark) ? '' : mark.slice(1)) {
				const first = start + mark.length, at = end(mark, first + 1);
				if (at - first > 2048) continue;
				inside = text.slice(first, at);
				whole = text.slice(start, at + mark.length);
				break;
			}
			if (!mark) {
				find.lastIndex = start + 1; // a letter like any other
				continue;
			}
		}
		const before = text[start - 1] ?? '', after = text[start + whole.length] ?? '';
		// Inside a word an underscore is a letter, and a # or an address is no beginning.
		if ((mark?.startsWith('_') && (word.test(before) || word.test(after))) || ((tag || bare) && (word.test(before) || /[/&#]/.test(before))) || (tag && !/[^\p{N}]/u.test(tag))) {
			const skip = mark ?? whole[0];
			say(text.slice(from, start) + skip);
			find.lastIndex = from = start + skip.length;
			continue;
		}
		say(text.slice(from, start));
		from = start + whole.length;
		if (target !== undefined) {
			const name = fileName(target.replace(/\\$/, '')), size = /^(\d{1,4})(?:x\d{1,4})?$/.exec(alias ?? '');
			if (name) parts.push({ kind: 'file', name, text: (embeds && size ? '' : alias?.trim()) || target.trim(), embed: !!embeds, width: embeds && size ? Number(size[1]) : undefined });
			else say(alias?.trim() || target.replace(/^#/, ''));
		} else if (foot !== undefined) parts.push({ kind: 'foot', text: foot });
		else if (label !== undefined) {
			const picture = whole.startsWith('!'), address = linkAddress(raw), name = address ? undefined : fileName(raw), words = escaped(label);
			// A picture from elsewhere is not fetched: that would tell the other server who reads this note, and when.
			if (address) parts.push({ kind: 'link', text: words || address, address });
			else if (name) parts.push({ kind: 'file', name, text: words || name, embed: picture });
			else say(raw.startsWith('#') ? words : whole);
		} else if (tick) parts.push({ kind: 'code', text: literal });
		else if (mark) {
			const kind = mark === '~~' ? 'strike' : mark === '==' ? 'mark' : mark.length === 1 ? 'italic' : 'bold';
			const children = inline(inside, depth + 1);
			parts.push({ kind, children: mark.length === 3 ? [{ kind: 'italic', children }] : children });
			find.lastIndex = from;
		} else if (bare) {
			let length = bare.length;
			while (length && '.,;:!?)]*_~'.includes(bare[length - 1])) length--;
			const clean = bare.slice(0, length), address = linkAddress(clean);
			if (address) parts.push({ kind: 'link', text: clean, address });
			else say(clean);
			find.lastIndex = from = start + clean.length;
		} else if (tag) parts.push({ kind: 'tag', text: tag });
		else say(escaped(whole));
	}
	say(text.slice(from));
	return parts;
}

const heading = /^(#{1,6}) +(.*)$/s;
const fence = /^ {0,3}(`{3,}|~{3,})(?![^`]*`)[ \t]*([^\s`~]*)/;
const rule = /^ {0,3}(?:(?:-[ \t]*){3,}|(?:\*[ \t]*){3,}|(?:_[ \t]*){3,})$/;
const listItem = /^([ \t]*)(?:[-+*] |(\d{1,9})[.)] )(?:\[([ xX])\] )?(.*)$/s;
const quoted = /^ {0,3}>/;
const callout = /^\[!([\p{L}\p{N}_-]{1,40})\]([+-]?)[ \t]*(.*)$/su;
const note = /^\[\^([^\]\s]{1,40})\]:[ \t]*(.*)$/s;
const property = /^([\p{L}\p{N}_ .-]{1,60}):(?:[ \t]+(.*))?$/su;

/** The cells of a line of a table; a | in code or after a \ is a letter. */
function cells(line: string): string[] {
	const out: string[] = [];
	let cell = '', code = false;
	line = line.trim();
	for (let i = line.startsWith('|') ? 1 : 0; i < line.length; i++) {
		const c = line[i];
		if (c === '\\' && line[i + 1] === '|') { cell += '|'; i++; }
		else if (c === '|' && !code) { out.push(cell.trim()); cell = ''; }
		else {
			if (c === '`') code = !code && line.includes('`', i + 1);
			cell += c;
		}
	}
	if (cell.trim() || !line.endsWith('|')) out.push(cell.trim());
	return out;
}

function columns(line: string | undefined): Align[] | undefined {
	if (!line || !/^[ \t|:-]+$/.test(line) || !line.includes('-') || !line.includes('|')) return;
	const all = cells(line);
	if (all.length > 60 || !all.every((c) => /^:?-+:?$/.test(c))) return;
	return all.map((c) => (c.endsWith(':') ? (c.startsWith(':') ? 'center' : 'end') : 'start'));
}

/** What a note says about itself at its top, between two lines of ---. */
function properties(lines: string[]): { values: [string, string][]; next: number } | undefined {
	if (lines[0]?.trimEnd() !== '---') return;
	const values: [string, string][] = [];
	for (let i = 1; i < lines.length && i < 200; i++) {
		const line = lines[i].trimEnd();
		if (line === '---') return values.length ? { values, next: i + 1 } : undefined;
		const own = property.exec(line), more = /^\s+-\s+(.*)$|^-\s+(.*)$/s.exec(line);
		if (own) values.push([own[1].trim(), (own[2] ?? '').replace(/^\[(.*)\]$/, '$1').replace(/^(["'])(.*)\1$/, '$2')]);
		else if (more && values.length) {
			const last = values.at(-1)!;
			last[1] += (last[1] ? ', ' : '') + (more[1] ?? more[2]).replace(/^(["'])(.*)\1$/, '$2');
		} else if (line) return;
	}
}

export function noteMarkdown(text: string): Block[] {
	const lines = text.split(/\r\n?|\n/), about = properties(lines);
	const room = { empty: 10_000 };
	return about ? [{ kind: 'properties', values: about.values }, ...read(lines.slice(about.next), 0, room)] : read(lines, 0, room);
}

/** [room] is how many cells that a table's rows leave out are still added in this note: two letters could else ask for sixty. */
function read(lines: string[], depth: number, room: { empty: number }): Block[] {
	const blocks: Block[] = [];
	let paragraph: string[] = [];
	let stack: { depth: number; block: Extract<Block, { kind: 'list' }> }[] = [];

	function flush() {
		if (paragraph.length) blocks.push({ kind: 'paragraph', parts: inline(paragraph.join('\n')) });
		paragraph = [];
	}

	for (let i = 0; i < lines.length; i++) {
		const line = lines[i];
		const item = listItem.exec(line);
		if (item && !rule.test(line)) {
			flush();
			const [, indent, number, check, words] = item;
			let deep = indent.replace(/\t/g, '  ').length;
			if (stack.length >= 12) deep = Math.min(deep, stack.at(-1)!.depth);
			const ordered = number !== undefined;
			while (stack.length && stack.at(-1)!.depth > deep) stack.pop();
			const current = stack.at(-1);
			if (!current || current.depth !== deep || current.block.ordered !== ordered) {
				const block = { kind: 'list' as const, ordered, items: [] as Item[] };
				if (current?.depth === deep) stack.pop();
				const parent = stack.at(-1)?.block.items.at(-1);
				(parent?.children ?? blocks).push(block);
				stack.push({ depth: deep, block });
			}
			stack.at(-1)!.block.items.push({ parts: inline(words), number: number ? Number(number) : undefined, checked: check === undefined ? undefined : check !== ' ', children: [] });
			continue;
		}
		const opening = fence.exec(line), title = heading.exec(line), foot = note.exec(line);
		// The words of an item go on under it, set in.
		if (stack.length && /^(?:  |\t)\s*\S/.test(line) && !opening) {
			const last = stack.at(-1)!.block.items.at(-1)!;
			last.parts.push({ kind: 'text', text: '\n' }, ...inline(line.trim()));
			continue;
		}
		stack = [];
		const align = line.includes('|') && !quoted.test(line) ? columns(lines[i + 1]) : undefined, head = align && cells(line);
		if (opening) {
			flush();
			const code: string[] = [];
			for (i++; i < lines.length; i++) {
				const close = lines[i].trim();
				if (close.length >= opening[1].length && [...close].every((c) => c === opening[1][0])) break;
				code.push(lines[i]);
			}
			blocks.push({ kind: 'code', text: code.join('\n'), language: opening[2].slice(0, 30) });
		} else if (title) {
			flush();
			blocks.push({ kind: `h${title[1].length}` as 'h1', parts: inline(title[2].trimEnd()) });
		} else if (rule.test(line)) {
			flush();
			blocks.push({ kind: 'rule' });
		} else if (quoted.test(line) && depth < 6) {
			flush();
			const within: string[] = [];
			for (; i < lines.length && quoted.test(lines[i]); i++) within.push(lines[i].replace(/^ {0,3}> ?/, ''));
			i--;
			const box = callout.exec(within[0]);
			if (box) blocks.push({ kind: 'callout', type: box[1].toLowerCase(), title: inline(box[3].trim() || box[1][0].toUpperCase() + box[1].slice(1).toLowerCase()), open: box[2] ? box[2] === '+' : undefined, blocks: read(within.slice(1), depth + 1, room) });
			else blocks.push({ kind: 'quote', blocks: read(within, depth + 1, room) });
		} else if (align && head!.length === align.length) {
			flush();
			const row = (words: string[]) => {
				const own = words.slice(0, align.length).map((w) => inline(w));
				while (own.length < align.length && room.empty-- > 0) own.push([]);
				return own;
			};
			const rows: Inline[][][] = [];
			for (i += 2; i < lines.length && lines[i].includes('|') && lines[i].trim(); i++) rows.push(row(cells(lines[i])));
			i--;
			blocks.push({ kind: 'table', align, head: row(head!), rows });
		} else if (foot) {
			flush();
			blocks.push({ kind: 'footnote', label: foot[1], parts: inline(foot[2]) });
		} else if (line.trim()) paragraph.push(line);
		else flush();
	}
	flush();
	return blocks;
}

export type Colored = { kind: 'plain' | 'comment' | 'string' | 'number' | 'word'; text: string };
const hashComments = /^(py|python|sh|bash|zsh|shell|console|ya?ml|toml|rb|ruby|dockerfile|make|makefile|ini|conf|r|perl|nix)$/;
const dashComments = /^(sql|lua|hs|haskell|elm)$/;
const words = 'abstract|and|as|async|await|break|case|catch|class|const|continue|def|default|defer|del|do|elif|else|enum|except|export|extends|false|final|finally|fn|for|from|func|function|go|if|implements|import|in|interface|is|lambda|let|match|mut|new|nil|none|not|null|or|package|pass|private|protected|pub|public|raise|return|select|self|static|struct|super|switch|this|throw|true|try|type|use|val|var|void|where|while|with|yield|insert|update|delete|create|table|join|echo|then|fi|done';

/** Code with its comments, strings, numbers and usual words told apart: the same few rules for every language. */
export function colored(text: string, language: string): Colored[] {
	const name = language.toLowerCase();
	if (!name || /^(text|txt|plain|md|markdown|mermaid)$/.test(name) || text.length > 20_000) return [{ kind: 'plain', text }];
	const comment = hashComments.test(name) ? '#[^\\n]*' : dashComments.test(name) ? '--[^\\n]*' : '\\/\\/[^\\n]*|\\/\\*[\\s\\S]{0,4000}?\\*\\/';
	const find = new RegExp(`(${comment})|("(?:\\\\.|[^"\\\\\\n]){0,1000}"|'(?:\\\\.|[^'\\\\\\n]){0,1000}')|(\\b\\d[\\w.]*)|\\b(${words})\\b`, dashComments.test(name) ? 'gi' : 'g');
	const out: Colored[] = [];
	let from = 0;
	for (const m of text.matchAll(find)) {
		if (m.index > from) out.push({ kind: 'plain', text: text.slice(from, m.index) });
		out.push({ kind: m[1] ? 'comment' : m[2] ? 'string' : m[3] ? 'number' : 'word', text: m[0] });
		from = m.index + m[0].length;
	}
	if (from < text.length) out.push({ kind: 'plain', text: text.slice(from) });
	return out;
}

/** The look of a callout by its kind, as people know them: which of a few colours, and which sign. */
export function calloutLook(type: string): 'info' | 'tip' | 'done' | 'ask' | 'warn' | 'bad' | 'example' | 'quote' {
	if (/^(tip|hint|important|abstract|summary|tldr)$/.test(type)) return 'tip';
	if (/^(success|check|done)$/.test(type)) return 'done';
	if (/^(question|help|faq)$/.test(type)) return 'ask';
	if (/^(warning|caution|attention)$/.test(type)) return 'warn';
	if (/^(failure|fail|missing|danger|error|bug)$/.test(type)) return 'bad';
	if (type === 'example') return 'example';
	if (/^(quote|cite)$/.test(type)) return 'quote';
	return 'info';
}
