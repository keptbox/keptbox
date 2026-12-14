<script lang="ts" module>
	import {
		AppWindow,
		BookOpen,
		CalendarDays,
		Captions,
		Contact,
		Database,
		Disc3,
		File,
		FileArchive,
		FileAudio,
		FileCode,
		FileImage,
		FileKey,
		FileSpreadsheet,
		FileText,
		FileTerminal,
		FileType2,
		FileVideo,
		Folder,
		Magnet,
		Mail,
		MapPinned,
		Package,
		Presentation,
		Type
	} from '@lucide/svelte';
	import type { Component } from 'svelte';

	export type FileKind =
		| 'folder' | 'pdf' | 'image' | 'video' | 'audio' | 'archive' | 'doc' | 'word' | 'sheet' | 'slides' | 'book'
		| 'code' | 'script' | 'app' | 'package' | 'disk' | 'font' | 'data' | 'key' | 'mail' | 'calendar' | 'contact'
		| 'subtitle' | 'torrent' | 'map' | 'other';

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
		apk: 'app', aab: 'app', xapk: 'app', ipa: 'app', exe: 'app', msi: 'app', app: 'app', appimage: 'app',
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
		js: 'code', mjs: 'code', jsx: 'code', tsx: 'code', go: 'code', rs: 'code', py: 'code', rb: 'code', php: 'code', java: 'code', kt: 'code',
		swift: 'code', c: 'code', h: 'code', cpp: 'code', hpp: 'code', cs: 'code', dart: 'code', lua: 'code', svelte: 'code', vue: 'code',
		json: 'code', xml: 'code', html: 'code', htm: 'code', css: 'code', scss: 'code', yaml: 'code', yml: 'code', toml: 'code', ini: 'code', conf: 'code'
	};

	export function kindOf(name: string, isDir = false): FileKind {
		if (isDir) return 'folder';
		const ext = name.split('.').pop()?.toLowerCase() ?? '';
		return byExt[ext] ?? 'other';
	}

	const icons: Record<FileKind, Component> = {
		folder: Folder, pdf: FileText, image: FileImage, video: FileVideo, audio: FileAudio,
		archive: FileArchive, doc: FileText, word: FileType2, sheet: FileSpreadsheet, slides: Presentation, book: BookOpen,
		code: FileCode, script: FileTerminal, app: AppWindow, package: Package, disk: Disc3, font: Type,
		data: Database, key: FileKey, mail: Mail, calendar: CalendarDays, contact: Contact, subtitle: Captions,
		torrent: Magnet, map: MapPinned, other: File
	};

	const colors: Record<FileKind, string> = {
		folder: 'var(--kc-type-folder)', pdf: 'var(--kc-type-pdf)', image: 'var(--kc-type-image)',
		video: 'var(--kc-type-video)', audio: 'var(--kc-type-audio)', archive: 'var(--kc-type-archive)',
		doc: 'var(--kc-type-text)', word: 'var(--kc-type-word)', sheet: 'var(--kc-type-sheet)', slides: 'var(--kc-type-slides)', book: 'var(--kc-type-doc)',
		code: 'var(--kc-type-code)', script: 'var(--kc-type-code)', app: 'var(--kc-type-video)', package: 'var(--kc-type-archive)',
		disk: 'var(--kc-type-audio)', font: 'var(--kc-type-pdf)', data: 'var(--kc-type-code)', key: 'var(--kc-type-archive)',
		mail: 'var(--kc-type-doc)', calendar: 'var(--kc-type-pdf)', contact: 'var(--kc-type-image)', subtitle: 'var(--kc-type-text)',
		torrent: 'var(--kc-type-video)', map: 'var(--kc-type-image)', other: 'var(--kc-faint)'
	};
</script>

<script lang="ts">
	import { fileView, type FolderLook } from '#lib/view.svelte.ts';

	// look: drawn so whatever was chosen, for showing the choices.
	let { kind, size = 20, look }: { kind: FileKind; size?: number; look?: FolderLook } = $props();
	const Icon = $derived(icons[kind]);
	// A folder's fill, as chosen on the settings page (K606); the gradient is defined once in the root layout.
	const shown = $derived(look ?? fileView.folderLook);
	const fill = $derived(kind !== 'folder' || shown === 'outline' ? 'none' : shown === 'gradient' ? 'url(#kb-folder-shade)' : colors.folder);
	const opacity = $derived(shown === 'filled' || shown === 'gradient' ? 1 : 0.15);
	// Filled or shaded, the shape needs no edge of its own (K719): the edge showed round the fill.
	const solid = $derived(kind === 'folder' && (shown === 'filled' || shown === 'gradient'));
</script>

<Icon {size} strokeWidth={solid ? 0 : 1.8} color={solid ? 'none' : colors[kind]} {fill} fill-opacity={opacity} aria-hidden="true" data-look={kind === 'folder' ? shown : undefined} />
