import { readFileSync } from 'node:fs';
import { expect, test, type Page } from '@playwright/test';
import { filmPlace, noteFilmPlace } from '../src/lib/film-places.ts';

const account = { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' };

test('the place of a film is kept in the middle only, and of the last few hundred', () => {
	const kept = new Map<string, string>();
	Object.assign(globalThis, { localStorage: { getItem: (k: string) => kept.get(k) ?? null, setItem: (k: string, v: string) => void kept.set(k, v) } });
	noteFilmPlace('a', 1800.7, 3600);
	expect(filmPlace('a')).toBe(1800);
	for (const at of [5, 3570, 3600]) {
		noteFilmPlace('a', 1800, 3600);
		noteFilmPlace('a', at, 3600);
		expect(filmPlace('a'), `${at}`).toBeNull();
	}
	noteFilmPlace('short', 30, 60);
	expect(filmPlace('short')).toBeNull();
	for (let i = 0; i < 300; i++) noteFilmPlace(`f${i}`, 60, 3600);
	noteFilmPlace('f0', 70, 3600);
	noteFilmPlace('more', 60, 3600);
	expect([filmPlace('f0'), filmPlace('f1'), filmPlace('more')]).toEqual([70, null, 60]);
	kept.set('kept-film-places', '{"a": ');
	expect(filmPlace('a')).toBeNull();
	noteFilmPlace('a', 60, 3600);
	expect(filmPlace('a')).toBe(60);
	Object.assign(globalThis, { localStorage: { getItem: () => { throw new Error('no storage'); }, setItem: () => { throw new Error('full'); } } });
	noteFilmPlace('a', 90, 3600); // says nothing, breaks nothing
	expect(filmPlace('a')).toBeNull();
});

test.describe('in the browser', () => {
	test.describe.configure({ mode: 'serial' });
	let page: Page;
	test.beforeAll(async ({ browser }) => {
		page = await browser.newPage();
		await page.request.post('/api/v1/setup', { data: account }); // refused once set up
		expect((await page.request.post('/api/v1/auth/login', { data: { login: account.username, password: account.password } })).ok()).toBe(true);
		await page.goto('/');
		await page.locator('input[type=file]').first().setInputFiles({ name: 'three-minutes.webm', mimeType: 'video/webm', buffer: readFileSync('e2e/files/three-minutes.webm') });
		await expect(page.getByRole('row').getByText('three-minutes.webm')).toBeVisible();
	});
	test.afterAll(() => page.close());

	const film = () => page.locator('dialog video');
	const at = () => film().evaluate((v: HTMLVideoElement) => v.currentTime);
	const open = async () => {
		await page.getByRole('row').getByText('three-minutes.webm').dblclick();
		await expect.poll(() => film().evaluate((v: HTMLVideoElement) => v.readyState)).toBeGreaterThan(0);
	};
	const close = () => page.getByRole('button', { name: 'Close preview' }).click();

	test('a film goes on where it was left, and from the start with one click', async () => {
		await open();
		expect(await at()).toBe(0);
		const again = page.getByRole('button', { name: 'From the start' });
		await expect(again).toHaveCount(0);
		await film().evaluate((v: HTMLVideoElement) => void (v.currentTime = 100));
		await expect.poll(at).toBeGreaterThan(99);
		await close();
		await page.reload();
		await open();
		await expect.poll(at).toBeGreaterThan(99);
		await expect(again).toBeVisible();
		if (process.env.SHOT) await page.screenshot({ path: process.env.SHOT + '-film.png' });
		await again.click();
		await expect.poll(at).toBeLessThan(5);
		await expect(again).toHaveCount(0);
		await close();
		await open();
		expect(await at()).toBeLessThan(5);
		await close();
	});

	test('the speed holds from one film to the next, chosen in the bar or with < and >', async () => {
		const rate = () => film().evaluate((v: HTMLVideoElement) => v.playbackRate);
		await open();
		await page.getByRole('combobox', { name: 'Playback speed' }).selectOption('1.5');
		await expect.poll(rate).toBe(1.5);
		await close();
		await open();
		await expect.poll(rate).toBe(1.5);
		await film().focus();
		await page.keyboard.press('Shift+>');
		await expect.poll(rate).toBe(1.75);
		for (let i = 0; i < 9; i++) await page.keyboard.press('Shift+<');
		await expect.poll(rate).toBe(0.5);
		await expect(film()).toBeVisible(); // the keys closed nothing
		await close();
	});

	test('? shows the keys, over a film too, and not while one writes', async () => {
		const list = page.getByRole('dialog', { name: 'Keyboard shortcuts' });
		await page.locator('body').press('Shift+?');
		await expect(list).toBeVisible();
		if (process.env.SHOT) await page.screenshot({ path: process.env.SHOT + '-keys.png' });
		await page.keyboard.press('Escape');
		await expect(list).toHaveCount(0);

		await page.getByPlaceholder('Search in KeptBox').press('Shift+?');
		await expect(list).toHaveCount(0);
		await page.getByPlaceholder('Search in KeptBox').fill('');

		await open();
		await page.keyboard.press('Shift+?');
		await expect(list).toBeVisible();
		await page.keyboard.press('Escape');
		await expect(list).toHaveCount(0);
		await expect(film()).toBeVisible(); // only the list closed
		await close();

		await page.getByRole('button', { name: /^Account/ }).click();
		await page.getByRole('menuitem', { name: 'Keyboard shortcuts' }).click();
		await expect(list).toBeVisible();
		await list.getByRole('button', { name: 'Close' }).click();
		await expect(list).toHaveCount(0);
	});
});
