// 3D models that a browser can draw (ADR 0111), and what lies beside one: a .gltf names its shapes and pictures, an .obj its colours.

export type ModelKind = 'glb' | 'gltf' | 'obj' | 'stl';

export function modelKind(name: string): ModelKind | null {
	return (/\.(glb|gltf|obj|stl)$/i.exec(name)?.[1].toLowerCase() as ModelKind | undefined) ?? null;
}

/** A .blend is drawn by Blender only: what is shown is the small picture that Blender saved in it. */
export const isBlend = (name: string) => /\.blend$/i.test(name);

export type Beside = { size: number; read: () => Promise<ArrayBuffer> };
/** Finds a file by the way to it from the model's folder, as the model says it. */
export type FindBeside = (path: string) => Promise<Beside | null>;

type Entry = { id: string; name: string; kind: 'file' | 'dir'; size: number };

/** The way as names, or null where it does not lead to a file below the model's folder: an address on the web, a way up, a whole
 * path on the computer that made it. Nothing but the names of files is ever taken from a model. */
function wayTo(path: string): string[] | null {
	if (/^[a-z][a-z0-9+.-]*:|^[/\\]/i.test(path)) return null;
	const names = path.split(/[/\\]/).filter((n) => n && n !== '.');
	return names.length && !names.includes('..') ? names : null;
}

/** Windows does not tell capitals apart, and a Mac writes ü as two signs. */
const alike = (name: string) => name.normalize('NFC').toLowerCase();

/** Looks for files below a folder, each folder listed once. What is not where the model says is looked for in the model's own
 * folder by its name: models often name the folders of the computer they were made on. */
export function lookBeside(folder: string, list: (folder: string) => Promise<Entry[]>, read: (id: string) => Promise<ArrayBuffer>): FindBeside {
	const lists = new Map<string, Promise<Entry[]>>();
	const within = async (at: string, names: string[]): Promise<Entry | null> => {
		if (!lists.has(at)) lists.set(at, list(at));
		const kind = names.length === 1 ? 'file' : 'dir', all = (await lists.get(at)!).filter((e) => e.kind === kind);
		const found = all.find((e) => e.name === names[0]) ?? all.find((e) => alike(e.name) === alike(names[0]));
		return !found || kind === 'file' ? (found ?? null) : within(found.id, names.slice(1));
	};
	return async (path) => {
		const way = wayTo(path), name = path.split(/[/\\]/).pop();
		if (/^(https?|data|blob):/i.test(path) || !name) return null;
		const found = (way && (await within(folder, way))) ?? (await within(folder, [name]));
		return found && { size: found.size, read: () => read(found.id) };
	};
}
