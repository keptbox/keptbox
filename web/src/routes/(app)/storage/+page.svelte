<script module lang="ts">
	import type { StorageReport as Kept } from '#lib/api.ts';
	// As it was the last time, there at once while it is asked again; only for who saw it.
	let last: { user: string; report: Kept } | null = null;
</script>

<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import Loading from '#lib/components/Loading.svelte';
	import Unloaded from '#lib/components/Unloaded.svelte';
	import { ArrowDownWideNarrow, File, HardDrive, History, FolderLock, Trash2 } from '@lucide/svelte';
	import { onDestroy, untrack } from 'svelte';
	import { api, type FileFilter, type Node, type StorageReport } from '#lib/api.ts';
	import { onFilesChanged } from '#lib/events.ts';
	import { fileKinds, fileTypes } from '#lib/nav.ts';
	import { appendNew } from '#lib/pages.ts';
	import { session } from '#lib/session.svelte.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import { sayRefused } from '#lib/photoActions.svelte.ts';
	import CleanPhotos from '#lib/components/CleanPhotos.svelte';
	import DuplicateFiles from '#lib/components/DuplicateFiles.svelte';
	import FileIcon from '#lib/components/FileIcon.svelte';
	import Deleting, { deletingNow } from '#lib/components/Deleting.svelte';
	import FileList, { formatSize } from '#lib/components/FileList.svelte';
	import Menu, { type MenuItem } from '#lib/components/Menu.svelte';
	import SelectionBar from '#lib/components/SelectionBar.svelte';
	import Viewer from '#lib/components/Viewer.svelte';
	import { confirm } from '#lib/components/Dialog.svelte';

	const user = untrack(() => session.me?.user.id ?? '');
	let report = $state<StorageReport | null>(last?.user === user ? last.report : null);
	let failed = $state<unknown>(null); // why there is no list to show
	let selected = $state(new Set<string>());
	let viewerId = $state<string | null>(null);
	let menu = $state<{ x: number; y: number; items: MenuItem[] } | null>(null);

	async function load() {
		try {
			report = await api.storage();
			last = { user, report };
			failed = null;
		} catch (e) {
			if (report) toasts.error(e);
			else failed = e;
		}
	}
	load();
	onDestroy(onFilesChanged(load));

	const control = 'h-9 min-w-0 rounded-md border border-line bg-bg px-2 text-muted [@media(pointer:coarse)]:h-11';

	const rows = $derived.by(() => {
		if (!report) return [];
		const named = report.categories.map((c) => {
			const type = fileTypes.find((f) => f.kind === c.category);
			return { ...c, label: t(type?.label ?? 'Everything else'), icon: type?.icon ?? File, href: type ? `/type/${type.kind}` : null, other: false };
		});
		const all = [...named, { category: 'trash', label: t('Trash'), icon: Trash2, files: -1, bytes: report.trash_bytes, href: '/trash' as string | null, other: false }];
		if (report.locked_bytes) all.push({ category: 'locked', label: t('Locked folder'), icon: FolderLock, files: -1, bytes: report.locked_bytes, href: '/locked', other: false });
		// What else fills the disk (other accounts, other programs), for whoever the disk is the limit
		// of: an account without a quota, administrators too. Last and grey: it is not theirs to clean
		// here. With a quota the total is the share, no disk, and the rest of it is no one else's.
		const unlimited = !report.quota;
		const mine = all.reduce((sum, r) => sum + r.bytes, 0);
		const other = report.total_bytes != null && report.free_bytes != null ? report.total_bytes - report.free_bytes - mine : 0;
		const sorted = all.map((r) => ({ ...r, other: false })).sort((a, b) => b.bytes - a.bytes);
		return unlimited && other > 0 ? [...sorted, { category: 'other-disk', label: t('Other on this disk'), icon: HardDrive, files: -1, bytes: other, href: null, other: true }] : sorted;
	});
	const biggest = $derived(Math.max(1, ...rows.filter((r) => !r.other).map((r) => r.bytes)));

	// The clean-up list: filtered on the server, so it finds any file, not only the largest few.
	let files = $state<Node[]>([]);
	let listed = $state(false); // the list has come
	let unlisted = $state<unknown>(null); // why it has not
	let filter = $state<FileFilter>({ sort: 'size' });
	let seq = 0;
	let more = $state(false), fetching = $state(false);
	async function loadFiles() {
		const mine = ++seq;
		try {
			const got = await api.browsePage($state.snapshot(filter), 0, Math.min(1000, Math.max(200, untrack(() => files.length))));
			if (mine !== seq) return;
			const list = got.items;
			files = list;
			more = !!got.more;
			listed = true;
			unlisted = null;
			selected = new Set([...selected].filter((id) => list.some((n) => n.id === id)));
		} catch (e) {
			if (mine !== seq) return;
			// Another choice of files than those shown, or none yet: these are not its answer.
			files = [];
			more = false;
			selected = new Set();
			unlisted = e;
		}
	}
	// The next part, when the end of what is shown comes near (ADR 0052).
	async function loadMore() {
		if (!more || fetching) return;
		fetching = true;
		const mine = seq;
		try {
			const got = await api.browsePage($state.snapshot(filter), files.length, 500);
			if (mine !== seq) return;
			const merged = appendNew(files, got.items);
			files = merged.items;
			more = !!got.more && merged.added > 0;
		} catch (e) {
			toasts.error(e);
		} finally {
			fetching = false;
		}
	}
	$effect(() => {
		loadFiles();
	});
	onDestroy(onFilesChanged(loadFiles));

	const chosen = $derived(files.filter((n) => selected.has(n.id)));
	const chosenBytes = $derived(chosen.reduce((sum, n) => sum + n.size, 0));

	async function emptyTrash() {
		if (!(await confirm({ title: t('Empty the trash?'), body: t('Everything in it is deleted for good. This cannot be undone.'), confirm: t('Empty trash'), danger: true }))) return;
		try {
			const { deleted } = await api.emptyTrash();
			deletingNow();
			toasts.success(t('{n} items deleted for good', { n: deleted }));
		} catch (e) {
			toasts.error(e);
		}
		load();
	}

	async function moveToTrash(list: Node[]) {
		await api
			.trashMany(list) // in one request (K1770)
			.then((r) => sayRefused(r.refused))
			.catch((e) => toasts.error(e));
		selected = new Set();
		load();
		loadFiles();
	}
