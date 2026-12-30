import { expect, test } from './test.ts';
import { signedIn } from './helpers.ts';

const account = { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' };

test('an upload that cannot go on says what it waits for, and goes on by itself', async ({ page, context }) => {
	await page.request.post('/api/v1/setup', { data: account }); // refused once set up
	await signedIn(page.request, account);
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

test('an upload with no room any more stops on the way, and says why at once', async ({ page, browser }) => {
	test.setTimeout(60_000);
	await page.request.post('/api/v1/setup', { data: account }); // refused once set up
	await signedIn(page.request, account);
	const MB = 1024 * 1024, bob = { username: `room${Date.now()}`, password: 'another good password' };
	const made = await page.request.post('/api/v1/admin/users', { data: { ...bob, email: `${bob.username}@example.com`, quota_bytes: 100 * MB } });
	expect(made.status()).toBe(201);
	const id = (await made.json()).id;
	const theirs = await browser.newContext(); // with the project's address, as every context here
	const tab = await theirs.newPage();
	await signedIn(tab.request, bob);
	const root = (await (await tab.request.get('/api/v1/me')).json()).root_id;
	await tab.goto(`/folder/${root}`);
	const tray = tab.getByRole('region', { name: 'Uploads' });
	const send = (name: string) => tab.locator('input[type=file]:not([webkitdirectory])').first().setInputFiles({ name, mimeType: 'application/octet-stream', buffer: Buffer.alloc(12 * MB, 7) });

	// The first part is there. Meanwhile the administrator makes their space smaller than the file.
	let parts = 0;
	await tab.route('**/api/v1/uploads/*', async (route) => {
		if (route.request().method() === 'PATCH' && ++parts === 2) {
			expect((await page.request.patch(`/api/v1/admin/users/${id}`, { data: { quota_bytes: 5 * MB } })).status()).toBe(200);
			await new Promise((r) => setTimeout(r, 5500)); // the server asks every five seconds
		}
		await route.continue();
	});
	await send('film.bin');
	await expect(tray.getByText('There is not enough space left in your storage quota')).toBeVisible({ timeout: 20_000 });
	expect(parts).toBeLessThan(4);
	const me = await (await tab.request.get('/api/v1/me')).json();
	expect(me.used_bytes).toBe(0);
	expect((await (await tab.request.get(`/api/v1/nodes/${root}/children`)).json()).items).toEqual([]);

	// Nor does it keep trying where a disk has no room for them.
	await tab.unroute('**/api/v1/uploads/*');
	await tab.route('**/api/v1/uploads', (route) =>
		route.request().method() === 'POST' ? route.fulfill({ status: 507, json: { error: { code: 'disk_limit', message: 'no room on this disk for them' } } }) : route.fallback()
	);
	await send('other.bin');
	await expect(tray.getByText('no room on this disk for them')).toBeVisible({ timeout: 4000 });
	await theirs.close();
	await page.request.delete(`/api/v1/admin/users/${id}`, { data: { confirm: bob.username, own_password: account.password } });
});
