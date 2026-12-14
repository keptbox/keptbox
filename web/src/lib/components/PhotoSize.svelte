<script lang="ts" module>
	import { fileView } from '#lib/view.svelte.ts';

	// Ctrl and the wheel, or two fingers, make the tiles larger or smaller, not the page (K1129): a listener that may say no
	// to the browser's own zoom, which Svelte's onwheel, passive, cannot. On every page of photos (K1725).
	export function ctrlWheel(el: HTMLElement) {
		let last = 0;
		const wheel = (e: WheelEvent) => {
			if (!e.ctrlKey) return;
			e.preventDefault();
			if (performance.now() - last < 180) return; // one step per turn, not per tick of a touchpad
			last = performance.now();
			fileView.setPhotoSize(fileView.photoSize + (e.deltaY < 0 ? 1 : -1));
		};
		el.addEventListener('wheel', wheel, { passive: false });
		// Two fingers on a phone, as in the app (the owner, 2026-12-08): apart makes them larger, together
		// smaller, a step each time they have moved far enough, remembered as the buttons are. The page
		// itself is not zoomed there; one finger still scrolls.
		let apart = 0;
		const distance = (e: TouchEvent) => Math.hypot(e.touches[0].clientX - e.touches[1].clientX, e.touches[0].clientY - e.touches[1].clientY);
		const touch = (e: TouchEvent) => {
			apart = e.touches.length === 2 ? distance(e) : 0;
		};
		const move = (e: TouchEvent) => {
			if (e.touches.length !== 2 || !apart) return;
			const ratio = distance(e) / apart;
			if (ratio > 1.3) fileView.setPhotoSize(fileView.photoSize + 1);
			else if (ratio < 0.75) fileView.setPhotoSize(fileView.photoSize - 1);
			else return;
			apart = distance(e);
		};
		el.style.touchAction = 'pan-x pan-y';
		el.addEventListener('touchstart', touch, { passive: true });
		el.addEventListener('touchend', touch, { passive: true });
		el.addEventListener('touchcancel', touch, { passive: true });
		el.addEventListener('touchmove', move, { passive: true });
		return {
			destroy: () => {
				el.removeEventListener('wheel', wheel);
				el.removeEventListener('touchstart', touch);
				el.removeEventListener('touchend', touch);
				el.removeEventListener('touchcancel', touch);
				el.removeEventListener('touchmove', move);
			}
		};
	}
</script>

<script lang="ts">
	// The tiles' size, as a pinch in the app (K1129), the same on every page of photos: Photos, an album, a
	// person (K1725). One choice for all of them.
	import { Minus, Plus } from '@lucide/svelte';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { PHOTO_SIZES } from '#lib/view.svelte.ts';
</script>

<div class="flex shrink-0 rounded-md border border-line p-0.5 max-sm:hidden" role="group" aria-label={t('Size')}>
	<button type="button" aria-label={t('Smaller')} title={t('Smaller')} disabled={fileView.photoSize === 0} class="grid size-8 place-items-center rounded text-muted hover:text-fg disabled:opacity-40" onclick={() => fileView.setPhotoSize(fileView.photoSize - 1)}><Minus size={16} /></button>
	<button type="button" aria-label={t('Larger')} title={t('Larger')} disabled={fileView.photoSize === PHOTO_SIZES.length - 1} class="grid size-8 place-items-center rounded text-muted hover:text-fg disabled:opacity-40" onclick={() => fileView.setPhotoSize(fileView.photoSize + 1)}><Plus size={16} /></button>
</div>
