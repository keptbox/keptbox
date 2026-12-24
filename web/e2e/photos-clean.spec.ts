import { expect, test, type Page } from '@playwright/test';
import { signedIn } from './helpers.ts';

// Photos to clean up (ADR 0068). What the server finds is told by its own tests (Go), as it looks every few minutes;
// here its answer is given by hand, about files that are really there, and choosing, keeping and the trash are real.
test.describe.configure({ mode: 'serial' });

const account = { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' };
const PNG = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64');

type N = { id: string; name: string; trashed_at?: number };
let page: Page;
const nodes: Record<string, N> = {};
const kept: string[] = [];

test.beforeAll(async ({ browser }) => {
	page = await browser.newPage();
	await page.request.post('/api/v1/setup', { data: account });
	await signedIn(page.request, account);
	const root = (await (await page.request.get('/api/v1/me')).json()).root_id;
	const b64 = (s: string) => Buffer.from(s).toString('base64');
	for (const name of ['c1.png', 'c2.png', 'c3.png', 'c4.png', 'c5.png', 'soft1.png', 'soft2.png']) {
		const body = Buffer.concat([PNG, Buffer.from(name)]);
		const made = await page.request.post('/api/v1/uploads', { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Length': String(body.length), 'Upload-Metadata': `filename ${b64(name)},parent_id ${b64(root)}` } });
		const done = await page.request.patch(made.headers()['location'], { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Offset': '0', 'Content-Type': 'application/offset+octet-stream' }, data: body });
		nodes[name] = await (await page.request.get(`/api/v1/nodes/${done.headers()['kept-node-id']}`)).json();
	}
	const there = async (names: string[]) => {
		const out: N[] = [];
		for (const n of names) {
			const now = await page.request.get(`/api/v1/nodes/${nodes[n].id}`);
			const node = now.ok() ? ((await now.json()) as N) : null;
			if (node && !node.trashed_at && !kept.includes(node.id)) out.push(node);
		}
		return out;
	};
	await page.route(/\/api\/v1\/me\/clean-photos(\?|$)/, async (route) => {
		const kind = new URL(route.request().url()).searchParams.get('kind');
		const groups = [];
		for (const [best, names] of [['c2.png', ['c1.png', 'c2.png', 'c3.png']], ['c4.png', ['c4.png', 'c5.png']]] as const) {
			const items = await there([...names]);
			if (items.length > 1) groups.push({ best: nodes[best].id, items, kept: [] });
		}
		const soft = await there(['soft1.png', 'soft2.png']);
		if (kind === 'similar') return route.fulfill({ json: { groups, total: groups.length, more: false } });
		if (kind) return route.fulfill({ json: { items: kind === 'blurred' ? soft : [], total: 0, more: false } });
		await route.fulfill({ json: { similar: { count: groups.length, bytes: 2_000_000 }, blurred: { count: soft.length, bytes: 1_000_000 }, screenshots: { count: 0, bytes: 0 }, waiting: 12 } });
	});
	await page.route('**/api/v1/me/clean-photos/keep', async (route) => {
		kept.push(...(route.request().postDataJSON() as { ids: string[] }).ids);
		await route.fulfill({ json: { kept: 1 } });
	});
});
test.afterAll(() => page.close());

const box = (name: string) => page.getByRole('checkbox', { name: `Select ${name}` });

test('Storage says how many there are, and leads to them', async () => {
	await page.goto('/storage');
	const section = page.getByRole('region', { name: 'Photos to clean up' });
	await expect(section.getByText('12 photos are still to be looked at')).toBeVisible();
	await expect(section.getByRole('link', { name: /Screenshots/ })).toContainText('Nothing found');
	await section.getByRole('link', { name: /Similar photos/ }).click();
	await expect(page.locator('[data-similar]')).toHaveCount(2);
	await expect(page.getByRole('checkbox', { checked: true })).toHaveCount(0); // nothing is chosen beforehand
});

test('a picture opens while others are chosen, and choosing leaves its size', async () => {
	const picture = page.locator('[data-similar] img').first();
	const before = await picture.boundingBox();
	await box('c1.png').click();
	await expect(box('c1.png')).toBeChecked();
	expect(await picture.boundingBox()).toEqual(before);
	await page.getByRole('button', { name: 'c1.png', exact: true }).click();
	await expect(page.getByRole('dialog')).toBeVisible();
	await page.keyboard.press('Escape');
	await expect(page.getByRole('dialog')).toHaveCount(0);
	await expect(box('c1.png')).toBeChecked();
	await box('c1.png').click();
	await expect(page.getByRole('checkbox', { checked: true })).toHaveCount(0);
});

test('all but the best go to the trash, and Undo brings them back', async () => {
	await page.locator('[data-similar]').first().getByRole('button', { name: 'All but the best' }).click();
	await expect(box('c1.png')).toBeChecked();
	await expect(box('c3.png')).toBeChecked();
	await expect(box('c2.png')).not.toBeChecked();
	await page.getByRole('button', { name: 'Move to trash' }).click();
	await expect(page.locator('[data-similar]')).toHaveCount(1); // one alone is no group
	await expect.poll(async () => (await (await page.request.get(`/api/v1/nodes/${nodes['c2.png'].id}`)).json()).trashed_at ?? null).toBeNull();
	await page.getByRole('button', { name: 'Undo' }).click();
	await expect(page.locator('[data-similar]')).toHaveCount(2);
	await expect(page.getByRole('checkbox', { checked: true })).toHaveCount(0);
});

test('kept ones are not offered again', async () => {
	await page.locator('[data-similar]').nth(1).getByRole('button', { name: 'Keep all' }).click();
	await expect(page.locator('[data-similar]')).toHaveCount(1);
	expect(kept.sort()).toEqual([nodes['c4.png'].id, nodes['c5.png'].id].sort());
	await page.reload();
	await expect(page.locator('[data-similar]')).toHaveCount(1);
});

test('the other lists, and what is chosen does not go along to them', async () => {
	await box('c1.png').click();
	await page.getByRole('link', { name: /Blurred photos/ }).click();
	await expect(page.getByRole('button', { name: 'Move to trash' })).toHaveCount(0);
	await expect(page.getByRole('button', { name: /soft1/ }).first()).toBeVisible();
	await page.getByRole('link', { name: 'Screenshots' }).click();
	await expect(page.getByText('Nothing found')).toBeVisible();
});
