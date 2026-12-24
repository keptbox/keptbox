import { expect, test, type Page } from '@playwright/test';

const owner = { id: 'owner', username: 'robin', display_name: 'Robin' };
const taken = Date.UTC(2025, 7, 12, 14, 30);
const albums = Array.from({ length: 5 }, (_, count) => ({
	id: `a${count}`, name: `Album ${count}`, owner, mine: true, can_add: true, count, members: 0,
	created_at: 1, updated_at: 2, cover_id: count ? 'p0' : null,
	covers: Array.from({ length: count }, (_, i) => `p${i}`)
}));
const items = [
	{ id: 'p0', name: 'Lake.jpg', mime: 'image/jpeg', parent_id: 'camera', mtime: taken },
	{ id: 'p1', name: 'Falls.mp4', mime: 'video/mp4', parent_id: null, mtime: taken - 1000 }
].map((item) => ({ ...item, kind: 'file', size: 2048, rev: 1, added_by: owner.id, added_at: 1, mine: !!item.parent_id }));
const pixel = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64');

async function stub(page: Page) {
	const requests: string[] = [];
	await page.route('**/api/v1/**', async (route) => {
		const path = new URL(route.request().url()).pathname.slice('/api/v1'.length);
		requests.push(path);
		if (path.endsWith('/thumbnail') || path.endsWith('/content')) {
			await route.fulfill({ contentType: 'image/png', body: pixel });
			return;
		}
		if (path === '/events') {
			await route.fulfill({ status: 204 });
			return;
		}
		const responses: Record<string, unknown> = {
			'/me': { user: { ...owner, email: 'robin@example.invalid' }, root_id: 'root', used_bytes: 0 },
			'/albums': { items: albums },
			'/albums/a2': { album: albums[2], members: [] },
			'/albums/a2/items': { items, more: false },
			'/shared-by-me': { folders: [], items: [], albums: [{ album: albums[4], members: [{ ...owner, can_add: false }] }] },
			'/nodes/camera': { id: 'camera', name: 'Camera roll', kind: 'dir' },
			'/albums/a2/items/p0/details': {
				taken_at: taken, width: 4000, height: 3000, make: 'Canon', model: 'EOS R', lens: 'RF 26',
				iso: 100, f_number: 1.8, exposure_time: 1 / 120, focal_length: 26, focal_length_35mm: 35,
				lat: 0, lon: -26.5
			},
			'/albums/a2/items/p1/details': { duration_ms: 90_000 }
		};
		await route.fulfill({ json: responses[path] ?? { items: [], places: [] } });
	});
	return requests;
}

for (const narrow of [false, true]) {
	test(`photo details open, follow navigation and close on ${narrow ? 'a narrow' : 'a wide'} screen`, async ({ page }) => {
		await page.setViewportSize(narrow ? { width: 390, height: 844 } : { width: 1360, height: 860 });
		await page.emulateMedia({ reducedMotion: 'reduce' });
		const requests = await stub(page);
		await page.goto('/albums/a2');
		await page.getByRole('button', { name: 'Lake.jpg', exact: true }).click();
		const viewer = page.getByRole('dialog');
		const photo = viewer.getByRole('img', { name: 'Lake.jpg' });
		await expect(photo).toBeVisible();
		const before = (await photo.boundingBox())!;
		expect(requests.filter((path) => path.endsWith('/details'))).toEqual([]);
		if (narrow) await viewer.getByRole('button', { name: 'Details', exact: true }).click();
		else await page.keyboard.press('i');
		const panel = viewer.getByRole('complementary', { name: 'Details' });
		await expect(panel.getByText('Aug 12, 2025, 2:30 PM')).toBeVisible();
		for (const field of ['Lake.jpg', '2 KB', '4000 × 3000 (12 MP)', 'Canon EOS R', 'RF 26', 'ISO 100', 'f/1.8', '1/120 s', '26 mm (35 mm)', 'Camera roll']) {
			await expect(panel.getByText(field, { exact: true })).toBeVisible();
		}
		await expect(panel.getByRole('link', { name: '0, -26.5' })).toHaveAttribute('href', '/map?lat=0&lon=-26.5');
		const [after, info] = [(await photo.boundingBox())!, (await panel.boundingBox())!];
		if (narrow) {
			expect(after.width).toBeCloseTo(before.width);
			expect(info.y + info.height).toBeCloseTo(844);
		} else {
			expect(after.width).toBeLessThan(before.width);
			expect(after.x + after.width).toBeLessThanOrEqual(info.x + 1);
		}
		await page.keyboard.press('ArrowRight');
		await expect(panel.getByText('Falls.mp4')).toBeVisible();
		await expect(panel.getByText('1:30')).toBeVisible();
		for (const field of ['Taken', 'Resolution', 'Camera', 'Lens', 'Place', 'Folder']) {
			await expect(panel.getByText(field, { exact: true })).toHaveCount(0);
		}
		await page.keyboard.press('ArrowLeft');
		await expect(panel.getByText('Canon EOS R')).toBeVisible();
		await page.keyboard.press('Escape');
		await expect(panel).toHaveCount(0);
		await expect(viewer).toBeVisible();
		expect(requests.filter((path) => path.endsWith('/details'))).toEqual([
			'/albums/a2/items/p0/details', '/albums/a2/items/p1/details', '/albums/a2/items/p0/details'
		]);
		if (narrow) {
			await page.keyboard.press('i');
			await panel.getByRole('link', { name: '0, -26.5' }).click();
			await expect(page).toHaveURL(/\/map\?lat=0&lon=-26\.5$/);
			await expect(page.getByRole('button', { name: 'Show the map' })).toBeVisible();
		}
	});
}

test('albums show zero to four ordered thumbnails in the cover layouts', async ({ page }) => {
	const requests = await stub(page);
	await page.goto('/albums');
	for (const { id, covers } of albums) {
		const card = page.locator(`[data-album="${id}"]`);
		await expect(card).toBeVisible();
		const pictures = card.locator('img');
		await expect(pictures).toHaveCount(covers.length);
		if (!covers.length) await expect(card.locator('svg')).toBeVisible();
		const boxes = await Promise.all(covers.map(async (item, index) => {
			const picture = pictures.nth(index);
			await expect(picture).toHaveAttribute('src', `/api/v1/albums/${id}/items/${item}/thumbnail?size=512&v=2`);
			return (await picture.boundingBox())!;
		}));
		const [a, b, c, d] = boxes;
		if (b && !c) {
			expect(a.y).toBe(b.y);
			expect(a.x + a.width).toBeLessThan(b.x);
		}
		if (c && !d) {
			expect(a.width).toBeGreaterThan(b.width + c.width);
			expect(a.y + a.height).toBeLessThan(b.y);
			expect(b.y).toBe(c.y);
		}
		if (d) {
			expect(a.y).toBe(b.y);
			expect(c.y).toBe(d.y);
			expect(a.x).toBe(c.x);
			expect(b.x).toBe(d.x);
			expect(a.y + a.height).toBeLessThan(c.y);
		}
	}
	await page.goto('/links');
	await page.getByRole('tab', { name: /^People/ }).click();
	const sharedCover = page.getByRole('listitem').filter({ has: page.getByRole('link', { name: 'Album 4' }) });
	await expect(sharedCover.locator('img')).toHaveCount(4);
	await expect(sharedCover.locator('img').first()).toHaveAttribute('src', '/api/v1/albums/a4/items/p0/thumbnail?size=256&v=2');
	expect(requests.some((path) => path.endsWith('/content'))).toBe(false);
});
