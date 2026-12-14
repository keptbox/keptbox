// How big each part of an upload is (K1107).

export const CHUNK = 32 * 1024 * 1024; // at most: below common proxy body limits (e.g. Cloudflare's 100 MB)
export const FIRST_CHUNK = 4 * 1024 * 1024;
export const MIN_CHUNK = 1024 * 1024;
const PART_MS = 2000;

/** The next part's size after one of [size] bytes took [ms]: about two seconds each, from 1 to 32 MB, at most
 *  twice the last. Behind a proxy that takes a whole part before passing it on, 32 MB parts made the bar
 *  jump and then stand still while each went. */
export function nextChunk(size: number, ms: number): number {
	const fitted = Math.round((size * PART_MS) / Math.max(ms, 50) / (256 * 1024)) * 256 * 1024;
	return Math.min(CHUNK, Math.max(MIN_CHUNK, Math.min(fitted, size * 2)));
}
