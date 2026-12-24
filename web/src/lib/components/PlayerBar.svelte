<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import { ListMusic, Moon, Pause, Play, Repeat, Repeat1, Shuffle, SkipBack, SkipForward, X } from '@lucide/svelte';
	import { songSource } from '#lib/api.ts';
	import { player } from '#lib/player.svelte.ts';
	import { songAlbum, songArtist, songLine, songTitle } from '#lib/songs.ts';
	import Menu, { type MenuItem } from './Menu.svelte';
	import SongCover from './SongCover.svelte';

	let queueOpen = $state(false);
	let menu = $state<{ x: number; y: number; items: MenuItem[] } | null>(null);
	function askSleep(e: MouseEvent & { currentTarget: HTMLElement }) {
		const r = e.currentTarget.getBoundingClientRect();
		menu = {
			x: r.right - 224,
			y: r.top - 4,
			items: [
				...[15, 30, 45, 60, 90].map((n) => ({ label: t('{n} minutes', { n }), icon: Moon, action: () => player.sleepIn(n) })),
				{ label: t('At the end of this one'), checked: player.sleep === 'end', action: () => player.sleepIn('end') },
				...(player.sleep === null ? [] : [{ label: t('Turn off'), icon: X, action: () => player.sleepIn(null) }])
			]
		};
	}
	// Of a queue of thousands, those around the one that plays.
	const near = $derived(player.queue.map((n, i) => ({ n, i })).slice(Math.max(0, player.index - 50), player.index + 250));
	const sleepSaid = $derived(player.sleep === null ? t('Sleep timer') : player.sleep === 'end' ? t('Sleep timer: at its end') : t('Sleep timer: {n} min', { n: player.sleep }));
	// The one that plays is in sight when the queue opens.
	function toPlaying(el: HTMLElement) {
		el.querySelector('[aria-current]')?.scrollIntoView({ block: 'center' });
	}

	let audio = $state<HTMLAudioElement>();
	const current = $derived(player.current);

	$effect(() => {
		player.element = audio ?? null;
	});

	// A new song: start it, and tell the system what is playing.
	$effect(() => {
		const url = player.url;
		if (!audio || !url) return;
		audio.src = url;
		audio.play().catch(() => {});
		if ('mediaSession' in navigator && current) {
			navigator.mediaSession.metadata = new MediaMetadata({
				title: songTitle(current),
				artist: songArtist(current),
				album: songAlbum(current) || 'KeptBox',
				artwork: current.song?.cover ? [{ src: songSource(current).thumbnailUrl(current, 768), type: 'image/jpeg' }] : []
			});
		}
	});

	$effect(() => {
		if (!('mediaSession' in navigator)) return;
		const session = navigator.mediaSession;
		const handlers: [MediaSessionAction, MediaSessionActionHandler][] = [
			['play', () => player.toggle()],
			['pause', () => player.toggle()],
			['previoustrack', () => player.previous()],
			['nexttrack', () => player.next()],
			['seekto', (d) => d.seekTime !== undefined && player.seek(d.seekTime)]
		];
		for (const [action, handler] of handlers) session.setActionHandler(action, handler);
		return () => {
			for (const [action] of handlers) session.setActionHandler(action, null);
		};
	});

	function time(s: number) {
		if (!Number.isFinite(s)) return '0:00';
		const m = Math.floor(s / 60);
		return `${m}:${String(Math.floor(s % 60)).padStart(2, '0')}`;
	}
</script>

<audio
	bind:this={audio}
	onplay={() => (player.playing = true)}
	onpause={() => (player.playing = false)}
	ontimeupdate={(e) => (player.time = e.currentTarget.currentTime)}
	ondurationchange={(e) => (player.duration = e.currentTarget.duration)}
	onended={() => player.ended()}
></audio>

