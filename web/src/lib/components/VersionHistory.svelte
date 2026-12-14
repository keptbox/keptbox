<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import { Download, History, RotateCcw, X } from '@lucide/svelte';
	import { onMount } from 'svelte';
	import { api, type Node, type Version } from '#lib/api.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import { formatDate, formatSize } from './FileList.svelte';

	let { node, onclose, onchanged }: { node: Node; onclose: () => void; onchanged: () => void } = $props();

	let dialog = $state<HTMLDialogElement>();
	let fresh = $state<Node | null>(null); // reloaded after a restore
	const current = $derived(fresh ?? node);
	let items = $state<Version[]>([]);
	let loading = $state(true);
	let busy = $state('');

	async function load() {
		try {
			[items, fresh] = await Promise.all([api.versions(node.id), api.node(node.id)]);
		} catch (e) {
			toasts.error(e);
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
	oncancel={(e) => (e.preventDefault(), onclose())}
>
	<div class="flex items-center gap-3 border-b border-line px-5 py-4">
		<History size={18} class="text-accent" />
		<h2 class="min-w-0 flex-1 truncate text-base font-semibold">{t('Versions of “{name}”', { name: node.name })}</h2>
		<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Close')} onclick={onclose}><X size={18} /></button>
	</div>
	<div class="max-h-[60vh] overflow-y-auto px-5 py-4">
		<ul class="divide-y divide-line rounded-lg border border-line">
			<li class="flex items-center gap-3 px-3 py-2.5">
				<div class="min-w-0 flex-1">
					<div class="font-medium">{t('Current')}</div>
					<div class="text-xs text-muted">{formatDate(current.mtime)} · {formatSize(current.size)}</div>
				</div>
			</li>
			{#each items as v (v.id)}
				<li class="flex items-center gap-2 px-3 py-2.5">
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
		{#if !loading && items.length === 0}
			<p class="mt-3 text-muted">{t('No earlier versions yet. When the file is replaced, the old one is kept here.')}</p>
		{:else}
			<p class="mt-3 text-xs text-faint">{t('Older versions are removed after a while; the three newest are always kept.')}</p>
		{/if}
	</div>
</dialog>
