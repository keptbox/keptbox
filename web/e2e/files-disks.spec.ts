import { mkdirSync, writeFileSync } from 'node:fs';
import { expect, test } from './test.ts';
import { signedIn } from './helpers.ts';

// The disks as folders of My files, for whom they are "my files" (ADR 0137). Places of their own until that is chosen.
// By its name this file runs after drive.spec.ts, which begins with the first visit to a new server. The account is its own, and empty.

const account = { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' };
const meri = { username: 'meri', email: 'meri@example.com', password: 'one more long password' };
const dana = { username: 'dana', email: 'dana@example.com', password: 'a long enough password' };
type Disk = { name: string; node_id: string; owner?: string };

test('disks show in My files once chosen there, and are never chosen, renamed or deleted from it', async ({ page, browser }) => {
	await page.request.post('/api/v1/setup', { data: account }); // refused once set up
	await signedIn(page.request, account);
	const admin = await page.request.post('/api/v1/admin/users', { data: { ...meri, is_admin: true, own_password: account.password } });
	expect(admin.status(), await admin.text()).toBe(201);
	await signedIn(page.request, meri);
	const me = await (await page.request.get('/api/v1/me')).json();
	mkdirSync('../.e2e-roots/shares', { recursive: true });
	writeFileSync('../.e2e-roots/shares/series.txt', 'one');
	mkdirSync('../.e2e-roots/old', { recursive: true });
	writeFileSync('../.e2e-roots/old/letter.txt', 'dear'); // an empty folder on the system's own disk is taken for one that is not mounted
	const made = await page.request.post('/api/v1/admin/users', { data: dana });
	const danaId = (await made.json()).id as string;
	const roots = (await (await page.request.get('/api/v1/admin/folders?path=&for=disk')).json()).items as { path: string }[];
	const at = roots.map((r) => r.path).find((p) => p.endsWith('.e2e-roots'))!;
	const attach = async (name: string, folder: string, others: object[]) => {
		const attached = await page.request.post('/api/v1/admin/disks', {
			data: { name, path: `${at}/${folder}`, layout: 'shared', in_photos: false, limit: null, password: meri.password, people: [{ user_id: me.user.id, write: true, limit: null }, ...others] }
		});
		expect(attached.status(), await attached.text()).toBe(201);
		return (await attached.json()).id as string;
	};
	const disks = [await attach('Shares', 'shares', [{ user_id: danaId, write: false, limit: null }]), await attach('Old Disk', 'old', [])];
	for (const name of ['Own folder', 'Other folder']) expect((await page.request.post(`/api/v1/nodes/${me.root_id}/children`, { data: { name, kind: 'dir', exist_ok: true } })).ok()).toBeTruthy();

	const nav = page.getByRole('navigation', { name: 'Main' });
	const row = (name: string) => page.getByRole('row').filter({ hasText: name });
	const path = page.getByRole('navigation', { name: 'Breadcrumb' });
	const choose = async () => {
		await page.getByRole('button', { name: 'More options' }).click();
		await page.getByRole('menuitemcheckbox', { name: 'Show disks in My files' }).or(page.getByRole('menuitem', { name: 'Show disks in My files' })).click();
	};
	const below = async (a: string, b: string) => (await nav.getByRole('link', { name: a }).boundingBox())!.y > (await nav.getByRole('link', { name: b }).boundingBox())!.y;

	await test.step('until then as always: at the end of the menu, and not in the list', async () => {
		await page.goto('/');
		await expect(row('Own folder')).toBeVisible();
		await expect(nav.getByRole('link', { name: /^Shares/ })).toContainText('free');
		expect(await below('Shares', 'Archives')).toBe(true);
		await expect(row('Shares')).toHaveCount(0);
		await expect(page.getByTestId('disk-button')).toBeVisible();
	});

	await test.step('chosen: folders of My files, and under it in the menu', async () => {
		await choose();
		await expect(row('Shares')).toBeVisible();
		await expect(row('Old Disk')).toBeVisible();
		await expect(row('Shares').locator('[data-disk-mark]')).toHaveCount(1);
		await expect(row('Own folder').locator('[data-disk-mark]')).toHaveCount(0);
		await expect(page.getByTestId('disk-button')).toHaveCount(0);
		await expect(nav.getByRole('link', { name: /^Shares/ })).toHaveCount(1);
		expect(await below('Shares', 'My files')).toBe(true);
		expect(await below('Shared with me', 'Shares')).toBe(true);
		await page.reload(); // kept
		await expect(row('Shares')).toBeVisible();
		if (process.env.SHOT) await page.screenshot({ path: `${process.env.SHOT}-list.png` });
	});

	await test.step('above the other folders, until chosen otherwise where the order is', async () => {
		const names = () => page.locator('[role=row] [data-name-text]').allInnerTexts();
		await expect.poll(names).toEqual(['Old Disk', 'Shares', 'Other folder', 'Own folder']);
		const turn = async () => {
			await page.getByRole('button', { name: 'Sort by' }).click();
			await page.getByRole('menuitemcheckbox', { name: 'Disks' }).click();
			await page.keyboard.press('Escape');
		};
		await turn();
		await expect.poll(names).toEqual(['Old Disk', 'Other folder', 'Own folder', 'Shares']);
		await page.reload();
		await expect(row('Shares')).toBeVisible();
		await expect.poll(names).toEqual(['Old Disk', 'Other folder', 'Own folder', 'Shares']);
		await turn();
		await expect.poll(names).toEqual(['Old Disk', 'Shares', 'Other folder', 'Own folder']);
		// The other way round, they are still above.
		await page.getByRole('button', { name: 'Sort by' }).click();
		await page.getByRole('menuitemradio', { name: 'Name' }).click();
		await expect.poll(names).toEqual(['Shares', 'Old Disk', 'Own folder', 'Other folder']);
		await page.getByRole('menuitemradio', { name: 'Name' }).click();
		await page.keyboard.press('Escape');
	});

	await test.step('they fold away in the menu, and stay so', async () => {
		const fold = nav.getByRole('button', { name: 'Disks' });
		await expect(fold).toHaveAttribute('aria-expanded', 'true');
		await fold.click();
		await expect(nav.getByRole('link', { name: /^Shares/ })).toHaveCount(0);
		await page.reload();
		await expect(row('Shares')).toBeVisible();
		await expect(nav.getByRole('link', { name: /^Shares/ })).toHaveCount(0);
		await fold.click();
		await expect(nav.getByRole('link', { name: /^Shares/ })).toBeVisible();
	});

	await test.step('the path goes through My files', async () => {
		await row('Shares').click();
		await expect(row('series.txt')).toBeVisible();
		await expect(path).toHaveText(/^\s*My files\s*Shares\s*$/);
		await expect(nav.getByRole('link', { name: /^Shares/ })).toHaveAttribute('aria-current', 'page');
		await expect(nav.getByRole('link', { name: 'My files' })).not.toHaveAttribute('aria-current', 'page');
		await path.getByRole('link', { name: 'My files' }).click();
		await expect(row('Own folder')).toBeVisible();
	});

	await test.step('a disk is opened, not chosen: nothing can be done to it from here', async () => {
		await expect(page.getByRole('checkbox', { name: 'Select Own folder' })).toHaveCount(1);
		await expect(page.getByRole('checkbox', { name: 'Select Shares' })).toHaveCount(0);
		await row('Shares').getByRole('button', { name: /More actions/ }).click();
		await expect(page.getByRole('menuitem', { name: 'Open' })).toBeVisible();
		for (const no of ['Rename', 'Move to trash', 'Move to…', 'Compress…']) await expect(page.getByRole('menuitem', { name: no })).toHaveCount(0);
		await page.keyboard.press('Escape');
		const sent: string[] = [];
		page.on('request', (r) => r.method() !== 'GET' && sent.push(`${r.method()} ${new URL(r.url()).pathname}`));
		await row('Shares').focus();
		await page.keyboard.press('Delete');
		await page.keyboard.press('Shift+Delete');
		await page.keyboard.press('F2');
		await expect(page.getByRole('dialog')).toHaveCount(0);
		// All of them, by the keyboard and by the box at the head: all but the disks.
		await page.keyboard.press('Control+a');
		await expect(row('Own folder')).toHaveAttribute('aria-selected', 'true');
		await expect(row('Shares')).toHaveAttribute('aria-selected', 'false');
		await expect(page.getByRole('toolbar', { name: 'Selection' }).getByRole('button', { name: 'Deselect all' })).toBeVisible();
		await page.keyboard.press('Escape');
		await page.getByRole('checkbox', { name: 'Select all' }).click();
		await expect(row('Old Disk')).toHaveAttribute('aria-selected', 'false');
		await page.getByRole('checkbox', { name: 'Select all' }).click();
		// Held down and dragged onto a folder, a disk stays where it is.
		const from = (await row('Shares').locator('[data-name-text]').boundingBox())!, to = (await row('Other folder').locator('[data-name-text]').boundingBox())!;
		await page.mouse.move(from.x + 5, from.y + 5);
		await page.mouse.down();
		await page.mouse.move(to.x + 5, to.y + 5, { steps: 5 });
		await page.mouse.up();
		await expect(row('Shares')).toBeVisible();
		expect(sent).toEqual([]);
	});

	await test.step('the other views have the mark too', async () => {
		if (page.url().includes('/folder/')) await page.goto('/');
		for (const view of ['Grid view', 'Compact view']) {
			await page.getByRole('button', { name: view }).click();
			await expect(page.getByRole('gridcell').filter({ hasText: 'Shares' }).locator('[data-disk-mark]')).toHaveCount(1);
			if (process.env.SHOT) await page.screenshot({ path: `${process.env.SHOT}-${view[0]}.png` });
		}
		await page.getByRole('button', { name: 'List view' }).click();
	});

	await test.step('something goes onto a disk by being dropped on it', async () => {
		const from = (await row('Other folder').locator('[data-name-text]').boundingBox())!, to = (await row('Shares').locator('[data-name-text]').boundingBox())!;
		await page.mouse.move(from.x + 5, from.y + 5);
		await page.mouse.down();
		await page.mouse.move(to.x + 5, to.y + 5, { steps: 5 });
		await page.mouse.up();
		await expect(row('Other folder')).toHaveCount(0);
		await row('Shares').click();
		await expect(row('Other folder')).toBeVisible();
	});

	await test.step('someone let into it has it among their files as well, and the way back', async () => {
		const theirs = await browser.newContext();
		const friend = await theirs.newPage();
		await signedIn(friend.request, dana);
		const l = (await (await friend.request.get('/api/v1/me/disks')).json()).items as Disk[];
		expect(l.map((d) => [d.name, d.owner])).toEqual([['Shares', 'meri']]);
		await friend.goto('/');
		await expect(friend.getByRole('row').filter({ hasText: 'Shares' })).toHaveCount(0);
		await friend.getByRole('button', { name: 'More options' }).click();
		await friend.getByText('Show disks in My files').click();
		const shares = friend.locator('[data-node], [role=gridcell][data-index]').filter({ hasText: 'Shares' });
		await expect(shares).toHaveCount(1);
		await shares.getByRole('button', { name: /More actions/ }).click();
		await expect(friend.getByRole('menuitem', { name: 'Share link…' })).toHaveCount(0);
		await friend.keyboard.press('Escape');
		await shares.click();
		await expect(friend.getByText('series.txt')).toBeVisible();
		const back = friend.getByRole('navigation', { name: 'Breadcrumb' });
		await expect(back).toHaveText(/^\s*My files\s*Shares\s*$/);
		await back.getByRole('link', { name: 'My files' }).click();
		await expect(shares).toHaveCount(1);
		await theirs.close();
	});

	await test.step('and back, as it was', async () => {
		await page.goto('/');
		await choose();
		await page.getByRole('button', { name: 'Sort by' }).click();
		await expect(page.getByRole('menuitemcheckbox', { name: 'Folders' })).toBeVisible();
		await expect(page.getByRole('menuitemcheckbox', { name: 'Disks' })).toHaveCount(0); // none there to be first
		await page.keyboard.press('Escape');
		await expect(row('Shares')).toHaveCount(0);
		await expect(page.getByTestId('disk-button')).toBeVisible();
		expect(await below('Shares', 'Archives')).toBe(true);
	});
	for (const disk of disks) expect((await page.request.post(`/api/v1/admin/disks/${disk}/remove`, { data: { password: meri.password } })).ok()).toBeTruthy();
});
