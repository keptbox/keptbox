<script lang="ts">
	import { inPane } from '#lib/settingsPane.ts';
	import { History, X } from '@lucide/svelte';
	import { onMount } from 'svelte';
	import { api, type Rollback } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { toasts } from '#lib/toast.svelte.ts';

	// at: a moment chosen already (Rewind's "make it as it was then", K1728), shown at once.
	let { id, name, onclose, at: given }: { id: string; name: string; onclose: () => void; at?: number } = $props();
	const pane = inPane(); // in the settings page's right column on a wide screen (K818)

	let dialog = $state<HTMLDialogElement>();
	let when = $state('');
	let plan = $state<Rollback | null>(null);
	let busy = $state(false);
	let error = $state('');

	onMount(() => {
		if (pane) dialog?.show();
		else dialog?.showModal();
		if (given) {
			const d = new Date(given);
			const pad = (n: number) => String(n).padStart(2, '0');
			when = `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
			preview(new SubmitEvent('submit'));
		}
	});

	const count = (action: string) => plan?.items.filter((i) => i.action === action).length ?? 0;
	const at = () => new Date(when).getTime();

	async function preview(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = '';
		try {
			plan = await api.rollback(id, at(), false);
		} catch (err) {
			error = err instanceof Error ? err.message : t('Something went wrong');
		} finally {
			busy = false;
		}
	}

	async function apply() {
		busy = true;
		try {
			const done = await api.rollback(id, at(), true);
			(done.failed ? toasts.warning : toasts.success).call(toasts, done.failed ? t('{n} steps could not be done.', { n: done.failed }) : t('Done'));
			onclose();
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
	class={pane ? 'static m-0 w-full max-w-none rounded-xl border border-line bg-bg p-0 text-fg' : 'm-auto w-[min(36rem,calc(100vw-2rem))] rounded-xl border border-line bg-bg p-0 text-fg shadow-pop backdrop:bg-black/40'}
	oncancel={(e) => (e.preventDefault(), onclose())}
>
	<div class="flex items-center gap-3 border-b border-line px-5 py-4">
		<History size={18} class="text-accent" />
		<h2 class="min-w-0 flex-1 truncate text-base font-semibold">{t('Go back to a date')}: {name}</h2>
		<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Close')} onclick={onclose}><X size={18} /></button>
	</div>
	<form class="space-y-4 px-5 py-4" onsubmit={preview}>
		<p class="leading-relaxed text-muted">{t('Undo many changes or deletions at once. You see the result first; nothing is lost.')}</p>
		<label class="flex flex-col gap-1">
			<span class="font-medium">{t('Date')}</span>
			<input type="datetime-local" step="1" required bind:value={when} oninput={() => (plan = null)} class="h-10 rounded-md border border-line-strong bg-bg px-2.5" />
		</label>
		{#if error}<p class="text-danger" role="alert">{error}</p>{/if}
		{#if plan}
			<ul class="space-y-1 rounded-lg border border-line bg-subtle p-3" aria-label={t('Preview')}>
				<li>{t('Files brought back to their old contents: {n}', { n: count('version') })}</li>
				<li>{t('Deleted items brought back: {n}', { n: count('restore') })}</li>
				<li>{t('Newer items moved to the trash: {n}', { n: count('trash') })}</li>
			</ul>
			{#if given && plan.items.length}
				<p class="font-medium">{t('Are you sure? Everything here becomes as it was then: what did not exist then goes to the trash, what was deleted since comes back, what changed gets its old contents. From the trash and the versions it can be undone.')}</p>
			{/if}
			{#if plan.unknown.length}
				<p class="text-muted">{t('{n} files were changed outside KeptBox, with no earlier version. They stay as they are.', { n: plan.unknown.length })}</p>
			{/if}
			<div class="flex justify-end"><button type="button" disabled={busy || plan.items.length === 0} class="h-10 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-50" onclick={apply}>{t('Go back')}</button></div>
		{:else}
			<div class="flex justify-end"><button type="submit" disabled={busy} class="h-10 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-60">{t('Preview')}</button></div>
		{/if}
	</form>
</dialog>
