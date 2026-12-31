// Live updates: the server sends "change" when the user's files change from
// any device, or on disk. Listeners re-read what they show.

type Listener = () => unknown;

const listeners = new Set<Listener>();

/** One at a time, and while files keep coming (a phone's backup) with a rest after each, longer the more work
 *  it was: every file that arrived used to start the whole list again, many at once (ADR 0052). */
export function paced(fn: Listener, wanted = () => true, rest = (took: number) => Math.min(10_000, took * 4)): Listener {
	let running = false, again = false;
	return async () => {
		if (running) {
			again = true;
			return;
		}
		running = true;
		try {
			do {
				again = false;
				const from = performance.now();
				await Promise.resolve(fn()).catch(() => {}); // the page says it itself
				await new Promise((r) => setTimeout(r, rest(performance.now() - from)));
			} while (again && wanted());
		} finally {
			running = false;
		}
	};
}
let source: EventSource | null = null;
let timer: ReturnType<typeof setTimeout> | null = null;

function connect() {
	if (source || typeof EventSource === 'undefined') return;
	source = new EventSource('/api/v1/events');
	const changed = () => {
		// Coalesce bursts (a folder copied onto the server) into one refresh.
		if (timer) return;
		timer = setTimeout(() => {
			timer = null;
			listeners.forEach((fn) => fn());
		}, 300);
	};
	source.addEventListener('change', changed);
	// After a reconnect, changes may have been missed: refresh once. Not the first time: the page is
	// loading its list just then, and would load it twice; unless something changed since the page began,
	// which its list may have been too early for.
	let before = false, greeted = false;
	source.addEventListener('open', () => {
		if (before) listeners.forEach((fn) => fn());
		before = true;
	});
	source.addEventListener('hello', (e) => {
		if (!greeted && Number(JSON.parse(e.data).quiet) < performance.now()) changed();
		greeted = true;
	});
}

export function onFilesChanged(fn: Listener): () => void {
	const own = paced(fn, () => listeners.has(own));
	listeners.add(own);
	connect();
	return () => {
		listeners.delete(own);
	};
}

export function disconnectEvents() {
	source?.close();
	source = null;
}
