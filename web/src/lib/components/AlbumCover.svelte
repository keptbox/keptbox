<script lang="ts">
	import { BookImage } from '@lucide/svelte';
	import type { Snippet } from 'svelte';
	import type { Album } from '#lib/api.ts';

	let { album, size = 512, class: classes, empty }: { album: Album; size?: number; class?: string; empty?: Snippet } = $props();
	const covers = $derived((album.covers ?? (album.cover_id ? [album.cover_id] : [])).slice(0, 4));
</script>

{#if covers.length}
	<span class={['grid size-full gap-0.5', classes, covers.length > 1 && 'grid-cols-2', covers.length > 2 && 'grid-rows-2']}>
		{#each covers as id, index (id)}
			<img src={`/api/v1/albums/${album.id}/items/${id}/thumbnail?size=${size}&v=${album.updated_at}`} alt="" loading="lazy" class={['size-full min-h-0 min-w-0 object-cover', covers.length === 3 && index === 0 && 'col-span-2']} />
		{/each}
	</span>
{:else}
	<span class="grid size-full place-items-center text-muted">
		{#if empty}{@render empty()}{:else}<BookImage size={30} />{/if}
	</span>
{/if}
