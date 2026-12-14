// The web app's languages. English is the source: a message's key is its
// English text, so a missing translation simply shows English. The catalogues are
// plain JSON, for people who translate (ADR 0051): en.json lists every text, kept by
// tools/i18n/texts.py and checked by e2e/i18n.spec.ts.

export const languages = [
	{ id: 'en', label: 'English' },
	{ id: 'tr', label: 'Türkçe' },
	{ id: 'es', label: 'Español' },
	{ id: 'de', label: 'Deutsch' },
	{ id: 'fr', label: 'Français' },
	{ id: 'pt', label: 'Português' },
	{ id: 'zh', label: '简体中文' },
	{ id: 'ja', label: '日本語' },
	{ id: 'ru', label: 'Русский' },
	{ id: 'ar', label: 'العربية' }
] as const;
export type Language = (typeof languages)[number]['id'];

type Messages = Record<string, string>;
const KEY = 'kept-language';
const rightToLeft = new Set<string>(['ar']);

const catalogues = import.meta.glob<{ default: Messages }>(['./[a-z][a-z].json', '!./en.json']);

function known(id: string | null | undefined): Language | undefined {
	return languages.find((l) => l.id === id)?.id;
}

function detect(): Language {
	try {
		const saved = known(localStorage.getItem(KEY));
		if (saved) return saved;
	} catch {}
	for (const tag of navigator.languages ?? []) {
		const found = known(tag.slice(0, 2).toLowerCase());
		if (found) return found;
	}
	return 'en';
}

class Locale {
	current = $state<Language>('en');
	messages = $state.raw<Messages>({});

	/** Loads a language's catalogue, then shows it. */
	async use(id: Language) {
		const messages = id === 'en' ? {} : (await catalogues[`./${id}.json`]()).default;
		this.current = id;
		this.messages = messages;
		document.documentElement.lang = id;
		document.documentElement.dir = rightToLeft.has(id) ? 'rtl' : 'ltr';
	}

	/** Remembers a choice. Reloads, so that text already on the page changes too. */
	choose(id: Language) {
		try {
			localStorage.setItem(KEY, id);
		} catch {}
		location.reload();
	}

	start() {
		return this.use(detect());
	}
}

export const locale = new Locale();

/** The text in the current language. {name} is replaced by vars.name. */
export function t(text: string, vars?: Record<string, string | number>): string {
	const out = locale.messages[text] || text;
	return vars ? out.replace(/\{(\w+)\}/g, (all, name) => String(vars[name] ?? all)) : out;
}

/** Marks a text for translation where it is defined; t() shows it later. */
export const message = (text: string) => text;
