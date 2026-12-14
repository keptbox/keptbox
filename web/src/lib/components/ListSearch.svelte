<script lang="ts" module>
	/** Whether any of [texts] holds what was typed, in any case (K1131). */
	export function matches(query: string, ...texts: (string | null | undefined)[]): boolean {
		const q = query.trim().toLocaleLowerCase();
		return !q || texts.some((s) => s?.toLocaleLowerCase().includes(q));
	}
</script>

<script lang="ts">
	// A search over a page's own list, as the trash has (K1131): it filters what is on screen at once.
	import { Search } from '@lucide/svelte';

	// label: what it is, read out; placeholder: what it searches, seen in the box (K1304).
	// wide: a row of its own under the title, in sight and in reach, as the search of My files (K1741).
	let { value = $bindable(''), label, placeholder = label, wide = false }: { value?: string; label: string; placeholder?: string; wide?: boolean } = $props();
</script>

<label class={['relative flex items-center', wide ? 'h-10 w-full max-w-xl' : 'h-9 w-56 max-sm:w-40']}>
	<Search size={wide ? 17 : 15} class={['pointer-events-none absolute text-faint', wide ? 'start-3' : 'start-2.5']} />
	<input type="search" bind:value {placeholder} aria-label={label} class={['h-full w-full rounded-md border bg-bg pe-2', wide ? 'rounded-lg border-line-strong bg-subtle ps-10 focus:border-accent focus:bg-bg focus:outline-none' : 'border-line ps-8 text-sm']} onkeydown={(e) => e.key === 'Escape' && (value = '')} />
</label>
