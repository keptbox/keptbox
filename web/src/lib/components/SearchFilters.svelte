<script lang="ts">
	// The search's filters (K7204), from the button in the search box: a kind or folders, endings, a least
	// size, how recently changed, and whether hidden files are searched too (they are, unless told not).
	import { t } from '#lib/i18n/index.svelte.ts';
	import { SlidersHorizontal, X } from '@lucide/svelte';
	import { onMount, untrack } from 'svelte';
	import { ageName, noFilters, searchTypes, typeName, type SearchFilters } from '#lib/searchFilters.ts';
	import { formatSize } from './FileList.svelte';

	let { filters, onapply, onclose }: { filters: SearchFilters; onapply: (f: SearchFilters) => void; onclose: () => void } = $props();

	let dialog = $state<HTMLDialogElement>();
	let f = $state<SearchFilters>(untrack(() => ({ ...filters })));
	const MB = 1024 * 1024;
	const sizes = [0, MB, 10 * MB, 100 * MB, 1024 * MB];
	const ages = [0, 1, 7, 30, 365];
	// A size or age from an address that is not one of the choices stays choosable as it was.
	const sizeChoices = $derived(sizes.includes(f.minSize) ? sizes : [...sizes, f.minSize]);
	const ageChoices = $derived(ages.includes(f.sinceDays) ? ages : [...ages, f.sinceDays]);

	onMount(() => dialog?.showModal());

	function submit(e: SubmitEvent) {
		e.preventDefault();
		onapply({ ...f });
	}
</script>

<dialog
	bind:this={dialog}
	aria-label={t('Search filters')}
	class="m-auto w-[min(28rem,calc(100vw-2rem))] rounded-xl border border-line bg-bg p-0 text-fg shadow-pop backdrop:bg-black/40"
	oncancel={(e) => (e.preventDefault(), onclose())}
>
	<form class="flex flex-col gap-4 p-5" onsubmit={submit}>
		<div class="flex items-center gap-3">
			<SlidersHorizontal size={18} class="text-accent" />
			<h2 class="me-auto text-base font-semibold">{t('Search filters')}</h2>
			<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Close')} onclick={onclose}><X size={18} /></button>
		</div>
		<label class="flex flex-col gap-1.5 text-sm">
			<span class="font-medium">{t('Kind')}</span>
			<select bind:value={f.type} class="h-9 rounded-md border border-line bg-bg px-2">
				<option value="">{t('Anything')}</option>
				{#each searchTypes as k (k)}<option value={k}>{typeName(k)}</option>{/each}
			</select>
		</label>
		<label class="flex flex-col gap-1.5 text-sm">
			<span class="font-medium">{t('File endings')}</span>
			<input bind:value={f.ext} placeholder="pdf, docx" autocomplete="off" spellcheck="false" class="h-9 rounded-md border border-line bg-bg px-2.5" />
		</label>
		<div class="grid grid-cols-2 gap-3">
			<label class="flex flex-col gap-1.5 text-sm">
				<span class="font-medium">{t('At least')}</span>
				<select bind:value={f.minSize} class="h-9 rounded-md border border-line bg-bg px-2">
					{#each sizeChoices as s (s)}<option value={s}>{s ? formatSize(s) : t('Any size')}</option>{/each}
				</select>
			</label>
			<label class="flex flex-col gap-1.5 text-sm">
				<span class="font-medium">{t('Changed')}</span>
				<select bind:value={f.sinceDays} class="h-9 rounded-md border border-line bg-bg px-2">
					{#each ageChoices as a (a)}<option value={a}>{ageName(a)}</option>{/each}
				</select>
			</label>
		</div>
		<label class="flex items-center gap-2 text-sm">
			<input type="checkbox" checked={!f.noHidden} onchange={(e) => (f.noHidden = !e.currentTarget.checked)} class="size-4 accent-[var(--kc-accent)]" />
			{t('Search hidden files too')}
		</label>
		<div class="flex items-center justify-end gap-2">
			<button type="button" class="me-auto h-9 rounded-md px-3 text-muted hover:bg-hover hover:text-fg" onclick={() => (f = { ...noFilters })}>{t('Clear filters')}</button>
			<button type="button" class="h-9 rounded-md px-3 hover:bg-hover" onclick={onclose}>{t('Cancel')}</button>
			<button type="submit" class="h-9 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover">{t('Search')}</button>
		</div>
	</form>
</dialog>
