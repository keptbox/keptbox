import { usualFirsts, type Firsts, type SortKey } from '#lib/sort.ts';

export type ViewMode = 'list' | 'large' | 'grid' | 'compact'; // large: a list with pictures you can make out; compact: Google Drive's, folders as chips over the files' tiles (K1134)
// One gradient, the gentle one (K910); 'shaded' stored before is read as it.
export const folderLooks = ['two-tone', 'soft', 'outline', 'filled', 'gradient'] as const;
export type FolderLook = (typeof folderLooks)[number];
/** What is on a file's page: a few letters, or a symbol of its type (the owner, 2026-12-29). */
export const fileLooks = ['letters', 'symbols'] as const;
export type FileLook = (typeof fileLooks)[number];

function read(key: string): string | null {
	try {
		return localStorage.getItem(key);
	} catch {
		return null;
	}
}

function write(key: string, value: string) {
	try {
		localStorage.setItem(key, value);
	} catch {}
}

const sortKeys: SortKey[] = ['name', 'size', 'date', 'type'];

/** The Photos page's tile sizes, in rem: small to large (K1129). */
export type PhotoLevel = 'day' | 'month' | 'year';
export const PHOTO_SIZES = [5, 7.5, 11, 16];

export const SIDE_MIN = 240;
export const SIDE_MAX = 360;

/** How files are shown, remembered per browser; compact until something else is chosen (2026-12-14, the owner).
 * columns 0 means as many as fit. */
class FileView {
	mode = $state<ViewMode>((['list', 'large', 'grid'] as const).find((m) => m === read('kept-view')) ?? 'compact');
	columns = $state(Number(read('kept-grid-columns')) || 0);
	sortKey = $state<SortKey>(sortKeys.find((k) => k === read('kept-sort-key')) ?? 'name');
	sortDescending = $state(read('kept-sort-descending') === 'true');
	// What comes first, ticked together (K1742): folders, by default.
	firsts = $state<Firsts>(((): Firsts => {
		try {
			return { ...usualFirsts, ...JSON.parse(read('kept-sort-firsts') ?? '{}') };
		} catch {
			return usualFirsts;
		}
	})());
	// On the Photos and Videos pages: names are under the pictures only when asked for, and the
	// photos of this date in earlier years can be put away.
	mediaNames = $state(read('kept-media-names') === 'on');
	memories = $state(read('kept-memories') !== 'off');
	// The Photos page's tile size, as the app's pinch chooses it (K1129): an index into PHOTO_SIZES.
	photoSize = $state(Math.min(PHOTO_SIZES.length - 1, Math.max(0, Number(read('kept-photo-size') ?? 1) || 0)));
	// Photos by day, or as one grid with no headings, by date, size or type (K1735).
	photoLayout = $state<'days' | 'grid'>(read('kept-photo-layout') === 'grid' ? 'grid' : 'days');
	// How they are put together there, as the app's bar does it (the owner, 2026-12-23): on every page of photos.
	photoLevel = $state<PhotoLevel>((['month', 'year'] as const).find((l) => l === read('kept-photo-level')) ?? 'day');
	photoSort = $state<'date' | 'size' | 'type'>((['size', 'type'] as const).find((k) => k === read('kept-photo-sort')) ?? 'date');
	photoAscending = $state(read('kept-photo-ascending') === 'true');
	// How a folder's icon is drawn (K606): two-tone unless chosen otherwise.
	folderLook = $state<FolderLook>(folderLooks.find((l) => l === (read('kept-folder-look') === 'shaded' ? 'gradient' : read('kept-folder-look'))) ?? 'two-tone');
	// Letters unless chosen otherwise: people know their files by them.
	fileLook = $state<FileLook>(fileLooks.find((l) => l === read('kept-file-look')) ?? 'letters');
	// The side menu's width, dragged by its edge: from its own up to half as wide again (K607).
	sideWidth = $state(Math.min(SIDE_MAX, Math.max(SIDE_MIN, Number(read('kept-side-width')) || SIDE_MIN)));

	// Names beginning with a dot, hidden in a folder as a computer's file manager hides them, until
	// chosen from the folder's ⋮ (the owner, 2026-12-09).
	hiddenShown = $state(read('kept-hidden-shown') === 'on');

	// The disks as folders of My files, and under it in the side menu, once chosen from My files' ⋮ (ADR 0137): places
	// of their own until then. The side menu's list of them there folds away.
	disksInside = $state(read('kept-disks-inside') === 'on');
	disksFolded = $state(read('kept-disks-folded') === 'on');

	setDisksInside(on: boolean) {
		this.disksInside = on;
		write('kept-disks-inside', on ? 'on' : 'off');
	}

	setDisksFolded(on: boolean) {
		this.disksFolded = on;
		write('kept-disks-folded', on ? 'on' : 'off');
	}

	setHiddenShown(on: boolean) {
		this.hiddenShown = on;
		write('kept-hidden-shown', on ? 'on' : 'off');
	}

	// The kinds' lists and Photos as the folders: hidden ones only when shown; search finds them all
	// (the owner, 2026-12-09).
	get listFilter(): { no_hidden?: 1 } {
		return this.hiddenShown ? {} : { no_hidden: 1 };
	}

	setSideWidth(px: number) {
		this.sideWidth = Math.round(Math.min(SIDE_MAX, Math.max(SIDE_MIN, px)));
		write('kept-side-width', String(this.sideWidth));
	}

	setMediaNames(on: boolean) {
		this.mediaNames = on;
		write('kept-media-names', on ? 'on' : 'off');
	}

	setFolderLook(look: FolderLook) {
		this.folderLook = look;
		write('kept-folder-look', look);
	}

	setFileLook(look: FileLook) {
		this.fileLook = look;
		write('kept-file-look', look);
	}

	setPhotoSize(i: number) {
		this.photoSize = Math.min(PHOTO_SIZES.length - 1, Math.max(0, i));
		write('kept-photo-size', String(this.photoSize));
	}

	setFirst(which: keyof Firsts, on: boolean) {
		this.firsts = { ...this.firsts, [which]: on };
		write('kept-sort-firsts', JSON.stringify(this.firsts));
	}

	setPhotoLayout(layout: 'days' | 'grid') {
		this.photoLayout = layout;
		write('kept-photo-layout', layout);
	}

	setPhotoLevel(level: PhotoLevel) {
		this.photoLevel = level;
		write('kept-photo-level', level);
	}

	setPhotoSort(key: 'date' | 'size' | 'type', ascending = this.photoAscending) {
		this.photoSort = key;
		this.photoAscending = ascending;
		write('kept-photo-sort', key);
		write('kept-photo-ascending', String(ascending));
	}

	setMemories(on: boolean) {
		this.memories = on;
		write('kept-memories', on ? 'on' : 'off');
	}

	setMode(m: ViewMode) {
		this.mode = m;
		write('kept-view', m);
	}

	setColumns(n: number) {
		this.columns = n;
		write('kept-grid-columns', String(n));
	}

	setSort(key: SortKey, descending: boolean) {
		this.sortKey = key;
		this.sortDescending = descending;
		write('kept-sort-key', key);
		write('kept-sort-descending', String(descending));
	}
}

export const fileView = new FileView();
