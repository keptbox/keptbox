// The page's half of this browser's session (ADR 0114). Cookies are kept for a machine, not for one port of it: another program on the same
// server is sent KeptBox's too, and can put another there. What a page stores is its own port's. So the page makes a key once and stores it here; a
// session belongs to the page that signed in, and each request says which page asks.

const KEY = 'kept-page-key';
const FIRST = 'kept-page-key-first'; // made, and not yet said to the server
let mine: Record<string, string> = {}; // for as long as the page is open, where the browser stores nothing

function read(name: string): string {
	try {
		return localStorage.getItem(name) ?? mine[name] ?? '';
	} catch {
		return mine[name] ?? '';
	}
}

function write(name: string, key: string) {
	mine[name] = key;
	try {
		if (key) localStorage.setItem(name, key);
		else localStorage.removeItem(name);
	} catch {}
}

function made(): string {
	const bytes = crypto.getRandomValues(new Uint8Array(32));
	return btoa(String.fromCharCode(...bytes)).replaceAll('+', '-').replaceAll('/', '_').replaceAll('=', '');
}

/** What goes with every request but those the browser makes by itself (pictures, films, downloads). */
export function pageHeader(): Record<string, string> {
	const key = read(KEY);
	return key ? { 'X-KeptBox-Page': key } : {};
}

let first: Promise<void> | null = null;

// The first visit with this browser, or the first since there are keys: somebody signed in before goes on without noticing. The key is stored before the
// server hears of it, so nothing is lost when the page is closed or opened anew meanwhile. Only here a session becomes this page's
// without a sign-in: later on, one that is not its own was put there by somebody else.
async function begin() {
	if (!read(FIRST)) {
		write(FIRST, made());
		await new Promise((r) => setTimeout(r, 150)); // tabs opened at the same moment agree on the one that was stored last
	}
	const key = read(FIRST);
	if (read(KEY)) return; // another tab was faster, and has put FIRST away
	const res = await fetch('/api/v1/auth/page-key', { method: 'POST', credentials: 'same-origin', headers: { 'X-KeptBox-Page': key } }).catch(() => null);
	await res?.text().catch(() => ''); // a page with an answer left lying counts as loading
	if (!res || res.status >= 500 || read(KEY)) return;
	write(KEY, key); // also without a session: it goes with the sign-in
	write(FIRST, '');
}

/** Sees to it that this page has its key. */
export async function pageReady(): Promise<void> {
	if (!read(KEY)) await (first ??= begin().finally(() => (first = null)));
}

/** After signing out: whoever signs in here next begins with another key. */
export function newPageKey() {
	write(KEY, made());
}

const OWED = 'kept-sign-out-owed'; // somebody signed out here, and the server did not answer
let ending: Promise<void> | null = null;

/** Signs out. The key goes at once, and the cookie alone opens no page: whoever comes next to this computer is not in, whether the server
 * answered or not. When it did not, it is told as soon as it does: the session is to end there too. */
export async function endSession(): Promise<void> {
	write(OWED, 'yes');
	newPageKey();
	await owed();
}

async function owed(): Promise<void> {
	await (ending ??= (async () => {
		// Only the session from before the key was changed: another tab may be signed in with the new one by the time this arrives.
		const res = await fetch('/api/v1/auth/logout?earlier=1', { method: 'POST', credentials: 'same-origin', headers: pageHeader(), signal: AbortSignal.timeout(5000) }).catch(() => null);
		if (res?.ok) write(OWED, '');
		else setTimeout(() => read(OWED) && void owed(), 5000);
	})().finally(() => (ending = null)));
}

/** Somebody is signed in: nothing is owed any more, as their sign-in ended the session before on the server. */
export function nothingOwed() {
	if (read(OWED)) write(OWED, '');
}

/** fetch with the page's key. */
export async function pageFetch(url: string, init: RequestInit = {}): Promise<Response> {
	if (read(OWED)) await owed(); // before anybody signs in again
	await pageReady();
	// Still owed: a sign-in ends that session as well.
	const headers = { ...pageHeader(), ...(read(OWED) && { 'X-KeptBox-Owed': '1' }), ...(init.headers as Record<string, string>) };
	return fetch(url, { credentials: 'same-origin', ...init, headers });
}
