<script lang="ts">
	// Bringing files in from another service (K1041, K1140), drawn again from nothing (K1204): first where
	// the files are, as large rows that say what each needs; then that source's steps, numbered, with a way
	// back. An import that runs or ran is on top, with how far it has come. One at a time, in the background.
	import { inPane } from '#lib/settingsPane.ts';
	import { Archive, ArrowLeft, Check, ChevronRight, Cloud, ExternalLink, FolderInput, Images, Server, X } from '@lucide/svelte';
	import type { Component } from 'svelte';
	import { onDestroy, onMount } from 'svelte';
	import { api, type ImportJob, type Node } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import { formatSize } from './FileList.svelte';
	import Field from './Field.svelte';

	let { onclose }: { onclose: () => void } = $props();
	const pane = inPane();

	type Source = 'webdav' | 'takeout' | 'dropbox' | 'immich';
	let dialog = $state<HTMLDialogElement>();
	let job = $state<ImportJob | null>(null);
	let from = $state<Source | null>(null); // null: choosing where from
	let dropbox = $state(false); // offered by this server
	let signedIn = $state(false); // Dropbox's page opened: waiting for its code
	let code = $state('');
	let url = $state('');
	let username = $state('');
	let password = $state('');
	let apiKey = $state(''); // Immich's, for this run only
	// What comes from Immich besides the photos, asked at the start (the owner, 2026-12-09). The names only
	// when faces are not looked for here: when they are, the names simply come.
	let albums = $state(true);
	let photos = $state(true);
	let videos = $state(true);
	let names = $state(true);
	let facesOff = $state(false);
	let zips = $state<Node[]>([]);
	let busy = $state(false);
	let error = $state('');

	// The pace, from what came between two looks, smoothed (the owner, 2026-12-09: a big file looked frozen).
	let speed = $state(0);
	let before: { bytes: number; at: number } | null = null;
	async function look() {
		try {
			job = await api.importStatus();
			const now = Date.now();
			if (job?.state !== 'running') {
				speed = 0;
				before = null;
			} else {
				if (before && now > before.at && job.bytes >= before.bytes) {
					const pace = ((job.bytes - before.bytes) * 1000) / (now - before.at);
					speed = speed ? speed * 0.6 + pace * 0.4 : pace;
				}
				before = { bytes: job.bytes, at: now };
			}
		} catch {
			/* asked again in a moment */
		}
	}
	const timer = setInterval(() => job?.state === 'running' && look(), 1500);
	onDestroy(() => clearInterval(timer));
	onMount(() => {
		(pane ? dialog?.show() : dialog?.showModal());
		look();
		api.importOffers().then((on) => (dropbox = on), () => {});
		api.browsePage({ type: 'archives' }, 0).then((p) => (zips = p.items.filter((n) => /takeout/i.test(n.name))), () => {});
	});

	const sources = $derived<{ id: Source; icon: Component<{ size?: number }>; title: string; about: string }[]>([
		{ id: 'webdav', icon: Server, title: t('Nextcloud, ownCloud or a NAS'), about: t('Through its WebDAV address.') },
		{ id: 'takeout', icon: Archive, title: t('Google Drive and Photos'), about: t('From the zips Google Takeout makes.') },
		{ id: 'immich', icon: Images, title: 'Immich', about: t('Your photos, videos, albums and people, with an API key.') },
		...(dropbox ? [{ id: 'dropbox' as const, icon: Cloud, title: 'Dropbox', about: t('Sign in on Dropbox and paste its code.') }] : [])
	]);
	const chosen = $derived(sources.find((s) => s.id === from));
	const running = $derived(job?.state === 'running');
	// How far, where the other service said how much (K1310): by bytes, and the time left at the pace so far.
	// Those there already from a run before count by number: their bytes did not come again.
	// Those there already from a run before are out of the total: it is what comes (2026-12-09).
	const part = $derived(job?.total_bytes ? Math.min(1, job.bytes / job.total_bytes) : job?.total ? Math.min(1, (job.files + job.skipped + (job.had ?? 0)) / job.total) : null);
	const left = $derived.by(() => {
		if (!job || !running || !job.total_bytes || job.bytes <= 0) return '';
		const seconds = ((Date.now() - job.started_at) / 1000) * ((job.total_bytes - job.bytes) / job.bytes);
		if (seconds < 60) return t('Less than a minute left');
		if (seconds < 3600) return t('About {n} min left', { n: Math.ceil(seconds / 60) });
		return t('About {n} h left', { n: Math.round(seconds / 360) / 10 });
	});
	const doing = $derived(
		job?.phase === 'listing' ? t('Getting the list…') : job?.phase === 'folders' ? t('Making folders: {n}', { n: job.folders }) : job?.phase === 'albums' ? t('Making the albums…') : job?.phase === 'people' ? t('Naming the people: {n} photos', { n: job.named ?? 0 }) : ''
	);

	function choose(s: Source | null) {
		from = s;
		error = '';
		if (s === 'immich') api.people().then((p) => (facesOff = !p.available), () => {});
	}
	async function start(body: Parameters<typeof api.startImport>[0]) {
		busy = true;
		error = '';
		try {
			job = await api.startImport(body);
			password = '';
			apiKey = '';
			code = '';
			signedIn = false;
		} catch (e) {
			error = e instanceof Error ? e.message : t('Something went wrong');
		} finally {
			busy = false;
		}
	}
	// Dropbox's own page in a new tab, where the person allows it and is shown a code to paste here.
	async function openDropbox() {
		error = '';
		try {
			const page = await api.dropboxSignIn();
			window.open(page, '_blank', 'noopener');
			signedIn = true;
		} catch (e) {
			error = e instanceof Error ? e.message : t('Something went wrong');
		}
	}
	async function stop() {
		try {
			await api.stopImport();
			await look();
		} catch (e) {
			toasts.error(e);
		}
	}

	const primary = 'flex h-10 w-full items-center justify-center gap-2 rounded-lg bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-60';
