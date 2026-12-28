// How much a zip holds once it is unpacked. A Word, Excel or PowerPoint file is one, anybody can have made it, and 1 MB of it can
// unpack to 1 GB in the visitor's browser. What a zip says of its own sizes is not taken for true: it is unpacked and counted, without
// keeping any of it, and no further than to the limit.

const MOST_PARTS = 10_000;

/** Whether [data] unpacks to more than [all] bytes, or its texts (.xml, .rels) to more than [texts]. What is no zip does not. */
export async function unpacksToMore(data: ArrayBuffer, all: number, texts = all): Promise<boolean> {
	const at = new DataView(data), end = theEnd(at);
	if (end < 0) return false;
	const parts = at.getUint16(end + 10, true), long = at.getUint32(end + 12, true), said = at.getUint32(end + 16, true);
	if (parts > MOST_PARTS || long === 0xffffffff || said === 0xffffffff) return true; // of the kind for more than 4 GB
	const shift = end - long - said; // something may stand before the zip
	let sum = 0, words = 0;
	for (let i = end - long, n = 0; n < parts; n++) {
		if (i < 0 || i + 46 > end || at.getUint32(i, true) !== 0x02014b50) return false; // broken: the reader says so
		const how = at.getUint16(i + 10, true), packed = at.getUint32(i + 20, true), name = at.getUint16(i + 28, true), head = at.getUint32(i + 42, true) + shift;
		const text = /\.(xml|rels)$/i.test(String.fromCharCode(...new Uint8Array(data, i + 46, Math.min(name, 1000, data.byteLength - i - 46))));
		i += 46 + name + at.getUint16(i + 30, true) + at.getUint16(i + 32, true);
		if (head < 0 || head + 30 > data.byteLength) return false;
		const from = head + 30 + at.getUint16(head + 26, true) + at.getUint16(head + 28, true);
		if (from > data.byteLength) return false;
		const bytes = new Uint8Array(data, from, Math.min(packed, data.byteLength - from));
		const room = Math.min(all - sum, text ? texts - words : Infinity);
		const is = how === 8 ? await inflated(bytes, room) : bytes.length;
		if (is > room) return true;
		sum += is;
		if (text) words += is;
	}
	return false;
}

function theEnd(at: DataView): number {
	for (let i = at.byteLength - 22; i >= Math.max(0, at.byteLength - 22 - 0xffff); i--) if (at.getUint32(i, true) === 0x06054b50) return i;
	return -1;
}

async function inflated(bytes: Uint8Array<ArrayBuffer>, room: number): Promise<number> {
	const reader = new Blob([bytes]).stream().pipeThrough(new DecompressionStream('deflate-raw')).getReader();
	let sum = 0;
	try {
		for (;;) {
			const { done, value } = await reader.read();
			if (done || (sum += value.byteLength) > room) return sum;
		}
	} catch {
		return sum; // broken from here on, for the reader as well
	} finally {
		reader.cancel().catch(() => {});
	}
}
