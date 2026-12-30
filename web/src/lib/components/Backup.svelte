<script lang="ts">
	import { inPane } from '#lib/settingsPane.ts';
	import { Cloud, CloudUpload, HardDrive, ShieldAlert, X } from '@lucide/svelte';
	import { onDestroy, onMount } from 'svelte';
	import { api, type BackupPlaceStatus, type BackupProgress, type BackupSnapshot, type Node } from '#lib/api.ts';
	import { session } from '#lib/session.svelte.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import Unloaded from './Unloaded.svelte';
	import { ticked } from '#lib/tick.ts';
	import { confirm } from './Dialog.svelte';
	import Field from './Field.svelte';
	import { formatDate, formatSize } from './FileList.svelte';

	let { onclose }: { onclose: () => void } = $props();
	const pane = inPane(); // in the settings page's right column on a wide screen (K818)

	let dialog = $state<HTMLDialogElement>();
	let places = $state<BackupPlaceStatus[] | null>(null);
	let hour = $state(3); // each night at this hour (K1040)
	let topFolders = $state<Node[]>([]);
	let error = $state('');
	let busy = $state(false);

	// What is open: turning a place on, or bringing something back from it.
	let open = $state<{ name: string; mode: 'on' | 'back' } | null>(null);
	let passphrase = $state('');
	let repeat = $state('');
	let saved = $state(false);
	let encrypt = $state(false);
	let snapshots = $state<BackupSnapshot[] | null>(null);
	let chosen = $state('');

	let unread = $state<unknown>(null); // why the places are not here
	async function load() {
		try {
			const status = await api.backup();
			places = status.places;
			unread = null;
			hour = status.hour;
			if (!open && places.length === 1 && !places[0].backup && !places[0].progress) open = { name: places[0].name, mode: 'on' };
			if (places.some((p) => p.backup) && session.me && !topFolders.length) topFolders = (await api.children(session.me.root_id)).filter((n) => n.kind === 'dir');
		} catch (e) {
			if (places) toasts.error(e);
			else unread = e;
		}
	}

	// While something runs, show how it goes.
	const timer = setInterval(() => places?.some((p) => p.progress) && load(), 2000);
	onDestroy(() => clearInterval(timer));

	onMount(() => {
		(pane ? dialog?.show() : dialog?.showModal());
		load();
	});

	function show(name: string, mode: 'on' | 'back') {
		open = open?.name === name && open.mode === mode ? null : { name, mode };
		passphrase = repeat = chosen = error = '';
		saved = encrypt = false;
		snapshots = null;
		const place = places?.find((p) => p.name === name);
		if (mode === 'back' && place?.backup) list(place);
	}

	const failed = (err: unknown) => (error = err instanceof Error ? err.message : t('Something went wrong'));

	async function enable(e: SubmitEvent, place: BackupPlaceStatus) {
		e.preventDefault();
		error = '';
		const secret = encrypt || place.kind === 'cloud';
		if (secret && passphrase !== repeat) {
			error = t('The two passwords are not the same.');
			return;
		}
		busy = true;
		try {
			await api.enableBackup(place.name, secret ? passphrase : '');
			await api.runBackup(place.name);
			passphrase = repeat = '';
			open = null;
			await load();
		} catch (err) {
			failed(err);
		} finally {
			busy = false;
		}
	}

	async function list(place: BackupPlaceStatus) {
		busy = true;
		error = '';
		try {
			snapshots = await api.backupSnapshots(place.name, place.backup ? '' : passphrase);
			chosen = snapshots[0]?.name ?? '';
		} catch (err) {
			failed(err);
		} finally {
			busy = false;
		}
	}

	async function bringBack(place: BackupPlaceStatus) {
		busy = true;
		error = '';
		try {
			await api.restoreBackup(place.name, chosen, place.backup ? '' : passphrase);
			passphrase = '';
			open = null;
			await load();
		} catch (err) {
			failed(err);
		} finally {
			busy = false;
		}
	}

	async function act(work: () => Promise<unknown>) {
		try {
			await work();
			await load();
		} catch (e) {
			toasts.error(e);
		}
	}

	const choose = (p: BackupPlaceStatus, id: string, on: boolean) => api.setBackupFolders(p.name, on ? [...(p.backup?.folders ?? []), id] : (p.backup?.folders ?? []).filter((f) => f !== id)).then(load);

	async function disable(p: BackupPlaceStatus) {
		const body = t('No new backups are made; what is there can still be restored.');
		if (await confirm({ title: t('Turn off backup?'), body, confirm: t('Turn off'), danger: true })) act(() => api.disableBackup(p.name));
	}

	function room(p: BackupPlaceStatus) {
		if (p.free_bytes === null) return '';
		const free = formatSize(p.free_bytes);
		return p.total_bytes ? t('{free} free of {total}', { free, total: formatSize(p.total_bytes) }) : t('{free} free', { free });
	}

	function saying(p: BackupProgress) {
		switch (p.phase) {
			case 'queued':
				return t('Waiting for its turn');
			case 'looking':
				return t('Looking for what changed');
			case 'waiting':
				return t('The place asked to slow down. Going on in {n} min.', { n: Math.max(1, Math.round(((p.until ?? 0) - Date.now()) / 60000)) });
			case 'finishing':
				return t('Finishing');
			case 'restoring':
				return p.files_total ? t('Bringing back {done} of {total} files', { done: p.files, total: p.files_total }) : t('Bringing back');
			default:
				return p.files_total ? t('{done} of {total} files', { done: p.files, total: p.files_total }) : t('Sending');
		}
	}

	const share = (p: BackupProgress) => (p.bytes_total ? Math.min(100, (p.bytes / p.bytes_total) * 100) : 0);
