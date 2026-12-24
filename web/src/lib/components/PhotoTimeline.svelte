<script lang="ts" module>
	// Made once: a formatter per row cost half a second in a big library (K1006).
	const dayFormats = new Map<string, Intl.DateTimeFormat>();
	function format(lang: string, style: Intl.DateTimeFormatOptions, key: string) {
		let f = dayFormats.get(lang + key);
		if (!f) dayFormats.set(lang + key, (f = new Intl.DateTimeFormat(lang, style)));
		return f;
	}
</script>

<script lang="ts">
	// The Photos page as the app's (K1018): days, months or years one after another, the newest first, each with its
	// name; pictures in rows as high as chosen, each as wide as it is (the owner, 2026-12-22); days with few photos stand
	// side by side; on the right a handle to go through the years, saying the date while it is held. Where everything
	// stands is worked out first (photo-layout.ts), so the page has its full length at once, only what is near the
	// screen is drawn, and the handle moves it as smoothly as a scroll bar (the owner, 2026-12-23).
	import { locale, t } from '#lib/i18n/index.svelte.ts';
	import { Check, Minus, Play } from '@lucide/svelte';
	import { onDestroy, untrack } from 'svelte';
	import { ownerSource, type FileSource, type Node } from '#lib/api.ts';
	import Thumbnail from './Thumbnail.svelte';
	import { kindOf } from './FileIcon.svelte';
	import { clock } from '#lib/clock.ts';
	import { inSight, itemAt, lastAbove, layOut, placeOf, type Box } from '#lib/photo-layout.ts';
	import { thumbhashRatio } from '#lib/thumbhash.ts';
	import { fileView } from '#lib/view.svelte.ts';

	let {
		items,
		selected = $bindable(new Set<string>()),
		dateOf,
		onopen,
		onmenu,
		reveal = null,
		tile = 7.5,
		source = ownerSource,
		picking = false,
		flat = false
	}: {
		items: Node[];
		selected?: Set<string>;
		dateOf: (n: Node) => number;
		onopen: (n: Node) => void;
		onmenu: (n: Node, x: number, y: number) => void;
		reveal?: string | null;
		tile?: number; // the size chosen (K1129), in rem: the rows' height follows from it
		source?: FileSource; // whose routes the pictures come through: an album's (ADR 0034)
		picking?: boolean; // choosing for something (Add photos): a click chooses, never opens
		flat?: boolean; // one grid in the order given, no days, no rail (K1735)
	} = $props();

	const level = $derived(fileView.photoLevel);
	type Day = { key: string; day: Date; start: number; items: Node[] };
	const days = $derived.by(() => {
		if (flat) return [{ key: 'all', day: new Date(0), start: 0, items }];
		const out: Day[] = [];
		const used = new Set<string>();
		let last = '';
		items.forEach((n, i) => {
			const d = new Date(dateOf(n));
			const day = level === 'year' ? `${d.getFullYear()}` : level === 'month' ? `${d.getFullYear()}-${d.getMonth()}` : `${d.getFullYear()}-${d.getMonth()}-${d.getDate()}`;
			if (last !== day) {
				last = day;
				// A day met again further down (an item with no date taken among dated ones) is a group of its
				// own with a key of its own: the same key twice failed the page with a 500 (K1102).
				let key = day;
				for (let k = 2; used.has(key); k++) key = `${day}#${k}`;
				used.add(key);
				out.push({ key, day: d, start: i, items: [] });
			}
			out.at(-1)!.items.push(n);
		});
		return out;
	});
	const selecting = $derived(picking || selected.size > 0);

	const today = new Date();
	function dayLabel(d: Date) {
		const same = (a: Date, b: Date) => a.toDateString() === b.toDateString();
		if (same(d, today)) return t('Today');
		const y = new Date(today);
		y.setDate(y.getDate() - 1);
		if (same(d, y)) return t('Yesterday');
		return d.getFullYear() === today.getFullYear()
			? format(locale.current, { weekday: 'short', day: 'numeric', month: 'long' }, 'd').format(d)
			: format(locale.current, { weekday: 'short', day: 'numeric', month: 'long', year: 'numeric' }, 'dy').format(d);
	}
	const monthLabel = (d: Date) => format(locale.current, { month: 'long', year: 'numeric' }, 'm').format(d);
	const yearLabel = (d: Date) => format(locale.current, { year: 'numeric' }, 'y').format(d);
	const groupLabel = (d: Date) => (level === 'year' ? yearLabel(d) : level === 'month' ? monthLabel(d) : dayLabel(d));
	// What the rail says of a place: as fine as the page is put together, and always with its year.
	const placeLabel = (d: Date) => (level === 'day' ? format(locale.current, { day: 'numeric', month: 'long', year: 'numeric' }, 'p').format(d) : groupLabel(d));

	// The last one chosen or let go: with Shift, everything from there to here goes the same way (K1713, as a
	// hold on the phone).
	let anchor: string | null = null;
	function toggle(n: Node, e?: MouseEvent) {
		const next = new Set(selected);
		const from = anchor ? items.findIndex((x) => x.id === anchor) : -1;
		const to = items.findIndex((x) => x.id === n.id);
		if (e?.shiftKey && from >= 0 && to >= 0) {
			const on = selected.has(anchor!);
			for (const x of items.slice(Math.min(from, to), Math.max(from, to) + 1)) {
				if (on) next.add(x.id);
				else next.delete(x.id);
			}
		} else if (next.has(n.id)) next.delete(n.id);
		else next.add(n.id);
		anchor = n.id;
		selected = next;
	}
	// The circle by a day's name: all of that day, or none of it.
	const chosenOf = (d: Day) => {
		let count = 0;
		if (selected.size) for (const n of d.items) if (selected.has(n.id)) count++;
		return count === 0 ? 'false' : count === d.items.length ? 'true' : 'mixed';
	};
	function toggleDay(d: Day) {
		const next = new Set(selected);
		const all = chosenOf(d) === 'true';
		for (const n of d.items) {
			if (all) next.delete(n.id);
			else next.add(n.id);
		}
		anchor = null;
		selected = next;
	}
	function clickTile(e: MouseEvent, n: Node) {
		if (selecting || e.ctrlKey || e.metaKey || e.shiftKey) toggle(n, e);
		else onopen(n);
	}

	// Where everything stands. Months and years are for looking over, so their pictures are smaller.
	const GAP = 2, BETWEEN = 12, NEAR = 1200;
	const BAR = 56; // the page's bar covers this much of the top
	let field = $state<HTMLElement>();
	let width = $state(0);
	let narrow = $state(false);
	const head = $derived(flat ? 0 : 40);
	const row = $derived(tile * 16 * (narrow ? 0.85 : 1.9) * (flat || level === 'day' ? 1 : level === 'month' ? 0.72 : 0.5));
	let pen: CanvasRenderingContext2D | null | undefined;
	const widths = new Map<string, number>(); // of the names, each measured once
	function labelWidth(text: string) {
		let w = widths.get(text);
		if (w === undefined) {
			if (pen === undefined) {
				pen = document.createElement('canvas').getContext('2d');
				if (pen && field) pen.font = `600 14px ${getComputedStyle(field).fontFamily}`;
			}
			widths.set(text, (w = Math.ceil(pen?.measureText(text).width ?? text.length * 8)));
		}
		return w;
	}
	const ratios = $derived(items.map((n) => thumbhashRatio(n.thumbhash)));
	const plan = $derived(
		layOut(
			// Room for the circle that comes beside the name (2rem) is kept, and a little for the font.
			width ? days.map((d) => ({ start: d.start, count: d.items.length, label: flat ? 0 : labelWidth(groupLabel(d.day)) + 36 })) : [],
			(i) => ratios[i],
			{ width, row, gap: GAP, between: BETWEEN, head }
		)
	);

	// What of it is on the screen, in the plan's own measure.
	let top = $state(0);
	let tall = $state(0);
	let span = $state(1); // how far it scrolls
	let rushing = $state(false); // going by too fast to be looked at: no pictures asked for
	let stirred = $state(false);
	let rest: ReturnType<typeof setTimeout> | undefined, calm: ReturnType<typeof setTimeout> | undefined;
	let main: HTMLElement | null = null;
	// The picture at the top of the screen, and how far above it is: it stays there when the plan changes, for a photo
	// that arrives (ADR 0052), another size, or months in place of days.
	let kept: { id: string; index: number; off: number } | null = null;
	const above = () => (field && main ? field.getBoundingClientRect().top - main.getBoundingClientRect().top + main.scrollTop : 0);
	function look() {
		if (!main || !field) return;
		const start = above(), now = main.scrollTop - start;
		if (Math.abs(now - top) > main.clientHeight * 0.8) {
			rushing = true;
			clearTimeout(calm);
			calm = setTimeout(() => (rushing = false), 90);
		}
		top = now;
		tall = main.clientHeight;
		span = Math.max(1, main.scrollHeight - main.clientHeight - start);
		const eye = now + BAR + head;
		const index = now > 0 && items.length ? itemAt(plan.boxes, eye, head) : -1;
		const at = index < 0 ? null : placeOf(plan.boxes, index, head);
		kept = at && { id: items[index].id, index, off: eye - at.y };
	}
	function scrolled() {
		look();
		stirred = true;
		clearTimeout(rest);
		rest = setTimeout(() => (stirred = false), 1500);
	}
	$effect(() => {
		main = field?.closest('main') ?? null;
		if (!main) return;
		const m = main, phone = matchMedia('(max-width: 640px)');
		const fit = () => {
			narrow = phone.matches;
			look();
		};
		untrack(fit);
		const watch = new ResizeObserver(fit);
		watch.observe(m);
		m.addEventListener('scroll', scrolled, { passive: true });
		const byHand = () => held === null && (aim = null); // the wheel goes before a glide still on its way
		m.addEventListener('wheel', byHand, { passive: true });
		return () => {
			watch.disconnect();
			m.removeEventListener('wheel', byHand);
			m.removeEventListener('scroll', scrolled);
		};
	});
	$effect(() => {
		const { boxes } = plan;
		untrack(() => {
			if (main && kept) {
				let index = items[kept.index]?.id === kept.id ? kept.index : items.findIndex((n) => n.id === kept!.id);
				if (index < 0) index = Math.min(kept.index, items.length - 1);
				const at = placeOf(boxes, index, head);
				if (at) {
					const to = above() + at.y + Math.min(kept.off, at.height) - BAR - head;
					if (Math.abs(main.scrollTop - to) > 1) main.scrollTop = to;
				}
			}
			look();
		});
	});
	$effect(() => {
		if (!reveal || !main) return;
		const index = items.findIndex((n) => n.id === reveal), at = index < 0 ? null : placeOf(plan.boxes, index, head);
		if (at) untrack(() => ((main!.scrollTop = above() + at.y + at.height / 2 - main!.clientHeight / 2), look()));
	});

	type Placed = { n: Node; index: number; x: number; y: number; width: number; height: number };
	/** The pictures of a box that are near the screen, each with its place. */
	function near(b: Box): Placed[] {
		const from = top - NEAR - b.y - head, to = top + tall + NEAR - b.y - head, out: Placed[] = [];
		for (let r = lastAbove(b.rows, from); r < b.rows.length && b.rows[r].y < to; r++) {
			const line = b.rows[r];
			let x = 0;
			for (let i = line.from; i < line.to; i++) {
				const w = ratios[i] * line.height;
				out.push({ n: items[i], index: i, x, y: line.y, width: w, height: line.height });
				x += w + GAP;
			}
		}
		return out;
	}
	const shown = $derived(inSight(plan.boxes, top - NEAR, top + tall + NEAR));

	// The handle: where the list is, as a part of all of it; held, it goes along with the pointer and says the date.
	let rail = $state<HTMLElement>();
	let held = $state<number | null>(null); // the part under the pointer
	const part = (y: number) => Math.min(1, Math.max(0, y / span));
	const fraction = $derived(held ?? part(top));
	const dateAt = (p: number) => {
		const n = items[itemAt(plan.boxes, p * span + BAR + head, head)];
		return n ? new Date(dateOf(n)) : null;
	};
	const years = $derived.by(() => {
		const out: { year: number; part: number }[] = [];
		const seen = new Set<number>(); // a year labelled once, however its days come (K1102)
		for (const b of plan.boxes) {
			const year = days[b.group].day.getFullYear();
			if (seen.has(year)) continue;
			// Too near the last label: tried again at its next day, as before.
			if (!out.length || part(b.y) - out.at(-1)!.part > 0.06) (out.push({ year, part: part(b.y) }), seen.add(year));
		}
		return out;
	});
	// The month starts along the rail as dots, where there is room between them (K1129).
	const months = $derived.by(() => {
		const out: { key: string; part: number }[] = [];
		const seen = new Set<string>(); // a month met again further down is left where it was first (K1102)
		for (const b of plan.boxes) {
			const d = days[b.group].day, key = `${d.getFullYear()}-${d.getMonth()}`;
			if (seen.has(key)) continue;
			seen.add(key);
			if (!out.length || part(b.y) - out.at(-1)!.part > 0.012) out.push({ key, part: part(b.y) });
		}
		return out;
	});
	// Under the pointer, before a press: the date there.
	let hover = $state<number | null>(null);
	function partAt(clientY: number) {
		const box = rail!.getBoundingClientRect();
		return Math.min(1, Math.max(0, (clientY - box.top) / box.height));
	}
	const saying = $derived(held ?? hover);
	const said = $derived.by(() => {
		const d = saying === null ? null : dateAt(saying);
		return d && placeLabel(d);
	});

	// The page glides after the pointer, a part of the way each frame, so that a hand's small steps do not show as jumps.
	let frame = 0;
	const still = typeof matchMedia !== 'undefined' && matchMedia('(prefers-reduced-motion: reduce)').matches;
	let aim: number | null = null;
	function glide() {
		frame = 0;
		if (aim === null || !main) return;
		const to = above() + aim * span, left = to - main.scrollTop;
		if (still || Math.abs(left) < 1) {
			main.scrollTop = to;
			if (held === null) aim = null;
			return;
		}
		main.scrollTop += Math.abs(left) < 3 ? left : left * 0.35;
		frame = requestAnimationFrame(glide);
	}
	function follow(p: number) {
		held = aim = p;
		if (!frame) frame = requestAnimationFrame(glide);
	}
	let grip = 0; // taken by the handle itself, it stays under the pointer where it was taken
	function down(e: PointerEvent) {
		if (e.button !== 0) return;
		(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
		const handle = (e.target as HTMLElement).closest('[data-rail-handle]');
		const p = partAt(e.clientY);
		grip = handle ? fraction - p : 0;
		hover = null;
		if (handle) held = fraction;
		else follow(p);
	}
	function move(e: PointerEvent) {
		if (held !== null) follow(Math.min(1, Math.max(0, partAt(e.clientY) + grip)));
		else if (e.pointerType === 'mouse') hover = partAt(e.clientY);
	}
	const up = () => (held = null);
	onDestroy(() => {
		cancelAnimationFrame(frame);
		clearTimeout(rest);
		clearTimeout(calm);
	});
</script>

<div class={['px-4 pb-24 md:px-6', !flat && 'pe-12 max-sm:pe-6 md:pe-14']}>
	<!-- The browser's own keeping of the place is off: it is kept above, by the picture. -->
	<div bind:this={field} bind:clientWidth={width} class="relative [overflow-anchor:none]" style:height="{plan.height}px">
		{#each shown as b (days[b.group]?.key)}
			{@const d = days[b.group]}
			{#if d}
				<section aria-label={flat ? t('Photos') : groupLabel(d.day)} class="group/day absolute" style:inset-inline-start="{b.x}px" style:top="{b.y}px" style:width="{b.width}px" style:height="{b.height}px">
					{#if !flat}
						{@const chosen = chosenOf(d)}
						<!-- The circle comes where the name stood, which moves over: room for both is kept, so nothing below moves. -->
						<!-- Under the page's own bar, or that of what is chosen: both are 3.5rem high. -->
						<div class="sticky top-14 z-10 flex h-10 items-center bg-bg/95 backdrop-blur">
							<button
								type="button"
								role="checkbox"
								aria-checked={chosen}
								aria-label={t('Select all of {day}', { day: groupLabel(d.day) })}
								class={['peer absolute start-0 grid size-6 place-items-center rounded-full border-2 outline-none transition-opacity focus-visible:pointer-events-auto focus-visible:opacity-100 focus-visible:ring-2 focus-visible:ring-focus', chosen === 'false' ? 'border-line-strong' : 'border-accent bg-accent', selecting ? 'opacity-100' : 'pointer-events-none opacity-0 group-hover/day:pointer-events-auto group-hover/day:opacity-100']}
								onclick={() => toggleDay(d)}
							>
								{#if chosen === 'true'}<Check size={14} class="text-white" />{:else if chosen === 'mixed'}<Minus size={14} class="text-white" />{/if}
							</button>
							<h2 data-day={d.key} class={['text-sm font-semibold whitespace-nowrap transition-transform duration-200 peer-focus-visible:translate-x-8 motion-reduce:transition-none rtl:peer-focus-visible:-translate-x-8', selecting ? 'translate-x-8 rtl:-translate-x-8' : 'group-hover/day:translate-x-8 rtl:group-hover/day:-translate-x-8']}>{groupLabel(d.day)}</h2>
						</div>
					{/if}
					<div class="relative" data-photo-grid style:height="{b.height - head}px">
						{#each near(b) as p (p.n.id)}
							{@const n = p.n}
							<div
								role="button"
								tabindex="0"
								aria-label={n.name}
								data-node={n.id}
								style:inset-inline-start="{p.x}px"
								style:top="{p.y}px"
								style:width="{p.width}px"
								style:height="{p.height}px"
								class={['group absolute cursor-pointer overflow-hidden bg-subtle outline-none focus-visible:ring-2 focus-visible:ring-focus', selected.has(n.id) && 'ring-4 ring-accent ring-inset']}
								onclick={(e) => clickTile(e, n)}
								onkeydown={(e) => (e.key === 'Enter' || e.key === ' ') && (e.preventDefault(), picking ? toggle(n) : onopen(n))}
								oncontextmenu={(e) => (e.preventDefault(), onmenu(n, e.clientX, e.clientY))}
							>
								<span class="sr-only">{n.name}</span>
								{#if !rushing}<Thumbnail entry={n} {source} sizes="{Math.ceil(p.width / 40) * 40}px" class="absolute inset-0 size-full object-cover" />{/if}
								{#if kindOf(n.name) === 'video'}<span class="pointer-events-none absolute end-1.5 top-1.5 flex h-5 min-w-5 items-center justify-center gap-1 rounded-full bg-black/55 px-1.5 text-[11px] font-medium text-white tabular-nums">{#if n.duration_ms}<span data-duration>{clock(n.duration_ms)}</span>{/if}<Play size={10} fill="currentColor" /></span>{/if}
								<button
									type="button"
									role="checkbox"
									aria-checked={selected.has(n.id)}
									aria-label={t('Select {name}', { name: n.name })}
									class={['absolute start-1.5 top-1.5 grid size-6 place-items-center rounded-full border-2 border-white transition-opacity', selected.has(n.id) ? 'bg-accent opacity-100' : 'bg-black/30 opacity-0 group-hover:opacity-100', selecting && 'opacity-100']}
									onclick={(e) => (e.stopPropagation(), toggle(n, e))}
								>
									{#if selected.has(n.id)}<Check size={14} class="text-white" />{/if}
								</button>
							</div>
						{/each}
					</div>
				</section>
			{/if}
		{/each}
	</div>

	{#if items.length > 60 && !flat}
		<!-- svelte-ignore a11y_no_static_element_interactions -->
		<div
			bind:this={rail}
			class="group/rail fixed end-1 top-28 bottom-6 z-20 w-12 cursor-row-resize touch-none select-none max-sm:w-8"
			aria-label={t('Go to a date')}
			data-rail
			onpointerdown={down}
			onpointermove={move}
			onpointerup={up}
			onpointercancel={up}
			onlostpointercapture={up}
			onpointerleave={() => (hover = null)}
		>
			<!-- The years always there, the months as dots, as dots (K1129); on a phone only while used. -->
			{#each months as m (m.key)}
				<span class="pointer-events-none absolute end-1 size-1 -translate-y-1/2 rounded-full bg-line-strong max-sm:hidden" style:top="{m.part * 100}%"></span>
			{/each}
			{#each years as y (y.year)}
				<span class={['pointer-events-none absolute end-3 -translate-y-1/2 text-[10px] font-medium text-muted transition-opacity tabular-nums', held !== null || stirred ? 'opacity-100' : 'opacity-0 sm:opacity-80']} style:top="{y.part * 100}%" data-rail-year>{y.year}</span>
			{/each}
			{#if hover !== null && held === null}<span class="pointer-events-none absolute end-0 h-px w-full bg-accent" style:top="{hover * 100}%"></span>{/if}
			<span class="absolute end-0 grid h-12 w-5 -translate-y-1/2 cursor-grab place-items-center justify-items-end active:cursor-grabbing" style:top="{fraction * 100}%" data-rail-handle>
				<span class={['h-10 rounded-full transition-[opacity,width]', held !== null ? 'w-2.5 bg-accent' : 'w-2 bg-faint', held !== null || stirred ? 'opacity-100' : 'opacity-40']}></span>
			</span>
			{#if said && saying !== null}
				<span class="pointer-events-none absolute end-12 -translate-y-1/2 rounded-lg border border-line bg-bg px-3 py-1.5 text-sm font-medium whitespace-nowrap shadow-pop" style:top="{saying * 100}%" role={held !== null ? 'status' : undefined} data-rail-hover>{said}</span>
			{/if}
		</div>
	{/if}
</div>
