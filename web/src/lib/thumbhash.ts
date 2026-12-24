// Draws a ThumbHash (Evan Wallace's format, MIT; the server leaves out alpha): the colours and rough shape
// of a picture from about 20 bytes, at once, with nothing asked of the network. The same as the app's
// mobile/lib/ui/thumbhash.dart.

// How wide a picture is for its height, as the hash knows it, in sevenths: near enough to lay it out before
// the picture is there. 1 where there is no hash; a strip or a tower is cut to three to one, or a little under half.
export function thumbhashRatio(hash: string | undefined): number {
	if (!hash) return 1;
	let h: string;
	try {
		h = atob(hash);
	} catch {
		return 1;
	}
	if (h.length < 5) return 1;
	const h16 = h.charCodeAt(3) | (h.charCodeAt(4) << 8);
	const shorter = Math.max(1, h16 & 7);
	return Math.min(3, Math.max(0.42, h16 >> 15 ? 7 / shorter : shorter / 7));
}

export function decodeThumbhash(hash: Uint8Array): { width: number; height: number; rgb: Uint8ClampedArray<ArrayBuffer> } {
	const h24 = hash[0] | (hash[1] << 8) | (hash[2] << 16), h16 = hash[3] | (hash[4] << 8);
	const lDc = (h24 & 63) / 63, pDc = ((h24 >> 6) & 63) / 31.5 - 1, qDc = ((h24 >> 12) & 63) / 31.5 - 1;
	const lScale = ((h24 >> 18) & 31) / 31, pScale = ((h16 >> 3) & 63) / 63, qScale = ((h16 >> 9) & 63) / 63;
	const landscape = h16 >> 15 !== 0;
	const shorter = h16 & 7;
	const lx = Math.max(3, landscape ? 7 : shorter), ly = Math.max(3, landscape ? shorter : 7);
	let at = 0;
	const channel = (nx: number, ny: number, scale: number) => {
		const ac: number[] = [];
		for (let cy = 0; cy < ny; cy++) {
			for (let cx = cy > 0 ? 0 : 1; cx * ny < nx * (ny - cy); cx++) {
				const byte = 5 + (at >> 1);
				const v = byte < hash.length ? (hash[byte] >> ((at & 1) * 4)) & 15 : 0;
				at++;
				ac.push((v / 7.5 - 1) * scale);
			}
		}
		return ac;
	};
	const lAc = channel(lx, ly, lScale), pAc = channel(3, 3, pScale * 1.25), qAc = channel(3, 3, qScale * 1.25);
	const ratio = (landscape ? 7 : Math.max(1, shorter)) / (landscape ? Math.max(1, shorter) : 7);
	const w = landscape ? 32 : Math.max(1, Math.round(32 * ratio)), h = landscape ? Math.max(1, Math.round(32 / ratio)) : 32;
	const rgb = new Uint8ClampedArray(w * h * 4);
	const nx = Math.max(lx, 3), ny = Math.max(ly, 3);
	const cosX = Array.from({ length: w }, (_, x) => Array.from({ length: nx }, (_, cx) => Math.cos((Math.PI / w) * (x + 0.5) * cx)));
	const cosY = Array.from({ length: h }, (_, y) => Array.from({ length: ny }, (_, cy) => Math.cos((Math.PI / h) * (y + 0.5) * cy)));
	let i = 0;
	for (let y = 0; y < h; y++) {
		const fy = cosY[y];
		for (let x = 0; x < w; x++) {
			let l = lDc, p = pDc, q = qDc;
			const fx = cosX[x];
			let j = 0;
			for (let cy = 0; cy < ly; cy++) {
				const f2 = fy[cy] * 2;
				for (let cx = cy > 0 ? 0 : 1; cx * ly < lx * (ly - cy); cx++, j++) l += lAc[j] * fx[cx] * f2;
			}
			j = 0;
			for (let cy = 0; cy < 3; cy++) {
				const f2 = fy[cy] * 2;
				for (let cx = cy > 0 ? 0 : 1; cx < 3 - cy; cx++, j++) {
					p += pAc[j] * fx[cx] * f2;
					q += qAc[j] * fx[cx] * f2;
				}
			}
			const b = l - (2 / 3) * p, r = (3 * l - b + q) / 2, g = r - q;
			rgb[i++] = Math.round(Math.min(1, Math.max(0, r)) * 255);
			rgb[i++] = Math.round(Math.min(1, Math.max(0, g)) * 255);
			rgb[i++] = Math.round(Math.min(1, Math.max(0, b)) * 255);
			rgb[i++] = 255;
		}
	}
	return { width: w, height: h, rgb };
}

const drawn = new Map<string, string>();

/** The picture of a hash, as an address an <img> takes, kept for those in sight. Null with nothing to draw. */
export function thumbhashUrl(hash: string | undefined | null): string | null {
	if (!hash) return null;
	const had = drawn.get(hash);
	if (had) return had;
	try {
		const bytes = Uint8Array.from(atob(hash), (c) => c.charCodeAt(0));
		if (bytes.length < 6) return null;
		const { width, height, rgb } = decodeThumbhash(bytes);
		const canvas = document.createElement('canvas');
		canvas.width = width;
		canvas.height = height;
		canvas.getContext('2d')!.putImageData(new ImageData(rgb, width, height), 0, 0);
		const url = canvas.toDataURL();
		if (drawn.size >= 800) drawn.delete(drawn.keys().next().value!);
		drawn.set(hash, url);
		return url;
	} catch {
		return null;
	}
}
