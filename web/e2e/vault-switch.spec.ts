import { expect, test, type Page } from '@playwright/test';

// K1779 (audit A1): one person signs out and another signs in in the same tab. Nothing of the first one's
// vault may be there for the second: no row, no text, no open vault; they are asked for their own.
test.describe.configure({ mode: 'serial', timeout: 120_000 });

const admin = { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' };
const A = { username: 'switch-a', email: 'switch-a@example.com', password: 'correct horse battery a' };
const B = { username: 'switch-b', email: 'switch-b@example.com', password: 'correct horse battery b' };
const secretText = 'switch-secret-plaintext-of-a';
const secretName = 'switch-secret-file.txt';

test('after a sign-out, the next person in the tab sees nothing of the vault left open', async ({ browser }) => {
	const page = await browser.newPage();
	await page.request.post('/api/v1/setup', { data: admin }); // refused once set up
	await page.request.post('/api/v1/auth/login', { data: { login: admin.username, password: admin.password } });
	for (const u of [A, B]) await page.request.post('/api/v1/admin/users', { data: u });
	await page.request.post('/api/v1/auth/logout');
	const row = (name: string) => page.getByRole('row').filter({ has: page.getByText(name, { exact: true }) });
	async function signIn(u: { username: string; password: string }) {
		await page.goto('/login');
		await page.getByLabel(/Username/i).fill(u.username);
		await page.getByLabel(/Password/i).fill(u.password);
		await page.getByRole('button', { name: 'Sign in', exact: true }).click();
		await expect(page).not.toHaveURL(/login/, { timeout: 30_000 });
	}

	await signIn(A);
	await page.getByRole('link', { name: 'Vault' }).click();
	await page.getByLabel('Vault password', { exact: true }).fill('a long switch vault password');
	await page.getByLabel('Repeat the vault password').fill('a long switch vault password');
	await page.getByRole('checkbox', { name: /I understand/ }).check();
	await page.getByRole('button', { name: 'Create the vault' }).click();
	await expect(page.getByTestId('recovery-key')).toBeVisible({ timeout: 60_000 });
	await page.getByRole('checkbox', { name: /I have saved it/ }).check();
	await page.getByRole('button', { name: 'Continue' }).click();
	await page.getByLabel('Add to the vault').setInputFiles([{ name: secretName, mimeType: 'text/plain', buffer: Buffer.from(secretText) }]);
	await expect(row(secretName)).toBeVisible({ timeout: 60_000 });

	// A signs out from the account menu; B signs in in the same tab, without a reload.
	await page.getByRole('button', { name: new RegExp(A.username) }).first().click();
	await page.getByRole('menuitem', { name: /Sign out/ }).click();
	await expect(page).toHaveURL(/login/, { timeout: 30_000 });
	await page.getByLabel(/Username/i).fill(B.username);
	await page.getByLabel(/Password/i).fill(B.password);
	await page.getByRole('button', { name: 'Sign in', exact: true }).click();
	await expect(page).not.toHaveURL(/login/, { timeout: 30_000 });
	await page.getByRole('link', { name: 'Vault' }).click();
	// B has no vault: they are offered to make one, and see nothing of A's.
	await expect(page.getByRole('button', { name: 'Create the vault' })).toBeVisible({ timeout: 30_000 });
	await expect(row(secretName)).toHaveCount(0);
	expect(await page.locator('body').innerText()).not.toContain(secretText);

	// A again: their vault is there, locked.
	await page.getByRole('button', { name: new RegExp(B.username) }).first().click();
	await page.getByRole('menuitem', { name: /Sign out/ }).click();
	await expect(page).toHaveURL(/login/, { timeout: 30_000 });
	await signIn(A);
	await page.getByRole('link', { name: 'Vault' }).click();
	await expect(page.getByRole('button', { name: 'Open the vault' })).toBeVisible({ timeout: 30_000 });
	await expect(row(secretName)).toHaveCount(0);
	await page.close();
});

// Signing out is said once and holds for every tab: another one still showed what was open in it.
test('signing out in one tab empties the others, and another account does too', async ({ context }) => {
	const [one, two] = [await context.newPage(), await context.newPage()];
	const name = `tab-${Date.now()}`;
	await signIn(one, A);
	const { root_id } = await (await one.request.get('/api/v1/me')).json();
	const made = await one.request.post(`/api/v1/nodes/${root_id}/children`, { data: { name, kind: 'dir' }, headers: { Origin: new URL(one.url()).origin } });
	expect(made.ok()).toBe(true);
	await two.goto('/');
	const there = two.getByText(name).first();
	await expect(there).toBeVisible();
	await one.getByRole('button', { name: new RegExp(A.username) }).first().click();
	await one.getByRole('menuitem', { name: /Sign out/ }).click();
	await expect(one).toHaveURL(/login/, { timeout: 30_000 });
	await expect(two).toHaveURL(/login/, { timeout: 10_000 });
	await expect(there).toHaveCount(0);

	// Signed out by the server, not by a person: the next to sign in here takes the other tab's place as well.
	await signInHere(one, A);
	await two.goto('/');
	await expect(there).toBeVisible();
	await context.clearCookies();
	await one.goto('/login');
	await signInHere(one, B);
	await expect(there).toHaveCount(0, { timeout: 10_000 });
	await one.close();
	await two.close();
});

async function signIn(page: Page, u: { username: string; password: string }) {
	await page.goto('/login');
	await signInHere(page, u);
}

// In the tab as it is, with no reload: what it keeps is what these tests are about.
async function signInHere(page: Page, u: { username: string; password: string }) {
	await page.getByLabel(/Username/i).fill(u.username);
	await page.getByLabel(/Password/i).fill(u.password);
	await page.getByRole('button', { name: 'Sign in', exact: true }).click();
	await expect(page).not.toHaveURL(/login/, { timeout: 30_000 });
}

async function signOut(page: Page, u: { username: string }) {
	await page.getByRole('button', { name: new RegExp(u.username) }).first().click();
	await page.getByRole('menuitem', { name: /Sign out/ }).click();
	await expect(page).toHaveURL(/login/, { timeout: 30_000 });
}

const names = async (page: Page) => {
	const root = (await (await page.request.get('/api/v1/me')).json()).root_id;
	return ((await (await page.request.get(`/api/v1/nodes/${root}/children`)).json()).items as { name: string }[]).map((n) => n.name);
};

test('a file on its way out of the vault does not go to the next person in the tab', async ({ browser }) => {
	const page = await browser.newPage();
	await signIn(page, A);
	await page.getByRole('link', { name: 'Vault' }).click();
	await page.getByLabel('Vault password', { exact: true }).fill('a long switch vault password');
	await page.getByRole('button', { name: 'Open the vault' }).click();
	const row = page.getByRole('row').filter({ has: page.getByText(secretName, { exact: true }) });
	await expect(row).toBeVisible({ timeout: 60_000 });

	// What the server sends of it arrives only once the next person is signed in.
	let held = 0, letGo = () => {};
	const wait = new Promise<void>((done) => (letGo = done));
	await page.route('**/api/v1/nodes/*/content?download=1', async (route) => {
		const response = await route.fetch();
		held++;
		await wait;
		await route.fulfill({ response }).catch(() => {});
	});
	await row.getByRole('button', { name: /More actions/ }).click();
	await page.getByRole('menuitem', { name: 'Move to My files' }).click();
	await page.getByRole('dialog').getByRole('button', { name: 'Move to My files' }).click();
	await expect.poll(() => held).toBeGreaterThan(0);
	await signOut(page, A);
	await signInHere(page, B);
	let sent = 0;
	page.on('request', (r) => {
		if (r.method() === 'POST' && r.url().endsWith('/api/v1/uploads')) sent++;
	});
	letGo();
	await page.waitForTimeout(3000); // time enough to decrypt a few bytes and send them
	expect(await names(page)).not.toContain(secretName);
	expect(sent).toBe(0);
	await page.close();
});

test('the folders left out of Photos are each person\'s own, also in the same tab', async ({ browser }) => {
	const page = await browser.newPage();
	await signIn(page, B);
	const root = (await (await page.request.get('/api/v1/me')).json()).root_id;
	const make = async (name: string) => (await (await page.request.post(`/api/v1/nodes/${root}/children`, { data: { name, kind: 'dir' } })).json()).id as string;
	const [first, second] = [await make('Left out before'), await make('Left out now')];
	await signOut(page, B);
	await signInHere(page, A); // My files is open: the tab reads A's lists
	await expect(page.getByRole('heading', { name: 'My files' }).first()).toBeVisible();
	await page.waitForTimeout(500);
	await signOut(page, A);
	await signInHere(page, B);
	// Another device of B's, meanwhile.
	await page.request.put('/api/v1/me/excluded/media', { data: { folders: [first] } });
	const row = page.getByRole('row').filter({ hasText: 'Left out now' });
	await row.getByRole('button', { name: /More actions/ }).click();
	await page.getByRole('menuitem', { name: 'Leave out of Photos' }).click();
	await expect(page.getByText('“Left out now” is left out of Photos')).toBeVisible();
	const now = ((await (await page.request.get('/api/v1/me/excluded/media')).json()).items as { id: string }[]).map((n) => n.id);
	expect(now.sort()).toEqual([first, second].sort());
	await page.close();
});

// A browser fills in the account's password where a field says it is one, and keeps what was typed there as
// the account's: the vault's own must never be taken for it.
test('no field of the vault looks like the account\'s password to a password manager', async ({ browser }) => {
	const page = await browser.newPage();
	await signIn(page, B);
	for (const u of [B, A]) {
		await page.getByRole('link', { name: 'Vault' }).click();
		const field = page.getByLabel('Vault password', { exact: true });
		await expect(field).toBeVisible({ timeout: 30_000 });
		await expect(page.locator('[autocomplete="current-password"], [autocomplete="new-password"], input[type="password"]')).toHaveCount(0);
		await field.fill('typed here');
		expect(await field.evaluate((e) => getComputedStyle(e).getPropertyValue('-webkit-text-security'))).toBe('disc'); // not to be read over a shoulder
		await page.getByRole('button', { name: 'Show what you typed' }).first().click();
		expect(await field.evaluate((e) => getComputedStyle(e).getPropertyValue('-webkit-text-security'))).toBe('none');
		if (u === B) {
			await signOut(page, B);
			await expect(page.locator('input[type="password"][autocomplete="current-password"]')).toHaveCount(1);
			await signInHere(page, A);
		}
	}
	await page.close();
});
