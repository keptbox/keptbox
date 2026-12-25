// What can be done with photos one owns, the same on Photos, an album and a person's page (K1732, the
// owner: "everything Photos has"): download, into an album, a heart, moved to a folder, to the trash; each
// done says so, and a move or a delete with Undo (K1736). The pickers they open live in PhotoActionsHost,
// once in the app's layout.
import { Download, FolderInput, FolderOpen, Heart, HeartOff, ImagePlus, Link2, ListPlus, FolderLock, Trash2, Users } from '@lucide/svelte';
import { goto } from '$app/navigation';
import { SvelteSet } from 'svelte/reactivity';
import { api, type Node, type Refused } from '#lib/api.ts';
import { t } from '#lib/i18n/index.svelte.ts';
import { session } from '#lib/session.svelte.ts';
import { outOfSight } from '#lib/leaving.svelte.ts';
import { works } from '#lib/works.svelte.ts';
import { formatSize } from '#lib/components/FileList.svelte';
import { isAudio } from '#lib/player.svelte.ts';
import { toasts } from '#lib/toast.svelte.ts';
import { confirm } from '#lib/components/Dialog.svelte';
import type { MenuItem } from '#lib/components/Menu.svelte';

class PhotoDialogs {
	albumFor = $state<{ ids: string[]; kind?: 'photos' | 'music'; after?: () => void } | null>(null);
	moveFor = $state<{ items: Node[]; after?: () => void } | null>(null);
	// Shared as several files in My files are (K7202): with people on this server, or one link.
	peopleFor = $state<Node[] | null>(null);
	linkFor = $state<Node[] | null>(null);
}

/** The two ways to share what is chosen, for the bar's Share and for ⋮. */
export const shareItems = (list: Node[]): MenuItem[] => [
	{ label: t('Share with people…'), icon: Users, action: () => (photoDialogs.peopleFor = list) },
	{ label: t('Share link…'), icon: Link2, action: () => (photoDialogs.linkFor = list) }
];
export const photoDialogs = new PhotoDialogs();
session.onLeave(() => Object.assign(photoDialogs, { albumFor: null, moveFor: null, peopleFor: null, linkFor: null }));

export function fetchUrl(url: string, name = '') {
	const a = document.createElement('a');
	a.href = url;
	a.download = name;
	a.click();
}

export function downloadNodes(list: Node[]) {
	if (list.length === 1) fetchUrl(api.contentUrl(list[0].id, true), list[0].name);
	else if (list.length) fetchUrl(api.zipUrl(list.map((n) => n.id)));
}

/** Says how many did not go to the trash or move, and the first one's why (K1770). */
export function sayRefused(refused: Refused[]) {
	if (!refused.length) return;
	const why = refused[0].message;
	toasts.error(refused.length === 1 ? t('1 not moved: {why}', { why }) : t('{n} not moved: {why}', { n: refused.length, why }));
}

/** The same for those that were not copied. */
export function sayNotCopied(refused: Refused[]) {
	if (!refused.length) return;
	const why = refused[0].message;
	toasts.error(refused.length === 1 ? t('1 not copied: {why}', { why }) : t('{n} not copied: {why}', { n: refused.length, why }));
}

/** The same for those that did not come back from the trash (K1774). */
export function sayNotBack(refused: Refused[]) {
	if (!refused.length) return;
	const why = refused[0].message;
	toasts.error(refused.length === 1 ? t('1 not brought back: {why}', { why }) : t('{n} not brought back: {why}', { n: refused.length, why }));
}

/** Moves these back where each was, a request for each folder (K1774); now: as they are since the move. */
export async function moveBack(moved: { node: Node; from: string }[]) {
	const byFolder = new Map<string, Node[]>();
	for (const m of moved) byFolder.set(m.from, [...(byFolder.get(m.from) ?? []), m.node]);
	for (const [from, list] of byFolder) sayRefused((await works.run('move', list, from)).refused);
}

