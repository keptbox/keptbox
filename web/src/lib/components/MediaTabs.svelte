<script lang="ts">
	// Photos and Videos as one place (K1311), with the app's tabs: All, Photos, Videos, Albums. Pills with their
	// icons, the one shown filled; on a phone the four share its width, their icons left out, so all are in
	// sight. The Map is a page of its own in the side menu again (K1729).
	import { BookImage, Film, Image, LayoutGrid } from '@lucide/svelte';
	import { page } from '$app/state';
	import { t } from '#lib/i18n/index.svelte.ts';

	const tabs = [
		{ href: '/type/media', label: 'All', icon: LayoutGrid },
		{ href: '/type/images', label: 'Photos', icon: Image },
		{ href: '/type/videos', label: 'Videos', icon: Film },
		{ href: '/albums', label: 'Albums', icon: BookImage } // K301, as the app's tabs
	];
</script>

<nav class="flex shrink-0 gap-1.5 px-4 pb-3 sm:gap-2 md:px-6" aria-label={t('Photos')} data-media-tabs>
	{#each tabs as tab (tab.href)}
		{@const on = page.url.pathname === tab.href || (tab.href === '/albums' && page.url.pathname.startsWith('/albums/'))}
		<a
			href={tab.href}
			aria-current={on ? 'page' : undefined}
			aria-label={t(tab.label)}
			class={['flex h-9 min-w-0 items-center justify-center gap-2 rounded-full border px-1 text-[13px] font-medium transition-colors max-sm:flex-1 sm:shrink-0 sm:px-4 sm:text-sm', on ? 'border-accent bg-accent text-accent-fg' : 'border-line bg-bg text-muted hover:border-line-strong hover:text-fg']}
			data-media-tab
		>
			<tab.icon size={16} class="shrink-0 max-sm:hidden" /><span class="truncate">{t(tab.label)}</span>
		</a>
	{/each}
</nav>
