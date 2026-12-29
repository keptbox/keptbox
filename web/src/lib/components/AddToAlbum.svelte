<script lang="ts">
	// Photos chosen on Photos into an album I may add to, or a new one (K301); songs into an album of songs (ADR 0094). What cannot go in (not one's
	// own, not a photo or a video) is counted, not named (ADR 0034).
	import { BookImage, Plus, Users, X } from '@lucide/svelte';
	import { onMount } from 'svelte';
	import { api, type Album } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import { prompt } from './Dialog.svelte';
	import Unloaded from './Unloaded.svelte';

	let { items, kind = 'photos', onclose }: { items: string[]; kind?: 'photos' | 'music'; onclose: () => void } = $props();

	let dialog = $state<HTMLDialogElement>();
	let albums = $state<Album[] | null>(null);

	let failed = $state<unknown>(null); // why they are not here
	async function load() {
		try {
			albums = (await api.albums(kind)).filter((a) => a.can_add);
			failed = null;
		} catch (e) {
			failed = e;
		}
	}
	onMount(() => {
		dialog?.showModal();
		load();
	});

	function said(name: string, added: number, skipped: number) {
		toasts.success(skipped ? t('{n} added, {m} could not go in', { n: added, m: skipped }) : t('Added to {album}', { album: name }));
	}

	async function into(a: Album) {
		try {
			const { added, skipped } = await api.addToAlbum(a.id, items);
			said(a.name, added, skipped);
			onclose();
		} catch (e) {
			toasts.error(e);
		}
	}

	async function fresh() {
		const name = (await prompt({ title: t('New album'), label: t('Name'), confirm: t('Create') }))?.trim();
		if (!name) return;
		try {
			const made = await api.createAlbum(name, items, kind);
			said(made.name, made.count, Math.max(0, items.length - made.count));
			onclose();
		} catch (e) {
			toasts.error(e);
		}
	}
</script>

<dialog bind:this={dialog} aria-label={t('Add to album')} class="m-auto w-[min(26rem,calc(100vw-2rem))] rounded-xl border border-line bg-bg p-0 text-fg shadow-pop backdrop:bg-black/40" oncancel={(e) => (e.preventDefault(), onclose())}>
	<div class="flex items-center gap-2 px-5 pt-4 pb-2">
		<h2 class="me-auto truncate text-base font-semibold">{t('Add to album')}</h2>
		<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Close')} onclick={onclose}><X size={18} /></button>
	</div>
	<ul class="max-h-[60vh] overflow-y-auto pb-3">
		<li><button type="button" class="flex h-12 w-full items-center gap-3 px-5 text-start text-accent hover:bg-hover" onclick={fresh}><Plus size={18} /> {t('New album')}</button></li>
		{#each albums ?? [] as a (a.id)}
			<li>
				<button type="button" class="flex h-12 w-full items-center gap-3 px-5 text-start hover:bg-hover" onclick={() => into(a)}>
					{#if a.mine}<BookImage size={18} class="text-muted" />{:else}<Users size={18} class="text-muted" />{/if}
					<span class="min-w-0 flex-1 truncate">{a.name}</span>
					<span class="text-sm text-muted">{a.count}</span>
				</button>
			</li>
		{/each}
		{#if failed}<li><Unloaded small why={failed} again={load} /></li>{/if}
	</ul>
</dialog>
