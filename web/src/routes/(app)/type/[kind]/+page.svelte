<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import Loading from '#lib/components/Loading.svelte';
	import Unloaded from '#lib/components/Unloaded.svelte';
	import MemoriesStory, { type Memory, type MemoryYear } from '#lib/components/MemoriesStory.svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { Check, ChevronLeft, ChevronRight, Download, FolderOpen, Minus, Plus, Settings2, Trash2, X, ImagePlus } from '@lucide/svelte';
	import { onDestroy, tick, untrack } from 'svelte';
	import { staying } from '#lib/leaving.svelte.ts';
	import { api, type Node } from '#lib/api.ts';
	import { onFilesChanged } from '#lib/events.ts';
	import { isAudio, player } from '#lib/player.svelte.ts';
	import { fileTypes } from '#lib/nav.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import { fileView, PHOTO_SIZES } from '#lib/view.svelte.ts';
	import { allTaken, appendNew } from '#lib/pages.ts';
	import MediaTabs from '#lib/components/MediaTabs.svelte';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import FileList from '#lib/components/FileList.svelte';
	import PhotoTimeline from '#lib/components/PhotoTimeline.svelte';
	import PhotoLevels from '#lib/components/PhotoLevels.svelte';
	import PhotoSize, { ctrlWheel } from '#lib/components/PhotoSize.svelte';
	import Menu, { type MenuItem } from '#lib/components/Menu.svelte';
	import { ArrowDown, ArrowUp } from '@lucide/svelte';
	import PhotoBar from '#lib/components/PhotoBar.svelte';
	import { photoMenu, sayRefused } from '#lib/photoActions.svelte.ts';
	import SelectionBar from '#lib/components/SelectionBar.svelte';
	import ViewToggle from '#lib/components/ViewToggle.svelte';
	import ExcludedFolders from '#lib/components/ExcludedFolders.svelte';
	import AddToAlbum from '#lib/components/AddToAlbum.svelte';
	import { FolderCog } from '@lucide/svelte';
	import Viewer from '#lib/components/Viewer.svelte';
	import MusicTabs from '#lib/components/MusicTabs.svelte';
	import MusicView from '#lib/components/MusicView.svelte';

	const type = $derived(fileTypes.find((t) => t.kind === page.params.kind) ?? fileTypes[0]);
	// Music by song, album, artist and folder (ADR 0077); as files, as every kind is, to choose several of.
	const musicParts = ['songs', 'albums', 'artists', 'folders'] as const;
	const music = $derived(type.kind !== 'audio' || page.url.searchParams.get('part') === 'files' ? null : (musicParts.find((p) => p === page.url.searchParams.get('part')) ?? 'songs'));
	let musicView = $state<MusicView>();
	let items = $state<Node[]>([]);
	// Photos and videos come in the order they were taken; the rest as chosen.
	const media = $derived(type.kind === 'images' || type.kind === 'videos' || type.kind === 'media');
	// Documents, audio, archives: sorted on the server, which sends them in parts in that order (the owner,
	// 2026-12-06: the first part at once, the next when scrolled near the end, not all of them).
	const serverSort = $derived(
		fileView.sortDescending
			? ({ name: 'name-desc', size: 'size', date: 'date', type: 'type-desc' } as const)[fileView.sortKey]
			: ({ name: 'name', size: 'smallest', date: 'oldest', type: 'type' } as const)[fileView.sortKey]
	);
	let more = $state(false);
	let fetching = $state(false);
	let arriving = $state(false); // the rest of a big library is on its way
	const shown = $derived(items);
	// As one grid, no days (K1735): by date, size or type, the newest, largest or A first unless turned.
	const grid = $derived(media && fileView.photoLayout === 'grid');
	const ext = (n: Node) => n.name.slice(n.name.lastIndexOf('.') + 1).toLowerCase();
	const photos = $derived.by(() => {
		if (!grid) return shown;
		const when = (n: Node) => n.taken_at || n.mtime;
		const by: Record<string, (a: Node, b: Node) => number> = {
			date: (a, b) => when(b) - when(a),
			size: (a, b) => b.size - a.size || when(b) - when(a),
			type: (a, b) => ext(a).localeCompare(ext(b)) || when(b) - when(a)
		};
		const out = [...shown].sort(by[fileView.photoSort]);
		return fileView.photoAscending ? out.reverse() : out;
	});
	let loading = $state(true);
	let failed = $state<unknown>(null); // why there is no list to show
	let viewerId = $state<string | null>(null);
	let selected = $state(new Set<string>());
	const chosen = $derived(shown.filter((n) => selected.has(n.id)));
	let menu = $state<{ x: number; y: number; items: MenuItem[] } | null>(null);

	let memories = $state<Memory[]>([]);

	// The row of memories goes sideways by itself when there are many.
	let row = $state<HTMLElement>();
	let rowBack = $state(false);
	let rowOn = $state(false);
	function measureRow() {
		if (!row) return;
		rowBack = row.scrollLeft > 4;
		rowOn = row.scrollLeft + row.clientWidth < row.scrollWidth - 4;
	}
	$effect(() => {
		void memories.length;
		if (!row) return;
		measureRow();
		const watch = new ResizeObserver(measureRow);
		watch.observe(row);
		return () => watch.disconnect();
	});

	// From a story to where that photo lies among the others, marked for a moment.
	let pointed = $state<string | null>(null);
	// From a memory to its day (K1111): shown and lit once it is there, even when the pages of a big library
	// are still coming, and drawn by the list first.
	let pointedOut = '';
	async function pointAt(id: string) {
		pointed = null;
		pointedOut = '';
		await tick();
		pointed = id;
	}
	$effect(() => {
		const id = pointed;
		if (!id || id === pointedOut || !shown.some((n) => n.id === id)) return;
		pointedOut = id;
		untrack(() => showWhenDrawn(id));
	});
	async function showWhenDrawn(id: string) {
		for (let i = 0; i < 120 && pointed === id; i++) {
			await tick();
			const el = document.querySelector<HTMLElement>(`[data-node="${id}"]`);
			if (el) {
				el.scrollIntoView({ block: 'center' });
				el.setAttribute('data-pointed', '');
				el.animate([{ outline: '3px solid var(--kc-accent)', outlineOffset: '-3px' }, { outline: '3px solid transparent', outlineOffset: '-3px' }], { duration: 2400 });
				setTimeout(() => el.removeAttribute('data-pointed'), 2400);
				return;
			}
			await new Promise((r) => requestAnimationFrame(r));
		}
	}
	// One tile for each year, however many photos it has; a click plays them, a year after another.
	const memoryYears = $derived.by(() => {
		const byYear = new Map<number, Memory[]>();
		for (const m of memories) {
			const years = new Date().getFullYear() - new Date(m.taken_at).getUTCFullYear();
			byYear.set(years, [...(byYear.get(years) ?? []), m]);
		}
		return [...byYear].sort((a, b) => a[0] - b[0]).map(([years, photos]): MemoryYear => ({ years, photos }));
	});
	let story = $state<number | null>(null);
	let viewerOf = $state<Node[] | null>(null);

	let excluding = $state(false);
	let albumFor = $state<string[] | null>(null);


	// All: photos and videos, each loaded in its parts, as one list by when they were taken (K1311). The
	// server keeps their kinds apart, with folders left out of each. The first ones show at once; when files
	// changed, what is there stays until the new list is whole, so that nobody is thrown back to the top.
	const when = (n: Node) => n.taken_at || n.mtime;
	let loads = 0;

	async function load(kind: string) {
		const mine = ++loads;
		try {
			if (kind === 'images' || kind === 'videos' || kind === 'media') {
				const first = loading;
				const here = () => kind === type.kind && mine === loads;
				// The row of memories lies above the photos, so it is asked for with them and they wait for it a moment: coming later, it
				// pushed them from under the pointer, in a big library seconds after the first ones.
				const strip = kind !== 'videos' && fileView.memories ? api.onThisDay(new Date()) : Promise.resolve([]);
				let held: Node[] = [], open = !first;
				const show = (some: Node[]) => {
					if (some.length > items.length) items = some;
					arriving = loading; // not when the rest has failed meanwhile
				};
				const begun = Promise.race([strip.then((m) => { if (first && here()) memories = m; }, () => {}), new Promise((r) => setTimeout(r, first ? 700 : 0))]).then(() => {
					open = true;
					if (held.length && here()) show(held);
				});
				const list = await allTaken(
					kind === 'media' ? ['images', 'videos'] : [kind],
					(type, offset, limit) => api.browsePage({ type, sort: 'taken', ...fileView.listFilter }, offset, limit),
					first
						? (some) => {
								if (open) show(some);
								else held = some;
							}
						: undefined,
					here
				);
				if (first) await begun;
				if (!list || !here()) return;
				held = [];
				arriving = false;
				failed = null;
				items = list;
				const ids = new Set(list.map((n) => n.id));
				selected = new Set([...selected].filter((id) => ids.has(id)));
				loading = false;
				const found = await strip;
				if (here()) memories = found;
				return;
			}
			// The rest: the first part, and as many more as were already shown when the files changed.
			const sort = serverSort;
			const want = Math.max(items.length, 1);
			let list: Node[] = [];
			let left = true;
			while (left && list.length < want) {
				const page = await api.browsePage({ type: kind, sort, ...fileView.listFilter }, list.length);
				if (kind !== type.kind || sort !== serverSort || mine !== loads) return;
				const merged = appendNew(list, page.items);
				list = merged.items;
				left = !!page.more && merged.added > 0;
			}
			failed = null;
			items = list;
			more = left;
			selected = new Set([...selected].filter((id) => list.some((n) => n.id === id)));
		} catch (e) {
			if (mine !== loads) return;
			if (items.length) toasts.error(e);
			else failed = e;
		} finally {
			if (mine === loads) loading = arriving = false;
		}
	}

	let shownFor = '';
	$effect(() => {
		const kind = type.kind, sort = serverSort; // a list sorted on the server comes again in the new order
		// Opening the page sets the route twice: the same list is not asked for twice.
		if (music || `${kind} ${sort}` === shownFor) return;
		shownFor = `${kind} ${sort}`;
		loading = true;
		failed = null;
		items = [];
		more = false;
		selected = new Set();
		untrack(() => load(kind)); // what load reads (how many are shown) must not start it again
	});

	// The next part, when the end of what is shown comes near.
	async function loadMore() {
		if (!more || fetching || media) return;
		fetching = true;
		const kind = type.kind, sort = serverSort;
		try {
			const page = await api.browsePage({ type: kind, sort, ...fileView.listFilter }, items.length);
			if (kind !== type.kind || sort !== serverSort) return;
			const merged = appendNew(items, page.items);
			items = merged.items;
			more = !!page.more && merged.added > 0;
		} catch (e) {
			toasts.error(e);
		} finally {
			fetching = false;
		}
	}

	onDestroy(onFilesChanged(() => { if (!music) load(type.kind); }));

	function fetchUrl(url: string, name = '') {
		const a = document.createElement('a');
		a.href = url;
		a.download = name;
		a.click();
	}

	const download = (n: Node) => fetchUrl(api.contentUrl(n.id, true), n.name);

	async function moveToTrash(list: Node[]) {
		let gone: Node[] = [];
		try {
			const r = await api.trashMany(list); // in one request (K1770)
			gone = list.filter((n) => r.trashed.has(n.id));
			items = items.filter((n) => !r.trashed.has(n.id)); // at once; the list itself follows
			sayRefused(r.refused);
		} catch (e) {
			toasts.error(e);
		}
		const done = gone.length;
		if (done) toasts.success(done === 1 ? t('Moved “{name}” to the trash', { name: gone[0].name }) : t('Moved {n} items to the trash', { n: done }));
		load(type.kind);
	}


	function viewOptions(e: MouseEvent) {
		const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
		menu = {
			x: r.right - 224,
			y: r.bottom + 4,
			items: [
				...(type.kind === 'images' || type.kind === 'media' ? [{ label: t('Show “On this day”'), icon: fileView.memories ? Check : undefined, action: () => toggleMemories(!fileView.memories) }] : [])
			]
		};
	}

	function toggleMemories(on: boolean) {
		fileView.setMemories(on);
		if (on) load(type.kind);
		else {
			memories = [];
			toasts.show(t('Hidden. Turn it on again from the view options.'));
		}
	}

	// After an action on what was chosen: the choice cleared, the list fresh.
	function done() {
		selected = new Set();
		load(type.kind);
	}

	function showMenu(n: Node, x: number, y: number) {
		menu = { x, y, items: photoMenu([n], done) };
	}
