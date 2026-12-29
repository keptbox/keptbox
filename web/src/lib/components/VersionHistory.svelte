<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import { ChevronLeft, Download, History, Play, RotateCcw, X } from '@lucide/svelte';
	import { onMount } from 'svelte';
	import { api, type Node, type Version } from '#lib/api.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import { formatDate, formatSize } from './FileList.svelte';
	import { kindOf } from './FileIcon.svelte';
	import Unloaded from './Unloaded.svelte';

	let { node, onclose, onchanged }: { node: Node; onclose: () => void; onchanged: () => void } = $props();

	let dialog = $state<HTMLDialogElement>();
	let fresh = $state<Node | null>(null); // reloaded after a restore
	const current = $derived(fresh ?? node);
	let items = $state<Version[]>([]);
	let loading = $state(true);
	let failed = $state<unknown>(null); // why they are not here
	let busy = $state('');
	// A picture and a film are seen, small in the list and large after a click, to know which one to bring back.
	const kind = $derived(kindOf(node.name));
	const seen = $derived(kind === 'image' || kind === 'video');
	let large = $state<Version | null>(null);
	let missing = $state<Record<string, boolean>>({});

	async function load() {
		try {
			[items, fresh] = await Promise.all([api.versions(node.id), api.node(node.id)]);
			failed = null;
		} catch (e) {
			if (items.length) toasts.error(e);
			else failed = e;
		} finally {
			loading = false;
		}
	}

	onMount(() => {
		dialog?.showModal();
		load();
	});

	async function restore(v: Version) {
		busy = v.id;
		try {
			await api.restoreVersion(current, v.id);
			toasts.success(t('Restored the version from {date}. The replaced content is kept as a version.', { date: formatDate(v.created_at) }));
			large = null;
			await load();
			onchanged();
		} catch (e) {
			toasts.error(e);
		} finally {
			busy = '';
		}
	}
</script>

<dialog
	bind:this={dialog}
	aria-label={t('Version history of {name}', { name: node.name })}
	class="m-auto w-[min(40rem,calc(100vw-2rem))] rounded-xl border border-line bg-bg p-0 text-fg shadow-pop backdrop:bg-black/40"
	oncancel={(e) => (e.preventDefault(), large ? (large = null) : onclose())}
>
	<div class="flex items-center gap-3 border-b border-line px-5 py-4">
		{#if large}
			<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Back')} onclick={() => (large = null)}><ChevronLeft size={18} /></button>
		{:else}
			<History size={18} class="text-accent" />
		{/if}
		<h2 class="min-w-0 flex-1 truncate text-base font-semibold">{t('Versions of “{name}”', { name: node.name })}</h2>
		<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Close')} onclick={onclose}><X size={18} /></button>
	</div>
	{#if large}
		{@const v = large}
		<div class="grid h-[60vh] place-items-center bg-black">
			{#if kind === 'video'}
				<!-- svelte-ignore a11y_media_has_caption -->
				<video src={api.versionUrl(node.id, v.id)} controls autoplay class="max-h-[60vh] max-w-full"></video>
			{:else}
				<img src={api.versionThumbnailUrl(node.id, v, 2048)} alt={formatDate(v.created_at)} class="max-h-[60vh] max-w-full object-contain" />
			{/if}
		</div>
		<div class="flex items-center gap-3 px-5 py-3">
			<div class="min-w-0 flex-1">
				<div>{formatDate(v.created_at)}</div>
				<div class="text-xs text-muted">{formatSize(v.size)}</div>
			</div>
			<button type="button" disabled={!!busy} class="flex h-9 items-center gap-1.5 rounded-md border border-line px-3 hover:bg-hover disabled:opacity-50" onclick={() => restore(v)}>
				<RotateCcw size={15} /> {t('Restore')}
			</button>
		</div>
	{:else}
	<div class="max-h-[60vh] overflow-y-auto px-5 py-4">
		<ul class="divide-y divide-line rounded-lg border border-line">
			<li class="flex items-center gap-3 px-3 py-2.5">
				{#if seen}<span class="size-14 shrink-0 overflow-hidden rounded-md bg-subtle">{#if !missing.now}<img src={api.thumbnailUrl(current)} alt="" class="size-full object-cover" onerror={() => (missing.now = true)} />{/if}</span>{/if}
				<div class="min-w-0 flex-1">
					<div class="font-medium">{t('Current')}</div>
					<div class="text-xs text-muted">{formatDate(current.mtime)} · {formatSize(current.size)}</div>
				</div>
			</li>
			{#each items as v (v.id)}
				<li class="flex items-center gap-3 px-3 py-2.5">
					{#if seen}
						<button type="button" class="relative size-14 shrink-0 overflow-hidden rounded-md bg-subtle" aria-label={t('Look at the version from {date}', { date: formatDate(v.created_at) })} onclick={() => (large = v)}>
							{#if !missing[v.id]}<img src={api.versionThumbnailUrl(node.id, v)} alt="" class="size-full object-cover" onerror={() => (missing[v.id] = true)} />{/if}
							{#if kind === 'video'}<span class="absolute inset-0 grid place-items-center"><span class="grid size-6 place-items-center rounded-full bg-black/55 text-white"><Play size={12} fill="currentColor" /></span></span>{/if}
						</button>
					{/if}
					<div class="min-w-0 flex-1">
						<div>{formatDate(v.created_at)}</div>
						<div class="text-xs text-muted">{formatSize(v.size)}</div>
					</div>
					<a class="grid size-9 place-items-center rounded-md text-muted hover:bg-hover hover:text-fg" href={api.versionUrl(node.id, v.id)} download aria-label={t('Download version from {date}', { date: formatDate(v.created_at) })}>
						<Download size={16} />
					</a>
					<button
						type="button"
						disabled={!!busy}
						class="flex h-9 items-center gap-1.5 rounded-md border border-line px-3 hover:bg-hover disabled:opacity-50"
						onclick={() => restore(v)}
					>
						<RotateCcw size={15} /> {t('Restore')}
					</button>
				</li>
			{/each}
		</ul>
		{#if failed}
			<Unloaded small why={failed} again={load} />
		{:else if !loading && items.length === 0}
			<p class="mt-3 text-muted">{t('No earlier versions yet. When the file is replaced, the old one is kept here.')}</p>
		{:else}
			<p class="mt-3 text-xs text-faint">{t('Older versions are removed after a while; the three newest are always kept.')}</p>
		{/if}
	</div>
	{/if}
</dialog>
