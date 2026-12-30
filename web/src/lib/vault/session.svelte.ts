import { sha256 } from '@noble/hashes/sha2.js';
import { ApiError, api, hasThumbnail, previewKind, type FileSource, type Node, type Refused } from '#lib/api.ts';
import { t } from '#lib/i18n/index.svelte.ts';
import { pageFetch } from '#lib/page-key.ts';
import { session } from '#lib/session.svelte.ts';
import { FOLDER_TYPE, isImplied, pathOf, withFolders } from './folders.ts';
import { makeFragment } from './link.ts';
import { uploads as myUploads } from '#lib/uploads.svelte.ts';
import { lookBeside } from '#lib/model-files.ts';
import { isPdf, isSmallModel, limited, modelFrame, pdfPage, videoFrame } from '#lib/thumbnails.ts';
import {
	CHUNK,
	DROPPED,
	HEADER_BYTES,
	openDropped,
	openPhones,
	phoneIds,
	sealPhones,
	type Phone,
	changePassword,
	createVault,
	newRecovery,
	equalBytes,
	fromBase64,
	headerIsSafe,
	openFile,
	openMeta,
	rawFileKey,
	resumeSeal,
	openHashes,
	sealFile,
	sealHashes,
	sealMeta,
	sealedBytes,
	sealedChunks,
	paddedSize,
	plainIn,
	sealedSize,
	toBase64,
	unlockWithPassword,
	unlockWithRecovery,
	unwrapWithPasskey,
	vaultKeys,
	wrapForPasskey,
	type Header,
	type Keys,
	type Meta,
	type Sealer
} from './crypto.ts';

// The open vault: everything here lives in this tab's memory only.

const FOLDER = 'KeptBox Vault';
const IDLE_MS = 15 * 60_000;
const BATCH_CHUNKS = 8; // chunks sent per request, and fetched per download request
const MAX_RETRIES = 8;
const STORE_KEY = 'kept-vault-uploads';
const MAX_META = 8 << 10; // the server's (drive.MaxVaultMeta)
const LIST_EVERY = 5000; // while many files go in the list is read this often, not after each

const TEXT_BYTES = 1 << 20; // as much of a text file as is shown
const PICTURE_EDGE = 512;
// A thumbnail means fetching and decrypting the whole file: not for the largest ones.
const THUMBNAIL_BYTES = { image: 32 << 20, pdf: 32 << 20, video: 64 << 20 };

// The apps do not always store a type, and what is shown depends on it.
const typeByExtension: Record<string, string> = {
	jpg: 'image/jpeg', jpeg: 'image/jpeg', png: 'image/png', gif: 'image/gif', webp: 'image/webp', avif: 'image/avif', bmp: 'image/bmp',
	mp4: 'video/mp4', m4v: 'video/mp4', webm: 'video/webm', mov: 'video/quicktime',
	mp3: 'audio/mpeg', m4a: 'audio/mp4', aac: 'audio/aac', ogg: 'audio/ogg', oga: 'audio/ogg', opus: 'audio/ogg', flac: 'audio/flac', wav: 'audio/wav',
	pdf: 'application/pdf'
};

export type VaultFile = Meta & { id: string; rev: number; sealed_size: number };
export type Progress = { name: string; done: number; total: number };
export type VaultUpload = { id: number; node?: string; folder?: string; file: File; sent: number; total: number; speed?: number; status: 'queued' | 'uploading' | 'retrying' | 'error'; error?: string };

// What is needed to go on with an upload after the page was closed. Kept in
// this browser. It names no file: meta is sealed, and the header holds the file's
// key wrapped by the vault key, so without the vault all of this is useless.
type Pending = {
	url: string;
	folder: string;
	name: string; // the random name on the server
	header: string;
	meta: string;
	check?: { first: number; last: number; sealed: string }; // the chunks being sent, kept by builds before review F3
	hashes?: string; // the SHA-256 of every chunk encrypted so far, sealed (review F3)
	node?: string; // the file is complete; only its meta is not stored yet
	began?: number; // the vault it was sealed for
};

/** So many headers gone by are remembered (note). */
const MOST_SEEN = 5000;

class Permanent extends Error {}
/** The file is not what was encrypted before under this upload's key: start over with a new one. */
class Changed extends Error {}

type Job = { p: Pending; sealer: Sealer; hashes: Map<number, Uint8Array> };

export { FOLDER_TYPE, pathOf };
export const isFolder = (f: VaultFile) => f.type === FOLDER_TYPE;
/** A small sealed picture of a file, named after its file_id: a grid need not open every picture whole. */
export const THUMB_TYPE = 'application/x-keptbox-thumbnail';

// evalByCredential wants its keys in base64url.
const toUrl = (b64: string) => b64.replaceAll('+', '-').replaceAll('/', '_').replace(/=+$/, '');

const different = () => t('The copy did not come back the same. Nothing was moved.');

/** A file of the account as the server has it now; it must have the size it should. */
async function fetched(id: string, size: number): Promise<Blob> {
	const res = await fetch(api.contentUrl(id, true));
	if (!res.ok) throw new Error(t('Something went wrong'));
	const blob = await res.blob();
	if (blob.size !== size) throw new Error(different());
	return blob;
}

async function sameBytes(a: Blob, b: Blob): Promise<boolean> {
	if (a.size !== b.size) return false;
	for (let at = 0; at < a.size; at += CHUNK) {
		const [x, y] = await Promise.all([a, b].map(async (blob) => new Uint8Array(await blob.slice(at, at + CHUNK).arrayBuffer())));
		if (!equalBytes(x, y)) return false;
	}
	return true;
}

/** A vault file in the form the file list and the viewer take. */
export function nodeOf(f: VaultFile): Node {
	const extension = f.name.split('.').pop()?.toLowerCase() ?? '';
	return {
		id: f.id,
		parent_id: null,
		name: f.name,
		kind: f.type === FOLDER_TYPE ? 'dir' : 'file',
		size: f.size,
		content_hash: null,
		mime: f.type || typeByExtension[extension] || null,
		rev: f.rev,
		mtime: f.mtime,
		created_at: f.mtime,
		trashed_at: null
	};
}

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));
const backoff = (failures: number) => Math.min(30_000, 1000 * 2 ** (failures - 1));

const b64 = (s: string) => toBase64(new TextEncoder().encode(s));

class Vault {
	// app-only: the owner chose that the vault opens only in the app; the server gives a browser no header.
	status = $state<'loading' | 'none' | 'locked' | 'open' | 'app-only'>('loading');
	files = $state<VaultFile[]>([]);
	listed = $state(false); // the list has come since it was opened: until then none is not nothing
	unlisted = $state(''); // why it did not come
	unreadable = $state(0); // items whose name cannot be opened
	phones = $state<Phone[]>([]); // those that may drop here while it is locked
	progress = $state<Progress | null>(null);
	uploads = $state<VaultUpload[]>([]);
	unfinished = $state(0); // uploads cut off earlier, waiting for their files
	moving = $state<{ index: number; total: number; name: string } | null>(null);

	private thumbs = new Map<string, VaultFile>(); // by the file_id of what they show
	private nextUpload = 1;
	private waiting = new Map<number, { resolve: (node: string) => void; reject: (e: Error) => void }>();
	private pumping = false;
	private cancels = new Map<number, AbortController>();
	private header = $state.raw<Header | null>(null);
	private revision = 0;
	private began: number | undefined; // which vault this is, from a server that says so: one begun after it was deleted has another number
	/** The server's header is older than one this browser saw, or another at the same revision (review F10). */
	older = $state.raw<{ seen: number; now: number } | null>(null);
	private offered: { text: string; revision: number } | null = null; // the header as the server gave it last: the text that is hashed
	private taken: string | null = null; // the one gone by here
	private vaultKey: Uint8Array<ArrayBuffer> | null = null;
	private keys: Keys | null = null;
	private idle: ReturnType<typeof setTimeout> | undefined;
	// What has been decrypted for showing lives in this tab only and goes when the
	// vault locks: one open file, and small pictures. Nothing of it reaches the server.
	private shown: { id: string; url: string; blob: Blob } | null = null;
	private pictures = new Map<string, Promise<string | null>>();
	private pictureQueue: Promise<unknown> = Promise.resolve();
	private opened = 0; // changes when the vault locks

	private seenKey() {
		return `kb-vault-seen-${session.me?.user.id}`;
	}

