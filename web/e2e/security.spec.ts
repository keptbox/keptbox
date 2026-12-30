import { createHmac } from 'node:crypto';
import { signedIn } from './helpers.ts';
import { expect, test } from './test.ts';
import { safeNext } from '../src/lib/safeNext.ts';

// The server allows inline script only by the hashes of index.html's own
// scripts (server/internal/api appCSP). If the app ever injects another
// inline script, or a hash goes stale, the page breaks quietly: catch it here.
test('the app runs under its CSP without violations', async ({ page }) => {
	const violations: string[] = [];
	page.on('console', (m) => {
		if (/Content Security Policy|Refused to/i.test(m.text())) violations.push(m.text());
	});
	page.on('pageerror', (e) => violations.push('pageerror: ' + e.message));
	await page.goto('/');
	await page.evaluate(() => localStorage.setItem('kept-theme', 'dark'));
	await page.reload();
	await page.waitForLoadState('networkidle');
	expect(await page.evaluate(() => document.documentElement.dataset.theme)).toBe('dark'); // inline theme script ran
	expect(await page.locator('body *').count()).toBeGreaterThan(3); // the app booted
	expect(violations).toEqual([]);
});

test('a password field can show what was typed', async ({ page }) => {
	await page.goto('/login');
	const field = page.locator('input[autocomplete$="password"]').first();
	await field.fill('correct horse');
	await expect(field).toHaveAttribute('type', 'password');
	await page.getByRole('button', { name: 'Show what you typed' }).first().click();
	await expect(field).toHaveAttribute('type', 'text');
	await expect(field).toHaveValue('correct horse');
	await page.getByRole('button', { name: 'Hide what you typed' }).first().click();
	await expect(field).toHaveAttribute('type', 'password');
});

test('two-factor sign-in, from turning it on to signing in with a code', async ({ browser, page }) => {
	const username = 'twofactor';
	const password = 'correct horse battery';
	const admin = await signedIn(page.request, { username: 'alice', password: 'correct horse battery' });
	expect(admin.ok()).toBe(true);
	await page.request.post('/api/v1/admin/users', { data: { username, email: 'two@example.com', password, is_admin: false, quota_bytes: null } });

	const context = await browser.newContext({ baseURL: new URL(admin.url()).origin });
	const p = await context.newPage();
	await signedIn(p.request, { username, password });
	await p.goto('/');
	await p.getByRole('button', { name: /^Account/ }).click();
	await p.getByRole('menuitem', { name: 'Settings' }).click();
	await p.getByRole('button', { name: 'Two-factor sign-in', exact: true }).click();
	const dialog = p.getByRole('dialog', { name: 'Two-factor sign-in' });
	await dialog.getByLabel('Account password').fill(password);
	await dialog.getByRole('button', { name: 'Turn on' }).click();
	// The key can be copied, and saying so reaches above the dialog.
	await dialog.getByRole('button', { name: 'Copy' }).click();
	await expect(p.getByRole('status').filter({ hasText: 'Copied' })).toBeVisible();
	await expect(p.locator('[popover]:popover-open')).toHaveCount(1); // in the top layer, like the dialog
	const secret = await dialog.getByTestId('totp-secret').textContent();
	await expect(dialog.locator('img')).toBeVisible(); // the QR code
	await dialog.getByLabel('Code').fill(totp(secret!, -1));
	await dialog.getByRole('button', { name: 'Turn on' }).click();
	// allInnerTexts does not wait: once the codes came a moment late and none were read (gate35).
	const codes = dialog.getByTestId('recovery-codes').getByRole('listitem');
	await expect(codes.first()).toBeVisible();
	const [recovery, second, third] = await codes.allInnerTexts();
	await dialog.getByRole('button', { name: 'I have saved it' }).click();
	// What outlives this session asks for a code too, and a wrong one does not sign anybody out.
	await p.getByRole('tab', { name: 'Files' }).click();
	await p.getByRole('button', { name: 'App passwords (WebDAV)', exact: true }).click();
	const passwords = p.getByRole('dialog', { name: 'App passwords' });
	await passwords.getByLabel('Device name').fill('Laptop');
	const create = async (typed: string) => {
		await passwords.getByRole('button', { name: 'Create' }).click();
		const ask = p.getByRole('dialog', { name: 'Create app password' });
		await ask.getByLabel('Account password').fill(password);
		await ask.getByRole('button', { name: 'Continue' }).click();
		await ask.getByLabel('Code from your app, or a recovery code').fill(typed);
		await ask.getByRole('button', { name: 'Continue' }).click();
	};
	await create('000000');
	await expect(p.getByText('this code is not right')).toBeVisible();
	await expect(p).not.toHaveURL(/login/);
	await create(second);
	await expect(passwords.getByRole('region', { name: 'New app password' })).toBeVisible();
	await context.close();

	const fresh = await browser.newContext({ baseURL: new URL(admin.url()).origin });
	const q = await fresh.newPage();
	await q.goto('/login');
	await q.getByLabel('Username or email').fill(username);
	await q.getByLabel('Password', { exact: true }).fill(password);
	await q.getByRole('button', { name: 'Sign in', exact: true }).click();
	const code = q.getByLabel('Code from your app, or a recovery code');
	await code.fill('000000');
	await q.getByRole('button', { name: 'Sign in', exact: true }).click();
	await expect(q.getByRole('alert')).toHaveText('this code is not right');
	await code.fill(recovery);
	await q.getByRole('button', { name: 'Sign in', exact: true }).click();
	await expect(q.getByRole('link', { name: 'My files' })).toBeVisible();
	// Turning it off takes the password and a code.
	await q.goto('/settings');
	await q.getByRole('button', { name: 'Two-factor sign-in', exact: true }).click();
	const off = q.getByRole('dialog', { name: 'Two-factor sign-in' });
	await off.getByLabel('Account password').fill(password);
	await off.getByLabel('Code from your app, or a recovery code').fill(third);
	await off.getByRole('button', { name: 'Turn off' }).click();
	await expect(off.getByRole('button', { name: 'Turn on' })).toBeVisible();
	await fresh.close();
});

