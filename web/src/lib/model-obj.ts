// An .obj and its colours made ready for the library, which reads them as few programs write them (ADR 0111).
import { ShapeUtils, Vector2 } from 'three';
import type { FindBeside } from './model-files.ts';
import { counter, pictureOf, tooMuch, type Limits } from './model-limits.ts';

/** One line for each thing said: Windows ends lines in its own way, and a \ at the end goes on in the next. */
export const joined = (text: string) => text.replace(/\r\n?/g, '\n').replace(/\\\n/g, ' ');

// Each looks for the beginning of its own line only: `^\s*` goes on over the empty lines below, and from each of them anew.
const AT = String.raw`^[^\S\n\r\u2028\u2029]*`;
export const PARTS = new RegExp(String.raw`${AT}(?:[og]|usemtl)\s`, 'gm');
const FACE = new RegExp(String.raw`${AT}f\s`, 'm');
const LIBRARY = new RegExp(String.raw`${AT}mtllib[^\S\n\r\u2028\u2029]+(\S.*)$`, 'gm');

/** The library draws a face of many corners as a fan from its first one, which fills whatever notch it has: such faces are cut into
 * triangles here, as long as [notches] allows: it takes the square of their corners, and one face can have a million. And one loose line makes it draw all faces of its part as lines: where there are faces, lines and points go. */
export function facesOf(text: string, notches = Infinity): string {
	const room = { notches }, hasFaces = FACE.test(text), points: number[] = [], out: string[] = [];
	let changed = false;
	for (const line of text.split('\n')) {
		const said = line.trimStart(), kind = said.slice(0, 2).replace('\t', ' ');
		if (kind === 'v ') {
			const [, x, y, z] = said.split(/\s+/);
			points.push(+x, +y, +z);
		} else if (hasFaces && (kind === 'l ' || kind === 'p ')) {
			changed = true;
			continue;
		} else if (kind === 'f ') {
			const cut = notched(said.trimEnd().split(/\s+/).slice(1), points, room);
			if (cut) {
				changed = true;
				out.push(...cut);
				continue;
			}
		}
		out.push(line);
	}
	return changed ? out.join('\n') : text;
}

/** A face with a notch as triangles, seen from the same side; null for all others. */
function notched(corners: string[], points: number[], room: { notches: number }): string[] | null {
	const n = corners.length;
	if (n < 4) return null;
	const at = corners.map((c) => {
		const i = parseInt(c);
		return (i < 0 ? points.length / 3 + i : i - 1) * 3;
	});
	if (at.some((i) => !(i >= 0 && i < points.length))) return null;
	// Which way it looks, and from there: flat.
	const way = [0, 0, 0];
	for (let i = 0; i < n; i++) {
		const a = at[i], b = at[(i + 1) % n];
		for (let k = 0; k < 3; k++) {
			const u = (k + 1) % 3, v = (k + 2) % 3;
			way[k] += (points[a + u] - points[b + u]) * (points[a + v] + points[b + v]);
		}
	}
	const most = way.map(Math.abs), k = most[0] > most[1] && most[0] > most[2] ? 0 : most[1] > most[2] ? 1 : 2;
	if (!(most[k] > 0)) return null;
	const flat = at.map((i) => new Vector2(points[i + ((k + 1) % 3)], points[i + ((k + 2) % 3)])), side = Math.sign(way[k]);
	const turn = (a: Vector2, b: Vector2, c: Vector2) => ((b.x - a.x) * (c.y - b.y) - (b.y - a.y) * (c.x - b.x)) * side;
	if (flat.every((p, i) => turn(p, flat[(i + 1) % n], flat[(i + 2) % n]) >= -1e-9 * most[k])) return null;
	if ((room.notches -= n * n) < 0) return null;
	const cut = ShapeUtils.triangulateShape(flat.map((p) => p.clone()), []);
	if (!cut.length) return null;
	return cut.map(([a, b, c]) => `f ${(turn(flat[a], flat[b], flat[c]) < 0 ? [a, c, b] : [a, b, c]).map((i) => corners[i]).join(' ')}`);
}

