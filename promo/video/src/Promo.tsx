// KeptBox's promo video, third cut (2026-12-06, the owner: the second looked like a photo backup app, "at
// home" sold it short, it should say safe; the music was plain; the vault, rewind and the family were never
// shown). Real screens of a real server (the library promo/dataset makes), cut to the music's beat: every
// scene starts on a beat, KeptBox comes in where the music rises, and the words on screen come with the
// voice saying them. One plan, two shapes (16:9 and 9:16).
import React from 'react';
import { AbsoluteFill, Audio, Easing, Img, Sequence, interpolate, spring, staticFile, useCurrentFrame, useVideoConfig } from 'remotion';

export const FPS = 30;
const ACCENT = '#0a6cff'; // the vivid blue, KeptBox's accent
const ACCENT_LIGHT = '#5aa2ff';
const GROUND = '#0b0d12';
const WHITE = '#f5f7fa';
const SOFT = '#aeb6c6';

const font = `@font-face { font-family: 'Inter Variable'; src: url('${staticFile('inter.woff2')}') format('woff2'); font-weight: 100 900; }`;

// The lines, as voice.txt has them; each reading cut into them by split.py. secs: how long each is; cues: when
// each phrase of a line starts, in seconds from the line's own start (from the pauses ffmpeg finds).
type Name = 'hook' | 'things' | 'who' | 'you' | 'own' | 'phone' | 'photos' | 'rewind' | 'vault' | 'family' | 'fast' | 'trust' | 'end';
type Reading = { dir: string; secs: Record<Name, number>; cues: Partial<Record<Name, number[]>> };
// ElevenLabs v3 through Voyslity, voice VcxG3gS9LOeusVhjV6fs, read in one go: the owner's choice of two.
const VOICE: Reading = {
	dir: 'voice3/voys',
	secs: { hook: 2.45, things: 5.24, who: 2.08, you: 2.81, own: 4.87, phone: 4.5, photos: 4.91, rewind: 3.7, vault: 6.24, family: 5.26, fast: 5.52, trust: 4.05, end: 3.98 },
	cues: { things: [0, 1.16, 2.38, 3.68], you: [0, 1.03], own: [0, 1.46, 2.25, 3.36], phone: [0, 1.54], photos: [0, 1.77, 2.76], rewind: [0, 1.72], vault: [0, 1.97, 3.77], family: [0, 2.4], fast: [0, 1.37, 2.97], trust: [0, 1.24, 2.4], end: [0, 1.29] }
};

// The song is our own (music.go), written to these scenes: YouTube keeps a Short over a minute off the site when
// anyone claims its music, and the free song of the cuts before was claimed. Its drums come in at `rise`, make
// room for the vault and the family, and are back 72 beats on, where "Written in Go" starts; `last` is its last
// hit, which then rings out.
// Two versions of it: as it is, and with the voice's own range (300 Hz to 5 kHz) turned down, for under the voice.
const SONG = { full: 'music/full.wav', bed: 'music/bed.wav', bpm: 111, rise: 12.432, last: 65.946 };

// Two scenes have no voice: there the music is let go (the owner: "just as I am about to take off, the man talks").
type Kind = Name | 'burst' | 'rush';
const BREAKS: Partial<Record<Kind, number>> = { burst: 8, rush: 8 }; // beats: two bars each
// Beats a scene has besides its line (some show more than they say).
const EXTRA: Partial<Record<Kind, number>> = { hook: 1, photos: 2, family: 1, end: 3 }; // family's: the drums come back on "Written in Go"
const ORDER: Kind[] = ['hook', 'things', 'who', 'you', 'burst', 'own', 'phone', 'photos', 'rewind', 'vault', 'family', 'fast', 'trust', 'rush', 'end'];
const LEAD = 4; // frames from the cut to the voice
// The readings are played 6% quicker than read (ffmpeg atempo, public/voice3): secs and cues are as read.
const TEMPO = 1.06;

export type Plan = { scenes: { kind: Kind; from: number; frames: number }[]; total: number; beat: number; musicFrom: number };

// Every scene starts on a beat: as many beats as its line needs, and its extra ones. The song starts where
// one of its beats meets the video's first frame, chosen so that its drums come in with "With KeptBox".
export function plan(): Plan {
	const beat = (60 / SONG.bpm) * FPS;
	const scenes: Plan['scenes'] = [];
	let k = 0;
	let reveal = 0;
	for (const kind of ORDER) {
		const beats = BREAKS[kind] ?? Math.ceil((LEAD + (VOICE.secs[kind as Name] / TEMPO) * FPS + 3) / beat) + (EXTRA[kind] ?? 0);
		const from = Math.round(k * beat);
		if (kind === 'you') reveal = k + Math.round((((VOICE.cues.you?.[1] ?? 0) / TEMPO) * FPS + LEAD) / beat);
		k += beats;
		scenes.push({ kind, from, frames: Math.round(k * beat) - from });
	}
	const musicFrom = SONG.rise - (reveal * beat) / FPS;
	return { scenes, total: Math.round(k * beat), beat, musicFrom };
}

const quick = { damping: 200, stiffness: 320 };
const punchy = { damping: 14, stiffness: 220, mass: 0.7 };
const clamp = { extrapolateLeft: 'clamp', extrapolateRight: 'clamp' } as const;

// How hard the last beat still rings at frame f: 1 on the beat, gone in a few frames.
const ring = (f: number, beat: number) => Math.exp(-((((f % beat) + beat) % beat) / 4.5));

const Ctx = React.createContext<{ vertical: boolean; beat: number; at: number; cues: number[] }>({ vertical: false, beat: 16, at: 0, cues: [0] });
const useScene = () => React.useContext(Ctx);
const cueFrame = (cues: number[], i: number) => LEAD + Math.round(((cues[i] ?? cues[cues.length - 1] ?? 0) / TEMPO) * FPS);

function Ground({ children, light = false }: { children?: React.ReactNode; light?: boolean }) {
	const f = useCurrentFrame();
	const { at } = useScene();
	const t = (f + at) / FPS;
	const x = 60 + Math.sin(t * 0.35) * 18, y = 25 + Math.cos(t * 0.27) * 14;
	return (
		<AbsoluteFill style={{ background: light ? '#eef1f6' : `radial-gradient(1400px 900px at ${x}% ${y}%, rgba(10,108,255,.22), transparent 62%), radial-gradient(900px 700px at ${100 - x}% ${100 - y}%, rgba(90,162,255,.10), transparent 60%), ${GROUND}` }}>
			{children}
		</AbsoluteFill>
	);
}

