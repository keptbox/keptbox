import { expect, test, type Page } from '@playwright/test';
import { readFileSync } from 'node:fs';
import { albumsOf, arranged, artistsOf, foldersOf, pick } from '../src/lib/songs.ts';
import type { Node } from '../src/lib/api.ts';

// Music by song, album, artist and folder (ADR 0077): the server reads what the files say, the page shows it, and the
// player goes on through what was on the page.
test.describe.configure({ mode: 'serial' });

const account = { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' };
let page: Page;

test('songs fall into albums, artists and folders as in the app', () => {
	const song = (id: string, folder: string, s: Node['song'], mtime = 0) => ({ id, name: `${id}.mp3`, kind: 'file', parent_id: folder, mtime, song: { folder, ...s } }) as Node;
	const list = [
		song('c', 'f1', { title: 'Harbour', artist: 'Deniz Kaya', album: 'Shore', track: 2 }),
		song('a', 'f1', { title: 'Işık', artist: 'Deniz Kaya', album: 'Shore', track: 1, cover: true }, 9),
		song('e', 'f3', { title: 'One', artist: 'Ada', album: 'Hits', album_artist: 'Many', track: 1 }),
		song('f', 'f4', { title: 'Two', artist: 'Ece', album: 'Hits', album_artist: 'Many', track: 2 }),
		song('g', 'f5', { title: 'Three', artist: 'Ada', album: 'hits', disc: 2, track: 1 }),
		song('h', 'f5', { title: 'Four', artist: 'Ece', album: 'hits', disc: 1, track: 7 }),
		song('d', 'f2', {})
	];
	const words = { various: 'Various', unknownArtist: 'Unknown', unknownAlbum: 'None', count: (n: number) => `${n}` };
	const said = (groups: ReturnType<typeof albumsOf>) => groups.map((g) => `${g.name} / ${g.line}: ${g.songs.map((n) => n.id).join(' ')}`).sort();
	expect(said(albumsOf(list, words))).toEqual(['Hits / Many: e f', 'Shore / Deniz Kaya: a c', 'f2 / : d', 'hits / Various: h g']);
	expect(albumsOf(list, words).find((g) => g.name === 'Shore')?.cover?.id).toBe('a');
	expect(said(artistsOf(list, words))).toEqual(['Ada / 1: g', 'Deniz Kaya / 2: a c', 'Ece / 1: h', 'Many / 2: e f', 'Unknown / 1: d']);
	expect(foldersOf(list, words)).toHaveLength(5);
	expect(arranged(artistsOf(list, words), 'title').at(-1)?.name).toBe('Unknown');
	expect(pick(list, 'isik', 'title').map((n) => n.id)).toEqual(['a']);
	expect(pick(list, 'HITS ada', 'title').map((n) => n.id)).toEqual(['e', 'g']);
	expect(pick(list, '', 'new')[0].id).toBe('a');
});

test('the page of music: songs, an album with its picture, search, the queue and sleep', async ({ browser }) => {
	test.setTimeout(150_000);
	page = await browser.newPage();
	await page.request.post('/api/v1/setup', { data: account });
	await page.request.post('/api/v1/auth/login', { data: { login: account.username, password: account.password } });
	const root = (await (await page.request.get('/api/v1/me')).json()).root_id;
	const folder = (await (await page.request.post(`/api/v1/nodes/${root}/children`, { data: { name: 'Kaset', kind: 'dir', exist_ok: true } })).json()).id;
	const b64 = (s: string) => Buffer.from(s).toString('base64');
	for (const [name, file] of [['01.mp3', 'v24.mp3'], ['02.flac', 'song.flac'], ['03.ogg', 'song.ogg']]) {
		const data = readFileSync(`../server/internal/tags/testdata/${file}`);
		const made = await page.request.post('/api/v1/uploads', { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Length': String(data.length), 'Upload-Metadata': `filename ${b64(name)},parent_id ${b64(folder)}` } });
		await page.request.patch(made.headers()['location'], { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Offset': '0', 'Content-Type': 'application/offset+octet-stream' }, data });
	}
	// The server reads them in a while.
	await expect
		.poll(async () => ((await (await page.request.get('/api/v1/files?type=audio&sort=name')).json()).items as Node[]).filter((n) => n.song?.title === 'Yaz Akşamı').length, { timeout: 120_000 })
		.toBeGreaterThan(0);
	await page.goto('/type/audio');
	const songs = page.getByRole('list', { name: 'Songs' });
	await expect(songs.getByText('Yaz Akşamı').first()).toBeVisible();
	await page.getByRole('searchbox', { name: 'Song, artist or album' }).fill('aksami deniz');
	await expect(songs.getByRole('listitem').first()).toContainText('Deniz Kaya · Kıyı');

	await page.getByRole('navigation', { name: 'Music' }).getByRole('link', { name: 'Albums' }).click();
	await page.getByRole('link', { name: /Kıyı/ }).first().click();
	await expect(page.getByRole('heading', { name: 'Kıyı' })).toBeVisible();
	await expect(page.locator('main img').first()).toHaveJSProperty('complete', true);
	await page.getByRole('main').getByRole('button', { name: 'Play', exact: true }).click();
	const bar = page.getByRole('region', { name: 'Music player' });
	await expect(bar).toContainText('Yaz Akşamı');
	await expect(bar).toContainText('Deniz Kaya');
	await expect(songs.locator('[aria-current]')).toHaveCount(1);

	await bar.getByRole('button', { name: 'Queue' }).click();
	const queue = bar.getByRole('list', { name: 'Queue' });
	const many = await queue.getByRole('listitem').count();
	if (many > 1) {
		await queue.getByRole('button', { name: /out of the queue/ }).first().click();
		await expect(queue.getByRole('listitem')).toHaveCount(many - 1);
	}
	await bar.getByRole('button', { name: 'Sleep timer' }).click();
	await page.getByRole('menuitem', { name: '30 minutes' }).click();
	await expect(bar.getByRole('button', { name: 'Sleep timer: 30 min' })).toBeVisible();
	await page.goBack();
	await expect(page.getByRole('link', { name: /Kıyı/ }).first()).toBeVisible();
	await page.getByRole('navigation', { name: 'Music' }).getByRole('link', { name: 'Songs' }).click();
	await bar.getByRole('button', { name: 'Close player' }).click();
	await expect(bar).toHaveCount(0);
	await page.close();
});
