import { expect, test } from './test.ts';
import { readFileSync } from 'node:fs';
import { ed25519, x25519 } from '@noble/curves/ed25519.js';
import {
	CHUNK,
	HEADER_BYTES,
	changePassword,
	createVault,
	decodeRecovery,
	defaultKdf,
	encodeRecovery,
	headerIsSafe,
	newRecovery,
	openFile,
	openMeta,
	rawFileKey,
	resumeSeal,
	openHashes,
	sameCheck,
	sealCheck,
	sealHashes,
	sealFile,
	sealMeta,
	sealedBytes,
	sealedChunks,
	sealedSize,
	paddedSize,
	plainIn,
	unlockWithPassword,
	unlockWithRecovery,
	vaultKeys,
	DROPPED,
	dropBoxPublic,
	fromBase64,
	openDropped,
	openPhones,
	sealPhones,
	toBase64,
	type Header,
	type Keys
} from '../src/lib/vault/crypto.ts';
import { makeFragment, openLinked, readFragment, shownType } from '../src/lib/vault/link.ts';

// Needs no browser: Node has the same WebCrypto. Cheap Argon2 settings, to keep it quick.
const kdf = { m: 64, t: 1, p: 1 };

async function seal(keys: Keys, plain: Uint8Array) {
	const s = await sealFile(keys);
	const parts: Uint8Array[] = [s.header];
	const count = Math.max(1, Math.ceil(plain.length / CHUNK));
	for (let i = 0; i < count; i++) {
		parts.push(await s.chunk(plain.slice(i * CHUNK, (i + 1) * CHUNK) as Uint8Array<ArrayBuffer>, i, i === count - 1));
	}
	return { fileId: s.fileId, parts };
}

function join(parts: Uint8Array[]): Uint8Array<ArrayBuffer> {
	const out = new Uint8Array(parts.reduce((n, p) => n + p.length, 0));
	let at = 0;
	for (const p of parts) {
		out.set(p, at);
		at += p.length;
	}
	return out;
}

async function open(keys: Keys, sealed: Uint8Array<ArrayBuffer>) {
	const o = await openFile(keys, sealed.slice(0, HEADER_BYTES));
	const parts: Uint8Array[] = [];
	for (const c of sealedChunks(sealed.length)) parts.push(await o.chunk(sealed.slice(c.start, c.end), c.index, c.last));
	return join(parts);
}

const sample = (n: number) => Uint8Array.from({ length: n }, (_, i) => (i * 31) % 251);

async function newKeys() {
	const v = await createVault('a long vault password', kdf);
	return { ...v, keys: await vaultKeys(v.vaultKey) };
}

test('the vault opens with its password or its recovery key, and nothing else', async () => {
	const { header, vaultKey, recovery } = await newKeys();
	expect(await unlockWithPassword(header, 'a long vault password')).toEqual(vaultKey);
	expect(await unlockWithRecovery(header, recovery)).toEqual(vaultKey);
	expect(await unlockWithRecovery(header, recovery.toLowerCase().replaceAll('-', ' '))).toEqual(vaultKey);
	await expect(unlockWithPassword(header, 'the wrong password')).rejects.toThrow();
	await expect(unlockWithRecovery(header, encodeRecovery(new Uint8Array(32)))).rejects.toThrow();
	await expect(unlockWithRecovery(header, 'nonsense')).rejects.toThrow();
	// One wrapped copy cannot stand in for the other.
	await expect(unlockWithPassword({ ...header, by_password: header.by_recovery }, 'a long vault password')).rejects.toThrow();
});

test('a new password keeps the vault key and the recovery key, and retires the old password', async () => {
	const { header, vaultKey, recovery } = await newKeys();
	const next = await changePassword(header, vaultKey, 'another long password');
	expect(await unlockWithPassword(next, 'another long password')).toEqual(vaultKey);
	expect(await unlockWithRecovery(next, recovery)).toEqual(vaultKey);
	await expect(unlockWithPassword(next, 'a long vault password')).rejects.toThrow();
});

