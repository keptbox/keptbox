// Moves and copies the server goes on with by itself (ADR 0104). One that is over in a moment is answered at once
// and never seen here; a longer one is shown with how far it is (WorkTray), wherever one goes on the site, also
// after the page was closed and opened again, and also when it was begun on the phone.
import { ApiError, api, type Node, type Refused, type Work, type WorkAnswer } from '#lib/api.ts';
import { onFilesChanged } from '#lib/events.ts';
import { t } from '#lib/i18n/index.svelte.ts';
import { session } from '#lib/session.svelte.ts';
import { toasts } from '#lib/toast.svelte.ts';

/** What went and what did not. stopped: before its end, by the person or by the server's own end. */
export type Went = { nodes: Node[]; refused: Refused[]; stopped: boolean };

const most = 10_000; // in one request

// Those begun on this browser whose end was not said yet: said when a page is opened again, if they ended meanwhile.
const BEGUN = 'kept-works';
function begun(): string[] {
	try {
		return JSON.parse(localStorage.getItem(BEGUN) ?? '[]');
	} catch {
		return []; // no storage in this browser: the end is not said then
	}
}
function setBegun(ids: string[]) {
	try {
		if (ids.length) localStorage.setItem(BEGUN, JSON.stringify(ids.slice(-50)));
		else localStorage.removeItem(BEGUN);
	} catch {
		// as above
	}
}

class Works {
	/** What is going on now, oldest first. */
	going = $state<Work[]>([]);
	#asked = new Map<string, (a: WorkAnswer | null) => void>(); // begun on this page, which says itself how it ended
	#timer: ReturnType<typeof setTimeout> | undefined;
	#looking = false;

	/** Moves or copies these into a folder and answers when that is over, however long it takes. */
	async run(kind: 'move' | 'copy', list: Node[], folder: string): Promise<Went> {
		const out: Went = { nodes: [], refused: [], stopped: false };
		for (let i = 0; i < list.length && !out.stopped; i += most) {
			let a = await api.startWork(kind, list.slice(i, i + most), folder);
			if (a.work) {
				const id = a.work.id;
				setBegun([...begun(), id]);
				const over = new Promise<WorkAnswer | null>((done) => this.#asked.set(id, done));
				this.going = [...this.going.filter((w) => w.id !== id), a.work];
				this.#again();
				const end = await over;
				if (!end) {
					toasts.warning(t('Not finished: the server was started again. What had not gone yet is where it was.'));
					return { ...out, stopped: true };
				}
				a = end;
			}
			out.nodes.push(...(a.moved ?? a.copied ?? []));
			out.refused.push(...(a.refused ?? []).map((r) => ({ ...r, message: t(r.message) })));
			if (a.work?.state === 'failed') throw new ApiError(500, a.work.code ?? 'internal', t(a.work.message ?? ''));
			if (a.work?.state === 'stopped') {
				out.stopped = true;
				toasts.warning(kind === 'move' ? t('Stopped: {n} of {total} moved. The rest is where it was.', { n: out.nodes.length, total: list.length }) : t('Stopped: {n} of {total} copied.', { n: out.nodes.length, total: list.length }));
			}
		}
		return out;
	}

	async stop(w: Work) {
		try {
			await api.stopWork(w.id);
		} catch (e) {
			if (!(e instanceof ApiError && e.status === 404)) toasts.error(e); // over meanwhile
		}
		this.look();
	}

	#again(ms = 700) {
		clearTimeout(this.#timer);
		this.#timer = setTimeout(() => this.look(), ms);
	}

	/** Asks how far it all is, and says of each that is over how it ended. */
	async look() {
		if (this.#looking) return;
		this.#looking = true;
		const before = this.going; // what begins while the server answers is not in the answer yet
		try {
			const all = await api.works();
			for (const w of before) {
				const now = all.find((x) => x.id === w.id);
				if (now?.state === 'running') continue;
				await this.#over(w.id, now); // unreachable just then: it stays here, and is asked for again
				this.going = this.going.filter((x) => x.id !== w.id);
			}
			for (const id of begun()) {
				const now = all.find((x) => x.id === id);
				if (!this.#asked.has(id) && now?.state !== 'running') await this.#over(id, now);
			}
			const since = this.going.filter((w) => !before.includes(w) && !all.some((x) => x.id === w.id));
			this.going = [...all.filter((w) => w.state === 'running'), ...since];
		} catch {
			// Unreachable for a moment: asked again below, and what was going on stays as it was last seen.
		} finally {
			this.#looking = false;
			if (this.going.length && session.me) this.#again(1000);
		}
	}

	async #over(id: string, w?: Work) {
		const mine = this.#asked.get(id);
		if (!mine) setBegun(begun().filter((x) => x !== id));
		if (mine) {
			const a = w ? await api.workOver(id) : null; // gone without an end: the server was started again
			this.#asked.delete(id);
			setBegun(begun().filter((x) => x !== id));
			return mine(a);
		}
		// Begun on another page or device, or on this one before it was opened again.
		if (w?.state === 'done' && w.kind === 'arrange' && w.went) toasts.success(w.went === 1 ? t('1 photo is in its new folder') : t('{n} photos are in their new folders', { n: w.went.toLocaleString() }));
		else if (w?.state === 'done' && w.went === 1) toasts.success(w.kind === 'move' ? t('Moved 1 item') : t('Copied 1 item'));
		else if (w?.state === 'done' && w.went) toasts.success(w.kind === 'move' ? t('Moved {n} items', { n: w.went }) : t('Copied {n} items', { n: w.went }));
		if (w?.state === 'failed') toasts.error(t(w.message ?? ''));
	}

	clear() {
		clearTimeout(this.#timer);
		this.going = [];
		this.#asked.clear();
		setBegun([]);
	}
}
export const works = new Works();
session.onLeave(() => works.clear());

/** Looks for what goes on, now and as files change; for the page around all others. */
export function watchWorks(): () => void {
	works.look();
	return onFilesChanged(() => {
		if (!works.going.length) works.look();
	});
}
