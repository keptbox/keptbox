import { mkdirSync, writeFileSync } from 'node:fs';
import { signedIn } from './helpers.ts';
import { resolve } from 'node:path';
import { expect, test, type Page } from '@playwright/test';
import { cropOf, dragCrop, turnCrop, whole, type Crop } from '../src/lib/crop.ts';

test.describe.configure({ mode: 'serial' });

test.describe('the crop', () => {
	const least = { w: 0.1, h: 0.1 };
	const near = (a: Crop, b: Crop) => { for (const k of ['x', 'y', 'w', 'h'] as const) expect(a[k], k).toBeCloseTo(b[k], 9); };

	test('follows the grip that is dragged, turns with the picture and keeps a chosen shape', () => {
		near(dragCrop(whole, { x: -1, y: -1 }, 0.25, 0.5, least), { x: 0.25, y: 0.5, w: 0.75, h: 0.5 });
		near(dragCrop(whole, { x: 1, y: 0 }, -0.3, 0.5, least), { x: 0, y: 0, w: 0.7, h: 1 });
		near(dragCrop({ x: 0.2, y: 0.2, w: 0.4, h: 0.4 }, { x: 0, y: 0 }, 9, -0.1, least), { x: 0.6, y: 0.1, w: 0.4, h: 0.4 });
		near(cropOf(0.5), { x: 0.25, y: 0, w: 0.5, h: 1 });
		near(dragCrop(cropOf(0.5), { x: 1, y: 1 }, -0.25, -0.5, least, 0.5), { x: 0.25, y: 0, w: 0.25, h: 0.5 });
		near(turnCrop({ x: 0, y: 0, w: 0.5, h: 0.25 }), { x: 0.75, y: 0, w: 0.25, h: 0.5 });
	});

	test('never leaves the picture', () => {
		let seed = 3;
		const any = () => (seed = (seed * 16807) % 2147483647) / 2147483647;
		for (let i = 0; i < 5000; i++) {
			const ratio = i % 2 ? 0.2 + any() * 4 : null;
			let c = ratio ? cropOf(ratio) : whole;
			for (let k = 0; k < 5; k++) c = dragCrop(c, { x: Math.floor(any() * 3 - 1) as -1, y: Math.floor(any() * 3 - 1) as -1 }, any() * 3 - 1.5, any() * 3 - 1.5, least, ratio);
			if (c.x < -1e-9 || c.y < -1e-9 || c.x + c.w > 1 + 1e-9 || c.y + c.h > 1 + 1e-9 || c.w < 0.001 || c.h < 0.001) throw new Error(JSON.stringify(c));
		}
	});
});

