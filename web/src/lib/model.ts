// Draws 3D models: loaded only when one is opened (ADR 0111). Everything is done in the visitor's browser.
import {
	ACESFilmicToneMapping, AnimationMixer, Box3, BufferGeometry, Color, DirectionalLight, DoubleSide, Group, InstancedMesh,
	LoadingManager, Material, Mesh, MeshPhongMaterial, MeshStandardMaterial, PerspectiveCamera, PMREMGenerator, Scene, Sphere, SRGBColorSpace, Texture, Timer, Vector3, WebGLRenderer,
	type AnimationAction, type AnimationClip, type Loader, type Object3D
} from 'three';
import { OrbitControls } from 'three/examples/jsm/controls/OrbitControls.js';
import { RoomEnvironment } from 'three/examples/jsm/environments/RoomEnvironment.js';
import { GLTFLoader, type GLTF } from 'three/examples/jsm/loaders/GLTFLoader.js';
import { MTLLoader } from 'three/examples/jsm/loaders/MTLLoader.js';
import { OBJLoader } from 'three/examples/jsm/loaders/OBJLoader.js';
import { STLLoader } from 'three/examples/jsm/loaders/STLLoader.js';
import type { FindBeside, ModelKind } from './model-files.ts';
import { counter, pictureOf, tooMuch, type Limits } from './model-limits.ts';
import { coloursOf, facesOf, joined, PARTS } from './model-obj.ts';
import { stlIsText, textStl } from './model-stl.ts';
import { wholeGltf } from './model-gltf.ts';

export type Model = { object: Object3D; animations: AnimationClip[]; triangles: number; missing: string[] };

const NOTHING = 'data:image/gif;base64,R0lGODlhAQABAAAAACwAAAAAAQABAAA=';

export async function readModel(kind: ModelKind, data: ArrayBuffer, find: FindBeside | undefined, limits: Limits): Promise<Model> {
	if (data.byteLength > limits.bytes) throw tooMuch();
	const read = kind === 'stl' ? stl(data) : kind === 'obj' ? await obj(data, find, limits) : await gltf(data, find, limits);
	let triangles = 0, drawn = false;
	const lights: Object3D[] = [];
	read.object.traverse((o) => {
		if ((o as { isLight?: boolean }).isLight) lights.push(o);
		const g = (o as Mesh).geometry as BufferGeometry | undefined;
		if (!g?.attributes?.position?.count) return;
		drawn = true;
		if ((o as Mesh).isMesh) triangles += Math.floor((g.index?.count ?? g.attributes.position.count) / 3) * ((o as InstancedMesh).isInstancedMesh ? (o as InstancedMesh).count : 1);
	});
	if (!drawn) throw new Error('nothing in it to draw');
	if (triangles > limits.triangles) {
		letGo(read.object);
		throw tooMuch(); // one shape in a million places: small to read, and the graphics card never gets done
	}
	for (const l of lights) l.removeFromParent(); // all models in the same light: a file's own is made for the program it comes from
	return { ...read, triangles };
}

const plain = () => new MeshStandardMaterial({ color: 0xb9c0ca, roughness: 0.6, side: DoubleSide });

function stl(data: ArrayBuffer): Omit<Model, 'triangles'> {
	const shape = stlIsText(data) ? textStl(new TextDecoder().decode(data)) : new STLLoader().parse(data);
	if (!shape.attributes.normal) shape.computeVertexNormals();
	const material = plain();
	if ((shape as { hasColors?: boolean }).hasColors) {
		material.vertexColors = true;
		material.color.set(0xffffff);
		const { alpha } = shape as { alpha?: number };
		if (alpha !== undefined && alpha < 1) Object.assign(material, { transparent: true, opacity: alpha });
	}
	const mesh = new Mesh(shape, material), object = new Group();
	mesh.rotation.x = -Math.PI / 2; // these are drawn with the height as the third number
	object.add(mesh);
	return { object, animations: [], missing: [] };
}

