import { ApiError } from './api.ts';
import { prompt } from './components/Dialog.svelte';
import { t } from './i18n/index.svelte.ts';

/** Asks for the account password, and for a code when two-factor sign-in is on, for what outlives the session
 * (a passkey, an app password). Answers undefined when cancelled; other errors are the caller's. */
export async function passwordAgain<T>(title: string, run: (password: string, code: string) => Promise<T>): Promise<T | undefined> {
	const password = await prompt({ title, body: t('Your password, to be sure it is you.'), label: t('Account password'), secret: 'account', confirm: t('Continue') });
	if (!password) return undefined;
	try {
		return await run(password, '');
	} catch (e) {
		if (!(e instanceof ApiError && e.code === 'totp_required')) throw e;
	}
	const code = await prompt({ title, label: t('Code from your app, or a recovery code'), confirm: t('Continue') });
	return code ? run(password, code) : undefined;
}