	/** Remembers the newest header seen here, and says when the server offers an older one (review F10). */
	private async note(stored: string, revision: number) {
		this.offered = { text: stored, revision };
		const hash = toBase64(new Uint8Array(await crypto.subtle.digest('SHA-256', new TextEncoder().encode(stored))));
		// What was seen before the newest is kept too: the revision is the server's word, and one that hands out
		// an old header could put a higher number on it. No header is ever written twice with another between.
		let before: { revision: number; hash: string; past?: string[] } | null = null;
		try {
			before = JSON.parse(localStorage.getItem(this.seenKey()) ?? 'null');
		} catch {}
		const past = before?.past ?? [];
		if (before && hash !== before.hash && (revision <= before.revision || past.includes(hash))) {
			this.older = { seen: before.revision, now: revision };
			return;
		}
		if (before && revision < before.revision) {
			this.older = { seen: before.revision, now: revision };
			return;
		}
		this.older = null;
		if (!before || revision > before.revision) {
			try {
				localStorage.setItem(this.seenKey(), JSON.stringify({ revision, hash, past: before && before.hash !== hash ? [...past, before.hash].slice(-MOST_SEEN) : past }));
			} catch {}
		}
	}

	/** Takes the header as it is now, once the person said why it is older (a vault started over elsewhere). */
	async acceptOlder() {
		this.forgetSeen();
		if (!this.offered) return;
		const { text, revision } = this.offered;
		await this.note(text, revision);
		this.take(text, revision);
	}

	private take(text: string, revision: number) {
		this.taken = text;
		this.header = JSON.parse(text);
		this.revision = revision;
	}

	/** Starting over here: what was seen of the old vault means nothing now. */
	forgetSeen() {
		try {
			localStorage.removeItem(this.seenKey());
		} catch {}
		this.older = null;
	}

	async load() {
		if (this.keys) return;
		const v = await api.vault();
		const header: Header | null = v.header ? JSON.parse(v.header) : null;
		if (header && !headerIsSafe(header)) throw new Error(t('This vault looks changed on the server and is not safe to open.'));
		if (header) await this.note(v.header!, v.revision);
		this.taken = v.header ?? null;
		this.began = v.began;
		this.doubt = null;
		this.header = header;
		this.revision = v.revision;
		this.status = v.app_only ? 'app-only' : this.header ? 'locked' : 'none';
	}

	private async enter(vaultKey: Uint8Array<ArrayBuffer>) {
		this.vaultKey = vaultKey;
		this.keys = await vaultKeys(vaultKey);
		this.anew = false;
		this.listed = false;
		this.status = 'open';
		this.touch();
		await this.look();
	}

	/** The first list of a vault that was opened. When it does not come the vault is open all the same, and the page says why. */
	look(): Promise<void> {
		if (this.looking) return this.looking;
		const mine: Promise<void> = (async () => {
			this.unlisted = '';
			try {
				await this.finishPending();
				await this.refresh();
			} catch (e) {
				this.unlisted = e instanceof Error ? e.message : String(e);
			}
		})().finally(() => {
			if (this.looking === mine) this.looking = null;
		});
		return (this.looking = mine);
	}
	private looking: Promise<void> | null = null;

	/** Resets the timer that locks the vault after a while without use. */
	touch() {
		clearTimeout(this.idle);
		if (this.keys) this.idle = setTimeout(() => (this.busy ? this.touch() : this.lock()), IDLE_MS);
	}

	private leaving = new Set<string>(); // being deleted: a list asked for before that is over still has them
	private removing = $state(0);

	/** Whether uploads, or what is being deleted, are under way: the vault stays open for them. */
	get busy() {
		return this.moving !== null || this.removing > 0 || this.uploads.some((u) => u.status !== 'error');
	}

	lock() {
		clearTimeout(this.idle);
		this.vaultKey?.fill(0);
		this.vaultKey = null;
		this.keys = null;
		this.files = [];
		this.landed.clear();
		this.looking = null; // opened again, it is read anew
		this.progress = null;
		this.listed = false;
		this.unlisted = '';
		this.late = '';
		this.phones = [];
		this.status = this.status === 'app-only' ? 'app-only' : this.header ? 'locked' : 'none';
		this.opened++;
		this.changed.clear();
		this.forgetShown();
		for (const picture of this.pictures.values()) picture.then((url) => url && URL.revokeObjectURL(url));
		this.pictures.clear();
	}

	/** Forgets everything of this vault in this tab: its keys, what it decrypted, its uploads and what was
	 * read of it, as if the page had just been opened (K1779). The next one to sign in starts from the server. */
	reset() {
		for (const c of this.cancels.values()) c.abort();
		this.cancels.clear();
		for (const w of this.waiting.values()) w.reject(new Error(t('Signed out')));
		this.waiting.clear();
		this.lock();
		this.header = null;
		this.offered = null;
		this.taken = null;
		this.doubt = this.made = null;
		this.revision = 0;
		this.older = null;
		this.uploads = [];
		this.unfinished = 0;
		this.moving = null;
		this.progress = null;
		this.anew = false;
		this.unreadable = 0;
		this.thumbs.clear();
		this.status = 'loading';
	}

	private forgetShown() {
		if (this.shown) URL.revokeObjectURL(this.shown.url);
		this.shown = null;
	}

	/** Makes a new vault and returns the recovery key, to be shown once. */
	async create(password: string): Promise<string> {
		this.keying++;
		try {
			// Sent again as it was when no answer came: the server may have it by now, with this very recovery key.
			const v = (this.made = this.made?.password === password ? this.made : { password, ...(await createVault(password)) });
			this.forgetSeen(); // a new vault: nothing seen of it yet
			this.notShown(v.header);
			await this.store(JSON.stringify(v.header), true);
			this.made = null;
			await this.enter(v.vaultKey);
			return v.recovery;
		} finally {
			this.keying--;
		}
	}
	private made: ({ password: string } & Awaited<ReturnType<typeof createVault>>) | null = null;

	async unlock(password: string) {
		await this.enter(await unlockWithPassword(this.header!, password));
	}

	/** Opens the vault with the recovery key and sets a new password. */
	async recover(recovery: string, password: string) {
		await this.settle();
		const vaultKey = await unlockWithRecovery(this.header!, recovery);
		await this.saveHeader(await changePassword(this.header!, vaultKey, password));
		await this.retireOldPassword();
		await this.enter(vaultKey);
	}

	get hasPasskey() {
		return this.status !== 'loading' && !!this.header?.by_passkeys?.length;
	}

	/** Asks a passkey for its PRF output for salt. It needs the person: a finger, a face or a PIN. */
	private async prfOf(wraps: { id: string; salt: string }[]): Promise<{ id: string; prf: Uint8Array<ArrayBuffer> }> {
		const eval_ = Object.fromEntries(wraps.map((w) => [toUrl(w.id), { first: fromBase64(w.salt) }]));
		const got = (await navigator.credentials.get({
			publicKey: {
				challenge: crypto.getRandomValues(new Uint8Array(32)),
				allowCredentials: wraps.map((w) => ({ type: 'public-key' as const, id: fromBase64(w.id) })),
				userVerification: 'required',
				extensions: { prf: { evalByCredential: eval_ } }
			}
		})) as PublicKeyCredential | null;
		const first = got?.getClientExtensionResults().prf?.results?.first;
		if (!got || !first) throw new Error(t('This passkey cannot open a vault.'));
		return { id: toBase64(new Uint8Array(got.rawId)), prf: new Uint8Array(first as ArrayBuffer) };
	}

	/** What goes after the # of a link to this file: its own key, and its name. */
	async linkFragment(f: VaultFile): Promise<string> {
		const { fileId, raw } = await rawFileKey(this.keys!, await this.range(f, 0, HEADER_BYTES), f.file_key);
		if (toBase64(fileId) !== f.file_id) throw new Error('this file does not match its name');
		return makeFragment({ key: raw, name: f.name, type: f.type, size: f.size });
	}

