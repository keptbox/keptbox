// Every sheet from the bottom of a phone goes down with a finger, as the ⋮ menu's does (K1015, K1501):
// the handle at its top follows the finger; let go far enough, or with a flick, it closes, otherwise it
// springs back. On a wide screen, where the same dialog sits in the middle, nothing moves.

export type DragDown = { onclose: () => void; sheet?: () => HTMLElement | null };

export function dragDown(handle: HTMLElement, options: DragDown) {
	let opts = options;
	let from = 0, at = 0, last = 0, lastT = 0, speed = 0;
	const sheet = () => opts.sheet?.() ?? handle.closest<HTMLElement>('dialog, [data-sheet]');
	const narrow = () => window.innerWidth < 640;
	function down(e: PointerEvent) {
		if (!narrow() || e.button > 0) return;
		const s = sheet();
		if (!s) return;
		from = last = e.clientY;
		lastT = performance.now();
		at = speed = 0;
		s.style.transition = 'none';
		handle.setPointerCapture(e.pointerId);
	}
	function move(e: PointerEvent) {
		if (!from) return;
		const s = sheet();
		if (!s) return;
		at = Math.max(0, e.clientY - from);
		const now = performance.now();
		speed = (e.clientY - last) / Math.max(1, now - lastT); // px per ms, downwards
		last = e.clientY;
		lastT = now;
		s.style.transform = `translateY(${at}px)`;
	}
	function up() {
		if (!from) return;
		from = 0;
		const s = sheet();
		if (!s) return;
		const height = s.getBoundingClientRect().height;
		if (at > Math.min(120, height * 0.3) || speed > 0.6) {
			s.style.transition = 'transform 160ms ease-in';
			s.style.transform = `translateY(${height}px)`;
			setTimeout(() => opts.onclose(), 150);
		} else {
			s.style.transition = 'transform 220ms cubic-bezier(.2,1.4,.4,1)'; // back, with a little spring
			s.style.transform = '';
		}
	}
	handle.style.touchAction = 'none';
	handle.addEventListener('pointerdown', down);
	handle.addEventListener('pointermove', move);
	handle.addEventListener('pointerup', up);
	handle.addEventListener('pointercancel', up);
	return {
		update: (next: DragDown) => (opts = next),
		destroy: () => {
			handle.removeEventListener('pointerdown', down);
			handle.removeEventListener('pointermove', move);
			handle.removeEventListener('pointerup', up);
			handle.removeEventListener('pointercancel', up);
		}
	};
}
