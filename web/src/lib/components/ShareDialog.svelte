<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import { copyText } from '#lib/clipboard.ts';
	import PasswordInput from './PasswordInput.svelte';
	import { Check, Copy, Inbox, KeyRound, Link2, Pencil, Trash2, UserMinus, X } from '@lucide/svelte';
	import { onMount } from 'svelte';
	import PeopleField from './PeopleField.svelte';
	import Unloaded from './Unloaded.svelte';
	import EndsField from './EndsField.svelte';
	import FileKindsField from './FileKindsField.svelte';
	import { sayKinds, type FileKinds } from '#lib/fileKinds.ts';
	import { api, linkUrl, type LinkChange, type Member, type Node, type Rights, type ShareLink } from '#lib/api.ts';
	import { toasts } from '#lib/toast.svelte.ts';
	import { formatDate, formatSize } from './FileList.svelte';
	import { linkOpens } from '#lib/linkOpens.ts';

	// fragment: what a vault file's link carries after the #. The server never has it.
	let { node, onclose, fragment = '' }: { node: Node; onclose: () => void; fragment?: string } = $props();
	const urlOf = (l: ShareLink) => linkUrl(l) + fragment;

	let dialog = $state<HTMLDialogElement>();
	let links = $state<ShareLink[]>([]);
	let loading = $state(true);
	let busy = $state(false);
	let copied = $state<string | null>(null);

	// New link settings
	let mode = $state<'view' | 'upload'>('view');
	let ends = $state<number | null>(null); // when it ends: never, or a time (K725)
	let usePassword = $state(false);
	let password = $state('');
	let useLimit = $state(false);
	let limit = $state(10);
	const firstCap = String(1024 ** 3); // 1 GB by default: a link cannot fill the disk
	let uploadCap = $state<string>(firstCap);
	let kinds = $state<FileKinds>(null); // of files it takes (ADR 0112)

	const isDir = $derived(node.kind === 'dir');

	let failed = $state<unknown>(null); // why its links are not here: "only you can see it" is then not known
	async function load() {
		try {
			links = await api.links(node.id);
			failed = null;
		} catch (e) {
			failed = e;
		} finally {
			loading = false;
		}
	}
	onMount(() => {
		dialog?.showModal();
		load();
	});

	async function create(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		try {
			const l = await api.createLink(node.id, {
				allow_download: mode === 'view',
				allow_upload: mode === 'upload',
				password: usePassword ? password : undefined,
				expires_at: ends,
				max_downloads: mode === 'view' && useLimit ? limit : null,
				max_upload_bytes: mode === 'upload' && uploadCap !== 'none' ? Number(uploadCap) : null,
				upload_types: mode === 'upload' ? kinds : null
			});
			links = [l, ...links];
			if (failed) load(); // the others too
			password = '';
			usePassword = false;
			await copy(l);
		} catch (err) {
			toasts.error(err);
		} finally {
			busy = false;
		}
	}

	async function copy(l: ShareLink) {
		if (await copyText(urlOf(l))) {
			toasts.success(t('Copied'));
			copied = l.id;
			setTimeout(() => copied === l.id && (copied = null), 2000);
		} else {
			// Nothing worked: select the text for the person to copy.
			const input = document.getElementById(`link-${l.id}`) as HTMLInputElement | null;
			input?.select();
			toasts.warning(t('Press Ctrl+C to copy the link'));
		}
	}

	let editing = $state<{ id: string; name: string; view: boolean; add: boolean; ends: number | null; limit: number | null; cap: string; kinds: FileKinds; password: string; removePassword: boolean } | null>(null);

	function startEdit(l: ShareLink) {
		editing =
			editing?.id === l.id
				? null
				: { id: l.id, name: l.name ?? '', view: l.allow_download, add: l.allow_upload, ends: l.expires_at, limit: l.max_downloads, cap: !l.allow_upload ? firstCap : l.max_upload_bytes ? 'keep' : 'none', kinds: l.upload_types, password: '', removePassword: false };
	}

	async function saveEdit(e: SubmitEvent) {
		e.preventDefault();
		const ed = editing;
		const l = links.find((x) => x.id === ed?.id);
		if (!ed || !l) return;
		const change: LinkChange = {};
		// Its name, and what it allows, can change too (K602): the server keeps the rules it was made with.
		if (ed.name !== (l.name ?? '')) change.name = ed.name;
		if (ed.view !== l.allow_download) change.allow_download = ed.view;
		if (ed.add !== l.allow_upload) change.allow_upload = ed.add;
		if (ed.ends !== (l.expires_at ?? null)) change.expires_at = ed.ends; // only a changed end is sent
		if (l.allow_download) change.max_downloads = ed.limit || null;
		// Also as uploads are turned on: they came without any limit then.
		if (ed.add && isDir && ed.cap !== 'keep') change.max_upload_bytes = ed.cap === 'none' ? null : Number(ed.cap);
		if (ed.add && isDir && String(ed.kinds ?? '') !== String(l.upload_types ?? '')) change.upload_types = ed.kinds;
		if (ed.removePassword) change.password = '';
		else if (ed.password) change.password = ed.password;
		busy = true;
		try {
			const updated = await api.updateLink(l.id, change);
			links = links.map((x) => (x.id === l.id ? updated : x));
			editing = null;
			toasts.success(t('Link changed. Its address stays the same.'));
		} catch (err) {
			toasts.error(err);
		} finally {
			busy = false;
		}
	}

	async function revoke(l: ShareLink) {
		try {
			await api.revokeLink(l.id);
			links = links.filter((x) => x.id !== l.id);
			toasts.success(t('Link turned off. People who have it can no longer open it.'));
		} catch (e) {
			toasts.error(e);
		}
	}

	let person = $state('');
	let chosen = $state<string[]>([]);
	// For a folder, what they may do besides looking (K712): tick boxes, view and add to start with. A file
	// is shared for viewing, by a link for that account.
	let rights = $state<Rights>({ can_add: false, can_change: false, can_delete: false }); // see and download only, to start with (K906)
	let members = $state<Member[]>([]);
	const loadMembers = () => {
		if (isDir) return api.members(node.id).then((m) => (members = m), () => {});
	};
	onMount(() => void loadMembers());

	let changes = 0;
	async function setRights(m: Member, change: Partial<Rights>) {
		const mine = ++changes;
		const had = { can_add: m.can_add, can_change: m.can_change, can_delete: m.can_delete };
		Object.assign(m, change); // at once: a second tick before the answer builds on this one
		try {
			await api.addMember(node.id, m.username, { can_add: m.can_add, can_change: m.can_change, can_delete: m.can_delete });
			loadMembers();
		} catch (e) {
			toasts.error(e);
			if (mine === changes) Object.assign(m, had); // what holds, not what was pressed; a later press has said all of them anew
			loadMembers();
		}
	}

	async function removeMember(m: Member) {
		try {
			await api.removeMember(node.id, m.id);
			members = members.filter((x) => x.id !== m.id);
		} catch (e) {
			toasts.error(e);
		}
	}

	// One at a time, so that a wrong name leaves the others done. It goes back into the box to be
	// corrected, and those not reached yet stay chosen.
	async function shareWithPeople(e: SubmitEvent) {
		e.preventDefault();
		const pending = person.trim();
		const all = pending && !chosen.includes(pending) ? [...chosen, pending] : [...chosen];
		chosen = all;
		person = '';
		if (!all.length) return;
		busy = true;
		const done: string[] = [];
		try {
			for (const who of all) {
				try {
					if (isDir) {
						await api.addMember(node.id, who, rights);
						loadMembers();
					} else {
						const l = await api.shareWith(node.id, who);
						links = [l, ...links.filter((x) => x.id !== l.id)];
					}
				} catch (err) {
					chosen = chosen.filter((x) => x !== who);
					person = who;
					toasts.error(err);
					return;
				}
				chosen = chosen.filter((x) => x !== who);
				done.push(who);
			}
		} finally {
			busy = false;
			if (done.length) toasts.success(t('Shared with {name}', { name: done.join(', ') }));
		}
	}

	function describe(l: ShareLink): string {
		if (l.recipient) return t('Shared with {name}', { name: l.recipient });
		const parts = [l.allow_upload ? t('Anyone with the link can upload, without seeing what is inside') : t('Anyone with the link can view and download')];
		if (l.has_password) parts.push('password');
		if (l.allow_upload) parts.push(l.max_upload_bytes ? t('{size} of {size2} received', { size: formatSize(l.uploaded_bytes), size2: formatSize(l.max_upload_bytes) }) : t('{size} received', { size: formatSize(l.uploaded_bytes) }));
		if (l.upload_types?.length) parts.push(t('Takes only: {kinds}', { kinds: sayKinds(l.upload_types) }));
		if (l.expires_at) parts.push(t('until {date}', { date: formatDate(l.expires_at) }));
		if (l.max_downloads) parts.push(t('{used} of {max} downloads used', { used: l.download_count, max: l.max_downloads }));
		else if (l.allow_download && l.download_count) parts.push(t('{n} downloads', { n: l.download_count }));
		parts.push(linkOpens(l));
		return parts.join(' · ');
	}
