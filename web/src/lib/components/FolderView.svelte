<script lang="ts">
	import { appendNew } from '#lib/pages.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { freeName } from '#lib/names.ts';
	import Loading from '#lib/components/Loading.svelte';
	import Unloaded from '#lib/components/Unloaded.svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { Archive, ListPlus, EllipsisVertical, EyeOff, ChevronDown, ChevronRight, HardDrive, Copy, FilePlus, Download, ExternalLink, Eye, FolderInput, FolderMinus, FolderOpen, FolderPlus, FolderUp, Heart, History, Images, Link2, Lock, FolderLock, LogOut, PackageOpen, FolderOutput, Pencil, Plus, Trash2, Upload, Users, X, Image, ImageOff, ImagePlus } from '@lucide/svelte';
	import { onDestroy, tick, untrack } from 'svelte';
	import { api, ApiError, opensInBrowser, type Node, type SharedFolder } from '#lib/api.ts';
	import { currentFolder } from '#lib/actions.svelte.ts';
	import { clip } from '#lib/clip.svelte.ts';
	import { session } from '#lib/session.svelte.ts';
	import { incoming } from '#lib/vault/incoming.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import { deleteNodes, lockNodes, moveBack, sayNotBack, sayNotCopied, sayRefused, whatMoved } from '#lib/photoActions.svelte.ts';
	import { outOfSight, staying } from '#lib/leaving.svelte.ts';
	import { works } from '#lib/works.svelte.ts';
	import { filesFromDrop, uploads } from '#lib/uploads.svelte.ts';
	import { onFilesChanged } from '#lib/events.ts';
	import { isAudio, player } from '#lib/player.svelte.ts';
	import { fileKinds } from '#lib/nav.ts';
	import { categoryOf, sortNodes } from '#lib/sort.ts';
	import { fileView } from '#lib/view.svelte.ts';
	import AddSheet from './AddSheet.svelte';
	import FolderPicker from './FolderPicker.svelte';
	import SelectionBar from './SelectionBar.svelte';
	import ViewToggle from './ViewToggle.svelte';
	import { confirm, either, prompt } from './Dialog.svelte';
	import CompressDialog from './CompressDialog.svelte';
	import EmptyState from './EmptyState.svelte';
	import FileIcon, { kindOf } from './FileIcon.svelte';
	import AddToAlbum from './AddToAlbum.svelte';
	import FileList, { formatSize, type RowAction } from './FileList.svelte';
	import Viewer from './Viewer.svelte';
	import ShareDialog from './ShareDialog.svelte';
	import ItemsPeopleDialog from './ItemsPeopleDialog.svelte';
	import NewTextDialog from './NewTextDialog.svelte';
	import ItemsLinkDialog from './ItemsLinkDialog.svelte';
	import VersionHistory from './VersionHistory.svelte';
	import Menu, { type MenuItem } from './Menu.svelte';
	import { mediaExclusions } from '#lib/mediaExclusions.svelte.ts';
	import { askRoom, disks, diskSays, loadDisks } from '#lib/disks.svelte.ts';

	let { folderId }: { folderId: string } = $props();

	let entries = $state<Node[]>([]);
	let path = $state<Node[]>([]);
	let loading = $state(true);
	let failed = $state<unknown>(null); // why there is no list to show
	let notFound = $state(false);
	let selected = $state(new Set<string>());
	let moving = $state(false); // the selection bar makes way for the path at the top
	// Folders change their size all day, and a new one comes a moment after the list: it is written in its row, but no row
	// changes its place before the eyes (the owner, 2026-12-23). The order is made anew on opening and by choosing one.
	let placedBy = $state.raw<Record<string, number>>({});
	function place(items: Node[], anew = false) {
		const next = anew ? {} : { ...placedBy };
		for (const n of items) if (n.kind === 'dir' && n.size >= 0) next[n.id] ??= n.size;
		placedBy = next;
	}
	$effect(() => {
		void [fileView.sortKey, fileView.sortDescending];
		untrack(() => place(entries, true));
	});
	let viewerId = $state<string | null>(null);
	let sharing = $state<Node | null>(null);
	let linking = $state<Node[] | null>(null); // several chosen, as one link (K813)
	let giving = $state<Node[] | null>(null); // several chosen, to people on this server (K907)
	let writing = $state(false); // a new text document (K1037)
	let compressing = $state<Node[] | null>(null);
	let history = $state<Node | null>(null);
	let versionTarget = $state<Node | null>(null);
	let versionInput = $state<HTMLInputElement>();
	let typeFilter = $state('');
	// In My files, the shared folders I keep there are among my own, sorted and filtered as they are (K908).
	const listed = $derived.by(() => {
		const own = [...ownEntries(), ...theirDisks.filter((n) => diskIds.has(n.id)).map(asDisk)];
		return pinnedHere().length ? [...own, ...pinnedHere().filter((f) => !own.some((e) => e.id === f.node.id)).map((f) => ({ ...f.node, shared_by: f.shared_by }))] : own;
	});
	const shown = $derived(
		sortNodes(
			staying(listed).filter((e) => !typeFilter || typeFilter === 'shared-first' || (typeFilter === 'folders' ? e.kind === 'dir' : e.kind === 'file' && categoryOf(e) === typeFilter)),
			fileView.sortKey,
			fileView.sortDescending,
			undefined,
			fileView.firsts,
			placedBy
		)
	);
	// Someone else's folders kept here, above the rest, when asked (K1033).
	const ordered = $derived(typeFilter === 'shared-first' ? [...shown.filter((e) => e.shared_by), ...shown.filter((e) => !e.shared_by)] : shown);
	const filterLabel = $derived(typeFilter === 'shared-first' ? t('Shared with me first') : typeFilter === 'folders' ? t('Folders') : typeFilter === 'other' ? t('Other files') : t(fileKinds.find((f) => f.kind === typeFilter)?.label ?? ''));
	const files = $derived(shown.filter((e) => e.kind === 'file'));
	// Someone else's folder is never among what is moved, trashed or shared from here: it is theirs. Nor is a disk.
	const ours = (n: Node) => !n.shared_by && n.disk === undefined;
	const chosen = $derived(shown.filter((e) => selected.has(e.id) && ours(e)));
	let menu = $state<{ x: number; y: number; above?: boolean; items: MenuItem[]; anchor?: DOMRect } | null>(null);
	let albumFor = $state<{ ids: string[]; kind: 'photos' | 'music' } | null>(null);
	let picking = $state<{ items: Node[]; copy: boolean } | null>(null);
	let unpacking = $state<Node | null>(null); // a zip, to unpack where chosen
	let dragging = $state(0);
	let fileInput = $state<HTMLInputElement>();
	let mediaInput = $state<HTMLInputElement>();
	let folderInput = $state<HTMLInputElement>();
	let cameraInput = $state<HTMLInputElement>();
	let videoInput = $state<HTMLInputElement>();
	let adding = $state(false); // the Add sheet (K1308)

	const isRoot = $derived(folderId === session.me?.root_id);
	const title = $derived(isRoot ? t('My files') : (path.at(-1)?.name ?? ''));
	// In someone else's shared folder the path starts there, not at a root.
	const sharedRoot = $derived(path[0]?.parent_id ? path[0] : null);
	// Disks (ADR 0044): with any, My files has a disk button, and the disks' folders leave its top, which is
	// KeptBox's own disk then. Where one is, the path starts at it.
	if (!disks.loaded) loadDisks();
	$effect(() => {
		if (isRoot && disks.list.length) askRoom(); // said in the disk menu
	});
	const diskIds = $derived(new Set(disks.list.map((d) => d.node_id)));
	const onDisk = $derived(disks.list.find((d) => path.some((n) => n.id === d.node_id)) ?? null);
	const crumbs = $derived.by(() => {
		const at = onDisk && !inside ? path.findIndex((n) => n.id === onDisk.node_id) : -1;
		return at > 0 ? path.slice(at) : path;
	});
	// The top of My files without the disks' folders: KeptBox's own disk, with others to choose. Or with them, for
	// whom the disks are their files (ADR 0137): then there is no other place to choose, and the path starts at My files.
	const inside = $derived(fileView.disksInside && disks.list.length > 0);
	const asDisk = (n: Node): Node => {
		const d = disks.list.find((d) => d.node_id === n.id);
		return d ? { ...n, disk: diskSays(d) } : n;
	};
	// Someone else's disk one was let into is no folder of one's own: asked for, to be among them.
	let theirDisks = $state<Node[]>([]);
	const theirIds = $derived(isRoot && inside ? disks.list.filter((d) => d.owner).map((d) => d.node_id).join(' ') : '');
	$effect(() => {
		const ids = theirIds.split(' ').filter(Boolean);
		let here = true;
		if (!ids.length) theirDisks = [];
		else Promise.all(ids.map((id) => api.node(id).catch(() => null))).then((l) => here && (theirDisks = l.filter((n) => n !== null)));
		return () => void (here = false);
	});
	function ownEntries(): Node[] {
		const own = !isRoot || !disks.list.length ? entries : inside ? entries.map(asDisk) : entries.filter((n) => !diskIds.has(n.id));
		// The hidden ones only when asked for; one to be shown (a search's) is there all the same.
		return fileView.hiddenShown ? own : own.filter((n) => !isHidden(n) || n.id === toShow);
	}
	const isHidden = (n: Node) => n.name.startsWith('.');
	const hiddenHere = $derived(fileView.hiddenShown ? 0 : entries.filter(isHidden).length);
	function moreMenu(e: MouseEvent) {
		const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
		const items: MenuItem[] = [{ label: t('Show hidden files'), checked: fileView.hiddenShown, action: () => fileView.setHiddenShown(!fileView.hiddenShown) }];
		// This folder as it was on a day, and back to it (the owner, 2026-12-24); not on a disk nothing is written to.
		if (!sharedRoot && folderId && onDisk?.write !== false) items.unshift({ label: t('Go back to a date…'), icon: History, action: () => goto(`/rewind?folder=${folderId}`) });
		if (disks.list.length && (isRoot || diskIds.has(folderId))) items.push({ label: t('Show disks in My files'), checked: fileView.disksInside, action: () => fileView.setDisksInside(!fileView.disksInside) });
		menu = { x: r.right, y: r.bottom + 4, items };
	}
	// Opened by resting the pointer on it too, where there is a mouse (the owner, 2026-12-12): one move less.
	function chooseDisk(e: MouseEvent, hover = false) {
		if (menu?.anchor) return; // opened by resting on it: the click keeps it open
		if (hover && (menu || !matchMedia('(hover: hover) and (pointer: fine)').matches)) return;
		const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
		const items: MenuItem[] = [
			{ label: disks.room === undefined ? t('KeptBox') : `${t('KeptBox')} · ${t('{size} free', { size: formatSize(disks.room) })}`, icon: HardDrive, action: () => goto('/') },
			...disks.list.map((d) => ({
				label: d.online ? `${d.name} · ${t('{size} free', { size: formatSize(d.free) })}` : `${d.name} · ${t('Not connected')}`,
				icon: HardDrive,
				action: () => goto(`/folder/${d.node_id}`)
			}))
		];
		menu = { x: r.left, y: r.bottom + 4, items, anchor: r };
	}
	// Folders shared with me that I keep among my own files: at the top of My files, still the owner's (K603).
	let pinned = $state<SharedFolder[]>([]);
	function pinnedHere() {
		return isRoot ? pinned : [];
	}
	$effect(() => {
		if (!isRoot) return void (pinned = []);
		api.sharedWithMe().then((l) => (pinned = l.folders.filter((f) => f.in_my_files)), () => {});
	});

	// One question at a time, and its answer is taken however often the list loaded again meanwhile: each change
	// loads it, and while many files went the sizes were asked for without end and never shown (2026-12-23).
	let sizesOf = '', sizesAgain = false;
	async function askSizes(id: string) {
		if (sizesOf === id) return void (sizesAgain = true);
		sizesOf = id;
		do {
			sizesAgain = false;
			const sizes = await api.folderSizes(id).catch(() => null);
			if (sizesOf !== id) return; // another folder's are being asked for
			if (id !== folderId) break;
			if (!sizes) continue;
			entries = entries.map((n) => (n.kind === 'dir' && sizes[n.id] !== undefined ? { ...n, size: sizes[n.id] } : n));
			place(entries); // only those that had none
		} while (sizesAgain);
		sizesOf = '';
	}

	let loadSeq = 0;
	// A very big folder (K819): its first part shows at once, the rest follows without waiting for a scroll,
	// and the page says how far it has come. Sorting takes what has come, and again as more does.
	const FIRST = 500, MORE = 2000;
	let arriving = $state<{ have: number; total: number } | null>(null);
	async function load(showSpinner = false) {
		const seq = ++loadSeq;
		if (showSpinner) loading = true;
		try {
			const [first, p] = await Promise.all([api.childrenPage(folderId, 0, FIRST), api.path(folderId)]);
			if (seq !== loadSeq) return;
			let items = appendNew([], first.items).items;
			const total = first.total ?? items.length;
			const had = new Map(entries.filter((n) => n.kind === 'dir' && n.size >= 0).map((n) => [n.id, n.size]));
			const known = (list: Node[]) => list.map((n) => (n.kind === 'dir' && n.size < 0 && had.has(n.id) ? { ...n, size: had.get(n.id)! } : n));
			entries = known(items);
			place(entries);
			path = p;
			notFound = false;
			failed = null;
			loading = false;
			while (items.length < total) {
				arriving = { have: items.length, total };
				const next = await api.childrenPage(folderId, items.length, MORE);
				if (seq !== loadSeq) return;
				const merged = appendNew(items, next.items);
				if (!merged.added) break; // nothing new: the folder changed under us, what is here is all
				items = merged.items;
				entries = known(items);
				place(entries);
			}
			arriving = null;
			selected = new Set([...selected].filter((id) => items.some((n) => n.id === id)));
			// Folders whose size the server had no time for: filled in as it comes (K902).
			if (items.some((n) => n.kind === 'dir' && (n.size < 0 || n.size_old))) askSizes(folderId);
		} catch (e) {
			if (seq !== loadSeq) return;
			arriving = null;
			if (e instanceof ApiError && (e.status === 404 || e.code === 'not_a_folder')) {
				notFound = true;
				failed = null;
			} else if (entries.length) toasts.error(e);
			else failed = e;
		} finally {
			if (seq === loadSeq) loading = false;
		}
	}

	// Through a derived value: on the home page folderId comes from the session,
	// which is replaced whenever storage figures refresh, and that must not count
	// as going to another folder.
	const openFolder = $derived(folderId);
	$effect(() => {
		openFolder;
		typeFilter = ''; // a filter from another folder would hide things here
		selected = new Set();
		placedBy = {};
		failed = null;
		entries = []; // another folder: its own list, with the loading rows meanwhile, not the last one's (K902)
		untrack(() => load(true)); // it reads folderId too
	});

	// What arrives here is pointed out once the list has it, many at once together (K1801, the owner: a new
	// file at the bottom of a long folder could not be found): lit up, and brought into view when none of
	// them is on the screen.
	const landed = new Set<string>();
	let landing: ReturnType<typeof setTimeout> | undefined;
	const unsubscribe = uploads.onUploaded(async (parentId, nodeId) => {
		if (parentId !== folderId) return;
		if (nodeId) landed.add(nodeId);
		await load();
		clearTimeout(landing);
		landing = setTimeout(pointOutLanded, 200);
	});
	onDestroy(() => clearTimeout(landing));
	function pointOutLanded() {
		const ids = [...landed].filter((id) => entries.some((n) => n.id === id));
		landed.clear();
		if (!ids.length) return;
		const row = (id: string) => document.querySelector<HTMLElement>(`[data-node="${id}"]`);
		const onScreen = (r: HTMLElement | null) => {
			const b = r?.getBoundingClientRect();
			return !!b && b.bottom > 0 && b.top < window.innerHeight;
		};
		if (!ids.some((id) => onScreen(row(id)))) revealId = ids[ids.length - 1]; // drawn, if the list draws in parts
		tick().then(() => {
			const rows = ids.map(row).filter((r): r is HTMLElement => !!r);
			if (!rows.some(onScreen)) rows[rows.length - 1]?.scrollIntoView({ block: 'center', behavior: 'smooth' });
			for (const r of rows) r.setAttribute('data-found', '');
			setTimeout(() => rows.forEach((r) => r.removeAttribute('data-found')), 2400);
		});
	}
	onDestroy(unsubscribe);
	onDestroy(onFilesChanged(() => load()));

	$effect(() => {
		currentFolder.actions = { newFolder, newText: () => (writing = true), uploadFiles: () => fileInput?.click(), uploadFolder: () => folderInput?.click(), add: () => (adding = true) };
		return () => (currentFolder.actions = null);
	});

	// Coming from a search: the row is brought into view and lights up once.
	let pointedOut = '';
	const toShow = $derived(page.url.searchParams.get('show'));
	$effect(() => {
		if (!toShow || toShow === pointedOut || loading || !entries.some((n) => n.id === toShow)) return;
		const id = (pointedOut = toShow);
		untrack(() => {
			tick().then(() => {
				const row = document.querySelector<HTMLElement>(`[data-node="${id}"]`);
				row?.scrollIntoView({ block: 'center' });
				row?.setAttribute('data-found', ''); // not a class: the list sets those itself
				setTimeout(() => row?.removeAttribute('data-found'), 2400);
				// From the upload tray: opened as well, as a click on it would (K1139).
				const found = entries.find((n) => n.id === id);
				if (page.url.searchParams.has('open') && found) open(found);
				// From the desktop program's menu in the file manager (K1817): its share or versions dialog.
				const doing = page.url.searchParams.get('do');
				if (found && doing === 'share' && !sharedRoot) sharing = found;
				if (found && doing === 'versions' && found.kind !== 'dir') history = found;
			});
		});
	});

	function open(n: Node) {
		if (n.kind === 'dir') goto(`/folder/${n.id}`);
		else if (isAudio(n)) player.play(files, n.id);
		else viewerId = n.id;
	}

	function openInTab(n: Node) {
		window.open(api.contentUrl(n.id), '_blank', 'noopener');
	}

	function fetchUrl(url: string) {
		const a = document.createElement('a');
		a.href = url;
		a.download = '';
		a.click();
	}

	const download = (n: Node) => fetchUrl(api.contentUrl(n.id, true));
	const downloadZip = (items: Node[]) => fetchUrl(api.zipUrl(items.map((n) => n.id)));

	async function run<T>(fn: () => Promise<T>): Promise<T | undefined> {
		try {
			return await fn();
		} catch (e) {
			toasts.error(e);
			if (e instanceof ApiError && e.code === 'stale') load();
		}
	}

	// A new folder is there at once, where the order puts it, chosen and in sight, its name being written
	// in its row (K1030): one looked for it among many before.
	let editingId = $state<string | null>(null);
	let revealId = $state<string | null>(null);
	async function newFolder() {
		const n = await run(() => api.mkdir(folderId, freeName(t('New folder'), entries.map((e) => e.name))));
		if (!n) return;
		await load();
		// Marked, not chosen: chosen, the selection bar would cover the very button that made it.
		editingId = n.id;
		bringIntoView(n.id);
	}
	async function renamedInRow(n: Node, name: string | null) {
		editingId = null;
		if (!name || name === n.name) return bringIntoView(n.id);
		const renamed = await run(() => api.rename(n, name));
		if (!renamed) return;
		await load();
		bringIntoView(renamed.id);
	}
	function bringIntoView(id: string, long = false) {
		revealId = id;
		tick().then(() => {
			const row = document.querySelector<HTMLElement>(`[data-node="${id}"]`);
			row?.scrollIntoView({ block: 'center' });
			row?.setAttribute('data-found', long ? 'long' : '');
			setTimeout(() => row?.removeAttribute('data-found'), long ? 8000 : 2400);
		});
	}

	async function rename(n: Node) {
		const name = await prompt({ title: t('Rename'), label: t('New name'), value: n.name, confirm: t('Rename'), selectStem: n.kind === 'file' });
		if (!name || name === n.name) return;
		const renamed = await run(() => api.rename(n, name));
		if (!renamed) return;
		clip.undo = async () => void (await api.rename(renamed, n.name));
		load();
	}

	// The three done most, on the row itself on a wide screen.
	const rowActions = (n: Node): RowAction[] => !ours(n) ? [{ label: t('Download as zip'), icon: Download, action: () => downloadZip([n]) }] : [
		{ label: n.kind === 'dir' ? t('Download as zip') : t('Download'), icon: Download, action: () => (n.kind === 'dir' ? downloadZip([n]) : download(n)) },
		{ label: t('Rename'), icon: Pencil, action: () => rename(n) },
		{ label: n.favorite ? t('Remove from favorites') : t('Add to favorites'), icon: Heart, action: () => toggleFavorite(n), on: n.favorite }
	];

	async function favoriteAll(items: Node[]) {
		if (await run(() => api.favoriteMany(items, true).then(() => true))) {
			toasts.success(t('{n} added to favorites', { n: items.length }));
			load();
		}
	}

	async function toggleFavorite(n: Node) {
		if (await run(() => api.setFavorite(n.id, !n.favorite).then(() => true))) load();
	}

	async function moveToTrash(items: Node[]) {
		if (!items.length) return;
		let gone: Node[] = [];
		const show = outOfSight(items);
		try {
			const r = await api.trashMany(items); // in one request (K1770)
			gone = items.filter((n) => r.trashed.has(n.id));
			entries = entries.filter((n) => !r.trashed.has(n.id));
			sayRefused(r.refused);
		} catch (e) {
			toasts.error(e);
		}
		const done = gone.length;
		if (done) clip.undo = async () => sayNotBack((await api.restoreMany(gone)).refused); // in one request (K1774)
		if (done) said(done === 1 ? t('Moved “{name}” to the trash', { name: gone[0].name }) : t('Moved {n} items to the trash', { n: done }));
		load().finally(show);
	}

	// Done, and how to take it back: the button in the message, or Ctrl+Z as long as nothing else was done.
	function said(message: string) {
		const undo = clip.undo;
		toasts.undoable(message, t('Undo'), () => undo && takeBack(undo));
	}
	async function takeBack(undo: () => Promise<unknown>) {
		if (clip.undo === undo) clip.undo = null;
		try {
			await undo();
			toasts.success(t('Undone.'));
		} catch (err) {
			toasts.error(err);
		}
		selected = new Set();
		return load();
	}

	async function moveInto(items: Node[], folder: string) {
		items = items.filter(ours);
		let moved: { node: Node; from: string }[] = [];
		await run(async () => {
			const r = await works.run('move', items, folder);
			moved = whatMoved(items, r.nodes);
			sayRefused(r.refused);
			return true;
		});
		if (moved.length) clip.undo = () => moveBack(moved);
		if (moved.length) said(moved.length === 1 ? t('Moved “{name}”', { name: moved[0].node.name }) : t('Moved {n} items', { n: moved.length }));
		selected = new Set();
		load();
	}

	async function copyInto(items: Node[], folder: string) {
		const r = await run(() => works.run('copy', items, folder));
		if (r) sayNotCopied(r.refused);
		const made = r?.nodes ?? [];
		if (made.length) clip.undo = async () => sayRefused((await api.trashMany(made)).refused); // to the trash: nothing is lost by undoing
		if (made.length) said(made.length === 1 ? t('Copied “{name}”', { name: made[0].name }) : t('Copied {n} items', { n: made.length }));
		selected = new Set();
		load();
	}

	async function moveUp(items: Node[]) {
		const parent = path.at(-2);
		if (!parent) return;
		await moveInto(items, parent.id);
	}

	async function moveToVault(items: Node[]) {
		const ok = await confirm({ title: t('Move to vault'), body: t('Encrypted here, then the original and its versions are deleted from the server. Safe from now on, not before.'), confirm: t('Move to vault') });
		if (!ok) return;
		incoming.files = items;
		goto('/vault');
	}

	// Into a new folder beside it, or where chosen, on the server; it refuses zips that are not safe, and says why.
	async function unpack(n: Node, into?: string) {
		const working = toasts.show(t('Unpacking {name}…', { name: n.name }), 'info', 0);
		try {
			const made = await api.extract(n.id, into);
			// The way to it is in the notice, and where it lies in this folder it is lit up and in sight: the
			// owner could not tell which of many folders had come out of the zip.
			toasts.show(t('Unpacked into {name}', { name: made.name }), 'success', 12000, { label: t('Open'), run: () => goto(`/folder/${made.id}`) });
			if (made.parent_id !== folderId) return;
			await load();
			bringIntoView(made.id, true);
		} catch (e) {
			toasts.error(e);
		} finally {
			toasts.dismiss(working);
		}
	}

	async function freeLocalFile(dir: FileSystemDirectoryHandle, name: string): Promise<FileSystemFileHandle> {
		const dot = name.lastIndexOf('.');
		const stem = dot > 0 ? name.slice(0, dot) : name;
		const ext = dot > 0 ? name.slice(dot) : '';
		for (let i = 1; i < 10_000; i++) {
			const candidate = i === 1 ? name : `${stem} (${i})${ext}`;
			try {
				await dir.getFileHandle(candidate, { create: false });
				continue; // a file of this name is already there
			} catch (e) {
				const kind = (e as { name?: string })?.name;
				if (kind === 'NotFoundError') return dir.getFileHandle(candidate, { create: true });
				if (kind === 'TypeMismatchError') continue; // a folder of this name is already there
				throw e;
			}
		}
		throw new Error(t('Download failed'));
	}

	async function saveToFolder(items: Node[]) {
		let dir: FileSystemDirectoryHandle;
		try {
			dir = await (window as unknown as { showDirectoryPicker(o: object): Promise<FileSystemDirectoryHandle> }).showDirectoryPicker({ mode: 'readwrite' });
		} catch {
			return; // went back
		}
		let saved = 0;
		for (const n of items.filter((x) => x.kind === 'file')) {
			try {
				const res = await fetch(api.contentUrl(n.id, true));
				if (!res.ok || !res.body) throw new Error(t('Download failed'));
				const out = await (await freeLocalFile(dir, n.name)).createWritable();
				await res.body.pipeTo(out); // streamed: a big file never sits in memory
				saved++;
			} catch (e) {
				toasts.error(e);
			}
		}
		if (saved) toasts.success(t('{n} saved', { n: saved }));
	}

	function showMenu(n: Node, x: number, y: number) {
		const sel = shown.filter((e) => selected.has(e.id) && ours(e));
		const many = sel.length > 1;
		const items: MenuItem[] = [];
		// Someone else's folder: open it, take it with you, or take it out of My files; the rest is theirs.
		if (n.shared_by && !many) {
			items.push({ label: t('Open'), icon: FolderOpen, action: () => open(n) });
			items.push({ label: t('Download as zip'), icon: Download, action: () => downloadZip([n]) });
			items.push({
				label: t('Remove from My files'),
				icon: FolderMinus,
				action: async () => {
					if (await run(() => api.setInMyFiles(n.id, false).then(() => true))) pinned = pinned.filter((f) => f.node.id !== n.id);
				}
			});
			menu = { x, y, items };
			return;
		}
		// A disk (ADR 0137): what does not change it. Whoever runs the server names it and takes it away.
		if (n.disk !== undefined && !many) {
			const d = disks.list.find((d) => d.node_id === n.id);
			items.push({ label: t('Open'), icon: FolderOpen, action: () => open(n) });
			items.push({ label: t('Download as zip'), icon: Download, action: () => downloadZip([n]) });
			if (!d?.owner) {
				items.push({ label: t('Share link…'), icon: Link2, action: () => (sharing = n) });
				items.push({ label: n.favorite ? t('Remove from favorites') : t('Add to favorites'), icon: Heart, action: () => toggleFavorite(n) });
				if (d?.write) items.push({ label: t('Go back to a date…'), icon: History, action: () => goto(`/rewind?folder=${n.id}`) });
			}
			menu = { x, y, items };
			return;
		}
		if (!many) {
			if (n.kind === 'dir') {
				items.push({ label: t('Open'), icon: FolderOpen, action: () => open(n) });
				items.push({ label: t('Download as zip'), icon: Download, action: () => downloadZip([n]) });
			} else {
				items.push({ label: t('Preview'), icon: Eye, action: () => open(n) });
				if (opensInBrowser(n)) items.push({ label: t('Open in new tab'), icon: ExternalLink, action: () => openInTab(n) });
				items.push({ label: t('Download'), icon: Download, action: () => download(n) });
				if (!sharedRoot && n.name.toLowerCase().endsWith('.zip')) {
					items.push({ label: t('Unpack here'), icon: PackageOpen, action: () => unpack(n) });
					items.push({ label: t('Unpack to…'), icon: FolderOutput, action: () => (unpacking = n) });
				}
				items.push({ label: t('Version history…'), icon: History, action: () => (history = n) });
				items.push({
					label: t('Upload new version…'),
					icon: Upload,
					action: () => {
						versionTarget = n;
						versionInput?.click();
					}
				});
			}
			if (!sharedRoot) items.push({ label: t('Share link…'), icon: Link2, action: () => (sharing = n) });
			items.push({ label: n.favorite ? t('Remove from favorites') : t('Add to favorites'), icon: Heart, action: () => toggleFavorite(n) });
			if (!sharedRoot && n.kind === 'dir' && (disks.list.find((d) => d.node_id === n.id) ?? onDisk)?.write !== false) items.push({ label: t('Go back to a date…'), icon: History, action: () => goto(`/rewind?folder=${n.id}`) });
			// Its photos and videos on Photos, or not, from the folder itself (K1704), as the app's.
			// Kept to some folders (2026-12-05): whether it is inside one of them, from the folders above it.
			if (!sharedRoot && n.kind === 'dir' && mediaExclusions.ids) {
				// (My files kept to is the files directly in it alone.)
				const above = path.filter((p) => p.parent_id).map((p) => p.id);
				const out = !mediaExclusions.shows(n.id, above);
				items.push({ label: out ? t('Show in Photos') : t('Leave out of Photos'), icon: out ? Image : ImageOff, action: () => showInPhotos(n, out, above) });
			}
			items.push({ label: t('Rename'), icon: Pencil, action: () => rename(n) });
		}
		// Several chosen: to people too, each of them, and a heart for all in one go (K907).
		if (many && !sharedRoot) {
			items.push({ label: t('Share with people…'), icon: Users, action: () => (giving = sel) });
			items.push({ label: t('Add to favorites'), icon: Heart, action: () => favoriteAll(sel) });
		}
		items.push({ label: t('Compress…'), icon: Archive, action: () => (compressing = many ? sel : [n]) });
		// Chrome and Edge can write into a folder the person picks; elsewhere the zip does it.
		if ('showDirectoryPicker' in window && (many ? sel : [n]).some((x) => x.kind === 'file')) items.push({ label: t('Save to a folder…'), icon: Download, action: () => saveToFolder(many ? sel : [n]) });
		if (path.length > 1) items.push({ label: t('Move to parent folder'), icon: FolderUp, action: () => moveUp(many ? sel : [n]) });
		const forVault = many ? sel : [n];
		// Photos and videos of one's own, into an album (K1714), as from Photos.
		if (!sharedRoot && forVault.every((x) => x.kind === 'file' && ['image', 'video'].includes(kindOf(x.name)))) items.push({ label: t('Add to album'), icon: ImagePlus, action: () => (albumFor = { ids: forVault.map((x) => x.id), kind: 'photos' }) });
		else if (!sharedRoot && forVault.every(isAudio)) items.push({ label: t('Add to album'), icon: ListPlus, action: () => (albumFor = { ids: forVault.map((x) => x.id), kind: 'music' }) });
		if (!sharedRoot) {
			items.push({ label: t('Move to…'), icon: FolderInput, action: () => (picking = { items: forVault, copy: false }) });
			items.push({ label: t('Copy to…'), icon: Copy, action: () => (picking = { items: forVault, copy: true }) });
		} else {
			// Out of someone else's folder into one's own, as the app has it (K1133): a copy, theirs stays.
			items.push({ label: t('Copy to My files'), icon: Copy, action: () => (picking = { items: forVault, copy: true }) });
		}
		if (!sharedRoot && forVault.every((x) => x.kind === 'file' && !x.name.endsWith('.kbv'))) items.push({ label: t('Move to vault'), icon: Lock, action: () => moveToVault(forVault) });
		if (!sharedRoot && forVault.every((x) => x.kind === 'file' && !x.name.endsWith('.kbv'))) items.push({ label: t('Move to locked folder'), icon: FolderLock, action: () => lockNodes(forVault, () => (selected = new Set())) });
		items.push({ separator: true });
		items.push({
			label: many ? t('Move {n} items to trash', { n: sel.length }) : t('Move to trash'),
			icon: Trash2,
			danger: true,
			action: () => moveToTrash(many ? sel : [n])
		});
		// On a phone the four done most go side by side on top of the sheet (C1, K1015).
		// Their place on top: 1 first. Elsewhere (a computer) the menu keeps its order.
		const top = [t('Share link…'), n.favorite ? t('Remove from favorites') : t('Add to favorites'), n.kind === 'dir' ? t('Download as zip') : t('Download'), t('Rename')];
		if (!many) for (const it of items) if ('label' in it && top.includes(it.label) && !items.some((o) => 'label' in o && o !== it && o.label === it.label && o.top)) it.top = top.indexOf(it.label) + 1;
		menu = { x, y, items };
	}

	async function showInPhotos(n: Node, shown: boolean, above: string[]) {
		try {
			await mediaExclusions.show(n.id, shown, above);
			toasts.success(shown ? t('“{name}” is on Photos again', { name: n.name }) : t('“{name}” is left out of Photos', { name: n.name }));
		} catch (e) {
			toasts.error(e);
		}
	}
	$effect(() => {
		if (mediaExclusions.ids === null) untrack(() => mediaExclusions.load());
	});

	// Ctrl+C, X, V and Z, as on a computer. Wherever someone is typing or reading those keys are
	// theirs, and text they have marked is theirs to copy.
	async function shortcut(e: KeyboardEvent) {
		if (!(e.ctrlKey || e.metaKey) || e.altKey || e.shiftKey) return;
		const key = e.key.toLowerCase();
		if (!['c', 'x', 'v', 'z'].includes(key)) return;
		if (document.activeElement?.matches('input, textarea, select, [contenteditable]')) return;
		if (viewerId || menu || picking || unpacking || document.querySelector('dialog[open], [role="dialog"]')) return;
		if ((key === 'c' || key === 'x') && (window.getSelection()?.toString() || !chosen.length)) return;
		e.preventDefault();
		if (key === 'z') {
			const undo = clip.undo;
			if (!undo) return toasts.show(t('Nothing to undo.'));
			return takeBack(undo);
		}
		// From a folder shared with me a copy may go out (K1133); nothing is moved out of it, nor pasted in.
		if (sharedRoot && key !== 'c') return toasts.warning(t('Copying and moving are not possible in a folder shared with you.'));
		if (key === 'v') {
			if (!clip.items.length) return toasts.warning(t('Nothing to paste: select something and press Ctrl+C or Ctrl+X first.'));
			const { items, cut } = clip;
			if (cut) {
				clip.items = []; // what was moved is not there to move again
				await moveInto(items, folderId);
			} else {
				await copyInto(items, folderId);
			}
			return;
		}
		clip.items = [...chosen];
		clip.cut = key === 'x';
		const n = chosen.length;
		// Taken: the selection's work is done, the folder is ready for where they go (K1109).
		selected = new Set();
		toasts.show(key === 'x' ? t('{n} ready to move. Open the folder they go to and press Ctrl+V.', { n }) : t('{n} ready to copy. Open the folder they go to and press Ctrl+V.', { n }));
	}

	function onkey(e: KeyboardEvent, sel: Node[]) {
		if (e.key === 'Delete') {
			e.preventDefault();
			// Out of a folder shared with me things go to its owner's trash, and only they delete there.
			if (e.shiftKey && !sharedRoot && !sel.some((n) => n.shared_by)) deleteNodes(sel, load);
			else moveToTrash(sel);
		} else if (e.key === 'F2' && sel.length === 1) {
			e.preventDefault();
			rename(sel[0]);
		} else if (e.key === 'Backspace' && path.length > 1) {
			e.preventDefault();
			goto(path.length > 2 ? `/folder/${path.at(-2)!.id}` : '/');
		}
	}

	function pick(input: HTMLInputElement, folder: boolean) {
		const files = [...(input.files ?? [])];
		input.value = '';
		if (!files.length) return;
		if (folder) uploads.addTree(files.map((file) => ({ file, path: file.webkitRelativePath || file.name })), folderId).catch(toasts.error.bind(toasts));
		else addAsking(files);
	}

	// A file of a name that is here already: a newer one of the same (the letter edited and brought again), or
	// another that happens to be called so. Only the person knows, so they are asked, once for all of them.
	// Replacing loses nothing: what was there stays as a version.
	async function addAsking(files: File[]) {
		const here = new Set(entries.filter((n) => n.kind === 'file').map((n) => n.name));
		const same = files.filter((f) => here.has(f.name));
		if (!same.length) return uploads.add(files, folderId);
		const into = folderId;
		const answer = await either({
			title: same.length === 1 ? t('"{name}" is already here', { name: same[0].name }) : t('{n} of these files are already here', { n: same.length }),
			body: t('Replace keeps the old one as a version. Keep both adds the new one under another name.'),
			confirm: t('Replace'),
			other: t('Keep both')
		});
		if (answer === false) return;
		uploads.add(files, into, undefined, {}, undefined, answer === true ? new Set(same.map((f) => f.name)) : undefined);
	}

	function hasFiles(e: DragEvent) {
		// The browser's own word, in every language: translated, a drop never got through in Turkish.
		return e.dataTransfer?.types.includes('Files') ?? false;
	}

	async function ondrop(e: DragEvent) {
		e.preventDefault();
		dragging = 0;
		if (!e.dataTransfer) return;
		try {
			const items = await filesFromDrop(e.dataTransfer);
			if (items.some((i) => i.path.includes('/'))) await uploads.addTree(items, folderId);
			else await addAsking(items.map((i) => i.file));
		} catch (err) {
			toasts.error(err);
		}
	}

	async function leave() {
		if (!sharedRoot || !(await confirm({ title: t('Leave this folder'), body: sharedRoot.name, confirm: t('Leave this folder') }))) return;
		await run(() => api.removeMember(sharedRoot!.id, session.me!.user.id));
		goto('/shared');
	}

	function crumbHref(n: Node, i: number) {
		return i === 0 && !sharedRoot ? '/' : `/folder/${n.id}`;
	}
