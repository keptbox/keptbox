<script lang="ts">
	// Changing the password (K913): like the other settings, in the right column on a wide screen, over the
	// page on a narrow one.
	import { inPane } from '#lib/settingsPane.ts';
	import { KeyRound, X } from '@lucide/svelte';
	import { onMount } from 'svelte';
	import { api } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import Field from './Field.svelte';

	let { onclose }: { onclose: () => void } = $props();
	const pane = inPane();

	let dialog = $state<HTMLDialogElement>();
	let current = $state('');
	let next = $state('');
	let removeAppPasswords = $state(true); // a new password keeps no way in made with the old one, unless asked (K1781)
	let error = $state('');
	let busy = $state(false);

	onMount(() => (pane ? dialog?.show() : dialog?.showModal()));

	async function save(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = '';
		try {
			await api.changePassword(current, next, removeAppPasswords);
			toasts.success(t('Password changed. Your other devices have been signed out.'));
			current = next = '';
			if (!pane) onclose();
		} catch (err) {
			error = err instanceof Error ? err.message : t('Could not change the password');
		} finally {
			busy = false;
		}
	}
</script>

<dialog
	bind:this={dialog}
	aria-label={t('Change password')}
	class={pane ? 'static m-0 w-full max-w-none rounded-xl border border-line bg-bg p-0 text-fg' : 'm-auto w-[min(24rem,calc(100vw-2rem))] rounded-xl border border-line bg-bg p-0 text-fg shadow-pop backdrop:bg-black/40'}
	oncancel={(e) => (e.preventDefault(), onclose())}
>
	<div class="flex items-center gap-3 border-b border-line px-5 py-4">
		<KeyRound size={18} class="text-accent" />
		<h2 class="flex-1 text-base font-semibold">{t('Change password')}</h2>
		<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Close')} onclick={onclose}><X size={18} /></button>
	</div>
	<form class="flex flex-col gap-4 p-5" onsubmit={save}>
		<Field label={t('Current password')} type="password" bind:value={current} required autocomplete="current-password" />
		<Field label={t('New password')} type="password" bind:value={next} required minlength={10} autocomplete="new-password" hint={t('At least 10 characters. Other devices will be signed out.')} />
		<label class="flex items-center gap-2 text-muted">
			<input type="checkbox" bind:checked={removeAppPasswords} class="accent-[var(--kc-accent)]" />
			{t('Also turn off all app passwords (WebDAV)')}
		</label>
		{#if error}<p class="text-danger" role="alert">{error}</p>{/if}
		<div class="flex justify-end gap-2">
			<button type="button" class="h-9 rounded-md px-4 text-muted hover:bg-hover" onclick={onclose}>{t('Cancel')}</button>
			<button type="submit" disabled={busy} class="h-9 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-60">
				{busy ? t('Saving…') : t('Save new password')}
			</button>
		</div>
	</form>
</dialog>
