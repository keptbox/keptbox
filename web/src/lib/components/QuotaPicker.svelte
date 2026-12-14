<script lang="ts" module>
	const GB = 1024 ** 3;
	export const presets: { label: string; bytes: number | null }[] = [
		{ label: t('Unlimited'), bytes: null },
		{ label: '5 GB', bytes: 5 * GB },
		{ label: '10 GB', bytes: 10 * GB },
		{ label: '50 GB', bytes: 50 * GB },
		{ label: '100 GB', bytes: 100 * GB },
		{ label: '500 GB', bytes: 500 * GB },
		{ label: '1 TB', bytes: 1024 * GB },
		{ label: '2 TB', bytes: 2048 * GB }
	];
</script>

<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	let { value = $bindable(null), label = t('Storage quota') }: { value?: number | null; label?: string } = $props();

	const id = $props.id();
	const units = { MB: 1024 ** 2, GB, TB: 1024 * GB } as const;
	type Unit = keyof typeof units;
	const fitting = (bytes: number): Unit => (bytes >= units.TB ? 'TB' : bytes >= GB ? 'GB' : 'MB');

	// "custom" shows a number field for values that are not a preset.
	let choice = $state(presets.some((p) => p.bytes === value) ? String(value) : 'custom');
	let unit = $state<Unit>(value ? fitting(value) : 'GB');
	let amount = $state(value ? Math.round((value / units[fitting(value)]) * 100) / 100 : 20);

	$effect(() => {
		if (choice === 'custom') value = Math.max(0, Math.round(amount * units[unit]));
		else value = choice === 'null' ? null : Number(choice);
	});
</script>

<div class="flex flex-col gap-1.5">
	<label for={id} class="font-medium">{label}</label>
	<div class="flex gap-2">
		<select {id} bind:value={choice} class="h-10 min-w-0 flex-1 rounded-md border border-line-strong bg-bg px-2">
			{#each presets as p (p.label)}
				<option value={String(p.bytes)}>{p.label}</option>
			{/each}
			<option value="custom">{t('Custom…')}</option>
		</select>
		{#if choice === 'custom'}
			<input type="number" min="0.01" step="any" bind:value={amount} aria-label={t('Quota in {unit}', { unit })} class="h-10 w-24 rounded-md border border-line-strong bg-bg px-2.5" />
			<select bind:value={unit} aria-label={t('Quota unit')} class="h-10 rounded-md border border-line-strong bg-bg px-2">
				{#each Object.keys(units) as u (u)}<option value={u}>{u}</option>{/each}
			</select>
		{/if}
	</div>
</div>
