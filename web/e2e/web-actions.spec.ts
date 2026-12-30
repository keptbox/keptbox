import { expect, test, type Page } from './test.ts';
import { signedIn } from './helpers.ts';

// What the owner's second test asked for, on the web.
test.describe.configure({ mode: 'serial' });

const account = { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' };

let page: Page;
let root = '';

test.beforeAll(async ({ browser }) => {
	page = await browser.newPage();
	await page.request.post('/api/v1/setup', { data: account }); // refused once set up
	await signedIn(page.request, account);
	root = (await (await page.request.get('/api/v1/me')).json()).root_id;
});

test.afterAll(() => page.close());

async function put(name: string, text: string, parent = root, replace = false): Promise<string> {
	const b64 = (s: string) => Buffer.from(s).toString('base64');
	const made = await page.request.post('/api/v1/uploads', {
		headers: { 'Tus-Resumable': '1.0.0', 'Upload-Length': String(text.length), 'Upload-Metadata': `filename ${b64(name)},parent_id ${b64(parent)}${replace ? `,on_conflict ${b64('replace')}` : ''}` }
	});
	const done = await page.request.patch(made.headers()['location'], { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Offset': '0', 'Content-Type': 'application/offset+octet-stream' }, data: Buffer.from(text) });
	expect(done.status()).toBe(204);
	return done.headers()['kept-node-id'];
}

async function putBytes(name: string, data: Buffer, parent = root) {
	const b64 = (s: string) => Buffer.from(s).toString('base64');
	const made = await page.request.post('/api/v1/uploads', { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Length': String(data.length), 'Upload-Metadata': `filename ${b64(name)},parent_id ${b64(parent)}` } });
	const done = await page.request.patch(made.headers()['location'], { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Offset': '0', 'Content-Type': 'application/offset+octet-stream' }, data });
	expect(done.status()).toBe(204);
}

// A small zip, stored without compression: enough for a Takeout's few files (K1103).
class AdmZipLike {
	private files: { name: Buffer; data: Buffer }[] = [];
	add(name: string, text: string) {
		this.files.push({ name: Buffer.from(name), data: Buffer.from(text) });
	}
	private static crc(b: Buffer) {
		let c = ~0;
		for (const x of b) {
			c ^= x;
			for (let k = 0; k < 8; k++) c = (c >>> 1) ^ (0xedb88320 & -(c & 1));
		}
		return ~c >>> 0;
	}
	bytes(): Buffer {
		const parts: Buffer[] = [], central: Buffer[] = [];
		let at = 0;
		for (const f of this.files) {
			const crc = AdmZipLike.crc(f.data);
			const local = Buffer.alloc(30);
			local.writeUInt32LE(0x04034b50, 0); local.writeUInt16LE(20, 4); local.writeUInt32LE(crc, 14);
			local.writeUInt32LE(f.data.length, 18); local.writeUInt32LE(f.data.length, 22); local.writeUInt16LE(f.name.length, 26);
			const head = Buffer.alloc(46);
			head.writeUInt32LE(0x02014b50, 0); head.writeUInt16LE(20, 4); head.writeUInt16LE(20, 6); head.writeUInt32LE(crc, 16);
			head.writeUInt32LE(f.data.length, 20); head.writeUInt32LE(f.data.length, 24); head.writeUInt16LE(f.name.length, 28); head.writeUInt32LE(at, 42);
			parts.push(local, f.name, f.data);
			central.push(head, f.name);
			at += 30 + f.name.length + f.data.length;
		}
		const dir = Buffer.concat(central), end = Buffer.alloc(22);
		end.writeUInt32LE(0x06054b50, 0); end.writeUInt16LE(this.files.length, 8); end.writeUInt16LE(this.files.length, 10);
		end.writeUInt32LE(dir.length, 12); end.writeUInt32LE(at, 16);
		return Buffer.concat([...parts, dir, end]);
	}
}

const folder = async (name: string): Promise<string> => (await (await page.request.post(`/api/v1/nodes/${root}/children`, { data: { name, kind: 'dir', exist_ok: true } })).json()).id;
const names = async (id: string) => ((await (await page.request.get(`/api/v1/nodes/${id}/children`)).json()).items as { name: string }[]).map((n) => n.name);
const row = (name: string) => page.getByRole('row').filter({ has: page.getByText(name, { exact: true }) });

async function act(name: string, item: string) {
	await row(name).getByRole('button', { name: /More actions/ }).click();
	await page.getByRole('menuitem', { name: item }).click();
}

async function pick(folderName: string, button: string) {
	const dialog = page.getByRole('dialog');
	await dialog.getByRole('button', { name: folderName }).click();
	await dialog.getByRole('button', { name: button }).click();
}

/** The sort panel (K1742): the order chosen by its name; a second click on it turns it. */
async function sortBy(p: Page, label: string) {
	await p.getByRole('button', { name: 'Sort by' }).click();
	await p.getByRole('menuitemradio', { name: label }).click();
	await p.keyboard.press('Escape');
}

test('the folder to move to is found by its name, and its path leads back up', async () => {
	const outer = await folder('Outer place'), inner = (await (await page.request.post(`/api/v1/nodes/${outer}/children`, { data: { name: 'Inner place', kind: 'dir' } })).json()).id as string;
	const taken = await folder('Taken along');
	await page.request.post(`/api/v1/nodes/${taken}/children`, { data: { name: 'Own place', kind: 'dir' } });
	await page.goto('/');
	await act('Taken along', 'Move to…');
	const dialog = page.getByRole('dialog', { name: 'Move to…' });
	const list = dialog.getByRole('list', { name: 'Folders' });
	await dialog.getByRole('searchbox', { name: 'Find a folder' }).fill('place');
	// Where each is stands below its name; what lies inside the folder being moved is not offered.
	await expect(list.getByRole('button', { name: 'Inner place' })).toContainText('My files › Outer place');
	await expect(list.getByRole('button', { name: 'Own place' })).toHaveCount(0);
	await expect(dialog.getByRole('button', { name: 'Move here' })).toBeDisabled();
	// Escape leaves the search, not the chooser.
	await page.keyboard.press('Escape');
	await expect(list.getByRole('button', { name: 'Outer place' })).toBeVisible();
	await dialog.getByRole('searchbox', { name: 'Find a folder' }).fill('inner');
	await list.getByRole('button', { name: 'Inner place' }).click();
	const path = dialog.getByRole('navigation', { name: 'Breadcrumb' });
	await expect(path.locator('[aria-current]')).toHaveText('Inner place');
	await path.getByRole('button', { name: 'Outer place' }).click();
	await list.getByRole('button', { name: 'Inner place' }).click();
	await expect(list).toContainText('No folders here');
	await dialog.getByRole('button', { name: 'Move here' }).click();
	await expect(page.getByText('Moved “Taken along”')).toBeVisible();
	expect(await names(inner)).toContain('Taken along');
});

test('a file can be copied and moved to a folder chosen from a list', async () => {
	const place = await folder('Destination');
	await put('copied.txt', 'a copy');
	await put('moved.txt', 'moved');
	await page.goto('/');

	await act('copied.txt', 'Copy to…');
	await pick('Destination', 'Copy here');
	await expect(page.getByText('Copied “copied.txt”')).toBeVisible();
	expect(await names(place)).toContain('copied.txt');
	expect(await names(root)).toContain('copied.txt');

	await act('moved.txt', 'Move to…');
	await pick('Destination', 'Move here');
	await expect(page.getByText('Moved “moved.txt”')).toBeVisible();
	expect(await names(place)).toContain('moved.txt');
	expect(await names(root)).not.toContain('moved.txt');
});

test('a folder cannot be chosen as its own place', async () => {
	await page.goto('/');
	await act('Destination', 'Move to…');
	await expect(page.getByRole('dialog').getByRole('button', { name: 'Destination' })).toHaveCount(0);
	await page.keyboard.press('Escape');
});

test('Move to… uses the room a computer has, and a click outside closes it; a drag out of it does not (K1127, K1130)', async () => {
	await page.goto('/');
	await act('Destination', 'Move to…');
	const box = page.getByRole('dialog', { name: 'Move to…' });
	await expect(box).toBeVisible();
	const r = (await box.boundingBox())!;
	expect(r.width).toBeGreaterThan(600);
	expect(r.height).toBeGreaterThan(450);
	// Selecting text from inside to the dimmed ground keeps it open.
	await page.mouse.move(r.x + 40, r.y + 24);
	await page.mouse.down();
	await page.mouse.move(r.x - 20, r.y + 24, { steps: 4 });
	await page.mouse.up();
	await expect(box).toBeVisible();
	// A click on the dimmed ground closes it.
	await page.mouse.click(r.x + r.width + 30, r.y + 10);
	await expect(box).toHaveCount(0);
	// A pointing hand over what does something.
	expect(await row('Destination').getByRole('button', { name: /More actions/ }).evaluate((e) => getComputedStyle(e).cursor)).toBe('pointer');
});

test('Shared links and Recent: a search, the large list with pictures, and an upload opened from the tray (K1131, K1138, K1139)', async () => {
	const one = await put('findable-link.txt', 'a'), other = await put('other-link.txt', 'b');
	for (const id of [one, other]) await page.request.post(`/api/v1/nodes/${id}/links`, { data: { allow_download: true } });
	await page.goto('/links');
	await expect(page.getByText('other-link.txt')).toBeVisible();
	await page.getByRole('searchbox', { name: 'Search shared links' }).fill('FINDABLE');
	await expect(page.getByText('findable-link.txt')).toBeVisible();
	await expect(page.getByText('other-link.txt')).toHaveCount(0);
	await page.getByRole('searchbox', { name: 'Search shared links' }).fill('nothing like it');
	await expect(page.getByText('Nothing found')).toBeVisible();
	await page.getByRole('searchbox', { name: 'Search shared links' }).fill('');
	// The large list: bigger pictures, the choice the folders have too.
	await page.getByRole('button', { name: 'Large list' }).click();
	expect((await page.locator('[data-link-picture]').first().boundingBox())!.width).toBeGreaterThan(55);
	await page.goto('/recent');
	await expect(page.getByRole('button', { name: 'Large list' })).toHaveAttribute('aria-pressed', 'true');
	expect((await page.locator('[data-recent-row]').first().boundingBox())!.height).toBeGreaterThan(64); // h-20 at this page's rem
	await page.getByRole('button', { name: 'List view' }).click();
	expect((await page.locator('[data-recent-row]').first().boundingBox())!.height).toBeLessThan(56);

	// An upload in the tray opens with a click on it, where it went.
	await page.goto('/');
	await page.locator('input[type=file][multiple]:not([accept])').setInputFiles([{ name: 'from-the-tray.txt', mimeType: 'text/plain', buffer: Buffer.from('opened') }]);
	const tray = page.getByLabel('Uploads');
	// The name alone, once it is up: while it goes, "Cancel from-the-tray.txt" has the name in it too.
	await tray.getByRole('button', { name: 'from-the-tray.txt', exact: true }).click();
	await expect(page.getByRole('dialog', { name: 'from-the-tray.txt' })).toBeVisible();
	await page.keyboard.press('Escape');
	await tray.getByRole('button', { name: 'Close', exact: true }).click();
});

test('Shared with me is searched by name or by whom (K1131)', async ({ browser }) => {
	await page.request.post('/api/v1/admin/users', { data: { username: 'sharer', email: 'sharer@example.com', password: 'a long enough password', is_admin: false, quota_bytes: null } });
	const ctx = await browser.newContext({ baseURL: new URL(page.url()).origin });
	const p = await ctx.newPage();
	await signedIn(p.request, { username: 'sharer', password: 'a long enough password' });
	const theirRoot = (await (await p.request.get('/api/v1/me')).json()).root_id;
	for (const name of ['Recipes', 'Holidays']) {
		const id = (await (await p.request.post(`/api/v1/nodes/${theirRoot}/children`, { data: { name, kind: 'dir' } })).json()).id;
		await p.request.post(`/api/v1/nodes/${id}/members`, { data: { username: account.username, can_add: true, can_change: false, can_delete: false } });
	}
	await ctx.close();
	await page.goto('/shared');
	const list = page.getByRole('list', { name: 'Shared folders' });
	await expect(list.getByText('Recipes')).toBeVisible();
	await page.getByRole('searchbox', { name: 'Search shared with me' }).fill('reci');
	await expect(list.getByText('Recipes')).toBeVisible();
	await expect(list.getByText('Holidays')).toHaveCount(0);
	await page.getByRole('searchbox', { name: 'Search shared with me' }).fill('sharer');
	await expect(list.getByText('Holidays')).toBeVisible();
});

// The folders left out of Photos list the ones shared with me too, each switched on or off there; one whose
// access was taken away is gone from it (K1710).
test('the Photos list of folders left out has those shared with me, each with its switch (K1710)', async ({ browser }) => {
	await page.request.post('/api/v1/admin/users', { data: { username: 'sharer-k1710', email: 'sharer-k1710@example.com', password: 'a long enough password', is_admin: false, quota_bytes: null } });
	const me = (await (await page.request.get('/api/v1/me')).json()).user.id as string;
	const ctx = await browser.newContext({ baseURL: new URL(page.url()).origin });
	const p = await ctx.newPage();
	await signedIn(p.request, { username: 'sharer-k1710', password: 'a long enough password' });
	const theirRoot = (await (await p.request.get('/api/v1/me')).json()).root_id;
	const shared = (await (await p.request.post(`/api/v1/nodes/${theirRoot}/children`, { data: { name: 'Family K1710', kind: 'dir' } })).json()).id as string;
	await p.request.post(`/api/v1/nodes/${shared}/members`, { data: { username: account.username, can_add: true, can_change: false, can_delete: false } });

	await page.goto('/type/media');
	await page.getByRole('button', { name: 'Choose folders' }).click();
	const dialog = page.getByRole('dialog', { name: 'Choose folders' });
	const box = dialog.getByRole('checkbox', { name: 'Show Family K1710 in Photos' });
	await expect(box).not.toBeChecked();
	await box.check();
	const inPhotos = async () => ((await (await page.request.get('/api/v1/shared-with-me')).json()).folders as { node: { id: string }; in_photos: boolean }[]).find((f) => f.node.id === shared)?.in_photos;
	await expect.poll(inPhotos).toBe(true);
	await dialog.getByRole('button', { name: 'Close' }).click();

	// Their access taken away: gone from the list.
	await p.request.delete(`/api/v1/nodes/${shared}/members/${me}`);
	await ctx.close();
	await page.reload();
	await page.getByRole('button', { name: 'Choose folders' }).click();
	await expect(page.getByRole('dialog', { name: 'Choose folders' }).getByRole('button', { name: 'Close' })).toBeVisible();
	await expect(page.getByRole('dialog', { name: 'Choose folders' }).getByText('Family K1710')).toHaveCount(0);
	await page.getByRole('dialog', { name: 'Choose folders' }).getByRole('button', { name: 'Close' }).click();
});

test('Rewind: a date first, on a calendar of the days there are, then the folders as My files shows them (K1137, K1201)', async () => {
	const place = await folder(`Rewind ${Date.now()}`);
	await put('plan.txt', 'first plan', place);
	await page.waitForTimeout(1100);
	const then = Date.now();
	await page.waitForTimeout(1100);
	await put('plan.txt', 'the second, longer plan', place, true);
	await put('later.txt', 'came after', place);
	await page.goto('/');
	await page.getByRole('link', { name: 'Rewind' }).click();
	// The date in the middle of the page, not at its edge.
	const field = page.getByRole('button', { name: 'Choose a date to go back to' });
	await expect(field).toBeVisible();
	const box = (await field.boundingBox())!, view = page.viewportSize()!;
	expect(Math.abs(box.x + box.width / 2 - (240 + (view.width - 240) / 2))).toBeLessThan(40);
	await field.click();
	const cal = page.getByRole('dialog', { name: 'Choose a date' });
	await expect(cal).toBeVisible();
	// Only the days there is something for: everything here began today, so today alone, with a dot.
	await expect(cal.locator('[data-day="on"]')).toHaveCount(1);
	await expect(cal.locator('[data-day="on"] [data-changed]')).toHaveCount(1);
	await expect(cal.getByRole('button', { name: 'Previous month' })).toBeDisabled();
	await expect(cal.getByRole('button', { name: 'Rewind' })).toBeDisabled(); // no day yet
	await cal.locator('[data-day="on"]').click();
	await cal.getByRole('button', { name: 'Rewind' }).click();
	await expect(page).toHaveURL(/\/rewind\?time=\d+/);
	await expect(page.locator('[data-date]')).toBeVisible();
	// The folder at the moment between the two versions: as My files lists it.
	await page.goto(`/rewind?time=${then}&folder=${place}`);
	await expect(page.getByRole('heading', { level: 1 })).toHaveText('Rewind');
	await expect(page.locator('[data-date]')).toContainText(String(new Date(then).getFullYear()));
	const region = page.getByRole('region', { name: 'As it was' });
	const planRow = region.getByRole('row').filter({ hasText: 'plan.txt' });
	await expect(planRow).toBeVisible();
	await expect(region.getByText('later.txt')).toHaveCount(0);
	await expect(planRow).toContainText('Changed since');
	await expect(planRow).toContainText('10 B'); // its size then
	await page.getByRole('button', { name: 'Large list' }).click(); // the views of My files
	await expect(planRow).toBeVisible();
	await page.getByRole('button', { name: 'List view' }).click();
	await page.getByRole('searchbox', { name: 'Search in this folder' }).fill('nothing such');
	await expect(page.getByText('Nothing found')).toBeVisible();
	await page.getByRole('searchbox', { name: 'Search in this folder' }).fill('');
	await planRow.hover();
	await planRow.getByRole('button', { name: 'Bring back this version' }).click();
	await expect(page.getByText('Brought back')).toBeVisible();
	await expect.poll(async () => (await page.request.get(`/api/v1/nodes/${(await (await page.request.get(`/api/v1/nodes/${place}/children`)).json()).items.find((n: { name: string }) => n.name === 'plan.txt').id}/content`)).text()).toBe('first plan');
	// The path leads back up.
	await page.getByRole('navigation', { name: 'Breadcrumb' }).getByRole('button', { name: 'My files' }).click();
	await expect(page).toHaveURL(new RegExp(`folder=${root}`));
});

test('Rewind: "Make it as it was then" asks first, then puts the folder back to that moment (K1728)', async () => {
	const place = await folder(`Back then ${Date.now()}`);
	await put('kept-then.txt', 'was there', place);
	await page.waitForTimeout(1100);
	const then = Date.now();
	await page.waitForTimeout(1100);
	await put('came-later.txt', 'not there then', place);
	await page.goto(`/rewind?time=${then}&folder=${place}`);
	await page.getByRole('button', { name: 'Make it as it was then' }).click();
	const dialog = page.getByRole('dialog', { name: 'Go back to a date' });
	// What it will do, shown at once, and the question before it is done.
	await expect(dialog.getByText('Newer items moved to the trash: 1')).toBeVisible();
	await expect(dialog.getByText(/^Are you sure\?/)).toBeVisible();
	await dialog.getByRole('button', { name: 'Go back' }).click();
	await expect(dialog).toHaveCount(0);
	const names = async () => ((await (await page.request.get(`/api/v1/nodes/${place}/children`)).json()).items as { name: string }[]).map((n) => n.name);
	await expect.poll(names).toEqual(['kept-then.txt']);
	await expect(page).toHaveURL(new RegExp(`/folder/${place}$`)); // the folder as it is now
});

test('a folder goes back from its own menu: its days on the calendar, or another folder chosen there', async () => {
	const name = `Own days ${Date.now()}`, place = await folder(name);
	await put('here.txt', 'here', place);
	await page.goto('/');
	await page.getByRole('row').filter({ hasText: name }).getByRole('button', { name: /More actions/ }).click();
	const asked = page.waitForRequest((r) => r.url().includes(`/me/rewind?folder=${place}`));
	await page.getByRole('menuitem', { name: 'Go back to a date…' }).click();
	await asked;
	await expect(page).toHaveURL(new RegExp(`/rewind\\?folder=${place}$`));
	const which = page.locator('[data-folder]');
	await expect(which).toContainText(name);
	await page.getByRole('button', { name: 'Choose a date to go back to' }).click();
	const cal = page.getByRole('dialog', { name: 'Choose a date' });
	await expect(cal.locator('[data-changed]')).toHaveCount(1);
	await cal.locator('[data-day="on"]').last().click();
	await cal.getByRole('button', { name: 'Rewind' }).click();
	await expect(page).toHaveURL(new RegExp(`time=\\d+&folder=${place}`)); // that folder's, not all files'
	await expect(page.getByRole('navigation', { name: 'Breadcrumb' })).toContainText(name);
	// And from the open folder's own menu.
	await page.goto(`/folder/${place}`);
	await page.locator('[data-folder-more]').click();
	await page.getByRole('menuitem', { name: 'Go back to a date…' }).click();
	await expect(which).toContainText(name);
	// All of it, chosen on the page itself.
	await page.goto(`/rewind?folder=${place}`);
	await which.click();
	await page.getByRole('dialog', { name: 'Choose a folder' }).getByRole('button', { name: 'Choose', exact: true }).click();
	await expect(which).toContainText('My files');
});

// Office files read in the browser (K1743), each with its own icon; what a file of anyone's brings is
// cleaned: a link that would run script, markup in a cell, are shown as nothing and as text.
test('Word, Excel and PowerPoint are previewed in the browser, safely, with their own icons', async () => {
	const JSZip = (await import('jszip')).default;
	const XLSX = await import('xlsx');
	const zipOf = async (files: Record<string, string>) => {
		const z = new JSZip();
		for (const [name, text] of Object.entries(files)) z.file(name, text);
		return Buffer.from(await z.generateAsync({ type: 'nodebuffer' }));
	};
	const rel = (id: string, type: string, target: string, external = false) => `<Relationship Id="${id}" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/${type}" Target="${target}"${external ? ' TargetMode="External"' : ''}/>`;
	const rels = (...r: string[]) => `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">${r.join('')}</Relationships>`;
	const docx = await zipOf({
		'[Content_Types].xml': '<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>',
		'_rels/.rels': rels(rel('rId1', 'officeDocument', 'word/document.xml')),
		'word/_rels/document.xml.rels': rels(rel('rId7', 'styles', 'styles.xml'), rel('rId9', 'hyperlink', 'javascript:document.title=1', true), rel('rId8', 'hyperlink', 'https://example.org/', true)),
		'word/document.xml': '<?xml version="1.0" encoding="UTF-8"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><w:body><w:p><w:r><w:t>Hello from Word K1743</w:t></w:r></w:p><w:p><w:hyperlink r:id="rId9"><w:r><w:t>evil link</w:t></w:r></w:hyperlink></w:p><w:p><w:hyperlink r:id="rId8"><w:r><w:t>good link</w:t></w:r></w:hyperlink></w:p><w:p><w:pPr><w:pStyle w:val="Evil"/></w:pPr><w:r><w:t>styled line</w:t></w:r></w:p></w:body></w:document>',
		// A colour that closes its rule and goes on with rules for the whole page (the review before the release, 14 #5).
		'word/styles.xml': `<?xml version="1.0" encoding="UTF-8"?><w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:style w:type="paragraph" w:styleId="Evil"><w:name w:val="Evil"/><w:rPr><w:color w:val="000} dialog button, h1, :host { opacity: 0.01 !important; contain: none !important } .docx-wrapper::after { content: 'over it all'; position: fixed; inset: 0; z-index: 99999; background: red } x { color: red"/></w:rPr></w:style></w:styles>`
	});
	const book = XLSX.utils.book_new();
	XLSX.utils.book_append_sheet(book, XLSX.utils.aoa_to_sheet([['Name', 'Amount'], ['<img src=x onerror="document.title=1">', 42]]), 'Money');
	XLSX.utils.book_append_sheet(book, XLSX.utils.aoa_to_sheet([['second sheet cell']]), 'Other');
	const xlsx = Buffer.from(XLSX.write(book, { type: 'buffer', bookType: 'xlsx' }));
	const pptx = await zipOf({
		'[Content_Types].xml': '<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="xml" ContentType="application/xml"/></Types>',
		'ppt/presentation.xml': '<?xml version="1.0" encoding="UTF-8"?><p:presentation xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><p:sldIdLst><p:sldId id="256" r:id="rId2"/><p:sldId id="257" r:id="rId3"/></p:sldIdLst></p:presentation>',
		'ppt/_rels/presentation.xml.rels': rels(rel('rId2', 'slide', 'slides/slide1.xml'), rel('rId3', 'slide', 'slides/slide2.xml')),
		'ppt/slides/slide1.xml': '<?xml version="1.0" encoding="UTF-8"?><p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><p:cSld><p:spTree><p:sp><p:nvSpPr><p:nvPr><p:ph type="title"/></p:nvPr></p:nvSpPr><p:txBody><a:p><a:r><a:t>Slide title K1743</a:t></a:r></a:p></p:txBody></p:sp><p:sp><p:txBody><a:p><a:r><a:t>a point on it</a:t></a:r></a:p></p:txBody></p:sp></p:spTree></p:cSld></p:sld>',
		'ppt/slides/slide2.xml': '<?xml version="1.0" encoding="UTF-8"?><p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><p:cSld><p:spTree><p:sp><p:txBody><a:p><a:r><a:t>the second slide</a:t></a:r></a:p></p:txBody></p:sp></p:spTree></p:cSld></p:sld>'
	});
	await putBytes('report-k1743.docx', docx);
	await putBytes('money-k1743.xlsx', xlsx);
	await putBytes('deck-k1743.pptx', pptx);
	await page.goto('/');
	// Their own icons, in their own colours.
	for (const [name, type, colour] of [['report-k1743.docx', 'word', '#2f74e0'], ['money-k1743.xlsx', 'sheet', '#1e9e5a'], ['deck-k1743.pptx', 'slides', '#e8622c']]) {
		await expect(row(name).locator(`svg[data-type="${type}"] path[fill="${colour}"]`)).toBeAttached();
	}
	const title = await page.title();
	const openFile = async (name: string) => {
		await page.goto('/');
		await row(name).getByRole('button', { name: /More actions/ }).click();
		await page.getByRole('menuitem', { name: 'Preview' }).click();
	};
	await openFile('report-k1743.docx');
	const viewer = page.locator('dialog[open]');
	await expect(viewer.getByText('Hello from Word K1743')).toBeVisible();
	await expect(viewer.locator('[data-office] a[href^="javascript"]')).toHaveCount(0);
	await expect(viewer.locator('[data-office] a[href="https://example.org/"]')).toHaveAttribute('rel', /noopener/);
	// What its styles say stays within what is drawn of it, and that within its box.
	const close = viewer.getByRole('button', { name: 'Close' }).first();
	expect(await viewer.locator('[data-office]').evaluate((box) => {
		const drawn = [...box.querySelectorAll('div')].find((d) => d.shadowRoot)!;
		return [...drawn.shadowRoot!.querySelectorAll('style')].some((s) => s.textContent!.includes('over it all'));
	})).toBe(true); // it did get in
	expect(await close.evaluate((b) => getComputedStyle(b).opacity)).toBe('1');
	expect(await close.evaluate((b) => {
		const r = b.getBoundingClientRect();
		return b.contains(document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2));
	})).toBe(true);
	await viewer.getByText('evil link').evaluate((a: HTMLElement) => a.click());
	expect(await page.title()).toBe(title);
	await page.keyboard.press('Escape');
	// The workbook: its sheets as tabs, the cell's markup as text.
	await openFile('money-k1743.xlsx');
	await expect(viewer.getByRole('tab', { name: 'Money' })).toHaveAttribute('aria-selected', 'true');
	await expect(viewer.locator('[data-office] td').filter({ hasText: '<img src=x' })).toBeVisible();
	await expect(viewer.locator('[data-office] td img')).toHaveCount(0);
	expect(await page.title()).toBe(title);
	await viewer.getByRole('tab', { name: 'Other' }).click();
	await expect(viewer.getByText('second sheet cell')).toBeVisible();
	await page.keyboard.press('Escape');
	// The deck: its slides, in order, as their text.
	await openFile('deck-k1743.pptx');
	const slides = viewer.getByRole('list', { name: 'Slides' });
	await expect(slides.getByRole('listitem')).toHaveCount(2);
	await expect(slides.getByRole('listitem').first()).toContainText('Slide title K1743');
	await expect(slides.getByRole('listitem').nth(1)).toContainText('the second slide');
	await page.keyboard.press('Escape');
});

// Anybody can have made the file: one of 300 KB that unpacks to 300 MB, and a workbook whose sheets each have one cell far out.
test('an Office file made to fill the browser is not read, and a workbook draws only the sheet that is looked at', async () => {
	test.setTimeout(90_000); // making the two files here takes most of the time
	const JSZip = (await import('jszip')).default;
	const z = new JSZip();
	z.file('word/document.xml', Buffer.alloc(300 << 20, ' '));
	const bomb = await z.generateAsync({ type: 'nodebuffer', compression: 'DEFLATE' });
	expect(bomb.length).toBeLessThan(1 << 20);
	const XLSX = await import('xlsx'), book = XLSX.utils.book_new();
	for (let i = 0; i < 200; i++) {
		const far = XLSX.utils.aoa_to_sheet([[`first of ${i}`]]);
		if (i !== 0 && i !== 7) {
			far['CV2000'] = { t: 's', v: 'far' };
			far['!ref'] = 'A1:CV2000';
		}
		XLSX.utils.book_append_sheet(book, far, `S${i}`);
	}
	await putBytes('zz-bomb.docx', bomb);
	await putBytes('zz-far.xlsx', Buffer.from(XLSX.write(book, { type: 'buffer', bookType: 'xlsx', compression: true })));
	const openFile = async (name: string) => {
		await page.goto('/');
		await row(name).getByRole('button', { name: /More actions/ }).click();
		await page.getByRole('menuitem', { name: 'Preview' }).click();
	};
	const viewer = page.locator('dialog[open]');
	await openFile('zz-bomb.docx');
	await expect(viewer.getByRole('alert')).toContainText('This file is too large to read here');
	await openFile('zz-far.xlsx');
	await expect(viewer.getByText('first of 0', { exact: true })).toBeVisible({ timeout: 12_000 });
	await viewer.getByRole('tab', { name: 'S7', exact: true }).click();
	await expect(viewer.getByText('first of 7', { exact: true })).toBeVisible({ timeout: 12_000 });
	await page.keyboard.press('Escape');
});

// The owner's list of 2026-11-22 evening, on the web (K1732–K1741).
test('Photos as one grid by size; the own photos of an album have the bar of Photos, taken out and deleted with Undo; several albums deleted together (K1732–K1737)', async () => {
	test.setTimeout(90_000); // twice it waits for an Undo's while to pass
	const small = await put('k1735-small.jpg', 'x', root);
	const big = await put('k1735-big.jpg', 'x'.repeat(5000), root);
	// One grid, no days, by size: the largest first.
	await page.goto('/type/images');
	await page.getByRole('radiogroup', { name: 'Layout' }).getByRole('radio', { name: 'Grid' }).click();
	await expect(page.locator('h2[data-day]')).toHaveCount(0);
	await page.getByRole('combobox', { name: 'Sort by' }).selectOption('size');
	await expect(page.locator('[data-photo-grid] [data-node]').first()).toHaveAttribute('data-node', big);
	await page.getByRole('button', { name: 'Descending order' }).click();
	await expect(page.locator('[data-photo-grid] [data-node]').last()).toHaveAttribute('data-node', big);
	await page.getByRole('radiogroup', { name: 'Layout' }).getByRole('radio', { name: 'Day' }).click();
	await expect(page.locator('h2[data-day]').first()).toBeVisible();

	// An album: one's own photos chosen have Photos' bar; taken out at once, back with Undo, nothing sent.
	const made = await (await page.request.post('/api/v1/albums', { data: { name: 'Undo K1736', items: [small, big] } })).json();
	const deletes: string[] = [];
	// Taken out in one request (K1774): those it names.
	page.on('request', (r) => r.method() === 'POST' && r.url().includes(`/albums/${made.id}/items/remove`) && deletes.push(...(r.postDataJSON().ids as string[])));
	await page.goto(`/albums/${made.id}`);
	await page.locator(`[data-node="${small}"]`).getByRole('checkbox').click({ force: true });
	const bar = page.getByRole('toolbar', { name: 'Selection' });
	for (const name of ['Download', 'Add to album', 'Move to…', 'Move to trash', 'Remove from album']) await expect(bar.getByRole('button', { name })).toBeVisible();
	await bar.getByRole('button', { name: 'Remove from album' }).click();
	await expect(page.locator(`[data-node="${small}"]`)).toHaveCount(0);
	await page.getByRole('button', { name: 'Undo' }).click();
	await expect(page.locator(`[data-node="${small}"]`)).toBeVisible();
	await page.waitForTimeout(500);
	expect(deletes).toEqual([]);
	// Left alone, it goes when the toast does.
	await page.locator(`[data-node="${small}"]`).getByRole('checkbox').click({ force: true });
	await bar.getByRole('button', { name: 'Remove from album' }).click();
	await expect.poll(() => deletes.length, { timeout: 15_000 }).toBe(1);
	expect((await page.request.get(`/api/v1/nodes/${small}`)).status()).toBe(200); // the photo stays

	// A photo moved to the trash from the viewer goes at once; Undo brings it back (K1737).
	await page.goto('/type/images');
	await page.locator(`[data-node="${big}"]`).click();
	await page.locator('dialog[open]').getByRole('button', { name: 'Move to trash' }).click();
	await expect(page.getByRole('button', { name: 'Undo' })).toBeVisible();
	const inTrash = async () => ((await (await page.request.get('/api/v1/trash')).json()).items as { id: string }[]).some((n) => n.id === big);
	await expect.poll(inTrash).toBe(true);
	await page.getByRole('button', { name: 'Undo' }).click();
	await expect.poll(inTrash).toBe(false);

	// Several albums chosen with their boxes and deleted together, with Undo (K1734).
	const other = await (await page.request.post('/api/v1/albums', { data: { name: 'Also K1734', items: [] } })).json();
	await page.goto('/albums');
	for (const name of ['Undo K1736', 'Also K1734']) await page.getByRole('checkbox', { name: `Select ${name}` }).click({ force: true });
	await page.getByRole('toolbar', { name: 'Selection' }).getByRole('button', { name: 'Delete' }).click();
	await expect(page.locator('[data-album]').filter({ hasText: /K1736|K1734/ })).toHaveCount(0);
	await page.getByRole('button', { name: 'Undo' }).click();
	await expect(page.locator('[data-album]').filter({ hasText: /K1736|K1734/ })).toHaveCount(2);
	for (const name of ['Undo K1736', 'Also K1734']) await page.getByRole('checkbox', { name: `Select ${name}` }).click({ force: true });
	await page.getByRole('toolbar', { name: 'Selection' }).getByRole('button', { name: 'Delete' }).click();
	await expect.poll(async () => (await page.request.get(`/api/v1/albums/${other.id}`)).status(), { timeout: 15_000 }).toBe(404);
	expect((await page.request.get(`/api/v1/albums/${made.id}`)).status()).toBe(404);
	expect((await page.request.get(`/api/v1/nodes/${big}`)).status()).toBe(200);
});

// 2026-12-23, the owner: the administration was one long page where the text in photos was not found, and nothing
// said what the server was doing.
test('administration has a tab for each subject, and says first what the server is doing', async () => {
	let read = 1200;
	await page.route('**/api/v1/admin/photo-text', (r) => (r.request().method() === 'GET' ? r.fulfill({ json: { available: true, on: true, read, photos: 4800 } }) : r.fallback()));
	await page.route('**/api/v1/admin/faces', (r) => (r.request().method() === 'GET' ? r.fulfill({ json: { available: true, opencv: '5', model: 'off', scanned: 0, photos: 4800 } }) : r.fallback()));
	await page.goto('/admin');
	const tab = (name: string) => page.getByRole('tab', { name, exact: true });
	await expect(tab('Overview')).toHaveAttribute('aria-selected', 'true');
	const work = page.getByRole('region', { name: 'What the server is doing' });
	await expect(work.getByRole('button', { name: /Text in photos/ })).toContainText('Working: 1,200 of 4,800 photos read');
	await expect(work.getByRole('button', { name: /Faces in photos/ })).toContainText('Off');
	read = 4800; // followed while it works
	await expect(work.getByRole('button', { name: /Text in photos/ })).toContainText('Done: all 4,800 photos read', { timeout: 9000 });
	// From there to where it is turned on and off.
	await work.getByRole('button', { name: /Text in photos/ }).click();
	await expect(tab('Photos and search')).toHaveAttribute('aria-selected', 'true');
	await expect(page).toHaveURL(/#photos$/);
	const cards = (await page.locator('[data-admin-cards] > section').evaluateAll((all) => all.map((e) => e.getAttribute('aria-label')))) as string[];
	expect(cards).toEqual(['Faces in photos', 'Text in photos']);
	await page.reload();
	await expect(tab('Photos and search')).toHaveAttribute('aria-selected', 'true');
	await page.unrouteAll({ behavior: 'ignoreErrors' });
	for (const [name, there] of [['People', 'Add person'], ['Storage and backup', 'Attach a disk'], ['Server', 'Save and reload']] as const) {
		await expect(page.getByRole('button', { name: there })).toHaveCount(0);
		await tab(name).click();
		await expect(page.getByRole('button', { name: there })).toBeVisible();
	}
	// The note of a new version leads to its card, also from this page itself.
	await tab('People').click();
	await page.evaluate(() => (location.hash = 'updates'));
	await expect(page.getByRole('region', { name: 'Updates' })).toBeInViewport();
	// On a phone the tabs scroll sideways, not the page.
	const size = page.viewportSize()!;
	await page.setViewportSize({ width: 360, height: 740 });
	expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(360);
	await page.setViewportSize(size);
});

test('the admin page on the whole width, and the search of the shared pages in sight (K1739, K1741)', async () => {
	await page.goto('/admin#photos');
	// Both measured again until what is above them has loaded: between two looks it still moved them.
	await expect(async () => {
		const faces = (await page.getByRole('region', { name: 'Faces in photos' }).boundingBox())!;
		const text = (await page.getByRole('region', { name: 'Text in photos' }).boundingBox())!;
		expect(Math.abs(faces.y - text.y)).toBeLessThan(4); // side by side
		expect(text.x).toBeGreaterThan(faces.x + faces.width - 1);
	}).toPass({ timeout: 5000 });
	for (const [path, label] of [['/shared', 'Search shared with me'], ['/links', 'Search shared links']] as const) {
		await page.goto(path);
		const search = page.getByRole('searchbox', { name: label });
		if (!(await search.count())) continue; // nothing to search on this server: no box
		const box = (await search.boundingBox())!;
		const title = (await page.getByRole('heading', { level: 1 }).boundingBox())!;
		expect(box.y).toBeGreaterThan(title.y); // under the title, in a row of its own
		expect(box.width).toBeGreaterThan(300);
	}
});

test('a folder has no way into the vault, which holds files', async () => {
	await page.goto('/');
	await row('Destination').getByRole('button', { name: /More actions/ }).click();
	await expect(page.getByRole('menuitem', { name: 'Move to…' })).toBeVisible();
	await expect(page.getByRole('menuitem', { name: 'Move to vault' })).toHaveCount(0);
	await page.keyboard.press('Escape');
});

test('selected files have their actions in the bar', async () => {
	await page.goto('/');
	await row('copied.txt').getByRole('checkbox').click({ force: true });
	const bar = page.getByRole('toolbar', { name: 'Selection' });
	for (const name of ['Move to…', 'Move to vault', 'Compress', 'Move to trash']) await expect(bar.getByRole('button', { name })).toBeVisible();
	await page.keyboard.press('Escape');
});

test('a search result is shown in its folder, its row pointed out', async () => {
	await page.goto('/search?q=moved.txt');
	await row('moved.txt').click();
	await page.waitForURL(/show=/);
	await expect(page.locator('[data-found]')).toContainText('moved.txt');
});

test('the desktop program opens a file with its share or versions dialog (K1817)', async () => {
	const id = await put('from-the-desktop.txt', 'D');
	await page.goto(`/folder/${root}?show=${id}&do=share`);
	await expect(page.getByRole('dialog', { name: 'Share from-the-desktop.txt' })).toBeVisible();
	await page.keyboard.press('Escape');
	await page.goto(`/folder/${root}?show=${id}&do=versions`);
	await expect(page.getByRole('dialog', { name: 'Version history of from-the-desktop.txt' })).toBeVisible();
	await page.keyboard.press('Escape');
	await page.goto(`/folder/${root}?show=${id}&do=anything-else`);
	await expect(page.locator('[data-found]')).toContainText('from-the-desktop.txt');
	await expect(page.getByRole('dialog')).toHaveCount(0);
});

test('in the trash: search, open a folder, bring back what is chosen to its place (K815)', async () => {
	const box = await folder('Trashed box');
	await put('keep-me.txt', 'KEEP', box);
	await put('leave-me.txt', 'LEAVE', box);
	const node = await (await page.request.get(`/api/v1/nodes/${box}`)).json();
	await page.request.delete(`/api/v1/nodes/${box}`, { headers: { 'If-Match': `"${node.rev}"` } });
	await page.goto('/trash');
	await page.getByRole('searchbox', { name: 'Search the trash' }).fill('keep-me');
	await expect(row('keep-me.txt')).toBeVisible(); // found inside the trashed folder
	await page.getByRole('searchbox', { name: 'Search the trash' }).fill('');
	await row('Trashed box').getByRole('button', { name: /More actions/ }).click();
	await page.getByRole('menuitem', { name: 'Open' }).click();
	await expect(page.getByRole('navigation', { name: 'Breadcrumb' })).toContainText('Trashed box');
	await page.getByRole('checkbox', { name: 'Select keep-me.txt' }).click();
	await page.getByRole('toolbar', { name: 'Selection' }).getByRole('button', { name: 'Restore' }).click();
	await expect(row('keep-me.txt')).toHaveCount(0);
	await expect(row('leave-me.txt')).toBeVisible(); // the rest stays in the trash
	expect(await names(root)).toContain('Trashed box'); // made again where it was
	const again = ((await (await page.request.get('/api/v1/nodes/' + root + '/children')).json()).items as { id: string; name: string }[]).find((n) => n.name === 'Trashed box')!;
	expect(await names(again.id)).toEqual(['keep-me.txt']);
});

test('the trash says how long an item stays', async () => {
	const id = await put('doomed.txt', 'soon gone');
	const node = await (await page.request.get(`/api/v1/nodes/${id}`)).json();
	await page.request.delete(`/api/v1/nodes/${id}`, { headers: { 'If-Match': `"${node.rev}"` } });
	await page.goto('/trash');
	await expect(row('doomed.txt')).toContainText(/\d+ days left/);
});

test('on a phone the plus menu comes up from the bottom, across (K726)', async () => {
	await page.setViewportSize({ width: 390, height: 780 });
	await page.goto('/');
	const plus = page.getByRole('button', { name: 'Add', exact: true });
	expect(Math.round((await plus.boundingBox())!.width)).toBe(54); // a quarter smaller than 72
	await plus.click();
	// The Add sheet (K1308), from the bottom and across; with no touch, a computer's four on top.
	const sheet = page.getByRole('dialog', { name: 'Add' });
	const menu = (await sheet.boundingBox())!;
	expect(Math.round(menu.y + menu.height)).toBe(780);
	expect(Math.round(menu.width)).toBe(390);
	await expect(sheet.getByRole('list', { name: 'Most used' }).getByRole('button')).toHaveText(['Photos', 'Files', 'Folder', 'New folder']);
	await page.keyboard.press('Escape');
	await expect(sheet).toHaveCount(0);
	await page.setViewportSize({ width: 1360, height: 860 });
});

test('several chosen go out as one link: those, and nothing beside them (K813)', async ({ browser }) => {
	const place = await folder('Several');
	const ids: string[] = [];
	for (const [name, body] of [['one.txt', 'ONE'], ['two.txt', 'TWO'], ['not-me.txt', 'NOT ME']]) ids.push(await put(name, body, place));
	await page.goto(`/folder/${place}`);
	await page.getByRole('checkbox', { name: 'Select one.txt' }).click();
	await page.getByRole('checkbox', { name: 'Select two.txt' }).click();
	await page.getByRole('toolbar', { name: 'Selection' }).getByRole('button', { name: 'Share link…' }).click();
	const dlg = page.getByRole('dialog', { name: 'One link for 2 items' });
	await dlg.getByRole('button', { name: 'Create and copy link' }).click();
	const url = await dlg.getByRole('textbox', { name: 'Link' }).inputValue();
	expect(url).toContain('/s/');
	await dlg.getByRole('button', { name: 'Close' }).click();
	const stranger = await browser.newContext({ baseURL: new URL(page.url()).origin });
	const visitor = await stranger.newPage();
	await visitor.goto(new URL(url).pathname);
	await expect(visitor.getByRole('row').filter({ hasText: 'one.txt' })).toBeVisible();
	await expect(visitor.getByRole('row').filter({ hasText: 'two.txt' })).toBeVisible();
	await expect(visitor.getByRole('row').filter({ hasText: 'not-me.txt' })).toHaveCount(0);
	const token = new URL(url).pathname.split('/').pop();
	expect((await visitor.request.get(`/api/v1/public/${token}/nodes/${ids[2]}/content`)).status()).toBe(404);
	await stranger.close();

	// The same two to someone on this server, each of them, and both with a heart (K907).
	await page.request.post('/api/v1/admin/users', { data: { username: 'several-friend', email: 'several-friend@example.com', password: 'a long enough password', is_admin: false, quota_bytes: null } });
	await page.getByRole('row').filter({ hasText: 'one.txt' }).click({ button: 'right' });
	await page.getByRole('menuitem', { name: 'Share with people…' }).click();
	const people = page.getByRole('dialog', { name: 'Share 2 items with people' });
	await people.getByRole('combobox', { name: 'Name or username' }).fill('several-friend');
	await people.getByRole('button', { name: 'Share', exact: true }).click();
	await expect(people.getByText('several-friend has 2 of them now')).toBeVisible();
	await people.getByRole('button', { name: 'Close' }).first().click();
	await page.getByRole('row').filter({ hasText: 'one.txt' }).click({ button: 'right' });
	await page.getByRole('menuitem', { name: 'Add to favorites' }).click();
	// On a wide screen the heart is the row's own button, pressed.
	await expect(page.getByRole('row').filter({ hasText: 'one.txt' }).getByRole('button', { name: 'Remove from favorites' })).toBeAttached();
	await expect(page.getByRole('row').filter({ hasText: 'two.txt' }).getByRole('button', { name: 'Remove from favorites' })).toBeAttached();
	for (const id of ids.slice(0, 2)) await page.request.delete(`/api/v1/nodes/${id}/favorite`); // the Favorites test starts with none
});

test('a link\'s big folder comes in parts, and back goes up one folder (K901, K912)', async ({ browser }) => {
	const top = await folder('Link top');
	const inner = (await (await page.request.post(`/api/v1/nodes/${top}/children`, { data: { name: 'Big inside', kind: 'dir' } })).json()).id;
	const link = await (await page.request.post(`/api/v1/nodes/${top}/links`, { data: { allow_download: true } })).json();
	const many = Array.from({ length: 1200 }, (_, i) => ({ id: `p${i}`, name: `pic-${String(i).padStart(4, '0')}.jpg`, kind: 'file', size: 1, mime: 'image/jpeg', rev: 1, mtime: 1000 }));
	const stranger = await browser.newContext({ baseURL: new URL(page.url()).origin });
	const visitor = await stranger.newPage();
	const asked: string[] = [];
	let release!: () => void;
	const held = new Promise<void>((r) => (release = r));
	await visitor.route(`**/api/v1/public/${link.token}/nodes/${inner}/children*`, async (route) => {
		const u = new URL(route.request().url());
		asked.push(u.search);
		const offset = Number(u.searchParams.get('offset') ?? 0), limit = Number(u.searchParams.get('limit') ?? many.length);
		if (offset > 0) await held; // the rest held back: the first part must show without it
		return route.fulfill({ json: { items: many.slice(offset, offset + limit), total: many.length } });
	});
	await visitor.goto(`/s/${link.token}`);
	await visitor.getByRole('row').filter({ hasText: 'Big inside' }).click();
	await expect(visitor.getByRole('row').filter({ hasText: 'pic-0000.jpg' })).toBeVisible();
	await expect(visitor.getByRole('status')).toContainText('300 of 1,200 loaded');
	expect(asked[0]).toBe('?offset=0&limit=300');
	release();
	await expect(visitor.getByRole('status')).toHaveCount(0);
	// Back: up to the folder before, still on the link's page.
	await visitor.goBack();
	await expect(visitor.getByRole('row').filter({ hasText: 'Big inside' })).toBeVisible();
	await expect(visitor).toHaveURL(new RegExp(`/s/${link.token}$`));
	await stranger.close();
});

test('a shared folder can be downloaded whole', async () => {
	const place = await folder('Destination');
	const link = await (await page.request.post(`/api/v1/nodes/${place}/links`, { data: { allow_download: true } })).json();
	const visitor = await page.context().browser()!.newPage();
	await visitor.goto(`/s/${link.token}`);
	const [d] = await Promise.all([visitor.waitForEvent('download'), visitor.getByRole('link', { name: 'Download all' }).click()]);
	expect(d.suggestedFilename()).toBe('Destination.zip');
	await visitor.close();
});

test('a link\'s page: choose some, take them as one zip, sort, a grid, and save them into one\'s own files (K729)', async ({ browser }) => {
	const place = await folder('Holiday shared');
	for (const [name, body] of [['a-first.txt', 'one'], ['b-second.txt', 'two two'], ['c-third.txt', 'three three three']]) await put(name, body, place);
	const link = await (await page.request.post(`/api/v1/nodes/${place}/links`, { data: { allow_download: true } })).json();
	// A stranger: choose two, one zip of just those; no saving without an account.
	const stranger = await browser.newContext({ baseURL: new URL(page.url()).origin });
	const visitor = await stranger.newPage();
	await visitor.goto(`/s/${link.token}`);
	const rows = visitor.getByRole('row');
	await expect(rows.filter({ hasText: 'c-third.txt' })).toBeVisible();
	await visitor.getByRole('checkbox', { name: 'Select a-first.txt' }).check();
	await visitor.getByRole('checkbox', { name: 'Select c-third.txt' }).check();
	const bar = visitor.getByRole('toolbar', { name: 'Selection' });
	await expect(bar).toContainText('2 selected');
	// Select all and Clear as on one's own pages; back ends the choosing, not the page (K814).
	await bar.getByRole('button', { name: 'Select all' }).click();
	await expect(bar).toContainText('3 selected');
	await visitor.goBack();
	await expect(bar).toBeHidden();
	await expect(visitor).toHaveURL(new RegExp(`/s/${link.token}$`));
	// A row's ⋮ starts choosing with it.
	await rows.filter({ hasText: 'a-first.txt' }).getByRole('button', { name: /More actions/ }).click();
	await visitor.getByRole('menuitem', { name: 'Select' }).click();
	await visitor.getByRole('checkbox', { name: 'Select c-third.txt' }).check();
	await expect(bar).toContainText('2 selected');
	const zipped = bar.getByRole('link', { name: 'Download as zip' });
	const href = (await zipped.getAttribute('href'))!;
	const res = await visitor.request.get(href);
	expect(res.status()).toBe(200);
	const body = (await res.body()).toString('latin1');
	expect(body).toContain('a-first.txt');
	expect(body).toContain('c-third.txt');
	expect(body).not.toContain('b-second.txt');
	await expect(bar.getByRole('button', { name: /Save/ })).toHaveCount(0);
	// Sorted by size, largest first; then as a grid (the view's controls are there when nothing is chosen).
	await bar.getByRole('button', { name: 'Clear selection' }).click();
	await sortBy(visitor, 'Size');
	await expect
		.poll(async () => {
			const all = (await rows.allTextContents()).join('|');
			return all.indexOf('c-third') < all.indexOf('b-second') && all.indexOf('b-second') < all.indexOf('a-first');
		})
		.toBe(true);
	await sortBy(visitor, 'Name');
	await visitor.getByRole('button', { name: 'Grid view' }).click();
	await expect(visitor.getByRole('gridcell').filter({ hasText: 'b-second.txt' })).toBeVisible();
	await visitor.getByRole('button', { name: 'List view' }).click();
	await stranger.close();

	// Signed in on this server: the chosen go into one's own My files.
	await page.goto(`/s/${link.token}`);
	await page.getByRole('checkbox', { name: 'Select b-second.txt' }).check();
	await page.getByRole('toolbar', { name: 'Selection' }).getByRole('button', { name: 'Save the selected to My files' }).click();
	await expect(page.getByRole('status')).toContainText('“b-second.txt” is in your files now.');
	await page.goto('/');
	await expect(page.getByRole('row').filter({ hasText: 'b-second.txt' })).toBeVisible();
});

// A JPEG that says when and where it was taken, as a phone's does.
function photo(date: string, placed = true): Buffer {
	const text = Buffer.from(`${date}\0`);
	const u16 = (v: number) => { const b = Buffer.alloc(2); b.writeUInt16LE(v); return b; };
	const u32 = (v: number) => { const b = Buffer.alloc(4); b.writeUInt32LE(v); return b; };
	const entry = (tag: number, kind: number, count: number, value: Buffer) => Buffer.concat([u16(tag), u16(kind), u32(count), value, Buffer.alloc(4 - value.length)]);
	const rationals = (...v: number[]) => Buffer.concat(v.flatMap((n) => [u32(n), u32(1)]));
	const topAt = 8, exifAt = topAt + 2 + 24 + 4, gpsAt = exifAt + 2 + 12 + 4, dataAt = gpsAt + 2 + 48 + 4;
	const lat = rationals(41, 0, 36), lon = rationals(29, 0, 0);
	const tiff = Buffer.concat([
		Buffer.from('II'), u16(42), u32(topAt),
		u16(2), entry(0x8769, 4, 1, u32(exifAt)), entry(placed ? 0x8825 : 0x9999, 4, 1, u32(gpsAt)), u32(0),
		u16(1), entry(0x9003, 2, text.length, u32(dataAt)), u32(0),
		u16(4), entry(1, 2, 2, Buffer.from('N\0')), entry(2, 5, 3, u32(dataAt + text.length)), entry(3, 2, 2, Buffer.from('E\0')), entry(4, 5, 3, u32(dataAt + text.length + 24)), u32(0),
		text, lat, lon
	]);
	const seg = Buffer.concat([Buffer.from('Exif\0\0'), tiff]);
	const size = Buffer.alloc(2);
	size.writeUInt16BE(seg.length + 2);
	return Buffer.concat([Buffer.from([0xff, 0xd8, 0xff, 0xe1]), size, seg, Buffer.from([0xff, 0xd9])]);
}

test('a photo of this date in an earlier year shows on the Photos page', async () => {
	const now = new Date(), pad = (n: number) => String(n).padStart(2, '0');
	const year = now.getFullYear() - 3;
	await putBytes('memory.jpg', photo(`${year}:${pad(now.getMonth() + 1)}:${pad(now.getDate())} 10:00:00`));
	const url = `/api/v1/me/on-this-day?month=${now.getMonth() + 1}&day=${now.getDate()}&year=${now.getFullYear()}`;
	await expect.poll(async () => (await (await page.request.get(url)).json()).items.length, { timeout: 40_000 }).toBe(1);
	await page.goto('/type/images');
	const memories = page.getByRole('region', { name: 'On this day' });
	await expect(memories).toContainText('3 years ago');
	// It can be put away, stays away, and comes back from the view options.
	await memories.getByRole('button', { name: 'Hide' }).click();
	await expect(memories).toHaveCount(0);
	await page.reload();
	await expect(page.getByRole('heading', { name: 'Photos' })).toBeVisible();
	await expect(memories).toHaveCount(0);
	await page.getByRole('button', { name: 'View options' }).click();
	await page.getByRole('menuitem', { name: 'Show “On this day”' }).click();
	await expect(memories).toContainText('3 years ago');
	// A year is one tile, and a click plays it like a story.
	await putBytes('memory2.jpg', photo(`${year}:${pad(now.getMonth() + 1)}:${pad(now.getDate())} 11:00:00`, false)); // no place: the map tests count one
	await expect.poll(async () => (await (await page.request.get(url)).json()).items.length, { timeout: 40_000 }).toBe(2);
	await page.reload();
	await expect(memories.getByRole('listitem')).toHaveCount(1);
	await memories.getByRole('button', { name: '3 years ago' }).click();
	const story = page.getByRole('dialog', { name: 'On this day' });
	await expect(story).toContainText('3 years ago');
	await expect(story.getByTestId('memory-clock')).toHaveCount(1);
	const first = await story.getByRole('img').getAttribute('alt');
	await page.keyboard.press('ArrowRight');
	await expect(story.getByRole('img')).not.toHaveAttribute('alt', first!);
	await page.keyboard.press('ArrowLeft');
	await expect(story.getByRole('img')).toHaveAttribute('alt', first!);
	await page.keyboard.press('Escape');
	await expect(story).toHaveCount(0);
	// It goes on by itself, and closes after the last.
	await memories.getByRole('button', { name: '3 years ago' }).click();
	await page.keyboard.press('ArrowRight');
	await expect(story).toHaveCount(0, { timeout: 8000 });
	// Back leaves the story, and not the page under it.
	const here = page.url();
	await memories.getByRole('button', { name: '3 years ago' }).click();
	await expect(story).toBeVisible();
	await page.goBack();
	await expect(story).toHaveCount(0);
	expect(page.url()).toBe(here);
	await expect(memories).toBeVisible();
	// Swiping goes on and back; holding shows only the picture, letting go brings it all back.
	await memories.getByRole('button', { name: '3 years ago' }).click();
	const picture = story.getByRole('img');
	const box = (await picture.boundingBox())!;
	const firstAgain = await picture.getAttribute('alt');
	await page.mouse.move(box.x + box.width * 0.7, box.y + box.height / 2);
	await page.mouse.down();
	await page.waitForTimeout(450);
	await expect(story.getByRole('button', { name: 'Close' })).toHaveCSS('opacity', '0');
	await page.mouse.up();
	await expect(story.getByRole('button', { name: 'Close' })).toHaveCSS('opacity', '1');
	await expect(picture).toHaveAttribute('alt', firstAgain!); // it only let go
	await page.mouse.move(box.x + box.width * 0.7, box.y + box.height / 2);
	await page.mouse.down();
	await page.mouse.move(box.x + box.width * 0.3, box.y + box.height / 2, { steps: 4 });
	await page.mouse.up();
	await expect(picture).not.toHaveAttribute('alt', firstAgain!);
	await page.mouse.move(box.x + box.width * 0.3, box.y + box.height / 2);
	await page.mouse.down();
	await page.mouse.move(box.x + box.width * 0.7, box.y + box.height / 2, { steps: 4 });
	await page.mouse.up();
	await expect(picture).toHaveAttribute('alt', firstAgain!);
	// The icon goes to that day among all the photos, with no viewer on the way.
	await story.getByRole('button', { name: 'Show in Photos' }).click();
	await expect(story).toHaveCount(0);
	await expect(page.locator(`[data-node]`).filter({ hasText: firstAgain! }).first()).toBeInViewport();
	await expect(page.getByRole('button', { name: /close preview/i })).toHaveCount(0);
	// Before the photos have come, as in a big library still loading: it waits for that day, then goes
	// there and marks it (K1111).
	const slow = async (r: import('@playwright/test').Route) => {
		await new Promise((done) => setTimeout(done, 2500));
		await r.continue().catch(() => {});
	};
	await page.route('**/api/v1/files?*', slow);
	await page.reload();
	await memories.getByRole('button', { name: '3 years ago' }).click();
	await story.getByRole('button', { name: 'Show in Photos' }).click();
	await expect(page.locator('[data-pointed]')).toHaveCount(1, { timeout: 10_000 });
	await expect(page.locator('[data-pointed]')).toBeInViewport();
	await page.unroute('**/api/v1/files?*', slow);
});

test('the Photos page: tiles as big as chosen, and a rail with the years and months (K1129)', async () => {
	// Four hundred photos over three years, listed from here: no uploads needed.
	const day = 24 * 3600 * 1000, now = Date.now();
	const photos = Array.from({ length: 400 }, (_, i) => ({ id: `p${i}`, parent_id: root, name: `p${i}.jpg`, kind: 'file', size: 1, mime: 'image/jpeg', rev: 1, mtime: now - i * 3 * day, taken_at: now - i * 3 * day, created_at: now }));
	await page.route('**/api/v1/files?*', (route) => route.fulfill({ json: { items: photos, more: false } }));
	await page.route('**/api/v1/nodes/p*/thumbnail*', (route) => route.fulfill({ status: 404, body: '' }));
	await page.goto('/type/images');
	const tile = () => page.locator('[data-photo-grid] [data-node]').first();
	await expect(tile()).toBeVisible();
	const usual = (await tile().boundingBox())!.width;
	await page.getByRole('button', { name: 'Larger' }).click();
	await expect.poll(async () => (await tile().boundingBox())!.width).toBeGreaterThan(usual * 1.2);
	await page.reload();
	await expect(tile()).toBeVisible();
	expect((await tile().boundingBox())!.width).toBeGreaterThan(usual * 1.2); // remembered
	await page.getByRole('button', { name: 'Smaller' }).click();
	await page.getByRole('button', { name: 'Smaller' }).click();
	await expect.poll(async () => (await tile().boundingBox())!.width).toBeLessThan(usual * 0.85);
	await page.getByRole('button', { name: 'Larger' }).click(); // back as it was
	// The years are on the rail without touching it; over it, the month under the pointer.
	await expect(page.locator('[data-rail-year]').first()).toBeVisible();
	expect(await page.locator('[data-rail-year]').count()).toBeGreaterThanOrEqual(3);
	const rail = (await page.locator('[data-rail]').boundingBox())!;
	await page.mouse.move(rail.x + rail.width / 2, rail.y + rail.height * 0.6);
	await expect(page.locator('[data-rail-hover]')).toContainText(/\d{4}/);
	// A press there goes there.
	await page.mouse.down();
	await page.mouse.up();
	await expect.poll(() => page.locator('main').evaluate((m) => m.scrollTop)).toBeGreaterThan(1000);
	await page.unroute('**/api/v1/files?*');
	await page.unroute('**/api/v1/nodes/p*/thumbnail*');
});

// The owner, 2026-12-23: the date bar went by jumps, and there was no day, month and year as in the app.
test('the Photos page: the date bar moves it smoothly, and day, month and year keep one\'s place', async () => {
	const hour = 3600 * 1000, now = new Date(2026, 5, 20, 12).getTime();
	const photos = Array.from({ length: 6000 }, (_, i) => ({ id: `s${i}`, parent_id: root, name: `s${i}.jpg`, kind: 'file', size: 1, mime: 'image/jpeg', rev: 1, mtime: now - i * 5 * hour, taken_at: now - i * 5 * hour, created_at: now }));
	await page.route('**/api/v1/files?*', (route) => route.fulfill({ json: { items: photos, more: false } }));
	await page.route('**/api/v1/nodes/s*/thumbnail*', (route) => route.fulfill({ status: 404, body: '' }));
	await page.goto('/type/images');
	await expect(page.locator('[data-node="s0"]')).toBeVisible();
	expect(await page.locator('[data-node]').count()).toBeLessThan(400); // only what is near is drawn
	const main = page.locator('main'), at = () => main.evaluate((m) => m.scrollTop);
	const whole = await main.evaluate((m) => m.scrollHeight - m.clientHeight);

	// Held and moved a pixel at a time, the page goes a little further each time: no steps from day to day.
	const rail = (await page.locator('[data-rail]').boundingBox())!, x = rail.x + rail.width - 4;
	await page.mouse.move(x, rail.y + rail.height * 0.4);
	await page.mouse.down();
	await expect.poll(async () => Math.abs((await at()) / whole - 0.4)).toBeLessThan(0.02);
	const stops: number[] = [];
	for (let i = 1; i <= 8; i++) {
		await page.mouse.move(x, rail.y + rail.height * 0.4 + i);
		await page.waitForTimeout(350);
		stops.push(await at());
	}
	const steps = stops.slice(1).map((s, i) => s - stops[i]), one = whole / rail.height;
	for (const s of steps) expect(Math.abs(s - one)).toBeLessThan(one * 0.25);
	// By day the bar says the day, not only the month.
	await expect(page.locator('[data-rail-hover]')).toHaveText(/^\w+ \d{1,2}, \d{4}$/);
	await page.mouse.up();
	await page.mouse.move(300, 300);

	// Months in place of days: what was at the top is still there, and what the bar says is a month.
	const first = () => page.evaluate(() => {
		const top = document.querySelector('main')!.getBoundingClientRect().top + 60;
		return [...document.querySelectorAll<HTMLElement>('[data-node]')].map((e) => ({ id: Number(e.dataset.node!.slice(1)), y: e.getBoundingClientRect() })).find((e) => e.y.bottom > top)!.id;
	});
	const before = await first();
	const layout = page.getByRole('radiogroup', { name: 'Layout' });
	await layout.getByRole('radio', { name: 'Month' }).click();
	await expect(page.locator('h2[data-day]').first()).toHaveText(/^\w+ \d{4}$/);
	expect(Math.abs((await first()) - before)).toBeLessThan(40);
	await layout.getByRole('radio', { name: 'Year' }).click();
	await expect(page.locator('h2[data-day]').first()).toHaveText(/^\d{4}$/);
	expect(Math.abs((await first()) - before)).toBeLessThan(80);
	expect(await page.locator('[data-node]').count()).toBeLessThan(1500);
	await page.mouse.move(x, rail.y + rail.height * 0.5);
	await expect(page.locator('[data-rail-hover]')).toHaveText(/^\d{4}$/);
	await page.reload();
	await expect(layout.getByRole('radio', { name: 'Year' })).toBeChecked(); // remembered
	await layout.getByRole('radio', { name: 'Day' }).click();
	await expect(page.locator('h2[data-day]').first()).toHaveText(/\d/);

	// The very end is reached, and the last photo is there.
	await page.mouse.move(x, rail.y + rail.height * 0.5);
	await page.mouse.down();
	await page.mouse.move(x, rail.y + rail.height + 40, { steps: 5 });
	await page.mouse.up();
	await expect(page.locator('[data-node="s5999"]')).toBeInViewport();
	await page.unroute('**/api/v1/files?*');
	await page.unroute('**/api/v1/nodes/s*/thumbnail*');
});

// The owner, 2026-12-22: as wide as they are, a circle by the day's name, how long a film is.
test('the Photos page: rows of pictures as wide as they are, days side by side, a circle that chooses the day', async () => {
	const day = 24 * 3600 * 1000, noon = new Date(2026, 5, 20, 12).getTime(), now = Date.now();
	// Hashes of a picture lying (7:4), standing (4:7) and square; only their shape matters here.
	const shape = { lying: 0x8004, standing: 0x0004, square: 0x0007 };
	const hash = (s: keyof typeof shape) => Buffer.from([0x20, 0x08, 0x02, shape[s] & 255, shape[s] >> 8, ...Array(18).fill(0x77)]).toString('base64');
	const photo = (id: string, back: number, s: keyof typeof shape | '', more = {}) => ({ id, parent_id: root, name: `${id}.jpg`, kind: 'file', size: 1, mime: 'image/jpeg', rev: 1, mtime: noon - back * day, taken_at: noon - back * day, created_at: now, ...(s && { thumbhash: hash(s) }), ...more });
	const items = [
		photo('r0', 0, 'lying'), photo('r1', 0, 'standing'),
		photo('r2', 1, 'square', { name: 'film.mp4', mime: 'video/mp4', duration_ms: 271_000 }),
		...Array.from({ length: 13 }, (_, i) => photo(`r${i + 3}`, 2, (['lying', 'standing', 'square', ''] as const)[i % 4]))
	];
	await page.route('**/api/v1/files?*', (route) => route.fulfill({ json: { items, more: false } }));
	await page.route('**/api/v1/nodes/r*/thumbnail*', (route) => route.fulfill({ status: 404, body: '' }));
	// A strip of earlier years that comes in while the rows are measured would move them down.
	await page.route('**/api/v1/me/on-this-day?*', (route) => route.fulfill({ json: { items: [] } }));
	await page.goto('/type/images');
	const box = async (id: string) => (await page.locator(`[data-node="${id}"]`).boundingBox())!;
	await expect(page.locator('[data-node="r0"]')).toBeVisible();
	const [lying, standing, film] = [await box('r0'), await box('r1'), await box('r2')];
	expect(lying.width / lying.height).toBeCloseTo(7 / 4, 1);
	expect(standing.width / standing.height).toBeCloseTo(4 / 7, 1);
	expect(Math.abs(lying.height - standing.height)).toBeLessThan(1.5);
	expect(Math.abs(film.y - lying.y)).toBeLessThan(1.5); // the next day beside it
	expect(film.x).toBeGreaterThan(standing.x + standing.width);
	// The day with many: full rows end at one edge, each of one height, the last keeps the height chosen.
	const rows = new Map<number, { x: number; width: number; height: number }[]>();
	for (let i = 3; i < 16; i++) {
		const b = await box(`r${i}`);
		rows.set(Math.round(b.y), [...(rows.get(Math.round(b.y)) ?? []), b]);
	}
	const all = [...rows.values()];
	expect(all.length).toBeGreaterThan(1);
	const edge = (r: (typeof all)[number]) => r.at(-1)!.x + r.at(-1)!.width;
	const grid = (await page.locator('[data-photo-grid]').nth(2).boundingBox())!;
	for (const r of all) expect(Math.max(...r.map((b) => b.height)) - Math.min(...r.map((b) => b.height))).toBeLessThan(1.5);
	for (const r of all.slice(0, -1)) expect(Math.abs(edge(r) - (grid.x + grid.width))).toBeLessThan(1.5);
	expect(Math.abs(all.at(-1)![0].height - lying.height)).toBeLessThan(1.5);
	await expect(page.locator('[data-node="r2"] [data-duration]')).toHaveText('4:31');

	// The circle comes with the mouse, moves nothing below it, and chooses that day alone.
	const section = page.locator('section').filter({ has: page.locator('[data-node="r0"]') });
	const circle = section.getByRole('checkbox', { name: /^Select all of / });
	await expect(circle).toHaveCSS('opacity', '0');
	await section.locator('h2').hover();
	await expect(circle).toHaveCSS('opacity', '1');
	expect(await box('r0')).toEqual(lying);
	expect(await box('r2')).toEqual(film);
	// A day with one narrow picture has no more room than its name needs, and keeps it.
	const narrow = page.locator('section').filter({ has: page.locator('[data-node="r2"]') });
	const before = (await narrow.boundingBox())!;
	await narrow.locator('h2').hover();
	await page.waitForTimeout(300);
	expect((await narrow.boundingBox())!).toEqual(before);
	await section.locator('h2').hover();
	await circle.click();
	await expect(circle).toBeChecked();
	await expect(page.getByText('2 selected')).toBeVisible();
	await page.getByRole('checkbox', { name: 'Select r1.jpg' }).click();
	await expect(circle).toHaveAttribute('aria-checked', 'mixed');
	// While choosing, a day scrolled past its beginning keeps its name and circle in sight, under the bar.
	await page.setViewportSize({ width: 700, height: 420 });
	const long = page.locator('section').filter({ has: page.locator('[data-node="r3"]') });
	await page.locator('main').evaluate((m) => m.scrollTo(0, 700)); // only what is near is drawn
	await page.locator('[data-node="r12"]').evaluate((e) => e.scrollIntoView({ block: 'center' }));
	const bar = (await page.getByRole('toolbar', { name: 'Selection' }).boundingBox())!;
	const head = (await long.getByRole('checkbox', { name: /^Select all of / }).boundingBox())!;
	expect(head.y).toBeGreaterThanOrEqual(bar.y + bar.height);
	expect(head.y).toBeLessThan(bar.y + bar.height + 20);
	await page.setViewportSize({ width: 1360, height: 860 });
	await circle.click(); // part of it: the rest too
	await expect(circle).toBeChecked();
	await circle.click();
	await expect(circle).toHaveAttribute('aria-checked', 'false');
	await expect(page.getByText('2 selected')).toHaveCount(0);
	await page.unroute('**/api/v1/files?*');
	await page.unroute('**/api/v1/nodes/r*/thumbnail*');
	await page.unroute('**/api/v1/me/on-this-day?*');
});

test('Photos while a phone uploads: parts that shift and a day met twice still make a page, each photo once (K1102)', async () => {
	const day = 24 * 3600 * 1000, now = Date.now();
	const photo = (i: number, t: number) => ({ id: `q${i}`, parent_id: root, name: `q${i}.jpg`, kind: 'file', size: 1, mime: 'image/jpeg', rev: 1, mtime: t, taken_at: t, created_at: now });
	const all = Array.from({ length: 600 }, (_, i) => photo(i, now - i * day));
	all.splice(300, 0, photo(9999, now - 2 * day)); // an older day's photo again further down: its day met twice
	await page.route('**/api/v1/files?*', (route) => {
		const offset = Number(new URL(route.request().url()).searchParams.get('offset') ?? 0);
		// A photo came in meanwhile: the second part starts one too early, repeating the first's last.
		const from = offset === 0 ? 0 : offset - 1;
		const items = all.slice(from, offset === 0 ? 500 : all.length);
		return route.fulfill({ json: { items, more: offset === 0 } });
	});
	await page.route('**/api/v1/nodes/q*/thumbnail*', (route) => route.fulfill({ status: 404, body: '' }));
	const failed: string[] = [];
	const watch = (m: import('@playwright/test').ConsoleMessage) => m.type() === 'error' && /each_key_duplicate/.test(m.text()) && failed.push(m.text());
	page.on('console', watch);
	await page.goto('/type/images');
	await expect(page.locator('[data-node="q0"]')).toBeVisible();
	// Drawn as they come near: scrolled down until the photo the second part repeated is there, once.
	let down = 0;
	await expect
		.poll(
			async () => {
				await page.locator('main').evaluate((m, y) => m.scrollTo(0, y), (down += 2500));
				return page.locator('[data-node="q499"]').count();
			},
			{ timeout: 20_000 }
		)
		.toBe(1);
	await expect(page.getByText('Internal Error')).toHaveCount(0);
	expect(failed).toEqual([]);
	page.off('console', watch);
	await page.unroute('**/api/v1/files?*');
	await page.unroute('**/api/v1/nodes/q*/thumbnail*');
});

test('a picture in the viewer: the server-made size at once, nothing moves when the bars go', async () => {
	await page.goto('/');
	// A real picture, which the server can make smaller and a browser can draw.
	const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64');
	await putBytes('viewer-a.png', png);
	await putBytes('viewer-b.png', png);
	await page.reload();
	const asked: string[] = [];
	page.on('request', (r) => asked.push(r.url()));
	await row('viewer-a.png').click();
	const viewer = page.getByRole('dialog', { name: 'viewer-a.png' });
	const picture = viewer.getByRole('img', { name: 'viewer-a.png' });
	await expect(picture).toBeVisible();
	await expect(picture).toHaveAttribute('src', /thumbnail\?size=2048/);
	await expect.poll(() => asked.filter((u) => /thumbnail\?size=2048/.test(u)).length).toBeGreaterThan(1); // its neighbour too
	expect(asked.filter((u) => /\/content/.test(u))).toEqual([]); // the original only when it matters
	const before = await picture.boundingBox();
	await picture.click();
	const bar = viewer.locator('header');
	await expect(bar).toHaveCSS('opacity', '0');
	expect(await picture.boundingBox()).toEqual(before);
	await page.mouse.move(10, 300, { steps: 3 }); // a move of the mouse brings them back
	await expect(bar).toHaveCSS('opacity', '1');
	expect(await picture.boundingBox()).toEqual(before);
	// The heart is there, and a double click brings the original.
	await expect(viewer.getByRole('button', { name: 'Add to favorites' })).toBeVisible();
	await picture.dblclick();
	await expect(viewer.getByRole('img', { name: 'viewer-a.png' })).toHaveAttribute('src', /\/content/);
	// Zoomed by a step, not to the original's own size: 2.5×, and the bar says so and goes back.
	const zoom = viewer.getByRole('toolbar', { name: 'Zoom' });
	await expect(zoom).toContainText('250%');
	await zoom.getByRole('button', { name: 'Zoom out' }).click();
	await expect(zoom).toContainText('200%');
	await zoom.getByRole('button', { name: 'Fit to screen' }).click();
	await expect(zoom).toContainText('100%');
	await zoom.getByRole('button', { name: 'Zoom in' }).click();
	await expect(zoom).toContainText('150%');
	// What it is, as the app's Details says: a photo's details, its name first when it has no date (photos-v2).
	await viewer.getByRole('button', { name: 'Details' }).click();
	await expect(viewer.getByRole('term').first()).toHaveText('Name');
	await expect(viewer.getByRole('definition').first()).toContainText('viewer-a.png');
	await page.keyboard.press('Escape');
});

test('a picture and a film turn in the viewer, whole in the room there is, and go to the trash from the same bar', async () => {
	await page.goto('/');
	const [png, webm] = await page.evaluate(async () => {
		const c = document.createElement('canvas');
		c.width = 640;
		c.height = 160;
		const g = c.getContext('2d')!;
		const draw = (i: number) => {
			g.fillStyle = '#c33';
			g.fillRect(0, 0, 640, 160);
			g.fillStyle = '#39c';
			g.fillRect(0, 0, 100 + i, 160); // its left end
		};
		draw(0);
		const picture = c.toDataURL('image/png').split(',')[1];
		const recorder = new MediaRecorder(c.captureStream(20), { mimeType: 'video/webm' });
		const chunks: Blob[] = [];
		recorder.ondataavailable = (e) => chunks.push(e.data);
		const done = new Promise((r) => (recorder.onstop = r));
		recorder.start();
		for (let i = 0; i < 12; i++) {
			draw(i);
			await new Promise((r) => setTimeout(r, 60));
		}
		recorder.stop();
		await done;
		return [picture, btoa(String.fromCharCode(...new Uint8Array(await new Blob(chunks).arrayBuffer())))];
	});
	await putBytes('turn-a.png', Buffer.from(png, 'base64'));
	await putBytes('turn-b.webm', Buffer.from(webm, 'base64'));
	await page.reload();
	await row('turn-a.png').click();
	const picture = page.getByRole('dialog', { name: 'turn-a.png' });
	const img = picture.getByRole('img', { name: 'turn-a.png' });
	await expect(img).toBeVisible();
	const room = (await img.boundingBox())!;
	const asked: string[] = [];
	// The film's first frame is sent as its thumbnail in the background (thumbnails.ts makes them only for films and
	// PDFs, never for a picture); on a busy machine that lands while the picture turns, so it is not counted.
	const note = (r: { method(): string; url(): string }) => void (r.method() !== 'GET' && !/\/thumbnail\?rev=/.test(r.url()) && asked.push(r.url()));
	page.on('request', note);
	await picture.getByRole('button', { name: 'Rotate' }).click();
	await expect(img).toHaveAttribute('style', /rotate\(90deg\)/);
	const turned = (await img.boundingBox())!;
	for (const k of ['x', 'y', 'width', 'height'] as const) expect(Math.abs(turned[k] - room[k]), k).toBeLessThan(2); // the same room, the other way round
	expect(await img.evaluate((e: HTMLImageElement) => e.clientWidth < e.clientHeight)).toBe(true);
	for (let i = 0; i < 3; i++) await picture.getByRole('button', { name: 'Rotate' }).click();
	await expect(img).toHaveAttribute('style', /rotate\(0deg\)/);
	await picture.getByRole('button', { name: 'Rotate' }).click();
	expect(asked).toEqual([]); // in the view only
	page.off('request', note);

	await page.keyboard.press('Escape');
	await row('turn-b.webm').click();
	const film = page.getByRole('dialog', { name: 'turn-b.webm' });
	const video = film.locator('video');
	await expect.poll(() => video.evaluate((v: HTMLVideoElement) => v.videoWidth)).toBe(640);
	const flat = (await video.boundingBox())!;
	expect(flat.width).toBeGreaterThan(flat.height);
	await film.getByRole('button', { name: 'Rotate' }).click();
	const up = (await video.boundingBox())!;
	expect(up.height).toBeGreaterThan(up.width);
	expect(up.y).toBeGreaterThanOrEqual(-1);
	expect(up.y + up.height).toBeLessThanOrEqual(page.viewportSize()!.height + 1);
	await film.getByRole('button', { name: 'Move to trash' }).click();
	await expect(film).toHaveCount(0); // on to the next one
	await page.keyboard.press('Escape');
	await expect(row('turn-b.webm')).toHaveCount(0);
});

test('the map asks nothing of a third party until it is chosen', async () => {
	const asked: string[] = [];
	await page.route('https://tile.openstreetmap.org/**', (route) => {
		asked.push(route.request().url());
		return route.fulfill({ status: 200, contentType: 'image/png', body: Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64') });
	});
	await page.goto('/map');
	const show = page.getByRole('button', { name: 'Show the map' });
	await expect(show).toBeVisible();
	await page.waitForTimeout(500);
	expect(asked).toEqual([]);
	await show.click();
	await expect(page.getByRole('button', { name: '1 photos here' })).toBeVisible();
	await expect.poll(() => asked.length).toBeGreaterThan(0);
	await page.reload();
	await expect(page.getByRole('button', { name: '1 photos here' })).toBeVisible(); // it is remembered
	await page.unroute('https://tile.openstreetmap.org/**');
});

test('the map keeps its dots on the photos while it moves, its tiles meet, and one click opens (K727)', async () => {
	await page.route('https://tile.openstreetmap.org/**', (route) => route.fulfill({ status: 200, contentType: 'image/png', body: Buffer.alloc(0) }));
	// The real photo, and three made up near it: about 20 and 40 pixels apart at the zoom the map picks.
	const real = (await (await page.request.get('/api/v1/me/photo-places')).json()).items as { id: string; rev: number; lat: number; lon: number }[];
	const made = [1, 2, 3].map((i) => ({ id: `near${i}`, rev: 1, lat: real[0].lat, lon: real[0].lon + i * 0.00043 }));
	await page.route('**/api/v1/me/photo-places', (route) => route.fulfill({ json: { items: [...real, ...made] } }));
	await page.goto('/map');
	const dots = page.getByRole('button', { name: /photos here/ });
	await expect(dots.first()).toBeVisible();
	const box = (await page.locator('div.touch-none.overflow-hidden').boundingBox())!;
	const start = { x: box.x + 30, y: box.y + box.height - 30 };
	const seen = new Set<string>();
	const first = (await dots.first().boundingBox())!;
	await page.mouse.move(start.x, start.y);
	await page.mouse.down();
	for (let i = 1; i <= 70; i++) {
		await page.mouse.move(start.x + i, start.y);
		seen.add((await dots.allTextContents()).join('|') + ` ${await dots.count()}`);
	}
	await page.mouse.up();
	expect([...seen]).toHaveLength(1); // a drag never splits or joins them
	const moved = (await dots.first().boundingBox())!;
	expect(Math.abs(moved.x - first.x - 70)).toBeLessThan(1.5); // and they move as the map does
	// Tiles meet on whole pixels, edge to edge.
	const edges = await page.locator('img[src^="https://tile.openstreetmap.org/"]').evaluateAll((all) => all.map((i) => (i as HTMLElement).style.left));
	expect(edges.every((l) => /^-?\d+px$/.test(l))).toBe(true);
	await page.unroute('**/api/v1/me/photo-places');
	// One click opens the place beside the map, its photos by day, "1 photo" over them; a photo opens where
	// the map was, the place's photos staying beside it with the open one marked (E4, K1017, K1729, K1731).
	await page.goto('/map');
	const farDot = (await page.getByRole('button', { name: '1 photos here' }).boundingBox())!;
	await page.getByRole('button', { name: '1 photos here' }).click();
	const panel = page.getByRole('complementary', { name: 'Photos here' });
	await expect(panel.getByRole('heading', { name: '1 photo', exact: true })).toBeVisible();
	await panel.getByRole('button', { name: 'Open' }).first().click();
	await expect(page.getByRole('button', { name: 'Close preview' })).toBeVisible();
	await expect(panel.getByRole('button', { name: 'Open' }).first()).toHaveAttribute('aria-current', 'true');
	const shown = (await page.getByRole('button', { name: 'Close preview' }).boundingBox())!;
	expect(shown.x).toBeLessThan((await panel.boundingBox())!.x); // on the left, where the map was
	// Its bar is short there: no Rename button, Download as an icon (K1731).
	const photo = page.locator('dialog[open]');
	await expect(photo.getByRole('button', { name: 'Rename', exact: true })).toHaveCount(0);
	// Full screen, under the photo, takes it over everything; closed, it is back beside the map (K1731).
	// In its bar, and under the photo once the picture is drawn (the test's may not be).
	await photo.getByRole('button', { name: 'Full screen' }).first().click();
	await expect.poll(async () => (await page.locator('dialog[open]').boundingBox())!.width).toBeGreaterThan(page.viewportSize()!.width - 2);
	await page.keyboard.press('Escape');
	await expect(page.getByRole('button', { name: 'Close preview' })).toBeVisible();
	await expect(panel).toBeVisible();
	expect((await page.locator('dialog[open]').boundingBox())!.width).toBeLessThan(page.viewportSize()!.width - 200);
	// Folded to a strip, the photo takes the room; unfolded, the place is back (K1130).
	const before = (await photo.boundingBox())!.width;
	await panel.getByRole('button', { name: 'Fold the photos away' }).click();
	await expect(page.locator('[data-folded]')).toBeVisible();
	expect((await page.locator('[data-folded]').boundingBox())!.width).toBeLessThan(60);
	await expect.poll(async () => (await photo.boundingBox())!.width).toBeGreaterThan(before + 200);
	await page.getByRole('button', { name: 'Show the photos here' }).click();
	await expect(panel.getByRole('heading', { name: '1 photo', exact: true })).toBeVisible();
	// Dragged by its edge, down to one column; a double click on the edge gives back its own width (K1301).
	const edge = (await page.locator('[data-panel-edge]').boundingBox())!;
	await page.mouse.move(edge.x + edge.width / 2, edge.y + 200);
	await page.mouse.down();
	await page.mouse.move(edge.x + 2000, edge.y + 200, { steps: 6 });
	await page.mouse.up();
	await expect.poll(async () => (await panel.boundingBox())!.width).toBeLessThan(170);
	await page.locator('[data-panel-edge]').dblclick();
	await expect.poll(async () => (await panel.boundingBox())!.width).toBeGreaterThan(300);
	await page.getByRole('button', { name: 'Close preview' }).click();
	await expect(page.getByRole('button', { name: 'Close preview' })).toBeHidden();
	await expect(panel).toBeVisible(); // the place stays
	await panel.getByRole('button', { name: 'Close' }).click();
	await expect(panel).toBeHidden();
	// Larger far out, smaller near.
	await page.getByRole('button', { name: 'Zoom out' }).click();
	await page.getByRole('button', { name: 'Zoom out' }).click();
	await page.getByRole('button', { name: 'Zoom out' }).click();
	await expect.poll(async () => (await page.getByRole('button', { name: '1 photos here' }).boundingBox())!.width).toBeGreaterThan(farDot.width);
	// Satellite asks first, on its own, and then draws from Esri.
	await page.route('https://server.arcgisonline.com/**', (route) => route.fulfill({ status: 200, contentType: 'image/png', body: Buffer.alloc(0) }));
	await page.getByRole('button', { name: 'Satellite' }).click();
	await page.getByRole('dialog').getByRole('button', { name: 'Show them' }).click();
	await expect(page.locator('img[src^="https://server.arcgisonline.com/"]').first()).toBeAttached();
	await expect(page.locator('img[src^="https://tile.openstreetmap.org/"]')).toHaveCount(0);
	await page.getByRole('button', { name: 'Satellite' }).click();
	await page.unroute('https://server.arcgisonline.com/**');
	await page.unroute('https://tile.openstreetmap.org/**');
});

test('the photos of a place go left and right through that place alone, beside the map and full screen (K1729, K1731)', async () => {
	await page.route('https://tile.openstreetmap.org/**', (route) => route.fulfill({ status: 200, contentType: 'image/png', body: Buffer.alloc(0) }));
	const real = (await (await page.request.get('/api/v1/me/photo-places')).json()).items as { id: string; rev: number; lat: number; lon: number }[];
	const node = await (await page.request.get(`/api/v1/nodes/${real[0].id}`)).json();
	// A second photo at the same place: the real one under another name, taken a day earlier.
	await page.route('**/api/v1/me/photo-places', (route) => route.fulfill({ json: { items: [...real, { ...real[0], id: 'twin' }] } }));
	await page.route('**/api/v1/nodes/twin', (route) => route.fulfill({ json: { ...node, id: 'twin', name: 'twin-k1729.png', taken_at: (node.taken_at ?? node.mtime) - 86_400_000 } }));
	await page.goto('/map');
	await page.getByRole('button', { name: '2 photos here' }).click();
	const panel = page.getByRole('complementary', { name: 'Photos here' });
	await expect(panel.getByRole('heading', { name: '2 photos', exact: true })).toBeVisible(); // not "Here are 2 photos"
	await expect(panel.getByRole('button', { name: 'Open' })).toHaveCount(2);
	await panel.getByRole('button', { name: 'Open' }).first().click();
	const viewer = page.locator('dialog[open]');
	await expect(viewer.getByText(node.name)).toBeVisible();
	await viewer.getByRole('button', { name: 'Next file' }).click();
	await expect(viewer.getByText('twin-k1729.png')).toBeVisible();
	await viewer.getByRole('button', { name: 'Previous file' }).click();
	await expect(viewer.getByText(node.name)).toBeVisible();
	// The same over everything.
	await viewer.getByRole('button', { name: 'Full screen' }).first().click();
	const over = page.locator('dialog[open]');
	await expect.poll(async () => (await over.boundingBox())!.width).toBeGreaterThan(page.viewportSize()!.width - 2);
	await over.getByRole('button', { name: 'Next file' }).click();
	await expect(over.getByText('twin-k1729.png')).toBeVisible();
	await page.keyboard.press('Escape'); // back beside the map, on the photo it was on
	await expect(page.locator('dialog[open]').getByText('twin-k1729.png')).toBeVisible();
	await page.getByRole('button', { name: 'Close preview' }).click();
	await page.unroute('**/api/v1/nodes/twin');
	await page.unroute('**/api/v1/me/photo-places');
	await page.unroute('https://tile.openstreetmap.org/**');
});

test('the map zooms smoothly, around the point under the pointer', async () => {
	await page.route('https://tile.openstreetmap.org/**', (route) => route.fulfill({ status: 200, contentType: 'image/png', body: Buffer.alloc(0) }));
	await page.goto('/map');
	const dot = page.getByRole('button', { name: '1 photos here' });
	await expect(dot).toBeVisible();
	const before = (await dot.boundingBox())!;
	const at = { x: before.x + before.width / 2, y: before.y + before.height / 2 };
	await page.mouse.move(at.x, at.y);
	const tiles = page.locator('img[src^="https://tile.openstreetmap.org/"]');
	const between = async () => (await tiles.evaluateAll((all) => all.map((i) => i.getBoundingClientRect().width))).some((w) => ![128, 256, 512].some((n) => Math.abs(w - n) < 1));
	expect(await between()).toBe(false);
	await page.mouse.wheel(0, -60); // a small turn: a fifth of a level, not a whole one
	await expect.poll(between).toBe(true); // drawn between sizes
	const after = (await dot.boundingBox())!;
	expect(Math.abs(after.x + after.width / 2 - at.x)).toBeLessThan(2);
	expect(Math.abs(after.y + after.height / 2 - at.y)).toBeLessThan(2);
	await page.unroute('https://tile.openstreetmap.org/**');
});


test('a long name cut short still shows its type, and a short one is only itself', async () => {
	const inside = await folder('Long names');
	await put('a very long name that cannot possibly fit in one narrow row of the list, really not at all.pdf', 'x', inside);
	await put('short.txt', 'y', inside);
	await page.setViewportSize({ width: 420, height: 800 });
	await page.goto(`/folder/${inside}`);
	const long = page.getByRole('row', { name: /a very long name/ });
	await expect(long.locator('[aria-hidden="true"]', { hasText: '.pdf' })).toBeVisible();
	const short = page.getByRole('row', { name: /short\.txt/ });
	await expect(short.locator('[aria-hidden="true"]', { hasText: '.txt' })).toBeHidden();
	expect(await short.innerText()).toContain('short.txt');
	await page.setViewportSize({ width: 1360, height: 860 });
});

test('the trash says how long things stay, at the top and on each tile', async () => {
	const id = await put('leaving soon.txt', 'bye');
	const node = await (await page.request.get(`/api/v1/nodes/${id}`)).json();
	await page.request.delete(`/api/v1/nodes/${id}`, { headers: { 'If-Match': `"${node.rev}"` } });
	await page.goto('/trash');
	await expect(page.locator('[data-trash-rule]')).toContainText('30 days');
	await page.getByRole('button', { name: 'Grid view' }).click();
	const tile = page.getByRole('gridcell').filter({ hasText: 'leaving soon.txt' });
	await expect(tile.locator('[data-note]')).toHaveText(/^(30|29) days left$/);
	// The icon fills its tile, not a dot in its middle (K1120).
	const card = (await tile.boundingBox())!, icon = (await tile.locator('[data-tile-icon] svg').boundingBox())!;
	expect(icon.width / card.width).toBeGreaterThan(0.35);
	await page.getByRole('button', { name: 'List view' }).click();
});

test('both list sizes use the grid picture radius', async () => {
	const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64');
	const alone = await folder('Radius'); // My files has grown past what is drawn at once: its row was not there
	await putBytes('thumbnail-radius.png', png, alone);
	await page.goto(`/folder/${alone}`);
	const row = page.getByRole('row', { name: /thumbnail-radius\.png/ });
	const card = page.getByRole('gridcell').filter({ hasText: 'thumbnail-radius.png' });
	await page.getByRole('button', { name: 'Grid view' }).click();
	const gridRadius = await card.evaluate((el) => parseFloat(getComputedStyle(el).borderTopLeftRadius) - parseFloat(getComputedStyle(el).borderTopWidth));
	for (const view of ['Large list', 'List view']) {
		await page.getByRole('button', { name: view }).click();
		await expect(row.locator('img:not([data-thumbhash])')).toHaveCSS('border-top-left-radius', `${gridRadius}px`);
		// The blurred one that stands there while the picture comes, too: it is there or not, as fast as the server is.
		for (const r of await row.locator('img').evaluateAll((all) => all.map((el) => getComputedStyle(el).borderTopLeftRadius))) expect(r).toBe(`${gridRadius}px`);
	}
});

test('a third way to look: a list with big pictures, remembered', async () => {
	await page.goto('/');
	await page.getByRole('button', { name: 'Large list' }).click();
	const first = page.getByRole('row').nth(1);
	expect((await first.boundingBox())!.height).toBeGreaterThan(64); // h-20 at this page's rem
	// The roomy one: larger semibold names, a hairline between rows (2026-12-20, the owner).
	await expect(first.locator('[data-name-text]')).toHaveCSS('font-size', '16px');
	await expect(first.locator('[data-name-text]')).toHaveCSS('font-weight', '600');
	await expect(first).toHaveCSS('border-bottom-width', '1px');
	await page.reload();
	await expect(page.getByRole('button', { name: 'Large list' })).toHaveAttribute('aria-pressed', 'true');
	await page.getByRole('button', { name: 'List view' }).click();
	expect((await page.getByRole('row').nth(1).boundingBox())!.height).toBeLessThan(60); // the small list as it was (2026-12-20)
});

test('a compact view as Google Drive\'s: folders as chips over the files\' tiles (K1134)', async () => {
	const place = await folder(`Compact ${Date.now()}`);
	const inner = (await (await page.request.post(`/api/v1/nodes/${place}/children`, { data: { name: 'Inner', kind: 'dir' } })).json()).id;
	await put('tile.txt', 'a tile', place);
	await page.goto(`/folder/${place}`);
	await page.getByRole('button', { name: 'Compact view' }).click();
	const chip = page.locator('[data-chip]').filter({ hasText: 'Inner' });
	await expect(chip).toBeVisible();
	expect((await chip.boundingBox())!.height).toBeLessThan(56); // a chip, not a tile
	await expect(page.locator('[data-compact-head]')).toHaveText(['Folders', 'Files']);
	const tile = page.getByRole('gridcell').filter({ hasText: 'tile.txt' });
	expect((await tile.boundingBox())!.y).toBeGreaterThan((await chip.boundingBox())!.y); // the files below
	expect((await tile.boundingBox())!.height).toBeGreaterThan(100);
	await chip.click();
	await expect(page).toHaveURL(new RegExp(inner));
	await page.getByRole('button', { name: 'List view' }).click();
});

// 2026-12-14, the owner: the web opens as Google Drive does, until another view is chosen.
test('with no view chosen, folders are chips over the files\' tiles, and a list chosen stays', async ({ browser }) => {
	const place = await folder(`Not chosen ${Date.now()}`);
	await page.request.post(`/api/v1/nodes/${place}/children`, { data: { name: 'Inner', kind: 'dir' } });
	await put('tile.txt', 'a tile', place);
	const { cookies, origins } = await page.context().storageState();
	const signedInOnly = origins.map((o) => ({ ...o, localStorage: o.localStorage.filter((x) => x.name === 'kept-page-key') })); // nothing chosen yet
	const ctx = await browser.newContext({ storageState: { cookies, origins: signedInOnly } });
	const fresh = await ctx.newPage();
	await fresh.goto(`/folder/${place}`);
	await expect(fresh.locator('[data-chip]').filter({ hasText: 'Inner' })).toBeVisible();
	await expect(fresh.getByRole('gridcell').filter({ hasText: 'tile.txt' })).toBeVisible();
	await expect(fresh.getByRole('button', { name: 'Compact view' })).toHaveAttribute('aria-pressed', 'true');
	await fresh.getByRole('button', { name: 'List view' }).click();
	await fresh.reload();
	await expect(fresh.getByRole('button', { name: 'List view' })).toHaveAttribute('aria-pressed', 'true');
	await expect(fresh.locator('[data-chip]')).toHaveCount(0);
	await ctx.close();
});

test('a vault whose password and recovery key are both lost can be started over, with the account password', async ({ browser }) => {
	await page.request.post('/api/v1/admin/users', { data: { username: 'forgetful', email: 'forgetful@example.com', password: 'a long enough password', is_admin: false, quota_bytes: null } });
	const ctx = await browser.newContext();
	const p = await ctx.newPage();
	await signedIn(p.request, { username: 'forgetful', password: 'a long enough password' });
	await p.goto('/vault');
	await p.getByLabel('Vault password', { exact: true }).fill('a long vault password');
	await p.getByLabel('Repeat the vault password').fill('a long vault password');
	await p.getByRole('checkbox', { name: /I understand/ }).check();
	await p.getByRole('button', { name: 'Create the vault' }).click();
	await expect(p.getByRole('heading', { name: 'Save your recovery key' })).toBeVisible({ timeout: 60_000 });
	await p.reload();
	await p.getByRole('button', { name: 'Forgot it? Use the recovery key' }).click();
	await p.getByRole('button', { name: 'Lost the recovery key too?' }).click();
	await p.getByRole('dialog').getByRole('button', { name: 'Delete everything in the vault' }).click();
	await p.getByRole('dialog').getByRole('textbox').fill('not the password');
	await p.getByRole('dialog').getByRole('button', { name: 'Delete for good' }).click();
	await expect(p.getByText('the current password is wrong')).toBeVisible();
	expect((await (await p.request.get('/api/v1/me/vault')).json()).revision).toBeGreaterThan(0); // still there
	await p.getByRole('button', { name: 'Lost the recovery key too?' }).click();
	await p.getByRole('dialog').getByRole('button', { name: 'Delete everything in the vault' }).click();
	await p.getByRole('dialog').getByRole('textbox').fill('a long enough password');
	await p.getByRole('dialog').getByRole('button', { name: 'Delete for good' }).click();
	await expect(p.getByRole('button', { name: 'Create the vault' })).toBeVisible();
	expect((await (await p.request.get('/api/v1/me/vault')).json()).revision).toBe(0);
	await ctx.close();
});

test('select all turns into deselect all', async () => {
	await page.goto('/');
	const first = page.getByRole('row').nth(1);
	await first.click({ modifiers: ['Control'] });
	await page.getByRole('button', { name: 'Select all' }).click();
	await page.getByRole('button', { name: 'Deselect all' }).click();
	await expect(page.getByRole('toolbar', { name: 'Selection' })).toHaveCount(0);
});

test('the account menu holds what is frequent, the settings page the rest, each explained', async () => {
	await page.goto('/');
	await page.getByRole('button', { name: /^Account/ }).click();
	const items = await page.getByRole('menuitem').allTextContents();
	expect(items.map((i) => i.trim().replace(/ .*/, ''))).toEqual(['Settings', 'Administration', 'Keyboard', 'Help', 'Sign']);
	await page.getByRole('menuitem', { name: 'Settings' }).click();
	await expect(page).toHaveURL(/\/settings$/);
	await expect(page.getByRole('heading', { name: 'Settings' })).toBeVisible();
	// In tabs, as pCloud has them (K1135): each row a short line and its control on the right.
	await expect(page.getByRole('tab', { name: 'Account' })).toHaveAttribute('aria-selected', 'true');
	for (const name of ['Change password', 'Passkeys', 'Two-factor sign-in', 'Devices']) {
		await expect(page.getByRole('button', { name, exact: true })).toBeVisible();
	}
	await expect(page.getByRole('button', { name: 'Backup', exact: true })).toHaveCount(0);
	await page.getByRole('tab', { name: 'Files' }).click();
	await expect(page).toHaveURL(/#files$/);
	for (const name of ['Backup', 'App passwords (WebDAV)', 'Export all my files']) {
		await expect(page.getByRole('button', { name, exact: true })).toBeVisible();
	}
	await expect(page.locator('[data-pane]').getByRole('dialog', { name: 'Backup' })).toBeVisible(); // the tab's first, beside
	const control = (await page.getByRole('button', { name: 'Backup', exact: true }).getByText('Set up').boundingBox())!;
	expect(control.x).toBeGreaterThan((await page.getByRole('button', { name: 'Backup', exact: true }).boundingBox())!.x + 300); // on the right
	await page.reload();
	await expect(page.getByRole('tab', { name: 'Files' })).toHaveAttribute('aria-selected', 'true'); // the tab is in the address
	await page.getByRole('tab', { name: 'Account' }).click();
	await expect(page.getByRole('link', { name: /Administration/ })).toHaveAttribute('href', '/admin');
	// The right column starts with the password, its row marked (K913): no modal, nothing empty.
	await expect(page.locator('[data-pane]').getByRole('dialog', { name: 'Change password' })).toBeVisible();
	await expect(page.getByRole('button', { name: 'Change password', exact: true })).toHaveAttribute('aria-current', 'true');
	// They open from here: on a wide screen in the right column, in place, not over the page (K818).
	await page.getByRole('button', { name: 'Devices', exact: true }).click();
	const pane = page.locator('[data-pane]');
	await expect(pane.getByRole('dialog', { name: 'Devices' })).toBeVisible();
	expect((await pane.boundingBox())!.x).toBeGreaterThan((await page.getByRole('button', { name: 'Devices', exact: true }).boundingBox())!.x + 300);
	await page.getByRole('button', { name: 'Passkeys', exact: true }).click(); // the list stays usable beside it
	await expect(pane.getByRole('dialog', { name: 'Passkeys' })).toBeVisible();
	await pane.getByRole('button', { name: 'Close' }).click();
	await page.getByRole('button', { name: 'Change password', exact: true }).click();
	await expect(pane.getByRole('dialog', { name: 'Change password' })).toBeVisible();
	await expect(page.getByRole('button', { name: 'Devices', exact: true })).not.toHaveAttribute('aria-current');
	// The map's choice can be taken back here.
	await page.getByRole('tab', { name: 'Photos' }).click();
	const map = page.getByRole('checkbox', { name: /Map pictures from OpenStreetMap/ });
	await expect(map).toBeChecked(); // an earlier test said yes
	await map.uncheck();
	await page.goto('/map');
	await expect(page.getByRole('button', { name: 'Show the map' })).toBeVisible();
	await page.goto('/settings#photos');
	await map.check();
	// So can the look: the theme follows.
	await page.getByRole('tab', { name: 'Appearance' }).click();
	await page.getByRole('combobox', { name: 'Theme' }).selectOption('dark');
	await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
	await page.getByRole('combobox', { name: 'Theme' }).selectOption('system');
	// Apple's system colours, nine of them (2026-12-21, the owner); one takes.
	// Laid out side by side to be chosen by sight, not in a menu (2026-12-23, the owner).
	const accentColour = page.getByRole('radiogroup', { name: 'Accent colour' });
	const folderColour = page.getByRole('radiogroup', { name: 'Folder colour' });
	for (const colours of [accentColour, folderColour]) {
		await expect(colours.locator('label')).toHaveText(['Blue', 'Indigo', 'Violet', 'Teal', 'Green', 'Yellow', 'Orange', 'Rose', 'Graphite']);
		const drawn = await colours.getByRole('radio').evaluateAll((dots) => dots.map((dot) => getComputedStyle(dot).backgroundColor));
		expect(drawn).toEqual(['rgb(0, 122, 255)', 'rgb(88, 86, 214)', 'rgb(175, 82, 222)', 'rgb(48, 176, 199)', 'rgb(52, 199, 89)', 'rgb(247, 190, 49)', 'rgb(255, 149, 0)', 'rgb(255, 45, 85)', 'rgb(142, 142, 147)']);
		const tops = await colours.getByRole('radio').evaluateAll((dots) => dots.map((dot) => Math.round(dot.getBoundingClientRect().top)));
		expect(new Set(tops).size).toBe(1); // one row where there is room
	}
	// A phone's width: five and four, nothing cut off at the side.
	const size = page.viewportSize()!;
	await page.setViewportSize({ width: 360, height: 740 });
	const rows = await accentColour.getByRole('radio').evaluateAll((dots) => dots.map((dot) => Math.round(dot.getBoundingClientRect().top)));
	expect(rows.filter((top) => top === rows[0])).toHaveLength(5);
	expect(new Set(rows).size).toBe(2);
	expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
	await page.setViewportSize(size);
	await accentColour.getByRole('radio', { name: 'Teal' }).check();
	await expect(page.locator('html')).toHaveAttribute('data-accent', 'i-cyan');
	await expect(folderColour.getByRole('radio', { name: 'Yellow' })).toBeChecked(); // each its own
	// The arrow keys go from one to the next, as in any group of choices.
	await accentColour.getByRole('radio', { name: 'Teal' }).press('ArrowRight');
	await expect(page.locator('html')).toHaveAttribute('data-accent', 'i-green');
	await accentColour.getByRole('radio', { name: 'Blue' }).check();
	await expect(page.locator('html')).toHaveAttribute('data-accent', 'i-blue');
	// Not chosen again for the tests after this one: the ground's own blue.
	await page.evaluate(() => localStorage.removeItem('kept-accent'));
	// The folders' colour is chosen apart from it: yellow until then, and an accent leaves it alone (2026-12-21, the owner).
	// Read where it is used, on any page: the home page may show no folder at all.
	const folders = () =>
		page.evaluate(() => {
			const probe = document.body.appendChild(document.createElement('i'));
			probe.style.color = 'var(--kc-type-folder)';
			const colour = getComputedStyle(probe).color;
			probe.remove();
			return colour;
		});
	await accentColour.getByRole('radio', { name: 'Green' }).check();
	await expect.poll(folders).toBe('rgb(247, 190, 49)');
	await folderColour.getByRole('radio', { name: 'Rose' }).check();
	await expect.poll(folders).toBe('rgb(255, 45, 85)');
	await expect(page.locator('html')).toHaveAttribute('data-accent', 'i-green');
	await page.goto('/'); // from the first paint of any page
	await expect(page.locator('html')).toHaveAttribute('data-folders', 'i-pink');
	await expect.poll(folders).toBe('rgb(255, 45, 85)');
	await page.goto('/settings#appearance');
	await folderColour.getByRole('radio', { name: 'Yellow' }).check();
	await expect.poll(folders).toBe('rgb(247, 190, 49)');
	await page.evaluate(() => localStorage.removeItem('kept-accent'));
	// And how folders are drawn, chosen by sight, everywhere at once (K606).
	const looks = page.getByRole('radiogroup', { name: 'Folder icons' });
	await expect(looks.getByRole('radio').first()).toHaveAccessibleName('Two-tone');
	const twoTone = looks.getByRole('radio', { name: 'Two-tone' });
	await expect(twoTone).toHaveAttribute('aria-checked', 'true'); // (2026-12-20, the owner)
	const shapes = twoTone.locator('path');
	await expect(shapes).toHaveCount(2);
	await expect(shapes.first()).not.toHaveCSS('fill', await shapes.last().evaluate((shape) => getComputedStyle(shape).fill));
	await looks.getByRole('radio', { name: 'Soft fill' }).click();
	await page.goto('/');
	await expect(page.locator('svg[data-look]').first()).toHaveAttribute('data-look', 'soft');
	await page.goto('/settings#appearance');
	await looks.getByRole('radio', { name: 'Gradient' }).click(); // one gradient, the gentle one (K910)
	await page.goto('/');
	// The side menu's chosen item takes the accent's tint, not a fixed pale blue.
	await expect(page.locator('a[aria-current="page"]').first()).toHaveClass(/bg-side-active/);
	await expect(page.locator('svg[data-look]').first()).toHaveAttribute('data-look', 'gradient');
	await expect(page.locator('svg[data-look]').first()).toHaveAttribute('fill', 'url(#kb-folder-shade)');
	await expect(page.locator('svg[data-look]').first()).toHaveAttribute('stroke-width', '0'); // shaded, no edge round it (K719)
	await expect(page.locator('#kb-folder-shade')).toHaveCount(1);
});

// The owner (2026-12-29): files with a symbol of their type in place of the letters, for those who choose it. Nobody's pages change by themselves.
test('file icons with letters or with symbols, as chosen', async () => {
	const dir = await folder('File icons');
	for (const name of ['a.pdf', 'b.xlsx', 'c.apk', 'd.exe', 'e.dmg', 'f.txt', 'g.docx', 'h.unknown']) await put(name, 'x', dir);
	const icon = (name: string) => row(name).locator('svg[data-type]').first();
	await page.goto(`/folder/${dir}`);
	const letters = { 'a.pdf': 'PDF', 'b.xlsx': 'XLS', 'c.apk': 'APP', 'd.exe': 'APP', 'e.dmg': 'PKG', 'f.txt': 'TXT', 'g.docx': 'DOC' };
	for (const [name, text] of Object.entries(letters)) await expect(icon(name).locator('text')).toHaveText(text);

	await page.goto('/settings#appearance');
	const looks = page.getByRole('radiogroup', { name: 'File icons' });
	await expect(looks.getByRole('radio')).toHaveCount(2);
	await expect(looks.getByRole('radio', { name: 'Letters' })).toHaveAttribute('aria-checked', 'true');
	await expect(looks.getByRole('radio', { name: 'Symbols' }).locator('svg[data-type] text')).toHaveCount(0); // each choice drawn as it is
	await looks.getByRole('radio', { name: 'Symbols' }).click();
	await expect(looks.getByRole('radio', { name: 'Symbols' })).toHaveAttribute('aria-checked', 'true');
	await expect(looks.getByRole('radio', { name: 'Letters' }).locator('svg[data-type] text')).not.toHaveCount(0);

	await page.goto(`/folder/${dir}`); // a new page: it was kept
	await expect(icon('a.pdf').locator('text')).toHaveText('PDF'); // its letters are its sign, as they were
	for (const [name, sign] of [['b.xlsx', 'table'], ['d.exe', 'app-window'], ['e.dmg', 'package'], ['f.txt', 'notepad-text'], ['g.docx', 'text-align-start']]) {
		await expect(icon(name).locator(`path[data-sign="${sign}"]`)).toBeAttached();
		await expect(icon(name).locator('text')).toHaveCount(0);
	}
	await expect(icon('c.apk').locator('[data-robot]')).toBeAttached();
	await expect(icon('h.unknown').locator('text, [data-sign], [data-robot]')).toHaveCount(0); // of an unknown type: the page alone
	// The page keeps its colour, and the whole sign is on it.
	await expect(icon('b.xlsx').locator('path[fill="#1e9e5a"]')).toBeAttached();
	const paper = (await icon('b.xlsx').boundingBox())!, sign = (await icon('b.xlsx').locator('[data-sign]').boundingBox())!;
	expect(sign.x).toBeGreaterThan(paper.x);
	expect(sign.x + sign.width).toBeLessThan(paper.x + paper.width);
	expect(sign.y + sign.height).toBeLessThan(paper.y + paper.height);

	await page.goto('/settings#appearance');
	await looks.getByRole('radio', { name: 'Letters' }).click();
	await page.goto(`/folder/${dir}`);
	await expect(icon('b.xlsx').locator('text')).toHaveText('XLS');
});

// A film's row says "a film" once: over its picture with the mark, without a picture with the icon's own sign (2026-12-29).
test('a film without a picture has one play sign in the list, not two', async () => {
	const dir = await folder('Film icons');
	await put('broken-film.mp4', 'not a film', dir);
	await page.goto(`/folder/${dir}`);
	await expect(row('broken-film.mp4').locator('svg[data-type="video"]')).toBeVisible();
	await expect(row('broken-film.mp4').locator('[data-video-mark]')).toHaveCount(0);
});

test('the storage line in the sidebar looks like the link it is', async () => {
	await page.goto('/');
	const line = page.getByRole('link', { name: 'Storage report' });
	await expect(line.locator('svg')).toHaveCount(1); // the arrow
	// No quota here: the disk's size and what is left, with a bar, as anyone sees a quota (K1125).
	await expect(line.getByRole('meter', { name: 'Disk used' })).toBeVisible();
	await expect(line.locator('[data-disk-line]')).toContainText(/free of/);
	await line.click();
	await expect(page).toHaveURL(/\/storage$/);
});

test('Ctrl+C, X, V and Z work on what is selected, across folders, and say what they did', async () => {
	const from = await folder('Keys from'), to = await folder('Keys to');
	await put('keys-a.txt', 'a', from);
	await put('keys-b.txt', 'b', from);
	// Through the app: a page load forgets what was taken, as it should.
	const go = async (name: string) => {
		await page.getByRole('link', { name: 'My files' }).first().click();
		await expect(page).toHaveURL(/:\d+\/$/);
		await expect(row(name)).toBeVisible();
		await row(name).getByText(name, { exact: true }).click();
		await expect(page.getByRole('heading', { name, exact: true })).toBeVisible({ timeout: 4000 });
	};
	const pick = (name: string) => row(name).getByText(name, { exact: true }).click({ modifiers: ['Control'] });
	const said = (text: RegExp) => expect(page.getByText(text).last()).toBeVisible();
	await page.goto('/');
	await go('Keys from');
	await page.keyboard.press('Control+z');
	await said(/Nothing to undo/);
	await page.keyboard.press('Control+v');
	await said(/Nothing to paste/);

	await pick('keys-a.txt');
	await page.keyboard.press('Control+c');
	await said(/1 ready to copy/);
	// Taken, the selection is cleared (K1109).
	await expect(row('keys-a.txt')).toHaveAttribute('aria-selected', 'false');
	await go('Keys to'); // with something selected a link still goes where it says
	await page.keyboard.press('Control+v');
	await said(/Copied “keys-a.txt”/);
	await expect.poll(() => names(to)).toContain('keys-a.txt');
	expect(await names(from)).toContain('keys-a.txt');
	await page.keyboard.press('Control+z'); // the copy goes, the original stays
	await said(/Undone/);
	await expect.poll(() => names(to)).not.toContain('keys-a.txt');
	expect(await names(from)).toContain('keys-a.txt');

	await go('Keys from');
	await pick('keys-b.txt');
	await page.keyboard.press('Control+x');
	await said(/1 ready to move/);
	await go('Keys to');
	await page.keyboard.press('Control+v');
	await said(/Moved “keys-b.txt”/);
	await expect.poll(() => names(to)).toContain('keys-b.txt');
	expect(await names(from)).not.toContain('keys-b.txt');
	await page.keyboard.press('Control+z'); // and back
	await expect.poll(() => names(from)).toContain('keys-b.txt');
	expect(await names(to)).not.toContain('keys-b.txt');

	// What went to the trash comes back the same way.
	await go('Keys from');
	await pick('keys-a.txt');
	await page.keyboard.press('Delete');
	await expect.poll(() => names(from)).not.toContain('keys-a.txt');
	// As a person would: Ctrl+Z after the page says so. The server is done a moment before the page has its answer
	// and the undo with it; a busy full run pressed in that moment and found nothing to undo (gate73).
	await said(/Moved “keys-a.txt” to the trash/);
	await page.keyboard.press('Control+z');
	await expect.poll(() => names(from)).toContain('keys-a.txt');

	// Someone typing keeps their keys: nothing here is touched from the search box.
	await pick('keys-a.txt');
	await page.getByRole('searchbox').focus();
	await page.keyboard.press('Control+c');
	await expect(page.getByText(/ready to copy/)).toHaveCount(0);
});

test('a file can be renamed and put away from the viewer, as in the app', async () => {
	const here = await folder('From the viewer');
	await put('view-one.txt', 'one', here);
	await put('view-two.txt', 'two', here);
	await page.goto(`/folder/${here}`);
	await row('view-one.txt').getByText('view-one.txt', { exact: true }).click();
	const viewer = page.getByRole('dialog', { name: 'view-one.txt' });
	await viewer.getByRole('button', { name: 'Rename view-one.txt' }).click(); // a click on its name (K1031)
	await page.getByRole('textbox', { name: 'New name' }).fill('view-first.txt');
	await page.keyboard.press('Enter');
	await expect(page.getByRole('dialog', { name: 'view-first.txt' })).toBeVisible(); // the new name reaches it
	expect(await names(here)).toContain('view-first.txt');
	await page.getByRole('dialog', { name: 'view-first.txt' }).getByRole('button', { name: 'Move to trash' }).click();
	await expect(page.getByRole('dialog', { name: 'view-two.txt' })).toBeVisible(); // on to the next
	await expect.poll(() => names(here)).toEqual(['view-two.txt']);
	await page.getByRole('dialog', { name: 'view-two.txt' }).getByRole('button', { name: 'Move to trash' }).click();
	await expect(page.getByRole('dialog', { name: /view-/ })).toHaveCount(0); // nothing left to show
	await expect.poll(() => names(here)).toEqual([]);
});

test('files are brought in from another service, never from this server itself (K1041)', async () => {
	// A Takeout zip in My files, brought in from the dialog: it says how it went, and no error (K1103).
	const zip = new AdmZipLike();
	zip.add('Takeout/Google Photos/Trip/a.jpg', 'pic');
	zip.add('Takeout/Google Photos/Trip/a.jpg.json', JSON.stringify({ title: 'a.jpg', photoTakenTime: { timestamp: '1600000000' } }));
	await putBytes('takeout-test.zip', zip.bytes());
	await page.goto('/settings#files');
	await page.getByRole('button', { name: 'Bring in files', exact: true }).click();
	const box = page.getByRole('dialog', { name: 'Bring in files' });
	// First where the files are, as large rows (K1204); this server has no Dropbox key, so no Dropbox (K1140).
	// Immich too, since 2026-12-09 (ADR 0055).
	const sources = box.getByRole('list', { name: 'Sources' });
	await expect(sources.getByRole('button')).toHaveCount(3);
	await expect(sources.getByRole('button', { name: /Dropbox/ })).toHaveCount(0);
	expect((await sources.getByRole('button').first().boundingBox())!.height).toBeGreaterThan(56);
	await sources.getByRole('button', { name: /Nextcloud, ownCloud or a NAS/ }).click();
	await expect(box.getByRole('heading', { name: 'Nextcloud, ownCloud or a NAS' })).toBeVisible();
	// KeptBox's own WebDAV, at this server's address: refused, as anything only the server can reach.
	await box.getByLabel('WebDAV address').fill(new URL('/dav/', page.url()).href);
	await box.getByLabel('Username').fill('alice');
	await box.getByLabel('Password').fill('correct horse battery');
	await box.getByRole('button', { name: 'Bring them in' }).click();
	await expect(box.getByRole('alert')).toContainText('this server itself');
	await box.getByRole('button', { name: 'All sources' }).click();
	// Immich with a key: the same, at this server's address; the key is asked for, and is no text to read.
	await sources.getByRole('button', { name: /Immich/ }).click();
	await expect(box.getByRole('heading', { name: 'Immich' })).toBeVisible();
	await expect(box.getByLabel('API key')).toHaveCSS('-webkit-text-security', 'disc');
	await box.getByLabel('Immich address').fill(new URL('/', page.url()).href);
	await box.getByLabel('API key').fill('a-key-from-immich');
	await box.getByRole('button', { name: 'Bring them in' }).click();
	await expect(box.getByRole('alert')).toContainText('this server itself');
	await box.getByRole('button', { name: 'All sources' }).click();
	await sources.getByRole('button', { name: /Google Drive and Photos/ }).click();
	await expect(box.getByRole('link', { name: 'takeout.google.com' })).toHaveAttribute('href', 'https://takeout.google.com');
	await box.getByRole('listitem').filter({ hasText: 'takeout-test.zip' }).getByRole('button', { name: 'Bring in' }).click();
	await expect(box.getByRole('status')).toContainText('Done');
	await expect(box.getByRole('alert')).toHaveCount(0);
	await expect(page.getByText(/Cannot read properties/)).toHaveCount(0);
});

// A big file coming looked frozen (the owner, 2026-12-09): the bytes so far of all there is, the pace, and the
// time left also when some were there already from a run before.
test('an import shows its bytes as they come, its pace and the time left', async () => {
	let looks = 0;
	const started = Date.now() - 20_000;
	await page.route('**/api/v1/me/import', (r) => {
		if (r.request().method() !== 'GET') return r.continue();
		looks++;
		return r.fulfill({ json: { job: { kind: 'immich', from: 'photos.home', state: 'running', phase: 'files', files: 3, bytes: looks * 50_000_000, skipped: 0, had: 2, folders: 2, total: 100, total_bytes: 4_000_000_000, started_at: started } } });
	});
	// The test before leaves the dialog open on this very page, and a hash alone does not load it again.
	await page.goto('/');
	await page.goto('/settings#files');
	await page.getByRole('button', { name: 'Bring in files', exact: true }).click();
	const box = page.getByRole('dialog', { name: 'Bring in files' });
	await expect(box.getByText(/3 of 100 files, .+ of 3\.7 GB/)).toBeVisible();
	await expect(box.locator('[data-import-speed]')).toHaveText(/MB\/s$/, { timeout: 10_000 });
	await expect(box.getByText(/min left|h left/)).toBeVisible();
	await expect(box.getByRole('progressbar')).toHaveAttribute('aria-valuenow', /^\d+$/);
	await page.unroute('**/api/v1/me/import');
	await page.keyboard.press('Escape');
});

// What comes from Immich besides the photos is asked (the owner, 2026-12-09): the albums always, the names only
// where faces are not looked for, as there they would wait.
test('an Immich import asks for the photos, the videos, the albums and the names (the owner, 2026-12-12)', async () => {
	let sent: Record<string, unknown> | null = null;
	let off = false;
	await page.route('**/api/v1/people', (r) => r.fulfill({ json: off ? { available: false, off: true, items: [] } : { available: true, scanned: 0, total: 0, items: [] } }));
	await page.route('**/api/v1/me/import', (r) => {
		if (r.request().method() !== 'POST') return r.fulfill({ json: { job: null } });
		sent = r.request().postDataJSON();
		return r.fulfill({ status: 400, json: { error: { code: 'bad_request', message: 'stopped here' } } });
	});
	for (const faces of ['on', 'off']) {
		off = faces === 'off';
		await page.goto('/');
		await page.goto('/settings#files');
		await page.getByRole('button', { name: 'Bring in files', exact: true }).click();
		const box = page.getByRole('dialog', { name: 'Bring in files' });
		await box.getByRole('list', { name: 'Sources' }).getByRole('button', { name: /Immich/ }).click();
		const photos = box.getByRole('checkbox', { name: 'The photos' });
		const videos = box.getByRole('checkbox', { name: 'The videos' });
		await expect(photos).toBeChecked();
		await expect(videos).toBeChecked();
		await expect(box.getByRole('checkbox', { name: 'The albums' })).toBeChecked();
		// The names are asked for either way; where faces are off, it says they wait for them.
		const names = box.getByRole('checkbox', { name: /The names of the people/ });
		await expect(names).toBeChecked();
		await expect(names).toHaveAccessibleName(off ? /The names wait/ : /goes to the face found/);
		if (off) await names.uncheck();
		await box.getByRole('checkbox', { name: 'The albums' }).uncheck();
		await box.getByLabel('Immich address').fill('http://photos.example:2283');
		await box.getByLabel('API key').fill('a-key');
		// Neither the photos nor the videos: nothing would come, so it cannot start.
		await photos.uncheck();
		await videos.uncheck();
		await expect(box.getByText('Choose the photos, the videos or both.')).toBeVisible();
		await expect(box.getByRole('button', { name: 'Bring them in' })).toBeDisabled();
		await (off ? videos : photos).check();
		await box.getByRole('button', { name: 'Bring them in' }).click();
		await expect(box.getByRole('alert')).toContainText('stopped here');
		expect(sent).toMatchObject({ kind: 'immich', no_albums: true, no_people: off, no_photos: off, no_videos: !off });
		await page.keyboard.press('Escape');
	}
	await page.unroute('**/api/v1/people');
	await page.unroute('**/api/v1/me/import');
});

test('a new text document is written and saved where one is (K1037)', async () => {
	const here = await folder('Notes');
	await page.goto(`/folder/${here}`);
	await page.getByRole('button', { name: 'New', exact: true }).click();
	await page.getByRole('dialog', { name: 'Add' }).getByRole('button', { name: 'New text document' }).click();
	const dlg = page.getByRole('dialog', { name: 'New text document' });
	await dlg.getByRole('button', { name: 'Rename New document.md' }).click();
	const rename = page.getByRole('dialog', { name: 'Rename', exact: true });
	await rename.getByRole('textbox', { name: 'Name' }).fill('shopping');
	await rename.getByRole('button', { name: 'Save' }).click();
	await dlg.getByRole('textbox', { name: 'Text' }).fill('milk, bread');
	await dlg.getByRole('button', { name: 'Save' }).click();
	await expect(row('shopping.md')).toBeVisible();
	const items = (await (await page.request.get(`/api/v1/nodes/${here}/children`)).json()).items as { id: string; name: string }[];
	const made = items.find((n) => n.name === 'shopping.md')!;
	expect(await (await page.request.get(`/api/v1/nodes/${made.id}/content`)).text()).toBe('milk, bread');
});

test('a heart marks a file for the Favorites page, and comes off again', async () => {
	const here = await folder('Hearts');
	await put('loved.txt', 'with love', here);
	await page.goto(`/folder/${here}`);
	await act('loved.txt', 'Add to favorites');
	// On a wide screen the row's own heart, red, says it; the small one by the name is for narrow ones.
	await expect(row('loved.txt').getByRole('button', { name: 'Remove from favorites' })).toBeVisible();
	await page.getByRole('link', { name: 'Favorites' }).click();
	await expect(page.getByRole('heading', { name: 'Favorites' })).toBeVisible();
	await expect(row('loved.txt')).toBeVisible();
	// From the viewer, on a page of its own: it opens, and the heart comes off.
	await row('loved.txt').getByText('loved.txt', { exact: true }).click();
	const viewer = page.getByRole('dialog', { name: 'loved.txt' });
	await expect(viewer.getByRole('button', { name: 'Remove from favorites' })).toHaveAttribute('aria-pressed', 'true');
	await viewer.getByRole('button', { name: 'Remove from favorites' }).click();
	await expect(viewer.getByRole('button', { name: 'Add to favorites' })).toBeVisible();
	await page.keyboard.press('Escape');
	await page.reload();
	await expect(page.getByText('No favorites yet')).toBeVisible();
});

// Favorites as My files (K1724): folders first, whenever they got their heart, and the same filter.
test('favorites list folders first and filter as My files', async () => {
	const here = await folder('Fav order');
	const file = await put('zz-first-loved.txt', 'loved before the folder', here);
	const dir = await folder('aa loved folder');
	await page.request.put(`/api/v1/nodes/${file}/favorite`);
	await page.request.put(`/api/v1/nodes/${dir}/favorite`);
	await page.goto('/favorites');
	await expect(row('aa loved folder')).toBeVisible();
	const order = await page.getByRole('row').evaluateAll((rows) => rows.map((r) => r.textContent ?? ''));
	const at = (text: string) => order.findIndex((r) => r.includes(text));
	expect(at('aa loved folder')).toBeLessThan(at('zz-first-loved.txt'));
	await page.getByRole('combobox', { name: 'Show' }).selectOption('folders');
	await expect(row('zz-first-loved.txt')).toHaveCount(0);
	await expect(row('aa loved folder')).toBeVisible();
	await page.request.delete(`/api/v1/nodes/${file}/favorite`);
	await page.request.delete(`/api/v1/nodes/${dir}/favorite`);
});

test('grids ask for pictures sharp enough for the screen', async () => {
	await page.goto('/type/images');
	const img = page.locator('img[srcset]').first();
	await expect(img).toHaveAttribute('srcset', /size=768/);
	// A photos page: days with their dates over a grid (K1018); a click opens, the box chooses.
	await expect(page.locator('[data-day]').first()).toBeVisible();
	const tile = page.locator('[data-node]').first();
	await tile.hover();
	await tile.getByRole('checkbox').click();
	await expect(page.getByRole('toolbar', { name: 'Selection' })).toBeVisible();
	await tile.getByRole('checkbox').click();
	await tile.click();
	await expect(page.getByRole('button', { name: 'Close preview' })).toBeVisible();
	await page.getByRole('button', { name: 'Close preview' }).click();
});

test('a grid takes up to 12 columns, fewer when the side menu is dragged wider (K605, K607)', async () => {
	await page.setViewportSize({ width: 1600, height: 900 });
	const box = await folder('Many columns');
	for (let i = 0; i < 14; i++) await page.request.post(`/api/v1/nodes/${box}/children`, { data: { name: `f${i}`, kind: 'dir' } });
	await page.goto(`/folder/${box}`);
	await page.evaluate(() => localStorage.setItem('kept-view', 'grid'));
	await page.reload();
	// Smaller a step at a time, to twelve at most (K1309); then the − stops.
	const smaller = page.getByRole('button', { name: 'Smaller tiles' }).first();
	for (let i = 0; i < 12 && (await smaller.isEnabled()); i++) await smaller.click();
	await expect(smaller).toBeDisabled();
	const grid = page.getByRole('grid');
	// Waited for each time: the grid hears of its new width a moment after the window has it.
	const columns = () => expect.poll(() => grid.evaluate((el) => getComputedStyle(el).gridTemplateColumns.split(' ').length));
	await columns().toBe(12);
	const edge = page.getByRole('button', { name: 'Side menu width' });
	const nav = page.getByRole('navigation', { name: 'Main' }).first();
	const before = (await nav.boundingBox())!.width;
	const at = (await edge.boundingBox())!;
	await page.mouse.move(at.x + at.width / 2, at.y + 200);
	await page.mouse.down();
	await page.mouse.move(at.x + 400, at.y + 200, { steps: 5 });
	await page.mouse.up();
	const after = (await nav.boundingBox())!.width;
	expect(after).toBeGreaterThan(before);
	expect(after).toBeLessThanOrEqual(before * 1.5 + 1); // at most half as wide again
	await page.setViewportSize({ width: 1000, height: 800 });
	await columns().toBeLessThan(12); // fewer rather than squeezed
	// Larger: fewer columns; the compact view takes the same steps.
	await page.setViewportSize({ width: 1600, height: 900 });
	await columns().toBe(12); // also beside the wider side menu
	await page.getByRole('button', { name: 'Larger tiles' }).first().click();
	await columns().toBeLessThan(12);
	await page.getByRole('button', { name: 'Compact view' }).first().click();
	await expect(page.getByRole('button', { name: 'Larger tiles' }).first()).toBeVisible();
	await page.evaluate(() => {
		localStorage.setItem('kept-view', 'list');
		localStorage.removeItem('kept-grid-columns');
		localStorage.removeItem('kept-side-width');
	});
	await page.setViewportSize({ width: 1280, height: 720 });
});

test('a folder of thousands draws only what is near, and all of it is there', async () => {
	test.slow(); // it counts what is drawn, not how fast: 1200 rows drawn four times took 31 s with another build running beside it
	const big = await folder('Thousands');
	// Listed from the server, so that this needs no thousands of uploads.
	const files = Array.from({ length: 1200 }, (_, i) => ({ id: `n${i}`, parent_id: big, name: `row-${String(i).padStart(4, '0')}.txt`, kind: 'file', size: 1, content_hash: null, mime: 'text/plain', rev: 1, mtime: 1000, created_at: 1000, trashed_at: null }));
	// In parts, as the server gives a big folder (K819): the first part, then the rest.
	const asked: string[] = [];
	await page.route(`**/api/v1/nodes/${big}/children*`, (route) => {
		const u = new URL(route.request().url());
		asked.push(u.search);
		const offset = Number(u.searchParams.get('offset') ?? 0), limit = Number(u.searchParams.get('limit') ?? files.length);
		return route.fulfill({ json: { items: files.slice(offset, offset + limit), total: files.length } });
	});
	await page.goto(`/folder/${big}`);
	await expect(row('row-0000.txt')).toBeVisible();
	await expect.poll(() => asked.length).toBeGreaterThanOrEqual(2);
	expect(asked[0]).toBe('?offset=0&limit=500');
	const drawn = () => page.locator('[data-index]').count();
	await page.waitForTimeout(1500); // the drawing ahead while idle has done what it does
	expect(await drawn()).toBeLessThanOrEqual(900); // near and a little ahead, not all (K902), and no further (K1110)
	// Scrolling brings more, down to the last.
	const scroller = page.locator('main');
	await expect
		.poll(
			async () => {
				await scroller.evaluate((el) => el.scrollTo(0, el.scrollHeight));
				return drawn();
			},
			{ timeout: 20_000 }
		)
		.toBe(1200);
	await expect(row('row-1199.txt')).toBeVisible();
	// Another view starts small again at once, not with all that was drawn: that took two seconds in a big
	// Camera folder (K1110). The tiles the grid first comes with are counted.
	await page.evaluate(() => {
		const w = window as unknown as { first: number };
		w.first = 0;
		new MutationObserver(() => (w.first ||= document.querySelectorAll('[role=gridcell][data-index]').length)).observe(document.querySelector('main')!, { childList: true, subtree: true });
	});
	await page.getByRole('button', { name: 'Grid view' }).click();
	await expect(page.getByRole('gridcell').first()).toBeVisible();
	const first = await page.evaluate(() => (window as unknown as { first: number }).first);
	expect(first).toBeGreaterThan(0);
	expect(first).toBeLessThan(400);
	await page.getByRole('button', { name: 'List view' }).click();
	// Select all takes what is not drawn too.
	await page.goto(`/folder/${big}`);
	await row('row-0000.txt').getByText('row-0000.txt', { exact: true }).click({ modifiers: ['Control'] });
	await page.getByRole('button', { name: 'Select all' }).click();
	await expect(page.getByText('1200 selected')).toBeVisible();
	// Ended here: a selection keeps a step in the history, and the next test's page.goto was cut off
	// by it now and then (net::ERR_ABORTED).
	await page.getByRole('button', { name: 'Clear selection' }).click();
	await expect(page.getByText('1200 selected')).toHaveCount(0);
	await page.unroute(`**/api/v1/nodes/${big}/children*`);
});

// Documents of thousands (the owner, 2026-12-06): the first part, sorted on the server; the next only when
// scrolled near the end, not all of it at once; a new order asks again from the start.
test('a kind of thousands comes in parts as it is scrolled, sorted on the server', async () => {
	const docs = Array.from({ length: 1200 }, (_, i) => ({ id: `d${i}`, parent_id: 'x', name: `doc-${String(i).padStart(4, '0')}.pdf`, kind: 'file', size: 1, content_hash: null, mime: 'application/pdf', rev: 1, mtime: 1000, created_at: 1000, trashed_at: null }));
	const asked: URLSearchParams[] = [];
	await page.route('**/api/v1/files?*', (route) => {
		const u = new URL(route.request().url());
		if (u.searchParams.get('type') !== 'documents') return route.fallback();
		asked.push(u.searchParams);
		const offset = Number(u.searchParams.get('offset') ?? 0), limit = Number(u.searchParams.get('limit') ?? 1000);
		return route.fulfill({ json: { items: docs.slice(offset, offset + limit), more: offset + limit < docs.length } });
	});
	await page.goto('/type/documents');
	await expect(row('doc-0000.pdf')).toBeVisible();
	await page.waitForTimeout(1000);
	// Only the first part until scrolled (a change elsewhere may ask for it again, never for the next).
	expect(asked.map((q) => q.get('offset')).filter(Boolean), 'only the first part, until scrolled').toEqual([]);
	expect(asked[0].get('offset')).toBeNull(); // 0 is left out
	expect(asked[0].get('limit')).toBe('500');
	expect(['name', 'name-desc', 'smallest', 'size', 'date', 'oldest', 'type', 'type-desc']).toContain(asked[0].get('sort'));
	const scroller = page.locator('main');
	await expect
		.poll(
			async () => {
				await scroller.evaluate((el) => el.scrollTo(0, el.scrollHeight));
				return page.locator('[data-index]').count();
			},
			{ timeout: 20_000 }
		)
		.toBe(1200);
	expect([...new Set(asked.map((q) => q.get('offset') ?? '0'))]).toEqual(['0', '500', '1000']);
	await expect(page.getByText('Loading more…')).toHaveCount(0);
	// Another order: from the start again, in that order.
	const before = asked.length;
	const was = asked[0].get('sort');
	await page.getByRole('button', { name: 'Sort by' }).click();
	await page.getByRole('menuitemradio', { name: was === 'size' || was === 'smallest' ? 'Name' : 'Size' }).click();
	await page.keyboard.press('Escape');
	await expect.poll(() => asked.length).toBeGreaterThan(before);
	expect(asked[before].get('sort')).not.toBe(was);
	expect(asked[before].get('offset')).toBeNull();
	await page.unroute('**/api/v1/files?*');
});

// Last, as it cleans up whatever copies the tests before it left.
test('identical files: one copy of each stays, the chosen one, and the rest go to the trash', async () => {
	const elsewhere = await folder('Twins');
	const same = 'the very same bytes, three times over';
	await put('twin-a.txt', same);
	await put('twin-b.txt', same, elsewhere);
	await put('twin-c.txt', same);
	await put('pair-a.txt', 'another pair of files');
	await put('pair-b.txt', 'another pair of files', elsewhere);
	await page.goto('/storage');
	const section = page.getByRole('region', { name: 'Identical files' });
	await expect(section.getByText(/more than once/)).toBeVisible();
	const more = section.getByRole('button', { name: /Show more/ }); // what earlier tests left may waste more
	if (await more.count()) await more.click();
	const twins = section.locator('[data-duplicates]').filter({ hasText: 'twin-a' });
	await expect(twins).toContainText('3 copies · frees');
	await expect(twins.getByRole('radio')).toHaveCount(0); // one row each until it is looked into
	await twins.getByRole('button', { name: /twin-a/ }).click();
	await expect(twins).toContainText('My files / Twins');
	await expect(twins.getByRole('radio', { name: 'Keep twin-a.txt in My files' })).toBeChecked(); // the first to arrive
	// The one chosen stays, whichever it is.
	await twins.getByRole('radio', { name: 'Keep twin-b.txt in Twins' }).check();
	await twins.getByRole('button', { name: 'Trash the others' }).click();
	await expect(twins).toHaveCount(0);
	expect(await names(elsewhere)).toContain('twin-b.txt');
	const left = await names(root);
	expect(left).not.toContain('twin-a.txt');
	expect(left).not.toContain('twin-c.txt');
	await expect(page.locator('[data-kind=success]').filter({ hasText: /2 moved to the trash/ })).toBeVisible(); // it says it worked
	// A copy of the rest stays after cleaning everything, and nothing is left to clean.
	await section.getByRole('button', { name: 'Clean up all' }).click();
	await page.getByRole('dialog').getByRole('button', { name: 'Move to trash' }).click();
	await expect(section).toContainText('No two of your files are the same.');
	expect(await names(root)).toContain('pair-a.txt');
	expect(await names(elsewhere)).not.toContain('pair-b.txt');
	// In the trash they count no more, and come back from there.
	await page.goto('/trash');
	await expect(row('twin-a.txt')).toBeVisible();
});

// The owner's third test: what is done most on the row itself, the heart red, and choosing in a column of its own.
test('a wide list has download, rename and heart on the row, and a column of tick boxes', async () => {
	const place = await folder(`rows-${Date.now()}`);
	await put('first.txt', 'one', place);
	await put('second.txt', 'two', place);
	await page.setViewportSize({ width: 1360, height: 860 });
	await page.goto(`/folder/${place}`);
	const first = row('first.txt');
	expect((await first.boundingBox())!.height).toBeLessThan(60); // the small list as it was, h-14 at this page's rem (2026-12-20)
	await first.hover();
	const hover = await first.evaluate((element) => getComputedStyle(element).backgroundColor);
	await page.mouse.down();
	try {
		await expect(first).not.toHaveCSS('background-color', hover);
	} finally {
		await page.mouse.move(5, 5);
		await page.mouse.up();
	}
	// That press and drag drew a selection box; a click on the blank space under the rows lets it go.
	const under = (await row('second.txt').boundingBox())!;
	await page.mouse.click(under.x + under.width - 100, under.y + under.height + 40);
	await expect(page.locator('[role=row][aria-selected=true]')).toHaveCount(0);
	await first.getByRole('button', { name: 'Add to favorites' }).click();
	await expect(first.getByRole('button', { name: 'Remove from favorites' })).toBeVisible();
	expect(((await (await page.request.get(`/api/v1/nodes/${place}/children`)).json()).items as { name: string; favorite?: boolean }[]).find((n) => n.name === 'first.txt')?.favorite).toBe(true);
	await expect(first.getByRole('button', { name: 'Download' })).toBeAttached();
	await expect(first.getByRole('button', { name: 'Rename' })).toBeAttached();
	// The tick boxes show under the mouse only, near the left edge (K1128).
	const box = row('second.txt').getByRole('checkbox', { name: 'Select second.txt' });
	await page.mouse.move(5, 5);
	await expect(box).toHaveCSS('opacity', '0');
	await row('second.txt').hover();
	await expect(box).toHaveCSS('opacity', '1');
	expect((await box.boundingBox())!.x - (await row('second.txt').boundingBox())!.x).toBeLessThan(16);
	// The tick box of a row chooses it, the one at the head chooses all, and again none.
	await box.click();
	await page.mouse.move(5, 5);
	await expect(row('first.txt').getByRole('checkbox')).toHaveCSS('opacity', '1'); // once one is chosen, all show
	await expect(page.getByText('1 selected')).toBeVisible();
	await page.getByRole('checkbox', { name: 'Select all' }).click();
	await expect(page.getByText('2 selected')).toBeVisible();
	await page.getByRole('checkbox', { name: 'Select all' }).click();
	await expect(page.getByText(/selected/)).toHaveCount(0);
	// Narrow, the row keeps only the menu: nothing crowds.
	await page.setViewportSize({ width: 900, height: 700 });
	await expect(first.getByRole('button', { name: 'Rename' })).toBeHidden();
});

// Albums on the web (K301, ADR 0034): photos chosen on Photos go into a new album; it is shared, the other
// person sees it as from me and leaves it; deleting it leaves every photo where it is.
test('albums: chosen on Photos into a new one, shared, left, deleted, the photos untouched (K301)', async ({ browser }) => {
	const a = await put('album-a.jpg', 'a picture', root);
	const b = await put('album-b.jpg', 'another picture', root);
	await page.goto('/type/images');
	for (const id of [a, b]) {
		const tile = page.locator(`[data-node="${id}"]`);
		await tile.hover();
		await tile.getByRole('checkbox').click();
	}
	await page.getByRole('toolbar', { name: 'Selection' }).getByRole('button', { name: 'Add to album' }).click();
	const into = page.getByRole('dialog', { name: 'Add to album' });
	await into.getByRole('button', { name: 'New album' }).click();
	await page.getByRole('textbox', { name: 'Name' }).fill('Summer K301');
	await page.getByRole('button', { name: 'Create', exact: true }).click();
	await expect(page.getByText('Added to Summer K301')).toBeVisible();

	await page.getByRole('navigation', { name: 'Photos' }).getByRole('link', { name: 'Albums' }).click();
	const card = page.locator('[data-album]').filter({ hasText: 'Summer K301' });
	await expect(card).toContainText('2 items');
	await card.click();
	await expect(page.getByRole('heading', { name: 'Summer K301' })).toBeVisible();
	await expect(page.locator('[data-node]')).toHaveCount(2);

	// Shared with someone who may add: they see it as from me, and leave it.
	await page.request.post('/api/v1/admin/users', { data: { username: 'albumfriend', email: 'albumfriend@example.com', password: 'a long enough password', is_admin: false, quota_bytes: null } });
	await page.getByRole('button', { name: 'Share album' }).click();
	const share = page.getByRole('dialog', { name: 'Share album' });
	await share.getByRole('combobox').fill('albumfriend');
	await share.getByRole('button', { name: 'Share', exact: true }).click();
	await expect(share.getByRole('list', { name: 'Shared with' })).toContainText('albumfriend');
	await share.getByRole('button', { name: 'Close' }).click();
	await expect(page.getByText('Shared with albumfriend')).toBeVisible();
	// On the page of what is shared with people too: the album, with whom and what they may (the owner, 2026-12-12).
	const back = page.url();
	await page.goto('/links');
	await page.getByRole('tab', { name: /People/ }).click();
	const row = page.getByRole('listitem').filter({ has: page.locator('[data-shared-album]') }).filter({ hasText: 'Summer K301' });
	await expect(row).toBeVisible();
	await expect(row.locator('[data-rights]')).toHaveAttribute('aria-label', 'albumfriend · Can view and add');
	await row.locator('[data-shared-album]').click();
	await expect(page).toHaveURL(back);

	const ctx = await browser.newContext({ baseURL: new URL(page.url()).origin });
	const friend = await ctx.newPage();
	await signedIn(friend.request, { username: 'albumfriend', password: 'a long enough password' });
	await friend.goto('/albums');
	const theirs = friend.locator('[data-album]').filter({ hasText: 'Summer K301' });
	await expect(theirs).toContainText(`From ${account.username}`);
	await theirs.click();
	await expect(friend.locator('[data-node]')).toHaveCount(2);
	// Through the album only: the photo is not theirs as a file.
	expect((await friend.request.get(`/api/v1/nodes/${a}`)).status()).toBe(404);
	// Who is in it and what each may do is there for a member too, to see and not to change (the owner, 2026-12-23).
	await friend.getByRole('button', { name: 'More actions' }).click();
	await friend.getByRole('menuitem', { name: 'Who is in this album' }).click();
	const who = friend.getByRole('dialog', { name: 'Who is in this album' });
	await expect(who.getByRole('listitem').filter({ hasText: 'Owner' })).toHaveCount(1);
	await expect(who.getByRole('listitem').filter({ hasText: 'albumfriend' })).toHaveCount(1);
	await expect(who.getByRole('checkbox')).toHaveCount(0);
	await who.getByRole('button', { name: 'Close' }).click();
	await friend.getByRole('button', { name: 'More actions' }).click();
	await friend.getByRole('menuitem', { name: 'Leave album' }).click();
	await friend.getByRole('button', { name: 'Leave', exact: true }).click();
	await expect(friend).toHaveURL(/\/albums$/);
	await expect(friend.locator('[data-album]').filter({ hasText: 'Summer K301' })).toHaveCount(0);
	await ctx.close();

	// Deleted at once, no question, with Undo (K1736): taken back, it is there; deleted again and left, it
	// goes for good, the photos staying.
	await page.reload();
	const albumUrl = page.url();
	await page.getByRole('button', { name: 'More actions' }).click();
	await page.getByRole('menuitem', { name: 'Delete album' }).click();
	await expect(page).toHaveURL(/\/albums$/);
	await expect(page.locator('[data-album]').filter({ hasText: 'Summer K301' })).toHaveCount(0);
	await page.getByRole('button', { name: 'Undo' }).click();
	await expect(page.locator('[data-album]').filter({ hasText: 'Summer K301' })).toHaveCount(1);
	await page.goto(albumUrl);
	await page.getByRole('button', { name: 'More actions' }).click();
	await page.getByRole('menuitem', { name: 'Delete album' }).click();
	await expect(page.getByText('Deleted “Summer K301”')).toBeVisible();
	await expect.poll(async () => (await page.request.get(albumUrl.replace(/.*\/albums\//, '/api/v1/albums/'))).status(), { timeout: 15_000 }).toBe(404);
	for (const id of [a, b]) expect((await page.request.get(`/api/v1/nodes/${id}`)).status()).toBe(200);
});

// An album's photos, and those to add, as Photos shows them (K1713): by day; a click chooses on the add page,
// Shift chooses all between.
test('albums: photos added from a Photos-like page, Shift choosing a range, shown by day (K1713)', async () => {
	const ids: string[] = [];
	for (const n of ['k1713-a', 'k1713-b', 'k1713-c', 'k1713-d']) ids.push(await put(`${n}.jpg`, `picture ${n}`, root));
	const made = await (await page.request.post('/api/v1/albums', { data: { name: 'Range K1713', items: [] } })).json();
	await page.goto(`/albums/${made.id}`);
	await page.getByRole('link', { name: 'Add', exact: true }).click();
	await expect(page).toHaveURL(new RegExp(`/albums/${made.id}/add$`));
	await expect(page.getByRole('heading', { name: 'Add to Range K1713' })).toBeVisible();
	const tiles = page.locator('[data-node]');
	const order = await tiles.evaluateAll((els) => els.map((e) => e.getAttribute('data-node')));
	const mine = order.filter((x) => ids.includes(x!));
	expect(mine).toHaveLength(4);
	await page.locator(`[data-node="${mine[0]}"]`).click();
	await expect(page.getByRole('heading', { name: '1 selected' })).toBeVisible();
	await page.locator(`[data-node="${mine[2]}"]`).click({ modifiers: ['Shift'] });
	const between = order.slice(order.indexOf(mine[0]), order.indexOf(mine[2]) + 1);
	await expect(page.getByRole('heading', { name: `${between.length} selected` })).toBeVisible();
	// The button is at the bottom and says how many (K1714), not a plain Add in a corner.
	await page.getByRole('button', { name: `Add ${between.length}`, exact: true }).click();
	await expect(page).toHaveURL(new RegExp(`/albums/${made.id}$`));
	await expect(page.locator('[data-node]')).toHaveCount(between.length);
	await expect(page.locator('[data-day]').first()).toBeVisible();
	const inAlbum = (await (await page.request.get(`/api/v1/albums/${made.id}/items`)).json()).items.map((n: { id: string }) => n.id);
	expect(new Set(inAlbum)).toEqual(new Set(between));
	await page.request.delete(`/api/v1/albums/${made.id}`);
});

// From My files and Photos too (K1714): a photo's menu puts it into an album; a document's has no such line.
test('albums: a photo added from My files\' menu and from Photos\' (K1714)', async () => {
	const pic = await put('k1714-pic.jpg', 'a picture', root);
	const doc = await put('k1714-doc.txt', 'words', root);
	const made = await (await page.request.post('/api/v1/albums', { data: { name: 'From files K1714', items: [] } })).json();
	await page.goto('/');
	const row = (name: string) => page.getByRole('row').filter({ has: page.getByText(name, { exact: true }) });
	await row('k1714-doc.txt').click({ button: 'right' });
	await expect(page.getByRole('menuitem', { name: 'Rename' })).toBeVisible();
	await expect(page.getByRole('menuitem', { name: 'Add to album' })).toHaveCount(0);
	await page.keyboard.press('Escape');
	await row('k1714-pic.jpg').click({ button: 'right' });
	await page.getByRole('menuitem', { name: 'Add to album' }).click();
	await page.getByRole('dialog', { name: 'Add to album' }).getByRole('button', { name: 'From files K1714' }).click();
	await expect(page.getByText('Added to From files K1714')).toBeVisible();
	let inAlbum = (await (await page.request.get(`/api/v1/albums/${made.id}/items`)).json()).items.map((n: { id: string }) => n.id);
	expect(inAlbum).toEqual([pic]);

	const other = await put('k1714-other.jpg', 'another picture', root);
	await page.goto('/type/images');
	await page.locator(`[data-node="${other}"]`).click({ button: 'right' });
	await page.getByRole('menuitem', { name: 'Add to album' }).click();
	await page.getByRole('dialog', { name: 'Add to album' }).getByRole('button', { name: 'From files K1714' }).click();
	await expect(page.getByText('Added to From files K1714')).toBeVisible();
	inAlbum = (await (await page.request.get(`/api/v1/albums/${made.id}/items`)).json()).items.map((n: { id: string }) => n.id);
	expect(new Set(inAlbum)).toEqual(new Set([pic, other]));
	await page.request.delete(`/api/v1/albums/${made.id}`);
	await page.request.delete(`/api/v1/nodes/${doc}`);
});

// An album is the Photos page (K1725): its sizes, a chosen photo's ⋮ with Photos' actions, the selection
// bar over the tabs and nothing wider than a phone's screen when choosing.
test('an album page has what Photos has, and nothing spills over on a phone', async ({ browser }) => {
	const a = await put('k1725-a.jpg', 'picture a', root);
	const b = await put('k1725-b.jpg', 'picture b', root);
	const made = await (await page.request.post('/api/v1/albums', { data: { name: 'Like Photos K1725', items: [a, b] } })).json();
	await page.goto(`/albums/${made.id}`);
	await expect(page.getByRole('group', { name: 'Size' })).toBeVisible();
	const tile = page.locator(`[data-node="${a}"]`);
	const before = (await tile.boundingBox())!.width;
	await page.getByRole('button', { name: 'Larger' }).click();
	await expect.poll(async () => (await tile.boundingBox())!.width).toBeGreaterThan(before);
	await page.getByRole('button', { name: 'Smaller' }).click();
	await tile.hover();
	await tile.getByRole('checkbox').click();
	const bar = page.getByRole('toolbar', { name: 'Selection' });
	await bar.getByRole('button', { name: 'More actions' }).click();
	for (const name of ['Show in folder', 'Download', 'Make it the cover', 'Remove from album']) await expect(page.getByRole('menuitem', { name })).toBeVisible();
	await page.keyboard.press('Escape');
	// The bar sits over the tabs, as on Photos, not over the line saying who it is shared with.
	const tabs = (await page.getByRole('navigation', { name: 'Photos' }).boundingBox())!;
	const barBox = (await bar.boundingBox())!;
	expect(Math.abs(barBox.y - tabs.y)).toBeLessThan(12);

	// On a phone: choosing makes nothing wider than the screen.
	const ctx = await browser.newContext({ baseURL: new URL(page.url()).origin, viewport: { width: 390, height: 844 }, hasTouch: true, storageState: await page.context().storageState() });
	const phone = await ctx.newPage();
	await phone.goto(`/albums/${made.id}`);
	await phone.locator(`[data-node="${a}"]`).getByRole('checkbox').click({ force: true });
	await expect(phone.getByRole('toolbar', { name: 'Selection' })).toBeVisible();
	expect(await phone.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1)).toBe(true);
	await ctx.close();
	await page.request.delete(`/api/v1/albums/${made.id}`);
	void b;
});

// People (K1711): a card among the albums with four faces; the people; a person's photos by day, named.
// The test server has no faces helper, so what the server says of people is given here.
test('people: a card among the albums, the people, a person named and their photos (K1711)', async () => {
	const one = await put('k1711-a.jpg', 'face a', root);
	const two = await put('k1711-b.jpg', 'face b', root);
	const people = [
		{ id: 'p1', name: 'Esra', hidden: false, faces: 4, photos: 2, cover_face_id: 'f1' },
		...[2, 3, 4, 5].map((i) => ({ id: `p${i}`, name: '', hidden: false, faces: 3, photos: 3, cover_face_id: `f${i}` }))
	];
	const named: string[] = [];
	await page.route(/\/api\/v1\/people(\?.*)?$/, (r) => r.fulfill({ json: { available: true, scanned: 10, total: 10, items: people } }));
	await page.route(/\/api\/v1\/people\/p1\/photos(\?.*)?$/, async (r) => {
		const nodes = await Promise.all([one, two].map(async (id) => (await page.request.get(`/api/v1/nodes/${id}`)).json()));
		await r.fulfill({ json: { items: nodes } });
	});
	await page.route(/\/api\/v1\/people\/p1$/, async (r) => {
		named.push(r.request().postDataJSON().name);
		people[0].name = r.request().postDataJSON().name;
		await r.fulfill({ status: 204 });
	});
	await page.route(/\/api\/v1\/faces\//, (r) => r.fulfill({ status: 404 }));
	const deleted: string[] = [];
	await page.route(/\/api\/v1\/people\/p[2-5](\?.*)?$/, async (r) => {
		if (r.request().method() === 'DELETE') deleted.push(r.request().url());
		await r.fulfill({ status: r.request().method() === 'DELETE' ? 200 : 204, json: r.request().method() === 'DELETE' ? { trashed: 3 } : undefined });
	});
	await page.goto('/albums');
	const card = page.locator('[data-people-card]');
	await expect(card).toContainText('5 people');
	await expect(card.locator('img')).toHaveCount(4);
	await card.click();
	await expect(page).toHaveURL(/\/albums\/people$/);
	await expect(page.locator('[data-person]')).toHaveCount(5);
	// A click on a name names them at once (K1721); a hold, or the box, chooses people to hide or delete (K1727).
	await page.locator('[data-person-name="p2"]').click();
	await page.getByRole('textbox', { name: 'Name' }).fill('Can');
	await page.getByRole('button', { name: 'Save', exact: true }).click();
	await expect(page).toHaveURL(/\/albums\/people$/);
	await page.locator('[data-person-tile="p3"]').hover();
	await page.locator('[data-person-tile="p3"]').getByRole('checkbox').click();
	await page.locator('[data-person-tile="p4"]').getByRole('checkbox').click();
	const bar = page.getByRole('toolbar', { name: 'Selection' });
	await expect(bar).toContainText('2');
	await bar.getByRole('button', { name: 'Delete' }).click();
	await page.getByRole('button', { name: 'With their photos, to the trash' }).click();
	await expect.poll(() => deleted.length).toBe(2);
	expect(deleted.every((u) => u.includes('photos=trash'))).toBe(true);
	await page.locator('[data-person="p1"]').click();
	await expect(page.getByRole('heading', { name: 'Esra' })).toBeVisible();
	await expect(page.locator('[data-node]')).toHaveCount(2);
	await page.getByRole('button', { name: 'Rename' }).click();
	await page.getByRole('textbox', { name: 'Name' }).fill('Esra Y');
	await page.getByRole('button', { name: 'Save', exact: true }).click();
	await expect(page.getByRole('heading', { name: 'Esra Y' })).toBeVisible();
	expect(named).toEqual(['Esra Y']);
	await page.unrouteAll();
});

// The row of memories lies above the photos: coming after them, it pushed them from under the pointer.
test('the photos do not move when the row of memories comes', async () => {
	const now = new Date();
	const n = await put('stays-put.jpg', 'x', root);
	const old = { node: (await (await page.request.get(`/api/v1/nodes/${n}`)).json()), taken_at: Date.UTC(now.getFullYear() - 2, now.getMonth(), now.getDate(), 10) };
	await page.route('**/api/v1/me/on-this-day*', async (r) => {
		await new Promise((done) => setTimeout(done, 300));
		await r.fulfill({ json: { items: [old] } });
	});
	await page.goto('/type/images');
	const tile = page.locator(`[data-node="${n}"]`);
	await tile.waitFor();
	const before = await tile.boundingBox();
	await expect(page.getByRole('region', { name: 'On this day' })).toBeVisible();
	expect((await tile.boundingBox())!.y).toBe(before!.y);
	await page.unrouteAll();
	await page.request.delete(`/api/v1/nodes/${n}`, { headers: { 'If-Match': '"1"' } });
});

// The owner's list of 2026-12-12, later: albums chosen get a person in the bar (K7201); photos chosen are shared
// as several files in My files are (K7202).
test('albums chosen are shared from the bar, and photos chosen like files (K7201, K7202)', async () => {
	await page.request.post('/api/v1/admin/users', { data: { username: 'k7201-friend', email: 'k7201-friend@example.com', password: 'a long enough password', is_admin: false, quota_bytes: null } });
	const p1 = await put('k7202-one.jpg', 'one', root);
	const p2 = await put('k7202-two.jpg', 'two', root);
	const album = async (name: string, items: string[] = []) => (await (await page.request.post('/api/v1/albums', { data: { name, items } })).json()).id as string;
	const a = await album('Share K7201 a', [p1]);
	const b = await album('Share K7201 b');
	const c = await album('Share K7201 c');
	await page.request.post(`/api/v1/albums/${c}/members`, { data: { username: 'k7201-friend', can_add: false } });
	const members = async (id: string) => (await (await page.request.get(`/api/v1/albums/${id}`)).json()).members as { username: string; can_add: boolean }[];

	await page.goto('/albums');
	const bar = page.getByRole('toolbar', { name: 'Selection' });
	await page.getByRole('checkbox', { name: 'Select Share K7201 a' }).click({ force: true });
	await bar.getByRole('button', { name: 'Share album' }).click();
	const one = page.getByRole('dialog', { name: 'Share album' });
	await expect(one).toBeVisible(); // one album: its members, as from its page
	await one.getByRole('button', { name: 'Close' }).click();
	await expect(bar).toHaveCount(0);

	for (const name of ['Share K7201 a', 'Share K7201 b', 'Share K7201 c']) await page.getByRole('checkbox', { name: `Select ${name}` }).click({ force: true });
	await bar.getByRole('button', { name: 'Share albums' }).click();
	const many = page.getByRole('dialog', { name: 'Share 3 albums' });
	await many.getByRole('combobox', { name: 'Name or username' }).fill('k7201-friend');
	await many.getByRole('button', { name: 'Share', exact: true }).click();
	await expect(many.getByRole('list', { name: 'Shared with' })).toContainText('Shared; already a member of 1');
	expect(await members(a)).toEqual([expect.objectContaining({ username: 'k7201-friend', can_add: true })]);
	expect(await members(b)).toEqual([expect.objectContaining({ username: 'k7201-friend', can_add: true })]);
	expect(await members(c)).toEqual([expect.objectContaining({ username: 'k7201-friend', can_add: false })]); // kept as it was
	await many.getByRole('button', { name: 'Close' }).click();
	await expect(page.locator('[data-album]').filter({ hasText: 'Share K7201 b' })).toContainText('Shared with 1');

	// Photos chosen: Share, with people or one link.
	await page.goto('/type/images');
	// One at a time and not forced: the bar coming up moves the page, and so does the row of memories, and a forced click goes to where the photo was.
	for (const [i, id] of [p1, p2].entries()) {
		await page.locator(`[data-node="${id}"]`).hover();
		await page.locator(`[data-node="${id}"]`).getByRole('checkbox').click();
		await expect(bar).toContainText(`${i + 1} selected`);
	}
	await bar.getByRole('button', { name: 'Share' }).click();
	await page.getByRole('menuitem', { name: 'Share with people…' }).click();
	const people = page.getByRole('dialog', { name: 'Share 2 items with people' });
	await expect(people).toBeVisible();
	await expect(people.getByText(/takes room/)).toHaveCount(0); // photos: nobody adds to them
	await people.getByRole('button', { name: 'Close' }).first().click();
	await bar.getByRole('button', { name: 'Share' }).click();
	await page.getByRole('menuitem', { name: 'Share link…' }).click();
	const link = page.getByRole('dialog', { name: 'One link for 2 items' });
	await expect(link).toBeVisible();
	await link.getByRole('button', { name: 'Close' }).click();
	for (const id of [p1, p2]) await page.request.delete(`/api/v1/nodes/${id}`, { headers: { 'If-Match': '"1"' } });
});
