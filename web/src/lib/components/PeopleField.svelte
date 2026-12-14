<script lang="ts">
	import { X } from '@lucide/svelte';
	import { api } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.svelte.ts';

	// A box for naming people on this server. From two letters on it offers up to five matches; a comma
	// or a click takes a name, so several can be given in one go. What is still being typed stays in
	// `typing`, for the button next to it to take as well.
	let { people = $bindable([]), typing = $bindable('') }: { people?: string[]; typing?: string } = $props();

	type Person = { id: string; username: string; display_name: string };
	let found = $state<Person[]>([]);
	let active = $state(-1);
	let waiting: ReturnType<typeof setTimeout> | undefined;
	let asked = 0; // a slow answer to an older question is not looked at

	const offered = $derived(found.filter((p) => !people.includes(p.username)));

	function take(name: string) {
		const who = name.trim();
		if (who && !people.includes(who)) people = [...people, who];
	}

	function close() {
		clearTimeout(waiting);
		asked++;
		found = [];
		active = -1;
	}

	function pick(p: Person) {
		take(p.username);
		typing = '';
		close();
	}

	function typed() {
		if (typing.includes(',')) {
			const parts = typing.split(',');
			parts.slice(0, -1).forEach(take);
			typing = (parts.at(-1) ?? '').trimStart();
		}
		close();
		const query = typing.trim();
		if (query.length < 2) return;
		const now = asked;
		waiting = setTimeout(async () => {
			try {
				const people = await api.searchUsers(query);
				if (now === asked) found = people;
			} catch {
				// Asking is a help, not a need: a name can still be typed in full.
			}
		}, 200);
	}

	function keys(e: KeyboardEvent) {
		if (!offered.length) return;
		if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
			e.preventDefault();
			const step = e.key === 'ArrowDown' ? 1 : -1;
			active = (active + step + offered.length) % offered.length;
		} else if (e.key === 'Enter' && active >= 0) {
			e.preventDefault();
			pick(offered[active]);
		} else if (e.key === 'Escape') {
			e.preventDefault(); // the list goes, not the dialog around it
			close();
		}
	}
</script>

<div class="min-w-0 flex-1">
	{#if people.length}
		<ul class="mb-2 flex flex-wrap gap-1.5" aria-label={t('People chosen')}>
			{#each people as who (who)}
				<li class="flex items-center gap-1 rounded-full border border-line py-0.5 ps-2.5 pe-1">
					<span class="max-w-40 truncate">{who}</span>
					<button type="button" class="grid size-5 place-items-center rounded-full text-muted hover:bg-hover hover:text-danger" aria-label={t('Remove {name}', { name: who })} onclick={() => (people = people.filter((x) => x !== who))}><X size={13} /></button>
				</li>
			{/each}
		</ul>
	{/if}
	<input
		bind:value={typing}
		oninput={typed}
		onkeydown={keys}
		autocomplete="off"
		autocapitalize="none"
		spellcheck="false"
		role="combobox"
		aria-expanded={offered.length > 0}
		aria-controls="people-found"
		aria-autocomplete="list"
		aria-label={t('Name or username')}
		placeholder={t('Name or username')}
		class="h-9 w-full rounded-md border border-line-strong bg-bg px-2.5 focus:border-accent focus:outline-none"
	/>
	<ul id="people-found" role="listbox" aria-label={t('People found')} class={offered.length ? 'mt-1 overflow-hidden rounded-md border border-line' : 'hidden'}>
		{#each offered as p, i (p.id)}
			<li role="option" aria-selected={i === active}>
				<button type="button" class="flex w-full items-center gap-2 px-2.5 py-1.5 text-start hover:bg-hover {i === active ? 'bg-hover' : ''}" onclick={() => pick(p)}>
					<span class="min-w-0 flex-1 truncate">{p.display_name || p.username}</span>
					{#if p.display_name}<span class="text-xs text-muted">{p.username}</span>{/if}
				</button>
			</li>
		{/each}
	</ul>
</div>
