<script module lang="ts">
	const asks = new Set<() => void>();
	/** Something was deleted for good just now: what shows how far that is looks at once. */
	export const deletingNow = () => asks.forEach((ask) => ask());
</script>

<script lang="ts">
	// What was deleted for good is gone from the trash at once, and its files go in the background (ADR 0053).
	// While that goes on this says how far it is; with nothing under way it is not there.
	import { onMount } from 'svelte';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { api } from '#lib/api.ts';
	import { onFilesChanged } from '#lib/events.ts';

	let { ondone = () => {} }: { ondone?: () => void } = $props();
	let now = $state<{ items: number; files: number; done: number } | null>(null);
	let timer: ReturnType<typeof setTimeout> | undefined;
	let gone = false;
	let round = 0;

	async function look() {
		const mine = ++round;
		clearTimeout(timer);
		const next = await api.deleting().catch(() => now); // unreachable for a moment: asked again below
		if (gone || mine !== round) return;
		const over = !!now?.items && !next?.items;
		now = next;
		if (next?.items) timer = setTimeout(look, 1000);
		if (over) ondone();
	}
	onMount(() => {
		look();
		// A moment later, not at once: a few files are gone by then, and a line that only flashes tells nothing.
		const ask = () => {
			clearTimeout(timer);
			timer = setTimeout(look, 500);
		};
		asks.add(ask);
		const off = onFilesChanged(look);
		return () => {
			gone = true;
			clearTimeout(timer);
			asks.delete(ask);
			off();
		};
	});
	const share = $derived(now?.files ? Math.min(100, (100 * now.done) / now.files) : 0);
</script>

{#if now?.items}
	<div class="mx-4 mb-3 rounded-lg border border-line bg-subtle px-4 py-3 md:mx-6" role="status" data-deleting>
		<p class="font-medium">
			{now.files ? t('Deleting for good: {done} of {total} files', { done: now.done.toLocaleString(), total: now.files.toLocaleString() }) : t('Deleting for good…')}
		</p>
		<p class="mt-0.5 text-sm text-muted">{t('This goes on by itself. You can leave this page and use KeptBox as usual.')}</p>
		<div class="mt-2 h-1.5 overflow-hidden rounded-full bg-hover">
			<div class="h-full rounded-full bg-accent transition-[width] duration-700" style:width="{share}%"></div>
		</div>
	</div>
{/if}
