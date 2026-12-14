<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import { page } from '$app/state';
</script>

<div class="flex flex-1 flex-col items-center justify-center gap-2 py-24 text-center">
	<p class="text-sm font-medium text-faint">{page.status}</p>
	<h1 class="text-lg font-semibold">{page.error?.message ?? t('Something went wrong')}</h1>
	<a href="/" class="mt-2 text-accent hover:underline">{t('Back to My files')}</a>
</div>
