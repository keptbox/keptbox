import { getContext, setContext } from 'svelte';

// Settings on a wide screen (K818): a section opens in the page's right column instead of over it. The
// page says so through this context; a section asks it whether to be a pane or a modal.
const KEY = Symbol('settings-pane');
export type Pane = { readonly on: boolean };

export function providePane(pane: Pane) {
	setContext(KEY, pane);
}

export function inPane(): boolean {
	return getContext<Pane | undefined>(KEY)?.on ?? false;
}