	/** Lets a passkey open this vault too. The password and the recovery key stay as they are. */
	async addPasskey() {
		const made = (await navigator.credentials.create({
			publicKey: {
				rp: { name: 'KeptBox vault' },
				user: { id: crypto.getRandomValues(new Uint8Array(16)), name: session.me!.user.username, displayName: session.me!.user.username },
				challenge: crypto.getRandomValues(new Uint8Array(32)),
				pubKeyCredParams: [
					{ type: 'public-key', alg: -7 },
					{ type: 'public-key', alg: -257 }
				],
				authenticatorSelection: { userVerification: 'required', residentKey: 'preferred' },
				extensions: { prf: {} }
			}
		})) as PublicKeyCredential | null;
		if (!made?.getClientExtensionResults().prf?.enabled) throw new Error(t('This passkey cannot open a vault.'));
		const id = toBase64(new Uint8Array(made.rawId));
		const salt = toBase64(crypto.getRandomValues(new Uint8Array(32)));
		const { prf } = await this.prfOf([{ id, salt }]);
		const wrap = { id, salt, sealed: await wrapForPasskey(prf, this.vaultKey!) };
		await this.settle();
		await this.saveHeader({ ...this.header!, by_passkeys: [...(this.header!.by_passkeys ?? []), wrap] });
	}

	async unlockWithPasskey() {
		const wraps = this.header?.by_passkeys ?? [];
		const { id, prf } = await this.prfOf(wraps);
		const wrap = wraps.find((w) => w.id === id);
		if (!wrap) throw new Error(t('This passkey cannot open a vault.'));
		await this.enter(await unwrapWithPasskey(prf, wrap.sealed));
	}

	async removePasskeys() {
		await this.settle();
		const { by_passkeys: _gone, ...header } = this.header!;
		await this.saveHeader(header);
	}

	async changePassword(password: string) {
		await this.settle();
		await this.saveHeader(await changePassword(this.header!, this.vaultKey!, password));
		await this.retireOldPassword();
	}

	/** A new recovery key, shown once by the caller; the old one stops opening the vault (review F2). */
	async newRecoveryKey(): Promise<string> {
		this.keying++;
		try {
			await this.settle();
			const { header, recovery } = await newRecovery(this.header!, this.vaultKey!);
			this.notShown(header);
			await this.saveHeader(header);
			await this.retireOldPassword(); // the safety copy would still open with the old key
			return recovery;
		} finally {
			this.keying--;
		}
	}

	/** A recovery key is in force from the moment the server has it, and the person may never have seen it: the answer was lost and the
	 * line stayed away, or the tab was closed. So its seal is remembered here before it is sent, until it is on the screen
	 * (recoveryShown). When the open vault turns out to have such a key, another is made in its place, to be shown: this. */
	late = $state('');
	private keying = 0; // one is being made, and whoever asked for it shows it

	private unshownKey() {
		return `kb-vault-unshown-${session.me?.user.id}`;
	}
	private unshown(): string[] {
		try {
			return JSON.parse(localStorage.getItem(this.unshownKey()) ?? '[]');
		} catch {
			return [];
		}
	}
	private notShown(header: Header) {
		try {
			localStorage.setItem(this.unshownKey(), JSON.stringify([...this.unshown().filter((s) => s !== header.by_recovery), header.by_recovery].slice(-20)));
		} catch {}
	}
	recoveryShown() {
		this.late = '';
		try {
			localStorage.removeItem(this.unshownKey());
		} catch {}
	}
	private async showLate() {
		if (this.keying || this.late || this.older || !this.unshown().length) return;
		try {
			await this.settle();
			if (this.keying || !this.keys || !this.unshown().includes(this.header!.by_recovery)) return;
			this.late = await this.newRecoveryKey();
		} catch {
			// The line again: the next list does it.
		}
	}

	/**
	 * The server keeps the header before the last as a safety copy, which would still open with the
	 * old password. Written once more, that copy is the new one too (review F2). Copies of the server's
	 * data made before stay: a password change does not reach them. The change itself is made by then: a
	 * line that breaks here is no failure of it, and the next list does this.
	 */
	private async retireOldPassword() {
		try {
			await this.saveHeader(this.header!);
		} catch (e) {
			this.retire = !(e instanceof ApiError && e.code === 'stale'); // written meanwhile by another device: the copy is this one
		}
	}
	private retire = false; // that copy is still to be written over: whatever is stored next does it

	private saveHeader(header: Header) {
		return this.store(JSON.stringify(header));
	}

	private doubt: string | null = null; // a header that was sent, and no answer came: the server may have it
	private writing: Promise<unknown> = Promise.resolve(); // one after the other: each names the revision it follows

	/** Has the server keep a header, the first one of a new vault or the next. */
	private store(text: string, first = false): Promise<void> {
		const who = this.seenKey();
		const job = this.writing.then(async () => {
			const retire = this.retire;
			this.retire = false;
			try {
				const stored = await this.put(text, first ? 0 : this.revision);
				if (this.seenKey() !== who) throw new Error(t('Signed out'));
				this.doubt = null;
				this.take(text, stored);
				await this.note(text, stored);
			} catch (e) {
				this.retire = retire;
				throw e;
			}
		});
		this.writing = job.catch(() => {});
		return job;
	}

	/** When no answer comes the server is asked what it has: what is in force there counts. The person would be told that nothing
	 * was changed otherwise, and a recovery key would open the vault that nobody was ever shown. */
	private async put(text: string, revision: number): Promise<number> {
		try {
			const now = await api.setVault(text, revision);
			if (revision === 0) this.began = now.began;
			return now.revision;
		} catch (e) {
			const there = e instanceof ApiError && (e.status === 0 || e.status >= 500 || e.code === 'stale') ? await this.arrived(text, revision) : null;
			if (there === null) throw e;
			return there;
		}
	}

	/** The revision this header has on the server, sent to follow another; null when it did not arrive, or the server cannot be asked:
	 * then settle() looks again. */
	private async arrived(text: string, after: number): Promise<number | null> {
		for (const wait of [0, 1000, 3000]) {
			if (wait) await sleep(wait);
			const now = await api.vault().catch(() => null);
			if (!now) continue;
			if (this.isAnother(now)) throw this.startedOver();
			if (now.header !== text || now.revision <= after) return null;
			if (after === 0) this.began = now.began;
			return now.revision;
		}
		this.doubt = text;
		return null;
	}

	/** Before a change: a header sent without an answer that did arrive is the one to change, or this would undo it. */
	private async settle() {
		if (this.doubt === null) return;
		const now = await api.vault();
		if (this.isAnother(now)) throw this.startedOver();
		if (now.header === this.doubt) {
			this.take(now.header, now.revision);
			await this.note(now.header, now.revision);
		}
		this.doubt = null;
	}

	/** Whether what the server has is another vault than the open one: this one was deleted on another device, and maybe a new one begun. */
	private isAnother(now: { header: string | null; began?: number; app_only?: boolean }) {
		return !!this.keys && this.began !== undefined && !now.app_only && now.began !== this.began;
	}

	/** Then these keys open nothing any more. Closed at once, and the page asks for the password of the one that is there. */
	private startedOver() {
		this.lock();
		this.forgetSeen();
		this.load().catch(() => {});
		this.anew = true;
		return new Permanent(t('The vault was started over on another device. Open it again.'));
	}
	/** Closed for that: the page says so until it is opened. */
	anew = $state(false);

	/** Gives a file its sealed name, in the vault it was sealed for. */
	private async name(id: string, meta: string, began = this.began) {
		try {
			await api.setVaultItem(id, meta, began);
		} catch (e) {
			throw e instanceof ApiError && e.code === 'other_vault' && this.keys && began === this.began ? this.startedOver() : e;
		}
	}

	/** The same for what was just sent. Sealed for a vault that is gone it is nothing to anybody, and would only take room. */
	private async nameSent(p: Pending, node: string) {
		try {
			await this.name(node, p.meta, p.began);
		} catch (e) {
			if (e instanceof Permanent || (e instanceof ApiError && e.code === 'other_vault')) {
				this.dropPending(p);
				const n = await api.node(node).catch(() => null);
				if (n) await api.trash(n).then(() => api.purge(node)).catch(() => {});
			}
			throw e;
		}
	}

