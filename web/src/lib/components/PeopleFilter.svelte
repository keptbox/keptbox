<script lang="ts">
	// People as round pictures along the top, everyone first; a click shows only that person's things in
	// the flat list under them (the owner's D5, K1016).
	import { t } from '#lib/i18n/index.svelte.ts';
	import { Users } from '@lucide/svelte';
	import Face from './Face.svelte';

	let { people, chosen = $bindable(null) }: { people: { key: string; name: string }[]; chosen?: string | null } = $props();
</script>

<div class="flex gap-3 overflow-x-auto px-4 pt-2 pb-3 md:px-6" role="group" aria-label={t('People')}>
	{#each [{ key: null, name: t('Everyone') }, ...people] as p (p.key ?? '')}
		{@const on = chosen === p.key}
		<button type="button" aria-pressed={on} class="flex w-16 shrink-0 flex-col items-center gap-1" onclick={() => (chosen = p.key)}>
			<span class={['rounded-full p-0.5 ring-2', on ? 'ring-accent' : 'ring-transparent']}>
				{#if p.key === null}
					<span class="grid size-11 place-items-center rounded-full bg-subtle text-fg"><Users size={20} /></span>
				{:else}
					<Face name={p.name} size={44} />
				{/if}
			</span>
			<span class={['w-full truncate text-center text-xs', on ? 'font-semibold text-accent' : 'text-muted']}>{p.name}</span>
		</button>
	{/each}
</div>
