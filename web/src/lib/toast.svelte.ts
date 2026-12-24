import { session } from '#lib/session.svelte.ts';

// action: a button in it, such as Undo after a delete (K1736).
export type Toast = { id: number; message: string; kind: 'success' | 'info' | 'warning' | 'error'; action?: { label: string; run: () => void } };

let next = 1;
const most = 3; // more would cover the page

class Toasts {
	items = $state<Toast[]>([]);

	/** ms 0: until it is dismissed, by the id this answers. */
	show(message: string, kind: Toast['kind'] = 'info', ms = 4500, action?: Toast['action']): number {
		const id = next++;
		this.items = [...this.items.filter((x) => x.message !== message), { id, message, kind, action }].slice(-most);
		if (ms) setTimeout(() => this.dismiss(id), ms);
		return id;
	}

	// Done, with a way back for a while: the button runs undo and the message goes (K1736, K1737).
	undoable(message: string, label: string, undo: () => void): number {
		return this.show(message, 'success', 9000, { label, run: undo });
	}

	success(message: string) {
		this.show(message, 'success');
	}

	warning(message: string) {
		this.show(message, 'warning', 6000);
	}

	error(e: unknown) {
		this.show(e instanceof Error ? e.message : String(e), 'error', 7000);
	}

	dismiss(id: number) {
		this.items = this.items.filter((t) => t.id !== id);
	}
}

export const toasts = new Toasts();
session.onLeave(() => (toasts.items = [])); // they name files, and an Undo is that person's
