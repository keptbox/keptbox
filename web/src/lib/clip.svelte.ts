import type { Node } from '#lib/api.ts';
import { session } from '#lib/session.svelte.ts';

// What Ctrl+C or Ctrl+X took, and how to take back the last thing done. Kept here, not in a page,
// because the point of it is going to another folder.
export const clip: { items: Node[]; cut: boolean; undo: (() => Promise<void>) | null } = { items: [], cut: false, undo: null };
session.onLeave(() => Object.assign(clip, { items: [], cut: false, undo: null }));
