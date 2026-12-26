// Unpacks models packed with Draco, in plain JavaScript and on the page: the library's own loader needs WebAssembly and a worker
// made of text, which the page's rules do not let run, and they are not loosened for it (ADR 0111).
import { BufferAttribute, BufferGeometry, InterleavedBuffer, InterleavedBufferAttribute, type TypedArray } from 'three';
import { counter } from './model-limits.ts';
import DracoDecoderModule from 'three/examples/jsm/libs/draco/gltf/draco_decoder.js';

const arrays = { Float32Array, Int8Array, Int16Array, Int32Array, Uint8Array, Uint16Array, Uint32Array };
type ArrayName = keyof typeof arrays;
const dracoTypes: Record<ArrayName, string> = {
	Float32Array: 'DT_FLOAT32', Int8Array: 'DT_INT8', Int16Array: 'DT_INT16', Int32Array: 'DT_INT32', Uint8Array: 'DT_UINT8', Uint16Array: 'DT_UINT16', Uint32Array: 'DT_UINT32'
};

let module: Promise<any> | undefined; // it has no types of its own
const draco = () => (module ??= new Promise((ready) => DracoDecoderModule({ onModuleLoaded: (d: unknown) => ready({ d }) })).then((x) => (x as { d: unknown }).d));

function unpack(d: any, data: ArrayBuffer, ids: Record<string, number>, types: Record<string, ArrayName>, room: (bytes: number) => void): BufferGeometry {
	const decoder = new d.Decoder(), bytes = new Int8Array(data), mesh = new d.Mesh();
	const read = <T extends TypedArray>(Kind: new (b: ArrayBuffer, at: number, n: number) => T, count: number, fill: (size: number, at: number) => void): T => {
		const size = count * (Kind as unknown as { BYTES_PER_ELEMENT: number }).BYTES_PER_ELEMENT;
		room(size);
		const at = d._malloc(size);
		try {
			fill(size, at);
			return new Kind(d.HEAPF32.buffer, at, count).slice() as T;
		} finally {
			d._free(at);
		}
	};
	try {
		if (decoder.GetEncodedGeometryType(bytes) !== d.TRIANGULAR_MESH) throw new Error('not a mesh');
		const status = decoder.DecodeArrayToMesh(bytes, bytes.byteLength, mesh);
		if (!status.ok() || !mesh.ptr) throw new Error(status.error_msg());
		const out = new BufferGeometry(), points = mesh.num_points();
		out.setIndex(new BufferAttribute(read(Uint32Array, mesh.num_faces() * 3, (size, at) => decoder.GetTrianglesUInt32Array(mesh, size, at)), 1));
		for (const [name, id] of Object.entries(ids)) {
			const Kind = arrays[types[name]], from = decoder.GetAttributeByUniqueId(mesh, id), n: number = from.num_components();
			const flat = read(Kind as never, points * n, (size, at) => decoder.GetAttributeDataArrayForAllPoints(mesh, from, d[dracoTypes[types[name]]], size, at)) as TypedArray;
			const step = Math.ceil((n * Kind.BYTES_PER_ELEMENT) / 4) * (4 / Kind.BYTES_PER_ELEMENT);
			if (step === n) {
				out.setAttribute(name, new BufferAttribute(flat, n));
				continue;
			}
			// The graphics card reads each point from a place that four divides.
			const spaced = new Kind(points * step);
			for (let i = 0; i < points; i++) for (let j = 0; j < n; j++) spaced[i * step + j] = flat[i * n + j];
			out.setAttribute(name, new InterleavedBufferAttribute(new InterleavedBuffer(spaced, step), n, 0));
		}
		return out;
	} finally {
		d.destroy(mesh);
		d.destroy(decoder);
	}
}

/** What GLTFLoader asks of its Draco loader. */
export function dracoLoader(most: number) {
	const room = counter(most); // of all its shapes: each may be asked for in many ways, and is unpacked for each
	return {
		preload() {},
		decodeDracoFile(data: ArrayBuffer, done: (g: BufferGeometry) => void, ids: Record<string, number>, types: Record<string, ArrayName>, _space: string, failed: (e: unknown) => void) {
			draco()
				.then((d) => done(unpack(d, data, ids, types, room)))
				.catch((e) => {
					module = undefined; // it does not work any more once it ran out of memory
					failed(e);
				});
		}
	};
}
