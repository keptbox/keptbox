/** Where films were left, so that one opened again goes on from there. Kept in this browser alone,
 * by the film's id: the app does the same on the phone (mobile/lib/film_places.dart). */
const KEY = 'kept-film-places';
const long = 120, edge = 15, most = 300; // seconds, seconds, films

function read(): Record<string, number> {
	try {
		const all = JSON.parse(localStorage.getItem(KEY) ?? '{}');
		return all && typeof all === 'object' && !Array.isArray(all) ? all : {};
	} catch {
		return {}; // unreadable, or no storage: as if there were none
	}
}

export function filmPlace(id: string): number | null {
	const at = read()[id];
	return typeof at === 'number' && at > 0 ? at : null;
}

/** The film has come to [at] of [length] seconds. At its beginning, near its end and in a short one it is forgotten. */
export function noteFilmPlace(id: string, at: number, length: number) {
	const { [id]: had, ...all } = read();
	const keep = length >= long && at >= edge && length - at >= edge && at <= length * 0.97;
	if (!keep && had === undefined) return;
	if (keep) all[id] = Math.floor(at); // the last one watched is the last
	const ids = Object.keys(all);
	for (const old of ids.slice(0, Math.max(0, ids.length - most))) delete all[old];
	try {
		localStorage.setItem(KEY, JSON.stringify(all));
	} catch {
		// Full or refused: it begins at the beginning next time.
	}
}
