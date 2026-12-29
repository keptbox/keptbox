import type { VaultFile } from './session.svelte.ts';

/** A folder is an empty sealed file of this type; each item's meta names its folder as a path. */
export const FOLDER_TYPE = 'application/x-keptbox-folder';

export const pathOf = (f: { folder?: string; name: string }) => (f.folder ? `${f.folder}/${f.name}` : f.name);

// No id on the server has a colon.
const IMPLIED = 'folder:';
/** A folder nothing says but the files in it: there is no item of it on the server, and none is asked for. */
export const isImplied = (f: { id: string }) => f.id.startsWith(IMPLIED);

/**
 * What is in the vault as it is shown: with every folder a file says it is in, and each folder once.
 *
 * A folder is an item of its own, made beside its files, and can be missing: the vault was locked, or the page closed,
 * while it was being made. Its files were there and nobody saw them (issue #5). Made by two devices in one moment it is
 * there twice, and whoever deletes the one too many deletes what is in both, for good. The one with the smallest id counts,
 * so that every device keeps the same; `spare` are the others. The same as withFolders in the app's vault.dart.
 */
export function withFolders(items: VaultFile[]): { all: VaultFile[]; spare: VaultFile[] } {
	const found = items.map((f) => (/^\/|\/$|\/\//.test(f.folder ?? '') ? { ...f, folder: f.folder!.split('/').filter(Boolean).join('/') } : f));
	const real = new Map<string, VaultFile>();
	const spare: VaultFile[] = [];
	for (const f of found) {
		if (f.type !== FOLDER_TYPE) continue;
		const path = pathOf(f);
		const had = real.get(path);
		if (!had) real.set(path, f);
		else {
			real.set(path, f.id < had.id ? f : had);
			spare.push(f.id < had.id ? had : f);
		}
	}
	const implied = new Map<string, number>(); // with the newest date in it
	for (const f of found) {
		for (let path = f.folder ?? ''; path; path = path.slice(0, Math.max(0, path.lastIndexOf('/')))) {
			if (!real.has(path)) implied.set(path, Math.max(implied.get(path) ?? 0, f.mtime));
		}
	}
	const extra = new Set(spare.map((f) => f.id));
	const all = found.filter((f) => !extra.has(f.id));
	for (const [path, mtime] of implied) {
		const cut = path.lastIndexOf('/');
		all.push({ id: IMPLIED + path, rev: 0, sealed_size: 0, file_id: '', name: path.slice(cut + 1), type: FOLDER_TYPE, size: 0, mtime, ...(cut > 0 ? { folder: path.slice(0, cut) } : {}) });
	}
	return { all, spare };
}
