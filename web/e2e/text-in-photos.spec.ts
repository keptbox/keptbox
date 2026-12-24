import { expect, test, type Page } from '@playwright/test';
import { signedIn } from './helpers.ts';

// The text in photos (ADR 0071). Reading them needs a model the tests do not fetch: what it found is given by hand, about
// a photo that is really there. The switch is the server's own.
const account = { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' };
const PNG = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64');

async function signIn(page: Page) {
	await page.request.post('/api/v1/setup', { data: account });
	await signedIn(page.request, account);
	return (await (await page.request.get('/api/v1/me')).json()).root_id as string;
}

test('a photo is found by what is written in it, and its text is in its details, to copy', async ({ page, context }) => {
	await context.grantPermissions(['clipboard-read', 'clipboard-write']);
	const root = await signIn(page);
	const b64 = (s: string) => Buffer.from(s).toString('base64');
	const made = await page.request.post('/api/v1/uploads', { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Length': String(PNG.length), 'Upload-Metadata': `filename ${b64('IMG_4417.png')},parent_id ${b64(root)}` } });
	const done = await page.request.patch(made.headers()['location'], { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Offset': '0', 'Content-Type': 'application/offset+octet-stream' }, data: PNG });
	const node = await (await page.request.get(`/api/v1/nodes/${done.headers()['kept-node-id']}`)).json();
	const text = 'ŞÖLEN MARKET\nÇilek reçeli 89,90 TL <b>';
	await page.route('**/api/v1/search?**', (route) => route.fulfill({ json: { items: [], inside: [{ node, snippet: 'MARKET Çilek reçeli 89,90 TL <b>' }] } }));
	await page.route(`**/api/v1/nodes/${node.id}/details`, (route) => route.fulfill({ json: { width: 1, height: 1, text } }));

	await page.goto('/search?q=receli');
	const inside = page.getByRole('region', { name: 'Inside files' });
	await expect(inside.getByText('MARKET Çilek reçeli 89,90 TL <b>')).toBeVisible();
	await expect(inside.locator('img')).toBeVisible(); // its picture, not a sign for one
	await page.unroute('**/api/v1/search?**');

	await page.goto('/type/media');
	await page.getByRole('button', { name: 'IMG_4417.png' }).first().click();
	await page.keyboard.press('i');
	const box = page.locator('[data-photo-text]');
	await expect(box.getByText('Çilek reçeli 89,90 TL <b>')).toBeVisible();
	await box.getByRole('button', { name: 'Copy' }).click();
	expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(text);
});

test('the administrator turns it on and off, and sees how far it is', async ({ page }) => {
	await signIn(page);
	await page.goto('/admin#photos');
	const card = page.getByRole('region', { name: 'Text in photos' });
	await expect(card.getByText('Everything is read on this server')).toBeVisible();
	await card.getByRole('button', { name: 'Turn on' }).click();
	await expect(card.getByRole('button', { name: 'Turn off' })).toBeVisible();
	expect((await (await page.request.get('/api/v1/admin/photo-text')).json()).on).toBe(true);

	await page.route('**/api/v1/admin/photo-text', (route) => (route.request().method() === 'GET' ? route.fulfill({ json: { available: true, on: true, read: 1200, photos: 4800 } }) : route.fallback()));
	await page.reload();
	await expect(card.getByText('Photos read for text: 1,200 of 4,800')).toBeVisible();
	await page.unroute('**/api/v1/admin/photo-text');
	await card.getByRole('button', { name: 'Turn off' }).click();
	await expect(card.getByRole('button', { name: 'Turn on' })).toBeVisible();
	expect((await (await page.request.get('/api/v1/admin/photo-text')).json()).on).toBe(false);
});

// ADR 0082: anyone, for their own photos; asked first, as what was found goes.
test('one chooses what is looked for in one\'s own photos', async ({ page }) => {
	await signIn(page);
	const kept = async () => (await page.request.get('/api/v1/me/photo-reading')).json();
	await page.goto('/settings#photos');
	const text = page.getByRole('checkbox', { name: /^Text in photos/ });
	const people = page.getByRole('checkbox', { name: /^People in photos/ });
	await expect(text).toBeChecked();
	await expect(people).toBeChecked();
	await expect(page.getByText('The administrator has not turned this on.')).toHaveCount(2);

	await text.click();
	const asked = page.getByRole('dialog', { name: 'Turn off Text in photos?' });
	await asked.getByRole('button', { name: 'Cancel' }).click();
	await expect(text).toBeChecked();
	expect((await kept()).texts.on).toBe(true);
	await text.click();
	await asked.getByRole('button', { name: 'Turn off' }).click();
	await expect(text).not.toBeChecked();
	await expect(text).toBeEnabled();
	expect(await kept()).toMatchObject({ texts: { on: false }, people: { on: true } });

	await page.reload();
	await expect(text).not.toBeChecked();
	await expect(people).toBeChecked();
	await text.click(); // on again without a question
	await expect.poll(async () => (await kept()).texts.on).toBe(true);
	// What the server refuses is not shown as done.
	await page.route('**/api/v1/me/photo-reading', (route) => (route.request().method() === 'PUT' ? route.fulfill({ status: 500, json: { error: { code: 'internal', message: 'no' } } }) : route.fallback()));
	await people.click();
	await page.getByRole('button', { name: 'Turn off', exact: true }).click();
	await expect(people).toBeEnabled();
	await expect(people).toBeChecked();
	await page.unroute('**/api/v1/me/photo-reading');
});

// The owner, 2026-12-23: "it searches by name only". Reading was off, and the search did not say so.
test('the search says to the administrator that the words in photos are not read yet', async ({ page }) => {
	await signIn(page);
	await page.goto('/search?q=receipt');
	const line = page.locator('[data-photo-words]');
	await expect(line).toContainText('Words in photos are not read yet.');
	await line.getByRole('link', { name: 'Turn on' }).click();
	await expect(page.getByRole('region', { name: 'Text in photos' })).toBeVisible();
	for (const [read, said] of [[1200, true], [4800, false]] as const) {
		await page.route('**/api/v1/admin/photo-text', (route) => route.fulfill({ json: { available: true, on: true, read, photos: 4800 } }));
		await page.goto('/search?q=receipt');
		await expect(page.getByText('Nothing found')).toBeVisible();
		if (said) await expect(line).toContainText('Reading the words in photos: 1,200 of 4,800');
		else await expect(line).toHaveCount(0);
		await page.unroute('**/api/v1/admin/photo-text');
	}
});
