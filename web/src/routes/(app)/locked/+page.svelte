<script lang="ts">
	// The locked folder (ADR 0064): photos and videos shown nowhere else, behind the account's password. By day, as
	// Photos shows them. It closes when one leaves the page, and after a minute with the page out of sight.
	import { Check, Download, FolderOutput, FolderLock, Plus, Trash2, X } from '@lucide/svelte';
	import { onDestroy, onMount } from 'svelte';
	import { api, ApiError, lockedSource, type Node } from '#lib/api.ts';
	import { onFilesChanged } from '#lib/events.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import Loading from '#lib/components/Loading.svelte';
	import { allTaken } from '#lib/pages.ts';
	import { fetchUrl, lockNodes, sayRefused } from '#lib/photoActions.svelte.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import { fileView, PHOTO_SIZES } from '#lib/view.svelte.ts';
	import { deletingNow } from '#lib/components/Deleting.svelte';
	import { confirm, hasDialog } from '#lib/components/Dialog.svelte';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import Field from '#lib/components/Field.svelte';
	import Menu, { type MenuItem } from '#lib/components/Menu.svelte';
	import PhotoLevels from '#lib/components/PhotoLevels.svelte';
	import PhotoSize, { ctrlWheel } from '#lib/components/PhotoSize.svelte';
	import PhotoTimeline from '#lib/components/PhotoTimeline.svelte';
	import SelectionBar from '#lib/components/SelectionBar.svelte';
	import Viewer from '#lib/components/Viewer.svelte';

	const AWAY_MS = 60_000;

	let open = $state(false);
	let password = $state('');
	let wrong = $state('');
	let busy = $state(false);
	let items = $state<Node[] | null>(null);
	let selected = $state(new Set<string>());
	let viewerId = $state<string | null>(null);
	let menu = $state<{ x: number; y: number; items: MenuItem[] } | null>(null);
	const chosen = $derived((items ?? []).filter((n) => selected.has(n.id)));
	const when = (n: Node) => n.taken_at || n.mtime;

	// Everything of it leaves the page with the lock, not only out of sight.
	function forget() {
		loads++;
		open = false;
		items = null;
		viewerId = menu = adding = null;
		taken = new Set();
		selected = new Set();
		password = '';
	}
	function lock() {
		forget();
		api.closeLocked();
	}
	// Closed by the server meanwhile: the password again, no error.
	function failed(e: unknown) {
		if (e instanceof ApiError && e.code === 'locked') forget();
		else toasts.error(e);
	}

	// Photos and videos to put in, chosen here: another page would close the folder.
	let adding = $state<Node[] | null>(null);
	let taken = $state(new Set<string>());
	async function add() {
		adding = [];
		taken = new Set();
		const now = () => adding !== null;
		try {
			const list = await allTaken(['images', 'videos'], (type, offset, limit) => api.browsePage({ type, sort: 'taken', ...fileView.listFilter }, offset, limit), (some) => now() && (adding = some), now);
			if (list && now()) adding = list;
		} catch (e) {
			adding = null;
			toasts.error(e);
		}
	}
	function put() {
		const chosen = adding!.filter((n) => taken.has(n.id));
		lockNodes(chosen, () => {
			adding = null;
			load();
		});
	}

	let loads = 0;
	async function load() {
		if (!open) return;
		const mine = ++loads;
		try {
			const list = await allTaken(['locked'], (_, offset, limit) => api.lockedItems(offset, limit), items ? undefined : (some) => mine === loads && (items = some), () => mine === loads);
			if (!list) return;
			items = list;
			selected = new Set([...selected].filter((id) => list.some((n) => n.id === id)));
		} catch (e) {
			if (mine === loads) failed(e);
		}
	}

	async function unlock(e: SubmitEvent) {
		e.preventDefault();
		if (busy) return;
		busy = true;
		wrong = '';
		try {
			await api.openLocked(password);
			password = '';
			open = true;
			load();
		} catch (e) {
			wrong = e instanceof Error ? e.message : String(e);
		} finally {
			busy = false;
		}
	}

	// A page left open where others pass: a minute out of sight and it is closed.
	let away: ReturnType<typeof setTimeout> | undefined;
	function seen() {
		clearTimeout(away);
		if (document.hidden && open) away = setTimeout(lock, AWAY_MS);
	}
	onMount(() => {
		// Whatever was open in this session before is closed: coming here always asks.
		api.closeLocked();
		addEventListener('pagehide', lock);
		return () => removeEventListener('pagehide', lock);
	});
	onDestroy(onFilesChanged(load));
	onDestroy(() => {
		clearTimeout(away);
		if (open) lock();
	});

	// One goes, and the next is shown, as in the ordinary viewer.
	function left(gone: Set<string>) {
		if (viewerId && gone.has(viewerId)) {
			const at = items!.findIndex((n) => n.id === viewerId);
			viewerId = (items!.slice(at + 1).find((n) => !gone.has(n.id)) ?? items!.slice(0, at).findLast((n) => !gone.has(n.id)))?.id ?? null;
		}
		items = items!.filter((n) => !gone.has(n.id));
		selected = new Set();
		load();
	}

	async function takeOut(list: Node[]) {
		try {
			const r = await api.unlockMany(list);
			sayRefused(r.refused);
			if (r.done.size) toasts.success(r.done.size === 1 ? t('Taken out; it is back in its folder') : t('{n} items taken out; they are back in their folders', { n: r.done.size }));
			if (items) left(r.done);
		} catch (e) {
			failed(e);
		}
	}

	async function purge(list: Node[]) {
		const ok = await confirm({
			title: list.length === 1 ? t('Delete forever?') : t('Delete {n} items forever?', { n: list.length }),
			body: t('What is deleted here does not go to the trash. This cannot be undone.'),
			confirm: t('Delete forever'),
			danger: true
		});
		if (!ok) return;
		try {
			const r = await api.purgeLocked(list);
			sayRefused(r.refused);
			deletingNow();
			if (items) left(r.done);
		} catch (e) {
			failed(e);
		}
	}

	// One at a time: a ZIP is made of what the other pages reach.
	async function download(list: Node[]) {
		for (const n of list) {
			fetchUrl(lockedSource.contentUrl(n.id, true), n.name);
			await new Promise((r) => setTimeout(r, 400)); // browsers drop downloads that start together
		}
	}

	const menuFor = (list: Node[]): MenuItem[] => [
		{ label: t('Take out of the locked folder'), icon: FolderOutput, action: () => takeOut(list) },
		{ label: t('Download'), icon: Download, action: () => download(list) },
		{ separator: true },
		{ label: t('Delete forever'), icon: Trash2, danger: true, action: () => purge(list) }
	];
	const button = 'flex h-10 items-center gap-2 rounded-md px-3 hover:bg-hover max-sm:px-2.5';
