<script lang="ts">
	import { inPane } from '#lib/settingsPane.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { Pencil } from '@lucide/svelte';
	import { prompt } from './Dialog.svelte';
	import { passwordAgain } from '#lib/passwordAgain.ts';
	import { copyText } from '#lib/clipboard.ts';
	import { Check, Copy, KeyRound, Trash2, X } from '@lucide/svelte';
	import { onMount } from 'svelte';
	import { api, type AppPassword } from '#lib/api.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import { formatDate } from './FileList.svelte';

	let { onclose }: { onclose: () => void } = $props();
	const pane = inPane(); // in the settings page's right column on a wide screen (K818)

	let dialog = $state<HTMLDialogElement>();
	let items = $state<AppPassword[]>([]);
	let name = $state('');
	let busy = $state(false);
	let created = $state<{ name: string; secret: string; username: string } | null>(null);
	let copied = $state('');

	const serverUrl = `${location.origin}/dav/`;

	onMount(async () => {
		(pane ? dialog?.show() : dialog?.showModal());
		try {
			items = await api.appPasswords();
		} catch (e) {
			toasts.error(e);
		}
	});

	async function create(e: SubmitEvent) {
		e.preventDefault();
		// The password again (K1781): an app password is a way in that outlives this session.
		busy = true;
		try {
			const r = await passwordAgain(t('Create app password'), (password, code) => api.createAppPassword(name, password, code));
			if (!r) return;
			created = { name: r.app_password.name, secret: r.secret, username: r.username };
			items = [r.app_password, ...items];
			name = '';
		} catch (err) {
			toasts.error(err);
		} finally {
			busy = false;
		}
	}

	async function remove(a: AppPassword) {
		try {
			await api.deleteAppPassword(a.id);
			items = items.filter((x) => x.id !== a.id);
			toasts.success(t('“{name}” can no longer connect.', { name: a.name }));
		} catch (e) {
			toasts.error(e);
		}
	}

	async function rename(a: { id: string; name: string }) {
		const name = await prompt({ title: t('Rename'), label: t('Device name'), value: a.name, confirm: t('Rename') });
		if (!name || name === a.name) return;
		try {
			await api.renameAppPassword(a.id, name);
			items = items.map((x) => (x.id === a.id ? { ...x, name } : x));
		} catch (e) {
			toasts.error(e);
		}
	}

	async function copy(what: string, value: string) {
		if (await copyText(value)) {
			toasts.success(t('Copied'));
			copied = what;
			setTimeout(() => copied === what && (copied = ''), 2000);
		} else {
			toasts.warning(t('Select the text and press Ctrl+C'));
		}
	}
</script>

{#snippet field(label: string, value: string, key: string)}
	<div class="flex flex-col gap-1">
		<span class="text-xs font-medium text-muted">{label}</span>
		<div class="flex gap-2">
			<input readonly {value} aria-label={label} class="h-9 min-w-0 flex-1 rounded-md border border-line bg-subtle px-2.5 font-mono text-[13px]" onfocus={(e) => e.currentTarget.select()} />
			<button type="button" class="grid size-9 place-items-center rounded-md border border-line hover:bg-hover" aria-label={t('Copy {label}', { label })} onclick={() => copy(key, value)}>
				{#if copied === key}<Check size={15} />{:else}<Copy size={15} />{/if}
			</button>
		</div>
	</div>
{/snippet}

<dialog
	bind:this={dialog}
	aria-label={t('App passwords')}
	class={pane ? 'static m-0 w-full max-w-none rounded-xl border border-line bg-bg p-0 text-fg' : 'm-auto w-[min(42rem,calc(100vw-2rem))] rounded-xl border border-line bg-bg p-0 text-fg shadow-pop backdrop:bg-black/40'}
	oncancel={(e) => (e.preventDefault(), onclose())}
>
	<div class="flex items-center gap-3 border-b border-line px-5 py-4">
		<KeyRound size={18} class="text-accent" />
		<h2 class="flex-1 text-base font-semibold">{t('App passwords')}</h2>
		<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Close')} onclick={onclose}><X size={18} /></button>
	</div>

	<div class="max-h-[70vh] space-y-5 overflow-y-auto px-5 py-4">
		<p class="leading-relaxed text-muted">
			{t('One password per device, for reaching your files as a network drive (WebDAV).')}
		</p>

		{#if created}
			<section class="space-y-3 rounded-lg border border-accent bg-accent-soft/40 p-4" aria-label={t('New app password')}>
				<p class="font-medium">{t('Password for “{name}” — copy it now, it will not be shown again.', { name: created.name })}</p>
				{@render field(t('Server address'), serverUrl, 'url')}
				{@render field(t('Username'), created.username, 'user')}
				{@render field(t('Password'), created.secret, 'secret')}
				<details class="text-xs leading-relaxed text-muted">
					<summary class="cursor-pointer font-medium text-fg">{t('How to connect')}</summary>
					<ul class="mt-2 list-disc space-y-1 ps-4">
						<li><b>Windows:</b> {t('File Explorer → This PC → Map network drive → “Connect to a Web site…”, enter the address. Windows only accepts HTTPS addresses.')}</li>
						<li><b>macOS:</b> {t('Finder → Go → Connect to Server (⌘K), enter the address.')}</li>
						<li><b>Linux:</b> {t('in Dolphin use {a} (or {b}) instead of {c}; in Nautilus “Other Locations” use {d}.', { a: 'webdavs://', b: 'webdav://', c: 'https://', d: 'davs://' })}</li>
						<li><b>rclone:</b> {t('{command} → WebDAV → vendor “owncloud”, so file times are kept and changes are found reliably.', { command: 'rclone config' })}</li>
					</ul>
				</details>
			</section>
		{/if}

		<form class="flex gap-2" onsubmit={create}>
			<input bind:value={name} required maxlength="100" placeholder={t('Device name, e.g. Laptop')} aria-label={t('Device name')} class="h-9 min-w-0 flex-1 rounded-md border border-line-strong bg-bg px-2.5" />
			<button type="submit" disabled={busy} class="h-9 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-60">{t('Create')}</button>
		</form>

		{#if items.length}
			<ul class="divide-y divide-line rounded-lg border border-line">
				{#each items as a (a.id)}
					<li class="flex items-center gap-3 px-3 py-2.5">
						<div class="min-w-0 flex-1">
							<div class="truncate font-medium">{a.name}</div>
							<div class="text-xs text-muted">{t('Created {date}', { date: formatDate(a.created_at) })} · {a.last_used_at ? t('last used {date}', { date: formatDate(a.last_used_at) }) : t('never used')}</div>
						</div>
						<button type="button" class="grid size-9 place-items-center rounded-md text-muted hover:bg-hover" aria-label={t('Rename {name}', { name: a.name })} onclick={() => rename(a)}>
							<Pencil size={16} />
						</button>
						<button type="button" class="grid size-9 place-items-center rounded-md text-muted hover:bg-hover hover:text-danger" aria-label={t('Turn off {name}', { name: a.name })} onclick={() => remove(a)}>
							<Trash2 size={16} />
						</button>
					</li>
				{/each}
			</ul>
		{/if}
	</div>
</dialog>
