<script lang="ts">
	// Music (ADR 0077): the songs, albums, artists and folders of all the music files, as the app's Music page has them.
	import { page } from '$app/state';
	import { ArrowLeft, Disc3, Folder, LogOut, MicVocal, Music, Pencil, Play, Plus, Search, SearchX, Shuffle, Trash2 } from '@lucide/svelte';
	import { onDestroy } from 'svelte';
	import { goto } from '$app/navigation';
	import { api, type Album, type Node } from '#lib/api.ts';
	import { onFilesChanged } from '#lib/events.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { allTaken } from '#lib/pages.ts';
	import { albumsGoing, deferred, photoMenu } from '#lib/photoActions.svelte.ts';
	import { session } from '#lib/session.svelte.ts';
	import { player } from '#lib/player.svelte.ts';
	import { albumOf, albumsOf, arranged, artistsOf, byArtist, foldersOf, pick, plain, type SongGroup, type SongSort } from '#lib/songs.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import { fileView } from '#lib/view.svelte.ts';
	import AlbumCover from './AlbumCover.svelte';
	import { confirm, prompt } from './Dialog.svelte';
	import EmptyState from './EmptyState.svelte';
	import Loading from './Loading.svelte';
	import Unloaded from './Unloaded.svelte';
	import Menu, { type MenuItem } from './Menu.svelte';
	import OwnSongs from './OwnSongs.svelte';
	import PhotoBar from './PhotoBar.svelte';
	import SelectionBar from './SelectionBar.svelte';
	import SongCover from './SongCover.svelte';
	import SongRow from './SongRow.svelte';

	let { part }: { part: 'songs' | 'albums' | 'artists' | 'folders' } = $props();

	const sortKey = 'kept-songs-sort';
	const sorts: [SongSort, string][] = [
		['title', 'By name'],
		['artist', 'By artist'],
		['album', 'By album'],
		['new', 'Newest first']
	];
	function keptSort(): SongSort {
		try {
			const had = localStorage.getItem(sortKey);
			if (sorts.some(([k]) => k === had)) return had as SongSort;
		} catch {}
		return 'title';
	}

	let all = $state.raw<Node[] | null>(null);
	let arriving = $state(false);
	let failed = $state<unknown>(null); // why there is no list to show
	let query = $state('');
	let sort = $state<SongSort>(keptSort());
	let menu = $state<{ x: number; y: number; items: MenuItem[] } | null>(null);
	const words = $derived({ various: t('Various artists'), unknownArtist: t('Unknown artist'), unknownAlbum: t('Unknown album'), count });
	const songs = $derived(pick(all ?? [], query, sort));
	const groups = $derived(part === 'songs' ? [] : arranged((part === 'albums' ? albumsOf : part === 'artists' ? artistsOf : foldersOf)(songs, words), sort));
	const openKey = $derived(page.url.searchParams.get('of'));
	// From the player: the album or the artist of one song, which may lie in a folder left out of Music.
	const songId = $derived(page.url.searchParams.get('song'));
	const song = $derived(songId ? (all?.find((n) => n.id === songId) ?? player.queue.find((n) => n.id === songId)) : undefined);
	const open = $derived(song && part === 'albums' ? albumOf(songs, song, words) : song && part === 'artists' ? byArtist(songs, song, words) : openKey === null ? undefined : groups.find((g) => g.key === openKey));
	const list = $derived(open ? open.songs : songs);
	const icons = { songs: undefined, albums: undefined, artists: MicVocal, folders: Folder }; // none: a record
	const numbered = $derived(part === 'albums' && !!open?.songs.some((n) => n.song?.track));

	function count(n: number): string {
		return n === 1 ? t('1 song') : t('{n} songs', { n: n.toLocaleString() });
	}

	// The albums people made, before those the files name (ADR 0094).
	let made = $state.raw<Album[]>([]);
	const own = $derived(made.filter((a) => !albumsGoing.has(a.id) && plain(query).split(/\s+/).every((w) => plain(a.name).includes(w))));
	const ownId = $derived(part === 'albums' ? page.url.searchParams.get('own') : null);
	const ownAddress = (id: string) => `/type/audio?part=albums&own=${id}`;
	const loadOwn = () => api.albums('music').then((l) => void (made = l), () => {});
	async function newAlbum(of?: SongGroup) {
		const name = (await prompt({ title: t('New album'), label: t('Name'), value: of?.name ?? '', confirm: t('Create') }))?.trim();
		if (!name) return;
		const ids = of?.songs.map((n) => n.id) ?? [];
		try {
			const a = await api.createAlbum(name, ids.slice(0, 1000), 'music');
			for (let i = 1000; i < ids.length; i += 1000) await api.addToAlbum(a.id, ids.slice(i, i + 1000));
			loadOwn();
			goto(ownAddress(a.id));
		} catch (e) {
			toasts.error(e);
		}
	}

	// What can be done with an album right where it stands: a click with the right button, or holding it.
	function ownMenu(e: MouseEvent, a: Album) {
		e.preventDefault();
		menu = {
			x: e.clientX,
			y: e.clientY,
			items: a.mine
				? [{ label: t('Rename album'), icon: Pencil, action: () => rename(a) }, { separator: true }, { label: t('Delete album'), icon: Trash2, danger: true, action: () => destroy(a) }]
				: [{ label: t('Leave album'), icon: LogOut, danger: true, action: () => leave(a) }]
		};
	}
	// One the files themselves name is written in each of them: one of one's own is made of it, to change that.
	function groupMenu(e: MouseEvent, g: SongGroup) {
		if (part !== 'albums') return;
		e.preventDefault();
		menu = { x: e.clientX, y: e.clientY, items: [{ label: t('Play'), icon: Play, action: () => player.playAll(g.songs, false) }, { label: t('Make it an album of your own'), icon: Disc3, action: () => newAlbum(g) }] };
	}
	async function rename(a: Album) {
		const name = (await prompt({ title: t('Rename album'), label: t('Name'), value: a.name, confirm: t('Rename') }))?.trim();
		if (!name || name === a.name) return;
		await api.updateAlbum(a.id, { name }).catch((e) => toasts.error(e));
		loadOwn();
	}
	function destroy(a: Album) {
		albumsGoing.add(a.id);
		deferred(
			t('Deleted “{name}”', { name: a.name }),
			() => api.deleteAlbum(a.id).then(loadOwn, (e) => (albumsGoing.delete(a.id), Promise.reject(e))),
			() => albumsGoing.delete(a.id)
		);
	}
	async function leave(a: Album) {
		if (!(await confirm({ title: t('Leave “{name}”?', { name: a.name }), body: t('The songs you put in leave it with you.'), confirm: t('Leave') }))) return;
		await api.leaveAlbum(a.id, session.me?.user.id ?? '').catch((e) => toasts.error(e));
		loadOwn();
	}

	// Several songs chosen: what is done with photos chosen is done with them.
	let selected = $state.raw(new Set<string>());
	let lastChosen = -1;
	const chosen = $derived(selected.size ? list.filter((n) => selected.has(n.id)) : []);
	function choose1(i: number, range: boolean) {
		const next = new Set(selected), on = !next.has(list[i].id);
		const [a, b] = range && lastChosen >= 0 ? [Math.min(i, lastChosen), Math.max(i, lastChosen)] : [i, i];
		for (const n of list.slice(a, b + 1)) if (on) next.add(n.id); else next.delete(n.id);
		selected = next;
		lastChosen = i;
	}
	const clear = () => ((selected = new Set()), (lastChosen = -1));
	const done = () => (clear(), load());

	let loads = 0;
	async function load() {
		const mine = ++loads;
		const first = all === null;
		loadOwn();
		try {
			const got = await allTaken(['audio'], (type, offset, limit) => api.browsePage({ type, sort: 'date', ...fileView.listFilter }, offset, limit), first ? (some) => { all = some; arriving = true; } : undefined, () => mine === loads);
			if (!got) return;
			all = got;
			failed = null;
		} catch (e) {
			if (mine !== loads) return;
			if (all) toasts.error(e);
			else failed = e;
		} finally {
			if (mine === loads) arriving = false;
		}
	}
	load();
	export const reload = load;
	onDestroy(onFilesChanged(load));

	// Rows are drawn as the end comes near: thousands at once would be felt.
	let drawn = $state(150);
	$effect(() => {
		void [part, openKey, query, sort];
		drawn = 150;
		clear();
	});
	function more(el: HTMLElement) {
		const watcher = new IntersectionObserver(([seen]) => seen.isIntersecting && (drawn += 300), { root: el.closest('main'), rootMargin: '1500px 0px' });
		watcher.observe(el);
		return { destroy: () => watcher.disconnect() };
	}

	const address = (g?: SongGroup) => `/type/audio?part=${part}${g ? `&of=${encodeURIComponent(g.key)}` : ''}`;
	function choose(e: Event & { currentTarget: HTMLSelectElement }) {
		sort = e.currentTarget.value as SongSort;
		try {
			localStorage.setItem(sortKey, sort);
		} catch {}
	}
	function showMenu(n: Node, x: number, y: number) {
		menu = { x, y, items: selected.has(n.id) && selected.size > 1 ? photoMenu(chosen, done) : photoMenu([n], load) };
	}
