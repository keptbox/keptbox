"""The rest of the promo video's library, beside the photos (photos.py): documents, spreadsheets, music,
backups and a few videos, made here so that every one opens and looks like a real family's file. Run on
a machine with LibreOffice (soffice), ffmpeg and Pillow, after photos.py:

    python3 -I promo/dataset/library.py OUT_DIR

OUT_DIR is the one photos.py filled: the videos are made from its photos. The people, firms and numbers
in the documents are made up.
"""

import csv
import datetime as dt
import io
import os
import random
import shutil
import subprocess
import sys
import tempfile
import zipfile

from PIL import Image

STYLE = """<style>
body { font-family: 'Liberation Serif', serif; font-size: 11.5pt; margin: 2.2cm; color: #222; }
h1 { font-family: 'Liberation Sans', sans-serif; font-size: 19pt; margin: 0 0 .2cm; }
h2 { font-family: 'Liberation Sans', sans-serif; font-size: 13pt; margin: .6cm 0 .2cm; }
.small { color: #666; font-size: 9.5pt; }
table { border-collapse: collapse; width: 100%; margin: .3cm 0; }
td, th { border-bottom: 1px solid #bbb; padding: 4px 6px; text-align: left; }
th { background: #eee; }
.right { text-align: right; }
</style>"""

