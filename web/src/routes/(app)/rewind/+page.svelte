<script lang="ts">
	// Rewind (K1137, redone as K1201 from the owner's pCloud example): first a date, in the middle of the page,
	// on a calendar that offers only the days there is something to go back to; then the folders as they
	// were, as My files shows folders (path, search, views, order), the date in the title. A file changed since
	// opens as it was and its version can be brought back; what is in the trash now can be restored.
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { CalendarDays, ChevronRight, ExternalLink, Folder, History, RotateCcw, Undo2 } from '@lucide/svelte';
	import { api, type Node, type RewindItem } from '#lib/api.ts';
	import { locale, t } from '#lib/i18n/index.svelte.ts';
	import { session } from '#lib/session.svelte.ts';
	import { sortNodes } from '#lib/sort.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import { fileView } from '#lib/view.svelte.ts';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import FolderPicker from '#lib/components/FolderPicker.svelte';
	import FileList, { dates, formatDate, formatSize } from '#lib/components/FileList.svelte';
	import ListSearch, { matches } from '#lib/components/ListSearch.svelte';
	import Menu, { type MenuItem } from '#lib/components/Menu.svelte';
	import RewindCalendar from '#lib/components/RewindCalendar.svelte';
	import ViewToggle from '#lib/components/ViewToggle.svelte';
	import RollbackDialog from '#lib/components/RollbackDialog.svelte';

	const time = $derived(Number(page.url.searchParams.get('time')) || null);
	const root = $derived(session.me?.root_id ?? '');
	const folder = $derived(page.url.searchParams.get('folder') || root);

	// What may be gone back to in this folder: from when, and the days something changed in it (the owner, 2026-12-24).
	let from = $state(Date.now());
	let changed = $state.raw(new Set<string>());
	let days = $state(0);
	$effect(() => {
		const of = folder;
		if (!of) return;
		api.rewindRange(of).then(
			(r) => {
				if (of !== folder) return;
				from = r.from;
				changed = new Set(
					r.changes.map((h) => {
						const d = new Date(h.at);
						return `${d.getFullYear()}-${d.getMonth()}-${d.getDate()}`;
					})
				);
				days = Math.max(1, Math.ceil((Date.now() - r.from) / 86_400_000));
			},
			() => {}
		);
	});
	// Its name, before a date is chosen; after that the path says it.
	let name = $state('');
	let choosing = $state(false);
	$effect(() => {
		const of = folder;
		name = '';
		if (!time && of && of !== root) api.node(of).then((n) => of === folder && (name = n.name), (e) => toasts.error(e));
	});

	let items = $state<RewindItem[]>([]);
	let path = $state<Node[]>([]);
	let loading = $state(false);
	let error = $state('');
	let query = $state('');
	let selected = $state(new Set<string>());
	let picking = $state(false);
	let restoring = $state(false);
	let menu = $state<{ x: number; y: number; items: MenuItem[] } | null>(null);
	let asked = 0;

	async function load(id: string, at: number) {
		const ask = ++asked;
		loading = true;
		error = '';
		try {
			const got = await api.folderAt(id, at);
			if (ask !== asked) return;
			items = got.items;
			path = got.path;
			selected = new Set();
		} catch (e) {
			if (ask === asked) error = e instanceof Error ? e.message : t('Something went wrong');
		} finally {
			if (ask === asked) loading = false;
		}
	}
	$effect(() => {
		if (time && folder) load(folder, time);
	});

	function go(params: { time?: number; folder?: string }) {
		const q = new URLSearchParams({ time: String(params.time ?? time ?? Date.now()), folder: params.folder ?? folder });
		picking = false;
		query = '';
		goto(`/rewind?${q}`);
	}

	const title = $derived(time ? dates(locale.current, { day: 'numeric', month: 'long', year: 'numeric', hour: '2-digit', minute: '2-digit' }).format(new Date(time)) : '');

	// As My files lists them: each item as it was then, its size then; what became of it in the date column.
	const byId = $derived(new Map(items.map((it) => [it.node.id, it])));
	const shown = $derived(
		sortNodes(
			items.filter((it) => matches(query, it.node.name)).map((it) => ({ ...it.node, size: it.size })),
			fileView.sortKey,
			fileView.sortDescending,
			undefined,
			fileView.firsts
		)
	);
	const status = (n: Node) => {
		const it = byId.get(n.id);
		return it?.trashed ? t('In the trash now') : it?.version_id ? t('Changed since') : formatDate(n.mtime);
	};

	function open(n: Node) {
		const it = byId.get(n.id);
		if (!it || it.trashed) return; // in the trash, it opens after Restore
		if (n.kind === 'dir') return go({ folder: n.id });
		window.open(it.version_id ? api.versionUrl(n.id, it.version_id) : api.contentUrl(n.id), '_blank', 'noopener');
	}
	async function bringBack(n: Node) {
		const it = byId.get(n.id);
		if (!it) return;
		try {
			if (it.trashed) await api.restore(n.id);
			else if (it.version_id) await api.restoreVersion(it.node, it.version_id);
			toasts.success(t('Brought back'));
			if (time) await load(folder, time);
		} catch (e) {
			toasts.error(e);
		}
	}
	const back = (n: Node) => {
		const it = byId.get(n.id);
		if (it?.trashed) return { label: t('Restore'), icon: Undo2, action: () => bringBack(n) };
		if (it?.version_id) return { label: t('Bring back this version'), icon: RotateCcw, action: () => bringBack(n) };
		return null;
	};
	function showMenu(n: Node, x: number, y: number) {
		const list: MenuItem[] = [];
		if (!byId.get(n.id)?.trashed) list.push({ label: t('Open'), icon: ExternalLink, action: () => open(n) });
		const b = back(n);
		if (b) list.push(b);
		if (list.length) menu = { x, y, items: list };
	}

	// The calendar closes on a click elsewhere, or Escape.
	function outside(el: HTMLElement) {
		const down = (e: PointerEvent) => {
			if (!el.contains(e.target as globalThis.Node)) picking = false;
		};
		const key = (e: KeyboardEvent) => {
			if (e.key === 'Escape') picking = false;
		};
		document.addEventListener('pointerdown', down, true);
		document.addEventListener('keydown', key);
		return {
			destroy: () => {
				document.removeEventListener('pointerdown', down, true);
				document.removeEventListener('keydown', key);
			}
		};
	}
