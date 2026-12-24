<script lang="ts">
	// The parts of Audio and music, as the app's Music page has them, and the files themselves.
	import { t } from '#lib/i18n/index.svelte.ts';

	let { part }: { part: string } = $props();
	const tabs = [
		['songs', 'Songs'],
		['albums', 'Albums'],
		['artists', 'Artists'],
		['folders', 'Folders'],
		['files', 'Files']
	];
</script>

<nav class="flex shrink-0 gap-1.5 overflow-x-auto px-4 pb-3 sm:gap-2 md:px-6" aria-label={t('Music')}>
	{#each tabs as [id, label] (id)}
		<a
			href="/type/audio?part={id}"
			aria-current={part === id ? 'page' : undefined}
			class={['flex h-9 shrink-0 items-center rounded-full border px-3.5 text-[13px] font-medium transition-colors sm:px-4 sm:text-sm', part === id ? 'border-accent bg-accent text-accent-fg' : 'border-line bg-bg text-muted hover:border-line-strong hover:text-fg']}
		>{t(label)}</a>
	{/each}
</nav>
