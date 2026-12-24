// Where every picture of a list of photos stands, worked out before any of it is drawn (the owner, 2026-12-23: the date
// rail went by jumps, as the page only knew how long the part already drawn was). With all of it known, the page has its
// full length at once, only what is near the screen is drawn, and the rail moves it as freely as a scroll bar.
//
// The rows are as they were: each picture as wide as it is, a row stretched to the full width, the last one of a day as
// high as chosen, and days with few photos side by side.

export type Group = { start: number; count: number; label: number }; // [label]: the least width its name needs
export type Row = { y: number; height: number; from: number; to: number }; // y from the group's pictures' top
export type Box = { group: number; x: number; y: number; width: number; height: number; rows: Row[] };
export type Sizes = { width: number; row: number; gap: number; between: number; head: number };

/** The rows of pictures from..to at [width], and how wide they are at most. */
export function rowsOf(ratio: (i: number) => number, from: number, to: number, s: Sizes): { rows: Row[]; height: number; width: number } {
	const rows: Row[] = [];
	let y = 0, start = from, sum = 0, widest = 0;
	for (let i = from; i < to; i++) {
		const r = ratio(i);
		if (i > start && (sum + r) * s.row + (i - start) * s.gap > s.width) {
			const height = (s.width - (i - start - 1) * s.gap) / sum; // stretched to the edge
			rows.push({ y, height, from: start, to: i });
			y += height + s.gap;
			widest = s.width;
			start = i;
			sum = 0;
		}
		sum += r;
	}
	if (to > start) {
		const gaps = (to - start - 1) * s.gap;
		const height = Math.min(s.row, (s.width - gaps) / sum); // one wider than the page is made to fit
		rows.push({ y, height, from: start, to });
		y += height;
		widest = Math.max(widest, height * sum + gaps);
	}
	return { rows, height: y, width: widest };
}

export function layOut(groups: Group[], ratio: (i: number) => number, s: Sizes): { boxes: Box[]; height: number } {
	const boxes: Box[] = [];
	if (s.width <= 0) return { boxes, height: 0 };
	let y = 0, x = 0, tall = 0;
	groups.forEach((g, group) => {
		const { rows, height, width } = rowsOf(ratio, g.start, g.start + g.count, s);
		const wide = Math.min(s.width, Math.max(width, g.label)), high = s.head + height;
		if (x > 0 && x + wide > s.width + 0.5) {
			y += tall;
			x = tall = 0;
		}
		boxes.push({ group, x, y, width: wide, height: high, rows });
		x += wide + s.between;
		tall = Math.max(tall, high);
	});
	return { boxes, height: y + tall };
}

/** The last of [list] that starts at or above [y]; 0 when none does. */
export function lastAbove<T extends { y: number }>(list: T[], y: number): number {
	let lo = 0, hi = list.length - 1, found = 0;
	while (lo <= hi) {
		const mid = (lo + hi) >> 1;
		if (list[mid].y <= y) (found = mid), (lo = mid + 1);
		else hi = mid - 1;
	}
	return found;
}

/** The boxes that show anything between [top] and [bottom]. */
export function inSight(boxes: Box[], top: number, bottom: number): Box[] {
	if (!boxes.length) return [];
	// Those side by side start at one height, and the tallest of them may be the first: from the line's first.
	let i = lastAbove(boxes, top);
	while (i > 0 && boxes[i - 1].y === boxes[i].y) i--;
	const out: Box[] = [];
	for (; i < boxes.length && boxes[i].y < bottom; i++) if (boxes[i].y + boxes[i].height > top) out.push(boxes[i]);
	return out;
}

/** The picture at [y], the first of its row. */
export function itemAt(boxes: Box[], y: number, head: number): number {
	if (!boxes.length) return 0;
	let i = lastAbove(boxes, y);
	while (i > 0 && boxes[i - 1].y === boxes[i].y) i--;
	const b = boxes[i];
	return b.rows.length ? b.rows[lastAbove(b.rows, y - b.y - head)].from : 0;
}

/** Where picture [index] is: its row's top. */
export function placeOf(boxes: Box[], index: number, head: number): { y: number; height: number } | null {
	let lo = 0, hi = boxes.length - 1;
	while (lo <= hi) {
		const mid = (lo + hi) >> 1, b = boxes[mid];
		const first = b.rows[0]?.from ?? 0, end = b.rows.at(-1)?.to ?? 0;
		if (index < first) hi = mid - 1;
		else if (index >= end) lo = mid + 1;
		else {
			const row = b.rows.find((r) => index < r.to)!;
			return { y: b.y + head + row.y, height: row.height };
		}
	}
	return null;
}
