<script lang="ts">
	import { page } from '$app/state';
	import FolderView from '#lib/components/FolderView.svelte';
</script>

<FolderView folderId={page.params.id!} />