	async refresh(): Promise<void> {
		if (!this.keys) return;
		if (this.retire) await this.retireOldPassword(); // what a broken line left
		await this.showLate();
		const before = new Set(this.leaving);
		const landed = [...this.landed];
		const items = await api.vaultItems();
		if (!this.keys) return; // locked meanwhile
		const files: VaultFile[] = [];
		const dropped: VaultFile[] = [];
		const thumbs = new Map<string, VaultFile>();
		let unreadable = 0;
		const anyDropped = items.some((i) => i.meta.startsWith(DROPPED));
		await this.readPhones(anyDropped);
		for (const item of items) {
			try {
				if (item.meta.startsWith(DROPPED)) {
					const f = { ...(await openDropped(this.keys, this.phones, item.meta)), id: item.id, rev: item.rev, sealed_size: item.size };
					files.push(f);
					dropped.push(f);
					continue;
				}
				const f = { ...(await openMeta(this.keys, item.meta)), id: item.id, rev: item.rev, sealed_size: item.size };
				if (f.type === THUMB_TYPE) thumbs.set(f.name, f);
				else files.push(f);
			} catch {
				unreadable++;
			}
		}
		if (unreadable && !anyDropped) {
			const now = await api.vault().catch(() => null);
			if (now && this.isAnother(now)) throw this.startedOver();
			if (!this.keys) return;
		}
		const { all, spare } = withFolders(files.filter((f) => !before.has(f.id) && !this.leaving.has(f.id)));
		this.files = all;
		for (const u of landed) this.landed.delete(u);
		this.listed = true;
		this.unlisted = '';
		this.thumbs = thumbs;
		this.unreadable = unreadable;
		// One at a time: two looks in one moment would each make the folders. The one under way looks again when it is through.
		if (dropped.length && !this.taking) {
			this.taking = true;
			const changed = await this.adopt(all, dropped).finally(() => (this.taking = false));
			if (changed) return this.refresh();
		}
		if (spare.length) this.clear(spare).catch(() => {}); // it is not shown, and the next opening tries again
	}

	private taking = false;
	// The list is on the screen while files are taken in. What the person changes meanwhile counts: those are left alone from
	// then on, and a name that is on its way just then arrives first, or it would take the place of the new one.
	private changed = new Set<string>();
	private naming = new Map<string, Promise<void>>();
	private async mine(list: VaultFile[]) {
		for (const f of list) this.changed.add(f.id);
		await Promise.all(list.map((f) => this.naming.get(f.id)));
	}
	private making = new WeakSet<File>(); // folders made for what was dropped: the list is read once after all of them
	private cleared = new Set<string>();

	/** Folders that are there twice: the one too many is an empty item, and goes. */
	private async clear(spare: VaultFile[]) {
		const nodes = spare.filter((f) => f.size === 0 && !this.cleared.has(f.id)).map(nodeOf);
		for (const n of nodes) this.cleared.add(n.id);
		if (!nodes.length) return;
		const { trashed } = await api.trashMany(nodes);
		await api.purgeMany(nodes.filter((n) => trashed.has(n.id)));
	}

	/**
	 * Phones may have been added on another device since this one opened the vault. An open vault never
	 * goes back to an older header, though: a phone taken off the list would be on it again, and an old
	 * password would open the vault once this is saved. Answers whether the server's is the one gone by.
	 */
	private async readPhones(fresh: boolean): Promise<boolean> {
		let good = true;
		if (fresh) {
			const v = await api.vault().catch(() => null);
			if (v && this.isAnother(v)) throw this.startedOver();
			const header: Header | null = v?.header ? JSON.parse(v.header) : null;
			if (v && header) {
				good = headerIsSafe(header);
				if (good) {
					await this.note(v.header!, v.revision);
					good = !this.older || v.header === this.taken;
				}
				if (good) this.take(v.header!, v.revision);
			}
		}
		this.phones = await openPhones(this.keys!, this.header?.droppers).catch(() => []);
		return good;
	}

	/**
	 * What was dropped while the vault was locked becomes an ordinary item: its name sealed with the
	 * vault's own key, so that it no longer depends on the phone that made it. The folders it asks for
	 * are made, before that: broken off at any point, what is not through is still a dropped one, and the
	 * next look goes on. Of files dropped under one name only the newest stays; what was put in here any
	 * other way is left alone, or a stolen phone could wipe it by naming it. docs/adr/0029. Answers whether
	 * anything changed.
	 */
	private async adopt(all: VaultFile[], dropped: VaultFile[]): Promise<boolean> {
		const keys = this.keys!;
		let changed = false;
		const there = new Set(all.filter((f) => isFolder(f) && !isImplied(f)).map(pathOf));
		for (const folder of new Set(dropped.map((f) => f.folder ?? ''))) {
			let parent = '';
			for (const part of folder.split('/').filter(Boolean)) {
				if (this.keys !== keys) return changed; // locked meanwhile
				if (dropped.every((f) => (f.folder ?? '') !== folder || this.changed.has(f.id))) break; // they are somewhere else by now
				const here = parent ? `${parent}/${part}` : part;
				if (!there.has(here)) {
					try {
						const item = new File([], part, { type: FOLDER_TYPE });
						this.making.add(item);
						await this.addOne(item, parent);
						there.add(here);
						changed = true;
					} catch {
						break; // its files are seen in it all the same (withFolders)
					}
				}
				parent = here;
			}
		}
		const adopted = new Set<string>();
		const waiting = [...dropped];
		// Several at once: a thousand names one after the other took a minute, and the vault was left before it was over (issue #5).
		await Promise.all(
			Array.from({ length: 6 }, async () => {
				for (let f = waiting.shift(); f && this.keys === keys; f = waiting.shift()) {
					const { id, rev: _rev, sealed_size: _size, ...meta } = f;
					if (this.changed.has(id)) continue;
					const named = (async () => {
						try {
							await this.name(id, await sealMeta(keys, meta));
							adopted.add(id);
						} catch {
							// It stays as it is, and is shown; the next look tries again.
						}
					})();
					this.naming.set(id, named);
					await named;
					this.naming.delete(id);
				}
			})
		);
		const byPath = new Map<string, VaultFile[]>();
		for (const f of all) if (f.file_key && !this.changed.has(f.id)) byPath.set(pathOf(f), [...(byPath.get(pathOf(f)) ?? []), f]);
		for (const same of byPath.values()) {
			if (same.length < 2 || !same.some((f) => adopted.has(f.id))) continue;
			for (const older of same.sort((a, b) => b.mtime - a.mtime).slice(1)) {
				if (this.keys !== keys) return changed;
				if (same.some((f) => this.changed.has(f.id))) break;
				try {
					// To the trash, not for good: the date is the phone's to say, and a stolen phone must not be able
					// to have the vault delete the real backups by dropping later ones (review F5).
					await api.trash(await api.node(older.id));
					changed = true;
					const small = this.thumbs.get(older.file_id);
					if (small) await api.trash(await api.node(small.id));
				} catch {
					// It stays beside the newer one until that is replaced.
				}
			}
		}
		return changed;
	}

	/** Stops a phone dropping here. What it dropped before stays readable: its names are the vault's own by now. */
	async removePhone(key: string) {
		if (!(await this.readPhones(true))) throw new Error(t('This vault looks changed on the server and is not safe to open.'));
		const left = this.phones.filter((p) => p.key !== key);
		await this.saveHeader({ ...this.header!, droppers: await sealPhones(this.keys!, left), dropper_ids: await phoneIds(left) });
		this.phones = left;
	}

	// --- Uploads -------------------------------------------------------------

	private storeKey() {
		return `${STORE_KEY}-${session.me?.user.id}`;
	}

	private pending(): Pending[] {
		try {
			return JSON.parse(localStorage.getItem(this.storeKey()) ?? '[]');
		} catch {
			return [];
		}
	}

	/** Answers whether the browser kept it: it may have no room. */
	private savePending(list: Pending[]): boolean {
		let kept = true;
		try {
			localStorage.setItem(this.storeKey(), JSON.stringify(list));
		} catch {
			kept = false;
		}
		this.unfinished = list.filter((p) => !p.node && !this.uploads.length).length;
		return kept;
	}

	private keepPending(p: Pending) {
		return this.savePending([...this.pending().filter((x) => x.url !== p.url), p]);
	}

	private dropPending(p: Pending) {
		return this.savePending(this.pending().filter((x) => x.url !== p.url));
	}

	/** Stores what the last visit left unfinished: a file sent, but not its name. */
	private async finishPending() {
		for (const p of this.pending()) {
			if (!p.node) {
				// The server forgets unfinished uploads after a week: nothing to go on with.
				if ((await this.offsetOf(p).catch(() => 0)) === null) this.dropPending(p);
				continue;
			}
			try {
				await this.nameSent(p, p.node);
				this.dropPending(p);
			} catch (e) {
				if (e instanceof ApiError && (e.status === 404 || e.status === 400)) this.dropPending(p);
			}
		}
		this.savePending(this.pending());
	}

	/** Gives up on uploads that were cut off earlier. */
	async discardUnfinished() {
		for (const p of this.pending()) if (!p.node) await this.abandon(p);
	}