# (path, date, title, body html): converted to the extension's format by LibreOffice.
DOCS = [
    ("Documents/Home/Lease agreement - Moda flat.pdf", "2025-08-28", "Residential Lease Agreement", """
<p class="small">Between Selin Arı (landlord) and Deniz Aksoy (tenant) · signed 28 August 2025</p>
<h2>1. The flat</h2><p>12 Sample Street, flat 3, Istanbul: two bedrooms, a living room,
a kitchen and a balcony facing the sea, with the furniture listed in Annex A.</p>
<h2>2. Term and rent</h2><p>The lease runs for twelve months from 1 September 2025. The monthly rent is
paid by the fifth day of each month to the landlord's account. A deposit of two months' rent is held and
returned within thirty days of the end of the lease, less any agreed repairs.</p>
<h2>3. Upkeep</h2><p>The tenant keeps the flat clean and in good order and reports any damage promptly.
The landlord is responsible for the building's structure, the boiler and the plumbing.</p>
<h2>4. Ending the lease</h2><p>Either party may end the lease at the end of the term with sixty days'
written notice. The flat is returned in the condition it was received, fair wear excepted.</p>
<p style="margin-top:2cm">Landlord ______________________ &nbsp;&nbsp;&nbsp; Tenant ______________________</p>"""),
    ("Documents/Home/Home insurance 2026.pdf", "2026-01-09", "Home Insurance Policy Schedule", """
<p class="small">Policy KB-HM-2026-118 427 · Fictional Mutual Insurance · issued 9 January 2026</p>
<table><tr><th>Cover</th><th class="right">Sum insured</th></tr>
<tr><td>Contents</td><td class="right">€ 38,000</td></tr><tr><td>Electronics (laptops, cameras)</td><td class="right">€ 6,500</td></tr>
<tr><td>Water damage</td><td class="right">included</td></tr><tr><td>Theft</td><td class="right">included</td></tr>
<tr><td>Liability to third parties</td><td class="right">€ 250,000</td></tr></table>
<p>The policy runs from 10 January 2026 to 9 January 2027. Claims are reported within seven days of the
event, with photographs of the damage and receipts where they are kept.</p>"""),
    ("Documents/Work/CV - Deniz Aksoy.pdf", "2026-03-02", "Deniz Aksoy", """
<p class="small">Product designer · Istanbul · deniz.aksoy@example.com</p>
<h2>Experience</h2>
<p><b>Senior product designer</b>, Northwind Travel (2022–now). Led the redesign of the booking app; checkout
completion up 18%. Built the design system used by four teams.</p>
<p><b>Product designer</b>, Lighthouse Labs (2019–2022). Mobile banking for small shops; research with
sixty shop owners across three cities.</p>
<h2>Education</h2><p>B.A. Industrial Design, 2015–2019.</p>
<h2>Skills</h2><p>Interaction design, prototyping, user research, design systems, accessibility.</p>"""),
    ("Documents/Work/Q3 design review.docx", "2025-10-03", "Q3 Design Review", """
<p class="small">Booking app · prepared for the product team</p>
<h2>What we shipped</h2><ul><li>One-page checkout</li><li>Saved travellers</li><li>Dark mode</li></ul>
<h2>What we learned</h2><p>People decide on the seat map, not the price list: the seat map moves up.
Saved travellers cut the time to book for families by half.</p>
<h2>Next quarter</h2><ul><li>Offline tickets</li><li>Clearer refunds</li><li>Accessibility audit</li></ul>"""),
    ("Documents/Taxes/Tax return 2025.pdf", "2026-03-24", "Income Tax Return 2025 (copy)", """
<p class="small">Taxpayer: Deniz Aksoy · filed 24 March 2026 · reference 2026-IT-55 210 948</p>
<table><tr><th>Item</th><th class="right">Amount (TRY)</th></tr>
<tr><td>Salary income</td><td class="right">1,284,000.00</td></tr><tr><td>Freelance design work</td><td class="right">96,500.00</td></tr>
<tr><td>Deductions: health insurance</td><td class="right">−18,200.00</td></tr><tr><td>Deductions: education</td><td class="right">−9,750.00</td></tr>
<tr><th>Taxable income</th><th class="right">1,352,550.00</th></tr></table>
<p class="small">A copy kept for your records. Made-up figures for illustration.</p>"""),
    ("Documents/Taxes/Receipts/Laptop receipt.pdf", "2025-11-14", "Receipt", """
<p class="small">Bosphorus Electronics · Bağdat Cad. 210 · 14 November 2025, 16:42</p>
<table><tr><th>Item</th><th class="right">Price</th></tr><tr><td>Laptop 14", 32 GB</td><td class="right">₺ 74,999.00</td></tr>
<tr><td>USB-C hub</td><td class="right">₺ 1,249.00</td></tr><tr><td>3-year care plan</td><td class="right">₺ 4,600.00</td></tr>
<tr><th>Total</th><th class="right">₺ 80,848.00</th></tr></table><p class="small">Paid by card ending 4417. Keep this receipt for the warranty.</p>"""),
    ("Documents/Health/Vaccination record - Ela.pdf", "2026-05-12", "Vaccination Record", """
<p class="small">Ela Aksoy · born 3 February 2022 · Family health centre, Kadıköy</p>
<table><tr><th>Date</th><th>Vaccine</th><th>Dose</th></tr><tr><td>2022-04-05</td><td>DTaP-IPV-Hib</td><td>1</td></tr>
<tr><td>2022-06-07</td><td>DTaP-IPV-Hib</td><td>2</td></tr><tr><td>2023-02-10</td><td>MMR</td><td>1</td></tr>
<tr><td>2023-08-15</td><td>Varicella</td><td>1</td></tr><tr><td>2026-05-12</td><td>MMR</td><td>2</td></tr></table>"""),
    ("Documents/Travel/Norway itinerary.docx", "2024-07-10", "Norway, August 2024", """
<h2>Day by day</h2><table><tr><th>Day</th><th>Where</th><th>Plan</th></tr>
<tr><td>3 Aug</td><td>Bergen</td><td>Fly in, Bryggen, fish market</td></tr><tr><td>4 Aug</td><td>Flåm</td><td>Norway in a Nutshell: train and fjord boat</td></tr>
<tr><td>5 Aug</td><td>Stegastein</td><td>Viewpoint at sunrise, hike to Brekkefossen</td></tr><tr><td>6 Aug</td><td>Geiranger</td><td>Drive the Trollstigen road</td></tr>
<tr><td>7 Aug</td><td>Ålesund</td><td>Aksla viewpoint, fly home on the 8th</td></tr></table>
<h2>Packing</h2><p>Rain jackets, walking shoes, the camera's spare battery, adapters (type F).</p>"""),
    ("Documents/Recipes/Grandma's baklava.docx", "2024-12-20", "Grandma's Baklava", """
<p class="small">Makes one tray, about 40 pieces.</p><h2>Ingredients</h2>
<ul><li>40 sheets of yufka</li><li>300 g butter, melted</li><li>350 g walnuts, chopped</li>
<li>Syrup: 700 g sugar, 500 ml water, a squeeze of lemon</li></ul><h2>Method</h2>
<ol><li>Make the syrup first and let it cool.</li><li>Butter every sheet; walnuts after the twentieth.</li>
<li>Cut into diamonds before baking. 180 °C for 50 minutes, until golden.</li>
<li>Pour the cool syrup over the hot baklava. Wait four hours. (Grandma says: overnight.)</li></ol>"""),
    ("Documents/Car/Car service history.pdf", "2026-06-18", "Service History", """
<p class="small">2019 hatchback · plate 34 KB 2026 · Moda Auto Service</p>
<table><tr><th>Date</th><th>Km</th><th>Work</th></tr><tr><td>2024-05-02</td><td>61,240</td><td>Oil and filters</td></tr>
<tr><td>2025-05-19</td><td>74,880</td><td>Oil, brake pads (front)</td></tr><tr><td>2026-06-18</td><td>88,310</td><td>Oil, tyres, air conditioning</td></tr></table>"""),
    # Beside the folders in My files, so that the first page shows files of many kinds.
    ("Ela's school calendar.pdf", "2026-09-14", "School Calendar 2026-2027", """
<p class="small">Seaside Nursery School · Ela Aksoy, Starfish group</p>
<table><tr><th>When</th><th>What</th></tr><tr><td>14 September</td><td>First day</td></tr><tr><td>28 October, afternoon</td><td>Holiday begins</td></tr>
<tr><td>16-20 November</td><td>Half-term</td></tr><tr><td>18 December</td><td>Winter show, 14:00</td></tr>
<tr><td>18-29 January</td><td>Winter holiday</td></tr><tr><td>11 June</td><td>Summer picnic</td></tr></table>
<p>Pick-up is at 16:30. Please send a spare pair of shoes on garden days.</p>"""),
    ("Garden project.docx", "2026-10-03", "The Garden, Spring 2027", """
<h2>What goes where</h2><ul><li>Lavender and rosemary along the path</li><li>Tomatoes by the south wall</li>
<li>A sandpit for Ela under the fig tree</li></ul><h2>To buy</h2><p>Six sacks of soil, cedar boards (2 m), a watering timer.</p>
<h2>Who does what</h2><p>Can builds the beds in March, Deniz plants in April, Ela waters everything, always.</p>"""),
    ("Projects/Boat shelf/Boat shelf - plan.pdf", "2026-08-22", "Boat Shelf for Ela's Room", """
<p class="small">Pine, 18 mm · 120 x 40 x 24 cm</p><table><tr><th>Part</th><th>Pieces</th><th>Size</th></tr><tr><td>Sides</td><td>2</td><td>120 x 24 cm</td></tr>
<tr><td>Shelves</td><td>3</td><td>38 x 22 cm</td></tr><tr><td>Back</td><td>1</td><td>120 x 40 cm, plywood</td></tr></table>"""),
]