</script>

<dialog
	bind:this={dialog}
	aria-label={t('Share {name}', { name: node.name })}
	class="m-auto w-[min(42rem,calc(100vw-2rem))] rounded-xl border border-line bg-bg p-0 text-fg shadow-pop backdrop:bg-black/40"
	oncancel={(e) => (e.preventDefault(), onclose())}
>
	<div class="flex items-center gap-3 border-b border-line px-5 py-4">
		<Link2 size={18} class="text-accent" />
		<h2 class="min-w-0 flex-1 truncate text-base font-semibold">{t('Share “{name}”', { name: node.name })}</h2>
		<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover hover:text-fg" aria-label={t('Close')} onclick={onclose}>
			<X size={18} />
		</button>
	</div>

	<div class="max-h-[60vh] overflow-y-auto px-5 py-4">
		{#if loading}
			<div class="h-14 animate-pulse rounded-lg bg-subtle"></div>
		{:else if failed}
			<Unloaded small why={failed} again={() => Promise.all([load(), loadMembers()])} />
		{:else if links.length}
			<ul class="space-y-3">
				{#each links as l (l.id)}
					<li class="rounded-lg border border-line p-3">
						<div class="flex items-start gap-2 text-xs text-muted">
							{#if l.allow_upload}<Inbox size={14} class="mt-px shrink-0" />{:else}<Link2 size={14} class="mt-px shrink-0" />{/if}
							{#if l.has_password}<KeyRound size={14} class="mt-px shrink-0" />{/if}
							<!-- A click on what the link is opens its editor, as the pencil does (K725). -->
							<button type="button" class="text-left hover:text-fg" onclick={() => startEdit(l)}>{#if l.name}<span class="font-medium text-fg">{l.name}</span> · {/if}{describe(l)}</button>
						</div>
						<div class="mt-2 flex gap-2">
							<input
								id="link-{l.id}"
								readonly
								value={urlOf(l)}
								aria-label={t('Link')}
								class="h-9 min-w-0 flex-1 rounded-md border border-line bg-subtle px-2.5 font-mono text-xs"
								onfocus={(e) => e.currentTarget.select()}
							/>
							<button type="button" class="flex h-9 items-center gap-1.5 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover" onclick={() => copy(l)}>
								{#if copied === l.id}<Check size={15} /> {t('Copied')}{:else}<Copy size={15} /> {t('Copy')}{/if}
							</button>
							<button
								type="button"
								class="grid size-9 place-items-center rounded-md text-muted hover:bg-hover hover:text-fg"
								aria-label={t('Change this link')}
								title={t('Change this link')}
								aria-expanded={editing?.id === l.id}
								onclick={() => startEdit(l)}
							>
								<Pencil size={16} />
							</button>
							<button
								type="button"
								class="grid size-9 place-items-center rounded-md text-muted hover:bg-hover hover:text-danger"
								aria-label={t('Turn off this link')}
								title={t('Turn off this link')}
								onclick={() => revoke(l)}
							>
								<Trash2 size={16} />
							</button>
						</div>
						{#if editing?.id === l.id}
							<form class="mt-3 space-y-3 rounded-md bg-subtle p-3" aria-label={t('Change link')} onsubmit={saveEdit}>
								<label class="flex flex-col gap-1">
									<span class="font-medium">{t('Name')} <span class="font-normal text-muted">{t('(only you see it)')}</span></span>
									<input bind:value={editing.name} maxlength="120" aria-label={t('Link name')} placeholder={t('None')} class="h-9 rounded-md border border-line-strong bg-bg px-2.5" />
								</label>
								{#if !l.recipient}
								<label class="flex items-center gap-2">
									<input type="checkbox" bind:checked={editing.view} class="size-4 accent-accent" />
									<span>{t('People can view and download')}</span>
								</label>
								{/if}
								{#if isDir && !l.recipient}
									<label class="flex items-center gap-2">
										<input type="checkbox" bind:checked={editing.add} class="size-4 accent-accent" />
										<span>{t('People can add files')}</span>
									</label>
								{/if}
								<EndsField bind:ends={editing.ends} />
								{#if l.allow_download}
									<label class="flex flex-col gap-1">
										<span class="font-medium">{t('Download limit')} <span class="font-normal text-muted">{t('(empty: none)')}</span></span>
										<input type="number" min="1" max="1000000" bind:value={editing.limit} aria-label={t('Download limit')} class="h-9 rounded-md border border-line-strong bg-bg px-2.5" />
									</label>
								{/if}
								{#if editing.add && isDir && !l.recipient}
									<label class="flex flex-col gap-1">
										<span class="font-medium">{t('Total upload limit')}</span>
										<select bind:value={editing.cap} class="h-9 rounded-md border border-line-strong bg-bg px-2">
											{#if l.max_upload_bytes}<option value="keep">{t('Keep ({size})', { size: formatSize(l.max_upload_bytes) })}</option>{/if}
											<option value={String(100 * 1024 ** 2)}>{t('100 MB')}</option>
											<option value={String(1024 ** 3)}>{t('1 GB')}</option>
											<option value={String(10 * 1024 ** 3)}>{t('10 GB')}</option>
											<option value={String(100 * 1024 ** 3)}>{t('100 GB')}</option>
											<option value="none">{t('No limit')}</option>
										</select>
									</label>
									<FileKindsField bind:kinds={editing.kinds} />
								{/if}
								<!-- For one person there is none to set: they sign in. One from before can be taken away. -->
								{#if !l.recipient || l.has_password}
								<div class="flex flex-col gap-1">
									<span class="font-medium">{t('Password')}</span>
									{#if !l.recipient}
									<PasswordInput
										bind:value={editing.password}
										disabled={editing.removePassword}
										minlength={4}
										autocomplete="off"
										aria-label={t('New link password')}
										placeholder={l.has_password ? t('Leave empty to keep it') : t('None')}
										class="h-9 rounded-md border border-line-strong bg-bg px-2.5 disabled:opacity-50"
									/>
									{/if}
									{#if l.has_password}
										<label class="flex items-center gap-2"><input type="checkbox" bind:checked={editing.removePassword} class="accent-[var(--kc-accent)]" /> {t('Remove the password')}</label>
									{/if}
								</div>
								{/if}
								<div class="flex justify-end gap-2">
									<button type="button" class="h-9 rounded-md px-4 hover:bg-hover" onclick={() => (editing = null)}>{t('Cancel')}</button>
									<button type="submit" disabled={busy} class="h-9 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-60">{t('Save')}</button>
								</div>
							</form>
						{/if}
					</li>
				{/each}
			</ul>
		{:else}
			<p class="text-muted">{isDir ? t('No links yet. Only you can see this folder.') : t('No links yet. Only you can see this file.')}</p>
		{/if}

		{#if fragment}
			<p class="mt-4 text-muted">{t('The link carries the key of this one file. Whoever has the whole link can open it, and the server cannot.')}</p>
		{:else}
		<form class="mt-5 border-t border-line pt-4" onsubmit={shareWithPeople}>
			<h3 class="mb-2 font-medium">{t('Share with a person on this server')}</h3>
			<div class="flex items-end gap-2">
				<PeopleField bind:people={chosen} bind:typing={person} />
				<button type="submit" disabled={busy} class="h-9 self-start rounded-md border border-line px-4 font-medium hover:bg-hover disabled:opacity-60">{t('Share')}</button>
			</div>
			{#if isDir}
				<fieldset class="mt-2 flex flex-wrap gap-x-4 gap-y-1" aria-label={t('What they can do')}>
					<label class="flex items-center gap-1.5 text-muted"><input type="checkbox" checked disabled class="accent-[var(--kc-accent)]" /> {t('Can view')}</label>
					<label class="flex items-center gap-1.5"><input type="checkbox" bind:checked={rights.can_add} class="accent-[var(--kc-accent)]" /> {t('Can add')}</label>
					<label class="flex items-center gap-1.5"><input type="checkbox" bind:checked={rights.can_change} class="accent-[var(--kc-accent)]" /> {t('Can edit')}</label>
					<label class="flex items-center gap-1.5"><input type="checkbox" bind:checked={rights.can_delete} class="accent-[var(--kc-accent)]" /> {t('Can delete')}</label>
				</fieldset>
			{/if}
			<p class="mt-1 text-xs text-muted">{isDir ? `${t('They find it under Shared with me. What they delete goes to your trash.')} ${t('What they add takes room in your storage, not in theirs.')}` : t('They can view and download it, signed in, under Shared with me. Nobody else can use that link.')}</p>
			{#if members.length}
				<h4 class="mt-3 mb-1 text-xs font-medium text-muted">{t('People in this folder')}</h4>
				<ul class="divide-y divide-line rounded-lg border border-line">
					{#each members as m (m.id)}
						<li class="flex items-center gap-2 px-3 py-1.5">
							<span class="min-w-0 flex-1 truncate">{m.display_name || m.username}</span>
							<span class="flex gap-2 text-xs" role="group" aria-label={t('What {name} can do', { name: m.username })}>
								<label class="flex items-center gap-1"><input type="checkbox" checked={m.can_add} onchange={(e) => setRights(m, { can_add: e.currentTarget.checked })} class="accent-[var(--kc-accent)]" /> {t('Can add')}</label>
								<label class="flex items-center gap-1"><input type="checkbox" checked={m.can_change} onchange={(e) => setRights(m, { can_change: e.currentTarget.checked })} class="accent-[var(--kc-accent)]" /> {t('Can edit')}</label>
								<label class="flex items-center gap-1"><input type="checkbox" checked={m.can_delete} onchange={(e) => setRights(m, { can_delete: e.currentTarget.checked })} class="accent-[var(--kc-accent)]" /> {t('Can delete')}</label>
							</span>
							<button type="button" class="grid size-8 place-items-center rounded-md text-muted hover:bg-hover hover:text-danger" aria-label={t('Take away {name}\'s access', { name: m.username })} title={t('Take away {name}\'s access', { name: m.username })} onclick={() => removeMember(m)}><UserMinus size={15} /></button>
						</li>
					{/each}
				</ul>
			{/if}
		</form>
		{/if}

		<form class="mt-5 space-y-4 border-t border-line pt-4" onsubmit={create}>
			<h3 class="font-medium">{t('New link')}</h3>
			{#if isDir}
				<fieldset class="space-y-2">
					<legend class="sr-only">{t('What people can do')}</legend>
					<label class="flex items-start gap-2.5">
						<input type="radio" bind:group={mode} value="view" class="mt-1 accent-[var(--kc-accent)]" />
						<span>{t('View and download')}<span class="block text-xs text-muted">{t('People see the folder and can download files.')}</span></span>
					</label>
					<label class="flex items-start gap-2.5">
						<input type="radio" bind:group={mode} value="upload" class="mt-1 accent-[var(--kc-accent)]" />
						<span
							>{t('Upload only')}<span class="block text-xs text-muted"
								>{t('A drop box: people can add files but cannot see what is inside, or replace anything.')}</span
							></span
						>
					</label>
				</fieldset>
			{/if}

			<div class="grid gap-4 sm:grid-cols-2">
				<EndsField bind:ends />
				{#if mode === 'upload'}
					<label class="flex flex-col gap-1.5">
						<span class="font-medium">{t('Total upload limit')}</span>
						<select bind:value={uploadCap} class="h-9 rounded-md border border-line-strong bg-bg px-2">
							<option value={String(100 * 1024 ** 2)}>{t('100 MB')}</option>
							<option value={String(1024 ** 3)}>{t('1 GB')}</option>
							<option value={String(10 * 1024 ** 3)}>{t('10 GB')}</option>
							<option value={String(100 * 1024 ** 3)}>{t('100 GB')}</option>
							<option value="none">{t('No limit')}</option>
						</select>
						<span class="text-xs text-muted">{t('What they add takes room in your storage.')}</span>
					</label>
					<FileKindsField bind:kinds />
				{/if}
				{#if mode === 'view'}
					<div class="flex flex-col gap-1.5">
						<label class="flex items-center gap-2 font-medium">
							<input type="checkbox" bind:checked={useLimit} class="accent-[var(--kc-accent)]" /> {t('Limit downloads')}
						</label>
						<input
							type="number"
							min="1"
							max="1000000"
							bind:value={limit}
							disabled={!useLimit}
							aria-label={t('Maximum downloads')}
							class="h-9 rounded-md border border-line-strong bg-bg px-2.5 disabled:opacity-50"
						/>
					</div>
				{/if}
			</div>

			<div class="flex flex-col gap-1.5">
				<label class="flex items-center gap-2 font-medium">
					<input type="checkbox" bind:checked={usePassword} class="accent-[var(--kc-accent)]" /> {t('Require a password')}
				</label>
				{#if usePassword}
					<PasswordInput
						bind:value={password}
						minlength={4}
						required
						autocomplete="off"
						aria-label={t('Link password')}
						placeholder={t('At least 4 characters')}
						class="h-9 rounded-md border border-line-strong bg-bg px-2.5"
					/>
				{/if}
			</div>

			<div class="flex justify-end">
				<button type="submit" disabled={busy} class="h-9 rounded-md bg-accent px-4 font-medium text-accent-fg hover:bg-accent-hover disabled:opacity-60">
					{busy ? t('Creating…') : t('Create and copy link')}
				</button>
			</div>
		</form>
	</div>
</dialog>
