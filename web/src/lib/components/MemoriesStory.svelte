<script lang="ts" module>
	import type { Node } from '#lib/api.ts';

	export type Memory = { node: Node; taken_at: number };
	export type MemoryYear = { years: number; photos: Memory[] };
</script>

<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import { beforeNavigate, pushState } from '$app/navigation';
	import { page } from '$app/state';
	import { CalendarDays, Play, X } from '@lucide/svelte';
	import { kindOf } from '#lib/components/FileIcon.svelte';
	import { api } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.svelte.ts';

	let {
		groups,
		start = 0,
		onclose,
		onday,
		onplay
	}: { groups: MemoryYear[]; start?: number; onclose: () => void; onday: (m: Memory) => void; onplay?: (m: Memory) => void } = $props();

	// An entry in the history, so that Back leaves the story and not the page under it. As with the
	// selection bar, a token tells it from one left behind, and going elsewhere must not go back.
	const token = crypto.getRandomValues(new Uint32Array(2)).join('-');
	let entered = false;
	let leaving = false;
	beforeNavigate(() => {
		leaving = true;
	});
	onMount(() => {
		pushState('', { story: token });
		return () => {
			if (!leaving && page.state.story === token) history.back();
		};
	});
	$effect(() => {
		if (page.state.story === token) entered = true;
		else if (entered) untrack(onclose);
	});

	let group = $state(untrack(() => start)); // where it starts; it moves on by itself
	let at = $state(0);
	let paused = $state(false);
	const year = $derived(groups[group]);
	const memory = $derived(year.photos[at]);
	// On this day shows films too: their poster here, and Play opens them in the viewer.
	const film = $derived(memory.node.mime?.startsWith('video/') || kindOf(memory.node.name) === 'video');

	function step(by: number) {
		let g = group,
			i = at + by;
		if (i >= year.photos.length) {
			g++;
			i = 0;
			if (g >= groups.length) return onclose();
		} else if (i < 0) {
			if (g === 0) i = 0;
			else {
				g--;
				i = groups[g].photos.length - 1;
			}
		}
		group = g;
		at = i;
	}

	function keydown(e: KeyboardEvent) {
		if (e.key === 'Escape') onclose();
		else if (e.key === 'ArrowRight') step(1);
		else if (e.key === 'ArrowLeft') step(-1);
		else if (e.key === ' ') {
			e.preventDefault();
			paused = !paused;
		}
	}

	// Holding shows only the picture and pauses; letting go only brings it back: it must not also go on
	// to the next. A finger or the mouse moved sideways goes on or back.
	let down = 0;
	let fromX = 0;
	let swiped = false;
	let holding = $state(false);
	let hold: ReturnType<typeof setTimeout> | undefined;

	function pressed(e: PointerEvent) {
		down = performance.now();
		fromX = e.clientX;
		swiped = false;
		paused = true;
		clearTimeout(hold);
		hold = setTimeout(() => (holding = true), 300);
	}

	function released(e: PointerEvent) {
		clearTimeout(hold);
		holding = false;
		paused = false;
		const moved = e.clientX - fromX;
		if (Math.abs(moved) > 60) {
			swiped = true;
			step(moved < 0 ? 1 : -1);
		}
	}

	function press(e: MouseEvent) {
		if (swiped || performance.now() - down > 300) return;
		const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
		step(e.clientX - r.left < r.width / 3 ? -1 : 1);
	}
</script>

<svelte:window onkeydown={keydown} />

<div role="dialog" aria-modal="true" aria-label={t('On this day')} class="fixed inset-0 z-50 bg-black text-white">
	<!-- A click on the left third goes back, anywhere else on; holding pauses. -->
	<button
		type="button"
		aria-label={t('Next')}
		class="absolute inset-0 block size-full cursor-default touch-pan-y"
		onclick={press}
		onpointerdown={pressed}
		onpointerup={released}
		onpointerleave={() => {
			clearTimeout(hold);
			holding = false;
			paused = false;
		}}
	>
		<!-- One picture element, so that the last stays until the next is there: nothing blurry in between. -->
		<img src={api.thumbnailUrl(memory.node, 2048)} alt={memory.node.name} class="size-full object-contain" draggable="false" />
	</button>

	{#if film && onplay}
		<button type="button" aria-label={t('Play')} title={t('Play')} class={['absolute start-1/2 top-1/2 grid size-16 -translate-x-1/2 -translate-y-1/2 place-items-center rounded-full bg-black/45 hover:bg-black/60 transition-opacity', holding && 'pointer-events-none opacity-0']} onclick={() => onplay(memory)}><Play size={30} /></button>
	{/if}

	<div class={['pointer-events-none absolute start-3 end-3 top-3 flex gap-1 transition-opacity', holding && 'opacity-0']}>
		{#each year.photos as m, i (m.node.id)}
			<div class="h-[3px] flex-1 overflow-hidden rounded-sm bg-white/25">
				{#if i < at}
					<div class="h-full w-full bg-white"></div>
				{:else if i === at}
					{#key `${group}-${at}`}
						<div data-testid="memory-clock" class="story-clock h-full bg-white" style:animation-play-state={paused ? 'paused' : 'running'} onanimationend={() => step(1)}></div>
					{/key}
				{/if}
			</div>
		{/each}
	</div>

	<button type="button" aria-label={t('Close')} class={['absolute end-2 top-6 grid size-10 place-items-center rounded-md transition-opacity hover:bg-white/15', holding && 'pointer-events-none opacity-0']} onclick={onclose}><X size={20} /></button>

	<div class={['absolute start-4 end-2 bottom-4 flex items-end gap-2 transition-opacity', holding && 'pointer-events-none opacity-0']}>
		<div class="me-auto rounded-md bg-black/55 px-2 py-1">
			<p class="text-sm text-white/75">{year.years === 1 ? t('1 year ago') : t('{n} years ago', { n: year.years })}</p>
			<p class="text-lg font-semibold">{new Date(memory.taken_at).toLocaleDateString(undefined, { timeZone: 'UTC', dateStyle: 'medium' })}</p>
		</div>
		<button type="button" aria-label={t('Show in Photos')} title={t('Show in Photos')} class="grid size-10 place-items-center rounded-md bg-black/55 hover:bg-white/15" onclick={() => onday(memory)}><CalendarDays size={20} /></button>
	</div>
</div>

<style>
	.story-clock {
		width: 0;
		animation: story-clock 5s linear forwards;
	}
	@keyframes story-clock {
		to {
			width: 100%;
		}
	}
</style>
