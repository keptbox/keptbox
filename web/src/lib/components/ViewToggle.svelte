<script lang="ts">
	import { dragDown } from '#lib/sheetdrag.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { ArrowDown, ArrowUp, ArrowUpDown, LayoutDashboard, LayoutGrid, List, Minus, Plus, Rows3, SlidersHorizontal, Square, SquareCheck } from '@lucide/svelte';
	import type { Snippet } from 'svelte';
	import type { SortKey } from '#lib/sort.ts';
	import { fileView } from '#lib/view.svelte.ts';

	// filter is an extra control of the page; filtered says it is in use. disks: there are some among the folders here (ADR 0137).
	let { filter, filtered = false, disks = false }: { filter?: Snippet; filtered?: boolean; disks?: boolean } = $props();

	function step(by: number) {
		const shown = fileView.columns || (document.querySelector<HTMLElement>('[role="grid"][data-tiles]') ? getComputedStyle(document.querySelector<HTMLElement>('[role="grid"][data-tiles]')!).gridTemplateColumns.split(' ').length : 4);
		fileView.setColumns(Math.max(2, Math.min(12, shown + by)));
	}

	let sorting = $state(false);
	const keyLabels: Record<SortKey, string> = { name: 'Name', type: 'Type', size: 'Size', date: 'Date' };

	// A size or a date is most often wanted largest or newest first.
	function chooseKey(key: SortKey) {
		fileView.setSort(key, key === 'size' || key === 'date');
	}

	// On a phone all of this sits behind one button: it is rarely changed, and
	// the screen is for the files.
	let sheet = $state<HTMLDialogElement>();
	let open = $state(false);
	$effect(() => {
		if (open) sheet?.showModal();
	});
</script>

