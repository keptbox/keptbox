import { t } from '#lib/i18n/index.svelte.ts';
// Resumable uploads over tus 1.0.0. Uploads survive dropped connections
// (retry from the server's offset) and page reloads (adding the same file to
// the same folder again continues where it stopped).

import { ApiError, api, type Node } from './api.ts';
import { pageFetch, pageHeader } from './page-key.ts';
import { session } from './session.svelte.ts';
import { FIRST_CHUNK, nextChunk } from './chunks.ts';
import { serverName } from '#lib/names.ts';

export type UploadStatus = 'queued' | 'uploading' | 'done' | 'error' | 'canceled';

export type UploadItem = {
	id: number;
	name: string;
	size: number;
	sent: number;
	speed?: number; // bytes per second, smoothed
	status: UploadStatus;
	waiting?: 'network' | 'server'; // it could not go on, and tries again by itself: for what (ADR 0067)
	error?: string;
	parentId: string;
	batch?: number; // one of a folder or of many files, shown as one line
	node?: string; // once done: what it became, to open from the tray (K1139)
};

/** A folder, or many files at once: one line in the tray, not thousands. */
export type UploadBatch = { id: number; label: string; folder: boolean };

/** So long, or until the browser says the network is back. */
function pause(ms: number): Promise<void> {
	return new Promise((done) => {
		const over = () => {
			clearTimeout(timer);
			removeEventListener('online', over);
			done();
		};
		const timer = setTimeout(over, ms);
		addEventListener('online', over);
	});
}

type Waiter = { resolve: (node: string) => void; reject: (e: Error) => void };

type Job = {
	item: UploadItem;
	speedAt?: number;
	speedSent?: number;
	file: File;
	parentId: string;
	name: string;
	onConflict: 'rename' | 'replace' | 'replace_if_match';
	revision?: Pick<Node, 'id' | 'rev'>;
	url?: string;
	xhr?: XMLHttpRequest;
	mtime?: number; // the date the file keeps, if not now
	node?: string;
	waiter?: Waiter;
	fingerprint: string;
	chunk?: number; // the size of the next part, fitted to the connection (K1107)
};


const CONCURRENCY = 3;
const MAX_RETRIES = 8;
const STORE_KEY = 'kept-uploads';

// Read once and written at most once a second: with thousands of files, reading and writing the whole
// list for each of them was what kept the page busy.
let store: Record<string, string> | null = null;
let saving: ReturnType<typeof setTimeout> | null = null;

function loadStore(): Record<string, string> {
	if (store) return store;
	try {
		store = JSON.parse(localStorage.getItem(STORE_KEY) ?? '{}');
	} catch {
		store = {};
	}
	return store!;
}

function saveStore(s: Record<string, string>) {
	store = s;
	saving ??= setTimeout(() => {
		saving = null;
		try {
			localStorage.setItem(STORE_KEY, JSON.stringify(store));
		} catch {}
	}, 1000);
}

function b64(s: string) {
	return btoa(String.fromCharCode(...new TextEncoder().encode(s)));
}


class HttpError extends Error {
	constructor(
		public status: number,
		message: string
	) {
		super(message);
	}
}

async function errorMessage(res: Response) {
	const body = await res.json().catch(() => null);
	return body?.error?.message ? t(body.error.message) : t('Upload failed ({status})', { status: res.status });
}

let nextId = 1;

export class Uploads {
	items = $state<UploadItem[]>([]);
	batches = $state<UploadBatch[]>([]);
	private nextBatch = 1;
	private waiting: Job[] = []; // in the order they came; the first not started goes next
	/** tus endpoint: the owner's, or a share link's (which ignores parent_id). Public links keep
	 * resume URLs in memory only so their token and file names are never left in localStorage. */
	constructor(
		private endpoint = '/api/v1/uploads',
		private persist = true
	) {}

	private localUrls = new Map<string, string>();

	private jobs = new Map<number, Job>();
	private running = 0;
	private listeners = new Set<(parentId: string, nodeId?: string) => void>();

	/** Subscribe to finished uploads, e.g. to refresh a folder. */
	/** nodeId is what arrived in parentId: the file, or a folder of a folder dropped (K1801). */
	onUploaded(fn: (parentId: string, nodeId?: string) => void) {
		this.listeners.add(fn);
		return () => this.listeners.delete(fn);
	}

	get active() {
		return this.items.filter((i) => i.status === 'queued' || i.status === 'uploading').length;
	}

	/** A line for a folder, or for many files. */
	batch(label: string, folder: boolean): number {
		const id = this.nextBatch++;
		this.batches.push({ id, label, folder });
		return id;
	}

