<script lang="ts">
	import { isBlend } from '#lib/model-files.ts';
	import type { Snippet } from 'svelte';
	import { hasThumbnail, ownerSource, type FileSource, type Node } from '#lib/api.ts';
	import { madeByBrowser, requestThumbnail } from '#lib/thumbnails.ts';
	import { thumbhashUrl } from '#lib/thumbhash.ts';

	let { entry, source, class: className = '', sizes = '48px', mark }: { entry: Node; source: FileSource; class?: string; sizes?: string; mark?: Snippet } = $props(); // mark: lies on the picture, and not on the icon where there is none

	const url = $derived(source.thumbnailUrl(entry));
	// A card on a sharp screen needs more than 256 pixels; a row's small picture does not. 768 is what the
	// server has ready, and the app's size too: any other is made while one looks (ADR 0052).
	const sharper = $derived(`${url} 256w, ${source.thumbnailUrl(entry, 768)} 768w`);
	let missing = $state(''); // the address that had no picture
	let made = $state(''); // the address the browser made a picture for
	let onRequest = $state<string | null>(null); // a picture the source made for us
	// Its colours at once, under the picture while it comes: no grey tiles while scrolling.
	let near = $state(false);
	const hint = $derived(near ? thumbhashUrl(entry.thumbhash) : null);
	function whenNear(el: HTMLElement) {
		const watcher = new IntersectionObserver(
			([seen]) => {
				if (!seen.isIntersecting) return;
				near = true;
				watcher.disconnect();
			},
			{ rootMargin: '800px' }
		);
		watcher.observe(el);
		return { destroy: () => watcher.disconnect() };
	}

	// Falls back to the icon underneath if there is no picture (a corrupt or huge
	// image, a video this browser cannot play).
	async function onerror() {
		const wanted = url;
		missing = wanted;
		if (made !== wanted && source === ownerSource && madeByBrowser(entry) && (await requestThumbnail(entry))) {
			made = wanted;
			missing = '';
		}
	}

	// Making one is real work: only for what comes into view.
	function whenSeen(el: HTMLElement) {
		const watcher = new IntersectionObserver(
			async ([seen]) => {
				if (!seen.isIntersecting) return;
				watcher.disconnect();
				onRequest = (await source.thumbnail?.(entry)) ?? null;
			},
			{ rootMargin: '200px' }
		);
		watcher.observe(el);
		return { destroy: () => watcher.disconnect() };
	}
</script>

{#if source.thumbnail}
	{#if hasThumbnail(entry) || madeByBrowser(entry)}
		<span use:whenSeen class="pointer-events-none absolute inset-0">
			{#if onRequest}<img src={onRequest} alt="" draggable="false" class={className} />{@render mark?.()}{/if}
		</span>
	{/if}
{:else if hasThumbnail(entry) || madeByBrowser(entry) || (entry.kind === 'file' && isBlend(entry.name))}
	<!-- The picture over it is clear while it comes: its own grey would hide the colours. -->
	{#if hint && missing !== url}<img src={hint} alt="" draggable="false" class={className} data-thumbhash />{/if}
	{#key made}
		<img use:whenNear src={url} srcset={sharper} sizes={sizes} alt="" loading="lazy" decoding="async" draggable="false" class={[className, missing === url && 'hidden']} style:background-color={hint ? 'transparent' : null} {onerror} />
	{/key}
	{#if missing !== url}{@render mark?.()}{/if}
{/if}
