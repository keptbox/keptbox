<script lang="ts">
	// Changing the password (K913): like the other settings, in the right column on a wide screen, over the
	// page on a narrow one.
	import { inPane } from '#lib/settingsPane.ts';
	import { KeyRound, X } from '@lucide/svelte';
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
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
	// What others still reach once the password is a new one: whoever was in with the old one may have shared it. It is said,
	// and nothing is closed by itself: most of it is meant to be open.
	let open = $state<{ links: number; people: number } | null>(null);

	async function stillOpen() {
		try {
			const [links, mine] = await Promise.all([api.allLinks(), api.sharedByMe()]);
			const n = { links: links.filter((l) => !l.recipient).length, people: mine.folders.length + (mine.albums ?? []).length + links.filter((l) => l.recipient).length };
			return n.links + n.people > 0 ? n : null;
		} catch {
			return null; // the password is changed all the same
		}
	}

	onMount(() => (pane ? dialog?.show() : dialog?.showModal()));

	async function save(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = '';
		try {
			await api.changePassword(current, next, removeAppPasswords);
			toasts.success(t('Password changed. Your other devices have been signed out.'));
			current = next = '';
			open = await stillOpen();
			if (!pane && !open) onclose();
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
	{#if open}
		<div class="flex flex-col gap-4 p-5" role="status">
			<p>{t('What you shared is still open to others. If someone else may have used your account, look through it.')}</p>
			<ul class="flex flex-col gap-1 text-muted">
				{#if open.links}<li>{open.links === 1 ? t('1 link') : t('{n} links', { n: open.links })}</li>{/if}
				{#if open.people}<li>{open.people === 1 ? t('1 thing shared with people here') : t('{n} things shared with people here', { n: open.people })}</li>{/if}
			</ul>
			<div class="flex justify-end gap-2">
				<button type="button" class="h-9 rounded-md px-4 text-muted hover:bg-hover" onclick={() => ((open = null), pane || onclose())}>{t('Leave it open')}</button>
				<button type="button" class="h-9 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover" onclick={() => (onclose(), goto(`/links${open?.links ? '' : '?tab=people'}`))}>{t('Look through it')}</button>
			</div>
		</div>
	{:else}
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
	{/if}
</dialog>