	/** Uploads files; with replaceName, one file becomes a new version of that file. Many at once are one
	 * line ([batch], or one made here), and go into the list in one step: one at a time, thousands of them
	 * held the page for a minute. */
	add(files: File[], parentId: string, replaceName?: string, extra: Pick<Job, 'mtime' | 'waiter' | 'revision'> = {}, batch?: number, replace?: Set<string>) {
		if (batch === undefined && files.length > 20) batch = this.batch(t('{n} files', { n: files.length }), false);
		const fresh = files.map((file): UploadItem => ({ id: nextId++, name: replaceName ?? serverName(file.name), size: file.size, sent: 0, status: 'queued', parentId, batch }));
		const from = this.items.length;
		this.items.push(...fresh);
		files.forEach((file, k) => {
			const name = replaceName ?? serverName(file.name); // one the server takes (K1703)
			const onConflict = extra.revision ? 'replace_if_match' : replaceName || replace?.has(file.name) ? 'replace' : 'rename'; // [replace]: files of these names become new versions
			const fingerprint = [this.endpoint, parentId, name, onConflict, file.size, file.lastModified, ...(extra.revision ? [extra.revision.id, extra.revision.rev] : [])].join('/');
			const job: Job = { item: this.items[from + k], file, parentId, name, onConflict, fingerprint, ...extra };
			this.jobs.set(fresh[k].id, job);
			this.waiting.push(job);
		});
		this.pump();
	}

	/** Cancels every file of a line, and those of none when [batch] is undefined and [all] is asked. */
	cancelBatch(batch: number) {
		for (const item of this.items) if (item.batch === batch && (item.status === 'queued' || item.status === 'uploading')) this.cancel(item.id);
	}

	cancelAll() {
		for (const item of this.items) if (item.status === 'queued' || item.status === 'uploading') this.cancel(item.id);
	}

	/** Another person in this tab, or none (K1779): their uploads stop, their list and the record of where
	 * each upload had got to go. */
	forgetAll() {
		this.cancelAll();
		this.clearFinished();
		store = {};
		try {
			localStorage.removeItem(STORE_KEY);
		} catch {}
	}

	/** Uploads one file and answers when it is there: with its id, or with why not. */
	send(file: File, parentId: string, mtime?: number): Promise<string> {
		return new Promise((resolve, reject) => this.add([file], parentId, undefined, { mtime, waiter: { resolve, reject } }));
	}

	/** Writes an editor's new version only if the file it opened is still current. */
	revise(file: File, node: Node): Promise<string> {
		return new Promise((resolve, reject) =>
			this.add([file], node.parent_id!, node.name, { revision: node, waiter: { resolve, reject } }));
	}

	/** Uploads files with relative paths ("A/B/c.txt"), creating folders as needed. */
	async addTree(entries: { file: File; path: string }[], parentId: string) {
		const folders = new Map<string, string>([['', parentId]]);
		const ensure = async (dir: string): Promise<string> => {
			const known = folders.get(dir);
			if (known) return known;
			const slash = dir.lastIndexOf('/');
			const parent = await ensure(slash < 0 ? '' : dir.slice(0, slash));
			const name = serverName(dir.slice(slash + 1));
			// Dropping a folder named "KeptBox Vault" at the top of My files must not put plain files
			// into the vault's folder (where they would vanish and be wiped if the vault starts over).
			if (parent === session.me?.root_id && name.toLowerCase() === 'keptbox vault') {
				for (let i = 2; i < 10_000; i++) {
					try {
						const node = await api.mkdir(parent, `${name} (${i})`, false);
						folders.set(dir, node.id);
						return node.id;
					} catch (e) {
						if (e instanceof ApiError && e.status === 409) continue;
						throw e;
					}
				}
			}
			const node = await api.mkdir(parent, name, true);
			folders.set(dir, node.id);
			return node.id;
		};
		const byFolder = new Map<string, File[]>();
		for (const { file, path } of entries) {
			const dir = path.includes('/') ? path.slice(0, path.lastIndexOf('/')) : '';
			const list = byFolder.get(dir);
			if (list) list.push(file);
			else byFolder.set(dir, [file]);
		}
		// One line for what was dropped: the folder's name when it is one, else how many.
		const tops = new Set(entries.map((e) => e.path.split('/')[0]));
		const batch = this.batch(tops.size === 1 ? [...tops][0] : t('{n} files', { n: entries.length }), tops.size === 1);
		for (const [dir, files] of [...byFolder].sort(([a], [b]) => a.localeCompare(b))) {
			this.add(files, await ensure(dir), undefined, {}, batch);
		}
		// The folders dropped, as they arrive where they were dropped (K1801).
		for (const [dir, id] of folders) if (dir && !dir.includes('/')) this.listeners.forEach((fn) => fn(parentId, id));
	}

