<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import type { HTMLInputAttributes } from 'svelte/elements';
	import PasswordInput from './PasswordInput.svelte';

	let {
		label,
		hint = '',
		error = '',
		value = $bindable(''),
		...rest
	}: { label: string; hint?: string; error?: string; value?: string } & HTMLInputAttributes = $props();
	const id = $props.id();
	// What is wrong with this field is said right under it, where it is put right.
	const inputClass = $derived(['h-10 rounded-md border bg-bg px-3 focus:border-accent focus:outline-none', error ? 'border-danger' : 'border-line-strong'].join(' '));
	const about = $derived([error && `${id}-error`, hint && `${id}-hint`].filter(Boolean).join(' ') || undefined);
</script>

<div class="flex flex-col gap-1.5">
	<label for={id} class="font-medium">{label}</label>
	{#if rest.type === 'password'}
		<PasswordInput {id} bind:value class={inputClass} aria-describedby={about} aria-invalid={error ? true : undefined} {...rest} />
	{:else}
		<input {id} bind:value class={inputClass} aria-describedby={about} aria-invalid={error ? true : undefined} {...rest} />
	{/if}
	{#if error}<p id="{id}-error" class="text-sm text-danger first-letter:uppercase" role="alert">{error}</p>{/if}
	{#if hint}<p id="{id}-hint" class="text-xs text-muted">{hint}</p>{/if}
</div>