test('the chunk hashes an upload keeps come back as they went, and from no other vault (review F3)', async () => {
	const { keys } = await newKeys();
	const hashes = new Map<number, Uint8Array>([
		[0, new Uint8Array(32).fill(1)],
		[7, new Uint8Array(32).fill(2)],
		[4095, new Uint8Array(32).fill(3)]
	]);
	const sealed = await sealHashes(keys, hashes);
	expect(await openHashes(keys, sealed)).toEqual(hashes);
	expect(await openHashes(keys, await sealHashes(keys, new Map()))).toEqual(new Map());
	const other = (await newKeys()).keys;
	await expect(openHashes(other, sealed)).rejects.toThrow();
	const bent = fromBase64(sealed);
	bent[bent.length - 1] ^= 1;
	await expect(openHashes(keys, toBase64(bent))).rejects.toThrow();
	// Not to be taken for a batch's check, nor the other way round.
	await expect(sameCheck(keys, sealed, [new Uint8Array(1)])).rejects.toThrow();
	await expect(openHashes(keys, await sealCheck(keys, [new Uint8Array(1)]))).rejects.toThrow();
});

test('a new recovery key replaces the old one, and the password and the vault key stay (review F2)', async () => {
	const { header, vaultKey, recovery } = await newKeys();
	const next = await newRecovery(header, vaultKey);
	expect(next.recovery).not.toBe(recovery);
	expect(await unlockWithRecovery(next.header, next.recovery)).toEqual(vaultKey);
	await expect(unlockWithRecovery(next.header, recovery)).rejects.toThrow();
	expect(await unlockWithPassword(next.header, 'a long vault password')).toEqual(vaultKey);
});

test('recovery keys survive being written down', () => {
	const key = Uint8Array.from({ length: 32 }, (_, i) => i * 7);
	const shown = encodeRecovery(key);
	expect(shown.replaceAll('-', '')).toHaveLength(52);
	expect(decodeRecovery(shown)).toEqual(key);
	expect(decodeRecovery(shown.replaceAll('0', 'O').replaceAll('1', 'l').toLowerCase())).toEqual(key);
	expect(decodeRecovery(shown.slice(0, -5))).toBeNull();
	expect(decodeRecovery(shown + 'AAAA')).toBeNull();
	expect(decodeRecovery('!!!')).toBeNull();
});

for (const size of [0, 1, CHUNK - 1, CHUNK, CHUNK + 1, 2 * CHUNK + 5]) {
	test(`a file of ${size} bytes comes back as it was`, async () => {
		const { keys } = await newKeys();
		const plain = sample(size);
		const { parts } = await seal(keys, plain);
		const sealed = join(parts);
		expect(sealed.length).toBe(sealedSize(size));
		expect(await open(keys, sealed)).toEqual(plain);
	});
}

test('no plaintext is left in a sealed file, and the same file seals differently', async () => {
	const { keys } = await newKeys();
	const plain = new TextEncoder().encode('needle in the plaintext '.repeat(100));
	const a = join((await seal(keys, plain)).parts);
	const b = join((await seal(keys, plain)).parts);
	expect(Buffer.from(a).includes('needle')).toBe(false);
	expect(Buffer.from(a).equals(Buffer.from(b))).toBe(false);
});

test('any change to a sealed file is noticed', async () => {
	const { keys } = await newKeys();
	const { parts } = await seal(keys, sample(2 * CHUNK + 100));
	const sealed = join(parts);
	const [header, first, second, third] = parts;
	const broken = {
		'a flipped bit in a chunk': (() => {
			const s = sealed.slice();
			s[HEADER_BYTES + 500] ^= 1;
			return s;
		})(),
		'a flipped bit in the wrapped key': (() => {
			const s = sealed.slice();
			s[30] ^= 1;
			return s;
		})(),
		'chunks swapped': join([header, second, first, third]),
		'cut after a whole chunk': join([header, first, second]),
		'a chunk repeated': join([header, first, first, second, third]),
		'the last chunk dropped and the rest kept': join([header, first]),
		'something added': join([header, first, second, third, third])
	};
	for (const [name, s] of Object.entries(broken)) {
		await expect(open(keys, s), name).rejects.toThrow();
	}
});

test('a chunk from another file does not fit, and another vault cannot open it', async () => {
	const { keys } = await newKeys();
	const a = await seal(keys, sample(CHUNK + 10));
	const b = await seal(keys, sample(CHUNK + 10));
	await expect(open(keys, join([a.parts[0], b.parts[1], a.parts[2]]))).rejects.toThrow();
	await expect(open((await newKeys()).keys, join(a.parts))).rejects.toThrow();
});

