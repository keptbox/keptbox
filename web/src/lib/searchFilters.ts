import { t } from '#lib/i18n/index.svelte.ts';

// What a search is narrowed to (K7204, the owner's wish of 2026-12-12): folders or a kind of file, endings,
// a least size, changed within some days, and hidden files left out. They live in the /search address, so
// a search can be gone back to, shared and reloaded as it was.

export type SearchFilters = { type: string; ext: string; minSize: number; sinceDays: number; noHidden: boolean };

export const noFilters: SearchFilters = { type: '', ext: '', minSize: 0, sinceDays: 0, noHidden: false };

/** The kinds the server takes for `type`. */
export const searchTypes = ['folders', 'images', 'videos', 'audio', 'documents', 'archives', 'other'];

/** A kind's name, in the language chosen. */
export function typeName(type: string): string {
	switch (type) {
		case 'folders': return t('Folders');
		case 'images': return t('Photos');
		case 'videos': return t('Videos');
		case 'audio': return t('Audio and music');
		case 'documents': return t('Documents');
		case 'archives': return t('Archives');
		default: return t('Other');
	}
}

/** How recently changed, in words. */
export function ageName(days: number): string {
	if (days === 0) return t('Any time');
	if (days === 1) return t('Today');
	if (days === 365) return t('Last year');
	return t('Last {n} days', { n: days });
}

const whole = (s: string | null) => {
	const n = Number(s);
	return Number.isSafeInteger(n) && n > 0 ? n : 0;
};

export function filtersFrom(p: { get(name: string): string | null }): SearchFilters {
	const type = p.get('type') ?? '';
	return {
		type: searchTypes.includes(type) ? type : '',
		ext: (p.get('ext') ?? '').trim(),
		minSize: whole(p.get('min_size')),
		sinceDays: whole(p.get('since_days')),
		noHidden: p.get('no_hidden') === '1'
	};
}

/** Whether a filter narrows by itself, so that the name may be empty. Leaving hidden files out does not. */
export const narrows = (f: SearchFilters) => !!(f.type || f.ext || f.minSize || f.sinceDays);
export const anyFilter = (f: SearchFilters) => narrows(f) || f.noHidden;

/** The endings as the server takes them: lower case, without dots, by commas. */
export const endings = (ext: string) =>
	ext
		.split(/[\s,;]+/)
		.map((x) => x.trim().replace(/^\.+/, '').toLowerCase())
		.filter(Boolean)
		.join(',');

/** The query part: q first, then only the filters that are set. */
export function searchQuery(q: string, f: SearchFilters): string {
	const p = new URLSearchParams({ q });
	if (f.type) p.set('type', f.type);
	if (endings(f.ext)) p.set('ext', endings(f.ext));
	if (f.minSize) p.set('min_size', String(f.minSize));
	if (f.sinceDays) p.set('since_days', String(f.sinceDays));
	if (f.noHidden) p.set('no_hidden', '1');
	return p.toString();
}

export const searchURL = (q: string, f: SearchFilters) => `/search?${searchQuery(q, f)}`;
