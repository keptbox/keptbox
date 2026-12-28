// A name the server takes (its rules: docs/adr/0003-file-names.md, server/internal/names), as the app's
// mobile/lib/names.dart, with the same table (mobile/test/data/server_names.json): what it would refuse
// becomes what looks the same, as rclone does: a dot or a space at the end, the characters Windows forbids,
// control characters (K1703: "DOC-20250916-WA0008." from WhatsApp, possible on Linux and macOS as well).
const wide: Record<string, string> = { '<': '＜', '>': '＞', ':': '：', '"': '＂', '/': '／', '\\': '＼', '|': '｜', '?': '？', '*': '＊' };
const reserved = new Set(['CON', 'PRN', 'AUX', 'NUL', 'CONIN$', 'CONOUT$', ...[1, 2, 3, 4, 5, 6, 7, 8, 9, '¹', '²', '³'].flatMap((n) => [`COM${n}`, `LPT${n}`])]);
const bytes = (s: string) => new TextEncoder().encode(s).length;

// The name a new folder is offered: base, or "base (2)" and on when one beside it has that.
export function freeName(base: string, beside: string[]): string {
	const taken = new Set(beside.map((n) => n.toLowerCase()));
	let name = base;
	for (let i = 2; taken.has(name.toLowerCase()); i++) name = `${base} (${i})`;
	return name;
}

// The box a name is offered in: chosen, so that typing puts another in its place.
export function offered(el: HTMLInputElement) {
	requestAnimationFrame(() => (el.focus(), el.select()));
}

export function serverName(name: string): string {
	if (name === '') return '＿';
	let s = '';
	for (const ch of name) {
		const r = ch.codePointAt(0)!;
		if (r < 0x20) s += String.fromCodePoint(0x2400 + r);
		else if (r === 0x7f) s += '␡';
		else if ((r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) || r === 0x200b || r === 0xfeff) s += '�';
		else s += wide[ch] ?? ch;
	}
	const lead = s.length - s.replace(/^ +/, '').length;
	if (lead > 0) s = '␠'.repeat(lead) + s.slice(lead);
	const trail = /[. ]+$/.exec(s);
	if (trail) s = s.slice(0, trail.index) + trail[0].replaceAll('.', '．').replaceAll(' ', '␠');
	const dot = s.indexOf('.');
	const base = dot < 0 ? s : s.slice(0, dot);
	if (reserved.has(base.trimEnd().toUpperCase())) s = `${base}＿${dot < 0 ? '' : s.slice(dot)}`;
	if (bytes(s) > 255) {
		const i = s.lastIndexOf('.');
		const ending = i > 0 && s.length - i <= 16 ? s.slice(i) : '';
		const chars = [...s.slice(0, s.length - ending.length)];
		while (chars.length && bytes(chars.join('')) > 255 - bytes(ending)) chars.pop();
		return serverName(chars.join('') + ending);
	}
	return s;
}