</script>

{#snippet typeSelect()}
	<select
		aria-label={t('Show')}
		class="h-9 rounded-md border border-line bg-bg px-1.5 text-muted [@media(pointer:coarse)]:h-11"
		bind:value={typeFilter}
		onchange={() => (selected = new Set())}
	>
		<option value="">{t('All')}</option>
		<option value="folders">{t('Folders')}</option>
		{#each fileKinds as f (f.kind)}<option value={f.kind}>{t(f.label)}</option>{/each}
		<option value="other">{t('Other files')}</option>
		{#if pinnedHere().length}<option value="shared-first">{t('Shared with me first')}</option>{/if}
	</select>
{/snippet}

<svelte:window onkeydown={shortcut} />

<svelte:head>
	<title>{title ? `${title} · KeptBox` : 'KeptBox'}</title>
</svelte:head>

<input bind:this={fileInput} type="file" multiple hidden onchange={() => pick(fileInput!, false)} />
<input bind:this={mediaInput} type="file" accept="image/*,video/*" multiple hidden onchange={() => pick(mediaInput!, false)} />
<input
	bind:this={versionInput}
	type="file"
	hidden
	onchange={() => {
		const file = versionInput?.files?.[0];
		if (file && versionTarget) uploads.add([file], folderId, versionTarget.name);
		if (versionInput) versionInput.value = '';
	}}
/>
<input bind:this={folderInput} type="file" webkitdirectory hidden onchange={() => pick(folderInput!, true)} />
<!-- The phone's camera, a photo or a film, straight into this folder (K1308). -->
<input bind:this={cameraInput} type="file" multiple accept="image/*" capture="environment" hidden onchange={() => pick(cameraInput!, false)} />
<input bind:this={videoInput} type="file" multiple accept="video/*" capture="environment" hidden onchange={() => pick(videoInput!, false)} />
{#if adding}
	<AddSheet
		onclose={() => (adding = false)}
		photos={() => mediaInput?.click()}
		video={() => videoInput?.click()}
		camera={() => cameraInput?.click()}
		files={() => fileInput?.click()}
		folder={() => folderInput?.click()}
		{newFolder}
		newText={() => (writing = true)}
	/>
{/if}

<!-- As tall as what it holds, not the screen: the bar at its top sticks only within it. -->
<section
	class="relative flex flex-1 shrink-0 flex-col"
	aria-label={title}
	ondragenter={(e) => hasFiles(e) && (e.preventDefault(), dragging++)}
	ondragover={(e) => hasFiles(e) && e.preventDefault()}
	ondragleave={() => (dragging = Math.max(0, dragging - 1))}
	ondrop={ondrop}
>
	<!-- Stays at the top of a long folder, with the path: New folder, the view and the order at hand (the owner, 2026-11-12). -->
	<div class="sticky top-0 z-20 flex min-h-14 shrink-0 items-center gap-2 bg-bg px-4 py-2 sm:flex-wrap md:px-6">
		<nav class="me-auto flex min-w-0 items-center gap-1 text-lg max-sm:flex-1 font-semibold tracking-tight" aria-label={t('Breadcrumb')}>
			{#if inside && onDisk && sharedRoot}
				<!-- Someone else's disk is among my files here, and so is the way back. -->
				<a href="/" class="truncate rounded px-1 text-muted hover:bg-hover hover:text-fg">{t('My files')}</a>
				<ChevronRight size={18} class="shrink-0 text-faint rtl:rotate-180" />
			{/if}
			{#if disks.list.length && !inside}
				<!-- Which disk this is, and the others a click away (ADR 0044). -->
				<button type="button" aria-haspopup="menu" class="flex h-8 shrink-0 items-center gap-1.5 rounded-full border border-line px-2.5 text-sm font-medium hover:bg-hover" onclick={(e) => chooseDisk(e)} onmouseenter={(e) => chooseDisk(e, true)} data-testid="disk-button">
					<HardDrive size={15} class="text-muted" />
					<span class="max-w-40 truncate">{onDisk ? onDisk.name : t('KeptBox')}</span>
					<ChevronDown size={14} class="text-muted" />
				</button>
			{/if}
			{#if sharedRoot && !onDisk}
				<!-- Where it is reached from, as any folder's path (K1133). -->
				<a href="/shared" class="truncate rounded px-1 text-muted hover:bg-hover hover:text-fg max-sm:hidden">{t('Shared with me')}</a>
				<ChevronRight size={18} class="shrink-0 text-faint max-sm:hidden rtl:rotate-180" />
			{/if}
			{#if crumbs.length <= 1}
				<h1 class="truncate">{onDisk ? onDisk.name : sharedRoot ? sharedRoot.name : t('My files')}</h1>
			{:else}
				{#each crumbs as n, i (n.id)}
					{#if i > 0}<ChevronRight size={18} class="shrink-0 text-faint rtl:rotate-180" />{/if}
					{#if i === crumbs.length - 1}
						<h1 class="truncate">{n.name}</h1>
					{:else}
						<a
							href={crumbHref(n, path.indexOf(n))}
							data-drop-id={n.id}
							class={['truncate rounded px-1 text-muted hover:bg-hover hover:text-fg', i > 0 && i < crumbs.length - 2 && 'max-sm:hidden']}
							>{i === 0 && !sharedRoot && (!onDisk || inside) ? t('My files') : n.name}</a
						>
					{/if}
				{/each}
			{/if}
		</nav>

		<button
			type="button"
			class="hidden h-9 items-center gap-2 rounded-md border border-line px-4 hover:bg-hover sm:flex"
			onclick={newFolder}
		>
			<FolderPlus size={16} class="text-muted" /> {t('New folder')}
		</button>
		<button
			type="button"
			class="hidden h-9 items-center gap-2 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover md:flex"
			onclick={(e) => {
				const r = e.currentTarget.getBoundingClientRect();
				menu = {
					x: r.left,
					y: r.bottom + 4,
					items: [
						{ label: t('Upload photos or videos'), icon: Images, now: true, action: () => mediaInput?.click() },
						{ label: t('Upload files'), icon: Upload, now: true, action: () => fileInput?.click() },
						{ label: t('Upload folder'), icon: FolderInput, now: true, action: () => folderInput?.click() }
					]
				};
			}}
		>
			<Upload size={16} /> {t('Upload')}
		</button>

		{#if sharedRoot}
			<a href="/trash?folder={sharedRoot.id}" class="grid size-11 shrink-0 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Deleted items')} title={t('Deleted items')}><Trash2 size={18} /></a>
			<button type="button" class="grid size-11 shrink-0 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Leave this folder')} title={t('Leave this folder')} onclick={leave}><LogOut size={18} /></button>
		{/if}
		<ViewToggle filter={listed.length > 0 ? typeSelect : undefined} filtered={!!typeFilter} disks={isRoot && inside} />
		<!-- The rest of a folder's choices, at the end of the bar, as in the app (the owner, 2026-12-09). -->
		<button type="button" class="grid size-11 shrink-0 place-items-center rounded-md text-muted hover:bg-hover sm:size-9" aria-label={t('More options')} title={t('More options')} aria-haspopup="menu" data-folder-more onclick={moreMenu}><EllipsisVertical size={18} /></button>
	</div>

	{#if typeFilter}
		<!-- On a phone the filter is behind a button: say what is hidden, and offer the way back. -->
		<div class="px-4 pb-2 sm:hidden">
			<button type="button" aria-label={t('All')} class="flex h-8 items-center gap-1.5 rounded-full bg-accent-soft px-3 font-medium text-accent" onclick={() => (typeFilter = '')}>
				{filterLabel} <X size={14} />
			</button>
		</div>
	{/if}


	{#if notFound}
		<EmptyState icon={FolderOpen} title={t('Folder not found')} body={t('It may have been moved to the trash or deleted.')} />
	{:else if failed}
		<Unloaded why={failed} again={() => load()} />
	{:else if loading && entries.length === 0}
		<div class="pt-10"><Loading count={8} /></div>
	{:else if listed.length === 0 && hiddenHere > 0}
		<EmptyState icon={EyeOff} title={t('Only hidden items here')} body={t('Show them with Show hidden files in the menu at the top.')} />
	{:else if listed.length === 0}
		<EmptyState
			icon={Upload}
			title={isRoot ? t('Drop files here to get started') : t('This folder is empty')}
			body={t('Drag files or folders anywhere on this page, or use Upload. Files stay on your server as regular files.')}
		/>
	{:else if shown.length === 0}
		<p class="px-4 py-12 text-center text-muted md:px-6">{t('Nothing of this type in this folder.')}</p>
	{:else}
		<!-- One block for both, so that the bar stays in sight down the whole list. -->
		<div>
			{#if selected.size > 0}
				<SelectionBar away={moving} count={selected.size} total={shown.filter(ours).length} onclear={() => (selected = new Set())} onall={() => (selected = new Set(shown.filter(ours).map((n) => n.id)))} onmore={(x, y) => showMenu(chosen[0], x, y)}>
					<button type="button" aria-label={t('Download')} class="flex h-10 items-center gap-2 rounded-md px-3 hover:bg-hover max-sm:px-2.5" onclick={() => (chosen.length === 1 && chosen[0].kind === 'file' ? download(chosen[0]) : downloadZip(chosen))}>
						<Download size={16} class="text-muted" /> <span class="max-sm:hidden">{t('Download')}</span>
					</button>
					<button type="button" aria-label={t('Share link…')} class="flex h-10 items-center gap-2 rounded-md px-3 hover:bg-hover max-sm:px-2.5" onclick={() => (chosen.length === 1 ? (sharing = chosen[0]) : (linking = chosen))}>
						<Link2 size={16} class="text-muted" /> <span class="max-lg:hidden">{t('Share link…')}</span>
					</button>
					<button type="button" class="flex h-10 items-center gap-2 rounded-md px-3 hover:bg-hover max-sm:hidden" onclick={() => (compressing = chosen)}>
						<Archive size={16} class="text-muted" /> {t('Compress')}
					</button>
					{#if !sharedRoot}
						<button type="button" aria-label={t('Move to…')} class="flex h-10 items-center gap-2 rounded-md px-3 hover:bg-hover max-sm:px-2.5" onclick={() => (picking = { items: chosen, copy: false })}>
							<FolderInput size={16} class="text-muted" /> <span class="max-lg:hidden">{t('Move to…')}</span>
						</button>
						{#if chosen.every((x) => x.kind === 'file' && !x.name.endsWith('.kbv'))}
							<button type="button" aria-label={t('Move to vault')} class="flex h-10 items-center gap-2 rounded-md px-3 hover:bg-hover max-sm:px-2.5" onclick={() => moveToVault(chosen)}>
								<Lock size={16} class="text-muted" /> <span class="max-lg:hidden">{t('Move to vault')}</span>
							</button>
						{/if}
					{/if}
					<button type="button" aria-label={t('Move to trash')} class="flex h-10 items-center gap-2 rounded-md px-3 text-danger hover:bg-hover max-sm:px-2.5" onclick={() => moveToTrash(chosen)}>
						<Trash2 size={16} /> <span class="max-sm:hidden">{t('Move to trash')}</span>
					</button>
				</SelectionBar>
			{/if}
			<FileList actions={rowActions} entries={ordered} reveal={revealId ?? toShow} editing={editingId} onrenamed={renamedInRow} bind:selected bind:dragging={moving} view={fileView.mode} columns={fileView.columns} onopen={open} onmenu={showMenu} {onkey} onmove={moveInto} />
		</div>
	{/if}

	{#if uploads.items.length === 0 && !notFound}
		<!-- On a phone the thumb reaches the bottom of the screen, not the top. -->
		<button
			type="button"
			aria-label={t('Add')}
			style="bottom: {player.current ? `${player.barHeight + 12}px` : '1.25rem'}"
			class="fixed end-5 z-20 grid size-[54px] place-items-center rounded-2xl border border-line bg-accent text-accent-fg shadow-pop hover:bg-accent-hover md:hidden"
			onclick={() => (adding = true)}
		>
			<Plus size={24} />
		</button>
	{/if}

	{#if arriving}
		<p class="pointer-events-none fixed bottom-4 start-1/2 z-30 -translate-x-1/2 rounded-full border border-line bg-bg px-4 py-1.5 text-sm text-muted shadow-pop" role="status">
			{t('{have} of {total} loaded…', { have: arriving.have.toLocaleString(), total: arriving.total.toLocaleString() })}
		</p>
	{/if}

	{#if dragging > 0}
		<div class="pointer-events-none absolute inset-2 z-20 grid justify-items-center rounded-xl border-2 border-dashed border-accent bg-accent-soft/80">
			<!-- In sight however long the folder: the words stay in the middle of the screen. -->
			<div class="sticky top-[40vh] flex h-fit flex-col items-center gap-2 text-accent">
				<Upload size={28} />
				<p class="font-medium">{t('Drop to upload to “{title}”', { title })}</p>
			</div>
		</div>
	{/if}
</section>

{#if albumFor}
	<AddToAlbum items={albumFor.ids} kind={albumFor.kind} onclose={() => (albumFor = null)} />
{/if}
{#if picking}
	{@const job = picking}
	<FolderPicker
		title={job.copy ? t('Copy to…') : t('Move to…')}
		action={job.copy ? t('Copy here') : t('Move here')}
		skip={job.items.map((n) => n.id)}
		onclose={() => (picking = null)}
		onpick={(folder) => {
			const { items, copy } = job; // job follows picking: read it first
			picking = null;
			(copy ? copyInto : moveInto)(items, folder);
		}}
	/>
{/if}
{#if unpacking}
	{@const zip = unpacking}
	<FolderPicker
		title={t('Unpack to…')}
		action={t('Unpack here')}
		onclose={() => (unpacking = null)}
		onpick={(folder) => {
			const it = zip; // zip follows unpacking: read it first
			unpacking = null;
			if (it) unpack(it, folder);
		}}
	/>
{/if}
{#if compressing}
	<CompressDialog parentId={folderId} items={compressing} onclose={() => (compressing = null)} ondone={() => load()} ontrash={moveToTrash} />
{/if}

{#if history}
	<VersionHistory node={history} onclose={() => (history = null)} onchanged={() => load()} />
{/if}

{#if sharing}
	<ShareDialog node={sharing} onclose={() => (sharing = null)} />
{/if}
{#if linking}
	<ItemsLinkDialog items={linking} onclose={() => (linking = null)} />
{/if}
{#if writing}
	<NewTextDialog {folderId} onclose={() => (writing = false)} />
{/if}
{#if giving}
	<ItemsPeopleDialog items={giving} onclose={() => (giving = null)} />
{/if}

{#if viewerId}
	<Viewer {files} id={viewerId} onclose={() => (viewerId = null)} onnavigate={(id) => (viewerId = id)} />
{/if}

{#if menu}
	<Menu {...menu} onclose={() => (menu = null)} />
{/if}
