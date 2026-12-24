import { expect, test, type Page } from '@playwright/test';
import { pdf } from './helpers.ts';
import { readFileSync } from 'node:fs';
import { serverName } from '../src/lib/names.ts';

// A phone: touch only, small screen. Runs after drive.spec.ts on the same
// server, so the account exists already.
test.use({ hasTouch: true, isMobile: true, viewport: { width: 390, height: 780 } });

const account = { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' };

// Sign-ins are rate limited, so the tests here share one session.
let cookies: Awaited<ReturnType<ReturnType<Page['context']>['cookies']>> = [];

async function signIn(page: Page) {
	if (cookies.length) {
		await page.context().addCookies(cookies);
	} else {
		await page.request.post('/api/v1/setup', { data: account }); // refused once set up
		const res = await page.request.post('/api/v1/auth/login', { data: { login: account.username, password: account.password } });
		expect(res.ok()).toBeTruthy();
		cookies = await page.context().cookies();
	}
	const me = await (await page.request.get('/api/v1/me')).json();
	return me.root_id as string;
}

async function longPress(page: Page, x: number, y: number) {
	const cdp = await page.context().newCDPSession(page);
	await cdp.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [{ x, y }] });
	await page.waitForTimeout(600);
	await cdp.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
}

test('tap opens, long press selects, the add button is within reach', async ({ page }) => {
	const root = await signIn(page);
	for (const name of ['Phone one', 'Phone two']) {
		await page.request.post(`/api/v1/nodes/${root}/children`, { data: { name, kind: 'dir', exist_ok: true } });
	}
	await page.goto('/');
	const row = (name: string) => page.getByRole('row').filter({ hasText: name });

	await expect(page.getByRole('button', { name: 'Add' })).toBeVisible();
	await expect(page.getByRole('button', { name: 'Upload', exact: true })).toBeHidden();

	await row('Phone one').tap();
	await expect(page.getByRole('heading', { name: 'Phone one' })).toBeVisible();
	await page.goBack();

	// In a full run My files holds a hundred folders or more: the long press is pressed where the row is on screen.
	await row('Phone one').scrollIntoViewIfNeeded();
	const box = (await row('Phone one').boundingBox())!;
	await longPress(page, box.x + 120, box.y + box.height / 2);
	await expect(page.getByRole('toolbar', { name: 'Selection' })).toContainText('1 selected');
	await expect(page).toHaveURL(/\/$/); // selecting did not open it

	// A quarter smaller than it was (72 px), rows as tall as the app's (K726).
	const add = (await page.getByRole('button', { name: 'Add' }).boundingBox())!;
	expect(Math.round(add.width)).toBe(54);
	expect(Math.round(box.height)).toBe(48); // the small list, as the app's (K810; as it was, 2026-12-20)

	await row('Phone two').tap(); // while selecting, a tap adds
	await expect(page.getByRole('toolbar', { name: 'Selection' })).toContainText('2 selected');
	await page.getByRole('button', { name: 'Clear selection' }).tap();
	await expect(page.getByRole('toolbar', { name: 'Selection' })).toBeHidden();
});

test('small rows show immediate touch feedback and have a full-sized menu', async ({ page }) => {
	const root = await signIn(page);
	const make = async (parent: string, name: string) => {
		const response = await page.request.post(`/api/v1/nodes/${parent}/children`, { data: { name, kind: 'dir', exist_ok: true } });
		expect(response.ok()).toBeTruthy();
		return (await response.json()).id;
	};
	const place = await make(root, 'Row feedback');
	await make(place, 'First folder');
	await make(place, 'Last folder');
	await page.goto(`/folder/${place}`);
	const first = page.getByRole('row').filter({ hasText: 'First folder' });
	const last = page.getByRole('row').filter({ hasText: 'Last folder' });
	await expect(first).toHaveCSS('border-bottom-width', '1px');
	await expect(last).toHaveCSS('border-bottom-width', '0px');
	await expect(first).toHaveCSS('-webkit-tap-highlight-color', 'rgba(0, 0, 0, 0)');
	// The small list, its names semibold and 15 px, its picture 40 px: 14 and 36 read as cramped (2026-12-20,
	// the owner); the large list is the roomy one.
	await expect(first.locator('[data-name-text]')).toHaveCSS('font-weight', '600');
	await expect(first.locator('[data-name-text]')).toHaveCSS('font-size', '15px');
	await expect(first.locator('[data-name] svg[data-look]')).toHaveCSS('width', '34px'); // the folder at nearly the whole 40, as in the app

	const box = (await first.boundingBox())!;
	const cdp = await page.context().newCDPSession(page);
	await cdp.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [{ x: box.x + 130, y: box.y + box.height / 2 }] });
	try {
		const { background, line } = await first.evaluate((row) => {
			const style = getComputedStyle(row);
			return { background: style.backgroundColor, line: style.borderBottomColor };
		});
		expect(background).toBe(line);
	} finally {
		await cdp.send('Input.dispatchTouchEvent', { type: 'touchCancel', touchPoints: [] });
	}
	await expect(first).toHaveAttribute('aria-selected', 'false');
});

