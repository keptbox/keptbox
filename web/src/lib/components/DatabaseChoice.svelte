<script lang="ts">
	// SQLite or PostgreSQL, told so that it helps to choose (K1730, ADR 0042): at the setup and on the admin
	// page, the same two cards and the same words. PostgreSQL is, first, one KeptBox runs itself in the data
	// folder (ADR 0048): nothing to install or type where its programs are (always in the Docker image).
	// Else one that runs already, asked for as its parts with the usual values filled in (K1738), its server
	// filled in when one answers on this machine. Where PostgreSQL is not installed, the one command that
	// installs it, and a button to look again.
	import { t } from '#lib/i18n/index.svelte.ts';
	import type { DatabaseKind, ManagedChoice } from '#lib/api.ts';
	import CopyButton from './CopyButton.svelte';
	import Field from './Field.svelte';

	// stacked: one under the other, in a narrow place (the setup's card, a column of the admin page).
	let {
		kind = $bindable(),
		address = $bindable(''),
		current,
		managed,
		running = [],
		onlookagain,
		stacked = false
	}: { kind: DatabaseKind; address?: string; current?: DatabaseKind; managed?: ManagedChoice; running?: string[]; onlookagain?: () => void; stacked?: boolean } = $props();

	let host = $state('localhost');
	let port = $state('5432');
	let name = $state('kept');
	let user = $state('kept');
	let password = $state('');
	// A server that answers, filled in once it is known (the list comes after the page).
	let filled = false;
	$effect(() => {
		if (!filled && running.length) {
			filled = true;
			if (host === 'localhost') host = running[0];
		}
	});
	// The address the server is given, made from the parts; empty until there is a password. A socket's
	// folder (/run/postgresql) goes after it as host=, as PostgreSQL takes one.
	$effect(() => {
		const h = host.trim();
		const socket = h.startsWith('/');
		address = password && h && name.trim() && user.trim() ? `postgres://${encodeURIComponent(user.trim())}:${encodeURIComponent(password)}@${socket ? '' : h}:${port.trim() || '5432'}/${encodeURIComponent(name.trim())}${socket ? `?host=${encodeURIComponent(h)}` : ''}` : '';
	});

	const postgres = $derived(kind !== 'sqlite');
	const choices = $derived([
		{
			id: 'sqlite' as const,
			title: t('Built in (SQLite)'),
			body: t('Nothing to set up. Right for a home or a small office.')
		},
		{
			id: 'postgres' as const,
			title: t('PostgreSQL'),
			body: t('For many people at once, or if you already run PostgreSQL.')
		}
	]);

	function pick(id: 'sqlite' | 'postgres') {
		if (id === 'sqlite') kind = 'sqlite';
		else if (kind === 'sqlite') kind = managed?.available ? 'managed' : 'postgres';
	}
	const inUse = (id: 'sqlite' | 'postgres') => (id === 'sqlite' ? current === 'sqlite' : current === 'postgres' || current === 'managed');

	const apt = 'sudo apt install postgresql';
	const dnf = 'sudo dnf install postgresql-server';
</script>

<div class={['grid gap-2', !stacked && 'sm:grid-cols-2']} role="radiogroup" aria-label={t('Database')}>
	{#each choices as c (c.id)}
		<button type="button" role="radio" aria-checked={c.id === 'sqlite' ? !postgres : postgres} class={['rounded-lg border p-3 text-start', (c.id === 'sqlite' ? !postgres : postgres) ? 'border-accent bg-accent-soft/40' : 'border-line hover:border-line-strong']} onclick={() => pick(c.id)}>
			<span class="flex items-center gap-2 font-medium">{c.title}{#if inUse(c.id)}<span class="rounded-full bg-subtle px-2 text-xs font-normal text-muted">{t('In use')}</span>{/if}</span>
			<span class="mt-0.5 block text-sm text-muted">{c.body}</span>
		</button>
	{/each}
</div>
{#if postgres && current !== 'postgres'}
	<div class="mt-3 rounded-lg border border-line p-3" data-postgres-steps>
		<div class="flex flex-col gap-2" role="radiogroup" aria-label={t('Which PostgreSQL')}>
			<label class={['flex items-start gap-2 rounded-md p-1', !managed?.available && 'opacity-60']}>
				<input type="radio" name="pg-way" value="managed" bind:group={kind} disabled={!managed?.available} class="mt-1" />
				<span>
					<span class="flex items-center gap-2 font-medium">{t('KeptBox sets it up')}{#if current === 'managed'}<span class="rounded-full bg-subtle px-2 text-xs font-normal text-muted">{t('In use')}</span>{/if}</span>
					<span class="block text-sm text-muted">
						{#if managed?.available}
							{t('PostgreSQL {version} is installed. KeptBox runs it and backs it up. Nothing to type.', { version: managed.version ?? '' })}
						{:else}
							{t('PostgreSQL is not installed. Install it with one command, then look again.')}
						{/if}
					</span>
				</span>
			</label>
			{#if managed && !managed.available}
				<div class="ms-6">
					{#if managed.why?.includes('root')}
						<p class="text-sm text-danger">{managed.why}</p>
					{:else}
						<p class="text-sm font-medium">{t('Debian or Ubuntu')}</p>
						<div class="mt-1 flex items-start gap-1"><pre class="min-w-0 flex-1 overflow-x-auto rounded bg-subtle p-2 text-xs">{apt}</pre><CopyButton text={apt} /></div>
						<p class="mt-2 text-sm font-medium">{t('Fedora')}</p>
						<div class="mt-1 flex items-start gap-1"><pre class="min-w-0 flex-1 overflow-x-auto rounded bg-subtle p-2 text-xs">{dnf}</pre><CopyButton text={dnf} /></div>
						<p class="mt-1 text-xs text-muted">{t('In Docker there is nothing to install: the image has PostgreSQL.')}</p>
					{/if}
					{#if onlookagain}<button type="button" class="mt-2 h-8 rounded-md border border-line px-3 text-sm hover:bg-hover" onclick={onlookagain}>{t('Look again')}</button>{/if}
				</div>
			{/if}
			<label class="flex items-start gap-2 rounded-md p-1">
				<input type="radio" name="pg-way" value="postgres" bind:group={kind} class="mt-1" />
				<span>
					<span class="block font-medium">{t('One that already runs')}</span>
					<span class="block text-sm text-muted">
						{#if running.length}
							{t('Found at {where}. Give KeptBox an empty database and its user.', { where: running.join(', ') })}
						{:else}
							{t('Here or on another machine, with an empty database for KeptBox.')}
						{/if}
					</span>
				</span>
			</label>
		</div>
		{#if kind === 'postgres'}
			<div class={['mt-2 grid gap-3', !stacked && 'sm:grid-cols-2']}>
				<Field label={t('Server')} bind:value={host} autocomplete="off" hint={t('localhost when it runs on this machine')} />
				<Field label={t('Port')} bind:value={port} inputmode="numeric" autocomplete="off" />
				<Field label={t('Database name')} bind:value={name} autocomplete="off" />
				<Field label={t('User')} bind:value={user} autocomplete="off" />
				<Field label={t('Password')} type="password" bind:value={password} autocomplete="off" />
			</div>
			<p class="mt-2 text-xs text-muted">{t('KeptBox tries it first and says what is wrong.')}</p>
		{/if}
	</div>
{/if}
<p class="mt-2 text-sm text-muted">{t('Not sure? Choose built in. You can switch later on the admin page.')}</p>