// A scene comes in fast on its beat, a little from the side, and goes in its last frames; a hard one just cuts.
function Enter({ frames, hard, children }: { frames: number; hard: boolean; children: React.ReactNode }) {
	const f = useCurrentFrame();
	const { fps } = useVideoConfig();
	if (hard) return <AbsoluteFill>{children}</AbsoluteFill>;
	const p = spring({ frame: f, fps, config: { damping: 200, stiffness: 400 } });
	const out = interpolate(f, [frames - 5, frames], [1, 0], clamp);
	return <AbsoluteFill style={{ opacity: Math.min(p, out), transform: `translateX(${(1 - p) * 120}px) scale(${0.97 + 0.03 * p})`, filter: p < 0.98 ? `blur(${(1 - p) * 14}px)` : undefined }}>{children}</AbsoluteFill>;
}

// Words that land: big, a touch too large and blurred first, then sharp. From frame `from` of the scene.
function Words({ children, from = 0, size, color = WHITE, weight = 800, style }: { children: React.ReactNode; from?: number; size: number; color?: string; weight?: number; style?: React.CSSProperties }) {
	const f = useCurrentFrame();
	const { fps } = useVideoConfig();
	const { beat, at } = useScene();
	const p = spring({ frame: f - from, fps, config: punchy });
	const pulse = f >= from ? 1 + 0.012 * ring(f + at, beat) : 1;
	return (
		<div style={{ opacity: Math.min(1, p * 1.4), transform: `scale(${(1.18 - 0.18 * p) * pulse})`, filter: p < 0.97 ? `blur(${(1 - p) * 10}px)` : undefined, fontSize: size, fontWeight: weight, letterSpacing: -size * 0.03, lineHeight: 1.04, color, textAlign: 'center', ...style }}>
			{children}
		</div>
	);
}

// The phrase being said, under a screen: each phrase from its cue until the next.
function Said({ phrases, sub }: { phrases: string[]; sub?: string }) {
	const f = useCurrentFrame();
	const { fps } = useVideoConfig();
	const { vertical, cues } = useScene();
	let i = 0;
	for (let j = 0; j < phrases.length; j++) if (f >= cueFrame(cues, j)) i = j;
	const start = cueFrame(cues, i);
	const p = spring({ frame: f - start, fps, config: quick });
	return (
		<div style={{ display: 'flex', flexDirection: 'column', alignItems: vertical ? 'center' : 'flex-start', gap: 10, maxWidth: vertical ? 960 : 640 }}>
			<div key={i} style={{ opacity: p, transform: `translateY(${(1 - p) * 26}px)`, fontSize: vertical ? 68 : 64, fontWeight: 780, letterSpacing: -1.6, lineHeight: 1.06, color: WHITE, textAlign: vertical ? 'center' : 'left' }}>
				{phrases[i]}
			</div>
			{sub && <div style={{ fontSize: vertical ? 34 : 28, color: SOFT, fontWeight: 500, textAlign: vertical ? 'center' : 'left' }}>{sub}</div>}
		</div>
	);
}

type Spot = { x: number; y: number; w: number; h: number; from: number; to?: number; round?: boolean };
type Move = { scale: number; x: number; y: number };

// A browser window with a screen of the app, moving from one view to another; spots light up parts of it.
function Browser({ shot, aspect = 0.62, from, to, frames, width, url, spots = [], t0 = 0 }: { shot: string; aspect?: number; from: Move; to: Move; frames: number; width: number; url: string; spots?: Spot[]; t0?: number }) {
	const f = useCurrentFrame();
	const { fps } = useVideoConfig();
	const t = interpolate(f, [t0, t0 + frames], [0, 1], { ...clamp, easing: Easing.inOut(Easing.cubic) });
	const scale = from.scale + (to.scale - from.scale) * t;
	const x = from.x + (to.x - from.x) * t, y = from.y + (to.y - from.y) * t;
	const H = Math.round(width * 0.62);
	const sW = width * scale, sH = sW * aspect;
	const left = -(sW - width) * x, top = -(sH - H) * y;
	return (
		<div style={{ width, borderRadius: 18, overflow: 'hidden', background: '#fff', boxShadow: '0 50px 120px rgba(0,0,0,.55), 0 0 0 1px rgba(255,255,255,.08)' }}>
			<div style={{ height: 50, display: 'flex', alignItems: 'center', gap: 10, padding: '0 20px', background: '#eef0f4', borderBottom: '1px solid #dde1e8' }}>
				{['#ec6a5e', '#f4bf4f', '#61c554'].map((c) => (
					<div key={c} style={{ width: 13, height: 13, borderRadius: 7, background: c }} />
				))}
				<div style={{ marginLeft: 22, flex: 1, height: 30, borderRadius: 8, background: '#fff', color: '#5b6270', fontSize: 18, display: 'flex', alignItems: 'center', padding: '0 14px' }}>🔒 {url}</div>
			</div>
			<div style={{ height: H, overflow: 'hidden', position: 'relative' }}>
				<div style={{ position: 'absolute', left, top, width: sW, height: sH }}>
					<Img src={staticFile('shots/' + shot)} style={{ width: '100%', height: '100%' }} />
					{spots.map((s, i) => {
						const p = spring({ frame: f - s.from, fps, config: quick });
						const gone = s.to === undefined ? 1 : interpolate(f, [s.to, s.to + 6], [1, 0], clamp);
						return (
							<div key={i} style={{ position: 'absolute', left: `${s.x * 100}%`, top: `${s.y * 100}%`, width: `${s.w * 100}%`, height: `${s.h * 100}%`, borderRadius: s.round ? 999 : 12, opacity: Math.min(p, gone), border: `4px solid ${ACCENT}`, boxShadow: `0 0 0 ${8 * p}px rgba(10,108,255,.18), 0 0 40px rgba(10,108,255,.45)`, transform: `scale(${1.08 - 0.08 * p})` }} />
						);
					})}
				</div>
			</div>
		</div>
	);
}

function PhoneFrame({ src, height }: { src: string; height: number }) {
	const width = Math.round(height * 0.462);
	return (
		<div style={{ width, height, borderRadius: height * 0.065, background: '#05060a', padding: height * 0.016, boxShadow: '0 50px 120px rgba(0,0,0,.6), 0 0 0 2px rgba(255,255,255,.08)' }}>
			<Img src={staticFile('shots/' + src)} style={{ width: '100%', height: '100%', objectFit: 'cover', borderRadius: height * 0.05 }} />
		</div>
	);
}

// A screen scene: what is said on one side (above, upright), the screen on the other.
function ScreenLayout({ said, children }: { said: React.ReactNode; children: React.ReactNode }) {
	const { vertical } = useScene();
	return vertical ? (
		<AbsoluteFill style={{ flexDirection: 'column', alignItems: 'center', justifyContent: 'center', gap: 70, padding: '0 40px' }}>
			<div style={{ minHeight: 260, display: 'flex', alignItems: 'flex-end' }}>{said}</div>
			{children}
		</AbsoluteFill>
	) : (
		<AbsoluteFill style={{ flexDirection: 'row', alignItems: 'center', justifyContent: 'space-between', padding: '0 90px 0 110px', gap: 60 }}>
			<div style={{ width: 560 }}>{said}</div>
			{children}
		</AbsoluteFill>
	);
}