/** Which of these went, each as it is now with the folder it was in: on another disk it has a new ID. */
export function whatMoved(list: Node[], now: Node[]): { node: Node; from: string }[] {
	const as = new Map(now.map((n) => [n.was ?? n.id, n]));
	return list.filter((n) => n.parent_id && as.has(n.id)).map((n) => ({ node: as.get(n.id)!, from: n.parent_id! }));
}

// To the trash at once, no question: Undo brings them back (K1737). In one request (K1770).
export async function trashNodes(list: Node[], after?: () => unknown) {
	let gone: Node[] = [];
	const back = outOfSight(list);
	try {
		const r = await api.trashMany(list);
		gone = list.filter((n) => r.trashed.has(n.id));
		sayRefused(r.refused);
	} catch (e) {
		toasts.error(e);
	}
	Promise.resolve(after?.()).finally(back);
	if (!gone.length) return;
	const said = gone.length === 1 ? t('Moved “{name}” to the trash', { name: gone[0].name }) : t('Moved {n} items to the trash', { n: gone.length });
	toasts.undoable(said, t('Undo'), async () => {
		try {
			const r = await api.restoreMany(gone); // in one request (K1774)
			sayNotBack(r.refused);
			if (r.done.size) toasts.success(gone.length === 1 ? t('“{name}” is back', { name: gone[0].name }) : t('{n} items are back', { n: gone.length }));
		} catch (e) {
			toasts.error(e);
		}
		after?.();
	});
}

/** Says what of a deleting for good did not happen, and why. */
export function sayNotDeleted(refused: Refused[]) {
	if (!refused.length) return;
	const why = refused[0].message;
	toasts.error(refused.length === 1 ? t('1 not deleted: {why}', { why }) : t('{n} not deleted: {why}', { n: refused.length, why }));
}

/** How much room deleting for good made. What the storage figures say, not a sum of sizes: identical files are kept once. */
export async function sayFreed(before: number) {
	await session.refresh();
	const freed = before - (session.me?.used_bytes ?? before);
	toasts.success(freed > 0 ? t('{size} freed', { size: formatSize(freed) }) : t('Done'));
}

/** Asks before deleting for good; it cannot be undone. */
export const askForGood = (list: Node[]) =>
	confirm({
		title: list.length === 1 ? t('Delete forever?') : t('Delete {n} items forever?', { n: list.length }),
		body: list.length === 1 ? t('“{name}” will be deleted permanently. This cannot be undone.', { name: list[0].name }) : t('These items will be deleted permanently. This cannot be undone.'),
		confirm: t('Delete forever'),
		danger: true
	});

// Shift+Delete, as on a computer: for good, not to the trash, once asked. Answers how many went.
export async function deleteNodes(list: Node[], after?: () => unknown): Promise<number> {
	if (!list.length || !(await askForGood(list))) return 0;
	const before = session.me?.used_bytes ?? 0;
	const back = outOfSight(list);
	let gone = 0;
	try {
		const r = await api.deleteMany(list);
		gone = r.done.size;
		sayNotDeleted(r.refused);
	} catch (e) {
		toasts.error(e);
	}
	Promise.resolve(after?.()).finally(back);
	if (gone) sayFreed(before).catch(() => {}); // it went, whatever the figures say
	return gone;
}

// Into the locked folder (ADR 0064). Asked first, as there is no Undo: taking out again needs the password.
export async function lockNodes(list: Node[], after?: () => void) {
	const ok = await confirm({
		title: list.length === 1 ? t('Move to the locked folder?') : t('Move {n} items to the locked folder?', { n: list.length }),
		body: t('They are then shown nowhere else, and synced devices remove their copies. They leave their albums, and links to them stop working. The locked folder opens with your account password.'),
		confirm: t('Move')
	});
	if (!ok) return;
	try {
		const r = await api.lockMany(list);
		sayRefused(r.refused);
		if (r.done.size) toasts.success(r.done.size === 1 ? t('Moved to the locked folder') : t('Moved {n} items to the locked folder', { n: r.done.size }));
	} catch (e) {
		toasts.error(e);
	}
	after?.();
}

