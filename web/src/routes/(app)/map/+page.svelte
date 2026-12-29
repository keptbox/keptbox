<script lang="ts">
	import { FolderCog, Map as MapIcon, MapPin, Minus, Plus, Satellite } from '@lucide/svelte';
	import { page } from '$app/state';
	import { SvelteMap } from 'svelte/reactivity';
	import { confirm } from '#lib/components/Dialog.svelte';
	import { onMount } from 'svelte';
	import { api, type Node, type PhotoPlace } from '#lib/api.ts';
	import { chooseMapTiles, chooseSatellite, mapTilesChosen, satelliteAsked, satelliteChosen } from '#lib/maptiles.ts';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import Unloaded from '#lib/components/Unloaded.svelte';
	import Viewer from '#lib/components/Viewer.svelte';
	import ExcludedFolders from '#lib/components/ExcludedFolders.svelte';
	import { locale, t } from '#lib/i18n/index.svelte.ts';
	import { dates } from '#lib/components/FileList.svelte';
	import { byDay } from '#lib/days.ts';
	import { PanelRightClose, PanelRightOpen, X } from '@lucide/svelte';
	import { toasts } from '#lib/toast.svelte.ts';

	const TILE = 256;

	let tiles = $state(mapTilesChosen()); // nothing goes to the tile server before this
	let places = $state<PhotoPlace[] | null>(null);
	let failed = $state<unknown>(null); // why there are no places to show
	const MAX_ZOOM = 20;
	let zoom = $state(3);
	let center = $state({ x: 0.5, y: 0.5 }); // on the world, 0 to 1
	let box = $state<HTMLDivElement>();
	let width = $state(800);
	let height = $state(600);
	let viewerId = $state<string | null>(null);
	// The place chosen: its photos the newest first (the server's order), the details of each as they come.
	let place = $state<PhotoPlace[] | null>(null);
	const known = new SvelteMap<string, Node>();
	// By day, newest first, as the panel shows them (K1101): the viewer goes through them in that order too.
	const placeDays = $derived(byDay(place ? place.flatMap((p) => known.get(p.id) ?? []) : [], (n) => n.taken_at ?? n.mtime));
	const viewing = $derived(placeDays.flatMap((d) => d.items));
	let satellite = $state(satelliteChosen());

	async function toggleSatellite() {
		if (!satellite && !satelliteAsked()) {
			const ok = await confirm({
				title: t('Satellite pictures'),
				body: t('They come from Esri. Your photos stay here, but Esri sees your address and the areas you look at.'),
				confirm: t('Show them')
			});
			if (!ok) return;
		}
		satellite = !satellite;
		chooseSatellite(satellite);
	}

	const tileUrl = (z: number, x: number, y: number) =>
		satellite ? `https://server.arcgisonline.com/ArcGIS/rest/services/World_Imagery/MapServer/tile/${z}/${y}/${x}` : `https://tile.openstreetmap.org/${z}/${x}/${y}.png`;

	// Far out a dot is larger, as there is room; coming closer it shrinks, so the map shows (K817).
	const dotSize = $derived(Math.round(Math.max(44, Math.min(68, 68 - (zoom - 4) * 2.4))));

	const mercator = (p: Pick<PhotoPlace, 'lat' | 'lon'>) => {
		const s = Math.sin((Math.max(-85.051129, Math.min(85.051129, p.lat)) * Math.PI) / 180);
		return { x: (p.lon + 180) / 360, y: 0.5 - Math.log((1 + s) / (1 - s)) / (4 * Math.PI) };
	};

	const focus = $derived.by(() => {
		const lat = page.url.searchParams.get('lat'), lon = page.url.searchParams.get('lon');
		if (!lat?.trim() || !lon?.trim() || !(Math.abs(Number(lat)) <= 90 && Math.abs(Number(lon)) <= 180)) return null;
		return mercator({ lat: Number(lat), lon: Number(lon) });
	});
	$effect(() => {
		if (focus) {
			cancelAnimationFrame(gliding);
			closePlace();
			center = focus;
			zoom = 15;
		}
	});

	// zoom moves smoothly; the tiles come in whole levels, drawn larger or smaller to fit. The level
	// below is drawn under them, so a level whose tiles are still on their way shows no holes.
	const world = $derived(TILE * 2 ** zoom);
	const screen = (w: { x: number; y: number }) => ({ x: (w.x - center.x) * world + width / 2, y: (w.y - center.y) * world + height / 2 });

	function tilesAt(z: number) {
		const out: { key: string; url: string; left: number; top: number; width: number; height: number }[] = [];
		if (z < 0) return out;
		const n = 2 ** z, size = TILE * 2 ** (zoom - z), full = size * n;
		const first = { x: Math.floor((center.x * full - width / 2) / size), y: Math.floor((center.y * full - height / 2) / size) };
		const last = { x: Math.floor((center.x * full + width / 2) / size), y: Math.floor((center.y * full + height / 2) / size) };
		for (let y = Math.max(0, first.y); y <= Math.min(n - 1, last.y); y++) {
			for (let x = first.x; x <= last.x; x++) {
				const wrapped = ((x % n) + n) % n;
				// Edges on whole pixels, each tile up to the next one's edge: no seams, and none of the
				// shimmer of tiles drawn at fractions of a pixel while the map moves (K727).
				const edge = (i: number, c: number, half: number) => Math.round(i * size - c * full + half);
				const left = edge(x, center.x, width / 2), top = edge(y, center.y, height / 2);
				out.push({ key: `${satellite ? 's' : 'm'}${z}/${x}/${y}`, url: tileUrl(z, wrapped, y), left, top, width: edge(x + 1, center.x, width / 2) - left, height: edge(y + 1, center.y, height / 2) - top });
			}
		}
		return out;
	}

	// Tiles to level 19, OpenStreetMap's last; the view one closer still, that level's tiles drawn larger (K1302).
	const level = $derived(Math.max(1, Math.min(19, Math.round(zoom))));
	const grid = $derived([...tilesAt(level - 1), ...tilesAt(level)]);

	// Zooms so that the point under (sx, sy) on screen stays where it is.
	function zoomAround(next: number, sx = width / 2, sy = height / 2) {
		next = Math.max(1, Math.min(MAX_ZOOM, next));
		const before = TILE * 2 ** zoom, after = TILE * 2 ** next;
		const wx = center.x + (sx - width / 2) / before, wy = center.y + (sy - height / 2) / before;
		center = { x: wx - (sx - width / 2) / after, y: Math.max(0, Math.min(1, wy - (sy - height / 2) / after)) };
		zoom = next;
	}

	let gliding = 0;
	// A short glide to a zoom, and to a centre if one is given: steps feel like jumps.
	function glide(to: number, around?: { x: number; y: number }, toCenter?: { x: number; y: number }) {
		cancelAnimationFrame(gliding);
		const from = zoom, start = performance.now(), c0 = center;
		const step = (now: number) => {
			const k = Math.min(1, (now - start) / 260), ease = 1 - (1 - k) ** 3;
			if (toCenter) {
				center = { x: c0.x + (toCenter.x - c0.x) * ease, y: c0.y + (toCenter.y - c0.y) * ease };
				zoom = from + (to - from) * ease;
			} else zoomAround(from + (to - from) * ease, around?.x, around?.y);
			if (k < 1) gliding = requestAnimationFrame(step);
		};
		gliding = requestAnimationFrame(step);
	}

	// Photos close together are one dot, with their number. They are grouped on a grid fixed to the world,
	// one per whole zoom level, and each dot sits at the middle of its photos, as in the app (K727): a grid
	// fixed to the screen moved under the photos as the map moved, and the dots jumped with every drag.
	const worldOf = $derived((places ?? []).map((p) => ({ p, w: mercator(p) })));
	const dots = $derived.by(() => {
		const step = 64 / (TILE * 2 ** Math.floor(zoom)); // a cell, in world units, at this whole level
		const cells = new Map<string, { x: number; y: number; items: PhotoPlace[] }>();
		for (const { p, w } of worldOf) {
			const key = `${Math.floor(w.x / step)}:${Math.floor(w.y / step)}`;
			const cell = cells.get(key);
			if (cell) {
				cell.x += w.x;
				cell.y += w.y;
				cell.items.push(p);
			} else cells.set(key, { x: w.x, y: w.y, items: [p] });
		}
		const out: { x: number; y: number; items: PhotoPlace[] }[] = [];
		for (const c of cells.values()) {
			const at = screen({ x: c.x / c.items.length, y: c.y / c.items.length });
			if (at.x < -40 || at.y < -40 || at.x > width + 40 || at.y > height + 40) continue;
			out.push({ ...at, items: c.items });
		}
		return out;
	});

	// One click opens the place beside the map (E4, K1017): its photos day by day, every one there at once
	// by its picture, their details coming behind a few at a time. A photo opens where the map was, the place
	// staying beside it; Full screen takes it over everything, and closing that comes back here (K1731).
	let opened = 0; // which opening is the latest: a slow answer for a place left must not fill it
	async function open(items: PhotoPlace[]) {
		const mine = ++opened;
		known.clear();
		viewerId = null;
		place = items;
		for (let i = 0; i < items.length && mine === opened; i += 24) {
			const part = items.slice(i, i + 24).filter((p) => !known.has(p.id));
			const found = await Promise.allSettled(part.map((p) => api.node(p.id)));
			if (mine !== opened) return;
			for (const f of found) if (f.status === 'fulfilled') known.set(f.value.id, f.value);
		}
	}
	// One whose details have not come yet is fetched first.
	async function view(id: string) {
		if (!known.has(id)) {
			try {
				known.set(id, await api.node(id));
			} catch (e) {
				toasts.error(e);
				return;
			}
		}
		viewerId = id;
	}
	function closePlace() {
		viewerId = null;
		full = false;
		place = null;
		folded = false;
		opened++;
	}
	// Wide: the place beside the map, the photo in the map's room. Narrow: the place over the map, the photo
	// over everything, as in the app.
	let wide = $state(true);
	// The place's photos folded to a strip, for a photo across the screen (K1130).
	let folded = $state(false);
	let full = $state(false); // the photo over everything, asked for with Full screen (K1731)
	// The panel's width, dragged by its edge (K1301): from one column of photos to most of the screen;
	// remembered. null: its own width, 42%.
	const read = () => {
		try {
			return Number(localStorage.getItem('kept-map-panel')) || null;
		} catch {
			return null;
		}
	};
	let panelWidth = $state<number | null>(read());
	const PANEL_MIN = 150;
	function resize(e: PointerEvent) {
		const handle = e.currentTarget as HTMLElement;
		const aside = handle.parentElement!;
		const right = aside.getBoundingClientRect().right;
		const max = Math.max(PANEL_MIN, window.innerWidth * 0.7);
		handle.setPointerCapture(e.pointerId);
		const move = (m: PointerEvent) => (panelWidth = Math.round(Math.min(max, Math.max(PANEL_MIN, right - m.clientX))));
		const up = () => {
			handle.removeEventListener('pointermove', move);
			handle.removeEventListener('pointerup', up);
			try {
				if (panelWidth) localStorage.setItem('kept-map-panel', String(panelWidth));
			} catch {
				/* only a convenience */
			}
		};
		handle.addEventListener('pointermove', move);
		handle.addEventListener('pointerup', up);
	}
	onMount(() => {
		const q = window.matchMedia('(min-width: 900px)');
		wide = q.matches;
		const changed = () => (wide = q.matches);
		q.addEventListener('change', changed);
		return () => q.removeEventListener('change', changed);
	});
	const notYet = $derived(place ? [...new Map(place.filter((p) => !known.has(p.id)).map((p) => [p.id, p])).values()] : []); // each once (K1101)
	const dayName = (d: Date) => dates(locale.current, { weekday: 'short', day: 'numeric', month: 'long', year: 'numeric' }).format(d);
	const when = $derived.by(() => {
		if (!placeDays.length) return '';
		const fmt = (d: Date) => dates(locale.current, { day: 'numeric', month: 'short', year: 'numeric' }).format(d);
		const last = fmt(placeDays[0].day), first = fmt(placeDays.at(-1)!.day);
		return first === last ? last : `${first} – ${last}`;
	});

	function fit() {
		if (focus || !places?.length) return;
		const all = places.map(mercator);
		const xs = all.map((w) => w.x);
		const ys = all.map((w) => w.y);
		const [x0, x1, y0, y1] = [Math.min(...xs), Math.max(...xs), Math.min(...ys), Math.max(...ys)];
		center = { x: (x0 + x1) / 2, y: (y0 + y1) / 2 };
		const span = Math.max(x1 - x0, y1 - y0, 1e-5);
		zoom = Math.max(2, Math.min(15, Math.floor(Math.log2(Math.min(width, height) / TILE / span))));
	}

	// Fingers and the mouse alike: one pointer drags, two pinch around the point between them.
	const pointers = new Map<number, { x: number; y: number }>();
	let pinch: { gap: number; zoom: number } | null = null;

	const local = (e: MouseEvent) => {
		const r = box!.getBoundingClientRect();
		return { x: e.clientX - r.left, y: e.clientY - r.top };
	};
	const gapOf = () => {
		const [a, b] = [...pointers.values()];
		return Math.hypot(a.x - b.x, a.y - b.y) || 1;
	};

	function down(e: PointerEvent) {
		if ((e.target as HTMLElement).closest('button')) return;
		cancelAnimationFrame(gliding);
		pointers.set(e.pointerId, local(e));
		box?.setPointerCapture(e.pointerId);
		pinch = pointers.size === 2 ? { gap: gapOf(), zoom } : null;
	}

	function move(e: PointerEvent) {
		const was = pointers.get(e.pointerId);
		if (!was) return;
		const now = local(e);
		pointers.set(e.pointerId, now);
		if (pinch && pointers.size === 2) {
			const [a, b] = [...pointers.values()];
			// The middle moves with the fingers, then the zoom happens around it.
			center = { x: center.x - (now.x - was.x) / 2 / world, y: Math.max(0, Math.min(1, center.y - (now.y - was.y) / 2 / world)) };
			zoomAround(pinch.zoom + Math.log2(gapOf() / pinch.gap), (a.x + b.x) / 2, (a.y + b.y) / 2);
		} else if (pointers.size === 1) {
			center = { x: center.x - (now.x - was.x) / world, y: Math.max(0, Math.min(1, center.y - (now.y - was.y) / world)) };
		}
	}

	function up(e: PointerEvent) {
		pointers.delete(e.pointerId);
		pinch = null;
	}

	// A mouse wheel gives big steps, a touchpad many small ones: both by how far they turned.
	function wheel(e: WheelEvent) {
		e.preventDefault();
		cancelAnimationFrame(gliding);
		const lines = e.deltaMode === 1 ? 40 : e.deltaMode === 2 ? 400 : 1;
		const at = local(e);
		zoomAround(zoom - Math.max(-1, Math.min(1, (e.deltaY * lines) / 300)), at.x, at.y);
	}

	function allow() {
		chooseMapTiles(true);
		tiles = true;
	}

	function loadPlaces() {
		return api.photoPlaces().then(
			(found) => {
				places = found;
				failed = null;
				requestAnimationFrame(fit);
			},
			(e) => {
				if (places || focus) toasts.error(e);
				else failed = e;
			}
		);
	}
	onMount(() => void loadPlaces());
	let excluding = $state(false);