	add(files: Iterable<File>, folder = '') {
		this.queue([...files].map((file) => ({ file, folder })));
	}

	private queue(list: { file: File; folder: string }[]) {
		this.uploads.push(...list.map(({ file, folder }): VaultUpload => ({ id: this.nextUpload++, file, folder, sent: 0, total: sealedSize(paddedSize(file.size)), status: 'queued' })));
		this.pump();
	}

	/**
	 * Adds what is in folders: "A/B/c.txt" goes into A/B of the folder into. What is there already, the same by name, size and
	 * date, does not go again: a folder that was cut off in the middle is added once more, and goes on. Answers how many those were.
	 * What is there has to be known for that: until the list has come nothing goes.
	 */
	async addTree(entries: { file: File; path: string }[], into = ''): Promise<number> {
		const still = this.samePerson();
		if (!this.listed) await this.look();
		still();
		if (!this.keys) return 0; // locked meanwhile
		if (!this.listed) throw new Error(this.unlisted);
		const mark = (folder: string, name: string, size: number, mtime: number) => JSON.stringify([folder, name, size, mtime]);
		const there = new Set(this.files.filter((f) => !isFolder(f)).map((f) => mark(f.folder ?? '', f.name, f.size, f.mtime)));
		const folders = new Set(this.files.filter((f) => isFolder(f) && !isImplied(f)).map(pathOf));
		for (const u of [...this.uploads, ...this.landed]) {
			if (u.file.type === FOLDER_TYPE) folders.add(pathOf({ folder: u.folder, name: u.file.name }));
			else if (u.status !== 'error') there.add(mark(u.folder ?? '', u.file.name, u.file.size, u.file.lastModified));
		}
		const list: { file: File; folder: string }[] = [];
		let known = 0;
		for (const { file, path } of entries) {
			let folder = into;
			for (const part of path.split('/').slice(0, -1).filter(Boolean)) {
				const parent = folder;
				folder = parent ? `${parent}/${part.normalize('NFC')}` : part.normalize('NFC');
				if (folders.has(folder)) continue;
				folders.add(folder);
				const item = new File([], part.normalize('NFC'), { type: FOLDER_TYPE });
				this.making.add(item);
				list.push({ file: item, folder: parent });
			}
			const own = mark(folder, file.name, file.size, file.lastModified);
			if (there.has(own)) known++;
			else {
				there.add(own);
				list.push({ file, folder });
			}
		}
		this.queue(list);
		return known;
	}

	retry(u: VaultUpload) {
		u.status = 'queued';
		u.error = undefined;
		this.pump();
	}

	cancel(u: VaultUpload) {
		return this.cancelThese([u]);
	}

	/** All but the folders that what was dropped is taken into. */
	cancelAll() {
		return this.cancelThese(this.uploads.filter((u) => !(this.making.has(u.file) && this.waiting.has(u.id))));
	}

	private async cancelThese(list: VaultUpload[]) {
		const ids = new Set(list.map((u) => u.id));
		this.uploads = this.uploads.filter((x) => !ids.has(x.id));
		const waited: VaultUpload[] = [];
		for (const u of list) {
			const running = this.cancels.get(u.id);
			if (running) running.abort(); // send() cleans up, also what it was just starting
			else {
				this.answer(u); // whoever waits for it would wait for ever
				waited.push(u);
			}
		}
		if (!this.pending().length) return;
		for (const u of waited) {
			const p = this.keys && (await this.findPending(this.keys, u.file, u.folder));
			if (p) await this.abandon(p);
		}
	}

	private async dropCancelled(job: { p: Pending } | null) {
		if (job) await this.abandon(job.p);
	}

	private async abandon(p: Pending) {
		this.dropPending(p);
		await pageFetch(p.url, { method: 'DELETE', headers: { 'Tus-Resumable': '1.0.0' } }).catch(() => {});
	}

	// One at a time: encrypting already keeps the browser busy.
	private async pump() {
		if (this.pumping) return;
		this.pumping = true;
		for (;;) {
			// Folders first: a list that is being read may wait for them.
			const next = this.uploads.find((u) => u.status === 'queued' && this.making.has(u.file)) ?? this.uploads.find((u) => u.status === 'queued');
			if (!next) break;
			await this.send(next);
		}
		this.pumping = false;
		this.savePending(this.pending());
	}

	/** The upload of this file that was cut off, into this very folder: its name is sealed already, and says where it goes. */
	private async findPending(keys: Keys, file: File, folder = ''): Promise<Pending | undefined> {
		for (const p of this.pending()) {
			if (p.node) continue;
			try {
				const m = await openMeta(keys, p.meta);
				if (m.name === file.name && m.size === file.size && m.mtime === file.lastModified && (m.folder ?? '') === folder) return p;
			} catch {} // from a vault that no longer exists
		}
		return undefined;
	}

	private async read(file: File, index: number): Promise<Uint8Array<ArrayBuffer>> {
		return new Uint8Array(await file.slice(index * CHUNK, (index + 1) * CHUNK).arrayBuffer());
	}

	/**
	 * Reads a chunk once, and lets it be encrypted only if it hashes as it did whenever this upload
	 * encrypted that chunk before (review F3). What is hashed is the very buffer that gets encrypted.
	 */
	private async readChecked(file: File, index: number, hashes: Map<number, Uint8Array>): Promise<Uint8Array<ArrayBuffer>> {
		const bytes = await this.read(file, index);
		const hash = new Uint8Array(await crypto.subtle.digest('SHA-256', bytes));
		const before = hashes.get(index);
		if (before && !equalBytes(before, hash)) throw new Changed();
		hashes.set(index, hash);
		return bytes;
	}

	/** Where the server is with an upload: its offset, or null if it has no such upload. */
	private async offsetOf(p: Pending): Promise<number | null> {
		const res = await pageFetch(p.url, { method: 'HEAD', headers: { 'Tus-Resumable': '1.0.0' } });
		if (res.status === 404) return null;
		if (!res.ok) throw new Error(t('Upload failed ({status})', { status: res.status }));
		return Number(res.headers.get('Upload-Offset') ?? 0);
	}

	/** After a lost answer the file may be complete: its upload is then gone. */
	private async completedNode(p: Pending, total: number): Promise<string | null> {
		const items = await api.children(p.folder).catch(() => []);
		return items.find((n) => n.name === p.name && n.size === total)?.id ?? null;
	}

	private async start(keys: Keys, file: File, inFolder = ''): Promise<Job> {
		const began = this.began;
		const sealer = await sealFile(keys);
		const meta = await sealMeta(keys, { file_id: sealer.fileId, name: file.name, type: file.type, size: file.size, mtime: file.lastModified, ...(inFolder ? { folder: inFolder } : {}) });
		// Said before anything goes: the server refuses it after, and the file would be there without a name.
		if (meta.length > MAX_META) throw new Permanent(t('Its name and folders are too long for the vault.'));
		const folder = await api.mkdir(session.me!.root_id, FOLDER, true);
		const name = `${crypto.randomUUID()}.kbv`;
		const res = await pageFetch('/api/v1/uploads', {
			method: 'POST',
			headers: {
				'Tus-Resumable': '1.0.0',
				'Upload-Length': String(sealedSize(paddedSize(file.size))), // a rounded size: the server learns little
				'Upload-Metadata': `filename ${b64(name)},parent_id ${b64(folder.id)},on_conflict ${b64('fail')}`
			}
		});
		const url = res.headers.get('Location');
		if (res.status !== 201 || !url) {
			const message = ((await res.json().catch(() => null))?.error?.message as string) ?? t('Upload failed');
			throw res.status >= 500 ? new Error(t(message)) : new Permanent(t(message));
		}
		const p: Pending = { url, folder: folder.id, name, header: toBase64(sealer.header), meta, began, hashes: await sealHashes(keys, new Map()) };
		this.keepPending(p);
		return { p, sealer, hashes: new Map() };
	}

	/** Takes up an upload again, unless the file changed: then it starts over. */
	private async resume(keys: Keys, file: File, p: Pending): Promise<Job | null> {
		// Encrypting different data under the same key and nonce would give the key's secrets away, so
		// what is sent again must be proved the same: chunk by chunk, as it is read (readChecked).
		let hashes: Map<number, Uint8Array>;
		try {
			hashes = await openHashes(keys, p.hashes!); // without any, nothing says what was sealed before
		} catch {
			hashes = new Map([[-1, new Uint8Array(32)]]); // unreadable: never trusted
		}
		// One left by a build before review F3 has only the check of its last batch, which cannot prove
		// every chunk the same: it starts over, once.
		if (p.check || hashes.has(-1)) {
			await this.abandon(p);
			return null;
		}
		return { p, sealer: await resumeSeal(keys, fromBase64(p.header)), hashes };
	}

