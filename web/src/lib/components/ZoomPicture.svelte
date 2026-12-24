<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import { Expand, Maximize, Minimize, Printer, ZoomIn, ZoomOut } from '@lucide/svelte';

	// A picture to look at closely: the wheel, a pinch or the bar zoom by steps around the point under the
	// mouse; dragging moves it once it is larger than the screen; a double click goes to 2.5× there and
	// back. The original comes in only once it is zoomed. The bar lies over the picture, small, and goes
	// with the viewer's own bar: the picture keeps the whole screen.
	let {
		fit,
		full,
		name,
		turns = 0,
		film = null,
		onfilmend,
		away = false,
		onclick,
		onerror,
		onzoom,
		onfullscreen
	}: { fit: string; full: string; name: string; turns?: number; film?: string | null; onfilmend?: (failed: boolean) => void; away?: boolean; onclick?: (e: MouseEvent) => void; onerror?: () => void; onzoom?: (zoomed: boolean) => void; onfullscreen?: () => void } = $props(); // onfullscreen: the viewer over everything, beside the map (K1731)

	const MAX = 8;
	let scale = $state(1);
	let x = $state(0);
	let y = $state(0);
	let box = $state<HTMLDivElement>();
	let width = $state(0);
	let height = $state(0);
	// Lying on its side it fits the room the other way round: as wide as that is high, about the same middle.
	const side = $derived(turns % 2 ? `position: absolute; max-width: none; width: ${height}px; height: ${width}px; left: ${(width - height) / 2}px; top: ${(height - width) / 2}px;` : '');
	let sharp = $state(false);
	let wide = $state(false); // the browser's full screen
	const zoomed = $derived(scale > 1.001);

	$effect(() => {
		if (zoomed) sharp = true;
		onzoom?.(zoomed); // a swipe then moves the picture, not to the next one
	});

	// Another picture starts as it should: whole.
	$effect(() => {
		void fit;
		void turns; // and one that was turned
		scale = 1;
		x = 0;
		y = 0;
		sharp = false;
	});

	function clampPan() {
		if (!box) return;
		const r = box.getBoundingClientRect();
		const mx = ((scale - 1) * r.width) / 2, my = ((scale - 1) * r.height) / 2;
		x = Math.max(-mx, Math.min(mx, x));
		y = Math.max(-my, Math.min(my, y));
	}

	/** To [next], the point at (cx, cy) on the screen staying where it is. */
	function zoomTo(next: number, cx?: number, cy?: number) {
		if (!box) return;
		next = Math.max(1, Math.min(MAX, next));
		const r = box.getBoundingClientRect();
		const px = (cx ?? r.left + r.width / 2) - r.left - r.width / 2;
		const py = (cy ?? r.top + r.height / 2) - r.top - r.height / 2;
		x = px - ((px - x) * next) / scale;
		y = py - ((py - y) * next) / scale;
		scale = next;
		if (scale <= 1.001) {
			scale = 1;
			x = 0;
			y = 0;
		}
		clampPan();
	}

	const STEPS = [1, 1.5, 2, 3, 4, 6, 8];
	const up = () => zoomTo(STEPS.find((s) => s > scale + 0.01) ?? MAX);
	const down = () => zoomTo([...STEPS].reverse().find((s) => s < scale - 0.01) ?? 1);

	function wheel(e: WheelEvent) {
		e.preventDefault();
		// A step at a time, as a mouse wheel goes; a touchpad's small moves add up smoothly.
		zoomTo(scale * Math.exp(-Math.max(-60, Math.min(60, e.deltaY)) * 0.004), e.clientX, e.clientY);
	}

	function dblclick(e: MouseEvent) {
		if (zoomed) zoomTo(1);
		else zoomTo(2.5, e.clientX, e.clientY);
	}

	// Moving it with one finger or the mouse, and a pinch with two.
	const pointers = new Map<number, { x: number; y: number }>();
	let pinchFrom = 0, scaleFrom = 1, moved = 0;
	function down_(e: PointerEvent) {
		pointers.set(e.pointerId, { x: e.clientX, y: e.clientY });
		moved = 0;
		if (pointers.size === 2) {
			const [a, b] = [...pointers.values()];
			pinchFrom = Math.hypot(a.x - b.x, a.y - b.y);
			scaleFrom = scale;
		}
		if (zoomed || pointers.size === 2) (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
	}
	function move(e: PointerEvent) {
		const was = pointers.get(e.pointerId);
		if (!was) return;
		pointers.set(e.pointerId, { x: e.clientX, y: e.clientY });
		if (pointers.size === 2) {
			const [a, b] = [...pointers.values()];
			zoomTo((scaleFrom * Math.hypot(a.x - b.x, a.y - b.y)) / Math.max(1, pinchFrom), (a.x + b.x) / 2, (a.y + b.y) / 2);
			return;
		}
		if (!zoomed) return;
		x += e.clientX - was.x;
		y += e.clientY - was.y;
		moved += Math.abs(e.clientX - was.x) + Math.abs(e.clientY - was.y);
		clampPan();
	}
	function up_(e: PointerEvent) {
		pointers.delete(e.pointerId);
	}

	function click(e: MouseEvent) {
		if (moved > 6) return; // the end of a drag, not a click
		onclick?.(e);
	}

	async function fullScreen() {
		if (onfullscreen) return onfullscreen();
		try {
			if (document.fullscreenElement) await document.exitFullscreen();
			else await box?.closest('dialog')?.requestFullscreen();
		} catch {}
	}

	// The picture alone, on a page of its own, printed and gone.
	function print() {
		const frame = document.createElement('iframe');
		frame.style.cssText = 'position:fixed;width:0;height:0;border:0';
		frame.srcdoc = `<!doctype html><title>${name.replace(/[<&]/g, '')}</title><style>@page{margin:0}html,body{margin:0;height:100%}img{width:100%;height:100%;object-fit:contain}</style><img src="${new URL(full, location.href).href}" onload="print()">`;
		document.body.append(frame);
		setTimeout(() => frame.remove(), 60_000);
	}

	const button = 'grid size-9 place-items-center rounded-full text-white/85 hover:bg-white/15 hover:text-white disabled:opacity-35';
</script>

<svelte:document onfullscreenchange={() => (wide = !!document.fullscreenElement)} />

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div
	bind:this={box}
	bind:clientWidth={width}
	bind:clientHeight={height}
	class={['relative h-full w-full touch-none overflow-hidden select-none', zoomed ? 'cursor-grab active:cursor-grabbing' : 'cursor-zoom-in']}
	onwheel={wheel}
	ondblclick={dblclick}
	onpointerdown={down_}
	onpointermove={move}
	onpointerup={up_}
	onpointercancel={up_}
	onclick={click}
>
	<img
		src={sharp ? full : fit}
		alt={name}
		draggable="false"
		class="h-full w-full object-contain will-change-transform"
		style="{side} transform: translate({x}px, {y}px) scale({scale}) rotate({turns * 90}deg)"
		onerror={() => (sharp ? (sharp = false) : onerror?.())}
	/>
	{#if film}
		<!-- The film of a motion photo, once, over its picture: turned and zoomed as that is. -->
		<!-- svelte-ignore a11y_media_has_caption -->
		<video src={film} autoplay playsinline class="pointer-events-none absolute inset-0 h-full w-full object-contain" style="{side} transform: translate({x}px, {y}px) scale({scale}) rotate({turns * 90}deg)" onended={() => onfilmend?.(false)} onerror={() => onfilmend?.(true)}></video>
	{/if}
	<div
		class={['absolute bottom-5 left-1/2 z-10 flex -translate-x-1/2 items-center gap-0.5 rounded-full bg-black/60 p-1 backdrop-blur transition-opacity', away && !zoomed && 'pointer-events-none opacity-0']}
		role="toolbar"
		tabindex="-1"
		aria-label={t('Zoom')}
		onclick={(e) => e.stopPropagation()}
		ondblclick={(e) => e.stopPropagation()}
		onpointerdown={(e) => e.stopPropagation()}
	>
		<button type="button" class={button} aria-label={t('Zoom out')} title={t('Zoom out')} disabled={!zoomed} onclick={down}><ZoomOut size={17} /></button>
		<button type="button" class="h-9 min-w-14 rounded-full px-2 text-sm text-white/85 tabular-nums hover:bg-white/15" title={t('Fit to screen')} onclick={() => zoomTo(1)}>{Math.round(scale * 100)}%</button>
		<button type="button" class={button} aria-label={t('Zoom in')} title={t('Zoom in')} disabled={scale >= MAX} onclick={up}><ZoomIn size={17} /></button>
		<span class="mx-1 h-5 w-px bg-white/20"></span>
		<button type="button" class={button} aria-label={t('Fit to screen')} title={t('Fit to screen')} disabled={!zoomed} onclick={() => zoomTo(1)}><Expand size={16} /></button>
		<button type="button" class={button} aria-label={wide ? t('Exit full screen') : t('Full screen')} title={wide ? t('Exit full screen') : t('Full screen')} onclick={fullScreen}>
			{#if wide}<Minimize size={16} />{:else}<Maximize size={16} />{/if}
		</button>
		<button type="button" class={button} aria-label={t('Print')} title={t('Print')} onclick={print}><Printer size={16} /></button>
	</div>
</div>