</script>

<svelte:head><title>{t(type.label)} · KeptBox</title></svelte:head>

<!-- It stays while the photos go by, so that day, month and year are at hand wherever one is (the owner, 2026-12-23). -->
<div class={['flex h-14 shrink-0 items-center gap-2 px-4 md:px-6', media && 'sticky top-0 z-20 bg-bg']}>
	<h1 class="me-auto text-lg font-semibold tracking-tight">{t(type.label)}</h1>
	{#if media}
		<!-- By day, month or year, or one grid sorted as chosen (K1735). -->
		<PhotoLevels grid />
		{#if grid}
			<select aria-label={t('Sort by')} class="h-9 rounded-md border border-line bg-bg px-2 text-sm" value={fileView.photoSort} onchange={(e) => fileView.setPhotoSort(e.currentTarget.value as 'date' | 'size' | 'type')}>
				<option value="date">{t('Date')}</option>
				<option value="size">{t('Size')}</option>
				<option value="type">{t('Type')}</option>
			</select>
			<button type="button" class="grid size-9 place-items-center rounded-md text-muted hover:bg-hover hover:text-fg" aria-label={fileView.photoAscending ? t('Ascending order') : t('Descending order')} title={fileView.photoAscending ? t('Ascending order') : t('Descending order')} onclick={() => fileView.setPhotoSort(fileView.photoSort, !fileView.photoAscending)}>
				{#if fileView.photoAscending}<ArrowUp size={16} />{:else}<ArrowDown size={16} />{/if}
			</button>
		{/if}
		<!-- The tiles' size, as a pinch in the app (K1129); Ctrl and the wheel do it too. -->
		<PhotoSize />
	{/if}
	{#if type.kind === 'images' || type.kind === 'media'}
		<button type="button" aria-label={t('View options')} class="grid size-9 place-items-center rounded-md text-muted hover:bg-hover hover:text-fg" onclick={viewOptions}><Settings2 size={18} /></button>
	{/if}
	<!-- Folders left out of this list, such as recordings out of Audio. Photos, Videos and All have one list,
	     the Photos page's, which the map and On this day keep too (K1704). -->
	<button type="button" aria-label={t('Choose folders')} title={t('Choose folders')} class="grid size-9 place-items-center rounded-md text-muted hover:bg-hover hover:text-fg" onclick={() => (excluding = true)}><FolderCog size={18} /></button>
	{#if !media && !music}<ViewToggle />{/if}
</div>
{#if media}<MediaTabs />{/if}
{#if type.kind === 'audio'}<MusicTabs part={music ?? 'files'} />{/if}

{#if albumFor}
	<AddToAlbum items={albumFor} kind={type.kind === 'audio' ? 'music' : 'photos'} onclose={() => { albumFor = null; selected = new Set(); }} />
{/if}

{#if excluding}
	<ExcludedFolders kind={media ? 'media' : type.kind} label={media ? t('Photos') : t(type.label)} onclose={() => (excluding = false)} onchanged={() => (music ? musicView?.reload() : load(type.kind))} />
{/if}

{#if memories.length}
	<section aria-label={t('On this day')} class="mb-3 px-4 md:px-6">
		<div class="mb-2 flex items-center gap-2">
			<h2 class="me-auto font-semibold">{t('On this day')}</h2>
			<button type="button" aria-label={t('Hide')} class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover hover:text-fg" onclick={() => toggleMemories(false)}><X size={16} /></button>
		</div>
		<div class="relative">
		<ul bind:this={row} onscroll={measureRow} class="flex gap-2 overflow-x-auto scroll-smooth pb-1">
			{#each memoryYears as y, i (y.years)}
				{@const label = y.years === 1 ? t('1 year ago') : t('{n} years ago', { n: y.years })}
				<li class="shrink-0">
					<button type="button" aria-label={label} class="relative block h-44 w-32 overflow-hidden rounded-lg bg-subtle" onclick={() => (story = i)}>
						<img src={api.thumbnailUrl(y.photos[0].node)} alt="" loading="lazy" class="size-full object-cover" />
						{#if y.photos.length > 1}
							<span class="absolute end-1.5 top-1.5 rounded-full bg-black/55 px-1.5 text-xs text-white">{y.photos.length}</span>
						{/if}
						<span class="absolute start-1.5 bottom-1.5 rounded bg-black/55 px-1.5 text-xs text-white">{label}</span>
					</button>
				</li>
			{/each}
		</ul>
		<!-- A mouse has no finger to drag the row with. -->
		{#if rowBack}<button type="button" aria-label={t('Previous')} class="absolute start-1 top-1/2 grid size-9 -translate-y-1/2 place-items-center rounded-full bg-black/60 text-white hover:bg-black/80 [@media(pointer:coarse)]:hidden" onclick={() => row?.scrollBy({ left: -280 })}><ChevronLeft size={18} /></button>{/if}
		{#if rowOn}<button type="button" aria-label={t('Next')} class="absolute end-1 top-1/2 grid size-9 -translate-y-1/2 place-items-center rounded-full bg-black/60 text-white hover:bg-black/80 [@media(pointer:coarse)]:hidden" onclick={() => row?.scrollBy({ left: 280 })}><ChevronRight size={18} /></button>{/if}
		</div>
	</section>
{/if}

{#if music}
	<MusicView bind:this={musicView} part={music} />
{:else if failed}
	<Unloaded why={failed} again={() => load(type.kind)} />
{:else if loading && items.length === 0}
	<Loading kind={media ? 'photos' : 'rows'} count={media ? 24 : 10} />
{:else if items.length === 0}
	<EmptyState icon={type.icon} title={t('Nothing here yet')} body={t('Files of this type show up here, whichever folder they are in.')} />
{:else}
	<div>
		{#if selected.size > 0}
			<!-- The same as on an album or a person's page (K1732): PhotoBar, and ⋮ with the rest. -->
			<SelectionBar count={selected.size} total={shown.length} onclear={() => (selected = new Set())} onall={() => (selected = new Set(shown.map((n) => n.id)))} onmore={(x, y) => (menu = { x, y, items: photoMenu(chosen, done) })}>
				<PhotoBar {chosen} after={done} album={media} />
			</SelectionBar>
		{/if}
		{#if media}
			<div use:ctrlWheel>
				<PhotoTimeline items={staying(photos)} flat={grid} reveal={pointed} bind:selected tile={PHOTO_SIZES[fileView.photoSize]} dateOf={(n) => n.taken_at || n.mtime} onopen={(n) => (viewerId = n.id)} onmenu={showMenu} />
			</div>
		{:else}
			<FileList entries={shown} reveal={pointed} bind:selected view={fileView.mode} columns={fileView.columns} names={!media || fileView.mediaNames} dateOf={(n) => (media && n.taken_at) || n.mtime} onopen={(n) => (isAudio(n) ? player.play(shown, n.id) : (viewerId = n.id))} onmenu={showMenu} onend={more ? loadMore : undefined} />
		{/if}
	</div>
	{#if more || arriving}
		<p class="px-4 py-4 text-center text-sm text-muted md:px-6" role="status">{t('Loading more…')}</p>
	{/if}
{/if}

{#if viewerId}
	<Viewer files={viewerOf ?? photos} id={viewerId} reveal onclose={() => { viewerId = null; viewerOf = null; }} onnavigate={(id) => (viewerId = id)} />
{/if}

{#if story !== null}
	<MemoriesStory
		groups={memoryYears}
		start={story}
		onclose={() => (story = null)}
		onday={(m) => {
			story = null;
			pointAt(m.node.id);
		}}
		onplay={(m) => {
			story = null;
			viewerOf = [m.node];
			viewerId = m.node.id;
		}}
	/>
{/if}

{#if menu}
	<Menu {...menu} onclose={() => (menu = null)} />
{/if}
