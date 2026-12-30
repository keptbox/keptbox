<script lang="ts" module>
	import { clock } from '#lib/clock.ts';
	import { locale, t } from '#lib/i18n/index.svelte.ts';
	import type { Node } from '#lib/api.ts';

	const units = ['B', 'KB', 'MB', 'GB', 'TB'];
	// A formatter is costly to make and cheap to use: one of each per language and style, made once (K1006).
	// Making one per row took half a second in a folder of 6000 photos.
	const formatters = new Map<string, Intl.NumberFormat | Intl.DateTimeFormat>();
	function numbers(lang: string, digits: number): Intl.NumberFormat {
		const key = `n${lang}${digits}`;
		let f = formatters.get(key) as Intl.NumberFormat | undefined;
		if (!f) formatters.set(key, (f = new Intl.NumberFormat(lang, { maximumFractionDigits: digits })));
		return f;
	}
	export function dates(lang: string, style: Intl.DateTimeFormatOptions): Intl.DateTimeFormat {
		const key = `d${lang}${JSON.stringify(style)}`;
		let f = formatters.get(key) as Intl.DateTimeFormat | undefined;
		if (!f) formatters.set(key, (f = new Intl.DateTimeFormat(lang, style)));
		return f;
	}
	const TODAY_STYLE: Intl.DateTimeFormatOptions = { hour: '2-digit', minute: '2-digit' };
	const DAY_STYLE: Intl.DateTimeFormatOptions = { day: 'numeric', month: 'short', year: 'numeric' };

	export function formatSize(bytes: number): string {
		if (bytes < 0) return '…'; // a folder's size still being worked out (K902)
		let i = 0;
		let n = bytes;
		while (n >= 1024 && i < units.length - 1) {
			n /= 1024;
			i++;
		}
		// 1.5 GB, 5 GB (not 5.0 GB), 12 GB
		const shown = numbers(locale.current, i > 0 && n < 10 ? 1 : 0).format(n);
		return `${shown} ${units[i]}`;
	}

	export function formatDate(ms: number): string {
		const d = new Date(ms), now = new Date();
		const today = d.getDate() === now.getDate() && d.getMonth() === now.getMonth() && d.getFullYear() === now.getFullYear();
		return dates(locale.current, today ? TODAY_STYLE : DAY_STYLE).format(d);
	}

	/** One of the few things done most, on the row itself on a wide screen. [on]: it is so already (a
	 * heart given), and says so even when the mouse is elsewhere. */
	export type RowAction = { label: string; icon: import('svelte').Component<{ size?: number; class?: string }>; action: () => void; on?: boolean };

	export type ListEvents = {
		onopen?: (n: Node) => void;
		onmenu?: (n: Node, x: number, y: number) => void;
		onkey?: (e: KeyboardEvent, selected: Node[]) => void;
		/** Items dragged onto a folder, here or on a [data-drop-id] elsewhere on the page. */
		onmove?: (items: Node[], folderId: string) => void;
	};
</script>

