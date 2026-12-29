<script lang="ts">
	import { languages, locale, t, type Language } from '#lib/i18n/index.svelte.ts';
	import { Check, FolderInput, ChevronRight, CloudUpload, Fingerprint, HardDriveDownload, KeyRound, MonitorSmartphone, PackageOpen, ShieldCheck, Smartphone } from '@lucide/svelte';
	import type { Component } from 'svelte';
	import { api } from '#lib/api.ts';
	import { chooseMapTiles, mapTilesChosen } from '#lib/maptiles.ts';
	import { session } from '#lib/session.svelte.ts';
	import { accents, theme, type Accent } from '#lib/theme.svelte.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import { fileLooks, fileView, folderLooks } from '#lib/view.svelte.ts';
	import FileIcon from '#lib/components/FileIcon.svelte';
	import AppPasswords from '#lib/components/AppPasswords.svelte';
	import Backup from '#lib/components/Backup.svelte';
	import Devices from '#lib/components/Devices.svelte';
	import { confirm } from '#lib/components/Dialog.svelte';
	import ChangePassword from '#lib/components/ChangePassword.svelte';
	import ImportFiles from '#lib/components/ImportFiles.svelte';
	import ExcludedFolders from '#lib/components/ExcludedFolders.svelte';
	import Passkeys from '#lib/components/Passkeys.svelte';
	import PhotoReading from '#lib/components/PhotoReading.svelte';
	import TwoFactor from '#lib/components/TwoFactor.svelte';
	import { providePane } from '#lib/settingsPane.ts';
	import { onMount } from 'svelte';
	import { replaceState } from '$app/navigation';

	let excludingPhotos = $state(false);
	type Section = 'import' | 'password' | 'passkeys' | 'twoFactor' | 'devices' | 'backup' | 'appPasswords';
	let open = $state<Section | null>(null);
	// Tabs on top, as pCloud has them (K1135): one group at a time, each row a short line and its control on
	// the right. #appearance and #import open theirs.
	type Tab = 'account' | 'files' | 'appearance' | 'photos';
	let tab = $state<Tab>('account');
	const tabs = $derived<{ id: Tab; label: string }[]>([
		{ id: 'account', label: t('Account') },
		{ id: 'files', label: t('Files') },
		{ id: 'appearance', label: t('Appearance') },
		{ id: 'photos', label: t('Photos') }
	]);
	const firstOf: Record<Tab, Section | null> = { account: 'password', files: 'backup', appearance: null, photos: null };
	function choose(next: Tab) {
		tab = next;
		replaceState(`#${next}`, {});
		if (wide) open = firstOf[next]; // the right column shows the tab's first, or nothing
	}
	// A wide screen opens a section in the right column, where the page was empty; a narrow one over it (K818).
	let wide = $state(false);
	onMount(() => {
		const q = window.matchMedia('(min-width: 1100px)');
		wide = q.matches;
		const hash = location.hash.slice(1);
		if (hash === 'import') (tab = 'files'), (open = 'import'); // from the step after setup (K1041)
		else if (tabs.some((x) => x.id === hash)) tab = hash as Tab;
		if (wide && !open) open = firstOf[tab]; // the right column is never empty to start with (K913)
		// From the theme menu's Accent colour…: the looks in sight, not to be looked for (K1008).
		if (hash === 'appearance') requestAnimationFrame(() => document.getElementById('appearance')?.scrollIntoView({ block: 'start' }));
		const changed = () => (wide = q.matches);
		q.addEventListener('change', changed);
		return () => q.removeEventListener('change', changed);
	});
	providePane({
		get on() {
			return wide;
		}
	});
	let mapTiles = $state(mapTilesChosen());
	const lookNames = $derived({ 'two-tone': t('Two-tone'), soft: t('Soft fill'), outline: t('Outline'), filled: t('Filled'), gradient: t('Gradient') });
	const fileLookNames = $derived({ letters: t('Letters'), symbols: t('Symbols') });

	async function exportAll() {
		const ok = await confirm({
			title: t('Export all your files?'),
			body: t('One zip with all your folders. The trash is left out.'),
			confirm: t('Download')
		});
		if (!ok) return;
		const at = await api.exportUrl().catch((e) => toasts.error(e));
		if (!at) return;
		const a = document.createElement('a');
		a.href = at;
		a.download = '';
		a.click();
	}

	// The tick reads on its dot: dark on the light colours, as app.css has --kc-accent-fg.
	const darkTick = new Set<Accent>(['i-cyan', 'i-green', 'i-yellow', 'i-orange', 'i-gray']);
	const control = 'h-9 min-w-0 rounded-md border border-line bg-bg px-2 text-muted [@media(pointer:coarse)]:h-11';
	const row = 'flex w-full items-center gap-3 px-3 py-2.5 text-start hover:bg-hover';
