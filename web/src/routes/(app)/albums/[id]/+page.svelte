<script lang="ts">
	// One album (K301, ADR 0034): its photos, through its own routes; who it is shared with; what whoever
	// looks may do there. One's own photos in it have everything Photos has (K1732); someone else's are only
	// seen and downloaded. Taking out and deleting the album say so with Undo (K1736).
	import { ChevronLeft, Download, EllipsisVertical, FolderOpen, ImageMinus, Plus, ImageUp, LogOut, Pencil, Trash2, UserPlus, Users } from '@lucide/svelte';
	import { onDestroy, untrack } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { staying } from '#lib/leaving.svelte.ts';
	import { api, albumSource, ApiError, type Album, type AlbumItem, type AlbumMember, type Node } from '#lib/api.ts';
	import { allTaken } from '#lib/pages.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import Loading from '#lib/components/Loading.svelte';
	import Unloaded from '#lib/components/Unloaded.svelte';
	import { session } from '#lib/session.svelte.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import { confirm, prompt } from '#lib/components/Dialog.svelte';
	import AlbumMembers from '#lib/components/AlbumMembers.svelte';
	import Menu, { type MenuItem } from '#lib/components/Menu.svelte';
	import MediaTabs from '#lib/components/MediaTabs.svelte';
	import PhotoTimeline from '#lib/components/PhotoTimeline.svelte';
	import PhotoLevels from '#lib/components/PhotoLevels.svelte';
	import PhotoSize, { ctrlWheel } from '#lib/components/PhotoSize.svelte';
	import { fileView, PHOTO_SIZES } from '#lib/view.svelte.ts';
	import SelectionBar from '#lib/components/SelectionBar.svelte';
	import Viewer from '#lib/components/Viewer.svelte';
	import PhotoBar from '#lib/components/PhotoBar.svelte';
	import { albumsGoing, deferred, photoMenu } from '#lib/photoActions.svelte.ts';

	const id = $derived(page.params.id!);
	const source = $derived(albumSource(id));
	let album = $state<Album | null>(null);
	let members = $state<AlbumMember[]>([]);
	let items = $state<AlbumItem[] | null>(null);
	let failed = $state<unknown>(null); // why there is no list to show
	let selected = $state(new Set<string>());
	let viewerId = $state<string | null>(null);
	let sharing = $state(false);
	let menu = $state<{ x: number; y: number; items: MenuItem[] } | null>(null);

	let loads = 0;
	onDestroy(() => loads++); // left: an answer that comes now sends nobody anywhere
	async function load() {
		const mine = ++loads, of = id;
		try {
			const [got, list] = await Promise.all([
				api.album(of),
				// By when they were taken, as on Photos (K1713); the first ones at once (ADR 0052).
				allTaken([of], api.albumItems, items ? undefined : (some) => mine === loads && (items = some), () => mine === loads)
			]);
			if (mine !== loads || !list) return;
			album = got.album;
			members = got.members;
			items = list;
			failed = null;
			selected = new Set([...selected].filter((x) => items!.some((n) => n.id === x)));
		} catch (e) {
			if (mine !== loads) return; // of an album left behind
			if (e instanceof ApiError && (e.status === 404 || e.status === 403)) {
				toasts.error(e);
				goto('/albums'); // gone, or no longer shared with me
			} else if (album && items) toasts.error(e);
			else failed = e;
		}
	}
	$effect(() => {
		void id;
		untrack(() => {
			items = failed = album = null;
			load();
		});
	});

	// Mine to take out: what I put in, or anything in my own album.
	const mayRemove = (n: AlbumItem) => !!album?.mine || n.mine;
	const chosen = $derived((items ?? []).filter((n) => selected.has(n.id)));
	// Two names at most, the rest as a number: all of them, and what each may do, are in ⋮ (the owner, 2026-12-23).
	const names = $derived(members.slice(0, 2).map((m) => m.display_name || m.username).join(', ') + (members.length > 2 ? ` +${members.length - 2}` : ''));
	const who = $derived(album ? (album.mine ? (members.length ? t('Shared with {names}', { names }) : t('Only you')) : t('From {name}', { name: album.owner.display_name || album.owner.username })) : '');

	// Out of the album at once, the photos staying where they are; Undo within the toast's while.
	function remove(list = chosen) {
		const out = list.filter(mayRemove);
		if (!out.length || !items) return;
		const album = id, gone = new Set(out.map((n) => n.id));
		items = items.filter((n) => !gone.has(n.id));
		selected = new Set();
		deferred(
			out.length === 1 ? t('Removed “{name}” from the album', { name: out[0].name }) : t('Removed {n} from the album', { n: out.length }),
			async () => {
				await api.removeManyFromAlbum(album, out); // in one request (K1774)
			},
			load
		);
	}

	async function makeCover() {
		try {
			await api.updateAlbum(id, { cover_id: chosen[0].id });
			selected = new Set();
			toasts.success(t('The cover is changed'));
			await load();
		} catch (e) {
			toasts.error(e);
		}
	}

	async function rename() {
		const name = (await prompt({ title: t('Rename album'), label: t('Name'), value: album?.name ?? '', confirm: t('Rename') }))?.trim();
		if (!name || name === album?.name) return;
		try {
			album = await api.updateAlbum(id, { name });
		} catch (e) {
			toasts.error(e);
		}
	}

	// Only the album goes, every photo staying; Undo within the toast's while (K1736).
	function destroy() {
		const gone = id, name = album?.name ?? '';
		albumsGoing.add(gone);
		goto('/albums');
		deferred(
			t('Deleted “{name}”', { name }),
			() => api.deleteAlbum(gone).catch((e) => (albumsGoing.delete(gone), Promise.reject(e))), // gone for good: stays out of lists
			() => albumsGoing.delete(gone)
		);
	}

	async function leave() {
		if (!(await confirm({ title: t('Leave “{name}”?', { name: album?.name ?? '' }), body: t('The photos you put in leave it with you.'), confirm: t('Leave') }))) return;
		try {
			await api.leaveAlbum(id, session.me?.user.id ?? '');
			goto('/albums');
		} catch (e) {
			toasts.error(e);
		}
	}

	function fetchUrl(url: string, name = '') {
		const a = document.createElement('a');
		a.href = url;
		a.download = name;
		a.click();
	}
	// One's own, all of what is chosen: then Photos' actions apply (K1732).
	const own = $derived(chosen.length > 0 && chosen.every((n) => n.mine));
	const done = () => ((selected = new Set()), load());
	function albumOwn(list: AlbumItem[]): MenuItem[] {
		const out: MenuItem[] = [];
		if (album?.mine && list.length === 1) out.push({ label: t('Make it the cover'), icon: ImageUp, action: () => ((selected = new Set([list[0].id])), makeCover()) });
		if (list.some(mayRemove)) out.push({ label: t('Remove from album'), icon: ImageMinus, action: () => remove(list) });
		return out;
	}

	// Through the album: someone else's too (ADR 0034); several of one's own as one zip.
	function download(list: Node[]) {
		if (list.length === 1) return fetchUrl(source.contentUrl(list[0].id, true), list[0].name);
		const own = list.filter((n) => (n as AlbumItem).mine);
		if (own.length) fetchUrl(api.zipUrl(own.map((n) => n.id)));
	}

	// A right click on a photo, or ⋮ on one chosen: what Photos offers, and the album's own (K1725).
	function tileMenu(n: Node, x: number, y: number) {
		menu = { x, y, items: menuFor([n as AlbumItem]) };
	}
	function menuFor(list: AlbumItem[]): MenuItem[] {
		if (list.every((n) => n.mine)) return photoMenu(list, done, albumOwn(list));
		return [{ label: t('Download'), icon: Download, action: () => download(list) }, ...albumOwn(list)];
	}

	function more(e: MouseEvent) {
		const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
		menu = {
			x: r.right,
			y: r.bottom + 4,
			items: album?.mine
				? [
						...(members.length ? [{ label: t('Who is in this album'), icon: Users, action: () => (sharing = true) }] : []),
						{ label: t('Rename album'), icon: Pencil, action: rename },
						{ separator: true },
						{ label: t('Delete album'), icon: Trash2, danger: true, action: destroy }
					]
				: [{ label: t('Who is in this album'), icon: Users, action: () => (sharing = true) }, { separator: true }, { label: t('Leave album'), icon: LogOut, danger: true, action: leave }]
		};
	}
