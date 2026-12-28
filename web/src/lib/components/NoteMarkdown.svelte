<script lang="ts">
	import { Bug, Check, ChevronRight, CircleCheck, CircleHelp, Copy, FileText, Flame, Info, List, Quote, TriangleAlert } from '@lucide/svelte';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { calloutLook, colored, noteMarkdown, type Block, type Inline } from '#lib/note-markdown.ts';
	import type { Node } from '#lib/api.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import { confirm } from './Dialog.svelte';

	/** [find] looks for another file of these by its name; [show] opens it; [picture] is where its picture is. Without them the
	 * files a note names are words. */
	type Files = { find: (name: string, picture?: boolean) => Promise<Node | null>; show: (n: Node) => void; picture: (n: Node) => string };
	let { text, active = true, files }: { text: string; active?: boolean; files?: Files } = $props();
	let parsed = $state.raw<{ source: string; blocks: Block[] | null }>();
	const blocks = $derived(parsed?.source === text ? parsed?.blocks : undefined);

	$effect(() => {
		if (!active || parsed?.source === text) return;
		const source = text;
		const timer = setTimeout(() => {
			const tooLarge = source.length > 200 * 1024 || new TextEncoder().encode(source).length > 200 * 1024;
			parsed = { source, blocks: tooLarge ? null : noteMarkdown(source) };
		}, 150);
		return () => clearTimeout(timer);
	});

	async function open(address: string) {
		if (await confirm({ title: t('Open link?'), body: address, confirm: t('Open link') })) {
			window.open(address, '_blank', 'noopener,noreferrer');
		}
	}

	async function show(name: string) {
		const n = await files!.find(name).catch(() => null);
		if (n) files!.show(n);
		else toasts.error(new Error(t('“{name}” was not found in your files.', { name })));
	}

	const signs = { info: Info, tip: Flame, done: CircleCheck, ask: CircleHelp, warn: TriangleAlert, bad: Bug, example: List, quote: Quote };
	let copied = $state('');
	async function copy(code: string) {
		await navigator.clipboard.writeText(code);
		copied = code;
		setTimeout(() => (copied = ''), 1500);
	}
</script>

