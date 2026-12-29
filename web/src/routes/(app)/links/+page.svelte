<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import Loading from '#lib/components/Loading.svelte';
	import Unloaded from '#lib/components/Unloaded.svelte';
	import { copyText } from '#lib/clipboard.ts';
	import { Check, Copy, FolderOpen, Images, Inbox, KeyRound, Link2, Pencil, Trash2, Users } from '@lucide/svelte';
	import ShareDialog from '#lib/components/ShareDialog.svelte';
	import AlbumCover from '#lib/components/AlbumCover.svelte';
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { api, linkUrl, type Album, type AlbumMember, type Member, type Node, type ShareLink } from '#lib/api.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import FileIcon, { kindOf } from '#lib/components/FileIcon.svelte';
	import Thumbnail from '#lib/components/Thumbnail.svelte';
	import PeopleFilter from '#lib/components/PeopleFilter.svelte';
	import ListSearch, { matches } from '#lib/components/ListSearch.svelte';
	import ListLook from '#lib/components/ListLook.svelte';
	import { fileView } from '#lib/view.svelte.ts';
	import RightsLine from '#lib/components/RightsLine.svelte';
	import { ownerSource } from '#lib/api.ts';
	import { formatDate } from '#lib/components/FileList.svelte';
	import { linkOpens } from '#lib/linkOpens.ts';
	import { confirm } from '#lib/components/Dialog.svelte';

	type Item = ShareLink & { node: Node | null };
	// Big pictures as in a folder's large list, when that is the choice (K1138).
	const big = $derived(fileView.mode !== 'list');

	let items = $state<Item[]>([]);
	let loading = $state(true);
	let failed = $state<unknown>(null); // why there is no list to show
	let copied = $state<string | null>(null);
	let changing = $state<Node | null>(null); // its links open to change: name, what they allow, password, days (K602)
	// Two tabs (K715): links anyone with them can use, and what is shared with people on this server.
	let tab = $state<'links' | 'people'>(page.url.searchParams.get('tab') === 'people' ? 'people' : 'links');
	let folders = $state<{ node: Node; members: Member[] }[]>([]);
	// My albums others see, with whom and what each may do (the owner, 2026-12-12).
	let albums = $state<{ album: Album; members: AlbumMember[] }[]>([]);
	const links = $derived(items.filter((l) => !l.recipient));
	const forPeople = $derived(items.filter((l) => l.recipient));

	async function load() {
		try {
			const [all, mine] = await Promise.all([api.allLinks(), api.sharedByMe()]);
			items = all;
			folders = mine.folders;
			albums = mine.albums ?? [];
			failed = null;
		} catch (e) {
			if (items.length + folders.length + albums.length) toasts.error(e);
			else failed = e;
		} finally {
			loading = false;
		}
	}
	onMount(load);

	// By person (K812), as the owner's D5 (K1016): people along the top, one flat list of what each has.
	type Thing = { person: string; name: string; node: Node | null; album?: Album; rights: { download?: boolean; add?: boolean; change?: boolean; del?: boolean; password?: boolean; ends?: number | null } };
	const things = $derived.by(() => {
		const out: Thing[] = [];
		for (const f of folders) for (const m of f.members) out.push({ person: m.username, name: m.display_name || m.username, node: f.node, rights: { add: m.can_add, change: m.can_change, del: m.can_delete } });
		for (const a of albums) for (const m of a.members) out.push({ person: m.username, name: m.display_name || m.username, node: null, album: a.album, rights: { add: m.can_add } });
		for (const l of forPeople) out.push({ person: l.recipient ?? '', name: l.recipient ?? '', node: l.node, rights: { download: l.allow_download, password: l.has_password, ends: l.expires_at } });
		return out;
	});
	const peopleList = $derived([...new Map(things.map((x) => [x.person, x.name])).entries()].map(([key, name]) => ({ key, name })).sort((a, b) => a.name.localeCompare(b.name)));
	let chosenPerson = $state<string | null>(null);
	let query = $state('');
	// By name, the link's or what it shows, or by whom (K1131).
	const shownThings = $derived(things.filter((x) => (!chosenPerson || x.person === chosenPerson) && matches(query, x.node?.name ?? x.album?.name, x.name, x.person)));
	const shownLinks = $derived(links.filter((l) => matches(query, l.name, l.node?.name)));

	// Its key is not here, nor anywhere on the server: the whole link comes from the vault.
	const sealed = (l: Item) => !!l.node?.name.endsWith('.kbv');

	async function copy(l: Item) {
		if (await copyText(linkUrl(l))) {
			toasts.success(t('Copied'));
			copied = l.id;
			setTimeout(() => copied === l.id && (copied = null), 2000);
		} else {
			toasts.show(linkUrl(l));
		}
	}

	async function revoke(l: Item) {
		const ok = await confirm({
			title: t('Turn off this link?'),
			body: t('People who have it will no longer be able to open it. This cannot be undone; you can make a new link later.'),
			confirm: t('Turn off'),
			danger: true
		});
		if (!ok) return;
		try {
			await api.revokeLink(l.id);
			items = items.filter((x) => x.id !== l.id);
		} catch (e) {
			toasts.error(e);
		}
	}

	function where(l: Item) {
		if (!l.node) return '#';
		return l.node.kind === 'dir' ? `/folder/${l.node.id}` : l.node.parent_id ? `/folder/${l.node.parent_id}` : '/';
	}
