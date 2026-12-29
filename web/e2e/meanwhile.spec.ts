import { bothHalves, expect, goOnWith, test, type Page, type SignedIn } from './test.ts';
import { signedIn } from './helpers.ts';

/* What was asked for before one went on, and answers late, leaves alone what one is at now; and what failed is not said to be done. */

const account = { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' };
const tag = Date.now().toString(36); // a test that fails begins this file anew, on the same server
let was: SignedIn;

test.beforeAll(async ({ browser }) => {
	const setup = await browser.newPage();
	try {
		await setup.request.post('/api/v1/setup', { data: account });
		await signedIn(setup.request, account);
		was = await bothHalves(setup.context());
	} finally {
		await setup.close();
	}
});

test.beforeEach(async ({ page }) => {
	await goOnWith(page.context(), was);
});

async function folder(page: Page, name: string, parent?: string) {
	const me = await (await page.request.get('/api/v1/me')).json();
	const response = await page.request.post(`/api/v1/nodes/${parent ?? me.root_id}/children`, { data: { name, kind: 'dir' } });
	expect(response.ok()).toBeTruthy();
	return response.json() as Promise<{ id: string; name: string; rev: number }>;
}

async function album(page: Page, name: string) {
	const response = await page.request.post('/api/v1/albums', { data: { name } });
	expect(response.ok()).toBeTruthy();
	const made = (await response.json()) as { id: string; name: string };
	albums.push(made.id);
	return made;
}
const albums: string[] = [];
// Other files of tests count the albums there are.
test.afterAll(async ({ browser }) => {
	const page = await browser.newPage();
	await goOnWith(page.context(), was);
	for (const id of albums) await page.request.delete(`/api/v1/albums/${id}`);
	await page.close();
});

test('a slow folder create does not change the place currently chosen in the picker', async ({ page }) => {
	const source = await folder(page, `Picker source ${tag}`);
	const alpha = await folder(page, `Picker alpha ${tag}`);
	const beta = await folder(page, `Picker beta ${tag}`);
	let release!: () => void;
	let started!: () => void;
	const held = new Promise<void>((resolve) => (release = resolve));
	const creating = new Promise<void>((resolve) => (started = resolve));
	await page.route(`**/api/v1/nodes/${alpha.id}/children`, async (route) => {
		if (route.request().method() === 'POST' && route.request().postDataJSON()?.name === `Slow folder ${tag}`) {
			started();
			await held;
		}
		await route.continue();
	});

	await page.goto('/');
	const sourceRow = page.getByRole('row').filter({ hasText: source.name });
	await sourceRow.getByRole('button', { name: /More actions/ }).click();
	await page.getByRole('menuitem', { name: 'Move to…' }).click();
	const picker = page.getByRole('dialog', { name: 'Move to…' });
	const list = picker.getByRole('list', { name: 'Folders' });
	await list.getByRole('button', { name: alpha.name }).click();
	await picker.getByRole('button', { name: 'New folder' }).click();
	await picker.getByRole('textbox', { name: 'Folder name' }).fill(`Slow folder ${tag}`);
	await picker.getByRole('button', { name: 'Create', exact: true }).click();
	await creating;

	try {
		const path = picker.getByRole('navigation', { name: 'Breadcrumb' });
		await path.getByRole('button', { name: 'My files' }).click();
		await list.getByRole('button', { name: beta.name }).click();
		await expect(path.locator('[aria-current="page"]')).toHaveText(beta.name);
	} finally {
		release();
	}
	await expect(picker.getByRole('navigation', { name: 'Breadcrumb' }).locator('[aria-current="page"]')).toHaveText(beta.name);
});

test('a failed load for an album left behind does not send the current album back to the list', async ({ page }) => {
	const old = await album(page, `Slow album ${tag}`);
	const current = await album(page, `Current album ${tag}`);
	let release!: () => void;
	let started!: () => void;
	const held = new Promise<void>((resolve) => (release = resolve));
	const loadingOld = new Promise<void>((resolve) => (started = resolve));
	await page.route('**/api/v1/albums/**', async (route) => {
		const url = new URL(route.request().url());
		if (route.request().method() === 'GET' && url.pathname === `/api/v1/albums/${old.id}`) {
			started();
			await held;
			return route.fulfill({ status: 404, json: { error: { code: 'not_found', message: 'album not found' } } });
		}
		await route.continue();
	});

	await page.goto('/albums');
	await page.locator(`[data-album="${old.id}"]`).click();
	await loadingOld;
	try {
		await page.locator('a[href="/albums"]').first().click();
		await page.locator(`[data-album="${current.id}"]`).click();
		await expect(page.locator('h1')).toHaveText(current.name);
	} finally {
		release();
	}
	await page.waitForTimeout(700); // its answer is there
	await expect(page).toHaveURL(new RegExp(`/albums/${current.id}$`));
});

test('a failed permanent delete does not say it is done', async ({ page }) => {
	const target = await folder(page, `Still in trash ${tag}`);
	const trashed = await page.request.post('/api/v1/nodes/trash', { data: { items: [{ id: target.id, rev: target.rev }] } });
	expect(trashed.ok()).toBeTruthy();
	await page.route('**/api/v1/trash/purge', (route) =>
		route.fulfill({ status: 500, json: { error: { code: 'internal', message: 'purge failed' } } })
	);

	await page.goto('/trash');
	const row = page.getByRole('row').filter({ hasText: target.name });
	await row.click({ button: 'right' });
	await page.getByRole('menuitem', { name: 'Delete forever' }).click();
	await page.getByRole('dialog', { name: 'Delete forever?' }).getByRole('button', { name: 'Delete forever' }).click();
	await expect(page.getByRole('alert')).toContainText('purge failed');
	await page.waitForTimeout(700);
	expect(await page.locator('[data-kind="success"]').count()).toBe(0);
	await expect(row).toBeVisible();
});

test('an old search answer does not end the loading state of a newer search', async ({ page }) => {
	let releaseOld!: () => void;
	let releaseNew!: () => void;
	let oldStarted!: () => void;
	let newStarted!: () => void;
	const oldHeld = new Promise<void>((resolve) => (releaseOld = resolve));
	const newHeld = new Promise<void>((resolve) => (releaseNew = resolve));
	const oldRequest = new Promise<void>((resolve) => (oldStarted = resolve));
	const newRequest = new Promise<void>((resolve) => (newStarted = resolve));
	await page.route('**/api/v1/search?**', async (route) => {
		const q = new URL(route.request().url()).searchParams.get('q');
		if (q === 'old') {
			oldStarted();
			await oldHeld;
		} else if (q === 'new') {
			newStarted();
			await newHeld;
		}
		await route.fulfill({ json: { items: [], inside: [] } });
	});

	await page.goto('/search?q=old');
	await oldRequest;
	await page.getByPlaceholder('Search in KeptBox').fill('new');
	await expect(page).toHaveURL(/\/search\?q=new$/);
	await newRequest;
	let emptyWhileWaiting = false;
	try {
		releaseOld();
		await page.waitForTimeout(100);
		emptyWhileWaiting = await page.getByText('Nothing found').isVisible();
	} finally {
		releaseNew();
	}
	expect(emptyWhileWaiting).toBe(false);
});
