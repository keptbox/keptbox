<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import { ChevronLeft, ChevronRight, Download, FileQuestion, Folder, FolderOpen, Heart, Info, Maximize, Pencil, RotateCw, Trash2, X } from '@lucide/svelte';
	import { goto } from '$app/navigation';
	import { api, ApiError, ownerSource, previewKind, type ArchiveListing, type FileSource, type Node } from '#lib/api.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import { prompt } from './Dialog.svelte';
	import FileIcon, { kindOf } from './FileIcon.svelte';
	import PdfView from './PdfView.svelte';
	import OfficeView from './OfficeView.svelte';
	import ZoomPicture from './ZoomPicture.svelte';
	import { formatDate, formatSize } from './FileList.svelte';

	let {
		files,
		id,
		onclose,
		onnavigate,
		source = ownerSource,
		inline = false,
		reveal = false,
		onfullscreen
	}: { files: Node[]; id: string; onclose: () => void; onnavigate: (id: string) => void; source?: FileSource; inline?: boolean; reveal?: boolean; onfullscreen?: () => void } = $props(); // onfullscreen: beside the map, a way to the viewer over everything (K1731) // reveal: opened away from its folder, as from Photos

	// Inside a page, not over it (E4, K1017): the map's place keeps its photos beside it.
	const modal = $derived(!inline);

	type View =
		| { type: 'loading' }
		| { type: 'image' | 'video' | 'audio' | 'pdf' | 'office' }
		| { type: 'text'; text: string; truncated: boolean }
		| { type: 'archive'; listing: ArchiveListing }
		| { type: 'none'; reason?: string };

	// Phones cannot show a PDF inside a page, whatever they report: PdfView draws it.
	const embedsPdf = navigator.pdfViewerEnabled !== false && !matchMedia('(pointer: coarse)').matches;
	let dialog = $state<HTMLDialogElement>();
	// What was loaded, and for which file. A view is only used for the file it
	// was made for: while the next file loads, the previous view must not be
	// applied to it (an image view would try to load a text file as an image).
	let loaded = $state<{ id: string; view: View } | null>(null);
	let failedId = $state<string | null>(null);

	const index = $derived(files.findIndex((f) => f.id === id));
	const node = $derived(files[index]);
	const view = $derived<View>(loaded && loaded.id === node?.id ? loaded.view : { type: 'loading' });
	const mediaFailed = $derived(failedId === node?.id);

	// The file disappeared (deleted elsewhere): nothing left to show.
	$effect(() => {
		if (index < 0) onclose();
	});

	$effect(() => {
		if (modal) dialog?.showModal();
		else dialog?.show();
	});

	$effect(() => {
		const n = node;
		if (!n) return;
		const ctl = new AbortController();
		load(n, ctl.signal).then((v) => {
			if (!ctl.signal.aborted) loaded = { id: n.id, view: v };
		});
		return () => ctl.abort();
	});

	async function load(n: Node, signal: AbortSignal): Promise<View> {
		const kind = previewKind(n);
		try {
			if (kind === 'archive') return { type: 'archive', listing: await source.archive(n.id, signal) };
			if (kind === 'text') return { type: 'text', ...(await source.text(n.id, signal)) };
			await source.prepare?.(n.id, signal);
			return { type: kind };
		} catch (e) {
			if (e instanceof DOMException && e.name === 'AbortError') return { type: 'loading' };
			// "not text" simply means there is nothing to show; other errors are worth explaining.
			if (e instanceof ApiError && (e.code === 'not_text' || e.code === 'not_archive')) return { type: 'none' };
			return { type: 'none', reason: e instanceof Error ? e.message : undefined };
		}
	}

	// What the file is, as the app's Details says: a small card under the bar, there until closed.
	let details = $state(false);
	const typeOf = (n: Node) => (n.kind === 'dir' ? t('Folder') : n.mime || n.name.split('.').pop()?.toUpperCase() || '—');

	// A picture, video or song opened from inside an archive.
	let entry = $state<{ id: string; path: string } | null>(null);

	function entryKind(path: string): 'image' | 'video' | 'audio' | null {
		if (/\.(jpe?g|png|gif|webp|bmp|avif)$/i.test(path)) return 'image';
		if (/\.(mp4|m4v|webm)$/i.test(path)) return 'video';
		if (/\.(mp3|m4a|aac|ogg|oga|opus|flac|wav)$/i.test(path)) return 'audio';
		return null;
	}

	// While a film plays the arrows go with its own controls, at a move of the mouse or a touch they are back.
	let playing = $state(false);
	let still = $state(false);
	let reading = $state(false);
	let rest: ReturnType<typeof setTimeout> | undefined;

	// A picture is shown with nothing around it after a click, or when the mouse rests. The bar lies over
	// it, so that nothing moves when it goes.
	const media = $derived(!!node && ['image', 'video'].includes(previewKind(node)));
	let clearedAt = $state<{ x: number; y: number } | null>(null);
	const isPicture = $derived(!!node && previewKind(node) === 'image');
	const barAway = $derived((isPicture && (still || !!clearedAt)) || (view.type === 'video' && playing && still));
	const arrowsAway = $derived(barAway);

	function stirred(e?: PointerEvent) {
		// Brought back by moving the mouse, not by the little it moves while clicking.
		if (clearedAt && e?.pointerType === 'mouse' && Math.hypot(e.clientX - clearedAt.x, e.clientY - clearedAt.y) > 12) clearedAt = null;
		still = false;
		clearTimeout(rest);
		rest = setTimeout(() => (still = true), 2500);
	}

	function pictureClicked(e: MouseEvent) {
		clearedAt = clearedAt ? null : { x: e.clientX, y: e.clientY };
	}

	// The picture at the size that fills a screen, at once. The original only when zoomed. An animated or
	// drawn one, or one with no server-made picture, comes as it is.
	const asItIs = (n: Node) => !!source.thumbnail || !!source.bytes || /\.(gif|svg)$/i.test(n.name);
	const pictureUrl = (n: Node) => (asItIs(n) ? source.contentUrl(n.id) : source.thumbnailUrl(n, 2048));

	// What is on screen stays until the next is decoded: no blank and no blurry one in between.
	let picture = $state<{ id: string; url: string; name: string } | null>(null);
	let zoomed = $state(false);

	$effect(() => {
		const n = node;
		if (!n || previewKind(n) !== 'image') {
			picture = null;
			return;
		}
		// A file that has to be got ready first (the vault's) is ready when its view says so.
		if (view.type !== 'image') return;
		let gone = false;
		zoomed = false;
		const url = pictureUrl(n);
		const next = new Image();
		next.src = url;
		next.decode().then(
			() => {
				if (!gone) picture = { id: n.id, url, name: n.name };
			},
			() => {
				// No server-made picture for this one: the file itself, whose own failure says so.
				if (!gone) picture = { id: n.id, url: source.contentUrl(n.id), name: n.name };
			}
		);
		// The neighbours are ready when they are asked for.
		for (const near of [files[index + 1], files[index - 1], files[index + 2]]) {
			if (near && previewKind(near) === 'image' && !source.prepare) new Image().src = pictureUrl(near);
		}
		return () => {
			gone = true;
		};
	});

	// Quarter turns of a picture or a film, in the view only: the file is left as it is, as in the app.
	let turns = $state<Record<string, number>>({});
	const turn = () => (turns[node.id] = ((turns[node.id] ?? 0) + 1) % 4);
	let room = $state<DOMRectReadOnly>(); // without its padding, which it has beside the map
	const filmTurns = $derived(turns[node?.id] ?? 0);
	const filmStyle = $derived((filmTurns % 2 ? `flex-shrink: 0; max-width: ${room?.height ?? 0}px; max-height: ${room?.width ?? 0}px; ` : '') + (filmTurns ? `transform: rotate(${filmTurns * 90}deg)` : ''));

	// A finger going sideways turns the page. Not on the film's own bar, where it seeks.
	let touch: { x: number; y: number } | null = null;

	function touched(e: TouchEvent) {
		const p = e.touches[0];
		const el = e.target as HTMLElement;
		const r = el.getBoundingClientRect();
		// The film's bar turns with it: below, at the left, above, at the right.
		const fromBar = [r.bottom - p.clientY, p.clientX - r.left, p.clientY - r.top, r.right - p.clientX][filmTurns];
		const onBar = el.tagName === 'VIDEO' && fromBar < 72;
		touch = e.touches.length === 1 && !onBar ? { x: p.clientX, y: p.clientY } : null;
	}

	function letGo(e: TouchEvent) {
		const p = e.changedTouches[0];
		if (!touch || !['image', 'video'].includes(view.type) || zoomed) return (touch = null); // zoomed, a finger moves the picture
		const dx = p.clientX - touch.x;
		if (Math.abs(dx) > 70 && Math.abs(dx) > 2 * Math.abs(p.clientY - touch.y)) step(dx < 0 ? 1 : -1);
		touch = null;
	}

	function step(delta: number) {
		const next = files[index + delta];
		if (next) onnavigate(next.id);
	}

	function onkeydown(e: KeyboardEvent) {
		const t = e.target as HTMLElement;
		if (['VIDEO', 'AUDIO', 'IFRAME', 'INPUT', 'TEXTAREA'].includes(t.tagName)) return;
		if (e.key === 'ArrowLeft') (e.preventDefault(), step(-1));
		else if (e.key === 'ArrowRight') (e.preventDefault(), step(1));
		else if (e.key === 'Escape' && !modal) (e.preventDefault(), onclose()); // a modal one has its cancel
	}

	function download() {
		if (source.save) {
			source.save(node).catch(() => toasts.error(new Error(t('This file could not be decrypted. It may have been changed or damaged.'))));
			return;
		}
		const a = document.createElement('a');
		a.href = source.contentUrl(node.id, true);
		a.download = node.name;
		a.click();
	}

	// One's own files can be renamed and put away from here, as in the app. The list follows through
	// the live updates, which also bring the new name here.
	const mine = $derived(source === ownerSource);

	// Shown at once; the list behind catches up when it next loads.
	let hearts = $state<Record<string, boolean>>({});
	const hearted = $derived(hearts[node?.id] ?? !!node?.favorite);

	async function toggleFavorite() {
		const id = node.id, on = !hearted;
		hearts[id] = on;
		try {
			await api.setFavorite(id, on);
		} catch (e) {
			hearts[id] = !on;
			toasts.error(e);
		}
	}

	async function rename() {
		const n = node;
		const name = await prompt({ title: t('Rename'), label: t('New name'), value: n.name, confirm: t('Rename'), selectStem: true });
		if (!name || name === n.name) return;
		try {
			await api.rename(n, name);
			toasts.success(t('Renamed to “{name}”', { name }));
		} catch (e) {
			toasts.error(e);
		}
	}

	async function moveToTrash() {
		const n = node, next = files[index + 1] ?? files[index - 1];
		try {
			await api.trash(n);
			// No question before it; the way back is in the toast (K1737).
			toasts.undoable(t('Moved “{name}” to the trash', { name: n.name }), t('Undo'), () =>
				api.restore(n.id).then(
					() => toasts.success(t('“{name}” is back', { name: n.name })),
					(e) => toasts.error(e)
				)
			);
			if (next) onnavigate(next.id);
			else onclose();
		} catch (e) {
			toasts.error(e);
		}
	}