test('a finger holds a file, then carries it onto a folder', async ({ page }) => {
	const root = await signIn(page);
	const make = async (name: string) => (await (await page.request.post(`/api/v1/nodes/${root}/children`, { data: { name, kind: 'dir', exist_ok: true } })).json()).id as string;
	const place = await make('Carry place');
	const b64 = (s: string) => Buffer.from(s).toString('base64');
	const made = await page.request.post('/api/v1/uploads', { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Length': '1', 'Upload-Metadata': `filename ${b64('carried.txt')},parent_id ${b64(place)}` } });
	await page.request.patch(made.headers()['location'], { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Offset': '0', 'Content-Type': 'application/offset+octet-stream' }, data: Buffer.from('x') });
	await page.request.post(`/api/v1/nodes/${place}/children`, { data: { name: 'Inner', kind: 'dir', exist_ok: true } });
	await page.goto(`/folder/${place}`);
	const row = (name: string) => page.getByRole('row').filter({ hasText: name });
	await expect(row('carried.txt')).toBeVisible();
	const from = (await row('carried.txt').boundingBox())!, to = (await row('Inner').boundingBox())!;
	const start = { x: from.x + 120, y: from.y + from.height / 2 }, end = { x: to.x + 120, y: to.y + to.height / 2 };

	const cdp = await page.context().newCDPSession(page);
	await cdp.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [start] });
	await page.waitForTimeout(600);
	await expect(page.getByRole('toolbar', { name: 'Selection' })).toContainText('1 selected');
	await cdp.send('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: [{ x: start.x, y: (start.y + end.y) / 2 }] });
	await cdp.send('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: [end] });
	await expect(row('Inner')).toHaveClass(/kb-drop/);
	await cdp.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
	await expect(row('carried.txt')).toHaveCount(0);
	const inner = (await (await page.request.get(`/api/v1/nodes/${place}/children`)).json()).items.find((n: { name: string }) => n.name === 'Inner');
	expect((await (await page.request.get(`/api/v1/nodes/${inner.id}/children`)).json()).items.map((n: { name: string }) => n.name)).toEqual(['carried.txt']);

	// Held and let go without moving it only selects; dragging a list before the hold still scrolls it.
	await page.goto(`/folder/${place}`);
	const box = (await row('Inner').boundingBox())!;
	await longPress(page, box.x + 120, box.y + box.height / 2);
	await expect(page.getByRole('toolbar', { name: 'Selection' })).toContainText('1 selected');
	await expect(page).toHaveURL(new RegExp(place));
});

test('view options wait behind one button, and a filter stays visible', async ({ page }) => {
	await signIn(page);
	await page.goto('/');
	await page.locator('input[type=file][multiple]:not([accept])').first().setInputFiles([{ name: 'phone-note.txt', mimeType: 'text/plain', buffer: Buffer.from('hello') }]);
	await expect(page.getByRole('row').filter({ hasText: 'phone-note.txt' })).toBeVisible();

	// Nothing but the title and one button on the toolbar.
	await expect(page.getByRole('combobox', { name: 'Show' })).toHaveCount(0);
	await expect(page.getByRole('combobox', { name: 'Sort by' })).toHaveCount(0);
	await expect(page.getByRole('heading', { name: 'My files' })).toBeVisible();
	const heading = await page.getByRole('heading', { name: 'My files' }).boundingBox();
	const button = await page.getByRole('button', { name: 'View', exact: true }).boundingBox();
	expect(Math.abs(heading!.y + heading!.height / 2 - (button!.y + button!.height / 2))).toBeLessThan(6); // one row
	expect(await page.getByRole('heading', { name: 'My files' }).evaluate((h) => h.scrollWidth <= h.clientWidth)).toBe(true); // not cut off

	await page.getByRole('button', { name: 'View', exact: true }).click();
	const sheet = page.getByRole('dialog', { name: 'View' });
	await sheet.getByRole('combobox', { name: 'Show' }).selectOption('videos');
	await sheet.getByRole('button', { name: 'Done' }).click();
	await expect(sheet).toHaveCount(0);
	await expect(page.getByRole('row').filter({ hasText: 'phone-note.txt' })).toHaveCount(0);

	// A change elsewhere refreshes the session; the filter must survive that.
	const me = await (await page.request.get('/api/v1/me')).json();
	const refreshed = page.waitForResponse((r) => r.url().endsWith('/api/v1/me'));
	await page.request.post(`/api/v1/nodes/${me.root_id}/children`, { data: { name: `Elsewhere ${Date.now()}`, kind: 'dir' } });
	await refreshed;
	await page.waitForTimeout(300);
	await expect(page.getByRole('button', { name: 'All', exact: true })).toBeVisible();
	await expect(page.getByRole('row').filter({ hasText: 'phone-note.txt' })).toHaveCount(0);

	await page.getByRole('button', { name: 'All', exact: true }).click();
	await expect(page.getByRole('row').filter({ hasText: 'phone-note.txt' })).toBeVisible();
});

test('the menu opens and closes with a swipe', async ({ page }) => {
	await signIn(page);
	await page.goto('/');
	const swipe = (from: number, to: number, y = 300) =>
		page.evaluate(
			([from, to, y]) => {
				const touch = (x: number) => new Touch({ identifier: 1, target: document.body, clientX: x, clientY: y });
				document.body.dispatchEvent(new TouchEvent('touchstart', { bubbles: true, touches: [touch(from)], changedTouches: [touch(from)] }));
				document.body.dispatchEvent(new TouchEvent('touchend', { bubbles: true, touches: [], changedTouches: [touch(to)] }));
			},
			[from, to, y]
		);
	const menu = page.getByRole('navigation', { name: 'Main' });
	await expect(page.getByRole('heading', { name: 'My files' })).toBeVisible(); // the page is up, its swipe heard
	await expect(menu).toHaveCount(0);
	await swipe(200, 350); // in the middle of the screen: not the menu
	await expect(menu).toHaveCount(0);
	await swipe(10, 40); // too short
	await expect(menu).toHaveCount(0);
	await swipe(10, 200);
	await expect(menu).toBeVisible();
	await swipe(300, 80);
	await expect(menu).toHaveCount(0);
});

// A folder of its own, full of files, opened on the phone.
async function folderOf(page: Page, name: string, count: number, type = 'text/plain', extension = 'txt') {
	const root = await signIn(page);
	const res = await page.request.post(`/api/v1/nodes/${root}/children`, { data: { name, kind: 'dir', exist_ok: true } });
	expect(res.ok()).toBeTruthy();
	const { id } = await res.json();
	await page.goto(`/folder/${id}`);
	const files = Array.from({ length: count }, (_, i) => ({ name: `file-${String(i).padStart(2, '0')}.${extension}`, mimeType: type, buffer: Buffer.from(`file ${i} of ${name}`) }));
	await page.locator('input[type=file]').first().setInputFiles(files);
	await expect(page.getByRole('row').filter({ hasText: `file-${String(count - 1).padStart(2, '0')}` })).toBeVisible({ timeout: 30_000 });
	await page.getByLabel('Uploads').getByRole('button', { name: 'Close', exact: true }).tap();
	return id as string;
}

const rowOf = (page: Page, i: number) => page.getByRole('row').filter({ hasText: `file-${String(i).padStart(2, '0')}` });
const selectedRows = (page: Page) => page.locator('[role=row][aria-selected=true]');

async function hold(page: Page, row: ReturnType<Page['getByRole']>) {
	await row.scrollIntoViewIfNeeded();
	const box = (await row.boundingBox())!;
	await longPress(page, box.x + 120, box.y + box.height / 2);
}

test('the selection bar stays in sight down a long list', async ({ page }) => {
	await folderOf(page, 'Long list', 40);
	await hold(page, rowOf(page, 0));
	const bar = page.getByRole('toolbar', { name: 'Selection' });
	await expect(bar).toBeVisible();

	await rowOf(page, 39).scrollIntoViewIfNeeded();
	await rowOf(page, 39).tap();
	await expect(page.getByText('2 selected')).toBeVisible();
	const box = (await bar.boundingBox())!;
	expect(box.y).toBeGreaterThanOrEqual(0);
	expect(box.y).toBeLessThan(150);
	expect(box.height).toBeLessThan(60); // one row: it stays out of the way of the list
	await expect(bar.getByRole('button', { name: 'Move to trash' })).toBeInViewport();
});

test('holding a second item selects everything between', async ({ page }) => {
	await folderOf(page, 'Between', 8);
	await hold(page, rowOf(page, 1));
	await expect(selectedRows(page)).toHaveCount(1);
	await hold(page, rowOf(page, 5));
	await expect(page.getByText('5 selected')).toBeVisible();
	await expect(selectedRows(page)).toHaveCount(5);
	await expect(rowOf(page, 0)).toHaveAttribute('aria-selected', 'false');
	await expect(rowOf(page, 3)).toHaveAttribute('aria-selected', 'true');
	await expect(rowOf(page, 6)).toHaveAttribute('aria-selected', 'false');

	// It goes on from there, in either direction.
	await hold(page, rowOf(page, 7));
	await expect(selectedRows(page)).toHaveCount(7);

	// A tap takes one out, and the next range starts from what is still selected.
	await rowOf(page, 7).tap();
	await expect(selectedRows(page)).toHaveCount(6);
	await hold(page, rowOf(page, 0));
	await expect(selectedRows(page)).toHaveCount(7);
	await expect(rowOf(page, 7)).toHaveAttribute('aria-selected', 'false');
});

test('back ends a selection before it leaves the page', async ({ page }) => {
	const first = await folderOf(page, 'Back one', 3);
	const url = page.url();
	await page.goto('/recent');
	await page.goto(url);
	await hold(page, rowOf(page, 1));
	await expect(selectedRows(page)).toHaveCount(1);

	await page.goBack();
	await expect(selectedRows(page)).toHaveCount(0);
	await expect(page.getByRole('toolbar', { name: 'Selection' })).toHaveCount(0);
	expect(page.url()).toContain(first);

	await page.goBack();
	await expect(page).toHaveURL(/recent/);
	await page.goForward();

	// Clearing it by hand leaves nothing behind: back still leaves in one go.
	await expect(rowOf(page, 1)).toBeVisible();
	await hold(page, rowOf(page, 1));
	await page.getByRole('button', { name: 'Clear selection' }).tap();
	await expect(page.getByRole('toolbar', { name: 'Selection' })).toHaveCount(0);
	expect(page.url()).toContain(first);
	await page.goBack();
	await expect(page).toHaveURL(/recent/);
});

test('going to another folder while selecting stays there', async ({ page }) => {
	const root = await signIn(page);
	const sub = await (await page.request.post(`/api/v1/nodes/${root}/children`, { data: { name: 'Elsewhere', kind: 'dir', exist_ok: true } })).json();
	await folderOf(page, 'Leaving', 3);
	await hold(page, rowOf(page, 1));
	await expect(selectedRows(page)).toHaveCount(1);
	await page.evaluate((href) => {
		const a = document.createElement('a');
		a.href = href;
		document.body.append(a);
		a.click();
	}, `/folder/${sub.id}`);
	await expect(page).toHaveURL(new RegExp(sub.id));
	await page.waitForTimeout(300);
	await expect(page).toHaveURL(new RegExp(sub.id));
	await expect(page.getByRole('toolbar', { name: 'Selection' })).toHaveCount(0);
});

test('music from the side menu can be selected and acted on', async ({ page }) => {
	await folderOf(page, 'Songs', 4, 'audio/mpeg', 'mp3');
	await page.goto('/type/audio?part=files');
	await hold(page, rowOf(page, 0));
	await expect(page.getByRole('toolbar', { name: 'Selection' })).toBeVisible();
	await hold(page, rowOf(page, 2));
	await expect(page.getByText('3 selected')).toBeVisible();

	await page.getByRole('button', { name: 'Move to trash' }).tap();
	await expect(page.getByText('Moved 3 items to the trash')).toBeVisible();
	await expect(rowOf(page, 3).first()).toBeVisible();
	await expect(page.getByRole('toolbar', { name: 'Selection' })).toHaveCount(0);
});

test('nothing lies over the pictures in a dense grid', async ({ page }) => {
	await folderOf(page, 'Dense', 5);
	await page.evaluate(() => {
		localStorage.setItem('kept-view', 'grid');
		localStorage.setItem('kept-grid-columns', '4');
	});
	await page.reload();
	const tile = page.getByRole('gridcell').filter({ hasText: 'file-00' });
	await expect(tile).toBeVisible();
	await expect(tile.getByRole('button', { name: /More actions/ })).toBeHidden();

	// The same actions are one hold away.
	const box = (await tile.boundingBox())!;
	await longPress(page, box.x + box.width / 2, box.y + box.height / 2);
	await page.getByRole('button', { name: 'More actions' }).tap();
	await expect(page.getByRole('menuitem', { name: 'Rename' })).toBeVisible();
	await page.mouse.click(5, 400);

	// With room for it, the button sits under the picture, not on it.
	await page.evaluate(() => localStorage.setItem('kept-grid-columns', '2'));
	await page.reload();
	await expect(tile).toBeVisible();
	const button = (await tile.getByRole('button', { name: /More actions/ }).boundingBox())!;
	const picture = (await tile.locator('.aspect-\\[4\\/3\\]').boundingBox())!;
	expect(button.y).toBeGreaterThanOrEqual(picture.y + picture.height);
	await page.evaluate(() => {
		localStorage.setItem('kept-view', 'list');
		localStorage.removeItem('kept-grid-columns');
	});
});

test('the music controls are big, and closing is far from them', async ({ page }) => {
	await folderOf(page, 'Player', 2, 'audio/mpeg', 'mp3');
	await rowOf(page, 0).tap();
	const bar = page.getByRole('region', { name: 'Music player' });
	await expect(bar).toBeVisible();

	const next = (await bar.getByRole('button', { name: 'Next' }).boundingBox())!;
	const close = (await bar.getByRole('button', { name: 'Close player' }).boundingBox())!;
	const main = (await bar.getByRole('button', { name: /^(Play|Pause)$/ }).boundingBox())!;
	expect(next.width).toBeGreaterThanOrEqual(48); // what a thumb needs
	expect(main.width).toBeGreaterThan(next.width);
	expect(next.y - (close.y + close.height)).toBeGreaterThan(16); // another row

	// The add button stays clear of it.
	const add = (await page.getByRole('button', { name: 'Add', exact: true }).boundingBox())!;
	expect(add.y + add.height).toBeLessThanOrEqual((await bar.boundingBox())!.y);
});

test('a list on a phone says how big things are', async ({ page }) => {
	await folderOf(page, 'Sizes', 1);
	await expect(rowOf(page, 0).getByText(/^\d+ B · /)).toBeVisible();
});

test('restoring many items says so once, and emptying says what came free', async ({ page }) => {
	await folderOf(page, 'Restore many', 6);
	const items = (await (await page.request.get(`/api/v1/nodes/${page.url().split('/').pop()}/children`)).json()).items;
	for (const n of items) await page.request.delete(`/api/v1/nodes/${n.id}`, { headers: { 'If-Match': `"${n.rev}"` } });
	await page.goto('/trash');
	await hold(page, rowOf(page, 0).first());
	await page.getByRole('button', { name: 'Select all' }).tap();
	await page.getByRole('button', { name: 'Restore' }).tap();
	await expect(page.getByText(/^Restored \d+ items$/)).toBeVisible();
	await expect(page.getByRole('status')).toHaveCount(1);

	// Permanently gone: the storage figures say how much.
	const left = (await (await page.request.get('/api/v1/trash')).json()).items;
	expect(left.length).toBe(0);
	const back = (await (await page.request.get(`/api/v1/nodes/${items[0].parent_id}/children`)).json()).items;
	for (const n of back.slice(0, 2)) await page.request.delete(`/api/v1/nodes/${n.id}`, { headers: { 'If-Match': `"${n.rev}"` } });
	await page.reload();
	await page.getByRole('button', { name: 'Empty trash' }).tap();
	await page.getByRole('dialog').getByRole('button', { name: 'Empty trash' }).tap();
	await expect(page.getByText(/ freed$|^Done$/)).toBeVisible();
});

// Whether something other than white was drawn: the text.
const inked = (canvas: ReturnType<Page['locator']>) =>
	canvas.evaluate((c: HTMLCanvasElement) => {
		if (!c.width) return false;
		const { data } = c.getContext('2d')!.getImageData(0, 0, c.width, c.height);
		for (let i = 0; i < data.length; i += 4) if (data[i] < 128) return true;
		return false;
	});

test('the bar of a photo fits a small phone: favorite, rotate and delete within reach, the name readable', async ({ page }) => {
	const root = await signIn(page);
	await page.setViewportSize({ width: 360, height: 740 });
	const folder = await (await page.request.post(`/api/v1/nodes/${root}/children`, { data: { name: 'Bar of a photo', kind: 'dir', exist_ok: true } })).json();
	await page.goto(`/folder/${folder.id}`);
	const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64');
	await page.locator('input[type=file]').first().setInputFiles({ name: 'bar-of-a-photo.png', mimeType: 'image/png', buffer: png });
	await page.getByRole('row').filter({ hasText: 'bar-of-a-photo.png' }).tap();
	const viewer = page.getByRole('dialog', { name: 'bar-of-a-photo.png' });
	for (const name of ['Add to favorites', 'Rotate', 'Move to trash', 'Details', 'Download']) {
		const b = (await viewer.getByRole('button', { name, exact: true }).boundingBox())!;
		expect(b.width, name).toBeGreaterThanOrEqual(31); // whole, not squeezed: 2.25 of the site's 14 px
		expect(b.x + b.width, name).toBeLessThanOrEqual(360);
	}
	expect((await viewer.getByRole('heading').boundingBox())!.width).toBeGreaterThan(80);
	await viewer.getByRole('button', { name: 'Rotate' }).tap();
	await expect(viewer.getByRole('img', { name: 'bar-of-a-photo.png' })).toHaveAttribute('style', /rotate\(90deg\)/);
	await viewer.getByRole('button', { name: 'Move to trash' }).tap();
	await expect(viewer).toHaveCount(0);
});

test('a PDF opens inside the page, and never as a download', async ({ page }) => {
	const root = await signIn(page);
	const folder = await (await page.request.post(`/api/v1/nodes/${root}/children`, { data: { name: 'Papers', kind: 'dir', exist_ok: true } })).json();
	await page.goto(`/folder/${folder.id}`);
	await page.locator('input[type=file]').first().setInputFiles({ name: 'paper.pdf', mimeType: 'application/pdf', buffer: pdf(30) });
	let downloads = 0;
	page.on('download', () => downloads++);
	await page.getByRole('row').filter({ hasText: 'paper.pdf' }).tap();
	const viewer = page.getByRole('dialog', { name: 'paper.pdf' });

	const first = viewer.getByRole('img', { name: 'Page 1', exact: true }).locator('canvas');
	await expect(first).toBeVisible();
	await expect(viewer.getByText('1 / 30')).toBeVisible();
	await expect.poll(() => inked(first), { timeout: 15_000 }).toBe(true); // Helvetica is not in the file

	// Only what is near the screen is kept as a picture.
	const far = viewer.getByRole('img', { name: 'Page 30', exact: true }).locator('canvas');
	expect(await far.evaluate((c: HTMLCanvasElement) => c.width)).toBe(0);
	await viewer.getByRole('img', { name: 'Page 30', exact: true }).scrollIntoViewIfNeeded();
	await expect.poll(() => inked(far), { timeout: 15_000 }).toBe(true);
	await expect(viewer.getByText('30 / 30')).toBeVisible();
	await expect.poll(() => first.evaluate((c: HTMLCanvasElement) => c.width)).toBe(0);

	const page30 = viewer.getByRole('img', { name: 'Page 30', exact: true });
	const before = (await page30.boundingBox())!.width;
	await viewer.getByRole('button', { name: 'Zoom in' }).tap();
	await expect.poll(async () => (await page30.boundingBox())!.width).toBeGreaterThan(before * 1.3);
	await expect.poll(() => inked(far), { timeout: 15_000 }).toBe(true);
	expect(downloads).toBe(0);

	// A tap reads it full screen, another brings the bar back.
	const close = viewer.getByRole('button', { name: 'Close preview' });
	await page30.tap();
	await expect(close).toBeHidden();
	await page30.tap();
	await expect(close).toBeVisible();
	// The handle on the right takes it back to the start, saying the page.
	const handle = viewer.locator('[data-pdf-handle]');
	const box = (await handle.boundingBox())!;
	await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
	await page.mouse.down();
	await page.mouse.move(box.x + box.width / 2, 0, { steps: 8 });
	await expect(handle).toContainText('/ 30');
	await page.mouse.up();
	await expect(viewer.getByText('1 / 30')).toBeVisible();
});

test('a broken PDF says so', async ({ page }) => {
	const root = await signIn(page);
	const folder = await (await page.request.post(`/api/v1/nodes/${root}/children`, { data: { name: 'Papers', kind: 'dir', exist_ok: true } })).json();
	await page.goto(`/folder/${folder.id}`);
	await page.locator('input[type=file]').first().setInputFiles({ name: 'broken.pdf', mimeType: 'application/pdf', buffer: Buffer.from('%PDF-1.4 this is not one') });
	await page.getByRole('row').filter({ hasText: 'broken.pdf' }).tap();
	await expect(page.getByRole('dialog', { name: 'broken.pdf' }).getByText('No preview available')).toBeVisible();
});

test('on a phone a menu comes up from the bottom, across the screen (K726)', async ({ page }) => {
	await signIn(page);
	await page.goto('/');
	await page.getByRole('button', { name: 'Add' }).tap();
	// The Add sheet, as the app's (K1308): from the bottom, across; four on top, video left of the camera.
	const menu = page.getByRole('dialog', { name: 'Add' });
	await expect(menu).toBeVisible();
	const four = menu.getByRole('list', { name: 'Most used' }).getByRole('button');
	await expect(four).toHaveText(['Photos', 'Video', 'Camera', 'Files']);
	const at = (await menu.boundingBox())!;
	expect(Math.round(at.x)).toBe(0);
	expect(Math.round(at.width)).toBe(390);
	expect(Math.round(at.y + at.height)).toBe(780);
	await expect(menu.getByRole('button', { name: 'New folder' })).toBeVisible();
	await page.touchscreen.tap(195, 100); // the dimmed page around it closes it
	await expect(menu).toBeHidden();
});

test('on a phone a file sheet has its main actions on top, and its handle drags it away (C1, K1015)', async ({ page }) => {
	const root = await signIn(page);
	const folder = await (await page.request.post(`/api/v1/nodes/${root}/children`, { data: { name: 'Sheet', kind: 'dir', exist_ok: true } })).json();
	await page.goto(`/folder/${folder.id}`);
	await page.locator('input[type=file]').first().setInputFiles({ name: 'note.txt', mimeType: 'text/plain', buffer: Buffer.from('hi') });
	const row = page.getByRole('row').filter({ hasText: 'note.txt' });
	await row.getByRole('button', { name: /More actions/ }).tap();
	const menu = page.getByRole('menu');
	const share = (await menu.getByRole('menuitem', { name: 'Share link…' }).boundingBox())!;
	const heart = (await menu.getByRole('menuitem', { name: 'Add to favorites' }).boundingBox())!;
	expect(Math.abs(share.y - heart.y)).toBeLessThan(2); // side by side
	expect(share.x).toBeLessThan(heart.x);
	const handle = (await menu.locator('[data-sheet-handle]').boundingBox())!;
	await page.mouse.move(handle.x + handle.width / 2, handle.y + 10);
	await page.mouse.down();
	await page.mouse.move(handle.x + handle.width / 2, handle.y + 200, { steps: 8 });
	await page.mouse.up();
	await expect(menu).toBeHidden();
});

test('on a phone the Photos page\'s tabs all fit its width, Albums too (K1311, K301; the Map its own page, K1729)', async ({ page }) => {
	await signIn(page);
	// In English and in Turkish, whose words are longer ("Fotoğraflar"): each whole, all in sight.
	for (const language of ['en', 'tr']) {
		await page.goto('/type/media');
		await page.evaluate((l) => localStorage.setItem('kept-language', l), language);
		await page.reload();
		const tabs = page.locator('nav[data-media-tabs] a');
		await expect(tabs).toHaveCount(4);
		for (let i = 0; i < 4; i++) {
			const r = (await tabs.nth(i).boundingBox())!;
			expect(r.x).toBeGreaterThanOrEqual(0);
			expect(r.x + r.width).toBeLessThanOrEqual(390);
			expect(await tabs.nth(i).evaluate((el) => [...el.querySelectorAll('span')].filter((s) => getComputedStyle(s).position !== 'absolute').every((s) => s.scrollWidth <= s.clientWidth + 1)), `${language} ${i}`).toBe(true); // each word whole
		}
	}
	await page.evaluate(() => localStorage.setItem('kept-language', 'en'));
});

test('every sheet from the bottom goes down with a finger: the Add sheet and the View sheet (K1501)', async ({ page }) => {
	await signIn(page);
	await page.goto('/');
	const drag = async (handle: import('@playwright/test').Locator, by: number) => {
		const h = (await handle.boundingBox())!;
		await page.mouse.move(h.x + h.width / 2, h.y + h.height / 2);
		await page.mouse.down();
		await page.mouse.move(h.x + h.width / 2, h.y + h.height / 2 + by, { steps: 8 });
		await page.mouse.up();
	};
	await page.getByRole('button', { name: 'Add' }).tap();
	const add = page.getByRole('dialog', { name: 'Add' });
	await expect(add).toBeVisible();
	await drag(add.locator('[data-sheet-handle]'), 30); // a little: it springs back
	await page.waitForTimeout(300);
	await expect(add).toBeVisible();
	await drag(add.locator('[data-sheet-handle]'), 250);
	await expect(add).toHaveCount(0);
	await expect(page).toHaveURL(/\/$/); // only the sheet went
	await page.getByRole('button', { name: 'View', exact: true }).tap();
	const view = page.getByRole('dialog', { name: 'View' });
	await expect(view).toBeVisible();
	await drag(view.locator('[data-sheet-handle]'), 250);
	await expect(view).toHaveCount(0);
});

test('a sheet closed by a tap keeps the tap; back and its button close it; the account menu drops down (K801, K802)', async ({ page }) => {
	const root = await signIn(page);
	await page.request.post(`/api/v1/nodes/${root}/children`, { data: { name: 'Under the sheet', kind: 'dir', exist_ok: true } });
	await page.goto('/');
	const under = page.getByRole('row').filter({ hasText: 'Under the sheet' });
	await expect(under).toBeVisible();
	const first = (await page.getByRole('row').nth(1).boundingBox())!; // the first folder, high on the page
	const add = page.getByRole('dialog', { name: 'Add' }); // the Add sheet (K1308)
	const menu = page.getByRole('menu');
	await page.getByRole('button', { name: 'Add' }).tap();
	await expect(add).toBeVisible();
	expect(first.y + first.height).toBeLessThan((await add.boundingBox())!.y); // above the sheet
	await page.touchscreen.tap(first.x + 120, first.y + first.height / 2); // right on a folder
	await expect(add).toBeHidden();
	await page.waitForTimeout(400);
	await expect(page).toHaveURL(/\/$/); // the folder did not open
	// Back closes it and stays on the page.
	await page.getByRole('button', { name: 'Add' }).tap();
	await expect(add).toBeVisible();
	await page.goBack();
	await expect(add).toBeHidden();
	await expect(page).toHaveURL(/\/$/);
	await expect(under).toBeVisible();
	// Its own close button; and a chosen item still runs.
	await page.getByRole('button', { name: 'Add' }).tap();
	await add.getByRole('button', { name: 'Close' }).tap();
	await expect(add).toBeHidden();
	await page.getByRole('button', { name: 'Add' }).tap();
	await add.getByRole('button', { name: 'New folder' }).tap();
	await expect(page.getByRole('textbox', { name: 'Folder name' })).toBeVisible();
	await page.keyboard.press('Escape');
	// The account menu opens from the top as a dropdown, not from the bottom.
	await page.getByRole('button', { name: /^Account:/ }).tap();
	const drop = (await menu.boundingBox())!;
	expect(drop.y).toBeLessThan(200);
	expect(drop.width).toBeLessThan(390);
});

// A name the server would refuse goes as one that looks the same (K1703), by the same table as the app's.
test('names the server refuses become ones that look the same, as in the app', () => {
	const table: { in: string; out: string }[] = JSON.parse(readFileSync(new URL('../../mobile/test/data/server_names.json', import.meta.url), 'utf8'));
	expect(table.length).toBeGreaterThan(10);
	for (const c of table) expect(serverName(c.in), c.in).toBe(c.out);
	for (const c of table) expect(serverName(c.out)).toBe(c.out);
});

test('a file whose name ends with a dot is uploaded, not refused (K1703)', async ({ page }) => {
	await signIn(page);
	await page.goto('/');
	await page.locator('input[type=file][multiple]:not([accept])').first().setInputFiles([{ name: 'DOC-20250916-WA0008.', mimeType: 'application/octet-stream', buffer: Buffer.from('doc') }]);
	await expect(page.getByRole('row').filter({ hasText: 'DOC-20250916-WA0008．' })).toBeVisible();
	await expect(page.getByText('cannot end with a space or a dot')).toHaveCount(0);
});

// A folder left out of Photos from its own menu, and its list in Settings (K1704): All, Photos, Videos, the
// map and On this day leave it out; the file stays where it is.
test('a folder is left out of Photos from its menu, and back from Settings (K1704)', async ({ page }) => {
	const root = await signIn(page);
	const folder = await (await page.request.post(`/api/v1/nodes/${root}/children`, { data: { name: 'Stickers K1704', kind: 'dir', exist_ok: true } })).json();
	await page.goto(`/folder/${folder.id}`);
	await page.locator('input[type=file]').first().setInputFiles({ name: 'sticker-k1704.png', mimeType: 'image/png', buffer: Buffer.from('not much of a png') });
	await expect(page.getByRole('row').filter({ hasText: 'sticker-k1704.png' })).toBeVisible();
	const photos = async () => ((await (await page.request.get('/api/v1/files?type=images&limit=500')).json()).items as { name: string }[]).map((n) => n.name);
	expect(await photos()).toContain('sticker-k1704.png');

	await page.goto('/');
	const row = page.getByRole('row').filter({ hasText: 'Stickers K1704' });
	await row.getByRole('button', { name: /More actions/ }).tap();
	await page.getByRole('menu').getByRole('menuitem', { name: 'Leave out of Photos' }).tap();
	await expect(page.getByText('“Stickers K1704” is left out of Photos')).toBeVisible();
	await expect.poll(photos).not.toContain('sticker-k1704.png');
	await row.getByRole('button', { name: /More actions/ }).tap();
	await expect(page.getByRole('menu').getByRole('menuitem', { name: 'Show in Photos' })).toBeVisible(); // the other way now
	await page.keyboard.press('Escape');

	// The same one list from the Photos page's All, and from Settings, where it goes back.
	await page.goto('/type/media');
	await page.getByRole('button', { name: 'Choose folders' }).click();
	await expect(page.getByRole('dialog', { name: 'Choose folders' }).getByText('Stickers K1704')).toBeVisible();
	await page.goto('/settings#photos');
	await page.getByRole('button', { name: /Folders on Photos/ }).click();
	const list = page.getByRole('dialog', { name: 'Choose folders' });
	await list.getByRole('button', { name: 'Remove Stickers K1704' }).click();
	await expect(list.getByText('Stickers K1704')).toHaveCount(0); // with disks, the cards say no "Nothing excluded"
	await expect.poll(photos).toContain('sticker-k1704.png');
});

// From Photos, where a photo lies; and the Map has the Photos page's list of folders left out (K1707, K1708).
test('a photo opened from Photos shows where it lies, and the Map chooses the folders left out (K1707, K1708)', async ({ page }) => {
	const root = await signIn(page);
	const folder = await (await page.request.post(`/api/v1/nodes/${root}/children`, { data: { name: 'Camera K1707', kind: 'dir', exist_ok: true } })).json();
	await page.goto(`/folder/${folder.id}`);
	await page.locator('input[type=file]').first().setInputFiles({ name: 'reveal-k1707.png', mimeType: 'image/png', buffer: Buffer.from('a png in name') });
	await expect(page.getByRole('row').filter({ hasText: 'reveal-k1707.png' })).toBeVisible();
	const items = (await (await page.request.get('/api/v1/files?type=images&limit=500')).json()).items as { id: string; name: string }[];
	const photo = items.find((n) => n.name === 'reveal-k1707.png')!;

	await page.goto('/type/images');
	await page.locator(`[data-node="${photo.id}"]`).click();
	await page.getByRole('button', { name: 'Show in folder' }).click();
	await expect(page).toHaveURL(new RegExp(`/folder/${folder.id}\\?show=${photo.id}`));
	await expect(page.getByRole('row').filter({ hasText: 'reveal-k1707.png' })).toBeVisible();

	await page.goto('/map');
	await page.getByRole('button', { name: 'Choose folders' }).click();
	const list = page.getByRole('dialog', { name: 'Choose folders' });
	await expect(list.getByText('Their photos and videos stay off Photos, the map and On this day.', { exact: false })).toBeVisible();
});

test('two fingers make the photos larger or smaller, remembered, and the page is not zoomed', async ({ page }) => {
	const root = await signIn(page);
	const now = Date.now();
	const photos = Array.from({ length: 60 }, (_, i) => ({ id: `q${i}`, parent_id: root, name: `q${i}.jpg`, kind: 'file', size: 1, mime: 'image/jpeg', rev: 1, mtime: now - i * 3600_000, taken_at: now - i * 3600_000, created_at: now }));
	await page.route('**/api/v1/files?*', (route) => route.fulfill({ json: { items: photos, more: false } }));
	await page.route('**/api/v1/nodes/q*/thumbnail*', (route) => route.fulfill({ status: 404, body: '' }));
	await page.goto('/type/images');
	const tile = () => page.locator('[data-photo-grid] [data-node]').first();
	await expect(tile()).toBeVisible();
	const usual = (await tile().boundingBox())!.width;
	const cdp = await page.context().newCDPSession(page);
	const pinch = async (from: number, to: number) => {
		const grid = (await page.locator('[data-photo-grid]').first().boundingBox())!;
		const x = grid.x + grid.width / 2, y = Math.min(grid.y + 200, 600);
		await cdp.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [{ x: x - from, y, id: 1 }, { x: x + from, y, id: 2 }] });
		for (let i = 1; i <= 6; i++) {
			const d = from + ((to - from) * i) / 6;
			await cdp.send('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: [{ x: x - d, y, id: 1 }, { x: x + d, y, id: 2 }] });
		}
		await cdp.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
	};
	await pinch(40, 70); // apart: a step larger
	await expect.poll(async () => (await tile().boundingBox())!.width).toBeGreaterThan(usual * 1.2);
	expect(await page.evaluate(() => window.visualViewport?.scale ?? 1)).toBe(1);
	await page.reload();
	await expect(tile()).toBeVisible();
	expect((await tile().boundingBox())!.width).toBeGreaterThan(usual * 1.2); // opens as it was left
	await pinch(70, 40); // together: back
	await pinch(70, 40); // and smaller
	await expect.poll(async () => (await tile().boundingBox())!.width).toBeLessThan(usual * 0.85);
	await pinch(40, 70); // as it was, for the tests after this one
	await expect.poll(async () => Math.round((await tile().boundingBox())!.width)).toBe(Math.round(usual));
});
