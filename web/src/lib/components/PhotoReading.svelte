<script lang="ts">
	// What is looked for in one's own photos (ADR 0082): two rows of the Photos settings.
	import { onMount } from 'svelte';
	import { api, type PhotoReading } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import { confirm } from './Dialog.svelte';

	let now = $state<PhotoReading | null>(null);
	let busy = $state(false);
	onMount(() => void api.photoReading().then((got) => (now = got), () => {}));

	const rows = $derived([
		{ kind: 'people' as const, title: t('People in photos'), about: t('Groups the faces in your photos, so that you can name them.'), gone: t('The people found in your photos and the names you gave them are deleted. The photos stay.') },
		{ kind: 'texts' as const, title: t('Text in photos'), about: t('Search finds your photos by what is written in them.'), gone: t('The text read in your photos is deleted. The photos stay.') }
	]);

	async function choose(kind: 'people' | 'texts', title: string, gone: string, box: HTMLInputElement) {
		const on = box.checked;
		busy = true;
		try {
			if (on || (await confirm({ title: t('Turn off {name}?', { name: title }), body: gone, confirm: t('Turn off'), danger: true }))) {
				await api.setPhotoReading({ [kind]: on });
				now![kind].on = on;
			}
		} catch (e) {
			toasts.error(e);
		} finally {
			box.checked = now![kind].on;
			busy = false;
		}
	}
</script>

{#if now}
	{#each rows as row (row.kind)}
		<label class="flex items-center gap-3 px-3 py-2.5">
			<span class="min-w-0 flex-1">
				<span class="block font-medium">{row.title}</span>
				<span class="block text-sm text-muted">{row.about}</span>
				{#if !now[row.kind].server}<span class="block text-sm text-muted">{t('The administrator has not turned this on.')}</span>{/if}
			</span>
			<input
				type="checkbox"
				class="size-5 shrink-0 accent-accent"
				disabled={busy}
				checked={now[row.kind].on}
				onchange={(e) => choose(row.kind, row.title, row.gone, e.currentTarget)}
			/>
		</label>
	{/each}
{/if}
