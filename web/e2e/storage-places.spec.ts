import { expect, test } from './test.ts';
import { signedIn } from './helpers.ts';

const account = { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' };

test('a disk and a backup place are chosen in Administration, with no console', async ({ page }) => {
	// A toast and a dialog closing in the same moment once stopped the page (showPopover on a toast host
	// that went with the dialog): nothing may go wrong on the page here.
	const pageErrors: string[] = [];
	page.on('pageerror', (e) => pageErrors.push(e.message));
	await page.request.post('/api/v1/setup', { data: account }); // refused once set up
	await signedIn(page.request, account);
	await page.goto('/admin#storage');

	await page.getByRole('button', { name: 'Attach a disk' }).click();
	const dialog = page.getByRole('dialog', { name: 'Attach a disk' });
	await dialog.getByRole('button', { name: /e2e-roots/ }).click();
	await dialog.getByRole('button', { name: /^d/ }).click();
	await dialog.getByRole('button', { name: /^Holiday/ }).click();
	await expect(dialog.getByTestId('chosen-path')).toContainText('/d/Holiday');
	await dialog.getByLabel('Name').fill('Holiday pictures');
	// How it shows and who reaches it (ADR 0044): at first whoever attaches it, reading and writing.
	await expect(dialog.getByRole('radio', { name: /Shared folder/ })).toBeChecked();
	await expect(dialog.getByLabel('alice on this disk')).toHaveValue('write');
	await expect(dialog.getByText('not in KeptBox’s nightly backup')).toBeVisible();
	await dialog.getByLabel('Account password').fill('not the password');
	await dialog.getByRole('button', { name: 'Add', exact: true }).click();
	await expect(dialog.getByRole('alert')).toBeVisible();
	await dialog.getByLabel('Account password').fill(account.password);
	await dialog.getByRole('button', { name: 'Add', exact: true }).click();
	await expect(dialog).toHaveCount(0);
	await expect(page.getByText('Holiday pictures · alice')).toBeVisible();

	// It is there for the account, without a restart: a disk of My files, chosen by the disk button, not a
	// folder among the others.
	await expect(async () => {
		await page.goto('/');
		await page.getByTestId('disk-button').click({ timeout: 1000 });
		await page.getByRole('menuitem', { name: /Holiday pictures/ }).click({ timeout: 1000 });
	}).toPass({ timeout: 15_000 });
	await expect(page.getByRole('row').filter({ hasText: 'note.txt' })).toBeVisible({ timeout: 10_000 });
	await expect(page.getByTestId('disk-button')).toContainText('Holiday pictures');
	await page.goto('/');
	await expect(page.getByTestId('disk-button')).toContainText('KeptBox');
	await expect(page.getByRole('row').filter({ hasText: 'Holiday pictures' })).toHaveCount(0);
	// With a mouse, resting on the button opens it, and going away closes it (the owner, 2026-12-12).
	await page.getByTestId('disk-button').hover();
	await expect(page.getByRole('menuitem', { name: /Holiday pictures/ })).toBeVisible();
	await page.mouse.move(600, 500);
	await page.mouse.move(610, 520);
	await expect(page.getByRole('menuitem', { name: /Holiday pictures/ })).toHaveCount(0);
	// Moving something: each disk is a place beside My files, with a disk's icon and its room, not a line above the
	// folders of My files (the owner, 2026-12-23), and choosing one shows what is on it alone.
	const root = (await (await page.request.get('/api/v1/me')).json()).root_id as string;
	for (const name of ['Aardvark', 'To move']) expect((await page.request.post(`/api/v1/nodes/${root}/children`, { data: { name, kind: 'dir', exist_ok: true } })).ok()).toBeTruthy();
	await page.reload();
	await page.getByRole('checkbox', { name: 'Select To move' }).click();
	await page.getByRole('button', { name: 'Move to…' }).click();
	const moving = page.getByRole('dialog', { name: 'Move to…' });
	const choices = moving.getByRole('list', { name: 'Folders' }).getByRole('listitem');
	const holiday = moving.getByRole('button', { name: /^Holiday pictures/ });
	await expect(holiday).toContainText('free');
	await expect(holiday.locator('.lucide-hard-drive')).toHaveCount(1);
	await expect(moving.getByRole('button', { name: /^My files/ })).toHaveAttribute('aria-pressed', 'true');
	await expect(moving.getByRole('button', { name: /^My files/ })).toContainText('free'); // its room too (the owner, 2026-12-24)
	await expect(choices.filter({ hasText: 'Aardvark' })).toHaveCount(1);
	await expect(choices.filter({ hasText: 'Holiday pictures' })).toHaveCount(0);
	await expect(choices.filter({ hasText: 'To move' })).toHaveCount(0); // not into itself
	await holiday.click();
	await expect(holiday).toHaveAttribute('aria-pressed', 'true');
	await expect(moving.getByRole('navigation', { name: 'Breadcrumb' })).toHaveText('Holiday pictures');
	await expect(choices.filter({ hasText: 'Aardvark' })).toHaveCount(0);
	if (process.env.SHOT) await moving.screenshot({ path: process.env.SHOT });
	// A disk only looked at cannot take what is moved: there, and not to be chosen.
	await expect(moving.getByRole('button', { name: /^Old Disk/ })).toBeDisabled();
	await expect(moving.getByRole('button', { name: /^Old Disk/ })).toContainText('Only looking');
	await moving.getByRole('button', { name: 'Close' }).click();

	// Each person chooses whether a disk is on their Photos (the owner): a new one starts off, and is switched
	// on among the excluded folders, not only by the administrator.
	await page.goto('/map');
	await page.getByRole('button', { name: 'Choose folders' }).click();
	const left = page.getByRole('dialog', { name: 'Choose folders' });
	const showDisk = left.getByRole('checkbox', { name: 'Show Holiday pictures in Photos' });
	await expect(showDisk).not.toBeChecked();
	await showDisk.check();
	await expect.poll(async () => (await (await page.request.get('/api/v1/me/disks')).json()).items[0].photos).toBe(true);
	// A folder inside the disk, chosen from the disk's own card, the picker opening in the disk (2026-11-24).
	const diskNode = (await (await page.request.get('/api/v1/me/disks')).json()).items[0].node_id as string;
	expect((await page.request.post(`/api/v1/nodes/${diskNode}/children`, { data: { name: 'Beach', kind: 'dir', exist_ok: true } })).ok()).toBeTruthy();
	const card = left.getByRole('region', { name: 'Holiday pictures' });
	await card.getByRole('button', { name: 'Exclude a folder on this disk' }).click();
	const picker = page.getByRole('dialog', { name: 'Exclude a folder' });
	await expect(picker.getByRole('navigation', { name: 'Breadcrumb' })).toHaveText('Holiday pictures');
	await picker.getByRole('button', { name: 'Beach' }).click();
	await picker.getByRole('button', { name: 'Exclude this folder' }).click();
	await expect(card.getByText('Beach')).toBeVisible();
	await expect(left.getByRole('region', { name: 'KeptBox' }).getByText('Beach')).toHaveCount(0);
	await card.getByRole('button', { name: 'Remove Beach' }).click();
	await expect(card.getByText('Beach')).toHaveCount(0);
	await left.getByRole('button', { name: 'Close' }).click();

	await page.goto('/admin#storage');
	// Changed afterwards: who reaches it, the limit, Photos.
	await page.getByRole('button', { name: 'Change Holiday pictures' }).first().click();
	const change = page.getByRole('dialog', { name: 'Holiday pictures' });
	await change.getByLabel('Show its photos in Photos').check();
	await change.getByLabel('Account password').fill(account.password);
	await change.getByRole('button', { name: 'Save' }).click();
	await expect(change).toHaveCount(0);
	await expect.poll(async () => (await (await page.request.get('/api/v1/admin/storage')).json()).disks.find((d: { name: string }) => d.name === 'Holiday pictures')?.in_photos).toBe(true);
	await expect(page.getByRole('status').filter({ hasText: 'Saved' })).toBeVisible();
	expect(pageErrors).toEqual([]);
	// Disks and backup places side by side on a wide screen (K1123).
	await page.setViewportSize({ width: 1440, height: 900 });
	const disks =(await page.getByRole('heading', { name: 'Disks' }).boundingBox())!;
	const places = (await page.getByRole('heading', { name: 'Backup places' }).boundingBox())!;
	expect(places.x).toBeGreaterThan(disks.x + 300);
	expect(Math.abs(places.y - disks.y)).toBeLessThan(10);
	await page.setViewportSize({ width: 1360, height: 860 });
	// Each night at an hour the administrator chooses (K1040).
	await page.getByRole('combobox', { name: 'Backup hour' }).selectOption('4');
	await expect.poll(async () => (await (await page.request.get('/api/v1/me/backup')).json()).hour).toBe(4);
	await expect(page.getByRole('button', { name: 'Connect Google Drive' })).toHaveCount(0);
	// What a backup place is for, and the two kinds, said in words (K1753).
	await expect(page.getByText('If this server’s disk breaks')).toBeVisible();
	await page.getByRole('button', { name: /^A cloud service/ }).click();
	const cloud = page.getByRole('dialog', { name: 'A cloud service' });
	await expect(cloud.getByText(/rclone/).first()).toBeVisible();
	await cloud.getByRole('button', { name: 'Close' }).click();
	await page.getByRole('button', { name: /^Another disk on this server/ }).click();
	const place = page.getByRole('dialog', { name: 'Add a backup folder' });
	await place.getByRole('button', { name: /e2e-roots/ }).click();
	await place.getByRole('button', { name: /^d/ }).click();
	await place.getByLabel('Name').fill('Second disk');
	await place.getByLabel('Account password').fill(account.password);
	await place.getByRole('button', { name: 'Add', exact: true }).click();
	// The disk attached above is in this folder: whoever writes there could change the copies.
	await expect(place.getByRole('alert')).toHaveText('a disk and a backup place may not be one inside the other');
	await place.getByRole('button', { name: 'Back' }).click();
	await place.getByRole('button', { name: /^copies/ }).click();
	await expect(place.getByTestId('chosen-path')).toContainText('/copies');
	await place.getByLabel('Account password').fill(account.password);
	await place.getByRole('button', { name: 'Add', exact: true }).click();
	await expect(place).toHaveCount(0);
	await expect(page.getByText('Second disk')).toBeVisible();

	// Taking it away asks for the password, and the disk itself is left alone.
	await page.getByRole('button', { name: 'Remove Holiday pictures' }).click();
	await page.getByRole('dialog').locator('input').fill(account.password);
	await page.getByRole('dialog').getByRole('button', { name: 'Remove' }).click();
	await expect(page.getByText('Holiday pictures · alice')).toHaveCount(0);
});

test('the main disk is there too, a folder is made on it, and what is wrong is said where it is', async ({ page }) => {
	await signedIn(page.request, account);
	await page.goto('/admin#storage');
	await page.getByRole('button', { name: 'Attach a disk' }).click();
	const dialog = page.getByRole('dialog', { name: 'Attach a disk' });
	const add = dialog.getByRole('button', { name: 'Add', exact: true });
	// The disks first, the main one among them (the owner, 2026-12-08).
	const start = dialog.getByRole('list', { name: 'Disks' }).getByRole('listitem');
	await expect(start.first()).toContainText('Main disk');
	await expect(start.first()).toContainText('free');
	await start.first().getByRole('button').click();
	// Its own folder is not to be chosen whole, and what is hidden there is not shown.
	await expect(dialog.getByText('choose a folder in it, or make a new one')).toBeVisible();
	await expect(dialog.getByRole('list', { name: 'Folders' }).getByRole('button')).toHaveText(['Films']);
	await expect(add).toBeDisabled();
	// Back leads to the disks, not to a folder that may not be looked at.
	await dialog.getByRole('button', { name: 'Back' }).click();
	await expect(start.first()).toContainText('Main disk');
	await expect(dialog.getByRole('alert')).toHaveCount(0);
	await start.first().getByRole('button').click();

	// A name that is there already: said at the folder, at once.
	await dialog.getByRole('button', { name: 'New folder' }).click();
	await expect(dialog.getByLabel('Folder name')).toHaveValue('New folder');
	await dialog.getByLabel('Folder name').fill('Films');
	await dialog.getByLabel('Folder name').press('Enter');
	await expect(dialog.getByRole('alert')).toHaveText('a folder of this name is already there');
	await dialog.getByLabel('Folder name').fill('Family videos');
	await dialog.getByRole('button', { name: 'Create' }).click();
	await expect(dialog.getByRole('alert')).toHaveCount(0);
	await expect(dialog.getByTestId('chosen-path')).toContainText('.e2e-home/Family videos');
	await expect(dialog.getByText('This folder is made when you press Add.')).toBeVisible();
	await expect(dialog.getByLabel('Name', { exact: true })).toHaveValue('Family videos');

	// The wrong password: said under the password, in sight, with the cursor there. Add stays in sight too.
	await page.setViewportSize({ width: 390, height: 640 });
	await expect(add).toBeInViewport({ ratio: 1 });
	const password = dialog.getByLabel('Account password');
	await password.fill('not the password');
	await add.click();
	await expect(dialog.getByRole('alert')).toBeInViewport({ ratio: 1 });
	await expect(password).toBeFocused();
	await expect(password).toHaveAttribute('aria-invalid', 'true');
	// A name that is taken: under the name, though the form was scrolled to its end.
	const name = dialog.getByLabel('Name', { exact: true });
	await name.fill('Old Disk');
	await password.fill(account.password);
	await add.click();
	await expect(name).toHaveAttribute('aria-invalid', 'true');
	await expect(dialog.getByRole('alert')).toBeInViewport({ ratio: 1 });
	await expect(name).toBeFocused();
	expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
	await name.fill('Family videos');
	await add.click();
	await expect(dialog).toHaveCount(0);
	await page.setViewportSize({ width: 1360, height: 860 });

	// Empty, and there: not "Not connected", and it takes a folder at once.
	const row = page.getByRole('listitem').filter({ hasText: 'Family videos · alice' });
	await expect(row).toBeVisible();
	await expect(row.getByText('Not connected')).toHaveCount(0);
	type Disk = { name: string; node_id: string };
	const mine = async () => ((await (await page.request.get('/api/v1/me/disks')).json()).items as Disk[]).find((d) => d.name === 'Family videos')?.node_id ?? '';
	await expect.poll(mine).not.toBe('');
	expect((await page.request.post(`/api/v1/nodes/${await mine()}/children`, { data: { name: '2026', kind: 'dir' } })).ok()).toBeTruthy();

	await page.getByRole('button', { name: 'Remove Family videos' }).click();
	await page.getByRole('dialog').locator('input').fill(account.password);
	await page.getByRole('dialog').getByRole('button', { name: 'Remove' }).click();
	await expect(row).toHaveCount(0);
});

test('the disk KeptBox’s data is on can be attached whole, its own folder left out (the owner, 2026-12-12)', async ({ page }) => {
	await signedIn(page.request, account);
	const asked: string[] = [];
	await page.route('**/api/v1/admin/folders**', (r) => {
		const u = new URL(r.request().url());
		asked.push(u.search);
		if (!u.searchParams.get('path')) return r.fulfill({ json: { items: [{ path: '/mnt/hdd', name: 'hdd', kind: 'disk', data: true, free: 4e11, total: 1e12 }] } });
		const disk = u.searchParams.get('for') === 'disk';
		return r.fulfill({ json: { items: [{ path: '/mnt/hdd/Archive', name: 'Archive' }], here: disk ? { choose: true, write: true, hides: 'keptbox' } : { choose: false, write: true, why: 'this place holds the data folder, or is inside it' } } });
	});
	await page.goto('/admin#storage');
	await page.getByRole('button', { name: 'Attach a disk' }).click();
	const dialog = page.getByRole('dialog', { name: 'Attach a disk' });
	await expect(dialog.getByText('KeptBox’s own files are here')).toBeVisible();
	await dialog.getByRole('button', { name: /^hdd/ }).click();
	await expect(dialog.locator('[data-hides]')).toContainText('except its folder keptbox');
	expect(asked.at(-1)).toContain('for=disk');
	await page.keyboard.press('Escape');
	// A backup place may not hold it: asked as before, and said why.
	await page.getByRole('button', { name: /Another disk on this server/ }).click();
	const backup = page.getByRole('dialog', { name: 'Add a backup folder' });
	await backup.getByRole('button', { name: /^hdd/ }).click();
	await expect(backup.getByText('this place holds the data folder, or is inside it')).toBeVisible();
	expect(asked.at(-1)).not.toContain('for=disk');
	await page.unroute('**/api/v1/admin/folders**');
});

test('a cloud service says where rclone is set up: in the container, when the server runs in one', async ({ page }) => {
	await page.request.post('/api/v1/setup', { data: account });
	await signedIn(page.request, account);
	let container = true;
	let items: string[] = [];
	await page.route('**/api/v1/admin/storage', async (route) => {
		const response = await route.fetch();
		await route.fulfill({ response, json: { ...(await response.json()), rclone: true, container } });
	});
	await page.route('**/api/v1/admin/rclone-remotes', (route) => route.fulfill({ json: { items, types: {} } }));
	const command = 'docker compose exec kept rclone config';
	const cloud = page.getByRole('dialog', { name: 'A cloud service' });
	const open = async () => {
		await page.goto('/admin#storage');
		await page.reload();
		await page.getByRole('button', { name: /^A cloud service/ }).click();
	};
	await open();
	await expect(cloud.getByText(command)).toBeVisible();
	items = ['mycloud:'];
	await open();
	await expect(cloud.getByLabel('Service')).toHaveValue('mycloud:');
	await expect(cloud.getByText(command)).toBeVisible();
	container = false;
	await open();
	await expect(cloud.getByText(/as the user KeptBox runs as: rclone config/)).toBeVisible();
	await expect(cloud.getByText(command)).toHaveCount(0);
});
