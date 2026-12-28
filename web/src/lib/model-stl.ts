// An .stl written as text, read in one pass, so that the time grows with its length and no faster (ADR 0111). What was cut off in the
// middle is shown as far as it goes.
import { BufferGeometry, Float32BufferAttribute } from 'three';

/** Whether it is text, as the library sees it: not as long as it says for the binary kind, and "solid" at its beginning. */
export function stlIsText(data: ArrayBuffer): boolean {
	if (data.byteLength >= 84 && 84 + new DataView(data).getUint32(80, true) * 50 === data.byteLength) return false;
	return /^[^]{0,4}solid/.test(String.fromCharCode(...new Uint8Array(data, 0, Math.min(9, data.byteLength))));
}

export function textStl(text: string): BufferGeometry {
	const points: number[] = [], normals: number[] = [];
	const three = (m: RegExpMatchArray) => [+m[1], +m[2], +m[3]];
	let normal = [0, 0, 0];
	for (let at = 0; ; ) {
		const from = text.indexOf('facet', at), to = from < 0 ? -1 : text.indexOf('endfacet', from + 5);
		if (to < 0) break; // cut off in the middle: what came before it is shown
		at = to + 8;
		const facet = text.slice(from, to), looks = /normal\s+(\S+)\s+(\S+)\s+(\S+)/.exec(facet);
		if (looks && three(looks).every(Number.isFinite)) normal = three(looks);
		const corners = [...facet.matchAll(/vertex\s+(\S+)\s+(\S+)\s+(\S+)/g)].flatMap(three);
		if (corners.length !== 9 || !corners.every(Number.isFinite)) continue; // no triangle
		points.push(...corners);
		normals.push(...normal, ...normal, ...normal);
	}
	const shape = new BufferGeometry();
	shape.setAttribute('position', new Float32BufferAttribute(points, 3));
	shape.setAttribute('normal', new Float32BufferAttribute(normals, 3));
	return shape;
}
