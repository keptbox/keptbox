<script lang="ts">
	// Photos by day, month or year, as the app's bar does it, small and beside the size (the owner, 2026-12-23: no large
	// bar at the bottom here). The same choice on every page of photos. With [grid], one grid without days is there too.
	import { Grid3x3 } from '@lucide/svelte';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { fileView, type PhotoLevel } from '#lib/view.svelte.ts';

	let { grid = false }: { grid?: boolean } = $props();
	const levels = $derived([['day', t('Day')], ['month', t('Month')], ['year', t('Year')]] as [PhotoLevel, string][]);
	const flat = $derived(grid && fileView.photoLayout === 'grid');
	function choose(level: string) {
		if (grid) fileView.setPhotoLayout(level === 'grid' ? 'grid' : 'days');
		if (level !== 'grid') fileView.setPhotoLevel(level as PhotoLevel);
	}
</script>

<div class="flex shrink-0 items-center rounded-md border border-line p-0.5 max-sm:hidden" role="radiogroup" aria-label={t('Layout')}>
	{#each levels as [level, name] (level)}
		{@const on = !flat && fileView.photoLevel === level}
		<button type="button" role="radio" aria-checked={on} class={['h-8 rounded px-2.5 text-sm', on ? 'bg-subtle font-medium text-fg' : 'text-muted hover:text-fg']} onclick={() => choose(level)}>{name}</button>
	{/each}
	{#if grid}
		<button type="button" role="radio" aria-checked={flat} aria-label={t('Grid')} title={t('Grid')} class={['grid size-8 place-items-center rounded', flat ? 'bg-subtle text-fg' : 'text-muted hover:text-fg']} onclick={() => choose('grid')}><Grid3x3 size={16} /></button>
	{/if}
</div>
<!-- On a phone's width the names do not fit beside the rest in every language: one of them, and the others in its list. -->
<select class="h-9 max-w-28 rounded-md border border-line bg-bg px-1.5 text-sm sm:hidden" aria-label={t('Layout')} value={flat ? 'grid' : fileView.photoLevel} onchange={(e) => choose(e.currentTarget.value)}>
	{#each levels as [level, name] (level)}<option value={level}>{name}</option>{/each}
	{#if grid}<option value="grid">{t('Grid')}</option>{/if}
</select>