<script lang="ts">
	import { Check, HardDrive, Heart, MoreVertical, Play, Users } from '@lucide/svelte';
	import { ownerSource, type FileSource } from '#lib/api.ts';
	import Thumbnail from './Thumbnail.svelte';
	import FileIcon, { kindOf } from './FileIcon.svelte';
	import { fileView } from '#lib/view.svelte.ts';

	let {
		entries,
		selected = $bindable(new Set<string>()),
		view = 'list',
		columns = 0,
		selectable = true,
		dateLabel = t('Modified'),
		dateOf = (n: Node) => n.mtime,
		dateText = (n: Node) => formatDate(dateOf(n)),
		onopen,
		onmenu,
		onkey,
		onmove,
		dragging = $bindable(false),
		source = ownerSource,
		names = true,
		note = (n: Node) => (n.kind === 'dir' ? '' : formatSize(n.size)),
		sizeText = (n: Node) => formatSize(n.size),
		reveal = null,
		editing = null,
		onrenamed,
		actions,
		fit = false,
		onend
	}: {
		entries: Node[];
		selected?: Set<string>;
		view?: 'list' | 'large' | 'grid' | 'compact';
		columns?: number;
		selectable?: boolean;
		dateLabel?: string;
		dateOf?: (n: Node) => number;
		dateText?: (n: Node) => string; // what the date column says, if not a date
		dragging?: boolean;
		source?: FileSource;
		names?: boolean; // grid tiles without their names: photos speak for themselves
		note?: (n: Node) => string; // the line under a grid tile's name: its size, or what a page wants said
		sizeText?: (n: Node) => string; // the size column, where a page knows better (Rewind: a folder's size then is not known)
		reveal?: string | null; // an entry that must be drawn, to be brought into view
		editing?: string | null; // an entry whose name is being written in its row (K1030)
		onrenamed?: (n: Node, name: string | null) => void; // null: left as it was
		actions?: (n: Node) => RowAction[];
		fit?: boolean; // only as tall as its rows, for a page with more under the list (search)
		onend?: () => void; // all of it drawn and its end near: the next part may come (a kind's list, in parts)
	} & ListEvents = $props();

	// Someone else's folder kept among mine, and a disk: opened here, and never among what is moved, renamed or
	// deleted. So they are not chosen either: chosen alone, one had a bar whose buttons did nothing.
	const isFixed = (n: Node) => !!n.shared_by || n.disk !== undefined;
	const fixed = $derived(new Set(entries.filter(isFixed).map((n) => n.id)));
	const ours = (ids: Iterable<string>) => new Set([...ids].filter((id) => !fixed.has(id)));

	// The box at the head of the list: all of them, or none.
	const allChosen = $derived(entries.length > fixed.size && entries.every((n) => selected.has(n.id) || fixed.has(n.id)));
	function chooseAll() {
		selected = allChosen ? new Set() : ours(entries.map((n) => n.id));
	}

	const selecting = $derived(selected.size > 0);
	const pages = new Set(['pdf', 'word', 'doc', 'sheet', 'slides', 'book']); // kinds whose picture is a page

	// Thousands of rows at once took a browser ten seconds, and three more for each click: only what
	// has come near the screen is drawn, and more as the list is scrolled. Everything else about the
	// list (select all, ranges, what is under the mouse) still works on all the entries.
	const STEP = 300;
	let drawn = $state(STEP);
	// While the browser is idle more rows are drawn ahead, up to a point, so that a finger scrolling on a
	// phone finds them there instead of waiting at the end of what was drawn (K902).
	const AHEAD = 900;
	$effect(() => {
		if (drawn >= Math.min(entries.length, AHEAD)) return;
		const idle = (globalThis as { requestIdleCallback?: (f: () => void) => number }).requestIdleCallback;
		const more = () => (drawn = Math.min(drawn + STEP, AHEAD)); // up to the point, not past it from a smaller start (K1110)
		const id = idle ? idle(more) : setTimeout(more, 120);
		return () => (idle ? (globalThis as unknown as { cancelIdleCallback: (n: number) => void }).cancelIdleCallback(id as number) : clearTimeout(id));
	});
	// Another folder, another order or another view starts small again, at once: reset after the change was
	// drawn, the new view first drew as many as the old one had come to, up to 900 tiles, two seconds in a
	// big Camera folder (K1110). Then more while the browser is idle, as above.
	const FIRST = 120;
	const shape = $derived(`${entries[0]?.id}|${view}`);
	let drawnFor = $state('');
	const limit = $derived(drawnFor === shape ? drawn : FIRST);
	const rendered = $derived(entries.length > limit ? entries.slice(0, limit) : entries);
	$effect.pre(() => {
		if (shape === drawnFor) return;
		drawnFor = shape;
		drawn = FIRST;
	});
	$effect(() => {
		if (!reveal) return;
		const at = entries.findIndex((n) => n.id === reveal);
		if (at >= drawn) drawn = at + STEP;
	});
	function startEditing(el: HTMLInputElement) {
		requestAnimationFrame(() => {
			el.focus();
			el.select();
		});
	}
	// Everything there is drawn and its end comes near: the page may bring the next part (a kind's list).
	function atEnd(el: HTMLElement) {
		const watcher = new IntersectionObserver(([seen]) => seen.isIntersecting && onend?.(), { root: container?.closest('main') ?? null, rootMargin: '1500px 0px' });
		watcher.observe(el);
		return { destroy: () => watcher.disconnect() };
	}
	function whenNear(el: HTMLElement) {
		const scroller = container?.closest('main') ?? null;
		const watcher = new IntersectionObserver(
			([seen]) => {
				if (seen.isIntersecting) drawn += STEP;
			},
			{ root: scroller, rootMargin: '3000px 0px' }
		);
		watcher.observe(el);
		return { destroy: () => watcher.disconnect() };
	}
	let anchor: number | null = null;
	let focusIndex = $state(0);
	let container = $state<HTMLDivElement>();

	function select(e: MouseEvent | KeyboardEvent, index: number) {
		const id = entries[index].id;
		const additive = e.ctrlKey || e.metaKey;
		const next = new Set(additive || e.shiftKey ? selected : []);
		// Shift: everything between this and the last one chosen; after a box drawn round some, from the
		// chosen one nearest (K1108).
		const chosen = entries.flatMap((n, k) => (selected.has(n.id) ? [k] : []));
		const from = anchor !== null && chosen.includes(anchor) ? anchor : chosen.length ? chosen.reduce((a, b) => (Math.abs(b - index) < Math.abs(a - index) ? b : a)) : null;
		if (e.shiftKey && from !== null) {
			const [a, b] = [Math.min(from, index), Math.max(from, index)];
			for (let i = a; i <= b; i++) next.add(entries[i].id);
		} else if (additive && next.has(id)) {
			next.delete(id);
			anchor = index;
		} else {
			next.add(id);
			anchor = index;
		}
		focusIndex = index;
		selected = ours(next);
	}

	const toggle = (i: number) => select(new MouseEvent('click', { ctrlKey: true }), i);

	// With a mouse it works like a file manager: dragging from empty space draws a box, dragging
	// an item moves it. Pointer events and not the browser's drag and drop, which is what
	// dropping files from the computer uses. Touch keeps press and hold.
	const threshold = 6;
	let box = $state<{ left: number; top: number; width: number; height: number } | null>(null);
	let ghost = $state<{ x: number; y: number; count: number; name: string } | null>(null);
	let swallowClick = false;

	// The click that ends a drag, if there is one: where it lands depends on where the drag ended,
	// so the flag must not outlive it and eat the next real click.
	function swallowNextClick() {
		swallowClick = true;
		setTimeout(() => (swallowClick = false));
	}

	function startDrag(e: PointerEvent) {
		if (e.pointerType !== 'mouse' || e.button !== 0 || !selectable) return;
		const target = e.target as HTMLElement;
		if (target.closest('button, a, input, select')) return;
		const item = target.closest<HTMLElement>('[data-index]');
		const onItem = !!item && (tiles || !!target.closest('[data-name]'));
		if (onItem) {
			if (onmove) dragItems(e, Number(item!.dataset.index));
		} else {
			drawBox(e, !item);
		}
	}

	function follow(move: (e: PointerEvent) => void, end: (e: PointerEvent | null) => void) {
		const up = (e: PointerEvent) => finish(e);
		const cancel = () => finish(null);
		// Escape ends the drag and nothing else: on a row it would also clear the selection.
		const key = (e: KeyboardEvent) => {
			if (e.key !== 'Escape') return;
			e.stopPropagation();
			finish(null);
		};
		function finish(e: PointerEvent | null) {
			window.removeEventListener('pointermove', move);
			window.removeEventListener('pointerup', up);
			window.removeEventListener('pointercancel', cancel);
			window.removeEventListener('keydown', key, true);
			end(e);
		}
		window.addEventListener('pointermove', move);
		window.addEventListener('pointerup', up);
		window.addEventListener('pointercancel', cancel);
		window.addEventListener('keydown', key, true);
	}

	function drawBox(start: PointerEvent, onEmpty: boolean) {
		const scroller = container?.closest('main') ?? document.documentElement;
		const additive = start.ctrlKey || start.metaKey;
		const base = new Set(additive ? selected : []);
		const scrolled = scroller.scrollTop;
		let at = { x: start.clientX, y: start.clientY };
		let moved = false;

		function update() {
			const startY = start.clientY - (scroller.scrollTop - scrolled);
			const r = { left: Math.min(start.clientX, at.x), top: Math.min(startY, at.y), width: Math.abs(at.x - start.clientX), height: Math.abs(at.y - startY) };
			box = r;
			const next = new Set(base);
			for (const el of container?.querySelectorAll<HTMLElement>('[data-index]') ?? []) {
				const b = el.getBoundingClientRect();
				if (b.left < r.left + r.width && b.right > r.left && b.top < r.top + r.height && b.bottom > r.top) next.add(entries[Number(el.dataset.index)].id);
			}
			selected = ours(next);
		}

		// Near the top or bottom of the list it scrolls, so that a box can be longer than the screen.
		const edge = setInterval(() => {
			if (!moved) return;
			const area = scroller.getBoundingClientRect();
			const by = at.y < area.top + 40 ? -14 : at.y > area.bottom - 40 ? 14 : 0;
			if (by) {
				scroller.scrollTop += by;
				update();
			}
		}, 30);

		follow(
			(e) => {
				at = { x: e.clientX, y: e.clientY };
				if (!moved && Math.hypot(at.x - start.clientX, at.y - start.clientY) < threshold) return;
				moved = true;
				update();
			},
			(e) => {
				clearInterval(edge);
				box = null;
				if (moved) swallowNextClick();
				else if (e && onEmpty && !additive) selected = new Set(); // a click on nothing lets go
				if (!e && moved) selected = base; // Escape
			}
		);
	}

	function dragItems(start: PointerEvent, index: number) {
		const entry = entries[index];
		if (isFixed(entry)) return;
		let dragged: Node[] = [];
		let over: HTMLElement | null = null;
		let at = { x: start.clientX, y: start.clientY };
		const scroller = container?.closest('main') ?? document.documentElement;
		// Near the top or bottom it scrolls, so that a folder further down can be reached.
		const edge = setInterval(() => {
			if (!ghost) return;
			const area = scroller.getBoundingClientRect();
			const by = at.y < area.top + 40 ? -14 : at.y > area.bottom - 40 ? 14 : 0;
			if (by) {
				scroller.scrollTop += by;
				hover(at.x, at.y);
			}
		}, 30);

		function hover(x: number, y: number) {
			const found = document.elementFromPoint(x, y)?.closest<HTMLElement>('[data-drop-id]') ?? null;
			const usable = found && !dragged.some((n) => n.id === found.dataset.dropId) ? found : null;
			if (usable === over) return;
			over?.classList.remove('kb-drop');
			usable?.classList.add('kb-drop');
			over = usable;
		}

		follow(
			(e) => {
				if (!ghost && Math.hypot(e.clientX - start.clientX, e.clientY - start.clientY) < threshold) return;
				if (!ghost) {
					if (!selected.has(entry.id)) selected = new Set([entry.id]);
					dragged = entries.filter((n) => selected.has(n.id));
					dragging = true;
				}
				at = { x: e.clientX, y: e.clientY };
				ghost = { x: e.clientX, y: e.clientY, count: dragged.length, name: entry.name };
				hover(e.clientX, e.clientY);
			},
			(e) => {
				clearInterval(edge);
				const target = over?.dataset.dropId;
				over?.classList.remove('kb-drop');
				if (ghost) swallowNextClick();
				ghost = null;
				dragging = false;
				if (e && target) onmove?.(dragged, target);
			}
		);
	}

	// One click or tap opens. While something is selected it adds to the
	// selection instead, and Ctrl and Shift always do.
	function activate(e: MouseEvent, i: number) {
		if (swallowClick) {
			swallowClick = false;
			return;
		}
		if (longPressed) {
			longPressed = false;
			return;
		}
		focusIndex = i;
		if (selectable && (e.ctrlKey || e.metaKey || e.shiftKey)) select(e, i);
		else if (selectable && (selecting || !onopen)) toggle(i);
		else onopen?.(entries[i]);
	}

	// While something is selected, holding another item selects everything between
	// it and the last one chosen, as Shift does on a keyboard.
	function extendTo(i: number) {
		const chosen = entries.flatMap((n, index) => (selected.has(n.id) ? [index] : []));
		const usable = anchor !== null && chosen.includes(anchor);
		const from = usable ? anchor! : chosen.reduce((a, b) => (Math.abs(b - i) < Math.abs(a - i) ? b : a), chosen[0]);
		if (from === undefined || from === i) return toggle(i);
		const next = new Set(selected);
		for (let k = Math.min(from, i); k <= Math.max(from, i); k++) next.add(entries[k].id);
		anchor = focusIndex = i;
		selected = ours(next);
	}

	// One watcher for all rows: says on each name whether it is cut short.
	const cutWatcher = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver((seen) => {
		for (const { target } of seen) target.toggleAttribute('data-cut', target.scrollWidth > target.clientWidth + 1);
	});
	function watchCut(el: HTMLElement, _name?: string) {
		cutWatcher?.observe(el);
		return {
			update: () => el.toggleAttribute('data-cut', el.scrollWidth > el.clientWidth + 1), // renamed: same box, other text
			destroy: () => cutWatcher?.unobserve(el)
		};
	}

	// Cut short, a name still ends with its type: "a-long-na….pdf".
	function parts(name: string): [string, string] {
		const dot = name.lastIndexOf('.');
		return dot <= 0 || name.length - dot > 8 ? [name, ''] : [name.slice(0, dot), name.slice(dot)];
	}

	// Touch screens have no Ctrl key: pressing and holding selects.
	let pressTimer: ReturnType<typeof setTimeout> | undefined;
	let pressAt = { x: 0, y: 0 };
	let longPressed = false;
	let touching = false;
	// A browser may defer :active while it decides whether a finger is scrolling.
	let pressedRow = $state<string | null>(null);

	function pressStart(e: PointerEvent, i: number) {
		touching = e.pointerType === 'touch';
		longPressed = false;
		clearTimeout(pressTimer);
		pressedRow = touching && !tiles ? entries[i].id : null;
		if (!touching) return;
		pressAt = { x: e.clientX, y: e.clientY };
		if (!selectable) return;
		pressTimer = setTimeout(() => {
			longPressed = true;
			navigator.vibrate?.(15);
			if (selecting) extendTo(i);
			else toggle(i);
			if (onmove) carryOn(e, i);
		}, 450);
	}

	// Held long enough and not let go: the finger can now carry what is selected onto a folder. The
	// list must not scroll under it meanwhile, and the browser asks about that while it moves.
	function carryOn(start: PointerEvent, i: number) {
		const still = (e: TouchEvent) => e.preventDefault();
		const done = () => {
			window.removeEventListener('touchmove', still);
			window.removeEventListener('pointerup', done);
			window.removeEventListener('pointercancel', done);
		};
		window.addEventListener('touchmove', still, { passive: false });
		window.addEventListener('pointerup', done);
		window.addEventListener('pointercancel', done);
		dragItems(start, i);
	}

	function pressMove(e: PointerEvent) {
		if (Math.hypot(e.clientX - pressAt.x, e.clientY - pressAt.y) > 10) pressEnd();
	}

	function pressEnd() {
		clearTimeout(pressTimer);
		pressedRow = null;
	}

	function focusRow(i: number) {
		focusIndex = Math.max(0, Math.min(entries.length - 1, i));
		if (focusIndex >= drawn) drawn = focusIndex + STEP;
		container?.querySelector<HTMLElement>(`[data-index="${focusIndex}"]`)?.focus();
	}

	function onkeydown(e: KeyboardEvent, i: number) {
		const step = tiles ? gridColumns() : 1;
		if (e.key === 'ArrowDown' || (tiles && e.key === 'ArrowRight')) {
			e.preventDefault();
			focusRow(i + (e.key === 'ArrowRight' ? 1 : step));
			if (e.shiftKey) select(e, focusIndex);
		} else if (e.key === 'ArrowUp' || (tiles && e.key === 'ArrowLeft')) {
			e.preventDefault();
			focusRow(i - (e.key === 'ArrowLeft' ? 1 : step));
			if (e.shiftKey) select(e, focusIndex);
		} else if (e.key === ' ') {
			e.preventDefault();
			select(e, i);
		} else if (e.key === 'Enter') {
			e.preventDefault();
			onopen?.(entries[i]);
		} else if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'a') {
			e.preventDefault();
			selected = ours(entries.map((n) => n.id));
		} else if (e.key === 'Escape') {
			selected = new Set();
		} else {
			const sel = entries.filter((n) => selected.has(n.id));
			if (sel.length || !isFixed(entries[i])) onkey?.(e, sel.length ? sel : [entries[i]]);
		}
	}

	function gridColumns() {
		const first = container?.querySelector<HTMLElement>('[data-index="0"]');
		if (!first || !container) return 1;
		return Math.max(1, Math.round(container.clientWidth / first.offsetWidth));
	}

	// A menu acts on the selection if the item is part of it, and otherwise on
	// the item alone. It selects nothing itself: a selection left behind would
	// turn the next click from "open" into "select".
	function forMenu(i: number) {
		if (selecting && !selected.has(entries[i].id)) selected = new Set();
		focusIndex = i;
	}

	function contextmenu(e: MouseEvent, i: number) {
		e.preventDefault();
		if (touching) return; // Android fires this on a long press, which selects
		forMenu(i);
		onmenu?.(entries[i], e.clientX, e.clientY);
	}

	function menuButton(e: MouseEvent, i: number) {
		e.stopPropagation();
		forMenu(i);
		const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
		onmenu?.(entries[i], r.right - 208, r.bottom + 4);
	}

	// The columns asked for, as many as fit: with a wider side menu, 12 become fewer rather than squeezed
	// (K607). A tile is not drawn narrower than about 88 px, with its gap 100.
	let gridWidth = $state(0);
	const fitted = $derived(columns > 0 && gridWidth > 0 ? Math.max(1, Math.min(columns, Math.floor((gridWidth - 32) / 100))) : columns);
	// The grid, or Google Drive's compact view on the same tiles: its folders as chips (K1134).
	const tiles = $derived(view === 'grid' || view === 'compact');
	const compact = $derived(view === 'compact');
	// A grid tile's icon: nearly half its width, with a floor for the narrowest and a ceiling (K1120).
	const gridIcon = 'clamp(2.5rem, 46cqw, 7.5rem)';
