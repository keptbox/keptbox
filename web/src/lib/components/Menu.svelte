<script lang="ts" module>
	import type { Component } from 'svelte';

	// now: runs at once, inside the tap, for what a browser allows only then (opening a file picker).
	export type MenuItem =
		| { label: string; icon?: Component; danger?: boolean; disabled?: boolean; now?: boolean; top?: number; checked?: boolean; action: () => void } // checked: a choice that is on or off, ticked
		| { separator: true };
</script>

<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import { pushState } from '$app/navigation';
	import { page } from '$app/state';
	import { Square, SquareCheck, X } from '@lucide/svelte';
	import { onMount, untrack } from 'svelte';

	let {
		items,
		x,
		y,
		above = false,
		asSheet,
		anchor,
		onclose
	}: { items: MenuItem[]; x: number; y: number; above?: boolean; asSheet?: boolean; anchor?: DOMRect; onclose: () => void } = $props(); // above: y is its lower edge
	// anchor: opened by the pointer resting on it (the owner, 2026-12-12); the pointer gone from it and from
	// the menu a moment, it closes, and a click on the anchor keeps it open.
	let leaving: ReturnType<typeof setTimeout> | undefined;
	function within(r: DOMRect, e: PointerEvent, slack = 6) {
		return e.clientX >= r.left - slack && e.clientX <= r.right + slack && e.clientY >= r.top - slack && e.clientY <= r.bottom + slack;
	}
	function moved(e: PointerEvent) {
		if (!anchor || sheet) return;
		if (within(anchor, e) || (el && within(el.getBoundingClientRect(), e))) {
			clearTimeout(leaving);
			leaving = undefined;
		} else {
			leaving ??= setTimeout(dismiss, 250);
		}
	}
	onMount(() => () => clearTimeout(leaving));

	let el = $state<HTMLDivElement>();
	let pos = $state({ left: 0, top: 0 });

	// On a narrow screen a menu comes up from the bottom, across, where the thumb is, as the app's sheets
	// do (K726); a wide screen keeps it where it was asked for, and so does a menu that opens from the
	// top bar (asSheet false, K802).
	const sheet = untrack(() => asSheet) ?? (typeof window !== 'undefined' && window.matchMedia('(max-width: 767px)').matches);
	// As a sheet: the main ones side by side on top (C1, K1015), the rest below.
	type Item = Extract<MenuItem, { label: string }>;
	const topItems = $derived(sheet ? (items.filter((i) => 'label' in i && i.top) as Item[]).sort((a, b) => (a.top ?? 0) - (b.top ?? 0)) : []);
	const listed = $derived(sheet ? items.filter((i) => !('label' in i && i.top)) : items);
	// Its handle drags it down; let go far enough, it closes (K1015).
	let pulled = $state(0);
	let pullFrom = 0;
	function pullStart(e: PointerEvent) {
		pullFrom = e.clientY;
		(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
	}
	function pullMove(e: PointerEvent) {
		if (pullFrom) pulled = Math.max(0, e.clientY - pullFrom);
	}
	function pullEnd() {
		if (pulled > 90) dismiss();
		pulled = 0;
		pullFrom = 0;
	}

	// A sheet has a history entry of its own, so that the phone's back closes it instead of leaving the
	// page (K801). Every way of closing goes through going back; what was chosen runs after.
	const token = crypto.getRandomValues(new Uint32Array(2)).join('-');
	let entered = false;
	let then: (() => void) | null = null;
	onMount(() => {
		if (sheet) pushState('', { ...page.state, sheet: token });
		// Closed by the page itself: its entry goes too.
		return () => {
			if (sheet && page.state.sheet === token) history.back();
		};
	});
	$effect(() => {
		if (!sheet) return;
		if (page.state.sheet === token) entered = true;
		else if (entered) {
			entered = false;
			const run = then;
			untrack(onclose);
			run?.();
		}
	});

	function dismiss() {
		if (sheet && entered) history.back();
		else onclose();
	}

	function choose(item: Extract<MenuItem, { action: () => void }>) {
		if (!sheet || !entered) {
			onclose();
			item.action();
		} else if (item.now) {
			item.action();
			history.back();
		} else {
			then = item.action;
			history.back();
		}
	}

	$effect(() => {
		if (!el) return;
		if (sheet) {
			el.querySelector<HTMLButtonElement>('[role^=menuitem]:not(:disabled)')?.focus({ preventScroll: true });
			return;
		}
		const r = el.getBoundingClientRect();
		pos = {
			left: Math.max(8, Math.min(x, window.innerWidth - r.width - 8)),
			top: Math.max(8, Math.min(above ? y - r.height : y, window.innerHeight - r.height - 8))
		};
		el.querySelector<HTMLButtonElement>('button:not(:disabled)')?.focus();
	});

	function onkeydown(e: KeyboardEvent) {
		if (e.key === 'Escape') {
			e.preventDefault();
			dismiss();
		}
		if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
			e.preventDefault();
			const buttons = [...(el?.querySelectorAll<HTMLButtonElement>('button:not(:disabled)') ?? [])];
			const i = buttons.indexOf(document.activeElement as HTMLButtonElement);
			buttons[(i + (e.key === 'ArrowDown' ? 1 : -1) + buttons.length) % buttons.length]?.focus();
		}
	}
