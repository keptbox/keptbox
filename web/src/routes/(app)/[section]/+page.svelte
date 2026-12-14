<script lang="ts">
	import SectionPage from '#lib/components/SectionPage.svelte';
	import { sectionFor } from '#lib/nav.ts';

	let { data } = $props();
	const section = $derived(sectionFor(data.href)!);
</script>

<SectionPage {section} />
