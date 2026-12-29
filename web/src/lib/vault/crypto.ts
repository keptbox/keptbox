// The vault's cryptography (docs/adr/0017-vault.md). No imports from the app:
// tests run it directly, and native apps will have to match it byte for byte.
import { ed25519, x25519 } from '@noble/curves/ed25519.js';
import { argon2idAsync } from '@noble/hashes/argon2.js';

export const CHUNK = 1 << 20;
const TAG = 16;
const MAGIC = new TextEncoder().encode('KBV1');
const ID_BYTES = 16;
const WRAPPED_KEY = 12 + 32 + TAG; // nonce, key, tag
export const HEADER_BYTES = MAGIC.length + ID_BYTES + WRAPPED_KEY;

const text = new TextEncoder();
type Bytes = Uint8Array<ArrayBuffer>;

function random(n: number): Bytes {
	return crypto.getRandomValues(new Uint8Array(n));
}

function concat(...parts: Uint8Array[]): Bytes {
	const out = new Uint8Array(parts.reduce((n, p) => n + p.length, 0));
	let at = 0;
	for (const p of parts) {
		out.set(p, at);
		at += p.length;
	}
	return out;
}

export function toBase64(b: Uint8Array): string {
	let s = '';
	for (const byte of b) s += String.fromCharCode(byte);
	return btoa(s);
}

export function fromBase64(s: string): Bytes {
	return Uint8Array.from(atob(s), (c) => c.charCodeAt(0));
}

export function equalBytes(a: Uint8Array, b: Uint8Array): boolean {
	return a.length === b.length && a.every((v, i) => v === b[i]);
}

async function aesKey(raw: Bytes): Promise<CryptoKey> {
	return crypto.subtle.importKey('raw', raw, 'AES-GCM', false, ['encrypt', 'decrypt']);
}

/** Encrypts with a fresh random nonce, stored in front. */
async function seal(key: CryptoKey, plain: Bytes, label: string): Promise<Bytes> {
	const iv = random(12);
	const ct = await crypto.subtle.encrypt({ name: 'AES-GCM', iv, additionalData: text.encode(label) }, key, plain);
	return concat(iv, new Uint8Array(ct));
}

async function open(key: CryptoKey, sealed: Bytes, label: string): Promise<Bytes> {
	const plain = await crypto.subtle.decrypt({ name: 'AES-GCM', iv: sealed.slice(0, 12), additionalData: text.encode(label) }, key, sealed.slice(12));
	return new Uint8Array(plain);
}

async function derive(raw: Bytes, purpose: string): Promise<CryptoKey> {
	const base = await crypto.subtle.importKey('raw', raw, 'HKDF', false, ['deriveKey']);
	return crypto.subtle.deriveKey(
		{ name: 'HKDF', hash: 'SHA-256', salt: new Uint8Array(32), info: text.encode(purpose) },
		base,
		{ name: 'AES-GCM', length: 256 },
		false,
		['encrypt', 'decrypt']
	);
}

// --- The vault key and its header --------------------------------------------

export type KdfParams = { m: number; t: number; p: number };
export const defaultKdf: KdfParams = { m: 65536, t: 3, p: 1 };

export type Header = {
	version: 1;
	kdf: KdfParams;
	salt: string;
	by_password: string;
	by_recovery: string;
	by_passkeys?: PasskeyWrap[]; // the app leaves these as they are
	droppers?: string; // the phones and computers that may drop here while it is locked, sealed: docs/adr/0029
	dropper_ids?: string[]; // their short numbers, in the open: how a computer sees that it was taken off the list (docs/adr/0122)
};

/** The vault key for one passkey. Only the passkey's PRF output opens it, and that never leaves the browser. */
export type PasskeyWrap = { id: string; salt: string; sealed: string };

/**
 * Whether a header from the server can be used. The server stores it, so a
 * malicious one could lower the Argon2 settings, and the next new password
 * would be wrapped with a key that is cheap to attack (the kind of trust in
 * server-supplied key material that broke MEGA in 2022).
 */
