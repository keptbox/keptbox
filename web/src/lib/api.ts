import { asks } from '#lib/opening.svelte.ts';
import { isBlend, lookBeside, modelKind, type FindBeside } from '#lib/model-files.ts';
import { pageFetch, pageHeader } from '#lib/page-key.ts';
import { t } from '#lib/i18n/index.svelte.ts';
import type { SongInfo } from '#lib/songs.ts';
import { noFilters, searchQuery, type SearchFilters } from '#lib/searchFilters.ts';

// Client for the KeptBox API (see api/openapi.yaml).

export type ServerInfo = {
	name: string;
	version: string;
	commit: string;
	schema_version: number;
	uptime_seconds: number;
};

export type User = {
	id: string;
	username: string;
	email: string;
	display_name: string;
	is_admin: boolean;
	quota_bytes: number | null;
	created_at: number;
	disabled: boolean;
};

export type PhotoPlace = { id: string; rev: number; lat: number; lon: number };
/** How a song is written down (issue #4); what the file does not say is missing. */
export type SongSound = { format: string; sample_rate?: number; bits?: number; bitrate?: number };
export type PhotoDetails = {
	sound?: SongSound; // of a song, and then nothing else
	text?: string; // read in the picture (ADR 0071)
	taken_at?: number;
	width?: number;
	height?: number;
	make?: string;
	model?: string;
	lens?: string;
	iso?: number;
	f_number?: number;
	exposure_time?: number;
	focal_length?: number;
	focal_length_35mm?: number;
	lat?: number;
	lon?: number;
	duration_ms?: number;
};
export type Me = { user: User; root_id: string; used_bytes: number; disk_total?: number; disk_free?: number };

export type Version = { id: string; rev: number; size: number; content_hash: string; created_at: number };

export type Passkey = { id: string; name: string; created_at: number; last_used_at: number | null };

export type AppPassword = { id: string; name: string; created_at: number; last_used_at: number | null };

export type AdminUser = User & { used_bytes: number };

export type Overview = {
	update: { version: string; url: string } | null;
	version: string;
	database: 'sqlite' | 'postgres';
	users: number;
	active_users: number;
	files: number;
	bytes: number;
	disk_free: number | null;
	disk_total: number | null;
	fast_dir?: string; // the folder with the database and the small pictures, where it is not in the data folder (ADR 0139)
	fast_free?: number;
	fast_total?: number;
	crash?: string; // the last unexpected stop, as the Go runtime wrote it (K1102)
	crash_at?: number;
};

/** New versions (ADR 0049): the administrator's setting, what is known, and how this server is updated. */
export type UpdatesInfo = {
	check: boolean;
	address: boolean; // false: this build has no release number, or KEPT_UPDATE_URL=off
	current: string;
	latest: { version: string; url?: string; important: boolean } | null;
	how: 'button' | 'container' | 'command';
};

export type AttachedDisk = { id: string; username: string; name: string; path: string; fixed: boolean; online: boolean };
export type BackupPlace = { name: string; spec: string; fixed: boolean };
/** Someone who may reach a disk (ADR 0044). */
export type DiskPerson = { user_id: string; username?: string; write: boolean; limit: number | null; used?: number };
/** A disk as an administrator attached it (ADR 0044). */
export type ManagedDisk = {
	id: string;
	name: string;
	path: string;
	layout: 'shared' | 'each';
	owner_id: string;
	owner: string;
	in_photos: boolean;
	limit: number | null;
	people: DiskPerson[];
	online: boolean;
	free?: number;
	total?: number;
	/** While its first listing goes on, what it has found so far (K1777). */
	indexing?: number;
};
export type DiskSpec = { name: string; path: string; layout: 'shared' | 'each'; in_photos: boolean; limit: number | null; people: DiskPerson[] };
export type AdminStorage = { disks: ManagedDisk[]; fixed_disks: AttachedDisk[]; places: BackupPlace[]; rclone: boolean; container?: boolean; backup_hour: number };
/** A folder of the server to choose from. Where choosing starts, `kind` says which are disks (ADR 0054). */
export type ServerFolder = { path: string; name: string; kind?: 'main' | 'disk'; data?: boolean; free?: number; total?: number };
/** What can be done with the folder being looked at: chosen (or why not), and a new one made in it. */
export type FolderHere = { choose: boolean; why?: string; write: boolean; hides?: string };

export type UserChange = Partial<{
	display_name: string;
	email: string;
	is_admin: boolean;
	quota_bytes: number | null;
	disabled: boolean;
	password: string;
	own_password: string; // the administrator's own: for a new password, and to make somebody an administrator
}>;

/** The sizes the server makes pictures in, on the longest side. */
export type ThumbSize = 256 | 768 | 2048;

export type Node = {
	id: string;
	/** What it was before it was moved to another disk, in that move's answer. */
	was?: string;
	parent_id: string | null;
	name: string;
	kind: 'file' | 'dir';
	size: number;
	/** A folder's size of before the last change: the new one comes from folderSizes. */
	size_old?: boolean;
	content_hash: string | null;
	mime: string | null;
	rev: number;
	mtime: number;
	created_at: number;
	trashed_at: number | null;
	duration_ms?: number; // videos, in folder lists, /files and search
	taken_at?: number; // as the file says, likewise
	favorite?: boolean; // the person asking marked it with a heart, likewise
	thumbhash?: string; // a picture's colours in about 25 bytes, drawn while the picture comes
	song?: SongInfo; // what a music file says about itself, in /files?type=audio (ADR 0077)
	album?: string; // only on this side: the album of songs it was opened in, its way to it (ADR 0094)
	shared_by?: string; // only on this side: a folder someone shared that I keep among my files (K908)
	disk?: string; // only on this side: a disk shown among my files (ADR 0137), and what it says now: nothing, or that it is away
};

export type Device = { id: string; user_agent: string; ip: string; created_at: number; last_seen_at: number; current: boolean };

export type BackupProgress = { phase: string; files: number; files_total: number; bytes: number; bytes_total: number; until?: number };
export type BackupJob = {
	plain: boolean;
	folders: string[];
	last_run_at: number | null;
	last_ok_at: number | null;
	last_error: string | null;
	files: number | null;
	sent: number | null;
	skipped: number | null;
};
export type BackupPlaceStatus = {
	name: string;
	kind: 'folder' | 'cloud';
	free_bytes: number | null;
	total_bytes: number | null;
	progress?: BackupProgress;
	/** How the last restore ended, or what the last run found: for t(). */
	said?: { text: string; with?: Record<string, string> }[];
	backup: BackupJob | null;
};
/** Files brought in from another service (K1041). */
export type RewindItem = { node: Node; version_id?: string; size: number; trashed?: boolean };
export type ImportJob = { kind: 'webdav' | 'takeout' | 'dropbox' | 'immich'; from: string; state: 'running' | 'done' | 'failed' | 'stopped'; files: number; bytes: number; skipped: number; had?: number; named?: number; phase?: 'listing' | 'folders' | 'files' | 'people' | 'albums'; folders: number; total?: number; total_bytes?: number; error?: string; folder_id?: string; started_at: number; finished_at?: number };

export type BackupStatus = { places: BackupPlaceStatus[]; hour: number; next: number };
export type BackupSnapshot = { name: string; time: number };

/** Many files changed or gone in a short time, not by one's own hand (ADR 0070). */
/** What others sent through one's open links, by the folder it lies in, and not seen yet. */
export interface Arrivals {
	files: number;
	at: number;
	to: number;
	folders: { id: string; name: string; files: number }[];
}
export type Alarm = { from: number; to: number; changed: number; deleted: number; via: { kind: 'desktop' | 'webdav' | 'link' | 'member' | 'disk'; name?: string; files: number }[] };
export type Rollback = { items: { node: Node; action: 'version' | 'restore' | 'trash' }[]; unknown: Node[]; failed: number };