</script>

<!-- The whole name, cut at the end as usual. Only when it is cut does its type follow, so the text
     of a name that fits is the name and nothing else. -->
<!-- A name written in its row (K1030): Enter or leaving it keeps it, Escape leaves the name as it was. -->
{#snippet nameField(entry: Node)}
	<input
		value={entry.name}
		aria-label={t('Folder name')}
		class="h-8 w-full min-w-0 rounded-md border border-accent bg-bg px-2 font-medium outline-none"
		use:startEditing
		onclick={(e) => e.stopPropagation()}
		onpointerdown={(e) => e.stopPropagation()}
		onkeydown={(e) => {
			e.stopPropagation();
			if (e.key === 'Enter') e.currentTarget.blur();
			if (e.key === 'Escape') {
				e.currentTarget.value = entry.name;
				e.currentTarget.blur();
			}
		}}
		onblur={(e) => onrenamed?.(entry, e.currentTarget.value.trim() || null)}
	/>
{/snippet}

{#snippet nameOf(name: string)}
	{@const ext = parts(name)[1]}
	<span class="peer truncate" use:watchCut={name}>{name}</span>{#if ext}<span class="hidden shrink-0 peer-data-cut:inline" aria-hidden="true">{ext}</span>{/if}
{/snippet}

<!-- On a film's picture in a row; its icon has a sign of its own (2026-12-29). -->
{#snippet filmMark()}
	<span class="pointer-events-none absolute inset-0 grid place-items-center" data-video-mark><span class="grid size-4 place-items-center rounded-full bg-black/55 text-white"><Play size={9} fill="currentColor" /></span></span>
{/snippet}

<!-- Someone else's folder kept among mine (K908): people in the folder's middle, a little below it, where
     the folder's body is. A disk shown among them (ADR 0137) has a disk there. -->
{#snippet folderMark(entry: Node, size: number, icon: number | string)}
	{#if isFixed(entry)}
	<!-- On the folder's own middle, whatever the box around it (K1011): a shift in the icon's pixels, not a
	     part of the box, which in the grid is far wider than the folder. -->
	<span class="pointer-events-none absolute inset-0 grid place-items-center" style:transform={typeof icon === 'number' ? `translateY(${Math.round(icon * 0.09)}px)` : `translateY(calc(${icon} * 0.09))`} data-shared-mark={entry.disk === undefined || undefined} data-disk-mark={entry.disk !== undefined || undefined}>
		<span class="grid place-items-center rounded-full bg-[var(--kc-mark-disc)] p-0.5" style:color={fileView.folderLook === 'outline' ? 'var(--kc-accent)' : 'var(--kc-mark-cut)'}>{#if entry.disk !== undefined}<HardDrive {size} />{:else}<Users {size} />{/if}</span>
	</span>
	{/if}
{/snippet}

{#snippet checkbox(entry: Node, i: number, isSelected: boolean, column = false)}
	{#if selectable && !fixed.has(entry.id)}
		<button
			type="button"
			tabindex="-1"
			role="checkbox"
			aria-checked={isSelected}
			aria-label={t('Select {name}', { name: entry.name })}
			class={[
				'grid place-items-center rounded border-2',
				column ? 'size-[1.125rem]' : 'size-6',
				isSelected ? 'border-accent bg-accent text-accent-fg' : 'border-line-strong bg-bg',
				// Only under the mouse, or once something is chosen, as pCloud has them (K1128).
				!selecting && 'opacity-0 group-hover:opacity-100 focus-visible:opacity-100',
				!selecting && !column && '[@media(hover:none)]:pointer-events-none'
			]}
			onclick={(e) => {
				e.stopPropagation();
				// Shift on a checkbox chooses everything between too, as on the row (K1108).
				if (e.shiftKey) select(e, i);
				else toggle(i);
			}}
		>
			{#if isSelected}<Check size={column ? 12 : 15} strokeWidth={3} />{/if}
		</button>
	{/if}
{/snippet}

{#snippet menuButtonFor(entry: Node, i: number, isSelected: boolean, roomy = false)}
	{#if onmenu}
		<button
			type="button"
			tabindex="-1"
			aria-label={t('More actions for {name}', { name: entry.name })}
			class={[
				'grid place-items-center rounded-md hover:bg-line hover:text-fg',
				roomy ? 'size-[48px] text-muted' : 'size-9 text-muted [@media(hover:none)]:opacity-100',
				(roomy || isSelected) ? 'opacity-100' : 'opacity-0 group-hover:opacity-100'
			]}
			onclick={(e) => menuButton(e, i)}
		>
			<MoreVertical size={16} />
		</button>
	{/if}
{/snippet}

{#if !tiles}
	<div role="grid" tabindex="-1" aria-multiselectable="true" class={['group/list min-w-0 outline-none select-none [-webkit-touch-callout:none]', !fit && 'min-h-[60vh] pb-24']} style:--row-menu-width={view === 'large' ? '48px' : '2.5rem'} bind:this={container} onpointerdown={startDrag}>
		<div
			role="row"
			class={[
				// It stays where it is when the list scrolls: following the page down it covered rows (K806).
				'grid h-9 items-center border-b border-line bg-bg text-xs font-medium text-muted',
				selectable ? 'grid-cols-[1.75rem_minmax(0,1fr)_8rem_6rem_var(--row-menu-width)] ps-4 pe-4 sm:ps-1.5 max-sm:grid-cols-[minmax(0,1fr)_var(--row-menu-width)]' : 'grid-cols-[minmax(0,1fr)_8rem_6rem_var(--row-menu-width)] px-4 max-sm:grid-cols-[minmax(0,1fr)_var(--row-menu-width)]'
			]}
		>
			{#if selectable}
				<span role="columnheader" class="max-sm:hidden">
					<button
						type="button"
						role="checkbox"
						aria-checked={allChosen ? 'true' : selecting ? 'mixed' : 'false'}
						aria-label={t('Select all')}
						class={['grid size-[1.125rem] place-items-center rounded border-2', allChosen || selecting ? 'border-accent bg-accent text-accent-fg' : 'border-line-strong bg-bg opacity-0 group-hover/list:opacity-100 focus-visible:opacity-100']}
						onclick={chooseAll}
					>
						{#if allChosen}<Check size={12} strokeWidth={3} />{:else if selecting}<span class="h-0.5 w-2 rounded bg-current"></span>{/if}
					</button>
				</span>
			{/if}
			<span role="columnheader">{t('Name')}</span>
			<span role="columnheader" class="max-sm:hidden">{dateLabel}</span>
			<span role="columnheader" class="text-end max-sm:hidden">{t('Size')}</span>
			<span></span>
		</div>
		{#each rendered as entry, i (entry.id)}
			{@const isSelected = selected.has(entry.id)}
			<div
				role="row"
				aria-selected={isSelected}
				data-index={i}
				data-node={entry.id}
				data-pressed={pressedRow === entry.id || undefined}
				data-drop-id={entry.kind === 'dir' && onmove ? entry.id : undefined}
				tabindex={i === focusIndex ? 0 : -1}
				onclick={(e) => activate(e, i)}
				onpointerdown={(e) => pressStart(e, i)}
				onpointermove={pressMove}
				onpointerup={pressEnd}
				onpointercancel={pressEnd}
				oncontextmenu={(e) => contextmenu(e, i)}
				onkeydown={(e) => onkeydown(e, i)}
				class={[
					'group grid cursor-pointer items-center outline-none focus-visible:ring-2 focus-visible:ring-focus focus-visible:ring-inset max-sm:grid-cols-[minmax(0,1fr)_var(--row-menu-width)]',
					selectable ? 'grid-cols-[1.75rem_minmax(0,1fr)_8rem_6rem_var(--row-menu-width)] ps-4 pe-4 sm:ps-1.5 max-sm:grid-cols-[minmax(0,1fr)_var(--row-menu-width)]' : 'grid-cols-[minmax(0,1fr)_8rem_6rem_var(--row-menu-width)] px-4 max-sm:grid-cols-[minmax(0,1fr)_var(--row-menu-width)]',
					// The small list as it was (on a phone 48 px, as the app's, K810), the large one the roomy one; a
					// hairline between rows in both (2026-12-20, the owner).
					view === 'large' ? 'h-20 max-sm:h-[70px]' : 'h-14 max-sm:h-[48px]',
					'[-webkit-tap-highlight-color:transparent]',
					i < entries.length - 1 && 'border-b border-line',
					isSelected ? 'bg-selected' : [
						'hover:bg-hover',
						'active:bg-line data-[pressed]:bg-line'
					]
				]}
			>
				<!-- A column of its own on a wide screen: over the picture it hid what the picture was. A phone
				     keeps holding to choose. -->
				{#if selectable}<span role="gridcell" class="flex max-sm:hidden">{@render checkbox(entry, i, isSelected, true)}</span>{/if}
				<span role="gridcell" data-name class="flex min-w-0 items-center gap-3">
					<span class={['relative grid shrink-0 place-items-center', view === 'large' ? 'size-16 max-sm:size-[50px]' : 'size-10']}>
						<FileIcon kind={kindOf(entry.name, entry.kind === 'dir')} size={view === 'large' ? 44 : 34} />
						<!-- A page drawn 36 px wide is a white square: in the small list a document keeps its icon, and
						     the larger views show its first page (seen in the promo, 2026-12-06). The picture is still
						     there, unseen, so that one is made where the server cannot make it. -->
						<Thumbnail {entry} {source} class="absolute inset-0 size-full rounded-file-picture bg-subtle object-cover {view !== 'large' && pages.has(kindOf(entry.name)) ? 'opacity-0' : ''}" mark={kindOf(entry.name) === 'video' ? filmMark : undefined} />
						{@render folderMark(entry, view === 'large' ? 13 : 10, view === 'large' ? 44 : 34)}
						<span class="absolute inset-0 grid place-items-center sm:hidden">{@render checkbox(entry, i, isSelected)}</span>
					</span>
					<span class="min-w-0 flex-1">
						{#if editing === entry.id}{@render nameField(entry)}{:else}<span class={["flex min-w-0 font-semibold", view === 'large' ? "text-[16px]" : "text-[15px]"]} data-name-text>{@render nameOf(entry.name)}{#if entry.favorite}<Heart size={12} data-testid="favorite" class="{actions ? 'lg:hidden ' : ''}ms-1.5 shrink-0 self-center fill-red-500 text-red-500" />{/if}</span>{/if}
						<!-- A phone has no columns for these. -->
						<span class={["block truncate tabular-nums sm:hidden", view === 'large' ? "text-xs text-muted" : "text-[13px] text-muted"]}>{entry.disk || (entry.kind === 'dir' ? `${formatSize(entry.size)} · ${dateText(entry)}` : `${formatSize(entry.size)} · ${formatDate(dateOf(entry))}`)}</span>
					</span>
					{#if actions}
						<!-- What is done most, without opening the menu: there on a wide screen as the mouse comes,
						     and a heart that is given always. Gone on a narrow one, where the menu has it. -->
						<span class="ms-auto hidden shrink-0 items-center gap-0.5 lg:flex">
							{#each actions(entry) as a (a.label)}
								<button
									type="button"
									tabindex="-1"
									aria-label={a.label}
									title={a.label}
									class={['grid size-8 place-items-center rounded-md hover:bg-line', a.on ? 'text-red-500' : 'text-muted opacity-0 group-hover:opacity-100 hover:text-fg', isSelected && 'opacity-100']}
									onclick={(e) => {
										e.stopPropagation();
										a.action();
									}}
								>
									<a.icon size={16} class={a.on ? 'fill-red-500' : ''} />
								</button>
							{/each}
						</span>
					{/if}
				</span>
				<span role="gridcell" class={["max-sm:hidden", view === 'large' ? "text-muted" : "text-[13px] text-muted", entry.disk && 'truncate']} title={entry.disk || undefined}>{entry.disk || dateText(entry)}</span>
				<span role="gridcell" class={["text-end tabular-nums max-sm:hidden", view === 'large' ? "text-muted" : "text-[13px] text-muted"]}>
					{sizeText(entry)}
				</span>
				<span role="gridcell" class="flex justify-end">
					{@render menuButtonFor(entry, i, isSelected, view === 'large')}
				</span>
			</div>
		{/each}
		{#key drawn}{#if rendered.length < entries.length}<div use:whenNear class="col-span-full h-px" aria-hidden="true"></div>{/if}{/key}
		{#key entries.length}{#if onend && rendered.length >= entries.length}<div use:atEnd class="col-span-full h-px" aria-hidden="true"></div>{/if}{/key}
	</div>
{:else}
	<div
		role="grid"
		aria-multiselectable="true"
		tabindex="-1"
		class={['grid content-start p-4 outline-none select-none [-webkit-touch-callout:none] md:px-6', !fit && 'min-h-[60vh] pb-24', compact ? 'grid-cols-[repeat(auto-fill,minmax(12rem,1fr))] gap-2' : 'grid-cols-[repeat(auto-fill,minmax(9.5rem,1fr))] gap-3']}
		style={columns > 0 ? `grid-template-columns: repeat(${fitted}, minmax(0, 1fr))` : undefined}
		data-tiles
		bind:clientWidth={gridWidth}
		bind:this={container}
		onpointerdown={startDrag}
	>
		{#each rendered as entry, i (entry.id)}
			{@const isSelected = selected.has(entry.id)}
			{@const chip = compact && entry.kind === 'dir'}
			{#if compact && (i === 0 || rendered[i - 1].kind !== entry.kind)}
				<h3 class={['col-span-full px-1 text-sm font-medium text-muted', i > 0 && 'mt-3']} data-compact-head>{entry.kind === 'dir' ? t('Folders') : t('Files')}</h3>
			{/if}
			{#if chip}
				<!-- A folder as a chip in the compact view (K1134): its icon, its name and its menu, in one row. -->
				<div
					role="gridcell"
					aria-selected={isSelected}
					data-index={i}
					data-chip
					data-drop-id={onmove ? entry.id : undefined}
					tabindex={i === focusIndex ? 0 : -1}
					onclick={(e) => activate(e, i)}
					onpointerdown={(e) => pressStart(e, i)}
					onpointermove={pressMove}
					onpointerup={pressEnd}
					onpointercancel={pressEnd}
					oncontextmenu={(e) => contextmenu(e, i)}
					onkeydown={(e) => onkeydown(e, i)}
					class={['group relative flex h-12 cursor-pointer items-center gap-3 rounded-lg border ps-3 pe-1 outline-none focus-visible:ring-2 focus-visible:ring-focus', isSelected ? 'border-accent bg-selected' : 'border-line bg-subtle hover:bg-hover']}
				>
					<span class="relative grid shrink-0 place-items-center">
						<FileIcon kind="folder" size={22} />
						{@render folderMark(entry, 9, 22)}
					</span>
					<span class="min-w-0 flex-1 truncate font-medium" title={entry.name}>{#if editing === entry.id}{@render nameField(entry)}{:else}{entry.name}{/if}{#if entry.disk}<span class="block truncate text-xs font-normal text-muted">{entry.disk}</span>{/if}</span>
					<span class="shrink-0">{@render menuButtonFor(entry, i, isSelected)}</span>
				</div>
			{:else}
			<div
				role="gridcell"
				aria-selected={isSelected}
				aria-label={names ? undefined : entry.name}
				title={names ? undefined : entry.name}
				data-index={i}
				data-drop-id={entry.kind === 'dir' && onmove ? entry.id : undefined}
				tabindex={i === focusIndex ? 0 : -1}
				onclick={(e) => activate(e, i)}
				onpointerdown={(e) => pressStart(e, i)}
				onpointermove={pressMove}
				onpointerup={pressEnd}
				onpointercancel={pressEnd}
				oncontextmenu={(e) => contextmenu(e, i)}
				onkeydown={(e) => onkeydown(e, i)}
				class={[
					'group @container relative flex cursor-pointer flex-col overflow-hidden rounded-lg border outline-none focus-visible:ring-2 focus-visible:ring-focus',
					isSelected ? 'border-accent bg-selected' : 'border-line hover:bg-hover'
				]}
			>
				<div class={['relative grid place-items-center overflow-hidden bg-subtle', names ? 'aspect-[4/3] border-b border-line/60' : 'aspect-square']}>
					<!-- As big as the tile allows, not a dot in its middle (K1120): a share of the tile's width. -->
					<span class="grid place-items-center [&>svg]:size-[var(--kb-tile-icon)]" style="--kb-tile-icon: {gridIcon}" data-tile-icon>
						<FileIcon kind={kindOf(entry.name, entry.kind === 'dir')} size={40} />
					</span>
					<Thumbnail {entry} {source} sizes="(max-width: 640px) 50vw, 240px" class="absolute inset-0 size-full bg-subtle object-cover" />
					{@render folderMark(entry, 18, gridIcon)}
					{#if kindOf(entry.name) === 'video'}
						<!-- Top right: the checkbox has the other corner. A narrow tile leaves the time out. -->
						<span class="pointer-events-none absolute end-1.5 top-1.5 flex h-5 items-center gap-1 rounded-full bg-black/55 px-1.5 text-[11px] text-white tabular-nums" data-video-mark>
							<Play size={10} fill="currentColor" />{#if entry.duration_ms}<span class="@max-[7rem]:hidden">{clock(entry.duration_ms)}</span>{/if}
						</span>
					{/if}
				</div>
				<!-- Nothing lies over the picture. A tile too small for the button leaves it out: on a touch screen, hold the tile and use the selection bar. -->
				{#if names}
					<div class="flex min-h-10 items-center gap-1 ps-3 pe-1 @max-[8rem]:px-2">
						<span class="min-w-0 flex-1 py-1.5">
							{#if editing === entry.id}{@render nameField(entry)}{:else}<span class="flex min-w-0" title={entry.name}>{@render nameOf(entry.name)}{#if entry.favorite}<Heart size={12} data-testid="favorite" class="ms-1.5 shrink-0 self-center fill-red-500 text-red-500" />{/if}</span>{/if}
							{#if entry.disk || note(entry)}<span class="block truncate text-xs text-muted tabular-nums" data-note>{entry.disk || note(entry)}</span>{/if}
						</span>
						<span class="shrink-0 @max-[8rem]:hidden">{@render menuButtonFor(entry, i, isSelected)}</span>
					</div>
				{/if}
				<span class="absolute top-2 start-2">{@render checkbox(entry, i, isSelected)}</span>
			</div>
			{/if}
		{/each}
		{#key drawn}{#if rendered.length < entries.length}<div use:whenNear class="col-span-full h-px" aria-hidden="true"></div>{/if}{/key}
		{#key entries.length}{#if onend && rendered.length >= entries.length}<div use:atEnd class="col-span-full h-px" aria-hidden="true"></div>{/if}{/key}
	</div>
{/if}

{#if box}
	<div class="pointer-events-none fixed z-40 rounded-sm border border-accent bg-accent-soft/50" data-testid="selection-box" style="left: {box.left}px; top: {box.top}px; width: {box.width}px; height: {box.height}px"></div>
{/if}

{#if ghost}
	<div class="pointer-events-none fixed z-50 flex max-w-64 items-center gap-2 rounded-md border border-line-strong bg-bg px-3 py-2 shadow-pop" style="left: {ghost.x + 12}px; top: {ghost.y + 12}px">
		<span class="truncate">{ghost.name}</span>
		{#if ghost.count > 1}<span class="shrink-0 rounded-full bg-accent px-1.5 text-xs font-medium text-accent-fg tabular-nums">{ghost.count}</span>{/if}
	</div>
{/if}
