<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import { Archive, X } from '@lucide/svelte';
	import { onMount } from 'svelte';
	import { api, type Node } from '#lib/api.ts';
	import { confirm } from './Dialog.svelte';
	import Field from './Field.svelte';
	import PasswordInput from './PasswordInput.svelte';

	let {
		parentId,
		items,
		onclose,
		ondone,
		ontrash
	}: { parentId: string; items: Node[]; onclose: () => void; ondone: () => void; ontrash: (items: Node[]) => void } = $props();

	let dialog = $state<HTMLDialogElement>();
	let name = $state(t('Archive'));
	let usePassword = $state(false);
	let password = $state('');
	let busy = $state(false);
	let error = $state('');

	onMount(() => {
		if (items.length === 1) name = items[0].name.replace(/\.[^.]+$/, '');
		dialog?.showModal();
	});

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = '';
		try {
			const n = await api.compress(parentId, name, items.map((i) => i.id), usePassword ? password : undefined);
			dialog?.close();
			ondone();
			const remove = await confirm({
				title: t('“{name}” is ready', { name: n.name }),
				body: items.length === 1 ? t('Move “{name}” to the trash, now that it is in the zip?', { name: items[0].name }) : t('Move the {n} original items to the trash, now that they are in the zip?', { n: items.length }),
				confirm: t('Move to trash')
			});
			if (remove) ontrash(items);
			onclose();
		} catch (err) {
			error = err instanceof Error ? err.message : t('Could not make the zip');
		} finally {
			busy = false;
		}
	}
</script>

<dialog
	bind:this={dialog}
	aria-label={t('Compress')}
	class="m-auto w-[min(34rem,calc(100vw-2rem))] rounded-xl border border-line bg-bg p-0 text-fg shadow-pop backdrop:bg-black/40"
	oncancel={(e) => (e.preventDefault(), !busy && onclose())}
>
	<form class="flex flex-col gap-4 p-5" onsubmit={submit}>
		<div class="flex items-center gap-3">
			<Archive size={18} class="text-accent" />
			<h2 class="me-auto text-base font-semibold">{items.length === 1 ? t('Compress “{name}”', { name: items[0].name }) : t('Compress {n} items', { n: items.length })}</h2>
			<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Close')} disabled={busy} onclick={onclose}><X size={18} /></button>
		</div>
		<Field label={t('Zip name')} bind:value={name} required autocomplete="off" />
		<div class="flex flex-col gap-1.5">
			<label class="flex items-center gap-2 font-medium">
				<input type="checkbox" bind:checked={usePassword} class="accent-[var(--kc-accent)]" /> {t('Protect with a password')}
			</label>
			{#if usePassword}
				<PasswordInput bind:value={password} required minlength={4} autocomplete="off" aria-label={t('Zip password')} placeholder={t('At least 4 characters')} class="h-10 rounded-md border border-line-strong bg-bg px-3" />
				<p class="text-xs text-muted">{t('AES-256. Keep the password safe: without it the zip cannot be opened, here or anywhere.')}</p>
			{/if}
		</div>
		{#if error}<p class="text-danger" role="alert">{error}</p>{/if}
		<div class="flex justify-end">
			<button type="submit" disabled={busy} class="h-10 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-60">
				{busy ? t('Compressing…') : t('Compress')}
			</button>
		</div>
	</form>
</dialog>
