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
	// The Photos page as the app's (K1018): days one after another, the newest first, each with its date;
	// pictures in a grid, drawn as they come near; on the right a handle to go through the years, saying
	// the month while it is held.
	import { locale, t } from '#lib/i18n/index.svelte.ts';
	import { Check, Play } from '@lucide/svelte';
	import { tick } from 'svelte';
	import { ownerSource, type FileSource, type Node } from '#lib/api.ts';
	import Thumbnail from './Thumbnail.svelte';
	import { kindOf } from './FileIcon.svelte';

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
		tile?: number; // a tile's least width, in rem: the size chosen (K1129)
		source?: FileSource; // whose routes the pictures come through: an album's (ADR 0034)
		picking?: boolean; // choosing for something (Add photos): a click chooses, never opens
		flat?: boolean; // one grid in the order given, no days, no rail (K1735)
	} = $props();

	type Day = { key: string; day: Date; start: number; items: Node[] };
	const days = $derived.by(() => {
		if (flat) return [{ key: 'all', day: new Date(0), start: 0, items }];
		const out: Day[] = [];
		const used = new Set<string>();
		items.forEach((n, i) => {
			const d = new Date(dateOf(n));
			const day = `${d.getFullYear()}-${d.getMonth()}-${d.getDate()}`;
			if (out.at(-1)?.day.toDateString() !== d.toDateString()) {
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

	// Only what has come near the screen is drawn, more as it is scrolled to.
	const STEP = 240;
	let drawn = $state(STEP);
	$effect(() => {
		if (!items.length) drawn = STEP; // another list; a photo that arrived leaves one where one is (ADR 0052)
	});
	$effect(() => {
		if (!reveal) return;
		const at = items.findIndex((n) => n.id === reveal);
		if (at >= drawn) drawn = at + STEP;
	});
	function whenNear(el: HTMLElement) {
		const watcher = new IntersectionObserver(([seen]) => seen.isIntersecting && (drawn += STEP), { root: el.closest('main'), rootMargin: '2500px 0px' });
		watcher.observe(el);
		return { destroy: () => watcher.disconnect() };
	}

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
	function clickTile(e: MouseEvent, n: Node) {
		if (selecting || e.ctrlKey || e.metaKey || e.shiftKey) toggle(n, e);
		else onopen(n);
	}

	// The handle: where the list is, as a part of all of it; held, it goes there and says the month.
	let rail = $state<HTMLElement>();
	let at = $state(0); // the first day in sight
	let held = $state(false);
	let stirred = $state(false);
	let rest: ReturnType<typeof setTimeout> | undefined;
	function seen() {
		const main = rail?.closest('main') ?? document.querySelector('main');
		if (!main) return;
		const top = main.getBoundingClientRect().top + 60;
		const heads = main.querySelectorAll<HTMLElement>('[data-day]');
		let lo = 0, hi = heads.length - 1, found = 0;
		while (lo <= hi) {
			const mid = (lo + hi) >> 1;
			if (heads[mid].getBoundingClientRect().top <= top) (found = mid), (lo = mid + 1);
			else hi = mid - 1;
		}
		at = found;
		stirred = true;
		clearTimeout(rest);
		rest = setTimeout(() => (stirred = false), 1500);
	}
	$effect(() => {
		const main = rail?.closest('main');
		if (!main) return;
		main.addEventListener('scroll', seen, { passive: true });
		return () => main.removeEventListener('scroll', seen);
	});
	const fraction = $derived(items.length ? (days[at]?.start ?? 0) / items.length : 0);
	const years = $derived.by(() => {
		const out: { year: number; part: number }[] = [];
		const seen = new Set<number>(); // a year labelled once, however its days come (K1102)
		for (const d of days) {
			const year = d.day.getFullYear();
			if (seen.has(year) || out.at(-1)?.year === year) continue;
			const part = d.start / Math.max(1, items.length);
			// Too near the last label: tried again at its next day, as before.
			if (!out.length || part - out.at(-1)!.part > 0.06) (out.push({ year, part }), seen.add(year));
		}
		return out;
	});
	// The month starts along the rail as dots, where there is room between them (K1129).
	const months = $derived.by(() => {
		const out: { key: string; part: number }[] = [];
		const seen = new Set<string>(); // a month met again further down is left where it was first (K1102)
		for (const d of days) {
			const key = `${d.day.getFullYear()}-${d.day.getMonth()}`;
			if (seen.has(key)) continue;
			seen.add(key);
			const part = d.start / Math.max(1, items.length);
			if (!out.length || part - out.at(-1)!.part > 0.012) out.push({ key, part });
		}
		return out;
	});
	// Under the pointer, before a press: the month there.
	let hover = $state<{ part: number; label: string } | null>(null);
	function dayAt(clientY: number) {
		if (!rail) return null;
		const box = rail.getBoundingClientRect();
		const part = Math.min(1, Math.max(0, (clientY - box.top) / box.height));
		const index = Math.floor(part * (items.length - 1));
		let i = days.length - 1;
		while (i > 0 && days[i].start > index) i--;
		return { part, i };
	}
	function hovering(e: PointerEvent) {
		if (held || e.pointerType !== 'mouse') return;
		const at = dayAt(e.clientY);
		hover = at && days[at.i] ? { part: at.part, label: monthLabel(days[at.i].day) } : null;
	}

	async function goTo(clientY: number) {
		if (!rail) return;
		const box = rail.getBoundingClientRect();
		const part = Math.min(1, Math.max(0, (clientY - box.top) / box.height));
		const index = Math.floor(part * (items.length - 1));
		let i = days.length - 1;
		while (i > 0 && days[i].start > index) i--;
		const day = days[i];
		if (day.start + day.items.length > drawn) drawn = day.start + day.items.length + STEP;
		at = i;
		await tick();
		document.querySelector(`[data-day="${day.key}"]`)?.scrollIntoView({ block: 'start' });
	}
	function down(e: PointerEvent) {
		held = true;
		(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
		goTo(e.clientY);
	}
	function move(e: PointerEvent) {
		if (held) goTo(e.clientY);
		else hovering(e);
	}
	function up() {
		held = false;
	}
</script>

<div class={['relative pb-24', !flat && 'pe-12 max-sm:pe-6']}>
	{#each days as d (d.key)}
		{#if d.start < drawn}
			<section aria-label={flat ? t('Photos') : dayLabel(d.day)} class="px-4 md:px-6">
				{#if !flat}<h2 data-day={d.key} class="sticky top-0 z-10 bg-bg/95 py-2 text-sm font-semibold backdrop-blur">{dayLabel(d.day)}</h2>{/if}
				<div class="grid gap-0.5 max-sm:grid-cols-3" style:grid-template-columns="repeat(auto-fill, minmax({tile}rem, 1fr))" data-photo-grid>
					{#each d.items as n, j (n.id)}
						{#if d.start + j < drawn}
							<div
								role="button"
								tabindex="0"
								aria-label={n.name}
								data-node={n.id}
								class={['group relative aspect-square cursor-pointer overflow-hidden bg-subtle outline-none focus-visible:ring-2 focus-visible:ring-focus', selected.has(n.id) && 'ring-4 ring-accent ring-inset']}
								onclick={(e) => clickTile(e, n)}
								onkeydown={(e) => (e.key === 'Enter' || e.key === ' ') && (e.preventDefault(), picking ? toggle(n) : onopen(n))}
								oncontextmenu={(e) => (e.preventDefault(), onmenu(n, e.clientX, e.clientY))}
							>
								<span class="sr-only">{n.name}</span>
								<Thumbnail entry={n} {source} sizes="(max-width: 640px) 33vw, 180px" class="absolute inset-0 size-full object-cover" />
								{#if kindOf(n.name) === 'video'}<span class="pointer-events-none absolute end-1.5 top-1.5 grid size-5 place-items-center rounded-full bg-black/55 text-white"><Play size={10} fill="currentColor" /></span>{/if}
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
						{/if}
					{/each}
				</div>
			</section>
		{/if}
	{/each}
	{#if drawn < items.length}<div use:whenNear class="h-px"></div>{/if}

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
			onpointerleave={() => (hover = null)}
		>
			<!-- The years always there, the months as dots, as dots (K1129); on a phone only while used. -->
			{#each months as m (m.key)}
				<span class="pointer-events-none absolute end-1 size-1 -translate-y-1/2 rounded-full bg-line-strong max-sm:hidden" style:top="{m.part * 100}%"></span>
			{/each}
			{#each years as y (y.year)}
				<span class={['pointer-events-none absolute end-3 -translate-y-1/2 text-[10px] font-medium text-muted transition-opacity tabular-nums', held || stirred ? 'opacity-100' : 'opacity-0 sm:opacity-80']} style:top="{y.part * 100}%" data-rail-year>{y.year}</span>
			{/each}
			{#if hover && !held}
				<span class="pointer-events-none absolute end-0 h-px w-full bg-accent" style:top="{hover.part * 100}%"></span>
				<span class="pointer-events-none absolute end-12 -translate-y-1/2 rounded-lg border border-line bg-bg px-2.5 py-1 text-xs font-medium whitespace-nowrap shadow-pop" style:top="{hover.part * 100}%" data-rail-hover>{hover.label}</span>
			{/if}
			<span class={['absolute end-0 h-10 w-2 -translate-y-1/2 rounded-full transition-[opacity,width]', held ? 'w-2.5 bg-accent opacity-100' : 'bg-faint', held || stirred ? 'opacity-100' : 'opacity-40']} style:top="{fraction * 100}%" data-rail-handle></span>
			{#if held && days[at]}
				<span class="pointer-events-none absolute end-6 -translate-y-1/2 rounded-lg border border-line bg-bg px-3 py-1.5 text-sm font-medium whitespace-nowrap shadow-pop" style:top="{fraction * 100}%" role="status">{monthLabel(days[at].day)}</span>
			{/if}
		</div>
	{/if}
</div>
