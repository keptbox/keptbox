<script lang="ts">
	// When a link ends (K717, K725), as in the app: never, in a day, in a week, or a date and time
	// picked; how long that is, small beside it.
	import { untrack } from 'svelte';
	import { t } from '#lib/i18n/index.svelte.ts';

	let { ends = $bindable(null) }: { ends: number | null } = $props();
	const day = 86_400_000;
	const pad = (n: number) => String(n).padStart(2, '0');
	// The browser's date and time field speaks local time, without a zone.
	const local = (ms: number) => {
		const d = new Date(ms);
		return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
	};
	// A week from now, at the end of that day, to start with.
	const weekOn = () => {
		const d = new Date(Date.now() + 7 * day);
		d.setHours(23, 59, 0, 0);
		return d.getTime();
	};
	const start = untrack(() => ends);
	let choice = $state<'never' | '1' | '7' | 'pick'>(start == null ? 'never' : 'pick');
	let picked = $state(local(start ?? weekOn()));

	function set() {
		if (choice === 'never') ends = null;
		else if (choice === 'pick') {
			const ms = new Date(picked).getTime();
			if (!Number.isNaN(ms)) ends = ms;
		} else ends = Date.now() + Number(choice) * day;
	}

	function valid(at: number): string {
		const left = at - Date.now();
		if (left <= 0) return t('Ended');
		if (left < day) return t('Valid {n} hours', { n: Math.max(1, Math.round(left / 3_600_000)) });
		return t('Valid {n} days', { n: Math.round(left / day) });
	}
</script>

<div class="flex flex-col gap-1.5">
	<span class="flex items-baseline justify-between gap-2">
		<span class="font-medium">{t('Expires')}</span>
		{#if ends != null}<span class="text-xs text-muted" data-testid="valid-for">{valid(ends)}</span>{/if}
	</span>
	<select aria-label={t('Expires')} bind:value={choice} onchange={set} class="h-9 rounded-md border border-line-strong bg-bg px-2">
		<option value="never">{t('Never')}</option>
		<option value="1">{t('In 1 day')}</option>
		<option value="7">{t('In 7 days')}</option>
		<option value="pick">{t('Pick a date and time')}</option>
	</select>
	{#if choice === 'pick'}
		<input type="datetime-local" aria-label={t('Ends on')} bind:value={picked} min={local(Date.now())} oninput={set} class="h-9 rounded-md border border-line-strong bg-bg px-2.5" />
	{/if}
</div>