	private async finish(u: VaultUpload, p: Pending, node: string) {
		p.node = node;
		p.check = undefined;
		p.hashes = undefined;
		this.keepPending(p);
		for (let tries = 1; ; tries++) {
			try {
				await this.nameSent(p, node);
				break;
			} catch (e) {
				if (e instanceof Permanent) throw e;
				if (e instanceof ApiError && e.status >= 400 && e.status < 500 && e.status !== 429) {
					throw new Permanent(e.message);
				}
				if (tries > 3) throw e; // kept in pending: the next visit stores it
				await sleep(backoff(tries));
			}
		}
		// Only once the sealed name is stored on the server is this upload complete: a move into the
		// vault must not delete the original if its sealed copy has no name yet.
		this.sealedHeaders.set(node, p.header); // a move checks what it sent with it
		u.node = node;
		this.dropPending(p);
		this.landed.add(u);
		this.uploads = this.uploads.filter((x) => x.id !== u.id);
	}
	private landed = new Set<VaultUpload>(); // since the list was last read: neither in it nor among the uploads

	/**
	 * The list once more, with what just arrived. The next upload does not wait for it: what a phone dropped meanwhile is taken in
	 * with it, and its folders are uploads themselves, which would wait for this one for ever.
	 */
	private async arrivedIn(u: VaultUpload) {
		if (!this.waiting.has(u.id)) return this.listAgain();
		await this.refresh().catch(() => {});
		this.answer(u);
	}
	private listing: Promise<void> | null = null; // one that is still to begin: it will have all that arrived by then
	private listedAt = 0;
	private last: Promise<unknown> = Promise.resolve();
	private listAgain(): Promise<void> {
		return (this.listing ??= (async () => {
			await this.last; // of two at once the older could come last, without what arrived since
			while (this.uploads.some((u) => u.status === 'queued') && Date.now() - this.listedAt < LIST_EVERY) await sleep(200);
			this.listing = null;
			this.listedAt = Date.now();
			this.last = this.refresh().catch(() => {});
			await this.last;
		})());
	}

	private async send(u: VaultUpload) {
		const abort = new AbortController();
		this.cancels.set(u.id, abort);
		try {
			await this.sendWith(u, abort);
		} finally {
			this.cancels.delete(u.id);
			if (u.node && u.status !== 'error' && !this.making.has(u.file)) void this.arrivedIn(u);
			else {
				// A folder that was not made is seen all the same, by its files (withFolders).
				if (this.making.has(u.file) && u.status === 'error') this.uploads = this.uploads.filter((x) => x.id !== u.id);
				this.answer(u);
			}
		}
	}

	// Whoever waits for an upload hears how it went, and telling a failure is then theirs.
	private answer(u: VaultUpload) {
		const waiter = this.waiting.get(u.id);
		if (!waiter) return;
		this.waiting.delete(u.id);
		if (u.node && u.status !== 'error') return waiter.resolve(u.node);
		this.uploads = this.uploads.filter((x) => x.id !== u.id);
		waiter.reject(new Error(u.error ?? t('Upload failed')));
	}

	/** Adds one file and answers when it is in the vault: with its id, or with why not. */
	private sealedHeaders = new Map<string, string>();

	/** The SHA-256 of the sealed file as it was sent, made again here; each chunk is opened on the way. */
	private async sealedSha256(keys: Keys, header: Uint8Array<ArrayBuffer>, plain: File): Promise<string> {
		const again = await resumeSeal(keys, header);
		const opener = await openFile(keys, header);
		const hash = sha256.create();
		hash.update(header);
		// As it was sealed: padded with zeros to paddedSize (K509).
		const padded = paddedSize(plain.size);
		const count = Math.max(1, Math.ceil(padded / CHUNK));
		for (let i = 0; i < count; i++) {
			const own = new Uint8Array(await plain.slice(i * CHUNK, (i + 1) * CHUNK).arrayBuffer());
			const part = new Uint8Array(i === count - 1 ? padded - i * CHUNK : CHUNK);
			part.set(own);
			const sealed = await again.chunk(part, i, i === count - 1);
			if (!equalBytes(await opener.chunk(sealed, i, i === count - 1), part)) throw new Error(different());
			hash.update(sealed);
		}
		return Array.from(hash.digest(), (b) => b.toString(16).padStart(2, '0')).join('');
	}

	private addOne(file: File, folder = ''): Promise<string> {
		return new Promise((resolve, reject) => {
			this.waiting.set(this.nextUpload, { resolve, reject });
			this.add([file], folder);
		});
	}

	private async sendWith(u: VaultUpload, abort: AbortController) {
		const keys = this.keys;
		if (!keys) return;
		const batch = BATCH_CHUNKS * (CHUNK + 16);
		let job: Job | null = null;
		let offset: number | null = null;
		let failures = 0;
		for (;;) {
			try {
				if (abort.signal.aborted) return await this.dropCancelled(job);
				if (!job) {
					const found = await this.findPending(keys, u.file, u.folder);
					job = found ? await this.resume(keys, u.file, found) : null;
					job ??= await this.start(keys, u.file, u.folder);
				}
				if (offset === null) {
					offset = await this.offsetOf(job.p);
					if (offset === null) {
						const node = await this.completedNode(job.p, u.total);
						if (node) return await this.finish(u, job.p, node);
						this.dropPending(job.p); // expired: start over
						job = null;
						continue;
					}
				}
				u.status = 'uploading';
				u.sent = offset;
				// Each chunk read once, checked against what was encrypted before, and its hash kept before
				// anything sealed from it leaves (review F3).
				const hashes = job.hashes;
				const body = await sealedBytes(job.sealer, u.file.size, (i) => this.readChecked(u.file, i, hashes), offset, batch);
				job.p.check = undefined;
				job.p.hashes = await sealHashes(keys, hashes);
				// Not kept: then nothing of it may be taken up again by a later visit, which could not check it.
				if (!this.keepPending(job.p) && !this.dropPending(job.p) && this.pending().some((x) => x.url === job!.p.url)) throw new Permanent(t('Upload failed'));
				const started = performance.now();
				const res = await pageFetch(job.p.url, {
					method: 'PATCH',
					signal: abort.signal,
					headers: { 'Tus-Resumable': '1.0.0', 'Upload-Offset': String(offset), 'Content-Type': 'application/offset+octet-stream' },
					body
				});
				if (res.status === 404 || res.status === 409 || res.status === 423) {
					offset = null; // ask the server where it is
					throw new Error(t('Network error'));
				}
				if (!res.ok) {
					const message = ((await res.json().catch(() => null))?.error?.message as string) ?? t('Upload failed ({status})', { status: res.status });
					if (res.status < 500 && res.status !== 429) throw new Permanent(t(message));
					throw new Error(t(message));
				}
				// What the server says it has, not what was sent: it may have kept less.
				const reached: number = Number(res.headers.get('Upload-Offset') ?? offset + body.length);
				u.speed = ((reached - offset) / Math.max(1, performance.now() - started)) * 1000;
				offset = reached;
				u.sent = offset;
				failures = 0;
				this.touch();
				const node = res.headers.get('Kept-Node-Id');
				if (node) return await this.finish(u, job.p, node);
			} catch (e) {
				if (abort.signal.aborted) return await this.dropCancelled(job);
				if (e instanceof Changed && job) {
					// The file is not what this key sealed: a new upload with a new key.
					await this.abandon(job.p);
					job = null;
					offset = null;
					if (++failures <= MAX_RETRIES) continue;
				}
				failures++;
				if (e instanceof Permanent || failures > MAX_RETRIES) {
					u.status = 'error';
					u.error = e instanceof Error ? e.message : t('Upload failed');
					return;
				}
				u.status = 'retrying';
				offset = null;
				await Promise.race([sleep(backoff(failures)), new Promise((r) => abort.signal.addEventListener('abort', r, { once: true }))]);
			}
		}
	}

	// --- Downloads -----------------------------------------------------------

