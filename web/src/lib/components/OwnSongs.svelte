<script lang="ts">
	// An album of songs one made, or that someone shared (ADR 0094): played, filled, put in order, shared.
	import { ArrowDown, ArrowLeft, ArrowUp, Ellipsis, ListMinus, LogOut, Music, Pencil, Play, Plus, Shuffle, Trash2, UserPlus, Users } from '@lucide/svelte';
	import { onDestroy, untrack } from 'svelte';
	import { goto } from '$app/navigation';
	import { api, ApiError, type Album, type AlbumItem, type AlbumMember, type Node } from '#lib/api.ts';
	import { onFilesChanged } from '#lib/events.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { allTaken } from '#lib/pages.ts';
	import { albumsGoing, deferred, photoMenu } from '#lib/photoActions.svelte.ts';
	import { player } from '#lib/player.svelte.ts';
	import { session } from '#lib/session.svelte.ts';
	import { moved, songTitle } from '#lib/songs.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import AddSongs from './AddSongs.svelte';
	import AlbumCover from './AlbumCover.svelte';
	import AlbumMembers from './AlbumMembers.svelte';
	import { confirm, prompt } from './Dialog.svelte';
	import EmptyState from './EmptyState.svelte';
	import Loading from './Loading.svelte';
	import Unloaded from './Unloaded.svelte';
	import Menu, { type MenuItem } from './Menu.svelte';
	import SongCover from './SongCover.svelte';
	import SongRow from './SongRow.svelte';

	let { id, all, unread = null, again = () => {}, onchanged }: { id: string; all: Node[] | null; unread?: unknown; again?: () => unknown; onchanged: () => void } = $props(); // unread: why all is not here
	const back = '/type/audio?part=albums';

	let album = $state.raw<Album | null>(null);
	let members = $state.raw<AlbumMember[]>([]);
	let songs = $state.raw<AlbumItem[] | null>(null);
	let failed = $state<unknown>(null); // why there is no list to show
	let menu = $state<{ x: number; y: number; items: MenuItem[] } | null>(null);
	let sharing = $state(false);
	let adding = $state(false);
	let drawn = $state(200);

	let loads = 0;
	onDestroy(() => loads++); // left: an answer that comes now sends nobody anywhere
	async function load() {
		const mine = ++loads, of = id;
		try {
			const [got, list] = await Promise.all([api.album(of), allTaken([of], api.albumItems, undefined, () => mine === loads)]);
			if (mine !== loads || !list) return;
			album = got.album;
			members = got.members;
			songs = list.map((n) => ({ ...n, album: of }));
			failed = null;
		} catch (e) {
			if (mine !== loads) return;
			if (e instanceof ApiError && (e.status === 404 || e.status === 403)) {
				toasts.error(e);
				goto(back); // gone, or no longer shared with me
			} else if (songs) toasts.error(e);
			else failed = e;
		}
	}
	$effect(() => {
		void id;
		untrack(() => {
			songs = failed = null;
			load();
		});
	});
	onDestroy(onFilesChanged(load));
	const changed = () => (load(), onchanged());
	const who = (a: Album) => (a.mine ? (members.length ? t('Shared with {names}', { names: members.map((m) => m.display_name || m.username).join(', ') }) : '') : t('From {name}', { name: a.owner.display_name || a.owner.username }));

	async function put(ids: string[]) {
		adding = false;
		try {
			await api.addToAlbum(id, ids);
			changed();
		} catch (e) {
			toasts.error(e);
		}
	}

	// Seen at its new place at once; as it was if the server does not take it.
	async function place(from: number, to: number) {
		if (!songs || from === to || to < 0 || to >= songs.length) return;
		songs = moved(songs, from, to);
		try {
			await api.arrangeAlbum(id, songs.map((n) => n.id));
		} catch (e) {
			toasts.error(e);
			load();
		}
	}
	let from = $state(-1);
	let over = $state(-1);
	function drop() {
		const [a, b] = [from, over];
		from = over = -1;
		if (a >= 0 && b >= 0) place(a, b);
	}

	function out(n: AlbumItem) {
		const of = id;
		songs = songs!.filter((x) => x.id !== n.id);
		deferred(t('Removed “{name}” from the album', { name: songTitle(n) }), () => api.removeManyFromAlbum(of, [n]).then(onchanged), load);
	}

	function songMenu(n: AlbumItem, i: number, x: number, y: number) {
		const extra: MenuItem[] = [];
		if (album?.mine && i > 0) extra.push({ label: t('Move up'), icon: ArrowUp, action: () => place(i, i - 1) });
		if (album?.mine && i < songs!.length - 1) extra.push({ label: t('Move down'), icon: ArrowDown, action: () => place(i, i + 1) });
		if (album?.mine || n.mine) extra.push({ label: t('Remove from album'), icon: ListMinus, action: () => out(n) });
		const items = n.mine ? photoMenu([n], changed, extra) : extra;
		if (items.length) menu = { x, y, items };
	}

	async function rename() {
		const name = (await prompt({ title: t('Rename album'), label: t('Name'), value: album?.name ?? '', confirm: t('Rename') }))?.trim();
		if (!name || name === album?.name) return;
		try {
			album = await api.updateAlbum(id, { name });
			onchanged();
		} catch (e) {
			toasts.error(e);
		}
	}

	// Only the album goes, every song staying; Undo within the toast's while.
	function destroy() {
		const gone = id, name = album?.name ?? '';
		albumsGoing.add(gone);
		goto(back);
		deferred(
			t('Deleted “{name}”', { name }),
			() => api.deleteAlbum(gone).catch((e) => (albumsGoing.delete(gone), Promise.reject(e))),
			() => albumsGoing.delete(gone)
		);
	}

	async function leave() {
		if (!(await confirm({ title: t('Leave “{name}”?', { name: album?.name ?? '' }), body: t('The songs you put in leave it with you.'), confirm: t('Leave') }))) return;
		try {
			await api.leaveAlbum(id, session.me?.user.id ?? '');
			onchanged();
			goto(back);
		} catch (e) {
			toasts.error(e);
		}
	}

	function more(e: MouseEvent) {
		const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
		menu = {
			x: r.left,
			y: r.bottom + 4,
			items: album?.mine
				? [{ label: t('Rename album'), icon: Pencil, action: rename }, { separator: true }, { label: t('Delete album'), icon: Trash2, danger: true, action: destroy }]
				: [{ label: t('Who is in this album'), icon: Users, action: () => (sharing = true) }, { separator: true }, { label: t('Leave album'), icon: LogOut, danger: true, action: leave }]
		};
	}
	const round = 'grid size-9 place-items-center rounded-full border border-line text-muted hover:bg-hover hover:text-fg';
