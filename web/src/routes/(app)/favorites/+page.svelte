<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import Loading from '#lib/components/Loading.svelte';
	import Unloaded from '#lib/components/Unloaded.svelte';
	import { goto } from '$app/navigation';
	import { FolderOpen, Heart, HeartOff } from '@lucide/svelte';
	import { onDestroy } from 'svelte';
	import { api, type Node } from '#lib/api.ts';
	import { onFilesChanged } from '#lib/events.ts';
	import { isAudio, player } from '#lib/player.svelte.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import { fileView } from '#lib/view.svelte.ts';
	import { categoryOf, sortNodes } from '#lib/sort.ts';
	import { fileKinds } from '#lib/nav.ts';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import FileList from '#lib/components/FileList.svelte';
	import Menu, { type MenuItem } from '#lib/components/Menu.svelte';
	import ViewToggle from '#lib/components/ViewToggle.svelte';
	import Viewer from '#lib/components/Viewer.svelte';

	let items = $state<Node[] | null>(null);
	let failed = $state<unknown>(null); // why there is no list to show
	let selected = $state(new Set<string>());
	let viewerId = $state<string | null>(null);
	let menu = $state<{ x: number; y: number; items: MenuItem[] } | null>(null);
	// As My files (K1724): folders first, then as sorted there, and the same filter of what to show.
	let typeFilter = $state('');
	const shown = $derived(
		sortNodes(
			(items ?? []).filter((e) => !typeFilter || (typeFilter === 'folders' ? e.kind === 'dir' : e.kind === 'file' && categoryOf(e) === typeFilter)),
			fileView.sortKey,
			fileView.sortDescending,
			undefined,
			fileView.firsts
		)
	);
	const files = $derived(shown.filter((n) => n.kind === 'file'));

	async function load() {
		try {
			items = await api.favorites();
			failed = null;
		} catch (e) {
			if (items) toasts.error(e);
			else failed = e;
		}
	}
	load();
	onDestroy(onFilesChanged(load));

	function open(n: Node) {
		if (n.kind === 'dir') goto(`/folder/${n.id}`);
		else if (isAudio(n)) player.play(files, n.id);
		else viewerId = n.id;
	}

	async function remove(n: Node) {
		try {
			await api.setFavorite(n.id, false);
			await load();
		} catch (e) {
			toasts.error(e);
		}
	}

	function showMenu(n: Node, x: number, y: number) {
		const entries: MenuItem[] = [{ label: t('Remove from favorites'), icon: HeartOff, action: () => remove(n) }];
		if (n.parent_id) entries.unshift({ label: t('Show in folder'), icon: FolderOpen, action: () => goto(`/folder/${n.parent_id}?show=${n.id}`) });
		menu = { x, y, items: entries };
	}
</script>

<svelte:head><title>{t('Favorites')} · KeptBox</title></svelte:head>

<div class="flex h-14 shrink-0 items-center gap-2 px-4 md:px-6">
	<h1 class="me-auto text-lg font-semibold tracking-tight">{t('Favorites')}</h1>
	<ViewToggle filter={items && items.length > 0 ? typeSelect : undefined} filtered={!!typeFilter} />
</div>

{#snippet typeSelect()}
	<select aria-label={t('Show')} class="h-9 rounded-md border border-line bg-bg px-1.5 text-muted [@media(pointer:coarse)]:h-11" bind:value={typeFilter} onchange={() => (selected = new Set())}>
		<option value="">{t('All')}</option>
		<option value="folders">{t('Folders')}</option>
		{#each fileKinds as f (f.kind)}<option value={f.kind}>{t(f.label)}</option>{/each}
		<option value="other">{t('Other files')}</option>
	</select>
{/snippet}

{#if failed}
	<Unloaded why={failed} again={load} />
{:else if !items}
	<Loading />
{:else if items.length === 0}
	<EmptyState icon={Heart} title={t('No favorites yet')} body={t('Mark files and folders with a heart to find them here.')} />
{:else}
	<FileList entries={shown} bind:selected view={fileView.mode} columns={fileView.columns} onopen={open} onmenu={showMenu} actions={(n) => [{ label: t('Remove from favorites'), icon: Heart, action: () => remove(n), on: true }]} />
{/if}

{#if menu}
	<Menu {...menu} onclose={() => (menu = null)} />
{/if}

{#if viewerId}
	<Viewer reveal files={files} id={viewerId} onclose={() => { viewerId = null; load(); }} onnavigate={(id) => (viewerId = id)} />
{/if}
