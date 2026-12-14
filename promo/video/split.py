"""Cuts a narration read in one go (one tone throughout) into its lines: at the longest pauses, as many as
there are lines less one, each piece trimmed and made as loud as the others (with ffmpeg).

    python3 -I promo/video/split.py ONE.mp3 OUT_DIR [voice.txt] [--cuts 2.45,7.69,...]

A pause inside a line can be longer than the one after it ("You do. With KeptBox."): then list the pauses
(ffmpeg's silencedetect), match them to the words, and give the cuts by hand.

The names come from voice.txt, in its order.
"""

import math
import os
import re
import subprocess
import sys


def silences(path):
    err = subprocess.run(['ffmpeg', '-v', 'info', '-i', path, '-af', 'silencedetect=noise=-38dB:d=0.18', '-f', 'null', '-'],
                         capture_output=True, text=True).stderr
    starts = [float(x) for x in re.findall(r'silence_start: ([\d.]+)', err)]
    ends = [float(x) for x in re.findall(r'silence_end: ([\d.]+)', err)]
    return list(zip(starts, ends))


def duration(path):
    out = subprocess.run(['ffprobe', '-v', 'error', '-show_entries', 'format=duration', '-of', 'csv=p=0', path], capture_output=True, text=True).stdout
    return float(out)


def choose(gaps, texts, total):
    """The cuts: one pause after each line but the last, in order. The longest pauses win, but a pause far from
    where the line should end by its length in characters costs: a long pause inside a line ("Photos.
    Contracts.") is not taken for the end of one."""
    # A stop or a comma inside a line is a pause of its own: worth about ten characters of speech.
    chars = [len(t) + 10 * sum(t.count(c) for c in '.,?!') + 6 for t in texts]
    want, run = [], 0
    for c in chars[:-1]:
        run += c
        want.append(total * run / sum(chars))
    mids = [((s + e) / 2, e - s) for s, e in gaps]
    k, m = len(want), len(mids)
    inf = float('-inf')
    best = [[inf] * m for _ in range(k)]
    back = [[-1] * m for _ in range(k)]
    for j in range(m):
        best[0][j] = score(mids[j], want[0], total)
    for i in range(1, k):
        for j in range(m):
            for p in range(j):
                if best[i - 1][p] > inf and best[i - 1][p] + score(mids[j], want[i], total) > best[i][j]:
                    best[i][j] = best[i - 1][p] + score(mids[j], want[i], total)
                    back[i][j] = p
    j = max(range(m), key=lambda x: best[k - 1][x])
    cuts = []
    for i in range(k - 1, -1, -1):
        cuts.append(mids[j][0])
        j = back[i][j]
    return cuts[::-1]


def score(mid, want, total):
    at, length = mid
    return math.log(length) - 25 * abs(at - want) / total


def main():
    one, out = sys.argv[1], sys.argv[2]
    here = os.path.dirname(os.path.abspath(__file__))
    given = None
    if '--cuts' in sys.argv:
        i = sys.argv.index('--cuts')
        given = [float(x) for x in sys.argv[i + 1].split(',')]
        del sys.argv[i:i + 2]
    script = sys.argv[3] if len(sys.argv) > 3 else os.path.join(here, 'voice.txt')
    names = [line.split('|', 1)[0] for line in open(script, encoding='utf-8').read().splitlines() if line.strip()]
    texts = [line.split('|', 1)[1] for line in open(script, encoding='utf-8').read().splitlines() if line.strip()]
    gaps = [g for g in silences(one) if g[0] > 0.05]
    if len(gaps) < len(names) - 1:
        raise SystemExit(f'only {len(gaps)} pauses for {len(names)} lines')
    cuts = given or choose(gaps, texts, duration(one))
    if len(cuts) != len(names) - 1:
        raise SystemExit(f'{len(cuts)} cuts for {len(names)} lines')
    os.makedirs(out, exist_ok=True)
    bounds = [0.0, *cuts, None]
    for i, name in enumerate(names):
        cmd = ['ffmpeg', '-y', '-v', 'error', '-i', one, '-ss', f'{bounds[i]:.3f}']
        if bounds[i + 1] is not None:
            cmd += ['-to', f'{bounds[i + 1]:.3f}']
        cmd += ['-af', 'silenceremove=start_periods=1:start_threshold=-45dB,areverse,silenceremove=start_periods=1:start_threshold=-45dB,areverse,'
                'loudnorm=I=-16:TP=-1.5:LRA=7', '-ar', '44100', '-b:a', '192k', os.path.join(out, name + '.mp3')]
        subprocess.run(cmd, check=True)
        print(name, f'{bounds[i]:.2f}', bounds[i + 1])


if __name__ == '__main__':
    main()