export function headerIsSafe(h: Header): boolean {
	const { m, t, p } = h.kdf ?? {};
	// Whole numbers, as the app checks: "65536" >= 65536 is true in JavaScript (review F9).
	if (![m, t, p].every((v) => Number.isInteger(v))) return false;
	return h.version === 1 && m >= defaultKdf.m && m <= 1 << 21 && t >= defaultKdf.t && t <= 64 && p >= 1 && p <= 16;
}

const alphabet = '0123456789ABCDEFGHJKMNPQRSTVWXYZ'; // Crockford's base 32

/** 32 bytes as 52 letters and digits in groups of four, for writing down. */
export function encodeRecovery(key: Uint8Array): string {
	let bits = 0;
	let value = 0;
	let out = '';
	for (const byte of key) {
		value = (value << 8) | byte;
		bits += 8;
		while (bits >= 5) {
			out += alphabet[(value >>> (bits - 5)) & 31];
			bits -= 5;
		}
		value &= (1 << bits) - 1;
	}
	if (bits) out += alphabet[(value << (5 - bits)) & 31];
	return out.match(/.{1,4}/g)!.join('-');
}

export function decodeRecovery(s: string): Bytes | null {
	const clean = s.toUpperCase().replace(/[\s-]/g, '').replaceAll('O', '0').replace(/[IL]/g, '1');
	const out = new Uint8Array(32);
	let bits = 0;
	let value = 0;
	let at = 0;
	for (const c of clean) {
		const v = alphabet.indexOf(c);
		if (v < 0) return null;
		value = (value << 5) | v;
		bits += 5;
		if (bits >= 8) {
			if (at === 32) return null;
			out[at++] = (value >>> (bits - 8)) & 255;
			bits -= 8;
			value &= (1 << bits) - 1;
		}
	}
	return at === 32 ? out : null;
}

async function passwordKey(password: string, salt: Bytes, kdf: KdfParams): Promise<CryptoKey> {
	const raw = await argon2idAsync(password.normalize('NFKC'), salt, { m: kdf.m, t: kdf.t, p: kdf.p, dkLen: 32 });
	return aesKey(raw as Bytes);
}

const recoveryKey = (raw: Bytes) => derive(raw, 'KBV1 recovery');

/** A new vault: its header for the server, and the recovery key to show once. */
export async function createVault(password: string, kdf = defaultKdf): Promise<{ header: Header; vaultKey: Bytes; recovery: string }> {
	const vaultKey = random(32);
	const recovery = random(32);
	const salt = random(16);
	const header: Header = {
		version: 1,
		kdf,
		salt: toBase64(salt),
		by_password: toBase64(await seal(await passwordKey(password, salt, kdf), vaultKey, 'KBV1 password')),
		by_recovery: toBase64(await seal(await recoveryKey(recovery), vaultKey, 'KBV1 recovery'))
	};
	return { header, vaultKey, recovery: encodeRecovery(recovery) };
}

/** The vault key, or a rejected promise if the password is wrong. */
export async function unlockWithPassword(header: Header, password: string): Promise<Bytes> {
	return open(await passwordKey(password, fromBase64(header.salt), header.kdf), fromBase64(header.by_password), 'KBV1 password');
}

export async function unlockWithRecovery(header: Header, recovery: string): Promise<Bytes> {
	const raw = decodeRecovery(recovery);
	if (!raw) throw new Error('not a recovery key');
	return open(await recoveryKey(raw), fromBase64(header.by_recovery), 'KBV1 recovery');
}

export async function wrapForPasskey(prf: Bytes, vaultKey: Bytes): Promise<string> {
	return toBase64(await seal(await derive(prf, 'KBV1 passkey'), vaultKey, 'KBV1 passkey'));
}

export async function unwrapWithPasskey(prf: Bytes, sealed: string): Promise<Bytes> {
	return open(await derive(prf, 'KBV1 passkey'), fromBase64(sealed), 'KBV1 passkey');
}

/** The header with a new password. The recovery key stays the same. */
export async function changePassword(header: Header, vaultKey: Bytes, password: string): Promise<Header> {
	const salt = random(16);
	return { ...header, salt: toBase64(salt), by_password: toBase64(await seal(await passwordKey(password, salt, header.kdf), vaultKey, 'KBV1 password')) };
}

