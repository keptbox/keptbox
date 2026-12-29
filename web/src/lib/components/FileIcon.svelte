<script lang="ts" module>
	import { Folder } from '@lucide/svelte';
	import { signs } from './file-signs.ts';

	export type FileKind =
		| 'folder' | 'pdf' | 'image' | 'video' | 'audio' | 'archive' | 'doc' | 'word' | 'sheet' | 'slides' | 'book'
		| 'code' | 'script' | 'android' | 'app' | 'package' | 'disk' | 'font' | 'data' | 'key' | 'mail' | 'calendar' | 'contact'
		| 'subtitle' | 'torrent' | 'map' | 'model' | 'other';

	const byExt: Record<string, FileKind> = {
		pdf: 'pdf',
		jpg: 'image', jpeg: 'image', png: 'image', gif: 'image', webp: 'image', avif: 'image', heic: 'image', heif: 'image', svg: 'image',
		bmp: 'image', tif: 'image', tiff: 'image', ico: 'image', psd: 'image', raw: 'image', dng: 'image', cr2: 'image', nef: 'image', arw: 'image',
		mp4: 'video', m4v: 'video', mkv: 'video', mov: 'video', webm: 'video', avi: 'video', wmv: 'video', flv: 'video', mpg: 'video', mpeg: 'video', ts: 'video', '3gp': 'video',
		mp3: 'audio', flac: 'audio', wav: 'audio', ogg: 'audio', oga: 'audio', m4a: 'audio', aac: 'audio', wma: 'audio', opus: 'audio', mid: 'audio', midi: 'audio',
		zip: 'archive', rar: 'archive', '7z': 'archive', tar: 'archive', gz: 'archive', tgz: 'archive', bz2: 'archive', xz: 'archive', zst: 'archive', lz4: 'archive', cab: 'archive',
		doc: 'word', docx: 'word', odt: 'word', rtf: 'word', pages: 'word', txt: 'doc', md: 'doc', log: 'doc',
		xls: 'sheet', xlsx: 'sheet', ods: 'sheet', csv: 'sheet', tsv: 'sheet', numbers: 'sheet',
		ppt: 'slides', pptx: 'slides', odp: 'slides', xlsm: 'sheet',
		epub: 'book', mobi: 'book', azw: 'book', azw3: 'book', fb2: 'book', djvu: 'book', cbz: 'book', cbr: 'book',
		apk: 'android', aab: 'android', xapk: 'android', ipa: 'app', exe: 'app', msi: 'app', app: 'app', appimage: 'app',
		deb: 'package', rpm: 'package', pkg: 'package', dmg: 'package', flatpak: 'package', snap: 'package', jar: 'package', whl: 'package', crx: 'package',
		iso: 'disk', img: 'disk', vhd: 'disk', vhdx: 'disk', vmdk: 'disk', qcow2: 'disk', bin: 'disk',
		ttf: 'font', otf: 'font', woff: 'font', woff2: 'font',
		db: 'data', sqlite: 'data', sqlite3: 'data', sql: 'data', parquet: 'data',
		sh: 'script', bash: 'script', zsh: 'script', fish: 'script', ksh: 'script', csh: 'script', command: 'script', bat: 'script', cmd: 'script', ps1: 'script', psm1: 'script',
		// Keys, certificates and password safes. A ".key" is a key here, not a Keynote deck: on a home server a
		// key is the likelier of the two, and a key shown as slides invites opening it.
		key: 'key', pem: 'key', crt: 'key', cer: 'key', csr: 'key', der: 'key', p12: 'key', pfx: 'key', jks: 'key', keystore: 'key',
		pub: 'key', asc: 'key', gpg: 'key', pgp: 'key', sig: 'key', kdbx: 'key', ppk: 'key',
		eml: 'mail', msg: 'mail', mbox: 'mail', ics: 'calendar', vcs: 'calendar', vcf: 'contact',
		srt: 'subtitle', vtt: 'subtitle', ass: 'subtitle', ssa: 'subtitle', sub: 'subtitle', torrent: 'torrent',
		gpx: 'map', kml: 'map', kmz: 'map', geojson: 'map',
		glb: 'model', gltf: 'model', obj: 'model', stl: 'model', blend: 'model', fbx: 'model', dae: 'model', '3ds': 'model', '3mf': 'model', ply: 'model', usdz: 'model',
		js: 'code', mjs: 'code', jsx: 'code', tsx: 'code', go: 'code', rs: 'code', py: 'code', rb: 'code', php: 'code', java: 'code', kt: 'code',
		swift: 'code', c: 'code', h: 'code', cpp: 'code', hpp: 'code', cs: 'code', dart: 'code', lua: 'code', svelte: 'code', vue: 'code',
		json: 'code', xml: 'code', html: 'code', htm: 'code', css: 'code', scss: 'code', yaml: 'code', yml: 'code', toml: 'code', ini: 'code', conf: 'code'
	};

	export function kindOf(name: string, isDir = false): FileKind {
		if (isDir) return 'folder';
		const ext = name.split('.').pop()?.toLowerCase() ?? '';
		return byExt[ext] ?? 'other';
	}

	// Each type's colour and the few letters on its page (the owner's choice, 2026-12-21: files in colour by
	// type, as in the picture he chose). The same as the app's (file_badge.dart). Music and films have a sign
	// drawn, not a letter, as there.
	const badges: Record<Exclude<FileKind, 'folder'>, [string, string]> = {
		pdf: ['#e5483b', 'PDF'], sheet: ['#1e9e5a', 'XLS'], word: ['#2f74e0', 'DOC'], audio: ['#f08a24', '♪'],
		video: ['#8a4fe0', '▶'], image: ['#14a3b8', 'IMG'], archive: ['#a0703c', 'ZIP'], slides: ['#e8622c', 'PPT'],
		doc: ['#6b7785', 'TXT'], book: ['#c2577a', 'BOOK'], code: ['#475569', '</>'], script: ['#334155', '>_'],
		android: ['#3aa757', 'APP'], app: ['#3aa757', 'APP'], package: ['#8d6e63', 'PKG'], disk: ['#607d8b', 'ISO'], font: ['#b4532a', 'Aa'],
		data: ['#5c6bc0', 'DB'], key: ['#b8860b', 'KEY'], mail: ['#0e8fd6', 'MAIL'], calendar: ['#d9480f', 'CAL'],
		contact: ['#00897b', 'VCF'], subtitle: ['#78909c', 'SUB'], torrent: ['#43a047', 'TOR'], map: ['#2e7d32', 'MAP'],
		model: ['#7d8f1d', '3D'], other: ['#8e959e', '']
	};
