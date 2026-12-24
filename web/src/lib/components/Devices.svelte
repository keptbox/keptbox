<script lang="ts">
	import { inPane } from '#lib/settingsPane.ts';
	import { MonitorSmartphone, X } from '@lucide/svelte';
	import { onMount } from 'svelte';
	import { api, type Device } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import { formatDate } from './FileList.svelte';

	let { onclose }: { onclose: () => void } = $props();
	const pane = inPane(); // in the settings page's right column on a wide screen (K818)

	let dialog = $state<HTMLDialogElement>();
	let items = $state<Device[]>([]);

	async function load() {
		try {
			items = await api.devices();
		} catch (e) {
			toasts.error(e);
		}
	}

	onMount(() => {
		(pane ? dialog?.show() : dialog?.showModal());
		load();
	});

	async function run(work: Promise<void>) {
		try {
			await work;
		} catch (e) {
			toasts.error(e);
		}
		load();
	}

	// Short enough to recognise: "Firefox on Windows".
	function describe(ua: string): string {
		// The app names the phone: "KeptBox Android (Xiaomi 21081111RG; Android 11)".
		const phone = /^KeptBox (?:Android|iOS) \((.+); ((?:Android|iOS) [^)]+)\)$/.exec(ua);
		if (phone) return `${phone[1]} · ${phone[2]}`;
		if (ua === 'KeptBox Android') return t('KeptBox app on Android');
		if (ua === 'KeptBox iOS') return t('KeptBox app on iOS');
		// The desktop program names the computer: "KeptBox-Desktop (ada-laptop; Linux)".
		const desk = /^KeptBox-Desktop \((.+); ([^)]+)\)$/.exec(ua);
		if (desk) return `${desk[1]} · KeptBox · ${desk[2]}`;
		const browser = /Edg\//.test(ua) ? 'Edge' : /Firefox\//.test(ua) ? 'Firefox' : /Chrome\//.test(ua) ? 'Chrome' : /Safari\//.test(ua) ? 'Safari' : '';
		const system = /Android/.test(ua) ? 'Android' : /iPhone|iPad/.test(ua) ? 'iOS' : /Windows/.test(ua) ? 'Windows' : /Mac OS/.test(ua) ? 'macOS' : /Linux/.test(ua) ? 'Linux' : '';
		if (browser && system) return `${browser} · ${system}`;
		return browser || system || ua.slice(0, 40) || t('Unknown device');
	}
</script>

<dialog
	bind:this={dialog}
	aria-label={t('Devices')}
	class={pane ? 'static m-0 w-full max-w-none rounded-xl border border-line bg-bg p-0 text-fg' : 'm-auto w-[min(30rem,calc(100vw-2rem))] rounded-xl border border-line bg-bg p-0 text-fg shadow-pop backdrop:bg-black/40'}
	oncancel={(e) => (e.preventDefault(), onclose())}
>
	<div class="flex items-center gap-3 border-b border-line px-5 py-4">
		<MonitorSmartphone size={18} class="text-accent" />
		<h2 class="flex-1 text-base font-semibold">{t('Devices')}</h2>
		<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Close')} onclick={onclose}><X size={18} /></button>
	</div>
	<div class="max-h-[60vh] space-y-3 overflow-y-auto px-5 py-4">
		<ul class="divide-y divide-line rounded-lg border border-line">
			{#each items as d (d.id)}
				<li class="flex items-center gap-3 px-3 py-2.5">
					<div class="min-w-0 flex-1">
						<div class="truncate font-medium">{describe(d.user_agent)}</div>
						<div class="truncate text-xs text-muted">{d.current ? t('This device') : t('last used {date}', { date: formatDate(d.last_seen_at) })}{d.ip ? ` · ${d.ip}` : ''}</div>
					</div>
					{#if !d.current}
						<button type="button" class="h-9 rounded-md border border-line px-3 hover:bg-hover" onclick={() => run(api.signOutDevice(d.id))}>{t('Sign out')}</button>
					{/if}
				</li>
			{/each}
		</ul>
		{#if items.length > 1}
			<button type="button" class="h-9 rounded-md border border-line px-4 text-danger hover:bg-hover" onclick={() => run(api.signOutOthers())}>{t('Sign out everywhere else')}</button>
		{/if}
	</div>
</dialog>
