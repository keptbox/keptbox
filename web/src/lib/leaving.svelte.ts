// What is on its way to the trash, or away for good, is off the screen at once: the server is asked meanwhile, and
// what it refuses comes back into sight.
import { SvelteSet } from 'svelte/reactivity';
import type { Node } from '#lib/api.ts';

const leaving = new SvelteSet<string>();

/** Takes these out of sight. Call what it answers once the lists are as the server has them. */
export function outOfSight(list: Node[]): () => void {
	for (const n of list) leaving.add(n.id);
	return () => {
		for (const n of list) leaving.delete(n.id);
	};
}

/** The list without what is leaving. */
export const staying = <T extends { id: string }>(list: T[]): T[] => (leaving.size ? list.filter((n) => !leaving.has(n.id)) : list);