/** A disk this person reaches (ADR 0044): one of their own files' top folders, or a shared one they were let into. */
export type Disk = {
	node_id: string;
	name: string;
	online: boolean;
	free: number;
	total: number;
	write: boolean;
	limit?: number;
	used: number;
	owner?: string;
	backup: boolean;
	/** Its photos show in this person's Photos (their own choice). */
	photos: boolean;
	/** While its first listing goes on, what it has found so far (K1777). */
	indexing?: number;
};

export type ContentHit = { node: Node; snippet: string };

export type FileFilter = { type?: string; sort?: 'date' | 'oldest' | 'size' | 'smallest' | 'name' | 'name-desc' | 'type' | 'type-desc' | 'taken'; min_size?: number; older_than_days?: number; no_hidden?: 1 };

/** One that did not go to the trash, and why (the message already in the person's language). */
export type Refused = { id: string; code: string; message: string };

/** A move, a copy or photos put in order (ADR 0107) that the server goes on with by itself (ADR 0104). */
export type Work = {
	id: string;
	kind: 'move' | 'copy' | 'arrange';
	state: 'running' | 'done' | 'stopped' | 'failed';
	items: number;
	parent_id: string;
	folder: string;
	went: number;
	refused: number;
	started_at: number;
	code?: string;
	message?: string;
	files: number;
	done_files: number;
	bytes: number;
	done_bytes: number;
	name?: string;
};
/** work alone: it goes on. With what went and what did not: it is over. */
export type WorkAnswer = { work?: Work; moved?: Node[]; copied?: Node[]; refused?: Refused[] };

/** What many at once did: the IDs that went, those that did not, and the nodes as they are now where the
 * server says (K1774). */
export type ManyResult = { done: Set<string>; refused: Refused[]; nodes: Node[] };

// Sends a thousand at a time; what went is the list under key (IDs, or nodes).
async function inParts(list: Node[], path: string, key: string | null, body: (part: Node[]) => unknown): Promise<ManyResult> {
	const out: ManyResult = { done: new Set(), refused: [], nodes: [] };
	for (let i = 0; i < list.length; i += 1000) {
		const part = list.slice(i, i + 1000);
		const r = await request<Record<string, unknown>>('POST', path, { body: body(part) });
		if (key === null) for (const n of part) out.done.add(n.id);
		else
			for (const x of (r[key] as (string | Node)[]) ?? []) {
				if (typeof x === 'string') out.done.add(x);
				else (out.done.add(x.id), out.nodes.push(x));
			}
		for (const x of (r.refused as Refused[]) ?? []) out.refused.push({ ...x, message: t(x.message) });
	}
	return out;
}

/** The browser keeps small pictures. Asked for past what is kept, the answer, that there is none, takes their place. */
async function forgetPictures(list: Node[]) {
	const waiting = list.filter((n) => n.kind === 'file').flatMap((n) => ([256, 768, 2048] as const).map((size) => api.thumbnailUrl(n, size)));
	await Promise.all(
		Array.from({ length: 4 }, async () => {
			for (let url = waiting.pop(); url; url = waiting.pop()) await fetch(url, { cache: 'reload' }).catch(() => {});
		})
	);
}

export class ApiError extends Error {
	constructor(
		public status: number,
		public code: string,
		message: string
	) {
		super(message);
	}
}

let onUnauthorized: (() => void) | null = null;

/** Called when a request fails because the session ended. */
export function setUnauthorizedHandler(fn: () => void) {
	onUnauthorized = fn;
}

const unreached = () => new ApiError(0, 'network', t('Cannot reach the server. Check your connection.'));

/** What the server says. A line that breaks in the middle of it, or something else that answers in the server's place (a proxy's page to
 *  sign in at), is a server that was not reached; it used to be "Unexpected token '<'". */
async function said<T>(res: Response, read: () => Promise<T>): Promise<T> {
	try {
		if (/^text\/html\b/i.test(res.headers.get('Content-Type') ?? '')) throw unreached();
		return await read();
	} catch (e) {
		if (e instanceof ApiError || (e instanceof DOMException && e.name === 'AbortError')) throw e;
		throw unreached();
	}
}

async function request<T>(method: string, path: string, opts: Parameters<typeof ask>[2] = {}): Promise<T> {
	const answered = method === 'GET' ? asks() : () => {};
	try {
		return await ask<T>(method, path, opts);
	} finally {
		answered();
	}
}

async function ask<T>(
	method: string,
	path: string,
	opts: { body?: unknown; headers?: Record<string, string>; signal?: AbortSignal } = {}
): Promise<T> {
	const headers: Record<string, string> = { Accept: 'application/json', ...opts.headers };
	let body: BodyInit | undefined;
	if (opts.body instanceof Blob) {
		headers['Content-Type'] = opts.body.type;
		body = opts.body;
	} else if (opts.body !== undefined) {
		headers['Content-Type'] = 'application/json';
		body = JSON.stringify(opts.body);
	}
	let res: Response;
	try {
		res = await pageFetch(`/api/v1${path}`, { method, headers, body, signal: opts.signal });
	} catch (e) {
		if (e instanceof DOMException && e.name === 'AbortError') throw e;
		throw unreached();
	}
	if (!res.ok) {
		const err = await res.json().catch(() => null);
		const e = new ApiError(res.status, err?.error?.code ?? 'http_error', t(err?.error?.message ?? res.statusText));
		// Only when the session itself is over: a wrong or missing two-factor code is a 401 too.
		if (e.code === 'unauthenticated' && !path.startsWith('/auth/') && path !== '/me') onUnauthorized?.();
		throw e;
	}
	if (res.status === 204) return undefined as T;
	// Accepted: a body when there is one, as a started import's (K1103); nothing otherwise.
	return said<T>(res, async () => {
		if (res.status !== 202) return res.json();
		const text = await res.text();
		return text ? JSON.parse(text) : undefined;
	});
}

export type ShareLink = {
	id: string;
	node_id: string;
	token: string;
	url: string;
	has_password: boolean;
	allow_download: boolean;
	allow_upload: boolean;
	expires_at: number | null;
	max_downloads: number | null;
	download_count: number;
	max_upload_bytes: number | null;
	uploaded_bytes: number;
	upload_types: string[] | null; // the kinds of files it takes (ADR 0112); null for every kind
	open_count?: number; // by others; never by whom
	opened_at?: number | null;
	created_at: number;
	recipient: string | null;
	items?: string[]; // a link for several (K813)
	name: string | null; // tells links apart in the list
};

/** What a member may do besides looking (K712). */
export type Rights = { can_add: boolean; can_change: boolean; can_delete: boolean };
export type Member = { id: string; username: string; display_name: string } & Rights;
// Albums (K301, ADR 0034): references to photos and videos, shared with accounts that may add or only look.
export type AlbumOwner = { id: string; username: string; display_name: string };
export type Album = { id: string; name: string; kind?: 'photos' | 'music'; // of songs: ADR 0094
	 owner: AlbumOwner; mine: boolean; can_add: boolean; count: number; cover_id: string | null; covers?: string[]; members: number; created_at: number; updated_at: number };
export type AlbumMember = AlbumOwner & { can_add: boolean };
export type AlbumItem = Node & { added_by: string; added_at: number; mine: boolean };
export type Person = { id: string; name: string; hidden: boolean; faces: number; photos: number; cover_face_id: string };

export type SharedFolder = { node: Node; shared_by: string; in_my_files: boolean; in_photos: boolean } & Rights;
/** A folder Photos could be kept to: the names of the folders above it from the top (`path`), their IDs (`above`), the
 *  photos and videos in it and below it (`items`) and how many of them say when they were taken (`dated`). */
export type FolderSuggestion = { node: Node; path: string[]; above: string[]; items: number; dated: number };