async function obj(data: ArrayBuffer, find: FindBeside | undefined, limits: Limits): Promise<Omit<Model, 'triangles'>> {
	const raw = new TextDecoder().decode(data);
	if (raw.includes('\0')) throw new Error('another kind of .obj'); // what compilers make has the same ending
	const text = joined(raw), parts = counter(limits.parts);
	for (const _ of text.matchAll(PARTS)) parts(1);
	const loader = new OBJLoader(), { mtl, pictures, missing } = await coloursOf(text, find, limits, data.byteLength);
	const ready = new Map<string, Texture>();
	for (const [place, { name, file }] of pictures) await textureOf(file, limits.side, true).then((x) => ready.set(place, x), () => missing.push(name));
	if (mtl) {
		const manager = new LoadingManager().setURLModifier(() => NOTHING);
		manager.addHandler(/^/, { load: (place: string) => ready.get(place)?.clone() ?? new Texture() } as unknown as Loader); // all there is, is here already
		const shown = mtl.split('\n').filter((l) => !/ picture-\d+$/.test(l) || ready.has(l.split(' ').pop()!)).join('\n');
		const materials = new MTLLoader(manager).parse(shown, '');
		materials.preload();
		loader.setMaterials(materials);
	}
	const object = loader.parse(facesOf(text, limits.notches));
	object.traverse((o) => {
		const mesh = o as Mesh;
		if (mesh.isMesh) mesh.material = Array.isArray(mesh.material) ? mesh.material.map(asGltf) : asGltf(mesh.material);
	});
	return { object, animations: [], missing };
}

/** A picture as the graphics card takes it: unpacked beside the page, not in its way, and no larger than it will be seen. */
async function textureOf(file: ArrayBuffer, side: number, upsideDown = false): Promise<Texture> {
	const is = pictureOf(new Uint8Array(file));
	if (!is) throw new Error('no picture');
	const less = Math.max(is.width, is.height) <= side ? {} : { resizeQuality: 'medium' as const, ...(is.width > is.height ? { resizeWidth: side } : { resizeHeight: side }) };
	const out = new Texture(await createImageBitmap(new Blob([file], { type: is.type }), { premultiplyAlpha: 'none', colorSpaceConversion: 'none', imageOrientation: upsideDown ? 'flipY' : 'from-image', ...less }));
	out.flipY = false; // done above: it cannot be done later with this kind
	out.needsUpdate = true;
	return out;
}

/** The older kind of material in the light of the others. */
function asGltf(m: Material): Material {
	if (!(m instanceof MeshPhongMaterial)) return m;
	const { name, color, map, normalMap, bumpMap, bumpScale, alphaMap, opacity, transparent, vertexColors, flatShading, emissive, emissiveMap } = m;
	const out = new MeshStandardMaterial({ name, map, normalMap, bumpMap, bumpScale, alphaMap, opacity, transparent, vertexColors, flatShading, emissiveMap, side: DoubleSide });
	out.color.copy(color);
	out.emissive.copy(emissive);
	out.roughness = Math.min(1, Math.max(0.2, 1 - Math.sqrt(m.shininess / 1000)));
	return out;
}

