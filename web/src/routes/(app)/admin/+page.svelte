<script lang="ts">
	import { copyAndSay, copyText } from '#lib/clipboard.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { HardDrive, Pencil, ShieldCheck, UserPlus, Users, X } from '@lucide/svelte';
	import { onDestroy, onMount } from 'svelte';
	import { commands, updates } from '#lib/updates.svelte.ts';
	import { api, type AdminDatabase, type DatabaseKind, type AdminFaces, type AdminUser, type Overview, type UserChange } from '#lib/api.ts';
	import DatabaseChoice from '#lib/components/DatabaseChoice.svelte';
	import { session } from '#lib/session.svelte.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import { ticked } from '#lib/tick.ts';
	import Unloaded from '#lib/components/Unloaded.svelte';
	import { formatDate, formatSize } from '#lib/components/FileList.svelte';
	import { confirm, prompt } from '#lib/components/Dialog.svelte';
	import Field from '#lib/components/Field.svelte';
	import QuotaPicker from '#lib/components/QuotaPicker.svelte';
	import StoragePlaces from '#lib/components/StoragePlaces.svelte';
	import FacesChoice from '#lib/components/FacesChoice.svelte';
	import PhotoTextCard from '#lib/components/PhotoTextCard.svelte';
	import ServerWork from '#lib/components/ServerWork.svelte';
	import { replaceState } from '$app/navigation';

	// A subject a tab, as in Settings (the owner, 2026-12-23: all of it in one long page was a jumble, and the text in
	// photos was not found). The tab is in the address; #updates leads to that card.
	type Tab = 'overview' | 'people' | 'storage' | 'photos' | 'server';
	const tabs = $derived<{ id: Tab; label: string }[]>([
		{ id: 'overview', label: t('Overview') },
		{ id: 'people', label: t('People') },
		{ id: 'storage', label: t('Storage and backup') },
		{ id: 'photos', label: t('Photos and search') },
		{ id: 'server', label: t('Server') }
	]);
	let tab = $state<Tab>('overview');
	function fromAddress() {
		const hash = location.hash.slice(1);
		tab = hash === 'updates' ? 'server' : (tabs.find((x) => x.id === hash)?.id ?? 'overview');
		if (hash === 'updates') requestAnimationFrame(() => document.getElementById('updates')?.scrollIntoView({ block: 'start' }));
	}
	function choose(next: Tab) {
		tab = next;
		replaceState(`#${next}`, {});
	}
	let overview = $state<Overview | null>(null);
	let customCss = $state<string | null>(null); // null until it is read: saved then, an empty field would wipe it
	let cssFailed = $state<unknown>(null);
	const loadCss = () => api.customCss().then((css) => ((customCss = css), (cssFailed = null)), (e) => (cssFailed = e));
	let faces = $state<AdminFaces | null>(null);
	// Asked first, saying what comes (K1740): ArcFace is fetched (174 MB), and either way every photo is
	// read again. Then the download and the reading are followed here.
	// Or none at all (the owner, 2026-12-09): finding faces is not a must.
	async function chooseFaces(model: 'off' | 'light' | 'arcface') {
		if (!faces || faces.model === model) return;
		const n = faces.photos ?? 0;
		const ok = await confirm(
			model === 'off'
				? { title: t('Turn off finding faces?'), body: t('No more photos are read for faces, and People is empty. Names you gave are kept, for if you turn it on again.'), confirm: t('Turn off') }
				: model === 'arcface'
					? { title: t('Switch to the more accurate model?'), body: t('Downloads 174 MB once, then reads all {n} photos again in the background. Names you gave stay.', { n }), confirm: t('Download and switch') }
					: faces.model === 'off'
						? { title: t('Turn on finding faces?'), body: t('Photos are read for faces in the background. Names you gave stay.'), confirm: t('Turn on') }
						: { title: t('Switch to the light model?'), body: t('Reads all {n} photos again in the background. Names you gave stay.', { n }), confirm: t('Switch') }
		);
		if (!ok) return;
		try {
			await api.setAdminFaces(model);
			faces = { ...faces, model };
			followFaces();
		} catch (e) {
			toasts.error(e);
		}
	}
	let following = 0;
	function followFaces() {
		clearInterval(following);
		following = window.setInterval(async () => {
			try {
				faces = await api.adminFaces();
				if (!faces.download?.file && (faces.scanned ?? 0) >= (faces.photos ?? 0)) clearInterval(following);
			} catch {
				clearInterval(following);
			}
		}, 2000);
	}
	onDestroy(() => clearInterval(following));

	// The database, and a move to the other kind: copied at a start of its own, each row checked (K1730).
	let database = $state<AdminDatabase | null>(null);
	let dbKind = $state<DatabaseKind>('sqlite');
	let dbAddress = $state('');
	let dbMoving = $state(false);
	async function loadDatabase() {
		database = await api.adminDatabase();
		dbKind = database.kind;
	}
	// After PostgreSQL was installed beside the page: whether KeptBox can run it now (ADR 0048).
	async function lookAgain() {
		const d = await api.adminDatabase().catch(() => null);
		if (!d || !database) return;
		database = { ...database, managed: d.managed, running: d.running };
		if (d.managed?.available && dbKind === 'postgres' && !dbAddress) dbKind = 'managed';
	}
	async function moveDatabase() {
		if (!database) return;
		const ok = await confirm({
			title: dbKind !== 'sqlite' ? t('Move to PostgreSQL?') : t('Move to the built-in database?'),
			body: t('The server starts again, copies everything into the other database, checks every row and then works with it. Nobody can use KeptBox meanwhile: a few seconds, or some minutes for a big server. The database it leaves stays as it is.'),
			confirm: t('Move')
		});
		if (!ok) return;
		const password = await prompt({ title: t('Your password'), label: t('Password'), secret: 'account', confirm: t('Move') });
		if (password == null) return;
		dbMoving = true;
		try {
			await api.adminMoveDatabase(dbKind, dbAddress.trim(), password);
			database = { ...database, last_move: undefined };
			// Away while it copies: back when the start that did it has said how it went (the request
			// cleared the last word).
			for (let i = 0; i < 1200 && !database?.last_move; i++) {
				await new Promise((r) => setTimeout(r, 1000));
				await loadDatabase().catch(() => {});
			}
			const moved = database?.last_move;
			if (moved?.error) toasts.error(t('Not moved: {why}. The database in use stayed.', { why: moved.error }));
			else toasts.success(t('Moved: {n} rows, each checked.', { n: moved?.rows ?? 0 }));
			overview = await api.overview();
		} catch (e) {
			toasts.error(e);
		} finally {
			dbMoving = false;
		}
	}

	async function saveCss() {
		try {
			await api.setCustomCss(customCss ?? '');
			location.reload();
		} catch (e) {
			toasts.error(e);
		}
	}
	let users = $state<AdminUser[]>([]);
	let loading = $state(true);
	let failed = $state<unknown>(null); // why there is nothing to show
	let editing = $state<AdminUser | 'new' | null>(null);
	let dialog = $state<HTMLDialogElement>();

	// Form
	let username = $state('');
	let displayName = $state('');
	let email = $state('');
	let password = $state('');
	let isAdmin = $state(false);
	let quota = $state<number | null>(null);
	let disabled = $state(false);
	let busy = $state(false);
	let formError = $state('');

	const isMe = $derived(editing !== 'new' && editing?.id === session.me?.user.id);

	async function load() {
		try {
			[overview, users] = await Promise.all([api.overview(), api.users()]);
			failed = null;
		} catch (e) {
			if (overview) toasts.error(e);
			else failed = e;
		} finally {
			loading = false;
		}
	}
	async function begin() {
		await load();
		if (failed) return;
		loadCss();
		api.adminFaces().then(
			(f) => {
				faces = f;
				if (f.download?.file || (f.scanned ?? 0) < (f.photos ?? 0)) followFaces();
			},
			() => {}
		);
		loadDatabase().catch(() => {});
	}
	onMount(() => {
		fromAddress();
		begin();
	});

	function open(u: AdminUser | 'new') {
		editing = u;
		formError = '';
		password = '';
		if (u === 'new') {
			username = displayName = email = '';
			isAdmin = disabled = false;
			quota = null;
		} else {
			username = u.username;
			displayName = u.display_name;
			email = u.email;
			isAdmin = u.is_admin;
			quota = u.quota_bytes;
			disabled = u.disabled;
		}
		queueMicrotask(() => dialog?.showModal());
	}

	function close() {
		dialog?.close();
		editing = null;
	}

	// Some changes to an account ask for the administrator's own password.
	const ownPassword = (confirm: string) => prompt({ title: t('Your password'), label: t('Password'), secret: 'account', confirm });

	async function save(e: SubmitEvent) {
		e.preventDefault();
		if (!editing) return;
		let own: string | undefined;
		if (isAdmin && (editing === 'new' || !editing.is_admin) || editing !== 'new' && password) {
			const typed = await ownPassword(t('Save'));
			if (typed === null) return;
			own = typed;
		}
		busy = true;
		formError = '';
		try {
			if (editing === 'new') {
				await api.createUser({ username, email, display_name: displayName, password, is_admin: isAdmin, quota_bytes: quota, own_password: own });
				toasts.success(t('Account “{username}” created. Give them the password; they can change it after signing in.', { username }));
			} else if (editing) {
				const c: UserChange = {};
				if (displayName !== editing.display_name) c.display_name = displayName;
				if (email !== editing.email) c.email = email;
				if (isAdmin !== editing.is_admin) c.is_admin = isAdmin;
				if (quota !== editing.quota_bytes) c.quota_bytes = quota;
				if (disabled !== editing.disabled) c.disabled = disabled;
				if (password) c.password = password;
				if (own) c.own_password = own;
				await api.updateUser(editing.id, c);
				toasts.success(password ? t('Saved. The new password signs them out everywhere.') : t('Saved'));
			}
			close();
			await load();
		} catch (err) {
			formError = err instanceof Error ? err.message : t('Could not save');
		} finally {
			busy = false;
		}
	}

	// Twice on purpose: this cannot be undone, and the second step is typed.
	async function removeAccount() {
		if (editing === 'new' || !editing) return;
		const u = editing;
		close();
		const sure = await confirm({
			title: t('Delete {username} and all their files?', { username: u.username }),
			body: t('Their account and {size} of files are deleted for good. To only stop access, disable the account instead.', { size: formatSize(u.used_bytes) }),
			confirm: t('Continue'),
			danger: true
		});
		if (!sure) return;
		const typed = await prompt({ title: t('Confirm deletion'), label: t('Type {username} to delete this account', { username: u.username }), confirm: t('Delete forever'), exactly: u.username });
		if (typed === null) return;
		const own = await ownPassword(t('Delete forever'));
		if (own === null) return;
		const working = toasts.show(t('Deleting {username}…', { username: u.username }), 'info', 0); // a while, with many files
		try {
			await api.deleteUser(u.id, typed, own);
			toasts.success(t('{username} was deleted.', { username: u.username }));
			await load();
		} catch (e) {
			toasts.error(e);
		} finally {
			toasts.dismiss(working);
		}
	}
