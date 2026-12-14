import { expect, test } from '@playwright/test';
import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join } from 'node:path';

// Every text in the web app is in the list translators work from, every catalogue goes
// with that list (needs no browser), and
// the main flow works in another language.

function files(dir: string): string[] {
	return readdirSync(dir).flatMap((name) => {
		const p = join(dir, name);
		if (statSync(p).isDirectory()) return p.includes('i18n') && !p.endsWith('i18n') ? [] : files(p);
		return /\.(svelte|ts)$/.test(p) && !p.includes('/design/') ? [p] : [];
	});
}

const quoted = `'((?:[^'\\\\]|\\\\.)+)'`;
const unescape = (s: string) => s.replace(/\\(.)/g, '$1');

function keys(): string[] {
	const found = new Set<string>();
	for (const path of files('src')) {
		const text = readFileSync(path, 'utf8');
		for (const m of text.matchAll(new RegExp(`\\b(?:t|message)\\(${quoted}`, 'g'))) found.add(unescape(m[1]));
		// Defined in lists, and passed through t() where they are shown.
		if (/lib[/](nav|theme\.svelte)\.ts$/.test(path)) {
			for (const m of text.matchAll(new RegExp(`\\b(?:label|title|body): ${quoted}`, 'g'))) found.add(unescape(m[1]));
		}
	}
	return [...found].sort();
}