SHEETS = [
    ("Documents/Home/Budget 2026.xlsx", "2026-01-04", [
        ["Month", "Rent", "Groceries", "Bills", "Transport", "Fun", "Savings"],
        *[[m, 32000, 14000 + 350 * i, 4100 + (900 if i in (0, 1, 11) else 0), 3200, 4500 - 150 * (i % 3), 9000 + 500 * i]
          for i, m in enumerate(["January", "February", "March", "April", "May", "June", "July", "August",
                                 "September", "October", "November", "December"])]]),
    ("Documents/Home/Wedding guest list.xlsx", "2025-02-11", [
        ["Name", "Side", "Invited", "Coming", "Table"],
        *[[n, s, "yes", c, t] for n, s, c, t in [
            ("Aylin & Murat", "Deniz", "yes", 1), ("Burak Demir", "Deniz", "yes", 2), ("Ceren Yıldız", "Can", "yes", 3),
            ("Ece & Tolga", "Can", "no", ""), ("Elif Kaya", "Deniz", "yes", 1), ("Grandma Nermin", "Deniz", "yes", 1),
            ("Hakan Şen", "Can", "yes", 4), ("İpek Öz", "Deniz", "maybe", ""), ("Kemal & Zeynep", "Can", "yes", 3),
            ("Leyla Arslan", "Deniz", "yes", 2), ("Mert Uçar", "Can", "yes", 4), ("Nil Ateş", "Deniz", "yes", 2)]]]),
    ("Birthday party.xlsx", "2026-11-28", [
        ["What", "Who", "Cost", "Done"], ["Cake, with a ferry on it", "Nermin", 1400, "yes"], ["Balloons and lights", "Can", 650, "yes"],
        ["Invitations, 12", "Deniz", 240, "yes"], ["Puppet show", "Deniz", 2800, ""], ["Small presents", "Can", 1100, ""]]),
]

