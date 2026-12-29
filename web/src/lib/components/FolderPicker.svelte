<script lang="ts">
	import { ChevronRight, Folder, FolderPlus, HardDrive, Search, X } from '@lucide/svelte';
	import { onDestroy, onMount } from 'svelte';
	import { api, type Disk, type Node } from '#lib/api.ts';
	import { askRoom, disks, loadDisks } from '#lib/disks.svelte.ts';
	import FileIcon from './FileIcon.svelte';
	import { formatSize } from './FileList.svelte';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { freeName, offered } from '#lib/names.ts';
	import { noFilters } from '#lib/searchFilters.ts';
	import { session } from '#lib/session.svelte.ts';

	// My files and each disk are places side by side, one of them chosen, and the list is of that one alone (the owner,
	// 2026-12-23: disks above and folders below looked as if the folders were on that disk). The path is always there,
	// each part of it a click away, and a folder can be found by its name.
	//
	// skip: folders that cannot be chosen, as what is being moved cannot go into itself.
	// start: where it opens, a disk's folder say; My files otherwise.
	// writing: something is put in the folder chosen (a move, a copy), so a disk only looked at cannot be chosen.
	let { title, action, skip = [], start, writing = true, onpick, onclose }: { title: string; action: string; skip?: string[]; start?: { id: string; name: string }; writing?: boolean; onpick: (folder: string) => void; onclose: () => void } = $props();

	type Step = { id: string; name: string };
	let dialog = $state<HTMLDialogElement>();
	let crumbs = $state<HTMLElement>();
	let trail = $state.raw<Step[]>([]);
	let folders = $state.raw<Node[] | null>(null);
	let error = $state('');
	const here = $derived(trail.at(-1));
	const mine = (): Step => ({ id: session.me!.root_id, name: t('My files') });
	const isDisk = (id: string) => disks.list.some((d) => d.node_id === id);
	const places = $derived(disks.list.filter((d) => !skip.includes(d.node_id)));
	// A disk is a place, not one of the folders.
	const shown = $derived((folders ?? []).filter((f) => !isDisk(f.id)));
	const closed = (d: Disk) => !d.online || (writing && !d.write);
	// No need to leave to make the folder one wants: made here, and opened.
	let naming = $state(false);
	let newName = $state('');

	let typed = $state('');
	let asked = $state(''); // the name looked for, once the typing rests
	let found = $state.raw<Node[] | null>(null);
	let soon: ReturnType<typeof setTimeout> | undefined;
	const ways = new Map<string, Promise<Step[] | null>>();

	const said = (e: unknown) => (e instanceof Error ? e.message : t('Something went wrong'));

	async function make() {
		const name = newName.trim();
		if (!name || !here) return;
		const at = trail;
		try {
			const made = await api.mkdir(here.id, name);
			if (trail === at) naming = false;
			newName = '';
			if (trail === at) go([...at, { id: made.id, name: made.name }]); // not when one has gone elsewhere meanwhile: "Move here" would mean another folder
		} catch (e) {
			error = said(e);
		}
	}

	async function go(next: Step[]) {
		clearTimeout(soon);
		typed = asked = error = '';
		found = null;
		naming = false;
		trail = next;
		folders = null;
		try {
			const all = (await api.children(next.at(-1)!.id)).filter((n) => n.kind === 'dir' && !skip.includes(n.id));
			if (trail === next) folders = all; // not gone elsewhere meanwhile
		} catch (e) {
			if (trail !== next) return;
			error = said(e);
			folders = [];
		}
	}

	function look() {
		clearTimeout(soon);
		const q = typed.trim();
		if (!q) {
			asked = '';
			found = null;
			return;
		}
		soon = setTimeout(async () => {
			asked = q;
			found = null;
			error = '';
			try {
				const r = await api.search(q, { ...noFilters, type: 'folders' });
				if (asked === q) found = r.items.filter((n) => n.kind === 'dir' && !skip.includes(n.id) && !isDisk(n.id));
			} catch (e) {
				if (asked !== q) return;
				error = said(e);
				found = [];
			}
		}, 250);
	}

	/** The way to a found folder from its place, itself last; null when it cannot be chosen: inside what is being moved,
	 * or on a disk that is closed. */
	function way(n: Node): Promise<Step[] | null> {
		let w = ways.get(n.id);
		if (!w) {
			w = api.path(n.id).then((all) => {
				if (all.some((x) => skip.includes(x.id))) return null;
				const disk = all.findIndex((x) => isDisk(x.id));
				if (disk >= 0 && !places.some((d) => d.node_id === all[disk].id && !closed(d))) return null;
				const top = mine();
				const from = disk >= 0 ? disk : all.findIndex((x) => x.id === top.id);
				return from < 0 ? null : all.slice(from).map((x) => (x.id === top.id ? top : { id: x.id, name: x.name }));
			}, () => null);
			ways.set(n.id, w);
		}
		return w;
	}

	onMount(() => {
		dialog?.showModal();
		if (!disks.loaded) loadDisks();
		askRoom();
		go([start ?? mine()]);
	});
	onDestroy(() => clearTimeout(soon));
	// The end of a long path in sight: the folder one is in.
	$effect(() => {
		void trail;
		if (crumbs) crumbs.scrollLeft = crumbs.scrollWidth;
	});
