import { expect, test, type Page } from '@playwright/test';

// A new server: the answers are made up, so these tests need no second disk and leave the real
// server of the other tests alone.
const card = { path: '/home/pi/data', type: 'ext4', total_bytes: 58e9, free_bytes: 40e9, card: true, current: true, writable: true, recommended: false };
const big = { path: '/mnt/hdd', type: 'ext4', total_bytes: 1e12, free_bytes: 9e11, card: false, current: false, writable: true, recommended: true };
const locked = { ...big, path: '/mnt/locked', writable: false, recommended: false };

async function newServer(page: Page, places?: object[]) {
	await page.route('**/api/v1/setup', (r) =>
		r.request().method() === 'GET' ? r.fulfill({ json: { needs_setup: true, places } }) : r.continue()
	);
}

test('with several disks the first question is where the files go', async ({ page }) => {
	await newServer(page, [card, big, locked]);
	let chosen = '';
	await page.route('**/api/v1/setup/location', async (r) => {
		chosen = r.request().postDataJSON().path;
		await r.fulfill({ status: 202, json: { folder: '/mnt/hdd/keptbox' } });
	});
	await page.goto('/setup');
	await expect(page.getByText('Where should your files live?')).toBeVisible();
	await expect(page.getByLabel(/\/mnt\/hdd/).first()).toBeChecked();
	await expect(page.getByText('Recommended: the most room')).toBeVisible();
	await expect(page.getByText('A memory card')).toBeVisible();
	await expect(page.getByLabel(/\/mnt\/locked/)).toBeDisabled();
	await expect(page.getByText('KeptBox cannot write here')).toBeVisible();
	await expect(page.getByLabel('Username')).toHaveCount(0);
	await page.getByRole('button', { name: 'Continue' }).click();
	await expect(page.getByLabel('Username')).toBeVisible();
	expect(chosen).toBe('/mnt/hdd');
});

test('staying on the current disk goes straight to the account', async ({ page }) => {
	await newServer(page, [card, big]);
	await page.route('**/api/v1/setup/location', (r) => r.fulfill({ status: 204 }));
	await page.goto('/setup');
	await page.getByLabel(/\/home\/pi\/data/).check();
	await page.getByRole('button', { name: 'Continue' }).click();
	await expect(page.getByLabel('Username')).toBeVisible();
});

test('a failure stays on the page and says so', async ({ page }) => {
	await newServer(page, [card, big]);
	await page.route('**/api/v1/setup/location', (r) =>
		r.fulfill({ status: 403, json: { error: { code: 'disk_not_writable', message: 'KeptBox has no permission to write to that disk' } } })
	);
	await page.goto('/setup');
	await page.getByRole('button', { name: 'Continue' }).click();
	await expect(page.getByRole('alert')).toContainText('no permission');
	await expect(page.getByLabel('Username')).toHaveCount(0);
});

test('with one disk there is nothing to ask', async ({ page }) => {
	await newServer(page);
	await page.goto('/setup');
	await expect(page.getByLabel('Username')).toBeVisible();
	await expect(page.getByText('Where should your files live?')).toHaveCount(0);
});

