<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import { Music, Pause, Play, Repeat, Repeat1, Shuffle, SkipBack, SkipForward, X } from '@lucide/svelte';
	import { player } from '#lib/player.svelte.ts';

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
			navigator.mediaSession.metadata = new MediaMetadata({ title: current.name.replace(/\.[^.]+$/, ''), album: 'KeptBox' });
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
		<Music size={18} class="shrink-0 text-accent" />
		<span class="min-w-0 flex-1 truncate font-medium" title={current.name}>{current.name}</span>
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
