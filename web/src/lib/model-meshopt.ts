// Unpacks models packed with meshopt. The library's plain JavaScript: its faster one is WebAssembly, which the page's rules do not
// let run, and they are not loosened for it (ADR 0111). The package does not name this file, so it is taken by its place.
import { MeshoptDecoder } from '../../node_modules/meshoptimizer/meshopt_decoder_reference.js';

export const decoder = MeshoptDecoder;
