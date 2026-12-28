// How much a model may take of the browser that draws it (ADR 0111). A file of a few hundred bytes can ask for all the memory there
// is, anybody can have made it, and the small pictures in a list are drawn without anybody opening one.

export type Limits = {
	bytes: number; // of the file, with all the files it names
	unpacked: number; // bytes of its shapes, once unpacked
	parts: number; // things drawn one by one, and what holds them together
	triangles: number; // drawn at once: a shape that stands in many places counts in each
	notches: number; // of its faces with a notch: their corners, squared, all together
	pixels: number; // of its pictures together
	side: number; // of one of them: larger ones are made smaller as they are unpacked
};

/** To look at: somebody opened it. */
export const TO_LOOK: Limits = { bytes: 128 << 20, unpacked: 768 << 20, parts: 200_000, triangles: 50e6, notches: 1e8, pixels: 400e6, side: 8192 };
/** For the small picture in a list, made without being asked: all of it is fetched for that. */
export const FOR_A_LIST: Limits = { bytes: 12 << 20, unpacked: 64 << 20, parts: 3_000, triangles: 2e6, notches: 2e7, pixels: 70e6, side: 1024 };

export class TooMuch extends Error {}
export const tooMuch = (why = 'more than can be drawn') => new TooMuch(why);

/** The kind and size of a picture by what its file begins with, whatever is said of it. Null: none that is shown on a model. */
export function pictureOf(bytes: Uint8Array): { type: string; width: number; height: number } | null {
	const at = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength), n = bytes.byteLength;
	const said = (from: number, text: string) => n >= from + text.length && [...text].every((c, i) => bytes[from + i] === c.charCodeAt(0));
	const is = (type: string, w: number, h: number) => ({ type: `image/${type}`, width: Math.abs(w), height: Math.abs(h) });
	if (n < 30) return null;
	if (said(1, 'PNG\r\n') && said(12, 'IHDR')) return is('png', at.getUint32(16), at.getUint32(20));
	if (said(0, 'GIF8')) return is('gif', at.getUint16(6, true), at.getUint16(8, true));
	if (said(0, 'BM')) return is('bmp', at.getInt32(18, true), at.getInt32(22, true));
	if (said(0, 'RIFF') && said(8, 'WEBP')) {
		if (said(12, 'VP8X')) return is('webp', (at.getUint32(24, true) & 0xffffff) + 1, (at.getUint32(26, true) >>> 8) + 1);
		if (said(12, 'VP8L')) return is('webp', (at.getUint32(21, true) & 0x3fff) + 1, ((at.getUint32(21, true) >>> 14) & 0x3fff) + 1);
		return said(12, 'VP8 ') ? is('webp', at.getUint16(26, true) & 0x3fff, at.getUint16(28, true) & 0x3fff) : null;
	}
	if (bytes[0] !== 0xff || bytes[1] !== 0xd8) return null;
	for (let i = 2; i + 9 <= n; ) {
		if (bytes[i] !== 0xff) return null;
		const kind = bytes[i + 1];
		if (kind === 0xff) i++; // filling
		else if (kind === 0x01 || (kind >= 0xd0 && kind <= 0xd8)) i += 2;
		else if (kind >= 0xc0 && kind <= 0xcf && ![0xc4, 0xc8, 0xcc].includes(kind)) return is('jpeg', at.getUint16(i + 7), at.getUint16(i + 5));
		else if (kind === 0xda || kind === 0xd9) return null;
		else i += 2 + at.getUint16(i + 2);
	}
	return null;
}

/** Counts up to a limit; past it nothing is drawn. */
export function counter(most: number) {
	let sum = 0;
	return (n: number) => {
		if (!(n >= 0) || (sum += n) > most) throw tooMuch();
	};
}
