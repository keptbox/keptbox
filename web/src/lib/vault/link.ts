import { CHUNK, HEADER_BYTES, fromBase64, openWithKey, plainIn, sealedChunks, toBase64 } from './crypto.ts';

// A link to one vault file. The server keeps the link and serves the sealed file as it would any
// other. What opens it, the file's own key with its name, travels after the # of the address, which
// browsers never send anywhere. It reaches nothing else of the vault: every file has its own key.

export type LinkedFile = { key: Uint8Array<ArrayBuffer>; name: string; type: string; size: number };

const VERSION = 'v1';
const toUrl = (b: Uint8Array) => toBase64(b).replaceAll('+', '-').replaceAll('/', '_').replace(/=+$/, '');
const fromUrl = (s: string) => fromBase64(s.replaceAll('-', '+').replaceAll('_', '/').padEnd(Math.ceil(s.length / 4) * 4, '='));

/** What goes after the #. */
export function makeFragment(f: LinkedFile): string {
	const meta = new TextEncoder().encode(JSON.stringify({ n: f.name, t: f.type, s: f.size }));
	return `#${VERSION}.${toUrl(f.key)}.${toUrl(meta)}`;
}

/** What the address says, or null. It comes from whoever sent the link: nothing in it is trusted. */
export function readFragment(hash: string): LinkedFile | null {
	const [version, key, meta, ...rest] = hash.replace(/^#/, '').split('.');
	if (version !== VERSION || !key || !meta || rest.length) return null;
	try {
		const raw = fromUrl(key);
		const m = JSON.parse(new TextDecoder().decode(fromUrl(meta)));
		const good = raw.length === 32 && typeof m.n === 'string' && m.n.length > 0 && m.n.length <= 1024 && typeof m.t === 'string' && Number.isSafeInteger(m.s) && m.s >= 0;
		return good ? { key: raw, name: m.n, type: m.t, size: m.s } : null;
	} catch {
		return null;
	}
}

const showable: Record<string, string> = { jpg: 'image/jpeg', jpeg: 'image/jpeg', png: 'image/png', gif: 'image/gif', webp: 'image/webp', mp4: 'video/mp4', webm: 'video/webm' };

/**
 * The type to show it as on the page, or null. Only what an img or a video element takes, which run
 * nothing, by the stated type or, if it states none, by the end of the name. Anything else is only
 * ever saved: a blob opened in a page would run as this site, and all of this comes from the address.
 */
export function shownType(f: { name: string; type: string }): string | null {
	if (f.type) return Object.values(showable).includes(f.type) ? f.type : null;
	return showable[/\.([a-z0-9]+)$/i.exec(f.name)?.[1].toLowerCase() ?? ''] ?? null;
}

/** Opens the sealed file. Throws if it was changed, cut short or is another file. */
export async function openLinked(sealed: Blob, f: LinkedFile, type: string, progress?: (done: number) => void): Promise<Blob> {
	if (plainIn(sealed.size, f.size) === null) throw new Error('this file does not match its link');
	const part = async (start: number, end: number) => new Uint8Array(await sealed.slice(start, end).arrayBuffer());
	const opener = await openWithKey(f.key, await part(0, HEADER_BYTES));
	const parts: Uint8Array<ArrayBuffer>[] = [];
	let read = 0;
	for (const c of sealedChunks(sealed.size)) {
		const opened = await opener.chunk(await part(c.start, c.end), c.index, c.last);
		parts.push(read + opened.length > f.size ? opened.slice(0, Math.max(0, f.size - read)) : opened); // the padding goes
		read += opened.length;
		progress?.(Math.min(f.size, (c.index + 1) * CHUNK));
	}
	return new Blob(parts, { type });
}
