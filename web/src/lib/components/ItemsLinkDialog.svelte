<script lang="ts">
	// One link for several items (K813): for viewing and downloading, with the limits any link has.
	import { t } from '#lib/i18n/index.svelte.ts';
	import { Check, Copy, Link2, X } from '@lucide/svelte';
	import { onMount } from 'svelte';
	import { api, linkUrl, type Node, type ShareLink } from '#lib/api.ts';
	import { copyText } from '#lib/clipboard.ts';
	import EndsField from './EndsField.svelte';
	import PasswordInput from './PasswordInput.svelte';

	let { items, onclose }: { items: Node[]; onclose: () => void } = $props();

	let dialog = $state<HTMLDialogElement>();
	let ends = $state<number | null>(null);
	let usePassword = $state(false);
	let password = $state('');
	let limit = $state<number | null>(null);
	let busy = $state(false);
	let error = $state('');
	let made = $state<ShareLink | null>(null);
	let copied = $state(false);

	onMount(() => dialog?.showModal());

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = '';
		try {
			made = await api.createItemsLink(items.map((n) => n.id), { allow_download: true, allow_upload: false, password: usePassword ? password : undefined, expires_at: ends, max_downloads: limit || null });
			copied = await copyText(linkUrl(made));
		} catch (err) {
			error = err instanceof Error ? err.message : t('Something went wrong.');
		} finally {
			busy = false;
		}
	}
</script>

<dialog
	bind:this={dialog}
	aria-label={t('One link for {n} items', { n: items.length })}
	class="m-auto w-[min(36rem,calc(100vw-2rem))] rounded-xl border border-line bg-bg p-0 text-fg shadow-pop backdrop:bg-black/40"
	oncancel={(e) => (e.preventDefault(), !busy && onclose())}
>
	<div class="flex flex-col gap-4 p-5">
		<div class="flex items-center gap-3">
			<Link2 size={18} class="text-accent" />
			<h2 class="me-auto text-base font-semibold">{t('One link for {n} items', { n: items.length })}</h2>
			<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Close')} disabled={busy} onclick={onclose}><X size={18} /></button>
		</div>
		<p class="line-clamp-2 text-sm text-muted">{items.map((n) => n.name).join(', ')}</p>
		{#if made}
			<div class="flex gap-2">
				<input readonly value={linkUrl(made)} aria-label={t('Link')} class="h-9 min-w-0 flex-1 rounded-md border border-line bg-subtle px-2.5 font-mono text-xs" onfocus={(e) => e.currentTarget.select()} />
				<button
					type="button"
					class="flex h-9 items-center gap-1.5 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover"
					onclick={async () => (copied = made ? await copyText(linkUrl(made)) : false)}
				>
					{#if copied}<Check size={15} /> {t('Copied')}{:else}<Copy size={15} /> {t('Copy')}{/if}
				</button>
			</div>
			<p class="text-xs text-muted">{t('Whoever has it sees these as one folder, and takes them one by one or as one zip.')}</p>
		{:else}
			<form class="flex flex-col gap-4" onsubmit={submit}>
				<EndsField bind:ends />
				<label class="flex flex-col gap-1.5">
					<span class="font-medium">{t('Download limit')} <span class="font-normal text-muted">{t('(empty: none)')}</span></span>
					<input type="number" min="1" max="1000000" bind:value={limit} aria-label={t('Download limit')} class="h-9 rounded-md border border-line-strong bg-bg px-2.5" />
				</label>
				<div class="flex flex-col gap-1.5">
					<label class="flex items-center gap-2 font-medium"><input type="checkbox" bind:checked={usePassword} class="accent-[var(--kc-accent)]" /> {t('Password')}</label>
					{#if usePassword}<PasswordInput bind:value={password} required minlength={4} autocomplete="off" aria-label={t('Link password')} class="h-10 rounded-md border border-line-strong bg-bg px-3" />{/if}
				</div>
				{#if error}<p class="text-danger" role="alert">{error}</p>{/if}
				<div class="flex justify-end">
					<button type="submit" disabled={busy} class="h-10 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-60">{t('Create and copy link')}</button>
				</div>
			</form>
		{/if}
	</div>
</dialog>