export type SharedItem = { id: string; name: string; kind: 'file' | 'dir'; size: number; mime: string | null; rev: number; mtime: number; url: string; shared_by: string; shared_at: number };

export type LinkOptions = {
	allow_download: boolean;
	allow_upload: boolean;
	password?: string;
	expires_at?: number | null;
	max_downloads?: number | null;
	max_upload_bytes?: number | null;
	upload_types?: string[] | null;
};

export type ArchiveEntry = { path: string; size: number; dir: boolean; modified: number; encrypted?: boolean };
export type ArchiveListing = { format: string; entries: ArchiveEntry[]; truncated: boolean };

const rev = (n: Node) => ({ 'If-Match': `"${n.rev}"` });

// The face model, its download on its way, and how far the photos are read (K1716, K1740).
export type AdminFaces = {
	available: boolean;
	opencv: string;
	model: 'off' | 'light' | 'arcface';
	// The one for this server's memory, and the memory in bytes (0 when not known; the owner, 2026-12-09).
	recommended?: 'off' | 'light' | 'arcface';
	memory?: number;
	download?: { file: string; done: number; total: number; error: string };
	scanned?: number;
	photos?: number;
};

// The text in photos (ADR 0071): whether it is on, and how many photos were read of how many.
/** What is looked for in one's own photos (ADR 0082): one's choice, and whether the server does it at all. */
export interface PhotoReading {
	people: { on: boolean; server: boolean };
	texts: { on: boolean; server: boolean };
}
export type AdminPhotoText = {
	available: boolean;
	on: boolean;
	read: number;
	photos: number;
	download?: { file: string; done: number; total: number; error: string };
};

// The built-in SQLite, a PostgreSQL that runs already, or one KeptBox runs itself (ADR 0048).
export type DatabaseKind = 'sqlite' | 'postgres' | 'managed';
// Whether KeptBox can run a PostgreSQL of its own here, and if not, why.
export type ManagedChoice = { available: boolean; version?: number; why?: string };

export type AdminDatabase = {
	kind: DatabaseKind;
	managed?: ManagedChoice;
	running?: string[];
	address?: string;
	given: boolean;
	last_move?: { at: number; from: string; to: string; rows: number; error?: string };
};

export type DataPlace = {
	path: string;
	type: string;
	total_bytes: number;
	free_bytes: number;
	card: boolean;
	current: boolean;
	writable: boolean;
	recommended: boolean;
};