{#snippet order()}
	<!-- As the app's sort sheet (K1742): the order, a second click turning it; then what comes first, ticked
	     together. -->
	<div class="min-w-52" role="group" aria-label={t('Sort by')} data-sort-panel>
		{#each [['name', t('Name')], ['type', t('Type')], ['size', t('Size')], ['date', t('Date')]] as const as [key, label] (key)}
			<button type="button" role="menuitemradio" aria-checked={fileView.sortKey === key} class={['flex h-9 w-full items-center gap-3 rounded-md px-2.5 text-start hover:bg-hover [@media(pointer:coarse)]:h-11', fileView.sortKey === key && 'font-medium']} onclick={() => (fileView.sortKey === key ? fileView.setSort(key, !fileView.sortDescending) : chooseKey(key))}>
				<span class="grid size-4 place-items-center text-muted">
					{#if fileView.sortKey === key}{#if fileView.sortDescending}<ArrowDown size={16} />{:else}<ArrowUp size={16} />{/if}{/if}
				</span>
				{label}
			</button>
		{/each}
		<p class="mt-2 border-t border-line px-2.5 pt-2 pb-1 text-xs font-medium text-muted">{t('Show first')}</p>
		{#each [...(disks ? [['disks', t('Disks')] as const] : []), ['folders', t('Folders')] as const, ['favorites', t('Favorites')] as const, ['shared', t('Shared with me')] as const] as [which, label] (which)}
			<button type="button" role="menuitemcheckbox" aria-checked={fileView.firsts[which]} class="flex h-9 w-full items-center gap-3 rounded-md px-2.5 text-start hover:bg-hover [@media(pointer:coarse)]:h-11" onclick={() => fileView.setFirst(which, !fileView.firsts[which])}>
				{#if fileView.firsts[which]}<SquareCheck size={16} class="text-accent" />{:else}<Square size={16} class="text-muted" />{/if}
				{label}
			</button>
		{/each}
	</div>
{/snippet}

{#snippet sort()}
	<div class="relative">
		<button type="button" aria-label={t('Sort by')} aria-haspopup="true" aria-expanded={sorting} class="flex h-9 items-center gap-1.5 rounded-md border border-line px-2.5 text-muted hover:bg-hover hover:text-fg [@media(pointer:coarse)]:h-11" onclick={() => (sorting = !sorting)}>
			<ArrowUpDown size={15} />
			<span class="text-sm">{t(keyLabels[fileView.sortKey])}</span>
			{#if fileView.sortDescending}<ArrowDown size={14} />{:else}<ArrowUp size={14} />{/if}
		</button>
		{#if sorting}
			<!-- svelte-ignore a11y_no_static_element_interactions, a11y_click_events_have_key_events -->
			<div class="fixed inset-0 z-40" onclick={() => (sorting = false)}></div>
			<div class="absolute end-0 top-full z-50 mt-1 rounded-lg border border-line bg-bg p-1 shadow-pop" role="menu" tabindex="-1" aria-label={t('Sort by')} onkeydown={(e) => e.key === 'Escape' && (sorting = false)}>
				{@render order()}
			</div>
		{/if}
	</div>
{/snippet}

{#snippet columns()}
	<!-- Smaller or larger tiles, a step at a time (K1309): a list of numbers to choose from was no way to do it.
	     From as many as fit, the first step starts at what is on screen. -->
	<div class="flex rounded-md border border-line p-0.5" role="group" aria-label={t('Tile size')}>
		<button type="button" aria-label={t('Smaller tiles')} title={t('Smaller tiles')} disabled={fileView.columns >= 12} class="grid size-8 place-items-center rounded text-muted hover:text-fg disabled:opacity-40 [@media(pointer:coarse)]:size-10" onclick={() => step(1)}><Minus size={16} /></button>
		<button type="button" aria-label={t('Larger tiles')} title={t('Larger tiles')} disabled={fileView.columns > 0 && fileView.columns <= 2} class="grid size-8 place-items-center rounded text-muted hover:text-fg disabled:opacity-40 [@media(pointer:coarse)]:size-10" onclick={() => step(-1)}><Plus size={16} /></button>
	</div>
{/snippet}

{#snippet mode()}
	<div class="flex rounded-md border border-line p-0.5" role="group" aria-label={t('View')}>
		{#each [{ v: 'list', I: List, l: t('List view') }, { v: 'large', I: Rows3, l: t('Large list') }, { v: 'grid', I: LayoutGrid, l: t('Grid view') }, { v: 'compact', I: LayoutDashboard, l: t('Compact view') }] as const as o (o.v)}
			<button
				type="button"
				aria-label={o.l}
				aria-pressed={fileView.mode === o.v}
				class={['grid size-8 place-items-center rounded [@media(pointer:coarse)]:size-10', fileView.mode === o.v ? 'bg-hover text-fg' : 'text-faint hover:text-fg']}
				onclick={() => fileView.setMode(o.v)}
			>
				<o.I size={16} />
			</button>
		{/each}
	</div>
{/snippet}

<div class="hidden items-center gap-2 sm:flex">
	{@render filter?.()}
	{@render sort()}
	{#if fileView.mode === 'grid' || fileView.mode === 'compact'}{@render columns()}{/if}
	{@render mode()}
</div>

<button
	type="button"
	aria-label={t('View')}
	aria-haspopup="dialog"
	class="relative grid size-11 shrink-0 place-items-center rounded-md text-muted hover:bg-hover sm:hidden"
	onclick={() => (open = true)}
>
	<SlidersHorizontal size={20} />
	{#if filtered}<span class="absolute end-2 top-2 size-2 rounded-full bg-accent"></span>{/if}
</button>

{#if open}
	<dialog
		bind:this={sheet}
		aria-label={t('View')}
		class="m-0 mt-auto w-full max-w-none rounded-t-xl border-t border-line bg-bg p-4 text-fg backdrop:bg-black/40"
		onclose={() => (open = false)}
		onclick={(e) => e.target === sheet && sheet?.close()}
	>
		<!-- A handle at its top: it drags the sheet down, as every sheet on a phone (K1501). -->
		<div class="-mx-4 -mt-4 mb-1 flex h-7 cursor-grab items-center justify-center" use:dragDown={{ onclose: () => sheet?.close() }} data-sheet-handle>
			<span class="h-1 w-10 rounded-full bg-line-strong" aria-hidden="true"></span>
		</div>
		<div class="space-y-3">
			{#if filter}
				<div class="flex items-center justify-between gap-3"><span class="font-medium">{t('Show')}</span>{@render filter()}</div>
			{/if}
			<div><span class="font-medium">{t('Sort by')}</span>{@render order()}</div>
			<div class="flex items-center justify-between gap-3">
				<span class="font-medium">{t('View')}</span>
				<div class="flex items-center gap-2">
					{#if fileView.mode === 'grid' || fileView.mode === 'compact'}{@render columns()}{/if}
					{@render mode()}
				</div>
			</div>
			<button type="button" class="h-11 w-full rounded-md bg-accent font-medium text-accent-fg hover:bg-accent-hover" onclick={() => sheet?.close()}>{t('Done')}</button>
		</div>
	</dialog>
{/if}