</script>

{#if node}
	<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
	<dialog
		bind:this={dialog}
		aria-label={node.name}
		class={['m-0 max-h-none max-w-none bg-[#0f1113] p-0 text-[#e6e8eb] backdrop:bg-black', modal ? 'h-dvh w-dvw' : 'absolute inset-0 z-20 h-full w-full']}
		{onkeydown}
		oncancel={(e) => (e.preventDefault(), onclose())}
	>
		<div class="flex h-full max-md:flex-col">
		<div class="relative flex min-h-0 min-w-0 flex-1 flex-col">
			<!-- Reading a PDF: a tap puts the bar and the arrows away, another brings them. Over a picture or a film the bar lies on top, so that nothing moves when it goes. -->
			<!-- Beside the map (E4) nothing lies over the photo (the owner, 2026-11-16): the bar above it, the
			     arrows in the room on its sides. -->
			<header class={['flex h-14 shrink-0 items-center gap-3 px-3 transition-opacity max-sm:gap-0.5 max-sm:px-1.5 md:px-4', media && modal ? 'absolute inset-x-0 top-0 z-20 bg-black/60' : 'border-b border-white/10', reading && view.type === 'pdf' && 'hidden', barAway && modal && 'opacity-0', clearedAt && modal && 'pointer-events-none']}>
				<button type="button" class="grid size-9 place-items-center rounded-md hover:bg-white/10" aria-label={t('Close preview')} onclick={onclose}>
					<X size={20} />
				</button>
				<span class="shrink-0 max-sm:hidden"><FileIcon kind={kindOf(node.name)} /></span>
				<div class="min-w-0 flex-1">
					<!-- A click on the name renames it, where it is one's own (K1031). -->
					{#if mine}
						<h2 class="truncate font-medium"><button type="button" class="max-w-full truncate rounded px-1 -mx-1 text-start hover:bg-white/10" title={t('Rename')} aria-label={t('Rename {name}', { name: node.name })} onclick={rename}>{node.name}</button></h2>
					{:else}
						<h2 class="truncate font-medium" title={node.name}>{node.name}</h2>
					{/if}
					<p class="text-xs text-white/50">{formatSize(node.size)} · {formatDate(node.mtime)} · {index + 1} of {files.length}</p>
				</div>
				<!-- Where it lies, from Photos or a kind's list, with it shown there (K1707). -->
				{#if reveal && mine && node.parent_id}
					<button type="button" class="grid size-9 place-items-center rounded-md hover:bg-white/10" aria-label={t('Show in folder')} title={t('Show in folder')} onclick={() => { const n = node; onclose(); goto(`/folder/${n.parent_id}?show=${n.id}`); }}><FolderOpen size={16} /></button>
				{/if}
				{#if mine}
					<button type="button" class="grid size-9 place-items-center rounded-md hover:bg-white/10" aria-label={hearted ? t('Remove from favorites') : t('Add to favorites')} aria-pressed={hearted} title={hearted ? t('Remove from favorites') : t('Add to favorites')} onclick={toggleFavorite}><Heart size={16} class={hearted ? 'fill-red-500 text-red-500' : ''} /></button>
				{/if}
				{#if media}
					<button type="button" class="grid size-9 shrink-0 place-items-center rounded-md hover:bg-white/10" aria-label={t('Rotate')} title={t('Rotate')} onclick={turn}><RotateCw size={16} /></button>
				{/if}
				{#if mine}
					<!-- In the map's room and on a phone the bar is short (K1731): the name renames there. -->
					{#if !inline}<button type="button" class="grid size-9 place-items-center rounded-md hover:bg-white/10 max-sm:hidden" aria-label={t('Rename')} title={t('Rename')} onclick={rename}><Pencil size={16} /></button>{/if}
					<button type="button" class="grid size-9 place-items-center rounded-md hover:bg-white/10" aria-label={t('Move to trash')} title={t('Move to trash')} onclick={moveToTrash}><Trash2 size={16} /></button>
				{/if}
				<button type="button" class={['grid size-9 place-items-center rounded-md hover:bg-white/10', details && 'bg-white/15']} aria-label={t('Details')} title={t('Details')} aria-pressed={details} onclick={() => (details = !details)}><Info size={16} /></button>
				<button type="button" class={['flex h-9 items-center gap-2 rounded-md hover:bg-white/10', inline ? 'w-9 justify-center' : 'px-3']} aria-label={t('Download')} title={t('Download')} onclick={download}>
					<Download size={16} /> {#if !inline}<span class="max-sm:hidden">{t('Download')}</span>{/if}
				</button>
				{#if onfullscreen}
					<button type="button" class="grid size-9 place-items-center rounded-md hover:bg-white/10" aria-label={t('Full screen')} title={t('Full screen')} onclick={onfullscreen}><Maximize size={16} /></button>
				{/if}
			</header>
			{#if details}
				<dl class="absolute end-3 top-16 z-30 grid w-64 grid-cols-[auto_1fr] gap-x-4 gap-y-2 rounded-lg bg-black/75 p-4 text-sm backdrop-blur" aria-label={t('Details')}>
					<dt class="text-white/55">{t('Type')}</dt><dd class="truncate">{typeOf(node)}</dd>
					<dt class="text-white/55">{t('Size')}</dt><dd class="tabular-nums">{formatSize(node.size)}</dd>
					<dt class="text-white/55">{t('Modified')}</dt><dd>{formatDate(node.mtime)}</dd>
					{#if node.taken_at}<dt class="text-white/55">{t('Taken')}</dt><dd>{formatDate(node.taken_at)}</dd>{/if}
				</dl>
			{/if}

			<!-- svelte-ignore a11y_no_static_element_interactions -->
			<div bind:contentRect={room} class={['relative flex min-h-0 flex-1 items-center justify-center', !modal && 'px-14 py-3']} onpointermove={(e) => stirred(e)} onpointerdown={(e) => stirred(e)} ontouchstart={touched} ontouchend={letGo}>
				{#if index > 0}
					<button
						type="button"
						class={['absolute start-2 z-10 grid size-10 place-items-center rounded-full bg-black/60 transition-opacity hover:bg-black/80', ((arrowsAway && modal) || (reading && view.type === 'pdf')) && 'pointer-events-none opacity-0']}
						aria-label={t('Previous file')}
						onclick={() => step(-1)}
					>
						<ChevronLeft size={22} />
					</button>
				{/if}
				{#if index < files.length - 1}
					<button
						type="button"
						class={['absolute end-2 z-10 grid size-10 place-items-center rounded-full bg-black/60 transition-opacity hover:bg-black/80', ((arrowsAway && modal) || (reading && view.type === 'pdf')) && 'pointer-events-none opacity-0']}
						aria-label={t('Next file')}
						onclick={() => step(1)}
					>
						<ChevronRight size={22} />
					</button>
				{/if}

				{#if isPicture && picture && !mediaFailed}
					<ZoomPicture fit={picture.url} full={source.contentUrl(picture.id)} name={picture.name} turns={turns[picture.id] ?? 0} away={arrowsAway} onclick={pictureClicked} onzoom={(z) => (zoomed = z)} onerror={() => (failedId = picture?.id ?? null)} {onfullscreen} />
				{:else if view.type === 'loading' || (isPicture && !mediaFailed)}
					<div class="flex flex-col items-center gap-3">
						<div class="size-6 animate-spin rounded-full border-2 border-white/20 border-t-white/70" role="status" aria-label={t('Loading')}></div>
						{#if source.percent?.() !== null && source.percent}<p class="text-white/60 tabular-nums">{source.percent()}%</p>{/if}
					</div>
				{:else if mediaFailed}
					{@render none(t('Your browser cannot play this file. Download it to open it in another app.'))}
				{:else if view.type === 'video'}
					{#key node.id}
						<!-- svelte-ignore a11y_media_has_caption -->
						<video src={source.contentUrl(node.id)} controls class="max-h-full max-w-full" style={filmStyle} onerror={() => (failedId = node.id)} onplay={() => ((playing = true), stirred())} onpause={() => (playing = false)}></video>
					{/key}
				{:else if view.type === 'audio'}
					{#key node.id}
						<audio src={source.contentUrl(node.id)} controls class="w-[min(32rem,calc(100%-7.5rem))]" onerror={() => (failedId = node.id)}></audio>
					{/key}
				{:else if view.type === 'pdf'}
					{#key node.id}
						{#if embedsPdf && !source.bytes}
							<iframe src={source.contentUrl(node.id)} title={node.name} class="h-full w-full max-w-5xl border-0 bg-white"></iframe>
						{:else}
							<PdfView url={source.contentUrl(node.id)} bytes={source.bytes && (() => source.bytes!(node.id))} onfail={() => (failedId = node.id)} ontap={() => (reading = !reading)} {reading} />
						{/if}
					{/key}
				{:else if view.type === 'office'}
					{#key node.id}
						<div class="h-full w-full max-w-5xl"><OfficeView url={source.contentUrl(node.id)} name={node.name} size={node.size} bytes={source.bytes && (() => source.bytes!(node.id))} /></div>
					{/key}
				{:else if view.type === 'text'}
					<div class="h-full w-full max-w-5xl overflow-auto px-4 py-4 md:px-8">
						<pre class="font-mono text-[13px] leading-relaxed break-words whitespace-pre-wrap">{view.text}</pre>
						{#if view.truncated}
							<p class="mt-4 border-t border-white/10 pt-3 text-white/50">{t('Only the beginning of this file is shown. Download it to see everything.')}</p>
						{/if}
					</div>
				{:else if view.type === 'archive' && entry?.id === node.id}
					{@const url = `${source.archiveEntryUrl(node.id, entry.path)}&inline=1`}
					<div class="flex h-full w-full flex-col items-center gap-2 p-3">
						<button type="button" class="flex h-10 shrink-0 items-center gap-2 self-start rounded-md px-3 hover:bg-white/10" onclick={() => (entry = null)}>
							<ChevronLeft size={18} class="rtl:rotate-180" /> {t('Back to the archive')}
						</button>
						<p class="max-w-full shrink-0 truncate text-white/60">{entry.path}</p>
						<div class="flex min-h-0 w-full flex-1 items-center justify-center">
							{#if entryKind(entry.path) === 'image'}
								<img src={url} alt={entry.path} class="max-h-full max-w-full object-contain" />
							{:else if entryKind(entry.path) === 'video'}
								<!-- svelte-ignore a11y_media_has_caption -->
								<video src={url} controls class="max-h-full max-w-full"></video>
							{:else}
								<audio src={url} controls class="w-[min(32rem,100%)]"></audio>
							{/if}
						</div>
					</div>
				{:else if view.type === 'archive'}
					<div class="h-full w-full max-w-4xl overflow-auto px-4 py-4 md:px-8">
						{@render archive(view.listing)}
					</div>
				{:else if view.type === 'none'}
					{@render none(view.reason)}
				{/if}
			</div>
		</div>
		</div>
	</dialog>
{/if}

{#snippet none(reason?: string)}
	<div class="flex flex-col items-center gap-3 px-6 text-center">
		<FileQuestion size={44} strokeWidth={1.4} class="text-white/40" />
		<p class="font-medium">{t('No preview available')}</p>
		<p class="max-w-sm text-white/60">{reason ?? t('This kind of file cannot be shown here yet. You can still download it.')}</p>
		<button type="button" class="mt-2 flex h-9 items-center gap-2 rounded-md bg-white/10 px-4 hover:bg-white/20" onclick={download}>
			<Download size={16} /> {t('Download')}
		</button>
	</div>
{/snippet}

{#snippet archive(l: ArchiveListing)}
	<p class="mb-3 text-white/60">
		{l.entries.length}{l.truncated ? '+' : ''} items in this {l.format.toUpperCase()} archive. Pictures, videos and music open here without unpacking anything; everything else can be downloaded on its own.
	</p>
	{#if l.entries.some((e) => e.encrypted)}
		<p class="mb-3 text-amber-300/90">{t('Some files are password protected and cannot be downloaded from here.')}</p>
	{/if}
	<ul class="divide-y divide-white/5 rounded-lg border border-white/10">
		{#each l.entries as e, i (i)}
			<li class="flex h-10 items-center gap-3 px-3">
				{#if e.dir}
					<Folder size={16} class="shrink-0 text-white/50" />
					<span class="min-w-0 flex-1 truncate text-white/70">{e.path}</span>
				{:else}
					<FileIcon kind={kindOf(e.path)} size={16} />
					{#if !e.encrypted && entryKind(e.path)}
						<button type="button" class="min-w-0 flex-1 truncate text-start underline-offset-2 hover:underline" title={e.path} onclick={() => (entry = { id: node.id, path: e.path })}>{e.path}</button>
					{:else}
						<span class="min-w-0 flex-1 truncate" title={e.path}>{e.path}</span>
					{/if}
					<span class="shrink-0 text-xs text-white/50 tabular-nums">{formatSize(e.size)}</span>
					{#if !e.encrypted}
						<a
							class="grid size-8 shrink-0 place-items-center rounded-md hover:bg-white/10"
							href={source.archiveEntryUrl(node.id, e.path)}
							download
							aria-label={t('Download {path}', { path: e.path })}
						>
							<Download size={15} />
						</a>
					{/if}
				{/if}
			</li>
		{/each}
	</ul>
	{#if l.truncated}
		<p class="mt-3 text-white/50">{t('Only the first {n} items are listed.', { n: l.entries.length })}</p>
	{/if}
{/snippet}