test('the file ID in the header is what the name says it should be', async () => {
	const { keys } = await newKeys();
	const { fileId, parts } = await seal(keys, sample(10));
	const opened = await openFile(keys, join(parts).slice(0, HEADER_BYTES));
	expect(opened.fileId).toBe(fileId);
});

test('names are sealed and cannot be read or changed', async () => {
	const { keys } = await newKeys();
	const meta = { file_id: 'id', name: 'secret plans.pdf', type: 'application/pdf', size: 5, mtime: 1 };
	const sealed = await sealMeta(keys, meta);
	expect(Buffer.from(sealed, 'base64').includes('secret')).toBe(false);
	expect(await openMeta(keys, sealed)).toEqual(meta);
	const tampered = Buffer.from(sealed, 'base64');
	tampered[20] ^= 1;
	await expect(openMeta(keys, tampered.toString('base64'))).rejects.toThrow();
	await expect(openMeta((await newKeys()).keys, sealed)).rejects.toThrow();
});

test('the real Argon2 settings work and are not weak', async () => {
	expect(defaultKdf.m).toBeGreaterThanOrEqual(65536);
	expect(defaultKdf.t).toBeGreaterThanOrEqual(3);
	const v = await createVault('a long vault password');
	expect(await unlockWithPassword(v.header, 'a long vault password')).toEqual(v.vaultKey);
});

test('an upload can go on from any byte and comes out the same', async () => {
	const { keys } = await newKeys();
	const plain = sample(2 * CHUNK + 777);
	const count = 3;
	const read = async (i: number) => plain.slice(i * CHUNK, (i + 1) * CHUNK) as Uint8Array<ArrayBuffer>;
	const first = await sealFile(keys);
	const whole = await sealedBytes(first, plain.length, read, 0, Number.MAX_SAFE_INTEGER);
	expect(whole.length, 'the server sees a rounded size').toBe(sealedSize(paddedSize(plain.length)));
	const opened = await open(keys, whole);
	expect(opened.subarray(0, plain.length)).toEqual(plain);
	expect(opened.subarray(plain.length).every((b) => b === 0), 'zeros after it, inside the encryption').toBe(true);

	// As after a reload: the same key from the header, cuts anywhere, also inside chunks.
	const again = await resumeSeal(keys, first.header);
	expect(again.fileId).toBe(first.fileId);
	for (const cut of [0, 5, HEADER_BYTES, HEADER_BYTES + 1, HEADER_BYTES + CHUNK + 16, HEADER_BYTES + CHUNK + 20, whole.length - 3]) {
		const rest = await sealedBytes(again, plain.length, read, cut, Number.MAX_SAFE_INTEGER);
		expect(Buffer.compare(Buffer.from(rest), Buffer.from(whole.subarray(cut))), `from ${cut}`).toBe(0);
		const small = await sealedBytes(again, plain.length, read, cut, 1000);
		expect(Buffer.compare(Buffer.from(small), Buffer.from(whole.subarray(cut, cut + 1000))), `1000 from ${cut}`).toBe(0);
	}
	expect(await sealedBytes(again, plain.length, read, whole.length, 100)).toHaveLength(0);
	expect(count).toBe(3);
});

test('sizes are padded as the app pads them, by at most 6.25 %', () => {
	// The same numbers are in mobile/test/vault_test.dart: both must agree, or neither opens the other's.
	const want: [number, number][] = [[0, 256], [1, 256], [255, 256], [256, 256], [257, 272], [1000, 1024], [4097, 4352], [1048575, 1048576], [1048576, 1048576], [1048577, 1081344], [123456789, 123731968], [5368709243, 5435817984]];
	for (const [n, p] of want) expect(paddedSize(n), `${n}`).toBe(p);
	for (let n = 256; n < 50_000_000; n = Math.floor((n * 3) / 2) + 7) {
		expect(paddedSize(n) >= n && paddedSize(n) <= n * 1.0625, `${n}`).toBe(true);
	}
	// Exact up to the largest safe size, against whole-number arithmetic (review F8).
	const exact = (v: bigint) => {
		const l = v < 256n ? 256n : v;
		const e = BigInt(l.toString(2).length - 1);
		const step = 1n << (e - BigInt(e.toString(2).length));
		return ((l + step - 1n) / step) * step;
	};
	for (let e = 8; e <= 52; e++) {
		for (const v of [2 ** e - 1, 2 ** e, 2 ** e + 1, Math.floor(2 ** e * 1.37)]) expect(BigInt(paddedSize(v)), `${v}`).toBe(exact(BigInt(v)));
	}
	// Opened, a sealed size is known for what it is: before padding, after, or neither.
	expect(plainIn(sealedSize(1000), 1000)).toBe(1000);
	expect(plainIn(sealedSize(1024), 1000)).toBe(1024);
	expect(plainIn(sealedSize(1024) + 1, 1000)).toBeNull();
});

