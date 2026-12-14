<script lang="ts">
	// List or large list on a page that is a list and no grid (K1138, K1139): the same choice as in the
	// folders, so it is remembered the one way everywhere.
	import { List, Rows3 } from '@lucide/svelte';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { fileView } from '#lib/view.svelte.ts';
</script>

<div class="flex shrink-0 rounded-md border border-line p-0.5" role="group" aria-label={t('View')}>
	{#each [{ v: 'list', I: List, l: t('List view') }, { v: 'large', I: Rows3, l: t('Large list') }] as const as o (o.v)}
		{@const on = o.v === 'large' ? fileView.mode !== 'list' : fileView.mode === 'list'}
		<button type="button" aria-label={o.l} title={o.l} aria-pressed={on} class={['grid size-8 place-items-center rounded', on ? 'bg-hover text-fg' : 'text-faint hover:text-fg']} onclick={() => fileView.setMode(o.v)}>
			<o.I size={16} />
		</button>
	{/each}
</div>
