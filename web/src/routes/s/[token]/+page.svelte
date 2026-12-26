<script lang="ts">
	import { appendNew } from '#lib/pages.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import PasswordInput from '#lib/components/PasswordInput.svelte';
	import { page } from '$app/state';
	import { pushState } from '$app/navigation';
	import { ChevronRight, CircleCheck, Download, Eye, FolderDown, Inbox, KeyRound, Upload } from '@lucide/svelte';
	import { onMount } from 'svelte';
	import { lookBeside } from '#lib/model-files.ts';
	import { ApiError, api, fromPublic, publicApi, wholeFile, type Node, type PublicLinkInfo } from '#lib/api.ts';
	import ViewToggle from '#lib/components/ViewToggle.svelte';
	import SelectionBar from '#lib/components/SelectionBar.svelte';
	import Menu, { type MenuItem } from '#lib/components/Menu.svelte';
	import { sortNodes } from '#lib/sort.ts';
	import { fileView } from '#lib/view.svelte.ts';
	import type { LinkedFile } from '#lib/vault/link.ts';
	import { Uploads } from '#lib/uploads.svelte.ts';
	import { acceptOf, sayKinds } from '#lib/fileKinds.ts';
	import Logo from '#lib/components/Logo.svelte';
	import FileIcon, { kindOf } from '#lib/components/FileIcon.svelte';
	import FileListView, { formatDate, formatSize } from '#lib/components/FileList.svelte';
	import Viewer from '#lib/components/Viewer.svelte';

	const token = page.params.token!;
	const pub = publicApi(token);
	// What a 3D model names, in the folder that is open. Not where downloads are counted: each file would take one.
	const besideOn = () => (folderId && view.kind === 'ready' && view.info.downloads_left === null ? lookBeside(folderId, pub.children, (id) => wholeFile(pub.source.contentUrl(id))) : undefined);
	const box = new Uploads(pub.uploadsEndpoint, false);

	type View =
		| { kind: 'loading' }
		| { kind: 'password'; error?: string }
		| { kind: 'gone'; message: string }
		| { kind: 'ready'; info: PublicLinkInfo };

	let view = $state<View>({ kind: 'loading' });
	let password = $state('');
	let unlocking = $state(false);

	// Folder browsing
	let folderId = $state<string | null>(null);
	let entries = $state<Node[]>([]);
	let path = $state<Node[]>([]);
	let selected = $state(new Set<string>());
	let viewerId = $state<string | null>(null);
	let dragging = $state(0);
	let fileInput = $state<HTMLInputElement>();

	// Sorted and shown as the visitor chooses, remembered in their browser as on their own pages (K729).
	const shownEntries = $derived(sortNodes(entries, fileView.sortKey, fileView.sortDescending, undefined, fileView.firsts));
	const files = $derived(shownEntries.filter((e) => e.kind === 'file'));
	const chosen = $derived(entries.filter((e) => selected.has(e.id)));

	// A row's ⋮ (K814): take it, or start choosing with it.
	let menu = $state<{ x: number; y: number; items: MenuItem[] } | null>(null);
	function rowMenu(n: Node, x: number, y: number) {
		menu = {
			x,
			y,
			items: [
				{ label: n.kind === 'dir' ? t('Download as zip') : t('Download'), icon: Download, action: () => (n.kind === 'dir' ? (location.href = pub.zipUrl([n.id])) : download(n)) },
				{ label: t('Select'), icon: CircleCheck, action: () => (selected = new Set([...selected, n.id])) }
			]
		};
	}

	// Signed in on this server: what a link shows can be saved into one's own files (K729).
	let signedIn = $state(false);
	let saving = $state(false);
	let savedNote = $state<{ ok: boolean; text: string } | null>(null);

	async function saveMine(ids: string[]) {
		saving = true;
		savedNote = null;
		try {
			const items = await pub.save(ids);
			savedNote = { ok: true, text: items.length === 1 ? t('“{name}” is in your files now.', { name: items[0].name }) : t('{n} items are in your files now.', { n: items.length }) };
			selected = new Set();
		} catch (e) {
			savedNote = { ok: false, text: e instanceof Error ? e.message : t('Something went wrong.') };
		} finally {
			saving = false;
		}
	}

	// A vault file: the server has only sealed bytes, and the key is after the # of this address.
	const sealedHere = location.hash.startsWith('#v1.');
	let linked = $state<LinkedFile | null>(null);
	let previewable = $state(false);
	let film = $state(false);
	let plain = $state<Blob | null>(null);
	let shown = $state('');
	let opening = $state(false);
	let openError = $state('');

	async function reveal(): Promise<Blob | null> {
		if (plain) return plain;
		if (!root || !linked) return null;
		opening = true;
		openError = '';
		try {
			const { openLinked, shownType } = await import('#lib/vault/link.ts');
			const res = await fetch(pub.source.contentUrl(root.id, true), { credentials: 'same-origin' });
			if (!res.ok) throw new ApiError(res.status, 'http_error', t((await res.json().catch(() => null))?.error?.message ?? 'Something went wrong.'));
			// Only a type the page may show goes on the blob. Saved, it is plain bytes.
			const type = shownType(linked);
			plain = await openLinked(await res.blob(), linked, type ?? 'application/octet-stream');
			if (type) {
				film = type.startsWith('video/');
				shown = URL.createObjectURL(plain);
			}
			return plain;
		} catch (e) {
			openError = e instanceof ApiError ? e.message : t('This file could not be decrypted. It may have been changed or damaged.');
			return null;
		} finally {
			opening = false;
		}
	}

	async function saveLinked() {
		const blob = await reveal();
		if (!blob || !linked) return;
		const a = document.createElement('a');
		a.href = URL.createObjectURL(new Blob([blob], { type: 'application/octet-stream' }));
		a.download = linked.name;
		a.click();
		setTimeout(() => URL.revokeObjectURL(a.href), 60_000);
	}
	const root = $derived(view.kind === 'ready' ? fromPublic(view.info.root) : null);

	async function load() {
		try {
			const info = await pub.info();
			if (sealedHere) {
				const { readFragment, shownType } = await import('#lib/vault/link.ts');
				linked = readFragment(location.hash);
				previewable = !!linked && !!shownType(linked);
			}
			view = { kind: 'ready', info };
			api.me().then(
				() => (signedIn = true),
				() => {} // a visitor with no account here: nothing to save into
			);
			if (info.root.kind === 'dir' && info.allow_download) await openFolder(info.root.id);
		} catch (e) {
			if (e instanceof ApiError && e.code === 'password_required') view = { kind: 'password' };
			else if (e instanceof ApiError && e.status === 410) view = { kind: 'gone', message: e.message };
			else if (e instanceof ApiError && e.status === 404)
				view = { kind: 'gone', message: t('This link does not exist or was turned off by the person who shared it.') };
			else view = { kind: 'gone', message: e instanceof Error ? e.message : t('Something went wrong.') };
		}
	}

	// A folder of thousands opens with its first part at once; the rest follows, counted (K901). Each folder
	// opened is a step in the history: back goes up to the one before, as in the app (K912).
	const FIRST = 300, MORE = 2000;
	let arriving = $state<{ have: number; total: number } | null>(null);
	let openingFolder = $state(false);
	let folderSeq = 0;
	async function openFolder(id: string, step = true) {
		const seq = ++folderSeq;
		openingFolder = true;
		try {
			const [first, p] = await Promise.all([pub.childrenPage(id, 0, FIRST), pub.path(id)]);
			if (seq !== folderSeq) return;
			if (step && folderId && folderId !== id) pushState('', { ...page.state, folder: id });
			folderId = id;
			entries = first.items;
			path = p;
			selected = new Set();
			openingFolder = false;
			let items = first.items;
			const total = first.total ?? items.length;
			while (items.length < total) {
				arriving = { have: items.length, total };
				const next = await pub.childrenPage(id, items.length, MORE);
				if (seq !== folderSeq) return;
				const merged = appendNew(items, next.items); // each once, should the folder change meanwhile (K1102)
				if (!merged.added) break;
				items = merged.items;
				entries = items;
			}
			arriving = null;
		} finally {
			if (seq === folderSeq) openingFolder = false;
		}
	}
	// Back (or forward) to a folder of this page: open it without a new step.
	$effect(() => {
		const want = page.state.folder;
		if (view.kind !== 'ready') return;
		const target = want ?? view.info.root.id;
		if (folderId && target !== folderId && view.info.root.kind === 'dir') openFolder(target, false).catch(() => {});
	});

	async function unlock(e: SubmitEvent) {
		e.preventDefault();
		unlocking = true;
		try {
			await pub.unlock(password);
			password = '';
			view = { kind: 'loading' };
			await load();
		} catch (err) {
			view = { kind: 'password', error: err instanceof Error ? err.message : t('Wrong password') };
		} finally {
			unlocking = false;
		}
	}

	function open(n: Node) {
		if (n.kind === 'dir') openFolder(n.id).catch(() => {});
		else viewerId = n.id;
	}

	function download(n: Node) {
		const a = document.createElement('a');
		a.href = pub.source.contentUrl(n.id, true);
		a.download = n.name;
		a.click();
	}

	function addFiles(list: FileList | File[] | null | undefined) {
		const files = [...(list ?? [])];
		if (files.length && view.kind === 'ready') box.add(files, view.info.root.id);
	}

	function ondrop(e: DragEvent) {
		e.preventDefault();
		dragging = 0;
		// Folders cannot be dropped into an upload link: only their files would arrive, flattened.
		const items = [...(e.dataTransfer?.items ?? [])];
		if (items.some((i) => i.webkitGetAsEntry()?.isDirectory)) {
			const any = view.kind === 'ready' && !view.info.upload_types?.length; // else a zip may be refused too
			alert(any ? t('Folders cannot be uploaded here. Drop the files instead, or put them in a zip file.') : t('Folders cannot be uploaded here. Drop the files instead.'));
			return;
		}
		addFiles(e.dataTransfer?.files);
	}

	// A link for several has a folder with no name of its own: it says how many it holds (K813).
	const named = (name: string) => name || (view.kind === 'ready' && view.info.items ? t('{n} items', { n: view.info.items }) : '');

	onMount(load);