// PostgreSQL that KeptBox sets up itself (ADR 0048): offered where PostgreSQL is installed; where it is not,
// the one command that installs it, and a look again after it; chosen, nothing is typed.
test('KeptBox sets PostgreSQL up itself, after one command where it is not installed', async ({ page }) => {
	let kind = 'sqlite';
	let managed = { available: false, why: 'PostgreSQL is not installed on this machine' } as object;
	await page.route('**/api/v1/setup', (r) =>
		r.request().method() === 'GET' ? r.fulfill({ json: { needs_setup: true, database: { kind, choosable: true, managed } } }) : r.continue()
	);
	const sent: object[] = [];
	await page.route('**/api/v1/setup/database', async (r) => {
		sent.push(r.request().postDataJSON());
		kind = 'managed';
		await r.fulfill({ status: 202 });
	});
	await page.goto('/setup');
	await page.getByRole('radio', { name: /^PostgreSQL/ }).click();
	const steps = page.locator('[data-postgres-steps]');
	await expect(steps).toContainText('PostgreSQL is not installed. Install it with one command');
	await expect(page.getByText('sudo apt install postgresql', { exact: true })).toBeVisible();
	await expect(page.getByRole('radio', { name: /^KeptBox sets it up/ })).toBeDisabled();
	await expect(page.getByRole('radio', { name: /^One that already runs/ })).toBeChecked();
	// Installed beside the page: looked at again, and taken.
	managed = { available: true, version: 17 };
	await page.getByRole('button', { name: 'Look again' }).click();
	await expect(page.getByRole('radio', { name: /^KeptBox sets it up/ })).toBeChecked();
	await expect(steps).toContainText('PostgreSQL 17 is installed');
	await expect(page.getByLabel('Password')).toHaveCount(0); // nothing to type
	await page.getByRole('button', { name: 'Continue' }).click();
	await expect(page.getByLabel('Username')).toBeVisible();
	expect(sent).toEqual([{ managed: true }]);
});

// SQLite or PostgreSQL, after the disk and before the account (K1730): one that runs already wants its
// address, which the server tries first; what went wrong is said, and the setup goes on once the server is
// back on it. Its server is filled in when one answers.
test('the database is chosen before the account, PostgreSQL tried first', async ({ page }) => {
	let kind = 'sqlite';
	await page.route('**/api/v1/setup', (r) =>
		r.request().method() === 'GET' ? r.fulfill({ json: { needs_setup: true, database: { kind, choosable: true, managed: { available: true, version: 17 }, running: ['db'] } } }) : r.continue()
	);
	const sent: string[] = [];
	await page.route('**/api/v1/setup/database', async (r) => {
		const address = r.request().postDataJSON().address as string;
		sent.push(address);
		if (address.includes('wrong')) return r.fulfill({ status: 502, json: { error: { code: 'database_unreachable', message: 'KeptBox could not use that database: password authentication failed' } } });
		kind = 'postgres';
		await r.fulfill({ status: 202 });
	});
	await page.goto('/setup');
	await expect(page.getByRole('radio', { name: /^Built in/ })).toHaveAttribute('aria-checked', 'true');
	await expect(page.getByText('Not sure? Choose built in.', { exact: false })).toBeVisible();
	await expect(page.getByLabel('Username')).toHaveCount(0);
	await page.getByRole('radio', { name: /^PostgreSQL/ }).click();
	await expect(page.getByRole('radio', { name: /^KeptBox sets it up/ })).toBeChecked(); // the first offer
	await page.getByRole('radio', { name: /^One that already runs/ }).check();
	// One answers here: said, and its server filled in; the usual values for the rest (K1738).
	await expect(page.locator('[data-postgres-steps]')).toContainText('Found at db.');
	await expect(page.getByLabel('Server')).toHaveValue('db');
	await expect(page.getByLabel('Port')).toHaveValue('5432');
	await expect(page.getByRole('button', { name: 'Continue' })).toBeDisabled(); // not without its password
	const field = page.getByLabel('Password');
	await field.fill('wrong');
	await page.getByRole('button', { name: 'Continue' }).click();
	await expect(page.getByRole('alert')).toContainText('password authentication failed');
	await expect(page.getByLabel('Username')).toHaveCount(0);
	await field.fill('ri@ght');
	await page.getByRole('button', { name: 'Continue' }).click();
	await expect(page.getByLabel('Username')).toBeVisible();
	expect(sent).toEqual(['postgres://kept:wrong@db:5432/kept', 'postgres://kept:ri%40ght@db:5432/kept']); // a sign in the password kept as one
});

test('a database named where the server starts is not asked about', async ({ page }) => {
	await page.route('**/api/v1/setup', (r) =>
		r.request().method() === 'GET' ? r.fulfill({ json: { needs_setup: true, database: { kind: 'postgres', choosable: false } } }) : r.continue()
	);
	await page.goto('/setup');
	await expect(page.getByLabel('Username')).toBeVisible();
	await expect(page.getByRole('radiogroup', { name: 'Database' })).toHaveCount(0);
});