export type Colours = { mtl: string; pictures: Map<string, { name: string; file: ArrayBuffer }>; missing: string[] };

const OPTIONS: Record<string, number> = { mm: 2, bm: 1, boost: 1, texres: 1, imfchan: 1, type: 1, blendu: 1, blendv: 1, cc: 1, clamp: 1 };

/** What stands behind map_Kd and its like: the name, which may have spaces, and before it what the library knows to use. */
function mapOf(said: string): { options: string; name: string } {
	let rest = said.trim(), options = '';
	for (let m; (m = /^-(\w+)\s+/.exec(rest)); ) {
		const what = m[1].toLowerCase(), numbers = /^[ost]$/.test(what), many = numbers ? 3 : OPTIONS[what];
		if (!many) break;
		rest = rest.slice(m[0].length);
		const values: string[] = [];
		for (let v; values.length < many && (v = (numbers ? /^([-+]?[\d.]+(?:e[-+]?\d+)?)\s+/i : /^(\S+)\s+/).exec(rest)); rest = rest.slice(v[0].length)) values.push(v[1]);
		if (what === 'bm' || ((what === 's' || what === 'o') && values.length)) {
			while (what !== 'bm' && values.length < 3) values.push(what === 's' ? '1' : '0');
			if (values.every((v) => Number.isFinite(+v))) options += `-${what} ${values.join(' ')} `;
		}
	}
	return { options, name: rest.trim() };
}

/** All colours an .obj names, in one text, with the pictures under names of their own: nothing in it leads anywhere. */
export async function coloursOf(text: string, find: FindBeside | undefined, limits: Limits, already: number): Promise<Colours> {
	const pixels = counter(limits.pixels), missing = new Set<string>(), out: string[] = [];
	const pictures: Colours['pictures'] = new Map(), known = new Map<string, string | null>();
	let total = already;
	const get = async (name: string) => {
		const file = await find?.(name);
		if (file && (total += file.size) > limits.bytes) throw tooMuch();
		return file ? await file.read() : null;
	};
	// Under which name it lies among the pictures; null: it is not there, or is none.
	const picture = async (name: string) => {
		if (!known.has(name)) {
			const file = await get(name), is = file && pictureOf(new Uint8Array(file));
			if (is) {
				pixels(is.width * is.height);
				pictures.set(`picture-${pictures.size}`, { name, file });
			}
			known.set(name, is ? `picture-${pictures.size - 1}` : null);
		}
		return known.get(name)!;
	};
	const read = async (library: string) => {
		const file = await get(library);
		if (!file) return false;
		const folder = library.replace(/[^/\\]*$/, '');
		for (const line of joined(new TextDecoder().decode(file)).split('\n')) {
			const map = /^\s*(map_\w+|bump|norm|disp|decal|refl)\s+(.*)$/is.exec(line);
			if (!map) {
				out.push(line);
				continue;
			}
			if (!/^(map_(kd|ke|d|bump)|bump|norm)$/i.test(map[1])) continue; // not shown: shine, height, mirrors
			const { options, name } = mapOf(map[2]);
			if (!name) continue;
			// Beside the colours that name it, or else where the shapes are.
			const whole = /^([a-z]:|[/\\])/i.test(name), beside = folder && !/^[a-z][a-z0-9+.-]+:/i.test(name) ? folder + (whole ? name.split(/[/\\]/).pop() : name) : '';
			const lies = (beside && (await picture(beside))) || (await picture(name));
			if (lies) out.push(`${map[1]} ${options}${lies}`);
			else missing.add(name);
		}
		return true;
	};
	const named = new Set([...text.matchAll(LIBRARY)].map((m) => m[1].trimEnd()));
	if (named.size > 100) throw tooMuch();
	for (const said of named) {
		if (await read(said)) continue; // one name, also with spaces in it
		for (const name of said.split(/\s+(?=\S)/)) if (name === said || !(await read(name))) missing.add(name);
	}
	return { mtl: out.length ? out.join('\n') + '\n' : '', pictures, missing: [...missing] };
}
