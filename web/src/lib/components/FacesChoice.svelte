<script lang="ts">
	// Finding faces: off, light or ArcFace, each with what it takes of memory (measured with real photos), the
	// one for this server's memory marked (the owner, 2026-12-09). On the admin page, and asked at the setup.
	import { t } from '#lib/i18n/index.svelte.ts';
	import { formatSize } from '#lib/components/FileList.svelte';

	type Model = 'off' | 'light' | 'arcface';
	let { chosen, recommended, memory = 0, onchoose, stacked = false }: { chosen: Model; recommended?: Model; memory?: number; onchoose: (m: Model) => void; stacked?: boolean } = $props();

	const models = $derived([
		{ id: 'off', title: t('Off'), body: t('No faces are looked for and nothing is downloaded. No memory used for it.') },
		{ id: 'light', title: t('Light (SFace)'), body: t('Fast and small: about 0.5 GB of memory while new photos are read. Now and then one person shows as two.') },
		{ id: 'arcface', title: t('More accurate (ArcFace)'), body: t('Better at telling people apart: about 1.2 GB of memory while new photos are read, and 174 MB to download. Slower on a small machine.') }
	] as const);
</script>

<div class={['grid gap-2', !stacked && 'xl:grid-cols-3']} role="radiogroup" aria-label={t('Face model')} data-faces-choice>
	{#each models as m (m.id)}
		<button type="button" role="radio" aria-checked={chosen === m.id} class={['rounded-lg border p-3 text-start', chosen === m.id ? 'border-accent bg-accent-soft/40' : 'border-line hover:border-line-strong']} onclick={() => onchoose(m.id)}>
			<span class="block font-medium">{m.title}</span>
			{#if recommended === m.id}<span class="mt-0.5 block text-xs font-medium text-accent" data-recommended>{t('Recommended for this server')}</span>{/if}
			<span class="mt-0.5 block text-sm text-muted">{m.body}</span>
		</button>
	{/each}
</div>
{#if memory > 0}
	<p class="mt-2 text-sm text-muted">{t('This server has {size} of memory.', { size: formatSize(memory) })}</p>
{/if}
