<script lang="ts">
	// Songs of one's own to put into an album of them: found by a word, several at once (ADR 0094).
	import { Search, X } from '@lucide/svelte';
	import { onMount } from 'svelte';
	import type { Node } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { clock } from '#lib/clock.ts';
	import { pick, songLine, songTitle } from '#lib/songs.ts';
	import Loading from './Loading.svelte';
	import Unloaded from './Unloaded.svelte';
	import SongCover from './SongCover.svelte';

	// failed: why the songs are not here, and again asks for them once more.
	let { songs, failed = null, again = () => {}, had, onpick, onclose }: { songs: Node[] | null; failed?: unknown; again?: () => unknown; had: Set<string>; onpick: (ids: string[]) => void; onclose: () => void } = $props();
	let dialog = $state<HTMLDialogElement>();
	let query = $state('');
	let chosen = $state.raw<string[]>([]); // in the order they were chosen, which is that of the album
	let drawn = $state(100);
	const shown = $derived(pick((songs ?? []).filter((n) => !had.has(n.id)), query, 'title'));
	const toggle = (id: string) => (chosen = chosen.includes(id) ? chosen.filter((x) => x !== id) : [...chosen, id]);
	onMount(() => dialog?.showModal());
</script>

<dialog bind:this={dialog} aria-label={t('Add songs')} class="m-auto w-[min(34rem,calc(100vw-2rem))] rounded-xl border border-line bg-bg p-0 text-fg shadow-pop backdrop:bg-black/40" oncancel={(e) => (e.preventDefault(), onclose())}>
	<div class="flex items-center gap-2 px-5 pt-4 pb-3">
		<h2 class="me-auto truncate text-base font-semibold">{t('Add songs')}</h2>
		<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Close')} onclick={onclose}><X size={18} /></button>
	</div>
	<label class="relative mx-5 flex h-10 items-center">
		<Search size={17} class="pointer-events-none absolute start-3 text-faint" />
		<input type="search" bind:value={query} oninput={() => (drawn = 100)} placeholder={t('Song, artist or album')} aria-label={t('Song, artist or album')} class="h-full w-full rounded-lg border border-line-strong bg-subtle ps-10 pe-2 focus:border-accent focus:bg-bg focus:outline-none" />
	</label>
	<ul class="mt-2 h-[min(28rem,55vh)] overflow-y-auto px-3" aria-label={t('Songs')} onscroll={(e) => { const l = e.currentTarget; if (l.scrollTop + l.clientHeight * 3 > l.scrollHeight) drawn += 200; }}>
		{#each shown.slice(0, drawn) as n (n.id)}
			<li>
				<label class="flex cursor-pointer items-center gap-3 rounded-lg px-2 py-1.5 hover:bg-hover">
					<input type="checkbox" class="size-4 shrink-0 accent-accent" checked={chosen.includes(n.id)} onchange={() => toggle(n.id)} />
					<SongCover node={n} class="size-10 rounded-md" />
					<span class="min-w-0 flex-1"><span class="block truncate font-medium">{songTitle(n)}</span>{#if songLine(n)}<span class="block truncate text-sm text-muted">{songLine(n)}</span>{/if}</span>
					{#if n.song?.duration_ms}<span class="shrink-0 text-sm text-muted tabular-nums">{clock(n.song.duration_ms)}</span>{/if}
				</label>
			</li>
		{:else}
			<li class="px-2 py-8 text-center text-sm text-muted">{#if songs}{t('Nothing found')}{:else if failed}<Unloaded small why={failed} {again} />{:else}<Loading count={5} inset={false} />{/if}</li>
		{/each}
	</ul>
	<div class="flex justify-end border-t border-line px-5 py-3">
		<button type="button" class="h-10 rounded-md bg-accent px-4 font-medium text-accent-fg disabled:opacity-40" disabled={!chosen.length} onclick={() => onpick(chosen)}>{chosen.length === 1 ? t('Add 1 song') : chosen.length ? t('Add {n} songs', { n: chosen.length }) : t('Add songs')}</button>
	</div>
</dialog>
