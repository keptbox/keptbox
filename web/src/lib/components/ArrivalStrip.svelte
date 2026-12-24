<script lang="ts">
	// Someone sent files through one's open link (ADR 0079): said at the top of every page, with the way to them, until
	// it is opened or put away, here or on the phone.
	import { Inbox, X } from '@lucide/svelte';
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { api, type Arrivals } from '#lib/api.ts';
	import { onFilesChanged } from '#lib/events.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { toasts } from '#lib/toast.svelte.ts';

	let arrivals = $state<Arrivals | null>(null);
	let last = 0;
	let later: ReturnType<typeof setTimeout> | undefined;
	async function look() {
		last = Date.now();
		arrivals = await api.arrivals().catch(() => arrivals); // a server that does not answer says nothing new
	}
	// Files change all the time while something syncs: asked for at most every ten seconds, and once after the last.
	function soon() {
		clearTimeout(later);
		later = setTimeout(look, Math.max(500, last + 10_000 - Date.now()));
	}
	onMount(() => {
		look();
		const off = onFilesChanged(soon);
		return () => (off(), clearTimeout(later));
	});

	async function seen(open?: string) {
		if (!arrivals) return;
		const { to } = arrivals;
		arrivals = null;
		if (open) goto(`/folder/${open}`);
		try {
			await api.arrivalsSeen(to);
		} catch (e) {
			toasts.error(e);
			look();
		}
	}
	const names = $derived(arrivals ? [...arrivals.folders.slice(0, 2).map((f) => f.name || t('My files')), ...(arrivals.folders.length > 2 ? [`+${arrivals.folders.length - 2}`] : [])].join(', ') : '');
</script>

{#if arrivals}
	<div role="status" data-arrivals class="flex shrink-0 items-center gap-x-3 border-b border-line bg-accent-soft px-4 py-2 text-sm md:px-6">
		<Inbox size={18} class="shrink-0 text-accent" />
		<span class="min-w-0 flex-1">{arrivals.files === 1 ? t('1 file came through your link: {folder}', { folder: names }) : t('{n} files came through your link: {folder}', { n: arrivals.files, folder: names })}</span>
		<button type="button" class="h-8 shrink-0 rounded-md border border-line-strong bg-bg px-3 hover:bg-hover" onclick={() => seen(arrivals?.folders[0].id)}>{t('Open')}</button>
		<button type="button" class="grid size-8 shrink-0 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Hide')} title={t('Hide')} onclick={() => seen()}><X size={16} /></button>
	</div>
{/if}
