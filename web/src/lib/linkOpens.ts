import { dates } from '#lib/components/FileList.svelte';
import { locale, t } from '#lib/i18n/index.svelte.ts';
import type { ShareLink } from '#lib/api.ts';

/** How often others opened a link, for its owner. */
export const linkOpens = (l: Pick<ShareLink, 'open_count' | 'opened_at'>) =>
	l.open_count && l.opened_at ? t('Opened {n}×, last on {date}', { n: l.open_count, date: dates(locale.current, { dateStyle: 'medium' }).format(l.opened_at) }) : t('Not opened yet');
