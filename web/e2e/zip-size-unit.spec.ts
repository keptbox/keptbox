import { deflateRawSync } from 'node:zlib';
import { expect, test } from './test.ts';
import { unpacksToMore } from '../src/lib/zip-size.ts';

const MB = 1 << 20;
/** A zip by hand, so that it can lie. */
function zip(parts: { name: string; data: Buffer; is: number; says?: number; how?: number }[], before = Buffer.alloc(0)): ArrayBuffer {
	const out: Buffer[] = [before], list: Buffer[] = [];
	let at = 0;
	for (const p of parts) {
		const name = Buffer.from(p.name), head = Buffer.alloc(30), entry = Buffer.alloc(46);
		head.writeUInt32LE(0x04034b50, 0);
		head.writeUInt16LE(name.length, 26);
		entry.writeUInt32LE(0x02014b50, 0);
		entry.writeUInt16LE(p.how ?? 8, 10);
		entry.writeUInt32LE(p.data.length, 20);
		entry.writeUInt32LE(p.says ?? p.is, 24);
		entry.writeUInt16LE(name.length, 28);
		entry.writeUInt32LE(at, 42);
		out.push(head, name, p.data);
		list.push(entry, name);
		at += 30 + name.length + p.data.length;
	}
	const long = Buffer.concat(list), end = Buffer.alloc(22);
	end.writeUInt32LE(0x06054b50, 0);
	end.writeUInt16LE(parts.length, 10);
	end.writeUInt32LE(long.length, 12);
	end.writeUInt32LE(at, 16);
	const all = Buffer.concat([...out, long, end]);
	return all.buffer.slice(all.byteOffset, all.byteOffset + all.length) as ArrayBuffer;
}
const zeros = deflateRawSync(Buffer.alloc(60 * MB)), ten = deflateRawSync(Buffer.alloc(10 * MB, 'a'));

test('what a zip unpacks to is counted, whatever it says of itself', async () => {
	const big = { name: 'word/document.xml', data: zeros, is: 60 * MB }, small = { name: 'media/a.png', data: ten, is: 10 * MB };
	expect(zeros.length).toBeLessThan(MB / 8);
	expect(await unpacksToMore(zip([big]), 50 * MB)).toBe(true);
	expect(await unpacksToMore(zip([{ ...big, says: 100 }]), 50 * MB), 'one that lies').toBe(true);
	expect(await unpacksToMore(zip([big]), 61 * MB)).toBe(false);
	expect(await unpacksToMore(zip([small, small, small]), 29 * MB), 'all together').toBe(true);
	expect(await unpacksToMore(zip([small, small, small]), 31 * MB)).toBe(false);
	expect(await unpacksToMore(zip([small, big]), 100 * MB, 50 * MB), 'its texts').toBe(true);
	expect(await unpacksToMore(zip([small, { ...big, name: 'film.mp4' }]), 100 * MB, 50 * MB), 'pictures and films are no texts').toBe(false);
	expect(await unpacksToMore(zip([big], Buffer.from('something before it')), 50 * MB)).toBe(true);
	expect(await unpacksToMore(zip(Array(10_001).fill({ name: 'a', data: Buffer.from('a'), is: 1, how: 0 })), 50 * MB)).toBe(true);
});

test('what is no zip, or a broken one, is left to its reader', async () => {
	const whole = zip([{ name: 'a.xml', data: ten, is: 10 * MB }]);
	expect(await unpacksToMore(new ArrayBuffer(0), 1)).toBe(false);
	expect(await unpacksToMore(Buffer.from('an old .xls is no zip').buffer as ArrayBuffer, 1 << 30)).toBe(false);
	let seed = 5;
	for (let i = 0; i < 400; i++) {
		const bytes = new Uint8Array(whole.slice(0));
		for (let k = 0; k < 4; k++) {
			seed = (seed * 16807) % 2147483647;
			bytes[k % 2 ? bytes.length - 1 - (seed % 90) : seed % bytes.length] = seed >> 8;
		}
		expect(typeof (await unpacksToMore(bytes.buffer, 20 * MB))).toBe('boolean'); // ends, and throws nothing
	}
});