</script>

{#snippet step(n: number, title: string, done = false)}
	<div class="flex items-center gap-3">
		<span class={['grid size-6 shrink-0 place-items-center rounded-full text-xs font-semibold', done ? 'bg-accent text-accent-fg' : 'bg-accent-soft text-accent']}>
			{#if done}<Check size={13} strokeWidth={3} />{:else}{n}{/if}
		</span>
		<span class="font-medium">{title}</span>
	</div>
{/snippet}

<dialog
	bind:this={dialog}
	aria-label={t('Bring in files')}
	class={pane ? 'static m-0 w-full max-w-none rounded-xl border border-line bg-bg p-0 text-fg' : 'm-auto w-[min(34rem,calc(100vw-2rem))] rounded-xl border border-line bg-bg p-0 text-fg shadow-pop backdrop:bg-black/40'}
	oncancel={(e) => (e.preventDefault(), onclose())}
>
	<header class="flex items-center gap-3 border-b border-line px-5 py-4">
		{#if chosen}
			<button type="button" class="-ms-1.5 grid size-8 place-items-center rounded-md text-muted hover:bg-hover hover:text-fg" aria-label={t('All sources')} title={t('All sources')} onclick={() => choose(null)}><ArrowLeft size={18} class="rtl:rotate-180" /></button>
			<h2 class="min-w-0 flex-1 truncate text-base font-semibold">{chosen.title}</h2>
		{:else}
			<FolderInput size={18} class="text-accent" />
			<h2 class="flex-1 text-base font-semibold">{t('Bring in files')}</h2>
		{/if}
		<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Close')} onclick={onclose}><X size={18} /></button>
	</header>

	<div class="max-h-[75vh] space-y-5 overflow-y-auto px-5 py-5">
		{#if job}
			<!-- The import that runs or ran: what, how far, and the way to it. -->
			<section class="rounded-xl border border-line bg-subtle p-4" aria-label={t('Import')} role="status">
				<div class="flex items-center gap-2">
					<span class="min-w-0 flex-1 truncate font-medium">{job.from}</span>
					<span class={['rounded-full px-2 py-0.5 text-xs font-medium', job.state === 'failed' ? 'bg-danger/10 text-danger' : job.state === 'done' ? 'bg-success/10 text-success' : 'bg-bg text-muted']}>
						{({ running: t('Bringing in…'), done: t('Done'), failed: t('Stopped by an error'), stopped: t('Stopped') } as Record<string, string>)[job.state]}
					</span>
				</div>
				{#if running && doing}
					<p class="mt-1 text-sm text-muted tabular-nums" data-import-phase>{doing}</p>
				{:else}
					<p class="mt-1 text-sm text-muted tabular-nums">
						{job.total && job.total_bytes ? t('{n} of {total} files, {size} of {all}', { n: job.files, total: job.total, size: formatSize(job.bytes), all: formatSize(job.total_bytes) }) : job.total ? t('{n} of {total} files, {size}', { n: job.files, total: job.total, size: formatSize(job.bytes) }) : t('{n} files, {size}', { n: job.files, size: formatSize(job.bytes) })}{#if running && speed >= 1024} · <span data-import-speed>{formatSize(speed)}/s</span>{/if}{#if job.folders} · {t('{n} folders', { n: job.folders })}{/if}{#if job.had} · {t('{n} there already', { n: job.had })}{/if}{#if job.named} · {t('{n} with people named', { n: job.named })}{/if}{#if job.skipped} · {t('{n} left out', { n: job.skipped })}{/if}
					</p>
				{/if}
				{#if running}
					<div class="mt-3 h-1.5 overflow-hidden rounded-full bg-line" role="progressbar" aria-label={t('Import')} aria-valuemin="0" aria-valuemax="100" aria-valuenow={part === null ? undefined : Math.round(part * 100)}>
						{#if part !== null && job.phase === 'files'}
							<div class="h-full rounded-full bg-accent transition-[width]" style:width="{Math.max(2, part * 100)}%"></div>
						{:else}
							<div class="h-full w-1/3 animate-[kb-slide_1s_ease-in-out_infinite] rounded-full bg-accent"></div>
						{/if}
					</div>
					<div class="mt-2 flex items-center gap-3">
						<p class="min-w-0 flex-1 text-xs text-muted">{#if left}{left} · {/if}{t('It goes on in the background: you can close this.')}</p>
						<button type="button" class="h-9 shrink-0 rounded-lg border border-line bg-bg px-3 hover:bg-hover" onclick={stop}>{t('Stop')}</button>
					</div>
				{/if}
				{#if job.error}<p class="mt-2 text-sm text-danger">{job.error}</p>{/if}
				{#if job.folder_id && !running}<a href="/folder/{job.folder_id}" class="mt-2 inline-flex items-center gap-1 text-sm font-medium text-accent hover:underline">{t('Open the folder')} <ChevronRight size={14} class="rtl:rotate-180" /></a>{/if}
			</section>
		{/if}

		{#if !chosen}
			<!-- Where the files are: one large row each, what it needs said under it. -->
			<div>
				<p class="mb-3 font-medium">{t('Where are your files?')}</p>
				<ul class="space-y-2" aria-label={t('Sources')}>
					{#each sources as s (s.id)}
						<li>
							<button type="button" class="group flex w-full items-center gap-4 rounded-xl border border-line p-3.5 text-start hover:border-accent hover:bg-hover" onclick={() => choose(s.id)}>
								<span class="grid size-11 shrink-0 place-items-center rounded-lg bg-accent-soft text-accent"><s.icon size={22} /></span>
								<span class="min-w-0 flex-1">
									<span class="block font-medium">{s.title}</span>
									<span class="block text-sm text-muted">{s.about}</span>
								</span>
								<ChevronRight size={18} class="shrink-0 text-faint group-hover:text-accent rtl:rotate-180" />
							</button>
						</li>
					{/each}
				</ul>
				<p class="mt-4 text-sm text-muted">{t('Everything comes into a new folder in My files. Nothing changes where it comes from.')}</p>
			</div>
		{:else if from === 'webdav'}
			<form class="space-y-4" onsubmit={(e) => (e.preventDefault(), start({ kind: 'webdav', url, username, password }))}>
				<p class="text-sm text-muted">{t('Its WebDAV address, as its own settings show it. Everything in it comes into a new folder.')}</p>
				<Field label={t('WebDAV address')} bind:value={url} required placeholder="https://cloud.example.com/remote.php/dav/files/me/" />
				<div class="grid gap-4 sm:grid-cols-2">
					<Field label={t('Username')} bind:value={username} required autocomplete="off" />
					<Field label={t('Password')} type="password" bind:value={password} required autocomplete="off" />
				</div>
				<p class="text-xs text-muted">{t('Used for this import only, not kept.')}</p>
				{#if error}<p class="rounded-lg bg-danger/10 px-3 py-2 text-sm text-danger" role="alert">{error}</p>{/if}
				<button type="submit" disabled={busy || running} class={primary}>{t('Bring them in')}</button>
			</form>
		{:else if from === 'takeout'}
			<div class="space-y-4">
				<div class="space-y-1.5">
					{@render step(1, t('Ask Google for your files'))}
					<p class="ps-9 text-sm text-muted">{t('At takeout.google.com choose Drive and Google Photos, as .zip files.')}</p>
					<a href="https://takeout.google.com" target="_blank" rel="noreferrer noopener" class="ms-9 inline-flex items-center gap-1 text-sm font-medium text-accent hover:underline">takeout.google.com <ExternalLink size={13} /></a>
				</div>
				<div class="space-y-1.5">
					{@render step(2, t('Upload the zips into My files.'), zips.length > 0)}
				</div>
				<div class="space-y-2">
					{@render step(3, t('Choose one'))}
					<p class="ps-9 text-sm text-muted">{t('Photos keep the date they were taken.')}</p>
					{#if error}<p class="ms-9 rounded-lg bg-danger/10 px-3 py-2 text-sm text-danger" role="alert">{error}</p>{/if}
					{#if zips.length}
						<ul class="ms-9 divide-y divide-line rounded-xl border border-line">
							{#each zips as z (z.id)}
								<li class="flex items-center gap-3 px-3 py-2.5">
									<Archive size={18} class="shrink-0 text-muted" />
									<span class="min-w-0 flex-1 truncate">{z.name}</span>
									<span class="text-xs text-muted tabular-nums">{formatSize(z.size)}</span>
									<button type="button" disabled={busy || running} class="h-8 rounded-lg bg-accent px-3 text-sm font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-60" onclick={() => start({ kind: 'takeout', node_id: z.id })}>{t('Bring in')}</button>
								</li>
							{/each}
						</ul>
					{:else}
						<p class="ms-9 rounded-xl border border-dashed border-line p-4 text-center text-sm text-muted">{t('No Takeout zip in My files yet.')}</p>
					{/if}
				</div>
			</div>
		{:else if from === 'immich'}
			<form class="space-y-4" onsubmit={(e) => (e.preventDefault(), start({ kind: 'immich', url, api_key: apiKey, no_albums: !albums, no_people: !names, no_photos: !photos, no_videos: !videos }))}>
				<p class="text-sm text-muted">{t('Photos and videos come into From Immich, a folder for each year, with their albums, favorites and the names of the people in them. Run it again later and only what is new comes.')}</p>
				<Field label={t('Immich address')} bind:value={url} required placeholder="http://192.168.1.20:2283" hint={t('As you open Immich in the browser. If it runs on this same server, its network address, not localhost.')} />
				<Field label={t('API key')} type="password" bind:value={apiKey} required autocomplete="off" hint={t('In Immich: Account settings, API keys, New API key. Used for this import only, not kept.')} />
				<fieldset class="space-y-2">
					<legend class="mb-1 text-sm font-medium">{t('Bring along')}</legend>
					<label class="flex items-start gap-2.5 text-sm">
						<input type="checkbox" bind:checked={photos} data-immich="photos" class="mt-0.5 size-4 accent-[var(--kc-accent)]" />
						<span>{t('The photos')}</span>
					</label>
					<label class="flex items-start gap-2.5 text-sm">
						<input type="checkbox" bind:checked={videos} data-immich="videos" class="mt-0.5 size-4 accent-[var(--kc-accent)]" />
						<span>{t('The videos')}</span>
					</label>
					<label class="flex items-start gap-2.5 text-sm">
						<input type="checkbox" bind:checked={albums} data-immich="albums" class="mt-0.5 size-4 accent-[var(--kc-accent)]" />
						<span>{t('The albums')}</span>
					</label>
					<label class="flex items-start gap-2.5 text-sm">
						<input type="checkbox" bind:checked={names} data-immich="names" class="mt-0.5 size-4 accent-[var(--kc-accent)]" />
						<span
							>{t('The names of the people')}<span class="block text-muted"
								>{facesOff ? t('Faces are not looked for on this server. The names wait, and go to the faces once it is turned on.') : t('Each name goes to the face found in its place.')}</span
							></span
						>
					</label>
					{#if !photos && !videos}<p class="text-sm text-muted">{t('Choose the photos, the videos or both.')}</p>{/if}
				</fieldset>
				{#if error}<p class="rounded-lg bg-danger/10 px-3 py-2 text-sm text-danger" role="alert">{error}</p>{/if}
				<button type="submit" disabled={busy || running || (!photos && !videos)} class={primary}>{t('Bring them in')}</button>
			</form>
		{:else if from === 'dropbox'}
			<div class="space-y-5">
				<div class="space-y-2">
					{@render step(1, t('Open Dropbox and allow KeptBox.'), signedIn)}
					<div class="ps-9">
						<button type="button" class={[primary, signedIn && 'border border-line bg-bg text-fg hover:bg-hover']} onclick={openDropbox}>
							<ExternalLink size={16} />{signedIn ? t('Open Dropbox again') : t('Open Dropbox')}
						</button>
					</div>
				</div>
				<form class="space-y-2" onsubmit={(e) => (e.preventDefault(), start({ kind: 'dropbox', code }))}>
					{@render step(2, t('Paste the code it shows here.'))}
					<div class="space-y-3 ps-9">
						<Field label={t('Code from Dropbox')} bind:value={code} required autocomplete="off" disabled={!signedIn} hint={t('Used for this import only, not kept.')} />
						{#if error}<p class="rounded-lg bg-danger/10 px-3 py-2 text-sm text-danger" role="alert">{error}</p>{/if}
						<button type="submit" disabled={!signedIn || busy || running} class={primary}>{t('Bring them in')}</button>
					</div>
				</form>
			</div>
		{/if}
	</div>
</dialog>