// The things a life is made of, as files.
const FILES: [string, string, string][] = [
	['PDF', '#e5675e', 'Lease agreement.pdf'], ['JPG', '#5cbf7c', 'Wedding day 0412.jpg'], ['MP4', '#b98ad9', 'Ela, first steps.mp4'],
	['XLSX', '#57c285', 'Budget 2026.xlsx'], ['KDBX', '#c9a66b', 'Passwords.kdbx'], ['DOCX', '#7aa2ec', 'Thesis final v7.docx'],
	['MP3', '#e09a4f', 'Our song.mp3'], ['ZIP', '#c9a66b', 'Old phone backup.zip'], ['PDF', '#e5675e', 'Passport scan.pdf'],
	['JPG', '#5cbf7c', 'Grandma, 1972.jpg'], ['HEIC', '#5cbf7c', 'Sunset in Lisbon.heic'], ['PDF', '#e5675e', 'House deed.pdf'],
	['MOV', '#b98ad9', 'Birthday candles.mov'], ['TXT', '#a3b0c0', 'Recipes from mum.txt'], ['JPG', '#5cbf7c', 'Graduation.jpg'],
	['PDF', '#e5675e', 'Tax return 2025.pdf'], ['WAV', '#e09a4f', 'Voice note, dad.wav'], ['JPG', '#5cbf7c', 'First car.jpg']
];

function Chip({ i, style }: { i: number; style?: React.CSSProperties }) {
	const [ext, color, name] = FILES[i % FILES.length];
	return (
		<div style={{ display: 'flex', alignItems: 'center', gap: 16, padding: '14px 22px 14px 14px', borderRadius: 18, background: 'rgba(255,255,255,.06)', border: '1px solid rgba(255,255,255,.10)', backdropFilter: 'blur(6px)', whiteSpace: 'nowrap', ...style }}>
			<div style={{ width: 54, height: 54, borderRadius: 12, background: color, display: 'grid', placeItems: 'center', fontSize: 15, fontWeight: 800, color: '#0b0d12', letterSpacing: 0.5 }}>{ext}</div>
			<div style={{ fontSize: 28, fontWeight: 560, color: WHITE }}>{name}</div>
		</div>
	);
}

// Files rising in three lanes, each coming on a half beat; `gather` pulls them all into the middle.
function FileRain({ gather = 0, dim = 1 }: { gather?: number; dim?: number }) {
	const f = useCurrentFrame();
	const { fps, width, height } = useVideoConfig();
	const { beat, vertical } = useScene();
	const lanes = vertical ? [0.06, 0.38, 0.7] : [0.03, 0.36, 0.69];
	return (
		<AbsoluteFill style={{ opacity: dim }}>
			{FILES.map((_, i) => {
				const lane = i % 3;
				const start = Math.floor(i / 3) * beat * 0.5 + lane * beat * 0.17;
				const p = spring({ frame: f - start, fps, config: quick });
				const speed = [1.6, 2.3, 1.9][lane];
				const x = lanes[lane] * width + ((i * 53) % 90);
				const y = height * 0.92 - (f - start) * speed - Math.floor(i / 3) * 120 + (vertical ? 0 : 0);
				const cx = width / 2 - 200, cy = height / 2 - 40;
				const gx = x + (cx - x) * gather, gy = y + (cy - y) * gather;
				return <Chip key={i} i={i} style={{ position: 'absolute', left: gx, top: gy, opacity: p * (1 - gather * 0.8), transform: `scale(${(0.85 + 0.15 * p) * (1 - gather * 0.6)})` }} />;
			})}
		</AbsoluteFill>
	);
}

function HookScene({ frames }: { frames: number }) {
	const { vertical } = useScene();
	const f = useCurrentFrame();
	const dim = interpolate(f, [0, LEAD + 6], [1, 0.45], clamp);
	return (
		<Ground>
			<FileRain dim={dim} />
			<AbsoluteFill style={{ justifyContent: 'center', alignItems: 'center', padding: 60 }}>
				<Words from={LEAD} size={vertical ? 110 : 130} style={{ textShadow: '0 10px 60px rgba(0,0,0,.8)' }}>
					Your whole life
					<br />
					is in <span style={{ color: ACCENT_LIGHT }}>files.</span>
				</Words>
			</AbsoluteFill>
			<AbsoluteFill style={{ background: GROUND, opacity: interpolate(f, [frames - 4, frames], [0, 1], clamp) }} />
		</Ground>
	);
}

function Lock({ size, closed }: { size: number; closed: number }) {
	// The shackle drops as `closed` goes from 0 to 1.
	return (
		<svg width={size} height={size * 1.2} viewBox="0 0 100 120">
			<path d={`M28 ${58 - (1 - closed) * 18} V36 a22 22 0 0 1 44 0 V${58 - (1 - closed) * 18}`} fill="none" stroke={WHITE} strokeWidth="9" strokeLinecap="round" />
			<rect x="14" y="54" width="72" height="58" rx="12" fill={ACCENT} />
			<circle cx="50" cy="78" r="8" fill={GROUND} />
			<rect x="46" y="80" width="8" height="18" rx="4" fill={GROUND} />
		</svg>
	);
}

const MEM = 18; // public/mem: people, trips, evenings

// Printed photos all over the screen, edge to edge, their columns sliding past each other; `gather` (0 to 1) pulls
// them all into the middle.
function Prints({ drift, gather = 0 }: { drift: number; gather?: number }) {
	const { vertical } = useScene();
	const { width, height } = useVideoConfig();
	const cols = vertical ? 3 : 5, rows = vertical ? 7 : 5;
	const w = (width * 1.12) / cols, h = w * 0.76;
	return (
		<AbsoluteFill style={{ transform: 'rotate(-4deg) scale(1.12)' }}>
			{Array.from({ length: cols * rows }, (_, k) => {
				const c = k % cols, r = Math.floor(k / cols);
				const x = c * w - width * 0.06, y = r * h - h * 0.75 + (c % 2 ? -1 : 1) * drift * 1.6 + (c % 2 ? h * 0.4 : 0);
				const cx = width / 2 - w / 2, cy = height / 2 - h / 2;
				return (
					<div key={k} style={{ position: 'absolute', left: x + (cx - x) * gather, top: y + (cy - y) * gather, width: w - 18, height: h - 18, padding: 10, background: '#f7f5f0', borderRadius: 6, boxShadow: '0 14px 40px rgba(0,0,0,.45)', transform: `rotate(${((k * 37) % 7) - 3 + gather * (((k * 53) % 90) - 45)}deg) scale(${1 - gather * 0.85})` }}>
						<Img src={staticFile(`mem/${(c * 5 + r * 4 + (c >> 1)) % MEM}.jpg`)} style={{ width: '100%', height: '100%', objectFit: 'cover', borderRadius: 3 }} />
					</div>
				);
			})}
		</AbsoluteFill>
	);
}

