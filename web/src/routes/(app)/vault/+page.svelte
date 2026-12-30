<script lang="ts">
	import { ChevronLeft, Download, Eye, Folder, FolderInput, Fingerprint, FolderPlus, Images, KeyRound, LifeBuoy, Link2, Lock, Pencil, Plus, RotateCw, ShieldAlert, Smartphone, Trash2, Upload, X } from '@lucide/svelte';
	import { onMount, untrack } from 'svelte';
	import { pushState } from '$app/navigation';
	import { page } from '$app/state';
	import CopyButton from '#lib/components/CopyButton.svelte';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { freeName } from '#lib/names.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import { ApiError, api, type Node } from '#lib/api.ts';
	import { player } from '#lib/player.svelte.ts';
	import { sortNodes } from '#lib/sort.ts';
	import { fileView } from '#lib/view.svelte.ts';
	import { filesFromDrop } from '#lib/uploads.svelte.ts';
	import { incoming } from '#lib/vault/incoming.ts';
	import { passkeysSupported } from '#lib/webauthn.ts';
	import { FOLDER_TYPE, THUMB_TYPE, isFolder, nodeOf, pathOf, vault, type VaultFile } from '#lib/vault/session.svelte.ts';
	import { confirm, prompt } from '#lib/components/Dialog.svelte';
	import Field from '#lib/components/Field.svelte';
	import FileIcon, { kindOf } from '#lib/components/FileIcon.svelte';
	import FileList, { formatSize } from '#lib/components/FileList.svelte';
	import Loading from '#lib/components/Loading.svelte';
	import Menu, { type MenuItem } from '#lib/components/Menu.svelte';
	import SelectionBar from '#lib/components/SelectionBar.svelte';
	import ShareDialog from '#lib/components/ShareDialog.svelte';
	import ViewToggle from '#lib/components/ViewToggle.svelte';
	import Viewer from '#lib/components/Viewer.svelte';

	const secure = !!crypto.subtle; // browsers leave it out over plain http, except on localhost
	let password = $state('');
	let repeat = $state('');
	let recoveryInput = $state('');
	let useRecovery = $state(false);
	let recovery = $state(''); // shown once, right after creating the vault
	let saved = $state(false);
	let understood = $state(false);
	let busy = $state(false);
	let error = $state('');
	let input = $state<HTMLInputElement>();
	let folderInput = $state<HTMLInputElement>();
	let selected = $state(new Set<string>());
	let viewerId = $state<string | null>(null);
	let menu = $state<{ x: number; y: number; above?: boolean; items: MenuItem[] } | null>(null);
	let media = $state<HTMLInputElement>();
	let sharing = $state<{ node: Node; fragment: string } | null>(null);

	let path = $state(''); // the vault folder on screen
	// Names are only known here, in the open vault: a search asks nothing of the server.
	let query = $state('');
	const fold = (s: string) => s.toLowerCase().replaceAll('ı', 'i').normalize('NFKD').replace(/[\u0300-\u036f]/g, '');
	const wanted = $derived(fold(query.trim()));
	// A folder's size is what is in it (K728): worked out here, the server cannot read the names.
	const folderSizes = $derived.by(() => {
		const out = new Map<string, number>();
		for (const f of vault.files) {
			if (isFolder(f)) continue;
			const parts = (f.folder ?? '').split('/').filter(Boolean);
			for (let i = 1; i <= parts.length; i++) {
				const at = parts.slice(0, i).join('/');
				out.set(at, (out.get(at) ?? 0) + f.size);
			}
		}
		return out;
	});
	const shown = $derived(
		sortNodes(
			vault.files
				.filter((f) => (wanted ? fold(f.name).includes(wanted) : (f.folder ?? '') === path))
				.map((f) => (isFolder(f) ? { ...nodeOf(f), size: folderSizes.get(pathOf(f)) ?? 0 } : nodeOf(f))),
			fileView.sortKey,
			fileView.sortDescending,
			undefined,
			fileView.firsts
		)
	);
	const folders = $derived(vault.files.filter(isFolder));
	const uploading = $derived(vault.uploads.filter((u) => u.file.type !== THUMB_TYPE && u.file.type !== FOLDER_TYPE)); // those go by themselves
	const UPLOADS_SHOWN = 30; // of a folder of thousands: what goes now, what failed, and the next ones
	const uploadsShown = $derived([...uploading.filter((u) => u.status !== 'queued'), ...uploading.filter((u) => u.status === 'queued')].slice(0, UPLOADS_SHOWN));
	const chosen = $derived(vault.files.filter((f) => selected.has(f.id)));
	const fileOf = (n: Node) => vault.files.find((f) => f.id === n.id);

	// One that came into force without having been shown is shown now; and what is on the screen counts as shown.
	$effect(() => {
		if (vault.late && !recovery) {
			saved = false;
			recovery = vault.late;
		}
		if (recovery && vault.status === 'open') vault.recoveryShown();
	});

	// Nothing stays selected or open across a lock.
	$effect(() => {
		if (vault.status !== 'open') {
			selected = new Set();
			viewerId = null;
		}
	});

	onMount(() => {
		// Over plain http the browser has no encryption to give: the page says so, and nothing is read (K1002).
		if (secure) load();
		return () => (incoming.files = []); // left without opening the vault: the choice goes too
	});

	// What was chosen in My files moves in once the vault is open: one unlock screen for all.
	$effect(() => {
		if (vault.status !== 'open' || recovery || !incoming.files.length) return;
		const list = incoming.files;
		incoming.files = [];
		untrack(() => {
			if (!folders.length) return moveHere(list, '');
			chooseFolder(innerWidth / 2 - 100, 120, (folder) => moveHere(list, folder));
		});
	});

	async function moveHere(list: Node[], folder: string) {
		const { moved, failed } = await vault.bringIn(list, folder);
		if (moved) toasts.success(t('Moved to the vault: {n}', { n: moved }));
		failed.forEach((line) => toasts.error(new Error(line)));
	}

	function chooseFolder(x: number, y: number, then: (folder: string) => void, skip: VaultFile[] = []) {
		const out = skip.filter(isFolder).map(pathOf);
		menu = {
			x,
			y,
			items: [
				{ label: t('Vault'), icon: Lock, action: () => then('') },
				...folders.filter((f) => !out.includes(pathOf(f))).map((f) => ({ label: pathOf(f), icon: Folder, action: () => then(pathOf(f)) }))
			]
		};
	}

	async function newFolder() {
		const name = await prompt({ title: t('New folder'), label: t('Folder name'), value: freeName(t('New folder'), vault.files.filter((f) => f.folder === path).map((f) => f.name)), confirm: t('Create') });
		if (name?.trim()) vault.addFolder(name.trim(), path).catch((e) => toasts.error(e));
	}

	function moveInside(list: VaultFile[], x: number, y: number) {
		chooseFolder(x, y, async (folder) => {
			for (const f of list) await vault.moveTo(f, folder).catch((e) => toasts.error(e));
			selected = new Set();
		}, list);
	}

	async function shareFile(f: VaultFile) {
		try {
			sharing = { node: nodeOf(f), fragment: await vault.linkFragment(f) };
		} catch (e) {
			toasts.error(e);
		}
	}

	function openEntry(n: Node) {
		const f = fileOf(n);
		if (f && isFolder(f)) {
			// Each folder opened is a step in the history: back goes up to the one before (K912).
			pushState('', { ...page.state, folder: pathOf(f) });
			path = pathOf(f);
			query = '';
			selected = new Set();
		} else viewerId = n.id;
	}
	// Back (or forward) in the browser: the folder of that step, without a new one.
	$effect(() => {
		const want = page.state.folder ?? '';
		untrack(() => {
			if (want === path) return;
			path = want;
			selected = new Set();
		});
	});
	// The Back button goes where the browser's would, when it is the step before; up a folder otherwise.
	function up() {
		if (page.state.folder !== undefined) history.back();
		else {
			path = path.includes('/') ? path.slice(0, path.lastIndexOf('/')) : '';
			selected = new Set();
		}
	}

	let problem = $state(''); // why there is no vault to show
	async function load() {
		problem = '';
		await vault.load().catch((e) => (problem = e instanceof Error ? e.message : String(e)));
	}

	let turn = 0;
	async function work(fn: () => Promise<void>, failure: string) {
		const mine = ++turn;
		busy = true;
		error = '';
		try {
			await fn();
			if (mine === turn) opened();
		} catch (e) {
			if (mine === turn) error = e instanceof ApiError ? e.message : failure; // the server's word, or none from it: not a wrong password
		} finally {
			if (mine === turn) busy = false;
		}
	}
	// What was typed goes as soon as the vault is open, not when its list has come: locked before that, it would still be in the field.
	function opened() {
		turn++;
		password = repeat = recoveryInput = '';
		busy = false;
	}
	$effect(() => {
		if (vault.status === 'open') untrack(opened);
	});

	function create(e: SubmitEvent) {
		e.preventDefault();
		if (password !== repeat) {
			error = t('The two passwords are not the same.');
			return;
		}
		work(async () => {
			recovery = await vault.create(password);
		}, t('The vault could not be created.'));
	}

	// Without the password and the recovery key nothing in the vault can be opened, by anyone: what is
	// left is to delete it and make a new one, after saying plainly what that means.
	async function startOver() {
		const sure = await confirm({
			title: t('Start the vault over?'),
			body: t('Without the password or the recovery key nobody can open it, not even the server. Starting over deletes everything in it for good.'),
			confirm: t('Delete everything in the vault'),
			danger: true
		});
		if (!sure) return;
		const password = await prompt({ title: t('Your account password'), label: t('Password'), value: '', confirm: t('Delete for good'), secret: 'account' });
		if (!password) return;
		busy = true;
		try {
			await api.deleteVault(password);
			vault.forgetSeen();
			useRecovery = false;
			error = '';
			await vault.load();
			toasts.success(t('The vault was deleted. Make a new one.'));
		} catch (e) {
			toasts.error(e);
		} finally {
			busy = false;
		}
	}

	function unlock(e: SubmitEvent) {
		e.preventDefault();
		if (useRecovery) work(() => vault.recover(recoveryInput, password), t('This recovery key does not open the vault.'));
		else work(() => vault.unlock(password), t('Wrong vault password'));
	}

	function add(files: globalThis.FileList | null | undefined) {
		vault.add(files ?? [], path);
		if (input) input.value = '';
	}

	async function addTree(list: { file: File; path: string }[], into: string) {
		const known = await vault.addTree(list, into);
		if (known) toasts.success(known === 1 ? t('1 file is in the vault already.') : t('{n} files are in the vault already.', { n: known }));
	}
	function addFolder() {
		addTree([...(folderInput?.files ?? [])].map((file) => ({ file, path: file.webkitRelativePath || file.name })), path).catch((e) => toasts.error(e));
		if (folderInput) folderInput.value = '';
	}

	let dragging = $state(0);
	async function ondrop(e: DragEvent) {
		e.preventDefault();
		dragging = 0;
		if (vault.status !== 'open' || recovery || !e.dataTransfer) return;
		const into = path; // a folder of thousands takes a while to read, and another may be on the screen by then
		try {
			const list = await filesFromDrop(e.dataTransfer);
			if (vault.status !== 'open') return; // locked meanwhile
			if (list.some((i) => i.path.includes('/'))) await addTree(list, into);
			else vault.add(list.map((i) => i.file), into);
		} catch (err) {
			toasts.error(err);
		}
	}

	async function download(list: VaultFile[]) {
		for (const f of list) {
			try {
				await vault.save(f);
			} catch (e) {
				if (e instanceof DOMException && e.name === 'AbortError') return; // locked meanwhile
				vault.progress = null;
				toasts.error(new Error(t('This file could not be decrypted. It may have been changed or damaged.')));
			}
		}
	}

	async function rename(f: VaultFile) {
		const name = await prompt({ title: t('Rename'), label: t('New name'), value: f.name, confirm: t('Rename') });
		if (name && name !== f.name) (isFolder(f) ? vault.renameFolder(f, name) : vault.rename(f, name)).catch((e) => toasts.error(e));
	}

	// The phones and computers that back up here while it is locked. Each is added on itself.
	function phonesMenu(el: HTMLElement) {
		const r = el.getBoundingClientRect();
		menu = {
			x: r.left,
			y: r.bottom + 4,
			items: vault.phones.map((p) => ({
				label: t('Stop {name} backing up here', { name: p.name }),
				icon: X,
				action: async () => {
					const ok = await confirm({ title: t('Stop {name} backing up here', { name: p.name }), body: t('What it sent stays; what it sends from now on is refused. For a lost or stolen device.'), confirm: t('Stop') });
					if (!ok) return;
					try {
						await vault.removePhone(p.key);
						toasts.success(t('{name} no longer backs up here.', { name: p.name }));
					} catch (e) {
						toasts.error(e);
					}
				}
			}))
		};
	}

	async function addPasskey() {
		try {
			await vault.addPasskey();
			toasts.success(t('This passkey now opens the vault.'));
		} catch (e) {
			if (!(e instanceof DOMException && e.name === 'NotAllowedError')) toasts.error(e); // left by hand
		}
	}

	async function forgetPasskeys() {
		if (await confirm({ title: t('Stop using passkeys'), body: t('The vault opens with its password again. Passkeys that were copied elsewhere stop working here.'), confirm: t('Stop using passkeys') })) vault.removePasskeys().catch((e) => toasts.error(e));
	}

	function passkey() {
		work(() => vault.unlockWithPasskey(), t('This passkey cannot open a vault.'));
	}

	async function changePassword() {
		const next = await prompt({
			title: t('Change vault password'),
			body: t('From now on the old password opens nothing. Someone who already has a copy of the server\'s data from before, and the old password, can still open what was in the vault then.'),
			label: t('New vault password'),
			value: '',
			confirm: t('Change'),
			secret: 'other'
		});
		if (!next) return;
		if (next.length < 10) return toasts.error(new Error(t('At least 10 characters.')));
		vault.changePassword(next).then(
			() => toasts.success(t('Vault password changed. The recovery key stays the same.')),
			(e) => toasts.error(e)
		);
	}

	// The old key stops opening the vault; the new one is shown once, as when the vault was made.
	async function newRecoveryKey() {
		const sure = await confirm({ title: t('New recovery key'), body: t('The recovery key you have now stops working. You will see the new one once, to save it.'), confirm: t('Make a new key') });
		if (!sure) return;
		try {
			saved = false;
			recovery = await vault.newRecoveryKey();
		} catch (e) {
			toasts.error(e);
		}
	}

	async function moveToTrash(list: VaultFile[]) {
		if (!list.length) return;
		const one = list.length === 1;
		const ok = await confirm({
			title: one ? t('Delete “{name}” for good?', { name: list[0].name }) : t('Delete {n} items for good?', { n: list.length }),
			body: t('What is deleted in the vault does not go to the trash: nobody could open it there.'),
			confirm: t('Delete for good')
		});
		if (!ok) return;
		selected = new Set();
		try {
			const refused = await vault.remove(list);
			if (refused.length) toasts.error(new Error(refused.length === 1 ? t('1 not deleted: {why}', { why: refused[0].message }) : t('{n} not deleted: {why}', { n: refused.length, why: refused[0].message })));
		} catch (e) {
			toasts.error(e);
		}
	}

	async function takeOut(list: VaultFile[]) {
		if (!list.length) return;
		const body = list.length === 1 ? t('“{name}” leaves the vault. The server can read it again.', { name: list[0].name }) : t('{n} files leave the vault. The server can read them again.', { n: list.length });
		if (!(await confirm({ title: t('Move to My files'), body, confirm: t('Move to My files') }))) return;
		let moved = 0;
		for (const f of list) {
			await vault.takeOut(f).then(
				() => moved++,
				(e) => toasts.error(new Error(`${f.name}: ${e instanceof Error ? e.message : e}`))
			);
		}
		if (moved) toasts.success(t('Moved to My files: {n}', { n: moved }));
		selected = new Set();
	}

	function showMenu(n: Node, x: number, y: number) {
		const f = fileOf(n);
		if (!f) return;
		menu = {
			x,
			y,
			items: [
				...(isFolder(f)
					? []
					: [
							{ label: t('Preview'), icon: Eye, action: () => (viewerId = n.id) },
							{ label: t('Download'), icon: Download, action: () => download([f]) }
						]),
				...(isFolder(f) ? [] : [{ label: t('Share link…'), icon: Link2, action: () => shareFile(f) }]),
				{ label: t('Rename'), icon: Pencil, action: () => rename(f) },
				{ label: t('Move to folder…'), icon: Folder, action: () => moveInside([f], x, y) },
				...(isFolder(f) ? [] : [{ label: t('Move to My files'), icon: FolderInput, action: () => takeOut([f]) }]),
				{ separator: true },
				{ label: t('Delete for good'), icon: Trash2, danger: true, action: () => moveToTrash([f]) }
			]
		};
	}

	function onkey(e: KeyboardEvent, list: Node[]) {
		if (e.key === 'Delete') {
			e.preventDefault();
			moveToTrash(vault.files.filter((f) => list.some((n) => n.id === f.id)));
		}
	}

	function saveRecovery() {
		const a = document.createElement('a');
		a.href = URL.createObjectURL(new Blob([`KeptBox vault recovery key\n\n${recovery}\n`], { type: 'text/plain' }));
		a.download = 'keptbox-vault-recovery-key.txt';
		a.click();
	}