{#snippet parts(items: Inline[])}
	{#each items as item}
		{#if item.kind === 'code'}<code>{item.text}</code>
		{:else if item.kind === 'bold'}<strong>{@render parts(item.children)}</strong>
		{:else if item.kind === 'italic'}<em>{@render parts(item.children)}</em>
		{:else if item.kind === 'strike'}<s>{@render parts(item.children)}</s>
		{:else if item.kind === 'mark'}<mark>{@render parts(item.children)}</mark>
		{:else if item.kind === 'tag'}<span class="tag">#{item.text}</span>
		{:else if item.kind === 'foot'}<sup class="text-accent">{item.text}</sup>
		{:else if item.kind === 'link'}
			<button type="button" class="inline text-accent underline underline-offset-2" onclick={() => open(item.address)}>{item.text}</button>
		{:else if item.kind === 'file'}
			{#if !files}<span class="text-accent">{item.text}</span>
			{:else if item.embed}
				{#await files.find(item.name, true).catch(() => null)}
					<span class="text-muted">{item.text}</span>
				{:then n}
					{#if n?.mime?.startsWith('image/')}
						<button type="button" class="my-1 block max-w-full" aria-label={item.text} onclick={() => files.show(n)}><img src={files.picture(n)} alt={item.text} loading="lazy" class="max-h-[70vh] max-w-full rounded-lg" style:width={item.width ? `${item.width}px` : null} /></button>
					{:else if n}
						<button type="button" class="inline-flex items-center gap-1.5 rounded-md bg-hover px-2 py-0.5" onclick={() => files.show(n)}><FileText size={15} />{item.text}</button>
					{:else}<span class="text-muted">{item.text}</span>{/if}
				{/await}
			{:else}<button type="button" class="inline text-accent underline-offset-2 hover:underline" onclick={() => show(item.name)}>{item.text}</button>{/if}
		{:else if item.kind === 'text'}{item.text}{/if}
	{/each}
{/snippet}

{#snippet list(block: Extract<Block, { kind: 'list' }>)}
	<svelte:element this={block.ordered ? 'ol' : 'ul'} class={['space-y-1 ps-6', block.ordered ? 'list-decimal' : 'list-disc']}>
		{#each block.items as item}
			<li value={item.number} class={['whitespace-pre-line', item.checked !== undefined && 'check']}>
				{#if item.checked !== undefined}<input type="checkbox" checked={item.checked} disabled aria-label={item.checked ? t('Checked') : t('Unchecked')} class="me-2 accent-accent" />{/if}<span class={[item.checked && 'text-muted line-through']}>{@render parts(item.parts)}</span>
				{#each item.children as child}<div class="mt-1">{@render list(child)}</div>{/each}
			</li>
		{/each}
	</svelte:element>
{/snippet}

{#snippet all(items: Block[])}
	{#each items as block}
		{#if block.kind === 'code'}
			<div class="code" dir="ltr">
				<div class="flex h-8 items-center justify-between ps-3 pe-1 text-xs text-muted">
					<span>{block.language}</span>
					<button type="button" class="grid size-7 place-items-center rounded hover:bg-hover hover:text-fg" aria-label={t('Copy')} title={t('Copy')} onclick={() => copy(block.text)}>
						{#if copied === block.text}<Check size={14} />{:else}<Copy size={14} />{/if}
					</button>
				</div>
				<pre>{#each colored(block.text, block.language) as part}{#if part.kind === 'plain'}{part.text}{:else}<span class={part.kind}>{part.text}</span>{/if}{/each}</pre>
			</div>
		{:else if block.kind === 'rule'}<hr />
		{:else if block.kind === 'list'}{@render list(block)}
		{:else if block.kind === 'quote'}<blockquote>{@render all(block.blocks)}</blockquote>
		{:else if block.kind === 'callout'}
			{@const look = calloutLook(block.type)}
			{@const Sign = signs[look]}
			{#snippet title()}<Sign size={17} class="shrink-0" /><span class="min-w-0">{@render parts(block.title)}</span>{/snippet}
			{#if block.open === undefined}
				<div class="callout {look}" role="note"><div class="title">{@render title()}</div>{#if block.blocks.length}<div class="body">{@render all(block.blocks)}</div>{/if}</div>
			{:else}
				<details class="callout {look}" open={block.open}><summary class="title">{@render title()}<ChevronRight size={16} class="fold" /></summary><div class="body">{@render all(block.blocks)}</div></details>
			{/if}
		{:else if block.kind === 'table'}
			<div class="overflow-x-auto rounded-lg border border-line">
				<table>
					<thead><tr>{#each block.head as cell, i}<th style:text-align={block.align[i]}>{@render parts(cell)}</th>{/each}</tr></thead>
					<tbody>{#each block.rows as row}<tr>{#each row as cell, i}<td style:text-align={block.align[i]}>{@render parts(cell)}</td>{/each}</tr>{/each}</tbody>
				</table>
			</div>
		{:else if block.kind === 'properties'}
			<dl class="properties">{#each block.values as [name, value]}<dt>{name}</dt><dd>{value || '–'}</dd>{/each}</dl>
		{:else if block.kind === 'footnote'}<p class="text-sm text-muted"><sup class="me-1">{block.label}</sup>{@render parts(block.parts)}</p>
		{:else if block.kind === 'paragraph'}<p class="whitespace-pre-line">{@render parts(block.parts)}</p>
		{:else}<svelte:element this={block.kind}>{@render parts(block.parts)}</svelte:element>{/if}
	{/each}
{/snippet}

{#if active && blocks === null}
	<div class="whitespace-pre-wrap break-words leading-relaxed">{text}</div>
{:else if active && blocks}
	<div class="note-preview">{@render all(blocks)}</div>
{/if}

<style>
	.note-preview { line-height: 1.65; overflow-wrap: anywhere; }
	.note-preview, blockquote, .body { display: flex; flex-direction: column; gap: .8rem; }
	.check { list-style: none; margin-inline-start: -1.4rem; }
	.check .check { margin-inline-start: 0; }
	h1, h2, h3, h4, h5, h6 { font-weight: 650; line-height: 1.3; letter-spacing: -.01em; margin-top: .9rem; }
	:is(h1, h2, h3, h4, h5, h6):first-child { margin-top: 0; }
	h1 { font-size: 1.75rem; } h2 { font-size: 1.42rem; } h3 { font-size: 1.2rem; } h4 { font-size: 1.05rem; } h5, h6 { font-size: 1rem; }
	h6 { color: var(--kc-muted); }
	hr { border-color: var(--kc-line); margin-block: .5rem; width: 100%; }
	code { background: var(--kc-hover); border-radius: 5px; padding: .1em .35em; font-family: var(--font-mono, monospace); font-size: .88em; }
	mark { background: color-mix(in srgb, #ffd400 38%, transparent); color: inherit; border-radius: 3px; padding-inline: .1em; }
	.tag { background: var(--kc-accent-soft); color: var(--kc-accent); border-radius: 999px; padding: .1em .6em; font-size: .88em; }
	blockquote { border-inline-start: 3px solid var(--kc-accent); padding-inline-start: 1rem; color: var(--kc-muted); }
	.code { background: var(--kc-hover); border-radius: 10px; }
	pre { overflow-x: auto; padding: 0 .9rem .8rem; font-family: var(--font-mono, monospace); font-size: .85rem; line-height: 1.55; overflow-wrap: normal; }
	.comment { color: var(--kc-muted); font-style: italic; } .string { color: var(--kc-success); } .number { color: var(--kc-warning); } .word { color: var(--kc-accent); }
	table { width: 100%; border-collapse: collapse; font-size: .94em; overflow-wrap: normal; }
	th, td { padding: .45rem .8rem; border-block-end: 1px solid var(--kc-line); vertical-align: top; min-width: 5rem; }
	th { background: var(--kc-hover); font-weight: 600; }
	tr:last-child td { border-block-end: 0; }
	th:not(:last-child), td:not(:last-child) { border-inline-end: 1px solid var(--kc-line); }
	.properties { display: grid; grid-template-columns: minmax(6rem, max-content) 1fr; gap: .3rem 1.2rem; border: 1px solid var(--kc-line); border-radius: 10px; padding: .7rem 1rem; font-size: .9em; }
	dt { color: var(--kc-muted); }
	.callout { --tone: var(--kc-accent); background: color-mix(in srgb, var(--tone) 11%, transparent); border-radius: 10px; padding: .7rem 1rem; }
	.title { display: flex; align-items: center; gap: .55rem; font-weight: 600; color: var(--tone); }
	.body { margin-top: .5rem; }
	summary { cursor: pointer; list-style: none; }
	summary :global(.fold) { transition: transform .15s; }
	details[open] :global(.fold) { transform: rotate(90deg); }
	.tip { --tone: #0f9ba8; } .done { --tone: var(--kc-success); } .ask, .warn { --tone: var(--kc-warning); } .bad { --tone: var(--kc-danger); } .example { --tone: #8b63d9; } .quote { --tone: var(--kc-muted); }
</style>