// "Photos. Contracts. Memories. Secrets." Each word on its own beat of the voice, with what it means behind.
function ThingsScene() {
	const f = useCurrentFrame();
	const { vertical, cues } = useScene();
	const words = ['Photos.', 'Contracts.', 'Memories.', 'Secrets.'];
	let i = 0;
	for (let j = 0; j < words.length; j++) if (f >= cueFrame(cues, j)) i = j;
	const local = f - cueFrame(cues, i);
	const zoom = 1.08 + local * 0.004;
	const back = [
		<AbsoluteFill key="p" style={{ display: 'grid', gridTemplateColumns: `repeat(${vertical ? 4 : 8}, 1fr)`, gap: 8, padding: 8 }}>
			{Array.from({ length: vertical ? 28 : 40 }, (_, k) => (
				<Img key={k} src={staticFile(`wall/${(k * 7) % 74}.jpg`)} style={{ width: '100%', height: '100%', objectFit: 'cover', borderRadius: 8 }} />
			))}
		</AbsoluteFill>,
		<Img key="c" src={staticFile('shots/pdf.png')} style={{ width: '100%', height: '100%', objectFit: 'cover', objectPosition: '50% 30%' }} />,
		<Prints key="m" drift={local} />,
		<AbsoluteFill key="s" style={{ justifyContent: 'center', alignItems: 'center', background: '#0d1424' }}>
			<div style={{ opacity: 0.5 }}>
				<Lock size={vertical ? 520 : 460} closed={interpolate(local, [0, 10], [0, 1], clamp)} />
			</div>
		</AbsoluteFill>
	];
	return (
		<Ground>
			{/* The contract, a light page, blurred and darker, so the word reads first. */}
			<AbsoluteFill style={{ transform: `scale(${zoom})`, filter: i === 1 ? 'blur(5px)' : undefined }}>{back[i]}</AbsoluteFill>
			<AbsoluteFill style={{ background: `rgba(11,13,18,${[0.6, 0.86, 0.45, 0.6][i]})` }} />
			<AbsoluteFill style={{ justifyContent: 'center', alignItems: 'center' }}>
				<Words key={i} from={cueFrame(cues, i)} size={vertical ? 150 : 190} style={{ textShadow: '0 10px 60px rgba(0,0,0,.7)' }}>
					{words[i]}
				</Words>
			</AbsoluteFill>
		</Ground>
	);
}

function WhoScene({ frames }: { frames: number }) {
	const f = useCurrentFrame();
	const { vertical } = useScene();
	const gather = interpolate(f, [0, frames * 0.8], [0, 1], { ...clamp, easing: Easing.in(Easing.cubic) });
	return (
		<Ground>
			<FileRain gather={gather} dim={0.5} />
			<AbsoluteFill style={{ justifyContent: 'center', alignItems: 'center', padding: 60 }}>
				<Words from={LEAD} size={vertical ? 120 : 150}>
					So who keeps them <span style={{ color: ACCENT_LIGHT }}>safe?</span>
				</Words>
			</AbsoluteFill>
		</Ground>
	);
}

// "You do. With KeptBox." The song lifts on "With KeptBox": a flash, the logo, a ring going out.
function YouScene() {
	const f = useCurrentFrame();
	const { fps } = useVideoConfig();
	const { vertical, cues } = useScene();
	const k = cueFrame(cues, 1);
	const first = interpolate(f, [k - 4, k], [1, 0], clamp);
	const logo = spring({ frame: f - k, fps, config: punchy });
	const flash = interpolate(f, [k, k + 2, k + 6], [0, 0.32, 0], clamp);
	const ringP = interpolate(f, [k, k + 26], [0, 1], { ...clamp, easing: Easing.out(Easing.cubic) });
	return (
		<Ground>
			<AbsoluteFill style={{ justifyContent: 'center', alignItems: 'center', opacity: first }}>
				<Words from={LEAD} size={vertical ? 190 : 230}>
					You do.
				</Words>
			</AbsoluteFill>
			<AbsoluteFill style={{ justifyContent: 'center', alignItems: 'center' }}>
				<div style={{ position: 'absolute', width: 900, height: 900, borderRadius: 450, border: `6px solid ${ACCENT_LIGHT}`, opacity: (1 - ringP) * 0.8, transform: `scale(${0.3 + ringP * 1.4})` }} />
				<div style={{ display: 'flex', flexDirection: vertical ? 'column' : 'row', alignItems: 'center', gap: vertical ? 30 : 44, opacity: logo, transform: `scale(${0.6 + 0.4 * logo})` }}>
					<Img src={staticFile('logo.svg')} style={{ width: vertical ? 230 : 210, height: vertical ? 230 : 210, filter: 'drop-shadow(0 0 60px rgba(10,108,255,.7))' }} />
					<div style={{ fontSize: vertical ? 170 : 190, fontWeight: 820, letterSpacing: -6, color: WHITE }}>KeptBox</div>
				</div>
			</AbsoluteFill>
			<AbsoluteFill style={{ background: '#fff', opacity: flash }} />
		</Ground>
	);
}

// The drums are in and nobody talks: what KeptBox has, a screen and a word on every beat.
function BurstScene() {
	const f = useCurrentFrame();
	const { vertical, beat } = useScene();
	const { fps } = useVideoConfig();
	const items: [string, string, string][] = [
		['Files.', 'files.png', 'kept.home'], ['Photos.', 'photos.png', 'kept.home/photos'], ['Places.', 'map.png', 'kept.home/map'], ['Music.', 'music.png', 'kept.home/music'],
		['Search.', 'search.png', 'kept.home/search'], ['Sharing.', 'share.png', 'kept.home'], ['Vault.', 'vault.png', 'kept.home/vault'], ['All yours.', '', '']
	];
	const i = Math.min(items.length - 1, Math.floor((f + 0.5) / beat));
	const local = f - Math.round(i * beat);
	const [word, shot, url] = items[i];
	const p = spring({ frame: local + 1, fps, config: { damping: 18, stiffness: 320, mass: 0.6 } });
	const side = i % 2 ? 1 : -1;
	const size = vertical ? 190 : 220;
	const look: Move = shot === 'photos.png' ? { scale: vertical ? 2 : 1.5, x: 0.35, y: 0.32 } : { scale: vertical ? 1.5 : 1.05, x: 0.4, y: 0.1 };
	return (
		<Ground>
			{shot ? (
				<AbsoluteFill style={{ justifyContent: 'center', alignItems: 'center' }}>
					<div style={{ transform: `perspective(2200px) rotateY(${side * (10 - 4 * p)}deg) translateX(${side * (1 - p) * 260}px) scale(${0.86 + 0.14 * p + local * 0.003})` }}>
						<Browser shot={shot} url={url} aspect={shot === 'photos.png' ? 3450 / 2400 : undefined} from={look} to={look} frames={1} width={vertical ? 980 : 1380} />
					</div>
				</AbsoluteFill>
			) : (
				<Prints drift={local} />
			)}
			<AbsoluteFill style={{ background: shot ? 'linear-gradient(to top, rgba(11,13,18,.94) 8%, rgba(11,13,18,.35) 60%, rgba(11,13,18,.2))' : 'rgba(11,13,18,.5)' }} />
			<AbsoluteFill style={{ justifyContent: shot && !vertical ? 'flex-end' : 'center', alignItems: 'center', paddingTop: shot && vertical ? 1100 : 0, paddingBottom: shot && !vertical ? 70 : 0 }}>
				<div style={{ fontSize: size, fontWeight: 840, letterSpacing: -size * 0.035, lineHeight: 1, color: shot ? WHITE : ACCENT_LIGHT, transform: `scale(${1.25 - 0.25 * p})`, textShadow: '0 12px 60px rgba(0,0,0,.75)' }}>{word}</div>
			</AbsoluteFill>
			<AbsoluteFill style={{ background: '#fff', opacity: interpolate(local, [0, 4], [0.16, 0], clamp) }} />
		</Ground>
	);
}

