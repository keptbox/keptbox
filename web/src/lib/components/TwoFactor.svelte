<script lang="ts">
	import { inPane } from '#lib/settingsPane.ts';
	import { Smartphone, X } from '@lucide/svelte';
	import { onMount } from 'svelte';
	import qrcode from 'qrcode-generator';
	import { api } from '#lib/api.ts';
	import CopyButton from './CopyButton.svelte';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import Field from './Field.svelte';

	let { onclose }: { onclose: () => void } = $props();
	const pane = inPane(); // in the settings page's right column on a wide screen (K818)

	let dialog = $state<HTMLDialogElement>();
	let enabled = $state<boolean | null>(null);
	let password = $state('');
	let code = $state('');
	let setup = $state<{ secret: string; uri: string } | null>(null);
	let recovery = $state<string[] | null>(null);
	let error = $state('');
	let busy = $state(false);

	onMount(async () => {
		(pane ? dialog?.show() : dialog?.showModal());
		enabled = (await api.totp()).enabled;
	});

	// An image in a data address: the CSP allows those, and nothing leaves the page.
	const qr = $derived.by(() => {
		if (!setup) return '';
		const q = qrcode(0, 'M');
		q.addData(setup.uri);
		q.make();
		return q.createDataURL(5, 8);
	});

	async function act(e: SubmitEvent, work: () => Promise<void>) {
		e.preventDefault();
		busy = true;
		error = '';
		try {
			await work();
		} catch (err) {
			error = err instanceof Error ? err.message : t('Something went wrong');
		} finally {
			busy = false;
		}
	}
	const start = (e: SubmitEvent) =>
		act(e, async () => {
			setup = await api.totpStart(password);
			password = '';
		});
	const confirmCode = (e: SubmitEvent) =>
		act(e, async () => {
			recovery = (await api.totpConfirm(code)).recovery_codes;
			enabled = true;
			setup = null;
			code = '';
		});
	const disable = (e: SubmitEvent) =>
		act(e, async () => {
			await api.totpDisable(password, code);
			enabled = false;
			password = code = '';
			toasts.success(t('Two-factor sign-in is off.'));
		});

	function finish() {
		recovery = null;
		toasts.success(t('Two-factor sign-in is on. The next sign-in asks for a code.'));
		onclose();
	}
</script>

<dialog
	bind:this={dialog}
	aria-label={t('Two-factor sign-in')}
	class={pane ? 'static m-0 w-full max-w-none rounded-xl border border-line bg-bg p-0 text-fg' : 'm-auto w-[min(36rem,calc(100vw-2rem))] rounded-xl border border-line bg-bg p-0 text-fg shadow-pop backdrop:bg-black/40'}
	oncancel={(e) => (e.preventDefault(), onclose())}
>
	<div class="flex items-center gap-3 border-b border-line px-5 py-4">
		<Smartphone size={18} class="text-accent" />
		<h2 class="flex-1 text-base font-semibold">{t('Two-factor sign-in')}</h2>
		<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Close')} onclick={onclose}><X size={18} /></button>
	</div>
	<div class="max-h-[75vh] space-y-4 overflow-y-auto px-5 py-4">
		{#if recovery}
			<p class="leading-relaxed">{t('Save these recovery codes. Each works once, if you lose your phone. They will not be shown again.')}</p>
			<ul class="grid grid-cols-2 gap-1 rounded-lg border border-line bg-subtle p-3 font-mono" data-testid="recovery-codes">
				{#each recovery as c (c)}<li>{c}</li>{/each}
			</ul>
			<div class="flex justify-end gap-2">
				<CopyButton text={recovery.join('\n')} />
				<button type="button" class="h-10 rounded-md bg-accent px-4 font-medium text-accent-fg" onclick={finish}>{t('I have saved it')}</button>
			</div>
		{:else if setup}
			<form class="space-y-3" onsubmit={confirmCode}>
				<p class="leading-relaxed text-muted">{t('Scan this with your app, or copy the key into it on this phone. Then enter the 6-digit code it shows.')}</p>
				<img src={qr} alt="" class="mx-auto rounded-lg bg-white" />
				<div class="flex items-center gap-2 rounded-md bg-subtle p-2">
					<code class="min-w-0 flex-1 font-mono text-xs break-all" data-testid="totp-secret">{setup.secret}</code>
					<CopyButton text={setup.secret} class="bg-bg" />
				</div>
				<Field label={t('Code')} bind:value={code} required autocomplete="one-time-code" inputmode="numeric" />
				{#if error}<p class="text-danger" role="alert">{error}</p>{/if}
				<div class="flex justify-end">
					<button type="submit" disabled={busy} class="h-10 rounded-md bg-accent px-4 font-medium text-accent-fg disabled:opacity-60">{t('Turn on')}</button>
				</div>
			</form>
		{:else if enabled === true}
			<form class="space-y-3" onsubmit={disable}>
				<p class="font-medium">{t('Two-factor sign-in is on.')}</p>
				<p class="leading-relaxed text-muted">{t('Nothing more to do. To turn it off, enter the password you sign in with.')}</p>
				<Field label={t('Account password')} type="password" bind:value={password} required autocomplete="current-password" />
				<Field label={t('Code from your app, or a recovery code')} bind:value={code} required autocomplete="one-time-code" inputmode="text" />
				{#if error}<p class="text-danger" role="alert">{error}</p>{/if}
				<div class="flex justify-end">
					<button type="submit" disabled={busy} class="h-10 rounded-md border border-line px-4 text-danger hover:bg-hover disabled:opacity-60">{t('Turn off')}</button>
				</div>
			</form>
		{:else if enabled === false}
			<form class="space-y-3" onsubmit={start}>
				<p class="leading-relaxed text-muted">{t('Sign-in also asks for a code from an app such as Aegis or Google Authenticator.')}</p>
				<Field label={t('Account password')} type="password" bind:value={password} required autocomplete="current-password" hint={t('The password you sign in with.')} />
				{#if error}<p class="text-danger" role="alert">{error}</p>{/if}
				<div class="flex justify-end">
					<button type="submit" disabled={busy} class="h-10 rounded-md bg-accent px-4 font-medium text-accent-fg disabled:opacity-60">{t('Turn on')}</button>
				</div>
			</form>
		{/if}
	</div>
</dialog>
