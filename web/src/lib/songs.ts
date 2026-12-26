// Songs, albums, artists and folders out of the list of all music files (ADR 0077), the same way as in the app.
import type { Node, SongSound } from './api.ts';

export type SongInfo = { title?: string; artist?: string; album?: string; album_artist?: string; track?: number; disc?: number; year?: number; cover?: boolean; folder?: string; duration_ms?: number };
export type SongSort = 'title' | 'artist' | 'album' | 'new';
export type SongGroup = { key: string; name: string; line: string; songs: Node[]; cover?: Node; year: number };
type Words = { various: string; unknownArtist: string; unknownAlbum: string; count: (n: number) => string };

export const songTitle = (n: Node) => n.song?.title || n.name.replace(/(?<=.)\.[^.]+$/, '');
export const songArtist = (n: Node) => n.song?.artist ?? '';
/** Its album, or the folder it lies in. */
export const songAlbum = (n: Node) => n.song?.album || n.song?.folder || '';
export const songLine = (n: Node) => [songArtist(n), songAlbum(n)].filter(Boolean).join(' · ');

/** Small letters without their marks, to search and to order by. */
export const plain = (s: string) => s.toLowerCase().normalize('NFD').replace(/\p{M}/gu, '').replace(/ı/g, 'i').replace(/ø/g, 'o').replace(/ł/g, 'l').replace(/ß/g, 'ss').replace(/æ/g, 'ae').replace(/œ/g, 'oe').replace(/ə/g, 'e');

const last = '\uffff';
const place = (n: Node) => `${String(n.song?.disc ?? 0).padStart(4, '0')}${String(n.song?.track ?? 0).padStart(6, '0')} ${plain(songTitle(n))}`;
const order: Record<Exclude<SongSort, 'new'>, (n: Node) => string> = {
	title: (n) => plain(songTitle(n)),
	artist: (n) => `${plain(songArtist(n)) || last}\0${plain(songAlbum(n))}\0${place(n)}`,
	album: (n) => `${plain(songAlbum(n)) || last}\0${place(n)}`
};

function sorted<T>(list: T[], by: (x: T) => string): T[] {
	return list
		.map((x) => [x, by(x)] as const)
		.sort((a, b) => (a[1] < b[1] ? -1 : a[1] > b[1] ? 1 : 0))
		.map((x) => x[0]);
}

/** Those that match every word of [query], in the order chosen. */
export function pick(songs: Node[], query: string, sort: SongSort): Node[] {
	const words = plain(query).split(/\s+/).filter(Boolean);
	const found = words.length ? songs.filter((n) => ((said) => words.every((w) => said.includes(w)))(plain(`${songTitle(n)} ${songLine(n)} ${n.song?.album_artist ?? ''}`))) : songs;
	return sort === 'new' ? [...found].sort((a, b) => b.mtime - a.mtime) : sorted(found, order[sort]);
}

function group(key: string, name: string, line: string, songs: Node[]): SongGroup {
	return { key, name, line, songs, cover: songs.find((n) => n.song?.cover), year: songs.reduce((y, n) => Math.max(y, n.song?.year ?? 0), 0) };
}

function gather(songs: Node[], keyOf: (n: Node) => string): [string, Node[]][] {
	const found = new Map<string, Node[]>();
	for (const n of songs) {
		const key = keyOf(n), list = found.get(key);
		if (list) list.push(n);
		else found.set(key, [n]);
	}
	return [...found];
}

/** Songs of one album: called the same, and by the same (the file says whose album it is), or else in one folder or by
 * one artist. What says no album goes by its folder. */
export function albumsOf(songs: Node[], words: Words): SongGroup[] {
	const known = new Map<string, string>();
	const keyOf = (n: Node) => {
		const s = n.song, name = plain(s?.album ?? '');
		const keys = !name ? [`in|${n.parent_id}`] : s?.album_artist ? [`${name}|by|${plain(s.album_artist)}`] : [`${name}|in|${n.parent_id}`, ...(s?.artist ? [`${name}|of|${plain(s.artist)}`] : [])];
		const key = keys.map((k) => known.get(k)).find((k) => k !== undefined) ?? keys[0];
		for (const k of keys) if (!known.has(k)) known.set(k, key);
		return key;
	};
	return gather(songs, keyOf).map(([key, list]) => {
		const artists = new Map(list.filter(songArtist).map((n) => [plain(songArtist(n)), songArtist(n)]));
		const whose = list[0].song?.album_artist || (artists.size > 1 ? words.various : ([...artists.values()][0] ?? ''));
		return group(key, songAlbum(list[0]) || words.unknownAlbum, whose, sorted(list, list[0].song?.album ? place : (n) => plain(n.name)));
	});
}

