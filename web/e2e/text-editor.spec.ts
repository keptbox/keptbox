import { bothHalves, expect, goOnWith, test, type Page, type SignedIn } from './test.ts';
import { signedIn } from './helpers.ts';

const account = { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' };

async function openEditor(page: Page) {
	await page.getByRole('button', { name: 'New', exact: true }).click();
	await page.getByRole('dialog', { name: 'Add' }).getByRole('button', { name: 'New text document' }).click();
	return page.getByRole('dialog', { name: 'New text document' });
}

async function upload(page: Page, folder: string, name: string, text: string, replace = false) {
	const b64 = (s: string) => Buffer.from(s).toString('base64');
	const made = await page.request.post('/api/v1/uploads', { headers: {
		'Tus-Resumable': '1.0.0', 'Upload-Length': String(Buffer.byteLength(text)),
		'Upload-Metadata': `filename ${b64(name)},parent_id ${b64(folder)},on_conflict ${b64(replace ? 'replace' : 'rename')}`
	} });
	expect(made.status()).toBe(201);
	const complete = await page.request.patch(made.headers().location, {
		headers: { 'Tus-Resumable': '1.0.0', 'Upload-Offset': '0', 'Content-Type': 'application/offset+octet-stream' },
		data: Buffer.from(text)
	});
	expect(complete.status()).toBe(204);
	return complete.headers()['kept-node-id'];
}

const signIn = (page: Page) => signedIn(page.request, account);

let was: SignedIn;

test.beforeAll(async ({ browser }) => {
	const setup = await browser.newPage();
	try {
		await setup.request.post('/api/v1/setup', { data: account });
		await signIn(setup);
		was = await bothHalves(setup.context());
	} finally {
		await setup.close();
	}
});

test.beforeEach(async ({ page }, info) => {
	await goOnWith(page.context(), was);
	const me = await page.request.get('/api/v1/me');
	expect(me.ok()).toBeTruthy();
	const { root_id } = await me.json();
	const folder = await page.request.post(`/api/v1/nodes/${root_id}/children`, {
		data: { name: `Editor ${info.title}`, kind: 'dir', exist_ok: true }
	});
	expect(folder.ok()).toBeTruthy();
	await page.goto(`/folder/${(await folder.json()).id}`);
});

test('formats selections and continues lists with undo and redo', async ({ page }) => {
	const dialog = await openEditor(page);
	const input = dialog.getByRole('textbox', { name: 'Text' });
	await input.fill('bread');
	await input.selectText();
	for (const [button, source] of [['Bold', '**bread**'], ['Italic', '*bread*'], ['Heading 2', '## bread']]) {
		await dialog.getByRole('button', { name: button, exact: true }).click();
		await expect(input).toHaveValue(source);
		await dialog.getByRole('button', { name: button, exact: true }).click();
		await expect(input).toHaveValue('bread');
	}
	await dialog.getByRole('button', { name: 'Undo', exact: true }).click();
	await expect(input).toHaveValue('## bread');
	await dialog.getByRole('button', { name: 'Redo', exact: true }).click();
	await expect(input).toHaveValue('bread');
	await dialog.getByRole('button', { name: 'Bold', exact: true }).click();
	await dialog.getByRole('button', { name: 'Italic', exact: true }).click();
	await expect(input).toHaveValue('***bread***');
	await dialog.getByRole('button', { name: 'Bold', exact: true }).click();
	await expect(input).toHaveValue('*bread*');

	await input.fill('9. bread');
	await input.press('End');
	await input.press('Enter');
	await expect(input).toHaveValue('9. bread\n10. ');
	await input.press('Enter');
	await expect(input).toHaveValue('9. bread\n');

	await input.fill('- [x] written');
	await input.press('End');
	await dialog.getByRole('button', { name: 'Indent', exact: true }).click();
	await input.press('Enter');
	await expect(input).toHaveValue('  - [x] written\n  - [ ] ');
	await dialog.getByRole('button', { name: 'Outdent', exact: true }).click();
	await expect(input).toHaveValue('  - [x] written\n- [ ] ');
});

test('renders the Markdown subset and asks before opening a link', async ({ page }) => {
	const dialog = await openEditor(page);
	const opened: string[] = [];
	const images: string[] = [];
	await page.context().route('https://example.test/**', (route) => {
		if (route.request().resourceType() === 'image') images.push(route.request().url());
		return route.fulfill({ body: 'A test page' });
	});
	page.context().on('page', (popup) => { popup.on('framenavigated', (frame) => opened.push(frame.url())); });
	await dialog.getByRole('textbox', { name: 'Text' }).fill([
		'# Title', '', '**bold** *italic* ~~strike~~', '', '> Quoted', '',
		'- one', '  - nested', '', '3. ordered', '', '- [x] done', '',
		'`inline`', '', '```', 'a < b', '```', '', '---', '',
		'[Read](https://example.test/guide)', '![Remote image](https://example.test/image.png)',
		'[File](file:///tmp/example)', '<b>literal</b>'
	].join('\n'));
	await dialog.getByRole('button', { name: 'Preview', exact: true }).click();
	await expect(dialog.getByRole('heading', { name: 'Title' })).toBeVisible();
	await expect(dialog.locator('strong')).toHaveText('bold');
	await expect(dialog.locator('em')).toHaveText('italic');
	await expect(dialog.locator('s')).toHaveText('strike');
	await expect(dialog.locator('blockquote')).toHaveText('Quoted');
	await expect(dialog.locator('ul ul')).toContainText('nested');
	await expect(dialog.locator('ol li')).toHaveAttribute('value', '3');
	await expect(dialog.getByRole('checkbox', { name: 'Checked' })).toBeChecked();
	await expect(dialog.locator('code')).toHaveText('inline');
	await expect(dialog.locator('pre')).toHaveText('a < b');
	await expect(dialog.locator('hr')).toHaveCount(1);
	await expect(dialog.locator('img, b')).toHaveCount(0);
	await expect(dialog.getByText('<b>literal</b>', { exact: false })).toBeVisible();
	await expect(dialog.getByRole('button', { name: 'File', exact: true })).toHaveCount(0);
	expect(images).toEqual([]);
	expect(opened).toEqual([]);
	await dialog.getByRole('button', { name: 'Read', exact: true }).click();
	const confirmation = page.getByRole('dialog', { name: 'Open link?' });
	await expect(confirmation.getByText('https://example.test/guide')).toBeVisible();
	await confirmation.getByRole('button', { name: 'Cancel' }).click();
	expect(opened).toEqual([]);
	await dialog.getByRole('button', { name: 'Read', exact: true }).click();
	const popup = page.context().waitForEvent('page');
	await confirmation.getByRole('button', { name: 'Open link', exact: true }).click();
	const external = await popup;
	await external.waitForURL('https://example.test/guide');
	await external.close();
});

test('offers all three leave choices and keeps the draft through reload', async ({ page }) => {
	let dialog = await openEditor(page);
	await dialog.getByRole('textbox', { name: 'Text' }).fill('unfinished');
	await page.keyboard.press('Escape');
	const confirmation = page.getByRole('dialog', { name: 'Save changes?' });
	await confirmation.getByRole('button', { name: 'Cancel' }).click();
	await expect(dialog.getByRole('textbox', { name: 'Text' })).toHaveValue('unfinished');

	page.on('dialog', (event) => event.accept());
	await page.reload();
	dialog = await openEditor(page);
	const restore = page.getByRole('dialog', { name: 'Restore draft?' });
	await restore.getByRole('button', { name: 'Restore draft' }).click();
	await expect(dialog.getByRole('textbox', { name: 'Text' })).toHaveValue('unfinished');
	await dialog.getByRole('button', { name: 'Close', exact: true }).click();
	await confirmation.getByRole('button', { name: "Don't save" }).click();
	await expect(dialog).toHaveCount(0);

	dialog = await openEditor(page);
	await expect(restore).toHaveCount(0);
	await dialog.getByRole('textbox', { name: 'Text' }).fill('saved from the prompt');
	await dialog.getByRole('button', { name: 'Close', exact: true }).click();
	await confirmation.getByRole('button', { name: 'Save', exact: true }).click();
	await expect(page.getByRole('row').getByText('New document.md', { exact: true })).toBeVisible();
});

test('allows .txt without formatting or preview and opens Markdown in preview', async ({ page }) => {
	let dialog = await openEditor(page);
	await dialog.getByRole('button', { name: 'Rename New document.md' }).click();
	const rename = page.getByRole('dialog', { name: 'Rename', exact: true });
	await rename.getByRole('textbox').fill('Plain.txt');
	await rename.getByRole('button', { name: 'Save' }).click();
	await expect(dialog.getByRole('toolbar')).toHaveCount(0);
	await expect(dialog.getByRole('button', { name: 'Preview' })).toHaveCount(0);
	const input = dialog.getByRole('textbox', { name: 'Text' });
	await input.fill('- plain');
	await input.press('End');
	await input.press('Enter');
	await expect(input).toHaveValue('- plain\n- ');
	await dialog.getByRole('button', { name: 'Save' }).click();
	await expect(page.getByRole('row').getByText('Plain.txt', { exact: true })).toBeVisible();

	const folder = new URL(page.url()).pathname.split('/').at(-1)!;
	const id = await upload(page, folder, 'Existing.md', '# Stored title');
	await page.getByRole('row').getByText('Existing.md', { exact: true }).click();
	const viewer = page.getByRole('dialog', { name: 'Existing.md', exact: true });
	await expect(viewer.getByRole('heading', { name: 'Stored title' })).toBeVisible();
	await viewer.getByRole('button', { name: 'Edit', exact: true }).click();
	dialog = page.getByRole('dialog', { name: 'Edit Existing.md', exact: true });
	await dialog.getByRole('textbox', { name: 'Text' }).fill('# Updated title');
	await dialog.getByRole('button', { name: 'Save', exact: true }).click();
	await expect(page.getByRole('heading', { name: 'Updated title' })).toBeVisible();
	expect(await (await page.request.get(`/api/v1/nodes/${id}/content`)).text()).toBe('# Updated title');

	await viewer.getByRole('button', { name: 'Edit', exact: true }).click();
	await dialog.getByRole('textbox', { name: 'Text' }).fill('# An older editor');
	await upload(page, folder, 'Existing.md', '# A newer version', true);
	await dialog.getByRole('button', { name: 'Save', exact: true }).click();
	await expect(dialog.getByRole('button', { name: 'Save', exact: true })).toBeEnabled();
	await expect(dialog.getByRole('textbox', { name: 'Text' })).toHaveValue('# An older editor');
	expect(await (await page.request.get(`/api/v1/nodes/${id}/content`)).text()).toBe('# A newer version');
});

test('warns on tab close and restores the draft in a new tab', async ({ page, context }) => {
	const folder = page.url();
	const editor = await openEditor(page);
	await editor.getByRole('textbox', { name: 'Text' }).pressSequentially('draft after tab close');

	const asked = page.waitForEvent('dialog');
	const closed = page.waitForEvent('close');
	await page.close({ runBeforeUnload: true });
	const warning = await asked;
	expect(warning.type()).toBe('beforeunload');
	await warning.accept();
	await closed;

	const reopened = await context.newPage();
	await reopened.goto(folder);
	const restored = await openEditor(reopened);
	await reopened.getByRole('button', { name: 'Restore draft', exact: true }).click();
	await expect(restored.getByRole('textbox', { name: 'Text' })).toHaveValue('draft after tab close');
});

test('shows an error when the browser refuses to store a draft', async ({ page }) => {
	await page.evaluate(() => {
		const write = Storage.prototype.setItem;
		Storage.prototype.setItem = function (key, value) {
			if (key.startsWith('kept-note-draft:')) throw new DOMException('Full', 'QuotaExceededError');
			write.call(this, key, value);
		};
	});
	const editor = await openEditor(page);
	await editor.getByRole('textbox', { name: 'Text' }).fill('still in the editor');
	await expect(editor.getByRole('status')).toHaveText('Could not keep the draft on this device.');
	await expect(editor.getByRole('textbox', { name: 'Text' })).toHaveValue('still in the editor');
});

test('sign-out asks before it clears this account’s drafts', async ({ page }) => {
	await signIn(page); // Sign out a separate session from the one reused by the other tests.
	const me = await (await page.request.get('/api/v1/me')).json();
	const folder = page.url();
	const editor = await openEditor(page);
	await editor.getByRole('textbox', { name: 'Text' }).fill('private unfinished note');
	page.once('dialog', (warning) => warning.accept());
	await page.reload();
	const draftKeys = () => page.evaluate(() => Object.keys(localStorage).filter((key) => key.startsWith('kept-note-draft:')));
	const signOut = async () => {
		await page.getByRole('button', { name: /^Account:/ }).click();
		await page.getByRole('menuitem', { name: 'Sign out alice' }).click();
	};
	const confirmation = page.getByRole('dialog', { name: 'You have unsaved text. Sign out and delete it?' });
	await signOut();
	await confirmation.getByRole('button', { name: 'Cancel' }).click();
	await expect(page).toHaveURL(folder);
	expect((await draftKeys()).some((key) => key.includes(me.user.id))).toBe(true);
	await signOut();
	await confirmation.getByRole('button', { name: 'Sign out', exact: true }).click();
	await expect(page).toHaveURL(/\/login$/);
	// Only this account's drafts were asked about; another account's go when someone else signs in (next test).
	expect((await draftKeys()).some((key) => key.includes(me.user.id))).toBe(false);
});

test('a session that runs out keeps the drafts, and another account signing in removes the others', async ({ page }) => {
	test.setTimeout(120_000);
	await signIn(page); // a session of its own, ended below
	const me = await (await page.request.get('/api/v1/me')).json();
	const editor = await openEditor(page);
	await editor.getByRole('textbox', { name: 'Text' }).fill('note kept through a lapsed session');
	page.once('dialog', (warning) => warning.accept());
	await page.reload();
	const draftKeys = () => page.evaluate(() => Object.keys(localStorage).filter((key) => key.startsWith('kept-note-draft:')));
	const mine = (keys: string[]) => keys.some((key) => key.includes(me.user.id));
	expect(mine(await draftKeys())).toBe(true);

	// The session ends behind the page's back; its next request answers 401 and the page goes to sign-in.
	expect((await page.request.post('/api/v1/auth/logout')).ok()).toBe(true);
	// The page's own requests (events, lists) may meet the 401 first; if none has yet, a click makes one.
	const crumb = page.getByRole('navigation', { name: 'Breadcrumb' }).getByText('My files', { exact: true });
	await crumb.click({ timeout: 3000 }).catch(() => {});
	await expect(page).toHaveURL(/\/login/);
	expect(mine(await draftKeys())).toBe(true); // nobody was asked, so nothing was deleted

	// Signing in again keeps this account's drafts and removes any other account's.
	const otherKey = 'kept-note-draft:' + JSON.stringify(['other-account', 'other-file', 'file']);
	await page.evaluate((key) => localStorage.setItem(key, 'another account’s draft'), otherKey);
	await page.locator('input[autocomplete="username"]').fill(account.username);
	// All the tests come from one address, so the limit on sign-ins may be reached here; it lets one in again within a minute.
	await expect(async () => {
		await page.locator('input[autocomplete="current-password"]').fill(account.password, { timeout: 1000 }); // empty again after a refusal
		await page.locator('button[type="submit"]').click({ timeout: 1000 });
		await expect(page).not.toHaveURL(/\/login/, { timeout: 5000 });
	}).toPass({ timeout: 70_000, intervals: [5000] });
	const after = await draftKeys();
	expect(mine(after)).toBe(true);
	expect(after).not.toContain(otherKey);
});

test('shows Edit only to a shared-folder member who can replace the file', async ({ page, browser }) => {
	const member = { username: 'note-reader', email: 'note-reader@example.com', password: account.password };
	expect((await page.request.post('/api/v1/admin/users', { data: member })).ok()).toBeTruthy();
	const path = new URL(page.url()).pathname;
	const folder = path.split('/').at(-1)!;
	await upload(page, folder, 'Shared.md', '# Shared heading');
	const setRights = async (change: boolean) => {
		expect((await page.request.post(`/api/v1/nodes/${folder}/members`, {
			data: { username: member.username, can_add: change, can_change: change, can_delete: false }
		})).ok()).toBeTruthy();
	};
	await setRights(false);
	const reader = await browser.newPage({ storageState: await page.context().storageState() });
	await signedIn(reader.request, member);
	const openShared = async () => {
		await reader.goto(path);
		await reader.getByRole('row').getByText('Shared.md', { exact: true }).click();
		const viewer = reader.getByRole('dialog', { name: 'Shared.md', exact: true });
		await expect(viewer.getByRole('heading', { name: 'Shared heading' })).toBeVisible();
		return viewer.getByRole('button', { name: 'Edit', exact: true });
	};
	await expect(await openShared()).toHaveCount(0);
	await setRights(true);
	await expect(await openShared()).toBeVisible();
	await reader.close();
});

test('uses plain text for a large Markdown note and updates counts after typing', async ({ page }) => {
	const folder = new URL(page.url()).pathname.split('/').at(-1)!;
	await upload(page, folder, 'Large.md', '# Large note\n' + '- item\n'.repeat(30_000));
	await page.getByRole('row').getByText('Large.md', { exact: true }).click();
	const viewer = page.getByRole('dialog', { name: 'Large.md', exact: true });
	await expect(viewer.getByText('# Large note', { exact: false })).toBeVisible();
	await expect(viewer.getByRole('heading', { name: 'Large note' })).toHaveCount(0);

	await viewer.getByRole('button', { name: 'Edit', exact: true }).click();
	const dialog = page.getByRole('dialog', { name: 'Edit Large.md', exact: true });
	await expect(dialog.getByText(/60003 words/)).toBeVisible();
	const input = dialog.getByRole('textbox', { name: 'Text' });
	await input.evaluate((field: HTMLTextAreaElement) => field.setSelectionRange(0, 0));
	await input.pressSequentially('extra ');
	await expect(dialog.getByText(/60004 words/)).toBeVisible();
	await dialog.getByRole('button', { name: 'Preview', exact: true }).click();
	await expect(dialog.getByText('extra # Large note', { exact: false })).toBeVisible();
	await expect(dialog.locator('li')).toHaveCount(0);
});

test('undoes an entire committed IME composition in one step', async ({ page, context }) => {
	const dialog = await openEditor(page);
	const input = dialog.getByRole('textbox', { name: 'Text' });
	await input.fill('before ');
	await input.press('End');
	const cdp = await context.newCDPSession(page);
	await cdp.send('Input.imeSetComposition', { text: 'n', selectionStart: 1, selectionEnd: 1 });
	await cdp.send('Input.imeSetComposition', { text: 'ni', selectionStart: 2, selectionEnd: 2 });
	await cdp.send('Input.insertText', { text: '你' });
	await expect(input).toHaveValue('before 你');
	await dialog.getByRole('button', { name: 'Undo', exact: true }).click();
	await expect(input).toHaveValue('before ');
	await dialog.getByRole('button', { name: 'Redo', exact: true }).click();
	await expect(input).toHaveValue('before 你');
});

test('keeps BOM, CRLF, mixed and CR text when saving an existing file', async ({ page }) => {
	const folder = new URL(page.url()).pathname.split('/').at(-1)!;
	for (const [name, raw] of [
		['BOM.txt', '\uFEFF\uFEFFfirst\nsecond\n'],
		['CRLF.txt', 'first\r\nsecond\r\n'],
		['Mixed.txt', 'first\r\nsecond\nthird\r'],
		['CR.txt', 'first\rsecond\r']
	]) {
		const id = await upload(page, folder, name, raw);
		await page.getByRole('row').getByText(name, { exact: true }).click();
		const viewer = page.getByRole('dialog', { name, exact: true });
		await viewer.getByRole('button', { name: 'Edit', exact: true }).click();
		const editor = page.getByRole('dialog', { name: `Edit ${name}` });
		const input = editor.getByRole('textbox', { name: 'Text' });
		await expect(input).toHaveValue(raw.replace(/^\uFEFF/, '').replace(/\r\n?/g, '\n'));
		await input.fill((await input.inputValue()).replace('second', 'changed'));
		await editor.getByRole('button', { name: 'Save', exact: true }).click();
		await expect(editor).toHaveCount(0);
		const content = await page.request.get(`/api/v1/nodes/${id}/content`);
		expect(await content.body()).toEqual(Buffer.from(raw.replace('second', 'changed')));
		await page.keyboard.press('Escape');
		await expect(viewer).toHaveCount(0);
	}
});

test('recovers a legacy tab draft when migration fails and clears it after save', async ({ page }) => {
	const me = await (await page.request.get('/api/v1/me')).json();
	const folder = new URL(page.url()).pathname.split('/').at(-1)!;
	const key = 'kept-note-draft:' + JSON.stringify([me.user.id, folder, 'new']);
	await page.evaluate((draftKey) => {
		sessionStorage.setItem(draftKey, JSON.stringify({ name: 'New document.md', text: 'old draft' }));
		const setItem = Storage.prototype.setItem;
		Storage.prototype.setItem = function (key, value) {
			if (this === localStorage && key === draftKey && !sessionStorage.getItem('allow-draft-write')) {
				throw new DOMException('Full', 'QuotaExceededError');
			}
			setItem.call(this, key, value);
		};
	}, key);
	const editor = await openEditor(page);
	await page.getByRole('button', { name: 'Restore draft', exact: true }).click();
	await expect(editor.getByRole('textbox', { name: 'Text' })).toHaveValue('old draft');
	await expect(editor.getByRole('status')).toHaveText('Could not keep the draft on this device.');
	await page.evaluate(() => sessionStorage.setItem('allow-draft-write', 'yes'));
	await editor.getByRole('textbox', { name: 'Text' }).fill('edited draft');
	await editor.getByRole('button', { name: 'Save', exact: true }).click();
	await expect(editor).toHaveCount(0);
	expect(await page.evaluate((key) => [localStorage.getItem(key), sessionStorage.getItem(key)], key)).toEqual([null, null]);
});

// The owner, 2026-12-23: a note looks as it does in Obsidian, the files it names included (ADR 0078).
test('a note shows its callouts, tables, code and the files it names', async ({ page }) => {
	const signed = await openEditor(page);
	await signed.getByRole('button', { name: 'Close', exact: true }).click();
	const root = (await (await page.request.get('/api/v1/me')).json()).root_id as string;
	const b64 = (s: string) => Buffer.from(s).toString('base64');
	const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64');
	const put = async (name: string, data: Buffer) => {
		const made = await page.request.post('/api/v1/uploads', { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Length': String(data.length), 'Upload-Metadata': `filename ${b64(name)},parent_id ${b64(root)}` } });
		return (await page.request.patch(made.headers()['location'], { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Offset': '0', 'Content-Type': 'application/offset+octet-stream' }, data })).headers()['kept-node-id'];
	};
	await put('harbour map.png', png);
	await put('Packing.md', Buffer.from('# Packing\n'));
	const elsewhere: string[] = [];
	await page.context().route('https://example.test/**', (route) => (elsewhere.push(route.request().url()), route.abort()));
	await put('Trip.md', Buffer.from(['---', 'place: Datça', 'tags: [sea, sun]', '---', '# Trip', 'Read ==this== first #travel, then [[Packing|the list]] and [[Nowhere]].', '',
		'> [!warning] Mind the step', '> The pier is **wet**.', '', '> [!tip]- More', '> hidden words', '', '| Day | Cost |', '|---|--:|', '| One | 12 |', '',
		'```js', 'const a = 1; // one', '```', '', '- [x] tickets', '- [ ] shoes', '  - [ ] laces', '', '![[harbour map.png|200]]', '', '![far](https://example.test/x.png)'].join('\n')));
	await page.goto('/');
	await page.getByRole('row').getByText('Trip.md', { exact: true }).dblclick();
	const note = page.locator('.note-preview');
	await expect(note.locator('dl')).toContainText('Datça');
	await expect(note.locator('mark')).toHaveText('this');
	await expect(note.getByRole('note')).toContainText('The pier is wet.');
	await expect(note.getByText('hidden words')).toBeHidden();
	await note.getByText('More', { exact: true }).click();
	await expect(note.getByText('hidden words')).toBeVisible();
	await expect(note.getByRole('cell', { name: '12' })).toHaveCSS('text-align', 'end');
	await expect(note.locator('pre .comment')).toHaveText('// one');
	const boxes = note.getByRole('checkbox');
	const [outer, inner] = [await boxes.nth(1).boundingBox(), await boxes.nth(2).boundingBox()];
	expect(inner!.x - outer!.x, 'one under another stands further in').toBeGreaterThan(12);
	const map = note.getByRole('img', { name: 'harbour map.png' });
	await expect(map).toHaveCSS('width', '200px');
	await expect.poll(() => map.evaluate((i: HTMLImageElement) => i.naturalWidth)).toBeGreaterThan(0);
	expect(elsewhere, 'nothing is fetched from elsewhere').toEqual([]);
	if (process.env.SHOT) await page.screenshot({ path: process.env.SHOT });
	await note.getByRole('button', { name: 'Nowhere' }).click();
	await expect(page.getByText('“Nowhere” was not found in your files.')).toBeVisible();
	await note.getByRole('button', { name: 'the list' }).click();
	await expect(page.locator('.note-preview h1')).toHaveText('Packing');
});

// A note can come from anyone, through an upload link too: opening it must not keep the server or this tab busy for minutes.
test('a note that names thousands of pictures asks for a few hundred, a few at a time', async ({ page }) => {
	const signed = await openEditor(page);
	await signed.getByRole('button', { name: 'Close', exact: true }).click();
	const root = (await (await page.request.get('/api/v1/me')).json()).root_id as string;
	const b64 = (s: string) => Buffer.from(s).toString('base64');
	const data = Buffer.from(Array.from({ length: 3000 }, (_, i) => `![[p${i}.png]]`).join(' '));
	const made = await page.request.post('/api/v1/uploads', { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Length': String(data.length), 'Upload-Metadata': `filename ${b64('Many.md')},parent_id ${b64(root)}` } });
	await page.request.patch(made.headers()['location'], { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Offset': '0', 'Content-Type': 'application/offset+octet-stream' }, data });
	let asked = 0, running = 0, most = 0;
	await page.route(/\/api\/v1\/search\?.*q=p\d+/, async (route) => {
		asked++;
		most = Math.max(most, ++running);
		await new Promise((r) => setTimeout(r, 5));
		running--;
		await route.fulfill({ json: { items: [], inside: [] } });
	});
	await page.goto('/');
	await page.getByRole('row').getByText('Many.md', { exact: true }).dblclick();
	await expect(page.locator('.note-preview')).toContainText('p2999.png');
	await expect.poll(() => asked, { timeout: 30_000 }).toBe(200); // four at a time: a busy computer needs longer
	await page.waitForTimeout(500);
	expect(asked).toBe(200);
	expect(most).toBeLessThanOrEqual(4);
});
