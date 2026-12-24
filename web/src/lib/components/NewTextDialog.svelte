<script lang="ts">
	import { beforeNavigate, goto } from '$app/navigation';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { Bold, Code, CodeXml, Heading1, Heading2, Heading3, IndentDecrease, IndentIncrease, Italic, Link, List, ListChecks, ListOrdered, Minus, Quote, Redo2, Strikethrough, Undo2, X } from '@lucide/svelte';
	import { onMount, tick, untrack } from 'svelte';
	import { uploads } from '#lib/uploads.svelte.ts';
	import { session } from '#lib/session.svelte.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import { continueList, format, markdownName, preserveLineEndings, remember, textCounts, type Command, type Selection } from '#lib/text-editor.ts';
	import type { Node } from '#lib/api.ts';
	import { either, prompt } from './Dialog.svelte';
	import NoteMarkdown from './NoteMarkdown.svelte';
	import { textDrafts } from '#lib/text-drafts.ts';

	let { folderId, node, initial = '', bom = false, onclose, onsaved }: {
		folderId: string; node?: Node; initial?: string; bom?: boolean; onclose: () => void; onsaved?: () => void;
	} = $props();

	const original = untrack(() => initial);
	const initialText = original.replace(/\r\n?/g, '\n');
	const initialName = untrack(() => node?.name ?? t('New document.md'));
	const account = untrack(() => session.me?.user.id);
	const draftKey = untrack(() => account ? textDrafts.key(account, node?.id ?? folderId, node !== undefined) : '');
	let dialog = $state<HTMLDialogElement>();
	let area = $state<HTMLTextAreaElement>();
	let visibleHeight = $state<number>();
	let visibleTop = $state(0);
	let name = $state(initialName);
	let draftRev = untrack(() => node?.rev);
	let words = $state(initialText);
	let preview = $state(false);
	let saving = $state(false);
	let asking = $state(false);
	let undo = $state.raw<Selection[]>([]);
	let redo = $state.raw<Selection[]>([]);
	let lastSelection: Selection = { text: initialText, start: 0, end: 0 };
	let beforeInput: Selection | undefined;
	let compositionStart: Selection | undefined;
	let compositionEnded = false;
	let savedDraft: string | null = null;
	let draftFailed = $state(false);
	let restored = $state(false);
	const fileName = $derived(name.includes('.') ? name : name + '.md');
	const markdown = $derived(markdownName(fileName));
	const dirty = $derived(restored || name !== initialName || words !== initialText);
	let count = $state(textCounts(initialText));

	$effect(() => {
		const text = words;
		const timer = setTimeout(() => { count = textCounts(text); }, 250);
		return () => clearTimeout(timer);
	});

	$effect(() => {
		if (!dirty) return;
		function warn(event: BeforeUnloadEvent) {
			event.preventDefault();
			event.returnValue = true;
		}
		window.addEventListener('beforeunload', warn);
		return () => window.removeEventListener('beforeunload', warn);
	});
	const tools = $derived([
		{ command: 'bold', label: t('Bold'), icon: Bold },
		{ command: 'italic', label: t('Italic'), icon: Italic },
		{ command: 'strike', label: t('Strikethrough'), icon: Strikethrough },
		{ command: 'h1', label: t('Heading 1'), icon: Heading1 },
		{ command: 'h2', label: t('Heading 2'), icon: Heading2 },
		{ command: 'h3', label: t('Heading 3'), icon: Heading3 },
		{ command: 'bullet', label: t('Bulleted list'), icon: List },
		{ command: 'number', label: t('Numbered list'), icon: ListOrdered },
		{ command: 'check', label: t('Checklist'), icon: ListChecks },
		{ command: 'quote', label: t('Quote'), icon: Quote },
		{ command: 'code', label: t('Inline code'), icon: Code },
		{ command: 'block', label: t('Code block'), icon: CodeXml },
		{ command: 'link', label: t('Insert link'), icon: Link },
		{ command: 'rule', label: t('Horizontal rule'), icon: Minus },
		{ command: 'indent', label: t('Indent'), icon: IndentIncrease },
		{ command: 'outdent', label: t('Outdent'), icon: IndentDecrease }
	] as const);

	onMount(() => {
		dialog?.showModal();
		void restore();
		const viewport = window.visualViewport;
		if (!viewport) return;
		function layout() {
			visibleHeight = viewport!.height;
			visibleTop = viewport!.offsetTop;
		}
		layout();
		viewport.addEventListener('resize', layout);
		viewport.addEventListener('scroll', layout);
		return () => {
			viewport.removeEventListener('resize', layout);
			viewport.removeEventListener('scroll', layout);
		};
	});

	function forgetDraft() {
		if (!draftKey || savedDraft === null) return;
		try {
			textDrafts.remove(draftKey, savedDraft);
			savedDraft = null;
			draftFailed = false;
		} catch { draftFailed = true; }
	}

	async function restore() {
		if (!draftKey) return;
		try {
			const raw = textDrafts.read(draftKey);
			if (!raw) return;
			const saved = JSON.parse(raw);
			if (typeof saved.name !== 'string' || typeof saved.text !== 'string') return;
			savedDraft = raw;
			asking = true;
			const choice = await either({
				title: t('Restore draft?'), body: t('Unsaved changes were kept on this device.'),
				confirm: t('Restore draft'), other: t('Discard draft')
			});
			asking = false;
			if (choice === 'other') forgetDraft();
			else if (choice) {
				if (node && Number.isInteger(saved.rev)) {
					draftRev = saved.rev;
					restored = draftRev !== node.rev;
				}
				if (!node) name = saved.name;
				apply({ text: saved.text, start: saved.text.length, end: saved.text.length });
			} else onclose();
		} catch { asking = false; draftFailed = true; }
	}

	function keepDraft() {
		if (!draftKey || session.me?.user.id !== account) return;
		if (!dirty) { forgetDraft(); return; }
		try {
			savedDraft = textDrafts.write(draftKey, { name, text: words, rev: draftRev });
			draftFailed = false;
		} catch { draftFailed = true; }
	}

	function selection(): Selection {
		return area ? { text: words, start: area.selectionStart, end: area.selectionEnd } : lastSelection;
	}

	async function write(value: Selection) {
		words = value.text;
		lastSelection = value;
		keepDraft();
		await tick();
		area?.focus();
		area?.setSelectionRange(value.start, value.end);
	}

	function apply(value: Selection) {
		if (value.text !== words) {
			undo = remember(undo, selection());
			redo = [];
		}
		void write(value);
	}

	function capture(e: InputEvent) {
		if (e.inputType === 'historyUndo' || e.inputType === 'historyRedo') {
			if (e.cancelable) { e.preventDefault(); history(e.inputType === 'historyRedo'); }
			return;
		}
		if (compositionStart || e.isComposing) return;
		beforeInput = selection();
		if (e.inputType !== 'insertLineBreak' || !e.cancelable) return;
		const continued = continueList(beforeInput);
		if (continued) { e.preventDefault(); apply(continued); }
	}

	function changed(e: Event) {
		if (!area) return;
		if (e instanceof InputEvent && (e.inputType === 'historyUndo' || e.inputType === 'historyRedo')) { history(e.inputType === 'historyRedo'); return; }
		if (area.value !== words) {
			const compositionInput = e instanceof InputEvent &&
				(e.isComposing || e.inputType === 'insertCompositionText' || e.inputType === 'insertFromComposition');
			if (!compositionStart && !(compositionEnded && compositionInput)) {
				undo = remember(undo, beforeInput ?? lastSelection);
				redo = [];
			}
			words = area.value;
			keepDraft();
		}
		beforeInput = undefined;
		compositionEnded = false;
		lastSelection = selection();
	}

	function compositionBegan() {
		beforeInput = undefined;
		compositionEnded = false;
		compositionStart = selection();
	}

	function compositionFinished() {
		if (!compositionStart) return;
		if (area && area.value !== words) {
			words = area.value;
			keepDraft();
		}
		if (compositionStart.text !== words) {
			undo = remember(undo, compositionStart);
			redo = [];
		}
		compositionStart = undefined;
		compositionEnded = true;
		lastSelection = selection();
	}

	function history(forward: boolean) {
		const source = forward ? redo : undo;
		const value = source.at(-1);
		if (!value) { if (area) area.value = words; return; }
		if (forward) { undo = remember(undo, selection()); redo = source.slice(0, -1); }
		else { redo = remember(redo, selection()); undo = source.slice(0, -1); }
		void write(value);
	}

	function keydown(e: KeyboardEvent) {
		if (e.isComposing || compositionStart) return;
		const key = e.key.toLowerCase();
		if ((e.metaKey || e.ctrlKey) && (key === 'z' || key === 'y')) {
			e.preventDefault();
			history(key === 'y' || e.shiftKey);
		}
	}

	async function rename() {
		const next = await prompt({ title: t('Rename'), label: t('Name'), value: name, confirm: t('Save'), selectStem: true });
		if (next) { name = next; keepDraft(); }
	}

	async function save(): Promise<boolean> {
		saving = true;
		try {
			const contents = (bom ? '\uFEFF' : '') + (words === initialText ? original : preserveLineEndings(original, words));
			const file = new File([contents], fileName, { type: markdown ? 'text/markdown' : 'text/plain' });
			if (node) await uploads.revise(file, { ...node, rev: draftRev ?? node.rev });
			else await uploads.send(file, folderId);
			forgetDraft();
			name = initialName;
			words = initialText;
			restored = false;
			onsaved?.();
			return true;
		} catch (error) {
			toasts.error(error);
			return false;
		} finally { saving = false; }
	}

	async function leave(next = onclose) {
		if (saving || asking) return;
		if (dirty) {
			asking = true;
			const choice = await either({ title: t('Save changes?'), body: t('This document has unsaved changes.'), confirm: t('Save'), other: t('Don\'t save') });
			asking = false;
			if (choice === 'other') {
				forgetDraft();
				name = initialName;
				words = initialText;
				restored = false;
			} else if (choice !== true || !(await save())) return;
		}
		next();
	}

	beforeNavigate((navigation) => {
		if (navigation.willUnload || (!dirty && !saving && !asking)) return;
		navigation.cancel();
		if (navigation.to) {
			const url = navigation.to.url;
			const delta = navigation.type === 'popstate' ? navigation.delta : 0;
			void leave(() => {
				onclose();
				if (delta) window.history.go(delta);
				else void goto(url);
			});
		}
	});

	async function switchMode(value: boolean) {
		lastSelection = selection();
		preview = value;
		if (!value) await write(lastSelection);
	}
