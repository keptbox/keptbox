import { api, type Disk } from '#lib/api.ts';
import { t } from '#lib/i18n/index.svelte.ts';
import { session } from '#lib/session.svelte.ts';

// The disks this person reaches (ADR 0044), for the side menu and My files' disk button: one list for both.
export const disks = $state<{ list: Disk[]; loaded: boolean }>({ list: [], loaded: false });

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

session.onLeave(() => {
	clearTimeout(again);
	disks.list = [];
	disks.loaded = false;
});

/** A disk being listed, said: how many found so far (K1777). */
export const listing = (found: number) => t('Listing its files · {n} found', { n: found.toLocaleString() });