</script>

{#snippet playButtons()}
	<button type="button" class="flex h-9 items-center gap-2 rounded-full bg-accent px-4 text-sm font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-40" disabled={!list.length} onclick={() => player.playAll(list, false)}><Play size={16} />{t('Play')}</button>
	<button type="button" class="flex h-9 items-center gap-2 rounded-full border border-line px-4 text-sm font-medium hover:bg-hover disabled:opacity-40" disabled={!list.length} onclick={() => player.playAll(list, true)}><Shuffle size={16} />{t('Shuffle')}</button>
{/snippet}

{#if ownId}
	{#key ownId}<OwnSongs id={ownId} {all} unread={failed} again={load} onchanged={loadOwn} />{/key}
{:else if failed}
	<Unloaded why={failed} again={load} />
{:else if all === null}
	<Loading kind="rows" count={10} />
{:else if all.length === 0 && !open}
	<EmptyState icon={Music} title={t('No music yet')} body={t('Songs in your files are shown here, by album and artist.')} />
{:else}
	{#if selected.size}
		<SelectionBar inline count={selected.size} total={list.length} onclear={clear} onall={() => (selected = new Set(list.map((n) => n.id)))} onmore={(x, y) => (menu = { x, y, items: photoMenu(chosen, done) })}>
			<PhotoBar {chosen} after={done} />
		</SelectionBar>
	{:else if open}
		<div class="flex items-center gap-4 px-4 pb-4 md:gap-6 md:px-6">
			<SongCover node={open.cover} icon={icons[part]} name={open.name} class="size-28 rounded-xl md:size-40" size={768} />
			<div class="min-w-0">
				<a href={address()} class="mb-1 inline-flex items-center gap-1 text-sm text-muted hover:text-fg"><ArrowLeft size={14} class="rtl:rotate-180" />{t(part === 'albums' ? 'Albums' : part === 'artists' ? 'Artists' : 'Folders')}</a>
				<h2 class="line-clamp-2 text-xl font-semibold tracking-tight md:text-2xl">{open.name || t('My files')}</h2>
				{#if part === 'albums' && open.line}<p class="truncate">{open.line}</p>{/if}
				<p class="mb-3 text-sm text-muted">{count(open.songs.length)}{part === 'albums' && open.year ? ` · ${open.year}` : ''}</p>
				<div class="flex flex-wrap gap-2">{@render playButtons()}</div>
			</div>
		</div>
	{:else}
		<div class="flex flex-wrap items-center gap-2 px-4 pb-3 md:px-6">
			{#if part === 'songs'}
				{@render playButtons()}
			{:else if part === 'albums'}
				<button type="button" class="flex h-9 items-center gap-2 rounded-full bg-accent px-4 text-sm font-medium text-accent-fg hover:bg-accent-hover" onclick={() => newAlbum()}><Plus size={16} />{t('New album')}</button>
			{/if}
			<span class="me-auto text-sm text-muted" role="status">{part === 'songs' ? count(songs.length) : ''}{arriving ? ` · ${t('Loading more…')}` : ''}</span>
			<label class="flex h-9 min-w-0 items-center gap-2 rounded-md border border-line px-2.5 focus-within:border-accent max-sm:order-last max-sm:w-full">
				<Search size={16} class="shrink-0 text-muted" />
				<input type="search" bind:value={query} aria-label={t('Song, artist or album')} placeholder={t('Song, artist or album')} class="w-full min-w-0 bg-transparent text-sm outline-none sm:w-52" />
			</label>
			<select aria-label={t('Sort by')} class="h-9 rounded-md border border-line bg-bg px-2 text-sm" value={sort} onchange={choose}>
				{#each sorts as [key, label] (key)}<option value={key}>{t(label)}</option>{/each}
			</select>
		</div>
	{/if}

	{#if !songs.length && !open && !(part === 'albums' && own.length)}
		<EmptyState icon={SearchX} title={t('Nothing found')} body="" />
	{:else if part === 'songs' || open}
		<ul class="px-2 pb-6 md:px-4" aria-label={t('Songs')}>
			{#each list.slice(0, drawn) as n, i (n.id)}
				<SongRow node={n} {numbered} chosen={selected.has(n.id)} choosing={selected.size > 0} onplay={() => player.play(list, n.id)} onchoose={(range) => choose1(i, range)} onmenu={(x, y) => showMenu(n, x, y)} />
			{/each}
		</ul>
		{#if list.length > drawn}{#key drawn}<div use:more class="h-px"></div>{/key}{/if}
	{:else if part === 'folders'}
		<ul class="px-2 pb-6 md:px-4">
			{#each groups.slice(0, drawn) as g (g.key)}
				<li><a href={address(g)} class="flex items-center gap-3 rounded-lg px-2 py-2 hover:bg-hover"><Folder size={26} class="shrink-0 text-accent" /><span class="min-w-0"><span class="block truncate font-medium">{g.name || t('My files')}</span><span class="block text-sm text-muted">{g.line}</span></span></a></li>
			{/each}
		</ul>
		{#if groups.length > drawn}{#key drawn}<div use:more class="h-px"></div>{/key}{/if}
	{:else}
		<ul class="grid grid-cols-[repeat(auto-fill,minmax(min(10rem,42vw),1fr))] gap-4 px-4 pb-6 md:gap-5 md:px-6">
			{#if part === 'albums'}
				{#each own as a (a.id)}
					<li class="min-w-0" data-own-album>
						<a href={ownAddress(a.id)} class="block" oncontextmenu={(e) => ownMenu(e, a)}>
							<span class="block aspect-square w-full overflow-hidden rounded-xl"><AlbumCover album={a}>{#snippet empty()}<SongCover name={a.name} class="size-full" />{/snippet}</AlbumCover></span>
							<span class="mt-2 block truncate font-medium">{a.name}</span>
							<span class="block truncate text-sm text-muted">{a.mine ? count(a.count) : t('From {name}', { name: a.owner.display_name || a.owner.username })}</span>
						</a>
					</li>
				{/each}
			{/if}
			{#each groups.slice(0, drawn) as g (g.key)}
				<li class="group relative min-w-0">
					<a href={address(g)} class="block" oncontextmenu={(e) => groupMenu(e, g)}>
						<SongCover node={g.cover} icon={icons[part]} name={g.name} class="aspect-square w-full rounded-xl" size={768} />
						<span class="mt-2 block truncate font-medium">{g.name}</span>
						<span class="block truncate text-sm text-muted">{g.line}</span>
					</a>
					<button type="button" aria-label={t('Play {name}', { name: g.name })} class="absolute end-2 bottom-14 grid size-11 place-items-center rounded-full bg-accent text-accent-fg opacity-0 shadow-lg transition-opacity group-hover:opacity-100 focus-visible:opacity-100 [@media(pointer:coarse)]:hidden" onclick={() => player.playAll(g.songs, false)}><Play size={20} /></button>
				</li>
			{/each}
		</ul>
		{#if groups.length > drawn}{#key drawn}<div use:more class="h-px"></div>{/key}{/if}
	{/if}
{/if}

{#if menu}<Menu {...menu} onclose={() => (menu = null)} />{/if}
