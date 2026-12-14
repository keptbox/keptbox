import { api, type Me } from './api.ts';
import { disconnectEvents } from './events.ts';

class Session {
	#me = $state<Me | null>(null);
	#left: (() => void)[] = [];

	/** Who is signed in. When that person signs out, or another signs in in the same tab, what is kept in
	 * this tab for them goes: their vault's keys and what it decrypted first of all (K1779, audit A1). */
	get me(): Me | null {
		return this.#me;
	}
	set me(next: Me | null) {
		const before = this.#me?.user.id;
		this.#me = next;
		if (before && before !== next?.user.id) for (const f of this.#left) f();
	}

	/** Runs f whenever the person signed in here signs out or another takes their place. */
	onLeave(f: () => void) {
		this.#left.push(f);
	}

	async load() {
		this.me = await api.me();
		return this.me;
	}

	set(me: Me) {
		this.me = me;
	}

	/** Refreshes storage figures quietly (after uploads, deletions...). */
	async refresh() {
		try {
			if (this.me) this.me = await api.me();
		} catch {}
	}

	async logout() {
		try {
			await api.logout();
		} finally {
			disconnectEvents();
			this.me = null;
		}
	}
}

export const session = new Session();
