<script lang="ts">
	import { languages, locale, t, type Language } from '#lib/i18n/index.svelte.ts';
	import Logo from '#lib/components/Logo.svelte';

	let { children } = $props();
</script>

<div class="flex min-h-dvh flex-col items-center justify-center bg-subtle px-4 py-12">
	<div class="mb-6 flex items-center gap-2.5">
		<Logo size={30} />
		<span class="text-lg font-semibold tracking-tight">KeptBox</span>
	</div>
	<div class="w-full max-w-sm rounded-xl border border-line bg-bg p-6 shadow-sm sm:p-7">
		{@render children()}
	</div>
	<select
		aria-label={t('Language')}
		class="mt-4 h-9 rounded-md bg-transparent px-2 text-muted"
		value={locale.current}
		onchange={(e) => locale.choose(e.currentTarget.value as Language)}
	>
		{#each languages as l (l.id)}<option value={l.id}>{l.label}</option>{/each}
	</select>
</div>
