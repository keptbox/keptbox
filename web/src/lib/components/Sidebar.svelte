<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { ChevronRight, HardDrive, Map as MapIcon, Plus } from '@lucide/svelte';
	import { onDestroy } from 'svelte';
	import { disks, listing, loadDisks } from '#lib/disks.svelte.ts';
	import { onFilesChanged } from '#lib/events.ts';
	import { currentFolder } from '#lib/actions.svelte.ts';
	import { fileTypes, sections } from '#lib/nav.ts';
	import { session } from '#lib/session.svelte.ts';
	import { updates } from '#lib/updates.svelte.ts';
	import { formatSize } from './FileList.svelte';
	import Logo from './Logo.svelte';

	let { version = '', onnavigate, width }: { version?: string; onnavigate?: () => void; width?: number } = $props();

	loadDisks();
	onDestroy(onFilesChanged(loadDisks));

	function isActive(href: string) {
		const p = page.url.pathname;
		if (href === '/') return p === '/' || p.startsWith('/folder/');
		return p === href;
	}

	// Act on the folder on screen; from other pages, go to My files first.
	async function withFolder(fn: (a: NonNullable<typeof currentFolder.actions>) => void) {
		onnavigate?.();
		if (!currentFolder.actions) await goto('/');
		setTimeout(() => currentFolder.actions && fn(currentFolder.actions), 0);
	}

</script>

