// The map's pictures come from a third party, so nothing is asked of it until the person says so.
const CHOICE = 'kept-map-tiles';

export function mapTilesChosen() {
	try {
		return localStorage.getItem(CHOICE) === 'yes';
	} catch {
		return false;
	}
}

export function chooseMapTiles(on: boolean) {
	try {
		if (on) localStorage.setItem(CHOICE, 'yes');
		else localStorage.removeItem(CHOICE);
	} catch {}
}

// Satellite pictures come from Esri (K817): another third party, asked for on its own, once. Then the
// map remembers which of the two was last looked at: 'yes' satellite, 'no' the map, nothing never asked.
const SATELLITE = 'kept-map-satellite';

function read() {
	try {
		return localStorage.getItem(SATELLITE);
	} catch {
		return null;
	}
}

export const satelliteChosen = () => read() === 'yes';
export const satelliteAsked = () => read() !== null;

export function chooseSatellite(on: boolean) {
	try {
		localStorage.setItem(SATELLITE, on ? 'yes' : 'no');
	} catch {}
}
