<script lang="ts">
	import { locale, t } from '#lib/i18n/index.svelte.ts';
	import { afterNavigate, beforeNavigate, goto } from '$app/navigation';
	import { page } from '$app/state';
	import { Check, CircleHelp, Keyboard, LogOut, Menu as MenuIcon, Monitor, Moon, Palette, Search, Settings, ShieldCheck, SlidersHorizontal, Sun } from '@lucide/svelte';
	import { session } from '#lib/session.svelte.ts';
	import { theme } from '#lib/theme.svelte.ts';
	import { uploads } from '#lib/uploads.svelte.ts';
	import { textDrafts } from '#lib/text-drafts.ts';
	import { confirm } from './Dialog.svelte';
	import { docs } from '#lib/project.ts';
	import { showShortcuts } from './Shortcuts.svelte';
	import Menu from './Menu.svelte';
	import SearchFilters from './SearchFilters.svelte';
	import { anyFilter, filtersFrom, narrows, noFilters, searchURL, type SearchFilters as Filters } from '#lib/searchFilters.ts';

	let { onmenu }: { onmenu: () => void } = $props();
	let search: HTMLInputElement;
	let userMenu = $state<{ x: number; y: number } | null>(null);
	let themeMenu = $state<{ x: number; y: number } | null>(null);
	const initials = $derived(
		(session.me?.user.display_name ?? '?')
			.split(/\s+/)
			.map((w) => w[0])
			.join('')
			.slice(0, 2)
			.toUpperCase()
	);

	async function signOut() {
		if (uploads.active > 0) {
			const ok = await confirm({
				title: t('Sign out?'),
				body: t('Uploads in progress will stop. You can resume them later by adding the same files again.'),
				confirm: t('Sign out'),
				danger: true
			});
			if (!ok) return;
		}
		const account = session.me?.user.id;
		if (account && textDrafts.has(account)) {
			const ok = await confirm({
				title: t('You have unsaved text. Sign out and delete it?'),
				confirm: t('Sign out'),
				danger: true
			});
			if (!ok) return;
		}
		await session.logout().catch(() => {});
		goto('/login');
	}

	// Results follow what is typed, from two characters on. Emptying the box
	// goes back to where the search started, unless a filter still narrows it (K7204).
	let searchFrom = '/';
	let typing: ReturnType<typeof setTimeout>;
	let filtering = $state(false);
	const filters = $derived(page.url.pathname === '/search' ? filtersFrom(page.url.searchParams) : noFilters);
	function onsearchinput() {
		clearTimeout(typing);
		typing = setTimeout(() => {
			const q = search.value.trim();
			const searching = page.url.pathname === '/search';
			if (q.length >= 2) {
				if (!searching) searchFrom = page.url.pathname + page.url.search;
				goto(searchURL(q, filters), { replace: searching, reset: false });
			} else if (q === '' && searching) {
				if (narrows(filters)) goto(searchURL('', filters), { replace: true, reset: false });
				else goto(searchFrom, { reset: false });
			}
		}, 250);
	}

	/** Enter searches at once, also for a single letter, and only once. */
	function onenter() {
		const q = search.value.trim();
		if (!q) return;
		clearTimeout(typing);
		const searching = page.url.pathname === '/search';
		if (!searching) searchFrom = page.url.pathname + page.url.search;
		goto(searchURL(q, filters), { replace: searching, reset: false });
	}

	// Whoever goes somewhere else is not taken back by a search that still waited for more letters.
	beforeNavigate(({ to }) => {
		if (to?.url.pathname !== '/search') clearTimeout(typing);
	});

	function filter(f: Filters) {
		filtering = false;
		clearTimeout(typing);
		const q = search.value.trim();
		if (!q && !narrows(f)) {
			if (page.url.pathname === '/search') goto(searchFrom, { reset: false });
			return;
		}
		if (page.url.pathname !== '/search') searchFrom = page.url.pathname + page.url.search;
		goto(searchURL(q, f), { replace: page.url.pathname === '/search', reset: false });
	}

	afterNavigate(({ to }) => {
		if (!search) return;
		if (to?.url.pathname === '/search') search.value ||= to.url.searchParams.get('q') ?? '';
		else search.value = '';
	});

	function onkeydown(e: KeyboardEvent) {
		if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
			e.preventDefault();
			search.focus();
		}
	}

</script>

<svelte:window {onkeydown} />