{#if current}
	<!-- On a phone: the controls get a row of their own at the bottom, within reach of the thumb, and closing moves far away from them. -->
	<section
		aria-label={t('Music player')}
		bind:clientHeight={player.barHeight}
		class="flex shrink-0 flex-wrap items-center gap-x-3 gap-y-1 border-t border-line bg-subtle px-3 pt-2 pb-2 max-md:pb-[max(0.75rem,env(safe-area-inset-bottom))]"
	>
		{#if queueOpen}
			<ul aria-label={t('Queue')} use:toPlaying class="order-first max-h-[45dvh] w-full overflow-y-auto border-b border-line pb-1">
				{#each near as { n, i } (n.id)}
					<li class="flex items-center gap-1 rounded-md hover:bg-hover">
						<button type="button" aria-current={i === player.index ? 'true' : undefined} class="flex min-w-0 flex-1 items-center gap-3 px-2 py-1.5 text-start" onclick={() => player.jump(i)}>
							<SongCover node={n} class="size-9 rounded" />
							<span class="min-w-0 flex-1"><span class={['block truncate font-medium', i === player.index && 'text-accent']}>{songTitle(n)}</span><span class="block truncate text-sm text-muted">{songLine(n)}</span></span>
						</button>
						{#if i !== player.index}<button type="button" aria-label={t('Take {name} out of the queue', { name: songTitle(n) })} class="grid size-9 place-items-center rounded-md text-muted hover:text-fg" onclick={() => player.remove(i)}><X size={16} /></button>{/if}
					</li>
				{/each}
			</ul>
		{/if}
		<SongCover node={current} class="size-10 rounded-md" />
		<div class="min-w-0 flex-1" title={current.name}>
			<p class="truncate font-medium">{songTitle(current)}</p>
			{#if songArtist(current)}<p class="truncate text-sm text-muted">{songArtist(current)}</p>{/if}
		</div>
		<div class="flex items-center max-md:order-2 max-md:w-full max-md:justify-center max-md:gap-5">
			<button type="button" aria-label={t('Shuffle')} aria-pressed={player.shuffle} class={['grid size-10 place-items-center rounded-md hover:bg-hover max-md:size-14', player.shuffle ? 'text-accent' : 'text-muted']} onclick={() => player.toggleShuffle()}>
				<Shuffle size={18} class="max-md:size-6" />
			</button>
			<button type="button" aria-label={t('Previous')} class="grid size-10 place-items-center rounded-md hover:bg-hover max-md:size-14" onclick={() => player.previous()}>
				<SkipBack size={18} class="max-md:size-7" />
			</button>
			<button type="button" aria-label={player.playing ? t('Pause') : t('Play')} class="grid size-10 place-items-center rounded-full bg-accent text-accent-fg hover:bg-accent-hover max-md:size-16" onclick={() => player.toggle()}>
				{#if player.playing}<Pause size={18} class="max-md:size-7" />{:else}<Play size={18} class="max-md:size-7" />{/if}
			</button>
			<button type="button" aria-label={t('Next')} disabled={!player.hasNext} class="grid size-10 place-items-center rounded-md hover:bg-hover disabled:opacity-30 max-md:size-14" onclick={() => player.next()}>
				<SkipForward size={18} class="max-md:size-7" />
			</button>
			<button type="button" aria-label={player.loop === 'one' ? t('Repeat this song') : player.loop === 'all' ? t('Repeat all') : t('Repeat off')} class={['grid size-10 place-items-center rounded-md hover:bg-hover max-md:size-14', player.loop === 'off' ? 'text-muted' : 'text-accent']} onclick={() => player.cycleLoop()}>
				{#if player.loop === 'one'}<Repeat1 size={18} class="max-md:size-6" />{:else}<Repeat size={18} class="max-md:size-6" />{/if}
			</button>
		</div>
		<button type="button" aria-label={sleepSaid} title={sleepSaid} class={['flex h-10 min-w-10 items-center justify-center gap-1 rounded-md px-1.5 text-sm hover:bg-hover', player.sleep === null ? 'text-muted' : 'text-accent']} onclick={askSleep}>
			<Moon size={18} />{#if typeof player.sleep === 'number'}<span class="tabular-nums">{player.sleep}</span>{/if}
		</button>
		<button type="button" aria-label={t('Queue')} title={t('Queue')} aria-expanded={queueOpen} class={['grid size-10 place-items-center rounded-md hover:bg-hover', queueOpen ? 'text-accent' : 'text-muted']} onclick={() => (queueOpen = !queueOpen)}>
			<ListMusic size={18} />
		</button>
		<button type="button" aria-label={t('Close player')} class="grid size-10 place-items-center rounded-md text-muted hover:bg-hover" onclick={() => player.stop()}>
			<X size={18} />
		</button>
		<div class="order-1 flex w-full items-center gap-2 text-xs text-muted tabular-nums">
			<span>{time(player.time)}</span>
			<input
				type="range"
				aria-label={t('Position')}
				class="min-w-0 flex-1 accent-[var(--kc-accent)]"
				min="0"
				max={player.duration || 0}
				step="any"
				value={player.time}
				oninput={(e) => player.seek(Number(e.currentTarget.value))}
			/>
			<span>{time(player.duration)}</span>
		</div>
	</section>
{/if}

{#if menu}<Menu {...menu} above onclose={() => (menu = null)} />{/if}
