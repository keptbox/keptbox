/** The page being opened and what it still waits for: the thin line at the top, from one place for every page. What
 *  the page asks again later, as files change, is not opening it and shows nothing. */
let waiting = 0, page = 0, open = false;
let shown = $state(false);
let late: ReturnType<typeof setTimeout> | undefined, rest: ReturnType<typeof setTimeout> | undefined;

export const opening = {
	/** Whether to show that it is on its way: only when that takes longer than a glance. */
	get shown() {
		return shown;
	}
};

/** Another page is being opened: before it is drawn, as it asks while it is made. */
export function opened() {
	page++;
	waiting = 0;
	open = true;
	shown = false;
	clearTimeout(late);
	clearTimeout(rest);
	late = setTimeout(() => (shown = open && waiting > 0), 250);
	rest = setTimeout(done, 1500); // a page that asks the server nothing
}

function done() {
	if (waiting) return;
	open = shown = false;
}

/** A question to the server; what comes back is called with its answer. */
export function asks(): () => void {
	if (!open) return () => {};
	const mine = page;
	waiting++;
	let over = false;
	return () => {
		if (over || mine !== page) return;
		over = true;
		waiting--;
		clearTimeout(rest);
		if (!waiting) rest = setTimeout(done, 120); // the answer may bring the next question
	};
}
