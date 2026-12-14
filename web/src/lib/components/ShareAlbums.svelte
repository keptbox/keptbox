<script lang="ts">
	// Several of my albums shared at once (K7201): each person named gets every album. Someone already in an
	// album keeps what they may do there: asked again, the server would change it, and taking the right to
	// add away takes their photos out (ADR 0034).
	import { UserPlus, X } from '@lucide/svelte';
	import { onMount } from 'svelte';
	import { api, type Album } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import PeopleField from './PeopleField.svelte';

	let { albums, skipped = 0, onclose }: { albums: Album[]; skipped?: number; onclose: () => void } = $props();

	let dialog = $state<HTMLDialogElement>();
	let people = $state<string[]>([]);
	let typing = $state('');
	let canAdd = $state(true);
	let busy = $state(false);
	let done = $state<{ name: string; said: string }[]>([]);
	onMount(() => dialog?.showModal());

	async function give() {
		const names = [...people, ...typing.split(',')].map((n) => n.trim()).filter(Boolean);
		if (!names.length || busy) return;
		busy = true;
		try {
			for (const name of names) {
				let already = 0;
				for (const a of albums) {
					const { members } = await api.album(a.id);
					if (members.some((m) => m.username === name)) already++;
					else await api.shareAlbum(a.id, name, canAdd);
				}
				done = [...done.filter((d) => d.name !== name), { name, said: already ? t('Shared; already a member of {n}', { n: already }) : t('Shared') }];
				people = people.filter((p) => p !== name);
			}
			typing = '';
		} catch (e) {
			toasts.error(e);
		} finally {
			busy = false;
		}
	}
</script>

<dialog
	bind:this={dialog}
	aria-label={t('Share {n} albums', { n: albums.length })}
	class="m-auto w-[min(32rem,calc(100vw-2rem))] rounded-xl border border-line bg-bg p-0 text-fg shadow-pop backdrop:bg-black/40"
	oncancel={(e) => (e.preventDefault(), !busy && onclose())}
>
	<div class="flex flex-col gap-3 p-5">
		<div class="flex items-center gap-2">
			<UserPlus size={18} class="text-accent" />
			<h2 class="me-auto truncate text-base font-semibold">{t('Share {n} albums', { n: albums.length })}</h2>
			<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Close')} disabled={busy} onclick={onclose}><X size={18} /></button>
		</div>
		<p class="line-clamp-2 text-sm text-muted">{albums.map((a) => a.name).join(', ')}</p>
		{#if skipped}<p class="text-sm text-muted">{t('Albums others shared with you are left as they are: {n}', { n: skipped })}</p>{/if}
		<label class="flex items-center gap-2 text-sm">
			<input type="checkbox" class="size-4 accent-[var(--kc-accent)]" bind:checked={canAdd} disabled={busy} />
			{t('Can add photos')}
		</label>
		<div class="flex items-start gap-2">
			<div class="min-w-0 flex-1"><PeopleField bind:people bind:typing /></div>
			<button type="button" class="h-10 shrink-0 rounded-md bg-accent px-4 font-medium text-accent-fg disabled:opacity-60" disabled={busy} onclick={give}>{t('Share')}</button>
		</div>
		{#if done.length}
			<ul class="divide-y divide-line rounded-md border border-line" aria-label={t('Shared with')}>
				{#each done as d (d.name)}
					<li class="flex items-center gap-3 px-3 py-2">
						<span class="grid size-8 shrink-0 place-items-center rounded-full bg-subtle text-sm font-medium">{d.name.slice(0, 1).toUpperCase()}</span>
						<span class="min-w-0 flex-1 truncate">{d.name}</span>
						<span class="text-sm text-muted">{d.said}</span>
					</li>
				{/each}
			</ul>
		{/if}
	</div>
</dialog>
