<script lang="ts">
	// Rewind's calendar (K1201): a month at a time, Monday first where the language has it so; only the days
	// there is something to go back to can be chosen (from the first item, or as far as versions are kept, to
	// today); a dot under the days something changed; the hour beside; Cancel or Rewind.
	import { ChevronLeft, ChevronRight } from '@lucide/svelte';
	import { locale, t } from '#lib/i18n/index.svelte.ts';
	import { untrack } from 'svelte';

	let {
		from,
		changed,
		value,
		onchoose,
		oncancel
	}: {
		from: number; // the earliest moment, in ms
		changed: Set<string>; // the local days, as dayKey gives them, that had changes
		value: number | null; // the moment chosen now, if any
		onchoose: (at: number) => void;
		oncancel: () => void;
	} = $props();

	const dayKey = (d: Date) => `${d.getFullYear()}-${d.getMonth()}-${d.getDate()}`;
	const startOf = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate());
	const first = $derived(startOf(new Date(from)));
	const today = startOf(new Date());

	// The month shown: the chosen one, or this one; read once, as it opens.
	const start = untrack(() => value);
	const init = new Date(start ?? Date.now());
	let month = $state(new Date(init.getFullYear(), init.getMonth(), 1));
	let day = $state<Date | null>(start ? startOf(new Date(start)) : null);
	const pad = (n: number) => String(n).padStart(2, '0');
	let time = $state(start ? `${pad(new Date(start).getHours())}:${pad(new Date(start).getMinutes())}` : '23:59');

	// Monday first, except where the week starts on Sunday (English as the US writes it).
	const sundayFirst = $derived(locale.current === 'en');
	const weekdays = $derived.by(() => {
		const f = new Intl.DateTimeFormat(locale.current, { weekday: 'short' });
		const base = new Date(2024, 0, sundayFirst ? 7 : 1); // a Sunday, or a Monday
		return Array.from({ length: 7 }, (_, i) => f.format(new Date(base.getFullYear(), base.getMonth(), base.getDate() + i)));
	});
	const title = $derived(new Intl.DateTimeFormat(locale.current, { month: 'long', year: 'numeric' }).format(month));
	const cells = $derived.by(() => {
		const lead = (month.getDay() + (sundayFirst ? 0 : 6)) % 7;
		const count = new Date(month.getFullYear(), month.getMonth() + 1, 0).getDate();
		return [...Array.from({ length: lead }, () => null), ...Array.from({ length: count }, (_, i) => new Date(month.getFullYear(), month.getMonth(), i + 1))];
	});
	const usable = (d: Date) => d >= first && d <= today;
	const canBack = $derived(new Date(month.getFullYear(), month.getMonth(), 0) >= first);
	const canOn = $derived(new Date(month.getFullYear(), month.getMonth() + 1, 1) <= today);
	const step = (n: number) => (month = new Date(month.getFullYear(), month.getMonth() + n, 1));

	// The moment: the day at the hour, never later than now nor earlier than the first.
	const chosenAt = $derived.by(() => {
		if (!day) return null;
		const [h, m] = time.split(':').map(Number);
		const at = new Date(day.getFullYear(), day.getMonth(), day.getDate(), h || 0, m || 0, 59).getTime();
		return Math.max(from, Math.min(at, Date.now() - 60_000));
	});
</script>

<div class="w-[min(22rem,calc(100vw-2rem))] rounded-xl border border-line bg-bg p-4 text-fg shadow-pop" role="dialog" aria-label={t('Choose a date')}>
	<div class="mb-3 flex items-center gap-1">
		<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover disabled:opacity-30" aria-label={t('Previous month')} disabled={!canBack} onclick={() => step(-1)}><ChevronLeft size={18} class="rtl:rotate-180" /></button>
		<span class="flex-1 text-center font-semibold capitalize" data-month>{title}</span>
		<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover disabled:opacity-30" aria-label={t('Next month')} disabled={!canOn} onclick={() => step(1)}><ChevronRight size={18} class="rtl:rotate-180" /></button>
	</div>
	<div class="grid grid-cols-7 gap-y-1 text-center text-sm" role="grid">
		{#each weekdays as w, i (i)}<span class="pb-1 text-xs font-medium text-muted capitalize">{w}</span>{/each}
		{#each cells as d, i (i)}
			{#if d}
				{@const on = usable(d)}
				{@const picked = day && day.getTime() === d.getTime()}
				<button
					type="button"
					disabled={!on}
					aria-pressed={!!picked}
					aria-label={d.toLocaleDateString(locale.current, { day: 'numeric', month: 'long', year: 'numeric' })}
					data-day={on ? 'on' : 'off'}
					class={['relative mx-auto grid size-9 place-items-center rounded-full tabular-nums', picked ? 'bg-accent font-semibold text-accent-fg' : on ? 'hover:bg-hover' : 'text-faint/60', d.getTime() === today.getTime() && !picked && 'font-semibold text-accent']}
					onclick={() => (day = d)}
				>
					{d.getDate()}
					{#if on && changed.has(dayKey(d))}<span class={['absolute bottom-1 size-1 rounded-full', picked ? 'bg-accent-fg' : 'bg-accent']} data-changed></span>{/if}
				</button>
			{:else}<span></span>{/if}
		{/each}
	</div>
	<label class="mt-3 flex items-center gap-2 text-sm">
		<span class="text-muted">{t('Time')}</span>
		<input type="time" bind:value={time} aria-label={t('Time')} class="h-9 flex-1 rounded-md border border-line bg-bg px-2 text-center tabular-nums" />
	</label>
	<div class="mt-3 flex justify-end gap-2">
		<button type="button" class="h-9 rounded-md px-3 text-muted hover:bg-hover" onclick={oncancel}>{t('Cancel')}</button>
		<button type="button" class="h-9 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-50" disabled={chosenAt === null} onclick={() => chosenAt !== null && onchoose(chosenAt)}>{t('Rewind')}</button>
	</div>
</div>
