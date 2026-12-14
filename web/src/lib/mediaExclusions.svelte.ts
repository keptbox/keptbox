// The folders left out of Photos (K1704): All, Photos, Videos, the map and On this day leave them out; the
// files stay where they are. One list for the Photos page, on the server as `media`, as the app's. Kept
// once read, so that a folder's menu knows which way to offer it.
// And the folders Photos is kept to (2026-12-05): with any, it shows only what is inside them, less what is
// left out.
import { api, type Node } from '#lib/api.ts';
import { session } from '#lib/session.svelte.ts';

class MediaExclusions {
	ids = $state<Set<string> | null>(null);
	kept = $state<Set<string>>(new Set());

	private async read() {
		const [out, kept] = await Promise.all([api.excluded('media'), api.inclusions('media').then((r) => r.items, () => [] as Node[])]);
		this.kept = new Set(kept.map((n) => n.id));
		this.ids = new Set(out.map((n) => n.id));
	}

	async load() {
		try {
			await this.read();
		} catch {
			// An older server has no such list: the menu offers nothing then.
		}
	}

	saved(folders: Node[]) {
		this.ids = new Set(folders.map((n) => n.id));
	}

	savedKept(folders: Node[]) {
		this.kept = new Set(folders.map((n) => n.id));
	}

	// Whether a folder's photos are on Photos, given the folders above it (from the top down).
	shows(folder: string, above: string[]) {
		if (this.ids?.has(folder)) return false;
		return this.kept.size === 0 || this.kept.has(folder) || above.some((id) => this.kept.has(id));
	}

	// Shown on Photos again, or left out. When Photos is kept to some folders, showing one outside them adds
	// it to them, and hiding one of them takes it away (left out too if one above it is still kept to, or if
	// it was the last: none kept to would put every folder back).
	async show(folder: string, shown: boolean, above: string[] = []) {
		// The server takes the whole list: one made from what this tab read long ago would undo what another
		// device chose since.
		await this.read();
		const out = new Set(this.ids ?? []);
		const kept = new Set(this.kept);
		const under = above.some((id) => kept.has(id));
		if (shown) {
			out.delete(folder);
			if (kept.size && !under && !kept.has(folder)) this.savedKept((await api.setInclusions('media', [...kept, folder])).items);
		} else {
			if (kept.size > 1 && kept.delete(folder)) {
				this.savedKept((await api.setInclusions('media', [...kept])).items);
				if (!under) return;
			}
			out.add(folder);
		}
		this.saved(await api.setExcluded('media', [...out]));
	}
}

export const mediaExclusions = new MediaExclusions();
session.onLeave(() => {
	mediaExclusions.ids = null;
	mediaExclusions.kept = new Set();
});
