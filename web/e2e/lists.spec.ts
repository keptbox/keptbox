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
	// What is on screen is still what was there, and the one that arrived is at the top.
	await page.waitForTimeout(500);
	expect(Math.abs((await main.evaluate((el) => el.scrollTop)) - at)).toBeLessThan(400);
	await main.evaluate((el) => el.scrollTo(0, 0));
	await expect(page.locator('[data-node="many-3000"]')).toBeVisible();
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

test('the header of a photo stays; only a film that plays puts it away', async () => {
	await library(() => 1);
	await page.goto('/type/media');
	const row = page.locator('[data-node="many-0"]');
	await expect(row).toBeVisible();
	await page.clock.install();
	await page.clock.pauseAt(await page.evaluate(() => Date.now() + 500));
	await row.dispatchEvent('click', { detail: 1 });
	const viewer = page.getByRole('dialog');
	const header = viewer.locator('header').filter({ has: page.getByRole('button', { name: 'Close preview' }) });
	await expect(header).toBeVisible();
	await page.clock.runFor(10_000);
	await expect(header).not.toHaveClass(/opacity-0/); // the owner, 2026-12-22
	await page.clock.resume();
	await page.unrouteAll();
});

// 2026-12-23, the owner: at every visit My files fetched the folders' sizes again and put the list in order again
// before the eyes.
test('by size, a folder keeps the size and the place it had until the next visit', async () => {
	const make = async (parent_id: string, name: string) => (await (await page.request.post(`/api/v1/nodes/${parent_id}/children`, { data: { name, kind: 'dir' } })).json()).id as string;
	const box = await make(root, 'Sizes'), alps = await make(box, 'Alps'), beach = await make(box, 'Beach');
	let last: Record<string, number> = { [alps]: 100, [beach]: 50 };
	let tell = () => {};
	let counted = new Promise<void>((r) => (tell = r));
	await page.route(`**/api/v1/nodes/${box}/children*`, async (r) => {
		const got = await r.fetch();
		const j = await got.json();
		await r.fulfill({ response: got, json: { ...j, items: j.items.map((n: { id: string }) => ({ ...n, size: last[n.id], size_old: true })) } });
	});
	await page.route(`**/api/v1/nodes/${box}/folder-sizes`, async (r) => {
		await counted;
		last = { [alps]: 10, [beach]: 500 };
		await r.fulfill({ json: { sizes: last } });
	});
	await page.addInitScript(() => {
		localStorage.setItem('kept-sort-key', 'size');
		localStorage.setItem('kept-sort-descending', 'true');
		localStorage.setItem('kept-view', 'list');
	});
	const rows = page.getByRole('row').filter({ hasText: /Alps|Beach/ });
	await page.goto(`/folder/${box}`);
	await expect(rows.first()).toContainText('Alps');
	await expect(rows.first()).toContainText('100 B');
	tell();
	await expect(rows.filter({ hasText: 'Beach' })).toContainText('500 B');
	await expect(rows.first()).toContainText('Alps'); // nothing changes places before the eyes
	counted = new Promise<void>((r) => (tell = r));
	await page.reload();
	await expect(rows.first()).toContainText('Beach');
	await expect(rows.first()).toContainText('500 B');
	tell();
	await page.unrouteAll({ behavior: 'ignoreErrors' });
});

