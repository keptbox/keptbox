<script lang="ts">
	// The text in photos (ADR 0071): off until the administrator turns it on, with what it takes said first.
	import { onDestroy, onMount } from 'svelte';
	import { api, type AdminPhotoText } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import { formatSize } from './FileList.svelte';

	let now = $state<AdminPhotoText | null>(null);
	let busy = $state(false);
	let timer: ReturnType<typeof setTimeout> | undefined;
	let gone = false;

	// Looked at again while there is something to follow: often at first, then as slowly as it goes.
	async function look(next = 2000) {
		clearTimeout(timer);
		now = await api.adminPhotoText().catch(() => now);
		if (!gone && now?.on && (now.download?.file || now.read < now.photos)) timer = setTimeout(() => look(Math.min(next * 1.5, 15_000)), next);
	}
	onMount(() => void look());
	onDestroy(() => ((gone = true), clearTimeout(timer)));

	async function turn(on: boolean) {
		busy = true;
		try {
			await api.setAdminPhotoText(on);
			await look();
		} catch (e) {
			toasts.error(e);
		} finally {
			busy = false;
		}
	}
</script>

{#if now}
	{@const d = now.download}
	<section class="rounded-xl border border-line p-4" aria-label={t('Text in photos')}>
		<h2 class="mb-1 font-semibold">{t('Text in photos')}</h2>
		<p class="text-sm text-muted">{t('Reads what is written in photos, such as receipts, signs and screenshots, so that search finds them. Everything is read on this server.')}</p>
		<p class="mt-2 text-sm text-muted">{t('For languages written with Latin letters. It downloads 13 MB once, uses about 0.7 GB of memory while it reads, and takes hours for a big library.')}</p>
		{#if d?.file}
			<div class="mt-3" role="status">
				<p class="text-sm">{t('Downloading the model: {done} of {total}', { done: formatSize(d.done), total: formatSize(d.total) })}</p>
				<div class="mt-1 h-1.5 rounded-full bg-line"><div class="h-1.5 rounded-full bg-accent transition-[width]" style="width: {d.total ? (d.done / d.total) * 100 : 0}%"></div></div>
			</div>
		{:else if now.on && d?.error}
			<p class="mt-3 text-sm text-danger" role="alert">{t('It did not work: {why}. It is tried again in a while.', { why: d.error })}</p>
		{:else if now.on && !now.available}
			<p class="mt-3 text-sm">{t('Not ready yet: it is fetched on the first start, or turned off.')}</p>
		{:else if now.on && now.photos}
			<div class="mt-3" role="status" data-text-reading>
				<p class="text-sm">{t('Photos read for text: {n} of {total}', { n: now.read.toLocaleString(), total: now.photos.toLocaleString() })}</p>
				<div class="mt-1 h-1.5 rounded-full bg-line"><div class="h-1.5 rounded-full bg-accent transition-[width]" style="width: {(now.read / now.photos) * 100}%"></div></div>
			</div>
		{/if}
		{#if !now.on && now.read}<p class="mt-3 text-sm text-muted">{t('Off. What was read before is still found.')}</p>{/if}
		<button type="button" disabled={busy} class={['mt-3 h-10 rounded-md px-4 text-sm font-medium disabled:opacity-60', now.on ? 'border border-line-strong hover:bg-hover' : 'bg-accent text-accent-fg hover:opacity-90']} onclick={() => turn(!now!.on)}>{now.on ? t('Turn off') : t('Turn on')}</button>
	</section>
{/if}
