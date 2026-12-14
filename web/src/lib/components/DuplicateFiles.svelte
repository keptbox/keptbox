<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import { ChevronDown, Trash2 } from '@lucide/svelte';
	import { onDestroy } from 'svelte';
	import { api, ownerSource, type DuplicateGroup, type Duplicates, type Node } from '#lib/api.ts';
	import { onFilesChanged } from '#lib/events.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import { confirm } from './Dialog.svelte';
	import { formatSize } from './FileList.svelte';
	import FileIcon, { kindOf } from './FileIcon.svelte';
	import Thumbnail from './Thumbnail.svelte';
	import Viewer from './Viewer.svelte';

	let { onchanged }: { onchanged?: () => void } = $props();

	let found = $state<Duplicates | null>(null);
	let keep = $state<Record<string, string>>({}); // a group's content: the copy that stays
	let open = $state<Record<string, boolean>>({}); // groups looked into
	let shownCount = $state(12);
	let busy = $state(false);
	let viewing = $state<{ files: Node[]; id: string } | null>(null);

	const keyOf = (g: DuplicateGroup) => g.copies[0].node.content_hash ?? g.copies[0].node.id;
	const kept = (g: DuplicateGroup) => {
		const id = keep[keyOf(g)];
		return g.copies.some((c) => c.node.id === id) ? id : g.copies[0].node.id;
	};
	const shown = $derived(found ? found.groups.slice(0, shownCount) : []);
	const frees = (g: DuplicateGroup) => g.size * (g.copies.length - 1);

	async function load() {
		try {
			found = await api.duplicates();
		} catch (e) {
			toasts.error(e);
		}
	}
	load();
	onDestroy(onFilesChanged(load));

	// Asked again first: a copy trashed elsewhere since the page was read must not leave none behind.
	async function clean(groups: DuplicateGroup[]) {
		if (busy) return;
		busy = true;
		try {
			const now = await api.duplicates();
			const wanted = new Map(groups.map((g) => [keyOf(g), kept(g)]));
			const asked = now.groups.flatMap((g) => {
				const stays = wanted.get(keyOf(g));
				return stays && g.copies.some((c) => c.node.id === stays) ? [{ keep: stays, remove: g.copies.filter((c) => c.node.id !== stays).map((c) => c.node) }] : [];
			});
			let moved = 0, bytes = 0;
			if (asked.length) {
				// One request; the server compares each with the one kept, byte for byte, before it goes (K1775).
				const r = await api.cleanDuplicates(asked);
				for (const n of asked.flatMap((g) => g.remove)) if (r.trashed.has(n.id)) (moved++, (bytes += n.size));
				const why = r.refused[0]?.message;
				if (r.refused.length) toasts.error(r.refused.length === 1 ? t('1 kept: {why}', { why }) : t('{n} kept: {why}', { n: r.refused.length, why }));
			}
			if (moved) toasts.success(t('{n} moved to the trash. {size} comes back when they leave it.', { n: moved, size: formatSize(bytes) }));
			await load();
			onchanged?.();
		} catch (e) {
			toasts.error(e);
		} finally {
			busy = false;
		}
	}

	async function cleanAll() {
		if (!found) return;
		const ok = await confirm({
			title: t('Move the extra copies to the trash?'),
			body: t('One copy of each stays, the one chosen here. From the trash they can still be restored.'),
			confirm: t('Move to trash')
		});
		if (ok) clean(found.groups);
	}

	// Cut short, a name still ends with its type.
	function parts(name: string): [string, string] {
		const dot = name.lastIndexOf('.');
		return dot <= 0 || name.length - dot > 8 ? [name, ''] : [name.slice(0, dot), name.slice(dot)];
	}
</script>

