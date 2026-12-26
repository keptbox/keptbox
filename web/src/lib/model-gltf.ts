// A glTF made whole before it is drawn: the files it names are put into it, so that nothing in it leads anywhere (ADR 0111).
import type { FindBeside } from './model-files.ts';
import { counter, pictureOf, tooMuch, type Limits } from './model-limits.ts';

type Packed = { buffer?: number; byteOffset?: number; count?: number; byteStride?: number };
type View = { buffer: number; byteOffset?: number; byteLength: number; byteStride?: number; extensions?: Record<string, Packed | undefined> };
type Texture = { source?: number; extensions?: Record<string, { source?: number } | undefined> };
export type Gltf = {
	asset?: { version?: string };
	scene?: number;
	scenes?: { nodes?: number[] }[];
	nodes?: { children?: number[]; mesh?: number; skin?: number }[];
	meshes?: { primitives?: unknown[] }[];
	skins?: { joints?: number[] }[];
	buffers?: { uri?: string; byteLength: number }[];
	bufferViews?: View[];
	images?: { uri?: string; mimeType?: string; bufferView?: number; name?: string }[];
	textures?: Texture[];
	materials?: unknown[];
	accessors?: { count: number; bufferView?: number; byteOffset?: number; componentType?: number; type?: string; sparse?: { count: number } }[];
	extensionsUsed?: string[];
	extensionsRequired?: string[];
};

/** Its shapes are in files that are not there. */
export class NeedsFiles extends Error {
	constructor(readonly names: string[]) {
		super(`needs ${names.join(', ')}`);
	}
}

const JSON_PART = 0x4e4f534a, BINARY_PART = 0x004e4942, MAGIC = 0x46546c67;

function unpack(data: ArrayBuffer): { json: Gltf; binary?: Uint8Array } {
	const at = new DataView(data), text = new TextDecoder();
	if (data.byteLength < 12 || at.getUint32(0, true) !== MAGIC) return { json: JSON.parse(text.decode(data)) };
	if (at.getUint32(4, true) !== 2) throw new Error('not glTF 2');
	let json: Gltf | undefined, binary: Uint8Array | undefined;
	for (let i = 12; i + 8 <= data.byteLength; ) {
		const length = at.getUint32(i, true), kind = at.getUint32(i + 4, true);
		const part = new Uint8Array(data, i + 8, length);
		if (kind === JSON_PART) json ??= JSON.parse(text.decode(part));
		else if (kind === BINARY_PART) binary ??= part;
		i += 8 + length;
	}
	if (!json) throw new Error('no scene in it');
	return { json, binary };
}

const plain = (uri: string) => {
	try {
		return decodeURIComponent(uri);
	} catch {
		return uri; // a name with a % in it, written as it is
	}
};

function fromDataUri(uri: string): Uint8Array | null {
	const m = /^data:[^,]*?(;base64)?,/i.exec(uri);
	if (!m) return null;
	const body = uri.slice(m[0].length);
	return m[1] ? Uint8Array.from(atob(plain(body)), (c) => c.charCodeAt(0)) : new TextEncoder().encode(decodeURIComponent(body));
}


const NUMBERS: Record<string, number> = { SCALAR: 1, VEC2: 2, VEC3: 3, VEC4: 4, MAT2: 4, MAT3: 9, MAT4: 16 };
const BYTES: Record<number, number> = { 5120: 1, 5121: 1, 5122: 2, 5123: 2, 5125: 4, 5126: 4 };
const PACKED = ['EXT_meshopt_compression', 'KHR_meshopt_compression'];

