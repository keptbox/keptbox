<script lang="ts">
	import Loading from '#lib/components/Loading.svelte';
	import Unloaded from '#lib/components/Unloaded.svelte';
	// Photos to clean up (ADR 0068): similar, blurred, screenshots. Nothing is chosen beforehand and nothing goes by
	// itself: what one chooses goes to the trash, with Undo.
	import { Check, Heart, Images, Sparkles, Trash2 } from '@lucide/svelte';
	import { onDestroy, untrack } from 'svelte';
	import { page } from '$app/state';
	import { api, ownerSource, type CleanTotals, type Node, type SimilarPhotos } from '#lib/api.ts';
	import { cleanKinds, type CleanKind } from '#lib/clean.ts';
	import { onFilesChanged } from '#lib/events.ts';
	import { locale, t } from '#lib/i18n/index.svelte.ts';
	import { photoMenu, trashNodes } from '#lib/photoActions.svelte.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import { fileView, PHOTO_SIZES } from '#lib/view.svelte.ts';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import { formatSize } from '#lib/components/FileList.svelte';
	import Menu, { type MenuItem } from '#lib/components/Menu.svelte';
	import PhotoSize, { ctrlWheel } from '#lib/components/PhotoSize.svelte';
	import PhotoTimeline from '#lib/components/PhotoTimeline.svelte';
	import SelectionBar from '#lib/components/SelectionBar.svelte';
	import Thumbnail from '#lib/components/Thumbnail.svelte';
	import Viewer from '#lib/components/Viewer.svelte';

	const kind = $derived<CleanKind>(cleanKinds.find((k) => k.kind === page.url.searchParams.get('kind'))?.kind ?? 'similar');
	const what = $derived(cleanKinds.find((k) => k.kind === kind)!);

	let totals = $state<CleanTotals | null>(null);
	let groups = $state<SimilarPhotos[] | null>(null);
	let items = $state<Node[] | null>(null);
	let selected = $state(new Set<string>());
	let failed = $state<unknown>(null); // why there is no list to show
	let viewing = $state<{ files: Node[]; id: string } | null>(null);
	let menu = $state<{ x: number; y: number; items: MenuItem[] } | null>(null);

	const all = $derived(kind === 'similar' ? (groups ?? []).flatMap((g) => g.items) : (items ?? []));
	const chosen = $derived(all.filter((n) => selected.has(n.id)));
	const when = (n: Node) => n.taken_at || n.mtime;
	const day = (n: Node) => new Intl.DateTimeFormat(locale.current, { dateStyle: 'medium', timeStyle: 'short' }).format(when(n));

	// The first part at once, the rest behind it. A list shown already stays until the new one is whole.
	let loads = 0;
	async function load() {
		const mine = ++loads, now = kind;
		const wanted = () => mine === loads;
		api.cleanPhotos().then((r) => wanted() && (totals = r), () => {});
		try {
			const fresh = (now === 'similar' ? groups : items) === null;
			const got: SimilarPhotos[] = [], list: Node[] = [];
			for (let at = 0, more = true; more; ) {
				const limit = at ? 500 : 60;
				if (now === 'similar') {
					const r = await api.similarPhotos(at, limit);
					if (!wanted()) return;
					got.push(...r.groups);
					more = r.more;
					if (fresh || !more) groups = [...got];
				} else {
					const r = await api.cleanList(now, at, limit);
					if (!wanted()) return;
					list.push(...r.items);
					more = r.more;
					if (fresh || !more) items = [...list];
				}
				at += limit;
			}
			failed = null;
			const there = new Set(all.map((n) => n.id));
			selected = new Set([...selected].filter((id) => there.has(id)));
		} catch (e) {
			if (!wanted()) return;
			if (now === 'similar' ? groups : items) toasts.error(e);
			else failed = e;
		}
	}
	$effect(() => {
		void kind; // this alone: load reads the list it then fills, and would begin again for ever
		untrack(() => {
			groups = items = failed = null;
			selected = new Set();
			load();
		});
	});
	onDestroy(onFilesChanged(load));

	function toggle(ids: string[], on = !ids.every((id) => selected.has(id))) {
		const next = new Set(selected);
		for (const id of ids) on ? next.add(id) : next.delete(id);
		selected = next;
	}
	// A picture always opens, chosen or not: one wants to look while choosing. Its circle chooses.
	const allButBest = (list: SimilarPhotos[]) => list.flatMap((g) => g.items.filter((n) => n.id !== g.best && !n.favorite && !g.kept.includes(n.id)).map((n) => n.id));

	// Gone from the page at once; the list is asked for again behind it.
	function leave(ids: Set<string>) {
		groups = groups?.map((g) => ({ ...g, items: g.items.filter((n) => !ids.has(n.id)) })).filter((g) => g.items.length > 1) ?? null;
		items = items?.filter((n) => !ids.has(n.id)) ?? null;
		selected = new Set([...selected].filter((id) => !ids.has(id)));
	}
	async function trash(list: Node[]) {
		leave(new Set(list.map((n) => n.id)));
		await trashNodes(list, load);
	}
	async function keep(list: Node[]) {
		const ids = list.map((n) => n.id);
		try {
			await api.keepPhotos(ids);
			leave(new Set(ids));
			toasts.success(ids.length === 1 ? t('It stays, and is not offered again') : t('{n} stay, and are not offered again', { n: ids.length }));
		} catch (e) {
			toasts.error(e);
		}
		load();
	}
	const button = 'flex h-10 items-center gap-2 rounded-md px-3 hover:bg-hover max-sm:px-2.5';
	const quiet = 'h-9 rounded-md px-3 text-sm hover:bg-hover [@media(pointer:coarse)]:h-11';
	const openMenu = (n: Node, x: number, y: number) => (menu = { x, y, items: photoMenu(selected.has(n.id) ? chosen : [n], load) });
