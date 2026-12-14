// Any modal dialog closes on a click outside it, on its dimmed ground (K1130). Not when a press began
// inside and ended outside, as when selecting text: only a press and a release both out of the box.
// It goes the way Escape goes, through the dialog's cancel event, so a dialog that must not close now
// (busy, or with something unsaved) says no the same way it does to Escape.

function outside(d: HTMLDialogElement, e: MouseEvent): boolean {
	const r = d.getBoundingClientRect();
	return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
}

export function closeOnOutsideClick(doc: Document = document): () => void {
	let downOut: HTMLDialogElement | null = null;
	const down = (e: PointerEvent) => {
		const d = e.target;
		downOut = d instanceof HTMLDialogElement && d.open && d.matches(':modal') && outside(d, e) ? d : null;
	};
	const click = (e: MouseEvent) => {
		const d = e.target;
		const began = downOut;
		downOut = null;
		if (!(d instanceof HTMLDialogElement) || d !== began || !d.open || !outside(d, e)) return;
		if (d.dispatchEvent(new Event('cancel', { cancelable: true }))) d.close();
	};
	doc.addEventListener('pointerdown', down, true);
	doc.addEventListener('click', click, true);
	return () => {
		doc.removeEventListener('pointerdown', down, true);
		doc.removeEventListener('click', click, true);
	};
}