export const api = {
	serverInfo: () => request<ServerInfo>('GET', '/server/info'),

	setupStatus: () => request<{ needs_setup: boolean; places?: DataPlace[]; database?: { kind: DatabaseKind; choosable: boolean; managed?: ManagedChoice; running?: string[] } }>('GET', '/setup'),
	// SQLite (address ''), an empty PostgreSQL database, or KeptBox's own (managed), before the first account;
	// the server starts again (K1730, ADR 0048).
	setupDatabase: (address: string, managed = false) => request<undefined>('POST', '/setup/database', { body: managed ? { managed } : { address } }),
	setupLocation: (path: string) => request<{ folder: string } | undefined>('POST', '/setup/location', { body: { path } }),
	setup: (u: { username: string; email: string; display_name?: string; password: string }) => request<Me>('POST', '/setup', { body: u }),
	login: (login: string, password: string, code = '') => request<Me>('POST', '/auth/login', { body: { login, password, code } }),
	totp: () => request<{ enabled: boolean }>('GET', '/me/totp'),
	totpStart: (password: string) => request<{ secret: string; uri: string }>('POST', '/me/totp/start', { body: { password } }),
	totpConfirm: (code: string) => request<{ recovery_codes: string[] }>('POST', '/me/totp/confirm', { body: { code } }),
	totpDisable: (password: string, code: string) => request<void>('POST', '/me/totp/disable', { body: { password, code } }),
	me: () => request<Me>('GET', '/me'),
	changePassword: (current: string, next: string, removeAppPasswords: boolean) =>
		request<void>('POST', '/me/password', { body: { current_password: current, new_password: next, remove_app_passwords: removeAppPasswords } }),
	vault: () => request<{ header: string | null; revision: number; began?: number; app_only?: boolean }>('GET', '/me/vault'),
	setVault: (header: string, revision: number) => request<{ revision: number; began?: number }>('PUT', '/me/vault', { body: { header, revision } }),
	vaultItems: async () => (await request<{ items: { id: string; rev: number; size: number; meta: string; created_at: number }[] }>('GET', '/me/vault/items')).items,
	// began: the vault it was sealed for. Another one, begun since, takes nothing of it.
	setVaultItem: (id: string, meta: string, began?: number) => request<void>('PUT', `/me/vault/items/${id}`, { body: { meta, began } }),
	backup: () => request<BackupStatus>('GET', '/me/backup'),
	enableBackup: (target: string, passphrase: string) => request<void>('PUT', '/me/backup', { body: { target, passphrase } }),
	disableBackup: (target: string) => request<void>('POST', '/me/backup/off', { body: { target } }),
	runBackup: (target: string) => request<void>('POST', '/me/backup/run', { body: { target } }),
	stopBackup: (target: string) => request<void>('POST', '/me/backup/stop', { body: { target } }),
	setBackupFolders: (target: string, folders: string[]) => request<void>('PUT', '/me/backup/folders', { body: { target, folders } }),
	backupSnapshots: async (target: string, passphrase: string) => (await request<{ items: BackupSnapshot[] }>('POST', '/me/backup/snapshots', { body: { target, passphrase } })).items,
	restoreBackup: (target: string, snapshot: string, passphrase: string) => request<void>('POST', '/me/backup/restore', { body: { target, snapshot, passphrase } }),
	rollback: (id: string, at: number, apply: boolean) => request<Rollback>('POST', `/nodes/${id}/rollback`, { body: { at, apply } }),
	disks: async () => (await request<{ items: Disk[] }>('GET', '/me/disks')).items,
	devices: async () => (await request<{ items: Device[] }>('GET', '/me/devices')).items,
	signOutDevice: (id: string) => request<void>('DELETE', `/me/devices/${id}`),
	signOutOthers: () => request<void>('POST', '/me/devices/sign-out-others'),

	passkeys: async () => (await request<{ items: Passkey[] }>('GET', '/me/passkeys')).items,
	beginPasskey: (password: string, code: string) => request<unknown>('POST', '/me/passkeys/begin', { body: { password, code } }),
	finishPasskey: (name: string, credential: object) =>
		request<Passkey>('POST', `/me/passkeys/finish?name=${encodeURIComponent(name)}`, { body: credential }),
	deletePasskey: (id: string) => request<void>('DELETE', `/me/passkeys/${id}`),
	beginPasskeyLogin: () => request<unknown>('POST', '/auth/passkey/begin'),
	finishPasskeyLogin: (credential: object) => request<Me>('POST', '/auth/passkey/finish', { body: credential }),

	appPasswords: async () => (await request<{ items: AppPassword[] }>('GET', '/me/app-passwords')).items,
	createAppPassword: (name: string, password: string, code: string) =>
		request<{ app_password: AppPassword; secret: string; username: string }>('POST', '/me/app-passwords', { body: { name, password, code } }),
	deleteAppPassword: (id: string) => request<void>('DELETE', `/me/app-passwords/${id}`),
	renameAppPassword: (id: string, name: string) => request<void>('PATCH', `/me/app-passwords/${id}`, { body: { name } }),

	appCode: (challenge: string, userId: string) => request<{ code: string }>('POST', '/auth/app-code', { body: { challenge, user_id: userId } }),
	overview: () => request<Overview>('GET', '/admin/overview'),
	adminStorage: () => request<AdminStorage>('GET', '/admin/storage'),
	/** For a disk, a folder may hold KeptBox's data, which is then left out; for a backup place it may not. */
	adminFolders: (path: string, forDisk = false) => request<{ items: ServerFolder[]; here?: FolderHere }>('GET', `/admin/folders?path=${encodeURIComponent(path)}${forDisk ? '&for=disk' : ''}`),
	addDisk: (user_id: string, name: string, path: string, password: string) => request<AttachedDisk>('POST', '/admin/disks', { body: { user_id, name, path, password } }),
	/** A disk attached as chosen (ADR 0044): how it shows, who reaches it, a limit. */
	attachDisk: (spec: DiskSpec & { new_folder?: string }, password: string) => request<ManagedDisk>('POST', '/admin/disks', { body: { ...spec, password } }),
	/** Who reaches a disk, the limits and Photos; its name, folder and layout stay. */
	changeDisk: (id: string, spec: Omit<DiskSpec, 'name' | 'path' | 'layout'>, password: string) => request<ManagedDisk>('PUT', `/admin/disks/${id}`, { body: { ...spec, password } }),
	removeDisk: (id: string, password: string) => request<void>('POST', `/admin/disks/${id}/remove`, { body: { password } }),
	addBackupPlace: (place: { name: string; path?: string; new_folder?: string; remote?: string; password: string }) => request<BackupPlace>('POST', '/admin/backup-places', { body: place }),
	removeBackupPlace: (name: string, password: string, force = false) => request<void>('POST', `/admin/backup-places/${encodeURIComponent(name)}/remove`, { body: { password, force } }),
	/** rclone's remotes on the server, each with its kind ("drive", "webdav") where rclone says it (K1753). */
	rcloneRemotes: async () => await request<{ items: string[]; types: Record<string, string> }>('GET', '/admin/rclone-remotes'),
	importStatus: async () => (await request<{ job: ImportJob | null }>('GET', '/me/import')).job,
	/** Whether this server brings files in from Dropbox (K1140). */
	importOffers: async () => (await request<{ dropbox?: boolean }>('GET', '/me/import')).dropbox === true,
	/** A Dropbox sign-in begun: its page, which shows a code to paste back. */
	dropboxSignIn: async () => (await request<{ url: string }>('POST', '/me/import/dropbox')).url,
	startImport: async (body: { kind: 'webdav'; url: string; username: string; password: string } | { kind: 'takeout'; node_id: string } | { kind: 'dropbox'; code: string } | { kind: 'immich'; url: string; api_key: string; no_albums?: boolean; no_people?: boolean; no_photos?: boolean; no_videos?: boolean }) =>
		(await request<{ job: ImportJob }>('POST', '/me/import', { body })).job,
	stopImport: () => request<void>('DELETE', '/me/import'),
	forgetCrash: () => request<void>('DELETE', '/admin/crash'),
	adminUpdates: () => request<UpdatesInfo>('GET', '/admin/updates'),
	setUpdateCheck: (check: boolean) => request<UpdatesInfo>('PUT', '/admin/updates', { body: { check } }),
	/** Puts the newest signed release in place; the server then starts again (ADR 0049). */
	installUpdate: (password: string) => request<{ version: string }>('POST', '/admin/updates/install', { body: { password } }),
	/** Disks the server sees below the allowed roots (K1040). */
	setBackupHour: (hour: number) => request<void>('PUT', '/admin/backup-hour', { body: { hour } }),
	customCss: async () => (await request<{ css: string }>('GET', '/admin/custom-css')).css,
	setCustomCss: (css: string) => request<void>('PUT', '/admin/custom-css', { body: { css } }),
	// Which recognizer finds the people in photos (K1716): the light one, or ArcFace.
	adminDatabase: () => request<AdminDatabase>('GET', '/admin/database'),
	// Copied over at the next start, which this asks for (K1730).
	adminMoveDatabase: (to: DatabaseKind, address: string, password: string) => request<undefined>('POST', '/admin/database', { body: { to, address, password } }),
	adminFaces: () => request<AdminFaces>('GET', '/admin/faces'),
	setAdminFaces: (model: 'off' | 'light' | 'arcface') => request<void>('PUT', '/admin/faces', { body: { model } }),
	photoReading: () => request<PhotoReading>('GET', '/me/photo-reading'),
	setPhotoReading: (choice: { people?: boolean; texts?: boolean }) => request<void>('PUT', '/me/photo-reading', { body: choice }),
	adminPhotoText: () => request<AdminPhotoText>('GET', '/admin/photo-text'),
	setAdminPhotoText: (on: boolean) => request<void>('PUT', '/admin/photo-text', { body: { on } }),
	users: async () => (await request<{ items: AdminUser[] }>('GET', '/admin/users')).items,
	createUser: (u: { username: string; email: string; display_name?: string; password: string; is_admin: boolean; quota_bytes: number | null; own_password?: string }) =>
		request<AdminUser>('POST', '/admin/users', { body: u }),
	deleteUser: (id: string, username: string, ownPassword: string) => request<void>('DELETE', `/admin/users/${id}`, { body: { confirm: username, own_password: ownPassword } }),
	updateUser: (id: string, c: UserChange) => request<AdminUser>('PATCH', `/admin/users/${id}`, { body: c }),

	node: (id: string, signal?: AbortSignal) => request<Node>('GET', `/nodes/${id}`, { signal }),
	children: async (id: string) => (await request<{ items: Node[] }>('GET', `/nodes/${id}/children`)).items,
	/** A part of a folder, with how many it holds (K819); a server from before sends it whole, without a total. */
	/** The sizes of a folder's folders, for a listing that went without them (K902). */
	folderSizes: async (id: string) => (await request<{ sizes: Record<string, number> }>('GET', `/nodes/${id}/folder-sizes`)).sizes,
	childrenPage: (id: string, offset: number, limit: number) => request<{ items: Node[]; total?: number }>('GET', `/nodes/${id}/children?offset=${offset}&limit=${limit}`),
	path: async (id: string) => (await request<{ items: Node[] }>('GET', `/nodes/${id}/path`)).items,
	mkdir: (parentId: string, name: string, existOk = false) =>
		request<Node>('POST', `/nodes/${parentId}/children`, { body: { name, kind: 'dir', exist_ok: existOk } }),
	/** Turns a photo by quarters to the right and then keeps only the crop, in parts of the picture as it is once turned.
	 * It stays the same photo, with what it was among its versions (ADR 0066). */
	editPhoto: (n: Node, turns: number, crop: { x: number; y: number; w: number; h: number } | null) =>
		request<Node>('POST', `/nodes/${n.id}/edit`, { body: { turns, ...(crop && { crop }) }, headers: rev(n) }),
	rename: (n: Node, name: string) => request<Node>('PATCH', `/nodes/${n.id}`, { body: { name }, headers: rev(n) }),
	trash: (n: Node) => request<void>('DELETE', `/nodes/${n.id}`, { headers: rev(n) }),
	// Many to the trash, a thousand in each request (K1770): one each, thousands took minutes. What did not
	// go comes back with why, in the person's language; one that may not go stops nothing else.
	trashMany: async (list: Node[]) => {
		const r = await inParts(list, '/nodes/trash', 'trashed', (part) => ({ items: part.map((n) => ({ id: n.id, rev: n.rev })) }));
		return { trashed: r.done, refused: r.refused };
	},
	// The extra copies of same files to the trash (K1775): the server compares each with the one kept, byte
	// for byte, first, and keeps what differs.
	cleanDuplicates: async (groups: { keep: string; remove: Node[] }[]) => {
		const r = await request<{ trashed: string[]; refused: Refused[] }>('POST', '/me/duplicates/clean', {
			body: { groups: groups.map((g) => ({ keep: g.keep, remove: g.remove.map((n) => ({ id: n.id, rev: n.rev })) })) }
		});
		return { trashed: new Set(r.trashed), refused: r.refused.map((x) => ({ ...x, message: t(x.message) })) };
	},
	/** Background cleaning of all duplicate groups: status, start, stop. */
	duplicateCleaningStatus: async () => {
		const r = await request<{ job: DuplicateCleanJob | null }>('GET', '/me/duplicates/cleaning');
		return r.job ? { ...r.job, refused: r.job.refused.map((x) => ({ ...x, message: t(x.message) })) } : null;
	},
	startDuplicateCleaning: async (account: string, keep: string[] = []) => {
		const r = await request<{ job: DuplicateCleanJob }>('POST', '/me/duplicates/cleaning', { body: { account, keep } });
		return { ...r.job, refused: r.job.refused.map((x) => ({ ...x, message: t(x.message) })) };
	},
	stopDuplicateCleaning: () => request<void>('DELETE', '/me/duplicates/cleaning'),
	// The same for bringing back, deleting for good, moving, marking and taking out of an album (K1774).
	restoreMany: (list: Node[]) => inParts(list, '/trash/restore', 'restored', (part) => ({ ids: part.map((n) => n.id) })),
	purgeMany: (list: Node[]) => inParts(list, '/trash/purge', 'purged', (part) => ({ ids: part.map((n) => n.id) })),
	startWork: (kind: 'move' | 'copy', list: Node[], parentId: string) =>
		request<WorkAnswer>('POST', kind === 'move' ? '/nodes/move' : '/nodes/copy', {
			body: { parent_id: parentId, background: true, ...(kind === 'move' ? { items: list.map((n) => ({ id: n.id, rev: n.rev })) } : { ids: list.map((n) => n.id) }) }
		}),
	works: async () => (await request<{ items: Work[] }>('GET', '/me/work')).items,
	workOver: (id: string) => request<WorkAnswer>('GET', `/me/work/${id}`),
	stopWork: (id: string) => request<void>('DELETE', `/me/work/${id}`),
	/** Past the trash: into it and out of it for good at once, so that what stops half way is still in the trash. */
	deleteMany: async (list: Node[]): Promise<ManyResult> => {
		const r = await api.trashMany(list);
		const p = await api.purgeMany(list.filter((n) => r.trashed.has(n.id)));
		return { ...p, refused: [...r.refused, ...p.refused] };
	},
	favoriteMany: (list: Node[], on: boolean) => inParts(list, '/me/favorites', 'done', (part) => ({ on, ids: part.map((n) => n.id) })),
	removeManyFromAlbum: (album: string, list: Node[]) => inParts(list, `/albums/${album}/items/remove`, null, (part) => ({ ids: part.map((n) => n.id) })),

	versions: async (id: string) => (await request<{ items: Version[] }>('GET', `/nodes/${id}/versions`)).items,
	versionUrl: (id: string, vid: string) => `/api/v1/nodes/${id}/versions/${vid}/content`,
	versionThumbnailUrl: (id: string, v: Version, size: ThumbSize = 256) => `/api/v1/nodes/${id}/versions/${v.id}/thumbnail?size=${size}&v=${v.rev}`,
	restoreVersion: (n: Node, vid: string) => request<Node>('POST', `/nodes/${n.id}/versions/${vid}/restore`, { headers: rev(n) }),

	search: (q: string, f: SearchFilters = noFilters) => request<{ items: Node[]; inside: ContentHit[] }>('GET', `/search?${searchQuery(q, f)}`),
	zipUrl: (ids: string[]) => `/api/v1/zip?${ids.map((id) => `id=${encodeURIComponent(id)}`).join('&')}`,
	/** Everything in one zip: the browser fetches it by itself, with a ticket the page got for it. */
	exportUrl: async () => `/api/v1/me/export?ticket=${(await request<{ ticket: string }>('POST', '/me/export')).ticket}`,
	compress: (parentId: string, name: string, ids: string[], password?: string) =>
		request<Node>('POST', `/nodes/${parentId}/compress`, { body: { name, ids, password } }),
	browse: async (filter: FileFilter) => {
		const q = new URLSearchParams(Object.entries(filter).flatMap(([k, v]) => (v ? [[k, String(v)]] : [])));
		return (await request<{ items: Node[] }>('GET', `/files?${q}`)).items;
	},
	browsePage: async (filter: FileFilter, offset: number, limit = 500) => {
		const q = new URLSearchParams(Object.entries({ ...filter, offset, limit }).flatMap(([k, v]) => (v ? [[k, String(v)]] : [])));
		return request<{ items: Node[]; more?: boolean }>('GET', `/files?${q}`);
	},
	storage: () => request<StorageReport>('GET', '/me/storage'),
	storageSummary: () => request<StorageReport>('GET', '/me/storage?summary=1'), // the kinds and the room alone: quick
	duplicates: (offset = 0, limit = 200) =>
		request<Duplicates>('GET', offset === 0 && limit === 200 ? '/me/duplicates' : `/me/duplicates?offset=${offset}&limit=${limit}`),
	/** How many photos there are to look through for cleaning up (ADR 0068); null from a server without it. */
	cleanPhotos: async () => {
		try {
			return await request<CleanTotals>('GET', '/me/clean-photos');
		} catch (e) {
			if (e instanceof ApiError && e.status === 404) return null;
			throw e;
		}
	},
	similarPhotos: (offset = 0, limit = 100) => request<{ groups: SimilarPhotos[]; total: number; more: boolean }>('GET', `/me/clean-photos?kind=similar&offset=${offset}&limit=${limit}`),
	cleanList: (kind: 'blurred' | 'screenshots', offset = 0, limit = 100) => request<{ items: Node[]; total: number; more: boolean }>('GET', `/me/clean-photos?kind=${kind}&offset=${offset}&limit=${limit}`),
	/** These stay, and are not offered for cleaning up again. */
	keepPhotos: async (ids: string[]) => {
		for (let i = 0; i < ids.length; i += 1000) await request('POST', '/me/clean-photos/keep', { body: { ids: ids.slice(i, i + 1000) } });
	},
	favorites: async () => (await request<{ items: Node[] }>('GET', '/me/favorites')).items,
	setFavorite: (id: string, on: boolean) => request<void>(on ? 'PUT' : 'DELETE', `/nodes/${id}/favorite`),
	searchUsers: async (q: string) => (await request<{ items: { id: string; username: string; display_name: string }[] }>('GET', `/users/search?q=${encodeURIComponent(q)}`)).items,
	activity: async (ops?: string) => (await request<{ items: ActivityEntry[] }>('GET', `/activity${ops ? `?ops=${ops}` : ''}`)).items,
	excluded: async (kind: string) => (await request<{ items: Node[] }>('GET', `/me/excluded/${kind}`)).items,
	setExcluded: async (kind: string, folders: string[]) => (await request<{ items: Node[] }>('PUT', `/me/excluded/${kind}`, { body: { folders } })).items,
	// The same, with the disk each folder is on (folder → the disk's folder), to show them under it.
	exclusions: (kind: string) => request<{ items: Node[]; disks?: Record<string, string> }>('GET', `/me/excluded/${kind}`),
	setExclusions: (kind: string, folders: string[]) => request<{ items: Node[]; disks?: Record<string, string> }>('PUT', `/me/excluded/${kind}`, { body: { folders } }),
	// The folders a kind's list is kept to (2026-12-05): with any, it shows only what is inside them.
	inclusions: (kind: string) => request<{ items: Node[]; disks?: Record<string, string> }>('GET', `/me/included/${kind}`),
	// Folders Photos could be kept to: their photos and videos say when they were taken (2026-12-05).
	/** The folders a kind's list has something from now, where "Only these" begins. */
	shownFolders: (kind: string) => request<{ items: Node[] }>('GET', `/me/included/${kind}/shown`),
	suggestedFolders: (kind: string) => request<{ items: FolderSuggestion[] }>('GET', `/me/included/${kind}/suggested`),
	setInclusions: (kind: string, folders: string[]) => request<{ items: Node[]; disks?: Record<string, string> }>('PUT', `/me/included/${kind}`, { body: { folders } }),
	onThisDay: async (d: Date) =>
		(await request<{ items: { node: Node; taken_at: number }[] }>('GET', `/me/on-this-day?month=${d.getMonth() + 1}&day=${d.getDate()}&year=${d.getFullYear()}`)).items,
	photoPlaces: async () => (await request<{ items: PhotoPlace[] }>('GET', '/me/photo-places')).items,
	listTrash: async () => (await request<{ items: Node[] }>('GET', '/trash')).items,
	/** A part of the trash, with how many it holds (K901). */
	trashPage: (offset: number, limit: number) => request<{ items: Node[]; total?: number }>('GET', `/trash?offset=${offset}&limit=${limit}`),
	/** What a folder in the trash holds (K815). */
	trashChildren: async (id: string) => (await request<{ items: Node[] }>('GET', `/trash/${id}/children`)).items,
	/** What is in the trash by name, inside trashed folders too (K815). */
	trashSearch: async (q: string) => (await request<{ items: Node[] }>('GET', `/trash/search?q=${encodeURIComponent(q)}`)).items,
	trashDays: async () => (await request<{ keep_days: number }>('GET', '/trash')).keep_days,
	restore: (id: string) => request<Node>('POST', `/trash/${id}/restore`),
	/** What Rewind may go back to, and the hours that had changes (K1201). */
	arrivals: async () => (await request<{ arrivals: Arrivals | null }>('GET', '/me/arrivals')).arrivals,
	arrivalsSeen: (to: number) => request<void>('POST', '/me/arrivals/seen', { body: { to } }),
	alarm: async () => (await request<{ alarm: Alarm | null }>('GET', '/me/alarm')).alarm,
	undoAlarm: (to: number, apply: boolean) => request<Rollback>('POST', '/me/alarm/undo', { body: { to, apply } }),
	alarmSeen: (to: number) => request<void>('POST', '/me/alarm/seen', { body: { to } }),
	rewindRange: (folder: string) => request<{ from: number; changes: { at: number; count: number }[] }>('GET', `/me/rewind?folder=${folder}`),
	/** A folder as it was at a date (K1137): what was there, a changed file with the version it had then. */
	folderAt: (id: string, time: number) => request<{ items: RewindItem[]; path: Node[] }>('GET', `/nodes/${id}/at?time=${time}`),
	purge: (id: string) => request<void>('DELETE', `/trash/${id}`),
	deleteVault: (password: string) => request<void>('POST', '/me/vault/delete', { body: { password } }),
	extract: (id: string, into?: string) => request<Node>('POST', `/nodes/${id}/extract`, into ? { body: { parent_id: into } } : {}),
	sha256: (id: string) => request<{ sha256: string; rev: number }>('GET', `/nodes/${id}/sha256`),
	emptyTrash: () => request<{ deleted: number }>('DELETE', '/trash'),
	/** How far the deleting of what was deleted for good is (ADR 0053); items is 0 when nothing is under way. */
	deleting: () => request<{ items: number; files: number; done: number }>('GET', '/trash/deleting'),

	links: async (nodeId: string) => (await request<{ items: ShareLink[] }>('GET', `/nodes/${nodeId}/links`)).items,
	allLinks: async () => (await request<{ items: (ShareLink & { node: Node | null })[] }>('GET', '/links')).items,
	shareWith: (nodeId: string, username: string) => request<ShareLink>('POST', `/nodes/${nodeId}/shares`, { body: { username } }),
	/** What I share with people on this server (K715): my folders with members, and links for one account. */
	sharedByMe: () => request<{ folders: { node: Node; members: Member[] }[]; items: (ShareLink & { node: Node | null })[]; albums?: { album: Album; members: AlbumMember[] }[] }>('GET', '/shared-by-me'),
	albums: async (kind: 'photos' | 'music' = 'photos') => (await request<{ items: Album[] }>('GET', kind === 'music' ? '/albums?kind=music' : '/albums')).items,
	createAlbum: (name: string, items: string[] = [], kind: 'photos' | 'music' = 'photos') => request<Album>('POST', '/albums', { body: { name, items, ...(kind === 'music' && { kind }) } }),
	arrangeAlbum: (id: string, items: string[]) => request<void>('PUT', `/albums/${id}/order`, { body: { items } }), // its songs in this order
	album: (id: string) => request<{ album: Album; members: AlbumMember[] }>('GET', `/albums/${id}`),
	updateAlbum: (id: string, patch: { name?: string; cover_id?: string }) => request<Album>('PATCH', `/albums/${id}`, { body: patch }),
	deleteAlbum: (id: string) => request<void>('DELETE', `/albums/${id}`),
	albumItems: (id: string, offset: number, limit: number) => request<{ items: AlbumItem[]; more?: boolean }>('GET', `/albums/${id}/items?offset=${offset}&limit=${limit}`),
	addToAlbum: (id: string, items: string[]) => request<{ added: number; skipped: number }>('POST', `/albums/${id}/items`, { body: { items } }),
	removeFromAlbum: (id: string, item: string) => request<void>('DELETE', `/albums/${id}/items/${item}`),
	shareAlbum: (id: string, username: string, can_add = true) => request<void>('POST', `/albums/${id}/members`, { body: { username, can_add } }),
	/** Takes a member out; one's own id leaves it. */
	// People found in one's photos (K1711, ADR 0039); available is false where the server cannot find faces.
	people: (hidden = false) => request<{ available: boolean; off?: boolean; scanned: number; total: number; items: Person[] }>('GET', `/people${hidden ? '?hidden=1' : ''}`),
	// The locked folder (ADR 0064): what is in it only while this session has it open.
	lockedState: () => request<LockedState>('GET', '/locked'),
	openLocked: (password: string) => request<LockedState>('POST', '/locked/open', { body: { password } }),
	/** Also as the page goes away, when an ordinary request would be dropped. */
	closeLocked: () => fetch('/api/v1/locked/close', { method: 'POST', keepalive: true, headers: pageHeader() }).then(() => {}, () => {}),
	lockedItems: async (offset: number, limit: number) => {
		const r = await request<{ items: Node[]; total: number }>('GET', `/locked/items?offset=${offset}&limit=${limit}`);
		return { items: r.items, more: offset + r.items.length < r.total };
	},
	lockMany: async (list: Node[]) => {
		const r = await inParts(list, '/locked/items', 'locked', (part) => ({ ids: part.map((n) => n.id) }));
		void forgetPictures(list.filter((n) => r.done.has(n.id)));
		return r;
	},
	unlockMany: (list: Node[]) => inParts(list, '/locked/restore', 'restored', (part) => ({ ids: part.map((n) => n.id) })),
	purgeLocked: (list: Node[]) => inParts(list, '/locked/purge', 'purged', (part) => ({ ids: part.map((n) => n.id) })),
	personPhotos: (id: string, offset: number, limit: number) => request<{ items: Node[]; more?: boolean }>('GET', `/people/${id}/photos?offset=${offset}&limit=${limit}`),
	updatePerson: (id: string, patch: { name?: string; hidden?: boolean }) => request<void>('PATCH', `/people/${id}`, { body: patch }),
	mergePerson: (id: string, into: string) => request<void>('POST', `/people/${id}/merge`, { body: { into } }),
	// Forgets a person; with photos, those go to the trash too (K1727).
	deletePerson: (id: string, photos = false) => request<{ trashed: number }>('DELETE', `/people/${id}${photos ? '?photos=trash' : ''}`),
	removeFromPerson: (id: string, node: string) => request<void>('DELETE', `/people/${id}/photos/${node}`),
	faceUrl: (face: string, size = 256) => `/api/v1/faces/${face}/picture?size=${size}`,
	leaveAlbum: (id: string, member: string) => request<void>('DELETE', `/albums/${id}/members/${member}`),
	sharedWithMe: () => request<{ items: SharedItem[]; folders: SharedFolder[] }>('GET', '/shared-with-me'),
	members: async (id: string) => (await request<{ items: Member[] }>('GET', `/nodes/${id}/members`)).items,
	// canChange false: they may add, not change or delete. For someone already in, it changes that.
	addMember: (id: string, username: string, rights: Rights) => request<void>('POST', `/nodes/${id}/members`, { body: { username, ...rights } }),
	setInPhotos: (id: string, on: boolean) => request<void>('PUT', `/shared/${id}/in-photos`, { body: { on } }),
	setInMyFiles: (id: string, on: boolean) => request<void>('PUT', `/shared/${id}/in-my-files`, { body: { on } }),
	removeMember: (id: string, member: string) => request<void>('DELETE', `/nodes/${id}/members/${member}`),
	folderTrash: async (id: string) => (await request<{ items: Node[] }>('GET', `/nodes/${id}/trash`)).items,
	createLink: (nodeId: string, o: LinkOptions) => request<ShareLink>('POST', `/nodes/${nodeId}/links`, { body: o }),
	/** One link for several items (K813), for viewing and downloading. */
	createItemsLink: (items: string[], o: LinkOptions) => request<ShareLink>('POST', '/links', { body: { ...o, items } }),
	revokeLink: (id: string) => request<void>('DELETE', `/links/${id}`),
	updateLink: (id: string, c: LinkChange) => request<ShareLink>('PATCH', `/links/${id}`, { body: c }),

	contentUrl: (id: string, download = false) => `/api/v1/nodes/${id}/content${download ? '?download=1' : ''}`,
	/** Versioned by revision, so the browser can cache it for good. */
	putThumbnail: (n: Node, picture: Blob) => request<void>('PUT', `/nodes/${n.id}/thumbnail?rev=${n.rev}`, { body: picture }),
	thumbnailUrl: (n: Node, size: ThumbSize = 256) => `/api/v1/nodes/${n.id}/thumbnail?size=${size}&v=${n.rev}`,
	archive: (id: string, signal?: AbortSignal) => request<ArchiveListing>('GET', `/nodes/${id}/archive`, { signal }),
	archiveEntryUrl: (id: string, path: string) => `/api/v1/nodes/${id}/archive/entry?path=${encodeURIComponent(path)}`,

	/** The start of a text file, as plain text. Throws ApiError code "not_text" for binary files. */
	async text(id: string, signal?: AbortSignal): Promise<TextPreview> {
		let res: Response;
		try {
			res = await pageFetch(`/api/v1/nodes/${id}/text`, { signal });
		} catch (e) {
			if (e instanceof DOMException && e.name === 'AbortError') throw e;
			throw unreached();
		}
		if (!res.ok) {
			const err = await res.json().catch(() => null);
			throw new ApiError(res.status, err?.error?.code ?? 'http_error', t(err?.error?.message ?? res.statusText));
		}
		return said(res, () => readTextPreview(res));
	}
};

