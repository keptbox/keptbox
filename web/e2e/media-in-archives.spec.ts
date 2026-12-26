import { expect, test } from '@playwright/test';
import { signedIn } from './helpers.ts';
import { crc32 } from 'node:zlib';

// Music and films inside an archive, in a real browser. Nothing is unpacked to disk.
const account = { username: 'alice', email: 'alice@example.com', password: 'correct horse battery' };

// Two seconds of a quiet tone: 8 kHz, 8 bit, mono.
function wav(seconds: number): Buffer {
	const rate = 8000;
	const data = Buffer.alloc(rate * seconds);
	for (let i = 0; i < data.length; i++) data[i] = 128 + Math.round(20 * Math.sin(i / 8));
	const head = Buffer.alloc(44);
	head.write('RIFF', 0);
	head.writeUInt32LE(36 + data.length, 4);
	head.write('WAVEfmt ', 8);
	head.writeUInt32LE(16, 16);
	head.writeUInt16LE(1, 20);
	head.writeUInt16LE(1, 22);
	head.writeUInt32LE(rate, 24);
	head.writeUInt32LE(rate, 28);
	head.writeUInt16LE(1, 32);
	head.writeUInt16LE(8, 34);
	head.write('data', 36);
	head.writeUInt32LE(data.length, 40);
	return Buffer.concat([head, data]);
}

function zip(name: string, data: Buffer): Buffer {
	const nameBytes = Buffer.from(name);
	const crc = crc32(data) >>> 0;
	const local = Buffer.alloc(30);
	local.writeUInt32LE(0x04034b50, 0);
	local.writeUInt16LE(20, 4);
	local.writeUInt32LE(crc, 14);
	local.writeUInt32LE(data.length, 18);
	local.writeUInt32LE(data.length, 22);
	local.writeUInt16LE(nameBytes.length, 26);
	const central = Buffer.alloc(46);
	central.writeUInt32LE(0x02014b50, 0);
	central.writeUInt16LE(20, 4);
	central.writeUInt16LE(20, 6);
	central.writeUInt32LE(crc, 16);
	central.writeUInt32LE(data.length, 20);
	central.writeUInt32LE(data.length, 24);
	central.writeUInt16LE(nameBytes.length, 28);
	const body = Buffer.concat([local, nameBytes, data]);
	const dir = Buffer.concat([central, nameBytes]);
	const end = Buffer.alloc(22);
	end.writeUInt32LE(0x06054b50, 0);
	end.writeUInt16LE(1, 8);
	end.writeUInt16LE(1, 10);
	end.writeUInt32LE(dir.length, 12);
	end.writeUInt32LE(body.length, 16);
	return Buffer.concat([body, dir, end]);
}

for (const [title, options] of [
	['on a computer', {}],
	['on a phone', { hasTouch: true, isMobile: true, viewport: { width: 390, height: 780 } }]
] as const) {
	test.describe(title, () => {
		test.use(options);

		test('a song in an archive can be seen, played and moved through', async ({ page }) => {
			await page.request.post('/api/v1/setup', { data: account }); // refused once set up
			await signedIn(page.request, account);
			await page.goto('/');
			const name = `music-${title.replace(' ', '-').replace(' ', '-')}.zip`;
			await page.locator('input[type=file]').first().setInputFiles({ name, mimeType: 'application/zip', buffer: zip('song.wav', wav(4)) });
			// The panel of what went up lies over the last lines of a long list.
			await page.getByRole('region', { name: 'Uploads' }).getByRole('button', { name: 'Close' }).click();
			await page.getByRole('row').filter({ hasText: name }).first().click();

			const viewer = page.getByRole('dialog', { name });
			await viewer.getByRole('button', { name: 'song.wav' }).click();
			const audio = viewer.locator('audio');
			await expect(audio).toBeVisible();
			expect((await audio.boundingBox())!.width).toBeGreaterThan(200);

			await audio.evaluate((a: HTMLAudioElement) => (a.muted = true));
			await audio.evaluate((a: HTMLAudioElement) => a.play());
			await expect.poll(() => audio.evaluate((a: HTMLAudioElement) => a.currentTime)).toBeGreaterThan(0);
			await audio.evaluate((a: HTMLAudioElement) => a.pause());
			await audio.evaluate((a: HTMLAudioElement) => (a.currentTime = 3));
			await expect.poll(() => audio.evaluate((a: HTMLAudioElement) => a.currentTime)).toBeGreaterThan(2.9);
			expect(await audio.evaluate((a: HTMLAudioElement) => a.seekable.end(a.seekable.length - 1))).toBeGreaterThan(3);
		});
	});
}