/**
 * The vault key wrapped under a fresh recovery key, which replaces the old one (review F2): a key that
 * leaked can be taken back. The vault key stays, so files sealed before still open.
 */
export async function newRecovery(header: Header, vaultKey: Bytes): Promise<{ header: Header; recovery: string }> {
	const recovery = random(32);
	return { header: { ...header, by_recovery: toBase64(await seal(await recoveryKey(recovery), vaultKey, 'KBV1 recovery')) }, recovery: encodeRecovery(recovery) };
}

// --- An open vault -----------------------------------------------------------

export type Keys = { files: CryptoKey; meta: CryptoKey; box: Bytes };

/** HKDF-SHA256 as bytes, not as a key that cannot be read. */
async function deriveBytes(raw: Uint8Array, salt: Uint8Array, purpose: string): Promise<Bytes> {
	const base = await crypto.subtle.importKey('raw', raw as Bytes, 'HKDF', false, ['deriveBits']);
	return new Uint8Array(await crypto.subtle.deriveBits({ name: 'HKDF', hash: 'SHA-256', salt: salt as Bytes, info: text.encode(purpose) }, base, 256));
}

export async function vaultKeys(vaultKey: Bytes): Promise<Keys> {
	return { files: await derive(vaultKey, 'KBV1 files'), meta: await derive(vaultKey, 'KBV1 meta'), box: await deriveBytes(vaultKey, new Uint8Array(32), 'KBV1 drop box') };
}

/** file_key: a file dropped while the vault was locked carries its own key in its name. */
export type Meta = { file_id: string; name: string; type: string; size: number; mtime: number; folder?: string; file_key?: string };

// --- Dropped while it was locked (docs/adr/0029) -----------------------------

export const DROPPED = 'd1.';
/**
 * A phone that may drop into this vault: its public key, what it is called, and the vault's folders it
 * may drop into (review F5; none listed: added before that, it may drop anywhere until it opens the vault).
 */
export type Phone = { key: string; name: string; folders?: string[] };

/** Whether a phone given these places may drop into folder: there or below; '' is the top, and allows all. */
export function dropAllowed(folder: string, places: string[]): boolean {
	return places.some((p) => p === '' || folder === p || folder.startsWith(`${p}/`));
}

export function dropBoxPublic(keys: Keys): Bytes {
	return x25519.getPublicKey(keys.box) as Bytes;
}

export async function openPhones(keys: Keys, sealed: string | undefined): Promise<Phone[]> {
	if (!sealed) return [];
	const list = JSON.parse(new TextDecoder().decode(await open(keys.meta, fromBase64(sealed), 'KBV1 droppers')));
	return Array.isArray(list) ? list : [];
}

export async function sealPhones(keys: Keys, phones: Phone[]): Promise<string> {
	return toBase64(await seal(keys.meta, text.encode(JSON.stringify(phones)), 'KBV1 droppers'));
}

/** The number of each one on the list that its dropped names carry in the open. */
export const phoneIds = (phones: Phone[]): Promise<string[]> =>
	Promise.all(phones.map(async (p) => toBase64(new Uint8Array(await crypto.subtle.digest('SHA-256', fromBase64(p.key))).slice(0, 8))));

/**
 * The meta of a dropped file, if a phone on the list made it for this vault. Rejects otherwise. The
 * same as openDropped in mobile/lib/vault.dart, which is what makes these.
 */
