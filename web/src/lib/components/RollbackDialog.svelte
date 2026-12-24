<script lang="ts">
	// Rewind's "Make it as it was then" (K1728): what it will do, shown first, and done after a yes. The day is chosen on
	// Rewind's own calendar, for a folder as for all (the owner, 2026-12-24).
	import { History, X } from '@lucide/svelte';
	import { onMount } from 'svelte';
	import { api, type Rollback } from '#lib/api.ts';
	import { locale, t } from '#lib/i18n/index.svelte.ts';
	import { dates } from './FileList.svelte';
	import { toasts } from '#lib/toast.svelte.ts';

	let { id, name, at, onclose, ondone }: { id: string; name: string; at: number; onclose: () => void; ondone: () => void } = $props();

	let dialog = $state<HTMLDialogElement>();
	let plan = $state<Rollback | null>(null);
	let busy = $state(false);
	let error = $state('');

	onMount(async () => {
		dialog?.showModal();
		try {
			plan = await api.rollback(id, at, false);
		} catch (err) {
			error = err instanceof Error ? err.message : t('Something went wrong');
		}
	});

	const count = (action: string) => plan?.items.filter((i) => i.action === action).length ?? 0;
	const when = $derived(dates(locale.current, { day: 'numeric', month: 'long', year: 'numeric', hour: '2-digit', minute: '2-digit' }).format(new Date(at)));

	async function apply() {
		busy = true;
		error = '';
		try {
			const done = await api.rollback(id, at, true);
			(done.failed ? toasts.warning : toasts.success).call(toasts, done.failed ? t('{n} steps could not be done.', { n: done.failed }) : t('Done'));
			onclose();
			ondone();
		} catch (err) {
			error = err instanceof Error ? err.message : t('Something went wrong');
		} finally {
			busy = false;
		}
	}
</script>

<dialog
	bind:this={dialog}
	aria-label={t('Go back to a date')}
	class="m-auto w-[min(36rem,calc(100vw-2rem))] rounded-xl border border-line bg-bg p-0 text-fg shadow-pop backdrop:bg-black/40"
	oncancel={(e) => (e.preventDefault(), onclose())}
>
	<div class="flex items-center gap-3 border-b border-line px-5 py-4">
		<History size={18} class="text-accent" />
		<h2 class="min-w-0 flex-1 truncate text-base font-semibold">{t('Go back to a date')}: {name}</h2>
		<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Close')} onclick={onclose}><X size={18} /></button>
	</div>
	<div class="space-y-4 px-5 py-4">
		<p class="font-medium">{when}</p>
		{#if error}<p class="text-danger" role="alert">{error}</p>{/if}
		{#if plan}
			{#if plan.items.length}
				<ul class="space-y-1 rounded-lg border border-line bg-subtle p-3" aria-label={t('Preview')}>
					<li>{t('Files brought back to their old contents: {n}', { n: count('version') })}</li>
					<li>{t('Deleted items brought back: {n}', { n: count('restore') })}</li>
					<li>{t('Newer items moved to the trash: {n}', { n: count('trash') })}</li>
				</ul>
				<p class="font-medium">{t('Are you sure? Everything here becomes as it was then: what did not exist then goes to the trash, what was deleted since comes back, what changed gets its old contents. From the trash and the versions it can be undone.')}</p>
			{:else}
				<p class="text-muted">{t('Nothing has changed here since then.')}</p>
			{/if}
			{#if plan.unknown.length}
				<p class="text-muted">{t('{n} files were changed outside KeptBox, with no earlier version. They stay as they are.', { n: plan.unknown.length })}</p>
			{/if}
			<div class="flex justify-end"><button type="button" disabled={busy || plan.items.length === 0} class="h-10 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-50" onclick={apply}>{t('Go back')}</button></div>
		{:else if !error}
			<p class="text-muted" aria-busy="true">{t('Loading')}</p>
		{/if}
	</div>
</dialog>
