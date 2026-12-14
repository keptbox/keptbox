// Photos by day, the newest first (K1101). A place's photos came in the map's order, not by date: a day met
// twice made two groups with the same key, and the page failed with a 500 at a place with 185 photos.

export type Day<T> = { key: string; day: Date; items: T[] };

/** Groups [items] by local day, newest day and newest item first; an item met twice counts once. */
export function byDay<T extends { id: string }>(items: T[], when: (n: T) => number): Day<T>[] {
	const seen = new Set<string>();
	const sorted = items.filter((n) => !seen.has(n.id) && seen.add(n.id)).sort((a, b) => when(b) - when(a));
	const out: Day<T>[] = [];
	for (const n of sorted) {
		const day = new Date(when(n));
		const key = day.toDateString();
		if (out.at(-1)?.key !== key) out.push({ key, day, items: [] });
		out.at(-1)!.items.push(n);
	}
	return out;
}
