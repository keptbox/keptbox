import { locale } from '#lib/i18n/index.svelte.ts';

// The web app is a client-side SPA served by the Go server.
export const ssr = false;
export const prerender = false;

// Text is shown in its language from the first paint.
export const load = () => locale.start();
