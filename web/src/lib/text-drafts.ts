const prefix = 'kept-note-draft:';

export type TextDraft = { name: string; text: string; rev?: number };

function matches(key: string, account: string) {
	return key.startsWith(prefix + JSON.stringify([account]).slice(0, -1) + ',');
}

export const textDrafts = {
	key(account: string, id: string, existing: boolean) {
		return prefix + JSON.stringify([account, id, existing ? 'file' : 'new']);
	},
	read(key: string) {
		let current: string | null;
		try { current = localStorage.getItem(key); }
		catch (error) {
			const legacy = sessionStorage.getItem(key);
			if (legacy !== null) return legacy;
			throw error;
		}
		if (current !== null) return current;

		// Recover drafts from the previous editor while their original tab is open.
		let legacy: string | null;
		try { legacy = sessionStorage.getItem(key); }
		catch { return null; }
		if (legacy !== null) {
			try {
				localStorage.setItem(key, legacy);
				sessionStorage.removeItem(key);
			}
			catch {} // The old copy is still available if migration failed.
		}
		return legacy;
	},
	write(key: string, draft: TextDraft) {
		const raw = JSON.stringify(draft);
		localStorage.setItem(key, raw);
		try { sessionStorage.removeItem(key); } catch {}
		return raw;
	},
	remove(key: string, expected: string) {
		let removed = false;
		try {
			if (localStorage.getItem(key) === expected) {
				localStorage.removeItem(key);
				removed = true;
			}
		} finally {
			if (removed || sessionStorage.getItem(key) === expected) sessionStorage.removeItem(key);
		}
	},
	has(account: string) {
		return ['localStorage', 'sessionStorage'].some((name) => {
			try { return Object.keys(window[name as 'localStorage' | 'sessionStorage']).some((key) => matches(key, account)); }
			catch { return false; }
		});
	},
	/** Removes every account's drafts but this one's: someone else signed in in this browser. */
	clearOthers(account: string) {
		for (const storage of ['localStorage', 'sessionStorage'] as const) {
			try {
				const store = window[storage];
				for (const key of Object.keys(store)) if (key.startsWith(prefix) && !matches(key, account)) store.removeItem(key);
			} catch {}
		}
	},
	clear(account: string) {
		for (const storage of ['localStorage', 'sessionStorage'] as const) {
			try {
				const store = window[storage];
				for (const key of Object.keys(store)) if (matches(key, account)) store.removeItem(key);
			} catch {}
		}
	}
};
