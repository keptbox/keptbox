<script lang="ts">
	import { inPane } from '#lib/settingsPane.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { Fingerprint, Trash2, X } from '@lucide/svelte';
	import { onMount } from 'svelte';
	import { api, type Passkey } from '#lib/api.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import { createCredential, passkeyMessage, passkeysSupported } from '#lib/webauthn.ts';
	import { formatDate } from './FileList.svelte';
	import { passwordAgain } from '#lib/passwordAgain.ts';

	let { onclose }: { onclose: () => void } = $props();
	const pane = inPane(); // in the settings page's right column on a wide screen (K818)

	let dialog = $state<HTMLDialogElement>();
	let items = $state<Passkey[]>([]);
	let name = $state(guessDevice());
	let busy = $state(false);
	let error = $state('');

	function guessDevice() {
		const ua = navigator.userAgent;
		if (/iPhone|iPad/.test(ua)) return 'iPhone';
		if (/Android/.test(ua)) return t('Android phone');
		if (/Mac/.test(ua)) return 'Mac';
		if (/Windows/.test(ua)) return t('Windows PC');
		if (/Linux/.test(ua)) return t('Linux PC');
		return t('Passkey');
	}

	onMount(async () => {
		(pane ? dialog?.show() : dialog?.showModal());
		try {
			items = await api.passkeys();
		} catch (e) {
			toasts.error(e);
		}
	});

	async function add(e: SubmitEvent) {
		e.preventDefault();
		// The password again (K1780): a passkey is a way in that a change of password does not take away.
		busy = true;
		error = '';
		try {
			const options = await passwordAgain(t('Add passkey'), api.beginPasskey);
			if (!options) return;
			const credential = await createCredential(options);
			const p = await api.finishPasskey(name, credential);
			items = [p, ...items];
			toasts.success(t('Passkey added. You can now sign in without your password.'));
		} catch (err) {
			error = passkeyMessage(err);
		} finally {
			busy = false;
		}
	}

	async function remove(p: Passkey) {
		try {
			await api.deletePasskey(p.id);
			items = items.filter((x) => x.id !== p.id);
		} catch (e) {
			toasts.error(e);
		}
	}
</script>

<dialog
	bind:this={dialog}
	aria-label={t('Passkeys')}
	class={pane ? 'static m-0 w-full max-w-none rounded-xl border border-line bg-bg p-0 text-fg' : 'm-auto w-[min(30rem,calc(100vw-2rem))] rounded-xl border border-line bg-bg p-0 text-fg shadow-pop backdrop:bg-black/40'}
	oncancel={(e) => (e.preventDefault(), onclose())}
>
	<div class="flex items-center gap-3 border-b border-line px-5 py-4">
		<Fingerprint size={18} class="text-accent" />
		<h2 class="flex-1 text-base font-semibold">{t('Passkeys')}</h2>
		<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Close')} onclick={onclose}><X size={18} /></button>
	</div>
	<div class="space-y-4 px-5 py-4">
		<p class="leading-relaxed text-muted">
			{t('Sign in with your fingerprint, face or phone instead of your password. Passkeys cannot be phished or guessed.')}
		</p>
		{#if !passkeysSupported()}
			<p class="text-danger">{t('This browser does not support passkeys.')}</p>
		{:else}
			<form class="flex gap-2" onsubmit={add}>
				<input bind:value={name} required maxlength="100" aria-label={t('Passkey name')} class="h-9 min-w-0 flex-1 rounded-md border border-line-strong bg-bg px-2.5" />
				<button type="submit" disabled={busy} class="h-9 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-60">
					{busy ? t('Waiting…') : t('Add passkey')}
				</button>
			</form>
		{/if}
		{#if error}<p class="text-danger" role="alert">{error}</p>{/if}
		{#if items.length}
			<ul class="divide-y divide-line rounded-lg border border-line">
				{#each items as p (p.id)}
					<li class="flex items-center gap-3 px-3 py-2.5">
						<Fingerprint size={16} class="shrink-0 text-muted" />
						<div class="min-w-0 flex-1">
							<div class="truncate font-medium">{p.name}</div>
							<div class="text-xs text-muted">{t('Added {date}', { date: formatDate(p.created_at) })} · {p.last_used_at ? t('last used {date}', { date: formatDate(p.last_used_at) }) : t('not used yet')}</div>
						</div>
						<button type="button" class="grid size-9 place-items-center rounded-md text-muted hover:bg-hover hover:text-danger" aria-label={t('Remove {name}', { name: p.name })} onclick={() => remove(p)}>
							<Trash2 size={16} />
						</button>
					</li>
				{/each}
			</ul>
		{/if}
	</div>
</dialog>
