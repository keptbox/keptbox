<script lang="ts">
	// Albums (K301, ADR 0034): mine and shared with me, as cards, a new one first; one of the Photos page's
	// tabs, as in the app.
	import { Check, LogOut, Plus, Trash2, UserPlus, Users } from '@lucide/svelte';
	import AlbumCover from '#lib/components/AlbumCover.svelte';
	import SelectionBar from '#lib/components/SelectionBar.svelte';
	import AlbumMembers from '#lib/components/AlbumMembers.svelte';
	import ShareAlbums from '#lib/components/ShareAlbums.svelte';
	import { albumsGoing, deferred } from '#lib/photoActions.svelte.ts';
	import { session } from '#lib/session.svelte.ts';
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { api, type Album, type AlbumMember, type Person } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import Loading from '#lib/components/Loading.svelte';
	import Unloaded from '#lib/components/Unloaded.svelte';
	import { toasts } from '#lib/toast.svelte.ts';
	import { prompt } from '#lib/components/Dialog.svelte';
	import MediaTabs from '#lib/components/MediaTabs.svelte';

	let albums = $state<Album[] | null>(null);
	let people = $state<Person[]>([]);
	let failed = $state<unknown>(null); // why there is no list to show
	// Several chosen with the box, or Ctrl and a click, and deleted (or left) together (K1734).
	let selected = $state(new Set<string>());
	const shown = $derived((albums ?? []).filter((a) => !albumsGoing.has(a.id)));
	const chosen = $derived(shown.filter((a) => selected.has(a.id)));
	function flip(id: string) {
		const next = new Set(selected);
		if (next.has(id)) next.delete(id);
		else next.add(id);
		selected = next;
	}
	// Mine are deleted, others' left: the photos stay either way; Undo within the toast's while (K1736).
	function deleteChosen() {
		const list = chosen;
		for (const a of list) albumsGoing.add(a.id);
		selected = new Set();
		deferred(
			list.length === 1 ? (list[0].mine ? t('Deleted “{name}”', { name: list[0].name }) : t('Left “{name}”', { name: list[0].name })) : t('{n} albums deleted', { n: list.length }),
			async () => {
				for (const a of list) {
					try {
						await (a.mine ? api.deleteAlbum(a.id) : api.leaveAlbum(a.id, session.me?.user.id ?? ''));
					} catch (e) {
						albumsGoing.delete(a.id); // still there: shown again
						toasts.error(e);
					}
				}
			},
			() => list.forEach((a) => albumsGoing.delete(a.id))
		);
	}

	// Shared from the bar (K7201): one of mine, its members; several, a person each of mine gets.
	let sharingOne = $state<{ album: Album; members: AlbumMember[] } | null>(null);
	let sharingMany = $state<{ albums: Album[]; skipped: number } | null>(null);
	async function shareChosen() {
		const mine = chosen.filter((a) => a.mine);
		const skipped = chosen.length - mine.length;
		selected = new Set();
		try {
			if (mine.length === 1) sharingOne = await api.album(mine[0].id);
			else sharingMany = { albums: mine, skipped };
		} catch (e) {
			toasts.error(e);
		}
	}
	async function reloadOne() {
		if (!sharingOne) return;
		try {
			sharingOne = await api.album(sharingOne.album.id);
		} catch (e) {
			toasts.error(e);
		}
	}
	async function shared() {
		sharingOne = sharingMany = null;
		albums = await api.albums().catch(() => albums); // "Shared with n" under each
	}

	async function load() {
		// The people in one's photos (K1711), first among the cards; nothing when the server finds no faces.
		api.people().then((got) => (people = got.items), () => {});
		try {
			albums = await api.albums();
			failed = null;
		} catch (e) {
			failed = e;
		}
	}
	onMount(load);

	async function create() {
		const name = (await prompt({ title: t('New album'), label: t('Name'), confirm: t('Create') }))?.trim();
		if (!name) return;
		try {
			const made = await api.createAlbum(name);
			goto(`/albums/${made.id}`);
		} catch (e) {
			toasts.error(e);
		}
	}

	const who = (a: Album) => (a.mine ? (a.members > 0 ? t('Shared with {n}', { n: a.members }) : '') : t('From {name}', { name: a.owner.display_name || a.owner.username }));
</script>

<svelte:head><title>{t('Albums')} · KeptBox</title></svelte:head>

<div class="flex h-14 shrink-0 items-center px-4 md:px-6">
	<h1 class="me-auto truncate text-lg font-semibold tracking-tight">{t('Albums')}</h1>
	<!-- A button, not a card among the albums (K1720): at the top on a computer, floating on a phone. -->
	<button type="button" class="flex h-9 items-center gap-2 rounded-md bg-accent px-3.5 font-medium text-accent-fg hover:bg-accent-hover max-sm:hidden" onclick={create}><Plus size={16} /> {t('New album')}</button>
