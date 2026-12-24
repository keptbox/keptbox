<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import { ChevronDown, ChevronUp, CircleAlert, CircleCheck, Folder, Files, RotateCw, X } from '@lucide/svelte';
	import { uploads, type UploadItem } from '#lib/uploads.svelte.ts';
	import FileIcon, { kindOf } from './FileIcon.svelte';
	import { formatSize } from './FileList.svelte';
	import { goto } from '$app/navigation';
	import { session } from '#lib/session.svelte.ts';

	// A file that came: a click opens it where it went (K1139).
	function openDone(u: UploadItem) {
		if (!u.node) return;
		const folder = u.parentId === session.me?.root_id ? '/' : `/folder/${u.parentId}`;
		goto(`${folder}?show=${u.node}&open=1`);
	}

	let collapsed = $state(false);

	const going = (i: UploadItem) => i.status === 'queued' || i.status === 'uploading';

	// A folder, or many files at once, is one line: how many of how many, and a ring for how far.
	type Line = { kind: 'batch'; id: number; label: string; folder: boolean; done: number; count: number; failed: number; sent: number; size: number } | { kind: 'file'; item: UploadItem };
	const lines = $derived.by(() => {
		const out: Line[] = [];
		const byBatch = new Map<number, Line & { kind: 'batch' }>();
		for (const b of uploads.batches) {
			const line = { kind: 'batch' as const, id: b.id, label: b.label, folder: b.folder, done: 0, count: 0, failed: 0, sent: 0, size: 0 };
			byBatch.set(b.id, line);
			out.push(line);
		}
		for (const i of uploads.items) {
			const line = i.batch === undefined ? undefined : byBatch.get(i.batch);
			if (!line) {
				out.push({ kind: 'file', item: i });
				continue;
			}
			line.count++;
			line.size += i.size;
			line.sent += i.status === 'done' ? i.size : i.sent;
			if (i.status === 'done') line.done++;
			if (i.status === 'error') line.failed++;
		}
		return out.filter((l) => l.kind === 'file' || l.count > 0);
	});
	const busy = (l: Line) => (l.kind === 'file' ? going(l.item) : l.done + l.failed < l.count);
	const activeLines = $derived(lines.filter(busy).length);
	const failed = $derived(uploads.items.filter((i) => i.status === 'error').length);
	const title = $derived(
		activeLines
			? activeLines === 1 ? t('1 item uploading') : t('{n} items uploading', { n: activeLines })
			: failed
				? failed === 1 ? t('1 upload failed') : t('{n} uploads failed', { n: failed })
				: lines.length === 1 ? t('1 upload complete') : t('{n} uploads complete', { n: lines.length })
	);
	const left = $derived(activeLines ? uploads.secondsLeft : null);

	function leftText(s: number) {
		const m = Math.round(s / 60);
		if (s < 60) return t('Less than a minute left…');
		if (m < 60) return t('{n} min left…', { n: m });
		return t('{h} h {m} min left…', { h: Math.floor(m / 60), m: m % 60 });
	}

	function onbeforeunload(e: BeforeUnloadEvent) {
		if (activeLines) e.preventDefault();
	}
</script>

<svelte:window {onbeforeunload} />

