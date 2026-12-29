<script lang="ts">
	// In the place of a list that did not come: why, and the way on. It is asked for again by itself, when the line is back and
	// every few seconds while somebody looks. That there is nothing only an answer can tell, so it is never said here.
	import { CloudOff } from '@lucide/svelte';
	import { onMount } from 'svelte';
	import { t } from '#lib/i18n/index.svelte.ts';

	// small: in a window or a part of a page.
	let { why, again, small = false }: { why: unknown; again: () => unknown; small?: boolean } = $props();

	let asking = false;
	async function ask() {
		if (asking) return;
		asking = true;
		try {
			await again();
		} catch {
			// The page keeps why.
		} finally {
			asking = false;
		}
	}
	onMount(() => {
		const now = () => void (document.hidden || ask());
		const timer = setInterval(now, 10_000);
		addEventListener('online', now);
		document.addEventListener('visibilitychange', now);
		return () => {
			clearInterval(timer);
			removeEventListener('online', now);
			document.removeEventListener('visibilitychange', now);
		};
	});
</script>

<div class={['flex flex-1 flex-col items-center justify-center px-6 text-center', small ? 'py-6' : 'py-24']} role="alert" data-unloaded>
	{#if !small}
		<div class="mb-5 grid size-14 place-items-center rounded-xl border border-line bg-subtle text-faint"><CloudOff size={26} strokeWidth={1.6} /></div>
	{/if}
	<p class="max-w-sm leading-relaxed text-muted">{why instanceof Error ? why.message : String(why)}</p>
	<button type="button" class="mt-3 h-9 rounded-md border border-line px-4 font-medium hover:bg-hover [@media(pointer:coarse)]:h-11" onclick={ask}>{t('Try again')}</button>
</div>