export function artistsOf(songs: Node[], words: Words): SongGroup[] {
	const name = (n: Node) => n.song?.album_artist || songArtist(n);
	return gather(songs, (n) => plain(name(n))).map(([key, list]) => group(key, name(list[0]) || words.unknownArtist, words.count(list.length), sorted(list, order.album)));
}

const withIt = (songs: Node[], song: Node) => (songs.some((n) => n.id === song.id) ? songs : [...songs, song]);

/** The album a song is in; one that is not among [songs] comes along. */
export const albumOf = (songs: Node[], song: Node, words: Words) => albumsOf(withIt(songs, song), words).find((g) => g.songs.some((n) => n.id === song.id))!;

// What stands between two who sing together. Ann is not Anna.
const together = /^(\s*[,;/&+×]|\s+(feat|ft|featuring|with|vs|x|and|ve|und|et|y|e)\b)/;
const sings = (artist: string, by: string) => !!by && artist.startsWith(by) && (artist === by || together.test(artist.slice(by.length)));

/** Everything by whoever sings a song: also what lies in an album of many, and what they sing with others. */
export function byArtist(songs: Node[], song: Node, words: Words): SongGroup {
	const by = song.song?.album_artist ?? '', name = sings(plain(songArtist(song)), plain(by)) ? by : songArtist(song), key = plain(name);
	const list = withIt(songs, song).filter((n) => plain(songArtist(n)) === key || plain(n.song?.album_artist ?? '') === key);
	return group(key, name || words.unknownArtist, words.count(list.length), sorted(list, order.album));
}

export function foldersOf(songs: Node[], words: Words): SongGroup[] {
	return gather(songs, (n) => n.parent_id ?? '').map(([key, list]) => group(key, list[0].song?.folder ?? '', words.count(list.length), sorted(list, (n) => plain(n.name))));
}

/** Albums, artists or folders in the order chosen for the songs: by name, whose they are, or the newest first. */
export function arranged(groups: SongGroup[], sort: SongSort): SongGroup[] {
	if (sort === 'new') {
		const newest = new Map(groups.map((g) => [g, g.songs.reduce((at, n) => Math.max(at, n.mtime), 0)]));
		return [...groups].sort((a, b) => newest.get(b)! - newest.get(a)!);
	}
	return sorted(groups, (g) => `${g.key ? '' : last}${sort === 'artist' ? `${plain(g.line)}\0` : ''}${plain(g.name)}`);
}

const endings: Record<string, string> = { mp3: 'MP3', flac: 'FLAC', wav: 'WAV', aif: 'AIFF', aiff: 'AIFF', opus: 'Opus', ogg: 'OGG', oga: 'OGG', m4a: 'M4A', aac: 'AAC', wma: 'WMA', amr: 'AMR', mid: 'MIDI', midi: 'MIDI' };
/** As far as the name goes, where the server did not say. */
export const soundByName = (n: Node): SongSound | undefined => ((format) => (format ? { format } : undefined))(endings[/\.([^.]+)$/.exec(n.name)?.[1].toLowerCase() ?? '']);

const colours = ['#e0607a', '#4a86e8', '#3aa889', '#e59a3f', '#8a6be0', '#c464bd', '#3f9fc4', '#93a63c'];
/** The colour of a song, an album or an artist with no picture: from its name, so always the same one. */
export function songColour(name: string): string {
	let h = 7;
	for (let i = 0; i < name.length; i++) h = (h * 31 + name.charCodeAt(i)) & 0x3fffffff;
	return colours[h % colours.length];
}

/** The list with the one at from put where to is. */
export function moved<T>(list: T[], from: number, to: number): T[] {
	const out = [...list];
	out.splice(to, 0, ...out.splice(from, 1));
	return out;
}