TEXTS = [
    ("Documents/Home/Wi-Fi and alarm.txt", "2025-09-02",
     "Wi-Fi: MODA-41-5G\nThe password is on the router's sticker.\n\nAlarm: the code is the one we agreed on.\nBoiler service: every October, call the building manager.\n"),
    ("Documents/Work/Ideas.md", "2026-10-21",
     "# Ideas\n\n- A trip planner that knows the weather\n- Family photo book for Grandma, 2025 edition\n- Learn to make sourdough properly\n- Ela's room: a shelf for her drawings\n"),
    ("Shopping list.txt", "2026-12-04", "Milk\nEggs\nLemons\nCoffee\nCandles (4)\nBatteries, AA\nSomething nice for Grandma\n"),
    ("Projects/Website/index.html", "2026-10-30",
     "<!DOCTYPE html>\n<html lang=\"en\">\n<head>\n  <meta charset=\"utf-8\">\n  <title>Deniz Aksoy, product designer</title>\n"
     "  <link rel=\"stylesheet\" href=\"style.css\">\n</head>\n<body>\n  <h1>Things that are easy to use</h1>\n</body>\n</html>\n"),
    ("Projects/Website/style.css", "2026-10-30", "body {\n  font-family: Inter, sans-serif;\n  margin: 4rem auto;\n  max-width: 60ch;\n}\n"),
]

# Music: (artist, album, year, [titles], picsum id of the cover, the key's root in Hz).
MUSIC = [
    ("Ada Lune", "Harbour Lights", 2024, ["Morning Ferry", "Salt and Glass", "Lanterns", "Slow Tide"], 1015, 220.0),
    ("The Quiet Rooms", "Paper Boats", 2023, ["Paper Boats", "Attic Light", "Sunday Radio"], 1039, 196.0),
    ("Kerem Sayın", "Istanbul Mornings", 2025, ["Moda", "Simit and Tea", "Bosphorus Blue", "Last Ferry Home"], 1043, 246.94),
]

# Videos from the photos: (photo made by photos.py, seconds).
VIDEOS = [("Pictures/2024 Norway", 3, 9), ("Camera", 4, 8), ("Camera", 20, 7), ("Pictures/2023 Lisbon", 2, 8)]


def stamp(path: str, day: str, hour: int = 10):
    ts = dt.datetime.fromisoformat(f"{day}T{hour:02d}:{random.Random(path).randint(0, 59):02d}:00").timestamp()
    os.utime(path, (ts, ts))


def soffice(src: str, fmt: str, outdir: str, infilter: str = ""):
    args = ["soffice", "--headless"] + ([f"--infilter={infilter}"] if infilter else [])
    subprocess.run(args + ["--convert-to", fmt, "--outdir", outdir, src], check=True,
                   stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=180)