	cancel(id: number) {
		const job = this.jobs.get(id);
		if (!job) return;
		const wasRunning = job.item.status === 'uploading';
		job.item.status = 'canceled';
		job.xhr?.abort();
		job.waiter?.reject(new Error(t('Upload failed')));
		if (job.url) {
			pageFetch(job.url, { method: 'DELETE', headers: { 'Tus-Resumable': '1.0.0' } }).catch(() => {});
			this.forget(job);
		}
		if (!wasRunning) this.jobs.delete(id);
	}

	/** About how long the rest takes, in seconds, at the speed of what goes now. */
	get secondsLeft(): number | null {
		let left = 0, speed = 0;
		for (const i of this.items) {
			if (i.status === 'queued' || i.status === 'uploading') left += Math.max(0, i.size - i.sent);
			if (i.status === 'uploading') speed += i.speed ?? 0;
		}
		return speed > 0 && left > 0 ? left / speed : null;
	}

	retry(id: number) {
		const job = this.jobs.get(id);
		if (job && job.item.status === 'error') {
			job.item.status = 'queued';
			job.item.error = undefined;
			this.waiting.unshift(job);
			this.pump();
		}
	}

	clearFinished() {
		this.items = this.items.filter((i) => i.status === 'queued' || i.status === 'uploading');
		this.batches = this.batches.filter((b) => this.items.some((i) => i.batch === b.id));
		for (const [id, job] of this.jobs) if (!this.items.some((i) => i.id === id)) this.jobs.delete(id);
		// keep Job.item pointing at the reactive objects that remain
		for (const it of this.items) {
			const job = this.jobs.get(it.id);
			if (job) job.item = it;
		}
	}

	private pump() {
		while (this.running < CONCURRENCY) {
			let job: Job | undefined;
			while ((job = this.waiting.shift()) && job.item.status !== 'queued');
			if (!job) return;
			this.running++;
			job.item.status = 'uploading';
			this.run(job).finally(() => {
				this.running--;
				this.pump();
			});
		}
	}

	private async run(job: Job) {
		let failures = 0;
		while (job.item.status === 'uploading') {
			try {
				let offset = await this.prepare(job);
				while (offset < job.file.size && job.item.status === 'uploading') {
					offset = await this.patch(job, offset);
					failures = 0;
				}
				if (job.item.status !== 'uploading') return;
				job.item.sent = job.file.size;
				job.item.status = 'done';
				job.item.node = job.node;
				this.forget(job);
				this.listeners.forEach((fn) => fn(job.parentId, job.node));
				if (job.node) job.waiter?.resolve(job.node);
				else job.waiter?.reject(new Error(t('Upload failed')));
				return;
			} catch (e) {
				if (job.item.status !== 'uploading') return;
				// 507: no room on the disk, or for this person on it. Trying on would only hide why.
				const permanent = e instanceof HttpError && ((e.status >= 400 && e.status < 500 && e.status !== 409 && e.status !== 423) || e.status === 507);
				if (permanent || ++failures > MAX_RETRIES) {
					job.item.status = 'error';
					job.item.error = e instanceof Error ? e.message : t('Upload failed');
					if (e instanceof HttpError && e.status === 404) this.forget(job);
					job.waiter?.reject(new Error(job.item.error));
					return;
				}
				const refused = e instanceof HttpError;
				if (!refused && !navigator.onLine) failures = 0; // no network at all says nothing about the file
				job.item.waiting = refused ? 'server' : 'network';
				job.item.speed = undefined;
				await pause(Math.min(30_000, 1000 * 2 ** Math.max(0, failures - 1)));
				job.item.waiting = undefined;
			}
		}
	}