{#if found}
	<section aria-label={t('Identical files')}>
		<h2 class="mb-2 font-semibold">{t('Identical files')}</h2>
		{#if found.groups.length === 0}
			<p class="text-muted">{t('No two of your files are the same.')}</p>
		{:else}
			<div class="mb-3 flex max-w-2xl flex-wrap items-center gap-x-4 gap-y-2">
				<p class="me-auto text-muted">{found.total_groups === 1 ? t('1 file exists more than once. Keeping one copy frees {size}.', { size: formatSize(found.wasted_bytes) }) : t('{n} files exist more than once. Keeping one copy of each frees {size}.', { n: found.total_groups, size: formatSize(found.wasted_bytes) })}</p>
				<button type="button" disabled={busy} class="flex h-9 items-center gap-2 rounded-md border border-line px-3 text-danger hover:bg-hover disabled:opacity-60 [@media(pointer:coarse)]:h-11" onclick={cleanAll}>
					<Trash2 size={16} /> {busy ? t('Moving…') : t('Clean up all')}
				</button>
			</div>
			<ul class="max-w-2xl space-y-3">
				{#each shown as g (keyOf(g))}
					{@const stays = kept(g)}
					<li class="rounded-lg border border-line" data-duplicates>
						<div class="flex items-center gap-1 pe-1.5">
							<button type="button" class="flex min-h-13 min-w-0 flex-1 items-center gap-3 rounded-lg py-1.5 ps-3 pe-2 text-start hover:bg-hover" aria-expanded={!!open[keyOf(g)]} onclick={() => (open[keyOf(g)] = !open[keyOf(g)])}>
								<span class="relative h-9 shrink-0" style="width: {36 + 8 * (Math.min(g.copies.length, 3) - 1)}px">
									{#each g.copies.slice(0, 3) as c, i (c.node.id)}
										<span class="absolute top-0 grid size-9 place-items-center rounded border border-bg bg-subtle" style="inset-inline-start: {8 * i}px; z-index: {3 - i}">
											<FileIcon kind={kindOf(c.node.name)} />
											<Thumbnail entry={c.node} source={ownerSource} class="absolute inset-0 size-full rounded object-cover" />
										</span>
									{/each}
								</span>
								<span class="min-w-0 flex-1">
									<span class="block truncate">{g.copies[0].node.name}</span>
									<span class="block text-xs text-muted tabular-nums">{t('{n} copies · frees {size}', { n: g.copies.length, size: formatSize(frees(g)) })}</span>
								</span>
								<ChevronDown size={16} class="shrink-0 text-muted transition-transform {open[keyOf(g)] ? 'rotate-180' : ''}" />
							</button>
						</div>
						{#if open[keyOf(g)]}
						<div class="flex items-center gap-3 border-y border-line py-1.5 ps-3 pe-1.5">
							<span class="me-auto text-xs text-muted">{t('Choose the one that stays. A click on a file opens it.')}</span>
							<button type="button" disabled={busy} class="h-9 rounded-md px-3 text-sm text-danger hover:bg-hover disabled:opacity-60 [@media(pointer:coarse)]:h-11" onclick={() => clean([g])}>{g.copies.length === 2 ? t('Trash the other one') : t('Trash the others')}</button>
						</div>
						{#each g.copies as c (c.node.id)}
							{@const [stem, ext] = parts(c.node.name)}
							<div class="flex min-h-13 items-center gap-3 px-3 py-1.5">
								<input
									type="radio"
									class="size-4.5 shrink-0 accent-accent"
									name="keep-{keyOf(g)}"
									checked={c.node.id === stays}
									disabled={busy}
									aria-label={t('Keep {name} in {folder}', { name: c.node.name, folder: c.folder || t('My files') })}
									onchange={() => (keep[keyOf(g)] = c.node.id)}
								/>
								<button type="button" class="flex min-w-0 flex-1 items-center gap-3 rounded-md text-start hover:underline" title={c.node.name} onclick={() => (viewing = { files: g.copies.map((x) => x.node), id: c.node.id })}>
									<span class="relative grid size-9 shrink-0 place-items-center">
										<FileIcon kind={kindOf(c.node.name)} />
										<Thumbnail entry={c.node} source={ownerSource} class="absolute inset-0 size-full rounded bg-subtle object-cover" />
									</span>
									<span class="min-w-0">
										<span class="flex"><span class="truncate">{stem}</span>{#if ext}<span class="shrink-0">{ext}</span>{/if}</span>
										<span class="block truncate text-xs text-muted">{c.folder ? `${t('My files')} / ${c.folder.replaceAll('/', ' / ')}` : t('My files')}</span>
									</span>
								</button>
								{#if c.node.id === stays}<span class="shrink-0 text-xs font-medium text-accent">{t('Stays')}</span>{/if}
							</div>
						{/each}
						{/if}
					</li>
				{/each}
			</ul>
			{#if found.groups.length > shownCount}
				<button type="button" class="mt-3 h-9 rounded-md border border-line px-3 hover:bg-hover" onclick={() => (shownCount += 12)}>{t('Show more ({n} left)', { n: found.groups.length - shownCount })}</button>
			{/if}
			{#if found.total_groups > found.groups.length}<p class="mt-2 text-xs text-muted">{t('Showing the {n} that waste the most.', { n: found.groups.length })}</p>{/if}
		{/if}
	</section>
{/if}

{#if viewing}
	<Viewer files={viewing.files} id={viewing.id} onclose={() => (viewing = null)} onnavigate={(id) => viewing && (viewing.id = id)} />
{/if}