export async function openDropped(keys: Keys, phones: Phone[], value: string): Promise<Meta> {
	if (!value.startsWith(DROPPED)) throw new Error('not a dropped name');
	const all = fromBase64(value.slice(DROPPED.length));
	if (all.length < 32 + 8 + 12 + TAG + 64) throw new Error('too short');
	const eph = all.slice(0, 32);
	const id = all.slice(32, 40);
	const sealed = all.slice(40, all.length - 64);
	const signature = all.slice(all.length - 64);
	let signer: Bytes | null = null;
	let from: Phone | null = null;
	for (const p of phones) {
		const key = fromBase64(p.key);
		const hash = new Uint8Array(await crypto.subtle.digest('SHA-256', key));
		if (equalBytes(hash.slice(0, 8), id)) (signer = key), (from = p);
	}
	if (!signer) throw new Error('from a phone that is not on the list');
	const box = dropBoxPublic(keys);
	if (!ed25519.verify(signature, concat(text.encode('KBD1 meta signature'), box, eph, id, sealed), signer)) throw new Error('wrong key, or the data was changed');
	const shared = x25519.getSharedSecret(keys.box, eph); // refuses a point of low order
	if (shared.every((b) => b === 0)) throw new Error('wrong key, or the data was changed');
	const key = await aesKey(await deriveBytes(shared, concat(eph, box), 'KBD1 meta'));
	const meta = JSON.parse(new TextDecoder().decode(await open(key, sealed, 'KBD1 meta')));
	// Signed by the phone, which may be in other hands by now: it says what a file is, and nothing else.
	if (typeof meta?.file_id !== 'string' || typeof meta.name !== 'string' || typeof meta.size !== 'number' || typeof meta.mtime !== 'number' || typeof meta.file_key !== 'string') throw new Error('not a dropped name');
	if (fromBase64(meta.file_key).length !== 32 || meta.type === 'application/x-keptbox-folder' || meta.type === 'application/x-keptbox-thumbnail') throw new Error('not a dropped name');
	// Every field of the kind it must be: a folder of 1 would break the vault's list (review F5).
	if (!Number.isSafeInteger(meta.size) || meta.size < 0 || !Number.isSafeInteger(meta.mtime) || meta.name === '' || meta.name.includes('/') || (meta.folder !== undefined && typeof meta.folder !== 'string') || (meta.type !== undefined && typeof meta.type !== 'string')) throw new Error('not a dropped name');
	// No name that leads back up: "Backups/PC/../../Private" begins with a folder it was given, and is not in it.
	if (`${meta.folder ?? ''}/${meta.name}`.split('/').some((part) => part === '..' || part === '.')) throw new Error('not a dropped name');
	// Only into the folders it was given: a stolen phone cannot put files anywhere else in the vault.
	if (Array.isArray(from?.folders) && !dropAllowed(meta.folder ?? '', from.folders)) throw new Error('outside the folders this phone was given');
	return meta;
}

export async function sealMeta(keys: Keys, meta: Meta): Promise<string> {
	return toBase64(await seal(keys.meta, text.encode(JSON.stringify(meta)), 'KBV1 meta'));
}

export async function openMeta(keys: Keys, sealed: string): Promise<Meta> {
	return JSON.parse(new TextDecoder().decode(await open(keys.meta, fromBase64(sealed), 'KBV1 meta')));
}

// --- Files -------------------------------------------------------------------

/** How many bytes a file of this size takes in the vault. */
export function sealedSize(size: number): number {
	return HEADER_BYTES + chunksOf(size) * TAG + size;
}

/**
 * The size a file is sealed at, so that the server learns little from it (PADMÉ, K509): at least 256
 * bytes, then rounded up by at most 6.25 %. The real size stays in the sealed name; zeros fill the
 * rest, inside the encryption. The same as paddedSize in mobile/lib/vault.dart. Whole numbers only:
 * a logarithm a browser rounds otherwise would pad to another size than the app (review F8).
 */
export function paddedSize(real: number): number {
	const l = Math.max(real, 256);
	let e = 0;
	while (2 ** (e + 1) <= l) e++; // the highest power of two in it
	let s = 0;
	while (2 ** s <= e) s++; // the bit length of that exponent
	const bits = e - s;
	const step = 2 ** bits;
	return Math.ceil(l / step) * step;
}

/** How many plain bytes a sealed file of total bytes holds for a file of size: before padding, after, or null. */
export function plainIn(total: number, size: number): number | null {
	if (size < 0) return null;
	if (total === sealedSize(size)) return size;
	if (total === sealedSize(paddedSize(size))) return paddedSize(size);
	return null;
}

function chunksOf(size: number): number {
	return Math.max(1, Math.ceil(size / CHUNK));
}

function chunkNonce(index: number, last: boolean): Bytes {
	const nonce = new Uint8Array(12);
	const view = new DataView(nonce.buffer);
	view.setUint32(4, Math.floor(index / 2 ** 32));
	view.setUint32(8, index >>> 0);
	nonce[0] = last ? 1 : 0;
	return nonce;
}

