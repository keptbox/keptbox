<script lang="ts">
	import Loading from '#lib/components/Loading.svelte';
	import Unloaded from '#lib/components/Unloaded.svelte';
	import { dates } from '#lib/components/FileList.svelte';
	import { locale, t } from '#lib/i18n/index.svelte.ts';
	import { Clock } from '@lucide/svelte';
	import { onDestroy } from 'svelte';
	import { api, type ActivityEntry } from '#lib/api.ts';
	import { onFilesChanged } from '#lib/events.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import FileIcon, { kindOf } from '#lib/components/FileIcon.svelte';
	import ListLook from '#lib/components/ListLook.svelte';
	import Thumbnail from '#lib/components/Thumbnail.svelte';
	import { ownerSource } from '#lib/api.ts';
	import { fileView } from '#lib/view.svelte.ts';

	// Big pictures as the app's large list, when that is the choice (K1139); a grid is a large list here.
	const big = $derived(fileView.mode !== 'list');
	// A picture where there is one to show: not for what is gone for good.
	const pictured = (e: ActivityEntry) => !!e.node && e.node.kind === 'file' && e.op !== 'purge';

	let items = $state<ActivityEntry[]>([]);
	let loading = $state(true);
	let failed = $state<unknown>(null); // why there is no list to show
	let only = $state<string | null>(null); // one kind, or all
	let asked = 0;

	async function load() {
		const ask = ++asked;
		try {
			const got = await api.activity(only ?? undefined);
			if (ask !== asked) return;
			items = got;
			failed = null;
		} catch (e) {
			if (ask !== asked) return;
			if (items.length) toasts.error(e);
			else failed = e;
		} finally {
			if (ask === asked) loading = false;
		}
	}
	load();

	function choose(kind: string | null) {
		if (kind === only) return;
		only = kind;
		items = [];
		failed = null;
		loading = true;
		load();
	}

	// A swipe sideways on a phone goes to the next kind or back, as in the app (K1307).
	function swipe(el: HTMLElement) {
		let x = 0, y = 0;
		const start = (e: TouchEvent) => ((x = e.touches[0].clientX), (y = e.touches[0].clientY));
		const end = (e: TouchEvent) => {
			const dx = e.changedTouches[0].clientX - x, dy = e.changedTouches[0].clientY - y;
			if (Math.abs(dx) < 60 || Math.abs(dx) < Math.abs(dy) * 1.5) return;
			const at = kinds.findIndex(([k]) => k === only) + (dx < 0 ? 1 : -1);
			if (at >= 0 && at < kinds.length) choose(kinds[at][0]);
		};
		el.addEventListener('touchstart', start, { passive: true });
		el.addEventListener('touchend', end, { passive: true });
		return { destroy: () => (el.removeEventListener('touchstart', start), el.removeEventListener('touchend', end)) };
	}

	const kinds: [string | null, string][] = [
		[null, t('All')],
		['create', t('Added')],
		['update', t('Changed')],
		['move', t('Moved')],
		['trash,restore', t('Trash')],
		['purge', t('Deleted for good')]
	];

	// A heading for each day, and the time in the row; another year says which.
	function dayOf(ms: number) {
		const d = new Date(ms),
			today = new Date();
		if (d.toDateString() === today.toDateString()) return t('Today');
		if (d.toDateString() === new Date(today.getFullYear(), today.getMonth(), today.getDate() - 1).toDateString()) return t('Yesterday');
		return dates(locale.current, d.getFullYear() === today.getFullYear() ? { weekday: 'long', day: 'numeric', month: 'long' } : { day: 'numeric', month: 'long', year: 'numeric' }).format(d);
	}
	const timeOf = (ms: number) => dates(locale.current, { hour: '2-digit', minute: '2-digit' }).format(new Date(ms));
	const days = $derived.by(() => {
		const out: { day: string; items: ActivityEntry[] }[] = [];
		for (const e of items) {
			const day = dayOf(e.at);
			if (out.at(-1)?.day === day) out.at(-1)!.items.push(e);
			else out.push({ day, items: [e] });
		}
		return out;
	});
	onDestroy(onFilesChanged(load));

	const verbs: Record<ActivityEntry['op'], string> = {
		create: t('Added'),
		update: t('Changed'),
		move: t('Moved or renamed'),
		trash: t('Moved to trash'),
		restore: t('Restored'),
		purge: t('Deleted for good')
	};

	// Where a click takes you: the item's folder, while it still has one.
	function href(e: ActivityEntry) {
		const n = e.node;
		if (!n) return null;
		if (n.trashed_at) return '/trash';
		if (n.kind === 'dir') return `/folder/${n.id}`;
		return n.parent_id ? `/folder/${n.parent_id}` : '/';
	}
</script>

<svelte:head><title>{t('Recent')} · KeptBox</title></svelte:head>

<div class="flex h-14 shrink-0 items-center gap-3 px-4 md:px-6">
	<h1 class="me-auto text-lg font-semibold tracking-tight">{t('Recent')}</h1>
	<ListLook />
</div>

<div class="flex flex-wrap gap-2 px-4 pb-2 md:px-6" role="group" aria-label={t('Show')}>
	{#each kinds as [kind, label] (label)}
		<button type="button" aria-pressed={only === kind} class={['h-8 rounded-full border px-3 text-sm', only === kind ? 'border-accent bg-accent-soft text-accent' : 'border-line hover:bg-hover']} onclick={() => choose(kind)}>{label}</button>
	{/each}
</div>

{#if failed}
	<Unloaded why={failed} again={load} />
{:else if loading && items.length === 0}
	<Loading />
{:else if items.length === 0}
	<EmptyState icon={Clock} title={t('Nothing yet')} body={only ? t('Nothing of this kind yet.') : t('What happens to your files shows up here.')} />
{:else}
	<div class="min-h-[60vh] px-2 pb-6 md:px-4" use:swipe data-recent-swipe>
		{#each days as d (d.day)}
			<h2 class="px-2 pt-4 pb-1 text-sm font-medium text-muted">{d.day}</h2>
			<ul>
				{#each d.items as e (e.seq)}
					<li>
						<svelte:element this={href(e) ? 'a' : 'div'} href={href(e)} class={['flex items-center gap-3 rounded-md px-2 hover:bg-hover', big ? 'h-20' : 'h-12']} data-recent-row>
							<span class={['relative grid shrink-0 place-items-center overflow-hidden rounded-file-picture', big ? 'size-16 bg-subtle' : 'size-9']}>
								<FileIcon kind={e.node ? kindOf(e.node.name, e.node.kind === 'dir') : 'other'} size={big ? 30 : 20} />
								{#if pictured(e)}<Thumbnail entry={e.node!} source={ownerSource} sizes={big ? '64px' : '36px'} class="absolute inset-0 size-full object-cover" />{/if}
							</span>
							{#if big}
								<span class="min-w-0 flex-1">
									<span class="block truncate font-medium">{e.node?.name ?? t('An item')}</span>
									<span class="block truncate text-xs text-muted">{verbs[e.op]} · {timeOf(e.at)}</span>
								</span>
							{:else}
								<span class="min-w-0 flex-1 truncate">{e.node?.name ?? t('An item')}</span>
								<span class="hidden text-muted sm:inline">{verbs[e.op]}</span>
								<span class="w-16 text-end text-xs text-muted tabular-nums">{timeOf(e.at)}</span>
							{/if}
						</svelte:element>
					</li>
				{/each}
			</ul>
		{/each}
	</div>
{/if}
