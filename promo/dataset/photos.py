"""The photos of the promo video's library: real photographs (Unsplash, served by picsum.photos, free to use),
each given the date, the place and the camera a real one would have, so that Photos, the map and On this day
look as they do for a real family. Run on a machine with Pillow:

    python3 -I promo/dataset/photos.py OUT_DIR [--today YYYY-MM-DD]

OUT_DIR gets the folder tree to copy into a user's files folder, and credits.txt (who took each photo).
Downloads are cached in OUT_DIR/../photo-cache. --today puts the winter album on this day in earlier years,
for On this day; by default the date the script runs.
"""

import datetime as dt
import io
import json
import os
import random
import sys
import urllib.request

from PIL import Image

# Albums: (folder, how files are named, camera, place (lat, lon), first day, picsum ids).
ALBUMS = [
    ("Pictures/2023 Lisbon", "dslr", ("FUJIFILM", "X-T30"), (38.7139, -9.1394), "2023-06-14",
     [419, 428, 369, 322, 308, 163, 437, 431, 397, 212]),
    ("Pictures/2024 Norway", "dslr", ("FUJIFILM", "X-T30"), (60.3913, 6.7226), "2024-08-03",
     [482, 507, 450, 434, 447, 456, 393, 327, 235, 484, 472, 481, 455, 473]),
    ("Pictures/2022 New York", "dslr", ("Canon", "EOS M50"), (40.7128, -74.0060), "2022-10-08",
     [411, 430, 376, 299, 259, 354, 391, 441, 238, 43]),
    ("Camera", "phone", ("Google", "Pixel 8"), (36.2016, 29.6377), "2025-07-19",
     [215, 199, 372, 244, 374, 162, 218, 124, 501, 449, 390, 77]),
    ("Camera", "phone", ("Google", "Pixel 8"), (41.0082, 28.9784), "2026-09-02",
     [452, 453, 407, 342, 395, 454, 64, 65, 237, 169, 40, 304, 341, 367, 445, 180]),
    ("WhatsApp Images", "whatsapp", None, (41.0082, 28.9784), "2025-03-01",
     [429, 493, 488, 292, 425, 63, 365, 75, 102, 312]),
]
# On this day: a winter trip, on today's day one and two years ago.
WINTER = ("Camera", "phone", ("Google", "Pixel 7"), (50.0614, 19.9366), [188, 423, 256, 195, 351, 407])


def fetch(pid: int, cache: str) -> bytes:
    path = os.path.join(cache, f"{pid}.jpg")
    if not os.path.exists(path):
        with urllib.request.urlopen(f"https://picsum.photos/id/{pid}/2400/1600.jpg", timeout=60) as r:
            data = r.read()
        Image.open(io.BytesIO(data)).verify()  # a picture, nothing else
        with open(path, "wb") as f:
            f.write(data)
    return open(path, "rb").read()


def author(pid: int, cache: str) -> str:
    path = os.path.join(cache, f"{pid}.json")
    if not os.path.exists(path):
        with urllib.request.urlopen(f"https://picsum.photos/id/{pid}/info", timeout=60) as r:
            info = json.load(r)
        with open(path, "w") as f:
            json.dump({"author": str(info.get("author", ""))[:80], "url": str(info.get("url", ""))[:200]}, f)
    return json.load(open(path))["author"]


def rational(x: float):
    d = int(x)
    m = int((x - d) * 60)
    return (float(d), float(m), round(((x - d) * 60 - m) * 60, 2))


def write(data: bytes, out: str, when: dt.datetime, camera, place, rng: random.Random):
    img = Image.open(io.BytesIO(data)).convert("RGB")
    exif = img.getexif()
    if camera:
        exif[0x010F], exif[0x0110] = camera
        exif[0x0131] = "KeptBox promo"
        sub = exif.get_ifd(0x8769)
        sub[0x9003] = sub[0x9004] = when.strftime("%Y:%m:%d %H:%M:%S")
        lat, lon = place[0] + rng.uniform(-0.02, 0.02), place[1] + rng.uniform(-0.02, 0.02)
        gps = exif.get_ifd(0x8825)
        gps[1], gps[2] = ("N" if lat >= 0 else "S"), rational(abs(lat))
        gps[3], gps[4] = ("E" if lon >= 0 else "W"), rational(abs(lon))
    os.makedirs(os.path.dirname(out), exist_ok=True)
    img.save(out, "JPEG", quality=88, exif=exif)
    ts = when.timestamp()
    os.utime(out, (ts, ts))


def name(kind: str, when: dt.datetime, n: int) -> str:
    if kind == "dslr":
        return f"DSCF{4210 + n:04d}.JPG"
    if kind == "whatsapp":
        return f"IMG-{when:%Y%m%d}-WA{n:04d}.jpg"
    return f"PXL_{when:%Y%m%d_%H%M%S}{n % 1000:03d}.jpg"


def main():
    out = sys.argv[1]
    today = dt.date.today()
    if "--today" in sys.argv:
        today = dt.date.fromisoformat(sys.argv[sys.argv.index("--today") + 1])
    cache = os.path.join(os.path.dirname(os.path.abspath(out)), "photo-cache")
    os.makedirs(cache, exist_ok=True)
    rng = random.Random(7)
    credits = []
    albums = [(f, k, c, p, dt.datetime.fromisoformat(d + "T09:12:00"), ids) for f, k, c, p, d, ids in ALBUMS]
    for years in (1, 2):
        day = today.replace(year=today.year - years)
        f, k, c, p, ids = WINTER
        half = ids[:3] if years == 1 else ids[3:]
        albums.append((f, k, c, p, dt.datetime.combine(day, dt.time(10, 4)), half))
    for folder, kind, camera, place, start, ids in albums:
        when = start
        for n, pid in enumerate(ids):
            when += dt.timedelta(minutes=rng.randint(7, 190))
            if when.hour > 21:
                when = (when + dt.timedelta(days=1)).replace(hour=9, minute=rng.randint(0, 50))
            path = os.path.join(out, folder, name(kind, when, n + 1))
            write(fetch(pid, cache), path, when, camera, place, rng)
            credits.append((pid, author(pid, cache), os.path.relpath(path, out)))
    with open(os.path.join(out, "credits.txt"), "w") as f:
        f.write("Photos from Unsplash (unsplash.com/license), served by picsum.photos:\n")
        for pid, who, path in credits:
            f.write(f"{who} (picsum id {pid}): {path}\n")
    print(len(credits), "photos")


if __name__ == "__main__":
    main()
