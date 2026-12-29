<script lang="ts">
	// The people found in one's photos (K1711, ADR 0039): faces in circles with their names; a click shows
	// a person's photos. Those hidden come back with a switch.
	import { Check, ChevronLeft, Eye, EyeOff, Trash2, Users } from '@lucide/svelte';
	import { either, prompt } from '#lib/components/Dialog.svelte';
	import SelectionBar from '#lib/components/SelectionBar.svelte';
	import { api, type Person } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import Loading from '#lib/components/Loading.svelte';
	import Unloaded from '#lib/components/Unloaded.svelte';
	import { toasts } from '#lib/toast.svelte.ts';
	import MediaTabs from '#lib/components/MediaTabs.svelte';

	let people = $state<Person[] | null>(null);
	let failed = $state<unknown>(null); // why there is no list to show
	let scanned = $state({ scanned: 0, total: 0 });
	let off = $state(false); // no faces looked for on this server
	let hidden = $state(false);
	let selected = $state(new Set<string>()); // chosen with the box, or Ctrl and a click (K1727)
	const chosen = $derived((people ?? []).filter((p) => selected.has(p.id)));

	function flip(id: string) {
		const next = new Set(selected);
		if (next.has(id)) next.delete(id);
		else next.add(id);
		selected = next;
	}

	// A click on a name gives one at once (K1721).
	async function name(p: Person) {
		const typed = await prompt({ title: p.name ? t('Rename') : t('Add a name'), label: t('Name'), value: p.name, confirm: t('Save') });
		if (typed == null || typed.trim() === p.name) return;
		try {
			await api.updatePerson(p.id, { name: typed.trim() });
			await load();
		} catch (e) {
			toasts.error(e);
		}
	}

	async function hideChosen() {
		const hide = chosen.some((p) => !p.hidden);
		try {
			for (const p of chosen) await api.updatePerson(p.id, { hidden: hide });
			selected = new Set();
			await load();
		} catch (e) {
			toasts.error(e);
		}
	}

	// The people only, their photos staying, or their photos to the trash too (K1727).
	async function deleteChosen() {
		const how = await either({
			title: chosen.length === 1 ? t('Delete {name}?', { name: chosen[0].name || t('this person') }) : t('Delete {n} people?', { n: chosen.length }),
			body: t('Their faces are not grouped again.'),
			confirm: t('Only the person; the photos stay'),
			other: t('With their photos, to the trash')
		});
		if (!how) return;
		try {
			let trashed = 0;
			for (const p of chosen) trashed += (await api.deletePerson(p.id, how === 'other')).trashed;
			toasts.success(how === 'other' ? t('{n} photos moved to the trash', { n: trashed }) : t('Deleted'));
			selected = new Set();
			await load();
		} catch (e) {
			toasts.error(e);
		}
	}

	let loads = 0; // of two at once the newest: those hidden, or not
	let withHidden = false; // what the list on the page was asked for
	async function load() {
		const mine = ++loads, all = hidden;
		try {
			const got = await api.people(all);
			if (mine !== loads) return;
			withHidden = all;
			failed = null;
			people = got.items;
			off = !got.available;
			scanned = { scanned: got.scanned, total: got.total };
		} catch (e) {
			if (mine !== loads) return;
			if (people && withHidden === all) toasts.error(e);
			else failed = e;
		}
	}
	$effect(() => {
		void hidden;
		load();
	});
</script>

<svelte:head><title>{t('People')} · KeptBox</title></svelte:head>

