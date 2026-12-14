<script lang="ts">
	import { Check, Copy } from '@lucide/svelte';
	import { copyAndSay, copyText } from '#lib/clipboard.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { toasts } from '#lib/toast.svelte.ts';

	// A copy button that answers on itself: Copied, with a tick, for two seconds (and a toast).
	let { text, class: className = '' }: { text: string; class?: string } = $props();
	let done = $state(false);
	let timer: ReturnType<typeof setTimeout> | undefined;

	async function copy() {
		if (!(await copyText(text))) return copyAndSay(text); // says how to copy by hand
		toasts.success(t('Copied')); // also above a dialog, where the button may be out of sight
		done = true;
		clearTimeout(timer);
		timer = setTimeout(() => (done = false), 2000);
	}
</script>

<button type="button" class={['flex h-10 shrink-0 items-center gap-1.5 rounded-md border px-3 hover:bg-hover', done ? 'border-accent text-accent' : 'border-line', className]} onclick={copy}>
	{#if done}<Check size={15} /> {t('Copied')}{:else}<Copy size={15} /> {t('Copy')}{/if}
</button>
