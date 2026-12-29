<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import { ChevronDown, Square, Trash2, X } from '@lucide/svelte';
	import { onDestroy, onMount } from 'svelte';
	import { api, ApiError, ownerSource, type DuplicateCleanJob, type DuplicateGroup, type Duplicates, type Node } from '#lib/api.ts';
	import { onFilesChanged } from '#lib/events.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import { confirm } from './Dialog.svelte';
	import { formatSize } from './FileList.svelte';
	import FileIcon, { kindOf } from './FileIcon.svelte';
	import Thumbnail from './Thumbnail.svelte';
	import Unloaded from './Unloaded.svelte';
	import Viewer from './Viewer.svelte';

	let { onchanged }: { onchanged?: () => void } = $props();

	let loadSeq = 0;
	let failed = $state<unknown>(null); // why they are not here
	let found = $state<(Duplicates & { account: string }) | null>(null);
	let keep = $state<Record<string, string>>({}); // a group's content: the copy that stays
	let open = $state<Record<string, boolean>>({}); // groups looked into
	let shownCount = $state(12);
	let loadingMore = $state(false);
	let busy = $state(false); // single-group cleanup or starting a background run
	let stopping = $state(false);
	let job = $state<DuplicateCleanJob | null>(null);
	let dismissedAt = $state(0); // finished_at of a result banner the person closed
	let viewing = $state<{ files: Node[]; id: string } | null>(null);

	let pollTimer: ReturnType<typeof setTimeout> | undefined;
	let gone = false;
	let pollSeq = 0;

	const running = $derived(job?.state === 'running');
	const share = $derived(job?.total_groups ? Math.min(100, (100 * job.done_groups) / job.total_groups) : 0);

	const keyOf = (g: DuplicateGroup) => g.copies[0].node.content_hash ?? g.copies[0].node.id;
	const kept = (g: DuplicateGroup) => {
		const id = keep[keyOf(g)];
		return g.copies.some((c) => c.node.id === id) ? id : g.copies[0].node.id;
	};
	const shown = $derived(found ? found.groups.slice(0, shownCount) : []);
	const remainingCount = $derived(found ? Math.max(0, found.total_groups - shown.length) : 0);
	const frees = (g: DuplicateGroup) => g.size * (g.copies.length - 1);

	async function load() {
		const mine = ++loadSeq;
		try {
			const account = (await api.me()).user.id;
			if (!account) throw new Error(t('Something went wrong'));
			const page = await api.duplicates();
			if (gone || mine !== loadSeq) return;
			if (found?.account !== account) {
				keep = {};
				open = {};
				shownCount = 12;
			}
			found = { ...page, account };
			failed = null;
		} catch (e) {
			if (gone || mine !== loadSeq) return;
			if (found) toasts.error(e);
			else failed = e;
		}
	}

	function announceDone(done: DuplicateCleanJob) {
		if (done.state === 'stopped' && done.error) return; // The banner gives the reason.
		if (done.state === 'failed') {
			toasts.error(done.error ? t(done.error) : t('Something went wrong'));
		} else if (done.trashed > 0) {
			toasts.success(
				done.state === 'stopped'
					? t('Stopped. {n} moved to the trash. {size} comes back when they leave it.', { n: done.trashed, size: formatSize(done.freed_bytes) })
					: t('{n} moved to the trash. {size} comes back when they leave it.', { n: done.trashed, size: formatSize(done.freed_bytes) })
			);
		}
		if (done.refused_count > 0) {
			const why = done.refused[0]?.message ?? '';
			toasts.error(done.refused_count === 1 ? t('1 kept: {why}', { why }) : t('{n} kept: {why}', { n: done.refused_count, why }));
		}
	}

	async function checkJob(wasRunning = false) {
		const mine = ++pollSeq;
		clearTimeout(pollTimer);
		let next: DuplicateCleanJob | null = job;
		try {
			next = await api.duplicateCleaningStatus();
		} catch {
			// Unreachable for a moment: try again if we knew it was running.
			if (!gone && mine === pollSeq && (wasRunning || job?.state === 'running')) {
				pollTimer = setTimeout(() => checkJob(true), 1000);
			}
			return;
		}
		if (gone || mine !== pollSeq) return;
		const finishedNow = (wasRunning || job?.state === 'running') && !!next && next.state !== 'running';
		job = next;
		if (next?.state === 'running') {
			pollTimer = setTimeout(() => checkJob(true), 600);
			return;
		}
		stopping = false;
		if (finishedNow && next) {
			announceDone(next);
			await load();
			onchanged?.();
		}
	}

	onMount(() => {
		load();
		checkJob(false);
		const off = onFilesChanged(() => {
			if (!running) load();
		});
		return () => {
			gone = true;
			clearTimeout(pollTimer);
			off();
		};
	});
	onDestroy(() => {
		gone = true;
		clearTimeout(pollTimer);
	});

	// Send only the copies shown. The server checks the kept file and each revision before moving anything.
	async function clean(group: DuplicateGroup) {
		if (busy || running) return;
		busy = true;
		try {
			const stays = kept(group);
			const remove = group.copies.filter((c) => c.node.id !== stays).map((c) => c.node);
			const r = await api.cleanDuplicates([{ keep: stays, remove }]);
			let moved = 0, bytes = 0;
			for (const n of remove) if (r.trashed.has(n.id)) (moved++, (bytes += n.size));
			const why = r.refused[0]?.message;
			if (r.refused.length) toasts.error(r.refused.length === 1 ? t('1 kept: {why}', { why }) : t('{n} kept: {why}', { n: r.refused.length, why }));
			if (moved) toasts.success(t('{n} moved to the trash. {size} comes back when they leave it.', { n: moved, size: formatSize(bytes) }));
			await load();
			onchanged?.();
		} catch (e) {
			toasts.error(e);
		} finally {
			busy = false;
		}
	}

	async function cleanAll() {
		if (!found || busy || running) return;
		const account = found.account;
		const chosenKeep = Object.values(keep).filter(Boolean);
		const ok = await confirm({
			title: t('Move the extra copies to the trash?'),
			body: t('One copy of each stays, the one chosen here. From the trash they can still be restored.'),
			confirm: t('Move to trash')
		});
		if (!ok || account !== found?.account) return;
		busy = true;
		try {
			const started = await api.startDuplicateCleaning(account, chosenKeep);
			dismissedAt = 0;
			job = started;
			if (started.state === 'running') {
				clearTimeout(pollTimer);
				pollTimer = setTimeout(() => checkJob(true), 400);
			} else {
				announceDone(started);
				await load();
				onchanged?.();
			}
		} catch (e) {
			if (e instanceof ApiError && e.status === 409 && e.code === 'account_changed') {
				found = null;
				job = null;
				dismissedAt = 0;
				toasts.warning(t('Another account signed in. Reloading the list.'));
				await load();
			} else {
				toasts.error(e);
			}
			await checkJob(false);
		} finally {
			busy = false;
		}
	}

	async function stopCleaning() {
		if (!running || stopping) return;
		stopping = true;
		try {
			await api.stopDuplicateCleaning();
			await checkJob(true);
		} catch (e) {
			stopping = false;
			toasts.error(e);
		}
	}

	async function showMore() {
		if (!found || loadingMore) return;
		const nextCount = shownCount + 12;
		if (nextCount > found.groups.length && found.groups.length < found.total_groups) {
			loadingMore = true;
			try {
				const list = found;
				const page = await api.duplicates(list.groups.length, 200);
				if (list !== found) return;
				const seen = new Set(found.groups.map(keyOf));
				const added = page.groups.filter((g) => !seen.has(keyOf(g)));
				found = { ...page, account: list.account, groups: [...found.groups, ...added] };
			} catch (e) {
				toasts.error(e);
			} finally {
				loadingMore = false;
			}
		}
		shownCount = nextCount;
	}

	const showLastResult = $derived(
		!!job &&
			job.state !== 'running' &&
			(job.finished_at ?? 0) !== dismissedAt &&
			(job.state === 'failed' || job.state === 'stopped' || job.refused_count > 0)
	);

	// Cut short, a name still ends with its type.
	function parts(name: string): [string, string] {
		const dot = name.lastIndexOf('.');
		return dot <= 0 || name.length - dot > 8 ? [name, ''] : [name.slice(0, dot), name.slice(dot)];
	}