function chunkData(fileId: Uint8Array, index: number, last: boolean): Bytes {
	const place = new Uint8Array(9);
	const view = new DataView(place.buffer);
	view.setUint32(0, Math.floor(index / 2 ** 32));
	view.setUint32(4, index >>> 0);
	place[8] = last ? 1 : 0;
	return concat(MAGIC, fileId, place);
}

export type Sealer = { fileId: string; header: Bytes; chunk(plain: Bytes, index: number, last: boolean): Promise<Bytes> };

function sealer(fileId: Uint8Array, key: CryptoKey, header: Bytes): Sealer {
	return {
		fileId: toBase64(fileId),
		header,
		chunk: async (plain, index, last) =>
			new Uint8Array(await crypto.subtle.encrypt({ name: 'AES-GCM', iv: chunkNonce(index, last), additionalData: chunkData(fileId, index, last) }, key, plain))
	};
}

/** Starts encrypting a new file. Every chunk but the last must be CHUNK bytes. */
export async function sealFile(keys: Keys): Promise<Sealer> {
	const fileId = random(ID_BYTES);
	const raw = random(32);
	return sealer(fileId, await aesKey(raw), concat(MAGIC, fileId, await seal(keys.files, raw, 'KBV1 file key')));
}

async function fileKey(keys: Keys, header: Bytes): Promise<{ fileId: Bytes; key: CryptoKey }> {
	if (header.length < HEADER_BYTES || !equalBytes(header.slice(0, MAGIC.length), MAGIC)) throw new Error('not a vault file');
	const fileId = header.slice(MAGIC.length, MAGIC.length + ID_BYTES);
	return { fileId, key: await aesKey(await open(keys.files, header.slice(MAGIC.length + ID_BYTES, HEADER_BYTES), 'KBV1 file key')) };
}

/**
 * Goes on encrypting a file after an interruption. A nonce may only be used
 * again for the very same plaintext, so the caller must be sure that what it
 * encrypts again has not changed (see sealCheck).
 */
export async function resumeSeal(keys: Keys, header: Bytes): Promise<Sealer> {
	const { fileId, key } = await fileKey(keys, header);
	return sealer(fileId, key, header);
}

/**
 * The bytes of the sealed file from one position on, at most max of them.
 * read gives a chunk of the plain file of size bytes; zeros follow it up to
 * paddedSize. The result is the same however a file is cut up, so an upload
 * can go on from any byte the server has.
 */
export async function sealedBytes(s: Sealer, real: number, read: (index: number) => Promise<Bytes>, from: number, max: number): Promise<Bytes> {
	const size = paddedSize(real);
	const parts: Uint8Array[] = [];
	let left = max;
	let at = from;
	if (at < HEADER_BYTES) {
		const head = s.header.slice(at, at + left);
		parts.push(head);
		left -= head.length;
		at += head.length;
	}
	const count = chunksOf(size);
	const step = CHUNK + TAG;
	while (left > 0) {
		const index = Math.floor((at - HEADER_BYTES) / step);
		if (index >= count) break;
		const inner = (at - HEADER_BYTES) % step;
		const want = index === count - 1 ? size - index * CHUNK : CHUNK;
		const own = Math.max(0, Math.min(want, real - index * CHUNK));
		const got = own > 0 ? await read(index) : new Uint8Array(0);
		if (got.length !== own) throw new Error('the file changed while it was read');
		const plain = own === want ? got : new Uint8Array(want);
		if (plain !== got) plain.set(got);
		const sealed = await s.chunk(plain, index, index === count - 1);
		const piece = sealed.slice(inner, inner + left);
		if (piece.length === 0) break; // the end of the file: the last chunk is short
		parts.push(piece);
		left -= piece.length;
		at += piece.length;
	}
	return concat(...parts);
}

/** A fingerprint of plain data, safe to keep: nobody can read it without the vault. */
export async function sealCheck(keys: Keys, plain: Uint8Array<ArrayBuffer>[]): Promise<string> {
	const hash = new Uint8Array(await crypto.subtle.digest('SHA-256', concat(...plain)));
	return toBase64(await seal(keys.meta, hash, 'KBV1 check'));
}

