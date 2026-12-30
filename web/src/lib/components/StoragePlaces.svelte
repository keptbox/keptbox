<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import { freeName, offered } from '#lib/names.ts';
	import { ChevronLeft, ChevronRight, Cloud, Folder, FolderPlus, HardDrive, Pencil, Plus, Trash2, X } from '@lucide/svelte';
	import { onDestroy, onMount, tick } from 'svelte';
	import { listing } from '#lib/disks.svelte.ts';
	import { api, ApiError, type AdminStorage, type AdminUser, type DiskPerson, type FolderHere, type ManagedDisk, type ServerFolder } from '#lib/api.ts';
	import { session } from '#lib/session.svelte.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import { formatSize } from './FileList.svelte';
	import Field from './Field.svelte';
	import Unloaded from './Unloaded.svelte';
	import { confirm, prompt } from './Dialog.svelte';

	let { users }: { users: AdminUser[] } = $props();

	let storage = $state<AdminStorage | null>(null);
	let adding = $state<'disk' | 'backup' | null>(null);
	let dialog = $state<HTMLDialogElement>();

	// The form
	let trail = $state<string[]>([]); // the folders opened, the last one the one looked at
	const path = $derived(trail.at(-1) ?? '');
	let folders = $state<ServerFolder[] | null>(null);
	let here = $state<FolderHere | null>(null);
	let naming = $state(false);
	let folderName = $state('');
	let newFolder = $state(''); // made in path when the form is sent, with the password
	let name = $state('');
	let named = $state(false); // typed over: until then the name follows the folder
	let password = $state('');
	let busy = $state(false);

	// What went wrong is said where it is put right: at the folder, the name or the password. The rest is
	// beside the buttons, which stay in sight however long the form is.
	type Spot = 'folder' | 'name' | 'password' | 'form';
	const spots: Record<string, Spot> = {
		wrong_password: 'password', name_taken: 'name', invalid_name: 'name', overlaps_backup: 'folder', disk_away: 'folder',
		place_not_allowed: 'folder', place_not_folder: 'folder', place_data_folder: 'folder', place_home: 'folder', place_program: 'folder', place_exists: 'folder', place_not_writable: 'folder'
	};
	let problem = $state<{ at: Spot; text: string } | null>(null);
	const at = (spot: Spot) => (problem?.at === spot ? problem.text : '');
	async function show(e: unknown, spot?: Spot) {
		const code = e instanceof ApiError ? e.code : '';
		problem = { at: spot ?? spots[code] ?? 'form', text: e instanceof Error ? e.message : t('Something went wrong') };
		await tick();
		const open = dialog ?? editDialog ?? cloudDialog;
		open?.querySelector('[role=alert]')?.scrollIntoView({ block: 'center' });
		open?.querySelector<HTMLElement>('[aria-invalid=true]')?.focus({ preventScroll: true });
	}

	let again: ReturnType<typeof setTimeout> | undefined;
	onDestroy(() => clearTimeout(again));
	let failed = $state<unknown>(null); // why they are not here
	const load = async () => {
		try {
			storage = await api.adminStorage();
			// A disk being listed: asked again in a while, so that what it found grows (K1777).
			clearTimeout(again);
			if (storage.disks.some((d) => d.indexing != null)) again = setTimeout(load, 4000);
			if (storage.rclone) {
				const r = await api.rcloneRemotes();
				remotes = r.items;
				kinds = r.types ?? {};
			}
			failed = null;
		} catch (e) {
			if (storage) toasts.error(e);
			else failed = e;
		}
	};

	// What an rclone remote is, in words (K1753): "server:" alone said nothing. Brand names stay as they are.
	let kinds = $state<Record<string, string>>({});
	const kindNames: Record<string, string> = {
		drive: 'Google Drive', onedrive: 'OneDrive', dropbox: 'Dropbox', box: 'Box', pcloud: 'pCloud', mega: 'MEGA',
		protondrive: 'Proton Drive', b2: 'Backblaze B2', s3: 'S3', googlecloudstorage: 'Google Cloud Storage', azureblob: 'Azure Blob',
		jottacloud: 'Jottacloud', koofr: 'Koofr', yandex: 'Yandex Disk', webdav: 'WebDAV', ftp: 'FTP', nextcloud: 'Nextcloud'
	};
	function kindOf(remote: string): string {
		const k = kinds[remote];
		if (!k) return '';
		if (k === 'sftp') return t('Another server (SFTP)');
		if (k === 'smb') return t('Windows share (SMB)');
		if (k === 'local') return t('A folder on this server');
		if (k === 'crypt') return t('Encrypted by rclone');
		return kindNames[k] ?? k;
	}
	// "rclone:server:KeptBox" → "server:"
	const remoteOf = (spec: string) => spec.replace(/^rclone:/, '').split(':')[0] + ':';
	onMount(load);

	let asked = 0;
	async function browse(to: string[]) {
		problem = null;
		const mine = ++asked;
		try {
			const r = await api.adminFolders(to.at(-1) ?? '', adding === 'disk');
			if (mine !== asked) return; // another folder was opened meanwhile
			folders = r.items;
			here = r.here ?? null;
			trail = to;
			naming = false;
			newFolder = folderName = '';
			if (!named) name = here?.choose ? (path.split('/').pop() ?? '') : '';
		} catch (e) {
			if (mine === asked) show(e, 'folder');
		}
	}
	function back() {
		if (newFolder) browse(trail);
		else browse(trail.slice(0, -1));
	}
	function makeFolder() {
		const n = folderName.trim();
		if (!n) return;
		problem = null;
		if (folders?.some((f) => f.name === n)) return void show(new Error(t('a folder of this name is already there')), 'folder');
		newFolder = n;
		naming = false;
		if (!named) name = n;
	}
	const chosen = $derived(!!path && (!!newFolder || !!here?.choose));

	// A disk's choices (ADR 0044): how it shows, who reaches it and how, a limit for those who write.
	type Access = 'none' | 'read' | 'write';
	const GB = 1024 ** 3;
	const NO_LIMIT = 2 ** 60; // a person's own "no limit" when everyone else has one
	const limits: [string, string][] = [
		['none', t('No limit')],
		...[10, 50, 100, 250, 500].map((g) => [String(g * GB), `${g} GB`] as [string, string]),
		...[1, 2, 4].map((tb) => [String(tb * 1024 * GB), `${tb} TB`] as [string, string])
	];
	let layout = $state<'shared' | 'each'>('shared');
	let access = $state<Record<string, Access>>({});
	let everyoneLimit = $state('none');
	let ownLimit = $state<Record<string, string>>({}); // '' : as for everyone
	let inPhotos = $state(false);
	let editing = $state<ManagedDisk | null>(null);
	let editDialog = $state<HTMLDialogElement>();
	$effect(() => {
		if (editing) editDialog?.showModal();
	});

	function chooseFor(people: DiskPerson[], everyone: number | null) {
		access = Object.fromEntries(users.map((u) => [u.id, 'none' as Access]));
		ownLimit = {};
		for (const p of people) {
			access[p.user_id] = p.write ? 'write' : 'read';
			ownLimit[p.user_id] = p.limit === null || p.limit === undefined ? '' : p.limit >= NO_LIMIT ? 'none' : String(p.limit);
		}
		everyoneLimit = everyone === null ? 'none' : String(everyone);
	}
	function chosenPeople(): DiskPerson[] {
		return users
			.filter((u) => access[u.id] && access[u.id] !== 'none')
			.map((u) => {
				const own = ownLimit[u.id] ?? '';
				return { user_id: u.id, write: access[u.id] === 'write', limit: own === '' ? null : own === 'none' ? NO_LIMIT : Number(own) };
			});
	}
	const everyone = () => (everyoneLimit === 'none' ? null : Number(everyoneLimit));
	function edit(d: ManagedDisk) {
		problem = null;
		password = '';
		chooseFor(d.people, d.limit);
		layout = d.layout;
		inPhotos = d.in_photos;
		editing = d;
	}
	async function saveDisk(e: SubmitEvent) {
		e.preventDefault();
		if (!editing) return;
		busy = true;
		problem = null;
		try {
			await api.changeDisk(editing.id, { in_photos: inPhotos, limit: everyone(), people: chosenPeople() }, password);
			toasts.success(t('Saved'));
			editing = null;
			load();
		} catch (err) {
			show(err);
		} finally {
			busy = false;
		}
	}

	function start(kind: 'disk' | 'backup') {
		adding = kind;
		name = password = '';
		named = false;
		problem = null;
		trail = [];
		folders = here = null;
		layout = 'shared';
		inPhotos = false;
		chooseFor(session.me ? [{ user_id: session.me.user.id, write: true, limit: null }] : [], null);
		browse([]);
	}
	// Each night at this hour, for everyone's backups (K1040).
	async function setHour(list: HTMLSelectElement) {
		const hour = Number(list.value);
		try {
			await api.setBackupHour(hour);
			if (storage) storage.backup_hour = hour;
			toasts.success(t('Saved'));
		} catch (e) {
			toasts.error(e);
			if (storage) list.value = String(storage.backup_hour); // what holds
		}
	}
	const hourText = (h: number) => `${String(h).padStart(2, '0')}:00`;

	$effect(() => {
		if (adding) dialog?.showModal();
	});

	const close = () => (adding = null);

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		problem = null;
		try {
			if (adding === 'disk') await api.attachDisk({ name, path, new_folder: newFolder || undefined, layout, in_photos: inPhotos, limit: everyone(), people: chosenPeople() }, password);
			else await api.addBackupPlace({ name, path, new_folder: newFolder || undefined, password });
			toasts.success(t('Added'));
			close();
			load();
		} catch (err) {
			show(err);
		} finally {
			busy = false;
		}
	}

	async function ask() {
		return prompt({ title: t('Your password'), label: t('Account password'), confirm: t('Remove'), secret: 'account' });
	}

	async function remove(work: (password: string) => Promise<void>) {
		const given = await ask();
		if (!given) return;
		try {
			await work(given);
			load();
		} catch (e) {
			toasts.error(e);
		}
	}

	// In use it says whose backups stop. Nothing on the place is deleted.
	async function removePlace(place: string) {
		const given = await ask();
		if (!given) return;
		try {
			await api.removeBackupPlace(place, given).catch(async (e) => {
				if (!(e instanceof ApiError) || e.code !== 'place_in_use') throw e;
				const body = `${e.message}. ${t('Their backups to this place stop. Nothing on the place is deleted.')}`;
				if (await confirm({ title: t('Remove this place?'), body, confirm: t('Remove'), danger: true })) await api.removeBackupPlace(place, given, true);
			});
			load();
		} catch (e) {
			toasts.error(e);
		}
	}

	// Any service rclone knows: set up once with `rclone config` on the server. The Docker image brings rclone,
	// and there it is typed into the container (ADR 0124).
	const inContainer = 'docker compose exec kept rclone config';
	let cloud = $state(false);
	let cloudDialog = $state<HTMLDialogElement>();
	let remotes = $state<string[]>([]);
	let remote = $state('');
	let remotePath = $state('KeptBox');

	async function startCloud() {
		name = password = '';
		problem = null;
		remotePath = 'KeptBox';
		cloud = true;
		if (!storage?.rclone) return;
		try {
			const r = await api.rcloneRemotes();
			remotes = r.items;
			kinds = r.types ?? {};
			remote = remotes[0] ?? '';
			name = kindOf(remote);
		} catch (e) {
			toasts.error(e);
		}
	}
	// The name follows the service chosen until it is typed over.
	function chooseRemote(r: string) {
		if (!name || name === kindOf(remote)) name = kindOf(r);
		remote = r;
	}

	$effect(() => {
		if (cloud) cloudDialog?.showModal();
	});

	async function addCloud(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		problem = null;
		try {
			await api.addBackupPlace({ name, remote: remote + remotePath, password });
			toasts.success(t('Added'));
			cloud = false;
			load();
		} catch (err) {
			show(err);
		} finally {
			busy = false;
		}
	}
