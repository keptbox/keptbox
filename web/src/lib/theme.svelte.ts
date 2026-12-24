export type Theme = 'system' | 'light' | 'dark';

const KEY = 'kept-theme';

function load(): Theme {
	try {
		const t = localStorage.getItem(KEY);
		if (t === 'light' || t === 'dark') return t;
	} catch {}
	return 'system';
}

// Apple's system colours, the owner's choice from three systems side by side (2026-12-21; until then three
// families of eight, K910). The same as the app's (theme.dart, accentChoices).
export const accents = [
	{ id: 'i-blue', label: 'Blue' },
	{ id: 'i-indigo', label: 'Indigo' },
	{ id: 'i-purple', label: 'Violet' },
	{ id: 'i-cyan', label: 'Teal' },
	{ id: 'i-green', label: 'Green' },
	{ id: 'i-yellow', label: 'Yellow' },
	{ id: 'i-orange', label: 'Orange' },
	{ id: 'i-pink', label: 'Rose' },
	{ id: 'i-gray', label: 'Graphite' }
] as const;
// Every earlier accent, drawn and chosen as its nearest. app.html has the same rule, for the first paint.
export function nearestAccent(kept: string): string {
	const m = /^(?:[abc]-)?(blue|indigo|violet|plum|teal|green|orange|ember|rose|graphite)$/.exec(kept);
	if (!m) return kept;
	if (kept === 'a-orange' || kept === 'c-orange') return 'i-yellow'; // the owner's yellow had the orange's place
	return { blue: 'i-blue', indigo: 'i-indigo', violet: 'i-purple', plum: 'i-purple', teal: 'i-cyan', green: 'i-green', orange: 'i-orange', ember: 'i-orange', rose: 'i-pink', graphite: 'i-gray' }[m[1]]!;
}
export type Accent = (typeof accents)[number]['id'];

const ACCENT_KEY = 'kept-accent';
const FOLDER_KEY = 'kept-folder-colour';

// null: not chosen. Then app.css's own ground colour shows: the blue. An old stored 'blue' is "not chosen" too.
function loadAccent(): Accent | null {
	try {
		const kept = localStorage.getItem(ACCENT_KEY) ?? '';
		return kept === 'blue' ? null : (accents.find((a) => a.id === nearestAccent(kept))?.id ?? null);
	} catch {
		return null;
	}
}

// The folders' own colour, apart from the accent: yellow unless chosen (the owner, 2026-12-21). app.html sets it
// for the first paint.
function loadFolders(): Accent {
	try {
		return accents.find((a) => a.id === localStorage.getItem(FOLDER_KEY))?.id ?? 'i-yellow';
	} catch {
		return 'i-yellow';
	}
}

class ThemeState {
	current = $state<Theme>(load());
	chosen = $state<Accent | null>(loadAccent());
	folders = $state<Accent>(loadFolders());

	/** The accent on screen: the one chosen, or the blue the ground shows when none is. */
	get accent(): Accent {
		return this.chosen ?? 'i-blue';
	}

	setAccent(a: Accent) {
		// Chosen is chosen, even the blue the ground would show anyway: it then stays when the theme changes.
		this.chosen = a;
		document.documentElement.dataset.accent = a;
		try {
			localStorage.setItem(ACCENT_KEY, a);
		} catch {}
	}

	setFolders(a: Accent) {
		this.folders = a;
		document.documentElement.dataset.folders = a;
		try {
			localStorage.setItem(FOLDER_KEY, a);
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