	/** Part of a sealed file, trying again if the connection breaks. */
	private async range(f: VaultFile, start: number, end: number): Promise<Uint8Array<ArrayBuffer>> {
		for (let failures = 0; ; ) {
			try {
				const res = await fetch(api.contentUrl(f.id, true), { headers: { Range: `bytes=${start}-${end - 1}` } });
				if (res.status === 206) return new Uint8Array(await res.arrayBuffer());
				if (res.ok) return new Uint8Array(await res.arrayBuffer()).slice(start, end);
				if (res.status < 500) throw new Permanent(t('Something went wrong'));
				throw new Error(t('Network error'));
			} catch (e) {
				if (e instanceof Permanent || ++failures > MAX_RETRIES) throw e;
				await sleep(backoff(failures));
			}
		}
	}

	/**
	 * Fetches and decrypts a file. Rejects if it was changed in any way. With limit,
	 * only the beginning; quiet is for work nobody asked for, which neither shows as
	 * progress nor keeps the vault from locking.
	 */
	async open(f: VaultFile, { signal, limit = Infinity, quiet = false, each }: { signal?: AbortSignal; limit?: number; quiet?: boolean; each?: (part: Uint8Array<ArrayBuffer>, at: number) => Promise<void> } = {}): Promise<Blob> {
		const keys = this.keys;
		if (!keys) throw new Error('the vault is locked');
		// Locked meanwhile, nothing more of it is opened, and what was is given to nobody.
		const opened = this.opened;
		const still = () => {
			signal?.throwIfAborted();
			if (opened !== this.opened) throw new DOMException('gone', 'AbortError');
		};
		const total = f.sealed_size;
		const opener = await openFile(keys, await this.range(f, 0, HEADER_BYTES), f.file_key);
		// The name and the contents must belong together: the server could swap them.
		if (opener.fileId !== f.file_id || plainIn(total, f.size) === null) throw new Error('this file does not match its name');
		const parts: Uint8Array<ArrayBuffer>[] = [];
		const chunks = [...sealedChunks(total)];
		let read = 0;
		try {
			for (let i = 0; i < chunks.length && read < limit; i += BATCH_CHUNKS) {
				still();
				const group = chunks.slice(i, i + BATCH_CHUNKS);
				const start = group[0].start;
				const data = await this.range(f, start, group.at(-1)!.end);
				for (const c of group) {
					const plain = await opener.chunk(data.slice(c.start - start, c.end - start), c.index, c.last);
					still();
					// The padding goes: only the file's own bytes come out.
					const part = read + plain.length > f.size ? plain.slice(0, Math.max(0, f.size - read)) : plain;
					if (each) await each(part, read); // for a file too big to hold whole
					else parts.push(part);
					read += part.length;
				}
				if (quiet) continue;
				this.progress = { name: f.name, done: group.at(-1)!.end, total };
				this.touch();
			}
		} finally {
			if (!quiet && opened === this.opened) this.progress = null;
		}
		still();
		return new Blob(parts, { type: 'application/octet-stream' });
	}

	/** Decrypts a file and hands it to the browser as a download. */
	async save(f: VaultFile) {
		const url = URL.createObjectURL(await this.open(f));
		const a = document.createElement('a');
		a.href = url;
		a.download = f.name;
		a.click();
		setTimeout(() => URL.revokeObjectURL(url), 60_000);
	}

	private fileOf(id: string): VaultFile {
		const f = this.files.find((x) => x.id === id);
		if (!f) throw new Error(t('Something went wrong'));
		return f;
	}

	private async prepare(id: string, signal: AbortSignal) {
		if (this.shown?.id === id) return;
		const f = this.fileOf(id);
		const opened = this.opened;
		let blob: Blob;
		try {
			blob = await this.open(f, { signal });
		} catch (e) {
			if (signal.aborted) throw new DOMException('gone', 'AbortError');
			throw new Error(t('This file could not be decrypted. It may have been changed or damaged.'), { cause: e });
		}
		if (signal.aborted || opened !== this.opened) throw new DOMException('gone', 'AbortError');
		this.forgetShown();
		// Its type is only used by the player that reads it: a page never goes to this address.
		const typed = blob.slice(0, blob.size, nodeOf(f).mime ?? 'application/octet-stream');
		this.shown = { id, url: URL.createObjectURL(typed), blob: typed };
	}

	private async text(id: string, signal?: AbortSignal) {
		const f = this.fileOf(id);
		let bytes: Uint8Array;
		try {
			bytes = new Uint8Array(await (await this.open(f, { signal, limit: TEXT_BYTES, quiet: true })).arrayBuffer());
		} catch (e) {
			if (signal?.aborted) throw new DOMException('gone', 'AbortError');
			throw new Error(t('This file could not be decrypted. It may have been changed or damaged.'), { cause: e });
		}
		if (bytes.includes(0)) throw new ApiError(415, 'not_text', '');
		return { text: new TextDecoder().decode(bytes.subarray(0, TEXT_BYTES)), truncated: f.size > TEXT_BYTES };
	}

	/** The files a 3D model names, in the vault beside it. */
	private beside(f: VaultFile) {
		const list = async (folder: string) =>
			this.files.filter((x) => (x.folder ?? '') === folder).map((x) => ({ id: isFolder(x) ? pathOf(x) : x.id, name: x.name, kind: isFolder(x) ? ('dir' as const) : ('file' as const), size: x.size }));
		return lookBeside(f.folder ?? '', list, async (id) => (await this.open(this.fileOf(id), { quiet: true })).arrayBuffer());
	}

	private async drawPicture(f: VaultFile, n: Node): Promise<HTMLCanvasElement> {
		const blob = await this.open(f, { quiet: true });
		if (isSmallModel(n)) return modelFrame(n, await blob.arrayBuffer(), this.beside(f));
		if (isPdf(n)) return pdfPage({ data: await blob.arrayBuffer() });
		if (previewKind(n) === 'video') {
			const url = URL.createObjectURL(blob);
			try {
				return await videoFrame(url);
			} finally {
				URL.revokeObjectURL(url);
			}
		}
		const image = await createImageBitmap(blob);
		const f2 = Math.min(1, PICTURE_EDGE / Math.max(image.width, image.height));
		const canvas = document.createElement('canvas');
		canvas.width = Math.max(1, Math.round(image.width * f2));
		canvas.height = Math.max(1, Math.round(image.height * f2));
		canvas.getContext('2d')?.drawImage(image, 0, 0, canvas.width, canvas.height);
		image.close();
		return canvas;
	}

