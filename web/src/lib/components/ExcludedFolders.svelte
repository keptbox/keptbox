<script lang="ts">
	import { EyeOff, FolderCheck, FolderMinus, FolderPlus, HardDrive, Images, Plus, X } from '@lucide/svelte';
	import { onMount } from 'svelte';
	import Loading from './Loading.svelte';
	import Unloaded from './Unloaded.svelte';
	import { api, ApiError, type FolderSuggestion, type Node, type SharedFolder } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import { ticked } from '#lib/tick.ts';
	import FolderPicker from './FolderPicker.svelte';
	import { mediaExclusions } from '#lib/mediaExclusions.svelte.ts';
	import { disks, loadDisks } from '#lib/disks.svelte.ts';
	import type { Disk } from '#lib/api.ts';
	import { session } from '#lib/session.svelte.ts';

	// The folders one kind's list shows: all but those left out (voice recordings out of Audio), or only those
	// chosen (2026-12-05, the owner: leaving out folder after folder was tiring). The files stay where they are.
	// A folder's name opens it, to see what is in it (2026-12-06).
	let { kind, label, onclose, onchanged }: { kind: string; label: string; onclose: () => void; onchanged: () => void } = $props();

	let dialog = $state<HTMLDialogElement>();
	let folders = $state<Node[] | null>(null);
	let onDisk = $state<Record<string, string>>({}); // folder → the disk's folder it is on
	// Choosing one more: in My files, or inside a disk, the picker opening there (2026-11-24).
	let picking = $state<{ id: string; name: string } | null | false>(false);
	// The folders the list is kept to: with any, only what is in them shows. Null from an older server.
	let kept = $state<Node[] | null>(null);
	let only = $state(false);
	let keptBefore: string[] = []; // back if "Only these" is chosen again
	let choosingKept = $state(false);
	// Folders Photos could be kept to (2026-12-05, the owner: "the album backups should show; the other folders
	// added to Files sometimes hold a program's pictures"): those whose photos say when they were taken. Not
	// those already in, nor those inside one already in.
	let suggested = $state<FolderSuggestion[]>([]);
	const toSuggest = $derived.by(() => {
		const ids = new Set((kept ?? []).map((f) => f.id));
		return suggested.filter((s) => !ids.has(s.node.id) && !s.above.some((id) => ids.has(id)));
	});

	async function saveKept(ids: string[]) {
		try {
			const got = await api.setInclusions(kind, ids);
			kept = got.items;
			onDisk = { ...onDisk, ...(got.disks ?? {}) };
			if (kind === 'media') mediaExclusions.savedKept(kept);
			onchanged();
			return true;
		} catch (e) {
			toasts.error(e);
			return false;
		}
	}

	// All but some, or only some. Back to all forgets the folders kept to on the server at once; chosen again
	// while the dialog is open, they come back. Chosen the first time it begins with the folders that show now
	// (the owner, 2026-12-24): empty, the first folder added made all the others go.
	async function way(toOnly: boolean) {
		only = toOnly;
		if (!toOnly && kept?.length) {
			keptBefore = kept.map((f) => f.id);
			only = !(await saveKept([])); // as it was, when the server could not keep it
		} else if (toOnly && !kept?.length && keptBefore.length) {
			only = await saveKept(keptBefore);
		} else if (toOnly && !kept?.length) {
			const now = await api.shownFolders(kind).catch(() => null); // an older server: begins empty
			if (now?.items.length && only && !kept?.length) await saveKept(now.items.map((f) => f.id));
		}
	}
	const nameOf = (f: Node) => (f.id === session.me?.root_id ? t('Files in no folder') : f.name);
	const diskName = (f: Node) => disks.list.find((d) => d.node_id === f.id || d.node_id === onDisk[f.id])?.name;

	async function put(ids: string[]) {
		const got = await api.setExclusions(kind, ids);
		folders = got.items;
		onDisk = got.disks ?? {};
		if (kind === 'media') mediaExclusions.saved(folders); // the folders' menus say it too (K1704)
		onchanged();
	}
	const save = (ids: string[]) => put(ids).catch((e) => toasts.error(e));

	// For Photos, the folders shared with me too, each shown there or not (K1710), read afresh each time: one
	// whose access was taken away is not among them any more.
	let shared = $state<SharedFolder[]>([]);
	async function showShared(f: SharedFolder, on: boolean) {
		await api.setInPhotos(f.node.id, on);
		f.in_photos = on;
		onchanged();
	}

	// Disks (ADR 0044): each person chooses whether a disk's photos are in their Photos. One's own disk is left
	// out as a folder is; another's shared disk is switched as a folder shared with one is.
	const diskIds = $derived(new Set(disks.list.map((d) => d.node_id)));
	const shows = (d: Disk) => (d.owner ? d.photos : !(folders ?? []).some((f) => f.id === d.node_id));
	async function showDisk(d: Disk, on: boolean) {
		if (!d.owner) {
			const ids = (folders ?? []).map((f) => f.id).filter((id) => id !== d.node_id);
			await put(on ? ids : [...ids, d.node_id]);
		} else {
			await api.setInPhotos(d.node_id, on);
			onchanged();
		}
		loadDisks();
	}

	// What is chosen here goes to the server as a whole list. Until the one it has was read nothing can be chosen: one folder left
	// out then took the place of all of them.
	let failed = $state<unknown>(null);
	onMount(() => {
		dialog?.showModal();
		read();
	});
	async function read() {
		if (kind === 'media') loadDisks();
		if (kind === 'media') api.sharedWithMe().then((got) => (shared = got.folders), () => {});
		if (kind === 'media') api.suggestedFolders(kind).then((got) => (suggested = got.items), () => {}); // an older server: none
		try {
			const [got, inc] = await Promise.all([api.exclusions(kind), api.inclusions(kind).catch((e) => {
				if (e instanceof ApiError && e.status === 404) return null; // an older server
				throw e;
			})]);
			failed = null;
			folders = got.items;
			onDisk = { ...(got.disks ?? {}), ...(inc?.disks ?? {}) };
			kept = inc?.items ?? null;
			only = !!kept?.length;
		} catch (e) {
			failed = e;
		}
	}
