import { api, type Node } from '#lib/api.ts';
import { categoryOf } from '#lib/sort.ts';

// The server has no video or PDF decoders (ADR 0006), but the owner's browser
// does. So when a video or PDF in view has no thumbnail yet, the browser makes
// one and sends it to the server, which keeps it for every other device.
// Never for share links: their content is the owner's, and viewing it counts
// as a download.

const edge = 1024;
const timeoutMs = 20_000;
const failedKey = 'kept-no-thumbnail';
const maxRemembered = 500;

export function isPdf(n: Node): boolean {
	return n.mime === 'application/pdf' || n.name.toLowerCase().endsWith('.pdf');
}

/** Whether thumbnails of this file come from the browser. */
export function madeByBrowser(n: Node): boolean {
	return n.kind === 'file' && (categoryOf(n) === 'videos' || isPdf(n));
}

function readFailed(): string[] {
	try {
		return JSON.parse(localStorage.getItem(failedKey) ?? '[]');
	} catch {
		return [];
	}
}

// Types the browser cannot play stay that way: do not fetch them on every visit.
const failed = new Set<string>(readFailed());

function rememberFailed(key: string) {
	failed.add(key);
	try {
		localStorage.setItem(failedKey, JSON.stringify([...failed].slice(-maxRemembered)));
	} catch {}
}

function scaled(width: number, height: number) {
	const f = Math.min(1, edge / Math.max(width, height));
	return { width: Math.max(1, Math.round(width * f)), height: Math.max(1, Math.round(height * f)) };
}

function once(target: EventTarget, ok: string, fail: string): Promise<void> {
	return new Promise((resolve, reject) => {
		target.addEventListener(ok, () => resolve(), { once: true });
		target.addEventListener(fail, () => reject(new Error(fail)), { once: true });
	});
}

export async function videoFrame(url: string): Promise<HTMLCanvasElement> {
	const video = document.createElement('video');
	video.muted = true;
	video.playsInline = true;
	video.preload = 'metadata';
	try {
		const loaded = once(video, 'loadeddata', 'error');
		video.src = url;
		await loaded;
		// Far enough in to be past a black fade, without fetching much of a long film.
		const at = Number.isFinite(video.duration) ? Math.min(video.duration * 0.1, 30) : 0;
		if (at > 0) {
			const seeked = once(video, 'seeked', 'error');
			video.currentTime = at;
			await seeked;
		}
		if (!video.videoWidth) throw new Error('no picture');
		const canvas = document.createElement('canvas');
		Object.assign(canvas, scaled(video.videoWidth, video.videoHeight));
		canvas.getContext('2d')?.drawImage(video, 0, 0, canvas.width, canvas.height);
		return canvas;
	} finally {
		video.removeAttribute('src');
		video.load(); // stops the download
	}
}

export async function pdfPage(from: { url: string } | { data: ArrayBuffer }): Promise<HTMLCanvasElement> {
	const [pdfjs, worker] = await Promise.all([import('pdfjs-dist'), import('pdfjs-dist/build/pdf.worker.min.mjs?url')]);
	pdfjs.GlobalWorkerOptions.workerSrc = worker.default;
	// Only the parts the first page needs are fetched. Nothing in a PDF can run
	// as code here: the CSP has no unsafe-eval, and pdf.js ignores PDF scripts.
	const task = pdfjs.getDocument({ ...from, disableFontFace: true, disableAutoFetch: true, disableStream: true, standardFontDataUrl: '/pdfjs/standard_fonts/', cMapUrl: '/pdfjs/cmaps/', wasmUrl: '/pdfjs/wasm/' });
	try {
		const page = await (await task.promise).getPage(1);
		const size = page.getViewport({ scale: 1 });
		const viewport = page.getViewport({ scale: scaled(size.width, size.height).width / size.width });
		const canvas = document.createElement('canvas');
		canvas.width = Math.ceil(viewport.width);
		canvas.height = Math.ceil(viewport.height);
		await page.render({ canvas, viewport }).promise;
		return canvas;
	} finally {
		await task.destroy();
	}
}

async function make(n: Node) {
	const canvas = await (isPdf(n) ? pdfPage({ url: api.contentUrl(n.id) }) : videoFrame(api.contentUrl(n.id)));
	const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, 'image/jpeg', 0.8));
	if (!blob) throw new Error('no picture');
	await api.putThumbnail(n, blob);
}

export function limited<T>(work: Promise<T>): Promise<T> {
	let timer: ReturnType<typeof setTimeout>;
	const late = new Promise<T>((_, reject) => (timer = setTimeout(() => reject(new Error('timed out')), timeoutMs)));
	return Promise.race([work, late]).finally(() => clearTimeout(timer));
}

// One at a time: a folder of films must not start fifty downloads at once.
let queue: Promise<unknown> = Promise.resolve();
const pending = new Map<string, Promise<boolean>>();

/** Makes the thumbnail of n; true once the server has it. */
export function requestThumbnail(n: Node): Promise<boolean> {
	const key = `${n.id}-${n.rev}`;
	if (failed.has(key)) return Promise.resolve(false);
	const running = pending.get(key);
	if (running) return running;
	const job = queue.then(async () => {
		try {
			await limited(make(n));
			return true;
		} catch {
			rememberFailed(key);
			return false;
		} finally {
			pending.delete(key);
		}
	});
	pending.set(key, job);
	queue = job;
	return job;
}
