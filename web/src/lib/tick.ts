import { toasts } from '#lib/toast.svelte.ts';

/** A box is ticked and the server told. When that did not come about, it is said and the box shows again what holds: a tick is the
 *  browser's own, and stayed as it was pressed while the server had it the other way. [work] answers false for "not after all". */
export async function ticked(e: Event & { currentTarget: HTMLInputElement }, work: (on: boolean) => Promise<unknown>) {
	const box = e.currentTarget, on = box.checked;
	try {
		if ((await work(on)) !== false) return;
	} catch (why) {
		toasts.error(why);
	}
	box.checked = !on;
}