</script>

<svelte:window
	onpointerdown={() => vault.touch()}
	onkeydown={() => vault.touch()}
	onbeforeunload={(e) => {
		if (vault.busy) e.preventDefault();
	}}
/>
<svelte:head><title>{t('Vault')} · KeptBox</title></svelte:head>

<div class="flex min-h-14 shrink-0 flex-wrap items-center gap-2 px-4 py-2 md:px-6">
	<h1 class="me-auto text-lg font-semibold tracking-tight">{t('Vault')}</h1>
	{#if vault.status === 'open' && !recovery}
		<button type="button" aria-label={t('Change vault password')} class="flex h-9 items-center gap-2 rounded-md border border-line px-4 hover:bg-hover max-sm:size-11 max-sm:justify-center max-sm:border-0 max-sm:px-0" onclick={changePassword}><KeyRound size={16} class="max-sm:text-muted" /> <span class="max-sm:hidden">{t('Change vault password')}</span></button>
		<button type="button" aria-label={t('New recovery key')} title={t('New recovery key')} class="flex h-9 items-center gap-2 rounded-md border border-line px-3 hover:bg-hover max-md:hidden" onclick={newRecoveryKey}><LifeBuoy size={16} /></button>
		<button type="button" aria-label={t('Lock')} disabled={vault.busy} class="flex h-9 items-center gap-2 rounded-md border border-line px-4 hover:bg-hover disabled:opacity-50 max-sm:size-11 max-sm:justify-center max-sm:border-0 max-sm:px-0" onclick={() => vault.lock()}><Lock size={16} class="max-sm:text-muted" /> <span class="max-sm:hidden">{t('Lock')}</span></button>
		<button type="button" class="hidden h-9 items-center gap-2 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover md:flex" onclick={() => input?.click()}><Upload size={16} /> {t('Upload')}</button>
		{#if passkeysSupported()}
			<button type="button" class="flex h-9 items-center gap-2 rounded-md border border-line px-3 hover:bg-hover max-md:hidden" onclick={vault.hasPasskey ? forgetPasskeys : addPasskey}>
				<Fingerprint size={16} /> {vault.hasPasskey ? t('Stop using passkeys') : t('Use a passkey')}
			</button>
		{/if}
		{#if vault.phones.length}
			<button type="button" class="flex h-9 items-center gap-2 rounded-md border border-line px-3 hover:bg-hover max-md:hidden" title={t('Devices that back up here while the vault is locked')} onclick={(e) => phonesMenu(e.currentTarget)}>
				<Smartphone size={16} /> {t('Devices')}
			</button>
		{/if}
		<ViewToggle />
		<input bind:this={input} type="file" multiple hidden aria-label={t('Add to the vault')} onchange={() => add(input?.files)} />
		<input bind:this={folderInput} type="file" webkitdirectory hidden aria-label={t('Upload folder')} onchange={addFolder} />
		<input bind:this={media} type="file" accept="image/*,video/*" multiple hidden aria-label={t('Upload photos or videos')} onchange={() => add(media?.files)} />
		<button type="button" aria-label={t('New folder')} class="flex h-9 items-center gap-2 rounded-md border border-line px-3 hover:bg-hover max-md:hidden" onclick={newFolder}><FolderPlus size={16} /></button>
		<button type="button" aria-label={t('Upload folder')} title={t('Upload folder')} class="flex h-9 items-center gap-2 rounded-md border border-line px-3 hover:bg-hover max-md:hidden" onclick={() => folderInput?.click()}><FolderInput size={16} /></button>
	{/if}
</div>

<div
	role="region"
	aria-label={t('Vault')}
	class={['relative min-h-[50vh] pb-24', vault.status !== 'open' || recovery ? 'px-4 md:px-6' : '']}
	ondragenter={(e) => (e.preventDefault(), vault.status === 'open' && dragging++)}
	ondragover={(e) => e.preventDefault()}
	ondragleave={() => (dragging = Math.max(0, dragging - 1))}
	{ondrop}
>
	{#if dragging > 0}
		<!-- Over the list, as in My files (K915): it was under it, seen only where the list ended. -->
		<div class="pointer-events-none absolute inset-2 z-20 grid justify-items-center rounded-xl border-2 border-dashed border-accent bg-accent-soft/80" data-drop>
			<div class="sticky top-[40vh] flex h-fit flex-col items-center gap-2 text-accent">
				<Lock size={28} />
				<p class="font-medium">{t('Drop to encrypt into the vault')}</p>
			</div>
		</div>
	{/if}
	{#if !secure}
		<section class="max-w-xl space-y-2" role="alert">
			<h2 class="font-semibold">{t('The vault needs a secure address')}</h2>
			<p class="text-muted">{t('Browsers encrypt only over https. Open KeptBox at its https address, or use the app.')}</p>
		</section>
	{:else if recovery}
		<section class="max-w-xl space-y-3" aria-label={t('Recovery key')}>
			<h2 class="font-semibold">{t('Save your recovery key')}</h2>
			<p class="text-muted">{t('The only way in if you forget the password. Keep it safe, away from this server. Shown once.')}</p>
			<code class="block rounded-lg border border-line bg-subtle p-3 font-mono text-[15px] break-all" data-testid="recovery-key">{recovery}</code>
			<div class="flex gap-2">
				<CopyButton text={recovery} />
				<button type="button" class="h-9 rounded-md border border-line px-4 hover:bg-hover" onclick={saveRecovery}>{t('Save as a file')}</button>
			</div>
			<label class="flex items-center gap-2"><input type="checkbox" bind:checked={saved} class="accent-[var(--kc-accent)]" /> {t('I have saved it')}</label>
			<button type="button" disabled={!saved} class="h-10 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-50" onclick={() => (recovery = '')}>{t('Continue')}</button>
		</section>
	{:else if vault.status === 'loading'}
		{#if problem}
			<p class="flex flex-wrap items-center gap-x-3 gap-y-1 text-muted" role="alert">
				{problem} <button type="button" class="font-medium text-accent hover:underline" onclick={load}>{t('Try again')}</button>
			</p>
		{:else}
			<Loading inset={false} count={4} />
		{/if}
	{:else if vault.status === 'app-only'}
		<!-- Never the form to make a vault: there is one, kept from browsers by the owner's choice. -->
		<section class="max-w-md space-y-3" data-app-only>
			<p class="flex gap-2 leading-relaxed"><Smartphone size={18} class="mt-0.5 shrink-0 text-muted" /> <span>{t('This vault opens only in the KeptBox app, as you chose there.')}</span></p>
			<p class="text-muted">{t('To open it here again, turn it off in the app: Vault, More actions.')}</p>
		</section>
	{:else if vault.status === 'none'}
		<form class="max-w-md space-y-4" onsubmit={create}>
			<p class="leading-relaxed text-muted">{t('Encrypted in this browser before upload. Nobody else can read them or their names, not even the server.')}</p>
			<p class="flex gap-2 rounded-lg border border-line bg-subtle p-3 leading-relaxed">
				<ShieldAlert size={18} class="mt-0.5 shrink-0 text-danger" />
				<span>{t('Lose both the vault password and the recovery key and the files are gone for good. The vault is new and not yet reviewed by an outside expert: keep other copies of what matters.')}</span>
			</p>
			<Field label={t('Vault password')} type="password" bind:value={password} required minlength={10} autocomplete="off" hint={t('At least 10 characters. Use a different one from your account password.')} />
			<Field label={t('Repeat the vault password')} type="password" bind:value={repeat} required autocomplete="off" />
			<label class="flex items-start gap-2"><input type="checkbox" required bind:checked={understood} class="mt-1 accent-[var(--kc-accent)]" /> {t('I understand that nobody can get my files back for me')}</label>
			{#if error}<p class="text-danger" role="alert">{error}</p>{/if}
			<button type="submit" disabled={busy} class="h-10 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-60">{busy ? t('Creating…') : t('Create the vault')}</button>
		</form>
	{:else if vault.status === 'locked'}
		{#if vault.anew}
			<p class="mb-5 flex max-w-md gap-2 rounded-lg border border-line p-3 leading-relaxed" role="alert"><ShieldAlert size={18} class="mt-0.5 shrink-0 text-danger" /> <span>{t('The vault was started over on another device. Open it again.')}</span></p>
		{/if}
		{#if vault.older}
			<!-- The server offered an older vault than this browser saw (review F10). -->
			<section class="mb-5 max-w-md space-y-2 rounded-lg border border-line p-3" role="alert" data-older-header>
				<p class="flex gap-2 leading-relaxed"><ShieldAlert size={18} class="mt-0.5 shrink-0 text-danger" /> <span>{t('The server\'s vault is older than the one this browser saw (change {now}, seen {seen}). Fine if you started it over elsewhere; if not, the server may have been rolled back.', { now: String(vault.older.now), seen: String(vault.older.seen) })}</span></p>
				<div class="flex justify-end"><button type="button" class="h-9 rounded-md border border-line px-3 hover:bg-hover" onclick={() => vault.acceptOlder()}>{t('I know why, carry on')}</button></div>
			</section>
		{/if}
		<form class="max-w-md space-y-4" onsubmit={unlock}>
			{#if useRecovery}
				<Field label={t('Recovery key')} bind:value={recoveryInput} required autocomplete="off" />
				<Field label={t('New vault password')} type="password" bind:value={password} required minlength={10} autocomplete="off" hint={t('At least 10 characters.')} />
			{:else}
				<Field label={t('Vault password')} type="password" bind:value={password} required autocomplete="off" />
			{/if}
			{#if error}<p class="text-danger" role="alert">{error}</p>{/if}
			<div class="flex flex-wrap items-center gap-3">
				<button type="submit" disabled={busy} class="h-10 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-60">{busy ? t('Opening…') : t('Open the vault')}</button>
				<button type="button" class="text-muted underline-offset-2 hover:underline" onclick={() => ((useRecovery = !useRecovery), (error = ''))}>{useRecovery ? t('Use the vault password') : t('Forgot it? Use the recovery key')}</button>
				{#if vault.hasPasskey && !useRecovery}
					<button type="button" disabled={busy} class="flex h-10 items-center justify-center gap-2 rounded-md border border-line px-4 hover:bg-hover" onclick={passkey}><Fingerprint size={16} /> {t('Open with a passkey')}</button>
				{/if}
				{#if useRecovery}
					<button type="button" disabled={busy} class="text-danger underline-offset-2 hover:underline" onclick={startOver}>{t('Lost the recovery key too?')}</button>
				{/if}
			</div>
		</form>
	{:else if vault.status === 'open'}
		{#if vault.moving}
			<p class="mb-3 px-4 text-muted md:px-6" role="status">{t('Moving {i} of {n}', { i: vault.moving.index, n: vault.moving.total })} · {vault.moving.name}</p>
		{/if}
		{#if vault.unfinished}
			<p class="mb-3 flex flex-wrap items-center gap-3 px-4 text-muted md:px-6" role="status">
				{t('{n} uploads were interrupted. Add the same files again to continue.', { n: vault.unfinished })}
				<button type="button" class="underline underline-offset-2 hover:text-fg" onclick={() => vault.discardUnfinished()}>{t('Cancel')}</button>
			</p>
		{/if}
		{#if uploading.length}
			<!-- At the foot, as My files' uploads are (K915), not above the search. -->
			<ul class="fixed end-4 bottom-4 z-40 max-h-80 w-[min(24rem,calc(100vw-2rem))] space-y-1 overflow-y-auto rounded-lg border border-line bg-bg p-2 shadow-pop" aria-label={t('Uploads')}>
				{#if uploading.length > UPLOADS_SHOWN}
					<li class="flex items-center gap-2 px-3 py-1 text-muted">
						<span class="flex-1">{t('{n} files', { n: uploading.length })}</span>
						<button type="button" class="font-medium text-accent hover:underline" onclick={() => vault.cancelAll()}>{t('Cancel all')}</button>
					</li>
				{/if}
				{#each uploadsShown as u (u.id)}
					<li class="flex items-center gap-3 rounded-lg border border-line px-3 py-2">
						<FileIcon kind={kindOf(u.file.name)} />
						<div class="min-w-0 flex-1">
							<div class="truncate">{u.file.name}</div>
							{#if u.status === 'error'}
								<div class="text-xs break-words text-danger">{u.error}</div>
							{:else if u.status === 'queued'}
								<div class="text-xs text-muted">{t('Waiting')}</div>
							{:else if u.status === 'retrying'}
								<div class="text-xs text-muted">{t('Network error')} · {t('Waiting…')}</div>
							{:else}
								<div class="text-xs text-muted tabular-nums">{t('{size} of {size2}', { size: formatSize(u.sent), size2: formatSize(u.total) })}{u.speed ? ` · ${formatSize(u.speed)}/s` : ''}</div>
							{/if}
							<div class="mt-1 h-1 rounded-full bg-line"><div class="h-1 rounded-full bg-accent" style="width: {(u.sent / u.total) * 100}%"></div></div>
						</div>
						{#if u.status === 'error'}
							<button type="button" class="grid size-9 place-items-center rounded-md text-muted hover:bg-hover hover:text-fg" aria-label={t('Retry {name}', { name: u.file.name })} onclick={() => vault.retry(u)}><RotateCw size={16} /></button>
						{/if}
						<button type="button" class="grid size-9 place-items-center rounded-md text-muted hover:bg-hover hover:text-fg" aria-label={t('Cancel {name}', { name: u.file.name })} onclick={() => vault.cancel(u)}><X size={16} /></button>
					</li>
				{/each}
			</ul>
		{/if}
		{#if vault.unreadable}
			<p class="mb-3 px-4 text-danger md:px-6" role="alert">{t('{n} items could not be read with this vault key.', { n: vault.unreadable })}</p>
		{/if}
		{#if vault.files.length}
			<div class="mb-2 px-4 md:px-6">
				<input type="search" bind:value={query} aria-label={t('Search in the vault')} placeholder={t('Search in the vault')} class="h-9 w-full max-w-sm rounded-md border border-line bg-bg px-3" />
			</div>
		{/if}
		{#if path && !wanted}
			<div class="mb-2 flex items-center gap-1 px-2 md:px-4">
				<button type="button" aria-label={t('Back')} class="grid size-9 place-items-center rounded-md hover:bg-hover" onclick={up}><ChevronLeft size={18} /></button>
				<h2 class="truncate font-semibold">{path}</h2>
			</div>
		{/if}
		{#if !vault.listed && !vault.uploads.length}
			{#if vault.unlisted}
				<p class="px-4 py-12 text-center text-muted" role="alert">
					{vault.unlisted} <button type="button" class="ms-1 font-medium text-accent hover:underline" onclick={() => vault.look()}>{t('Try again')}</button>
				</p>
			{:else}
				<Loading />
			{/if}
		{:else if vault.files.length === 0 && !vault.uploads.length}
			<p class="py-12 text-center text-muted">{t('Nothing in the vault yet. Files you upload here are encrypted before they leave this browser.')}</p>
		{:else}
			<div>
				{#if selected.size > 0}
					<SelectionBar count={selected.size} total={shown.length} onclear={() => (selected = new Set())} onall={() => (selected = new Set(shown.map((n) => n.id)))} onmore={chosen.length === 1 ? (x, y) => showMenu(nodeOf(chosen[0]), x, y) : undefined}>
						<button type="button" aria-label={t('Download')} class="flex h-10 items-center gap-2 rounded-md px-3 hover:bg-hover max-sm:px-2.5" onclick={() => download(chosen)}>
							<Download size={16} class="text-muted" /> <span class="max-sm:hidden">{t('Download')}</span>
						</button>
						<button type="button" aria-label={t('Move to folder…')} class="flex h-10 items-center gap-2 rounded-md px-3 hover:bg-hover max-sm:px-2.5" onclick={(e) => moveInside(chosen, e.clientX, e.clientY)}>
							<Folder size={16} class="text-muted" /> <span class="max-sm:hidden">{t('Move to folder…')}</span>
						</button>
						<button type="button" aria-label={t('Move to My files')} class="flex h-10 items-center gap-2 rounded-md px-3 hover:bg-hover max-sm:px-2.5" onclick={() => takeOut(chosen)}>
							<FolderInput size={16} class="text-muted" /> <span class="max-sm:hidden">{t('Move to My files')}</span>
						</button>
						<button type="button" aria-label={t('Delete for good')} class="flex h-10 items-center gap-2 rounded-md px-3 text-danger hover:bg-hover max-sm:px-2.5" onclick={() => moveToTrash(chosen)}>
							<Trash2 size={16} /> <span class="max-sm:hidden">{t('Delete for good')}</span>
						</button>
					</SelectionBar>
				{/if}
				{#if wanted && !shown.length}<p class="px-4 py-8 text-center text-muted md:px-6">{t('Nothing found')}</p>{/if}
				<FileList entries={shown} bind:selected view={fileView.mode} columns={fileView.columns} source={vault.source} onopen={openEntry} dateText={wanted ? (n) => fileOf(n)?.folder || t('Vault') : undefined} onmenu={showMenu} {onkey} />
			</div>
		{/if}
	{/if}
</div>

{#if vault.progress}
	<!-- A file being opened says how far, at the foot (K915). -->
	<p class="pointer-events-none fixed bottom-4 start-1/2 z-30 -translate-x-1/2 rounded-full border border-line bg-bg px-4 py-1.5 text-sm text-muted shadow-pop" role="status">{vault.progress.name} · {Math.round((vault.progress.done / vault.progress.total) * 100)}%</p>
{/if}

{#if vault.status === 'open' && !recovery}
	<!-- On a phone the thumb reaches the bottom of the screen, not the top. -->
	<button
		type="button"
		aria-label={t('Add')}
		style="bottom: {player.current ? `${player.barHeight + 12}px` : '1.25rem'}"
		class="fixed end-5 z-20 grid size-[54px] place-items-center rounded-2xl border border-line bg-accent text-accent-fg shadow-pop hover:bg-accent-hover md:hidden"
		onclick={(e) => {
			menu = {
				x: window.innerWidth,
				y: e.currentTarget.getBoundingClientRect().top - 10,
				above: true,
				items: [
					{ label: t('Upload photos or videos'), icon: Images, now: true, action: () => media?.click() },
					{ label: t('Upload files'), icon: Upload, now: true, action: () => input?.click() },
					{ label: t('Upload folder'), icon: FolderInput, now: true, action: () => folderInput?.click() },
					{ label: t('New folder'), icon: FolderPlus, action: newFolder }
				]
			};
		}}
	>
		<Plus size={24} />
	</button>
{/if}

{#if sharing && vault.status === 'open'}
	<ShareDialog node={sharing.node} fragment={sharing.fragment} onclose={() => (sharing = null)} />
{/if}

{#if viewerId && vault.status === 'open'}
	<Viewer files={shown.filter((n) => n.kind === 'file')} id={viewerId} source={vault.source} onclose={() => (viewerId = null)} onnavigate={(id) => (viewerId = id)} />
{/if}

{#if menu}
	<Menu {...menu} onclose={() => (menu = null)} />
{/if}