</script>

<svelte:head><title>{t('Rewind')}{title ? ` · ${title}` : ''} · KeptBox</title></svelte:head>

{#snippet calendar()}
	<RewindCalendar {from} {changed} value={time} onchoose={(at) => go({ time: at })} oncancel={() => (picking = false)} />
{/snippet}

{#if !time}
	<!-- First the date, in the middle, as the page is for (K1201). -->
	<section class="mx-auto flex w-full max-w-2xl flex-col items-center px-4 pt-16 pb-24 text-center md:pt-24" aria-label={t('Rewind')}>
		<span class="grid size-16 place-items-center rounded-2xl bg-accent-soft text-accent"><History size={32} /></span>
		<h1 class="mt-5 text-xl font-semibold tracking-tight">{t('Your files as they were')}</h1>
		<p class="mt-2 max-w-md text-muted">{t('Choose a date: see what was there, open old versions, bring back what changed or went to the trash.')}</p>
		{#if days}<p class="mt-1 text-sm text-faint">{t('Up to {n} days back.', { n: days })}</p>{/if}
		<!-- Of which folder: all of them, or the one it was opened from. -->
		<button type="button" class="mt-8 flex h-12 w-full max-w-md items-center gap-3 rounded-full border border-line-strong bg-bg px-5 text-start shadow-sm hover:border-accent" aria-haspopup="dialog" aria-label={t('Choose a folder')} onclick={() => (choosing = true)} data-folder>
			<Folder size={18} class="shrink-0 text-accent" />
			<span class="min-w-0 flex-1 truncate font-medium">{folder === root ? t('My files') : name}</span>
			<ChevronRight size={18} class="shrink-0 text-faint rtl:rotate-180" />
		</button>
		<div class="relative mt-3 w-full max-w-md" use:outside>
			<button type="button" class="flex h-12 w-full items-center gap-3 rounded-full border border-line-strong bg-bg px-5 text-start text-muted shadow-sm hover:border-accent" aria-haspopup="dialog" aria-expanded={picking} onclick={() => (picking = !picking)}>
				<span class="flex-1">{t('Choose a date to go back to')}</span>
				<CalendarDays size={18} />
			</button>
			{#if picking}<div class="absolute inset-x-0 top-14 z-30 flex justify-center">{@render calendar()}</div>{/if}
		</div>
	</section>
{:else}
	<div class="sticky top-0 z-20 flex min-h-14 flex-wrap items-center gap-2 bg-bg px-4 py-2 md:px-6">
		<h1 class="text-lg font-semibold tracking-tight">{t('Rewind')}</h1>
		<!-- The date beside the title, where the eye is, not at the edge (K1201). -->
		<div class="relative me-auto" use:outside>
			<button type="button" class="flex h-9 items-center gap-2 rounded-full border border-line-strong px-3.5 font-medium hover:border-accent" aria-haspopup="dialog" aria-expanded={picking} aria-label={t('Change the date')} onclick={() => (picking = !picking)} data-date>
				<CalendarDays size={16} class="text-accent" />{title}
			</button>
			{#if picking}<div class="absolute start-0 top-11 z-30">{@render calendar()}</div>{/if}
		</div>
		{#if items.length}<ListSearch bind:value={query} label={t('Search in this folder')} />{/if}
		<!-- Everything in this folder made as it was at this moment, after a preview and a yes (K1728). -->
		<button type="button" class="flex h-9 items-center gap-2 rounded-md bg-accent px-3.5 font-medium text-accent-fg hover:bg-accent-hover" aria-label={t('Make it as it was then')} onclick={() => (restoring = true)}><RotateCcw size={16} /> <span class="max-sm:hidden">{t('Make it as it was then')}</span></button>
		<ViewToggle />
	</div>
	<nav class="flex min-w-0 items-center gap-1 px-4 pb-2 text-sm md:px-6" aria-label={t('Breadcrumb')}>
		{#each path as n, i (n.id)}
			{#if i > 0}<ChevronRight size={14} class="shrink-0 text-faint rtl:rotate-180" />{/if}
			{#if i === path.length - 1}
				<span class="truncate font-medium">{i === 0 ? t('My files') : n.name}</span>
			{:else}
				<button type="button" class="truncate rounded px-1 text-muted hover:bg-hover hover:text-fg" onclick={() => go({ folder: n.id })}>{i === 0 ? t('My files') : n.name}</button>
			{/if}
		{/each}
	</nav>

	{#if loading}
		<div class="pointer-events-none fixed inset-x-0 top-0 z-50 h-0.5 overflow-hidden" role="progressbar" aria-label={t('Loading')}>
			<div class="h-full w-1/3 animate-[kb-slide_1.1s_ease-in-out_infinite] bg-accent"></div>
		</div>
	{/if}

	{#if error}
		<p class="px-6 py-4 text-danger" role="alert">{error}</p>
	{:else if !loading && items.length === 0}
		<EmptyState icon={History} title={t('Nothing here then')} body={t('This folder held nothing at that date.')} />
	{:else if query && shown.length === 0}
		<p class="px-6 py-8 text-center text-muted">{t('Nothing found')}</p>
	{:else}
		<div aria-label={t('As it was')} role="region">
			<FileList
				entries={shown}
				bind:selected
				view={fileView.mode}
				columns={fileView.columns}
				selectable={false}
				dateLabel={t('Then')}
				dateText={status}
				sizeText={(n) => (n.kind === 'dir' ? '—' : formatSize(n.size))}
				onopen={open}
				onmenu={showMenu}
				actions={(n) => {
					const b = back(n);
					return b ? [b] : [];
				}}
			/>
		</div>
	{/if}
{/if}

{#if menu}
	<Menu {...menu} onclose={() => (menu = null)} />
{/if}

{#if choosing}
	<FolderPicker
		title={t('Choose a folder')}
		action={t('Choose')}
		onclose={() => (choosing = false)}
		onpick={(id) => {
			choosing = false;
			goto(`/rewind?folder=${id}`);
		}}
	/>
{/if}

{#if restoring && time}
	<!-- Once it is done, the folder itself, as it is now: here it would look the same as before. -->
	<RollbackDialog id={folder} name={path.length > 1 ? path[path.length - 1].name : t('My files')} at={time} onclose={() => (restoring = false)} ondone={() => goto(folder === root ? '/' : `/folder/${folder}`)} />
{/if}