</script>

<svelte:head><title>{t('Storage')} · KeptBox</title></svelte:head>

<div class="flex h-14 shrink-0 items-center px-4 md:px-6">
	<h1 class="text-lg font-semibold tracking-tight">{t('Storage')}</h1>
</div>

<Deleting ondone={() => load()} />
{#if failed}
	<Unloaded why={failed} again={() => Promise.all([load(), loadFiles()])} />
{:else}
	<div class="px-4 pb-8 md:px-6 xl:grid xl:grid-cols-[minmax(0,1fr)_minmax(0,1fr)] xl:items-start xl:gap-10">
	<div class="min-w-0 space-y-8">
		<section aria-label={t('By type')}>
		{#if report}
			<p class="mb-3 text-muted">
				{session.me?.user.quota_bytes != null ? t('{size} of {size2} used.', { size: formatSize(session.me.used_bytes), size2: formatSize(session.me.user.quota_bytes) }) : t('{size} used.', { size: formatSize(session.me?.used_bytes ?? 0) })}
				{t('Items in the trash still count until they are deleted for good.')}
				{#if report.limited_by_disk}{t('The server’s disk has less room left than your share.')}{/if}
			</p>
			<ul class="max-w-2xl space-y-1">
				{#each rows as r (r.category)}
					<li>
						<svelte:element this={r.href ? 'a' : 'div'} href={r.href} class="block rounded-md px-2 py-2 hover:bg-hover">
							<div class="flex items-center gap-3">
								<r.icon size={17} class="shrink-0 text-muted" />
								<span class="me-auto font-medium">{r.label}</span>
								{#if r.files >= 0}<span class="text-xs text-muted tabular-nums">{r.files === 1 ? t('1 file') : t('{n} files', { n: r.files })}</span>{/if}
								<span class="w-20 text-end tabular-nums">{formatSize(r.bytes)}</span>
							</div>
							<div class="mt-1.5 h-1 rounded-full bg-line"><div class={['h-1 rounded-full', r.other ? 'bg-faint' : 'bg-accent']} style="width: {Math.min(100, (r.bytes / biggest) * 100)}%"></div></div>
						</svelte:element>
					</li>
				{/each}
			</ul>
		{:else}
			<!-- As much room as the sentence and the seven kinds take, so that what is below stays where it is. -->
			<div class="mb-3 h-5"></div>
			<Loading kind="bars" count={7} inset={false} />
		{/if}
		</section>

		{#if report?.largest_folders.length}
			<section aria-label={t('Largest folders')}>
				<h2 class="mb-2 font-semibold">{t('Largest folders')}</h2>
				<ul class="max-w-2xl">
					{#each report.largest_folders.slice(0, 10) as f (f.node.id)}
						<li>
							<a href="/folder/{f.node.id}" class="flex h-11 items-center gap-3 rounded-md px-2 hover:bg-hover">
								<FileIcon kind="folder" />
								<span class="me-auto truncate">{f.node.name}</span>
								<span class="text-muted tabular-nums">{formatSize(f.bytes)}</span>
							</a>
						</li>
					{/each}
				</ul>
			</section>
		{/if}

		<section aria-label={t('Clean up')}>
			<h2 class="mb-2 font-semibold">{t('Clean up')}</h2>
			<!-- The app's two ways in, at a click (K1019). -->
			<div class="mb-3 flex flex-wrap gap-2">
				<button type="button" aria-pressed={filter.sort === 'size'} class={['flex h-9 items-center gap-2 rounded-full border px-3', filter.sort === 'size' ? 'border-accent bg-accent-soft text-accent' : 'border-line hover:bg-hover']} onclick={() => (filter = { ...filter, sort: 'size' })}>
					<ArrowDownWideNarrow size={16} /> {t('Largest files')}
				</button>
				<button type="button" aria-pressed={filter.sort === 'oldest'} class={['flex h-9 items-center gap-2 rounded-full border px-3', filter.sort === 'oldest' ? 'border-accent bg-accent-soft text-accent' : 'border-line hover:bg-hover']} onclick={() => (filter = { ...filter, sort: 'oldest' })}>
					<History size={16} /> {t('Oldest files')}
				</button>
			</div>
			{#if report && report.trash_bytes > 0}
				<!-- The quickest space there is, first: as in the app's Clean up. -->
				<div class="mb-3 flex items-center gap-3 rounded-lg border border-line px-4 py-3">
					<Trash2 size={18} class="shrink-0 text-muted" />
					<p class="min-w-0 flex-1">{t('The trash holds {size}', { size: formatSize(report.trash_bytes) })}</p>
					<button type="button" class="h-9 shrink-0 rounded-md px-3 font-medium text-danger hover:bg-hover" onclick={emptyTrash}>{t('Empty trash')}</button>
				</div>
			{/if}
			<div class="mb-3 grid grid-cols-2 gap-2 sm:flex sm:flex-wrap">
				<select aria-label={t('Type')} class={control} bind:value={filter.type}>
					<option value={undefined}>{t('All types')}</option>
					{#each fileKinds as f (f.kind)}<option value={f.kind}>{t(f.label)}</option>{/each}
					<option value="other">{t('Everything else')}</option>
				</select>
				<select aria-label={t('Minimum size')} class={control} bind:value={filter.min_size}>
					<option value={undefined}>{t('Any size')}</option>
					<option value={10 * 1000 ** 2}>{t('Over 10 MB')}</option>
					<option value={100 * 1000 ** 2}>{t('Over 100 MB')}</option>
					<option value={1000 ** 3}>{t('Over 1 GB')}</option>
				</select>
				<select aria-label={t('Age')} class={control} bind:value={filter.older_than_days}>
					<option value={undefined}>{t('Any age')}</option>
					<option value={30}>{t('Not changed for 30 days')}</option>
					<option value={180}>{t('Not changed for 6 months')}</option>
					<option value={365}>{t('Not changed for a year')}</option>
				</select>
				<select aria-label={t('Order')} class={control} bind:value={filter.sort}>
					<option value="size">{t('Largest first')}</option>
					<option value="oldest">{t('Oldest first')}</option>
					<option value="date">{t('Newest first')}</option>
				</select>
			</div>
			{#if selected.size > 0}
				<SelectionBar inline count={selected.size} total={files.length} onclear={() => (selected = new Set())} onall={() => (selected = new Set(files.map((n) => n.id)))}>
					<button type="button" class="flex h-10 items-center gap-2 rounded-md px-3 text-danger hover:bg-hover" onclick={() => moveToTrash(chosen)}>
						<Trash2 size={16} /> {t('Move to trash')}
					</button>
				</SelectionBar>
				<p class="px-1 py-2 text-muted">{t('{size} selected. The space comes back when they leave the trash.', { size: formatSize(chosenBytes) })}</p>
			{/if}
			{#if unlisted}
				<Unloaded small why={unlisted} again={loadFiles} />
			{:else if !listed}
				<Loading inset={false} />
			{:else if files.length}
				<!-- Here a click chooses, so that what goes is picked one by one; looking at a file is in its menu. -->
				{#if selected.size === 0}<p class="px-1 pb-2 text-sm text-muted" data-cleanup-hint>{t('Click files to choose what goes; Select all, then click to leave some out.')}</p>{/if}
				<FileList entries={files} bind:selected onmenu={(n, x, y) => (menu = { x, y, items: [{ label: t('Open'), action: () => (viewerId = n.id) }] })} onend={more ? loadMore : undefined} />
				{#if more}<p class="mt-2 text-center text-xs text-muted" role="status">{t('Loading more…')}</p>{/if}
			{:else}
				<p class="py-6 text-muted">{t('No files match.')}</p>
			{/if}
		</section>
	</div>
	<div class="mt-8 min-w-0 space-y-8 xl:mt-0">
		<CleanPhotos />
		<DuplicateFiles onchanged={() => { load(); loadFiles(); }} />
	</div>
	</div>
{/if}

{#if menu}
	<Menu {...menu} onclose={() => (menu = null)} />
{/if}

{#if viewerId}
	<Viewer {files} id={viewerId} onclose={() => (viewerId = null)} onnavigate={(id) => (viewerId = id)} />
{/if}
