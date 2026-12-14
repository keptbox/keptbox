// The web app's own vault code, for proving that the app's matches it.
//   node tool/vault_web.mjs vectors <dir>                  files only the web's code made
//   node tool/vault_web.mjs check <dir>                    opens what the app's code made
//   node tool/vault_web.mjs live-create <server> <user> <password> <vault password>
//   node tool/vault_web.mjs live-check  <server> <user> <password> <vault password>
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import * as v from '../../web/src/lib/vault/crypto.ts';

// Not NFKC on purpose: the ligature and the combining accent must be normalized alike.
export const password = 'ﬁle é şifre 7';
const pattern = (n) => Uint8Array.from({ length: n }, (_, i) => (i * 31 + 7) % 251);
const sizes = { empty: 0, one: 1, chunk: v.CHUNK, more: v.CHUNK + 7 };

async function seal(keys, plain) {
	const s = await v.sealFile(keys);
	const read = async (i) => plain.slice(i * v.CHUNK, (i + 1) * v.CHUNK);
	return { id: s.fileId, bytes: await v.sealedBytes(s, plain.length, read, 0, v.sealedSize(v.paddedSize(plain.length))) };
}

async function vectors(dir) {
	mkdirSync(dir, { recursive: true });
	const made = await v.createVault(password);
	const keys = await v.vaultKeys(made.vaultKey);
	const files = {};
	for (const [name, size] of Object.entries(sizes)) {
		const { id, bytes } = await seal(keys, pattern(size));
		writeFileSync(`${dir}/${name}.kbv`, bytes);
		files[name] = { size, meta: await v.sealMeta(keys, { file_id: id, name: `${name} özel.bin`, type: 'application/octet-stream', size, mtime: 1700000000000 }) };
	}
	writeFileSync(`${dir}/vault.json`, JSON.stringify({ password, header: made.header, recovery: made.recovery, files }, null, 1));
}

function same(a, b, what) {
	if (a.length !== b.length || !v.equalBytes(a, b)) throw new Error(`${what}: not the same bytes`);
}

async function openAll(keys, sealed, meta) {
	const opener = await v.openFile(keys, sealed.slice(0, v.HEADER_BYTES));
	if (opener.fileId !== meta.file_id || v.plainIn(sealed.length, meta.size) === null) throw new Error('does not match its name');
	const parts = [];
	for (const c of v.sealedChunks(sealed.length)) parts.push(await opener.chunk(sealed.slice(c.start, c.end), c.index, c.last));
	const out = new Uint8Array(v.plainIn(sealed.length, meta.size));
	let at = 0;
	for (const p of parts) {
		out.set(p, at);
		at += p.length;
	}
	if (out.subarray(meta.size).some((b) => b !== 0)) throw new Error('padding that is not zeros');
	return out.subarray(0, meta.size);
}

async function check(dir) {
	const made = JSON.parse(readFileSync(`${dir}/dart.json`, 'utf8'));
	const keys = await v.vaultKeys(await v.unlockWithPassword(made.header, made.password));
	for (const f of made.files) {
		const meta = await v.openMeta(keys, f.meta);
		same(await openAll(keys, new Uint8Array(readFileSync(`${dir}/${f.file}`)), meta), pattern(meta.size), meta.name);
		console.log(`web opened ${meta.name}: ${meta.size} bytes`);
	}
}

async function signIn(server, login, pw) {
	const res = await fetch(`${server}/api/v1/auth/login`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ login, password: pw }) });
	if (!res.ok) throw new Error(`sign-in: ${res.status}`);
	const token = /kept_session=([^;]+)/.exec(res.headers.get('set-cookie'))[1];
	const call = async (path, init = {}) => {
		const r = await fetch(`${server}/api/v1${path}`, { ...init, headers: { Authorization: `Bearer ${token}`, ...init.headers } });
		if (!r.ok) throw new Error(`${path}: ${r.status} ${await r.text()}`);
		return r;
	};
	call.bearer = `Bearer ${token}`;
	return call;
}