// Before the end, the music alone again: a life in pictures, one a beat, then two, then all of them drawn into the
// middle, where the last hit puts KeptBox.
function RushScene({ frames }: { frames: number }) {
	const f = useCurrentFrame();
	const { beat } = useScene();
	const b = (f + 0.5) / beat;
	const i = b < 4 ? Math.floor(b) : 4 + Math.floor((b - 4) * 2);
	const start = i < 4 ? i * beat : (4 + (i - 4) / 2) * beat;
	const local = f - start;
	const gather = interpolate(b, [6.6, 8], [0, 1], { ...clamp, easing: Easing.in(Easing.cubic) });
	if (b >= 6)
		return (
			<Ground>
				<Prints drift={(f - 6 * beat) * 2} gather={gather} />
				<AbsoluteFill style={{ background: `rgba(11,13,18,${0.15 + gather * 0.5})` }} />
				<AbsoluteFill style={{ background: '#fff', opacity: interpolate(f - 6 * beat, [0, 4], [0.2, 0], clamp) }} />
			</Ground>
		);
	return (
		<AbsoluteFill style={{ background: GROUND }}>
			<Img src={staticFile(`mem/${i}.jpg`)} style={{ width: '100%', height: '100%', objectFit: 'cover', transform: `scale(${1.12 - local * 0.004})` }} />
			<AbsoluteFill style={{ background: 'radial-gradient(circle at 50% 50%, transparent 45%, rgba(11,13,18,.55))' }} />
			<AbsoluteFill style={{ background: '#fff', opacity: interpolate(local, [0, 4], [0.2, 0], clamp) * (f < frames ? 1 : 0) }} />
		</AbsoluteFill>
	);
}

// The picture seen before the video plays: its first frame, and a file of its own (the Cover stills).
export const Cover: React.FC<{ vertical: boolean }> = ({ vertical }) => (
	<Ctx.Provider value={{ vertical, beat: 16, at: 0, cues: [0] }}>
		<AbsoluteFill style={{ fontFamily: "'Inter Variable', system-ui, sans-serif", background: GROUND }}>
			<style>{font}</style>
			<Prints drift={10} />
			<AbsoluteFill style={{ background: 'radial-gradient(ellipse at 50% 50%, rgba(8,14,28,.93) 25%, rgba(8,14,28,.62) 75%)' }} />
			<AbsoluteFill style={{ justifyContent: 'center', alignItems: 'center', flexDirection: 'column', gap: vertical ? 46 : 34 }}>
				<div style={{ display: 'flex', flexDirection: vertical ? 'column' : 'row', alignItems: 'center', gap: vertical ? 34 : 48 }}>
					<Img src={staticFile('logo.svg')} style={{ width: 230, height: 230, filter: 'drop-shadow(0 0 70px rgba(10,108,255,.8))' }} />
					<div style={{ fontSize: vertical ? 190 : 210, fontWeight: 840, letterSpacing: -7, lineHeight: 1, color: WHITE }}>KeptBox</div>
				</div>
				<div style={{ fontSize: vertical ? 74 : 76, fontWeight: 700, letterSpacing: -1.5, color: WHITE }}>
					Your files, <span style={{ color: ACCENT_LIGHT }}>safe with you.</span>
				</div>
			</AbsoluteFill>
		</AbsoluteFill>
	</Ctx.Provider>
);

function Icon({ kind, size }: { kind: 'home' | 'office' | 'server'; size: number }) {
	const s = { fill: 'none', stroke: WHITE, strokeWidth: 5, strokeLinecap: 'round' as const, strokeLinejoin: 'round' as const };
	return (
		<svg width={size} height={size} viewBox="0 0 100 100">
			{kind === 'home' && (
				<>
					<path d="M14 48 L50 18 L86 48" {...s} />
					<path d="M24 42 V84 H76 V42" {...s} />
					<rect x="42" y="58" width="16" height="26" rx="3" {...s} />
				</>
			)}
			{kind === 'office' && (
				<>
					<rect x="22" y="14" width="56" height="72" rx="6" {...s} />
					{[30, 46, 62].map((y) => [36, 56].map((x) => <rect key={`${x}${y}`} x={x} y={y} width="8" height="8" rx="2" fill={WHITE} />))}
				</>
			)}
			{kind === 'server' && (
				<>
					{[16, 42, 68].map((y) => (
						<g key={y}>
							<rect x="16" y={y} width="68" height="20" rx="5" {...s} />
							<circle cx="30" cy={y + 10} r="3.5" fill={ACCENT_LIGHT} />
						</g>
					))}
				</>
			)}
		</svg>
	);
}

function OwnScene() {
	const f = useCurrentFrame();
	const { fps } = useVideoConfig();
	const { vertical, cues, beat, at } = useScene();
	const places: ['home' | 'office' | 'server', string][] = [['home', 'At home'], ['office', 'At the office'], ['server', 'On any server']];
	return (
		<Ground>
			<AbsoluteFill style={{ justifyContent: 'center', alignItems: 'center', flexDirection: 'column', gap: vertical ? 90 : 80 }}>
				<Words from={LEAD} size={vertical ? 110 : 120}>
					Your own <span style={{ color: ACCENT_LIGHT }}>cloud.</span>
				</Words>
				<div style={{ display: 'flex', flexDirection: vertical ? 'column' : 'row', gap: vertical ? 34 : 44 }}>
					{places.map(([kind, label], i) => {
						const k = cueFrame(cues, i + 1);
						const p = spring({ frame: f - k, fps, config: punchy });
						const lit = f >= k ? ring(f + at, beat) : 0;
						return (
							<div key={kind} style={{ width: vertical ? 760 : 430, padding: vertical ? '28px 40px' : '40px 30px', borderRadius: 28, display: 'flex', flexDirection: vertical ? 'row' : 'column', alignItems: 'center', gap: vertical ? 34 : 18, background: `rgba(10,108,255,${0.1 + 0.12 * lit})`, border: '1px solid rgba(90,162,255,.35)', opacity: p, transform: `translateY(${(1 - p) * 50}px) scale(${0.9 + 0.1 * p})` }}>
								<Icon kind={kind} size={vertical ? 110 : 130} />
								<div style={{ fontSize: vertical ? 54 : 46, fontWeight: 720, color: WHITE }}>{label}</div>
							</div>
						);
					})}
				</div>
			</AbsoluteFill>
		</Ground>
	);
}