def documents(out: str, work: str):
    for path, day, title, body in DOCS:
        ext = os.path.splitext(path)[1][1:]
        src = os.path.join(work, "doc.html")
        with open(src, "w", encoding="utf-8") as f:
            f.write(f"<!DOCTYPE html><html><head><meta charset='utf-8'><title>{title}</title>{STYLE}</head>"
                    f"<body><h1>{title}</h1>{body}</body></html>")
        fmt = {"pdf": "pdf:writer_pdf_Export", "docx": "docx:MS Word 2007 XML"}[ext]
        soffice(src, fmt, work, "HTML (StarWriter)")
        target = os.path.join(out, path)
        os.makedirs(os.path.dirname(target), exist_ok=True)
        shutil.move(os.path.join(work, "doc." + ext), target)
        stamp(target, day)
    for path, day, rows in SHEETS:
        src = os.path.join(work, "sheet.csv")
        with open(src, "w", newline="", encoding="utf-8") as f:
            csv.writer(f).writerows(rows)
        soffice(src, "xlsx", work)
        target = os.path.join(out, path)
        os.makedirs(os.path.dirname(target), exist_ok=True)
        shutil.move(os.path.join(work, "sheet.xlsx"), target)
        stamp(target, day)
    for path, day, text in TEXTS:
        target = os.path.join(out, path)
        os.makedirs(os.path.dirname(target), exist_ok=True)
        with open(target, "w", encoding="utf-8") as f:
            f.write(text)
        stamp(target, day)


