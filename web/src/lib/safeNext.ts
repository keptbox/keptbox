// safeNext answers where to go after signing in: the next path asked for when it stays on this server, the
// start page otherwise. A browser reads "/\host" and "/\t/host" as another server's address, so the path is
// resolved as the browser would, and only one on this origin is kept.
export function safeNext(next: string | null, origin: string): string {
	if (!next || !next.startsWith('/') || /[\\\u0000-\u001f]/.test(next)) return '/';
	try {
		const url = new URL(next, origin);
		if (url.origin !== origin) return '/';
		const out = url.pathname + url.search + url.hash;
		// Dot segments can fold "/..//evil.example" into "//evil.example", which a browser reads as another server.
		if (!out.startsWith('/') || out.startsWith('//') || out.startsWith('/\\')) return '/';
		return out;
	} catch {
		return '/';
	}
}