</script>

<svelte:head><title>{t('Shared links')} · KeptBox</title></svelte:head>

<div class="flex h-14 shrink-0 items-center gap-3 px-4 md:px-6">
	<h1 class="me-auto text-lg font-semibold tracking-tight">{t('Shared links')}</h1>
	<ListLook />
</div>
<!-- The search in a row of its own, in sight (K1741): at the top right it was missed. -->
<div class="px-4 pb-3 md:px-6">{#if items.length + folders.length > 0}<ListSearch bind:value={query} label={t('Search shared links')} placeholder={t('Search links or files')} wide />{/if}</div>

<div class="flex gap-1 border-b border-line px-4 md:px-6" role="tablist" aria-label={t('Shared links')}>
	{#each [['links', t('Links'), links.length], ['people', t('People'), folders.length + forPeople.length + albums.length]] as const as [id, label, n] (id)}
		<button type="button" role="tab" aria-selected={tab === id} class={['-mb-px h-10 border-b-2 px-3 font-medium', tab === id ? 'border-accent text-fg' : 'border-transparent text-muted hover:text-fg']} onclick={() => (tab = id)}>
			{label} <span class={['text-xs text-muted tabular-nums', (loading || failed) && 'invisible']}>{n}</span>
		</button>
	{/each}
</div>

{#if failed}
	<Unloaded why={failed} again={load} />
{:else if tab === 'people'}
	{#if loading}
		<Loading />
	{:else if folders.length === 0 && forPeople.length === 0 && albums.length === 0}
		<EmptyState icon={Users} title={t('Nothing shared with people')} body={t('A folder\'s Share link… dialog shares it with people on this server, with what each may do.')} />
	{:else}
		<PeopleFilter people={peopleList} bind:chosen={chosenPerson} />
		<ul aria-label={t('Shared with people')} class="border-t border-line px-2 md:px-4">
			{#each shownThings as thing, i (i)}
				<li class="flex items-center gap-3 px-2 py-2">
					<span class={['relative grid shrink-0 place-items-center overflow-hidden rounded-file-picture', big ? 'size-16 bg-subtle' : 'size-10']}>
						{#if thing.album}
							<AlbumCover album={thing.album} size={256}>
								{#snippet empty()}<Images size={big ? 30 : 20} />{/snippet}
							</AlbumCover>
						{:else}
							<FileIcon kind={thing.node ? kindOf(thing.node.name, thing.node.kind === 'dir') : 'other'} size={big ? 30 : 20} />
							{#if thing.node && thing.node.kind === 'file'}<Thumbnail entry={thing.node} source={ownerSource} class="absolute inset-0 size-full object-cover" />{/if}
						{/if}
					</span>
					<div class="min-w-0 flex-1">
						{#if thing.album}
							<a href={thing.album.kind === 'music' ? `/type/audio?part=albums&own=${thing.album.id}` : `/albums/${thing.album.id}`} class="flex max-w-full items-center gap-1.5 truncate font-medium hover:underline" data-shared-album><Images size={14} class="shrink-0 text-muted" /><span class="truncate">{thing.album.name}</span></a>
						{:else if thing.node}
							{@const node = thing.node}
							<button type="button" class="block max-w-full truncate text-left font-medium hover:underline" onclick={() => (changing = node)}>{node.name}</button>
						{:else}
							<span class="text-muted">{t('In the trash')}</span>
						{/if}
						<RightsLine person={chosenPerson ? undefined : thing.name} {...thing.rights} />
					</div>
				</li>
			{/each}
			{#if query && shownThings.length === 0}<li class="px-2 py-8 text-center text-muted">{t('Nothing found')}</li>{/if}
		</ul>
	{/if}
{:else if loading && links.length === 0}
	<Loading />
{:else if links.length === 0}
	<EmptyState
		icon={Link2}
		title={t('No shared links')}
		body={t('Right-click a file or folder and choose “Share link…”.')}
	/>
{:else}
	<ul class="divide-y divide-line border-b border-line">
		{#if query && shownLinks.length === 0}<li class="px-4 py-8 text-center text-muted">{t('Nothing found')}</li>{/if}
		{#each shownLinks as l (l.id)}
			<li class="flex items-center gap-3 px-4 py-3 md:px-6">
				<!-- A picture of what it shows, as in the lists (K812). -->
				<span class={['relative grid shrink-0 place-items-center overflow-hidden rounded-file-picture bg-subtle', big ? 'size-16' : 'size-10']} data-link-picture>
					{#if l.node}
						<FileIcon kind={(l.items?.length ?? 0) > 1 ? 'other' : kindOf(l.node.name, l.node.kind === 'dir')} size={big ? 30 : 20} />
						{#if l.node.kind === 'file' && !sealed(l) && (l.items?.length ?? 0) < 2}<Thumbnail entry={l.node} source={ownerSource} class="absolute inset-0 size-full object-cover" />{/if}
					{:else}
						<FileIcon kind="other" />
					{/if}
				</span>
				<div class="min-w-0 flex-1">
					{#if !sealed(l) && l.node}
						{@const node = l.node}
						<!-- The name opens the link's editor, with the pencil beside it (K725); where it lies is below. -->
						<span class="flex min-w-0 items-center gap-1">
							<button type="button" class="min-w-0 truncate text-left font-medium hover:underline" onclick={() => (changing = node)}>{#if l.name}{l.name} · {/if}{node.name}</button>
							<button type="button" class="grid size-7 shrink-0 place-items-center rounded-md text-muted hover:bg-hover hover:text-fg" aria-label={t('Change this link')} title={t('Change this link')} onclick={() => (changing = node)}>
								<Pencil size={14} />
							</button>
						</span>
					{:else}
						<a href={sealed(l) ? '/vault' : where(l)} class="block truncate font-medium hover:underline">{#if l.name}{l.name} · {/if}{sealed(l) ? t('A file in the vault') : t('In the trash')}</a>
					{/if}
					<!-- What it allows as icons, a password and an end in words (K1016). -->
					<p class="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-xs text-muted">
						<RightsLine download={l.allow_download} add={l.allow_upload} password={l.has_password} ends={l.expires_at} />
						{#if l.allow_download}
							<span>{l.max_downloads ? t('{used} of {max} downloads used', { used: l.download_count, max: l.max_downloads }) : t('{n} downloads', { n: l.download_count })}</span>
						{/if}
						{#if !l.recipient}<span>{linkOpens(l)}</span>{/if}
						{#if !sealed(l) && l.node}
							<a href={where(l)} class="flex items-center gap-1 hover:text-fg hover:underline"><FolderOpen size={12} /> {t('Show in folder')}</a>
						{/if}
					</p>
				</div>
				{#if !sealed(l)}
				<button type="button" class="flex h-9 items-center gap-1.5 rounded-md border border-line px-3 hover:bg-hover" onclick={() => copy(l)}>
					{#if copied === l.id}<Check size={15} /> {t('Copied')}{:else}<Copy size={15} /> {t('Copy')}{/if}
				</button>
				{/if}
				<button
					type="button"
					class="grid size-9 place-items-center rounded-md text-muted hover:bg-hover hover:text-danger"
					aria-label={t('Turn off link to {name}', { name: l.node?.name ?? 'item' })}
					onclick={() => revoke(l)}
				>
					<Trash2 size={16} />
				</button>
			</li>
		{/each}
	</ul>
{/if}

{#if changing}
	<ShareDialog
		node={changing}
		onclose={async () => {
			changing = null;
			await load();
		}}
	/>
{/if}
