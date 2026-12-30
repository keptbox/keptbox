import { api, type Disk } from '#lib/api.ts';
import { t } from '#lib/i18n/index.svelte.ts';
import { session } from '#lib/session.svelte.ts';

// The disks this person reaches (ADR 0044), for the side menu and My files' disk button: one list for both.
export const disks = $state<{ list: Disk[]; loaded: boolean; room?: number }>({ list: [], loaded: false });

let again: ReturnType<typeof setTimeout> | undefined;

export function loadDisks(): Promise<void> {
	return api.disks().then(
		(l) => {
			disks.list = l;
			disks.loaded = true;
			// A disk being listed: asked again in a while, so that what it found grows where it shows (K1777).
			clearTimeout(again);
			if (l.some((d) => d.indexing != null)) again = setTimeout(loadDisks, 4000);
		},
		() => {}
	);
}

/** What is free where KeptBox keeps its own files, as `disks.room`: beside the disks', where one is chosen to put
 * something on (the owner, 2026-12-24). */
export function askRoom(): Promise<void> {
	return api.storageSummary().then(
		(r) => void (disks.room = r.free_bytes),
		() => {}
	);
}

session.onLeave(() => {
	clearTimeout(again);
	disks.list = [];
	disks.loaded = false;
	disks.room = undefined;
});

/** What a disk has to say besides its room: that it is away, or how far its first listing has come. */
export const diskSays = (d: Disk) => (!d.online ? t('Not connected') : d.indexing != null ? listing(d.indexing) : '');

/** A disk being listed, said: how many found so far (K1777). */
export const listing = (found: number) => t('Listing its files · {n} found', { n: found.toLocaleString() });
