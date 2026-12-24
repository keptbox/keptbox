# The helper that reads the text in photos (ADR 0071): takes a picture's path a line at a time, answers its text.
# Started and fed by the KeptBox server. PaddleOCR's PP-OCRv5 models, run by OpenCV: one finds the lines, the other
# reads each, in the languages written with Latin letters.
# Usage: python3 texts.py <finds.onnx> <reads.onnx> <reads.yml>
import json
import os
import struct
import sys
import threading
from concurrent.futures import ThreadPoolExecutor

import cv2
import numpy

SIDE = 960  # the longer side of the picture lines are looked for in, as the model was taught; bigger letters it breaks up
WIDTHS = (320, 640, 1280, 1920)  # a line is 48 high and is read in the first of these it fits
LINES = 400  # at most, the largest first: a page of a newspaper takes a minute
SURE = 0.7  # below this a line is guessed at, not read

# The reading model leaves open how wide a line is, and OpenCV's importer cannot work out the sizes inside it then. So
# the width is written into the model before it is loaded, once for each width, and with it the one size that follows
# from it. The few functions here read and write as much of ONNX (Protocol Buffers) as that takes.


def number(data, at):
    value = shift = 0
    while True:
        byte = data[at]
        at += 1
        value |= (byte & 127) << shift
        shift += 7
        if byte < 128:
            return value, at


def fields(data):
    at = 0
    while at < len(data):
        key, at = number(data, at)
        kind = key & 7
        if kind == 0:
            value, at = number(data, at)
        elif kind == 2:
            size, at = number(data, at)
            value, at = data[at:at + size], at + size
        else:
            raise ValueError("not the model it should be")
        yield key >> 3, value


def written(value):
    out = bytearray()
    while True:
        low, value = value & 127, value >> 7
        out.append(low | (128 if value else 0))
        if not value:
            return bytes(out)


def message(parts):
    out = bytearray()
    for field, value in parts:
        if isinstance(value, int):
            out += written(field << 3) + written(value)
        else:
            out += written(field << 3 | 2) + written(len(value)) + bytes(value)
    return bytes(out)


def constant(name, values):
    tensor = message([(1, len(values)), (2, 7), (9, struct.pack("<%dq" % len(values), *values))])
    return message([(2, name.encode()), (4, b"Constant"), (5, message([(1, b"value"), (5, tensor), (20, 4)]))])


