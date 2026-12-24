<script lang="ts">
	// On Storage: how many photos there are to look through (ADR 0068), each list on a page of its own.
	import { t } from '#lib/i18n/index.svelte.ts';
	import { ChevronRight } from '@lucide/svelte';
	import { onDestroy } from 'svelte';
	import { api, type CleanTotals } from '#lib/api.ts';
	import { cleanKinds } from '#lib/clean.ts';
	import { onFilesChanged } from '#lib/events.ts';
	import { formatSize } from './FileList.svelte';

	let found = $state<CleanTotals | null>(null);
	async function load() {
		try {
			found = await api.cleanPhotos();
		} catch {
			// The rest of the page says what is wrong.
		}
	}
	load();
	onDestroy(onFilesChanged(load));
</script>

{#if found}
	<section aria-label={t('Photos to clean up')}>
		<h2 class="mb-2 font-semibold">{t('Photos to clean up')}</h2>
		<ul class="max-w-2xl divide-y divide-line rounded-lg border border-line">
			{#each cleanKinds as k (k.kind)}
				{@const total = found[k.kind]}
				<li>
					<a href="/clean?kind={k.kind}" class="flex min-h-13 items-center gap-3 px-3 py-2 hover:bg-hover">
						<k.icon size={18} class="shrink-0 text-muted" />
						<span class="min-w-0 flex-1">
							<span class="block truncate">{t(k.label)}</span>
							<span class="block text-xs text-muted tabular-nums">{total.count ? t(k.count, { n: total.count.toLocaleString(), size: formatSize(total.bytes) }) : t('Nothing found')}</span>
						</span>
						<ChevronRight size={16} class="shrink-0 text-muted rtl:rotate-180" />
					</a>
				</li>
			{/each}
		</ul>
		{#if found.waiting}<p class="mt-2 text-sm text-muted">{t('{n} photos are still to be looked at. This goes on by itself.', { n: found.waiting.toLocaleString() })}</p>{/if}
	</section>
{/if}