async function gltf(data: ArrayBuffer, find: FindBeside | undefined, limits: Limits): Promise<Omit<Model, 'triangles'>> {
	const { glb, missing, pictures } = await wholeGltf(data, find, limits);
	// It leads nowhere any more; should anything be left that does, it is not followed.
	const loader = new GLTFLoader(new LoadingManager().setURLModifier(() => NOTHING));
	loader.register((parser) => {
		// The library's own way fetches them, which the page's rules do not allow, or unpacks them on the page.
		const inner = parser as unknown as { json: { images: { bufferView: number }[] }; loadImageSource: (i: number) => Promise<Texture>; getDependency: (what: string, i: number) => Promise<ArrayBuffer> };
		const had = new Map<number, Promise<Texture>>();
		inner.loadImageSource = async (i) => {
			if (!had.has(i)) had.set(i, inner.getDependency('bufferView', inner.json.images[i].bufferView).then((file) => textureOf(file, limits.side)));
			return (await had.get(i)!.catch((e) => {
				if (!missing.includes(pictures[i])) missing.push(pictures[i]); // it begins as a picture does, and is none
				throw e;
			})).clone();
		};
		return { name: 'pictures' };
	});
	const names = new TextDecoder().decode(new Uint8Array(glb, 20, new DataView(glb).getUint32(12, true)));
	if (/_meshopt_compression"/.test(names)) loader.setMeshoptDecoder((await import('./model-meshopt.ts')).decoder);
	if (names.includes('KHR_draco_mesh_compression')) loader.setDRACOLoader((await import('./model-draco.ts')).dracoLoader(limits.unpacked) as never);
	const got = await new Promise<GLTF>((ok, no) => loader.parse(glb, '', ok, no));
	const object = got.scene ?? got.scenes[0];
	if (!object) throw new Error('no scene in it');
	return { object, animations: got.animations.filter((a) => a.tracks.length), missing };
}

function letGo(object: Object3D) {
	object.traverse((o) => {
		const { geometry, material } = o as Mesh;
		geometry?.dispose();
		for (const m of material ? [material].flat() : []) {
			for (const v of Object.values(m)) {
				if (!(v instanceof Texture)) continue;
				v.dispose();
				(v.image as ImageBitmap | null)?.close?.();
			}
			m.dispose();
		}
	});
}

/** The light, and a camera beside whoever looks. */
function studio(canvas: HTMLCanvasElement, clear?: string) {
	const renderer = new WebGLRenderer({ canvas, antialias: true, alpha: !clear, preserveDrawingBuffer: !!clear });
	renderer.toneMapping = ACESFilmicToneMapping;
	renderer.outputColorSpace = SRGBColorSpace;
	const scene = new Scene(), camera = new PerspectiveCamera(35, 1, 0.1, 100), room = new RoomEnvironment(), light = new PMREMGenerator(renderer);
	if (clear) scene.background = new Color(clear);
	const lit = light.fromScene(room, 0.04);
	scene.environment = lit.texture;
	const sun = new DirectionalLight(0xffffff, 1.4); // from beside whoever looks, so that edges can be told
	sun.position.set(-1, 1.5, 1);
	camera.add(sun, sun.target);
	sun.target.position.set(0, 0, -1);
	scene.add(camera);
	const end = () => {
		lit.dispose();
		light.dispose();
		room.dispose();
		renderer.dispose();
		renderer.forceContextLoss();
	};
	return { canvas, renderer, scene, camera, end };
}

/** Puts a model in, and the camera where it sees all of it. */
function place({ scene, camera }: ReturnType<typeof studio>, model: Model) {
	scene.add(model.object);
	model.object.updateMatrixWorld(true);
	const ball = new Box3().setFromObject(model.object, true).getBoundingSphere(new Sphere());
	if (!(ball.radius > 0) || !Number.isFinite(ball.radius)) Object.assign(ball, { radius: 1, center: Number.isFinite(ball.center.x) ? ball.center : new Vector3() });
	const away = () => (ball.radius / Math.sin((camera.fov * Math.PI) / 360) / Math.min(1, camera.aspect)) * 1.15;
	const look = (further = 1) => {
		camera.position.set(0.65, 0.45, 1).setLength(away() * further).add(ball.center);
		camera.near = ball.radius / 200;
		camera.far = away() * 20;
		camera.updateProjectionMatrix();
		camera.lookAt(ball.center);
	};
	return { ball, away, look };
}

export type Show = { zoom: (by: number) => void; turn: (x: number, y: number) => void; reset: () => void; play: (clip: number | null) => void; end: () => void };

/** Shows it on a canvas that fills its box, to be turned with the mouse or a finger. Drawn again only when something moves. */
export function show(canvas: HTMLCanvasElement, model: Model, onlost: () => void): Show {
	const around = studio(canvas), { renderer, scene, camera } = around, { ball, away, look } = place(around, model);
	const controls = new OrbitControls(camera, canvas);
	const mixer = new AnimationMixer(model.object), timer = new Timer();
	let frame = 0, playing: AnimationAction | null = null;
	const draw = (now: number) => {
		frame = 0;
		timer.update(now);
		if (playing) mixer.update(Math.min(timer.getDelta(), 0.1));
		controls.update();
		renderer.render(scene, camera);
		if (playing) soon();
	};
	const soon = () => (frame ||= requestAnimationFrame(draw));
	controls.enableDamping = !matchMedia('(prefers-reduced-motion: reduce)').matches;
	controls.addEventListener('change', soon);
	const reset = () => {
		look();
		controls.target.copy(ball.center);
		controls.minDistance = ball.radius / 20;
		controls.maxDistance = away() * 8;
		soon();
	};
	const size = () => {
		const { clientWidth: w, clientHeight: h } = canvas.parentElement!;
		if (!w || !h) return;
		const first = camera.aspect === 1;
		renderer.setPixelRatio(Math.min(devicePixelRatio, 2));
		renderer.setSize(w, h, false);
		camera.aspect = w / h;
		camera.updateProjectionMatrix();
		if (first) reset();
		renderer.render(scene, camera); // at once: a canvas is empty after its size has changed
	};
	const room = new ResizeObserver(size);
	reset();
	size();
	room.observe(canvas.parentElement!);
	const lost = (e: Event) => (e.preventDefault(), onlost());
	canvas.addEventListener('webglcontextlost', lost);
	return {
		zoom(by) {
			const from = camera.position.clone().sub(controls.target);
			camera.position.copy(controls.target).add(from.setLength(Math.min(controls.maxDistance, Math.max(controls.minDistance, from.length() * by))));
			soon();
		},
		turn(x, y) {
			const from = camera.position.clone().sub(controls.target), up = new Vector3(0, 1, 0);
			from.applyAxisAngle(up, x);
			const side = new Vector3().crossVectors(up, from).normalize(), leaning = from.angleTo(up);
			from.applyAxisAngle(side, Math.min(Math.PI - 0.05, Math.max(0.05, leaning + y)) - leaning);
			camera.position.copy(controls.target).add(from);
			soon();
		},
		reset,
		play(clip) {
			mixer.stopAllAction();
			playing = clip === null || !model.animations[clip] ? null : mixer.clipAction(model.animations[clip]).reset().play();
			soon();
		},
		end() {
			cancelAnimationFrame(frame);
			frame = -1; // none after this
			room.disconnect();
			canvas.removeEventListener('webglcontextlost', lost);
			controls.dispose();
			mixer.stopAllAction();
			letGo(model.object);
			around.end();
		}
	};
}

// A list may have many of them, and to set up the light takes longer than to draw most models: it stays for the next one.
let kept: ReturnType<typeof studio> | null = null, idle: ReturnType<typeof setTimeout> | undefined;

/** A small picture of it, for the lists. */
export function modelPicture(model: Model, edge: number): HTMLCanvasElement {
	clearTimeout(idle);
	if (kept?.renderer.getContext().isContextLost()) kept = null;
	const { canvas, renderer, scene, camera } = (kept ??= studio(document.createElement('canvas'), '#2a2d33'));
	const out = document.createElement('canvas');
	try {
		renderer.setPixelRatio(1);
		renderer.setSize(edge, edge, false);
		place(kept, model).look(1.2); // a tile shows less of the height than there is
		renderer.render(scene, camera);
		out.width = out.height = edge;
		out.getContext('2d')!.drawImage(canvas, 0, 0);
	} finally {
		scene.remove(model.object);
		letGo(model.object);
		renderer.renderLists.dispose();
		idle = setTimeout(() => {
			kept?.end();
			kept = null;
		}, 3000);
	}
	return out;
}