export type PreviewKind = 'image' | 'video' | 'audio' | 'pdf' | 'archive' | 'office' | 'model' | 'blend' | 'text';

/** How the viewer shows a file. Anything else is tried as text and otherwise offered for download. */
export function previewKind(n: Node): PreviewKind {
	const m = n.mime ?? '';
	if (/^image\/(jpeg|png|gif|webp|avif|bmp)$/.test(m) || isPhonePhoto(n)) return 'image';
	if (m.startsWith('video/')) return 'video';
	if (m.startsWith('audio/') || /\.(mp3|flac|wav|ogg|oga|m4a|aac|opus)$/i.test(n.name)) return 'audio';
	if (m === 'application/pdf') return 'pdf';
	if (/\.(zip|tar|tar\.gz|tgz|7z|rar)$/i.test(n.name)) return 'archive';
	if (/\.(docx|xlsx|xlsm|xls|ods|pptx)$/i.test(n.name)) return 'office'; // read in the browser (K1743)
	if (modelKind(n.name)) return 'model'; // drawn in the browser (ADR 0111)
	if (isBlend(n.name)) return 'blend';
	return 'text';
}

export type LinkChange = { expires_at?: number | null; max_downloads?: number | null; max_upload_bytes?: number | null; upload_types?: string[] | null; password?: string; name?: string; allow_download?: boolean; allow_upload?: boolean };

