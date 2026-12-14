<script lang="ts">
	import FolderView from '#lib/components/FolderView.svelte';
	import { session } from '#lib/session.svelte.ts';
</script>

<FolderView folderId={session.me!.root_id} />
