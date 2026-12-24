<script lang="ts">
	import { RotateCw, X } from '@lucide/svelte';
	import { api, type Node } from '#lib/api.ts';
	import { cropOf, dragCrop, isWhole, turnCrop, whole, type Crop, type Grip } from '#lib/crop.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { toasts } from '#lib/toast.svelte.ts';

	// Turns and crops a photo (ADR 0066). The server makes a new version of it, so that the photo as it was can be had
	// back; here only what to do is chosen.
	let { node, url, turns: from = 0, onclose, onsaved }: { node: Node; url: string; turns?: number; onclose: () => void; onsaved: (now: Node) => void } = $props();

	// svelte-ignore state_referenced_locally
	let turns = $state(from % 4);
	let crop = $state<Crop>(whole);
	let shape = $state<[number, number] | null>(null); // [0, 0]: the photo's own
	let size = $state<{ w: number; h: number } | null>(null);
	let saving = $state(false);
	let failed = $state(false);
	let dialog = $state<HTMLDialogElement>();
	let box = $state<HTMLElement>();
	let room = $state<DOMRectReadOnly>();

	$effect(() => dialog?.showModal());

	const shown = $derived(size && (turns % 2 ? { w: size.h, h: size.w } : size));
	const fit = $derived.by(() => {
		if (!shown || !room) return null;
		const s = Math.min(room.width / shown.w, room.height / shown.h);
		return { w: shown.w * s, h: shown.h * s };
	});
	const shapes: [string, [number, number] | null][] = [[t('Any shape'), null], [t('Original'), [0, 0]], ['1:1', [1, 1]], ['4:3', [4, 3]], ['3:2', [3, 2]], ['16:9', [16, 9]]];

	// Width to height in parts of the picture. A photo that stands gets a crop that stands.
	function ratioOf(s: [number, number] | null): number | null {
		if (!s || !shown) return null;
		if (!s[0]) return 1;
		const of = s[0] / s[1];
		return ((shown.w >= shown.h ? of : 1 / of) * shown.h) / shown.w;
	}

	function choose(s: [number, number] | null) {
		shape = s;
		const r = ratioOf(s);
		if (r) crop = cropOf(r);
	}

	function turn() {
		turns = (turns + 1) % 4;
		crop = turnCrop(crop);
	}

	const near = 24, least = 48; // pixels
	let drag: { id: number; x: number; y: number; from: Crop; grip: Grip } | null = null;

	// The nearest corner or side, also from beside the picture; well inside, the whole frame.
	function gripAt(e: PointerEvent): Grip {
		const r = box!.getBoundingClientRect();
		const side = (at: number, low: number, long: number) => {
			const by = Math.min(near, long / 3);
			return at < low + by ? -1 : at > low + long - by ? 1 : 0;
		};
		return { x: side(e.clientX - r.left, crop.x * r.width, crop.w * r.width), y: side(e.clientY - r.top, crop.y * r.height, crop.h * r.height) } as Grip;
	}

	const cursorOf = (g: Grip) => (!g.x && !g.y ? 'move' : !g.x ? 'ns-resize' : !g.y ? 'ew-resize' : g.x === g.y ? 'nwse-resize' : 'nesw-resize');
	let cursor = $state('move');

	function down(e: PointerEvent) {
		if (!box || saving || drag || e.button !== 0) return;
		drag = { id: e.pointerId, x: e.clientX, y: e.clientY, from: crop, grip: gripAt(e) };
		(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
	}

	function move(e: PointerEvent) {
		if (!box) return;
		if (!drag) return void (cursor = cursorOf(gripAt(e)));
		if (e.pointerId !== drag.id) return;
		const r = box.getBoundingClientRect();
		crop = dragCrop(drag.from, drag.grip, (e.clientX - drag.x) / r.width, (e.clientY - drag.y) / r.height, { w: least / r.width, h: least / r.height }, ratioOf(shape));
	}

	function up(e: PointerEvent) {
		if (e.pointerId === drag?.id) drag = null;
	}

	// The arrows move the frame; with Shift its corner below at the right.
	function key(e: KeyboardEvent) {
		const by = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] }[e.key];
		if (!by || saving) return;
		e.preventDefault();
		crop = dragCrop(crop, e.shiftKey ? { x: 1, y: 1 } : { x: 0, y: 0 }, by[0] * 0.02, by[1] * 0.02, { w: 0.05, h: 0.05 }, ratioOf(shape));
	}

	async function save() {
		saving = true;
		try {
			onsaved(await api.editPhoto(node, turns, isWhole(crop) ? null : crop));
		} catch (e) {
			toasts.error(e);
		} finally {
			saving = false;
		}
	}