let page: Page;
let root = '';
const account = { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' };

test.beforeAll(async ({ browser }) => {
	page = await browser.newPage();
	await page.request.post('/api/v1/setup', { data: account }); // refused once set up
	await signedIn(page.request, account);
	root = (await (await page.request.get('/api/v1/me')).json()).root_id;
});
test.afterAll(async () => {
	// The photos of other specs are counted and sorted by size: none of these stay among them.
	const n = await (await page.request.get(`/api/v1/nodes/${folder}`)).json();
	await page.request.delete(`/api/v1/nodes/${folder}`, { headers: { 'If-Match': `"${n.rev}"` } });
	await page.close();
});

async function put(name: string, data: Buffer, parent: string): Promise<string> {
	const b64 = (s: string) => Buffer.from(s).toString('base64');
	const made = await page.request.post('/api/v1/uploads', { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Length': String(data.length), 'Upload-Metadata': `filename ${b64(name)},parent_id ${b64(parent)}` } });
	const done = await page.request.patch(made.headers()['location'], { headers: { 'Tus-Resumable': '1.0.0', 'Upload-Offset': '0', 'Content-Type': 'application/offset+octet-stream' }, data });
	expect(done.status()).toBe(204);
	return done.headers()['kept-node-id'];
}

// 640 × 320: red above at the left, blue elsewhere.
const picture = async () =>
	Buffer.from(
		await page.evaluate(() => {
			const c = document.createElement('canvas');
			[c.width, c.height] = [640, 320];
			const g = c.getContext('2d')!;
			g.fillStyle = '#00f';
			g.fillRect(0, 0, 640, 320);
			g.fillStyle = '#f00';
			g.fillRect(0, 0, 320, 160);
			return c.toDataURL('image/jpeg', 0.95).split(',')[1];
		}),
		'base64'
	);

// What the server now has: its size, and the colour at a point given in parts.
const stored = (id: string, x: number, y: number) =>
	page.evaluate(
		async ([id, x, y]) => {
			const b = await createImageBitmap(await (await fetch(`/api/v1/nodes/${id}/content?at=${Math.random()}`)).blob());
			const c = new OffscreenCanvas(b.width, b.height).getContext('2d')!;
			c.drawImage(b, 0, 0);
			const [r, , blue] = c.getImageData(Math.floor(b.width * (x as number)), Math.floor(b.height * (y as number)), 1, 1).data;
			return { w: b.width, h: b.height, colour: r > 180 && blue < 80 ? 'red' : blue > 180 && r < 80 ? 'blue' : `${r},${blue}` };
		},
		[id, x, y] as const
	);

const row = (name: string) => page.getByRole('row').filter({ has: page.getByText(name, { exact: true }) });
let folder = '', photo = '';

test('a photo turned in the viewer is kept so, and what it was is among its versions', async () => {
	await page.goto('/');
	folder = (await (await page.request.post(`/api/v1/nodes/${root}/children`, { data: { name: 'Edited', kind: 'dir' } })).json()).id;
	photo = await put('photo.jpg', await picture(), folder);
	await put('zebra.jpg', await picture(), folder);
	await page.goto(`/folder/${folder}`);
	await row('photo.jpg').click();
	const viewer = page.getByRole('dialog', { name: 'photo.jpg' });
	const img = viewer.getByRole('img', { name: 'photo.jpg' });
	await expect(img).toBeVisible();
	await expect(viewer.getByRole('button', { name: 'Save' })).toHaveCount(0);
	await viewer.getByRole('button', { name: 'Rotate' }).click();
	await viewer.getByRole('button', { name: 'Save' }).click();
	await expect(img).toHaveAttribute('style', /rotate\(0deg\)/);
	expect(await img.evaluate((e: HTMLImageElement) => [e.naturalWidth, e.naturalHeight])).toEqual([320, 640]);
	await expect(viewer.getByRole('button', { name: 'Save' })).toHaveCount(0);
	expect(await stored(photo, 0.75, 0.25)).toEqual({ w: 320, h: 640, colour: 'red' });
	expect((await (await page.request.get(`/api/v1/nodes/${photo}/versions`)).json()).items).toHaveLength(1);
});

test('and cropped: what stays is what the frame showed', async () => {
	const viewer = page.getByRole('dialog', { name: 'photo.jpg' });
	await viewer.getByRole('button', { name: 'Crop' }).click();
	const editor = page.getByRole('dialog', { name: 'Crop and rotate' });
	const frame = editor.getByRole('group', { name: 'Crop' });
	await expect(frame).toBeVisible();
	await expect(editor.getByRole('button', { name: 'Save' })).toBeDisabled();
	const r = (await frame.boundingBox())!;
	expect(r.width / r.height).toBeCloseTo(0.5, 1);
	// From beside the corner below at the left, to the middle: the red quarter is left.
	await page.mouse.move(r.x - 6, r.y + r.height + 6);
	await page.mouse.down();
	await page.mouse.move(r.x + r.width / 2 - 6, r.y + r.height / 2 + 6, { steps: 5 });
	await page.mouse.up();
	await editor.getByRole('button', { name: 'Save' }).click();
	await expect(editor).toHaveCount(0);
	const now = await stored(photo, 0.5, 0.5);
	expect(Math.abs(now.w - 160)).toBeLessThan(3);
	expect(Math.abs(now.h - 320)).toBeLessThan(3);
	expect(now.colour).toBe('red');
	for (const at of [0.05, 0.95]) expect((await stored(photo, at, at)).colour).toBe('red');
	expect((await (await page.request.get(`/api/v1/nodes/${photo}/versions`)).json()).items).toHaveLength(2);
});

test('Undo brings back what it was', async () => {
	const viewer = page.getByRole('dialog', { name: 'photo.jpg' });
	// The notice of the edit before is gone at once: its Undo would take back both.
	await page.route(`**/api/v1/nodes/${photo}/versions`, async (r) => {
		await new Promise((go) => setTimeout(go, 1500));
		await r.continue().catch(() => {});
	});
	await expect(page.getByRole('button', { name: 'Undo' })).toHaveCount(1);
	await viewer.getByRole('button', { name: 'Rotate' }).click();
	await viewer.getByRole('button', { name: 'Save' }).click();
	await expect.poll(async () => (await stored(photo, 0.5, 0.5)).w).toBeGreaterThan(300);
	await page.getByRole('button', { name: 'Undo' }).last().click();
	await page.unroute(`**/api/v1/nodes/${photo}/versions`);
	await expect.poll(async () => (await stored(photo, 0.5, 0.5)).w).toBeLessThan(170);
	const img = viewer.getByRole('img', { name: 'photo.jpg' });
	await expect.poll(() => img.evaluate((e: HTMLImageElement) => e.naturalWidth < e.naturalHeight)).toBe(true);
});

// 2026-12-23, the owner: seen, one knows which one to bring back.
test('the version history shows each version, small and after a click large', async () => {
	await page.goto(`/folder/${folder}`);
	await page.getByRole('row').filter({ hasText: 'photo.jpg' }).click({ button: 'right' });
	await page.getByRole('menuitem', { name: 'Version history…' }).click();
	const dlg = page.getByRole('dialog', { name: 'Version history of photo.jpg' });
	const looks = dlg.getByRole('button', { name: /^Look at the version from/ });
	const count = (await (await page.request.get(`/api/v1/nodes/${photo}/versions`)).json()).items.length;
	expect(count).toBeGreaterThan(2);
	await expect(looks).toHaveCount(count);
	const shape = (at: ReturnType<typeof dlg.locator>) => at.evaluate((e: HTMLImageElement) => [e.naturalWidth, e.naturalHeight]);
	await expect.poll(() => shape(looks.nth(count - 2).locator('img'))).toEqual([128, 256]); // turned
	await expect.poll(() => shape(looks.last().locator('img'))).toEqual([256, 128]); // as it came
	await looks.last().click();
	await expect.poll(() => shape(dlg.locator('img'))).toEqual([640, 320]);
	await page.keyboard.press('Escape');
	await expect(looks).toHaveCount(count);
	await dlg.getByRole('button', { name: 'Close' }).click();
});

test('on a disk of its own, which keeps no versions, the photo as it was goes to the trash', async () => {
	mkdirSync('../.e2e-roots/edits', { recursive: true });
	writeFileSync('../.e2e-roots/edits/note.txt', 'here\n'); // an empty folder on the system's own disk is taken for one that is not mounted
	const me = await (await page.request.get('/api/v1/me')).json();
	const added = await page.request.post('/api/v1/admin/disks', { data: { name: 'Edits', path: resolve('../.e2e-roots/edits'), layout: 'shared', people: [{ user_id: me.user.id, write: true }], password: account.password } });
	expect(added.ok(), await added.text()).toBeTruthy();
	const disk = await added.json();
	const mine = async () => (await (await page.request.get('/api/v1/me/disks')).json()).items.find((d: { name: string }) => d.name === 'Edits');
	await expect.poll(mine).toBeTruthy();
	const id = await put('disk.jpg', await picture(), (await mine()).node_id);
	const n = await (await page.request.get(`/api/v1/nodes/${id}`)).json();
	await page.goto(`/folder/${n.parent_id}`);
	await row('disk.jpg').click();
	const viewer = page.getByRole('dialog', { name: 'disk.jpg' });
	await viewer.getByRole('button', { name: 'Rotate' }).click();
	await viewer.getByRole('button', { name: 'Save' }).click();
	await expect(page.getByText('Saved. The photo as it was is in the trash.')).toBeVisible();
	expect(await stored(id, 0.75, 0.25)).toEqual({ w: 320, h: 640, colour: 'red' });
	const trash = (await (await page.request.get('/api/v1/trash')).json()).items;
	expect(trash.filter((x: { name: string }) => x.name === 'disk.jpg')).toHaveLength(1);
	expect((await page.request.post(`/api/v1/admin/disks/${disk.id}/remove`, { data: { password: account.password } })).status()).toBe(204);
	await page.goto(`/folder/${folder}`);
	await row('photo.jpg').click();
});

test('Escape leaves the editor, not the viewer, and the arrows turn no page behind it', async () => {
	const viewer = page.getByRole('dialog', { name: 'photo.jpg' });
	await viewer.getByRole('button', { name: 'Crop' }).click();
	const editor = page.getByRole('dialog', { name: 'Crop and rotate' });
	await editor.getByRole('group', { name: 'Crop' }).press('Shift+ArrowLeft');
	await expect(editor.getByRole('button', { name: 'Save' })).toBeEnabled();
	await page.keyboard.press('Escape');
	await expect(editor).toHaveCount(0);
	await expect(viewer).toBeVisible();
});

test('the slideshow goes on by itself and round, and Escape leaves only it', async () => {
	const at = (name: string) => page.getByRole('dialog', { name });
	await at('photo.jpg').getByRole('button', { name: 'Slideshow' }).click();
	await expect(at('zebra.jpg')).toBeVisible({ timeout: 8000 });
	await expect(at('photo.jpg')).toBeVisible({ timeout: 8000 });
	await page.keyboard.press('Escape');
	await expect(at('photo.jpg')).toBeVisible();
	await page.waitForTimeout(5000);
	await expect(at('photo.jpg')).toBeVisible();
	await page.keyboard.press('Escape');
	await expect(at('photo.jpg')).toHaveCount(0);
});

test('a motion photo plays its film once over the picture; a photo that is only one offers none', async () => {
	const film = await page.evaluate(async () => {
		const kind = ['video/mp4;codecs=vp9', 'video/mp4;codecs=avc1', 'video/mp4'].find((k) => MediaRecorder.isTypeSupported(k));
		if (!kind) return null;
		const c = document.createElement('canvas');
		[c.width, c.height] = [320, 160];
		const g = c.getContext('2d')!;
		const recorder = new MediaRecorder(c.captureStream(20), { mimeType: kind });
		const parts: Blob[] = [];
		recorder.ondataavailable = (e) => parts.push(e.data);
		const done = new Promise((r) => (recorder.onstop = r));
		recorder.start();
		for (let i = 0; i < 20; i++) {
			g.fillStyle = `rgb(0 ${i * 12} 0)`;
			g.fillRect(0, 0, 320, 160);
			await new Promise((r) => setTimeout(r, 50));
		}
		recorder.stop();
		await done;
		const b = new Uint8Array(await new Blob(parts).arrayBuffer());
		let s = '';
		for (const x of b) s += String.fromCharCode(x);
		return btoa(s);
	});
	expect(film, 'this browser records no MP4').not.toBeNull();
	const mp4 = Buffer.from(film!, 'base64'), jpeg = await picture();
	const xmp = Buffer.from(`http://ns.adobe.com/xap/1.0/\0<x GCamera:MicroVideo="1" GCamera:MicroVideoOffset="${mp4.length}"/>`);
	const head = Buffer.from([0xff, 0xe1, (xmp.length + 2) >> 8, (xmp.length + 2) & 255]);
	await put('moving.jpg', Buffer.concat([jpeg.subarray(0, 2), head, xmp, jpeg.subarray(2), mp4]), folder);
	await page.reload();
	await row('moving.jpg').click();
	const viewer = page.getByRole('dialog', { name: 'moving.jpg' });
	await viewer.getByRole('button', { name: 'Motion photo' }).click();
	const video = viewer.locator('video');
	await expect.poll(() => video.evaluate((v: HTMLVideoElement) => v.videoWidth)).toBe(320);
	await expect(video).toHaveCount(0, { timeout: 8000 });
	await expect(viewer.getByRole('button', { name: 'Motion photo' })).toBeVisible();
	await page.keyboard.press('ArrowRight');
	const plain = page.getByRole('dialog', { name: 'photo.jpg' });
	await expect(plain.getByRole('img', { name: 'photo.jpg' })).toBeVisible();
	await page.waitForTimeout(800);
	await expect(plain.getByRole('button', { name: 'Motion photo' })).toHaveCount(0);
});

test('an iPhone\'s HEIC shows the picture its phone sent; one without is offered for download', async () => {
	const heic = Buffer.concat([Buffer.from([0, 0, 0, 24]), Buffer.from('ftypheic\0\0\0\0mif1heic'), Buffer.alloc(400, 7)]);
	const given = await put('phone.heic', heic, folder);
	const { rev } = await (await page.request.get(`/api/v1/nodes/${given}`)).json();
	const sent = await page.request.put(`/api/v1/nodes/${given}/thumbnail?rev=${rev}`, { data: await picture(), headers: { 'Content-Type': 'image/jpeg' } });
	expect(sent.status()).toBe(204);
	await put('bare.heic', heic, folder);
	await page.goto(`/folder/${folder}`);
	await row('phone.heic').click();
	const img = page.getByRole('dialog', { name: 'phone.heic' }).getByRole('img', { name: 'phone.heic' });
	await expect.poll(() => img.evaluate((e: HTMLImageElement) => e.naturalWidth)).toBe(640);
	await page.keyboard.press('Escape');
	await row('bare.heic').click();
	const bare = page.getByRole('dialog', { name: 'bare.heic' });
	await expect(bare.getByText('No preview available')).toBeVisible();
	await expect(bare.getByRole('button', { name: 'Download' }).first()).toBeVisible();
	await page.keyboard.press('Escape');
});

test('a link says how often it was opened, and one\'s own look does not count', async ({ browser }) => {
	const made = await (await page.request.post(`/api/v1/nodes/${photo}/links`, { data: { allow_download: true } })).json();
	const at = made.url ?? `/s/${made.token}`;
	const path = at.replace(/^https?:\/\/[^/]+/, '');
	await page.goto('/links');
	await expect(page.getByText('Not opened yet').first()).toBeVisible();
	const other = await browser.newContext();
	const guest = await other.newPage();
	await guest.goto(path);
	await expect(guest.getByText('photo.jpg').first()).toBeVisible();
	await guest.reload();
	await other.close();
	await page.reload();
	await expect(page.getByText(/Opened 1×/).first()).toBeVisible();
});
