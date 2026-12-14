import { t } from '#lib/i18n/index.svelte.ts';

// Bridges the server's WebAuthn JSON (base64url strings) and the browser API
// (ArrayBuffers). Newer browsers convert natively; older ones get a fallback.

/* eslint-disable @typescript-eslint/no-explicit-any */

function toBuf(s: string): ArrayBuffer {
	const b64 = s.replace(/-/g, '+').replace(/_/g, '/') + '==='.slice((s.length + 3) % 4);
	const bin = atob(b64);
	const out = new Uint8Array(bin.length);
	for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
	return out.buffer;
}

function toB64(buf: ArrayBuffer | null | undefined): string | undefined {
	if (!buf) return undefined;
	const bytes = new Uint8Array(buf);
	let bin = '';
	for (const b of bytes) bin += String.fromCharCode(b);
	return btoa(bin).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
}

const PKC = (globalThis as any).PublicKeyCredential;

export const passkeysSupported = () => typeof PKC === 'function' && !!navigator.credentials;

function creationOptions(pk: any): PublicKeyCredentialCreationOptions {
	if (typeof PKC?.parseCreationOptionsFromJSON === 'function') return PKC.parseCreationOptionsFromJSON(pk);
	return {
		...pk,
		challenge: toBuf(pk.challenge),
		user: { ...pk.user, id: toBuf(pk.user.id) },
		excludeCredentials: (pk.excludeCredentials ?? []).map((c: any) => ({ ...c, id: toBuf(c.id) }))
	};
}

function requestOptions(pk: any): PublicKeyCredentialRequestOptions {
	if (typeof PKC?.parseRequestOptionsFromJSON === 'function') return PKC.parseRequestOptionsFromJSON(pk);
	return {
		...pk,
		challenge: toBuf(pk.challenge),
		allowCredentials: (pk.allowCredentials ?? []).map((c: any) => ({ ...c, id: toBuf(c.id) }))
	};
}

function credentialJSON(c: any): object {
	if (typeof c.toJSON === 'function') return c.toJSON();
	const r = c.response;
	return {
		id: c.id,
		rawId: toB64(c.rawId),
		type: c.type,
		clientExtensionResults: c.getClientExtensionResults?.() ?? {},
		response: {
			clientDataJSON: toB64(r.clientDataJSON),
			attestationObject: toB64(r.attestationObject),
			authenticatorData: toB64(r.authenticatorData),
			signature: toB64(r.signature),
			userHandle: toB64(r.userHandle),
			transports: r.getTransports?.()
		}
	};
}

/** Explains browser-side failures in plain words. */
export function passkeyMessage(e: unknown): string {
	if (e instanceof DOMException) {
		if (e.name === 'NotAllowedError') return t('Cancelled, or no passkey was chosen.');
		if (e.name === 'InvalidStateError') return t('This device already has a passkey for your account.');
		if (e.name === 'SecurityError') return t('Passkeys need the server to be opened by its domain name over HTTPS.');
	}
	return e instanceof Error ? e.message : t('Passkey failed');
}

export async function createCredential(options: any): Promise<object> {
	const cred = await navigator.credentials.create({ publicKey: creationOptions(options.publicKey) });
	if (!cred) throw new Error(t('No passkey was created'));
	return credentialJSON(cred);
}

export async function getCredential(options: any): Promise<object> {
	const cred = await navigator.credentials.get({ publicKey: requestOptions(options.publicKey) });
	if (!cred) throw new Error(t('No passkey was chosen'));
	return credentialJSON(cred);
}
