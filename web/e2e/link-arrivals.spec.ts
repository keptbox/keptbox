import { expect, test, type Page } from '@playwright/test';

const account = { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' };
const b64 = (s: string) => Buffer.from(s).toString('base64');

test.describe.configure({ mode: 'serial' });
let page: Page, box = '', token = '';
test.beforeAll(async ({ browser }) => {
	page = await browser.newPage();
	await page.request.post('/api/v1/setup', { data: account }); // refused once set up
	expect((await page.request.post('/api/v1/auth/login', { data: { login: account.username, password: account.password } })).ok()).toBe(true);
	const root = (await (await page.request.get('/api/v1/me')).json()).root_id;
	box = (await (await page.request.post(`/api/v1/nodes/${root}/children`, { data: { name: `Wedding ${Date.now()}`, kind: 'dir' } })).json()).id;
	const link = await page.request.post(`/api/v1/nodes/${box}/links`, { data: { allow_upload: true } });
	expect(link.status()).toBe(201);
	token = (await link.json()).token;
});
test.afterAll(() => page.close());

test('what a visitor sends through a link is said once, with the way to it', async ({ browser }) => {
	const visitor = await browser.newContext();
	const send = async (name: string) => {
		const h = { 'Tus-Resumable': '1.0.0' };
		const made = await visitor.request.post(`/api/v1/public/${token}/uploads`, { headers: { ...h, 'Upload-Length': '5', 'Upload-Metadata': `filename ${b64(name)}` } });
		expect(made.status()).toBe(201);
		expect((await visitor.request.patch(made.headers().location, { headers: { ...h, 'Upload-Offset': '0', 'Content-Type': 'application/offset+octet-stream' }, data: 'hello' })).status()).toBe(204);
	};
	const strip = page.locator('[data-arrivals]');
	// What the tests before this one sent through a link is put away first.
	const before = (await (await page.request.get('/api/v1/me/arrivals')).json()).arrivals;
	if (before) expect((await page.request.post('/api/v1/me/arrivals/seen', { data: { to: before.to } })).ok()).toBeTruthy();
	await page.goto('/trash');
	await expect(page.getByRole('navigation', { name: 'Main' }).or(page.locator('nav').first()).first()).toBeVisible();
	await expect(strip).toHaveCount(0);

	// While the page is open, by itself.
	await send('one.txt');
	await expect(strip).toContainText('1 file came through your link: Wedding', { timeout: 15_000 });
	await send('two.txt');
	await page.reload();
	await expect(strip).toContainText('2 files came through your link: Wedding');
	if (process.env.SHOT) await page.screenshot({ path: process.env.SHOT });

	await strip.getByRole('button', { name: 'Open' }).click();
	await expect(page).toHaveURL(new RegExp(`/folder/${box}$`));
	await expect(page.getByRole('row').getByText('two.txt')).toBeVisible();
	await expect(strip).toHaveCount(0);
	await page.reload();
	await expect(page.getByRole('row').getByText('two.txt')).toBeVisible();
	await expect(strip).toHaveCount(0);

	await send('three.txt');
	await page.reload();
	await expect(strip).toContainText('1 file came');
	await strip.getByRole('button', { name: 'Hide' }).click();
	await expect(strip).toHaveCount(0);
	await expect.poll(async () => (await (await page.request.get('/api/v1/me/arrivals')).json()).arrivals).toBeNull();
	await visitor.close();
});

test('the project is a click away at the foot of the menu, and does not hear where from', async () => {
	for (const [name, href] of [['GitHub', 'https://github.com/keptbox/keptbox'], ['Documentation', 'https://keptbox.github.io/keptbox/'], ['Support KeptBox', 'https://keptbox.github.io/keptbox/about/support']]) {
		const link = page.getByRole('link', { name, exact: true });
		await expect(link).toBeVisible();
		await expect(link).toHaveAttribute('href', href);
		await expect(link).toHaveAttribute('rel', /noreferrer/);
	}
});