// The phone backs itself up: photos leave it on every beat for KeptBox.
function PhoneScene() {
	const f = useCurrentFrame();
	const { fps } = useVideoConfig();
	const { vertical, beat } = useScene();
	const h = vertical ? 1000 : 820;
	const flights = 9;
	return (
		<Ground>
			<ScreenLayout said={<Said phrases={['Your phone backs itself up.', 'Every photo, the moment you take it.']} />}>
				<div style={{ position: 'relative', display: 'flex', alignItems: 'center', gap: vertical ? 120 : 200 }}>
					<div style={{ transform: `translateY(${(1 - spring({ frame: f, fps, config: quick })) * 80}px)` }}>
						<PhoneFrame src="phone-backup.png" height={h} />
					</div>
					<div style={{ width: 200, height: 200, borderRadius: 48, background: 'rgba(10,108,255,.16)', border: '1px solid rgba(90,162,255,.4)', display: 'grid', placeItems: 'center', boxShadow: `0 0 ${60 + 40 * ring(f, beat)}px rgba(10,108,255,.45)` }}>
						<Img src={staticFile('logo.svg')} style={{ width: 130, height: 130 }} />
					</div>
					{Array.from({ length: flights }, (_, i) => {
						const s = LEAD + i * beat;
						const t = interpolate(f, [s, s + beat * 1.6], [0, 1], { ...clamp, easing: Easing.inOut(Easing.cubic) });
						if (t <= 0 || t >= 1) return null;
						const x0 = h * 0.23, x1 = h * 0.462 + (vertical ? 120 : 200) + 100;
						return <Img key={i} src={staticFile(`wall/${(i * 11) % 74}.jpg`)} style={{ position: 'absolute', left: x0 + (x1 - x0) * t - 100, top: h * 0.5 - 67 - Math.sin(t * Math.PI) * 180, width: 200, height: 134, objectFit: 'cover', borderRadius: 12, opacity: Math.sin(t * Math.PI), transform: `scale(${1 - 0.55 * t}) rotate(${(1 - t) * -8}deg)`, boxShadow: '0 10px 30px rgba(0,0,0,.5)' }} />;
					})}
				</div>
			</ScreenLayout>
		</Ground>
	);
}

// Photos by the day, then the map, then the faces found in them (boxes as the server found them).
function PhotosScene({ frames }: { frames: number }) {
	const f = useCurrentFrame();
	const { fps } = useVideoConfig();
	const { vertical, cues } = useScene();
	const width = vertical ? 1000 : 1180;
	const c1 = cueFrame(cues, 1), c2 = cueFrame(cues, 2);
	const show = f < c1 ? 0 : f < c2 ? 1 : 2;
	const p = spring({ frame: f - [0, c1, c2][show], fps, config: quick });
	const faces = [
		{ src: 'faces/a.jpg', box: { x: 0.8707, y: 0.5235, w: 0.0514, h: 0.1062 } },
		{ src: 'faces/b.jpg', box: { x: 0.4677, y: 0.2222, w: 0.0509, h: 0.0979 } }
	];
	const H = Math.round(width * 0.62);
	return (
		<Ground>
			<ScreenLayout said={<Said phrases={['Every memory, by day.', 'On the map.', 'And by the faces you love.']} sub={show === 2 ? 'Found on your own server, never sent anywhere.' : undefined} />}>
				<div style={{ position: 'relative', width, height: H + 50, opacity: Math.min(1, 0.4 + p), transform: `scale(${0.96 + 0.04 * p})` }}>
					{show === 0 && <Browser shot="photos.png" aspect={1.4375} from={{ scale: 1, x: 0.5, y: 0 }} to={{ scale: 1, x: 0.5, y: 0.35 }} frames={c1} width={width} url="kept.home/photos" />}
					{show === 1 && <Browser shot="map.png" from={{ scale: 1, x: 0.5, y: 0.5 }} to={{ scale: 1.5, x: 0.7, y: 0.45 }} frames={c2 - c1} t0={c1} width={width} url="kept.home/map" />}
					{show === 2 && (
						<div style={{ display: 'flex', gap: 24, height: H + 50, alignItems: 'center' }}>
							{faces.map((x, i) => {
								const q = spring({ frame: f - c2 - i * 6, fps, config: quick });
								const box = spring({ frame: f - c2 - 10 - i * 6, fps, config: punchy });
								const zoom = interpolate(f, [c2 + 14, frames], [1, 1.9], { ...clamp, easing: Easing.inOut(Easing.cubic) });
								const w = (width - 24) / 2, hh = w * (1067 / 1600);
								return (
									<div key={i} style={{ width: w, height: hh, borderRadius: 18, overflow: 'hidden', position: 'relative', opacity: q, transform: `translateY(${(1 - q) * 40}px)`, boxShadow: '0 40px 90px rgba(0,0,0,.5)' }}>
										<div style={{ position: 'absolute', inset: 0, transform: `scale(${zoom})`, transformOrigin: `${(x.box.x + x.box.w / 2) * 100}% ${(x.box.y + x.box.h / 2) * 100}%` }}>
											<Img src={staticFile(x.src)} style={{ width: '100%', height: '100%', objectFit: 'cover' }} />
											<div style={{ position: 'absolute', left: `${x.box.x * 100}%`, top: `${x.box.y * 100}%`, width: `${x.box.w * 100}%`, height: `${x.box.h * 100}%`, border: `${3 / zoom}px solid ${WHITE}`, borderRadius: 6 / zoom, opacity: box, boxShadow: `0 0 0 ${4 / zoom}px ${ACCENT}`, transform: `scale(${1.6 - 0.6 * box})` }} />
										</div>
									</div>
								);
							})}
						</div>
					)}
				</div>
			</ScreenLayout>
		</Ground>
	);
}