</script>

<svelte:head><title>{t('Settings')} · KeptBox</title></svelte:head>

{#snippet action(icon: Component<{ size?: number; class?: string }>, title: string, about: string, onclick: () => void, section?: Section, verb?: string)}
	{@const Icon = icon}
	<li>
		<!-- The one open in the right column is marked (K913); its control on the right (K1135). -->
		<button type="button" class={[row, section && open === section && 'bg-accent-soft']} aria-label={title} aria-current={section && open === section ? 'true' : undefined} {onclick}>
			<Icon size={18} class="shrink-0 text-muted" />
			<span class="min-w-0 flex-1">
				<span class="block font-medium">{title}</span>
				<span class="block text-sm text-muted">{about}</span>
			</span>
			{#if verb}
				<span class="shrink-0 rounded-md border border-line bg-bg px-3 py-1.5 text-sm font-medium" aria-hidden="true">{verb}</span>
			{:else}
				<ChevronRight size={16} class="shrink-0 text-faint" />
			{/if}
		</button>
	</li>
{/snippet}

<!-- Apple's system colours (the owner, 2026-12-21), as on the app's Style page: a dot, its name under it. -->
{#snippet swatches(title: string, chosen: Accent, choose: (a: Accent) => void)}
	<div class="@container px-3 py-2.5" role="radiogroup" aria-label={title}>
		<span class="mb-3 block font-medium" aria-hidden="true">{title}</span>
		<div class="grid grid-cols-5 gap-y-3 @lg:grid-cols-9">
			{#each accents as a (a.id)}
				<label class="group flex min-w-0 cursor-pointer flex-col items-center gap-1.5" data-folders={a.id}>
					<span class="relative grid size-10 place-items-center">
						<input
							type="radio"
							name={title}
							value={a.id}
							checked={chosen === a.id}
							onchange={() => choose(a.id)}
							class="absolute inset-0 cursor-pointer appearance-none rounded-full bg-(--kc-type-folder) ring-offset-2 ring-offset-bg group-hover:ring-2 group-hover:ring-line-strong checked:ring-2 checked:ring-fg group-hover:checked:ring-fg focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-accent"
						/>
						{#if chosen === a.id}<Check size={20} strokeWidth={2.5} class="pointer-events-none relative" style="color: light-dark({darkTick.has(a.id) ? '#14161c' : '#fff'}, #14161c)" />{/if}
					</span>
					<span class={['w-full truncate text-center text-xs', chosen === a.id ? 'font-medium text-fg' : 'text-muted']}>{t(a.label)}</span>
				</label>
			{/each}
		</div>
	</div>
{/snippet}

<div class="flex h-14 shrink-0 items-center px-4 md:px-6">
	<h1 class="text-lg font-semibold tracking-tight">{t('Settings')}</h1>
</div>
<div class="mb-6 flex gap-1 overflow-x-auto border-b border-line px-4 md:px-6" role="tablist" aria-label={t('Settings')}>
	{#each tabs as x (x.id)}
		<button type="button" role="tab" aria-selected={tab === x.id} class={['-mb-px h-10 shrink-0 border-b-2 px-3 font-medium', tab === x.id ? 'border-accent text-fg' : 'border-transparent text-muted hover:text-fg']} onclick={() => choose(x.id)}>{x.label}</button>
	{/each}
</div>

<div class={['px-4 pb-8 md:px-6', wide ? 'grid grid-cols-[minmax(0,42rem)_minmax(0,1fr)] gap-8' : '']}>
<div class="max-w-2xl space-y-8">
	{#if tab === 'account'}
	{#if session.me?.user.is_admin}
		<section aria-label={t('This server')}>
			<h2 class="mb-2 font-semibold">{t('This server')}</h2>
			<ul class="divide-y divide-line overflow-hidden rounded-lg border border-line">
				<li>
					<a href="/admin" class={row}>
						<ShieldCheck size={18} class="shrink-0 text-muted" />
						<span class="min-w-0 flex-1">
							<span class="block font-medium">{t('Administration')}</span>
							<span class="block text-sm text-muted">{t('Accounts, storage limits and the server.')}</span>
						</span>
						<ChevronRight size={16} class="shrink-0 text-faint" />
					</a>
				</li>
			</ul>
		</section>
	{/if}

	<section aria-label={t('Signing in')}>
		<h2 class="mb-2 font-semibold">{t('Signing in')}</h2>
		<ul class="divide-y divide-line overflow-hidden rounded-lg border border-line">
			{@render action(KeyRound, t('Change password'), t('Your other devices are signed out when you do.'), () => (open = 'password'), 'password', t('Change'))}
			{@render action(Fingerprint, t('Passkeys'), t('Fingerprint, face or a security key instead of a password.'), () => (open = 'passkeys'), 'passkeys', t('Manage'))}
			{@render action(Smartphone, t('Two-factor sign-in'), t('A code from an app on your phone, on top of the password.'), () => (open = 'twoFactor'), 'twoFactor', t('Set up'))}
			{@render action(MonitorSmartphone, t('Devices'), t('Where you are signed in. Sign out what you no longer use.'), () => (open = 'devices'), 'devices', t('Manage'))}
		</ul>
	</section>
	{:else if tab === 'files'}

	<section aria-label={t('Your files')}>
		<h2 class="mb-2 font-semibold">{t('Your files')}</h2>
		<ul class="divide-y divide-line overflow-hidden rounded-lg border border-line">
			{@render action(CloudUpload, t('Backup'), t('A copy of your files in a second place, such as another disk.'), () => (open = 'backup'), 'backup', t('Set up'))}
			{@render action(HardDriveDownload, t('App passwords (WebDAV)'), t('Your files as a network drive on a computer or phone.'), () => (open = 'appPasswords'), 'appPasswords', t('Manage'))}
			{@render action(FolderInput, t('Bring in files'), t('From Nextcloud, ownCloud, a NAS or Google Takeout.'), () => (open = 'import'), 'import', t('Open'))}
			{@render action(PackageOpen, t('Export all my files'), t('Everything as one zip, to keep somewhere else or to move away.'), exportAll, undefined, t('Download'))}
		</ul>
	</section>
	{:else if tab === 'appearance'}

	<section id="appearance" aria-label={t('Appearance')} class="scroll-mt-4">
		<h2 class="mb-2 font-semibold">{t('Appearance')}</h2>
		<div class="divide-y divide-line rounded-lg border border-line">
			<label class="flex items-center gap-3 px-3 py-2.5">
				<span class="me-auto font-medium">{t('Language')}</span>
				<select class={control} value={locale.current} onchange={(e) => locale.choose(e.currentTarget.value as Language)}>
					{#each languages as l (l.id)}<option value={l.id}>{l.label}</option>{/each}
				</select>
			</label>
			<label class="flex items-center gap-3 px-3 py-2.5">
				<span class="me-auto font-medium">{t('Theme')}</span>
				<select class={control} value={theme.current} onchange={(e) => theme.set(e.currentTarget.value as typeof theme.current)}>
					<option value="light">{t('Light')}</option>
					<option value="dark">{t('Dark')}</option>
					<option value="system">{t('Same as this device')}</option>
				</select>
			</label>
			<!-- Side by side, chosen by sight (the owner, 2026-12-23), each apart from the other (2026-12-21). -->
			{@render swatches(t('Accent colour'), theme.accent, (a) => theme.setAccent(a))}
			{@render swatches(t('Folder colour'), theme.folders, (a) => theme.setFolders(a))}
			<!-- Each look drawn as it is: chosen by sight, not by name (K606). -->
			<div class="flex flex-wrap items-center gap-3 px-3 py-2.5" role="radiogroup" aria-label={t('Folder icons')}>
				<span class="me-auto font-medium">{t('Folder icons')}</span>
				{#each folderLooks as look (look)}
					<button
						type="button"
						role="radio"
						aria-checked={fileView.folderLook === look}
						aria-label={lookNames[look]}
						title={lookNames[look]}
						class={['grid size-11 place-items-center rounded-md border', fileView.folderLook === look ? 'border-accent bg-accent-soft' : 'border-line hover:bg-hover']}
						onclick={() => fileView.setFolderLook(look)}
					>
						<FileIcon kind="folder" size={24} {look} />
					</button>
				{/each}
			</div>
			<div class="flex flex-wrap items-center gap-3 px-3 py-2.5" role="radiogroup" aria-label={t('File icons')}>
				<span class="me-auto font-medium max-sm:w-full">{t('File icons')}</span>
				{#each fileLooks as look (look)}
					<button
						type="button"
						role="radio"
						aria-checked={fileView.fileLook === look}
						aria-label={fileLookNames[look]}
						title={fileLookNames[look]}
						class={['flex h-11 items-center gap-1 rounded-md border px-2', fileView.fileLook === look ? 'border-accent bg-accent-soft' : 'border-line hover:bg-hover']}
						onclick={() => fileView.setFileLook(look)}
					>
						{#each ['sheet', 'slides', 'archive', 'android'] as const as kind (kind)}<FileIcon {kind} size={26} files={look} />{/each}
					</button>
				{/each}
			</div>
		</div>
	</section>
	{:else}
	<section aria-label={t('Photos')}>
		<h2 class="mb-2 font-semibold">{t('Photos')}</h2>
		<div class="divide-y divide-line rounded-lg border border-line">
			<label class="flex items-center gap-3 px-3 py-2.5">
				<span class="min-w-0 flex-1">
					<span class="block font-medium">{t('On this day')}</span>
					<span class="block text-sm text-muted">{t('Photos from this date in earlier years, on the Photos page.')}</span>
				</span>
				<input type="checkbox" class="size-5 shrink-0 accent-accent" checked={fileView.memories} onchange={(e) => fileView.setMemories(e.currentTarget.checked)} />
			</label>
			<!-- Which folders' photos and videos are on Photos (K1704, 2026-12-05), as a folder's menu also says. -->
			<button type="button" class="flex w-full items-center gap-3 px-3 py-2.5 text-start hover:bg-hover" onclick={() => (excludingPhotos = true)}>
				<span class="min-w-0 flex-1">
					<span class="block font-medium">{t('Folders on Photos')}</span>
					<span class="block text-sm text-muted">{t('All but some, or only the ones you choose: on Photos, the map and On this day.')}</span>
				</span>
				<ChevronRight size={18} class="shrink-0 text-muted" />
			</button>
			<PhotoReading />
			<label class="flex items-center gap-3 px-3 py-2.5">
				<span class="min-w-0 flex-1">
					<span class="block font-medium">{t('Map pictures from OpenStreetMap')}</span>
					<span class="block text-sm text-muted">{t('OpenStreetMap sees which areas you look at. Off: the map asks first.')}</span>
				</span>
				<input
					type="checkbox"
					class="size-5 shrink-0 accent-accent"
					bind:checked={mapTiles}
					onchange={() => chooseMapTiles(mapTiles)}
				/>
			</label>
		</div>
	</section>
	{/if}
</div>
{#if excludingPhotos}<ExcludedFolders kind="media" label={t('Photos')} onclose={() => (excludingPhotos = false)} onchanged={() => {}} />{/if}
{#if wide}
	<!-- The right column: the open section, in place; it stays in sight while the list scrolls. -->
	<div class="sticky top-4 self-start" data-pane>
		{#if !open && (tab === 'account' || tab === 'files')}<p class="rounded-xl border border-dashed border-line px-5 py-10 text-center text-sm text-muted">{t('Choose a setting on the left.')}</p>{/if}
		{@render sections()}
	</div>
{/if}
</div>



{#snippet sections()}
{#if open === 'import'}
	<ImportFiles onclose={() => (open = null)} />
{:else if open === 'password'}
	<ChangePassword onclose={() => (open = null)} />
{:else if open === 'twoFactor'}
	<TwoFactor onclose={() => (open = null)} />
{:else if open === 'backup'}
	<Backup onclose={() => (open = null)} />
{:else if open === 'devices'}
	<Devices onclose={() => (open = null)} />
{:else if open === 'passkeys'}
	<Passkeys onclose={() => (open = null)} />
{:else if open === 'appPasswords'}
	<AppPasswords onclose={() => (open = null)} />
{/if}
{/snippet}

{#if !wide}{@render sections()}{/if}
