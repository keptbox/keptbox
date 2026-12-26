<script lang="ts">
	// Which kinds of files an upload link takes (ADR 0112): every kind, a group, PDF, or endings one types.
	import { untrack } from 'svelte';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { readEndings } from '#lib/endings.ts';
	import { sayKinds, type FileKinds } from '#lib/fileKinds.ts';

	let { kinds = $bindable(null) }: { kinds: FileKinds } = $props();
	const start = untrack(() => (kinds?.length ? kinds : null));
	// A group with something beside it can only come from the API: it is kept as it is until another is chosen.
	const mixed = start !== null && start.length > 1 && start.some((k) => !k.startsWith('.'));
	const of = (k: FileKinds) => (k === null ? '' : mixed ? 'keep' : k.length === 1 && ['media', 'audio', 'documents', '.pdf'].includes(k[0]) ? k[0] : 'typed');
	let choice = $state(of(start));
	let typed = $state(untrack(() => (of(start) === 'typed' ? start!.map((k) => k.slice(1)).join(', ') : '')));
	let field = $state<HTMLInputElement>();

	function set() {
		if (choice === 'typed') {
			const read = readEndings(typed);
			field?.setCustomValidity(read ? '' : t('Endings of names, for example: zip, stl'));
			if (read) kinds = read;
		} else kinds = choice === '' ? null : choice === 'keep' ? start : [choice];
	}
	// The field is there only once "Other" is chosen, and empty it is not an answer.
	$effect(() => {
		if (field) set();
	});
</script>

<div class="flex flex-col gap-1.5">
	<label class="flex flex-col gap-1.5">
		<span class="font-medium">{t('Kinds of files')}</span>
		<select bind:value={choice} onchange={set} class="h-9 rounded-md border border-line-strong bg-bg px-2">
			<option value="">{t('All files')}</option>
			{#if mixed}<option value="keep">{sayKinds(start)}</option>{/if}
			<option value="media">{t('Photos and videos')}</option>
			<option value="audio">{t('Audio and music')}</option>
			<option value="documents">{t('Documents')}</option>
			<option value=".pdf">{t('Only PDF')}</option>
			<option value="typed">{t('Other endings…')}</option>
		</select>
	</label>
	{#if choice === 'typed'}
		<input
			bind:this={field}
			bind:value={typed}
			oninput={set}
			required
			maxlength="600"
			autocomplete="off"
			autocapitalize="off"
			spellcheck="false"
			aria-label={t('Endings')}
			placeholder="zip, stl"
			class="h-9 rounded-md border border-line-strong bg-bg px-2.5"
		/>
	{/if}
</div>
