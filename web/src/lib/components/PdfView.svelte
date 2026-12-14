<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import { Minus, Plus } from '@lucide/svelte';
	import { onMount, tick } from 'svelte';
	import type { PDFDocumentLoadingTask, PDFDocumentProxy, RenderTask } from 'pdfjs-dist';

	// Phones cannot show a PDF inside a page, and most download it when told to
	// open it. So the pages are drawn here: only those near the screen, because a
	// long document would not fit in a phone's memory as pictures. Nothing in a PDF
	// runs as code: pages are drawn on a canvas, scripts and forms are not read, and
	// the CSP allows no eval. bytes is for files that are not at an address the
	// page can fetch: the vault's.
	let { url, bytes, onfail, ontap, reading = false }: { url?: string; bytes?: () => Promise<ArrayBuffer>; onfail: () => void; ontap?: () => void; reading?: boolean } = $props();

	// A handle on the right, dragged to go through a long document; it says the page while held.
	let fraction = $state(0);
	let holding = $state(false);
	function moved() {
		if (box) fraction = box.scrollHeight > box.clientHeight ? box.scrollTop / (box.scrollHeight - box.clientHeight) : 0;
	}
	function hold(e: PointerEvent) {
		e.preventDefault();
		e.stopPropagation();
		holding = true;
		(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
	}
	function drag(e: PointerEvent) {
		if (!holding || !box) return;
		const r = box.getBoundingClientRect();
		const f = Math.min(1, Math.max(0, (e.clientY - r.top - 20) / (r.height - 40)));
		box.scrollTop = f * (box.scrollHeight - box.clientHeight);
	}
	// A tap, not a scroll or a pinch, on the pages: tells the viewer, which hides its bar.
	let downAt: { x: number; y: number; t: number } | null = null;
	function down(e: PointerEvent) {
		downAt = { x: e.clientX, y: e.clientY, t: e.timeStamp };
	}
	function up(e: PointerEvent) {
		if (downAt && Math.hypot(e.clientX - downAt.x, e.clientY - downAt.y) < 8 && e.timeStamp - downAt.t < 400) ontap?.();
		downAt = null;
	}

	const maxPixels = 2400; // the width of a page as a picture: more can crash a phone

	let box = $state<HTMLDivElement>();
	let width = $state(0);
	let zoom = $state(1);
	let current = $state(1);
	let ratios = $state<number[]>([]); // height / width of each page, the first one's until drawn
	let doc: PDFDocumentProxy | null = null;
	const near = new Set<number>();
	const drawing = new Map<number, RenderTask>();

	const pageWidth = $derived(Math.max(100, (width - 16) * zoom));

	onMount(() => {
		let task: PDFDocumentLoadingTask | undefined;
		let gone = false;
		(async () => {
			const [pdfjs, worker] = await Promise.all([import('pdfjs-dist'), import('pdfjs-dist/build/pdf.worker.min.mjs?url')]);
			pdfjs.GlobalWorkerOptions.workerSrc = worker.default;
			task = pdfjs.getDocument({
				...(bytes ? { data: await bytes() } : { url: url! }),
				disableFontFace: true, // the CSP allows no fonts from data, so glyphs are drawn as shapes
				disableAutoFetch: true,
				disableStream: true,
				standardFontDataUrl: '/pdfjs/standard_fonts/',
				cMapUrl: '/pdfjs/cmaps/',
				wasmUrl: '/pdfjs/wasm/'
			});
			const opened = await task.promise;
			if (gone) return;
			doc = opened;
			const first = (await opened.getPage(1)).getViewport({ scale: 1 });
			ratios = Array(opened.numPages).fill(first.height / first.width);
		})().catch(() => {
			if (!gone) onfail();
		});
		return () => {
			gone = true;
			for (const r of drawing.values()) r.cancel();
			task?.destroy();
		};
	});

	async function draw(i: number, canvas: HTMLCanvasElement) {
		if (!doc) return;
		drawing.get(i)?.cancel();
		const page = await doc.getPage(i + 1);
		const plain = page.getViewport({ scale: 1 });
		if (ratios[i] !== plain.height / plain.width) ratios[i] = plain.height / plain.width;
		const viewport = page.getViewport({ scale: Math.min(pageWidth * Math.min(devicePixelRatio, 2), maxPixels) / plain.width });
		// Drawn apart and swapped in, so that a page does not go blank while zooming.
		const fresh = document.createElement('canvas');
		fresh.width = Math.ceil(viewport.width);
		fresh.height = Math.ceil(viewport.height);
		const task = page.render({ canvas: fresh, viewport });
		drawing.set(i, task);
		try {
			await task.promise;
			if (!near.has(i)) return;
			canvas.width = fresh.width;
			canvas.height = fresh.height;
			canvas.getContext('2d')?.drawImage(fresh, 0, 0);
		} catch {
			// Cancelled: the page left the screen, or the zoom changed.
		} finally {
			if (drawing.get(i) === task) drawing.delete(i);
		}
	}

	// Draws a page once it comes near the screen, and lets go of it when far away.
	function follow(el: HTMLElement, i: number) {
		const canvas = el.querySelector('canvas')!;
		const watcher = new IntersectionObserver(
			([entry]) => {
				if (entry.isIntersecting) {
					near.add(i);
					draw(i, canvas);
				} else {
					near.delete(i);
					drawing.get(i)?.cancel();
					canvas.width = canvas.height = 0;
				}
			},
			{ root: box, rootMargin: '100% 0px' }
		);
		watcher.observe(el);
		return { destroy: () => (near.delete(i), watcher.disconnect()) };
	}

	// A new size: what is near the screen is drawn again.
	$effect(() => {
		pageWidth;
		for (const i of near) {
			const canvas = box?.querySelector<HTMLCanvasElement>(`[data-page="${i}"] canvas`);
			if (canvas) draw(i, canvas);
		}
	});

	function onscroll() {
		moved();
		if (!box) return;
		const middle = box.getBoundingClientRect().top + box.clientHeight / 2;
		for (const el of box.querySelectorAll<HTMLElement>('[data-page]')) {
			if (el.getBoundingClientRect().bottom >= middle) {
				current = Number(el.dataset.page) + 1;
				return;
			}
		}
	}

	// Pages grow and shrink around what is being read, which stays on the screen.
	async function setZoom(by: number) {
		const next = Math.min(4, Math.max(1, zoom + by));
		const factor = next / zoom;
		const middle = box ? (box.scrollTop + box.clientHeight / 2) * factor - box.clientHeight / 2 : 0;
		zoom = next;
		await tick();
		box?.scrollTo({ top: middle, left: (box.scrollWidth - box.clientWidth) / 2 });
	}
</script>

<div class="relative h-full w-full">
	<!-- svelte-ignore a11y_no_static_element_interactions -->
	<div bind:this={box} bind:clientWidth={width} {onscroll} onpointerdown={down} onpointerup={up} class="h-full w-full overflow-auto py-2" data-testid="pdf">
		{#if ratios.length === 0}
			<div class="grid h-full place-items-center">
				<div class="size-6 animate-spin rounded-full border-2 border-white/20 border-t-white/70" role="status" aria-label={t('Loading')}></div>
			</div>
		{/if}
		{#each ratios as ratio, i (i)}
			<div use:follow={i} data-page={i} role="img" aria-label={t('Page {n}', { n: i + 1 })} class="mx-auto mb-2 bg-white" style="width: {pageWidth}px; height: {pageWidth * ratio}px">
				<canvas class="size-full"></canvas>
			</div>
		{/each}
	</div>
	{#if ratios.length > 1 && !reading}
		<!-- svelte-ignore a11y_no_static_element_interactions -->
		<div
			class={['absolute end-1 flex h-9 cursor-grab touch-none items-center justify-center rounded-l-full bg-black/75 px-2 text-xs text-white tabular-nums select-none', holding ? 'min-w-20' : 'w-7']}
			style="top: calc(20px + {fraction} * (100% - 40px) - 18px)"
			data-pdf-handle
			onpointerdown={hold}
			onpointermove={drag}
			onpointerup={() => (holding = false)}
			onpointercancel={() => (holding = false)}
		>
			{#if holding}{current} / {ratios.length}{:else}⋮{/if}
		</div>
	{/if}
	{#if ratios.length && !reading}
		<div class="absolute bottom-3 left-1/2 flex -translate-x-1/2 items-center gap-1 rounded-full bg-black/75 px-1 text-white">
			<button type="button" aria-label={t('Zoom out')} disabled={zoom <= 1} class="grid size-11 place-items-center rounded-full hover:bg-white/10 disabled:opacity-30" onclick={() => setZoom(-0.5)}><Minus size={18} /></button>
			<span class="min-w-16 text-center text-xs tabular-nums">{current} / {ratios.length}</span>
			<button type="button" aria-label={t('Zoom in')} disabled={zoom >= 4} class="grid size-11 place-items-center rounded-full hover:bg-white/10 disabled:opacity-30" onclick={() => setZoom(0.5)}><Plus size={18} /></button>
		</div>
	{/if}
</div>