	/** Returns the offset to continue from, creating the upload if needed. */
	private async prepare(job: Job): Promise<number> {
		job.url ??= this.persist ? loadStore()[job.fingerprint] : this.localUrls.get(job.fingerprint);
		if (job.url) {
			const res = await pageFetch(job.url, { method: 'HEAD', headers: { 'Tus-Resumable': '1.0.0' } });
			if (res.ok) {
				const offset = Number(res.headers.get('Upload-Offset') ?? 0);
				job.item.sent = offset;
				return offset;
			}
			if (res.status !== 404) throw new HttpError(res.status, t('Upload failed ({status})', { status: res.status }));
			this.forget(job);
		}
		const create = (date: string) =>
			pageFetch(this.endpoint, {
				method: 'POST',
				headers: {
					'Tus-Resumable': '1.0.0',
					'Upload-Length': String(job.file.size),
					...(job.revision ? { 'If-Match': `"${job.revision.rev}"` } : {}),
					'Upload-Metadata': `filename ${b64(job.name)},parent_id ${b64(job.parentId)},on_conflict ${b64(job.onConflict)}`
						+ (job.revision ? `,replaces ${b64(job.revision.id)}` : date)
				}
			});
		let res = await create(`,mtime ${b64(String(job.mtime ?? job.file.lastModified))}`);
		// A date before 1970, or ahead of the server's clock: better there without it than not at all.
		if (res.status === 400 && !job.revision) res = await create('');
		if (res.status !== 201) throw new HttpError(res.status, await errorMessage(res));
		job.url = res.headers.get('Location')!;
		job.node = res.headers.get('Kept-Node-Id') ?? undefined; // an empty file is done already
		if (this.persist) {
			const store = loadStore();
			store[job.fingerprint] = job.url;
			saveStore(store);
		} else {
			this.localUrls.set(job.fingerprint, job.url);
		}
		job.item.sent = 0;
		return 0;
	}

	// Twice a second at most, smoothed: single progress events are too jumpy to read.
	private measure(job: Job) {
		const now = performance.now();
		if (job.speedAt === undefined) {
			job.speedAt = now;
			job.speedSent = job.item.sent;
			return;
		}
		const ms = now - job.speedAt;
		if (ms < 500) return;
		const rate = Math.max(0, ((job.item.sent - (job.speedSent ?? 0)) / ms) * 1000);
		job.item.speed = job.item.speed === undefined ? rate : job.item.speed * 0.7 + rate * 0.3;
		job.speedAt = now;
		job.speedSent = job.item.sent;
	}

	private patch(job: Job, offset: number): Promise<number> {
		return new Promise((resolve, reject) => {
			const xhr = new XMLHttpRequest();
			job.xhr = xhr;
			xhr.open('PATCH', job.url!);
			for (const [name, value] of Object.entries(pageHeader())) xhr.setRequestHeader(name, value);
			xhr.setRequestHeader('Tus-Resumable', '1.0.0');
			xhr.setRequestHeader('Upload-Offset', String(offset));
			xhr.setRequestHeader('Content-Type', 'application/offset+octet-stream');
			xhr.upload.onprogress = (e) => {
				job.item.sent = offset + e.loaded;
				this.measure(job);
			};
			const size = job.chunk ?? FIRST_CHUNK;
			const began = performance.now();
			xhr.onload = () => {
				if (xhr.status === 204) {
					job.chunk = nextChunk(size, performance.now() - began);
					job.node = xhr.getResponseHeader('Kept-Node-Id') ?? job.node;
					resolve(Number(xhr.getResponseHeader('Upload-Offset')));
					return;
				}
				let msg = t('Upload failed ({status})', { status: xhr.status });
				try {
					msg = t(JSON.parse(xhr.responseText).error.message) || msg;
				} catch {}
				reject(new HttpError(xhr.status, msg));
			};
			xhr.onerror = () => reject(new Error(t('Network error')));
			xhr.onabort = () => reject(new Error('Canceled'));
			xhr.send(job.file.slice(offset, Math.min(offset + size, job.file.size)));
		});
	}

	private forget(job: Job) {
		if (this.persist) {
			const store = loadStore();
			delete store[job.fingerprint];
			saveStore(store);
		} else {
			this.localUrls.delete(job.fingerprint);
		}
		job.url = undefined;
	}
}

export const uploads = new Uploads();
session.onLeave(() => uploads.forgetAll());

/** Collects files and their relative paths from a drop, including folders. */
export async function filesFromDrop(dt: DataTransfer): Promise<{ file: File; path: string }[]> {
	const entries = [...dt.items]
		.filter((i) => i.kind === 'file')
		.map((i) => i.webkitGetAsEntry())
		.filter((e): e is FileSystemEntry => !!e);
	if (entries.length === 0) return [...dt.files].map((file) => ({ file, path: file.name }));

	const out: { file: File; path: string }[] = [];
	const walk = async (entry: FileSystemEntry, prefix: string): Promise<void> => {
		if (entry.isFile) {
			const file = await new Promise<File>((res, rej) => (entry as FileSystemFileEntry).file(res, rej));
			out.push({ file, path: prefix + file.name });
		} else if (entry.isDirectory) {
			const reader = (entry as FileSystemDirectoryEntry).createReader();
			let batch: FileSystemEntry[];
			do {
				batch = await new Promise<FileSystemEntry[]>((res, rej) => reader.readEntries(res, rej));
				for (const child of batch) await walk(child, prefix + entry.name + '/');
			} while (batch.length > 0);
		}
	};
	for (const e of entries) await walk(e, '');
	return out;
}