</script>

<dialog
	bind:this={dialog}
	aria-label={t('Choose folders')}
	class="m-auto w-[min(34rem,calc(100vw-2rem))] rounded-xl border border-line bg-bg p-0 text-fg shadow-pop backdrop:bg-black/40"
	oncancel={(e) => (e.preventDefault(), onclose())}
>
	<div class="flex flex-col gap-3 p-5">
		<div class="flex items-center gap-2">
			<h2 class="me-auto truncate text-base font-semibold">{t('Choose folders')}</h2>
			<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Close')} onclick={onclose}><X size={18} /></button>
		</div>
		{#if failed}
			<Unloaded small why={failed} again={read} />
		{:else if !folders}
			<Loading count={3} inset={false} />
		{:else}
		{#if kept !== null}
			<div class="grid grid-cols-2 gap-1 rounded-md border border-line p-1" role="radiogroup" aria-label={t('Choose folders')}>
				{#each [[false, t('All, except these')], [true, t('Only these')]] as const as [value, name] (name)}
					<button type="button" role="radio" aria-checked={only === value} class={['h-9 rounded text-sm', only === value ? 'bg-accent font-medium text-accent-fg' : 'text-muted hover:bg-hover']} onclick={() => only !== value && way(value)}>{name}</button>
				{/each}
			</div>
		{/if}
		<p class="text-sm text-muted">
			{#if only}
				{kind === 'media' ? t('Photos, the map and On this day show only what is in these folders. The files stay where they are.') : t('{kind} shows only what is in these folders. The files stay where they are.', { kind: label })}
			{:else}
				{kind === 'media' ? t('Their photos and videos stay off Photos, the map and On this day. The files stay where they are.') : t('Left out of {kind} only. The files stay where they are.', { kind: label })}
			{/if}
		</p>
		{#snippet folderRow(f: Node)}
			<li class="flex h-11 items-center gap-3 px-3">
				<FolderMinus size={18} class="shrink-0 text-muted" />
				<a href="/folder/{f.id}" class="me-auto truncate hover:underline" onclick={onclose}>{f.name}</a>
				<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Remove {name}', { name: f.name })} onclick={() => save((folders ?? []).filter((x) => x.id !== f.id).map((x) => x.id))}><X size={16} /></button>
			</li>
		{/snippet}
		{#snippet addRow(label: string, at: { id: string; name: string } | null)}
			<li>
				<button type="button" class="flex h-11 w-full items-center gap-3 px-3 text-start text-accent hover:bg-hover" onclick={() => (picking = at)}><FolderPlus size={18} class="shrink-0" /> {label}</button>
			</li>
		{/snippet}
		{#if only}
			<ul class="divide-y divide-line rounded-md border border-line" aria-label={t('Only these')}>
				{#each kept ?? [] as f (f.id)}
					<li class="flex h-11 items-center gap-3 px-3">
						<FolderCheck size={18} class="shrink-0 text-accent" />
						<span class="min-w-0 me-auto"><a href={f.id === session.me?.root_id ? '/files' : `/folder/${f.id}`} class="block truncate hover:underline" onclick={onclose}>{nameOf(f)}</a>{#if diskName(f)}<span class="block truncate text-xs text-muted">{diskName(f)}</span>{/if}</span>
						<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Remove {name}', { name: nameOf(f) })} onclick={() => saveKept((kept ?? []).filter((x) => x.id !== f.id).map((x) => x.id))}><X size={16} /></button>
					</li>
				{/each}
				<li>
					<button type="button" class="flex h-11 w-full items-center gap-3 px-3 text-start text-accent hover:bg-hover" onclick={() => (choosingKept = true)}><FolderPlus size={18} class="shrink-0" /> {t('Add a folder')}</button>
				</li>
			</ul>
			{#if toSuggest.length}
				<div class="mt-2 flex items-center gap-2">
					<h3 class="me-auto text-sm font-semibold">{t('Suggested')}</h3>
					{#if toSuggest.length > 1}
						<button type="button" class="h-8 rounded-md px-2 text-sm text-accent hover:bg-hover" onclick={() => saveKept([...(kept ?? []).map((x) => x.id), ...toSuggest.map((s) => s.node.id)])}>{t('Add all')}</button>
					{/if}
				</div>
				<p class="-mt-2 text-sm text-muted">{t('Folders whose photos and videos say when they were taken. A program\'s pictures do not, so their folders are not here.')}</p>
				<ul class="divide-y divide-line rounded-md border border-line" aria-label={t('Suggested')}>
					{#each toSuggest as s (s.node.id)}
						<li class="flex min-h-11 items-center gap-3 px-3 py-1.5">
							<Images size={18} class="shrink-0 text-muted" />
							<span class="min-w-0 me-auto">
								<a href="/folder/{s.node.id}" class="block truncate hover:underline" onclick={onclose}>{s.node.name}</a>
								<span class="block truncate text-xs text-muted">{[t('{count} photos and videos', { count: String(s.items) }), s.path.join(' › ')].filter(Boolean).join(' · ')}</span>
							</span>
							<button type="button" class="grid size-8 place-items-center rounded-md text-accent hover:bg-hover" aria-label={t('Add {name}', { name: s.node.name })} onclick={() => saveKept([...(kept ?? []).map((x) => x.id), s.node.id])}><Plus size={18} /></button>
						</li>
					{/each}
				</ul>
			{/if}
			{#if (folders ?? []).some((f) => !diskIds.has(f.id))}
				<h3 class="mt-2 text-sm font-semibold">{t('Left out inside them')}</h3>
				<ul class="divide-y divide-line rounded-md border border-line" aria-label={t('Left out inside them')}>
					{#each (folders ?? []).filter((f) => !diskIds.has(f.id)) as f (f.id)}{@render folderRow(f)}{/each}
				</ul>
			{/if}
		{:else if kind === 'media' && disks.list.length}
			<!-- One card a disk: whether it is on Photos at all, then its folders left out, then one more of it
			     (2026-11-24, the owner: a whole disk only was not enough). KeptBox's own first. -->
			<section class="rounded-md border border-line" aria-label={t('KeptBox')}>
				<div class="flex min-h-12 items-center gap-3 border-b border-line px-3 py-1.5">
					<HardDrive size={18} class="shrink-0" />
					<span class="min-w-0 flex-1"><span class="block truncate font-medium">{t('KeptBox')}</span><span class="block truncate text-xs text-muted">{t('Where KeptBox keeps your files')}</span></span>
				</div>
				<ul class="divide-y divide-line">
					{#each (folders ?? []).filter((f) => !onDisk[f.id] && !diskIds.has(f.id)) as f (f.id)}{@render folderRow(f)}{/each}
					{@render addRow(t('Exclude a folder'), null)}
				</ul>
			</section>
			{#each disks.list as d (d.node_id)}
				<section class="rounded-md border border-line" aria-label={d.name}>
					<label class="flex min-h-12 items-center gap-3 border-b border-line px-3 py-1.5">
						<HardDrive size={18} class="shrink-0" />
						<span class="min-w-0 flex-1">
							<span class="block truncate font-medium">{d.name}</span>
							{#if !d.online || d.owner}<span class="block truncate text-xs text-muted">{[!d.online ? t('Not connected') : '', d.owner ? t('From {name}', { name: d.owner }) : ''].filter(Boolean).join(' · ')}</span>{/if}
						</span>
						<input type="checkbox" class="size-5 shrink-0 accent-accent" aria-label={t('Show {name} in Photos', { name: d.name })} checked={shows(d)} onchange={(e) => ticked(e, (on) => showDisk(d, on))} />
					</label>
					{#if shows(d)}
						<ul class="divide-y divide-line">
							{#each (folders ?? []).filter((f) => onDisk[f.id] === d.node_id && f.id !== d.node_id) as f (f.id)}{@render folderRow(f)}{/each}
							{@render addRow(t('Exclude a folder on this disk'), { id: d.node_id, name: d.name })}
						</ul>
					{:else}
						<p class="flex items-center gap-3 px-3 py-3 text-sm text-muted"><EyeOff size={18} class="shrink-0" /> {t('None of this disk\'s photos and videos are on Photos.')}</p>
					{/if}
				</section>
			{/each}
		{:else}
			<ul class="rounded-md border border-line" aria-label={t('Excluded folders')}>
				{#each (folders ?? []).filter((f) => kind !== 'media' || !diskIds.has(f.id)) as f (f.id)}{@render folderRow(f)}{/each}
				{#if folders?.length === 0}
					<li class="p-4 text-center text-muted">{t('Nothing excluded')}</li>
				{/if}
			</ul>
			<div class="flex justify-end">
				<button type="button" class="flex h-10 items-center gap-2 rounded-md border border-line px-4 hover:bg-hover" onclick={() => (picking = null)}><FolderPlus size={16} /> {t('Add a folder')}</button>
			</div>
		{/if}
		{#if shared.length}
			<h3 class="mt-2 text-sm font-semibold">{t('Shared with me')}</h3>
			<p class="-mt-2 text-sm text-muted">{t('Their photos and videos are on Photos only when switched on.')}</p>
			<ul class="divide-y divide-line rounded-md border border-line" aria-label={t('Shared with me')}>
				{#each shared as f (f.node.id)}
					<li>
						<label class="flex min-h-11 items-center gap-3 px-3 py-1.5">
							<span class="min-w-0 flex-1">
								<a href="/folder/{f.node.id}" class="block truncate hover:underline" onclick={onclose}>{f.node.name}</a>
								<span class="block truncate text-xs text-muted">{t('Shared by {name}', { name: f.shared_by })}</span>
							</span>
							<input type="checkbox" class="size-5 shrink-0 accent-accent" aria-label={t('Show {name} in Photos', { name: f.node.name })} checked={f.in_photos} onchange={(e) => ticked(e, (on) => showShared(f, on))} />
						</label>
					</li>
				{/each}
			</ul>
		{/if}
		{/if}
	</div>
</dialog>

{#if choosingKept}
	<FolderPicker
		title={t('Choose a folder')}
		action={t('Show this folder')}
		writing={false}
		onclose={() => (choosingKept = false)}
		onpick={(id) => {
			choosingKept = false;
			if (!(kept ?? []).some((x) => x.id === id)) saveKept([...(kept ?? []).map((x) => x.id), id]);
		}}
	/>
{/if}

{#if picking !== false}
	<FolderPicker
		title={t('Exclude a folder')}
		action={t('Exclude this folder')}
		start={picking ?? undefined}
		writing={false}
		onclose={() => (picking = false)}
		onpick={(id) => {
			picking = false;
			if (!(folders ?? []).some((x) => x.id === id)) save([...(folders ?? []).map((x) => x.id), id]);
		}}
	/>
{/if}
