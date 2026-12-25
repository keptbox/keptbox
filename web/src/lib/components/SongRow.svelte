<script lang="ts">
	// One song in a list: played with a click, chosen with the box that shows under the pointer, or by a click once some
	// are chosen. ongrab: its place in an album of one's own can be changed by drawing it (ADR 0094).
	import { Check, Ellipsis, GripVertical, Volume2 } from '@lucide/svelte';
	import type { Node } from '#lib/api.ts';
	import { clock } from '#lib/clock.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { player } from '#lib/player.svelte.ts';
	import { songArtist, songLine, songTitle } from '#lib/songs.ts';
	import SongCover from './SongCover.svelte';

	type Props = { node: Node; numbered?: boolean; chosen?: boolean; choosing?: boolean; onplay: () => void; onchoose?: (range: boolean) => void; onmenu?: (x: number, y: number) => void; ongrab?: () => void; onover?: () => void; ondropped?: () => void; mark?: 'above' | 'below' | null };
	let { node: n, numbered = false, chosen = false, choosing = false, onplay, onchoose, onmenu, ongrab, onover, ondropped, mark = null }: Props = $props();
	const plays = $derived(player.current?.id === n.id);
	const line = $derived(numbered ? songArtist(n) : songLine(n));
	let held = $state(false); // by its handle: the rest of the row is not drawn away
</script>

<li
	class={['group relative flex items-center gap-1 rounded-lg', chosen ? 'bg-selected' : 'hover:bg-hover', mark === 'above' && 'shadow-[0_-2px_0_var(--color-accent)]', mark === 'below' && 'shadow-[0_2px_0_var(--color-accent)]']}
	data-node={n.id}
	draggable={held}
	ondragstart={(e) => { e.dataTransfer?.setData('text/plain', songTitle(n)); ongrab?.(); }}
	ondragover={(e) => { if (onover) { e.preventDefault(); onover(); } }}
	ondrop={(e) => { if (ondropped) { e.preventDefault(); ondropped(); } }}
	ondragend={() => (held = false)}
	oncontextmenu={(e) => { if (onmenu) { e.preventDefault(); onmenu(e.clientX, e.clientY); } }}
>
	{#if onchoose}
		<button
			type="button"
			role="checkbox"
			aria-checked={chosen}
			aria-label={t('Select {name}', { name: songTitle(n) })}
			class={['ms-2 grid size-5 shrink-0 place-items-center rounded border', chosen ? 'border-accent bg-accent text-accent-fg' : 'border-line-strong bg-bg text-transparent', !choosing && 'opacity-0 group-hover:opacity-100 focus-visible:opacity-100 [@media(pointer:coarse)]:hidden']}
			onclick={(e) => onchoose(e.shiftKey)}
		><Check size={14} strokeWidth={3} /></button>
	{/if}
	<button type="button" class="flex min-w-0 flex-1 items-center gap-3 px-2 py-1.5 text-start" aria-current={plays ? 'true' : undefined} onclick={(e) => (onchoose && (choosing || e.ctrlKey || e.metaKey) ? onchoose(e.shiftKey) : onplay())}>
		{#if numbered}
			<span class="w-8 shrink-0 text-center text-sm text-muted tabular-nums">{n.song?.track || '·'}</span>
		{:else}
			<SongCover node={n} class="size-11 rounded-md" />
		{/if}
		<span class="min-w-0 flex-1">
			<span class={['block truncate font-medium', plays && 'text-accent']}>{songTitle(n)}</span>
			{#if line}<span class="block truncate text-sm text-muted">{line}</span>{/if}
		</span>
		{#if plays}<Volume2 size={18} class="shrink-0 text-accent" aria-label={t('Playing now')} />{/if}
		{#if n.song?.duration_ms}<span class="shrink-0 text-sm text-muted tabular-nums">{clock(n.song.duration_ms)}</span>{/if}
	</button>
	{#if ongrab}
		<span class="grid size-10 shrink-0 cursor-grab place-items-center text-faint group-hover:text-muted [@media(pointer:coarse)]:hidden" title={t('Change the order')} role="presentation" onpointerdown={() => (held = true)} onpointerup={() => (held = false)}><GripVertical size={18} /></span>
	{/if}
	{#if onmenu}
		<button type="button" aria-label={t('More actions for {name}', { name: songTitle(n) })} class="grid size-10 shrink-0 place-items-center rounded-md text-muted hover:text-fg" onclick={(e) => { const r = e.currentTarget.getBoundingClientRect(); onmenu(r.right - 224, r.bottom + 4); }}><Ellipsis size={18} /></button>
	{/if}
</li>
