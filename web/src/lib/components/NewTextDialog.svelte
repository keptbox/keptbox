<script lang="ts">
	// A new text document (K1037): a name and the words, saved as a .txt in the folder on screen. A name
	// already there gets a number, as any upload does.
	import { t } from '#lib/i18n/index.svelte.ts';
	import { FilePlus, X } from '@lucide/svelte';
	import { onMount } from 'svelte';
	import { uploads } from '#lib/uploads.svelte.ts';

	let { folderId, onclose }: { folderId: string; onclose: () => void } = $props();

	let dialog = $state<HTMLDialogElement>();
	let name = $state(t('New document.txt'));
	let words = $state('');

	onMount(() => dialog?.showModal());

	function save(e: SubmitEvent) {
		e.preventDefault();
		const given = name.trim() || t('New document.txt');
		const file = new File([words], given.includes('.') ? given : `${given}.txt`, { type: 'text/plain' });
		uploads.add([file], folderId);
		onclose();
	}
</script>

<dialog
	bind:this={dialog}
	aria-label={t('New text document')}
	class="m-auto w-[min(48rem,calc(100vw-2rem))] rounded-xl border border-line bg-bg p-0 text-fg shadow-pop backdrop:bg-black/40"
	oncancel={(e) => (e.preventDefault(), onclose())}
>
	<form class="flex flex-col gap-3 p-5" onsubmit={save}>
		<div class="flex items-center gap-3">
			<FilePlus size={18} class="text-accent" />
			<h2 class="me-auto text-base font-semibold">{t('New text document')}</h2>
			<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Close')} onclick={onclose}><X size={18} /></button>
		</div>
		<label class="flex flex-col gap-1.5">
			<span class="text-sm font-medium">{t('Name')}</span>
			<input bind:value={name} class="h-9 rounded-md border border-line-strong bg-bg px-2.5" />
		</label>
		<!-- svelte-ignore a11y_autofocus -->
		<textarea bind:value={words} autofocus aria-label={t('Text')} placeholder={t('Write here')} class="h-[45vh] min-h-40 resize-y rounded-md border border-line-strong bg-bg p-3 font-mono text-sm leading-relaxed"></textarea>
		<div class="flex justify-end gap-2">
			<button type="button" class="h-9 rounded-md px-4 text-muted hover:bg-hover" onclick={onclose}>{t('Cancel')}</button>
			<button type="submit" class="h-9 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover">{t('Save')}</button>
		</div>
	</form>
</dialog>
