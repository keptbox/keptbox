<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import Loading from '#lib/components/Loading.svelte';
	import Unloaded from '#lib/components/Unloaded.svelte';
	import { page } from '$app/state';
	import { ChevronRight, FolderOpen, RotateCcw, Search, Trash2 } from '@lucide/svelte';
	import { goto } from '$app/navigation';
	import { onDestroy, onMount } from 'svelte';
	import { onFilesChanged } from '#lib/events.ts';
	import { api, ownerSource, type FileSource, type Node } from '#lib/api.ts';
	import { session } from '#lib/session.svelte.ts';
	import { askForGood, sayFreed, sayNotBack, sayNotDeleted } from '#lib/photoActions.svelte.ts';
	import { outOfSight, staying } from '#lib/leaving.svelte.ts';
	import { sortNodes } from '#lib/sort.ts';
	import { fileView } from '#lib/view.svelte.ts';
	import SelectionBar from '#lib/components/SelectionBar.svelte';
	import ViewToggle from '#lib/components/ViewToggle.svelte';
	import { toasts } from '#lib/toast.svelte.ts';
	import { confirm } from '#lib/components/Dialog.svelte';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import FileList, { formatDate } from '#lib/components/FileList.svelte';
	import Deleting, { deletingNow } from '#lib/components/Deleting.svelte';
	import Menu, { type MenuItem } from '#lib/components/Menu.svelte';

	const trashSource: FileSource = {
		...ownerSource,
		thumbnailUrl: (n, size = 256) => `/api/v1/trash/${n.id}/thumbnail?size=${size}&v=${n.rev}`
	};

	// What was deleted from a shared folder: anyone in it can restore, only its owner deletes.
	const sharedFolder = page.url.searchParams.get('folder');
	// A folder of the trash, opened (K815): what it holds, to bring back. What comes back goes to its place.
	const inside = $derived(page.url.searchParams.get('in'));
	let insideName = $state('');
	let query = $state('');
	let searching = $state(false);
	let typing: ReturnType<typeof setTimeout> | undefined;
	function typed() {
		clearTimeout(typing);
		typing = setTimeout(load, 250);
	}
	let items = $state<Node[]>([]);
	const shown = $derived(sortNodes(staying(items), fileView.sortKey, fileView.sortDescending, (n) => n.trashed_at ?? n.mtime, fileView.firsts));
	let loading = $state(true);
	let failed = $state<unknown>(null); // why there is no list to show
	let selected = $state(new Set<string>());
	let menu = $state<{ x: number; y: number; items: MenuItem[] } | null>(null);

	let keepDays = $state(0);
	let arriving = $state<{ have: number; total: number } | null>(null);

	// How long it stays, if the server empties the trash by itself.
	function left(n: Node): string {
		if (!keepDays || !n.trashed_at) return formatDate(n.trashed_at ?? n.mtime);
		const days = Math.ceil((n.trashed_at + keepDays * 86_400_000 - Date.now()) / 86_400_000);
		return days <= 1 ? t('Deleted within a day') : t('{n} days left', { n: days });
	}

	let loads = 0; // only the newest fills the list: two at once would put the same part in twice
	let listed = ''; // what the list is of: the trash, a folder in it, or a search
	async function load() {
		const mine = ++loads;
		const of = JSON.stringify([inside, query.trim().length >= 2 && query.trim()]);
		try {
			const days = sharedFolder ? 0 : await api.trashDays();
			if (mine !== loads) return;
			keepDays = days;
			searching = !sharedFolder && !inside && query.trim().length >= 2;
			if (inside) {
				insideName = page.url.searchParams.get('name') ?? '';
				const got = await api.trashChildren(inside);
				if (mine !== loads) return;
				items = got;
			} else if (searching) {
				const got = await api.trashSearch(query.trim());
				if (mine !== loads) return;
				items = got;
			} else if (sharedFolder) {
				const got = await api.folderTrash(sharedFolder);
				if (mine !== loads) return;
				items = got;
			} else {
				// A big trash: its first part at once, the rest following, counted (K901).
				const first = await api.trashPage(0, 300);
				if (mine !== loads) return;
				items = first.items;
				failed = null;
				listed = of;
				loading = false;
				const total = first.total ?? items.length;
				while (items.length < total) {
					arriving = { have: items.length, total };
					const next = await api.trashPage(items.length, 2000);
					if (mine !== loads) return;
					if (!next.items.length) break;
					items = [...items, ...next.items];
				}
				arriving = null;
			}
			failed = null;
			listed = of;
			selected = new Set([...selected].filter((id) => items.some((n) => n.id === id)));
		} catch (e) {
			if (mine !== loads) return;
			arriving = null;
			if (items.length && listed === of) return toasts.error(e);
			items = [];
			selected = new Set();
			failed = e;
		} finally {
			if (mine === loads) loading = false;
		}
	}
	onMount(load);
	onDestroy(onFilesChanged(load));
	let lastInside: string | null = null;
	$effect(() => {
		if (inside !== lastInside) {
			lastInside = inside;
			selected = new Set();
			load();
		}
	});

	function open(n: Node) {
		if (n.kind === 'dir' && !sharedFolder) goto(`/trash?in=${n.id}&name=${encodeURIComponent(n.name)}`);
	}

	const chosen = (n: Node) => (selected.has(n.id) ? items.filter((i) => selected.has(i.id)) : [n]);

	async function restore(list: Node[]) {
		if (list.length === 1) {
			const n = list[0];
			try {
				const r = await api.restore(n.id);
				toasts.success(r.name === n.name ? t('Restored “{name}”', { name: r.name }) : t('Restored as “{name}”', { name: r.name }));
			} catch (e) {
				toasts.error(e);
			}
			return load();
		}
		try {
			const r = await api.restoreMany(list); // in one request (K1774)
			if (r.done.size) toasts.success(t('Restored {n} items', { n: r.done.size }));
			sayNotBack(r.refused);
		} catch (e) {
			toasts.error(e);
		}
		load();
	}

	async function purge(list: Node[]) {
		if (!list.length || !(await askForGood(list))) return;
		const before = session.me?.used_bytes ?? 0;
		const back = outOfSight(list);
		selected = new Set();
		await api
			.purgeMany(list) // in one request (K1774)
			.then((r) => {
				items = items.filter((n) => !r.done.has(n.id));
				sayNotDeleted(r.refused);
			})
			.then(() => {
				deletingNow();
				load().finally(back);
				return sayFreed(before);
			})
			.catch((e) => {
				toasts.error(e);
				load().finally(back);
			});
	}

	async function emptyTrash() {
		const ok = await confirm({
			title: t('Empty the trash?'),
			body: t('All {n} items will be deleted permanently. This cannot be undone.', { n: items.length }),
			confirm: t('Empty trash'),
			danger: true
		});
		if (!ok) return;
		const before = session.me?.used_bytes ?? 0;
		const back = outOfSight(items);
		selected = new Set();
		try {
			await api.emptyTrash();
			items = []; // gone for everyone already; the files follow
			deletingNow();
			await sayFreed(before);
		} catch (e) {
			toasts.error(e);
		}
		load().finally(back);
	}

	function showMenu(n: Node, x: number, y: number) {
		const list = chosen(n);
		menu = {
			x,
			y,
			items: [
				// In the trash a click chooses; a folder opens from here (K815).
				...(list.length === 1 && n.kind === 'dir' && !sharedFolder ? [{ label: t('Open'), icon: FolderOpen, action: () => open(n) }] : []),
				{ label: list.length > 1 ? t('Restore {n} items', { n: list.length }) : t('Restore'), icon: RotateCcw, action: () => restore(list) },
				// What is inside a trashed folder goes for good with it: only the trash's own items here.
				...(sharedFolder || list.some((i) => !i.trashed_at) ? [] : [{ separator: true } as const, { label: t('Delete forever'), icon: Trash2, danger: true, action: () => purge(list) }])
			]
		};
	}

	function onkey(e: KeyboardEvent, sel: Node[]) {
		if (e.key === 'Delete' && !sharedFolder) {
			e.preventDefault();
			purge(sel);
		}
	}