</script>

{#if failed}
	<Unloaded why={failed} again={load} />
{:else if !album || !songs}
	<Loading kind="rows" count={8} />
{:else}
	<div class="flex items-center gap-4 px-4 pb-4 md:gap-6 md:px-6">
		<span class="size-28 shrink-0 overflow-hidden rounded-xl md:size-40">
			<AlbumCover {album} size={768}>{#snippet empty()}<SongCover name={album?.name ?? ''} class="size-full" />{/snippet}</AlbumCover>
		</span>
		<div class="min-w-0">
			<a href={back} class="mb-1 inline-flex items-center gap-1 text-sm text-muted hover:text-fg"><ArrowLeft size={14} class="rtl:rotate-180" />{t('Albums')}</a>
			<h2 class="line-clamp-2 text-xl font-semibold tracking-tight md:text-2xl">{album.name}</h2>
			<p class="mb-3 text-sm text-muted">{[songs.length === 1 ? t('1 song') : t('{n} songs', { n: songs.length.toLocaleString() }), who(album)].filter(Boolean).join(' · ')}</p>
			<div class="flex flex-wrap items-center gap-2">
				<button type="button" class="flex h-9 items-center gap-2 rounded-full bg-accent px-4 text-sm font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-40" disabled={!songs.length} onclick={() => player.playAll(songs!, false)}><Play size={16} />{t('Play')}</button>
				<button type="button" class="flex h-9 items-center gap-2 rounded-full border border-line px-4 text-sm font-medium hover:bg-hover disabled:opacity-40" disabled={!songs.length} onclick={() => player.playAll(songs!, true)}><Shuffle size={16} />{t('Shuffle')}</button>
				{#if album.can_add}<button type="button" class={round} aria-label={t('Add songs')} title={t('Add songs')} onclick={() => (adding = true)}><Plus size={18} /></button>{/if}
				{#if album.mine}<button type="button" class={round} aria-label={t('Share album')} title={t('Share album')} onclick={() => (sharing = true)}><UserPlus size={17} /></button>{/if}
				<button type="button" class={round} aria-label={t('More actions')} title={t('More actions')} onclick={more}><Ellipsis size={18} /></button>
			</div>
		</div>
	</div>
	{#if songs.length}
		<ul class="px-2 pb-6 md:px-4" aria-label={t('Songs')}>
			{#each songs.slice(0, drawn) as n, i (n.id)}
				<SongRow
					node={n}
					onplay={() => player.play(songs!, n.id)}
					onmenu={(x, y) => songMenu(n, i, x, y)}
					ongrab={album.mine && songs.length > 1 ? () => (from = i) : undefined}
					onover={from >= 0 ? () => (over = i) : undefined}
					ondropped={drop}
					mark={from >= 0 && over === i && over !== from ? (over < from ? 'above' : 'below') : null}
				/>
			{/each}
		</ul>
		{#if songs.length > drawn}<button type="button" class="mx-auto mb-6 block rounded-md px-4 py-2 text-sm text-accent hover:bg-hover" onclick={() => (drawn += 500)}>{t('Show more ({n} left)', { n: (songs.length - drawn).toLocaleString() })}</button>{/if}
	{:else}
		<EmptyState icon={Music} title={t('No songs in it yet.')} body="" />
	{/if}
{/if}

<svelte:window ondragend={() => (from = over = -1)} />
{#if adding}<AddSongs songs={all} failed={unread} {again} had={new Set((songs ?? []).map((n) => n.id))} onpick={put} onclose={() => (adding = false)} />{/if}
{#if sharing && album}<AlbumMembers {album} {members} onchanged={load} onclose={() => (sharing = false)} />{/if}
{#if menu}<Menu {...menu} onclose={() => (menu = null)} />{/if}
