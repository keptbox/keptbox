import { expect, test, type Page } from './test.ts';
import { signedIn } from './helpers.ts';
import { mkdtempSync, mkdirSync, readFileSync, utimesSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { crc32, deflateSync } from 'node:zlib';

// One server, one account, steps in order — like a person's first session.
test.describe.configure({ mode: 'serial' });

// Minimal encoders so the test needs no binary fixtures.
function png(w: number, h: number, [r, g, b]: number[]): Buffer {
	const stride = w * 3 + 1;
	const raw = Buffer.alloc(stride * h);
	for (let y = 0; y < h; y++) for (let x = 0; x < w; x++) raw.set([r, g, b], y * stride + 1 + x * 3);
	const chunk = (type: string, data: Buffer) => {
		const len = Buffer.alloc(4);
		len.writeUInt32BE(data.length);
		const body = Buffer.concat([Buffer.from(type), data]);
		const crc = Buffer.alloc(4);
		crc.writeUInt32BE(crc32(body) >>> 0);
		return Buffer.concat([len, body, crc]);
	};
	const ihdr = Buffer.alloc(13);
	ihdr.writeUInt32BE(w, 0);
	ihdr.writeUInt32BE(h, 4);
	ihdr[8] = 8;
	ihdr[9] = 2;
	return Buffer.concat([Buffer.from('89504e470d0a1a0a', 'hex'), chunk('IHDR', ihdr), chunk('IDAT', deflateSync(raw)), chunk('IEND', Buffer.alloc(0))]);
}

function zip(files: Record<string, string>): Buffer {
	const locals: Buffer[] = [];
	const centrals: Buffer[] = [];
	let offset = 0;
	for (const [name, text] of Object.entries(files)) {
		const nameB = Buffer.from(name);
		const data = Buffer.from(text);
		const crc = crc32(data) >>> 0;
		const lh = Buffer.alloc(30);
		lh.writeUInt32LE(0x04034b50, 0);
		lh.writeUInt16LE(20, 4);
		lh.writeUInt16LE(0x0800, 6);
		lh.writeUInt32LE(crc, 14);
		lh.writeUInt32LE(data.length, 18);
		lh.writeUInt32LE(data.length, 22);
		lh.writeUInt16LE(nameB.length, 26);
		const local = Buffer.concat([lh, nameB, data]);
		const ch = Buffer.alloc(46);
		ch.writeUInt32LE(0x02014b50, 0);
		ch.writeUInt16LE(20, 4);
		ch.writeUInt16LE(20, 6);
		ch.writeUInt16LE(0x0800, 8);
		ch.writeUInt32LE(crc, 16);
		ch.writeUInt32LE(data.length, 20);
		ch.writeUInt32LE(data.length, 24);
		ch.writeUInt16LE(nameB.length, 28);
		ch.writeUInt32LE(offset, 42);
		centrals.push(Buffer.concat([ch, nameB]));
		locals.push(local);
		offset += local.length;
	}
	const cd = Buffer.concat(centrals);
	const end = Buffer.alloc(22);
	end.writeUInt32LE(0x06054b50, 0);
	end.writeUInt16LE(centrals.length, 8);
	end.writeUInt16LE(centrals.length, 10);
	end.writeUInt32LE(cd.length, 12);
	end.writeUInt32LE(offset, 16);
	return Buffer.concat([...locals, cd, end]);
}

const user = { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' };
let page: Page;

test.beforeAll(async ({ browser }) => {
	page = await browser.newPage();
});

const row = (name: string) => page.getByRole('row').filter({ has: page.getByText(name, { exact: true }) });

async function uploadsDone() {
	await expect(page.getByRole('region', { name: 'Uploads' })).toContainText(/complete/, { timeout: 30_000 });
}

/** The sort panel (K1742): the order chosen by its name; a second click on it turns it. */
async function sortBy(p: Page, label: string) {
	await p.getByRole('button', { name: 'Sort by' }).click();
	await p.getByRole('menuitemradio', { name: label }).click();
	await p.keyboard.press('Escape');
}

test('first visit leads to setup and creates the admin', async () => {
	await page.goto('/');
	await expect(page).toHaveURL(/\/setup$/);
	// The database first, the built-in one chosen, told so that it helps to choose (K1730).
	await expect(page.getByText('Which database should KeptBox use?')).toBeVisible();
	await expect(page.getByRole('radio', { name: /Built in \(SQLite\)/ })).toHaveAttribute('aria-checked', 'true');
	await expect(page.getByRole('radio', { name: /^PostgreSQL/ })).toContainText('For many people at once');
	await page.getByRole('button', { name: 'Continue' }).click();
	await page.getByLabel('Username').fill(user.username);
	await page.getByLabel('Email').fill(user.email);
	await page.getByLabel('Password').fill(user.password);
	// Asked here, on unless turned off (ADR 0049).
	const tell = page.getByRole('checkbox', { name: /Tell me when a new version is out/ });
	await expect(tell).toBeChecked();
	await tell.uncheck();
	await page.getByRole('button', { name: 'Create account' }).click();
	await expect.poll(async () => (await (await page.request.get('/api/v1/admin/updates')).json()).check).toBe(false);
	// Then finding faces, the one for this machine's memory chosen already and marked (the owner, 2026-12-09);
	// Light chosen here, as the test server's memory would choose differently on another machine.
	await expect(page.getByRole('heading', { name: 'Find the people in your photos?' })).toBeVisible();
	const models = page.getByRole('radiogroup', { name: 'Face model' });
	await expect(models.getByRole('radio')).toHaveCount(3);
	const marked = models.getByRole('radio').filter({ hasText: 'Recommended for this server' });
	await expect(marked).toHaveCount(1);
	await expect(marked).toHaveAttribute('aria-checked', 'true');
	await expect(page.getByText(/This server has .+ of memory\./)).toBeVisible();
	await models.getByRole('radio', { name: /^Light \(SFace\)/ }).click();
	await expect(models.getByRole('radio', { name: /^Light \(SFace\)/ })).toHaveAttribute('aria-checked', 'true');
	const chosen = page.waitForRequest((r) => r.method() === 'PUT' && r.url().endsWith('/api/v1/admin/faces'));
	await page.getByRole('button', { name: 'Continue' }).click();
	expect((await chosen).postDataJSON()).toEqual({ model: 'light' });
	// One more step: files from elsewhere, now or later (K1041).
	await expect(page.getByRole('heading', { name: 'Files from elsewhere?' })).toBeVisible();
	await page.getByRole('button', { name: 'Later' }).click();
	await expect(page).toHaveURL(/\/$/);
	await expect(page.getByText('Drop files here to get started')).toBeVisible();
});

test('creates a folder', async () => {
	await page.getByRole('button', { name: 'New folder' }).click();
	// There at once, chosen, its name written in its row (K1030).
	const input = page.getByRole('textbox', { name: 'Folder name' });
	await expect(input).toHaveValue('New folder');
	await expect(input).toBeFocused();
	await input.fill('Projects');
	await page.keyboard.press('Enter');
	await expect(row('Projects')).toBeVisible();

	// Same name in different case is refused with a clear message.
	await page.getByRole('button', { name: 'New folder' }).click();
	await page.getByRole('textbox', { name: 'Folder name' }).fill('projects');
	await page.keyboard.press('Enter');
	await expect(page.getByRole('alert')).toContainText('already exists');
});

test('uploads files', async () => {
	await page.locator('input[type=file][multiple]:not([accept])').setInputFiles([
		{ name: 'notes.txt', mimeType: 'text/plain', buffer: Buffer.from('hello kept') },
		{ name: 'Fotoğraf listesi.txt', mimeType: 'text/plain', buffer: Buffer.from('ünicode') }
	]);
	await uploadsDone();
	await expect(row('notes.txt')).toBeVisible();
	await expect(row('Fotoğraf listesi.txt')).toBeVisible();
	await page.getByRole('region', { name: 'Uploads' }).getByRole('button', { name: 'Close' }).click();
});

// The server takes no date before 1970 and none ahead of its clock: such a file goes without one, rather than not at all.
test('a file with an impossible date is uploaded too', async () => {
	const me = await (await page.request.get('/api/v1/me')).json();
	const dir = await (await page.request.post(`/api/v1/nodes/${me.root_id}/children`, { data: { name: 'Impossible dates', kind: 'dir' } })).json();
	await page.goto(`/folder/${dir.id}`);
	const at = mkdtempSync(join(tmpdir(), 'kept-dates-'));
	const files = Object.entries({ 'old.txt': -147_000_000, 'zero.txt': 0, 'ahead.txt': Date.now() / 1000 + 400 * 86400 }).map(([name, seconds]) => {
		writeFileSync(join(at, name), name);
		utimesSync(join(at, name), seconds, seconds);
		return join(at, name);
	});
	await page.locator('input[type=file][multiple]:not([accept])').setInputFiles(files);
	await uploadsDone();
	const there = (await (await page.request.get(`/api/v1/nodes/${dir.id}/children`)).json()).items as { name: string }[];
	expect(there.map((n) => n.name).sort()).toEqual(['ahead.txt', 'old.txt', 'zero.txt']);
	await page.getByRole('region', { name: 'Uploads' }).getByRole('button', { name: 'Close' }).click();
	await page.goto('/');
});

// K1801: in a long folder, what was just uploaded is brought into view and lit up, not left below.
test('a file uploaded into a long folder is shown and lit up', async () => {
	const me = await (await page.request.get('/api/v1/me')).json();
	const long = await (await page.request.post(`/api/v1/nodes/${me.root_id}/children`, { data: { name: 'Long K1801', kind: 'dir' } })).json();
	for (let i = 0; i < 60; i++) {
		await page.request.post(`/api/v1/nodes/${long.id}/children`, { data: { name: `a folder ${String(i).padStart(2, '0')}`, kind: 'dir' } });
	}
	await page.setViewportSize({ width: 1280, height: 600 });
	await page.goto(`/folder/${long.id}`);
	await expect(row('a folder 00')).toBeVisible();
	await page.locator('input[type=file][multiple]:not([accept])').setInputFiles([{ name: 'zz-last-k1801.txt', mimeType: 'text/plain', buffer: Buffer.from('new') }]);
	await uploadsDone();
	const landed = page.locator('[data-node][data-found]').filter({ hasText: 'zz-last-k1801.txt' });
	await expect(landed).toBeVisible();
	await expect(landed).toBeInViewport();
	await page.getByRole('region', { name: 'Uploads' }).getByRole('button', { name: 'Close' }).click();
	await page.setViewportSize({ width: 1280, height: 720 });
	await page.goto('/');
});

// The owner (2026-12-06): a ".key" showed a slides icon. Keys, scripts and other everyday kinds have their own:
// since 2026-12-21 a page in the type's colour with its letters on it.
test('keys, scripts and other kinds have icons of their own', async () => {
	const me = await (await page.request.get('/api/v1/me')).json();
	const dir = await (await page.request.post(`/api/v1/nodes/${me.root_id}/children`, { data: { name: 'Kinds 55', kind: 'dir' } })).json();
	await page.goto(`/folder/${dir.id}`);
	const kinds: Record<string, string> = {
		'signing.key': 'KEY', 'server.pem': 'KEY', 'deploy.sh': '>_', 'party.ics': 'CAL',
		'mum.vcf': 'VCF', 'film.srt': 'SUB', 'walk.gpx': 'MAP', 'letter.eml': 'MAIL', 'deck.pptx': 'PPT'
	};
	await page.locator('input[type=file][multiple]:not([accept])').setInputFiles(
		Object.keys(kinds).map((name) => ({ name, mimeType: 'application/octet-stream', buffer: Buffer.from(name) }))
	);
	await uploadsDone();
	await page.getByRole('region', { name: 'Uploads' }).getByRole('button', { name: 'Close' }).click();
	for (const [name, letters] of Object.entries(kinds)) await expect(row(name).locator('svg[data-type] text')).toHaveText(letters);
	await page.goto('/');
});

test('uploads a folder tree into a subfolder', async () => {
	await row('Projects').click();
	await expect(page.getByRole('navigation', { name: 'Breadcrumb' })).toContainText('Projects');

	const dir = mkdtempSync(join(tmpdir(), 'kept-e2e-'));
	mkdirSync(join(dir, 'site', 'img'), { recursive: true });
	writeFileSync(join(dir, 'site', 'index.md'), '# site');
	writeFileSync(join(dir, 'site', 'img', 'logo.txt'), 'logo');
	await page.locator('input[type=file][webkitdirectory]').setInputFiles(join(dir, 'site'));
	await uploadsDone();

	await expect(row('site')).toBeVisible();
	await row('site').click();
	await expect(row('index.md')).toBeVisible();
	await row('img').click();
	await expect(row('logo.txt')).toBeVisible();
	await page.getByRole('region', { name: 'Uploads' }).getByRole('button', { name: 'Close' }).click();
	await page.getByRole('navigation', { name: 'Breadcrumb' }).getByRole('link', { name: 'My files' }).click();
});

test('renames with F2', async () => {
	await row('notes.txt').click({ modifiers: ['ControlOrMeta'] });
	await page.keyboard.press('F2');
	const input = page.getByRole('dialog').getByRole('textbox');
	await expect(input).toHaveValue('notes.txt');
	await input.fill('readme.txt');
	await page.getByRole('dialog').getByRole('button', { name: 'Rename' }).click(); // the rows have one too
	await expect(row('readme.txt')).toBeVisible();
	await expect(row('notes.txt')).toHaveCount(0);
});

test('downloads a file', async () => {
	await row('readme.txt').click({ button: 'right' });
	const [download] = await Promise.all([page.waitForEvent('download'), page.getByRole('menuitem', { name: 'Download' }).click()]);
	expect(download.suggestedFilename()).toBe('readme.txt');
	expect(readFileSync(await download.path(), 'utf8')).toBe('hello kept');
});

test('moves to trash, restores, deletes forever', async () => {
	await row('readme.txt').click({ button: 'right' });
	await page.getByRole('menuitem', { name: 'Move to trash' }).click();
	await expect(row('readme.txt')).toHaveCount(0);

	await page.getByRole('link', { name: 'Trash' }).click();
	await expect(row('readme.txt')).toBeVisible();
	await row('readme.txt').click({ button: 'right' });
	await page.getByRole('menuitem', { name: 'Restore' }).click();
	await expect(page.getByText('Trash is empty')).toBeVisible();

	await page.getByRole('link', { name: 'My files' }).click();
	await expect(row('readme.txt')).toBeVisible();

	await row('readme.txt').click({ modifiers: ['ControlOrMeta'] });
	await page.keyboard.press('Delete');
	await expect(row('readme.txt')).toHaveCount(0);
	await page.getByRole('link', { name: 'Trash' }).click();
	await page.getByRole('button', { name: 'Empty trash' }).click();
	await page.getByRole('dialog').getByRole('button', { name: 'Empty trash' }).click();
	await expect(page.getByText('Trash is empty')).toBeVisible();
	await page.getByRole('link', { name: 'My files' }).click();
});

test('deleting much for good says how far it is, and leaves the pages usable', async () => {
	// The server's own progress is over in a moment with a test's few files: its answers are played here.
	// Each stays until it was seen, however slow the machine.
	let answer = { items: 1, files: 0, done: 0 };
	await page.route('**/api/v1/trash/deleting', (route) => route.fulfill({ json: answer }));
	await page.goto('/trash');
	const line = page.locator('[data-deleting]');
	await expect(line).toContainText('Deleting for good…');
	answer = { items: 1, files: 50000, done: 12340 };
	await expect(line).toContainText('Deleting for good: 12,340 of 50,000 files');
	answer = { items: 1, files: 50000, done: 49000 };
	await expect(line).toContainText('49,000');
	await page.goto('/storage');
	await expect(line).toContainText('49,000');
	answer = { items: 0, files: 0, done: 0 };
	await expect(line).toHaveCount(0);
	await page.unroute('**/api/v1/trash/deleting');
	// With nothing under way there is no such line.
	await page.goto('/trash');
	await expect(page.locator('[data-trash-rule]')).toBeVisible();
	await expect(line).toHaveCount(0);
	await page.goto('/');
});

test('a large upload survives a dropped connection', async () => {
	const big = Buffer.alloc(40 * 1024 * 1024, 7); // two 32 MB chunks
	let dropped = false;
	await page.route('**/api/v1/uploads/*', async (route) => {
		if (route.request().method() === 'PATCH' && !dropped) {
			dropped = true;
			await route.abort('connectionreset');
			return;
		}
		await route.continue();
	});
	await page.locator('input[type=file][multiple]:not([accept])').setInputFiles([{ name: 'video.bin', mimeType: 'application/octet-stream', buffer: big }]);
	await uploadsDone();
	await page.unroute('**/api/v1/uploads/*');
	expect(dropped).toBe(true);
	await expect(row('video.bin')).toContainText('40 MB');
});

test('session survives a reload; sign out and back in', async () => {
	await page.reload();
	await expect(row('Projects')).toBeVisible();

	await page.getByRole('button', { name: /^Account/ }).click();
	await page.getByRole('menuitem', { name: /Sign out/ }).click();
	await expect(page).toHaveURL(/\/login/);

	await page.goto('/trash');
	await expect(page).toHaveURL(/\/login\?next=%2Ftrash/);
	await page.getByLabel('Username or email').fill(user.username);
	await page.getByLabel('Password').fill('wrong password');
	await page.getByRole('button', { name: 'Sign in', exact: true }).click();
	await expect(page.getByRole('alert')).toContainText('wrong username or password');
	await page.getByLabel('Password').fill(user.password);
	await page.getByRole('button', { name: 'Sign in', exact: true }).click();
	await expect(page).toHaveURL(/\/trash$/);
});

test('files copied onto the server appear without a reload', async () => {
	await page.goto('/');
	await expect(row('Projects')).toBeVisible();
	const userDir = join(process.cwd(), '..', '.e2e-data', 'files', user.username);
	mkdirSync(join(userDir, 'From the NAS'), { recursive: true });
	writeFileSync(join(userDir, 'From the NAS', 'scan.pdf'), '%PDF-1.4 test');
	writeFileSync(join(userDir, 'copied-by-hand.txt'), 'hi');
	await expect(row('copied-by-hand.txt')).toBeVisible({ timeout: 10_000 });
	await expect(row('From the NAS')).toBeVisible();
	await row('From the NAS').click();
	await expect(row('scan.pdf')).toBeVisible();
	await page.getByRole('navigation', { name: 'Breadcrumb' }).getByRole('link', { name: 'My files' }).click();
});

test('previews images, text, archives and refuses to run scripts', async () => {
	await page.goto('/');
	await expect(row('Projects')).toBeVisible();
	await page.locator('input[type=file][multiple]:not([accept])').setInputFiles([
		{ name: 'sunset.png', mimeType: 'image/png', buffer: png(640, 360, [230, 120, 40]) },
		{ name: 'todo.md', mimeType: 'text/markdown', buffer: Buffer.from('# To do\n- ship it\n') },
		{ name: 'bundle.zip', mimeType: 'application/zip', buffer: zip({ 'docs/guide.txt': 'guide text', 'a.bin': 'xyz' }) },
		{ name: 'blob.dat', mimeType: 'application/octet-stream', buffer: Buffer.from([0, 1, 2, 3, 0, 0, 255]) },
		{ name: 'evil.html', mimeType: 'text/html', buffer: Buffer.from('<h1>hi</h1><script>window.__pwned = true; document.title = "pwned"</script>') }
	]);
	await uploadsDone();
	await page.getByRole('region', { name: 'Uploads' }).getByRole('button', { name: 'Close' }).click();

	// Thumbnails in the grid.
	await page.getByRole('button', { name: 'Grid view' }).click();
	const thumb = page.locator('img[src*="/thumbnail"]');
	await expect(thumb).toHaveCount(1);
	// With a srcset naturalWidth is scaled to the room: what counts is that it loaded, and which one.
	await expect.poll(() => thumb.evaluate((i: HTMLImageElement) => i.complete && i.naturalWidth > 0)).toBe(true);
	expect(await thumb.evaluate((i: HTMLImageElement) => i.currentSrc)).toContain('thumbnail?size=');
	await page.getByRole('button', { name: 'List view' }).click();

	// Image, then the next file with the arrow key.
	await row('sunset.png').click();
	const viewer = page.getByRole('dialog', { name: 'sunset.png' });
	const img = viewer.getByRole('img', { name: 'sunset.png' });
	await expect(img).toBeVisible();
	await expect.poll(() => img.evaluate((i: HTMLImageElement) => i.naturalWidth)).toBe(640);
	await page.screenshot({ path: 'test-results/review-viewer.png' });
	await page.keyboard.press('ArrowRight');
	const todo = page.getByRole('dialog', { name: 'todo.md' });
	await expect(todo.getByText('ship it')).toBeVisible();
	await page.keyboard.press('ArrowLeft');
	await expect(page.getByRole('dialog', { name: 'sunset.png' })).toBeVisible();
	await page.keyboard.press('Escape');
	await expect(page.getByRole('dialog', { name: 'sunset.png' })).toHaveCount(0);

	// Archive: list it, download one file out of it.
	await row('bundle.zip').click();
	const arc = page.getByRole('dialog', { name: 'bundle.zip' });
	await expect(arc.getByText('docs/guide.txt')).toBeVisible();
	const [dl] = await Promise.all([page.waitForEvent('download'), arc.getByRole('link', { name: 'Download docs/guide.txt' }).click()]);
	expect(dl.suggestedFilename()).toBe('guide.txt');
	expect(readFileSync(await dl.path(), 'utf8')).toBe('guide text');
	await page.keyboard.press('Escape');

	// Binary files get an honest "no preview", with a download.
	await row('blob.dat').click();
	await expect(page.getByRole('dialog', { name: 'blob.dat' }).getByText('No preview available')).toBeVisible();
	await page.keyboard.press('Escape');

	// HTML is shown as text; its script never runs.
	await row('evil.html').click();
	const evil = page.getByRole('dialog', { name: 'evil.html' });
	await expect(evil.getByText('window.__pwned = true', { exact: false })).toBeVisible();
	expect(await page.evaluate(() => (window as unknown as { __pwned?: boolean }).__pwned)).toBeUndefined();
	expect(await page.title()).not.toBe('pwned');
	await page.keyboard.press('Escape');
});

async function createLink(itemName: string, setup?: () => Promise<void>): Promise<string> {
	await row(itemName).click({ button: 'right' });
	await page.getByRole('menuitem', { name: 'Share link…' }).click();
	const dlg = page.getByRole('dialog', { name: `Share ${itemName}` });
	await expect(dlg).toBeVisible();
	const before = await dlg.getByRole('textbox', { name: 'Link', exact: true }).count();
	if (setup) await setup();
	await dlg.getByRole('button', { name: 'Create and copy link' }).click();
	await expect(dlg.getByRole('textbox', { name: 'Link', exact: true })).toHaveCount(before + 1);
	const url = await dlg.getByRole('textbox', { name: 'Link', exact: true }).first().inputValue();
	await dlg.getByRole('button', { name: 'Close' }).click();
	expect(url).toMatch(/\/s\/[A-Za-z0-9_-]{43}$/);
	return url;
}

test('shares a folder with a stranger', async ({ browser }) => {
	await page.goto('/');
	const url = await createLink('Projects');

	const stranger = await (await browser.newContext()).newPage();
	await stranger.goto(url);
	await expect(stranger.getByText(/Shared by|alice/)).toHaveCount(0); // whoever has a link learns not who shared it (K716)
	const srow = (name: string) => stranger.getByRole('row').filter({ has: stranger.getByText(name, { exact: true }) });
	await expect(srow('site')).toBeVisible();
	await srow('site').click();
	await expect(srow('index.md')).toBeVisible();
	await srow('index.md').click();
	// Markdown opens as a preview, its heading a heading (text editor, 2026-12-20).
	await expect(stranger.getByRole('dialog', { name: 'index.md' }).getByRole('heading', { name: 'site', exact: true })).toBeVisible();
	await stranger.keyboard.press('Escape');
	// The stranger is not signed in: the owner's app stays closed.
	await stranger.goto('/');
	await expect(stranger).toHaveURL(/\/login/);
	await stranger.context().close();
});

test('password-protected link to a file', async ({ browser }) => {
	await page.goto('/');
	const url = await createLink('copied-by-hand.txt', async () => {
		const dlg = page.getByRole('dialog', { name: 'Share copied-by-hand.txt' });
		await dlg.getByLabel('Require a password').check();
		await dlg.getByLabel('Link password').fill('letmein');
	});
	const stranger = await (await browser.newContext()).newPage();
	await stranger.goto(url);
	await expect(stranger.getByText('This link is protected')).toBeVisible();
	await expect(stranger.getByText('copied-by-hand.txt')).toHaveCount(0);
	await stranger.getByLabel('Password').fill('nope');
	await stranger.getByRole('button', { name: 'Open' }).click();
	await expect(stranger.getByRole('alert')).toContainText('wrong password');
	await stranger.getByLabel('Password').fill('letmein');
	await stranger.getByRole('button', { name: 'Open' }).click();
	await expect(stranger.getByRole('heading', { name: 'copied-by-hand.txt' })).toBeVisible();
	const [dl] = await Promise.all([stranger.waitForEvent('download'), stranger.getByRole('button', { name: 'Download' }).click()]);
	expect(readFileSync(await dl.path(), 'utf8')).toBe('hi');
	await stranger.context().close();
});

test('upload-only link, then turning it off', async ({ browser }) => {
	await page.goto('/');
	const url = await createLink('From the NAS', async () => {
		const share = page.getByRole('dialog', { name: 'Share From the NAS' });
		await share.getByLabel(/Upload only/).check();
		await expect(share.getByText('What they add takes room in your storage.', { exact: true })).toBeVisible();
	});
	const stranger = await (await browser.newContext()).newPage();
	await stranger.goto(url);
	await expect(stranger.getByRole('heading', { name: 'Send files to “From the NAS”' })).toBeVisible();
	// It does not show what is in the folder.
	await expect(stranger.getByText('scan.pdf')).toHaveCount(0);
	await stranger.locator('input[type=file]').setInputFiles([
		{ name: 'scan.pdf', mimeType: 'application/pdf', buffer: Buffer.from('%PDF-1.4 from a stranger') }
	]);
	await expect(stranger.getByLabel('Sent')).toBeVisible({ timeout: 15_000 });

	// The owner keeps the original and receives the new one under another name.
	await row('From the NAS').click();
	await expect(row('scan (2).pdf')).toBeVisible({ timeout: 10_000 });
	await expect(row('scan.pdf')).toBeVisible();

	// Turning the link off from the Shared links page.
	await page.getByRole('link', { name: 'Shared links' }).click();
	await page.getByRole('button', { name: 'Turn off link to From the NAS' }).click();
	await page.getByRole('dialog').getByRole('button', { name: 'Turn off' }).click();
	await expect(page.getByRole('button', { name: 'Turn off link to From the NAS' })).toHaveCount(0);
	await stranger.reload();
	await expect(stranger.getByText('This link cannot be opened')).toBeVisible();
	await stranger.context().close();
});

test('administration: add a person, they sign in, then get disabled', async ({ browser }) => {
	await page.goto('/');
	// The storage meter shows what the admin's files take.
	await expect(page.getByText('Storage')).toBeVisible();
	await page.getByRole('button', { name: /^Account/ }).click();
	await page.getByRole('menuitem', { name: 'Administration' }).click();
	await expect(page.getByRole('heading', { name: 'Administration' })).toBeVisible();
	await page.getByRole('tab', { name: 'People', exact: true }).click();

	await page.getByRole('button', { name: 'Add person' }).click();
	const add = page.getByRole('dialog', { name: 'Add person' });
	await add.getByLabel('Username').fill('bob');
	await add.getByLabel('Email').fill('bob@example.com');
	await add.getByLabel('Password').fill('first password!');
	await add.getByLabel('Storage quota').selectOption({ label: '5 GB' });
	await add.getByRole('button', { name: 'Add' }).click();
	const bobRow = page.getByRole('row').filter({ hasText: 'bob@example.com' });
	await expect(bobRow).toContainText('of 5 GB');
	await page.screenshot({ path: 'test-results/review-admin.png' });

	const bob = await (await browser.newContext()).newPage();
	await bob.goto('/');
	await bob.getByLabel('Username or email').fill('bob');
	await bob.getByLabel('Password').fill('first password!');
	await bob.getByRole('button', { name: 'Sign in', exact: true }).click();
	await expect(bob.getByText('Drop files here to get started')).toBeVisible();
	await expect(bob.getByText('0 B of 5 GB')).toBeVisible();
	// No administration for members.
	await bob.getByRole('button', { name: /^Account/ }).click();
	await expect(bob.getByRole('menuitem', { name: 'Administration' })).toHaveCount(0);
	await bob.getByRole('menuitem', { name: 'Settings' }).click();
	await bob.getByRole('button', { name: 'Change password', exact: true }).click();
	const pw = bob.getByRole('dialog', { name: 'Change password' });
	await pw.getByLabel('Current password').fill('first password!');
	await pw.getByLabel('New password').fill('bob own password');
	await pw.getByRole('button', { name: 'Save new password' }).click();
	await expect(bob.getByText('Password changed')).toBeVisible();
	await expect(pw).toBeVisible(); // beside the page it stays, and nothing of bob's is shared
	await expect(pw.getByText(/still open to others/)).toHaveCount(0);
	// What is shared stays so with a new password, and is said: whoever knew the old one may have done it (2026-12-26).
	const his = await (await bob.request.get('/api/v1/me')).json();
	const shown = await (await bob.request.post(`/api/v1/nodes/${his.root_id}/children`, { data: { name: 'Shown', kind: 'dir' } })).json();
	expect((await bob.request.post(`/api/v1/nodes/${shown.id}/links`, { data: { allow_download: true } })).ok()).toBe(true);
	await pw.getByLabel('Current password').fill('bob own password');
	await pw.getByLabel('New password').fill('bob own password 2');
	await pw.getByRole('button', { name: 'Save new password' }).click();
	await expect(pw.getByText(/still open to others/)).toBeVisible();
	await expect(pw.getByText('1 link', { exact: true })).toBeVisible();
	await pw.getByRole('button', { name: 'Leave it open' }).click();
	await expect(pw.getByLabel('Current password')).toBeVisible();
	await pw.getByLabel('Current password').fill('bob own password 2');
	await pw.getByLabel('New password').fill('bob own password');
	await pw.getByRole('button', { name: 'Save new password' }).click();
	await pw.getByRole('button', { name: 'Look through it' }).click();
	await expect(bob).toHaveURL(/\/links$/);
	await expect(bob.getByText('Shown')).toBeVisible();

	await bobRow.getByRole('button', { name: 'Edit bob' }).click();
	const edit = page.getByRole('dialog', { name: 'Edit bob' });
	await edit.getByRole('checkbox', { name: /^Disabled/ }).check();
	await edit.getByRole('button', { name: 'Save' }).click();
	await expect(bobRow).toContainText('Disabled');

	await bob.reload();
	await expect(bob).toHaveURL(/\/login/);
	await bob.getByLabel('Username or email').fill('bob');
	await bob.getByLabel('Password').fill('bob own password');
	await bob.getByRole('button', { name: 'Sign in', exact: true }).click();
	await expect(bob.getByRole('alert')).toContainText('disabled');
	await bob.context().close();
	await page.getByRole('link', { name: 'My files' }).click();
});

test('search by name', async () => {
	await page.goto('/');
	await page.getByPlaceholder('Search in KeptBox').fill('INDEX');
	await page.keyboard.press('Enter');
	await expect(page.getByRole('heading', { name: 'Results for “INDEX”' })).toBeVisible();
	await expect(row('index.md')).toBeVisible();
	await row('index.md').click(); // opens the folder it is in
	await expect(page.getByRole('navigation', { name: 'Breadcrumb' })).toContainText('site');
	await page.getByPlaceholder('Search in KeptBox').fill('no such thing here');
	await page.keyboard.press('Enter');
	await expect(page.getByText('Nothing found')).toBeVisible();
	await page.getByRole('link', { name: 'My files' }).click();
});

// Found by the test above on a busy computer: the search that waited for more letters went off after Enter as well, and took back the click on a result.
test('Enter searches once, and going somewhere else is not taken back by a search that still waited', async () => {
	await page.goto('/');
	let asked = 0;
	const count = (r: { url(): string }) => { if (r.url().includes('/api/v1/search?')) asked++; };
	page.on('request', count);
	await page.getByPlaceholder('Search in KeptBox').fill('INDEX');
	await page.keyboard.press('Enter');
	await expect(row('index.md')).toBeVisible();
	await page.waitForTimeout(500); // the time the box waits for more letters, twice
	expect(asked).toBe(1);
	page.off('request', count);
	// A page that takes a moment to come, and letters typed just before going there.
	await page.goto('/');
	const slow = '**/_app/immutable/nodes/*.js';
	await page.route(slow, async (route) => { await new Promise((r) => setTimeout(r, 600)); await route.continue(); });
	await page.getByPlaceholder('Search in KeptBox').fill('IND');
	await page.getByRole('link', { name: 'Trash' }).first().click();
	await expect(page).toHaveURL(/\/trash$/);
	await page.waitForTimeout(500);
	await expect(page).toHaveURL(/\/trash$/);
	await page.unroute(slow);
	await page.goto('/');
});

test('app password, then a file arrives over WebDAV', async ({ playwright }) => {
	await page.goto('/');
	await page.getByRole('button', { name: /^Account/ }).click();
	await page.getByRole('menuitem', { name: 'Settings' }).click();
	await page.getByRole('tab', { name: 'Files' }).click(); // in its tab (K1135)
	await page.getByRole('button', { name: 'App passwords (WebDAV)', exact: true }).click();
	const dlg = page.getByRole('dialog', { name: 'App passwords' });
	await dlg.getByLabel('Device name').fill('e2e laptop');
	await dlg.getByRole('button', { name: 'Create' }).click();
	// The password again first (K1781): a session alone makes no app password.
	const again = page.getByRole('dialog', { name: 'Create app password' });
	await again.getByLabel('Account password').fill(user.password);
	await again.getByRole('button', { name: 'Continue' }).click();
	const secret = await dlg.getByRole('textbox', { name: 'Password', exact: true }).inputValue();
	const url = await dlg.getByRole('textbox', { name: 'Server address' }).inputValue();
	expect(secret).toMatch(/^([a-z2-7]{4}-){7}[a-z2-7]{4}$/);
	expect(url).toMatch(/\/dav\/$/);
	await page.screenshot({ path: 'test-results/review-apppasswords.png' });
	await dlg.getByRole('button', { name: 'Close' }).click();
	await page.getByRole('link', { name: 'My files' }).first().click(); // it turns up here by itself

	const davClient = await playwright.request.newContext({ httpCredentials: { username: 'alice', password: secret, send: 'always' } });
	const put = await davClient.put(url + 'from-webdav.txt', { data: 'sent by a WebDAV client' });
	expect(put.status()).toBe(201);
	await expect(row('from-webdav.txt')).toBeVisible({ timeout: 10_000 });
	await davClient.dispose();
});

test('passkey: add one, sign out, sign in without a password', async ({ browser }) => {
	// WebAuthn needs a domain name: localhost, not 127.0.0.1.
	const base = test.info().project.use.baseURL!.replace('127.0.0.1', 'localhost');
	const ctx = await browser.newContext();
	const p = await ctx.newPage();
	const cdp = await ctx.newCDPSession(p);
	await cdp.send('WebAuthn.enable');
	await cdp.send('WebAuthn.addVirtualAuthenticator', {
		options: { protocol: 'ctap2', transport: 'internal', hasResidentKey: true, hasUserVerification: true, isUserVerified: true }
	});

	await p.goto(base + '/login');
	await p.getByLabel('Username or email').fill(user.username);
	await p.getByLabel('Password').fill(user.password);
	await p.getByRole('button', { name: 'Sign in', exact: true }).click();
	await expect(p.getByText('My files', { exact: true }).first()).toBeVisible();

	await p.getByRole('button', { name: /^Account/ }).click();
	await p.getByRole('menuitem', { name: 'Settings' }).click();
	await p.getByRole('button', { name: 'Passkeys', exact: true }).click();
	const dlg = p.getByRole('dialog', { name: 'Passkeys' });
	await dlg.getByLabel('Passkey name').fill('Test authenticator');
	await dlg.getByRole('button', { name: 'Add passkey' }).click();
	// The password again first (K1780): a session alone makes no passkey.
	const again = p.getByRole('dialog', { name: 'Add passkey' });
	await again.getByLabel('Account password').fill(user.password);
	await again.getByRole('button', { name: 'Continue' }).click();
	await expect(dlg.getByText('Test authenticator')).toBeVisible();
	await dlg.getByRole('button', { name: 'Close' }).click();

	await p.getByRole('button', { name: /^Account/ }).click();
	await p.getByRole('menuitem', { name: /Sign out/ }).click();
	await expect(p).toHaveURL(/\/login/);

	await p.getByRole('button', { name: 'Sign in with a passkey' }).click();
	await expect(p).not.toHaveURL(/\/login/);
	await expect(p.getByRole('button', { name: /^Account/ })).toBeVisible();
	await ctx.close();
});

test('upload a new version, then restore the old one', async () => {
	await page.goto('/');
	await expect(row('todo.md')).toBeVisible();
	await row('todo.md').click({ button: 'right' });
	await page.getByRole('menuitem', { name: 'Upload new version…' }).click();
	// The hidden single-file input used for new versions.
	await page.locator('input[type=file]:not([multiple]):not([webkitdirectory])').setInputFiles({
		name: 'whatever-name.md', mimeType: 'text/markdown', buffer: Buffer.from('# To do\n- ship it\n- and more\n')
	});
	await uploadsDone();
	await page.getByRole('region', { name: 'Uploads' }).getByRole('button', { name: 'Close' }).click();
	await expect(row('todo.md')).toContainText('29 B');
	await expect(row('whatever-name.md')).toHaveCount(0); // kept its name

	await row('todo.md').click({ button: 'right' });
	await page.getByRole('menuitem', { name: 'Version history…' }).click();
	const dlg = page.getByRole('dialog', { name: 'Version history of todo.md' });
	await expect(dlg.getByRole('button', { name: 'Restore' })).toHaveCount(1);
	await dlg.getByRole('button', { name: 'Restore' }).click();
	await expect(dlg.getByRole('button', { name: 'Restore' })).toHaveCount(2); // the replaced content became a version
	await dlg.getByRole('button', { name: 'Close' }).click();
	await expect(row('todo.md')).toContainText('18 B');
});

test('screenshots for review', async () => {
	await page.goto('/');
	await expect(row('Projects')).toBeVisible();
	await page.screenshot({ path: 'test-results/review-files.png' });
	await row('Projects').click({ button: 'right' });
	await page.screenshot({ path: 'test-results/review-menu.png' });
	await page.keyboard.press('Escape');
	await page.getByRole('button', { name: 'Grid view' }).click();
	await page.screenshot({ path: 'test-results/review-grid.png' });
	await page.getByRole('button', { name: 'List view' }).click();
	await row('Projects').click({ button: 'right' });
	await page.getByRole('menuitem', { name: 'Share link…' }).click();
	await expect(page.getByRole('dialog', { name: 'Share Projects' }).getByRole('textbox', { name: 'Link', exact: true })).toHaveCount(1);
	await page.screenshot({ path: 'test-results/review-share.png' });
	const url = await page.getByRole('dialog', { name: 'Share Projects' }).getByRole('textbox', { name: 'Link', exact: true }).inputValue();
	await page.keyboard.press('Escape');
	const stranger = await (await page.context().browser()!.newContext({ viewport: { width: 1360, height: 860 } })).newPage();
	await stranger.goto(url);
	await expect(stranger.getByText(/Shared by|alice/)).toHaveCount(0); // whoever has a link learns not who shared it (K716)
	await stranger.screenshot({ path: 'test-results/review-public.png' });
	await stranger.context().close();
});

test('search follows what is typed, and clearing it goes back', async () => {
	await page.goto('/');
	const box = page.getByPlaceholder('Search in KeptBox');
	await box.fill('r');
	await page.waitForTimeout(400); // one letter is not enough: the search waits for two
	await expect(page).toHaveURL(/\/$/);
	await box.fill('re');
	await expect(page).toHaveURL(/\/search\?q=re/);
	await expect(page.getByRole('heading', { name: 'Results for “re”' })).toBeVisible();
	await expect(box).toBeFocused();
	await box.fill('');
	await expect(page).toHaveURL(/\/$/);
});

// K7204 (the owner, 2026-12-12): filters beside the search box, kept in the address; hidden files are found
// unless left out; with a filter the name may be empty; each chosen filter is a chip that takes it away.
test('search filters narrow the results and live in the address', async () => {
	const me = await (await page.request.get('/api/v1/me')).json();
	const dir = await (await page.request.post(`/api/v1/nodes/${me.root_id}/children`, { data: { name: 'Filtered 72', kind: 'dir' } })).json();
	await page.request.post(`/api/v1/nodes/${me.root_id}/children`, { data: { name: '.hide72', kind: 'dir' } });
	await page.goto(`/folder/${dir.id}`);
	await page.locator('input[type=file][multiple]:not([accept])').setInputFiles([
		{ name: 'notes72.txt', mimeType: 'text/plain', buffer: Buffer.from('small') },
		{ name: 'big72.pdf', mimeType: 'application/pdf', buffer: Buffer.alloc(1100 * 1024, 1) }
	]);
	await uploadsDone();
	await page.getByRole('region', { name: 'Uploads' }).getByRole('button', { name: 'Close' }).click();

	const box = page.getByPlaceholder('Search in KeptBox');
	await box.fill('72');
	await expect(page).toHaveURL(/\/search\?q=72$/);
	for (const name of ['notes72.txt', 'big72.pdf', 'Filtered 72', '.hide72']) await expect(row(name)).toBeVisible(); // hidden ones too

	await page.getByTestId('search-filters').click();
	const dialog = page.getByRole('dialog', { name: 'Search filters' });
	await dialog.getByLabel('Kind').selectOption({ label: 'Folders' });
	await dialog.getByRole('checkbox', { name: 'Search hidden files too' }).uncheck();
	await dialog.getByRole('button', { name: 'Search', exact: true }).click();
	await expect(page).toHaveURL(/type=folders/);
	await expect(page).toHaveURL(/no_hidden=1/);
	await expect(row('Filtered 72')).toBeVisible();
	await expect(row('.hide72')).toHaveCount(0);
	await expect(row('notes72.txt')).toHaveCount(0);
	await expect(page.getByTestId('search-filters')).toHaveAttribute('aria-pressed', 'true');

	await page.getByRole('button', { name: 'Remove filter: Folders' }).click();
	await expect(row('notes72.txt')).toBeVisible();
	await expect(row('.hide72')).toHaveCount(0); // still without hidden files
	await expect(page.getByRole('list', { name: 'Search filters' })).toContainText('Without hidden files');

	// No name, only a size: everything that big.
	await box.fill('');
	await expect(page).not.toHaveURL(/\/search/); // an empty box goes back first; filters chosen before that were overtaken by it
	await page.getByTestId('search-filters').click();
	await dialog.getByRole('button', { name: 'Clear filters' }).click();
	await dialog.getByLabel('At least').selectOption({ label: '1 MB' });
	await dialog.getByRole('button', { name: 'Search', exact: true }).click();
	await expect(page).toHaveURL(/\/search\?q=&min_size=1048576$/);
	await expect(page.getByRole('heading', { name: 'Search results' })).toBeVisible();
	await expect(row('big72.pdf')).toBeVisible();
	await expect(row('notes72.txt')).toHaveCount(0);
	await page.reload(); // the address keeps it
	await expect(row('big72.pdf')).toBeVisible();
	await expect(page.getByRole('list', { name: 'Search filters' })).toContainText(/At least 1(\.0)? MB/);
	await page.goto('/');
	await expect(page.getByTestId('search-filters')).toHaveAttribute('aria-pressed', 'false');
});

test('grid columns can be chosen and are remembered', async () => {
	await page.goto('/');
	await page.getByRole('button', { name: 'Grid view' }).click();
	// Larger tiles a step at a time down to two columns (K1309), remembered.
	const larger = page.getByRole('button', { name: 'Larger tiles' });
	for (let i = 0; i < 12 && (await larger.isEnabled()); i++) await larger.click();
	const grid = page.getByRole('grid');
	await expect(grid).toHaveAttribute('style', /repeat\(2,/);
	await page.reload();
	await expect(page.getByRole('grid')).toHaveAttribute('style', /repeat\(2,/);
	await page.evaluate(() => localStorage.removeItem('kept-grid-columns'));
	await page.reload();
	await page.getByRole('button', { name: 'List view' }).click();
});

test('the theme menu says what its choices are', async () => {
	await page.goto('/');
	await page.getByRole('button', { name: 'Theme' }).click();
	await page.getByRole('menuitem', { name: 'Dark' }).click();
	expect(await page.evaluate(() => document.documentElement.dataset.theme)).toBe('dark');
	await page.getByRole('button', { name: 'Theme' }).click();
	await page.getByRole('menuitem', { name: 'Same as this device' }).click();
	expect(await page.evaluate(() => document.documentElement.dataset.theme)).toBeUndefined();
});

test('several items can be selected, trashed, and restored together', async () => {
	const me = await (await page.request.get('/api/v1/me')).json();
	for (const name of ['Pick one', 'Pick two', 'Pick three']) {
		await page.request.post(`/api/v1/nodes/${me.root_id}/children`, { data: { name, kind: 'dir' } });
	}
	await page.goto('/');
	await page.getByRole('checkbox', { name: 'Select Pick one' }).click();
	await expect(page).toHaveURL(/\/$/); // the box selects, it does not open
	await row('Pick two').click(); // while selecting, a click adds
	await expect(page.getByRole('toolbar', { name: 'Selection' })).toContainText('2 selected');
	const sent: string[] = [];
	const hear = (r: { method(): string; url(): string }) => void (/\/api\/v1\/(nodes|trash)/.test(r.url()) && r.method() !== 'GET' && sent.push(`${r.method()} ${new URL(r.url()).pathname}`));
	page.on('request', hear);
	await page.getByRole('toolbar', { name: 'Selection' }).getByRole('button', { name: 'Move to trash' }).click();
	await expect(row('Pick one')).toHaveCount(0);
	await expect(row('Pick two')).toHaveCount(0);
	page.off('request', hear);
	expect(sent, 'both in one request, not one each (K1770)').toEqual(['POST /api/v1/nodes/trash']);

	await page.getByRole('link', { name: 'Trash' }).click();
	await row('Pick one').click(); // in the trash a click selects, it never restores
	await expect(row('Pick one')).toHaveAttribute('aria-selected', 'true');
	await page.getByRole('button', { name: 'Select all' }).click();
	sent.length = 0;
	page.on('request', hear);
	await page.getByRole('toolbar', { name: 'Selection' }).getByRole('button', { name: 'Restore' }).click();
	await expect(page.getByText('Trash is empty')).toBeVisible();
	page.off('request', hear);
	expect(sent.filter((s) => s.startsWith('POST')), 'all back in one request (K1774)').toEqual(['POST /api/v1/trash/restore']);

	await page.getByRole('link', { name: 'My files' }).click();
	await row('Pick three').click(); // nothing selected any more: one click opens
	await expect(page.getByRole('heading', { name: 'Pick three' })).toBeVisible();
	await page.goBack();
});

test('files by type, the storage report and recent activity', async () => {
	await page.goto('/');
	await page.getByRole('list', { name: 'Files by type' }).getByRole('link', { name: 'Photos' }).click();
	await expect(page.getByRole('heading', { name: 'Photos' })).toBeVisible();
	const tile = page.getByRole('button', { name: 'sunset.png', exact: true }); // a photos page: tiles (K1018)
	await expect(tile).toBeVisible();
	await tile.click();
	await expect(page.getByRole('dialog')).toBeVisible(); // the viewer, right from here
	await page.keyboard.press('Escape');
	// One Photos with its four: All, Photos, Videos, Albums (K1311, K301); the side menu has no Videos of its
	// own, and the Map is its own page there, under Photos, no longer a tab (K1729).
	const byType = page.getByRole('list', { name: 'Files by type' });
	await expect(byType.getByRole('link', { name: 'Videos' })).toHaveCount(0);
	await expect(byType.getByRole('link')).toHaveText(['Photos', 'Map', 'Locked folder', 'Audio and music', 'Documents', 'Archives']);
	await expect(page.getByRole('link', { name: 'Map', exact: true })).toHaveCount(1); // the side menu's alone
	const tabs = page.getByRole('navigation', { name: 'Photos' });
	await expect(tabs.getByRole('link')).toHaveText(['All', 'Photos', 'Videos', 'Albums']);
	await expect(tabs.getByRole('link', { name: 'All' })).toHaveAttribute('aria-current', 'page');
	await tabs.getByRole('link', { name: 'Videos' }).click();
	await expect(page).toHaveURL(/\/type\/videos$/);
	await expect(byType.getByRole('link', { name: 'Photos' })).toHaveAttribute('aria-current', 'page');
	await byType.getByRole('link', { name: 'Map' }).click();
	await expect(page).toHaveURL(/\/map$/);
	await expect(byType.getByRole('link', { name: 'Map' })).toHaveAttribute('aria-current', 'page');
	await expect(byType.getByRole('link', { name: 'Photos' })).not.toHaveAttribute('aria-current', 'page');
	await expect(page.getByRole('navigation', { name: 'Photos' })).toHaveCount(0); // no tabs on the map
	await page.goto('/');

	await page.getByRole('link', { name: 'Storage report' }).click();
	await expect(page.getByRole('heading', { name: 'Clean up', exact: true })).toBeVisible();
	await expect(page.getByRole('region', { name: 'By type' }).getByRole('link', { name: /Photos/ })).toBeVisible();

	await page.getByRole('link', { name: 'Recent', exact: true }).click();
	await expect(page.getByRole('heading', { name: 'Recent' })).toBeVisible();
	await expect(page.getByText('Moved to trash').first()).toBeVisible();
	await expect(page.getByRole('heading', { name: 'Today', exact: true })).toBeVisible();
	// One kind at a time.
	await page.getByRole('button', { name: 'Trash', exact: true }).click();
	await expect(page.getByRole('button', { name: 'Trash', exact: true })).toHaveAttribute('aria-pressed', 'true');
	await expect(page.getByText('Moved to trash').first()).toBeVisible();
	const rows = page.getByRole('listitem');
	await expect(rows.getByText('Added', { exact: true })).toHaveCount(0);
	await page.getByRole('button', { name: 'All', exact: true }).click();
	await expect(rows.getByText('Added', { exact: true }).first()).toBeVisible();
});

test('in a long folder the bar stays at the top, with the path', async () => {
	const root = (await (await page.request.get('/api/v1/me')).json()).root_id;
	const folder = await (await page.request.post(`/api/v1/nodes/${root}/children`, { data: { name: 'Long one', kind: 'dir' } })).json();
	for (let i = 0; i < 60; i++) await page.request.post(`/api/v1/nodes/${folder.id}/children`, { data: { name: `Inside ${String(i).padStart(2, '0')}`, kind: 'dir' } });
	await page.goto(`/folder/${folder.id}`);
	await expect(row('Inside 00')).toBeVisible();
	await page.locator('main').evaluate((m) => m.scrollTo(0, m.scrollHeight));
	await expect(row('Inside 59')).toBeVisible();
	await expect(row('Inside 00')).not.toBeInViewport();
	await expect(page.getByRole('button', { name: 'New folder' })).toBeInViewport();
	await expect(page.getByRole('navigation', { name: 'Breadcrumb' })).toBeInViewport();
	await expect(page.getByRole('columnheader', { name: 'Name' })).not.toBeInViewport(); // the column heads stay up (K806)
	await page.getByRole('button', { name: 'New folder' }).click();
	await expect(page.getByRole('textbox', { name: 'Folder name' })).toBeInViewport(); // made where it goes, in sight (K1030)
	await page.keyboard.press('Escape');
});

test('folders can be sorted and filtered, and the choice is remembered', async () => {
	await page.goto('/');
	await page.getByRole('button', { name: 'New', exact: true }).click();
	await page.getByRole('dialog', { name: 'Add' }).getByRole('button', { name: 'New folder' }).click(); // the Add sheet (K1308)
	await page.getByRole('textbox').fill('Sorting');
	await page.keyboard.press('Enter');
	await row('Sorting').click();
	await expect(page).toHaveURL(/\/folder\//);
	await page.locator('input[type=file][multiple]:not([accept])').setInputFiles([
		{ name: 'a-small.txt', mimeType: 'text/plain', buffer: Buffer.alloc(10, 97) },
		{ name: 'b-large.txt', mimeType: 'text/plain', buffer: Buffer.alloc(5000, 98) },
		{ name: 'c-photo.png', mimeType: 'image/png', buffer: png(2, 2, [1, 2, 3]) }
	]);
	await expect(row('c-photo.png')).toBeVisible();
	await expect(row('b-large.txt')).toBeVisible();
	const names = () => page.getByRole('row').filter({ hasText: /\.(txt|png)/ }).allInnerTexts();

	// The sort panel, as the app's (K1742): the order, a second click turning it, remembered.
	await page.getByRole('button', { name: 'Sort by' }).click();
	const panel = page.getByRole('menu', { name: 'Sort by' });
	await panel.getByRole('menuitemradio', { name: 'Size' }).click();
	await expect.poll(async () => (await names())[0]).toContain('b-large.txt');
	await panel.getByRole('menuitemradio', { name: 'Size' }).click();
	await expect.poll(async () => (await names())[0]).not.toContain('b-large.txt');
	await page.keyboard.press('Escape');
	await page.reload();
	await page.getByRole('button', { name: 'Sort by' }).click();
	await expect(panel.getByRole('menuitemradio', { name: 'Size' })).toHaveAttribute('aria-checked', 'true');
	await expect(panel.locator('svg.lucide-arrow-up')).toHaveCount(1);
	// What comes first, ticked together: a folder above the files, and a favourite above it too.
	await expect(panel.getByRole('menuitemcheckbox', { name: 'Folders' })).toHaveAttribute('aria-checked', 'true');
	await panel.getByRole('menuitemcheckbox', { name: 'Favorites' }).click();
	await page.keyboard.press('Escape');
	const here = new URL(page.url()).pathname.split('/').pop();
	const small = ((await (await page.request.get(`/api/v1/nodes/${here}/children`)).json()).items as { id: string; name: string }[]).find((n) => n.name === 'a-small.txt')!.id;
	await page.request.put(`/api/v1/nodes/${small}/favorite`);
	await page.reload();
	await expect.poll(async () => (await names())[0]).toContain('a-small.txt');
	await page.getByRole('button', { name: 'Sort by' }).click();
	await panel.getByRole('menuitemcheckbox', { name: 'Favorites' }).click();
	await expect(panel.getByRole('menuitemcheckbox', { name: 'Favorites' })).toHaveAttribute('aria-checked', 'false');
	await page.keyboard.press('Escape');
	await page.request.delete(`/api/v1/nodes/${small}/favorite`);

	// Once the server has made the picture's previews, its colours are drawn at once under it, and the
	// picture over them is clear until it has come.
	await expect
		.poll(
			async () => {
				await page.reload();
				await expect(row('c-photo.png')).toBeVisible();
				return page.locator('img[data-thumbhash]').count();
			},
			{ timeout: 30_000 }
		)
		.toBeGreaterThan(0);
	const hint = page.locator('img[data-thumbhash]').first();
	expect(await hint.getAttribute('src')).toMatch(/^data:image\/png;base64,/);
	expect(await hint.evaluate((el) => getComputedStyle(el.nextElementSibling!).backgroundColor)).toBe('rgba(0, 0, 0, 0)');

	// Each kind once: "Photos" stood there twice, and the first of them matched no file (the owner, 2026-12-23).
	const kinds = await page.getByRole('combobox', { name: 'Show' }).locator('option').allTextContents();
	expect(kinds).toEqual(['All', 'Folders', 'Photos', 'Videos', 'Audio and music', 'Documents', 'Archives', 'Other files']);
	await page.getByRole('combobox', { name: 'Show' }).selectOption({ label: 'Photos' });
	await expect(row('c-photo.png')).toBeVisible();
	await expect(row('b-large.txt')).toHaveCount(0);
	await page.getByRole('combobox', { name: 'Show' }).selectOption('videos');
	await expect(page.getByText('Nothing of this type in this folder.')).toBeVisible();

	await sortBy(page, 'Name');
	await page.getByRole('link', { name: 'Storage report' }).click();
	const clean = page.getByRole('region', { name: 'Clean up' });
	await clean.getByRole('combobox', { name: 'Type' }).selectOption('documents');
	await expect(clean.getByRole('row', { name: /b-large\.txt/ })).toBeVisible();
	await expect(clean.getByRole('row', { name: /c-photo\.png/ })).toHaveCount(0);
	await clean.getByRole('combobox', { name: 'Minimum size' }).selectOption({ label: 'Over 10 MB' });
	await expect(clean.getByRole('row', { name: /b-large\.txt/ })).toHaveCount(0);
	await clean.getByRole('combobox', { name: 'Minimum size' }).selectOption({ label: 'Any size' });
	// A click chooses here; all but one: choose all, then click the one to keep.
	await expect(clean.locator('[data-cleanup-hint]')).toBeVisible();
	await clean.getByRole('row', { name: /b-large\.txt/ }).getByText('b-large.txt').click();
	await expect(clean.getByText(/selected\. The space comes back/)).toBeVisible();
	await clean.getByRole('button', { name: 'Select all' }).click();
	await clean.getByRole('row', { name: /a-small\.txt/ }).getByText('a-small.txt').click();
	await clean.getByRole('button', { name: 'Move to trash' }).click();
	await expect(clean.getByRole('row', { name: /b-large\.txt/ })).toHaveCount(0);
	await expect(clean.getByRole('row', { name: /a-small\.txt/ })).toBeVisible(); // the one left out stays

	// What went to the trash still takes its space: said here, and emptied from here, after a question.
	await expect(clean.getByText(/^The trash holds/)).toBeVisible();
	await clean.getByRole('button', { name: 'Empty trash' }).click();
	await page.getByRole('dialog').getByRole('button', { name: 'Cancel' }).click();
	await expect(clean.getByText(/^The trash holds/)).toBeVisible();
	await clean.getByRole('button', { name: 'Empty trash' }).click();
	await page.getByRole('dialog').getByRole('button', { name: 'Empty trash' }).click();
	await expect(clean.getByText(/^The trash holds/)).toHaveCount(0);
	await page.goto('/trash');
	await expect(page.getByText('Trash is empty')).toBeVisible();
});

test('a file of a name that is here already: neither, both, or the new one in its place', async () => {
	await page.goto('/');
	await page.getByRole('button', { name: 'New', exact: true }).click();
	await page.getByRole('dialog', { name: 'Add' }).getByRole('button', { name: 'New folder' }).click(); // the Add sheet (K1308)
	await page.getByRole('textbox').fill('Again');
	await page.keyboard.press('Enter');
	await row('Again').click();
	await expect(page).toHaveURL(/\/folder\//);
	const input = page.locator('input[type=file][multiple]:not([accept])');
	const letter = (text: string) => ({ name: 'letter.txt', mimeType: 'text/plain', buffer: Buffer.from(text) });
	const ask = page.getByRole('dialog').filter({ hasText: '"letter.txt" is already here' });

	// The first one is nobody's twin: nothing is asked.
	await input.setInputFiles([letter('one')]);
	await expect(row('letter.txt')).toContainText('3 B');
	await expect(ask).toHaveCount(0);

	// Cancelled, nothing is sent.
	await input.setInputFiles([letter('two two')]);
	await ask.getByRole('button', { name: 'Cancel' }).click();
	await expect(row('letter.txt')).toContainText('3 B');
	await expect(row('letter (2).txt')).toHaveCount(0);

	// Keep both: the new one beside it, the old one as it was.
	await input.setInputFiles([letter('two two')]);
	await ask.getByRole('button', { name: 'Keep both' }).click();
	await expect(row('letter (2).txt')).toContainText('7 B');
	await expect(row('letter.txt')).toContainText('3 B');

	// Replace: the new one in its place, and the old one is a version, not gone. A file that is new goes
	// with it without a word.
	await input.setInputFiles([letter('three three'), { name: 'other.txt', mimeType: 'text/plain', buffer: Buffer.from('x') }]);
	await ask.getByRole('button', { name: 'Replace' }).click();
	await expect(row('letter.txt')).toContainText('11 B');
	await expect(row('other.txt')).toBeVisible();
	await expect(row('letter (3).txt')).toHaveCount(0);
	await row('letter.txt').click({ button: 'right' });
	await page.getByRole('menuitem', { name: 'Version history…' }).click();
	const dlg = page.getByRole('dialog', { name: 'Version history of letter.txt' });
	await expect(dlg.getByRole('button', { name: 'Restore' })).toHaveCount(1);
	await dlg.getByRole('button', { name: 'Close' }).click();
});

test('an accent colour is remembered, and custom CSS reaches every page', async () => {
	await page.goto('/');
	const accent = () => page.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue('--kc-accent').trim()).catch(() => ''); // the page may be reloading
	const blue = await accent();
	// Not chosen: Apple's system blue (2026-12-21, the owner), and the menu says so.
	expect(blue).toBe('#007aff');
	// Chosen in Settings; the theme menu leads there.
	await page.getByRole('button', { name: 'Theme' }).click();
	await page.getByRole('menuitem', { name: 'Accent colour…' }).click();
	await expect(page).toHaveURL(/\/settings#appearance$/);
	const colours = page.getByRole('radiogroup', { name: 'Accent colour' });
	await expect(colours).toBeInViewport(); // scrolled there (K1008)
	await expect(colours.getByRole('radio', { name: 'Blue' })).toBeChecked();
	await colours.getByRole('radio', { name: 'Violet' }).check();
	await expect.poll(accent).not.toBe(blue);
	await page.reload();
	await expect(page.locator('html')).toHaveAttribute('data-accent', 'i-purple');
	// An accent stored before is drawn as its nearest, on the page from its first paint and in the menu.
	for (const [kept, now, name, colour] of [['plum', 'i-purple', 'Violet', '#af52de'], ['ember', 'i-orange', 'Orange', '#ff9500'], ['a-orange', 'i-yellow', 'Yellow', '#f7be31'], ['b-orange', 'i-orange', 'Orange', '#ff9500'], ['c-graphite', 'i-gray', 'Graphite', '#8e8e93'], ['b-blue', 'i-blue', 'Blue', '#007aff']]) {
		await page.evaluate((kept) => localStorage.setItem('kept-accent', kept), kept);
		await page.reload();
		await expect(page.locator('html')).toHaveAttribute('data-accent', now);
		await expect(colours.getByRole('radio', { name })).toBeChecked();
		await expect.poll(accent).toBe(colour);
	}
	// An old stored 'blue' means not chosen: the ground's own blue again, for the custom CSS below to reach.
	await page.evaluate(() => localStorage.setItem('kept-accent', 'blue'));
	await page.reload();
	await expect(page.locator('html')).not.toHaveAttribute('data-accent');
	await expect.poll(accent).toBe(blue);
	await page.goto('/');

	await page.goto('/admin#server');
	const css = page.getByRole('textbox', { name: 'Custom CSS' });
	await css.fill(':root { --kc-accent: #123456; }');
	await page.getByRole('button', { name: 'Save and reload' }).click();
	await expect.poll(accent).toBe('#123456');
	await expect(css).toHaveValue(':root { --kc-accent: #123456; }');
	const visitor = await page.context().browser()!.newContext({ baseURL: page.url() });
	const anonymous = await visitor.newPage();
	await anonymous.goto('/login');
	await expect.poll(() => anonymous.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue('--kc-accent').trim())).toBe('#123456');
	await visitor.close();
	await css.fill('');
	await page.getByRole('button', { name: 'Save and reload' }).click();
	await expect.poll(accent).toBe(blue);
});

// The owner (2026-12-06): in the dark, menu, bar and files ran together. There the files are a rounded panel
// on the menu's grey ground; in the light, and on a phone, the page is as it was.
test('in the dark the files are a panel of their own', async () => {
	const look = () =>
		page.evaluate(() => {
			const main = getComputedStyle(document.querySelector('main')!), nav = getComputedStyle(document.querySelector('nav[aria-label="Main"]')!);
			return { radius: main.borderTopLeftRadius, gap: main.marginRight, main: main.backgroundColor, nav: nav.backgroundColor };
		});
	await page.goto('/');
	await expect(page.locator('main')).toBeVisible(); // look() needs the page drawn, which a busy computer does late
	await page.emulateMedia({ colorScheme: 'dark' });
	await expect.poll(async () => (await look()).radius).toBe('16px');
	const dark = await look();
	expect(dark.gap).toBe('12px');
	expect(dark.main).toBe('rgb(19, 19, 20)');
	expect(dark.nav).toBe('rgb(30, 31, 32)');
	await page.setViewportSize({ width: 390, height: 800 });
	expect((await look()).gap).toBe('0px');
	await page.setViewportSize({ width: 1280, height: 720 });
	await page.emulateMedia({ colorScheme: 'light' });
	await expect.poll(async () => (await look()).radius).toBe('0px');
	expect((await look()).gap).toBe('0px');
	await page.emulateMedia({ colorScheme: null });
});

// The face model is the administrator's (K1716): two to choose from, the light one first; the test server
// finds no faces (KEPT_FACES=off), and says so, yet the choice is kept for when it does.
test('the administrator chooses the face model', async () => {
	await page.goto('/admin#photos');
	const faces = page.getByRole('region', { name: 'Faces in photos' });
	await expect(faces).toContainText('Not ready yet');
	const group = faces.getByRole('radiogroup', { name: 'Face model' });
	await expect(group.getByRole('radio', { name: /^Light \(SFace\)/ })).toHaveAttribute('aria-checked', 'true');
	await expect(group.getByRole('radio').filter({ hasText: 'Recommended for this server' })).toHaveCount(1);
	// Asked first, saying what comes (K1740): nothing is sent until it is said yes to.
	let puts = 0;
	page.on('request', (r) => r.method() === 'PUT' && r.url().endsWith('/api/v1/admin/faces') && puts++);
	await group.getByRole('radio', { name: /^More accurate \(ArcFace\)/ }).click();
	const ask = page.getByRole('dialog').filter({ hasText: 'Switch to the more accurate model?' });
	await expect(ask).toContainText('174 MB');
	await expect(ask).toContainText('photos again');
	await ask.getByRole('button', { name: 'Cancel' }).click();
	expect(puts).toBe(0);
	await expect(group.getByRole('radio', { name: /^Light \(SFace\)/ })).toHaveAttribute('aria-checked', 'true');
	const sent = page.waitForRequest((r) => r.method() === 'PUT' && r.url().endsWith('/api/v1/admin/faces'));
	await group.getByRole('radio', { name: /^More accurate \(ArcFace\)/ }).click();
	await page.getByRole('dialog').getByRole('button', { name: 'Download and switch' }).click();
	expect((await sent).postDataJSON()).toEqual({ model: 'arcface' });
	await expect(group.getByRole('radio', { name: /^More accurate \(ArcFace\)/ })).toHaveAttribute('aria-checked', 'true');
	await expect(faces).not.toContainText(/commercial/i);
	await page.reload();
	await expect(page.getByRole('radiogroup', { name: 'Face model' }).getByRole('radio', { name: /^More accurate \(ArcFace\)/ })).toHaveAttribute('aria-checked', 'true');
	// Or none (the owner, 2026-12-09), each saying what it takes of memory.
	const again = page.getByRole('radiogroup', { name: 'Face model' });
	await expect(again.getByRole('radio', { name: /^Light/ })).toContainText('0.5 GB');
	await expect(again.getByRole('radio', { name: /^More accurate/ })).toContainText('1.2 GB');
	const off = page.waitForRequest((r) => r.method() === 'PUT' && r.url().endsWith('/api/v1/admin/faces'));
	await again.getByRole('radio', { name: /^Off/ }).click();
	await page.getByRole('dialog').filter({ hasText: 'Turn off finding faces?' }).getByRole('button', { name: 'Turn off' }).click();
	expect((await off).postDataJSON()).toEqual({ model: 'off' });
	await expect(again.getByRole('radio', { name: /^Off/ })).toHaveAttribute('aria-checked', 'true');
	await page.goto('/albums/people');
	await expect(page.getByText('Faces are not looked for on this server')).toBeVisible();
	await page.request.put('/api/v1/admin/faces', { data: { model: 'light' } });
});

// The database on the admin page (K1730): which is in use, the two told so that it helps to choose, and a
// move asked for with a warning and the password; the start that copies is made up here, so this server
// stays where it is.
test('the administrator moves the database to the other kind', async () => {
	let state: object = { kind: 'sqlite', given: false };
	await page.route('**/api/v1/admin/database', async (r) => {
		if (r.request().method() === 'GET') return r.fulfill({ json: state });
		const body = r.request().postDataJSON();
		expect(body).toEqual({ to: 'postgres', address: 'postgres://kept:pw@db:5432/kept', password: user.password });
		state = { kind: 'postgres', address: 'postgres://kept:***@db/kept', given: false, last_move: { at: Date.now(), from: 'sqlite', to: 'postgres', rows: 42 } };
		await r.fulfill({ status: 202 });
	});
	await page.goto('/admin#server');
	const section = page.getByRole('region', { name: 'Database' });
	await expect(section).toContainText('In use: the built-in one (SQLite), in the data folder.');
	await expect(section.getByRole('radio', { name: /^Built in/ })).toContainText('In use');
	await section.getByRole('radio', { name: /^PostgreSQL/ }).click();
	await expect(section.getByRole('radio', { name: /^KeptBox sets it up/ })).toBeDisabled(); // not installed here
	const move = section.getByRole('button', { name: 'Move to PostgreSQL' });
	await expect(move).toBeDisabled();
	await section.getByLabel('Server').fill('db');
	await section.getByLabel('Password').fill('pw');
	await move.click();
	const ask = page.getByRole('dialog');
	await expect(ask).toContainText('checks every row');
	await ask.getByRole('button', { name: 'Move' }).click();
	await page.getByRole('dialog').getByLabel('Password').fill(user.password);
	await page.getByRole('dialog').getByRole('button', { name: 'Move' }).click();
	await expect(page.getByText('Moved: 42 rows, each checked.')).toBeVisible();
	await expect(section).toContainText('In use: PostgreSQL at postgres://kept:***@db/kept.');
	// Named where the server starts: said so, nothing to choose.
	state = { kind: 'postgres', address: 'postgres://kept:***@db/kept', given: true, last_move: { at: 1, from: 'sqlite', to: 'postgres', rows: 0, error: 'the database to copy into has tables' } };
	await page.reload();
	await expect(section).toContainText('KEPT_DATABASE');
	await expect(section.getByRole('alert')).toContainText('The last move did not happen: the database to copy into has tables');
	await expect(section.getByRole('radiogroup')).toHaveCount(0);
	await page.unroute('**/api/v1/admin/database');
});

// Into PostgreSQL that KeptBox runs itself (ADR 0048): nothing to type but the password.
test('the administrator moves the database into the PostgreSQL KeptBox runs', async () => {
	let state: object = { kind: 'sqlite', given: false, managed: { available: true, version: 17 } };
	await page.route('**/api/v1/admin/database', async (r) => {
		if (r.request().method() === 'GET') return r.fulfill({ json: state });
		expect(r.request().postDataJSON()).toEqual({ to: 'managed', address: '', password: user.password });
		state = { kind: 'managed', given: false, managed: { available: true, version: 17 }, last_move: { at: Date.now(), from: 'sqlite', to: 'managed', rows: 42 } };
		await r.fulfill({ status: 202 });
	});
	await page.goto('/admin#server');
	await page.reload(); // the same address: asked anew
	const section = page.getByRole('region', { name: 'Database' });
	await section.getByRole('radio', { name: /^PostgreSQL/ }).click();
	await expect(section.getByRole('radio', { name: /^KeptBox sets it up/ })).toBeChecked();
	await expect(section.getByLabel('Password')).toHaveCount(0);
	await section.getByRole('button', { name: 'Move to PostgreSQL' }).click();
	await page.getByRole('dialog').getByRole('button', { name: 'Move' }).click();
	await page.getByRole('dialog').getByLabel('Password').fill(user.password);
	await page.getByRole('dialog').getByRole('button', { name: 'Move' }).click();
	await expect(page.getByText('Moved: 42 rows, each checked.')).toBeVisible();
	await expect(section).toContainText('In use: PostgreSQL that KeptBox runs, in the data folder.');
	await page.unroute('**/api/v1/admin/database');
});

test('sharing with another account: only that account can open it', async ({ browser }) => {
	await page.request.post('/api/v1/admin/users', {
		data: { username: 'friend', email: 'friend@example.com', password: 'correct horse battery', is_admin: false, quota_bytes: null }
	});
	// A file: a folder is shared with someone as a member, with tick boxes (K712); a file by a link for
	// that account alone, which is what this checks.
	await page.goto('/');
	await page.locator('input[type=file][multiple]:not([accept])').setInputFiles([{ name: 'for-a-friend.txt', mimeType: 'text/plain', buffer: Buffer.from('hello friend') }]);
	await expect(row('for-a-friend.txt')).toBeVisible();
	await row('for-a-friend.txt').getByRole('button', { name: /More actions/ }).click();
	await page.getByRole('menuitem', { name: 'Share link…' }).click();
	const share = page.getByRole('dialog', { name: /Share/ });
	await share.getByRole('combobox', { name: 'Name or username' }).fill('nobody-here');
	await share.getByRole('button', { name: 'Share', exact: true }).click();
	await expect(page.getByText('there is no account with this username')).toBeVisible();
	// Two letters offer who is there; a comma takes a name as typed; a wrong one comes back to be corrected.
	const box = share.getByRole('combobox', { name: 'Name or username' });
	await box.fill('fr');
	await share.getByRole('option', { name: /friend/ }).click();
	await expect(share.getByRole('button', { name: 'Remove friend' })).toBeVisible();
	await expect(box).toHaveValue('');
	await box.fill('fr');
	await expect(box).toHaveValue('fr');
	await page.waitForTimeout(400);
	await expect(share.getByRole('option', { name: /friend/ })).toHaveCount(0); // not offered twice
	await box.fill('nobody-here,');
	await expect(share.getByRole('button', { name: 'Remove nobody-here' })).toBeVisible();
	await share.getByRole('button', { name: 'Remove nobody-here' }).click();
	await box.fill('');
	await share.getByRole('button', { name: 'Share', exact: true }).click();
	await expect(share.getByRole('button', { name: 'Shared with friend' })).toBeVisible(); // the line, not the toast that says it too
	const address = await share.getByRole('textbox', { name: 'Link' }).first().inputValue();

	const friendContext = await browser.newContext({ baseURL: new URL(address).origin });
	const friend = await friendContext.newPage();
	await signedIn(friend.request, { username: 'friend', password: 'correct horse battery' });
	await friend.goto('/shared');
	await expect(friend.getByRole('link', { name: /for-a-friend\.txt/ })).toBeVisible();
	await friend.goto(address);
	await expect(friend.getByRole('heading', { name: 'This link cannot be opened' })).toHaveCount(0);
	await expect(friend.getByText('for-a-friend.txt').first()).toBeVisible();
	await friendContext.close();

	const strangerContext = await browser.newContext();
	const stranger = await strangerContext.newPage();
	await stranger.goto(address);
	await expect(stranger.getByRole('heading', { name: 'This link cannot be opened' })).toBeVisible();
	await strangerContext.close();
	await page.keyboard.press('Escape');
});

test('a shared folder: everyone in it adds and deletes, and anyone can bring things back', async ({ browser }) => {
	await page.goto('/');
	await page.getByRole('button', { name: 'New', exact: true }).click();
	await page.getByRole('dialog', { name: 'Add' }).getByRole('button', { name: 'New folder' }).click(); // the Add sheet (K1308)
	await page.getByRole('textbox').fill('Family');
	await page.keyboard.press('Enter');
	await row('Family').click();
	await expect(page.getByRole('heading', { name: 'Family' })).toBeVisible();
	await page.locator('input[type=file][multiple]:not([accept])').setInputFiles([{ name: 'recipe.txt', mimeType: 'text/plain', buffer: Buffer.from('soup') }]);
	await expect(row('recipe.txt')).toBeVisible();
	await page.goto('/');
	await row('Family').getByRole('button', { name: /More actions/ }).click();
	await page.getByRole('menuitem', { name: 'Share link…' }).click();
	const share = page.getByRole('dialog', { name: /Share/ });
	await share.getByRole('combobox', { name: 'Name or username' }).fill('friend');
	const can = share.getByRole('group', { name: 'What they can do' });
	await can.getByRole('checkbox', { name: 'Can add' }).check(); // not to start with (K906)
	await expect(share.getByText('What they add takes room in your storage, not in theirs.')).toBeVisible();
	await can.getByRole('checkbox', { name: 'Can edit' }).check();
	await can.getByRole('checkbox', { name: 'Can delete' }).check();
	await share.getByRole('button', { name: 'Share', exact: true }).click();
	await expect(share.getByRole('button', { name: "Take away friend's access" })).toBeVisible();
	await page.keyboard.press('Escape');

	const context = await browser.newContext({ baseURL: new URL(page.url()).origin });
	const friend = await context.newPage();
	const friendRow = (name: string) => friend.getByRole('row').filter({ has: friend.getByText(name, { exact: true }) });
	await signedIn(friend.request, { username: 'friend', password: 'correct horse battery' });
	await friend.goto('/shared');
	// Nothing lands in the friend's own files by itself; keeping it there is their choice (K603).
	await friend.getByRole('button', { name: 'Add to My files' }).click();
	await expect(friend.getByRole('button', { name: 'Remove from My files' })).toBeVisible();
	await friend.goto('/');
	// Among the friend's own folders, with the shared mark on it (K908).
	await expect(friendRow('Family').locator('[data-shared-mark]')).toBeVisible();
	// In the folder's own middle (K1011), in the list and in the grid.
	const centred = async () => {
		const mark = (await friend.locator('[data-shared-mark] > span').first().boundingBox())!;
		const folder = (await friend.locator('[data-shared-mark]').first().locator('xpath=..').locator('svg[data-look]').first().boundingBox())!;
		expect(Math.abs(mark.x + mark.width / 2 - (folder.x + folder.width / 2))).toBeLessThan(2);
		// A little below the middle, where the folder's body is: a share of the icon, which grows with a tile (K1120).
		expect(Math.abs(mark.y + mark.height / 2 - (folder.y + folder.height / 2))).toBeLessThan(Math.max(5, folder.height * 0.13));
	};
	await centred();
	// Asked for, someone else's folders come first (K1033).
	await friend.getByRole('combobox', { name: 'Show' }).selectOption('shared-first');
	await expect(friend.getByRole('row').nth(1)).toContainText('Family');
	await friend.getByRole('combobox', { name: 'Show' }).selectOption('');
	await friend.getByRole('button', { name: 'Grid view' }).click();
	await centred();
	// No black disc under the mark in the dark (K1124); the pale one stays in the light.
	const disc = () => friend.locator('[data-shared-mark] > span').first().evaluate((e) => getComputedStyle(e).backgroundColor);
	await friend.emulateMedia({ colorScheme: 'dark' });
	expect(await disc()).toBe('rgba(0, 0, 0, 0)');
	await friend.emulateMedia({ colorScheme: 'light' });
	expect(await disc()).not.toBe('rgba(0, 0, 0, 0)');
	await friend.getByRole('button', { name: 'List view' }).click();
	await friendRow('Family').click();
	await expect(friend.getByRole('heading', { name: 'Family' })).toBeVisible();
	await expect(friendRow('recipe.txt')).toBeVisible();
	// As any folder: a path back to where it came from, and a copy out of it into one's own files (K1133).
	await expect(friend.getByRole('navigation', { name: 'Breadcrumb' }).getByRole('link', { name: 'Shared with me' })).toBeVisible();
	await friendRow('recipe.txt').getByRole('button', { name: /More actions/ }).click();
	await friend.getByRole('menuitem', { name: 'Copy to My files' }).click();
	await friend.getByRole('dialog').getByRole('button', { name: 'Copy here' }).click();
	await expect(friend.getByText('Copied “recipe.txt”')).toBeVisible();
	const friendRoot = (await (await friend.request.get('/api/v1/me')).json()).root_id;
	await expect.poll(async () => ((await (await friend.request.get(`/api/v1/nodes/${friendRoot}/children`)).json()).items as { name: string }[]).map((n) => n.name)).toContain('recipe.txt');
	await expect(friendRow('recipe.txt')).toBeVisible(); // theirs stays

	await friend.locator('input[type=file][multiple]:not([accept])').setInputFiles([{ name: 'from-friend.txt', mimeType: 'text/plain', buffer: Buffer.from('hello') }]);
	await expect(friendRow('from-friend.txt')).toBeVisible();

	await friendRow('recipe.txt').getByRole('button', { name: /More actions/ }).click();
	await friend.getByRole('menuitem', { name: 'Move to trash' }).click();
	await expect(friendRow('recipe.txt')).toHaveCount(0);
	await friend.getByRole('link', { name: 'Deleted items' }).click();
	await expect(friend.getByRole('heading', { name: 'Deleted items' })).toBeVisible();
	await expect(friend.getByRole('button', { name: 'Empty trash' })).toHaveCount(0);
	await friendRow('recipe.txt').getByRole('button', { name: /More actions/ }).click();
	await expect(friend.getByRole('menuitem', { name: 'Delete forever' })).toHaveCount(0);
	await friend.getByRole('menuitem', { name: 'Restore' }).click();
	await expect(friendRow('recipe.txt')).toHaveCount(0);
	await context.close();

	await page.goto('/');
	await expect(row('Family')).toContainText('9 B'); // what is in it: soup and hello (K728)
	await row('Family').click();
	await expect(row('recipe.txt')).toBeVisible();
	await expect(row('from-friend.txt')).toBeVisible();

	// Shared links has a People tab: the folder, and who is in it (K715).
	await page.goto('/links');
	await page.getByRole('tab', { name: /People/ }).click();
	// By person, with what each may do in words (K812).
	const people = page.getByRole('list', { name: 'Shared with people' });
	await expect(page.getByRole('group', { name: 'People' }).getByRole('button', { name: 'friend' })).toBeVisible(); // along the top (D5)
	const theirs = people.getByRole('listitem').filter({ hasText: 'Family' }).filter({ hasText: 'friend' });
	await expect(theirs.getByRole('button', { name: 'Family' })).toBeVisible();
	await expect(theirs.locator('[data-rights]')).toHaveAttribute('aria-label', /Can (view|do everything)/);

	// Made one who only adds, the friend can still add but no longer delete (K603).
	await page.goto('/');
	await row('Family').getByRole('button', { name: /More actions/ }).click();
	await page.getByRole('menuitem', { name: 'Share link…' }).click();
	const friendCan = share.getByRole('group', { name: 'What friend can do' });
	await friendCan.getByRole('checkbox', { name: 'Can edit' }).uncheck();
	await friendCan.getByRole('checkbox', { name: 'Can delete' }).uncheck();
	await expect(friendCan.getByRole('checkbox', { name: 'Can delete' })).not.toBeChecked();
	await page.keyboard.press('Escape');
	const again = await browser.newContext({ baseURL: new URL(page.url()).origin });
	const adder = await again.newPage();
	await signedIn(adder.request, { username: 'friend', password: 'correct horse battery' });
	const mine = await (await adder.request.get('/api/v1/shared-with-me')).json();
	const family = mine.folders.find((f: { node: { name: string } }) => f.node.name === 'Family');
	expect(family.can_change).toBe(false);
	expect(family.can_delete).toBe(false);
	const children = await (await adder.request.get(`/api/v1/nodes/${family.node.id}/children`)).json();
	const recipe = children.items.find((n: { name: string }) => n.name === 'recipe.txt');
	const refused = await adder.request.delete(`/api/v1/nodes/${recipe.id}`, { headers: { 'If-Match': `"${recipe.rev}"`, 'Sec-Fetch-Site': 'same-origin' } });
	expect(refused.status()).toBe(403);
	await again.close();
});

test('an attached disk has its own place in the sidebar, and is read-only', async () => {
	await page.goto('/');
	const disks = page.getByRole('list', { name: 'Disks' });
	await expect(disks.getByRole('link', { name: /Old Disk/ })).toBeVisible();
	await expect(disks.getByText(/free/)).toBeVisible();
	await disks.getByRole('link', { name: /Old Disk/ }).click();
	await expect(row('on-the-disk.txt')).toBeVisible();
	await page.locator('input[type=file][multiple]:not([accept])').setInputFiles([{ name: 'refused.txt', mimeType: 'text/plain', buffer: Buffer.from('no') }]);
	await expect(page.getByText('this folder is on a read-only disk').first()).toBeVisible();
	await page.goto('/');
});

test('backup can be turned on and runs', async () => {
	await page.goto('/');
	await page.getByRole('button', { name: /^Account/ }).click();
	await page.getByRole('menuitem', { name: 'Settings' }).click();
	await page.getByRole('tab', { name: 'Files' }).click(); // in its tab (K1135)
	await page.getByRole('button', { name: 'Backup', exact: true }).click();
	const dialog = page.getByRole('dialog', { name: 'Backup' });
	await expect(dialog.getByText('Ordinary files on your disk', { exact: false })).toBeVisible(); // the default on one's own disk
	await dialog.getByRole('checkbox', { name: 'Encrypt this copy' }).check();
	await dialog.getByLabel('Backup passphrase').fill('a long backup passphrase');
	await dialog.getByLabel('Repeat the passphrase').fill('a long backup passphrase');
	await dialog.getByRole('checkbox', { name: 'I have saved it' }).check();
	await dialog.getByRole('button', { name: 'Turn on backup' }).click();
	await expect(dialog.getByRole('button', { name: 'Back up now' })).toBeEnabled({ timeout: 20_000 });
	await expect(dialog.getByText('second-disk')).toBeVisible();
	await expect(dialog.getByText('Files', { exact: true })).toBeVisible({ timeout: 20_000 });

	// Only some folders: an 8 TB disk does not fit on a 1 TB one.
	await dialog.getByRole('checkbox', { name: 'Everything' }).uncheck();
	await expect(dialog.getByText('Only these folders.')).toBeVisible();
	await dialog.getByRole('checkbox', { name: 'Family' }).check();
	await expect(dialog.getByRole('checkbox', { name: 'Family' })).toBeChecked();
	await dialog.getByRole('checkbox', { name: 'Everything' }).check();
	await expect(dialog.getByText('Only these folders.')).toHaveCount(0);

	// Bringing back: a new folder, with nothing that is there touched.
	await dialog.getByRole('button', { name: 'Bring back' }).click();
	await expect(dialog.getByText('Nothing that is there now is changed.')).toBeVisible();
	await expect(dialog.getByRole('radio').first()).toBeChecked();
	await dialog.getByRole('button', { name: 'Bring back' }).last().click();
	await expect(dialog.getByText(/Brought back into “Restored /)).toBeVisible({ timeout: 20_000 });
	await dialog.getByRole('button', { name: 'Close' }).click();
	await page.goto('/');
	await expect(page.getByRole('link', { name: /^Restored / }).or(page.getByText(/^Restored /)).first()).toBeVisible({ timeout: 20_000 });
});

test('a folder goes back to a date, after a preview', async () => {
	await page.goto('/');
	await page.getByRole('button', { name: 'New', exact: true }).click();
	await page.getByRole('dialog', { name: 'Add' }).getByRole('button', { name: 'New folder' }).click(); // the Add sheet (K1308)
	await page.getByRole('textbox').fill('Rollback');
	await page.keyboard.press('Enter');
	await row('Rollback').click();
	await expect(page.getByRole('heading', { name: 'Rollback' })).toBeVisible();
	const put = (content: string) =>
		page.locator('input[type=file][multiple]:not([accept])').setInputFiles([{ name: 'story.txt', mimeType: 'text/plain', buffer: Buffer.from(content) }]);
	await put('the good text');
	await expect(row('story.txt')).toBeVisible();
	await page.waitForTimeout(100);
	const then = Date.now();
	await page.waitForTimeout(1100);
	const id = page.url().split('/').pop();
	const me = await (await page.request.get(`/api/v1/nodes/${id}/children`)).json();
	await page.request.delete(`/api/v1/nodes/${me.items[0].id}`, { headers: { 'If-Match': `"${me.items[0].rev}"` } });
	await page.reload();
	await expect(row('story.txt')).toHaveCount(0);

	await page.goto('/');
	await row('Rollback').getByRole('button', { name: /More actions/ }).click();
	await page.getByRole('menuitem', { name: 'Go back to a date…' }).click();
	await expect(page.locator('[data-folder]')).toContainText('Rollback');
	await page.goto(`${page.url()}&time=${then}`); // the calendar counts in minutes, this test in seconds
	await page.getByRole('button', { name: 'Make it as it was then' }).click();
	const dialog = page.getByRole('dialog', { name: 'Go back to a date' });
	await expect(dialog.getByText('Deleted items brought back: 1')).toBeVisible();
	await dialog.getByRole('button', { name: 'Go back', exact: true }).click();
	await expect(dialog).toHaveCount(0);
	await expect(page.getByRole('heading', { name: 'Rollback' })).toBeVisible(); // the folder as it is now
	await expect(row('story.txt')).toBeVisible();
});

test('search finds words inside files', async () => {
	await page.goto('/');
	await page.locator('input[type=file][multiple]:not([accept])').setInputFiles([
		{ name: 'minutes.txt', mimeType: 'text/plain', buffer: Buffer.from('The committee discussed marmalade at length.') },
		{ name: 'marmalade recipe.txt', mimeType: 'text/plain', buffer: Buffer.from('Oranges, sugar, a lemon.') }
	]);
	await expect(row('minutes.txt')).toBeVisible();
	// The background job reads it soon after the upload.
	const inside = page.getByRole('region', { name: 'Inside files' });
	await expect(async () => {
		await page.goto('/search?q=marmalade');
		await expect(inside.getByText(/discussed marmalade/)).toBeVisible({ timeout: 1000 });
	}).toPass({ timeout: 15_000 });
	// Right under the files found by name, not below an empty half screen (seen in the promo, 2026-12-06).
	// The two answers come apart: the one by name may land a moment after the one inside files.
	await expect(row('marmalade recipe.txt')).toBeVisible();
	const named = (await row('marmalade recipe.txt').boundingBox())!;
	const below = (await inside.boundingBox())!;
	expect(below.y - (named.y + named.height)).toBeLessThan(80);
});

test('other devices can be signed out', async ({ browser }) => {
	const other = await browser.newContext({ baseURL: new URL(page.url()).origin });
	const phone = await other.newPage();
	await signedIn(phone.request, user);
	// The desktop program, named by the computer it runs on.
	await signedIn(phone.request, user, { 'User-Agent': 'KeptBox-Desktop (ada-laptop; Linux)' });
	await page.goto('/');
	await page.getByRole('button', { name: /^Account/ }).click();
	await page.getByRole('menuitem', { name: 'Settings' }).click();
	await page.getByRole('button', { name: 'Devices', exact: true }).click();
	const dialog = page.getByRole('dialog', { name: 'Devices' });
	await expect(dialog.getByText('This device')).toBeVisible();
	await expect(dialog.getByText('ada-laptop · KeptBox · Linux')).toBeVisible();
	await dialog.getByRole('button', { name: 'Sign out everywhere else' }).click();
	await expect(dialog.getByRole('button', { name: 'Sign out everywhere else' })).toHaveCount(0);
	expect((await phone.request.get('/api/v1/me')).status()).toBe(401);
	await other.close();
	await dialog.getByRole('button', { name: 'Close' }).click();
});

// The smallest PDF a browser's reader accepts: one page, one filled square.
function pdf(): Buffer {
	const content = '0.2 0.4 0.8 rg 20 20 160 160 re f';
	const objects = [
		'<< /Type /Catalog /Pages 2 0 R >>',
		'<< /Type /Pages /Kids [3 0 R] /Count 1 >>',
		'<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Contents 4 0 R >>',
		`<< /Length ${content.length} >>\nstream\n${content}\nendstream`
	];
	let out = '%PDF-1.4\n';
	const offsets = objects.map((o, i) => {
		const at = out.length;
		out += `${i + 1} 0 obj\n${o}\nendobj\n`;
		return at;
	});
	const xref = out.length;
	out += `xref\n0 5\n0000000000 65535 f \n${offsets.map((o) => `${String(o).padStart(10, '0')} 00000 n \n`).join('')}`;
	return Buffer.from(`${out}trailer\n<< /Size 5 /Root 1 0 R >>\nstartxref\n${xref}\n%%EOF\n`);
}

test('videos and PDFs get a thumbnail made by the browser', async () => {
	await page.goto('/');
	// Recorded here, so the test needs no video file: a moving square, as WebM.
	const webm = await page.evaluate(async () => {
		const canvas = document.createElement('canvas');
		canvas.width = 160;
		canvas.height = 120;
		const ctx = canvas.getContext('2d')!;
		const recorder = new MediaRecorder(canvas.captureStream(10), { mimeType: 'video/webm' });
		const chunks: Blob[] = [];
		recorder.ondataavailable = (e) => chunks.push(e.data);
		const done = new Promise((resolve) => (recorder.onstop = resolve));
		recorder.start();
		for (let i = 0; i < 10; i++) {
			ctx.fillStyle = i % 2 ? '#2f5bd0' : '#d0802f';
			ctx.fillRect(0, 0, 160, 120);
			await new Promise((r) => setTimeout(r, 60));
		}
		recorder.stop();
		await done;
		const bytes = new Uint8Array(await new Blob(chunks).arrayBuffer());
		return btoa(String.fromCharCode(...bytes));
	});
	const stored: string[] = [];
	const onrequest = (r: { method(): string; url(): string }) => {
		if (r.method() === 'PUT' && r.url().includes('/thumbnail')) stored.push(r.url());
	};
	page.on('request', onrequest);
	await page.locator('input[type=file][multiple]:not([accept])').setInputFiles([
		{ name: 'clip.webm', mimeType: 'video/webm', buffer: Buffer.from(webm, 'base64') },
		{ name: 'page.pdf', mimeType: 'application/pdf', buffer: pdf() }
	]);
	const pictured = (name: string) => expect.poll(() => row(name).locator('img').evaluate((i: HTMLImageElement) => i.complete && i.naturalWidth).catch(() => 0), { timeout: 15_000 });
	await pictured('clip.webm').toBeGreaterThan(0);
	await pictured('page.pdf').toBeGreaterThan(0);
	expect(stored).toHaveLength(2);
	// In the small list a page is a white square: the PDF keeps its icon, the video shows its picture.
	await expect(row('page.pdf').locator('img')).toHaveCSS('opacity', '0');
	await expect(row('clip.webm').locator('img')).toHaveCSS('opacity', '1');

	// The server keeps them: nothing is made again.
	await page.reload();
	await pictured('clip.webm').toBeGreaterThan(0);
	await pictured('page.pdf').toBeGreaterThan(0);
	expect(stored).toHaveLength(2);
	page.off('request', onrequest);
});

function wav(seconds: number): Buffer {
	const rate = 8000;
	const data = Buffer.alloc(rate * seconds, 128); // silence, 8-bit mono
	const h = Buffer.alloc(44);
	h.write('RIFF', 0);
	h.writeUInt32LE(36 + data.length, 4);
	h.write('WAVEfmt ', 8);
	h.writeUInt32LE(16, 16);
	h.writeUInt16LE(1, 20);
	h.writeUInt16LE(1, 22);
	h.writeUInt32LE(rate, 24);
	h.writeUInt32LE(rate, 28);
	h.writeUInt16LE(1, 32);
	h.writeUInt16LE(8, 34);
	h.write('data', 36);
	h.writeUInt32LE(data.length, 40);
	return Buffer.concat([h, data]);
}

test('music plays as a queue and keeps playing while browsing', async () => {
	await page.goto('/');
	await page.locator('input[type=file]:not([webkitdirectory])').first().setInputFiles([
		{ name: 'song a.wav', mimeType: 'audio/wav', buffer: wav(30) },
		{ name: 'song b.wav', mimeType: 'audio/wav', buffer: wav(30) }
	]);
	await expect(row('song b.wav')).toBeVisible();
	await page.getByRole('region', { name: 'Uploads' }).getByRole('button', { name: 'Close' }).click();

	await row('song a.wav').click();
	const bar = page.getByRole('region', { name: 'Music player' });
	await expect(bar).toContainText('song a');
	await expect(bar.getByRole('button', { name: 'Pause' })).toBeVisible(); // it really started
	await bar.getByRole('button', { name: 'Next' }).click();
	await expect(bar).toContainText('song b');

	await page.getByRole('link', { name: 'Trash' }).click(); // another page
	await expect(bar).toContainText('song b');
	await expect(bar.getByRole('button', { name: 'Pause' })).toBeVisible();
	await bar.getByRole('button', { name: 'Close player' }).click();
	await expect(bar).toBeHidden();
});

test('a link can be changed without changing its address', async () => {
	await page.goto('/');
	await row('From the NAS').click({ button: 'right' });
	await page.getByRole('menuitem', { name: 'Share link…' }).click();
	const dlg = page.getByRole('dialog', { name: /Share/ });
	await dlg.getByRole('button', { name: 'Create and copy link' }).click();
	await dlg.getByRole('button', { name: 'Change this link' }).first().click();
	const form = dlg.getByRole('form', { name: 'Change link' });
	await form.getByLabel('Download limit').fill('7');
	// Its end, a date and a time picked, said as how long that is (K725).
	await form.getByLabel('Expires').selectOption('pick');
	const at = new Date(Date.now() + 12 * 86_400_000);
	const pad = (n: number) => String(n).padStart(2, '0');
	await form.getByLabel('Ends on').fill(`${at.getFullYear()}-${pad(at.getMonth() + 1)}-${pad(at.getDate())}T18:30`);
	// Said in whole days, rounded: what 18:30 twelve days on comes to depends on the time the test runs
	// (it failed just after midnight, at 12.8 days).
	const days = (target: Date) => Math.round((target.getTime() - Date.now()) / 86_400_000);
	const end = new Date(at);
	end.setHours(18, 30, 0, 0);
	await expect(form.getByTestId('valid-for')).toHaveText(`Valid ${days(end)} days`);
	const sent = page.waitForRequest((r) => r.method() === 'PATCH' && r.url().includes('/api/v1/links/'));
	await form.getByRole('button', { name: 'Save' }).click();
	const body = (await sent).postDataJSON();
	const ends = new Date(body.expires_at);
	expect([ends.getDate(), ends.getHours(), ends.getMinutes()]).toEqual([at.getDate(), 18, 30]);
	await expect(dlg).toContainText('0 of 7 downloads used');
	// Saved again untouched, the end is not sent: only what changed is.
	await dlg.getByRole('button', { name: 'Change this link' }).first().click();
	const again = page.waitForRequest((r) => r.method() === 'PATCH' && r.url().includes('/api/v1/links/'));
	await form.getByRole('button', { name: 'Save' }).click();
	expect('expires_at' in (await again).postDataJSON()).toBe(false);
	await dlg.getByRole('button', { name: 'Close' }).click();

	// On Shared links the pencil is beside the name, and the name opens the same editor.
	await page.goto('/links');
	const linkRow = page.getByRole('listitem').filter({ hasText: 'From the NAS' }).first();
	await linkRow.getByRole('button', { name: 'From the NAS', exact: true }).click();
	await expect(page.getByRole('dialog', { name: /Share/ })).toBeVisible();
	await page.keyboard.press('Escape');
	await expect(linkRow.getByRole('link', { name: 'Show in folder' })).toBeVisible();
});

test('selected items can be compressed, and the originals moved to the trash', async () => {
	const me = await (await page.request.get('/api/v1/me')).json();
	await page.request.post(`/api/v1/nodes/${me.root_id}/children`, { data: { name: 'To pack', kind: 'dir' } });
	await page.goto('/');
	await page.getByRole('checkbox', { name: 'Select To pack' }).click();
	await page.getByRole('toolbar', { name: 'Selection' }).getByRole('button', { name: 'Compress' }).click();
	const dlg = page.getByRole('dialog', { name: 'Compress' });
	await dlg.getByLabel('Zip name').fill('packed');
	await dlg.getByLabel('Protect with a password').check();
	await dlg.getByLabel('Zip password').fill('open sesame');
	await dlg.getByRole('button', { name: 'Compress' }).click();
	const ask = page.getByRole('dialog').filter({ hasText: '“packed.zip” is ready' });
	await ask.getByRole('button', { name: 'Move to trash' }).click();
	await expect(row('packed.zip')).toBeVisible();
	await expect(row('To pack')).toHaveCount(0);
});

test('all files can be exported as one zip', async () => {
	await page.goto('/');
	await page.getByRole('button', { name: /^Account/ }).click();
	await page.getByRole('menuitem', { name: 'Settings' }).click();
	await page.getByRole('tab', { name: 'Files' }).click(); // in its tab (K1135)
	await page.getByRole('button', { name: 'Export all my files', exact: true }).click();
	const [dl] = await Promise.all([page.waitForEvent('download'), page.getByRole('dialog').getByRole('button', { name: 'Download' }).click()]);
	expect(dl.suggestedFilename()).toMatch(/^kept-export-alice-.*\.zip$/);
});

test('an account is deleted only after typing its name', async () => {
	const res = await page.request.post('/api/v1/admin/users', { data: { username: 'ilkan.tmp', display_name: 'Someone Else', email: 'tmp@example.com', password: 'a long enough password' } });
	expect(res.ok()).toBeTruthy();
	await page.goto('/admin#people');
	const there = page.getByRole('button', { name: /^Edit (ilkan\.tmp|Someone Else)/ });
	await there.click();
	await page.getByRole('button', { name: 'Delete account…' }).click();
	await page.getByRole('dialog').filter({ hasText: 'all their files' }).getByRole('button', { name: 'Continue' }).click();
	const typed = page.getByRole('dialog').filter({ hasText: 'Confirm deletion' });
	// What to type stands there to be read, not only for screen readers (2026-12-22).
	expect((await typed.getByText('Type ilkan.tmp to delete this account').first().boundingBox())!.width).toBeGreaterThan(100);
	for (const wrong of ['wrong', 'Someone Else', 'ilkan', 'ilkantmp']) {
		await typed.getByRole('textbox').fill(wrong);
		await typed.getByRole('button', { name: 'Delete forever' }).click();
		await expect(typed.getByText('Nothing was deleted')).toBeVisible(); // and it can be put right on the spot
	}
	await typed.getByRole('button', { name: 'Cancel' }).click();
	await expect(there).toBeVisible();

	await there.click();
	await page.getByRole('button', { name: 'Delete account…' }).click();
	await page.getByRole('dialog').filter({ hasText: 'all their files' }).getByRole('button', { name: 'Continue' }).click();
	await expect(typed.getByText('Nothing was deleted')).toHaveCount(0);
	// As a phone's keyboard writes it in Turkish: a capital with its dot, and a space at the end.
	await typed.getByRole('textbox').fill('İlkan.tmp ');
	await typed.getByRole('button', { name: 'Delete forever' }).click();
	// And the administrator's own password: a page left open is not enough.
	const own = page.getByRole('dialog').filter({ hasText: 'Your password' });
	await own.getByLabel('Password', { exact: true }).fill('not that one');
	await own.getByRole('button', { name: 'Delete forever' }).click();
	await expect(page.getByText(/password is wrong|wrong password/i).first()).toBeVisible();
	await there.click();
	await page.getByRole('button', { name: 'Delete account…' }).click();
	await page.getByRole('dialog').filter({ hasText: 'all their files' }).getByRole('button', { name: 'Continue' }).click();
	await typed.getByRole('textbox').fill('ilkan.tmp');
	await typed.getByRole('button', { name: 'Delete forever' }).click();
	await own.getByLabel('Password', { exact: true }).fill('correct horse battery');
	await own.getByRole('button', { name: 'Delete forever' }).click();
	await expect(there).toHaveCount(0);
});

test('making somebody an administrator, or giving them a password, asks for one’s own', async () => {
	await page.goto('/admin#people');
	await page.getByRole('button', { name: 'Add person' }).click();
	const own = page.getByRole('dialog').filter({ hasText: 'Your password' });
	const form = page.getByRole('dialog').filter({ hasText: 'Email' });
	await form.getByLabel('Username').fill('second');
	await form.getByLabel('Email').fill('second@example.com');
	await form.getByLabel('Password', { exact: true }).fill('a long enough password');
	await form.getByLabel(/administrator/i).check();
	await form.getByRole('button', { name: 'Add', exact: true }).click();
	await own.getByRole('button', { name: 'Cancel' }).click(); // nothing happens, and what was typed is still there
	await expect(form.getByLabel('Username')).toHaveValue('second');
	await form.getByRole('button', { name: 'Add', exact: true }).click();
	await own.getByLabel('Password', { exact: true }).fill('correct horse battery');
	await own.getByRole('button', { name: 'Save' }).click();
	const there = page.getByRole('button', { name: /^Edit second/ });
	await expect(there).toBeVisible();
	// The quota is nobody's way in.
	await there.click();
	await form.getByLabel(/administrator/i).uncheck();
	await form.getByRole('button', { name: 'Save' }).click();
	await expect(form).toHaveCount(0);
	await there.click();
	await form.getByLabel('New password').fill('another long password');
	await form.getByRole('button', { name: 'Save' }).click();
	await own.getByLabel('Password', { exact: true }).fill('correct horse battery');
	await own.getByRole('button', { name: 'Save' }).click();
	await expect(page.getByText('signs them out everywhere')).toBeVisible();
	await expect(form).toHaveCount(0);
});

test('a folder can be left out of a kind\'s list, and the files stay', async () => {
	const root = (await (await page.request.get('/api/v1/me')).json()).root_id;
	const rec = await (await page.request.post(`/api/v1/nodes/${root}/children`, { data: { name: 'Voice notes', kind: 'dir' } })).json();
	const b64 = (s: string) => Buffer.from(s).toString('base64');
	for (const [name, parent] of [['memo-1.mp3', rec.id], ['tune.mp3', root]]) {
		const data = Buffer.from('ID3 not really a song');
		const made = await page.request.post('/api/v1/uploads', { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Length': String(data.length), 'Upload-Metadata': `filename ${b64(name)},parent_id ${b64(parent)}` } });
		await page.request.patch(made.headers()['location'], { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Offset': '0', 'Content-Type': 'application/offset+octet-stream' }, data });
	}
	await page.goto('/type/audio?part=files');
	await expect(page.getByText('memo-1.mp3')).toBeVisible();
	await page.getByRole('button', { name: 'Choose folders' }).click();
	const box = page.getByRole('dialog', { name: 'Choose folders' });
	await expect(box.getByText('Nothing excluded')).toBeVisible();
	await box.getByRole('button', { name: 'Add a folder' }).click();
	const picker = page.getByRole('dialog', { name: 'Exclude a folder' });
	await picker.getByRole('button', { name: 'Voice notes' }).click();
	await picker.getByRole('button', { name: 'Exclude this folder' }).click();
	await expect(box.getByText('Voice notes')).toBeVisible();
	await box.getByRole('button', { name: 'Close' }).click();
	await expect(page.getByText('memo-1.mp3')).toHaveCount(0);
	await expect(page.getByText('tune.mp3')).toBeVisible();
	// The folder's name opens it, to see what is in it (2026-12-06, the owner).
	await page.getByRole('button', { name: 'Choose folders' }).click();
	await box.getByRole('link', { name: 'Voice notes' }).click();
	await expect(page).toHaveURL(new RegExp(`/folder/${rec.id}$`));
	await expect(box).toHaveCount(0);
	await expect(row('memo-1.mp3')).toBeVisible(); // still there
	await page.request.put('/api/v1/me/excluded/audio', { data: { folders: [] } });
});

// Only some folders (2026-12-05, the owner: leaving out folder after folder was tiring): a kind's list shows only
// what is in the folders chosen; back to all, everything again.
test('a kind\'s list can be kept to only some folders, and back to all', async () => {
	const root = (await (await page.request.get('/api/v1/me')).json()).root_id;
	const mk = async (name: string) => (await (await page.request.post(`/api/v1/nodes/${root}/children`, { data: { name, kind: 'dir', exist_ok: true } })).json()).id as string;
	const keep = await mk('Albums only'), other = await mk('Podcasts only');
	const b64 = (s: string) => Buffer.from(s).toString('base64');
	for (const [name, parent] of [['kept-song.mp3', keep], ['other-show.mp3', other]]) {
		const data = Buffer.from('ID3 not really a song');
		const made = await page.request.post('/api/v1/uploads', { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Length': String(data.length), 'Upload-Metadata': `filename ${b64(name)},parent_id ${b64(parent)}` } });
		await page.request.patch(made.headers()['location'], { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Offset': '0', 'Content-Type': 'application/offset+octet-stream' }, data });
	}
	await page.goto('/type/audio?part=files');
	await expect(page.getByText('other-show.mp3')).toBeVisible();
	await page.getByRole('button', { name: 'Choose folders' }).click();
	const box = page.getByRole('dialog', { name: 'Choose folders' });
	await expect(box.getByRole('radio', { name: 'All, except these' })).toBeChecked();
	await box.getByRole('radio', { name: 'Only these' }).click();
	await expect(box.getByText('Audio and music shows only what is in these folders.', { exact: false })).toBeVisible();
	// It begins with the folders that show now (the owner, 2026-12-24): one added is beside them, and nothing goes
	// until it is taken away.
	const chosen = box.getByRole('list', { name: 'Only these' });
	await expect(chosen.getByText('Podcasts only')).toBeVisible();
	await expect(chosen.getByText('Albums only')).toBeVisible();
	await box.getByRole('button', { name: 'Close' }).click();
	await expect(page.getByText('other-show.mp3')).toBeVisible();
	await page.getByRole('button', { name: 'Choose folders' }).click();
	await box.getByRole('button', { name: 'Remove Albums only' }).click();
	await expect(chosen.getByText('Albums only')).toHaveCount(0);
	await box.getByRole('button', { name: 'Add a folder' }).click();
	const picker = page.getByRole('dialog', { name: 'Choose a folder' });
	await picker.getByRole('button', { name: 'Albums only' }).click();
	await picker.getByRole('button', { name: 'Show this folder' }).click();
	await expect(chosen.getByText('Albums only')).toBeVisible();
	await expect(chosen.getByText('Podcasts only')).toBeVisible();
	while ((await chosen.getByRole('button', { name: /^Remove / }).count()) > 1) {
		const n = await chosen.getByRole('button', { name: /^Remove / }).count();
		await chosen.getByRole('button', { name: /^Remove (?!Albums only)/ }).first().click();
		await expect(chosen.getByRole('button', { name: /^Remove / })).toHaveCount(n - 1);
	}
	await box.getByRole('button', { name: 'Close' }).click();
	await expect(page.getByText('kept-song.mp3')).toBeVisible();
	await expect(page.getByText('other-show.mp3')).toHaveCount(0);
	expect((await (await page.request.get('/api/v1/me/included/audio')).json()).items.map((n: { name: string }) => n.name)).toEqual(['Albums only']);
	// Opened again: in that way; back to all, everything.
	await page.getByRole('button', { name: 'Choose folders' }).click();
	await expect(box.getByRole('radio', { name: 'Only these' })).toBeChecked();
	await box.getByRole('radio', { name: 'All, except these' }).click();
	await box.getByRole('button', { name: 'Close' }).click();
	await expect(page.getByText('other-show.mp3')).toBeVisible();
	expect((await (await page.request.get('/api/v1/me/included/audio')).json()).items).toEqual([]);
});

// Folders suggested for Photos (2026-12-05, the owner: "the album backups should show; the other folders added to
// Files sometimes hold a program's pictures"): one whose photos say when they were taken is offered, one with a
// program's pictures is not; added, it goes from the suggestions.
test('Photos kept to some folders suggests the ones with camera photos, not those with a program\'s pictures', async () => {
	const root = (await (await page.request.get('/api/v1/me')).json()).root_id;
	const mk = async (name: string) => (await (await page.request.post(`/api/v1/nodes/${root}/children`, { data: { name, kind: 'dir', exist_ok: true } })).json()).id as string;
	const camera = await mk('Camera roll K1826'), program = await mk('Program K1826');
	const b64 = (s: string) => Buffer.from(s).toString('base64');
	const put = async (name: string, parent: string) => {
		const data = Buffer.from('not really a picture');
		const made = await page.request.post('/api/v1/uploads', { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Length': String(data.length), 'Upload-Metadata': `filename ${b64(name)},parent_id ${b64(parent)}` } });
		await page.request.patch(made.headers()['location'], { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Offset': '0', 'Content-Type': 'application/offset+octet-stream' }, data });
	};
	for (const n of ['IMG_20240101_120000.jpg', 'IMG_20240102_120000.jpg', 'IMG_20240103_120000.jpg']) await put(n, camera); // dated by their names
	for (const n of ['icon-1.png', 'icon-2.png', 'icon-3.png']) await put(n, program);
	const names = async () => ((await (await page.request.get('/api/v1/me/included/media/suggested')).json()).items as { node: { name: string } }[]).map((s) => s.node.name);
	await expect.poll(names, { timeout: 40_000 }).toContain('Camera roll K1826');
	expect(await names()).not.toContain('Program K1826');

	await page.goto('/type/media');
	await page.getByRole('button', { name: 'Choose folders' }).click();
	const box = page.getByRole('dialog', { name: 'Choose folders' });
	await expect(box.getByRole('list', { name: 'Suggested' })).toHaveCount(0); // only when choosing only some
	await box.getByRole('radio', { name: 'Only these' }).click();
	const suggested = box.getByRole('list', { name: 'Suggested' });
	// It begins with all that shows; of what is taken away, the camera's folders are suggested.
	const chosen = box.getByRole('list', { name: 'Only these' });
	await expect(chosen.getByText('Program K1826')).toBeVisible();
	for (let n = await chosen.getByRole('button', { name: /^Remove / }).count(); n > 0; n--) {
		await chosen.getByRole('button', { name: /^Remove / }).first().click();
		await expect(chosen.getByRole('button', { name: /^Remove / })).toHaveCount(n - 1);
	}
	await expect(suggested.getByText('Camera roll K1826')).toBeVisible();
	await expect(suggested.getByText('3 photos and videos')).toBeVisible();
	await expect(suggested.getByText('Program K1826')).toHaveCount(0);
	await suggested.getByRole('button', { name: 'Add Camera roll K1826' }).click();
	await expect(box.getByRole('list', { name: 'Only these' }).getByText('Camera roll K1826')).toBeVisible();
	await expect(suggested.getByText('Camera roll K1826')).toHaveCount(0);
	expect((await (await page.request.get('/api/v1/me/included/media')).json()).items.map((n: { name: string }) => n.name)).toEqual(['Camera roll K1826']);
	await page.request.put('/api/v1/me/included/media', { data: { folders: [] } });
	await box.getByRole('button', { name: 'Close' }).click();
});

test('a zip is unpacked beside itself from its menu', async () => {
	const root = (await (await page.request.get('/api/v1/me')).json()).root_id;
	const data = zip({ 'inside.txt': 'from the zip', 'deeper/more.txt': 'and more' });
	const b64 = (s: string) => Buffer.from(s).toString('base64');
	const made = await page.request.post('/api/v1/uploads', { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Length': String(data.length), 'Upload-Metadata': `filename ${b64('Unpack-me.zip')},parent_id ${b64(root)}` } });
	await page.request.patch(made.headers()['location'], { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Offset': '0', 'Content-Type': 'application/offset+octet-stream' }, data });
	await page.goto('/');
	await page.evaluate(() => localStorage.setItem('kept-view', 'list')); // a test before may have left a grid
	await page.reload();
	await row('Unpack-me.zip').click({ button: 'right' });
	// While it works it says so; held up here for long enough to see it.
	await page.route('**/extract', async (route) => {
		await new Promise((r) => setTimeout(r, 700));
		await route.continue();
	});
	await page.getByRole('menuitem', { name: 'Unpack here' }).click();
	await expect(page.getByText('Unpacking Unpack-me.zip…')).toBeVisible();
	await expect(page.getByText('Unpacked into Unpack-me')).toBeVisible();
	await expect(page.getByText('Unpacking Unpack-me.zip…')).toHaveCount(0);
	await page.unroute('**/extract');
	// Which folder came out of it: lit up in the list and in sight, and the notice leads there.
	await expect(page.locator('[data-found="long"]')).toContainText('Unpack-me');
	await expect(page.locator('[data-found="long"]')).toBeInViewport();
	await page.getByRole('button', { name: 'Open', exact: true }).click();
	await expect(row('inside.txt')).toBeVisible();
	await expect(row('deeper')).toBeVisible();

	// Where one chooses, into a folder made there.
	await page.goto('/');
	await row('Unpack-me.zip').click({ button: 'right' });
	await page.getByRole('menuitem', { name: 'Unpack to…' }).click();
	const picker = page.getByRole('dialog', { name: 'Unpack to…' });
	await picker.getByTitle('New folder').click(); // the picker's button, not a folder of that name
	const naming = picker.getByRole('textbox', { name: 'Folder name' });
	await expect(naming).toHaveValue(/^New folder( \(\d+\))?$/);
	await expect.poll(() => naming.evaluate((el: HTMLInputElement) => el.selectionEnd! - el.selectionStart! === el.value.length)).toBe(true);
	await page.keyboard.type('Unpacked there'); // in its place
	await expect(naming).toHaveValue('Unpacked there');
	await picker.getByRole('button', { name: 'Create' }).click();
	await expect(picker.getByText('Unpacked there')).toBeVisible();
	await picker.getByRole('button', { name: 'Unpack here' }).click();
	await expect(page.getByText('Unpacked into Unpack-me')).toBeVisible();
	await expect(page.locator('[data-found="long"]')).toHaveCount(0); // it is not in this folder
	await row('Unpacked there').click();
	await row('Unpack-me').click();
	await expect(row('inside.txt')).toBeVisible();
});

test('hidden files wait behind the folder\'s ⋮, the choice remembered (2026-12-09)', async () => {
	const root = (await (await page.request.get('/api/v1/me')).json()).root_id;
	const mk = async (parent: string, name: string) => (await (await page.request.post(`/api/v1/nodes/${parent}/children`, { data: { name, kind: 'dir', exist_ok: true } })).json()).id as string;
	const here = await mk(root, 'Hidden 66');
	const config = await mk(here, '.config');
	await mk(here, 'Seen');
	await mk(await mk(here, 'Dots'), '.only');
	await page.goto(`/folder/${here}`);
	await page.evaluate(() => {
		localStorage.setItem('kept-view', 'list');
		localStorage.removeItem('kept-hidden-shown');
	});
	await page.reload();
	await expect(row('Seen')).toBeVisible();
	await expect(row('.config')).toHaveCount(0); // hidden, as a file manager has them
	await page.locator('[data-folder-more]').click();
	const choice = page.getByRole('menuitemcheckbox', { name: 'Show hidden files' });
	await expect(choice).toHaveAttribute('aria-checked', 'false');
	await choice.click();
	await expect(row('.config')).toBeVisible();
	await page.reload();
	await expect(row('.config')).toBeVisible(); // remembered
	await page.locator('[data-folder-more]').click();
	await expect(page.getByRole('menuitemcheckbox', { name: 'Show hidden files' })).toHaveAttribute('aria-checked', 'true');
	await page.getByRole('menuitemcheckbox', { name: 'Show hidden files' }).click();
	await expect(row('.config')).toHaveCount(0);
	// A folder with only hidden ones in it is not said to be empty.
	await row('Dots').dblclick();
	await expect(page.getByText('Only hidden items here')).toBeVisible();
	await expect(page.getByText('This folder is empty')).toHaveCount(0);

	// The kinds' lists as the folders (the owner, 2026-12-09): a hidden file, or one in a hidden folder, only
	// when shown; search finds them all the same.
	const put = async (folder: string, names: string[]) => {
		await page.goto(`/folder/${folder}`);
		await page.locator('input[type=file][multiple]:not([accept])').setInputFiles(names.map((name) => ({ name, mimeType: 'text/plain', buffer: Buffer.from(name) })));
		await uploadsDone();
	};
	await put(config, ['secret-68.txt']);
	await put(here, ['.notes-68.txt', 'plain-68.txt']);
	await page.goto('/type/documents');
	await expect(row('plain-68.txt')).toBeVisible();
	await expect(row('.notes-68.txt')).toHaveCount(0);
	await expect(row('secret-68.txt')).toHaveCount(0);
	await page.goto('/search?q=notes-68');
	await expect(row('.notes-68.txt')).toBeVisible();
	await page.evaluate(() => localStorage.setItem('kept-hidden-shown', 'on'));
	await page.goto('/type/documents');
	await expect(row('.notes-68.txt')).toBeVisible();
	await expect(row('secret-68.txt')).toBeVisible();
	await page.evaluate(() => localStorage.removeItem('kept-hidden-shown'));
});
