<script lang="ts">
	import { CheckCircle2, ChevronDown, Download, Link2, Pencil, Share2, Trash2, Upload, X } from '@lucide/svelte';
	import FileList from '#lib/components/FileList.svelte';
	import type { Node } from '#lib/api.ts';
	import FileIcon, { type FileKind } from '#lib/components/FileIcon.svelte';

	const tokens = [
		['bg', 'Page'],
		['subtle', 'Sidebar, inputs'],
		['hover', 'Hover'],
		['selected', 'Selected'],
		['line', 'Borders'],
		['fg', 'Text'],
		['muted', 'Secondary text'],
		['faint', 'Hints'],
		['accent', 'Accent'],
		['danger', 'Danger']
	];

	const day = 86_400_000;
	const now = Date.now();
	const raw: [string, boolean, number, number][] = [
		['Projects', true, 0, now - 2 * day],
		['Photos 2026', true, 0, now - 9 * day],
		['Contract — final.pdf', false, 482_113, now - 3_600_000],
		['Holiday in Kaş.mp4', false, 1_843_221_004, now - 30 * day],
		['IMG_4021.HEIC', false, 3_311_870, now - 30 * day],
		['backup-2026-10.tar.zst', false, 18_220_391_022, now - 5 * day],
		['Budget.xlsx', false, 61_204, now - 12 * day],
		['Album — Live.flac', false, 312_004_221, now - 64 * day],
		['notes.md', false, 2_940, now - 300_000],
		['old-site.rar', false, 92_004_441, now - 400 * day]
	];
	const sample: Node[] = raw.map(([name, dir, size, mtime], i) => ({
		id: String(i + 1),
		parent_id: 'root',
		name,
		kind: dir ? 'dir' : 'file',
		size,
		content_hash: null,
		mime: null,
		rev: 1,
		mtime,
		created_at: mtime,
		trashed_at: null
	}));
	let selected = $state(new Set(['3']));

	const kinds: FileKind[] = ['folder', 'pdf', 'image', 'video', 'audio', 'archive', 'doc', 'word', 'sheet', 'slides', 'code', 'other'];
</script>

<svelte:head><title>Design system · KeptBox</title></svelte:head>

