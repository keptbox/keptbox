import type { Node } from '#lib/api.ts';

export type SortKey = 'name' | 'size' | 'date' | 'type';

const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' });

function extension(name: string): string {
	const dot = name.lastIndexOf('.');
	return dot > 0 ? name.slice(dot + 1).toLowerCase() : '';
}

/** What comes first whatever the order, ticked together as in the app (K1742). */
export type Firsts = { folders: boolean; favorites: boolean; shared: boolean; disks: boolean };
export const usualFirsts: Firsts = { folders: true, favorites: false, shared: false, disks: true };

/** Sorted copy, what is chosen to come first (folders, by default) first whatever the order. dateOf
 *  replaces the file's own date. */
export function sortNodes(list: Node[], key: SortKey, descending: boolean, dateOf: (n: Node) => number = (n) => n.mtime, firsts: Firsts = usualFirsts, sizes: Record<string, number> = {}): Node[] {
	const compare: Record<SortKey, (a: Node, b: Node) => number> = {
		name: () => 0,
		size: (a, b) => (sizes[a.id] ?? a.size) - (sizes[b.id] ?? b.size),
		date: (a, b) => dateOf(a) - dateOf(b),
		type: (a, b) => collator.compare(extension(a.name), extension(b.name))
	};
	const sign = descending ? -1 : 1;
	// The disks shown among the folders of My files (ADR 0137) above all of them.
	const first = (n: Node) => (firsts.disks && n.disk !== undefined ? 0 : 8) + (firsts.favorites && n.favorite ? 0 : 4) + (firsts.shared && n.shared_by ? 0 : 2) + (firsts.folders && n.kind === 'dir' ? 0 : 1);
	return [...list].sort((a, b) => {
		if (first(a) !== first(b)) return first(a) - first(b);
		return sign * (compare[key](a, b) || collator.compare(a.name, b.name));
	});
}

const words = (s: string) => new Set(s.split(' '));

// The same lists as Category in server/internal/drive/report.go.
const byExtension: [string, Set<string>][] = [
	['images', words('jpg jpeg png gif webp avif heic heif bmp tif tiff svg ico psd raw dng cr2 nef arw')],
	['videos', words('mp4 m4v mkv mov webm avi wmv flv mpg mpeg 3gp')],
	['audio', words('mp3 flac wav ogg oga m4a aac wma opus mid midi')],
	['documents', words('pdf doc docx odt rtf txt md pages xls xlsx ods csv tsv numbers ppt pptx odp epub mobi azw3 fb2 djvu')],
	['archives', words('zip rar 7z tar gz tgz bz2 xz zst lz4 cab')]
];

/** What kind of file this is: a kind from fileTypes in nav.ts, or 'other'. */
export function categoryOf(n: Node): string {
	const ext = extension(n.name);
	for (const [category, list] of byExtension) if (list.has(ext)) return category;
	const mime = n.mime ?? '';
	if (mime.startsWith('image/')) return 'images';
	if (mime.startsWith('video/')) return 'videos';
	if (mime.startsWith('audio/')) return 'audio';
	if (mime.startsWith('text/') || mime === 'application/pdf') return 'documents';
	return 'other';
}