// 2026-12-23, the owner: while folders were being deleted the sizes were worked out without end. Each change loads
// the list again, and an answer that came after that was thrown away and asked for anew.
test('a size worked out while the list loads again and again is shown, and asked for once at a time', async () => {
	const make = async (parent_id: string, name: string) => (await (await page.request.post(`/api/v1/nodes/${parent_id}/children`, { data: { name, kind: 'dir' } })).json()).id as string;
	const box = await make(root, 'Sizes under way'), alps = await make(box, 'Glacier');
	let asked = 0, open = 0, most = 0, listed = 0;
	await page.route(`**/api/v1/nodes/${box}/children*`, async (r) => {
		if (r.request().method() !== 'GET') return r.continue();
		listed++;
		const got = await r.fetch();
		const j = await got.json();
		await r.fulfill({ response: got, json: { ...j, items: j.items.map((n: object) => ({ ...n, size: -1 })) } });
	});
	await page.route(`**/api/v1/nodes/${box}/folder-sizes`, async (r) => {
		asked++;
		most = Math.max(most, ++open);
		await new Promise((done) => setTimeout(done, 2500));
		open--;
		await r.fulfill({ json: { sizes: { [alps]: 700 } } });
	});
	await page.goto(`/folder/${box}`);
	const row = page.getByRole('row').filter({ hasText: 'Glacier' });
	await expect(row).toContainText('…');
	let going = true;
	const changes = (async () => {
		for (let n = 0; going; n++) {
			await make(box, `new ${n}`);
			await new Promise((r) => setTimeout(r, 500));
		}
	})();
	await expect.poll(() => listed).toBeGreaterThan(2);
	await expect(row).toContainText('700 B', { timeout: 4000 });
	going = false;
	await changes;
	expect(most).toBe(1);
	expect(asked).toBeLessThan(listed);
	await page.unrouteAll({ behavior: 'ignoreErrors' });
});

// The owner, 2026-12-23: the storage page was empty for four seconds, then there at once.
test('a page on its way says so at once, in the shape of what is coming, whichever page it is', async () => {
	const held: (() => void)[] = [];
	let holding = true;
	await page.route('**/api/v1/**', async (route) => {
		if (holding && route.request().method() === 'GET' && !/\/api\/v1\/(me|events|server|auth\/.*)$/.test(new URL(route.request().url()).pathname)) await new Promise<void>((go) => held.push(go));
		await route.continue().catch(() => {});
	});
	const line = page.getByRole('progressbar', { name: 'Loading' });
	for (const at of ['/storage', '/recent', '/trash', '/favorites', '/shared', '/links', '/albums', '/albums/people', '/clean', '/type/documents', '/type/media', '/']) {
		await page.goto(at);
		await expect(page.locator('main [data-loading]').first(), at).toBeVisible();
		await expect(line, at).toBeVisible();
		await expect(page.locator('main').getByText(/Nothing (?!found)|No albums|No people|No favorites|Trash is empty/), at).toHaveCount(0);
		holding = false;
		held.splice(0).forEach((go) => go());
		await expect(page.locator('main [data-loading]'), at).toHaveCount(0);
		await expect(line, at).toHaveCount(0);
		holding = true;
	}
	holding = false;

	// The storage page seen before is there at once, and is new when the answer comes.
	await page.getByRole('link', { name: 'Storage report' }).click();
	const byType = page.getByRole('region', { name: 'By type' });
	await expect(byType.getByText('Documents')).toBeVisible();
	const y = (await page.getByRole('heading', { name: 'Clean up', exact: true }).boundingBox())!.y;
	await page.getByRole('link', { name: 'Trash', exact: true }).first().click();
	holding = true;
	await page.getByRole('link', { name: 'Storage report' }).click();
	await expect(byType.getByText('Documents')).toBeVisible();
	expect(Math.abs((await page.getByRole('heading', { name: 'Clean up', exact: true }).boundingBox())!.y - y)).toBeLessThan(4);
	holding = false;
	held.splice(0).forEach((go) => go());

	// What a page asks later, as files change, does not make it look unopened.
	await page.unroute('**/api/v1/**');
	await page.goto('/recent');
	await expect(line).toHaveCount(0);
	await page.waitForTimeout(1600);
	await page.route('**/api/v1/activity**', async (route) => {
		await new Promise((go) => setTimeout(go, 900));
		await route.continue();
	});
	const again = page.waitForRequest('**/api/v1/activity**');
	await page.request.post(`/api/v1/nodes/${root}/children`, { data: { name: `later-${Date.now()}`, kind: 'dir' } });
	await again;
	await page.waitForTimeout(500);
	await expect(line).toHaveCount(0);
	await page.unroute('**/api/v1/activity**');
});