// Rewind: the folder put in the trash by mistake is there again as it was a minute before.
function RewindScene({ frames }: { frames: number }) {
	const f = useCurrentFrame();
	const { vertical, cues } = useScene();
	const width = vertical ? 1000 : 1180;
	const c1 = cueFrame(cues, 1);
	const turn = interpolate(f, [0, c1], [0, -540], { ...clamp, easing: Easing.inOut(Easing.cubic) });
	return (
		<Ground>
			<ScreenLayout
				said={
					<div style={{ display: 'flex', flexDirection: 'column', gap: 30, alignItems: vertical ? 'center' : 'flex-start' }}>
						<svg width={110} height={110} viewBox="0 0 100 100" style={{ transform: `rotate(${turn}deg)` }}>
							<circle cx="50" cy="50" r="40" fill="none" stroke={ACCENT_LIGHT} strokeWidth="7" />
							<path d="M50 50 V24" stroke={WHITE} strokeWidth="7" strokeLinecap="round" />
							<path d="M50 50 L66 60" stroke={WHITE} strokeWidth="7" strokeLinecap="round" />
						</svg>
						<Said phrases={['Deleted the wrong folder?', 'Rewind it to yesterday.']} sub={f >= c1 ? 'Any folder, back to any day.' : undefined} />
					</div>
				}
			>
				<Browser
					shot="rewind.png"
					from={{ scale: 1, x: 0.5, y: 0 }}
					to={{ scale: 1.55, x: 0.86, y: 0.02 }}
					t0={c1}
					frames={frames - c1}
					width={width}
					url="kept.home/rewind"
					spots={[
						{ x: 0.15, y: 0.152, w: 0.845, h: 0.05, from: LEAD + 4, to: c1 },
						{ x: 0.722, y: 0.056, w: 0.126, h: 0.036, from: c1 + 8 }
					]}
				/>
			</ScreenLayout>
		</Ground>
	);
}

// The vault: it locks on "encrypted on your device"; then the names are noise to anyone but you.
function VaultScene({ frames }: { frames: number }) {
	const f = useCurrentFrame();
	const { vertical, cues } = useScene();
	const width = vertical ? 1000 : 1080;
	const c1 = cueFrame(cues, 1), c2 = cueFrame(cues, 2);
	const closed = interpolate(f, [c1, c1 + 8], [0, 1], { ...clamp, easing: Easing.in(Easing.cubic) });
	const noise = interpolate(f, [c2, c2 + 18], [0, 1], clamp);
	const H = Math.round(width * 0.62);
	return (
		<Ground>
			<ScreenLayout
				said={
					<div style={{ display: 'flex', flexDirection: vertical ? 'row' : 'column', gap: 30, alignItems: vertical ? 'center' : 'flex-start' }}>
						<div style={{ transform: `scale(${1 + 0.1 * interpolate(f, [c1 + 6, c1 + 9, c1 + 16], [0, 1, 0], clamp)})` }}>
							<Lock size={vertical ? 120 : 130} closed={closed} />
						</div>
						<Said phrases={['Private things go in the Vault.', 'Encrypted on your device.', 'Not even the server can read them.']} />
					</div>
				}
			>
				<div style={{ position: 'relative' }}>
					<Browser shot="vault.png" from={{ scale: 1, x: 0.5, y: 0 }} to={{ scale: 1.35, x: 0.1, y: 0.05 }} frames={frames} width={width} url="kept.home/vault" />
					{/* What the server holds: the same rows, as noise. */}
					<div style={{ position: 'absolute', left: 0, top: 50, width, height: H, background: `rgba(11,13,18,${0.86 * noise})`, display: 'flex', flexDirection: 'column', justifyContent: 'center', padding: '0 60px', gap: 14, fontFamily: 'ui-monospace, monospace', fontSize: vertical ? 30 : 28, color: ACCENT_LIGHT, opacity: noise, overflow: 'hidden' }}>
						{Array.from({ length: 9 }, (_, r) => (
							<div key={r} style={{ whiteSpace: 'nowrap' }}>
								{Array.from({ length: 46 }, (_, c) => 'abcdef0123456789+/=ABCDEFxyz'[(r * 31 + c * 17 + Math.floor(f / 2) * (c % 5 + 1)) % 28]).join('')}
							</div>
						))}
						<div style={{ marginTop: 18, fontFamily: "'Inter Variable', sans-serif", fontSize: 30, color: SOFT }}>What the server keeps of them</div>
					</div>
				</div>
			</ScreenLayout>
		</Ground>
	);
}

// The family: a space each, then a link for anyone.
function FamilyScene({ frames }: { frames: number }) {
	const f = useCurrentFrame();
	const { fps } = useVideoConfig();
	const { vertical, cues } = useScene();
	const width = vertical ? 1000 : 1120;
	const c1 = cueFrame(cues, 1);
	const card = spring({ frame: f - c1, fps, config: punchy });
	return (
		<Ground>
			<ScreenLayout said={<Said phrases={['A space of their own for everyone.', 'Share anything with one link.']} sub={f >= c1 ? 'With a password and an end date, if you like.' : 'Each with their own storage.'} />}>
				<div style={{ position: 'relative' }}>
					<Browser
						shot="family.png"
						from={{ scale: 1.4, x: 0.25, y: 0.12 }}
						to={{ scale: 1.25, x: 0.2, y: 0.1 }}
						frames={frames}
						width={width}
						url="kept.home/admin"
						spots={[0, 1, 2].map((r) => ({ x: 0.72, y: 0.272 + r * 0.05, w: 0.155, h: 0.046, from: LEAD + 6 + r * 7, to: c1 }))}
					/>
					<div style={{ position: 'absolute', right: vertical ? 40 : -40, top: vertical ? 120 : 60, width: width * 0.72, opacity: card, transform: `translateY(${(1 - card) * 120}px) rotate(${(1 - card) * 6 - 2}deg) scale(${0.85 + 0.15 * card})` }}>
						<Browser shot="share.png" from={{ scale: 1.6, x: 0.55, y: 0.25 }} to={{ scale: 1.6, x: 0.55, y: 0.25 }} frames={1} width={width * 0.72} url="kept.home/files" />
					</div>
				</div>
			</ScreenLayout>
		</Ground>
	);
}

// Written in Go: speed, one program, a Raspberry Pi is enough.
function FastScene() {
	const f = useCurrentFrame();
	const { width, height } = useVideoConfig();
	const { vertical, cues } = useScene();
	const c1 = cueFrame(cues, 1), c2 = cueFrame(cues, 2);
	return (
		<Ground>
			<AbsoluteFill style={{ overflow: 'hidden' }}>
				{Array.from({ length: 26 }, (_, i) => {
					const y = ((i * 97) % 100) / 100 * height;
					const len = 200 + ((i * 53) % 400);
					const x = ((f * (40 + (i % 5) * 14) + i * 311) % (width + len)) - len;
					return <div key={i} style={{ position: 'absolute', left: x, top: y, width: len, height: 3, borderRadius: 2, background: `linear-gradient(90deg, transparent, ${i % 3 ? 'rgba(90,162,255,.5)' : 'rgba(0,173,216,.7)'})` }} />;
				})}
			</AbsoluteFill>
			<AbsoluteFill style={{ justifyContent: 'center', alignItems: 'center', flexDirection: 'column', gap: 40 }}>
				<Words from={LEAD} size={vertical ? 130 : 150}>
					Written in <span style={{ color: '#00add8' }}>Go.</span>
				</Words>
				{f >= c1 - 2 && (
					<Words from={c1} size={vertical ? 64 : 60} weight={700} color={SOFT}>
						One small program.
					</Words>
				)}
				{f >= c2 - 2 && (
					<Words from={c2} size={vertical ? 64 : 60} weight={700} color={WHITE}>
						Fast, even on a <span style={{ color: '#e8476b' }}>Raspberry Pi</span>.
					</Words>
				)}
			</AbsoluteFill>
		</Ground>
	);
}

