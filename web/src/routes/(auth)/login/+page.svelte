<script lang="ts">
	import { safeNext } from '#lib/safeNext.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import Field from '#lib/components/Field.svelte';
	import { ApiError, api } from '#lib/api.ts';
	import { session } from '#lib/session.svelte.ts';
	import { getCredential, passkeyMessage, passkeysSupported } from '#lib/webauthn.ts';
	import { Fingerprint } from '@lucide/svelte';

	let login = $state('');
	let password = $state('');
	let error = $state('');
	let busy = $state(false);

	onMount(async () => {
		const { needs_setup } = await api.setupStatus().catch(() => ({ needs_setup: false }));
		if (needs_setup) goto('/setup', { replaceState: true });
	});

	function next() {
		return safeNext(page.url.searchParams.get('next'), page.url.origin);
	}

	let canPasskey = $state(false);
	onMount(() => (canPasskey = passkeysSupported()));

	async function withPasskey() {
		busy = true;
		error = '';
		try {
			const options = await api.beginPasskeyLogin();
			session.set(await api.finishPasskeyLogin(await getCredential(options)));
			goto(next(), { replaceState: true });
		} catch (err) {
			error = passkeyMessage(err);
		} finally {
			busy = false;
		}
	}

	let code = $state('');
	let needCode = $state(false);

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = '';
		try {
			session.set(await api.login(login, password, code));
			goto(next(), { replaceState: true });
		} catch (err) {
			// The password was right: only the code is missing.
			if (err instanceof ApiError && err.code === 'totp_required') {
				needCode = true;
				return;
			}
			error = err instanceof Error ? err.message : 'Sign-in failed';
			if (!needCode) password = '';
			code = '';
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head><title>{t('Sign in')} · KeptBox</title></svelte:head>

<h1 class="text-lg font-semibold tracking-tight">{t('Sign in')}</h1>
<form class="mt-5 flex flex-col gap-4" onsubmit={submit}>
	<Field label={t('Username or email')} bind:value={login} autocomplete="username" required autofocus />
	<Field label={t('Password')} type="password" bind:value={password} autocomplete="current-password" required />
	{#if needCode}
		<Field label={t('Code from your app, or a recovery code')} bind:value={code} autocomplete="one-time-code" inputmode="text" required autofocus />
	{/if}
	{#if error}<p class="text-danger" role="alert">{error}</p>{/if}
	<button
		type="submit"
		disabled={busy}
		class="mt-1 h-10 rounded-md bg-accent font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-60"
	>
		{busy ? t('Signing in…') : t('Sign in')}
	</button>
</form>
{#if canPasskey}
	<div class="my-4 flex items-center gap-3 text-xs text-faint"><span class="h-px flex-1 bg-line"></span>{t('or')}<span class="h-px flex-1 bg-line"></span></div>
	<button
		type="button"
		disabled={busy}
		class="flex h-10 w-full items-center justify-center gap-2 rounded-md border border-line-strong font-medium hover:bg-hover disabled:opacity-60"
		onclick={withPasskey}
	>
		<Fingerprint size={18} /> {t('Sign in with a passkey')}
	</button>
{/if}
