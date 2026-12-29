import { ed25519 } from '@noble/curves/ed25519.js';
import { createHash, randomBytes } from 'node:crypto';
import { mkdirSync, mkdtempSync, readFileSync, utimesSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { expect, test, type BrowserContext, type Page } from './test.ts';
import { droppedInto, signedIn } from './helpers.ts';
import { createVault, openMeta, sealPhones, vaultKeys, type Keys, type Meta } from '../src/lib/vault/crypto.ts';

/* Whole folders into the vault, and what goes wrong with many files at once: files of one name in two folders, a line that breaks in the
   middle, a folder added again, and a phone or a computer that drops its own files meanwhile. */
test.describe.configure({ mode: 'serial', timeout: 120_000 });
const admin = { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' };
const nora = { username: 'nora', email: 'nora@example.com', password: 'a long enough password', is_admin: false, quota_bytes: null };
const password = 'a long vault password';
let context: BrowserContext, page: Page, keys: Keys;

test.beforeAll(async ({ browser }) => {
	const first = await browser.newPage();
	await first.request.post('/api/v1/setup', { data: admin }); // refused once set up
	await signedIn(first.request, admin);
	await first.request.post('/api/v1/admin/users', { data: nora });
	await first.close();
	context = await browser.newContext();
	page = await context.newPage();
	page.on('dialog', (d) => d.accept().catch(() => {})); // the warning about leaving
	await signedIn(page.request, nora);
});
test.afterAll(() => context.close());

const vaultAt = '/api/v1/me/vault';
const stored = async () => (await (await page.request.get(vaultAt)).json()) as { header: string; revision: number };
async function open() {
	await page.goto('/vault');
	await page.getByLabel('Vault password', { exact: true }).fill(password, { timeout: 20_000 });
	await page.getByRole('button', { name: 'Open the vault' }).click();
	await expect(page.getByRole('button', { name: 'Lock', exact: true })).toBeVisible({ timeout: 60_000 });
	await page.getByRole('button', { name: 'List view' }).click();
}
/** Each test begins with an empty vault of its own, open. */
async function begin(phones: { key: string; name: string }[] = []) {
	await page.unrouteAll({ behavior: 'ignoreErrors' });
	await page.goto('/');
	if ((await stored()).header) expect((await page.request.post(`${vaultAt}/delete`, { data: { password: nora.password } })).status()).toBe(204);
	await page.evaluate(() => Object.keys(localStorage).filter((k) => k.includes('vault')).forEach((k) => localStorage.removeItem(k)));
	const made = await createVault(password);
	keys = await vaultKeys(made.vaultKey);
	const header = phones.length ? { ...made.header, droppers: await sealPhones(keys, phones) } : made.header;
	expect((await page.request.put(vaultAt, { data: { header: JSON.stringify(header), revision: (await stored()).revision ?? 0 } })).ok()).toBeTruthy();
	await open();
}
/** What is in the vault, by its place: the server's items opened with the vault's key. Two of one place are both named. */
async function inside() {
	const items = (await (await page.request.get(`${vaultAt}/items`)).json()).items as { id: string; meta: string }[];
	const out: Record<string, Meta & { id: string }> = {};
	for (const i of items) {
		const m = await openMeta(keys, i.meta).catch(() => null);
		if (!m || m.type === 'application/x-keptbox-folder' || m.type === 'application/x-keptbox-thumbnail') continue;
		const at = (m.folder ? `${m.folder}/` : '') + m.name;
		out[at in out ? `${at} twice` : at] = { ...m, id: i.id };
	}
	return out;
}
const places = async () => Object.keys(await inside()).sort();

const day = new Date('2026-05-04T10:00:00Z');
function tree(files: Record<string, string | Buffer>) {
	const at = mkdtempSync(join(tmpdir(), 'kept-tree-'));
	for (const [name, content] of Object.entries(files)) {
		mkdirSync(dirname(join(at, name)), { recursive: true });
		writeFileSync(join(at, name), content);
		utimesSync(join(at, name), day, day);
	}
	return at;
}
const files = () => page.getByLabel('Add to the vault', { exact: true });
const folder = () => page.locator('input[type=file][webkitdirectory]');
const row = (name: string) => page.getByRole('row').filter({ has: page.getByText(name, { exact: true }) });
const into = (name: string) => row(name).getByText(name, { exact: true }).click();
const sum = (b: Buffer | string) => createHash('sha256').update(b).digest('hex');
async function make(name: string) {
	await page.getByRole('button', { name: 'New folder' }).click();
	await page.getByRole('dialog').getByRole('textbox').fill(name);
	await page.getByRole('dialog').getByRole('button', { name: 'Create' }).click();
	await expect(row(name)).toBeVisible();
}
/** The line breaks after the first part of each upload. */
async function cutAfterOne() {
	let patches = 0;
	await page.route('**/api/v1/uploads/*', (route) => {
		if (route.request().method() !== 'PATCH') return route.continue();
		return ++patches === 1 ? route.continue() : route.abort('connectionreset');
	});
	return () => patches;
}

test('an upload that was cut off goes on in its own folder, not where another file of its name is added', async () => {
	await begin();
	const at = tree({ 'same.bin': randomBytes(10 << 20) });
	for (const name of ['One', 'Two']) await make(name);
	await into('One');
	const patches = await cutAfterOne();
	await files().setInputFiles(join(at, 'same.bin'));
	await expect.poll(patches, { timeout: 20_000 }).toBeGreaterThan(1);
	await page.unroute('**/api/v1/uploads/*');
	await open();
	await into('Two');
	await files().setInputFiles(join(at, 'same.bin'));
	await expect.poll(places, { timeout: 40_000 }).toEqual(['Two/same.bin']);
	await page.getByRole('button', { name: 'Back' }).click();
	await into('One');
	await files().setInputFiles(join(at, 'same.bin'));
	await expect.poll(places, { timeout: 40_000 }).toEqual(['One/same.bin', 'Two/same.bin']);
});

test('cancelled in one folder, what was cut off in another can still go on', async () => {
	await begin();
	const at = tree({ 'same.bin': randomBytes(10 << 20), 'slow.txt': 'goes first' });
	for (const name of ['One', 'Two']) await make(name);
	await into('One');
	const patches = await cutAfterOne();
	await files().setInputFiles(join(at, 'same.bin'));
	await expect.poll(patches, { timeout: 20_000 }).toBeGreaterThan(1);
	await page.unroute('**/api/v1/uploads/*');
	await open();
	const seen = { posts: 0, deletes: 0, held: 0 };
	let go = () => {};
	const waits = new Promise<void>((done) => (go = done));
	await page.route('**/api/v1/uploads', (r) => (seen.posts++, r.continue()));
	await page.route('**/api/v1/uploads/*', async (route) => {
		if (route.request().method() === 'DELETE') seen.deletes++;
		if (route.request().method() === 'PATCH' && !seen.held++) await waits;
		await route.continue();
	});
	await into('Two');
	await files().setInputFiles(join(at, 'slow.txt'));
	await expect.poll(() => seen.held).toBe(1);
	await files().setInputFiles(join(at, 'same.bin'));
	await page.getByRole('button', { name: 'Cancel same.bin' }).click();
	await expect(page.getByRole('button', { name: 'Cancel same.bin' })).toHaveCount(0);
	await page.waitForTimeout(500);
	go();
	await expect.poll(places, { timeout: 20_000 }).toEqual(['Two/slow.txt']);
	await page.getByRole('button', { name: 'Back' }).click();
	await into('One');
	await files().setInputFiles(join(at, 'same.bin'));
	await expect.poll(places, { timeout: 40_000 }).toEqual(['One/same.bin', 'Two/slow.txt']);
	expect([seen.posts, seen.deletes]).toEqual([1, 0]); // it went on where it was
});

test('what a phone drops while a file goes in stops nothing', async () => {
	const phone = ed25519.utils.randomSecretKey();
	await begin([{ key: Buffer.from(ed25519.getPublicKey(phone)).toString('base64'), name: 'Test phone' }]);
	const at = tree({ 'slow.bin': randomBytes(1 << 20), 'next.txt': 'after it' });
	let go = () => {}, held = 0;
	const waits = new Promise<void>((done) => (go = done));
	await page.route('**/api/v1/uploads/*', async (route) => {
		if (route.request().method() === 'PATCH' && !held++) await waits;
		await route.continue();
	});
	await files().setInputFiles(join(at, 'slow.bin'));
	await expect.poll(() => held).toBe(1);
	await droppedInto(page, keys, phone, 'photo.jpg', 'a photo', 1000, 'Backups/Phone/Camera');
	go();
	await expect(row('slow.bin')).toBeVisible({ timeout: 20_000 });
	await files().setInputFiles(join(at, 'next.txt'));
	await expect.poll(places, { timeout: 20_000 }).toEqual(['Backups/Phone/Camera/photo.jpg', 'next.txt', 'slow.bin']);
});

test('a folder goes in with its folders, dropped or chosen, and the server learns no name of it', async () => {
	await begin();
	const at = tree({ 'Taxes/2025/letter.txt': 'the refund', 'Taxes/2025/scan/page 1.txt': 'one', 'Taxes/notes.txt': 'call them', 'other/x.txt': 'x' });
	const sent: string[] = [];
	page.on('request', (r) => sent.push(`${r.url()} ${JSON.stringify(r.headers())} ${r.postData() ?? ''}`));
	await folder().setInputFiles(join(at, 'Taxes'));
	await expect.poll(places, { timeout: 30_000 }).toEqual(['Taxes/2025/letter.txt', 'Taxes/2025/scan/page 1.txt', 'Taxes/notes.txt']);
	const got = (await inside())['Taxes/2025/letter.txt'];
	expect([got.size, got.mtime]).toEqual([10, day.getTime()]);
	await into('Taxes');
	await expect(row('notes.txt')).toBeVisible();
	await into('2025');
	await expect(row('scan')).toBeVisible();
	await row('letter.txt').getByRole('button', { name: /More actions/ }).click();
	const [d] = await Promise.all([page.waitForEvent('download'), page.getByRole('menuitem', { name: 'Download' }).click()]);
	expect(readFileSync(await d.path(), 'utf8')).toBe('the refund');

	// Dropped while a folder is open, it goes into that one. The browser gives entries, not paths.
	await page.evaluate(() => {
		const file = (name: string, text: string) => ({ isFile: true, isDirectory: false, name, file: (ok: (f: File) => void) => ok(new File([text], name, { lastModified: 1_700_000_000_000 })) });
		const dir = (name: string, all: unknown[]) => ({ isFile: false, isDirectory: true, name, createReader: () => { let left = [all, []]; return { readEntries: (ok: (e: unknown[]) => void) => ok(left.shift() ?? []) }; } });
		const drop = new Event('drop', { bubbles: true, cancelable: true });
		const entries = [dir('Reisen', [file('ticket.txt', 'two seats'), dir('Cafe\u0301', [file('menu.txt', 'cake')])]), file('loose.txt', 'beside them')];
		Object.defineProperty(drop, 'dataTransfer', { value: { items: entries.map((e) => ({ kind: 'file', webkitGetAsEntry: () => e })), files: [], types: ['Files'] } });
		document.querySelector('[role=region][aria-label=Vault]')!.dispatchEvent(drop);
	});
	await expect.poll(async () => (await places()).filter((p) => p.startsWith('Taxes/2025/')), { timeout: 30_000 }).toEqual(['Taxes/2025/Reisen/Caf\u00e9/menu.txt', 'Taxes/2025/Reisen/ticket.txt', 'Taxes/2025/letter.txt', 'Taxes/2025/loose.txt', 'Taxes/2025/scan/page 1.txt']);
	const said = sent.join('\n');
	for (const word of ['Taxes', 'letter', 'refund', 'Reisen', 'ticket', 'two seats', 'scan', 'loose']) {
		expect(said).not.toContain(word);
		expect(said).not.toContain(Buffer.from(word).toString('base64').replace(/=+$/, '').slice(0, -1));
	}
});

test('a folder added again sends only what is not there yet', async () => {
	await begin();
	const at = tree({ 'Work/a.txt': 'a', 'Work/deep/b.txt': 'b', 'Work/deep/c.bin': randomBytes(10 << 20) });
	const patches = await cutAfterOne();
	await folder().setInputFiles(join(at, 'Work'));
	await expect.poll(patches, { timeout: 20_000 }).toBeGreaterThan(1);
	await page.unroute('**/api/v1/uploads/*');
	await open(); // the page was closed in the middle
	writeFileSync(join(at, 'Work/new.txt'), 'made since');
	await folder().setInputFiles(join(at, 'Work'));
	const all = ['Work/a.txt', 'Work/deep/b.txt', 'Work/deep/c.bin', 'Work/new.txt'];
	await expect.poll(places, { timeout: 60_000 }).toEqual(all);
	await expect(page.getByRole('list', { name: 'Uploads' })).toHaveCount(0);
	const ids = Object.values(await inside()).map((m) => m.id).sort();
	await folder().setInputFiles(join(at, 'Work'));
	await expect(page.getByText('4 files are in the vault already.')).toBeVisible();
	await page.waitForTimeout(1500);
	expect(Object.values(await inside()).map((m) => m.id).sort()).toEqual(ids);
	// Changed since, it is another file and goes in beside the first.
	writeFileSync(join(at, 'Work/a.txt'), 'another');
	await folder().setInputFiles(join(at, 'Work'));
	await expect.poll(places, { timeout: 30_000 }).toEqual(['Work/a.txt', 'Work/a.txt twice', ...all.slice(1)]);
	const items = (await (await page.request.get(`${vaultAt}/items`)).json()).items as { meta: string }[];
	const made = await Promise.all(items.map((i) => openMeta(keys, i.meta)));
	expect(made.filter((m) => m.type === 'application/x-keptbox-folder').map((m) => (m.folder ? `${m.folder}/` : '') + m.name).sort()).toEqual(['Work', 'Work/deep']); // each once
});

test('hundreds of files at once: the list is asked for a few times, the page shows a few, and all of it can be cancelled', async () => {
	await begin();
	const at = tree(Object.fromEntries(Array.from({ length: 120 }, (_, i) => [`Many/${i % 7}/n${i}.txt`, `text ${i}`])));
	let asked = 0;
	const began = Date.now();
	await page.route(`**${vaultAt}/items`, (r) => (asked++, r.continue()));
	await folder().setInputFiles(join(at, 'Many'));
	const tray = page.getByRole('list', { name: 'Uploads' });
	await expect(tray.getByRole('listitem').nth(5)).toBeVisible();
	expect(await tray.getByRole('listitem').count()).toBeLessThanOrEqual(31);
	await expect.poll(async () => (await places()).length, { timeout: 90_000 }).toBe(120);
	expect(asked).toBeLessThan((Date.now() - began) / 5000 + 4);
	await into('Many');
	for (let i = 0; i < 7; i++) await expect(row(String(i))).toHaveCount(1);

	const more = tree(Object.fromEntries(Array.from({ length: 120 }, (_, i) => [`More/n${i}.txt`, `more ${i}`])));
	await folder().setInputFiles(join(more, 'More'));
	await page.getByRole('button', { name: 'Cancel all' }).click();
	await expect(tray).toHaveCount(0);
	await page.waitForTimeout(1500);
	const now = (await places()).length;
	expect(now).toBeLessThan(240);
	await page.waitForTimeout(1500);
	expect((await places()).length).toBe(now);
	// And the next one goes in.
	await files().setInputFiles(join(tree({ 'last.txt': 'last' }), 'last.txt'));
	await expect.poll(places, { timeout: 20_000 }).toContain('Many/last.txt');
});

test('the same folder added twice at once is there once', async () => {
	await begin();
	const at = tree(Object.fromEntries(Array.from({ length: 60 }, (_, i) => [`Twice/${i % 3}/n${i}.txt`, `text ${i}`])));
	let sent = 0;
	await page.route('**/api/v1/uploads/*', (r) => (r.request().method() === 'PATCH' && sent++, r.continue()));
	await folder().setInputFiles(join(at, 'Twice'));
	for (const some of [12, 25, 40]) {
		await expect.poll(() => sent, { intervals: [20], timeout: 30_000 }).toBeGreaterThan(some);
		await folder().setInputFiles(join(at, 'Twice'));
	}
	await expect(page.getByRole('list', { name: 'Uploads' })).toHaveCount(0, { timeout: 60_000 });
	await expect.poll(async () => (await places()).length, { timeout: 30_000 }).toBeGreaterThanOrEqual(60);
	expect((await places()).filter((p) => p.endsWith(' twice'))).toEqual([]);
	expect(sent).toBe(64); // and its four folders
});

test('a folder added before the vault knows what it has waits for that, and sends nothing when it does not come', async () => {
	await begin();
	const at = tree({ 'Early/a.txt': 'a', 'Early/deep/b.txt': 'b' });
	await folder().setInputFiles(join(at, 'Early'));
	const all = ['Early/a.txt', 'Early/deep/b.txt'];
	await expect.poll(places, { timeout: 30_000 }).toEqual(all);
	await expect(page.getByRole('list', { name: 'Uploads' })).toHaveCount(0);
	const ids = Object.values(await inside()).map((m) => m.id).sort();
	let posts = 0;
	const unlock = async () => {
		await page.goto('/vault');
		await page.getByLabel('Vault password', { exact: true }).fill(password, { timeout: 20_000 });
		await page.getByRole('button', { name: 'Open the vault' }).click();
		await expect(page.getByRole('button', { name: 'Lock', exact: true })).toBeVisible({ timeout: 60_000 });
	};
	await page.route('**/api/v1/uploads', (r) => (posts++, r.continue()));

	let go = () => {};
	const waits = new Promise<void>((done) => (go = done));
	await page.route(`**${vaultAt}/items`, async (r) => (await waits, r.continue()));
	await unlock();
	await folder().setInputFiles(join(at, 'Early'));
	await page.waitForTimeout(700);
	go();
	await expect(page.getByText('2 files are in the vault already.')).toBeVisible();
	await page.unroute(`**${vaultAt}/items`);

	await page.route(`**${vaultAt}/items`, (r) => r.abort());
	await unlock();
	await folder().setInputFiles(join(at, 'Early'));
	await expect(page.getByText('Cannot reach the server.').first()).toBeVisible();
	await page.waitForTimeout(700);
	await page.unroute(`**${vaultAt}/items`);
	expect(posts).toBe(0);
	expect(Object.values(await inside()).map((m) => m.id).sort()).toEqual(ids);
	await folder().setInputFiles(join(at, 'Early')); // the line is there again: it is read then
	await expect(page.getByText('2 files are in the vault already.')).toBeVisible();
	expect(posts).toBe(0);
});

test('locked and opened again while its list hangs, the vault reads it anew', async () => {
	await begin();
	await files().setInputFiles(join(tree({ 'here.txt': 'here' }), 'here.txt'));
	await expect(row('here.txt')).toBeVisible();
	let asked = 0;
	await page.route(`**${vaultAt}/items`, (r) => (asked++ ? r.continue() : undefined)); // the first is never answered
	await page.goto('/vault');
	for (let i = 0; i < 2; i++) {
		await expect(page.getByLabel('Vault password', { exact: true })).toHaveValue('', { timeout: 20_000 }); // locked, nothing of it is left
		await page.getByLabel('Vault password', { exact: true }).fill(password);
		await page.getByRole('button', { name: 'Open the vault' }).click();
		await expect(page.getByRole('button', { name: 'Lock', exact: true })).toBeVisible({ timeout: 60_000 });
		if (i) break;
		await expect.poll(() => asked).toBe(1);
		await page.getByRole('button', { name: 'Lock', exact: true }).click();
	}
	await expect(row('here.txt')).toBeVisible();
});

test('a name too long for the vault is said before anything goes', async () => {
	await begin();
	const at = tree({ 'ok.txt': 'ok' });
	let posts = 0;
	await page.route('**/api/v1/uploads', (r) => (posts++, r.continue()));
	await page.evaluate(() => {
		const long = Array.from({ length: 40 }, () => 'ş'.repeat(100));
		const file = { isFile: true, isDirectory: false, name: 'x.txt', file: (ok: (f: File) => void) => ok(new File(['x'], 'x.txt')) };
		let entry: unknown = file;
		for (const name of long) {
			const inner = entry;
			entry = { isFile: false, isDirectory: true, name, createReader: () => { const left = [[inner], []]; return { readEntries: (ok: (e: unknown[]) => void) => ok(left.shift() ?? []) }; } };
		}
		const drop = new Event('drop', { bubbles: true, cancelable: true });
		Object.defineProperty(drop, 'dataTransfer', { value: { items: [{ kind: 'file', webkitGetAsEntry: () => entry }], files: [], types: ['Files'] } });
		document.querySelector('[role=region][aria-label=Vault]')!.dispatchEvent(drop);
	});
	await expect(page.getByText('Its name and folders are too long for the vault.')).toBeVisible({ timeout: 30_000 });
	expect(await places()).toEqual([]);
	await files().setInputFiles(join(at, 'ok.txt'));
	await expect.poll(places, { timeout: 20_000 }).toEqual(['ok.txt']);
});

test('one taken off the list is told so by a number in the open, and the others keep theirs', async () => {
	const two = [1, 2].map(() => ed25519.getPublicKey(ed25519.utils.randomSecretKey()));
	const number = (k: Uint8Array) => createHash('sha256').update(k).digest().subarray(0, 8).toString('base64');
	await begin(two.map((k, i) => ({ key: Buffer.from(k).toString('base64'), name: `Computer ${i + 1}` })));
	await page.getByRole('button', { name: 'Devices' }).click();
	await page.getByRole('menuitem', { name: 'Stop Computer 1 backing up here' }).click();
	await page.getByRole('dialog').getByRole('button', { name: 'Stop' }).click();
	await expect(page.getByText('Computer 1 no longer backs up here.')).toBeVisible();
	expect(JSON.parse((await stored()).header).dropper_ids).toEqual([number(two[1])]);
});
