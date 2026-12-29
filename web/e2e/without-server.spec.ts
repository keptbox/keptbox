import { bothHalves, expect, goOnWith, test, type Page, type SignedIn } from './test.ts';
import { signedIn } from './helpers.ts';

/* Every page and window that shows a list, opened while the server does not answer, or something else answers in its place: a proxy with a
   sign-in page of its own, a server that breaks. None waits for ever, none says that there is nothing, which only an answer can tell, and
   none keeps a choice over what it could not read. */

const account = { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' };
const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64');
const tag = Date.now().toString(36), kept = `Kept here ${tag}`, notes = `notes-${tag}.txt`; // a test that fails begins this file anew, on the same server
let was: SignedIn;
let root = '', folder = '', album = '', songs = '';

async function upload(page: Page, name: string, body: Buffer) {
	const b64 = (s: string) => Buffer.from(s).toString('base64');
	const made = await page.request.post('/api/v1/uploads', { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Length': String(body.length), 'Upload-Metadata': `filename ${b64(name)},parent_id ${b64(root)}` } });
	expect(made.status(), await made.text()).toBe(201);
	const sent = await page.request.patch(made.headers()['location'], { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Offset': '0', 'Content-Type': 'application/offset+octet-stream' }, data: body });
	expect(sent.ok()).toBe(true);
}
const post = async (page: Page, path: string, data: unknown) => {
	const r = await page.request.post(`/api/v1${path}`, { data });
	expect(r.ok(), await r.text()).toBe(true);
	return r.status() === 204 ? null : r.json();
};
const row = (page: Page, name: string) => page.getByRole('row').filter({ hasText: name });

test.beforeAll(async ({ browser }) => {
	const page = await browser.newPage();
	await page.request.post('/api/v1/setup', { data: account }); // refused once set up
	await signedIn(page.request, account);
	root = (await (await page.request.get('/api/v1/me')).json()).root_id;
	folder = (await post(page, `/nodes/${root}/children`, { name: kept, kind: 'dir' })).id;
	album = (await post(page, '/albums', { name: 'Summer' })).id;
	songs = (await post(page, '/albums', { name: 'Evening', kind: 'music' })).id;
	await upload(page, `dot-${tag}.png`, png);
	await upload(page, notes, Buffer.from('what the file says'));
	was = await bothHalves(page.context());
	await page.close();
});
test.beforeEach(async ({ page }) => {
	await goOnWith(page.context(), was);
	page.setDefaultTimeout(10_000);
});

type Way = 'no line' | 'a sign-in page as a 200' | 'an error of the server';
const ways: Way[] = ['no line', 'a sign-in page as a 200', 'an error of the server'];
const said = (way: Way) => (way === 'an error of the server' ? 'Something went wrong' : 'Cannot reach the server. Check your connection.');
/** What the server is asked fails in this way, but for who is signed in and, when given, what does not match [only]. */
const fails = (page: Page, way: Way, only = /./) =>
	page.route('**/api/v1/**', async (route) => {
		const path = new URL(route.request().url()).pathname;
		if (/\/api\/v1\/(me|events|server\/info|auth\/.*)$/.test(path) || !only.test(path)) return route.fallback();
		if (way === 'no line') return route.abort();
		if (way === 'an error of the server') return route.fulfill({ status: 500, json: { error: { code: 'internal', message: 'Something went wrong' } } });
		return route.fulfill({ status: 200, contentType: 'text/html', body: '<html><body>Sign in to go on</body></html>' });
	});
const back = (page: Page) => page.unrouteAll({ behavior: 'ignoreErrors' });

const pages = () => ['/', `/folder/${folder}`, '/type/media', '/type/documents', '/type/audio', '/type/audio?part=albums', `/type/audio?part=albums&own=${songs}`, '/albums', `/albums/${album}`, `/albums/${album}/add`, '/albums/people', '/albums/people/someone', '/favorites', '/recent', '/trash', '/shared', '/links', '/clean', '/clean?kind=blurred', '/storage', '/map', '/search?q=dot', '/admin', '/admin#people', '/admin#server'];
const claims = /nothing|empty|no \w+( \w+)* yet|^no |not found|unexpected token|json/i;

for (const way of ways) {
	test(`a page says why it has no list, and that alone: ${way}`, async ({ page }) => {
		test.setTimeout(150_000);
		const wrong: string[] = [];
		page.on('pageerror', (e) => wrong.push(e.message));
		await fails(page, way);
		for (const at of pages()) {
			await page.goto(at);
			const why = page.locator('main [data-unloaded]');
			await expect.soft(why, at).toHaveCount(1, { timeout: 3000 });
			if ((await why.count()) !== 1) {
				console.log(`@@ ${way} ${at}: ${(await page.locator('main').innerText()).replace(/\s+/g, ' ').slice(0, 160)}`);
				continue;
			}
			await expect.soft(why, at).toContainText(said(way));
			await expect.soft(why.getByRole('button', { name: 'Try again' }), at).toBeVisible();
			await page.waitForTimeout(150);
			const text = await page.locator('main').innerText();
			expect.soft(text.split('\n').filter((l) => claims.test(l.trim())), at).toEqual([]);
			await expect.soft(page.locator('main [data-loading]'), at).toHaveCount(0);
			await expect.soft(page.locator('[data-kind="error"]'), `${at}: said once, in its place`).toHaveCount(0);
		}
		expect(wrong).toEqual([]);
	});
}

test('the list comes once the server answers: asked for, when the line is back, or by itself', async ({ page }) => {
	test.setTimeout(120_000);
	const why = page.locator('main [data-unloaded]');
	for (const [i, at] of pages().entries()) {
		await fails(page, ways[i % 3]);
		await page.goto('about:blank'); // from one part of a page to another nothing is asked again
		await page.goto(at);
		await expect(why, at).toBeVisible();
		await back(page);
		if (i % 2) await why.getByRole('button', { name: 'Try again' }).click();
		else await page.evaluate(() => dispatchEvent(new Event('online')));
		await expect(why, at).toHaveCount(0);
		await expect(page.locator('main [data-loading]'), at).toHaveCount(0);
	}
	await page.clock.install();
	await fails(page, 'no line');
	await page.goto('/');
	await expect(why).toBeVisible();
	await page.clock.runFor(25_000);
	await expect(why, 'still away').toBeVisible();
	await back(page);
	await page.clock.runFor(16_000);
	await expect(row(page, kept)).toBeVisible();
	await expect(why).toHaveCount(0);
});

test('a list that is there stays when the next look at it fails', async ({ page }) => {
	await page.goto('/');
	await expect(row(page, kept)).toBeVisible();
	await fails(page, 'a sign-in page as a 200');
	await page.getByRole('link', { name: 'Favorites' }).first().click();
	await expect(page.locator('main [data-unloaded]')).toContainText(said('no line'));
	await back(page);
	await page.getByRole('link', { name: 'My files' }).first().click();
	await expect(row(page, kept)).toBeVisible();
	await fails(page, 'an error of the server', /children$/);
	await post(page, `/nodes/${root}/children`, { name: `Later ${tag}`, kind: 'dir' }); // another device: the page looks again
	await expect(page.locator('[data-kind="error"]')).toContainText('Something went wrong');
	await expect(row(page, kept)).toBeVisible();
});

test('a sign-in page is never shown, or kept, as the text of a file', async ({ page }) => {
	await fails(page, 'a sign-in page as a 200', /\/text$/);
	await page.goto('/');
	await row(page, notes).getByText(notes).dblclick();
	const viewer = page.getByRole('dialog').last();
	await expect(viewer).toContainText(said('no line'));
	await expect(viewer).not.toContainText('Sign in to go on');
});

test('the folders left out are not written over by a list that never came', async ({ page }) => {
	const put = await page.request.put('/api/v1/me/excluded/media', { data: { folders: [folder] } });
	expect(put.ok(), await put.text()).toBe(true);
	const window = page.getByRole('dialog', { name: 'Choose folders' });
	for (const [way, only] of [['no line', /me\/excluded/], ['an error of the server', /me\/included/]] as const) {
		await fails(page, way, only);
		await page.goto('/type/media');
		await page.getByRole('button', { name: 'Choose folders' }).click();
		await expect(window.locator('[data-unloaded]')).toContainText(said(way));
		await expect(window.getByRole('button', { name: /^Add / })).toHaveCount(0);
		await back(page);
		await window.getByRole('button', { name: 'Try again' }).click();
		await expect(window.getByRole('link', { name: kept })).toBeVisible();
	}
	await page.request.put('/api/v1/me/excluded/media', { data: { folders: [] } });
});

test('who can open a file, and its earlier versions, are not guessed', async ({ page }) => {
	await post(page, `/nodes/${folder}/links`, { allow_download: true });
	await fails(page, 'no line', /\/(links|versions)$/);
	await page.goto('/');
	await row(page, kept).getByRole('button', { name: /More actions/ }).click();
	await page.getByRole('menuitem', { name: /Share/ }).first().click();
	const share = page.getByRole('dialog', { name: /Share/ });
	await expect(share.locator('[data-unloaded]')).toContainText(said('no line'));
	await expect(share).not.toContainText('Only you can see');
	await back(page);
	await share.getByRole('button', { name: 'Try again' }).click();
	await expect(share.getByRole('button', { name: /Copy/ }).first()).toBeVisible();
	await page.keyboard.press('Escape');
	await fails(page, 'no line', /\/(links|versions)$/);
	await row(page, notes).getByRole('button', { name: /More actions/ }).click();
	await page.getByRole('menuitem', { name: /Version history/ }).click();
	const versions = page.getByRole('dialog', { name: /Version history/ });
	await expect(versions.locator('[data-unloaded]')).toContainText(said('no line'));
	await expect(versions).not.toContainText('No earlier versions yet');
	await back(page);
	await versions.getByRole('button', { name: 'Try again' }).click();
	await expect(versions).toContainText('No earlier versions yet');
});

test('the look of the server is not emptied by a page that could not read it', async ({ page }) => {
	const css = ':root{--kc-made-up:1}';
	expect((await page.request.put('/api/v1/admin/custom-css', { data: { css } })).ok()).toBe(true);
	await fails(page, 'no line', /custom-css$/);
	await page.goto('/admin#server');
	const field = page.getByRole('textbox', { name: 'Custom CSS' });
	await expect(page.getByRole('region', { name: 'Updates' })).toBeVisible();
	await expect(field).toHaveCount(0);
	await expect(page.getByRole('region', { name: 'Appearance' }).locator('[data-unloaded]')).toBeVisible();
	await back(page);
	await page.getByRole('region', { name: 'Appearance' }).getByRole('button', { name: 'Try again' }).click();
	await expect(field).toHaveValue(css);
	await page.request.put('/api/v1/admin/custom-css', { data: { css: '' } });
	await fails(page, 'no line', /admin\/storage$/);
	await page.goto('/admin#storage');
	await expect(page.locator('main [data-unloaded]')).toContainText(said('no line'));
	await expect(page.locator('main')).not.toContainText('No disks attached.');
});

test('the songs to choose from, and the albums, are waited for, not said to be none', async ({ page }) => {
	await fails(page, 'no line', /\/nodes$|\/files|\/browse|\/albums$/);
	await page.goto(`/type/audio?part=albums&own=${songs}`);
	await page.getByRole('button', { name: /Add songs/ }).first().click();
	const adding = page.getByRole('dialog', { name: 'Add songs' });
	await expect(adding).toBeVisible();
	await expect(adding).not.toContainText('Nothing found');
});

test('a box that was ticked goes back when the server could not keep it', async ({ page }) => {
	const friend = `deniz${tag}`;
	await post(page, '/admin/users', { username: friend, email: `${friend}@example.com`, password: account.password });
	await post(page, `/nodes/${folder}/members`, { username: friend, can_add: true, can_change: true, can_delete: true });
	await post(page, `/albums/${album}/members`, { username: friend, can_add: true });
	const writes = (path: RegExp) =>
		page.route('**/api/v1/**', (route) => (route.request().method() !== 'GET' && path.test(route.request().url()) ? route.fulfill({ status: 500, json: { error: { code: 'internal', message: 'Something went wrong' } } }) : route.fallback()));
	const toast = page.locator('[data-kind="error"]');
	await writes(/members|excluded|in-photos|updates/);

	await page.goto('/');
	await row(page, kept).getByRole('button', { name: /More actions/ }).click();
	await page.getByRole('menuitem', { name: /Share/ }).first().click();
	const may = page.getByRole('group', { name: `What ${friend} can do` }).getByRole('checkbox', { name: 'Can delete' });
	await expect(may).toBeChecked();
	await may.click();
	await expect(toast).toContainText('Something went wrong');
	await expect(may, 'they still can').toBeChecked();

	await page.goto(`/albums/${album}`);
	await page.getByRole('button', { name: 'Share album' }).click();
	const adds = page.getByRole('checkbox', { name: `${friend} can add to it` });
	await adds.click();
	await page.getByRole('dialog', { name: /Only looking/ }).getByRole('button', { name: 'Cancel' }).click();
	await expect(adds, 'changed one\'s mind').toBeChecked();
	await adds.click();
	await page.getByRole('dialog', { name: /Only looking/ }).getByRole('button', { name: 'Only looking' }).click();
	await expect(toast).toContainText('Something went wrong');
	await expect(adds).toBeChecked();

	await page.goto('/admin#server');
	const tell = page.getByRole('region', { name: 'Updates' }).getByRole('checkbox');
	await expect(tell).toBeVisible();
	if (await tell.isEnabled()) {
		const was = await tell.isChecked();
		await tell.click();
		await expect(toast).toContainText('Something went wrong');
		expect(await tell.isChecked()).toBe(was);
	}
});

test('a right that could not be kept does not take back the one pressed after it', async ({ page }) => {
	const friend = `rights${tag}`;
	await post(page, '/admin/users', { username: friend, email: `${friend}@example.com`, password: account.password });
	const dir = (await post(page, `/nodes/${root}/children`, { name: `Rights ${tag}`, kind: 'dir' })).id;
	await post(page, `/nodes/${dir}/members`, { username: friend, can_add: false, can_change: false, can_delete: false });
	await page.goto('/');
	await row(page, `Rights ${tag}`).getByRole('button', { name: /More actions/ }).click();
	await page.getByRole('menuitem', { name: /Share/ }).first().click();
	const may = page.getByRole('group', { name: `What ${friend} can do` });
	const add = may.getByRole('checkbox', { name: 'Can add' }), del = may.getByRole('checkbox', { name: 'Can delete' });
	await expect(add).not.toBeChecked();
	let fail!: () => void, asked = 0, reads = 0;
	const held = new Promise<void>((go) => (fail = go));
	await page.route(`**/api/v1/nodes/${dir}/members`, async (route) => {
		if (route.request().method() === 'GET') return reads++, route.abort();
		if (asked++) return route.continue();
		await held;
		return route.fulfill({ status: 500, json: { error: { code: 'internal', message: 'Something went wrong' } } });
	});
	await add.click();
	await expect.poll(() => asked).toBe(1);
	await del.click();
	await expect.poll(() => reads).toBeGreaterThan(0);
	fail();
	await expect(page.locator('[data-kind="error"]')).toContainText('Something went wrong');
	const has = (await (await page.request.get(`/api/v1/nodes/${dir}/members`)).json()).items.find((m: { username: string }) => m.username === friend);
	expect([has.can_add, has.can_delete]).toEqual([true, true]);
	await expect(add).toBeChecked();
	await expect(del).toBeChecked();
});

test('songs to add that do not come are said to, and come when asked again', async ({ page }) => {
	await page.route('**/api/v1/files?**', (route) => route.abort());
	await page.goto(`/type/audio?part=albums&own=${songs}`);
	await page.getByRole('button', { name: 'Add songs' }).click();
	const adding = page.getByRole('dialog', { name: 'Add songs' });
	await expect(adding.getByRole('button', { name: 'Try again' })).toBeVisible();
	await back(page);
	await adding.getByRole('button', { name: 'Try again' }).click();
	await expect(adding.getByText('Nothing found').or(adding.getByRole('checkbox').first())).toBeVisible(); // other tests may have sent songs
	await expect(adding.locator('[data-unloaded]')).toHaveCount(0);
});

test('photos are not chosen for an album that is gone', async ({ page }) => {
	const gone = (await post(page, '/albums', { name: 'Gone' })).id;
	expect((await page.request.delete(`/api/v1/albums/${gone}`)).ok()).toBe(true);
	await page.goto(`/albums/${gone}/add`);
	await expect(page).toHaveURL(/\/albums$/);
	await expect(page.locator('[data-kind="error"]')).toBeVisible();
});

test('hidden people that do not come are not taken for those that are shown', async ({ page }) => {
	const person = { id: 'someone', name: 'Eda', hidden: false, faces: 1, photos: 1, cover_face_id: 'face' };
	await page.route('**/api/v1/people**', (route) => (new URL(route.request().url()).searchParams.has('hidden') ? route.abort() : route.fulfill({ json: { available: true, scanned: 1, total: 1, items: [person] } })));
	await page.goto('/albums/people');
	await expect(page.locator('[data-person-tile="someone"]')).toBeVisible();
	const all = page.getByRole('button', { name: 'Show hidden people' });
	await all.click();
	await expect(page.locator('[data-unloaded]')).toBeVisible();
	await all.click();
	await expect(page.locator('[data-person-tile="someone"]')).toBeVisible();
});

test('the places of the backup show when they come, whatever became of the folders', async ({ page }) => {
	let asked = 0;
	const place = { name: 'Second disk', kind: 'folder', free_bytes: null, total_bytes: null, backup: { plain: true, folders: [], last_run_at: null, last_ok_at: null, last_error: null, files: null, sent: null, skipped: 0 } };
	await page.route('**/api/v1/me/backup', (route) => (asked++ ? route.fulfill({ json: { hour: 3, next: 0, places: [place] } }) : route.abort()));
	await page.route('**/api/v1/nodes/*/children', (route) => route.abort());
	await page.goto('/settings#files');
	const backup = page.getByRole('dialog', { name: 'Backup' });
	await backup.getByRole('button', { name: 'Try again' }).click();
	await expect(backup.getByRole('heading', { name: 'Second disk' })).toBeVisible();
	await expect(backup.locator('[data-unloaded]')).toHaveCount(0);
});
