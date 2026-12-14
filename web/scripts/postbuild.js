// The adapter empties the output directory; keep the placeholder that lets the
// Go server compile (go:embed) in a fresh checkout without a web build.
import { writeFileSync } from 'node:fs';
writeFileSync(new URL('../../server/internal/web/dist/.gitkeep', import.meta.url), '');
