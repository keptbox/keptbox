import { expect, test, type Page } from '@playwright/test';

// Many files changed at once by a program are said, with the way back (ADR 0070).
const account = { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' };

async function signIn(page: Page) {
	await page.request.post('/api/v1/setup', { data: account }); // refused once set up
	expect((await page.request.post('/api/v1/auth/login', { data: { login: account.username, password: account.password } })).ok()).toBeTruthy();
	return (await (await page.request.get('/api/v1/me')).json()).root_id as string;
}

test('files a computer deletes by the dozen are said on every page, and come back with one press', async ({ page }) => {
	test.setTimeout(90_000);
	const root = await signIn(page);
	const dir = (await (await page.request.post(`/api/v1/nodes/${root}/children`, { data: { name: 'Alarm', kind: 'dir' } })).json()).id as string;
	const b64 = (s: string) => Buffer.from(s).toString('base64');
	for (let i = 0; i < 60; i++) {
		const data = `text ${i}`;
		const made = await page.request.post('/api/v1/uploads', { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Length': String(data.length), 'Upload-Metadata': `filename ${b64(`a${i}.txt`)},parent_id ${b64(dir)}` } });
		const done = await page.request.patch(made.headers()['location'], { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Offset': '0', 'Content-Type': 'application/offset+octet-stream' }, data: Buffer.from(data) });
		expect(done.status()).toBe(204);
	}
	const list = async () => (await (await page.request.get(`/api/v1/nodes/${dir}/children`)).json()).items as { id: string; rev: number }[];
	await page.goto('/');
	const strip = page.locator('[data-alarm]');
	await expect(page.getByRole('main')).toBeVisible();
	await expect(strip).toHaveCount(0);
	const items = (await list()).map(({ id, rev }) => ({ id, rev }));
	const gone = await page.request.post('/api/v1/nodes/trash', { data: { items }, headers: { 'User-Agent': 'KeptBox-Desktop (laptop; Linux)' } });
	expect(gone.ok()).toBeTruthy();
	// The page that is open hears of it by itself.
	await expect(strip).toContainText('60 files changed or gone in a short time', { timeout: 20_000 });
	await expect(strip).toContainText('through: the computer laptop');
	await page.goto('/settings');
	await expect(strip).toBeVisible();
	await strip.getByRole('button', { name: 'Bring them back' }).click();
	const sure = page.getByRole('dialog', { name: 'Bring them back?' });
	await expect(sure).toContainText('Deleted items brought back: 60');
	expect(await list()).toHaveLength(0); // asked first
	await sure.getByRole('button', { name: 'Bring back' }).click();
	await expect(strip).toHaveCount(0);
	expect(await list()).toHaveLength(60);

	// Once more, and this time it was oneself.
	const again = (await list()).map(({ id, rev }) => ({ id, rev }));
	await page.request.post('/api/v1/nodes/trash', { data: { items: again }, headers: { 'User-Agent': 'KeptBox-Desktop (laptop; Linux)' } });
	await page.reload();
	await strip.getByRole('button', { name: 'That was me' }).click();
	await expect(strip).toHaveCount(0);
	await page.reload();
	await expect(page.getByRole('main')).toBeVisible();
	await page.waitForTimeout(500);
	await expect(strip).toHaveCount(0);
	expect(await list()).toHaveLength(0);
});
