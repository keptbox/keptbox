<script lang="ts">
	// What may be done with a thing, as icons (K1016): seeing always, downloading, adding, editing, deleting;
	// a password and an end with words. In words for a screen reader.
	import { locale, t } from '#lib/i18n/index.svelte.ts';
	import { Calendar, Download, Eye, Lock, Pencil, Trash2, Upload } from '@lucide/svelte';
	import Face from './Face.svelte';

	let {
		person,
		download = true,
		add = false,
		change = false,
		del = false,
		password = false,
		ends = null
	}: { person?: string; download?: boolean; add?: boolean; change?: boolean; del?: boolean; password?: boolean; ends?: number | null } = $props();

	const sentence = $derived(
		({ '': t('Can view'), a: t('Can view and add'), c: t('Can view and edit'), d: t('Can view and delete'), ac: t('Can view, add and edit'), ad: t('Can view, add and delete'), cd: t('Can view, edit and delete'), acd: t('Can do everything') } as Record<string, string>)[
			`${add ? 'a' : ''}${change ? 'c' : ''}${del ? 'd' : ''}`
		]
	);
	const date = $derived(ends ? new Intl.DateTimeFormat(locale.current, { day: 'numeric', month: 'short' }).format(new Date(ends)) : '');
	const said = $derived([person, sentence, password && t('Password'), date && t('Ends {date}', { date })].filter(Boolean).join(' · '));
</script>

<span class="flex flex-wrap items-center gap-x-2.5 gap-y-0.5 text-xs text-muted" aria-label={said} role="img" data-rights>
	{#if person}<span class="flex items-center gap-1"><Face name={person} size={14} />{person}</span>{/if}
	<span class="flex items-center gap-1">
		<Eye size={13} />
		{#if download}<Download size={13} />{/if}
		{#if add}<Upload size={13} />{/if}
		{#if change}<Pencil size={13} />{/if}
		{#if del}<Trash2 size={13} />{/if}
	</span>
	{#if password}<span class="flex items-center gap-1"><Lock size={13} />{t('Password')}</span>{/if}
	{#if date}<span class="flex items-center gap-1"><Calendar size={13} />{t('Ends {date}', { date })}</span>{/if}
</span>