test('administrators are told about a new version, and update', async ({ page }) => {
	await signedIn(page.request, { username: 'alice', password: 'correct horse battery' });
	await page.evaluate(() => localStorage.removeItem('kept.update.hidden')).catch(() => {});
	let how = 'container';
	await page.route('**/api/v1/admin/updates', (route) =>
		route.fulfill({ json: { check: true, address: true, current: '1.0.0', latest: { version: '9.9.9', url: 'https://example.com/notes', important: true }, how } })
	);
	// Any new version: said quietly by the version in the sidebar, no strip over the page (2026-12-06).
	let important = false;
	await page.unroute('**/api/v1/admin/updates');
	await page.route('**/api/v1/admin/updates', (route) =>
		route.fulfill({ json: { check: true, address: true, current: '1.0.0', latest: { version: '9.9.9', url: 'https://example.com/notes', important }, how } })
	);
	await page.goto('/');
	const strip = page.locator('[data-update-strip]');
	const note = page.locator('[data-update-note]').first();
	await expect(note).toHaveText('9.9.9 is out');
	await expect(note).toHaveAttribute('href', '/admin#updates');
	await expect(strip).toHaveCount(0);
	// On every page, red for a security fix, with what to run where the image is updated (ADR 0049).
	important = true;
	await page.reload();
	await expect(strip).toContainText('Important:');
	await expect(strip).toContainText('KeptBox 9.9.9 fixes a security flaw.');
	await expect(strip.getByRole('link', { name: 'What changed' })).toHaveAttribute('href', 'https://example.com/notes');
	await expect(strip).toContainText('docker compose pull && docker compose up -d');
	// Put away until the next version, also after a reload.
	await strip.getByRole('button', { name: 'Hide until the next version' }).click();
	await expect(strip).toHaveCount(0);
	await page.reload();
	await expect(page.getByRole('link', { name: 'My files' })).toBeVisible();
	await expect(strip).toHaveCount(0);
	// The admin page still tells, with the setting.
	await page.goto('/admin#updates');
	const card = page.getByRole('region', { name: 'Updates' });
	await expect(card).toContainText('KeptBox 9.9.9 fixes a security flaw.');
	await expect(card.getByRole('checkbox', { name: /Tell me when a new version is out/ })).toBeChecked();

	// A plain install: "Update now" asks for the password, then waits for the new server.
	how = 'button';
	let sent: unknown = null;
	await page.route('**/api/v1/admin/updates/install', async (route) => {
		sent = route.request().postDataJSON();
		await route.fulfill({ status: 202, json: { version: '9.9.9' } });
	});
	await page.reload();
	await card.getByRole('button', { name: 'Update now' }).click();
	const ask = page.getByRole('dialog', { name: 'Update to 9.9.9' });
	await ask.getByLabel('Account password').fill('correct horse battery');
	await page.route('**/api/v1/server/info', async (route) => {
		const res = await route.fetch();
		await route.fulfill({ response: res, json: { ...(await res.json()), version: '9.9.9' } });
	});
	const reloaded = page.waitForEvent('load');
	await ask.getByRole('button', { name: 'Update now' }).click();
	await reloaded;
	expect(sent).toEqual({ password: 'correct horse battery' });
	await page.evaluate(() => localStorage.removeItem('kept.update.hidden'));
});