test('a check tells whether data is the same, and shows nothing of it', async () => {
	const { keys } = await newKeys();
	const data = [sample(100) as Uint8Array<ArrayBuffer>];
	const check = await sealCheck(keys, data);
	expect(await sameCheck(keys, check, data)).toBe(true);
	expect(await sameCheck(keys, check, [sample(101) as Uint8Array<ArrayBuffer>])).toBe(false);
	expect(check).not.toBe(await sealCheck(keys, data));
	await expect(sameCheck((await newKeys()).keys, check, data)).rejects.toThrow();
});

test('a header with settings that are not whole numbers is refused (review F9)', () => {
	const h = { version: 1, kdf: { m: 65536, t: 3, p: 1 }, salt: '', by_password: '', by_recovery: '' } as const;
	expect(headerIsSafe(h)).toBe(true);
	expect(headerIsSafe({ ...h, kdf: { ...h.kdf, m: '65536' as unknown as number } })).toBe(false);
	expect(headerIsSafe({ ...h, kdf: { ...h.kdf, t: 3.5 } })).toBe(false);
});

test('a header with weakened settings is refused', async () => {
	const { header } = await createVault('a long vault password', kdf);
	const good = { ...header, kdf: defaultKdf };
	expect(headerIsSafe(good)).toBe(true);
	for (const weak of [{ m: 8, t: 3, p: 1 }, { m: 65536, t: 1, p: 1 }, { m: 65536, t: 3, p: 0 }, { m: 2 ** 30, t: 3, p: 1 }, { m: 65536, t: 1e9, p: 1 }]) {
		expect(headerIsSafe({ ...header, kdf: weak }), JSON.stringify(weak)).toBe(false);
	}
	expect(headerIsSafe({ ...good, version: 2 as 1 })).toBe(false);
});

test('a link reads the same as in the app', () => {
	// The same line is in mobile/test/vault_test.dart.
	const line = '#v1.AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8.eyJuIjoiw7Z6ZWwgYWQudHh0IiwidCI6InRleHQvcGxhaW4iLCJzIjoxMn0';
	const key = Uint8Array.from({ length: 32 }, (_, i) => i);
	expect(makeFragment({ key, name: 'özel ad.txt', type: 'text/plain', size: 12 })).toBe(line);
	const read = readFragment(line)!;
	expect([...read.key]).toEqual([...key]);
	expect(read).toMatchObject({ name: 'özel ad.txt', type: 'text/plain', size: 12 });
});

test('an address that is not a whole link is refused', () => {
	const key = Buffer.alloc(32, 1).toString('base64url');
	const meta = (m: unknown) => Buffer.from(JSON.stringify(m)).toString('base64url');
	const good = meta({ n: 'a', t: 'text/plain', s: 1 });
	expect(readFragment(`#v1.${key}.${good}`)).not.toBeNull();
	for (const hash of [
		'',
		'#',
		'#v1',
		`#v1.${key}`,
		`#v2.${key}.${good}`,
		`#v1.${key}.${good}.more`,
		`#v1.${Buffer.alloc(16, 1).toString('base64url')}.${good}`,
		`#v1.${Buffer.alloc(33, 1).toString('base64url')}.${good}`,
		`#v1.${key}.not-json`,
		`#v1.${key}.${meta(null)}`,
		`#v1.${key}.${meta({ n: 'a', t: 'text/plain', s: -1 })}`,
		`#v1.${key}.${meta({ n: 'a', t: 'text/plain', s: 1.5 })}`,
		`#v1.${key}.${meta({ n: 'a', t: 'text/plain', s: '1' })}`,
		`#v1.${key}.${meta({ n: '', t: 'text/plain', s: 1 })}`,
		`#v1.${key}.${meta({ n: 'x'.repeat(1025), t: 'text/plain', s: 1 })}`,
		`#v1.${key}.${meta({ n: 'a', t: 5, s: 1 })}`
	]) {
		expect(readFragment(hash), hash).toBeNull();
	}
});

