<script lang="ts">
	// Who an album is shared with, whether each may add their own photos, and someone new (K301). Only its
	// owner opens this. Taking away the right to add, or a person, takes out what they put in (ADR 0034).
	import { X } from '@lucide/svelte';
	import { onMount } from 'svelte';
	import { api, type Album, type AlbumMember } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import { confirm } from './Dialog.svelte';
	import PeopleField from './PeopleField.svelte';

	let { album, members, onchanged, onclose }: { album: Album; members: AlbumMember[]; onchanged: () => void; onclose: () => void } = $props();

	let dialog = $state<HTMLDialogElement>();
	let people = $state<string[]>([]);
	let typing = $state('');
	onMount(() => dialog?.showModal());

	async function give() {
		const names = [...people, ...typing.split(',')].map((n) => n.trim()).filter(Boolean);
		if (!names.length) return;
		try {
			for (const name of names) await api.shareAlbum(album.id, name);
			people = [];
			typing = '';
			onchanged();
		} catch (e) {
			toasts.error(e);
		}
	}

	async function canAdd(m: AlbumMember, on: boolean) {
		const name = m.display_name || m.username;
		if (!on && !(await confirm({ title: t('Only looking, for {name}?', { name }), body: t('The photos {name} put in leave the album.', { name }), confirm: t('Only looking') }))) {
			onchanged(); // the box goes back
			return;
		}
		try {
			await api.shareAlbum(album.id, m.username, on);
			onchanged();
		} catch (e) {
			toasts.error(e);
		}
	}

	async function out(m: AlbumMember) {
		const name = m.display_name || m.username;
		if (!(await confirm({ title: t('Remove {name} from the album?', { name }), body: t('The photos {name} put in leave the album.', { name }), confirm: t('Remove') }))) return;
		try {
			await api.leaveAlbum(album.id, m.id);
			onchanged();
		} catch (e) {
			toasts.error(e);
		}
	}
</script>

<dialog bind:this={dialog} aria-label={album.mine ? t('Share album') : t('Who is in this album')} class="m-auto w-[min(32rem,calc(100vw-2rem))] rounded-xl border border-line bg-bg p-0 text-fg shadow-pop backdrop:bg-black/40" oncancel={(e) => (e.preventDefault(), onclose())}>
	<div class="flex flex-col gap-3 p-5">
		<div class="flex items-center gap-2">
			<h2 class="me-auto truncate text-base font-semibold">{album.mine ? t('Share album') : t('Who is in this album')}</h2>
			<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Close')} onclick={onclose}><X size={18} /></button>
		</div>
		{#if album.mine}
		<p class="text-sm text-muted">{t('They see this album only, and add their own photos to it when allowed.')}</p>
		<div class="flex items-start gap-2">
			<div class="min-w-0 flex-1"><PeopleField bind:people bind:typing /></div>
			<button type="button" class="h-10 shrink-0 rounded-md bg-accent px-4 font-medium text-accent-fg" onclick={give}>{t('Share')}</button>
		</div>
		{/if}
		{#if members.length || !album.mine}
			<ul class="divide-y divide-line rounded-md border border-line" aria-label={t('Shared with')}>
				{#if !album.mine}
					<li class="flex items-center gap-3 px-3 py-2">
						<span class="grid size-8 shrink-0 place-items-center rounded-full bg-subtle text-sm font-medium">{(album.owner.display_name || album.owner.username).slice(0, 1).toUpperCase()}</span>
						<span class="min-w-0 flex-1 truncate">{album.owner.display_name || album.owner.username}</span>
						<span class="text-sm text-muted">{t('Owner')}</span>
					</li>
				{/if}
				{#each members as m (m.id)}
					<li class="flex items-center gap-3 px-3 py-2">
						<span class="grid size-8 shrink-0 place-items-center rounded-full bg-subtle text-sm font-medium">{(m.display_name || m.username).slice(0, 1).toUpperCase()}</span>
						<span class="min-w-0 flex-1 truncate">{m.display_name || m.username}</span>
						{#if !album.mine}
							<span class="text-sm text-muted">{m.can_add ? t('Can add photos') : t('Only looks')}</span>
						{:else}
						<label class="flex items-center gap-2 text-sm text-muted">
							<input type="checkbox" class="size-4 accent-accent" checked={m.can_add} onchange={(e) => canAdd(m, e.currentTarget.checked)} aria-label={t('{name} can add photos', { name: m.display_name || m.username })} />
							{t('Can add photos')}
						</label>
						<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Remove {name}', { name: m.display_name || m.username })} onclick={() => out(m)}><X size={16} /></button>
						{/if}
					</li>
				{/each}
			</ul>
		{/if}
	</div>
</dialog>
