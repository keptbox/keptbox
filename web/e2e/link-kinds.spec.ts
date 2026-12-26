import { expect, test, type Page } from '@playwright/test';
import { signedIn } from './helpers.ts';
import { readEndings } from '../src/lib/endings.ts';

// An upload link that takes some kinds of files only (ADR 0112), as its owner sets it and as a stranger meets it.
const account = { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' };
const pdf = Buffer.from('%PDF-1.7\n1 0 obj\nendobj\nstartxref\n9\n%%EOF\n'), zip = Buffer.from('PK\x03\x04 an archive');
const file = (name: string, buffer: Buffer) => ({ name, mimeType: 'application/octet-stream', buffer });

test.describe.configure({ mode: 'serial' });
let page: Page, box = '', name = '';
test.beforeAll(async ({ browser }) => {
	page = await browser.newPage();
	await page.request.post('/api/v1/setup', { data: account }); // refused once set up
	await signedIn(page.request, account);
	const root = (await (await page.request.get('/api/v1/me')).json()).root_id;
	name = `Homework ${Date.now()}`;
	box = (await (await page.request.post(`/api/v1/nodes/${root}/children`, { data: { name, kind: 'dir' } })).json()).id;
});
test.afterAll(() => page.close());

test('endings are read as people type them', () => {
	expect(readEndings('zip, .STL;*.7z zip')).toEqual(['.zip', '.stl', '.7z']);
	expect(readEndings('tar.gz')).toEqual(['.gz']);
	expect(readEndings('pdf '.repeat(31))).toEqual(['.pdf']); // the same one again is no other
	for (const none of ['', ' , ', 'p/df', 'a*', 'şey', '-a', 'a'.repeat(17), Array.from({ length: 31 }, (_, i) => `a${i}`).join(' ')]) expect(readEndings(none), none).toBeNull();
});

test('a link for PDF takes a PDF, and nothing that only calls itself one', async ({ browser }) => {
	await page.goto('/');
	await page.getByRole('row').filter({ hasText: name }).click({ button: 'right' });
	await page.getByRole('menuitem', { name: 'Share link…' }).click();
	const dlg = page.getByRole('dialog', { name: `Share ${name}` });
	await expect(dlg.getByLabel('Kinds of files')).toHaveCount(0); // for looking there is nothing to choose
	await dlg.getByLabel(/Upload only/).check();
	await dlg.getByLabel('Kinds of files').selectOption({ label: 'Only PDF' });
	await dlg.getByRole('button', { name: 'Create and copy link' }).click();
	const address = dlg.getByRole('textbox', { name: 'Link', exact: true });
	await expect(address).toHaveCount(1);
	await expect(dlg.getByText(/Takes only: PDF/)).toBeVisible();

	const stranger = await (await browser.newContext()).newPage();
	await stranger.goto(await address.inputValue());
	await expect(stranger.getByTestId('takes-only')).toHaveText('Takes only: PDF');
	const pick = stranger.locator('input[type=file]');
	await expect(pick).toHaveAttribute('accept', '.pdf');
	await pick.setInputFiles([file('mine.pdf', pdf), file('stuff.zip', zip), file('stuff.pdf', zip)]);
	const line = (name: string) => stranger.getByRole('listitem').filter({ hasText: name });
	await expect(line('mine.pdf').getByLabel('Sent')).toBeVisible();
	await expect(line('stuff.zip')).toContainText('this link does not take files of this kind');
	await expect(line('stuff.pdf')).toContainText('this file is not what its name says, so this link does not take it');
	const there = await (await page.request.get(`/api/v1/nodes/${box}/children`)).json();
	expect(there.items.map((n: { name: string }) => n.name)).toEqual(['mine.pdf']);

	// Why, in the language of whoever sends.
	const turkish = await (await browser.newContext({ locale: 'tr-TR' })).newPage();
	await turkish.goto(await address.inputValue());
	await turkish.locator('input[type=file]').setInputFiles([file('stuff.zip', zip), file('stuff.pdf', zip)]);
	const satir = (name: string) => turkish.getByRole('listitem').filter({ hasText: name });
	await expect(satir('stuff.zip')).toContainText('Bu bağlantı bu tür dosyaları kabul etmiyor');
	await expect(satir('stuff.pdf')).toContainText('Dosyanın içeriği uzantısıyla uyuşmadığı için');
	await turkish.context().close();

	// Its owner changes the kinds: endings of their own, and not words that are none.
	await dlg.getByRole('button', { name: 'Change this link' }).click();
	const form = dlg.getByRole('form', { name: 'Change link' });
	await expect(form.getByLabel('Kinds of files')).toHaveValue('.pdf');
	await form.getByLabel('Kinds of files').selectOption({ label: 'Other endings…' });
	await form.getByLabel('Endings', { exact: true }).fill('zip/stl');
	await form.getByRole('button', { name: 'Save' }).click();
	await expect(form).toBeVisible();
	await form.getByLabel('Endings', { exact: true }).fill('zip, STL');
	await form.getByRole('button', { name: 'Save' }).click();
	await expect(form).toHaveCount(0);
	await expect(dlg.getByText(/Takes only: ZIP, STL/)).toBeVisible();
	await stranger.reload();
	await expect(stranger.getByTestId('takes-only')).toHaveText('Takes only: ZIP, STL');
	await stranger.locator('input[type=file]').setInputFiles([file('stuff.zip', zip)]);
	await expect(line('stuff.zip').getByLabel('Sent')).toBeVisible();

	// Songs, too.
	await dlg.getByRole('button', { name: 'Change this link' }).click();
	await form.getByLabel('Kinds of files').selectOption({ label: 'Audio and music' });
	await form.getByRole('button', { name: 'Save' }).click();
	await expect(dlg.getByText(/Takes only: Audio and music/)).toBeVisible();
	await stranger.reload();
	await expect(stranger.getByTestId('takes-only')).toHaveText('Takes only: Audio and music');
	await stranger.locator('input[type=file]').setInputFiles([file('song.mp3', Buffer.from('ID3\x03\x00 la la')), file('stuff.zip', zip)]);
	await expect(line('song.mp3').getByLabel('Sent')).toBeVisible();
	await expect(line('stuff.zip')).toContainText('this link does not take files of this kind');
	await dlg.getByRole('button', { name: 'Change this link' }).click();
	await expect(form.getByLabel('Kinds of files')).toHaveValue('audio');
	await form.getByLabel('Kinds of files').selectOption({ label: 'Other endings…' });
	await form.getByLabel('Endings', { exact: true }).fill('zip, STL');
	await form.getByRole('button', { name: 'Save' }).click();
	await expect(form).toHaveCount(0);

	// And every kind again.
	await dlg.getByRole('button', { name: 'Change this link' }).click();
	await expect(form.getByLabel('Endings', { exact: true })).toHaveValue('zip, stl');
	await form.getByLabel('Kinds of files').selectOption({ label: 'All files' });
	await form.getByRole('button', { name: 'Save' }).click();
	await expect(form).toHaveCount(0);
	await expect(dlg.getByText(/Takes only/)).toHaveCount(0);
	await stranger.reload();
	await expect(stranger.getByRole('heading', { name: `Send files to “${name}”` })).toBeVisible();
	await expect(stranger.getByTestId('takes-only')).toHaveCount(0);
	await stranger.context().close();
});

test('uploads turned on later have a limit to start with, as a new link has', async () => {
	const link = await (await page.request.post(`/api/v1/nodes/${box}/links`, { data: { allow_download: true, name: 'Later' } })).json();
	await page.goto('/');
	await page.getByRole('row').filter({ hasText: name }).click({ button: 'right' });
	await page.getByRole('menuitem', { name: 'Share link…' }).click();
	const dlg = page.getByRole('dialog', { name: `Share ${name}` });
	await dlg.getByRole('button', { name: /^Later/ }).click();
	const form = dlg.getByRole('form', { name: 'Change link' });
	await expect(form.getByLabel('Total upload limit')).toHaveCount(0);
	await form.getByLabel('People can add files').check();
	await expect(form.getByLabel('Total upload limit')).toHaveValue(String(1024 ** 3));
	await form.getByLabel('Kinds of files').selectOption({ label: 'Photos and videos' });
	await form.getByRole('button', { name: 'Save' }).click();
	await expect(form).toHaveCount(0);
	const all = (await (await page.request.get(`/api/v1/nodes/${box}/links`)).json()).items;
	expect(all.find((l: { id: string }) => l.id === link.id)).toMatchObject({ allow_download: true, allow_upload: true, max_upload_bytes: 1024 ** 3, upload_types: ['media'] });
});
