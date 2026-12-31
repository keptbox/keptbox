import { bothHalves, expect, goOnWith, test, type SignedIn } from './test.ts';
import { signedIn } from './helpers.ts';

/* A page asks for its list, and then listens for changes. What changed between the two (another device sends a photo just then) has to show
   too, and a page where nothing changed does not load its list twice. */

const account = { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' };
let was: SignedIn;
let root = '';

test.beforeAll(async ({ browser }) => {
	const page = await browser.newPage();
	await page.request.post('/api/v1/setup', { data: account }); // refused once set up
	await signedIn(page.request, account);
	root = (await (await page.request.get('/api/v1/me')).json()).root_id;
	// The disk of this server is looked through a little after the account was made, which is a change as well.
	await expect.poll(async () => {
		const top: { id: string; name: string }[] = (await (await page.request.get(`/api/v1/nodes/${root}/children`)).json()).items;
		const disk = top.find((n) => n.name === 'Old Disk');
		return disk ? (await (await page.request.get(`/api/v1/nodes/${disk.id}/children`)).json()).items.length : 0;
	}, { timeout: 20_000 }).toBeGreaterThan(0);
	was = await bothHalves(page.context());
	await page.close();
});

for (const changes of [true, false]) {
	test(changes ? 'a change before the page listens shows' : 'nothing changed, and the list is read once', async ({ page }) => {
		await goOnWith(page.context(), was);
		const name = `Meanwhile ${Date.now().toString(36)}`;
		let listens = () => {}, lists = 0;
		const held = new Promise<void>((go) => (listens = go));
		await page.route('**/api/v1/events', async (route) => {
			await held;
			await route.continue();
		});
		page.on('request', (r) => {
			if (r.url().includes(`/nodes/${root}/children`)) lists++;
		});
		if (!changes) await new Promise((r) => setTimeout(r, 1500)); // what the other tests did is longer ago than this page
		await page.goto('/');
		await expect(page.getByRole('main')).toBeVisible();
		await expect.poll(() => lists).toBeGreaterThan(0);
		await page.waitForLoadState('load');
		await page.waitForTimeout(700); // the list is there
		const read = lists;
		if (changes) {
			const made = await page.request.post(`/api/v1/nodes/${root}/children`, { data: { name, kind: 'dir' } });
			expect(made.ok(), await made.text()).toBe(true);
			await page.waitForTimeout(500);
			await expect(page.getByText(name)).toHaveCount(0); // nobody told it
		}
		const answered = page.waitForResponse('**/api/v1/events');
		listens();
		await answered;
		if (changes) await expect(page.getByText(name).first()).toBeVisible();
		else {
			await page.waitForTimeout(1500);
			expect(lists).toBe(read);
		}
	});
}