</script>

{#if found}
	<section aria-label={t('Identical files')}>
		<h2 class="mb-2 font-semibold">{t('Identical files')}</h2>
		{#if running && job}
			<div class="mb-3 max-w-2xl rounded-lg border border-line bg-subtle px-4 py-3" role="status" data-duplicates-cleaning>
				<div class="flex items-start gap-3">
					<div class="min-w-0 flex-1">
						<p class="font-medium tabular-nums">
							{job.total_groups
								? t('Cleaning up extra copies: {done} of {total} groups · {size} freed', {
										done: job.done_groups.toLocaleString(),
										total: job.total_groups.toLocaleString(),
										size: formatSize(job.freed_bytes)
									})
								: t('Cleaning up extra copies…')}
						</p>
						<p class="mt-0.5 text-sm text-muted">{t('This goes on by itself. You can leave this page and use KeptBox as usual.')}</p>
					</div>
					<button
						type="button"
						disabled={stopping}
						class="flex h-8 shrink-0 items-center gap-1.5 rounded-md border border-line bg-bg px-2.5 text-sm hover:bg-hover disabled:opacity-60"
						onclick={stopCleaning}
					>
						<Square size={13} /> {stopping ? t('Stopping…') : t('Stop')}
					</button>
				</div>
				<div class="mt-2 h-1.5 overflow-hidden rounded-full bg-hover">
					<div class="h-full rounded-full bg-accent transition-[width] duration-300" style:width="{share}%"></div>
				</div>
			</div>
		{:else if showLastResult && job}
			<div class="mb-3 flex max-w-2xl items-start gap-3 rounded-lg border border-line bg-subtle px-4 py-2.5 text-sm" role="status" data-duplicates-result>
				<p class="min-w-0 flex-1">
					{#if job.state === 'failed'}
						{t('Last clean-up failed: {why}', { why: job.error ? t(job.error) : t('Something went wrong') })}
					{:else if job.state === 'stopped' && job.error}
						{t(job.error)}
					{:else if job.state === 'stopped'}
						{t('Last clean-up stopped at {done} of {total} groups ({size} freed).', {
							done: job.done_groups.toLocaleString(),
							total: job.total_groups.toLocaleString(),
							size: formatSize(job.freed_bytes)
						})}
					{:else if job.refused_count > 0}
						{job.refused_count === 1
							? t('1 kept: {why}', { why: job.refused[0]?.message ?? '' })
							: t('{n} kept: {why}', { n: job.refused_count, why: job.refused[0]?.message ?? '' })}
					{/if}
				</p>
				<button type="button" class="grid size-6 shrink-0 place-items-center rounded text-muted hover:bg-hover" aria-label={t('Close')} onclick={() => (dismissedAt = job?.finished_at ?? 0)}>
					<X size={14} />
				</button>
			</div>
		{/if}
		{#if found.groups.length === 0}
			<p class="text-muted">{t('No two of your files are the same.')}</p>
		{:else}
			<div class="mb-3 flex max-w-2xl flex-wrap items-center gap-x-4 gap-y-2">
				<p class="me-auto text-muted">{found.total_groups === 1 ? t('1 file exists more than once. Keeping one copy frees {size}.', { size: formatSize(found.wasted_bytes) }) : t('{n} files exist more than once. Keeping one copy of each frees {size}.', { n: found.total_groups, size: formatSize(found.wasted_bytes) })}</p>
				<button type="button" disabled={busy || running} class="flex h-9 items-center gap-2 rounded-md border border-line px-3 text-danger hover:bg-hover disabled:opacity-60 [@media(pointer:coarse)]:h-11" onclick={cleanAll}>
					<Trash2 size={16} /> {busy || running ? t('Moving…') : t('Clean up all')}
				</button>
			</div>
			<ul class="max-w-2xl space-y-3">
				{#each shown as g (keyOf(g))}
					{@const stays = kept(g)}
					<li class="rounded-lg border border-line" data-duplicates>
						<div class="flex items-center gap-1 pe-1.5">
							<button type="button" class="flex min-h-13 min-w-0 flex-1 items-center gap-3 rounded-lg py-1.5 ps-3 pe-2 text-start hover:bg-hover" aria-expanded={!!open[keyOf(g)]} onclick={() => (open[keyOf(g)] = !open[keyOf(g)])}>
								<span class="relative h-9 shrink-0" style="width: {36 + 8 * (Math.min(g.copies.length, 3) - 1)}px">
									{#each g.copies.slice(0, 3) as c, i (c.node.id)}
										<span class="absolute top-0 grid size-9 place-items-center rounded border border-bg bg-subtle" style="inset-inline-start: {8 * i}px; z-index: {3 - i}">
											<FileIcon kind={kindOf(c.node.name)} />
											<Thumbnail entry={c.node} source={ownerSource} class="absolute inset-0 size-full rounded-file-picture object-cover" />
										</span>
									{/each}
								</span>
								<span class="min-w-0 flex-1">
									<span class="block truncate">{g.copies[0].node.name}</span>
									<span class="block text-xs text-muted tabular-nums">{t('{n} copies · frees {size}', { n: g.copies.length, size: formatSize(frees(g)) })}</span>
								</span>
								<ChevronDown size={16} class="shrink-0 text-muted transition-transform {open[keyOf(g)] ? 'rotate-180' : ''}" />
							</button>
						</div>
						{#if open[keyOf(g)]}
						<div class="flex items-center gap-3 border-y border-line py-1.5 ps-3 pe-1.5">
							<span class="me-auto text-xs text-muted">{t('Choose the one that stays. A click on a file opens it.')}</span>
							<button type="button" disabled={busy || running} class="h-9 rounded-md px-3 text-sm text-danger hover:bg-hover disabled:opacity-60 [@media(pointer:coarse)]:h-11" onclick={() => clean(g)}>{g.copies.length === 2 ? t('Trash the other one') : t('Trash the others')}</button>
						</div>
						{#each g.copies as c (c.node.id)}
							{@const [stem, ext] = parts(c.node.name)}
							<div class="flex min-h-13 items-center gap-3 px-3 py-1.5">
								<input
									type="radio"
									class="size-4.5 shrink-0 accent-accent"
									name="keep-{keyOf(g)}"
									checked={c.node.id === stays}
									disabled={busy || running}
									aria-label={t('Keep {name} in {folder}', { name: c.node.name, folder: c.folder || t('My files') })}
									onchange={() => (keep[keyOf(g)] = c.node.id)}
								/>
								<button type="button" class="flex min-w-0 flex-1 items-center gap-3 rounded-md text-start hover:underline" title={c.node.name} onclick={() => (viewing = { files: g.copies.map((x) => x.node), id: c.node.id })}>
									<span class="relative grid size-9 shrink-0 place-items-center">
										<FileIcon kind={kindOf(c.node.name)} />
										<Thumbnail entry={c.node} source={ownerSource} class="absolute inset-0 size-full rounded-file-picture bg-subtle object-cover" />
									</span>
									<span class="min-w-0">
										<span class="flex"><span class="truncate">{stem}</span>{#if ext}<span class="shrink-0">{ext}</span>{/if}</span>
										<span class="block truncate text-xs text-muted">{c.folder ? `${t('My files')} / ${c.folder.replaceAll('/', ' / ')}` : t('My files')}</span>
									</span>
								</button>
								{#if c.node.id === stays}<span class="shrink-0 text-xs font-medium text-accent">{t('Stays')}</span>{/if}
							</div>
						{/each}
						{/if}
					</li>
				{/each}
			</ul>
			{#if remainingCount > 0}
				<button type="button" disabled={loadingMore} class="mt-3 h-9 rounded-md border border-line px-3 hover:bg-hover disabled:opacity-60" onclick={showMore}>
					{loadingMore ? t('Loading more…') : t('Show more ({n} left)', { n: remainingCount })}
				</button>
			{/if}
		{/if}
	</section>
{:else if failed}
	<section aria-label={t('Identical files')}>
		<h2 class="mb-2 font-semibold">{t('Identical files')}</h2>
		<Unloaded small why={failed} again={load} />
	</section>
{/if}

{#if viewing}
	<Viewer files={viewing.files} id={viewing.id} onclose={() => (viewing = null)} onnavigate={(id) => viewing && (viewing.id = id)} />
{/if}