{#snippet ring(part: number)}
	<svg viewBox="0 0 20 20" class="size-5 -rotate-90" aria-hidden="true">
		<circle cx="10" cy="10" r="8" fill="none" stroke="currentColor" stroke-width="2.5" class="text-line" />
		<circle cx="10" cy="10" r="8" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" class="text-accent transition-[stroke-dashoffset]" stroke-dasharray={2 * Math.PI * 8} stroke-dashoffset={2 * Math.PI * 8 * (1 - part)} />
	</svg>
{/snippet}

{#if lines.length > 0}
	<div class="fixed end-4 bottom-4 z-40 w-[min(24rem,calc(100vw-2rem))] overflow-hidden rounded-lg border border-line bg-bg shadow-pop" role="region" aria-label={t('Uploads')}>
		<div class="flex h-11 items-center gap-2 bg-subtle pe-2 ps-4">
			<span class="min-w-0 flex-1 truncate font-medium">{title}</span>
			<button type="button" class="grid size-7 place-items-center rounded text-muted hover:bg-hover hover:text-fg" aria-label={collapsed ? t('Expand') : t('Collapse')} onclick={() => (collapsed = !collapsed)}>
				{#if collapsed}<ChevronUp size={16} />{:else}<ChevronDown size={16} />{/if}
			</button>
			{#if activeLines === 0}
				<button type="button" class="grid size-7 place-items-center rounded text-muted hover:bg-hover hover:text-fg" aria-label={t('Close')} onclick={() => uploads.clearFinished()}>
					<X size={16} />
				</button>
			{/if}
		</div>
		{#if activeLines}
			<!-- How long, and a way to stop all of it, as one line under the title. -->
			<div class="flex h-9 items-center gap-2 border-y border-line ps-4 pe-2 text-xs text-muted">
				<span class="min-w-0 flex-1 truncate tabular-nums">{left === null ? t('Starting…') : leftText(left)}</span>
				<button type="button" class="rounded px-2 py-1 font-medium text-accent hover:bg-hover" onclick={() => uploads.cancelAll()}>{t('Cancel')}</button>
			</div>
		{/if}
		{#if !collapsed}
			<ul class="max-h-72 overflow-y-auto py-1">
				{#each lines as l (l.kind === 'file' ? `f${l.item.id}` : `b${l.id}`)}
					{#if l.kind === 'batch'}
						<li class="flex items-center gap-3 px-4 py-2">
							{#if l.folder}<Folder size={20} class="shrink-0 text-accent" />{:else}<Files size={20} class="shrink-0 text-accent" />{/if}
							<div class="min-w-0 flex-1">
								<div class="truncate" title={l.label}>{l.label}</div>
								<div class="text-xs text-muted tabular-nums">
									{l.done}/{l.count}{#if l.failed}<span class="text-danger">{' · '}{t('{n} failed', { n: l.failed })}</span>{/if}
								</div>
							</div>
							{#if l.done === l.count}
								<CircleCheck size={20} class="text-accent" aria-label={t('Done')} />
							{:else if l.done + l.failed === l.count}
								<CircleAlert size={20} class="text-danger" aria-hidden="true" />
							{:else}
								<span title={`${formatSize(l.sent)} / ${formatSize(l.size)}`}>{@render ring(l.size ? l.sent / l.size : 0)}</span>
								<button type="button" class="grid size-7 place-items-center rounded text-muted hover:bg-hover hover:text-fg" aria-label={t('Cancel {name}', { name: l.label })} onclick={() => uploads.cancelBatch(l.id)}>
									<X size={15} />
								</button>
							{/if}
						</li>
					{:else}
						{@const u = l.item}
						{@const pct = u.size ? Math.min(100, (u.sent / u.size) * 100) : 100}
						<li class="flex items-center gap-3 px-4 py-2">
							<FileIcon kind={kindOf(u.name)} />
							<div class="min-w-0 flex-1">
								{#if u.status === 'done' && u.node}
									<button type="button" class="block max-w-full truncate text-start hover:underline" title={u.name} onclick={() => openDone(u)}>{u.name}</button>
								{:else}
									<div class="truncate" title={u.name}>{u.name}</div>
								{/if}
								{#if u.status === 'uploading' || u.status === 'queued'}
									<div class="mt-0.5 text-xs text-muted tabular-nums">
										{u.waiting === 'network' ? t('Waiting for the network') : u.waiting ? t('Waiting for the server') : u.status === 'queued' ? t('Waiting') : t('{size} of {size2}', { size: formatSize(u.sent), size2: formatSize(u.size) }) + (u.speed ? ` · ${formatSize(u.speed)}/s` : '')}
									</div>
								{:else if u.status === 'error'}
									<div class="mt-0.5 text-xs text-danger">{u.error}</div>
								{:else if u.status === 'canceled'}
									<div class="mt-0.5 text-xs text-muted">{t('Canceled')}</div>
								{:else}
									<div class="mt-0.5 text-xs text-muted">{formatSize(u.size)}</div>
								{/if}
							</div>
							{#if u.status === 'done'}
								<CircleCheck size={20} class="text-accent" aria-label={t('Done')} />
							{:else if u.status === 'error'}
								<CircleAlert size={18} class="text-danger" aria-hidden="true" />
								<button type="button" class="grid size-7 place-items-center rounded text-muted hover:bg-hover hover:text-fg" aria-label={t('Retry {name}', { name: u.name })} onclick={() => uploads.retry(u.id)}>
									<RotateCw size={15} />
								</button>
							{:else if u.status !== 'canceled'}
								{@render ring(pct / 100)}
								<button type="button" class="grid size-7 place-items-center rounded text-muted hover:bg-hover hover:text-fg" aria-label={t('Cancel {name}', { name: u.name })} onclick={() => uploads.cancel(u.id)}>
									<X size={15} />
								</button>
							{/if}
						</li>
					{/if}
				{/each}
			</ul>
		{/if}
	</div>
{/if}
