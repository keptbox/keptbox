// Endings of names as people type them, for an upload link that takes these kinds of files only (ADR 0112).

/** What was typed, "zip, .STL *.tar.gz", as endings; null when one of them is none. */
export function readEndings(typed: string): string[] | null {
	const all = new Set(
		typed
			.toLowerCase()
			.split(/[\s,;]+/)
			.filter(Boolean)
			.map((w) => w.slice(w.lastIndexOf('.') + 1)),
	);
	return all.size && all.size <= 30 && [...all].every((w) => /^[a-z0-9][a-z0-9_+-]{0,15}$/.test(w)) ? [...all].map((w) => '.' + w) : null;
}
