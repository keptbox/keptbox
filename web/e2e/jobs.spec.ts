import { expect, test } from '@playwright/test';

const account = { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' };

test('an upload that cannot go on says what it waits for, and goes on by itself', async ({ page, context }) => {
	await page.request.post('/api/v1/setup', { data: account }); // refused once set up
	await page.request.post('/api/v1/auth/login', { data: { login: account.username, password: account.password } });
	const root = (await (await page.request.get('/api/v1/me')).json()).root_id;
	const folder = (await (await page.request.post(`/api/v1/nodes/${root}/children`, { data: { name: `Waits ${Date.now()}`, kind: 'dir' } })).json()).id;
	await page.goto(`/folder/${folder}`);
	const tray = page.getByRole('region', { name: 'Uploads' });
	const send = (name: string) => page.locator('input[type=file]:not([webkitdirectory])').first().setInputFiles({ name, mimeType: 'text/plain', buffer: Buffer.from('hello') });

	// The network goes: said at once, and with it back the file goes at once, not at the next try.
	await expect(page.getByRole('main')).toBeVisible();
	await context.setOffline(true);
	await send('away.txt');
	await expect(tray.getByText('Waiting for the network')).toBeVisible();
	await context.setOffline(false);
	await expect(tray.getByText('Waiting for the network')).toHaveCount(0);
	await expect(tray.getByText('1 upload complete')).toBeVisible();

	// The server is there and cannot take it now.
	let refuse = true;
	await page.route('**/api/v1/uploads', (route) => (refuse && route.request().method() === 'POST' ? route.fulfill({ status: 503, body: '' }) : route.fallback()));
	await send('busy.txt');
	await expect(tray.getByText('Waiting for the server')).toBeVisible();
	refuse = false;
	await expect(tray.getByText('2 uploads complete')).toBeVisible({ timeout: 10_000 });
	expect((await (await page.request.get(`/api/v1/nodes/${folder}/children`)).json()).items.map((n: { name: string }) => n.name).sort()).toEqual(['away.txt', 'busy.txt']);
	const n = await (await page.request.get(`/api/v1/nodes/${folder}`)).json();
	await page.request.delete(`/api/v1/nodes/${folder}`, { headers: { 'If-Match': `"${n.rev}"` } });
});