export type StorageReport = {
	categories: { category: string; files: number; bytes: number }[];
	largest_files: Node[];
	largest_folders: { node: Node; bytes: number }[];
	trash_bytes: number;
	locked_bytes?: number;
	free_bytes?: number; // of the disk the files are on, or what is left of a quota
	total_bytes?: number;
	quota?: boolean; // total_bytes is the person's quota, not a disk
	limited_by_disk?: boolean; // the disk has less room left than the rest of the quota
};

export type CleanTotal = { count: number; bytes: number };
export type CleanTotals = { similar: CleanTotal; blurred: CleanTotal; screenshots: CleanTotal; waiting: number };
/** Photos nearly the same, as they were taken, which is best to keep, and those the person said stay. */
export type SimilarPhotos = { best: string; items: Node[]; kept: string[] };
export type DuplicateGroup = { size: number; wasted_bytes: number; copies: { node: Node; folder: string }[] };
export type Duplicates = { groups: DuplicateGroup[]; total_groups: number; wasted_bytes: number };
export type DuplicateCleanJob = {
	state: 'running' | 'done' | 'stopped' | 'failed';
	total_groups: number;
	done_groups: number;
	trashed: number;
	freed_bytes: number;
	skipped_groups: number;
	refused_count: number;
	refused: Refused[];
	error?: string;
	started_at: number;
	finished_at?: number;
};

