<script lang="ts">
	// A song's picture, or for a file with none a record, its label in a colour of its own, always the same for that song
	// (the owner, 2026-12-24: all of them grey was cold). icon: for what is not a song or an album, an artist say.
	import type { Component } from 'svelte';
	import { songSource, type Node, type ThumbSize } from '#lib/api.ts';
	import { songColour, songTitle } from '#lib/songs.ts';

	let { node, icon: Icon, name, size = 256, class: extra = '' }: { node?: Node; icon?: Component; name?: string; size?: ThumbSize; class?: string } = $props();
	let failed = $state<string | null>(null);
	const picture = $derived(node?.song?.cover && failed !== node.id ? node : null);
	const colour = $derived(songColour(name ?? (node ? songTitle(node) : '')));
</script>

<span class={['grid shrink-0 place-items-center overflow-hidden bg-subtle text-faint', extra]}>
	{#if picture}
		<img src={songSource(picture).thumbnailUrl(picture, size)} alt="" loading="lazy" class="size-full object-cover" onerror={() => (failed = picture.id)} />
	{:else if Icon}
		<span class="grid size-full place-items-center text-white" style:background={colour}><Icon size="42%" strokeWidth={1.5} /></span>
	{:else}
		<svg viewBox="0 0 100 100" class="size-[88%]" aria-hidden="true">
			<circle cx="50" cy="50" r="50" fill="#141417" />
			{#each [30, 35, 40, 45] as r (r)}<circle cx="50" cy="50" {r} fill="none" stroke="#34343b" stroke-width=".8" />{/each}
			<circle cx="50" cy="50" r="22" fill={colour} />
			<circle cx="50" cy="50" r="3.4" fill="#141417" />
		</svg>
	{/if}
</span>
