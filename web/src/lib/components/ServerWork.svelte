<script lang="ts">
	// What the server does by itself, now: how far it is with the faces and the text in photos, in plain words, and whether
	// each is on (the owner, 2026-12-23: "what is the server doing?"). Looked at again while there is something to follow.
	import { ChevronRight, ScanFace, ScanText } from '@lucide/svelte';
	import { onDestroy, onMount } from 'svelte';
	import { api, type AdminFaces, type AdminPhotoText } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { formatSize } from './FileList.svelte';

	let { onopen }: { onopen: () => void } = $props();
	let faces = $state<AdminFaces | null>(null);
	let text = $state<AdminPhotoText | null>(null);
	let timer: ReturnType<typeof setTimeout> | undefined;
	let gone = false;

	type Work = { on: boolean; ready: boolean; read: number; photos: number; download?: { file: string; done: number; total: number; error: string } };
	const ofFaces = $derived<Work | null>(faces && { on: faces.model !== 'off', ready: faces.available, read: faces.scanned ?? 0, photos: faces.photos ?? 0, download: faces.download });
	const ofText = $derived<Work | null>(text && { on: text.on, ready: text.available, read: text.read, photos: text.photos, download: text.download });
	const busy = (w: Work | null) => !!w && w.on && (!!w.download?.file || w.read < w.photos);

	async function look() {
		[faces, text] = await Promise.all([api.adminFaces().catch(() => faces), api.adminPhotoText().catch(() => text)]);
		if (!gone && (busy(ofFaces) || busy(ofText))) timer = setTimeout(look, 5000);
	}
	onMount(() => void look());
	onDestroy(() => ((gone = true), clearTimeout(timer)));

	function said(w: Work): string {
		if (!w.on) return t('Off');
		if (w.download?.file) return t('Downloading the model: {done} of {total}', { done: formatSize(w.download.done), total: formatSize(w.download.total) });
		if (w.download?.error) return t('It did not work: {why}. It is tried again in a while.', { why: w.download.error });
		if (!w.ready) return t('Getting ready');
		if (w.read < w.photos) return t('Working: {n} of {total} photos read', { n: w.read.toLocaleString(), total: w.photos.toLocaleString() });
		return t('Done: all {n} photos read. New ones are read as they come.', { n: w.photos.toLocaleString() });
	}
</script>

{#snippet line(Icon: typeof ScanFace, title: string, about: string, w: Work)}
	<li>
		<button type="button" class="flex w-full items-center gap-3 px-3 py-3 text-start hover:bg-hover" onclick={onopen}>
			<Icon size={18} class={['shrink-0', busy(w) ? 'text-accent' : 'text-muted']} />
			<span class="min-w-0 flex-1">
				<span class="block font-medium">{title}</span>
				<span class="block text-sm text-muted">{about}</span>
				<span class={['mt-0.5 block text-sm', w.on && w.download?.error ? 'text-danger' : w.on ? 'text-fg' : 'text-muted']} role="status">{said(w)}</span>
				{#if busy(w) && w.photos && !w.download?.file}
					<span class="mt-1.5 block h-1.5 max-w-md rounded-full bg-line"><span class="block h-1.5 rounded-full bg-accent transition-[width]" style="width: {(w.read / w.photos) * 100}%"></span></span>
				{/if}
			</span>
			<ChevronRight size={16} class="shrink-0 text-faint" />
		</button>
	</li>
{/snippet}

{#if ofFaces || ofText}
	<section class="shrink-0 px-4 pb-8 md:px-6" aria-label={t('What the server is doing')}>
		<h2 class="mb-2 font-semibold">{t('What the server is doing')}</h2>
		<ul class="max-w-3xl divide-y divide-line overflow-hidden rounded-lg border border-line">
			{#if ofFaces}{@render line(ScanFace, t('Faces in photos'), t('Groups your photos by the people in them.'), ofFaces)}{/if}
			{#if ofText}{@render line(ScanText, t('Text in photos'), t('Lets search find what is written in a photo.'), ofText)}{/if}
		</ul>
	</section>
{/if}
