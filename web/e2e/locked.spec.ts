import { expect, test, type Page } from './test.ts';
import { signedIn } from './helpers.ts';

// The locked folder (ADR 0064): in from Photos, seen nowhere else, open for the password only, closed on leaving.
test.describe.configure({ mode: 'serial' });

const account = { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' };
const pixel = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64');
let page: Page, folder = '';

const b64 = (s: string) => Buffer.from(s).toString('base64');
async function upload(name: string) {
	const made = await page.request.post('/api/v1/uploads', { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Length': String(pixel.length), 'Upload-Metadata': `filename ${b64(name)},parent_id ${b64(folder)}` } });
	const done = await page.request.patch(made.headers()['location'], { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Offset': '0', 'Content-Type': 'application/offset+octet-stream' }, data: pixel });
	return done.headers()['kept-node-id'];
}
const tile = (name: string) => page.locator('main').getByRole('button', { name, exact: true });
const unlock = async (password: string) => {
	await page.getByLabel('Account password', { exact: true }).fill(password);
	await page.getByRole('main').getByRole('button', { name: 'Open', exact: true }).click();
};

test.beforeAll(async ({ browser }) => {
	page = await browser.newPage();
	await page.request.post('/api/v1/setup', { data: account }); // refused once set up
	await signedIn(page.request, account);
	const root = (await (await page.request.get('/api/v1/me')).json()).root_id;
	folder = (await (await page.request.post(`/api/v1/nodes/${root}/children`, { data: { name: `Private ${Date.now()}`, kind: 'dir' } })).json()).id;
	for (const name of ['hush-1.png', 'hush-2.png', 'open.png']) await upload(name);
});
test.afterAll(() => page.close());

test('photos go in from Photos, after a question, and are not there any more', async () => {
	await page.goto('/type/media');
	for (const name of ['hush-1.png', 'hush-2.png']) {
		await tile(name).click({ button: 'right' });
		await page.getByRole('menuitem', { name: 'Move to locked folder' }).click();
		await page.getByRole('dialog').getByRole('button', { name: 'Move', exact: true }).click();
		await expect(tile(name)).toHaveCount(0);
	}
	await expect(tile('open.png')).toBeVisible();
	await page.goto(`/folder/${folder}`);
	await expect(page.getByText('open.png')).toBeVisible();
	await expect(page.getByText('hush-1.png')).toHaveCount(0);
	await page.goto('/recent');
	await expect(page.getByText('open.png').first()).toBeVisible();
	await expect(page.getByText('hush-1.png')).toHaveCount(0);
});

test('it opens for the password only, and shows them as Photos does', async () => {
	await page.goto('/');
	await page.getByRole('link', { name: 'Locked folder' }).click();
	await unlock('not the password');
	await expect(page.getByRole('alert')).toBeVisible();
	await expect(tile('hush-1.png')).toHaveCount(0);
	await unlock(account.password);
	await expect(tile('hush-1.png')).toBeVisible();
	await expect(tile('hush-2.png')).toBeVisible();
	await tile('hush-1.png').click();
	const viewer = page.getByRole('dialog', { name: 'hush-1.png', includeHidden: true });
	await expect(viewer.getByRole('img', { name: 'hush-1.png' })).toBeVisible();
	await expect(viewer.getByRole('button', { name: 'Move to trash' })).toHaveCount(0); // that would show it
	// The bar and the date stay while one looks; a click takes them away (the owner, 2026-12-22).
	await page.clock.install();
	await page.clock.runFor(20_000);
	await expect(viewer.locator('header')).not.toHaveClass(/opacity-0/);
	await viewer.getByRole('img', { name: 'hush-1.png' }).click();
	await expect(viewer.locator('header')).toHaveClass(/opacity-0/);
	await page.clock.resume();
	await page.keyboard.press('Escape');
});

test('leaving the page closes it, on the server too', async () => {
	expect((await page.request.get('/api/v1/locked/items')).status()).toBe(200);
	await page.getByRole('link', { name: 'Favorites' }).click();
	await expect.poll(async () => (await page.request.get('/api/v1/locked/items')).status()).toBe(403);
	await page.goBack();
	await expect(page.getByLabel('Account password', { exact: true })).toBeVisible();
	await expect(tile('hush-1.png')).toHaveCount(0);
	// Reloaded while open, it asks again as well.
	await unlock(account.password);
	await expect(tile('hush-1.png')).toBeVisible();
	await page.reload();
	await expect(page.getByLabel('Account password', { exact: true })).toBeVisible();
	await expect.poll(async () => (await page.request.get('/api/v1/locked/items')).status()).toBe(403);
});

test('closed by the server meanwhile, the page asks for the password and shows nothing', async () => {
	// Before it hears of it: a change that is said has the page read its list again, and ask by itself.
	await page.route('**/api/v1/events', (route) => route.abort());
	await page.reload();
	await unlock(account.password);
	await expect(tile('hush-1.png')).toBeVisible();
	await page.request.post('/api/v1/locked/close');
	await tile('hush-1.png').click({ button: 'right' });
	await page.getByRole('menuitem', { name: 'Take out of the locked folder' }).click();
	await expect(page.getByLabel('Account password', { exact: true })).toBeVisible();
	await expect(tile('hush-1.png')).toHaveCount(0);
	await page.unroute('**/api/v1/events');
	await page.reload();
});

test('one is taken out into its folder, one is deleted for good from the viewer', async () => {
	await unlock(account.password);
	await tile('hush-1.png').click({ button: 'right' });
	await page.getByRole('menuitem', { name: 'Take out of the locked folder' }).click();
	await expect(tile('hush-1.png')).toHaveCount(0);
	await tile('hush-2.png').click();
	await page.getByRole('button', { name: 'Delete forever' }).click();
	await page.getByRole('dialog', { name: 'Delete forever?' }).getByRole('button', { name: 'Delete forever' }).click();
	await expect(page.getByText('Nothing in the locked folder')).toBeVisible();
	await page.goto(`/folder/${folder}`);
	await expect(page.getByText('hush-1.png')).toBeVisible();
	await page.goto('/trash');
	await expect(page.getByText('hush-2.png')).toHaveCount(0);
});

test('more go in from the page itself, which stays open meanwhile', async () => {
	await page.goto('/');
	await page.getByRole('link', { name: 'Locked folder' }).click();
	await unlock(account.password);
	await page.getByRole('button', { name: 'Add', exact: true }).click();
	await tile('open.png').click();
	await page.getByRole('button', { name: 'Add 1' }).click();
	await page.getByRole('dialog').getByRole('button', { name: 'Cancel' }).click(); // what was chosen still is
	await page.getByRole('button', { name: 'Add 1' }).click();
	await page.getByRole('dialog').getByRole('button', { name: 'Move', exact: true }).click();
	await expect(page.getByRole('button', { name: 'Add', exact: true })).toBeVisible();
	await expect(tile('open.png')).toBeVisible();
	await expect(page.locator('main').getByText('1 items')).toBeVisible();
	// Escape goes back with nothing taken.
	await page.getByRole('button', { name: 'Add', exact: true }).click();
	await expect(tile('hush-1.png')).toBeVisible();
	await page.keyboard.press('Escape');
	await expect(tile('hush-1.png')).toHaveCount(0);
	await tile('open.png').click({ button: 'right' });
	await page.getByRole('menuitem', { name: 'Take out of the locked folder' }).click();
	await expect(page.getByText('Nothing in the locked folder')).toBeVisible();
});

test('the storage page says how much is in there', async () => {
	const id = await upload('hush-3.png');
	await page.request.post('/api/v1/locked/items', { data: { ids: [id] } });
	await page.goto('/storage');
	await expect(page.locator('main').getByRole('link', { name: /Locked folder/ })).toBeVisible();
	await page.request.post('/api/v1/locked/open', { data: { password: account.password } });
	await page.request.post('/api/v1/locked/purge', { data: { ids: [id] } });
	await page.request.post('/api/v1/locked/close');
});
