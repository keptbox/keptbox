<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { Search, X } from '@lucide/svelte';
	import { api, type ContentHit, type Node } from '#lib/api.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import FileIcon, { kindOf } from '#lib/components/FileIcon.svelte';
	import FileList, { formatSize } from '#lib/components/FileList.svelte';
	import { anyFilter, endings, filtersFrom, searchURL, typeName, type SearchFilters } from '#lib/searchFilters.ts';

	const q = $derived(page.url.searchParams.get('q') ?? '');
	const filters = $derived(filtersFrom(page.url.searchParams));
	// The chosen filters as chips, each with its own way out (K7204).
	const chips = $derived.by(() => {
		const f = filters;
		const out: { key: keyof SearchFilters; label: string }[] = [];
		if (f.type) out.push({ key: 'type', label: typeName(f.type) });
		if (endings(f.ext)) out.push({ key: 'ext', label: endings(f.ext).split(',').map((x) => '.' + x).join(' ') });
		if (f.minSize) out.push({ key: 'minSize', label: t('At least {size}', { size: formatSize(f.minSize) }) });
		if (f.sinceDays) out.push({ key: 'sinceDays', label: f.sinceDays === 1 ? t('Changed today') : t('Changed in the last {n} days', { n: f.sinceDays }) });
		if (f.noHidden) out.push({ key: 'noHidden', label: t('Without hidden files') });
		return out;
	});
	function drop(key: keyof SearchFilters) {
		const f = { ...filters, [key]: key === 'noHidden' ? false : key === 'type' || key === 'ext' ? '' : 0 };
		goto(q || anyFilter({ ...f, noHidden: false }) ? searchURL(q, f) : '/', { replace: true, reset: false });
	}
	let results = $state<Node[]>([]);
	let inside = $state<ContentHit[]>([]);
	let loading = $state(true);
	let selected = $state(new Set<string>());

	$effect(() => {
		const query = q, f = filters, key = page.url.search;
		loading = true;
		api.search(query, f)
			.then((r) => {
				if (key !== page.url.search) return;
				results = r.items;
				const named = new Set(r.items.map((n) => n.id));
				inside = r.inside.filter((h) => !named.has(h.node.id));
			})
			.catch((e) => toasts.error(e))
			.finally(() => (loading = false));
	});

	// Folders open; a file is shown where it is, its row pointed out.
	function open(n: Node) {
		if (n.kind === 'dir') goto(`/folder/${n.id}`);
		else goto(`${n.parent_id ? `/folder/${n.parent_id}` : '/'}?show=${n.id}`);
	}
</script>

<svelte:head><title>{q ? t('Search: {q}', { q }) : t('Search results')} · KeptBox</title></svelte:head>

<div class="flex h-14 shrink-0 items-center px-4 md:px-6">
	<h1 class="truncate text-lg font-semibold tracking-tight">{q ? t('Results for “{q}”', { q }) : t('Search results')}</h1>
</div>
{#if chips.length}
	<ul class="-mt-2 flex flex-wrap gap-2 px-4 pb-3 md:px-6" aria-label={t('Search filters')}>
		{#each chips as c (c.key)}
			<li class="flex h-7 items-center gap-1 rounded-full border border-line bg-subtle ps-3 pe-1 text-xs">
				{c.label}
				<button type="button" class="grid size-5 place-items-center rounded-full text-muted hover:bg-hover hover:text-fg" aria-label={t('Remove filter: {name}', { name: c.label })} onclick={() => drop(c.key)}>
					<X size={13} />
				</button>
			</li>
		{/each}
	</ul>
{/if}

{#if !loading && results.length === 0 && inside.length === 0}
	<EmptyState icon={Search} title={t('Nothing found')} body={anyFilter(filters) ? t('Nothing matches this search and its filters. Items in the trash are not searched.') : t('No file or folder has these letters in its name or text. Items in the trash are not searched.')} />
{:else}
	<FileList entries={results} bind:selected selectable={false} onopen={open} fit={inside.length > 0} />
	{#if results.length === 100}
		<p class="px-4 py-3 text-xs text-muted md:px-6">{t('Showing the first 100 results. Type more to narrow them down.')}</p>
	{/if}
	{#if inside.length}
		<section class="mt-4 px-2 md:px-4" aria-label={t('Inside files')}>
			<h2 class="mb-1 px-2 font-semibold">{t('Inside files')}</h2>
			<ul>
				{#each inside as hit (hit.node.id)}
					<li>
						<button type="button" class="flex w-full items-start gap-3 rounded-md px-2 py-2 text-start hover:bg-hover" onclick={() => open(hit.node)}>
							<FileIcon kind={kindOf(hit.node.name)} />
							<span class="min-w-0 flex-1">
								<span class="block truncate font-medium">{hit.node.name}</span>
								<span class="line-clamp-2 text-xs text-muted">{hit.snippet}</span>
							</span>
						</button>
					</li>
				{/each}
			</ul>
		</section>
	{/if}
{/if}