test('only pictures and films that run nothing are ever shown', () => {
	const name = 'a.txt';
	for (const type of ['image/jpeg', 'image/png', 'image/gif', 'image/webp', 'video/mp4', 'video/webm']) expect(shownType({ name, type })).toBe(type);
	for (const type of ['image/svg+xml', 'text/html', 'application/xhtml+xml', 'application/pdf', 'text/xml', 'image/jpeg; x=1', 'IMAGE/PNG']) expect(shownType({ name, type }), type).toBeNull();
	// A file with no type goes by its name, by the same list.
	expect(shownType({ name: 'IMG_1.PNG', type: '' })).toBe('image/png');
	expect(shownType({ name: 'film.mp4', type: '' })).toBe('video/mp4');
	for (const n of ['page.html', 'a.svg', 'a.png.html', 'png', 'noext', '']) expect(shownType({ name: n, type: '' }), n).toBeNull();
	// A stated type that may not be shown is not saved by a harmless name.
	expect(shownType({ name: 'a.png', type: 'text/html' })).toBeNull();
});

test('a link\'s key opens its own file, whole and unchanged, and nothing else', async () => {
	const { vaultKey } = await createVault('a long vault password', kdf);
	const keys = await vaultKeys(vaultKey);
	const text = Uint8Array.from({ length: CHUNK + 5 }, (_, i) => i % 251);
	const sealedOne = join((await seal(keys, text)).parts);
	const sealedTwo = join((await seal(keys, text)).parts);
	const one = await rawFileKey(keys, sealedOne.slice(0, HEADER_BYTES));
	const two = await rawFileKey(keys, sealedTwo.slice(0, HEADER_BYTES));
	expect([...one.raw]).not.toEqual([...two.raw]);
	const link = { key: one.raw, name: 'a', type: 'text/plain', size: text.length };
	const blob = (b: Uint8Array) => new Blob([b as Uint8Array<ArrayBuffer>]);

	const back = new Uint8Array(await (await openLinked(blob(sealedOne), link, 'text/plain')).arrayBuffer());
	expect(Buffer.compare(back, text)).toBe(0);

	await expect(openLinked(blob(sealedTwo), link, 'text/plain'), 'another file').rejects.toThrow();
	await expect(openLinked(blob(sealedOne.slice(0, -1)), link, 'text/plain'), 'cut short').rejects.toThrow();
	await expect(openLinked(blob(sealedOne), { ...link, size: text.length - 1 }, 'text/plain'), 'another size').rejects.toThrow();
	const changed = sealedOne.slice();
	changed[HEADER_BYTES + 3] ^= 1;
	await expect(openLinked(blob(changed), link, 'text/plain'), 'changed').rejects.toThrow();
	const first = HEADER_BYTES, second = HEADER_BYTES + CHUNK + 16;
	const swapped = new Uint8Array([...sealedOne.slice(0, first), ...sealedOne.slice(second), ...sealedOne.slice(first, second)]);
	await expect(openLinked(blob(swapped), link, 'text/plain'), 'chunks swapped').rejects.toThrow();
});