const catalogues = readdirSync('src/lib/i18n').filter((f) => /^[a-z]{2}\.json$/.test(f));
const read = (file: string): Record<string, string> => JSON.parse(readFileSync(join('src/lib/i18n', file), 'utf8'));
const variables = (s: string) => [...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort();

test('en.json has every text of the web app and no other (else run tools/i18n/texts.py)', () => {
	const wanted = keys();
	expect(wanted.length).toBeGreaterThan(300);
	expect(Object.keys(read('en.json')).sort()).toEqual(wanted);
	expect(Object.entries(read('en.json')).filter(([k, v]) => k !== v)).toEqual([]);
});

// A text a language does not have yet is shown in English, so it may be missing; a wrong one may not be there.
for (const file of catalogues) {
	test(`${file} has only texts there are, with the same variables`, () => {
		const english = read('en.json');
		const messages = Object.entries(read(file));
		expect(messages.length).toBeGreaterThan(300);
		expect(messages.filter(([k]) => !(k in english))).toEqual([]);
		expect(messages.filter(([, v]) => !v.trim())).toEqual([]);
		expect(messages.filter(([k, v]) => variables(k).join() !== variables(v).join())).toEqual([]);
	});
}

test.describe('in Turkish', () => {
	test.use({ locale: 'tr-TR' });
	const account = { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' };

	test('the main flow, from the browser language to choosing another', async ({ page }) => {
		await page.request.post('/api/v1/setup', { data: account }); // refused once set up
		await page.goto('/login');
		await expect(page.locator('html')).toHaveAttribute('lang', 'tr');
		await page.getByLabel('Kullanıcı adı veya e-posta').fill(account.username);
		await page.getByLabel('Parola', { exact: true }).fill('not the password');
		await page.getByRole('button', { name: 'Giriş yap', exact: true }).click();
		await expect(page.getByText('Kullanıcı adı veya parola yanlış')).toBeVisible(); // the server's message, translated
		await page.getByLabel('Parola', { exact: true }).fill(account.password);
		await page.getByRole('button', { name: 'Giriş yap', exact: true }).click();

		await expect(page.getByRole('link', { name: 'Dosyalarım' })).toBeVisible();
		await page.getByRole('button', { name: 'Yeni', exact: true }).click();
		await page.getByRole('dialog', { name: 'Ekle' }).getByRole('button', { name: 'Yeni klasör' }).click(); // the Add sheet (K1308)
		await page.getByRole('textbox').last().fill('Türkçe klasör');
		await page.keyboard.press('Enter');
		const folder = page.getByRole('row').filter({ hasText: 'Türkçe klasör' });
		await folder.getByRole('button', { name: 'Türkçe klasör için diğer işlemler' }).click();
		await page.getByRole('menuitem', { name: 'Çöp kutusuna taşı' }).click();
		await expect(page.getByText('“Türkçe klasör” çöp kutusuna taşındı')).toBeVisible();

		await page.getByRole('button', { name: /^Hesap:/ }).click();
		await page.getByRole('menuitem', { name: 'Ayarlar' }).click();
		await page.getByRole('tab', { name: 'Görünüm' }).click(); // in its tab (K1135)
		await page.getByRole('combobox', { name: 'Dil' }).selectOption({ label: 'English' });
		await expect(page.getByRole('link', { name: 'My files' })).toBeVisible();
		await expect(page.locator('html')).toHaveAttribute('lang', 'en');
		await page.reload();
		await expect(page.getByRole('link', { name: 'My files' })).toBeVisible();
	});
});

test.describe('dropping files, in Turkish', () => {
	test.use({ locale: 'tr-TR' });
	const account = { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' };

	// The page asked the browser for its type of drag in the page's own language, "Dosyalar", and so
	// never took a drop in Turkish.
	test('works, and many files go as one line that says how many', async ({ page }) => {
		await page.request.post('/api/v1/setup', { data: account });
		await page.goto('/login');
		await page.getByLabel('Kullanıcı adı veya e-posta').fill(account.username);
		await page.getByLabel('Parola', { exact: true }).fill(account.password);
		await page.getByRole('button', { name: 'Giriş yap', exact: true }).click();
		await expect(page.getByRole('link', { name: 'Dosyalarım' })).toBeVisible();
		const name = `drop-${Date.now()}`;
		const drop = await page.evaluateHandle((name) => {
			const dt = new DataTransfer();
			for (let i = 0; i < 30; i++) dt.items.add(new File([`file ${i}`], `${name}-${i}.txt`, { type: 'text/plain' }));
			return dt;
		}, name);
		const area = page.locator('main section').first();
		// Taken as files the moment they come over the page: the mark says so, and without that (the page
		// not calling them files) a real browser never lets them be dropped.
		await area.dispatchEvent('dragenter', { dataTransfer: drop });
		await expect(page.getByText('klasörüne yüklemek için bırakın')).toBeVisible();
		for (const type of ['dragover', 'drop']) await area.dispatchEvent(type, { dataTransfer: drop });
		const tray = page.getByRole('region', { name: 'Yüklemeler' });
		await expect(tray).toContainText('30/30', { timeout: 30_000 });
		await expect(tray.getByRole('listitem')).toHaveCount(1);
		await expect(page.getByRole('row').filter({ hasText: `${name}-29.txt` })).toBeVisible();
	});

	// Two thousand at once held the page for a minute and then showed a row for each.
	test('two thousand at once: one line at once, the page answers, and Cancel stops them', async ({ page }) => {
		await page.request.post('/api/v1/setup', { data: account });
		await page.goto('/login');
		await page.getByLabel('Kullanıcı adı veya e-posta').fill(account.username);
		await page.getByLabel('Parola', { exact: true }).fill(account.password);
		await page.getByRole('button', { name: 'Giriş yap', exact: true }).click();
		await expect(page.getByRole('link', { name: 'Dosyalarım' })).toBeVisible();
		const drop = await page.evaluateHandle(() => {
			const dt = new DataTransfer();
			for (let i = 0; i < 2000; i++) dt.items.add(new File([`file ${i}`], `many-${i}.txt`, { type: 'text/plain' }));
			return dt;
		});
		const area = page.locator('main section').first();
		const started = Date.now();
		for (const type of ['dragenter', 'dragover', 'drop']) await area.dispatchEvent(type, { dataTransfer: drop });
		const tray = page.getByRole('region', { name: 'Yüklemeler' });
		await expect(tray.getByRole('listitem')).toHaveCount(1, { timeout: 3000 });
		await expect(tray).toContainText('/2000');
		expect(Date.now() - started).toBeLessThan(3000);
		// The page answers while they go: a click on the menu opens it.
		await page.getByRole('button', { name: 'Yeni', exact: true }).click();
		await expect(page.getByRole('dialog', { name: 'Ekle' }).getByRole('button', { name: 'Yeni klasör' })).toBeVisible({ timeout: 2000 });
		await page.keyboard.press('Escape');
		await tray.getByRole('button', { name: 'İptal', exact: true }).click();
		await expect(tray).not.toContainText('2000/2000');
		const done = Number((await tray.textContent())?.match(/(\d+)\/2000/)?.[1] ?? 0);
		expect(done).toBeLessThan(2000);
	});
});

test.describe('in Arabic', () => {
	test.use({ locale: 'ar' });

	test('the page runs right to left', async ({ page }) => {
		await page.goto('/login');
		await expect(page.locator('html')).toHaveAttribute('dir', 'rtl');
		await expect(page.locator('html')).toHaveAttribute('lang', 'ar');
		await expect(page.getByRole('button', { name: 'تسجيل الدخول', exact: true })).toBeVisible();
	});
});
