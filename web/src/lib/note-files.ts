import { api, type Node } from '#lib/api.ts';

/** Finds the files a note names (`[[Plan]]`, `![[map.png]]`), by name among all of one's own: beside the note first, as
 * people write them without saying where they are. Each name is looked for once.
 * [picture]: looked for as the note is read, without anyone asking. Each is a search on the server, and a note of 200 KB can
 * name twenty thousand; so only so many of these, a few at a time. */
export function noteFiles(note: Node, search = api.search): (name: string, picture?: boolean) => Promise<Node | null> {
	const found = new Map<string, Promise<Node | null>>(), pictures = new Set<string>(), waiting: (() => void)[] = [];
	const most = 200, atOnce = 4;
	let running = 0;
	async function inTurn<T>(ask: () => Promise<T>): Promise<T> {
		if (running < atOnce) running++;
		else await new Promise<void>((turn) => waiting.push(turn)); // the place of the one before is handed on
		try {
			return await ask();
		} finally {
			const next = waiting.shift();
			if (next) next();
			else running--;
		}
	}
	return (name, picture = false) => {
		if (picture && !pictures.has(name) && pictures.size >= most) return Promise.resolve(null);
		if (picture) pictures.add(name);
		const wanted = name.toLowerCase(), names = /\.[a-z0-9]{1,8}$/.test(wanted) ? [wanted, `${wanted}.md`] : [`${wanted}.md`];
		let answer = found.get(wanted);
		if (!answer) {
			answer = (picture ? inTurn(() => search(name)) : search(name)).then(({ items }) => {
				const same = items.filter((n) => n.kind === 'file' && names.includes(n.name.toLowerCase()));
				return same.find((n) => n.parent_id === note.parent_id) ?? same[0] ?? null;
			});
			found.set(wanted, answer);
			answer.catch(() => found.delete(wanted)); // no line: asked again the next time
		}
		return answer;
	};
}
