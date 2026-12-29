<script lang="ts">
	// Photos to add to an album (K1713): one's own photos and videos as Photos shows them, by day, with the
	// rail; a click chooses, Shift chooses everything between. The first ones show at once, the rest come.
	import { Check, X } from '@lucide/svelte';
	import { onDestroy } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api, ApiError, type Album, type Node } from '#lib/api.ts';
	import { allTaken } from '#lib/pages.ts';
	import { fileView } from '#lib/view.svelte.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import PhotoTimeline from '#lib/components/PhotoTimeline.svelte';
	import Unloaded from '#lib/components/Unloaded.svelte';

	const id = $derived(page.params.id!);
	let album = $state<Album | null>(null);
	let items = $state<Node[] | null>(null);
	let more = $state(true);
	let failed = $state<unknown>(null); // why there is no list to show
	let selected = $state(new Set<string>());
	let saving = $state(false);

	let left = false;
	onDestroy(() => (left = true));

	const when = (n: Node) => n.taken_at || n.mtime;

	async function load() {
		try {
			const of = id;
			api.album(of).then(
				(got) => (album = got.album), // for its name
				(e) => {
					if (of !== id || left || !(e instanceof ApiError && (e.status === 404 || e.status === 403))) return;
					toasts.error(e);
					goto('/albums', { replaceState: true }); // gone, or no longer shared with me
				}
			);
			items = await allTaken(['images', 'videos'], (type, offset, limit) => api.browsePage({ type, sort: 'taken', ...fileView.listFilter }, offset, limit), (some) => (items = some));
			failed = null;
		} catch (e) {
			if (items) toasts.error(e);
			else failed = e;
		} finally {
			more = false;
		}
	}
	$effect(() => {
		void id;
		load();
	});

	async function add() {
		saving = true;
		try {
			const ids = [...selected];
			let added = 0, skipped = 0;
			for (let i = 0; i < ids.length; i += 1000) {
				const got = await api.addToAlbum(id, ids.slice(i, i + 1000)); // the server's most at once
				added += got.added;
				skipped += got.skipped;
			}
			if (skipped) toasts.success(t('{n} added, {m} could not go in', { n: added, m: skipped }));
			goto(`/albums/${id}`);
		} catch (e) {
			toasts.error(e);
		} finally {
			saving = false;
		}
	}
</script>

<svelte:head><title>{album ? t('Add to {album}', { album: album.name }) : t('Add')} · KeptBox</title></svelte:head>

<div class="sticky top-0 z-30 flex h-14 shrink-0 items-center gap-2 bg-accent-soft px-2 md:px-4">
	<a href={`/albums/${id}`} class="grid size-9 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Close')}><X size={20} /></a>
	<h1 class="min-w-0 flex-1 truncate font-semibold">{selected.size ? t('{n} selected', { n: selected.size }) : album ? t('Add to {album}', { album: album.name }) : ''}</h1>
</div>

{#if failed}
	<Unloaded why={failed} again={load} />
{:else if items === null}
	<p class="p-6 text-center text-muted">{t('Loading')}</p>
{:else if items.length === 0 && !more}
	<p class="p-6 text-center text-muted">{t('No photos yet')}</p>
{:else}
	<div class="pt-2">
		<PhotoTimeline {items} bind:selected picking dateOf={when} onopen={() => {}} onmenu={() => {}} />
	</div>
	{#if more}<p class="px-4 py-3 text-center text-xs text-muted" role="status">{t('Loading')}</p>{/if}
{/if}
{#if selected.size}
	<!-- Where the eye ends up after choosing, not in a corner (K1714). -->
	<button type="button" class="fixed bottom-6 left-1/2 z-40 flex h-12 -translate-x-1/2 items-center gap-2 rounded-full bg-accent px-6 font-medium text-accent-fg shadow-pop disabled:opacity-60" disabled={saving} onclick={add}>
		<Check size={18} /> {t('Add {n}', { n: selected.size })}
	</button>
{/if}
