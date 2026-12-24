import { expect, test, type Page } from '@playwright/test';

// With a mouse, the list works like a file manager. Runs after drive.spec.ts.
test.describe.configure({ mode: 'serial' });

const account = { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' };
let page: Page;
let folder: string;

const row = (name: string) => page.getByRole('row').filter({ has: page.getByText(name, { exact: true }) });
const chosen = () => page.locator('[role=row][aria-selected=true], [role=gridcell][aria-selected=true]');

test.beforeAll(async ({ browser }) => {
	page = await browser.newPage();
	await page.request.post('/api/v1/setup', { data: account }); // refused once set up
	await page.request.post('/api/v1/auth/login', { data: { login: account.username, password: account.password } });
	const me = await (await page.request.get('/api/v1/me')).json();
	folder = (await (await page.request.post(`/api/v1/nodes/${me.root_id}/children`, { data: { name: `Desk ${Date.now()}`, kind: 'dir' } })).json()).id;
	for (const name of ['Inbox', 'Shelf']) await page.request.post(`/api/v1/nodes/${folder}/children`, { data: { name, kind: 'dir' } });
	await page.goto(`/folder/${folder}`);
	await page.locator('input[type=file][multiple]:not([accept])').setInputFiles(['a', 'b', 'c', 'd', 'e'].map((n) => ({ name: `${n}.txt`, mimeType: 'text/plain', buffer: Buffer.from(n) })));
	await expect(row('e.txt')).toBeVisible();
	await page.getByLabel('Uploads').getByRole('button', { name: 'Close', exact: true }).click();
});

test.afterAll(() => page.close());

async function drag(from: { x: number; y: number }, to: { x: number; y: number }, modifiers: ('Control')[] = []) {
	for (const m of modifiers) await page.keyboard.down(m);
	await page.mouse.move(from.x, from.y);
	await page.mouse.down();
	await page.mouse.move((from.x + to.x) / 2, (from.y + to.y) / 2, { steps: 4 });
	await page.mouse.move(to.x, to.y, { steps: 4 });
}

async function drop(modifiers: ('Control')[] = []) {
	await page.mouse.up();
	for (const m of modifiers) await page.keyboard.up(m);
}

const middle = async (name: string) => {
	const item = row(name);
	const b = (await item.boundingBox())!;
	const menu = (await item.getByRole('button', { name: /More actions for/ }).boundingBox())!;
	// Start in the blank space beside the menu's larger target (2026-12-20, the owner).
	return { left: b.x, right: b.x + b.width, besideMenu: menu.x - 8, y: b.y + b.height / 2 };
};

// A click on nothing: the blank space under the last row. With 60 px rows the list runs past the window, so it
// is scrolled to first (2026-12-20, the owner).
async function clickNothing() {
	const a = await middle('a.txt');
	await page.mouse.move(a.right - 100, a.y);
	await page.mouse.wheel(0, 10000);
	await expect.poll(async () => (await page.getByRole('row').last().boundingBox())!.y).toBeLessThan(700);
	const last = (await page.getByRole('row').last().boundingBox())!;
	await page.mouse.click(last.x + last.width - 100, last.y + last.height + 40);
	await page.mouse.wheel(0, -10000);
}

test('a box drawn from beside the names selects what it touches', async () => {
	const b = await middle('b.txt'), d = await middle('d.txt');
	await drag({ x: b.besideMenu, y: b.y }, { x: b.right - 200, y: d.y });
	await expect(page.getByTestId('selection-box')).toBeVisible();
	await drop();
	await expect(page.getByTestId('selection-box')).toHaveCount(0);
	await expect(chosen()).toHaveCount(3);
	await expect(row('c.txt')).toHaveAttribute('aria-selected', 'true');
	await expect(row('a.txt')).toHaveAttribute('aria-selected', 'false');
	await expect(page).toHaveURL(new RegExp(folder)); // and opened nothing
	expect((await middle('b.txt')).y).toBe(b.y); // nothing moved under the mouse
});

test('with Ctrl a box adds, and a click on nothing lets go', async () => {
	const a = await middle('a.txt');
	await drag({ x: a.besideMenu, y: a.y - 8 }, { x: a.right - 200, y: a.y + 8 }, ['Control']);
	await drop(['Control']);
	await expect(chosen()).toHaveCount(4);

	await clickNothing();
	await expect(chosen()).toHaveCount(0);
});

test('Shift-click chooses everything between, on the row or on its checkbox (K1108)', async () => {
	await row('a.txt').getByText('a.txt', { exact: true }).click({ modifiers: ['Control'] });
	await row('d.txt').getByText('d.txt', { exact: true }).click({ modifiers: ['Shift'] });
	await expect(chosen()).toHaveCount(4);
	await expect(row('e.txt')).toHaveAttribute('aria-selected', 'false');
	// Its checkbox too: from the last one chosen down to e.
	await row('e.txt').getByRole('checkbox').click({ modifiers: ['Shift'] });
	await expect(chosen()).toHaveCount(5);
	await clickNothing();
	await expect(chosen()).toHaveCount(0);
});

test('Escape puts the selection back', async () => {
	const b = await middle('b.txt'), d = await middle('d.txt');
	await drag({ x: b.besideMenu, y: b.y }, { x: b.right - 200, y: d.y });
	await expect(chosen()).toHaveCount(3);
	await page.keyboard.press('Escape');
	await expect(page.getByTestId('selection-box')).toHaveCount(0);
	await page.mouse.up();
	await expect(chosen()).toHaveCount(0);
});

test('dragging a file onto a folder moves it', async () => {
	const c = await middle('c.txt'), inbox = await middle('Inbox');
	await drag({ x: c.left + 90, y: c.y }, { x: inbox.left + 90, y: inbox.y });
	await expect(row('Inbox')).toHaveClass(/kb-drop/);
	await drop();
	await expect(page.getByText('Moved 1 items')).toBeVisible();
	await expect(row('c.txt')).toHaveCount(0);
	await row('Inbox').click();
	await expect(row('c.txt')).toBeVisible();
	await page.goBack();
	await expect(row('Inbox')).toBeVisible();
});

test('a selection moves together, and a folder cannot go into itself', async () => {
	await row('a.txt').click({ modifiers: ['Control'] });
	await row('b.txt').click({ modifiers: ['Control'] });
	await row('Shelf').click({ modifiers: ['Control'] });
	const a = await middle('a.txt'), shelf = await middle('Shelf');
	await drag({ x: a.left + 90, y: a.y }, { x: shelf.left + 90, y: shelf.y });
	await expect(row('Shelf')).not.toHaveClass(/kb-drop/); // it is part of what moves
	await page.keyboard.press('Escape');
	await page.mouse.up();
	await expect(row('a.txt')).toBeVisible();

	await row('Shelf').click({ modifiers: ['Control'] }); // out of the selection
	const inbox = await middle('Inbox');
	const b = await middle('b.txt');
	await drag({ x: b.left + 90, y: b.y }, { x: shelf.left + 90, y: shelf.y });
	await expect(row('Shelf')).toHaveClass(/kb-drop/);
	await drop();
	await expect(row('a.txt')).toHaveCount(0);
	await expect(row('b.txt')).toHaveCount(0);
	await expect(row('Inbox')).toBeVisible();
	expect(inbox.y).toBeGreaterThan(0);
	await expect(chosen()).toHaveCount(0);
});

test('a file goes up through the path at the top', async () => {
	await row('Shelf').click();
	await expect(row('a.txt')).toBeVisible();
	const a = await middle('a.txt');
	const crumb = (await page.getByRole('navigation', { name: 'Breadcrumb' }).getByRole('link').last().boundingBox())!;
	await drag({ x: a.left + 90, y: a.y }, { x: crumb.x + crumb.width / 2, y: crumb.y + crumb.height / 2 });
	await drop();
	await expect(row('a.txt')).toHaveCount(0);
	await page.goBack();
	await expect(row('a.txt')).toBeVisible();
});

test('a plain click still opens, and in a grid a box works too', async () => {
	await row('Inbox').click();
	await expect(row('c.txt')).toBeVisible();
	await page.goBack();
	await page.getByRole('button', { name: 'Grid view' }).click();
	const first = (await page.getByRole('gridcell').first().boundingBox())!;
	const last = (await page.getByRole('gridcell').last().boundingBox())!;
	await drag({ x: first.x - 6, y: first.y - 6 }, { x: last.x + last.width + 6, y: last.y + last.height + 6 });
	await drop();
	await expect(chosen()).toHaveCount(await page.getByRole('gridcell').count());
	await page.getByRole('button', { name: 'Clear selection' }).click();
	await page.getByRole('button', { name: 'List view' }).click();
});
