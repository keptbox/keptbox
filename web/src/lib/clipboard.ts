import { t } from '#lib/i18n/index.svelte.ts';
import { toasts } from '#lib/toast.svelte.ts';

/**
 * Copies text. The Clipboard API exists only over HTTPS (or on localhost), and
 * KeptBox is often used over plain HTTP at home, so fall back to the old way.
 * Returns whether it worked.
 */
export async function copyText(text: string): Promise<boolean> {
	try {
		if (navigator.clipboard && window.isSecureContext) {
			await navigator.clipboard.writeText(text);
			return true;
		}
	} catch {
		// fall through
	}
	const area = document.createElement('textarea');
	area.value = text;
	area.setAttribute('readonly', '');
	area.style.cssText = 'position:fixed;top:0;left:0;opacity:0';
	// Inside a modal dialog everything outside it cannot take focus.
	(document.activeElement?.closest('dialog') ?? document.body).append(area);
	area.select();
	let ok = false;
	try {
		ok = document.execCommand('copy');
	} catch {
		ok = false;
	}
	area.remove();
	return ok;
}

/** Copies text and says whether it worked: copying shows nothing by itself. */
export async function copyAndSay(text: string) {
	if (await copyText(text)) toasts.success(t('Copied'));
	else toasts.error(new Error(t('Select the text and press Ctrl+C')));
}
