import type { Node } from '#lib/api.ts';

/** Files chosen in My files, waiting for the vault to open. Apart from the vault's own code, which My files does not load. */
export const incoming: { files: Node[] } = { files: [] };
