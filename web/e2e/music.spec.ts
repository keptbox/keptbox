import { expect, test, type Page } from '@playwright/test';
import { signedIn } from './helpers.ts';
import { readFileSync } from 'node:fs';
import { albumOf, albumsOf, arranged, artistsOf, byArtist, foldersOf, pick, soundByName } from '../src/lib/songs.ts';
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
	// From the player (issue #4): the album of one song, and all by whoever sings it, in an album of many too.
	const of = (id: string) => list.find((n) => n.id === id)!;
	expect(albumOf(list, of('e'), words).songs.map((n) => n.id)).toEqual(['e', 'f']);
	expect(byArtist(list, of('e'), words)).toMatchObject({ name: 'Ada', songs: [of('e'), of('g')] });
	const guest = song('i', 'f1', { artist: 'Deniz Kaya & Ada', album: 'Shore', album_artist: 'Deniz Kaya' });
	expect(byArtist(list, guest, words).songs.map((n) => n.id).sort(), 'with a guest is still theirs; what Music leaves out comes along').toEqual(['a', 'c', 'i']);
	expect(albumOf([], guest, words).songs).toEqual([guest]);
	// Ann is not Anna, whose song lies in Ann's album.
	const anna = song('j', 'f6', { artist: 'Anna', album: 'Duets', album_artist: 'Ann' }), own = song('k', 'f7', { artist: 'Anna' });
	expect(byArtist([anna, own], anna, words)).toMatchObject({ name: 'Anna', songs: [anna, own] });
	for (const artist of ['Ann feat. Bo', 'Ann, Bo', 'Ann & Bo', 'Ann']) expect(byArtist([], song('l', 'f6', { artist, album_artist: 'Ann' }), words).name).toBe('Ann');
	expect([soundByName(of('a')), soundByName({ name: 'x.FLAC' } as Node), soundByName({ name: 'mp3' } as Node)]).toEqual([{ format: 'MP3' }, { format: 'FLAC' }, undefined]);
});

test('the page of music: songs, an album with its picture, search, the queue and sleep', async ({ browser }) => {
	test.setTimeout(150_000);
	page = await browser.newPage();
	await page.request.post('/api/v1/setup', { data: account });
	await signedIn(page.request, account);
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
	// How long it plays, before its menu.
	const length = songs.getByRole('listitem').first().getByText('0:00', { exact: true });
	await expect(length).toBeVisible();
	const menu = songs.getByRole('listitem').first().getByRole('button', { name: /^More actions for/ });
	expect((await length.boundingBox())!.x + (await length.boundingBox())!.width).toBeLessThanOrEqual((await menu.boundingBox())!.x);

	await page.getByRole('navigation', { name: 'Music' }).getByRole('link', { name: 'Albums' }).click();
	await page.getByRole('link', { name: /Kıyı/ }).first().click();
	await expect(page.getByRole('heading', { name: 'Kıyı' })).toBeVisible();
	await expect(page.locator('main img').first()).toHaveJSProperty('complete', true);
	await page.getByRole('main').getByRole('button', { name: 'Play', exact: true }).click();
	const bar = page.getByRole('region', { name: 'Music player' });
	await expect(bar).toContainText('Yaz Akşamı');
	await expect(bar).toContainText('Deniz Kaya');
	await expect(songs.locator('[aria-current]')).toHaveCount(1);

	// How it is written down, and the ways to its artist and its album (issue #4).
	await expect(bar.getByTestId('song-sound')).toHaveText(/^(MP3 · 32 kbps|FLAC · 16-bit \/ 44\.1 kHz|Vorbis · 80 kbps)$/);
	await bar.getByRole('link', { name: 'Deniz Kaya' }).click();
	await expect(page.getByRole('heading', { name: 'Deniz Kaya' })).toBeVisible();
	await expect(songs.getByText('Yaz Akşamı').first()).toBeVisible();
	await bar.getByRole('link', { name: 'Kıyı' }).click();
	await expect(page.getByRole('heading', { name: 'Kıyı' })).toBeVisible();
	await expect(songs.locator('[aria-current]')).toHaveCount(1);
	await page.goBack();
	await page.goBack();
	await expect(page.getByRole('heading', { name: 'Kıyı' })).toBeVisible();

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
});