</script>

<dialog
	bind:this={dialog}
	aria-label={node ? t('Edit {name}', { name: node.name }) : t('New text document')}
	style:--editor-height={visibleHeight === undefined ? '100dvh' : `${visibleHeight}px`}
	style:--editor-top={`${visibleTop}px`}
	class="editor-dialog m-auto w-[min(52rem,calc(100vw-2rem))] rounded-xl border border-line bg-bg p-0 text-fg shadow-pop backdrop:bg-black/40"
	oncancel={(e) => { e.preventDefault(); void leave(); }}
>
	<div class="flex h-full flex-col">
		<header class="flex shrink-0 items-center gap-2 border-b border-line px-4 py-3">
			<button type="button" class="grid size-9 shrink-0 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Close')} disabled={saving} onclick={() => leave()}><X size={19} /></button>
			{#if node}<h2 class="me-auto truncate font-semibold">{name}</h2>
			{:else}<button type="button" class="me-auto truncate rounded-md px-2 py-1 text-start font-semibold hover:bg-hover" title={t('Rename')} aria-label={t('Rename {name}', { name })} disabled={saving} onclick={rename}>{name}</button>{/if}
			<button type="button" class="h-9 shrink-0 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-50" disabled={saving || (node !== undefined && !dirty)} onclick={async () => { if (await save()) onclose(); }}>{saving ? t('Saving…') : t('Save')}</button>
		</header>

		{#if markdown}
			<div role="group" aria-label={t('Editor mode')} class="mx-auto my-3 flex shrink-0 gap-0.5 rounded-lg bg-hover p-0.5 text-sm">
				<button type="button" class="rounded-md px-4 py-1.5 aria-pressed:bg-bg aria-pressed:shadow-sm" aria-pressed={!preview} onclick={() => switchMode(false)}>{t('Edit')}</button>
				<button type="button" class="rounded-md px-4 py-1.5 aria-pressed:bg-bg aria-pressed:shadow-sm" aria-pressed={preview} onclick={() => switchMode(true)}>{t('Preview')}</button>
			</div>
		{/if}
		{#if markdown}
			<div hidden={!preview} class="min-h-0 flex-1 overflow-auto px-5 py-3"><div class="mx-auto max-w-[68ch]"><NoteMarkdown text={words} active={preview} /></div></div>
		{/if}
		{#if !markdown || !preview}
			<!-- svelte-ignore a11y_autofocus -->
			<textarea bind:this={area} value={words} autofocus aria-label={t('Text')} placeholder={t('Write here')} readonly={saving}
				onbeforeinput={capture} oninput={changed} onkeydown={keydown} oncompositionstart={compositionBegan} oncompositionend={compositionFinished} onselect={() => { lastSelection = selection(); }}
				class="mx-auto min-h-0 w-full max-w-[72ch] flex-1 resize-none rounded-none bg-bg px-5 py-4 text-base leading-relaxed focus-visible:outline-none"></textarea>
		{/if}
		{#if draftFailed}<p role="status" class="shrink-0 px-4 text-xs text-muted">{t('Could not keep the draft on this device.')}</p>{/if}
		<p class="shrink-0 px-4 py-1 text-end text-xs tabular-nums text-muted">{t('{words} words · {characters} characters', count)}</p>
		{#if !markdown || !preview}
			<div role={markdown ? 'toolbar' : 'group'} aria-label={t('Text editing tools')} class="flex shrink-0 gap-0.5 overflow-x-auto border-t border-line bg-subtle px-3 py-2">
				<button type="button" class="tool" aria-label={t('Undo')} title={t('Undo')} disabled={saving || !undo.length} onpointerdown={(e) => e.preventDefault()} onclick={() => history(false)}><Undo2 size={18} /></button>
				<button type="button" class="tool" aria-label={t('Redo')} title={t('Redo')} disabled={saving || !redo.length} onpointerdown={(e) => e.preventDefault()} onclick={() => history(true)}><Redo2 size={18} /></button>
				{#if markdown}
					<span class="mx-1 w-px shrink-0 bg-line"></span>
					{#each tools as { command, label, icon: Icon }}
						<button type="button" class="tool" aria-label={label} title={label} disabled={saving} onpointerdown={(e) => e.preventDefault()} onclick={() => apply(format(selection(), command as Command))}><Icon size={18} /></button>
					{/each}
				{/if}
			</div>
		{/if}
	</div>
</dialog>

<style>
	.editor-dialog { height: min(46rem, calc(var(--editor-height) - 2rem)); }
	@media (width < 40rem), (pointer: coarse) and (height < 35rem) {
		.editor-dialog {
			inset: var(--editor-top) 0 auto;
			width: 100%;
			height: var(--editor-height);
			max-width: none;
			max-height: none;
			margin: 0;
			border-radius: 0;
		}
	}
	.tool {
		display: grid;
		flex: 0 0 2.4rem;
		height: 2.4rem;
		place-items: center;
		border-radius: .375rem;
	}
	.tool:hover:enabled { background: var(--color-hover); }
	.tool:disabled { opacity: .4; }
</style>