</script>

<script lang="ts">
	import { fileView, type FileLook, type FolderLook } from '#lib/view.svelte.ts';

	// look, files: drawn so whatever was chosen, for showing the choices.
	let { kind, size = 20, look, files }: { kind: FileKind; size?: number; look?: FolderLook; files?: FileLook } = $props();
	const badge = $derived(kind === 'folder' ? null : badges[kind]);
	const symbols = $derived((files ?? fileView.fileLook) === 'symbols');
	// A PDF keeps its letters, which everybody knows it by. An APK has a robot's head, drawn below.
	const sign = $derived(symbols ? signs[kind] : undefined);
	// A folder's fill, as chosen on the settings page (K606); the gradient is defined once in the root layout.
	const shown = $derived(look ?? fileView.folderLook);
	const fill = $derived(shown === 'outline' ? 'none' : shown === 'gradient' ? 'url(#kb-folder-shade)' : 'var(--kc-type-folder)');
	const opacity = $derived(shown === 'filled' || shown === 'gradient' ? 1 : 0.15);
	// Filled or shaded, the shape needs no edge of its own (K719): the edge showed round the fill.
	const solid = $derived(shown === 'filled' || shown === 'gradient');
</script>

{#if badge}
	<svg width={size} height={size} viewBox="0 0 24 24" aria-hidden="true" data-type={kind}>
		<path fill={badge[0]} d="M6 2h8l5 5v13a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2Z" />
		<path fill="#fff" opacity=".45" d="M14 2v4a1 1 0 0 0 1 1h4Z" />
		{#if sign}<path data-sign={sign[0]} d={sign[1]} transform="translate(6.6 9.6) scale(.408)" fill="none" stroke="#fff" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round" />
		{:else if symbols && kind === 'android'}<g data-robot transform="translate(6.6 9.6) scale(.41)" stroke-linecap="round" stroke-linejoin="round" fill="none" stroke="#fff">
				<path fill="#fff" stroke-width="1.6" d="M2.5 18.5a9.5 9.5 0 0 1 19 0Z" /><path stroke-width="2.2" d="M7 10.4 4.9 6.6M17 10.4l2.1-3.8" />
				<g fill={badge[0]} stroke="none"><circle cx="8.2" cy="14.4" r="1.45" /><circle cx="15.8" cy="14.4" r="1.45" /></g>
			</g>
		{:else if badge[1] === '▶'}<path fill="#fff" d="M9.5 12 15.5 15.5 9.5 19Z" />
		{:else if badge[1] === '♪'}<g fill="#fff"><ellipse cx="8.9" cy="18" rx="2" ry="1.6" /><ellipse cx="14.4" cy="16.7" rx="2" ry="1.6" /><path d="M9.8 10.5 16.4 9V16.7H15.3V11.7L10.9 12.7V18H9.8Z" /></g>
		{:else if badge[1]}<text x="11.5" y="17.5" font-size={badge[1].length > 3 ? 4.6 : 5.6} font-weight="700" fill="#fff" text-anchor="middle">{badge[1]}</text>{/if}
	</svg>
{:else if shown === 'two-tone'}
	<svg width={size} height={size} viewBox="0 0 24 24" aria-hidden="true" data-look={shown}>
		<path fill="var(--kc-type-folder)" d="M2 6a2 2 0 0 1 2-2h5l3 3h8a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2Z" />
		<path fill="hsl(from var(--kc-type-folder) h calc(s * 1.08) calc(l + 10))" d="M2 11a2 2 0 0 1 2-2h16a2 2 0 0 1 2 2v7a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2Z" />
	</svg>
{:else}
	<Folder {size} strokeWidth={solid ? 0 : 1.8} color={solid ? 'none' : 'var(--kc-type-folder)'} {fill} fill-opacity={opacity} aria-hidden="true" data-look={shown} />
{/if}
