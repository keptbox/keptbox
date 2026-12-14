<script lang="ts">
	import { ChevronLeft, ChevronRight, Folder, FolderPlus, HardDrive, X } from '@lucide/svelte';
	import { onMount } from 'svelte';
	import { api, type Disk, type Node } from '#lib/api.ts';
	import { disks, loadDisks } from '#lib/disks.svelte.ts';
	import { formatSize } from './FileList.svelte';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { session } from '#lib/session.svelte.ts';

	// skip: folders that cannot be chosen, as what is being moved cannot go into itself.
	// start: where it opens, a disk's folder say; My files otherwise.
	// writing: something is put in the folder chosen (a move, a copy), so a disk only looked at cannot be chosen.
	let { title, action, skip = [], start, writing = true, onpick, onclose }: { title: string; action: string; skip?: string[]; start?: { id: string; name: string }; writing?: boolean; onpick: (folder: string) => void; onclose: () => void } = $props();

	let dialog = $state<HTMLDialogElement>();
	let trail = $state<{ id: string; name: string }[]>([]);
	let folders = $state<Node[] | null>(null);
	let error = $state('');
	const here = $derived(trail.at(-1));
	// At the top of My files the disks come first, each with a disk's icon, not among the folders by name: a
	// disk is a place of its own, and the one most often looked for when moving (the owner, 2026-12-06).
	const atTop = $derived(trail.length === 1 && trail[0].id === session.me?.root_id);
	const diskIds = $derived(new Set(disks.list.map((d) => d.node_id)));
	const topDisks = $derived(atTop ? disks.list.filter((d) => !skip.includes(d.node_id)) : []);
	const shown = $derived(atTop ? (folders ?? []).filter((f) => !diskIds.has(f.id)) : (folders ?? []));
	const closed = (d: Disk) => !d.online || (writing && !d.write);
	// No need to leave to make the folder one wants: made here, and opened.
	let naming = $state(false);
	let newName = $state('');

	async function make() {
		const name = newName.trim();
		if (!name || !here) return;
		try {
			const made = await api.mkdir(here.id, name);
			naming = false;
			newName = '';
			go([...trail, { id: made.id, name: made.name }]);
		} catch (e) {
			error = e instanceof Error ? e.message : t('Something went wrong');
		}
	}

	async function go(next: { id: string; name: string }[]) {
		trail = next;
		folders = null;
		error = '';
		try {
			folders = (await api.children(next.at(-1)!.id)).filter((n) => n.kind === 'dir' && !skip.includes(n.id));
		} catch (e) {
			error = e instanceof Error ? e.message : t('Something went wrong');
			folders = [];
		}
	}

	onMount(() => {
		dialog?.showModal();
		if (!disks.loaded) loadDisks();
		go([start ?? { id: session.me!.root_id, name: t('My files') }]);
	});
</script>

<dialog
	bind:this={dialog}
	aria-label={title}
	class="m-auto w-[min(44rem,calc(100vw-2rem))] rounded-xl border border-line bg-bg p-0 text-fg shadow-pop backdrop:bg-black/40"
	oncancel={(e) => (e.preventDefault(), onclose())}
>
	<div class="flex flex-col gap-3 p-5">
		<div class="flex items-center gap-2">
			<h2 class="me-auto truncate text-base font-semibold">{title}</h2>
			<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Close')} onclick={onclose}><X size={18} /></button>
		</div>
		<div class="flex h-9 items-center gap-1 text-muted">
			{#if trail.length > 1}
				<button type="button" class="grid size-8 place-items-center rounded-md hover:bg-hover" aria-label={t('Back')} onclick={() => go(trail.slice(0, -1))}><ChevronLeft size={18} /></button>
			{/if}
			<span class="me-auto truncate font-medium text-fg">{here?.name}</span>
			<button type="button" class="grid size-8 place-items-center rounded-md hover:bg-hover" aria-label={t('New folder')} title={t('New folder')} onclick={() => (naming = true)}><FolderPlus size={18} /></button>
		</div>
		{#if naming}
			<form class="flex gap-2" onsubmit={(e) => (e.preventDefault(), make())}>
				<!-- svelte-ignore a11y_autofocus -->
				<input class="h-10 min-w-0 flex-1 rounded-md border border-line bg-bg px-3" aria-label={t('Folder name')} placeholder={t('Folder name')} bind:value={newName} autofocus />
				<button type="submit" class="h-10 rounded-md border border-line px-3 hover:bg-hover">{t('Create')}</button>
			</form>
		{/if}
		<ul class="h-[min(30rem,55vh)] overflow-y-auto rounded-md border border-line" aria-label={t('Folders')}>
			{#if folders}
				{#each topDisks as d (d.node_id)}
					<li class="border-b border-line last:border-b-0">
						<button type="button" class="flex min-h-12 w-full items-center gap-3 px-3 py-1.5 text-start hover:bg-hover disabled:opacity-50 disabled:hover:bg-transparent" disabled={closed(d)} onclick={() => go([...trail, { id: d.node_id, name: d.name }])}>
							<HardDrive size={18} class="shrink-0 text-accent" />
							<span class="me-auto min-w-0">
								<span class="block truncate font-medium">{d.name}</span>
								<span class="block truncate text-xs text-muted">{!d.online ? t('Not connected') : !d.write ? t('Only looking') : t('{size} free', { size: formatSize(d.free) })}</span>
							</span>
							<ChevronRight size={16} class="shrink-0 text-muted" />
						</button>
					</li>
				{/each}
			{/if}
			{#each shown as f (f.id)}
				<li>
					<button type="button" class="flex h-11 w-full items-center gap-3 px-3 text-start hover:bg-hover" onclick={() => go([...trail, { id: f.id, name: f.name }])}>
						<Folder size={18} class="shrink-0 text-muted" />
						<span class="me-auto truncate">{f.name}</span>
						<ChevronRight size={16} class="shrink-0 text-muted" />
					</button>
				</li>
			{/each}
			{#if folders && shown.length === 0 && topDisks.length === 0 && !error}
				<li class="p-4 text-center text-muted">{t('No folders here')}</li>
			{/if}
		</ul>
		{#if error}<p class="text-danger" role="alert">{error}</p>{/if}
		<div class="flex justify-end">
			<button type="button" disabled={!here} class="h-10 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-50" onclick={() => here && onpick(here.id)}>{action}</button>
		</div>
	</div>
</dialog>