<header class="flex h-14 shrink-0 items-center gap-2 border-b border-frame bg-top px-3 md:px-5">
	<button
		type="button"
		class="grid size-9 place-items-center rounded-md text-muted hover:bg-hover hover:text-fg md:hidden"
		aria-label={t('Open menu')}
		onclick={onmenu}
	>
		<MenuIcon size={20} />
	</button>

	<label class="relative flex h-10 max-w-xl flex-1 items-center">
		<Search size={17} class="pointer-events-none absolute start-3 text-faint" />
		<input
			bind:this={search}
			oninput={onsearchinput}
			onkeydown={(e) => {
				if (e.key === 'Enter') onenter();
			}}
			type="search"
			placeholder={t('Search in KeptBox')}
			class="h-full w-full rounded-lg border border-transparent bg-field pe-12 ps-10 placeholder:text-faint sm:pe-26
				hover:border-line focus:border-line-strong focus:bg-bg focus:outline-none"
		/>
		<kbd
			class="pointer-events-none absolute end-12 hidden rounded border border-line px-1.5 py-0.5 font-sans text-[11px] text-faint sm:block"
			>Ctrl K</kbd
		>
		<button
			type="button"
			class={['absolute end-1 grid size-8 place-items-center rounded-md hover:bg-hover hover:text-fg', anyFilter(filters) ? 'text-accent' : 'text-muted']}
			aria-label={t('Search filters')}
			aria-pressed={anyFilter(filters)}
			title={t('Search filters')}
			data-testid="search-filters"
			onclick={(e) => (e.preventDefault(), (filtering = true))}
		>
			<SlidersHorizontal size={17} />
			{#if anyFilter(filters)}<span class="absolute end-1.5 top-1.5 size-1.5 rounded-full bg-accent"></span>{/if}
		</button>
	</label>
	{#if filtering}
		<SearchFilters {filters} onapply={filter} onclose={() => (filtering = false)} />
	{/if}

	<div class="ms-auto flex items-center gap-1">
		<button
			type="button"
			class="grid size-9 place-items-center rounded-md text-muted hover:bg-hover hover:text-fg [@media(pointer:coarse)]:size-11"
			aria-label={t('Theme')}
			aria-haspopup="menu"
			title={t('Theme')}
			onclick={(e) => {
				const r = e.currentTarget.getBoundingClientRect();
				themeMenu = { x: r.right - 200, y: r.bottom + 6 };
			}}
		>
			{#if theme.current === 'light'}
				<Sun size={18} />
			{:else if theme.current === 'dark'}
				<Moon size={18} />
			{:else}
				<Monitor size={18} />
			{/if}
		</button>
		<button
			type="button"
			class="ms-1 grid size-8 place-items-center rounded-full bg-accent-soft text-xs font-semibold text-accent hover:ring-2 hover:ring-line-strong"
			aria-label={t('Account: {name}', { name: session.me?.user.display_name ?? '' })}
			aria-haspopup="menu"
			onclick={(e) => {
				const r = e.currentTarget.getBoundingClientRect();
				userMenu = { x: r.right - 220, y: r.bottom + 6 };
			}}
		>
			{initials}
		</button>
	</div>
</header>

{#if themeMenu}
	<Menu
		asSheet={false}
		x={themeMenu.x}
		y={themeMenu.y}
		onclose={() => (themeMenu = null)}
		items={[
			{ label: t('Light'), icon: theme.current === 'light' ? Check : Sun, action: () => theme.set('light') },
			{ label: t('Dark'), icon: theme.current === 'dark' ? Check : Moon, action: () => theme.set('dark') },
			{ label: t('Same as this device'), icon: theme.current === 'system' ? Check : Monitor, action: () => theme.set('system') },
			{ separator: true },
			// Twenty-five accents are a page's worth, not a menu's (K910).
			{ label: t('Accent colour…'), icon: Palette, action: () => goto('/settings#appearance') }
		]}
	/>
{/if}

{#if userMenu}
	<Menu
		asSheet={false}
		x={userMenu.x}
		y={userMenu.y}
		onclose={() => (userMenu = null)}
		items={[
			{ label: t('Settings'), icon: Settings, action: () => goto('/settings') },
			...(session.me?.user.is_admin ? [{ label: t('Administration'), icon: ShieldCheck, action: () => goto('/admin') }] : []),
			...(matchMedia('(pointer: fine)').matches ? [{ label: t('Keyboard shortcuts'), icon: Keyboard, action: showShortcuts }] : []),
			// The project's page on asking and reporting. noreferrer: it must not hear where this server is.
			{ label: t('Help and feedback'), icon: CircleHelp, action: () => void window.open(docs(locale.current, 'about/help'), '_blank', 'noopener,noreferrer') },
			{ separator: true },
			{ label: t('Sign out {username}', { username: session.me?.user.username ?? '' }), icon: LogOut, action: signOut }
		]}
	/>
{/if}