// ADR 0094: an album of songs is made with New album, filled, put in order and played in that order.
test('albums of one\'s own: filled, arranged, renamed and deleted', async () => {
	const nav = page.getByRole('navigation', { name: 'Music' }), songs = page.getByRole('main').getByRole('list', { name: 'Songs' });
	await nav.getByRole('link', { name: 'Albums' }).click();
	await page.getByRole('button', { name: 'New album' }).click();
	await page.getByRole('dialog').getByRole('textbox').fill('Road trip');
	await page.getByRole('dialog').getByRole('button', { name: 'Create' }).click();
	await expect(page.getByRole('heading', { name: 'Road trip' })).toBeVisible();
	await expect(page.getByText('No songs in it yet.')).toBeVisible();
	await page.getByRole('button', { name: 'Add songs' }).click();
	const adding = page.getByRole('dialog', { name: 'Add songs' });
	const boxes = adding.getByRole('checkbox');
	const names: string[] = [];
	for (const i of [1, 0]) {
		names.push((await adding.getByRole('listitem').nth(i).locator('.font-medium').innerText()).trim());
		await boxes.nth(i).check();
	}
	await adding.getByRole('button', { name: 'Add 2 songs' }).click();
	const rows = songs.getByRole('listitem');
	await expect(rows).toHaveCount(2);
	await expect(rows.first()).toContainText(names[0]); // in the order they were chosen
	if (process.env.SHOT) await page.screenshot({ path: process.env.SHOT });

	// By the menu, and by drawing the handle.
	await rows.first().getByRole('button', { name: /^More actions for/ }).click();
	await page.getByRole('menuitem', { name: 'Move down' }).click();
	await expect(rows.first()).toContainText(names[1]);
	await rows.nth(1).hover();
	await rows.nth(1).getByTitle('Change the order').dragTo(rows.first());
	await expect(rows.first()).toContainText(names[0]);
	await page.reload();
	await expect(rows.first()).toContainText(names[0]);
	await page.getByRole('main').getByRole('button', { name: 'Play', exact: true }).click();
	const bar = page.getByRole('region', { name: 'Music player' });
	await expect(bar).toContainText(names[0]);
	// Through the album's own way, as it may be someone else's song.
	expect(await page.locator('audio').getAttribute('src')).toMatch(/\/albums\/[^/]+\/items\//);
	await bar.getByRole('button', { name: 'Close player' }).click();

	await rows.first().getByRole('button', { name: /^More actions for/ }).click();
	await page.getByRole('menuitem', { name: 'Remove from album' }).click();
	await expect(rows).toHaveCount(1);
	await page.getByRole('button', { name: 'Undo' }).first().click();
	await expect(rows).toHaveCount(2);

	await page.getByRole('button', { name: 'More actions', exact: true }).click();
	await page.getByRole('menuitem', { name: 'Rename album' }).click();
	await page.getByRole('dialog').getByRole('textbox').fill('Sea trip');
	await page.getByRole('dialog').getByRole('button', { name: 'Rename' }).click();
	await expect(page.getByRole('heading', { name: 'Sea trip' })).toBeVisible();
	await page.getByRole('main').getByRole('link', { name: 'Albums' }).last().click();
	const mine = page.locator('[data-own-album]');
	await expect(mine).toHaveCount(1);
	await expect(mine).toContainText('2 songs');
});

test('several songs chosen go into an album, and one more from My files', async () => {
	const songs = page.getByRole('main').getByRole('list', { name: 'Songs' });
	await page.getByRole('navigation', { name: 'Music' }).getByRole('link', { name: 'Songs' }).click();
	const rows = songs.getByRole('listitem');
	await rows.first().hover();
	await rows.first().getByRole('checkbox').click();
	await rows.nth(1).getByRole('button').first().click(); // once choosing, a click on the row chooses it
	const chosen = page.getByRole('toolbar', { name: 'Selection' });
	await expect(chosen).toContainText('2 selected');
	await chosen.getByRole('button', { name: 'Add to album' }).click();
	const into = page.getByRole('dialog', { name: 'Add to album' });
	await expect(into.getByRole('button', { name: /Sea trip/ })).toBeVisible();
	await into.getByRole('button', { name: 'New album' }).click();
	await page.getByRole('dialog').getByRole('textbox').last().fill('Two of them');
	await page.getByRole('dialog').getByRole('button', { name: 'Create' }).click();
	await expect(chosen).toHaveCount(0);
	await page.getByRole('navigation', { name: 'Music' }).getByRole('link', { name: 'Albums' }).click();
	await expect(page.locator('[data-own-album]')).toHaveCount(2);
	// Not among the albums of photos.
	expect((await (await page.request.get('/api/v1/albums')).json()).items).toHaveLength(0);

	// Deleted, with a way back; the songs stay.
	await page.getByRole('link', { name: /Two of them/ }).click();
	await page.getByRole('button', { name: 'More actions', exact: true }).click();
	await page.getByRole('menuitem', { name: 'Delete album' }).click();
	await expect(page.locator('[data-own-album]')).toHaveCount(1);
	await page.getByRole('button', { name: 'Undo' }).last().click();
	await expect(page.locator('[data-own-album]')).toHaveCount(2);
});

test('an album right where it stands: renamed and deleted with the right button, and one made of what the files name', async () => {
	const own = page.locator('[data-own-album]'), dialog = page.getByRole('dialog');
	await own.filter({ hasText: 'Two of them' }).click({ button: 'right' });
	await page.getByRole('menuitem', { name: 'Rename album' }).click();
	await dialog.getByRole('textbox').fill('Just two');
	await dialog.getByRole('button', { name: 'Rename' }).click();
	await expect(own.filter({ hasText: 'Just two' })).toContainText('2 songs');
	await own.filter({ hasText: 'Just two' }).click({ button: 'right' });
	await page.getByRole('menuitem', { name: 'Delete album' }).click();
	await expect(own).toHaveCount(1);
	await page.getByRole('button', { name: 'Undo' }).last().click();
	await expect(own).toHaveCount(2);

	const named = page.getByRole('main').locator('li:not([data-own-album]) a[href*="of="]').first();
	const name = (await named.locator('.font-medium').innerText()).trim();
	await named.click({ button: 'right' });
	await page.getByRole('menuitem', { name: 'Make it an album of your own' }).click();
	await expect(dialog.getByRole('textbox')).toHaveValue(name);
	await dialog.getByRole('textbox').fill('Mine now');
	await dialog.getByRole('button', { name: 'Create' }).click();
	await expect(page.getByRole('heading', { name: 'Mine now' })).toBeVisible();
	await expect(page.getByRole('main').getByRole('list', { name: 'Songs' }).getByRole('listitem').first()).toBeVisible();
});

// Issue #4: a song out of a folder that Music does not look through, by somebody with no songs of their own.
test('from the player to the artist and the album with no music of one’s own', async () => {
	// Whatever the other tests of this account left in Music: the song is chosen, not the first there is.
	const songs = page.getByRole('main').getByRole('list', { name: 'Songs' });
	await page.getByRole('navigation', { name: 'Music' }).getByRole('link', { name: 'Songs' }).click();
	await page.getByRole('searchbox', { name: 'Song, artist or album' }).fill('aksami deniz');
	await expect(songs.getByRole('listitem').first()).toContainText('Deniz Kaya · Kıyı');
	await songs.getByRole('listitem').first().getByRole('button').first().click();
	const bar = page.getByRole('region', { name: 'Music player' });
	await expect(bar.getByRole('link', { name: 'Deniz Kaya' })).toBeVisible();
	await page.route(/\/api\/v1\/files\?.*type=audio/, (r) => r.fulfill({ json: { items: [] } }));
	await page.getByRole('link', { name: 'Trash' }).first().click();
	await bar.getByRole('link', { name: 'Deniz Kaya' }).click();
	await expect(page.getByRole('heading', { name: 'Deniz Kaya' })).toBeVisible();
	await expect(songs.getByRole('listitem')).toHaveCount(1);
	await expect(page.getByText('No music yet')).toHaveCount(0);
	await bar.getByRole('link', { name: 'Kıyı' }).click();
	await expect(page.getByRole('heading', { name: 'Kıyı' })).toBeVisible();
	await expect(songs.getByRole('listitem')).toHaveCount(1);
	await page.close();
});
