import { expect, test } from '@playwright/test';
import { byDay } from '../src/lib/days.ts';

// A place's photos come in the map's order, not by date (K1101): grouped by day, each day once, or the page
// failed (each_key_duplicate) at a place with 185 photos.
const at = (y: number, m: number, d: number, h = 12) => new Date(y, m - 1, d, h).getTime();

test('photos in any order make one group a day, the newest first, each photo once', () => {
	const photos = [
		{ id: 'a', t: at(2025, 5, 1, 9) },
		{ id: 'b', t: at(2025, 6, 2) },
		{ id: 'c', t: at(2025, 5, 1, 18) }, // the first day again, after another
		{ id: 'b', t: at(2025, 6, 2) }, // the same photo twice
		{ id: 'd', t: at(2024, 1, 1) }
	];
	const days = byDay(photos, (p) => p.t);
	expect(days.map((d) => d.items.map((p) => p.id).join(''))).toEqual(['b', 'ca', 'd']);
	expect(new Set(days.map((d) => d.key)).size).toBe(days.length);
});

test('185 photos over a few days, shuffled: still one group a day', () => {
	const photos = Array.from({ length: 185 }, (_, i) => ({ id: `p${i}`, t: at(2025, 7, 1 + (i % 5), i % 24) }));
	for (let i = photos.length - 1; i > 0; i--) {
		const j = (i * 7919) % (i + 1);
		[photos[i], photos[j]] = [photos[j], photos[i]];
	}
	const days = byDay(photos, (p) => p.t);
	expect(days).toHaveLength(5);
	expect(days.reduce((n, d) => n + d.items.length, 0)).toBe(185);
	expect(new Set(days.map((d) => d.key)).size).toBe(5);
});

// Parts by offset shift while files come in (K1102): the next part repeats what the last ended with.
test('a part that repeats the last one adds only what is new, and says when nothing was', async () => {
	const { appendNew } = await import('../src/lib/pages.ts');
	const n = (id: string) => ({ id });
	const first = appendNew([], [n('a'), n('b'), n('b')]);
	expect(first.items.map((x) => x.id)).toEqual(['a', 'b']);
	const next = appendNew(first.items, [n('b'), n('c')]);
	expect(next.items.map((x) => x.id)).toEqual(['a', 'b', 'c']);
	expect(next.added).toBe(1);
	const none = appendNew(next.items, [n('a'), n('c')]);
	expect(none.added).toBe(0);
	expect(none.items).toBe(next.items);
});