</script>

<svelte:head><title>{album?.name ?? t('Albums')} · KeptBox</title></svelte:head>

<!-- It stays while the photos go by, so that day, month and year are at hand wherever one is (the owner, 2026-12-23). -->
<div class="sticky top-0 z-20 flex h-14 shrink-0 items-center gap-1 bg-bg px-2 md:px-4">
	<a href="/albums" class="grid size-9 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Albums')}><ChevronLeft size={20} /></a>
	<div class="min-w-0 flex-1">
		<h1 class="truncate text-lg font-semibold tracking-tight">{album?.name ?? ''}</h1>
	</div>
	<PhotoLevels />
	<PhotoSize />
	{#if album?.can_add}
		<a href={`/albums/${id}/add`} class="flex h-9 items-center gap-2 rounded-md px-3 hover:bg-hover max-sm:px-2.5" aria-label={t('Add')}><Plus size={16} class="text-muted" /> <span class="max-sm:hidden">{t('Add')}</span></a>
	{/if}
	{#if album?.mine}
		<button type="button" class="flex h-9 items-center gap-2 rounded-md px-3 hover:bg-hover max-sm:px-2.5" aria-label={t('Share album')} onclick={() => (sharing = true)}><UserPlus size={16} class="text-muted" /> <span class="max-sm:hidden">{t('Share album')}</span></button>
	{/if}
	<button type="button" class="grid size-9 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('More actions')} onclick={more}><EllipsisVertical size={18} /></button>
</div>
<MediaTabs />
<!-- Over the tabs, where Photos has it: under a line of text it covered both (K1725). -->
{#if album && items}
	{#if selected.size > 0}
		<SelectionBar count={selected.size} total={items.length} onclear={() => (selected = new Set())} onall={() => (selected = new Set(items!.map((n) => n.id)))} onmore={(x, y) => (menu = { x, y, items: menuFor(chosen) })}>
			{#if own}
				<PhotoBar {chosen} after={done} />
			{:else}
				<button type="button" aria-label={t('Download')} class="flex h-10 items-center gap-2 rounded-md px-3 hover:bg-hover max-sm:px-2.5" onclick={() => download(chosen)}><Download size={16} class="text-muted" /> <span class="max-sm:hidden">{t('Download')}</span></button>
			{/if}
			{#if chosen.some(mayRemove)}
				<button type="button" class="flex h-10 items-center gap-2 rounded-md px-3 hover:bg-hover max-sm:px-2.5" aria-label={t('Remove from album')} onclick={() => remove()}><ImageMinus size={16} class="text-muted" /> <span class="max-lg:hidden">{t('Remove from album')}</span></button>
			{/if}
		</SelectionBar>
	{/if}
{/if}
{#if failed}
	<Unloaded why={failed} again={load} />
{:else if !album || !items}
	<Loading kind="photos" count={18} />
{:else}
	<p class="px-4 pb-3 text-sm text-muted md:px-6">{[t('{n} items', { n: items.length }), who].join(' · ')}</p>
	{#if items.length === 0}
		<div class="px-6 py-16 text-center">
			<p class="font-medium">{t('Nothing in it yet')}</p>
			{#if album.can_add}<p class="mt-1 text-sm text-muted">{t('Add photos and videos here, or choose them on Photos and add them to this album.')}</p>{/if}
		</div>
	{:else}
		<div use:ctrlWheel>
			<PhotoTimeline items={staying(items)} {source} bind:selected tile={PHOTO_SIZES[fileView.photoSize]} dateOf={(n) => n.taken_at || n.mtime} onopen={(n) => (viewerId = n.id)} onmenu={tileMenu} />
		</div>
	{/if}
{/if}

{#if viewerId && items}
	<Viewer files={items} id={viewerId} {source} onclose={() => (viewerId = null)} onnavigate={(next) => (viewerId = next)} />
{/if}
{#if sharing && album}
	<AlbumMembers {album} {members} onchanged={load} onclose={() => (sharing = false)} />
{/if}
{#if menu}
	<Menu items={menu.items} x={menu.x} y={menu.y} onclose={() => (menu = null)} />
{/if}
