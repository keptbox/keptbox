import { expect, test, type Page } from './test.ts';
import { ed25519, x25519 } from '@noble/curves/ed25519.js';
import { createCipheriv, createHash, hkdfSync, randomBytes } from 'node:crypto';
import { mkdtempSync, readdirSync, readFileSync, utimesSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { pdf, signedIn } from './helpers.ts';
import { DROPPED, dropBoxPublic, sealMeta, sealPhones, unlockWithRecovery, vaultKeys, type Keys } from '../src/lib/vault/crypto.ts';

// The whole vault in a real browser against a real server: what the server ends
// up holding must never contain the file's text or name.
test.describe.configure({ mode: 'serial', timeout: 120_000 });

const account = { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' };
const secretText = 'the-launch-code-is-swordfish';
const secretName = 'plans-for-the-moon.txt';

let page: Page;
let recovery = '';

test.beforeAll(async ({ browser }) => {
	page = await browser.newPage();
	await page.request.post('/api/v1/setup', { data: account }); // refused once set up
	await signedIn(page.request, account);
});

test.afterAll(() => page.close());

const row = (name: string) => page.getByRole('row').filter({ has: page.getByText(name, { exact: true }) });

async function act(name: string, item: string) {
	await row(name).getByRole('button', { name: /More actions/ }).click();
	await page.getByRole('menuitem', { name: item }).click();
}

async function downloaded() {
	const [d] = await Promise.all([page.waitForEvent('download'), act(secretName, 'Download')]);
	return { name: d.suggestedFilename(), text: readFileSync(await d.path(), 'utf8') };
}

test('creating a vault shows the recovery key once', async () => {
	await page.goto('/vault');
	await page.getByLabel('Vault password', { exact: true }).fill('a long vault password');
	await page.getByLabel('Repeat the vault password').fill('not the same password');
	await page.getByRole('checkbox', { name: /I understand/ }).check();
	await page.getByRole('button', { name: 'Create the vault' }).click();
	await expect(page.getByRole('alert')).toHaveText('The two passwords are not the same.');
	await page.getByLabel('Repeat the vault password').fill('a long vault password');
	await page.getByRole('button', { name: 'Create the vault' }).click();

	const key = page.getByTestId('recovery-key');
	await expect(key).toBeVisible({ timeout: 60_000 });
	recovery = (await key.textContent()) ?? '';
	expect(recovery.replaceAll('-', '')).toHaveLength(52);
	await page.getByRole('button', { name: 'Copy' }).click();
	await expect(page.getByRole('button', { name: 'Copied' })).toBeVisible(); // the button answers on itself
	await expect(page.getByRole('button', { name: 'Continue' })).toBeDisabled();
	await page.getByRole('checkbox', { name: 'I have saved it' }).check();
	await page.getByRole('button', { name: 'Continue' }).click();
	await expect(page.getByText('Nothing in the vault yet.')).toBeVisible();
});

test('a file comes back as it went in', async () => {
	await page.getByLabel('Add to the vault').setInputFiles([{ name: secretName, mimeType: 'text/plain', buffer: Buffer.from(secretText) }]);
	await expect(page.getByText(secretName)).toBeVisible();
	expect(await downloaded()).toEqual({ name: secretName, text: secretText });
});

test('the server holds only ciphertext, and no name', async () => {
	const root = await (await page.request.get('/api/v1/me')).json();
	const list = await (await page.request.get(`/api/v1/nodes/${root.root_id}/children`)).json();
	expect(list.items.map((n: { name: string }) => n.name)).not.toContain('KeptBox Vault'); // not among My files
	const items = (await (await page.request.get('/api/v1/me/vault/items')).json()).items;
	expect(items).toHaveLength(1);
	const inside = [await (await page.request.get(`/api/v1/nodes/${items[0].id}`)).json()];
	expect(inside[0].name).toMatch(/^[0-9a-f-]+\.kbv$/);
	const body = await (await page.request.get(`/api/v1/nodes/${inside[0].id}/content`)).body();
	expect(body.includes(secretText)).toBe(false);
	expect(body.subarray(0, 4).toString()).toBe('KBV1');

	// Everything on disk, database and its write-ahead log included.
	const walk = (dir: string): string[] => readdirSync(dir, { withFileTypes: true }).flatMap((e) => (e.isDirectory() ? walk(join(dir, e.name)) : [join(dir, e.name)]));
	const search = await (await page.request.get(`/api/v1/search?q=swordfish`)).json();
	expect(search.items.length + search.inside.length).toBe(0);
	for (const path of walk('../.e2e-data')) {
		const data = readFileSync(path);
		expect(data.includes(secretText), path).toBe(false);
		expect(data.includes(secretName), path).toBe(false);
		expect(data.includes('a long vault password'), path).toBe(false);
		expect(data.includes(recovery), path).toBe(false);
	}
});

test('a reload locks it, and only the password opens it', async () => {
	await page.reload();
	await expect(page.getByLabel('Vault password', { exact: true })).toBeVisible();
	await expect(page.getByText(secretName)).toHaveCount(0);
	await page.getByLabel('Vault password', { exact: true }).fill('the wrong password');
	await page.getByRole('button', { name: 'Open the vault' }).click();
	await expect(page.getByRole('alert')).toHaveText('Wrong vault password', { timeout: 60_000 });
	await page.getByLabel('Vault password', { exact: true }).fill('a long vault password');
	await page.getByRole('button', { name: 'Open the vault' }).click();
	await expect(page.getByText(secretName)).toBeVisible({ timeout: 60_000 });
});

test('a changed file is refused, not shown', async () => {
	const list = await (await page.request.get('/api/v1/me/vault/items')).json();
	const id = list.items[0].id;
	const sealed = await (await page.request.get(`/api/v1/nodes/${id}/content`)).body();
	sealed[sealed.length - 1] ^= 1;
	await page.route(`**/api/v1/nodes/${id}/content*`, (route) => route.fulfill({ body: sealed, contentType: 'application/octet-stream' }));
	await act(secretName, 'Download');
	await expect(page.getByText('This file could not be decrypted.')).toBeVisible();
	// Opening it fails the same way: nothing of a changed file is shown.
	await row(secretName).click();
	await expect(page.getByRole('dialog', { name: secretName }).getByRole('paragraph').filter({ hasText: 'This file could not be decrypted.' })).toBeVisible(); // the viewer's, the toast says it too
	await expect(page.getByRole('dialog', { name: secretName }).getByText(secretText)).toHaveCount(0);
	await page.keyboard.press('Escape');
	await page.unroute(`**/api/v1/nodes/${id}/content*`);
});

test('the server cannot swap the contents of two files', async () => {
	await page.getByLabel('Add to the vault').setInputFiles([{ name: 'other.txt', mimeType: 'text/plain', buffer: Buffer.from(secretText.replace('s', 'z')) }]);
	await expect(row('other.txt')).toBeVisible(); // the name alone shows while it uploads
	const items = (await (await page.request.get('/api/v1/me/vault/items')).json()).items;
	const [newer, older] = items;
	const swapped = await (await page.request.get(`/api/v1/nodes/${newer.id}/content`)).body();
	await page.route(`**/api/v1/nodes/${older.id}/content*`, (route) => route.fulfill({ body: swapped, contentType: 'application/octet-stream' }));
	await page.reload();
	await page.getByLabel('Vault password', { exact: true }).fill('a long vault password');
	await page.getByRole('button', { name: 'Open the vault' }).click();
	await expect(row(secretName)).toBeVisible({ timeout: 60_000 });
	await act(secretName, 'Download');
	await expect(page.getByText('This file could not be decrypted.')).toBeVisible();
	await page.unroute(`**/api/v1/nodes/${older.id}/content*`);
});

test('the recovery key opens it and sets a new password', async () => {
	await page.getByRole('button', { name: 'Lock' }).click();
	await page.getByRole('button', { name: /Use the recovery key/ }).click();
	await page.getByLabel('Recovery key').fill('0000-0000');
	await page.getByLabel('New vault password').fill('a brand new password');
	await page.getByRole('button', { name: 'Open the vault' }).click();
	await expect(page.getByText('This recovery key does not open the vault.')).toBeVisible();
	await page.getByLabel('Recovery key').fill(recovery);
	await page.getByLabel('New vault password').fill('a brand new password');
	await page.getByRole('button', { name: 'Open the vault' }).click();
	await expect(page.getByText(secretName)).toBeVisible({ timeout: 60_000 });
	expect((await downloaded()).text).toBe(secretText);

	await page.reload();
	await page.getByLabel('Vault password', { exact: true }).fill('a brand new password');
	await page.getByRole('button', { name: 'Open the vault' }).click();
	await expect(page.getByText(secretName)).toBeVisible({ timeout: 60_000 });
});

test('a new recovery key is shown once, and the old one opens nothing (review F2)', async () => {
	await page.getByRole('button', { name: 'New recovery key' }).click();
	await page.getByRole('button', { name: 'Make a new key' }).click();
	const key = page.getByTestId('recovery-key');
	await expect(key).toBeVisible({ timeout: 30_000 });
	const fresh = (await key.textContent()) ?? '';
	expect(fresh).not.toBe(recovery);
	await page.getByRole('checkbox', { name: 'I have saved it' }).check();
	await page.getByRole('button', { name: 'Continue' }).click();
	await expect(page.getByText(secretName)).toBeVisible();

	await page.getByRole('button', { name: 'Lock' }).click();
	await page.getByRole('button', { name: /Use the recovery key/ }).click();
	await page.getByLabel('Recovery key').fill(recovery);
	await page.getByLabel('New vault password').fill('a brand new password');
	await page.getByRole('button', { name: 'Open the vault' }).click();
	await expect(page.getByText('This recovery key does not open the vault.')).toBeVisible({ timeout: 60_000 });
	await page.getByLabel('Recovery key').fill(fresh);
	await page.getByLabel('New vault password').fill('a brand new password');
	await page.getByRole('button', { name: 'Open the vault' }).click();
	await expect(page.getByText(secretName)).toBeVisible({ timeout: 60_000 });
	recovery = fresh;
});

test('a server offering an older vault than this browser saw is said, and can be taken (review F10)', async () => {
	await page.route('**/api/v1/me/vault', async (route) => {
		if (route.request().method() !== 'GET') return route.continue();
		const real = await route.fetch();
		const body = await real.json();
		return route.fulfill({ response: real, json: { ...body, revision: body.revision - 1 } });
	});
	await page.reload();
	await expect(page.locator('[data-older-header]')).toContainText('older than the one this browser saw');
	await page.getByRole('button', { name: 'I know why, carry on' }).click();
	await expect(page.locator('[data-older-header]')).toHaveCount(0);
	await page.unroute('**/api/v1/me/vault');
	await page.reload();
	await expect(page.getByLabel('Vault password', { exact: true })).toBeVisible();
	await expect(page.locator('[data-older-header]')).toHaveCount(0); // newer again: nothing to say
	await page.getByLabel('Vault password', { exact: true }).fill('a brand new password');
	await page.getByRole('button', { name: 'Open the vault' }).click();
	await expect(page.getByText(secretName)).toBeVisible({ timeout: 60_000 });
});

test('an old header with a higher number on it is said too', async () => {
	const now = await (await page.request.get('/api/v1/me/vault')).json();
	let offer = { header: JSON.stringify({ ...JSON.parse(now.header), changed: 1 }), revision: now.revision + 1 };
	await page.route('**/api/v1/me/vault', async (route) => {
		if (route.request().method() !== 'GET') return route.continue();
		const real = await route.fetch();
		return route.fulfill({ response: real, json: { ...(await real.json()), ...offer } });
	});
	await page.reload();
	await expect(page.getByLabel('Vault password', { exact: true })).toBeVisible();
	await expect(page.locator('[data-older-header]')).toHaveCount(0); // a new one
	offer = { header: now.header, revision: 999 };
	await page.reload();
	await expect(page.locator('[data-older-header]')).toContainText('older than the one this browser saw');
	await page.unroute('**/api/v1/me/vault');
	await page.reload();
	await page.getByRole('button', { name: 'I know why, carry on' }).click();
	await page.getByLabel('Vault password', { exact: true }).fill('a brand new password');
	await page.getByRole('button', { name: 'Open the vault' }).click();
	await expect(page.getByText(secretName)).toBeVisible({ timeout: 60_000 });
});

test('an open vault never goes back to an older header: a phone taken off the list stays off it', async () => {
	const now = async () => (await page.request.get('/api/v1/me/vault')).json() as Promise<{ header: string; revision: number }>;
	const { header, revision } = await now();
	const keys = await vaultKeys(await unlockWithRecovery(JSON.parse(header), recovery));
	const phone = (name: string) => ({ key: randomBytes(32).toString('base64'), name });
	const droppers = await sealPhones(keys, [phone('Stolen'), phone('Mine')]);
	const withStolen = JSON.stringify({ ...JSON.parse(header), droppers });
	expect((await page.request.put('/api/v1/me/vault', { data: { header: withStolen, revision } })).ok()).toBeTruthy();
	await page.reload();
	await page.getByLabel('Vault password', { exact: true }).fill('a brand new password');
	await page.getByRole('button', { name: 'Open the vault' }).click();
	const phones = page.getByRole('button', { name: 'Phones' });
	const stop = async (name: string) => {
		await phones.click();
		await page.getByRole('menuitem', { name: new RegExp(name) }).click();
		await page.getByRole('dialog').getByRole('button', { name: 'Stop' }).click();
	};
	await expect(phones).toBeVisible({ timeout: 60_000 });
	const old = await now();
	await stop('Stolen');
	await expect.poll(async () => (await now()).revision).toBeGreaterThan(old.revision);
	const without = await now();

	for (const as of [old.revision, without.revision + 5]) { // as it was, or with a higher number on it
		await page.route('**/api/v1/me/vault', (route) => (route.request().method() === 'GET' ? route.fulfill({ json: { ...old, revision: as } }) : route.continue()));
		await stop('Mine');
		await expect(page.getByText('This vault looks changed on the server')).toBeVisible();
		await page.unroute('**/api/v1/me/vault');
		await phones.click();
		await expect(page.getByRole('menuitem', { name: /Mine/ })).toBeVisible();
		await expect(page.getByRole('menuitem', { name: /Stolen/ })).toHaveCount(0);
		await page.keyboard.press('Escape');
		await expect(page.getByText('This vault looks changed on the server')).toHaveCount(0, { timeout: 30_000 });
	}
	expect((await now()).header).toBe(without.header); // nothing old was written back as new
	await stop('Mine'); // and from what the server has, it goes on
	await expect(phones).toHaveCount(0);
});

test('a file can be renamed, and deleted for good, not left in the trash', async () => {
	await act(secretName, 'Rename');
	await page.getByRole('dialog').getByRole('textbox').fill('renamed.txt');
	await page.getByRole('dialog').getByRole('button', { name: 'Rename' }).click();
	await expect(page.getByText('renamed.txt')).toBeVisible();
	const trashed = async () => (await (await page.request.get('/api/v1/trash')).json()).items.length;
	const before = await trashed();
	await act('renamed.txt', 'Delete for good');
	await page.getByRole('dialog').getByRole('button', { name: 'Delete for good' }).click();
	await expect(page.getByText('renamed.txt')).toHaveCount(0);
	await expect.poll(trashed).toBe(before);
	await expect(page.getByText('other.txt')).toBeVisible();
});

// Real files, so that they keep their date across attempts, as a person's do.
const dir = mkdtempSync(join(tmpdir(), 'vault-e2e-'));
const big = (name: string, bytes: Buffer) => {
	const path = join(dir, name);
	writeFileSync(path, bytes);
	return path;
};
const sum = (b: Buffer | string) => createHash('sha256').update(b).digest('hex');

async function fetched(name: string) {
	const [d] = await Promise.all([page.waitForEvent('download'), act(name, 'Download')]);
	return sum(readFileSync(await d.path()));
}

function countPosts() {
	const seen = { posts: 0 };
	page.on('request', (r) => {
		if (r.method() === 'POST' && r.url().endsWith('/api/v1/uploads')) seen.posts++;
	});
	return seen;
}

test('an upload survives a broken connection and a server that kept only part', async () => {
	const bytes = randomBytes(10 * 1024 * 1024 + 123);
	const path = big('flaky.bin', bytes);
	const seen = countPosts();
	let patches = 0;
	await page.route('**/api/v1/uploads/*', async (route) => {
		if (route.request().method() !== 'PATCH') return route.continue();
		patches++;
		if (patches === 1) return route.continue({ postData: route.request().postDataBuffer()!.subarray(0, 1_500_123) }); // cut inside a chunk
		if (patches === 2) return route.abort('connectionreset');
		return route.continue();
	});
	await page.getByLabel('Add to the vault').setInputFiles(path);
	await expect(row('flaky.bin')).toBeVisible({ timeout: 30_000 });
	await page.unroute('**/api/v1/uploads/*');
	expect(patches).toBeGreaterThan(2);
	expect(seen.posts).toBe(1);
	expect(await fetched('flaky.bin')).toBe(sum(bytes));
});

test('an upload goes on after a reload, and leaves no name in the browser', async () => {
	const bytes = randomBytes(10 * 1024 * 1024);
	const path = big('interrupted.bin', bytes);
	const seen = countPosts();
	let patches = 0;
	await page.route('**/api/v1/uploads/*', (route) => {
		if (route.request().method() !== 'PATCH') return route.continue();
		return ++patches === 1 ? route.continue() : route.abort('connectionreset');
	});
	await page.getByLabel('Add to the vault').setInputFiles(path);
	await expect.poll(() => patches, { timeout: 20_000 }).toBeGreaterThan(1);
	await page.unroute('**/api/v1/uploads/*');
	const stored = await page.evaluate(() => JSON.stringify({ ...localStorage }));
	expect(stored).not.toContain('interrupted');

	page.once('dialog', (d) => d.accept()); // the warning about leaving
	await page.reload();
	await page.getByLabel('Vault password', { exact: true }).fill('a brand new password');
	await page.getByRole('button', { name: 'Open the vault' }).click();
	await expect(page.getByText('1 uploads were interrupted')).toBeVisible({ timeout: 60_000 });
	await page.getByLabel('Add to the vault').setInputFiles(path);
	await expect(row('interrupted.bin')).toBeVisible({ timeout: 30_000 });
	expect(seen.posts).toBe(1); // the same upload, not a new one
	expect(await fetched('interrupted.bin')).toBe(sum(bytes));
});

test('a file changed since it was interrupted starts over with a new key', async () => {
	const first = randomBytes(10 * 1024 * 1024);
	const path = big('changed.bin', first);
	const date = new Date('2026-01-02T03:04:05Z'); // whole seconds: no rounding between tools
	utimesSync(path, date, date);
	const seen = countPosts();
	let patches = 0;
	await page.route('**/api/v1/uploads/*', (route) => {
		if (route.request().method() !== 'PATCH') return route.continue();
		return ++patches === 1 ? route.continue() : route.abort('connectionreset');
	});
	await page.getByLabel('Add to the vault').setInputFiles(path);
	await expect.poll(() => patches, { timeout: 20_000 }).toBeGreaterThan(1);
	await page.unroute('**/api/v1/uploads/*');
	page.once('dialog', (d) => d.accept());
	await page.reload();
	await page.getByLabel('Vault password', { exact: true }).fill('a brand new password');
	await page.getByRole('button', { name: 'Open the vault' }).click();
	await expect(page.getByText('1 uploads were interrupted')).toBeVisible({ timeout: 60_000 });

	// Same name, size and date: only its contents tell.
	const second = randomBytes(first.length);
	writeFileSync(path, second);
	utimesSync(path, date, date);
	await page.getByLabel('Add to the vault').setInputFiles(path);
	await expect(row('changed.bin')).toBeVisible({ timeout: 30_000 });
	expect(seen.posts).toBe(2);
	expect(await fetched('changed.bin')).toBe(sum(second));
});

test('a server that names an earlier offset after a reload gets no chunk sealed twice from changed bytes (review F3)', async () => {
	const first = randomBytes(20 * 1024 * 1024); // three batches
	const path = big('earlier.bin', first);
	const date = new Date('2026-01-03T03:04:05Z');
	utimesSync(path, date, date);
	const seen = countPosts();
	let patches = 0;
	await page.route('**/api/v1/uploads/*', (route) => {
		if (route.request().method() !== 'PATCH') return route.continue();
		return ++patches <= 2 ? route.continue() : route.abort('connectionreset');
	});
	await page.getByLabel('Add to the vault').setInputFiles(path);
	await expect.poll(() => patches, { timeout: 30_000 }).toBeGreaterThan(2);
	await page.unroute('**/api/v1/uploads/*');
	page.once('dialog', (d) => d.accept());
	await page.reload();
	await page.getByLabel('Vault password', { exact: true }).fill('a brand new password');
	await page.getByRole('button', { name: 'Open the vault' }).click();
	await expect(page.getByText('1 uploads were interrupted')).toBeVisible({ timeout: 60_000 });

	// Only the first chunk changes: the last batch sent is as it was. The server then says it has
	// nothing, so the first chunk would be sealed again, from other bytes, under the same key.
	const second = Buffer.from(first);
	second.fill(7, 0, 4096);
	writeFileSync(path, second);
	utimesSync(path, date, date);
	let heads = 0;
	await page.route('**/api/v1/uploads/*', (route) => {
		if (route.request().method() !== 'HEAD' || ++heads > 1) return route.continue();
		return route.fulfill({ status: 200, headers: { 'Tus-Resumable': '1.0.0', 'Upload-Offset': '0' } });
	});
	await page.getByLabel('Add to the vault').setInputFiles(path);
	await expect(row('earlier.bin')).toBeVisible({ timeout: 60_000 });
	await page.unroute('**/api/v1/uploads/*');
	expect(heads).toBeGreaterThan(0);
	expect(seen.posts).toBe(2); // started over, with a new key
	expect(await fetched('earlier.bin')).toBe(sum(second));
});

test('with no room in the browser to note what was sealed, nothing half sent is taken up again', async () => {
	const first = randomBytes(20 * 1024 * 1024);
	const path = big('no-room.bin', first);
	const date = new Date('2026-01-04T03:04:05Z');
	utimesSync(path, date, date);
	const seen = countPosts();
	// Full as soon as the upload has been noted, before any of its pieces are.
	await page.evaluate(() => {
		const set = Storage.prototype.setItem;
		let notes = 0;
		Storage.prototype.setItem = function (k: string, v: string) {
			if (k.includes('vault') && v.length > 2 && ++notes > 1) throw new DOMException('full', 'QuotaExceededError');
			set.call(this, k, v);
		};
	});
	let patches = 0;
	await page.route('**/api/v1/uploads/*', (route) => {
		if (route.request().method() !== 'PATCH') return route.continue();
		return ++patches <= 1 ? route.continue() : route.abort('connectionreset');
	});
	await page.getByLabel('Add to the vault').setInputFiles(path);
	await expect.poll(() => patches, { timeout: 30_000 }).toBeGreaterThan(1);
	await page.unroute('**/api/v1/uploads/*');
	page.once('dialog', (d) => d.accept());
	await page.reload();
	await page.getByLabel('Vault password', { exact: true }).fill('a brand new password');
	await page.getByRole('button', { name: 'Open the vault' }).click();
	await expect(page.getByRole('button', { name: 'Open the vault' })).toHaveCount(0, { timeout: 60_000 });

	const second = Buffer.from(first);
	second.fill(7, 0, 4096);
	writeFileSync(path, second);
	utimesSync(path, date, date);
	let heads = 0;
	await page.route('**/api/v1/uploads/*', (route) => {
		if (route.request().method() !== 'HEAD' || ++heads > 1) return route.continue();
		return route.fulfill({ status: 200, headers: { 'Tus-Resumable': '1.0.0', 'Upload-Offset': '0' } });
	});
	await page.getByLabel('Add to the vault').setInputFiles(path);
	await expect(row('no-room.bin')).toBeVisible({ timeout: 60_000 });
	await page.unroute('**/api/v1/uploads/*');
	expect(seen.posts).toBe(2); // a new upload, with a new key
	expect(await fetched('no-room.bin')).toBe(sum(second));
});

test('an upload can be cancelled', async () => {
	await page.route('**/api/v1/uploads/*', (route) => (route.request().method() === 'PATCH' ? route.abort('connectionreset') : route.continue()));
	await page.getByLabel('Add to the vault').setInputFiles(big('never.bin', randomBytes(1000)));
	// In the tray at the foot, as My files' uploads, not above the search (K915).
	const region = page.getByRole('region', { name: 'Vault' });
	await region.dispatchEvent('dragenter');
	await expect(page.locator('[data-drop]')).toBeVisible(); // over the list, not under it
	expect((await page.locator('[data-drop]').boundingBox())!.y).toBeLessThan((await region.boundingBox())!.y + 20);
	await region.dispatchEvent('dragleave');
	await expect(page.locator('[data-drop]')).toHaveCount(0);
	const tray = page.getByRole('list', { name: 'Uploads' });
	expect((await tray.boundingBox())!.y).toBeGreaterThan(page.viewportSize()!.height / 2);
	await page.getByRole('button', { name: 'Cancel never.bin' }).click();
	await expect(page.getByRole('button', { name: 'Cancel never.bin' })).toHaveCount(0);
	await page.unroute('**/api/v1/uploads/*');
	await expect(row('never.bin')).toHaveCount(0);
	await expect
		.poll(() => page.evaluate(() => Object.entries(localStorage).filter(([k]) => k.startsWith('kept-vault-uploads')).map(([, v]) => JSON.parse(v as string).length)))
		.toEqual([0]);
});

test('a download survives a broken connection', async () => {
	const bytes = randomBytes(9 * 1024 * 1024);
	await page.getByLabel('Add to the vault').setInputFiles(big('fetched.bin', bytes));
	await expect(row('fetched.bin')).toBeVisible({ timeout: 30_000 });
	let gets = 0;
	await page.route('**/api/v1/nodes/*/content*', (route) => (++gets === 2 ? route.abort('connectionreset') : route.continue()));
	expect(await fetched('fetched.bin')).toBe(sum(bytes));
	await page.unroute('**/api/v1/nodes/*/content*');
	expect(gets).toBeGreaterThan(2);
});

test('interrupted uploads can be given up', async () => {
	const path = big('abandoned.bin', randomBytes(10 * 1024 * 1024));
	let patches = 0;
	await page.route('**/api/v1/uploads/*', (route) => {
		if (route.request().method() !== 'PATCH') return route.continue();
		return ++patches === 1 ? route.continue() : route.abort('connectionreset');
	});
	await page.getByLabel('Add to the vault').setInputFiles(path);
	await expect.poll(() => patches, { timeout: 20_000 }).toBeGreaterThan(1);
	await page.unroute('**/api/v1/uploads/*');
	page.once('dialog', (d) => d.accept());
	await page.reload();
	await page.getByLabel('Vault password', { exact: true }).fill('a brand new password');
	await page.getByRole('button', { name: 'Open the vault' }).click();
	const note = page.getByText('1 uploads were interrupted');
	await expect(note).toBeVisible({ timeout: 60_000 });
	await page.getByRole('status').getByRole('button', { name: 'Cancel' }).click();
	await expect(note).toHaveCount(0);
});

// A red square, as a real PNG.
const picture = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAoAAAAKCAIAAAACUFjqAAAAEklEQVR4nGP8z4APMOGVHbHSAEEsAROxCnMTAAAAAElFTkSuQmCC', 'base64');

test('opened, it works like any other folder, and what is decrypted stays in the tab', async () => {
	const told: string[] = [];
	page.on('request', (r) => {
		if (r.method() !== 'GET' && /thumbnail/.test(r.url())) told.push(r.url());
	});
	await page.getByLabel('Add to the vault').setInputFiles([
		{ name: 'holiday.png', mimeType: 'image/png', buffer: picture },
		{ name: 'notes.txt', mimeType: 'text/plain', buffer: Buffer.from('dear diary') }
	]);
	await expect(row('notes.txt')).toBeVisible({ timeout: 30_000 });

	// A small picture in the list, from an address that exists in this tab only.
	const small = row('holiday.png').locator('img');
	await expect(small).toHaveAttribute('src', /^blob:/, { timeout: 30_000 });

	// The pictures can be seen, the text read.
	await row('holiday.png').click();
	const viewer = page.getByRole('dialog', { name: 'holiday.png' });
	await expect(viewer.getByRole('img', { name: 'holiday.png' })).toBeVisible();
	expect(await viewer.getByRole('img', { name: 'holiday.png' }).evaluate((i: HTMLImageElement) => i.naturalWidth)).toBe(10);
	await page.keyboard.press('Escape');
	await row('notes.txt').click();
	await expect(page.getByRole('dialog', { name: 'notes.txt' }).getByText('dear diary')).toBeVisible();
	await page.keyboard.press('Escape');

	// List and grid, like everywhere.
	await page.getByRole('button', { name: 'Grid view' }).click();
	await expect(page.getByRole('gridcell').filter({ hasText: 'holiday.png' }).locator('img')).toHaveAttribute('src', /^blob:/, { timeout: 30_000 });
	await page.getByRole('button', { name: 'List view' }).click();

	// Selecting many.
	await row('notes.txt').click({ modifiers: ['Control'] });
	await row('holiday.png').click({ modifiers: ['Control'] });
	await expect(page.getByRole('toolbar', { name: 'Selection' })).toContainText('2 selected');
	await page.getByRole('button', { name: 'Clear selection' }).click();

	// Locking takes it all away: the address of the picture no longer works. Tried as
	// a picture, because the CSP refuses fetch for such addresses whether they work or not.
	const loads = (url: string | null) =>
		page.evaluate(
			(address) =>
				new Promise<boolean>((resolve) => {
					const image = new Image();
					image.onload = () => resolve(true);
					image.onerror = () => resolve(false);
					image.src = address!;
				}),
			url
		);
	const address = await small.getAttribute('src');
	expect(await loads(address)).toBe(true);
	await page.getByRole('button', { name: 'Lock' }).click();
	await expect(page.getByLabel('Vault password', { exact: true })).toBeVisible();
	await expect(page.getByText('holiday.png')).toHaveCount(0);
	await expect.poll(() => loads(address)).toBe(false);
	expect(told).toEqual([]); // no picture went to the server
});

test('a new vault password can be looked at while typing it', async () => {
	await page.getByLabel('Vault password', { exact: true }).fill('a brand new password');
	await page.getByRole('button', { name: 'Open the vault' }).click();
	await expect(row('notes.txt')).toBeVisible({ timeout: 60_000 });
	await page.getByRole('button', { name: 'Change vault password' }).click();
	const field = page.getByRole('dialog').locator('input');
	// Hidden, but not as the account's password: the browser would offer to keep it as that.
	await expect(field).toHaveCSS('-webkit-text-security', 'disc');
	await field.fill(' spaces count ');
	await page.getByRole('dialog').getByRole('button', { name: 'Show what you typed' }).click();
	await expect(field).toHaveCSS('-webkit-text-security', 'none');
	await page.getByRole('dialog').getByRole('button', { name: 'Change' }).click();
	await expect(page.getByText('Vault password changed.')).toBeVisible({ timeout: 60_000 });
	await page.getByRole('button', { name: 'Lock' }).click();
	await page.getByLabel('Vault password', { exact: true }).fill(' spaces count ');
	await page.getByRole('button', { name: 'Open the vault' }).click();
	await expect(row('notes.txt')).toBeVisible({ timeout: 60_000 });
});

test('a PDF in the vault opens in the page, and a phone has the add button at hand', async () => {
	await page.getByLabel('Add to the vault').setInputFiles([{ name: 'contract.pdf', mimeType: 'application/pdf', buffer: pdf(2) }]);
	await expect(row('contract.pdf')).toBeVisible({ timeout: 30_000 });
	await row('contract.pdf').click();
	const viewer = page.getByRole('dialog', { name: 'contract.pdf' });
	await expect(viewer.getByText('1 / 2')).toBeVisible({ timeout: 30_000 });
	await expect(viewer.locator('iframe')).toHaveCount(0); // a page could not reach a file in the vault
	await page.keyboard.press('Escape');

	await page.setViewportSize({ width: 390, height: 780 });
	const add = (await page.getByRole('button', { name: 'Add', exact: true }).boundingBox())!;
	expect(add.y).toBeGreaterThan(600);
	await expect(page.getByRole('button', { name: 'Upload', exact: true })).toBeHidden();
	await page.setViewportSize({ width: 1360, height: 860 });
});

// Files that already exist, moved in and out. The password is the one the test above set.
const moved = { name: 'old-passport-scan.txt', text: 'the-second-launch-code-is-marlin', date: 1_500_000_000_000 };

async function putFile(name: string, content: string | Buffer, mtime?: number): Promise<string> {
	const me = await (await page.request.get('/api/v1/me')).json();
	const b64 = (s: string) => Buffer.from(s).toString('base64');
	const meta = [`filename ${b64(name)}`, `parent_id ${b64(me.root_id)}`, ...(mtime ? [`mtime ${b64(String(mtime))}`] : [])].join(',');
	const made = await page.request.post('/api/v1/uploads', { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Length': String(content.length), 'Upload-Metadata': meta } });
	expect(made.status()).toBe(201);
	const done = await page.request.patch(made.headers()['location'], { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Offset': '0', 'Content-Type': 'application/offset+octet-stream' }, data: Buffer.from(content) });
	expect(done.status()).toBe(204);
	return done.headers()['kept-node-id'];
}

async function chooseForVault(name: string) {
	await page.goto('/');
	await act(name, 'Move to vault');
	await expect(page.getByRole('dialog')).toContainText('the original and its versions are deleted from the server');
	await page.getByRole('dialog').getByRole('button', { name: 'Move to vault' }).click();
	await page.waitForURL('**/vault');
}

async function openVault() {
	await page.getByLabel('Vault password', { exact: true }).fill(' spaces count ');
	await page.getByRole('button', { name: 'Open the vault' }).click();
	await expect(page.getByRole('button', { name: 'Lock' })).toBeVisible({ timeout: 60_000 });
}

const myFiles = async () => {
	const me = await (await page.request.get('/api/v1/me')).json();
	return (await (await page.request.get(`/api/v1/nodes/${me.root_id}/children`)).json()).items as { id: string; name: string; mtime: number }[];
};
const inTrash = async () => ((await (await page.request.get('/api/v1/trash')).json()).items as { name: string }[]).map((n) => n.name);

test('leaving without opening the vault moves nothing', async () => {
	await putFile('stay-here.txt', 'not moved');
	await chooseForVault('stay-here.txt');
	await page.getByRole('link', { name: 'My files' }).first().click();
	await expect(row('stay-here.txt')).toBeVisible();
	await page.getByRole('link', { name: 'Vault' }).first().click();
	await openVault();
	await expect(row('notes.txt')).toBeVisible();
	await page.waitForTimeout(3000); // a move would have started by now
	await expect(row('stay-here.txt')).toHaveCount(0);
	expect((await myFiles()).map((n) => n.name)).toContain('stay-here.txt');
});

test('a file of My files moves in once the vault is open, and only then goes', async () => {
	await putFile(moved.name, moved.text, moved.date);
	// Its words are in the search index too: deleting it later must take them out.
	await expect.poll(async () => (await (await page.request.get('/api/v1/search?q=marlin')).json()).inside.length, { timeout: 30_000 }).toBe(1);
	await chooseForVault(moved.name);
	expect((await myFiles()).map((n) => n.name)).toContain(moved.name);
	const checked: string[] = [];
	page.on('request', (r) => r.url().endsWith('/sha256') && checked.push(r.url()));
	await openVault();
	await expect(row(moved.name)).toBeVisible({ timeout: 60_000 });
	await expect(page.getByText('Moved to the vault: 1')).toBeVisible({ timeout: 30_000 });
	expect((await myFiles()).map((n) => n.name)).not.toContain(moved.name);
	expect(await inTrash()).not.toContain(moved.name); // in the trash it could still be read
	expect(checked).toHaveLength(1); // checked by the server's hash, not by reading it back
	const [d] = await Promise.all([page.waitForEvent('download'), act(moved.name, 'Download')]);
	expect(readFileSync(await d.path(), 'utf8')).toBe(moved.text);
});

test('nothing of the original is left on the server', async () => {
	const walk = (dir: string): string[] => readdirSync(dir, { withFileTypes: true }).flatMap((e) => (e.isDirectory() ? walk(join(dir, e.name)) : [join(dir, e.name)]));
	const trace = (s: string) => walk('../.e2e-data').filter((file) => readFileSync(file).includes(s));
	expect(trace(moved.text)).toEqual([]);
	expect(trace('marlin')).toEqual([]); // the search index keeps words one by one
	expect(trace(moved.name)).toEqual([]);
});

test('a picture leaves no thumbnail behind', async () => {
	const walk = (dir: string): string[] => readdirSync(dir, { withFileTypes: true }).flatMap((e) => (e.isDirectory() ? walk(join(dir, e.name)) : [join(dir, e.name)]));
	const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64');
	const id = await putFile('portrait.png', png);
	expect((await page.request.get(`/api/v1/nodes/${id}/thumbnail?size=256`)).status()).toBe(200);
	expect(walk('../.e2e-data').filter((file) => file.includes(id)).length).toBeGreaterThan(0);
	await chooseForVault('portrait.png');
	await openVault();
	await expect(page.getByText('Moved to the vault: 1')).toBeVisible({ timeout: 60_000 });
	expect(walk('../.e2e-data').filter((file) => file.includes(id))).toEqual([]);
});

test('a copy that comes back changed stays out, and the original stays', async () => {
	await putFile('keep-me.txt', 'stays where it is');
	// What the server says it stored is not what was sent: its hash differs by a bit.
	await page.route('**/api/v1/nodes/*/sha256', async (route) => {
		const res = await route.fetch();
		const j = await res.json();
		j.sha256 = (j.sha256[0] === '0' ? '1' : '0') + j.sha256.slice(1);
		await route.fulfill({ response: res, json: j });
	});
	await chooseForVault('keep-me.txt');
	await openVault();
	await expect(page.getByText(/keep-me\.txt: /)).toBeVisible({ timeout: 60_000 });
	await page.unroute('**/api/v1/nodes/*/sha256');
	expect((await myFiles()).map((n) => n.name)).toContain('keep-me.txt');
	expect(await inTrash()).not.toContain('keep-me.txt');
	await expect(row('keep-me.txt')).toHaveCount(0);
});

test('a download cut short never reaches the vault', async () => {
	await page.route('**/api/v1/nodes/*/content?download=1', async (route) => {
		if (route.request().headers()['range']) return route.continue(); // the vault's own reading
		const res = await route.fetch();
		await route.fulfill({ response: res, body: (await res.body()).subarray(0, 4) });
	});
	await chooseForVault('keep-me.txt');
	await openVault();
	await expect(page.getByText(/keep-me\.txt: /)).toBeVisible({ timeout: 60_000 });
	await page.unroute('**/api/v1/nodes/*/content?download=1');
	await expect(row('keep-me.txt')).toHaveCount(0);
	expect((await myFiles()).map((n) => n.name)).toContain('keep-me.txt');
});

test('a file changed in the meantime stays where it is', async () => {
	const id = (await myFiles()).find((n) => n.name === 'keep-me.txt')!.id;
	await page.route(`**/api/v1/nodes/${id}`, (route) =>
		route.request().method() === 'DELETE' ? route.fulfill({ status: 412, contentType: 'application/json', body: JSON.stringify({ error: { code: 'stale', message: 'This item has changed.' } }) }) : route.continue()
	);
	await chooseForVault('keep-me.txt');
	await openVault();
	await expect(page.getByText(/keep-me\.txt: /)).toBeVisible({ timeout: 60_000 });
	await page.unroute(`**/api/v1/nodes/${id}`);
	expect((await myFiles()).map((n) => n.name)).toContain('keep-me.txt');
	await expect(row('keep-me.txt')).toBeVisible(); // the copy is good: there are two now, and it said so
});

test('what comes back different from My files is taken away, and the vault keeps its file', async () => {
	await page.route('**/api/v1/nodes/*/content?download=1', async (route) => {
		if (route.request().headers()['range']) return route.continue(); // the vault's own reading
		const res = await route.fetch();
		const body = Buffer.from(await res.body());
		body[0] ^= 1;
		await route.fulfill({ response: res, body });
	});
	await act(moved.name, 'Move to My files');
	await page.getByRole('dialog').getByRole('button', { name: 'Move to My files' }).click();
	await expect(page.getByText(new RegExp(`${moved.name.replace('.', '\\.')}: `))).toBeVisible({ timeout: 60_000 });
	await page.unroute('**/api/v1/nodes/*/content?download=1');
	await expect(row(moved.name)).toBeVisible();
	expect((await myFiles()).map((n) => n.name)).not.toContain(moved.name);
});

test('a file moves out with its own date, and only then leaves the vault', async () => {
	await act(moved.name, 'Move to My files');
	await expect(page.getByRole('dialog')).toContainText('The server can read it again.');
	await page.getByRole('dialog').getByRole('button', { name: 'Move to My files' }).click();
	await expect(page.getByText('Moved to My files: 1')).toBeVisible({ timeout: 60_000 });
	await expect(row(moved.name)).toHaveCount(0);
	const out = (await myFiles()).find((n) => n.name === moved.name)!;
	expect(out.mtime).toBe(moved.date);
	expect(await (await page.request.get(`/api/v1/nodes/${out.id}/content`)).text()).toBe(moved.text);
});

test('folders: made, entered, renamed with what they hold, moved into, and trashed with it', async () => {
	const dialog = page.getByRole('dialog');
	await page.getByRole('button', { name: 'New folder' }).click();
	await expect(dialog.getByRole('textbox')).toHaveValue('New folder');
	await dialog.getByRole('textbox').fill('Trips');
	await dialog.getByRole('button', { name: 'Create' }).click();
	await expect(row('Trips')).toBeVisible({ timeout: 30_000 });

	await act('notes.txt', 'Move to folder…');
	await page.getByRole('menuitem', { name: 'Trips' }).click();
	await expect(row('notes.txt')).toHaveCount(0, { timeout: 30_000 });

	await row('Trips').getByText('Trips', { exact: true }).click();
	await expect(row('notes.txt')).toBeVisible();
	await page.getByLabel('Add to the vault').setInputFiles([{ name: 'inside.txt', mimeType: 'text/plain', buffer: Buffer.from('in the folder') }]);
	await expect(row('inside.txt')).toBeVisible({ timeout: 30_000 });
	await page.getByRole('button', { name: 'Back' }).click();
	await expect(row('inside.txt')).toHaveCount(0);

	await act('Trips', 'Rename');
	await dialog.getByRole('textbox').fill('Travel');
	await dialog.getByRole('button', { name: 'Rename' }).click();
	await expect(row('Travel')).toBeVisible({ timeout: 30_000 });
	await row('Travel').getByText('Travel', { exact: true }).click();
	await expect(row('inside.txt')).toBeVisible();
	await expect(row('notes.txt')).toBeVisible();
	await page.goBack(); // the browser's back goes up a folder too (K912), staying in the vault
	await expect(row('Travel')).toBeVisible();
	await expect(page).toHaveURL(/\/vault$/);

	const before = (await (await page.request.get('/api/v1/me/vault/items')).json()).items.length;
	await act('Travel', 'Delete for good');
	await dialog.getByRole('button', { name: 'Delete for good' }).click();
	await expect(row('Travel')).toHaveCount(0, { timeout: 30_000 });
	const items = async () => (await (await page.request.get('/api/v1/me/vault/items')).json()).items.length;
	await expect.poll(items).toBe(before - 3); // it is gone from the page before the server has been told
	const left = await items();
	await page.reload();
	await page.getByLabel('Vault password', { exact: true }).fill(' spaces count ');
	await page.getByRole('button', { name: 'Open the vault' }).click();
	await expect(page.getByRole('button', { name: 'Lock' })).toBeVisible({ timeout: 60_000 });
	await expect(row('inside.txt')).toHaveCount(0);
	expect(left).toBeGreaterThan(0);
});

// What the app does on a phone with the vault locked, from outside the browser (docs/adr/0029).
async function dropAsPhone(keys: Keys, phone: Uint8Array, name: string, content: string, mtime: number, folder = 'From the phone') {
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

test('what a phone dropped while it was locked is there when it opens, and a phone can be stopped', async () => {
	const stored = await (await page.request.get('/api/v1/me/vault')).json();
	const header = JSON.parse(stored.header);
	const keys = await vaultKeys(await unlockWithRecovery(header, recovery));
	const phone = ed25519.utils.randomSecretKey();
	const list = [{ key: Buffer.from(ed25519.getPublicKey(phone)).toString('base64'), name: 'Test phone' }];
	expect((await page.request.put('/api/v1/me/vault', { data: { header: JSON.stringify({ ...header, droppers: await sealPhones(keys, list) }), revision: stored.revision } })).ok()).toBeTruthy();

	await page.reload();
	await page.getByLabel('Vault password', { exact: true }).fill(' spaces count ');
	const older = await dropAsPhone(keys, phone, 'daily.backup', 'the older one', 1000);
	const newest = await dropAsPhone(keys, phone, 'daily.backup', 'the newest one', 2000);
	await page.getByRole('button', { name: 'Open the vault' }).click();
	await page.getByRole('row').filter({ hasText: 'From the phone' }).first().getByText('From the phone', { exact: true }).click();
	await expect(row('daily.backup')).toHaveCount(1, { timeout: 60_000 }); // the newest of a name
	const [d] = await Promise.all([page.waitForEvent('download'), act('daily.backup', 'Download')]);
	expect(readFileSync(await d.path(), 'utf8')).toBe('the newest one');
	// The one before is in the trash, not gone for good: its date was the phone's word (review F5).
	const trashed = (await (await page.request.get('/api/v1/trash')).json()).items as { id: string }[];
	expect(trashed.map((i) => i.id)).toContain(older);
	// Taken in: nothing on the server says it was dropped any more.
	const items = (await (await page.request.get('/api/v1/me/vault/items')).json()).items as { id: string; meta: string }[];
	expect(items.find((i) => i.id === newest)!.meta.startsWith(DROPPED)).toBe(false);

	// Stopped: what it sent stays, what it sends now does not count.
	await page.getByRole('button', { name: 'Phones' }).click();
	await page.getByRole('menuitem', { name: 'Stop Test phone backing up here' }).click();
	await page.getByRole('dialog').getByRole('button', { name: 'Stop' }).click();
	await expect(page.getByText('Test phone no longer backs up here.')).toBeVisible();
	await expect(page.getByRole('button', { name: 'Phones' })).toHaveCount(0);
	const refused = await dropAsPhone(keys, phone, 'daily.backup', 'from a stolen phone', 3000);
	await page.reload();
	await page.getByLabel('Vault password', { exact: true }).fill(' spaces count ');
	await page.getByRole('button', { name: 'Open the vault' }).click();
	await page.getByRole('row').filter({ hasText: 'From the phone' }).first().getByText('From the phone', { exact: true }).click();
	await expect(row('daily.backup')).toHaveCount(1, { timeout: 60_000 });
	const [again] = await Promise.all([page.waitForEvent('download'), act('daily.backup', 'Download')]);
	expect(readFileSync(await again.path(), 'utf8')).toBe('the newest one');
	const after = (await (await page.request.get('/api/v1/me/vault/items')).json()).items as { id: string; meta: string }[];
	expect(after.find((i) => i.id === refused)!.meta.startsWith(DROPPED)).toBe(true); // not taken in
});

test('what a phone dropped is taken in whole: every folder once, the list asked for a few times only, and one refusal stops nothing', async () => {
	const dialog = page.getByRole('dialog');
	const items = async () => (await (await page.request.get('/api/v1/me/vault/items')).json()).items as { id: string; meta: string }[];
	const before = (await items()).map((i) => i.id);
	const stored = await (await page.request.get('/api/v1/me/vault')).json();
	const header = JSON.parse(stored.header);
	const keys = await vaultKeys(await unlockWithRecovery(header, recovery));
	const phone = ed25519.utils.randomSecretKey();
	const list = [{ key: Buffer.from(ed25519.getPublicKey(phone)).toString('base64'), name: 'Test phone' }];
	expect((await page.request.put('/api/v1/me/vault', { data: { header: JSON.stringify({ ...header, droppers: await sealPhones(keys, list) }), revision: stored.revision } })).ok()).toBeTruthy();
	await page.reload();
	const sent: string[] = [];
	for (let i = 0; i < 12; i++) sent.push(await dropAsPhone(keys, phone, `n${i}.txt`, `text ${i}`, 1000 + i, `Whole/part ${i % 6}`));
	const older = await dropAsPhone(keys, phone, 'n0.txt', 'before', 500, 'Whole/part 0');

	let asked = 0, refused = 0, uploads = 0, held = 0;
	let go = () => {};
	const waits = new Promise<void>((done) => (go = done));
	await page.route(`**/api/v1/me/vault/items/${sent[11]}`, async (r) => {
		if (!held++) await waits;
		await r.continue();
	});
	await page.route('**/api/v1/me/vault/items', (r) => (asked++, r.continue()));
	await page.route('**/api/v1/nodes/*', (r) => (r.request().method() === 'DELETE' ? (refused++, r.fulfill({ status: 412, json: { error: { code: 'stale', message: 'It changed' } } })) : r.continue()));
	await page.route('**/api/v1/uploads', (r) => (++uploads === 3 ? r.fulfill({ status: 400, json: { error: { code: 'bad', message: 'No' } } }) : r.continue()));
	await page.getByLabel('Vault password', { exact: true }).fill(' spaces count ');
	await page.getByRole('button', { name: 'Open the vault' }).click();
	await expect(row('Whole')).toHaveCount(1, { timeout: 60_000 });
	// The list is there before all of it is taken in, and what is changed meanwhile counts: the name on its way does not come back.
	const open = (name: string) => row(name).getByText(name, { exact: true }).click();
	await open('Whole');
	await open('part 5');
	await expect.poll(() => held).toBe(1);
	await act('n11.txt', 'Rename');
	await dialog.getByRole('textbox').fill('mine.txt');
	await dialog.getByRole('button', { name: 'Rename' }).click();
	await page.waitForTimeout(500);
	expect(held).toBe(1); // it waits for the one before
	go();
	await expect(row('mine.txt')).toHaveCount(1);
	await expect(row('n11.txt')).toHaveCount(0);
	for (let i = 0; i < 2; i++) await page.getByRole('button', { name: 'Back' }).click();
	await expect.poll(async () => (await items()).filter((i) => i.meta.startsWith(DROPPED) && sent.includes(i.id)).length, { timeout: 60_000 }).toBe(0);
	await expect.poll(async () => (await items()).filter((i) => !before.includes(i.id)).length).toBe(12 + 1 + 1 + 5); // 12 files, the older, Whole, and all but the one refused
	await expect.poll(() => refused).toBe(1); // asked to go to the trash, and it did not: the vault opens all the same
	await expect(page.getByText('It changed')).toHaveCount(0);
	expect(asked).toBeLessThan(6);
	for (const u of [`**/api/v1/me/vault/items/${sent[11]}`, '**/api/v1/me/vault/items', '**/api/v1/nodes/*', '**/api/v1/uploads']) await page.unroute(u);

	await open('Whole');
	for (let i = 0; i < 6; i++) await expect(row(`part ${i}`)).toHaveCount(1); // the refused one too
	await page.getByRole('button', { name: 'Back' }).click();
	await act('Whole', 'Delete for good');
	await dialog.getByRole('button', { name: 'Delete for good' }).click();
	await expect(row('Whole')).toHaveCount(0);
	await expect.poll(async () => (await items()).map((i) => i.id).filter((id) => [...sent, older].includes(id))).toEqual([]);
	expect((await items()).map((i) => i.id).sort()).toEqual(before.sort());
});

// Issue #5: a phone had sent 18 folders, the vault was left while it took them in, and 11 of them were never seen again.
test('a folder is there with its files, whatever became of its own item, and never twice', async () => {
	const dialog = page.getByRole('dialog');
	const items = async () => (await (await page.request.get('/api/v1/me/vault/items')).json()).items as { id: string; meta: string }[];
	const before = (await items()).map((i) => i.id);
	const keys = await vaultKeys(await unlockWithRecovery(JSON.parse((await (await page.request.get('/api/v1/me/vault')).json()).header), recovery));
	const phone = ed25519.utils.randomSecretKey();
	const put = async (name: string, folder: string, type = '') => {
		const node = await dropAsPhone(keys, phone, name, 'x', 1000, folder);
		const meta = await sealMeta(keys, { file_id: randomBytes(16).toString('base64'), name, type, size: type ? 0 : 1, mtime: 1000, ...(folder ? { folder } : {}) });
		expect((await page.request.put(`/api/v1/me/vault/items/${node}`, { data: { meta } })).ok()).toBeTruthy();
		return node;
	};
	const files = [await put('one.txt', 'Cut/first'), await put('two.txt', 'Cut/second/deep')];
	const twins = [await put('Twice', '', 'application/x-keptbox-folder'), await put('Twice', '', 'application/x-keptbox-folder')];
	const inTwins = await put('three.txt', 'Twice');
	const open = async (name: string) => {
		await row(name).getByText(name, { exact: true }).click();
		await expect(row(name)).toHaveCount(0);
	};
	await page.reload();
	await page.getByLabel('Vault password', { exact: true }).fill(' spaces count ');
	await page.getByRole('button', { name: 'Open the vault' }).click();
	await expect(row('Cut')).toHaveCount(1, { timeout: 60_000 });
	await expect(row('Twice')).toHaveCount(1); // whoever deleted the one too many lost what is in both
	await expect.poll(async () => (await items()).filter((i) => twins.includes(i.id)).map((i) => i.id)).toEqual([[...twins].sort()[0]]);

	// It can be renamed, entered and deleted like any other.
	await act('Cut', 'Rename');
	await dialog.getByRole('textbox').fill('Mended');
	await dialog.getByRole('button', { name: 'Rename' }).click();
	await expect(row('Mended')).toHaveCount(1);
	await expect(row('Cut')).toHaveCount(0);
	await open('Mended');
	await expect(row('first')).toHaveCount(1);
	await open('second');
	await open('deep');
	await expect(row('two.txt')).toHaveCount(1);
	for (let i = 0; i < 3; i++) await page.getByRole('button', { name: 'Back' }).click();
	for (const name of ['Mended', 'Twice']) {
		await act(name, 'Delete for good');
		await dialog.getByRole('button', { name: 'Delete for good' }).click();
		await expect(row(name)).toHaveCount(0);
	}
	await expect.poll(async () => (await items()).map((i) => i.id).filter((id) => [...files, ...twins, inTwins].includes(id))).toEqual([]);
	expect((await items()).map((i) => i.id).sort()).toEqual(before.sort());
});

test('a passkey can open the vault, with the password still there, and only while it is kept', async ({ browser }) => {
	const base = test.info().project.use.baseURL!.replace('127.0.0.1', 'localhost');
	const ctx = await browser.newContext();
	const p = await ctx.newPage();
	const cdp = await ctx.newCDPSession(p);
	await cdp.send('WebAuthn.enable');
	await cdp.send('WebAuthn.addVirtualAuthenticator', { options: { protocol: 'ctap2', ctap2Version: 'ctap2_1', transport: 'internal', hasResidentKey: true, hasUserVerification: true, isUserVerified: true, hasPrf: true, automaticPresenceSimulation: true } });
	await p.request.post(`${base}/api/v1/auth/login`, { data: { login: account.username, password: account.password } });
	const openByPassword = async () => {
		await p.getByLabel('Vault password', { exact: true }).fill(' spaces count ');
		await p.getByRole('button', { name: 'Open the vault' }).click();
		await expect(p.getByRole('button', { name: 'Lock' })).toBeVisible({ timeout: 60_000 });
	};
	await p.goto(`${base}/vault`);
	await expect(p.getByRole('button', { name: 'Open with a passkey' })).toHaveCount(0);
	await openByPassword();

	await p.getByRole('button', { name: 'Use a passkey' }).click();
	await expect(p.getByText('This passkey now opens the vault.')).toBeVisible({ timeout: 30_000 });
	const stored = JSON.stringify(await (await p.request.get(`${base}/api/v1/me/vault`)).json());
	expect(stored).toContain('by_passkeys');

	await p.reload();
	await p.getByRole('button', { name: 'Open with a passkey' }).click();
	await expect(p.getByRole('button', { name: 'Lock' })).toBeVisible({ timeout: 30_000 });
	await expect(p.getByRole('row').filter({ hasText: 'contract.pdf' })).toBeVisible();

	// A sealed copy the server changed opens nothing.
	await p.route('**/api/v1/me/vault', async (route) => {
		const res = await route.fetch();
		const j = await res.json();
		const h = JSON.parse(j.header);
		const s = Buffer.from(h.by_passkeys[0].sealed, 'base64');
		s[s.length - 1] ^= 1;
		h.by_passkeys[0].sealed = s.toString('base64');
		await route.fulfill({ response: res, json: { ...j, header: JSON.stringify(h) } });
	});
	await p.reload();
	await p.getByRole('button', { name: 'Open with a passkey' }).click();
	await expect(p.getByRole('alert').filter({ hasText: 'cannot open a vault' })).toBeVisible();
	// Another header at the same revision: said as well (review F10).
	await expect(p.locator('[data-older-header]')).toBeVisible();
	await p.unroute('**/api/v1/me/vault');

	await p.reload();
	await openByPassword(); // the password still does
	await p.getByRole('button', { name: 'Stop using passkeys' }).click();
	await p.getByRole('dialog').getByRole('button', { name: 'Stop using passkeys' }).click();
	await expect(p.getByRole('button', { name: 'Use a passkey' })).toBeVisible({ timeout: 30_000 });
	await p.reload();
	await expect(p.getByRole('button', { name: 'Open with a passkey' })).toHaveCount(0);
	await ctx.close();
});

// A link to one vault file. Whoever has it opens that file in their browser; the server stores and
// serves sealed bytes, and the key never reaches it.
const linkText = 'only-the-one-with-the-link-reads-this';
const linkName = 'for-my-accountant.txt';

async function openBox() {
	await page.getByLabel('Vault password', { exact: true }).fill(' spaces count ');
	await page.getByRole('button', { name: 'Open the vault' }).click();
	await expect(page.getByRole('button', { name: 'Lock' })).toBeVisible({ timeout: 60_000 });
}

async function makeLink(name: string): Promise<string> {
	await act(name, 'Share link…');
	const dialog = page.getByRole('dialog', { name: /^Share/ });
	await expect(dialog).toContainText('Whoever has the whole link can open it');
	await expect(dialog.getByText('Share with a person on this server')).toHaveCount(0);
	await dialog.getByRole('button', { name: 'Create and copy link' }).click();
	const field = dialog.locator('input[readonly]').first();
	await expect(field).toHaveValue(/#v1\./);
	const url = await field.inputValue();
	await dialog.getByRole('button', { name: 'Close' }).click();
	return url;
}

test('a link opens one vault file in a stranger\'s browser, and the server never gets the key', async ({ browser }) => {
	await page.goto('/vault');
	await openBox();
	await page.getByLabel('Add to the vault').setInputFiles([{ name: linkName, mimeType: 'text/plain', buffer: Buffer.from(linkText) }]);
	await expect(row(linkName)).toBeVisible({ timeout: 30_000 });
	const url = await makeLink(linkName);
	const key = url.split('#v1.')[1].split('.')[0];
	expect(key).toHaveLength(43);

	const stranger = await browser.newContext({ acceptDownloads: true });
	const p = await stranger.newPage();
	const sent: string[] = [];
	p.on('request', (r) => sent.push(r.url() + JSON.stringify(r.headers())));
	await p.goto(url);
	await expect(p.getByRole('heading', { name: linkName })).toBeVisible();
	await expect(p.getByText('the server cannot read it')).toBeVisible();
	await expect(p.getByRole('button', { name: 'Preview' })).toHaveCount(0); // text is only saved
	const [d] = await Promise.all([p.waitForEvent('download'), p.getByRole('button', { name: 'Download' }).click()]);
	expect(d.suggestedFilename()).toBe(linkName);
	expect(readFileSync(await d.path(), 'utf8')).toBe(linkText);

	expect(sent.join()).not.toContain(key);
	expect(sent.join()).not.toContain(url.split('#')[1]);
	const walk = (dir: string): string[] => readdirSync(dir, { withFileTypes: true }).flatMap((e) => (e.isDirectory() ? walk(join(dir, e.name)) : [join(dir, e.name)]));
	for (const file of walk('../.e2e-data')) {
		const data = readFileSync(file);
		for (const secret of [key, linkText, linkName]) expect(data.includes(secret), file).toBe(false);
	}
	await stranger.close();
});

test('a vault link without its key, with another key, or to a changed file opens nothing', async ({ browser }) => {
	const url = await makeLink(linkName);
	const [address, fragment] = url.split('#');
	const parts = fragment.split('.');
	const stranger = await browser.newContext();
	const p = await stranger.newPage();

	await p.goto(address);
	await expect(p.getByRole('heading', { name: 'This link is missing its key' })).toBeVisible();
	await expect(p.getByRole('button', { name: 'Download' })).toHaveCount(0);

	await p.goto('about:blank');
	const other = Buffer.alloc(32, 7).toString('base64url');
	await p.goto(`${address}#${parts[0]}.${other}.${parts[2]}`);
	await p.getByRole('button', { name: 'Download' }).click();
	await expect(p.getByRole('alert')).toContainText('could not be decrypted');

	await p.goto('about:blank');
	await p.route('**/api/v1/public/**/content*', async (route) => {
		const res = await route.fetch();
		const body = Buffer.from(await res.body());
		body[body.length - 1] ^= 1;
		await route.fulfill({ response: res, body });
	});
	await p.goto(url);
	await p.getByRole('button', { name: 'Download' }).click();
	await expect(p.getByRole('alert')).toContainText('could not be decrypted');
	await stranger.close();
});

test('a type written into the address cannot make the page run the file', async ({ browser }) => {
	const html = '<script>document.title="ran"</script>';
	await page.getByLabel('Add to the vault').setInputFiles([{ name: 'page.html', mimeType: 'text/html', buffer: Buffer.from(html) }]);
	await expect(row('page.html')).toBeVisible({ timeout: 30_000 });
	const url = await makeLink('page.html');
	const [address, fragment] = url.split('#');
	const parts = fragment.split('.');
	const lie = Buffer.from(JSON.stringify({ n: 'page.html', t: 'image/svg+xml', s: html.length })).toString('base64url');
	const stranger = await browser.newContext({ acceptDownloads: true });
	const p = await stranger.newPage();
	for (const hash of [fragment, `${parts[0]}.${parts[1]}.${lie}`]) {
		await p.goto('about:blank');
		await p.goto(`${address}#${hash}`);
		await expect(p.getByRole('heading', { name: 'page.html' })).toBeVisible();
		await expect(p.getByRole('button', { name: 'Preview' })).toHaveCount(0);
		const [d] = await Promise.all([p.waitForEvent('download'), p.getByRole('button', { name: 'Download' }).click()]);
		expect(readFileSync(await d.path(), 'utf8')).toBe(html);
		await expect(p.locator('iframe, embed, object')).toHaveCount(0);
		expect(await p.title()).not.toBe('ran');
	}
	await stranger.close();
});

test('a picture in a vault link shows on the page, and a turned off link opens nothing', async ({ browser }) => {
	const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64');
	await page.getByLabel('Add to the vault').setInputFiles([{ name: 'seen.png', mimeType: 'image/png', buffer: png }]);
	await expect(row('seen.png')).toBeVisible({ timeout: 30_000 });
	const url = await makeLink('seen.png');
	const stranger = await browser.newContext();
	const p = await stranger.newPage();
	await p.goto(url);
	await p.getByRole('button', { name: 'Preview' }).click();
	await expect(p.getByRole('img', { name: 'seen.png' })).toBeVisible();
	expect(await p.getByRole('img', { name: 'seen.png' }).evaluate((i: HTMLImageElement) => i.naturalWidth)).toBe(1);

	await page.goto('/links');
	await expect(page.getByText('A file in the vault').first()).toBeVisible();
	const links = (await (await page.request.get('/api/v1/links')).json()).items as { id: string; token: string; recipient: string | null; node: { name: string } | null }[];
	// Links for one account are on the People tab (K715), not on this one.
	const plain = links.filter((l) => !l.recipient && !l.node?.name.endsWith('.kbv')).length;
	await expect(page.getByRole('button', { name: 'Copy' })).toHaveCount(plain); // a vault link's key is not here
	const mine = links.find((l) => url.includes(l.token))!;
	expect((await page.request.delete(`/api/v1/links/${mine.id}`)).status()).toBe(204);
	await p.goto('about:blank');
	await p.goto(url);
	await expect(p.getByRole('button', { name: 'Download' })).toHaveCount(0);
	await stranger.close();
});

test('names are found across folders, however typed, and what is typed goes nowhere', async () => {
	await page.goto('/vault');
	await openBox();
	await page.getByRole('button', { name: 'New folder' }).click();
	const dialog = page.getByRole('dialog');
	await dialog.getByRole('textbox').fill('Şubat');
	await dialog.getByRole('button', { name: 'Create' }).click();
	await expect(row('Şubat')).toBeVisible({ timeout: 30_000 });
	await row('Şubat').getByText('Şubat', { exact: true }).click();
	await page.getByLabel('Add to the vault').setInputFiles([{ name: 'Çizelge İşleri.txt', mimeType: 'text/plain', buffer: Buffer.from('x') }]);
	await expect(row('Çizelge İşleri.txt')).toBeVisible({ timeout: 30_000 });
	await page.getByRole('button', { name: 'Back' }).click();
	await expect(row('Çizelge İşleri.txt')).toHaveCount(0);

	const asked: string[] = [];
	page.on('request', (r) => asked.push(r.url()));
	const search = page.getByRole('searchbox', { name: 'Search in the vault' });
	await search.fill('cizelge isleri');
	await expect(row('Çizelge İşleri.txt')).toContainText('Şubat'); // where it is
	await expect(row(linkName)).toHaveCount(0);
	await search.fill('nothing like this');
	await expect(page.getByText('Nothing found')).toBeVisible();
	expect(asked.filter((u) => /search|cizelge|nothing/i.test(u))).toEqual([]); // pictures may load meanwhile
	await search.fill('');
	await expect(row(linkName)).toBeVisible();
});

test('over plain http, where browsers do not encrypt, the page says so and files can still be chosen', async ({ browser }) => {
	const url = await makeLink(linkName);
	const ctx = await browser.newContext();
	const p = await ctx.newPage();
	// What a browser leaves out at an address like http://192.168.1.5.
	await p.addInitScript(() => {
		Object.defineProperty(crypto, 'subtle', { value: undefined });
		Object.defineProperty(crypto, 'randomUUID', { value: undefined });
	});
	await p.goto(url);
	await expect(p.getByRole('alert')).toContainText('encrypt only over https');
	await expect(p.getByRole('button', { name: 'Download' })).toHaveCount(0);

	await signedIn(p.request, account);
	await p.goto('/vault');
	await expect(p.getByRole('alert')).toContainText('needs a secure address');
	await expect(p.getByRole('button', { name: 'Open the vault' })).toHaveCount(0);
	await p.waitForTimeout(800); // the vault is not read there: no error comes after the notice (K1002)
	await expect(p.getByText(/Cannot read properties/)).toHaveCount(0);

	await p.goto('/');
	await p.getByRole('row').filter({ hasText: 'stay-here.txt' }).getByRole('checkbox').click({ force: true });
	await expect(p.getByRole('toolbar', { name: 'Selection' })).toBeVisible();
	await ctx.close();
});


test('a vault set to open only in the app: the browser says so, never offers to make a new one, and cannot turn it off', async () => {
	await page.request.put('/api/v1/me/vault/app-only', { data: { on: true }, headers: { 'Sec-Fetch-Site': 'same-origin' } });
	await page.goto('/vault');
	await expect(page.locator('[data-app-only]')).toContainText('opens only in the KeptBox app');
	await expect(page.getByRole('button', { name: 'Create the vault' })).toHaveCount(0);
	await expect(page.getByRole('button', { name: 'Open the vault' })).toHaveCount(0);
	const off = await page.request.put('/api/v1/me/vault/app-only', { data: { on: false }, headers: { 'Sec-Fetch-Site': 'same-origin' } });
	expect(off.status()).toBe(403);
	// The browser's session sent as the app's token is still the browser's (review F1).
	const origin = new URL(page.url()).origin;
	const token = (await page.context().cookies()).find((c) => c.name === 'kept_session')!.value;
	const ctx = await page.context().browser()!.newContext();
	const key = await page.evaluate(() => localStorage.getItem('kept-page-key')!);
	const stolen = (headers: Record<string, string>) => ctx.request.put(`${origin}/api/v1/me/vault/app-only`, { data: { on: false }, headers: { Authorization: `Bearer ${token}`, 'User-Agent': 'KeptBox Android (e2e)', ...headers } });
	expect((await stolen({})).status()).toBe(401); // the cookie alone is nobody (ADR 0114)
	expect((await stolen({ 'X-KeptBox-Page': key })).status()).toBe(403);
	// The app turns it off, with a session of its own sign-in.
	const app = await ctx.request.post(`${origin}/api/v1/auth/login`, { data: { login: account.username, password: account.password }, headers: { 'User-Agent': 'KeptBox Android (e2e)' } });
	expect(app.status()).toBe(200);
	const appToken = /kept_session=([^;]+)/.exec(app.headers()['set-cookie'] ?? '')![1];
	const turned = await ctx.request.put(`${origin}/api/v1/me/vault/app-only`, { data: { on: false }, headers: { Authorization: `Bearer ${appToken}`, 'User-Agent': 'KeptBox Android (e2e)' } });
	expect(turned.status()).toBe(204);
	await ctx.close();
	await page.goto('/vault');
	await expect(page.getByRole('button', { name: 'Open the vault' })).toBeVisible();
});

// Finding 2: a file moved into the vault must stay in My files when storing its sealed name fails.
test('a move into the vault keeps the original in My files when storing the sealed name fails', async () => {
	await putFile('keep-on-403.txt', 'must not be lost');
	await page.route('**/api/v1/me/vault/items/*', (route) =>
		route.request().method() === 'PUT'
			? route.fulfill({ status: 403, contentType: 'application/json', body: JSON.stringify({ error: { code: 'app_only', message: 'this vault opens only in the KeptBox app' } }) })
			: route.continue()
	);
	await chooseForVault('keep-on-403.txt');
	await openBox();
	await expect(page.getByText(/keep-on-403\.txt: /)).toBeVisible({ timeout: 60_000 });
	await page.unroute('**/api/v1/me/vault/items/*');
	expect((await myFiles()).map((n) => n.name)).toContain('keep-on-403.txt');
	expect(await inTrash()).not.toContain('keep-on-403.txt');
	await expect(row('keep-on-403.txt')).toHaveCount(0);
	// Clear pending unnamed upload left in localStorage so later visits stay clean.
	await page.evaluate(() => {
		for (const k of Object.keys(localStorage)) if (k.startsWith('kept-vault-uploads-')) localStorage.removeItem(k);
	});
});

// Finding 3: two vault folders cannot take the same name in the same folder.
test('two vault folders cannot take the same name in one place', async () => {
	const dialog = page.getByRole('dialog');
	const countItems = async () => ((await (await page.request.get('/api/v1/me/vault/items')).json()).items as unknown[]).length;
	const before = await countItems();
	for (const name of ['DupA', 'DupB']) {
		await page.getByRole('button', { name: 'New folder' }).click();
		await dialog.getByRole('textbox').fill(name);
		await dialog.getByRole('button', { name: 'Create' }).click();
		await expect(row(name)).toBeVisible({ timeout: 30_000 });
	}
	await act('DupB', 'Rename');
	await dialog.getByRole('textbox').fill('DupA');
	await dialog.getByRole('button', { name: 'Rename' }).click();
	await expect(page.getByText(/already exists/i)).toBeVisible({ timeout: 15_000 });
	await expect(row('DupB')).toBeVisible();
	for (const name of ['DupA', 'DupB']) {
		await act(name, 'Delete for good');
		await dialog.getByRole('button', { name: 'Delete for good' }).click();
		await expect(row(name)).toHaveCount(0, { timeout: 30_000 });
	}
	await expect.poll(countItems, { timeout: 30_000 }).toBe(before); // gone from the list at once, from the server a moment later
});

// Finding 5: deleting a vault folder removes the sealed thumbnails of pictures inside it too.
test('deleting a vault folder removes its pictures\' sealed thumbnails too', async () => {
	const dialog = page.getByRole('dialog');
	const countItems = async () => ((await (await page.request.get('/api/v1/me/vault/items')).json()).items as unknown[]).length;
	const before = await countItems();

	await page.getByRole('button', { name: 'New folder' }).click();
	await dialog.getByRole('textbox').fill('Pics');
	await dialog.getByRole('button', { name: 'Create' }).click();
	await expect(row('Pics')).toBeVisible({ timeout: 30_000 });

	await row('Pics').getByText('Pics', { exact: true }).click();
	const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64');
	await page.getByLabel('Add to the vault').setInputFiles([{ name: 'thumb-check.png', mimeType: 'image/png', buffer: png }]);
	await expect(row('thumb-check.png')).toBeVisible({ timeout: 30_000 });

	// Switch to Grid view so the vault generates and uploads a sealed thumbnail for thumb-check.png.
	await page.getByRole('button', { name: 'Grid view' }).click();
	await expect.poll(countItems, { timeout: 30_000 }).toBe(before + 3); // folder + picture + sealed thumbnail
	await page.getByRole('button', { name: 'List view' }).click();

	await page.getByRole('button', { name: 'Back' }).click();
	await expect(row('Pics')).toBeVisible();
	await act('Pics', 'Delete for good');
	await dialog.getByRole('button', { name: 'Delete for good' }).click();
	await expect(row('Pics')).toHaveCount(0, { timeout: 30_000 });
	await expect.poll(countItems).toBe(before);
});

test('what is deleted is gone at once, not when the server has answered; what it keeps comes back', async () => {
	const dialog = page.getByRole('dialog');
	const sealed = async () => (await (await page.request.get('/api/v1/trash')).json()).items.filter((n: { name: string }) => n.name.endsWith('.kbv')).length;
	const before = await sealed(); // copies that came back changed lie there
	await page.getByLabel('Add to the vault').setInputFiles(['one.txt', 'two.txt'].map((name) => ({ name, mimeType: 'text/plain', buffer: Buffer.from(name) })));
	await expect(row('two.txt')).toBeVisible({ timeout: 30_000 });
	await expect(row('one.txt')).toBeVisible({ timeout: 30_000 });
	const had = (await (await page.request.get('/api/v1/me/vault/items')).json()).items.length;
	let answer = () => {};
	const waits = new Promise<void>((done) => (answer = done));
	await page.route('**/api/v1/nodes/trash', async (r) => {
		await waits;
		const [first] = r.request().postDataJSON().items;
		await r.fulfill({ json: { trashed: [], refused: first ? [{ id: first.id, code: 'stale', message: 'It changed' }] : [] } });
	});
	await act('one.txt', 'Delete for good');
	await dialog.getByRole('button', { name: 'Delete for good' }).click();
	await expect(row('one.txt')).toHaveCount(0);
	await expect(row('two.txt')).toBeVisible();
	answer();
	await expect(row('one.txt')).toBeVisible();
	await expect(page.getByText('1 not deleted: It changed')).toBeVisible();
	await page.unroute('**/api/v1/nodes/trash');
	for (const name of ['one.txt', 'two.txt']) {
		await act(name, 'Delete for good');
		await dialog.getByRole('button', { name: 'Delete for good' }).click();
		await expect(row(name)).toHaveCount(0);
	}
	const items = async () => (await (await page.request.get('/api/v1/me/vault/items')).json()).items.length;
	await expect.poll(items).toBe(had - 2);
	await expect.poll(sealed).toBe(before);
});
