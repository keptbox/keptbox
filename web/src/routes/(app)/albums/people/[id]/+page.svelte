<script lang="ts">
	// One person's photos (K1711, ADR 0039), as Photos shows them: by day, with the rail. Their name, the
	// same person found twice put together, hiding them, and a photo that is not them taken out.
	import { ChevronLeft, Combine, Download, EllipsisVertical, Eye, EyeOff, FolderOpen, ImagePlus, Pencil, Trash2, UserX, X } from '@lucide/svelte';
	import { onDestroy, untrack } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { staying } from '#lib/leaving.svelte.ts';
	import { api, type Node, type Person } from '#lib/api.ts';
	import { allTaken } from '#lib/pages.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import Loading from '#lib/components/Loading.svelte';
	import Unloaded from '#lib/components/Unloaded.svelte';
	import { toasts } from '#lib/toast.svelte.ts';
	import { confirm, either, prompt } from '#lib/components/Dialog.svelte';
	import AddToAlbum from '#lib/components/AddToAlbum.svelte';
	import PhotoLevels from '#lib/components/PhotoLevels.svelte';
	import PhotoSize, { ctrlWheel } from '#lib/components/PhotoSize.svelte';
	import { fileView, PHOTO_SIZES } from '#lib/view.svelte.ts';
	import Menu, { type MenuItem } from '#lib/components/Menu.svelte';
	import MediaTabs from '#lib/components/MediaTabs.svelte';
	import PhotoTimeline from '#lib/components/PhotoTimeline.svelte';
	import SelectionBar from '#lib/components/SelectionBar.svelte';
	import Viewer from '#lib/components/Viewer.svelte';
	import PhotoBar from '#lib/components/PhotoBar.svelte';
	import { photoMenu } from '#lib/photoActions.svelte.ts';

	const id = $derived(page.params.id!);
	let person = $state<Person | null>(null);
	let others = $state<Person[]>([]);
	let items = $state<Node[] | null>(null);
	let failed = $state<unknown>(null); // why there is no list to show
	let selected = $state(new Set<string>());
	let viewerId = $state<string | null>(null);
	let menu = $state<{ x: number; y: number; items: MenuItem[] } | null>(null);
	let merging = $state(false);
	let dialog = $state<HTMLDialogElement>();

	const when = (n: Node) => n.taken_at || n.mtime;
	const title = $derived(person?.name || t('Add a name'));

	let loads = 0;
	onDestroy(() => loads++); // left: an answer that comes now sends nobody anywhere
	async function load() {
		const mine = ++loads, of = id;
		try {
			// The first ones at once (ADR 0052).
			const photos = allTaken([of], api.personPhotos, items ? undefined : (some) => mine === loads && (items = some), () => mine === loads);
			photos.catch(() => {}); // said below, unless the person is gone
			const all = (await api.people(true)).items;
			if (mine !== loads) return;
			person = all.find((p) => p.id === id) ?? null;
			if (!person) return goto('/albums/people'); // merged into another, or gone
			others = all.filter((p) => p.id !== id && !p.hidden);
			const list = await photos;
			if (!list || mine !== loads) return;
			items = list;
			failed = null;
			selected = new Set([...selected].filter((x) => items!.some((n) => n.id === x)));
		} catch (e) {
			if (mine !== loads) return;
			if (items) toasts.error(e);
			else failed = e;
		}
	}
	$effect(() => {
		void id;
		untrack(() => {
			items = failed = null;
			load();
		});
	});
	$effect(() => {
		if (merging) dialog?.showModal();
	});

	async function rename() {
		const name = await prompt({ title: person?.name ? t('Rename') : t('Add a name'), label: t('Name'), value: person?.name ?? '', confirm: t('Save') });
		if (name === null || name === undefined) return;
		try {
			await api.updatePerson(id, { name: name.trim() });
			await load();
		} catch (e) {
			toasts.error(e);
		}
	}

	async function hide() {
		try {
			await api.updatePerson(id, { hidden: !person?.hidden });
			if (person?.hidden) await load();
			else goto('/albums/people');
		} catch (e) {
			toasts.error(e);
		}
	}

	async function merge(into: Person) {
		merging = false;
		try {
			await api.mergePerson(id, into.id);
			goto(`/albums/people/${into.id}`);
		} catch (e) {
			toasts.error(e);
		}
	}

	async function takeOut() {
		const out = [...selected];
		const who = person?.name || t('this person');
		if (!(await confirm({ title: t('Not {name}?', { name: who }), body: t('These photos leave this person. The photos stay where they are.'), confirm: t('Take out') }))) return;
		try {
			for (const node of out) await api.removeFromPerson(id, node);
			selected = new Set();
			await load();
		} catch (e) {
			toasts.error(e);
		}
	}

	function more(e: MouseEvent) {
		const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
		menu = {
			x: r.right,
			y: r.bottom + 4,
			items: [
				{ label: t('The same person as…'), icon: Combine, action: () => (merging = true) },
				person?.hidden ? { label: t('Show among people'), icon: Eye, action: hide } : { label: t('Hide this person'), icon: EyeOff, action: hide },
				{ separator: true },
				{ label: t('Delete person'), icon: Trash2, danger: true, action: deletePerson }
			]
		};
	}

	// The person only, their photos staying, or their photos to the trash too (K1727).
	async function deletePerson() {
		const how = await either({
			title: t('Delete {name}?', { name: person?.name || t('this person') }),
			body: t('Their faces are not grouped again.'),
			confirm: t('Only the person; the photos stay'),
			other: t('With their photos, to the trash')
		});
		if (!how) return;
		try {
			const { trashed } = await api.deletePerson(id, how === 'other');
			toasts.success(how === 'other' ? t('{n} photos moved to the trash', { n: trashed }) : t('Deleted'));
			goto('/albums/people');
		} catch (e) {
			toasts.error(e);
		}
	}

	let albumFor = $state<string[] | null>(null);
	const chosen = $derived((items ?? []).filter((n) => selected.has(n.id)));
	function fetchUrl(url: string, name = '') {
		const a = document.createElement('a');
		a.href = url;
		a.download = name;
		a.click();
	}
	const download = (list: Node[]) => (list.length === 1 ? fetchUrl(api.contentUrl(list[0].id, true), list[0].name) : fetchUrl(api.zipUrl(list.map((n) => n.id))));

	// A right click on a photo, or ⋮ on a selection: everything Photos offers, and this page's own (K1725, K1732).
	const done = () => ((selected = new Set()), load());
	function menuFor(list: Node[]): MenuItem[] {
		return photoMenu(list, done, [{ label: t('Not this person'), icon: UserX, action: () => ((selected = new Set(list.map((n) => n.id))), takeOut()) }]);
	}
	function tileMenu(n: Node, x: number, y: number) {
		menu = { x, y, items: menuFor([n]) };
	}
