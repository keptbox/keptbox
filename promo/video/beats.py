"""Tempo, beats and loudness over time of a song, with ffmpeg and plain Python (no numpy).

    python3 -I promo/video/beats.py SONG.mp3 OUT.json

Prints the tempo, the first beat and the loudness of each second (where the song rises shows there); OUT.json
has every beat too.
"""
import array, math, subprocess, sys, json
path = sys.argv[1]
SR, HOP = 11025, 110  # ~10 ms frames
pcm = subprocess.run(['ffmpeg', '-v', 'error', '-i', path, '-ac', '1', '-ar', str(SR), '-f', 's16le', '-'], capture_output=True).stdout
a = array.array('h'); a.frombytes(pcm)
n = len(a) // HOP
env = []
for i in range(n):
    s = 0
    for v in a[i*HOP:(i+1)*HOP]: s += v*v
    env.append(math.log1p(math.sqrt(s / HOP)))
on = [max(0.0, env[i] - env[i-1]) for i in range(1, n)]
fps = SR / HOP
best = None
for bpm10 in range(700, 1801, 5):
    lag = fps * 60 / (bpm10 / 10)
    l0 = int(lag); fr = lag - l0
    sc = 0.0
    for i in range(len(on) - l0 - 1):
        sc += on[i] * (on[i+l0] * (1-fr) + on[i+l0+1] * fr)
    if best is None or sc > best[0]: best = (sc, bpm10 / 10)
# That is to half a beat a minute, which drifts a quarter of a second over a minute: now to a fiftieth, with
# the phase, by how much onset a comb over the whole song catches (each tooth a frame wide either side).
wide = [max(on[max(0, i-1):i+2]) for i in range(len(on))]
def comb(b, p):
    period = fps * 60 / b
    k = int((len(on) - p - 1) / period)
    return sum(wide[int(p + j*period + 0.5)] for j in range(k)) / k
bpm, ph = max(((best[1] + d / 50, p) for d in range(-50, 51) for p in range(int(fps * 60 / best[1]) + 1)), key=lambda x: comb(*x))
period = fps * 60 / bpm
beats = [round((ph + k*period) / fps, 3) for k in range(int((len(on)-ph)/period))]
# loudness per second
sec = [round(sum(env[int(i*fps):int((i+1)*fps)]) / fps, 2) for i in range(int(n / fps))]
json.dump({'bpm': bpm, 'beats': beats, 'loud': sec}, open(sys.argv[2], 'w'))
print(path.split('/')[-1], 'bpm', bpm, 'first beat', beats[0], 'beats', len(beats))
print('loud/s', ' '.join(f'{v:.1f}' for v in sec))