</script>

<svelte:head><title>{t('Administration')} · KeptBox</title></svelte:head>
<svelte:window onhashchange={fromAddress} />

{#if !session.me?.user.is_admin}
	<div class="m-auto text-center text-muted">{t('Only administrators can open this page.')}</div>
{:else}
	<div class="flex h-14 shrink-0 items-center px-4 md:px-6">
		<h1 class="me-auto text-lg font-semibold tracking-tight">{t('Administration')}</h1>
		{#if tab === 'people'}
			<button type="button" class="flex h-9 items-center gap-2 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover" onclick={() => open('new')}>
				<UserPlus size={16} /> {t('Add person')}
			</button>
		{/if}
	</div>
	<div class="mb-6 flex shrink-0 gap-1 overflow-x-auto border-b border-line px-4 md:px-6" role="tablist" aria-label={t('Administration')}>
		{#each tabs as x (x.id)}
			<button type="button" role="tab" aria-selected={tab === x.id} class={['-mb-px h-10 shrink-0 border-b-2 px-3 font-medium', tab === x.id ? 'border-accent text-fg' : 'border-transparent text-muted hover:text-fg']} onclick={() => choose(x.id)}>{x.label}</button>
		{/each}
	</div>

	{#if failed}
		<Unloaded why={failed} again={begin} />
	{:else}
	{#if overview?.crash}
		<!-- When the server last stopped unexpectedly, and how (K1102): copy it to whoever looks into it. -->
		<section class="mx-4 mb-4 rounded-lg border border-danger/40 bg-danger/5 px-3 py-2 md:mx-6" aria-label={t('The server stopped')} role="alert">
			<div class="flex flex-wrap items-center gap-2">
				<p class="me-auto font-medium">{t('The server stopped unexpectedly on {date} and started again.', { date: formatDate(overview.crash_at ?? 0) })}</p>
				<button type="button" class="h-8 rounded-md border border-line px-3 text-sm hover:bg-hover" onclick={() => copyText(overview?.crash ?? '')}>{t('Copy')}</button>
				<button type="button" class="h-8 rounded-md px-3 text-sm text-muted hover:bg-hover" onclick={async () => { await api.forgetCrash(); if (overview) overview.crash = undefined; }}>{t('Clear')}</button>
			</div>
			<details class="mt-1"><summary class="cursor-pointer text-sm text-muted">{t('What happened')}</summary><pre class="mt-2 max-h-64 overflow-auto rounded bg-subtle p-2 text-xs">{overview.crash}</pre></details>
		</section>
	{/if}
	{#if tab === 'overview' && overview}
		<section class="grid shrink-0 gap-3 px-4 pb-6 sm:grid-cols-3 md:px-6" aria-label={t('Overview')}>
			<div class="rounded-lg border border-line p-4">
				<div class="flex items-center gap-2 text-muted"><Users size={16} /> {t('People')}</div>
				<div class="mt-1 text-2xl font-semibold tabular-nums">{overview.active_users}</div>
				<div class="text-xs text-faint">{t('{active_users} disabled', { active_users: overview.users - overview.active_users })}</div>
			</div>
			<div class="rounded-lg border border-line p-4">
				<div class="flex items-center gap-2 text-muted"><HardDrive size={16} /> {t('Files')}</div>
				<div class="mt-1 text-2xl font-semibold tabular-nums">{overview.files.toLocaleString()}</div>
				<div class="text-xs text-faint">{t('{size} in total', { size: formatSize(overview.bytes) })}</div>
			</div>
			<div class="rounded-lg border border-line p-4">
				<div class="flex items-center gap-2 text-muted"><HardDrive size={16} /> {t('Disk')}</div>
				{#if overview.disk_free !== null && overview.disk_total !== null}
					{@const usedPct = ((overview.disk_total - overview.disk_free) / overview.disk_total) * 100}
					<div class="mt-1 text-2xl font-semibold tabular-nums">{formatSize(overview.disk_free)} <span class="text-sm font-normal text-muted">{t('free')}</span></div>
					<div class="mt-2 h-1.5 rounded-full bg-line">
						<div class={['h-1.5 rounded-full', usedPct > 90 ? 'bg-danger' : 'bg-accent']} style="width: {usedPct}%"></div>
					</div>
					<div class="mt-1 text-xs text-faint">{t('of {total}', { total: formatSize(overview.disk_total) })} · {overview.database === 'postgres' ? t('database on PostgreSQL') : t('database on SQLite')}</div>
				{:else}
					<div class="mt-1 text-muted">{t('Unknown on this system')}</div>
				{/if}
				{#if overview.fast_dir}
					<!-- The database and the small pictures on a disk of their own (ADR 0139). -->
					<div class="mt-1 text-xs text-faint" title={overview.fast_dir} data-fast>
						{t('Database and small pictures on their own disk')}{#if overview.fast_free != null && overview.fast_total != null}: {t('{free} free of {total}', { free: formatSize(overview.fast_free), total: formatSize(overview.fast_total) })}{/if}
					</div>
				{/if}
			</div>
		</section>
	{/if}

	{#if tab === 'overview'}
		<ServerWork onopen={() => choose('photos')} />
	{:else if tab === 'people'}
	<div class="shrink-0 overflow-x-auto border-y border-line">
		<table class="w-full min-w-[40rem] text-start">
			<thead class="text-xs text-muted">
				<tr class="h-9 border-b border-line">
					<th class="px-4 font-medium md:px-6">{t('Person')}</th>
					<th class="px-3 font-medium">{t('Storage')}</th>
					<th class="px-3 font-medium">{t('Role')}</th>
					<th class="px-3 font-medium">{t('Joined')}</th>
					<th></th>
				</tr>
			</thead>
			<tbody>
				{#if loading}
					<tr><td colspan="5" class="px-6 py-6"><div class="h-8 animate-pulse rounded bg-subtle"></div></td></tr>
				{/if}
				{#each users as u (u.id)}
					<tr class={['h-14 border-b border-line/60', u.disabled && 'text-faint']}>
						<td class="px-4 md:px-6">
							<div class="font-medium">{u.display_name}{u.id === session.me?.user.id ? ' (you)' : ''}</div>
							<div class="text-xs text-muted">{u.username} · {u.email}</div>
						</td>
						<td class="px-3">
							<div class="tabular-nums">{u.quota_bytes !== null ? t('{size} of {size2}', { size: formatSize(u.used_bytes), size2: formatSize(u.quota_bytes) }) : formatSize(u.used_bytes)}</div>
							{#if u.quota_bytes}
								<div class="mt-1 h-1 w-32 rounded-full bg-line">
									<div class="h-1 rounded-full bg-accent" style="width: {Math.min(100, (u.used_bytes / u.quota_bytes) * 100)}%"></div>
								</div>
							{/if}
						</td>
						<td class="px-3">
							{#if u.disabled}
								<span class="rounded bg-subtle px-1.5 py-0.5 text-xs">{t('Disabled')}</span>
							{:else if u.is_admin}
								<span class="flex items-center gap-1 text-accent"><ShieldCheck size={14} /> {t('Admin')}</span>
							{:else}
								{t('Member')}
							{/if}
						</td>
						<td class="px-3 text-muted">{formatDate(u.created_at)}</td>
						<td class="px-3 text-end">
							<button type="button" class="grid size-9 place-items-center rounded-md text-muted hover:bg-hover hover:text-fg" aria-label={t('Edit {username}', { username: u.username })} onclick={() => open(u)}>
								<Pencil size={16} />
							</button>
						</td>
					</tr>
				{/each}
			</tbody>
		</table>
	</div>
	{:else if tab === 'storage'}
	<StoragePlaces {users} />
	{:else}
	<!-- Cards on the whole width, two side by side on a wide screen (K1739): not one narrow column on the left with
	     the right side empty. -->
	<div class="grid shrink-0 gap-4 px-4 pb-8 md:px-6 lg:grid-cols-2 lg:items-start" data-admin-cards>
		{#if tab === 'photos'}
		{#if faces}
			<section class="rounded-xl border border-line p-4" aria-label={t('Faces in photos')}>
				<h2 class="mb-1 font-semibold">{t('Faces in photos')}</h2>
				<p class="mb-3 text-sm text-muted">
					{faces.available ? t('Found on this server with OpenCV {version}.', { version: faces.opencv }) : t('Not ready yet: it is fetched on the first start, or turned off.')}
				</p>
				<!-- Told so that it helps to choose (K1723): what each does well, what it costs, and which suits this
				     server's memory (the owner, 2026-12-09). -->
				<FacesChoice chosen={faces.model} recommended={faces.recommended} memory={faces.memory} onchoose={chooseFaces} />
				{#if faces.download?.file}
					{@const d = faces.download}
					<div class="mt-3" role="status" data-faces-download>
						<p class="text-sm">{t('Downloading the model: {done} of {total}', { done: formatSize(d.done), total: formatSize(d.total) })}</p>
						<div class="mt-1 h-1.5 rounded-full bg-line"><div class="h-1.5 rounded-full bg-accent transition-[width]" style="width: {d.total ? (d.done / d.total) * 100 : 0}%"></div></div>
					</div>
				{:else if faces.download?.error}
					<p class="mt-3 text-sm text-danger" role="alert">{t('The download did not work: {why}. It is tried again in a while.', { why: faces.download.error })}</p>
				{:else if faces.model !== 'off' && faces.photos && (faces.scanned ?? 0) < faces.photos}
					<div class="mt-3" role="status" data-faces-reading>
						<p class="text-sm">{t('Photos read for faces: {n} of {total}', { n: (faces.scanned ?? 0).toLocaleString(), total: faces.photos.toLocaleString() })}</p>
						<div class="mt-1 h-1.5 rounded-full bg-line"><div class="h-1.5 rounded-full bg-accent transition-[width]" style="width: {((faces.scanned ?? 0) / faces.photos) * 100}%"></div></div>
					</div>
				{/if}
				<p class="mt-2 text-sm text-muted">{t('The memory is given back 5 minutes after the last new photo, and taken again when the next one comes.')}</p>
			</section>
		{/if}
		<PhotoTextCard />
		{:else}
		{#if database}
			<section class="rounded-xl border border-line p-4" aria-label={t('Database')}>
				<h2 class="mb-1 font-semibold">{t('Database')}</h2>
				<p class="mb-3 text-sm text-muted">
					{database.kind === 'postgres' ? t('In use: PostgreSQL at {address}.', { address: database.address ?? '' }) : database.kind === 'managed' ? t('In use: PostgreSQL that KeptBox runs, in the data folder.') : t('In use: the built-in one (SQLite), in the data folder.')}
					{t('It holds the list of files, people and shares; the files themselves are plain files in the data folder.')}
				</p>
				{#if database.last_move?.error}
					<p class="mb-3 rounded-md border border-danger/40 bg-danger/5 px-3 py-2 text-sm" role="alert">{t('The last move did not happen: {why}. The database in use stayed.', { why: database.last_move.error })}</p>
				{/if}
				{#if database.given}
					<p class="text-sm text-muted">{t('It is set where the server is started (KEPT_DATABASE), so it is changed there.')}</p>
				{:else}
					<DatabaseChoice bind:kind={dbKind} bind:address={dbAddress} current={database.kind} managed={database.managed} running={database.running ?? []} onlookagain={lookAgain} stacked />
					{#if dbKind !== database.kind}
						<div class="mt-3 flex justify-end">
							<button type="button" disabled={dbMoving || (dbKind === 'postgres' && !dbAddress.trim())} class="h-9 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-60" onclick={moveDatabase}>
								{dbMoving ? t('Moving…') : dbKind !== 'sqlite' ? t('Move to PostgreSQL') : t('Move to the built-in database')}
							</button>
						</div>
					{/if}
				{/if}
			</section>
		{/if}
		<!-- New versions (ADR 0049): asked about once a day unless turned off; how this server is updated. -->
		<section id="updates" class="scroll-mt-4 rounded-xl border border-line p-4" aria-label={t('Updates')}>
			<h2 class="mb-1 font-semibold">{t('Updates')}</h2>
			<p class="mb-3 text-sm text-muted">{t('This is KeptBox {version}.', { version: updates.info?.current ?? overview?.version ?? '' })}</p>
			{#if updates.info}
				<label class="flex items-start gap-2">
					<input type="checkbox" class="mt-1" checked={updates.info.check} disabled={!updates.info.address} onchange={(e) => ticked(e, (on) => updates.setCheck(on))} />
					<span>
						{t('Tell me when a new version is out')}
						<span class="block text-sm text-muted">
							{updates.info.address ? t('Asks GitHub once a day for the newest release. Nothing about this server is sent.') : t('Not asked here: this build has no release number, or the server is started with KEPT_UPDATE_URL=off.')}
						</span>
					</span>
				</label>
				{#if updates.info.check && updates.info.latest}
					{@const latest = updates.info.latest}
					<div class={['mt-3 rounded-lg border px-3 py-2 text-sm', latest.important ? 'border-danger/40 bg-danger/5' : 'border-line bg-accent-soft']} role="status">
						{latest.important ? t('KeptBox {version} fixes a security flaw.', { version: latest.version }) : t('KeptBox {version} is out.', { version: latest.version })}
						{#if latest.url}<a href={latest.url} rel="noreferrer" target="_blank" class="ms-1 font-medium underline underline-offset-2">{t('What changed')}</a>{/if}
					</div>
				{/if}
				{#if updates.info.how === 'button'}
					{#if updates.info.latest}
						<div class="mt-3 flex justify-end">
							<button type="button" disabled={updates.installing} class="h-9 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-60" onclick={() => updates.install()}>
								{updates.installing ? t('Updating…') : t('Update now')}
							</button>
						</div>
					{/if}
				{:else}
					<p class="mt-3 text-sm text-muted">
						{updates.info.how === 'container' ? t('In Docker the image is what gets updated. Where compose.yml is:') : t('Updated on the server, then started again:')}
					</p>
					<div class="mt-1 flex items-center gap-2">
						<code class="min-w-0 flex-1 truncate rounded bg-subtle px-2 py-1.5 font-mono text-xs">{commands[updates.info.how === 'container' ? 'container' : 'command']}</code>
						<button type="button" class="h-8 rounded-md border border-line px-3 text-sm hover:bg-hover" onclick={() => copyAndSay(commands[updates.info?.how === 'container' ? 'container' : 'command'])}>{t('Copy')}</button>
					</div>
				{/if}
			{/if}
		</section>
		<section class="rounded-xl border border-line p-4" aria-label={t('Appearance')}>
			<h2 class="mb-1 font-semibold">{t('Custom CSS')}</h2>
			<p class="mb-2 text-sm text-muted">{t('For everyone on this server. Override tokens such as {token}; empty goes back.', { token: '--kc-accent' })}</p>
			{#if cssFailed}
				<Unloaded small why={cssFailed} again={loadCss} />
			{:else if customCss !== null}
			<textarea aria-label={t('Custom CSS')} bind:value={customCss} spellcheck="false" rows="6" class="w-full rounded-md border border-line-strong bg-bg p-2.5 font-mono text-[13px] focus:border-accent focus:outline-none"></textarea>
			<div class="mt-2 flex justify-end"><button type="button" class="h-9 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover" onclick={saveCss}>{t('Save and reload')}</button></div>
			{/if}
		</section>
		{/if}
	</div>
	{/if}
	{/if}
{/if}

{#if editing}
	<dialog
		bind:this={dialog}
		aria-label={editing === 'new' ? t('Add person') : t('Edit {username}', { username: editing.username })}
		class="m-auto w-[min(36rem,calc(100vw-2rem))] rounded-xl border border-line bg-bg p-0 text-fg shadow-pop backdrop:bg-black/40"
		oncancel={(e) => (e.preventDefault(), close())}
	>
		<form class="flex flex-col gap-4 p-5" onsubmit={save}>
			<div class="flex items-center">
				<h2 class="me-auto text-base font-semibold">{editing === 'new' ? t('Add person') : t('Edit {username}', { username: editing.username })}</h2>
				<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Close')} onclick={close}><X size={18} /></button>
			</div>
			{#if editing === 'new'}
				<Field label={t('Username')} bind:value={username} required autocomplete="off" hint={t('Their files go in a folder with this name. It cannot be changed later.')} oninput={() => (username = username.toLowerCase())} />
			{/if}
			<Field label={t('Name')} bind:value={displayName} placeholder={editing === 'new' ? t('Optional') : ''} autocomplete="off" />
			<Field label={t('Email')} type="email" bind:value={email} required autocomplete="off" />
			<Field
				label={editing === 'new' ? t('Password') : t('New password')}
				type="password"
				bind:value={password}
				required={editing === 'new'}
				minlength={10}
				autocomplete="off"
				placeholder={editing === 'new' ? '' : t('Leave empty to keep the current one')}
				hint={editing === 'new' ? t('At least 10 characters. They can change it after signing in.') : t('Setting one signs them out on all devices.')}
			/>
			<QuotaPicker bind:value={quota} />
			<label class={['flex items-center gap-2', isMe && 'opacity-50']}>
				<input type="checkbox" bind:checked={isAdmin} disabled={isMe} class="accent-[var(--kc-accent)]" /> {t('Administrator')}
			</label>
			{#if editing !== 'new'}
				<label class={['flex items-start gap-2', isMe && 'opacity-50']}>
					<input type="checkbox" bind:checked={disabled} disabled={isMe} class="mt-1 accent-[var(--kc-accent)]" />
					<span>{t('Disabled')}<span class="block text-xs text-muted">{t('They cannot sign in and their share links stop working. Their files are kept.')}</span></span>
				</label>
			{/if}
			{#if formError}<p class="text-danger" role="alert">{formError}</p>{/if}
			<div class="flex justify-end gap-2">
				{#if editing !== 'new' && !isMe}
					<button type="button" class="me-auto h-9 rounded-md px-4 text-danger hover:bg-hover" onclick={removeAccount}>{t('Delete account…')}</button>
				{/if}
				<button type="button" class="h-9 rounded-md px-4 text-muted hover:bg-hover" onclick={close}>{t('Cancel')}</button>
				<button type="submit" disabled={busy} class="h-9 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-60">
					{busy ? t('Saving…') : editing === 'new' ? t('Add') : t('Save')}
				</button>
			</div>
		</form>
	</dialog>
{/if}
