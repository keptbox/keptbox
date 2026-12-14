<script lang="ts">
	// What the + offers, as the app's Add sheet (K1308): four large ones on top, the rest under a title each.
	// On a touch screen the four are Photos, Record a video, Camera and Files, the video left of the camera as
	// the owner asked; a computer has no camera to speak of, so there they are Photos, Files, a folder to
	// upload and a new folder. A sheet from the bottom on a phone, a dialog elsewhere.
	import { Camera, FilePlus, FolderInput, FolderPlus, Images, Upload, Video, X } from '@lucide/svelte';
	import type { Component } from 'svelte';
	import { onMount, untrack } from 'svelte';
	import { dragDown } from '#lib/sheetdrag.ts';
	import { pushState } from '$app/navigation';
	import { page } from '$app/state';
	import { t } from '#lib/i18n/index.svelte.ts';

	let {
		onclose,
		photos,
		video,
		camera,
		files,
		folder,
		newFolder,
		newText
	}: {
		onclose: () => void;
		photos: () => void;
		video: () => void;
		camera: () => void;
		files: () => void;
		folder: () => void;
		newFolder: () => void;
		newText: () => void;
	} = $props();

	let dialog = $state<HTMLDialogElement>();
	const touch = typeof matchMedia === 'function' && matchMedia('(pointer: coarse)').matches;
	// A history entry of its own, as the menus' sheets have (K801): the phone's back closes it, not the page.
	// Every way of closing goes back; what was chosen runs after, a file picker at once (it needs the tap).
	const token = crypto.getRandomValues(new Uint32Array(2)).join('-');
	let entered = false;
	let then: (() => void) | null = null;
	onMount(() => {
		dialog?.showModal();
		pushState('', { ...page.state, sheet: token });
		return () => {
			if (page.state.sheet === token) history.back();
		};
	});
	$effect(() => {
		if (page.state.sheet === token) entered = true;
		else if (entered) {
			entered = false;
			const run = then;
			untrack(onclose);
			run?.();
		}
	});
	function dismiss() {
		if (entered) history.back();
		else onclose();
	}

	type Item = { label: string; icon: Component<{ size?: number }>; run: () => void; now?: boolean };
	const top: Item[] = touch
		? [
				{ label: t('Photos'), icon: Images, run: () => photos(), now: true },
				{ label: t('Video'), icon: Video, run: () => video(), now: true },
				{ label: t('Camera'), icon: Camera, run: () => camera(), now: true },
				{ label: t('Files'), icon: Upload, run: () => files(), now: true }
			]
		: [
				{ label: t('Photos'), icon: Images, run: () => photos(), now: true },
				{ label: t('Files'), icon: Upload, run: () => files(), now: true },
				{ label: t('Folder'), icon: FolderInput, run: () => folder(), now: true },
				{ label: t('New folder'), icon: FolderPlus, run: () => newFolder() }
			];
	const groups: { title: string; items: Item[] }[] = touch
		? [
				{ title: t('Create'), items: [{ label: t('New folder'), icon: FolderPlus, run: () => newFolder() }, { label: t('New text document'), icon: FilePlus, run: () => newText() }] },
				{ title: t('Upload'), items: [{ label: t('Upload folder'), icon: FolderInput, run: () => folder(), now: true }] }
			]
		: [{ title: t('Create'), items: [{ label: t('New text document'), icon: FilePlus, run: () => newText() }] }];

	// A file picker opens in the tap itself; the rest after the sheet has gone.
	function go(run: () => void, now: boolean) {
		if (now) run();
		else then = run;
		dismiss();
	}
</script>

<dialog
	bind:this={dialog}
	aria-label={t('Add')}
	class="m-0 mt-auto w-full max-w-none rounded-t-2xl border-t border-line bg-bg p-0 pb-[env(safe-area-inset-bottom)] text-fg backdrop:bg-black/40 sm:m-auto sm:w-[min(28rem,calc(100vw-2rem))] sm:rounded-2xl sm:border sm:shadow-pop"
	oncancel={(e) => (e.preventDefault(), dismiss())}
>
	<!-- Its top drags it down on a phone, as every sheet there (K1501). -->
	<div class="relative flex items-center px-5 pt-4 pb-1 max-sm:cursor-grab" use:dragDown={{ onclose: () => dismiss() }} data-sheet-handle>
		<span class="absolute start-1/2 top-2 h-1 w-9 -translate-x-1/2 rounded-full bg-line-strong sm:hidden" aria-hidden="true"></span>
		<h2 class="text-base font-semibold max-sm:sr-only">{t('Add')}</h2>
		<button type="button" class="ms-auto grid size-8 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Close')} onclick={dismiss}><X size={18} /></button>
	</div>
	<ul class="grid grid-cols-4 gap-1 px-3 pt-2 pb-4" aria-label={t('Most used')}>
		{#each top as it, i (it.label)}
			<li>
				<button type="button" class="flex w-full flex-col items-center gap-2 rounded-xl py-2 hover:bg-hover" onclick={() => go(it.run, !!it.now)}>
					<span class={['grid size-14 place-items-center rounded-full', i === 0 ? 'bg-accent text-accent-fg' : 'bg-subtle text-fg']}><it.icon size={24} /></span>
					<span class="text-sm">{it.label}</span>
				</button>
			</li>
		{/each}
	</ul>
	<div class="border-t border-line pb-3">
		{#each groups as g (g.title)}
			<p class="px-5 pt-3 pb-1 text-xs font-semibold text-muted">{g.title}</p>
			{#each g.items as it (it.label)}
				<button type="button" class="flex h-12 w-full items-center gap-4 px-5 text-start hover:bg-hover" onclick={() => go(it.run, !!it.now)}>
					<it.icon size={20} />{it.label}
				</button>
			{/each}
		{/each}
	</div>
</dialog>