<div class="mx-auto w-full max-w-5xl space-y-12 px-4 py-8 md:px-6">
	<header>
		<h1 class="text-xl font-semibold tracking-tight">Design system</h1>
		<p class="mt-1 text-muted">Tokens and components. Sample data on this page is made up.</p>
	</header>

	<section class="space-y-4">
		<h2 class="text-xs font-semibold tracking-wide text-faint uppercase">Colour</h2>
		<div class="grid grid-cols-2 gap-3 sm:grid-cols-5">
			{#each tokens as [name, use] (name)}
				<div class="overflow-hidden rounded-lg border border-line">
					<div class="h-14 border-b border-line" style="background: var(--kc-{name})"></div>
					<div class="px-3 py-2">
						<div class="font-medium">{name}</div>
						<div class="text-xs text-muted">{use}</div>
					</div>
				</div>
			{/each}
		</div>
		<div class="flex flex-wrap gap-4 pt-2">
			{#each kinds as k (k)}
				<span class="flex items-center gap-2 text-muted"><FileIcon kind={k} /> {k}</span>
			{/each}
		</div>
	</section>

	<section class="space-y-3">
		<h2 class="text-xs font-semibold tracking-wide text-faint uppercase">Type — Inter, 14px base</h2>
		<p class="text-xl font-semibold tracking-tight">Page title 20/600</p>
		<p class="text-base font-semibold">Section title 15/600</p>
		<p>Body text 14/400 — your files stay on your server as regular files.</p>
		<p class="text-muted">Secondary 14/400 — modified 3 days ago</p>
		<p class="text-xs text-faint">Caption 12/400 — 1.8 GB · MP4</p>
	</section>

	<section class="space-y-4">
		<h2 class="text-xs font-semibold tracking-wide text-faint uppercase">Buttons and inputs</h2>
		<div class="flex flex-wrap items-center gap-2">
			<button class="flex h-9 items-center gap-2 rounded-md bg-accent px-3 font-medium text-accent-fg hover:bg-accent-hover">
				<Upload size={16} /> Upload
			</button>
			<button class="flex h-9 items-center gap-2 rounded-md border border-line-strong px-3 hover:bg-hover">
				<Share2 size={16} /> Share
			</button>
			<button class="flex h-9 items-center gap-2 rounded-md px-3 text-muted hover:bg-hover hover:text-fg">
				<Download size={16} /> Download
			</button>
			<button class="flex h-9 items-center gap-2 rounded-md px-3 text-danger hover:bg-hover">
				<Trash2 size={16} /> Move to trash
			</button>
		</div>
		<div class="flex max-w-md flex-col gap-1.5">
			<label for="ds-name" class="font-medium">Folder name</label>
			<input
				id="ds-name"
				value="Tax documents"
				class="h-10 rounded-md border border-line-strong bg-bg px-3 focus:border-accent focus:outline-none"
			/>
			<p class="text-xs text-muted">Names are unique within a folder, ignoring case.</p>
		</div>
	</section>

	<section class="space-y-3">
		<h2 class="text-xs font-semibold tracking-wide text-faint uppercase">File list — click, Ctrl+click, Shift+click</h2>
		<div class="overflow-hidden rounded-lg border border-line">
			<FileList entries={sample} bind:selected />
		</div>
		<p class="text-xs text-muted">{selected.size} selected</p>
	</section>

	<section class="grid gap-6 md:grid-cols-2">
		<div class="space-y-3">
			<h2 class="text-xs font-semibold tracking-wide text-faint uppercase">Context menu</h2>
			<div class="w-56 rounded-lg border border-line bg-bg py-1 shadow-pop">
				{#each [{ I: Share2, l: 'Share' }, { I: Link2, l: 'Copy link' }, { I: Download, l: 'Download' }, { I: Pencil, l: 'Rename' }] as item (item.l)}
					<button class="flex h-9 w-full items-center gap-3 px-3 text-left hover:bg-hover">
						<item.I size={16} class="text-muted" />
						{item.l}
					</button>
				{/each}
				<div class="my-1 border-t border-line"></div>
				<button class="flex h-9 w-full items-center gap-3 px-3 text-left text-danger hover:bg-hover">
					<Trash2 size={16} /> Move to trash
				</button>
			</div>
		</div>

		<div class="space-y-3">
			<h2 class="text-xs font-semibold tracking-wide text-faint uppercase">Upload tray</h2>
			<div class="w-full max-w-sm overflow-hidden rounded-lg border border-line bg-bg shadow-pop">
				<div class="flex h-11 items-center justify-between border-b border-line bg-subtle px-4">
					<span class="font-medium">Uploading 2 of 3</span>
					<span class="flex gap-1 text-muted">
						<button class="grid size-7 place-items-center rounded hover:bg-hover" aria-label="Collapse"><ChevronDown size={16} /></button>
						<button class="grid size-7 place-items-center rounded hover:bg-hover" aria-label="Close"><X size={16} /></button>
					</span>
				</div>
				{#each [{ n: 'Holiday in Kaş.mp4', k: 'video', p: 64, s: '1.1 of 1.7 GB · 2 min left' }, { n: 'IMG_4021.HEIC', k: 'image', p: 100, s: 'Done' }, { n: 'Budget.xlsx', k: 'sheet', p: 0, s: 'Waiting' }] as const as u (u.n)}
					<div class="flex items-center gap-3 px-4 py-2.5">
						<FileIcon kind={u.k} />
						<div class="min-w-0 flex-1">
							<div class="truncate">{u.n}</div>
							<div class="mt-1 h-1 rounded-full bg-line">
								<div class="h-1 rounded-full bg-accent" style="width: {u.p}%"></div>
							</div>
							<div class="mt-1 text-xs text-muted">{u.s}</div>
						</div>
						{#if u.p === 100}<CheckCircle2 size={18} class="text-accent" />{/if}
					</div>
				{/each}
			</div>
		</div>
	</section>
</div>
