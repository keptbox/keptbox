<script lang="ts" module>
	// Word, Excel and PowerPoint files read in the browser (K1743), light: the readers are loaded only when
	// such a file is opened, nothing runs on the server. A preview, not the program: Word as its pages,
	// a workbook's sheets as tables (the first rows and columns), a deck's slides as their text and pictures.
	export type OfficeKind = 'word' | 'sheet' | 'slides';
	const kinds: Record<string, OfficeKind> = { docx: 'word', xlsx: 'sheet', xlsm: 'sheet', xls: 'sheet', ods: 'sheet', pptx: 'slides' };
	export function officeKind(name: string): OfficeKind | null {
		return kinds[name.split('.').pop()?.toLowerCase() ?? ''] ?? null;
	}

	/** What a file drawn here must not do: run anything, or lead anywhere but the web and mail. The files
	 *  are anyone's (a share link, a shared folder), so what the readers make is cleaned before it shows. */
	export function cleanUp(root: Element) {
		for (const bad of root.querySelectorAll('script, iframe, object, embed, frame, frameset, form, base, meta, link')) bad.remove();
		for (const el of root.querySelectorAll('*')) {
			for (const a of [...el.attributes]) {
				const name = a.name.toLowerCase(), value = a.value.trim().toLowerCase();
				if (name.startsWith('on') || name.startsWith('popover') || name === 'formaction' || name === 'srcdoc') el.removeAttribute(a.name);
				else if ((name === 'href' || name === 'xlink:href') && !/^(https?:|mailto:|#)/.test(value)) el.removeAttribute(a.name);
				else if (name === 'src' && !/^(blob:|data:image\/)/.test(value)) el.removeAttribute(a.name);
			}
			if (el.localName === 'a') { // an svg's too, which is not in capitals
				el.setAttribute('target', '_blank');
				el.setAttribute('rel', 'noreferrer noopener');
			}
		}
	}

	/** Draws it in a tree of its own: a file brings styles along (a Word file's are its looks), and whatever
	 *  they say reaches nothing but what is drawn here. Together with .frame below, which keeps even what is
	 *  fixed to the window within it. That is on the element around: a rule of the file's own for :host wins
	 *  over one of ours for the same element, if it says !important, but it reaches no further out. */
	export function drawIn(box: HTMLElement, drawn: ParentNode, style: string) {
		const own = document.createElement('style');
		own.textContent = style;
		(box.shadowRoot ?? box.attachShadow({ mode: 'open' })).replaceChildren(...drawn.childNodes, own);
	}
	const wordStyle = '.docx-wrapper { background: transparent; padding: 16px; }';
	const sheetStyle = `table { border-collapse: collapse; font-size: 13px; }
		td { border: 1px solid #d0d7de; padding: 2px 6px; white-space: nowrap; max-width: 24rem; overflow: hidden; text-overflow: ellipsis; }`;

	const MOST = 40 * 1024 * 1024; // larger is downloaded, not read here
	const UNPACKED = 400 * 1024 * 1024, TEXTS = 64 * 1024 * 1024; // the same for what is in it; the texts of a document become a page
	export const ROWS = 2000;
	export const COLUMNS = 100;
</script>

<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import { onDestroy } from 'svelte';
	import { unpacksToMore } from '#lib/zip-size.ts';

	// bytes: for what cannot fetch its address (the vault's).
	let { url, name, size, bytes }: { url: string; name: string; size: number; bytes?: () => Promise<ArrayBuffer> } = $props();
	const kind = $derived(officeKind(name));

	let box = $state<HTMLDivElement>();
	let failed = $state('');
	let busy = $state(true);
	let sheets = $state<{ name: string; html: () => string; cut: boolean }[]>([]);
	let sheetAt = $state(0);
	let slides = $state<{ texts: { text: string; big: boolean }[]; pictures: string[] }[]>([]);
	const made: string[] = []; // picture addresses to let go of
	onDestroy(() => made.forEach((u) => URL.revokeObjectURL(u)));

	$effect(() => {
		const at = url, what = kind;
		if (!what || !box) return;
		busy = true;
		failed = '';
		sheets = [];
		slides = [];
		if (size > MOST) {
			failed = t('This file is too large to read here. Download it to open it.');
			busy = false;
			return;
		}
		let gone = false;
		(async () => {
			let data: ArrayBuffer;
			if (bytes) data = await bytes();
			else {
				const res = await fetch(at, { credentials: 'same-origin' });
				if (!res.ok) throw new Error(res.statusText);
				data = await res.arrayBuffer();
			}
			if (gone) return;
			if (await unpacksToMore(data, UNPACKED, what === 'sheet' ? UNPACKED : TEXTS)) {
				failed = t('This file is too large to read here. Download it to open it.');
				return;
			}
			if (gone) return;
			if (what === 'word') await word(data);
			else if (what === 'sheet') await sheet(data);
			else await deck(data);
		})()
			.catch((e) => {
				console.warn('office preview:', e); // what went wrong, for whoever looks into it
				failed = t('This file could not be read here. Download it to open it.');
			})
			.finally(() => (busy = false));
		return () => (gone = true);
	});

	async function word(data: ArrayBuffer) {
		const { renderAsync } = await import('docx-preview');
		const page = document.createElement('div');
		await renderAsync(data, page, undefined, { inWrapper: true, ignoreLastRenderedPageBreak: true, experimental: false, useBase64URL: true });
		cleanUp(page);
		drawIn(box!, page, wordStyle);
	}

	async function sheet(data: ArrayBuffer) {
		const XLSX = await import('xlsx');
		const book = XLSX.read(data, { type: 'array', cellFormula: false, cellHTML: false, sheetRows: ROWS + 1 });
		sheets = book.SheetNames.map((sheetName) => {
			const ws = book.Sheets[sheetName];
			const range = XLSX.utils.decode_range(ws['!ref'] ?? 'A1:A1');
			const cut = range.e.r >= ROWS || range.e.c >= COLUMNS;
			range.e.r = Math.min(range.e.r, ROWS - 1);
			range.e.c = Math.min(range.e.c, COLUMNS - 1);
			ws['!ref'] = XLSX.utils.encode_range(range);
			// The cells' text is escaped by the reader; what it makes is cleaned again when it is drawn.
			// Each only when it is looked at: one cell far out makes 200,000 of them, in every sheet of a thousand.
			return { name: sheetName, html: () => XLSX.utils.sheet_to_html(ws, { header: '', footer: '' }), cut };
		});
	}
	$effect(() => {
		const s = sheets[sheetAt];
		if (!s || !box) return;
		const holder = new DOMParser().parseFromString(s.html(), 'text/html').body; // a page of its own, where nothing loads or runs
		cleanUp(holder);
		drawIn(box, holder, sheetStyle);
	});

	// A deck's slides as their text and pictures, in order: read from the file's own parts.
	async function deck(data: ArrayBuffer) {
		const JSZip = (await import('jszip')).default;
		const zip = await JSZip.loadAsync(data);
		const xml = async (path: string) => {
			const text = await zip.file(path)?.async('string');
			return text ? new DOMParser().parseFromString(text, 'application/xml') : null;
		};
		const rels = async (path: string) => {
			const at = path.replace(/([^/]+)$/, '_rels/$1.rels');
			const doc = await xml(at);
			const out = new Map<string, string>();
			for (const r of doc?.getElementsByTagName('Relationship') ?? []) out.set(r.getAttribute('Id') ?? '', r.getAttribute('Target') ?? '');
			return out;
		};
		const join = (base: string, target: string) => {
			const parts = base.split('/').slice(0, -1);
			for (const p of target.split('/')) {
				if (p === '..') parts.pop();
				else if (p !== '.') parts.push(p);
			}
			return parts.join('/');
		};
		const pres = await xml('ppt/presentation.xml');
		const presRels = await rels('ppt/presentation.xml');
		const ids = [...(pres?.getElementsByTagName('p:sldId') ?? [])].map((s) => s.getAttribute('r:id') ?? '');
		const out: typeof slides = [];
		for (const id of ids.slice(0, 200)) {
			const path = join('ppt/presentation.xml', presRels.get(id) ?? '');
			const slide = await xml(path);
			if (!slide) continue;
			const own = await rels(path);
			const texts: { text: string; big: boolean }[] = [];
			for (const shape of slide.getElementsByTagName('p:sp')) {
				const title = /title|ctrTitle/.test(shape.getElementsByTagName('p:ph')[0]?.getAttribute('type') ?? '');
				for (const p of shape.getElementsByTagName('a:p')) {
					const text = [...p.getElementsByTagName('a:t')].map((x) => x.textContent ?? '').join('');
					if (text.trim()) texts.push({ text, big: title });
				}
			}
			const pictures: string[] = [];
			for (const blip of slide.getElementsByTagName('a:blip')) {
				const target = own.get(blip.getAttribute('r:embed') ?? '');
				const file = target && zip.file(join(path, target));
				if (!file || !/\.(png|jpe?g|gif|webp|bmp)$/i.test(target)) continue;
				const type = target.toLowerCase().endsWith('png') ? 'image/png' : target.toLowerCase().endsWith('gif') ? 'image/gif' : 'image/jpeg';
				const u = URL.createObjectURL(new Blob([await file.async('arraybuffer')], { type }));
				made.push(u);
				pictures.push(u);
			}
			out.push({ texts, pictures });
		}
		slides = out;
	}
</script>

<div class="relative flex h-full w-full flex-col overflow-hidden bg-white text-[#1f2328]" data-office={kind}>
	{#if kind === 'sheet' && sheets.length > 1}
		<div class="flex shrink-0 gap-1 overflow-x-auto border-b border-black/10 bg-[#f6f8fa] px-2 py-1" role="tablist" aria-label={t('Sheets')}>
			{#each sheets as s, i (i)}
				<button type="button" role="tab" aria-selected={sheetAt === i} class={['h-8 shrink-0 rounded px-3 text-sm', sheetAt === i ? 'bg-white font-medium shadow-sm' : 'text-black/60 hover:bg-black/5']} onclick={() => (sheetAt = i)}>{s.name}</button>
			{/each}
		</div>
	{/if}
	<div class={['min-h-0 flex-1', kind === 'slides' ? 'overflow-auto' : 'flex flex-col']}>
		{#if kind === 'slides'}
			<ol class="mx-auto flex max-w-4xl flex-col gap-4 p-4" aria-label={t('Slides')}>
				{#each slides as s, i (i)}
					<li class="aspect-video overflow-hidden rounded-lg border border-black/10 bg-white p-6 shadow-sm" aria-label={t('Slide {n}', { n: i + 1 })}>
						<div class="flex h-full gap-4">
							<div class="min-w-0 flex-1 space-y-1.5 overflow-hidden">
								{#each s.texts as line, j (j)}
									<p class={line.big ? 'text-xl font-semibold' : 'text-sm'}>{line.text}</p>
								{/each}
							</div>
							{#if s.pictures.length}
								<div class="flex w-2/5 shrink-0 flex-col gap-2 overflow-hidden">
									{#each s.pictures.slice(0, 3) as p (p)}<img src={p} alt="" class="max-h-full min-h-0 rounded object-contain" />{/each}
								</div>
							{/if}
						</div>
					</li>
				{/each}
			</ol>
		{/if}
		<div class={kind === 'slides' ? 'hidden' : ['frame min-h-0 flex-1 overflow-auto', kind === 'sheet' ? 'p-2' : 'bg-[#eef0f2]']}><div bind:this={box}></div></div>
		{#if kind === 'sheet' && sheets[sheetAt]?.cut}
			<p class="shrink-0 p-2 text-xs text-black/55">{t('The first {rows} rows and {columns} columns are shown. Download it to see all.', { rows: ROWS, columns: COLUMNS })}</p>
		{/if}
	</div>
	{#if busy}
		<div class="absolute inset-0 grid place-items-center bg-white/60" role="status" aria-label={t('Loading')}><div class="size-6 animate-spin rounded-full border-2 border-black/15 border-t-black/60"></div></div>
	{:else if failed}
		<div class="absolute inset-0 grid place-items-center bg-white p-6 text-center" role="alert">{failed}</div>
	{/if}
</div>

<style>
	.frame {
		contain: strict;
		position: relative;
		z-index: 0;
	}
</style>