</script>

<svelte:head><title>{t('Trash')} · KeptBox</title></svelte:head>

<div class="flex h-14 shrink-0 items-center gap-2 px-4 md:px-6">
	{#if inside}
		<nav class="me-auto flex min-w-0 items-center gap-1 text-lg font-semibold tracking-tight" aria-label={t('Breadcrumb')}>
			<a href="/trash" class="rounded px-1 text-muted hover:bg-hover hover:text-fg">{t('Trash')}</a>
			<ChevronRight size={18} class="shrink-0 text-faint rtl:rotate-180" />
			<h1 class="truncate">{insideName}</h1>
		</nav>
	{:else}
		<h1 class="me-auto text-lg font-semibold tracking-tight">{sharedFolder ? t('Deleted items') : t('Trash')}</h1>
	{/if}
	{#if !sharedFolder && !inside}
		<label class="relative flex h-9 w-56 items-center max-sm:w-40">
			<Search size={15} class="pointer-events-none absolute start-2.5 text-faint" />
			<input type="search" bind:value={query} oninput={typed} placeholder={t('Search the trash')} aria-label={t('Search the trash')} class="h-full w-full rounded-md border border-line bg-bg ps-8 pe-2 text-sm" />
		</label>
	{/if}
	{#if shown.length > 0}
		{#if !sharedFolder && !inside && !searching}
			<button type="button" class="flex h-9 items-center gap-2 rounded-md px-3 text-danger hover:bg-hover" onclick={emptyTrash}>
				<Trash2 size={16} /> {t('Empty trash')}
			</button>
		{/if}
		<ViewToggle />
	{/if}
</div>

{#if !sharedFolder && !loading && !failed}
	<!-- Said once at the top, so nobody has to find it on each item. -->
	<p class="px-4 pb-2 text-sm text-muted md:px-6" data-trash-rule>{keepDays ? t('Items are deleted for good {n} days after they come here.', { n: keepDays }) : t('Items stay here until you delete them or empty the trash.')}</p>
{/if}

{#if !sharedFolder && !inside}
	<Deleting ondone={() => session.refresh()} />
{/if}

{#if selected.size > 0}
	<SelectionBar count={selected.size} total={shown.length} onclear={() => (selected = new Set())} onall={() => (selected = new Set(shown.map((n) => n.id)))}>
		<button type="button" aria-label={t('Restore')} class="flex h-10 items-center gap-2 rounded-md px-3 hover:bg-hover max-sm:px-2.5" onclick={() => restore(items.filter((i) => selected.has(i.id)))}>
			<RotateCcw size={16} class="text-muted" /> <span class="max-sm:hidden">{t('Restore')}</span>
		</button>
		{#if !sharedFolder && !inside && !searching}
		<button type="button" aria-label={t('Delete forever')} class="flex h-10 items-center gap-2 rounded-md px-3 text-danger hover:bg-hover max-sm:px-2.5" onclick={() => purge(items.filter((i) => selected.has(i.id)))}>
			<Trash2 size={16} /> <span class="max-sm:hidden">{t('Delete forever')}</span>
		</button>
		{/if}
	</SelectionBar>
{/if}

{#if arriving}
	<p class="px-4 pb-2 text-sm text-muted md:px-6" role="status">{t('{have} of {total} loaded…', { have: arriving.have.toLocaleString(), total: arriving.total.toLocaleString() })}</p>
{/if}

{#if failed}
	<Unloaded why={failed} again={load} />
{:else if loading && shown.length === 0}
	<Loading />
{:else if shown.length === 0 && (searching || inside)}
	<p class="px-4 py-12 text-center text-muted md:px-6">{searching ? t('Nothing found') : t('This folder is empty')}</p>
{:else if shown.length === 0}
	<EmptyState icon={Trash2} title={t('Trash is empty')} body={t('Deleted files stay here until you remove them for good.')} />
{:else if shown.length > 0}
	<p class="px-4 pb-3 text-muted md:px-6">{t('Items here still use storage, and go for good after 30 days.')}</p>
	<FileList
		entries={shown}
		bind:selected
		view={fileView.mode}
		columns={fileView.columns}
		source={trashSource}
		dateLabel="Deleted"
		dateOf={(n) => n.trashed_at ?? n.mtime}
		dateText={left}
		note={left}
		onmenu={showMenu}
		{onkey}
	/>
{/if}

{#if menu}
	<Menu {...menu} onclose={() => (menu = null)} />
{/if}
