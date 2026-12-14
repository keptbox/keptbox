import { expect, test, type Page } from '@playwright/test';
import { paced } from '../src/lib/events.ts';
import { allTaken, newestFirst } from '../src/lib/pages.ts';

// Every list opens at once and goes on as one scrolls (ADR 0052).
test.describe.configure({ mode: 'serial' });

const item = (id: string, when: number) => ({ id, mtime: when });

test('what is older than the last of a list still coming waits, so that nothing is put in above', () => {
	const photos = [item('a', 100), item('b', 50)], videos = [item('v', 70), item('w', 10)];
	const ids = (p: boolean, v: boolean) => newestFirst([{ items: photos, more: p }, { items: videos, more: v }]).map((n) => n.id).join('');
	expect(ids(true, true)).toBe('avb');
	expect(ids(false, true)).toBe('avbw');
	expect(ids(false, false)).toBe('avbw');
	expect(newestFirst([{ items: photos, more: true }, { items: [], more: true }])).toEqual([]);
});

test('all of a library in parts: the first small, drawn when it has doubled, each once', async () => {
	const asked: number[] = [], drawn: number[] = [];
	const all = await allTaken(['images'], async (_, offset, limit) => {
		asked.push(limit);
		const from = offset ? offset - 1 : 0, to = Math.min(from + limit, 5000); // one arrived meanwhile
		return { items: Array.from({ length: to - from }, (_, i) => item(`p${from + i}`, 1e6 - from - i)), more: to < 5000 };
	}, (some) => drawn.push(some.length));
	expect(asked.slice(0, 2)).toEqual([300, 1000]);
	expect(drawn).toEqual([300, 1299, 3297]);
	expect(new Set(all!.map((n) => n.id)).size).toBe(5000);
});

test('a page that loads again for each change does so one at a time, and rests in between', async () => {
	let at = 0, most = 0, runs = 0;
	const go = paced(async () => {
		most = Math.max(most, ++at);
		runs++;
		await new Promise((r) => setTimeout(r, 20));
		at--;
	}, () => true, () => 60);
	for (let i = 0; i < 20; i++) {
		go();
		await new Promise((r) => setTimeout(r, 10));
	}
	expect(most).toBe(1);
	expect(runs).toBeLessThanOrEqual(4);
	await new Promise((r) => setTimeout(r, 200));
	const after = runs;
	await go();
	expect(runs).toBe(after + 1);
});

const account = { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' };
let page: Page, root = '';

test.beforeAll(async ({ browser }) => {
	page = await browser.newPage();
	await page.request.post('/api/v1/setup', { data: account }); // refused once set up
	await page.request.post('/api/v1/auth/login', { data: { login: account.username, password: account.password } });
	root = (await (await page.request.get('/api/v1/me')).json()).root_id;
});
test.afterAll(() => page.close());

const pixel = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64');

/** A library of [count] photos, or files of another kind, answered here: the server's own lists are tested there. */
async function library(count: () => number, ext = 'jpg') {
	const asked: URL[] = [], sizes = new Set<string>();
	const day = 24 * 3600 * 1000, now = Date.UTC(2026, 5, 1);
	await page.route('**/api/v1/files?*', async (r) => {
		const url = new URL(r.request().url());
		asked.push(url);
		const offset = Number(url.searchParams.get('offset') ?? 0), limit = Number(url.searchParams.get('limit') ?? 1000);
		const total = url.searchParams.get('type') === 'videos' ? 0 : count();
		const items = [];
		// The newest has the highest number, so that one that arrives goes in front.
		for (let i = offset; i < Math.min(offset + limit, total); i++) {
			const n = total - 1 - i;
			items.push({ id: `many-${n}`, parent_id: root, owner_id: 'x', name: `many ${n}.${ext}`, kind: 'file', size: 1000 + n, mime: ext === 'jpg' ? 'image/jpeg' : 'application/pdf', rev: 1, mtime: now + n * (day / 10), created_at: now });
		}
		await r.fulfill({ json: { items, more: offset + limit < total } });
	});
	await page.route('**/api/v1/nodes/many-*/thumbnail?*', async (r) => {
		sizes.add(new URL(r.request().url()).searchParams.get('size')!);
		await r.fulfill({ contentType: 'image/png', body: pixel });
	});
	return { asked, sizes };
}

test('Photos stays where one is while files arrive, and asks for the pictures the server has ready', async () => {
	let count = 3000;
	const { asked, sizes } = await library(() => count);
	await page.goto('/type/media');
	await expect(page.locator('[data-node="many-2999"]')).toBeVisible();
	const main = page.locator('main');
	for (let i = 0; i < 6; i++) {
		await main.evaluate((el) => el.scrollBy(0, 2500));
		await page.waitForTimeout(60);
	}
	const at = await main.evaluate((el) => el.scrollTop);
	expect(at).toBeGreaterThan(8000);
	// A phone sends one: the list loads again behind what is shown.
	const before = asked.length;
	count++;
	expect((await page.request.post(`/api/v1/nodes/${root}/children`, { data: { name: `arrived ${Date.now()}`, kind: 'dir' } })).ok()).toBe(true);
	await expect.poll(() => asked.length).toBeGreaterThan(before);
	await expect(page.locator('[data-node="many-3000"]')).toBeAttached();
	expect(Math.abs((await main.evaluate((el) => el.scrollTop)) - at)).toBeLessThan(400);
	expect([...sizes].filter((s) => s !== '256' && s !== '768')).toEqual([]);
	expect(sizes.size).toBeGreaterThan(0);
	await page.unrouteAll();
});

test('the clean-up list goes on past its first part as one scrolls', async () => {
	const { asked } = await library(() => 1500, 'pdf');
	await page.goto('/storage');
	await expect(page.getByText('many 1499').first()).toBeVisible();
	expect(asked.filter((u) => u.searchParams.get('offset')).length).toBe(0);
	const main = page.locator('main');
	await expect
		.poll(async () => {
			await main.evaluate((el) => el.scrollTo(0, el.scrollHeight));
			return asked.filter((u) => Number(u.searchParams.get('offset')) > 0).length;
		}, { timeout: 15_000 })
		.toBeGreaterThan(0);
	await page.unrouteAll();
});
