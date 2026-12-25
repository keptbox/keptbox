<script lang="ts">
	// What the server moves and copies now, and how far it is (ADR 0104): beside the uploads, on every page.
	import { t } from '#lib/i18n/index.svelte.ts';
	import { Copy, FolderInput, FolderTree, X } from '@lucide/svelte';
	import type { Work } from '#lib/api.ts';
	import { session } from '#lib/session.svelte.ts';
	import { works } from '#lib/works.svelte.ts';
	import { formatSize } from './FileList.svelte';

	const folder = (w: Work) => (w.parent_id === session.me?.root_id ? t('My files') : w.folder);
	const share = (w: Work) => (w.bytes ? w.done_bytes / w.bytes : w.files ? w.done_files / w.files : null);

	function left(w: Work) {
		const spent = (Date.now() - w.started_at) / 1000;
		if (!w.bytes || !w.done_bytes || spent < 3) return '';
		const s = (spent * (w.bytes - w.done_bytes)) / w.done_bytes;
		const m = Math.round(s / 60);
		if (s < 60) return t('Less than a minute left…');
		if (m < 60) return t('{n} min left…', { n: m });
		return t('{h} h {m} min left…', { h: Math.floor(m / 60), m: m % 60 });
	}
	const items = (w: Work) => (w.kind === 'arrange' ? (w.files ? t('{n} of {total}', { n: w.done_files.toLocaleString(), total: w.files.toLocaleString() }) : '') : w.items === 1 ? t('1 item') : t('{n} items', { n: w.items.toLocaleString() }));
	const line = (w: Work) => [items(w), w.bytes ? t('{size} of {size2}', { size: formatSize(w.done_bytes), size2: formatSize(w.bytes) }) : '', left(w)].filter(Boolean).join(' · ');
</script>

{#each works.going as w (w.id)}
	{@const part = share(w)}
	{@const title = w.kind === 'arrange' ? t('Putting photos in order in “{folder}”', { folder: folder(w) }) : w.kind === 'move' ? t('Moving to “{folder}”', { folder: folder(w) }) : t('Copying to “{folder}”', { folder: folder(w) })}
	<div class="pointer-events-auto rounded-lg border border-line bg-bg py-3 ps-4 pe-2 shadow-pop" role="status" data-work={w.kind}>
		<div class="flex items-center gap-3">
			{#if w.kind === 'move'}<FolderInput size={20} class="shrink-0 text-accent" />{:else if w.kind === 'arrange'}<FolderTree size={20} class="shrink-0 text-accent" />{:else}<Copy size={20} class="shrink-0 text-accent" />{/if}
			<div class="min-w-0 flex-1">
				<p class="truncate font-medium" {title}>{title}</p>
				<p class="mt-0.5 truncate text-xs text-muted tabular-nums" title={w.name}>{line(w)}</p>
			</div>
			<button type="button" class="grid size-8 shrink-0 place-items-center rounded text-muted hover:bg-hover hover:text-fg" aria-label={t('Stop')} title={t('Stop')} onclick={() => works.stop(w)}><X size={16} /></button>
		</div>
		<div class="mt-2 me-2 h-1.5 overflow-hidden rounded-full bg-hover" role="progressbar" aria-label={title} aria-valuenow={part === null ? undefined : Math.round(part * 100)} aria-valuemin="0" aria-valuemax="100">
			{#if part === null}
				<div class="h-full w-1/3 animate-[kb-slide_1s_ease-in-out_infinite] rounded-full bg-accent"></div>
			{:else}
				<div class="h-full rounded-full bg-accent transition-[width] duration-700" style:width="{part * 100}%"></div>
			{/if}
		</div>
		<p class="mt-2 text-xs text-muted">{t('This goes on by itself. You can leave this page and use KeptBox as usual.')}</p>
	</div>
{/each}