</div>
<MediaTabs />
{#if selected.size > 0}
	<SelectionBar count={selected.size} total={shown.length} onclear={() => (selected = new Set())} onall={() => (selected = new Set(shown.map((a) => a.id)))}>
		{#if chosen.some((a) => a.mine)}
			<button type="button" class="flex h-10 items-center gap-2 rounded-md px-3 hover:bg-hover max-sm:px-2.5" aria-label={chosen.length === 1 ? t('Share album') : t('Share albums')} onclick={shareChosen}>
				<UserPlus size={16} />
				<span class="max-sm:hidden">{t('Share')}</span>
			</button>
		{/if}
		<button type="button" class="flex h-10 items-center gap-2 rounded-md px-3 text-danger hover:bg-hover max-sm:px-2.5" aria-label={chosen.every((a) => !a.mine) ? t('Leave album') : t('Delete')} onclick={deleteChosen}>
			{#if chosen.every((a) => !a.mine)}<LogOut size={16} />{:else}<Trash2 size={16} />{/if}
			<span class="max-sm:hidden">{chosen.every((a) => !a.mine) ? t('Leave album') : t('Delete')}</span>
		</button>
	</SelectionBar>
{/if}

{#if sharingOne}
	<AlbumMembers album={sharingOne.album} members={sharingOne.members} onchanged={reloadOne} onclose={shared} />
{/if}
{#if sharingMany}
	<ShareAlbums albums={sharingMany.albums} skipped={sharingMany.skipped} onclose={shared} />
{/if}

<ul class="grid grid-cols-2 gap-x-3 gap-y-5 px-4 pb-24 sm:grid-cols-3 md:px-6 lg:grid-cols-5 xl:grid-cols-6" aria-label={t('Albums')}>
	{#if people.length}
		<li>
			<a href="/albums/people" class="group block" data-people-card>
				<span class="grid aspect-square grid-cols-2 gap-2 rounded-xl bg-subtle p-2.5">
					{#each people.slice(0, 4) as p (p.id)}
						<img src={api.faceUrl(p.cover_face_id)} alt="" loading="lazy" class="aspect-square size-full rounded-full object-cover" />
					{/each}
				</span>
				<span class="mt-2 block truncate font-medium">{t('People')}</span>
				<span class="block truncate text-sm text-muted">{t('{n} people', { n: people.length })}</span>
			</a>
		</li>
	{/if}
	{#each shown as a (a.id)}
		{@const on = selected.has(a.id)}
		<li class="group relative">
			<a
				href={`/albums/${a.id}`}
				class="block"
				data-album={a.id}
				onclick={(e) => {
					if (selected.size > 0 || e.ctrlKey || e.metaKey) {
						e.preventDefault();
						flip(a.id);
					}
				}}
			>
				<span class={['block aspect-square overflow-hidden rounded-xl bg-subtle transition-transform', on && 'scale-95 ring-4 ring-accent']}>
					<AlbumCover album={a} class="transition-transform group-hover:scale-[1.02]" />
				</span>
				<span class="mt-2 block truncate font-medium">{a.name}</span>
				<span class="flex items-center gap-1 truncate text-sm text-muted">
					{#if !a.mine || a.members > 0}<Users size={13} class="shrink-0" />{/if}
					{[t('{n} items', { n: a.count }), who(a)].filter(Boolean).join(' · ')}
				</span>
			</a>
			<button type="button" role="checkbox" aria-checked={on} aria-label={t('Select {name}', { name: a.name })} class={['absolute start-2 top-2 grid size-6 place-items-center rounded-full border-2 border-white transition-opacity', on ? 'bg-accent opacity-100' : 'bg-black/30 opacity-0 group-hover:opacity-100 max-sm:opacity-100', selected.size > 0 && 'opacity-100']} onclick={() => flip(a.id)}>
				{#if on}<Check size={14} class="text-white" />{/if}
			</button>
		</li>
	{/each}
</ul>
{#if failed}
	<Unloaded why={failed} again={load} />
{:else if !albums}
	<Loading kind="cards" count={10} />
{:else if albums.length === 0 && people.length === 0}
	<div class="px-6 py-12 text-center">
		<p class="font-medium">{t('No albums yet')}</p>
		<p class="mt-1 text-sm text-muted">{t('Photos gathered by event, wherever they lie.')}</p>
	</div>
{/if}

<button type="button" aria-label={t('New album')} class="fixed end-4 bottom-6 z-30 flex h-14 items-center gap-2 rounded-full bg-accent px-5 font-medium text-accent-fg shadow-pop sm:hidden" onclick={create}><Plus size={20} /> {t('New album')}</button>
