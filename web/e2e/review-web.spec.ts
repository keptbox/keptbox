import { expect, test, type Page } from '@playwright/test';

const account = { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' };

async function login(page: Page) {
	await page.request.post('/api/v1/setup', { data: account });
	await page.request.post('/api/v1/auth/login', { data: { login: account.username, password: account.password } });
	const me = await (await page.request.get('/api/v1/me')).json();
	return me.root_id as string;
}

async function uploadFile(page: Page, parentId: string, name: string, body: string | Buffer) {
	const data = typeof body === 'string' ? Buffer.from(body) : body;
	const b64 = (s: string) => Buffer.from(s).toString('base64');
	const made = await page.request.post('/api/v1/uploads', {
		headers: {
			'Tus-Resumable': '1.0.0',
			'Upload-Length': String(data.length),
			'Upload-Metadata': `filename ${b64(name)},parent_id ${b64(parentId)},on_conflict ${b64('rename')}`
		}
	});
	expect(made.status()).toBe(201);
	const done = await page.request.patch(made.headers()['location'], {
		headers: { 'Tus-Resumable': '1.0.0', 'Upload-Offset': '0', 'Content-Type': 'application/offset+octet-stream' },
		data
	});
	expect(done.status()).toBe(204);
	return done.headers()['kept-node-id'] as string;
}

// Finding 1: renaming a top-level folder to "KeptBox Vault" is refused instead of hiding it.
test('a folder at the top of My files cannot be renamed to KeptBox Vault', async ({ page }) => {
	const root = await login(page);
	const created = await (await page.request.post(`/api/v1/nodes/${root}/children`, { data: { name: 'StayVisible', kind: 'dir' } })).json();
	await page.goto('/');
	const row = page.getByRole('row').filter({ has: page.getByText('StayVisible', { exact: true }) });
	await expect(row).toBeVisible();
	await row.getByRole('button', { name: /More actions/ }).click();
	await page.getByRole('menuitem', { name: 'Rename' }).click();
	const dialog = page.getByRole('dialog');
	await dialog.getByRole('textbox').fill('KeptBox Vault');
	await dialog.getByRole('button', { name: 'Rename' }).click();
	await expect(page.getByText(/kept by the vault/i)).toBeVisible({ timeout: 10_000 });
	await expect(row).toBeVisible();
	// Clean up.
	await page.request.delete(`/api/v1/nodes/${created.id}`, { headers: { 'If-Match': String(created.rev) } });
});

// Finding 4: viewing an AVIF through a download-limited share link does not ask for a 2048px thumbnail
// or exhaust the link's single allowed download.
test('viewing an AVIF on a link with download limit 1 does not waste a download on a 2048px thumbnail', async ({ browser, page }) => {
	const root = await login(page);
	const folder = await (await page.request.post(`/api/v1/nodes/${root}/children`, { data: { name: 'AvifShare', kind: 'dir' } })).json();
	// Minimal bytes with .avif name; server sets image/avif and cannot decode thumbnails for it.
	const fileId = await uploadFile(page, folder.id, 'holiday.avif', 'fake-avif-bytes');
	const link = await (await page.request.post(`/api/v1/nodes/${folder.id}/links`, { data: { allow_download: true, max_downloads: 1 } })).json();

	const ctx = await browser.newContext();
	const visitor = await ctx.newPage();
	const thumbRequests: string[] = [];
	let contentStatus = 0;
	visitor.on('request', (r) => {
		if (r.url().includes('/thumbnail') && r.url().includes('size=2048')) thumbRequests.push(r.url());
	});
	visitor.on('response', (r) => {
		if (r.url().includes(`/nodes/${fileId}/content`)) contentStatus = r.status();
	});

	await visitor.goto(`/s/${link.token}`);
	await visitor.getByText('holiday.avif', { exact: true }).click();
	await expect.poll(() => contentStatus, { timeout: 15_000 }).toBe(200);
	expect(thumbRequests).toEqual([]);
	await ctx.close();
});

// Finding 6: an unfinished upload through a public link never persists the link token or file name in localStorage.
test('an unfinished upload on a public link leaves neither the token nor the file name in localStorage', async ({ browser, page }) => {
	const root = await login(page);
	const folder = await (await page.request.post(`/api/v1/nodes/${root}/children`, { data: { name: 'DropBox', kind: 'dir' } })).json();
	const link = await (await page.request.post(`/api/v1/nodes/${folder.id}/links`, { data: { allow_upload: true } })).json();

	const ctx = await browser.newContext();
	const visitor = await ctx.newPage();
	let patchSeen = false;
	await visitor.route(`**/api/v1/public/${link.token}/uploads/*`, (route) => {
		if (route.request().method() === 'PATCH') {
			patchSeen = true;
			return route.abort('failed');
		}
		return route.continue();
	});

	await visitor.goto(`/s/${link.token}`);
	await visitor.locator('input[type="file"]').setInputFiles([{ name: 'invoice-scan.pdf', mimeType: 'application/pdf', buffer: Buffer.alloc(1024, 65) }]);
	await expect.poll(() => patchSeen, { timeout: 15_000 }).toBe(true);
	await visitor.waitForTimeout(1200); // longer than Uploads' 1s saveStore debounce
	const stored = await visitor.evaluate(() => localStorage.getItem('kept-uploads'));
	expect(stored ?? '').not.toContain(link.token);
	expect(stored ?? '').not.toContain('invoice-scan.pdf');
	await ctx.close();
});

// Finding 8: "Save to a folder…" numbers instead of overwriting an existing local file.
test('Save to a folder numbers a clashing file instead of overwriting it', async ({ page }) => {
	const root = await login(page);
	await uploadFile(page, root, 'save-clash.txt', 'new content from keptbox');

	await page.addInitScript(() => {
		const files: Record<string, string> = { 'save-clash.txt': 'existing local file' };
		(window as unknown as Record<string, unknown>).__savedFiles = files;
		(window as unknown as Record<string, unknown>).showDirectoryPicker = async () => ({
			async getFileHandle(name: string, opts?: { create?: boolean }) {
				if (!opts?.create && !(name in files)) throw new DOMException('not found', 'NotFoundError');
				if (opts?.create && !(name in files)) files[name] = '';
				return {
					async createWritable() {
						let buf = '';
						return new WritableStream<Uint8Array>({
							write(chunk) {
								buf += new TextDecoder().decode(chunk);
							},
							close() {
								files[name] = buf;
							}
						});
					}
				};
			}
		});
	});

	await page.goto('/');
	const row = page.getByRole('row').filter({ has: page.getByText('save-clash.txt', { exact: true }) });
	await expect(row).toBeVisible();
	await row.getByRole('button', { name: /More actions/ }).click();
	await page.getByRole('menuitem', { name: 'Save to a folder…' }).click();
	await expect(page.getByText('1 saved')).toBeVisible({ timeout: 15_000 });

	const files = await page.evaluate(() => (window as unknown as { __savedFiles: Record<string, string> }).__savedFiles);
	expect(files['save-clash.txt']).toBe('existing local file');
	expect(files['save-clash (2).txt']).toBe('new content from keptbox');
});
