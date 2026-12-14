<script lang="ts">
	// A security fix, at the top of every page an administrator opens (ADR 0049), put away until the next
	// version. Any other new version is said quietly by the version in the sidebar (2026-12-06, the owner:
	// inform, do not impose). Loads what is known for both.
	import { t } from '#lib/i18n/index.svelte.ts';
	import { X } from '@lucide/svelte';
	import { onMount } from 'svelte';
	import { copyAndSay } from '#lib/clipboard.ts';
	import { commands, updates } from '#lib/updates.svelte.ts';

	onMount(() => {
		updates.load();
		const again = setInterval(() => updates.load(), 6 * 3600_000); // the server asks once a day
		return () => clearInterval(again);
	});

	const latest = $derived(updates.strip);
	const how = $derived(updates.info?.how ?? 'command');
	const command = $derived(how === 'container' ? commands.container : commands.command);
</script>

{#if latest}
	<div
		role="status"
		data-update-strip
		class={['flex shrink-0 flex-wrap items-center gap-x-3 gap-y-1.5 border-b px-4 py-2 text-sm md:px-6', latest.important ? 'border-danger/40 bg-danger/5' : 'border-line bg-accent-soft']}
	>
		<span>
			{#if latest.important}<strong class="me-1 text-danger">{t('Important:')}</strong>{/if}
			{latest.important ? t('KeptBox {version} fixes a security flaw.', { version: latest.version }) : t('KeptBox {version} is out.', { version: latest.version })}
			{#if latest.url}<a href={latest.url} rel="noreferrer" target="_blank" class="ms-1 font-medium underline underline-offset-2">{t('What changed')}</a>{/if}
		</span>
		<span class="ms-auto flex items-center gap-2">
			{#if how === 'button'}
				<button type="button" disabled={updates.installing} class="h-8 rounded-md bg-accent px-3 font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-60" onclick={() => updates.install()}>
					{updates.installing ? t('Updating…') : t('Update now')}
				</button>
			{:else}
				<code class="rounded bg-bg px-2 py-1 font-mono text-xs">{command}</code>
				<button type="button" class="h-8 rounded-md border border-line-strong bg-bg px-3 hover:bg-hover" onclick={() => copyAndSay(command)}>{t('Copy')}</button>
			{/if}
			<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Hide until the next version')} title={t('Hide until the next version')} onclick={() => updates.hide()}>
				<X size={16} />
			</button>
		</span>
	</div>
{/if}
