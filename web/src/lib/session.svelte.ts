import { api, type Me } from './api.ts';
import { disconnectEvents } from './events.ts';
import { endSession, nothingOwed } from './page-key.ts';
import { textDrafts } from './text-drafts.ts';

class Session {
	#me = $state<Me | null>(null);
	#left: ((account: string) => void)[] = [];
	// The other tabs of this browser. They share one sign-in: who leaves in one leaves in all of them.
	#tabs = typeof window === 'undefined' || !('BroadcastChannel' in window) ? null : new BroadcastChannel('keptbox-account');
	#taken: () => void = () => {};

	constructor() {
		this.#tabs?.addEventListener('message', (e) => {
			const before = this.#me?.user.id;
			if (!before || e.data === before) return;
			disconnectEvents();
			this.me = null;
			if (!e.data) textDrafts.clear(before); // signed out by the person, who was asked about them there
			this.#taken();
		});
	}

	/** Runs f when the person here signed out in another tab, or someone else signed in there. */
	onTaken(f: () => void) {
		this.#taken = f;
	}

	/** Who is signed in. When that person signs out, or another signs in in the same tab, what is kept in
	 * this tab for them goes: their vault's keys and what it decrypted first of all (K1779, audit A1). */
	get me(): Me | null {
		return this.#me;
	}
	set me(next: Me | null) {
		const before = this.#me?.user.id;
		this.#me = next;
		if (before && before !== next?.user.id) for (const f of this.#left) f(before);
		// Text drafts outlive a session that only ran out (a 401 sets me to null): the same person signs in
		// again and finds them. They go when that person signs out (logout), or when someone else signs in
		// here, even after a reload (2026-12-20).
		if (next) textDrafts.clearOthers(next.user.id);
		if (next && next.user.id !== before) nothingOwed();
		if (next && next.user.id !== before) this.#tabs?.postMessage(next.user.id);
	}

	/** Runs f whenever the person signed in here signs out or another takes their place. */
	onLeave(f: (account: string) => void) {
		this.#left.push(f);
	}

	async load() {
		return (this.me = await api.me());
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
		const account = this.#me?.user.id;
		try {
			await endSession();
		} finally {
			if (account) textDrafts.clear(account); // the person was asked first (Topbar)
			disconnectEvents();
			this.me = null;
			this.#tabs?.postMessage('');
		}
	}
}

export const session = new Session();

