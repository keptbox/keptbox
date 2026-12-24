/** Every film plays this fast until the page is loaded again. */
export const film = $state({ speed: 1 });
export const filmSpeeds = [0.5, 0.75, 1, 1.25, 1.5, 1.75, 2];

/** One step faster (1) or slower (-1). */
export function stepSpeed(by: number) {
	const i = filmSpeeds.indexOf(film.speed);
	film.speed = filmSpeeds[Math.min(filmSpeeds.length - 1, Math.max(0, i + by))];
}
