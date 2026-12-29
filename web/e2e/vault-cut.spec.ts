import { expect, test, type BrowserContext, type Page, type Route } from './test.ts';
import { signedIn } from './helpers.ts';
import { createVault, unlockWithPassword, unlockWithRecovery, type Header } from '../src/lib/vault/crypto.ts';

/* The line that breaks off while the vault's own header is being written: the password, the recovery key. What the server took is in force,
   whether its answer came or not, so the person has to be shown it: a recovery key nobody ever saw is a way in that is lost. */
const admin = { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' };
const rosa = { username: 'rosa', email: 'rosa@example.com', password: 'a long enough password', is_admin: false, quota_bytes: null };
const password = 'a long vault password';
let context: BrowserContext, page: Page, recovery = '';

test.beforeAll(async ({ browser }) => {
	const first = await browser.newPage();
	await first.request.post('/api/v1/setup', { data: admin }); // refused once set up
	await signedIn(first.request, admin);
	await first.request.post('/api/v1/admin/users', { data: rosa }); // refused when a test before failed: then they are there
	await first.close();
	context = await browser.newContext();
	page = await context.newPage();
	await signedIn(page.request, rosa);
	await page.goto('/');
});
test.afterAll(() => context.close());

/** Each test begins with a vault of its own, or with none. */
async function begin(vault: boolean) {
	await page.unrouteAll({ behavior: 'ignoreErrors' });
	const there = await (await page.request.get('/api/v1/me/vault')).json();
	if (!vault && there.header) expect((await page.request.post('/api/v1/me/vault/delete', { data: { password: rosa.password } })).status()).toBe(204);
	const id = (await (await page.request.get('/api/v1/me')).json()).user.id;
	await page.evaluate((id) => localStorage.removeItem(`kb-vault-seen-${id}`), id);
	if (!vault) return;
	const made = await createVault(password);
	recovery = made.recovery;
	expect((await page.request.put('/api/v1/me/vault', { data: { header: JSON.stringify(made.header), revision: there.revision ?? 0 } })).ok()).toBeTruthy();
	await page.goto('/vault');
	await page.getByLabel('Vault password', { exact: true }).fill(password);
	await page.getByRole('button', { name: 'Open the vault' }).click();
	await expect(page.getByText('Nothing in the vault yet.')).toBeVisible({ timeout: 30_000 });
}

const soon = { timeout: Number(process.env.SOON ?? 20_000) }; // the server is asked again for a few seconds
const vaultAt = '**/api/v1/me/vault';
const key = () => page.getByTestId('recovery-key');
/** What happens to each PUT of the header, in turn: 'lost' reaches the server and its answer does not come back, 'cut' never leaves. */
async function puts(ways: ('ok' | 'lost' | 'cut')[], reading: 'ok' | 'cut' = 'ok') {
	let n = 0;
	await page.route(vaultAt, async (route: Route) => {
		if (route.request().method() !== 'PUT') return reading === 'cut' ? route.abort() : route.continue();
		const way = ways[n++] ?? 'ok';
		if (way === 'ok') return route.continue();
		if (way === 'lost') await route.fetch();
		return route.abort();
	});
	return () => n;
}
async function saved() {
	const text = (await key().textContent()) ?? '';
	expect(text.replaceAll('-', '')).toHaveLength(52);
	await page.getByRole('checkbox', { name: 'I have saved it' }).check();
	await page.getByRole('button', { name: 'Continue' }).click();
	return text;
}
/** What the server has, and whether a key or a password opens it. */
const header = async () => JSON.parse((await (await page.request.get('/api/v1/me/vault')).json()).header) as Header;
const keyOpens = async (text: string) => unlockWithRecovery(await header(), text).then(() => true, () => false);
const passwordOpens = async (text: string) => unlockWithPassword(await header(), text).then(() => true, () => false);

async function create() {
	await page.getByLabel('Vault password', { exact: true }).fill(password);
	await page.getByLabel('Repeat the vault password').fill(password);
	await page.getByRole('checkbox', { name: /I understand/ }).check();
	await page.getByRole('button', { name: 'Create the vault' }).click();
}
async function askNew() {
	await page.getByRole('button', { name: 'New recovery key' }).click();
	await page.getByRole('button', { name: 'Make a new key' }).click();
}
async function change(to: string) {
	await page.getByRole('button', { name: 'Change vault password' }).click();
	await page.getByRole('dialog').getByLabel('New vault password').fill(to);
	await page.getByRole('dialog').getByRole('button', { name: 'Change', exact: true }).click();
}
const away = () => page.getByText('Cannot reach the server.').first();

test('a new vault whose list does not come still shows its recovery key, and says that the list did not come', async () => {
	await begin(false);
	await page.goto('/vault');
	await page.route('**/api/v1/me/vault/items', (route) => route.abort());
	await create();
	await expect(key()).toBeVisible(soon);
	expect(await keyOpens(await saved())).toBe(true);
	await expect(away()).toBeVisible();
	await expect(page.getByText('Nothing in the vault yet.')).toHaveCount(0);
	await page.unroute('**/api/v1/me/vault/items');
	await page.getByRole('button', { name: 'Try again' }).click();
	await expect(page.getByText('Nothing in the vault yet.')).toBeVisible();
});

test('a new vault whose answer is lost shows its recovery key', async () => {
	await begin(false);
	await page.goto('/vault');
	await puts(['lost']);
	await create();
	await expect(key()).toBeVisible(soon);
	expect(await keyOpens(await saved())).toBe(true);
});

test('with no line at all for a while, pressing again finishes the same vault', async () => {
	await begin(false);
	await page.goto('/vault');
	await expect(page.getByRole('button', { name: 'Create the vault' })).toBeVisible();
	await puts(['lost'], 'cut');
	await create();
	await expect(page.getByRole('alert').filter({ hasText: 'Cannot reach the server.' })).toBeVisible(soon);
	await page.unroute(vaultAt);
	await page.getByRole('button', { name: 'Create the vault' }).click();
	await expect(key()).toBeVisible(soon);
	expect(await keyOpens(await saved())).toBe(true);
	expect(await passwordOpens(password)).toBe(true);
});

for (const ways of [['ok', 'cut'], ['lost'], ['ok', 'lost']] as const) {
	test(`a new recovery key is shown when the writes go: ${ways.join(', ')}`, async () => {
		await begin(true);
		const seen = await puts([...ways]);
		await askNew();
		await expect(key()).toBeVisible(soon);
		const fresh = await saved();
		expect(await keyOpens(fresh)).toBe(true);
		expect(await keyOpens(recovery)).toBe(false);
		// The server's copy of the header before would still open with the old key: it is written over, if later.
		if (ways[1] === 'cut') {
			await page.getByLabel('Add to the vault').setInputFiles([{ name: 'a.txt', mimeType: 'text/plain', buffer: Buffer.from('a') }]);
			await expect(page.getByRole('row').filter({ hasText: 'a.txt' })).toBeVisible();
			await expect.poll(seen).toBe(3);
		}
	});
}

for (const how of ['while the page is open', 'when the vault is opened the next time'] as const) {
	test(`a recovery key in force that nobody was shown is made anew and shown: ${how}`, async () => {
		await begin(true);
		await puts(['lost'], 'cut');
		await askNew();
		await expect(away()).toBeVisible(soon);
		await expect(key()).toHaveCount(0);
		expect(await keyOpens(recovery), 'the server took the new one').toBe(false);
		await page.unroute(vaultAt);
		if (how === 'while the page is open') await page.getByLabel('Add to the vault').setInputFiles([{ name: 'a.txt', mimeType: 'text/plain', buffer: Buffer.from('a') }]);
		else {
			await page.reload();
			await page.getByLabel('Vault password', { exact: true }).fill(password);
			await page.getByRole('button', { name: 'Open the vault' }).click();
		}
		await expect(key()).toBeVisible(soon);
		expect(await keyOpens(await saved())).toBe(true);
		// Once: the next time the vault opens as ever, and that key goes on opening it.
		const now = await header();
		await page.reload();
		await page.getByLabel('Vault password', { exact: true }).fill(password);
		await page.getByRole('button', { name: 'Open the vault' }).click();
		await expect(page.getByRole('button', { name: 'Lock' })).toBeVisible(soon);
		await expect(page.getByText(/Nothing in the vault yet|a\.txt/).first()).toBeVisible();
		await expect(key()).toHaveCount(0);
		expect((await header()).by_recovery).toBe(now.by_recovery);
	});
}

test('a new recovery key that never reached the server is not shown, and the old one goes on opening the vault', async () => {
	await begin(true);
	await puts(['cut']);
	await askNew();
	await expect(away()).toBeVisible(soon);
	await expect(key()).toHaveCount(0);
	expect(await keyOpens(recovery)).toBe(true);
});

test('a password whose answer never came is not undone by the next change', async () => {
	await begin(true);
	await puts(['lost'], 'cut');
	await change('taken all the same');
	await expect(away()).toBeVisible(soon);
	await page.unroute(vaultAt);
	await askNew();
	await expect(key()).toBeVisible(soon);
	expect(await keyOpens(await saved())).toBe(true);
	expect(await passwordOpens('taken all the same')).toBe(true);
	expect(await passwordOpens(password)).toBe(false);
});

for (const ways of [['ok', 'cut'], ['lost']] as const) {
	test(`a changed password is said to be changed when the writes go: ${ways.join(', ')}`, async () => {
		await begin(true);
		await puts([...ways]);
		await change('another long password');
		await expect(page.getByText('Vault password changed.').first()).toBeVisible(soon);
		expect(await passwordOpens('another long password')).toBe(true);
	});
}

test('a list that does not come is no wrong password, and no empty vault', async () => {
	await begin(true);
	await page.reload();
	await page.route('**/api/v1/me/vault/items', (route) => route.abort());
	await page.getByLabel('Vault password', { exact: true }).fill(password);
	await page.getByRole('button', { name: 'Open the vault' }).click();
	await expect(away()).toBeVisible(soon);
	await expect(page.getByText(/Nothing in the vault yet|Wrong vault password/)).toHaveCount(0);
	await page.unroute('**/api/v1/me/vault/items');
	await page.getByRole('button', { name: 'Try again' }).click();
	await expect(page.getByText('Nothing in the vault yet.')).toBeVisible();
	await page.getByRole('button', { name: 'Lock' }).click();
	await expect(page.getByRole('button', { name: 'Open the vault' })).toBeVisible();
	await expect(page.getByText('Wrong vault password')).toHaveCount(0);
});

test('a vault that cannot be read is said on the page, with the way to try again', async () => {
	await begin(true);
	await page.route(vaultAt, (route) => route.abort());
	await page.reload();
	await expect(page.getByRole('alert').filter({ hasText: 'Cannot reach the server.' })).toBeVisible();
	await page.unroute(vaultAt);
	await page.getByRole('button', { name: 'Try again' }).click();
	await expect(page.getByRole('button', { name: 'Open the vault' })).toBeVisible();
});
