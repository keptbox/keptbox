import { defineConfig, devices } from '@playwright/test';

// End-to-end tests against a real server binary with a fresh data folder.
// Build first: `make build`. Run: `pnpm --dir web e2e`.
const port = 18090;

export default defineConfig({
	testDir: 'e2e',
	fullyParallel: false,
	workers: 1,
	retries: 0,
	reporter: [['list']],
	use: {
		baseURL: `http://127.0.0.1:${port}`,
		// The tests read rows, so they start with the list chosen; what nobody chose is tested in web-actions.spec.ts.
		storageState: {
			cookies: [],
			origins: ['127.0.0.1', 'localhost'].map((host) => ({ origin: `http://${host}:${port}`, localStorage: [{ name: 'kept-view', value: 'list' }] }))
		},
		trace: 'retain-on-failure',
		screenshot: 'only-on-failure'
	},
	projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'], viewport: { width: 1360, height: 860 } } }],
	webServer: {
		command: `rm -rf ../.e2e-data ../.e2e-disk ../.e2e-backup ../.e2e-roots ../.e2e-home && mkdir -p ../.e2e-home/.ssh ../.e2e-home/Films && mkdir ../.e2e-disk ../.e2e-backup && echo hello > ../.e2e-disk/on-the-disk.txt && mkdir -p ../.e2e-roots/d/Holiday ../.e2e-roots/copies && echo sunny > ../.e2e-roots/d/Holiday/note.txt && KEPT_FRAMES=off KEPT_FACES=off KEPT_HELPERS=off HOME="$(cd .. && pwd)/.e2e-home" ../bin/kept serve --listen 127.0.0.1:${port} --data-dir ../.e2e-data --disk-roots "$(cd .. && pwd)/.e2e-roots:~" --disks "alice:Old Disk=$(cd .. && pwd)/.e2e-disk" --backup-targets "second-disk=$(cd .. && pwd)/.e2e-backup"`,
		url: `http://127.0.0.1:${port}/api/v1/health`,
		reuseExistingServer: false,
		timeout: 20_000
	}
});
