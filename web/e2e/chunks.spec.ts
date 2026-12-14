import { expect, test } from '@playwright/test';
import { CHUNK, FIRST_CHUNK, MIN_CHUNK, nextChunk } from '../src/lib/chunks.ts';

// Upload parts fitted to the connection, so the bar moves on a slow one too (K1107).
test('parts grow on a fast connection, to 32 MB at most, a doubling at a time', () => {
	let size = FIRST_CHUNK;
	const seen = [size];
	for (let i = 0; i < 10; i++) seen.push((size = nextChunk(size, 100)));
	expect(seen.slice(0, 4)).toEqual([4, 8, 16, 32].map((m) => m * 1024 * 1024));
	expect(Math.max(...seen)).toBe(CHUNK);
});

test('parts shrink on a slow one, to about two seconds each, 1 MB at least', () => {
	expect(nextChunk(FIRST_CHUNK, 8000)).toBe(1024 * 1024); // 0.5 MB/s: 1 MB in two seconds
	expect(nextChunk(FIRST_CHUNK, 4000)).toBe(2 * 1024 * 1024);
	expect(nextChunk(FIRST_CHUNK, 60_000)).toBe(MIN_CHUNK);
	expect(nextChunk(MIN_CHUNK, 0)).toBe(2 * MIN_CHUNK); // nothing measured: no more than double
	for (const ms of [1, 333, 1999, 2001, 7777]) expect(nextChunk(3 * 1024 * 1024, ms) % (256 * 1024)).toBe(0);
});