export type ActivityEntry = { seq: number; op: 'create' | 'update' | 'move' | 'trash' | 'restore' | 'purge'; at: number; node?: Node };

/** An iPhone's own kind of photo: only Safari opens one. Its picture on the server is from the phone that sent it (ADR 0088). */
export function isPhonePhoto(n: Node): boolean {
	return n.kind === 'file' && (/^image\/hei[cf]$/.test(n.mime ?? '') || /\.hei[cf]$/i.test(n.name));
}

/** Whether the server can make a thumbnail (matches the decoders it has), or the phone gave it one. */
export function hasThumbnail(n: Node): boolean {
	return n.kind === 'file' && (/^image\/(jpeg|png|gif|webp|bmp)$/.test(n.mime ?? '') || isPhonePhoto(n));
}

/** Whether the browser can show this file itself (matches the server's inline rules). */
export function opensInBrowser(n: Node): boolean {
	const m = n.mime ?? '';
	return (
		/^image\/(jpeg|png|gif|webp|avif|bmp)$/.test(m) ||
		m.startsWith('video/') ||
		m.startsWith('audio/') ||
		m === 'application/pdf' ||
		m.startsWith('text/plain')
	);
}

/** Full URL of a share link's public page. */
export function linkUrl(l: ShareLink): string {
	return l.url.startsWith('/') ? location.origin + l.url : l.url; // in full when the server has a public address
}

// --- Where file content comes from -------------------------------------------
// The viewer and the file list work the same for the owner and for someone
// with a share link; only the URLs differ.

export type TextPreview = { text: string; truncated: boolean; bom?: boolean; canEdit?: boolean };

async function readTextPreview(res: Response): Promise<TextPreview> {
	// The server already removed the BOM. Keep any following U+FEFF as text.
	return {
		text: new TextDecoder('utf-8', { ignoreBOM: true }).decode(await res.arrayBuffer()),
		truncated: res.headers.get('Kept-Truncated') === 'true',
		bom: res.headers.get('Kept-UTF8-BOM') === 'true',
		canEdit: res.headers.get('Kept-Can-Edit') === 'true'
	};
}