/** What would never end or fill the memory, in a file that anybody can have made. */
function sane(json: Gltf, limits: Limits) {
	const parents = new Set<number>();
	for (const n of json.nodes ?? []) {
		for (const c of n.children ?? []) {
			if (parents.has(c)) throw new Error('a part of it lies in two others');
			parents.add(c);
		}
	}
	for (const s of json.scenes ?? []) if (s.nodes?.some((n) => parents.has(n))) throw new Error('a part of it lies in itself');
	// What it says of itself is what the library makes room for, before it has read a single point.
	const room = counter(limits.unpacked), parts = counter(limits.parts);
	for (const a of json.accessors ?? []) room(a.count * NUMBERS[a.type!] * BYTES[a.componentType!]);
	for (const v of json.bufferViews ?? []) for (const x of PACKED) if (v.extensions?.[x]) room(v.extensions[x].count! * v.extensions[x].byteStride!);
	for (const n of json.nodes ?? []) {
		parts(1);
		if (n.mesh !== undefined) parts(json.meshes?.[n.mesh]?.primitives?.length ?? 0);
		if (n.skin !== undefined) parts(json.skins?.[n.skin]?.joints?.length ?? 0);
	}
}

/** Where it does not say which scene to show: the first with a shape in it, or all there is where it has none. */
function oneScene(json: Gltf) {
	if (json.scene !== undefined) return;
	const nodes = json.nodes ?? [], shows = (i: number): boolean => nodes[i]?.mesh !== undefined || !!nodes[i]?.children?.some(shows);
	const first = json.scenes?.findIndex((s) => s.nodes?.some(shows)) ?? -1, inside = new Set(nodes.flatMap((n) => n.children ?? []));
	json.scene = first >= 0 ? first : (json.scenes ??= []).push({ nodes: nodes.map((_, i) => i).filter((i) => !inside.has(i)) }) - 1;
}