</script>

<svelte:head><title>{t('Locked folder')} · KeptBox</title></svelte:head>
<svelte:document onvisibilitychange={seen} />
<svelte:window onkeydown={(e) => e.key === 'Escape' && !hasDialog() && (adding = null)} />

<!-- It stays while the photos go by, so that day, month and year are at hand wherever one is (the owner, 2026-12-23). -->
<div class="sticky top-0 z-20 flex h-14 shrink-0 items-center gap-2 bg-bg px-4 md:px-6">
	<h1 class="me-auto truncate text-lg font-semibold tracking-tight">{t('Locked folder')}</h1>
	{#if open && !adding}
		<PhotoLevels />
		<PhotoSize />
		<button type="button" aria-label={t('Add')} title={t('Add')} class="grid size-9 place-items-center rounded-md text-muted hover:bg-hover hover:text-fg max-sm:size-11" onclick={add}><Plus size={20} /></button>
		<button type="button" aria-label={t('Lock')} class="flex h-9 items-center gap-2 rounded-md border border-line px-4 hover:bg-hover max-sm:size-11 max-sm:justify-center max-sm:border-0 max-sm:px-0" onclick={lock}><FolderLock size={16} class="max-sm:text-muted" /> <span class="max-sm:hidden">{t('Lock')}</span></button>
	{/if}
</div>

{#if !open}
	<form class="mx-auto mt-[8vh] flex w-full max-w-sm flex-col gap-4 px-4" onsubmit={unlock}>
		<div class="grid size-14 place-items-center self-center rounded-2xl bg-subtle text-muted"><FolderLock size={26} /></div>
		<p class="text-center text-muted">{t('Photos and videos you keep here are shown nowhere else in KeptBox.')}</p>
		<Field label={t('Account password')} type="password" autocomplete="current-password" required bind:value={password} error={wrong} />
		<button type="submit" disabled={busy || !password} class="h-10 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-50">{t('Open')}</button>
		<p class="text-center text-xs text-muted">{t('This is a lock, not encryption: whoever runs the server can read these files. For what nobody else may ever read there is the vault.')}</p>
	</form>
{:else if adding}
	<div class="sticky top-0 z-30 flex h-14 shrink-0 items-center gap-2 bg-accent-soft px-2 md:px-4">
		<button type="button" class="grid size-9 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Close')} onclick={() => (adding = null)}><X size={20} /></button>
		<h2 class="min-w-0 flex-1 truncate font-semibold">{taken.size ? t('{n} selected', { n: taken.size }) : t('Add')}</h2>
	</div>
	<div class="pt-2">
		<PhotoTimeline items={adding} bind:selected={taken} picking tile={PHOTO_SIZES[fileView.photoSize]} dateOf={when} onopen={() => {}} onmenu={() => {}} />
	</div>
	{#if taken.size}
		<button type="button" class="fixed bottom-6 left-1/2 z-40 flex h-12 -translate-x-1/2 items-center gap-2 rounded-full bg-accent px-6 font-medium text-accent-fg shadow-pop" onclick={put}>
			<Check size={18} /> {t('Add {n}', { n: taken.size })}
		</button>
	{/if}
{:else}
	{#if selected.size > 0 && items}
		<SelectionBar count={selected.size} total={items.length} onclear={() => (selected = new Set())} onall={() => (selected = new Set(items!.map((n) => n.id)))}>
			<button type="button" aria-label={t('Download')} class={button} onclick={() => download(chosen)}><Download size={16} class="text-muted" /> <span class="max-sm:hidden">{t('Download')}</span></button>
			<button type="button" aria-label={t('Take out of the locked folder')} class={button} onclick={() => takeOut(chosen)}><FolderOutput size={16} class="text-muted" /> <span class="max-sm:hidden">{t('Take out')}</span></button>
			<button type="button" aria-label={t('Delete forever')} class={[button, 'text-danger']} onclick={() => purge(chosen)}><Trash2 size={16} /> <span class="max-sm:hidden">{t('Delete forever')}</span></button>
		</SelectionBar>
	{/if}
	{#if items?.length}
		<p class="px-4 pb-3 text-sm text-muted md:px-6">{t('{n} items', { n: items.length })}</p>
		<div use:ctrlWheel>
			<PhotoTimeline {items} bind:selected tile={PHOTO_SIZES[fileView.photoSize]} dateOf={when} source={lockedSource} onopen={(n) => (viewerId = n.id)} onmenu={(n, x, y) => (menu = { x, y, items: menuFor(selected.has(n.id) ? chosen : [n]) })} />
		</div>
	{:else if !items}
		<Loading kind="photos" count={18} />
	{:else}
		<EmptyState icon={FolderLock} title={t('Nothing in the locked folder')} body={t('Add photos and videos with +, or select them elsewhere, open ⋮ and choose “Move to locked folder”.')} />
	{/if}
{/if}

{#if viewerId && items}
	<Viewer
		files={items}
		id={viewerId}
		source={lockedSource}
		tools={[
			{ label: t('Take out of the locked folder'), icon: FolderOutput, action: (n) => takeOut([n]) },
			{ label: t('Delete forever'), icon: Trash2, action: (n) => purge([n]) }
		]}
		onclose={() => (viewerId = null)}
		onnavigate={(next) => (viewerId = next)}
	/>
{/if}
{#if menu}
	<Menu items={menu.items} x={menu.x} y={menu.y} onclose={() => (menu = null)} />
{/if}