<nav class={['flex h-full flex-col border-e border-frame bg-shell', !width && 'w-60']} style:width={width ? `${width}px` : undefined} aria-label={t('Main')}>
	<a href="/" class="flex h-14 items-center gap-2.5 px-5" onclick={onnavigate}>
		<Logo size={24} />
		<span class="text-[15px] font-semibold tracking-tight">KeptBox</span>
	</a>

	<div class="px-3 pb-3">
		<button
			type="button"
			class="flex h-10 w-full items-center gap-2 rounded-lg border border-line-strong bg-bg px-3.5 font-medium shadow-sm hover:bg-hover"
			aria-haspopup="dialog"
			onclick={() => withFolder((a) => a.add())}
		>
			<Plus size={18} strokeWidth={2} />
			{t('New')}
		</button>
	</div>

	<!-- The lists scroll between the top and the storage line: on a phone nothing is cut off at the bottom (K1311). -->
	<div class="min-h-0 flex-1 overflow-y-auto pb-2" data-side-lists>
	<ul class="flex flex-col gap-0.5 px-3">
		{#each sections as s (s.href)}
			{@const active = isActive(s.href)}
			<li>
				<a
					href={s.href}
					onclick={onnavigate}
					aria-current={active ? 'page' : undefined}
					class={[
						'flex h-9 items-center gap-3 rounded-md px-3 transition-colors [@media(pointer:coarse)]:h-10',
						active ? 'bg-side-active text-fg' : 'text-side hover:bg-hover hover:text-fg'
					]}
				>
					<s.icon size={17} strokeWidth={active ? 2.1 : 1.8} class={active ? 'text-accent' : ''} />
					{t(s.label)}
				</a>
			</li>
		{/each}
	</ul>

	<ul class="mt-3 flex flex-col gap-0.5 border-t border-line px-3 pt-3" aria-label={t('Files by type')}>
		{#each fileTypes.filter((f) => f.side !== false) as f (f.kind)}
			{@const active = page.url.pathname === `/type/${f.kind}` || (f.kind === 'media' && ['/type/images', '/type/videos'].includes(page.url.pathname))}
			<li>
				<a
					href="/type/{f.kind}"
					onclick={onnavigate}
					aria-current={active ? 'page' : undefined}
					class={[
						'flex h-9 items-center gap-3 rounded-md px-3 transition-colors [@media(pointer:coarse)]:h-10',
						active ? 'bg-side-active text-fg' : 'text-side hover:bg-hover hover:text-fg'
					]}
				>
					<f.icon size={17} strokeWidth={active ? 2.1 : 1.8} class={active ? 'text-accent' : ''} />
					<span class="min-w-0 truncate">{t(f.label)}</span>
				</a>
			</li>
			{#if f.kind === 'media'}
				<!-- The Map a page of its own again, under Photos (K1729): as a tab it had too little room. -->
				{@const onMap = page.url.pathname === '/map'}
				<li>
					<a
						href="/map"
						onclick={onnavigate}
						aria-current={onMap ? 'page' : undefined}
						class={['flex h-9 items-center gap-3 rounded-md px-3 transition-colors [@media(pointer:coarse)]:h-10', onMap ? 'bg-side-active text-fg' : 'text-side hover:bg-hover hover:text-fg']}
					>
						<MapIcon size={17} strokeWidth={onMap ? 2.1 : 1.8} class={onMap ? 'text-accent' : ''} />
						<span class="min-w-0 truncate">{t('Map')}</span>
					</a>
				</li>
			{/if}
		{/each}

	</ul>

	{#if disks.list.length}
		<ul class="mt-3 flex flex-col gap-0.5 border-t border-line px-3 pt-3" aria-label={t('Disks')}>
			{#each disks.list as d (d.node_id)}
				{@const active = page.url.pathname === `/folder/${d.node_id}`}
				<li>
					<a
						href="/folder/{d.node_id}"
						onclick={onnavigate}
						aria-current={active ? 'page' : undefined}
						class={['flex min-h-9 items-center gap-3 rounded-md px-3 py-1 transition-colors [@media(pointer:coarse)]:min-h-10', active ? 'bg-side-active text-fg' : 'text-side hover:bg-hover hover:text-fg']}
					>
						<HardDrive size={17} strokeWidth={active ? 2.1 : 1.8} class={active ? 'text-accent' : ''} />
						<span class="min-w-0 flex-1">
							<span class="block truncate">{d.name}</span>
							<span class="block truncate text-xs text-faint">{!d.online ? t('Not connected') : d.indexing != null ? listing(d.indexing) : `${formatSize(d.free)} ${t('free')}`}</span>
						</span>
					</a>
				</li>
			{/each}
		</ul>
	{/if}
	</div>

	<div class="shrink-0 space-y-3 border-t border-line px-5 py-4 text-xs text-faint">
		{#if session.me}
			{@const used = session.me.used_bytes}
			{@const quota = session.me.user.quota_bytes}
			<!-- Without a quota, the disk is the limit: its size and what is left, with a bar, as for anyone (K1125). -->
			{@const disk = quota === null && session.me.disk_total ? { total: session.me.disk_total, free: session.me.disk_free ?? 0 } : null}
			<a href="/storage" onclick={onnavigate} class="group -mx-2 block rounded-md px-2 py-1.5 hover:bg-hover hover:text-fg" aria-label={t('Storage report')}>
				<div class="mb-1.5 flex justify-between gap-2 text-muted">
					<span class="flex items-center gap-0.5 underline-offset-2 group-hover:underline">{t('Storage')} <ChevronRight size={12} class="rtl:rotate-180" /></span>
					<span class="tabular-nums">{quota !== null ? t('{size} of {size2}', { size: formatSize(used), size2: formatSize(quota) }) : formatSize(used)}</span>
				</div>
				{#if disk}
					{@const taken = disk.total - disk.free}
					{@const pct = Math.min(100, (taken / disk.total) * 100)}
					<div class="h-1 rounded-full bg-line" role="meter" aria-label={t('Disk used')} aria-valuemin="0" aria-valuemax={disk.total} aria-valuenow={taken}>
						<div class={['h-1 rounded-full', pct >= 90 ? 'bg-danger' : 'bg-accent']} style="width: {pct}%"></div>
					</div>
					<div class="mt-1 tabular-nums" data-disk-line>{t('{free} free of {total}', { free: formatSize(disk.free), total: formatSize(disk.total) })}</div>
				{:else if quota !== null}
					{@const pct = quota > 0 ? Math.min(100, (used / quota) * 100) : 100}
					<div
						class="h-1 rounded-full bg-line"
						role="meter"
						aria-label={t('Storage used')}
						aria-valuemin="0"
						aria-valuemax={quota}
						aria-valuenow={used}
					>
						<div class={['h-1 rounded-full', pct >= 90 ? 'bg-danger' : 'bg-accent']} style="width: {pct}%"></div>
					</div>
				{/if}
			</a>
		{/if}
		<span class="flex flex-wrap items-center gap-x-2">
			<span>KeptBox {version}</span>
			<!-- A newer version, quietly, for whoever runs the server (2026-12-06): no strip over every page. -->
			{#if session.me?.user.is_admin && updates.newer}
				<a href="/admin#updates" class="inline-flex items-center gap-1 text-accent hover:underline" data-update-note onclick={onnavigate}>
					<span class="size-1.5 rounded-full bg-accent" aria-hidden="true"></span>{t('{version} is out', { version: updates.newer.version })}
				</a>
			{/if}
		</span>
	</div>
</nav>


