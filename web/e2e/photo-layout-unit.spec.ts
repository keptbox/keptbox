import { expect, test } from '@playwright/test';
import { inSight, itemAt, layOut, placeOf, rowsOf } from '../src/lib/photo-layout.ts';

// Where the photos stand, worked out before they are drawn: what the date rail and the drawing both count on.
const s = { width: 1000, row: 200, gap: 2, between: 12, head: 40 };

test('a row is stretched to the edge, the last keeps the height chosen', () => {
	const { rows, width } = rowsOf(() => 1, 0, 11, s);
	expect(rows.map((r) => [r.from, r.to])).toEqual([[0, 4], [4, 8], [8, 11]]);
	expect(4 * rows[0].height + 3 * 2).toBeCloseTo(1000, 6);
	expect(rows[0].height).toBeGreaterThan(200);
	expect(rows[1].y).toBeCloseTo(rows[0].height + 2, 6);
	expect(rows[2].height).toBe(200);
	expect(width).toBe(1000);
});

test('one picture wider than the page is made to fit', () => {
	expect(rowsOf(() => 3, 0, 1, { ...s, width: 300 }).rows[0].height).toBe(100);
});

test('days with few photos stand side by side, a name keeps its room, and nothing overlaps', () => {
	const counts = [1, 2, 30, 1, 1, 1, 1];
	let start = 0;
	const groups = counts.map((count) => ({ start: (start += count) - count, count, label: 260 }));
	const { boxes, height } = layOut(groups, () => 1, s);
	expect([boxes[0].y, boxes[1].y]).toEqual([0, 0]);
	expect([boxes[0].width, boxes[1].width]).toEqual([260, 402]);
	expect(boxes[1].x).toBe(272);
	expect(boxes[2].x).toBe(0); // a full one has its own line
	expect(boxes[2].y).toBe(240);
	expect(boxes[3].y).toBeCloseTo(boxes[2].y + boxes[2].height, 6);
	expect(boxes.slice(3).map((b) => b.y === boxes[3].y)).toEqual([true, true, true, false]);
	expect(height).toBeCloseTo(boxes[6].y + 240, 6);
	for (const a of boxes) for (const b of boxes) {
		if (a === b) continue;
		expect(a.x + a.width <= b.x || b.x + b.width <= a.x || a.y + a.height <= b.y + 1e-6 || b.y + b.height <= a.y + 1e-6).toBe(true);
	}
});

test('what is in sight is found, the tall one of a line too, and a picture\'s place both ways', () => {
	const groups = [{ start: 0, count: 4000, label: 100 }, { start: 4000, count: 1, label: 100 }, { start: 4001, count: 2, label: 100 }];
	const { boxes, height } = layOut(groups, (i) => (i % 3 ? 1 : 1.7), s);
	const half = height / 2;
	expect(inSight(boxes, half, half + 800).map((b) => b.group)).toEqual([0]);
	expect(inSight(boxes, height - 100, height).map((b) => b.group)).toEqual([1, 2]);
	for (const i of [0, 7, 1999, 3999, 4000, 4002]) {
		const at = placeOf(boxes, i, s.head)!;
		const first = itemAt(boxes, at.y + 1, s.head);
		expect(first).toBeLessThanOrEqual(i);
		expect(placeOf(boxes, first, s.head)!.y).toBe(at.y);
	}
	expect(placeOf(boxes, 9999, s.head)).toBeNull();
});

test('a hundred thousand are laid out in a moment', () => {
	const groups = Array.from({ length: 5000 }, (_, g) => ({ start: g * 20, count: 20, label: 200 }));
	const from = performance.now();
	expect(layOut(groups, (i) => 0.6 + (i % 5) / 4, s).boxes).toHaveLength(5000);
	expect(performance.now() - from).toBeLessThan(300);
});
