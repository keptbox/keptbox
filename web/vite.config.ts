import adapter from '@sveltejs/adapter-static';
import { sveltekit } from '@sveltejs/kit/vite';
import tailwindcss from '@tailwindcss/vite';
import { defineConfig } from 'vite';

export default defineConfig({
	plugins: [
		tailwindcss(),
		sveltekit({
			// Single-page app, embedded into the Go binary (server/internal/web).
			adapter: adapter({
				pages: '../server/internal/web/dist',
				assets: '../server/internal/web/dist',
				fallback: 'index.html',
				precompress: false
			})
		})
	],
	server: {
		// `pnpm dev` talks to a locally running `kept serve`.
		proxy: { '/api': 'http://127.0.0.1:8080' }
	}
});
