<script lang="ts" module>
	import type { Component } from 'svelte';
	export type ViewerTool = { label: string; icon: Component; action: (n: Node) => void };
</script>

<script lang="ts">
	import { locale, t } from '#lib/i18n/index.svelte.ts';
	import { Check, ChevronLeft, ChevronRight, CirclePlay, Crop, Download, FileQuestion, Folder, FolderOpen, Heart, Info, Maximize, Pencil, Play, RotateCcw, RotateCw, Square, Trash2, X } from '@lucide/svelte';
	import { goto } from '$app/navigation';
	import { untrack } from 'svelte';
	import { MediaQuery } from 'svelte/reactivity';
	import { slide } from 'svelte/transition';
	import { deleteNodes } from '#lib/photoActions.svelte.ts';
	import { api, ApiError, hasThumbnail, isPhonePhoto, ownerSource, previewKind, type ArchiveListing, type FileSource, type Node, type TextPreview } from '#lib/api.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import { hasDialog, prompt } from './Dialog.svelte';
	import FileIcon, { kindOf } from './FileIcon.svelte';
	import PdfView from './PdfView.svelte';
	import OfficeView from './OfficeView.svelte';
	import ModelView from './ModelView.svelte';
	import ZoomPicture from './ZoomPicture.svelte';
	import PhotoInfo from './PhotoInfo.svelte';
	import EditPhoto from './EditPhoto.svelte';
	import NoteMarkdown from './NoteMarkdown.svelte';
	import { noteFiles } from '#lib/note-files.ts';
	import { filmPlace, noteFilmPlace } from '#lib/film-places.ts';
	import { film, filmSpeeds, stepSpeed } from '#lib/film.svelte.ts';
	import NewTextDialog from './NewTextDialog.svelte';
	import { editableTextName, markdownName } from '#lib/text-editor.ts';
	import { dates, formatDate, formatSize } from './FileList.svelte';

	let {
		files,
		id,
		onclose,
		onnavigate,
		source = ownerSource,
		inline = false,
		reveal = false,
		tools = [],
		onfullscreen
	}: { files: Node[]; id: string; onclose: () => void; onnavigate: (id: string) => void; source?: FileSource; inline?: boolean; reveal?: boolean; tools?: ViewerTool[]; onfullscreen?: () => void } = $props(); // tools: what else this page can do with the file shown // onfullscreen: beside the map, a way to the viewer over everything (K1731) // reveal: opened away from its folder, as from Photos

	// Inside a page, not over it (E4, K1017): the map's place keeps its photos beside it.
	const modal = $derived(!inline);

	type View =
		| { type: 'loading' }
		| { type: 'image' | 'video' | 'audio' | 'pdf' | 'office' | 'model' | 'blend' }
		| ({ type: 'text' } & TextPreview)
		| { type: 'archive'; listing: ArchiveListing }
		| { type: 'none'; reason?: string };

	// Phones cannot show a PDF inside a page, whatever they report: PdfView draws it.
	const embedsPdf = navigator.pdfViewerEnabled !== false && !matchMedia('(pointer: coarse)').matches;
	let dialog = $state<HTMLDialogElement>();
	// What was loaded, and for which file. A view is only used for the file it
	// was made for: while the next file loads, the previous view must not be
	// applied to it (an image view would try to load a text file as an image).
	let loaded = $state<{ id: string; rev: number; view: View } | null>(null);
	let failedId = $state<string | null>(null);
	let blendless = $state<string | null>(null); // the Blender file with no small picture in it
	let refreshText = $state(0);

	const index = $derived(files.findIndex((f) => f.id === id));
	let edited = $state<Record<string, Node>>({}); // turned or cropped here, until the list behind has it too
	const node = $derived.by(() => {
		const n = files[index], now = n && edited[n.id];
		return now && now.rev > n.rev ? { ...n, rev: now.rev, size: now.size } : n;
	});
	const view = $derived<View>(loaded && loaded.id === node?.id && loaded.rev === node?.rev ? loaded.view : { type: 'loading' });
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
		const refresh = refreshText;
		if (!n) return;
		const ctl = new AbortController();
		load(n, ctl.signal).then((v) => {
			if (!ctl.signal.aborted && refresh === refreshText) loaded = { id: n.id, rev: n.rev, view: v };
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

	let details = $state(false);
	let infoButton = $state<HTMLButtonElement>();
	const wide = new MediaQuery('(min-width: 768px)');
	const reducedMotion = new MediaQuery('(prefers-reduced-motion: reduce)');
	const photoInfo = $derived(/^(image|video)\//.test(node?.mime ?? ''));
	const typeOf = (n: Node) => (n.kind === 'dir' ? t('Folder') : n.mime || n.name.split('.').pop()?.toUpperCase() || '—');

	function closeDetails() {
		details = false;
		infoButton?.focus();
	}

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

	let slides = $state(false); // the slideshow, below

	// A picture is shown with nothing around it after a click, and only then: the bar and the date stay while one
	// looks (the owner, 2026-12-22). The bar lies over it, so that nothing moves when it goes.
	const media = $derived(!!node && ['image', 'video'].includes(previewKind(node)));
	let clearedAt = $state<{ x: number; y: number } | null>(null);
	const isPicture = $derived(!!node && previewKind(node) === 'image');
	const barAway = $derived(!details && !hasDialog() && (slides || (isPicture && !!clearedAt) || (view.type === 'video' && playing && still)));
	const arrowsAway = $derived(barAway);

	// The slideshow, as in the app: a picture has its time, a film goes to its end, after the last comes the first, and
	// what is neither is passed over. The mouse, a tap or a key ends it; the arrows and a swipe go on with it.
	const slideTime = 4000;
	const isMedia = (n: Node) => ['image', 'video'].includes(previewKind(n));
	const slidable = $derived(modal && media && files.filter(isMedia).length > 1);
	let mouse: { x: number; y: number } | null = null;

	function nextSlide() {
		for (let i = 1; i < files.length; i++) {
			const next = files[(index + i) % files.length];
			if (isMedia(next)) return onnavigate(next.id);
		}
		slides = false;
	}

	$effect(() => {
		if (!slides || !node) return;
		if (details || hasDialog()) {
			slides = false;
			return;
		}
		// From when it is on screen, however long it took to come.
		if (!mediaFailed && (!isPicture || zoomed || picture?.id !== node.id)) return;
		const timer = setTimeout(nextSlide, slideTime);
		return () => clearTimeout(timer);
	});

	// Nobody touches the screen meanwhile. Browsers give this over HTTPS only.
	$effect(() => {
		if (!slides) return;
		mouse = null;
		const lock = navigator.wakeLock?.request('screen').catch(() => null);
		return () => void lock?.then((l) => l?.release());
	});

	const pointers = new Set<number>();
	let usingControls = false;
	let wasAway = false;

	function stirred(e?: PointerEvent) {
		if (e?.pointerType === 'mouse' && clearedAt && Math.hypot(e.clientX - clearedAt.x, e.clientY - clearedAt.y) > 12) clearedAt = null;
		still = false;
		clearTimeout(rest);
		if (!details && !hasDialog() && !usingControls && pointers.size === 0) {
			rest = setTimeout(() => (still = true), 3000);
		}
	}

	// Give each new file and each return from an overlay a full interval.
	$effect(() => {
		if (!node?.id || !modal || !media) return;
		if (details || hasDialog()) {
			clearedAt = null;
			return;
		}
		stirred();
		return () => clearTimeout(rest);
	});

	function pointerMoved(e: PointerEvent) {
		if (slides && e.pointerType === 'mouse') {
			mouse ??= { x: e.clientX, y: e.clientY };
			if (Math.hypot(e.clientX - mouse.x, e.clientY - mouse.y) > 12) slides = false;
		}
		usingControls = e.pointerType === 'mouse' && onVideoBar(e.target, e.clientX, e.clientY);
		stirred(e);
	}

	function pointerDown(e: PointerEvent) {
		wasAway = barAway;
		pointers.add(e.pointerId);
		stirred(e);
	}

	function pointerUp(e: PointerEvent) {
		if (pointers.delete(e.pointerId)) stirred(e);
	}

	function pictureClicked(e: MouseEvent) {
		clearedAt = wasAway || barAway ? null : { x: e.clientX, y: e.clientY };
		wasAway = slides = false;
		stirred();
	}

	// The picture at the size that fills a screen, at once. The original only when zoomed. An animated or
	// drawn one, or one with no server-made picture, comes as it is.
	const asItIs = (n: Node) => !!source.thumbnail || !!source.bytes || !hasThumbnail(n) || /\.(gif|svg)$/i.test(n.name);
	// One changed here has an address of its own: the browser keeps what it had under the old one.
	const whole = (n: Node) => (isPhonePhoto(n) && !asItIs(n) ? source.thumbnailUrl(n, 2048) : source.contentUrl(n.id) + (edited[n.id] ? `?v=${n.rev}` : ''));
	const pictureUrl = (n: Node) => (asItIs(n) ? whole(n) : source.thumbnailUrl(n, 2048));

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
				if (!gone) picture = { id: n.id, url: whole(n), name: n.name };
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

	// Kept so, or cropped as well (ADR 0066): a new version of the photo.
	const canEdit = $derived(source === ownerSource && ['image/jpeg', 'image/png'].includes(node?.mime ?? ''));
	let cropping = $state<{ node: Node; url: string } | null>(null);
	let saving = $state(false);

	async function replaced(now: Node) {
		// The new picture is there before the old one goes, which would lie on its side meanwhile.
		const next = new Image();
		next.src = source.thumbnailUrl(now, 2048);
		await next.decode().catch(() => {});
		delete turns[now.id];
		edited[now.id] = now;
		if (node?.id === now.id && next.naturalWidth) picture = { id: now.id, url: next.src, name: node.name };
		cropping = null;
	}

	let back: number | undefined; // the notice of the last edit: its Undo would take back a newer one too

	async function saved(now: Node) {
		if (back) toasts.dismiss(back);
		await replaced(now);
		// On a disk of its own nothing keeps versions: what is replaced goes to that disk's trash (ADR 0044).
		const [was] = await api.versions(now.id).catch(() => []);
		if (!was) return toasts.success(t('Saved. The photo as it was is in the trash.'));
		back = toasts.undoable(t('Saved. The photo as it was is among its versions.'), t('Undo'), async () => {
			try {
				await replaced(await api.restoreVersion(now, was.id));
			} catch (e) {
				toasts.error(e);
			}
		});
	}

	const crop = () => (cropping = { node: { ...node }, url: source.thumbnailUrl(node, 2048) });

	async function saveTurned() {
		const n = node;
		saving = true;
		if (back) toasts.dismiss(back);
		try {
			await saved(await api.editPhoto(n, turns[n.id] ?? 0, null));
		} catch (e) {
			toasts.error(e);
		} finally {
			saving = false;
		}
	}

	// The film in a motion photo: asked about once a photo stays, not for each one passed.
	let films = $state<Record<string, boolean>>({});
	let moving = $state(false);
	const filmOf = $derived(`${node?.id}@${node?.rev}`);
	$effect(() => {
		const n = node, key = filmOf;
		moving = false;
		if (!n || source.bytes || source.prepare || key in films || !/^image\/(jpeg|hei[cf])$/.test(n.mime ?? '')) return;
		const ctl = new AbortController();
		const timer = setTimeout(async () => {
			try {
				const res = await fetch(`${source.contentUrl(n.id)}?motion=1`, { method: 'HEAD', credentials: 'same-origin', signal: ctl.signal });
				if (res.ok || res.status === 404) films[key] = res.ok && !!res.headers.get('content-type')?.startsWith('video/');
			} catch {} // asked again the next time
		}, 350);
		return () => (clearTimeout(timer), ctl.abort());
	});
	const pill = 'flex h-9 items-center gap-2 rounded-full bg-black/70 px-4 text-sm backdrop-blur hover:bg-black/90 disabled:opacity-60';
	let room = $state<DOMRectReadOnly>(); // without its padding, which it has beside the map
	const filmTurns = $derived(turns[node?.id] ?? 0);
	const filmStyle = $derived((filmTurns % 2 ? `flex-shrink: 0; max-width: ${room?.height ?? 0}px; max-height: ${room?.width ?? 0}px; ` : '') + (filmTurns ? `transform: rotate(${filmTurns * 90}deg)` : ''));

	// A finger going sideways turns the page. Not on the film's own bar, where it seeks.
	let touch: { x: number; y: number } | null = null;

	function onVideoBar(target: EventTarget | null, x: number, y: number) {
		if (!(target instanceof HTMLVideoElement)) return false;
		const r = target.getBoundingClientRect();
		// The film's bar turns with it: below, at the left, above, at the right.
		return [r.bottom - y, x - r.left, y - r.top, r.right - x][filmTurns] < 72;
	}

	function touched(e: TouchEvent) {
		const p = e.touches[0];
		touch = e.touches.length === 1 && !onVideoBar(e.target, p.clientX, p.clientY) ? { x: p.clientX, y: p.clientY } : null;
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
		if (next) {
			clearedAt = null;
			usingControls = false;
			onnavigate(next.id);
		}
	}

	function onkeydown(e: KeyboardEvent) {
		if (slides && !e.key.startsWith('Arrow')) {
			slides = false;
			if (e.key === 'Escape') return e.preventDefault(); // out of the show, not of the viewer
		}
		if (media) {
			clearedAt = null;
			stirred();
		}
		if (view.type === 'video' && (e.key === '<' || e.key === '>')) {
			e.preventDefault();
			return stepSpeed(e.key === '>' ? 1 : -1);
		}
		if (e.key === 'Escape' && (details || !modal)) {
			e.preventDefault();
			if (details) closeDetails();
			else onclose();
			return;
		}
		const target = e.target as HTMLElement;
		if (['VIDEO', 'AUDIO', 'IFRAME', 'INPUT', 'TEXTAREA'].includes(target.tagName) || target.isContentEditable) return;
		if (e.key === 'Delete' && mine && !e.repeat && !document.querySelector('[role="menu"]')) (e.preventDefault(), e.shiftKey ? deleteForGood() : moveToTrash());
		else if (e.key === 'ArrowLeft') (e.preventDefault(), step(-1));
		else if (e.key === 'ArrowRight') (e.preventDefault(), step(1));
		else if (photoInfo && e.key.toLowerCase() === 'i' && !e.altKey && !e.ctrlKey && !e.metaKey && !e.repeat) {
			e.preventDefault();
			if (details) closeDetails();
			else details = true;
		}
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

	// A film goes on where it was left, one's own only: a share link's visitor may sit at someone else's computer.
	let cameBack = $state<{ id: string; at: number } | null>(null); // it began where it was left, and has only just begun
	let filmElement = $state<HTMLVideoElement>();
	function filmPlaces(id: string) {
		return (v: HTMLVideoElement) => {
			filmElement = v;
			if (!mine) return;
			let noted: number | null = null; // none before it stands where it should begin
			const note = () => {
				if (noted === null || slides || !Number.isFinite(v.duration)) return;
				noted = v.currentTime;
				noteFilmPlace(id, v.ended ? v.duration : v.currentTime, v.duration);
			};
			const begin = () => {
				const at = slides ? null : filmPlace(id);
				if (at !== null && at < v.duration) {
					v.currentTime = at;
					cameBack = { id, at };
				}
				noted = at ?? 0;
			};
			const moved = () => {
				if (cameBack && (v.currentTime < cameBack.at - 1 || v.currentTime - cameBack.at > 15)) cameBack = null;
				if (noted !== null && !v.seeking && Math.abs(v.currentTime - noted) >= 5) note();
			};
			if (v.readyState >= 1) untrack(begin);
			else v.addEventListener('loadedmetadata', begin, { once: true });
			v.addEventListener('timeupdate', moved);
			v.addEventListener('pause', note);
			window.addEventListener('pagehide', note);
			return () => {
				window.removeEventListener('pagehide', note);
				note();
				cameBack = null;
				filmElement = undefined;
			};
		};
	}
	$effect(() => {
		if (filmElement) filmElement.playbackRate = film.speed;
	});

	// One's own files can be renamed and put away from here, as in the app. The list follows through
	// the live updates, which also bring the new name here.
	const mine = $derived(source === ownerSource);
	// The files a note names, for those who may look among them: not on a share link, nor in the vault.
	// Made anew only for another note: the list comes again with every change to one's files, and the same note would be looked
	// through from the beginning each time.
	const noteAt = $derived(mine && node ? `${node.id} ${node.parent_id}` : '');
	const named = $derived(noteAt ? { find: noteFiles(untrack(() => node!)), picture: (n: Node) => source.thumbnailUrl(n, 2048), show: showNamed } : undefined);
	function showNamed(n: Node) {
		if (files.some((f) => f.id === n.id)) return onnavigate(n.id);
		onclose();
		goto(`${n.parent_id ? `/folder/${n.parent_id}` : '/'}?show=${n.id}`);
	}
	let editor = $state<{ node: Node; text: string; bom?: boolean } | null>(null);

	function showEditor() {
		if (view.type === 'text' && !view.truncated && view.canEdit) editor = { node: { ...node }, text: view.text, bom: view.bom };
	}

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

	async function deleteForGood() {
		const next = files[index + 1] ?? files[index - 1];
		if (!(await deleteNodes([node]))) return;
		if (next) onnavigate(next.id);
		else onclose();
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

<svelte:window onpointerup={pointerUp} onpointercancel={pointerUp} />

{#if node}
	<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
	<dialog
		bind:this={dialog}
		aria-label={node.name}
		tabindex="-1"
		class={['outline-none m-0 max-h-none max-w-none bg-[#0f1113] p-0 text-[#e6e8eb] backdrop:bg-black', modal ? 'h-dvh w-dvw' : 'absolute inset-0 z-20 h-full w-full']}
		{onkeydown}
		onpointermove={pointerMoved}
		onpointerleave={() => { usingControls = false; stirred(); }}
		onpointerdown={pointerDown}
		oncancel={(e) => { e.preventDefault(); if (details) closeDetails(); else onclose(); }}
	>
		<div class="flex h-full max-md:flex-col">
		<div class="relative flex min-h-0 min-w-0 flex-1 flex-col">
			<!-- Reading a PDF: a tap puts the bar and the arrows away, another brings them. Over a picture or a film the bar lies on top, so that nothing moves when it goes. -->
			<!-- Beside the map (E4) nothing lies over the photo (the owner, 2026-11-16): the bar above it, the
			     arrows in the room on its sides. -->
			<header class={['flex h-14 shrink-0 items-center gap-3 px-3 transition-opacity max-sm:gap-0.5 max-sm:px-1.5 md:px-4', media && modal ? 'absolute inset-x-0 top-0 z-20 bg-black/60' : 'border-b border-white/10', reading && view.type === 'pdf' && 'hidden', barAway && modal && 'opacity-0', barAway && modal && 'pointer-events-none']}>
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
					<p class="text-xs text-white/50">{formatSize(node.size)} · {media ? dates(locale.current, { day: 'numeric', month: 'long', year: 'numeric' }).format(node.taken_at ?? node.mtime) : formatDate(node.mtime)} · {index + 1} / {files.length}</p>
				</div>
				<!-- Where it lies, from Photos or a kind's list, with it shown there (K1707). -->
				{#if reveal && mine && node.parent_id}
					<button type="button" class="grid size-9 place-items-center rounded-md hover:bg-white/10" aria-label={t('Show in folder')} title={t('Show in folder')} onclick={() => { const n = node; onclose(); goto(`/folder/${n.parent_id}?show=${n.id}`); }}><FolderOpen size={16} /></button>
				{/if}
				{#if mine}
					<button type="button" class="grid size-9 place-items-center rounded-md hover:bg-white/10" aria-label={hearted ? t('Remove from favorites') : t('Add to favorites')} aria-pressed={hearted} title={hearted ? t('Remove from favorites') : t('Add to favorites')} onclick={toggleFavorite}><Heart size={16} class={hearted ? 'fill-red-500 text-red-500' : ''} /></button>
				{/if}
				{#if slidable}
					<button type="button" class="grid size-9 shrink-0 place-items-center rounded-md hover:bg-white/10" aria-label={t('Slideshow')} title={t('Slideshow')} onclick={() => { dialog?.focus(); clearedAt = null; slides = true; }}><Play size={16} /></button>
				{/if}
				{#if media}
					<button type="button" class="grid size-9 shrink-0 place-items-center rounded-md hover:bg-white/10" aria-label={t('Rotate')} title={t('Rotate')} onclick={turn}><RotateCw size={16} /></button>
				{/if}
				{#if view.type === 'video'}
					<!-- On a phone the browser's own menu of the film has it. -->
					<select class="h-9 shrink-0 cursor-pointer rounded-md bg-transparent px-1.5 text-sm hover:bg-white/10 max-sm:hidden" aria-label={t('Playback speed')} title={t('Playback speed')} bind:value={film.speed}>
						{#each filmSpeeds as speed (speed)}<option value={speed} class="bg-[#0f1113]">{speed}×</option>{/each}
					</select>
				{/if}
				{#if canEdit && isPicture && !turns[node.id]}
					<!-- Turned, it is below, beside Save. -->
					<button type="button" class="grid size-9 shrink-0 place-items-center rounded-md hover:bg-white/10 max-sm:hidden" aria-label={t('Crop')} title={t('Crop')} onclick={crop}><Crop size={16} /></button>
				{/if}
				{#if mine && node.parent_id && editableTextName(node.name) && view.type === 'text' && !view.truncated && view.canEdit}
					<button type="button" class="flex h-9 items-center gap-1.5 rounded-md px-2 hover:bg-white/10" onclick={showEditor}><Pencil size={16} />{t('Edit')}</button>
				{/if}
				{#if mine}
					<!-- In the map's room and on a phone the bar is short (K1731): the name renames there. -->
					{#if !inline}<button type="button" class="grid size-9 place-items-center rounded-md hover:bg-white/10 max-sm:hidden" aria-label={t('Rename')} title={t('Rename')} onclick={rename}><Pencil size={16} /></button>{/if}
					<button type="button" class="grid size-9 place-items-center rounded-md hover:bg-white/10" aria-label={t('Move to trash')} title={t('Move to trash')} onclick={moveToTrash}><Trash2 size={16} /></button>
				{/if}
				{#each tools as tool (tool.label)}
					<button type="button" class="grid size-9 shrink-0 place-items-center rounded-md hover:bg-white/10" aria-label={tool.label} title={tool.label} onclick={() => tool.action(node)}><tool.icon size={16} /></button>
				{/each}
				<button bind:this={infoButton} type="button" class={['grid size-9 place-items-center rounded-md hover:bg-white/10', details && 'bg-white/15']} aria-label={t('Details')} title={t('Details')} aria-expanded={details} aria-keyshortcuts={photoInfo ? 'I' : undefined} onclick={() => (details = !details)}><Info size={16} /></button>
				<button type="button" class={['flex h-9 items-center gap-2 rounded-md hover:bg-white/10', inline ? 'w-9 justify-center' : 'px-3']} aria-label={t('Download')} title={t('Download')} onclick={download}>
					<Download size={16} /> {#if !inline}<span class="max-sm:hidden">{t('Download')}</span>{/if}
				</button>
				{#if onfullscreen}
					<button type="button" class="grid size-9 place-items-center rounded-md hover:bg-white/10" aria-label={t('Full screen')} title={t('Full screen')} onclick={onfullscreen}><Maximize size={16} /></button>
				{/if}
			</header>
			{#if details && !photoInfo}
				<dl class="absolute end-3 top-16 z-30 grid w-64 grid-cols-[auto_1fr] gap-x-4 gap-y-2 rounded-lg bg-black/75 p-4 text-sm backdrop-blur" aria-label={t('Details')}>
					<dt class="text-white/55">{t('Type')}</dt><dd class="truncate">{typeOf(node)}</dd>
					<dt class="text-white/55">{t('Size')}</dt><dd class="tabular-nums">{formatSize(node.size)}</dd>
					<dt class="text-white/55">{t('Modified')}</dt><dd>{formatDate(node.mtime)}</dd>
					{#if node.taken_at}<dt class="text-white/55">{t('Taken')}</dt><dd>{formatDate(node.taken_at)}</dd>{/if}
				</dl>
			{/if}

			<!-- svelte-ignore a11y_no_static_element_interactions -->
			<div bind:contentRect={room} class={['relative flex min-h-0 flex-1 items-center justify-center', !modal && 'px-14 py-3']} ontouchstart={touched} ontouchend={letGo}>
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
					<ZoomPicture fit={picture.url} full={picture.id === node.id ? whole(node) : source.contentUrl(picture.id)} film={moving && picture.id === node.id ? `${source.contentUrl(node.id)}?motion=1` : null} onfilmend={(failed) => { moving = false; if (failed) toasts.error(new Error(t('Your browser cannot play this file. Download it to open it in another app.'))); }} name={picture.name} turns={turns[picture.id] ?? 0} away={arrowsAway} onclick={pictureClicked} onzoom={(z) => (zoomed = z)} onerror={() => (failedId = picture?.id ?? null)} {onfullscreen} />
					{@const turned = canEdit && !!turns[node.id]}
					{#if films[filmOf] || turned}
						<div class={['absolute bottom-20 left-1/2 z-10 flex -translate-x-1/2 gap-2 whitespace-nowrap transition-opacity', arrowsAway && !moving && 'pointer-events-none opacity-0']}>
							{#if films[filmOf]}<button type="button" class={pill} onclick={() => (moving = !moving)}>{#if moving}<Square size={15} />{t('Stop')}{:else}<CirclePlay size={16} />{t('Motion photo')}{/if}</button>{/if}
							{#if turned}
								<button type="button" class={pill} disabled={saving} onclick={saveTurned}><Check size={16} />{saving ? t('Saving…') : t('Save')}</button>
								<button type="button" class={pill} disabled={saving} onclick={crop}><Crop size={16} />{t('Crop')}</button>
							{/if}
						</div>
					{/if}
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
						<video {@attach filmPlaces(node.id)} src={source.contentUrl(node.id)} controls autoplay={slides} onended={() => slides && nextSlide()} class="max-h-full max-w-full" style={filmStyle} onerror={() => (failedId = node.id)} onplay={() => ((playing = true), stirred())} onpause={(e) => { playing = false; if (!e.currentTarget.ended && e.currentTarget.isConnected) slides = false; }} onloadeddata={(e) => (e.currentTarget.playbackRate = film.speed)}></video>
						{#if cameBack?.id === node.id && !slides}
							<button type="button" data-from-start class="absolute bottom-24 start-4 z-10 flex h-9 items-center gap-2 rounded-full bg-black/70 px-4 text-sm hover:bg-black/90" onclick={() => { cameBack = null; if (filmElement) filmElement.currentTime = 0; }}><RotateCcw size={15} />{t('From the start')}</button>
						{/if}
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
				{:else if view.type === 'model'}
					{#key node.id}
						<ModelView url={source.contentUrl(node.id)} name={node.name} size={node.size} bytes={source.bytes && (() => source.bytes!(node.id))} find={source.beside?.(node)} />
					{/key}
				{:else if view.type === 'blend'}
					{#if source.thumbnailUrl(node) && blendless !== node.id}
						<figure class="flex flex-col items-center gap-4 px-6 text-center">
							<img src={source.thumbnailUrl(node)} alt={node.name} class="size-64 rounded-lg bg-white/10 object-contain" onerror={() => (blendless = node.id)} />
							<figcaption class="max-w-sm text-white/70">{t('This is the small picture that Blender saved in the file. Open it in Blender to see the whole scene.')}</figcaption>
						</figure>
					{:else}
						{@render none(t('There is no small picture in this file. Open it in Blender to see the scene.'))}
					{/if}
				{:else if view.type === 'text'}
					<div class={['h-full w-full overflow-auto px-5 py-5 md:px-14', markdownName(node.name) && 'bg-bg text-fg']}>
						<div class="mx-auto max-w-[68ch] break-words leading-relaxed">
							{#if markdownName(node.name)}<NoteMarkdown text={view.text} files={named} />
							{:else}<p class="whitespace-pre-wrap">{view.text}</p>{/if}
						</div>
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
		{#if details && photoInfo}
			<aside aria-label={t('Details')} class="shrink-0 overflow-hidden border-line bg-bg text-fg max-md:absolute max-md:inset-x-0 max-md:bottom-0 max-md:z-30 max-md:max-h-[65dvh] max-md:rounded-t-xl max-md:border-t md:w-[min(22rem,40%)] md:border-s"
				transition:slide={{ axis: wide.current ? 'x' : 'y', duration: reducedMotion.current ? 0 : 180 }}>
				<div class="h-full max-md:max-h-[65dvh] max-md:overflow-y-auto md:w-[min(22rem,40dvw)] md:max-w-full">
					<PhotoInfo {node} {source} onclose={closeDetails} onmap={onclose} />
				</div>
			</aside>
		{/if}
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

{#if cropping}
	<EditPhoto node={cropping.node} url={cropping.url} turns={turns[cropping.node.id] ?? 0} onclose={() => (cropping = null)} onsaved={saved} />
{/if}

{#if editor}
	<NewTextDialog node={editor.node} folderId={editor.node.parent_id!} initial={editor.text} bom={editor.bom}
		onclose={() => (editor = null)}
		onsaved={() => {
			loaded = null;
			refreshText++;
		}} />
{/if}
