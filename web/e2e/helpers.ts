import { ed25519, x25519 } from '@noble/curves/ed25519.js';
import { createCipheriv, createHash, hkdfSync, randomBytes } from 'node:crypto';
import { DROPPED, dropBoxPublic, type Keys } from '../src/lib/vault/crypto.ts';
import { expect, test, type APIRequestContext, type Page } from './test.ts';

/** Signs in. The server takes ten sign-ins a minute for one account from one place, and the tests are all in one: a test that comes
    after many others waits its turn. */
export async function signedIn(request: APIRequestContext, account: { username: string; password: string }, headers?: Record<string, string>) {
	const login = () => request.post('/api/v1/auth/login', { data: { login: account.username, password: account.password }, headers });
	let answer = await login();
	if (answer.status() === 429) test.setTimeout(test.info().timeout + 70_000);
	for (const until = Date.now() + 65_000; answer.status() === 429 && Date.now() < until; answer = await login()) await new Promise((r) => setTimeout(r, 3000));
	expect(answer.status()).toBe(200);
	return answer;
}

// The smallest PDF with real text in a font it does not embed, on n pages.
export function pdf(pages: number): Buffer {
	const objects: string[] = ['<< /Type /Catalog /Pages 2 0 R >>'];
	const kids = Array.from({ length: pages }, (_, i) => `${3 + i * 2} 0 R`).join(' ');
	objects.push(`<< /Type /Pages /Count ${pages} /Kids [${kids}] >>`);
	for (let i = 0; i < pages; i++) {
		objects.push(`<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 400] /Contents ${4 + i * 2} 0 R /Resources << /Font << /F1 << /Type /Font /Subtype /Type1 /BaseFont /Helvetica >> >> >> >>`);
		const text = `BT /F1 40 Tf 20 200 Td (Page ${i + 1}) Tj ET`;
		objects.push(`<< /Length ${text.length} >>\nstream\n${text}\nendstream`);
	}
	let out = '%PDF-1.4\n';
	const offsets = objects.map((o, i) => {
		const at = out.length;
		out += `${i + 1} 0 obj\n${o}\nendobj\n`;
		return at;
	});
	const xref = out.length;
	out += `xref\n0 ${objects.length + 1}\n0000000000 65535 f \n${offsets.map((o) => `${String(o).padStart(10, '0')} 00000 n \n`).join('')}`;
	out += `trailer\n<< /Size ${objects.length + 1} /Root 1 0 R >>\nstartxref\n${xref}\n%%EOF\n`;
	return Buffer.from(out, 'latin1');
}

/** A file dropped into a locked vault, as a phone or a computer does it (ADR 0029). Answers with its number. */
export async function droppedInto(page: Page, keys: Keys, phone: Uint8Array, name: string, content: string, mtime: number, folder: string) {
	const fileKey = randomBytes(32), fileId = randomBytes(16);
	const cipher = createCipheriv('aes-256-gcm', fileKey, Buffer.from([1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0]));
	cipher.setAAD(Buffer.concat([Buffer.from('KBV1'), fileId, Buffer.from([0, 0, 0, 0, 0, 0, 0, 0, 1])]));
	const body = Buffer.concat([Buffer.from('KBV1'), fileId, Buffer.alloc(60), cipher.update(content), cipher.final(), cipher.getAuthTag()]);
	const b64 = (s: string) => Buffer.from(s).toString('base64');
	const home = (await (await page.request.post(`/api/v1/nodes/${(await (await page.request.get('/api/v1/me')).json()).root_id}/children`, { data: { name: 'KeptBox Vault', kind: 'dir', exist_ok: true } })).json()).id;
	const made = await page.request.post('/api/v1/uploads', { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Length': String(body.length), 'Upload-Metadata': `filename ${b64(`${randomBytes(8).toString('hex')}.kbv`)},parent_id ${b64(home)}` } });
	const done = await page.request.patch(made.headers()['location'], { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Offset': '0', 'Content-Type': 'application/offset+octet-stream' }, data: body });
	const node = done.headers()['kept-node-id'];
	const box = dropBoxPublic(keys);
	const ephemeral = x25519.utils.randomSecretKey(), eph = x25519.getPublicKey(ephemeral);
	const shared = x25519.getSharedSecret(ephemeral, box);
	const key = hkdfSync('sha256', shared, Buffer.concat([eph, box]), 'KBD1 meta', 32);
	const nonce = randomBytes(12);
	const c = createCipheriv('aes-256-gcm', Buffer.from(key), nonce);
	c.setAAD(Buffer.from('KBD1 meta'));
	const sealed = Buffer.concat([nonce, c.update(JSON.stringify({ file_id: fileId.toString('base64'), name, type: '', size: Buffer.byteLength(content), mtime, folder, file_key: fileKey.toString('base64') })), c.final(), c.getAuthTag()]);
	const id = createHash('sha256').update(ed25519.getPublicKey(phone)).digest().subarray(0, 8);
	const signature = ed25519.sign(Buffer.concat([Buffer.from('KBD1 meta signature'), box, eph, id, sealed]), phone);
	const meta = DROPPED + Buffer.concat([eph, id, sealed, signature]).toString('base64');
	expect((await page.request.put(`/api/v1/me/vault/items/${node}`, { data: { meta } })).ok()).toBeTruthy();
	return node as string;
}
