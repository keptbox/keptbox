<script lang="ts">
	// Several items with people on this server (K907): each person named gets each of them, as if shared one
	// by one; a folder to see and download only, more given on the folder's own Share. Says how it went.
	import { t } from '#lib/i18n/index.svelte.ts';
	import { Users, X } from '@lucide/svelte';
	import { onMount } from 'svelte';
	import { api, type Node } from '#lib/api.ts';
	import PeopleField from './PeopleField.svelte';

	let { items, onclose }: { items: Node[]; onclose: () => void } = $props();

	let dialog = $state<HTMLDialogElement>();
	let people = $state<string[]>([]);
	let typing = $state('');
	let busy = $state(false);
	let said = $state<string[]>([]);
	// What they may do in the folders among them (K1034); seeing and downloading always.
	let rights = $state({ can_add: false, can_change: false, can_delete: false });
	const folders = $derived(items.some((n) => n.kind === 'dir'));
	let problems = $state<string[]>([]);

	onMount(() => dialog?.showModal());

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		const who = [...people, ...(typing.trim() ? [typing.trim()] : [])];
		if (!who.length) return;
		busy = true;
		said = [];
		problems = [];
		for (const name of who) {
			let done = 0;
			for (const n of items) {
				try {
					if (n.kind === 'dir') await api.addMember(n.id, name, rights);
					else await api.shareWith(n.id, name);
					done++;
				} catch (err) {
					const message = err instanceof Error ? err.message : t('Something went wrong.');
					if (!problems.includes(message)) problems = [...problems, message];
					if (done === 0) break; // no such person: the rest would say the same
				}
			}
			if (done) said = [...said, t('{name} has {n} of them now', { name, n: done })];
		}
		people = [];
		typing = '';
		busy = false;
	}
</script>

<dialog
	bind:this={dialog}
	aria-label={t('Share {n} items with people', { n: items.length })}
	class="m-auto w-[min(36rem,calc(100vw-2rem))] rounded-xl border border-line bg-bg p-0 text-fg shadow-pop backdrop:bg-black/40"
	oncancel={(e) => (e.preventDefault(), !busy && onclose())}
>
	<form class="flex flex-col gap-4 p-5" onsubmit={submit}>
		<div class="flex items-center gap-3">
			<Users size={18} class="text-accent" />
			<h2 class="me-auto text-base font-semibold">{t('Share {n} items with people', { n: items.length })}</h2>
			<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Close')} disabled={busy} onclick={onclose}><X size={18} /></button>
		</div>
		<p class="line-clamp-2 text-sm text-muted">{items.map((n) => n.name).join(', ')}</p>
		<p class="text-sm text-muted">{t('Each of them goes to whoever you pick, as if shared one by one.')}</p>
		{#if folders}
			<fieldset class="flex flex-wrap items-center gap-x-4 gap-y-1 text-sm" aria-label={t('In the folders they may also')}>
				<legend class="mb-1 font-medium">{t('In the folders they may also')}</legend>
				<label class="flex items-center gap-1.5"><input type="checkbox" bind:checked={rights.can_add} class="accent-[var(--kc-accent)]" /> {t('Can add')}</label>
				<label class="flex items-center gap-1.5"><input type="checkbox" bind:checked={rights.can_change} class="accent-[var(--kc-accent)]" /> {t('Can edit')}</label>
				<label class="flex items-center gap-1.5"><input type="checkbox" bind:checked={rights.can_delete} class="accent-[var(--kc-accent)]" /> {t('Can delete')}</label>
			</fieldset>
			<p class="text-xs text-muted">{t('What they add takes room in your storage, not in theirs.')}</p>
		{/if}
		<PeopleField bind:people bind:typing />
		{#each said as line (line)}<p class="text-sm text-accent" role="status">{line}</p>{/each}
		{#each problems as line (line)}<p class="text-sm text-danger" role="alert">{line}</p>{/each}
		<div class="flex justify-end gap-2">
			<button type="button" class="h-9 rounded-md px-4 text-muted hover:bg-hover" disabled={busy} onclick={onclose}>{t('Close')}</button>
			<button type="submit" disabled={busy} class="h-9 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-60">{busy ? t('Saving…') : t('Share')}</button>
		</div>
	</form>
</dialog>