</script>

<svelte:window onkeydown={onkeydown} onresize={() => !sheet && onclose()} onpointermove={moved} />

<!-- The tap that closes it ends here: closing on the press let its click land on what was under it (K801). -->
<div
	class={['fixed inset-0 z-50', sheet && 'bg-black/40', anchor && !sheet && 'pointer-events-none']}
	role="presentation"
	onpointerdown={(e) => e.preventDefault()}
	onclick={(e) => (e.stopPropagation(), dismiss())}
	oncontextmenu={(e) => (e.preventDefault(), dismiss())}
></div>
<div
	bind:this={el}
	onpointerenter={() => (clearTimeout(leaving), (leaving = undefined))}
	role="menu"
	tabindex="-1"
	class={sheet
		? 'fixed inset-x-0 bottom-0 z-50 max-h-[80dvh] overflow-y-auto rounded-t-2xl border-t border-line bg-bg pt-2 pb-[max(0.5rem,env(safe-area-inset-bottom))] shadow-pop'
		: 'fixed z-50 min-w-52 rounded-lg border border-line bg-bg py-1 shadow-pop'}
	style={sheet ? `transform: translateY(${pulled}px)` : `left: ${pos.left}px; top: ${pos.top}px`}
	data-sheet={sheet || undefined}
>
	{#if sheet}
		<!-- svelte-ignore a11y_no_static_element_interactions -->
		<div class="relative mb-1 h-7 cursor-grab touch-none" onpointerdown={pullStart} onpointermove={pullMove} onpointerup={pullEnd} onpointercancel={pullEnd} data-sheet-handle>
			<div class="mx-auto mt-1 h-1 w-10 rounded-full bg-line-strong" aria-hidden="true"></div>
			<button type="button" aria-label={t('Close')} class="absolute end-2 -top-1 grid size-9 place-items-center rounded-full text-muted hover:bg-hover" onclick={dismiss}><X size={18} /></button>
		</div>
	{/if}
	{#if topItems.length}
		<div class="flex px-2 pb-3">
			{#each topItems as item, i (i)}
				<button type="button" role="menuitem" aria-label={item.label} disabled={item.disabled} class="flex min-w-0 flex-1 flex-col items-center gap-1.5 rounded-lg py-1 outline-none focus-visible:bg-hover disabled:opacity-40" onclick={() => choose(item)}>
					<span class={['grid size-12 place-items-center rounded-full', i === 0 ? 'bg-accent text-accent-fg' : 'bg-subtle text-fg']}>{#if item.icon}<item.icon size={20} />{/if}</span>
					<span class="w-full truncate text-center text-xs">{item.label}</span>
				</button>
			{/each}
		</div>
		<div class="mb-1 border-t border-line" role="separator"></div>
	{/if}
	{#each listed as item, i (i)}
		{#if 'separator' in item}
			<div class="my-1 border-t border-line" role="separator"></div>
		{:else}
			<button
				type="button"
				role={item.checked === undefined ? 'menuitem' : 'menuitemcheckbox'}
				aria-checked={item.checked}
				disabled={item.disabled}
				class={[
					'flex h-9 w-full items-center gap-3 px-3 text-start outline-none hover:bg-hover focus:bg-hover disabled:opacity-40 [@media(pointer:coarse)]:h-12',
					sheet && 'h-12 gap-4 px-5',
					item.danger && 'text-danger'
				]}
				onclick={() => choose(item)}
			>
				{#if item.checked !== undefined}{#if item.checked}<SquareCheck size={16} class="text-accent" />{:else}<Square size={16} class="text-muted" />{/if}{:else if item.icon}<item.icon size={16} class={item.danger ? '' : 'text-muted'} />{/if}
				{item.label}
			</button>
		{/if}
	{/each}
</div>