/** One GLB with everything in it, and the names of the pictures that are not there: it is drawn without them. */
export async function wholeGltf(data: ArrayBuffer, find: FindBeside | undefined, limits: Limits): Promise<{ glb: ArrayBuffer; missing: string[]; pictures: string[] }> {
	const { json, binary } = unpack(data);
	sane(json, limits);
	oneScene(json);
	const most = limits.bytes;
	const parts: Uint8Array[] = [];
	let length = 0;
	const add = (bytes: Uint8Array) => {
		const at = length;
		parts.push(bytes);
		length = Math.ceil((at + bytes.byteLength) / 8) * 8; // numbers of eight bytes and less can be read where they lie
		if (length > most) throw tooMuch('too large');
		return at;
	};
	const beside = async (uri: string) => {
		const name = uri.replace(/[?#].*$/s, ''); // what a web server is told behind the name
		const file = (await find?.(plain(name))) ?? (name === uri ? null : await find?.(plain(uri)));
		if (!file) return null;
		if (length + file.size > most) throw tooMuch('too large');
		return new Uint8Array(await file.read());
	};

	const lacking: string[] = [], offsets: number[] = [], buffers: Uint8Array[] = [];
	for (const [i, b] of (json.buffers ?? []).entries()) {
		const bytes = b.uri === undefined ? (i === 0 && binary) || new Uint8Array(0) : (fromDataUri(b.uri) ?? (await beside(b.uri)));
		if (!bytes) lacking.push(plain(b.uri!));
		offsets.push(add(bytes || new Uint8Array(0)));
		buffers.push(bytes || new Uint8Array(0));
	}
	if (lacking.length) throw new NeedsFiles(lacking);
	const views = (json.bufferViews ??= []);
	const lies = views.map((v) => buffers[v.buffer]?.subarray(v.byteOffset ?? 0, (v.byteOffset ?? 0) + v.byteLength));
	for (const v of views) {
		for (const part of [v, ...PACKED.map((x) => v.extensions?.[x])]) {
			if (part?.buffer === undefined) continue;
			part.byteOffset = (part.byteOffset ?? 0) + (offsets[part.buffer] ?? 0);
			part.buffer = 0;
		}
	}

	// Points that lie among others: the library takes one too many where the last ends with the file, and mixes up those that are put right
	// in another place. They get a place of their own.
	for (const a of json.accessors ?? []) {
		const v = views[a.bufferView!], from = lies[a.bufferView!], size = NUMBERS[a.type!] * BYTES[a.componentType!], step = v?.byteStride;
		if (!from || !step || step === size || !a.count || PACKED.some((x) => v.extensions?.[x])) continue;
		const at = a.byteOffset ?? 0;
		if (!a.sparse && (Math.floor(at / step) + a.count) * step <= from.byteLength) continue;
		if (at + (a.count - 1) * step + size > from.byteLength) throw new Error('points that are not there');
		const own = new Uint8Array(a.count * size);
		for (let i = 0; i < a.count; i++) own.set(from.subarray(at + i * step, at + i * step + size), i * size);
		a.bufferView = views.push({ buffer: 0, byteOffset: add(own), byteLength: own.byteLength }) - 1;
		a.byteOffset = 0;
	}

	const pictures = (json.images ?? []).map((x, i) => (x.uri === undefined || /^data:/i.test(x.uri) ? x.name || `#${i + 1}` : plain(x.uri)));
	const missing: string[] = [], gone = new Map<number, string>(), pixels = counter(limits.pixels);
	for (const [i, image] of (json.images ?? []).entries()) {
		const within = image.uri === undefined ? lies[image.bufferView!] : fromDataUri(image.uri);
		const bytes = within ?? (image.uri === undefined ? null : await beside(image.uri)), is = bytes && pictureOf(bytes);
		if (is) {
			pixels(is.width * is.height);
			image.mimeType = is.type;
			if (image.uri !== undefined) image.bufferView = views.push({ buffer: 0, byteOffset: add(bytes), byteLength: bytes.byteLength }) - 1;
		} else {
			gone.set(i, pictures[i]);
		}
		delete image.uri;
	}
	// Pictures packed for the graphics card (Basis), and AVIF, are not shown: the plain ones beside them, or none.
	const others = ['KHR_texture_basisu', 'EXT_texture_avif'];
	for (const list of ['extensionsUsed', 'extensionsRequired'] as const) json[list] = json[list]?.filter((x) => !others.includes(x));
	const blank = new Set<number>();
	for (const [i, texture] of (json.textures ?? []).entries()) {
		const other = others.filter((x) => texture.extensions?.[x]);
		for (const x of other) delete texture.extensions![x];
		const webp = texture.extensions?.EXT_texture_webp?.source;
		if (webp !== undefined && gone.has(webp) && texture.source !== undefined && !gone.has(texture.source)) delete texture.extensions!.EXT_texture_webp;
		const from = texture.extensions?.EXT_texture_webp?.source ?? texture.source;
		if (from === undefined && other.length) missing.push(other[0] === others[0] ? 'KTX2' : 'AVIF');
		if (from !== undefined && gone.has(from)) missing.push(gone.get(from)!);
		if (from === undefined || gone.has(from)) blank.add(i);
	}
	const without = (x: unknown) => {
		if (!x || typeof x !== 'object') return;
		for (const [key, value] of Object.entries(x)) {
			if (/texture$/i.test(key) && value && blank.has((value as { index: number }).index)) delete (x as Record<string, unknown>)[key];
			else without(value);
		}
	};
	without(json.materials);

	json.buffers = length ? [{ byteLength: length }] : [];
	return { glb: pack(json, parts, length), missing: [...new Set(missing)], pictures };
}

function pack(json: Gltf, parts: Uint8Array[], length: number): ArrayBuffer {
	const text = new TextEncoder().encode(JSON.stringify(json));
	const head = Math.ceil(text.byteLength / 4) * 4, whole = 12 + 8 + head + (length ? 8 + length : 0);
	const out = new Uint8Array(whole), at = new DataView(out.buffer);
	for (const [i, n] of [MAGIC, 2, whole, head, JSON_PART].entries()) at.setUint32(i * 4, n, true);
	out.fill(0x20, 20, 20 + head);
	out.set(text, 20);
	if (length) {
		at.setUint32(20 + head, length, true);
		at.setUint32(24 + head, BINARY_PART, true);
		let to = 28 + head;
		for (const p of parts) {
			out.set(p, to);
			to += Math.ceil(p.byteLength / 8) * 8;
		}
	}
	return out.buffer;
}
