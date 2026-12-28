import { createServer } from 'node:http';
import { expect, test } from './test.ts';
import { signedIn } from './helpers.ts';

// Whatever else runs on the server's machine is sent KeptBox's cookie by the browser (ADR 0114).

const alice = { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' };
const session = '/api/v1/me';

test.beforeAll(async ({ request }) => {
	await request.post('/api/v1/setup', { data: alice }); // there already, unless this file runs alone
});

test("another program on the same machine cannot use the person's session", async ({ page, context, playwright, baseURL }) => {
	await signedIn(page.request, alice);
	let sent = '';
	const other = createServer((q, r) => {
		sent ||= q.headers.cookie ?? '';
		r.end('<h1>another program</h1>');
	});
	await new Promise<void>((r) => other.listen(18091, '127.0.0.1', r));
	try {
		await page.goto('/');
		await expect(page.getByRole('navigation').first()).toBeVisible();
		await expect.poll(() => page.evaluate(() => localStorage.getItem('kept-page-key') ?? '')).not.toBe('');
		const elsewhere = await context.newPage();
		await elsewhere.goto('http://127.0.0.1:18091/');
		expect(sent).toContain('kept_session='); // the browser does that, and nothing here can keep it from it
		expect(await elsewhere.evaluate(() => localStorage.getItem('kept-page-key'))).toBeNull();
		const thief = await playwright.request.newContext({ baseURL, extraHTTPHeaders: { Cookie: sent } });
		expect((await thief.get(session)).status()).toBe(401);
		expect((await thief.get('/api/v1/files')).status()).toBe(401);
		expect((await thief.post('/api/v1/auth/page-key', { headers: { 'X-KeptBox-Page': 'A'.repeat(43) } })).status()).toBe(409);
		await thief.dispose();
		// The person noticed nothing.
		await page.reload();
		await expect(page.getByRole('navigation').first()).toBeVisible();
		expect((await page.request.get(session)).status()).toBe(200);
	} finally {
		other.close();
	}
});

test('two tabs opened at the same moment both stay signed in', async ({ page, context }) => {
	await signedIn(page.request, alice);
	const second = await context.newPage();
	await Promise.all([page.goto('/settings'), second.goto('/settings')]);
	for (const p of [page, second]) await expect(p.getByRole('heading', { name: 'Settings', exact: true }).first()).toBeVisible();
	const key = () => page.evaluate(() => localStorage.getItem('kept-page-key'));
	await expect.poll(key).toBeTruthy();
	const before = await key();
	await Promise.all([page.reload(), second.reload()]);
	for (const p of [page, second]) await expect(p.getByRole('heading', { name: 'Settings', exact: true }).first()).toBeVisible();
	expect(await key()).toBe(before);
	// Who signs out here leaves no key behind that the next person's session would have.
	await page.getByRole('button', { name: /^Account/ }).click();
	await page.getByRole('menuitem', { name: 'Sign out' }).click();
	await expect(page).toHaveURL(/\/login/);
	expect(await key()).not.toBe(before);
});

test('a page closed or opened anew at any moment of the first visit stays signed in', async ({ browser, baseURL }) => {
	const context = await browser.newContext({ baseURL });
	const page = await context.newPage();
	await signedIn(page.request, alice);
	// The server hears of the key, and the page never hears the answer.
	let heard = 0;
	await page.route('**/api/v1/auth/page-key', async (route) => {
		if (heard++) return route.continue();
		await route.fetch();
		await page.goto('/settings').catch(() => {});
	});
	await page.goto('/').catch(() => {});
	await expect(page.getByRole('heading', { name: 'Settings', exact: true }).first()).toBeVisible();
	expect(heard).toBeGreaterThan(1);
	await context.close();
});

test("another program that puts its own session's cookie into the browser does not get the person's files", async ({ page, context, playwright, baseURL }) => {
	await signedIn(page.request, alice);
	await page.request.post('/api/v1/admin/users', { data: { username: 'mallory', email: 'mallory@example.com', password: 'a long enough password', is_admin: false, quota_bytes: null } });
	await page.goto('/');
	await expect(page.getByRole('button', { name: /^Account/ })).toBeVisible();
	const other = await playwright.request.newContext({ baseURL });
	expect((await other.post('/api/v1/auth/login', { data: { login: 'mallory', password: 'a long enough password' } })).status()).toBe(200);
	const theirs = (await other.storageState()).cookies.find((c) => c.name === 'kept_session')!;
	await context.addCookies([{ ...theirs, path: '/api/' }]); // the longer path goes first
	await page.goto('/');
	await expect(page).toHaveURL(/\/login/);
	await expect(page.getByText('mallory')).toHaveCount(0);
	await other.dispose();
});

test('a browser that lost the key asks to sign in again, and goes on from there', async ({ page }) => {
	await signedIn(page.request, alice);
	await page.goto('/settings');
	await expect.poll(() => page.evaluate(() => localStorage.getItem('kept-page-key') ?? '')).not.toBe('');
	await page.evaluate(() => localStorage.removeItem('kept-page-key'));
	await page.goto('/settings');
	await expect(page).toHaveURL(/\/login\?next=%2Fsettings/);
	await page.getByLabel(/Username or email/).fill(alice.username);
	await page.getByLabel('Password', { exact: true }).fill(alice.password);
	test.setTimeout(test.info().timeout + 70_000); // the server takes ten sign-ins a minute, and the tests before this one had theirs
	await expect(async () => {
		await page.getByRole('button', { name: 'Sign in', exact: true }).click();
		await expect(page).toHaveURL(/\/settings$/, { timeout: 4000 });
	}).toPass({ timeout: 70_000, intervals: [5000] });
	expect((await page.request.get(session)).status()).toBe(200);
});

test('what the browser kept of the pictures opens for nobody after signing out', async ({ page }) => {
	await signedIn(page.request, alice);
	const root = (await (await page.request.get(session)).json()).root_id;
	const metadata = Object.entries({ filename: 'kept by the browser.jpg', parent_id: root }).map(([k, v]) => `${k} ${Buffer.from(String(v)).toString('base64')}`).join(',');
	await page.goto('/');
	const drawn = await page.evaluate(() => {
		const c = Object.assign(document.createElement('canvas'), { width: 400, height: 300 });
		c.getContext('2d')!.fillRect(20, 20, 200, 100);
		return c.toDataURL('image/jpeg').split(',')[1];
	});
	const jpeg = Buffer.from(drawn, 'base64');
	const begun = await page.request.post('/api/v1/uploads', { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Length': String(jpeg.length), 'Upload-Metadata': metadata } });
	await page.request.patch(begun.headers().location, { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Offset': '0', 'Content-Type': 'application/offset+octet-stream' }, data: jpeg });
	const photo = (await (await page.request.get(`/api/v1/nodes/${root}/children?limit=500`)).json()).items.find((n: { name: string }) => n.name.startsWith('kept by the browser'));
	const address = `/api/v1/nodes/${photo.id}/thumbnail?size=256&v=${photo.rev}`;
	const shown = () => page.evaluate((src) => new Promise<boolean>((said) => {
		const i = new Image();
		i.onload = () => said(true);
		i.onerror = () => said(false);
		i.src = src;
	}), address);
	expect(await shown()).toBe(true);
	let asked = 0;
	page.on('response', (r) => { if (r.url().endsWith(address) && !r.fromServiceWorker()) asked += r.status() === 200 ? 0 : 1; });
	await page.getByRole('button', { name: /^Account/ }).click();
	await page.getByRole('menuitem', { name: 'Sign out' }).click();
	await expect(page).toHaveURL(/\/login/);
	const opened = await page.goto(address);
	expect(opened?.status()).toBe(401);
	expect(asked).toBeGreaterThan(0);
});

// "Sign out" pressed just as the server does not answer: the page showed the sign-in, and whoever opened it anew afterwards was in.
test('signing out holds when the server does not answer at that moment', async ({ page, context, playwright, baseURL }) => {
	await signedIn(page.request, alice);
	await page.goto('/');
	await expect(page.getByRole('navigation').first()).toBeVisible();
	const key = await page.evaluate(() => localStorage.getItem('kept-page-key') ?? '');
	const cookie = (await context.cookies()).find((c) => c.name === 'kept_session')!.value;
	const asBefore = await playwright.request.newContext({ baseURL, extraHTTPHeaders: { Cookie: `kept_session=${cookie}`, 'X-KeptBox-Page': key } });
	expect((await asBefore.get(session)).status()).toBe(200);
	await page.route('**/api/v1/auth/logout*', (r) => r.abort('connectionrefused'));
	await page.getByRole('button', { name: /^Account/ }).click();
	await page.getByRole('menuitem', { name: 'Sign out' }).click();
	await expect(page).toHaveURL(/\/login/);
	await page.goto('/');
	await expect(page).toHaveURL(/\/login/);
	await expect(page.getByLabel('Password', { exact: true })).toBeVisible();
	// As soon as it answers again the session ends there as well.
	expect((await asBefore.get(session)).status()).toBe(200);
	await page.unroute('**/api/v1/auth/logout*');
	await expect.poll(async () => (await asBefore.get(session)).status(), { timeout: 15_000 }).toBe(401);
	expect((await context.cookies()).filter((c) => c.name === 'kept_session' && c.value)).toEqual([]);
	await asBefore.dispose();
	// And it is over with that: who signs in next stays in.
	await signedIn(page.request, alice);
	await page.goto('/');
	await expect(page.getByRole('navigation').first()).toBeVisible();
	await page.waitForTimeout(6000);
	await page.reload();
	await expect(page.getByRole('navigation').first()).toBeVisible();
});

// The sign-out that was still owed in one tab went off just as somebody signed in in another, and took their session along.
test('a late sign-out of one tab leaves alone who has signed in in another', async ({ page, context }) => {
	await signedIn(page.request, alice);
	await page.goto('/');
	await expect(page.getByRole('navigation').first()).toBeVisible();
	await page.route('**/api/v1/auth/logout*', (r) => r.abort('connectionrefused'));
	await page.getByRole('button', { name: /^Account/ }).click();
	await page.getByRole('menuitem', { name: 'Sign out' }).click();
	await expect(page).toHaveURL(/\/login/);

	const other = await context.newPage();
	await other.goto('/login');
	await expect(other.getByLabel('Password', { exact: true })).toBeVisible();
	let on = () => {};
	const signedInThere = new Promise<void>((r) => (on = r));
	let sent = false;
	await page.unroute('**/api/v1/auth/logout*');
	await page.route('**/api/v1/auth/logout*', async (r) => {
		sent = true;
		await signedInThere;
		await r.continue(); // with the cookie there is by now
	});
	await expect.poll(() => sent, { timeout: 8000 }).toBe(true);
	const answered = page.waitForResponse('**/api/v1/auth/logout*', { timeout: 5000 });
	await other.getByLabel(/username/i).fill(alice.username);
	await other.getByLabel('Password', { exact: true }).fill(alice.password);
	await other.getByRole('button', { name: 'Sign in', exact: true }).click();
	await expect(other.getByRole('navigation').first()).toBeVisible();
	on();
	expect((await answered).status()).toBe(204);
	await other.reload();
	await expect(other.getByRole('navigation').first()).toBeVisible();
});

test('a sign-out that never came through is made good by the next sign-in', async ({ page, context, playwright, baseURL }) => {
	await signedIn(page.request, alice);
	await page.goto('/');
	await expect(page.getByRole('navigation').first()).toBeVisible();
	const key = await page.evaluate(() => localStorage.getItem('kept-page-key') ?? '');
	const cookie = (await context.cookies()).find((c) => c.name === 'kept_session')!.value;
	const asBefore = await playwright.request.newContext({ baseURL, extraHTTPHeaders: { Cookie: `kept_session=${cookie}`, 'X-KeptBox-Page': key } });
	await context.route('**/api/v1/auth/logout*', (r) => r.abort('connectionrefused'));
	await page.getByRole('button', { name: /^Account/ }).click();
	await page.getByRole('menuitem', { name: 'Sign out' }).click();
	await expect(page).toHaveURL(/\/login/);
	expect((await asBefore.get(session)).status()).toBe(200);
	await page.getByLabel(/username/i).fill(alice.username);
	await page.getByLabel('Password', { exact: true }).fill(alice.password);
	await page.getByRole('button', { name: 'Sign in', exact: true }).click();
	await expect(page.getByRole('navigation').first()).toBeVisible();
	expect((await asBefore.get(session)).status()).toBe(401);
	await asBefore.dispose();
	expect(await page.evaluate(() => localStorage.getItem('kept-sign-out-owed'))).toBeNull();
});
