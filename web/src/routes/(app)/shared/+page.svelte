<script lang="ts">
	import { FolderCheck, FolderPlus, Images, Users } from '@lucide/svelte';
	import { api, type SharedFolder, type SharedItem } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import Loading from '#lib/components/Loading.svelte';
	import Unloaded from '#lib/components/Unloaded.svelte';
	import { toasts } from '#lib/toast.svelte.ts';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import FileIcon, { kindOf } from '#lib/components/FileIcon.svelte';
	import { formatDate, formatSize } from '#lib/components/FileList.svelte';
	import PeopleFilter from '#lib/components/PeopleFilter.svelte';
	import RightsLine from '#lib/components/RightsLine.svelte';
	import ListSearch, { matches } from '#lib/components/ListSearch.svelte';

	let items = $state<SharedItem[]>([]);
	let folders = $state<SharedFolder[]>([]);
	let loading = $state(true);
	let failed = $state<unknown>(null); // why there is no list to show

	const load = () =>
		api
			.sharedWithMe()
			.then(
				(list) => {
					items = list.items;
					folders = list.folders;
					failed = null;
				},
				(e) => (failed = e)
			)
			.finally(() => (loading = false));
	load();

	// In my Photos too, or not: shared, and yet apart unless wanted there (K718).
	async function photos(f: SharedFolder) {
		try {
			await api.setInPhotos(f.node.id, !f.in_photos);
			f.in_photos = !f.in_photos;
		} catch (e) {
			toasts.error(e);
		}
	}

	// By person, as what I share is (K904): people along the top filtering one flat list (D5, K1016).
	const peopleList = $derived([...new Set([...folders.map((f) => f.shared_by), ...items.map((i) => i.shared_by)])].sort((a, b) => a.localeCompare(b)).map((p) => ({ key: p, name: p })));
	let chosenPerson = $state<string | null>(null);
	let query = $state('');
	// By name or by whom (K1131).
	const shownFolders = $derived(folders.filter((f) => (!chosenPerson || f.shared_by === chosenPerson) && matches(query, f.node.name, f.shared_by)));
	const shownItems = $derived(items.filter((i) => (!chosenPerson || i.shared_by === chosenPerson) && matches(query, i.name, i.shared_by)));

	// Among my own files too, or not: my choice alone (K603).
	async function keep(f: SharedFolder) {
		try {
			await api.setInMyFiles(f.node.id, !f.in_my_files);
			f.in_my_files = !f.in_my_files;
		} catch (e) {
			toasts.error(e);
		}
	}
</script>

<svelte:head><title>{t('Shared with me')} · KeptBox</title></svelte:head>

<div class="flex h-14 shrink-0 items-center gap-3 px-4 md:px-6">
	<h1 class="me-auto text-lg font-semibold tracking-tight">{t('Shared with me')}</h1>
</div>
<!-- The search in a row of its own, in sight (K1741): at the top right it was missed. -->
<div class="px-4 pb-3 md:px-6">{#if items.length + folders.length > 0}<ListSearch bind:value={query} label={t('Search shared with me')} placeholder={t('Search files or people')} wide />{/if}</div>

{#if failed}
	<Unloaded why={failed} again={load} />
{:else if loading && items.length === 0 && folders.length === 0}
	<Loading />
{:else if items.length === 0 && folders.length === 0}
	<EmptyState icon={Users} title={t('Nothing shared yet')} body={t('Files and folders other people on this server share with you show up here.')} />
{:else}
	<PeopleFilter people={peopleList} bind:chosen={chosenPerson} />
	<ul class="border-t border-line px-2 md:px-4" aria-label={t('Shared folders')}>
		{#each shownFolders as f (f.node.id)}
			<li class="flex items-center gap-1">
				<a href="/folder/{f.node.id}" class="flex min-h-12 min-w-0 flex-1 items-center gap-3 rounded-md px-2 py-1.5 hover:bg-hover">
					<FileIcon kind="folder" />
					<span class="min-w-0 flex-1">
						<span class="block truncate font-medium">{f.node.name}</span>
						<RightsLine person={chosenPerson ? undefined : f.shared_by} add={f.can_add} change={f.can_change} del={f.can_delete} />
					</span>
				</a>
				<button type="button" class="grid size-10 shrink-0 place-items-center rounded-md hover:bg-hover {f.in_my_files ? 'text-accent' : 'text-muted'}" aria-pressed={f.in_my_files} aria-label={f.in_my_files ? t('Remove from My files') : t('Add to My files')} title={f.in_my_files ? t('Remove from My files') : t('Add to My files')} onclick={() => keep(f)}>
					{#if f.in_my_files}<FolderCheck size={18} />{:else}<FolderPlus size={18} />{/if}
				</button>
				<button type="button" class="grid size-10 shrink-0 place-items-center rounded-md hover:bg-hover {f.in_photos ? 'text-accent' : 'text-muted'}" aria-pressed={f.in_photos} aria-label={t('Show in Photos')} title={t('Show in Photos')} onclick={() => photos(f)}>
					<Images size={18} />
				</button>
			</li>
		{/each}
		{#each shownItems as item (item.url)}
			<li>
				<a href={item.url} class="flex min-h-12 items-center gap-3 rounded-md px-2 py-1.5 hover:bg-hover">
					<FileIcon kind={kindOf(item.name, item.kind === 'dir')} />
					<span class="min-w-0 flex-1">
						<span class="block truncate font-medium">{item.name}</span>
						<RightsLine person={chosenPerson ? undefined : item.shared_by} />
					</span>
					{#if item.kind === 'file'}<span class="text-muted tabular-nums max-sm:hidden">{formatSize(item.size)}</span>{/if}
					<span class="w-24 text-end text-xs text-muted tabular-nums">{formatDate(item.shared_at)}</span>
				</a>
			</li>
		{/each}
		{#if query && shownFolders.length + shownItems.length === 0}
			<li class="px-2 py-8 text-center text-muted">{t('Nothing found')}</li>
		{/if}
	</ul>
{/if}
