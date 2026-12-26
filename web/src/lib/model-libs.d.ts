declare module '*/meshopt_decoder_reference.js' {
	import type { MeshoptDecoder as Decoder } from 'meshoptimizer';
	export const MeshoptDecoder: typeof Decoder;
}
declare module 'three/examples/jsm/libs/draco/gltf/draco_decoder.js' {
	const make: (config: { onModuleLoaded: (d: unknown) => void }) => unknown;
	export default make;
}
