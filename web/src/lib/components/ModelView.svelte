<script lang="ts">
	// A 3D model, turned and looked at from all sides (ADR 0111). The visitor's browser draws it: the server only gives the file.
	import { t } from '#lib/i18n/index.svelte.ts';
	import { wholeFile } from '#lib/api.ts';
	import { modelKind, type FindBeside } from '#lib/model-files.ts';
	import { TO_LOOK, TooMuch } from '#lib/model-limits.ts';
	import type { Model, Show } from '#lib/model.ts';
	import { untrack } from 'svelte';
	import { Minus, Play, Plus, RotateCcw, Square } from '@lucide/svelte';

	// bytes: for what cannot fetch its address (the vault's). find: the files it names, where there are any.
	let { url, name, size, bytes, find }: { url: string; name: string; size: number; bytes?: () => Promise<ArrayBuffer>; find?: FindBeside } = $props();

	let canvas = $state<HTMLCanvasElement>();
	let model = $state.raw<Model | null>(null);
	let shown = $state.raw<Show | null>(null);
	let failed = $state('');
	let clip = $state(0);
	let playing = $state(false);

	$effect(() => {
		const from = url, on = canvas;
		if (on) return untrack(() => begin(from, on)); // not again when the list behind is: only for another file
	});

	function begin(from: string, on: HTMLCanvasElement) {
		const kind = modelKind(name);
		if (!kind) return;
		let gone = false, show: Show | null = null;
		model = shown = null;
		failed = '';
		(async () => {
			if (size > TO_LOOK.bytes) return (failed = t('This file is too large to read here. Download it to open it.'));
			const data = await (bytes ? bytes() : wholeFile(from));
			if (gone) return;
			const lib = await import('#lib/model.ts');
			const read = await lib.readModel(kind, data, find, TO_LOOK);
			if (gone) return;
			try {
				show = lib.show(on, read, () => (failed = t('Your browser cannot draw 3D here. Download it to open it.')));
			} catch (e) {
				console.warn('3D:', e);
				return (failed = t('Your browser cannot draw 3D here. Download it to open it.'));
			}
			model = read;
			shown = show;
			clip = 0;
			playing = read.animations.length > 0 && !matchMedia('(prefers-reduced-motion: reduce)').matches;
		})().catch((e) => {
			if (gone) return;
			console.warn('3D:', e); // what went wrong, for whoever looks into it
			failed = Array.isArray(e?.names)
				? t('This model needs more files, which were not found beside it: {names}', { names: e.names.slice(0, 5).join(', ') })
				: e instanceof TooMuch
					? t('This file is too large to read here. Download it to open it.')
					: t('This file could not be read here. Download it to open it.');
		});
		return () => {
			gone = true;
			show?.end();
		};
	}

	$effect(() => shown?.play(playing ? clip : null));

	// With the arrows alone one goes to the next file, as everywhere in the viewer; with Shift they turn the model.
	function onkeydown(e: KeyboardEvent) {
		const by = { ArrowLeft: [-0.2, 0], ArrowRight: [0.2, 0], ArrowUp: [0, -0.2], ArrowDown: [0, 0.2] }[e.key];
		if (e.shiftKey && by) shown?.turn(by[0], by[1]);
		else if (e.key === '+' || e.key === '-') shown?.zoom(e.key === '+' ? 0.8 : 1.25);
		else return;
		e.preventDefault();
		e.stopPropagation();
	}
	const button = 'grid size-10 place-items-center rounded-full hover:bg-white/15';
</script>

<div class="model relative h-full w-full overflow-hidden text-white" data-model={failed ? 'failed' : shown ? 'shown' : 'loading'}>
	<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
	{#key url}<!-- what was drawn on once is not drawn on again -->
	<canvas bind:this={canvas} class={['absolute inset-0 h-full w-full cursor-grab touch-none outline-offset-[-3px] active:cursor-grabbing', !shown && 'invisible']} tabindex="0" aria-label={t('3D model: {name}', { name })} {onkeydown}></canvas>
	{/key}
	{#if failed}
		<div class="absolute inset-0 grid place-items-center p-6 text-center" role="alert"><p class="max-w-md break-words">{failed}</p></div>
	{:else if !shown}
		<div class="absolute inset-0 grid place-items-center"><div class="size-6 animate-spin rounded-full border-2 border-white/20 border-t-white/70" role="status" aria-label={t('Loading')}></div></div>
	{:else if model}
		<div class="pointer-events-none absolute inset-x-0 bottom-0 flex flex-col items-center gap-2 p-4 text-sm">
			{#if model.missing.length}<p class="max-w-full truncate rounded-full bg-black/60 px-4 py-2" title={model.missing.join('\n')}>{t('Shown without some of its pictures: {names}', { names: model.missing.slice(0, 5).join(', ') })}</p>{/if}
			<div class="pointer-events-auto flex max-w-full items-center rounded-full bg-black/60 px-1" role="toolbar" aria-label={name}>
				{#if model.animations.length}
					<button type="button" class={button} aria-label={playing ? t('Stop') : t('Play')} title={playing ? t('Stop') : t('Play')} onclick={() => (playing = !playing)}>{#if playing}<Square size={16} />{:else}<Play size={18} />{/if}</button>
					{#if model.animations.length > 1}
						<select class="h-10 max-w-40 min-w-0 truncate bg-transparent px-1 *:text-black" aria-label={t('Animation')} bind:value={clip} onchange={() => (playing = true)}>
							{#each model.animations as a, i (i)}<option value={i}>{a.name || i + 1}</option>{/each}
						</select>
					{/if}
				{/if}
				<button type="button" class={button} aria-label={t('Zoom out')} title={t('Zoom out')} onclick={() => shown?.zoom(1.25)}><Minus size={18} /></button>
				<button type="button" class={button} aria-label={t('Zoom in')} title={t('Zoom in')} onclick={() => shown?.zoom(0.8)}><Plus size={18} /></button>
				<button type="button" class={button} aria-label={t('Back to the first view')} title={t('Back to the first view')} onclick={() => shown?.reset()}><RotateCcw size={17} /></button>
				{#if model.triangles}<span class="ps-1 pe-3 whitespace-nowrap text-white/70 tabular-nums">{t('{n} triangles', { n: model.triangles.toLocaleString() })}</span>{/if}
			</div>
		</div>
	{/if}
</div>

<style>
	/* Neither white nor black models are lost on it. */
	.model {
		background: radial-gradient(circle at 50% 40%, #5a606a, #2a2d33 75%);
	}
</style>
