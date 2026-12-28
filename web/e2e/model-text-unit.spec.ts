import { expect, test } from './test.ts';
import { STLLoader } from 'three/examples/jsm/loaders/STLLoader.js';
import { coloursOf, facesOf, PARTS } from '../src/lib/model-obj.ts';
import { FOR_A_LIST } from '../src/lib/model-limits.ts';
import { stlIsText, textStl } from '../src/lib/model-stl.ts';

// A model can come from anyone, and its small picture in a list is drawn without anybody opening it: a slow one held the page up for minutes.
const bytes = (s: string) => new TextEncoder().encode(s).buffer as ArrayBuffer;
async function quick(what: string, read: () => unknown) {
	const from = performance.now();
	await read();
	expect(performance.now() - from, what).toBeLessThan(2500);
}

test('an .stl as text: the same as the library reads, and what is cut off or no triangle is left out', () => {
	const facet = (n: string, a: string, b: string, c: string) => `  facet normal ${n}\n    outer loop\n      vertex ${a}\n      vertex ${b}\n      vertex ${c}\n    endloop\n  endfacet\n`;
	const one = facet('0 0 1', '0 0 0', '1.5e1 0 0', '0 -.5 0'), two = facet('0 1 0', '0 0 0', '1 0 0', '0 0 1E-2');
	const text = `solid a facet of it\n${one}${two}endsolid a\nsolid b\r\n${one.replaceAll('\n', '\r\n')}endsolid b\n`;
	const mine = textStl(text), theirs = new STLLoader().parse(bytes(text));
	for (const of of ['position', 'normal']) expect([...mine.attributes[of].array]).toEqual([...theirs.attributes[of].array]);
	expect(mine.attributes.position.count).toBe(9);
	expect(textStl(`solid a\n${one}${two.slice(0, 60)}`).attributes.position.count, 'a file that was cut off').toBe(3);
	expect(textStl(`solid\n${facet('0 0 1', 'x 0 0', '1 0 0', '0 1 0')}${facet('0 0 1', '0 0', '1 0 0', '0 1 0').replace(/vertex 0 0\n/, '')}${one}endsolid`).attributes.position.count).toBe(3);
	expect(stlIsText(bytes(text))).toBe(true);
	expect(stlIsText(bytes('\uFEFFsolid x'))).toBe(true);
	expect(stlIsText(bytes(''))).toBe(false);
	const binary = new Uint8Array(84 + 50); // may begin with "solid" as well
	binary.set(new TextEncoder().encode('solid made by a program'));
	binary[80] = 1;
	expect(stlIsText(binary.buffer)).toBe(false);
});

test('an .stl made to be slow is read quickly', async () => {
	const n = 2_000_000;
	for (const s of ['solid ', 'solid facet ', 'solid facet normal ', 'facetendfacet', 'facet vertex 1 1 endfacet']) await quick(s, () => textStl(`solid ${s.repeat(n / s.length)}`));
	await quick('spaces', () => textStl(`solid facet vertex ${' '.repeat(n)} 1 1 endfacet`));
	await quick('one long number', () => textStl(`solid facet vertex ${'1'.repeat(n)} 1 1 endfacet`));
});

test('an .obj made to be slow is read quickly', async () => {
	const n = 1_000_000, none = async () => null;
	const read = async (text: string) => {
		for (const _ of text.matchAll(PARTS));
		facesOf(text, FOR_A_LIST.notches);
		await coloursOf(text, none, FOR_A_LIST, 0).catch(() => {});
	};
	for (const s of ['\n', ' ', '\t\n', '\u2028', ' \n o', 'mtllib ']) await quick(JSON.stringify(s), () => read(s.repeat(n / s.length)));
	await quick('a library with a long name', () => read(`mtllib a${' '.repeat(n)}b`));
	const mtl = `newmtl a\nbump ${' '.repeat(n)}x\u2028y`;
	await quick('spaces in the colours', () => coloursOf('mtllib a.mtl', async () => ({ size: mtl.length, read: async () => bytes(mtl) }) as never, FOR_A_LIST, 0));
	// Faces whose corners stand anywhere: to cut one takes the square of them.
	let seed = 1;
	const any = () => (seed = (seed * 16807) % 2147483647) / 2147483647, corners = 3000;
	const points = Array.from({ length: corners }, () => `v ${any()} ${any()} 0\n`).join(''), face = `f ${Array.from({ length: corners }, (_, i) => i + 1).join(' ')}\n`;
	await quick('faces that cross themselves', () => read(points + face.repeat(200)));
});

test('an .obj says what it is made of as before', async () => {
	const text = ' \n  o a\n\tg b\nusemtl red\n\n  f 1 2 3\n mtllib two words.mtl \nmtllib  b.mtl\nogre\n';
	expect([...text.matchAll(PARTS)]).toHaveLength(3);
	const asked: string[] = [];
	await coloursOf(text, async (name) => (asked.push(name), null), FOR_A_LIST, 0);
	expect(asked).toEqual(['two words.mtl', 'two', 'words.mtl', 'b.mtl']);
	const notch = 'v 0 0 0\nv 2 0 0\nv 1 1 0\nv 1 3 0\n v 0 0 1\nl 1 2\nf 1 2 3 4\n';
	expect(facesOf(notch).match(/^f /gm)).toHaveLength(2);
	expect(facesOf(notch)).not.toContain('l 1');
	expect(facesOf(notch, 10), 'no room: as it is').toContain('f 1 2 3 4');
});
