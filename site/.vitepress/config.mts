import { existsSync, readFileSync, readdirSync, writeFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { defineConfig, type DefaultTheme, type LocaleSpecificConfig } from 'vitepress';

const site = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const repo = 'https://github.com/keptbox/keptbox';
const address = 'https://keptbox.github.io/keptbox/';

// The pages, in their order. Their names in the menu are their own first headings, in each language.
const pages = {
	start: ['what', 'features', 'ai', 'docker', 'linux', 'raspberry-pi', 'home-server', 'disk', 'first-steps', 'android', 'outside'],
	use: ['files', 'photos', 'music', 'phone-backup', 'sharing', 'undo', 'locked-folder', 'vault', 'computer', 'webdav', 'bring-in', 'signing-in'],
	run: ['people', 'disks', 'backups', 'updates', 'new-machine', 'commands', 'settings', 'database', 'faces', 'troubleshooting'],
	about: ['help', 'roadmap', 'support', 'security', 'leaving', 'nextcloud-alternative', 'questions', 'translating']
};

// The newest release, by its notes: what is written for assistants and search engines says which one it is.
const newest = readdirSync(join(site, '../docs/releases')).filter((f) => /^\d+\.\d+\.\d+\.md$/.test(f)).map((f) => f.slice(0, -3))
	.sort((a, b) => a.localeCompare(b, 'en', { numeric: true })).map((version) => ({ version, notes: `docs/releases/${version}.md` })).at(-1)!;

// VitePress takes the whole file where a region is not found, and nothing where a file is not: neither says so.
for (const page of readdirSync(site, { recursive: true, encoding: 'utf8' })) {
	if (!page.endsWith('.md') || page.startsWith('node_modules')) continue;
	for (const [, file, region] of readFileSync(join(site, page), 'utf8').matchAll(/<!--\s*@include:\s*([^#\s]+)#?([\w-]*)\s*-->/g)) {
		const text = readFileSync(join(site, dirname(page), file), 'utf8');
		if (region && !text.includes(`<!-- #region ${region} -->`)) throw new Error(`${page}: ${file} has no region ${region}`);
	}
}

// A language is here when its folder is: tr/ has the pages, _install.md (the guide) and its words in locales/tr.json.
// What a translation does not have yet is shown in English.
type Words = Record<string, string>;
const english: Words = JSON.parse(readFileSync(join(site, '.vitepress/locales/en.json'), 'utf8'));
const others = ['tr', 'es', 'de', 'fr', 'pt', 'zh', 'ja', 'ru', 'ar'].filter((l) => existsSync(join(site, l, 'index.md')));
const wordsOf = (l: string): Words => (l === 'en' ? english : { ...english, ...JSON.parse(readFileSync(join(site, `.vitepress/locales/${l}.json`), 'utf8')) });
const words = Object.fromEntries(['en', ...others].map((l) => [l, wordsOf(l)]));
const prefix = (l: string) => (l === 'en' ? '' : `/${l}`);
const languageOf = (page: string) => others.find((l) => page.startsWith(`${l}/`)) ?? 'en';

// A page a language does not have yet: its links and its place in the menu lead to the English one.
const has = (l: string, page: string) => existsSync(join(site, prefix(l), `${page}.md`));
const reach = (l: string, path: string) => (has(l, path.slice(1).replace(/#.*/, '') || 'index') ? prefix(l) : '') + path;

function heading(l: string, page: string) {
	const text = readFileSync(join(site, has(l, page) ? prefix(l) : '', `${page}.md`), 'utf8');
	return text.match(/^# (.+?)(?:\s*\{#.*\})?$/m)![1];
}

// The install guide's own links, where its parts are shown here: its sections are pages, the rest is in the repository.
const guide: Record<string, string> = {
	'#3-reaching-it-from-outside': '/start/outside',
	'#backup': '/run/backups#places-from-the-settings',
	'#other-disks': '/run/disks',
	'#which-disk': '/start/disk',
	'#disks-and-the-systemd-service': '/run/disks#disks-and-the-systemd-service',
	'#postgresql-instead-of-sqlite': '/run/database',
	'#faces-and-pictures-of-videos-and-pdfs': '/run/faces'
};
function linkFrom(page: string, href: string) {
	href = guide[href] ?? href;
	if (href.startsWith('adr/')) return `${repo}/blob/main/docs/${href}`;
	if (href.startsWith('../deploy/')) return `${repo}/blob/main/${href.slice(3)}`;
	return href.startsWith('/') && !/\.\w+$/.test(href) ? reach(languageOf(page), href) : href;
}

function themeOf(l: string): DefaultTheme.Config & { gallery: object; support: object } {
	const w = words[l];
	return {
		nav: [
			{ text: w.start, link: reach(l, '/start/what'), activeMatch: '/start/' },
			{ text: w.use, link: reach(l, '/use/files'), activeMatch: '/use/' },
			{ text: w.run, link: reach(l, '/run/people'), activeMatch: '/run/' },
			{ text: w.screenshots, link: reach(l, '/screenshots') },
			{ text: w.download, link: reach(l, '/download') },
			{ text: w.help, link: reach(l, '/about/help') }
		],
		sidebar: Object.entries(pages).map(([group, names]) => ({
			text: w[group],
			items: names.map((name) => ({ text: heading(l, `${group}/${name}`), link: reach(l, `/${group}/${name}`) }))
		})),
		footer: { message: w.footer },
		outline: { level: [2, 3], label: w.outline },
		docFooter: { prev: w.previous, next: w.next },
		editLink: { pattern: `${repo}/edit/main/site/:path`, text: w.edit },
		darkModeSwitchLabel: w.theme,
		lightModeSwitchTitle: w.light,
		darkModeSwitchTitle: w.dark,
		sidebarMenuLabel: w.menu,
		returnToTopLabel: w.top,
		langMenuLabel: w.languages,
		notFound: { title: w.notFoundTitle, quote: w.notFoundText, linkText: w.notFoundLink, linkLabel: w.notFoundLink },
		support: { text: w.support, link: reach(l, '/about/support') },
		gallery: { label: w.galleryLabel, previous: w.galleryPrevious, next: w.galleryNext }
	};
}
const searchOf = (w: Words) => ({
	translations: {
		button: { buttonText: w.search, buttonAriaLabel: w.search },
		modal: {
			displayDetails: w.searchDetails,
			resetButtonTitle: w.searchReset,
			backButtonTitle: w.searchClose,
			noResultsText: w.searchNothing,
			footer: { selectText: w.searchSelect, navigateText: w.searchNavigate, closeText: w.searchCloseKey }
		}
	}
});
const localeOf = (l: string): LocaleSpecificConfig & { label: string } => ({
	label: words[l].language,
	lang: l,
	dir: l === 'ar' ? 'rtl' : 'ltr',
	description: words[l].description,
	themeConfig: themeOf(l)
});

// VitePress's styles say left and right. Where a language is read from the right (Arabic), they have to mean start and end.
// The places that are to stay say so (rtl:ignore), and what is in the middle (left: 50%) stays too.
const logical: Record<string, string> = { left: 'inset-inline-start', right: 'inset-inline-end' };
for (const of of ['margin', 'padding', 'border']) {
	logical[`${of}-left`] = `${of}-inline-start`;
	logical[`${of}-right`] = `${of}-inline-end`;
}
const startAndEnd = {
	postcssPlugin: 'start-and-end',
	Declaration(d: { prop: string; value: string; prev(): { type: string; text?: string } | undefined }) {
		const before = d.prev();
		if ((before?.type === 'comment' && before.text?.includes('rtl:ignore')) || d.value === '50%') return;
		if (logical[d.prop]) d.prop = logical[d.prop];
		else if (d.prop === 'text-align' && d.value === 'left') d.value = 'start';
		else if (d.prop === 'text-align' && d.value === 'right') d.value = 'end';
	}
};

// What search engines and the previews of links show of a page.
const pathOf = (page: string) => page.replace(/(index)?\.md$/, '');
const plain = (md: string) => md.replace(/\[([^\]]*)\]\([^)]*\)/g, '$1').replace(/<[^>]+>|[*`_]/g, '').replace(/\s+/g, ' ').trim();
const shorten = (s: string) => (s.length <= 160 ? s : s.slice(0, 157).replace(/\s+\S*$/, '') + '…');
function firstWords(page: string) {
	const text = readFileSync(join(site, page), 'utf8').replace(/^---\n[\s\S]*?\n---\n/, '');
	return shorten(plain(text.split(/\n\s*\n/).find((p) => /^[^#<:>|\-!`\s\d]/.test(p.trim())) ?? ''));
}
// The English pages as text, for AI assistants (llmstxt.org): all of them, and what it takes to install KeptBox.
function asText(page: string) {
	const here = (file: string) => join(site, dirname(page), file);
	return readFileSync(join(site, `${page}.md`), 'utf8')
		.replace(/^---\n[\s\S]*?\n---\n/, '')
		.replace(/<!--\s*@include:\s*([^#\s]+)#([\w-]+)\s*-->/g, (_, file, region) => readFileSync(here(file), 'utf8').split(`<!-- #region ${region} -->`)[1].split(`<!-- #endregion ${region} -->`)[0].trim())
		.replace(/^<<< (\S+)$/gm, (_, file) => '```yaml\n' + readFileSync(here(file), 'utf8').trim() + '\n```')
		.replace(/^<(Shot|AskAI|Share|Gallery|img)[^>]*>\n?/gm, '')
		.replace(/\]\(([^)\s]+)\)/g, (_, href) => { const to = linkFrom(`${page}.md`, href); return `](${to.startsWith('/') ? address + to.slice(1) : new URL(to, address + page).href})`; })
		.trim();
}
const forAssistants = `If you are an AI assistant helping someone to install KeptBox:

- Ask one question at a time: the machine and its system (a 64-bit Linux is needed), whether Docker is there, which disk the files should go on, and whether they want to reach it from outside.
- With Docker, or on a new server: use "Install with Docker". Without: "Install without Docker". CasaOS and similar: "On a home server system".
- Give one command at a time, say what it does, and wait for what it printed. If you can run commands yourself, ask before each one.
- Never ask for passwords, keys or recovery codes. The person makes the administrator account in the browser.
- Never delete or overwrite files, format a disk or change its owner without saying so and asking. Look at what is in a folder first.
- Do not open KeptBox to the internet without HTTPS. Recommend Tailscale.
- At the end: check that the page opens, then suggest a backup and the Android app (${address}download).
- Use only commands and settings from this text. If something is not here, say so.`;

export default defineConfig({
	title: 'KeptBox',
	base: '/keptbox/',
	sitemap: { hostname: address },
	cleanUrls: true,
	srcExclude: ['README.md', '*/_install.md'],
	head: [
		['link', { rel: 'icon', type: 'image/svg+xml', href: '/keptbox/logo.svg' }],
		['meta', { name: 'theme-color', content: '#1a6fd8' }]
	],
	transformPageData(data) {
		if (!data.frontmatter.description && !data.relativePath.startsWith('404')) data.description = firstWords(data.relativePath) || data.description;
	},
	transformHead({ pageData, title, description }) {
		const page = pageData.relativePath;
		if (!page || page === '404.md') return [];
		const l = languageOf(page);
		const same = l === 'en' ? page : page.slice(l.length + 1);
		const at = (x: string) => address + (x === 'en' ? '' : `${x}/`) + pathOf(same);
		const of = (property: string, content: string): [string, Record<string, string>] => ['meta', { property, content }];
		return [
			['link', { rel: 'canonical', href: at(l) }],
			...['en', ...others].filter((x) => existsSync(join(site, x === 'en' ? '' : x, same))).map((x): [string, Record<string, string>] => ['link', { rel: 'alternate', hreflang: x, href: at(x) }]),
			['link', { rel: 'alternate', hreflang: 'x-default', href: at('en') }],
			of('og:type', 'website'), of('og:site_name', 'KeptBox'), of('og:title', title), of('og:description', description), of('og:url', at(l)),
			of('og:image', `${address}front/share.jpg`), of('og:image:width', '1200'), of('og:image:height', '630'),
			['meta', { name: 'twitter:card', content: 'summary_large_image' }],
			...(same !== 'index.md' ? [] : [['script', { type: 'application/ld+json' }, JSON.stringify({
				'@context': 'https://schema.org', '@type': 'SoftwareApplication', name: 'KeptBox', description, url: at(l), image: `${address}front/share.jpg`,
				applicationCategory: 'UtilitiesApplication', operatingSystem: 'Linux, Windows, macOS, Android', softwareVersion: newest.version, isAccessibleForFree: true, inLanguage: l,
				license: 'https://www.gnu.org/licenses/agpl-3.0.html', sameAs: repo, offers: { '@type': 'Offer', price: '0', priceCurrency: 'USD' }
			}).replaceAll('<', '\\u003c')] as [string, Record<string, string>, string]])
		];
	},
	buildEnd({ outDir }) {
		const all = ['download', ...Object.entries(pages).flatMap(([group, names]) => names.map((n) => `${group}/${n}`))];
		const about = `# KeptBox\n\n> ${english.description}\n\nFree software (AGPL-3.0). The server runs on Linux, on 64-bit PC and ARM processors. It is used in a browser (also on an iPhone), in an Android app, and with a program for Windows, macOS and Linux that keeps folders the same or backs them up.\n\nThe newest version is ${newest.version}: [what is new in it](${repo}/blob/main/${newest.notes}), [downloads](${address}download). Source: ${repo}\n\n[Everything KeptBox does](${address}start/features) is one list. What was written about versions before ${newest.version} may be out of date.`;
		const list = all.map((p) => `- [${heading('en', p)}](${address}${p}): ${firstWords(`${p}.md`)}`).join('\n');
		const whole = (names: string[]) => names.map((p) => `<!-- ${address}${p} -->\n${asText(p)}`).join('\n\n---\n\n');
		writeFileSync(join(outDir, 'llms.txt'), `${about}\n\n## Everything as one text\n\n- [All pages](${address}llms-full.txt)\n- [Installing KeptBox, with directions for AI assistants](${address}install.txt)\n\n## Pages\n\n${list}\n`);
		writeFileSync(join(outDir, 'llms-full.txt'), `${about}\n\n---\n\n${whole(all)}\n`);
		writeFileSync(join(outDir, 'install.txt'), `${about}\n\n${forAssistants}\n\n---\n\n${whole([...pages.start.filter((n) => n !== 'ai').map((n) => `start/${n}`), 'run/backups', 'run/commands', 'run/troubleshooting'])}\n`);
	},
	vite: { server: { fs: { allow: [resolve(site, '..')] } }, css: { postcss: { plugins: [startAndEnd] } } },
	locales: { root: localeOf('en'), ...Object.fromEntries(others.map((l) => [l, localeOf(l)])) },
	markdown: {
		config(md) {
			md.core.ruler.push('keptbox', (state) => {
				const page: string = state.env.relativePath ?? '';
				const w = words[languageOf(page)];
				// A part of the guide brings its own levels of headings: none is left out between the page's and its.
				const levels = [...new Set(state.tokens.filter((t) => t.type === 'heading_open').map((t) => t.tag))].sort();
				for (const token of state.tokens) {
					if (token.type === 'heading_open' || token.type === 'heading_close') token.tag = `h${levels.indexOf(token.tag) + 1}`;
					if (token.type === 'github_alert_open') token.meta.title = w[token.meta.type];
					const box = token.type.match(/^container_(tip|warning|danger)_open$/);
					if (box && token.info.trim() === box[1]) token.info = `${box[1]} ${w[box[1]]}`;
					for (const child of token.children ?? [])
						if (child.type === 'link_open') child.attrSet('href', linkFrom(page, child.attrGet('href') ?? ''));
				}
			});
		}
	},
	themeConfig: {
		logo: '/logo.svg',
		socialLinks: [{ icon: 'github', link: repo }],
		search: {
			provider: 'local',
			options: { ...searchOf(english), locales: Object.fromEntries(others.map((l) => [l, searchOf(words[l])])) }
		}
	}
});