</script>

<svelte:head><title>{t('Photos to clean up')} · KeptBox</title></svelte:head>

<div class="flex h-14 shrink-0 items-center gap-2 px-4 md:px-6">
	<h1 class="me-auto truncate text-lg font-semibold tracking-tight">{t('Photos to clean up')}</h1>
	<PhotoSize />
</div>

{#if selected.size > 0}
	<SelectionBar count={selected.size} total={all.length} onclear={() => (selected = new Set())} onall={() => toggle(all.map((n) => n.id), true)}>
		<button type="button" aria-label={t('Keep')} class={button} onclick={() => keep(chosen)}><Check size={16} class="text-muted" /> <span class="max-sm:hidden">{t('Keep')}</span></button>
		<button type="button" aria-label={t('Move to trash')} class={[button, 'text-danger']} onclick={() => trash(chosen)}><Trash2 size={16} /> <span class="max-sm:hidden">{t('Move to trash')} · {formatSize(chosen.reduce((sum, n) => sum + n.size, 0))}</span></button>
	</SelectionBar>
{/if}
<nav class="flex gap-1.5 overflow-x-auto px-4 pb-3 md:px-6" aria-label={t('Photos to clean up')}>
	{#each cleanKinds as k (k.kind)}
		<a href="/clean?kind={k.kind}" data-sveltekit-replacestate aria-current={k.kind === kind ? 'page' : undefined} class={['flex h-9 shrink-0 items-center gap-2 rounded-full px-3.5 text-sm [@media(pointer:coarse)]:h-11', k.kind === kind ? 'bg-accent-soft font-medium text-accent' : 'text-muted hover:bg-hover']}>
			{t(k.label)}
			{#if totals?.[k.kind].count}<span class="tabular-nums">{totals[k.kind].count.toLocaleString()}</span>{/if}
		</a>
	{/each}
</nav>

{#if all.length}
	<div class="flex flex-wrap items-center gap-x-4 gap-y-1 px-4 pb-3 text-sm text-muted md:px-6">
		<p class="me-auto">
			{#if kind === 'similar'}{t('Taken one after another and nearly the same. The sharpest is marked; you choose what goes.')}
			{:else if kind === 'blurred'}{t('The least sharp first. Look before you choose: some are blurred on purpose.')}
			{:else}{t('Told by their name or folder, the newest first.')}{/if}
		</p>
		{#if kind === 'similar' && groups}<button type="button" class="{quiet} text-accent" onclick={() => toggle(allButBest(groups!), true)}>{t('Select all but the best')}</button>{/if}
	</div>
{/if}
<div use:ctrlWheel>
	{#if failed}
		<Unloaded why={failed} again={load} />
	{:else if kind === 'similar' && groups?.length}
		<ul class="space-y-6 px-4 pb-10 md:px-6">
			{#each groups as g (g.items[0].id)}
				<!-- Drawn as they come near: there can be thousands. -->
				<li data-similar class="[content-visibility:auto] [contain-intrinsic-size:auto_14rem]">
					<div class="mb-1.5 flex items-center gap-1">
						<h2 class="me-auto min-w-0 truncate text-sm font-medium tabular-nums">{day(g.items[0])} <span class="font-normal text-muted">· {t('{n} photos', { n: g.items.length })}</span></h2>
						<button type="button" class="{quiet} text-muted" onclick={() => keep(g.items)}>{t('Keep all')}</button>
						<button type="button" class="{quiet} text-accent" onclick={() => toggle(allButBest([g]))}>{t('All but the best')}</button>
					</div>
					<div class="grid gap-1" style="grid-template-columns: repeat(auto-fill, minmax({PHOTO_SIZES[fileView.photoSize]}rem, 1fr))">
						{#each g.items as n (n.id)}
							{@const on = selected.has(n.id)}
							<div class="group relative aspect-square overflow-hidden rounded-file-picture bg-subtle">
								<button type="button" class="absolute inset-0" aria-label={n.name} onclick={() => (viewing = { files: g.items, id: n.id })} oncontextmenu={(e) => (e.preventDefault(), openMenu(n, e.clientX, e.clientY))}>
									<Thumbnail entry={n} source={ownerSource} class="size-full object-cover" />
								</button>
								{#if on}<span class="pointer-events-none absolute inset-0 rounded-file-picture border-[3px] border-accent bg-accent/15"></span>{/if}
								<button type="button" role="checkbox" aria-checked={on} aria-label={t('Select {name}', { name: n.name })} class={['absolute start-1.5 top-1.5 grid size-6 place-items-center rounded-full border-2 border-white shadow [@media(pointer:coarse)]:size-8', on ? 'bg-accent text-accent-fg' : 'bg-black/25 text-transparent']} onclick={() => toggle([n.id])}><Check size={14} /></button>
								{#if n.id === g.best}
									<span class="pointer-events-none absolute start-1.5 bottom-1.5 flex items-center gap-1 rounded-full bg-black/60 px-2 py-0.5 text-xs font-medium text-white">
										{#if n.favorite}<Heart size={12} />{:else}<Sparkles size={12} />{/if} {t('Best')}
									</span>
								{/if}
							</div>
						{/each}
					</div>
				</li>
			{/each}
		</ul>
	{:else if kind !== 'similar' && items?.length}
		<PhotoTimeline {items} flat bind:selected tile={PHOTO_SIZES[fileView.photoSize]} dateOf={when} onopen={(n) => (viewing = { files: items!, id: n.id })} onmenu={openMenu} />
	{:else if (kind === 'similar' ? groups : items) === null}
		<Loading kind="photos" count={18} />
	{:else}
		<EmptyState icon={what.icon ?? Images} title={t('Nothing found')} body={totals?.waiting ? t('{n} photos are still to be looked at. This goes on by itself.', { n: totals.waiting.toLocaleString() }) : t('What the server finds here later shows up by itself.')} />
	{/if}
</div>

{#if viewing}
	<Viewer files={viewing.files} id={viewing.id} onclose={() => (viewing = null)} onnavigate={(id) => viewing && (viewing.id = id)} />
{/if}
{#if menu}
	<Menu items={menu.items} x={menu.x} y={menu.y} onclose={() => (menu = null)} />
{/if}
