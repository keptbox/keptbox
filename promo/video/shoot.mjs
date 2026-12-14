// The promo's web screens, from a server with the promo library (promo/dataset) as the user deniz:
//   node promo/video/shoot.mjs http://127.0.0.1:18081 promo/video/public/shots [name,name]
// rewind wants RW_TIME (a moment before the Backups folder went to the trash) and RW_ROOT (deniz's root folder).
// The web app's Playwright, so nothing else is installed for it.
import { chromium } from '../../web/node_modules/@playwright/test/index.mjs';
const [base, out, only] = process.argv.slice(2);
const b = await chromium.launch();
const ctx = await b.newContext({ viewport: { width: 1600, height: 992 }, deviceScaleFactor: 1.5, locale: 'en-US', colorScheme: 'light' });
const p = await ctx.newPage();
await p.request.post(base + '/api/v1/auth/login', { data: { login: 'deniz', password: 'correct horse battery' } });
const settle = (ms = 3500) => p.waitForTimeout(ms);
const shots = {
	async photos() {
		await p.setViewportSize({ width: 1600, height: 2300 });
		await p.goto(base + '/type/media');
		await settle(6000);
		await p.screenshot({ path: `${out}/photos.png` });
		await p.setViewportSize({ width: 1600, height: 992 });
	},
	async onthisday() {
		await p.goto(base + '/type/media');
		await settle(5000);
		await p.screenshot({ path: `${out}/onthisday.png` });
	},
	async map() {
		await p.goto(base + '/map');
		await settle(1500);
		await p.getByRole('button', { name: 'Show the map' }).click().catch(() => {});
		await settle(9000);
		await p.screenshot({ path: `${out}/map.png` });
	},
	async files() {
		await p.goto(base + '/');
		await settle();
		await p.getByText('Documents', { exact: true }).first().dblclick().catch(() => {});
		await settle();
		await p.getByText('Home', { exact: true }).first().dblclick().catch(() => {});
		await settle();
		await p.screenshot({ path: `${out}/files.png` });
	},
	async pdf() {
		await p.getByText('Lease agreement - Moda flat.pdf', { exact: true }).first().dblclick();
		await settle(5000);
		await p.screenshot({ path: `${out}/pdf.png` });
		await p.keyboard.press('Escape');
	},
	async music() {
		await p.goto(base + '/');
		await settle();
		for (const name of ['Music', 'Kerem Sayın', 'Istanbul Mornings']) {
			await p.getByText(name, { exact: true }).first().dblclick();
			await settle(2500);
		}
		await p.getByText('03 Bosphorus Blue.mp3', { exact: true }).first().dblclick();
		await settle(6000);
		await p.screenshot({ path: `${out}/music.png` });
		await p.keyboard.press('Escape');
	},
	async search() {
		await p.goto(base + '/');
		await settle(2000);
		await p.getByPlaceholder('Search in KeptBox').fill('Moda');
		await p.keyboard.press('Enter');
		await settle(4000);
		await p.screenshot({ path: `${out}/search.png` });
	},
	async share() {
		await p.goto(base + '/');
		await settle();
		await p.getByText('Pictures', { exact: true }).first().dblclick();
		await settle();
		await p.getByText('2024 Norway', { exact: true }).first().click({ button: 'right' });
		await settle(800);
		await p.getByRole('menuitem', { name: /Share/ }).first().click();
		await settle(2500);
		await p.screenshot({ path: `${out}/share.png` });
	},
	async vault() {
		await p.goto(base + '/vault');
		await settle(2500);
		if (await p.getByRole('button', { name: 'Create the vault' }).count()) {
			await p.getByLabel('Vault password', { exact: true }).fill('a long vault password for the promo');
			await p.getByLabel('Repeat the vault password').fill('a long vault password for the promo');
			await p.getByRole('checkbox', { name: /I understand/ }).check();
			await p.getByRole('button', { name: 'Create the vault' }).click();
			await p.getByRole('checkbox', { name: 'I have saved it' }).check({ timeout: 60000 });
			await p.getByRole('button', { name: 'Continue' }).click();
			const files = ['Passport - Deniz.pdf', 'Passport - Can.pdf', 'House deed.pdf', 'Will - 2025.pdf', 'Bank cards.txt', 'Ela birth certificate.pdf', 'Recovery codes.txt'];
			for (const name of files) {
				await p.getByLabel('Add to the vault').setInputFiles([{ name, mimeType: 'application/octet-stream', buffer: Buffer.from('promo ' + name + ' '.repeat(40000)) }]);
				await p.getByText(name).first().waitFor({ timeout: 60000 });
			}
		}
		await settle();
		await p.screenshot({ path: `${out}/vault.png` });
	},
	async rewind() {
		await p.goto(base + '/rewind?time=' + process.env.RW_TIME + '&folder=' + process.env.RW_ROOT);
		await settle(5000);
		await p.screenshot({ path: `${out}/rewind.png` });
	},
	async family() {
		await p.goto(base + '/admin');
		await settle(4000);
		await p.screenshot({ path: `${out}/family.png` });
	}
};
for (const [name, f] of Object.entries(shots)) {
	if (only && !only.split(',').includes(name)) continue;
	try {
		await f();
		console.log('ok', name);
	} catch (e) {
		console.log('FAILED', name, String(e).split('\n')[0]);
		await p.screenshot({ path: `${out}/failed-${name}.png` });
	}
}
await b.close();
