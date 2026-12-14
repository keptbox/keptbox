"""The promo video's music, made here so that nobody else's rights are in it: four chords, soft pads and
a quiet arpeggio, through a little echo. Run on a machine with ffmpeg:

    python3 -I promo/video/music.py promo/video/public/music.mp3
"""

import subprocess
import sys

CHORDS = [(220.0, 277.18, 329.63, 440.0), (174.61, 220.0, 261.63, 349.23),
          (261.63, 329.63, 392.0, 523.25), (196.0, 246.94, 293.66, 392.0)]


def expression() -> str:
    pad, arp = [], []
    for i, chord in enumerate(CHORDS):
        gate = f"between(mod(t\\,16)\\,{4 * i}\\,{4 * i + 4})"
        env = "(1-exp(-1.5*mod(t\\,4)))*(0.6+0.4*exp(-0.4*mod(t\\,4)))"
        pad.append(f"{gate}*{env}*(" + "+".join(f"sin(2*PI*{f}*t+0.3*sin(2*PI*0.2*t))" for f in chord) + ")")
        notes = [chord[0] * 2, chord[1] * 2, chord[2] * 2, chord[3] * 2, chord[2] * 2, chord[1] * 2, chord[2] * 2, chord[3] * 2]
        for k, n in enumerate(notes):
            g = f"between(mod(t\\,16)\\,{4 * i + 0.5 * k}\\,{4 * i + 0.5 * k + 0.5})"
            arp.append(f"{g}*exp(-6*mod(t\\,0.5))*sin(2*PI*{n}*t)")
    return "0.07*(" + "+".join(pad) + ")+0.05*(" + "+".join(arp) + ")"


def main():
    e = expression()
    subprocess.run(["ffmpeg", "-loglevel", "error", "-y", "-f", "lavfi", "-i", f"aevalsrc={e}|{e}:s=44100:d=56",
                    "-af", "lowpass=f=3500,aecho=0.8:0.7:120|260:0.25|0.15,afade=t=in:d=2,afade=t=out:st=52:d=4,loudnorm=I=-18",
                    "-c:a", "libmp3lame", "-b:a", "192k", sys.argv[1]], check=True)


if __name__ == "__main__":
    main()
