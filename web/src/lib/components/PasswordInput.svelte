<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import { Eye, EyeOff } from '@lucide/svelte';
	import type { HTMLInputAttributes } from 'svelte/elements';

	// A password field with a button that shows what was typed. The button's
	// label avoids the word "password", so that a field found by its label
	// stays the only match.
	let { value = $bindable(''), class: cls = '', ...rest }: { value?: string } & HTMLInputAttributes = $props();
	let shown = $state(false);

	// With autocomplete off it is not the password of the account: a vault's, a link's, a database's. Browsers
	// look at the type, not at "off": they would fill in the account's, and offer to keep this one in its place,
	// in their own cloud. So it is a text field whose letters are hidden.
	const other = $derived(rest.autocomplete === 'off' && typeof CSS !== 'undefined' && CSS.supports('-webkit-text-security', 'disc'));
</script>

<div class="relative">
	<input
		{...rest}
		type={shown || other ? 'text' : 'password'}
		style:-webkit-text-security={other && !shown ? 'disc' : undefined}
		spellcheck="false"
		autocapitalize="off"
		autocorrect="off"
		data-1p-ignore={other || undefined}
		data-lpignore={other ? 'true' : undefined}
		data-bwignore={other || undefined}
		{value}
		oninput={(e) => (value = e.currentTarget.value)}
		class="{cls} w-full pe-10"
	/>
	<button
		type="button"
		onclick={() => (shown = !shown)}
		aria-label={shown ? t('Hide what you typed') : t('Show what you typed')}
		aria-pressed={shown}
		class="absolute inset-y-0 end-0 grid w-10 place-items-center text-muted hover:text-accent"
	>
		{#if shown}<EyeOff size={18} />{:else}<Eye size={18} />{/if}
	</button>
</div>
