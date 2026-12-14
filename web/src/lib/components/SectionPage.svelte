<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import EmptyState from './EmptyState.svelte';
	import type { Section } from '#lib/nav.ts';

	let { section }: { section: Section } = $props();
</script>

<svelte:head>
	<title>{t(section.label)} · KeptBox</title>
</svelte:head>

<div class="flex h-14 shrink-0 items-center px-4 md:px-6">
	<h1 class="truncate text-lg font-semibold tracking-tight">{t(section.label)}</h1>
</div>
<EmptyState icon={section.icon} title={t(section.empty.title)} body={t(section.empty.body)} />
