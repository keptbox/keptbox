<script lang="ts" module>
	// Whose password is asked: only the account's is the browser's business, to fill in and to keep.
	type Secret = 'account' | 'other';

	export type DialogRequest =
		| { kind: 'prompt'; title: string; body?: string; label: string; value: string; confirm: string; selectStem?: boolean; secret?: Secret; resolve: (v: string | null) => void }
		| { kind: 'confirm'; title: string; body: string; confirm: string; danger?: boolean; other?: string; resolve: (v: boolean | 'other') => void };

	let current = $state<DialogRequest | null>(null);

	/** Asks for a line of text, or with secret a password. Resolves to null when cancelled. */
	export function prompt(opts: { title: string; body?: string; label: string; value?: string; confirm?: string; selectStem?: boolean; secret?: Secret }) {
		return new Promise<string | null>((resolve) => {
			current = { kind: 'prompt', value: '', confirm: t('Save'), ...opts, resolve };
		});
	}

	/** Asks for confirmation. */
	export function confirm(opts: { title: string; body: string; confirm: string; danger?: boolean }) {
		return new Promise<boolean>((resolve) => {
			current = { kind: 'confirm', ...opts, resolve: (v) => resolve(v === true) };
		});
	}

	/** Asks which of two ways: true for [confirm], 'other' for [other], false when cancelled. */
	export function either(opts: { title: string; body: string; confirm: string; other: string }) {
		return new Promise<boolean | 'other'>((resolve) => {
			current = { kind: 'confirm', ...opts, resolve };
		});
	}
</script>

<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import PasswordInput from './PasswordInput.svelte';

	let dialog = $state<HTMLDialogElement>();
	let value = $state('');

	$effect(() => {
		if (!current || !dialog) return;
		if (current.kind === 'prompt') value = current.value;
		dialog.showModal();
		if (current.kind === 'prompt') {
			queueMicrotask(() => {
				const input = dialog?.querySelector('input');
				if (!input || current?.kind !== 'prompt') return;
				input.focus();
				const dot = value.lastIndexOf('.');
				if (current.selectStem && dot > 0) input.setSelectionRange(0, dot);
				else input.select();
			});
		}
	});

	function close(ok: boolean | 'other') {
		const req = current;
		current = null;
		dialog?.close();
		if (!req) return;
		// Spaces around a password are part of it.
		if (req.kind === 'prompt') req.resolve(ok === true && value.trim() ? (req.secret ? value : value.trim()) : null);
		else req.resolve(ok);
	}
</script>

<dialog
	bind:this={dialog}
	aria-labelledby="kb-dialog-title"
	class="m-auto w-[min(34rem,calc(100vw-2rem))] rounded-xl border border-line bg-bg p-0 text-fg shadow-pop backdrop:bg-black/40"
	oncancel={(e) => {
		e.preventDefault();
		close(false);
	}}
>
	{#if current}
		<form
			method="dialog"
			class="p-5"
			onsubmit={(e) => {
				e.preventDefault();
				close(true);
			}}
		>
			<h2 id="kb-dialog-title" class="text-base font-semibold">{current.title}</h2>
			{#if current.kind === 'prompt'}
				{#if current.body}<p class="mt-2 text-sm leading-relaxed text-muted">{current.body}</p>{/if}
				<label class="mt-4 block">
					<span class="sr-only">{current.label}</span>
					{#if current.secret}
						<PasswordInput bind:value class="h-10 rounded-md border border-line-strong bg-bg px-3 focus:border-accent focus:outline-none" autocomplete={current.secret === 'account' ? 'current-password' : 'off'} />
					{:else}
						<input bind:value class="h-10 w-full rounded-md border border-line-strong bg-bg px-3 focus:border-accent focus:outline-none" autocomplete="off" spellcheck="false" />
					{/if}
				</label>
			{:else}
				<p class="mt-2 leading-relaxed text-muted">{current.body}</p>
			{/if}
			<div class="mt-5 flex flex-wrap justify-end gap-2">
				<button type="button" class="h-9 rounded-md px-4 text-muted hover:bg-hover hover:text-fg" onclick={() => close(false)}>
					{t('Cancel')}
				</button>
				{#if current.kind === 'confirm' && current.other}
					<button type="button" class="h-9 rounded-md border border-line-strong px-4 font-medium hover:bg-hover" onclick={() => close('other')}>{current.other}</button>
				{/if}
				<button
					type="submit"
					class={[
						'h-9 rounded-md px-4 font-medium',
						current.kind === 'confirm' && current.danger ? 'bg-danger text-white hover:opacity-90' : 'bg-accent text-accent-fg hover:bg-accent-hover'
					]}
				>
					{current.confirm}
				</button>
			</div>
		</form>
	{/if}
</dialog>