	/** A small picture of a file, made one at a time, the first time it is in view. */
	private picture(n: Node): Promise<string | null> {
		const small = this.thumbs.get(this.fileOf(n.id).file_id);
		const limit = small ? Infinity : hasThumbnail(n) ? THUMBNAIL_BYTES.image : isPdf(n) ? THUMBNAIL_BYTES.pdf : isSmallModel(n) ? Infinity : previewKind(n) === 'video' ? THUMBNAIL_BYTES.video : 0;
		if (n.size > limit) return Promise.resolve(null);
		const key = `${n.id}-${n.rev}`;
		const known = this.pictures.get(key);
		if (known) return known;
		const opened = this.opened;
		const job = this.pictureQueue.then(async () => {
			if (opened !== this.opened) return null;
			try {
				if (small) return URL.createObjectURL(new Blob([await this.open(small, { quiet: true })], { type: 'image/jpeg' }));
				const f = this.fileOf(n.id);
				const canvas = await limited(this.drawPicture(f, n));
				const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, 'image/jpeg', 0.8));
				if (!blob || opened !== this.opened) return null;
				// Kept, so that it is opened whole only this once. If that fails it is made again.
				this.addOne(new File([blob], f.file_id, { type: THUMB_TYPE })).catch(() => {});
				return URL.createObjectURL(blob);
			} catch {
				return null; // the icon stays: a type this browser cannot read, or a damaged file
			}
		});
		this.pictures.set(key, job);
		this.pictureQueue = job;
		return job;
	}

	/** How the viewer and the file list reach what is in the vault. */
	readonly source: FileSource = {
		contentUrl: (id) => (this.shown?.id === id ? this.shown.url : ''),
		thumbnailUrl: () => '',
		text: (id, signal) => this.text(id, signal),
		archive: () => Promise.reject(new ApiError(415, 'not_archive', '')), // a server cannot read inside it
		archiveEntryUrl: () => '',
		prepare: (id, signal) => this.prepare(id, signal),
		percent: () => (this.progress ? Math.round((this.progress.done / this.progress.total) * 100) : null),
		bytes: (id) => (this.shown?.id === id ? this.shown.blob.arrayBuffer() : Promise.reject(new Error('not open'))),
		thumbnail: (n) => this.picture(n),
		beside: (n) => this.beside(this.fileOf(n.id)),
		save: (n) => this.save(this.fileOf(n.id))
	};

	private hasSibling(folder: string, name: string, exceptId?: string) {
		return this.files.some((x) => x.id !== exceptId && (x.folder ?? '') === folder && x.name === name);
	}

	async rename(f: VaultFile, name: string) {
		if (this.hasSibling(f.folder ?? '', name, f.id)) throw new Error(t('an item with this name already exists'));
		await this.mine([f]);
		const { id: _id, rev: _rev, sealed_size: _size, ...meta } = f;
		if (!isImplied(f)) await this.name(f.id, await sealMeta(this.keys!, { ...meta, name }));
		await this.refresh();
	}

	async addFolder(name: string, parent: string) {
		const clean = name.replaceAll('/', '_');
		if (this.hasSibling(parent, clean)) throw new Error(t('an item with this name already exists'));
		await this.addOne(new File([], clean, { type: FOLDER_TYPE }), parent);
	}

	private async setFolder(f: VaultFile, folder: string) {
		if (isImplied(f)) return; // it is where its files say
		const { id: _id, rev: _rev, sealed_size: _size, ...meta } = f;
		await this.name(f.id, await sealMeta(this.keys!, { ...$state.snapshot(meta), folder }));
	}

	/** What is in a folder, at any depth. */
	inside(folder: VaultFile): VaultFile[] {
		const path = pathOf(folder);
		return this.files.filter((x) => x.folder === path || x.folder?.startsWith(`${path}/`));
	}

	async moveTo(f: VaultFile, folder: string) {
		if (this.hasSibling(folder, f.name, f.id)) throw new Error(t('an item with this name already exists'));
		if (isFolder(f)) {
			const from = pathOf(f);
			if (folder === from || folder.startsWith(`${from}/`)) throw new Error(t('A folder cannot be moved into itself.'));
			const to = folder ? `${folder}/${f.name}` : f.name;
			await this.mine([f, ...this.inside(f)]);
			for (const x of this.inside(f)) await this.setFolder(x, to + x.folder!.slice(from.length));
		}
		await this.mine([f]);
		await this.setFolder(f, folder);
		await this.refresh();
	}

	/** Takes all it holds along, as they name it in their path. */
	async renameFolder(f: VaultFile, name: string) {
		const clean = name.replaceAll('/', '_');
		if (this.hasSibling(f.folder ?? '', clean, f.id)) throw new Error(t('an item with this name already exists'));
		const from = pathOf(f);
		const to = f.folder ? `${f.folder}/${clean}` : clean;
		await this.mine([f, ...this.inside(f)]);
		for (const x of this.inside(f)) await this.setFolder(x, to + x.folder!.slice(from.length));
		await this.rename(f, clean);
	}

	/**
	 * Deleted for good, a folder with all it holds, each with its picture: a few requests however many they are. Through
	 * the trash, which checks each revision, but not left there, where it would show among the person's files as a random
	 * name nobody can open. Gone from the list at once, the server told behind it (the owner, 2026-12-24); answers those
	 * that stayed, which come back, and why.
	 */
	async remove(chosen: VaultFile[]): Promise<Refused[]> {
		const going = new Map<string, VaultFile>();
		for (const f of chosen) for (const x of isFolder(f) ? [f, ...this.inside(f)] : [f]) going.set(x.id, x);
		const small = new Map<string, VaultFile>(); // of which file, before the list is read again, or locked
		for (const f of going.values()) {
			const picture = this.thumbs.get(f.file_id);
			if (picture) small.set(f.id, picture);
		}
		for (const id of going.keys()) this.leaving.add(id);
		this.removing++;
		this.files = this.files.filter((f) => !going.has(f.id));
		const real = [...going.values()].filter((f) => !isImplied(f)); // the others go with what is in them
		try {
			await this.mine([...going.values()]);
			// The files first: one that stays keeps its picture.
			const files = await api.trashMany(real.map(nodeOf));
			const pictures = await api.trashMany([...small].filter(([id]) => files.trashed.has(id)).map(([, s]) => nodeOf(s)));
			await api.purgeMany([...real, ...small.values()].filter((f) => files.trashed.has(f.id) || pictures.trashed.has(f.id)).map(nodeOf));
			return files.refused;
		} finally {
			for (const id of going.keys()) this.leaving.delete(id);
			this.removing--;
			await this.refresh().catch(() => {});
		}
	}

	/** Answers what to call after each wait of a move: it stops one whose person has left this tab, before
	 * what it decrypted goes into the next one's account. */
	private samePerson() {
		const who = session.me?.user.id;
		return () => {
			if (!who || session.me?.user.id !== who) throw new Error(t('Signed out'));
		};
	}

	/**
	 * Moves files of My files in here. One that fails stays where it was and the rest go on.
	 * Answers with how many moved, and what went wrong, one line each.
	 */
	async bringIn(list: Node[], folder = ''): Promise<{ moved: number; failed: string[] }> {
		const failed: string[] = [];
		const who = session.me?.user.id;
		for (const [i, n] of list.entries()) {
			if (session.me?.user.id !== who) break;
			this.moving = { index: i + 1, total: list.length, name: n.name };
			this.touch();
			try {
				await this.moveIn(n, folder);
			} catch (e) {
				failed.push(`${n.name}: ${e instanceof Error ? e.message : t('Something went wrong')}`);
			}
		}
		this.moving = null;
		return { moved: list.length - failed.length, failed };
	}

	/**
	 * Nothing happens to the original until it is known that the server holds a sealed copy that
	 * opens to the same bytes, as in the app (ADR 0017): the sealed file is made again here from the
	 * same key, each chunk opened and compared with the original, and its SHA-256 must be the one the
	 * server gives of what it stored. Nothing is read back. If any of it fails, the copy goes and the
	 * original stays. Then it is deleted for good, as in the trash it could still be read. It goes
	 * through the trash, which is asked for the revision seen at the start, so a file changed in the
	 * meantime stays.
	 */
	private async moveIn(n: Node, folder: string) {
		const still = this.samePerson();
		const keys = this.keys;
		const plain = new File([await fetched(n.id, n.size)], n.name, { type: n.mime ?? '', lastModified: n.mtime });
		still();
		const id = await this.addOne(plain, folder);
		try {
			const header = this.sealedHeaders.get(id);
			if (!header || !this.keys) throw new Error(different());
			const theirs = (await api.sha256(id)).sha256;
			if ((await this.sealedSha256(this.keys, fromBase64(header), plain)) !== theirs) throw new Error(different());
		} catch (e) {
			await api
				.node(id)
				.then((copy) => api.trash(copy))
				.catch(() => {}); // it stays as a second copy
			await this.refresh().catch(() => {});
			throw e;
		} finally {
			this.sealedHeaders.delete(id);
		}
		still();
		if (this.keys !== keys) throw new Error(different()); // closed meanwhile, or another one opened: the original stays
		await api.trash(n);
		await api.purge(n.id);
	}

	/**
	 * Moves a file out to the top of My files, the same way round: the vault's copy goes to the
	 * trash only once the server gives back the same bytes. If it does not, what was uploaded goes.
	 */
	async takeOut(f: VaultFile) {
		this.moving = { index: 1, total: 1, name: f.name };
		const still = this.samePerson();
		const home = session.me!.root_id;
		try {
			const plain = new File([await this.open(f)], f.name.replace(/[/\\\0]/g, '_'), { type: f.type, lastModified: f.mtime });
			still();
			// The server refuses a date that makes no sense, and a file must not be stuck in here for that.
			const id = await myUploads.send(plain, home, f.mtime > 0 && f.mtime <= Date.now() ? f.mtime : undefined);
			try {
				if (!(await sameBytes(await fetched(id, f.size), plain))) throw new Error(different());
			} catch (e) {
				await api
					.node(id)
					.then((n) => api.trash(n))
					.catch(() => {});
				throw e;
			}
			still();
			const [kept] = await this.remove([f]);
			if (kept) throw new Error(kept.message);
		} finally {
			this.moving = null;
		}
	}
}

export const vault = new Vault();
// Another person in this tab, or none: nothing of this one's vault stays open (K1779, audit A1).
session.onLeave(() => vault.reset());