function TrustScene() {
	const f = useCurrentFrame();
	const { vertical, cues } = useScene();
	const items = ['Open source.', 'No trackers.', 'No ads.'];
	return (
		<Ground>
			<AbsoluteFill style={{ justifyContent: 'center', alignItems: 'center', flexDirection: 'column', gap: vertical ? 50 : 30 }}>
				{items.map((x, i) =>
					f >= cueFrame(cues, i) - 2 ? (
						<Words key={x} from={cueFrame(cues, i)} size={vertical ? 120 : 130} color={i === 0 ? ACCENT_LIGHT : WHITE}>
							{x}
						</Words>
					) : (
						<div key={x} style={{ height: (vertical ? 120 : 130) * 1.04 }} />
					)
				)}
				<div style={{ marginTop: 30, fontSize: vertical ? 34 : 32, color: SOFT, opacity: interpolate(f, [cueFrame(cues, 2) + 10, cueFrame(cues, 2) + 22], [0, 1], clamp) }}>
					AGPL · 1,600+ automated tests on every change
				</div>
			</AbsoluteFill>
		</Ground>
	);
}

function EndScene({ frames }: { frames: number }) {
	const f = useCurrentFrame();
	const { fps } = useVideoConfig();
	const { vertical, cues } = useScene();
	const c1 = cueFrame(cues, 1);
	const p = spring({ frame: f + 2, fps, config: punchy }); // there with the song's last hit
	const q = spring({ frame: f - c1, fps, config: quick });
	const r = spring({ frame: f - c1 - 24, fps, config: quick });
	const out = interpolate(f, [frames - 14, frames], [1, 0], clamp);
	return (
		<Ground>
			<AbsoluteFill style={{ justifyContent: 'center', alignItems: 'center', flexDirection: 'column', gap: 34, opacity: out }}>
				<Img src={staticFile('logo.svg')} style={{ width: 200, height: 200, transform: `scale(${p})`, filter: 'drop-shadow(0 0 60px rgba(10,108,255,.6))' }} />
				<div style={{ fontSize: vertical ? 150 : 160, fontWeight: 820, letterSpacing: -5, color: WHITE, opacity: p }}>KeptBox</div>
				<div style={{ fontSize: vertical ? 64 : 62, fontWeight: 650, color: WHITE, opacity: q, transform: `translateY(${(1 - q) * 20}px)` }}>
					Your files, <span style={{ color: ACCENT_LIGHT }}>safe with you.</span>
				</div>
				<div style={{ marginTop: 20, fontSize: vertical ? 34 : 32, color: SOFT, opacity: r, textAlign: 'center', lineHeight: 1.6 }}>
					Free and open source
					<br />
					<span style={{ color: ACCENT_LIGHT, fontWeight: 650 }}>github.com/keptbox/keptbox</span>
				</div>
			</AbsoluteFill>
			<AbsoluteFill style={{ background: '#fff', opacity: interpolate(f, [0, 7], [0.4, 0], clamp) }} />
		</Ground>
	);
}

const SCENE: Record<Kind, React.FC<{ frames: number }>> = {
	hook: HookScene, things: ThingsScene, who: WhoScene, you: YouScene, burst: BurstScene, own: OwnScene, phone: PhoneScene, photos: PhotosScene,
	rewind: RewindScene, vault: VaultScene, family: FamilyScene, fast: FastScene, trust: TrustScene, rush: RushScene, end: EndScene
};

export type PromoProps = { vertical: boolean; narrated?: boolean };

// How loud: everything lower than it will be, so that nothing clips when mixed; master.sh brings it up after.
const ROOM = 0.6;
const FULL = 0.72, BED = 0.45;

export const Promo: React.FC<PromoProps> = ({ vertical, narrated = true }) => {
	const p = plan();
	const end = p.scenes[p.scenes.length - 1];
	// Under the voice the song keeps its drums and bass and gives up the voice's range, and stays there through the
	// short pauses: it rises only where it is let go, for two whole bars, and never half a second before a line.
	const free = p.scenes.filter((x) => x.kind in BREAKS).map((x) => [x.from, x.from + x.frames] as const);
	const open = (f: number) => (narrated ? Math.max(...free.map(([a, b]) => interpolate(f, [a - 5, a, b - 2, b + 10], [0, 1, 1, 0], clamp))) : 1);
	const on = (f: number) => interpolate(f, [0, 3], [0, 1], clamp);
	return (
		<AbsoluteFill style={{ fontFamily: "'Inter Variable', system-ui, sans-serif", background: GROUND }}>
			<style>{font}</style>
			{p.scenes.map((x) => {
				const C = SCENE[x.kind];
				const said = !(x.kind in BREAKS);
				return (
					<Sequence key={x.kind} from={x.from} durationInFrames={x.frames}>
						<Ctx.Provider value={{ vertical, beat: p.beat, at: x.from, cues: (said && VOICE.cues[x.kind as Name]) || [0] }}>
							<Enter frames={x.frames} hard={!said || x.kind === 'end'}>
								<C frames={x.frames} />
							</Enter>
						</Ctx.Provider>
						{narrated && said && (
							<Sequence from={LEAD} layout="none">
								<Audio src={staticFile(`${VOICE.dir}/${x.kind}.mp3`)} volume={ROOM * (x.kind === 'end' ? 1.25 : 1)} />
							</Sequence>
						)}
					</Sequence>
				);
			})}
			{/* The song from the beat that puts its drums on "With KeptBox", cut dead where the end starts; there its one
			    last hit, ringing out under the voice. */}
			<Sequence from={0} durationInFrames={end.from} layout="none">
				<Audio src={staticFile(SONG.full)} trimBefore={Math.round(p.musicFrom * FPS)} volume={(f) => ROOM * FULL * on(f) * open(f)} />
				<Audio src={staticFile(SONG.bed)} trimBefore={Math.round(p.musicFrom * FPS)} volume={(f) => ROOM * BED * on(f) * (1 - open(f))} />
			</Sequence>
			<Sequence from={end.from} layout="none">
				<Audio src={staticFile(SONG.full)} trimBefore={Math.round(SONG.last * FPS)} volume={(f) => ROOM * FULL * interpolate(f, [end.frames - 14, end.frames], [1, 0], clamp)} />
			</Sequence>
			{/* Players show the first frame before playing: the cover, for that one frame. */}
			<Sequence from={0} durationInFrames={1}>
				<Cover vertical={vertical} />
			</Sequence>
		</AbsoluteFill>
	);
};