</script>

<svelte:head><title>{t('Map')} · KeptBox</title></svelte:head>

<div class="flex h-14 shrink-0 items-center gap-2 px-4 md:px-6">
	<h1 class="me-auto truncate text-lg font-semibold tracking-tight">{t('Map')}</h1>
	<!-- The Photos page's one list of folders left out, the map's too (K1704, K1708). -->
	<button type="button" aria-label={t('Choose folders')} title={t('Choose folders')} class="grid size-9 place-items-center rounded-md text-muted hover:bg-hover hover:text-fg" onclick={() => (excluding = true)}><FolderCog size={18} /></button>
</div>
{#if excluding}<ExcludedFolders kind="media" label={t('Photos')} onclose={() => (excluding = false)} onchanged={loadPlaces} />{/if}

{#if failed && !focus}
	<Unloaded why={failed} again={loadPlaces} />
{:else if !focus && places && places.length === 0}
	<EmptyState icon={MapIcon} title={t('No photos with a place yet')} body={t('Photos taken with location on show up here. It may take a few minutes after they arrive.')} />
{:else if !tiles}
	<div class="mx-4 max-w-xl space-y-3 md:mx-6">
		<p class="text-muted">{t('The map comes from OpenStreetMap, which sees the areas you look at. Your photos stay here.')}</p>
		<button type="button" class="h-10 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover" onclick={allow}>{t('Show the map')}</button>
	</div>
{:else}
	<div class="mx-4 mb-4 flex min-h-80 flex-1 overflow-hidden rounded-lg border border-line md:mx-6"> <!-- the room left under the header, now the tabs are gone (K1729) -->
	<div class="relative min-w-0 flex-1">
	<!-- svelte-ignore a11y_no_static_element_interactions -->
	<div
		bind:this={box}
		bind:clientWidth={width}
		bind:clientHeight={height}
		class="relative h-full touch-none overflow-hidden bg-subtle select-none"
		onpointerdown={down}
		onpointermove={move}
		onpointerup={up}
		onpointercancel={up}
		onwheel={wheel}
		ondblclick={(e) => glide(Math.min(MAX_ZOOM, zoom + 1), local(e))}
	>
		{#each grid as tile (tile.key)}
			<img src={tile.url} alt="" draggable="false" referrerpolicy="origin" class="absolute max-w-none" style="left: {tile.left}px; top: {tile.top}px; width: {tile.width}px; height: {tile.height}px" />
		{/each}
		{#each dots as dot (dot.items[0].id)}
			<button
				type="button"
				aria-label={t('{n} photos here', { n: dot.items.length })}
				class="absolute grid -translate-x-1/2 -translate-y-1/2 place-items-center overflow-hidden rounded-full border-2 border-white bg-accent font-semibold text-accent-fg shadow-pop"
				style="left: {dot.x}px; top: {dot.y}px; width: {dotSize}px; height: {dotSize}px"
				onclick={() => open(dot.items)}
			>
				<img src={`/api/v1/nodes/${dot.items[0].id}/thumbnail?size=256&v=${dot.items[0].rev}`} alt="" draggable="false" class="absolute inset-0 size-full object-cover" />
				{#if dot.items.length > 1}<span class="relative rounded bg-black/55 px-1 text-xs text-white">{dot.items.length}</span>{/if}
			</button>
		{/each}
		{#if focus}
			{@const pin = screen(focus)}
			<span class="pointer-events-none absolute -translate-x-1/2 -translate-y-full text-accent" style:left={`${pin.x}px`} style:top={`${pin.y}px`} role="img" aria-label={t('Photo location')}>
				<MapPin size={28} class="fill-bg" />
			</span>
		{/if}
		<button
			type="button"
			aria-pressed={satellite}
			class={['absolute start-3 top-3 flex h-10 items-center gap-2 rounded-md border border-line px-3 text-sm font-medium hover:bg-hover', satellite ? 'bg-accent text-accent-fg hover:bg-accent-hover' : 'bg-bg']}
			onclick={toggleSatellite}
		>
			<Satellite size={16} /> {t('Satellite')}
		</button>
		<div class="absolute end-3 top-3 flex flex-col gap-1">
			<button type="button" aria-label={t('Zoom in')} class="grid size-10 place-items-center rounded-md border border-line bg-bg hover:bg-hover" onclick={() => glide(Math.min(MAX_ZOOM, Math.round(zoom) + 1))}><Plus size={18} /></button>
			<button type="button" aria-label={t('Zoom out')} class="grid size-10 place-items-center rounded-md border border-line bg-bg hover:bg-hover" onclick={() => glide(Math.max(1, Math.round(zoom) - 1))}><Minus size={18} /></button>
		</div>
		{#if satellite}
			<p class="absolute end-1 bottom-1 rounded bg-bg/80 px-1 text-[11px] text-muted">© Esri, Maxar, Earthstar Geographics</p>
		{:else}
			<p class="absolute end-1 bottom-1 rounded bg-bg/80 px-1 text-[11px] text-muted">© <a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noreferrer" class="underline">OpenStreetMap</a></p>
		{/if}
	</div>
	{#if viewerId && wide && !full}
		<Viewer inline reveal files={viewing} id={viewerId} onclose={() => (viewerId = null)} onnavigate={view} onfullscreen={() => (full = true)} />
	{/if}
	</div>
	{#if place && wide && folded}
		<aside aria-label={t('Photos here')} class="flex w-12 shrink-0 flex-col items-center gap-2 border-s border-line bg-bg py-3" data-folded>
			<button type="button" aria-label={t('Show the photos here')} title={t('Show the photos here')} class="grid size-9 place-items-center rounded-md text-muted hover:bg-hover hover:text-fg" onclick={() => (folded = false)}><PanelRightOpen size={18} /></button>
			<span class="text-xs text-muted tabular-nums [writing-mode:vertical-rl]">{place.length}</span>
		</aside>
	{:else if place}
		<aside aria-label={t('Photos here')} class={wide ? ['relative shrink-0 border-s border-line bg-bg', !panelWidth && 'w-[42%] max-w-[46rem]'] : 'fixed inset-0 z-30 overflow-y-auto bg-bg'} style:width={wide && panelWidth ? `${panelWidth}px` : undefined}>
			{#if wide}
				<!-- Its edge, to drag narrower or wider (K1301); a double click gives back its own width. -->
				<!-- svelte-ignore a11y_no_static_element_interactions -->
				<div class="absolute inset-y-0 -start-1 z-20 w-2 cursor-col-resize touch-none hover:bg-accent/30" title={t('Drag to resize')} data-panel-edge onpointerdown={resize} ondblclick={() => (panelWidth = null)}></div>
			{/if}
			<div class={wide ? 'h-full overflow-y-auto' : 'contents'}>
			<div class="sticky top-0 z-10 flex items-center gap-2 border-b border-line bg-bg px-4 py-3">
				<div class="min-w-0 flex-1">
					<h2 class="font-semibold">{place.length === 1 ? t('1 photo') : t('{n} photos', { n: place.length })}</h2>
					{#if when}<p class="truncate text-xs text-muted">{when}</p>{/if}
				</div>
				{#if wide}<button type="button" aria-label={t('Fold the photos away')} title={t('Fold the photos away')} class="grid size-9 place-items-center rounded-md text-muted hover:bg-hover" onclick={() => (folded = true)}><PanelRightClose size={18} /></button>{/if}
				<button type="button" aria-label={t('Close')} class="grid size-9 place-items-center rounded-md text-muted hover:bg-hover" onclick={closePlace}><X size={18} /></button>
			</div>
			<div class="space-y-3 p-3">
				{#each placeDays as d (d.key)}
					<section aria-label={dayName(d.day)}>
						<h3 class="mb-1.5 text-sm font-semibold text-muted">{dayName(d.day)}</h3>
						<div class={['grid gap-1', wide ? 'grid-cols-[repeat(auto-fill,minmax(7.5rem,1fr))]' : 'grid-cols-3']}>
							{#each d.items as n (n.id)}
								<button type="button" aria-label={t('Open')} aria-current={n.id === viewerId ? 'true' : undefined} class={['aspect-square overflow-hidden rounded bg-subtle', n.id === viewerId && 'ring-3 ring-accent ring-inset']} onclick={() => view(n.id)}>
									<img src={`/api/v1/nodes/${n.id}/thumbnail?size=256&v=${n.rev}`} alt="" loading="lazy" draggable="false" class="size-full object-cover" />
								</button>
							{/each}
						</div>
					</section>
				{/each}
				{#if notYet.length}
					<section aria-label={t('More from this place')}>
						<p class="mb-1.5 flex items-center gap-2 text-xs text-muted" role="status"><span class="size-3 animate-spin rounded-full border border-line border-t-accent"></span>{t('{n} of {total} ready', { n: viewing.length, total: place.length })}</p>
						<div class={['grid gap-1', wide ? 'grid-cols-[repeat(auto-fill,minmax(7.5rem,1fr))]' : 'grid-cols-3']}>
							{#each notYet as p (p.id)}
								<button type="button" aria-label={t('Open')} class="aspect-square overflow-hidden rounded bg-subtle" onclick={() => view(p.id)}>
									<img src={`/api/v1/nodes/${p.id}/thumbnail?size=256&v=${p.rev}`} alt="" loading="lazy" draggable="false" class="size-full object-cover" />
								</button>
							{/each}
						</div>
					</section>
				{/if}
			</div>
			</div>
		</aside>
	{/if}
	</div>
{/if}

<!-- Over everything on a phone, and on a wide screen when Full screen is asked for; closed, it is back
     beside the map with the same photo (K1731). -->
{#if viewerId && (!wide || full)}
	<Viewer reveal files={viewing} id={viewerId} onclose={() => (wide ? (full = false) : (viewerId = null))} onnavigate={view} />
{/if}
