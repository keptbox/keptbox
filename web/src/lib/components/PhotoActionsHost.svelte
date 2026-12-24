<script lang="ts">
	// The pickers the photo actions open (K1732): one place for Photos, albums and people.
	import { t } from '#lib/i18n/index.svelte.ts';
	import { moveNodes, photoDialogs } from '#lib/photoActions.svelte.ts';
	import AddToAlbum from './AddToAlbum.svelte';
	import FolderPicker from './FolderPicker.svelte';
	import ItemsLinkDialog from './ItemsLinkDialog.svelte';
	import ItemsPeopleDialog from './ItemsPeopleDialog.svelte';
	import ShareDialog from './ShareDialog.svelte';

	// What is to be done after is taken before the picker goes: its job is gone with it.
	function finish(close: () => void, after?: () => void) {
		close();
		after?.();
	}
</script>

{#if photoDialogs.peopleFor}
	<ItemsPeopleDialog items={photoDialogs.peopleFor} onclose={() => (photoDialogs.peopleFor = null)} />
{/if}
{#if photoDialogs.linkFor?.length === 1}
	<ShareDialog node={photoDialogs.linkFor[0]} onclose={() => (photoDialogs.linkFor = null)} />
{:else if photoDialogs.linkFor}
	<ItemsLinkDialog items={photoDialogs.linkFor} onclose={() => (photoDialogs.linkFor = null)} />
{/if}

{#if photoDialogs.albumFor}
	{@const job = photoDialogs.albumFor}
	<AddToAlbum items={job.ids} kind={job.kind} onclose={() => finish(() => (photoDialogs.albumFor = null), job.after)} />
{/if}
{#if photoDialogs.moveFor}
	{@const job = photoDialogs.moveFor}
	<FolderPicker
		title={t('Move to…')}
		action={t('Move here')}
		skip={job.items.map((n) => n.id)}
		onclose={() => (photoDialogs.moveFor = null)}
		onpick={(folder) => {
			const { items, after } = job;
			photoDialogs.moveFor = null;
			moveNodes(items, folder, after);
		}}
	/>
{/if}