export type LockedState = { open: boolean; has_key: boolean; idle_seconds: number };

export type FileSource = {
	contentUrl(id: string, download?: boolean): string;
	thumbnailUrl(n: Node, size?: ThumbSize): string;
	photoDetails?(id: string, signal: AbortSignal): Promise<PhotoDetails>;
	text(id: string, signal?: AbortSignal): Promise<TextPreview>;
	archive(id: string, signal?: AbortSignal): Promise<ArchiveListing>;
	archiveEntryUrl(id: string, path: string): string;
	/** Readies a file whose address only exists once it is unpacked: the vault's. */
	prepare?(id: string, signal: AbortSignal): Promise<void>;
	/** How far prepare is, from 0 to 100, or null. */
	percent?(): number | null;
	/** The file's bytes, for what cannot fetch its address. */
	bytes?(id: string): Promise<ArrayBuffer>;
	/** A small picture, made on request. Takes the place of thumbnailUrl. */
	thumbnail?(n: Node): Promise<string | null>;
	/** Finds the files that a 3D model names, where one may look among those beside it. */
	beside?(n: Node): FindBeside | undefined;
	/** Downloads the file, where contentUrl cannot. */
	save?(n: Node): Promise<void>;
};

export const ownerSource: FileSource = {
	contentUrl: api.contentUrl,
	thumbnailUrl: api.thumbnailUrl,
	photoDetails: (id, signal) => request<PhotoDetails>('GET', `/nodes/${id}/details`, { signal }),
	text: (id, signal) => api.text(id, signal),
	archive: api.archive,
	archiveEntryUrl: api.archiveEntryUrl,
	beside: (n) => (n.parent_id ? lookBeside(n.parent_id, api.children, (id) => wholeFile(api.contentUrl(id))) : undefined)
};

/** A file's bytes, from its address. */
export async function wholeFile(url: string): Promise<ArrayBuffer> {
	const res = await fetch(url, { credentials: 'same-origin' });
	if (!res.ok) throw new Error(res.statusText);
	return res.arrayBuffer();
}

/** What is in the locked folder, through its own routes (ADR 0064): nothing else gives it out. */
export const lockedSource: FileSource = {
	contentUrl: (id, download = false) => `/api/v1/locked/items/${id}/content${download ? '?download=1' : ''}`,
	thumbnailUrl: (n, size = 256) => `/api/v1/locked/items/${n.id}/thumbnail?size=${size}`,
	photoDetails: (id, signal) => request<PhotoDetails>('GET', `/locked/items/${id}/details`, { signal }),
	text: () => Promise.reject(new ApiError(415, 'not_text', 'not shown here')),
	archive: () => Promise.reject(new ApiError(415, 'not_archive', 'not shown here')),
	archiveEntryUrl: () => ''
};

/** Where a song's file and picture come from: the album it was opened in, as it may be someone else's (ADR 0094). */
export const songSource = (n: Node): FileSource => (n.album ? albumSource(n.album) : ownerSource);

/** An album's photos, through its own routes (ADR 0034): someone else's is never reached as a node. */
export function albumSource(album: string): FileSource {
	const at = (id: string) => `/api/v1/albums/${album}/items/${id}`;
	return {
		contentUrl: (id, download = false) => `${at(id)}/content${download ? '?download=1' : ''}`,
		thumbnailUrl: (n, size = 256) => `${at(n.id)}/thumbnail?size=${size}&v=${n.rev}`,
		photoDetails: (id, signal) => request<PhotoDetails>('GET', `/albums/${album}/items/${id}/details`, { signal }),
		text: () => Promise.reject(new ApiError(404, 'not_found', 'not in an album')),
		archive: () => Promise.reject(new ApiError(404, 'not_found', 'not in an album')),
		archiveEntryUrl: () => ''
	};
}

// --- Share links, as seen by whoever opens one -------------------------------

export type PublicNode = { id: string; name: string; kind: 'file' | 'dir'; size: number; mime: string | null; rev: number; mtime: number };

export type PublicLinkInfo = {
	root: PublicNode;
	allow_download: boolean;
	allow_upload: boolean;
	expires_at: number | null;
	downloads_left: number | null;
	items?: number; // a link for several (K813): how many; its root has no name of its own
	upload_types: string[] | null; // the kinds of files it takes (ADR 0112); null for every kind
};

/** Gives a public node the shape the shared components expect. */
export function fromPublic(p: PublicNode): Node {
	return { ...p, parent_id: null, content_hash: null, created_at: p.mtime, trashed_at: null };
}

async function publicRequest<T>(path: string, init: RequestInit = {}): Promise<T> {
	let res: Response;
	try {
		res = await pageFetch(path, { ...init, headers: { Accept: 'application/json', ...init.headers } }); // saving into one's own files needs the account
	} catch (e) {
		if (e instanceof DOMException && e.name === 'AbortError') throw e;
		throw unreached();
	}
	if (!res.ok) {
		const err = await res.json().catch(() => null);
		throw new ApiError(res.status, err?.error?.code ?? 'http_error', t(err?.error?.message ?? res.statusText));
	}
	if (res.status === 204) return undefined as T;
	return said<T>(res, () => res.json());
}

export function publicApi(token: string) {
	const base = `/api/v1/public/${encodeURIComponent(token)}`;
	const source: FileSource = {
		contentUrl: (id, download = false) => `${base}/nodes/${id}/content${download ? '?download=1' : ''}`,
		thumbnailUrl: (n, size = 256) => `${base}/nodes/${n.id}/thumbnail?size=${size}&v=${n.rev}`,
		async text(id, signal) {
			const res = await fetch(`${base}/nodes/${id}/text`, { credentials: 'same-origin', signal }).catch((e) => {
				throw e instanceof DOMException && e.name === 'AbortError' ? e : unreached();
			});
			if (!res.ok) {
				const err = await res.json().catch(() => null);
				throw new ApiError(res.status, err?.error?.code ?? 'http_error', t(err?.error?.message ?? res.statusText));
			}
			return said(res, () => readTextPreview(res));
		},
		archive: (id, signal) => publicRequest<ArchiveListing>(`${base}/nodes/${id}/archive`, { signal }),
		archiveEntryUrl: (id, path) => `${base}/nodes/${id}/archive/entry?path=${encodeURIComponent(path)}`
	};
	return {
		source,
		uploadsEndpoint: `${base}/uploads`,
		info: () => publicRequest<PublicLinkInfo>(base),
		unlock: (password: string) =>
			publicRequest<void>(`${base}/unlock`, { method: 'POST', body: JSON.stringify({ password }), headers: { 'Content-Type': 'application/json' } }),
		children: async (id: string) => (await publicRequest<{ items: PublicNode[] }>(`${base}/nodes/${id}/children`)).items.map(fromPublic),
		/** A part of a folder, with how many it holds (K901). */
		childrenPage: async (id: string, offset: number, limit: number) => {
			const got = await publicRequest<{ items: PublicNode[]; total?: number }>(`${base}/nodes/${id}/children?offset=${offset}&limit=${limit}`);
			return { items: got.items.map(fromPublic), total: got.total };
		},
		path: async (id: string) => (await publicRequest<{ items: PublicNode[] }>(`${base}/nodes/${id}/path`)).items.map(fromPublic),
		// All the link shows, or the items chosen, as one zip (K729).
		zipUrl: (ids: string[] = []) => `${base}/zip${ids.length ? `?${ids.map((id) => `id=${encodeURIComponent(id)}`).join('&')}` : ''}`,
		// Into the signed-in person's own My files (K729).
		save: async (ids: string[] = []) =>
			(await publicRequest<{ items: Node[] }>(`${base}/save`, { method: 'POST', body: JSON.stringify({ ids }), headers: { 'Content-Type': 'application/json' } })).items
	};
}
