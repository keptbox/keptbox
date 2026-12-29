<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import Loading from '#lib/components/Loading.svelte';
	import Unloaded from '#lib/components/Unloaded.svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { ScanText, Search, X } from '@lucide/svelte';
	import { api, ownerSource, type AdminPhotoText, type ContentHit, type Node } from '#lib/api.ts';
	import { session } from '#lib/session.svelte.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import FileIcon, { kindOf } from '#lib/components/FileIcon.svelte';
	import FileList, { formatSize } from '#lib/components/FileList.svelte';
	import Thumbnail from '#lib/components/Thumbnail.svelte';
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
	let failed = $state<unknown>(null); // why there is no list to show
	let selected = $state(new Set<string>());

	let asked = 0; // only the newest search is looked at: an older answer said "Nothing found" of the one still on its way
	async function look(query = q, f = filters) {
		const mine = ++asked;
		loading = true;
		try {
			const r = await api.search(query, f);
			if (mine !== asked) return;
			results = r.items;
			const named = new Set(r.items.map((n) => n.id));
			inside = r.inside.filter((h) => !named.has(h.node.id));
			failed = null;
		} catch (e) {
			if (mine !== asked) return;
			results = inside = [];
			failed = e;
		} finally {
			if (mine === asked) loading = false;
		}
	}
	$effect(() => void look(q, filters));

	// To whoever runs the server: the words in photos are not read, or not all of them yet. An older server: nothing.
	let words = $state<AdminPhotoText | null>(null);
	$effect(() => {
		if (session.me?.user.is_admin) api.adminPhotoText().then((w) => (words = w), () => {});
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

{#if words && (!words.on || words.read < words.photos)}
	<p class="flex items-center gap-2 px-4 pb-3 text-sm text-muted md:px-6" data-photo-words>
		<ScanText size={16} class="shrink-0" />
		{words.on ? t('Reading the words in photos: {n} of {total}', { n: words.read.toLocaleString(), total: words.photos.toLocaleString() }) : t('Words in photos are not read yet.')}
		<a href="/admin#photos" class="font-medium text-accent hover:underline">{words.on ? t('Open') : t('Turn on')}</a>
	</p>
{/if}

{#if failed}
	<Unloaded why={failed} again={() => look()} />
{:else if loading && results.length === 0 && inside.length === 0}
	<Loading />
{:else if !loading && results.length === 0 && inside.length === 0}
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
							{#if hit.node.mime?.startsWith('image/')}
								<span class="size-14 shrink-0 overflow-hidden rounded-file-picture bg-subtle"><Thumbnail entry={hit.node} source={ownerSource} class="size-full object-cover" /></span>
							{:else}
								<FileIcon kind={kindOf(hit.node.name)} />
							{/if}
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
