import { api, type Node } from '#lib/api.ts';

/** Finds the files a note names (`[[Plan]]`, `![[map.png]]`), by name among all of one's own: beside the note first, as
 * people write them without saying where they are. Each name is looked for once. */
export function noteFiles(note: Node, search = api.search): (name: string) => Promise<Node | null> {
	const found = new Map<string, Promise<Node | null>>();
	return (name) => {
		const wanted = name.toLowerCase(), names = /\.[a-z0-9]{1,8}$/.test(wanted) ? [wanted, `${wanted}.md`] : [`${wanted}.md`];
		let answer = found.get(wanted);
		if (!answer) {
			answer = search(name).then(({ items }) => {
				const same = items.filter((n) => n.kind === 'file' && names.includes(n.name.toLowerCase()));
				return same.find((n) => n.parent_id === note.parent_id) ?? same[0] ?? null;
			});
			found.set(wanted, answer);
			answer.catch(() => found.delete(wanted)); // no line: asked again the next time
		}
		return answer;
	};
}
