<script lang="ts">
	// The selection bar's buttons for one's own photos, the same on Photos, albums and people (K1732); ⋮
	// beside them has the rest (photoMenu).
	import { Download, FolderInput, ImagePlus, Share2, Trash2 } from '@lucide/svelte';
	import type { Node } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { downloadNodes, photoDialogs, shareItems, trashNodes } from '#lib/photoActions.svelte.ts';
	import { isAudio } from '#lib/player.svelte.ts';
	import Menu from './Menu.svelte';

	let { chosen, after, album = true }: { chosen: Node[]; after?: () => void; album?: boolean } = $props();
	const button = 'flex h-10 items-center gap-2 rounded-md px-3 hover:bg-hover max-sm:px-2.5';
	let sharing = $state<DOMRect | null>(null); // the Share button's place, its menu open under it (K7202)
</script>

<button type="button" aria-label={t('Download')} class={button} onclick={() => downloadNodes(chosen)}><Download size={16} class="text-muted" /> <span class="max-sm:hidden">{t('Download')}</span></button>
<button type="button" aria-label={t('Share')} aria-haspopup="menu" class={button} onclick={(e) => (sharing = e.currentTarget.getBoundingClientRect())}><Share2 size={16} class="text-muted" /> <span class="max-sm:hidden">{t('Share')}</span></button>
{#if sharing}
	<Menu items={shareItems(chosen)} x={sharing.left} y={sharing.bottom + 6} anchor={sharing} onclose={() => (sharing = null)} />
{/if}
{#if album}
	<button type="button" aria-label={t('Add to album')} class={button} onclick={() => (photoDialogs.albumFor = { ids: chosen.map((n) => n.id), kind: chosen.every(isAudio) ? 'music' : 'photos', after })}><ImagePlus size={16} class="text-muted" /> <span class="max-sm:hidden">{t('Add to album')}</span></button>
{/if}
<button type="button" aria-label={t('Move to…')} class={[button, 'max-md:hidden']} onclick={() => (photoDialogs.moveFor = { items: chosen, after })}><FolderInput size={16} class="text-muted" /> <span class="max-lg:hidden">{t('Move to…')}</span></button>
<button type="button" aria-label={t('Move to trash')} class={[button, 'text-danger']} onclick={() => trashNodes(chosen, after)}><Trash2 size={16} /> <span class="max-sm:hidden">{t('Move to trash')}</span></button>
