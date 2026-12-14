// New versions, for administrators (ADR 0049): what the strip at the top and the admin page show, and
// "Update now". One state, so that both say the same.
import { api, type UpdatesInfo } from '#lib/api.ts';
import { prompt } from '#lib/components/Dialog.svelte';
import { t } from '#lib/i18n/index.svelte.ts';
import { toasts } from '#lib/toast.svelte.ts';

const HIDDEN = 'kept.update.hidden'; // the version whose strip was put away

/** What to run where the server is not updated from here. */
export const commands = {
	container: 'docker compose pull && docker compose up -d',
	command: 'sudo kept update'
} as const;

class Updates {
	info = $state<UpdatesInfo | null>(null);
	installing = $state(false);
	hidden = $state(typeof localStorage === 'undefined' ? '' : (localStorage.getItem(HIDDEN) ?? ''));

	async load() {
		try {
			this.info = await api.adminUpdates();
		} catch {
			this.info = null; // not an administrator, or an older server: nothing to show
		}
	}

	/** A newer version, said quietly by the version in the sidebar (2026-12-06, the owner: inform, do not
	 * impose). */
	get newer() {
		return this.info?.check ? this.info.latest : null;
	}

	/** The strip at the top only for a security fix, until it is put away, and again for the next one. */
	get strip() {
		const l = this.newer;
		return l && l.important && l.version !== this.hidden ? l : null;
	}

	hide() {
		const v = this.info?.latest?.version;
		if (!v) return;
		this.hidden = v;
		localStorage.setItem(HIDDEN, v);
	}

	async setCheck(check: boolean) {
		this.info = await api.setUpdateCheck(check);
	}

	/** After the password: installed, then the page waits for the new server and opens again. */
	async install() {
		const latest = this.info?.latest;
		if (!latest || this.installing) return;
		const password = await prompt({
			title: t('Update to {version}', { version: latest.version }),
			body: t('KeptBox checks that the release is signed, puts it in place and starts again. The old version is kept, to go back to.'),
			label: t('Account password'),
			confirm: t('Update now'),
			secret: 'account'
		});
		if (password === null) return;
		this.installing = true;
		try {
			await api.installUpdate(password);
		} catch (e) {
			this.installing = false;
			toasts.error(e);
			return;
		}
		const was = this.info?.current;
		for (let i = 0; i < 120; i++) {
			await new Promise((r) => setTimeout(r, 1000));
			try {
				if ((await api.serverInfo()).version !== was) {
					location.reload();
					return;
				}
			} catch {
				// starting again
			}
		}
		this.installing = false;
		toasts.error(new Error(t('The server did not come back with the new version. See its log, or run kept update --rollback.')));
	}
}

export const updates = new Updates();
