// After a build: every link inside the site leads to a page and a heading that are there, every picture is there,
// every link into the repository names a file of it, and nothing private is in the pages.
import { existsSync, readFileSync, readdirSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const site = dirname(fileURLToPath(import.meta.url));
const dist = join(site, '.vitepress/dist');
const base = '/keptbox/';
const inRepo = 'https://github.com/keptbox/keptbox/';
const pages = new Map(readdirSync(dist, { recursive: true, encoding: 'utf8' }).filter((f) => f.endsWith('.html')).map((f) => [f, readFileSync(join(dist, f), 'utf8')]));
const ids = (html) => new Set([...html.matchAll(/\sid="([^"]+)"/g)].map((m) => m[1]));
const bad = [];
for (const [file, html] of pages) {
	if (file === '404.html') continue;
	if (/@include|#region|\/home\/(?!user)|\.ts\.net(?!<)|@gmail/.test(html.replaceAll('&lt;tailnet&gt;.ts.net', ''))) bad.push(`${file}: an include left over, or something private`);
	// Bold that stayed as its stars: Markdown does not see **it** between letters without spaces, as in Chinese or Arabic. <strong> does it.
	const stars = html.slice(html.indexOf('<main')).replace(/<(pre|code|script|textarea)\b[\s\S]*?<\/\1>/g, '').replace(/<[^>]+>/g, '').match(/.{0,20}(\*\*|\*[^\s*][^*\n]{0,60}\*).{0,20}/);
	if (stars) bad.push(`${file}: stars in the text: ${stars[0]}`);
	for (const [, attr, raw] of html.matchAll(/\s(href|src)="([^"]+)"/g)) {
		const url = raw.replaceAll('&amp;', '&');
		const repoFile = url.startsWith(inRepo) && url.slice(inRepo.length).match(/^(?:blob|tree)\/main\/([^#]+)/);
		if (repoFile && !existsSync(join(site, '..', repoFile[1]))) bad.push(`${file}: ${url} is not in the repository`);
		if (/^[a-z]+:/.test(url)) continue;
		const [path, hash] = url.split('#');
		if (path && !path.startsWith(base)) { bad.push(`${file}: ${attr} ${url} leaves the site`); continue; }
		let target = path ? path.slice(base.length) : file;
		if (!target || target.endsWith('/')) target += 'index.html';
		if (!pages.has(target) && pages.has(target + '.html')) target += '.html';
		if (!existsSync(join(dist, target))) bad.push(`${file}: ${url} is not there`);
		else if (hash && pages.has(target) && !ids(pages.get(target)).has(decodeURIComponent(hash))) bad.push(`${file}: ${url} has no such heading`);
	}
}
// The READMEs name the newest version, the one with the newest notes: people, and the assistants they ask, go by it.
const versions = readdirSync(join(site, '../docs/releases')).filter((f) => /^\d+\.\d+\.\d+\.md$/.test(f)).map((f) => f.slice(0, -3)).sort((a, b) => a.localeCompare(b, 'en', { numeric: true }));
for (const file of ['README.md', ...readdirSync(join(site, '../docs/readme')).map((f) => `docs/readme/${f}`)])
	if (!readFileSync(join(site, '..', file), 'utf8').includes(`releases/${versions.at(-1)}.md`)) bad.push(`${file}: does not name ${versions.at(-1)} as the newest version`);
for (const file of ['llms.txt', 'llms-full.txt'])
	if (!readFileSync(join(dist, file), 'utf8').includes(`The newest version is ${versions.at(-1)}`)) bad.push(`${file}: does not say which version is the newest`);
console.log(bad.length ? [...new Set(bad)].join('\n') : `${pages.size} pages, every link and picture is there`);
process.exit(bad.length ? 1 : 0);