export async function favoriteNodes(list: Node[], on: boolean, after?: () => void) {
	try {
		sayRefused((await api.favoriteMany(list, on)).refused); // in one request (K1774)
		toasts.success(on ? t('Added to favorites') : t('Removed from favorites'));
	} catch (e) {
		toasts.error(e);
	}
	after?.();
}

// Into the folder chosen; Undo puts each back where it was.
export async function moveNodes(list: Node[], folder: string, after?: () => void) {
	let moved: { node: Node; from: string }[] = [];
	const those = list.filter((n) => n.parent_id && n.parent_id !== folder);
	try {
		const r = await works.run('move', those, folder);
		moved = whatMoved(those, r.nodes);
		sayRefused(r.refused);
	} catch (e) {
		toasts.error(e);
	}
	after?.();
	if (!moved.length) return;
	toasts.undoable(moved.length === 1 ? t('Moved “{name}”', { name: moved[0].node.name }) : t('Moved {n} items', { n: moved.length }), t('Undo'), async () => {
		try {
			await moveBack(moved);
		} catch (e) {
			toasts.error(e);
		}
		after?.();
	});
}

// The menu of one's own photos: ⋮ on a selection, or a right click on one.
export function photoMenu(list: Node[], after?: () => void, extra: MenuItem[] = []): MenuItem[] {
	const one = list.length === 1 ? list[0] : null;
	const hearted = list.every((n) => n.favorite);
	const items: MenuItem[] = [];
	if (one?.parent_id) items.push({ label: t('Show in folder'), icon: FolderOpen, action: () => goto(`/folder/${one.parent_id}?show=${one.id}`) });
	const songs = list.every(isAudio); // they have albums of their own (ADR 0094)
	items.push({ label: t('Add to album'), icon: songs ? ListPlus : ImagePlus, action: () => (photoDialogs.albumFor = { ids: list.map((n) => n.id), kind: songs ? 'music' : 'photos', after }) });
	items.push(...shareItems(list));
	items.push(hearted ? { label: t('Remove from favorites'), icon: HeartOff, action: () => favoriteNodes(list, false, after) } : { label: t('Add to favorites'), icon: Heart, action: () => favoriteNodes(list, true, after) });
	items.push({ label: t('Download'), icon: Download, action: () => downloadNodes(list) });
	items.push({ label: t('Move to…'), icon: FolderInput, action: () => (photoDialogs.moveFor = { items: list, after }) });
	items.push({ label: t('Move to locked folder'), icon: FolderLock, action: () => lockNodes(list, after) });
	if (extra.length) items.push({ separator: true }, ...extra);
	items.push({ separator: true }, { label: t('Move to trash'), icon: Trash2, danger: true, action: () => trashNodes(list, after) });
	return items;
}

// Done for the eye at once, for real after the toast's while unless Undo is pressed: for what the server
// cannot bring back, an album deleted or a photo taken out of one (K1736). A tab closed in that while
// leaves it undone, the safe way round.
const UNDO_MS = 9000;
const pending = new Set<() => void>();
export function deferred(message: string, commit: () => Promise<unknown>, restore?: () => void) {
	let settled = false;
	const run = async () => {
		if (settled) return;
		settled = true;
		pending.delete(run);
		try {
			await commit();
		} catch (e) {
			toasts.error(e);
			restore?.();
		}
	};
	pending.add(run);
	const timer = setTimeout(run, UNDO_MS);
	toasts.undoable(message, t('Undo'), () => {
		if (settled) return;
		settled = true;
		clearTimeout(timer);
		pending.delete(run);
		restore?.();
	});
}
// What waits is done before the page goes elsewhere in the app, so that a list loaded there is right.
export async function flushDeferred() {
	await Promise.all([...pending].map((run) => run()));
}

// Albums deleted but still within their Undo: left out of the list meanwhile.
export const albumsGoing = new SvelteSet<string>();
