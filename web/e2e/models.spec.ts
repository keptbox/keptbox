import { expect, test, type Locator, type Page } from './test.ts';
import { MeshoptEncoder } from 'meshoptimizer/encoder';
import { lookBeside, modelKind } from '../src/lib/model-files.ts';
import { wholeGltf, type Gltf } from '../src/lib/model-gltf.ts';
import { pictureOf, type Limits } from '../src/lib/model-limits.ts';
import { coloursOf, facesOf, joined } from '../src/lib/model-obj.ts';
import { signedIn } from './helpers.ts';

// 3D models drawn in the visitor's browser (ADR 0111; the owner, 2026-12-26): glb, gltf, obj and stl. Of a .blend only the small
// picture that Blender saved in it.
const account = { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' };

const corners = [-1, -1, -1, 1, -1, -1, 1, 1, -1, -1, 1, -1, -1, -1, 1, 1, -1, 1, 1, 1, 1, -1, 1, 1];
const faces = [0, 2, 1, 0, 3, 2, 4, 5, 6, 4, 6, 7, 0, 1, 5, 0, 5, 4, 3, 7, 6, 3, 6, 2, 0, 4, 7, 0, 7, 3, 1, 2, 6, 1, 6, 5];
const points = Buffer.from(new Float32Array(corners).buffer), sides = Buffer.from(new Uint16Array(faces).buffer);
const shape = Buffer.concat([points, sides]);
const dot = { // one pixel each
	blue: Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVR4nGNgYPgPAAEDAQAIicLsAAAAAElFTkSuQmCC', 'base64'),
	// Two, one above the other, to tell up from down.
	blueOverRed: Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAACCAIAAAAW4yFwAAAADklEQVR42mNgYPgPhAwACAAB/xVmfdUAAAAASUVORK5CYII=', 'base64'),
	redOverBlue: Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAACCAIAAAAW4yFwAAAADUlEQVR42mP4zwAC/wEIAAH/Bs6pJQAAAABJRU5ErkJggg==', 'base64')
};

/** The head of a picture of this size, with nothing behind it. */
const wide = (w: number, h: number) => {
	const b = Buffer.concat([dot.blue.subarray(0, 33), Buffer.alloc(20)]);
	b.writeUInt32BE(w, 16);
	b.writeUInt32BE(h, 20);
	return b;
};

const cube = (more: Partial<Gltf> & Record<string, unknown> = {}) => ({
	asset: { version: '2.0' }, scene: 0, scenes: [{ nodes: [0] }], nodes: [{ mesh: 0 }],
	meshes: [{ primitives: [{ attributes: { POSITION: 0 }, indices: 1, material: 0 }] }],
	materials: [{ pbrMetallicRoughness: { baseColorFactor: [1, 0, 0, 1], metallicFactor: 0 } }],
	accessors: [{ bufferView: 0, componentType: 5126, count: 8, type: 'VEC3', min: [-1, -1, -1], max: [1, 1, 1] }, { bufferView: 1, componentType: 5123, count: 36, type: 'SCALAR' }],
	bufferViews: [{ buffer: 0, byteOffset: 0, byteLength: 96 }, { buffer: 0, byteOffset: 96, byteLength: 72 }],
	buffers: [{ byteLength: 168 }] as { byteLength: number; uri?: string }[],
	...more
});
const textured = (uri: string) => ({
	materials: [{ pbrMetallicRoughness: { baseColorTexture: { index: 0 }, metallicFactor: 0 } }], textures: [{ source: 0 }], images: [{ uri }]
});

function glb(json: object, binary: Buffer = shape): Buffer {
	let text = Buffer.from(JSON.stringify(json));
	text = Buffer.concat([text, Buffer.alloc((4 - (text.length % 4)) % 4, ' ')]);
	const head = Buffer.alloc(20), next = Buffer.alloc(8);
	[0x46546c67, 2, 28 + text.length + binary.length, text.length, 0x4e4f534a].forEach((n, i) => head.writeUInt32LE(n, i * 4));
	next.writeUInt32LE(binary.length, 0);
	next.writeUInt32LE(0x004e4942, 4);
	return Buffer.concat([head, text, next, binary]);
}
const small: Limits = { bytes: 1e6, unpacked: 1e6, parts: 100, triangles: 1e6, pixels: 1e6, side: 1024 };
const ab = (b: Buffer) => new Uint8Array(b).buffer as ArrayBuffer;
const jsonOf = (b: ArrayBuffer): Gltf => JSON.parse(new TextDecoder().decode(new Uint8Array(b, 20, new DataView(b).getUint32(12, true))));

test.describe('made whole before it is drawn', () => {
	test('the files it names are put into it, and nothing in it leads anywhere any more', async () => {
		const asked: string[] = [];
		const find = async (path: string) => {
			asked.push(path);
			const b = { 'my shape.bin': points, 'skin.png': dot.blue }[path];
			return b ? { size: b.length, read: async () => ab(b) } : null;
		};
		const json = cube({
			...textured('skin.png'),
			buffers: [{ byteLength: 96, uri: 'my%20shape.bin' }, { byteLength: 72, uri: `data:application/octet-stream;base64,${sides.toString('base64')}` }],
			bufferViews: [{ buffer: 0, byteLength: 96 }, { buffer: 1, byteLength: 72 }]
		});
		const { glb: out, missing } = await wholeGltf(ab(Buffer.from(JSON.stringify(json))), find, small);
		const g = jsonOf(out);
		expect(asked).toEqual(['my shape.bin', 'skin.png']);
		expect(missing).toEqual([]);
		expect(JSON.stringify(g)).not.toContain('uri');
		expect(g.buffers).toHaveLength(1);
		const binary = Buffer.from(out).subarray(28 + new DataView(out).getUint32(12, true));
		const part = (i: number) => binary.subarray(g.bufferViews![i].byteOffset, g.bufferViews![i].byteOffset! + g.bufferViews![i].byteLength);
		expect(part(0).equals(points) && part(1).equals(sides) && part(g.images![0].bufferView!).equals(dot.blue)).toBe(true);
	});

	test('a picture that is not there is left out, shapes that are not there are named', async () => {
		const none = async () => null;
		const { glb: out, missing } = await wholeGltf(ab(glb(cube(textured('skins/wood.png')))), none, small);
		expect(missing).toEqual(['skins/wood.png']);
		expect(JSON.stringify(jsonOf(out).materials)).not.toContain('Texture');
		const packed = cube({ ...textured(''), images: [{ bufferView: 0, mimeType: 'image/ktx2' }], textures: [{ extensions: { KHR_texture_basisu: { source: 0 } } }], extensionsRequired: ['KHR_texture_basisu'] });
		const plain = await wholeGltf(ab(glb(packed)), none, small);
		expect(plain.missing).toEqual(['KTX2']);
		expect(jsonOf(plain.glb).extensionsRequired).toEqual([]);
		await expect(wholeGltf(ab(Buffer.from(JSON.stringify(cube({ buffers: [{ byteLength: 168, uri: 'a.bin' }] })))), none, small)).rejects.toMatchObject({ names: ['a.bin'] });
	});

	test('what would never end or fill the memory is not drawn', async () => {
		const read = (more: object, bytes = 1e6, binary = shape) => wholeGltf(ab(glb({ ...cube(), ...more }, binary)), undefined, { ...small, bytes });
		await expect(read({ nodes: [{ mesh: 0, children: [0] }] })).rejects.toThrow('in itself');
		await expect(read({ nodes: [{ children: [1] }, { children: [2] }, { children: [1] }] })).rejects.toThrow('two others');
		await expect(read({ accessors: [{ count: 3e9 }] })).rejects.toThrow('more than');
		await expect(read({ accessors: [{ count: 'x' }] })).rejects.toThrow('more than');
		await expect(read({}, 100)).rejects.toThrow('too large');
		// A few hundred bytes that ask for all the memory there is, or for a picture that never gets done.
		const many = (n: number, x: object) => Array.from({ length: n }, () => x), one = cube().accessors[0], prim = cube().meshes[0].primitives[0];
		for (const [what, more] of Object.entries({
			'shapes of nothing but zeros': { accessors: many(20, { componentType: 5126, type: 'MAT4', count: 1000 }) },
			'shapes read again and again from one place': { accessors: many(11_000, one) },
			'shapes that say they are packed': { bufferViews: [{ buffer: 0, byteLength: 96, extensions: { EXT_meshopt_compression: { buffer: 0, byteLength: 96, byteStride: 16, count: 1e6 } } }] },
			'a shape in too many places': { scenes: [{ nodes: many(101, 0).map((_, i) => i) }], nodes: many(101, { mesh: 0 }) },
			'a shape of many parts in many places': { nodes: many(11, { mesh: 0 }), meshes: [{ primitives: many(10, prim) }] },
			'bones for many': { nodes: many(11, { mesh: 0, skin: 0 }), skins: [{ joints: many(10, 0).map(() => 0) }] },
			'a kind that is none': { accessors: [{ ...one, type: 'VEC9' }] }
		})) await expect(read(more), what).rejects.toThrow('more than');
		const huge = Buffer.concat([shape, wide(30_000, 30_000)]), view = { buffer: 0, byteOffset: shape.length, byteLength: huge.length - shape.length };
		const skin = { ...textured('x'), images: [{ bufferView: 2, mimeType: 'image/png' }], bufferViews: [...cube().bufferViews, view], buffers: [{ byteLength: huge.length }] };
		await expect(read(skin, 1e6, huge)).rejects.toThrow('more than');
		await expect(read(textured(`data:image/png;base64,${wide(30_000, 30_000).toString('base64')}`))).rejects.toThrow('more than');
		await expect(wholeGltf(ab(Buffer.from('glTF')), undefined, small)).rejects.toThrow();
		await expect(wholeGltf(ab(glb(cube()).subarray(0, 60)), undefined, small)).rejects.toThrow();
	});

	test('a picture is known by what it is, not by what is said of it', async () => {
		const jpeg = Buffer.from('ffd8ffe000104a46494600010100000100010000ffc4000400ffffc2001108012c0190030122', 'hex');
		const webp = (kind: string, at: number, bytes: number[]) => Buffer.concat([Buffer.from('RIFF0000WEBP' + kind + '0000'), Buffer.alloc(40)]).fill(Buffer.from(bytes), at, at + bytes.length);
		for (const [bytes, want] of [
			[wide(400, 300), 'image/png 400x300'], [jpeg, 'image/jpeg 400x300'],
			[webp('VP8 ', 26, [0x90, 0x01, 0x2c, 0x01]), 'image/webp 400x300'], [webp('VP8X', 24, [0x8f, 1, 0, 0x2b, 1, 0]), 'image/webp 400x300'], [webp('VP8L', 21, [0x8f, 0xc1, 0x4a, 0]), 'image/webp 400x300'],
			[Buffer.concat([Buffer.from('GIF89a'), Buffer.from([0x90, 1, 0x2c, 1]), Buffer.alloc(30)]), 'image/gif 400x300'],
			[Buffer.from('<svg xmlns="http://www.w3.org/2000/svg" width="9" height="9"><image href="/api/v1/me"/></svg>'), ''], [Buffer.alloc(100), ''], [Buffer.from([0xff, 0xd8]), ''], [jpeg.subarray(0, 32), '']
		] as const) {
			const is = pictureOf(new Uint8Array(bytes));
			expect(is ? `${is.type} ${is.width}x${is.height}` : '').toBe(want);
		}
		// Said to be a drawing, or none at all: left out and named, wherever it lies.
		const svg = `data:image/svg+xml;base64,${Buffer.from('<svg xmlns="http://www.w3.org/2000/svg"></svg>'.padEnd(60)).toString('base64')}`;
		const of = async (image: object) => {
			const { glb: out, missing } = await wholeGltf(ab(glb({ ...cube(textured('x')), images: [image] })), undefined, small);
			return { missing, json: jsonOf(out) };
		};
		expect((await of({ uri: svg, name: 'drawing' })).missing).toEqual(['drawing']);
		expect((await of({ bufferView: 0, mimeType: 'image/svg+xml' })).missing).toEqual(['#1']);
		const right = await of({ uri: `data:text/html;base64,${dot.blue.toString('base64')}` });
		expect([right.missing, right.json.images![0].mimeType]).toEqual([[], 'image/png']);
	});

	test('correct files that few programs write are read as they are meant', async () => {
		const asked: string[] = [], skins: Record<string, Buffer> = { 'my skin.png': dot.blue, 'a#1.png': dot.blue };
		const find = async (name: string) => (asked.push(name), skins[name] ? { size: skins[name].length, read: async () => ab(skins[name]) } : null);
		const of = async (more: object, binary = shape) => {
			const { glb: out, missing } = await wholeGltf(ab(glb({ ...cube(), ...more }, binary)), find, small);
			return { json: jsonOf(out), missing, bytes: Buffer.from(out) };
		};
		// What stands behind a name for a web server is no part of it; a name written as it is, is.
		for (const uri of ['my%20skin.png?v=2', 'my%20skin.png#part', 'a%231.png', 'a#1.png']) expect((await of(textured(uri))).missing, uri).toEqual([]);
		expect((await of(textured(`data:image/png;base64,${encodeURIComponent(dot.blue.toString('base64')).replace('i', '%69')}`))).missing).toEqual([]);
		// The plain picture is taken where the smaller one beside it is not there.
		const both = await of({ ...textured('my skin.png'), images: [{ uri: 'my skin.png' }, { uri: 'my skin.webp' }], textures: [{ source: 0, extensions: { EXT_texture_webp: { source: 1 } } }] });
		expect([both.missing, both.json.textures![0].extensions?.EXT_texture_webp, JSON.stringify(both.json.materials)]).toEqual([[], undefined, expect.stringContaining('baseColorTexture')]);

		// Which scene, where it does not say: the first with a shape in it, or all there is.
		const nodes = [{ camera: 0 }, { children: [2] }, { mesh: 0 }];
		expect((await of({ scene: undefined, scenes: [{ nodes: [0] }, { nodes: [1] }], nodes })).json.scene).toBe(1);
		const none = (await of({ scene: undefined, scenes: undefined, nodes })).json;
		expect(none.scenes![none.scene!].nodes).toEqual([0, 1]);
		expect((await of({ scene: 0, scenes: [{ nodes: [0] }, { nodes: [1] }], nodes })).json.scene).toBe(0);

		// Points that lie among others: the last one ends where the file does, and some are put right in another place.
		const row = (p: number[], more: number[]) => Buffer.from(new Float32Array([...p, ...more]).buffer);
		const among = Buffer.concat([Buffer.alloc(4), row([0, 0, 0], [9]), row([1, 0, 0], [9]), row([0, 1, 0], [])]);
		const accessor = { bufferView: 0, componentType: 5126, count: 3, type: 'VEC3', min: [0, 0, 0], max: [1, 1, 0] };
		for (const sparse of [undefined, { count: 1, indices: { bufferView: 1, componentType: 5121 }, values: { bufferView: 1 } }]) {
			const { json, bytes } = await of({ meshes: [{ primitives: [{ attributes: { POSITION: 0 } }] }], accessors: [{ ...accessor, sparse }], bufferViews: [{ buffer: 0, byteOffset: 4, byteLength: 44, byteStride: 16 }, { buffer: 0, byteLength: 12 }], buffers: [{ byteLength: among.length }] }, among);
			const a = json.accessors![0], v = json.bufferViews![a.bufferView!], start = 28 + bytes.readUInt32LE(12) + (v.byteOffset ?? 0);
			expect([v.byteStride, a.byteOffset ?? 0, a.sparse?.count]).toEqual([undefined, 0, sparse?.count]);
			expect([...new Float32Array(ab(bytes.subarray(start, start + v.byteLength)))]).toEqual([0, 0, 0, 1, 0, 0, 0, 1, 0]);
		}
		await expect(of({ accessors: [{ ...accessor, count: 4 }], bufferViews: [{ buffer: 0, byteOffset: 4, byteLength: 44, byteStride: 16 }], buffers: [{ byteLength: among.length }] }, among)).rejects.toThrow();
	});

	test('the faces of an .obj: one with a notch is not filled, and a loose line does not hide the others', async () => {
		const u = ['0 0', '3 0', '3 3', '2 3', '2 1', '1 1', '1 3', '0 3'];
		const area = (text: string) => {
			const at = text.split('\n').filter((l) => l.startsWith('v ')).map((l) => l.split(' ').slice(1).map(Number)), sizes: number[] = [];
			for (const l of text.split('\n').filter((x) => x.startsWith('f '))) {
				const c = l.trim().split(/\s+/).slice(1).map((x) => at[parseInt(x) > 0 ? parseInt(x) - 1 : at.length + parseInt(x)]);
				for (let i = 2; i < c.length; i++) sizes.push(((c[i - 1][0] - c[0][0]) * (c[i][1] - c[0][1]) - (c[i][0] - c[0][0]) * (c[i - 1][1] - c[0][1])) / 2);
			}
			return sizes;
		};
		const v = u.map((p) => `v ${p} 0`).join('\n'), sum = (n: number[]) => n.reduce((a, b) => a + Math.abs(b), 0);
		for (const f of ['f 1 2 3 4 5 6 7 8', 'f 8 7 6 5 4 3 2 1', 'f -8 -7 -6 -5 -4 -3 -2 -1', 'f 1//1 2//1 3//1 4//1 5//1 6//1 7//1 8//1']) {
			expect(sum(area(`${v}\n${f}`)), 'filled, as it was').toBeGreaterThan(7);
			const cut = area(facesOf(`${v}\n${f}`));
			expect([sum(cut), new Set(cut.map(Math.sign))]).toEqual([7, new Set([f.startsWith('f 8') ? -1 : 1])]); // seen from the same side as before
		}
		expect(facesOf(`${v}\nf 1//5 2//6 3//7 4//8 5//1 6//2 7//3 8//4`)).toMatch(/f( [1-8]\/\/[1-8]){3}\n/); // each corner keeps its colour and light
		const plain = 'v 0 0 0\nv 1 0 0\nv 1 1 0\nv 0 1 0\nusemtl a\nf 1 2 3 4\n';
		expect(facesOf(plain)).toBe(plain);
		expect(facesOf(`${plain}l 1 2\n p 3\n`)).toBe(plain);
		expect(facesOf('v 0 0 0\nv 1 0 0\nl 1 2\n')).toContain('l 1 2'); // nothing but lines: they are what there is
		expect(facesOf('f 1 2 3 4 5\nf 9 9 9 9\nf x y z w\n')).toContain('f 1 2 3 4 5'); // corners that are not there: the library says so
		expect(joined('mtllib a\\\r\n b.mtl\r\nv 1 2 3\r\n')).toBe('mtllib a  b.mtl\nv 1 2 3\n');
	});

	test('the colours of an .obj: their files and pictures wherever programs put them', async () => {
		const red = 'newmtl red\nKd 1 0 0\n', pic = dot.blue;
		const colours = async (text: string, there: Record<string, string | Buffer>) => {
			const got = await coloursOf(text, async (name) => (there[name] === undefined ? null : { size: there[name].length, read: async () => ab(Buffer.from(there[name] as string)) }), small, 0);
			return { mtl: got.mtl, missing: got.missing, pictures: [...got.pictures.values()].map((p) => p.name) };
		};
		expect((await colours('mtllib red.mtl blue.mtl\n', { 'red.mtl': red, 'blue.mtl': 'newmtl blue\n' })).mtl).toMatch(/newmtl red[^]*newmtl blue/);
		expect((await colours('mtllib my colours.mtl\n', { 'my colours.mtl': red })).missing).toEqual([]);
		expect((await colours('mtllib gone.mtl red.mtl\n', { 'red.mtl': red })).missing).toEqual(['gone.mtl']);
		// Beside the colours, not beside the shapes; there where it is not.
		const map = (line: string) => `${red}${line}\n`;
		expect(await colours('mtllib sub/red.mtl\n', { 'sub/red.mtl': map('map_Kd skin.png'), 'sub/skin.png': pic, 'skin.png': pic })).toMatchObject({ missing: [], pictures: ['sub/skin.png'] });
		expect(await colours('mtllib sub/red.mtl\n', { 'sub/red.mtl': map('map_Kd C:\\work\\skin.png'), 'sub/skin.png': pic })).toMatchObject({ missing: [], pictures: ['sub/skin.png'] });
		expect(await colours('mtllib sub/red.mtl\n', { 'sub/red.mtl': map('map_Kd skin.png'), 'skin.png': pic })).toMatchObject({ missing: [], pictures: ['skin.png'] });
		// What stands before the name.
		for (const [line, want] of [
			['map_Kd -s 1 1 1 -o 0 0 0 my skin.png', 'map_Kd -s 1 1 1 -o 0 0 0 picture-0'], ['map_Kd -s 2 2 my skin.png', 'map_Kd -s 2 2 1 picture-0'], ['map_Kd -clamp on my skin.png', 'map_Kd picture-0'],
			['bump -bm 0.5 my skin.png', 'bump -bm 0.5 picture-0'], ['\tmap_Bump -mm 0 1 -blendu off -o 0.5 my skin.png', 'map_Bump -o 0.5 0 0 picture-0'], ['map_Kd -s 1e999 my skin.png', 'map_Kd picture-0']
		]) expect((await colours('mtllib a.mtl', { 'a.mtl': map(line), 'my skin.png': pic })).mtl, line).toContain(`${want}\n`);
		// One that is not there takes no other away, is said once, and one that is not shown is not asked for.
		const two = await colours('mtllib a.mtl', { 'a.mtl': map('map_Kd redskin.png\nnewmtl b\nmap_Kd skin.png\nmap_Ks shine.png\nnewmtl c\nmap_Kd skin.png\nmap_Ke redskin.png'), 'redskin.png': pic });
		expect([two.missing, two.pictures, two.mtl.match(/picture-0/g)?.length]).toEqual([['skin.png'], ['redskin.png'], 2]);
		await expect(colours('mtllib a.mtl', { 'a.mtl': map('map_Kd big.png'), 'big.png': wide(30_000, 30_000) })).rejects.toThrow('more than');
	});

	test('files are looked for below its own folder only, and by their name when the way is another computer\'s', async () => {
		const tree: Record<string, { id: string; name: string; kind: 'file' | 'dir'; size: number }[]> = {
			top: [{ id: 't', name: 'Textures', kind: 'dir', size: 0 }, { id: 'f', name: 'wood.png', kind: 'file', size: 1 }, { id: 'd', name: 'a.bin', kind: 'dir', size: 0 }],
			t: [{ id: 'w', name: 'wood.png', kind: 'file', size: 2 }, { id: 'm', name: 'metal.png', kind: 'file', size: 3 }]
		};
		const listed: string[] = [];
		const find = lookBeside('top', async (id) => (listed.push(id), tree[id] ?? []), async () => new ArrayBuffer(0));
		const size = async (path: string) => (await find(path))?.size ?? null;
		expect(await size('textures/wood.png')).toBe(2);
		expect(await size('./Textures\\metal.png')).toBe(3);
		expect(await size('C:\\Users\\me\\wood.png')).toBe(1);
		expect(await size('../../secret/wood.png')).toBe(1);
		for (const no of ['https://example.test/wood.png', 'data:image/png,x', 'metal.png', '../metal.png', 'a.bin', '', '/']) expect(await size(no), no).toBeNull();
		expect(listed).toEqual(['top', 't']); // each once
		// A Mac writes ü as two signs, others as one: the same name, unless both are there.
		const two = 'hu\u0308tte.png', one = 'h\u00fctte.png', at = (...names: string[]) => lookBeside('x', async () => names.map((name, i) => ({ id: name, name, kind: 'file' as const, size: i + 1 })), async () => new ArrayBuffer(0));
		expect([(await at(two)(one))?.size, (await at(one)(two))?.size, (await at(two, one)(one))?.size, (await at(one, two)(two))?.size]).toEqual([1, 1, 2, 2]);
		expect(['a.GLB', 'b.gltf', 'c.obj', 'd.stl', 'e.fbx', 'glb'].map(modelKind)).toEqual(['glb', 'gltf', 'obj', 'stl', null, null]);
	});
});

test.describe('in the browser', () => {
	test.describe.configure({ mode: 'serial' });
	let page: Page, root = '';
	const asked: string[] = [], refused: string[] = [];

	test.beforeAll(async ({ browser }) => {
		page = await browser.newPage();
		await page.request.post('/api/v1/setup', { data: account }); // refused once set up
		await signedIn(page.request, account);
		root = (await (await page.request.get('/api/v1/me')).json()).root_id;
		page.on('request', (r) => asked.push(r.url()));
		page.on('console', (m) => /Content.Security.Policy|Refused to/i.test(m.text()) && refused.push(m.text()));
	});
	test.afterAll(() => page.close());

	const folder = async (name: string, parent = root): Promise<string> => (await (await page.request.post(`/api/v1/nodes/${parent}/children`, { data: { name, kind: 'dir' } })).json()).id;
	async function put(parent: string, name: string, data: Buffer | string | object) {
		const body = Buffer.isBuffer(data) ? data : Buffer.from(typeof data === 'string' ? data : JSON.stringify(data)), b64 = (s: string) => Buffer.from(s).toString('base64');
		const made = await page.request.post('/api/v1/uploads', { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Length': String(body.length), 'Upload-Metadata': `filename ${b64(name)},parent_id ${b64(parent)}` } });
		const done = await page.request.patch(made.headers()['location'], { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Offset': '0', 'Content-Type': 'application/offset+octet-stream' }, data: body });
		expect(done.status()).toBe(204);
		return done.headers()['kept-node-id'];
	}
	const view = (p: Page = page) => p.locator('[data-model]');
	async function open(at: string, name: string, p: Page = page) {
		await p.goto(at);
		await p.getByRole('row').filter({ hasText: name }).getByText(name, { exact: true }).dblclick();
	}
	const drawn = (p: Page = page) => expect(view(p)).toHaveAttribute('data-model', 'shown', { timeout: 20_000 });

	/** The colour in the middle, and how much of the picture is of that kind: as it is on the screen. */
	async function look(p: Page = page, of: Locator = view(p)) {
		const png = (await of.screenshot()).toString('base64');
		return p.evaluate(async (b64) => {
			const image = new Image();
			image.src = `data:image/png;base64,${b64}`;
			await image.decode();
			const c = Object.assign(document.createElement('canvas'), { width: image.width, height: image.height }), g = c.getContext('2d')!;
			g.drawImage(image, 0, 0);
			const d = g.getImageData(0, 0, c.width, c.height).data, kind = (i: number) => (d[i] > 1.5 * d[i + 2] ? 'red' : d[i + 2] > 1.5 * d[i] ? 'blue' : 'grey');
			const middle = kind(4 * (Math.floor(c.height / 2) * c.width + Math.floor(c.width / 2)));
			let same = 0, left = 0;
			for (let i = 0; i < d.length; i += 4) if (kind(i) === middle) (same++, (left += (i / 4) % c.width));
			return { middle, much: same / (c.width * c.height), at: left / same / c.width };
		}, png);
	}

	test('a model is drawn, turned, looked at closely, and seen as at first again', async () => {
		const at = await folder('Models');
		await put(at, 'cube.glb', glb(cube()));
		await put(at, 'end.txt', 'the next file');
		await open(`/folder/${at}`, 'cube.glb');
		await drawn();
		await expect(view()).toContainText('12 triangles');
		const first = await look();
		expect(first.middle).toBe('red');
		expect(first.much).toBeGreaterThan(0.05);
		// The list behind it is read again, for its small picture or another file: the model stays as it is.
		await view().locator('canvas').evaluate((c) => (c.dataset.same = 'yes'));
		await put(at, 'meanwhile.txt', 'x');
		await expect(page.getByText('meanwhile.txt', { exact: true })).toBeAttached();
		await expect(view().locator('canvas')).toHaveAttribute('data-same', 'yes');
		await page.waitForTimeout(500);
		await expect(view()).toHaveAttribute('data-model', 'shown');
		expect((await look()).middle).toBe('red');
		await view().getByRole('button', { name: 'Zoom in' }).click();
		await expect.poll(async () => (await look()).much).toBeGreaterThan(first.much * 1.2);
		await view().getByRole('button', { name: 'Back to the first view' }).click();
		await expect.poll(async () => Math.abs((await look()).much - first.much)).toBeLessThan(0.002);
		// Moved aside with the right button: turning a cube shows little.
		const box = (await view().boundingBox())!, x = box.x + box.width / 2, y = box.y + box.height / 2;
		await page.mouse.move(x, y);
		await page.mouse.down({ button: 'right' });
		await page.mouse.move(x + 200, y, { steps: 5 });
		await page.mouse.up({ button: 'right' });
		await expect.poll(async () => (await look()).at).toBeGreaterThan(first.at + 0.05);
		await view().getByRole('button', { name: 'Back to the first view' }).click();
		// With the keys: Shift and an arrow turn it, an arrow alone goes to the next file as everywhere.
		const before = await view().screenshot();
		await view().locator('canvas').press('Shift+ArrowLeft');
		await expect.poll(async () => (await view().screenshot()).equals(before)).toBe(false);
		await expect(view()).toBeVisible();
		await view().locator('canvas').press('ArrowRight');
		await expect(page.getByRole('dialog').getByText('the next file')).toBeVisible();
		await page.keyboard.press('Escape');
		expect(refused).toEqual([]);
	});

	test('one whose files come later gets its small picture then', async () => {
		const at = await folder('Later'), json = cube({ buffers: [{ byteLength: shape.length, uri: 'later.bin' }] });
		const id = await put(at, 'waits.gltf', json), status = async () => (await page.request.get(`/api/v1/nodes/${id}/thumbnail`)).status();
		await page.goto(`/folder/${at}`);
		await expect.poll(() => asked.some((u) => u.includes(`/nodes/${id}/content`))).toBe(true);
		await page.waitForTimeout(1500);
		expect(await status()).toBe(415);
		await put(at, 'later.bin', shape);
		await page.goto('/');
		await page.goto(`/folder/${at}`);
		await expect.poll(status, { timeout: 15_000 }).toBe(200);
		// The same with its colours: a picture without them would be kept.
		const bare = await put(at, 'bare.gltf', cube({ ...textured('later.png'), buffers: [{ byteLength: shape.length, uri: 'later.bin' }] }));
		await page.goto(`/folder/${at}`);
		await expect.poll(() => asked.some((u) => u.includes(`/nodes/${bare}/content`))).toBe(true);
		await page.waitForTimeout(1500);
		expect((await page.request.get(`/api/v1/nodes/${bare}/thumbnail`)).status()).toBe(415);
		expect(await page.evaluate(() => localStorage.getItem('kept-no-thumbnail') ?? '')).not.toContain(bare);
	});

	test('its small picture is made by the browser once, for the lists', async ({ browser }) => {
		const at = await folder('Small picture');
		const id = await put(at, 'cube.glb', glb(cube())), content = `/api/v1/nodes/${id}/content`;
		// Not over mobile data: all of a model is fetched for it.
		const saving = await (await browser.newContext({ storageState: await page.context().storageState() })).newPage(), fetched: string[] = [];
		saving.on('request', (r) => fetched.push(r.url()));
		await saving.addInitScript(() => Object.defineProperty(navigator, 'connection', { value: { type: 'cellular' } }));
		await saving.goto(`/folder/${at}`);
		await expect(saving.getByRole('row').filter({ hasText: 'cube.glb' })).toBeVisible();
		await saving.waitForTimeout(1500);
		expect(fetched.some((u) => u.includes('/thumbnail'))).toBe(true);
		expect(fetched.filter((u) => u.includes(content))).toEqual([]);
		await saving.context().close();
		await page.goto(`/folder/${at}`);
		await expect.poll(async () => (await page.request.get(`/api/v1/nodes/${id}/thumbnail`)).status(), { timeout: 20_000 }).toBe(200);
		await expect(page.getByRole('row').filter({ hasText: 'cube.glb' }).locator('img:not(.hidden)')).toBeVisible();
	});

	test('a .gltf with its shapes and pictures in files beside it; without them it says which', async () => {
		const at = await folder('Apart'), skins = await folder('textures', at);
		await put(at, 'shape.bin', shape);
		await put(skins, 'skin.png', dot.blue);
		const uv = { ...cube({ ...textured('textures/skin.png'), buffers: [{ byteLength: 168, uri: 'shape.bin' }] }) };
		await put(at, 'whole.gltf', uv);
		await open(`/folder/${at}`, 'whole.gltf');
		await drawn();
		expect((await look()).middle).toBe('blue');
		await expect(view()).not.toContainText('Shown without');
		// The first row of a picture is the top one: here all of the shape is at 0, 0. Said again in another way, and one that breaks off.
		const up = { ...uv, images: [{ uri: 'textures/up.png' }, { uri: 'textures/half.png' }], textures: [{ source: 0, sampler: 0 }, { source: 0 }, { source: 1 }], samplers: [{ wrapS: 33071, wrapT: 33071 }] };
		await put(skins, 'up.png', dot.blueOverRed);
		await put(skins, 'half.png', wide(8, 8));
		await put(at, 'up.gltf', { ...up, materials: [{ ...up.materials[0], normalTexture: { index: 2 } }] });
		await open(`/folder/${at}`, 'up.gltf');
		await drawn();
		expect((await look()).middle).toBe('blue');
		await expect(view()).toContainText('Shown without some of its pictures: textures/half.png');
		await put(at, 'bare.gltf', cube({ ...textured('textures/lost.png'), buffers: [{ byteLength: 168, uri: 'shape.bin' }] }));
		await open(`/folder/${at}`, 'bare.gltf');
		await drawn();
		await expect(view()).toContainText('Shown without some of its pictures: textures/lost.png');
		await put(at, 'hollow.gltf', cube({ buffers: [{ byteLength: 168, uri: 'nowhere.bin' }] }));
		await open(`/folder/${at}`, 'hollow.gltf');
		await expect(view().getByRole('alert')).toHaveText('This model needs more files, which were not found beside it: nowhere.bin');
	});

	// A model is anyone's: a share link, a shared folder. What it names must not be asked for, on the web or here.
	test('a model leads nowhere: not to the web, nor to the server\'s own addresses', async () => {
		const at = await folder('Leads away');
		const to = ['https://example.test/spy.png', '//example.test/spy2.png', '/api/v1/me?spy3', '../../../api/v1/me?spy4', 'http://example.test/spy5.png'];
		await put(at, 'spy.gltf', cube({
			buffers: [{ byteLength: 168, uri: `data:application/octet-stream;base64,${shape.toString('base64')}` }],
			materials: [{ pbrMetallicRoughness: { baseColorFactor: [1, 0, 0, 1], metallicFactor: 0, baseColorTexture: { index: 0 } }, normalTexture: { index: 1 }, emissiveTexture: { index: 2 }, occlusionTexture: { index: 3 } }],
			textures: to.map((_, i) => ({ source: i })), images: to.map((uri) => ({ uri }))
		}));
		await put(at, 'spy.mtl', `newmtl a\nKd 1 0 0\n${to.map((u) => `map_Kd ${u}`).join('\n')}\n`);
		await put(at, 'spy.obj', `mtllib spy.mtl\nmtllib https://example.test/spy.mtl\nv 0 0 0\nv 1 0 0\nv 0 1 0\nusemtl a\nf 1 2 3\n`);
		asked.length = 0;
		for (const name of ['spy.gltf', 'spy.obj']) {
			await open(`/folder/${at}`, name);
			await drawn();
			await expect(view()).toContainText('Shown without some of its pictures');
		}
		expect(asked.filter((u) => /spy\d|example\.test/.test(u))).toEqual([]);
		expect(refused).toEqual([]);
	});

	test('.obj with its colours, .stl of both kinds; what only has the ending is not taken for one', async () => {
		const at = await folder('Others');
		const v = [], f = [];
		for (let i = 0; i < 24; i += 3) v.push(`v ${corners.slice(i, i + 3).join(' ')}`);
		for (let i = 0; i < 36; i += 3) f.push(`f ${faces.slice(i, i + 3).map((n) => `${n + 1}/1`).join(' ')}`);
		await put(at, 'skin.png', dot.redOverBlue); // here one counts from the bottom
		await put(at, 'cube.mtl', 'newmtl a\nKd 1 1 1\nmap_Kd skin.png\n');
		await put(at, 'cube.obj', `mtllib cube.mtl\n${v.join('\n')}\nvt 0.5 0.25\nusemtl a\n${f.join('\n')}\n`);
		const triangle = (i: number) => faces.slice(i, i + 3).map((n) => corners.slice(n * 3, n * 3 + 3));
		let text = 'solid cube\n';
		const binary = Buffer.alloc(84 + 12 * 50);
		binary.writeUInt32LE(12, 80);
		for (let i = 0; i < 36; i += 3) {
			text += `facet normal 0 0 0\nouter loop\n${triangle(i).map((p) => `vertex ${p.join(' ')}`).join('\n')}\nendloop\nendfacet\n`;
			triangle(i).flat().forEach((n, j) => binary.writeFloatLE(n, 84 + (i / 3) * 50 + 12 + j * 4));
		}
		await put(at, 'words.stl', `${text}endsolid cube\n`);
		await put(at, 'numbers.stl', binary);
		await put(at, 'compiled.obj', Buffer.concat([Buffer.from([0x64, 0x86, 3, 0, 0, 0, 0, 0]), Buffer.alloc(200)]));
		await put(at, 'broken.glb', Buffer.from('glTF nothing of the kind'));
		for (const name of ['cube.obj', 'words.stl', 'numbers.stl']) {
			await open(`/folder/${at}`, name);
			await drawn();
			await expect(view()).toContainText('12 triangles');
			if (name === 'cube.obj') expect((await look()).middle).toBe('blue');
		}
		for (const name of ['compiled.obj', 'broken.glb']) {
			await open(`/folder/${at}`, name);
			await expect(view().getByRole('alert')).toHaveText('This file could not be read here. Download it to open it.');
		}
	});

	test('packed models are unpacked, with the page\'s rules as strict as they were', async () => {
		const at = await folder('Packed');
		const draco = Buffer.from('RFJBQ08CAgEBAAAACAwACwAAA19LFQEBEAH/AAABAAkDAAACAQEBAAMDASABIAMAUEOOCBQKCAAAAAD/BwAAAACAvwAAgL8AAIC/AAAAQAs=', 'base64');
		const only = (x: string) => ({ extensionsUsed: [x], extensionsRequired: [x] });
		const c = cube();
		await put(at, 'draco.glb', glb({
			...c, ...only('KHR_draco_mesh_compression'), buffers: [{ byteLength: draco.length }], bufferViews: [{ buffer: 0, byteLength: draco.length }],
			accessors: c.accessors.map(({ bufferView: _, ...a }) => a),
			meshes: [{ primitives: [{ attributes: { POSITION: 0 }, indices: 1, material: 0, extensions: { KHR_draco_mesh_compression: { bufferView: 0, attributes: { POSITION: 0 } } } }] }]
		}, draco));
		await MeshoptEncoder.ready;
		const a = Buffer.from(MeshoptEncoder.encodeGltfBuffer(new Uint8Array(points), 8, 12, 'ATTRIBUTES')), b = Buffer.from(MeshoptEncoder.encodeGltfBuffer(new Uint8Array(sides), 36, 2, 'TRIANGLES'));
		const pad = Buffer.alloc((4 - (a.length % 4)) % 4), both = Buffer.concat([a, pad, b]);
		await put(at, 'meshopt.glb', glb({
			...c, ...only('EXT_meshopt_compression'), buffers: [{ byteLength: both.length }, { byteLength: 168, extensions: { EXT_meshopt_compression: { fallback: true } } }],
			bufferViews: [
				{ buffer: 1, byteOffset: 0, byteLength: 96, byteStride: 12, extensions: { EXT_meshopt_compression: { buffer: 0, byteOffset: 0, byteLength: a.length, byteStride: 12, count: 8, mode: 'ATTRIBUTES' } } },
				{ buffer: 1, byteOffset: 96, byteLength: 72, extensions: { EXT_meshopt_compression: { buffer: 0, byteOffset: a.length + pad.length, byteLength: b.length, byteStride: 2, count: 36, mode: 'TRIANGLES' } } }
			]
		}, both));
		for (const name of ['draco.glb', 'meshopt.glb']) {
			await open(`/folder/${at}`, name);
			await drawn();
			await expect(view()).toContainText('12 triangles');
			expect((await look()).middle, name).toBe('red');
		}
		expect(refused).toEqual([]);
	});

	test('one that moves can be stopped, and another of its movements chosen', async () => {
		const at = await folder('Moving');
		const times = Buffer.from(new Float32Array([0, 1]).buffer), ways = Buffer.from(new Float32Array([0, 0, 0, 3, 0, 0]).buffer);
		const c = cube();
		const move = (name: string) => ({ name, channels: [{ sampler: 0, target: { node: 0, path: 'translation' } }], samplers: [{ input: 2, output: 3 }] });
		await put(at, 'moving.glb', glb({
			...c, buffers: [{ byteLength: 200 }], bufferViews: [...c.bufferViews, { buffer: 0, byteOffset: 168, byteLength: 8 }, { buffer: 0, byteOffset: 176, byteLength: 24 }],
			accessors: [...c.accessors, { bufferView: 2, componentType: 5126, count: 2, type: 'SCALAR', min: [0], max: [1] }, { bufferView: 3, componentType: 5126, count: 2, type: 'VEC3' }],
			animations: [move('Walk'), move('Run')]
		}, Buffer.concat([shape, times, ways])));
		await open(`/folder/${at}`, 'moving.glb');
		await drawn();
		const moves = async () => {
			const one = await view().screenshot();
			await page.waitForTimeout(250);
			return !(await view().screenshot()).equals(one);
		};
		await expect.poll(moves, { timeout: 20_000 }).toBe(true);
		await view().getByRole('button', { name: 'Stop' }).click();
		await expect.poll(moves, { timeout: 20_000 }).toBe(false);
		await view().getByRole('combobox', { name: 'Animation' }).selectOption('Run');
		await expect(view().getByRole('button', { name: 'Stop' })).toBeVisible();
		await expect.poll(moves, { timeout: 20_000 }).toBe(true);
	});

	test('of a .blend the small picture is shown that Blender saved in it', async () => {
		const at = await folder('Blender');
		const block = (code: string, body: Buffer) => {
			const head = Buffer.alloc(24);
			head.write(code);
			head.writeInt32LE(body.length, 4);
			return Buffer.concat([head, body]);
		};
		const size = Buffer.alloc(8);
		size.writeInt32LE(8, 0);
		size.writeInt32LE(8, 4);
		const pixels = Buffer.concat(Array.from({ length: 64 }, () => Buffer.from([20, 20, 250, 255])));
		const start = [Buffer.from('BLENDER-v405'), block('REND', Buffer.alloc(72))];
		await put(at, 'scene.blend', Buffer.concat([...start, block('TEST', Buffer.concat([size, pixels])), block('GLOB', Buffer.alloc(100))]));
		await put(at, 'plain.blend', Buffer.concat([...start, block('GLOB', Buffer.alloc(100))]));
		await open(`/folder/${at}`, 'scene.blend');
		const picture = page.getByRole('dialog').getByRole('img', { name: 'scene.blend' });
		await expect(picture).toBeVisible();
		expect((await look(page, picture)).middle).toBe('blue');
		await expect(page.getByRole('dialog')).toContainText('the small picture that Blender saved in the file');
		await open(`/folder/${at}`, 'plain.blend');
		await expect(page.getByRole('dialog')).toContainText('There is no small picture in this file.');
	});

	test('through a share link too; where downloads are counted a model takes one, not one for each of its files', async ({ browser }) => {
		const at = await folder('Shared model');
		await put(at, 'shape.bin', shape);
		await put(at, 'one.gltf', cube({ buffers: [{ byteLength: 168, uri: 'shape.bin' }] }));
		await put(at, 'two.glb', glb(cube(textured('skin.png'))));
		await put(at, 'skin.png', dot.blue);
		const link = async (more: object) => (await (await page.request.post(`/api/v1/nodes/${at}/links`, { data: { allow_download: true, ...more } })).json()).token as string;
		const visitor = await (await browser.newContext()).newPage();
		await open(`/s/${await link({})}`, 'one.gltf', visitor);
		await drawn(visitor);
		expect((await look(visitor)).middle).toBe('red');
		const counted = await link({ max_downloads: 3 });
		await open(`/s/${counted}`, 'two.glb', visitor);
		await drawn(visitor);
		await expect(view(visitor)).toContainText('Shown without some of its pictures: skin.png');
		expect((await (await visitor.request.get(`/api/v1/public/${counted}`)).json()).downloads_left).toBe(2);
		await visitor.context().close();
	});

	test('in the vault, where the browser opens the files: beside it too', async ({ browser }) => {
		test.setTimeout(90_000);
		const mia = { username: 'mia3d', email: 'mia3d@example.com', password: 'another horse battery' };
		expect((await page.request.post('/api/v1/admin/users', { data: { ...mia, display_name: 'Mia', is_admin: false } })).ok()).toBe(true);
		const own = await (await browser.newContext()).newPage();
		await signedIn(own.request, mia);
		await own.goto('/vault');
		await own.getByLabel('Vault password', { exact: true }).fill('a long model vault password');
		await own.getByLabel('Repeat the vault password').fill('a long model vault password');
		await own.getByRole('checkbox', { name: /I understand/ }).check();
		await own.getByRole('button', { name: 'Create the vault' }).click();
		await expect(own.getByTestId('recovery-key')).toBeVisible({ timeout: 60_000 });
		await own.getByRole('checkbox', { name: /I have saved it/ }).check();
		await own.getByRole('button', { name: 'Continue' }).click();
		await own.getByLabel('Add to the vault').setInputFiles([
			{ name: 'shape.bin', mimeType: 'application/octet-stream', buffer: shape },
			{ name: 'cube.gltf', mimeType: 'model/gltf+json', buffer: Buffer.from(JSON.stringify(cube({ buffers: [{ byteLength: 168, uri: 'shape.bin' }] }))) }
		]);
		const row = (name: string) => own.getByRole('row').filter({ hasText: name });
		await expect(row('cube.gltf')).toBeVisible({ timeout: 30_000 });
		await expect(row('shape.bin')).toBeVisible({ timeout: 30_000 });
		await expect(row('cube.gltf').locator('img')).toHaveAttribute('src', /^blob:/, { timeout: 30_000 });
		await row('cube.gltf').click();
		await drawn(own);
		expect((await look(own)).middle).toBe('red');
		await own.context().close();
	});
});
