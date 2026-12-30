<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import { ApiError, api, type Me } from '#lib/api.ts';

	// The KeptBox app sends people here to sign in with what a browser has: a passkey, a saved
	// password. Nothing happens without the yes below: a link to this page can come from anywhere.
	const challenge = page.url.searchParams.get('challenge') ?? '';
	const returnTo = page.url.searchParams.get('state') ?? '';
	const valid = /^[\w-]{43}$/.test(challenge) && /^[\w-]{16,64}$/.test(returnTo);

	let me = $state<Me | null>(null);
	let error = $state('');
	let done = $state(false);

	onMount(async () => {
		if (!valid) return;
		try {
			me = await api.me();
		} catch (e) {
			if (e instanceof ApiError && e.status === 401) goto(`/login?next=${encodeURIComponent(page.url.pathname + page.url.search)}`, { replaceState: true });
			else error = e instanceof Error ? e.message : t('Something went wrong');
		}
	});

	async function allow() {
		if (!me) return;
		try {
			const { code } = await api.appCode(challenge, me.user.id);
			done = true;
			location.href = `keptbox://signed-in?code=${encodeURIComponent(code)}&state=${encodeURIComponent(returnTo)}`;
		} catch (e) {
			error = e instanceof Error ? e.message : t('Something went wrong');
		}
	}
</script>

<svelte:head><title>{t('Sign in to the app')} · KeptBox</title></svelte:head>

<div class="space-y-4">
	{#if !valid}
		<p class="text-danger" role="alert">{t('This sign-in request is not valid. Start again in the app.')}</p>
	{:else if done}
		<h1 class="text-lg font-semibold">{t('You can go back to the app.')}</h1>
	{:else if me}
		<h1 class="text-lg font-semibold">{t('Sign in to the KeptBox app as {name}?', { name: me.user.username })}</h1>
		<p class="leading-relaxed text-muted">{t('Only say yes if you just tapped sign-in in the KeptBox app on this phone. If you did not, close this page.')}</p>
		{#if error}<p class="text-danger" role="alert">{error}</p>{/if}
		<div class="flex justify-end gap-2">
			<a href="/" class="grid h-10 place-items-center rounded-md px-4 text-muted hover:bg-hover">{t('Cancel')}</a>
			<button type="button" class="h-10 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover" onclick={allow}>{t('Sign in')}</button>
		</div>
	{:else if error}
		<p class="text-danger" role="alert">{error}</p>
	{/if}
</div>