</script>

<svelte:head><title>{title} · KeptBox</title></svelte:head>

<!-- It stays while the photos go by, so that day, month and year are at hand wherever one is (the owner, 2026-12-23). -->
<div class="sticky top-0 z-20 flex h-14 shrink-0 items-center gap-1 bg-bg px-2 md:px-4">
	<a href="/albums/people" class="grid size-9 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('People')}><ChevronLeft size={20} /></a>
	<!-- A click on the name gives one at once (K1721). -->
	<h1 class="min-w-0"><button type="button" class={['max-w-full truncate rounded px-1 text-start text-lg font-semibold tracking-tight hover:bg-hover', !person?.name && 'text-muted']} title={person?.name ? t('Rename') : t('Add a name')} onclick={rename}>{person ? title : ''}</button></h1>
	<button type="button" class="grid size-9 place-items-center rounded-md text-muted hover:bg-hover" aria-label={person?.name ? t('Rename') : t('Add a name')} onclick={rename}><Pencil size={16} /></button>
	<span class="flex-1"></span>
	<PhotoLevels />
	<PhotoSize />
	<button type="button" class="grid size-9 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('More actions')} onclick={more}><EllipsisVertical size={18} /></button>
</div>
<MediaTabs />
<!-- Over the tabs, where Photos has it: under a line of text it covered both (K1725). -->
{#if items}
	{#if selected.size > 0}
		<SelectionBar count={selected.size} total={items.length} onclear={() => (selected = new Set())} onall={() => (selected = new Set(items!.map((n) => n.id)))} onmore={(x, y) => (menu = { x, y, items: menuFor(chosen) })}>
			<PhotoBar {chosen} after={done} />
			<button type="button" class="flex h-10 items-center gap-2 rounded-md px-3 hover:bg-hover max-sm:px-2.5" aria-label={t('Not this person')} onclick={takeOut}><UserX size={16} class="text-muted" /> <span class="max-lg:hidden">{t('Not this person')}</span></button>
		</SelectionBar>
	{/if}
{/if}

{#if failed}
	<Unloaded why={failed} again={load} />
{:else if !items}
	<Loading kind="photos" count={18} />
{:else}
	<p class="px-4 pb-3 text-sm text-muted md:px-6">{t('{n} items', { n: items.length })}</p>
	<div use:ctrlWheel>
		<PhotoTimeline items={staying(items)} bind:selected tile={PHOTO_SIZES[fileView.photoSize]} dateOf={when} onopen={(n) => (viewerId = n.id)} onmenu={tileMenu} />
	</div>
{/if}
{#if albumFor}
	<AddToAlbum items={albumFor} onclose={() => { albumFor = null; selected = new Set(); }} />
{/if}

{#if viewerId && items}
	<Viewer files={items} id={viewerId} reveal onclose={() => (viewerId = null)} onnavigate={(next) => (viewerId = next)} />
{/if}
{#if menu}
	<Menu items={menu.items} x={menu.x} y={menu.y} onclose={() => (menu = null)} />
{/if}
{#if merging}
	<dialog
		bind:this={dialog}
		aria-label={t('The same person as…')}
		class="m-auto w-[min(26rem,calc(100vw-2rem))] rounded-xl border border-line bg-bg p-0 text-fg shadow-pop backdrop:bg-black/40"
		oncancel={(e) => (e.preventDefault(), (merging = false))}
	>
		<div class="flex items-center gap-2 border-b border-line px-4 py-3">
			<h2 class="me-auto font-semibold">{t('The same person as…')}</h2>
			<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Close')} onclick={() => (merging = false)}><X size={18} /></button>
		</div>
		<ul class="max-h-[60dvh] overflow-y-auto p-2">
			{#each others as p (p.id)}
				<li>
					<button type="button" class="flex w-full items-center gap-3 rounded-md px-2 py-2 text-start hover:bg-hover" onclick={() => merge(p)}>
						<img src={api.faceUrl(p.cover_face_id)} alt="" loading="lazy" class="size-10 rounded-full bg-subtle object-cover" />
						<span class={['truncate', !p.name && 'text-muted']}>{p.name || t('Add a name')}</span>
					</button>
				</li>
			{/each}
		</ul>
	</dialog>
{/if}
