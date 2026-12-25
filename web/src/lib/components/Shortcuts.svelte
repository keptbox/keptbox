<script lang="ts" module>
	let open = $state(false);
	export const showShortcuts = () => (open = true);
</script>

<script lang="ts">
	import { Keyboard, X } from '@lucide/svelte';
	import { t } from '#lib/i18n/index.svelte.ts';

	// Only keys that do something: each is answered where it is listed (Topbar, FileList, FolderView, Viewer).
	const groups = $derived([
		{
			name: t('Everywhere'),
			keys: [
				[['Ctrl', 'K'], t('Search')],
				[['?'], t('This list')],
				[['Esc'], t('Close, or choose nothing')]
			]
		},
		{
			name: t('An open photo or video'),
			keys: [
				[['←', '→'], t('The one before, the next')],
				[['I'], t('Details')],
				[['Delete'], t('Move to trash')],
				[['<', '>'], t('Play slower, faster')]
			]
		},
		{
			name: t('Files'),
			keys: [
				[['↑', '↓'], t('From one to the next')],
				[['Shift', '↑ ↓'], t('Choose several')],
				[['Space'], t('Choose')],
				[['Ctrl', 'A'], t('Choose all')],
				[['Enter'], t('Open')],
				[['Backspace'], t('The folder above')],
				[['F2'], t('Rename')],
				[['Delete'], t('Move to trash')],
				[['Shift', 'Delete'], t('Delete forever')],
				[['Ctrl', 'C'], t('Copy')],
				[['Ctrl', 'X'], t('Cut')],
				[['Ctrl', 'V'], t('Paste')],
				[['Ctrl', 'Z'], t('Undo')]
			]
		}
	] as { name: string; keys: [string[], string][] }[]);

	// Shown over whatever is open, the viewer too, unless one is writing.
	function onkeydown(e: KeyboardEvent) {
		if (e.key !== '?' || e.ctrlKey || e.metaKey || e.altKey || open) return;
		if ((e.target as HTMLElement | null)?.closest?.('input, textarea, select, [contenteditable]')) return;
		e.preventDefault();
		open = true;
	}
</script>

<svelte:window {onkeydown} />

{#if open}
	<dialog
		{@attach (d) => (d as HTMLDialogElement).showModal()}
		aria-label={t('Keyboard shortcuts')}
		class="m-auto w-[min(46rem,calc(100vw-2rem))] rounded-xl border border-line bg-bg p-0 text-fg shadow-pop backdrop:bg-black/40"
		oncancel={(e) => (e.preventDefault(), (open = false))}
		onkeydown={(e) => e.stopPropagation()}
		onclick={(e) => e.target === e.currentTarget && (open = false)}
	>
		<div class="flex items-center gap-3 border-b border-line px-5 py-4">
			<Keyboard size={18} class="text-accent" />
			<h2 class="min-w-0 flex-1 truncate text-base font-semibold">{t('Keyboard shortcuts')}</h2>
			<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Close')} onclick={() => (open = false)}><X size={18} /></button>
		</div>
		<div class="gap-x-10 px-5 py-4 sm:columns-2">
			{#each groups as group (group.name)}
				<section class="mb-5 break-inside-avoid-column">
					<h3 class="mb-1.5 text-xs font-semibold text-muted">{group.name}</h3>
					<dl>
						{#each group.keys as [keys, what] (what)}
							<div class="flex items-center gap-3 py-1">
								<dt class="min-w-0 flex-1">{what}</dt>
								<dd class="flex shrink-0 gap-1" dir="ltr">
									{#each keys as key (key)}<kbd class="min-w-6 rounded border border-line bg-hover px-1.5 py-0.5 text-center font-sans text-xs text-muted">{key}</kbd>{/each}
								</dd>
							</div>
						{/each}
					</dl>
				</section>
			{/each}
		</div>
	</dialog>
{/if}
