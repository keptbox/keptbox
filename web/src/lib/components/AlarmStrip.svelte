<script lang="ts">
	// Many files changed or gone in a short time, not by one's own hand (ADR 0070): said at the top of every page, with
	// the way back beside it. It stays until one says it was oneself, or has brought them back.
	import { TriangleAlert } from '@lucide/svelte';
	import { onMount } from 'svelte';
	import { api, type Alarm } from '#lib/api.ts';
	import { onFilesChanged } from '#lib/events.ts';
	import { locale, t } from '#lib/i18n/index.svelte.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import { confirm } from './Dialog.svelte';

	let alarm = $state<Alarm | null>(null);
	let busy = $state(false);

	let last = 0;
	let later: ReturnType<typeof setTimeout> | undefined;
	async function look() {
		last = Date.now();
		alarm = await api.alarm().catch(() => alarm); // a server that does not answer says nothing new
	}
	// Files change all the time while something syncs: asked for at most every ten seconds, and once after the last.
	function soon() {
		clearTimeout(later);
		later = setTimeout(look, Math.max(500, last + 10_000 - Date.now()));
	}
	onMount(() => {
		look();
		const off = onFilesChanged(soon);
		return () => (off(), clearTimeout(later));
	});

	const way = (v: Alarm['via'][number]) =>
		v.kind === 'desktop' ? t('the computer {name}', { name: v.name ?? '' })
		: v.kind === 'webdav' ? t('a program over WebDAV')
		: v.kind === 'link' ? t('a public link')
		: v.kind === 'member' ? (v.name || t('a member of a shared folder'))
		: t('something outside KeptBox, on the disk itself');
	const when = $derived(alarm ? new Intl.DateTimeFormat(locale.current, { day: 'numeric', month: 'long', hour: '2-digit', minute: '2-digit' }).format(new Date(alarm.from)) : '');

	async function seen() {
		if (!alarm) return;
		busy = true;
		try {
			await api.alarmSeen(alarm.to);
			alarm = null;
		} catch (e) {
			toasts.error(e);
		} finally {
			busy = false;
		}
	}
	async function undo() {
		if (!alarm) return;
		const to = alarm.to;
		busy = true;
		try {
			const plan = await api.undoAlarm(to, false);
			const count = (action: string) => plan.items.filter((i) => i.action === action).length;
			const body = [
				t('Deleted items brought back: {n}', { n: count('restore') }),
				t('Files brought back to their old contents: {n}', { n: count('version') }),
				...(plan.unknown.length ? [t('{n} files were changed outside KeptBox, with no earlier version. They stay as they are.', { n: plan.unknown.length })] : []),
				t('Nothing else is touched, and what the files hold now stays as an earlier version.')
			].join('\n');
			if (!(await confirm({ title: t('Bring them back?'), body, confirm: t('Bring back') }))) return;
			const done = await api.undoAlarm(to, true);
			if (done.failed) toasts.warning(t('{n} steps could not be done.', { n: done.failed }));
			else toasts.success(t('Brought back'));
			await look();
		} catch (e) {
			toasts.error(e);
		} finally {
			busy = false;
		}
	}
</script>

{#if alarm}
	<div role="alert" data-alarm class="flex shrink-0 flex-wrap items-center gap-x-4 gap-y-2 border-b border-danger/40 bg-danger/5 px-4 py-2.5 text-sm md:px-6">
		<TriangleAlert size={20} class="shrink-0 text-danger" />
		<div class="min-w-0 flex-1 basis-72">
			<p class="font-semibold">{t('{n} files changed or gone in a short time', { n: alarm.changed + alarm.deleted })}</p>
			<p class="text-muted">
				{t('{when}, through: {way}. Changed: {changed}, deleted: {deleted}.', { when, way: alarm.via.map(way).join(', '), changed: alarm.changed, deleted: alarm.deleted })}
				{t('If this was not you, stop what did it first, then bring the files back.')}
			</p>
		</div>
		<span class="ms-auto flex items-center gap-2">
			<button type="button" disabled={busy} class="h-9 rounded-md border border-line-strong bg-bg px-3 hover:bg-hover disabled:opacity-60" onclick={seen}>{t('That was me')}</button>
			<button type="button" disabled={busy} class="h-9 rounded-md bg-danger px-3 font-medium text-white hover:opacity-90 disabled:opacity-60" onclick={undo}>{t('Bring them back')}</button>
		</span>
	</div>
{/if}
