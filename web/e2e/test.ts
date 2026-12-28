import { randomBytes } from 'node:crypto';
import { test as base, type APIRequestContext, type APIResponse, type BrowserContext } from '@playwright/test';

export * from '@playwright/test';

/* The tests ask the server themselves as well, with the page's cookie (page.request). Once a session belongs to the page (ADR 0114) the
   cookie alone opens nothing, so their own requests carry the key the page has, a sign-in too. What the page itself sends is left as it is: a request
   of the app without its key has to fail here. */

const header = 'X-KeptBox-Page';
const known = new WeakMap<object, Map<string, string>>(); // of each context, by origin

async function stored(context: BrowserContext, origin: string): Promise<{ key: string; page: boolean }> {
	const page = context.pages().find((p) => !p.isClosed() && p.url().startsWith(origin + '/'));
	if (page) {
		const key = await page.evaluate(() => localStorage.getItem('kept-page-key') ?? '').catch(() => '');
		if (key) return { key, page: true };
	}
	const all = await context.storageState().catch(() => ({ origins: [] }));
	const key = all.origins.find((o) => o.origin === origin)?.localStorage.find((x) => x.name === 'kept-page-key')?.value ?? '';
	return { key, page: !!page };
}

function withKey(context: BrowserContext) {
	if (known.has(context.request)) return context;
	const keys = new Map<string, string>();
	known.set(context.request, keys);
	const request = context.request as unknown as Record<string, (url: string, o?: Parameters<APIRequestContext['fetch']>[1]) => Promise<APIResponse>>;
	for (const method of ['get', 'post', 'put', 'patch', 'delete', 'head', 'fetch']) {
		const ask = request[method].bind(context.request);
		request[method] = async (url, o = {}) => {
			const origin = /^https?:/.test(String(url)) ? new URL(String(url)).origin : new URL(base.info().project.use.baseURL!).origin;
			const send = () => {
				const key = keys.get(origin);
				return ask(url, key ? { ...o, headers: { [header]: key, ...o?.headers } } : o);
			};
			if (Object.keys(o?.headers ?? {}).some((h) => /^(authorization|cookie|x-keptbox-page)$/i.test(h))) return ask(url, o);
			if (/\/auth\/login$/.test(String(url))) keys.set(origin, (await stored(context, origin)).key || keys.get(origin) || '');
			let answer = await send();
			for (let i = 0; answer.status() === 401 && i < 6; i++) {
				const now = await stored(context, origin);
				if (now.key && now.key !== keys.get(origin)) {
					keys.set(origin, now.key);
					answer = await send();
				} else if (!now.page) break;
				else await new Promise((r) => setTimeout(r, 100)); // the page is about to take it
			}
			return answer;
		};
	}
	return context;
}

/** One sign-in for several contexts: the server takes ten a minute. Both halves of it, as the cookie alone is what another program would have. */
export type SignedIn = { cookies: Awaited<ReturnType<BrowserContext['cookies']>>; key: string };

/** Both halves of the session that was just begun with context.request, before any page was open. */
export async function bothHalves(context: BrowserContext): Promise<SignedIn> {
	const key = randomBytes(32).toString('base64url');
	const answer = await context.request.post('/api/v1/auth/page-key', { headers: { [header]: key } });
	if (!answer.ok()) throw new Error(`page key: ${answer.status()}`);
	return { cookies: await context.cookies(), key };
}

export async function goOnWith(context: BrowserContext, was: SignedIn) {
	await context.addCookies(was.cookies);
	known.get(context.request)!.set(new URL(base.info().project.use.baseURL!).origin, was.key);
	await context.addInitScript((key) => {
		if (location.protocol.startsWith('http') && !localStorage.getItem('kept-page-key')) localStorage.setItem('kept-page-key', key);
	}, was.key);
}

export const test = base.extend<object, object>({
	browser: [
		async ({ browser }, use) => {
			const make = browser.newContext.bind(browser);
			browser.newContext = async (o) => withKey(await make(o));
			await use(browser);
		},
		{ scope: 'worker' }
	],
	context: async ({ context }, use) => {
		await use(withKey(context));
	}
});
