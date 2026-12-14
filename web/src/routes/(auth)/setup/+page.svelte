<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import { goto } from '$app/navigation';
	import { onMount } from 'svelte';
	import Field from '#lib/components/Field.svelte';
	import { api, type DataPlace, type DatabaseKind, type ManagedChoice } from '#lib/api.ts';
	import { formatSize } from '#lib/components/FileList.svelte';
	import { session } from '#lib/session.svelte.ts';
	import DatabaseChoice from '#lib/components/DatabaseChoice.svelte';
	import FacesChoice from '#lib/components/FacesChoice.svelte';

	let username = $state('');
	let displayName = $state('');
	let email = $state('');
	let password = $state('');
	let error = $state('');
	let busy = $state(false);
	let places = $state<DataPlace[]>([]);
	let chosen = $state('');
	let moving = $state(false);
	// SQLite or PostgreSQL, after the disk and before the account (K1730); not where the start names it.
	let askDatabase = $state(false);
	let dbKind = $state<DatabaseKind>('sqlite');
	let dbAddress = $state('');
	let dbInUse = $state<DatabaseKind>('sqlite');
	// Whether KeptBox can run PostgreSQL itself here, and where one answers already (ADR 0048).
	let managed = $state<ManagedChoice>();
	let running = $state<string[]>([]);

	onMount(async () => {
		const status = await api.setupStatus().catch(() => ({ needs_setup: true, places: undefined, database: undefined }));
		if (!status.needs_setup) goto('/login', { replaceState: true });
		places = status.places ?? [];
		chosen = places.find((p) => p.recommended)?.path ?? '';
		askDatabase = !!status.database?.choosable;
		dbKind = dbInUse = status.database?.kind ?? 'sqlite';
		managed = status.database?.managed;
		running = status.database?.running ?? [];
	});

	// After PostgreSQL was installed beside the page: what there is now.
	async function lookAgain() {
		const status = await api.setupStatus().catch(() => null);
		managed = status?.database?.managed;
		running = status?.database?.running ?? [];
		if (managed?.available && dbKind === 'postgres' && !dbAddress) dbKind = 'managed';
	}

	async function chooseDatabase(e: SubmitEvent) {
		e.preventDefault();
		moving = true;
		error = '';
		try {
			const address = dbKind === 'postgres' ? (dbInUse === 'postgres' && !dbAddress.trim() ? null : dbAddress.trim()) : '';
			if (dbKind === 'managed' ? dbInUse !== 'managed' : address !== null) {
				await api.setupDatabase(address ?? '', dbKind === 'managed');
				if (dbKind !== dbInUse && !(await back())) throw new Error(t('The server did not come back. Look at its log.'));
			}
			askDatabase = false;
		} catch (err) {
			error = err instanceof Error ? err.message : t('Setup failed');
		} finally {
			moving = false;
		}
	}

	// The server starts again on the chosen disk, so it is away for a moment.
	async function back() {
		for (let i = 0; i < 40; i++) {
			await new Promise((r) => setTimeout(r, 500));
			if (await api.setupStatus().catch(() => null)) return true;
		}
		return false;
	}

	async function choose(e: SubmitEvent) {
		e.preventDefault();
		moving = true;
		error = '';
		try {
			const moved = await api.setupLocation(chosen);
			if (moved && !(await back())) throw new Error(t('The server did not come back. Look at its log.'));
			places = [];
		} catch (err) {
			error = err instanceof Error ? err.message : t('Setup failed');
		} finally {
			moving = false;
		}
	}

	let created = $state(false);
	let tellUpdates = $state(true);
	// Then finding faces, the one for this machine's memory chosen (the owner, 2026-12-09); then files from
	// elsewhere. Without an answer from the server, that step is left out: the admin page has it too.
	type Model = 'off' | 'light' | 'arcface';
	let askFaces = $state(false);
	let faceModel = $state<Model>('light');
	let recommended = $state<Model>();
	let memory = $state(0);

	async function chooseFaces(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = '';
		try {
			await api.setAdminFaces(faceModel);
			askFaces = false;
		} catch (err) {
			error = err instanceof Error ? err.message : t('Setup failed');
		} finally {
			busy = false;
		}
	}

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = '';
		try {
			session.set(await api.setup({ username, email, display_name: displayName, password }));
			// Asked here, on by default (ADR 0049); a failure leaves it on, as it is unasked.
			if (!tellUpdates) await api.setUpdateCheck(false).catch(() => {});
			const faces = await api.adminFaces().catch(() => null);
			if (faces) {
				faceModel = recommended = faces.recommended ?? faces.model;
				memory = faces.memory ?? 0;
				askFaces = true;
			}
			created = true; // more steps: faces, then files from elsewhere (K1041)
		} catch (err) {
			error = err instanceof Error ? err.message : t('Setup failed');
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head><title>{t('Set up')} · KeptBox</title></svelte:head>

<h1 class="text-lg font-semibold tracking-tight">{askFaces ? t('Find the people in your photos?') : created ? t('Files from elsewhere?') : t('Welcome to KeptBox')}</h1>
{#if askFaces}
	<p class="mt-1 leading-relaxed text-muted">{t('KeptBox can group your photos by the faces in them, on this server. It takes memory while new photos are read. You can change it later in Administration.')}</p>
	<form class="mt-5 flex flex-col gap-2" onsubmit={chooseFaces}>
		<FacesChoice chosen={faceModel} {recommended} {memory} onchoose={(m) => (faceModel = m)} stacked />
		{#if error}<p class="text-danger" role="alert">{error}</p>{/if}
		<button type="submit" disabled={busy} class="mt-2 h-10 rounded-md bg-accent font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-60">{t('Continue')}</button>
	</form>
{:else if created}
	<p class="mt-1 leading-relaxed text-muted">{t('Bring them in from Nextcloud, ownCloud, a NAS or Google Takeout. You can do it later in Settings too.')}</p>
	<div class="mt-5 flex flex-col gap-2">
		<button type="button" class="h-10 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover" onclick={() => goto('/settings#import', { replaceState: true })}>{t('Bring in files')}</button>
		<button type="button" class="h-10 rounded-md border border-line px-4 hover:bg-hover" onclick={() => goto('/', { replaceState: true })}>{t('Later')}</button>
	</div>
{:else if places.length}
	<p class="mt-1 leading-relaxed text-muted">{t('This machine has more than one disk. Where should your files live?')}</p>
	<form class="mt-5 flex flex-col gap-2" onsubmit={choose}>
		{#each places as p (p.path)}
			<label
				class="flex items-start gap-3 rounded-md border border-line p-3 {p.writable
					? 'cursor-pointer hover:bg-hover'
					: 'opacity-60'} {chosen === p.path ? 'border-accent' : ''}"
			>
				<input type="radio" name="place" value={p.path} bind:group={chosen} disabled={!p.writable} class="mt-1" />
				<span class="min-w-0 flex-1">
					<span class="block font-medium break-all">{p.path}</span>
					<span class="block text-xs text-muted">
						{t('{free} free of {total}', { free: formatSize(p.free_bytes), total: formatSize(p.total_bytes) })}{p.type ? ` · ${p.type}` : ''}
					</span>
					{#if p.recommended}<span class="block text-xs text-accent">{t('Recommended: the most room')}</span>{/if}
					{#if p.card}<span class="block text-xs text-muted">{t('A memory card: small, and it wears out with use')}</span>{/if}
					{#if !p.writable}<span class="block text-xs text-danger">{t('KeptBox cannot write here. Give the user it runs as access to this disk, then reload.')}</span>{/if}
				</span>
			</label>
		{/each}
		{#if error}<p class="text-danger" role="alert">{error}</p>{/if}
		<button
			type="submit"
			disabled={moving || !chosen}
			class="mt-2 h-10 rounded-md bg-accent font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-60"
		>
			{moving ? t('Setting up the disk…') : t('Continue')}
		</button>
	</form>
{:else if askDatabase}
	<p class="mt-1 leading-relaxed text-muted">{t('Which database should KeptBox use?')}</p>
	<form class="mt-5 flex flex-col gap-2" onsubmit={chooseDatabase}>
		<DatabaseChoice bind:kind={dbKind} bind:address={dbAddress} current={dbInUse} {managed} {running} onlookagain={lookAgain} stacked />
		{#if error}<p class="text-danger" role="alert">{error}</p>{/if}
		<button type="submit" disabled={moving || (dbKind === 'postgres' && dbInUse !== 'postgres' && !dbAddress.trim())} class="mt-2 h-10 rounded-md bg-accent font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-60">
			{moving ? (dbKind === 'managed' ? t('Setting up PostgreSQL…') : t('Trying the database…')) : t('Continue')}
		</button>
	</form>
{:else}
<p class="mt-1 leading-relaxed text-muted">{t('Create the administrator account. You can add more people later.')}</p>
<form class="mt-5 flex flex-col gap-4" onsubmit={submit}>
	<Field
		label={t('Username')}
		bind:value={username}
		autocomplete="username"
		required
		autofocus
		pattern={'[a-z0-9][a-z0-9._\\-]{1,31}'}
		hint={t('Lowercase letters, digits, dots and dashes. Your files go in a folder with this name.')}
		oninput={() => (username = username.toLowerCase())}
	/>
	<Field label={t('Name')} bind:value={displayName} autocomplete="name" placeholder={t('Optional')} />
	<Field label={t('Email')} type="email" bind:value={email} autocomplete="email" required />
	<Field label={t('Password')} type="password" bind:value={password} autocomplete="new-password" required minlength={10} hint={t('At least 10 characters.')} />
	<label class="flex items-start gap-2">
		<input type="checkbox" class="mt-1" bind:checked={tellUpdates} />
		<span>
			{t('Tell me when a new version is out')}
			<span class="block text-sm text-muted">{t('Asks GitHub once a day for the newest release. Nothing about this server is sent.')}</span>
		</span>
	</label>
	{#if error}<p class="text-danger" role="alert">{error}</p>{/if}
	<button
		type="submit"
		disabled={busy}
		class="mt-1 h-10 rounded-md bg-accent font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-60"
	>
		{busy ? t('Creating account…') : t('Create account')}
	</button>
</form>
{/if}