def with_width(model, width):
    whole = list(fields(memoryview(model)))
    graph = list(fields(next(v for f, v in whole if f == 7)))

    def texts(node, field):
        return [bytes(v).decode() for f, v in node if f == field]

    nodes = [list(fields(v)) for f, v in graph if f == 1]
    made = {name: node for node in nodes for name in texts(node, 2)}

    def source(name):
        while name in made and texts(made[name], 4) == ["Identity"]:
            name = texts(made[name], 1)[0]
        return name

    # Said outright: the shape the lines have again after the last attention, and that a norm's weights go along the
    # last of three dimensions, not the first.
    said, last = {}, None
    for node in nodes:
        if texts(node, 4) != ["Reshape"]:
            continue
        data, shape = texts(node, 1)
        if source(data).startswith("layer_norm"):
            said[shape] = [1, 1, -1]
        elif texts(made.get(source(shape), []), 4) == ["Concat"] and "layer_norm" in data:
            last = shape
    if last is None:
        raise ValueError("not the model it should be")
    said[last] = [1, 1, width // 8, 120]
    out_name = next(bytes(v).decode() for f, g in graph if f == 12 for q, v in fields(g) if q == 1)
    needed, wanted = set(), [out_name]
    while wanted:
        name = wanted.pop()
        if name in needed:
            continue
        needed.add(name)
        if name in made and name not in said:
            wanted += texts(made[name], 1)
    out = []
    for field, value in graph:
        if field == 1:
            names = texts(list(fields(value)), 2)
            if not needed & set(names):
                continue
            if names[0] in said:
                value = constant(names[0], said[names[0]])
        elif field == 11:
            name = next(v for f, v in fields(value) if f == 1)
            sizes = message([(1, message([(1, n)])) for n in (1, 3, 48, width)])
            value = message([(1, name), (2, message([(1, message([(1, 1), (2, sizes)]))]))])
        out.append((field, value))
    return message([(f, message(out) if f == 7 else v) for f, v in whole])


def letters(path):
    """What the model's answers stand for: nothing, the list in its settings, a space."""
    out, on = [""], False
    with open(path, encoding="utf-8") as file:
        for line in file:
            line = line.rstrip("\n")
            if line.strip() == "character_dict:":
                on = True
            elif on and line.startswith("  - "):
                v = line[4:]
                if len(v) > 1 and v[0] == v[-1] == "'":
                    v = v[1:-1].replace("''", "'")
                elif len(v) > 1 and v[0] == v[-1] == '"':
                    v = json.loads(v)
                out.append(v)
            elif on:
                break
    return out + [" "]


class Reader:
    def __init__(self, finds, reads, settings, workers=1):
        self.workers = ThreadPoolExecutor(workers)
        self.finder = cv2.dnn.readNetFromONNX(finds)
        with open(reads, "rb") as file:
            self.model = file.read()
        self.letters = letters(settings)
        self.own = threading.local()  # a loaded model answers one at a time, so each worker has its own

    def net(self, width):
        nets = self.own.__dict__.setdefault("nets", {})
        if width not in nets:
            nets[width] = cv2.dnn.readNetFromONNX(numpy.frombuffer(with_width(self.model, width), numpy.uint8))
        return nets[width]

    def lines(self, image):
        """The four corners of each line, from the top left one on, the way it is read."""
        height, width = image.shape[:2]
        scale = min(1, SIDE / max(height, width))
        w, h = max(32, round(width * scale / 32) * 32), max(32, round(height * scale / 32) * 32)
        small = cv2.resize(image, (w, h), interpolation=cv2.INTER_AREA).astype(numpy.float32) / 255
        small = (small - numpy.array([0.485, 0.456, 0.406], numpy.float32)) / numpy.array([0.229, 0.224, 0.225], numpy.float32)
        self.finder.setInput(small.transpose(2, 0, 1)[None])
        found = self.finder.forward()[0, 0]
        outlines, _ = cv2.findContours((found > 0.3).astype(numpy.uint8), cv2.RETR_LIST, cv2.CHAIN_APPROX_SIMPLE)
        for outline in sorted(outlines, key=cv2.contourArea, reverse=True)[:LINES]:
            centre, (across, down), angle = cv2.minAreaRect(outline)
            if min(across, down) < 3:
                continue
            x, y, bw, bh = cv2.boundingRect(outline)
            inside = numpy.zeros((bh, bw), numpy.uint8)
            cv2.drawContours(inside, [outline - [x, y]], -1, 1, -1)
            if found[y:y + bh, x:x + bw][inside > 0].mean() < 0.6:
                continue
            # What it marks is the middle of the letters: as much wider as the model was taught with.
            more = across * down * 1.5 / (across + down)
            corners = cv2.boxPoints((centre, (across + more, down + more), angle)) * [width / w, height / h]
            corners = sorted(corners.tolist())
            left, right = sorted(corners[:2], key=lambda p: p[1]), sorted(corners[2:], key=lambda p: p[1])
            yield numpy.array([left[0], right[0], right[1], left[1]], numpy.float32)

    def line(self, image, corners):
        a, b, c, d = corners
        across = int(max(numpy.linalg.norm(a - b), numpy.linalg.norm(d - c)))
        down = int(max(numpy.linalg.norm(a - d), numpy.linalg.norm(b - c)))
        if across < 8 or down < 8:
            return ""
        flat = numpy.array([[0, 0], [across, 0], [across, down], [0, down]], numpy.float32)
        cut = cv2.warpPerspective(image, cv2.getPerspectiveTransform(corners, flat), (across, down), flags=cv2.INTER_CUBIC, borderMode=cv2.BORDER_REPLICATE)
        if down >= across * 1.5:  # written upwards, as on the back of a book
            cut = numpy.rot90(cut)
            across, down = down, across
        wide = max(16, round(48 * across / down))
        width = next((w for w in WIDTHS if w >= wide), WIDTHS[-1])
        wide = min(wide, width)
        blob = numpy.zeros((1, 3, 48, width), numpy.float32)
        blob[0, :, :, :wide] = (cv2.resize(cut, (wide, 48)).astype(numpy.float32).transpose(2, 0, 1) / 255 - 0.5) / 0.5
        net = self.net(width)
        net.setInput(blob)
        answer = net.forward()[0]
        if answer.shape[1] != len(self.letters):
            raise ValueError("the model and its letters do not go together")
        best, sure = answer.argmax(1), answer.max(1)
        kept = (best != 0) & numpy.r_[True, best[1:] != best[:-1]]
        if not kept.any() or sure[kept].mean() < SURE:
            return ""
        text = "".join(self.letters[i] for i in best[kept]).strip()
        return text if any(c.isalnum() for c in text) else ""

    def text(self, image):
        read = []
        # Several lines at once: a line is too small a piece of work for one to be shared out well.
        found = list(self.lines(image))
        for corners, text in zip(found, self.workers.map(lambda corners: self.line(image, corners), found)):
            if text:
                read.append((float(corners[:, 1].mean()), float(corners[0, 0]), float(numpy.linalg.norm(corners[0] - corners[3])), text))
        # As one reads: rows from the top, each from the left.
        rows = []
        for y, x, tall, text in sorted(read):
            if rows and y - rows[-1][0] < 0.6 * min(tall, rows[-1][1]):
                rows[-1][2].append((x, text))
            else:
                rows.append((y, tall, [(x, text)]))
        return "\n".join(" ".join(t for _, t in sorted(row)) for _, _, row in rows)


def why(e):
    """What went wrong at the start, for the administrator. Tried: 4.6 cannot, 4.10, 4.11 and 4.14 can."""
    if tuple(int(x) for x in cv2.__version__.split(".")[:2]) < (4, 10):
        return "OpenCV %s is too old to read text, it takes 4.10 or newer" % cv2.__version__
    # OpenCV ends some of its messages with a lone sign: the first line that says something.
    lines = [x.strip() for x in str(e).splitlines() if len(x.strip()) > 3]
    return "OpenCV %s cannot run the models: %s" % (cv2.__version__, (lines or [type(e).__name__])[0][:300])


def workers():
    """How many lines to read at once: as many as there are processors, up to four; one where memory is short."""
    many = min(4, len(os.sched_getaffinity(0)) if hasattr(os, "sched_getaffinity") else os.cpu_count() or 1)
    free = []
    try:
        with open("/proc/meminfo") as file:
            free += [int(x.split()[1]) << 10 for x in file if x.startswith("MemAvailable:")]
        with open("/sys/fs/cgroup/memory.max") as file:  # what a container may have
            free += [int(x) for x in file if x.strip().isdigit()]
    except OSError:
        pass
    return many if min(free, default=2 << 30) >= 2 << 30 else 1


def main():
    try:
        # Whoever uses the server meanwhile goes first; a tenth of the time is left on a busy one, so no photo runs out of it.
        if hasattr(os, "nice"):
            os.nice(10)
        many = workers()
        cv2.setNumThreads(many)
        reader = Reader(*sys.argv[1:4], many)
        # Tried once before saying ready: a model this OpenCV cannot run fails here, not on every photo.
        blank = numpy.full((96, 320, 3), 255, numpy.uint8)
        list(reader.lines(blank))
        reader.line(blank, numpy.array([[0, 0], [320, 0], [320, 48], [0, 48]], numpy.float32))
    except Exception as e:
        print(json.dumps({"error": why(e)}), flush=True)
        sys.exit(1)
    print(json.dumps({"ready": cv2.__version__}), flush=True)
    for line in sys.stdin:
        try:
            image = cv2.imread(json.loads(line)["path"], cv2.IMREAD_COLOR)
            if image is None:
                raise ValueError("the picture cannot be read")
            print(json.dumps({"text": reader.text(image)}), flush=True)
        except Exception as e:  # one picture's trouble is not the helper's end
            print(json.dumps({"error": str(e)}), flush=True)


if __name__ == "__main__":
    main()
