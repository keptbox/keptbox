<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import PlayerBar from '#lib/components/PlayerBar.svelte';
	import { onMount, tick, untrack } from 'svelte';
	import { afterNavigate, beforeNavigate, goto } from '$app/navigation';
	import { page } from '$app/state';
	import Sidebar from '#lib/components/Sidebar.svelte';
	import { fileView, SIDE_MAX, SIDE_MIN } from '#lib/view.svelte.ts';
	import Topbar from '#lib/components/Topbar.svelte';
	import ArrivalStrip from '#lib/components/ArrivalStrip.svelte';
	import AlarmStrip from '#lib/components/AlarmStrip.svelte';
	import UpdateStrip from '#lib/components/UpdateStrip.svelte';
	import UploadTray from '#lib/components/UploadTray.svelte';
	import Dialog from '#lib/components/Dialog.svelte';
	import Shortcuts from '#lib/components/Shortcuts.svelte';
	import WorkTray from '#lib/components/WorkTray.svelte';
	import { watchWorks } from '#lib/works.svelte.ts';
	import PhotoActionsHost from '#lib/components/PhotoActionsHost.svelte';
	import Logo from '#lib/components/Logo.svelte';
	import { api, ApiError, setUnauthorizedHandler } from '#lib/api.ts';
	import { opened, opening } from '#lib/opening.svelte.ts';
	import { session } from '#lib/session.svelte.ts';
	import { onFilesChanged } from '#lib/events.ts';

	let { children } = $props();
	let version = $state('');
	let drawerOpen = $state(false);
	let failed = $state('');

	async function toSignIn() {
		const next = page.url.pathname + page.url.search;
		const { needs_setup } = await api.setupStatus().catch(() => ({ needs_setup: false }));
		goto(needs_setup ? '/setup' : `/login${next !== '/' ? `?next=${encodeURIComponent(next)}` : ''}`, { replaceState: true });
	}

	onMount(() => {
		setUnauthorizedHandler(() => {
			session.me = null;
			toSignIn();
		});
		// Begun anew, so that nothing of the one before stays in the tab's memory.
		session.onTaken(() => tick().then(() => location.reload()));
		if (!session.me) {
			session.load().catch((e) => {
				if (e instanceof ApiError && e.status === 401) toSignIn();
				else failed = e instanceof Error ? e.message : t('Cannot reach the server.');
			});
		}
		api.serverInfo()
			.then((i) => (version = i.version))
			.catch(() => {});
	});
	afterNavigate(() => (drawerOpen = false));
	opened();
	beforeNavigate(({ from, to }) => {
		if (to && to.url.pathname !== from?.url.pathname) opened(); // not for what only changes the address
	});

	// On a phone the menu follows the thumb: a swipe from the edge opens it, a
	// swipe back closes it. Mirrored in right-to-left languages.
	const edge = 60;
	const distance = 60;
	let swipeFrom: { x: number; y: number } | null = null;

	function touchStart(e: TouchEvent) {
		const target = e.target as HTMLElement;
		const busy = window.innerWidth >= 768 || e.touches.length > 1 || document.querySelector('dialog[open]') || target.closest('input[type=range]');
		swipeFrom = busy ? null : { x: e.touches[0].clientX, y: e.touches[0].clientY };
	}

	function touchEnd(e: TouchEvent) {
		if (!swipeFrom) return;
		const rtl = document.documentElement.dir === 'rtl';
		const end = e.changedTouches[0];
		const dx = (end.clientX - swipeFrom.x) * (rtl ? -1 : 1);
		const fromEdge = (rtl ? window.innerWidth - swipeFrom.x : swipeFrom.x) <= edge;
		if (Math.abs(dx) > distance && Math.abs(dx) > 2 * Math.abs(end.clientY - swipeFrom.y)) {
			if (dx > 0 && fromEdge) drawerOpen = true;
			if (dx < 0) drawerOpen = false;
		}
		swipeFrom = null;
	}
	// Keep the storage meter current as files come and go, from any device.
	const signedIn = $derived(!!session.me);
	$effect(() => (signedIn ? onFilesChanged(() => session.refresh()) : undefined));
	$effect(() => (signedIn ? untrack(watchWorks) : undefined));
</script>

<svelte:window ontouchstart={touchStart} ontouchend={touchEnd} />

{#if session.me}
	<div class="kc-frame flex h-dvh overflow-hidden">
		<div class="relative hidden md:block">
			<Sidebar {version} width={fileView.sideWidth} />
			<!-- Its edge can be dragged, up to half as wide again; the files beside it take fewer columns (K607). -->
			<button
				type="button"
				aria-label={t('Side menu width')}
				title={t('Side menu width')}
				class="absolute inset-y-0 -end-1 z-10 w-2 cursor-col-resize hover:bg-accent/30 focus-visible:bg-accent/30"
				onpointerdown={(e) => {
					const from = e.clientX - fileView.sideWidth;
					const el = e.currentTarget;
					el.setPointerCapture(e.pointerId);
					const move = (m: PointerEvent) => fileView.setSideWidth(m.clientX - from);
					const up = () => {
						el.removeEventListener('pointermove', move);
						el.removeEventListener('pointerup', up);
					};
					el.addEventListener('pointermove', move);
					el.addEventListener('pointerup', up);
				}}
				onkeydown={(e) => {
					if (e.key === 'ArrowRight') fileView.setSideWidth(fileView.sideWidth + 20);
					if (e.key === 'ArrowLeft') fileView.setSideWidth(fileView.sideWidth - 20);
				}}
			></button>
		</div>

		{#if drawerOpen}
			<div class="fixed inset-0 z-40 md:hidden">
				<button type="button" class="absolute inset-0 bg-black/40" aria-label={t('Close menu')} onclick={() => (drawerOpen = false)}></button>
				<div class="absolute inset-y-0 start-0 shadow-pop">
					<Sidebar {version} onnavigate={() => (drawerOpen = false)} />
				</div>
			</div>
		{/if}

		<div class="flex min-w-0 flex-1 flex-col">
			<Topbar onmenu={() => (drawerOpen = true)} />
			{#if session.me?.user.is_admin}<UpdateStrip />{/if}
			<AlarmStrip />
			<ArrivalStrip />
			{#if opening.shown}
				<!-- The page is on its way, whichever it is (K902, for every page since 2026-12-23). -->
				<div class="pointer-events-none fixed inset-x-0 top-0 z-50 h-0.5 overflow-hidden" role="progressbar" aria-label={t('Loading')}>
					<div class="h-full w-1/3 animate-[kb-slide_1s_ease-in-out_infinite] bg-accent"></div>
				</div>
			{/if}
			<main class="kc-panel flex min-h-0 flex-1 flex-col overflow-y-auto">
				{@render children()}
			</main>
			<PlayerBar />
		</div>
	</div>
	<div class="pointer-events-none fixed end-4 bottom-4 z-40 flex w-[min(24rem,calc(100vw-2rem))] flex-col gap-3">
		<WorkTray />
		<UploadTray />
	</div>
	<Dialog />
	<PhotoActionsHost />
	<Shortcuts />
{:else}
	<div class="grid h-dvh place-items-center">
		<div class="flex flex-col items-center gap-4 text-center">
			<Logo size={36} />
			{#if failed}
				<p class="max-w-xs text-muted">{failed}</p>
				<button type="button" class="text-accent hover:underline" onclick={() => location.reload()}>{t('Try again')}</button>
			{/if}
		</div>
	</div>
{/if}