</script>

{#snippet place(id: string, name: string, note: string | null, off: boolean, disk: boolean)}
	{@const on = trail[0]?.id === id}
	<button
		type="button"
		aria-pressed={on}
		disabled={off}
		class={['flex min-h-12 shrink-0 items-center gap-2.5 rounded-lg px-3 py-1.5 text-start disabled:opacity-50 max-sm:max-w-52 sm:w-full', on ? 'bg-accent-soft' : 'enabled:hover:bg-hover max-sm:bg-subtle']}
		onclick={() => go([{ id, name }])}
	>
		{#if disk}<HardDrive size={18} class={['shrink-0', on ? 'text-accent' : 'text-muted']} />{:else}<Folder size={18} class={['shrink-0', on ? 'text-accent' : 'text-muted']} />{/if}
		<span class="min-w-0">
			<span class="block truncate font-medium">{name}</span>
			{#if note}<span class="block truncate text-xs text-muted">{note}</span>{/if}
		</span>
	</button>
{/snippet}

{#snippet folder(n: Node, where: string | null, open: () => void)}
	<li>
		<button type="button" class="flex min-h-12 w-full items-center gap-3 px-3 py-1.5 text-start hover:bg-hover" onclick={open}>
			<span class="shrink-0"><FileIcon kind="folder" size={26} /></span>
			<span class="me-auto min-w-0">
				<span class="block truncate">{n.name}</span>
				{#if where}<span class="block truncate text-xs text-muted">{where}</span>{/if}
			</span>
			<ChevronRight size={16} class="shrink-0 text-faint rtl:-scale-x-100" />
		</button>
	</li>
{/snippet}

<dialog
	bind:this={dialog}
	aria-label={title}
	class={['m-auto rounded-xl border border-line bg-bg p-0 text-fg shadow-pop backdrop:bg-black/40', places.length ? 'w-[min(52rem,calc(100vw-2rem))]' : 'w-[min(44rem,calc(100vw-2rem))]']}
	oncancel={(e) => (e.preventDefault(), typed ? ((typed = ''), look()) : onclose())}
>
	<div class="flex flex-col gap-3 p-5">
		<div class="flex items-center gap-3">
			<h2 class="me-auto truncate text-base font-semibold">{title}</h2>
			<button type="button" class="grid size-8 shrink-0 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Close')} onclick={onclose}><X size={18} /></button>
		</div>
		<label class="relative flex h-10 items-center">
			<Search size={17} class="pointer-events-none absolute start-3 text-faint" />
			<input type="search" bind:value={typed} oninput={look} placeholder={t('Find a folder')} aria-label={t('Find a folder')} class="h-full w-full rounded-lg border border-line-strong bg-subtle ps-10 pe-2 focus:border-accent focus:bg-bg focus:outline-none" />
		</label>
		<div class="flex min-h-0 gap-4 max-sm:flex-col max-sm:gap-3">
			{#if places.length}
				<div role="group" aria-label={t('Disks')} class="flex shrink-0 gap-1 max-sm:gap-2 max-sm:overflow-x-auto sm:max-h-[min(33rem,58vh)] sm:w-52 sm:flex-col sm:overflow-y-auto">
					{@render place(session.me!.root_id, t('My files'), disks.room === undefined ? null : t('{size} free', { size: formatSize(disks.room) }), false, false)}
					{#each places as d (d.node_id)}
						{@render place(d.node_id, d.name, !d.online ? t('Not connected') : !d.write ? t('Only looking') : t('{size} free', { size: formatSize(d.free) }), closed(d), true)}
					{/each}
				</div>
			{/if}
			<div class="flex min-w-0 flex-1 flex-col gap-2">
				{#if !asked}
					<div class="flex h-9 items-center gap-1">
						<nav bind:this={crumbs} aria-label={t('Breadcrumb')} class="me-auto flex min-w-0 items-center overflow-x-auto whitespace-nowrap [scrollbar-width:none]">
							{#each trail as step, i (step.id)}
								{#if i < trail.length - 1}
									<button type="button" class="rounded-md px-1.5 py-1 text-muted hover:bg-hover hover:text-fg" onclick={() => go(trail.slice(0, i + 1))}>{step.name}</button>
									<ChevronRight size={14} class="shrink-0 text-faint rtl:-scale-x-100" />
								{:else}
									<span class="px-1.5 py-1 font-semibold" aria-current="page">{step.name}</span>
								{/if}
							{/each}
						</nav>
						<button type="button" class="grid size-8 shrink-0 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('New folder')} title={t('New folder')} onclick={() => ((naming = !naming), (newName = freeName(t('New folder'), (folders ?? []).map((f) => f.name))))}><FolderPlus size={18} /></button>
					</div>
					{#if naming}
						<form class="flex gap-2" onsubmit={(e) => (e.preventDefault(), make())}>
							<!-- svelte-ignore a11y_autofocus -->
							<input class="h-10 min-w-0 flex-1 rounded-md border border-line bg-bg px-3" aria-label={t('Folder name')} placeholder={t('Folder name')} bind:value={newName} autofocus use:offered />
							<button type="submit" class="h-10 rounded-md border border-line px-3 hover:bg-hover">{t('Create')}</button>
						</form>
					{/if}
				{/if}
				<ul class="h-[min(30rem,52vh)] overflow-y-auto rounded-lg border border-line" aria-label={t('Folders')} aria-busy={asked ? !found : !folders}>
					{#if asked}
						{#each found ?? [] as n (n.id)}
							{#await way(n) then to}
								{#if to}{@render folder(n, to.slice(0, -1).map((x) => x.name).join(' › '), () => go(to))}{/if}
							{/await}
						{/each}
						{#if found?.length === 0 && !error}<li class="p-6 text-center text-muted">{t('No folder of that name')}</li>{/if}
					{:else}
						{#each shown as f (f.id)}
							{@render folder(f, null, () => go([...trail, { id: f.id, name: f.name }]))}
						{/each}
						{#if folders && shown.length === 0 && !error}<li class="p-6 text-center text-muted">{t('No folders here')}</li>{/if}
					{/if}
				</ul>
			</div>
		</div>
		{#if error}<p class="text-danger" role="alert">{error}</p>{/if}
		<div class="flex justify-end">
			<button type="button" disabled={!here || !!asked} class="h-10 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-50" onclick={() => here && onpick(here.id)}>{action}</button>
		</div>
	</div>
</dialog>
