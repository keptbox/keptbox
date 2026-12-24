import { expect, test, type Page } from '@playwright/test';

// Background duplicate cleanup on /storage: progress (groups done of all, space freed),
// real group count above 200, stopping mid-run, and full end-to-end cleanup.
test.describe.configure({ mode: 'serial' });

const account = { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' };

let page: Page;
let root = '';

test.beforeAll(async ({ browser }) => {
	page = await browser.newPage();
	await page.request.post('/api/v1/setup', { data: account });
	await page.request.post('/api/v1/auth/login', { data: { login: account.username, password: account.password } });
	root = (await (await page.request.get('/api/v1/me')).json()).root_id;
});

test.afterAll(() => page.close());

async function put(name: string, text: string, parent = root): Promise<string> {
	const b64 = (s: string) => btoa(s);
	const made = await page.request.post('/api/v1/uploads', {
		headers: { 'Tus-Resumable': '1.0.0', 'Upload-Length': String(text.length), 'Upload-Metadata': `filename ${b64(name)},parent_id ${b64(parent)}` }
	});
	const done = await page.request.patch(made.headers()['location'], {
		headers: { 'Tus-Resumable': '1.0.0', 'Upload-Offset': '0', 'Content-Type': 'application/offset+octet-stream' },
		data: text
	});
	expect(done.status()).toBe(204);
	return done.headers()['kept-node-id'];
}

const makeGroup = (i: number) => ({
	size: 1024,
	wasted_bytes: 1024,
	copies: [
		{ folder: '', node: { id: `g${i}-a`, parent_id: root, name: `photo-${i}.jpg`, kind: 'file', size: 1024, content_hash: `h${i}`, mime: 'image/jpeg', rev: 1, mtime: 1, created_at: 1 } },
		{ folder: 'Copies', node: { id: `g${i}-b`, parent_id: root, name: `photo-${i}-copy.jpg`, kind: 'file', size: 1024, content_hash: `h${i}`, mime: 'image/jpeg', rev: 1, mtime: 2, created_at: 2 } }
	]
});

test('shows the real count above 200, live background progress, and can stop a running job', async () => {
	let state: 'none' | 'running' | 'stopped' = 'none';
	let stopped = false;
	let attempts = 0;

	await page.route('**/api/v1/me/duplicates', async (route) => {
		if (route.request().method() !== 'GET') return route.continue();
		await route.fulfill({
			status: 200,
			contentType: 'application/json',
			body: JSON.stringify({
				total_groups: 250,
				wasted_bytes: 250 * 1024,
				groups: Array.from({ length: 20 }, (_, i) => makeGroup(i))
			})
		});
	});
	await page.route('**/api/v1/me/duplicates/cleaning', async (route) => {
		const m = route.request().method();
		if (m === 'GET') {
			const job =
				state === 'none'
					? null
					: state === 'running'
						? { state: 'running', total_groups: 250, done_groups: 120, trashed: 120, freed_bytes: 120 * 1024, skipped_groups: 0, refused_count: 0, refused: [], started_at: Date.now() }
						: { state: 'stopped', total_groups: 250, done_groups: 120, trashed: 120, freed_bytes: 120 * 1024, skipped_groups: 0, refused_count: 0, refused: [], started_at: Date.now() - 1000, finished_at: Date.now() };
			return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ job }) });
		}
		if (m === 'POST') {
			state = 'running';
			return route.fulfill({
				status: 202,
				contentType: 'application/json',
				body: JSON.stringify({
					job: { state: 'running', total_groups: 250, done_groups: 0, trashed: 0, freed_bytes: 0, skipped_groups: 0, refused_count: 0, refused: [], started_at: Date.now() }
				})
			});
		}
		if (m === 'DELETE') {
			if (++attempts === 1) return route.fulfill({ status: 503, json: { error: { code: 'busy', message: 'Please retry Stop' } } });
			stopped = true;
			state = 'stopped';
			return route.fulfill({ status: 204, body: '' });
		}
		return route.continue();
	});

	await page.goto('/storage');
	const section = page.getByRole('region', { name: 'Identical files' });
	await expect(section).toContainText('250 files exist more than once.');
	await expect(section.getByRole('button', { name: 'Show more (238 left)' })).toBeVisible();

	await section.getByRole('button', { name: 'Clean up all' }).click();
	await page.getByRole('dialog').getByRole('button', { name: 'Move to trash' }).click();

	const banner = section.locator('[data-duplicates-cleaning]');
	await expect(banner).toBeVisible();
	await expect(banner).toContainText('120 of 250 groups');
	await expect(banner).toContainText('freed');

	await banner.getByRole('button', { name: 'Stop' }).click();
	await expect(page.getByText('Please retry Stop')).toBeVisible();
	await banner.getByRole('button', { name: 'Stop', exact: true }).click();
	await expect.poll(() => stopped).toBe(true);
	expect(attempts).toBe(2);
	await expect(banner).toHaveCount(0);
	await expect(section.locator('[data-duplicates-result]')).toContainText('120 of 250 groups');

	await page.unroute('**/api/v1/me/duplicates');
	await page.unroute('**/api/v1/me/duplicates/cleaning');
});