</script>

<dialog
	bind:this={dialog}
	aria-label={t('Backup')}
	class={pane ? 'static m-0 w-full max-w-none rounded-xl border border-line bg-bg p-0 text-fg' : 'm-auto w-[min(40rem,calc(100vw-2rem))] rounded-xl border border-line bg-bg p-0 text-fg shadow-pop backdrop:bg-black/40'}
	oncancel={(e) => (e.preventDefault(), onclose())}
>
	<div class="flex items-center gap-3 border-b border-line px-5 py-4">
		<CloudUpload size={18} class="text-accent" />
		<h2 class="flex-1 text-base font-semibold">{t('Backup')}</h2>
		<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Close')} onclick={onclose}><X size={18} /></button>
	</div>
	<div class="max-h-[75vh] space-y-3 overflow-y-auto px-5 py-4">
		{#if unread}
			<Unloaded small why={unread} again={load} />
		{:else if places === null}
			<!-- At once, while the places are asked for (K1007). -->
			<div class="space-y-2" aria-busy="true" aria-label={t('Loading')}>
				{#each [0, 1] as i (i)}<div class="h-14 animate-pulse rounded-lg bg-subtle"></div>{/each}
			</div>
		{/if}
		{#if places && places.length === 0}
			<p class="leading-relaxed text-muted">{t('No place for backups yet. Whoever runs the server can add a disk.')}</p>
		{/if}
		{#each places ?? [] as p (p.name)}
			{@const Icon = p.kind === 'cloud' ? Cloud : HardDrive}
			{@const job = p.backup}
			<section class="space-y-3 rounded-lg border border-line p-3" aria-label={p.name}>
				<div class="flex items-center gap-2.5">
					<Icon size={18} class="shrink-0 text-muted" />
					<h3 class="min-w-0 flex-1 truncate font-medium">{p.name}</h3>
					{#if room(p)}<span class="shrink-0 text-xs text-muted">{room(p)}</span>{/if}
				</div>

				{#if p.progress}
					<div class="space-y-1.5" role="status">
						<div class="flex items-center justify-between gap-3">
							<span>{saying(p.progress)}</span>
							{#if p.progress.bytes_total}<span class="shrink-0 text-xs text-muted tabular-nums">{formatSize(p.progress.bytes)} / {formatSize(p.progress.bytes_total)}</span>{/if}
						</div>
						<div class="h-1.5 overflow-hidden rounded-full bg-subtle"><div class="h-full rounded-full bg-accent transition-[width]" style="width: {share(p.progress)}%"></div></div>
					</div>
					<div class="flex justify-end"><button type="button" class="h-9 rounded-md border border-line px-3 hover:bg-hover" onclick={() => act(() => api.stopBackup(p.name))}>{t('Stop')}</button></div>
				{:else if job}
					<dl class="space-y-1">
						<div class="flex justify-between gap-3">
							<dt class="text-muted">{t('Last backup')}</dt>
							<dd>{job.last_ok_at ? formatDate(job.last_ok_at) : t('Never')}</dd>
						</div>
						<div class="flex justify-between gap-3">
							<dt class="text-muted">{t('Next backup')}</dt>
							<dd>{t('Each night at {time}', { time: `${String(hour).padStart(2, '0')}:00` })}</dd>
						</div>
						{#if job.last_ok_at && job.files !== null}
							<div class="flex justify-between gap-3"><dt class="text-muted">{t('Files')}</dt><dd class="tabular-nums">{job.files}</dd></div>
						{/if}
					</dl>
					{#if job.last_error}<p class="text-danger" role="alert">{job.last_error}</p>{/if}
					{#if job.skipped}<p class="text-muted">{t('{n} files could not be read and will be tried again next time.', { n: job.skipped })}</p>{/if}
					{#if topFolders.length}
						<fieldset class="space-y-1.5">
							<legend class="mb-1 font-medium">{t('What goes in')}</legend>
							<label class="flex items-center gap-2">
								<input type="checkbox" checked={job.folders.length === 0} class="accent-[var(--kc-accent)]" onchange={(e) => ticked(e, (on) => api.setBackupFolders(p.name, on ? [] : [topFolders[0].id]).then(load))} />
								{t('Everything')}
							</label>
							{#if job.folders.length}
								<p class="text-xs text-muted">{t('Only these folders. Files directly in My files always go in.')}</p>
								{#each topFolders as f (f.id)}
									<label class="flex items-center gap-2 ps-5">
										<input type="checkbox" checked={job.folders.includes(f.id)} class="accent-[var(--kc-accent)]" onchange={(e) => ticked(e, (on) => choose(p, f.id, on))} />
										<span class="truncate">{f.name}</span>
									</label>
								{/each}
							{/if}
						</fieldset>
					{/if}
					<div class="flex flex-wrap justify-end gap-2">
						<button type="button" class="h-9 rounded-md border border-line px-3 hover:bg-hover" onclick={() => show(p.name, 'back')}>{t('Bring back')}</button>
						<button type="button" class="h-9 rounded-md border border-line px-3 hover:bg-hover" onclick={() => disable(p)}>{t('Turn off')}</button>
						<button type="button" class="h-9 rounded-md bg-accent px-3 font-medium text-accent-fg hover:bg-accent-hover" onclick={() => act(() => api.runBackup(p.name))}>{t('Back up now')}</button>
					</div>
				{:else}
					<div class="flex flex-wrap justify-end gap-2">
						<button type="button" class="h-9 rounded-md border border-line px-3 hover:bg-hover" onclick={() => show(p.name, 'back')}>{t('Bring back an earlier backup')}</button>
						{#if open?.name !== p.name || open.mode !== 'on'}
							<button type="button" class="h-9 rounded-md bg-accent px-3 font-medium text-accent-fg hover:bg-accent-hover" onclick={() => show(p.name, 'on')}>{t('Turn on')}</button>
						{/if}
					</div>
				{/if}

				{#if p.said}<p class="text-muted break-words" role="status">{p.said.map((s) => t(s.text, s.with)).join(' ')}</p>{/if}

				{#if open?.name === p.name && open.mode === 'on' && !job && !p.progress}
					{@const secret = encrypt || p.kind === 'cloud'}
					<form class="space-y-3 border-t border-line pt-3" onsubmit={(e) => enable(e, p)}>
						{#if p.kind === 'cloud'}<p class="leading-relaxed text-muted">{t('An encrypted copy each night. The place sees neither names nor contents.')}</p>{/if}
						{#if p.kind === 'folder'}
							<label class="flex items-center gap-2"><input type="checkbox" bind:checked={encrypt} class="accent-[var(--kc-accent)]" /> {t('Encrypt this copy')}</label>
						{/if}
						{#if secret}
							<Field label={t('Backup passphrase')} type="password" bind:value={passphrase} required minlength={10} autocomplete="off" />
							<Field label={t('Repeat the passphrase')} type="password" bind:value={repeat} required autocomplete="off" />
							<p class="flex gap-2 rounded-lg border border-line bg-subtle p-3 leading-relaxed">
								<ShieldAlert size={18} class="mt-0.5 shrink-0 text-danger" />
								<span>{t('Keep it away from this server: without it nobody can open the backup.')}</span>
							</p>
							<label class="flex items-start gap-2"><input type="checkbox" required bind:checked={saved} class="mt-1 accent-[var(--kc-accent)]" /> {t('I have saved it')}</label>
						{:else}
							<p class="leading-relaxed text-muted">{t('Ordinary files on your disk, readable without KeptBox. Deleted or changed ones stay 30 days.')}</p>
						{/if}
						{#if error}<p class="text-danger" role="alert">{error}</p>{/if}
						<div class="flex justify-end"><button type="submit" disabled={busy} class="h-9 rounded-md bg-accent px-3 font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-60">{t('Turn on backup')}</button></div>
					</form>
				{/if}

				{#if open?.name === p.name && open.mode === 'back' && !p.progress}
					<div class="space-y-3 border-t border-line pt-3">
						<p class="leading-relaxed text-muted">{t('Files come back as a new folder in My files. Nothing that is there now is changed.')}</p>
						{#if !snapshots && !job}
							<form class="space-y-3" onsubmit={(e) => (e.preventDefault(), list(p))}>
								<Field label={t('Backup passphrase')} type="password" bind:value={passphrase} required autocomplete="off" />
								<div class="flex justify-end"><button type="submit" disabled={busy} class="h-9 rounded-md bg-accent px-3 font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-60">{busy ? t('Looking…') : t('Find my backup')}</button></div>
							</form>
						{/if}
						{#if snapshots}
							{#if snapshots.length}
								<fieldset class="max-h-44 space-y-1 overflow-y-auto">
									<legend class="mb-1 font-medium">{t('From when')}</legend>
									{#each snapshots as s (s.name)}
										<label class="flex items-center gap-2"><input type="radio" name="snapshot-{p.name}" value={s.name} bind:group={chosen} class="accent-[var(--kc-accent)]" /> {s.time ? formatDate(s.time) : t('The copy as it is')}</label>
									{/each}
								</fieldset>
								<div class="flex justify-end"><button type="button" disabled={busy || !chosen} class="h-9 rounded-md bg-accent px-3 font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-60" onclick={() => bringBack(p)}>{t('Bring back')}</button></div>
							{:else}
								<p class="text-muted">{t('Nothing has been backed up here yet.')}</p>
							{/if}
						{/if}
						{#if error}<p class="text-danger" role="alert">{error}</p>{/if}
					</div>
				{/if}
			</section>
		{/each}
	</div>
</dialog>
