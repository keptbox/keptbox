import { expect, test, type Page } from '@playwright/test';
import { signedIn } from './helpers.ts';

// Moves, copies and deleting for good: something is seen while they go on, and it is said how they ended (ADR 0104).
const account = { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' };

type Item = { id: string; name: string; rev: number };
const b64 = (s: string) => Buffer.from(s).toString('base64');

async function signIn(page: Page) {
	await page.request.post('/api/v1/setup', { data: account }); // refused once set up
	await signedIn(page.request, account);
	return (await (await page.request.get('/api/v1/me')).json()).root_id as string;
}
async function mkdir(page: Page, parent: string, name: string) {
	return (await (await page.request.post(`/api/v1/nodes/${parent}/children`, { data: { name, kind: 'dir' } })).json()).id as string;
}
async function put(page: Page, parent: string, name: string, data = name) {
	const made = await page.request.post('/api/v1/uploads', { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Length': String(data.length), 'Upload-Metadata': `filename ${b64(name)},parent_id ${b64(parent)}` } });
	await page.request.patch(made.headers()['location'], { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Offset': '0', 'Content-Type': 'application/offset+octet-stream' }, data: Buffer.from(data) });
}
const inside = async (page: Page, id: string) => (await (await page.request.get(`/api/v1/nodes/${id}/children`)).json()).items as Item[];
const names = async (page: Page, id: string) => (await inside(page, id)).map((n) => n.name).sort();
const row = (page: Page, name: string) => page.getByRole('main').getByText(name, { exact: true }).first();

/** Has the server go on with what is asked by itself, as with a long one: how far, and the end, are the test's. */
async function long(page: Page, kind: 'move' | 'copy') {
	const work = { id: 'w1', kind, state: 'running', items: 1, parent_id: '', folder: 'Films', went: 0, refused: 0, started_at: Date.now() - 60_000, files: 4, done_files: 1, bytes: 4_000_000_000, done_bytes: 1_000_000_000 };
	const at = { work, answer: {} as Record<string, unknown>, stopped: false, there: true };
	await page.route('**/api/v1/me/work', (r) => r.fulfill({ json: { items: at.there ? [work] : [] } }));
	await page.route('**/api/v1/me/work/w1', (r) => {
		if (r.request().method() !== 'DELETE') return r.fulfill({ json: { work, ...at.answer } });
		Object.assign(work, { state: 'stopped', went: 0 });
		Object.assign(at, { stopped: true, answer: { [kind === 'move' ? 'moved' : 'copied']: [], refused: [] } });
		return r.fulfill({ status: 204 });
	});
	await page.route(`**/api/v1/nodes/${kind}`, (r) => {
		work.parent_id = r.request().postDataJSON().parent_id;
		return r.fulfill({ status: 202, json: { work } });
	});
	return at;
}

/** Takes a file with Ctrl+C or Ctrl+X, opens the folder beside it and pastes it there. */
async function paste(page: Page, from: string, name: string, key: 'c' | 'x', to: string, before = () => {}) {
	await page.goto(`/folder/${from}`);
	await row(page, name).hover();
	await page.getByRole('checkbox', { name: `Select ${name}` }).first().click();
	await page.keyboard.press(`Control+${key}`);
	await row(page, to).click();
	await expect(page.getByRole('main')).toContainText('This folder is empty');
	before();
	await page.keyboard.press('Control+v');
}

test('a move that is over in a moment is said, with Undo', async ({ page }) => {
	const root = await signIn(page);
	const a = await mkdir(page, root, 'Work A'), b = await mkdir(page, a, 'Work B');
	await put(page, a, 'one.txt');
	await paste(page, a, 'one.txt', 'x', 'Work B');
	const said = page.getByText('Moved “one.txt”');
	await expect(said).toBeVisible();
	expect(await names(page, b)).toEqual(['one.txt']);
	await page.getByRole('button', { name: 'Undo' }).click();
	await expect(page.getByText('Undone.')).toBeVisible();
	expect(await names(page, a)).toEqual(['Work B', 'one.txt']);
});

test('a move to another disk is said too, though the item there is a new one', async ({ page }) => {
	const root = await signIn(page);
	const a = await mkdir(page, root, 'Work A2'), b = await mkdir(page, a, 'Work B2');
	await put(page, a, 'film.txt');
	const film = (await inside(page, a)).find((n) => n.name === 'film.txt')!;
	await page.route('**/api/v1/nodes/move', async (r) => {
		const res = await r.fetch();
		const j = await res.json();
		return r.fulfill({ json: { ...j, moved: j.moved.map((n: Item) => ({ ...n, id: '01J00000000000000000000000', was: film.id })) } });
	});
	await paste(page, a, 'film.txt', 'x', 'Work B2');
	await expect(page.getByText('Moved “film.txt”')).toBeVisible();
});

test('a long copy shows how far it is on every page, and its end', async ({ page }) => {
	const root = await signIn(page);
	const a = await mkdir(page, root, 'Work C'), b = await mkdir(page, a, 'Films');
	await put(page, a, 'big.txt');
	const at = await long(page, 'copy');
	at.there = false;
	await paste(page, a, 'big.txt', 'c', 'Films', () => (at.there = true));
	const tray = page.locator('[data-work=copy]');
	await expect(tray).toContainText('Copying to “Films”');
	await expect(tray).toContainText('1 item · 954 MB of 3.7 GB · 3 min left');
	await expect(tray.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '25');
	at.work.done_bytes = 3_000_000_000;
	await expect(tray.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '75');
	// Another page, and the site opened anew: it is still there.
	await page.goto('/trash');
	await expect(tray).toContainText('Copying to “Films”');
	Object.assign(at.work, { state: 'done', went: 1 });
	await expect(tray).toHaveCount(0);
	await expect(page.getByText('Copied 1 item')).toBeVisible();
});

test('one that ended while no page was open is said when the site is opened again, once', async ({ page }) => {
	const root = await signIn(page);
	const a = await mkdir(page, root, 'Work L');
	await mkdir(page, a, 'Films');
	await put(page, a, 'big.txt');
	const at = await long(page, 'copy');
	at.there = false;
	await paste(page, a, 'big.txt', 'c', 'Films', () => (at.there = true));
	await expect(page.locator('[data-work=copy]')).toBeVisible();
	await page.goto('about:blank');
	Object.assign(at.work, { state: 'done', went: 1 });
	await page.goto('/trash');
	await expect(page.getByText('Copied 1 item')).toBeVisible();
	const asked = page.waitForResponse('**/api/v1/me/work');
	await page.reload();
	await asked;
	await expect(page.getByRole('main')).toBeVisible();
	await page.waitForTimeout(500);
	await expect(page.getByText('Copied 1 item')).toHaveCount(0);
});

test('photos the phone has put in order are seen here too, and how many went', async ({ page }) => {
	await signIn(page);
	const work = { id: 'w1', kind: 'arrange', state: 'running', items: 2, parent_id: 'x', folder: 'Photos', went: 0, refused: 0, started_at: Date.now() - 60_000, files: 1200, done_files: 300, bytes: 0, done_bytes: 0 };
	await page.route('**/api/v1/me/work', (r) => r.fulfill({ json: { items: [work] } }));
	await page.goto('/trash');
	const tray = page.locator('[data-work=arrange]');
	await expect(tray).toContainText('Putting photos in order in “Photos”');
	await expect(tray).toContainText('300 of 1,200');
	Object.assign(work, { state: 'done', went: 1200 });
	await expect(tray).toHaveCount(0);
	await expect(page.getByText('1,200 photos are in their new folders')).toBeVisible();
});

test('a long move can be stopped, and what had not gone is said', async ({ page }) => {
	const root = await signIn(page);
	const a = await mkdir(page, root, 'Work D'), b = await mkdir(page, a, 'Work E');
	await put(page, a, 'slow.txt');
	const at = await long(page, 'move');
	at.there = false;
	await paste(page, a, 'slow.txt', 'x', 'Work E', () => (at.there = true));
	await page.locator('[data-work=move]').getByRole('button', { name: 'Stop' }).click();
	await expect(page.getByText('Stopped: 0 of 1 moved. The rest is where it was.')).toBeVisible();
	await expect(page.locator('[data-work]')).toHaveCount(0);
	expect(at.stopped).toBe(true);
});

test('a server started again in the middle is said', async ({ page }) => {
	const root = await signIn(page);
	const a = await mkdir(page, root, 'Work F'), b = await mkdir(page, a, 'Work G');
	await put(page, a, 'cut.txt');
	const at = await long(page, 'copy');
	at.there = false;
	await paste(page, a, 'cut.txt', 'c', 'Work G', () => (at.there = true));
	await expect(page.locator('[data-work]')).toBeVisible();
	at.there = false;
	await expect(page.getByText('Not finished: the server was started again.')).toBeVisible();
	await expect(page.locator('[data-work]')).toHaveCount(0);
});

test('Shift+Delete deletes for good, once asked, and Delete goes to the trash with Undo', async ({ page }) => {
	const root = await signIn(page);
	const a = await mkdir(page, root, 'Work H');
	for (const n of ['keep.txt', 'bin.txt', 'gone.txt']) await put(page, a, n, `${n} of its own`);
	await page.goto(`/folder/${a}`);
	const choose = async (name: string) => {
		await row(page, name).hover();
		await page.getByRole('checkbox', { name: `Select ${name}` }).first().click();
	};
	await choose('gone.txt');
	await page.keyboard.press('Shift+Delete');
	const sure = page.getByRole('dialog', { name: 'Delete forever?' });
	await expect(sure).toContainText('“gone.txt” will be deleted permanently.');
	await page.keyboard.press('Escape');
	await expect(sure).toHaveCount(0);
	expect(await names(page, a)).toHaveLength(3); // asked, and answered no
	await page.keyboard.press('Shift+Delete');
	await sure.getByRole('button', { name: 'Delete forever' }).click();
	await expect(row(page, 'gone.txt')).toHaveCount(0);
	await expect(page.getByText(/ freed$/)).toBeVisible();
	expect(await names(page, a)).toEqual(['bin.txt', 'keep.txt']);
	const trash = async () => ((await (await page.request.get('/api/v1/trash')).json()).items as Item[]).map((n) => n.name);
	expect(await trash()).not.toContain('gone.txt');
	await choose('bin.txt');
	await page.keyboard.press('Delete');
	await expect(page.getByText('Moved “bin.txt” to the trash')).toBeVisible();
	expect(await trash()).toContain('bin.txt');
	await page.getByRole('button', { name: 'Undo' }).click();
	await expect(row(page, 'bin.txt')).toBeVisible();
	expect(await names(page, a)).toEqual(['bin.txt', 'keep.txt']);
});

test('what is deleted for good is off the screen at once, and back when the server refuses', async ({ page }) => {
	const root = await signIn(page);
	const a = await mkdir(page, root, 'Work I');
	await put(page, a, 'slowly.txt');
	await page.goto(`/folder/${a}`);
	let answer = () => {};
	const waits = new Promise<void>((go) => (answer = go));
	await page.route('**/api/v1/nodes/trash', async (r) => {
		await waits;
		return r.fulfill({ status: 500, json: { error: { code: 'internal', message: 'internal server error' } } });
	});
	await row(page, 'slowly.txt').hover();
	await page.getByRole('checkbox', { name: 'Select slowly.txt' }).first().click();
	await page.keyboard.press('Shift+Delete');
	await page.getByRole('dialog', { name: 'Delete forever?' }).getByRole('button', { name: 'Delete forever' }).click();
	await expect(row(page, 'slowly.txt')).toHaveCount(0); // the server has not even answered
	answer();
	await expect(row(page, 'slowly.txt')).toBeVisible();
	expect(await names(page, a)).toEqual(['slowly.txt']);
});