<div class="flex h-14 shrink-0 items-center gap-1 px-2 md:px-4">
	<a href="/albums" class="grid size-9 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Albums')}><ChevronLeft size={20} /></a>
	<h1 class="min-w-0 flex-1 truncate text-lg font-semibold tracking-tight">{t('People')}</h1>
	<button type="button" class="flex h-9 items-center gap-2 rounded-md px-3 hover:bg-hover max-sm:px-2.5" aria-pressed={hidden} onclick={() => (hidden = !hidden)}>
		{#if hidden}<Eye size={16} class="text-muted" />{:else}<EyeOff size={16} class="text-muted" />{/if}
		<span class="max-sm:hidden">{t('Show hidden people')}</span>
	</button>
</div>
<MediaTabs />

{#if failed}
	<Unloaded why={failed} again={load} />
{:else if !people}
	<Loading kind="faces" count={12} />
{:else if people.length === 0}
	<div class="px-6 py-16 text-center">
		<Users size={30} class="mx-auto text-muted" />
		{#if off}
			<!-- Turned off by the administrator, or no helper here: not "yet" (the owner, 2026-12-09). -->
			<p class="mt-3 font-medium">{t('Faces are not looked for on this server')}</p>
		{:else}
			<p class="mt-3 font-medium">{t('No people yet')}</p>
			<p class="mt-1 text-sm text-muted">{t('Faces are found in your photos in the background, a few at a time.')}</p>
		{/if}
	</div>
{:else}
	{#if scanned.total > scanned.scanned}
		<p class="px-4 pb-3 text-sm text-muted md:px-6">{t('{n} of {total} photos looked at so far', { n: scanned.scanned, total: scanned.total })}</p>
	{/if}
	{#if selected.size > 0}
		<SelectionBar count={selected.size} total={people.length} onclear={() => (selected = new Set())} onall={() => (selected = new Set(people!.map((p) => p.id)))}>
			<button type="button" class="flex h-10 items-center gap-2 rounded-md px-3 hover:bg-hover max-sm:px-2.5" aria-label={chosen.some((p) => !p.hidden) ? t('Hide') : t('Show among people')} onclick={hideChosen}>
				{#if chosen.some((p) => !p.hidden)}<EyeOff size={16} class="text-muted" />{:else}<Eye size={16} class="text-muted" />{/if}
				<span class="max-sm:hidden">{chosen.some((p) => !p.hidden) ? t('Hide') : t('Show among people')}</span>
			</button>
			<button type="button" class="flex h-10 items-center gap-2 rounded-md px-3 text-danger hover:bg-hover max-sm:px-2.5" aria-label={t('Delete')} onclick={deleteChosen}><Trash2 size={16} /> <span class="max-sm:hidden">{t('Delete')}</span></button>
		</SelectionBar>
	{/if}
	<ul class="grid grid-cols-3 gap-x-3 gap-y-5 px-4 pb-24 sm:grid-cols-5 md:px-6 lg:grid-cols-7 xl:grid-cols-9" aria-label={t('People')}>
		{#each people as p (p.id)}
			{@const on = selected.has(p.id)}
			<li class={['group relative text-center', p.hidden && 'opacity-45']} data-person-tile={p.id}>
				<a
					href={`/albums/people/${p.id}`}
					class="block"
					data-person={p.id}
					onclick={(e) => {
						if (selected.size > 0 || e.ctrlKey || e.metaKey) {
							e.preventDefault();
							flip(p.id);
						}
					}}
				>
					<img src={api.faceUrl(p.cover_face_id)} alt="" loading="lazy" class={['mx-auto aspect-square w-full rounded-full bg-subtle object-cover transition-transform', on ? 'scale-90 ring-4 ring-accent' : 'group-hover:scale-[1.03]']} />
				</a>
				<button type="button" role="checkbox" aria-checked={on} aria-label={t('Select {name}', { name: p.name || t('this person') })} class={['absolute start-0 top-0 grid size-6 place-items-center rounded-full border-2 border-white transition-opacity', on ? 'bg-accent opacity-100' : 'bg-black/30 opacity-0 group-hover:opacity-100 max-sm:opacity-100', selected.size > 0 && 'opacity-100']} onclick={() => flip(p.id)}>
					{#if on}<Check size={14} class="text-white" />{/if}
				</button>
				<button type="button" class={['mt-2 block w-full truncate rounded hover:bg-hover', p.name ? 'font-medium' : 'text-sm text-accent']} data-person-name={p.id} onclick={() => (selected.size > 0 ? flip(p.id) : name(p))}>{p.name || t('Add a name')}</button>
			</li>
		{/each}
	</ul>
{/if}