</script>

<dialog
	bind:this={dialog}
	aria-label={t('Crop and rotate')}
	class="m-0 h-dvh max-h-none w-dvw max-w-none bg-[#0f1113] p-0 text-[#e6e8eb]"
	onkeydown={(e) => e.stopPropagation()}
	oncancel={(e) => { e.preventDefault(); e.stopPropagation(); if (!saving) onclose(); }}
>
	<div class="flex h-full flex-col">
		<header class="flex h-14 shrink-0 items-center gap-2 border-b border-white/10 px-3">
			<button type="button" class="grid size-9 place-items-center rounded-md hover:bg-white/10" aria-label={t('Cancel')} disabled={saving} onclick={onclose}><X size={20} /></button>
			<h2 class="me-auto truncate font-medium">{t('Crop and rotate')}</h2>
			<button type="button" class="h-9 rounded-md bg-accent px-4 font-medium text-accent-fg disabled:opacity-40" disabled={saving || !size || (turns === 0 && isWhole(crop))} onclick={save}>{saving ? t('Saving…') : t('Save')}</button>
		</header>
		<!-- svelte-ignore a11y_no_static_element_interactions -->
		<div class="min-h-0 flex-1 touch-none p-8 select-none" style:cursor onpointerdown={down} onpointermove={move} onpointerup={up} onpointercancel={up}>
			<div class="grid h-full w-full place-items-center" bind:contentRect={room}>
				{#if failed}
					<p class="text-white/60">{t('No preview available')}</p>
				{:else}
					<div bind:this={box} class="relative" style:width="{fit?.w ?? 0}px" style:height="{fit?.h ?? 0}px">
						<img
							src={url}
							alt={node.name}
							draggable="false"
							class="absolute top-1/2 left-1/2 max-w-none"
							style="width: {(turns % 2 ? fit?.h : fit?.w) ?? 0}px; height: {(turns % 2 ? fit?.w : fit?.h) ?? 0}px; transform: translate(-50%, -50%) rotate({turns * 90}deg)"
							onload={(e) => { const i = e.currentTarget as HTMLImageElement; size = { w: i.naturalWidth, h: i.naturalHeight }; }}
							onerror={() => (failed = true)}
						/>
						{#if fit}
							<div class="pointer-events-none absolute inset-0 overflow-hidden">
								<!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
								<div role="group" aria-label={t('Crop')} tabindex="0" onkeydown={key} class="frame absolute border-2 border-white" style="left: {crop.x * 100}%; top: {crop.y * 100}%; width: {crop.w * 100}%; height: {crop.h * 100}%">
									{#each ['left-1/3', 'left-2/3'] as at (at)}<span class={['absolute inset-y-0 w-px bg-white/40', at]}></span>{/each}
									{#each ['top-1/3', 'top-2/3'] as at (at)}<span class={['absolute inset-x-0 h-px bg-white/40', at]}></span>{/each}
									{#each ['top-0 left-0 border-t-4 border-l-4', 'top-0 right-0 border-t-4 border-r-4', 'bottom-0 left-0 border-b-4 border-l-4', 'right-0 bottom-0 border-r-4 border-b-4'] as at (at)}<span class={['absolute size-5 border-white', at]}></span>{/each}
								</div>
							</div>
						{/if}
					</div>
				{/if}
			</div>
		</div>
		<footer class="flex h-16 shrink-0 items-center gap-1 overflow-x-auto border-t border-white/10 px-3 sm:justify-center">
			<button type="button" class="grid size-10 shrink-0 place-items-center rounded-md hover:bg-white/10 disabled:opacity-40" aria-label={t('Rotate')} title={t('Rotate')} disabled={!size || saving} onclick={turn}><RotateCw size={18} /></button>
			{#each shapes as [name, s] (name)}
				<button type="button" class={['h-10 shrink-0 rounded-md px-3 hover:bg-white/10 disabled:opacity-40', String(shape) === String(s) ? 'bg-white/15 font-medium' : 'text-white/70']} aria-pressed={String(shape) === String(s)} disabled={!size || saving} onclick={() => choose(s)}>{name}</button>
			{/each}
		</footer>
	</div>
</dialog>

<style>
	.frame {
		box-shadow: 0 0 0 9999px rgb(0 0 0 / 0.6);
	}
</style>
