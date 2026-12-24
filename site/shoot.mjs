// The site's pictures of the web app, from a server with the promo library (promo/dataset), as the user deniz:
//   node site/shoot.mjs http://127.0.0.1:18081 /tmp/shots [name,name]
//   for f in /tmp/shots/*.png; do cwebp -quiet -q 82 "$f" -o "site/public/shots/$(basename "$f" .png).webp"; done
// Uses the web app's Playwright. A page that shows a home folder's path is refused.
import { mkdirSync } from 'node:fs';
import { chromium } from '../web/node_modules/@playwright/test/index.mjs';

const [base, out, only] = process.argv.slice(2);
mkdirSync(out, { recursive: true });
const b = await chromium.launch();

async function session(scheme) {
	const ctx = await b.newContext({ viewport: { width: 1280, height: 800 }, deviceScaleFactor: 1.5, locale: 'en-US', colorScheme: scheme });
	const p = await ctx.newPage();
	await p.request.post(base + '/api/v1/auth/login', { data: { login: 'deniz', password: 'correct horse battery' } });
	return p;
}

async function save(p, name) {
	if (/\/home\/|\.ts\.net|@gmail/.test(await p.locator('body').innerText())) throw new Error('something personal is on the page');
	await p.screenshot({ path: `${out}/${name}.png` });
}

const wait = (p, ms = 2500) => p.waitForTimeout(ms);
const open = async (p, path, ms) => { await p.goto(base + path); await wait(p, ms); };
const into = async (p, ...names) => { for (const n of names) { await p.locator('main').getByText(n, { exact: true }).locator('visible=true').first().dblclick(); await wait(p, 2000); } };
const menu = async (p, name, item) => {
	await p.locator('main').getByText(name, { exact: true }).first().click({ button: 'right' });
	await wait(p, 600);
	if (item) { await p.getByRole('menuitem', { name: item }).first().click(); await wait(p, 1800); }
};
const setting = async (p, tab, name) => {
	await open(p, '/settings', 1500);
	await p.getByRole('tab', { name: tab, exact: true }).click();
	await wait(p, 600);
	if (name) { await p.getByRole('button', { name }).first().click(); await wait(p, 1800); }
};

const shots = {
	'my-files': async (p) => open(p, '/', 3500),
	'my-files-grid': async (p) => { // looked at as a grid of large tiles; the next ones as a new browser shows them
		await p.evaluate(() => { localStorage.setItem('kept-view', 'grid'); localStorage.setItem('kept-grid-columns', '5'); });
		await open(p, '/', 4500);
		await p.evaluate(() => { localStorage.removeItem('kept-view'); localStorage.removeItem('kept-grid-columns'); });
	},
	document: async (p) => { await open(p, '/'); await p.locator('main').getByText('Garden project.docx', { exact: true }).first().dblclick(); await wait(p, 5000); },
	photos: async (p) => { // smaller tiles than a new browser's: more of the library in one picture
		await p.evaluate(() => localStorage.setItem('kept-photo-size', '0'));
		await open(p, '/type/media', 6000);
	},
	files: async (p) => { await open(p, '/'); await into(p, 'Documents', 'Home'); },
	'file-menu': async (p) => { await open(p, '/'); await into(p, 'Pictures'); await menu(p, '2024 Norway'); },
	map: async (p) => { await open(p, '/map', 1500); await p.getByRole('button', { name: 'Show the map' }).click({ timeout: 3000 }).catch(() => {}); await wait(p, 9000); },
	search: async (p) => { await open(p, '/'); await p.getByPlaceholder('Search in KeptBox').fill('Moda'); await p.keyboard.press('Enter'); await wait(p, 3500); },
	share: async (p) => { await open(p, '/'); await into(p, 'Pictures'); await menu(p, '2024 Norway', /Share link/); },
	rewind: async (p) => open(p, '/rewind?time=' + process.env.RW_TIME, 4000), // RW_TIME: a moment to go back to, in milliseconds
	vault: async (p) => { await open(p, '/vault'); await p.getByLabel('Vault password', { exact: true }).fill('a long vault password for the promo'); await p.getByRole('button', { name: 'Open the vault' }).click(); await wait(p, 6000); },
	'bring-in': async (p) => setting(p, 'Files', /^Bring in files/),
	administration: async (p) => open(p, '/admin', 3500)
};
for (const scheme of ['light', 'dark']) {
	const p = await session(scheme);
	for (const [name, f] of Object.entries(shots)) {
		if (only && !only.split(',').includes(name)) continue;
		const as = scheme === 'dark' ? name + '-dark' : name;
		try {
			await f(p);
			await save(p, as);
			console.log('ok', as);
		} catch (e) {
			console.log('FAILED', as, String(e).split('\n')[0]);
			process.exitCode = 1;
		}
		await p.keyboard.press('Escape');
	}
}
await b.close();
