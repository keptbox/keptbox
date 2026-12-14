// A list that comes in parts by offset (K819, K902). While files come in elsewhere, a phone uploading, the
// parts shift: the next one repeats what the last one ended with, and a list with an item twice failed with
// a 500 page (each_key_duplicate, K1102). What is there already is not taken again.

/** [have] and what is new in [more], each item once; [added] tells whether anything was new. */
export function appendNew<T extends { id: string }>(have: T[], more: T[]): { items: T[]; added: number } {
	const ids = new Set(have.map((n) => n.id));
	const fresh = more.filter((n) => !ids.has(n.id) && ids.add(n.id));
	return { items: fresh.length ? [...have, ...fresh] : have, added: fresh.length };
}

type Dated = { id: string; mtime: number; taken_at?: number | null };
const when = (n: Dated) => n.taken_at || n.mtime;

/** Lists that each come newest first, as one, newest first. A list still coming may yet have something older
 *  than its last: what is older than that waits, so that nothing is put in above what one looks at. */
export function newestFirst<T extends Dated>(lists: { items: T[]; more: boolean }[]): T[] {
	const all = lists.length === 1 ? lists[0].items : lists.flatMap((l) => l.items).sort((a, b) => when(b) - when(a));
	const known = Math.max(-Infinity, ...lists.filter((l) => l.more).map((l) => (l.items.length ? when(l.items.at(-1)!) : Infinity)));
	return known === -Infinity || lists.length === 1 ? all : all.filter((n) => when(n) >= known);
}

/** Photos, videos or both, all of them in parts: [show] gets what there is at the first part, and again each
 *  time it has doubled, as sorting and drawing a big library at every part made it stutter. Answers the whole
 *  list, or null when [wanted] says no. */
export async function allTaken<T extends Dated>(
	kinds: string[],
	get: (kind: string, offset: number, limit: number) => Promise<{ items: T[]; more?: boolean }>,
	show?: (soFar: T[]) => void,
	wanted: () => boolean = () => true
): Promise<T[] | null> {
	const lists = kinds.map(() => ({ items: [] as T[], more: true }));
	let shown = 0;
	await Promise.all(
		kinds.map(async (kind, i) => {
			const list = lists[i];
			while (list.more) {
				const page = await get(kind, list.items.length, list.items.length ? 1000 : 300);
				if (!wanted()) return;
				const merged = appendNew(list.items, page.items); // each once, while uploads shift the parts (K1102)
				list.items = merged.items;
				list.more = !!page.more && merged.added > 0;
				if (!show || !lists.some((l) => l.more)) continue;
				const soFar = newestFirst(lists);
				if (soFar.length && soFar.length >= shown * 2) {
					shown = soFar.length;
					show(soFar);
				}
			}
		})
	);
	return wanted() ? newestFirst(lists) : null;
}