test('clean up all runs on the server and moves extra copies to the trash', async () => {
	const folder = (await (await page.request.post(`/api/v1/nodes/${root}/children`, { data: { name: `DupeBg-${Date.now()}`, kind: 'dir', exist_ok: true } })).json()).id;
	const a1 = await put('bg-a1.txt', 'background duplicate group one', folder);
	const a2 = await put('bg-a2.txt', 'background duplicate group one', folder);
	const b1 = await put('bg-b1.txt', 'background duplicate group two', folder);
	const b2 = await put('bg-b2.txt', 'background duplicate group two', folder);

	await page.goto('/storage');
	const section = page.getByRole('region', { name: 'Identical files' });
	await expect(section.getByRole('button', { name: 'Clean up all' })).toBeVisible();
	await section.getByRole('button', { name: 'Clean up all' }).click();
	await page.getByRole('dialog').getByRole('button', { name: 'Move to trash' }).click();

	await expect(section).toContainText('No two of your files are the same.', { timeout: 15_000 });
	expect((await page.request.get(`/api/v1/nodes/${a1}`)).status()).toBe(200);
	expect((await page.request.get(`/api/v1/nodes/${a2}`)).status()).toBe(404);
	expect((await page.request.get(`/api/v1/nodes/${b1}`)).status()).toBe(200);
	expect((await page.request.get(`/api/v1/nodes/${b2}`)).status()).toBe(404);
});

test('starts for the account that loaded the list and reloads after an account change', async () => {
	const me = await (await page.request.get('/api/v1/me')).json();
	let changed = false;
	const starts: string[] = [];
	await page.route('**/api/v1/me', (route) =>
		route.fulfill({ json: changed ? { ...me, user: { ...me.user, id: 'second' } } : me })
	);
	await page.route('**/api/v1/me/duplicates', (route) =>
		route.fulfill({ json: { total_groups: 1, wasted_bytes: 1024, groups: [makeGroup(changed ? 2 : 1)] } })
	);
	await page.route('**/api/v1/me/duplicates/cleaning', (route) => {
		if (route.request().method() === 'GET') return route.fulfill({ json: { job: null } });
		starts.push(route.request().postDataJSON().account);
		return route.fulfill({ status: 409, json: { error: { code: 'account_changed', message: 'account changed' } } });
	});
	await page.goto('/storage');
	const section = page.getByRole('region', { name: 'Identical files' });
	await expect(section).toContainText('photo-1.jpg');
	changed = true;
	for (const id of [me.user.id, 'second']) {
		await section.getByRole('button', { name: 'Clean up all' }).click();
		await page.getByRole('dialog').getByRole('button', { name: 'Move to trash' }).click();
		await expect.poll(() => starts.at(-1)).toBe(id);
		await expect(page.getByText('Another account signed in. Reloading the list.')).toBeVisible();
		await expect(section).toContainText('photo-2.jpg');
	}
	expect(starts).toEqual([me.user.id, 'second']);
	await page.unroute('**/api/v1/me');
	await page.unroute('**/api/v1/me/duplicates');
	await page.unroute('**/api/v1/me/duplicates/cleaning');
});

test('cleans the chosen group on page two and shows only the session error for a stopped run', async () => {
	const reason = 'the session that started the clean-up has ended';
	await page.route('**/api/v1/me/duplicates/cleaning', (route) => route.fulfill({ json: { job: {
		state: 'stopped', error: reason, total_groups: 3, done_groups: 2, trashed: 1, freed_bytes: 1024,
		skipped_groups: 1, refused_count: 1, refused: [{ id: 'x', code: 'not_same', message: 'different' }],
		started_at: 100, finished_at: 200
	} } }));
	await page.route(/\/api\/v1\/me\/duplicates(\?.*)?$/, (route) => {
		const offset = Number(new URL(route.request().url()).searchParams.get('offset'));
		const groups = offset === 200 ? [makeGroup(200)] : Array.from({ length: 200 }, (_, i) => makeGroup(i));
		return route.fulfill({ json: { total_groups: 201, wasted_bytes: 201 * 1024, groups } });
	});
	let sent: unknown;
	await page.route('**/api/v1/me/duplicates/clean', (route) => {
		sent = route.request().postDataJSON();
		return route.fulfill({ json: { trashed: ['g200-a'], refused: [] } });
	});
	await page.goto('/storage');
	const section = page.getByRole('region', { name: 'Identical files' });
	await expect(section.locator('[data-duplicates-result]')).toHaveText(reason);
	for (let shown = 12; shown < 201; shown += 12) {
		await section.getByRole('button', { name: 'Show more (' + (201 - shown) + ' left)' }).click();
	}
	const group = section.locator('[data-duplicates]').filter({ hasText: 'photo-200.jpg' });
	await group.getByRole('button').click();
	await group.getByRole('radio').last().check();
	await group.getByRole('button', { name: 'Trash the other one' }).click();
	await expect.poll(() => sent).toEqual({ groups: [{ keep: 'g200-b', remove: [{ id: 'g200-a', rev: 1 }] }] });
	await page.unrouteAll();
});