// Made by the app's own code: mobile/tool/make_drop_fixture_test.dart.
test.describe('dropped by a phone while the vault was locked', () => {
	const place = new URL('../../mobile/test/fixtures/vault/', import.meta.url);
	const fixture = JSON.parse(readFileSync(new URL('dropped.json', place), 'utf8'));
	const vaultJson = JSON.parse(readFileSync(new URL('vault.json', place), 'utf8'));
	const sealed = new Uint8Array(readFileSync(new URL('dropped.kbv', place)));
	const opened = async () => vaultKeys(await unlockWithRecovery(vaultJson.header, vaultJson.recovery));
	const phones = [{ key: fixture.phone, name: 'Pixel' }];
	const flip = (value: string, at: number) => {
		const b = fromBase64(value.slice(DROPPED.length));
		b[at < 0 ? b.length + at : at] ^= 1;
		return DROPPED + toBase64(b);
	};

	test("the web works out the same drop box from the vault key as the app", async () => {
		expect(toBase64(dropBoxPublic(await opened()))).toBe(fixture.box);
	});

	test('a phone given its folders drops only there or below; one without them, anywhere (review F5)', async () => {
		const keys = await opened();
		const given = (folders: string[]) => [{ key: fixture.phone, name: 'Pixel', folders }];
		expect((await openDropped(keys, given(['Backups/Signal']), fixture.meta)).folder).toBe('Backups/Signal');
		expect((await openDropped(keys, given(['Backups']), fixture.meta)).folder).toBe('Backups/Signal');
		expect((await openDropped(keys, given(['']), fixture.meta)).folder).toBe('Backups/Signal');
		await expect(openDropped(keys, given(['Private']), fixture.meta)).rejects.toThrow('outside the folders');
		await expect(openDropped(keys, given(['Backups/Sig']), fixture.meta)).rejects.toThrow('outside the folders');
		await expect(openDropped(keys, given([]), fixture.meta)).rejects.toThrow('outside the folders');
		expect((await openDropped(keys, phones, fixture.meta)).folder).toBe('Backups/Signal'); // an older entry
	});

	test("the app's name opens here, and its file opens with the key in it", async () => {
		const keys = await opened();
		const meta = await openDropped(keys, phones, fixture.meta);
		expect(meta.name).toBe(fixture.name);
		expect(meta.folder).toBe('Backups/Signal');
		const opener = await openFile(keys, sealed.slice(0, HEADER_BYTES), meta.file_key);
		expect(opener.fileId).toBe(meta.file_id);
		expect(sealed.length).toBe(sealedSize(meta.size));
		const plain = await opener.chunk(sealed.slice(HEADER_BYTES), 0, true);
		expect(new TextDecoder().decode(plain)).toBe(fixture.text);
		// Sealed the vault's way it stays the same, and does not need the phone any more.
		expect((await openMeta(keys, await sealMeta(keys, meta))).file_key).toBe(meta.file_key);
	});

	test('without the key of its name the header opens nothing: nothing is wrapped there', async () => {
		await expect(openFile(await opened(), sealed.slice(0, HEADER_BYTES))).rejects.toThrow();
		await expect(rawFileKey(await opened(), sealed.slice(0, HEADER_BYTES))).rejects.toThrow();
	});

	test('a changed bit anywhere is refused', async () => {
		const keys = await opened();
		for (const at of [0, 31, 32, 39, 40, 52, -65, -64, -1]) {
			await expect(openDropped(keys, phones, flip(fixture.meta, at)), `byte ${at}`).rejects.toThrow();
		}
	});

	test('not from a phone on the list, or not for this vault', async () => {
		const keys = await opened();
		await expect(openDropped(keys, [], fixture.meta)).rejects.toThrow();
		await expect(openDropped(keys, [{ key: toBase64(new Uint8Array(32).fill(9)), name: 'other' }], fixture.meta)).rejects.toThrow();
		const other = await vaultKeys(new Uint8Array(32).fill(1));
		await expect(openDropped(other, phones, fixture.meta)).rejects.toThrow();
		await expect(openDropped(keys, phones, 'plain')).rejects.toThrow();
		await expect(openDropped(keys, phones, DROPPED + toBase64(new Uint8Array(50)))).rejects.toThrow();
		// A low order ephemeral key.
		const b = fromBase64(fixture.meta.slice(DROPPED.length));
		b.fill(0, 0, 32);
		await expect(openDropped(keys, phones, DROPPED + toBase64(b))).rejects.toThrow();
	});

	// What a stolen phone could sign: its own key, the vault's box, and whatever it likes in the name.
	const signedBy = async (seed: Uint8Array<ArrayBuffer>, keys: Keys, meta: object) => {
		const box = dropBoxPublic(keys);
		const once = crypto.getRandomValues(new Uint8Array(32));
		const eph = x25519.getPublicKey(once);
		const hkdf = await crypto.subtle.importKey('raw', x25519.getSharedSecret(once, box) as Uint8Array<ArrayBuffer>, 'HKDF', false, ['deriveKey']);
		const label = (s: string) => new TextEncoder().encode(s);
		const key = await crypto.subtle.deriveKey({ name: 'HKDF', hash: 'SHA-256', salt: new Uint8Array([...eph, ...box]), info: label('KBD1 meta') }, hkdf, { name: 'AES-GCM', length: 256 }, false, ['encrypt']);
		const iv = crypto.getRandomValues(new Uint8Array(12));
		const plain = label(JSON.stringify({ file_id: toBase64(new Uint8Array(16)), name: 'a.txt', type: '', size: 1, mtime: 1, file_key: toBase64(new Uint8Array(32)), ...meta }));
		const inside = new Uint8Array([...iv, ...new Uint8Array(await crypto.subtle.encrypt({ name: 'AES-GCM', iv, additionalData: label('KBD1 meta') }, key, plain))]);
		const id = new Uint8Array(await crypto.subtle.digest('SHA-256', ed25519.getPublicKey(seed) as Uint8Array<ArrayBuffer>)).slice(0, 8);
		const signature = ed25519.sign(new Uint8Array([...label('KBD1 meta signature'), ...box, ...eph, ...id, ...inside]), seed);
		return DROPPED + toBase64(new Uint8Array([...eph, ...id, ...inside, ...signature]));
	};

	test('a stolen device does not get out of its folders by a name that leads back up', async () => {
		const keys = await opened();
		const seed = crypto.getRandomValues(new Uint8Array(32));
		const list = [{ key: toBase64(ed25519.getPublicKey(seed)), name: 'Stolen', folders: ['Backups/PC'] }];
		expect((await openDropped(keys, list, await signedBy(seed, keys, { folder: 'Backups/PC/2026..old/...' }))).folder).toBe('Backups/PC/2026..old/...');
		for (const folder of ['Backups/PC/..', 'Backups/PC/../../Private', 'Backups/PC/./x', 'Backups/PC/a/..//b', '../Backups/PC'])
			await expect(openDropped(keys, list, await signedBy(seed, keys, { folder })), folder).rejects.toThrow();
		for (const name of ['..', '.', 'a/b', '', 7]) await expect(openDropped(keys, list, await signedBy(seed, keys, { folder: 'Backups/PC', name })), String(name)).rejects.toThrow();
	});

	test('what a computer dropped opens here, with the list it wrote itself on', async () => {
		const computer = JSON.parse(readFileSync(new URL('dropped-computer.json', place), 'utf8'));
		const file = new Uint8Array(readFileSync(new URL('dropped-computer.kbv', place)));
		const header: Header = JSON.parse(computer.header);
		expect(headerIsSafe(header)).toBe(true);
		expect({ ...header, droppers: undefined, dropper_ids: undefined }).toEqual(vaultJson.header);
		const keys = await vaultKeys(await unlockWithPassword(header, vaultJson.password));
		const list = await openPhones(keys, header.droppers);
		expect(list).toEqual([{ key: computer.computer, name: 'Bilgisayarım', folders: ['Backups/Bilgisayarım/Belgeler'] }]);
		const meta = await openDropped(keys, list, computer.meta);
		expect([meta.name, meta.folder]).toEqual([computer.name, computer.folder]);
		const opener = await openFile(keys, file.slice(0, HEADER_BYTES), meta.file_key);
		expect(opener.fileId).toBe(meta.file_id);
		expect(plainIn(file.length, meta.size)).toBe(paddedSize(meta.size));
		const plain = await opener.chunk(file.slice(HEADER_BYTES), 0, true);
		expect(new TextDecoder().decode(plain.slice(0, meta.size))).toBe(computer.text);
		expect(plain.slice(meta.size).every((b) => b === 0)).toBe(true);
	});

	test('the list of phones is sealed: a server cannot add to it', async () => {
		const keys = await opened();
		const sealedList = await sealPhones(keys, phones);
		expect(await openPhones(keys, sealedList)).toEqual(phones);
		expect(await openPhones(keys, undefined)).toEqual([]);
		await expect(openPhones(keys, btoa(JSON.stringify([{ key: 'AAAA', name: 'server' }])))).rejects.toThrow();
		const other = await vaultKeys(new Uint8Array(32).fill(1));
		await expect(openPhones(other, sealedList)).rejects.toThrow();
	});
});