/**
 * The SHA-256 of each chunk an upload has encrypted, by index, sealed for keeping in the browser (review
 * F3): 4 bytes of index and 32 of hash each. A chunk is only ever encrypted again from bytes of the same
 * hash, so one key and nonce never seal two different plaintexts, in one visit or after a reload.
 */
export async function sealHashes(keys: Keys, hashes: Map<number, Uint8Array>): Promise<string> {
	const out = new Uint8Array(hashes.size * 36);
	const view = new DataView(out.buffer);
	let at = 0;
	for (const [index, hash] of hashes) {
		if (hash.length !== 32) throw new Error('a chunk hash is 32 bytes');
		view.setUint32(at, index);
		out.set(hash, at + 4);
		at += 36;
	}
	return toBase64(await seal(keys.meta, out, 'KBV1 chunk hashes'));
}

export async function openHashes(keys: Keys, sealed: string): Promise<Map<number, Uint8Array>> {
	const raw = await open(keys.meta, fromBase64(sealed), 'KBV1 chunk hashes');
	if (raw.length % 36) throw new Error('not chunk hashes');
	const view = new DataView(raw.buffer, raw.byteOffset, raw.byteLength);
	const out = new Map<number, Uint8Array>();
	for (let at = 0; at < raw.length; at += 36) out.set(view.getUint32(at), raw.slice(at + 4, at + 36));
	return out;
}

export async function sameCheck(keys: Keys, check: string, plain: Uint8Array<ArrayBuffer>[]): Promise<boolean> {
	const hash = new Uint8Array(await crypto.subtle.digest('SHA-256', concat(...plain)));
	return equalBytes(await open(keys.meta, fromBase64(check), 'KBV1 check'), hash);
}

export type Opener = { fileId: string; chunk(sealed: Bytes, index: number, last: boolean): Promise<Bytes> };

/** The key of one file, and nothing else of the vault: what a link hands over. A dropped file's is in its name. */
export async function rawFileKey(keys: Keys, header: Bytes, own?: string): Promise<{ fileId: Bytes; raw: Bytes }> {
	if (header.length < HEADER_BYTES || !equalBytes(header.slice(0, MAGIC.length), MAGIC)) throw new Error('not a vault file');
	return { fileId: header.slice(MAGIC.length, MAGIC.length + ID_BYTES), raw: own ? fromBase64(own) : await open(keys.files, header.slice(MAGIC.length + ID_BYTES, HEADER_BYTES), 'KBV1 file key') };
}

/** Starts decrypting a file from its header and its own key, without the vault. */
export async function openWithKey(raw: Bytes, header: Bytes): Promise<Opener> {
	if (header.length < HEADER_BYTES || !equalBytes(header.slice(0, MAGIC.length), MAGIC)) throw new Error('not a vault file');
	return opener(header.slice(MAGIC.length, MAGIC.length + ID_BYTES), await aesKey(raw));
}

/** Starts decrypting a file from its header; own is the key its name carries, if it was dropped. */
export async function openFile(keys: Keys, header: Bytes, own?: string): Promise<Opener> {
	if (own) return openWithKey(fromBase64(own), header);
	const { fileId, key } = await fileKey(keys, header);
	return opener(fileId, key);
}

function opener(fileId: Bytes, key: CryptoKey): Opener {
	return {
		fileId: toBase64(fileId),
		chunk: async (sealed, index, last) =>
			new Uint8Array(await crypto.subtle.decrypt({ name: 'AES-GCM', iv: chunkNonce(index, last), additionalData: chunkData(fileId, index, last) }, key, sealed))
	};
}

/** Where a sealed file's chunks are: the size of each, then whether it is the last. */
export function* sealedChunks(sealed: number): Generator<{ start: number; end: number; index: number; last: boolean }> {
	let start = HEADER_BYTES;
	for (let index = 0; start < sealed; index++) {
		const end = Math.min(start + CHUNK + TAG, sealed);
		yield { start, end, index, last: end === sealed };
		start = end;
	}
}
