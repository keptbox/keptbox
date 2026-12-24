<script lang="ts">
	// A song's picture, or a note on a quiet ground for a file with none.
	import { Music } from '@lucide/svelte';
	import type { Component } from 'svelte';
	import { api, type Node, type ThumbSize } from '#lib/api.ts';

	let { node, icon: Icon = Music, size = 256, class: extra = '' }: { node?: Node; icon?: Component; size?: ThumbSize; class?: string } = $props();
	let failed = $state<string | null>(null);
	const picture = $derived(node?.song?.cover && failed !== node.id ? node : null);
</script>

<span class={['grid shrink-0 place-items-center overflow-hidden bg-subtle text-faint', extra]}>
	{#if picture}
		<img src={api.thumbnailUrl(picture, size)} alt="" loading="lazy" class="size-full object-cover" onerror={() => (failed = picture.id)} />
	{:else}
		<Icon size="42%" strokeWidth={1.5} />
	{/if}
</span>