</script>

<svelte:head>
	<title>{view.kind === 'ready' ? `${named(view.info.root.name)} · KeptBox` : t('Shared with KeptBox')}</title>
	<meta name="robots" content="noindex, nofollow" />
	<meta name="referrer" content="no-referrer" />
</svelte:head>

<div class="flex min-h-dvh flex-col bg-subtle">
	<header class="flex h-14 items-center border-b border-line bg-bg px-4 md:px-6">
		<!-- The logo goes home, as everywhere (K805). -->
		<a href="/" class="flex items-center gap-2.5"><Logo size={22} /><span class="font-semibold tracking-tight">KeptBox</span></a>
	</header>

	<main class="mx-auto flex w-full max-w-5xl flex-1 flex-col px-4 py-6 md:px-6">
		{#if view.kind === 'loading'}
			<div class="m-auto size-6 animate-spin rounded-full border-2 border-line border-t-accent" role="status" aria-label={t('Loading')}></div>
		{:else if view.kind === 'gone'}
			<div class="m-auto max-w-sm text-center">
				<h1 class="text-lg font-semibold">{t('This link cannot be opened')}</h1>
				<p class="mt-2 leading-relaxed text-muted">{view.message}</p>
			</div>
		{:else if view.kind === 'password'}
			<form class="m-auto w-full max-w-sm rounded-xl border border-line bg-bg p-6 shadow-sm" onsubmit={unlock}>
				<div class="mb-4 grid size-11 place-items-center rounded-lg bg-accent-soft text-accent"><KeyRound size={22} /></div>
				<h1 class="text-lg font-semibold">{t('This link is protected')}</h1>
				<p class="mt-1 text-muted">{t('Enter the password you were given.')}</p>
				<div class="mt-4">
					<PasswordInput
						bind:value={password}
						required
						autocomplete="off"
						aria-label={t('Password')}
						class="h-10 rounded-md border border-line-strong bg-bg px-3 focus:border-accent focus:outline-none"
					/>
				</div>
				{#if view.error}<p class="mt-2 text-danger" role="alert">{view.error}</p>{/if}
				<button type="submit" disabled={unlocking} class="mt-4 h-10 w-full rounded-md bg-accent font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-60">
					{unlocking ? t('Checking…') : t('Open')}
				</button>
			</form>
		{:else}
			{@const info = view.info}

			{#if info.allow_upload}
				<!-- Upload box -->
				<section
					class={[
						'm-auto w-full max-w-xl rounded-xl border-2 border-dashed bg-bg p-8 text-center transition-colors',
						dragging ? 'border-accent bg-accent-soft' : 'border-line-strong'
					]}
					aria-label={t('Upload files')}
					ondragenter={(e) => (e.preventDefault(), dragging++)}
					ondragover={(e) => e.preventDefault()}
					ondragleave={() => (dragging = Math.max(0, dragging - 1))}
					{ondrop}
				>
					<div class="mx-auto mb-4 grid size-12 place-items-center rounded-xl bg-accent-soft text-accent"><Inbox size={24} /></div>
					<h1 class="text-lg font-semibold">{t('Send files to “{name}”', { name: info.root.name })}</h1>
					<p class="mx-auto mt-1 max-w-sm text-muted">
						{t('The folder\'s owner receives them. You cannot see what is already in this folder, and nothing there can be replaced.')}
					</p>
					{#if info.upload_types?.length}
						<p class="mx-auto mt-3 max-w-sm font-medium" data-testid="takes-only">{t('Takes only: {kinds}', { kinds: sayKinds(info.upload_types) })}</p>
					{/if}
					<input bind:this={fileInput} type="file" multiple hidden accept={acceptOf(info.upload_types)} onchange={() => (addFiles(fileInput?.files), fileInput && (fileInput.value = ''))} />
					<button type="button" class="mt-5 inline-flex h-10 items-center gap-2 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover" onclick={() => fileInput?.click()}>
						<Upload size={16} /> {t('Choose files')}
					</button>
					<p class="mt-2 text-xs text-faint">{t('or drop them here')}</p>

					{#if box.items.length}
						<ul class="mt-6 space-y-2 text-start">
							{#each box.items as u (u.id)}
								<li class="flex items-center gap-3 rounded-lg border border-line px-3 py-2">
									<FileIcon kind={kindOf(u.name)} />
									<div class="min-w-0 flex-1">
										<div class="truncate">{u.name}</div>
										{#if u.status === 'uploading' || u.status === 'queued'}
											<div class="mt-1 h-1 rounded-full bg-line">
												<div class="h-1 rounded-full bg-accent" style="width: {u.size ? (u.sent / u.size) * 100 : 100}%"></div>
											</div>
										{:else if u.status === 'error'}
											<div class="text-xs text-danger">{u.error}</div>
										{:else}
											<div class="text-xs text-muted">{formatSize(u.size)} · {u.status === 'done' ? t('Sent') : t('Canceled')}</div>
										{/if}
									</div>
									{#if u.status === 'done'}<CircleCheck size={18} class="text-accent" aria-label={t('Sent')} />{/if}
								</li>
							{/each}
						</ul>
					{/if}
				</section>
			{:else if root && root.kind === 'file' && linked}
				<!-- A vault file, opened here in the browser -->
				<section class="m-auto w-full max-w-md rounded-xl border border-line bg-bg p-6 text-center shadow-sm" aria-label={t('Encrypted file')}>
					{#if shown}
						{#if film}
							<!-- svelte-ignore a11y_media_has_caption -->
							<video src={shown} controls class="mb-4 max-h-[60dvh] w-full rounded-lg"></video>
						{:else}
							<img src={shown} alt={linked.name} class="mb-4 max-h-[60dvh] w-full rounded-lg object-contain" />
						{/if}
					{:else}
						<div class="mx-auto mb-4 grid size-16 place-items-center rounded-xl bg-subtle"><FileIcon kind={kindOf(linked.name)} size={34} /></div>
					{/if}
					<h1 class="text-lg font-semibold break-words">{linked.name}</h1>
					<p class="mt-1 text-muted">{formatSize(linked.size)}</p>
					<p class="mt-2 text-xs text-faint">{t('Encrypted. It is opened here in your browser, and the server cannot read it.')}</p>
					{#if info.downloads_left !== null}
						<p class="mt-1 text-xs text-faint">{info.downloads_left === 1 ? t('1 download left') : t('{n} downloads left', { n: info.downloads_left })}</p>
					{/if}
					{#if openError}<p class="mt-3 text-danger" role="alert">{openError}</p>{/if}
					{#if !crypto.subtle}
						<p class="mt-3 text-danger" role="alert">{t('Browsers encrypt only over https. Ask for a link that starts with https.')}</p>
					{:else}
					<div class="mt-5 flex justify-center gap-2">
						{#if !shown && previewable}
							<button type="button" disabled={opening} class="flex h-10 items-center gap-2 rounded-md border border-line px-4 hover:bg-hover disabled:opacity-60" onclick={reveal}><Eye size={16} /> {t('Preview')}</button>
						{/if}
						<button type="button" disabled={opening} class="flex h-10 items-center gap-2 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-60" onclick={saveLinked}><Download size={16} /> {opening ? t('Opening…') : t('Download')}</button>
					</div>
					{/if}
				</section>
			{:else if root && root.kind === 'file' && root.name.endsWith('.kbv')}
				<section class="m-auto w-full max-w-md rounded-xl border border-line bg-bg p-6 text-center shadow-sm">
					<h1 class="text-lg font-semibold">{t('This link is missing its key')}</h1>
					<p class="mt-2 text-muted">{t('Ask for the whole link: the part after the # opens the file.')}</p>
				</section>
			{:else if root && root.kind === 'file'}
				<!-- A single file -->
				<section class="m-auto w-full max-w-md rounded-xl border border-line bg-bg p-6 text-center shadow-sm">
					<div class="mx-auto mb-4 grid size-16 place-items-center rounded-xl bg-subtle"><FileIcon kind={kindOf(root.name)} size={34} /></div>
					<h1 class="text-lg font-semibold break-words">{root.name}</h1>
					<p class="mt-1 text-muted">{formatSize(root.size)} · {formatDate(root.mtime)}</p>
					{#if info.downloads_left !== null}
						<p class="mt-1 text-xs text-faint">{info.downloads_left === 1 ? t('1 download left') : t('{n} downloads left', { n: info.downloads_left ?? 0 })}</p>
					{/if}
					<div class="mt-5 flex justify-center gap-2">
						<button type="button" class="flex h-10 items-center gap-2 rounded-md border border-line px-4 hover:bg-hover" onclick={() => (viewerId = root.id)}>
							<Eye size={16} /> {t('Preview')}
						</button>
						<button type="button" class="flex h-10 items-center gap-2 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover" onclick={() => download(root)}>
							<Download size={16} /> {t('Download')}
						</button>
					</div>
					{#if signedIn}
						<button type="button" disabled={saving} class="mt-2 inline-flex h-10 items-center gap-2 rounded-md px-4 text-accent hover:bg-hover disabled:opacity-60" onclick={() => saveMine([])}>
							<FolderDown size={16} /> {t('Save to My files')}
						</button>
					{/if}
					{#if savedNote}<p class={['mt-2 text-sm', savedNote.ok ? 'text-muted' : 'text-danger']} role="status">{savedNote.text}{#if savedNote.ok} <a href="/" class="text-accent underline">{t('Open My files')}</a>{/if}</p>{/if}
				</section>
			{:else}
				<!-- A folder -->
				<nav class="mb-4 flex min-w-0 items-center gap-1 text-lg font-semibold" aria-label={t('Breadcrumb')}>
					{#each path as n, i (n.id)}
						{#if i > 0}<ChevronRight size={18} class="shrink-0 text-faint rtl:rotate-180" />{/if}
						{#if i === path.length - 1}
							<h1 class="truncate">{named(n.name)}</h1>
						{:else}
							<button type="button" class="truncate rounded px-1 text-muted hover:bg-hover hover:text-fg" onclick={() => openFolder(n.id)}>{named(n.name)}</button>
						{/if}
					{/each}
				</nav>
				<!-- Choose with the tick boxes, then take the chosen, or all of it, as one zip or into one's own files.
				     Choosing has the bar of one's own pages: Select all, Clear, and back ends it first (K814). -->
				{#if selected.size}
					<div class="mb-3 overflow-hidden rounded-lg border border-line">
						<SelectionBar inline count={selected.size} total={shownEntries.length} onclear={() => (selected = new Set())} onall={() => (selected = new Set(shownEntries.map((n) => n.id)))}>
							<a href={pub.zipUrl(chosen.map((n) => n.id))} download aria-label={t('Download as zip')} class="flex h-10 shrink-0 items-center gap-2 rounded-md px-3 hover:bg-hover max-sm:px-2.5">
								<Download size={16} class="text-muted" /> <span class="max-sm:hidden">{t('Download as zip')}</span>
							</a>
							{#if signedIn}
								<button type="button" disabled={saving} aria-label={t('Save the selected to My files')} class="flex h-10 shrink-0 items-center gap-2 rounded-md px-3 hover:bg-hover disabled:opacity-60 max-sm:px-2.5" onclick={() => saveMine(chosen.map((n) => n.id))}>
									<FolderDown size={16} class="text-muted" /> <span class="max-sm:hidden">{t('Save the selected to My files')}</span>
								</button>
							{/if}
						</SelectionBar>
					</div>
				{:else}
					<div class="mb-3 flex flex-wrap items-center gap-2" role="toolbar" aria-label={t('Actions')}>
						<a href={pub.zipUrl()} download class="flex h-9 shrink-0 items-center gap-2 rounded-md border border-line px-3 text-sm font-medium hover:bg-hover">
							<Download size={16} /> {t('Download all')}
						</a>
						{#if signedIn}
							<button type="button" disabled={saving} class="flex h-9 shrink-0 items-center gap-2 rounded-md border border-line px-3 text-sm font-medium hover:bg-hover disabled:opacity-60" onclick={() => saveMine([])}>
								<FolderDown size={16} /> {t('Save to My files')}
							</button>
						{/if}
						<div class="ms-auto"><ViewToggle /></div>
					</div>
				{/if}
				{#if savedNote}<p class={['mb-3 text-sm', savedNote.ok ? 'text-muted' : 'text-danger']} role="status">{savedNote.text}{#if savedNote.ok} <a href="/" class="text-accent underline">{t('Open My files')}</a>{/if}</p>{/if}
				{#if arriving}
					<p class="mb-2 text-sm text-muted" role="status">{t('{have} of {total} loaded…', { have: arriving.have.toLocaleString(), total: arriving.total.toLocaleString() })}</p>
				{/if}
				<div class={['overflow-hidden rounded-lg border border-line bg-bg transition-opacity', openingFolder && 'opacity-60']} aria-busy={openingFolder}>
					{#if entries.length}
						<FileListView entries={shownEntries} bind:selected source={pub.source} onopen={open} onmenu={rowMenu} view={fileView.mode} columns={fileView.columns} />
					{:else}
						<p class="px-4 py-12 text-center text-muted">{t('This folder is empty.')}</p>
					{/if}
				</div>
				<p class="mt-3 text-xs text-faint">{t('Click a file to preview it.')} {info.expires_at ? t('This link expires {date}.', { date: formatDate(info.expires_at) }) : ''}</p>
			{/if}
		{/if}
	</main>
</div>

{#if menu}
	<Menu {...menu} onclose={() => (menu = null)} />
{/if}

{#if viewerId && root}
	<Viewer
		files={root.kind === 'file' ? [root] : files}
		id={viewerId}
		source={{ ...pub.source, beside: besideOn }}
		onclose={() => (viewerId = null)}
		onnavigate={(id) => (viewerId = id)}
	/>
{/if}

<svelte:window onkeydown={(e) => folderId && e.key === 'Backspace' && path.length > 1 && !viewerId && openFolder(path.at(-2)!.id)} />