</script>

{#snippet row(icon: typeof Folder, title: string, detail: string, offline: boolean, onremove: (() => void) | null, label: string)}
	{@const Icon = icon}
	<li class="flex min-h-14 items-center gap-3 px-3 py-2">
		<Icon size={18} class="shrink-0 text-muted" />
		<div class="min-w-0 flex-1">
			<div class="truncate font-medium">{title}</div>
			<div class="truncate text-xs text-muted">{detail}</div>
		</div>
		{#if offline}<span class="shrink-0 text-xs text-danger">{t('Not connected')}</span>{/if}
		{#if onremove}
			<button type="button" class="grid size-9 shrink-0 place-items-center rounded-md text-muted hover:bg-hover hover:text-danger" aria-label={label} onclick={onremove}><Trash2 size={16} /></button>
		{:else}
			<span class="shrink-0 text-xs text-faint">{t('In the server settings')}</span>
		{/if}
	</li>
{/snippet}

{#snippet foot(label: string, cancel: () => void, ready: boolean)}
	<div class="flex shrink-0 flex-wrap items-center justify-end gap-2 border-t border-line px-5 py-3">
		{#if at('form')}<p class="min-w-0 flex-1 basis-60 text-danger first-letter:uppercase" role="alert">{at('form')}</p>{/if}
		<button type="button" class="h-10 rounded-md px-4 text-muted hover:bg-hover" onclick={cancel}>{t('Cancel')}</button>
		<button type="submit" disabled={busy || !ready} class="h-10 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-60">{label}</button>
	</div>
{/snippet}

{#snippet diskChoices()}
	<div>
		<div class="mb-1 font-medium">{t('Who may reach it')}</div>
		<ul class="divide-y divide-line rounded-lg border border-line" aria-label={t('Who may reach it')}>
			{#each users as u (u.id)}
				<li class="flex flex-wrap items-center gap-2 px-3 py-2">
					<span class="min-w-0 flex-1 truncate">{u.username}</span>
					<select aria-label={t('{name} on this disk', { name: u.username })} bind:value={access[u.id]} class="h-9 rounded-md border border-line-strong bg-bg px-2">
						<option value="none">{t('Cannot see it')}</option>
						<option value="read">{t('Reads')}</option>
						<option value="write">{t('Reads and writes')}</option>
					</select>
					{#if access[u.id] === 'write'}
						<select aria-label={t('{name}’s limit', { name: u.username })} bind:value={ownLimit[u.id]} class="h-9 rounded-md border border-line-strong bg-bg px-2">
							<option value="">{t('As for everyone')}</option>
							{#each limits as [v, label] (v)}<option value={v}>{label}</option>{/each}
						</select>
					{/if}
				</li>
			{/each}
		</ul>
	</div>
	<label class="flex flex-wrap items-center gap-2">
		<span class="font-medium">{t('Everyone who writes may put at most')}</span>
		<select bind:value={everyoneLimit} class="h-9 rounded-md border border-line-strong bg-bg px-2">
			{#each limits as [v, label] (v)}<option value={v}>{label}</option>{/each}
		</select>
	</label>
	<p class="text-sm text-muted">{t('Only what is put there through KeptBox counts. What Windows put there counts for nobody.')}</p>
	<label class="flex items-center gap-3">
		<input type="checkbox" bind:checked={inPhotos} class="size-4" />
		<span><span class="block font-medium">{t('Show its photos in Photos')}</span><span class="block text-sm text-muted">{t('Off: its photos are in My files only, and the server does not make pictures of them all.')}</span></span>
	</label>
	<p class="rounded-md bg-hover p-3 text-sm">{t('Files on this disk are not in KeptBox’s nightly backup: the disk is their only copy. Deleted ones stay 30 days in the disk’s own trash.')}</p>
{/snippet}

{#if editing}
	<dialog bind:this={editDialog} aria-label={editing.name} class="m-auto w-[min(40rem,calc(100vw-2rem))] rounded-xl border border-line bg-bg p-0 text-fg shadow-pop backdrop:bg-black/40" oncancel={(e) => (e.preventDefault(), (editing = null))}>
		<form class="flex max-h-[calc(100dvh-3rem)] flex-col" onsubmit={saveDisk}>
			<div class="flex items-center gap-3 border-b border-line px-5 py-4">
				<h2 class="flex-1 truncate text-base font-semibold">{editing.name}</h2>
				<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Close')} onclick={() => (editing = null)}><X size={18} /></button>
			</div>
			<div class="min-h-0 flex-1 space-y-4 overflow-y-auto px-5 py-4">
				<p class="text-sm text-muted">{editing.layout === 'each' ? t('A folder each') : t('Shared folder')} · {editing.path}</p>
				{@render diskChoices()}
				<Field label={t('Account password')} type="password" bind:value={password} error={at('password')} required autocomplete="current-password" />
			</div>
			{@render foot(t('Save'), () => (editing = null), true)}
		</form>
	</dialog>
{/if}

<!-- Disks and backup places side by side where there is room, the page's whole width (K1123). -->
{#if failed}
	<Unloaded why={failed} again={load} />
{:else}
<section class="grid shrink-0 gap-8 px-4 pb-8 md:px-6 lg:grid-cols-2 lg:items-start" aria-label={t('Storage')}>
	<div>
		<div class="mb-1 flex items-center gap-3">
			<h2 class="me-auto font-semibold">{t('Disks')}</h2>
			<button type="button" class="flex h-9 items-center gap-2 rounded-md border border-line px-3 hover:bg-hover" onclick={() => start('disk')}><Plus size={16} /> {t('Attach a disk')}</button>
		</div>
		<p class="mb-3 text-muted">{t('Another disk of this server in My files, for the people you choose: its files as they are, or a folder each. Files on it are not in the nightly backup.')}</p>
		{#if storage && storage.disks.length + storage.fixed_disks.length}
			<ul class="divide-y divide-line rounded-lg border border-line">
				{#each storage.fixed_disks as d (d.username + d.path)}
					{@render row(HardDrive, `${d.name} · ${d.username}`, d.path, !d.online, null, t('Remove {name}', { name: d.name }))}
				{/each}
				{#each storage.disks as d (d.id)}
					<li class="flex min-h-14 items-center gap-3 px-3 py-2">
						<HardDrive size={18} class="shrink-0 text-muted" />
						<button type="button" class="min-w-0 flex-1 text-start" onclick={() => edit(d)} aria-label={t('Change {name}', { name: d.name })}>
							<span class="block truncate font-medium">{d.name} · {d.people.map((p) => p.username).join(', ')}</span>
							<span class="block truncate text-xs text-muted">{d.layout === 'each' ? t('A folder each') : t('Shared folder')} · {d.path}</span>
							{#if d.indexing != null}<span class="block truncate text-xs text-accent" data-testid="disk-indexing">{listing(d.indexing)}</span>{/if}
						</button>
						{#if !d.online}<span class="shrink-0 text-xs text-danger">{t('Not connected')}</span>{/if}
						<button type="button" class="grid size-9 shrink-0 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Change {name}', { name: d.name })} onclick={() => edit(d)}><Pencil size={16} /></button>
						<button type="button" class="grid size-9 shrink-0 place-items-center rounded-md text-muted hover:bg-hover hover:text-danger" aria-label={t('Remove {name}', { name: d.name })} onclick={() => remove((p) => api.removeDisk(d.id, p))}><Trash2 size={16} /></button>
					</li>
				{/each}
			</ul>
		{:else if storage}
			<p class="rounded-lg border border-dashed border-line p-4 text-center text-muted">{t('No disks attached.')}</p>
		{/if}
	</div>

	<div>
		<h2 class="mb-1 font-semibold">{t('Backup places')}</h2>
		<p class="mb-3 text-muted">{t('A second copy of everyone’s files. If this server’s disk breaks, or something is deleted by mistake, the files come back from there.')}</p>
		<ol class="mb-4 list-decimal space-y-1 ps-5 text-sm text-muted">
			<li>{t('Add a place below: another disk, or a cloud service.')}</li>
			<li>{t('Each person turns on their own backup in Settings → Files → Backup, and chooses the place.')}</li>
			{#if storage}
				<li>
					<label class="inline-flex flex-wrap items-center gap-1.5">
						<span>{t('Each night at')}</span>
						<select aria-label={t('Backup hour')} class="h-7 rounded-md border border-line bg-bg px-1 text-fg" value={storage.backup_hour} onchange={(e) => setHour(e.currentTarget)}>
							{#each Array.from({ length: 24 }, (_, h) => h) as h (h)}<option value={h}>{hourText(h)}</option>{/each}
						</select>
						<span>{t('new and changed files are copied.')}</span>
					</label>
				</li>
			{/if}
		</ol>
		{#if storage?.places.length}
			<ul class="mb-3 divide-y divide-line rounded-lg border border-line">
				{#each storage.places as p (p.name)}
					{@const cloudPlace = p.spec.startsWith('rclone:')}
					{@const kind = cloudPlace ? kindOf(remoteOf(p.spec)) : ''}
					{@render row(cloudPlace ? Cloud : HardDrive, p.name, (kind ? kind + ' · ' : '') + p.spec.replace(/^rclone:/, ''), false, p.fixed ? null : () => removePlace(p.name), t('Remove {name}', { name: p.name }))}
				{/each}
			</ul>
		{/if}
		<div class="grid gap-2 sm:grid-cols-2">
			<button type="button" aria-describedby="place-disk-text" class="flex items-start gap-3 rounded-lg border border-line p-3 text-start hover:bg-hover" onclick={() => start('backup')}>
				<HardDrive size={18} class="mt-0.5 shrink-0 text-muted" />
				<span class="min-w-0"><span class="block font-medium">{t('Another disk on this server')}</span><span id="place-disk-text" class="block text-sm text-muted">{t('A disk plugged into this server, or a folder on one. Best not the disk KeptBox itself is on.')}</span></span>
			</button>
			<button type="button" aria-describedby="place-cloud-text" class="flex items-start gap-3 rounded-lg border border-line p-3 text-start hover:bg-hover" onclick={startCloud}>
				<Cloud size={18} class="mt-0.5 shrink-0 text-muted" />
				<span class="min-w-0"><span class="block font-medium">{t('A cloud service')}</span><span id="place-cloud-text" class="block text-sm text-muted">{storage?.rclone ? t('Google Drive, OneDrive, Dropbox, another server over SFTP or WebDAV, and about 70 more, through rclone.') : t('Needs rclone on the server: this explains how.')}</span></span>
			</button>
		</div>
	</div>
</section>
{/if}

{#if cloud}
	<dialog bind:this={cloudDialog} aria-label={t('A cloud service')} class="m-auto w-[min(36rem,calc(100vw-2rem))] rounded-xl border border-line bg-bg p-0 text-fg shadow-pop backdrop:bg-black/40" oncancel={(e) => (e.preventDefault(), (cloud = false))}>
		<form class="space-y-4 px-5 py-4" onsubmit={addCloud}>
			<div class="flex items-center gap-3">
				<h2 class="flex-1 text-base font-semibold">{t('A cloud service')}</h2>
				<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Close')} onclick={() => (cloud = false)}><X size={18} /></button>
			</div>
			{#if !storage?.rclone}
				<p class="leading-relaxed text-muted">{t('KeptBox sends backups to cloud services through rclone, which is not installed on this server. Install it (on Debian and Ubuntu: sudo apt install rclone), then connect a service with: rclone config')}</p>
			{:else if remotes.length}
				<p class="leading-relaxed text-muted">{t('KeptBox sends the backup through rclone. These are the services rclone is connected to on this server:')}</p>
				<label class="flex flex-col gap-1">
					<span class="font-medium">{t('Service')}</span>
					<select value={remote} onchange={(e) => chooseRemote(e.currentTarget.value)} class="h-10 rounded-md border border-line-strong bg-bg px-2.5">
						{#each remotes as r (r)}<option value={r}>{kindOf(r) ? `${r.replace(/:$/, '')} · ${kindOf(r)}` : r}</option>{/each}
					</select>
				</label>
				<Field label={t('Folder there')} bind:value={remotePath} required hint={t('Made if it is not there. Nothing else in that service is touched.')} />
				<Field label={t('Name')} bind:value={name} error={at('name')} required hint={t('What people see when they choose where their backup goes.')} />
				<Field label={t('Account password')} type="password" bind:value={password} error={at('password')} required autocomplete="current-password" />
				<p class="text-sm text-muted">{storage.container
						? t('Not in the list? On the server, in the folder with compose.yml: {command}, then n for a new one, and answer its questions. Then open this again.', { command: inContainer })
						: t('Not in the list? On the server, as the user KeptBox runs as: rclone config, then n for a new one, and answer its questions. Then open this again.')}</p>
				{#if at('form') || at('folder')}<p class="text-danger first-letter:uppercase" role="alert">{at('form') || at('folder')}</p>{/if}
				<div class="flex justify-end"><button type="submit" disabled={busy} class="h-10 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-60">{t('Add')}</button></div>
			{:else}
				<p class="leading-relaxed text-muted">{storage.container
						? t('rclone is not connected to any service yet. On the server, in the folder with compose.yml: {command}, then n for a new one, choose the service and answer its questions. Then open this again.', { command: inContainer })
						: t('rclone is not connected to any service yet. On the server, as the user KeptBox runs as: rclone config, then n for a new one, choose the service and answer its questions. Then open this again.')}</p>
			{/if}
		</form>
	</dialog>
{/if}


{#if adding}
	<dialog
		bind:this={dialog}
		aria-label={adding === 'disk' ? t('Attach a disk') : t('Add a backup folder')}
		class="m-auto w-[min(40rem,calc(100vw-2rem))] rounded-xl border border-line bg-bg p-0 text-fg shadow-pop backdrop:bg-black/40"
		oncancel={(e) => (e.preventDefault(), close())}
	>
		<form class="flex max-h-[calc(100dvh-3rem)] flex-col" onsubmit={submit}>
			<div class="flex items-center gap-3 border-b border-line px-5 py-4">
				<h2 class="flex-1 text-base font-semibold">{adding === 'disk' ? t('Attach a disk') : t('Add a backup folder')}</h2>
				<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Close')} onclick={close}><X size={18} /></button>
			</div>
			<div class="min-h-0 flex-1 space-y-4 overflow-y-auto px-5 py-4">
				<!-- The disks first, the main one among them, then the folders opened one by one (ADR 0054). -->
				<div>
					<div class="mb-1 font-medium">{path ? t('Folder') : t('Choose a disk')}</div>
					<div class={['rounded-lg border', at('folder') ? 'border-danger' : 'border-line']}>
						{#if path}
							<div class="flex min-h-10 items-center gap-1 border-b border-line px-1.5 py-1">
								<button type="button" class="grid size-8 shrink-0 place-items-center rounded-md hover:bg-hover" aria-label={t('Back')} onclick={back}><ChevronLeft size={16} class="rtl:rotate-180" /></button>
								<span class="me-auto min-w-0 px-1.5 font-mono text-xs break-all" dir="ltr" data-testid="chosen-path">{newFolder ? `${path}/${newFolder}` : path}</span>
								{#if here?.write && !newFolder}
									<button type="button" class="flex h-8 shrink-0 items-center gap-1.5 rounded-md px-2 hover:bg-hover" aria-expanded={naming} onclick={() => ((naming = !naming), (folderName = freeName(t('New folder'), (folders ?? []).map((f) => f.name))))}><FolderPlus size={16} /> {t('New folder')}</button>
								{/if}
							</div>
						{/if}
						{#if naming}
							<div class="flex gap-2 border-b border-line p-2">
								<!-- svelte-ignore a11y_autofocus -->
								<input class="h-9 min-w-0 flex-1 rounded-md border border-line-strong bg-bg px-3" aria-label={t('Folder name')} placeholder={t('Folder name')} maxlength={100} bind:value={folderName} autofocus use:offered onkeydown={(e) => e.key === 'Enter' && !e.isComposing && (e.preventDefault(), makeFolder())} />
								<button type="button" class="h-9 rounded-md border border-line px-3 hover:bg-hover" onclick={makeFolder}>{t('Create')}</button>
							</div>
						{/if}
						{#if newFolder}
							<p class="px-3 py-4 text-center text-muted">{t('This folder is made when you press Add.')}</p>
						{:else if folders}
							<ul class="max-h-60 overflow-y-auto" aria-label={path ? t('Folders') : t('Disks')}>
								{#each folders as f (f.path)}
									<li>
										<button type="button" class={['flex w-full items-center gap-2.5 px-3 text-start hover:bg-hover', f.kind ? 'min-h-14 py-1.5' : 'h-10']} onclick={() => browse([...trail, f.path])}>
											{#if f.kind}<HardDrive size={18} class="shrink-0 text-accent" />{:else}<Folder size={16} class="shrink-0 text-muted" />{/if}
											<span class="min-w-0 flex-1">
												<span class={['block truncate', f.kind && 'font-medium']}>{f.kind === 'main' ? t('Main disk') : f.name}</span>
												{#if f.kind}<span class="block truncate text-xs text-muted"><bdi class="font-mono">{f.path}</bdi>{#if f.data}{' · '}{t('KeptBox’s own files are here')}{/if}</span>{/if}
											</span>
											{#if f.total && (f.kind || !path)}<span class="shrink-0 text-xs text-muted tabular-nums">{t('{size} free', { size: formatSize(f.free ?? 0) })}</span>{/if}
											<ChevronRight size={15} class="shrink-0 text-faint rtl:rotate-180" />
										</button>
									</li>
								{:else}
									<li class="px-3 py-4 text-center text-muted">{!path ? t('The server allows no folders to be chosen. Whoever runs it can set KEPT_DISK_ROOTS.') : here?.choose ? t('No folders here. You can choose this one.') : t('No folders here')}</li>
								{/each}
							</ul>
						{:else if !at('folder')}
							<p class="px-3 py-4 text-center text-muted" role="status">{t('Loading…')}</p>
						{/if}
					</div>
					{#if at('folder')}
						<p class="mt-1.5 text-sm text-danger first-letter:uppercase" role="alert">{at('folder')}</p>
					{:else if path && !newFolder && here && !here.choose}
						<p class="mt-1.5 text-sm text-muted first-letter:uppercase">{t(here.why ?? '')}</p>
					{:else if path && !newFolder && here?.hides}
						<p class="mt-1.5 text-sm text-muted" data-hides>{t('Everything on it shows, except its folder {name}: KeptBox’s own data is there, so it is left out and stays untouched.', { name: here.hides })}</p>
					{:else if path && here && !here.write && !newFolder}
						<p class="mt-1.5 text-sm text-muted">{t('KeptBox may only read this folder. To write in it, give its user the right to on the server.')}</p>
					{/if}
				</div>
				<Field label={t('Name')} bind:value={name} error={at('name')} required maxlength={100} oninput={() => (named = true)} />
				{#if adding === 'disk'}
					<fieldset class="space-y-2">
						<legend class="mb-1 font-medium">{t('How it shows')}</legend>
						<label class={['flex gap-3 rounded-lg border p-3', layout === 'shared' ? 'border-accent bg-accent-soft' : 'border-line']}>
							<input type="radio" name="layout" value="shared" bind:group={layout} class="mt-1" />
							<span><span class="block font-medium">{t('Shared folder')}</span><span class="block text-sm text-muted">{t('The disk’s files as they are, for everyone let in. What Windows put there is here too.')}</span></span>
						</label>
						<label class={['flex gap-3 rounded-lg border p-3', layout === 'each' ? 'border-accent bg-accent-soft' : 'border-line']}>
							<input type="radio" name="layout" value="each" bind:group={layout} class="mt-1" />
							<span><span class="block font-medium">{t('A folder each')}</span><span class="block text-sm text-muted">{t('KeptBox makes a folder on the disk for each person, and nobody sees another’s. To use the disk as more room.')}</span></span>
						</label>
					</fieldset>
					{@render diskChoices()}
				{/if}
				<Field label={t('Account password')} type="password" bind:value={password} error={at('password')} required autocomplete="current-password" hint={t('Asked again, because this reaches outside what an account normally can.')} />
			</div>
			{@render foot(t('Add'), close, chosen)}
		</form>
	</dialog>
{/if}
