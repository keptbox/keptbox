<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import { fileView, PHOTO_SIZES } from '#lib/view.svelte.ts';

	// The shape of what is coming, in its place, so that nothing jumps when it is there. It fades in after a moment:
	// a page that is there at once shows none of it.
	let { kind = 'rows', count = 8, inset = true }: { kind?: 'rows' | 'bars' | 'cards' | 'faces' | 'photos'; count?: number; inset?: boolean } = $props();
	// Nothing after so long: the server is away, or the answer was lost. The way on is said here.
	let long = $state(false);
	$effect(() => {
		const timer = setTimeout(() => (long = true), 12_000);
		return () => clearTimeout(timer);
	});
	const grey = 'animate-pulse rounded bg-hover motion-reduce:animate-none';
</script>

<div class={['kb-later', inset && 'px-4 md:px-6']} role="status" aria-busy="true" aria-label={t('Loading')} data-loading={kind}>
	{#if kind === 'photos'}
		<div class="grid gap-1" style="grid-template-columns: repeat(auto-fill, minmax({PHOTO_SIZES[fileView.photoSize]}rem, 1fr))">
			{#each Array(count) as _, i (i)}<div class="aspect-square {grey} rounded-file-picture"></div>{/each}
		</div>
	{:else if kind === 'cards' || kind === 'faces'}
		<div class="grid grid-cols-2 gap-x-3 gap-y-5 sm:grid-cols-3 lg:grid-cols-5 xl:grid-cols-6">
			{#each Array(count) as _, i (i)}
				<div>
					<div class={['aspect-square', grey, kind === 'faces' ? 'rounded-full' : 'rounded-xl']}></div>
					<div class="mt-2 h-3.5 w-2/3 {grey}"></div>
				</div>
			{/each}
		</div>
	{:else}
		<ul class={kind === 'bars' ? 'max-w-2xl space-y-1' : ''}>
			{#each Array(count) as _, i (i)}
				<li class={kind === 'bars' ? 'px-2 py-2' : 'flex h-12 items-center gap-3 px-2'}>
					{#if kind === 'bars'}
						<div class="flex h-5 items-center gap-3">
							<div class="size-4 shrink-0 {grey}"></div>
							<div class="me-auto h-3.5 {grey}" style="width: {9 - (i % 3) * 1.5}rem"></div>
							<div class="h-3.5 w-14 {grey}"></div>
						</div>
						<div class="mt-1.5 h-1 {grey}" style="width: {100 - i * 11}%"></div>
					{:else}
						<div class="size-8 shrink-0 {grey}"></div>
						<div class="me-auto h-3.5 {grey}" style="width: {42 - (i % 4) * 7}%"></div>
						<div class="h-3.5 w-16 {grey} max-sm:hidden"></div>
					{/if}
				</li>
			{/each}
		</ul>
	{/if}
	{#if long}
		<p class="py-4 text-sm text-muted">
			{t('This is taking longer than usual.')}
			<button type="button" class="ms-1 font-medium text-accent hover:underline" onclick={() => location.reload()}>{t('Try again')}</button>
		</p>
	{/if}
</div>
