<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import { beforeNavigate, pushState } from '$app/navigation';
	import { page } from '$app/state';
	import { CheckCheck, MoreVertical, SquareMinus, X } from '@lucide/svelte';
	import { onMount, untrack, type Snippet } from 'svelte';

	let {
		count,
		total,
		onclear,
		onall,
		onmore,
		inline = false,
		away = false,
		children
	}: { count: number; total: number; onclear: () => void; onall: () => void; onmore?: (x: number, y: number) => void; inline?: boolean; away?: boolean; children: Snippet } = $props();

	// The bar is there exactly while something is selected. Its history entry makes
	// the phone's back button end the selection instead of leaving the page. The
	// entry is told apart by a token: one left behind by going to another page
	// (going back to it later) must not be taken for this selection's.
	const token = crypto.getRandomValues(new Uint32Array(2)).join('-'); // randomUUID is missing over plain http
	let entered = false;

	// Taken away by going elsewhere, it must not take the person back: the page's state still names
	// this selection at that moment, and a link in the sidebar would seem to do nothing.
	let leaving = false;
	beforeNavigate(() => {
		leaving = true;
	});

	onMount(() => {
		pushState('', { selecting: token });
		return () => {
			if (!leaving && page.state.selecting === token) history.back();
		};
	});

	$effect(() => {
		// The state changes a moment after pushState: only leaving it counts.
		if (page.state.selecting === token) entered = true;
		else if (entered) untrack(onclear);
	});
</script>

<!-- It takes the place of the title row above it, so that the list does not move: what is under the mouse stays there while a box is being drawn. -->
<div role="toolbar" aria-label={t('Selection')} class={['sticky top-0 z-20 flex h-14 shrink-0 items-center gap-1 overflow-hidden border-b border-line bg-selected px-2 md:px-4', !inline && '-mt-14', away && 'pointer-events-none opacity-0']}>
	<button type="button" aria-label={t('Clear selection')} class="grid size-10 place-items-center rounded-md text-muted hover:bg-hover hover:text-fg" onclick={onclear}>
		<X size={18} />
	</button>
	<span class="me-auto font-medium tabular-nums">{t('{n} selected', { n: count })}</span>
	<!-- With everything chosen the same place undoes it: one button, never a dead one. -->
	{#if count < total}
		<button type="button" aria-label={t('Select all')} class="flex h-10 items-center rounded-md px-3 hover:bg-hover max-sm:px-2.5" onclick={onall}>
			<CheckCheck size={18} class="text-muted sm:hidden" />
			<span class="max-sm:hidden">{t('Select all')}</span>
		</button>
	{:else}
		<button type="button" aria-label={t('Deselect all')} class="flex h-10 items-center rounded-md px-3 hover:bg-hover max-sm:px-2.5" onclick={onclear}>
			<SquareMinus size={18} class="text-muted sm:hidden" />
			<span class="max-sm:hidden">{t('Deselect all')}</span>
		</button>
	{/if}
	{@render children()}
	{#if onmore}
		<button
			type="button"
			aria-label={t('More actions')}
			class="grid size-10 place-items-center rounded-md text-muted hover:bg-hover hover:text-fg"
			onclick={(e) => {
				const r = e.currentTarget.getBoundingClientRect();
				onmore(r.right - 208, r.bottom + 4);
			}}
		>
			<MoreVertical size={18} />
		</button>
	{/if}
</div>