function totp(secret: string, offset: number): string {
	const alphabet = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567';
	let bits = '';
	for (const c of secret) bits += alphabet.indexOf(c).toString(2).padStart(5, '0');
	const key = Buffer.from((bits.match(/.{8}/g) ?? []).map((b) => parseInt(b, 2)));
	const message = Buffer.alloc(8);
	message.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30000) + offset));
	const sum = createHmac('sha1', key).update(message).digest();
	const at = sum[19] & 15;
	return String((sum.readUInt32BE(at) & 0x7fffffff) % 1_000_000).padStart(6, '0');
}

test('the app signs in through this page, and only with a yes', async ({ page }) => {
	const challenge = 'A'.repeat(43);
	await page.goto(`/app-login?challenge=short&state=${'s'.repeat(20)}`);
	await expect(page.getByRole('alert')).toContainText('not valid');

	const res = await signedIn(page.request, { username: 'alice', password: 'correct horse battery' });
	expect(res.ok()).toBeTruthy();
	await page.goto(`/app-login?challenge=${challenge}&state=${'s'.repeat(20)}`);
	await expect(page.getByRole('heading', { name: /as alice/ })).toBeVisible();
	await expect(page.getByText('Only say yes if you just tapped')).toBeVisible();
	const asked = page.waitForRequest('**/api/v1/auth/app-code');
	await page.getByRole('button', { name: 'Sign in' }).click();
	const me = (await (await page.request.get('/api/v1/me')).json()).user;
	expect((await asked).postDataJSON()).toEqual({ challenge, user_id: me.id });
});


test('Help and feedback opens the project\'s page, which does not hear where this server is', async ({ page, context }) => {
	await page.request.post('/api/v1/setup', { data: { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' } }); // refused once set up
	await signedIn(page.request, { username: 'alice', password: 'correct horse battery' });
	const asked: { url: string; referer?: string }[] = [];
	await context.route('https://keptbox.github.io/**', async (route) => {
		asked.push({ url: route.request().url(), referer: (await route.request().allHeaders()).referer });
		await route.fulfill({ contentType: 'text/html', body: '<title>Help</title>' });
	});
	await page.goto('/');
	await page.getByRole('button', { name: /^Account/ }).click();
	const opened = context.waitForEvent('page');
	await page.getByRole('menuitem', { name: 'Help and feedback' }).click();
	const help = await opened;
	await expect(help).toHaveTitle('Help');
	expect(asked).toEqual([{ url: 'https://keptbox.github.io/keptbox/about/help', referer: undefined }]);
	expect(await help.evaluate(() => [document.referrer, window.opener])).toEqual(['', null]);
});

// check-a finding 3: a next path a browser reads as another server's address is not followed after sign-in.
test('signing in never leaves for another server through next', async ({ page, baseURL }) => {
	test.setTimeout(120_000);
	await page.request.post('/api/v1/setup', { data: { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' } });
	const home = new URL(baseURL!).origin;
	// Each try signs in once, and sign-in is limited: the rest are checked without the browser below.
	for (const next of ['/%5Cevil.example', '/%09/evil.example', '//evil.example', '/..//evil.example']) {
		await page.context().clearCookies();
		await page.goto(`/login?next=${next}`);
		await page.locator('input[autocomplete="username"]').fill('alice');
		// Refused when the tests before this one have used up the minute's sign-ins: then the password is asked for anew.
		await expect(async () => {
			await page.locator('input[autocomplete="current-password"]').fill('correct horse battery', { timeout: 1000 });
			await page.locator('button[type="submit"]').click({ timeout: 1000 });
			await expect(page).not.toHaveURL(/\/login/, { timeout: 5000 });
		}).toPass({ timeout: 70_000 });
		expect(new URL(page.url()).origin, next).toBe(home);
	}
});

// The same rule without signing in each time (sign-in is limited): every spelling a browser could read as another
// server's address goes to the start page, and a path on this server is kept.
test('the next path after sign-in stays on this server, however it is written', () => {
	const origin = 'http://127.0.0.1:18090';
	// The login page reads next from its address, decoded, as the browser hands it over.
	for (const next of ['/%5Cevil.example', '/%5C%5Cevil.example', '/%09/evil.example', '//evil.example', '/..//evil.example', '/a/%2e%2e//evil.example', '/.//evil.example', 'https://evil.example/', 'javascript:alert(1)']) {
		expect(safeNext(new URLSearchParams(`next=${next}`).get('next'), origin), next).toBe('/');
	}
	expect(safeNext('/folder/abc?x=1#y', origin)).toBe('/folder/abc?x=1#y');
	expect(safeNext(null, origin)).toBe('/');
});