def music(out: str, cache: str, work: str):
    for artist, album, year, titles, cover_id, root in MUSIC:
        folder = os.path.join(out, "Music", artist, album)
        os.makedirs(folder, exist_ok=True)
        cover = os.path.join(work, "cover.jpg")
        src = os.path.join(cache, f"{cover_id}.jpg")
        if not os.path.exists(src):
            import urllib.request
            with urllib.request.urlopen(f"https://picsum.photos/id/{cover_id}/2400/1600.jpg", timeout=60) as r:
                data = r.read()
            Image.open(io.BytesIO(data)).verify()
            with open(src, "wb") as f:
                f.write(data)
        img = Image.open(src).convert("RGB")
        side = min(img.size)
        img.crop(((img.width - side) // 2, (img.height - side) // 2, (img.width + side) // 2,
                  (img.height + side) // 2)).resize((600, 600)).save(cover, quality=90)
        for n, title in enumerate(titles, 1):
            # A soft chord that moves every two seconds: something to hear, not a tone.
            ratios = [(1, 1.25, 1.5), (0.89, 1.12, 1.33), (0.75, 0.94, 1.12), (0.84, 1.0, 1.26)]
            r = ratios[(n - 1) % 4:] + ratios[:(n - 1) % 4]
            f = root * (1 + 0.06 * n)
            parts = []
            for i, (a, b, c) in enumerate(r):
                gate = f"between(mod(t,8),{2 * i},{2 * i + 2})"
                env = f"(1-exp(-6*mod(t,2)))*exp(-0.6*mod(t,2))"
                parts.append(f"{gate}*{env}*(sin(2*PI*{f * a}*t)+0.6*sin(2*PI*{f * b}*t)+0.5*sin(2*PI*{f * c}*t))")
            expr = ("0.18*(" + "+".join(parts) + ")").replace(",", "\\,")
            target = os.path.join(folder, f"{n:02d} {title}.mp3")
            subprocess.run(["ffmpeg", "-loglevel", "error", "-y", "-f", "lavfi", "-i",
                            f"aevalsrc={expr}|{expr}:s=44100:d={40 + 7 * n}", "-i", cover,
                            "-map", "0:a", "-map", "1:v", "-c:a", "libmp3lame", "-b:a", "192k", "-c:v", "mjpeg",
                            "-disposition:v", "attached_pic", "-id3v2_version", "3",
                            "-metadata", f"title={title}", "-metadata", f"artist={artist}",
                            "-metadata", f"album={album}", "-metadata", f"date={year}",
                            "-metadata", f"track={n}/{len(titles)}", "-metadata", "genre=Acoustic", target],
                           check=True, timeout=300)
            stamp(target, f"{year}-04-1{n}")


def videos(out: str):
    for folder, index, seconds in VIDEOS:
        photos = sorted(p for p in os.listdir(os.path.join(out, folder)) if p.lower().endswith(".jpg"))
        photo = os.path.join(out, folder, photos[index % len(photos)])
        taken = dt.datetime.fromtimestamp(os.stat(photo).st_mtime) + dt.timedelta(minutes=2)
        name = (f"PXL_{taken:%Y%m%d_%H%M%S}512.mp4" if folder == "Camera" else f"DSCF{5100 + index:04d}.MP4")
        target = os.path.join(out, folder, name)
        frames = seconds * 30
        # A slow push in and a little pan, as a hand-held camera would.
        subprocess.run(["ffmpeg", "-loglevel", "error", "-y", "-loop", "1", "-i", photo, "-vf",
                        f"scale=3840:-2,zoompan=z='min(1.0+0.0009*on,1.25)':x='iw/2-(iw/zoom/2)+on*0.6':"
                        f"y='ih/2-(ih/zoom/2)':d={frames}:s=1920x1080:fps=30,format=yuv420p",
                        "-t", str(seconds), "-c:v", "libopenh264", "-b:v", "9M",
                        "-metadata", f"creation_time={taken.astimezone(dt.timezone.utc):%Y-%m-%dT%H:%M:%S}.000000Z",
                        "-movflags", "+faststart", target], check=True, timeout=600)
        ts = taken.timestamp()
        os.utime(target, (ts, ts))


def backups(out: str):
    folder = os.path.join(out, "Backups")
    os.makedirs(folder, exist_ok=True)
    plan = [("Old laptop - Documents 2023.zip", "Documents", "2023-11-30"),
            ("Phone photos 2024.zip", "Pictures/2024 Norway", "2024-12-29"),
            ("Recipes backup.zip", "Documents/Recipes", "2025-06-01")]
    for name, src, day in plan:
        target = os.path.join(folder, name)
        with zipfile.ZipFile(target, "w", zipfile.ZIP_DEFLATED) as z:
            base = os.path.join(out, src)
            for root, _, files in os.walk(base):
                for f in sorted(files):
                    full = os.path.join(root, f)
                    z.write(full, os.path.relpath(full, os.path.dirname(base)))
        stamp(target, day, 21)
    # A program's own backup, as one finds them: settings and a database file.
    target = os.path.join(folder, "Router settings 2025-09-02.cfg")
    with open(target, "w") as f:
        f.write("# exported router settings\nmodel=HomeRouter AX3000\nfirmware=1.4.12\nssid=MODA-41\nchannel_5g=44\n")
    stamp(target, "2025-09-02", 20)


def at_the_top(out: str):
    """A film and an archive beside the folders."""
    for src, name, day in [("Pictures/2023 Lisbon", "Tram 28.mp4", "2023-05-21"), ("Backups", "Old phone.zip", "2024-12-30")]:
        folder = os.path.join(out, src)
        of_kind = [os.path.join(folder, f) for f in os.listdir(folder) if f.lower().endswith(os.path.splitext(name)[1])]
        shutil.copyfile(max(of_kind, key=os.path.getsize), os.path.join(out, name))
        stamp(os.path.join(out, name), day)


def main():
    out = os.path.abspath(sys.argv[1])
    cache = os.path.join(os.path.dirname(out), "photo-cache")
    os.makedirs(cache, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=os.path.dirname(out)) as work:
        documents(out, work)
        music(out, cache, work)
        videos(out)
        backups(out)
        at_the_top(out)
    print("done")


if __name__ == "__main__":
    main()
