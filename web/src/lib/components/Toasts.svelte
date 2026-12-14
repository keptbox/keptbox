<script lang="ts" module>
	// Whether it worked, at a glance: one icon and one soft colour for each kind.
	const looks = {
		success: { icon: CircleCheck, color: 'var(--kc-success)' },
		info: { icon: Info, color: 'var(--kc-accent)' },
		warning: { icon: TriangleAlert, color: 'var(--kc-warning)' },
		error: { icon: CircleAlert, color: 'var(--kc-danger)' }
	} as const;
</script>

<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import { CircleAlert, CircleCheck, Info, TriangleAlert, X } from '@lucide/svelte';
	import { toasts } from '#lib/toast.svelte.ts';

	// A popover, because an open dialog lies above everything else on the page,
	// whatever its z-index: a message about something done in a dialog would be
	// hidden behind it. Showing it again brings it above the dialog opened last.
	let host = $state<HTMLDivElement>();
	let home: HTMLElement | null = null; // where the toasts live when no dialog is open
	// Each new one, not only a new number of them: a toast replacing another while the viewer is open must
	// come over it, or its Undo cannot be reached (K1737).
	$effect(() => {
		const ids = toasts.items.map((x) => x.id).join(' ');
		if (!host?.showPopover) return;
		// A dialog closed in the same moment took the toasts off the page with it, before the watch below could
		// bring them back: a popover off the page cannot be shown, and saying so stopped the page.
		if (!host.isConnected) (home ?? document.body).append(host);
		if (host.matches(':popover-open')) host.hidePopover();
		if (ids) host.showPopover();
	});
	// A modal dialog makes everything outside it inert, toasts too: their Undo could not be pressed while the
	// viewer was open (K1737). So the toasts live inside the topmost open dialog, and back on the page when
	// none is, shown again over it each time.
	$effect(() => {
		if (!host) return;
		home = host.parentElement;
		const place = () => {
			if (!host || !home) return;
			// A dialog taken off the page takes what is inside it along: the toasts come home first.
			const top = [...document.querySelectorAll('dialog')].filter((d) => d.isConnected && d.matches(':modal')).at(-1);
			const into = top ?? home;
			if (host.parentElement === into && host.isConnected) return; // only when it moves: the page changes often
			into.append(host);
			if (toasts.items.length && host.showPopover) {
				if (host.matches(':popover-open')) host.hidePopover();
				host.showPopover();
			}
		};
		const watch = new MutationObserver(place);
		watch.observe(document.body, { attributes: true, attributeFilter: ['open'], childList: true, subtree: true });
		place();
		return () => {
			watch.disconnect();
			if (host && home && host.parentElement !== home) home.append(host);
		};
	});
</script>

<div bind:this={host} popover="manual" class="pointer-events-none fixed inset-x-0 top-auto bottom-4 z-[60] m-0 w-full max-w-none overflow-visible border-0 bg-transparent p-0" aria-live="polite">
	<div class="flex flex-col items-center gap-2 px-4">
		{#each toasts.items as toast (toast.id)}
			{@const look = looks[toast.kind]}
			<div class="pointer-events-auto flex max-w-md items-start gap-3 rounded-lg border px-4 py-3 text-fg shadow-pop" data-kind={toast.kind} style="background: color-mix(in srgb, {look.color} 14%, var(--kc-bg)); border-color: color-mix(in srgb, {look.color} 45%, var(--kc-bg))" role={toast.kind === 'error' ? 'alert' : 'status'}>
				<look.icon size={18} class="mt-px shrink-0" style="color: {look.color}" />
				<span class="leading-snug">{toast.message}</span>
				{#if toast.action}
					{@const action = toast.action}
					<button type="button" class="-my-0.5 shrink-0 rounded px-1.5 py-0.5 font-semibold text-accent hover:bg-hover" onclick={() => (toasts.dismiss(toast.id), action.run())}>{action.label}</button>
				{/if}
				<button type="button" class="-me-1 shrink-0 text-muted hover:text-fg" aria-label={t('Dismiss')} onclick={() => toasts.dismiss(toast.id)}>
					<X size={16} />
				</button>
			</div>
		{/each}
	</div>
</div>
