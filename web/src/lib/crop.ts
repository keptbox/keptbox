// The crop of a photo, in parts of the picture as it is shown: as in the app (edit_photo.dart).
export type Crop = { x: number; y: number; w: number; h: number };
export type Grip = { x: -1 | 0 | 1; y: -1 | 0 | 1 }; // a corner, a side, or the middle: the whole of it
export const whole: Crop = { x: 0, y: 0, w: 1, h: 1 };
export const isWhole = (c: Crop) => c.x === 0 && c.y === 0 && c.w === 1 && c.h === 1;

const between = (n: number, low: number, high: number) => Math.min(Math.max(n, low), high);

/** After its grip was dragged by [dx, dy]. With a ratio, width to height in parts, it keeps that. */
export function dragCrop(from: Crop, grip: Grip, dx: number, dy: number, least: { w: number; h: number }, ratio?: number | null): Crop {
	if (!grip.x && !grip.y) return { ...from, x: between(from.x + dx, 0, 1 - from.w), y: between(from.y + dy, 0, 1 - from.h) };
	// The room there is from the side, or the middle, that stays.
	const room = (g: number, low: number, long: number) => (g < 0 ? low + long : g > 0 ? 1 - low : 2 * Math.min(low + long / 2, 1 - low - long / 2));
	const mostW = room(grip.x, from.x, from.w), mostH = room(grip.y, from.y, from.h);
	let w = from.w + dx * grip.x, h = from.h + dy * grip.y;
	if (!ratio) {
		w = between(w, Math.min(least.w, mostW), mostW);
		h = between(h, Math.min(least.h, mostH), mostH);
	} else {
		const most = Math.min(mostW, mostH * ratio);
		w = !grip.y ? w : !grip.x ? h * ratio : Math.max(w, h * ratio);
		w = between(w, Math.min(Math.max(least.w, least.h * ratio), most), most);
		h = w / ratio;
	}
	const begin = (g: number, low: number, long: number, now: number) => (g < 0 ? low + long - now : g > 0 ? low : low + (long - now) / 2);
	return { x: begin(grip.x, from.x, from.w, w), y: begin(grip.y, from.y, from.h, h), w, h };
}

/** The largest crop of this ratio (in parts), in the middle. */
export function cropOf(ratio: number): Crop {
	const w = Math.min(1, ratio), h = w / ratio;
	return { x: (1 - w) / 2, y: (1 - h) / 2, w, h };
}

/** The same crop once the picture is turned a quarter to the right. */
export const turnCrop = (c: Crop): Crop => ({ x: 1 - c.y - c.h, y: c.x, w: c.h, h: c.w });