async function liveCreate(server, login, pw, vaultPassword) {
	const call = await signIn(server, login, pw);
	const me = await (await call('/me')).json();
	const json = { 'Content-Type': 'application/json' };
	const made = await v.createVault(vaultPassword);
	await call('/me/vault', { method: 'PUT', headers: json, body: JSON.stringify({ header: JSON.stringify(made.header), revision: 0 }) });
	const keys = await v.vaultKeys(made.vaultKey);
	const folder = await (await call(`/nodes/${me.root_id ?? me.user.root_id}/children`, { method: 'POST', headers: json, body: JSON.stringify({ name: 'KeptBox Vault', kind: 'dir', exist_ok: true }) })).json();
	const plain = pattern(v.CHUNK + 7);
	const { id, bytes } = await seal(keys, plain);
	const b64 = (s) => Buffer.from(s).toString('base64');
	const created = await call('/uploads', { method: 'POST', headers: { 'Tus-Resumable': '1.0.0', 'Upload-Length': `${bytes.length}`, 'Upload-Metadata': `filename ${b64('web.kbv')},parent_id ${b64(folder.id)}` } });
	const done = await fetch(`${server}${created.headers.get('location')}`, { method: 'PATCH', body: bytes, headers: { Authorization: call.bearer, 'Tus-Resumable': '1.0.0', 'Upload-Offset': '0', 'Content-Type': 'application/offset+octet-stream' } });
	const node = done.headers.get('kept-node-id');
	if (!node) throw new Error(`upload: ${done.status}`);
	await call(`/me/vault/items/${node}`, { method: 'PUT', headers: json, body: JSON.stringify({ meta: await v.sealMeta(keys, { file_id: id, name: 'from the web.bin', type: '', size: plain.length, mtime: 1700000000000 }) }) });
	console.log('web made the vault and put one file in it');
}

async function liveCheck(server, login, pw, vaultPassword) {
	const call = await signIn(server, login, pw);
	const header = JSON.parse((await (await call('/me/vault')).json()).header);
	const keys = await v.vaultKeys(await v.unlockWithPassword(header, vaultPassword));
	const items = (await (await call('/me/vault/items')).json()).items;
	let found = 0;
	for (const item of items) {
		const meta = await v.openMeta(keys, item.meta);
		const sealed = new Uint8Array(await (await call(`/nodes/${item.id}/content?download=1`)).arrayBuffer());
		same(await openAll(keys, sealed, meta), pattern(meta.size), meta.name);
		console.log(`web opened ${meta.name}: ${meta.size} bytes`);
		if (meta.name === 'from the phone.bin') found++;
	}
	if (found !== 1) throw new Error("the phone's file is not in the vault");
}

// A vault the app made: the web's own code must open it with the password and the recovery key.
async function checkMade(dir) {
	const made = JSON.parse(readFileSync(`${dir}/made-here.json`, 'utf8'));
	const want = Buffer.from(made.key, 'base64').toString('hex');
	const byPassword = Buffer.from(await v.unlockWithPassword(made.header, password)).toString('hex');
	const byRecovery = Buffer.from(await v.unlockWithRecovery(made.header, made.recovery)).toString('hex');
	if (byPassword !== want || byRecovery !== want || !v.headerIsSafe(made.header)) throw new Error('the web opens it differently');
	console.log('the web opens a vault made by the app');
}

const [mode, ...args] = process.argv.slice(2);
if (mode === 'vectors') await vectors(args[0]);
else if (mode === 'check') await check(args[0]);
else if (mode === 'check-made') await checkMade(args[0]);
else if (mode === 'live-create') await liveCreate(...args);
else if (mode === 'live-check') await liveCheck(...args);
else throw new Error('vectors, check, live-create or live-check');
