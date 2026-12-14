import { MediaQuery } from 'svelte/reactivity';

export type Theme = 'system' | 'light' | 'dark';

const KEY = 'kept-theme';

function load(): Theme {
	try {
		const t = localStorage.getItem(KEY);
		if (t === 'light' || t === 'dark') return t;
	} catch {}
	return 'system';
}

// Three families of eight (K910). 'blue', the first one, is no longer offered: one stored means not chosen.
export const accents = [
	{ id: 'blue', label: 'Blue' },
	{ id: 'a-blue', label: 'Blue' },
	{ id: 'a-indigo', label: 'Indigo' },
	{ id: 'a-violet', label: 'Violet' },
	{ id: 'a-teal', label: 'Teal' },
	{ id: 'a-green', label: 'Green' },
	{ id: 'a-orange', label: 'Orange' },
	{ id: 'a-rose', label: 'Rose' },
	{ id: 'a-graphite', label: 'Graphite' },
	{ id: 'b-blue', label: 'Blue' },
	{ id: 'b-indigo', label: 'Indigo' },
	{ id: 'b-violet', label: 'Violet' },
	{ id: 'b-teal', label: 'Teal' },
	{ id: 'b-green', label: 'Green' },
	{ id: 'b-orange', label: 'Orange' },
	{ id: 'b-rose', label: 'Rose' },
	{ id: 'b-graphite', label: 'Graphite' },
	{ id: 'c-blue', label: 'Blue' },
	{ id: 'c-indigo', label: 'Indigo' },
	{ id: 'c-violet', label: 'Violet' },
	{ id: 'c-teal', label: 'Teal' },
	{ id: 'c-green', label: 'Green' },
	{ id: 'c-orange', label: 'Orange' },
	{ id: 'c-rose', label: 'Rose' },
	{ id: 'c-graphite', label: 'Graphite' }
] as const;
export const accentFamilies = [
	{ label: 'Deep and clean', accents: ['a-blue', 'a-indigo', 'a-violet', 'a-teal', 'a-green', 'a-orange', 'a-rose', 'a-graphite'] },
	{ label: 'Vivid', accents: ['b-blue', 'b-indigo', 'b-violet', 'b-teal', 'b-green', 'b-orange', 'b-rose', 'b-graphite'] },
	{ label: 'Balanced', accents: ['c-blue', 'c-indigo', 'c-violet', 'c-teal', 'c-green', 'c-orange', 'c-rose', 'c-graphite'] },
] as const;
// The earlier accents, drawn and chosen as their nearest in the balanced family. 'blue' was the default
// before the families: one stored is "not chosen".
const legacy: Record<string, string> = {"plum": "c-violet", "ember": "c-orange", "graphite": "c-graphite", "indigo": "c-indigo", "teal": "c-teal", "green": "c-green", "rose": "c-rose"};
export type Accent = (typeof accents)[number]['id'];

const ACCENT_KEY = 'kept-accent';

// null: not chosen. Then app.css's own ground colour shows: the balanced blue in the light, the vivid one in
// the dark (2026-12-14, the owner).
function loadAccent(): Accent | null {
	try {
		const kept = localStorage.getItem(ACCENT_KEY) ?? '';
		return accents.find((a) => a.id !== 'blue' && a.id === (legacy[kept] ?? kept))?.id ?? null;
	} catch {
		return null;
	}
}

const darkSystem = new MediaQuery('(prefers-color-scheme: dark)', false);

class ThemeState {
	current = $state<Theme>(load());
	chosen = $state<Accent | null>(loadAccent());

	/** The accent on screen: the one chosen, or the blue the ground shows when none is. */
	get accent(): Accent {
		if (this.chosen) return this.chosen;
		const dark = this.current === 'dark' || (this.current === 'system' && darkSystem.current);
		return dark ? 'b-blue' : 'c-blue';
	}

	setAccent(a: Accent) {
		// Chosen is chosen, even the blue the ground would show anyway: it then stays when the theme changes.
		this.chosen = a;
		document.documentElement.dataset.accent = a;
		try {
			localStorage.setItem(ACCENT_KEY, a);
		} catch {}
	}

	set(t: Theme) {
		this.current = t;
		const root = document.documentElement;
		if (t === 'system') delete root.dataset.theme;
		else root.dataset.theme = t;
		try {
			if (t === 'system') localStorage.removeItem(KEY);
			else localStorage.setItem(KEY, t);
		} catch {}
	}
}

export const theme = new ThemeState();
